// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package durable

import (
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// RenameNoReplace gives a finished file its name on a disk that has no hard links, such as
// one with exFAT. It fails when the name exists. A file system that cannot promise this in one
// step gets a look before the rename.
//
// The drivers of Linux for FAT and NTFS take a flush of a folder, but bring no name to the disk
// with it. A flush of the file under its new name does.
func RenameNoReplace(temporary, destination string) error {
	err := unix.Renameat2(unix.AT_FDCWD, temporary, unix.AT_FDCWD, destination, unix.RENAME_NOREPLACE)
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
	if err := SyncFile(destination); err != nil {
		return err
	}
	if err := SyncFolder(filepath.Dir(destination)); err != nil || filepath.Dir(temporary) == filepath.Dir(destination) {
		return err
	}
	return SyncFolder(filepath.Dir(temporary))
}
