// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// mpv keeps the scripts for every system and the plug-ins of Windows in one folder, and saves them apart.
func TestTwoEntriesOfOneFolderShareItsFixture(t *testing.T) {
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog["apps.mpv"]
	scenario := fixtureScenario()
	definitions, failure := compileFixtureDefinitions(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	plan, failure := compileFixturePlan(fixtureValidationContext(t, mod.ID, scenario.ID), mod, scenario, definitions)
	if failure != nil {
		t.Fatal(failure)
	}
	var shared []FixtureTarget
	for _, target := range plan.Withheld {
		if target.Unseeded {
			shared = append(shared, target)
		}
	}
	if len(shared) != 1 || filepath.Base(filepath.FromSlash(shared[0].Destination)) != "scripts-windows" {
		t.Fatalf("shared = %+v", shared)
	}
	for _, file := range plan.files() {
		if file.Unseeded {
			t.Errorf("the fixture writes files for %s", file.Destination)
		}
	}
	for _, step := range []func() *Failure{plan.MaterializeCaptured, plan.CompareCaptureSeed, plan.Mutate, plan.CompareMutated, plan.MaterializeRestored, plan.CompareRestored} {
		if failure := step(); failure != nil {
			t.Fatal(failure)
		}
	}

	// The save has the folder of the plug-ins, and it is empty. So its row has the target and the status of the other entry
	// at a second setup, and only the source tells them apart.
	source := func(name string) string { return v1RestoreSource(mod.ID, "apps/mpv/"+name) }
	var others []restoreRow
	for _, file := range plan.Withheld {
		if !file.Unseeded {
			others = append(others, restoreRow{target: file.Authored, source: v1RestoreSource(mod.ID, file.Destination), status: "skipped_missing_source"})
		}
	}
	place := shared[0].Authored
	scripts := restoreRow{target: place, source: source("scripts"), status: "restored", wrote: true}
	again := restoreRow{target: place, source: source("scripts"), status: "skipped_up_to_date"}
	plugins := restoreRow{target: place, source: source("scripts-windows"), status: "skipped_up_to_date"}
	written := restoreRow{target: place, source: source("scripts-windows"), status: "restored", wrote: true}
	same := func(row restoreRow) restoreRow { return row }
	for name, rows := range map[string][]restoreRow{"the first setup": {scripts, plugins}, "the second setup": {again, plugins}, "another order": {plugins, again}} {
		if rest, exact := withoutWithheld(plan, slices.Concat(others, rows), same); !exact || len(rest) != 1 || rest[0].source != source("scripts") {
			t.Errorf("%s: %v, %v", name, rest, exact)
		}
	}
	for name, rows := range map[string][]restoreRow{"no row of the plug-ins": {scripts}, "only the scripts, twice": {again, again}, "written plug-ins": {scripts, written}} {
		if _, exact := withoutWithheld(plan, slices.Concat(others, rows), same); exact {
			t.Errorf("%s: accepted", name)
		}
	}
	secret := slices.Clone(others)
	secret[0].status = "skipped_up_to_date"
	if _, exact := withoutWithheld(plan, append(secret, scripts, plugins), same); exact {
		t.Error("a save with a file that can hold a login was accepted")
	}

	first, second := definitions.Entries[0], definitions.Entries[0]
	first.Kind, second.Kind = fixtureKindDirectory, fixtureKindDirectory
	for name, globs := range map[string][2][]string{
		"the same files": {{"*.lua"}, {"*.LUA"}}, "all files": {{"*.lua"}, nil},
		"every name": {{"*.lua"}, {"*"}}, "one name": {{"*.lua"}, {"a.lua"}}, "a longer ending": {{"*.lua"}, {"*.x.lua"}}, "every folder": {{"**/*.lua"}, {"*.dll"}},
	} {
		first.Include, second.Include = globs[0], globs[1]
		if second.sharesFolder(first) {
			t.Errorf("two entries with %s share a folder", name)
		}
	}
}
