// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// writeFixtureCatalogue builds a release-archive layout with one module, one
// portable tool and two packages that stay behind. The names are invented, so
// the test proves the classification and not a shipped entry.
func writeFixtureCatalogue(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"modules/apps/fixture-editor/module.jsonc": `{"id":"apps.fixture-editor","displayName":"Fixture Editor","sensitivity":"none",
  "matches":{"winget":["Example.FixtureEditor"]},"verify":[],"restore":[],"capture":{"files":[]}}`,
		"catalog/packages/fixture-tool.jsonc": `{"schemaVersion":1,"id":"fixture-tool","displayName":"Fixture Tool","nix":{"attribute":"hello"},
  "aliases":{"debian":["fixture-tool"],"rpm":["fixture-tool"]}}`,
		"catalog/alternatives.json": `{"version":1,"alternatives":[],"leftBehind":[
  {"platform":"linux","from":["apt:fixture-daemon"],"note":"Not installed. It runs a background service with full system access, so Endstate leaves it to you. Install it and enable the service yourself."},
  {"platform":"linux","from":["apt:fixture-archive-keyring"],"note":"Not installed. It only wires the Debian package manager to a vendor repository, and nothing replaces it here."}]}`,
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A plan sorts a captured package list by what each package is: a portable
// tool installs, a library is reported as a dependency, a service and package
// manager plumbing say they stay behind, and only a package nothing explains
// is reported unmapped. The section decides the library, never the name.
func TestPlanLinux_InventoryIsSortedIntoWhatEachPackageIs(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", writeFixtureCatalogue(t))
	placeOnHostOS(t, "linux")
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF})

	realizerFake := &fakeRealizer{}
	plan := func(manifest string) *PlanResult {
		t.Helper()
		var result *PlanResult
		withRealizerOnly(realizerFake, func() {
			raw, planErr := RunPlan(PlanFlags{Manifest: writeTempManifest(t, manifest)})
			if planErr != nil {
				t.Fatalf("plan: %+v", planErr)
			}
			result = raw.(*PlanResult)
		})
		return result
	}
	warning := func(r *PlanResult, code string) string {
		for _, w := range r.Warnings {
			if w.Code == code {
				return w.Message
			}
		}
		return ""
	}

	// "libfixture1" and "fixture-tool" are named alike on purpose: a section, not
	// a prefix, makes the first a dependency.
	result := plan(`{"version":1,"name":"fixture","additiveOnly":true,"apps":[],
  "sourceInventory":{"apt":["fixture-tool","libfixture1","fixture-daemon","fixture-archive-keyring","mystery-package"]},
  "sourceInventorySections":{"apt":{"fixture-tool":"utils","libfixture1":"universe/libs","fixture-daemon":"net","fixture-archive-keyring":"misc","mystery-package":"misc"}}}`)

	var installs, staysBehind []string
	for _, installable := range realizerFake.lastPlanArgs {
		installs = append(installs, installable.ID)
	}
	for _, action := range result.Actions {
		if action.Mapping != nil && action.Mapping.Reason == "unsupported_on_linux" && action.Mapping.Note != "" {
			staysBehind = append(staysBehind, action.Mapping.SourceID)
		}
	}
	sort.Strings(staysBehind)
	if strings.Join(installs, ",") != "fixture-tool" {
		t.Errorf("installs = %v, want the portable tool only", installs)
	}
	if strings.Join(staysBehind, ",") != "apt:fixture-archive-keyring,apt:fixture-daemon" {
		t.Errorf("packages that stay behind with a note = %v, want the service and the plumbing", staysBehind)
	}
	if got := warning(result, WarningSourceInventoryDependency); !strings.HasSuffix(got, ": apt:libfixture1") {
		t.Errorf("dependencies warning = %q, want only apt:libfixture1", got)
	}
	if got := warning(result, WarningSourceInventoryUnmapped); !strings.HasSuffix(got, ": apt:mystery-package") {
		t.Errorf("unmapped warning = %q, want only apt:mystery-package", got)
	}

	// A capture from before sections existed keeps its old reading: the library
	// is unmapped, because nothing but a section may call a package a dependency.
	old := plan(`{"version":1,"name":"fixture","additiveOnly":true,"apps":[],"sourceInventory":{"apt":["libfixture1"]}}`)
	if got := warning(old, WarningSourceInventoryDependency); got != "" {
		t.Errorf("a capture without sections reported dependencies: %q", got)
	}
	if got := warning(old, WarningSourceInventoryUnmapped); !strings.HasSuffix(got, ": apt:libfixture1") {
		t.Errorf("unmapped warning for a capture without sections = %q, want apt:libfixture1", got)
	}
}

// The bare release binary ships no catalogue. Planning a manifest from another
// system with it would skip every app, so plan and apply refuse and point to the
// release archive. A manifest with an app for this system still plans, because
// that app needs no catalogue.
func TestPlanAndApply_RefuseForeignAppsWithoutTheCatalogue(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	placeOnHostOS(t, "linux")
	foreign := writeTempManifest(t, `{"version":1,"name":"foreign","apps":[{"id":"editor","refs":{"windows":"Example.FixtureEditor"}}]}`)

	for name, run := range map[string]func() *envelope.Error{
		"plan":  func() *envelope.Error { _, e := RunPlan(PlanFlags{Manifest: foreign}); return e },
		"apply": func() *envelope.Error { _, e := RunApply(ApplyFlags{Manifest: foreign, DryRun: true}); return e },
	} {
		e := run()
		if e == nil || e.Code != envelope.ErrModuleCatalogUnavailable || !strings.Contains(e.Remediation, "release archive") {
			t.Errorf("%s error = %+v, want MODULE_CATALOG_UNAVAILABLE pointing to the release archive", name, e)
		}
	}

	inventoryOnly := writeTempManifest(t, `{"version":1,"name":"inventory","apps":[],"sourceInventory":{"apt":["fixture-tool"]}}`)
	if _, e := RunPlan(PlanFlags{Manifest: inventoryOnly}); e == nil || e.Code != envelope.ErrModuleCatalogUnavailable {
		t.Errorf("a package-only manifest has nothing to place without the catalogue, got %+v", e)
	}

	same := writeTempManifest(t, `{"version":1,"name":"same","apps":[{"id":"editor","refs":{"linux":"hello"}}],"sourceInventory":{"apt":["fixture-tool"]}}`)
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF})
	withRealizerOnly(&fakeRealizer{}, func() {
		if _, e := RunPlan(PlanFlags{Manifest: same}); e != nil {
			t.Errorf("an app for this system needs no catalogue, got %+v", e)
		}
	})
}

// A capture on a distribution that records a section writes it beside the
// inventory, so a later plan can tell libraries from programs. Without the
// section the plan cannot, and the capture stays valid.
func TestCaptureDistroInventoryRecordsSections(t *testing.T) {
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.APT, manual: []string{"libfixture1", "fixture-tool"}, sections: map[string]string{"libfixture1": "libs"}})
	inventory, sections, warning := captureDistroInventory()
	if warning != nil || strings.Join(inventory["apt"], ",") != "libfixture1,fixture-tool" {
		t.Fatalf("inventory = %v, warning = %+v", inventory, warning)
	}
	if len(sections["apt"]) != 1 || sections["apt"]["libfixture1"] != "libs" {
		t.Errorf("sections = %v, want only the recorded libfixture1 -> libs", sections)
	}
}
