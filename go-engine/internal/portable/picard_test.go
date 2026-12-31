// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func TestPicardPreferencesTravelWithoutTheAccount(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	const module = "apps.picard"
	catalog := shippedCatalog(t)
	m := catalog[module]
	if m == nil {
		t.Fatal("Picard is missing from the catalog")
	}
	if m.Capture.HasCaptureWork() || len(m.Restore) != 0 || m.Config != nil {
		t.Fatal("Picard must have no whole-file capture or restore lane")
	}

	type copy struct {
		os, file string
		app      manifest.App
	}
	windows := copy{"windows", "AppData/Roaming/MusicBrainz/Picard.ini",
		manifest.App{ID: "app", Installed: true, Refs: map[string]string{"windows": "MusicBrainz.Picard"}}}
	flatpak := copy{"linux", ".var/app/org.musicbrainz.Picard/config/MusicBrainz/Picard.ini",
		manifest.App{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.musicbrainz.Picard"}}}
	native := copy{"linux", ".config/MusicBrainz/Picard.ini",
		manifest.App{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.musicbrainz.Picard"}, Copy: manifest.InstalledCopy{Package: "apt:picard"}}}

	const sourceINI = `[setting]
ui_theme=dark
ui_language=fr_CA
ascii_filenames=true
rename_files=true
replace_spaces_with_underscores=true
clear_existing_tags=true
translate_artist_names=true
write_id3v1=false
write_id3v23=true
move_files_to=local-only
cd_lookup_device=local-only
list_of_scripts=local-only
file_renaming_scripts=local-only

[persist]
oauth_username=source-account
oauth_access_token=source-access
oauth_access_token_expires=123
oauth_refresh_token=source-refresh
oauth_refresh_token_scopes=source-scopes
recent_sessions=local-only
geometry_MainWindow=local-only
`
	const targetAccount = "[persist]\noauth_username=target-account\noauth_refresh_token=target-refresh\n"
	want := map[string]string{
		"ui_theme": `"dark"`, "ui_language": `"fr_CA"`,
		"ascii_filenames": "true", "replace_spaces_with_underscores": "true",
		"translate_artist_names": "true", "write_id3v1": "false", "write_id3v23": "true",
	}
	for _, tc := range []struct {
		name        string
		from, to    copy
		existingINI string
	}{
		{"Windows to Flatpak", windows, flatpak, ""},
		{"Flatpak to Windows", flatpak, windows, targetAccount},
		{"Windows to native Linux", windows, native, targetAccount},
		{"native Linux to Windows", native, windows, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, target := t.TempDir(), t.TempDir()
			ini := sourceINI
			if tc.from.os == "windows" {
				ini = strings.ReplaceAll(ini, "\n", "\r\n")
			}
			putSettings(t, source, tc.from.file, ini)
			values, issues := catalog.Capture(source, tc.from.os, []manifest.App{tc.from.app}, nil)
			got := map[string]string{}
			for _, value := range values {
				address := m.PortableSettings[value.ID].Targets[tc.from.os]
				if value.ModuleID != module || address.Section != "setting" {
					t.Fatalf("unexpected captured setting %s/%s", value.ModuleID, value.ID)
				}
				got[address.Key] = string(value.Value)
			}
			if len(issues) != 0 || len(values) != len(want) || !maps.Equal(got, want) {
				t.Fatalf("captured %v, issues %+v, want %v", got, issues, want)
			}

			if tc.existingINI != "" {
				putSettings(t, target, tc.to.file, tc.existingINI)
			}
			for _, obs := range catalog.InspectAll(target, tc.to.os, []manifest.App{tc.to.app}, values) {
				if obs.Change == nil {
					t.Fatalf("no change for %+v", obs.Result)
				}
				if err := catalog.Execute(target, tc.to.os, *obs.Change, false, false); err != nil {
					t.Fatalf("write %s: %v", obs.ID, err)
				}
			}
			data, err := os.ReadFile(filepath.Join(target, tc.to.file))
			if err != nil {
				t.Fatal(err)
			}
			for key, value := range want {
				entry, err := configdoc.ReadINIEntry(data, "setting", key)
				if err != nil || !entry.Found || entry.Value != strings.Trim(value, `"`) {
					t.Fatalf("wrote %s = %q (%v), want %s", key, entry.Value, err, value)
				}
			}
			if !strings.HasPrefix(string(data), tc.existingINI) ||
				strings.Count(string(data), "=") != len(want)+strings.Count(tc.existingINI, "=") {
				t.Fatalf("destination contains settings outside the allowlist or changed its account: %s", data)
			}
		})
	}
}
