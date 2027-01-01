// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/windows"
)

// canMakeFile says before the question for a password why no file can come into folder. Only a try
// tells. The file is empty, and Windows removes it when it is closed.
func canMakeFile(folder string) error {
	path := filepath.Join(folder, ".endstate-try-"+strings.ToLower(rand.Text())+".tmp")
	made, err := createHeld(nil, path, false, true)
	if err != nil {
		return err
	}
	err = made.file.Close()
	if !made.dies {
		err = os.Remove(path)
	}
	return err
}

// holdPlace has nothing to hold: createHeld gives the file its rights in the same step in which it makes it.
func holdPlace(string) (*os.File, error) { return nil, nil }

// createHeld makes a new file that nobody else can open or remove until it is closed. A private one
// takes no rights from its folder: only this person, the system and the administrators have any. A
// disk that knows no rights ignores this. With mayVanish, Windows removes the file when it is closed or
// the program ends, until giveName keeps it. A disk that cannot do that gets an ordinary file.
func createHeld(_ *os.File, path string, private, mayVanish bool) (held, error) {
	name, err := nameOf(path)
	if err != nil {
		return held{}, err
	}
	var rights *windows.SecurityAttributes
	if private {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return held{}, err
		}
		descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + user.User.Sid.String() + ")")
		if err != nil {
			return held{}, err
		}
		rights = &windows.SecurityAttributes{SecurityDescriptor: descriptor}
		rights.Length = uint32(unsafe.Sizeof(*rights))
	}
	handle, err := windows.CreateFile(&name[0], windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE, 0, rights, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return held{}, &os.PathError{Op: "open", Path: path, Err: err}
	}
	made := held{file: os.NewFile(uintptr(handle), path), path: path}
	made.dies = mayVanish && removeAtEnd(handle, true) == nil
	return made, nil
}

// removeAtEnd says whether Windows removes the file when the last hold on it ends.
func removeAtEnd(handle windows.Handle, remove bool) error {
	disposition := []byte{0}
	if remove {
		disposition[0] = 1
	}
	return windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, &disposition[0], 1)
}

// renameHeld gives an open file a new name, and refuses one that is taken.
func renameHeld(handle windows.Handle, path string) error {
	name, err := nameOf(path)
	if err != nil {
		return err
	}
	// FILE_RENAME_INFO of Windows. A zero for replace refuses a taken name.
	type information struct {
		replace uint32
		root    windows.Handle
		length  uint32 // in bytes, without the zero at the end
		name    [1]uint16
	}
	size := unsafe.Offsetof(information{}.name) + uintptr(len(name))*2
	size = max(size, unsafe.Sizeof(information{}))
	buffer := make([]uint64, (size+7)/8) // on the border that the handle needs
	info := (*information)(unsafe.Pointer(&buffer[0]))
	info.length = uint32(len(name)-1) * 2
	copy(unsafe.Slice(&info.name[0], len(name)), name)
	return windows.SetFileInformationByHandle(handle, windows.FileRenameInfo, (*byte)(unsafe.Pointer(&buffer[0])), uint32(size))
}

func (*held) remove(path string) error { return os.Remove(path) }

func (*output) removeFolder() {} // a file has no folder of its own here

// removeUnused removes the file. Windows refuses it for a file that a run still holds.
func removeUnused(path string) { _ = os.Remove(path) }

// removeUnusedFolder removes what a run on another system left on this disk.
func removeUnusedFolder(path string) {
	removeUnused(filepath.Join(path, unfinished))
	_ = os.Remove(path) // only when it is empty
}

func (o *output) giveName() error {
	handle := windows.Handle(o.file.Fd())
	if o.dies { // Windows renames no file that it is about to remove
		if err := removeAtEnd(handle, false); err != nil {
			return &os.PathError{Op: "keep", Path: o.path, Err: err}
		}
		o.dies, o.names = false, []string{o.path}
	}
	// The file is held all the time, so no other program can come between.
	if err := renameHeld(handle, o.destination); err != nil {
		return &os.LinkError{Op: "rename", Old: o.path, New: o.destination, Err: err}
	}
	o.names = []string{o.destination}
	return checkpoint.Flush(func() error { return syncFile(o.file) })
}

// nameOf gives path, with a zero at the end, for a call of Windows, which takes a long path only in its
// literal form.
func nameOf(path string) ([]uint16, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if len(path) >= 240 && path[:2] != `\\` {
		path = `\\?\` + path
	} else if len(path) >= 240 && path[:4] != `\\?\` && path[:4] != `\\.\` {
		path = `\\?\UNC\` + path[2:]
	}
	return windows.UTF16FromString(path)
}
