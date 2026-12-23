// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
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
		describePackages(result, apps)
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
		"darwin":  `"driver": "winget", "refs": {"windows": "Example.Demo", "linux": "demo"}`,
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

// A list with only manual apps needs no package manager, so it starts no setup of one.
func TestManualAppsNeedNoBackendOnMacOS(t *testing.T) {
	placeOnHostOS(t, "darwin")
	var needed []bootstrap.Backend
	original := bootstrapBackendsFn
	bootstrapBackendsFn = func(backends []bootstrap.Backend, _ bool, _ Consent, _ *events.Emitter) (map[bootstrap.Backend]bool, *envelope.Error) {
		needed = append(needed, backends...)
		return map[bootstrap.Backend]bool{bootstrap.BackendBrew: true}, nil
	}
	t.Cleanup(func() { bootstrapBackendsFn = original })
	const manual = `{"id": "demo", "driver": "winget", "refs": {"windows": "Example.Demo"}, "manual": {"verifyPath": "/nonexistent/demo"}}`
	for apps, want := range map[string][]bootstrap.Backend{
		manual: nil,
		manual + `, {"id": "player", "driver": "brew", "refs": {"darwin": "cask:player"}}`: {bootstrap.BackendBrew},
	} {
		needed = nil
		path := writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [`+apps+`]}`)
		withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, func() {
			if _, envErr := RunApply(ApplyFlags{Manifest: path, BootstrapBackends: true, DryRun: true}); envErr != nil {
				t.Fatalf("RunApply: %+v", envErr)
			}
		})
		if !slices.Equal(needed, want) {
			t.Errorf("needed backends = %v, want %v", needed, want)
		}
	}
}

// Entries can share an id and a reference. Each row then has its own version.
func TestRowsWithOneIDKeepTheirOwnVersion(t *testing.T) {
	placeOnHostOS(t, "windows")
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
	describePackages(result, apps)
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
