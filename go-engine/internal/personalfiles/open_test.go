// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

func openOf(list []StillOpen) []string {
	all := []string{}
	for _, one := range list {
		all = append(all, one.Folder+" "+one.Reason)
	}
	return all
}

// stoppedCopy starts a copy and kills it at the nth step with this name.
func (w *world) stoppedCopy(at string, n int, options ...func(*CopyOptions)) {
	w.t.Helper()
	count := 0
	defer checkpoint.Observe(func(step, _ string) {
		if step == at {
			if count++; count == n {
				panic(killed{step})
			}
		}
	})()
	defer func() {
		if r := recover(); r == nil {
			w.t.Fatalf("no step %s with number %d", at, n)
		}
	}()
	_, _ = w.tryCopy(w.old, options...)
}

func (w *world) list(number int) string { return filepath.Join(w.folder(), listName(number)) }

// damageLine changes one byte in a line of a list.
func damageLine(t *testing.T, path string, line int) {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	lines := bytes.SplitAfter(data, []byte("\n"))
	lines[line][len(lines[line])/2] ^= 0x15
	must(t, os.WriteFile(path, bytes.Join(lines, nil), 0o644))
}

// "Complete" speaks for everything that was ever chosen for a copy. Whatever an earlier run
// left open keeps both computers from the word, and is named, until a later run covers it.
func TestCompleteSpeaksForEveryRun(t *testing.T) {
	const documents = "Documents"
	for _, test := range []struct {
		name   string
		before func(w *world)
		copy   []func(*CopyOptions) // the newest run, on another place than the trouble
		open   []string             // on the old computer
		covers func(*CopyOptions)   // the run that clears it; nil when the default does
	}{
		{"the first line of an earlier list is damaged", func(w *world) {
			w.copy()
			w.copy(only("pictures"))
			damageLine(w.t, w.list(1), 0)
		}, []func(*CopyOptions){only("pictures")}, []string{documents + " " + openDamaged}, nil},
		{"an entry of an earlier list is damaged", func(w *world) {
			w.copy(only("documents"))
			damageLine(w.t, w.list(1), 1)
		}, []func(*CopyOptions){only("pictures")}, []string{documents + " " + openDamaged}, nil},
		{"an earlier list is gone", func(w *world) {
			w.copy(only("documents"))
			w.copy(only("documents"))
			must(w.t, os.Remove(w.list(1)))
		}, []func(*CopyOptions){only("pictures")}, []string{" " + openMissing}, nil}, // it can have had the music
		{"the list between two others is gone", func(w *world) {
			w.copy(only("documents"))
			w.write(w.old, "Documents/later.txt", "later")
			w.copy(only("documents"))
			w.copy(only("pictures"))
			must(w.t, os.Remove(w.list(2)))
		}, []func(*CopyOptions){only("pictures")}, []string{documents + " " + openMissing}, nil},
		{"an earlier run stopped", func(w *world) {
			w.stoppedCopy("named", 1, only("documents"))
		}, []func(*CopyOptions){only("pictures")}, []string{documents + " " + openStopped}, nil},
		{"an earlier run stopped before its first file", func(w *world) {
			w.stoppedCopy("list-named", 1, only("documents"))
		}, []func(*CopyOptions){only("pictures")}, []string{documents + " " + openStopped}, nil},
		{"an earlier run could not take a file", func(w *world) {
			w.old.readBack = func(path string) (io.ReadCloser, bool, error) {
				if strings.HasSuffix(path, "a.txt") {
					return io.NopCloser(strings.NewReader("A")), true, nil
				}
				file, err := os.Open(path)
				return file, true, err
			}
			w.copy(only("documents"))
		}, []func(*CopyOptions){only("pictures")}, []string{}, nil}, // this run read it again
		{"an earlier run did not check", func(w *world) {
			w.old.canCheck = func(string) bool { return false }
			w.old.readBack = fromMemory
			w.copy(only("documents"))
		}, []func(*CopyOptions){only("pictures")}, []string{}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			w.write(w.old, "Documents/a.txt", "a")
			w.write(w.old, "Documents/b.txt", "b")
			w.write(w.old, "Pictures/c.jpg", "c")
			must(t, os.MkdirAll(filepath.Join(w.old.Home, "Videos"), 0o755))
			readBack := w.old.readBack
			test.before(w)
			w.old.readBack = readBack
			result := w.copy(test.copy...)
			if got := openOf(result.StillOpen); !slices.Equal(got, test.open) {
				t.Errorf("open = %v, want %v", got, test.open)
			}
			if complete := result.State == StateComplete; complete != (len(test.open) == 0) {
				t.Errorf("state = %s with %v", result.State, test.open)
			}
			if result.Check != checkPassed || len(result.NotCopied) != 0 {
				t.Errorf("the run itself = %+v", result)
			}
			want := test.open
			for range 2 {
				brought := w.restore()
				if got := openOf(brought.StillOpen); !slices.Equal(got, want) {
					t.Errorf("open on the new computer = %v, want %v", got, want)
				}
				if complete := brought.State == StateComplete; complete != (len(want) == 0) {
					t.Errorf("state on the new computer = %s with %v", brought.State, want)
				}
			}
			// Somebody who wants the pictures only hears nothing about the documents.
			if brought := w.restore(func(o *RestoreOptions) { o.Places = []string{"pictures"} }); brought.State != StateComplete {
				t.Errorf("only the pictures = %+v", brought)
			}

			if result := w.copy(); result.State != StateComplete || len(result.StillOpen) != 0 {
				t.Errorf("a run over all places: %s, %v", result.State, openOf(result.StillOpen))
			}
			if brought := w.restore(); brought.State != StateComplete || len(brought.StillOpen) != 0 {
				t.Errorf("the new computer after it: %s, %v, %+v", brought.State, openOf(brought.StillOpen), brought)
			}
		})
	}
}

// The list of the newest run can be the damaged one. Its numbers and the setup file beside it
// show that it was there.
func TestNoReadableListIsLeft(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.copy()
	damageLine(t, w.list(1), 0)
	result := w.copy()
	if result.Folder != "Old laptop (2)" || result.State != StateComplete || !slices.Equal(result.Warnings, []string{"earlier_copy_not_readable"}) {
		t.Errorf("result = %+v", result)
	}
}

func TestTheNewestListIsGone(t *testing.T) {
	setup := func(w *world) {
		w.write(w.old, "Documents/a.txt", "a")
		w.copy(only("documents"))
		w.write(w.old, "Documents/b.txt", "b")
		must(w.t, os.MkdirAll(filepath.Join(w.old.Home, "Pictures"), 0o755))
	}
	t.Run("with its setup file", func(t *testing.T) {
		w := newWorld(t)
		setup(w)
		path := filepath.Join(w.root, "setup.zip")
		writeSetup(t, path)
		if result := w.copy(only("documents"), func(o *CopyOptions) { o.Setup = path }); result.Setup == nil || result.Setup.State != "saved" {
			t.Fatalf("setup = %+v", result.Setup)
		}
		must(t, os.Remove(w.list(2)))
		if brought := w.restore(); brought.State != StateIncomplete || !slices.Equal(openOf(brought.StillOpen), []string{"Documents " + openMissing}) {
			t.Errorf("%s, %v", brought.State, openOf(brought.StillOpen))
		}
		if result := w.copy(only("documents")); result.Number != 3 || !slices.Equal(openOf(result.StillOpen), []string{" " + openMissing}) {
			t.Errorf("the next run = %+v", result)
		}
		if result := w.copy(); result.State != StateComplete {
			t.Errorf("a run over all usual places = %+v", result)
		}
	})
	t.Run("damaged", func(t *testing.T) {
		w := newWorld(t)
		setup(w)
		w.copy(only("documents"))
		damageLine(t, w.list(2), 0)
		if result := w.copy(only("pictures"), dry); result.Folder != "Old laptop" || !slices.Equal(openOf(result.StillOpen), []string{"Documents " + openDamaged}) {
			t.Errorf("the old computer = %+v", result)
		}
		if brought := w.restore(); brought.State != StateIncomplete || !slices.Contains(openOf(brought.StillOpen), "Documents "+openDamaged) {
			t.Errorf("%s, %v", brought.State, openOf(brought.StillOpen))
		}
	})
	t.Run("cut before its last line", func(t *testing.T) {
		w := newWorld(t)
		setup(w)
		w.stoppedCopy("listed", 1, only("documents"))
		if brought := w.restore(); brought.State != StateIncomplete {
			t.Errorf("%+v", brought)
		}
	})
}

// --add of a folder that is a usual place chooses that place, and a usual place inside an
// added folder that nobody chose is named.
func TestAddedFoldersAndUsualPlaces(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Downloads/d.txt", "d")
	w.write(w.old, "Documents/a.txt", "a")
	result := w.copy(only("documents"), add(filepath.Join(w.old.Home, "Downloads")))
	if result.State != StateComplete || result.Copied.Files != 2 {
		t.Errorf("result = %+v", result)
	}
	if _, there := tree(t, w.folder())[filesFolder+"/Downloads/d.txt"]; !there {
		t.Errorf("downloads = %v", tree(t, w.folder()))
	}

	w = newWorld(t)
	must(t, os.MkdirAll(filepath.Join(w.old.Home, "Documents"), 0o755))
	outer := filepath.Join(w.old.Home, "Work")
	for i := range w.old.Places {
		if w.old.Places[i].ID == "downloads" {
			w.old.Places[i].Path = filepath.Join(outer, "Downloads")
		}
	}
	w.write(w.old, "Work/Downloads/d.txt", "d")
	w.write(w.old, "Work/a.txt", "a")
	result = w.copy(only("documents"), add(outer))
	wantReasons(t, "left out", result.LeftOut, map[string]int64{ReasonPlaceNotAsked: 1})
	if result.Copied.Files != 1 {
		t.Errorf("result = %+v", result)
	}
	// Chosen as well, it comes once.
	result = w.copy(only("documents", "downloads"), add(outer))
	wantReasons(t, "left out with the place chosen", result.LeftOut, map[string]int64{})
	if result.Copied.Files != 1 || result.Kept.Files != 1 || result.State != StateComplete {
		t.Errorf("both = %+v", result)
	}
}

// Folders that lie in each other bring each file once.
func TestAddedFoldersInsideEachOther(t *testing.T) {
	for _, inside := range []bool{true, false} {
		w := newWorld(t)
		must(t, os.MkdirAll(filepath.Join(w.old.Home, "Documents"), 0o755))
		w.write(w.old, "Work/a.txt", "a")
		w.write(w.old, "Work/deep/b.txt", "b")
		w.write(w.old, "Work/deep/sub/c.txt", "c")
		outer, inner := filepath.Join(w.old.Home, "Work"), filepath.Join(w.old.Home, "Work", "deep")
		folders := []string{outer, inner}
		if inside {
			folders = []string{inner, outer}
		}
		for _, first := range []bool{true, false} {
			result := w.copy(only("documents"), add(folders...))
			if result.State != StateComplete || result.Chosen.Files != 3 || first && result.Copied.Files != 3 || !first && result.Kept.Files != 3 {
				t.Errorf("%v: %+v", folders, result)
			}
		}
		if files := keysWith(tree(t, filepath.Join(w.folder(), filesFolder)), ".txt"); len(files) != 3 {
			t.Errorf("%v: %v", folders, files)
		}
		scan, err := w.old.Scan(context.Background(), ScanOptions{Added: folders})
		must(t, err)
		if scan.Selected.Files != 3 {
			t.Errorf("scan of %v: %+v", folders, scan.Selected)
		}
	}
}

// A place that an earlier run took and the newest one did not ask for is no fault: its own
// run ended well.
func TestAPlaceOfAnEarlierWholeRunIsNotOpen(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Work/w.txt", "w")
	w.write(w.old, "Pictures/c.jpg", "c")
	work := add(filepath.Join(w.old.Home, "Work"))
	w.copy(only("documents"), work)
	if result := w.copy(only("pictures")); result.State != StateComplete {
		t.Errorf("result = %+v", result)
	}
	if brought := w.restore(); brought.State != StateComplete || brought.Brought.Files != 3 {
		t.Errorf("brought = %+v", brought)
	}
}

// A restore that stops counts the files that it did not reach.
func TestAStoppedRestoreCountsTheRest(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/1.txt": "1", "Documents/2.txt": "2", "Documents/3.txt": "3"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer checkpoint.Observe(func(step, _ string) {
		if step == "placed" {
			cancel()
		}
	})()
	result, err := w.new.Restore(ctx, RestoreOptions{From: w.folder()})
	if err == nil || result.State != StateStopped || result.Brought.Files != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonNotReached: 2})
}
