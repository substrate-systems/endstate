// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import "strings"

// The answers of GetDriveTypeW and the buses of STORAGE_BUS_TYPE that matter here.
const (
	driveRemovable = 2
	driveFixed     = 3
	driveRemote    = 4

	bus1394 = 4
	busUSB  = 7
	busSD   = 12
	busMMC  = 13
	noBus   = -1 // the drive does not say how it is connected
)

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
