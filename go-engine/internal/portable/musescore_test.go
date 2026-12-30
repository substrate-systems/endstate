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

func TestMuseScorePreferencesCrossBothWays(t *testing.T) {
	catalog := shippedCatalog(t)
	windows := manifest.App{ID: "score", Installed: true, Refs: map[string]string{"windows": "Musescore.Musescore"}}
	flatpak := manifest.App{ID: "score", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.musescore.MuseScore"}}
	native := flatpak
	native.Copy.Package = "pacman:musescore"

	const roaming = "AppData/Roaming/MuseScore/MuseScore4.ini"
	const sandbox = ".var/app/org.musescore.MuseScore/config/MuseScore/MuseScore4.ini"
	xdg := configFolder("settings") + "/MuseScore/MuseScore4.ini"
	const preferences = `[General]
language=fr
[application]
playback\panPlayback=false
playback\playRepeats=false
[project]
autoSaveEnabled=false
[score]
note\warnPitchRange=false
[ui]
application\currentThemeCode=high_contrast_black
application\followSystemTheme=false
`
	want := map[string]string{
		"appearance.theme": `"high_contrast_black"`, "appearance.followSystemTheme": "false",
		"appearance.language": `"fr"`, "editing.warnPitchRange": "false",
		"playback.pan": "false", "playback.repeats": "false", "autosave.enabled": "false",
	}
	const local = `[audio]
device=destination-only
[cloud]
account=destination-only
`
	initial := strings.NewReplacer("language=fr", "language=de", "=false", "=true",
		"=high_contrast_black", "=light").Replace(preferences) + local

	for _, tc := range []struct {
		name, fromOS, toOS, fromFile, toFile string
		fromApp, toApp                       manifest.App
	}{
		{"Windows to Flatpak", "windows", "linux", roaming, sandbox, windows, flatpak},
		{"Flatpak to Windows", "linux", "windows", sandbox, roaming, flatpak, windows},
		{"Windows to native Linux", "windows", "linux", roaming, xdg, windows, native},
		{"Native Linux to Windows", "linux", "windows", xdg, roaming, native, windows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, configFolder("settings")))
			// Keep the path in the existing application group, as QSettings does.
			source := strings.Replace(preferences, "[project]", "paths\\myTemplates=source-only\n[project]", 1) +
				"[audio]\ndevice=source-only\n[cloud]\naccessToken=source-only\n[session]\ngeometry=source-only\nrecentFiles=source-only\n"
			if tc.fromOS == "windows" {
				source = strings.ReplaceAll(source, "\n", "\r\n")
			}
			putSettings(t, home, tc.fromFile, source)
			putSettings(t, home, tc.toFile, initial)

			values, issues := catalog.Capture(home, tc.fromOS, []manifest.App{tc.fromApp}, nil)
			got := map[string]string{}
			for _, value := range values {
				if value.SourceOS != tc.fromOS || value.AppID != "score" || value.ModuleID != "apps.musescore" {
					t.Fatalf("wrong preference owner: %+v", value)
				}
				got[value.ID] = string(value.Value)
			}
			if len(issues) != 0 || !maps.Equal(got, want) {
				t.Fatalf("captured %v, issues %+v", got, issues)
			}

			apps := []manifest.App{tc.toApp}
			var changes []Change
			for _, obs := range catalog.InspectAll(home, tc.toOS, apps, values) {
				if obs.Change == nil {
					t.Fatalf("no change for %+v", obs.Result)
				}
				if err := catalog.Execute(home, tc.toOS, *obs.Change, false, false); err != nil {
					t.Fatalf("write %s: %v", obs.ID, err)
				}
				changes = append(changes, *obs.Change)
			}
			path := filepath.Join(home, tc.toFile)
			if data, err := os.ReadFile(path); err != nil || string(data) != preferences+local {
				t.Fatalf("destination after apply: %q (%v)", data, err)
			}
			for i := len(changes) - 1; i >= 0; i-- {
				if err := catalog.Execute(home, tc.toOS, changes[i], true, false); err != nil {
					t.Fatalf("undo %s: %v", changes[i].Setting.ID, err)
				}
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != initial {
				t.Fatalf("destination after undo: %q (%v)", data, err)
			}
		})
	}
}
