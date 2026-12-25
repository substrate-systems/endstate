// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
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
	if got, _ := restoreEntryRows(mf, newRestoreEntryOwners(nil, "manifest.jsonc", ""), nil); !reflect.DeepEqual(got, want) {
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

// A restore on its own installs nothing and moves no file, so its row has one place.
func TestRunRestore_RowNamesOnlyThePlaceThatItWrites(t *testing.T) {
	placeOnHostOS(t, "linux")
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "ENDSTATE_ROOT"} {
		t.Setenv(name, home)
	}
	const target = "~/.var/app/org.example.Demo/config/demo/a.json"
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{"apps.demo": {ID: "apps.demo", Platforms: map[string]modules.PlatformVariant{"linux": {
			Install: &modules.PlatformInstall{Driver: "flatpak", Ref: "org.example.Demo"},
			Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/a.json", Target: target}},
		}}}}, nil
	}
	path := writeTempManifest(t, `{ "version": 1, "name": "demo", "apps": [],
  "restore": [{ "type": "copy", "source": "./configs/demo/a.json", "target": "`+target+`", "fromModule": "apps.demo", "optional": true }] }`)
	raw, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, DryRun: true})
	if envErr != nil {
		t.Fatalf("RunRestore: %+v", envErr)
	}
	want := filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(target, "~/")))
	if rows := raw.(*RestoreData).RestoreEntries; len(rows) != 1 || rows[0].Target != want || rows[0].OtherTarget != "" {
		t.Errorf("rows = %+v, want one that writes only %s", rows, want)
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

// For a setup in an archive the entries of the archive say what is a folder. What lies
// beside the archive says nothing.
func TestRestoreEntryRows_FoldersOfAnArchive(t *testing.T) {
	folder := t.TempDir()
	writeTree(t, folder, map[string]string{
		"manifest.jsonc": "{}", "own/themes/deep/a.json": "{}", "own/single": "x", "own/single.d/b": "x", "configs/demo/a.json": "{}",
	})
	archive := zipFolder(t, folder)
	beside := filepath.Dir(archive)
	writeTree(t, beside, map[string]string{"own/single/c": "x", "own/beside/c": "x"})
	if err := os.Symlink(t.TempDir(), filepath.Join(beside, "configs")); err != nil {
		t.Logf("no link beside the archive: %v", err)
	}
	t.Setenv("ENDSTATE_TEST_CONFIG", t.TempDir())
	catalog := map[string]*modules.Module{"apps.demo": {
		ID: "apps.demo", Restore: []modules.RestoreDef{{Type: "copy", Target: "$ENDSTATE_TEST_CONFIG/demo"}},
	}}

	mf := &manifest.Manifest{Version: 2, ConfigCaptures: []manifest.ConfigCapture{{CaptureID: "demo", ModuleID: "apps.demo", PayloadRoot: "configs/demo"}}}
	want := map[string]bool{
		"./own/themes": true, "own/themes/deep/": true, "./own/single": false, "./own/beside": false, "./own/missing": false,
		"../own/themes": false, "./configs/demo": true, "configs/demo": true,
	}
	for _, source := range slices.Sorted(maps.Keys(want)) {
		if source != "configs/demo" { // the config set
			mf.Restore = append(mf.Restore, manifest.RestoreEntry{Type: "copy", Source: source, Target: "$ENDSTATE_TEST_CONFIG/demo", FromModule: "apps.demo"})
		}
	}
	rows := hostRestoreRows(mf, newRestoreEntryOwners(catalog, archive, ""), nil)
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v", rows)
	}
	for _, row := range rows {
		if row.Folder != want[row.Source] {
			t.Errorf("%s: folder = %t, want %t", row.Source, row.Folder, want[row.Source])
		}
		if inside := row.Source != "../own/themes"; (row.Module != "") != inside {
			t.Errorf("%s: module = %q, want one: %t", row.Source, row.Module, inside)
		}
	}
}

// The archive is the setup, and a link beside it is no part of it. plan and apply say the
// same of its entries, and the preview and the run fail for a source that is only there.
func TestALinkBesideAnArchiveIsNoSource(t *testing.T) {
	withMockDriver(&mockDriver{}, func() { testALinkBesideAnArchive(t) })
}

func testALinkBesideAnArchive(t *testing.T) {
	folder, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(emptyHome(t), "demo.json")
	t.Setenv("ENDSTATE_TEST_CONFIG", target)
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	writeRepoFile(t, root, "modules/apps/demo/module.jsonc", `{ "id": "apps.demo", "displayName": "Demo", "matches": { "winget": ["Example.Demo"] },
  "restore": [{ "type": "copy", "source": "./payload/apps/demo/a.json", "target": "$ENDSTATE_TEST_CONFIG" }] }`)
	writeTree(t, folder, map[string]string{"configs/demo/a.json": "saved", "manifest.jsonc": `{ "version": 1, "name": "demo", "apps": [], "restore": [
  { "type": "copy", "source": "./configs/demo/a.json", "target": "$ENDSTATE_TEST_CONFIG", "fromModule": "apps.demo" }] }`})
	writeTree(t, outside, map[string]string{"demo/a.json": "another"})
	archive := zipFolder(t, folder)
	if err := os.Symlink(outside, filepath.Join(filepath.Dir(archive), "configs")); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}
	for _, filter := range []string{"", "apps.demo", "_manifest"} {
		raw, err := RunPlan(PlanFlags{Manifest: archive, RestoreFilter: filter})
		if err != nil {
			t.Fatal(err)
		}
		planned := raw.(*PlanResult).RestoreEntries
		if len(planned) != 1 || planned[0].Module != "apps.demo" || planned[0].SourceLeadsTo != "" {
			t.Fatalf("filter %q: plan has %+v", filter, planned)
		}
		for _, dry := range []bool{true, false} {
			raw, err := RunApply(ApplyFlags{Manifest: archive, EnableRestore: true, RestoreFilter: filter, DryRun: dry, NoBootstrap: true})
			result, ok := raw.(*ApplyResult)
			if !ok {
				t.Fatalf("filter %q, dry run %t: %+v", filter, dry, err)
			}
			if !reflect.DeepEqual(result.RestoreEntries[0].Module, planned[0].Module) || result.RestoreEntries[0].SourceLeadsTo != "" {
				t.Errorf("filter %q, dry run %t: apply has %+v, and plan %+v", filter, dry, result.RestoreEntries, planned)
			}
			var items []restore.RestoreResult
			if result.ConfigResultFields != nil {
				items = result.RestoreItems
			}
			if filter == "_manifest" {
				if len(items) != 0 {
					t.Errorf("dry run %t: the filter selects no entry, but %+v", dry, items)
				}
			} else if len(items) != 1 || items[0].Status != "failed" || !strings.Contains(items[0].Error, "beside the archive") {
				t.Errorf("filter %q, dry run %t: items = %+v", filter, dry, items)
			}
			if _, err := os.Lstat(target); err == nil {
				t.Fatalf("filter %q, dry run %t: the target was written", filter, dry)
			}
		}
	}
}

// A source inside the setup can lead out of it through a link. Its row names the place and
// no module, so a filter brings the entry only with the reserved word, as for a source that
// is written as one outside.
func TestRestoreEntryRows_SourceBehindALink(t *testing.T) {
	outside := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(outside); err != nil {
		t.Fatal(err)
	} else {
		outside = resolved
	}
	writeTree(t, outside, map[string]string{"a.json": "{}", "themes/b": "x"})
	target := filepath.Join(emptyHome(t), "demo")
	root := t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("ENDSTATE_TEST_CONFIG", target)
	writeRepoFile(t, root, "modules/apps/demo/module.jsonc", `{ "id": "apps.demo", "displayName": "Demo", "matches": { "winget": ["Example.Demo"] },
  "restore": [{ "type": "copy", "source": "./payload/apps/demo/a.json", "target": "$ENDSTATE_TEST_CONFIG" }] }`)
	path := writeTempManifest(t, `{ "version": 1, "name": "demo", "apps": [], "homeManager": { "settings": { "files": { ".demorc": "./away/a.json" } } }, "restore": [
  { "type": "copy", "source": "./configs/demo/a.json", "target": "$ENDSTATE_TEST_CONFIG", "fromModule": "apps.demo" },
  { "type": "copy", "source": "./linked.json", "target": "$ENDSTATE_TEST_CONFIG", "fromModule": "apps.demo" },
  { "type": "copy", "source": "./away/themes", "target": "$ENDSTATE_TEST_CONFIG", "fromModule": "apps.demo" },
  { "type": "copy", "source": "./share/x", "target": "$ENDSTATE_TEST_CONFIG", "fromModule": "apps.demo" },
  { "type": "copy", "source": "`+filepath.ToSlash(outside)+`", "target": "$ENDSTATE_TEST_CONFIG", "fromModule": "apps.demo" }
]}`)
	setup := filepath.Dir(path)
	writeTree(t, setup, map[string]string{"configs/demo/a.json": "{}"})
	share := "//server.invalid/share"
	if runtime.GOOS == "windows" {
		share = `\\server.invalid\share`
	}
	for at, to := range map[string]string{"linked.json": filepath.Join(outside, "a.json"), "away": outside, "share": share} {
		if err := os.Symlink(to, filepath.Join(setup, at)); err != nil {
			t.Skipf("symlinks unavailable on this host: %v", err)
		}
	}
	type mark struct{ LeadsTo, Module, Claimed string }
	want := map[string]mark{
		"./configs/demo/a.json":   {"", "apps.demo", ""},
		"./linked.json":           {filepath.Join(outside, "a.json"), "", "apps.demo"},
		"./away/themes":           {filepath.Join(outside, "themes"), "", "apps.demo"},
		"./share/x":               {share + string(filepath.Separator) + "x", "", "apps.demo"},
		filepath.ToSlash(outside): {"", "", "apps.demo"},
	}
	check := func(name string, rows []RestoreEntryRow, filtered bool) {
		t.Helper()
		seen := 0
		for _, row := range rows {
			if row.Type == rowHomeManager {
				continue
			}
			mark, want := mark{row.SourceLeadsTo, row.Module, row.ClaimedModule}, want[row.Source]
			if row.Type == rowHomeManagerFile {
				want.LeadsTo = filepath.Join(outside, "a.json")
			}
			if seen++; mark != want || row.Folder {
				t.Errorf("%s: %s has %+v, folder %t, want %+v", name, row.Source, mark, row.Folder, want)
			}
			if filtered && *row.Selected != (row.Module != "") {
				t.Errorf("%s: %s is selected: %t", name, row.Source, *row.Selected)
			}
		}
		if seen < len(want) {
			t.Errorf("%s: %d rows, want at least %d", name, seen, len(want))
		}
	}
	withMockDriver(&mockDriver{}, func() {
		for _, filter := range []string{"", "apps.demo"} {
			raw, err := RunPlan(PlanFlags{Manifest: path, RestoreFilter: filter})
			if err != nil {
				t.Fatal(err)
			}
			check("plan", raw.(*PlanResult).RestoreEntries, filter != "")
			if raw, err = RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, RestoreFilter: filter}); err != nil {
				t.Fatal(err)
			}
			check("dry run", raw.(*ApplyResult).RestoreEntries, filter != "")
			if raw, err = RunRestore(RestoreFlags{Manifest: path, DryRun: true, EnableRestore: true, RestoreFilter: filter}); err != nil {
				t.Fatal(err)
			}
			check("restore", raw.(*RestoreData).RestoreEntries, filter != "")
		}
		// The run with the word of the module alone writes what is in the setup.
		if _, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, RestoreFilter: "apps.demo"}); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() {
			t.Errorf("the target is %v, %v, want the file of the setup", info, err)
		}
	})
}
