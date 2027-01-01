// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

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

// givesOneOwner names the disks that say nothing about an account. Others can give everything one owner too,
// for example a network folder, but the system does not tell which of them do.
func givesOneOwner(disk *unix.Statfs_t) bool {
	return disk.Type == unix.MSDOS_SUPER_MAGIC || disk.Type == unix.EXFAT_SUPER_MAGIC
}

// givesNoModes is true for each disk: nobody but root can lock a folder against its owner here. So only a disk
// that sets no modes refuses one, for example a disk of Windows, or one that a server decides about.
func givesNoModes(*unix.Statfs_t) bool { return true }

// mounter is the account that mounted the disk. Only root can do that here, except with FUSE. When a service
// of the desktop mounts something for an account, the system says root and does not know who asked.
func mounter(place *os.File) (int, error) {
	var disk unix.Statfs_t
	if err := again(func() error { return unix.Fstatfs(int(place.Fd()), &disk) }); err != nil {
		return 0, err
	}
	if disk.Type != unix.FUSE_SUPER_MAGIC {
		return 0, nil
	}
	about, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", place.Fd()))
	if err != nil {
		return 0, err
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return 0, err
	}
	return fuseUser(string(about), string(mounts))
}

// fuseUser finds the mount of an open folder by its number, and the account in the options of its disk. FUSE
// names none only where no account but root can mount it: that is how a virtual machine shares a folder.
func fuseUser(about, mounts string) (int, error) {
	_, number, _ := strings.Cut(about, "mnt_id:")
	number, _, _ = strings.Cut(strings.TrimSpace(number), "\n")
	for line := range strings.Lines(mounts) {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != number {
			continue
		}
		for option := range strings.SplitSeq(fields[len(fields)-1], ",") {
			if user, named := strings.CutPrefix(option, "user_id="); named {
				return strconv.Atoi(user)
			}
		}
		return 0, nil
	}
	return 0, errors.New("the system does not say who connected the disk")
}

// searchOnly opens a folder that may be used and not listed.
const searchOnly = unix.O_PATH

func renameNoReplace(folder int, from string, target int, to string) error {
	return unix.Renameat2(folder, from, target, to, unix.RENAME_NOREPLACE)
}
