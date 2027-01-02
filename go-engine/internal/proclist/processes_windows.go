// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package proclist

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// List gives the programs that run now. The list of the system has the start time of each of them,
// for which nobody has to open the program.
func List() ([]Process, error) {
	size := uint32(1 << 20)
	for range 10 {
		// The entries need the alignment of a pointer.
		words := make([]uintptr, size/uint32(unsafe.Sizeof(uintptr(0))))
		var needed uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&words[0]), size, &needed)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			size = max(size, needed) + 1<<18 // more programs can start meanwhile
			continue
		}
		if err != nil {
			return nil, err
		}
		return entries(unsafe.Pointer(&words[0])), nil
	}
	return nil, errors.New("the list of programs does not stop growing")
}

func entries(at unsafe.Pointer) (list []Process) {
	for {
		entry := (*windows.SYSTEM_PROCESS_INFORMATION)(at)
		// The first entry stands for the idle time of the processor. One without threads has ended.
		if entry.UniqueProcessID != 0 && entry.NumberOfThreads > 0 {
			list = append(list, Process{
				ID: int(entry.UniqueProcessID), Parent: int(entry.InheritedFromUniqueProcessID),
				Born: uint64(entry.CreateTime), Name: entry.ImageName.String(), Service: entry.SessionID == 0,
			})
		}
		if entry.NextEntryOffset == 0 {
			return list
		}
		at = unsafe.Add(at, entry.NextEntryOffset)
	}
}

// Path gives the file of a program, or an empty text when the system does not say it.
func Path(id int) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(id))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	path := make([]uint16, windows.MAX_LONG_PATH)
	length := uint32(len(path))
	if windows.QueryFullProcessImageName(process, 0, &path[0], &length) != nil {
		return ""
	}
	return windows.UTF16ToString(path[:length])
}

// Boot is empty: Born is a time of the calendar here, so it needs no name of this start.
func Boot() string { return "" }

// timeOfDay is SYSTEM_TIMEOFDAY_INFORMATION of winternl.h.
type timeOfDay struct {
	BootTime, CurrentTime, TimeZoneBias int64
	TimeZoneID, Reserved                uint32
	BootTimeBias, SleepTimeBias         uint64
}

// ComputerStarted says when the computer started last. After it was switched off and on with the
// fast start, Windows still gives the time of the start before.
func ComputerStarted() (time.Time, error) {
	var now timeOfDay
	const systemTimeOfDayInformation = 3
	if err := windows.NtQuerySystemInformation(systemTimeOfDayInformation, unsafe.Pointer(&now), uint32(unsafe.Sizeof(now)), nil); err != nil {
		return time.Time{}, err
	}
	if now.BootTime <= 0 {
		return time.Time{}, errors.New("the system does not say when it started")
	}
	filetime := windows.Filetime{LowDateTime: uint32(now.BootTime), HighDateTime: uint32(now.BootTime >> 32)}
	return time.Unix(0, filetime.Nanoseconds()), nil
}
