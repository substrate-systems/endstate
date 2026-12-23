package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	manualDemo      = `{"id": "demo", "refs": {"windows": "Example.Demo"}, "manual": {"verifyPath": "/nonexistent/demo"}}`
	manualDemoNoRef = `{"id": "demo", "manual": {"verifyPath": "/nonexistent/demo"}}`
	manualDemoOther = `{"id": "demo", "driver": "winget", "refs": {"windows": "Example.Demo"}, "manual": {"verifyPath": "/nonexistent/demo"}}`
	brewPlayer      = `{"id": "player", "driver": "brew", "refs": {"darwin": "cask:player"}}`
)

// workingBackends makes every backend that a run asks for present.
func workingBackends(t *testing.T) {
	original := bootstrapBackendsFn
	bootstrapBackendsFn = func(backends []bootstrap.Backend, _ bool, _ Consent, _ *events.Emitter) (map[bootstrap.Backend]bool, *envelope.Error) {
		available := map[bootstrap.Backend]bool{}
		for _, b := range backends {
			available[b] = true
		}
		return available, nil
	}
	t.Cleanup(func() { bootstrapBackendsFn = original })
}

// Where Nix works, a list with a manual app takes the Nix route, so --prune removes
// what the list does not have. A list for other package managers only does not.
func TestPruneWithManualAppsWhereNixWorks(t *testing.T) {
	for _, tt := range []struct {
		name, apps string
		prunes     bool
	}{
		{"a manual app", manualDemo, true},
		{"a manual app without a reference", manualDemoNoRef, true},
		{"a manual and a brew app", manualDemo + "," + brewPlayer, true},
		{"a manual app of another package manager", manualDemoOther, false},
		{"a brew app", brewPlayer, false},
	} {
		for _, dryRun := range []bool{true, false} {
			t.Run(tt.name, func(t *testing.T) {
				t.Setenv("ENDSTATE_ROOT", t.TempDir())
				placeOnHostOS(t, "darwin")
				workingBackends(t)
				nix := &fakeRealizer{currentSet: driftSet(5), removeResult: realizer.Result{Advanced: true, ToGeneration: 6}}
				path := writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [`+tt.apps+`]}`)
				withRealizerAndBrew(nix, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, func() {
					raw, envErr := RunApply(ApplyFlags{Manifest: path, DryRun: dryRun, Prune: true, Confirm: true})
					if envErr != nil {
						t.Fatalf("RunApply: %+v", envErr)
					}
					var want []string
					if tt.prunes {
						want = []string{"jq", "ripgrep"}
					}
					got := raw.(*ApplyResult).Pruned
					if !slices.Equal(got, want) {
						t.Errorf("dry run %v: pruned = %v, want %v", dryRun, got, want)
					}
					if removed := nix.removeCalls > 0; removed != (tt.prunes && !dryRun) {
						t.Errorf("dry run %v: remove calls = %d", dryRun, nix.removeCalls)
					}
				})
			})
		}
	}
}

// The saved settings of a manual app are restored where Nix works, and where the run sets it up.
func TestTheSettingsOfAManualAppAreRestored(t *testing.T) {
	for name, works := range map[string]bool{"Nix works": true, "the run sets Nix up": false} {
		t.Run(name, func(t *testing.T) { testSettingsOfAManualApp(t, works) })
	}
}

func testSettingsOfAManualApp(t *testing.T, nixWorks bool) {
	placeOnHostOS(t, "darwin")
	original := bootstrapBackendsFn
	bootstrapBackendsFn = realEnsureBackends
	t.Cleanup(func() { bootstrapBackendsFn = original })
	backends := &bootstrap.Bootstrapper{
		Detect:  func(bootstrap.Backend) (bool, error) { return nixWorks, nil },
		Install: func(bootstrap.Backend) error { nixWorks = true; return nil },
		Verify:  func(bootstrap.Backend) (bool, error) { return nixWorks, nil },
	}
	manifestDir := t.TempDir()
	payloadRoot := filepath.Join(manifestDir, "configs", "capture-a")
	if err := os.MkdirAll(payloadRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadRoot, "settings.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	payloadManifest, err := bundle.BuildPayloadManifest(payloadRoot)
	if err != nil {
		t.Fatal(err)
	}
	targetRoot := filepath.Join(t.TempDir(), "Example 1.0")
	if err := os.MkdirAll(targetRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetRoot, "settings.json"), []byte(`{"theme":"light"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	snapshotPath, captureRevision := writeCommandTestModuleSnapshot(t, manifestDir, "apps.example")
	mf := manifest.Manifest{
		Version: 2, Name: "demo", Restore: []manifest.RestoreEntry{},
		Apps: []manifest.App{{ID: "example", Refs: map[string]string{"windows": "Vendor.App"}, Manual: &manifest.ManualApp{VerifyPath: targetRoot}}},
		ConfigCaptures: []manifest.ConfigCapture{{
			CaptureID: "capture-a", ModuleID: "apps.example", ConfigSetID: "preferences",
			SourceInstance: manifest.ConfigSourceInstance{
				ID: "source-a", DetectorID: "source", RawVersion: "1.0", NormalizedVersion: "1",
				Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "package", Backend: "winget", Ref: "Vendor.App"},
			},
			SourceGeneration: "g1", SourceGenerationFingerprint: digest,
			CaptureModule: manifest.CaptureModuleProvenance{SchemaVersion: 2, ContentHash: captureRevision, SnapshotPath: snapshotPath},
			PayloadRoot:   "configs/capture-a", PayloadManifest: payloadManifest,
		}},
	}
	manifestPath := filepath.Join(manifestDir, "manifest.jsonc")
	encoded, _ := json.Marshal(mf)
	if err := os.WriteFile(manifestPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	module := &modules.Module{
		ID: "apps.example", ModuleSchemaVersion: 2, Revision: digest, Matches: modules.MatchCriteria{Winget: []string{"Vendor.App"}},
		Config: &modules.ConfigDef{
			InstanceDetectors: []modules.InstanceDetectorDef{{
				ID: "profiles", Type: "path", Glob: filepath.Join(filepath.Dir(targetRoot), "Example *"),
				VersionPattern: `^Example (?P<version>[0-9.]+)$`,
			}},
			Sets: []modules.ConfigSetDef{{
				ID: "preferences", Generations: []modules.GenerationDef{{
					ID: "g1", Order: 1, Fingerprint: digest,
					Matches: []modules.VersionSelectorDef{{VersionPattern: `^1\.0$`}},
					Restore: []modules.RestoreDef{{Type: "copy", Source: "settings.json", Target: `${instance.root}/settings.json`}},
				}},
			}},
		},
	}
	a, b, c := loadConfigRestoreCatalogFn, loadModuleCatalogFn, resolveRepoRootFn
	root := t.TempDir()
	loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return map[string]*modules.Module{module.ID: module}, nil, nil
	}
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{module.ID: module}, nil
	}
	resolveRepoRootFn = func() string { return root }
	t.Cleanup(func() { loadConfigRestoreCatalogFn, loadModuleCatalogFn, resolveRepoRootFn = a, b, c })
	withBootstrapperOn("darwin", backends, func() {
		withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, func() {
			if _, envErr := RunApply(ApplyFlags{Manifest: manifestPath, EnableRestore: true, BootstrapBackends: true}); envErr != nil {
				t.Fatalf("RunApply: %+v", envErr)
			}
		})
	})
	got, err := os.ReadFile(filepath.Join(targetRoot, "settings.json"))
	if err != nil || string(got) != `{"theme":"dark"}` {
		t.Errorf("settings = %s, %v; want the saved ones", got, err)
	}
}
