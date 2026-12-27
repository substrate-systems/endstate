// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/validationmatrix"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// The Windows run of these contracts goes through the built engine. Here the
// production collector meets the same fixture on every system.
func TestReviewedMultiTargetCaptureContractsCaptureTheirFixture(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for moduleID, wantTargets := range reviewedMultiTargetCaptureContracts {
		t.Run(moduleID, func(t *testing.T) {
			mod := catalog.Modules[moduleID]
			scenario := catalog.Records[moduleID].Synthetic.Scenarios[0]
			plan, failure := compileCaptureContractAt(repo, mod, scenario)
			if failure != nil {
				t.Fatalf("compile: %+v", failure)
			}
			runtime := captureContractEngineRuntime(t, mod, scenario, plan)
			proveCaptureContractWithEngine(t, runtime, wantTargets)
		})
	}
}

// A folder capture proves the file that the globs let through, and that the
// files beside it which they do not let through stay out of the save.
func TestCaptureContractFolderHoldsOnlyWhatTheGlobsLetThrough(t *testing.T) {
	repo, mod, scenario := folderCaptureContractFixture(t, folderCaptureContractModule, "directory")
	plan, failure := compileCaptureContractAt(repo, mod, scenario)
	if failure != nil {
		t.Fatalf("compile: %+v", failure)
	}
	folder := plan.Targets[1]
	if !folder.Directory || !bundle.ConfigPathIncluded(folder.Included, mod.Capture.Files[1].IncludeGlobs) || len(folder.Excluded) != 3 {
		t.Fatalf("folder target = %+v, want one file that travels and three that do not", folder)
	}
	runtime := captureContractEngineRuntime(t, mod, scenario, plan)
	proveCaptureContractWithEngine(t, runtime, 2)

	loose := *mod
	capture := *mod.Capture
	loose.Capture = &capture
	for name, change := range map[string]func(){
		"include globs ignored": func() {
			capture.Files = append([]modules.CaptureFile(nil), mod.Capture.Files...)
			capture.Files[1].IncludeGlobs = nil
		},
		"exclude globs ignored": func() { capture.Files, capture.ExcludeGlobs = mod.Capture.Files, nil },
	} {
		change()
		if failure := plan.MaterializeCaptured(); failure != nil {
			t.Fatalf("materialize: %+v", failure)
		}
		runtime.Module = &loose
		artifact, _ := captureContractWithEngine(t, runtime, "loose.zip")
		runtime.Module = mod
		if _, failure := inspectCaptureContractArtifact(runtime, artifact); failure == nil {
			t.Fatalf("%s: the contract accepted a file that must not travel", name)
		}
	}
}

func TestCompileCaptureContractRejectsFolderWithoutProof(t *testing.T) {
	for name, test := range map[string]struct{ module, kind, coordinate string }{
		"include globs on a file":    {folderCaptureContractModule, "file", "capture.files[1].includeGlobs"},
		"include globs pass all":     {strings.Replace(folderCaptureContractModule, `"**\\*.lua"`, `"*"`, 1), "directory", "capture.files[1].includeGlobs"},
		"exclude glob takes it":      {strings.Replace(folderCaptureContractModule, `**\\Cache\\**`, `*.lua`, 1), "directory", "capture.excludeGlobs"},
		"exclude glob has no sample": {strings.Replace(folderCaptureContractModule, `**\\Cache\\**`, `**\\Cach?\\**`, 1), "directory", "capture.excludeGlobs"},
		"secret takes it": {strings.Replace(folderCaptureContractModule, `"capture"`, `"secrets":{"files":["%APPDATA%\\Fixture Capture\\Scripts\\*.lua"],"restorer":"warn-only"},"capture"`, 1),
			"directory", "capture.files[1].source"},
		"unknown kind": {folderCaptureContractModule, "socket", "capture.files[1]"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, mod, scenario := folderCaptureContractFixture(t, test.module, test.kind)
			if plan, failure := compileCaptureContractAt(repo, mod, scenario); failure == nil || failure.Coordinate != test.coordinate {
				t.Fatalf("plan = %+v, failure = %+v, want a failure at %s", plan, failure, test.coordinate)
			}
		})
	}
}

const folderCaptureContractModule = `{
	"id":"apps.fixture-capture","displayName":"Fixture Capture","sensitivity":"none",
	"matches":{"winget":["Vendor.FixtureCapture"]},
	"verify":[{"type":"file-exists","path":"%APPDATA%\\Fixture Capture"}],
	"restore":[{"type":"copy","source":"./payload/apps/fixture-capture/Scripts","target":"%APPDATA%\\Fixture Capture\\Scripts","backup":true,"optional":true}],
	"capture":{"files":[
		{"source":"%APPDATA%\\Fixture Capture\\Scripts.toml","dest":"apps/fixture-capture/Scripts.toml","optional":true},
		{"source":"%APPDATA%\\Fixture Capture\\Scripts","dest":"apps/fixture-capture/Scripts","optional":true,"includeGlobs":["**\\*.lua"]}
	],"excludeGlobs":["**\\Cache\\**","**\\packs\\drafts\\**"]}
}`

func folderCaptureContractFixture(t *testing.T, module, folderKind string) (string, *modules.Module, validationmatrix.Scenario) {
	t.Helper()
	mod, err := modules.ParseModuleJSON([]byte(module))
	if err != nil {
		t.Fatal(err)
	}
	fixture := []byte(`{"schemaVersion":1,"entries":[{"coordinate":"capture.files[0]","kind":"file"},{"coordinate":"capture.files[1]","kind":"` + folderKind + `"}]}`)
	repo, name := t.TempDir(), "capture-contract-v1.jsonc"
	if err := os.WriteFile(filepath.Join(repo, name), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	return repo, mod, validationmatrix.Scenario{
		ID: "reviewed-capture-v1", Mode: validationmatrix.ScenarioCaptureContract,
		Fixture: validationmatrix.Fixture{Type: validationmatrix.FixtureDeclarative, Path: name, SHA256: fmt.Sprintf("%x", sha256.Sum256(fixture))},
		Review:  &validationmatrix.OneWayReview{Decision: "approved-one-way"},
	}
}

// proveCaptureContractWithEngine takes the steps of the contract's journey, with
// the production collector in place of the built engine.
func proveCaptureContractWithEngine(t *testing.T, runtime *scenarioRuntime, wantTargets int) {
	t.Helper()
	if err := runtime.prepareGuardsAndTools(); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if failure := runtime.CapturePlan.MaterializeCaptured(); failure != nil {
		t.Fatalf("materialize: %+v", failure)
	}
	artifact, captured := captureContractWithEngine(t, runtime, "captured.zip")
	if len(captured.LegacyModules) != 1 || len(captured.CaptureWarnings) != 0 || captured.SensitiveExcluded != 0 {
		t.Fatalf("capture = %+v, want one module without warnings", captured)
	}
	if module := captured.LegacyModules[0]; module.FilesCaptured != wantTargets || !exactStrings(module.Paths, captureContractPayloadPaths(runtime)) {
		t.Fatalf("captured module = %+v, want %v", module, captureContractPayloadPaths(runtime))
	}
	declared := captured.Saved[runtime.Module.ID]
	if files := slices.Sorted(maps.Keys(declared.Files)); declared.Entries != len(runtime.CapturePlan.Restores) || !exactStrings(files, captureContractDestinations(runtime)) {
		t.Fatalf("the capture names %d entries and %v, want %d and %v", declared.Entries, files, len(runtime.CapturePlan.Restores), captureContractDestinations(runtime))
	}
	evidence, failure := inspectCaptureContractArtifact(runtime, artifact)
	if failure != nil {
		t.Fatalf("artifact: %+v", failure)
	}
	if got := evidence.AssertionCounts[validationmatrix.AssertionPayload]; got != wantTargets {
		t.Fatalf("payload assertions = %d, want %d", got, wantTargets)
	}
	if failure := runtime.CapturePlan.MaterializeOptionalAbsent(); failure != nil {
		t.Fatalf("remove: %+v", failure)
	}
	artifact, _ = captureContractWithEngine(t, runtime, "absent.zip")
	if failure := validateOptionalCaptureArtifact(runtime, artifact); failure != nil {
		t.Fatalf("absent: %+v", failure)
	}
}

func captureContractEngineRuntime(t *testing.T, mod *modules.Module, scenario validationmatrix.Scenario, plan *CaptureContractPlan) *scenarioRuntime {
	t.Helper()
	plan.context = fixtureValidationContext(t, mod.ID, scenario.ID)
	plan.root = plan.context.Root()
	for index := range plan.Targets {
		resolved, err := plan.context.ResolveHostPath(plan.Targets[index].AuthoredSource, validationmode.HostPathPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		plan.Targets[index].Resolved = resolved
	}
	// Beside the sandbox: after the activation, t.TempDir can be the folder for temporary
	// files in the sandbox, and the child must not work there.
	authority, err := os.MkdirTemp(filepath.Dir(plan.root), "endstate-validation-task-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(authority) })
	child := filepath.Join(authority, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	return &scenarioRuntime{
		Module: mod, Scenario: scenario, CapturePlan: plan, Root: plan.root, Inventory: plan.Inventory,
		AuthorityRoot: authority, ChildWorkingDir: child, GuardRoot: filepath.Join(authority, "guards"),
	}
}

func captureContractWithEngine(t *testing.T, runtime *scenarioRuntime, name string) (string, *bundle.CaptureBundleResult) {
	t.Helper()
	manifestPath := filepath.Join(runtime.Root, "manifests", "source.jsonc")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, mustV2JSON(t, manifest.Manifest{
		Version: 1, Name: "captured", CaptureOS: "windows", AdditiveOnly: true, Captured: time.Now().UTC().Format(time.RFC3339),
		Apps: []manifest.App{{ID: runtime.Inventory.AppID, DisplayName: runtime.Inventory.DisplayName, Refs: map[string]string{"windows": runtime.Inventory.Ref}, SeenSource: capturedAppSource(runtime.Inventory)}},
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(runtime.Root, "manifests", name)
	captured, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: manifestPath, OutputPath: output, EndstateVersion: "test", OS: "windows",
		Modules: []*modules.Module{runtime.Module}, ValidationContext: runtime.CapturePlan.context,
	})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	return output, captured
}
