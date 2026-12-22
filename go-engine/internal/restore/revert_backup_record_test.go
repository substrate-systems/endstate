// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Two chained registry entries for one value are two reverts of one identity,
// and the second copy holds the person's edit. A copy must never overwrite an
// earlier one, so every content stays in the backup folder.
func TestSaveRecordKeepsEveryCopyOfOneIdentity(t *testing.T) {
	backup, err := NewRevertBackup(filepath.Join(t.TempDir(), "replaced"), nil)
	if err != nil {
		t.Fatal(err)
	}
	const identity = `HKCU\Software\Example\Setting`
	for _, content := range []string{"value written by the restore", "value the person set afterwards", "a third value"} {
		if _, err := backup.SaveRecord(identity, "current-value.json", []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := backup.SaveRecord(identity, "current-key.reg", []byte("key export")); err != nil {
		t.Fatal(err)
	}
	var kept []string
	err = filepath.WalkDir(backup.Dir(), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		data, readErr := os.ReadFile(path)
		kept = append(kept, string(data))
		return readErr
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(kept)
	want := []string{"a third value", "key export", "value the person set afterwards", "value written by the restore"}
	if len(kept) != len(want) {
		t.Fatalf("backup holds %q, want every copy %q", kept, want)
	}
	for index := range want {
		if kept[index] != want[index] {
			t.Fatalf("backup holds %q, want every copy %q", kept, want)
		}
	}
}

// A record of a target that did not change after all leaves with its folders, and the
// other records of the same revert stay.
func TestForgetTakesBackOnlyItsOwnRecord(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "replaced")
	backup, err := NewRevertBackup(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var forget []func()
	for _, content := range []string{"first", "second"} {
		one, err := backup.SaveRecord("setting", "current-desktop.json", []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		forget = append(forget, one)
	}
	forget[1]()
	kept, err := filepath.Glob(filepath.Join(dir, "*", "*"))
	if err != nil || len(kept) != 1 || !backup.Saved() {
		t.Fatalf("records after one was taken back = %q, saved %v, %v", kept, backup.Saved(), err)
	}
	if data, err := os.ReadFile(kept[0]); err != nil || string(data) != "first" {
		t.Fatalf("kept record = %q, %v", data, err)
	}
	forget[0]()
	if _, err := os.Stat(dir); !os.IsNotExist(err) || backup.Saved() {
		t.Fatalf("an empty backup folder stays: %v, saved %v", err, backup.Saved())
	}
}
