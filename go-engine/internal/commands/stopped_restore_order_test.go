// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// stepLog keeps the steps of a command in their order.
type stepLog []struct{ step, path string }

// last returns the number of the last step of this kind whose path matches, or -1.
func (log stepLog) last(step string, matches func(path string) bool) int {
	for index := len(log) - 1; index >= 0; index-- {
		if log[index].step == step && matches(log[index].path) {
			return index
		}
	}
	return -1
}

func isPath(want string) func(string) bool {
	return func(path string) bool { return path == want }
}

func isInside(root string) func(string) bool {
	return func(path string) bool {
		return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
	}
}

// TestEveryWriteWaitsForItsRecordOnTheDisk compares the order of the steps. A test that stops
// the engine cannot show it, because the disk keeps what a stopped program did not sync.
func TestEveryWriteWaitsForItsRecordOnTheDisk(t *testing.T) {
	for _, c := range stopCases() {
		t.Run(c.name, func(t *testing.T) {
			var log stepLog
			var f *stopFixture
			var targets []string
			start := 0
			check := func(step, path string) {}
			defer checkpoint.Observe(func(step, path string) {
				log = append(log, struct{ step, path string }{step, path})
				check(step, path)
			})()
			f = newStopFixture(t, c.before, c.payload, c.entries...)
			start = len(log)

			state := f.stateDir()
			open := filepath.Join(state, "config-restore", "open")
			foldersBefore := foldersOf(t, f.home)
			since := func(what string, mark int, step string, matches func(string) bool) int {
				t.Helper()
				found := log.last(step, matches)
				if found <= mark {
					t.Errorf("%s: no %q after step %d of %d", what, step, mark, len(log))
				}
				return found
			}
			// named looks for the step that put a new name in folder on the disk. Windows does it
			// with the move that gives the file its name, the other systems with a sync of the folder.
			named := func(what string, mark int, folder string) int {
				t.Helper()
				if runtime.GOOS == "windows" {
					return since(what, mark, "placed", func(path string) bool { return filepath.Dir(path) == folder })
				}
				return since(what, mark, "synced", isPath(folder))
			}
			folders := 0
			check = func(step, path string) {
				switch {
				case step == "recorded":
					entry := readOpenRecordEntry(t, path)
					folder := filepath.Dir(path)
					if len(targets) == 0 {
						if got := f.tree(); !maps.Equal(got, f.before) || foldersOf(t, f.home) != foldersBefore {
							t.Errorf("the home changed before the first record: %q", got)
						}
						since("the store has the folder of records", start, "synced", isPath(filepath.Dir(open)))
						since("the folder of records has this run", start, "synced", isPath(open))
					}
					previous := -1
					if len(targets) > 0 {
						previous = log[:len(log)-1].last("recorded", isInside(folder))
					}
					named("the run has the record", max(start, previous), folder)
					if entry.BackupPath != "" {
						copied := log.last("written", isInside(entry.BackupPath))
						if copied < 0 {
							t.Errorf("no copy of %s was written before its record", entry.TargetPath)
						}
						for _, member := range backupFolders(t, entry.BackupPath) {
							since("the copy is on the disk: "+member, copied, "synced", isPath(member))
						}
						for above := filepath.Dir(entry.BackupPath); above != filepath.Dir(state); above = filepath.Dir(above) {
							// An earlier restore can have made and synced the higher ones.
							since("the copy can be found: "+above, -1, "synced", isPath(above))
						}
					}
					targets = append(targets, entry.TargetPath)
				case (step == "temporary" || step == "written") && isInside(f.home)(path):
					if log.last("published", isInside(f.root)) >= start {
						t.Errorf("%s %s after the journal", step, path)
					}
					for _, target := range targets {
						if isInside(target)(path) || (step == "temporary" && filepath.Dir(path) == filepath.Dir(target)) {
							return
						}
					}
					t.Errorf("%s %s before its record", step, path)
				case step == "published" && filepath.Dir(path) == filepath.Join(f.root, "logs"):
					named("the logs folder has the journal", log.last("written", isInside(f.home)), filepath.Dir(path))
				case step == "closed":
					folders++
					journal := since("the journal is written", start, "published", isInside(filepath.Join(f.root, "logs")))
					registered := named("the journal is registered", journal, filepath.Join(state, "config-restore", "v1", "legacy-members"))
					since("the folder of records is closed", registered, "synced", isPath(open))
				}
			}
			f.restore(f.manifest)
			if len(targets) == 0 || folders != 1 {
				t.Fatalf("%d records and %d closed folders of records", len(targets), folders)
			}
		})
	}
}

func readOpenRecordEntry(t *testing.T, path string) restore.JournalEntry {
	t.Helper()
	var record struct {
		Entry restore.JournalEntry `json:"entry"`
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &record)
	}
	if err != nil {
		t.Fatal(err)
	}
	return record.Entry
}

// backupFolders returns the folders of a copy, or the folder that holds the copy of a file.
func backupFolders(t *testing.T, path string) []string {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		return []string{filepath.Dir(path)}
	}
	var folders []string
	err = filepath.WalkDir(path, func(member string, entry os.DirEntry, err error) error {
		if err == nil && entry.IsDir() {
			folders = append(folders, member)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return folders
}

func foldersOf(t *testing.T, root string) string {
	t.Helper()
	return strings.Join(backupFolders(t, root), "\n")
}
