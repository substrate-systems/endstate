// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
)

// running is a computer on which these programs run. It does not say the folder of a name without one.
func running(files ...string) Programs {
	return Programs{
		List: func() (list []proclist.Process, err error) {
			for at, file := range files {
				list = append(list, proclist.Process{ID: at + 1, Name: filepath.Base(file)})
			}
			return list, nil
		},
		File: func(id int) string {
			if file := files[id-1]; file != filepath.Base(file) {
				return file
			}
			return ""
		},
	}
}

// withTool is a computer on which the run run-1 installed the app.
func withTool(t *testing.T) *box {
	t.Helper()
	b := newBox(t)
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *box) away(number string) string {
	return filepath.Join(b.computer.root, removedFolder, "Example Tool-"+number)
}

// below gives what files gives, with the names below the folder.
func (b *box) below(folder string) map[string]string {
	found := map[string]string{}
	for path, content := range b.files(folder) {
		found[strings.TrimPrefix(path, folder)] = content
	}
	return found
}

// Windows can name the folder for the programs in another way after a removal. The folder with the files of the
// person is then in the answer, or nobody finds it again. The same holds for the entry that a stop left.
func TestARemovedAppWithAnotherPlaceNamesWhatIsLeft(t *testing.T) {
	b := withTool(t)
	i := b.installed()[0]
	before := filepath.Join(filepath.Dir(b.computer.root), "Before")
	i.Step, i.Files, i.Place = StepRemoved, nil, filepath.Join(before, filepath.Base(i.Place))
	b.computer.record = Record{Version: 1, Installations: []Installation{i}}
	b.save()
	look := func() App {
		apps, err := Look(b.computer.root, b.state).Apps()
		if err != nil || len(apps) != 1 {
			t.Fatalf("%+v, %v", apps, err)
		}
		return apps[0]
	}
	folder, entry := Shown(filepath.Join(before, removedFolder, "Example Tool-1")), Shown(b.entry())
	if app := look(); app.Status != StepRemoved || app.Folder != "" || !contains(app.Message, []string{folder, entry}) {
		t.Errorf("with its entry: %+v", app)
	}
	if err := os.Remove(b.entry()); err != nil {
		t.Fatal(err)
	}
	if app := look(); !strings.Contains(app.Message, folder) || strings.Contains(app.Message, entry) {
		t.Errorf("without an entry: %+v", app)
	}
}

func TestARemovalMovesEverythingAndDeletesNothing(t *testing.T) {
	b := withTool(t)
	b.write(filepath.Join(b.place(), "read me.txt"), "my notes")
	b.write(filepath.Join(b.place(), "tool", "saves", "mine.dat"), "mine")
	before, entry := b.below(b.place()), identityOf(t, b.entry())
	_, size := contents(b.startMenu)
	size += int64(len(good[1].text) + len("help") + len("my notes") + len("mine"))

	app, err := b.Remove(1, running(filepath.Join(b.startMenu, "Tool.exe")), false)
	if err != nil {
		t.Fatal(err)
	}
	if app.Status != StepRemoved || app.Folder != b.away("1") || !contains(app.Message, []string{Shown(b.away("1")), "files of yours", "MB"}) {
		t.Errorf("the answer: %+v", app)
	}
	if app.Size != size {
		t.Errorf("the size is %d, want %d", app.Size, size)
	}
	after := b.below(b.away("1"))
	if !entry.isAt(filepath.Join(b.away("1"), "Example Tool.lnk")) {
		t.Error("the entry of the start menu is not with the app")
	}
	delete(after, string(filepath.Separator)+"Example Tool.lnk")
	if !maps.Equal(before, after) {
		t.Errorf("the folder had %v, and has %v", slices.Collect(maps.Keys(before)), slices.Collect(maps.Keys(after)))
	}
	if left := b.files(b.place(), b.startMenu); len(left) != 1 {
		t.Errorf("this stays behind: %v", slices.Collect(maps.Keys(left)))
	}

	if row := b.row(tool); row.State != manifest.LinkCanInstall {
		t.Errorf("after the removal: %s, %s", row.State, row.Message)
	}
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Fatalf("it cannot be installed again: %v", err)
	}
	if _, err := b.Remove(2, running(), false); err != nil || len(b.files(b.away("1"))) < len(before) || len(b.files(b.away("2"))) == 0 {
		t.Errorf("the second removal: %v", err)
	}
}

// A refused removal leaves the app, its entry and the record as they were.
func TestARemovalThatMustNotBeChangesNothing(t *testing.T) {
	program := func(b *box) string { return filepath.Join(b.place(), "tool", "Tool.exe") }
	for name, test := range map[string]struct {
		number   int
		change   func(b *box)
		programs func(b *box) Programs
		want     string
	}{
		"another number": {number: 7, want: ReasonNoSuchNumber},
		"its program runs": {programs: func(b *box) Programs {
			return running(filepath.Join(b.startMenu, "Tool.exe"), program(b))
		}, want: ReasonRuns},
		"a program that came later runs": {change: func(b *box) {
			b.write(filepath.Join(b.place(), "Helper.exe"), "of the app")
		}, programs: func(b *box) Programs { return running(filepath.Join(b.place(), "Helper.exe")) }, want: ReasonRuns},
		"Windows does not say where Tool.exe runs": {programs: func(b *box) Programs { return running("TOOL.EXE") }, want: ReasonCannotTell},
		"Windows does not list the programs": {programs: func(b *box) Programs {
			return Programs{List: func() ([]proclist.Process, error) { return nil, errors.New("no") }}
		}, want: ReasonCannotTell},
		"the person unpacked it there again": {change: func(b *box) {
			own := filepath.Join(filepath.Dir(b.computer.root), "own")
			if err := errors.Join(os.Rename(b.place(), own), os.CopyFS(b.place(), os.DirFS(own))); err != nil {
				b.t.Fatal(err)
			}
		}, want: ReasonFolderGone},
		"something has the new place already": {change: func(b *box) { b.write(filepath.Join(b.away("1"), "mine.txt"), "mine") }, want: ReasonNotMoved},
		"no folder can be made":               {change: func(b *box) { b.write(filepath.Join(b.computer.root, removedFolder), "mine") }, want: ReasonNotMoved},
		"a record that nobody can read":       {change: func(b *box) { b.write(RecordPath(b.state), "{") }, want: ReasonRecord},
	} {
		b := withTool(t)
		if test.change != nil {
			test.change(b)
		}
		programs := running()
		if test.programs != nil {
			programs = test.programs(b)
		}
		record := func() string { data, _ := os.ReadFile(RecordPath(b.state)); return string(data) }
		// A new file with the same content comes into the place of the record.
		before, recorded := b.files(b.computer.root, b.startMenu), record()
		app, err := b.Remove(max(test.number, 1), programs, false)
		if reasonOf(err) != test.want {
			t.Errorf("%s: %+v, %v", name, app, err)
		} else if strings.Contains(err.Error(), "..") {
			t.Errorf("%s: two full stops in %q", name, err)
		}
		if other := changed(before, b.files(b.computer.root, b.startMenu)); len(other) != 0 || record() != recorded {
			t.Errorf("%s: something changed: %q", name, other)
		}
		if test.want == ReasonCannotTell {
			if _, err := b.Remove(1, programs, true); err != nil || b.installed()[0].Step != StepRemoved {
				t.Errorf("%s, and the person says that it does not run: %v", name, err)
			}
		}
	}
}

// The engine can be killed at every moment of a removal, too.
func TestAStopAtEachStepOfARemovalIsFinishedByTheNextCommand(t *testing.T) {
	b := withTool(t)
	steps := stopAt(t, "", 0, func() {
		if _, err := b.Remove(1, running(), false); err != nil {
			t.Fatal(err)
		}
	})
	var names []string
	for _, s := range steps {
		names = append(names, s.step)
	}
	moved := slices.Index(names, "link taken away")
	for _, want := range []string{"link removing", "link taken away", "link removed", "link entry removed"} {
		if !slices.Contains(names, want) {
			t.Fatalf("a removal has no step %q: %v", want, names)
		}
	}
	for n, step := range names {
		step = fmt.Sprintf("%d, %s", n+1, step)
		b := withTool(t)
		b.write(filepath.Join(b.place(), "mine.txt"), "mine")
		app := b.below(b.place())
		stopAt(t, "", n+1, func() { _, _ = b.Remove(1, running(), false) })

		before, i := b.files(), b.installed()[0]
		// Nothing is open before the first note in the record, and after the last one.
		open := i.Step == StepRemoving || i.Entry.Identity != (Identity{}) && i.Step == StepRemoved
		said := Look(b.computer.root, b.state).Unfinished()
		if open != (len(said) == 1) || open && !strings.Contains(said[0], "Example Tool") || !open && 0 < n && n < len(names)-1 {
			t.Errorf("%s: a look says %q", step, said)
		}
		if row := b.row(tool); (i.Step == StepInstalled) != (row.State == manifest.LinkPresent) {
			t.Errorf("%s: the row says %s", step, row.State)
		}
		if !maps.Equal(before, b.files()) {
			t.Errorf("%s: a look changed the computer", step)
		}

		if told := b.recover(); open != (len(told) == 1) || open && !strings.Contains(told[0], `The removal of "Example Tool" was stopped`) {
			t.Errorf("%s: the next command says %q", step, told)
		}
		if again := b.recover(); again != nil {
			t.Errorf("%s: the second one still has something to do: %q", step, again)
		}
		folder := b.away("1")
		if i = b.installed()[0]; n < moved {
			folder = b.place()
			if i.Step != StepInstalled || i.Entry.State != EntryMade || !i.Entry.Identity.isAt(b.entry()) || len(i.Files) == 0 {
				t.Errorf("%s: the record says %s, %+v", step, i.Step, i.Entry)
			}
		} else if left := b.files(b.startMenu); i.Step != StepRemoved || i.Entry != (Entry{State: EntryNone}) || len(left) != 1 {
			t.Errorf("%s: the record says %s, %+v, and the start menu has %d", step, i.Step, i.Entry, len(left))
		}
		found := b.below(folder)
		delete(found, string(filepath.Separator)+"Example Tool.lnk")
		if !maps.Equal(app, found) {
			t.Errorf("%s: %s has %d files and folders, want %d", step, folder, len(found), len(app))
		}
	}
}

// After a stop before the move, the person can have moved the folder. Nobody removed it then.
func TestAFolderThatIsGoneIsNotCalledRemoved(t *testing.T) {
	b := withTool(t)
	stopAt(t, "link removing", 1, func() { _, _ = b.Remove(1, running(), false) })
	mine := filepath.Join(filepath.Dir(b.computer.root), "mine")
	if err := os.Rename(b.place(), mine); err != nil {
		t.Fatal(err)
	}
	before := b.files(mine)
	if said := b.recover(); len(said) != 1 || strings.Contains(said[0], "removed before") || !strings.Contains(said[0], "somebody else moved or deleted it") {
		t.Errorf("it says %q", said)
	}
	if i := b.installed()[0]; i.Step != StepGone || !maps.Equal(before, b.files(mine)) {
		t.Errorf("the record says %s", i.Step)
	}
	if app := b.TakeBack("run-1", tool.ID, running(), false); app.Status != Absent || app.Reason != "link_gone" {
		t.Errorf("an undo says %+v", app)
	}
}

func TestTheEntryInTheStartMenuGoesWithTheApp(t *testing.T) {
	t.Run("another one has its name", func(t *testing.T) {
		b := withTool(t)
		data, err := os.ReadFile(b.entry())
		if err := errors.Join(err, os.Rename(b.entry(), filepath.Join(t.TempDir(), "old.lnk"))); err != nil {
			t.Fatal(err)
		}
		b.write(b.entry(), string(data)) // the same content does not make it the one of the engine
		before := b.files(b.startMenu)
		app, err := b.Remove(1, running(), false)
		if err != nil || !strings.Contains(app.Message, "so it stays") || !maps.Equal(before, b.files(b.startMenu)) {
			t.Errorf("%+v, %v", app, err)
		}
		if said := b.recover(); said != nil {
			t.Errorf("a later command says %q", said)
		}
	})
	t.Run("the person has a copy of it in the folder", func(t *testing.T) {
		b := withTool(t)
		entry := identityOf(t, b.entry())
		b.write(filepath.Join(b.place(), "Example Tool.lnk"), "mine")
		if _, err := b.Remove(1, running(), false); err != nil || len(b.files(b.startMenu)) != 1 {
			t.Errorf("it stays in the start menu: %v", err)
		}
		if data, err := os.ReadFile(filepath.Join(b.away("1"), "Example Tool.lnk")); string(data) != "mine" {
			t.Errorf("the copy: %q, %v", data, err)
		}
		found := false
		for path := range b.files(b.away("1")) {
			found = found || entry.isAt(path)
		}
		if !found {
			t.Error("the entry of the start menu was deleted")
		}
	})
	t.Run("it cannot be moved now", func(t *testing.T) {
		b := withTool(t)
		menu := b.startMenu
		b.startMenu = ""
		app, err := b.Remove(1, running(), false)
		if err != nil || app.Status != StepRemoved || !strings.Contains(app.Message, "could not be moved") {
			t.Fatalf("%+v, %v", app, err)
		}
		if said := Look(b.computer.root, b.state).Unfinished(); len(said) != 1 || !strings.Contains(said[0], "start menu") {
			t.Errorf("a look says %q", said)
		}
		b.startMenu = menu
		if said := b.recover(); len(said) != 1 || len(b.files(menu)) != 1 || b.installed()[0].Entry != (Entry{State: EntryNone}) {
			t.Errorf("the next command says %q, and the record has %+v", said, b.installed()[0].Entry)
		}
	})
}

// A person who deletes the folder in Explorer has to be able to install the app again.
func TestAnAppWithoutItsFolderCanBeForgottenAndInstalledAgain(t *testing.T) {
	b := withTool(t)
	if err := os.RemoveAll(b.place()); err != nil {
		t.Fatal(err)
	}
	if row := b.row(tool); row.State != manifest.LinkChanged || !strings.Contains(row.Message, "endstate links forget 1") {
		t.Errorf("the row says %s, %s", row.State, row.Message)
	}
	if _, err := b.Remove(1, running(), false); reasonOf(err) != ReasonFolderGone || !strings.Contains(err.Error(), "endstate links forget 1") {
		t.Errorf("a removal says %v", err)
	}
	if app, err := b.Forget(1); err != nil || app.Status != StepForgotten || !strings.Contains(app.Message, Shown(b.entry())) {
		t.Errorf("%+v, %v", app, err)
	}
	if _, err := b.Forget(1); reasonOf(err) != ReasonNotInstalled {
		t.Errorf("a second time: %v", err)
	}
	if apps, err := Look(b.computer.root, b.state).Apps(); err != nil || len(apps) != 0 {
		t.Errorf("the list has %+v, %v", apps, err)
	}
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Errorf("it cannot be installed again: %v", err)
	}
}

func TestForgettingMovesAndDeletesNothing(t *testing.T) {
	b := withTool(t)
	before := b.files(b.computer.root, b.startMenu)
	app, err := b.Forget(1)
	if err != nil || app.Folder != b.place() || !contains(app.Message, []string{Shown(b.place()), Shown(b.entry())}) {
		t.Errorf("%+v, %v", app, err)
	}
	if !maps.Equal(before, b.files(b.computer.root, b.startMenu)) {
		t.Error("something changed")
	}
	if row := b.row(tool); row.State != manifest.LinkFolderExists {
		t.Errorf("the row says %s", row.State)
	}
}

// An undo answers for what its run left, and for nothing that came later.
func TestAnUndoTakesOnlyWhatItsRunLeft(t *testing.T) {
	forget := func(b *box) { _, _ = b.Forget(1) }
	remove := func(b *box) { _, _ = b.Remove(1, running(), false) }
	for name, test := range map[string]struct {
		run      string
		change   func(b *box)
		programs func(b *box) Programs
		want     string
		reason   string
		says     string
	}{
		"as the run left it": {want: StepRemoved},
		"the first start took a mark away": {change: func(b *box) {
			b.unmark(filepath.Join(b.place(), "tool", "Tool.exe"))
		}, want: StepRemoved},
		"a changed text": {change: func(b *box) {
			b.write(filepath.Join(b.place(), "read me.txt"), "notes")
		}, want: Kept, reason: ReasonFilesChanged, says: "endstate links remove 1"},
		"settings that came later": {change: func(b *box) {
			b.write(filepath.Join(b.place(), "tool", "tool.ini"), "a=1")
		}, want: Kept, reason: ReasonFilesChanged, says: "tool.ini"},
		"a file is gone": {change: func(b *box) { os.Remove(filepath.Join(b.place(), "read me.txt")) }, want: Kept, reason: ReasonFilesChanged},
		"it runs": {programs: func(b *box) Programs {
			return running(filepath.Join(b.place(), "tool", "Tool.exe"))
		}, want: Failed, reason: ReasonRuns, says: "Close the app"},
		"nobody can tell whether it runs": {programs: func(b *box) Programs { return running("Tool.exe") },
			want: Failed, reason: ReasonCannotTell, says: "endstate links remove 1 --confirm"},
		"something has the new place already": {change: func(b *box) {
			b.write(filepath.Join(b.away("1"), "mine.txt"), "mine")
		}, want: Failed, reason: ReasonNotMoved},
		"another run":      {run: "run-2", want: Absent, reason: ReasonNotInstalled},
		"removed before":   {change: remove, want: Absent, reason: "link_removed", says: "removed before"},
		"forgotten before": {change: forget, want: Absent, reason: "link_forgotten", says: "forget"},
		"the folder is gone": {change: func(b *box) { os.RemoveAll(b.place()) },
			want: Absent, reason: ReasonFolderGone, says: "endstate links forget 1"},
		"a record that nobody can read": {change: func(b *box) { b.write(RecordPath(b.state), "{") }, want: Failed, reason: ReasonRecord},
		"removed and installed again": {change: func(b *box) {
			remove(b)
			b.run = "run-2"
			if _, err := b.Install(tool, archiveOf(b.t, good...)); err != nil {
				b.t.Fatal(err)
			}
		}, want: Absent, reason: "link_removed"},
	} {
		b := withTool(t)
		if test.change != nil {
			test.change(b)
		}
		programs := running()
		if test.programs != nil {
			programs = test.programs(b)
		}
		if test.run == "" {
			test.run = "run-1"
		}
		before := b.files()
		preview := b.TakeBack(test.run, tool.ID, programs, true)
		want := test.want
		if want == StepRemoved || test.reason == ReasonNotMoved { // the preview does not try to move it
			want = Planned
		}
		if preview.Status != want || !maps.Equal(before, b.files()) {
			t.Errorf("%s: a preview says %+v", name, preview)
		}
		before = b.files(b.computer.root, b.startMenu)
		app := b.TakeBack(test.run, tool.ID, programs, false)
		if app.Status != test.want || app.Reason != test.reason || !strings.Contains(app.Message, test.says) {
			t.Errorf("%s: %+v", name, app)
		}
		if test.want != StepRemoved && !maps.Equal(before, b.files(b.computer.root, b.startMenu)) {
			t.Errorf("%s: something changed", name)
		}
		if _, err := os.Lstat(b.away("1")); test.want == StepRemoved && err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
