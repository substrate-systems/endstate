// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

// renamedMac is a Mac with a cask that got a new name after its install. Homebrew keeps a link under the former one.
func renamedMac(t *testing.T, name string, unreadable bool) *fakebrew.Homebrew {
	t.Helper()
	homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: name, Version: "3.0", Cask: true, Title: "Notes", Former: "notes", Unreadable: unreadable}}}
	if err := homebrew.MakeCaskroom(t.TempDir()); err != nil {
		t.Skipf("no links here: %v", err)
	}
	macWithApps(t, driverOf(homebrew), nil)
	placeOnHostOS(t, "darwin")
	return homebrew
}

func TestARenamedCaskIsOneApp(t *testing.T) {
	withCaskNames(t)
	const own, tapped = "notes-desktop", "example/tools/notes-desktop"
	former := [4]string{"notes", "cask:notes", "notes", "brew"}
	today := [4]string{"notes-desktop", "cask:notes-desktop", "notes-desktop", "brew"}
	formerOfTap := [4]string{"mine", "cask:example/tools/notes", "Notes", "brew"}
	with := func(row [4]string, at int, value string) [4]string { row[at] = value; return row }
	leftOut := `"leftOut": [{"source": "brew", "ref": "cask:notes", "name": "notes", "by": "person"}],`
	for name, test := range map[string]struct {
		cask       string
		unreadable bool
		more       string
		rows       [][4]string
		scan       string
		after      string
	}{
		"no row":                           {cask: own, scan: "notes-desktop new", after: "notes-desktop cask:notes-desktop notes-desktop"},
		"the former name":                  {cask: own, rows: [][4]string{former}, scan: "notes same", after: "notes cask:notes-desktop notes-desktop"},
		"the former name of a person":      {cask: own, rows: [][4]string{with(former, 2, "My notes")}, scan: "My notes same", after: "notes cask:notes-desktop My notes"},
		"the former name in full":          {cask: own, rows: [][4]string{with(former, 1, "cask:homebrew/cask/notes")}, scan: "notes same", after: "notes cask:notes-desktop notes-desktop"},
		"both names":                       {cask: own, rows: [][4]string{former, today}, scan: "notes-desktop same", after: "notes-desktop cask:notes-desktop notes-desktop"},
		"both names the other way":         {cask: own, rows: [][4]string{today, former}, scan: "notes-desktop same", after: "notes-desktop cask:notes-desktop notes-desktop"},
		"both, and a person named the one": {cask: own, rows: [][4]string{with(former, 2, "Mine"), today}, scan: "Mine gone, notes-desktop same", after: "notes cask:notes Mine, notes-desktop cask:notes-desktop notes-desktop"},
		"both, and a person wrote the one": {cask: own, rows: [][4]string{with(former, 3, ""), today}, scan: "notes gone, notes-desktop same", after: "notes cask:notes notes, notes-desktop cask:notes-desktop notes-desktop"},
		"left out under the former name":   {cask: own, more: leftOut, scan: "notes-desktop left_out, player new", after: "player cask:player player"},
		"a tap":                            {cask: tapped, rows: [][4]string{formerOfTap}, scan: "Notes same", after: "mine cask:" + tapped + " Notes"},
		"a tap, both names":                {cask: tapped, rows: [][4]string{former, today}, scan: "Notes same", after: "notes-desktop cask:" + tapped + " Notes"},
		"a tap, and the former token":      {cask: tapped, rows: [][4]string{former}, scan: "Notes same", after: "notes cask:" + tapped + " Notes"},
		"the former name of another tap":   {cask: own, rows: [][4]string{formerOfTap}, scan: "Notes gone, notes-desktop new", after: "mine cask:example/tools/notes Notes, notes-desktop cask:notes-desktop notes-desktop"},
		"unreadable":                       {cask: tapped, unreadable: true, rows: [][4]string{formerOfTap}, scan: "Notes not_checked", after: "mine cask:example/tools/notes Notes"},
	} {
		t.Run(name, func(t *testing.T) {
			homebrew := renamedMac(t, test.cask, test.unreadable)
			if test.more != "" { // a save has at least one app
				homebrew.Has = append(homebrew.Has, fakebrew.Package{Name: "player", Version: "1.0", Cask: true})
			}
			path := tapSave(t, test.more, test.rows...)
			if got := rowsByName(t, path); got != test.scan {
				t.Errorf("scan says %q, want %q", got, test.scan)
			}
			for range 2 { // a second update changes nothing
				result := updateMac(t, path, CaptureFlags{})
				path = result.OutputPath
				if got := refsAndNames(savedApps(t, path)); got != test.after {
					t.Errorf("after an update the save has %q, want %q", got, test.after)
				}
				if warned := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == "capture_cask_unreadable" }); warned != test.unreadable {
					t.Errorf("the warnings are %+v", result.Warnings)
				}
			}
		})
	}
}

// A setup, a check and an undo take the former name for the cask, as Homebrew does.
func TestEveryCommandKnowsAFormerName(t *testing.T) {
	withCaskNames(t)
	homebrew := renamedMac(t, "notes-desktop", false)
	homebrew.Has = nil
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	path := tapSave(t, "", [4]string{"notes", "cask:notes", "notes", "brew"})
	if _, failure := RunApply(ApplyFlags{Manifest: path}); failure != nil {
		t.Fatal(failure)
	}
	homebrew.Has = []fakebrew.Package{{Name: "notes-desktop", Version: "3.0", Cask: true, Former: "notes"}} // the new name came with an upgrade

	plan, failure := RunPlan(PlanFlags{Manifest: path})
	if failure != nil || plan.(*PlanResult).Actions[0].CurrentStatus != "present" {
		t.Errorf("plan: %+v, %+v", plan, failure)
	}
	verify, failure := RunVerify(VerifyFlags{Manifest: path})
	if failure != nil || verify.(*VerifyResult).Results[0].Status != "pass" {
		t.Errorf("verify: %+v, %+v", verify, failure)
	}
	homebrew.Calls()
	raw, failure := RunRollback(RollbackFlags{Confirm: true})
	if failure != nil || !slices.Equal(raw.(*RollbackResult).RemovedRefs, []string{"cask:notes"}) || len(homebrew.Has) > 0 {
		t.Errorf("rollback: %+v, %+v, and Homebrew has %+v after %s", raw, failure, homebrew.Has, strings.Join(homebrew.Calls(), ", "))
	}
}

// Without the link, only Homebrew knows that a save means an app that the person has already. A setup must not call it
// its own, because an undo would then remove it.
func TestASetupKeepsTheAppThatHasANewName(t *testing.T) {
	for _, test := range []struct{ was, now string }{{"notes", "notes-desktop"}, {"example/tools/notes", "example/tools/notes-desktop"}} {
		t.Run(test.was, func(t *testing.T) {
			homebrew := renamedMac(t, test.now, false)
			homebrew.Has[0].Former, homebrew.Renames = "", map[string]string{test.was: test.now}
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			path := tapSave(t, "", [4]string{"notes", "cask:" + test.was, "notes", "brew"}, [4]string{"player", "cask:player", "player", "brew"})
			raw, failure := RunApply(ApplyFlags{Manifest: path})
			if failure != nil || raw.(*ApplyResult).Summary.Failed > 0 {
				t.Fatalf("apply: %+v, %+v", raw, failure)
			}
			verify, failure := RunVerify(VerifyFlags{Manifest: path})
			if failure != nil || verify.(*VerifyResult).Results[0].Status != "pass" {
				t.Errorf("verify: %+v, %+v", verify, failure)
			}
			undo, failure := RunRollback(RollbackFlags{Confirm: true})
			if failure != nil || !slices.Equal(undo.(*RollbackResult).RemovedRefs, []string{"cask:player"}) || len(homebrew.Has) != 1 {
				t.Errorf("rollback: %+v, %+v, and Homebrew has %+v", undo, failure, homebrew.Has)
			}
		})
	}
}

// An undo that gets no answer removes nothing, says so and stays open. The next one removes the app by its name of today.
func TestAnUndoWaitsForTheNameOfToday(t *testing.T) {
	const was, now = "example/tools/notes", "example/tools/notes-desktop"
	homebrew := renamedMac(t, now, false)
	homebrew.Has = nil
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	path := tapSave(t, "", [4]string{"notes", "cask:" + was, "notes", "brew"})
	if _, failure := RunApply(ApplyFlags{Manifest: path}); failure != nil {
		t.Fatal(failure)
	}
	homebrew.Has[0].Name, homebrew.Renames = now, map[string]string{was: now}
	homebrew.Down = []string{"info --cask --json=v2 " + was}
	raw, failure := RunRollback(RollbackFlags{Confirm: true})
	if failure == nil || len(raw.(*RollbackResult).RemovedRefs) > 0 || len(homebrew.Has) != 1 {
		t.Errorf("without an answer: %+v, %+v, and Homebrew has %+v", raw, failure, homebrew.Has)
	}
	homebrew.Down = nil
	raw, failure = RunRollback(RollbackFlags{Confirm: true})
	if failure != nil || !slices.Equal(raw.(*RollbackResult).RemovedRefs, []string{"cask:" + was}) || len(homebrew.Has) > 0 {
		t.Errorf("with one: %+v, %+v, and Homebrew has %+v", raw, failure, homebrew.Has)
	}
}
