// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"regexp"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// linuxRefForms is the form of a package name per driver of a Linux install: a
// Flathub application ID, a bare nixpkgs attribute, a distribution package.
var linuxRefForms = map[string]*regexp.Regexp{
	"flatpak":    regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(\.[A-Za-z_][A-Za-z0-9_-]*){2,}$`),
	"":           regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`),
	"packagekit": regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]*$`),
}

// macRefForms is the same for a Mac: a formula or a cask of Homebrew itself.
var macRefForms = map[string]*regexp.Regexp{
	"brew": regexp.MustCompile(`^(cask:)?[a-z0-9][a-z0-9@.+_-]*$`),
}

func shippedCatalog(t *testing.T) map[string]*Module {
	t.Helper()
	catalog, diagnostics, err := GetCatalogWithDiagnostics("../../..")
	if err != nil {
		t.Fatal(err)
	}
	// A module that does not load leaves the catalogue with a diagnostic.
	for _, d := range diagnostics {
		t.Errorf("%s: %s", d.Code, d.Message)
	}
	return catalog
}

func linuxInstallModules(catalog map[string]*Module) []*Module {
	return installModules(catalog, PlatformLinux)
}

// installModules are the modules that name a package on goos, by their ID.
func installModules(catalog map[string]*Module, goos string) []*Module {
	var found []*Module
	for _, m := range catalog {
		if p := m.PlatformFor(goos); p != nil && p.Install != nil {
			found = append(found, m)
		}
	}
	slices.SortFunc(found, func(a, b *Module) int {
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
	return found
}

func TestCatalogIntegrity_LinuxInstallNames(t *testing.T) {
	checkInstallNames(t, PlatformLinux, linuxRefForms)
}

func TestCatalogIntegrity_MacInstallNames(t *testing.T) {
	checkInstallNames(t, PlatformDarwin, macRefForms)
}

func checkInstallNames(t *testing.T, goos string, forms map[string]*regexp.Regexp) {
	t.Helper()
	// npm comes with Node.js, so the two modules name the same packages.
	shared := map[string]string{"apps.npm": "apps.nodejs"}
	owner := map[string]string{}
	claim := func(name, module string) {
		if peer, ok := shared[module]; ok {
			module = peer
		}
		if other, taken := owner[name]; taken && other != module {
			t.Errorf("%s and %s both claim %s", other, module, name)
		}
		owner[name] = module
	}
	for _, m := range installModules(shippedCatalog(t), goos) {
		p := m.PlatformFor(goos)
		form, known := forms[p.Install.Driver]
		if !known || !form.MatchString(p.Install.Ref) {
			t.Errorf("%s: %q is no name for driver %q", m.ID, p.Install.Ref, p.Install.Driver)
		}
		claim(PackageIdentity(goos, p.Install.Driver, p.Install.Ref), m.ID)
		for manager, names := range p.Equivalents {
			for _, name := range names {
				claim(InventoryIdentity(manager, name), m.ID)
			}
		}
	}
}

// A block for Linux or a Mac replaces the module's own entries in a save from
// Windows. An install or a note alone must not take away a file that the system
// gets back without the block.
func TestCatalogIntegrity_LinuxInstallKeepsWhatARestoreDoes(t *testing.T) {
	// The rustup settings name the toolchain of the source system.
	leftBehind := map[string]bool{"apps.rustup-cargo": true}
	catalog := shippedCatalog(t)
	check := func(m *Module, goos string) {
		p := m.PlatformFor(goos)
		if p == nil || leftBehind[m.ID] || m.EffectiveSchemaVersion() == 3 || len(p.Restore) > 0 || p.Config != nil {
			return
		}
		for _, r := range m.Restore {
			if !WindowsOnlyRestore(r.Type, r.Source, r.Target) {
				t.Errorf("%s: platforms.%s has no restore, and the system restores %q without the block", m.ID, goos, r.Target)
			}
		}
	}
	for _, m := range linuxInstallModules(catalog) {
		check(m, PlatformLinux)
	}
	for _, m := range catalog {
		check(m, PlatformDarwin)
	}
}

// A save from Windows gets the Linux app of every winget package of a module,
// and a save from Linux gets the Windows app back, or hears that Windows has none.
func TestCatalogLinuxInstallsCrossBothWays(t *testing.T) {
	catalog := shippedCatalog(t)
	for _, m := range linuxInstallModules(catalog) {
		p := m.PlatformFor(PlatformLinux)
		winget := m.Matches.Winget
		for _, id := range winget {
			choice := Choice{AllowLossy: p.Class == ClassLossy, AllowUnfree: p.Install.RequiresUnfree}
			prefs := Preferences{}
			if choice != (Choice{}) {
				prefs.Choices = map[string]Choice{PackageIdentity(PlatformWindows, "winget", id): choice}
			}
			apps := []manifest.App{{ID: "app", Refs: map[string]string{PlatformWindows: id}}}
			host := ResolveWithPreferences(catalog, apps, nil, PlatformLinux, prefs)
			if len(host.Apps) != 1 || host.Apps[0].Refs[PlatformLinux] != p.Install.Ref || host.Apps[0].Driver != p.Install.Driver {
				t.Errorf("%s: winget %s on Linux gives %+v, skipped %+v", m.ID, id, host.Apps, host.Skipped)
			}
		}
		host := hostPlatform(m, PlatformWindows)
		if host == nil {
			continue // only Linux has it
		}
		windows := host.Install
		names := []manifest.App{{ID: "app", Driver: p.Install.Driver, Refs: map[string]string{PlatformLinux: p.Install.Ref}}}
		inventory := []map[string][]string{nil}
		for manager, packages := range p.Equivalents {
			for _, name := range packages {
				inventory = append(inventory, map[string][]string{manager: {name}})
			}
		}
		for i, packages := range inventory {
			apps := names
			if i > 0 {
				apps = nil
			}
			host := ResolveAppsForHost(catalog, apps, packages, PlatformWindows)
			if windows == nil {
				if len(host.Apps) != 0 || len(host.Skipped) != 1 || host.Skipped[0].Reason != UnsupportedOnReason(PlatformWindows) {
					t.Errorf("%s: %v %v on Windows gives %+v, skipped %+v", m.ID, apps, packages, host.Apps, host.Skipped)
				}
				continue
			}
			if len(host.Apps) != 1 || host.Apps[0].Refs[PlatformWindows] != windows.Ref {
				t.Errorf("%s: %v %v on Windows gives %+v, skipped %+v", m.ID, apps, packages, host.Apps, host.Skipped)
			}
		}
	}
}

// Some packages of Winget are not the program that a module of nearly the same name
// installs. They stay as they are on Windows, and Linux only offers the other program.
func TestCatalogOffersAnotherProgramAndDoesNotCallItTheSame(t *testing.T) {
	catalog := shippedCatalog(t)
	prefs, err := LoadPreferences(productionRepoRoot(), PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	onWindows := func(ref string) []manifest.App {
		return []manifest.App{{ID: "app", Driver: "winget", Refs: map[string]string{PlatformWindows: ref}}}
	}

	for ref, want := range map[string]PlatformInstall{
		"Kopia.KopiaCLI":           {Driver: "flatpak", Ref: "io.kopia.KopiaUI"},
		"GermanCoding.SyncTrayzor": {Ref: "syncthing"},
		"SyncTrayzor.SyncTrayzor":  {Ref: "syncthing"},
	} {
		t.Run(ref, func(t *testing.T) {
			got := ResolveWithPreferences(catalog, onWindows(ref), nil, PlatformWindows, Preferences{})
			if len(got.Apps) != 1 || got.Apps[0].Refs[PlatformWindows] != ref || len(got.Skipped) != 0 {
				t.Errorf("Windows installs %+v and skips %+v", got.Apps, got.Skipped)
			}
			for _, m := range MatchModulesForAppsIncludingInstall(catalog, onWindows(ref)) {
				if m.Owns(onWindows(ref)[0]) {
					t.Errorf("on Windows it is %s", m.ID)
				}
			}

			got = ResolveWithPreferences(catalog, onWindows(ref), nil, PlatformLinux, prefs)
			if len(got.Apps) != 0 || len(got.Skipped) != 1 || len(got.Skipped[0].Suggestions) != 1 {
				t.Fatalf("Linux installs %+v and skips %+v", got.Apps, got.Skipped)
			}
			offer := got.Skipped[0].Suggestions[0]
			if offer.SameApp || offer.Install == nil || offer.Install.Driver != want.Driver || offer.Install.Ref != want.Ref {
				t.Errorf("Linux offers %+v", offer)
			}
			chosen := prefs
			chosen.Choices = map[string]Choice{"winget:" + ref: {Alternative: offer.ID}}
			got = ResolveWithPreferences(catalog, onWindows(ref), nil, PlatformLinux, chosen)
			if len(got.Apps) != 1 || got.Apps[0].Refs[PlatformLinux] != want.Ref || len(got.Mapped) != 1 || got.Mapped[0].Class != ClassLossy {
				t.Errorf("the choice installs %+v as %+v", got.Apps, got.Mapped)
			}
		})
	}

	// The same program asks nothing, from Windows and from a package of a distribution.
	for ref, want := range map[string]string{"Kopia.KopiaUI": "io.kopia.KopiaUI", "Syncthing.Syncthing": "syncthing"} {
		got := ResolveWithPreferences(catalog, onWindows(ref), nil, PlatformLinux, prefs)
		if len(got.Skipped) != 0 || len(got.Apps) != 1 || got.Apps[0].Refs[PlatformLinux] != want || got.Mapped[0].Class != ClassExact {
			t.Errorf("%s on Linux: installs %+v, asks %+v", ref, got.Mapped, got.Skipped)
		}
	}
	for _, manager := range []string{"apt", "dnf", "pacman", "zypper"} {
		got := ResolveWithPreferences(catalog, nil, map[string][]string{manager: {"syncthing"}}, PlatformLinux, prefs)
		if len(got.Skipped) != 0 || len(got.Apps) != 1 || got.Apps[0].Refs[PlatformLinux] != "syncthing" || got.Mapped[0].Class != ClassExact {
			t.Errorf("syncthing of %s: installs %+v, asks %+v", manager, got.Mapped, got.Skipped)
		}
	}
}
