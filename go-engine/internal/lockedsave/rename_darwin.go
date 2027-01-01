// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/unix"
)

// The calls that hideAt needs. noKey stands for a key that does nothing.
const (
	getTerminal          = unix.TIOCGETA
	setTerminal          = unix.TIOCSETA
	setTerminalAndForget = unix.TIOCSETAF
	noKey                = 0xff
)

// suspendKeys are Ctrl-Z and Ctrl-Y, which stops at the next read.
var suspendKeys = []int{unix.VSUSP, unix.VDSUSP}

var errAccessList = fmt.Errorf("%w: its access list stays", ErrNotPrivate)

// dropScript works in the folder whose numbers are $0, and not in one that is at its path by now: the folder
// that a program is in cannot become another one. $1 is a name in it.
const dropScript = `[ "$(/usr/bin/stat -f %d:%i .)" = "$0" ] || exit 1
/bin/chmod -h -N "$1"
/bin/ls -lde "$1"`

// dropAccessList takes away the entries that name got from the folder around it: the open folder itself,
// which is ".", or a file in it. The modes 0700 and 0600 do not stop them. A disk that knows no such entries
// can refuse the call, and lists none.
func dropAccessList(folder *os.File, name string) error {
	refuse := func(why error) error { return &os.PathError{Op: "protect", Path: folder.Name(), Err: why} }
	var own unix.Stat_t
	if err := again(func() error { return unix.Fstat(int(folder.Fd()), &own) }); err != nil {
		return refuse(err)
	}
	command := exec.Command("/bin/sh", "-c", dropScript, fmt.Sprintf("%d:%d", uint32(own.Dev), own.Ino), name)
	command.Dir = folder.Name()
	list, err := command.Output()
	if err != nil {
		return refuse(errors.Join(errNotOwn, err))
	}
	if strings.Contains(string(list), "\n 0: ") {
		return refuse(errAccessList)
	}
	return nil
}

// givesOneOwner names the disks that say nothing about an account: FAT and exFAT, and each one that the
// system mounted so that it ignores who owns a file.
func givesOneOwner(disk *unix.Statfs_t) bool {
	kind := unix.ByteSliceToString(disk.Fstypename[:])
	return disk.Flags&unix.MNT_IGNORE_OWNERSHIP != 0 || kind == "msdos" || kind == "exfat"
}

func refuseMemoryCopies() {} // the limit of zero is enough here

// This system makes no file without a name.
func createNameless(string, os.FileMode) *os.File { return nil }
func pathOf(file *os.File) string                 { return file.Name() }
func giveNameless(*os.File, string) error         { return unix.ENOTSUP }

func renameNoReplace(folder int, from, to string) error {
	return unix.RenameatxNp(folder, from, unix.AT_FDCWD, to, unix.RENAME_EXCL)
}
