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
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestGeanyPreferencesCrossInBothDirections(t *testing.T) {
	catalog := shippedCatalog(t)
	m := catalog["apps.geany"]
	if m == nil {
		t.Fatal("Geany is missing from the catalog")
	}
	if !m.PortableSettingsRequireAppClosed ||
		!slices.Equal(m.ProcessNames("windows"), []string{"geany.exe"}) ||
		!slices.Equal(m.ProcessNames("linux"), []string{"geany", "geany-bin"}) {
		t.Fatal("both the native editor and the Flatpak must be closed before writing")
	}

	type installation struct {
		os, path string
		app      manifest.App
	}
	windows := installation{"windows", "AppData/Roaming/geany/geany.conf",
		manifest.App{ID: "editor", Installed: true, Driver: "winget", Refs: map[string]string{"windows": "Geany.Geany"}}}
	flatpak := installation{"linux", ".var/app/org.geany.Geany/config/geany/geany.conf",
		manifest.App{ID: "editor", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.geany.Geany"}}}
	native := installation{"linux", configFolder("configuration") + "/geany/geany.conf",
		manifest.App{ID: "editor", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.geany.Geany"},
			Copy: manifest.InstalledCopy{Package: modules.InventoryIdentity("apt", "geany")}}}

	const preferences = "[geany]\nshow_linenumber_margin=false\nshow_white_space=true\nshow_indent_guide=true\n" +
		"line_wrapping=true\nuse_folding=false\nindent_type=2\nindent_mode=3\npref_editor_tab_width=6\n"
	const private = "default_open_path=source-only\ngeometry=source-only\npref_template_mail=source-only\n" +
		"custom_commands=source-only\n[files]\nrecent_files=source-only\n[plugins]\nlogin=source-only\n"
	const existing = "[geany]\nline_wrapping=false\ngeometry=target-only\n"
	want := map[string]string{
		"view.lineNumbers": "false", "view.whitespace": "true", "view.indentGuides": "true",
		"editor.wrap": "true", "editor.folding": "false", "editor.indentType": "2",
		"editor.autoIndent": "3", "editor.indentWidth": "6",
	}
	capture := func(t *testing.T, home string, machine installation) []manifest.PortableSetting {
		values, issues := catalog.Capture(home, machine.os, []manifest.App{machine.app}, nil)
		got := make(map[string]string)
		for _, v := range values {
			got[v.ID] = string(v.Value)
		}
		if len(issues) != 0 || len(values) != len(want) || !maps.Equal(got, want) {
			t.Fatalf("capture from %s: %v, issues %+v", machine.path, got, issues)
		}
		return values
	}

	for _, pair := range []struct {
		name     string
		from, to installation
	}{
		{"Windows to Flatpak", windows, flatpak},
		{"Windows to native Linux", windows, native},
		{"Flatpak to Windows", flatpak, windows},
		{"native Linux to Windows", native, windows},
	} {
		t.Run(pair.name, func(t *testing.T) {
			source, target := t.TempDir(), t.TempDir()
			xdgHome := target
			if pair.from.os == "linux" {
				xdgHome = source
			}
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(xdgHome, configFolder("configuration")))
			putSettings(t, source, pair.from.path, preferences+private)
			putSettings(t, target, pair.to.path, existing)

			values := capture(t, source, pair.from)
			for _, row := range catalog.InspectAll(target, pair.to.os, []manifest.App{pair.to.app}, values) {
				if row.Change == nil {
					t.Fatalf("no change for %+v", row.Result)
				}
				if err := catalog.Execute(target, pair.to.os, *row.Change, false, false); err != nil {
					t.Fatal(err)
				}
			}
			capture(t, target, pair.to)
			data, err := os.ReadFile(filepath.Join(target, pair.to.path))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "source-only") || !strings.Contains(string(data), "geometry=target-only\n") {
				t.Fatalf("target local settings changed: %s", data)
			}
		})
	}
}
