// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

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

// Who opens a file that is only in the cloud, makes the service download it. The kernel counts here
// who opens it, so that no hidden attempt stays unseen.
func TestNoCloudOnlyFileIsOpened(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	cloud := w.write(w.old, "Documents/cloud.jpg", "only a sign of it")
	w.old.cloudy = func(path string, _ os.FileInfo) bool { return path == cloud }
	watch, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	must(t, err)
	defer unix.Close(watch)
	_, err = unix.InotifyAddWatch(watch, cloud, unix.IN_OPEN|unix.IN_ACCESS|unix.IN_MODIFY)
	must(t, err)
	opened := func() bool {
		n, err := unix.Read(watch, make([]byte, 4096))
		if err != nil && !errors.Is(err, unix.EAGAIN) {
			t.Fatal(err)
		}
		return n > 0
	}
	_, err = w.old.Scan(context.Background(), ScanOptions{})
	must(t, err)
	if opened() {
		t.Error("the look opened the file")
	}
	w.copy(dry)
	for range 2 {
		if result := w.copy(); result.Checked.Files != 1 {
			t.Errorf("copy = %+v", result)
		}
	}
	if opened() {
		t.Error("the copy opened the file")
	}
	// The same for a file that arrives beside one that is only in the cloud.
	there := filepath.Join(w.new.Home, "Documents", "a.txt")
	writeFile(t, there, "b")
	w.new.cloudy = func(path string, _ os.FileInfo) bool { return path == there }
	_, err = unix.InotifyAddWatch(watch, there, unix.IN_OPEN|unix.IN_ACCESS|unix.IN_MODIFY)
	must(t, err)
	w.restore()
	if opened() {
		t.Error("the restore opened the file")
	}
	file, err := os.Open(cloud)
	must(t, err)
	must(t, file.Close())
	if !opened() {
		t.Error("the watch sees nothing")
	}
}
