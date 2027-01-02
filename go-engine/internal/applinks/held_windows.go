// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// holdFolder opens a folder so that nobody else can rename or delete it. A link at path is what it opens,
// and not what the link leads to.
func holdFolder(path string) (*os.File, error) {
	return hold(path, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE|windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_FLAG_BACKUP_SEMANTICS)
}

// holdFile opens a file so that nobody else can write, rename or delete it. It fails while somebody does.
func holdFile(path string) (*os.File, error) {
	return hold(path, windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ, 0)
}

// holdToRead is holdFile for Windows itself, which reads the file too while it checks the signature.
func holdToRead(path string) (*os.File, error) {
	return hold(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, 0)
}

func hold(path string, access, share, flags uint32) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, access, share, nil, windows.OPEN_EXISTING, flags|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(handle), path), nil
}

// moveHeld gives an open file or folder another path on the same drive, and replaces nothing there.
func moveHeld(held *os.File, to string) error {
	name, err := windows.UTF16FromString(to)
	if err != nil {
		return err
	}
	type renameInfo struct { // FILE_RENAME_INFO
		replace uint32
		root    windows.Handle
		length  uint32 // of the name in bytes, without the 0 at its end
		name    [1]uint16
	}
	size := unsafe.Offsetof(renameInfo{}.name) + 2*uintptr(len(name))
	buffer := make([]uint64, size/8+1)
	info := (*renameInfo)(unsafe.Pointer(&buffer[0]))
	info.length = uint32(2 * (len(name) - 1))
	copy(unsafe.Slice(&info.name[0], len(name)), name)
	err = windows.SetFileInformationByHandle(windows.Handle(held.Fd()), windows.FileRenameInfo, (*byte)(unsafe.Pointer(&buffer[0])), uint32(size))
	if err != nil {
		return &os.LinkError{Op: "rename", Old: held.Name(), New: to, Err: err}
	}
	return nil
}

// deleteHeld deletes an open file or an empty folder as soon as it is closed.
func deleteHeld(held *os.File) error {
	yes := byte(1)
	return windows.SetFileInformationByHandle(windows.Handle(held.Fd()), windows.FileDispositionInfo, &yes, 1)
}

// deleteEmpty deletes a folder without anything in it, and nothing else.
func deleteEmpty(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.RemoveDirectory(name)
}
