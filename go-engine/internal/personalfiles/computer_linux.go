// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const systemName = "linux"

func describe(c *Computer) {
	c.SystemFolder = "/"
	c.NotOpen = func() []ClosedDisk {
		mounts, err := os.ReadFile("/proc/self/mountinfo")
		if err != nil {
			return nil // without it nobody knows which ones are open
		}
		return linuxClosed(systemFiles(mounts))
	}
	c.Mounts = func() (known, now []string) {
		mounted, err := os.ReadFile("/proc/self/mountinfo")
		if err != nil {
			return nil, nil // without it every drive would count as off
		}
		table, _ := os.ReadFile("/etc/fstab")
		return mountsIn(string(table), string(mounted))
	}
	c.SystemOwn = []string{"bin", "boot", "dev", "efi", "etc", "home", "lib", "lib32", "lib64", "libx32", "lost+found", "media", "mnt",
		"nix", "opt", "ostree", "proc", "root", "run", "sbin", "snap", "srv", "sys", "sysroot", "tmp", "usr", "var", "afs"}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(c.Home, ".local", "share")
	}
	for _, mail := range []MailStore{
		{Program: "Thunderbird", Path: filepath.Join(c.Home, ".thunderbird"), Step: "thunderbird_export"},
		{Program: "Thunderbird", Path: filepath.Join(c.Home, ".var", "app", "org.mozilla.Thunderbird", ".thunderbird"), Step: "thunderbird_export"},
		{Program: "Evolution", Path: filepath.Join(data, "evolution", "mail"), Step: "evolution_backup"},
		{Program: "KMail", Path: filepath.Join(data, "local-mail"), Step: "kmail_export"},
	} {
		c.Mail = append(c.Mail, mail)
	}
	c.Clouds = dropboxFolders(filepath.Join(c.Home, ".dropbox", "info.json"))
	if _, err := os.Stat(filepath.Join(c.Home, ".config", "onedrive")); err == nil {
		c.Clouds = append(c.Clouds, CloudFolder{Service: "OneDrive", Path: filepath.Join(c.Home, "OneDrive")})
	}
}

func reportedPlace(c *Computer, id string) string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(c.Home, ".config")
	}
	content, err := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	return userDirs(string(content), c.Home)[id]
}

func systemFiles(mountinfo []byte) linuxFiles {
	return linuxFiles{mountinfo: string(mountinfo), sys: "/sys", labels: "/dev/disk/by-label", ids: "/dev/disk/by-uuid", udev: "/run/udev/data"}
}

func listDisks() ([]Disk, error) {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	disks := linuxDisks(systemFiles(mounts))
	for i := range disks {
		if disks[i].Connection == ConnectionNetwork || disks[i].Connection == ConnectionCloud {
			continue // it can be away, and a question about its room would wait for it
		}
		var stat unix.Statfs_t
		if unix.Statfs(disks[i].Path, &stat) == nil {
			disks[i].block = int64(stat.Bsize)
			disks[i].FreeBytes, disks[i].TotalBytes = int64(stat.Bavail)*int64(stat.Bsize), int64(stat.Blocks)*int64(stat.Bsize)
		}
		disks[i].Writable = disks[i].Writable && unix.Access(disks[i].Path, unix.W_OK) == nil
	}
	sortDisks(disks)
	return disks, nil
}

func hasInternetMark(path string) bool {
	for _, name := range []string{"user.xdg.origin.url", "user.xdg.referrer.url"} {
		if size, err := unix.Lgetxattr(path, name, nil); err == nil && size > 0 {
			return true
		}
	}
	return false
}

// setInternetMark does nothing: no program of Linux warns because of such a mark, and the
// only known one is the address itself, which the list does not hold.
func setInternetMark(string) error { return nil }

func withoutMemory(*os.File) {}

// memoryKind says how a file system answers when a program asks for the bytes of the disk.
type memoryKind int

const (
	// nobodyKnows stands for a file system that can answer from a memory of its own: every one
	// that a program provides (FUSE), and each that the engine does not know.
	nobodyKnows memoryKind = iota
	// readsPast reads straight from the disk when a program asks for it.
	readsPast
	// canForget accepts that request and can still answer from the memory of the system. It
	// gives up what it holds there, and the engine looks whether it did.
	canForget
)

func memoryOf(fileSystem int64) memoryKind {
	switch uint32(fileSystem) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.MSDOS_SUPER_MAGIC, unix.F2FS_SUPER_MAGIC,
		0x2011bab0, // exFAT
		0x7366746e: // NTFS, by the driver ntfs3
		return readsPast
	case unix.BTRFS_SUPER_MAGIC:
		return canForget
	}
	return nobodyKnows
}

func memoryAt(path string) memoryKind {
	var stat unix.Statfs_t
	if unix.Statfs(path, &stat) != nil {
		return nobodyKnows
	}
	return memoryOf(int64(stat.Type))
}

// tellsPastMemory says that a read past the memory is possible at all below folder.
func tellsPastMemory(folder string) bool { return memoryAt(folder) != nobodyKnows }

// openPastMemory reads straight from the disk where that is possible. It always asks the
// system to forget the file first.
func openPastMemory(path string) (io.ReadCloser, bool, error) {
	kind := memoryAt(path)
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false, &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(fd), path)
	forgot := forgotten(file)
	if kind != readsPast {
		return file, kind == canForget && forgot, nil
	}
	direct, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_DIRECT, 0)
	if err == nil {
		_ = file.Close()
		return newAlignedReader(os.NewFile(uintptr(direct), path)), true, nil
	}
	if !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.ENOTSUP) {
		_ = file.Close()
		return nil, false, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return file, forgot, nil
}

func forgotten(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	if info.Size() == 0 {
		return true
	}
	fd := int(file.Fd())
	if unix.Fsync(fd) != nil || unix.Fadvise(fd, 0, 0, unix.FADV_DONTNEED) != nil {
		return false
	}
	const window = 1 << 30
	page := int64(os.Getpagesize())
	for offset := int64(0); offset < info.Size(); offset += window {
		length := min(window, info.Size()-offset)
		memory, err := unix.Mmap(fd, offset, int(length), unix.PROT_READ, unix.MAP_SHARED)
		if err != nil {
			return false
		}
		held := make([]byte, (length+page-1)/page)
		err = mincore(memory, held)
		_ = unix.Munmap(memory)
		if err != nil {
			return false
		}
		for _, h := range held {
			if h&1 != 0 {
				return false
			}
		}
	}
	return true
}
