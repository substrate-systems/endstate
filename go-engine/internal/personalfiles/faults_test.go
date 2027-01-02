// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

// A flush that fails means that nobody knows what the disk has. No run may call itself
// complete after it, nothing of the person changes, and the next run ends the work.
func TestAFlushThatFails(t *testing.T) {
	broken := errors.New("broken")
	type answer struct {
		state, stopped string
		warnings       []string
		hint           string
		err            error
	}
	copies := func(w *world) answer {
		result, err := w.tryCopy(w.old)
		if result == nil {
			return answer{err: err}
		}
		return answer{result.State, result.Stopped, result.Warnings, result.TerminalHint, err}
	}
	restores := func(w *world) answer {
		result, err := w.tryRestore()
		if result == nil {
			return answer{err: err}
		}
		return answer{result.State, result.Stopped, result.Warnings, result.TerminalHint, err}
	}
	runs := []struct {
		name    string
		prepare func(w *world)
		act     func(w *world) answer
	}{
		{"copy", func(*world) {}, copies},
		{"restore", func(w *world) { w.copy() }, restores},
		// These start with something that is there, or is there no more. An error can hide behind a
		// second flush of the same thing.
		{"copy after a stopped one", func(w *world) { w.stoppedCopy("named", 2) }, copies},
		{"copy that replaces", func(w *world) {
			w.copy()
			w.write(w.old, "Documents/a.txt", "a, and more")
		}, copies},
		{"copy after a folder of the disk is gone", func(w *world) {
			w.copy()
			must(w.t, os.RemoveAll(filepath.Join(w.folder(), filesFolder, "Documents")))
		}, copies},
		{"restore after a stopped one", func(w *world) {
			w.copy()
			count := 0
			stop := checkpoint.Observe(func(step, _ string) {
				if step == "placed" {
					if count++; count == 2 {
						panic(killed{step})
					}
				}
			})
			defer letGo()
			defer func() { _ = recover() }()
			defer stop()
			_, _ = w.tryRestore()
		}, restores},
	}
	for i, run := range runs {
		name := run.name
		for _, cause := range []error{errDiskFull, broken} {
			if i > 1 && cause == errDiskFull && runtime.GOOS == "windows" {
				continue // files are slow there
			}
			t.Run(name+" "+cause.Error(), func(t *testing.T) {
				for n := 1; ; n++ {
					w := newWorld(t)
					w.someFiles()
					w.write(w.new, "Documents/a.txt", "of the new computer")
					run.prepare(w)
					before := tree(t, w.old.Home)
					count, failed := 0, ""
					stop := checkpoint.FlushInstead(func(path string, _ bool) error {
						if count++; count == n {
							failed = path
							return &os.PathError{Op: "sync", Path: path, Err: cause}
						}
						return nil // as a system that tells of an error only once
					})
					got := run.act(w)
					state, stopped, err := got.state, got.stopped, got.err
					stop()
					if failed == "" {
						if state != StateComplete || n < 10 {
							t.Fatalf("without a fault: %s, %v, %d flushes", state, err, n)
						}
						return
					}
					where, _ := filepath.Rel(w.root, failed)
					if state == StateComplete {
						t.Errorf("flush %d of %s failed, and the run is complete", n, where)
					}
					if state == StateIncomplete && !slices.Contains(got.warnings, "disk_not_flushed") {
						t.Errorf("flush %d of %s failed, and the run does not say so: %v", n, where, got.warnings)
					}
					// The next run would believe the memory of the system. So this one says what clears it.
					way := map[bool]string{true: "Safely remove", false: "restart this computer"}[strings.HasPrefix(name, "copy")]
					if warned := slices.Contains(got.warnings, "disk_not_flushed"); warned != (got.hint != "") || warned && (!strings.Contains(got.hint, way) || !strings.Contains(got.hint, "Do not erase")) {
						t.Errorf("flush %d of %s failed, and the hint is %q for %v", n, where, got.hint, got.warnings)
					}
					if state == StateIncomplete && slices.ContainsFunc(w.journals(), func(j *journal) bool { return j.finished }) {
						t.Errorf("flush %d of %s failed, and the journal says that the restore finished", n, where)
					}
					if cause == errDiskFull && stopped != StopDiskFull && !errors.Is(err, ErrHomeFull) {
						t.Errorf("flush %d of %s found no room: %s, %v", n, where, stopped, err)
					}
					if atHome := strings.HasPrefix(name, "restore") || where == "old" || strings.HasPrefix(filepath.ToSlash(where), "old/"); cause == errDiskFull && atHome != errors.Is(err, ErrHomeFull) {
						t.Errorf("flush %d of %s blames the wrong disk: %v", n, where, err)
					}
					sameTree(t, "the old computer", tree(t, w.old.Home), before)
					if got := w.contents(w.new)["Documents/a.txt"]; got != "of the new computer" {
						t.Errorf("flush %d of %s: a.txt of the new computer is %q", n, where, got)
					}
					if strings.HasPrefix(name, "copy") {
						if result := w.copy(); result.State != StateComplete {
							t.Errorf("the run after flush %d of %s: %+v", n, where, result)
						}
					}
					if result := w.restore(); result.State != StateComplete {
						t.Errorf("the restore after flush %d of %s: %+v", n, where, result)
					}
				}
			})
		}
	}
}

// The setup never stops the files, but it is a flush too, and it can be the only one that tells
// of the error of another file.
func TestAFlushOfTheSetupThatFails(t *testing.T) {
	for n := 1; ; n++ {
		w := newWorld(t)
		w.write(w.old, "Documents/a.txt", "a")
		setup := filepath.Join(w.root, "Setup.endstate")
		writeSetup(t, setup)
		count, on := 0, false
		observed := checkpoint.Observe(func(step, _ string) {
			switch step {
			case "list-named":
				on = true
			case "copy-started":
				on = false
			}
		})
		stop := checkpoint.FlushInstead(func(path string, _ bool) error {
			if on && within(w.disk, path) { // the given setup lies on the computer, and says nothing about the disk
				if count++; count == n {
					return &os.PathError{Op: "sync", Path: path, Err: errors.New("broken")}
				}
			}
			return nil
		})
		result, err := w.tryCopy(w.old, func(o *CopyOptions) { o.Setup = setup })
		stop()
		observed()
		if count < n {
			if err != nil || result.State != StateComplete || n < 4 {
				t.Fatalf("without a fault: %+v, %v, %d flushes", result, err, n)
			}
			return
		}
		if result == nil || result.State == StateComplete || err == nil && !slices.Contains(result.Warnings, "disk_not_flushed") {
			t.Errorf("flush %d failed: %+v, %v", n, result, err)
		}
	}
}

// Undo says so, or stops, and never writes that all is done. What it could not take, the next one
// takes.
func TestAFlushThatFailsInAnUndo(t *testing.T) {
	cancelled := errors.New("broken, and the person stops the run")
	for _, cause := range []error{errDiskFull, errors.New("broken"), cancelled} {
		for n := 1; ; n++ {
			w := newWorld(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w.copied(map[string]string{"Documents/a.txt": "a", "Documents/sub/b.txt": "b"})
			w.restore()
			count := 0
			stop := checkpoint.FlushInstead(func(path string, _ bool) error {
				if count++; count == n {
					if cause == cancelled {
						cancel()
					}
					return &os.PathError{Op: "sync", Path: path, Err: cause}
				}
				return nil
			})
			result, err := w.new.Undo(ctx, UndoOptions{})
			stop()
			if count < n {
				if err != nil || result.State != StateComplete || n < 10 {
					t.Fatalf("without a fault: %+v, %v, %d flushes", result, err, n)
				}
				break
			}
			if want := map[bool]string{true: StateIncomplete, false: StateStopped}[err == nil]; result.State != want || !slices.Contains(result.Warnings, "disk_not_flushed") {
				t.Errorf("flush %d failed: %+v, %v", n, result, err)
			}
			if result.RunID == "" || !strings.HasSuffix(result.TerminalHint, "restart this computer, then run: endstate files undo --run-id "+result.RunID) {
				t.Errorf("flush %d failed, and the answer does not say how to go on: %+v", n, result)
			}
			if err == nil && w.journals()[0].undone {
				t.Errorf("flush %d failed, and the journal says that all is taken back", n)
			}
			for _, content := range []string{"a", "b"} {
				if !slices.Contains(slices.Collect(valuesOf(w.contents(w.new))), content) {
					t.Fatalf("flush %d: %q is lost", n, content)
				}
			}
			// The last flush is the one of the line that ends the journal: that all is done, was true.
			if result, err := w.new.Undo(context.Background(), UndoOptions{}); !errors.Is(err, ErrNoRestore) && (err != nil || result.State != StateComplete || result.Taken.Files != 2) {
				t.Errorf("the undo after flush %d: %+v, %v", n, result, err)
			}
			if left := w.withoutTaken(); len(left) != 0 {
				t.Errorf("after flush %d these are left: %v", n, left)
			}
		}
	}
}

// journals reads what the new computer wrote down about its restores, the oldest first.
func (w *world) journals() []*journal {
	w.t.Helper()
	heads, err := w.new.journals()
	must(w.t, err)
	var all []*journal
	for _, head := range heads {
		j, err := readJournal(context.Background(), w.new.journalFile(head.Run))
		must(w.t, err)
		all = append(all, j)
	}
	return all
}

// After an error, the undo of the same run goes on with the ID in the answer. It never takes what
// an older restore brought.
func TestAnUndoWithAnIDLeavesOlderRestoresAlone(t *testing.T) {
	for n := 1; ; n++ {
		w := newWorld(t)
		w.copied(map[string]string{"Documents/older.txt": "older"})
		w.restore()
		w.copied(map[string]string{"Documents/newer.txt": "newer"})
		newer := w.restore().RunID
		count := 0
		stop := checkpoint.FlushInstead(func(path string, _ bool) error {
			if count++; count == n {
				return &os.PathError{Op: "sync", Path: path, Err: errors.New("broken")}
			}
			return nil
		})
		first, err := w.new.Undo(context.Background(), UndoOptions{})
		stop()
		if count < n {
			if err != nil || first.State != StateComplete || n < 8 {
				t.Fatalf("without a fault: %+v, %v, %d flushes", first, err, n)
			}
			return
		}
		if first == nil || first.RunID != newer {
			t.Fatalf("flush %d: %+v, %v, want the run %s", n, first, err, newer)
		}
		// The last flush is the one of the line that ends the journal.
		again, err := w.new.Undo(context.Background(), UndoOptions{RunID: first.RunID})
		if !errors.Is(err, ErrWasUndone) && (err != nil || again.State != StateComplete || again.Taken.Files != 1 || again.TerminalHint != "") {
			t.Errorf("the undo after flush %d: %+v, %v", n, again, err)
		}
		sameTree(t, "what is left", w.withoutTaken(), map[string]string{"Documents/older.txt": "older"})
		if j := w.journals(); len(j) != 2 || j[0].undone || !j[1].undone {
			t.Errorf("flush %d: the journals are wrong", n)
		}
	}
}

// stoppedAfter is a context that somebody stops after it was asked some times.
type stoppedAfter struct {
	context.Context
	left int
}

func (s *stoppedAfter) Err() error {
	if s.left--; s.left < 0 {
		return context.Canceled
	}
	return nil
}

// A plan that the person stopped does not name the command that moves files.
func TestAStoppedPlanOfAnUndoStaysAPlan(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a"})
	w.restore()
	named := 0
	for n := 0; ; n++ {
		result, err := w.new.Undo(&stoppedAfter{context.Background(), n}, UndoOptions{DryRun: true})
		if err == nil {
			break
		}
		if result == nil {
			continue // no restore was chosen yet
		}
		if named++; result.State != StateStopped || !strings.HasSuffix(result.TerminalHint, "--run-id "+result.RunID+" --dry-run") {
			t.Errorf("stopped after %d: %+v", n, result)
		}
	}
	if named == 0 {
		t.Error("no plan stopped after its restore was chosen")
	}
}

// A file that the person saved in the last moment moves back, and the flush of that move fails.
func TestAFlushThatFailsWhenAFileMovesBack(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a"})
	w.restore()
	defer checkpoint.Observe(func(step, path string) {
		if step == "undo-compared" {
			writeFile(t, path, "saved now")
		}
	})()
	moves := 0
	w.new.rename = func(from, to string) error {
		err := durable.RenameNoReplace(from, to)
		if moves++; moves == 2 && err == nil {
			err = &durable.FlushError{Err: errors.New("broken")}
		}
		return err
	}
	result := w.undo()
	if moves != 2 || result.State != StateIncomplete || result.Kept != 1 || !slices.Contains(result.Warnings, "disk_not_flushed") {
		t.Errorf("%d moves, %+v", moves, result)
	}
	if w.journals()[0].undone {
		t.Error("the journal says that all is taken back")
	}
	if got := w.contents(w.new)["Documents/a.txt"]; got != "saved now" {
		t.Errorf("a.txt = %q", got)
	}
}

// Under Windows nothing is above a drive, and the drive can be gone too.
func TestAWholeDriveIsGone(t *testing.T) {
	count := 0
	err := nearestAbove(filepath.Join(t.TempDir(), "Documents", "a.txt"), func(path string) error {
		if count++; count > 1000 {
			t.Fatal("the search for a folder that is there has no end")
		}
		return &os.PathError{Op: "open", Path: path, Err: os.ErrNotExist}
	})
	if !gone(err) {
		t.Errorf("no folder is there, and the error is %v", err)
	}
}

func valuesOf(files map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for _, content := range files {
			if !yield(content) {
				return
			}
		}
	}
}

// One subfolder can lie on another volume, where no name can be given. The rest arrives.
func TestAFolderOnAnotherVolume(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Documents/mounted/b.txt": "b", "Documents/mounted/sub/c.txt": "c", "Documents/z.txt": "z"})
	w.new.publish = func(temporary, target string) (durable.State, error) {
		if strings.Contains(target, "mounted") {
			return durable.NotDurable, &os.LinkError{Op: "link", Old: temporary, New: target, Err: errOtherVolume}
		}
		return durable.PublishNoReplace(temporary, target)
	}
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonNoSafeName: 2})
	if result.Brought.Files != 2 || result.State != StateIncomplete {
		t.Errorf("result = %+v", result)
	}
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "a", "Documents/z.txt": "z"})
}

// A system can say that a move failed, and nobody knows what it did. The disk shows it.
func TestAMoveWithoutAnAnswer(t *testing.T) {
	unknown := errors.New("no answer")
	files := map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b", "Documents/c.txt": "c"}
	isB := func(path string) bool { return filepath.Base(path) == "b.txt" }

	t.Run("a restore, and the file has its name", func(t *testing.T) {
		w := newWorld(t)
		w.copied(files)
		w.new.publish = func(temporary, target string) (durable.State, error) {
			state, err := durable.PublishNoReplace(temporary, target)
			if isB(target) {
				return durable.Ambiguous, errors.Join(durable.ErrAmbiguous, &durable.FlushError{Err: unknown}, err)
			}
			return state, err
		}
		// The file is there, but Windows moves and flushes in one call, and one of the two failed.
		if result := w.restore(); result.State != StateIncomplete || result.Brought.Files != 3 || !slices.Contains(result.Warnings, "disk_not_flushed") {
			t.Errorf("result = %+v", result)
		}
		w.new.publish = nil
		if result := w.restore(); result.State != StateComplete {
			t.Errorf("the next run = %+v", result)
		}
		if result := w.undo(); result.Taken.Files != 3 {
			t.Errorf("undo = %+v", result)
		}
	})
	t.Run("a restore, and nothing is there", func(t *testing.T) {
		w := newWorld(t)
		w.copied(files)
		w.new.publish = func(temporary, target string) (durable.State, error) {
			if isB(target) {
				must(t, os.Remove(temporary))
				return durable.Ambiguous, errors.Join(durable.ErrAmbiguous, unknown)
			}
			return durable.PublishNoReplace(temporary, target)
		}
		result := w.restore()
		wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonDestination: 1})
		if result.Brought.Files != 2 || result.State != StateIncomplete {
			t.Errorf("result = %+v", result)
		}
		w.new.publish = nil
		if result := w.restore(); result.State != StateComplete || result.Brought.Files != 1 {
			t.Errorf("the next run = %+v", result)
		}
	})
	t.Run("a copy, and the unfinished file is still there", func(t *testing.T) {
		for _, times := range []int{1, 100} {
			w := newWorld(t)
			for path, content := range files {
				w.write(w.old, path, content)
			}
			w.old.rename = func(from, to string) error {
				if isB(to) && times > 0 {
					times--
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: errHeld}
				}
				return durable.RenameNoReplace(from, to)
			}
			result := w.copy()
			if times == 0 {
				// The check tried it once more.
				if result.State != StateComplete || result.Copied.Files != 3 {
					t.Errorf("held for a moment = %+v", result)
				}
				continue
			}
			wantReasons(t, "not copied", result.NotCopied, map[string]int64{ReasonInUse: 1})
			if result.State != StateIncomplete || result.Checked.Files != 2 {
				t.Errorf("held for the whole run = %+v", result)
			}
			w.old.rename = nil
			if result := w.copy(); result.State != StateComplete {
				t.Errorf("the next run = %+v", result)
			}
			if brought := w.restore(); brought.State != StateComplete || brought.Brought.Files != 3 {
				t.Errorf("brought = %+v", brought)
			}
		}
	})
}

// Undo can run again until nothing is left that it could take.
func TestUndoAgain(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b", "Documents/c.txt": "c"})
	w.restore()
	unlock := lockFile(t, filepath.Join(w.new.Home, "Documents", "b.txt"))
	first := w.undo()
	if first.Taken.Files != 2 || first.Kept != 1 {
		unlock()
		t.Fatalf("the first undo = %+v", first)
	}
	// A new file under the name of one that is gone belongs to the person.
	w.write(w.new, "Documents/a.txt", "a")
	unlock()
	second := w.undo()
	if second.Taken.Files != 3 || second.Kept != 0 || second.RunID != first.RunID {
		t.Errorf("the second undo = %+v", second)
	}
	sameTree(t, "what is left", w.withoutTaken(), map[string]string{"Documents/a.txt": "a"})
	if _, err := w.new.Undo(context.Background(), UndoOptions{RunID: first.RunID}); !errors.Is(err, ErrWasUndone) {
		t.Errorf("a third undo: %v", err)
	}
}

// PowerShell starts what lies in these folders. Whatever name leads there, nothing arrives.
func TestTheProfileFolderUnderAnotherName(t *testing.T) {
	w := newWorld(t)
	documents := filepath.Join(w.new.Home, "Documents")
	must(t, os.MkdirAll(filepath.Join(documents, "WindowsPowerShell"), 0o755))
	must(t, os.MkdirAll(filepath.Join(documents, "other", "WindowsPowerShell"), 0o755))
	w.new.System = "windows"
	r := &restorer{c: w.new, places: map[string]*destination{}}
	for path, want := range map[string]bool{"WindowsPowerShell": true, "other": false, "other/WindowsPowerShell": false} {
		path = filepath.Join(documents, filepath.FromSlash(path))
		info, err := os.Lstat(path)
		must(t, err)
		if got := r.isProfileFolder(filepath.Dir(path), info); got != want {
			t.Errorf("%s: %v", path, got)
		}
		if got := r.startsItself(filepath.Dir(path), "windowspowershell"); got != (filepath.Dir(path) == documents) {
			t.Errorf("a new folder in %s: %v", filepath.Dir(path), got)
		}
	}
	// The computer keeps Documents somewhere else, and the files go to a folder of their own.
	alias := filepath.Join(w.root, "alias")
	link(t, documents, alias)
	if !r.isDocuments(alias) || r.isDocuments(w.new.Home) {
		t.Error("the folder Documents is known by its name only")
	}
}

// The bytes can change between the disk and the new computer.
func TestAFileThatArrivesWithOtherBytes(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b"})
	w.new.readBack = func(path string) (io.ReadCloser, bool, error) {
		file, err := os.Open(path)
		if strings.HasSuffix(filepath.ToSlash(path), "/1") && err == nil {
			_ = file.Close()
			return io.NopCloser(strings.NewReader("other bytes")), true, nil
		}
		return file, true, err
	}
	result, err := w.tryRestore()
	if err == nil && result.State == StateComplete {
		t.Errorf("result = %+v", result)
	}
	for path, content := range w.contents(w.new) {
		if filepath.Base(path) != content+".txt" {
			t.Errorf("%s = %q", path, content)
		}
	}
}

// Two names of the old computer can become the same name here. Also when one of the files is
// here already, its other name is told.
func TestAChangedNameOfAFileThatIsHere(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/plain.txt", "content")
	w.copy()
	folder := w.folder()
	list, err := continueLines(filepath.Join(folder, listName(1)))
	must(t, err)
	v := version{stored: "Documents/plain.txt", size: 7, modified: testTime, sha256: sumOf("content")}
	must(t, errors.Join(list.add(v.record("Documents/a?b.txt", resultCopied)), list.file.Close()))
	w.new.System = "windows"
	for range 2 {
		result := w.restore()
		if result.ChangedNames.Files != 1 {
			t.Errorf("changed names = %+v", result.ChangedNames)
		}
	}
}

// The system disk is not a disk to carry, whatever it says about its connection.
func TestTheSystemDiskCannotBeAdded(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	top := w.old.SystemFolder
	for _, path := range []string{top, filepath.Dir(top), string(filepath.Separator)} {
		if _, err := w.tryCopy(w.old, add(path)); !errors.Is(err, ErrBadFolder) {
			t.Errorf("%s: %v", path, err)
		}
	}
	// Also when the home folder lies on another disk.
	w.old.SystemFolder = filepath.Join(w.root, "system")
	must(t, os.MkdirAll(w.old.SystemFolder, 0o755))
	if _, err := w.tryCopy(w.old, add(w.old.SystemFolder)); !errors.Is(err, ErrBadFolder) {
		t.Errorf("the system disk without the home folder: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(w.disk, diskFolder)); !os.IsNotExist(err) {
		t.Errorf("the refused run wrote to the disk: %v", err)
	}
}

// Two runs brought two versions of a file to the disk, and it holds the first one again: an
// older version is no complete restore, also when every list is whole.
func TestAnOlderVersionIsNotComplete(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "first"})
	w.write(w.old, "Documents/a.txt", "second")
	w.copy()
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Documents", "a.txt"), "first")
	result := w.restore()
	if result.State != StateIncomplete || result.OlderVersions.Files != 1 || len(result.NotBrought) != 0 || len(result.StillOpen) != 0 {
		t.Errorf("result = %+v", result)
	}
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "first"})
}

// A file from the internet that cannot get its mark stays away: the system would not warn.
func TestAMarkThatFails(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Documents/program", "program")
	w.write(w.old, "Documents/a.txt", "a")
	w.old.fromWeb = func(p string) bool { return p == path }
	w.copy()
	w.new.markWeb = func(string) error { return errNoLinks }
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonDestination: 1})
	if result.State != StateIncomplete {
		t.Errorf("result = %+v", result)
	}
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "a"})
}
