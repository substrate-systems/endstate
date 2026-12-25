// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// newStoppedSet restores a config set that stops after its last write, and a setup with one
// other file for the command after it.
func newStoppedSet(t *testing.T, c stopCase) *stopFixture {
	t.Helper()
	before, payload := map[string]string{"other.txt": "other before"}, map[string]string{"other.txt": "other after"}
	maps.Copy(before, c.before)
	maps.Copy(payload, c.payload)
	f := newStopFixture(t, before, payload, manifest.RestoreEntry{Type: "copy", Source: "other.txt", Target: "other.txt", Backup: true})
	f.restoreSet("apply-interrupted", f.setAction("app"), f.setAction("z.txt"))
	pendingRevertFixture{stateDir: f.stateDir()}.interrupt(t)
	return f
}

// TestAConfigSetThatStopsAnywhereIsUndone stops the restore of a config set after each of its steps,
// so also beside the temporary file of a write. Nothing of that is an edit, for a preview neither.
func TestAConfigSetThatStopsAnywhereIsUndone(t *testing.T) {
	for name, c := range setCases() {
		t.Run(name, func(t *testing.T) {
			f := newStopFixture(t, c.before, c.payload, manifest.RestoreEntry{Type: "copy", Source: "z.txt", Target: "other.txt"})
			stops := f.observe(func() { f.restoreSet("apply-interrupted", f.setAction("app"), f.setAction("z.txt")) })
			temporary := 0
			for _, s := range stops {
				t.Run(s.name, func(t *testing.T) {
					f := *f
					f.t = t
					f.at(s)
					if strings.Contains(s.name, "temporary home/") {
						temporary++
					}
					finished, err := filepath.Glob(filepath.Join(f.stateDir(), "config-restore", "v1", "transactions", "*", "journal", "terminal-*.json"))
					if err != nil || len(finished) > 0 {
						return
					}
					raw, envErr := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true, DryRun: true})
					if envErr != nil {
						t.Fatalf("restore --dry-run: %+v", envErr)
					}
					data := f.restore(f.manifest)
					if stoppedEarly(raw.(*RestoreData).Warnings)+stoppedEarly(data.Warnings) != "" {
						t.Errorf("a target counts as edited: %+v, %+v", raw.(*RestoreData).Warnings, data.Warnings)
					}
					want := maps.Clone(f.before)
					want["other.txt"] = c.payload["z.txt"]
					f.homeIs("after the next restore", want)
				})
			}
			if temporary < 3 {
				t.Errorf("only %d stops leave a temporary file", temporary)
			}
		})
	}
}

// undoEverything runs revert until nothing is left, and returns the home after each one.
func (f *stopFixture) undoEverything() []map[string]string {
	f.t.Helper()
	var homes []map[string]string
	for range 6 {
		data := f.revert()
		homes = append(homes, f.tree())
		if len(data.Results) == 0 {
			break
		}
	}
	return homes
}

// setEdits change the folder of a stopped set in ways that Endstate did not write.
var setEdits = map[string]func(t *testing.T, app string){
	"edited file": func(t *testing.T, app string) { writeStopFiles(t, app, map[string]string{"one": "by hand"}) },
	"added file":  func(t *testing.T, app string) { writeStopFiles(t, app, map[string]string{"log/today": "by hand"}) },
	"deleted file": func(t *testing.T, app string) {
		if err := os.Remove(filepath.Join(app, "one")); err != nil {
			t.Fatal(err)
		}
	},
}

// TestARecoveryLeavesATargetThatItDoesNotRecognise edits one target of a stopped config set. The
// next command says so and goes on, and revert still gives the earlier content.
func TestARecoveryLeavesATargetThatItDoesNotRecognise(t *testing.T) {
	for name, edit := range setEdits {
		t.Run(name, func(t *testing.T) {
			f := newStoppedSet(t, setCases()["folder and file"])
			app := filepath.Join(f.home, "app")
			edit(t, app)
			edited := f.tree()
			want := maps.Clone(edited)
			want["z.txt"], want["other.txt"] = "z before", "other after"

			raw, err := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true, DryRun: true})
			if err != nil {
				t.Fatalf("restore --dry-run: %+v", err)
			}
			if message := stoppedEarly(raw.(*RestoreData).Warnings); !strings.Contains(message, app) || strings.Contains(message, "z.txt") {
				t.Errorf("restore --dry-run says %q", message)
			}
			f.homeIs("after the dry run", edited)

			data := f.restore(f.manifest)
			f.homeIs("after the next restore", want)
			if message := stoppedEarly(data.Warnings); !strings.Contains(message, app) || strings.Contains(message, "z.txt") {
				t.Errorf("restore says %q", message)
			}
			if again := f.restore(f.manifest); len(again.Warnings) != 0 {
				t.Errorf("the restore after it repeats the message: %+v", again.Warnings)
			}

			f.revertAgrees()
			want["other.txt"] = "other before"
			f.homeIs("after the revert of the new restore", want)
			undone := f.revertAgrees()
			f.homeIs("after the revert of the stopped restore", f.before)
			if undone.BackupLocation == nil {
				t.Fatalf("the revert names no copy: %+v", undone)
			}
			copies := slices.Collect(maps.Values(readStopTree(t, *undone.BackupLocation)))
			if name != "deleted file" && !slices.Contains(copies, "by hand") {
				t.Errorf("the edit is not in the copy: %q", copies)
			}
			f.revertAgrees()
			f.homeIs("after the revert of the earlier restore", f.earlierUndone(f.before))
			f.nothingLeft()
		})
	}
}

// TestARevertAfterAStopUndoesAnEditedTarget goes from the stop to a revert, without a command
// between them.
func TestARevertAfterAStopUndoesAnEditedTarget(t *testing.T) {
	f := newStoppedSet(t, setCases()["folder and file"])
	app := filepath.Join(f.home, "app")
	setEdits["edited file"](t, app)
	data := f.revert()
	f.homeIs("after the revert", f.before)
	if message := stoppedEarly(data.Warnings); !strings.Contains(message, app) || !strings.Contains(message, "This revert undid it.") {
		t.Errorf("revert says %q", message)
	}
	if want := []string{app + " reverted", filepath.Join(f.home, "z.txt") + " reverted"}; !slices.Equal(revertedTargets(data), want) {
		t.Errorf("revert lists %q, want %q", revertedTargets(data), want)
	}
}

// leavesOneObject runs the commands after a stop whose target Endstate cannot compare: the next
// restore names it and goes on, and the revert keeps it and names the copy of the earlier content.
func (f *stopFixture) leavesOneObject(name, reason, earlier string) {
	f.t.Helper()
	want := f.tree()
	want["z.txt"], want["other.txt"] = "z before", "other after"
	if message := stoppedEarly(f.restore(f.manifest).Warnings); !strings.Contains(message, filepath.Join(f.home, name)) {
		f.t.Errorf("restore says %q", message)
	}
	f.homeIs("after the next restore", want)
	f.revertAgrees()
	want["other.txt"] = "other before"
	f.keepsOneTarget(name, reason, earlier, want)
}

// TestARecoveryLeavesATargetThatBecameALink has the two places where a link can stand.
func TestARecoveryLeavesATargetThatBecameALink(t *testing.T) {
	t.Run("the target", func(t *testing.T) {
		f := newStoppedSet(t, setCases()["folder and file"])
		moveBehindLink(t, filepath.Join(f.home, "app"), filepath.Join(f.home, "own"))
		f.leavesOneObject("app", "is now a link", "one before")
	})
	// The recovery cannot compare a folder with a link in it. The revert copies the link with it, but
	// on Windows, where most accounts may not make a link, it keeps the folder and names the link.
	t.Run("in the target", func(t *testing.T) {
		f := newStoppedSet(t, setCases()["folder and file"])
		current := filepath.Join(f.home, "app", "current")
		link(t, "one", current)
		if runtime.GOOS == "windows" {
			f.leavesOneObject("app", current+", which is a link", "one before")
			return
		}
		if message := stoppedEarly(f.restore(f.manifest).Warnings); !strings.Contains(message, filepath.Join(f.home, "app")) {
			t.Errorf("restore says %q", message)
		}
		homes := f.undoEverything()
		if !maps.Equal(homes[1], f.before) || !maps.Equal(homes[2], f.earlierUndone(f.before)) {
			t.Errorf("homes = %q", homes)
		}
	})
}

// TestARecoveryThatStopsAnywhereLosesNothing stops the command after a stopped config set after
// each of its steps, so also between two files of a folder that the recovery puts back.
func TestARecoveryThatStopsAnywhereLosesNothing(t *testing.T) {
	type stopped struct {
		stopCase
		edit func(t *testing.T, app string)
	}
	cases := make(map[string]stopped)
	for name, c := range setCases() {
		cases[name] = stopped{stopCase: c}
	}
	for name, edit := range setEdits {
		cases[name] = stopped{setCases()["folder and file"], edit}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newStoppedSet(t, c.stopCase)
			if c.edit != nil {
				c.edit(t, filepath.Join(f.home, "app"))
			}
			stops := f.observe(func() { f.restore(f.manifest) })
			mixed := 0
			for _, s := range stops {
				t.Run(s.name, func(t *testing.T) {
					f := *f
					f.t = t
					f.at(s)
					homes := f.undoEverything()
					last := homes[len(homes)-1]
					if want := f.earlierUndone(f.before); !maps.Equal(last, want) {
						t.Errorf("after the last revert:\nhome = %q\nwant = %q", last, want)
					}
					if slices.ContainsFunc(homes, func(home map[string]string) bool { return maps.Equal(home, f.before) }) {
						mixed++
					} else if c.edit != nil {
						t.Errorf("no revert gave the state before the stopped restore: %q", homes)
					}
					f.nothingLeft()
				})
			}
			if mixed < 3 {
				t.Errorf("only %d stops leave something for a revert", mixed)
			}
		})
	}
}

// TestAStoppedSetWithADesktopSettingAndAnEditedFile keeps nothing waiting: the setting goes back,
// and the file is in the history.
func TestAStoppedSetWithADesktopSettingAndAnEditedFile(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	other, second := f.copyAction(t, "other.json")
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied, other, f.desktopAction(false)})
	f.interrupt(t)
	f.file(t, "settings.json", "edited by the person")
	data := revertData(t, RevertFlags{})
	if data.PendingCount != 0 || data.Outcome != "complete" || f.shown() != "absent" {
		t.Fatalf("revert data = %+v, setting %s", data, f.shown())
	}
	f.wantFile(t, target, "before")
	f.wantFile(t, second, "before")
	if message := stoppedEarly(data.Warnings); !strings.Contains(message, target) || strings.Contains(message, second) {
		t.Errorf("revert says %q", message)
	}
	if again := revertData(t, RevertFlags{}); len(again.Results) != 0 || len(again.Warnings) != 0 {
		t.Errorf("the next revert = %+v", again)
	}
}

// TestARevertChangesNoSettingThatItKept has a setting whose value the older restore also wrote. The
// recovery of the stopped restore keeps it as the person's choice, and so must the undo of the
// older one in the same command.
func TestARevertChangesNoSettingThatItKept(t *testing.T) {
	f := newPendingRevertFixture(t)
	identity := f.desktopTarget.Identity()
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{copied, f.desktopAction(true)})
	f.desktop.values[identity] = desktopsettings.Value{Type: "boolean"}
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{f.desktopAction(false)})
	f.interrupt(t)
	shown := true
	f.desktop.values[identity] = desktopsettings.Value{Type: "boolean", Present: true, Value: &shown}

	if data := revertData(t, RevertFlags{}); data.KeptCount != 2 || data.PendingCount != 0 || data.Outcome != "complete" || f.shown() != "true" {
		t.Fatalf("revert = %+v, setting %s", data, f.shown())
	}
	f.wantFile(t, target, "before")
	if again := revertData(t, RevertFlags{}); len(again.Results) != 0 || f.shown() != "true" {
		t.Errorf("the next revert = %+v, setting %s", again, f.shown())
	}
}

// storeName is each name that release 2.37.0 knows in its store.
var storeName = regexp.MustCompile(`^(transactions/ID/(transaction\.json|reverted\.json|journal/(intent|terminal-ID)\.json|snapshots/\d{6}/prior.*)|` +
	`legacy-(members|reverts)/ID\.json|legacy-revert-work/.*|.*/\.(intent|marker|store-record)-\d+\.tmp)$`)

// TestAnOlderEngineReadsTheHistoryAfterAStop has the names that a stop leaves. Release 2.37.0
// refuses every restore and revert when its store holds a name that it does not know, so each new
// record stands beside the store.
func TestAnOlderEngineReadsTheHistoryAfterAStop(t *testing.T) {
	ids := regexp.MustCompile(`[0-9a-f]{32,}`)
	c := setCases()["folder and file"]
	for beside, stops := range map[string]func() []stop{
		"open": func() []stop {
			f := newStoppedSet(t, c)
			setEdits["edited file"](t, filepath.Join(f.home, "app"))
			return f.observe(func() { f.restore(f.manifest) })
		},
		"reverting": func() []stop {
			f := newStopFixture(t, c.before, c.payload)
			f.restoreSet("apply-set", f.setAction("app"), f.setAction("z.txt"))
			return f.observe(func() { f.revert() })
		},
	} {
		used := false
		for _, s := range stops() {
			folder := filepath.Join(s.dir, "state", "config-restore")
			records, err := os.ReadDir(filepath.Join(folder, beside))
			used = used || err == nil && len(records) > 0
			for name := range readStopTree(t, filepath.Join(folder, "v1")) {
				if name = ids.ReplaceAllString(name, "ID"); !storeName.MatchString(name) {
					t.Errorf("%s: the store holds %s", s.name, name)
				}
			}
		}
		if !used {
			t.Errorf("no stop has a record in %s", beside)
		}
	}
}
