// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// threeTargets is a computer on which a restore of three targets ran, with the stops that
// left a record: one in the middle of a write, and the last one before the journal.
func threeTargets(t *testing.T) (f *stopFixture, unfinished, finished stop) {
	t.Helper()
	index := slices.IndexFunc(stopCases(), func(c stopCase) bool { return c.name == "three targets" })
	c := stopCases()[index]
	f = newStopFixture(t, c.before, c.payload, c.entries...)
	// An earlier version orders a journal by its second. Nobody starts two restores in one.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
	for _, s := range f.observe(func() { f.restore(f.manifest) }) {
		if s.open && len(s.finished) == 1 && len(s.unfinished) == 1 {
			unfinished = s
		}
		if s.open && len(s.finished) == 3 && finished.dir == "" {
			finished = s // later stops have the journal as well
		}
	}
	if unfinished.dir == "" || finished.dir == "" {
		t.Fatal("the restore has no stop with an open record")
	}
	f.after = f.tree()
	return f, unfinished, finished
}

// revertAll undoes every restore that is in the history.
func (f *stopFixture) revertAll() {
	f.t.Helper()
	for range 6 {
		if data := f.revert(); len(data.Results) == 0 {
			return
		}
	}
	f.t.Error("there is always another restore to undo")
}

func (f *stopFixture) openFolders() []string {
	folders, _ := filepath.Glob(filepath.Join(f.stateDir(), "config-restore", "open", "*"))
	return slices.DeleteFunc(folders, func(path string) bool { return strings.HasSuffix(path, ".done") })
}

func (f *stopFixture) nothingLeft() {
	f.t.Helper()
	if left, _ := filepath.Glob(filepath.Join(f.stateDir(), "config-restore", "open", "*")); len(left) != 0 {
		f.t.Errorf("records stay: %q", left)
	}
}

// TestTheFinishOfAStoppedRestoreCanStop stops the next command after each of its steps, and
// then the one after it as well. Everything stays undoable, and the message comes until the
// records are closed.
func TestTheFinishOfAStoppedRestoreCanStop(t *testing.T) {
	f, unfinished, finished := threeTargets(t)
	commands := map[string]func(f *stopFixture){
		"revert":  func(f *stopFixture) { f.revert() },
		"restore": func(f *stopFixture) { f.restore(f.manifest) },
	}
	for from, first := range map[string]stop{"unfinished": unfinished, "finished": finished} {
		for name, command := range commands {
			t.Run(from+" "+name, func(t *testing.T) {
				f := *f
				f.t = t
				f.at(first)
				seconds := f.observe(func() { command(&f) })
				// The journal is written, the records are closed, and they are removed. A system
				// that syncs a folder after each new name in it has more steps.
				if len(seconds) < 3 {
					t.Fatalf("the command has only %d steps", len(seconds))
				}
				for index, second := range seconds {
					t.Run(second.name, func(t *testing.T) {
						f := f
						f.t = t
						f.at(second)
						f.ends(name)

						f.at(second)
						thirds := f.observe(func() { command(&f) })
						if len(thirds) == 0 {
							return // the command had nothing left to do
						}
						f.at(thirds[index%len(thirds)])
						f.ends(name + " twice")
					})
				}
			})
		}
	}
}

// ends checks a disk that a stopped finish left: the next command says what it has to, and
// reverts bring every target back.
func (f *stopFixture) ends(what string) {
	f.t.Helper()
	open := f.openFolders()
	undone, _ := filepath.Glob(filepath.Join(f.stateDir(), "config-restore", "v1", "legacy-reverts", "*.json"))
	data := f.revert()
	if message := stoppedEarly(data.Warnings); len(undone) == 0 && (message != "") != (len(open) > 0) {
		f.t.Errorf("%s: warning = %q with the records %q", what, message, open)
	}
	if again := f.revert(); stoppedEarly(again.Warnings) != "" {
		f.t.Errorf("%s: the message comes again: %+v", what, again.Warnings)
	}
	f.revertAll()
	f.homeIs(what+": after all reverts", f.earlierUndone(f.before))
	f.nothingLeft()
}

// TestOnlyOneCommandFinishesAStoppedRestore starts another command at each step of the finish.
func TestOnlyOneCommandFinishesAStoppedRestore(t *testing.T) {
	f, unfinished, _ := threeTargets(t)
	f.at(unfinished)
	tried := 0
	end := checkpoint.Observe(func(step, path string) {
		if step == "synced" || step == "placed" {
			return
		}
		tried++
		for name, begin := range map[string]func(context.Context) (*configrestore.Guard, error){
			"live": func(ctx context.Context) (*configrestore.Guard, error) {
				return configrestore.BeginLive(ctx, f.stateDir(), "second", nil)
			},
			"preview": func(ctx context.Context) (*configrestore.Guard, error) {
				return configrestore.BeginPreviewWithBoundary(ctx, f.stateDir(), nil, nil)
			},
		} {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			guard, err := begin(ctx)
			cancel()
			if err == nil {
				t.Errorf("a second %s command runs at %s %s", name, step, path)
				_ = guard.Close()
			}
		}
	})
	f.revert()
	end()
	if tried < 5 {
		t.Fatalf("only %d steps", tried)
	}
	f.homeIs("after the revert", f.before)
	f.revertAll()
	f.homeIs("after all reverts", f.earlierUndone(f.before))
}

// TestAnEarlierVersionCanUndoTheJournalFirst has a journal that is written but not registered.
// An earlier version does not know the records, and registers and undoes the journal itself.
func TestAnEarlierVersionCanUndoTheJournalFirst(t *testing.T) {
	f, unfinished, _ := threeTargets(t)
	f.at(unfinished)
	seconds := f.observe(func() { f.revert() })
	index := slices.IndexFunc(seconds, func(s stop) bool {
		journals, _ := filepath.Glob(filepath.Join(s.dir, "logs", "restore-journal-*.json"))
		return len(journals) == 2
	})
	if index < 0 {
		t.Fatal("the finish has no step after which the journal is written")
	}
	open, away := filepath.Join(f.stateDir(), "config-restore", "open"), filepath.Join(f.root, "away")
	hidden := func(t *testing.T, command func()) {
		t.Helper()
		if err := os.Rename(open, away); err != nil {
			t.Fatal(err)
		}
		command()
		if err := os.RemoveAll(open); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(away, open); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("undoes it", func(t *testing.T) {
		f := *f
		f.t = t
		f.at(seconds[index])
		hidden(t, func() { f.revert() })
		f.homeIs("after the revert of the earlier version", f.before)
		if message := stoppedEarly(f.restore(f.manifest).Warnings); message != "" {
			t.Errorf("a restore that is undone is reported: %q", message)
		}
		f.homeIs("after a new restore", f.after)
		f.revert()
		f.homeIs("after its revert", f.before)
		f.revert()
		f.homeIs("after the revert of the earlier restore", f.earlierUndone(f.before))
		f.nothingLeft()
	})
	t.Run("restores after it", func(t *testing.T) {
		f := *f
		f.t = t
		f.at(seconds[index])
		hidden(t, func() { f.restore(f.manifest) })
		data := f.revert()
		if message := stoppedEarly(data.Warnings); !strings.Contains(message, "It is in the history") {
			t.Errorf("warnings = %+v", data.Warnings)
		}
		f.revertAll()
		f.homeIs("after all reverts", f.earlierUndone(f.before))
		f.nothingLeft()
	})
}

// openRecords returns the records of the stopped restore.
func (f *stopFixture) openRecords() []string {
	f.t.Helper()
	records, _ := filepath.Glob(filepath.Join(f.stateDir(), "config-restore", "open", "*", "[0-9]*.json"))
	if len(records) == 0 {
		f.t.Fatal("no open record")
	}
	return records
}

func change(t *testing.T, path, old, new string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(old)) {
		t.Fatalf("%s does not hold %q", path, old)
	}
	if err := os.WriteFile(path, bytes.Replace(data, []byte(old), []byte(new), 1), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestRecordsThatCannotBeUsedBlockNothing has a stopped restore whose records are damaged, of a
// newer version, empty or foreign.
func TestRecordsThatCannotBeUsedBlockNothing(t *testing.T) {
	f, _, finished := threeTargets(t)
	run := func(name string, test func(t *testing.T, f *stopFixture)) {
		t.Run(name, func(t *testing.T) {
			f := *f
			f.t = t
			f.at(finished)
			test(t, &f)
		})
	}
	// quiet runs a restore after the message, which must bring back all but earlier.txt.
	quiet := func(f *stopFixture) {
		f.t.Helper()
		want := maps.Clone(f.after)
		want["earlier.txt"] = f.tree()["earlier.txt"]
		if message := stoppedEarly(f.restore(f.manifest).Warnings); message != "" {
			f.t.Errorf("the message comes again: %q", message)
		}
		f.homeIs("after a restore", want)
		f.nothingLeft()
	}

	run("one damaged", func(t *testing.T, f *stopFixture) {
		damaged := f.openRecords()[1]
		change(t, damaged, `"action":"restored"`, `"action":"Restored"`)
		broken, _ := os.ReadFile(damaged)
		kept := filepath.Join(f.stateDir(), "config-restore", "damaged", filepath.Base(filepath.Dir(damaged))+"-"+filepath.Base(damaged))

		raw, err := RunRevert(RevertFlags{DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if message := stoppedEarly(raw.(*RevertData).Warnings); !strings.Contains(message, kept) {
			t.Errorf("the dry run does not name %s: %q", kept, message)
		}
		if message := stoppedEarly(f.revert().Warnings); !strings.Contains(message, kept) {
			t.Errorf("the revert does not name %s: %q", kept, message)
		}
		if data, err := os.ReadFile(kept); err != nil || !bytes.Equal(data, broken) {
			t.Errorf("the damaged record is not kept: %v", err)
		}
		want := maps.Clone(f.before)
		want["app/one"], want["app/two"] = f.after["app/one"], f.after["app/two"]
		f.homeIs("after the revert", want)
		quiet(f)
	})
	run("all damaged", func(t *testing.T, f *stopFixture) {
		for _, path := range f.openRecords() {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if message := stoppedEarly(f.revert().Warnings); !strings.Contains(message, "damaged") {
			t.Errorf("message = %q", message)
		}
		f.homeIs("after the revert", f.earlierUndone(f.after))
		quiet(f)
	})
	run("cannot be read", func(t *testing.T, f *stopFixture) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("a folder mode does not stop this user")
		}
		folder := filepath.Dir(f.openRecords()[0])
		if err := os.Chmod(folder, 0); err != nil {
			t.Fatal(err)
		}
		message := stoppedEarly(f.revert().Warnings)
		if err := os.Chmod(folder+".damaged", 0o700); err != nil {
			t.Fatal(errors.Join(err, os.Chmod(folder, 0o700)))
		}
		if !strings.Contains(message, folder+".damaged") {
			t.Errorf("message = %q", message)
		}
		f.homeIs("after the revert", f.earlierUndone(f.after))
		if err := os.RemoveAll(folder + ".damaged"); err != nil {
			t.Fatal(err)
		}
		quiet(f)
	})
	run("newer version", func(t *testing.T, f *stopFixture) {
		change(t, f.openRecords()[2], `"version":1`, `"version":2`)
		folder := filepath.Dir(f.openRecords()[2])
		records := readStopTree(t, folder)
		for range 2 {
			if message := stoppedEarly(f.restore(f.manifest).Warnings); !strings.Contains(message, folder) {
				t.Errorf("message = %q", message)
			}
		}
		f.homeIs("after a restore", f.after)
		if message := stoppedEarly(f.revert().Warnings); !strings.Contains(message, folder) {
			t.Errorf("message = %q", message)
		}
		f.homeIs("after the revert", f.earlierUndone(f.after))
		if got := readStopTree(t, folder); !maps.Equal(got, records) {
			t.Errorf("the records changed: %q", got)
		}
	})
	run("empty and foreign", func(t *testing.T, f *stopFixture) {
		open := filepath.Join(f.stateDir(), "config-restore", "open")
		if err := os.RemoveAll(filepath.Dir(f.openRecords()[0])); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(open, strings.Repeat("a", 32)), 0o700); err != nil {
			t.Fatal(err)
		}
		writeStopFiles(t, open, map[string]string{"notes.txt": "mine", "folder/file": "mine", strings.Repeat("b", 32): "mine"})
		foreign := map[string]string{"notes.txt": "mine", "folder/file": "mine", strings.Repeat("b", 32): "mine"}
		if message := stoppedEarly(f.revert().Warnings); message != "" {
			t.Errorf("message = %q", message)
		}
		f.homeIs("after the revert", f.earlierUndone(f.after))
		if got := readStopTree(t, open); !maps.Equal(got, foreign) {
			t.Errorf("foreign files = %q", got)
		}
		if _, err := os.Lstat(filepath.Join(open, strings.Repeat("a", 32))); !os.IsNotExist(err) {
			t.Errorf("the empty folder stays: %v", err)
		}
	})
	run("foreign file between the records", func(t *testing.T, f *stopFixture) {
		folder := filepath.Dir(f.openRecords()[0])
		writeStopFiles(t, folder, map[string]string{"notes.txt": "mine"})
		if message := stoppedEarly(f.revert().Warnings); message == "" {
			t.Error("the stopped restore is not named")
		}
		f.homeIs("after the revert", f.before)
		if message := stoppedEarly(f.restore(f.manifest).Warnings); message != "" {
			t.Errorf("the message comes again: %q", message)
		}
		if got := readStopTree(t, folder+".done"); !maps.Equal(got, map[string]string{"notes.txt": "mine"}) {
			t.Errorf("folder of records = %q", got)
		}
	})
}

// TestAWriteThatFailsHalfwayCanBeUndone lets a write fail while the restore runs. The target
// that is half written is in the history like the others.
func TestAWriteThatFailsHalfwayCanBeUndone(t *testing.T) {
	block := func(t *testing.T, path string) {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		writeStopFiles(t, path, map[string]string{"in the way": "x"})
	}
	for _, c := range []struct {
		name            string
		before, payload map[string]string
		entry           manifest.RestoreEntry
		// step and path say when the write is blocked, and blocked where.
		step, path, blocked string
		// after is the number of steps like it that come first.
		after int
	}{
		{"folder", map[string]string{"app/a": "a before", "app/b": "b before"}, map[string]string{"app/a": "a after", "app/b": "b after"},
			manifest.RestoreEntry{Type: "copy", Source: "app", Target: "app"}, "written", "home/app/a", "app/b", 0},
		{"merge", map[string]string{"a.json": `{"mine":1}`}, map[string]string{"a.json": `{"new":2}`},
			manifest.RestoreEntry{Type: "merge-json", Source: "a.json", Target: "a.json"}, "recorded", "", "a.json", 0},
		{"delete-glob", map[string]string{"cache/1.tmp": "one", "cache/2.tmp": "two"}, nil,
			manifest.RestoreEntry{Type: "delete-glob", Target: "cache", Pattern: "*.tmp"}, "recorded", "", "cache/2.tmp", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newStopFixture(t, c.before, c.payload, c.entry)
			end := checkpoint.Observe(func(step, path string) {
				if step != c.step || (c.path != "" && path != filepath.Join(f.root, filepath.FromSlash(c.path))) {
					return
				}
				if c.after == 0 {
					block(t, filepath.Join(f.home, filepath.FromSlash(c.blocked)))
				}
				c.after--
			})
			data := f.restore(f.manifest)
			end()
			if !slices.ContainsFunc(data.Results, func(result restore.RestoreResult) bool { return result.Status == "failed" && result.Error != "" }) {
				t.Fatalf("the restore did not fail: %+v", data.Results)
			}
			if message := stoppedEarly(data.Warnings); message != "" {
				t.Errorf("a finished command reports itself as stopped: %q", message)
			}
			f.revert()
			f.homeIs("after the revert", f.before)
			f.nothingLeft()
		})
	}
}

// A finished restore whose records cannot be closed is still finished: it succeeds, and the next
// command does not call it stopped.
func TestAFinishedRestoreSucceedsWhenItsRecordsCannotBeClosed(t *testing.T) {
	f := newStopFixture(t, map[string]string{"a.txt": "a before"}, map[string]string{"a.txt": "a after"},
		manifest.RestoreEntry{Type: "copy", Source: "a.txt", Target: "a.txt"})
	end := checkpoint.Observe(func(step, path string) {
		if step == "marked" {
			// With a folder in the way, the rename of the records fails on every system.
			writeStopFiles(t, filepath.Dir(path)+".done", map[string]string{"in the way": "x"})
		}
	})
	f.restore(f.manifest)
	end()
	if message := stoppedEarly(f.revert().Warnings); message != "" {
		t.Errorf("message = %q", message)
	}
	f.homeIs("after the revert", f.before)
}

// The restore that finishes a stopped one must not ask for itself.
func TestTheRestoreThatFinishesAStoppedOneDoesNotAskForItself(t *testing.T) {
	f := newStopFixture(t, map[string]string{"a.txt": "a before"}, map[string]string{"a.txt": "a after"},
		manifest.RestoreEntry{Type: "copy", Source: "a.txt", Target: "a.txt"})
	stops := f.observe(func() { f.restore(f.manifest) })
	index := slices.IndexFunc(stops, func(s stop) bool { return s.open })
	if index < 0 {
		t.Fatal("no stop leaves an unfinished restore")
	}
	f.at(stops[index])
	message := stoppedEarly(f.restore(f.manifest).Warnings)
	if strings.Contains(message, "run the same restore") || !strings.Contains(message, "A restore of the same manifest finishes it.") {
		t.Errorf("message = %q", message)
	}
}
