// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package durable

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// RenameNoReplace gives a finished file its name on a disk that has no hard links, such as
// one with exFAT. It fails when the name exists. A file system that cannot promise this in one
// step gets a look before the rename.
func RenameNoReplace(temporary, destination string) error {
	err := unix.RenamexNp(temporary, destination, unix.RENAME_EXCL)
	if noSuchCall(err) {
		if _, err := os.Lstat(destination); err == nil {
			return &fs.PathError{Op: "rename", Path: destination, Err: fs.ErrExist}
		} else if !os.IsNotExist(err) {
			return err
		}
		err = os.Rename(temporary, destination)
	}
	if err != nil {
		return err
	}
	// A flush of the file under its new name too, as on Linux.
	if err := errors.Join(SyncFolder(filepath.Dir(destination)), SyncFile(destination)); err != nil || filepath.Dir(temporary) == filepath.Dir(destination) {
		return err
	}
	return SyncFolder(filepath.Dir(temporary))
}
