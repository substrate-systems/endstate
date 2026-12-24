//go:build windows

// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"io/fs"
	"regexp"
	"syscall"

	"golang.org/x/sys/windows"
)

var localDisk = regexp.MustCompile(`^\\Device\\HarddiskVolume\d+$`)

// localVolume reports whether a drive letter stands for a disk of this computer.
// It reads the name behind the letter, and contacts nothing. GetDriveType can
// open the drive, and a letter that SUBST made can stand for a share.
func localVolume(volume string) bool {
	letter, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return false
	}
	var target [windows.MAX_PATH]uint16
	if _, err := windows.QueryDosDevice(letter, &target[0], uint32(len(target))); err != nil {
		return false
	}
	return localDisk.MatchString(windows.UTF16ToString(target[:]))
}

// mayLeaveComputer reports a link, a junction or any other reparse point, and a
// file that a cloud service still has to fetch. Links on this computer are
// refused too: a program in a moved folder costs only its icon.
func mayLeaveComputer(info fs.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || data.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|
		windows.FILE_ATTRIBUTE_OFFLINE|windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS) != 0
}
