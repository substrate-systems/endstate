// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The copy of a folder that contains the state folder would be a part of what it copies. The entry
// fails before the engine writes anything, and says why.
func TestARestoreRefusesAFolderThatContainsTheStateFolder(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "settings.json"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"", "state", filepath.Join("state", "backups")} {
		if err := os.MkdirAll(filepath.Join(target, folder), 0o755); err != nil {
			t.Fatal(err)
		}
		results, err := RunRestore([]RestoreAction{{Type: "copy", Source: source, Target: filepath.Join(target, folder), Backup: true}},
			RestoreOptions{BackupDir: filepath.Join(target, "state", "backups", "run")}, nil)
		if err != nil || len(results) != 1 || results[0].Status != "failed" || !strings.Contains(results[0].Error, "where Endstate keeps its state") {
			t.Errorf("restore into %q = %+v, %v", folder, results, err)
		}
	}
	err := filepath.WalkDir(target, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() || entry != nil && entry.Name() == "run" {
			t.Errorf("the refused restore wrote %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// The state folder beside the target is no reason to refuse.
	beside := filepath.Join(target, "app")
	if err := os.Mkdir(beside, 0o755); err != nil {
		t.Fatal(err)
	}
	results, err := RunRestore([]RestoreAction{{Type: "copy", Source: source, Target: beside, Backup: true}},
		RestoreOptions{BackupDir: filepath.Join(target, "state", "backups", "run")}, nil)
	if err != nil || len(results) != 1 || results[0].Status != "restored" {
		t.Errorf("restore beside the state folder = %+v, %v", results, err)
	}
}
