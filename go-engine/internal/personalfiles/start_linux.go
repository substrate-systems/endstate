// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"os"
	"strings"
)

const bootFile = "/proc/sys/kernel/random/boot_id"

// computerStart gives a value that changes with each start of the computer, or "".
func computerStart() string {
	id, _ := os.ReadFile(bootFile)
	return strings.TrimSpace(string(id))
}
