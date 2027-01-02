// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

func TestCopyAndBring(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/Letter.docx", "letter")
	w.write(w.old, "Documents/2019/Tax.pdf", "tax")
	w.write(w.old, "Pictures/a.jpg", "photo")
	w.write(w.old, "Downloads/setup.iso", "large")
	before := tree(t, w.old.Home)
	result := w.copy()
	if result.State != StateComplete || result.Chosen.Files != 3 || result.Checked.Files != 3 || result.Check != checkPassed || result.Folder != "Old laptop" {
		t.Fatalf("result = %+v", result)
	}
	sameTree(t, "the old computer", tree(t, w.old.Home), before)
	sameTree(t, "the disk", tree(t, filepath.Join(w.folder(), filesFolder)), map[string]string{
		"Documents/Letter.docx": "letter", "Documents/2019/Tax.pdf": "tax", "Pictures/a.jpg": "photo"})

	diskBefore := tree(t, w.disk)
	brought := w.restore()
	if brought.State != StateComplete || brought.Brought.Files != 3 || brought.Chosen.Files != 3 || brought.Computer != "Old laptop" {
		t.Fatalf("result = %+v", brought)
	}
	want := map[string]string{"Documents/Letter.docx": "letter", "Documents/2019/Tax.pdf": "tax", "Pictures/a.jpg": "photo"}
	sameTree(t, "the new computer", tree(t, w.new.Home), want)
	sameTree(t, "the disk after it", tree(t, w.disk), diskBefore)

	if again := w.restore(); again.Brought.Files != 0 || again.AlreadyHere.Files != 3 || again.State != StateComplete {
		t.Errorf("a second run: %+v", again)
	}
	sameTree(t, "the new computer after a second run", tree(t, w.new.Home), want)
	must(t, os.RemoveAll(w.disk))
	taken := w.undo()
	if taken.Taken.Files != 3 || taken.Kept != 0 || taken.State != StateComplete {
		t.Fatalf("undo = %+v", taken)
	}
	sameTree(t, "the new computer after undo", tree(t, w.new.Home), map[string]string{
		"Endstate taken back 2026-03-04/Documents/Letter.docx": "letter", "Endstate taken back 2026-03-04/Documents/2019/Tax.pdf": "tax", "Endstate taken back 2026-03-04/Pictures/a.jpg": "photo"})
	if _, err := os.Stat(filepath.Join(w.new.Home, "Documents")); !os.IsNotExist(err) {
		t.Errorf("a folder that the run made is still there: %v", err)
	}
}

func TestASecondRunCopiesOnlyWhatChanged(t *testing.T) {
	w := newWorld(t)
	for i := range 20 {
		w.write(w.old, fmt.Sprintf("Documents/%d.txt", i), fmt.Sprint("text ", i))
	}
	w.copy()
	first, err := os.ReadFile(filepath.Join(w.folder(), listName(1)))
	must(t, err)
	w.write(w.old, "Documents/3.txt", "new text")
	w.write(w.old, "Documents/4.txt", "text x") // the same size
	result := w.copy()
	if !result.Continued || result.Copied.Files != 2 || result.Kept.Files != 18 || result.Checked.Files != 20 || result.State != StateComplete {
		t.Fatalf("result = %+v", result)
	}
	if entries, _ := os.ReadDir(filepath.Join(w.disk, diskFolder)); len(entries) != 1 {
		t.Errorf("%d folders on the disk", len(entries))
	}
	if now, _ := os.ReadFile(filepath.Join(w.folder(), listName(1))); !bytes.Equal(now, first) {
		t.Error("the first list changed")
	}
	if got := tree(t, w.folder())["Files/Documents/4.txt"]; got != "text x" {
		t.Errorf("4.txt on the disk = %q", got)
	}
}

// A program can write a file and set its earlier date again.
func TestAChangeWithTheOldDateIsFound(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Documents/a.txt", "one")
	info, err := os.Stat(path)
	must(t, err)
	w.copy()
	writeFile(t, path, "two")
	must(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	if result := w.copy(); result.Copied.Files != 1 {
		t.Errorf("result = %+v", result)
	}
	if got := tree(t, w.folder())["Files/Documents/a.txt"]; got != "two" {
		t.Errorf("on the disk: %q", got)
	}
}

func TestAnEarlierRunStays(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Pictures/b.jpg", "b")
	w.copy()
	w.write(w.old, "Pictures/b.jpg", "new b")
	w.old.now = func() time.Time { return testTime.AddDate(-5, 0, 0) } // a wrong clock
	result := w.copy(only("pictures"))
	if result.OnlyEarlier.Files != 1 || result.Chosen.Files != 1 {
		t.Errorf("result = %+v", result)
	}
	brought := w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "a", "Pictures/b.jpg": "new b"})
	if brought.OnlyEarlier.Files != 1 || brought.State != StateComplete {
		t.Errorf("result = %+v", brought)
	}
}

func TestTheFolderOfAnotherComputerStays(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.copy()
	other := w.computer("other", "Old laptop", "Anna")
	w.write(other, "Documents/a.txt", "of the other one")
	before := tree(t, w.folder())
	result, err := w.tryCopy(other)
	must(t, err)
	if result.Folder != "Old laptop (2)" || result.Continued {
		t.Errorf("result = %+v", result)
	}
	sameTree(t, "the folder of the first computer", tree(t, w.folder()), before)
}

func copyState(t *testing.T, from, to *Computer) {
	t.Helper()
	for path, content := range tree(t, from.StateDir) {
		writeFile(t, filepath.Join(to.StateDir, path), content)
	}
}

func TestAClonedStateFolder(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.copy()
	clone := w.computer("clone", "Old laptop", "Anna")
	copyState(t, w.old, clone)
	w.write(clone, "Documents/b.txt", "b")
	result, err := w.tryCopy(clone)
	must(t, err)
	if result.Folder != "Old laptop" || !result.Continued {
		t.Errorf("the clone: %+v", result)
	}
	before := tree(t, w.folder())
	if result := w.copy(); result.Folder != "Old laptop (2)" || result.Continued {
		t.Errorf("the first one after the clone: %+v", result)
	}
	sameTree(t, "the shared folder", tree(t, w.folder()), before)
}

func TestAStateFolderFromABackup(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.copy()
	backup := w.computer("backup", "x", "x")
	copyState(t, w.old, backup)
	w.write(w.old, "Documents/b.txt", "b")
	w.copy()
	before := tree(t, w.folder())
	must(t, os.RemoveAll(w.old.StateDir))
	copyState(t, backup, w.old)
	if result := w.copy(); result.Folder != "Old laptop (2)" {
		t.Errorf("result = %+v", result)
	}
	sameTree(t, "the earlier folder", tree(t, w.folder()), before)
}

func TestWithoutTheIDNothingIsWritten(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	writeFile(t, filepath.Join(w.old.StateDir, "files", "copies"), "a file in the way")
	if _, err := w.tryCopy(w.old); err == nil {
		t.Error("the run started")
	}
	if got := tree(t, w.disk); len(got) > 0 || exists(filepath.Join(w.disk, diskFolder)) {
		t.Errorf("on the disk: %v", got)
	}
}

// Stop the process at every step of a first run and of a second one, and go on.
func TestAStopAtEachStep(t *testing.T) {
	for n := 1; ; n++ {
		w := newWorld(t)
		w.write(w.old, "Documents/a.txt", "first a")
		w.write(w.old, "Documents/b.txt", "b")
		w.write(w.old, "Pictures/c.jpg", "c")
		w.copy(only("documents"))
		first, err := os.ReadFile(filepath.Join(w.folder(), listName(1)))
		must(t, err)
		w.write(w.old, "Documents/a.txt", "second a")
		original := tree(t, w.old.Home)
		step, _ := killAt(n, func() { _, _ = w.tryCopy(w.old) })
		if step == "" {
			if n < 15 {
				t.Fatalf("only %d steps", n)
			}
			return
		}
		for path, content := range tree(t, filepath.Join(w.folder(), filesFolder)) {
			if ownName(filepath.Base(path)) {
				continue
			}
			if content != original[path] && !(path == "Documents/a.txt" && content == "first a") {
				t.Errorf("%s: %s holds %q", step, path, content)
			}
		}
		// The new computer can read it as it is.
		early := w.restore()
		if early.State == StateComplete && step != "remembered" && early.Check != checkPassed && early.NotFinished == 0 && early.Offered.Files != 3 && early.Chosen.Files == 3 {
			t.Errorf("%s: a stopped copy is called complete: %+v", step, early)
		}
		for path, content := range tree(t, w.new.Home) {
			if content != original[path] && content != "first a" {
				t.Errorf("%s: the new computer got %s with %q", step, path, content)
			}
		}
		if result := w.copy(); result.State != StateComplete || result.Folder != "Old laptop" {
			t.Errorf("%s: the next run: %+v", step, result)
		}
		if left := keysWith(tree(t, w.disk), temporaryPrefix); len(left) > 0 {
			t.Errorf("%s: left on the disk: %v", step, left)
		}
		sameTree(t, step+": the disk", tree(t, filepath.Join(w.folder(), filesFolder)), original)
		if now, _ := os.ReadFile(filepath.Join(w.folder(), listName(1))); !bytes.Equal(now, first) {
			t.Errorf("%s: the first list changed", step)
		}
		sameTree(t, step+": the old computer", tree(t, w.old.Home), original)
	}
}

func TestAStopInAFirstRunContinuesInTheSameFolder(t *testing.T) {
	for n := 1; ; n++ {
		w := newWorld(t)
		w.write(w.old, "Documents/a.txt", "a")
		if step, _ := killAt(n, func() { _, _ = w.tryCopy(w.old) }); step == "" {
			return
		}
		if result := w.copy(); result.Folder != "Old laptop" || result.State != StateComplete {
			t.Errorf("step %d: %+v", n, result)
		}
		if entries, _ := os.ReadDir(filepath.Join(w.disk, diskFolder)); len(entries) != 1 {
			t.Errorf("step %d: %d folders", n, len(entries))
		}
	}
}

func TestOnlyOwnUnfinishedFilesAreRemoved(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.copy()
	files := filepath.Join(w.folder(), filesFolder, "Documents")
	first := w.newestRun()
	ours, foreign := filepath.Join(files, temporaryName(first, 9)), filepath.Join(files, temporaryName(strings.Repeat("a", 32), 9))
	writeFile(t, ours, "cut off")
	writeFile(t, foreign, "cut off elsewhere")
	writeFile(t, filepath.Join(files, "a finished film.mp4"), "film")
	w.copy()
	if exists(ours) || !exists(foreign) || !exists(filepath.Join(files, "a finished film.mp4")) {
		t.Errorf("on the disk: %v", tree(t, files))
	}
}

func (w *world) newestRun() string {
	x, err := readCopy(context.Background(), w.folder(), nil)
	must(w.t, err)
	return x.newest().Run
}

func TestSpace(t *testing.T) {
	w := newWorld(t)
	large := strings.Repeat("x", 1<<20)
	for i := range 6 {
		w.write(w.old, fmt.Sprintf("Videos/%d.mp4", i), fmt.Sprint(i, large))
	}
	w.room = 5 << 20
	result, err := w.tryCopy(w.old)
	var stopped *stopError
	if !errors.As(err, &stopped) || result.Stopped != StopNoRoom || result.Space.Fits || result.Space.MissingBytes < 1<<20 || len(tree(t, w.disk)) > 0 {
		t.Fatalf("too little room: %+v, %v", result, err)
	}

	// A stick that was pulled out needs only room for the rest.
	w.room = 8 << 20
	named := 0
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "named" {
			if named++; named == 4 {
				panic(killed{})
			}
		}
	})
	func() {
		defer letGo()
		defer func() { _ = recover() }()
		_, _ = w.tryCopy(w.old)
	}()
	stop()
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Videos", temporaryName(w.newestRun(), 99)), large+large+large) // cut off
	plan, err := w.tryCopy(w.old, dry)
	must(t, err)
	if !plan.Space.Fits || plan.State != StatePlanned || plan.Kept.Files != 4 || plan.Copied.Files != 2 || plan.Space.NeedBytes > 3<<20 {
		t.Errorf("plan = %+v", plan)
	}
	if result := w.copy(); result.State != StateComplete || result.Kept.Files != 4 {
		t.Errorf("result = %+v", result)
	}

	// A replaced file needs room for both versions.
	w.write(w.old, "Videos/0.mp4", strings.Repeat("y", 1<<20))
	w.room = size(w.disk) + 1<<19
	if result, err := w.tryCopy(w.old); err == nil || result.Stopped != StopNoRoom {
		t.Errorf("no room for a replaced file: %+v", result)
	}
}

func TestAFileAboveTheLimitOfTheDisk(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Videos/film.mp4", "")
	must(t, os.Truncate(path, 5<<30))
	w.write(w.old, "Videos/small.mp4", "small")
	disks := w.old.Disks
	w.old.Disks = func() ([]Disk, error) {
		d, err := disks()
		d[1].FileSystem = "fat32"
		return d, err
	}
	plan := w.copy(dry)
	wantReasons(t, "the plan", plan.NotCopied, map[string]int64{ReasonTooLarge: 1})
	result := w.copy()
	wantReasons(t, "the result", result.NotCopied, map[string]int64{ReasonTooLarge: 1})
	if result.State != StateIncomplete || result.Checked.Files != 1 {
		t.Errorf("result = %+v", result)
	}
}

func TestADiskThatReturnsOtherBytes(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Documents/b.txt", "b")
	read := w.old.readBack
	w.old.readBack = func(path string) (io.ReadCloser, bool, error) {
		if filepath.Base(path) == "b.txt" {
			return io.NopCloser(strings.NewReader("x")), true, nil
		}
		return read(path)
	}
	result := w.copy()
	wantReasons(t, "not copied", result.NotCopied, map[string]int64{ReasonCheckFailed: 1})
	if result.State != StateIncomplete || result.Check != checkFailed || result.Checked.Files != 1 {
		t.Errorf("result = %+v", result)
	}
}

// A file that was good in the first run and is damaged now is copied again.
func TestADamagedEarlierFileIsReplacedByANewCopy(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "aaaa")
	w.copy()
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Documents", "a.txt"), "aaXa")
	result := w.copy()
	if result.State != StateComplete || result.Checked.Files != 1 {
		t.Fatalf("result = %+v", result)
	}
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "aaaa"})
}

func TestNoCheckFromTheMemoryOfTheSystem(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.old.readBack = fromMemory
	result := w.copy()
	if result.State != StateIncomplete || result.Check != checkNotRun || !result.Reconnect || result.Checked.Files != 0 || !slices.Equal(result.Warnings, []string{"check_needs_reconnect"}) {
		t.Errorf("result = %+v", result)
	}
	// Where no program can tell, connecting the disk again would not help either.
	w.old.canCheck = func(string) bool { return false }
	result = w.copy()
	if result.State != StateIncomplete || result.Check != checkNotRun || result.Reconnect || !slices.Equal(result.Warnings, []string{"check_not_possible"}) {
		t.Errorf("without a way to check = %+v", result)
	}
	if brought := w.restore(); brought.Check != checkNotRun {
		t.Errorf("the new computer says %q", brought.Check)
	}
}

func TestAStoppedCheck(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Documents/b.txt", "b")
	ctx, cancel := context.WithCancel(context.Background())
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "checked" {
			cancel()
		}
	})
	defer stop()
	result, err := w.old.Copy(ctx, CopyOptions{Disk: w.disk})
	if err == nil || result.State != StateStopped || result.Stopped != StopCancelled || result.Check != checkNotRun || result.Checked.Files != 1 {
		t.Errorf("result = %+v, %v", result, err)
	}
	places, err := w.new.FindPlaces(context.Background(), PlacesOptions{})
	must(t, err)
	if got := places.Disks[1].Copies[0].Check; got != checkNotRun {
		t.Errorf("the new computer says %q", got)
	}
}

func TestFilesThatCannotBeCopied(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/good.txt", "good")
	cloud := w.write(w.old, "Documents/cloud.jpg", "cloud")
	growing := w.write(w.old, "Documents/growing.log", "g")
	gone := w.write(w.old, "Documents/gone.txt", "gone")
	w.old.cloudy = func(path string, _ os.FileInfo) bool { return path == cloud }
	w.write(w.old, "Documents/desktop.ini", "x")
	stop := checkpoint.Observe(func(step, path string) {
		switch step {
		case "list-named":
			must(t, os.Remove(gone))
		}
	})
	defer stop()
	w.old.now = func() time.Time { return testTime }
	progress := func(o *CopyOptions) {
		o.Progress = func(p Progress) {
			if p.Stage == "copy" { // while any file is read, this one changes
				file, err := os.OpenFile(growing, os.O_APPEND|os.O_WRONLY, 0)
				if err == nil {
					_, _ = file.WriteString("more")
					_ = file.Close()
				}
			}
		}
	}
	result := w.copy(progress)
	wantReasons(t, "not copied", result.NotCopied, map[string]int64{ReasonChanged: 1, ReasonGone: 1})
	wantReasons(t, "left out", result.LeftOut, map[string]int64{ReasonCloudOnly: 1, ReasonSystemFile: 1})
	if result.State != StateIncomplete || result.Checked.Files != 1 || result.Chosen.Files != 3 {
		t.Errorf("result = %+v", result)
	}
}

func TestAFileThatChangesAfterItsCopyIsNamed(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Documents/a.txt", "a")
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "named" {
			writeFile(t, path, "changed")
		}
	})
	defer stop()
	result := w.copy()
	wantReasons(t, "not copied", result.NotCopied, map[string]int64{ReasonChanged: 1})
	if result.State != StateIncomplete || result.Checked.Files != 0 {
		t.Errorf("result = %+v", result)
	}
}

func TestLinksAreNamedAndNotFollowed(t *testing.T) {
	w := newWorld(t)
	secret := filepath.Join(w.root, "system", "secret.txt")
	writeFile(t, secret, "secret")
	w.write(w.old, "Documents/a.txt", "a")
	link(t, filepath.Dir(secret), filepath.Join(w.old.Home, "Documents", "folder"))
	link(t, secret, filepath.Join(w.old.Home, "Documents", "file"))
	result := w.copy()
	wantReasons(t, "left out", result.LeftOut, map[string]int64{ReasonLink: 2})
	for path, content := range tree(t, filepath.Join(w.folder(), filesFolder)) {
		if content == "secret" {
			t.Errorf("%s came along", path)
		}
	}
}

func link(t testing.TB, target, path string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("this Windows does not allow links: %v", err)
		}
		t.Fatal(err)
	}
}

func TestADiskThatDisappears(t *testing.T) {
	w := newWorld(t)
	for i := range 5 {
		w.write(w.old, fmt.Sprintf("Documents/%d.txt", i), fmt.Sprint(i))
	}
	before := tree(t, w.old.Home)
	away := filepath.Join(w.root, "pulled out")
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not move a folder with an open file")
	}
	named := 0
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "named" {
			if named++; named == 2 {
				must(t, os.Rename(w.disk, away))
			}
		}
	})
	defer stop()
	result, err := w.tryCopy(w.old)
	stop()
	if err == nil || result.State != StateStopped || result.Stopped != StopDisk {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if exists(w.disk) {
		t.Error("the engine made a folder where the disk was")
	}
	must(t, os.Rename(away, w.disk))
	if result := w.copy(); result.State != StateComplete || result.Kept.Files != 2 || result.Folder != "Old laptop" {
		t.Errorf("the next run: %+v", result)
	}
	sameTree(t, "the old computer", tree(t, w.old.Home), before)
}

func TestNamesOnTheDisk(t *testing.T) {
	w := newWorld(t)
	names := []string{"Report.txt", "Straße.txt", strings.Repeat("Ж", 100) + ".txt"}
	if runtime.GOOS == "linux" {
		names = append(names, "Plan: draft.txt", "Notes.txt", "notes.txt", "é.txt", "e\u0301.txt", "AUX", "ends with a dot.", "bad\xff.txt", "new\nline", "CON.txt", `back\slash`)
	}
	want := map[string]string{}
	for i, name := range names {
		w.write(w.old, "Documents/"+name, fmt.Sprint("content ", i))
		want["Documents/"+name] = fmt.Sprint("content ", i)
	}
	if result := w.copy(); result.State != StateComplete {
		t.Fatalf("result = %+v", result)
	}
	keys := map[string]string{}
	for path := range tree(t, filepath.Join(w.folder(), filesFolder)) {
		name := filepath.Base(path)
		if safeName(name) != name {
			t.Errorf("%q cannot be stored everywhere", name)
		}
		if other, taken := keys[sameNameKey(name)]; taken {
			t.Errorf("%q and %q are the same name on some system", name, other)
		}
		keys[sameNameKey(name)] = name
	}
	if again := w.copy(); again.Kept.Files != int64(len(names)) {
		t.Errorf("a second run: %+v", again)
	}
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), want)
	if runtime.GOOS == "linux" {
		w.new = w.computer("windows", "Win", "Anna")
		w.new.System = "windows"
		w.new.Name = "Windows computer"
		result := w.restore()
		if result.State != StateComplete || result.Brought.Files != int64(len(names)) || result.ChangedNames.Files < 6 {
			t.Errorf("to Windows: %+v", result)
		}
		for path := range tree(t, w.new.Home) {
			if name := filepath.Base(path); safeNameWithin(name, false) != name {
				t.Errorf("Windows cannot hold %q", name)
			}
		}
	}
}

// Notes.txt in one run and notes.txt in the next are two files.
func TestANameThatDiffersOnlyInCaseInALaterRun(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/Notes.txt", "one")
	w.copy()
	must(t, os.Remove(filepath.Join(w.old.Home, "Documents", "Notes.txt")))
	w.write(w.old, "Documents/notes.txt", "two")
	w.copy()
	stored := tree(t, filepath.Join(w.folder(), filesFolder))
	if len(stored) != 2 || stored["Documents/Notes.txt"] != "one" {
		t.Errorf("on the disk: %v", stored)
	}
}

func TestAFileBecomesAFolder(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Documents/a", "file")
	w.copy()
	must(t, os.Remove(path))
	w.write(w.old, "Documents/a/b.txt", "below")
	if result := w.copy(); result.State != StateComplete {
		t.Fatalf("result = %+v", result)
	}
	if result := w.restore(); result.Brought.Files != 2 || result.State != StateComplete {
		t.Errorf("result = %+v: %v", result, tree(t, w.new.Home))
	}
}

func TestAFileOfThePersonOnTheDiskStays(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/z.txt", "z")
	w.copy()
	byHand := filepath.Join(w.folder(), filesFolder, "Documents", "Letter.docx")
	writeFile(t, byHand, "put there by hand")
	writeFile(t, filepath.Join(filepath.Dir(byHand), "Same.docx"), "same")
	w.write(w.old, "Documents/Letter.docx", "of the old computer")
	w.write(w.old, "Documents/Same.docx", "same")
	if result := w.copy(); result.State != StateComplete {
		t.Fatalf("result = %+v", result)
	}
	if data, _ := os.ReadFile(byHand); string(data) != "put there by hand" {
		t.Errorf("the file on the disk = %q", data)
	}
	// The person edits a file that the engine wrote.
	writeFile(t, filepath.Join(filepath.Dir(byHand), "z.txt"), "edited on the disk")
	w.write(w.old, "Documents/z.txt", "a new z")
	w.copy()
	if data, _ := os.ReadFile(filepath.Join(filepath.Dir(byHand), "z.txt")); string(data) != "edited on the disk" {
		t.Errorf("the edited file on the disk = %q", data)
	}
	result := w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/z.txt": "a new z", "Documents/Letter.docx": "of the old computer", "Documents/Same.docx": "same"})
	if result.WithoutEntry != 1 || len(result.WithoutEntryFolders) != 1 || result.WithoutEntryFolders[0].Folder != "Documents" {
		t.Errorf("without an entry: %d in %v", result.WithoutEntry, result.WithoutEntryFolders)
	}
}

func TestAddedFoldersOfTheSameName(t *testing.T) {
	w := newWorld(t)
	one, two := filepath.Join(w.root, "old", "one", "Photos"), filepath.Join(w.root, "old", "two", "Photos")
	writeFile(t, filepath.Join(one, "a.jpg"), "one")
	writeFile(t, filepath.Join(two, "a.jpg"), "two")
	w.copy(only("documents"), add(one))
	w.copy(only("documents"), add(two, one))
	stored := tree(t, filepath.Join(w.folder(), filesFolder))
	sameTree(t, "the disk", stored, map[string]string{"Other folders/Photos/a.jpg": "one", "Other folders/Photos 2/a.jpg": "two"})
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{
		"From Old laptop/Other folders/Photos/a.jpg": "one", "From Old laptop/Other folders/Photos 2/a.jpg": "two"})
}

func TestFoldersThatCannotBeAdded(t *testing.T) {
	w := newWorld(t)
	for _, path := range []string{w.old.Home, w.root, "relative", filepath.Join(w.old.Home, "missing")} {
		if _, err := w.tryCopy(w.old, add(path)); !errors.Is(err, ErrBadFolder) {
			t.Errorf("add %q: %v", path, err)
		}
	}
	if _, err := w.tryCopy(w.old, only("secrets")); !errors.Is(err, ErrUnknownPlace) {
		t.Errorf("an unknown place: %v", err)
	}
}

func TestDisksThatCannotTakeACopy(t *testing.T) {
	w := newWorld(t)
	for name, change := range map[string]func(*Disk){
		"network": func(d *Disk) { d.Connection = ConnectionNetwork }, "cloud": func(d *Disk) { d.Connection = ConnectionCloud },
		"read only": func(d *Disk) { d.Writable = false }, "system": func(d *Disk) { d.system = true },
	} {
		disks := w.old.Disks
		w.old.Disks = func() ([]Disk, error) { d, err := disks(); change(&d[1]); return d, err }
		if _, err := w.tryCopy(w.old); !errors.Is(err, ErrDisk) {
			t.Errorf("%s: %v", name, err)
		}
		w.old.Disks = disks
	}
	if _, err := w.tryCopy(w.old, func(o *CopyOptions) { o.Disk = w.root }); !errors.Is(err, ErrNoDisk) {
		t.Errorf("no disk: %v", err)
	}
	if _, err := w.tryCopy(w.old, func(o *CopyOptions) { o.Disk = filepath.Join(w.root, "old") }); !errors.Is(err, ErrDisk) {
		t.Errorf("the disk of the home folder: %v", err)
	}
}

func TestAFolderWithoutAccessIsNotEmpty(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that the system does not let the test read")
	}
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	w.write(w.old, "Documents/closed/b.txt", "b")
	closed := filepath.Join(w.old.Home, "Documents", "closed")
	must(t, os.Chmod(closed, 0))
	defer os.Chmod(closed, 0o755)
	result := w.copy()
	wantReasons(t, "left out", result.LeftOut, map[string]int64{ReasonNotReadable: 1})
	if result.State != StateIncomplete {
		t.Errorf("state = %q", result.State)
	}
	scan, err := w.old.Scan(context.Background(), ScanOptions{})
	must(t, err)
	if documents := scan.Places[1]; documents.State != "incomplete" {
		t.Errorf("Documents = %+v", documents)
	}
}

func TestDateAndMarks(t *testing.T) {
	w := newWorld(t)
	path := w.write(w.old, "Documents/tool.sh", "program")
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	must(t, os.Chmod(path, 0o755))
	must(t, os.Chtimes(path, old, old))
	w.old.fromWeb = func(p string) bool { return p == path }
	var marked []string
	w.new.markWeb = func(p string) error { marked = append(marked, p); return nil }
	w.copy()
	w.restore()
	target := filepath.Join(w.new.Home, "Documents", "tool.sh")
	info, err := os.Stat(target)
	must(t, err)
	if !info.ModTime().Equal(old) {
		t.Errorf("date = %v", info.ModTime())
	}
	if runtime.GOOS != "windows" && info.Mode()&0o100 == 0 {
		t.Errorf("mode = %v", info.Mode())
	}
	if len(marked) != 1 || !strings.Contains(marked[0], incomingFolder) {
		t.Errorf("marked = %v, want the unfinished file before it has its name", marked)
	}
	if list, _ := os.ReadFile(filepath.Join(w.folder(), listName(1))); !bytes.Contains(list, []byte(`"internet":true`)) {
		t.Error("the list does not hold the mark")
	}
}

// A list that a pulled disk cut off at any byte costs one file at most.
func TestAListCutAtEachByte(t *testing.T) {
	w := newWorld(t)
	for i := range 4 {
		w.write(w.old, fmt.Sprintf("Documents/%d.txt", i), fmt.Sprint("text ", i))
	}
	w.old.readBack = func(path string) (io.ReadCloser, bool, error) { file, err := os.Open(path); return file, false, err }
	w.copy()
	path := filepath.Join(w.folder(), listName(1))
	whole, err := os.ReadFile(path)
	must(t, err)
	lines := bytes.SplitAfter(whole, []byte("\n"))
	last := len(bytes.Join(lines[:4], nil))
	end := last + len(lines[4])
	for cut := last; cut < end; cut++ {
		must(t, os.WriteFile(path, whole[:cut], 0o644))
		x, err := readCopy(context.Background(), w.folder(), nil)
		must(t, err)
		// The line break at the very end holds nothing.
		if want := map[bool]int{true: 4, false: 3}[cut == end-1]; len(x.files) != want || x.damaged > 1 || x.refused > 0 {
			t.Fatalf("cut at %d: %d files, %d damaged, %d refused", cut, len(x.files), x.damaged, x.refused)
		}
	}
	// One damaged line in the middle costs its own file, whatever byte it is.
	start := len(lines[0]) + len(lines[1])
	for at := start; at < start+len(lines[2])-1; at++ {
		damaged := slices.Clone(whole)
		damaged[at] ^= 0x15
		must(t, os.WriteFile(path, damaged, 0o644))
		x, err := readCopy(context.Background(), w.folder(), nil)
		must(t, err)
		if len(x.files) != 3 || x.damaged < 1 {
			t.Fatalf("byte %d: %d files, %d damaged", at, len(x.files), x.damaged)
		}
	}
}

func TestTheNumbersOfAPulledDisk(t *testing.T) {
	w := newWorld(t)
	for i := range 10 {
		w.write(w.old, fmt.Sprintf("Documents/%d.txt", i), fmt.Sprint(i))
	}
	for _, step := range []string{"copied", "listed"} {
		must(t, os.RemoveAll(w.disk))
		must(t, os.MkdirAll(w.disk, 0o755))
		seen := 0
		stop := checkpoint.Observe(func(s, _ string) {
			if s == step {
				if seen++; seen == 7 {
					panic(killed{})
				}
			}
		})
		func() {
			defer letGo()
			defer func() { _ = recover() }()
			_, _ = w.tryCopy(w.old)
		}()
		stop()
		result := w.restore(func(o *RestoreOptions) { o.DryRun = true })
		if result.Offered.Files != 6 || result.NotFinished != 1 || result.Chosen.Files != 10 {
			t.Errorf("%s: offered %d, not finished %d", step, result.Offered.Files, result.NotFinished)
		}
		wantReasons(t, step+": not copied", result.NotCopied, map[string]int64{ReasonNotReached: 3})
	}
}

// A person edited a copied file on the disk, and the original changed too.
func TestAnEditOnTheDiskStays(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "first")
	w.copy()
	edited := filepath.Join(w.folder(), filesFolder, "Documents", "a.txt")
	writeFile(t, edited, "EDITS")
	w.write(w.old, "Documents/a.txt", "newer")
	if result := w.copy(); result.State != StateComplete {
		t.Errorf("result = %+v", result)
	}
	if got, _ := os.ReadFile(edited); string(got) != "EDITS" {
		t.Errorf("the edited file holds %q", got)
	}
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "newer"})
}

func writeSetup(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	must(t, err)
	archive := zip.NewWriter(file)
	for name, content := range map[string]string{"manifest.jsonc": "{}", "metadata.json": `{"schemaVersion":"1.0","other":7}`} {
		out, err := archive.Create(name)
		must(t, err)
		_, err = out.Write([]byte(content))
		must(t, err)
	}
	must(t, archive.Close())
	must(t, file.Close())
}

func TestTheSetupBesideTheFiles(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "secret name")
	setup := filepath.Join(w.root, "Setup.endstate")
	writeSetup(t, setup)
	result := w.copy(func(o *CopyOptions) { o.Setup = setup })
	if result.Setup == nil || result.Setup.State != "saved" || result.State != StateComplete {
		t.Fatalf("setup = %+v", result.Setup)
	}
	// The given file has the record too: the online backup gets that one.
	given, _ := os.ReadFile(setup)
	beside, _ := os.ReadFile(result.Setup.Path)
	if !bytes.Equal(given, beside) {
		t.Error("the setup on the disk differs from the given one")
	}
	opened, err := zip.OpenReader(result.Setup.Path)
	must(t, err)
	defer opened.Close()
	entry, err := opened.Open("metadata.json")
	must(t, err)
	data, _ := io.ReadAll(entry)
	for _, want := range []string{`"other": 7`, `"disk": "Backup"`, `"folder": "Old laptop"`, `"files": 1`, result.RunID} {
		if !strings.Contains(string(data), want) {
			t.Errorf("metadata lack %s: %s", want, data)
		}
	}
	if strings.Contains(string(data), "a.txt") {
		t.Error("the setup names a file")
	}
	// A setup that cannot be saved does not stop the files.
	w.write(w.old, "Documents/b.txt", "b")
	writeFile(t, setup, "no setup")
	result = w.copy(func(o *CopyOptions) { o.Setup = setup })
	if result.Setup == nil || result.Setup.State != "failed" || result.Copied.Files != 1 || result.Checked.Files != 2 {
		t.Errorf("result = %+v, %+v", result, result.Setup)
	}
}

// readableSetups names each file on the disk that is a ZIP or has the name of a setup.
func readableSetups(t *testing.T, folder string) (found []string) {
	t.Helper()
	for name, content := range tree(t, folder) {
		if strings.HasPrefix(content, "PK\x03\x04") || strings.HasSuffix(name, ".endstate") {
			found = append(found, name)
		}
	}
	return found
}

// The disk after each step is what a run leaves that is killed there.
func TestTheRecordAloneLeavesNoSetupOnTheDisk(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	setup := filepath.Join(w.root, "Setup.endstate")
	writeSetup(t, setup)
	recordOnly := func(o *CopyOptions) { o.Setup, o.RecordOnly = setup, true }
	before, err := os.ReadFile(setup)
	must(t, err)
	if plan := w.copy(recordOnly, dry); plan.Setup == nil || plan.Setup.State != StatePlanned {
		t.Errorf("plan = %+v", plan.Setup)
	}
	if after, _ := os.ReadFile(setup); !bytes.Equal(before, after) {
		t.Error("a dry run changed the setup")
	}

	var steps []string
	stop := checkpoint.Observe(func(step, _ string) {
		steps = append(steps, step)
		if found := readableSetups(t, w.disk); len(found) != 0 {
			t.Errorf("after %s the disk holds %v", step, found)
		}
	})
	result := w.copy(recordOnly)
	stop()
	if result.State != StateComplete || result.Setup == nil || result.Setup.State != "recorded" || result.Setup.Path != "" {
		t.Fatalf("result = %+v, %+v", result, result.Setup)
	}
	recorded, first := slices.Index(steps, "setup-recorded"), slices.Index(steps, "copy-started")
	if recorded < 0 || first < recorded {
		t.Errorf("the record comes at %d and the first file at %d: %v", recorded, first, steps)
	}
	if found := readableSetups(t, w.disk); len(found) != 0 {
		t.Errorf("the disk holds %v", found)
	}
	opened, err := zip.OpenReader(setup)
	must(t, err)
	defer opened.Close()
	entry, err := opened.Open("metadata.json")
	must(t, err)
	if data, _ := io.ReadAll(entry); !strings.Contains(string(data), result.RunID) || !strings.Contains(string(data), `"other": 7`) {
		t.Errorf("metadata = %s", data)
	}
}

// A setup that cannot take the record stops no file, and says nothing about the disk.
func TestARecordThatCannotBeWritten(t *testing.T) {
	for name, content := range map[string]string{"missing": "", "no setup": "no setup"} {
		w := newWorld(t)
		w.write(w.old, "Documents/a.txt", "a")
		setup := filepath.Join(w.root, "Setup.endstate")
		if content != "" {
			writeFile(t, setup, content)
		}
		result := w.copy(func(o *CopyOptions) { o.Setup, o.RecordOnly = setup, true })
		if result.State != StateComplete || result.Setup == nil || result.Setup.State != "failed" || !slices.Equal(result.Warnings, []string{"setup_not_saved"}) {
			t.Errorf("%s: %+v, %+v", name, result, result.Setup)
		}
	}
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	setup := filepath.Join(w.root, "Setup.endstate")
	writeSetup(t, setup)
	stop := checkpoint.FlushInstead(func(path string, _ bool) error {
		if filepath.Dir(path) == w.root {
			return &os.PathError{Op: "sync", Path: path, Err: errors.New("broken")}
		}
		return nil
	})
	result := w.copy(func(o *CopyOptions) { o.Setup, o.RecordOnly = setup, true })
	stop()
	if result.State != StateComplete || result.Setup == nil || result.Setup.State != "failed" || !slices.Equal(result.Warnings, []string{"setup_not_saved"}) {
		t.Errorf("a flush that failed: %+v, %+v", result, result.Setup)
	}
}

// Such a setup would be readable on the disk, whatever the run does with it.
func TestASetupThatWouldComeToTheDisk(t *testing.T) {
	w := newWorld(t)
	w.write(w.old, "Documents/a.txt", "a")
	documents := w.old.Home + string(filepath.Separator) + "Documents"
	must(t, os.MkdirAll(filepath.Join(documents, "sub"), 0o755))
	must(t, os.MkdirAll(filepath.Join(w.old.Home, "Pictures"), 0o755))
	extra := filepath.Join(w.root, "old", "home", "Extra")
	must(t, os.MkdirAll(extra, 0o755))
	refused := map[string]string{
		"in Documents":           filepath.Join(documents, "sub", "Setup.endstate"),
		"in an added folder":     filepath.Join(extra, "Setup.endstate"),
		"at the top of the disk": filepath.Join(w.disk, "Setup.endstate"),
	}
	link := filepath.Join(w.root, "link")
	if err := os.Symlink(documents, link); err == nil { // not every Windows lets a person make one
		refused["by another way"] = filepath.Join(link, "Setup.endstate")
	}
	for name, setup := range refused {
		writeSetup(t, setup)
		onDisk, onComputer := tree(t, w.disk), tree(t, w.old.Home)
		for _, options := range [][]func(*CopyOptions){{}, {dry}} {
			options = append(options, add(extra), func(o *CopyOptions) { o.Setup, o.RecordOnly = setup, true })
			if result, err := w.tryCopy(w.old, options...); !errors.Is(err, ErrSetupPlace) || result != nil {
				t.Errorf("%s: %+v, %v", name, result, err)
			}
		}
		sameTree(t, name+", the disk", tree(t, w.disk), onDisk)
		sameTree(t, name+", the computer", tree(t, w.old.Home), onComputer)
		must(t, os.Remove(setup))
	}
	// A folder that this run does not copy is no obstacle.
	setup := filepath.Join(w.old.Home, "Pictures", "Setup.endstate")
	writeSetup(t, setup)
	if result := w.copy(only("documents"), func(o *CopyOptions) { o.Setup, o.RecordOnly = setup, true }); result.Setup == nil || result.Setup.State != "recorded" {
		t.Errorf("in Pictures: %+v", result.Setup)
	}
}
