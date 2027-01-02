// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"strings"

	"golang.org/x/sys/windows"
)

// keepForOwnAccount lets only this person, the system and the administrators into folder and what comes
// into it later, and reports whether the disk keeps that.
func keepForOwnAccount(folder string) bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return false
	}
	rights, _, err := descriptor.DACL()
	if err != nil {
		return false
	}
	if err := windows.SetNamedSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, rights, nil); err != nil {
		return false
	}
	name, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return false
	}
	volume := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(name, &volume[0], uint32(len(volume))); err != nil {
		return false
	}
	root, err := windows.UTF16PtrFromString(strings.TrimRight(windows.UTF16ToString(volume), `\`) + `\`)
	if err != nil {
		return false
	}
	var disk uint32
	err = windows.GetVolumeInformation(root, nil, 0, nil, nil, &disk, nil, 0)
	return err == nil && disk&windows.FILE_PERSISTENT_ACLS != 0
}
