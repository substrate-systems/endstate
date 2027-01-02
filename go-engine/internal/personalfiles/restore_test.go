// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

func sumOf(content string) [32]byte { return sha256.Sum256([]byte(content)) }

func (w *world) copied(files map[string]string) {
	w.t.Helper()
	for path, content := range files {
		w.write(w.old, path, content)
	}
	if result := w.copy(); result.State != StateComplete {
		w.t.Fatalf("copy = %+v", result)
	}
}

func TestBothLettersStay(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/Letter.docx": "old", "Documents/same.txt": "same"})
	w.write(w.new, "Documents/Letter.docx", "new")
	w.write(w.new, "Documents/same.txt", "same")
	want := map[string]string{"Documents/Letter.docx": "new", "Documents/Letter (old computer).docx": "old", "Documents/same.txt": "same"}
	first := w.restore()
	if first.BothKept.Files != 1 || first.AlreadyHere.Files != 1 || first.Brought.Files != 1 || first.State != StateComplete {
		t.Errorf("result = %+v", first)
	}
	sameTree(t, "the new computer", tree(t, w.new.Home), want)
	if second := w.restore(); second.Brought.Files != 0 || second.AlreadyHere.Files != 2 {
		t.Errorf("a second run = %+v", second)
	}
	sameTree(t, "the new computer after a second run", tree(t, w.new.Home), want)
	// And a third version gets a number.
	w.write(w.old, "Documents/Letter.docx", "older still")
	w.copy()
	w.restore()
	want["Documents/Letter (old computer 2).docx"] = "older still"
	sameTree(t, "the new computer with a third letter", tree(t, w.new.Home), want)
}

// Another program makes the name in the last moment.
func TestANameThatAppearsInTheLastMoment(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "old"})
	stop := checkpoint.Observe(func(step, path string) {
		if step == "planned" && filepath.Base(path) == "a.txt" {
			writeFile(t, path, "of another program")
		}
	})
	defer stop()
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/a.txt": "of another program", "Documents/a (old computer).txt": "old"})
	stop()
	w.undo()
	if got := tree(t, w.new.Home)["Documents/a.txt"]; got != "of another program" {
		t.Errorf("after undo: %q", got)
	}
}

func TestAStopAtEachStepOfARestore(t *testing.T) {
	for n := 1; ; n++ {
		w := newWorld(t)
		w.copied(map[string]string{"Videos/Film.mp4": "film", "Documents/sub/a.txt": "a", "Documents/Letter.docx": "old"})
		w.write(w.new, "Documents/Letter.docx", "new")
		step, _ := killAt(n, func() { _, _ = w.tryRestore() })
		if step == "" {
			if n < 15 {
				t.Fatalf("only %d steps", n)
			}
			return
		}
		want := map[string]string{"Videos/Film.mp4": "film", "Documents/sub/a.txt": "a", "Documents/Letter.docx": "new", "Documents/Letter (old computer).docx": "old"}
		for path, content := range tree(t, w.new.Home) {
			if !strings.Contains(path, incomingFolder) && want[path] != content {
				t.Errorf("%s: %s holds %q", step, path, content)
			}
		}
		if result := w.restore(); result.State != StateComplete {
			t.Errorf("%s: the next run: %+v", step, result)
		}
		sameTree(t, step+": the new computer", tree(t, w.new.Home), want)
		// One step takes back what both runs brought.
		if step != "restore-finished" {
			w.undo()
		} else if _, err := w.new.Undo(context.Background(), UndoOptions{}); err != nil {
			t.Error(err)
		}
		left := tree(t, w.new.Home)
		if len(left) != 4 || left["Documents/Letter.docx"] != "new" || len(keysWith(left, takenBack)) != 3 {
			t.Errorf("%s: after undo: %v", step, left)
		}
	}
}

func TestSpaceOnTheNewComputer(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Videos/a.mp4": strings.Repeat("a", 1000), "Videos/b.mp4": strings.Repeat("b", 1000)})
	w.free = reserve + 1999
	result, err := w.tryRestore()
	var stopped *stopError
	if !errors.As(err, &stopped) || result.Stopped != StopNoRoom || len(result.Space) != 1 || result.Space[0].MissingBytes != 1 || len(tree(t, w.new.Home)) != 0 {
		t.Errorf("result = %+v, %v", result, err)
	}
	// What an earlier run brought counts no more.
	w.write(w.new, "Videos/a.mp4", strings.Repeat("a", 1000))
	w.free = reserve + 1000
	if result := w.restore(); result.State != StateComplete || result.Brought.Files != 1 {
		t.Errorf("result = %+v", result)
	}
}

func TestADamagedFileDoesNotArrive(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "aaaa", "Documents/b.txt": "bbbb"})
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Documents", "a.txt"), "aaXa")
	must(t, os.Remove(filepath.Join(w.folder(), filesFolder, "Documents", "b.txt")))
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonCheckFailed: 1, ReasonMissing: 1})
	if result.State != StateIncomplete || len(tree(t, w.new.Home)) != 0 {
		t.Errorf("result = %+v: %v", result, tree(t, w.new.Home))
	}
}

func TestAnOlderVersionArrivesAndIsNamed(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/Letter.docx": "first", "Documents/z.txt": "z"})
	w.write(w.old, "Documents/Letter.docx", "second version")
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "listed" {
			panic(killed{})
		}
	})
	func() {
		defer letGo()
		defer func() { _ = recover() }()
		_, _ = w.tryCopy(w.old)
	}()
	stop()
	for range 2 { // the second time it is here already
		result := w.restore()
		if result.OlderVersions.Files != 1 || result.State != StateIncomplete {
			t.Errorf("result = %+v", result)
		}
		sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Documents/Letter.docx": "first", "Documents/z.txt": "z"})
	}
}

// attack writes a copy with one entry as a stranger could.
func (w *world) attack(path, stored, content string) *RestoreResult {
	w.t.Helper()
	must(w.t, os.RemoveAll(w.folder()))
	writeFile(w.t, filepath.Join(w.folder(), filesFolder, "Documents", "f"), content)
	return w.bringEntry(path, stored, content)
}

// attackWithFile is attack with the file under the name that the entry says.
func (w *world) attackWithFile(path, stored, content string) *RestoreResult {
	w.t.Helper()
	must(w.t, os.RemoveAll(w.folder()))
	writeFile(w.t, filepath.Join(w.folder(), filesFolder, stored), content)
	return w.bringEntry(path, stored, content)
}

func (w *world) bringEntry(path, stored, content string) *RestoreResult {
	w.t.Helper()
	folder := w.folder()
	list, err := openLines(filepath.Join(folder, listName(1)), os.O_CREATE)
	must(w.t, err)
	defer list.file.Close()
	must(w.t, list.add(record{Type: "list", Format: listFormat, Version: 1, Run: strings.Repeat("e", 32), Computer: "../../evil", System: "linux", Chosen: &Count{Files: 1}}))
	v := version{stored: stored, size: int64(len(content)), modified: testTime, sha256: sumOf(content)}
	must(w.t, list.add(v.record(path, resultCopied)))
	result, err := w.tryRestore()
	must(w.t, err)
	return result
}

func TestAHostileDiskStaysInItsFolders(t *testing.T) {
	w := newWorld(t)
	w.new = w.computer("place/of/new", "New laptop", "Anna")
	for _, path := range []string{"../../example", "Documents/../../example", "/etc/example", "Documents//x", "Documents/.", "Documents", "Elsewhere/x", "Other folders/x",
		"Other folders/../x", "Documents/" + incomingFolder + "/x", "Documents/a\x00b", "Documents/.ENDSTATE-write-x", "", ".", "Documents/" + strings.Repeat("d/", 600) + "x"} {
		result := w.attack(path, "Documents/f", "evil")
		if result.Brought.Files != 0 || result.NotBrought == nil || len(tree(t, filepath.Join(w.root, "place"))) != len(tree(t, w.new.StateDir)) {
			t.Errorf("path %q: %+v, %v", path, result, tree(t, filepath.Join(w.root, "place")))
		}
	}
	for _, stored := range []string{"../../../../old/home/x", "/etc/passwd", "Documents/../x", "Documents/CON", "Documents/f.", "Documents/f:x", `Documents\f`, "Documents"} {
		if result := w.attack("Documents/x", stored, "evil"); result.Brought.Files != 0 {
			t.Errorf("stored %q: %+v", stored, result)
		}
	}
	if runtime.GOOS != "windows" { // Windows cannot even hold these
		for _, name := range []string{"CON", "f:x", "f.", `a\b`} {
			before := w.attack("Documents/x", "Documents/f", "evil")
			if before.AlreadyHere.Files+before.Brought.Files != 1 {
				t.Fatalf("a good entry: %+v", before)
			}
			must(t, os.Remove(filepath.Join(w.new.Home, "Documents", "x")))
			if result := w.attackWithFile("Documents/x", "Documents/"+name, "evil"); result.Brought.Files != 0 || reasons(result.NotBrought)[ReasonUnsafe] != 1 {
				t.Errorf("stored %q, which is there: %+v", name, result)
			}
		}
	}
	// The name of the computer is a text of the disk too.
	result := w.attack("Other folders/x/f", "Documents/x/f", "evil")
	_ = result
	for path := range tree(t, w.root) {
		if strings.Contains(path, "..") && !strings.HasPrefix(path, "place/of/new/home/From ") {
			t.Errorf("made %q", path)
		}
	}
}

func TestTheNameOfTheComputerIsNoWayOut(t *testing.T) {
	w := newWorld(t)
	writeFile(t, filepath.Join(w.folder(), filesFolder, "Other folders", "x", "f"), "good")
	list, err := openLines(filepath.Join(w.folder(), listName(1)), os.O_CREATE)
	must(t, err)
	must(t, list.add(record{Type: "list", Format: listFormat, Version: 1, Run: strings.Repeat("e", 32), Computer: "../../../evil", Chosen: &Count{Files: 1}}))
	must(t, list.add(version{stored: "Other folders/x/f", size: 4, modified: testTime, sha256: sumOf("good")}.record("Other folders/x/f", resultCopied)))
	must(t, list.file.Close())
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"From .._.._.._evil/Other folders/x/f": "good"})
}

func TestALinkOnTheNewComputerIsNoWay(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/work/a.txt": "a", "Documents/b.txt": "b"})
	elsewhere := filepath.Join(w.root, "elsewhere")
	must(t, os.MkdirAll(elsewhere, 0o755))
	link(t, elsewhere, filepath.Join(w.new.Home, "Documents", "work"))
	link(t, filepath.Join(elsewhere, "b"), filepath.Join(w.new.Home, "Documents", "b.txt"))
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonThroughLink: 1})
	if got := tree(t, elsewhere); len(got) != 0 {
		t.Errorf("through the link: %v", got)
	}
	if got := tree(t, w.new.Home)["Documents/b (old computer).txt"]; got != "b" {
		t.Errorf("b.txt = %q", got)
	}
}

func TestALinkOnTheDiskIsNotRead(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "secret", "Documents/sub/b.txt": "secret"})
	secret := filepath.Join(w.root, "secret")
	writeFile(t, filepath.Join(secret, "b.txt"), "secret")
	files := filepath.Join(w.folder(), filesFolder, "Documents")
	must(t, os.Remove(filepath.Join(files, "a.txt")))
	must(t, os.RemoveAll(filepath.Join(files, "sub")))
	link(t, filepath.Join(secret, "b.txt"), filepath.Join(files, "a.txt"))
	link(t, secret, filepath.Join(files, "sub"))
	if result := w.restore(); result.Brought.Files != 0 {
		t.Errorf("result = %+v", result)
	}
	// And a whole copy that is a link is none.
	must(t, os.Rename(w.folder(), w.folder()+" real"))
	link(t, w.folder()+" real", w.folder())
	if _, err := w.tryRestore(); !errors.Is(err, ErrNoCopy) {
		t.Errorf("a copy that is a link: %v", err)
	}
}

func TestCloudFolders(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Pictures/b.jpg": "b"})
	documents := filepath.Join(w.new.Home, "Documents")
	w.new.Clouds = []CloudFolder{{Service: "OneDrive", Path: documents}}
	result := w.restore(func(o *RestoreOptions) { o.DryRun = true })
	at := slices.IndexFunc(result.Destinations, func(d Destination) bool { return d.ID == "documents" })
	if at < 0 || result.Destinations[at].CloudService != "OneDrive" || result.Destinations[at].OfferedInstead != documents || result.Destinations[at].Bytes != 1 {
		t.Errorf("destinations = %+v", result.Destinations)
	}
	w.restore()
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"From Old laptop/Documents/a.txt": "a", "Pictures/b.jpg": "b"})
	w.undo()
	w.restore(func(o *RestoreOptions) { o.Target = TargetSameFolders })
	if got := tree(t, w.new.Home); got["Documents/a.txt"] != "a" {
		t.Errorf("in the cloud folder: %v", got)
	}
	w.undo()
	w.restore(func(o *RestoreOptions) { o.Target = TargetOwnFolder })
	if got := tree(t, w.new.Home); got["From Old laptop/Pictures/b.jpg"] != "b" {
		t.Errorf("in the own folder: %v", got)
	}
	if _, err := w.tryRestore(func(o *RestoreOptions) { o.Target = "else" }); !errors.Is(err, ErrTarget) {
		t.Errorf("err = %v", err)
	}
}

func TestACloudDriveIsNoDestination(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a"})
	drive := filepath.Join(w.root, "drive")
	must(t, os.MkdirAll(drive, 0o755))
	w.new.Places[1].Path = filepath.Join(drive, "Documents")
	disks := w.new.Disks
	w.new.Disks = func() ([]Disk, error) {
		d, err := disks()
		return append(d, Disk{Name: "Drive", Path: drive, Connection: ConnectionCloud, FreeBytes: 1 << 50, Writable: true}), err
	}
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonDestination: 1})
	if got := tree(t, drive); len(got) > 0 {
		t.Errorf("on the drive: %v", got)
	}
}

func TestAFileThatIsOnlyInTheCloudIsNotCompared(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Pictures/Photo.jpg": "photo"})
	there := w.write(w.new, "Pictures/Photo.jpg", "?????")
	w.new.cloudy = func(path string, _ os.FileInfo) bool { return path == there }
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonNotCompared: 1})
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{"Pictures/Photo.jpg": "?????"})
}

func TestWhatWindowsStartsByItselfStays(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/WindowsPowerShell/profile.ps1": "x", "Documents/PowerShell/profile.ps1": "x", "Documents/other/profile.ps1": "x"})
	w.new.System = "windows"
	result := w.restore()
	wantReasons(t, "not brought", result.NotBrought, map[string]int64{ReasonStartsItself: 2})
}

func TestUndoKeepsWhatThePersonChanged(t *testing.T) {
	w := newWorld(t)
	files := map[string]string{"Pictures/2019/a.jpg": "2019", "Pictures/2020/a.jpg": "2020"}
	for i := range 10 {
		files[fmt.Sprintf("Documents/%d.txt", i)] = fmt.Sprint("text ", i)
	}
	w.copied(files)
	w.restore()
	edited := w.write(w.new, "Documents/3.txt", "text X") // the same size
	must(t, os.Remove(filepath.Join(w.new.Home, "Documents", "4.txt")))
	w.write(w.new, "Documents/own.txt", "own")
	plan, err := w.new.Undo(context.Background(), UndoOptions{DryRun: true})
	must(t, err)
	if plan.Taken.Files != 10 || plan.State != StatePlanned || len(keysWith(tree(t, w.new.Home), takenBack)) != 0 {
		t.Errorf("plan = %+v", plan)
	}
	result := w.undo()
	if result.Taken.Files != 10 || result.Kept != 2 || result.State != StateIncomplete || len(result.Folders) != 1 {
		t.Errorf("result = %+v", result)
	}
	got := tree(t, w.new.Home)
	if got["Documents/3.txt"] != "text X" || got["Documents/own.txt"] != "own" {
		t.Errorf("files of the person: %v", got)
	}
	folder := filepath.Base(result.Folders[0])
	if got[folder+"/Pictures/2019/a.jpg"] != "2019" || got[folder+"/Pictures/2020/a.jpg"] != "2020" {
		t.Errorf("taken back: %v", got)
	}
	for _, kept := range result.KeptFiles {
		if kept.Path == edited && kept.Reason != keptChanged {
			t.Errorf("kept = %+v", kept)
		}
	}
	if _, err := w.new.Undo(context.Background(), UndoOptions{}); !errors.Is(err, ErrNoRestore) {
		t.Errorf("a second undo: %v", err)
	}
	if _, err := w.new.Undo(context.Background(), UndoOptions{RunID: result.RunID}); !errors.Is(err, ErrWasUndone) {
		t.Errorf("a second undo of the same run: %v", err)
	}
}

// The undo needs only the new computer. Nobody has to look for the disk again.
func TestUndoWithoutTheDisk(t *testing.T) {
	w := newWorld(t)
	w.write(w.new, "Documents/a.txt", "was here")
	w.copied(map[string]string{"Documents/a.txt": "old", "Pictures/b.jpg": "b"})
	w.restore()
	must(t, os.RemoveAll(w.disk))
	result := w.undo()
	if result.State != StateComplete || result.Taken.Files != 2 || len(result.Folders) != 1 {
		t.Fatalf("undo = %+v", result)
	}
	folder := filepath.Base(result.Folders[0])
	sameTree(t, "the new computer", tree(t, w.new.Home), map[string]string{
		"Documents/a.txt": "was here", folder + "/Documents/a (old computer).txt": "old", folder + "/Pictures/b.jpg": "b"})
}

func TestAStopAtEachStepOfAnUndo(t *testing.T) {
	for n := 1; ; n++ {
		w := newWorld(t)
		w.copied(map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b", "Pictures/c.jpg": "c"})
		w.restore()
		step, _ := killAt(n, func() { _, _ = w.new.Undo(context.Background(), UndoOptions{}) })
		if step == "" {
			return
		}
		if step == "undone" {
			continue // and nothing is left for another one
		}
		if result := w.undo(); result.Taken.Files != 3 || result.Kept != 0 {
			t.Errorf("%s: %+v", step, result)
		}
		if left := tree(t, w.new.Home); len(left) != 3 || len(keysWith(left, takenBack+" 2026-03-04/")) != 3 {
			t.Errorf("%s: %v", step, left)
		}
	}
}

// The person saves a file in the moment between the comparison and the move.
func TestUndoAndASaveInTheLastMoment(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a"})
	w.restore()
	stop := checkpoint.Observe(func(step, path string) {
		if step == "undo-compared" {
			writeFile(t, path, "saved now")
		}
	})
	defer stop()
	result := w.undo()
	if got := tree(t, w.new.Home)["Documents/a.txt"]; got != "saved now" || result.Kept != 1 {
		t.Errorf("a.txt = %q, %+v", got, result)
	}
}

// FAT32 and exFAT under Windows give a file that moves a new identity. Its content says that it is
// still the same.
func TestUndoWhereAMovedFileHasANewIdentity(t *testing.T) {
	for _, test := range []struct {
		name  string
		saved string // what the file holds after the move, if not the same
		stop  bool
		want  string
		taken int64
	}{
		{name: "the same", want: StateComplete, taken: 1},
		{name: "saved", saved: "b", want: StateIncomplete},
		{name: "stopped", stop: true, want: StateStopped},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			w.copied(map[string]string{"Documents/a.txt": "a"})
			w.restore()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			moves := 0
			w.new.rename = func(from, to string) error {
				if err := durable.RenameNoReplace(from, to); err != nil {
					return err
				}
				if moves++; moves > 1 {
					return nil
				}
				info, err := os.Lstat(to)
				if err != nil {
					return err
				}
				data := test.saved
				if data == "" {
					data = "a"
				}
				writeFile(t, to+".new", data)
				if err := os.Chtimes(to+".new", info.ModTime(), info.ModTime()); err != nil {
					return err
				}
				if test.stop {
					cancel()
				}
				return os.Rename(to+".new", to)
			}
			result, err := w.new.Undo(ctx, UndoOptions{})
			if (err != nil) != test.stop || result.State != test.want || result.Taken.Files != test.taken {
				t.Errorf("%v, %+v", err, result)
			}
			if _, there := tree(t, w.new.Home)["Documents/a.txt"]; there != (test.taken == 0) {
				t.Errorf("a.txt in its old place: %v", there)
			}
			w.new.rename = nil
			if test.stop {
				if result := w.undo(); result.State != StateComplete || result.Taken.Files != 1 {
					t.Errorf("the next undo: %+v", result)
				}
			}
		})
	}
}

func TestALongPath(t *testing.T) {
	w := newWorld(t)
	path := "Documents/" + strings.Repeat("a long folder name/", 20) + strings.Repeat("Ж", 100) + ".txt"
	w.copied(map[string]string{path: "far down"})
	w.restore()
	if got := tree(t, w.new.Home)[path]; got != "far down" {
		t.Errorf("%q", got)
	}
	if result := w.undo(); result.Taken.Files != 1 {
		t.Errorf("result = %+v", result)
	}
}

// A file that the person put there after a stop is not a file of the run, also when it holds
// the same.
func TestAFileOfThePersonAfterAStop(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b"})
	stop := checkpoint.Observe(func(step, path string) {
		if step == "planned" && filepath.Base(path) == "b.txt" {
			panic(killed{step})
		}
	})
	func() {
		defer letGo()
		defer func() { _ = recover() }()
		_, _ = w.tryRestore()
	}()
	stop()
	w.write(w.new, "Documents/b.txt", "b")
	w.restore()
	if result := w.undo(); result.Taken.Files != 1 {
		t.Errorf("result = %+v", result)
	}
	if got := tree(t, w.new.Home)["Documents/b.txt"]; got != "b" {
		t.Errorf("undo took the file of the person")
	}
}

func TestAStopByThePersonWhileBringing(t *testing.T) {
	w := newWorld(t)
	w.copied(map[string]string{"Documents/a.txt": "a", "Documents/b.txt": "b", "Documents/c.txt": "c"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := checkpoint.Observe(func(step, _ string) {
		if step == "placed" {
			cancel()
		}
	})
	result, err := w.new.Restore(ctx, RestoreOptions{From: w.folder()})
	stop()
	var stopped *stopError
	if !errors.As(err, &stopped) || result.State != StateStopped || result.Stopped != StopCancelled || result.Brought.Files != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if next := w.restore(); next.State != StateComplete || next.RunID != result.RunID || next.Brought.Files != 2 {
		t.Errorf("the next run = %+v", next)
	}
	if back := w.undo(); back.Taken.Files != 3 {
		t.Errorf("undo = %+v", back)
	}
}
