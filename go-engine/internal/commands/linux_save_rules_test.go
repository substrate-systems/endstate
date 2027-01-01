// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// Each copy of an app has the files of its first start, and the one that the person uses has more. An empty
// folder is nothing.
func TestTheCopyInUseHasMoreFiles(t *testing.T) {
	type app struct {
		id, ref, name, folder string // below the place of the copy, with the files of a person
		flatpak, personal     string // the places
		first                 map[string]string
	}
	godot := app{id: "godot", ref: "org.godotengine.Godot", name: "Godot Engine", folder: "text_editor_themes/", flatpak: ".var/app/org.godotengine.Godot/config/godot/", personal: ".config/godot/"}
	krita := app{id: "krita", ref: "org.kde.krita", name: "Krita", folder: "brushes/", flatpak: ".var/app/org.kde.krita/data/krita/", personal: ".local/share/krita/",
		first: map[string]string{".var/app/org.kde.krita/config/kritarc": "newCursorStyle=1\n", ".config/kritarc": "newCursorStyle=2\n"}}
	const both, alone = " is installed twice, and both copies have settings files. The save has the settings of ", " is installed twice, and Endstate found settings only in "
	for _, app := range []app{godot, krita} {
		for name, test := range map[string]struct {
			flatpak, personal []string // files of a person
			empty             string   // a place with empty folders
			started           bool     // both copies have the files of a first start
			newer             string
			want, says        string
		}{
			"empty folders in the Flatpak":     {personal: []string{"own"}, empty: app.flatpak, want: "package", says: alone},
			"empty folders beside the package": {flatpak: []string{"own"}, empty: app.personal, want: "flatpak", says: alone},
			"a first start, more in one":       {personal: []string{"own"}, started: true, want: "package", says: both},
			"more in one, the other is newer":  {flatpak: []string{"one"}, personal: []string{"one", "two"}, newer: app.flatpak, want: "package", says: both},
			"as many, one newer":               {flatpak: []string{"one"}, personal: []string{"one"}, newer: app.personal, want: "package", says: both},
			"as many, as old":                  {flatpak: []string{"one"}, personal: []string{"one"}, want: "flatpak", says: both},
		} {
			if test.started && app.first == nil {
				continue // the catalogue reads no file of the first start of Godot
			}
			t.Run(app.id+", "+name, func(t *testing.T) {
				files := map[string]string{}
				for _, file := range test.flatpak {
					files[app.flatpak+app.folder+file+".x"] = "flatpak"
				}
				for _, file := range test.personal {
					files[app.personal+app.folder+file+".x"] = "package"
				}
				if test.started {
					for file, text := range app.first {
						files[file] = text
					}
				}
				home := homeOfLinux(t, files)
				if test.empty != "" {
					for _, folder := range []string{"text_editor_themes", "script_templates", "feature_profiles", "brushes", "patterns", "palettes/one"} {
						if err := os.MkdirAll(filepath.Join(home, test.empty, folder), 0o700); err != nil {
							t.Fatal(err)
						}
					}
				}
				if test.newer != "" {
					if err := os.Chtimes(filepath.Join(home, test.newer, app.folder, "one.x"), time.Now(), time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				_, warnings, save := captureFromSources(t, linuxSources{rpm: []string{app.id}, flatpak: []string{app.ref}}, home, CaptureFlags{})
				saved, _ := settingsInSave(t, save)
				for file, text := range saved {
					if strings.Contains(file, "/"+app.folder) && text != test.want {
						t.Errorf("%s is of the %s, want the %s", file, text, test.want)
					}
				}
				if len(saved) == 0 {
					t.Error("the save has no file")
				}
				used, beside := "the Flatpak", "the dnf package "+app.id
				if test.want == "package" {
					used, beside = beside, used
				}
				said := warnings["apps."+app.id]
				if len(said) != 1 || said[0].Code != WarningTwoCopiesInstalled || !strings.Contains(said[0].Message, app.name+test.says+used+". ") ||
					!strings.HasSuffix(said[0].Message, " If you use "+beside+", uninstall "+used+" and capture again.") ||
					strings.Contains(said[0].Message, "Those of "+beside+" stay") != (test.says == both) {
					t.Errorf("warnings %+v", said)
				}
			})
		}
	}
}

// missingIn gives the messages of the warning code without a module.
func missingIn(answer []CommandWarning, code string) (said []string) {
	for _, w := range answer {
		if w.Code == code && w.ModuleID == "" {
			said = append(said, w.Message)
		}
	}
	return said
}

// A module can name a place on Linux for some of its settings, or for none. The answer names these apps once.
func TestASaveOnLinuxNamesTheAppsOfWhichItHasNotAll(t *testing.T) {
	files := map[string]string{".config/bat/config": "--theme=x", ".emacs.d/init.el": "(x)", ".emacs.d/early-init.el": "(y)"}
	const next = " Endstate does not know where the missing ones are on Linux. Copy what you need of them yourself."
	for name, test := range map[string]struct {
		sources linuxSources
		home    map[string]string
		flags   CaptureFlags
		want    string
	}{
		"all":                     {sources: linuxSources{rpm: []string{"bat"}}, home: files},
		"a part":                  {sources: linuxSources{rpm: []string{"bat", "emacs"}}, home: files, want: "The save has only a part of the settings of these apps: Emacs."},
		"a part that is not here": {sources: linuxSources{rpm: []string{"emacs"}}, home: map[string]string{".config/bat/config": "x"}, want: "The save has no settings of these apps from this computer: Emacs."},
		"nothing":                 {sources: linuxSources{flatpak: []string{"org.blender.Blender", "io.beekeeperstudio.Studio"}}, want: "The save has no settings of these apps from this computer: Beekeeper Studio, Blender."},
		"both":                    {sources: linuxSources{rpm: []string{"emacs"}, flatpak: []string{"org.blender.Blender"}}, home: files, want: "The save has no settings of these apps from this computer: Blender. It has only a part of the settings of these apps: Emacs."},
		"preferences are all":     {sources: linuxSources{flatpak: []string{"com.obsproject.Studio"}}, home: map[string]string{".var/app/com.obsproject.Studio/config/obs-studio/user.ini": "[BasicWindow]\nSysTrayEnabled=true\n"}},
		"nothing to save":         {sources: linuxSources{flatpak: []string{"net.ankiweb.Anki"}}},
		"the app is left out":     {sources: linuxSources{flatpak: []string{"org.blender.Blender", "net.ankiweb.Anki"}}, flags: CaptureFlags{Exclude: "apps.blender"}},
		"another app is chosen":   {sources: linuxSources{rpm: []string{"bat"}, flatpak: []string{"org.blender.Blender"}}, home: files, flags: CaptureFlags{Only: "bat"}},
	} {
		t.Run(name, func(t *testing.T) {
			said := missingIn(answerFromSources(t, test.sources, homeOfLinux(t, test.home), test.flags).Warnings, WarningSettingsFilesInPart)
			if want := test.want + next; test.want == "" && len(said) != 0 || test.want != "" && (len(said) != 1 || strings.ReplaceAll(said[0], "GNU Emacs", "Emacs") != want) {
				t.Errorf("warnings %q, want %q", said, test.want)
			}
		})
	}
}

// Settings of an app that came without a package, such as by cargo or as an AppImage, are named.
func TestSettingsWithoutAKnownPackageAreNamed(t *testing.T) {
	home := map[string]string{
		".config/bat/config": "--theme=x", ".config/helix/config.toml": "theme = \"x\"", ".config/obs-studio/user.ini": "[BasicWindow]\nSysTrayEnabled=true\n",
		".config/alacritty/notes.txt": "no file of the module",
	}
	for name, test := range map[string]struct {
		rpm   []string
		flags CaptureFlags
		want  string
	}{
		"three apps":            {rpm: []string{"hello"}, want: "Endstate found settings of these apps: bat, Helix, OBS Studio. The save has no package of them that Endstate knows, so their settings are not in it."},
		"one has its package":   {rpm: []string{"hello", "bat"}, want: "Endstate found settings of these apps: Helix, OBS Studio. "},
		"they are left out":     {rpm: []string{"hello"}, flags: CaptureFlags{Exclude: "apps.helix,apps.obs-studio"}, want: "Endstate found settings of these apps: bat. "},
		"other apps are chosen": {rpm: []string{"hello", "bat"}, flags: CaptureFlags{Only: "bat"}},
	} {
		t.Run(name, func(t *testing.T) {
			said := missingIn(answerFromSources(t, linuxSources{rpm: test.rpm}, homeOfLinux(t, home), test.flags).Warnings, "setting_owner_unavailable")
			if test.want == "" && len(said) != 0 || test.want != "" && (len(said) != 1 || !strings.HasPrefix(said[0], test.want)) {
				t.Errorf("warnings %q, want %q", said, test.want)
			}
		})
	}
}

// Each module that carries settings on another system and installs its app on Linux is complete, or the
// answer names it: as a part, or as an app without settings. The files of each app that is there without a
// package are named too.
func TestEveryModuleIsCompleteOrNamed(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for id, m := range catalog {
		p := m.PlatformFor(modules.PlatformLinux)
		if p == nil || p.Install == nil || p.Install.Ref == "" {
			continue
		}
		// What the module declares, read from its text.
		files, placed, other, lacks, here := 0, []string{}, 0, 0, 0
		if m.Capture != nil {
			other = len(m.Capture.RegistryKeys) + len(m.Capture.RegistryValues)
			for _, file := range m.Capture.Files {
				if at := file.Across["linux"]; at != "" {
					if len(file.IncludeGlobs) > 0 {
						at += "/" + strings.ReplaceAll(file.IncludeGlobs[0], "*", "a")
					}
					placed = append(placed, at)
				} else if m.Secrets == nil || !slices.ContainsFunc(m.Secrets.Files, func(secret string) bool { // the file, or all of its folder
					folder, all := strings.CutSuffix(secret, "**")
					return secret == file.Source || all && strings.HasPrefix(file.Source, folder)
				}) {
					files++
				}
			}
		}
		if m.Config != nil {
			other += len(m.Config.Sets)
		}
		preference := ""
		for _, def := range m.PortableSettings {
			if target, ok := def.Targets["linux"]; ok {
				here++
				preference = max(preference, target.File)
			} else {
				lacks++
			}
		}
		if m.EffectiveSchemaVersion() == 3 {
			_, windows := m.Platforms["windows"]
			if linux := m.Platforms["linux"]; linux.Config == nil && linux.Capture == nil && windows && (m.Platforms["windows"].Config != nil || m.Platforms["windows"].Capture != nil) {
				other++
			} else {
				here++
			}
		}
		want := "complete"
		switch {
		case files+other+lacks == 0:
		case len(placed)+here == 0:
			want = "nothing"
		default:
			want = "part"
		}
		kinds[want]++

		home := homeOfLinux(t, nil)
		t.Setenv("HOME", home)
		for _, at := range append(placed, preference) {
			if at != "" {
				putFile(t, filepath.Join(home, strings.NewReplacer("${xdg.config}", ".config", "${xdg.data}", ".local/share", "~/", "").Replace(at)), "x")
			}
		}
		withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, fakeHostPackages{manager: distro.DNF})
		app := manifest.App{ID: strings.TrimPrefix(id, "apps."), Installed: true, Driver: p.Install.Driver, Refs: map[string]string{"linux": p.Install.Ref}}
		ask := func(apps ...manifest.App) []CommandWarning {
			request := captureConfigFinalizeRequest{Platform: modules.PlatformLinux, Apps: apps, Copies: &installedCopies{listing: discovery.SourceSucceeded, flatpaks: map[string]string{p.Install.Ref: "1"}}}
			_, _, warnings := copiedFiles(request, catalog, modules.FilterCatalogForPlatform(catalog, modules.PlatformLinux))
			return warnings
		}
		name := resolveModuleDisplayName(m)
		said := strings.Join(missingIn(ask(app), WarningSettingsFilesInPart), " ")
		nothing, part, _ := strings.Cut(strings.ReplaceAll(said, "The save has only a part", "It has only a part"), "It has only a part")
		got := "complete"
		if strings.Contains(part, name) {
			got = "part"
		} else if strings.Contains(nothing, name) {
			got = "nothing"
		}
		if got != want && !(want != "complete" && sharesItsApp(catalog, m)) {
			t.Errorf("%s: %s, want %s: %q", id, got, want, said)
		}
		if m.EffectiveSchemaVersion() != 3 && len(placed) > 0 {
			if said := missingIn(ask(), "setting_owner_unavailable"); len(said) != 1 || !strings.Contains(said[0], name) {
				t.Errorf("%s: its files without a package are not named: %q", id, said)
			}
		}
	}
	if kinds["complete"] == 0 || kinds["part"] == 0 || kinds["nothing"] == 0 {
		t.Errorf("the catalogue has not every kind: %v", kinds)
	}
}

// sharesItsApp reports another module for the same package that saves something on Linux.
func sharesItsApp(catalog map[string]*modules.Module, m *modules.Module) bool {
	for _, other := range catalog {
		if some, _ := other.SavesOn("linux"); some && other.ID != m.ID && slices.ContainsFunc(other.SourceIdentities(), func(identity string) bool { return slices.Contains(m.SourceIdentities(), identity) }) {
			return true
		}
	}
	return false
}
