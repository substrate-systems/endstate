// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeAll writes files below folder.
func writeAll(t *testing.T, folder string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func expectFiles(t *testing.T, when, folder string, want map[string]string) {
	t.Helper()
	for name, text := range want {
		got, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name)))
		if err != nil || string(got) != text {
			t.Errorf("%s, %s has %q, %v; want %q", when, name, got, err, text)
		}
	}
}

// restoreWhileOpen runs entry while a program holds the named files below target open. undo is
// what the revert of that run does after the program closed them.
func restoreWhileOpen(t *testing.T, entry RestoreAction, setup, target string, open ...string) (results []RestoreResult, undo func()) {
	t.Helper()
	var recorded []JournalEntry
	backups := t.TempDir()
	paths := make([]string, len(open))
	for i, name := range open {
		paths[i] = filepath.Join(target, filepath.FromSlash(name))
	}
	t.Cleanup(func() { // a copy of a folder that refused writes refuses them too
		for _, root := range []string{backups, target} {
			_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
				if err != nil || !entry.IsDir() {
					return err
				}
				return os.Chmod(path, 0o700)
			})
		}
	})
	closeFiles := holdOpen(t, paths...)
	results, err := RunRestore([]RestoreAction{entry}, RestoreOptions{
		ManifestDir: setup, BackupDir: backups, RunID: "run",
		Recorder: entryRecorderFunc(func(entry JournalEntry) error { recorded = append(recorded, entry); return nil }),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return results, func() {
		t.Helper()
		closeFiles()
		if _, err := RunRevert(&Journal{RunID: "run", Entries: recorded}, backups); err != nil {
			t.Fatal(err)
		}
	}
}

// Each type of entry leaves an open file as it was and names it. None of them says that it
// restored it.
func TestAnOpenFileFailsItsEntry(t *testing.T) {
	for _, test := range []struct {
		entry            RestoreAction
		source, existing string
	}{
		{RestoreAction{Type: "copy", Source: "saved", Target: "app/settings"}, "saved text", "own text"},
		{RestoreAction{Type: "merge-json", Source: "saved", Target: "app/settings"}, `{"saved": 1}`, `{"own": 1}`},
		{RestoreAction{Type: "merge-ini", Source: "saved", Target: "app/settings"}, "[saved]\nkey=1\n", "[own]\nkey=1\n"},
		{RestoreAction{Type: "append", Source: "saved", Target: "app/settings"}, "saved line\n", "own line\n"},
		{RestoreAction{Type: "delete-glob", Pattern: "sett*", Target: "app"}, "", "own text"},
	} {
		t.Run(test.entry.Type, func(t *testing.T) {
			setup, home := t.TempDir(), t.TempDir()
			writeAll(t, setup, map[string]string{"saved": test.source})
			writeAll(t, home, map[string]string{"app/settings": test.existing})
			entry := test.entry
			entry.Target = filepath.Join(home, filepath.FromSlash(entry.Target))
			results, undo := restoreWhileOpen(t, entry, setup, home, "app/settings")
			if len(results) != 1 || results[0].Status != "failed" || results[0].Error != "settings is open in another program. Close it and set up again." {
				t.Fatalf("results = %+v", results)
			}
			if !results[0].Untouched || len(results[0].Warnings) != 0 {
				t.Errorf("untouched = %v, warnings = %q", results[0].Untouched, results[0].Warnings)
			}
			expectFiles(t, "after the run", home, map[string]string{"app/settings": test.existing})
			undo()
			expectFiles(t, "after the undo", home, map[string]string{"app/settings": test.existing})
		})
	}
}

// The files of a folder that are not open are written. The entry names the others, and the undo
// brings the whole folder back. An open file that already has the saved content lacks nothing.
func TestAFolderNamesItsOpenFiles(t *testing.T) {
	const others = " The other files of this folder were set up."
	const one, two = "busy/one", "busy/two"
	for name, test := range map[string]struct {
		open   []string
		status string
		error  string
	}{
		"one file":     {[]string{"busy/one"}, "failed", one + " is open in another program. Close it and set up again." + others},
		"two files":    {[]string{"busy/one", "busy/two"}, "failed", "These files are open in another program: " + one + ", " + two + ". Close them and set up again." + others},
		"same content": {[]string{"busy/same"}, "restored", ""},
	} {
		t.Run(name, func(t *testing.T) {
			setup, target := t.TempDir(), filepath.Join(t.TempDir(), "app")
			before := map[string]string{"free": "own"}
			saved := map[string]string{"free": "saved"}
			after := map[string]string{"free": "saved"}
			for _, file := range test.open {
				before[file], saved[file], after[file] = "own", "saved", "own"
				if file == "busy/same" {
					before[file], after[file] = "saved", "saved"
				}
			}
			writeAll(t, filepath.Join(setup, "app"), saved)
			writeAll(t, target, before)
			results, undo := restoreWhileOpen(t, RestoreAction{Type: "copy", Source: "app", Target: target}, setup, target, test.open...)
			if len(results) != 1 || results[0].Status != test.status || results[0].Error != test.error || len(results[0].Warnings) != 0 || results[0].Untouched {
				t.Fatalf("results = %+v", results)
			}
			expectFiles(t, "after the run", target, after)
			undo()
			expectFiles(t, "after the undo", target, before)
		})
	}
}

func TestAFolderWithOnlyOpenFilesClaimsNoOthers(t *testing.T) {
	setup, target := t.TempDir(), filepath.Join(t.TempDir(), "app")
	writeAll(t, filepath.Join(setup, "app"), map[string]string{"busy/one": "saved"})
	writeAll(t, target, map[string]string{"busy/one": "own"})
	results, _ := restoreWhileOpen(t, RestoreAction{Type: "copy", Source: "app", Target: target}, setup, target, "busy/one")
	if len(results) != 1 || results[0].Status != "failed" || strings.Contains(results[0].Error, "other files") || !results[0].Untouched {
		t.Errorf("results = %+v", results)
	}
}
