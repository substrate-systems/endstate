// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"os"
	"slices"
)

// absence says that a place cannot give its files now.
type absence struct {
	is    bool // the zero value stands for a place that is there
	away  bool // it can have files that nobody sees now
	empty bool // the folder is there, without a file
}

// notThere looks whether a place is missing. A folder on which the system mounts a drive stays
// there when the drive is off, and is empty then. So an empty usual folder counts as missing when
// its drive is known and off, or when it lies out of the home folder and on no drive.
func (c *Computer) notThere(root sourceRoot) absence {
	drive, mounted := c.driveOf(root.path)
	isOff := drive != "" && !mounted
	if placeAway(root.path) {
		return absence{is: true, away: isOff || c.leavesHome(root.shown)}
	}
	if c.Mounts == nil || root.place == addedID || mounted || !isOff && !c.leavesHome(root.shown) || !withoutFiles(root.path) {
		return absence{}
	}
	return absence{is: true, away: true, empty: true}
}

// driveOf gives the folder of the nearest volume above path, and whether it is mounted. The
// volume with the home folder is none of them.
func (c *Computer) driveOf(path string) (drive string, mounted bool) {
	if c.Mounts == nil {
		return "", false
	}
	known, now := c.Mounts()
	home := resolvedPath(c.Home)
	for i, mount := range slices.Concat(now, known) { // the mounted ones first, because they can be in both
		if mount = resolvedPath(mount); within(mount, path) && !within(mount, home) && len(mount) > len(drive) {
			drive, mounted = mount, i < len(now)
		}
	}
	return drive, mounted
}

// withoutFiles says that a folder that can be read has nothing but files of the system.
func withoutFiles(folder string) bool {
	return eachEntry(folder, func(entry os.DirEntry) error {
		if systemFile(entry.Name()) {
			return nil
		}
		return errStop
	}) == nil
}
