// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestTeXstudioTransfersOnlyListedPreferences(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	catalog := shippedCatalog(t)

	type location struct {
		platform, file string
		app            manifest.App
	}
	windows := location{"windows", "AppData/Roaming/texstudio/texstudio.ini",
		manifest.App{ID: "app", Installed: true, Refs: map[string]string{"windows": "TeXstudio.TeXstudio"}}}
	flatpak := location{"linux", ".var/app/org.texstudio.TeXstudio/config/texstudio/texstudio.ini",
		manifest.App{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.texstudio.TeXstudio"}}}
	native := location{"linux", ".config/texstudio/texstudio.ini", flatpak.app}
	native.app.Copy.Package = "apt:texstudio"

	// QSettings escapes spaces in keys and writes nested groups with backslashes.
	const sourceINI = `[texmaker]
AIchat\APIKEY=source-only
Editor\Auto%20Indent=false
Editor\Folding=false
Editor\Indent%20with%20Spaces=true
Editor\Parentheses%20Completion=false
Editor\Show%20Whitespace=true
Editor\TabStop=6
Files\Recent%20Files=source-only.tex
GUI\Style=2
GUI\Texmaker%20Palette=true
Geometries\MainwindowWidth=712
Interface\Language=de
Tools\Commands\pdflatex=Z:/fixture/bin/pdflatex
`
	want := map[string]string{
		`Editor\Auto%20Indent`:            `false`,
		`Editor\Folding`:                  `false`,
		`Editor\Indent%20with%20Spaces`:   `true`,
		`Editor\Parentheses%20Completion`: `false`,
		`Editor\Show%20Whitespace`:        `true`,
		`Editor\TabStop`:                  `6`,
		`GUI\Texmaker%20Palette`:          `true`,
		`GUI\Style`:                       `2`,
		`Interface\Language`:              `"de"`,
	}
	const local = `AIchat\APIKEY=destination-only
Files\Recent%20Files=destination-only.tex
Geometries\MainwindowWidth=416
`
	for _, tc := range []struct {
		name     string
		from, to location
	}{
		{"Windows to Flatpak", windows, flatpak},
		{"Windows to native Linux", windows, native},
		{"Flatpak to Windows", flatpak, windows},
		{"native Linux to Windows", native, windows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, dest := t.TempDir(), t.TempDir()
			putSettings(t, source, tc.from.file, sourceINI)
			putSettings(t, dest, tc.to.file, "[texmaker]\n"+local)
			values, issues := catalog.Capture(source, tc.from.platform, []manifest.App{tc.from.app}, nil)
			got := map[string]string{}
			for _, value := range values {
				if value.ModuleID != "apps.texstudio" || value.AppID != "app" || value.SourceOS != tc.from.platform {
					t.Fatalf("unexpected preference %+v", value)
				}
				target := catalog[value.ModuleID].PortableSettings[value.ID].Targets[tc.from.platform]
				got[target.Key] = string(value.Value)
			}
			if len(issues) != 0 || len(values) != len(want) || !maps.Equal(got, want) {
				t.Fatalf("captured %v, issues %+v; want %v", got, issues, want)
			}

			observations := catalog.InspectAll(dest, tc.to.platform, []manifest.App{tc.to.app}, values)
			if len(observations) != len(want) {
				t.Fatalf("got %d observations, want %d", len(observations), len(want))
			}
			for _, obs := range observations {
				if obs.Change == nil {
					t.Fatalf("no change for %+v", obs.Result)
				}
				if err := catalog.Execute(dest, tc.to.platform, *obs.Change, false, false); err != nil {
					t.Fatal(err)
				}
			}
			data, err := os.ReadFile(filepath.Join(dest, tc.to.file))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(data, []byte(local)) || bytes.Count(data, []byte("=")) != len(want)+3 {
				t.Fatalf("destination's local settings changed or extra settings were written: %s", data)
			}
			for key, value := range want {
				entry, err := configdoc.ReadINIEntry(data, "texmaker", key)
				if err != nil || entry.Value != strings.Trim(value, `"`) {
					t.Errorf("%s = %q (%v), want %s", key, entry.Value, err, value)
				}
			}
		})
	}
}
