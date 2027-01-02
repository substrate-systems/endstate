// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"slices"
	"strings"
	"testing"
)

// acrossBody is a module whose settings file and folder cross to Linux. Each test
// changes one text in it.
const acrossBody = `{
  "id": "apps.sample", "displayName": "Sample",
  "matches": { "winget": ["Example.Sample"], "exe": ["sample.exe"] },
  "restore": [
    { "type": "copy", "source": "./payload/apps/sample/options.json", "target": "%APPDATA%\\Sample\\options.json" },
    { "type": "merge-json", "source": "./payload/apps/sample/keys.json", "target": "%APPDATA%\\Sample\\keys.json" },
    { "type": "copy", "source": "./payload/apps/sample/themes", "target": "%APPDATA%\\Sample\\themes" }
  ],
  "capture": {
    "files": [
      { "source": "%APPDATA%\\Sample\\options.json", "dest": "apps/sample/options.json", "across": { "linux": "~/.var/app/org.example.Sample/config/sample/options.json" } },
      { "source": "%APPDATA%\\Sample\\keys.json", "dest": "apps/sample/keys.json" },
      { "source": "%APPDATA%\\Sample\\themes", "dest": "apps/sample/themes", "across": { "linux": "~/.var/app/org.example.Sample/data/sample/themes" } }
    ],
    "registryValues": [ { "key": "HKCU\\Software\\Sample", "valueName": "Colour" } ]
  },
  "secrets": { "files": ["%APPDATA%\\Sample\\login.json"] },
  "portableSettings": {
    "tray": { "type": "boolean", "targets": {
      "windows": { "format": "jsonc", "file": "AppData/Roaming/Sample/options.json", "key": "tray" },
      "linux": { "format": "jsonc", "file": ".var/app/org.example.Sample/config/sample/options.json", "key": "tray" }
    } }
  },
  "platforms": { "linux": { "class": "exact", "install": { "ref": "org.example.Sample", "driver": "flatpak" } } }
}`

func loadSample(t *testing.T, body string) (*Module, []CatalogDiagnostic) {
	t.Helper()
	catalog, problems, err := GetCatalogWithDiagnostics(writeTierModules(t, map[string]string{"sample": body}))
	if err != nil {
		t.Fatal(err)
	}
	return catalog["apps.sample"], problems
}

func TestCrossingFilesNameTheirSavedFileAndBothPlaces(t *testing.T) {
	m, problems := loadSample(t, acrossBody)
	if m == nil {
		t.Fatalf("module refused: %v", problems)
	}
	got := m.Crossings(PlatformLinux)
	if len(got) != 2 || got[0].Name != "options.json" || got[1].Name != "themes" {
		t.Fatalf("crossings = %+v, want options.json and themes in the order of the module", got)
	}
	if got[0].Restore.Target != `%APPDATA%\Sample\options.json` || got[0].Place != "~/.var/app/org.example.Sample/config/sample/options.json" {
		t.Errorf("crossing = %+v", got[0])
	}
	if others := m.Crossings(PlatformDarwin); others != nil {
		t.Errorf("a system without a place has %+v", others)
	}
}

// The place is one that the installed app reads, so without an install nothing is proven.
func TestAcrossNeedsAnInstall(t *testing.T) {
	preferences := acrossBody[strings.Index(acrossBody, `"portableSettings"`):strings.Index(acrossBody, `"platforms"`)]
	body := strings.NewReplacer(preferences, "", "~/.var/app/org.example.Sample/config", "${xdg.config}", "~/.var/app/org.example.Sample/data", "${xdg.data}").Replace(acrossBody)
	const flatpak = `, "install": { "ref": "org.example.Sample", "driver": "flatpak" }`
	if m, problems := loadSample(t, strings.Replace(body, flatpak, `, "install": { "ref": "sample" }`, 1)); m == nil {
		t.Fatalf("a module with an install: %v", problems)
	}
	for name, platforms := range map[string]string{"no install": `"platforms": { "linux": { "class": "unsupported" } }`, "no platform": `"platforms": {}`} {
		m, problems := loadSample(t, body[:strings.Index(body, `"platforms"`)]+platforms+"\n}")
		if m != nil || !slices.ContainsFunc(problems, func(p CatalogDiagnostic) bool {
			return p.Code == DiagnosticInvalidAcross && strings.Contains(p.Message, "platforms.linux.install")
		}) {
			t.Errorf("%s: module %v, problems %v", name, m, problems)
		}
	}
}

func TestAcrossIsRefusedWithoutAProvenPair(t *testing.T) {
	const flatpak = "~/.var/app/org.example.Sample/"
	for name, change := range map[string][2]string{
		"another system":            {`"across": { "linux": "` + flatpak + `config/sample/options.json" }`, `"across": { "darwin": "~/Library/Sample/options.json" }`},
		"no place":                  {flatpak + "config/sample/options.json\" } }", "\" } }"},
		"parent folder":             {flatpak + "config/sample/options.json\" } }", flatpak + "config/../../org.example.Other/x\" } }"},
		"absolute":                  {flatpak + "config/sample/options.json\" } }", "/etc/sample/options.json\" } }"},
		"the home folder itself":    {flatpak + "config/sample/options.json\" } }", "~/\" } }"},
		"a pattern":                 {flatpak + "data/sample/themes", flatpak + "data/*/themes"},
		"a Windows path":            {flatpak + "data/sample/themes", `%APPDATA%\\Sample\\themes`},
		"another app":               {flatpak + "data/sample/themes", "~/.var/app/org.example.Other/data/sample/themes"},
		"a name that begins alike":  {flatpak + "data/sample/themes", "~/.var/app/org.example.Sample2/data/sample/themes"},
		"the cache of the Flatpak":  {flatpak + "data/sample/themes", flatpak + "cache/themes"},
		"the folder of the Flatpak": {flatpak + "data/sample/themes", flatpak + "config"},
		"XDG beside a Flatpak":      {flatpak + "data/sample/themes", "${xdg.data}/sample/themes"},
		"Flatpak place, Nix app":    {`"ref": "org.example.Sample", "driver": "flatpak"`, `"ref": "sample"`},
		"two restore entries": {`"restore": [`, `"restore": [
			{ "type": "copy", "source": "./payload/apps/sample/themes", "target": "%APPDATA%\\Sample\\more" },`},
		"no restore entry":      {`"source": "./payload/apps/sample/themes"`, `"source": "./payload/apps/sample/other"`},
		"only a registry entry": {`"type": "copy", "source": "./payload/apps/sample/themes"`, `"type": "registry-import", "source": "./payload/apps/sample/themes"`},
		"a login":               {`login.json`, `themes`},
		"a pattern of logins":   {`login.json`, `them*`},
		"below a folder of logins": {`"files": ["%APPDATA%\\Sample\\login.json"]`,
			`"files": ["%APPDATA%\\Sample"]`},
		"a preference with another place": {`"file": ".var/app/org.example.Sample/config/sample/options.json"`,
			`"file": ".var/app/org.example.Sample/config/sample/else.json"`},
		"a preference in a crossing folder": {`"file": "AppData/Roaming/Sample/options.json"`,
			`"file": "AppData/Roaming/Sample/themes/a.json"`},
		"beside a Linux entry": {`"driver": "flatpak" }`, `"driver": "flatpak" }, "restore": [
			{ "type": "copy", "source": "./payload/apps/sample/themes", "target": "` + flatpak + `data/sample/themes" }]`},
		"on a registry value": {`"valueName": "Colour"`, `"valueName": "Colour", "across": { "linux": "~/.sample" }`},
		"on a registry key": {`"registryValues"`,
			`"registryKeys": [ { "key": "HKCU\\Software\\Sample", "dest": "apps/sample/a.reg", "across": { "linux": "~/.sample" } } ], "registryValues"`},
		"version 2": {`"id": "apps.sample"`, `"moduleSchemaVersion": 2, "id": "apps.sample"`},
		"inside a platform": {`"class": "exact",`, `"class": "exact", "capture": { "files": [
			{ "source": "~/.sample", "dest": "apps/sample/x", "across": { "linux": "~/.sample" } }] },`},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(acrossBody, change[0], change[1], 1)
			if body == acrossBody {
				t.Fatal("the change is not in the module")
			}
			m, problems := loadSample(t, body)
			if m != nil {
				t.Fatalf("accepted, with %+v", m.Crossings(PlatformLinux))
			}
			if !slices.ContainsFunc(problems, func(p CatalogDiagnostic) bool { return p.Code == DiagnosticInvalidAcross }) {
				t.Fatalf("refused for another reason: %v", problems)
			}
		})
	}
}

// Without a process name a run cannot see that the app runs, and the app would write its
// own values over the file. A module without preferences had no such check.
func TestAcrossNeedsAProcessNameWhereTheAppHasToBeClosed(t *testing.T) {
	preferences := acrossBody[strings.Index(acrossBody, `"portableSettings"`):strings.Index(acrossBody, `"platforms"`)]
	body := strings.Replace(acrossBody, preferences, `"portableSettingsRequireAppClosed": true, `, 1)
	if m, problems := loadSample(t, body); m != nil || len(problems) != 1 || problems[0].Code != DiagnosticInvalidAcross {
		t.Fatalf("a module without a Linux process name: module %v, problems %v", m, problems)
	}
	body = strings.Replace(body, `"class": "exact",`, `"class": "exact", "matches": { "exe": ["sample"] },`, 1)
	if m, problems := loadSample(t, body); m == nil {
		t.Fatalf("a module with both process names: %v", problems)
	}
	if m, problems := loadSample(t, strings.Replace(body, `"exe": ["sample.exe"]`, `"exe": []`, 1)); m != nil {
		t.Fatalf("a module without a Windows process name was accepted: %v", problems)
	}
}

// A file and its preferences are at the same place only when both follow XDG_CONFIG_HOME, or
// none of them does.
func TestAFileAndItsPreferencesNameTheSamePlace(t *testing.T) {
	for _, c := range []struct {
		place, file string
		same        bool
	}{
		{"${xdg.config}/sample/options.json", ".config/sample/options.json", true},
		{"${xdg.config}/sample", ".config/sample/options.json", true},
		{"~/.config/sample/options.json", "~/.config/sample/options.json", true},
		{"~/.config/sample/options.json", ".config/sample/options.json", false},
		{"${xdg.config}/sample/options.json", "~/.config/sample/options.json", false},
		{"~/.sample/options.json", ".sample/options.json", true},
	} {
		source := `%APPDATA%\Sample\options.json`
		if !strings.HasSuffix(c.place, ".json") {
			source = `%APPDATA%\Sample`
		}
		m := &Module{PortableSettings: map[string]PortableSettingDef{"theme": {Targets: map[string]SettingTarget{
			PlatformWindows: {File: "AppData/Roaming/Sample/options.json"}, PlatformLinux: {File: c.file}}}}}
		if elsewhere := m.preferenceElsewhere(source, c.place); (elsewhere == "") != c.same {
			t.Errorf("%s and %s: elsewhere %q, want the same place %v", c.place, c.file, elsewhere, c.same)
		}
	}
}

// literalPlaces are the modules whose place on Linux does not follow XDG_CONFIG_HOME or
// XDG_DATA_HOME, each with the reason.
var literalPlaces = map[string]string{
	"apps.joplin":   "Joplin always reads .config/joplin-desktop in the home folder, on every system",
	"apps.openscad": "OpenSCAD always reads its libraries from .local/share/OpenSCAD in the home folder",
	"apps.starship": "Starship always reads .config/starship.toml in the home folder, on every system",
	"apps.zellij":   "Zellij looks into .config/zellij in the home folder before every other place",
}

func TestOnlyNamedModulesIgnoreTheFoldersOfXDG(t *testing.T) {
	catalog, _, err := GetCatalogWithDiagnostics("../../..")
	if err != nil || len(catalog) == 0 {
		t.Fatalf("catalogue: %d modules, %v", len(catalog), err)
	}
	used := map[string]bool{}
	for id, m := range catalog {
		for setting, def := range m.PortableSettings {
			file := def.Targets[PlatformLinux].File
			_, fixed := def.Targets[PlatformLinux].FixedBelowHome()
			if follows := strings.HasPrefix(file, ".config/"); follows && literalPlaces[id] != "" || fixed && literalPlaces[id] == "" {
				t.Errorf("%s: the preference %s is in %s, and the list says %q", id, setting, file, literalPlaces[id])
			}
		}
		for _, crossing := range m.Crossings(PlatformLinux) {
			if strings.HasPrefix(crossing.Place, "~/.config/") || strings.HasPrefix(crossing.Place, "~/.local/share/") {
				if used[id] = true; literalPlaces[id] == "" {
					t.Errorf("%s: write %s with ${xdg.config} or ${xdg.data}, or name here why the app does not follow XDG", id, crossing.Place)
				}
			}
		}
	}
	for id := range literalPlaces {
		if !used[id] {
			t.Errorf("%s has no such place", id)
		}
	}
}

// A file crosses in both directions between Windows and a system that it has a place on.
func TestFilesCrossBothWays(t *testing.T) {
	module := &Module{Capture: &CaptureDef{Files: []CaptureFile{{Source: `%APPDATA%\Paint\keys.ini`, Dest: "apps/paint/keys.ini", Across: map[string]string{PlatformLinux: "${xdg.config}/paint/keys.ini"}}}},
		Restore: []RestoreDef{{Type: "copy", Source: "./payload/apps/paint/keys.ini", Target: `%APPDATA%\Paint\keys.ini`}}}
	for _, way := range []struct {
		from, to, source, target string
	}{
		{from: PlatformWindows, to: PlatformLinux, source: `%APPDATA%\Paint\keys.ini`, target: "${xdg.config}/paint/keys.ini"},
		{from: PlatformLinux, to: PlatformWindows, source: "${xdg.config}/paint/keys.ini", target: `%APPDATA%\Paint\keys.ini`},
		{from: PlatformLinux, to: PlatformLinux, source: "${xdg.config}/paint/keys.ini", target: "${xdg.config}/paint/keys.ini"}, // one way for a file, whatever system the save is from
		{from: PlatformWindows, to: PlatformWindows},
		{from: PlatformDarwin, to: PlatformLinux}, {from: PlatformLinux, to: PlatformDarwin}, {from: PlatformWindows, to: PlatformDarwin},
	} {
		found := module.CrossingsBetween(way.from, way.to)
		if way.source == "" {
			if len(found) != 0 {
				t.Errorf("from %s to %s: %+v", way.from, way.to, found)
			}
		} else if len(found) != 1 || found[0].On(way.from).Target != way.source || found[0].On(way.to).Target != way.target {
			t.Errorf("from %s to %s: %+v", way.from, way.to, found)
		}
	}
}
