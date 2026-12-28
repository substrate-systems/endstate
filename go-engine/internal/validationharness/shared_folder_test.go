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
	for _, file := range plan.files() {
		if filepath.Base(filepath.FromSlash(file.Destination)) == "scripts-windows" {
			t.Errorf("the fixture writes files for %s", file.Destination)
		}
	}
	for _, step := range []func() *Failure{plan.MaterializeCaptured, plan.CompareCaptureSeed, plan.Mutate, plan.CompareMutated, plan.MaterializeRestored, plan.CompareRestored} {
		if failure := step(); failure != nil {
			t.Fatal(failure)
		}
	}

	// Only the scripts restore has a row. Its target is also the plug-ins target.
	for _, restore := range mod.Restore {
		name := filepath.Base(restore.Source)
		if name != "scripts" && name != "scripts-windows" {
			continue
		}
		if source, ok := expectedCapturedRestoreSource(plan, mod.ID, restore); ok != (name == "scripts") {
			t.Errorf("restore %s source %q, present %v", name, source, ok)
		}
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
