// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// lostCopies runs revert, which must name each target whose copy is gone, with the place of that
// copy, and undo the rest.
func (f *stopFixture) lostCopies(copies map[string]string) {
	f.t.Helper()
	data := f.revertAgrees()
	for _, item := range data.Results {
		copied, lost := copies[item.TargetPath]
		if !lost {
			if item.Status != "reverted" {
				f.t.Errorf("another target = %+v", item)
			}
			continue
		}
		if item.Status != "kept" || item.Action != "skipped" || item.BackupUsed != "" ||
			!strings.Contains(item.Reason, "cannot be brought back") || !strings.Contains(item.Reason, copied) {
			f.t.Errorf("item = %+v, want kept because %s is missing", item, copied)
		}
	}
	if data.KeptCount != len(copies) || data.Outcome != "complete" {
		f.t.Errorf("revert = %+v, want %d kept", data, len(copies))
	}
}

// TestRevertNamesAMissingCopy has copies that something removed after the restore. The earlier
// content is lost then, and a revert may not say that there was nothing to undo.
func TestRevertNamesAMissingCopy(t *testing.T) {
	copiesOf := func(data *RestoreData) map[string]string {
		copies := map[string]string{}
		for _, result := range data.Results {
			copies[result.Target] = result.BackupPath
		}
		return copies
	}
	for name, lost := range map[string]string{"file": "z.txt", "folder": "app"} {
		t.Run(name, func(t *testing.T) {
			f := newTwoTargetFixture(t)
			copies, target := copiesOf(f.restore(f.manifest)), filepath.Join(f.home, lost)
			if err := os.RemoveAll(copies[target]); err != nil {
				t.Fatal(err)
			}
			want := maps.Clone(f.before)
			for name, content := range f.tree() {
				if name == lost || strings.HasPrefix(name, lost+"/") {
					want[name] = content
				}
			}
			f.lostCopies(map[string]string{target: copies[target]})
			f.homeIs("after the revert", want)
			f.lostCopies(nil)
			f.homeIs("after the second revert", f.earlierUndone(want))
		})
	}
	t.Run("every copy", func(t *testing.T) {
		f := newTwoTargetFixture(t)
		copies := copiesOf(f.restore(f.manifest))
		if len(copies) != 2 || slices.Contains(slices.Collect(maps.Values(copies)), "") {
			t.Fatalf("copies = %q", copies)
		}
		if err := os.RemoveAll(filepath.Join(f.stateDir(), "backups")); err != nil {
			t.Fatal(err)
		}
		want := f.tree()
		f.lostCopies(copies)
		f.homeIs("after the revert", want)
	})
}

// TestAFinishedSetWithoutACopyNamesItsRecord has a config set, which changes back as a whole or not
// at all. It refuses before it changes a target, and says what the person gives up to go on.
func TestAFinishedSetWithoutACopyNamesItsRecord(t *testing.T) {
	for name, damage := range map[string]func(path string) error{
		"missing": os.RemoveAll,
		"cut off": func(path string) error { return os.Truncate(path, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			c := setCases()["folder and file"]
			f := newStopFixture(t, c.before, c.payload)
			f.restoreSet("apply-set", f.setAction("app"), f.setAction("z.txt"))
			copies, _ := filepath.Glob(filepath.Join(f.stateDir(), "config-restore", "v1", "transactions", "*", "snapshots", "*", "prior"))
			if len(copies) != 2 {
				t.Fatalf("copies = %q", copies)
			}
			file := copies[0]
			if info, err := os.Stat(file); err != nil || info.IsDir() {
				file = copies[1]
			}
			if err := damage(file); err != nil {
				t.Fatal(err)
			}
			record, home := filepath.Dir(filepath.Dir(filepath.Dir(file))), f.tree()
			for _, flags := range []RevertFlags{{DryRun: true}, {}} {
				_, err := RunRevert(flags)
				if err == nil || !strings.Contains(err.Message, filepath.Base(record)) || !strings.Contains(err.Remediation, "can no longer undo the changes that this folder records") {
					t.Errorf("revert %+v = %+v, want a refusal that names %s", flags, err, record)
				}
				f.homeIs("after the refusal", home)
			}
			if err := os.Rename(record, filepath.Join(t.TempDir(), "moved")); err != nil {
				t.Fatal(err)
			}
			f.revertAgrees()
			f.homeIs("after the revert of the restore before it", f.earlierUndone(home))
		})
	}
}
