// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package lockedsave

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

// createHeld makes a new file and holds a lock on it until it is closed.
func createHeld(path string, private bool) (*os.File, error) {
	mode := os.FileMode(0o666)
	if private {
		mode = 0o600
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return nil, err
	}
	// Another run can look at the file before the lock is there, take the lock and remove the file.
	// A disk that knows no locks is no reason to stop: there nobody gets a lock, and nothing is removed.
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); errors.Is(err, unix.EWOULDBLOCK) || !hasName(file, path) {
		_ = file.Close()
		_ = os.Remove(path)
		return nil, errTaken
	}
	return file, nil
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

func giveName(file *os.File, path, destination string) error {
	err := renameNoReplace(path, destination)
	if noSuchCall(err) {
		// This disk cannot refuse a taken name in the same step.
		if err := exists(destination); err != nil {
			return err
		}
		err = os.Rename(path, destination)
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: path, New: destination, Err: err}
	}
	if err := checkpoint.Flush(func() error { return flushName(file, destination) }); err != nil {
		_ = os.Remove(destination)
		return err
	}
	return nil
}

// flushName brings the new name to the disk. Some disks do it with a flush of the file, others with
// one of the folder. A disk that has no such call, or a folder that nobody may open, is no error.
func flushName(file *os.File, destination string) error {
	err := file.Sync()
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
