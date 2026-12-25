// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A config set is one row. The catalogue decides what it writes, so the row names the
// module when the catalogue has it.
func TestRestoreRowsOfConfigSets(t *testing.T) {
	mf := &manifest.Manifest{Version: 2, ConfigCaptures: []manifest.ConfigCapture{
		{CaptureID: "capture-a", ModuleID: "apps.alpha", ConfigSetID: "settings", PayloadRoot: "configs/capture-a"},
		{CaptureID: "capture-b", ModuleID: "apps.beta", ConfigSetID: "settings", PayloadRoot: "configs/capture-b"},
	}}
	yes, no := true, false
	want := []RestoreEntryRow{
		{Type: "config-set", Source: "configs/capture-a", CaptureID: "capture-a", ConfigSetID: "settings", Module: "apps.alpha", Selected: &yes},
		{Type: "config-set", Source: "configs/capture-b", CaptureID: "capture-b", ConfigSetID: "settings", ClaimedModule: "apps.beta", Selected: &no},
	}
	selection := &restoreSelection{captures: map[string]bool{"capture-a": true, "capture-b": false}}
	owners := newRestoreEntryOwners(map[string]*modules.Module{"apps.alpha": {ID: "apps.alpha"}}, "manifest.jsonc", "")
	if got := hostRestoreRows(mf, owners, selection); !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %+v\nwant   %+v", got, want)
	}
}

// The homeManager configuration is one row. Each file that its settings declare is a row
// too.
func TestRunPlan_ListsTheHomeManagerConfiguration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // Home Manager does not read it
	secret := filepath.Join(t.TempDir(), "example-secret")
	putFile(t, secret, "example-content")
	configuration := func(source string) RestoreEntryRow {
		return RestoreEntryRow{Type: "home-manager", Source: source}
	}
	for name, test := range map[string]struct {
		homeManager string
		want        []RestoreEntryRow
	}{
		"flake":  {`{ "flake": "github:example/home#demo" }`, []RestoreEntryRow{configuration("github:example/home#demo")}},
		"config": {`{ "config": "./home.nix" }`, []RestoreEntryRow{configuration("./home.nix")}},
		"settings": {`{ "settings": { "files": { "~/.demorc": "./demorc", ".config/demo/a": "./a", "${xdg.config}/demo/x": "./x" } } }`, []RestoreEntryRow{
			configuration(""),
			{Type: "home-manager-file", Target: filepath.Join(home, ".config", "demo", "x"), Source: "./x"},
			{Type: "home-manager-file", Target: filepath.Join(home, ".config", "demo", "a"), Source: "./a"},
			{Type: "home-manager-file", Target: filepath.Join(home, ".demorc"), Source: "./demorc"},
		}},
		// A secret with a variable places no file. The row of another one names only the place.
		"secrets": {`{ "settings": { "files": { ".demorc": "./demorc" } }, "secrets": [
			{ "name": "~/.shellrc", "path": "` + filepath.ToSlash(secret) + `" }, { "name": "token", "path": "/example/token", "env": "EXAMPLE_TOKEN_FILE" },
			{ "name": "/.config/demo/${xdg.config}", "path": "~/private/key" } ] }`, []RestoreEntryRow{
			configuration(""),
			{Type: "home-manager-file", Target: filepath.Join(home, ".demorc"), Source: "./demorc"},
			{Type: "home-manager-file", Target: filepath.Join(home, ".config", "demo", "${xdg.config}")},
			{Type: "home-manager-file", Target: filepath.Join(home, ".shellrc")},
		}},
		"secrets of a home.nix": {`{ "config": "./home.nix", "secrets": [{ "name": ".demorc", "path": "/example/demorc" }] }`, []RestoreEntryRow{
			configuration("./home.nix"), {Type: "home-manager-file", Target: filepath.Join(home, ".demorc")},
		}},
		// Nothing makes a configuration, so nothing comes.
		"secrets alone": {`{ "secrets": [{ "name": ".demorc", "path": "/example/demorc" }] }`, nil},
		"nothing":       {`{}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			text := `{ "version": 1, "name": "demo", "apps": [], "homeManager": ` + test.homeManager + ` }`
			for goos, want := range map[string][]RestoreEntryRow{"linux": test.want, "darwin": test.want, "windows": nil} {
				placeOnHostOS(t, goos)
				withMockDriver(&mockDriver{}, func() {
					rows := planForRows(t, text).RestoreEntries
					if !reflect.DeepEqual(rows, want) {
						t.Errorf("%s: rows = %+v\nwant   %+v", goos, rows, want)
					}
					if text, _ := json.Marshal(rows); strings.Contains(string(text), "example-secret") || strings.Contains(string(text), "example-content") || strings.Contains(string(text), "token") {
						t.Errorf("%s: a row names a secret: %s", goos, text)
					}
				})
			}
		})
	}
}

// A row says when its source is a folder of the setup, because the restore then writes
// everything in it. A source outside the setup is not looked at.
func TestRunPlan_SaysWhichSourceIsAFolder(t *testing.T) {
	outside := t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", outside)
	path := writeTempManifest(t, `{ "version": 1, "name": "demo", "apps": [], "restore": [
  { "type": "copy", "source": "./own/themes", "target": "$ENDSTATE_TEST_CONFIG/themes" },
  { "type": "copy", "source": "./own/a.json", "target": "$ENDSTATE_TEST_CONFIG/a.json" },
  { "type": "copy", "source": "$ENDSTATE_TEST_CONFIG", "target": "$ENDSTATE_TEST_CONFIG/b" },
  { "type": "copy", "source": "./own/missing", "target": "$ENDSTATE_TEST_CONFIG/c" },
  { "type": "delete-glob", "target": "$ENDSTATE_TEST_CONFIG/cache", "pattern": "*.tmp" }
]}`)
	own := filepath.Join(filepath.Dir(path), "own")
	if err := os.MkdirAll(filepath.Join(own, "themes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "a.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	withMockDriver(&mockDriver{}, func() {
		raw, envErr := RunPlan(PlanFlags{Manifest: path})
		if envErr != nil {
			t.Fatalf("RunPlan: %+v", envErr)
		}
		rows := raw.(*PlanResult).RestoreEntries
		if len(rows) != 5 {
			t.Fatalf("rows = %+v, want five", rows)
		}
		for i, row := range rows {
			if want := i == 0; row.Folder != want {
				t.Errorf("folder of %q = %t, want %t", row.Source, row.Folder, want)
			}
		}
	})
}

// A preview lists what the filter leaves out as well.
func TestPreviewListsWhatTheFilterLeavesOut(t *testing.T) {
	for filter, want := range map[string]map[string]bool{
		"":                       {"apps.ripgrep": true, "apps.sibling": true, "home-manager": true, "home-manager-file": true},
		"apps.sibling":           {"apps.ripgrep": false, "apps.sibling": true, "home-manager": false, "home-manager-file": false},
		"apps.sibling,_manifest": {"apps.ripgrep": false, "apps.sibling": true, "home-manager": true, "home-manager-file": true},
	} {
		setup := newHomeFilterSetup(t)
		result, err := setup.apply(filter, true)
		if err != nil {
			t.Fatalf("filter %q: %+v", filter, err)
		}
		got := map[string]bool{}
		for _, row := range result.RestoreEntries {
			key := row.Module + row.ClaimedModule
			if key == "" {
				key = row.Type
			}
			if row.Selected == nil {
				t.Fatalf("filter %q: %s has no selected", filter, key)
			}
			got[key] = *row.Selected
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("filter %q: selected = %v, want %v", filter, got, want)
		}
	}
}

// Apply, restore and rebuild give the rows of the plan, with the selection. The catalogue
// confirms the target of one entry, so only that one has a module.
func TestRestoreListInApplyRestoreAndRebuild(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{
			"apps.alpha": {ID: "apps.alpha", Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/alpha/a", Target: "$ENDSTATE_TEST_CONFIG/a"}}},
			"apps.beta":  {ID: "apps.beta"},
		}, nil
	}
	config := t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", config)
	path := writeTempManifest(t, `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./configs/alpha/a", "target": "$ENDSTATE_TEST_CONFIG/a", "fromModule": "apps.alpha" },
    { "type": "copy", "source": "./configs/beta/b", "target": "$ENDSTATE_TEST_CONFIG/b", "fromModule": "apps.beta" },
    { "type": "copy", "source": "./own/c", "target": "$ENDSTATE_TEST_CONFIG/c" }
  ]
}`)
	for _, name := range []string{"configs/alpha/a", "configs/beta/b", "own/c"} {
		file := filepath.Join(filepath.Dir(path), filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	yes, no := true, false
	want := []RestoreEntryRow{
		{Type: "copy", Target: filepath.Join(config, "a"), Source: "./configs/alpha/a", Module: "apps.alpha", Selected: &yes},
		{Type: "copy", Target: filepath.Join(config, "b"), Source: "./configs/beta/b", ClaimedModule: "apps.beta", Selected: &no},
		{Type: "copy", Target: filepath.Join(config, "c"), Source: "./own/c", Selected: &no},
	}
	const filter = "apps.alpha"
	for name, run := range map[string]func() ([]RestoreEntryRow, *envelope.Error){
		"apply": func() ([]RestoreEntryRow, *envelope.Error) {
			raw, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, RestoreFilter: filter})
			result, _ := raw.(*ApplyResult)
			if result == nil {
				return nil, err
			}
			return result.RestoreEntries, err
		},
		"restore": func() ([]RestoreEntryRow, *envelope.Error) {
			raw, err := RunRestore(RestoreFlags{Manifest: path, DryRun: true, EnableRestore: true, RestoreFilter: filter})
			result, _ := raw.(*RestoreData)
			if result == nil {
				return nil, err
			}
			return result.RestoreEntries, err
		},
		"rebuild": func() ([]RestoreEntryRow, *envelope.Error) {
			raw, err := RunRebuild(RebuildFlags{From: path, DryRun: true, RestoreFilter: filter})
			result, _ := raw.(*RebuildResult)
			if result == nil {
				return nil, err
			}
			return result.RestoreEntries, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			withMockDriver(&mockDriver{}, func() {
				got, err := run()
				if err != nil {
					t.Fatalf("%+v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("rows = %+v\nwant   %+v", got, want)
				}
			})
		})
	}
}
