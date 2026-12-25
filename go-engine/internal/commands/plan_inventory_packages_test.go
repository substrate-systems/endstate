// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// A program that the host's own package manager already provides is present,
// not installed a second time through Nix, even when the manifest names it
// only in sourceInventory under another distribution's package name.
func TestPlanLinux_InventoryToolTheHostAlreadyHasIsNotInstalledAgain(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", repo)
	mfPath := writeTempManifest(t, `{
  "version": 1, "name": "inventory-only", "additiveOnly": true,
  "apps": [],
  "sourceInventory": { "apt": ["fd-find", "ruby-full"] }
}`)
	placeOnHostOS(t, "linux")
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"fd-find": true}})
	fr := &fakeRealizer{}
	withRealizerOnly(fr, func() {
		raw, planErr := RunPlan(PlanFlags{Manifest: mfPath})
		if planErr != nil {
			t.Fatalf("plan: %+v", planErr)
		}
		var planned []string
		for _, installable := range fr.lastPlanArgs {
			planned = append(planned, installable.ID)
		}
		sort.Strings(planned)
		if got := strings.Join(planned, ","); got != "ruby" {
			t.Errorf("packages planned for install = %q, want only ruby", got)
		}
		present := ""
		for _, action := range raw.(*PlanResult).Actions {
			if action.ID == "fd" && action.CurrentStatus == driver.StatusPresent {
				present = action.Driver
			}
		}
		if present != "dnf" {
			t.Errorf("fd should be present through the host's dnf, got driver %q in %+v", present, raw.(*PlanResult).Actions)
		}
	})
}
