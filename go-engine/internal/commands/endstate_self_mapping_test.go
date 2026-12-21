// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A Windows capture lists the Endstate desktop app. Linux and macOS run the
// engine but cannot install the desktop app from a package source yet. The
// plan must not claim the app is present, and it must say why it is left.
const endstateOwnAppManifest = `{
  "version": 1, "name": "own-app",
  "apps": [
    { "id": "endstate", "displayName": "Endstate", "refs": { "windows": "SubstrateSystems.Endstate" } }
  ]
}`

func TestPlanAndVerify_EndstateDesktopAppIsNeverClaimedPresentAndAlwaysExplained(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", repo)
	catalog, err := modules.GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			wantNote := catalog["apps.endstate"].PlatformFor(goos).Note
			if wantNote == "" {
				t.Fatalf("apps.endstate has no %s note in the catalogue", goos)
			}
			mfPath := writeTempManifest(t, endstateOwnAppManifest)
			placeOnHostOS(t, goos)
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
				fakeHostPackages{manager: distro.DNF})
			// withLinuxLanes pins the host to Linux; the macOS case needs its own.
			placeOnHostOS(t, goos)

			withRealizerOnly(&fakeRealizer{}, func() {
				raw, planErr := RunPlan(PlanFlags{Manifest: mfPath})
				if planErr != nil {
					t.Fatalf("plan: %+v", planErr)
				}
				plan := raw.(*PlanResult)
				if len(plan.Actions) != 1 {
					t.Fatalf("plan actions = %+v, want one for Endstate", plan.Actions)
				}
				action := plan.Actions[0]
				if action.CurrentStatus == driver.StatusPresent || action.PlannedAction != "skip" {
					t.Errorf("Endstate plan action = %+v, want skipped and never present", action)
				}
				mapping := action.Mapping
				if mapping == nil || mapping.ModuleID != "apps.endstate" || mapping.Class != "unsupported" ||
					mapping.Reason != modules.UnsupportedOnReason(goos) || mapping.Note != wantNote {
					t.Errorf("Endstate mapping = %+v, want apps.endstate, unsupported, %s and the module's note %q", mapping, modules.UnsupportedOnReason(goos), wantNote)
				}
				if plan.Plan.Skipped != 1 || plan.Plan.AlreadyPresent != 0 {
					t.Errorf("plan summary = %+v, want Endstate counted as skipped, not present", plan.Plan)
				}
			})

			withRealizerOnly(&fakeRealizer{}, func() {
				raw, verifyErr := RunVerify(VerifyFlags{Manifest: mfPath})
				if verifyErr != nil {
					t.Fatalf("verify: %+v", verifyErr)
				}
				result := raw.(*VerifyResult)
				if len(result.Results) != 1 || result.Results[0].Status == "pass" || result.Results[0].Reason != modules.UnsupportedOnReason(goos) {
					t.Errorf("Endstate verify results = %+v, want one skipped result with reason %s, never a pass", result.Results, modules.UnsupportedOnReason(goos))
				}
			})
		})
	}
}
