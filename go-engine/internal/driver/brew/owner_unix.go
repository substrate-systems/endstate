// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package brew

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// ownedByMe says that the file at path belongs to this account.
func ownedByMe(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid()
}

// mayChange says that this account may add files to folder and take them away.
func mayChange(folder string) bool { return unix.Access(folder, unix.W_OK|unix.X_OK) == nil }
