// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"path/filepath"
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

	type row struct{ target, status string }
	var rows []row
	for _, file := range plan.Withheld {
		rows = append(rows, row{file.Authored, "skipped"})
	}
	own := row{shared[0].Authored, "restored"}
	idle := func(r row) bool { return r.status == "skipped" }
	target := func(r row) string { return r.target }
	if rest, exact := withoutWithheld(plan, append(rows, own), target, idle); !exact || len(rest) != 1 || rest[0] != own {
		t.Errorf("the entry with files = %v, %v", rest, exact)
	}
	if _, exact := withoutWithheld(plan, []row{own}, target, idle); exact {
		t.Error("a missing row was accepted")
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
