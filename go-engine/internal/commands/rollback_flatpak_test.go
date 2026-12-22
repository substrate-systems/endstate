// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// A bare rollback of a Linux apply that ran the Nix and Flatpak lanes must
// revert both: the native Nix step and the Flatpak apps that run installed.
// Without the Flatpak lane, rollback leaves those apps installed silently.
func TestRollback_Realizer_Bare_RevertsNixAndFlatpakRun(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seed := []*provision.Generation{
		{Backend: "nix", Native: "3", RunID: "apply-old", AddedRefs: []string{"nixpkgs#old"}},
		{Backend: "flatpak", RunID: "apply-old", AddedRefs: []string{"org.example.Old"}},
		{Backend: "nix", Native: "4", RunID: "apply-new", AddedRefs: []string{"nixpkgs#jq"}},
		{Backend: "flatpak", RunID: "apply-new", AddedRefs: []string{"com.visualstudio.code"}},
	}
	for _, g := range seed {
		if err := provision.Write(g); err != nil {
			t.Fatalf("seed generation: %v", err)
		}
	}

	fp := &fakeBrewDriver{installed: map[string]bool{"com.visualstudio.code": true, "org.example.Old": true}}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{manager: distro.APT})
	fr := capableRealizer(setOf(4, "jq")).goesTo(setOf(3))
	var result *RollbackResult
	withRealizerOnly(fr, func() {
		raw, env := RunRollback(RollbackFlags{Confirm: true})
		if env != nil {
			t.Fatalf("unexpected envelope error: %+v", env)
		}
		result = raw.(*RollbackResult)
	})

	if fr.rollbackCalls != 1 || fr.lastRollbackArg != -1 {
		t.Errorf("want native Rollback(-1) once, got calls=%d arg=%d", fr.rollbackCalls, fr.lastRollbackArg)
	}
	if len(fp.uninstallCalls) != 1 || fp.uninstallCalls[0] != "com.visualstudio.code" {
		t.Fatalf("flatpak uninstall calls = %v, want only the newest run's app", fp.uninstallCalls)
	}
	if result.Backend != "mixed" || strings.Join(result.RemovedRefs, ",") != "nixpkgs#jq,com.visualstudio.code" {
		t.Errorf("result = %+v, want mixed removing nixpkgs#jq and com.visualstudio.code", result)
	}
	gens, _ := provision.List()
	var flatpakRollback *provision.Generation
	for _, g := range gens {
		if g.Rollback && g.Backend == "flatpak" {
			flatpakRollback = g
		}
	}
	if flatpakRollback == nil || len(flatpakRollback.RemovedRefs) != 1 {
		t.Fatalf("expected a flatpak rollback generation removing one app, got %+v", flatpakRollback)
	}
}
