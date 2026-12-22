// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"encoding/json"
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

// libobs starts user.ini with a byte order mark on Windows. Apply and undo keep
// it, so a file that nothing else changed returns byte for byte.
func TestByteOrderMarkSurvivesApplyAndUndo(t *testing.T) {
	catalog := shippedCatalog(t)
	home := t.TempDir()
	const name = "AppData/Roaming/obs-studio/user.ini"
	const before = "\xEF\xBB\xBF[Appearance]\r\nTheme=com.obsproject.Yami.Original\r\n"
	putSettings(t, home, name, before)
	apps := []manifest.App{{ID: "app", Refs: map[string]string{"windows": "OBSProject.OBSStudio"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.obs-studio", ID: "appearance.theme", SourceOS: "windows", Value: json.RawMessage(`"com.obsproject.Yami.Acri"`)}
	r, change := catalog.Inspect(home, "windows", apps, setting)
	if change == nil {
		t.Fatalf("no change: %+v", r)
	}
	for _, step := range []struct {
		undo bool
		want string
	}{
		{false, "\xEF\xBB\xBF[Appearance]\r\nTheme=com.obsproject.Yami.Acri\r\n"},
		{true, before},
	} {
		if err := catalog.Execute(home, "windows", *change, step.undo, false); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || string(data) != step.want {
			t.Fatalf("undo=%v: %q (%v)", step.undo, data, err)
		}
	}
}
