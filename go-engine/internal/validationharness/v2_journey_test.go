// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package validationharness

import (
	"context"
	"reflect"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/validationmatrix"
)

func TestV2MigrationTransitionFailureLaunchesNoFurtherChild(t *testing.T) {
	executor := &v2JourneyExecutorFixture{
		transitionFailure: fail(CodeMigrationContract, "transition", "packageState", "injected mismatch"),
	}
	runtime := &scenarioRuntime{
		Module: &modules.Module{ID: "apps.owncloud"},
		Scenario: validationmatrix.Scenario{
			ID: "migration-ignored-files-g1-to-g2", Mode: validationmatrix.ScenarioConfigMigrationV2,
		},
		V2Plan: &V2FixturePlan{},
	}

	result := executeV2Journey(context.Background(), runtime, executor)
	if result.Failure == nil || result.Failure.Code != CodeMigrationContract ||
		!reflect.DeepEqual(executor.calls, []string{"capture", "transition"}) {
		t.Fatalf("transition cutoff = result:%+v calls:%v", result, executor.calls)
	}
}

// The current definition has to replace the released one after the capture. Otherwise the
// rebuild would prove only that the released definition can read its own save.
func TestV2AcceptedSourceInstallsTheCurrentDefinitionAfterTheCapture(t *testing.T) {
	repo, mod, scenario := trackedV2Fixture(t, "apps.studio-one", "generation-preferences-g1-61e9f6f3c254")
	compiled, failure := compileV2FixtureAt(repo, mod, scenario)
	if failure != nil {
		t.Fatal(failure)
	}
	root := t.TempDir()
	runtime := &scenarioRuntime{Module: mod, Scenario: scenario, Root: root, V2Plan: &V2FixturePlan{Compiled: compiled}}
	installed := func() string {
		catalog, err := modules.GetCatalog(root)
		if err != nil || len(catalog) != 1 || catalog[mod.ID] == nil {
			t.Fatalf("validation root catalog = %v, %v", catalog, err)
		}
		return catalog[mod.ID].Revision
	}
	if err := copyProductionModule(mod, runtime.captureModule(), root); err != nil || installed() != compiled.SourceModule.Revision {
		t.Fatalf("the capture does not use the released definition: %v", err)
	}
	executor := &v2JourneyExecutorFixture{}
	executor.transition = func(evidence captureEvidence) *Failure {
		return (&cliJourneyExecutor{}).TransitionV2(context.Background(), runtime, evidence)
	}
	executor.rebuild = func() *Failure {
		if installed() != mod.Revision {
			t.Fatal("the rebuild does not use the current definition")
		}
		return fail(CodeExecutionFailure, "rebuild", "command", "stop here")
	}
	executeV2Journey(context.Background(), runtime, executor)
	if !reflect.DeepEqual(executor.calls, []string{"capture", "transition", "rebuild"}) {
		t.Fatalf("calls = %v", executor.calls)
	}
}

type v2JourneyExecutorFixture struct {
	calls             []string
	transitionFailure *Failure
	captureEvidence   captureEvidence
	transition        func(captureEvidence) *Failure
	rebuild           func() *Failure
}

func (executor *v2JourneyExecutorFixture) CaptureV2(context.Context, *scenarioRuntime) (captureEvidence, *Failure) {
	executor.calls = append(executor.calls, "capture")
	return executor.captureEvidence, nil
}

func (executor *v2JourneyExecutorFixture) TransitionV2(_ context.Context, _ *scenarioRuntime, evidence captureEvidence) *Failure {
	executor.calls = append(executor.calls, "transition")
	if executor.transition != nil {
		return executor.transition(evidence)
	}
	return executor.transitionFailure
}

func (executor *v2JourneyExecutorFixture) RebuildV2(context.Context, *scenarioRuntime, captureEvidence) *Failure {
	executor.calls = append(executor.calls, "rebuild")
	if executor.rebuild != nil {
		return executor.rebuild()
	}
	return nil
}

func (executor *v2JourneyExecutorFixture) RevertV2(context.Context, *scenarioRuntime) *Failure {
	executor.calls = append(executor.calls, "revert")
	return nil
}

func (executor *v2JourneyExecutorFixture) VerifyV2(context.Context, *scenarioRuntime, captureEvidence) *Failure {
	executor.calls = append(executor.calls, "verify")
	return nil
}
