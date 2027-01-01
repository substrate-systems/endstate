// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// NEVER COMPARED WITH A REAL RUN: no fixture in this file. They follow the source of Homebrew 7.0.22
// (Library/Homebrew/cmd/outdated.rb, cmd/list.rb and cask/cask.rb). All names are invented.

const (
	chosen          = "list --installed-on-request --full-name"
	chosenBefore    = "leaves --installed-on-request" // of an older Homebrew
	outdated        = "outdated --json=v2"
	outdatedByApp   = "outdated --json=v2 --cask --greedy-auto-updates"
	caskVersions    = "list --cask --versions"
	allCasks        = "list --cask --full-name"
	caskTokens      = "list --cask"
	nothingOutdated = `{"formulae": [], "casks": []}`
)

// answers is what Homebrew says on a computer with one app of each kind.
func answers() map[string]scriptedResponse {
	return map[string]scriptedResponse{
		chosen: {stdout: "example-tool\nexample-user/tap/example-held\n"},
		outdated: {stdout: `{
  "formulae": [
    {"name": "example-library", "installed_versions": ["1.0"], "current_version": "1.1", "pinned": false, "pinned_version": null},
    {"name": "example-tool", "installed_versions": ["3.1", "3.2"], "current_version": "3.3", "pinned": false, "pinned_version": null},
    {"name": "example-user/tap/example-held", "installed_versions": ["2.0_1"], "current_version": "2.1", "pinned": true, "pinned_version": "2.0_1"}
  ],
  "casks": [
    {"name": "example-notes", "installed_versions": ["2.5.0"], "current_version": "2.6.0", "pinned": false, "pinned_version": null}
  ]
}`},
		outdatedByApp: {stdout: `{
  "formulae": [],
  "casks": [
    {"name": "example-notes", "installed_versions": ["2.5.0"], "current_version": "2.6.0", "pinned": false, "pinned_version": null},
    {"name": "example-browser", "installed_versions": ["10.0"], "current_version": "11.0", "pinned": false, "pinned_version": null}
  ]
}`},
		caskTokens:   {stdout: "example-browser\nexample-notes\nexample-paint\n"},
		caskVersions: {stdout: "example-browser 10.0\nexample-notes 2.5.0\nexample-paint latest\n"},
		allCasks:     {stdout: "example-browser\nexample-notes\nexample-user/tap/example-paint\n"},
	}
}

func listUpdates(t *testing.T, script map[string]scriptedResponse) (driver.UpdateList, []*exec.Cmd, error) {
	var ran []*exec.Cmd
	var several sync.Mutex
	d := &BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		line := strings.Join(args, " ")
		r, ok := script[line]
		if name != "brew" || !ok {
			t.Errorf("unexpected call %q %q", name, line)
		}
		cmd := fakeCommand(r.exitCode, r.stdout, "")(name, args...)
		several.Lock()
		defer several.Unlock()
		ran = append(ran, cmd)
		return cmd
	}}
	list, err := d.ListUpdates(context.Background())
	return list, ran, err
}

// The scan shows no row for a formula that only another one needs, so its update would belong to
// no app. An app that updates itself, or has no version, would show an update that never goes away.
func TestListUpdates_SeparatesTheKindsOfApps(t *testing.T) {
	got, _, err := listUpdates(t, answers())
	want := driver.UpdateList{
		Updates: []driver.Update{
			{Ref: "example-tool", Version: "3.2", Available: "3.3"},
			{Ref: "example-user/tap/example-held", Version: "2.0_1", Available: "2.1", Held: true},
			{Ref: "cask:example-notes", Version: "2.5.0", Available: "2.6.0"},
		},
		NotChecked: []driver.NotChecked{
			{Ref: "cask:example-browser", Reason: driver.UpdateByItself},
			{Ref: "cask:example-user/tap/example-paint", Reason: driver.UpdateNoVersion},
		},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("list = %+v, %v\nwant   %+v", got, err, want)
	}
}

// The first question updates Homebrew and its lists when they are a day old. The others must not do that again beside
// each other. With --greedy, also through the variables of the person, Homebrew downloads whole installers to compare them.
func TestListUpdates_HomebrewUpdatesItselfOnceAndDownloadsNoApp(t *testing.T) {
	t.Setenv("HOMEBREW_NO_AUTO_UPDATE", "")
	t.Setenv("HOMEBREW_UPGRADE_GREEDY", "1")
	t.Setenv("HOMEBREW_UPGRADE_GREEDY_CASKS", "example-paint")
	_, ran, err := listUpdates(t, answers())
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, cmd := range ran {
		_, args, _ := strings.Cut(strings.Join(cmd.Args, " "), " -- ")
		calls = append(calls, args)
		if strings.HasPrefix(args, caskTokens) {
			continue // it runs as a copy with a time limit; TestReads_DoNotUpdateHomebrew looks at these calls
		}
		env := cmd.Environ() // the last value of each variable, as the program gets it
		itself := "HOMEBREW_NO_AUTO_UPDATE=1"
		if args == outdated {
			itself = "HOMEBREW_NO_AUTO_UPDATE="
		}
		for _, want := range []string{itself, "HOMEBREW_UPGRADE_GREEDY=", "HOMEBREW_UPGRADE_GREEDY_CASKS="} {
			if !slices.Contains(env, want) {
				t.Errorf("brew %s runs without %q", args, want)
			}
		}
	}
	if want := []string{caskTokens, allCasks, caskVersions, chosen, outdated, outdatedByApp}; !slices.Equal(slices.Sorted(slices.Values(calls)), want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

func TestListUpdates_AnOlderHomebrewKnowsTheFormulaeThatNothingElseNeeds(t *testing.T) {
	want, _, _ := listUpdates(t, answers())
	script := answers()
	script[chosen], script[chosenBefore] = scriptedResponse{exitCode: 1}, script[chosen]
	if got, _, err := listUpdates(t, script); err != nil || len(want.Updates) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("list = %+v, %v\nwant   %+v", got, err, want)
	}
}

func TestListUpdates_NoUpdatesIsAnAnswer(t *testing.T) {
	got, _, err := listUpdates(t, map[string]scriptedResponse{chosen: {}, outdated: {stdout: nothingOutdated}, outdatedByApp: {stdout: nothingOutdated}, caskTokens: {}, caskVersions: {}, allCasks: {}})
	if err != nil || len(got.Updates)+len(got.NotChecked) != 0 {
		t.Fatalf("list = %+v, %v; want an empty list", got, err)
	}
}

// The calls run side by side. When two of them fetch the list of packages, one can fail.
func TestListUpdates_AsksOnceMoreWhenTheListsDisturbedEachOther(t *testing.T) {
	want, _, _ := listUpdates(t, answers())
	var asked sync.Map
	d := &BrewDriver{ExecCommand: func(name string, args ...string) *exec.Cmd {
		line := strings.Join(args, " ")
		if _, again := asked.LoadOrStore(line, true); !again && args[0] == "outdated" {
			return fakeCommand(1, "", "")(name, args...)
		}
		return fakeCommand(0, answers()[line].stdout, "")(name, args...)
	}}
	if got, err := d.ListUpdates(context.Background()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("list = %+v, %v\nwant   %+v", got, err, want)
	}
}

// A cask whose version Homebrew does not say is not checked, as one that has none.
func TestListUpdates_WithoutTheVersionsOfTheCasks(t *testing.T) {
	want, _, _ := listUpdates(t, answers())
	script := answers()
	script[caskVersions] = scriptedResponse{exitCode: 1}
	script[caskVersions+" example-browser example-notes example-paint"] = scriptedResponse{exitCode: 1}
	if got, _, err := listUpdates(t, script); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("list = %+v, %v\nwant   %+v", got, err, want)
	}
}

// One failed call of the others makes the whole answer doubtful: without the list of formulae an update would be
// missing, and without the second list an app that updates itself.
func TestListUpdates_ADoubtfulListIsNoAnswer(t *testing.T) {
	for _, call := range []string{chosen, outdated, outdatedByApp, caskTokens, allCasks} {
		script := answers()
		script[chosenBefore] = scriptedResponse{exitCode: 1}
		script[call] = scriptedResponse{exitCode: 1, stdout: script[call].stdout}
		if got, _, err := listUpdates(t, script); err == nil || len(got.Updates)+len(got.NotChecked) != 0 {
			t.Errorf("brew %s fails: list = %+v, %v; want an error and no list", call, got, err)
		}
	}
	for name, output := range map[string]string{
		"no output":       "",
		"another version": `{"outdated": []}`,
		"cut":             answers()[outdated].stdout[:200],
	} {
		script := answers()
		script[outdated] = scriptedResponse{stdout: output}
		if got, _, err := listUpdates(t, script); !errors.Is(err, driver.ErrUpdatesUnreadable) || len(got.Updates)+len(got.NotChecked) != 0 {
			t.Errorf("%s: list = %+v, %v; want an unreadable list", name, got, err)
		}
	}
}
