// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// stopFixture is one computer in a folder: a setup, a home with the targets, and the
// state of the engine. A restore of another setup came before, so a revert always has
// something older to undo by mistake.
type stopFixture struct {
	t                    *testing.T
	root, home, manifest string
	// before is the home before the restore under test, after the home it makes.
	before, after map[string]string
}

// stop is the disk as a kill leaves it right after step.
type stop struct {
	name, dir string
	home      map[string]string
	// recorded says that the stopped restore can be undone, open that it is still unfinished.
	recorded, open bool
	// unfinished and finished are the targets whose write may be, or is, complete.
	unfinished, finished []string
}

func newStopFixture(t *testing.T, before, payload map[string]string, entries ...manifest.RestoreEntry) *stopFixture {
	t.Helper()
	t.Setenv("ENDSTATE_STATE_ROOT", "")
	temporary, err := filepath.EvalSymlinks(t.TempDir()) // the steps name real paths
	if err != nil {
		t.Fatal(err)
	}
	f := &stopFixture{t: t, root: filepath.Join(temporary, "computer")}
	f.home = filepath.Join(f.root, "home")
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return f.root }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })

	writeStopFiles(t, f.home, map[string]string{"earlier.txt": "earlier before"})
	writeStopFiles(t, f.home, before)
	writeStopFiles(t, filepath.Join(f.root, "setup"), map[string]string{"earlier.txt": "earlier after"})
	writeStopFiles(t, filepath.Join(f.root, "setup"), payload)
	earlier := f.writeManifest("earlier.jsonc", manifest.RestoreEntry{Type: "copy", Source: "earlier.txt", Target: "earlier.txt", Backup: true})
	f.manifest = f.writeManifest("setup.jsonc", entries...)
	f.restore(earlier)
	f.before = f.tree()
	return f
}

func (f *stopFixture) writeManifest(name string, entries ...manifest.RestoreEntry) string {
	f.t.Helper()
	for index := range entries {
		if entries[index].Target != "" && entries[index].Type != "registry-import" {
			entries[index].Target = filepath.Join(f.home, filepath.FromSlash(entries[index].Target))
		}
	}
	data, err := json.Marshal(map[string]any{"version": 1, "name": "stop", "apps": []any{}, "restore": entries})
	if err != nil {
		f.t.Fatal(err)
	}
	path := filepath.Join(f.root, "setup", name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func writeStopFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// tree reads a folder: files with their bytes, links with their text. Folders do not
// count, because a revert keeps the ones that a restore made above a target.
func readStopTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == "mutation.lock" {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		if entry.Type()&fs.ModeSymlink != 0 {
			text, err := os.Readlink(path)
			files[filepath.ToSlash(relative)] = "link to " + text
			return err
		}
		if !entry.Type().IsRegular() {
			files[filepath.ToSlash(relative)] = entry.Type().String()
			return nil
		}
		data, err := os.ReadFile(path)
		files[filepath.ToSlash(relative)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func (f *stopFixture) tree() map[string]string { return readStopTree(f.t, f.home) }

func copyStopTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(from, path)
		destination := filepath.Join(to, relative)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			if err := os.MkdirAll(destination, 0o700); err != nil {
				return err
			}
			return os.Chmod(destination, info.Mode().Perm()|0o700) // the umask must not count
		case entry.Name() == "mutation.lock":
			return nil // the running command holds it, and it has no content
		case entry.Type()&fs.ModeSocket != 0:
			return nil // no copy of it is possible
		case entry.Type()&fs.ModeSymlink != 0:
			text, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(text, destination)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(destination, data, 0o600); err != nil {
			return err
		}
		return os.Chmod(destination, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// at makes the disk that a stop left.
func (f *stopFixture) at(s stop) {
	f.t.Helper()
	if err := os.RemoveAll(f.root); err != nil {
		f.t.Fatal(err)
	}
	copyStopTree(f.t, s.dir, f.root)
}

// observe runs a command and keeps the disk after each of its steps.
func (f *stopFixture) observe(run func()) []stop {
	f.t.Helper()
	var stops []stop
	dir := f.t.TempDir()
	last := ""
	end := checkpoint.Observe(func(step, path string) {
		if step == "placed" {
			return // Windows alone has this step, and a stop costs most there; the other systems test the same moments
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q", readStopTree(f.t, f.root))))
		if digest == last {
			return
		}
		last = digest
		name, err := filepath.Rel(f.root, path)
		if err != nil {
			name = path
		}
		s := stop{name: fmt.Sprintf("%02d %s %s", len(stops), step, filepath.ToSlash(name)), dir: filepath.Join(dir, fmt.Sprint(len(stops))), home: f.tree()}
		copyStopTree(f.t, f.root, s.dir)
		f.readRecords(&s)
		stops = append(stops, s)
	})
	defer end()
	run()
	return stops
}

func (f *stopFixture) stateDir() string { return filepath.Join(f.root, "state") }

// readRecords reads what the stopped restore recorded.
func (f *stopFixture) readRecords(s *stop) {
	f.t.Helper()
	records, _ := filepath.Glob(filepath.Join(s.dir, "state", "config-restore", "open", "*", "[0-9]*.json"))
	for _, path := range records {
		var record struct {
			Entry struct {
				TargetPath string `json:"targetPath"`
			} `json:"entry"`
		}
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &record)
		}
		if err != nil || record.Entry.TargetPath == "" {
			f.t.Fatalf("record %s = %s, %v", path, data, err)
		}
		s.recorded = true
		if strings.HasSuffix(filepath.Dir(path), ".done") {
			continue
		}
		s.open = true
		if _, err := os.Lstat(strings.TrimSuffix(path, ".json") + ".done"); err != nil {
			s.unfinished = append(s.unfinished, record.Entry.TargetPath)
		} else {
			s.finished = append(s.finished, record.Entry.TargetPath)
		}
	}
	// A target that is written twice in one run is unfinished as long as one write is.
	s.finished = slices.DeleteFunc(s.finished, func(target string) bool { return slices.Contains(s.unfinished, target) })
	journals, _ := filepath.Glob(filepath.Join(s.dir, "logs", "restore-journal-*.json"))
	s.recorded = s.recorded || len(journals) > 1
}

func (f *stopFixture) restore(path string) *RestoreData {
	f.t.Helper()
	raw, err := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true})
	if err != nil {
		f.t.Fatalf("restore: %+v", err)
	}
	return raw.(*RestoreData)
}

func (f *stopFixture) revert() *RevertData {
	f.t.Helper()
	raw, err := RunRevert(RevertFlags{})
	if err != nil {
		f.t.Fatalf("revert: %+v", err)
	}
	return raw.(*RevertData)
}

func (f *stopFixture) homeIs(what string, want map[string]string) {
	f.t.Helper()
	if got := f.tree(); !maps.Equal(got, want) {
		f.t.Errorf("%s:\nhome = %q\nwant = %q", what, got, want)
	}
}

// withoutTemporary drops the engine's own temporary files.
func withoutTemporary(home map[string]string) map[string]string {
	clean := maps.Clone(home)
	maps.DeleteFunc(clean, func(name, _ string) bool { return strings.HasPrefix(filepath.Base(name), ".endstate-write-") })
	return clean
}

func (f *stopFixture) earlierUndone(home map[string]string) map[string]string {
	undone := maps.Clone(home)
	undone["earlier.txt"] = "earlier before"
	return undone
}

// stoppedEarly returns the texts of the warnings about a stopped restore.
func stoppedEarly(warnings []CommandWarning) string {
	var texts []string
	for _, warning := range warnings {
		if warning.Code == "restore_stopped_early" {
			texts = append(texts, warning.Message)
		}
	}
	return strings.Join(texts, "\n")
}

// says checks that a command names the stopped restore and exactly its unfinished targets.
func (f *stopFixture) says(what string, s stop, warnings []CommandWarning) {
	f.t.Helper()
	message := stoppedEarly(warnings)
	if (message != "") != s.open {
		f.t.Errorf("%s: warning = %q, but the stop left open records = %v", what, message, s.open)
	}
	for _, target := range s.unfinished {
		if !strings.Contains(message, target) {
			f.t.Errorf("%s: %q does not name the unfinished target %s", what, message, target)
		}
	}
	for _, target := range s.finished {
		if strings.Contains(message, target) {
			f.t.Errorf("%s: %q names the finished target %s", what, message, target)
		}
	}
}

func revertedTargets(data *RevertData) []string {
	var targets []string
	for _, item := range data.Results {
		targets = append(targets, item.TargetPath+" "+item.Action)
	}
	slices.Sort(targets)
	return targets
}

type stopCase struct {
	name            string
	before, payload map[string]string
	entries         []manifest.RestoreEntry
}

func stopCases() []stopCase {
	return []stopCase{
		{"copy", map[string]string{"a.txt": "a before"}, map[string]string{"a.txt": "a after"},
			[]manifest.RestoreEntry{{Type: "copy", Source: "a.txt", Target: "a.txt", Backup: true}}},
		{"copy without a backup request", map[string]string{"a.txt": "a before"}, map[string]string{"a.txt": "a after"},
			[]manifest.RestoreEntry{{Type: "copy", Source: "a.txt", Target: "a.txt"}}},
		{"new file in a new folder", nil, map[string]string{"a.txt": "a after"},
			[]manifest.RestoreEntry{{Type: "copy", Source: "a.txt", Target: "new/deep/a.txt"}}},
		{"folder", map[string]string{"app/one": "one before", "app/sub/two": "two before", "app/own": "stays"},
			map[string]string{"app/one": "one after", "app/sub/two": "two after", "app/three": "three after"},
			[]manifest.RestoreEntry{{Type: "copy", Source: "app", Target: "app"}}},
		{"new folder", nil, map[string]string{"app/one": "one after", "app/sub/two": "two after"},
			[]manifest.RestoreEntry{{Type: "copy", Source: "app", Target: "app", Backup: true}}},
		{"merge-json", map[string]string{"a.json": `{"mine":1,"both":1}`}, map[string]string{"a.json": `{"both":2,"new":3}`},
			[]manifest.RestoreEntry{{Type: "merge-json", Source: "a.json", Target: "a.json"}}},
		{"merge-ini", map[string]string{"a.ini": "[s]\nmine=1\nboth=1\n"}, map[string]string{"a.ini": "[s]\nboth=2\n"},
			[]manifest.RestoreEntry{{Type: "merge-ini", Source: "a.ini", Target: "a.ini"}}},
		{"append", map[string]string{"a.conf": "mine\n"}, map[string]string{"a.conf": "added\n"},
			[]manifest.RestoreEntry{{Type: "append", Source: "a.conf", Target: "a.conf"}}},
		{"delete-glob", map[string]string{"cache/one.tmp": "one", "cache/two.tmp": "two", "cache/keep": "keep"}, nil,
			[]manifest.RestoreEntry{{Type: "delete-glob", Target: "cache", Pattern: "*.tmp"}}},
		{"three targets", map[string]string{"a.txt": "a before", "app/one": "one before", "c.txt": "c before"},
			map[string]string{"a.txt": "a after", "app/one": "one after", "app/two": "two after", "c.txt": "c after"},
			[]manifest.RestoreEntry{
				{Type: "copy", Source: "a.txt", Target: "a.txt"},
				{Type: "copy", Source: "app", Target: "app"},
				{Type: "copy", Source: "c.txt", Target: "c.txt"},
			}},
		// Only the entries of one module of an older setup can write one target twice.
		{"module that writes one target twice", map[string]string{"a.conf": "mine\n"}, map[string]string{"a.conf": "first\n", "b.conf": "second\n"},
			[]manifest.RestoreEntry{
				{Type: "copy", Source: "a.conf", Target: "a.conf", FromModule: "apps.older"},
				{Type: "append", Source: "b.conf", Target: "a.conf", FromModule: "apps.older"},
			}},
	}
}

// TestARestoreThatStopsAnywhereCanBeUndone stops a restore after each of its steps, for
// every kind of entry, and runs the next commands.
func TestARestoreThatStopsAnywhereCanBeUndone(t *testing.T) {
	for _, c := range stopCases() {
		t.Run(c.name, func(t *testing.T) {
			f := newStopFixture(t, c.before, c.payload, c.entries...)
			stops := f.observe(func() {
				if data := f.restore(f.manifest); stoppedEarly(data.Warnings) != "" {
					t.Errorf("a restore reports itself as stopped: %+v", data.Warnings)
				}
			})
			after := f.tree()
			if maps.Equal(after, f.before) || len(stops) < 4 {
				t.Fatalf("the restore wrote nothing, or has only %d steps", len(stops))
			}
			for _, s := range stops {
				t.Run(s.name, func(t *testing.T) {
					f := *f
					f.t = t
					want := f.before
					if !s.recorded {
						want = f.earlierUndone(want)
					}

					f.at(s)
					f.previewsAgree(s)

					data := f.revert()
					f.homeIs("after the revert", want)
					f.says("revert", s, data.Warnings)

					f.at(s)
					restored := f.restore(f.manifest)
					f.homeIs("after a new restore", after)
					f.says("restore", s, restored.Warnings)
					again := f.restore(f.manifest)
					if stoppedEarly(again.Warnings) != "" {
						t.Errorf("the restore after it repeats the warning: %+v", again.Warnings)
					}
					if again.JournalPath != "" { // two writes to one target are never up to date
						f.revert()
						f.homeIs("after the revert of the second restore", after)
					}
					if restored.JournalPath != "" {
						f.revert()
						f.homeIs("after the revert of the new restore", withoutTemporary(s.home))
					}
					f.revert()
					f.homeIs("after the last revert", func() map[string]string {
						if s.recorded {
							return f.before
						}
						return want
					}())
				})
			}
		})
	}
}

// previewsAgree runs the dry runs at a stop: they say what the live commands say, list
// what a live revert undoes, and write nothing.
func (f *stopFixture) previewsAgree(s stop) {
	f.t.Helper()
	disk := readStopTree(f.t, f.root)
	raw, err := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true, DryRun: true})
	if err != nil {
		f.t.Fatalf("restore --dry-run: %+v", err)
	}
	f.says("restore --dry-run", s, raw.(*RestoreData).Warnings)
	raw, err = RunRevert(RevertFlags{DryRun: true})
	if err != nil {
		f.t.Fatalf("revert --dry-run: %+v", err)
	}
	planned := raw.(*RevertData)
	f.says("revert --dry-run", s, planned.Warnings)
	if got := readStopTree(f.t, f.root); !maps.Equal(got, disk) {
		f.t.Errorf("the dry runs changed the disk")
	}
	if done := f.revert(); !slices.Equal(revertedTargets(planned), revertedTargets(done)) {
		f.t.Errorf("revert --dry-run = %q\nrevert = %q", revertedTargets(planned), revertedTargets(done))
	}
	f.at(s)
}
