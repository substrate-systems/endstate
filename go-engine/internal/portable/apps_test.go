// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// Each shipped desktop app carries its listed preferences from its Windows
// settings file to the file that its Flatpak reads, and nothing else.
func TestShippedAppsCarryPreferencesFromWindowsToLinux(t *testing.T) {
	catalog := shippedCatalog(t)
	for _, app := range []struct {
		module, winget, ref, windows, linux, source string
		want                                        map[string]string // section/key to captured value
		closed                                      string            // the processes, Windows and Linux, that must not run during a write
	}{
		{"apps.flameshot", "Flameshot.Flameshot", "org.flameshot.Flameshot",
			"AppData/Roaming/flameshot/flameshot.ini", ".var/app/org.flameshot.Flameshot/config/flameshot/flameshot.ini",
			"[General]\r\ncontrastOpacity=120\r\ncopyOnDoubleClick=true\r\ndrawThickness=7\r\nsavePath=local-only\r\nshowDesktopNotification=false\r\nshowHelp=false\r\nshowMagnifier=true\r\nshowSidePanelButton=false\r\n\r\n[Shortcuts]\r\nTYPE_COPY=local-only\r\n",
			map[string]string{
				"General/contrastOpacity": `120`, "General/copyOnDoubleClick": `true`, "General/drawThickness": `7`,
				"General/showDesktopNotification": `false`, "General/showHelp": `false`, "General/showMagnifier": `true`,
				"General/showSidePanelButton": `false`,
			}, ""},
		{"apps.keepassxc", "KeePassXCTeam.KeePassXC", "org.keepassxc.KeePassXC",
			"AppData/Roaming/KeePassXC/keepassxc.ini", ".var/app/org.keepassxc.KeePassXC/config/keepassxc/keepassxc.ini",
			"[General]\r\nConfigVersion=2\r\n\r\n[GUI]\r\nApplicationTheme=dark\r\nColorPasswords=true\r\nCompactMode=true\r\nMinimizeOnStartup=true\r\nMinimizeToTray=true\r\nMonospaceNotes=true\r\nShowTrayIcon=true\r\n\r\n[Security]\r\nClearClipboardTimeout=600\r\n",
			map[string]string{
				"GUI/ApplicationTheme": `"dark"`, "GUI/ColorPasswords": `true`, "GUI/CompactMode": `true`,
				"GUI/MinimizeOnStartup": `true`, "GUI/MinimizeToTray": `true`, "GUI/MonospaceNotes": `true`,
				"GUI/ShowTrayIcon": `true`,
			}, ""},
		{"apps.obs-studio", "OBSProject.OBSStudio", "com.obsproject.Studio",
			"AppData/Roaming/obs-studio/user.ini", ".var/app/com.obsproject.Studio/config/obs-studio/user.ini",
			// libobs starts the file with a byte order mark on Windows.
			"\xEF\xBB\xBF[General]\nName=local-only\n\n[BasicWindow]\nSnappingEnabled=false\nScreenSnapping=false\nSourceSnapping=false\nCenterSnapping=true\nStudioModeLabels=false\nSysTrayEnabled=true\nSysTrayWhenStarted=true\ngeometry=local-only\n\n[Appearance]\nTheme=com.obsproject.Yami.Acri\n",
			map[string]string{
				"Appearance/Theme": `"com.obsproject.Yami.Acri"`, "BasicWindow/CenterSnapping": `true`,
				"BasicWindow/ScreenSnapping": `false`, "BasicWindow/SnappingEnabled": `false`,
				"BasicWindow/SourceSnapping": `false`, "BasicWindow/StudioModeLabels": `false`,
				"BasicWindow/SysTrayEnabled": `true`, "BasicWindow/SysTrayWhenStarted": `true`,
			}, "obs64.exe,obs"},
	} {
		home := t.TempDir()
		putSettings(t, home, app.windows, app.source)
		source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": app.winget}}}
		values, issues := catalog.Capture(home, "windows", source, nil)
		got := map[string]string{}
		for _, v := range values {
			target := catalog[app.module].PortableSettings[v.ID].Targets["windows"]
			got[target.Section+"/"+target.Key] = string(v.Value)
		}
		if len(issues) != 0 || !maps.Equal(got, app.want) {
			t.Fatalf("%s captured %v, issues %+v", app.module, got, issues)
		}
		m, closed := catalog[app.module], ""
		if m.PortableSettingsRequireAppClosed {
			closed = strings.Join(append(slices.Clone(m.ProcessNames("windows")), m.ProcessNames("linux")...), ",")
		}
		if closed != app.closed {
			t.Fatalf("%s must be closed as %q, want %q", app.module, closed, app.closed)
		}

		dest := []manifest.App{{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": app.ref}}}
		for _, obs := range catalog.InspectAll(home, "linux", dest, values) {
			if obs.Change == nil {
				t.Fatalf("%s: no change for %+v", app.module, obs.Result)
			}
			if err := catalog.Execute(home, "linux", *obs.Change, false, false); err != nil {
				t.Fatalf("%s: write %s: %v", app.module, obs.ID, err)
			}
		}
		data, err := os.ReadFile(filepath.Join(home, app.linux))
		if err != nil {
			t.Fatalf("%s: %v", app.module, err)
		}
		for address, value := range app.want {
			section, key, _ := strings.Cut(address, "/")
			entry, err := configdoc.ReadINIEntry(data, section, key)
			// An INI file holds a word without its quotes.
			if err != nil || entry.Value != strings.Trim(value, `"`) {
				t.Fatalf("%s wrote %s = %q (%v), want %s", app.module, address, entry.Value, err, value)
			}
		}
		if n := bytes.Count(data, []byte("=")); n != len(app.want) {
			t.Fatalf("%s wrote %d keys: %s", app.module, n, data)
		}
	}
}

// An INI choice is a listed bare word. Another word, or a quoted spelling, stays
// behind.
func TestINIWordOutsideTheListStaysBehind(t *testing.T) {
	catalog := shippedCatalog(t)
	source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KeePassXCTeam.KeePassXC"}}}
	for _, word := range []string{"solarized", `"dark"`, "Dark", ""} {
		home := t.TempDir()
		putSettings(t, home, "AppData/Roaming/KeePassXC/keepassxc.ini", "[GUI]\nApplicationTheme="+word+"\n")
		values, issues := catalog.Capture(home, "windows", source, nil)
		if len(values) != 0 || len(issues) != 1 || issues[0].Reason != "setting_unreadable" {
			t.Fatalf("%q captured %+v, issues %+v", word, values, issues)
		}
	}
}

// Undo gives an INI file back byte for byte: a section header that apply added
// leaves with its keys, and a file that apply created is gone. libobs starts its
// files with a byte order mark on Windows.
func TestUndoGivesBackTheINIFileByteForByte(t *testing.T) {
	catalog := shippedCatalog(t)
	const name = ".var/app/com.obsproject.Studio/config/obs-studio/user.ini"
	path := func(home string) string { return filepath.Join(home, name) }
	apps := []manifest.App{{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": "com.obsproject.Studio"}}}
	var settings []manifest.PortableSetting
	for _, s := range [][2]string{{"appearance.theme", `"com.obsproject.Yami.Acri"`}, {"tray.show", `true`}, {"snapping.enabled", `false`}} {
		settings = append(settings, manifest.PortableSetting{AppID: "app", ModuleID: "apps.obs-studio", ID: s[0], SourceOS: "windows", Value: json.RawMessage(s[1])})
	}
	const added = "[Appearance]\nTheme=com.obsproject.Yami.Acri\n[BasicWindow]\nSnappingEnabled=false\nSysTrayEnabled=true\n"
	undone := func(t *testing.T, home, want string) {
		t.Helper()
		if data, err := os.ReadFile(path(home)); err != nil || string(data) != want {
			t.Fatalf("undone %q (%v)\nwant   %q", data, err, want)
		}
	}
	gone := func(t *testing.T, home string) {
		t.Helper()
		if data, err := os.ReadFile(path(home)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("undo left the file that apply created: %q (%v)", data, err)
		}
	}

	t.Run("no file", func(t *testing.T) {
		home := t.TempDir()
		changes := applyAll(t, catalog, home, apps, settings)
		if data, err := os.ReadFile(path(home)); err != nil || string(data) != added {
			t.Fatalf("applied %q (%v)", data, err)
		}
		undoAll(t, catalog, home, changes)
		gone(t, home)
	})
	for label, before := range map[string]string{
		"both sections absent":                                "[General]\nFirstRun=true\n",
		"one section absent":                                  "[Appearance]\nTheme=com.obsproject.Yami.Grey\n",
		"sections present and empty":                          "[Appearance]\n[BasicWindow]\n",
		"an empty section header last, no final line break":   "[Appearance]",
		"an empty file":                                       "",
		"a byte order mark":                                   "\xEF\xBB\xBF[Appearance]\r\nTheme=com.obsproject.Yami.Original\r\n",
		"only a byte order mark":                              "\xEF\xBB\xBF",
		"CRLF":                                                "[General]\r\nFirstRun=true\r\n",
		"no final line break":                                 "[General]\nFirstRun=true",
		"CRLF without a final line break":                     "[General]\r\nFirstRun=true",
		"CRLF, a section header last without a line break":    "[General]\r\nFirstRun=true\r\n[BasicWindow]",
		"blank lines at the end":                              "[General]\nFirstRun=true\n\n",
		"a section with a comment only, then another section": "[BasicWindow]\n; mine\n[General]\nFirstRun=true\n",
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			putSettings(t, home, name, before)
			changes := applyAll(t, catalog, home, apps, settings)
			for _, obs := range catalog.InspectAll(home, "linux", apps, settings) {
				if obs.Status != "present" {
					data, _ := os.ReadFile(path(home))
					t.Fatalf("%s reads %s after apply: %q", obs.ID, obs.Status, data)
				}
			}
			undoAll(t, catalog, home, changes)
			undone(t, home, before)
		})
	}

	// In a file that changed after apply, only a section that apply added and
	// that is empty now goes.
	for label, file := range map[string]struct{ before, edited, undone string }{
		"keys and sections that the app wrote": {
			"[General]\nFirstRun=true\n",
			"[General]\nFirstRun=true\n\n[Appearance]\nTheme=com.obsproject.Yami.Acri\nFontScale=12\n\n[BasicWindow]\nSysTrayEnabled=true\nSnappingEnabled=false\n\n[Other]\nx=1\n",
			"[General]\nFirstRun=true\n\n[Appearance]\nFontScale=12\n\n[Other]\nx=1\n",
		},
		"the person removed the added keys": {
			"[General]\nFirstRun=true\n",
			"[General]\nFirstRun=true\n[Appearance]\n[BasicWindow]\n",
			"[General]\nFirstRun=true\n",
		},
		"a section that was there stays": {
			"[Appearance]\n[BasicWindow]\n",
			"[Appearance]\n[BasicWindow]\n",
			"[Appearance]\n[BasicWindow]\n",
		},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			putSettings(t, home, name, file.before)
			changes := applyAll(t, catalog, home, apps, settings)
			putSettings(t, home, name, file.edited)
			undoAll(t, catalog, home, changes)
			undone(t, home, file.undone)
		})
	}
	for label, file := range map[string]struct{ edited, undone string }{
		"the app added a byte order mark and blank lines": {"\xEF\xBB\xBF[Appearance]\nTheme=com.obsproject.Yami.Acri\n\n[BasicWindow]\nSysTrayEnabled=true\nSnappingEnabled=false\n", ""},
		"the app wrote its own section":                   {added + "[General]\nFirstRun=true\n", "[General]\nFirstRun=true\n"},
	} {
		t.Run("created, "+label, func(t *testing.T) {
			home := t.TempDir()
			changes := applyAll(t, catalog, home, apps, settings)
			putSettings(t, home, name, file.edited)
			undoAll(t, catalog, home, changes)
			if file.undone == "" {
				gone(t, home)
			} else {
				undone(t, home, file.undone)
			}
		})
	}

	// A run record of an earlier release says only that apply created the file or
	// which value it replaced.
	for label, before := range map[string]*string{"a created file": nil, "an existing file": new(string)} {
		t.Run("record without section data, "+label, func(t *testing.T) {
			home := t.TempDir()
			if before != nil {
				putSettings(t, home, name, "[General]\nFirstRun=true\n")
			}
			changes := applyAll(t, catalog, home, apps, settings)
			for i := range changes {
				changes[i].SectionAdded, changes[i].OpenEnd = false, false
			}
			undoAll(t, catalog, home, changes)
			if before == nil {
				gone(t, home)
			} else {
				undone(t, home, "[General]\nFirstRun=true\n[Appearance]\n[BasicWindow]\n")
			}
		})
	}
}

// An app that still has its older settings file would refuse to move it over a
// new one, and the person's settings in it would be out of sight.
func TestAppThatWouldStillMigrateGetsNoNewFile(t *testing.T) {
	catalog := shippedCatalog(t)
	const folder = ".var/app/com.obsproject.Studio/config/obs-studio/"
	apps := []manifest.App{{ID: "app", Driver: "flatpak", Installed: true, Refs: map[string]string{"linux": "com.obsproject.Studio"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.obs-studio", ID: "tray.show", SourceOS: "linux", Value: json.RawMessage("true")}
	for label, files := range map[string]struct {
		older, newer bool
		blocked      bool
	}{
		"only the older file": {older: true, blocked: true},
		"both files":          {older: true, newer: true},
		"only the new file":   {newer: true},
		"neither":             {},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			if files.older {
				putSettings(t, home, folder+"global.ini", "[BasicWindow]\nSysTrayEnabled=true\n")
			}
			if files.newer {
				putSettings(t, home, folder+"user.ini", "[BasicWindow]\nSysTrayEnabled=false\n")
			}
			r, change := catalog.Inspect(home, "linux", apps, setting)
			if files.blocked != (change == nil) || files.blocked != (r.Status == "skipped" && r.Reason == "app_migration_pending") {
				t.Fatalf("inspect: %+v, change %v", r, change != nil)
			}
			values, issues := catalog.Capture(home, "linux", apps, []manifest.PortableSetting{setting})
			said := 0
			for _, issue := range issues {
				if issue.Reason == "app_migration_pending" && issue.ModuleID == "apps.obs-studio" {
					said++
				}
			}
			if files.blocked && (said != 1 || len(issues) != 1 || len(values) != 1) || !files.blocked && said != 0 {
				t.Fatalf("capture: %+v, issues %+v", values, issues)
			}
		})
	}
	// The older file can appear between the check and the write.
	home := t.TempDir()
	_, change := catalog.Inspect(home, "linux", apps, setting)
	putSettings(t, home, folder+"global.ini", "")
	if err := catalog.Execute(home, "linux", *change, false, false); !IsConflict(err) {
		t.Fatalf("wrote beside an older file: %v", err)
	}
}
