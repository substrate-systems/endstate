// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// computerStart gives a value that changes with each start of the computer, or "". It is the time of
// the start as the clock said it then. When somebody sets the clock, Windows moves that time and
// remembers by how much, so the difference stays.
func computerStart() string {
	var times struct { // SYSTEM_TIMEOFDAY_INFORMATION
		start, now, zone int64
		zoneID, _        uint32
		moved, slept     int64
	}
	if windows.NtQuerySystemInformation(windows.SystemTimeOfDayInformation, unsafe.Pointer(&times), uint32(unsafe.Sizeof(times)), nil) != nil || times.start == 0 {
		return ""
	}
	return strconv.FormatInt(times.start-times.moved, 16)
}
