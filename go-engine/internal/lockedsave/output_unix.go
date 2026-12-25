// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

// The calls to the disk that a test lets fail.
var (
	renameNew    = renameNoReplace
	linkFile     = os.Link
	linkNameless = giveNameless
	dropAccess   = dropAccessList
)

// canMakeFile says before the question for a password why no file can come into folder.
func canMakeFile(folder string) error {
	if err := unix.Access(folder, unix.W_OK|unix.X_OK); err != nil {
		return &os.PathError{Op: "write", Path: folder, Err: err}
	}
	return nil
}

// createHeld makes a new file: without a name when mayVanish and the disk can do that, else at path with
// a lock on it until it is closed. A private one is then in a folder of its own at path. Nobody else
// ever gets into that folder, also not when the folder around it passes on rights to new files.
func createHeld(path string, private, mayVanish bool) (held, error) {
	mode := os.FileMode(0o666)
	if private {
		mode = 0o600
	}
	if mayVanish {
		if file := createNameless(filepath.Dir(path), mode); file != nil {
			made := held{file: file, path: pathOf(file), nameless: true, dies: true}
			checkpoint.Reached("created", made.path)
			return made, nil
		}
	}
	made := held{path: path}
	if private {
		if err := os.Mkdir(path, 0o700); err != nil {
			return held{}, err
		}
		made.path, made.folder = filepath.Join(path, unfinished), path
		if err := dropAccess(path); err != nil {
			if _, gone := os.Lstat(path); os.IsNotExist(gone) { // another run took the empty folder for a leftover
				return held{}, errTaken
			}
			_ = os.Remove(path)
			return held{}, err
		}
	}
	file, err := os.OpenFile(made.path, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		if made.folder != "" && os.IsNotExist(err) { // the same
			return held{}, errTaken
		}
		if made.folder != "" {
			_ = os.Remove(made.folder)
		}
		return held{}, err
	}
	checkpoint.Reached("created", made.path)
	// Another run can look at the file before the lock is there, take the lock and remove the file.
	// A disk that knows no locks is no reason to stop: there nobody gets a lock, and nothing is removed.
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); errors.Is(err, unix.EWOULDBLOCK) || !hasName(file, made.path) {
		_ = file.Close()
		_ = os.Remove(made.path)
		if made.folder != "" {
			_ = os.Remove(made.folder)
		}
		return held{}, errTaken
	}
	made.file = file
	return made, nil
}

func hasName(file *os.File, path string) bool {
	held, err := file.Stat()
	if err != nil {
		return false
	}
	named, err := os.Lstat(path)
	return err == nil && os.SameFile(held, named)
}

// removeUnused removes the file unless a run still holds it.
func removeUnused(path string) {
	file, err := os.OpenFile(path, os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return
	}
	defer file.Close()
	if unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
		_ = os.Remove(path)
	}
}

func (o *output) giveName() error {
	if o.nameless {
		// A network disk can say "taken" about the name that it has just given itself.
		err := linkNameless(o.file, o.destination)
		if err != nil && !hasName(o.file, o.destination) {
			if !errors.Is(err, fs.ErrExist) && absent(o.destination) {
				err = errors.Join(errNoLink, err)
			}
			return &os.LinkError{Op: "link", Old: o.path, New: o.destination, Err: err}
		}
		o.names = []string{o.destination}
		return checkpoint.Flush(func() error { return flushName(o.file, o.destination) })
	}
	path := o.path
	err := renameNew(path, o.destination)
	if noSuchCall(err) {
		// This disk cannot refuse a taken name in a rename. It can when the file gets a second name.
		// A network disk can say "taken" about the name that it has just given itself.
		if err = linkFile(path, o.destination); err == nil || hasName(o.file, o.destination) {
			err = nil
			o.names = append(o.names, o.destination)
			if err := removeFile(path); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrExist) {
			// It knows no second name either. Another program can still take the name between these two
			// lines, and would lose its file.
			if err := exists(o.destination); err != nil {
				return err
			}
			err = os.Rename(path, o.destination)
		}
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: path, New: o.destination, Err: err}
	}
	o.names = []string{o.destination}
	return checkpoint.Flush(func() error { return flushName(o.file, o.destination) })
}

// flushName brings the new name to the disk. Some disks do it with a flush of the file, others with
// one of the folder. A disk that has no such call, or a folder that nobody may open, is no error.
func flushName(file *os.File, destination string) error {
	err := syncFile(file)
	if folder, openErr := os.Open(filepath.Dir(destination)); openErr == nil {
		if folderErr := folder.Sync(); err == nil && !noSuchCall(folderErr) {
			err = folderErr
		}
		_ = folder.Close()
	}
	return err
}

func noSuchCall(err error) bool {
	return errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS)
}
