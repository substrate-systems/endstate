// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestKatePreferencesCrossBetweenWindowsAndLinux(t *testing.T) {
	catalog := shippedCatalog(t)
	type installation struct {
		platform string
		file     string
		apps     []manifest.App
	}
	windows := installation{"windows", "AppData/Local/katerc", []manifest.App{
		{ID: "editor", Installed: true, Refs: map[string]string{"windows": "KDE.Kate"}},
	}}
	flatpak := installation{"linux", ".var/app/org.kde.kate/config/katerc", []manifest.App{
		{ID: "editor", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.kde.kate"}},
	}}
	distribution := installation{"linux", configFolder("custom-config") + "/katerc", []manifest.App{
		{ID: "editor", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.kde.kate"},
			Copy: manifest.InstalledCopy{Package: "pacman:kate"}},
	}}
	const preferences = "[KTextEditor Document]\nTab Width=3\nIndentation Width=6\nReplaceTabsDyn=false\nAuto Detect Indent=false\n" +
		"\n[KTextEditor View]\nAuto Brackets=false\nLine Numbers=false\nDynamic Word Wrap=false\nScroll Bar MiniMap=false\n" +
		"\n[KTextEditor Renderer]\nShow Indentation Lines=true\nAuto Color Theme Selection=false\nColor Theme=Dracula\n"
	const machineState = "\n[MainWindow]\nSize=800,600\n\n[Recent Files]\nFile1=/source-only/draft.txt\n" +
		"\n[KTextEditor::Search]\nSearch History=source-only\n\n[General]\nKate PATH=/source-only/tools\n" +
		"\n[Plugin][Account]\nToken=source-only\n"
	want := map[string]string{
		"document.tabWidth": "3", "document.indentationWidth": "6",
		"document.replaceTabs": "false", "document.autoDetectIndent": "false",
		"view.autoBrackets": "false", "view.lineNumbers": "false",
		"view.dynamicWordWrap": "false", "view.minimap": "false",
		"appearance.indentationGuides": "true", "appearance.autoColorTheme": "false",
		"appearance.colorTheme": `"Dracula"`,
	}
	for _, tc := range []struct {
		name     string
		from, to installation
	}{
		{"Windows to Flatpak", windows, flatpak},
		{"Windows to distribution", windows, distribution},
		{"Flatpak to Windows", flatpak, windows},
		{"distribution to Windows", distribution, windows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldHome, newHome := t.TempDir(), t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(oldHome, configFolder("custom-config")))
			input := preferences + machineState
			if tc.from.platform == "windows" {
				input = strings.ReplaceAll(input, "\n", "\r\n")
			}
			putSettings(t, oldHome, tc.from.file, input)
			values, issues := catalog.Capture(oldHome, tc.from.platform, tc.from.apps, nil)
			got := make(map[string]string)
			for _, value := range values {
				got[value.ID] = string(value.Value)
			}
			if len(issues) != 0 || !maps.Equal(got, want) {
				t.Fatalf("captured %v, issues %+v", got, issues)
			}

			t.Setenv("XDG_CONFIG_HOME", filepath.Join(newHome, configFolder("custom-config")))
			const existing = "[KTextEditor View]\nLine Numbers=true\n\n[MainWindow]\nSize=700,500\n"
			putSettings(t, newHome, tc.to.file, existing)
			var changes []Change
			for _, obs := range catalog.InspectAll(newHome, tc.to.platform, tc.to.apps, values) {
				if obs.Change == nil {
					t.Fatalf("no change for %+v", obs.Result)
				}
				changes = append(changes, *obs.Change)
			}
			for _, change := range changes {
				if err := catalog.Execute(newHome, tc.to.platform, change, false, false); err != nil {
					t.Fatal(err)
				}
			}

			path := filepath.Join(newHome, tc.to.file)
			applied, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(applied), "source-only") || !strings.Contains(string(applied), "[MainWindow]\nSize=700,500\n") {
				t.Fatalf("machine state changed: %q", applied)
			}
			for _, obs := range catalog.InspectAll(newHome, tc.to.platform, tc.to.apps, values) {
				if obs.Status != "present" {
					t.Fatalf("after apply: %+v", obs.Result)
				}
			}
			for i := len(changes) - 1; i >= 0; i-- {
				if err := catalog.Execute(newHome, tc.to.platform, changes[i], true, false); err != nil {
					t.Fatal(err)
				}
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != existing {
				t.Fatalf("undo left %q (%v)", data, err)
			}
		})
	}
}
