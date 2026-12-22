// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func resolveCatalog() map[string]*Module {
	install := func(ref, driver string) *PlatformInstall { return &PlatformInstall{Ref: ref, Driver: driver} }
	return map[string]*Module{
		"apps.ripgrep": {ID: "apps.ripgrep", DisplayName: "ripgrep",
			Matches: MatchCriteria{Winget: []string{"BurntSushi.ripgrep.MSVC"}},
			Platforms: map[string]PlatformVariant{"linux": {Class: ClassExact, Install: install("ripgrep", ""),
				Equivalents: map[string][]string{"dnf": {"ripgrep"}}}}},
		"apps.obsidian": {ID: "apps.obsidian", DisplayName: "Obsidian",
			Matches: MatchCriteria{Winget: []string{"Obsidian.Obsidian"}},
			Platforms: map[string]PlatformVariant{
				"linux":   {Class: ClassLossy, Note: "plugins stay behind", Install: install("md.obsidian.Obsidian", "flatpak")},
				"windows": {Class: ClassExact, Install: install("Obsidian.Obsidian", "winget")},
			}},
		"apps.office": {ID: "apps.office", DisplayName: "Office",
			Matches:   MatchCriteria{Winget: []string{"Microsoft.Office"}},
			Platforms: map[string]PlatformVariant{"linux": {Class: ClassUnsupported, Note: "no Linux build"}}},
		"apps.git": {ID: "apps.git", DisplayName: "Git", Matches: MatchCriteria{Winget: []string{"Git.Git"}}},
		// Two installers that disagree: the catalogue, not run time, must decide.
		"apps.editor-a": {ID: "apps.editor-a", DisplayName: "A", Matches: MatchCriteria{Winget: []string{"Same.Editor"}},
			Platforms: map[string]PlatformVariant{"linux": {Class: ClassExact, Install: install("editor-a", "")}}},
		"apps.editor-b": {ID: "apps.editor-b", DisplayName: "B", Matches: MatchCriteria{Winget: []string{"Same.Editor"}},
			Platforms: map[string]PlatformVariant{"linux": {Class: ClassExact, Install: install("editor-b", "")}}},
	}
}

func TestResolveAppsForHost(t *testing.T) {
	apps := []manifest.App{
		{ID: "rg", Refs: map[string]string{"windows": "BurntSushi.ripgrep.MSVC"}},
		{ID: "obsidian", Refs: map[string]string{"windows": "Obsidian.Obsidian"}},
		{ID: "office", Refs: map[string]string{"windows": "Microsoft.Office"}},
		{ID: "git", Refs: map[string]string{"windows": "Git.Git"}},
		{ID: "arp-only", DisplayName: "Some Tool"},
		{ID: "jq", Refs: map[string]string{"windows": "jqlang.jq", "linux": "jq"}},
		{ID: "editor", Refs: map[string]string{"windows": "Same.Editor"}},
	}
	got := ResolveWithPreferences(resolveCatalog(), apps, map[string][]string{"dnf": {"ripgrep", "htop"}}, "linux", Preferences{Choices: map[string]Choice{"winget:Obsidian.Obsidian": {AllowLossy: true}}})

	placed := map[string]manifest.App{}
	for _, app := range got.Apps {
		placed[app.ID] = app
	}
	if rg := placed["rg"]; rg.Refs["linux"] != "ripgrep" || rg.Driver != "" || rg.Refs["windows"] == "" ||
		len(rg.Equivalents["dnf"]) != 1 {
		t.Errorf("rg = %+v, want the Nix install with its Windows ref and dnf equivalents kept", rg)
	}
	if ob := placed["obsidian"]; ob.Refs["linux"] != "md.obsidian.Obsidian" || ob.Driver != "flatpak" {
		t.Errorf("obsidian = %+v, want the Flatpak install", ob)
	}
	if jq := placed["jq"]; jq.Refs["linux"] != "jq" || jq.Driver != "" {
		t.Errorf("jq = %+v, want its own Linux ref unchanged", jq)
	}
	if len(got.Apps) != 3 {
		t.Errorf("placed %d apps, want rg, obsidian and jq; the dnf ripgrep is the same package as rg", len(got.Apps))
	}

	mapped := map[string]AppResolution{}
	for _, r := range got.Mapped {
		mapped[r.AppID] = r
	}
	if r := mapped["obsidian"]; r.Class != ClassLossy || r.Note != "plugins stay behind" || r.ModuleID != "apps.obsidian" {
		t.Errorf("obsidian resolution = %+v, want lossy with the module's note", r)
	}
	if _, ok := mapped["jq"]; ok {
		t.Errorf("jq already named a Linux ref and must not be reported as mapped")
	}

	skipped := map[string]AppResolution{}
	for _, r := range got.Skipped {
		skipped[r.AppID] = r
	}
	want := map[string]string{
		"office":   "unsupported_on_linux",
		"git":      "unsupported_on_linux",
		"arp-only": ReasonNoPackageIdentity,
		"editor":   ReasonConflictingInstallClaim,
	}
	for id, reason := range want {
		if skipped[id].Reason != reason {
			t.Errorf("%s skip reason = %q, want %q", id, skipped[id].Reason, reason)
		}
	}
	if skipped["office"].Note != "no Linux build" {
		t.Errorf("office skip = %+v, want the unsupported module's note", skipped["office"])
	}
	if len(got.UnmappedInventory) != 1 || got.UnmappedInventory[0] != "dnf:htop" {
		t.Errorf("unmapped inventory = %v, want [dnf:htop]", got.UnmappedInventory)
	}
}

// The mapping is OS-generic: an app captured on Linux places on Windows
// through the same catalogue entry.
func TestResolveAppsForHost_LinuxCaptureOnWindows(t *testing.T) {
	apps := []manifest.App{{ID: "obsidian", Driver: "flatpak", Refs: map[string]string{"linux": "md.obsidian.Obsidian"}}}
	got := ResolveAppsForHost(resolveCatalog(), apps, nil, "windows")
	if len(got.Apps) != 1 || got.Apps[0].Refs["windows"] != "Obsidian.Obsidian" || got.Apps[0].Driver != "winget" {
		t.Fatalf("apps = %+v, want the winget install from platforms.windows", got.Apps)
	}
}

func TestWindowsMatchesReleasePinnedLinuxCaptureButNotIndependentFlake(t *testing.T) {
	const revision = "abcd1234abcd1234abcd1234abcd1234abcd1234"
	apps := []manifest.App{
		{ID: "packaged", Refs: map[string]string{"linux": "github:NixOS/nixpkgs/" + revision + "#ripgrep"}},
		{ID: "independent", Refs: map[string]string{"linux": "github:example/other/" + revision + "#ripgrep"}},
	}
	got := ResolveAppsForHost(resolveCatalog(), apps, nil, "windows")
	if len(got.Apps) != 1 || got.Apps[0].ID != "packaged" || got.Apps[0].Refs["windows"] != "BurntSushi.ripgrep.MSVC" || len(got.Skipped) != 1 || got.Skipped[0].AppID != "independent" {
		t.Fatalf("unexpected placement: %+v", got)
	}
}

// A Linux capture applied on Windows: a module without platforms.windows
// installs its one winget package, and a module listing several winget
// packages is skipped rather than guessed.
func TestResolveAppsForHost_WindowsFallsBackToSingleWinget(t *testing.T) {
	catalog := resolveCatalog()
	catalog["apps.python"] = &Module{ID: "apps.python", DisplayName: "Python",
		Matches:   MatchCriteria{Winget: []string{"Python.Python.3.12", "Python.Python.3.13"}},
		Platforms: map[string]PlatformVariant{"linux": {Class: ClassExact, Install: &PlatformInstall{Ref: "python3"}}}}
	apps := []manifest.App{
		{ID: "ripgrep", Version: "14.1.1", Refs: map[string]string{"linux": "ripgrep"}},
		{ID: "python3", Refs: map[string]string{"linux": "python3"}},
	}
	got := ResolveAppsForHost(catalog, apps, nil, "windows")
	if len(got.Apps) != 1 || got.Apps[0].Refs["windows"] != "BurntSushi.ripgrep.MSVC" || got.Apps[0].Driver != "winget" {
		t.Errorf("apps = %+v, want ripgrep as BurntSushi.ripgrep.MSVC via winget", got.Apps)
	}
	// The Nix version is not a winget release; kept, apply would pin it.
	if len(got.Apps) == 1 && got.Apps[0].Version != "" {
		t.Errorf("ripgrep version = %q, want no pin carried from the Linux capture", got.Apps[0].Version)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].AppID != "python3" || got.Skipped[0].Reason != ReasonAmbiguousInstall {
		t.Errorf("skipped = %+v, want python3 with %s", got.Skipped, ReasonAmbiguousInstall)
	}
}

func TestDestinationChoicesCannotCrossSourcesOrInstallUnlistedRefs(t *testing.T) {
	a := manifest.App{ID: "first", Refs: map[string]string{"windows": "Example.App"}}
	b := manifest.App{ID: "other", Driver: "chocolatey", Refs: a.Refs}
	option := Alternative{ID: "viewer", Name: "Viewer", Install: &PlatformInstall{Ref: "viewer"}}
	const source = "winget:Example.App"
	prefs := Preferences{Alternatives: map[string][]Alternative{source: {option}}}
	planned := ResolveWithPreferences(nil, []manifest.App{a, b}, nil, "linux", prefs)
	if len(planned.Apps) != 0 || len(planned.Skipped) != 2 || len(planned.Skipped[0].Suggestions) != 1 || len(planned.Skipped[1].Suggestions) != 0 {
		t.Fatalf("unapproved substitute: %+v", planned)
	}
	prefs.Choices = map[string]Choice{source: {Alternative: "viewer"}}
	planned = ResolveWithPreferences(nil, []manifest.App{a, b}, nil, "linux", prefs)
	if len(planned.Apps) != 1 || !planned.Apps[0].Substitute || planned.Mapped[0].Mapping().SourceID != source || planned.Apps[0].Refs["linux"] != "viewer" {
		t.Fatalf("approved alternative: %+v", planned)
	}
	prefs.Choices[source] = Choice{Alternative: "unlisted"}
	planned = ResolveWithPreferences(nil, []manifest.App{a}, nil, "linux", prefs)
	if len(planned.Apps) != 0 || len(planned.Skipped) != 1 || planned.Skipped[0].Reason != ReasonUnknownChoice {
		t.Fatalf("unexpected substitute: %+v", planned)
	}
}

func TestSkippedAppWithoutACapturedNameIsStillNamed(t *testing.T) {
	apps := []manifest.App{
		{ID: "microsoft-office", Refs: map[string]string{"windows": "Microsoft.Office"}},
		{ID: "obsidian-obsidian", Refs: map[string]string{"windows": "Obsidian.Obsidian"}},
		{ID: "example-unknown", Refs: map[string]string{"windows": "Example.Unknown"}},
		{ID: "example-named", DisplayName: "Captured Name", Refs: map[string]string{"windows": "Example.Named"}},
		{ID: "example-two", Refs: map[string]string{"windows": "Example.Two", "darwin": "two"}},
	}
	got := ResolveAppsForHost(resolveCatalog(), apps, nil, "linux")
	names := map[string]string{}
	for _, skipped := range got.Skipped {
		names[skipped.AppID] = skipped.Name
	}
	want := map[string]string{
		"microsoft-office":  "Office",          // no Linux build: its module's name
		"obsidian-obsidian": "Obsidian",        // waits for consent: its module's name
		"example-unknown":   "Example.Unknown", // no module: its package reference
		"example-named":     "Captured Name",   // the captured name wins
		"example-two":       "",                // two references: no guess
	}
	for id, name := range want {
		if got, skipped := names[id]; !skipped || got != name {
			t.Errorf("%s = %q (skipped %v), want %q", id, got, skipped, name)
		}
	}
}

func TestLossyApprovalCannotGrantNonFreeConsent(t *testing.T) {
	catalog := resolveCatalog()
	def := catalog["apps.obsidian"].Platforms["linux"]
	def.Install = &PlatformInstall{Ref: "example", RequiresUnfree: true}
	catalog["apps.obsidian"].Platforms["linux"] = def
	const id = "winget:Obsidian.Obsidian"
	apps := []manifest.App{{ID: "notes", Refs: map[string]string{"windows": "Obsidian.Obsidian"}}}
	for _, tc := range []struct {
		choice Choice
		reason string
	}{{Choice{}, ReasonNeedsConsent}, {Choice{AllowLossy: true}, ReasonNeedsUnfree}, {Choice{AllowLossy: true, AllowUnfree: true}, ""}} {
		p := ResolveWithPreferences(catalog, apps, nil, "linux", Preferences{Choices: map[string]Choice{id: tc.choice}})
		if tc.reason == "" {
			if len(p.Apps) != 1 || !p.Apps[0].AllowUnfree {
				t.Fatalf("explicit consent missing: %+v", p)
			}
			continue
		}
		if len(p.Apps) != 0 || len(p.Skipped) != 1 || p.Skipped[0].Mapping().Reason != tc.reason {
			t.Fatalf("unexpected consent: %+v", p)
		}
	}
}

// A source package the person skips is a skipped row by choice. It is not a
// package with no install on this system, which would make the run partial.
func TestSkippedInventoryPackageIsExcludedByChoice(t *testing.T) {
	got := ResolveWithPreferences(resolveCatalog(), nil, map[string][]string{"dnf": {"ripgrep"}}, "linux", Preferences{Choices: map[string]Choice{InventoryIdentity("dnf", "ripgrep"): {Skip: true}}})
	if len(got.UnmappedInventory) != 0 {
		t.Fatalf("unmapped inventory = %v, want none", got.UnmappedInventory)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Reason != ReasonExcluded || got.Skipped[0].SourceID != InventoryIdentity("dnf", "ripgrep") {
		t.Fatalf("skipped = %+v, want the package excluded by choice", got.Skipped)
	}
}

// A person who skips an app or takes another one instead installs no second copy
// of it, so the choices contradict each other. The other consents go together.
func TestChoiceOfASecondCopyContradictsLeavingTheAppOut(t *testing.T) {
	for choice, ok := range map[string]bool{
		`{"allowSecondCopy": true}`: true,
		`{"allowSecondCopy": true, "allowLossy": true, "allowUnfree": true}`: true,
		`{"allowSecondCopy": true, "skip": true}`:                            false,
		`{"allowSecondCopy": true, "alternative": "other"}`:                  false,
		`{"allowSecondCopy": false}`:                                         false, // chooses nothing
	} {
		file := filepath.Join(t.TempDir(), "choices.jsonc")
		if err := os.WriteFile(file, []byte(`{"version": 1, "target": "linux", "apps": {"winget:X.X": `+choice+`}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		prefs, err := LoadPreferences("", PlatformLinux, file, nil)
		if (err == nil) != ok || ok && !prefs.Choices["winget:X.X"].AllowSecondCopy {
			t.Errorf("%s: %+v, %v", choice, prefs.Choices, err)
		}
	}
}

// An app that is there already is not installed, so nobody has to consent to its
// licence. Nothing else about the row changes.
func TestInstalledAppNeedsNoNonFreeConsent(t *testing.T) {
	catalog := resolveCatalog()
	def := catalog["apps.obsidian"].Platforms["linux"]
	def.Class, def.Note = ClassExact, ""
	def.Install = &PlatformInstall{Ref: "example", RequiresUnfree: true}
	catalog["apps.obsidian"].Platforms["linux"] = def
	apps := []manifest.App{{ID: "notes", Refs: map[string]string{"windows": "Obsidian.Obsidian"}}}
	for _, installed := range []bool{false, true} {
		got := ResolveWithPreferences(catalog, apps, nil, "linux", Preferences{Installed: func(app manifest.App) bool { return installed && app.Refs["linux"] == "example" }})
		if installed && (len(got.Apps) != 1 || got.Apps[0].AllowUnfree) || !installed && (len(got.Skipped) != 1 || got.Skipped[0].Mapping().Reason != ReasonNeedsUnfree) {
			t.Errorf("installed %v: %+v", installed, got)
		}
	}
}
