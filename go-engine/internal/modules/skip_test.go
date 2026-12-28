// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestSkipEachShippedPackageName(t *testing.T) {
	catalog := shippedCatalog(t)
	for _, goos := range []string{PlatformLinux, PlatformWindows} {
		for _, mod := range catalog {
			install := hostPlatform(mod, goos)
			if install == nil || install.Install == nil {
				continue
			}
			target := PackageIdentity(goos, install.Install.Driver, install.Install.Ref)
			var names []string
			var source manifest.App
			for _, os := range PlatformOSes() {
				p := hostPlatform(mod, os)
				if p == nil {
					continue
				}
				if p.Install != nil {
					names = append(names, PackageIdentity(os, p.Install.Driver, p.Install.Ref))
					if source.ID == "" || os != goos {
						source = manifest.App{ID: "subject", Driver: p.Install.Driver, Refs: map[string]string{os: p.Install.Ref}}
					}
				}
				for manager, refs := range p.Equivalents {
					for _, ref := range refs {
						names = append(names, InventoryIdentity(manager, ref))
					}
				}
			}
			if len(names) < 2 {
				continue
			}
			other := manifest.App{ID: "other", Refs: map[string]string{goos: "Example.Unrelated"}}
			apps := []manifest.App{source, other}
			held := 1
			if install.Class == ClassExact && source.Refs[goos] == "" {
				apps = append(apps, manifest.App{ID: "direct", Driver: install.Install.Driver, Refs: map[string]string{goos: install.Install.Ref}})
				held++
			}
			consent := AppIdentities(source)[0]
			for _, name := range names {
				t.Run(goos+"/"+mod.ID+"/"+name, func(t *testing.T) {
					prefs := Preferences{Choices: map[string]Choice{consent: {AllowLossy: true, AllowUnfree: true}}}
					before := ResolveWithPreferences(catalog, apps, nil, goos, prefs)
					if !slices.ContainsFunc(before.Apps, func(a manifest.App) bool {
						return PackageIdentity(goos, a.Driver, a.Refs[goos]) == target
					}) {
						t.Fatalf("fixture does not install %s: %+v", target, before)
					}
					prefs.Choices[name] = Choice{Skip: true}
					got := ResolveWithPreferences(catalog, apps, nil, goos, prefs)
					if len(got.Apps) != 1 || got.Apps[0].ID != other.ID || len(got.Skipped) != held || slices.ContainsFunc(got.Skipped, func(r AppResolution) bool { return r.Reason != ReasonExcluded }) {
						t.Fatalf("skip %s should leave only the unrelated app: %+v", name, got)
					}
				})
			}
		}
	}
}

func TestSkipExactRowsTogether(t *testing.T) {
	apps := []manifest.App{
		{ID: "first", Refs: map[string]string{"windows": "Example.Old", "linux": "shared"}},
		{ID: "second", Refs: map[string]string{"linux": "shared"}},
		{ID: "other", Refs: map[string]string{"linux": "other"}},
	}
	got := ResolveWithPreferences(nil, apps, nil, PlatformLinux, Preferences{Choices: map[string]Choice{"winget:Example.Old": {Skip: true}}})
	if len(got.Apps) != 1 || got.Apps[0].ID != "other" || len(got.Skipped) != 2 {
		t.Fatalf("expected the two exact rows held together: %+v", got)
	}
}

func TestSkipByASystemPackageOfTheRow(t *testing.T) {
	apps := []manifest.App{
		{ID: "editor", Refs: map[string]string{"linux": "editor"}, Equivalents: map[string][]string{"dnf": {"editor-bin"}}},
		{ID: "other", Refs: map[string]string{"linux": "other"}},
	}
	got := ResolveWithPreferences(nil, apps, nil, PlatformLinux, Preferences{Choices: map[string]Choice{"dnf:editor-bin": {Skip: true}}})
	if len(got.Apps) != 1 || got.Apps[0].ID != "other" || len(got.SkipNotices) != 0 {
		t.Fatalf("expected the row that names the package held: %+v", got)
	}
}

// An app that came by hand goes to the package of its module, so the name of that package leaves it out too.
func TestSkipAnAppThatCameByHand(t *testing.T) {
	catalog := map[string]*Module{"apps.tool": {ID: "apps.tool", DisplayName: "Tool", Platforms: map[string]PlatformVariant{
		PlatformWindows: {Class: ClassExact, Install: &PlatformInstall{Ref: "Example.Tool"}},
		PlatformLinux:   {Class: ClassExact, Install: &PlatformInstall{Ref: "tool"}},
	}}}
	apps := []manifest.App{
		{ID: "tool", Manual: &manifest.ManualApp{}, OwnPackage: "winget:Example.Tool"},
		{ID: "other", Refs: map[string]string{"linux": "other"}},
	}
	for _, name := range []string{"winget:Example.Tool", PackageIdentity(PlatformLinux, "", "tool")} {
		got := ResolveWithPreferences(catalog, apps, nil, PlatformLinux, Preferences{Choices: map[string]Choice{name: {Skip: true}}})
		if len(got.Apps) != 1 || got.Apps[0].ID != "other" || len(got.Skipped) != 1 || len(got.SkipNotices) != 0 {
			t.Errorf("%s does not leave out the app that came by hand: %+v", name, got)
		}
	}
}

func TestSkipPackageCatalogueAlias(t *testing.T) {
	catalog := shippedCatalog(t)
	prefs, err := LoadPreferences("../../..", PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	byIdentity := indexInstallClaims(catalog)
	for _, entry := range prefs.packages.Entries() {
		target := PackageIdentity(PlatformLinux, "", entry.Nix.Attribute)
		names := []string{target}
		var inventory map[string][]string
		for _, manager := range distro.Managers() {
			for _, ref := range entry.Aliases[manager.AliasSource()] {
				if declaresInstall(byIdentity[InventoryIdentity(string(manager), ref)], PlatformLinux) {
					continue
				}
				names = append(names, InventoryIdentity(string(manager), ref))
				if inventory == nil {
					inventory = map[string][]string{string(manager): {ref}}
				}
			}
		}
		if inventory == nil {
			continue
		}
		for _, name := range names {
			t.Run(entry.ID+"/"+name, func(t *testing.T) {
				prefs.Choices = map[string]Choice{name: {Skip: true}}
				after := ResolveWithPreferences(catalog, nil, inventory, PlatformLinux, prefs)
				if len(after.Apps) != 0 || len(after.Skipped) != 1 || after.Skipped[0].Reason != ReasonExcluded {
					t.Fatalf("expected the name to hold the inventory row: %+v", after)
				}
			})
		}
	}
}
