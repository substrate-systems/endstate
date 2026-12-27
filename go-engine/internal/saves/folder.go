// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package saves

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const (
	indexName       = "index.json"
	ending          = ".endstate"
	answeredEnding  = "-answered.endstate"
	temporaryPrefix = ".endstate-write-" // of safepath's atomic writes
	stamp           = "20060102-150405"
	readTries       = 20
)

// nosemgrep: ep-word-search-go -- the closed set of kinds in the name of a kept file
var keptName = regexp.MustCompile(`^\d{8}-\d{6}-(by-hand|update|answer|automatic)-[0-9a-f]{8}(-[1-9]\d*)?(-answered)?\.endstate$`)

// Path returns the full path of a kept file.
func (s *Store) Path(file File) string { return filepath.Join(s.dir, file.Name) }

func emptyList() List { return List{SchemaVersion: schemaVersion, Saves: []Save{}} }

// Read returns the list as it is now. A folder without a list and without files is an empty list.
func (s *Store) Read() (List, error) {
	if exists, err := s.checkFolder(); err != nil {
		return List{}, err
	} else if !exists {
		return emptyList(), nil
	}
	var data []byte
	var err error
	for range readTries {
		// A writer that replaces the list during the read is no error: the next try reads the new one.
		data, _, err = safepath.ReadRegularFile(filepath.Join(s.dir, indexName))
		if !errors.Is(err, safepath.ErrSourceChanged) {
			break
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		if slices.ContainsFunc(s.files(), keptName.MatchString) {
			return List{}, ErrDamaged
		}
		return emptyList(), nil
	}
	if err != nil {
		return List{}, failed("read the list", err)
	}
	return decode(data)
}

func decode(data []byte) (List, error) {
	// The version comes first: a newer list that cannot be read is not a damaged one.
	var version struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	if json.Unmarshal(data, &version) != nil || version.SchemaVersion < 1 {
		return List{}, ErrDamaged
	}
	unreadable := ErrDamaged
	if version.SchemaVersion > schemaVersion {
		unreadable = ErrNewer
	}
	var list List
	if json.Unmarshal(data, &list) != nil {
		return List{}, unreadable
	}
	if list.Saves == nil {
		list.Saves = []Save{}
	}
	ids := map[string]bool{}
	for i := range list.Saves {
		save := &list.Saves[i]
		if ids[save.ID] {
			return List{}, unreadable
		}
		ids[save.ID] = true
		if save.Changes == nil {
			save.Changes = []Change{}
		}
		if save.Unanswered == nil {
			save.Unanswered = []Change{}
		}
	}
	for name := range list.fileNames() {
		if !keptName.MatchString(name) {
			return List{}, unreadable
		}
	}
	if _, ok := list.CurrentSave(); !ok && (list.Current != "" || len(list.Saves) > 0) {
		return List{}, unreadable
	}
	return list, nil
}

// same reads the list for a writer and returns ErrChanged when it is not the one of revision.
func (s *Store) same(revision int64) (List, error) {
	list, err := s.Read()
	if err != nil {
		return List{}, err
	}
	if list.ReadOnly() {
		return List{}, ErrNewer
	}
	if list.Revision != revision {
		return List{}, ErrChanged
	}
	return list, nil
}

func (s *Store) replace(list List, revision int64) (List, error) {
	if err := s.prepare(); err != nil {
		return List{}, err
	}
	return s.write(list, func() error {
		_, err := s.same(revision)
		return err
	})
}

// write puts list in the place of the old one and then deletes what no save names any longer.
func (s *Store) write(list List, unchanged func() error) (List, error) {
	list.Revision++
	for i := range list.Saves {
		if list.Saves[i].Changes == nil {
			list.Saves[i].Changes = []Change{}
		}
		if list.Saves[i].Unanswered == nil {
			list.Saves[i].Unanswered = []Change{}
		}
	}
	data, err := json.Marshal(list)
	if err != nil {
		return List{}, errors.New("saves: the list cannot be written as JSON")
	}
	// The caller gets what the next Read gives, and a list that Read would refuse is never written.
	if list, err = decode(data); err != nil {
		return List{}, err
	}
	s.step("before the new list")
	var changed error
	err = safepath.Insist(func() error {
		if changed = unchanged(); changed != nil {
			return nil // another try would find the same
		}
		return safepath.AtomicWriteFile(filepath.Join(s.dir, indexName), data, 0o600)
	})
	if changed != nil {
		return List{}, changed
	}
	if err != nil {
		return List{}, failed("write the list", err)
	}
	s.step("after the new list")
	s.clean(list)
	return list, nil
}

// firstList writes list only when the folder has none.
func (s *Store) firstList(list List, unchanged func() error) error {
	path := filepath.Join(s.dir, indexName)
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := unchanged(); err != nil {
		return err
	}
	data, err := json.Marshal(list)
	if err == nil {
		err = safepath.AtomicWriteFile(path, data, 0o600)
	}
	if err != nil {
		return failed("write the first list", err)
	}
	s.step("after the first list")
	return nil
}

// clean deletes old files. One that cannot be deleted now waits for the next write.
func (s *Store) clean(list List) {
	named := list.fileNames()
	for _, name := range s.files() {
		if strings.HasPrefix(name, temporaryPrefix) || keptName.MatchString(name) && !named[name] {
			s.remove(name)
			s.step("after a deletion")
		}
	}
}

// files returns the names of the regular files in the folder.
func (s *Store) files() []string {
	entries, _ := os.ReadDir(s.dir)
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	return names
}

func (s *Store) remove(name string) { _ = os.Remove(filepath.Join(s.dir, name)) }

// takeBack removes the copies of a write that failed. When another writer was faster, that is the reason to give.
func (s *Store) takeBack(copied []string, unchanged func() error, reason error) error {
	list, err := s.Read()
	if err != nil && !errors.Is(err, ErrDamaged) {
		return reason
	}
	// The faster writer can have made a save with the same ID.
	named := list.fileNames()
	for _, name := range copied {
		if !named[name] {
			s.remove(name)
		}
	}
	if err := unchanged(); err != nil {
		return err
	}
	return reason
}

func (s *Store) checkFolder() (exists bool, err error) {
	info, err := os.Lstat(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, failed("open the folder", err)
	}
	if safepath.IsLinkOrReparse(info) {
		return false, errors.New("saves: the folder is a link")
	}
	if !info.IsDir() {
		return false, errors.New("saves: the folder is not a folder")
	}
	return true, nil
}

// prepare creates the folder, or takes the access of other people from it and from the files of this package.
func (s *Store) prepare() error {
	if exists, err := s.checkFolder(); err != nil {
		return err
	} else if !exists {
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return failed("create the folder", err)
		}
	}
	if err := narrow(s.dir, 0o700); err != nil {
		return err
	}
	for _, name := range s.files() {
		if name == indexName || keptName.MatchString(name) {
			if err := narrow(filepath.Join(s.dir, name), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

// narrow only takes rights away, so that a folder that the person made read-only stays so.
func narrow(path string, mode fs.FileMode) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && info.Mode().Perm()&^mode != 0 {
		err = os.Chmod(path, info.Mode().Perm()&mode)
	}
	if err != nil {
		return failed("protect the folder", err)
	}
	return nil
}

func (s *Store) copyIn(source, name string) (*File, error) {
	target := filepath.Join(s.dir, name)
	if err := safepath.AtomicCopyFile(source, target, 0o600); err != nil {
		return nil, failed("copy the new save", err)
	}
	sum, err := hashFile(target)
	if err != nil {
		return nil, failed("read the copy", err)
	}
	return &File{Name: name, SHA256: sum}, nil
}

// kept returns the file of the list with this hash, unless its bytes in the folder have become others.
func (s *Store) kept(list List, sum string) *File {
	for _, save := range list.Saves {
		for _, file := range []*File{save.File, save.Answered} {
			if file == nil || file.SHA256 != sum {
				continue
			}
			if now, err := hashFile(s.Path(*file)); err == nil && now == sum {
				return file
			}
		}
	}
	return nil
}

// verify checks the two files of a save that a write builds on.
func (s *Store) verify(save Save) error {
	for _, file := range []*File{save.File, save.Answered} {
		if file == nil {
			return ErrDamaged
		}
		sum, err := hashFile(s.Path(*file))
		var notRegular *safepath.Error
		if errors.Is(err, fs.ErrNotExist) || errors.As(err, &notRegular) || err == nil && sum != file.SHA256 {
			return ErrDamaged
		}
		if err != nil {
			return failed("read a kept file", err)
		}
	}
	return nil
}

// putAside moves the kept files into a folder of their own. The damaged list is copied there and
// stays in its place until the new list replaces it, so that a stop never looks like an empty store.
func (s *Store) putAside(at time.Time) error {
	if err := s.prepare(); err != nil {
		return err
	}
	// A list that is gone gets a damaged one in its place.
	if err := s.firstList(List{}, s.stillDamaged); err != nil {
		return err
	}
	if err := s.moveAside(at); err != nil {
		return err
	}
	aside := s.aside(at)
	if err := aside.prepare(); err != nil {
		return err
	}
	target, err := aside.free(indexName)
	if err == nil {
		err = safepath.AtomicCopyFile(filepath.Join(s.dir, indexName), target, 0o600)
	}
	if err != nil {
		return failed("keep the damaged list", err)
	}
	s.step("after the damaged list")
	return nil
}

func (s *Store) aside(at time.Time) *Store {
	return New(filepath.Join(s.dir, "damaged-"+wholeSeconds(at).Format(stamp)))
}

// moveAside moves each kept file into the folder for damage, which it makes when there is one to move.
func (s *Store) moveAside(at time.Time) error {
	aside := s.aside(at)
	for _, name := range s.files() {
		if !keptName.MatchString(name) {
			continue
		}
		if err := aside.prepare(); err != nil {
			return err
		}
		s.step("after the damaged folder")
		target, err := aside.free(name)
		if err == nil {
			err = os.Rename(filepath.Join(s.dir, name), target)
		}
		if err != nil {
			return failed("move an old file", err)
		}
		s.step("after a move")
	}
	return nil
}

// free returns a path that no file has yet: a repeated StartOver must not write over an old file.
func (s *Store) free(name string) (string, error) {
	path := filepath.Join(s.dir, name)
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return path, nil
		} else if err != nil {
			return "", err
		}
		path = filepath.Join(s.dir, fmt.Sprintf("%s.%d", name, n))
	}
}

func hashFile(path string) (string, error) {
	sum, _, err := safepath.HashRegularFile(path, math.MaxInt64)
	return hex.EncodeToString(sum[:]), err
}

func (s *Store) step(name string) {
	if s.hook != nil {
		s.hook(name)
	}
}

// failed leaves the path out of the error: it can be one of the person's own folders.
func failed(what string, err error) error {
	var path *fs.PathError
	var link *os.LinkError
	var unsafe *safepath.Error
	switch {
	case errors.As(err, &path):
		err = path.Err
	case errors.As(err, &link):
		err = link.Err
	case errors.As(err, &unsafe):
		err = unsafe.Err
	}
	return fmt.Errorf("saves: cannot %s: %w", what, err)
}
