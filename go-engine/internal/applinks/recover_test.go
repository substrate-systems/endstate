// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The engine can be killed at every moment. After each one: a command that only looks changes nothing
// and says what is unfinished, the next one that installs brings the disk and the record together, and
// the app can be installed then.
func TestAStopAtEachStepLeavesAComputerThatTheNextCommandUnderstands(t *testing.T) {
	steps := stopAt(t, "", 0, func() {
		b := newBox(t)
		if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
			t.Fatal(err)
		}
	})
	var names []string
	for _, s := range steps {
		names = append(names, s.step)
	}
	for _, want := range []string{"link folder made", "link filling", "link file", "link ready", "link placed", "link installed", "link entry made", "link entry recorded", "link entry placed", "link entry noted"} {
		if !slices.Contains(names, want) {
			t.Fatalf("the installation has no step %q: %v", want, names)
		}
	}
	finished := map[bool]int{}
	for n := range steps {
		at := fmt.Sprintf("%d, %s", n+1, names[n])
		b := newBox(t)
		stopAt(t, "", n+1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })

		before := b.files()
		look := Look(b.computer.root, b.state)
		row, said := look.Row(tool, true), look.Unfinished()
		if after := b.files(); !maps.Equal(before, after) {
			t.Errorf("%s: a look changed the computer", at)
		}
		list := b.installed()
		open := len(list) > 0 && (list[0].Step != StepInstalled || list[0].Entry.State == EntryPending)
		if open != (len(said) == 1) || open && !strings.Contains(said[0], "Example Tool") {
			t.Errorf("%s: a look says %q", at, said)
		}
		if _, err := os.Lstat(b.place()); err == nil { // and then it is complete
			for _, e := range good[1:] {
				path := filepath.Join(b.place(), filepath.FromSlash(strings.ReplaceAll(e.name, `\`, "/")))
				if data, err := os.ReadFile(path); err != nil || string(data) != e.text || b.marked(path) != nil {
					t.Errorf("%s: %s is not complete", at, path)
				}
			}
		}

		if told := b.recover(); open != (len(told) == 1) {
			t.Errorf("%s: the next command says %q", at, told)
		}
		after := b.files()
		if again := b.recover(); again != nil || !maps.Equal(after, b.files()) {
			t.Errorf("%s: the second one still has something to do: %q", at, again)
		}
		list = b.installed()
		known := map[string]bool{b.computer.root: true}
		done := len(list) == 1 && list[0].Step == StepInstalled
		switch {
		case done:
			i := list[0]
			known[i.Place] = true
			if err := b.complete(i); err != nil || i.Entry.State != EntryMade || !i.Entry.Identity.isAt(b.entry()) {
				t.Errorf("%s: the record says installed: %v, %+v", at, err, i.Entry)
			}
		case len(list) == 1:
			known[filepath.Join(b.computer.root, removedFolder)] = true
			aside := filepath.Join(b.computer.root, removedFolder, "Example Tool-1")
			if known[aside] = true; list[0].Step != StepNotFinished || !list[0].Folder.isAt(aside) || row.Folder != b.place() {
				t.Errorf("%s: the record says %s", at, list[0].Step)
			}
			if _, err := os.Lstat(b.entry()); err == nil {
				t.Errorf("%s: an entry in the start menu leads to nothing", at)
			}
		}
		for path := range b.files(b.computer.root) {
			if dir := filepath.Dir(path); dir != b.computer.root && dir != filepath.Join(b.computer.root, removedFolder) || known[path] {
				continue
			}
			// Two things can stay without an entry: the empty folder before its identity, and the file of an
			// entry before it is one. Both have a working name.
			info, err := os.Lstat(path)
			empty := err == nil && (!info.IsDir() && strings.HasSuffix(path, ".lnk") || info.IsDir() && len(list) == 0 && os.Remove(path) == nil)
			if !isWorkingName(filepath.Base(path)) || !empty {
				t.Errorf("%s: nobody knows %s", at, path)
			}
		}
		finished[done]++
		if !done {
			if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
				t.Errorf("%s: it cannot be installed any more: %v", at, err)
			}
		}
	}
	if finished[true] < 8 || finished[false] < 8 {
		t.Errorf("%v of the stops end in an installed app", finished)
	}
}

// What a person or another program does after a stop decides whether the installation is finished.
func TestAnInstallationIsFinishedOnlyWhenNothingChanged(t *testing.T) {
	move := func(b *box, from, to string) {
		if err := os.Rename(from, to); err != nil {
			b.t.Fatal(err)
		}
	}
	for name, test := range map[string]struct {
		step   string
		change func(b *box, path string) // path is the one of the step
		want   string
		says   string
	}{
		"a library is another one": {"link placed", func(b *box, path string) {
			b.write(filepath.Join(path, "tool", "lib", "help.dll"), "HELP")
		}, StepNotFinished, "Removed"},
		"a library is new": {"link placed", func(b *box, path string) {
			b.write(filepath.Join(path, "tool", "other.dll"), "more")
		}, StepNotFinished, "Removed"},
		"a text is gone": {"link placed", func(b *box, path string) {
			if err := os.Remove(filepath.Join(path, "read me.txt")); err != nil {
				b.t.Fatal(err)
			}
		}, StepNotFinished, "Removed"},
		"a file lost its mark": {"link placed", func(b *box, path string) {
			b.unmark(filepath.Join(path, "tool", "lib", "help.dll"))
		}, StepNotFinished, "Removed"},
		"the record has a program that is no file of it": {"link placed", func(b *box, _ string) {
			record, err := ReadRecord(b.computer.root, b.state)
			if err != nil {
				b.t.Fatal(err)
			}
			record.Installations[0].Download.Program = "tool/Other.exe"
			if err := record.write(b.state); err != nil {
				b.t.Fatal(err)
			}
		}, StepNotFinished, "Removed"},
		"nothing changed": {"link placed", func(*box, string) {}, StepInstalled, "It is finished now."},
		"the person moved the folder away": {"link file", func(b *box, path string) {
			move(b, filepath.Join(b.computer.root, b.installed()[0].Working), filepath.Join(b.computer.root, "mine"))
		}, StepNotFinished, "nothing was moved"},
		"another folder has the working name": {"link file", func(b *box, path string) {
			working := filepath.Join(b.computer.root, b.installed()[0].Working)
			move(b, working, filepath.Join(b.computer.root, "mine"))
			b.write(filepath.Join(working, "mine.txt"), "mine")
			b.t.Cleanup(func() {
				if data, err := os.ReadFile(filepath.Join(working, "mine.txt")); string(data) != "mine" {
					b.t.Errorf("the other folder: %q, %v", data, err)
				}
			})
		}, StepNotFinished, "nothing was moved"},
		"a file of the person is in it": {"link file", func(b *box, path string) {
			b.write(filepath.Join(filepath.Dir(path), "mine.txt"), "mine")
		}, StepNotFinished, "Removed"},
	} {
		b := newBox(t)
		var path string
		for _, s := range stopAt(t, test.step, 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) }) {
			path = s.path
		}
		test.change(b, path)
		said := b.recover()
		if len(said) != 1 || !contains(said[0], []string{"Example Tool", test.says}) {
			t.Errorf("%s: it says %q", name, said)
		}
		i := b.installed()[0]
		if _, err := os.Lstat(b.entry()); i.Step != test.want || (err == nil) != (test.want == StepInstalled) {
			t.Errorf("%s: the record says %s, and the entry: %v", name, i.Step, err)
		}
		if test.says == "Removed" {
			aside := filepath.Join(b.computer.root, removedFolder, "Example Tool-1")
			if _, err := os.Lstat(b.place()); err == nil || !i.Folder.isAt(aside) || !strings.Contains(said[0], aside) {
				t.Errorf("%s: the folder is not at %s", name, aside)
			}
			// Between the stop and now the person can have used the app.
			if !strings.Contains(said[0], "It can hold files of yours") || strings.Contains(said[0], "delete") {
				t.Errorf("%s: it does not warn of the files of the person: %s", name, said[0])
			}
			if data, _ := os.ReadFile(filepath.Join(aside, "tool", "mine.txt")); strings.Contains(name, "the person") && string(data) != "mine" {
				t.Errorf("%s: the file of the person has %q", name, data)
			}
		}
	}
}

// A place that is not the one of the app can be another spelling of the folder for the programs, or the work
// of another program. Such an entry blocks its own app and no other one, nothing moves because of it, and the
// person can let Endstate forget it.
func TestAPlaceThatDoesNotFitBlocksOneAppAlone(t *testing.T) {
	other := tool
	other.ID, other.DisplayName = "other-tool", "Other Tool"
	other.Download = &manifest.Download{URL: "https://other.example.com/other.zip", SHA256: strings.Repeat("0b", 32), Kind: "zip", Version: "3", Program: "tool/Tool.exe"}
	mine := t.TempDir()
	t.Chdir(mine) // for a place that is no whole path
	separator := string(filepath.Separator)
	for name, placeIn := range map[string]func(root string) string{
		"elsewhere":                           func(string) string { return filepath.Join(mine, "Documents") },
		"beside the apps":                     func(root string) string { return root + " 2" },
		"the folder of the apps":              func(root string) string { return root },
		"above it":                            filepath.Dir,
		"the removed ones":                    func(root string) string { return filepath.Join(root, "Removed") },
		"a removed one":                       func(root string) string { return filepath.Join(root, "removed", "Tool-1") },
		"the removed ones, spelled otherwise": func(root string) string { return filepath.Join(root, "Removed.") },
		"a name of nobody":                    func(root string) string { return filepath.Join(root, "Example Tool") },
		"the name of another app":             func(root string) string { return filepath.Join(root, "Another-0a0a0a0a") },
		"a working folder":                    func(root string) string { return filepath.Join(root, ".new-1") },
		"a part of an app":                    func(root string) string { return filepath.Join(root, "Example Tool-0a0a0a0a", "tool") },
		"a way out":                           func(root string) string { return root + separator + ".." + separator + "Other" },
		"no path":                             func(string) string { return "Example Tool-0a0a0a0a" },
		"another spelling":                    func(root string) string { return filepath.Join(root+"~1", "Example Tool-0a0a0a0a") },
	} {
		b := newBox(t)
		if err := os.MkdirAll(b.computer.root, 0o755); err != nil {
			t.Fatal(err)
		}
		place := placeIn(b.computer.root)
		b.write(filepath.Join(place, "mine.txt"), "mine")
		folders := []string{filepath.Dir(b.state), mine, b.startMenu}
		for _, step := range []string{StepFilling, StepReady, StepInstalled, StepRemoving, StepRemoved} {
			b.computer.record = Record{Version: 1, Installations: []Installation{{Number: 1, Run: "run-0", Step: step, ID: tool.ID, Name: tool.DisplayName, Download: *tool.Download,
				Place: place, Working: ".new-2", Folder: identityOf(t, place), Entry: Entry{Path: b.entry(), Identity: Identity{File: 1}, State: EntryPending}}}}
			b.save()
			before := b.files(folders...)
			if said := b.recover(); said != nil || Look(b.computer.root, b.state).Unfinished() != nil {
				t.Errorf("%s, %s: the next command promises to do something: %q", name, step, said)
			}
			if _, err := b.Remove(1, running(), true); err == nil || step != StepRemoved && !strings.Contains(err.Error(), "endstate links forget 1") {
				t.Errorf("%s, %s: removal says %v", name, step, err)
			}
			if app := b.TakeBack("run-0", tool.ID, running(), false); step != StepRemoved && (app.Status != Failed || app.Reason != ReasonRecord) {
				t.Errorf("%s, %s: the undo says %+v", name, step, app)
			}
			if row := b.row(tool); step != StepRemoved && (row.State != manifest.LinkChanged || row.Folder != "" || !strings.Contains(row.Message, "endstate links forget 1")) {
				t.Errorf("%s, %s: the row says %+v", name, step, row)
			}
			if !maps.Equal(before, b.files(folders...)) {
				t.Errorf("%s, %s: something changed", name, step)
			}
			updated := tool
			updated.Download = &manifest.Download{URL: tool.Download.URL, SHA256: strings.Repeat("0c", 32), Kind: "zip", Version: "2.0", Program: "tool/Tool.exe"}
			if row := b.row(updated); step != StepRemoved && (row.State != manifest.LinkUnclear || !strings.HasSuffix(row.Message, "endstate links forget 1")) {
				t.Errorf("%s, %s: the row of a new version says %+v", name, step, row)
			}
			if step == StepRemoved {
				continue
			}
			if app, err := b.Forget(1); err != nil || app.Status != StepForgotten || !strings.Contains(app.Message, Shown(place)) {
				t.Errorf("%s, %s: forget says %+v, %v", name, step, app, err)
			}
			if row := b.row(tool); row.State != manifest.LinkCanInstall && row.State != manifest.LinkFolderExists {
				t.Errorf("%s, %s: after forget the row says %+v", name, step, row)
			}
		}

		b.computer.record.Installations[0].Step = StepInstalled
		b.save()
		if _, err := b.Install(other, archiveOf(t, good...)); err != nil {
			t.Errorf("%s: another app cannot be installed: %v", name, err)
			continue
		}
		if app, err := b.Remove(2, running(), false); err != nil || app.Status != StepRemoved {
			t.Errorf("%s: another app cannot be removed: %+v, %v", name, app, err)
		}
		if data, _ := os.ReadFile(filepath.Join(place, "mine.txt")); string(data) != "mine" {
			t.Errorf("%s: the file of the person has %q", name, data)
		}
	}
}

// One entry that cannot be read again takes removal, undo and each new installation away from every app. A
// name comes from a setup of a stranger.
func TestWhatIsWrittenCanBeReadAgain(t *testing.T) {
	names := []string{"Aux. The audio mixer and recorder for Windows, small and quick", "..", ". .", " ", "\u202eexe.loot", "/", `C:\Windows`, "日本語の道具", "Инструмент", "e\u0301", "\xff", "Example\x00Tool"}
	for _, start := range []string{"", "con", "Aux.", "NUL ", "com1", "LPT\u00b9.", "conin$", ".", "_", "\u202e", "道", "e\u0301"} {
		for _, rest := range []string{"a", ".", " ", "_", "界", "\u0301", "/", ". ", "-0a0a0a0a"} {
			for length := 56; length < 66; length++ {
				names = append(names, string([]rune(start + strings.Repeat(rest, 70))[:length]))
			}
		}
	}
	b := newBox(t)
	record, err := ReadRecord(b.computer.root, b.state)
	if err != nil {
		t.Fatal(err)
	}
	folder := identityOf(t, b.startMenu)
	for _, name := range names {
		i := Installation{Number: len(record.Installations) + 1, Step: StepInstalled, ID: "example-tool", Name: name, Download: *tool.Download, Folder: folder}
		i.Place = Place(b.computer.root, name, i.Download.SHA256)
		record.Installations = append(record.Installations, i)
	}
	if err := record.write(b.state); err != nil {
		t.Fatal(err)
	}
	for at, i := range b.installed() {
		if i.misplaced {
			t.Errorf("%q does not fit its place %s", names[at], i.Place)
		}
	}

	for _, name := range names[:12] {
		b := newBox(t)
		app := tool
		if app.DisplayName = name; name == " " { // an app without a name has the one of its ID
			app.ID, app.DisplayName = names[0], ""
		}
		if _, err := b.Install(app, archiveOf(t, good...)); err != nil {
			t.Errorf("%q cannot be installed: %v", name, err)
			continue
		}
		if gone, err := b.Remove(1, running(), false); err != nil || gone.Status != StepRemoved {
			t.Errorf("%q cannot be removed: %+v, %v", name, gone, err)
		}
	}
}

// What the engine could not read again it does not write, and the app does not come.
func TestARecordThatNobodyCouldReadIsNotWritten(t *testing.T) {
	b := newBox(t)
	noID := tool
	noID.ID = ""
	if _, err := b.Install(noID, archiveOf(t, good...)); err == nil || !strings.Contains(err.Error(), "no id") {
		t.Errorf("error = %v", err)
	}
	if left := b.below(b.computer.root); len(left) != 1 { // the folder of these apps itself
		t.Errorf("these stay: %q", left)
	}
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Errorf("another app cannot be installed after it: %v", err)
	}
	if err := (&Record{root: b.computer.root, Version: 1, Installations: []Installation{{Number: 1, Step: StepInstalled, ID: "a", Name: "A", Download: *tool.Download,
		Folder: Identity{File: 1}, Place: filepath.Join(b.computer.root, "B-0a0a0a0a")}}}).write(b.state); err == nil {
		t.Error("an entry whose place does not fit was written")
	}
}

// The same archive at the same place is not the folder of the engine.
func TestAFolderThatThePersonUnpackedIsNotTaken(t *testing.T) {
	b := newBox(t)
	stopAt(t, "link placed", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
	own := filepath.Join(filepath.Dir(b.computer.root), "own")
	if err := os.Rename(b.place(), own); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(b.place(), os.DirFS(own)); err != nil {
		t.Fatal(err)
	}
	err := filepath.WalkDir(b.place(), func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			err = b.mark(path, "https://downloads.example.com/tool-1.2.zip")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	before := b.files(b.place(), own, b.startMenu)
	b.recover()
	if i := b.installed()[0]; i.Step != StepNotFinished {
		t.Errorf("the record says %s", i.Step)
	}
	if after := b.files(b.place(), own, b.startMenu); !maps.Equal(before, after) {
		t.Error("the folder of the person changed")
	}
}

// The name of a folder is no proof: before its identity is in the record, a person can have put it there.
func TestAFolderWithAWorkingNameAndNoRecordStays(t *testing.T) {
	b := newBox(t)
	steps := stopAt(t, "link folder made", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
	left := steps[len(steps)-1].path
	b.write(filepath.Join(left, "mine.txt"), "mine")
	before := b.files(left)
	b.recover()
	if _, err := b.Install(tool, archiveOf(t, good...)); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, b.files(left)) {
		t.Errorf("%s changed", left)
	}
}

// The app can run before the entry is noted, because the person finds it in the start menu at once.
func TestAnEntryThatIsThereAfterAStopIsTheOneOfTheEngine(t *testing.T) {
	b := newBox(t)
	stopAt(t, "link entry placed", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
	b.write(filepath.Join(b.place(), "tool", "settings.ini"), "of the app")
	before := b.files(b.startMenu, b.place())
	b.recover()
	if i := b.installed()[0]; i.Step != StepInstalled || i.Entry.State != EntryMade || i.Entry.Path != b.entry() {
		t.Errorf("the record has %s, %+v", i.Step, i.Entry)
	}
	if !maps.Equal(before, b.files(b.startMenu, b.place())) {
		t.Error("the entry was made again")
	}

	if err := os.Remove(b.entry()); err != nil { // the person deletes it
		t.Fatal(err)
	}
	if said := b.recover(); said != nil {
		t.Errorf("a later command says %q", said)
	}
	if _, err := os.Lstat(b.entry()); err == nil {
		t.Error("the entry came back")
	}
}

// An entry with the same content can be the one of the person.
func TestAnEntryOfThePersonIsNotTakenForTheOneOfTheEngine(t *testing.T) {
	b := newBox(t)
	steps := stopAt(t, "link entry recorded", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
	data, err := os.ReadFile(steps[len(steps)-1].path)
	if err != nil {
		t.Fatal(err)
	}
	b.write(b.entry(), string(data))
	before := b.files(b.startMenu)
	said := b.recover()
	if i := b.installed()[0]; i.Step != StepInstalled || i.Entry != (Entry{State: EntryNone}) || len(said) != 1 || !strings.Contains(said[0], b.entry()) {
		t.Errorf("the record has %s, %+v, and it says %q", i.Step, i.Entry, said)
	}
	if !maps.Equal(before, b.files(b.startMenu)) {
		t.Error("the entry of the person changed")
	}
}

func TestAnAppThatChangedSinceGetsNoEntry(t *testing.T) {
	b := newBox(t)
	stopAt(t, "link installed", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
	b.write(filepath.Join(b.place(), "tool", "lib", "help.dll"), "HELP")
	said := b.recover()
	if i := b.installed()[0]; i.Step != StepInstalled || i.Entry != (Entry{State: EntryNone}) || len(said) != 1 || !strings.Contains(said[0], "help.dll") {
		t.Errorf("the record has %s, %+v, and it says %q", i.Step, i.Entry, said)
	}
	if _, err := os.Lstat(b.entry()); err == nil {
		t.Error("the start menu starts a program that nobody checked")
	}
}

// When the folder cannot be moved, the next command has to find it again, and what is in the way stays.
func TestAnInstallationStaysUnfinishedWhenItsFolderCannotBeMoved(t *testing.T) {
	for name, inTheWay := range map[string]string{
		"a file where the folder should be": removedFolder,
		"something has the name already":    filepath.Join(removedFolder, "Example Tool-1", "mine.txt"),
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			stopAt(t, "link file", 1, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
			b.write(filepath.Join(b.computer.root, inTheWay), "mine")
			working := filepath.Join(b.computer.root, b.installed()[0].Working)
			if said := b.recover(); len(said) != 1 || !contains(said[0], []string{"still unfinished", working}) {
				t.Errorf("it says %q", said)
			}
			if i := b.installed()[0]; i.Step != StepFilling || !i.Folder.isAt(working) {
				t.Errorf("the record says %s", i.Step)
			}
			if data, err := os.ReadFile(filepath.Join(b.computer.root, inTheWay)); string(data) != "mine" {
				t.Errorf("what was in the way: %q, %v", data, err)
			}
			if err := os.RemoveAll(filepath.Join(b.computer.root, removedFolder)); err != nil {
				t.Fatal(err)
			}
			b.recover()
			if i := b.installed()[0]; i.Step != StepNotFinished {
				t.Errorf("the record says %s", i.Step)
			}
		})
	}
}

// Each app keeps its own entry, and one that is not finished does not stop the next.
func TestTwoAppsAreInOneRecord(t *testing.T) {
	b := newBox(t)
	other := app("other-tool", "Other: Tool", "https://downloads.example.com/other.zip", sumB, "tool/Tool.exe")
	stopAt(t, "link file", 2, func() { _, _ = b.Install(tool, archiveOf(t, good...)) })
	b.recover()
	for _, a := range []struct {
		app  int
		name string
	}{{0, "Other_ Tool"}, {1, "Example Tool"}} {
		installs := other
		if a.app == 1 {
			installs = tool
		}
		if _, err := b.Install(installs, archiveOf(t, good...)); err != nil {
			t.Fatal(err)
		}
		if _, err := safepath.IdentityOf(filepath.Join(b.startMenu, a.name+".lnk")); err != nil {
			t.Error(err)
		}
	}
	var got []string
	for _, i := range b.installed() {
		got = append(got, fmt.Sprintf("%d %s %s", i.Number, i.ID, i.Step))
	}
	if want := []string{"1 example-tool not_finished", "2 other-tool installed", "3 example-tool installed"}; !slices.Equal(got, want) {
		t.Errorf("the record has %v, want %v", got, want)
	}
}
