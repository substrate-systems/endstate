// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew/fakebrew"
)

// A row of `brew list --versions` can have several versions, and the newest one counts, or none.
func TestTheVersionsThatHomebrewLists(t *testing.T) {
	d := &BrewDriver{ExecCommand: scriptedByVector(map[string]scriptedResponse{
		"list --formula --versions": {stdout: "\n  \nnode 20.11.0\nopenssl@3 3.2.0 3.2.1\nsomepkg\n\n"},
	})}
	got, err := d.DetectBatch([]string{"node", "openssl@3", "somepkg"})
	want := map[string]driver.DetectResult{
		"node":      {Installed: true, DisplayName: "node", Version: "20.11.0"},
		"openssl@3": {Installed: true, DisplayName: "openssl@3", Version: "3.2.1"},
		"somepkg":   {Installed: true, DisplayName: "somepkg"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("found %+v, %v, want %+v", got, err, want)
	}
}

// ---------------------------------------------------------------------------
// DetectBatch
// ---------------------------------------------------------------------------

func TestDetectBatch_FormulaeVersionsAndMisses(t *testing.T) {
	var calls [][]string
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"list": {exitCode: 0, stdout: "node 20.11.0\nripgrep 14.1.0\n"},
	}, &calls)}

	results, err := d.DetectBatch([]string{"node", "ripgrep", "not-installed"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r := results["node"]; !r.Installed || r.Version != "20.11.0" || r.DisplayName != "node" {
		t.Errorf("node result = %+v, want installed 20.11.0", r)
	}
	if r := results["ripgrep"]; !r.Installed || r.Version != "14.1.0" {
		t.Errorf("ripgrep result = %+v, want installed 14.1.0", r)
	}
	if r := results["not-installed"]; r.Installed || r.Version != "" {
		t.Errorf("not-installed result = %+v, want absent with no version", r)
	}

	// Only one `brew list --versions` (formula) call — no --cask call when no
	// cask refs are present.
	listVersionCalls := 0
	for _, c := range calls {
		joined := strings.Join(c, " ")
		if strings.Contains(joined, "list --formula --versions") || strings.Contains(joined, "list --cask --versions") {
			listVersionCalls++
		}
		if strings.Contains(joined, "--cask") {
			t.Errorf("no cask refs present, must not query --cask: %v", calls)
		}
	}
	if listVersionCalls != 1 {
		t.Errorf("expected exactly one list --versions call, got %d (%v)", listVersionCalls, calls)
	}
}

// Homebrew keeps one package of a name. A reference with a tap means the one of this tap alone, in every question.
func TestAReferenceWithATapMeansThePackageOfThatTap(t *testing.T) {
	const own, mine, other = "homebrew", "example/tools", "example/other"
	for _, kind := range []struct{ prefix, list, ownTap string }{{"", "--formula", "homebrew/core"}, {"cask:", "--cask", "homebrew/cask"}} {
		for _, test := range []struct {
			installed string            // its full name
			unread    bool              // Homebrew cannot read it any more
			down      bool              // Homebrew does not say the taps
			want      map[string]string // yes, no, or unknown, by the tap of the reference
		}{
			{"viewer", false, false, map[string]string{"": "yes", own: "yes", mine: "no"}},
			{"example/tools/viewer", false, false, map[string]string{"": "yes", own: "no", mine: "yes", other: "no"}},
			{"viewer", true, false, map[string]string{"": "yes", own: "no", mine: "no"}},
			{"viewer", false, true, map[string]string{"": "yes", own: "unknown", mine: "unknown", other: "unknown"}},
		} {
			homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: test.installed, Version: "3.4", Cask: kind.prefix != "", Unreadable: test.unread}}}
			if test.down {
				homebrew.Down = []string{"list " + kind.list + " --full-name"}
			}
			version := map[bool]string{false: "3.4"}[test.unread && kind.prefix != ""]
			d := &BrewDriver{ExecCommand: homebrew.Command}
			for tap, want := range test.want {
				ref := kind.prefix + "viewer"
				if tap == own {
					ref = kind.prefix + kind.ownTap + "/Viewer"
				} else if tap != "" {
					ref = kind.prefix + tap + "/Viewer"
				}
				all, err := d.DetectBatch([]string{ref, kind.prefix + "example/tools/absent"})
				if err != nil {
					t.Fatal(err)
				}
				got := map[bool]string{true: "yes", false: "no"}[all[ref].Installed]
				if all[ref].Err != nil {
					got = "unknown"
				}
				if got != want || all[ref].Version != map[bool]string{true: version}[want == "yes"] {
					t.Errorf("%s with %+v: %+v, want %s", ref, test, all[ref], want)
				}
				if absent := all[kind.prefix+"example/tools/absent"]; absent.Installed || absent.Err != nil {
					t.Errorf("a package that is not in the list: %+v", absent)
				}
				if tap == "" {
					continue // Homebrew itself answers for a name alone
				}
				if one, _, err := d.Detect(ref); one != (want == "yes") || (err != nil) != (want == "unknown") {
					t.Errorf("%s beside %q alone: %v, %v, want %s", ref, test.installed, one, err, want)
				}
			}
		}
	}
}

// Homebrew ends well when it finds the package of another tap in the place of the one to install, and it
// would remove that one too.
func TestThePackageOfAnotherTapIsNeitherInstalledNorRemoved(t *testing.T) {
	for _, ref := range []string{"cask:example/tools/viewer", "example/tools/viewer"} {
		for full, want := range map[string][2]string{
			"viewer":               {driver.StatusFailed, driver.StatusLeft},
			"example/tools/viewer": {driver.StatusPresent, driver.StatusUninstalled},
		} {
			homebrew := &fakebrew.Homebrew{Has: []fakebrew.Package{{Name: full, Version: "3.4", Cask: strings.HasPrefix(ref, caskPrefix)}}}
			d := &BrewDriver{ExecCommand: homebrew.Command}
			installed, err := d.Install(ref)
			if err != nil || installed.Status != want[0] {
				t.Errorf("install %s beside %s: %+v, %v", ref, full, installed, err)
			}
			removed, err := d.Uninstall(ref)
			if err != nil || removed.Status != want[1] {
				t.Errorf("uninstall %s beside %s: %+v, %v", ref, full, removed, err)
			}
		}
	}
}

func TestDetectBatch_CaskVersions(t *testing.T) {
	var calls [][]string
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		// args[0] is "list" for both formula and cask version listings; the
		// scriptedCommand keys on args[0], so both share this response. We supply
		// cask-shaped output and assert the --cask flag was passed.
		"list": {exitCode: 0, stdout: "firefox 122.0\n"},
	}, &calls)}

	results, err := d.DetectBatch([]string{"cask:firefox", "cask:not-a-cask"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r := results["cask:firefox"]; !r.Installed || r.Version != "122.0" || r.DisplayName != "firefox" {
		t.Errorf("firefox cask result = %+v, want installed 122.0", r)
	}
	if r := results["cask:not-a-cask"]; r.Installed {
		t.Errorf("absent cask should be Installed=false: %+v", r)
	}
	// The cask version listing must pass --cask.
	sawCaskList := false
	for _, c := range calls {
		if strings.Contains(strings.Join(c, " "), "list --cask --versions") {
			sawCaskList = true
		}
	}
	if !sawCaskList {
		t.Errorf("expected a `brew list --cask --versions` call: %v", calls)
	}
}

func TestDetectBatch_MixedFormulaAndCask(t *testing.T) {
	var calls [][]string
	// Both formula and cask listings key on "list"; supply a superset of output
	// (both maps get the same parse, but each ref reads from the right kind).
	d := &BrewDriver{ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"list": {exitCode: 0, stdout: "node 20.11.0\nfirefox 122.0\n"},
	}, &calls)}

	results, err := d.DetectBatch([]string{"node", "cask:firefox"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r := results["node"]; !r.Installed || r.Version != "20.11.0" {
		t.Errorf("node = %+v, want installed 20.11.0", r)
	}
	if r := results["cask:firefox"]; !r.Installed || r.Version != "122.0" {
		t.Errorf("firefox cask = %+v, want installed 122.0", r)
	}
	// Two listing calls: one formula, one cask.
	formula, cask := false, false
	for _, c := range calls {
		joined := strings.Join(c, " ")
		if joined == "brew list --formula --versions" {
			formula = true
		}
		if joined == "brew list --cask --versions" {
			cask = true
		}
	}
	if !formula || !cask {
		t.Errorf("expected both formula and cask version listings; calls=%v", calls)
	}
}
