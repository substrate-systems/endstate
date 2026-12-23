// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
)

// setAction copies name from the setup to the home, as a config module does.
func (f *stopFixture) setAction(name string) configrestore.Action {
	f.t.Helper()
	source := filepath.Join(f.root, "setup", filepath.FromSlash(name))
	info, err := os.Stat(source)
	if err != nil {
		f.t.Fatal(err)
	}
	return configrestore.Action{
		Kind: configrestore.ActionCopy, Strategy: "copy", Source: source, Target: filepath.Join(f.home, filepath.FromSlash(name)),
		SourceMode: info.Mode(), SourceIsDirectory: info.IsDir(), SnapshotRequired: true,
	}
}

// restoreSet restores one config set as a run of its own.
func (f *stopFixture) restoreSet(runID string, actions ...configrestore.Action) {
	f.t.Helper()
	pendingRevertFixture{stateDir: f.stateDir(), desktop: &pendingDesktop{}}.restoreRun(f.t, runID, actions)
}

// setCases are config sets that a stop can leave half-done in different ways.
func setCases() map[string]stopCase {
	return map[string]stopCase{
		"folder and file": {
			before: map[string]string{"app/one": "one before", "app/sub/two": "two before", "app/own": "stays", "z.txt": "z before"},
			payload: map[string]string{
				"app/one": "one after", "app/sub/two": "two after", "app/sub/three": "three after", "app/new/four": "four after", "z.txt": "z after",
			},
		},
		"folder in place of a file": {
			before:  map[string]string{"app": "a file before", "z.txt": "z before"},
			payload: map[string]string{"app/one": "one after", "app/two": "two after", "z.txt": "z after"},
		},
		"new folder": {
			payload: map[string]string{"app/one": "one after", "app/sub/two": "two after", "z.txt": "z after"},
		},
	}
}

// revertAgrees runs a dry run and then the revert. Both must list the same.
func (f *stopFixture) revertAgrees() *RevertData {
	f.t.Helper()
	disk := readStopTree(f.t, f.root)
	raw, err := RunRevert(RevertFlags{DryRun: true})
	if err != nil {
		f.t.Fatalf("revert --dry-run: %+v", err)
	}
	if got := readStopTree(f.t, f.root); !maps.Equal(got, disk) {
		f.t.Errorf("the dry run changed the disk")
	}
	planned, done := raw.(*RevertData), f.revert()
	if !slices.Equal(revertedTargets(planned), revertedTargets(done)) {
		f.t.Errorf("revert --dry-run = %q\nrevert = %q", revertedTargets(planned), revertedTargets(done))
	}
	return done
}

func finishedReverts(t *testing.T, root string) int {
	t.Helper()
	reverted, err := filepath.Glob(filepath.Join(root, "state", "config-restore", "v1", "transactions", "*", "reverted.json"))
	if err != nil {
		t.Fatal(err)
	}
	return len(reverted)
}

// TestARevertOfAConfigSetThatStopsAnywhereIsFinished stops the revert of a finished config set
// after each of its steps. A folder is then a mix of the earlier and the restored files, which
// looks like an edit.
func TestARevertOfAConfigSetThatStopsAnywhereIsFinished(t *testing.T) {
	for name, c := range setCases() {
		t.Run(name, func(t *testing.T) {
			f := newStopFixture(t, c.before, c.payload)
			f.restoreSet("apply-set", f.setAction("app"), f.setAction("z.txt"))
			after := f.tree()
			stops := f.observe(func() { f.revert() })
			f.homeIs("after the revert", f.before)
			mixed := 0
			for _, s := range stops {
				t.Run(s.name, func(t *testing.T) {
					f := *f
					f.t = t
					f.at(s)
					if finishedReverts(t, f.root) == 0 {
						if !maps.Equal(s.home, after) && !maps.Equal(s.home, f.before) {
							mixed++
						}
						f.revertAgrees()
						f.homeIs("after the next revert", f.before)
					}
					f.revertAgrees()
					f.homeIs("after the revert of the earlier restore", f.earlierUndone(f.before))
					f.nothingLeft()
				})
			}
			if mixed < 3 {
				t.Errorf("only %d stops leave a mix", mixed)
			}
		})
	}
}

// TestAFinishedSetWithAnEditedFileIsStillRefused keeps the rule for an edit without a stop, and
// keeps a copy of an edit that came after one.
func TestAFinishedSetWithAnEditedFileIsStillRefused(t *testing.T) {
	c := setCases()["folder and file"]
	f := newStopFixture(t, c.before, c.payload)
	f.restoreSet("apply-set", f.setAction("app"), f.setAction("z.txt"))
	edited := filepath.Join(f.home, "app", "one")
	if err := os.WriteFile(edited, []byte("one edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the first refusal must not open the way for the second one
		for _, dryRun := range []bool{true, false} {
			if _, err := RunRevert(RevertFlags{DryRun: dryRun}); err == nil || !strings.Contains(err.Message+strFromRemediation(err), filepath.Join(f.home, "app")) {
				t.Fatalf("revert (dry run %v) of an edited folder: %+v", dryRun, err)
			}
		}
	}
	if err := os.WriteFile(edited, []byte("one after"), 0o600); err != nil {
		t.Fatal(err)
	}

	stops := f.observe(func() { f.revert() })
	index := slices.IndexFunc(stops, func(s stop) bool { return s.home["app/one"] == "one before" })
	if index < 0 || stops[index].home["app/sub/two"] != "two after" {
		t.Fatalf("no stop inside the folder: %d", index)
	}
	f.at(stops[index])
	if err := os.WriteFile(edited, []byte("one edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := f.revertAgrees()
	f.homeIs("after the next revert", f.before)
	if data.BackupLocation == nil {
		t.Fatalf("the revert names no copy: %+v", data)
	}
	if copies := readStopTree(t, *data.BackupLocation); !slices.Contains(slices.Collect(maps.Values(copies)), "one edited") {
		t.Errorf("the edit is not in the copy: %q", copies)
	}
}

// TestAFinishedSetWithALinkIsRefused gives the step that helps: read access does not.
func TestAFinishedSetWithALinkIsRefused(t *testing.T) {
	c := setCases()["folder and file"]
	f := newStopFixture(t, c.before, c.payload)
	f.restoreSet("apply-set", f.setAction("app"), f.setAction("z.txt"))
	target, own := filepath.Join(f.home, "z.txt"), filepath.Join(f.home, "own.txt")
	moveBehindLink(t, target, own)
	_, err := RunRevert(RevertFlags{})
	remediation := strFromRemediation(err)
	if err == nil || !strings.Contains(remediation, "Change "+target+" back to the state the restore wrote") {
		t.Fatalf("revert = %+v", err)
	}
	// The earlier state is in the copy, so the message has to say where that is.
	_, copied, _ := strings.Cut(remediation, "earlier state, which is in ")
	copied, _, _ = strings.Cut(copied, ", then revert again.")
	if data, err := os.ReadFile(copied); err != nil || string(data) != "z before" {
		t.Errorf("%q names no copy of the earlier state: %q, %v", remediation, data, err)
	}
	if err := errors.Join(os.Remove(target), os.Rename(own, target)); err != nil {
		t.Fatal(err)
	}
	f.revertAgrees()
	f.homeIs("after the next revert", f.before)
}
