// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"crypto/rand"
	"errors"
	"fmt"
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

// What a test cannot have: a disk of another kind.
var diskKeeps = keepsRights

// keepsRights refuses a disk on which the rights of the open file do not keep other accounts out: one that
// keeps no rights, as FAT and exFAT, and a network folder, where another computer decides.
func keepsRights(file windows.Handle) error {
	var disk uint32
	if err := windows.GetVolumeInformationByHandle(file, nil, 0, nil, nil, &disk, nil, 0); err != nil {
		return fmt.Errorf("%w: %w", errDisk, err)
	}
	if disk&windows.FILE_PERSISTENT_ACLS == 0 {
		return errDisk
	}
	const byVolume = 1 // VOLUME_NAME_GUID of Windows. Only a disk of this computer has such a name.
	if _, err := windows.GetFinalPathNameByHandle(file, nil, 0, byVolume); err != nil {
		return fmt.Errorf("%w: %w", errDisk, err)
	}
	return nil
}

var errOtherOwner = fmt.Errorf("%w: the folder belongs to another account", ErrNotPrivate)

// KeepFolder closes the empty folder at path, and what comes into it later, to all but this person, the system
// and the administrators, for a command that writes more than one file. undo gives a folder the rights back that
// it had. The owner of a folder can always change its rights. So one that this run did not make is refused when
// it belongs to somebody else.
func KeepFolder(path string, made bool) (undo func(), err error) {
	refuse := func(why error) (func(), error) {
		if !errors.Is(why, ErrNotPrivate) {
			why = fmt.Errorf("%w: %w", ErrNotPrivate, why)
		}
		return nil, &os.PathError{Op: "protect", Path: path, Err: why}
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return refuse(err)
	}
	folder, err := openRights(path)
	if err != nil {
		return refuse(err)
	}
	defer func() { _ = windows.CloseHandle(folder) }()
	undo = func() {}
	if !made {
		before, err := windows.GetSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return refuse(err)
		}
		owner, _, err := before.Owner()
		if err != nil {
			return refuse(err)
		}
		if !mayOwn(owner, user.User.Sid) {
			return refuse(errOtherOwner)
		}
		control, _, err := before.Control()
		if err != nil {
			return refuse(err)
		}
		undo = func() {
			inherits := windows.SECURITY_INFORMATION(windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
			if control&windows.SE_DACL_PROTECTED != 0 {
				inherits = windows.PROTECTED_DACL_SECURITY_INFORMATION
			}
			if folder, err := openRights(path); err == nil {
				_ = setRights(folder, before, inherits)
				_ = windows.CloseHandle(folder)
			}
		}
	}
	own, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return refuse(err)
	}
	if err = setRights(folder, own, windows.PROTECTED_DACL_SECURITY_INFORMATION); err == nil {
		err = diskKeeps(folder)
	}
	if err != nil {
		undo()
		return refuse(err)
	}
	return undo, nil
}

// openRights opens the folder at path itself, never the target of a link, for its rights.
func openRights(path string) (windows.Handle, error) {
	name, err := nameOf(path)
	if err != nil {
		return 0, err
	}
	const everyUse = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	return windows.CreateFile(&name[0], windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_READ_ATTRIBUTES, everyUse, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

func setRights(folder windows.Handle, to *windows.SECURITY_DESCRIPTOR, inherits windows.SECURITY_INFORMATION) error {
	rights, _, err := to.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(folder, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|inherits, nil, nil, rights, nil)
}

// mayOwn says that owner is this person, or one of those who get every right in KeepFolder too.
func mayOwn(owner, person *windows.SID) bool {
	return owner != nil && (owner.Equals(person) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid))
}

// createHeld makes a new file that nobody else can open or remove until it is closed. A private one
// takes no rights from its folder: only this person, the system and the administrators have any. On a disk
// where that does not hold, it is refused. With mayVanish, Windows removes the file when it is closed or the
// program ends, until giveName keeps it. A disk that cannot do that gets an ordinary file.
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
	if private {
		if err := diskKeeps(handle); err != nil {
			_ = removeAtEnd(handle, true) // wherever the file is
			_ = made.file.Close()
			_ = os.Remove(path) // on a disk that cannot do that
			return held{}, &os.PathError{Op: "protect", Path: path, Err: err}
		}
	}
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
