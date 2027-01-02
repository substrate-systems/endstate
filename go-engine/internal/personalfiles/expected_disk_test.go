// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"errors"
	"os"
	"runtime"
	"testing"
)

const otherID = "5E6F-7A8B"

func onDisk(id string) func(*CopyOptions)        { return func(o *CopyOptions) { o.DiskID = id } }
func fromDisk(id string) func(*RestoreOptions)   { return func(o *RestoreOptions) { o.DiskID = id } }
func (w *world) otherDisk() string               { return w.disk + " of somebody else" }
func (w *world) firstDisk() string               { return w.disk + " taken out" }
func (w *world) wantUntouched(what, disk string) { w.t.Helper(); w.wantFiles(what, disk, 0) }

func (w *world) wantFiles(what, disk string, want int) {
	w.t.Helper()
	if got := tree(w.t, disk); len(got) != want {
		w.t.Errorf("%s: %d files on the disk, want %d: %v", what, len(got), want, got)
	}
	if want == 0 && exists(disk+string(os.PathSeparator)+diskFolder) {
		w.t.Errorf("%s: the folder for copies was made", what)
	}
}

// swap puts another disk at the path of the first one.
func (w *world) swap() {
	w.t.Helper()
	err := os.Rename(w.disk, w.firstDisk())
	if err != nil && runtime.GOOS == "windows" {
		w.t.Skip("this Windows does not rename an open folder: ", err)
	}
	must(w.t, err)
	must(w.t, os.Rename(w.otherDisk(), w.disk))
}

// at calls act when a run asks for the disks for the nth time, and before it gets the answer.
func at(n int, c *Computer, act func()) {
	disks, calls := c.Disks, 0
	c.Disks = func() ([]Disk, error) {
		if calls++; calls == n {
			act()
		}
		return disks()
	}
}

func TestACopyGoesOnlyToTheDiskWithTheID(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.old.Disks = withID(w.old.Disks)
	for _, options := range [][]func(*CopyOptions){{onDisk(otherID)}, {onDisk(otherID), dry}, {onDisk("1a2b-3c4d")}} {
		if result, err := w.tryCopy(w.old, options...); !errors.Is(err, ErrOtherDisk) || result != nil {
			t.Errorf("another ID: %+v, %v", result, err)
		}
	}
	w.wantUntouched("another ID", w.disk)
	if exists(w.old.copiesFolder()) && len(tree(t, w.old.copiesFolder())) > 0 {
		t.Error("a refused run is remembered")
	}
	if result := w.copy(onDisk("1A2B-3C4D")); result.DiskID != "1A2B-3C4D" || result.Copied.Files != 1 {
		t.Errorf("the right ID: %+v", result)
	}
	if result := w.copy(); result.Kept.Files != 1 {
		t.Errorf("without an ID: %+v", result)
	}
}

// A volume without a number is not the one that had one.
func TestADiskWithoutAnIDIsNotTheExpectedOne(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	if _, err := w.tryCopy(w.old, onDisk(otherID)); !errors.Is(err, ErrOtherDisk) {
		t.Errorf("err = %v", err)
	}
	w.wantUntouched("no ID on the disk", w.disk)
	must(t, os.Remove(w.disk))
	if _, err := w.tryCopy(w.old, onDisk(otherID)); !errors.Is(err, ErrNoDisk) {
		t.Errorf("no disk: %v", err)
	}
}

// The run knows its disk by then. Even another disk with the same number does not get a file.
func TestADiskThatIsSwappedBeforeTheFirstWrite(t *testing.T) {
	for _, moment := range []struct {
		name string
		when func(w *world, act func()) func(*CopyOptions)
	}{
		{"while the engine lists the disks", func(w *world, act func()) func(*CopyOptions) { at(1, w.old, act); return onDisk("1A2B-3C4D") }},
		{"while the engine lists the files", func(_ *world, act func()) func(*CopyOptions) {
			done := false
			return func(o *CopyOptions) {
				o.DiskID = "1A2B-3C4D"
				o.Progress = func(Progress) {
					if !done {
						done = true
						act()
					}
				}
			}
		}},
		{"right before the first file", func(w *world, act func()) func(*CopyOptions) { at(2, w.old, act); return onDisk("1A2B-3C4D") }},
	} {
		t.Run(moment.name, func(t *testing.T) {
			w := newWorld(t)
			w.write(w.old, "Documents/a.txt", "a")
			w.old.Disks = withID(w.old.Disks)
			must(t, os.Mkdir(w.otherDisk(), 0o755))
			swapped := false
			result, err := w.tryCopy(w.old, moment.when(w, func() { w.swap(); swapped = true }))
			if !swapped || !errors.Is(err, ErrOtherDisk) || result != nil {
				t.Errorf("swapped %t: %+v, %v", swapped, result, err)
			}
			if moment.name != "right before the first file" && len(tree(t, w.old.copiesFolder())) > 0 {
				t.Error("the run went on after the disk was another one")
			}
			w.wantUntouched("the other disk", w.disk)
			w.wantUntouched("the chosen disk", w.firstDisk())
		})
	}
	t.Run("and pulled out", func(t *testing.T) {
		w := newWorld(t)
		w.write(w.old, "Documents/a.txt", "a")
		w.old.Disks = withID(w.old.Disks)
		at(2, w.old, func() {
			if err := os.Remove(w.disk); err != nil {
				t.Skip("this system does not remove an open folder: ", err)
			}
		})
		if _, err := w.tryCopy(w.old, onDisk("1A2B-3C4D")); !errors.Is(err, ErrNoDisk) || exists(w.disk) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestARestoreTakesOnlyFromTheDiskWithTheID(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a"})
	w.new.Disks = withID(w.new.Disks)
	for _, options := range [][]func(*RestoreOptions){{fromDisk(otherID)}, {fromDisk(otherID), func(o *RestoreOptions) { o.DryRun = true }}} {
		if result, err := w.tryRestore(options...); !errors.Is(err, ErrOtherDisk) || result != nil {
			t.Errorf("another ID: %+v, %v", result, err)
		}
	}
	w.wantFiles("another ID", w.new.Home, 0)

	// Another disk can hold a copy of a computer with the same name.
	must(t, os.CopyFS(w.otherDisk(), os.DirFS(w.disk)))
	at(2, w.new, w.swap)
	if result, err := w.tryRestore(fromDisk("1A2B-3C4D")); !errors.Is(err, ErrOtherDisk) || result != nil {
		t.Errorf("swapped: %+v, %v", result, err)
	}
	w.wantFiles("swapped", w.new.Home, 0)
	if len(w.journals()) != 0 {
		t.Error("a refused run has a journal")
	}
	if result := w.restore(fromDisk("1A2B-3C4D")); result.Brought.Files != 1 {
		t.Errorf("the right ID: %+v", result)
	}
	if result := w.restore(); result.AlreadyHere.Files != 1 {
		t.Errorf("without an ID: %+v", result)
	}
}
