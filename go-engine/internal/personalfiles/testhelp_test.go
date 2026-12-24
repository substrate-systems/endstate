// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

var testTime = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// world is an old computer, a disk and a new computer in folders of the test.
type world struct {
	t    *testing.T
	root string
	old  *Computer
	new  *Computer
	disk string
	room int64 // of the disk
	free int64 // of the new computer
}

func newWorld(t *testing.T) *world {
	t.Helper()
	t.Cleanup(checkpoint.WithoutFlush())
	return makeWorld(t)
}

// makeWorld is newWorld for tests that run side by side, whose parent turned the flushes off.
func makeWorld(t *testing.T) *world {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, root: root, disk: filepath.Join(root, "media", "Backup"), room: 1 << 40, free: 1 << 40}
	must(t, os.MkdirAll(w.disk, 0o755))
	w.old = w.computer("old", "Old laptop", "Anna")
	w.new = w.computer("new", "New laptop", "Anna")
	return w
}

func (w *world) computer(folder, name, account string) *Computer {
	home := filepath.Join(w.root, folder, "home")
	must(w.t, os.MkdirAll(home, 0o755))
	c := &Computer{System: systemName, Name: name, Account: account, Home: home, StateDir: filepath.Join(w.root, folder, "state"),
		SystemFolder: filepath.Join(w.root, folder), SystemOwn: []string{"home", "state"},
		now: func() time.Time { return testTime }, fromWeb: func(string) bool { return false }, markWeb: func(string) error { return nil },
		readBack: func(path string) (io.ReadCloser, bool, error) { file, err := os.Open(path); return file, true, err },
		canCheck: func(string) bool { return true }, connection: func(string) string { return "" }}
	for _, usual := range usualPlaces {
		c.Places = append(c.Places, Place{ID: usual.id, Folder: usual.folder, Path: filepath.Join(home, usual.folder)})
	}
	c.Disks = func() ([]Disk, error) {
		disks := []Disk{{Name: "system", Path: filepath.Join(w.root, folder), Connection: ConnectionInternal, FileSystem: "ext4", FreeBytes: w.free, TotalBytes: 1 << 41, Writable: true, system: true}}
		if _, err := os.Stat(w.disk); err == nil {
			disks = append(disks, Disk{Name: "Backup", Path: w.disk, Connection: ConnectionExternal, FileSystem: "exfat", FreeBytes: w.room - size(w.disk), TotalBytes: w.room,
				Writable: true, ReadableBy: []string{"windows", "linux", "darwin"}})
		}
		return disks, nil
	}
	return c
}

// fromMemory plays a system that cannot say whether the bytes came from the disk.
func fromMemory(path string) (io.ReadCloser, bool, error) {
	file, err := os.Open(path)
	return file, false, err
}

func size(folder string) (n int64) {
	_ = filepath.WalkDir(folder, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// write gives a file in the home folder of a computer a content.
func (w *world) write(c *Computer, path, content string) string {
	w.t.Helper()
	full := filepath.Join(c.Home, filepath.FromSlash(path))
	writeFile(w.t, full, content)
	return full
}

func writeFile(t testing.TB, path, content string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(content), 0o644))
}

func (w *world) copy(options ...func(*CopyOptions)) *CopyResult {
	w.t.Helper()
	result, err := w.tryCopy(w.old, options...)
	must(w.t, err)
	return result
}

func (w *world) tryCopy(c *Computer, options ...func(*CopyOptions)) (*CopyResult, error) {
	o := CopyOptions{Disk: w.disk}
	for _, option := range options {
		option(&o)
	}
	return c.Copy(context.Background(), o)
}

func (w *world) folder() string { return filepath.Join(w.disk, diskFolder, "Old laptop") }

func (w *world) restore(options ...func(*RestoreOptions)) *RestoreResult {
	w.t.Helper()
	result, err := w.tryRestore(options...)
	must(w.t, err)
	return result
}

func (w *world) tryRestore(options ...func(*RestoreOptions)) (*RestoreResult, error) {
	o := RestoreOptions{From: w.folder()}
	for _, option := range options {
		option(&o)
	}
	return w.new.Restore(context.Background(), o)
}

func (w *world) undo() *UndoResult {
	w.t.Helper()
	result, err := w.new.Undo(context.Background(), UndoOptions{})
	must(w.t, err)
	return result
}

// tree gives the content of each file below folder; a link gives its target.
func tree(t testing.TB, folder string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, _ := filepath.Rel(folder, path)
		if entry.Type()&fs.ModeSymlink != 0 {
			target, _ := os.Readlink(path)
			files[filepath.ToSlash(relative)] = "-> " + target
			return nil
		}
		data, err := os.ReadFile(path)
		files[filepath.ToSlash(relative)] = string(data)
		return err
	})
	must(t, err)
	return files
}

func sameTree(t testing.TB, what string, got, want map[string]string) {
	t.Helper()
	for path, content := range want {
		if have, ok := got[path]; !ok {
			t.Errorf("%s: %q is missing", what, path)
		} else if have != content {
			t.Errorf("%s: %q holds %.60q, want %.60q", what, path, have, content)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("%s: unexpected %q", what, path)
		}
	}
}

func reasons(list []LeftOut) map[string]int64 {
	out := map[string]int64{}
	for _, one := range list {
		out[one.Reason] = one.Files
	}
	return out
}

func wantReasons(t testing.TB, what string, list []LeftOut, want map[string]int64) {
	t.Helper()
	got := reasons(list)
	if len(got) != len(want) {
		t.Errorf("%s = %v, want %v", what, got, want)
		return
	}
	for reason, files := range want {
		if got[reason] != files {
			t.Errorf("%s = %v, want %v", what, got, want)
			return
		}
	}
}

func only(ids ...string) func(*CopyOptions)  { return func(o *CopyOptions) { o.Places = ids } }
func add(paths ...string) func(*CopyOptions) { return func(o *CopyOptions) { o.Added = paths } }
func dry(o *CopyOptions)                     { o.DryRun = true }

type killed struct{ step string }

// letGo closes the files that a run had open when the test ended it. A system does so at the
// end of a process, and Windows lets nobody remove a file before that.
// Defer it before the function that recovers: until that one has ended, the files are in use.
func letGo() {
	if runtime.GOOS == "windows" {
		runtime.GC()
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
}

// killAt runs fn and ends it like a killed process at the nth step. It gives the number of
// steps when fn ended before.
func killAt(n int, fn func()) (step string, steps int) {
	count := 0
	stop := checkpoint.Observe(func(step, _ string) {
		if count++; count == n {
			panic(killed{step})
		}
	})
	defer stop()
	defer letGo()
	defer func() {
		if r := recover(); r != nil {
			k, ok := r.(killed)
			if !ok {
				panic(r)
			}
			step, steps = k.step, count
		}
	}()
	fn()
	return "", count
}

func keysWith(files map[string]string, part string) []string {
	var found []string
	for path := range files {
		if strings.Contains(path, part) {
			found = append(found, path)
		}
	}
	slices.Sort(found)
	return found
}
