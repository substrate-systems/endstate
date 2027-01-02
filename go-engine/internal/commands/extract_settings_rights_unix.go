// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import "os"

// keepForOwnAccount lets only the own account into folder, and reports whether the disk keeps that.
func keepForOwnAccount(folder string) bool {
	_ = os.Chmod(folder, 0o700)
	info, err := os.Stat(folder)
	return err == nil && info.Mode().Perm()&0o077 == 0
}
