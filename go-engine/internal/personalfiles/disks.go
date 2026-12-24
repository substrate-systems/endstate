// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"path/filepath"
	"slices"
	"strings"
)

// How a disk is connected.
const (
	ConnectionExternal = "external" // a cable or a card reader
	ConnectionInternal = "internal"
	ConnectionNetwork  = "network"
	ConnectionCloud    = "cloud"
	ConnectionUnknown  = "unknown"
)

// Disk is one mounted volume.
type Disk struct {
	Name       string `json:"name"`
	Path       string `json:"path"` // where it is mounted
	Connection string `json:"connection"`
	FileSystem string `json:"fileSystem"`
	FreeBytes  int64  `json:"freeBytes"`
	TotalBytes int64  `json:"totalBytes"`
	Writable   bool   `json:"writable"`
	// ReadableBy names the systems that read this file system without another program.
	ReadableBy []string `json:"readableBy"`
	system     bool
	block      int64 // the space that the smallest file takes
}

func (d Disk) external() bool { return d.Connection == ConnectionExternal && !d.system }

// everywhere says that Windows, Linux and macOS can all read the disk.
func (d Disk) everywhere() bool { return len(d.ReadableBy) == 3 }

// largestFile is the limit of the file system for one file, or 0.
func (d Disk) largestFile() int64 {
	if d.FileSystem == "fat32" {
		return 1<<32 - 1
	}
	return 0
}

// onDisk is the space that a file of size takes.
func (d Disk) onDisk(size int64) int64 {
	if d.block <= 1 {
		return size
	}
	return (size + d.block - 1) / d.block * d.block
}

// fileSystemNamed gives the common name of a file system and the systems that read it.
func fileSystemNamed(name string) (string, []string) {
	all := []string{"windows", "linux", "darwin"}
	switch name = strings.ToLower(name); name {
	case "vfat", "msdos", "fat32", "fat", "fat16":
		return "fat32", all
	case "exfat":
		return "exfat", all
	case "ntfs", "ntfs3", "fuseblk", "ntfs-3g", "fuse.ntfs-3g":
		return "ntfs", all
	case "apfs", "hfs", "hfsplus":
		return name, []string{"darwin"}
	case "refs":
		return name, []string{"windows"}
	case "ext2", "ext3", "ext4", "btrfs", "xfs", "f2fs":
		return name, []string{"linux"}
	}
	return name, []string{}
}

// diskOf gives the disk of path: the one with the longest mount path above it.
func diskOf(disks []Disk, path string) *Disk {
	var found *Disk
	for i := range disks {
		if within(disks[i].Path, path) && (found == nil || len(disks[i].Path) > len(found.Path)) {
			found = &disks[i]
		}
	}
	return found
}

// within says that path is folder or lies below it.
func within(folder, path string) bool {
	relative, err := filepath.Rel(folder, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}

// bestDisk chooses among the disks that this computer can write and that all systems read:
// the one with an earlier copy of this computer, otherwise the one with the most room.
func bestDisk(places []DiskReport, need int64) string {
	best := -1
	for i, d := range places {
		if !d.external() || !d.Writable || !d.everywhere() || (!d.EarlierCopy && d.room() < need) {
			continue
		}
		if best < 0 || d.EarlierCopy && !places[best].EarlierCopy ||
			d.EarlierCopy == places[best].EarlierCopy && d.room() > places[best].room() {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return places[best].Path
}

func sortDisks(disks []Disk) {
	slices.SortFunc(disks, func(a, b Disk) int { return strings.Compare(a.Path, b.Path) })
}
