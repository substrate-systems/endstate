// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/validationmatrix"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func TestInstallJourneyExercisesDryRunThenNegativeAndPositiveVerification(t *testing.T) {
	plan := productionKubectlInstallPlan(t)
	toolRoot := t.TempDir()
	runtime := &scenarioRuntime{
		Module: &modules.Module{ID: plan.ModuleID, Revision: plan.ModuleRevision},
		Scenario: validationmatrix.Scenario{
			ID: plan.ScenarioID, Mode: validationmatrix.ScenarioInstallContract,
			MinimumAssertions: map[string]int{validationmatrix.AssertionAppReferences: 1, validationmatrix.AssertionVerify: 1},
		},
		InstallPlan: plan, ToolRoot: toolRoot,
	}
	executor := &installJourneyFixture{executable: filepath.Join(toolRoot, "kubectl.exe")}
	result := executeInstallJourney(context.Background(), runtime, executor)
	if result.Status != ResultStatusPassed || result.Failure != nil {
		t.Fatalf("install journey = %+v", result)
	}
	if !reflect.DeepEqual(executor.calls, []string{"apply-dry-run", "verify-absent", "verify-present"}) {
		t.Fatalf("calls = %v", executor.calls)
	}
	if !reflect.DeepEqual(result.AssertionCounts, map[string]int{validationmatrix.AssertionAppReferences: 1, validationmatrix.AssertionVerify: 1}) {
		t.Fatalf("assertion counts = %v", result.AssertionCounts)
	}
	wantProof := []validationmatrix.ProofLevel{validationmatrix.ProofCatalog, validationmatrix.ProofEngineContract}
	if !reflect.DeepEqual(result.ProofLevels, wantProof) {
		t.Fatalf("proof levels = %v", result.ProofLevels)
	}
}

type installJourneyFixture struct {
	calls      []string
	executable string
}

func (fixture *installJourneyFixture) ApplyDryRun(context.Context, *scenarioRuntime) *Failure {
	fixture.calls = append(fixture.calls, "apply-dry-run")
	if _, err := os.Lstat(fixture.executable); !os.IsNotExist(err) {
		return fail(CodeIsolationFailure, "apply", "toolRoot", "verifier existed before dry-run")
	}
	return nil
}

func (fixture *installJourneyFixture) VerifyAbsent(context.Context, *scenarioRuntime) *Failure {
	fixture.calls = append(fixture.calls, "verify-absent")
	if _, err := os.Lstat(fixture.executable); !os.IsNotExist(err) {
		return fail(CodeIsolationFailure, "verify", "toolRoot", "negative verifier was not absent")
	}
	return nil
}

func (fixture *installJourneyFixture) VerifyPresent(context.Context, *scenarioRuntime) *Failure {
	fixture.calls = append(fixture.calls, "verify-present")
	info, err := os.Lstat(fixture.executable)
	if err != nil || !info.Mode().IsRegular() {
		return fail(CodeIsolationFailure, "verify", "toolRoot", "positive verifier was not materialized")
	}
	return nil
}

func TestCompileSelectionRoutesInstallContractWithoutV2FixtureFallback(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(t.TempDir(), "endstate.exe")
	if err := os.WriteFile(engine, []byte("engine"), 0o700); err != nil {
		t.Fatal(err)
	}
	selected, failure := compileSelection(Request{
		EnginePath: engine, RepoRoot: repo, ModuleID: "apps.kubectl", ScenarioID: "install-v1",
		ResultPath: filepath.Join(t.TempDir(), "result.json"),
	}, time.Now().UTC())
	if failure != nil {
		t.Fatalf("compile selection: %+v", failure)
	}
	if selected.installPlan == nil || selected.installPlan.Inventory.Ref != "Kubernetes.kubectl" {
		t.Fatalf("install plan = %+v", selected.installPlan)
	}
}

func TestCompileInstallContractBindsExactProductionKubectlAuthority(t *testing.T) {
	repo := filepath.Clean(filepath.Join("..", "..", ".."))
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog.Modules["apps.kubectl"]
	record := catalog.Records["apps.kubectl"]
	if mod == nil {
		t.Fatal("production kubectl module is absent")
	}
	if len(record.Synthetic.Scenarios) != 1 {
		t.Fatalf("kubectl scenario count = %d, want 1", len(record.Synthetic.Scenarios))
	}

	plan, failure := compileInstallContract(mod, record.Synthetic.Scenarios[0])
	if failure != nil {
		t.Fatalf("compile install contract: %+v", failure)
	}
	if plan.ModuleID != "apps.kubectl" || plan.ModuleRevision != mod.Revision || plan.ScenarioID != "install-v1" {
		t.Fatalf("compiled identity = %+v", plan)
	}
	if plan.Inventory.AppID != "kubernetes-kubectl" || plan.Inventory.Driver != "winget" || plan.Inventory.Ref != "Kubernetes.kubectl" || plan.Inventory.Source != "winget" || plan.Inventory.InitialState != "present" {
		t.Fatalf("compiled inventory = %+v", plan.Inventory)
	}
	if len(plan.Verifiers) != 1 || plan.Verifiers[0].Type != "command-exists" || plan.Verifiers[0].Command != "kubectl" || plan.CommandExecutable != "kubectl.exe" {
		t.Fatalf("compiled verifier authority = %+v executable=%q", plan.Verifiers, plan.CommandExecutable)
	}
}

func TestCompileInstallContractBindsExactProductionVerifierAuthority(t *testing.T) {
	tests := []struct {
		moduleID string
		want     modules.VerifyDef
	}{
		{"apps.kubectl", modules.VerifyDef{Type: "command-exists", Command: "kubectl"}},
		{"apps.brave", modules.VerifyDef{Type: "file-exists", Path: `%ProgramFiles%\BraveSoftware\Brave-Browser\Application\brave.exe`}},
		{"apps.clementine", modules.VerifyDef{Type: "registry-key-exists", Path: `HKCU:\Software\Clementine\Clementine`}},
	}
	for _, test := range tests {
		t.Run(test.moduleID, func(t *testing.T) {
			_, mod, scenario := productionInstallAuthority(t, test.moduleID)
			plan, failure := compileInstallContract(mod, scenario)
			if failure != nil {
				t.Fatalf("compile install contract: %+v", failure)
			}
			if !reflect.DeepEqual(plan.Verifiers, []modules.VerifyDef{test.want}) {
				t.Fatalf("verifiers = %+v, want %+v", plan.Verifiers, []modules.VerifyDef{test.want})
			}
		})
	}
}

func TestCompileInstallContractInstallsFirstOfSeveralWingetIDs(t *testing.T) {
	_, mod, scenario := productionInstallAuthority(t, "apps.syncthing")
	if len(mod.Matches.Winget) < 2 {
		t.Fatalf("winget IDs = %v, the test needs a module with alternatives", mod.Matches.Winget)
	}
	plan, failure := compileInstallContract(mod, scenario)
	if failure != nil {
		t.Fatalf("compile install contract: %+v", failure)
	}
	if plan.Inventory.Driver != "winget" || plan.Inventory.Ref != mod.Matches.Winget[0] {
		t.Fatalf("inventory = %+v, want the first of %v", plan.Inventory, mod.Matches.Winget)
	}
}

// A program that no package manager has still gets its verifier exercised. The
// contract then names no package, so nothing in the row can claim one.
func TestInstallContractWithoutAPackageExercisesOnlyTheVerifier(t *testing.T) {
	_, mod, scenario := productionKubectlAuthority(t)
	for name, matches := range map[string]modules.MatchCriteria{
		"exe":       {Exe: []string{"kubectl.exe"}},
		"uninstall": {UninstallDisplayName: []string{"^kubectl"}},
		"path":      {PathExists: []string{`%ProgramFiles%\kubectl`}},
	} {
		t.Run(name, func(t *testing.T) {
			candidate := *mod
			candidate.Matches = matches
			raw, err := json.Marshal(&candidate)
			if err != nil {
				t.Fatal(err)
			}
			packageless, err := modules.ParseModuleJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			plan, failure := compileInstallContract(packageless, scenario)
			if failure != nil {
				t.Fatal(failure)
			}
			if len(plan.PackageKeys) != 0 || plan.Inventory.Driver != "validation" || plan.Inventory.Ref != "kubectl" {
				t.Fatalf("plan = %+v, want no package", plan)
			}
			if projected := installManifestProjection(plan); !reflect.DeepEqual(projected.ConfigModules, []string{"apps.kubectl"}) || projected.Apps[0].Driver != "validation" {
				t.Fatalf("manifest = %+v, want the module instead of a package", projected)
			}

			toolRoot := t.TempDir()
			executor := &installJourneyFixture{executable: filepath.Join(toolRoot, "kubectl.exe")}
			result := executeInstallJourney(context.Background(), &scenarioRuntime{Module: packageless, Scenario: scenario, InstallPlan: plan, ToolRoot: toolRoot}, executor)
			if result.Status != ResultStatusPassed || !reflect.DeepEqual(executor.calls, []string{"verify-absent", "verify-present"}) {
				t.Fatalf("calls = %v result = %+v", executor.calls, result)
			}
		})
	}
}

// Only a module that states in its sidecar that a person must install the
// program may leave out the package. A lost package ID stays a failure.
func TestInstallContractWithoutAPackageNeedsTheManualLiveMode(t *testing.T) {
	const moduleJSON = `{
  "id":"apps.fixture","displayName":"Fixture","sensitivity":"none",
  "matches":{"winget":[],"exe":["Fixture.exe"]},
  "verify":[{"type":"file-exists","path":"%ProgramFiles%\\Fixture"}]
}`
	mod, err := modules.ParseModuleJSON([]byte(moduleJSON))
	if err != nil {
		t.Fatal(err)
	}
	for mode, accepted := range map[validationmatrix.LiveMode]bool{
		validationmatrix.LiveCandidate: false,
		validationmatrix.LiveManual:    true,
	} {
		t.Run(string(mode), func(t *testing.T) {
			repo, engine, resultPath := writeSelectionRepository(t)
			record := fmt.Sprintf(`{"schemaVersion":1,"moduleId":"apps.fixture","moduleRevision":%q,"synthetic":{"scenarios":[{"id":"install-v1","mode":"install-contract"}]},"live":{"mode":%q}}`, mod.Revision, mode)
			directory := filepath.Join(repo, "modules", "apps", "fixture")
			for name, data := range map[string]string{"module.jsonc": moduleJSON, "validation.jsonc": record} {
				if err := os.WriteFile(filepath.Join(directory, name), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			selected, failure := compileSelection(Request{EnginePath: engine, RepoRoot: repo, ModuleID: mod.ID, ScenarioID: "install-v1", ResultPath: resultPath}, time.Now().UTC())
			if accepted {
				if failure != nil || selected.installPlan == nil {
					t.Fatalf("selection = %+v failure = %+v", selected, failure)
				}
			} else if failure == nil || failure.Coordinate != "matches" {
				t.Fatalf("failure = %+v, want a refusal of the missing package", failure)
			}
		})
	}
}

func TestCompileInstallContractPinsAllProductionVerifierFamilies(t *testing.T) {
	repo := filepath.Clean(filepath.Join("..", "..", ".."))
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for moduleID, record := range catalog.Records {
		for _, scenario := range record.Synthetic.Scenarios {
			if scenario.Mode != validationmatrix.ScenarioInstallContract {
				continue
			}
			verifiers := catalog.Modules[moduleID].Verify
			if len(verifiers) != 1 || verifiers[0].Type == "command-exists" {
				continue
			}
			plan, failure := compileInstallContract(catalog.Modules[moduleID], scenario)
			if failure != nil {
				t.Fatalf("%s/%s: %+v", moduleID, scenario.ID, failure)
			}
			if len(plan.Verifiers) != 1 {
				t.Fatalf("%s/%s verifier count = %d", moduleID, scenario.ID, len(plan.Verifiers))
			}
			if plan.Verifiers[0].Type != verifiers[0].Type {
				t.Fatalf("%s changed verifier family", moduleID)
			}
			counts[plan.Verifiers[0].Type]++
		}
	}
	if len(counts) != 2 || counts["file-exists"] == 0 || counts["registry-key-exists"] == 0 {
		t.Fatalf("install verifier catalog counts = %v", counts)
	}
}

func TestCompileInstallContractRejectsUnsupportedAndDriftedAuthority(t *testing.T) {
	_, mod, scenario := productionKubectlAuthority(t)
	tests := []struct {
		name      string
		mutable   bool
		mutate    func(*modules.Module, *validationmatrix.Scenario)
		wantCoord string
	}{
		{"mutable catalog identity", true, func(value *modules.Module, _ *validationmatrix.Scenario) { value.ID = "apps.foreign" }, "module"},
		{"no app reference", false, func(value *modules.Module, _ *validationmatrix.Scenario) { value.Matches = modules.MatchCriteria{} }, "matches"},
		{"blank exe without a package", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Matches = modules.MatchCriteria{Exe: []string{" "}}
		}, "matches"},
		{"capture without a package", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Matches.Winget = nil
			value.Capture = &modules.CaptureDef{Files: []modules.CaptureFile{{Source: `%APPDATA%\kubectl\config`, Dest: "apps/kubectl/config"}}}
		}, "operations"},
		{"ambiguous package refs", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Matches.Chocolatey = []string{"kubernetes-cli"}
		}, "matches"},
		{"noncanonical package ref", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Matches.Winget[0] = " Kubernetes.kubectl "
		}, "matches"},
		{"noncanonical alternative package ref", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Matches.Winget = append(value.Matches.Winget, " Kubernetes.kubectl.Preview")
		}, "matches"},
		{"config restore", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Restore = []modules.RestoreDef{{Type: "copy"}}
		}, "operations"},
		{"file verifier with raw absolute path", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "file-exists", Path: `C:\host\kubectl.exe`}}
		}, "verify[0].path"},
		{"file verifier with foreign field", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "file-exists", Path: `%APPDATA%\kubectl.exe`, Command: "kubectl"}}
		}, "verify[0]"},
		{"file verifier with unknown alias", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "file-exists", Path: `%FOREIGN%\kubectl.exe`}}
		}, "verify[0].path"},
		{"file verifier with traversal", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "file-exists", Path: `%APPDATA%\Vendor\..\kubectl.exe`}}
		}, "verify[0].path"},
		{"file verifier with empty path component", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "file-exists", Path: `%APPDATA%\Vendor\\kubectl.exe`}}
		}, "verify[0].path"},
		{"registry verifier with HKLM path", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "registry-key-exists", Path: `HKLM:\Software\Vendor`}}
		}, "verify[0].path"},
		{"registry verifier with value field", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "registry-key-exists", Path: `HKCU:\Software\Vendor`, ValueName: "Setting"}}
		}, "verify[0]"},
		{"registry value equals", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = []modules.VerifyDef{{Type: "registry-value-equals", Path: `HKCU:\Software\Vendor`, ValueName: "Setting", Data: "1"}}
		}, "verify[0]"},
		{"escaping command verifier", false, func(value *modules.Module, _ *validationmatrix.Scenario) { value.Verify[0].Command = `..\kubectl` }, "verify[0].command"},
		{"duplicate verifier", false, func(value *modules.Module, _ *validationmatrix.Scenario) {
			value.Verify = append(value.Verify, value.Verify[0])
		}, "verify"},
		{"declarative fixture", false, func(_ *modules.Module, value *validationmatrix.Scenario) {
			value.Fixture = validationmatrix.Fixture{Type: validationmatrix.FixtureDeclarative, Path: "fixture.json", SHA256: "deadbeef"}
		}, "fixture.type"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate, err := modules.ParseModuleJSON(mod.CanonicalSnapshot())
			if err != nil {
				t.Fatal(err)
			}
			candidateScenario := scenario
			test.mutate(candidate, &candidateScenario)
			if !test.mutable {
				raw, err := json.Marshal(candidate)
				if err != nil {
					t.Fatal(err)
				}
				candidate, err = modules.ParseModuleJSON(raw)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, failure := compileInstallContract(candidate, candidateScenario); failure == nil || failure.Coordinate != test.wantCoord {
				t.Fatalf("failure = %+v, want coordinate %q", failure, test.wantCoord)
			}
		})
	}
}

func TestInstallLedgerRejectsSkippedVacuousAndInflatedProof(t *testing.T) {
	_, _, scenario := productionKubectlAuthority(t)
	counts := map[string]int{validationmatrix.AssertionAppReferences: 1, validationmatrix.AssertionVerify: 1}
	wantProof := []validationmatrix.ProofLevel{validationmatrix.ProofCatalog, validationmatrix.ProofEngineContract}
	if proof, failure := evaluateAssertions(scenario, counts, OperationCounts{Executed: 1}, wantProof); failure != nil || !reflect.DeepEqual(proof, wantProof) {
		t.Fatalf("exact install ledger proof=%v failure=%+v", proof, failure)
	}
	for _, test := range []struct {
		name   string
		counts map[string]int
		ops    OperationCounts
		proof  []validationmatrix.ProofLevel
	}{
		{"zero verifier", map[string]int{validationmatrix.AssertionAppReferences: 1, validationmatrix.AssertionVerify: 0}, OperationCounts{Executed: 1}, wantProof},
		{"foreign assertion", map[string]int{validationmatrix.AssertionAppReferences: 1, validationmatrix.AssertionVerify: 1, "future": 1}, OperationCounts{Executed: 1}, wantProof},
		{"all skipped", counts, OperationCounts{Skipped: 1}, wantProof},
		{"missing proof", counts, OperationCounts{Executed: 1}, []validationmatrix.ProofLevel{validationmatrix.ProofCatalog}},
		{"live install inflation", counts, OperationCounts{Executed: 1}, []validationmatrix.ProofLevel{validationmatrix.ProofCatalog, validationmatrix.ProofEngineContract, validationmatrix.ProofLiveInstall}},
		{"roundtrip inflation", counts, OperationCounts{Executed: 1}, []validationmatrix.ProofLevel{validationmatrix.ProofCatalog, validationmatrix.ProofEngineContract, validationmatrix.ProofConfigRoundtripV1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, failure := evaluateAssertions(scenario, test.counts, test.ops, test.proof); failure == nil {
				t.Fatal("invalid install ledger was accepted")
			}
		})
	}
}

func TestInstallExecutorRejectsHostPATHContamination(t *testing.T) {
	plan := productionKubectlInstallPlan(t)
	runtime := &scenarioRuntime{InstallPlan: plan, ToolRoot: t.TempDir(), OriginalEnvironment: map[string]string{}}
	executor := &cliJourneyExecutor{runtime: runtime, environment: childEnvironment(runtime)}
	for index, value := range executor.environment {
		if strings.HasPrefix(strings.ToUpper(value), "PATH=") {
			executor.environment[index] = value + string(os.PathListSeparator) + `C:\host-tools`
		}
	}
	if failure := executor.assertInstallPATH(); failure == nil || failure.Coordinate != "PATH" {
		t.Fatalf("PATH contamination failure = %+v", failure)
	}
}

func TestMaterializeInstallVerifierUsesValidationContextForFileVerifier(t *testing.T) {
	_, module, scenario := productionInstallAuthority(t, "apps.brave")
	plan, failure := compileInstallContract(module, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	runtime := fixtureScenarioRuntime(t)
	runtime.Module = module
	runtime.InstallPlan = plan
	if failure := materializeInstallVerifier(runtime); failure != nil {
		t.Fatalf("materialize file verifier = %+v", failure)
	}
	path, err := runtime.validationContext().ResolveHostPath(module.Verify[0].Path, validationmode.HostPathPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("file verifier fixture = %v, %v; want contained regular file", info, err)
	}
}

func TestInstallRegistryVerifierUsesPreownedFixtureForNegativeAndPositiveChecks(t *testing.T) {
	_, module, scenario := productionInstallAuthority(t, "apps.clementine")
	plan, failure := compileInstallContract(module, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	runtime := fixtureScenarioRuntime(t)
	runtime.Module = module
	runtime.InstallPlan = plan
	fixture := &runtimeRegistryFixture{}
	runtime.RegistryFixture = fixture
	if failure := assertInstallVerifier(runtime, false); failure != nil {
		t.Fatalf("negative registry verifier = %+v", failure)
	}
	if failure := materializeInstallVerifier(runtime); failure != nil {
		t.Fatalf("materialize registry verifier = %+v", failure)
	}
	if failure := assertInstallVerifier(runtime, true); failure != nil {
		t.Fatalf("positive registry verifier = %+v", failure)
	}
	if !reflect.DeepEqual(fixture.calls, []string{"prove-absent", "prove-absent", "materialize", "snapshot", "snapshot"}) {
		t.Fatalf("registry verifier calls = %v", fixture.calls)
	}
}

func TestPreparedInstallRegistryVerifierReusesOwnedFixtureThroughFinalCleanup(t *testing.T) {
	selected := registryInstallSelection(t)
	fixture := &runtimeRegistryFixture{}
	factoryCalls := 0
	result, err := runSelectedScenarioWithRegistryFixtureFactory(context.Background(), selected, func(*validationmode.Context) (scenarioRegistryFixture, error) {
		factoryCalls++
		return fixture, nil
	}, func(ctx context.Context, _ *selection, runtime *scenarioRuntime) Result {
		return executeInstallJourney(ctx, runtime, registryInstallExecutor{})
	})
	if err != nil || result.Status != ResultStatusPassed || result.Failure != nil {
		t.Fatalf("prepared install journey = %+v, %v", result, err)
	}
	if factoryCalls != 1 || registryFixtureCallCount(fixture, "cleanup") != 2 {
		t.Fatalf("registry ownership = factory:%d cleanup:%d calls:%v", factoryCalls, registryFixtureCallCount(fixture, "cleanup"), fixture.calls)
	}
	if !reflect.DeepEqual(fixture.calls, []string{"cleanup", "prove-absent", "prove-absent", "prove-absent", "materialize", "snapshot", "snapshot", "cleanup"}) {
		t.Fatalf("registry verifier calls = %v", fixture.calls)
	}
}

type registryInstallExecutor struct{}

func (registryInstallExecutor) ApplyDryRun(context.Context, *scenarioRuntime) *Failure   { return nil }
func (registryInstallExecutor) VerifyAbsent(context.Context, *scenarioRuntime) *Failure  { return nil }
func (registryInstallExecutor) VerifyPresent(context.Context, *scenarioRuntime) *Failure { return nil }

func TestInstallManifestProjectsVerifierWithoutClaimingConfigPayloadOwnership(t *testing.T) {
	plan := productionKubectlInstallPlan(t)
	value := installManifestProjection(plan)
	if len(value.ConfigModules) != 0 || len(value.Restore) != 0 {
		t.Fatalf("install manifest claimed config payload ownership: configModules=%v restore=%v", value.ConfigModules, value.Restore)
	}
	if len(value.Verify) != 1 || value.Verify[0].Type != "command-exists" || value.Verify[0].Command != "kubectl" {
		t.Fatalf("install verifier projection = %+v", value.Verify)
	}
}

func productionKubectlInstallPlan(t *testing.T) *InstallContractPlan {
	t.Helper()
	_, mod, scenario := productionKubectlAuthority(t)
	plan, failure := compileInstallContract(mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	return plan
}

func registryInstallSelection(t *testing.T) *selection {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(t.TempDir(), "endstate.exe")
	if err := os.WriteFile(engine, []byte("engine"), 0o700); err != nil {
		t.Fatal(err)
	}
	selected, failure := compileSelection(Request{EnginePath: engine, RepoRoot: repo, ModuleID: "apps.clementine", ScenarioID: "install-v1", ResultPath: filepath.Join(t.TempDir(), "result.json")}, time.Now().UTC())
	if failure != nil {
		t.Fatalf("compile registry install selection: %+v", failure)
	}
	return selected
}

func productionKubectlAuthority(t *testing.T) (*validationmatrix.Catalog, *modules.Module, validationmatrix.Scenario) {
	return productionInstallAuthority(t, "apps.kubectl")
}

func productionInstallAuthority(t *testing.T, moduleID string) (*validationmatrix.Catalog, *modules.Module, validationmatrix.Scenario) {
	t.Helper()
	repo := filepath.Clean(filepath.Join("..", "..", ".."))
	catalog, err := validationmatrix.LoadCatalog(repo, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	mod := catalog.Modules[moduleID]
	record := catalog.Records[moduleID]
	if mod == nil || len(record.Synthetic.Scenarios) != 1 {
		t.Fatalf("production install authority is absent for %s: module=%v scenarios=%d", moduleID, mod != nil, len(record.Synthetic.Scenarios))
	}
	return catalog, mod, record.Synthetic.Scenarios[0]
}
