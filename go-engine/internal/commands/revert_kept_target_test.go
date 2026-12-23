// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func link(t *testing.T, text, path string) {
	t.Helper()
	if err := os.Symlink(text, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("this account may not make links: %v", err)
		}
		t.Fatal(err)
	}
}

// moveBehindLink is what a person does who keeps settings in a folder of their own.
func moveBehindLink(t *testing.T, path, to string) {
	t.Helper()
	if err := os.Rename(path, to); err != nil {
		t.Fatal(err)
	}
	link(t, to, path)
}

// keepsOneTarget runs revert twice. The first one must keep the target name for the reason, name
// its copy, and undo the rest. The second one must undo the restore before it.
func (f *stopFixture) keepsOneTarget(name, reason, earlier string, want map[string]string) {
	f.t.Helper()
	target := filepath.Join(f.home, filepath.FromSlash(name))
	data := f.revertAgrees()
	f.homeIs("after the revert", want)
	kept := 0
	for _, item := range data.Results {
		if item.TargetPath != target {
			if item.Status != "reverted" {
				f.t.Errorf("another target = %+v", item)
			}
			continue
		}
		kept++
		if item.Status != "kept" || item.Action != "skipped" || !strings.Contains(item.Reason, reason) {
			f.t.Errorf("item = %+v, want kept because %q", item, reason)
		}
		if !strings.Contains(strings.Join(readCopy(f.t, item.BackupUsed), "\n"), earlier) {
			f.t.Errorf("the copy %q does not hold %q", item.BackupUsed, earlier)
		}
	}
	if kept == 0 || data.KeptCount != kept || data.Outcome != "complete" {
		f.t.Errorf("revert = %+v, want %s kept", data, target)
	}
	if left, _ := filepath.Glob(filepath.Join(f.home, ".endstate-revert-*")); len(left) != 0 {
		f.t.Errorf("the revert left %q", left)
	}

	f.revertAgrees()
	f.homeIs("after the second revert", f.earlierUndone(want))
}

// readCopy returns the contents of a copy, which is a file or a folder.
func readCopy(t *testing.T, path string) []string {
	t.Helper()
	var contents []string
	err := filepath.WalkDir(path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		contents = append(contents, string(data))
		return err
	})
	if err != nil {
		t.Fatalf("read the copy: %v", err)
	}
	return contents
}

func newTwoTargetFixture(t *testing.T) *stopFixture {
	return newStopFixture(t,
		map[string]string{"app/one": "one before", "app/sub/two": "two before", "z.txt": "z before"},
		map[string]string{"app/one": "one after", "app/sub/two": "two after", "z.txt": "z after"},
		manifest.RestoreEntry{Type: "copy", Source: "app", Target: "app"},
		manifest.RestoreEntry{Type: "copy", Source: "z.txt", Target: "z.txt"})
}

// TestAnOlderRestoreCanReplaceAKeptTarget has two restores of one file. A kept target leaves no
// record, so the undo of the older restore replaces it once it is a file again, and keeps a copy.
func TestAnOlderRestoreCanReplaceAKeptTarget(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	writeStopFiles(t, filepath.Join(f.root, "setup"), map[string]string{"z.txt": "z newer"})
	f.restore(f.manifest)
	target, own := filepath.Join(f.home, "z.txt"), filepath.Join(f.home, "own.txt")
	moveBehindLink(t, target, own)
	if data := f.revertAgrees(); !slices.ContainsFunc(data.Results, func(item RevertItem) bool {
		return item.TargetPath == target && item.Status == "kept" && strings.Contains(item.Remediation, "an older change")
	}) {
		t.Errorf("revert = %+v, want z.txt kept", data)
	}
	if err := errors.Join(os.Remove(target), os.Remove(own)); err != nil {
		t.Fatal(err)
	}
	writeStopFiles(t, f.home, map[string]string{"z.txt": "mine"})
	data := f.revertAgrees()
	f.homeIs("after the revert of the older restore", f.before)
	if data.BackupLocation == nil || !slices.Contains(readCopy(t, *data.BackupLocation), "mine") {
		t.Errorf("no copy of what the older restore replaced: %+v", data)
	}
}

// TestRevertKeepsATargetThatBecameALink has the targets that a revert may not write through.
// Refusing them would leave this restore the newest one for good.
func TestRevertKeepsATargetThatBecameALink(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		f := newTwoTargetFixture(t)
		f.restore(f.manifest)
		moveBehindLink(t, filepath.Join(f.home, "z.txt"), filepath.Join(f.home, "own.txt"))
		want := f.tree()
		want["app/one"], want["app/sub/two"] = "one before", "two before"
		f.keepsOneTarget("z.txt", "is now a link", "z before", want)
	})
	t.Run("folder", func(t *testing.T) {
		f := newTwoTargetFixture(t)
		f.restore(f.manifest)
		moveBehindLink(t, filepath.Join(f.home, "app"), filepath.Join(f.home, "own"))
		want := f.tree()
		want["z.txt"] = "z before"
		f.keepsOneTarget("app", "is now a link", "one before", want)
	})
	t.Run("folder above it", func(t *testing.T) {
		f := newStopFixture(t, map[string]string{"set/deep/a.txt": "a before", "z.txt": "z before"}, map[string]string{"a.txt": "a after", "z.txt": "z after"},
			manifest.RestoreEntry{Type: "copy", Source: "a.txt", Target: "set/deep/a.txt"},
			manifest.RestoreEntry{Type: "copy", Source: "z.txt", Target: "z.txt"})
		f.restore(f.manifest)
		moveBehindLink(t, filepath.Join(f.home, "set"), filepath.Join(f.home, "own"))
		want := f.tree()
		want["z.txt"] = "z before"
		f.keepsOneTarget("set/deep/a.txt", filepath.Join(f.home, "set")+" is now a link", "a before", want)
	})
	t.Run("file in place of the folder above it", func(t *testing.T) {
		f := newStopFixture(t, map[string]string{"set/a.txt": "a before", "z.txt": "z before"}, map[string]string{"a.txt": "a after", "z.txt": "z after"},
			manifest.RestoreEntry{Type: "copy", Source: "a.txt", Target: "set/a.txt"},
			manifest.RestoreEntry{Type: "copy", Source: "z.txt", Target: "z.txt"})
		f.restore(f.manifest)
		if err := os.RemoveAll(filepath.Join(f.home, "set")); err != nil {
			t.Fatal(err)
		}
		writeStopFiles(t, f.home, map[string]string{"set": "mine"})
		want := f.tree()
		want["z.txt"] = "z before"
		f.keepsOneTarget("set/a.txt", filepath.Join(f.home, "set")+" is now a file", "a before", want)
	})
	t.Run("two entries for it", func(t *testing.T) {
		f := newStopFixture(t, map[string]string{"a.conf": "mine\n", "z.txt": "z before"}, map[string]string{"a.conf": "first\n", "b.conf": "second\n", "z.txt": "z after"},
			manifest.RestoreEntry{Type: "copy", Source: "a.conf", Target: "a.conf", FromModule: "apps.older"},
			manifest.RestoreEntry{Type: "append", Source: "b.conf", Target: "a.conf", FromModule: "apps.older"},
			manifest.RestoreEntry{Type: "copy", Source: "z.txt", Target: "z.txt", FromModule: "apps.older"})
		f.restore(f.manifest)
		moveBehindLink(t, filepath.Join(f.home, "a.conf"), filepath.Join(f.home, "own.conf"))
		want := f.tree()
		want["z.txt"] = "z before"
		f.keepsOneTarget("a.conf", "is now a link", "", want)
	})
}

// TestAStoppedRevertKeepsATargetThatBecameALink stops a revert after each of its steps, and puts
// a link where the target was. The revert can have moved the target aside by then.
func TestAStoppedRevertKeepsATargetThatBecameALink(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	tested := 0
	for _, s := range f.observe(func() { f.revert() }) {
		t.Run(s.name, func(t *testing.T) {
			f := *f
			f.t = t
			f.at(s)
			if finished, _ := filepath.Glob(filepath.Join(f.root, "state", "config-restore", "v1", "legacy-reverts", "*")); len(finished) > 0 {
				return
			}
			app := filepath.Join(f.home, "app")
			if err := os.RemoveAll(app); err != nil {
				t.Fatal(err)
			}
			writeStopFiles(t, f.home, map[string]string{"own/one": "own"})
			link(t, filepath.Join(f.home, "own"), app)
			_, err := RunRevert(RevertFlags{DryRun: true})
			if err != nil {
				t.Fatalf("revert --dry-run: %+v", err)
			}
			data := f.revert()
			f.homeIs("after the next revert", map[string]string{
				"app": "link to " + filepath.Join(f.home, "own"), "own/one": "own", "z.txt": "z before", "earlier.txt": "earlier after",
			})
			// The stopped revert can have finished this folder before it became a link.
			if data.KeptCount == 0 && !slices.Contains(revertedTargets(data), app+" reverted") {
				t.Errorf("revert = %+v", data)
			}
			f.revertAgrees()
			if got := f.tree()["earlier.txt"]; got != "earlier before" {
				t.Errorf("the earlier restore is not undone: %q", got)
			}
			tested++
		})
	}
	if tested < 4 {
		t.Errorf("only %d stops tested", tested)
	}
}

// TestALinkInAFolder has a link that the person made in a target folder. Endstate copies it as a
// link. Where it cannot make one, it must say so before it writes.
func TestALinkInAFolder(t *testing.T) {
	for name, text := range map[string]string{"to a file": "one", "to a folder": "sub", "to nothing": "gone", "out of the folder": "../z.txt"} {
		t.Run(name, func(t *testing.T) {
			f := newTwoTargetFixture(t)
			link(t, filepath.FromSlash(text), filepath.Join(f.home, "app", "mine"))
			before := f.tree()
			raw, err := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true})
			if err != nil {
				t.Fatalf("restore: %+v", err)
			}
			after := f.tree()
			if runtime.GOOS == "windows" {
				item := raw.(*RestoreData).Results[0]
				if item.Status != "failed" || !strings.Contains(item.Error, filepath.Join(f.home, "app", "mine")) {
					t.Errorf("item = %+v, want a failure that names the link", item)
				}
				want := before
				want["z.txt"] = "z after"
				f.homeIs("after the restore", want)
				return
			}
			if after["app/one"] != "one after" || after["app/mine"] != before["app/mine"] {
				t.Errorf("home after the restore = %q", after)
			}
			f.revertAgrees()
			f.homeIs("after the revert", before)
		})
	}
	t.Run("made after the restore", func(t *testing.T) {
		f := newTwoTargetFixture(t)
		f.restore(f.manifest)
		mine := filepath.Join(f.home, "app", "mine")
		link(t, filepath.Join(f.home, "z.txt"), mine)
		if runtime.GOOS == "windows" {
			want := f.tree()
			want["z.txt"] = "z before"
			f.keepsOneTarget("app", mine+", which is a link", "one before", want)
			return
		}
		data := f.revertAgrees()
		f.homeIs("after the revert", f.before)
		if copies := readStopTree(t, *data.BackupLocation); !slices.ContainsFunc(slices.Collect(maps.Keys(copies)), func(name string) bool {
			return strings.HasSuffix(name, "app/mine") && copies[name] == "link to "+filepath.Join(f.home, "z.txt")
		}) {
			t.Errorf("the link is not in the copy: %q", copies)
		}
	})
}
