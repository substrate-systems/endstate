// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// createNameless makes a file that is in no folder yet, and returns nil when the disk cannot do that.
func createNameless(folder string, mode os.FileMode) *os.File {
	number, err := unix.Open(folder, unix.O_TMPFILE|unix.O_RDWR|unix.O_CLOEXEC, uint32(mode))
	if err != nil {
		return nil
	}
	file := os.NewFile(uintptr(number), "the unfinished file in "+folder)
	if _, err := os.Stat(pathOf(file)); err != nil { // it would get no name later
		_ = file.Close()
		return nil
	}
	return file
}

// pathOf is the way to an open file that has no name.
func pathOf(file *os.File) string { return fmt.Sprintf("/proc/self/fd/%d", file.Fd()) }

// giveNameless gives the file a name, and refuses one that is taken.
func giveNameless(file *os.File, name string) error {
	return unix.Linkat(unix.AT_FDCWD, pathOf(file), unix.AT_FDCWD, name, unix.AT_SYMLINK_FOLLOW)
}

// The calls that hideAt needs. noKey stands for a key that does nothing.
const (
	getTerminal          = unix.TCGETS
	setTerminal          = unix.TCSETS
	setTerminalAndForget = unix.TCSETSF
	noKey                = 0
)

var suspendKeys = []int{unix.VSUSP}

// refuseMemoryCopies is for a system that hands the copy to another program: the limit of zero does not stop
// that (core(5)). It also keeps other programs of the person out of the memory.
func refuseMemoryCopies() { _ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0) }

// dropAccessList has nothing to do: the mode of a new file limits what its folder passes on.
func dropAccessList(*os.File, string) error { return nil }

// givesOneOwner names the disks that say nothing about an account. Others can give everything one owner too,
// for example a network folder, but the system does not tell which of them do.
func givesOneOwner(disk *unix.Statfs_t) bool {
	return disk.Type == unix.MSDOS_SUPER_MAGIC || disk.Type == unix.EXFAT_SUPER_MAGIC
}

func renameNoReplace(folder int, from, to string) error {
	return unix.Renameat2(folder, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
}
