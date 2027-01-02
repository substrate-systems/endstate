// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

type shortHash [16]byte

func hashOf(kind, text string) shortHash {
	sum := sha256.Sum256([]byte(kind + text))
	return shortHash(sum[:16])
}

// storedNames gives each path a name on the disk. A name that belongs to one path never goes
// to another one, also not to one of an earlier run.
type storedNames struct {
	top     string // the folder Files
	owner   map[shortHash]shortHash
	folders map[string]string // from the folder in the list to the one on the disk
	flushed map[string]bool   // folders on the disk with a name that this run brought there
	sync    *flushes
}

// flushes brings folders to the disk, and remembers when the system refused one, or gave an
// error: then nobody can say that the names in it are there, and no run is complete.
type flushes struct{ refused bool }

func (f *flushes) known(err error) error {
	if errors.Is(err, durable.ErrNoFolderSync) {
		f.refused = true
		return nil
	}
	f.failed(err)
	return err
}

// failed remembers an error of a flush, also one that came with a move. Whoever goes on after an
// error on the disk asks this first.
func (f *flushes) failed(err error) bool {
	failed := durable.FlushFailed(err)
	f.refused = f.refused || failed
	return failed
}

const notFlushed = "disk_not_flushed"

func (f *flushes) warn(warnings []string) []string {
	if f.refused && !slices.Contains(warnings, notFlushed) {
		return append(warnings, notFlushed)
	}
	return warnings
}

// again says how a run goes on, as the end of a sentence. After notFlushed the system can still hold
// in its memory what the disk does not have, and the next run would believe it. So first says what
// makes the system forget.
func again(warnings []string, first, run, last string) string {
	if slices.Contains(warnings, notFlushed) {
		return first + run + last
	}
	return run
}

func (f *flushes) folder(path string) error { return f.known(durable.FlushFolder(path)) }
func (f *flushes) name(path string) error   { return f.known(durable.FlushName(path)) }
func (f *flushes) volume(path string) error { return f.known(durable.SyncVolume(path)) }

// all brings everything on the volume with path to the disk, where the system can do that. Where
// it cannot, each name must be there already.
func (f *flushes) all(path string) error {
	if err := f.volume(path); !errors.Is(err, durable.ErrNoVolumeSync) {
		return err
	}
	return nil
}

// left brings to the disk that path has gone from its folder. That folder can be gone too.
func (f *flushes) left(path string) error { return nearestAbove(path, f.folder) }

// nearestAbove calls flush for the nearest folder above path that is there.
func nearestAbove(path string, flush func(folder string) error) error {
	for {
		above := filepath.Dir(path)
		if err := flush(above); !gone(err) || filepath.Dir(above) == above {
			return err // the drive itself can be gone
		}
		path = above
	}
}

// newFolder brings a folder that this run made to the disk. One driver of Linux for NTFS
// leaves a folder that nobody can open when only its name is there, so the whole volume is
// flushed where the system can do that.
func (f *flushes) newFolder(path string) error {
	if err := f.name(path); err != nil {
		return err
	}
	return f.all(path)
}

// renamed brings the new name of a file to the disk. Two drivers of Linux do that only with a
// flush of the file. On Windows the move did it, and there another program can hold the file.
func (f *flushes) renamed(path string) error {
	if err := f.folder(filepath.Dir(path)); err != nil || runtime.GOOS == "windows" {
		return err
	}
	return f.known(durable.SyncFile(path))
}

const (
	kindFile   = "f:"
	kindFolder = "d:"
	maxTries   = 100
)

var errNoFreeName = errors.New("no free name")

func newStoredNames(top string, x *copyIndex) *storedNames {
	s := &storedNames{top: top, owner: map[shortHash]shortHash{}, folders: map[string]string{}, flushed: map[string]bool{}, sync: &flushes{}}
	if x == nil {
		return s
	}
	for path, versions := range x.files {
		for i, v := range versions {
			s.own(v.stored, hashOf(kindFile, path))
			original, stored := path, v.stored
			for {
				a, b := strings.LastIndexByte(original, '/'), strings.LastIndexByte(stored, '/')
				if a < 0 || b < 0 {
					break
				}
				original, stored = original[:a], stored[:b]
				key := hashOf(kindFolder, original)
				if s.owner[storedKey(stored)] == key {
					break // and so its parents
				}
				if s.own(stored, key); i == 0 && s.folders[original] == "" {
					s.folders[strings.Clone(original)] = strings.Clone(stored)
				}
			}
		}
	}
	return s
}

func storedKey(stored string) shortHash { return hashOf("", sameNameKey(stored)) }

// own keeps the first owner: a damaged list can name two.
func (s *storedNames) own(stored string, path shortHash) {
	if key := storedKey(stored); s.owner[key] == (shortHash{}) {
		s.owner[key] = path
	}
}

func (s *storedNames) full(stored string) string {
	return filepath.Join(s.top, filepath.FromSlash(stored))
}

// folder gives the folder on the disk for one in the list, and makes it.
func (s *storedNames) folder(original string) (string, error) {
	if stored, ok := s.folders[original]; ok {
		err := s.make(stored)
		for i := 0; gone(err) && i < len(stored); i++ {
			// The folders above it are gone too, or one is a file now. After any other error a
			// second attempt would only hide the first one.
			if stored[i] == '/' {
				if err = s.make(stored[:i]); err != nil {
					break
				}
				err = s.make(stored)
			}
		}
		if err == nil || !errors.Is(err, os.ErrExist) {
			return stored, err
		}
	}
	parent, name := "", original
	if cut := strings.LastIndexByte(original, '/'); cut >= 0 {
		var err error
		if parent, err = s.folder(original[:cut]); err != nil {
			return "", err
		}
		parent, name = parent+"/", original[cut+1:]
	}
	key := hashOf(kindFolder, original)
	for try := range maxTries {
		stored := parent + storedName(name, try)
		if owner, taken := s.owner[storedKey(stored)]; taken && owner != key {
			continue
		}
		err := s.make(stored)
		if errors.Is(err, os.ErrExist) {
			continue // a file or a link
		}
		if err != nil {
			return "", err
		}
		s.own(stored, key)
		s.folders[original] = stored
		return stored, nil
	}
	return "", errNoFreeName
}

func storedName(name string, try int) string {
	if try == 0 {
		return safeName(name)
	}
	return distinctName(name, try-1)
}

// make makes one folder, or accepts a real one, and brings its name to the disk. A folder that
// is there needs this too: a run that stopped can have made it a moment ago.
func (s *storedNames) make(stored string) error {
	made, err := makeFolder(s.full(stored))
	if err != nil || s.flushed[stored] && !made {
		return err
	}
	flush := s.sync.name
	if made {
		flush = s.sync.newFolder
	}
	if err := flush(s.full(stored)); err != nil {
		return err
	}
	s.flushed[strings.Clone(stored)] = true
	return nil
}

// flush brings a file that is already on the disk really there, with the names of the
// folders above it.
func (s *storedNames) flush(stored string) error {
	names := strings.Split(stored, "/")
	for i := 1; i < len(names); i++ {
		if folder := strings.Join(names[:i], "/"); !s.flushed[folder] {
			if err := s.sync.name(s.full(folder)); err != nil {
				return err
			}
			s.flushed[folder] = true
		}
	}
	return errors.Join(s.sync.known(durable.SyncFile(s.full(stored))), s.sync.folder(filepath.Dir(s.full(stored))))
}

// flushAll brings everything on the disk there once more, before the list says that it is there:
// also a file that this run only read. On Windows this works for FAT and exFAT, where the flush of
// a folder says yes and does nothing. Without a flush of the volume each name that the run gave
// is there already, and the flush of one folder says whether this disk can do that at all.
func (s *storedNames) flushAll() error {
	err := s.sync.volume(s.top)
	if errors.Is(err, durable.ErrNoVolumeSync) {
		return s.sync.folder(s.top)
	}
	return err
}

// makeFolder makes one folder, or accepts a real one. Its parent must exist: when a disk is
// gone, the engine must not build its folders on the disk below.
func makeFolder(path string) (made bool, err error) {
	err = os.Mkdir(path, 0o755)
	if errors.Is(err, os.ErrExist) && realFolder(path) == nil {
		return false, nil
	}
	return err == nil, err
}

// free says whether path may use the name stored in the list of names. The disk can still
// hold a file there.
func (s *storedNames) free(stored, path string) bool {
	owner, taken := s.owner[storedKey(stored)]
	return !taken || owner == hashOf(kindFile, path)
}
