// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"golang.org/x/sys/unix"
)

const entry = "everyone"

func run(t *testing.T, name string, arguments ...string) string {
	t.Helper()
	output, err := exec.Command(name, arguments...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, output)
	}
	return string(output)
}

// listed reports whether the access list at path has the entry.
func listed(t *testing.T, path string) bool {
	t.Helper()
	return strings.Contains(run(t, "/bin/ls", "-lde", path), entry)
}

// thatPassesOn gives a folder in which everybody can read each new file.
func thatPassesOn(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	run(t, "/bin/chmod", "+a", entry+" allow read,file_inherit", folder)
	control := filepath.Join(folder, "ordinary")
	write(t, control, nil)
	if !listed(t, control) {
		t.Fatal("the folder passes nothing on, so this test shows nothing")
	}
	if err := os.Remove(control); err != nil {
		t.Fatal(err)
	}
	return folder
}

// A folder can pass on entries of its access list, and the mode 0600 does not stop those.
func TestTheUnlockedFileTakesNoAccessListFromItsFolder(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), thatPassesOn(t)
	defer checkpoint.Observe(func(step, path string) {
		if step != "work" && listed(t, path) { // there is no file before that
			t.Errorf("%s: %s", step, run(t, "/bin/ls", "-le", path))
		}
	})()
	if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave, nil); err != nil {
		t.Error(err)
	}
}

// Who took the folder can put an entry back after the first look at the list.
func TestAnEntryThatComesBackBeforeTheFile(t *testing.T) {
	locked, before, back := lockedFile(t, []byte("content")), dropAccess, false
	t.Cleanup(func() { dropAccess = before })
	dropAccess = func(inside *os.File, name string) error {
		err := before(inside, name)
		if !back {
			back = true
			run(t, "/bin/chmod", "+a", entry+" allow read,file_inherit", inside.Name())
		}
		return err
	}
	defer checkpoint.Observe(func(step, path string) {
		if step == "created" && (listed(t, path) || listed(t, filepath.Dir(path))) {
			t.Errorf("the file came into %s", run(t, "/bin/ls", "-lea", filepath.Dir(path)))
		}
	})()
	if err := Unlock(locked, filepath.Join(t.TempDir(), "out.endstate"), password, anySave, nil); err != nil || !back {
		t.Error(err)
	}
}

func TestADiskThatGivesEverythingOneOwner(t *testing.T) {
	for _, disk := range []struct {
		kind    string
		flags   uint32
		want    bool
		noModes bool
	}{
		{"apfs", unix.MNT_LOCAL, false, false},
		{"apfs", unix.MNT_LOCAL | unix.MNT_IGNORE_OWNERSHIP, true, true},
		{"hfs", unix.MNT_LOCAL, false, false},
		{"msdos", unix.MNT_LOCAL, true, true},
		{"exfat", unix.MNT_LOCAL, true, true},
		{"smbfs", 0, false, true},
		{"nfs", 0, false, true},
	} {
		about := unix.Statfs_t{Flags: disk.flags}
		for i := range disk.kind {
			about.Fstypename[i] = disk.kind[i]
		}
		if givesOneOwner(&about) != disk.want {
			t.Errorf("%s with %#x gives everything one owner: %v", disk.kind, disk.flags, !disk.want)
		}
		if givesNoModes(&about) != disk.noModes {
			t.Errorf("%s with %#x gives no modes: %v", disk.kind, disk.flags, !disk.noModes)
		}
	}
}

func TestTheSystemMountedTheDiskOfThisFolder(t *testing.T) {
	place, err := holdPlace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer place.Close()
	if by, err := mounter(place); err != nil || by != 0 {
		t.Errorf("%d mounted it: %v", by, err)
	}
}

// Another account puts a link in the place of the temporary folder, to a folder that passes on rights.
func TestTheAccessListOfAnotherFolder(t *testing.T) {
	locked, before := lockedFile(t, []byte("content")), dropAccess
	t.Cleanup(func() { dropAccess = before })
	for _, first := range []bool{true, false} { // the swap, or the look at the rights
		folder, other := thatPassesOn(t), thatPassesOn(t)
		out, swapped := filepath.Join(folder, "out.endstate"), false
		dropAccess = func(inside *os.File, name string) error {
			if swapped {
				return before(inside, name)
			}
			swapped = true
			if first {
				swap(t, inside.Name(), other)
			}
			err := before(inside, name)
			if !first {
				swap(t, inside.Name(), other)
			}
			return err
		}
		stop := checkpoint.Observe(func(step, _ string) {
			if in := names(t, other); len(in) != 0 {
				t.Errorf("%s: the other folder holds %v", step, in)
			}
		})
		err := Unlock(locked, out, password, anySave, nil)
		stop()
		if !errors.Is(err, errNotOwn) || !absent(out) {
			t.Errorf("the swap first: %v: %v", first, err)
		}
		if !listed(t, other) {
			t.Errorf("the swap first: %v: the other folder lost its access list", first)
		}
	}

	// The other account moved a folder of this person there.
	other := thatPassesOn(t)
	write(t, filepath.Join(other, "of the person"), nil)
	folder, err := openFolder(unix.AT_FDCWD, other, other)
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	disk, err := diskNumber(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := keepFolder(folder, disk); !errors.Is(err, errNotOwn) || !listed(t, other) {
		t.Errorf("a folder that is not empty: %v", err)
	}
}
