// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build darwin

package safepath

import (
	"os"
	"syscall"
)

const dataless = 0x40000000 // SF_DATALESS of sys/stat.h

func leadsElsewhere(_ string, info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

func cloudOnly(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && !info.IsDir() && stat.Flags&dataless != 0
}

func isFile(info os.FileInfo) bool { return info.Mode().IsRegular() }
