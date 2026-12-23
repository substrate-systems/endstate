// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// A folder that a revert moved aside can come to hold what cannot be copied, so it stays. The revert that
// stops right after that has no result, so the next one names the folder.
func TestAFolderThatStaysIsNamedAfterALaterStop(t *testing.T) {
	root := t.TempDir()
	target, backup := filepath.Join(root, "app"), filepath.Join(root, "backup")
	for path, text := range map[string]string{target: "after", backup: "before"} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "one"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	journal, workRoot := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}, t.TempDir()
	original := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = original })
	stopAt := func(stop string) {
		durableRevertCheckpoint = func(phase string, _ int) error {
			if phase == stop {
				return errors.New("stopped")
			}
			return nil
		}
		if _, err := RunRevertDurable(journal, "", workRoot); err == nil {
			t.Fatalf("the revert did not stop at %s", stop)
		}
		durableRevertCheckpoint = original
	}
	stopAt("after_target_held")
	held, _ := filepath.Glob(filepath.Join(root, ".app.endstate-revert-*-held"))
	if len(held) != 1 {
		t.Fatalf("moved aside: %q", held)
	}
	t.Chdir(held[0])
	socket, err := net.Listen("unix", "app.sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.Close() })
	stopAt("after_entry_completed")
	results, err := RunRevertDurable(journal, "", workRoot)
	if err != nil || len(results) != 1 || !results[0].Unchanged || len(results[0].MovedAside) != 1 || results[0].MovedAside[0] != held[0] {
		t.Errorf("revert = %+v, %v, want it to name %s", results, err, held[0])
	}
}
