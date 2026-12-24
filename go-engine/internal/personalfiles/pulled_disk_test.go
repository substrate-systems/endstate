// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build pulleddisk && (linux || windows)

package personalfiles

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

// The tests in this file use real file systems on disks that are files, and take such a disk
// away without a word to the system. They format those files and need the rights of an
// administrator, so they run only on a runner of GitHub. See docs/testing/pulled-disks.md.

func TestMain(m *testing.M) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		fmt.Fprintln(os.Stderr, "these tests format disks: they run only on a runner of GitHub")
		os.Exit(1)
	}
	fmt.Println("PROOF this system: " + systemVersion())
	os.Exit(m.Run())
}

// diskWorld is a world whose disk is a real one, with the real flushes and the real reading.
func diskWorld(t *testing.T, fileSystem string) (*world, *pulledDisk) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	disk := newPulledDisk(t, fileSystem)
	w := &world{t: t, root: root, disk: disk.path, room: 100 << 20, free: 1 << 40}
	w.old, w.new = w.computer("old", "Old laptop", "Anna"), w.computer("new", "New laptop", "Anna")
	for _, c := range []*Computer{w.old, w.new} {
		c.readBack, c.canCheck, c.connection = nil, nil, nil
	}
	return w, disk
}

func (w *world) manyFiles() {
	for i := range 40 {
		w.write(w.old, fmt.Sprintf("Documents/letters %d/letter %02d.txt", i%4, i), strings.Repeat(fmt.Sprintf("line %d\n", i), 1+i*31))
	}
	for i := range 4 {
		w.write(w.old, fmt.Sprintf("Pictures/Sömmar/a long name of a photo %d.jpg", i), strings.Repeat(fmt.Sprintf("%06d ", i), 200_000))
	}
}

// cut takes the disk away at this moment.
func (d *pulledDisk) cut() string {
	d.remember()
	return d.replace()
}

// A moment is the step with number n of its kind, or the first step after that of another kind.
type moment struct {
	step string
	n    int
	then string
}

func (m moment) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s %d %s", m.step, m.n, m.then))
}

// cutAt runs act until the moment, and cuts the disk there. seen gets each step until then.
func (d *pulledDisk) cutAt(t *testing.T, at moment, seen func(step, path string), act func()) (how string) {
	count, cut := 0, false
	stop := checkpoint.Observe(func(step, path string) {
		if cut {
			return
		}
		if at.then == "" || count < at.n {
			if step == at.step {
				count++
			}
			cut = at.then == "" && count == at.n
		} else {
			cut = step == at.then
		}
		if seen != nil {
			seen(step, path)
		}
		if cut {
			d.remember()
			panic(killed{step})
		}
	})
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(killed); !ok {
					panic(r)
				}
			}
		}()
		act()
	}()
	stop()
	// The system closes the files of a process that ended. Then nothing holds the old disk.
	runtime.GC()
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	if !cut {
		t.Fatal("the run did not come to this step")
	}
	return d.replace()
}

func eachFileSystem(t *testing.T, test func(t *testing.T, fileSystem string)) {
	for _, fileSystem := range realFileSystems {
		t.Run(fileSystem, func(t *testing.T) { test(t, fileSystem) })
	}
}

// What brings the name of a file to the disk? The way of the engine must, and so must a flush
// of the volume, which comes before the last line of a list. The others are only written down.
func TestWhatBringsANameToTheDisk(t *testing.T) {
	type way struct {
		name    string
		relied  bool // the engine takes the word of this one
		flushes func(top, folder, file string) error
		give    func(temporary, file string) error // os.Rename without it
	}
	link := func(flush func(file string) error) func(temporary, file string) error {
		return func(temporary, file string) error {
			return errors.Join(os.Link(temporary, file), flush(file), os.Remove(temporary))
		}
	}
	none := func(string, string, string) error { return nil }
	ways := []way{
		{"nothing more", false, none, nil},
		{"the file once more", false, func(_, _, file string) error { return durable.SyncFile(file) }, nil},
		{"the top folder", false, func(top, _, _ string) error { return durable.SyncDirectory(top) }, nil},
		{"its folder", false, func(top, folder, _ string) error {
			return errors.Join(durable.SyncDirectory(folder), durable.SyncDirectory(filepath.Dir(folder)))
		}, nil},
		{"the volume", true, func(top, _, _ string) error { return flushVolume(top) }, nil},
		{"the way of the engine", true, none, durable.RenameNoReplace},
	}
	// A restore gives a file its name with a link, where the system has links.
	links := []way{
		{"a link, nothing more", false, none, link(func(string) error { return nil })},
		{"a link, its folder", false, none, link(func(file string) error {
			return errors.Join(durable.SyncDirectory(filepath.Dir(file)), durable.SyncDirectory(filepath.Dir(filepath.Dir(file))))
		})},
		{"a link, the file", false, none, link(durable.SyncFile)},
		{"a link, the way of the engine", true, none, func(temporary, file string) error {
			_, err := durable.PublishNoReplace(temporary, file)
			return err
		}},
	}
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		ways := ways
		if runtime.GOOS == "linux" && slices.Contains(homeFileSystems, fileSystem) {
			ways = append(slices.Clone(ways), links...)
		}
		for _, way := range ways {
			t.Run(way.name, func(t *testing.T) {
				give := way.give
				if give == nil {
					give = os.Rename
				}
				disk := newPulledDisk(t, fileSystem)
				old := filepath.Join(disk.path, "there", "deep")
				must(t, os.MkdirAll(old, 0o755))
				disk.eject()
				disk.attach()
				fresh := filepath.Join(disk.path, "there", "new") // the disk has the other folder already
				must(t, os.Mkdir(fresh, 0o755))
				var refused error
				for _, folder := range []string{old, fresh} {
					temporary, file := filepath.Join(folder, "unfinished"), filepath.Join(folder, "photo.txt")
					must(t, os.WriteFile(temporary, []byte("content"), 0o644))
					must(t, durable.SyncFile(temporary))
					must(t, give(temporary, file))
					refused = errors.Join(refused, way.flushes(disk.path, folder, file))
				}
				how := disk.cut()
				var missing []string
				for _, folder := range []string{old, fresh} {
					if data, err := os.ReadFile(filepath.Join(folder, "photo.txt")); err != nil || string(data) != "content" {
						missing = append(missing, "the file in the folder "+filepath.Base(folder))
					}
				}
				t.Logf("PROOF %s, %s: answer %v, %d of 2 files, missing %q, after %s", fileSystem, way.name, refused, 2-len(missing), missing, how)
				if way.relied && refused == nil && len(missing) > 0 {
					t.Error("the system said that the names are on the disk")
				}
			})
		}
	})
}

// "Complete" is a promise about the disk alone: pulled at that moment, it holds everything.
func TestADiskThatIsPulledAfterComplete(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		w, disk := diskWorld(t, fileSystem)
		w.manyFiles()
		want := tree(t, w.old.Home)
		result := w.copy()
		t.Logf("PROOF %s: %s, check %s, warnings %v", fileSystem, result.State, result.Check, result.Warnings)
		if result.State != StateComplete {
			if len(result.Warnings) == 0 {
				t.Errorf("no word about why: %+v", result)
			}
			// The person takes the disk out as they should, and connects it again.
			disk.eject()
			disk.attach()
			result = w.copy()
			t.Logf("PROOF %s, connected again: %s, check %s, warnings %v", fileSystem, result.State, result.Check, result.Warnings)
		}
		how := disk.cut()
		broken := w.brokenOnDisk()
		t.Logf("PROOF %s: %d of %d files are not there %q after %s", fileSystem, len(broken), len(want), broken, how)
		if result.State != StateComplete {
			t.Errorf("never complete on this file system: %+v", result)
			return
		}
		if len(broken) > 0 {
			t.Errorf("complete, but not on the disk: %v", broken)
		}
		if brought := w.restore(); brought.State != StateComplete {
			t.Errorf("the new computer = %+v", brought)
		}
		sameTree(t, "the new computer", tree(t, w.new.Home), want)
	})
}

// A second run replaces files that the first one brought. The new versions must be on the disk too.
func TestADiskThatIsPulledAfterASecondRun(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		w, disk := diskWorld(t, fileSystem)
		w.manyFiles()
		w.copy()
		disk.eject()
		disk.attach()
		for i := range 10 {
			w.write(w.old, fmt.Sprintf("Documents/letters %d/letter %02d.txt", i%4, i), strings.Repeat(fmt.Sprintf("LINE %d\n", i), 1+i*31))
		}
		w.write(w.old, "Documents/a new folder/below/letter.txt", "new")
		result := w.copy()
		if result.State != StateComplete {
			disk.eject()
			disk.attach()
			result = w.copy()
		}
		how := disk.cut()
		broken := w.brokenOnDisk()
		t.Logf("PROOF %s, second run: %s, %d files are not there %q after %s", fileSystem, result.State, len(broken), broken, how)
		if result.State != StateComplete || len(broken) > 0 {
			t.Errorf("%+v, not on the disk: %v", result, broken)
		}
		w.restore()
		sameTree(t, "the new computer", tree(t, w.new.Home), tree(t, w.old.Home))
	})
}

// A disk that is pulled while a run writes: the list names no file that is not there, and the
// next run finishes the work.
func TestADiskThatIsPulledWhileACopyRuns(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		for _, at := range []moment{{"copied", 5, ""}, {"listed", 9, ""}, {"named", 9, ""}, {"list-named", 1, ""}, {"check-written", 1, ""}} {
			t.Run(at.String(), func(t *testing.T) {
				w, disk := diskWorld(t, fileSystem)
				w.manyFiles()
				how := disk.cutAt(t, at, nil, func() { _, _ = w.tryCopy(w.old) })
				listed := 0
				if numbers, err := listNumbers(w.folder()); err == nil && len(numbers) > 0 {
					broken := w.brokenOnDisk()
					t.Logf("PROOF %s, %s: the list names %d files that are not there %q, after %s", fileSystem, at, len(broken), broken, how)
					listed = len(broken)
				}
				result := w.copy()
				t.Logf("PROOF %s, %s, next run: %s, copied %d, kept %d, warnings %v", fileSystem, at, result.State, result.Copied.Files, result.Kept.Files, result.Warnings)
				if listed > 0 && result.Copied.Files < int64(listed) {
					t.Errorf("the next run did not bring them: %+v", result)
				}
				if len(result.NotCopied) > 0 || len(result.NotOnDisk) > 0 {
					t.Errorf("the next run = %+v", result)
				}
				if broken := w.brokenOnDisk(); len(broken) > 0 {
					t.Errorf("not on the disk: %v", broken)
				}
				w.restore()
				sameTree(t, "the new computer", tree(t, w.new.Home), tree(t, w.old.Home))
			})
		}
	})
}

// A second run that is cut while it replaces a file can lose both versions of this one file on a
// file system without a journal. The original is still there, and the next run brings it again.
func TestADiskThatIsPulledWhileASecondRunReplaces(t *testing.T) {
	eachFileSystem(t, func(t *testing.T, fileSystem string) {
		for _, at := range []moment{{"listed", 3, ""}, {"listed", 3, "synced"}, {"named", 3, ""}} {
			t.Run(at.String(), func(t *testing.T) {
				w, disk := diskWorld(t, fileSystem)
				w.manyFiles()
				w.copy()
				disk.eject()
				disk.attach()
				for i := range 10 {
					w.write(w.old, fmt.Sprintf("Documents/letters %d/letter %02d.txt", i%4, i), strings.Repeat(fmt.Sprintf("LINE %d\n", i), 1+i*31))
				}
				how := disk.cutAt(t, at, nil, func() { _, _ = w.tryCopy(w.old) })
				x, err := readCopy(context.Background(), w.folder(), nil)
				must(t, err)
				var lost []string
				for path, versions := range x.files {
					data, err := os.ReadFile(filepath.Join(w.folder(), filesFolder, filepath.FromSlash(versions[0].stored)))
					if err != nil || !slices.ContainsFunc(versions, func(v version) bool { return v.sha256 == sumOf(string(data)) }) {
						lost = append(lost, path)
					}
				}
				t.Logf("PROOF %s, replacing, %s: %d files have neither version %q after %s", fileSystem, at, len(lost), lost, how)
				if len(x.files) != 44 || len(lost) > 1 {
					t.Errorf("%d files in the lists, more than the one in work is lost: %q", len(x.files), lost)
				}
				if result := w.copy(); len(result.NotCopied) > 0 || len(result.NotOnDisk) > 0 {
					t.Errorf("the next run = %+v", result)
				}
				if broken := w.brokenOnDisk(); len(broken) > 0 {
					t.Errorf("not on the disk: %v", broken)
				}
				w.restore()
				sameTree(t, "the new computer", tree(t, w.new.Home), tree(t, w.old.Home))
			})
		}
	})
}

// homeWorld is a world whose new computer has its documents and photos on a disk of their own.
// The copy, and the journal of the new computer, lie on the disk of the runner.
func homeWorld(t *testing.T, fileSystem string) (*world, *pulledDisk) {
	w, disk := makeWorld(t), newPulledDisk(t, fileSystem)
	for i, place := range w.new.Places {
		w.new.Places[i].Path = filepath.Join(disk.path, "mine", place.Folder)
	}
	writeFile(t, filepath.Join(disk.path, "mine", "Documents", "own.txt"), "own")
	disk.eject()
	disk.attach()
	w.manyFiles()
	w.copy()
	return w, disk
}

// mine gives what the disk of the new computer holds, by path, without unfinished files.
// Nobody can open some folders after a cut.
func (w *world) mine(disk *pulledDisk) map[string]string {
	files, top := map[string]string{}, filepath.Join(disk.path, "mine")
	_ = filepath.WalkDir(top, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			w.t.Logf("PROOF nobody can read this: %v", err)
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == incomingFolder {
				return fs.SkipDir
			}
			return nil
		}
		relative, _ := filepath.Rel(top, path)
		if data, err := os.ReadFile(path); err == nil {
			files[filepath.ToSlash(relative)] = string(data)
		} else {
			w.t.Logf("PROOF nobody can read this: %v", err)
		}
		return nil
	})
	return files
}

// wanted gives what the new computer holds after a whole restore.
func (w *world) wanted() map[string]string {
	want := tree(w.t, w.old.Home)
	want["Documents/own.txt"] = "own"
	return want
}

func notThere(got, want map[string]string) (missing []string) {
	for path, content := range want {
		if have, ok := got[path]; !ok || have != content {
			missing = append(missing, path)
		}
	}
	slices.Sort(missing)
	return missing
}

// lostContents gives the files of want whose content has no name at all in got.
func lostContents(got, want map[string]string) (lost []string) {
	there := map[string]bool{}
	for _, content := range got {
		there[content] = true
	}
	for path, content := range want {
		if !there[content] {
			lost = append(lost, path)
		}
	}
	slices.Sort(lost)
	return lost
}

func eachHome(t *testing.T, test func(t *testing.T, fileSystem string)) {
	for _, fileSystem := range homeFileSystems {
		t.Run(fileSystem, func(t *testing.T) { test(t, fileSystem) })
	}
}

// "Complete" of a restore and of an undo is a promise about the disk of the new computer.
func TestADiskThatIsPulledAfterARestore(t *testing.T) {
	eachHome(t, func(t *testing.T, fileSystem string) {
		w, disk := homeWorld(t, fileSystem)
		result := w.restore()
		how := disk.cut()
		missing := notThere(w.mine(disk), w.wanted())
		t.Logf("PROOF %s, restore: %s, warnings %v, %d of 45 files are not there %q after %s", fileSystem, result.State, result.Warnings, len(missing), missing, how)
		if result.State != StateComplete || len(missing) > 0 {
			t.Errorf("%+v, not on the disk: %q", result, missing)
		}
	})
}

func TestADiskThatIsPulledAfterAnUndo(t *testing.T) {
	eachHome(t, func(t *testing.T, fileSystem string) {
		w, disk := homeWorld(t, fileSystem)
		w.restore()
		disk.eject()
		disk.attach()
		result := w.undo()
		how := disk.cut()
		got := w.mine(disk)
		lost := lostContents(got, w.wanted())
		t.Logf("PROOF %s, undo: %s, warnings %v, %d of 45 files are not there %q after %s", fileSystem, result.State, result.Warnings, len(lost), lost, how)
		if result.State != StateComplete || result.Taken.Files != 44 || len(lost) > 0 {
			t.Errorf("%+v, not on the disk: %q", result, lost)
		}
	})
}

// A restore that is cut has each file that it gave a name, and the next one ends the work.
func TestADiskThatIsPulledWhileARestoreRuns(t *testing.T) {
	eachHome(t, func(t *testing.T, fileSystem string) {
		for _, at := range []moment{{"arrived", 5, ""}, {"planned", 9, ""}, {"placed", 1, ""}, {"placed", 9, ""}, {"placed", 42, ""}} {
			t.Run(at.String(), func(t *testing.T) {
				w, disk := homeWorld(t, fileSystem)
				want, placed := w.wanted(), map[string]string{"Documents/own.txt": "own"}
				how := disk.cutAt(t, at, func(step, path string) {
					if relative, err := filepath.Rel(filepath.Join(disk.path, "mine"), path); step == "placed" && err == nil {
						placed[filepath.ToSlash(relative)] = want[filepath.ToSlash(relative)]
					}
				}, func() { _, _ = w.tryRestore() })
				missing := notThere(w.mine(disk), placed)
				t.Logf("PROOF %s, restore, %s: %d of %d files with a name are not there %q after %s", fileSystem, at, len(missing), len(placed), missing, how)
				if len(missing) > 0 {
					t.Errorf("not on the disk: %q", missing)
				}
				result, err := w.tryRestore()
				if err != nil || result.State != StateComplete {
					t.Fatalf("the next run: %v, %+v", err, result)
				}
				how = disk.cut()
				if missing := notThere(w.mine(disk), want); len(missing) > 0 {
					t.Errorf("the next run is complete, not on the disk: %q", missing)
				}
			})
		}
	})
}

// An undo that is cut loses no file, and the next one takes the rest.
func TestADiskThatIsPulledWhileAnUndoRuns(t *testing.T) {
	eachHome(t, func(t *testing.T, fileSystem string) {
		for _, at := range []moment{{"undo-compared", 9, "synced"}, {"taken", 1, ""}, {"taken", 42, ""}} {
			t.Run(at.String(), func(t *testing.T) {
				w, disk := homeWorld(t, fileSystem)
				w.restore()
				disk.eject()
				disk.attach()
				want := w.wanted()
				how := disk.cutAt(t, at, nil, func() { _, _ = w.new.Undo(context.Background(), UndoOptions{}) })
				lost := lostContents(w.mine(disk), want)
				t.Logf("PROOF %s, undo, %s: %d of 45 files are not there %q after %s", fileSystem, at, len(lost), lost, how)
				if len(lost) > 0 {
					t.Fatalf("not on the disk: %q", lost)
				}
				result, err := w.new.Undo(context.Background(), UndoOptions{})
				if err != nil || result.State != StateComplete {
					t.Fatalf("the next undo: %v, %+v", err, result)
				}
				_ = disk.cut()
				got := w.mine(disk)
				if lost := lostContents(got, want); len(lost) > 0 {
					t.Errorf("after the next undo, not on the disk: %q", lost)
				}
				if back := got["Documents/letters 0/letter 00.txt"]; back != "" {
					t.Errorf("this file was not taken back")
				}
			})
		}
	})
}
