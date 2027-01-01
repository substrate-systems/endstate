// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A plain INI file without any section uses the ini format, which keeps its byte
// order mark.
func TestINIFileWithoutASection(t *testing.T) {
	target := modules.SettingTarget{Format: "ini", File: "app.conf", Key: "wrap"}
	catalog := Catalog{"apps.app": {ID: "apps.app", Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Ref: "app", Driver: "flatpak"}}},
		PortableSettings: map[string]modules.PortableSettingDef{"wrap": {Type: "boolean", Targets: map[string]modules.SettingTarget{"linux": target}}}}}
	apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "app"}}}
	setting := manifest.PortableSetting{AppID: "app", ModuleID: "apps.app", ID: "wrap", SourceOS: "linux", Value: json.RawMessage("true")}
	for before, after := range map[string]string{
		"\xEF\xBB\xBF; a\r\nwrap=false\r\n": "\xEF\xBB\xBF; a\r\nwrap=true\r\n",
		"other=1":                           "wrap=true\nother=1",
	} {
		home := t.TempDir()
		putSettings(t, home, "app.conf", before)
		changes := applyAll(t, catalog, home, apps, []manifest.PortableSetting{setting})
		if data, _ := os.ReadFile(filepath.Join(home, "app.conf")); string(data) != after {
			t.Errorf("%q became %q", before, data)
		}
		undoAll(t, catalog, home, changes)
		if data, _ := os.ReadFile(filepath.Join(home, "app.conf")); string(data) != before {
			t.Errorf("%q came back as %q", before, data)
		}
	}
	home := t.TempDir()
	putSettings(t, home, "app.conf", "wrap= true\n")
	if values, issues := catalog.Capture(home, "linux", apps, nil); len(values) != 0 || len(issues) != 1 || issues[0].Reason != ReasonNotCarried {
		t.Errorf("a padded value gave %+v, %+v", values, issues)
	}
}

// Blank space around a value stops only a KConfig target and an ini target
// without a section. A value in a section of a plain INI file, such as one of
// OBS Studio, is read as before.
func TestINIValueInASectionMayHaveBlanksAroundIt(t *testing.T) {
	catalog, home := shippedCatalog(t), t.TempDir()
	putSettings(t, home, ".var/app/com.obsproject.Studio/config/obs-studio/user.ini", "[BasicWindow]\nSysTrayEnabled= true \n")
	apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": "com.obsproject.Studio"}}}
	values, issues := catalog.Capture(home, "linux", apps, nil)
	if len(issues) != 0 || len(values) != 1 || values[0].ID != "tray.show" || strings.TrimSpace(string(values[0].Value)) != "true" {
		t.Errorf("captured %+v, issues %+v", values, issues)
	}
}

// A choice with blanks around it is the same word. A write and its undo keep the blanks.
func TestAChoiceInASectionMayHaveBlanksAroundIt(t *testing.T) {
	const file, before = "AppData/Roaming/example/example.ini", "[View]\nTheme= \tdark \nSize=2\n"
	catalog, home := Catalog{"apps.example": &modules.Module{ID: "apps.example", Matches: modules.MatchCriteria{Winget: []string{"Example.App"}},
		PortableSettings: map[string]modules.PortableSettingDef{"view.theme": {Type: "choice", Values: []string{"dark", "light"},
			Targets: map[string]modules.SettingTarget{"windows": {Format: "ini", File: file, Section: "View", Key: "Theme"}}}}}}, t.TempDir()
	putSettings(t, home, file, before)
	apps := []manifest.App{{ID: "app", Installed: true, Refs: map[string]string{"windows": "Example.App"}}}
	values, issues := catalog.Capture(home, "windows", apps, nil)
	if len(issues) != 0 || len(values) != 1 || string(values[0].Value) != `"dark"` {
		t.Fatalf("captured %+v, issues %+v", values, issues)
	}
	if same := catalog.InspectAll(home, "windows", apps, values); len(same) != 1 || same[0].Status != "present" {
		t.Errorf("the same word is a difference: %+v", same)
	}
	values[0].Value = json.RawMessage(`"light"`)
	rows := catalog.InspectAll(home, "windows", apps, values)
	if len(rows) != 1 || rows[0].Change == nil {
		t.Fatalf("no change: %+v", rows)
	}
	for _, step := range []struct {
		undo bool
		want string
	}{{false, strings.Replace(before, "dark", "light", 1)}, {true, before}} {
		if err := catalog.Execute(home, "windows", *rows[0].Change, step.undo, false); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(filepath.Join(home, file)); err != nil || string(got) != step.want {
			t.Errorf("undo %v: the file has %q (%v), want %q", step.undo, got, err, step.want)
		}
	}
}
