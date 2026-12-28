// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// player is the one app of oldComputer that every run installs.
var player = []string{"winget:Vendor.Player"}

// staysOut runs every command on file and wants the row id to say why it installs nothing.
func (pc *emptyComputer) staysOut(file manifest.Manifest, choices any, id, why string) {
	pc.t.Helper()
	path, chosen := pc.write("saved.jsonc", file), ""
	if choices != nil {
		chosen = pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": choices})
	}
	for command, rows := range map[string]map[string]handRow{
		"plan":          pc.plan(PlanFlags{Manifest: path, Choices: chosen}),
		"plan --target": pc.plan(PlanFlags{Manifest: path, Choices: chosen, Target: "windows"}),
		"apply":         pc.apply(ApplyFlags{Manifest: path, Choices: chosen, EnableRestore: true}),
		"verify":        pc.verify(VerifyFlags{Manifest: path, Choices: chosen}),
	} {
		row := one(pc.t, rows, id)
		if m := row.Mapping; row.Status != driver.StatusSkipped || row.Ref != "" || m == nil || m.Reason != modules.ReasonNoPackageIdentity || m.Class == modules.ClassExact || len(m.Suggestions) != 0 || m.Note != row.Message {
			pc.t.Errorf("%s: %+v %+v", command, row, row.Mapping)
		}
		if !strings.Contains(row.Message, why) || strings.Contains(row.Message, ":)") {
			pc.t.Errorf("%s says %q, want %q", command, row.Message, why)
		}
	}
	if raw, failure := RunPlan(PlanFlags{Manifest: path, Choices: chosen}); failure != nil {
		pc.t.Errorf("plan: %+v", failure)
	} else if text := raw.(*PlanResult).String(); !strings.Contains(text, why) || strings.Contains(text, "does not say which package") {
		pc.t.Errorf("the text of plan does not say %q:\n%s", why, text)
	}
	if !slices.Equal(pc.installs(), player) || pc.setups != 0 {
		pc.t.Errorf("installs %v, asks %d times for Chocolatey", pc.installs(), pc.setups)
	}
}

// A person installed an app by hand, got its package later and leaves the package out. The save keeps
// the uninstall entry, and it brings nothing.
func TestAPackageThatAnUpdateLeftOutStaysOut(t *testing.T) {
	catalog := readableCatalog(t)
	for name, pack := range map[string]string{"FileZilla 3.66": "filezilla", "RustDesk": "rustdesk", "Equalizer APO": "equalizerapo", "Keypirinha 2.27": "keypirinha"} {
		t.Run(pack, func(t *testing.T) {
			var saved manifest.Manifest
			t.Run("save", func(t *testing.T) {
				home := t.TempDir()
				for _, folder := range folders {
					t.Setenv(folder, filepath.Join(home, folder))
				}
				withCaptureCatalogLoader(t, catalog, nil)
				// Another version, or the entry would go on as the package.
				own := []driver.InstalledPackage{{Ref: pack, DisplayName: pack, Version: "9.9", InventoryRelationshipKnown: true}}
				var path string
				for _, turn := range []struct {
					choco []driver.InstalledPackage
					flags CaptureFlags
				}{{}, {own, CaptureFlags{Update: true}}, {own, CaptureFlags{Update: true, Exclude: "chocolatey:" + pack}}} {
					withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
						"winget":     {packages: []driver.InstalledPackage{{Ref: "Vendor.Player", DisplayName: "Player", Version: "3.0", Source: "winget", InventoryRelationshipKnown: true}}},
						"chocolatey": {packages: turn.choco},
					}, nil)
					readARPInventoryFn = func() []arp.Entry { return []arp.Entry{listedAs(name)} }
					turn.flags.Manifest = path
					next, _, failed := capturing(t, turn.flags)
					if failed != nil {
						t.Fatalf("%+v", failed)
					}
					path = next
				}
				file := filepath.Join(t.TempDir(), "saved.jsonc")
				if err := os.WriteFile(file, readCaptureManifestBytes(t, path), 0o644); err != nil {
					t.Fatal(err)
				}
				loaded, err := manifest.LoadManifest(file)
				if err != nil {
					t.Fatal(err)
				}
				saved = *loaded
			})
			if len(saved.LeftOut) != 1 || saved.LeftOut[0].Source != "chocolatey" || saved.LeftOut[0].Ref != pack || len(saved.Apps) != 2 {
				t.Fatalf("the save leaves out %+v and has %+v", saved.LeftOut, saved.Apps)
			}
			id := savedRowID(t, saved, name)
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				pc.staysOut(saved, nil, id, "The setup leaves out "+pack+" (chocolatey:"+pack+"), so Endstate does not install it. If you want it and do not have it, install it yourself")
			})
		})
	}
}

func TestNoRowInstallsWhatTheSaveLeavesOut(t *testing.T) {
	catalog := readableCatalog(t)
	entry, settings := listedAs("Keypirinha 2.27"), "APPDATA/Keypirinha/User/Keypirinha.ini"
	type name = manifest.LeftOutApp
	pack := func(by string) name {
		return name{Source: "chocolatey", Ref: "keypirinha", Name: "Keypirinha", By: by}
	}
	forms := map[string]name{
		"by a person":           pack(manifest.ByPerson),
		"by a source":           pack(manifest.BySource),
		"without a word":        pack(""),
		"an earlier name":       {Source: "uninstall_list", Ref: "Older", Name: "Older Launcher", Key: "Older", By: manifest.ByPerson, Also: []name{{Source: "chocolatey", Ref: "keypirinha", By: manifest.BySource}}},
		"other capitals":        {Source: "Chocolatey", Ref: " Keypirinha", By: manifest.ByPerson},
		"its variant":           {Source: "chocolatey", Ref: "Keypirinha.Install", Name: "keypirinha.install", By: manifest.ByPerson},
		"only a name":           {Source: "chocolatey", Name: "Keypirinha", By: manifest.ByPerson},
		"a source of Linux":     {Source: "nix_user", Ref: "keypirinha", By: manifest.ByPerson},
		"the uninstall entry":   {Source: "uninstall_list", Ref: strings.ToUpper(entry.Key), Key: entry.Key, Name: "Keypirinha 2.27", Version: "2.27", By: manifest.ByPerson},
		"the row of a person's": {Source: "by_hand", Ref: "my-launcher", Name: "Keypirinha", By: manifest.ByPerson},
	}
	for row, saved := range map[string]manifest.Manifest{
		"entry":              oldComputer(t, catalog, []arp.Entry{entry}),
		"entry and settings": oldComputer(t, catalog, []arp.Entry{entry}, settings),
		"settings":           oldComputer(t, catalog, nil, settings),
	} {
		id := "keypirinha"
		if row != "settings" {
			id = savedRowID(t, saved, entry.DisplayName)
		}
		for form, left := range forms {
			// The choice is from an offer that the person accepted before.
			for choice, choices := range map[string]any{"": nil, ", an old choice": map[string]any{"chocolatey:keypirinha": map[string]any{"alternative": "keypirinha"}}} {
				t.Run(row+", "+form+choice, func(t *testing.T) {
					onEmptyComputer(t, catalog, func(pc *emptyComputer) {
						file := saved
						file.LeftOut = []name{left}
						pc.staysOut(file, choices, id, "The setup leaves out ")
						pc.put(settings) // a restore puts them there, and they are no app
						pc.choco.installCalls, pc.winget.installCalls, pc.winget.installed = nil, nil, map[string]bool{}
						pc.staysOut(file, choices, id, "The setup leaves out ")
					})
				})
			}
		}
	}
}

func TestTheSettingsOfALeftOutAppArriveWithoutIt(t *testing.T) {
	catalog := readableCatalog(t)
	settings := "APPDATA/Keypirinha/User/Keypirinha.ini"
	for row, listed := range map[string][]arp.Entry{"entry and settings": {listedAs("Keypirinha 2.27")}, "settings": nil} {
		t.Run(row, func(t *testing.T) {
			saved := oldComputer(t, catalog, listed, settings)
			saved.LeftOut = []manifest.LeftOutApp{{Source: "chocolatey", Ref: "keypirinha", By: manifest.ByPerson}}
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				target := filepath.Join(pc.home, filepath.FromSlash(settings))
				saved.Restore = []manifest.RestoreEntry{{Type: "copy", Source: "./configs/keypirinha/Keypirinha.ini", Target: target, Backup: true, Optional: true, FromModule: "apps.keypirinha"}}
				path := pc.write("saved.jsonc", saved)
				putFiles(t, filepath.Dir(path), "configs/keypirinha/Keypirinha.ini")
				pc.apply(ApplyFlags{Manifest: path, EnableRestore: true})
				if _, err := os.Stat(target); err != nil || !slices.Equal(pc.installs(), player) {
					t.Errorf("settings: %v, installs %v", err, pc.installs())
				}
			})
		})
	}
}

// The save has the package already, or that package waits. The entry of the same app brings no second one.
func TestAnAppWithAnotherPackageInstallsOnce(t *testing.T) {
	catalog := readableCatalog(t)
	saved := oldComputer(t, catalog, []arp.Entry{listedAs("RustDesk")})
	id := savedRowID(t, saved, "RustDesk")
	for pack, other := range map[string]manifest.App{
		"winget:RustDesk.RustDesk":    {ID: "other", DisplayName: "RustDesk", Refs: map[string]string{"windows": "RustDesk.RustDesk"}},
		"chocolatey:rustdesk.install": {ID: "other", DisplayName: "rustdesk.install", Driver: "chocolatey", Refs: map[string]string{"windows": "rustdesk.install"}},
	} {
		name, why := other.DisplayName, "The setup already has this app as "+pack
		t.Run(name, func(t *testing.T) {
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				file := saved
				file.Apps = append(slices.Clone(saved.Apps), other)
				path := pc.write("saved.jsonc", file)
				if row := one(t, pc.apply(ApplyFlags{Manifest: path}), id); row.Status != driver.StatusSkipped || !strings.Contains(row.Message, why) {
					t.Errorf("%+v", row)
				}
				if want := []string{pack, "winget:Vendor.Player"}; !slices.Equal(pc.installs(), want) {
					t.Errorf("installs %v, want %v", pc.installs(), want)
				}
			})
		})
		t.Run(name+", waiting", func(t *testing.T) {
			raw, err := json.Marshal(other)
			if err != nil {
				t.Fatal(err)
			}
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				file := saved
				file.WaitingApps = []manifest.WaitingApp{{App: raw, MayBe: manifest.LeftOutApp{Source: "uninstall_list", Ref: "Older", Name: "Older Desk"}}}
				pc.staysOut(file, nil, id, why)
			})
		})
	}
}

// Another app stays its own choice, also when the same module holds its settings.
func TestWhatIsNotTheAppDoesNotHoldItBack(t *testing.T) {
	catalog := readableCatalog(t)
	for name, test := range map[string]struct {
		listed, pack string
		left         manifest.LeftOutApp
		beside       *manifest.App
	}{
		"another edition is left out": {listed: "IntelliJ IDEA 2025.1", pack: "winget:JetBrains.IntelliJIDEA",
			left: manifest.LeftOutApp{Source: "winget", Ref: "JetBrains.IntelliJIDEA.Community", Name: "IntelliJ IDEA Community Edition 2025.1", Version: "2025.1", By: manifest.ByPerson}},
		"another edition is in the save": {listed: "IntelliJ IDEA 2025.1", pack: "winget:JetBrains.IntelliJIDEA",
			beside: &manifest.App{ID: "community", DisplayName: "IntelliJ IDEA Community Edition 2025.1", Refs: map[string]string{"windows": "JetBrains.IntelliJIDEA.Community"}}},
		"a package without a name is in the save": {listed: "IntelliJ IDEA 2025.1", pack: "winget:JetBrains.IntelliJIDEA",
			beside: &manifest.App{ID: "community", Refs: map[string]string{"windows": "JetBrains.IntelliJIDEA.Community"}}},
		"another major version is left out": {listed: "Fences 5", pack: "winget:Stardock.Fences.5",
			left: manifest.LeftOutApp{Source: "winget", Ref: "Stardock.Fences.4", Name: "Fences 4", Version: "4", By: manifest.ByPerson}},
		"an older entry is left out": {listed: "Keypirinha 2.27", pack: "chocolatey:keypirinha",
			left: manifest.LeftOutApp{Source: "uninstall_list", Ref: "Older", Key: "Older", Name: "Keypirinha 2.26", Version: "2.26", By: manifest.ByPerson}},
		"neither entry has a key": {listed: "Keypirinha 2.27", pack: "chocolatey:keypirinha",
			left: manifest.LeftOutApp{Source: "uninstall_list", Name: "Other App", By: manifest.ByPerson}},
		"another app is left out": {listed: "Keypirinha 2.27", pack: "chocolatey:keypirinha",
			left: manifest.LeftOutApp{Source: "chocolatey", Ref: "filezilla", Name: "FileZilla", By: manifest.ByPerson}},
	} {
		t.Run(name, func(t *testing.T) {
			saved := oldComputer(t, catalog, []arp.Entry{listedAs(test.listed)})
			want := []string{"winget:Vendor.Player", test.pack}
			if test.left.Source != "" {
				saved.LeftOut = []manifest.LeftOutApp{test.left}
			}
			for _, app := range saved.Apps {
				if app.Fingerprint != nil && test.left.Name == "Other App" {
					app.Fingerprint.Key = "" // as a person can write it
				}
			}
			if test.beside != nil {
				saved.Apps = append(saved.Apps, *test.beside)
				want = append(want, "winget:"+test.beside.Refs["windows"])
			}
			slices.Sort(want)
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				pc.apply(ApplyFlags{Manifest: pc.write("saved.jsonc", saved)})
				if !slices.Equal(pc.installs(), want) {
					t.Errorf("installs %v, want %v", pc.installs(), want)
				}
			})
		})
	}
}
