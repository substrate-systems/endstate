// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// ownerCatalog has two modules that write below $ENDSTATE_TEST_CONFIG on every system.
func ownerCatalog() map[string]*modules.Module {
	module := func(id, file string) *modules.Module {
		return &modules.Module{ID: "apps." + id, Restore: []modules.RestoreDef{{
			Type: "copy", Source: "./payload/apps/" + id + "/" + file, Target: "$ENDSTATE_TEST_CONFIG/" + id + "/" + file,
		}}}
	}
	return map[string]*modules.Module{"apps.demo": module("demo", "a"), "apps.other": module("other", "b")}
}

// runningEntries lists the sources that a run restores.
func runningEntries(inputs configRestoreInputs) []string {
	entries := slices.Clone(inputs.ordinaryRestores)
	for _, lane := range inputs.legacyLanes {
		if lane.selected {
			entries = append(entries, lane.restoreEntries...)
		}
	}
	sources := []string{}
	for _, entry := range entries {
		sources = append(sources, entry.Source)
	}
	slices.Sort(sources)
	return sources
}

// A filter selects an entry by the module that owns it. Without a filter every entry
// runs, whatever the catalogue says.
func TestAFilterSelectsTheEntriesThatTheCatalogueConfirms(t *testing.T) {
	config := t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", config)
	const (
		same    = "./configs/demo/same"
		older   = "./configs/demo/older"
		moved   = "./configs/demo/moved"
		outside = "../demo/outside"
		other   = "./configs/other/b"
		unknown = "./configs/unknown/u"
		inline  = "./own/inline"
	)
	target := filepath.Join(config, "demo", "a")
	restores := []manifest.RestoreEntry{
		{Type: "copy", Source: same, Target: target, FromModule: "apps.demo"},
		{Type: "copy", Source: older, Target: "$ENDSTATE_TEST_CONFIG/x/../demo/a"}, // its folder names the module
		{Type: "copy", Source: moved, Target: "$ENDSTATE_TEST_CONFIG/demo/old", FromModule: "apps.demo"},
		{Type: "copy", Source: outside, Target: target, FromModule: "apps.demo"},
		{Type: "copy", Source: other, Target: "$ENDSTATE_TEST_CONFIG/other/b", FromModule: "apps.other"},
		{Type: "copy", Source: unknown, Target: "$ENDSTATE_TEST_CONFIG/u", FromModule: "apps.unknown"},
		{Type: "copy", Source: inline, Target: "$ENDSTATE_TEST_CONFIG/inline"},
	}
	all := []string{same, older, moved, outside, other, unknown, inline}
	for name, test := range map[string]struct {
		filter  string
		catalog map[string]*modules.Module
		want    []string
	}{
		"no filter":               {"", ownerCatalog(), all},
		"no filter, no catalogue": {"", nil, all},
		"module":                  {"apps.demo", ownerCatalog(), []string{same, older}},
		"short name":              {"demo", ownerCatalog(), []string{same, older}},
		"another module":          {"apps.other", ownerCatalog(), []string{other}},
		"unknown module":          {"apps.unknown", ownerCatalog(), []string{}},
		"only separators":         {" , ", ownerCatalog(), all}, // the command line refuses it
		"reserved word":           {"_manifest", ownerCatalog(), []string{moved, outside, unknown, inline}},
		"module and word":         {"demo,_manifest", ownerCatalog(), []string{same, older, moved, outside, unknown, inline}},
		"module, no catalogue":    {"apps.demo", nil, []string{}},
		"word, no catalogue":      {"_manifest", nil, all},
	} {
		t.Run(name, func(t *testing.T) {
			mf := &manifest.Manifest{Version: 1, Restore: slices.Clone(restores)}
			inputs, envErr := buildConfigRestoreInputs(configRestoreBuildRequest{
				Manifest: mf, ManifestPath: filepath.Join(t.TempDir(), "manifest.jsonc"), RestoreFilter: test.filter, Catalog: test.catalog,
			})
			if envErr != nil {
				t.Fatalf("buildConfigRestoreInputs: %+v", envErr)
			}
			want := slices.Clone(test.want)
			slices.Sort(want)
			if got := runningEntries(inputs); !slices.Equal(got, want) {
				t.Errorf("runs %v\nwant %v", got, want)
			}
			if len(inputs.legacyLanes) != 3 {
				t.Errorf("lanes = %+v, want one for each named module", inputs.legacyLanes)
			}
			for _, lane := range inputs.legacyLanes {
				if len(lane.restoreEntries) == 0 {
					t.Errorf("the lane of %s is empty", lane.moduleID)
				}
			}
			if !reflect.DeepEqual(mf.Restore, restores) {
				t.Error("the selection changed the manifest")
			}
		})
	}
}

// The check applies to each entry of a schema 2 legacy lane by itself.
func TestAFilterSelectsEachEntryOfALegacyLane(t *testing.T) {
	setup := t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", t.TempDir())
	captureID := bundle.LegacyCaptureID("apps.demo")
	root := path.Join("configs", captureID)
	if err := os.MkdirAll(filepath.Join(setup, filepath.FromSlash(root)), 0o700); err != nil {
		t.Fatal(err)
	}
	entry := func(name, target string) manifest.RestoreEntry {
		return manifest.RestoreEntry{Type: "copy", Source: "./" + root + "/" + name, Target: target, FromModule: "apps.demo", LegacyCaptureID: captureID}
	}
	same, moved := entry("same", "$ENDSTATE_TEST_CONFIG/demo/a"), entry("moved", "$ENDSTATE_TEST_CONFIG/demo/old")
	for filter, want := range map[string][]string{
		"":                    {moved.Source, same.Source},
		"apps.demo":           {same.Source},
		"_manifest":           {moved.Source},
		"apps.demo,_manifest": {moved.Source, same.Source},
		"apps.other":          {},
	} {
		inputs, envErr := buildConfigRestoreInputs(configRestoreBuildRequest{
			Manifest: &manifest.Manifest{
				Version:           2,
				LegacyConfigLanes: []manifest.LegacyConfigLane{{CaptureID: captureID, ModuleID: "apps.demo", ModuleSchemaVersion: 1, PayloadRoot: root}},
				Restore:           []manifest.RestoreEntry{same, moved},
			},
			ManifestPath: filepath.Join(setup, "manifest.jsonc"), RestoreFilter: filter, Catalog: ownerCatalog(),
		})
		if envErr != nil {
			t.Fatalf("filter %q: %+v", filter, envErr)
		}
		if got := runningEntries(inputs); !slices.Equal(got, want) {
			t.Errorf("filter %q runs %v, want %v", filter, got, want)
		}
	}
}

// A real restore writes the files of the entries that the filter selects, and no other. A
// revert undoes exactly those.
func TestRestoreWritesOnlyWhatTheFilterNames(t *testing.T) {
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return ownerCatalog(), nil }
	for filter, want := range map[string][]string{
		"":               {"demo/a", "inline", "other/b"},
		"apps.demo":      {"demo/a"},
		"demo,_manifest": {"demo/a", "inline"},
	} {
		t.Run("filter "+filter, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			config, home := t.TempDir(), t.TempDir()
			t.Setenv("ENDSTATE_TEST_CONFIG", config)
			for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
				t.Setenv(name, home)
			}
			path := writeTempManifest(t, `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./configs/demo/a", "target": "$ENDSTATE_TEST_CONFIG/demo/a", "fromModule": "apps.demo" },
    { "type": "copy", "source": "./configs/other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "fromModule": "apps.other" },
    { "type": "copy", "source": "./own/inline", "target": "$ENDSTATE_TEST_CONFIG/inline" }
  ]
}`)
			for _, name := range []string{"configs/demo/a", "configs/other/b", "own/inline"} {
				file := filepath.Join(filepath.Dir(path), filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, RestoreFilter: filter}); envErr != nil {
				t.Fatalf("RunRestore: %+v", envErr)
			}
			got := []string{}
			err := filepath.WalkDir(config, func(file string, entry os.DirEntry, err error) error {
				if err == nil && !entry.IsDir() {
					relative, _ := filepath.Rel(config, file)
					got = append(got, filepath.ToSlash(relative))
				}
				return err
			})
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("wrote %v, want %v (%v)", got, want, err)
			}
			if _, envErr := RunRevert(RevertFlags{}); envErr != nil {
				t.Fatalf("RunRevert: %+v", envErr)
			}
			if got := readTree(t, config); len(got) != 0 {
				t.Errorf("after the revert: %v, want nothing", got)
			}
		})
	}
}

// An entry without a module that asks for no backup is undone like every other one.
func TestAnEntryWithoutAModuleAndWithoutABackupIsUndone(t *testing.T) {
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return ownerCatalog(), nil }
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	config, home := t.TempDir(), t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", config)
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	path := writeTempManifest(t, `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./own/file", "target": "$ENDSTATE_TEST_CONFIG/file", "backup": false },
    { "type": "delete-glob", "target": "$ENDSTATE_TEST_CONFIG/cache", "pattern": "*.tmp", "backup": false }
  ]
}`)
	writeTree(t, filepath.Dir(path), map[string]string{"own/file": "from the setup"})
	before := map[string]string{"file": "mine", "cache/a.tmp": "also mine", "cache/keep": "kept"}
	writeTree(t, config, before)

	if _, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, RestoreFilter: "_manifest"}); envErr != nil {
		t.Fatalf("RunRestore: %+v", envErr)
	}
	want := map[string]string{"file": "from the setup", "cache/keep": "kept"}
	if got := readTree(t, config); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the restore: %v, want %v", got, want)
	}
	if _, envErr := RunRevert(RevertFlags{}); envErr != nil {
		t.Fatalf("RunRevert: %+v", envErr)
	}
	if got := readTree(t, config); !reflect.DeepEqual(got, before) {
		t.Errorf("after the revert: %v, want %v", got, before)
	}
}

// A run says how many entries without a module the filter left out, and what they name.
func TestARestoreSaysWhichEntriesNeedTheReservedWord(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	t.Setenv("ENDSTATE_TEST_CONFIG", t.TempDir())
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return ownerCatalog(), nil }
	path := writeTempManifest(t, `{
  "version": 1, "name": "demo", "apps": [],
  "restore": [
    { "type": "copy", "source": "./configs/demo/a", "target": "$ENDSTATE_TEST_CONFIG/demo/a", "fromModule": "apps.demo", "optional": true },
    { "type": "copy", "source": "./configs/demo/old", "target": "$ENDSTATE_TEST_CONFIG/demo/old", "fromModule": "apps.demo", "optional": true },
    { "type": "copy", "source": "./configs/demo/older", "target": "$ENDSTATE_TEST_CONFIG/demo/older", "fromModule": "apps.demo", "optional": true },
    { "type": "copy", "source": "./configs/other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "fromModule": "apps.other", "optional": true },
    { "type": "copy", "source": "./own/inline", "target": "$ENDSTATE_TEST_CONFIG/inline", "optional": true }
  ]
}`)
	const text = "This run does not restore 3 of the settings in the setup, because Endstate does not know them as settings of an app. The setup names apps.demo for them. They stay in the setup, and you can copy them from there yourself. On the command line, _manifest in --restore-filter restores them too."
	for name, test := range map[string]struct {
		filter  string
		restore bool
		want    []string
	}{
		"left out":       {"apps.demo", true, []string{text}},
		"reserved word":  {"apps.demo,_manifest", true, nil},
		"no filter":      {"", true, nil},
		"restore is off": {"apps.demo", false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			withMockDriver(&mockDriver{}, func() {
				check := func(command string, warnings []CommandWarning) {
					var got []string
					for _, warning := range warnings {
						if warning.Code == WarningRestoreEntriesNotSelected {
							got = append(got, warning.Message)
						}
					}
					if !slices.Equal(got, test.want) {
						t.Errorf("%s: warnings = %q, want %q", command, got, test.want)
					}
				}
				applied, envErr := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: test.restore, RestoreFilter: test.filter})
				if envErr != nil {
					t.Fatalf("RunApply: %+v", envErr)
				}
				check("apply", applied.(*ApplyResult).Warnings)
				restored, envErr := RunRestore(RestoreFlags{Manifest: path, DryRun: true, EnableRestore: test.restore, RestoreFilter: test.filter})
				if envErr != nil {
					t.Fatalf("RunRestore: %+v", envErr)
				}
				check("restore", restored.(*RestoreData).Warnings)
			})
		})
	}
}

// Each target is undone, whatever the filters of the run that stopped and of the run that
// finished it were.
func TestAStoppedRestoreIsFinishedWithAnotherFilter(t *testing.T) {
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return ownerCatalog(), nil }
	before := map[string]string{"demo/a": "a before", "own": "own before"}
	payload := map[string]string{"configs/demo/a": "a after", "own": "own after"}
	for name, filters := range map[string][2]string{
		"a filter, then none": {"apps.demo", ""},
		"none, then a filter": {"", "apps.demo"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStopFixture(t, before, payload,
				manifest.RestoreEntry{Type: "copy", Source: "own", Target: "own"},
				manifest.RestoreEntry{Type: "copy", Source: "./configs/demo/a", Target: "demo/a", FromModule: "apps.demo"})
			t.Setenv("ENDSTATE_TEST_CONFIG", f.home)
			restoreWith := func(t *testing.T, filter string) *RestoreData {
				t.Helper()
				raw, err := RunRestore(RestoreFlags{Manifest: f.manifest, EnableRestore: true, RestoreFilter: filter})
				if err != nil {
					t.Fatalf("restore with filter %q: %+v", filter, err)
				}
				return raw.(*RestoreData)
			}
			open := 0
			for _, s := range f.observe(func() { restoreWith(t, filters[0]) }) {
				if !s.open {
					continue
				}
				open++
				t.Run(s.name, func(t *testing.T) {
					f := *f
					f.t = t
					f.at(s)
					f.says("the second restore", s, restoreWith(t, filters[1]).Warnings)
					want := maps.Clone(f.before)
					want["demo/a"], want["own"] = "a after", "own after"
					if filters[1] != "" {
						want["own"] = s.home["own"] // the second run does not write it
					}
					f.homeIs("after the second restore", want)
					f.revertAll()
					f.homeIs("after the reverts", f.earlierUndone(f.before))
					f.nothingLeft()
				})
			}
			if open == 0 {
				t.Error("no stop leaves an open record")
			}
		})
	}
}
