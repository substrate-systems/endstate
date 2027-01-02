// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// An answer names an app by its packages on Linux, also by one that no module declares. A run does not use them.
func TestAnAppIsKnownByAPackageThatItsModuleDoesNotInstall(t *testing.T) {
	catalog, diagnostics, err := GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("%v, %+v", err, diagnostics)
	}
	flatpak := func(ref string) manifest.App {
		return manifest.App{Driver: "flatpak", Refs: map[string]string{"linux": ref}}
	}
	for name, test := range map[string]struct {
		module           string
		app              manifest.App
		isProgram, names bool
	}{
		"an alternative with the name of the app": {"claws-mail", flatpak("org.claws_mail.Claws-Mail"), true, false},
		"the package catalogue, as a Flatpak":     {"wezterm", flatpak("org.wezfurlong.wezterm"), true, false},
		"the package catalogue, in Nix":           {"wezterm", manifest.App{Refs: map[string]string{"linux": "wezterm"}}, true, false},
		"what the module installs":                {"blender", flatpak("org.blender.Blender"), true, true},
		"an alternative with another name":        {"handbrake", flatpak("org.example.Converter"), false, false},
		"another program of the same name":        {"dolphin-emulator", flatpak("org.kde.dolphin"), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := catalog["apps."+test.module]
			if m == nil {
				t.Fatalf("no module %s", test.module)
			}
			if is, names := m.IsProgram(test.app, "linux"), m.Names(test.app, "linux"); is != test.isProgram || names != test.names {
				t.Errorf("IsProgram %v, Names %v, want %v and %v", is, names, test.isProgram, test.names)
			}
		})
	}
}

// Without the alternatives each module still loads, and a person reads that answers can lack an app.
func TestAlternativesThatCannotBeReadAreReported(t *testing.T) {
	write := func(root, name, content string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const alternatives = `{"version": 1, "leftBehind": [], "alternatives": [
		{"id": "demo", "name": "Demo", "platform": "linux", "from": ["winget:Demo.Demo"], "note": "Fixture.", "install": {"driver": "flatpak", "ref": "org.example.Demo"}},
		{"id": "sketch", "name": "Sketch", "platform": "linux", "from": ["winget:Demo.Demo"], "note": "Fixture.", "install": {"driver": "flatpak", "ref": "org.example.Sketch"}}]}`
	for name, test := range map[string]struct {
		text     string
		problems int
		known    bool
	}{"no file": {}, "a file": {text: alternatives, known: true}, "no JSON": {text: "{", problems: 1}} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(root, "modules/apps/demo/module.jsonc", `{"id": "apps.demo", "displayName": "Demo", "sensitivity": "low", "matches": {"winget": ["Demo.Demo"]}}`)
			if test.text != "" {
				write(root, "catalog/alternatives.json", test.text)
			}
			catalog, diagnostics, err := GetCatalogWithDiagnostics(root)
			if err != nil || catalog["apps.demo"] == nil {
				t.Fatalf("%v, %+v", err, catalog)
			}
			if len(diagnostics) != test.problems || test.problems > 0 && !strings.Contains(diagnostics[0].Message, "alternatives.json") {
				t.Errorf("diagnostics %+v", diagnostics)
			}
			demo := func(ref string) bool {
				return catalog["apps.demo"].IsProgram(manifest.App{Driver: "flatpak", Refs: map[string]string{"linux": ref}}, "linux")
			}
			if demo("org.example.Demo") != test.known || demo("org.example.Sketch") {
				t.Errorf("packages %v", catalog["apps.demo"].ProgramIdentities())
			}
		})
	}
}
