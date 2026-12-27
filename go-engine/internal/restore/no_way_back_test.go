// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Without its record, no later command can undo a write. So a restore that cannot save the record, for
// example on a full disk, must leave the target alone.
func TestARestoreThatCannotRecordAWriteDoesNotWrite(t *testing.T) {
	folder, source := t.TempDir(), filepath.Join(t.TempDir(), "settings.json")
	target, cache := filepath.Join(folder, "settings.json"), filepath.Join(folder, "old.cache")
	for path, content := range map[string]string{source: "new", target: "mine", cache: "mine too"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	results, err := RunRestore([]RestoreAction{
		{Type: "copy", Source: source, Target: target, Backup: true},
		{Type: "delete-glob", Target: folder, Pattern: "*.cache", Backup: true},
	}, RestoreOptions{
		BackupDir: filepath.Join(t.TempDir(), "backups"), RunID: "run",
		Recorder: entryRecorderFunc(func(JournalEntry) error { return errors.New("no space left on device") }),
	}, nil)
	if err != nil || len(results) != 2 || results[0].Status != "failed" || results[1].Status != "failed" {
		t.Errorf("results = %+v, %v, want two failures", results, err)
	}
	for path, want := range map[string]string{target: "mine", cache: "mine too"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v, want %q", filepath.Base(path), data, err, want)
		}
	}
}

// An app can create its file again while the undo has the old one aside. No copy holds the new file, so
// the undo must stop instead of putting the earlier content over it.
func TestAnUndoDoesNotReplaceAFileThatAnAppJustCreated(t *testing.T) {
	target, backup := filepath.Join(t.TempDir(), "settings.json"), filepath.Join(t.TempDir(), "settings.json")
	if err := errors.Join(os.WriteFile(target, []byte("restored"), 0o600), os.WriteFile(backup, []byte("earlier"), 0o600)); err != nil {
		t.Fatal(err)
	}
	original := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = original })
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_held" {
			return os.WriteFile(target, []byte("the app wrote this"), 0o600)
		}
		return nil
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	if results, err := RunRevertDurable(journal, "", t.TempDir()); err == nil {
		t.Errorf("RunRevertDurable() = %+v, want it to stop", results)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "the app wrote this" {
		t.Errorf("target = %q, %v, want what the app wrote", data, err)
	}
}
