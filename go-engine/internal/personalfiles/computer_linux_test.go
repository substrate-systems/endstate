// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import "testing"

// A file system that a program provides, or that the engine does not know, can answer from a
// memory of its own. Then nobody may say that the bytes came from the disk.
func TestWhichFileSystemsTellWhereTheBytesComeFrom(t *testing.T) {
	for name, test := range map[string]struct {
		number int64
		want   memoryKind
	}{
		"ext4":                   {0xEF53, readsPast},
		"XFS":                    {0x58465342, readsPast},
		"FAT32":                  {0x4d44, readsPast},
		"exFAT":                  {0x2011BAB0, readsPast},
		"NTFS of the system":     {0x7366746e, readsPast},
		"btrfs":                  {0x9123683E, canForget},
		"FUSE, also NTFS by it":  {0x65735546, nobodyKnows},
		"memory":                 {0x01021994, nobodyKnows},
		"a network":              {0x6969, nobodyKnows},
		"layers":                 {0x794c7630, nobodyKnows},
		"one that nobody knows":  {0x12345678, nobodyKnows},
		"ZFS, with a memory too": {0x2FC12FC1, nobodyKnows},
	} {
		if got := memoryOf(test.number); got != test.want {
			t.Errorf("%s: %d, want %d", name, got, test.want)
		}
	}
	// /proc is no disk.
	if tellsPastMemory("/proc") {
		t.Error("/proc is taken for a disk")
	}
	file, past, err := openPastMemory("/proc/self/status")
	must(t, err)
	defer file.Close()
	if past {
		t.Error("bytes of /proc are taken for bytes of a disk")
	}
}
