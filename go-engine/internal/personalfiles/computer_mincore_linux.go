// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

func mincore(memory, held []byte) error {
	_, _, errno := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&memory[0])), uintptr(len(memory)), uintptr(unsafe.Pointer(&held[0])))
	if errno != 0 {
		return errno
	}
	return nil
}
