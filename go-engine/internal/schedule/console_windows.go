// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// fromConsolePage decodes the code page of the console of this computer.
func fromConsolePage(out []byte) string {
	const oem = 1 // CP_OEMCP
	page, err := windows.GetConsoleOutputCP()
	if err != nil || page == 0 {
		page = oem
	}
	size, err := windows.MultiByteToWideChar(page, 0, &out[0], int32(len(out)), nil, 0)
	if err != nil || size == 0 {
		return string(out)
	}
	units := make([]uint16, size)
	if _, err := windows.MultiByteToWideChar(page, 0, &out[0], int32(len(out)), &units[0], size); err != nil {
		return string(out)
	}
	return string(utf16.Decode(units))
}
