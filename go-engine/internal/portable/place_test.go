// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A preference that a released version wrote is undone at the same place, and a new run
// writes it there again. So no shipped preference may move when the rule for places grows.
func TestNoShippedPreferenceMoves(t *testing.T) {
	seen := 0
	for id, m := range shippedCatalog(t) {
		for setting, def := range m.PortableSettings {
			for goos, target := range def.Targets {
				if target.File == "" {
					continue
				}
				seen++
				// The rule of the released versions, for the file and for the older file.
				old := func(file string) (own, personal string) {
					if goos != modules.PlatformLinux {
						return file, file
					}
					if rest, found := strings.CutPrefix(file, "~/.config/"); found {
						return ".config/" + rest, ".config/" + rest // for an app that does not ask for XDG_CONFIG_HOME
					}
					if rest, found := strings.CutPrefix(file, ".config/"); found {
						return "${xdg.config}/" + rest, "${xdg.config}/" + rest
					}
					if parts := strings.SplitN(file, "/", 5); len(parts) == 5 && parts[0] == ".var" && parts[1] == "app" && (parts[3] == "config" || parts[3] == "data") {
						return file, "${xdg." + parts[3] + "}/" + parts[4]
					}
					if file == ".local/share/DBeaverData" || file == ".local/share/.DBeaverData" {
						return file, file // the start script of the Flatpak reads this folder, whatever the environment says
					}
					t.Errorf("%s %s: %s is at a place that no released version had", id, setting, file)
					return file, file
				}
				own, personal := old(target.File)
				var got []string
				for _, p := range placements(m, goos, target) {
					got = append(got, p.target.File)
					_, declared := m.OlderSettings(target.File)
					for got, older := range map[string]string{p.older.File: declared.File, p.older.Former: declared.Former} {
						if older == "" {
							continue
						}
						if olderOwn, olderPersonal := old(older); got != olderOwn && got != olderPersonal {
							t.Errorf("%s %s: the older place is %s", id, setting, got)
						}
					}
					needs := p.target.AppMakesFile() && !strings.HasPrefix(p.target.File, "${xdg.config}/")
					if p.needsStart() != needs {
						t.Errorf("%s %s: needsStart at %s = %v", id, setting, p.target.File, !needs)
					}
				}
				want := own
				if personal != own {
					want += " " + personal
				}
				if strings.Join(got, " ") != want {
					t.Errorf("%s %s on %s: places %q, want %q", id, setting, goos, got, want)
				}
			}
		}
	}
	if seen < 100 {
		t.Fatalf("only %d preferences read", seen)
	}
}

// configFolder is where a test below HOME has the configuration folder: at name, but on Windows
// at the usual place, because a path of Windows is no folder of the XDG specification.
func configFolder(name string) string {
	if runtime.GOOS == "windows" {
		return ".config"
	}
	return name
}

func TestAFileOfAFlatpakHasOnePlaceForEveryOtherCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the folders of the XDG specification have no place on Windows")
	}
	home, elsewhere := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", elsewhere)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	const inside = ".var/app/org.example.Sample/"
	for file, want := range map[string]string{
		inside + "config/sample/options.json": filepath.Join(elsewhere, "sample/options.json"),
		inside + "data/sample/themes":         filepath.Join(home, "data/sample/themes"),
		inside + ".sample/config":             filepath.Join(home, ".sample/config"),
		inside + "cache/sample":               "",
		inside + "data":                       "",
		".config/sample-desktop/keymap.json":  "", // the Flatpak reads the person's own folder
		".samplerc":                           "",
	} {
		if got, ok := PersonalPath(home, file); got != want || ok != (want != "") {
			t.Errorf("%s: %q %v, want %q", file, got, ok, want)
		}
	}
}

// The new pairs hold for a preference too, with its undo.
func TestAPreferenceInTheDataFolderFollowsTheCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the folders of the XDG specification have no place on Windows")
	}
	m := &modules.Module{ID: "apps.sample", Platforms: map[string]modules.PlatformVariant{"linux": {
		Install: &modules.PlatformInstall{Ref: "org.example.Sample", Driver: "flatpak"}, Equivalents: map[string][]string{"apt": {"sample"}},
	}}, PortableSettings: map[string]modules.PortableSettingDef{}}
	for id, file := range map[string]string{"theme": "data/sample/view.json", "size": ".sample/view.json"} {
		m.PortableSettings[id] = modules.PortableSettingDef{Type: "boolean", Targets: map[string]modules.SettingTarget{
			"windows": {Format: "jsonc", File: "AppData/Roaming/Sample/" + id + ".json", Key: id},
			"linux":   {Format: "jsonc", File: ".var/app/org.example.Sample/" + file, Key: id},
		}}
	}
	catalog := Catalog{m.ID: m}
	home := t.TempDir()
	data := filepath.Join(home, "elsewhere")
	t.Setenv("XDG_DATA_HOME", data)
	settings := []manifest.PortableSetting{
		{AppID: "app", ModuleID: m.ID, ID: "size", SourceOS: "windows", Value: []byte("true")},
		{AppID: "app", ModuleID: m.ID, ID: "theme", SourceOS: "windows", Value: []byte("true")},
	}
	app := manifest.App{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Sample"}, Copy: manifest.InstalledCopy{Package: "apt:sample"}}
	changes := applyAll(t, catalog, home, []manifest.App{app}, settings)
	for i, want := range []string{filepath.Join(home, ".sample/view.json"), filepath.Join(data, "sample/view.json")} {
		at, err := catalog.Destination(home, "linux", changes[i])
		if err != nil || at.File != want || !present(home, strings.TrimPrefix(want, home+"/")) {
			t.Errorf("%s was written to %s, %v; want %s", changes[i].Setting.ID, at.File, err, want)
		}
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "third"))
	if _, err := catalog.Destination(home, "linux", changes[1]); err != ErrElsewhere {
		t.Errorf("under another data folder: %v, want ErrElsewhere", err)
	}
	t.Setenv("XDG_DATA_HOME", data)
	undoAll(t, catalog, home, changes)
}
