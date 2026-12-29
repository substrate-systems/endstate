// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// capturable builds a minimal module that passes the "has a capture section"
// gate, so these tests exercise matching rather than that filter.
func capturable(id string, m MatchCriteria) *Module {
	return &Module{
		ID:      id,
		Matches: m,
		Capture: &CaptureDef{Files: []CaptureFile{{Source: "s", Dest: "d"}}},
	}
}

func TestMatchModulesForAppsIncludesSchemaV2GenerationCapture(t *testing.T) {
	mod := &Module{
		ModuleSchemaVersion: 2,
		ID:                  "apps.terminal",
		Matches:             MatchCriteria{Winget: []string{"Vendor.Terminal"}},
		Config: &ConfigDef{Sets: []ConfigSetDef{{
			ID: "preferences",
			Generations: []GenerationDef{{
				ID:      "g1",
				Capture: &CaptureDef{Files: []CaptureFile{{Source: "settings.json", Dest: "settings.json"}}},
			}},
		}}},
	}
	apps := []manifest.App{{ID: "vendor-terminal", Refs: map[string]string{"windows": "Vendor.Terminal"}}}

	for name, match := range map[string]func(map[string]*Module, []manifest.App) []*Module{
		"ordinary":  MatchModulesForApps,
		"selective": MatchModulesForAppsSelective,
	} {
		t.Run(name, func(t *testing.T) {
			matched := match(map[string]*Module{mod.ID: mod}, apps)
			if len(matched) != 1 || matched[0] != mod {
				t.Fatalf("matched = %v, want the exact schema-v2 module", moduleIDs(matched))
			}
		})
	}
}

// TestMatchModulesForAppsSelective_IgnoresPathExists is the Discovery-B guard.
//
// 141 of 357 catalog modules declare pathExists, and the shared matcher checks
// it against the filesystem without consulting the app list at all. Under an
// explicit selection that would bundle configs for most installed apps
// regardless of what the user picked — a payload leak in exactly the flow where
// the artifact is handed to another person.
func TestMatchModulesForAppsSelective_IgnoresPathExists(t *testing.T) {
	catalog := map[string]*Module{
		"apps.git":        capturable("apps.git", MatchCriteria{Winget: []string{"Git.Git"}}),
		"apps.everywhere": capturable("apps.everywhere", MatchCriteria{PathExists: []string{"."}}),
	}
	apps := []manifest.App{{ID: "git-git", Refs: map[string]string{"windows": "Git.Git"}}}

	matched := MatchModulesForAppsSelective(catalog, apps)

	if len(matched) != 1 {
		t.Fatalf("expected exactly the ref-matched module, got %d: %v", len(matched), moduleIDs(matched))
	}
	if matched[0].ID != "apps.git" {
		t.Errorf("expected apps.git, got %s", matched[0].ID)
	}
}

// TestMatchModulesForApps_StillIncludesPathExists locks the unfiltered path so
// the selective variant is provably additive — capture and apply without --only
// must behave exactly as before.
func TestMatchModulesForApps_StillIncludesPathExists(t *testing.T) {
	catalog := map[string]*Module{
		"apps.git":        capturable("apps.git", MatchCriteria{Winget: []string{"Git.Git"}}),
		"apps.everywhere": capturable("apps.everywhere", MatchCriteria{PathExists: []string{"."}}),
	}
	apps := []manifest.App{{ID: "git-git", Refs: map[string]string{"windows": "Git.Git"}}}

	matched := MatchModulesForApps(catalog, apps)

	if len(matched) != 2 {
		t.Fatalf("legacy matcher must still include pathExists modules, got %d: %v", len(matched), moduleIDs(matched))
	}
}

// TestMatchModulesForAppsSelective_MatchesChocolateyRefs verifies the selective
// variant narrows only the pathExists axis, not package-ref matching.
func TestMatchModulesForAppsSelective_MatchesChocolateyRefs(t *testing.T) {
	catalog := map[string]*Module{
		"apps.git": capturable("apps.git", MatchCriteria{Chocolatey: []string{"git"}}),
	}
	apps := []manifest.App{
		{ID: "git", Driver: "chocolatey", Refs: map[string]string{"windows": "git"}},
	}

	matched := MatchModulesForAppsSelective(catalog, apps)

	if len(matched) != 1 {
		t.Fatalf("expected the chocolatey-matched module, got %d: %v", len(matched), moduleIDs(matched))
	}
}

// TestMatchModulesForAppsSelective_NoRefMatchYieldsNothing confirms an empty
// result rather than a filesystem-driven fallback.
func TestMatchModulesForAppsSelective_NoRefMatchYieldsNothing(t *testing.T) {
	catalog := map[string]*Module{
		"apps.everywhere": capturable("apps.everywhere", MatchCriteria{PathExists: []string{"."}}),
	}
	apps := []manifest.App{{ID: "git-git", Refs: map[string]string{"windows": "Git.Git"}}}

	if matched := MatchModulesForAppsSelective(catalog, apps); len(matched) != 0 {
		t.Fatalf("expected no matches, got %v", moduleIDs(matched))
	}
}

func TestMatchModulesForAppsIncludingInstallKeepsInstallOnlyPackageAuthority(t *testing.T) {
	installOnly := &Module{
		ID: "apps.kubectl", Matches: MatchCriteria{Winget: []string{"Kubernetes.kubectl"}},
		Verify: []VerifyDef{{Type: "command-exists", Command: "kubectl"}},
	}
	catalog := map[string]*Module{installOnly.ID: installOnly}
	apps := []manifest.App{{ID: "kubernetes-kubectl", Driver: "winget", Refs: map[string]string{"windows": "Kubernetes.kubectl"}}}
	if matched := MatchModulesForApps(catalog, apps); len(matched) != 0 {
		t.Fatalf("capture matcher admitted install-only module: %+v", matched)
	}
	matched := MatchModulesForAppsIncludingInstall(catalog, apps)
	if len(matched) != 1 || matched[0] != installOnly {
		t.Fatalf("install-aware matcher = %+v", matched)
	}
}

func TestMatchModulesForAppsIncludingInstallRejectsReferenceOnlyInstallShapes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "installed.exe")
	if err := os.WriteFile(path, []byte("sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		matches MatchCriteria
	}{
		{"path", MatchCriteria{PathExists: []string{path}}},
		{"exe", MatchCriteria{Exe: []string{"fixture.exe"}}},
		{"uninstall", MatchCriteria{UninstallDisplayName: []string{"^Fixture"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			mod := &Module{ID: "apps.fixture", Matches: test.matches, Verify: []VerifyDef{{Type: "command-exists", Command: "fixture"}}}
			apps := []manifest.App{{ID: "fixture", Driver: "winget", Refs: map[string]string{"windows": "Vendor.Fixture"}}}
			if matched := MatchModulesForAppsIncludingInstall(map[string]*Module{mod.ID: mod}, apps); len(matched) != 0 {
				t.Fatalf("reference-only install shape matched: %+v", matched)
			}
		})
	}
}

func moduleIDs(mods []*Module) []string {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		out = append(out, m.ID)
	}
	return out
}

// An app from its maker's site is only in the list of installed software. A save takes its
// settings all the same. A package goes by its own name, and a selection by packages alone.
func TestMatchModulesForCaptureCountsAListedAppWithoutAPackage(t *testing.T) {
	catalog := map[string]*Module{
		"apps.tuner":  capturable("apps.tuner", MatchCriteria{Winget: []string{"Vendor.Tuner"}, UninstallDisplayName: []string{"^Example Tuner"}}),
		"apps.broken": capturable("apps.broken", MatchCriteria{Winget: []string{"Vendor.Broken"}, UninstallDisplayName: []string{"("}}),
	}
	listed := []manifest.App{{ID: "tuner", Installed: true, Refs: map[string]string{}, DisplayName: "Example Tuner 4.6"}}
	on := func(platform string) func(map[string]*Module, []manifest.App) []*Module {
		return func(catalog map[string]*Module, apps []manifest.App) []*Module {
			return MatchModulesForCapture(catalog, apps, platform)
		}
	}
	windows := on(PlatformWindows)
	for name, tt := range map[string]struct {
		match func(map[string]*Module, []manifest.App) []*Module
		apps  []manifest.App
		want  int
	}{
		"listed":            {windows, listed, 1},
		"no longer there":   {windows, []manifest.App{{ID: "tuner", DisplayName: "Example Tuner 4.6"}}, 0},
		"another name":      {windows, []manifest.App{{ID: "other", Installed: true, DisplayName: "My Example Tuner"}}, 0},
		"another package":   {windows, []manifest.App{{ID: "other", Installed: true, Refs: map[string]string{"windows": "Other.Tuner"}, DisplayName: "Example Tuner 4.6"}}, 0},
		"a Linux package":   {windows, []manifest.App{{ID: "other", Installed: true, Refs: map[string]string{"linux": "tuner"}, DisplayName: "Example Tuner"}}, 0},
		"without a name":    {windows, []manifest.App{{ID: "tuner", Installed: true}}, 0},
		"on Linux":          {on(PlatformLinux), listed, 0},
		"outside a capture": {MatchModulesForApps, listed, 0},
		"in a selection":    {MatchModulesForAppsSelective, listed, 0},
	} {
		if got := moduleIDs(tt.match(catalog, tt.apps)); len(got) != tt.want || tt.want == 1 && got[0] != "apps.tuner" {
			t.Errorf("%s: matched %v, want %d", name, got, tt.want)
		}
	}
}
