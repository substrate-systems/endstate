// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

const selectedOutputRef = "github:example/packages/0123456789abcdef0123456789abcdef01234567#chart^bin"

// olderEntries is a profile as engines before 2.35 left it: no entry has a record.
func olderEntries(t *testing.T) realizer.Set {
	t.Helper()
	set, err := nix.ParseProfileList([]byte(`{"version":3,"elements":{
		"chart":{"active":true,"attrPath":"legacyPackages.x86_64-linux.chart","outputs":["bin"],"storePaths":["/nix/store/00000000000000000000000000000000-chart-1.2-bin"]},
		"extra":{"active":true,"attrPath":"legacyPackages.x86_64-linux.extra","outputs":null,"storePaths":["/nix/store/00000000000000000000000000000000-extra-2.0"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestOlderEntryWithSelectedOutputsIsFound(t *testing.T) {
	set := olderEntries(t)
	for ref, want := range map[string]bool{
		selectedOutputRef: true,
		"chart^bin":       true,
		"chart":           true,
		"chart^dev":       false,
		"extra^dev":       false,
	} {
		if got := presentInSet(set, ref); got != want {
			t.Errorf("presentInSet(%s) = %t, want %t", ref, got, want)
		}
		if element, got := installedElement(set, realizer.Installable{ID: "app", Ref: ref}); got != want || got && element.Name != "chart" {
			t.Errorf("installedElement(%s) = %q, %t, want %t", ref, element.Name, got, want)
		}
		if element, got := realizerElementForRef(set, ref); got != want || got && element.Name != "chart" {
			t.Errorf("realizerElementForRef(%s) = %q, %t, want %t", ref, element.Name, got, want)
		}
	}
}

func TestPruneKeepsAnOlderEntryWithSelectedOutputs(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	set := olderEntries(t)
	fr := &fakeRealizer{
		planDiff:   realizer.Diff{Present: []realizer.Installable{{ID: "chart", Ref: selectedOutputRef}}},
		currentSet: set,
	}
	mf := &manifest.Manifest{Version: 1, Name: "outputs", Apps: []manifest.App{{ID: "chart", Refs: map[string]string{hostOSFn(): selectedOutputRef}}}}
	raw, eerr := runApplyRealizer(ApplyFlags{Manifest: "m.jsonc", Prune: true, DryRun: true}, mf, fr, noopEmitter(), "prune-outputs", nil, nil, nil, nil, nil)
	if eerr != nil {
		t.Fatal(eerr)
	}
	if pruned := raw.(*ApplyResult).Pruned; len(pruned) != 1 || pruned[0] != "extra" {
		t.Fatalf("pruned = %v, want [extra]", pruned)
	}
	// A row that names other outputs of the same package still names the package.
	if drift := computeDrift(set, []realizer.Installable{{Ref: "chart^dev"}, {Ref: "extra^dev"}}); len(drift) != 0 {
		t.Fatalf("drift = %v, want none", drift)
	}
}
