// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func planForRows(t *testing.T, manifestText string) *PlanResult {
	t.Helper()
	raw, envErr := RunPlan(PlanFlags{Manifest: writeTempManifest(t, manifestText)})
	if envErr != nil {
		t.Fatalf("RunPlan: %+v", envErr)
	}
	return raw.(*PlanResult)
}

// A plan has one row for each entry that a restore can write, with and without
// a module, and says what the entry does.
func TestRunPlan_ListsEveryRestoreEntry(t *testing.T) {
	config := t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", config)
	const text = `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./configs/alpha/a.json", "target": "$ENDSTATE_TEST_CONFIG/alpha/../alpha/a.json", "fromModule": "apps.alpha" },
    { "type": "append", "source": "./own/lines.txt", "target": "$ENDSTATE_TEST_CONFIG/lines.txt" },
    { "type": "delete-glob", "target": "$ENDSTATE_TEST_CONFIG/cache", "pattern": "*.tmp" },
    { "type": "registry-set", "key": "HKCU\\Software\\Demo", "valueName": "Theme", "valueType": "REG_SZ", "data": "dark" }
  ]
}`
	want := []RestoreEntryRow{
		{Type: "copy", Target: filepath.Join(config, "alpha", "a.json"), Source: "./configs/alpha/a.json", ClaimedModule: "apps.alpha"},
		{Type: "append", Target: filepath.Join(config, "lines.txt"), Source: "./own/lines.txt"},
		{Type: "delete-glob", Target: filepath.Join(config, "cache"), Pattern: "*.tmp"},
		{Type: "registry-set", Target: `HKCU\Software\Demo\Theme`, Key: `HKCU\Software\Demo`, ValueName: "Theme", ValueType: "REG_SZ", Data: "dark"},
	}
	t.Run("driver lane", func(t *testing.T) {
		withMockDriver(&mockDriver{}, func() {
			if got := planForRows(t, text).RestoreEntries; !reflect.DeepEqual(got, want) {
				t.Errorf("rows = %+v\nwant   %+v", got, want)
			}
		})
	})
	t.Run("realizer lane", func(t *testing.T) {
		withRealizerAndBrew(&fakeRealizer{}, nil, func() {
			if got := planForRows(t, text).RestoreEntries; !reflect.DeepEqual(got, want) {
				t.Errorf("rows = %+v\nwant   %+v", got, want)
			}
		})
	})
}

// Each entry of a schema 2 legacy lane writes its own target, so each is a row.
func TestRestoreEntryRows_EachEntryOfALegacyLane(t *testing.T) {
	config := t.TempDir()
	mf := &manifest.Manifest{Version: 2, LegacyConfigLanes: []manifest.LegacyConfigLane{{CaptureID: "legacy-alpha", ModuleID: "apps.alpha", PayloadRoot: "configs/alpha"}}}
	var want []RestoreEntryRow
	for _, name := range []string{"a.json", "b.json"} {
		source, target := "./configs/alpha/"+name, filepath.Join(config, name)
		mf.Restore = append(mf.Restore, manifest.RestoreEntry{Source: source, Target: target, FromModule: "apps.alpha", LegacyCaptureID: "legacy-alpha"})
		want = append(want, RestoreEntryRow{Type: "copy", Target: target, Source: source, ClaimedModule: "apps.alpha"})
	}
	if got := restoreEntryRows(mf, "manifest.jsonc", nil); !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %+v\nwant   %+v", got, want)
	}
}

// The rows are those of the entries that apply runs on this system, also when
// the setup was saved on another one. An older save names its module only by
// the folder of its source, and the catalogue has another target for it here.
func TestRunPlan_RowsFollowTheHostAndTheSourceFolder(t *testing.T) {
	config := t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", config)
	placeOnHostOS(t, "linux")
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{
			"apps.alpha": {ID: "apps.alpha", Platforms: map[string]modules.PlatformVariant{"linux": {
				Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/alpha/a.json", Target: "$ENDSTATE_TEST_CONFIG/alpha/a.json"}},
			}}},
			"apps.beta": {ID: "apps.beta"},
		}, nil
	}
	withRealizerAndBrew(&fakeRealizer{}, nil, func() {
		got := planForRows(t, `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./configs/alpha/a.json", "target": "%APPDATA%\\Alpha\\a.json", "fromModule": "apps.alpha" },
    { "type": "copy", "source": "./own/b.json", "target": "%APPDATA%\\Own\\b.json" },
    { "type": "copy", "source": "./configs/beta/b.json", "target": "$ENDSTATE_TEST_CONFIG/beta/b.json" }
  ]
}`).RestoreEntries
		rows := map[string]string{}
		for _, row := range got {
			rows[row.Target] = row.Module + "|" + row.ClaimedModule
		}
		want := map[string]string{
			filepath.Join(config, "alpha", "a.json"): "apps.alpha|",
			filepath.Join(config, "beta", "b.json"):  "|apps.beta",
		}
		if len(got) != 2 || !reflect.DeepEqual(rows, want) {
			t.Errorf("rows = %+v, want targets %v", got, want)
		}
	})
}

// A file of a module that installs a Flatpak goes to the person's configuration
// directory when another package provides the app. The row names both places for
// exactly the entries that a restore moves.
func TestRunPlan_RowNamesBothPlacesOfAFlatpakApp(t *testing.T) {
	placeOnHostOS(t, "linux")
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	const folder = "~/.var/app/org.example.Demo/config/"
	variant := func(driver string, targets ...string) map[string]modules.PlatformVariant {
		v := modules.PlatformVariant{Install: &modules.PlatformInstall{Driver: driver, Ref: "org.example.Demo"}}
		for _, target := range targets {
			v.Restore = append(v.Restore, modules.RestoreDef{Type: "copy", Source: "./payload/apps/demo/file", Target: target})
		}
		return map[string]modules.PlatformVariant{"linux": v}
	}
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{
			"apps.demo":  {ID: "apps.demo", Platforms: variant("flatpak", folder+"demo/a.json", "~/.local/share/demo/b.json")},
			"apps.plain": {ID: "apps.plain", Platforms: variant("", folder+"plain/a.json")},
		}, nil
	}
	const text = `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./configs/demo/file", "target": "~/.config/x", "fromModule": "apps.demo" },
    { "type": "copy", "source": "./configs/plain/file", "target": "~/.config/x", "fromModule": "apps.plain" },
    { "type": "copy", "source": "./configs/demo/own", "target": "` + folder + `demo/own.json" }
  ]
}`
	for name, elsewhere := range map[string]bool{"default directory": false, "own directory": true} {
		t.Run(name, func(t *testing.T) {
			home, xdg := t.TempDir(), ""
			personal := filepath.Join(home, ".config")
			if elsewhere {
				if runtime.GOOS == "windows" {
					t.Skip("a Windows path is not a Linux configuration directory")
				}
				xdg = t.TempDir()
				personal = xdg
			}
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", xdg)
			withRealizerAndBrew(&fakeRealizer{}, nil, func() {
				rows := map[string]string{}
				for _, row := range planForRows(t, text).RestoreEntries {
					rows[row.Target] = row.OtherTarget
				}
				inFlatpak := filepath.Join(home, ".var", "app", "org.example.Demo", "config")
				want := map[string]string{
					filepath.Join(inFlatpak, "demo", "a.json"):               filepath.Join(personal, "demo", "a.json"),
					filepath.Join(home, ".local", "share", "demo", "b.json"): "",
					filepath.Join(inFlatpak, "plain", "a.json"):              "",
					filepath.Join(inFlatpak, "demo", "own.json"):             "",
				}
				if !reflect.DeepEqual(rows, want) {
					t.Errorf("other targets = %v\nwant            %v", rows, want)
				}
			})
		})
	}
}

func TestRunPlan_NoRowsWithoutRestoreEntries(t *testing.T) {
	withMockDriver(&mockDriver{}, func() {
		encoded, err := json.Marshal(planForRows(t, `{ "version": 1, "name": "demo", "apps": [] }`))
		if err != nil || strings.Contains(string(encoded), "restoreEntries") {
			t.Errorf("plan = %s, %v", encoded, err)
		}
	})
}
