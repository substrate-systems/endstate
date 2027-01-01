// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
)

func TestQOwnNotesPreferencesCrossSystems(t *testing.T) {
	const (
		module = "apps.qownnotes"
		root   = `HKCU\Software\PBE\QOwnNotes`
		ref    = "org.qownnotes.QOwnNotes"
		conf   = "PBE/QOwnNotes.conf"
	)
	catalog := shippedCatalog(t)
	m := catalog[module]
	if m == nil || !m.PortableSettingsRequireAppClosed ||
		!slices.Equal(m.ProcessNames("windows"), []string{"QOwnNotes.exe"}) ||
		!slices.Equal(m.ProcessNames("linux"), []string{"QOwnNotes"}) {
		t.Fatal("QOwnNotes must be closed while its preferences are written")
	}
	if len(m.Capture.Files) != 0 || len(m.Capture.RegistryKeys) != 0 || len(m.Restore) != 0 {
		t.Fatal("QOwnNotes settings must transfer as individual preferences")
	}

	windows := []manifest.App{{ID: "notes", Installed: true, Refs: map[string]string{"windows": "pbek.QOwnNotes"}}}
	want := map[string]string{
		"appearance.darkMode": "true", "appearance.darkModeColors": "true",
		"editor.markdownHighlighting": "false", "editor.autoBracketClosing": "false",
		"editor.autoBracketRemoval": "false", "editor.showLineNumbers": "true",
		"editor.highlightCurrentLine": "false", "editor.useTabIndent": "true",
		"editor.indentSize": "3",
	}
	if len(m.PortableSettings) != len(want) {
		t.Fatalf("QOwnNotes lists %d preferences, want %d", len(m.PortableSettings), len(want))
	}

	windowsKeys := map[string]string{
		"appearance.darkMode": "darkMode", "appearance.darkModeColors": "darkModeColors",
		"editor.markdownHighlighting": "markdownHighlightingEnabled", "editor.autoBracketClosing": `Editor\autoBracketClosing`,
		"editor.autoBracketRemoval": `Editor\autoBracketRemoval`, "editor.showLineNumbers": `Editor\showLineNumbers`,
		"editor.highlightCurrentLine": `Editor\highlightCurrentLine`, "editor.useTabIndent": `Editor\useTabIndent`,
		"editor.indentSize": `Editor\indentSize`,
	}
	registry := map[[2]string]registryvalue.Value{
		{root + `\ownCloud`, "todoCalendarCalDAVPassword"}: {Type: "REG_SZ", Data: "source-only"},
		{root + `\MainWindow`, "geometry"}:                 {Type: "REG_BINARY", Data: "source-only"},
		{root, "externalEditorPath"}:                       {Type: "REG_SZ", Data: "X:/source-only"},
	}
	for id, key := range windowsKeys {
		subkey, name := root, key
		kind := "REG_SZ"
		if parent, leaf, found := strings.Cut(key, `\`); found {
			subkey, name = root+`\`+parent, leaf
		}
		if id == "editor.indentSize" {
			kind = "REG_DWORD"
		}
		registry[[2]string{subkey, name}] = registryvalue.Value{Type: kind, Data: want[id]}
		windowsKeys[id] = name
		target := m.PortableSettings[id].Targets["windows"]
		if target.RegistryKey != subkey || target.Key != name {
			t.Fatalf("%s targets %s %s, want %s %s", id, target.RegistryKey, target.Key, subkey, name)
		}
	}
	saved := readRegistry
	t.Cleanup(func() { readRegistry = saved })

	const own = "[General]\nexternalEditorPath=/destination-only\n\n[MainWindow]\ngeometry=destination-only\n\n[ownCloud]\ntodoCalendarCalDAVPassword=destination-only\n"
	const edited = `[General]
darkMode=true
darkModeColors=true
externalEditorPath=/source-only
markdownHighlightingEnabled=false

[Editor]
autoBracketClosing=false
autoBracketRemoval=false
highlightCurrentLine=false
indentSize=3
showLineNumbers=true
useTabIndent=true

[MainWindow]
geometry=source-only

[ownCloud]
todoCalendarCalDAVPassword=source-only
`
	for _, copy := range []struct{ name, file, pkg string }{
		{"Flatpak", ".var/app/" + ref + "/config/" + conf, ""},
		{"Fedora", configFolder("custom-config") + "/" + conf, "dnf:qownnotes"},
	} {
		linux := []manifest.App{{ID: "notes", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": ref},
			Copy: manifest.InstalledCopy{Package: copy.pkg}}}
		capture := func(t *testing.T, home, platform string, apps []manifest.App) []manifest.PortableSetting {
			t.Helper()
			values, issues := catalog.Capture(home, platform, apps, nil)
			got := map[string]string{}
			for _, value := range values {
				got[value.ID] = string(value.Value)
			}
			if len(issues) != 0 || len(values) != len(want) || !maps.Equal(got, want) {
				t.Fatalf("captured %v, issues %+v", got, issues)
			}
			return values
		}
		t.Run("Windows to "+copy.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, configFolder("custom-config")))
			readRegistry = func(key, name string) (registryvalue.Value, bool, bool, error) {
				value, ok := registry[[2]string{key, name}]
				return value, ok, true, nil
			}
			values := capture(t, home, "windows", windows)
			putSettings(t, home, copy.file, own)
			changes := applyAll(t, catalog, home, linux, values)
			capture(t, home, "linux", linux)
			path := filepath.Join(home, copy.file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(own, "\n") {
				if line != "" && !strings.Contains("\n"+string(data), "\n"+line+"\n") {
					t.Errorf("existing line %q was lost: %s", line, data)
				}
			}
			if strings.Contains(string(data), "source-only") || strings.Count(string(data), "=") != len(want)+3 {
				t.Fatalf("wrote extra values: %s", data)
			}
			undoAll(t, catalog, home, changes)
			if data, err := os.ReadFile(path); err != nil || string(data) != own {
				t.Fatalf("undo left %q (%v), want %q", data, err, own)
			}
		})
		t.Run(copy.name+" to Windows", func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, configFolder("custom-config")))
			putSettings(t, home, copy.file, edited)
			values := capture(t, home, "linux", linux)
			readRegistry = func(key, name string) (registryvalue.Value, bool, bool, error) {
				if name == "indentSize" {
					return registryvalue.Value{Type: "REG_DWORD", Data: "4"}, true, true, nil
				}
				return registryvalue.Value{}, false, true, nil
			}
			for _, obs := range catalog.InspectAll(home, "windows", windows, values) {
				change := obs.Change
				if obs.Status != "drift" || change == nil {
					t.Fatalf("no Windows change for %+v", obs.Result)
				}
				dest, err := catalog.Destination(home, "windows", *change)
				target := m.PortableSettings[obs.ID].Targets["windows"]
				if err != nil || dest != (Destination{RegistryKey: target.RegistryKey, RegistryValue: windowsKeys[obs.ID]}) {
					t.Fatalf("%s targets %+v (%v)", obs.ID, dest, err)
				}
				if err := catalog.Execute(home, "windows", *change, false, true); err != nil {
					t.Fatalf("%s: preview Windows write: %v", obs.ID, err)
				}
			}
		})
	}
}
