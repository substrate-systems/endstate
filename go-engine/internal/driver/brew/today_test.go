// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

func callsWith(homebrew *fakebrew.Homebrew, start string) (calls []string) {
	for _, call := range homebrew.Calls() {
		if strings.HasPrefix(call, start) {
			calls = append(calls, call)
		}
	}
	return calls
}

// A person can have a renamed package without a link, and then the list of Homebrew does not have the former name.
func TestHomebrewKnowsAFormerNameWithoutALink(t *testing.T) {
	for _, test := range []struct {
		name, ref, was, now, has string
		left                     bool // an undo leaves it, because the reference means one of another tap
	}{
		{name: "Homebrew's own", ref: "cask:notes", was: "notes", now: "notes-desktop"},
		{name: "in large letters", ref: "cask:Notes", was: "notes", now: "notes-desktop"},
		{name: "Homebrew's own in full", ref: "cask:homebrew/cask/notes", was: "notes", now: "notes-desktop"},
		{name: "a tap", ref: "cask:example/tools/notes", was: "example/tools/notes", now: "example/tools/notes-desktop"},
		{name: "moved to Homebrew's own", ref: "cask:example/tools/notes", was: "example/tools/notes", now: "notes-desktop"},
		{name: "moved without a new name", ref: "cask:example/tools/notes", was: "example/tools/notes", now: "notes"},
		{name: "still in its old folder", ref: "cask:notes-desktop", was: "notes", now: "notes-desktop", has: "notes"},
		{name: "the token alone for a tap", ref: "cask:notes", was: "example/tools/notes", now: "example/tools/notes-desktop", left: true},
		{name: "a formula of a tap", ref: "example/tools/notes", was: "example/tools/notes", now: "example/tools/notes-desktop"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.has == "" {
				test.has = test.now
			}
			homebrew := &fakebrew.Homebrew{
				Has:     []fakebrew.Package{{Name: test.has, Version: "3.4", Cask: strings.HasPrefix(test.ref, caskPrefix)}},
				Renames: map[string]string{test.was: test.now},
			}
			d := &BrewDriver{ExecCommand: homebrew.Command}
			if is, _, err := d.Detect(test.ref); err != nil || !is {
				t.Errorf("a look: %v, %v", is, err)
			}
			if all, err := d.DetectBatch([]string{test.ref}); err != nil || !all[test.ref].Installed || all[test.ref].Version != "3.4" {
				t.Errorf("a look at all: %+v, %v", all, err)
			}
			homebrew.Calls()
			if result, err := d.Install(test.ref); err != nil || result.Status != driver.StatusPresent || len(callsWith(homebrew, "install")) > 0 {
				t.Errorf("an install over the app of the person: %+v, %v", result, err)
			}
			want := driver.StatusUninstalled
			if test.left {
				want = driver.StatusLeft
			}
			if result, err := d.Uninstall(test.ref); err != nil || result.Status != want || (len(homebrew.Has) > 0) != test.left {
				t.Errorf("an undo: %+v, %v, and Homebrew has %+v", result, err, homebrew.Has)
			}
		})
	}
}

// An install with the former name brings the package of today, and an undo of that run removes it.
func TestAnInstallWithAFormerNameCanBeUndone(t *testing.T) {
	for ref, tap := range map[string]string{
		"cask:notes": "", "cask:example/tools/viewer": "", "cask:lamp": "example/tools", "example/tools/viewer": "", "lamp": "example/tools",
	} {
		homebrew := &fakebrew.Homebrew{Renames: map[string]string{
			"notes": "notes-desktop", "example/tools/viewer": "example/tools/looker", "example/tools/lamp": "example/tools/light"}}
		d := &BrewDriver{ExecCommand: homebrew.Command}
		if result, err := d.Install(ref); err != nil || result.Status != driver.StatusInstalled || result.Tap != tap || len(homebrew.Has) != 1 {
			t.Errorf("%s: %+v, %v, want the tap %q", ref, result, err, tap)
		}
		if tap != "" { // as a rollback names it
			name, isCask := parseRef(ref)
			ref = tap + "/" + name
			if isCask {
				ref = caskPrefix + ref
			}
		}
		if result, err := d.Uninstall(ref); err != nil || result.Status != driver.StatusUninstalled || len(homebrew.Has) != 0 {
			t.Errorf("%s: the undo: %+v, %v", ref, result, err)
		}
	}
}

func TestWithoutAnAnswerNothingIsInstalledOrRemoved(t *testing.T) {
	for _, ref := range []string{"cask:notes", "cask:example/tools/notes", "example/tools/notes"} {
		name, isCask := parseRef(ref)
		question := "info --formula --json=v2 " + name
		if isCask {
			question = "info --cask --json=v2 " + name
		}
		homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "notes-desktop", Version: "3.4", Cask: isCask}}, Down: []string{question}}
		d := &BrewDriver{ExecCommand: homebrew.Command}
		if is, _, err := d.Detect(ref); is || !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%s: a look: %v, %v", ref, is, err)
		}
		if all, err := d.DetectBatch([]string{ref}); err != nil || !errors.Is(all[ref].Err, ErrNoAnswer) {
			t.Errorf("%s: a look at all: %+v, %v", ref, all, err)
		}
		if result, err := d.Install(ref); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%s: an install: %+v, %v", ref, result, err)
		}
		if result, err := d.Uninstall(ref); err != nil || result.Status != driver.StatusFailed {
			t.Errorf("%s: an undo: %+v, %v", ref, result, err)
		}
		if changes := slices.DeleteFunc(homebrew.Calls(), func(call string) bool { return !strings.Contains(call, "install") }); len(changes) > 0 {
			t.Errorf("%s: %q", ref, changes)
		}
	}
}

// Homebrew says nothing about a cask of a tap that is not trusted, but it installs one that is named with its tap.
func TestATapThatIsNotTrustedStopsNoInstall(t *testing.T) {
	const ref = "cask:example/tools/notes"
	homebrew := &fakebrew.Homebrew{Distrusts: []string{"example/tools"}}
	d := &BrewDriver{ExecCommand: homebrew.Command}
	if all, err := d.DetectBatch([]string{ref}); err != nil || all[ref].Installed || all[ref].Err != nil {
		t.Errorf("a look: %+v, %v", all, err)
	}
	if result, err := d.Install(ref); err != nil || result.Status != driver.StatusInstalled {
		t.Errorf("an install: %+v, %v", result, err)
	}

	// The cask has a new name in its tap, and the person has it already. The run must not call it its own.
	homebrew = &fakebrew.Homebrew{Distrusts: []string{"example/tools"}, Has: []fakebrew.Package{{Name: "example/tools/viewer", Version: "1.0", Cask: true}}}
	d = &BrewDriver{ExecCommand: homebrew.Command}
	homebrew.Renames = map[string]string{ref[len(caskPrefix):]: "example/tools/viewer"}
	if result, err := d.Install(ref); err == nil && result.Status == driver.StatusInstalled {
		t.Errorf("an install over the app of the person: %+v", result)
	}
	if result, err := d.Uninstall(ref); err != nil || result.Status != driver.StatusFailed || len(homebrew.Has) != 1 {
		t.Errorf("an undo: %+v, %v", result, err)
	}
}

// Without the tap Homebrew does not know that its cask has a new name.
func TestATapThatIsGoneStopsNoInstall(t *testing.T) {
	const cask, formula = "cask:example/tools/notes", "example/tools/notes"
	homebrew := &fakebrew.Homebrew{Untapped: []string{"example/tools"}, Has: []fakebrew.Package{{Name: "example/tools/notes-desktop", Version: "3.4", Cask: true}},
		Renames: map[string]string{formula: "example/tools/notes-desktop"}}
	d := &BrewDriver{ExecCommand: homebrew.Command}
	if result, err := d.Uninstall(cask); err != nil || result.Status != driver.StatusFailed || len(homebrew.Has) != 1 {
		t.Errorf("an undo: %+v, %v", result, err)
	}
	if result, err := d.Uninstall(formula); err != nil || result.Status != driver.StatusAbsent {
		t.Errorf("an undo of a formula: %+v, %v", result, err)
	}
	if result, err := d.Install(cask); err != nil || result.Status != driver.StatusPresent {
		t.Errorf("an install over the app of the person: %+v, %v", result, err)
	}

	homebrew.Has, homebrew.Renames, homebrew.Untapped = nil, nil, []string{"example/tools"}
	if result, err := d.Install(cask); err != nil || result.Status != driver.StatusInstalled {
		t.Errorf("an install: %+v, %v", result, err)
	}
}

// Homebrew can end well and bring nothing. That is no install.
func TestAnInstallThatBringsNothingIsNone(t *testing.T) {
	for _, ref := range []string{"cask:notes", "cask:example/tools/notes", "example/tools/notes"} {
		homebrew := &fakebrew.Homebrew{Idle: true}
		if result, err := (&BrewDriver{ExecCommand: homebrew.Command}).Install(ref); err != nil || result.Status != driver.StatusFailed {
			t.Errorf("%s: %+v, %v", ref, result, err)
		}
	}
}

// One name that Homebrew does not know makes the whole answer fail.
func TestOneQuestionForAllMissingNames(t *testing.T) {
	for _, test := range []struct {
		missing, questions int
		unknown            bool
		found              bool
	}{
		{missing: 1, questions: 1, found: true},
		{missing: 30, questions: 1, found: true},
		{missing: 1, questions: 1, unknown: true},
		{missing: 4, questions: 1 + 4, unknown: true, found: true},
		{missing: 30, questions: 1, unknown: true}, // too many to ask one by one
	} {
		homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "notes-desktop", Version: "3.4", Cask: true}, {Name: "player", Version: "1.0", Cask: true}},
			Renames: map[string]string{"notes": "notes-desktop"}}
		refs := []string{"cask:player"}
		for i := range test.missing - 1 {
			refs = append(refs, fmt.Sprintf("cask:absent-%d", i))
		}
		if refs = append(refs, "cask:notes"); test.unknown {
			_, name, _ := strings.Cut(refs[1], ":")
			homebrew.Unknown = []string{name}
		}
		all, err := (&BrewDriver{ExecCommand: homebrew.Command}).DetectBatch(refs)
		if err != nil || all["cask:notes"].Installed != test.found || !all["cask:player"].Installed {
			t.Errorf("%+v: %+v, %v", test, all["cask:notes"], err)
		}
		for ref, one := range all {
			if one.Err != nil || strings.Contains(ref, "absent") && one.Installed {
				t.Errorf("%+v: %s is %+v", test, ref, one)
			}
		}
		if asked := callsWith(homebrew, "info"); len(asked) != test.questions {
			t.Errorf("%+v: %d questions", test, len(asked))
		}
	}

	// Homebrew leaves out the second name of one package, so the answers do not stand beside the names.
	homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "notes-desktop", Version: "3.4", Cask: true}}, Renames: map[string]string{"lamp": "light", "notes": "notes-desktop"}}
	all, err := (&BrewDriver{ExecCommand: homebrew.Command}).DetectBatch([]string{"cask:Lamp", "cask:lamp", "cask:notes"})
	if err != nil || all["cask:Lamp"].Installed || all["cask:lamp"].Installed || !all["cask:notes"].Installed {
		t.Errorf("two names of one package: %+v, %v", all, err)
	}

	homebrew = &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: "player", Version: "1.0", Cask: true}}}
	if _, err := (&BrewDriver{ExecCommand: homebrew.Command}).DetectBatch([]string{"cask:player"}); err != nil || len(callsWith(homebrew, "info")) > 0 {
		t.Errorf("a question although nothing is missing, %v", err)
	}
}

// The texts are from the source of Homebrew.
func TestWhatHomebrewSaysAboutANameThatItCannotShow(t *testing.T) {
	for says, want := range map[string]error{
		"Error: Cask 'notes' is unavailable: No Cask with this name exists.":                                         errNoName,
		"Error: No available formula with the name \"notes\". Did you mean votes?":                                   errNoName,
		"Error: Cask 'example/tools/notes' is unavailable\nThis command requires the tap example/tools.":             errTapNotRead,
		"Error: Refusing to load cask example/tools/notes from untrusted tap example/tools.":                         errTapNotRead,
		"Error: Cask 'notes' is unavailable: '/example/notes.rb' is not readable.":                                   ErrNoAnswer,
		"Error: Cask 'notes' is unreadable: undefined method 'example'":                                              ErrNoAnswer,
		"Error: No available formula with the name \"notes\".\nIn formula file: /example/notes.rb\nExpected a class": ErrNoAnswer,
		"": ErrNoAnswer,
	} {
		d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{"info": {exitCode: 1, stderr: says}}, nil)}
		if _, err := d.info(true, []string{"notes"}); err != want {
			t.Errorf("%q is %v, want %v", says, err, want)
		}
	}
}

// A former token is one of its own tap. The package of another tap with that token is another app.
func TestAFormerTokenOfAnotherTapIsAnotherPackage(t *testing.T) {
	for has, there := range map[string]bool{"example/tools/notes": false, "notes": true} {
		homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: has, Version: "3.4", Cask: true}}, Renames: map[string]string{"notes": "notes-desktop"}}
		d := &BrewDriver{ExecCommand: homebrew.Command}
		if is, _, err := d.Detect("cask:notes-desktop"); err != nil || is != there {
			t.Errorf("with %s a look says %v, %v", has, is, err)
		}
	}
}
