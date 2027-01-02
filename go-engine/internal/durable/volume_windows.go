// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package durable

import (
	"os"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/windows"
)

// SyncVolume brings to the disk everything that the system still holds in memory for the
// volume with folder. Windows documents this only for an administrator. But on a disk with FAT or
// exFAT, a flush of the top folder does the same, and there a flush of any other folder does
// nothing and gives no error. Other file systems give ErrNoVolumeSync.
func SyncVolume(folder string) error {
	return flushError(checkpoint.FlushVolume(folder, func() error {
		top, fileSystem, err := volumeOf(folder)
		if err != nil {
			return err
		}
		if !strings.Contains(strings.ToUpper(fileSystem), "FAT") {
			return ErrNoVolumeSync
		}
		name, err := windows.UTF16PtrFromString(top)
		if err != nil {
			return err
		}
		handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			defer windows.CloseHandle(handle)
			err = windows.FlushFileBuffers(handle)
		}
		if noSuchCall(err) || os.IsPermission(err) {
			return ErrNoFolderSync
		}
		if err != nil {
			return &os.PathError{Op: "flush", Path: top, Err: err}
		}
		return nil
	}))
}

// volumeOf gives the top folder of the volume with folder, and the name of its file system.
func volumeOf(folder string) (top, fileSystem string, err error) {
	name, err := nameOf(folder)
	if err != nil {
		return "", "", err
	}
	volume := make([]uint16, len(folder)+windows.MAX_PATH)
	if err := windows.GetVolumePathName(name, &volume[0], uint32(len(volume))); err != nil {
		return "", "", &os.PathError{Op: "volume", Path: folder, Err: err}
	}
	kind := make([]uint16, windows.MAX_PATH)
	if err := windows.GetVolumeInformation(&volume[0], nil, 0, nil, nil, nil, &kind[0], uint32(len(kind))); err != nil {
		return "", "", &os.PathError{Op: "volume", Path: folder, Err: err}
	}
	return windows.UTF16ToString(volume), windows.UTF16ToString(kind), nil
}
