// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// The rows of plan and preview name the package itself: its reference, the version
// that the setup asks for, and a source that is not the driver's standard one.
func TestPackageRowsNameVersionAndSource(t *testing.T) {
	placeOnHostOS(t, "darwin")
	path := writeTempManifest(t, `{
  "version": 1, "name": "demo",
  "apps": [
    { "id": "hello", "displayName": "Hello", "version": "2.12", "refs": { "darwin": "nixpkgs#hello" } },
    { "id": "demo", "refs": { "darwin": "github:example/tools#demo" } },
    { "id": "editor", "version": "3.1", "driver": "brew", "refs": { "darwin": "example/tools/editor" } },
    { "id": "player", "driver": "brew", "refs": { "darwin": "cask:player" } }
  ]
}`)
	type row struct{ ref, version, otherSource string }
	want := map[string]row{
		"hello":  {ref: "nixpkgs#hello", version: "2.12"},
		"demo":   {ref: "github:example/tools#demo", otherSource: "github:example/tools"},
		"editor": {ref: "example/tools/editor", version: "3.1", otherSource: "example/tools"},
		"player": {ref: "cask:player"},
	}
	check := func(t *testing.T, got map[string]row) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("rows = %+v, want %+v", got, want)
		}
		for id, expected := range want {
			if got[id] != expected {
				t.Errorf("%s: row = %+v, want %+v", id, got[id], expected)
			}
		}
	}
	backend := func() *fakeRealizer {
		return &fakeRealizer{planDiff: realizer.Diff{ToAdd: []realizer.Installable{{ID: "hello", Ref: "nixpkgs#hello"}, {ID: "demo", Ref: "github:example/tools#demo"}}}}
	}
	brew := func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }

	t.Run("plan", func(t *testing.T) {
		withRealizerAndBrew(backend(), brew, func() {
			got := map[string]row{}
			for _, a := range planForPath(t, path).Actions {
				got[a.ID] = row{a.Ref, a.Version, a.OtherSource}
			}
			check(t, got)
		})
	})
	t.Run("preview", func(t *testing.T) {
		var buf bytes.Buffer
		original := newApplyEmitterFn
		newApplyEmitterFn = func(runID string, enabled bool) *events.Emitter {
			return events.NewEmitterWithWriter(runID, enabled, &buf)
		}
		t.Cleanup(func() { newApplyEmitterFn = original })
		withRealizerAndBrew(backend(), brew, func() {
			raw, envErr := RunApply(ApplyFlags{Manifest: path, DryRun: true, Events: "jsonl"})
			if envErr != nil {
				t.Fatalf("RunApply: %+v", envErr)
			}
			got := map[string]row{}
			for _, a := range raw.(*ApplyResult).Actions {
				got[a.ID] = row{derefRef(a.Ref), a.Version, a.OtherSource}
			}
			check(t, got)
		})
		sources := map[string]string{}
		for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
			var event struct{ Event, ID, OtherSource string }
			if err := json.Unmarshal(line, &event); err != nil {
				t.Fatal(err)
			}
			if event.Event == "item" {
				sources[event.ID] = event.OtherSource
			}
		}
		for _, expected := range want {
			if got, seen := sources[expected.ref]; !seen || got != expected.otherSource {
				t.Errorf("event of %s: seen %t, source %q, want %q", expected.ref, seen, got, expected.otherSource)
			}
		}
	})
}

// A plan for another system names the package of that system, with its source and the
// version that the setup asks for. The package of this computer does not count.
func TestPlanTargetNamesVersionAndSourceOfItsSystem(t *testing.T) {
	writeTargetCatalogue(t)
	path := writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [
  {"id": "demo", "version": "1.2", "refs": {"linux": "github:example/tools#demo", "darwin": "github:example/other#demo", "windows": "Example.Demo"}},
  {"id": "player", "version": "3.4", "driver": "brew", "refs": {"darwin": "example/tools/player"}}
]}`)
	type row struct{ ref, version, otherSource string }
	wantDemo := map[string]row{
		"linux":   {"github:example/tools#demo", "1.2", "github:example/tools"},
		"darwin":  {"github:example/other#demo", "1.2", "github:example/other"},
		"windows": {"Example.Demo", "1.2", ""},
	}
	for _, goos := range modules.PlatformOSes() {
		newComputer(t, goos)
		for _, target := range modules.PlatformOSes() {
			plan := runTargetPlan(t, PlanFlags{Manifest: path, Target: target})
			a := plan.row("demo")
			if got := (row{a.Ref, a.Version, a.OtherSource}); got != wantDemo[target] {
				t.Errorf("plan --target %s on %s: demo = %+v, want %+v", target, goos, got, wantDemo[target])
			}
			if target != "darwin" {
				continue // no package of the player there
			}
			a = plan.row("player")
			if got, want := (row{a.Ref, a.Version, a.OtherSource}), (row{"example/tools/player", "3.4", "example/tools"}); got != want {
				t.Errorf("plan --target darwin on %s: player = %+v, want %+v", goos, got, want)
			}
		}
	}
}

// On a package that is there, version stays the version that is installed.
func TestRequestedVersionNeverHidesTheInstalledOne(t *testing.T) {
	ref := "Example.Demo"
	apps := []manifest.App{{ID: "demo", Version: "2.0", Refs: map[string]string{"windows": ref}}}
	for status, want := range map[string]string{
		driver.StatusPresent: "", driver.StatusInstalled: "",
		"to_install": "2.0", driver.StatusFailed: "2.0", driver.StatusSkipped: "2.0",
	} {
		result := &ApplyResult{Actions: []ApplyAction{
			{ID: "demo", Ref: &ref, Driver: "winget", Status: status},
			{ID: "demo", Ref: &ref, Driver: "winget", Status: status, Version: "1.0"},
		}}
		describePackages(result, apps, "windows")
		if got := result.Actions[0].Version; got != want {
			t.Errorf("%s: version = %q, want %q", status, got, want)
		}
		if got := result.Actions[1].Version; got != "1.0" {
			t.Errorf("%s: version = %q, want the known 1.0", status, got)
		}
	}
}

// An app with manual steps and no package for this system is manual in every command,
// whatever driver and package it names for another system.
func TestManualAppWithoutAPackageHereStaysManual(t *testing.T) {
	for goos, app := range map[string]string{
		"darwin":  `"refs": {"windows": "Example.Demo", "linux": "demo"}`,
		"linux":   `"driver": "winget", "refs": {"windows": "Example.Demo", "darwin": "demo"}`,
		"windows": `"driver": "brew", "refs": {"darwin": "cask:demo", "linux": "demo"}`,
	} {
		t.Run(goos, func(t *testing.T) {
			placeOnHostOS(t, goos)
			path := writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [
  {"id": "demo", `+app+`, "manual": {"verifyPath": "/nonexistent/demo", "instructions": "x"}}
]}`)
			check := func() {
				plan := planForPath(t, path).Actions
				if len(plan) != 1 || plan[0].Driver != "manual" || plan[0].Ref != "" || plan[0].PlannedAction != "install" {
					t.Errorf("plan = %+v, want one manual row", plan)
				}
				raw, envErr := RunApply(ApplyFlags{Manifest: path, DryRun: true})
				if envErr != nil {
					t.Fatalf("RunApply: %+v", envErr)
				}
				if got := raw.(*ApplyResult).Actions; len(got) != 1 || got[0].Driver != "manual" || got[0].Ref != nil {
					t.Errorf("preview = %+v, want one manual row", got)
				}
				raw, envErr = RunVerify(VerifyFlags{Manifest: path})
				if envErr != nil {
					t.Fatalf("RunVerify: %+v", envErr)
				}
				if got := raw.(*VerifyResult).Results; len(got) != 1 || got[0].Driver != "manual" || got[0].Ref != "" {
					t.Errorf("verify = %+v, want one manual row", got)
				}
			}
			if goos == "windows" {
				withMockDriver(&mockDriver{}, check)
			} else {
				withRealizerAndBrew(&fakeRealizer{}, nil, check)
			}
		})
	}
}

// Whatever driver such an app names, no package lane of the system takes it.
func TestAnAppThatThePersonInstallsIsInNoPackageLane(t *testing.T) {
	for _, goos := range modules.PlatformOSes() {
		for _, name := range []string{"", "winget", "chocolatey", "brew", "flatpak"} {
			refs := map[string]string{"windows": "example", "darwin": "example", "linux": "example"}
			delete(refs, goos)
			apps := []manifest.App{{ID: "demo", Driver: name, Refs: refs, Manual: &manifest.ManualApp{VerifyPath: "~/demo"}}}
			byHand, rest := partitionManualApps(apps, goos)
			flatpaks, _ := partitionFlatpakApps(apps, goos)
			brew, unsupported, _ := partitionRealizerLanes(apps, goos)
			if len(byHand) != 1 || len(rest)+len(flatpaks)+len(brew)+len(unsupported) != 0 {
				t.Errorf("%s, driver %q: by hand %v, rest %v, flatpak %v, brew %v, unsupported %v", goos, name, byHand, rest, flatpaks, brew, unsupported)
			}
			refs[goos] = "example"
			if byHand, _ = partitionManualApps(apps, goos); len(byHand) != 0 {
				t.Errorf("%s, driver %q: an app with a package here is by hand", goos, name)
			}
		}
	}
}

// Entries can share an id and a reference. Each row then has its own version.
func TestRowsWithOneIDKeepTheirOwnVersion(t *testing.T) {
	refs := map[string]string{"linux": "demo", "windows": "demo"}
	apps := []manifest.App{
		{ID: "demo", Version: "0", Refs: map[string]string{"darwin": "demo"}, Manual: &manifest.ManualApp{VerifyPath: "x"}},
		{ID: "demo", Version: "3", Driver: "chocolatey", Refs: refs},
		{ID: "demo", Version: "1", Refs: refs},
		{ID: "demo", Version: "2", Driver: "winget", Refs: refs},
		{ID: "demo", Version: "4", Refs: map[string]string{"windows": "example/demo"}},
	}
	rows := []planner.PlanAction{
		{ID: "demo", Ref: "demo", Driver: "winget"}, {ID: "demo", Ref: "demo", Driver: "winget"},
		{ID: "demo", Ref: "demo", Driver: "chocolatey"}, {ID: "demo", Ref: "example/demo", Driver: "winget"},
	}
	result := &PlanResult{Actions: rows}
	describePackages(result, apps, "windows")
	for i, want := range []string{"1", "2", "3", "4"} {
		if got := result.Actions[i].Version; got != want {
			t.Errorf("row %d: version = %q, want %q", i, got, want)
		}
	}
}

func planForPath(t *testing.T, path string) *PlanResult {
	t.Helper()
	raw, envErr := RunPlan(PlanFlags{Manifest: path})
	if envErr != nil {
		t.Fatalf("RunPlan: %+v", envErr)
	}
	return raw.(*PlanResult)
}

// A cask goes to Homebrew with and without a driver. Two apps with one id and one cask keep
// their versions apart, in the order of the apps.
func TestVersionsOfTwoAppsWithOneCask(t *testing.T) {
	placeOnHostOS(t, "darwin")
	path := writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [
    {"id": "demo", "version": "1", "refs": {"darwin": "cask:player"}},
    {"id": "demo", "version": "2", "driver": "brew", "refs": {"darwin": "cask:player"}}
  ]}`)
	withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, func() {
		rows := planForPath(t, path).Actions
		if len(rows) != 2 || rows[0].Version != "1" || rows[1].Version != "2" {
			t.Errorf("rows = %+v, want version 1 and then 2", rows)
		}
	})
}
