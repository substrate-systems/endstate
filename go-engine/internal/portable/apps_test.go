// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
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
			"\xEF\xBB\xBF[General]\nName=local-only\n\n[BasicWindow]\nSnappingEnabled=false\nScreenSnapping=false\nSourceSnapping=false\nCenterSnapping=true\nStudioModeLabels=false\nSysTrayEnabled=true\nSysTrayWhenStarted=true\ngeometry=local-only\nExtraBrowserDocks=local-only\nMultiviewLayout=4\nRecordWhenStreaming=true\n\n[Appearance]\nTheme=com.obsproject.Yami.Acri\nDensity=-3\n\n[Accessibility]\nSelectRed=4278190335\n",
			map[string]string{
				"Appearance/Theme": `"com.obsproject.Yami.Acri"`, "BasicWindow/CenterSnapping": `true`,
				"BasicWindow/ScreenSnapping": `false`, "BasicWindow/SnappingEnabled": `false`,
				"BasicWindow/SourceSnapping": `false`, "BasicWindow/StudioModeLabels": `false`,
				"BasicWindow/SysTrayEnabled": `true`, "BasicWindow/SysTrayWhenStarted": `true`,
				"BasicWindow/MultiviewLayout": `4`, "BasicWindow/RecordWhenStreaming": `true`,
				"Appearance/Density": `-3`, "Accessibility/SelectRed": `4278190335`,
			}, "obs64.exe,obs"},
		{"apps.dbeaver", "DBeaver.DBeaver.Community", "io.dbeaver.DBeaverCommunity",
			// Eclipse writes the file without a section and only what differs from its default.
			"AppData/Roaming/DBeaverData/workspace6/.metadata/.plugins/org.eclipse.core.runtime/.settings/org.jkiss.dbeaver.core.prefs",
			".var/app/io.dbeaver.DBeaverCommunity/data/DBeaverData/workspace6/.metadata/.plugins/org.eclipse.core.runtime/.settings/org.jkiss.dbeaver.core.prefs",
			"SQLEditor.ContentAssistant.insert.case=1\r\nSQLEditor.Folding.enabled=false\r\nSQLEditor.autoSaveOnClose=true\r\nSQLEditor.closeBrackets=false\r\nSQLEditor.script.commit.type=local-only\r\neclipse.preferences.version=1\r\nnavigator.sort.forlers.first=false\r\nresultset.maxrows=500\r\nui.proxy.host=local-only\r\nui.proxy.password=local-only\r\nui.proxy.user=local-only\r\n",
			map[string]string{
				"/SQLEditor.ContentAssistant.insert.case": `1`, "/SQLEditor.Folding.enabled": `false`,
				"/SQLEditor.autoSaveOnClose": `true`, "/SQLEditor.closeBrackets": `false`,
				"/navigator.sort.forlers.first": `false`, "/resultset.maxrows": `500`,
			}, "dbeaver.exe,dbeaver"},
		{"apps.mkvtoolnix", "MoritzBunkus.MKVToolNix", "org.bunkus.mkvtoolnix-gui",
			"AppData/Local/bunkus.org/mkvtoolnix-gui/mkvtoolnix-gui.ini", ".var/app/org.bunkus.mkvtoolnix-gui/config/bunkus.org/mkvtoolnix-gui/mkvtoolnix-gui.ini",
			"[info]\r\nguiVersion=104.0\r\n\r\n[settings]\r\nclearMergeSettings=1\r\nfixedOutputDir=local-only\r\nmediaInfoExe=local-only\r\nmergeAttachmentsAlwaysSkipForExistingName=false\r\nminimumPlaylistDuration=300\r\noftenUsedLanguages=eng, fre\r\noutputFileNamePolicy=4\r\nprobeRangePercentage=0.5\r\nremoveOldJobsDays=30\r\nuiPalette=2\r\nupdates\\checkForUpdates=false\r\nwarnBeforeOverwriting=true\r\n",
			map[string]string{
				"settings/clearMergeSettings": `1`, "settings/minimumPlaylistDuration": `300`, "settings/outputFileNamePolicy": `"4"`,
				"settings/removeOldJobsDays": `30`, "settings/uiPalette": `2`, "settings/warnBeforeOverwriting": `true`,
			}, "mkvtoolnix-gui.exe,mkvmerge.exe,mkvtoolnix-gui"},
		{"apps.vlc", "VideoLAN.VLC", "org.videolan.VLC",
			// Qt names the file .ini on Windows and .conf on Linux.
			"AppData/Roaming/vlc/vlc-qt-interface.ini", ".var/app/org.videolan.VLC/config/vlc/vlc-qt-interface.conf",
			"[General]\r\nfiledialog-path=local-only\r\ngeometry=local-only\r\n\r\n[MainWindow]\r\nQtStyle=local-only\r\nShowRemainingTime=true\r\nToolbarPos=true\r\nadv-controls=4\r\nbgSize=local-only\r\npl-dock-status=false\r\nplaylist-visible=true\r\nstatus-bar-visible=true\r\n\r\n[RecentsMRL]\r\nlist=local-only\r\n",
			map[string]string{
				"MainWindow/ShowRemainingTime": `true`, "MainWindow/ToolbarPos": `true`, "MainWindow/adv-controls": `4`,
				"MainWindow/pl-dock-status": `false`, "MainWindow/status-bar-visible": `true`,
			}, "vlc.exe,vlc"},
		{"apps.audacity", "Audacity.Audacity", "org.audacityteam.Audacity",
			"AppData/Roaming/Audacity/Audacity4.ini", ".var/app/org.audacityteam.Audacity/config/Audacity/Audacity4.ini",
			"[AudioIO]\r\nPlaybackDevice=local-only\r\n\r\n[project]\r\nautoSaveEnabled=false\r\nautoSaveInterval=12\r\npaths\\myprojects=local-only\r\n\r\n[projectscene]\r\nclipStyle=1\r\nclippingInWaveformVisible=true\r\npinnedPlayHeadEnabled=true\r\nplaybackOnRulerClickEnabled=true\r\nrmsInWaveformVisible=true\r\nupdateDisplayWhilePlayingEnabled=false\r\nverticalRulersVisible=true\r\n\r\n[ui]\r\napplication\\currentThemeCode=high_contrast_black\r\ntheme\\fontFamily=local-only\r\n",
			map[string]string{
				"project/autoSaveEnabled": `false`, "project/autoSaveInterval": `12`,
				"projectscene/clipStyle": `1`, "projectscene/clippingInWaveformVisible": `true`,
				"projectscene/pinnedPlayHeadEnabled": `true`, "projectscene/playbackOnRulerClickEnabled": `true`,
				"projectscene/rmsInWaveformVisible": `true`, "projectscene/updateDisplayWhilePlayingEnabled": `false`,
				"projectscene/verticalRulersVisible": `true`, "ui/application\\currentThemeCode": `"high_contrast_black"`,
			}, ""},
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
		if len(values) != 0 || len(issues) != 1 || issues[0].Reason != ReasonNotCarried {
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

// OBS moves its older file only while the version in it is below 31. libobs
// packs a version as major, minor and patch, so 30.0.0 is 503316480, 31.0.0 is
// 520093696 and 33.0.3 is 553648131. A file that a current version wrote is not
// waiting for anything, and the person's values in an older one are.
func TestAppThatWouldStillMigrateGetsNoNewFile(t *testing.T) {
	catalog := shippedCatalog(t)
	const folder = ".var/app/com.obsproject.Studio/config/obs-studio/"
	const tray = "[BasicWindow]\nSysTrayEnabled=true\n"
	version := func(v string) string { return "[General]\nLastVersion=" + v + "\n" + tray }
	apps := []manifest.App{{ID: "app", Driver: "flatpak", Installed: true, Refs: map[string]string{"linux": "com.obsproject.Studio"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.obs-studio", ID: "tray.show", SourceOS: "linux", Value: json.RawMessage("true")}
	for label, files := range map[string]struct {
		older, newer string
		reason       string // empty: apply may write
	}{
		"a version before 31":                   {older: version("503316480"), reason: "app_migration_pending"},
		"the last version before 31":            {older: version("520093695"), reason: "app_migration_pending"},
		"a byte order mark before the sections": {older: "\xEF\xBB\xBF" + version("503316480"), reason: "app_migration_pending"},
		"version 31.0.0":                        {older: version("520093696")},
		"version 33.0.3":                        {older: version("553648131")},
		"no version":                            {older: tray},
		"version zero":                          {older: version("0")},
		"a version that is no number":           {older: version("new")},
		"an older file that does not parse":     {older: "[General\n", reason: "setting_unreadable"},
		"both files":                            {older: version("503316480"), newer: "[BasicWindow]\nSysTrayEnabled=false\n"},
		"only the new file":                     {newer: "[BasicWindow]\nSysTrayEnabled=false\n"},
		"neither":                               {},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			for name, content := range map[string]string{"global.ini": files.older, "user.ini": files.newer} {
				if content != "" {
					putSettings(t, home, folder+name, content)
				}
			}
			r, change := catalog.Inspect(home, "linux", apps, setting)
			if (files.reason == "") != (change != nil) || r.Reason != files.reason {
				t.Fatalf("inspect: %+v, change %v", r, change != nil)
			}
			values, issues := catalog.Capture(home, "linux", apps, []manifest.PortableSetting{setting})
			want := []string{}
			waiting := files.reason != "" || files.newer == ""
			if waiting {
				want = append(want, "apps.obs-studio "+cmp.Or(files.reason, "settings_file_missing"))
			}
			got := []string{}
			for _, issue := range issues {
				got = append(got, issue.ModuleID+" "+issue.Reason)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("capture said %v, want %v", got, want)
			}
			// The earlier value stays while the person's own settings wait, and
			// while there is no settings file.
			if kept := len(values) == 1 && string(values[0].Value) == "true"; kept != waiting {
				t.Fatalf("captured %+v", values)
			}
		})
	}
	// The older file can appear between the check and the write.
	home := t.TempDir()
	_, change := catalog.Inspect(home, "linux", apps, setting)
	putSettings(t, home, folder+"global.ini", version("503316480"))
	if err := catalog.Execute(home, "linux", *change, false, false); !IsConflict(err) {
		t.Fatalf("wrote beside an older file: %v", err)
	}
}

// The Flatpak of DBeaver copies the data below ~/.local/share only while its own
// folder is not there. A file that Endstate made first would hide the person's
// connections. The first start of the app does not make its preference file, so that
// file says nothing about the copy.
func TestDBeaverDataBelowLocalShareIsNotHidden(t *testing.T) {
	catalog := shippedCatalog(t)
	const own = ".var/app/io.dbeaver.DBeaverCommunity/data/DBeaverData/workspace6/"
	apps := []manifest.App{{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": "io.dbeaver.DBeaverCommunity"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.dbeaver", ID: "results.maxRows", SourceOS: "windows", Value: json.RawMessage("500")}
	if r, change := catalog.Inspect(t.TempDir(), "linux", apps, setting); change == nil {
		t.Fatalf("waits on a computer without DBeaver data: %+v", r)
	}
	for _, older := range []string{
		"DBeaverData/workspace6/.metadata/.plugins/org.eclipse.core.runtime/.settings/org.jkiss.dbeaver.core.prefs",
		"DBeaverData/workspace6/General/.dbeaver/data-sources.json",
		".DBeaverData/workspace6/General/.dbeaver/data-sources.json",
	} {
		home := t.TempDir()
		putSettings(t, home, ".local/share/"+older, "older\n")
		if r, change := catalog.Inspect(home, "linux", apps, setting); change != nil || r.Reason != "app_migration_pending" {
			t.Errorf("%s: would write before DBeaver copied its data: %+v", older, r)
		}
		putSettings(t, home, own+".metadata/.plugins/org.eclipse.core.runtime/.settings/org.eclipse.core.resources.prefs", "version=1\n")
		if r, change := catalog.Inspect(home, "linux", apps, setting); change == nil {
			t.Errorf("%s: waits although DBeaver copied its data: %+v", older, r)
		}
	}
}

// KeePassXC on Windows moves its file from Local to Roaming only while Roaming
// has none, whatever its version. A file that Endstate made first would leave
// the person's settings behind.
func TestKeePassXCOlderFileIsNotHidden(t *testing.T) {
	catalog := shippedCatalog(t)
	home := t.TempDir()
	putSettings(t, home, "AppData/Local/KeePassXC/keepassxc.ini", "[GUI]\nCompactMode=false\n")
	apps := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KeePassXCTeam.KeePassXC"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.keepassxc", ID: "appearance.compact", SourceOS: "linux", Value: json.RawMessage("true")}
	if r, change := catalog.Inspect(home, "windows", apps, setting); change != nil || r.Reason != "app_migration_pending" {
		t.Fatalf("would write beside the older file: %+v", r)
	}
	if values, issues := catalog.Capture(home, "windows", apps, nil); len(values) != 0 || len(issues) != 1 || issues[0].Reason != "app_migration_pending" {
		t.Fatalf("captured %+v, issues %+v", values, issues)
	}
	putSettings(t, home, "AppData/Roaming/KeePassXC/keepassxc.ini", "[GUI]\nCompactMode=false\n")
	if r, change := catalog.Inspect(home, "windows", apps, setting); change == nil {
		t.Fatalf("waits although KeePassXC has its current file: %+v", r)
	}
}

// Every preference of the shipped module goes from the file on Windows to the
// Flatpak's file and to the one of a distribution package, and nothing else goes.
func TestLibreOfficeCarriesPreferencesFromWindowsToLinux(t *testing.T) {
	catalog := shippedCatalog(t)
	m := catalog["apps.libreoffice"]
	if got := strings.Join(append(append([]string{}, m.ProcessNames("windows")...), m.ProcessNames("linux")...), ","); got != "soffice.exe,soffice.bin,swriter.exe,scalc.exe,soffice.bin,oosplash" {
		t.Fatalf("must be closed as %q", got)
	}
	want := map[string]string{}
	for _, line := range strings.Fields(`
		Calc/Input/HighlightSelection=false Calc/Input/MoveSelection=false Calc/Input/MoveSelectionDirection=3 Calc/Input/SwitchToEditMode=true
		Common/AutoCorrect/CapitalAtStartSentence=false Common/AutoCorrect/ChangeDash=false Common/AutoCorrect/CorrectAccidentalCapsLock=false
		Common/AutoCorrect/RemoveDoubleSpaces=true Common/AutoCorrect/SetInetAttribute=false Common/AutoCorrect/TwoCapitalsAtStart=false Common/AutoCorrect/UseReplacementTable=false
		Common/Help/ExtendedTip=true Common/Misc/ShowTipOfTheDay=false
		Common/Save/Document/CreateBackup=false Common/Save/Document/EditProperty=true Common/Save/Document/WarnAlienFormat=false
		Impress/Misc/NewDoc/AutoPilot=false Recovery/AutoSave/Enabled=false Recovery/AutoSave/TimeIntervall=60
		Writer/Content/NonprintingCharacter/MetaCharacters=true Writer/Layout/Window/SmoothScroll=true Writer/Layout/Window/VerticalRuler=true
		Common/AutoCorrect/ChangeUnderlineWeight=true Common/AutoCorrect/ReplaceDoubleQuote=false Common/AutoCorrect/ChangeOrdinalNumber=false
		Common/AutoCorrect/ReplaceSingleQuote=false Linguistic/SpellChecking/IsSpellAuto=false
		Linguistic/SpellChecking/IsSpellUpperCase=false Linguistic/SpellChecking/IsSpellWithDigits=true Linguistic/GrammarChecking/IsAutoCheck=false
		Writer/AutoFunction/Format/ByInput/ApplyNumbering/Enable=true Writer/AutoFunction/Completion/Enable=false Writer/Content/NonprintingCharacter/Break=false
		Writer/Content/NonprintingCharacter/ParagraphEnd=false Writer/Content/NonprintingCharacter/ProtectedSpace=false Writer/Content/NonprintingCharacter/Space=false
		Writer/Content/NonprintingCharacter/Tab=false Calc/Input/EnterPasteMode=false Calc/Input/ExpandFormatting=true
		Calc/Input/ExpandReference=true Calc/Input/ReplaceCellsWarning=false Calc/Layout/Line/GridLine=false
		Calc/Content/Display/ZeroValue=false`) {
		address, value, _ := strings.Cut(line, "=")
		want[address] = value
	}
	items := ""
	for address, value := range want {
		cut := strings.LastIndex(address, "/")
		items += officeItem(address[:cut], address[cut+1:], value)
	}
	home := t.TempDir()
	private := `<item oor:path="/org.openoffice.UserProfile/Data"><prop oor:name="mail" oor:op="fuse"><value>local-only</value></prop></item>` + "\n" +
		officeItem("Common/Security/Scripting", "MacroSecurityLevel", "0")
	putSettings(t, home, "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu", officeHead+private+items+officeTail)
	values, notes := catalog.Capture(home, "windows", []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": m.Matches.Winget[0]}}}, nil)
	if len(notes) != 0 || len(values) != len(want) || len(values) != len(m.PortableSettings) {
		t.Fatalf("captured %d of %d values, notes %+v", len(values), len(want), notes)
	}
	for _, tc := range []struct {
		app  manifest.App
		file string
	}{
		{manifest.App{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": "org.libreoffice.LibreOffice"}}, ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/registrymodifications.xcu"},
		{manifest.App{ID: "app", Driver: "flatpak", Refs: map[string]string{"linux": "org.libreoffice.LibreOffice"}, Copy: manifest.InstalledCopy{Package: "apt:libreoffice-core"}}, officeFile},
	} {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		if tc.app.Copy.Package == "" {
			putSettings(t, home, tc.file, officeHead+officeTail)
		}
		applyAll(t, catalog, home, []manifest.App{tc.app}, values)
		data, err := os.ReadFile(filepath.Join(home, tc.file))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := configdoc.ParseXCU(data)
		if err != nil {
			t.Fatal(err)
		}
		for address, value := range want {
			cut := strings.LastIndex(address, "/")
			if got, found, err := doc.Value("/org.openoffice.Office."+address[:cut], address[cut+1:]); err != nil || !found || got != value {
				t.Errorf("%s: %s is %q (%v, %v), want %s", tc.file, address, got, found, err, value)
			}
		}
		if n := strings.Count(string(data), "<item "); n != len(want) || strings.Contains(string(data), "local-only") {
			t.Errorf("%s holds %d items", tc.file, n)
		}
	}
}

// No run has shown that LibreOffice takes a file that Endstate made on Windows or
// in the Flatpak. There the preferences wait for its first start. For a
// distribution package apply makes the file.
func TestLibreOfficeWaitsForItsFirstStart(t *testing.T) {
	catalog := shippedCatalog(t)
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.libreoffice", ID: "calc.enterDirection", SourceOS: "windows", Value: json.RawMessage("2")}
	flatpak := map[string]string{"linux": "org.libreoffice.LibreOffice"}
	for label, tc := range map[string]struct {
		platform, file string
		app            manifest.App
		waits          bool
	}{
		"Windows": {"windows", "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu",
			manifest.App{ID: "app", Installed: true, Refs: map[string]string{"windows": "TheDocumentFoundation.LibreOffice"}}, true},
		"Flatpak": {"linux", ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/registrymodifications.xcu",
			manifest.App{ID: "app", Installed: true, Driver: "flatpak", Refs: flatpak}, true},
		// The package catalogue joins this name to the Flatpak. The copy reads the
		// file of a distribution package, and no run has shown that it takes one over.
		"Nix package": {"linux", officeFile,
			manifest.App{ID: "app", Installed: true, Refs: map[string]string{"linux": "libreoffice"}}, true},
		"distribution package": {"linux", officeFile,
			manifest.App{ID: "app", Installed: true, Driver: "flatpak", Refs: flatpak, Copy: manifest.InstalledCopy{Package: "apt:libreoffice-core"}}, false},
	} {
		t.Run(label, func(t *testing.T) {
			home, apps := t.TempDir(), []manifest.App{tc.app}
			t.Setenv("XDG_CONFIG_HOME", "")
			there := func() bool {
				_, err := os.Lstat(filepath.Join(home, tc.file))
				return err == nil
			}
			result, change := catalog.Inspect(home, tc.platform, apps, setting)
			if tc.waits != (change == nil) || tc.waits != (result.Reason == ReasonMigrationPending) || tc.waits != (result.Status == "skipped") {
				t.Fatalf("without a file: %+v, change %v", result, change != nil)
			}
			// There is nothing to read either way, and nobody set LibreOffice up.
			if values, notes := catalog.Capture(home, tc.platform, apps, nil); len(values) != 0 || len(notes) != 0 {
				t.Fatalf("captured %+v, notes %+v", values, notes)
			}
			if !tc.waits {
				if err := catalog.Execute(home, tc.platform, *change, false, false); err != nil || !there() {
					t.Fatalf("made no file: %v", err)
				}
				if err := catalog.Execute(home, tc.platform, *change, true, false); err != nil || there() {
					t.Fatalf("undo left the file: %v", err)
				}
			}

			// LibreOffice has started: its file is there.
			putSettings(t, home, tc.file, officeHead+officeTail)
			result, change = catalog.Inspect(home, tc.platform, apps, setting)
			if change == nil || change.Created {
				t.Fatalf("with a file: %+v", result)
			}
			// The file can go between the check and the write.
			if err := os.Remove(filepath.Join(home, tc.file)); err != nil {
				t.Fatal(err)
			}
			if err := catalog.Execute(home, tc.platform, *change, false, false); !IsConflict(err) || there() {
				t.Fatalf("made a file that was not agreed: %v", err)
			}
			putSettings(t, home, tc.file, officeHead+officeTail)
			if err := catalog.Execute(home, tc.platform, *change, false, false); err != nil {
				t.Fatal(err)
			}
			if err := catalog.Execute(home, tc.platform, *change, true, false); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(home, tc.file)); err != nil || string(data) != officeHead+officeTail {
				t.Fatalf("undo left %q (%v)", data, err)
			}
		})
	}
}

// The bounds of the minutes are those of LibreOffice's own dialog.
func TestLibreOfficeCarriesMinutesOnlyWithinTheirBounds(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	apps := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "TheDocumentFoundation.LibreOffice"}}}
	const file = "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"
	for minutes, carried := range map[string]bool{"0": false, "1": true, "60": true, "61": false, "90": false} {
		putSettings(t, home, file, officeHead+officeItem("Recovery/AutoSave", "TimeIntervall", minutes)+officeTail)
		values, notes := catalog.Capture(home, "windows", apps, nil)
		if carried && (len(values) != 1 || string(values[0].Value) != minutes || len(notes) != 0) ||
			!carried && (len(values) != 0 || len(notes) != 1 || notes[0].Reason != ReasonNotCarried) {
			t.Errorf("%s minutes: captured %+v, notes %+v", minutes, values, notes)
		}
		putSettings(t, home, file, officeHead+officeItem("Recovery/AutoSave", "TimeIntervall", "10")+officeTail)
		result, change := catalog.Inspect(home, "windows", apps, manifest.PortableSetting{AppID: "app", ModuleID: "apps.libreoffice", ID: "autosave.minutes", SourceOS: "linux", Value: json.RawMessage(minutes)})
		if carried != (change != nil) || carried == (result.Reason == "invalid_setting") {
			t.Errorf("%s minutes: plan gives %+v", minutes, result)
		}
	}
}

func TestHeroicPreferences(t *testing.T) {
	catalog := shippedCatalog(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	const module = "apps.heroic"
	m := catalog[module]
	if m == nil {
		t.Error("Heroic module is missing")
	} else if m.Capture.HasCaptureWork() || len(m.Restore) != 0 {
		t.Error("Heroic's stores contain local and private data")
	} else if !m.PortableSettingsRequireAppClosed ||
		!slices.Contains(m.ProcessNames("windows"), "Heroic.exe") ||
		!slices.Contains(m.ProcessNames("linux"), "heroic") {
		t.Error("Heroic must be closed before its store is edited")
	}

	type installation struct {
		os, driver, ref, file string
		copy                  manifest.InstalledCopy
	}
	windows := installation{os: "windows", driver: "winget", ref: "HeroicGamesLauncher.HeroicGamesLauncher", file: "AppData/Roaming/heroic/store/config.json"}
	flatpak := installation{os: "linux", driver: "flatpak", ref: "com.heroicgameslauncher.hgl", file: ".var/app/com.heroicgameslauncher.hgl/config/heroic/store/config.json"}
	native := flatpak
	native.file = ".config/heroic/store/config.json"
	native.copy.Package = "pacman:heroic-games-launcher-bin"
	apps := func(i installation) []manifest.App {
		return []manifest.App{{ID: "app", Installed: true, Driver: i.driver, Refs: map[string]string{i.os: i.ref}, Copy: i.copy}}
	}

	const source = `{
  "language": "pt_BR",
  "theme": "nord-dark",
  "zoomPercent": 120,
  "allTilesInColor": true,
  "titlesAlwaysVisible": false,
  "disableAnimations": true,
  "disableDialogBackdropClose": false,
  "settings": {"defaultInstallPath": "C:/source-only", "steamGridDbApiKey": "source-only"},
  "userInfo": {"token": "source-only"},
  "games": {"recent": ["source-only"]},
  "window-props": {"width": 900}
}`
	const destination = `{
  "theme": "marine",
  "settings": {"defaultInstallPath": "/destination-only"},
  "userInfo": {"token": "destination-only"},
  "window-props": {"width": 600}
}`
	want := map[string]string{
		"language": `"pt_BR"`, "theme": `"nord-dark"`, "zoomPercent": "120",
		"allTilesInColor": "true", "titlesAlwaysVisible": "false",
		"disableAnimations": "true", "disableDialogBackdropClose": "false",
	}

	for name, route := range map[string][2]installation{
		"Windows to Flatpak":      {windows, flatpak},
		"Flatpak to Windows":      {flatpak, windows},
		"Windows to native Linux": {windows, native},
		"native Linux to Windows": {native, windows},
	} {
		t.Run(name, func(t *testing.T) {
			from, to := route[0], route[1]
			sourceHome, destHome := t.TempDir(), t.TempDir()
			putSettings(t, sourceHome, from.file, source)
			putSettings(t, destHome, to.file, destination)
			values, issues := catalog.Capture(sourceHome, from.os, apps(from), nil)
			captured := make(map[string]string)
			for _, value := range values {
				captured[value.ID] = string(value.Value)
			}
			if len(issues) != 0 || len(values) != len(want) || !maps.Equal(captured, want) {
				t.Fatalf("captured %+v, issues %+v", values, issues)
			}

			var changes []Change
			for _, obs := range catalog.InspectAll(destHome, to.os, apps(to), values) {
				if obs.Change == nil {
					t.Fatalf("no change for %+v", obs.Result)
				}
				if err := catalog.Execute(destHome, to.os, *obs.Change, false, false); err != nil {
					t.Fatal(err)
				}
				changes = append(changes, *obs.Change)
			}

			file := filepath.Join(destHome, filepath.FromSlash(to.file))
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var got, expected map[string]any
			if err := json.Unmarshal([]byte(destination), &expected); err != nil {
				t.Fatal(err)
			}
			for key, raw := range want {
				var value any
				if err := json.Unmarshal([]byte(raw), &value); err != nil {
					t.Fatal(err)
				}
				expected[key] = value
			}
			if err := json.Unmarshal(data, &got); err != nil || !reflect.DeepEqual(got, expected) {
				t.Fatalf("wrote %s (%v), want %v", data, err, expected)
			}

			for i := len(changes) - 1; i >= 0; i-- {
				if err := catalog.Execute(destHome, to.os, changes[i], true, false); err != nil {
					t.Fatal(err)
				}
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != destination {
				t.Fatalf("undo left %s (%v)", data, err)
			}
		})
	}
}
