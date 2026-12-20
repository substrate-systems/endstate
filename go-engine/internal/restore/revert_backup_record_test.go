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
		if err := backup.SaveRecord(identity, "current-value.json", []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := backup.SaveRecord(identity, "current-key.reg", []byte("key export")); err != nil {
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
