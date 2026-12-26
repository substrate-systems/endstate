// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// Every kind of setup whose settings are reported as legacy_unverified gets the same
// sentence, so the sentence must be true for all of them. It names no cause, because no
// cause holds for every row: some saves record the version of the app, some modules know
// versions, and the last row has both.
func TestSentenceForUnverifiedSettingsIsTrueForEveryKindOfSetup(t *testing.T) {
	const sentence = "The compatibility of these settings could not be verified."
	const plain = `{"id":"apps.sample","displayName":"Sample","matches":{"winget":["Example.Sample"]},"verify":[],"restore":[{"type":"copy","source":"./payload/apps/sample/settings.json","target":"~/sample/settings.json"}]}`
	const versioned = `{"moduleSchemaVersion":2,"id":"apps.sample","displayName":"Sample","sensitivity":"low","matches":{"winget":["Example.Sample"]},"config":{"instanceDetectors":[{"id":"installed","type":"package"}],"sets":[{"id":"preferences","displayName":"Preferences","generations":[{"id":"g1","order":1,"matches":[{"versionRange":">=1 <2"}],"capture":{"files":[{"source":"~/sample/settings.json","dest":"settings.json"}]},"restore":[{"type":"copy","source":"settings.json","target":"~/sample/settings.json","backup":true}],"validate":[{"type":"json-path-exists","path":"settings.json","jsonPath":"$.schema"}]}]}]}}`

	for _, test := range []struct {
		name          string
		captureOS     string // empty in a save made before the field existed
		app           bool
		version       string // the version that the save records for the app
		folder        string
		lane          bool   // a manifest v2, which also holds a versioned set of another module
		module        string // the module in the catalogue of this computer
		knowsVersions bool
	}{
		{name: "old save", app: true, folder: "sample", module: plain},
		{name: "new save", captureOS: runtime.GOOS, app: true, folder: "sample", module: plain},
		{name: "new save beside versioned settings of another app", captureOS: runtime.GOOS, app: true, folder: "sample", lane: true, module: plain},
		{name: "package version recorded, by --pin on Windows or by the package manager on Linux and macOS", captureOS: runtime.GOOS, app: true, version: "1.2.3", folder: "sample", module: plain},
		{name: "written by hand, without the app", folder: "sample", module: plain},
		{name: "folder names a version", captureOS: runtime.GOOS, app: true, folder: "sample/1.2", module: plain},
		{name: "module not in the catalogue", app: true, folder: "sample"},
		{name: "module learned versions after the save", captureOS: runtime.GOOS, app: true, folder: "sample", module: versioned, knowsVersions: true},
		{name: "module learned versions and the save records one", captureOS: runtime.GOOS, app: true, version: "1.2.3", folder: "sample", module: versioned, knowsVersions: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, setup := t.TempDir(), t.TempDir()
			if test.module != "" {
				folder := filepath.Join(root, "modules", "apps", "sample")
				if err := os.MkdirAll(folder, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(folder, "module.jsonc"), []byte(test.module), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root)
			if err != nil || len(diagnostics) != 0 {
				t.Fatalf("catalogue: %v %+v", err, diagnostics)
			}
			module := catalog["apps.sample"]
			if (module != nil) != (test.module != "") || (module != nil && module.Config != nil) != test.knowsVersions {
				t.Fatalf("module of the row = %+v", module)
			}
			originalRoot := resolveRepoRootFn
			resolveRepoRootFn = func() string { return root }
			t.Cleanup(func() { resolveRepoRootFn = originalRoot })

			mf := manifest.Manifest{Version: 1, Name: "setup", CaptureOS: test.captureOS, Apps: []manifest.App{}}
			if test.app {
				mf.Apps = append(mf.Apps, manifest.App{ID: "sample", Version: test.version, Refs: map[string]string{runtime.GOOS: "Example.Sample"}})
			}
			entry := manifest.RestoreEntry{
				Type: "copy", Target: filepath.ToSlash(filepath.Join(t.TempDir(), test.folder, "settings.json")), FromModule: "apps.sample",
			}
			payload := "configs/sample"
			if test.lane {
				entry.LegacyCaptureID = bundle.LegacyCaptureID("apps.sample")
				payload = "configs/" + entry.LegacyCaptureID
				mf.Version, mf.ConfigModules = 2, []string{"apps.sample"}
				mf.LegacyConfigLanes = []manifest.LegacyConfigLane{{
					CaptureID: entry.LegacyCaptureID, ModuleID: "apps.sample", ModuleSchemaVersion: 1, PayloadRoot: payload,
				}}
				other := filepath.Join(setup, "configs", "capture-a")
				if err := os.MkdirAll(other, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(other, "settings.json"), []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
				files, err := bundle.BuildPayloadManifest(other)
				if err != nil {
					t.Fatal(err)
				}
				snapshot, revision := writeCommandTestModuleSnapshot(t, setup, "apps.example")
				mf.ConfigCaptures = []manifest.ConfigCapture{{
					CaptureID: "capture-a", ModuleID: "apps.example", ConfigSetID: "preferences",
					SourceInstance: manifest.ConfigSourceInstance{
						ID: "source-a", DetectorID: "source", RawVersion: "1.0", NormalizedVersion: "1",
						Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "package", Backend: "winget", Ref: "Vendor.App"},
					},
					SourceGeneration: "g1", SourceGenerationFingerprint: strings.Repeat("a", 64),
					CaptureModule: manifest.CaptureModuleProvenance{SchemaVersion: 2, ContentHash: revision, SnapshotPath: snapshot},
					PayloadRoot:   "configs/capture-a", PayloadManifest: files,
				}}
			}
			entry.Source = "./" + payload + "/settings.json"
			mf.Restore = []manifest.RestoreEntry{entry}
			if err := os.MkdirAll(filepath.Join(setup, payload), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(setup, payload, "settings.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(mf)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(setup, "manifest.jsonc")
			if err := os.WriteFile(path, encoded, 0o600); err != nil {
				t.Fatal(err)
			}

			withMockDriver(&mockDriver{installed: map[string]bool{}}, func() {
				got, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, DryRun: true})
				if envErr != nil {
					t.Fatalf("restore: %+v", envErr)
				}
				fields := got.(*RestoreData).ConfigResultFields
				if fields == nil {
					t.Fatal("no resolutions")
				}
				index := slices.IndexFunc(fields.ConfigResolutions, func(r planner.ConfigResolution) bool { return r.ModuleID == "apps.sample" })
				if index < 0 {
					t.Fatalf("resolutions = %+v", fields.ConfigResolutions)
				}
				resolution := fields.ConfigResolutions[index]
				if resolution.Resolution != planner.ResolutionLegacyUnverified || resolution.Reason != nil || resolution.Message != sentence {
					t.Fatalf("resolution = %q, reason = %v, message = %q, want %q", resolution.Resolution, resolution.Reason, resolution.Message, sentence)
				}
			})
		})
	}
}
