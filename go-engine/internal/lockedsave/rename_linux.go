// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// createNameless makes a file that is in no folder yet, and returns nil when the disk cannot do that.
func createNameless(in int, folder string, mode os.FileMode) *os.File {
	number, err := unix.Openat(in, folder, unix.O_TMPFILE|unix.O_RDWR|unix.O_CLOEXEC, uint32(mode))
	if err != nil {
		return nil
	}
	file := os.NewFile(uintptr(number), "the unfinished file")
	if _, err := os.Stat(pathOf(file)); err != nil { // it would get no name later
		_ = file.Close()
		return nil
	}
	return file
}

// pathOf is the way to an open file that has no name.
func pathOf(file *os.File) string { return fmt.Sprintf("/proc/self/fd/%d", file.Fd()) }

// giveNameless gives the file a name, and refuses one that is taken.
func giveNameless(file *os.File, target int, name string) error {
	return unix.Linkat(unix.AT_FDCWD, pathOf(file), target, name, unix.AT_SYMLINK_FOLLOW)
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

// hasAccessList needs no look here either, for the same reason.
func hasAccessList(*os.File) (bool, error) { return false, nil }

// zfs has no name in package unix.
const zfs = 0x2fc12fc1

// keepsRights refuses a disk on which the owner and the mode of a file do not keep other accounts out. No
// device of this computer is behind a network folder, or behind a folder that a virtual machine or Linux on
// Windows shows. A few disks of this computer have none either. With FUSE a program of some account says who
// gets in, and the system does not tell whether its files are on another computer. Only root can mount
// anything else, so nobody has to ask who did it. But when a service of the desktop mounts a disk for an
// account, the system says root, and does not know who asked.
func keepsRights(made *unix.Stat_t, disk *unix.Statfs_t) error {
	switch uint32(disk.Type) {
	case unix.FUSE_SUPER_MAGIC:
		return errDisk
	case unix.BTRFS_SUPER_MAGIC, unix.BCACHEFS_SUPER_MAGIC, zfs, unix.OVERLAYFS_SUPER_MAGIC, unix.ECRYPTFS_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.RAMFS_MAGIC:
		return nil
	}
	if unix.Major(uint64(made.Dev)) == 0 {
		return errDisk
	}
	return nil
}

// searchOnly opens a folder that may be used and not listed.
const searchOnly = unix.O_PATH

func renameNoReplace(folder int, from string, target int, to string) error {
	return unix.Renameat2(folder, from, target, to, unix.RENAME_NOREPLACE)
}
