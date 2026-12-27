// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolderBackupAndUndoKeepLinks(t *testing.T) {
	source, target, backups := t.TempDir(), t.TempDir(), t.TempDir()
	writeAll(t, source, map[string]string{"settings": "new"})
	writeAll(t, target, map[string]string{"settings": "old", "nested/file": "old"})
	links := map[string]string{
		"file-link":                         "settings",
		"dir-link":                          "nested",
		filepath.Join("nested", "dangling"): filepath.Join("..", "missing"),
	}
	for name, link := range links {
		if err := os.Symlink(link, filepath.Join(target, name)); err != nil {
			t.Skipf("cannot create symlink: %v", err)
		}
	}

	var journal Journal
	results, err := RunRestore([]RestoreAction{{Type: "copy", Source: source, Target: target, Backup: true}},
		RestoreOptions{BackupDir: backups, RunID: "restore", Recorder: entryRecorderFunc(func(entry JournalEntry) error {
			journal.Entries = append(journal.Entries, entry)
			return nil
		})}, nil)
	if err != nil || len(results) != 1 || results[0].Status != "restored" || len(journal.Entries) != 1 {
		t.Fatalf("restore = %+v, %v, journal = %+v", results, err, journal)
	}
	expectFiles(t, "after restore", target, map[string]string{"settings": "new"})
	checkLinks := func(dir string) {
		t.Helper()
		for name, want := range links {
			got, err := os.Readlink(filepath.Join(dir, name))
			if err != nil || got != want {
				t.Errorf("link %s = %q, %v, want %q", name, got, err, want)
			}
		}
	}
	checkLinks(journal.Entries[0].BackupPath)
	// Make the undo recreate the links rather than find them still there.
	for name := range links {
		if err := os.Remove(filepath.Join(target, name)); err != nil {
			t.Fatal(err)
		}
	}
	replaced, err := NewRevertBackup(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	undo, err := RunRevertDurableWithValidation(&journal, backups, t.TempDir(), nil, replaced)
	if err != nil || len(undo) != 1 || undo[0].Action != "reverted" {
		t.Fatalf("undo = %+v, %v", undo, err)
	}
	checkLinks(target)
	expectFiles(t, "after undo", target, map[string]string{"settings": "old"})
}
