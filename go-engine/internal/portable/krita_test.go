// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const (
	kritaWindows = "AppData/Local/kritarc"
	kritaLinux   = ".var/app/org.kde.krita/config/kritarc"
)

var kritaApps = []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.kde.krita"}}}

// kritaPackage is Krita from the distribution, which has its file in ~/.config.
var kritaPackage = []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "org.kde.krita"},
	Copy: manifest.InstalledCopy{Package: "apt:krita"}}}

const kritaPersonal = ".config/kritarc"

func kritaSetting(id, value string) manifest.PortableSetting {
	return manifest.PortableSetting{AppID: "app", ModuleID: "apps.krita", ID: id, SourceOS: "windows", Value: json.RawMessage(value)}
}

// kritaWant holds a value other than Krita's default for every preference.
var kritaWant = map[string]string{
	"AntialiasSelectionOutline": "true", "AutoSaveInterval": "900", "CreateBackupFile": "false",
	"ShowOutlineWhilePainting": "false", "ToolOptionsInDocker": "false", "activateTransformToolAfterPaste": "true",
	"checksize": "16", "hideDockersFullScreen": "false", "hideMenuFullScreen": "false", "hideScrollbars": "true",
	"hideScrollbarsFullScreen": "false", "hideStatusbarFullScreen": "false", "hideTitleBarFullscreen": "false",
	"hideToolbarFullscreen": "false", "mdi_viewmode": "0", "newCursorStyle": "4", "newOutlineStyle": "1",
	"renamePastedLayers": "false", "showOnCanvasMessages": "false", "switchSelectionCtrlAlt": "true", "undoStackLimit": "50",
}

func TestKritaCarriesPreferencesFromWindowsToLinux(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	var file strings.Builder
	for key, value := range kritaWant {
		file.WriteString(key + "=" + value + "\r\n")
	}
	file.WriteString("backupfilesuffix=local-only\r\ncanvasBorderColor=128,128,128\r\n\r\n[RecentFiles]\r\nFile1[$e]=$HOME/local-only.kra\r\nundoStackLimit=7\r\n\r\n[theme]\r\nTheme=Krita dark\r\n")
	putSettings(t, home, kritaWindows, file.String())
	source := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KDE.Krita"}}}
	values, issues := catalog.Capture(home, "windows", source, nil)
	m := catalog["apps.krita"]
	got := map[string]string{}
	for _, v := range values {
		def := m.PortableSettings[v.ID]
		got[def.Targets["windows"].Key] = string(v.Value)
		if len(def.Targets) != 3 || def.Targets["linux"].Key != def.Targets["windows"].Key || def.Targets["darwin"].Key != def.Targets["windows"].Key {
			t.Errorf("%s has other keys across platforms: %+v", v.ID, def.Targets)
		}
	}
	if len(issues) != 0 || !maps.Equal(got, kritaWant) || len(m.PortableSettings) != len(kritaWant) {
		t.Fatalf("captured %v, issues %+v", got, issues)
	}
	if !m.PortableSettingsRequireAppClosed || strings.Join(append(append(m.ProcessNames("windows"), m.ProcessNames("linux")...), m.ProcessNames("darwin")...), ",") != "krita.exe,krita,krita" {
		t.Error("Krita need not be closed")
	}

	putSettings(t, home, kritaLinux, "")
	applyAll(t, catalog, home, kritaApps, values)
	data, err := os.ReadFile(filepath.Join(home, kritaLinux))
	if err != nil {
		t.Fatal(err)
	}
	written := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		key, value, _ := strings.Cut(line, "=")
		written[key] = value
	}
	if !maps.Equal(written, kritaWant) {
		t.Fatalf("wrote %q", data)
	}
}

func TestKritaPreferencesRoundTripThroughMac(t *testing.T) {
	catalog := shippedCatalog(t)
	macApp := []manifest.App{{ID: "app", Installed: true, Driver: "brew", Refs: map[string]string{"darwin": "cask:krita"}}}
	const macFile = "Library/Preferences/kritarc"
	const excluded = "pluginToken=example-token\n[RecentFiles]\nFile1=example.kra\n[MainWindow]\ngeometry=example-layout\n"
	const local = "pluginToken=local-token\n[RecentFiles]\nFile1=local.kra\n[MainWindow]\ngeometry=local-layout\n"
	var settings strings.Builder
	for key, value := range kritaWant {
		settings.WriteString(key + "=" + value + "\n")
	}
	for _, tc := range []struct {
		os, file string
		apps     []manifest.App
	}{
		{"windows", kritaWindows, []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KDE.Krita"}}}},
		{"linux", kritaLinux, kritaApps},
	} {
		t.Run(tc.os, func(t *testing.T) {
			source, mac, restored := t.TempDir(), t.TempDir(), t.TempDir()
			putSettings(t, source, tc.file, settings.String()+excluded)
			putSettings(t, mac, macFile, local)
			putSettings(t, restored, tc.file, local)
			values, issues := catalog.Capture(source, tc.os, tc.apps, nil)
			if len(issues) != 0 || len(values) != len(kritaWant) {
				t.Fatalf("source capture returned %d preferences and issues %+v", len(values), issues)
			}
			for _, target := range []struct {
				os, home, file string
				apps           []manifest.App
			}{
				{"darwin", mac, macFile, macApp},
				{tc.os, restored, tc.file, tc.apps},
			} {
				for _, value := range values {
					result, change := catalog.Inspect(target.home, target.os, target.apps, value)
					if change == nil {
						t.Fatalf("plan on %s: %+v", target.os, result)
					}
					if err := catalog.Execute(target.home, target.os, *change, false, false); err != nil {
						t.Fatalf("apply on %s: %v", target.os, err)
					}
				}
				data, err := os.ReadFile(filepath.Join(target.home, target.file))
				if err != nil || !strings.HasSuffix(string(data), local) || strings.Contains(string(data), "example-") || strings.Contains(string(data), "example.kra") {
					t.Fatalf("%s file changed its local data or received source data: %q (%v)", target.os, data, err)
				}
				values, issues = catalog.Capture(target.home, target.os, target.apps, nil)
				got := map[string]string{}
				for _, value := range values {
					def := catalog["apps.krita"].PortableSettings[value.ID]
					got[def.Targets[target.os].Key] = string(value.Value)
					if value.SourceOS != target.os {
						t.Errorf("captured %s from %s, want %s", value.ID, value.SourceOS, target.os)
					}
				}
				if len(issues) != 0 || len(values) != len(kritaWant) || !maps.Equal(got, kritaWant) {
					t.Fatalf("%s capture returned %v and issues %+v", target.os, got, issues)
				}
			}
		})
	}
}

func TestKritaUndoGivesBackTheFileByteForByte(t *testing.T) {
	catalog := shippedCatalog(t)
	settings := []manifest.PortableSetting{kritaSetting("history.undoLimit", "50"), kritaSetting("files.backup", "false")}
	const added = "CreateBackupFile=false\nundoStackLimit=50\n"
	addedCRLF := strings.ReplaceAll(added, "\n", "\r\n")
	for name, file := range map[string]struct{ before, applied string }{
		"both there": {
			"# mine\nCreateBackupFile=true\nother=1\nundoStackLimit=200\n\n[RecentFiles]\nFile1[$e]=$HOME/a.kra\n",
			"# mine\nCreateBackupFile=false\nother=1\nundoStackLimit=50\n\n[RecentFiles]\nFile1[$e]=$HOME/a.kra\n",
		},
		"both only in a group":  {"[a][b]\nCreateBackupFile=true\nundoStackLimit=200\n", added + "[a][b]\nCreateBackupFile=true\nundoStackLimit=200\n"},
		"CRLF, no last break":   {"other=1\r\n\r\n[View]\r\nx=1", addedCRLF + "other=1\r\n\r\n[View]\r\nx=1"},
		"empty":                 {"", added},
		"blank lines at first":  {"\n\n[View]\n", added + "\n\n[View]\n"},
		"absent, a header last": {"[View]", added + "[View]"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			putSettings(t, home, kritaLinux, file.before)
			changes := applyAll(t, catalog, home, kritaApps, settings)
			for _, obs := range catalog.InspectAll(home, "linux", kritaApps, settings) {
				if obs.Status != "present" {
					t.Fatalf("after apply: %+v", obs.Result)
				}
			}
			if data, err := os.ReadFile(filepath.Join(home, kritaLinux)); err != nil || string(data) != file.applied {
				t.Fatalf("applied %q (%v), want %q", data, err, file.applied)
			}
			undoAll(t, catalog, home, changes)
			if data, err := os.ReadFile(filepath.Join(home, kritaLinux)); err != nil || string(data) != file.before {
				t.Fatalf("undone %q (%v), want %q", data, err, file.before)
			}
		})
	}
	for name, tc := range map[string]struct{ edited, undone string }{
		"untouched": {"", ""},
		"the app moved the keys": {
			"CreateBackupFile=false\nfirstRun=false\nundoStackLimit=50\n\n[MainWindow]\nundoStackLimit=50\n",
			"firstRun=false\n\n[MainWindow]\nundoStackLimit=50\n",
		},
	} {
		t.Run("created, "+name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", "")
			changes := applyAll(t, catalog, home, kritaPackage, settings)
			if tc.edited != "" {
				putSettings(t, home, kritaPersonal, tc.edited)
			}
			undoAll(t, catalog, home, changes)
			data, err := os.ReadFile(filepath.Join(home, kritaPersonal))
			if tc.undone == "" && !errors.Is(err, fs.ErrNotExist) || string(data) != tc.undone {
				t.Fatalf("undone %q (%v)", data, err)
			}
		})
	}
}

// What the reader does not carry is neither captured nor written.
func TestKritaValueThatIsNotPlainStaysAsItIs(t *testing.T) {
	catalog := shippedCatalog(t)
	setting := kritaSetting("history.undoLimit", "50")
	for name, tc := range map[string]struct{ file, reason string }{
		"expanded":             {"undoStackLimit[$e]=200\n", ReasonNotCarried},
		"locked":               {"undoStackLimit[$i]=200\n", ReasonNotCarried},
		"deleted":              {"undoStackLimit[$d]\n", ReasonNotCarried},
		"translated":           {"undoStackLimit=200\nundoStackLimit[de]=100\n", ReasonNotCarried},
		"locked file":          {"[$i]\nx=1\n", ReasonNotCarried},
		"above the range":      {"undoStackLimit=1001\n", ReasonNotCarried},
		"space before it":      {"undoStackLimit= 200\n", ReasonNotCarried},
		"space after it":       {"undoStackLimit=200 \n", ReasonNotCarried},
		"escaped":              {`undoStackLimit=\x3200` + "\n", ReasonNotCarried},
		"doubled":              {"undoStackLimit=200\nundoStackLimit=200\n", ReasonUnreadable},
		"another key doubled":  {"undoStackLimit=200\n[View]\nx=1\nx=1\n", ReasonUnreadable},
		"a group doubled":      {"undoStackLimit=200\n[View]\nx=1\n[Other]\n[View]\ny=1\n", ReasonUnreadable},
		"a line of no meaning": {"undoStackLimit=200\n[View]\nword\n", ReasonUnreadable},
		"a byte order mark":    {"\xEF\xBB\xBFundoStackLimit=200\n", ReasonUnreadable},
		"not UTF-8":            {"undoStackLimit=200\nx=\xff\n", ReasonUnreadable},
		"over the size limit":  {"undoStackLimit=200\n#" + strings.Repeat("x", fileLimit), ReasonUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			putSettings(t, home, kritaLinux, tc.file)
			values, issues := catalog.Capture(home, "linux", kritaApps, nil)
			if len(issues) == 0 || issues[0].Reason != tc.reason {
				t.Fatalf("captured %+v, issues %+v", values, issues)
			}
			for _, v := range values {
				if v.ID == setting.ID {
					t.Fatalf("captured %+v", v)
				}
			}
			if r, change := catalog.Inspect(home, "linux", kritaApps, setting); change != nil || r.Reason != ReasonUnreadable {
				t.Fatalf("plan gives %+v", r)
			}
			at := bindingFor(home, catalog["apps.krita"].PortableSettings[setting.ID].Targets["linux"])
			if err := catalog.Execute(home, "linux", Change{Setting: setting, Binding: at}, false, false); err == nil {
				t.Fatal("it was written")
			}
			if data, _ := os.ReadFile(filepath.Join(home, kritaLinux)); string(data) != tc.file {
				t.Fatalf("the file became %q", data)
			}
		})
	}
	if runtime.GOOS == "windows" {
		return // a symbolic link needs a privilege there
	}
	home := t.TempDir()
	putSettings(t, home, "elsewhere", "undoStackLimit=200\n")
	path := filepath.Join(home, kritaLinux)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "elsewhere"), path); err != nil {
		t.Fatal(err)
	}
	if values, issues := catalog.Capture(home, "linux", kritaApps, nil); len(values) != 0 || len(issues) != 1 || issues[0].Reason != ReasonUnreadable {
		t.Fatalf("a link gave %+v, %+v", values, issues)
	}
}

// Only for a distribution's package has a run with the real app shown that Krita
// takes a file that Endstate made. Elsewhere Krita makes it first.
func TestKritaGetsANewFileOnlyFromTheDistribution(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	catalog, setting := shippedCatalog(t), kritaSetting("history.undoLimit", "50")
	windows := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "KDE.Krita"}}}
	for name, tc := range map[string]struct {
		apps           []manifest.App
		platform, file string
		creates        bool
	}{
		"Windows":              {windows, "windows", kritaWindows, false},
		"Flatpak":              {kritaApps, "linux", kritaLinux, false},
		"distribution package": {kritaPackage, "linux", kritaPersonal, true},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			r, change := catalog.Inspect(home, tc.platform, tc.apps, setting)
			if tc.creates != (change != nil && change.Created) || !tc.creates && (r.Status != "skipped" || r.Reason != ReasonMigrationPending) {
				t.Fatalf("without a file: %+v, %+v", r, change)
			}
			// The file is there at the check and gone at the write.
			putSettings(t, home, tc.file, "other=1\n")
			if r, change = catalog.Inspect(home, tc.platform, tc.apps, setting); change == nil {
				t.Fatalf("with a file: %+v", r)
			}
			path := filepath.Join(home, tc.file)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := catalog.Execute(home, tc.platform, *change, false, false); !IsConflict(err) {
				t.Errorf("the file went away: %v", err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("it was made: %v", err)
			}
		})
	}
}

// Each number is carried up to its bounds and not beyond, from a file and to one.
func TestKritaNumbersEndAtTheirBounds(t *testing.T) {
	catalog := shippedCatalog(t)
	bounds := map[string][2]int64{
		"cursor.shape": {0, 8}, "cursor.outline": {0, 3}, "window.documentMode": {0, 1},
		"files.autoSaveSeconds": {0, 86400}, "history.undoLimit": {0, 1000}, "canvas.checkerSize": {1, 256},
	}
	for id, def := range catalog["apps.krita"].PortableSettings {
		limit, known := bounds[id]
		if known != (def.Type == "integer") {
			t.Errorf("%s is of type %s", id, def.Type)
		}
		if !known {
			continue
		}
		for value, carried := range map[int64]bool{limit[0] - 1: false, limit[0]: true, limit[1]: true, limit[1] + 1: false} {
			home, text := t.TempDir(), strconv.FormatInt(value, 10)
			file := def.Targets["linux"].Key + "=" + text + "\n"
			putSettings(t, home, kritaLinux, file)
			values, issues := catalog.Capture(home, "linux", kritaApps, nil)
			if carried && (len(issues) != 0 || len(values) != 1 || values[0].ID != id || string(values[0].Value) != text) ||
				!carried && (len(values) != 0 || len(issues) != 1 || issues[0].Reason != ReasonNotCarried) {
				t.Errorf("%s of %s: captured %+v, issues %+v", id, text, values, issues)
			}
			if !carried {
				// A value in the file that is out of bounds stays as it is.
				r, change := catalog.Inspect(home, "linux", kritaApps, kritaSetting(id, strconv.FormatInt(limit[0], 10)))
				if change != nil || r.Reason != ReasonUnreadable {
					t.Errorf("%s of %s: plan gives %+v", id, text, r)
				}
			}
			putSettings(t, home, kritaLinux, "other=1\n")
			r, change := catalog.Inspect(home, "linux", kritaApps, kritaSetting(id, text))
			if carried != (change != nil) || !carried && r.Reason != "invalid_setting" {
				t.Errorf("%s to %s: plan gives %+v", id, text, r)
			}
			if change != nil {
				if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
					t.Errorf("%s to %s: %v", id, text, err)
				}
				if data, _ := os.ReadFile(filepath.Join(home, kritaLinux)); string(data) != file+"other=1\n" {
					t.Errorf("%s to %s: wrote %q", id, text, data)
				}
			}
		}
	}
}
