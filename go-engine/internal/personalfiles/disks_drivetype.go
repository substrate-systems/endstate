// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// The answers of GetDriveTypeW and the buses of STORAGE_BUS_TYPE that matter here.
const (
	driveRemovable = 2
	driveFixed     = 3
	driveRemote    = 4

	bus1394   = 4
	busUSB    = 7
	busSD     = 12
	busMMC    = 13
	busSpaces = 16 // several disks that Windows shows as one
	noBus     = -1 // the drive does not say how it is connected
)

// windowsPhysical reads the number of the disk with a volume from the answer of
// IOCTL_STORAGE_GET_DEVICE_NUMBER. It is "" when several disks can stand behind the volume.
func windowsPhysical(bus int, answer []byte) string {
	const deviceDisk = 7
	if bus <= 0 || bus == busSpaces || len(answer) < 8 || binary.LittleEndian.Uint32(answer) != deviceDisk {
		return ""
	}
	number := binary.LittleEndian.Uint32(answer[4:])
	if number == 1<<32-1 {
		return ""
	}
	return strconv.FormatUint(uint64(number), 10)
}

// windowsConnection tells how a drive is connected. Windows calls an external hard disk
// "fixed", so the bus decides. A drive without a bus is one that a program makes, and a
// cloud drive with a letter is such a drive.
func windowsConnection(driveType uint32, bus int, label string) string {
	if driveType == driveRemote {
		return ConnectionNetwork
	}
	if driveType != driveRemovable && driveType != driveFixed {
		return ConnectionUnknown
	}
	switch bus {
	case busUSB, bus1394, busSD, busMMC:
		return ConnectionExternal
	case noBus, 0, 14, 15: // unknown, virtual, a virtual disk in a file
		if strings.Contains(strings.ToLower(label), "drive") || strings.Contains(strings.ToLower(label), "cloud") {
			return ConnectionCloud
		}
		return ConnectionUnknown
	}
	if driveType == driveRemovable {
		return ConnectionExternal
	}
	return ConnectionInternal
}
