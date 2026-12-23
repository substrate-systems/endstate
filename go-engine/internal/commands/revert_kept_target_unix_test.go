// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package commands

import (
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// listen makes the socket of a running app in folder. The short name fits in the limit of the
// system for the path of a socket.
func listen(t *testing.T, folder string) {
	t.Helper()
	t.Chdir(folder)
	socket, err := net.Listen("unix", "app.sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.Close() })
}

// TestRevertKeepsAFolderWithASocket has the object that a running app makes in its folder.
func TestRevertKeepsAFolderWithASocket(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	listen(t, filepath.Join(f.home, "app"))
	want := f.tree()
	want["z.txt"] = "z before"
	f.keepsOneTarget("app", filepath.Join(f.home, "app", "app.sock")+", which is a socket", "one before", want)
}

// TestAStoppedRevertEndsWithASocketInTheFolderThatItMovedAside has an app that still works in the
// folder that it opened. Endstate cannot copy that folder, so it stays, and the revert names it. A
// refusal would come again on every later revert.
func TestAStoppedRevertEndsWithASocketInTheFolderThatItMovedAside(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	stops := f.observe(func() { f.revert() })
	for name, made := range map[string]map[string]string{
		"nothing in its place":         nil,
		"the app made its folder anew": {"app/new": "mine"},
		"the app made a file there":    {"app": "mine"},
	} {
		tested := 0
		for _, s := range stops {
			t.Run(name+"/"+s.name, func(t *testing.T) {
				f := *f
				f.t = t
				f.at(s)
				app := filepath.Join(f.home, "app")
				held, _ := filepath.Glob(filepath.Join(f.home, ".app.endstate-revert-*-held"))
				if len(held) == 0 {
					return
				}
				tested++
				listen(t, held[0])
				if made != nil {
					if err := os.RemoveAll(app); err != nil {
						t.Fatal(err)
					}
					writeStopFiles(t, f.home, made)
				}
				data := f.revert()
				got := f.tree()
				if got["app/one"] != "one before" || got["app/sub/two"] != "two before" || got["app/new"] != "" || got["z.txt"] != "z before" {
					t.Errorf("home = %q", got)
				}
				if left, _ := filepath.Glob(filepath.Join(f.home, ".*.endstate-revert-*")); !slices.Equal(left, held) {
					t.Errorf("the revert left %q, want %q", left, held)
				}
				if data.Outcome != "complete" || !slices.ContainsFunc(data.Results, func(item RevertItem) bool {
					return item.TargetPath == app && item.Status == "reverted" && strings.Contains(item.Reason, held[0])
				}) {
					t.Errorf("revert = %+v, want app reverted and %s named", data, held[0])
				}
				if made != nil && (data.BackupLocation == nil || !slices.Contains(readCopy(t, *data.BackupLocation), "mine")) {
					t.Errorf("no copy of what the app made: %+v", data)
				}
				f.revertAgrees()
				if earlier := f.tree()["earlier.txt"]; earlier != "earlier before" {
					t.Errorf("earlier.txt = %q", earlier)
				}
			})
		}
		if tested == 0 {
			t.Errorf("%s: no stop with a folder that was moved aside", name)
		}
	}
}

// TestARevertThatStopsAfterItNamedAFolderGoesOn stops the second revert too, at each of its steps. Its
// records name the folder that stays, and the next restore and revert must be able to read them.
func TestARevertThatStopsAfterItNamedAFolderGoesOn(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	tested := 0
	for _, s := range f.observe(func() { f.revert() }) {
		f.at(s)
		held, _ := filepath.Glob(filepath.Join(f.home, ".app.endstate-revert-*-held"))
		if len(held) == 0 {
			continue
		}
		listen(t, held[0])
		for _, again := range f.observe(func() { f.revert() }) {
			f.at(again)
			f.revert()
			if got := f.tree(); got["app/one"] != "one before" || got["z.txt"] != "z before" {
				t.Fatalf("%s, then %s: home = %q", s.name, again.name, got)
			}
			tested++
		}
		break
	}
	if tested == 0 {
		t.Error("no stop with a folder that was moved aside")
	}
}

// TestARecoveryLeavesAFolderWithASocket has the same object in a folder of a stopped config set.
func TestARecoveryLeavesAFolderWithASocket(t *testing.T) {
	f := newStoppedSet(t, setCases()["folder and file"])
	listen(t, filepath.Join(f.home, "app"))
	f.leavesOneObject("app", filepath.Join(f.home, "app", "app.sock")+", which is a socket", "one before")
}

// TestARecoveryStopsAtAFileThatItCannotRead has a cause that a person can remove. The set stays
// interrupted, so the same command puts the file back afterwards.
func TestARecoveryStopsAtAFileThatItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read every file")
	}
	f := newStoppedSet(t, setCases()["folder and file"])
	locked := filepath.Join(f.home, "app", "one")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	_, err := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true})
	if err == nil || err.Code != "RESTORE_FAILED" || !strings.Contains(strFromRemediation(err), filepath.Join(f.home, "app")) {
		t.Fatalf("restore: %+v", err)
	}
	if err := os.Chmod(locked, 0o600); err != nil {
		t.Fatal(err)
	}
	if warnings := f.restore(f.manifest).Warnings; stoppedEarly(warnings) != "" {
		t.Errorf("restore says %+v", warnings)
	}
	want := maps.Clone(f.before)
	want["other.txt"] = "other after"
	f.homeIs("after the second restore", want)
}

// TestARestoreThatCannotCopyAFolderDoesNotWriteIt has the objects that Endstate cannot copy.
// Without a copy the entry could not be undone. Opening a pipe would wait for ever.
func TestARestoreThatCannotCopyAFolderDoesNotWriteIt(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read every file")
	}
	for name, make := range map[string]func(t *testing.T, folder string) (path string){
		"socket": func(t *testing.T, folder string) string {
			listen(t, folder)
			return "app.sock"
		},
		"pipe": func(t *testing.T, folder string) string {
			if err := syscall.Mkfifo(filepath.Join(folder, "pipe"), 0o600); err != nil {
				t.Fatal(err)
			}
			return "pipe"
		},
		"file that cannot be read": func(t *testing.T, folder string) string {
			if err := os.WriteFile(filepath.Join(folder, "locked"), []byte("mine"), 0o000); err != nil {
				t.Fatal(err)
			}
			return "locked"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTwoTargetFixture(t)
			app := filepath.Join(f.home, "app")
			object := filepath.Join(app, make(t, app))
			raw, err := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true})
			if err != nil {
				t.Fatalf("restore: %+v", err)
			}
			if err := os.Chmod(object, 0o600); err != nil {
				t.Fatal(err)
			}
			results := raw.(*RestoreData).Results
			if results[0].Status != "failed" || !strings.Contains(results[0].Error, object) {
				t.Errorf("item = %+v, want a failure that names %s", results[0], object)
			}
			if results[1].Status != "restored" {
				t.Errorf("the entry after it = %+v", results[1])
			}
			if data, err := os.ReadFile(filepath.Join(app, "one")); err != nil || string(data) != "one before" {
				t.Errorf("app/one = %q, %v", data, err)
			}
			f.revertAgrees()
			f.revertAgrees()
			if got, err := os.ReadFile(filepath.Join(f.home, "earlier.txt")); err != nil || string(got) != "earlier before" {
				t.Errorf("earlier.txt = %q, %v", got, err)
			}
		})
	}
}

// TestRevertNamesACopyThatCannotBeRead has a copy that the person can make readable again. Until
// then nothing changes, and the message has the way out for a copy that nothing can read any more.
func TestRevertNamesACopyThatCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	f := newTwoTargetFixture(t)
	target, copied := filepath.Join(f.home, "z.txt"), ""
	for _, result := range f.restore(f.manifest).Results {
		if result.Target == target {
			copied = result.BackupPath
		}
	}
	if err := os.Chmod(copied, 0); err != nil {
		t.Fatal(err)
	}
	want := f.tree()
	for _, flags := range []RevertFlags{{DryRun: true}, {}} {
		_, err := RunRevert(flags)
		if err == nil || !strings.Contains(err.Message, target) || !strings.Contains(err.Message, copied) || !strings.Contains(err.Remediation, "move the copy to another place") {
			t.Errorf("revert %+v = %+v, want %s and %s named", flags, err, target, copied)
		}
		f.homeIs("after the refusal", want)
	}
	if err := os.Rename(copied, filepath.Join(t.TempDir(), "moved")); err != nil {
		t.Fatal(err)
	}
	f.lostCopies(map[string]string{target: copied})
	want["app/one"], want["app/sub/two"] = "one before", "two before"
	f.homeIs("after the revert", want)
}
