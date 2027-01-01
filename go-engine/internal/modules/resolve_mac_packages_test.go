// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// A save from Linux names a program by its package of a distribution, of Nix or of Flatpak.
// A Mac takes the Homebrew package that the package catalogue has for it, and a module keeps
// its say.
func TestAMacGetsThePackagesOfALinuxSave(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformDarwin, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		apps      []manifest.App
		inventory map[string][]string
		want      string
	}{
		{want: "tree", inventory: map[string][]string{"apt": {"tree"}}},
		{want: "fd", inventory: map[string][]string{"apt": {"fd-find"}, "dnf": {"fd-find"}}}, // one program, one row
		{want: "tree", apps: []manifest.App{{ID: "app", Version: "2.2", Refs: map[string]string{PlatformLinux: "tree"}}}},
		{want: "tree", apps: []manifest.App{{ID: "app", Refs: map[string]string{PlatformLinux: "tree"}}}, inventory: map[string][]string{"apt": {"tree"}}},
		{want: "cask:brave-browser", apps: []manifest.App{{ID: "app", Driver: "flatpak", Refs: map[string]string{PlatformLinux: "com.brave.Browser"}}}},
		{want: "cask:syncthing-app", inventory: map[string][]string{"apt": {"syncthing"}}}, // by its module
	} {
		got := ResolveWithPreferences(catalog, test.apps, test.inventory, PlatformDarwin, prefs)
		if len(got.Apps) != 1 || got.Apps[0].Driver != "brew" || got.Apps[0].Refs[PlatformDarwin] != test.want || got.Apps[0].Version != "" || len(got.UnmappedInventory) != 0 {
			t.Errorf("%+v %v installs %+v, skips %+v and does not know %v; want %s", test.apps, test.inventory, got.Apps, got.Skipped, got.UnmappedInventory, test.want)
			continue
		}
		if len(got.Mapped) != 1 || got.Mapped[0].Class != ClassExact || got.Mapped[0].Ref != test.want {
			t.Errorf("%+v %v is mapped as %+v", test.apps, test.inventory, got.Mapped)
		}
	}
	unknown := ResolveWithPreferences(catalog, []manifest.App{{ID: "app", Refs: map[string]string{PlatformLinux: "made-up-package"}}}, nil, PlatformDarwin, prefs)
	if len(unknown.Apps) != 0 || len(unknown.Skipped) != 1 {
		t.Errorf("a package that nobody knows installs %+v and skips %+v", unknown.Apps, unknown.Skipped)
	}
}

// A package of a Linux save that no module names is the same one that the package catalogue
// has for a Mac, or a note or a stand-in says what the person does.
func TestEveryPackageOfThePackageCatalogueHasAnAnswerOnAMac(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformDarwin, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range prefs.packages.Entries() {
		names := []string{PackageIdentity(PlatformLinux, "", entry.Nix.Attribute)}
		for _, name := range entry.Aliases["debian"] {
			names = append(names, InventoryIdentity("apt", name))
		}
		for _, name := range names {
			row, _ := probe(catalog, prefs, PlatformDarwin, name)
			if row == nil || row.Reason != "" && row.Note == "" && len(row.Suggestions) == 0 {
				t.Errorf("%s: %+v says nothing for %s", entry.ID, row, name)
			}
		}
	}
}
