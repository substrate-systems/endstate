// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// install runs install-updates, and checks what the answer says about the save.
func (c *pc) install(rows ...AvailableUpdate) InstallUpdatesResult {
	c.Helper()
	before := c.compared()
	result, said, err := liveRun(c.T, InstallUpdatesFlags{}, rows...)
	if err != nil {
		c.Fatalf("install-updates: %+v", err)
	}
	c.later()
	if last := said[len(said)-1]; !strings.HasPrefix(last, "summary install-updates") {
		c.Errorf("the last event is %q", last)
	}
	has, compared := c.has(), c.compared()
	for _, app := range result.Apps {
		want := slices.Contains(has, app.Source+" "+app.Ref+" "+app.InstalledVersion)
		if (app.InSave == nil) != (app.InstalledVersion == "") || app.InSave != nil && *app.InSave != want {
			c.Errorf("%s has inSave %v, and the save has %q", app.Ref, app.InSave, has)
		}
	}
	for _, app := range result.AlsoChanged {
		if had := slices.ContainsFunc(before, func(line string) bool { return strings.HasPrefix(line, app.Source+" "+app.Ref+" ") }); had && !slices.Contains(before, app.Source+" "+app.Ref+" "+app.From) || !slices.Contains(has, app.Source+" "+app.Ref+" "+app.To) || app.Name == "" {
			c.Errorf("%+v: compareWith had %q and has %q", app, before, compared)
		}
	}
	newest := c.list().History[0]
	switch result.Save.Status {
	case "saved":
		if result.Save.ID != newest.ID || newest.Kind != saves.Update || !newest.Current || result.Save.Reason != "" {
			c.Errorf("save = %+v, and the list begins with %+v", result.Save, newest)
		}
	case "nothing_to_save":
		if !slices.Equal(before, compared) || len(result.AlsoChanged) > 0 {
			c.Errorf("nothing to save, and the save went from %q to %q", before, compared)
		}
	}
	return result
}

func alsoLines(result InstallUpdatesResult) (lines []string) {
	for _, app := range result.AlsoChanged {
		lines = append(lines, app.Ref+" "+app.From+" > "+app.To)
	}
	slices.Sort(lines)
	return lines
}

// Another command can write the list of saves in the middle. The run tries three times.
func TestInstallUpdates_TheListChangesMeanwhile(t *testing.T) {
	for others := range 4 {
		c := newPC(t, winApp("winget", "Paint", "3.1"))
		c.byHand(nil, "")
		now, left := savesNowFn, others
		savesNowFn = func() time.Time {
			if left > 0 { // between the reading and the writing
				left--
				store := keptSavesFn()
				list, err := store.Read()
				if err == nil {
					_, err = store.Note(list, list.Notes)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			return now()
		}
		want := RunSave{Status: "saved"}
		if others == 3 {
			want = RunSave{Status: "failed", Reason: "write_failed"}
		}
		result, _, err := liveRun(t, InstallUpdatesFlags{}, app("winget", "Example.Paint", "3.1", "3.2"))
		savesNowFn = now
		if err != nil || result.Save.Status != want.Status || result.Save.Reason != want.Reason || left != 0 {
			t.Errorf("%d other writers: %+v, %v", others, result.Save, err)
		}
	}
}

// The run writes the versions of now of the whole save, and nothing else.
func TestInstallUpdates_TheSaveAfterARun(t *testing.T) {
	paint, notes, chess, tool := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("uninstall_list", "Chess", "7"), winApp("chocolatey", "Tool", "1.4")
	library, music := winApp("chocolatey", "Library", "3.0"), winApp("winget", "Music", "1")
	c := newPC(t, paint, notes, chess, tool, library, music)
	c.byHand(nil, "example-music")
	record := c.newest().CaptureRecord

	// One app updated itself, one is new, and one is gone.
	notes.version = "2.6"
	c.apps = append(slices.DeleteFunc(c.apps, func(app *pcApp) bool { return app == chess }), winApp("winget", "Viewer", "1"))
	c.after = func() {
		if tool.version == "1.5" {
			library.version = "3.1" // Chocolatey updates it along
		}
	}
	result := c.install(app("winget", "Example.Paint", "3.1", "3.2"), app("chocolatey", "example-tool", "1.4", "1.5"), app("winget", "Example.Music", "1", "2"))
	c.wantLines("alsoChanged", alsoLines(result), "Example.Notes 2.5 > 2.6", "example-library 3.0 > 3.1")
	saved := []string{"winget Example.Paint 3.2", "winget Example.Notes 2.6", "uninstall_list ExampleChess 7", "chocolatey example-tool 1.5", "chocolatey example-library 3.1"}
	c.wantApps("the save", c.has(), saved...)
	c.wantApps("the save to compare with", c.compared(), saved...)
	c.wantLines("scan", c.scanChanges(), "gone uninstall_list ExampleChess", "new winget Example.Viewer")
	if music.version != "2" || result.Summary.Updated != 3 {
		t.Errorf("the left-out app is updated too: %+v", result.Summary)
	}
	if now := c.newest().CaptureRecord; len(now.LeftOut) != 1 || !slices.Equal(now.ReadSources, record.ReadSources) || !reflect.DeepEqual(now.LeftOut, record.LeftOut) {
		t.Errorf("another choice of the person: %+v, before %+v", now, record)
	}

	if result = c.install(app("winget", "Example.Music", "2", "3")); result.Save.Status != "nothing_to_save" || result.AlsoChanged == nil {
		t.Errorf("only an app that they left out: %+v", result.Save)
	}
	if n := len(c.list().History); n != 2 {
		t.Errorf("%d saves", n)
	}
}

// The person sees each change that a save by itself took in, until they answer it.
func TestInstallUpdates_OnTopOfAnAutomaticSave(t *testing.T) {
	paint, notes := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5")
	viewer := winApp("winget", "Viewer", "1")
	c := newPC(t, paint, notes)
	c.byHand(nil)
	c.switchOn(true)
	c.apps, notes.version = append(c.apps, viewer), "2.6"
	c.refresh(SavesFlags{})
	viewer.version = "1.1"
	result := c.install(app("winget", "Example.Paint", "3.1", "3.2"))
	c.wantApps("the save", c.has(), "winget Example.Paint 3.2", "winget Example.Notes 2.6", "winget Example.Viewer 1.1")
	c.wantApps("the save to compare with", c.compared(), "winget Example.Paint 3.2", "winget Example.Notes 2.6")
	c.wantLines("unanswered", changeLines(c.list().Unanswered), "new winget Example.Viewer > 1.1")
	c.wantLines("scan", c.scanChanges(), "new winget Example.Viewer")
	if len(result.AlsoChanged) != 2 || result.AlsoChanged[0].From != "2.5" || result.AlsoChanged[1] != (ChangedVersion{AppName{"winget", "Example.Viewer"}, "Example Viewer", "1", "1.1"}) {
		t.Errorf("alsoChanged = %+v", result.AlsoChanged)
	}

	// Undo takes the run back in both.
	if _, err := RunSaves(SavesFlags{Subcommand: "undo", ID: result.Save.ID}); err != nil {
		t.Fatalf("undo: %+v", err)
	}
	c.wantApps("the save after undo", c.has(), "winget Example.Paint 3.1", "winget Example.Notes 2.6", "winget Example.Viewer 1")
	c.wantApps("the save to compare with after undo", c.compared(), "winget Example.Paint 3.1", "winget Example.Notes 2.5")
}

func TestInstallUpdates_WhatStaysAsItWas(t *testing.T) {
	paint, notes, tool, radio := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5"), winApp("chocolatey", "Tool", "1.4"), winApp("chocolatey", "Radio", "2")
	c := newPC(t, paint, notes, tool, radio)
	c.byHand(func(save *manifest.Manifest) {
		for i, app := range save.Apps {
			if app.Refs["windows"] == notes.ref {
				save.Apps[i].Version = "2.5"
			}
		}
	})
	notes.version, radio.version = "2.6", "3"
	c.after = func() { // Chocolatey gives no answer after the last app
		if tool.version == "1.5" {
			c.fails["chocolatey"] = errors.New("no answer")
		}
	}
	result := c.install(app("winget", "Example.Paint", "3.1", "3.2"), app("chocolatey", "example-tool", "1.4", "1.5"))
	c.wantApps("the save", c.has(), "winget Example.Paint 3.2", "winget Example.Notes 2.5", "chocolatey example-tool 1.4", "chocolatey example-radio 2")
	if result.Save.Status != "saved" || len(result.AlsoChanged) != 0 {
		t.Errorf("save = %+v, alsoChanged = %+v", result.Save, result.AlsoChanged)
	}

	// The next run heals the packages of Chocolatey, and names them.
	c.after = nil
	clear(c.fails)
	paint.outcome = driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateFailed, Version: "3.2"}
	result = c.install(app("winget", "Example.Paint", "3.2", "3.3"))
	c.wantLines("alsoChanged", alsoLines(result), "example-radio 2 > 3", "example-tool 1.4 > 1.5")
	c.wantLines("scan", c.scanChanges(), "moved winget Example.Notes")
}

func TestInstallUpdates_BeforeARestartTheSaveHasTheOldVersion(t *testing.T) {
	paint := winApp("winget", "Paint", "3.1")
	c := newPC(t, paint, winApp("winget", "Notes", "2.5"))
	c.byHand(nil)
	c.switchOn(true)
	paint.outcome = driver.UpdateResult{Status: driver.StatusUpdated, Version: "3.1", RebootRequired: true}
	result := c.install(app("winget", "Example.Paint", "3.1", "3.2"))
	if row := result.Apps[0]; !row.RebootRequired || row.InstalledVersion != "3.1" || !*row.InSave || result.Save.Status != "nothing_to_save" {
		t.Errorf("row = %+v, save = %+v", row, result.Save)
	}
	paint.version = "3.2"
	c.wantLines("changes after the restart", changeLines(c.refresh(SavesFlags{}).Save.Changes), "moved winget Example.Paint 3.1 > 3.2")
}

func TestInstallUpdates_TheSaveCannotBeWritten(t *testing.T) {
	paint, notes := winApp("winget", "Paint", "3.1"), winApp("winget", "Notes", "2.5")
	c := newPC(t, paint, notes)
	c.byHand(nil)
	folder := filepath.Dir(c.list().Newest.File)
	id := filepath.Join(filepath.Dir(folder), computerIDFile)
	index, computer := filepath.Join(folder, "index.json"), readFile(t, id)
	for _, test := range []struct {
		reason       string
		break_, mend func()
		noInSave     bool
	}{
		{reason: "write_failed", break_: func() {
			t.Setenv("TMPDIR", filepath.Join(folder, "nothing"))
			t.Setenv("TMP", filepath.Join(folder, "nothing"))
		}, mend: func() { t.Setenv("TMPDIR", c.folder); t.Setenv("TMP", c.folder) }},
		{reason: "lock_unavailable", break_: func() {}, mend: func() {}},
		{reason: "computer_unknown", break_: func() { _ = os.Remove(id) }, mend: func() { write(t, id, computer) }},
		{reason: "computer_unknown", break_: func() { write(t, id, strings.Repeat("0", 32)) }, mend: func() { write(t, id, computer) }},
		{reason: "saves_damaged", break_: func() { write(t, index+".was", readFile(t, index)); write(t, index, "{") }, mend: func() { _ = os.Rename(index+".was", index) }, noInSave: true},
	} {
		before := c.has()
		paint.version = "3.1"
		c.after = test.break_
		if lock := packageManagerLockPathFn; test.reason == "lock_unavailable" {
			packageManagerLockPathFn = func() string { return "" }
			test.mend = func() { packageManagerLockPathFn = lock }
		}
		result, _, err := liveRun(t, InstallUpdatesFlags{}, app("winget", "Example.Paint", "3.1", "3.2"))
		test.mend()
		if err != nil || !reflect.DeepEqual(*result.Save, RunSave{Status: "failed", Reason: test.reason}) || result.Apps[0].Status != "updated" || result.AlsoChanged == nil || len(result.AlsoChanged) > 0 {
			t.Errorf("%s: %+v, save %+v, %v", test.reason, result, result.Save, err)
		}
		if saved := result.Apps[0].InSave; (saved == nil) != test.noInSave || saved != nil && *saved {
			t.Errorf("%s: inSave = %v", test.reason, saved)
		}
		c.wantApps("the save after "+test.reason, c.has(), before...)
	}

	// A later run of another app heals it.
	c.after = nil
	c.wantLines("alsoChanged", alsoLines(c.install(app("winget", "Example.Notes", "2.5", "2.6"))), "Example.Paint 3.1 > 3.2")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
