// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

// oneUnreadable is a Homebrew with a cask that it cannot read, beside two that it can read.
func oneUnreadable() (*fakebrew.Homebrew, *BrewDriver) {
	homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{
		{Name: "example-notes", Version: "1.0", Cask: true, Newer: "1.1"},
		{Name: "example-worn", Version: "2.0", Cask: true, Unreadable: true},
		{Name: "example/tools/viewer", Version: "3.4", Cask: true},
		{Name: "example-tool", Version: "4.0"},
	}}
	return homebrew, &BrewDriver{ExecCommand: homebrew.Command}
}

// Homebrew then gives no version of any cask. That is no answer to whether one is installed.
func TestACaskThatHomebrewCannotReadHidesNoOther(t *testing.T) {
	_, d := oneUnreadable()
	refs := []string{"cask:example-notes", "cask:example-worn", "cask:example/tools/viewer", "cask:viewer", "example-tool",
		"cask:example-absent", "cask:example/tools/example-worn"}
	want := map[string]driver.DetectResult{
		refs[0]: {Installed: true, DisplayName: "example-notes", Version: "1.0"},
		refs[1]: {Installed: true, DisplayName: "example-worn"},
		refs[2]: {Installed: true, DisplayName: "example/tools/viewer", Version: "3.4"},
		refs[3]: {Installed: true, DisplayName: "viewer", Version: "3.4"},
		refs[4]: {Installed: true, DisplayName: "example-tool", Version: "4.0"},
		refs[5]: {DisplayName: "example-absent"},
		refs[6]: {DisplayName: "example/tools/example-worn"}, // nobody knows its tap
	}
	got, err := d.DetectBatch(refs)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("all = %+v, %v\nwant  %+v", got, err, want)
	}
	for _, ref := range refs {
		if is, _, err := d.Detect(ref); err != nil || is != want[ref].Installed {
			t.Errorf("%s alone: %v, %v", ref, is, err)
		}
	}
	if result, err := d.Install("cask:example-worn"); err != nil || result.Status != driver.StatusPresent {
		t.Errorf("an install of the unreadable cask: %+v, %v", result, err)
	}

	packages, err := d.EnumerateInstalled()
	if want := []driver.InstalledPackage{
		{Ref: "example-tool", DisplayName: "example-tool", Version: "4.0"},
		{Ref: "cask:example-notes", DisplayName: "example-notes", Version: "1.0"},
		{Ref: "cask:example-worn", DisplayName: "example-worn", TapUnknown: true},
		{Ref: "cask:example/tools/viewer", DisplayName: "example/tools/viewer", Version: "3.4"},
	}; err != nil || !reflect.DeepEqual(packages, want) {
		t.Errorf("a capture has %+v, %v\nwant           %+v", packages, err, want)
	}

	updates, err := d.ListUpdates(context.Background())
	if want := (driver.UpdateList{
		Updates:    []driver.Update{{Ref: "cask:example-notes", Version: "1.0", Available: "1.1"}},
		NotChecked: []driver.NotChecked{{Ref: "cask:example-worn", Reason: driver.UpdateNoVersion}, {Ref: "cask:example/tools/viewer", Reason: driver.UpdateOldList}},
	}); err != nil || !reflect.DeepEqual(updates, want) {
		t.Errorf("the updates are %+v, %v\nwant            %+v", updates, err, want)
	}
}

func TestAnUndoRemovesACaskBesideOneThatHomebrewCannotRead(t *testing.T) {
	homebrew, d := oneUnreadable()
	for ref, want := range map[string]string{
		"cask:example-notes":        driver.StatusUninstalled,
		"cask:example-worn":         driver.StatusLeft,
		"cask:example/tools/viewer": driver.StatusUninstalled,
		"cask:example-absent":       driver.StatusAbsent,
	} {
		if result, err := d.Uninstall(ref); err != nil || result.Status != want {
			t.Errorf("%s: %+v, %v, want %s", ref, result, err, want)
		}
	}
	if len(homebrew.Has) != 2 || slices.ContainsFunc(homebrew.Calls(), func(call string) bool { return strings.Contains(call, "--versions") }) {
		t.Errorf("Homebrew has %+v; an undo needs no version", homebrew.Has)
	}
}

// Without an answer nobody knows what is there. That is neither "not installed" nor "from another tap".
func TestAFailedQuestionIsNoAnswer(t *testing.T) {
	for _, test := range []struct {
		down, ref string
		absent    bool // the list of what is there says so
	}{
		{down: "list --cask", ref: "cask:example-notes"},
		{down: "list --cask", ref: "cask:example-absent"},
		{down: "list --cask", ref: "cask:example/tools/viewer"},
		{down: "list --cask --full-name", ref: "cask:example/tools/viewer"},
		{down: "list --cask --full-name", ref: "cask:example/tools/example-worn"},
		{down: "list --cask --full-name", ref: "cask:example/tools/example-absent", absent: true},
	} {
		homebrew, d := oneUnreadable()
		homebrew.Down = []string{test.down}
		all, err := d.DetectBatch([]string{test.ref})
		if err != nil || all[test.ref].Installed || errors.Is(all[test.ref].Err, ErrListIncomplete) == test.absent {
			t.Errorf("%s while %q fails: %+v, %v", test.ref, test.down, all, err)
		}
		if is, _, err := d.Detect(test.ref); is || errors.Is(err, ErrListIncomplete) == test.absent {
			t.Errorf("%s alone while %q fails: %v, %v", test.ref, test.down, is, err)
		}
		want := driver.StatusFailed
		if test.absent {
			want = driver.StatusAbsent
		}
		if result, err := d.Uninstall(test.ref); err != nil || result.Status != want || len(homebrew.Has) != 4 {
			t.Errorf("an undo of %s while %q fails: %+v, %v, want %s", test.ref, test.down, result, err, want)
		}
		if updates, err := d.ListUpdates(context.Background()); err == nil {
			t.Errorf("the updates while %q fails: %+v", test.down, updates)
		}
	}

	homebrew, d := oneUnreadable()
	homebrew.Down = []string{"list --cask --full-name"}
	if result, err := d.Uninstall("cask:example-notes"); err != nil || result.Status != driver.StatusFailed {
		t.Errorf("an undo without the taps: %+v, %v", result, err)
	}
	homebrew.Down = nil
	if result, err := d.Uninstall("cask:example-notes"); err != nil || result.Status != driver.StatusUninstalled {
		t.Errorf("the same undo once Homebrew answers: %+v, %v", result, err)
	}
}

// A computer without a damaged cask needs no second look at the versions.
func TestTheUsualCaptureAsksHomebrewFiveTimes(t *testing.T) {
	homebrew, d := oneUnreadable()
	homebrew.Has[1].Unreadable = false
	if _, err := d.EnumerateInstalled(); err != nil {
		t.Fatal(err)
	}
	calls := homebrew.Calls()
	slices.Sort(calls)
	want := []string{"list --cask", "list --cask --full-name", "list --cask --versions", "list --formula --versions", "list --installed-on-request --full-name"}
	if !slices.Equal(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}
