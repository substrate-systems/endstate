// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// connectionOf names the time since the disk with folder was connected, or gives "" when
// nobody can say it for certain. Linux counts each disk that appears, and never gives a number
// twice before the next start of the computer. With another number, everything that the system
// and a driver outside of it remembered of the disk is gone.
//
// The number of a mount would not do: a second mount of the same disk keeps the memory of the
// first one alive.
func connectionOf(folder string) string {
	var stat unix.Stat_t
	if unix.Stat(folder, &stat) != nil {
		return ""
	}
	return connectionIn("/sys", "/proc/sys/kernel/random/boot_id", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev)))
}

func connectionIn(sys, bootFile string, major, minor uint32) string {
	device, err := filepath.EvalSymlinks(filepath.Join(sys, "dev", "block", fmt.Sprintf("%d:%d", major, minor)))
	if err != nil {
		return "" // no disk stands behind this file system
	}
	if exists(filepath.Join(device, "partition")) {
		device = filepath.Dir(device)
	}
	sequence, err := os.ReadFile(filepath.Join(device, "diskseq"))
	if err != nil {
		return "" // older than Linux 5.15
	}
	number, err := strconv.ParseUint(strings.TrimSpace(string(sequence)), 10, 64)
	if err != nil || number == 0 {
		return ""
	}
	boot, err := os.ReadFile(bootFile)
	if err != nil || len(strings.TrimSpace(string(boot))) < 32 {
		return ""
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %d", strings.TrimSpace(string(boot)), number))
	return hex.EncodeToString(sum[:16])
}
