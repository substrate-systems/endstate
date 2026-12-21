// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// A Windows capture lists Endstate itself. A host that runs Endstate must
// never report it unsupported or install it again: the running engine
// already provides it.
const endstateOwnAppManifest = `{
  "version": 1, "name": "own-app",
  "apps": [
    { "id": "endstate", "displayName": "Endstate", "refs": { "windows": "SubstrateSystems.Endstate" } }
  ]
}`

func TestPlanAndVerify_EndstateIsProvidedByTheRunningEngine(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", repo)
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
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
				if action.CurrentStatus != driver.StatusPresent || action.PlannedAction != "none" {
					t.Errorf("Endstate plan action = %+v, want present with nothing to do", action)
				}
				if action.Mapping == nil || action.Mapping.ModuleID != "apps.endstate" || action.Mapping.Class != "exact" || action.Mapping.Note == "" {
					t.Errorf("Endstate mapping = %+v, want the apps.endstate module, exact, with a note", action.Mapping)
				}
				if plan.Plan.Skipped != 0 || plan.Plan.AlreadyPresent != 1 {
					t.Errorf("plan summary = %+v, want Endstate counted as present and nothing skipped", plan.Plan)
				}
			})

			withRealizerOnly(&fakeRealizer{}, func() {
				raw, verifyErr := RunVerify(VerifyFlags{Manifest: mfPath})
				if verifyErr != nil {
					t.Fatalf("verify: %+v", verifyErr)
				}
				result := raw.(*VerifyResult)
				if len(result.Results) != 1 || result.Results[0].Status != "pass" || result.Results[0].Reason != ReasonHostProvided {
					t.Errorf("Endstate verify results = %+v, want one pass with reason host_provided", result.Results)
				}
			})
		})
	}
}
