// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/windows"
)

// These need the real Windows. What they cannot show: a file that OneDrive keeps elsewhere, and
// a disk that a person connects.

func TestTheDisksOfWindows(t *testing.T) {
	disks, err := listDisks()
	must(t, err)
	disk := diskOf(disks, resolvedPath(t.TempDir()))
	if disk == nil || disk.FreeBytes <= 0 || disk.TotalBytes < disk.FreeBytes || disk.FileSystem == "" || !disk.Writable || disk.block <= 0 {
		t.Fatalf("the disk of the test = %+v of %+v", disk, disks)
	}
	system := 0
	for _, d := range disks {
		if d.system {
			system++
			if d.external() {
				t.Errorf("the system disk would be proposed: %+v", d)
			}
		}
	}
	if system != 1 {
		t.Errorf("%d system disks: %+v", system, disks)
	}
}

func TestThePlacesOfWindows(t *testing.T) {
	c := &Computer{System: systemName, Home: filepath.Join(t.TempDir(), "home")}
	for _, usual := range usualPlaces {
		if path := c.usualPath(usual.id, usual.folder, usual.mac); !filepath.IsAbs(path) {
			t.Errorf("%s = %q", usual.id, path)
		}
	}
}

func TestTheInternetMarkOfWindows(t *testing.T) {
	w := newWorld(t)
	w.old.fromWeb, w.new.fromWeb, w.old.markWeb, w.new.markWeb = nil, nil, nil, nil
	downloaded := w.write(w.old, "Documents/program.exe", "MZ")
	w.write(w.old, "Documents/own.txt", "own")
	writeFile(t, downloaded+":Zone.Identifier", "[ZoneTransfer]\r\nZoneId=3\r\nHostUrl=https://example.com/program.exe\r\n")
	must(t, os.Chtimes(downloaded, testTime, testTime))
	w.copy()
	for path, content := range tree(t, w.folder()) {
		if strings.Contains(content, "example.com") {
			t.Errorf("%s holds the address", path)
		}
	}
	w.restore()
	arrived := filepath.Join(w.new.Home, "Documents", "program.exe")
	if !hasInternetMark(arrived) || hasInternetMark(filepath.Join(w.new.Home, "Documents", "own.txt")) {
		t.Error("the marks are wrong")
	}
	if info, err := os.Stat(arrived); err != nil || !info.ModTime().Equal(testTime) {
		t.Errorf("the date after the mark: %v, %v", info, err)
	}
}

func TestAFileInUseOnWindows(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Documents/open.pst", "mail")
	w.write(w.old, "Documents/a.txt", "a")
	name, err := windows.UTF16PtrFromString(path)
	must(t, err)
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	must(t, err)
	defer windows.CloseHandle(handle)
	result := w.copy()
	wantReasons(t, "not copied", result.NotCopied, map[string]int64{ReasonInUse: 1})
	if result.Copied.Files != 1 {
		t.Errorf("result = %+v", result)
	}
}

func TestReadingPastTheMemoryOfWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	writeFile(t, path, strings.Repeat("x", 5000))
	file, past, err := openPastMemory(path)
	must(t, err)
	defer file.Close()
	if !past {
		t.Error("Windows gives only what it remembers")
	}
}

func TestAnOfflineFileIsNotCopied(t *testing.T) {
	w := newWorld(t)
	name, err := windows.UTF16PtrFromString(w.write(w.old, "Documents/cloud.jpg", "photo"))
	must(t, err)
	must(t, windows.SetFileAttributes(name, windows.FILE_ATTRIBUTE_OFFLINE))
	result := w.copy()
	wantReasons(t, "left out", result.LeftOut, map[string]int64{ReasonCloudOnly: 1})
}

// Windows finds a folder under its short name too. The name in the list of a stranger must not
// lead to the profile of PowerShell in that way.
func TestTheShortNameOfAProfileFolder(t *testing.T) {
	w := newWorld(t)
	profile := filepath.Join(w.new.Home, "Documents", "WindowsPowerShell")
	must(t, os.MkdirAll(profile, 0o755))
	long, err := windows.UTF16PtrFromString(profile)
	must(t, err)
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	_, err = windows.GetShortPathName(long, &buffer[0], uint32(len(buffer)))
	must(t, err)
	short := filepath.Base(windows.UTF16ToString(buffer))
	if short == "WindowsPowerShell" {
		t.Skip("this volume gives no short names")
	}
	w.copied(map[string]string{"Documents/" + short + "/profile.ps1": "x", "Documents/a.txt": "a"})
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonStartsItself: 1})
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "a"})
}

// A virus scanner holds each new file for a moment. A file that stays held is named, and the
// others arrive.
func TestAHeldFileOnWindows(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b", "Documents/c.txt": "c"})
	unlock := func() {}
	stop := checkpoint.Observe(func(step, path string) {
		if step != "planned" {
			return
		}
		held := ""
		must(t, filepath.WalkDir(w.new.Home, func(unfinished string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && strings.Contains(unfinished, incomingFolder) {
				held = unfinished
			}
			return err
		}))
		switch filepath.Base(path) {
		case "a.txt":
			let := lockFile(t, held)
			time.AfterFunc(100*time.Millisecond, let)
		case "b.txt":
			unlock = lockFile(t, held)
		}
	})
	result := w.restore()
	stop()
	unlock()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonInUse: 1})
	if result.State != StateIncomplete || result.Brought.Files != 2 {
		t.Errorf("result = %+v", result)
	}
	if result = w.restore(); result.State != StateComplete {
		t.Errorf("after it was let go: %+v", result)
	}
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b", "Documents/c.txt": "c"})
}

var (
	errDiskFull     error = windows.ERROR_DISK_FULL
	errOtherVolume  error = windows.ERROR_NOT_SAME_DEVICE
	errHeld         error = windows.ERROR_SHARING_VIOLATION
	errNoLinks      error = windows.ERROR_INVALID_FUNCTION
	errRefusedFlush error = windows.ERROR_INVALID_PARAMETER
)

// lockFile holds a file like another program, and gives a function that lets go of it.
func lockFile(t *testing.T, path string) (unlock func()) {
	name, err := windows.UTF16PtrFromString(path)
	must(t, err)
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	must(t, err)
	return func() { must(t, windows.CloseHandle(handle)) }
}
