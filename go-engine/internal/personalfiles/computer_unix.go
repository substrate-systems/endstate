// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package personalfiles

import (
	"errors"
	"os"
	"os/user"
	"syscall"

	"golang.org/x/sys/unix"
)

func accountName() string {
	current, err := user.Current()
	if err != nil {
		return ""
	}
	if current.Name != "" {
		return current.Name
	}
	return current.Username
}

// volumeOf gives a value that two paths share when they are on one volume.
func volumeOf(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	return volumeOfInfo(path, info), nil
}

func volumeOfInfo(_ string, info os.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return string(unixDevice(stat))
	}
	return ""
}

func unixDevice(stat *syscall.Stat_t) []byte {
	device := uint64(stat.Dev)
	out := make([]byte, 0, 8)
	for ; device > 0; device >>= 8 {
		out = append(out, byte(device))
	}
	return append(out, '.')
}

func usedByAnother(err error) bool {
	return errors.Is(err, unix.EBUSY) || errors.Is(err, unix.ETXTBSY) || errors.Is(err, unix.EAGAIN)
}

func noRoom(err error) bool { return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT) }

func tooLarge(err error) bool { return errors.Is(err, unix.EFBIG) }

func otherVolume(err error) bool { return errors.Is(err, unix.EXDEV) }

// noHardLinks says that a volume cannot give a name without the risk to replace a file.
func noHardLinks(err error) bool {
	return errors.Is(err, unix.EPERM) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EMLINK)
}

func hiddenByAttribute(os.DirEntry) bool { return false }

func nameTooLong(err error) bool { return errors.Is(err, unix.ENAMETOOLONG) }
