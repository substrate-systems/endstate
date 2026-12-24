// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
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

// volume plays a disk that forgets. The system shows the engine every file at once, as real
// ones do; the volume knows apart from that what a flush brought to the disk: the content of
// each file, and the names in each folder. cut takes the power away, and leaves only that.
type volume struct {
	t       testing.TB
	root    string                    // of everything: the disk and both computers
	content map[int]diskFile          // by the number of the file, whatever its name is
	names   map[string]map[string]int // the names in each folder, with the number of the file or folder
	files   []os.FileInfo             // by number
	shadow  string                    // holds a link to each file, so that the system gives no number twice
	listing bool                      // the newest list is of the run that goes on
	whole   bool                      // a flush of the whole volume works, and one of a folder is an empty promise
	before  func()                    // runs before each flush
}

type diskFile struct {
	content  []byte
	mode     fs.FileMode
	modified time.Time
	folder   bool
}

// newVolume starts with everything that is there now on the disk. All folders of the test
// lie on it. With whole it plays the harder of two systems: a flush of a folder says yes and does
// nothing, as with some drivers for FAT and NTFS, and only a flush of a file brings its name along.
// Without it, a flush of a folder is honest, and nobody can flush the whole volume. No file system
// on macOS was seen to do the first, and the engine cannot flush a volume there.
func newVolume(w *world, whole bool) *volume {
	v := &volume{t: w.t, root: w.root, whole: whole}
	v.start()
	return v
}

func (v *volume) start() {
	v.files, v.content, v.names, v.shadow = nil, map[int]diskFile{}, map[string]map[string]int{}, v.t.TempDir()
	v.flushAll(v.root, func(string) bool { return true })
}

// play takes the place of the real flushes.
func (v *volume) play() (stop func()) {
	return checkpoint.FlushInstead(func(path string, whole bool) error {
		if v.before != nil {
			v.before()
		}
		info, err := os.Lstat(path)
		must(v.t, err)
		switch {
		case whole && !v.whole:
			return durable.ErrNoVolumeSync
		case whole:
			top := v.volumeOf(path)
			v.flushAll(top, func(path string) bool { return v.volumeOf(path) == top })
		case !info.IsDir():
			v.flush(path)
			if v.whole {
				v.nameOf(path)
			}
		case !v.whole || runtime.GOOS == "darwin":
			v.flush(path)
		}
		return nil
	})
}

// volumeOf gives the top of the volume with path: the disk, one of the computers, or its home folder.
// The home folder lies apart from the state folder, or a flush of the journal would bring files along
// that nobody flushed.
func (v *volume) volumeOf(path string) string {
	below := strings.Split(v.short(path), "/")
	if len(below) > 1 && below[1] == "home" {
		return filepath.Join(v.root, below[0], below[1])
	}
	return filepath.Join(v.root, below[0])
}

// nameOf brings the name of a file to the disk. Another name that it had can still be there too.
func (v *volume) nameOf(path string) {
	folder := filepath.Dir(path)
	if v.names[folder] == nil {
		v.names[folder] = map[string]int{}
	}
	v.names[folder][filepath.Base(path)] = v.number(path)
}

func (v *volume) number(path string) int {
	info, err := os.Lstat(path)
	must(v.t, err)
	for i, known := range v.files {
		// Some systems give a file the number of a folder that is gone.
		if known.IsDir() == info.IsDir() && os.SameFile(known, info) {
			return i
		}
	}
	os.SameFile(info, info) // Windows reads which file it is only now
	v.files = append(v.files, info)
	number := len(v.files) - 1
	if info.Mode().IsRegular() {
		must(v.t, os.Link(path, filepath.Join(v.shadow, fmt.Sprint(number))))
	}
	return number
}

func (v *volume) flush(path string) {
	info, err := os.Lstat(path)
	must(v.t, err)
	if !info.IsDir() {
		content, err := os.ReadFile(path)
		must(v.t, err)
		v.content[v.number(path)] = diskFile{content: content, mode: info.Mode().Perm(), modified: info.ModTime()}
		return
	}
	v.content[v.number(path)] = diskFile{folder: true, mode: info.Mode().Perm()}
	entries, err := os.ReadDir(path)
	must(v.t, err)
	names := map[string]int{}
	for _, entry := range entries {
		names[entry.Name()] = v.number(filepath.Join(path, entry.Name()))
	}
	v.names[path] = names
}

func (v *volume) flushAll(top string, on func(path string) bool) {
	must(v.t, filepath.WalkDir(top, func(path string, _ fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !on(path):
			return fs.SkipDir
		}
		v.flush(path)
		return nil
	}))
}

// A cutMode says what a cut does to what nobody flushed.
type cutMode int

const (
	cutAll    cutMode = iota // nothing of it is on the disk
	cutNames                 // the names are, the contents are not
	cutByLuck                // some of the names are, some of the contents are cut off
)

// cut takes the power away: afterwards the folders hold what the disk has.
func (v *volume) cut(mode cutMode, random *rand.Rand) {
	names := v.namesAfter(mode, random)
	type file struct {
		path   string
		number int
	}
	var folders []string
	var files []file
	var visit func(path string)
	visit = func(path string) {
		for _, name := range slices.Sorted(maps.Keys(names[path])) {
			below, number := filepath.Join(path, name), names[path][name]
			if v.files[number].IsDir() {
				folders = append(folders, below)
				visit(below)
			} else {
				files = append(files, file{below, number})
			}
		}
	}
	visit(v.root)
	contents := map[int]diskFile{}
	for _, f := range files {
		if _, done := contents[f.number]; !done {
			contents[f.number] = v.contentAfter(f.number, mode, random)
		}
	}
	entries, err := os.ReadDir(v.root)
	must(v.t, err)
	for _, entry := range entries {
		must(v.t, os.RemoveAll(filepath.Join(v.root, entry.Name())))
	}
	for _, folder := range folders {
		must(v.t, os.Mkdir(folder, 0o755))
	}
	made := map[int]string{}
	for _, f := range files {
		if first, twice := made[f.number]; twice {
			must(v.t, os.Link(first, f.path))
			continue
		}
		content := contents[f.number]
		must(v.t, os.WriteFile(f.path, content.content, 0o644))
		must(v.t, os.Chmod(f.path, content.mode|0o600))
		must(v.t, os.Chtimes(f.path, content.modified, content.modified))
		made[f.number] = f.path
	}
	v.start()
}

// contentAfter gives the content of a file after a cut. Lines behind the flushed ones can be
// there or not.
func (v *volume) contentAfter(number int, mode cutMode, random *rand.Rand) diskFile {
	file, flushed := v.content[number]
	if !flushed {
		file = diskFile{mode: 0o644, modified: testTime}
	}
	if mode == cutByLuck {
		now, err := os.ReadFile(filepath.Join(v.shadow, fmt.Sprint(number)))
		must(v.t, err)
		if more, ok := bytes.CutPrefix(now, file.content); ok && len(more) > 0 {
			file.content = now[:len(file.content)+random.IntN(len(more)+1)]
		}
	}
	return file
}

// namesAfter gives the names in each folder after a cut. No file system loses a file only
// because it got another name: its old name goes when the new one is there.
func (v *volume) namesAfter(mode cutMode, random *rand.Rand) map[string]map[string]int {
	after, now := map[string]map[string]int{}, map[string]map[string]int{}
	for folder, names := range v.names {
		after[folder] = maps.Clone(names)
	}
	if mode == cutAll {
		return after
	}
	must(v.t, filepath.WalkDir(v.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == v.root {
			return err
		}
		folder := filepath.Dir(path)
		if now[folder] == nil {
			now[folder] = map[string]int{}
		}
		now[folder][entry.Name()] = v.number(path)
		return nil
	}))
	lucky := func() bool { return mode == cutNames || random.IntN(2) == 0 }
	kept, shown := map[int]bool{}, map[int]bool{}
	for _, folder := range slices.Sorted(maps.Keys(now)) {
		if after[folder] == nil {
			after[folder] = map[string]int{}
		}
		for _, name := range slices.Sorted(maps.Keys(now[folder])) {
			number := now[folder][name]
			shown[number] = true
			if old, there := after[folder][name]; there && old == number || lucky() {
				after[folder][name] = number
				kept[number] = true
			}
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(after)) {
		for _, name := range slices.Sorted(maps.Keys(after[folder])) {
			number := after[folder][name]
			if _, there := now[folder][name]; !there && (kept[number] || !shown[number]) && lucky() {
				delete(after[folder], name)
			}
		}
	}
	return after
}

func (v *volume) short(path string) string {
	relative, _ := filepath.Rel(v.root, path)
	return filepath.ToSlash(relative)
}

// has says that the disk holds path with its content and with every folder on the way.
func (v *volume) has(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("%s is not there", v.short(path))
	}
	if !info.IsDir() {
		now, err := os.ReadFile(path)
		must(v.t, err)
		if on, ok := v.content[v.number(path)]; !ok || !bytes.Equal(on.content, now) {
			return fmt.Errorf("the content of %s is not on the disk", v.short(path))
		}
	}
	for ; path != v.root; path = filepath.Dir(path) {
		if number, ok := v.names[filepath.Dir(path)][filepath.Base(path)]; !ok || number != v.number(path) {
			return fmt.Errorf("the name of %s is not on the disk", v.short(path))
		}
	}
	return nil
}

// look says at a step whether the disk has what the engine relies on from there.
func (v *volume) look(w *world, step, path string) error {
	if v.listing = v.listing || step == "list-named"; v.listing {
		if err := v.listIsTrue(w, step == "check-written" || step == "ended"); err != nil {
			return err
		}
	}
	switch step {
	case "listed", "named", "placed", "check-written", "ended", "journal-started", "remembered", "list-named", "setup-named", "taken":
		return v.has(path)
	case "restore-finished", "undone":
		return errors.Join(v.has(path), v.homeIsThere(w))
	case "planned":
		return v.planIsThere(w, path)
	}
	return nil
}

// listIsTrue looks at the newest list as it is now: the disk can hold a line before anybody
// flushes it. Each file in it must be there, under its own name or still under the unfinished
// one, with every folder on the way.
func (v *volume) listIsTrue(w *world, named bool) error {
	folder := w.folder()
	numbers, err := listNumbers(folder)
	if err != nil || len(numbers) == 0 {
		return nil
	}
	number := numbers[len(numbers)-1]
	content, err := os.ReadFile(filepath.Join(folder, listName(number)))
	must(v.t, err)
	newest := map[string]version{}
	for _, line := range bytes.Split(content, []byte("\n")) {
		var r record
		if decodeRecord(line, &r) == nil && r.Type == "file" && r.Stored != "" {
			path, one, err := parseVersion(&r, number)
			must(v.t, err)
			newest[path] = one
		}
	}
	for path, one := range newest {
		stored := filepath.Join(folder, filesFolder, filepath.FromSlash(one.stored))
		names := []string{stored}
		if !named {
			unfinished, err := filepath.Glob(filepath.Join(filepath.Dir(stored), temporaryPrefix+"*"))
			must(v.t, err)
			names = append(names, unfinished...)
		}
		if !slices.ContainsFunc(names, func(name string) bool {
			now, err := os.ReadFile(name)
			return err == nil && sumOf(string(now)) == one.sha256 && (v.has(name) == nil || !named && v.hasUnfinished(name))
		}) {
			return fmt.Errorf("list %d names %q, and the disk does not have it", number, path)
		}
	}
	return nil
}

// hasUnfinished says that the disk holds the file at path, but still under its unfinished name.
func (v *volume) hasUnfinished(path string) bool {
	number, folder := v.number(path), filepath.Dir(path)
	now, err := os.ReadFile(path)
	must(v.t, err)
	for name, other := range v.names[folder] {
		if other == number && strings.HasPrefix(name, temporaryPrefix) {
			return bytes.Equal(v.content[number].content, now) && v.has(folder) == nil
		}
	}
	return false
}

// homeIsThere wants every file of the new computer on the disk, with the folders on the way.
func (v *volume) homeIsThere(w *world) error {
	return filepath.WalkDir(w.new.Home, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && !strings.Contains(path, incomingFolder) {
			err = v.has(path)
		}
		return err
	})
}

// planIsThere wants the plan for target on the disk, and the unfinished file that it names.
func (v *volume) planIsThere(w *world, target string) error {
	journals, err := filepath.Glob(filepath.Join(w.new.restoresFolder(), "*.jsonl"))
	must(v.t, err)
	for _, journal := range journals {
		if v.has(journal) != nil {
			continue
		}
		var last step
		for _, line := range bytes.Split(v.content[v.number(journal)].content, []byte("\n")) {
			var s step
			if decodeRecord(line, &s) == nil {
				last = s
			}
		}
		if last.Type == "plan" && last.path() == target {
			return errors.Join(v.has(last.Temporary), v.has(filepath.Dir(target)))
		}
	}
	return fmt.Errorf("the plan for %s is not on the disk", v.short(target))
}

// until runs fn on the volume, and kills it at the step with number n.
func (v *volume) until(w *world, n int, fn func()) (at string, ended bool) {
	defer v.play()()
	count := 0
	v.listing = false
	defer checkpoint.Observe(func(step, path string) {
		if err := v.look(w, step, path); err != nil {
			v.t.Fatalf("at step %d, %s: %v", count, step, err)
		}
		if count++; count == n {
			panic(killed{step})
		}
	})()
	defer letGo()
	defer func() {
		if r := recover(); r != nil {
			k, ok := r.(killed)
			if !ok {
				panic(r)
			}
			at = k.step
		}
	}()
	fn()
	return "the end", true
}

// eachCut plays act once for each of its steps, cuts there, and lets after look at what is
// left. After the last step it cuts once more.
func eachCut(t *testing.T, prepare func(w *world), act func(w *world), after func(w *world, v *volume, ended bool)) {
	for _, whole := range []bool{true, false} {
		for name, mode := range map[string]cutMode{"nothing": cutAll, "names": cutNames, "luck": cutByLuck} {
			t.Run(fmt.Sprintf("%s left, whole %v", name, whole), func(t *testing.T) {
				every := 1
				if runtime.GOOS == "windows" {
					every = 3 // files are slow there; the three modes start apart and so meet every step
				}
				if testing.Short() {
					every = 5
				}
				for n := 1 + int(mode)%every; ; n += every {
					ended := false
					t.Run("", func(t *testing.T) {
						w := newWorld(t)
						prepare(w)
						v := newVolume(w, whole)
						var at string
						at, ended = v.until(w, n, func() { act(w) })
						t.Logf("cut at %s, step %d", at, n)
						v.cut(mode, rand.New(rand.NewPCG(uint64(n), 3)))
						after(w, v, ended)
					})
					if ended || t.Failed() {
						return
					}
				}
			})
		}
	}
}

func (w *world) someFiles() {
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Documents/sub/deep/b.txt", "b")
	name := "c?.jpg" // the disk gives it another name
	if runtime.GOOS == "windows" {
		name = "c.jpg"
	}
	w.write(w.old, "Pictures/2020/"+name, "c")
}

// wholeCopyOf gives what a complete copy must hold: before when the disk does not know of the
// second run.
func (w *world) wholeCopyOf(now, before map[string]string) map[string]string {
	if numbers, err := listNumbers(w.folder()); before != nil && err == nil && len(numbers) == 1 {
		return before
	}
	return now
}

// contents gives the files of a home folder without the ones of the engine.
func (w *world) contents(c *Computer) map[string]string {
	files := tree(w.t, c.Home)
	maps.DeleteFunc(files, func(path, _ string) bool { return strings.Contains(path, incomingFolder) })
	return files
}

func (w *world) sameContents(what string, got, want map[string]string) {
	w.t.Helper()
	if !maps.Equal(got, want) {
		w.t.Fatalf("%s: %v, want %v", what, got, want)
	}
}

// A copy that a cut stops costs nothing that an earlier run brought to the disk, and the next
// run ends it. "Complete" is true for the disk alone.
func TestACutAtEachStepOfACopy(t *testing.T) {
	for name, earlier := range map[string]bool{"first run": false, "second run": true} {
		t.Run(name, func(t *testing.T) {
			var before map[string]string
			eachCut(t, func(w *world) {
				w.someFiles()
				before = nil
				if earlier {
					w.copy()
					before = tree(t, w.old.Home)
					w.write(w.old, "Documents/a.txt", "a, and more")
					w.write(w.old, "Documents/new/d.txt", "d")
				}
			}, func(w *world) {
				if result := w.copy(); result.State != StateComplete {
					w.t.Fatalf("%+v", result)
				}
			}, func(w *world, v *volume, ended bool) {
				now := tree(w.t, w.old.Home)
				if earlier || ended {
					third := w.computer("third", "Third laptop", "Anna")
					result, err := third.Restore(context.Background(), RestoreOptions{From: w.folder()})
					must(w.t, err)
					got := w.contents(third)
					if whole := w.wholeCopyOf(now, before); ended || result.State == StateComplete {
						w.sameContents("after a complete copy", got, whole)
					}
					if ended && result.State != StateComplete {
						w.t.Fatalf("the restore of a complete copy: %+v", result)
					}
					for path, content := range before {
						if got[path] != content && got[path] != now[path] {
							w.t.Fatalf("%s of the earlier run is lost: %q", path, got[path])
						}
					}
				}
				_, _ = v.until(w, 0, func() {
					if result := w.copy(); result.State != StateComplete {
						w.t.Fatalf("the next run: %+v", result)
					}
				})
				v.cut(cutAll, nil)
				if result := w.restore(); result.State != StateComplete {
					w.t.Fatalf("the restore: %+v", result)
				}
				w.sameContents("the new computer", w.contents(w.new), now)
			})
		})
	}
}

// Whatever a cut leaves of a restore, no file is a part of one, the next run ends it, and
// undo knows every file that came.
func TestACutAtEachStepOfARestore(t *testing.T) {
	own := map[string]string{"Documents/a.txt": "of the new computer", "Documents/own.txt": "own"}
	eachCut(t, func(w *world) {
		w.someFiles()
		w.copy()
		for path, content := range own {
			w.write(w.new, path, content)
		}
	}, func(w *world) {
		if result := w.restore(); result.State != StateComplete {
			w.t.Fatalf("%+v", result)
		}
	}, func(w *world, v *volume, ended bool) {
		want := maps.Clone(own)
		for path, content := range tree(w.t, w.old.Home) {
			if want[path] != "" {
				path = filepath.ToSlash(filepath.Join(filepath.Dir(path), nameHere(filepath.Base(path), 1)))
			}
			want[path] = content
		}
		left := w.contents(w.new)
		for path, content := range left {
			if want[path] != content {
				w.t.Fatalf("after the cut %s is %q, want %q", path, content, want[path])
			}
		}
		for path := range own {
			if left[path] == "" {
				w.t.Fatalf("%s of the new computer is lost", path)
			}
		}
		if ended {
			w.sameContents("after a complete restore", left, want)
		}
		if len(left) > len(own) {
			// Undo without another run: the journal must know each file that has a name.
			_, _ = v.until(w, 0, func() {
				_, err := w.new.Undo(context.Background(), UndoOptions{})
				must(w.t, err)
			})
			v.cut(cutAll, nil)
			w.sameContents("undone", w.withoutTaken(), own)
		}
		_, _ = v.until(w, 0, func() {
			if result := w.restore(); result.State != StateComplete {
				w.t.Fatalf("the next run: %+v", result)
			}
		})
		if left := keysWith(tree(w.t, w.new.Home), incomingFolder); len(left) > 0 {
			w.t.Fatalf("unfinished files are left: %v", left)
		}
		v.cut(cutAll, nil)
		w.sameContents("the next run", w.withoutTaken(), want)
	})
}

func (w *world) withoutTaken() map[string]string {
	files := w.contents(w.new)
	maps.DeleteFunc(files, func(path, _ string) bool { return strings.HasPrefix(path, takenBack) })
	return files
}

// A cut never loses a file that undo moves, and the next undo takes the rest.
func TestACutAtEachStepOfAnUndo(t *testing.T) {
	own := map[string]string{"Documents/a.txt": "of the new computer"}
	eachCut(t, func(w *world) {
		w.someFiles()
		w.copy()
		w.write(w.new, "Documents/a.txt", own["Documents/a.txt"])
		w.restore()
	}, func(w *world) {
		_, err := w.new.Undo(context.Background(), UndoOptions{})
		must(w.t, err)
	}, func(w *world, v *volume, ended bool) {
		all := func(when string) {
			w.t.Helper()
			there := slices.Collect(maps.Values(w.contents(w.new)))
			for _, content := range []string{"a", "b", "c", own["Documents/a.txt"]} {
				if !slices.Contains(there, content) {
					w.t.Fatalf("%s: %q is lost: %v", when, content, w.contents(w.new))
				}
			}
		}
		all("after the cut")
		if !ended {
			_, _ = v.until(w, 0, func() {
				if _, err := w.new.Undo(context.Background(), UndoOptions{}); err != nil && !errors.Is(err, ErrWasUndone) && !errors.Is(err, ErrNoRestore) {
					w.t.Fatal(err)
				}
			})
			v.cut(cutAll, nil)
			all("after the next undo")
		}
		w.sameContents("undone", w.withoutTaken(), own)
	})
}

// The person saves the same file under the same name while the run gives it that name. It is
// theirs, whatever a cut leaves of the journal: undo does not take it.
func TestACutWhenThePersonWasFaster(t *testing.T) {
	const content = "a"
	own := ""
	eachCut(t, func(w *world) {
		own = ""
		w.someFiles()
		w.copy()
		w.new.publish = func(temporary, target string) (durable.State, error) {
			if own == "" && filepath.Base(target) == "a.txt" {
				writeFile(w.t, target, content)
				info, err := os.Stat(temporary)
				must(w.t, err)
				must(w.t, os.Chtimes(target, info.ModTime(), info.ModTime()))
				must(w.t, durable.SyncFile(target))
				must(w.t, durable.SyncFolder(filepath.Dir(target)))
				own = target
			}
			return durable.PublishNoReplace(temporary, target)
		}
	}, func(w *world) {
		if result := w.restore(); result.State != StateComplete || result.AlreadyHere.Files != 1 {
			w.t.Fatalf("%+v", result)
		}
	}, func(w *world, v *volume, _ bool) {
		if own == "" {
			return
		}
		_, _ = v.until(w, 0, func() {
			if _, err := w.new.Undo(context.Background(), UndoOptions{}); err != nil && !errors.Is(err, ErrNoRestore) {
				w.t.Fatal(err)
			}
		})
		if now, err := os.ReadFile(own); err != nil || string(now) != content {
			w.t.Fatalf("undo took the file of the person: %q, %v", now, err)
		}
	})
}

// A process that somebody ends loses nothing that the system still remembers. The next run
// finds it there, and must bring it to the disk before it relies on it.
func TestAKilledRunAndThenACut(t *testing.T) {
	copyAll := func(w *world) {
		if result := w.copy(); result.State != StateComplete {
			w.t.Fatalf("the copy: %+v", result)
		}
	}
	restoreAll := func(w *world) {
		if result := w.restore(); result.State != StateComplete {
			w.t.Fatalf("the restore: %+v", result)
		}
	}
	undoAll := func(w *world) {
		if result, err := w.new.Undo(context.Background(), UndoOptions{}); errors.Is(err, ErrNoRestore) {
			return // the last flush was the one of its last line
		} else if err != nil || result.State != StateComplete {
			w.t.Fatalf("the undo: %+v, %v", result, err)
		}
	}
	for name, test := range map[string]struct{ prepare, act, after func(w *world) }{
		"copy":    {func(*world) {}, copyAll, restoreAll},
		"restore": {copyAll, restoreAll, func(*world) {}},
		"undo":    {func(w *world) { copyAll(w); restoreAll(w) }, undoAll, nil},
	} {
		for _, whole := range []bool{true, false} {
			if whole && runtime.GOOS == "windows" {
				continue // files are slow there, and the other tests play this disk too
			}
			t.Run(fmt.Sprintf("%s, whole %v", name, whole), func(t *testing.T) {
				for n, ended := 1, false; !ended && !t.Failed(); n++ {
					t.Run("", func(t *testing.T) {
						w := newWorld(t)
						w.someFiles()
						test.prepare(w)
						v := newVolume(w, whole)
						flushes := 0
						v.before = func() {
							if flushes++; flushes == n {
								panic(killed{"a flush"})
							}
						}
						_, ended = v.until(w, 0, func() { test.act(w) })
						v.before = nil
						_, _ = v.until(w, 0, func() { test.act(w) })
						v.cut(cutAll, nil)
						if test.after == nil {
							there := slices.Sorted(valuesOf(w.contents(w.new)))
							if want := slices.Sorted(valuesOf(tree(t, w.old.Home))); !slices.Equal(there, want) {
								t.Errorf("the new computer has %q, want %q", there, want)
							}
							w.sameContents("undone", w.withoutTaken(), map[string]string{})
							return
						}
						_, _ = v.until(w, 0, func() { test.after(w) })
						w.sameContents("the new computer", w.contents(w.new), tree(t, w.old.Home))
						_, _ = v.until(w, 0, func() { w.undo() })
						w.sameContents("undone", w.withoutTaken(), map[string]string{})
					})
				}
			})
		}
	}
}

// The files that failed the check stand in the list before its last line does.
func TestAFailedCheckIsOnTheDisk(t *testing.T) {
	for _, whole := range []bool{true, false} {
		w := newWorld(t)
		w.someFiles()
		w.old.readBack = func(path string) (io.ReadCloser, bool, error) {
			if filepath.Base(path) == "a.txt" {
				return io.NopCloser(strings.NewReader("x")), true, nil
			}
			file, err := os.Open(path)
			return file, true, err
		}
		v := newVolume(w, whole)
		_, _ = v.until(w, 0, func() {
			if result := w.copy(); result.State != StateIncomplete || result.Check != checkFailed {
				t.Errorf("result = %+v", result)
			}
		})
	}
}
