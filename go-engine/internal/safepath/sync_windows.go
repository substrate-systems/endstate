// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package safepath

import (
	"fmt"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/windows"
)

// SyncFile brings the content of a file to the disk.
func SyncFile(path string) error {
	return syncWindowsPath(path, false)
}

// SyncDirectory brings the names in a folder to the disk. Before that a power cut can take back a
// rename, also when the disk has the content of the file.
func SyncDirectory(path string) error {
	return syncWindowsPath(path, true)
}

func syncWindowsPath(path string, wantDirectory bool) error {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if wantDirectory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	handle, err := windows.CreateFile(
		pathPointer,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		flags,
		0,
	)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	var information windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &information); err != nil {
		return err
	}
	if information.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("durability path %q is a reparse point", path)
	}
	isDirectory := information.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if isDirectory != wantDirectory {
		return fmt.Errorf("durability path %q has unexpected file type", path)
	}
	if err := checkpoint.Flush(func() error { return windows.FlushFileBuffers(handle) }); err != nil {
		return err
	}
	checkpoint.Reached("synced", path)
	return nil
}
