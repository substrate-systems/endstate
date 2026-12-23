// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The preview gives the same reason for an app that the catalogue leaves out as
// the setup itself, and calls a package by a name and not by its identity.
func TestPlanGivesTheReasonOfApplyForAnAppThatIsLeftOut(t *testing.T) {
	root := writeFixtureCatalogue(t)
	writeRepoFile(t, root, "modules/apps/fixture-notes/module.jsonc", `{"id":"apps.fixture-notes","displayName":"Fixture Notes","sensitivity":"none",
  "matches":{"winget":["Example.FixtureNotes"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"lossy","note":"Loses the plugins.","install":{"ref":"hello"},"equivalents":{"apt":["fixture-notes-bin"]}}}}`)
	t.Setenv("ENDSTATE_ROOT", root)
	placeOnHostOS(t, "linux")
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF})

	path := writeTempManifest(t, `{"version":1,"name":"fixture","additiveOnly":true,
  "apps":[{"id":"editor","displayName":"Fixture Editor","refs":{"windows":"Example.FixtureEditor"}}],
  "sourceInventory":{"apt":["fixture-tool","fixture-daemon","fixture-notes-bin","fixture-viewer"]}}`)
	choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{
  "apt:fixture-tool":{"skip":true},"apt:fixture-notes-bin":{"skip":true},"apt:fixture-viewer":{"alternative":"not-offered"}}}`)

	reasons, names := map[string]string{}, map[string]string{}
	withRealizerOnly(&fakeRealizer{}, func() {
		raw, err := RunPlan(PlanFlags{Manifest: path, Choices: choices})
		if err != nil {
			t.Fatalf("plan: %+v", err)
		}
		for _, action := range raw.(*PlanResult).Actions {
			reasons[action.ID], names[action.ID] = action.Reason, action.DisplayName
			if action.Mapping == nil || !strings.Contains(action.Mapping.SourceID, ":") {
				t.Errorf("%s lost its package identity: %+v", action.ID, action.Mapping)
			}
		}
		raw, err = RunApply(ApplyFlags{Manifest: path, Choices: choices, DryRun: true})
		if err != nil {
			t.Fatalf("apply: %+v", err)
		}
		for _, action := range raw.(*ApplyResult).Actions {
			if action.Reason == "" || reasons[action.ID] != action.Reason || names[action.ID] != action.Name {
				t.Errorf("%s: plan says %q %q, apply says %q %q", action.ID, reasons[action.ID], names[action.ID], action.Reason, action.Name)
			}
		}
	})
	for id, want := range map[string][2]string{
		"editor":                {"unsupported_on_linux", "Fixture Editor"},
		"apt:fixture-tool":      {modules.ReasonExcluded, "Fixture Tool"},
		"apt:fixture-notes-bin": {modules.ReasonExcluded, "Fixture Notes"},
		"apt:fixture-daemon":    {"unsupported_on_linux", "fixture-daemon"},
		"apt:fixture-viewer":    {modules.ReasonUnknownChoice, "fixture-viewer"},
	} {
		if reasons[id] != want[0] || names[id] != want[1] {
			t.Errorf("%s: reason %q name %q, want %v", id, reasons[id], names[id], want)
		}
	}
}

// writeRepoFile writes one file of a catalogue under root.
func writeRepoFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
