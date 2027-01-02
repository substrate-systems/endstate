// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const systemName = "darwin"

func describe(c *Computer) {
	c.SystemFolder = "/"
	c.SystemOwn = []string{"Applications", "Library", "System", "Users", "Volumes", "bin", "cores", "dev", "etc", "home", "net", "nix",
		"opt", "private", "sbin", "tmp", "usr", "var"}
	c.Shared = "/Users/Shared"
	if name, err := output("scutil", "--get", "ComputerName"); err == nil && strings.TrimSpace(name) != "" {
		c.Name = strings.TrimSpace(name)
	}
	library := filepath.Join(c.Home, "Library")
	c.Mail = []MailStore{
		{Program: "Apple Mail", Path: filepath.Join(library, "Mail"), Step: "apple_mail_export"},
		{Program: "Thunderbird", Path: filepath.Join(library, "Thunderbird"), Step: "thunderbird_export"},
	}
	c.Clouds = dropboxFolders(filepath.Join(c.Home, ".dropbox", "info.json"))
	c.Clouds = append(c.Clouds, CloudFolder{Service: "iCloud Drive", Path: filepath.Join(library, "Mobile Documents")})
	storage := filepath.Join(library, "CloudStorage")
	if entries, err := os.ReadDir(storage); err == nil {
		for _, entry := range entries {
			service, _, _ := strings.Cut(entry.Name(), "-")
			c.Clouds = append(c.Clouds, CloudFolder{Service: service, Path: filepath.Join(storage, entry.Name())})
		}
	}
	// iCloud can take over these two folders where they are.
	for _, name := range []string{"Desktop", "Documents"} {
		path := filepath.Join(c.Home, name)
		for _, mark := range []string{"com.apple.icloud.desktop", "com.apple.file-provider-domain-id"} {
			if _, err := unix.Getxattr(path, mark, nil); err == nil {
				c.Clouds = append(c.Clouds, CloudFolder{Service: "iCloud Drive", Path: path})
				break
			}
		}
	}
}

func output(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func reportedPlace(*Computer, string) string { return "" }

func listDisks() ([]Disk, error) {
	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	stats := make([]unix.Statfs_t, count+8)
	if count, err = unix.Getfsstat(stats, unix.MNT_NOWAIT); err != nil {
		return nil, err
	}
	var disks []Disk
	for _, stat := range stats[:min(count, len(stats))] {
		path := unix.ByteSliceToString(stat.Mntonname[:])
		if path != "/" && !strings.HasPrefix(path, "/Volumes/") {
			continue
		}
		disk := Disk{Name: filepath.Base(path), Path: path, Writable: stat.Flags&unix.MNT_RDONLY == 0, system: path == "/", block: int64(stat.Bsize),
			FreeBytes: int64(stat.Bavail) * int64(stat.Bsize), TotalBytes: int64(stat.Blocks) * int64(stat.Bsize)}
		disk.FileSystem, disk.ReadableBy = fileSystemNamed(unix.ByteSliceToString(stat.Fstypename[:]))
		if stat.Flags&unix.MNT_LOCAL == 0 {
			disk.Connection = ConnectionNetwork
		} else if answer, err := output("/usr/sbin/diskutil", "info", "-plist", path); err == nil {
			values := diskutilAnswer([]byte(answer))
			disk.Connection, disk.ID, disk.physical = macConnection(values), values["VolumeUUID"], macPhysical(values)
		} else {
			disk.Connection = ConnectionUnknown
		}
		disks = append(disks, disk)
	}
	sortDisks(disks)
	return disks, nil
}

func hasInternetMark(path string) bool {
	size, err := unix.Lgetxattr(path, "com.apple.quarantine", nil)
	return err == nil && size > 0
}

func setInternetMark(path string) error {
	return unix.Setxattr(path, "com.apple.quarantine", fmt.Appendf(nil, "0081;%08x;Endstate;", time.Now().Unix()), 0)
}

// withoutMemory keeps what is written to file out of the memory of the system, so that a
// later look comes from the disk.
func withoutMemory(file *os.File) { _, _ = unix.FcntlInt(file.Fd(), unix.F_NOCACHE, 1) }

// tellsPastMemory gives false: macOS keeps no promise that a read comes from the disk. The
// flag below stops it only from keeping more.
func tellsPastMemory(string) bool { return false }

func openPastMemory(path string) (io.ReadCloser, bool, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false, &os.PathError{Op: "open", Path: path, Err: err}
	}
	_, _ = unix.FcntlInt(uintptr(fd), unix.F_NOCACHE, 1)
	return newAlignedReader(os.NewFile(uintptr(fd), path)), false, nil
}
