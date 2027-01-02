// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// watch collects the unfinished files that a run makes.
func watch(t *testing.T) (opened func() []string) {
	t.Helper()
	var paths []string
	t.Cleanup(checkpoint.Observe(func(step, path string) {
		if step == "opened" {
			paths = append(paths, path)
		}
	}))
	return func() []string { return paths }
}

// noRemoval makes the disk one that keeps each file.
func noRemoval(t *testing.T) {
	t.Helper()
	remove := removeFile
	t.Cleanup(func() { removeFile = remove })
	removeFile = func(_ *held, path string) error {
		return &os.PathError{Op: "remove", Path: path, Err: fs.ErrPermission}
	}
}

// onADiskThatKeepsNames makes each unfinished file one with a name, as on a USB stick or a Mac.
func onADiskThatKeepsNames(t *testing.T) {
	t.Helper()
	before := vanishing
	t.Cleanup(func() { vanishing = before })
	vanishing = false
}

func tellsWhatIsLeft(t *testing.T, err error, paths ...string) {
	t.Helper()
	var left *LeftError
	if !errors.As(err, &left) || !slices.Equal(left.Paths, paths) {
		t.Fatalf("%v, and not the place of %v", err, paths)
	}
	for _, path := range paths {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("%q does not name %s", err, path)
		}
	}
}

// Both kinds of disk, for a test that says what a run leaves.
func onEachDisk(t *testing.T, test func(t *testing.T)) {
	t.Run("the unfinished file vanishes", test)
	t.Run("the unfinished file has a name", func(t *testing.T) {
		onADiskThatKeepsNames(t)
		test(t)
	})
}

func TestAFlushThatFails(t *testing.T) { onEachDisk(t, aFlushThatFails) }

// The first flush is the one of the finished file, before it gets its name.
func aFlushThatFails(t *testing.T) {
	locked := lockedFile(t, []byte("content"))
	plain, failed := filepath.Join(filepath.Dir(locked), "a.endstate"), errors.New("no room")
	flush := syncFile
	defer func() { syncFile = flush }()
	for fails := 1; ; fails++ {
		folder, flushes, onFailure := t.TempDir(), 0, func() {}
		out := filepath.Join(folder, "out.endstate")
		syncFile = func(file *os.File) error {
			if flushes++; flushes == fails {
				onFailure()
				return failed
			}
			return flush(file)
		}
		flushedFirst := false
		stop := checkpoint.Observe(func(step, _ string) {
			if step == "written" {
				flushedFirst = flushes == 1
			}
		})
		unlocked := Unlock(locked, out, password, anySave, nil)
		stop()
		if flushes < fails { // each flush has failed once
			if unlocked != nil || !flushedFirst || fails == 1 {
				t.Errorf("%v, %d flushes, the first before the name: %v", unlocked, flushes, flushedFirst)
			}
			return
		}
		if left := names(t, folder); !errors.Is(unlocked, failed) || len(left) != 0 {
			t.Errorf("flush %d of unlock: %v, left %v", fails, unlocked, left)
		}
		flushes = 0
		if err := lock(plain, out, password, lowCost, anySave); !errors.Is(err, failed) || len(names(t, folder)) != 0 {
			t.Errorf("flush %d of lock: %v, left %v", fails, err, names(t, folder))
		}

		flushes = 0
		remove, opened := removeFile, watch(t)
		onFailure = func() { noRemoval(t) }
		err := Unlock(locked, out, password, anySave, nil)
		removeFile = remove
		if !errors.Is(err, failed) {
			t.Errorf("the reason of the end is lost: %v", err)
		}
		var left *LeftError
		if fails == 1 && vanishing && runtime.GOOS != "darwin" {
			if errors.As(err, &left) || len(names(t, folder)) != 0 {
				t.Errorf("%v, left %v", err, names(t, folder))
			}
			continue
		}
		place := opened()[0]
		if fails > 1 {
			place = out // the finished file has its name by then
		}
		tellsWhatIsLeft(t, err, place)
		if string(read(t, place)) != "content" {
			t.Errorf("%s holds %q", place, read(t, place))
		}
	}
}

// Every end after the first readable byte tells what is left, and one before it leaves nothing.
func TestWhatIsLeftIsTold(t *testing.T) {
	onADiskThatKeepsNames(t)
	locked, out, opened := lockedFile(t, pattern(3*part)), filepath.Join(t.TempDir(), "out.endstate"), watch(t)
	noRemoval(t)
	err := Unlock(locked, out, password, func(io.ReaderAt, int64) error {
		return os.WriteFile(locked, append(read(t, locked)[:2*sealed], make([]byte, 2*sealed)...), 0o644)
	}, nil)
	if !errors.Is(err, ErrDamaged) || len(opened()) != 1 {
		t.Fatalf("a file that changed after the check: %v, %v", err, opened())
	}
	tellsWhatIsLeft(t, err, opened()[0])

	var left *LeftError
	if err := Unlock(locked, out, password, anySave, nil); !errors.Is(err, ErrDamaged) || errors.As(err, &left) {
		t.Errorf("before a file was made: %v", err)
	}
	plain := filepath.Join(filepath.Dir(locked), "a.endstate")
	noSave := errors.New("no save")
	if err := lock(plain, out, password, lowCost, func(io.ReaderAt, int64) error { return noSave }); !errors.Is(err, noSave) || errors.As(err, &left) {
		t.Errorf("a locked file is not readable: %v", err)
	}
}

func TestNoFileIsReplaced(t *testing.T) { onEachDisk(t, noFileIsReplaced) }

func noFileIsReplaced(t *testing.T) {
	locked := lockedFile(t, []byte("content"))
	folder := filepath.Dir(locked)
	plain, other := filepath.Join(folder, "a.endstate"), filepath.Join(folder, "other.endstate")
	write(t, other, []byte("of the person"))
	inside := filepath.Join(folder, "folder.endstate")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	before := names(t, folder)
	for name, run := range map[string]func() error{
		"lock to another file":   func() error { return lock(plain, other, password, lowCost, anySave) },
		"lock to the source":     func() error { return lock(plain, plain, password, lowCost, anySave) },
		"unlock to another file": func() error { return Unlock(locked, other, password, anySave, nil) },
		"unlock to the source":   func() error { return Unlock(locked, locked, password, anySave, nil) },
		"unlock to a folder":     func() error { return Unlock(locked, inside, password, anySave, nil) },
	} {
		if err := run(); !errors.Is(err, ErrOutputExists) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The name is taken only during the run.
	late := filepath.Join(folder, "late.endstate")
	for name, run := range map[string]func() error{
		"lock":   func() error { return lock(plain, late, password, lowCost, anySave) },
		"unlock": func() error { return Unlock(locked, late, password, anySave, nil) },
	} {
		stop := checkpoint.Observe(func(step, _ string) {
			if step == "written" {
				write(t, late, []byte("of another program"))
			}
		})
		if err := run(); !errors.Is(err, ErrOutputExists) || string(read(t, late)) != "of another program" {
			t.Errorf("%s: %v, %q", name, err, read(t, late))
		}
		stop()
		if err := os.Remove(late); err != nil {
			t.Fatal(err)
		}
	}
	if after := names(t, folder); !slices.Equal(before, after) || string(read(t, other)) != "of the person" || string(read(t, plain)) != "content" {
		t.Errorf("%v, and before %v", after, before)
	}
}

func TestWhatLockRefuses(t *testing.T) {
	locked := lockedFile(t, []byte("content"))
	folder := filepath.Dir(locked)
	before := names(t, folder)
	if err := lock(locked, filepath.Join(folder, "twice.endstate"), password, lowCost, anySave); !errors.Is(err, ErrLocked) {
		t.Errorf("a locked save: %v", err)
	}
	for _, name := range []string{"c.zip", "c", "c.endstate.zip", "c.age"} {
		if err := lock(filepath.Join(folder, "a.endstate"), filepath.Join(folder, name), password, lowCost, anySave); !errors.Is(err, ErrOutputName) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := lock(folder, filepath.Join(folder, "c.endstate"), password, lowCost, anySave); err == nil {
		t.Error("a folder was locked")
	}
	if after := names(t, folder); !slices.Equal(before, after) {
		t.Errorf("%v, and before %v", after, before)
	}
}

func TestContentThatIsNoSave(t *testing.T) {
	noSave := errors.New("no save")
	check := func(content io.ReaderAt, size int64) error {
		if all, err := io.ReadAll(io.NewSectionReader(content, 0, size)); err != nil || string(all) != "content" {
			t.Errorf("the check read %q, %v", all, err)
		}
		return noSave
	}
	locked, folder, opened := lockedFile(t, []byte("content")), t.TempDir(), watch(t)
	err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, check, nil)
	if !errors.Is(err, noSave) || len(names(t, folder)) != 0 || len(opened()) != 0 {
		t.Errorf("%v, %v, %v", err, names(t, folder), opened())
	}
}

// The place is told before the first byte, on a disk where a sudden end can leave the file.
func TestThePlaceIsToldBeforeTheContent(t *testing.T) {
	onADiskThatKeepsNames(t)
	folder, told := t.TempDir(), 0
	err := Unlock(lockedFile(t, []byte("content")), filepath.Join(folder, "out.endstate"), password, anySave, func(path string) error {
		told++
		if !strings.HasPrefix(path, filepath.Join(folder, ".endstate-unlock-")) {
			t.Errorf("told of %s", path)
		}
		if info, err := os.Stat(path); err != nil || info.Size() != 0 {
			t.Errorf("%v, %v", info, err)
		}
		return nil
	})
	if err != nil || told != 1 {
		t.Errorf("%v, told %d times", err, told)
	}
	folder = t.TempDir()
	err = Unlock(lockedFile(t, []byte("content")), filepath.Join(folder, "out.endstate"), password, anySave, func(string) error { return io.ErrClosedPipe })
	if left := names(t, folder); !errors.Is(err, ErrNotTold) || len(left) != 0 {
		t.Errorf("nobody hears of the place: %v, left %v", err, left)
	}
}

func TestLockKeepsNothingThatIsNoSave(t *testing.T) {
	plain, folder, noSave := filepath.Join(filepath.Dir(lockedFile(t, []byte("content"))), "a.endstate"), t.TempDir(), errors.New("no save")
	err := lock(plain, filepath.Join(folder, "out.endstate"), password, lowCost, func(content io.ReaderAt, size int64) error {
		if all, err := io.ReadAll(io.NewSectionReader(content, 0, size)); err != nil || string(all) != "content" {
			t.Errorf("the check read %q, %v", all, err)
		}
		return noSave
	})
	if !errors.Is(err, noSave) || len(names(t, folder)) != 0 {
		t.Errorf("%v, %v", err, names(t, folder))
	}
}

func TestLockComparesTheContent(t *testing.T) {
	file, err := os.Open(lockedFile(t, []byte("content")))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for content, same := range map[string]bool{"content": true, "Content": false, "content, and more": false} {
		sum := sha256.Sum256([]byte(content))
		if _, err := openAgain(file, passwordIdentity(password), int64(len(content)), sum[:]); (err == nil) != same || !same && !errors.Is(err, ErrDamaged) {
			t.Errorf("%q: %v", content, err)
		}
	}
}

func TestLockOpensItsResultAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows lets no other program change the file while lock holds it")
	}
	from := filepath.Join(filepath.Dir(lockedFile(t, pattern(4*part))), "a.endstate")
	folder := t.TempDir()
	defer checkpoint.Observe(func(step, path string) {
		if step != "opened" {
			return
		}
		file, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.WriteAt([]byte("more"), 5*sealed); err != nil { // behind the end that lock will write
			t.Fatal(err)
		}
	})()
	if err := lock(from, filepath.Join(folder, "b.endstate"), password, lowCost, anySave); !errors.Is(err, ErrDamaged) {
		t.Errorf("a file that does not open: %v", err)
	}
	if left := names(t, folder); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

// child runs the same test in a process of its own.
func child(t *testing.T, env ...string) ([]byte, error) {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^"+strings.ReplaceAll(t.Name(), "/", "$/^")+"$", "-test.v")
	command.Env = append(os.Environ(), env...)
	return command.CombinedOutput()
}

func TestAnInterruptedRun(t *testing.T) { onEachDisk(t, anInterruptedRun) }

func anInterruptedRun(t *testing.T) {
	const stopped = 77
	if step := os.Getenv("LOCKEDSAVE_STOP"); step != "" {
		checkpoint.Observe(func(reached, _ string) {
			if reached == step {
				os.Exit(stopped)
			}
		})
		from, out := os.Getenv("LOCKEDSAVE_FROM"), os.Getenv("LOCKEDSAVE_OUT")
		if os.Getenv("LOCKEDSAVE_KIND") == "lock" {
			t.Fatal(lock(from, out, password, lowCost, anySave))
		}
		t.Fatal(Unlock(from, out, password, anySave, nil))
	}

	locked := lockedFile(t, pattern(2*part))
	plain := filepath.Join(filepath.Dir(locked), "a.endstate")
	for kind, from := range map[string]string{"lock": plain, "unlock": locked} {
		folder := t.TempDir()
		kept := []string{".endstate-" + kind + "-notes.tmp", ".endstate-" + kind + "-0123456789abcdef0123456789abcdef.tmp.txt", ".endstate-write-0123"}
		for _, name := range kept {
			write(t, filepath.Join(folder, name), nil)
		}
		run := func(out string) error {
			if kind == "lock" {
				return lock(from, filepath.Join(folder, out), password, lowCost, anySave)
			}
			return Unlock(from, filepath.Join(folder, out), password, anySave, nil)
		}
		for _, step := range []string{"opened", "written"} {
			output, err := child(t, "LOCKEDSAVE_STOP="+step, "LOCKEDSAVE_KIND="+kind, "LOCKEDSAVE_FROM="+from, "LOCKEDSAVE_OUT="+filepath.Join(folder, "stopped.endstate"))
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != stopped {
				t.Fatalf("%s, %s: %v\n%s", kind, step, err, output)
			}
			left := names(t, folder)
			more := 1
			if vanishing && runtime.GOOS != "darwin" {
				more = 0 // the system has removed the file
			}
			if len(left) != len(kept)+more || slices.ContainsFunc(left, func(name string) bool { return strings.HasSuffix(name, Ending) }) {
				t.Errorf("%s stopped at %q left %v", kind, step, left)
			}
			if err := run("next.endstate"); err != nil {
				t.Fatalf("%s after a stop: %v", kind, err)
			}
			if left := names(t, folder); len(left) != len(kept)+1 || !slices.Contains(left, "next.endstate") {
				t.Errorf("%s: the next run left %v", kind, left)
			}
			if err := os.Remove(filepath.Join(folder, "next.endstate")); err != nil {
				t.Fatal(err)
			}
		}

		// The unfinished file of a run that still works stays.
		var stop func()
		stop = checkpoint.Observe(func(step, _ string) {
			if step == "opened" {
				stop()
				if err := run("second.endstate"); err != nil {
					t.Errorf("a second %s: %v", kind, err)
				}
			}
		})
		if err := run("first.endstate"); err != nil {
			t.Errorf("the first %s: %v", kind, err)
		}
		if left := names(t, folder); len(left) != len(kept)+2 {
			t.Errorf("two runs of %s left %v", kind, left)
		}
	}
}

// The content goes through as a stream. What is held is counted while the content is checked, and before
// and after it is written, each time without what is no longer in use. So the count does not depend on
// how fast the computer is.
func TestALargeSaveNeedsLittleMemory(t *testing.T) {
	const size, limit = 128 << 20, 8 << 20
	var before, now runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	looks := 0
	look := func(when string) {
		looks++
		runtime.GC()
		if runtime.ReadMemStats(&now); now.HeapAlloc > before.HeapAlloc+limit {
			t.Errorf("%s: %d more bytes are held", when, now.HeapAlloc-before.HeapAlloc)
		}
	}
	checked := func(content io.ReaderAt, _ int64) error {
		look("in the check")
		runtime.KeepAlive(content)
		return nil
	}
	defer checkpoint.Observe(func(step, _ string) {
		if step == "opened" || step == "written" {
			look(step)
		}
	})()
	folder := t.TempDir()
	path := func(name string) string { return filepath.Join(folder, name) }
	file, err := os.Create(path("a"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(file.Truncate(size), file.Close()); err != nil {
		t.Fatal(err)
	}
	if err := lock(path("a"), path("b.endstate"), password, lowCost, checked); err != nil {
		t.Fatal(err)
	}
	if err := Unlock(path("b.endstate"), path("c.endstate"), password, checked, nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path("c.endstate")); err != nil || info.Size() != size {
		t.Errorf("%v, %v", info, err)
	}
	if looks < 6 {
		t.Errorf("only %d looks", looks)
	}
}
