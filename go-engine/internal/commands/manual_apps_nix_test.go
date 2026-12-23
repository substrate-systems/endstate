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

// Where Nix works, the saved settings of a manual app are restored.
func TestTheSettingsOfAManualAppAreRestoredWhereNixWorks(t *testing.T) {
	placeOnHostOS(t, "darwin")
	workingBackends(t)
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
	withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, func() {
		if _, envErr := RunApply(ApplyFlags{Manifest: manifestPath, EnableRestore: true}); envErr != nil {
			t.Fatalf("RunApply: %+v", envErr)
		}
	})
	got, err := os.ReadFile(filepath.Join(targetRoot, "settings.json"))
	if err != nil || string(got) != `{"theme":"dark"}` {
		t.Errorf("settings = %s, %v; want the saved ones", got, err)
	}
}

// On a Mac without Nix, a list that can do its work without Nix asks for no setup of it.
func TestAMacAsksForTheSetupOfNixOnlyWhenTheListNeedsIt(t *testing.T) {
	const tool = `{"id": "tool", "refs": {"darwin": "nixpkgs#tool"}}`
	const home = `, "homeManager": {"flake": "path:/fixture#profile"}`
	for _, tt := range []struct {
		name, apps, rest string
		flags            ApplyFlags
		want             []string
	}{
		{name: "a manual app", apps: manualDemo},
		{name: "a manual app of another package manager", apps: manualDemoOther},
		{name: "a brew app", apps: brewPlayer, want: []string{"brew"}},
		{name: "a manual and a brew app", apps: manualDemo + "," + brewPlayer, want: []string{"brew"}},
		{name: "a manual app and a configuration that is not restored", apps: manualDemo, rest: home},
		{name: "a manual app and a configuration", apps: manualDemo, rest: home, flags: ApplyFlags{EnableRestore: true}, want: []string{"nix"}},
		{name: "a manual app and --prune", apps: manualDemo, flags: ApplyFlags{Prune: true, Confirm: true}, want: []string{"nix"}},
		{name: "a manual app and a Nix package", apps: manualDemo + "," + tool, want: []string{"nix"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			placeOnHostOS(t, "darwin")
			original := bootstrapBackendsFn
			bootstrapBackendsFn = realEnsureBackends
			t.Cleanup(func() { bootstrapBackendsFn = original })

			var setUp []string
			absent := &bootstrap.Bootstrapper{
				Detect:  func(bootstrap.Backend) (bool, error) { return false, nil },
				Install: func(b bootstrap.Backend) error { setUp = append(setUp, string(b)); return nil },
				Verify:  func(bootstrap.Backend) (bool, error) { return false, nil },
			}
			flags := tt.flags
			flags.Manifest = writeTempManifest(t, `{"version": 1, "name": "demo", "apps": [`+tt.apps+`]`+tt.rest+`}`)
			flags.BootstrapBackends = true
			withBootstrapperOn("darwin", absent, func() {
				withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, func() {
					if _, envErr := RunApply(flags); envErr != nil {
						t.Fatalf("RunApply: %+v", envErr)
					}
				})
			})
			if !slices.Equal(setUp, tt.want) {
				t.Errorf("set up %v, want %v", setUp, tt.want)
			}
		})
	}
}
