// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// writeFixtureCatalogue builds a release-archive layout with one module, one
// portable tool, two packages that stay behind and two counterparts (one from
// Nix, one from the system package manager). The names are invented, so the
// test proves the classification and not a shipped entry.
func writeFixtureCatalogue(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"modules/apps/fixture-editor/module.jsonc": `{"id":"apps.fixture-editor","displayName":"Fixture Editor","sensitivity":"none",
  "matches":{"winget":["Example.FixtureEditor"]},"verify":[],"restore":[],"capture":{"files":[]}}`,
		"catalog/packages/fixture-tool.jsonc": `{"schemaVersion":1,"id":"fixture-tool","displayName":"Fixture Tool","nix":{"attribute":"hello"},
  "aliases":{"debian":["fixture-tool"],"rpm":["fixture-tool"]}}`,
		"catalog/native-packages.json": fmt.Sprintf(`{"version":1,"architectures":{"dnf":{%q:"x86_64"}},
  "variants":[{"ref":"fixture-viewer-kit","distribution":"fixture-os","release":"1","package":"fixture-viewer-kit-pkg"}]}`, runtime.GOARCH),
		"catalog/alternatives.json": `{"version":1,"alternatives":[
  {"id":"fixture-pager-lite","name":"Fixture Pager Lite","platform":"linux","from":["apt:fixture-pager"],"install":{"ref":"hello"},"note":"Drops the search index."},
  {"id":"fixture-viewer-kit","name":"Fixture Viewer Kit","platform":"linux","from":["apt:fixture-viewer"],"install":{"driver":"packagekit","ref":"fixture-viewer-kit"},"note":"Opens the same files."}],"leftBehind":[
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

	// A catalogue folder that exists but loads nothing is damaged: pointing to
	// the release archive would send the person to fetch what they already have.
	damaged := t.TempDir()
	if err := os.MkdirAll(filepath.Join(damaged, "modules", "apps", "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(damaged, "modules", "apps", "broken", "module.jsonc"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENDSTATE_ROOT", damaged)
	_, e := RunPlan(PlanFlags{Manifest: foreign})
	if e == nil || e.Code != envelope.ErrModuleCatalogUnavailable || !strings.Contains(e.Remediation, filepath.Join(damaged, "modules")) ||
		!strings.Contains(e.Remediation, "damaged") || strings.Contains(e.Remediation, "bare binary") {
		t.Errorf("damaged catalogue error = %+v, want MODULE_CATALOG_UNAVAILABLE naming the damaged folder", e)
	}
	t.Setenv("ENDSTATE_ROOT", t.TempDir())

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

// A failed package query is no answer about a native package: what the query did
// list counts as installed, and for the rest each command names the failure.
func TestNativePackageWithoutAnAnswerNamesTheFailedQuery(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", writeFixtureCatalogue(t))
	placeOnHostOS(t, "linux")
	origRelease, origResolve := hostReleaseFn, packagekitResolveFn
	t.Cleanup(func() { hostReleaseFn, packagekitResolveFn = origRelease, origResolve })
	hostReleaseFn = func() (distro.Release, error) {
		return distro.Release{ID: "fixture-os", Version: "1", Manager: distro.DNF}, nil
	}
	packagekitResolveFn = func(context.Context, []packagekit.Request) ([]packagekit.Resolution, error) {
		return nil, packagekit.ErrUnavailable
	}
	mf := writeTempManifest(t, `{"version":1,"name":"fixture","additiveOnly":true,"apps":[],"sourceInventory":{"apt":["fixture-viewer"]}}`)
	choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:fixture-viewer":{"alternative":"fixture-viewer-kit"}}}`)
	for listed, wantStatus := range map[bool]string{true: "present", false: "skipped"} {
		withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
			fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"fixture-viewer-kit-pkg": listed}, installedErr: errors.New("rpm: error: cannot open Packages database")})
		withRealizerOnly(&fakeRealizer{}, func() {
			raw, e := RunPlan(PlanFlags{Manifest: mf, Choices: choices})
			if e != nil {
				t.Fatal(e)
			}
			plan := raw.(*PlanResult)
			if len(plan.Actions) != 1 || plan.Actions[0].CurrentStatus != wantStatus {
				t.Errorf("listed %t: actions %+v", listed, plan.Actions)
			}
			said := slices.ContainsFunc(plan.Warnings, func(w CommandWarning) bool {
				return w.Code == "host_check_unavailable" && strings.Contains(w.Message, "rpm: error: cannot open Packages database") && strings.Contains(w.Message, "installs none of the native packages")
			})
			if said == listed || len(plan.Warnings) > 1 {
				t.Errorf("listed %t: warnings %+v", listed, plan.Warnings)
			}
		})
	}
}

// A counterpart the person chooses for a captured package is an app row of its
// own, and its mapping joins to that row by the row's ID on plan, apply and
// verify alike. Losing the join drops the class, the source package and the note,
// and for a package the host already has it drops the row itself.
func TestChosenCounterpartKeepsItsMappingOnPlanApplyAndVerify(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", writeFixtureCatalogue(t))
	placeOnHostOS(t, "linux")
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"fixture-viewer-kit-pkg": true}})
	origRelease, origResolve := hostReleaseFn, packagekitResolveFn
	hostReleaseFn = func() (distro.Release, error) {
		return distro.Release{ID: "fixture-os", Version: "1", Manager: distro.DNF}, nil
	}
	// A host with no PackageKit service answers by the manager's own query.
	packagekitResolveFn = func(context.Context, []packagekit.Request) ([]packagekit.Resolution, error) {
		return nil, packagekit.ErrUnavailable
	}
	t.Cleanup(func() { hostReleaseFn, packagekitResolveFn = origRelease, origResolve })

	mf := writeTempManifest(t, `{"version":1,"name":"fixture","additiveOnly":true,"apps":[],"sourceInventory":{"apt":["fixture-pager","fixture-viewer"]}}`)
	choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"apt:fixture-pager":{"alternative":"fixture-pager-lite"},"apt:fixture-viewer":{"alternative":"fixture-viewer-kit"}}}`)
	realizerFake := &fakeRealizer{
		planDiff:      realizer.Diff{ToAdd: []realizer.Installable{{ID: "fixture-pager-lite", Ref: "nixpkgs#hello"}}},
		realizeResult: realizer.Result{Advanced: true, ToGeneration: 1, After: realizer.Set{Elements: map[string]realizer.Element{}}},
	}
	wantMapping := map[string]struct{ source, note, reason string }{
		"fixture-pager-lite": {"apt:fixture-pager", "Drops the search index.", ""},
		"fixture-viewer-kit": {"apt:fixture-viewer", "Opens the same files.", ReasonHostProvided},
	}
	check := func(command, id string, m *PlatformMapping) {
		t.Helper()
		want := wantMapping[id]
		if m == nil || m.Class != "lossy" || m.SourceID != want.source || m.Alternative != id || m.Note != want.note || m.Reason != want.reason {
			t.Errorf("%s row %s mapping = %+v, want lossy from %s with its note and reason %q", command, id, m, want.source, want.reason)
		}
	}

	withRealizerOnly(realizerFake, func() {
		raw, e := RunPlan(PlanFlags{Manifest: mf, Choices: choices})
		if e != nil {
			t.Fatalf("plan: %+v", e)
		}
		seen := map[string]string{}
		for _, a := range raw.(*PlanResult).Actions {
			if _, ok := wantMapping[a.ID]; ok {
				seen[a.ID] = a.CurrentStatus
				check("plan", a.ID, a.Mapping)
			}
		}
		if seen["fixture-pager-lite"] != "missing" || seen["fixture-viewer-kit"] != "present" {
			t.Errorf("plan rows = %v, want the Nix counterpart to install and the host's own package present", seen)
		}

		applied, e := RunApply(ApplyFlags{Manifest: mf, Choices: choices, DryRun: true})
		if e != nil {
			t.Fatalf("apply: %+v", e)
		}
		for _, a := range applied.(*ApplyResult).Actions {
			if _, ok := wantMapping[a.ID]; ok {
				check("apply", a.ID, a.Mapping)
			}
		}
		verified, e := RunVerify(VerifyFlags{Manifest: mf, Choices: choices})
		if e != nil {
			t.Fatalf("verify: %+v", e)
		}
		for _, v := range verified.(*VerifyResult).Results {
			if _, ok := wantMapping[v.ID]; ok {
				check("verify", v.ID, v.Mapping)
			}
		}

		// The distribution names this package differently from the catalogue, and
		// the live item event still says what the counterpart loses.
		stderr := captureStderr(t, func() {
			if _, e := RunVerify(VerifyFlags{Manifest: mf, Choices: choices, Events: "jsonl"}); e != nil {
				t.Fatalf("verify with events: %+v", e)
			}
		})
		noted := false
		for _, line := range strings.Split(stderr, "\n") {
			noted = noted || strings.Contains(line, `"event":"item"`) && strings.Contains(line, "fixture-viewer-kit-pkg") && strings.Contains(line, "Opens the same files.")
		}
		if !noted {
			t.Errorf("no item event for fixture-viewer-kit-pkg carries its note:\n%s", stderr)
		}
	})
}
