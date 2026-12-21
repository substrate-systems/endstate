// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// A Linux manifest names the daily command-line tools of its source machine
// only in sourceInventory. Planning it on another distribution must install
// each one through the catalogue, with no module and no package manager of
// the source distribution involved. The names are the Debian-family package
// names a captured apt inventory carries.
func TestInventoryPackagesWithACatalogueMappingGetAnInstall(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"ansible-core", "cmake", "fd-find", "glab", "hcloud-cli", "maven", "ruby-full", "sox", "xclip", "xvfb"}
	// The "ansible" community bundle is larger than Nix ansible (ansible-core), so it gets no
	// exact install; the catalogue offers ansible-core as an opt-in suggestion instead.
	inventory := map[string][]string{"apt": append(append([]string{}, names...), "ansible", "made-up-package")}

	got := ResolveWithPreferences(catalog, nil, inventory, PlatformLinux, prefs)

	if want := []string{"apt:made-up-package"}; strings.Join(got.UnmappedInventory, ",") != strings.Join(want, ",") {
		t.Errorf("unmapped inventory = %v, want %v", got.UnmappedInventory, want)
	}
	var bundle *AppResolution
	for i := range got.Skipped {
		if got.Skipped[i].SourceID == "apt:ansible" {
			bundle = &got.Skipped[i]
		}
	}
	if bundle == nil || len(bundle.Suggestions) != 1 || bundle.Suggestions[0].ID != "ansible-core" || bundle.Note == "" {
		t.Errorf("apt:ansible = %+v, want a skipped row with the ansible-core suggestion and a note", bundle)
	}
	installed := map[string]string{}
	for _, app := range got.Apps {
		if app.Refs[PlatformLinux] == "" {
			t.Errorf("app %s has no linux ref", app.ID)
		}
		installed[app.ID] = app.Refs[PlatformLinux]
	}
	var missing []string
	for _, name := range names {
		found := false
		for _, mapped := range got.Mapped {
			if mapped.SourceID == InventoryIdentity("apt", name) && mapped.Ref != "" && mapped.Class == ClassExact {
				found = true
			}
		}
		if !found {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no exact install for apt packages %v (installs: %v)", missing, installed)
	}
}

// A catalogue mapping must not override a module that already claims the
// package, and one package named under two source names installs once.
func TestInventoryCatalogueMappingYieldsToModulesAndDeduplicates(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	// The browser module claims its package name through platforms.linux.equivalents.
	got := ResolveWithPreferences(catalog, nil, map[string][]string{"apt": {"google-chrome-stable"}}, PlatformLinux, prefs)
	if len(got.Mapped) != 1 || got.Mapped[0].ModuleID != "apps.google-chrome" || got.Mapped[0].Driver != "flatpak" {
		t.Errorf("a module's own mapping must win over the package catalogue: %+v", got.Mapped)
	}

	got = ResolveWithPreferences(catalog, nil, map[string][]string{"apt": {"fd-find"}, "dnf": {"fd-find"}}, PlatformLinux, prefs)
	if len(got.UnmappedInventory) != 0 || len(got.Apps) != 1 {
		t.Fatalf("one package named by two managers installs once; apps = %+v, unmapped = %v", got.Apps, got.UnmappedInventory)
	}
	// The distribution's own name for the program lets the host check skip a
	// Nix copy of a program the host already has.
	if equivalents := got.Apps[0].Equivalents; strings.Join(equivalents["dnf"], ",") != "fd-find" || strings.Join(equivalents["pacman"], ",") != "fd" {
		t.Errorf("equivalents = %v, want the distribution names of the program", equivalents)
	}
}

// A package that Endstate leaves to the person, because installing it needs
// administrator rights, must say so. It is not an unexplained gap in the plan.
func TestInventoryPackageThatStaysBehindSaysWhy(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	got := ResolveWithPreferences(catalog, nil, map[string][]string{"apt": {"nvidia-container-toolkit"}}, PlatformLinux, prefs)
	if len(got.UnmappedInventory) != 0 || len(got.Apps) != 0 {
		t.Fatalf("a package left to the person is neither unmapped nor installed: unmapped=%v apps=%v", got.UnmappedInventory, got.Apps)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Reason != UnsupportedOnReason(PlatformLinux) || got.Skipped[0].Note == "" || got.Skipped[0].SourceID != "apt:nvidia-container-toolkit" {
		t.Errorf("skipped = %+v, want one unsupported_on_linux entry for the package with a note", got.Skipped)
	}
}

// A module that claims a package and says why it is unsupported explains the
// package in the plan. The leftBehind list covers only a package that no module
// explains, on the inventory path as on the app path.
func TestLeftBehindNoteNeverReplacesTheModulesOwnNote(t *testing.T) {
	catalog := map[string]*Module{
		"apps.vpn": {ID: "apps.vpn", DisplayName: "VPN",
			Matches: MatchCriteria{Winget: []string{"Example.Vpn"}},
			Platforms: map[string]PlatformVariant{"linux": {Class: ClassUnsupported, Note: "the module's own reason",
				Equivalents: map[string][]string{"apt": {"vpn-client"}}}}},
	}
	prefs := Preferences{LeftBehind: map[string]string{
		"winget:Example.Vpn": "the catalogue's reason", "apt:vpn-client": "the catalogue's reason",
		"apt:other-tool": "the catalogue's reason", "winget:Example.Other": "the catalogue's reason",
	}}
	apps := []manifest.App{{ID: "vpn", Refs: map[string]string{PlatformWindows: "Example.Vpn"}}, {ID: "other", Refs: map[string]string{PlatformWindows: "Example.Other"}}}

	got := ResolveWithPreferences(catalog, apps, map[string][]string{"apt": {"vpn-client", "other-tool"}}, PlatformLinux, prefs)

	notes := map[string]string{}
	moduleIDs := map[string]string{}
	for _, skipped := range got.Skipped {
		notes[skipped.SourceID], moduleIDs[skipped.SourceID] = skipped.Note, skipped.ModuleID
	}
	for source, want := range map[string]string{
		"winget:Example.Vpn": "the module's own reason", "apt:vpn-client": "the module's own reason",
		"winget:Example.Other": "the catalogue's reason", "apt:other-tool": "the catalogue's reason",
	} {
		if notes[source] != want {
			t.Errorf("note for %s = %q, want %q (skipped: %+v)", source, notes[source], want, got.Skipped)
		}
	}
	if moduleIDs["apt:vpn-client"] != "apps.vpn" || moduleIDs["apt:other-tool"] != "" {
		t.Errorf("module ids = %v, want apps.vpn only for the package its module claims", moduleIDs)
	}
}
