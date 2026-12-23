// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// restoreCopies restores the manifest and gives the copy of each target by its name.
func (f *stopFixture) restoreCopies() map[string]string {
	f.t.Helper()
	copies := map[string]string{}
	for _, result := range f.restore(f.manifest).Results {
		name, err := filepath.Rel(f.home, result.Target)
		if err != nil || result.BackupPath == "" {
			f.t.Fatalf("result = %+v, %v", result, err)
		}
		copies[filepath.ToSlash(name)] = result.BackupPath
	}
	return copies
}

// TestAStoppedRevertPutsBackWhatTheCopyHoldsNow changes the copy of a folder after each step at which
// a revert can stop, as a file browser does that leaves a file of its own in it.
func TestAStoppedRevertPutsBackWhatTheCopyHoldsNow(t *testing.T) {
	f := newTwoTargetFixture(t)
	app := f.restoreCopies()["app"]
	tried := 0
	for _, s := range f.observe(func() { f.revert() }) {
		work := filepath.Join(s.dir, "state", "config-restore", "v1")
		prepared, _ := filepath.Glob(filepath.Join(work, "legacy-revert-work", "*", "entry-*.json"))
		undone, _ := filepath.Glob(filepath.Join(work, "legacy-reverts", "*.json"))
		if len(prepared) == 0 || len(undone) > 0 {
			continue
		}
		tried++
		f.at(s)
		writeStopFiles(t, app, map[string]string{"view": "of a browser"})
		if _, err := RunRevert(RevertFlags{}); err != nil {
			t.Errorf("%s: %s", s.name, err.Message)
			continue
		}
		tree := f.tree()
		if tree["app/one"] != "one before" || tree["app/sub/two"] != "two before" || tree["z.txt"] != "z before" {
			t.Errorf("%s: home = %q", s.name, tree)
		}
		f.revertAll()
		f.nothingLeft()
	}
	if tried < 10 {
		t.Fatalf("only %d steps", tried)
	}
}

// TestARevertGoesOnAfterTheCopiesBecameReadable follows the advice of the error: the person makes all
// copies of the restore readable, which changes the mode of a copy that was fine.
func TestARevertGoesOnAfterTheCopiesBecameReadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	f := newTwoTargetFixture(t)
	copies := f.restoreCopies()
	one := filepath.Join(copies["app"], "one")
	if err := os.Chmod(one, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := RunRevert(RevertFlags{}); err == nil {
		t.Fatal("the revert did not stop at a copy that it cannot read")
	}
	for _, path := range []string{one, copies["z.txt"]} {
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	f.revert()
	if tree := f.tree(); tree["app/one"] != "one before" || tree["z.txt"] != "z before" {
		t.Errorf("home = %q", tree)
	}
}

// TestAWriteThatChangedNothingIsNotUndone lets the write of a file fail. The person edits the file
// later, so a revert has to leave it, also while its folder is still read-only.
func TestAWriteThatChangedNothingIsNotUndone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	for name, mode := range map[string]os.FileMode{"writable again": 0o700, "still read-only": 0o500} {
		t.Run(name, func(t *testing.T) {
			f := newStopFixture(t, map[string]string{"a/a.txt": "before"}, map[string]string{"a.txt": "after"},
				manifest.RestoreEntry{Type: "copy", Source: "a.txt", Target: "a/a.txt"})
			folder := filepath.Join(f.home, "a")
			t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
			end := checkpoint.Observe(func(step, _ string) {
				if step == "recorded" {
					_ = os.Chmod(folder, 0o500)
				}
			})
			results := f.restore(f.manifest).Results
			end()
			if len(results) != 1 || results[0].Status != "failed" || f.tree()["a/a.txt"] != "before" {
				t.Fatalf("results = %+v, home = %q", results, f.tree())
			}
			if err := os.Chmod(folder, mode); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, "a.txt"), []byte("edited later"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := RunRevert(RevertFlags{}); err != nil {
				t.Error(err.Message)
			}
			if got := f.tree()["a/a.txt"]; got != "edited later" {
				t.Errorf("a.txt = %q", got)
			}
		})
	}
}

// TestAStopLeavesAnUnfinishedFileInTheWorkFolder has what a stop leaves on Windows of the file from
// which a registry key is imported. The next command removes it on every system.
func TestAStopLeavesAnUnfinishedFileInTheWorkFolder(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	tried := 0
	for _, s := range f.observe(func() { f.revert() }) {
		prepared, _ := filepath.Glob(filepath.Join(s.dir, "state", "config-restore", "v1", "legacy-revert-work", "*", "entry-*.json"))
		if len(prepared) == 0 {
			continue
		}
		relative, err := filepath.Rel(s.dir, filepath.Dir(prepared[0]))
		if err != nil {
			t.Fatal(err)
		}
		for name, command := range map[string]func(){
			"restore": func() { f.restore(f.manifest) },
			"revert":  func() { f.revert() },
		} {
			f.at(s)
			unfinished := filepath.Join(f.root, relative, ".endstate-write-4176744868")
			if err := os.WriteFile(unfinished, []byte("part"), 0o600); err != nil {
				t.Fatal(err)
			}
			command()
			if _, err := os.Lstat(unfinished); !os.IsNotExist(err) {
				t.Errorf("%s: the unfinished file stays: %v", name, err)
			}
			f.revertAll()
			f.nothingLeft()
			tried++
		}
		break
	}
	if tried != 2 {
		t.Fatalf("%d commands tried", tried)
	}
}
