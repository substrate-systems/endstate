// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// createHeld makes a new file that nobody else can open or remove until it is closed. A private one
// takes no rights from its folder: only this person, the system and the administrators have any. A
// disk that knows no rights ignores this.
func createHeld(path string, private bool) (*os.File, error) {
	name, err := nameOf(path)
	if err != nil {
		return nil, err
	}
	var rights *windows.SecurityAttributes
	if private {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return nil, err
		}
		descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + user.User.Sid.String() + ")")
		if err != nil {
			return nil, err
		}
		rights = &windows.SecurityAttributes{SecurityDescriptor: descriptor}
		rights.Length = uint32(unsafe.Sizeof(*rights))
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, rights, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(handle), path), nil
}

// removeUnused removes the file. Windows refuses it for a file that a run still holds.
func removeUnused(path string) { _ = os.Remove(path) }

func giveName(file *os.File, path, destination string) error {
	from, err := nameOf(path)
	if err != nil {
		return err
	}
	to, err := nameOf(destination)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil { // Windows moves no file that is held like this
		return err
	}
	// Without the flag to replace, a taken name is an error. The move is on the disk when the call returns.
	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.LinkError{Op: "rename", Old: path, New: destination, Err: err}
	}
	return nil
}

// nameOf gives path for a call of Windows, which takes a long path only in its literal form.
func nameOf(path string) (*uint16, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if len(path) >= 240 && path[:2] != `\\` {
		path = `\\?\` + path
	} else if len(path) >= 240 && path[:4] != `\\?\` && path[:4] != `\\.\` {
		path = `\\?\UNC\` + path[2:]
	}
	return windows.UTF16PtrFromString(path)
}
