// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import "golang.org/x/sys/unix"

// computerStart gives a value that changes with each start of the computer, or "".
func computerStart() string {
	id, _ := unix.Sysctl("kern.bootsessionuuid")
	return id
}
