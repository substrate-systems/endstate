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

// dropScript and lookScript work in the folder whose numbers are $0, and not in one that is at its path by now:
// the folder that a program is in cannot become another one. $1 is a name in it.
const (
	dropScript = inThatFolder + `
/bin/chmod -h -N "$1"` + lookScriptEnd
	lookScript = inThatFolder + lookScriptEnd

	inThatFolder  = `[ "$(/usr/bin/stat -f %d:%i .)" = "$0" ] || exit 1`
	lookScriptEnd = `
/bin/ls -lde "$1"`
)

// dropAccessList takes away the entries that name got from the folder around it: the open folder itself,
// which is ".", or a file in it. The modes 0700 and 0600 do not stop them. A disk that knows no such entries
// can refuse the call, and lists none.
func dropAccessList(folder *os.File, name string) error {
	listed, err := runIn(folder, dropScript, name)
	if err == nil && listed {
		err = &os.PathError{Op: "protect", Path: folder.Name(), Err: errAccessList}
	}
	return err
}

// hasAccessList reports whether the open folder has such entries, and changes none.
func hasAccessList(folder *os.File) (bool, error) { return runIn(folder, lookScript, ".") }

// runIn runs script, and reports whether name has entries after it.
func runIn(folder *os.File, script, name string) (listed bool, err error) {
	refuse := func(why error) error { return &os.PathError{Op: "protect", Path: folder.Name(), Err: why} }
	var own unix.Stat_t
	if err := again(func() error { return unix.Fstat(int(folder.Fd()), &own) }); err != nil {
		return false, refuse(err)
	}
	command := exec.Command("/bin/sh", "-c", script, fmt.Sprintf("%d:%d", uint32(own.Dev), own.Ino), name)
	command.Dir = folder.Name()
	list, err := command.Output()
	if err != nil {
		return false, refuse(errors.Join(errNotOwn, err))
	}
	return strings.Contains(string(list), "\n 0: "), nil
}

var errOtherDisk = fmt.Errorf("%w: another account connected the disk of this folder", ErrNotPrivate)

// keepsRights refuses a disk on which the owner and the mode of a file do not keep other accounts out: a
// network folder, and one that ignores who owns a file. FAT and exFAT know no owner, and name the account
// that asks. Any account can also mount a disk image here. Its owner can read all that is in the image,
// whatever the disk says about the files. For a disk that somebody plugs in, the system names root.
func keepsRights(_ *unix.Stat_t, disk *unix.Statfs_t) error {
	kind := unix.ByteSliceToString(disk.Fstypename[:])
	switch {
	case disk.Owner != 0 && int(disk.Owner) != account():
		return errOtherDisk
	case disk.Flags&unix.MNT_LOCAL == 0, disk.Flags&unix.MNT_IGNORE_OWNERSHIP != 0, kind == "msdos", kind == "exfat":
		return errDisk
	}
	return nil
}

// searchOnly is O_SEARCH of this system: it opens a folder that may be used and not listed.
const searchOnly = 0x40000000 | unix.O_DIRECTORY

func refuseMemoryCopies() {} // the limit of zero is enough here

// This system makes no file without a name.
func createNameless(int, string, os.FileMode) *os.File { return nil }
func pathOf(file *os.File) string                      { return file.Name() }
func giveNameless(*os.File, int, string) error         { return unix.ENOTSUP }

func renameNoReplace(folder int, from string, target int, to string) error {
	return unix.RenameatxNp(folder, from, target, to, unix.RENAME_EXCL)
}
