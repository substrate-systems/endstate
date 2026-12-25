// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// These tests restore one save of every shape that a released engine wrote or read:
//
//   - manifest v1, entries without a module and without a type (1.0.0)
//   - manifest v1, a bundle with configs/<module>/ whose entries name no module (1.0.0)
//   - manifest v1, entries with fromModule (1.5.2), also of a module that the catalogue lacks
//   - manifest v1, a bundle with configs/<module>/ and fromModule (2.24.0), with captureOs (2.35.0)
//   - manifest v2, a config set, a lane of an older module and an entry without a module (2.24.0)
//   - configModules alone, and a manifest without restore entries (1.0.0)
//   - entries with and without a backup, up to date, and optional without their file
//   - the entry types merge-json, merge-ini, append, delete-glob, registry-set and registry-import
//   - an entry with an exclude list, and a manifest with exclude and excludeConfigs (1.0.0)
//   - includes from a local folder (1.0.0)
//   - homeManager alone (2.13.0) and with captured sets (2.24.0)
//
// Every expected value comes from reading the code at the tag v2.37.0, never from a
// run of the code under test. "Derived" in a shape names the function that decides
// it there. For all shapes:
//
//   - the ID of a row: convertToActions; its paths: resolveSource and resolveTarget
//   - its type, its state before and its label: restore.RunRestore
//   - its status and backup: RestoreCopy and the function of each other type
//   - the rows of the lanes before the other rows, in the order of LegacyCaptureID:
//     projectLegacyConfigRestores; their outcome: legacyConfigTerminalOutcome
//   - rows and resolutions of apply and rebuild only for a save with lanes or config
//     sets: hasConfigPayloads in buildV1ConfigRestoreInputs and buildV2ConfigRestoreInputs
//
// The tests leave out the fields that this change adds: restoreEntries, the reason of
// a row, and the warnings about a filter.

// earlierSave is a save of one shape and what 2.37.0 makes of it. Paths are relative:
// a source to the folder of the save, a target to $ENDSTATE_TEST_CONFIG.
type earlierSave struct {
	files    map[string]string // the save without its manifest
	manifest string
	build    func(t *testing.T, folder string) string // writes the manifest instead
	existing map[string]string                        // the target files before the run
	preview  bool
	folder   bool // not a bundle: a bundle with includes is refused

	want        map[string]string // every target file after the run
	rows        []restore.RestoreResult
	payloads    bool // apply and rebuild report rows and resolutions; they do so too when a row failed
	resolutions []string
}

const savedTarget = "$ENDSTATE_TEST_CONFIG/"

func savedRow(kind, source, target, status string, change ...func(*restore.RestoreResult)) restore.RestoreResult {
	row := restore.RestoreResult{ID: kind + ":" + source + "->" + savedTarget + target, Source: path.Clean(source), Target: target, Status: status}
	if kind != "copy" {
		row.RestoreType = kind
	}
	for _, apply := range change {
		apply(&row)
	}
	return row
}

func laneOf(module string) func(*restore.RestoreResult) {
	return func(row *restore.RestoreResult) {
		row.CaptureID, row.ConfigSetID = bundle.LegacyCaptureID(module), "legacy"
	}
}

func overwrites(row *restore.RestoreResult) { row.TargetExistedBefore = true }

func backsUp(row *restore.RestoreResult) { row.TargetExistedBefore, row.BackupCreated = true, true }

// asOnWindows is the outcome of a registry entry in a preview: planned on Windows, where
// the keys of these saves do not exist, and refused elsewhere (registry_set_other.go,
// RestoreRegistryImport).
func asOnWindows(row *restore.RestoreResult) {
	if runtime.GOOS != "windows" {
		row.Status, row.Error = "failed", row.RestoreType+" is only supported on Windows"
	}
}

func earlierSaves() map[string]earlierSave {
	return map[string]earlierSave{
		// Derived: a missing type is copy and leaves the type of the row empty.
		"v1 entries": {
			files: map[string]string{"own/colors": "blue\n", "own/sizes": "large\n"},
			manifest: `{
  // A comment, as saves have them.
  "version": 1, "name": "earlier", "apps": [],
  "restore": [
    { "type": "copy", "source": "./own/colors", "target": "$ENDSTATE_TEST_CONFIG/own/colors", "reason": "Colors" },
    { "source": "./own/sizes", "target": "$ENDSTATE_TEST_CONFIG/own/sizes" }
  ]
}`,
			want: map[string]string{"own/colors": "blue\n", "own/sizes": "large\n"},
			rows: []restore.RestoreResult{
				savedRow("copy", "./own/colors", "own/colors", "restored", func(row *restore.RestoreResult) { row.Label = "Colors" }),
				savedRow("copy", "./own/sizes", "own/sizes", "restored"),
			},
		},
		// Derived: bundle/create.go wrote these entries without fromModule, so
		// buildV1ConfigRestoreInputs takes them as entries without a module.
		"v1 older bundle": {
			files: map[string]string{"configs/demo/a": "saved a\n", "configs/other/b": "saved b\n"},
			manifest: `{
  "version": 1, "name": "earlier", "apps": [], "configModules": ["apps.demo", "apps.other"],
  "restore": [
    { "type": "copy", "source": "./configs/demo/a", "target": "$ENDSTATE_TEST_CONFIG/demo/a", "backup": true, "optional": true },
    { "type": "copy", "source": "./configs/other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "backup": true, "optional": true }
  ]
}`,
			existing: map[string]string{"demo/a": "own a\n"},
			want:     map[string]string{"demo/a": "saved a\n", "other/b": "saved b\n"},
			rows: []restore.RestoreResult{
				savedRow("copy", "./configs/demo/a", "demo/a", "restored", backsUp),
				savedRow("copy", "./configs/other/b", "other/b", "restored"),
			},
		},
		// Derived: LegacyCaptureID puts demo (28fc...) before other (7573...) and gone (e26e...).
		"v1 modules": {
			files: map[string]string{"demo/a": "saved a\n", "demo/more": "saved more\n", "other/b": "saved b\n", "gone/c": "saved c\n", "own/d": "saved d\n"},
			manifest: `{
  "version": 1, "name": "earlier", "apps": [],
  "restore": [
    { "type": "copy", "source": "./own/d", "target": "$ENDSTATE_TEST_CONFIG/own/d" },
    { "type": "copy", "source": "./gone/c", "target": "$ENDSTATE_TEST_CONFIG/gone/c", "fromModule": "apps.gone" },
    { "type": "copy", "source": "./other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "fromModule": "apps.other" },
    { "type": "copy", "source": "./demo/a", "target": "$ENDSTATE_TEST_CONFIG/demo/a", "fromModule": "apps.demo" },
    { "type": "copy", "source": "./demo/more", "target": "$ENDSTATE_TEST_CONFIG/elsewhere/more", "fromModule": "apps.demo" }
  ]
}`,
			want:     map[string]string{"demo/a": "saved a\n", "elsewhere/more": "saved more\n", "other/b": "saved b\n", "gone/c": "saved c\n", "own/d": "saved d\n"},
			payloads: true,
			rows: []restore.RestoreResult{
				savedRow("copy", "./demo/a", "demo/a", "restored", laneOf("apps.demo")),
				savedRow("copy", "./demo/more", "elsewhere/more", "restored", laneOf("apps.demo")),
				savedRow("copy", "./other/b", "other/b", "restored", laneOf("apps.other")),
				savedRow("copy", "./gone/c", "gone/c", "restored", laneOf("apps.gone")),
				savedRow("copy", "./own/d", "own/d", "restored"),
			},
			resolutions: []string{"apps.demo legacy_unverified restored", "apps.gone legacy_unverified restored", "apps.other legacy_unverified restored"},
		},
		// Derived: a lane whose files are all in place is skipped as already_up_to_date.
		"v1 bundle": {
			files: map[string]string{"configs/demo/a": "saved a\n", "configs/other/b": "saved b\n"},
			manifest: `{
  "version": 1, "name": "earlier", "captureOs": "` + runtime.GOOS + `", "apps": [], "configModules": ["apps.demo", "apps.other"],
  "restore": [
    { "type": "copy", "source": "./configs/demo/a", "target": "$ENDSTATE_TEST_CONFIG/demo/a", "backup": true, "optional": true, "fromModule": "apps.demo" },
    { "type": "copy", "source": "./configs/other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "backup": true, "optional": true, "fromModule": "apps.other" }
  ]
}`,
			existing: map[string]string{"demo/a": "own a\n", "other/b": "saved b\n"},
			want:     map[string]string{"demo/a": "saved a\n", "other/b": "saved b\n"},
			payloads: true,
			rows: []restore.RestoreResult{
				savedRow("copy", "./configs/demo/a", "demo/a", "restored", backsUp, laneOf("apps.demo")),
				savedRow("copy", "./configs/other/b", "other/b", "skipped_up_to_date", overwrites, laneOf("apps.other")),
			},
			resolutions: []string{"apps.demo legacy_unverified restored", "apps.other legacy_unverified skipped already_up_to_date"},
		},
		// Derived: configRestoreResultsForSet makes the row of the config set, and the
		// rows of the sets come first (config_restore_execution.go).
		"v2 bundle": {
			files: map[string]string{
				"configs/capture-a/settings.json":                       `{"theme":"dark"}`,
				"configs/" + bundle.LegacyCaptureID("apps.demo") + "/a": "saved a\n",
				"own/d": "saved d\n",
			},
			build:    saveWithConfigSet,
			existing: map[string]string{"Example 1.0/own.txt": "own\n"},
			want:     map[string]string{"Example 1.0/own.txt": "own\n", "Example 1.0/settings.json": `{"theme":"dark"}`, "demo/a": "saved a\n", "own/d": "saved d\n"},
			payloads: true,
			rows: []restore.RestoreResult{
				{
					ID: "config:capture-a:000000", Target: "Example 1.0/settings.json", Status: "restored", RestoreType: "copy",
					CaptureID: "capture-a", ConfigSetID: "preferences", SourceGeneration: "g1", TargetGeneration: "g1",
				},
				savedRow("copy", "./configs/"+bundle.LegacyCaptureID("apps.demo")+"/a", "demo/a", "restored", laneOf("apps.demo")),
				savedRow("copy", "./own/d", "own/d", "restored"),
			},
			resolutions: []string{"apps.demo legacy_unverified restored", "apps.example direct restored"},
		},
		// Derived: no command calls ExpandConfigModules, so the names alone restore nothing.
		"configModules alone": {
			files:    map[string]string{"configs/demo/a": "saved a\n"},
			manifest: `{ "version": 1, "name": "earlier", "apps": [], "configModules": ["apps.demo"] }`,
			existing: map[string]string{"demo/a": "own a\n"},
			want:     map[string]string{"demo/a": "own a\n"},
		},
		// Derived: runRestore answers with no rows and no error.
		"no restore entries": {
			manifest: `{ "version": 1, "name": "earlier", "apps": [] }`,
			existing: map[string]string{"demo/a": "own a\n"},
			want:     map[string]string{"demo/a": "own a\n"},
		},
		// Derived: restoreCopyFile compares first, then backs up only with backup;
		// RunRestore skips an optional entry whose file the save lacks.
		"backup choices": {
			files: map[string]string{"own/kept": "new\n", "own/replaced": "new\n", "own/same": "same\n"},
			manifest: `{
  "version": 1, "name": "earlier", "apps": [],
  "restore": [
    { "type": "copy", "source": "./own/kept", "target": "$ENDSTATE_TEST_CONFIG/kept", "backup": true },
    { "type": "copy", "source": "./own/replaced", "target": "$ENDSTATE_TEST_CONFIG/replaced", "backup": false },
    { "type": "copy", "source": "./own/same", "target": "$ENDSTATE_TEST_CONFIG/same", "backup": true },
    { "type": "copy", "source": "./own/absent", "target": "$ENDSTATE_TEST_CONFIG/absent", "optional": true },
    { "type": "copy", "source": "./own/required", "target": "$ENDSTATE_TEST_CONFIG/required" }
  ]
}`,
			existing: map[string]string{"kept": "old\n", "replaced": "old\n", "same": "same\n"},
			want:     map[string]string{"kept": "new\n", "replaced": "new\n", "same": "same\n"},
			rows: []restore.RestoreResult{
				savedRow("copy", "./own/kept", "kept", "restored", backsUp),
				savedRow("copy", "./own/replaced", "replaced", "restored", backsUp),
				savedRow("copy", "./own/same", "same", "skipped_up_to_date", overwrites),
				savedRow("copy", "./own/absent", "absent", "skipped_missing_source"),
				savedRow("copy", "./own/required", "required", "failed", func(row *restore.RestoreResult) {
					row.Error = "The saved setup does not include this required file."
				}),
			},
		},
		// Derived: RestoreMergeJson sorts the keys and indents by two spaces,
		// RestoreMergeIni sorts sections and keys and writes no last line break,
		// RestoreAppend adds the lines that are missing, and RestoreDeleteGlob makes
		// a row for each file that it deletes and always backs it up.
		"entry types": {
			files: map[string]string{
				"own/merge.json": `{"b":{"c":2,"d":3}}`,
				"own/merge.ini":  "[view]\nzoom=2\n[window]\nwide=yes\n",
				"own/lines":      "two\nthree\n",
			},
			manifest: `{
  "version": 1, "name": "earlier", "apps": [],
  "restore": [
    { "type": "merge-json", "source": "./own/merge.json", "target": "$ENDSTATE_TEST_CONFIG/merge.json" },
    { "type": "merge-ini", "source": "./own/merge.ini", "target": "$ENDSTATE_TEST_CONFIG/merge.ini" },
    { "type": "append", "source": "./own/lines", "target": "$ENDSTATE_TEST_CONFIG/lines" },
    { "type": "delete-glob", "target": "$ENDSTATE_TEST_CONFIG/cache", "pattern": "*.tmp" }
  ]
}`,
			existing: map[string]string{
				"merge.json": `{"a":1,"b":{"c":1}}`, "merge.ini": "[view]\nfont=small\nzoom=1\n", "lines": "one\ntwo\n",
				"cache/old.tmp": "old\n", "cache/keep.txt": "keep\n",
			},
			want: map[string]string{
				"merge.json": "{\n  \"a\": 1,\n  \"b\": {\n    \"c\": 2,\n    \"d\": 3\n  }\n}\n",
				"merge.ini":  "[view]\nfont=small\nzoom=2\n\n[window]\nwide=yes",
				"lines":      "one\ntwo\nthree\n", "cache/keep.txt": "keep\n",
			},
			rows: []restore.RestoreResult{
				savedRow("merge-json", "./own/merge.json", "merge.json", "restored", backsUp),
				savedRow("merge-ini", "./own/merge.ini", "merge.ini", "restored", backsUp),
				savedRow("append", "./own/lines", "lines", "restored", backsUp),
				savedRow("delete-glob", "", "cache/old.tmp", "restored", backsUp, func(row *restore.RestoreResult) {
					row.ID, row.Source = "delete-glob:"+savedTarget+"cache/*.tmp", ""
				}),
			},
		},
		// Derived: isPathExcluded leaves the folder out of the copy. PartitionApps drops
		// only apps, and no restore reads excludeConfigs, so both entries run.
		"exclude lists": {
			files: map[string]string{"configs/demo/folder/keep.txt": "keep\n", "configs/demo/folder/cache/old": "old\n", "configs/other/b": "saved b\n"},
			manifest: `{
  "version": 1, "name": "earlier",
  "apps": [{ "id": "dropped", "refs": { "windows": "Vendor.Dropped" } }],
  "exclude": ["Vendor.Dropped"], "excludeConfigs": ["other"],
  "configModules": ["apps.demo", "apps.other"],
  "restore": [
    { "type": "copy", "source": "./configs/demo/folder", "target": "$ENDSTATE_TEST_CONFIG/demo/folder", "exclude": ["cache/**"] },
    { "type": "copy", "source": "./configs/other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b" }
  ]
}`,
			want: map[string]string{"demo/folder/keep.txt": "keep\n", "other/b": "saved b\n"},
			rows: []restore.RestoreResult{
				savedRow("copy", "./configs/demo/folder", "demo/folder", "restored"),
				savedRow("copy", "./configs/other/b", "other/b", "restored"),
			},
		},
		// Derived: resolveIncludes appends the entries of the included file, and
		// resolveSource joins their sources to the folder of the root manifest.
		"includes": {
			folder: true,
			files: map[string]string{
				"own/colors": "blue\n", "own/sizes": "large\n", "other/b": "saved b\n",
				"parts/more.jsonc": `{
  "version": 1, "name": "more", "apps": [],
  "restore": [
    { "type": "copy", "source": "./own/sizes", "target": "$ENDSTATE_TEST_CONFIG/own/sizes" },
    { "type": "copy", "source": "./other/b", "target": "$ENDSTATE_TEST_CONFIG/other/b", "fromModule": "apps.other" }
  ]
}`,
			},
			manifest: `{
  "version": 1, "name": "earlier", "apps": [], "includes": ["./parts/more.jsonc"],
  "restore": [{ "type": "copy", "source": "./own/colors", "target": "$ENDSTATE_TEST_CONFIG/own/colors" }]
}`,
			want:     map[string]string{"own/colors": "blue\n", "own/sizes": "large\n", "other/b": "saved b\n"},
			payloads: true,
			rows: []restore.RestoreResult{
				savedRow("copy", "./other/b", "other/b", "restored", laneOf("apps.other")),
				savedRow("copy", "./own/colors", "own/colors", "restored"),
				savedRow("copy", "./own/sizes", "own/sizes", "restored"),
			},
			resolutions: []string{"apps.other legacy_unverified restored"},
		},
		// A preview, so that the test never writes to a registry. Derived: see asOnWindows.
		"registry entries": {
			preview: true,
			files:   map[string]string{"own/panel.reg": "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\EndstateEarlierSave\\Panel]\r\n\"Wide\"=dword:00000001\r\n"},
			manifest: `{
  "version": 1, "name": "earlier", "apps": [],
  "restore": [
    { "type": "registry-set", "key": "HKCU\\Software\\EndstateEarlierSave\\Colors", "valueName": "Theme", "valueType": "REG_SZ", "data": "dark" },
    { "type": "registry-import", "source": "./own/panel.reg", "target": "HKCU\\Software\\EndstateEarlierSave\\Panel" }
  ]
}`,
			want: map[string]string{},
			rows: []restore.RestoreResult{
				savedRow("registry-set", "", "", "restored", func(row *restore.RestoreResult) {
					row.RegistryKey, row.RegistryValueName = `HKCU\Software\EndstateEarlierSave\Colors`, "Theme"
					row.Source, row.Target = "", row.RegistryKey+`\Theme`
					row.ID = "registry-set:" + row.Target
				}, asOnWindows),
				savedRow("registry-import", "./own/panel.reg", "", "restored", func(row *restore.RestoreResult) {
					row.Target = `HKCU\Software\EndstateEarlierSave\Panel`
					row.ID = "registry-import:./own/panel.reg->" + filepath.ToSlash(row.Target)
				}, asOnWindows),
			},
		},
	}
}

// saveWithConfigSet writes a manifest v2 as prepareCaptureManifest does (capture_bundle.go).
func saveWithConfigSet(t *testing.T, folder string) string {
	t.Helper()
	payload, err := bundle.BuildPayloadManifest(filepath.Join(folder, "configs", "capture-a"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, revision := writeCommandTestModuleSnapshot(t, folder, "apps.example")
	lane := bundle.LegacyCaptureID("apps.demo")
	encoded, err := json.Marshal(manifest.Manifest{
		Version: 2, Name: "earlier", Apps: []manifest.App{}, ConfigModules: []string{"apps.demo"},
		ConfigCaptures: []manifest.ConfigCapture{{
			CaptureID: "capture-a", ModuleID: "apps.example", ConfigSetID: "preferences",
			SourceInstance: manifest.ConfigSourceInstance{
				ID: "source-a", DetectorID: "source", RawVersion: "1.0", NormalizedVersion: "1",
				Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "package", Backend: "winget", Ref: "Vendor.App"},
			},
			SourceGeneration: "g1", SourceGenerationFingerprint: strings.Repeat("a", 64),
			CaptureModule: manifest.CaptureModuleProvenance{SchemaVersion: 2, ContentHash: revision, SnapshotPath: snapshot},
			PayloadRoot:   "configs/capture-a", PayloadManifest: payload,
		}},
		LegacyConfigLanes: []manifest.LegacyConfigLane{{CaptureID: lane, ModuleID: "apps.demo", ModuleSchemaVersion: 1, PayloadRoot: "configs/" + lane}},
		Restore: []manifest.RestoreEntry{
			{Type: "copy", Source: "./own/d", Target: savedTarget + "own/d"},
			{Type: "copy", Source: "./configs/" + lane + "/a", Target: savedTarget + "demo/a", FromModule: "apps.demo", LegacyCaptureID: lane},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// earlierSaveCatalog has the modules of the saves, apart from apps.gone.
func earlierSaveCatalog(config string) map[string]*modules.Module {
	digest := strings.Repeat("a", 64)
	catalog := ownerCatalog()
	catalog["apps.example"] = &modules.Module{
		ID: "apps.example", ModuleSchemaVersion: 2, Revision: digest,
		Config: &modules.ConfigDef{
			InstanceDetectors: []modules.InstanceDetectorDef{{
				ID: "profiles", Type: "path", Glob: filepath.Join(config, "Example *"), VersionPattern: `^Example (?P<version>[0-9.]+)$`,
			}},
			Sets: []modules.ConfigSetDef{{ID: "preferences", Generations: []modules.GenerationDef{{
				ID: "g1", Order: 1, Fingerprint: digest,
				Matches: []modules.VersionSelectorDef{{VersionPattern: `^1\.0$`}},
				Restore: []modules.RestoreDef{{Type: "copy", Source: "settings.json", Target: "${instance.root}/settings.json"}},
			}}}},
		},
	}
	return catalog
}

var savedFilters = map[string]string{"no filter": "", "all": "apps.demo,apps.other,apps.gone,apps.example,_manifest"}

// Without a filter a save of every earlier shape restores as in 2.37.0: the same files
// with the same bytes, the same rows and the same outcome. A filter that names every
// module and the reserved word changes nothing.
func TestEarlierSaves(t *testing.T) {
	for name, save := range earlierSaves() {
		for _, command := range []string{"restore", "apply", "rebuild", "bundle"} {
			if save.folder && command == "bundle" {
				continue
			}
			// Short names, because the temporary folders carry them.
			for label, filter := range savedFilters {
				t.Run(name+"/"+command+"/"+label, func(t *testing.T) { save.check(t, command, filter) })
			}
		}
	}
}

func (s earlierSave) check(t *testing.T, command, filter string) {
	folder, config := earlierSaveFolders(t)
	writeTree(t, folder, s.files)
	writeTree(t, config, s.existing)
	manifestPath := filepath.Join(folder, "manifest.jsonc")
	text := s.manifest
	if s.build != nil {
		text = s.build(t, folder)
	}
	writeTree(t, folder, map[string]string{"manifest.jsonc": text})

	var rows []restore.RestoreResult
	var fields *ConfigResultFields
	var err *envelope.Error
	backend := &mockDriver{installed: map[string]bool{}, versions: map[string]string{}}
	withMockDriver(backend, func() {
		var data any
		switch command {
		case "restore":
			data, err = RunRestore(RestoreFlags{Manifest: manifestPath, EnableRestore: true, DryRun: s.preview, RestoreFilter: filter})
		case "apply":
			data, err = RunApply(ApplyFlags{Manifest: manifestPath, EnableRestore: true, DryRun: s.preview, RestoreFilter: filter})
		case "rebuild":
			data, err = RunRebuild(RebuildFlags{From: manifestPath, Confirm: true, DryRun: s.preview, RestoreFilter: filter})
		default:
			data, err = RunRebuild(RebuildFlags{From: zipFolder(t, folder), Confirm: true, DryRun: s.preview, RestoreFilter: filter})
		}
		switch result := data.(type) {
		case *RestoreData:
			rows, fields = result.Results, result.ConfigResultFields
		case *ApplyResult:
			fields = result.ConfigResultFields
		case *RebuildResult:
			fields = result.ConfigResultFields
		}
	})

	// A failed row is part of the answer and never an error of the command.
	if err != nil {
		t.Fatalf("error = %+v, want none", err)
	}
	if backend.installCalls != 0 {
		t.Errorf("installed %d apps, want none", backend.installCalls)
	}
	if got := readTree(t, config); !reflect.DeepEqual(got, s.want) {
		t.Errorf("files = %q\nwant    %q", got, s.want)
	}
	if command == "restore" {
		assertSavedRows(t, rows, s.rows, folder, config)
	}
	want := s.payloads || command != "restore" && slices.ContainsFunc(s.rows, func(row restore.RestoreResult) bool { return row.Status == "failed" })
	if (fields != nil) != want {
		t.Fatalf("config fields = %+v, want them: %t", fields, want)
	}
	if fields == nil {
		return
	}
	assertSavedRows(t, fields.RestoreItems, s.rows, folder, config)
	if got := savedResolutions(fields); !slices.Equal(got, s.resolutions) {
		t.Errorf("resolutions = %q, want %q", got, s.resolutions)
	}
}

// earlierSaveFolders returns the folder of a save and the folder of its targets, and
// keeps the state of the run in temporary folders.
func earlierSaveFolders(t *testing.T) (string, string) {
	t.Helper()
	folder, config, root := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("ENDSTATE_TEST_CONFIG", config)
	t.Setenv("ENDSTATE_ROOT", root)
	for _, name := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, filepath.Join(root, "home"))
	}
	configCatalog, moduleCatalog, placementCatalog, repoRoot := loadConfigRestoreCatalogFn, loadModuleCatalogFn, loadPlacementCatalogFn, resolveRepoRootFn
	t.Cleanup(func() {
		loadConfigRestoreCatalogFn, loadModuleCatalogFn, loadPlacementCatalogFn, resolveRepoRootFn = configCatalog, moduleCatalog, placementCatalog, repoRoot
	})
	loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return earlierSaveCatalog(config), nil, nil
	}
	load := func(string) (map[string]*modules.Module, error) { return earlierSaveCatalog(config), nil }
	loadModuleCatalogFn, loadPlacementCatalogFn = load, load
	resolveRepoRootFn = func() string { return root }
	return folder, config
}

// assertSavedRows compares whole rows as a client gets them. Three values differ from run to run: the path
// of a backup, and of a config set the staged source and the ID of its target.
func assertSavedRows(t *testing.T, got, want []restore.RestoreResult, folder, config string) {
	t.Helper()
	rows := slices.Clone(got)
	for index := range rows {
		row := &rows[index]
		if (row.BackupPath != "") != row.BackupCreated {
			t.Errorf("row %s: backup at %q, created: %t", row.ID, row.BackupPath, row.BackupCreated)
		}
		row.BackupPath = ""
		row.Source, row.Target = belowFolder(row.Source, folder), belowFolder(row.Target, config)
		if strings.HasPrefix(row.ID, "config:") {
			row.Source, row.TargetInstanceID = "", ""
		}
		if len(row.Warnings) == 0 {
			row.Warnings = nil
		}
	}
	gotJSON, gotErr := json.MarshalIndent(rows, "", " ")
	wantJSON, wantErr := json.MarshalIndent(want, "", " ")
	if gotErr != nil || wantErr != nil {
		t.Fatal(gotErr, wantErr)
	}
	if len(rows) != len(want) || len(want) > 0 && string(gotJSON) != string(wantJSON) {
		t.Errorf("rows = %s\nwant   %s", gotJSON, wantJSON)
	}
}

// belowFolder returns a path relative to the folder that holds it, or to the
// temporary folder in which ExtractBundle unpacked a bundle.
func belowFolder(value, folder string) string {
	if !filepath.IsAbs(value) {
		return value
	}
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		resolved = folder
	}
	for _, root := range []string{folder, resolved} {
		if relative, err := filepath.Rel(root, value); err == nil && filepath.IsLocal(relative) {
			return filepath.ToSlash(relative)
		}
	}
	if _, unpacked, found := strings.Cut(filepath.ToSlash(value), "/endstate-apply-"); found {
		_, relative, _ := strings.Cut(unpacked, "/")
		return relative
	}
	return value
}

func savedResolutions(fields *ConfigResultFields) []string {
	resolutions := []string{}
	for _, resolution := range fields.ConfigResolutions {
		text := resolution.ModuleID + " " + string(resolution.Resolution) + " " + string(resolution.Status)
		if resolution.Reason != nil {
			text += " " + string(*resolution.Reason)
		}
		resolutions = append(resolutions, text)
	}
	slices.Sort(resolutions)
	return resolutions
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(file)
		files[belowFolder(file, root)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// zipFolder packs a folder as a bundle.
func zipFolder(t *testing.T, folder string) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "earlier.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for name, content := range readTree(t, folder) {
		member, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}

// Restore stays a choice. Derived from runRestore: without the flag, entries without a
// module are an error, and lanes are skipped as restore_not_enabled.
func TestEarlierSavesRestoreNothingWithoutConsent(t *testing.T) {
	for label, filter := range savedFilters {
		for _, name := range []string{"v1 entries", "v1 modules"} {
			t.Run(name+"/"+label, func(t *testing.T) {
				save := earlierSaves()[name]
				folder, config := earlierSaveFolders(t)
				writeTree(t, folder, save.files)
				writeTree(t, folder, map[string]string{"manifest.jsonc": save.manifest})
				data, err := RunRestore(RestoreFlags{Manifest: filepath.Join(folder, "manifest.jsonc"), RestoreFilter: filter})
				if got := readTree(t, config); len(got) != 0 {
					t.Errorf("files = %q, want none", got)
				}
				if !save.payloads {
					if err == nil || err.Code != envelope.ErrRestoreFailed || err.Message != "Restore entries found but --enable-restore not specified." {
						t.Errorf("error = %+v, want the missing consent", err)
					}
					return
				}
				if err != nil {
					t.Fatalf("error = %+v, want none", err)
				}
				want := []string{
					"apps.demo legacy_unverified skipped restore_not_enabled", "apps.gone legacy_unverified skipped restore_not_enabled",
					"apps.other legacy_unverified skipped restore_not_enabled",
				}
				result := data.(*RestoreData)
				if got := savedResolutions(result.ConfigResultFields); !slices.Equal(got, want) || len(result.Results) != 0 {
					t.Errorf("resolutions = %q, rows = %+v; want %q and no row", got, result.Results, want)
				}
			})
		}
	}
}

// Derived: runRestore never reads homeManager, so a save with nothing else has no rows.
func TestEarlierSaveWithHomeManagerAloneHasNothingForRestore(t *testing.T) {
	for _, filter := range savedFilters {
		folder, config := earlierSaveFolders(t)
		writeTree(t, folder, map[string]string{"explicit-rc": "--explicit\n", "manifest.jsonc": homeManagerAlone})
		data, err := RunRestore(RestoreFlags{Manifest: filepath.Join(folder, "manifest.jsonc"), EnableRestore: true, RestoreFilter: filter})
		if err != nil {
			t.Fatalf("filter %q: error = %+v, want none", filter, err)
		}
		if result := data.(*RestoreData); len(result.Results) != 0 || result.ConfigResultFields != nil {
			t.Errorf("filter %q: rows = %+v, config fields = %+v; want none", filter, result.Results, result.ConfigResultFields)
		}
		if got := readTree(t, config); len(got) != 0 {
			t.Errorf("filter %q: files = %q, want none", filter, got)
		}
	}
}

const homeManagerAlone = `{
  "version": 1, "name": "earlier", "apps": [],
  "homeManager": { "settings": { "files": { ".explicitrc": "./explicit-rc" } } }
}`

// Derived: prepareApplyHomeManager activates one configuration, which holds the
// section of the manifest and the captured sets that Home Manager places. A set
// without that strategy is copied.
func TestEarlierSavesWithHomeManagerApplyAsBefore(t *testing.T) {
	for _, test := range []struct {
		name  string
		alone bool
		want  map[string]string
	}{
		{name: "alone", alone: true, want: map[string]string{".explicitrc": "--explicit\n"}},
		{name: "with captured sets", want: map[string]string{
			".explicitrc": "--explicit\n", ".ripgreprc": "--hidden\n--line-number\n",
			".config/ripgrep/config": "--smart-case\n", ".siblingrc": "sibling=1\n",
		}},
	} {
		for _, filter := range []string{"", "apps.ripgrep,apps.sibling,_manifest"} {
			t.Run(test.name+"/"+filter, func(t *testing.T) {
				setup := newHomeFilterSetup(t)
				if test.alone {
					if err := os.WriteFile(setup.path, []byte(homeManagerAlone), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				result, err := setup.apply(filter, false)
				if err != nil {
					t.Fatalf("error = %+v, want none", err)
				}
				if setup.backend.activated != 1 || result.HomeManager == nil {
					t.Errorf("activated %d times, result %+v; want one activation", setup.backend.activated, result.HomeManager)
				}
				for _, name := range []string{".explicitrc", ".ripgreprc", ".config/ripgrep/config", ".siblingrc"} {
					data, readErr := os.ReadFile(filepath.Join(setup.home, filepath.FromSlash(name)))
					if want, placed := test.want[name]; string(data) != want || (readErr == nil) != placed {
						t.Errorf("%s = %q, %v; want %q, there: %t", name, data, readErr, want, placed)
					}
				}
				if (result.ConfigResultFields != nil) == test.alone {
					t.Fatalf("config fields = %+v, want them only with captured sets", result.ConfigResultFields)
				}
				if !test.alone {
					assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.ripgrep"), planner.StatusRestored, "")
					assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.sibling"), planner.StatusRestored, "")
				}
			})
		}
	}
}

// The module of this save writes another file today. Without a filter the save restores
// as before. A filter that names the module leaves the entry out, and the answer says so.
func TestEarlierSaveWhoseModuleChangedItsTarget(t *testing.T) {
	for shape, module := range map[string]string{"names its module": `, "fromModule": "apps.demo"`, "names none": ""} {
		for filter, written := range map[string]bool{"": true, "apps.demo": false, "apps.demo,_manifest": true} {
			t.Run(shape+"/"+filter, func(t *testing.T) {
				folder, config := earlierSaveFolders(t)
				writeTree(t, folder, map[string]string{"configs/demo/a": "saved\n", "manifest.jsonc": `{
  "version": 1, "name": "earlier", "apps": [],
  "restore": [{ "type": "copy", "source": "./configs/demo/a", "target": "$ENDSTATE_TEST_CONFIG/demo/earlier"` + module + ` }]
}`})
				writeTree(t, config, map[string]string{"demo/earlier": "own\n", "demo/a": "own\n"})
				raw, err := RunRestore(RestoreFlags{Manifest: filepath.Join(folder, "manifest.jsonc"), EnableRestore: true, RestoreFilter: filter})
				if err != nil {
					t.Fatalf("restore: %+v", err)
				}
				want := map[string]string{"demo/earlier": "own\n", "demo/a": "own\n"}
				if written {
					want["demo/earlier"] = "saved\n"
				}
				if got := readTree(t, config); !reflect.DeepEqual(got, want) {
					t.Errorf("files = %q, want %q", got, want)
				}
				data := raw.(*RestoreData)
				if rows := data.RestoreEntries; len(rows) != 1 || rows[0].Module != "" || rows[0].ClaimedModule != "apps.demo" || *rows[0].Selected != written {
					t.Errorf("rows = %+v, want one that the filter selects: %t", rows, written)
				}
				if warned := len(data.Warnings) > 0; warned == written {
					t.Errorf("warnings = %+v, want one: %t", data.Warnings, !written)
				}
			})
		}
	}
}
