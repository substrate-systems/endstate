// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestPreferenceFileRoundTrip(t *testing.T) {
	apps := []manifest.App{{ID: "pad", Driver: "flatpak", Refs: map[string]string{"linux": "pad"}}}
	setting := manifest.PortableSetting{AppID: "pad", ModuleID: "apps.pad", ID: "wrap", SourceOS: "windows", Value: json.RawMessage("true")}
	for _, tc := range []struct{ name, format, section, before, after string }{
		{"INI padding", "ini", "View",
			"[View]\nwrap= false\t", "[View]\nwrap= true\t"},
		{"JSONC byte order mark", "jsonc", "",
			"\ufeff{\r\n  \"wrap\": false, // keep\r\n}", "\ufeff{\r\n  \"wrap\": true, // keep\r\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			target := modules.SettingTarget{Format: tc.format, File: "prefs", Section: tc.section, Key: "wrap"}
			def := modules.PortableSettingDef{Type: "boolean", Targets: map[string]modules.SettingTarget{"linux": target, "windows": target}}
			catalog := Catalog{"apps.pad": {
				ID: "apps.pad", Platforms: map[string]modules.PlatformVariant{"linux": {Install: &modules.PlatformInstall{Driver: "flatpak", Ref: "pad"}}},
				PortableSettings: map[string]modules.PortableSettingDef{"wrap": def},
			}}
			check := func(want string) {
				t.Helper()
				if data, err := os.ReadFile(filepath.Join(home, target.File)); err != nil || string(data) != want {
					t.Errorf("got %q (%v), want %q", data, err, want)
				}
			}
			putSettings(t, home, target.File, tc.before)
			changes := applyAll(t, catalog, home, apps, []manifest.PortableSetting{setting})
			check(tc.after)
			if r, change := catalog.Inspect(home, "linux", apps, setting); r.Status != "present" || change != nil {
				t.Errorf("second run: %+v", r)
			}
			undoAll(t, catalog, home, changes)
			check(tc.before)
		})
	}
}
