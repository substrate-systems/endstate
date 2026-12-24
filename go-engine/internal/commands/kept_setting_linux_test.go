// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// A command whose recovery keeps the person's value says that the value stays. No lane of
// that command writes over it, the preview says the same, and the next command writes.
func TestNoLaneWritesOverTheSettingThatItsRecoveryKept(t *testing.T) {
	type command func(path string, dryRun bool) (interface{}, *envelope.Error)
	apply := func(path string, dryRun bool) (interface{}, *envelope.Error) {
		return RunApply(ApplyFlags{Manifest: path, EnableRestore: true, NoBootstrap: true, DryRun: dryRun, Events: "jsonl"})
	}
	bundle := func(_ *testing.T, k interruptedKDE) string { return k.bundle }
	copied := func(module string) func(*testing.T, interruptedKDE) string {
		return func(t *testing.T, k interruptedKDE) string {
			return k.manifest(t, manifest.Manifest{Version: 1, Restore: []manifest.RestoreEntry{
				{Type: "copy", Source: "kwinrc", Target: k.plasma.Path("kwinrc"), FromModule: module},
			}})
		}
	}
	restored, replaced := kdeUserFile("false"), "[Windows]\nReplaced=true\n"
	for name, lane := range map[string]struct {
		run    command
		source func(*testing.T, interruptedKDE) string
		later  string // what the next command writes
	}{
		"config set, apply": {apply, bundle, restored},
		"config set, restore": {func(path string, dryRun bool) (interface{}, *envelope.Error) {
			return RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, DryRun: dryRun, Events: "jsonl"})
		}, bundle, restored},
		"config set, rebuild": {func(path string, dryRun bool) (interface{}, *envelope.Error) {
			return RunRebuild(RebuildFlags{From: path, Confirm: true, NoBootstrap: true, DryRun: dryRun, Events: "jsonl"})
		}, bundle, restored},
		"module restore of an older bundle": {apply, copied("apps.kwin"), replaced},
		"inline restore":                    {apply, copied(""), replaced},
	} {
		t.Run(name, func(t *testing.T) {
			k := newInterruptedKDE(t)
			path := lane.source(t, k)
			k.plasma.Write("kwinrc", kdeUserFile("absent"))
			for _, dryRun := range []bool{true, false} {
				var raw interface{}
				var runErr *envelope.Error
				events := captureStderr(t, func() { raw, runErr = lane.run(path, dryRun) })
				if got := k.plasma.Content("kwinrc"); got != kdeUserFile("absent") {
					t.Fatalf("dry run %v: the command wrote over the value that it kept: %q", dryRun, got)
				}
				if runErr != nil {
					t.Fatalf("dry run %v: %+v", dryRun, runErr)
				}
				body, err := json.Marshal(raw)
				if err != nil {
					t.Fatal(err)
				}
				for where, text := range map[string]string{"result": string(body), "events": events} {
					for _, want := range []string{"setting_conflict", keptSettingReason, keptSettingStep} {
						if !strings.Contains(text, want) {
							t.Errorf("dry run %v: the %s do not say %q: %s", dryRun, where, want, text)
						}
					}
				}
				if applied, ok := raw.(*ApplyResult); ok && applied.Outcome != "partial" {
					t.Errorf("dry run %v: outcome = %q", dryRun, applied.Outcome)
				}
			}
			if _, err := lane.run(path, false); err != nil {
				t.Fatal(err)
			}
			if got := k.plasma.Content("kwinrc"); got != lane.later {
				t.Fatalf("the next command left %q", got)
			}
		})
	}
}

// An activation of the same command writes the value as little as a restore does, whether
// apply builds it or a rollback takes it from the history.
func TestNoActivationWritesOverTheSettingThatItsRecoveryKept(t *testing.T) {
	refused := func(t *testing.T, k interruptedKDE, step string, err *envelope.Error) {
		t.Helper()
		if got := k.plasma.Content("kwinrc"); got != kdeUserFile("absent") {
			t.Fatalf("%s: the recovery replaced the later value: %q", step, got)
		}
		if err == nil {
			t.Fatalf("%s: not refused", step)
		}
		if detail, _ := err.Detail.(map[string]string); detail["reason"] != planner.ReasonSettingConflict.String() ||
			!strings.Contains(err.Message, keptSettingReason) || !strings.Contains(strFromRemediation(err), keptSettingStep) {
			t.Errorf("%s: %+v", step, err)
		}
	}
	t.Run("apply", func(t *testing.T) {
		k := newInterruptedKDE(t)
		k.plasma.Write("kwinrc", kdeUserFile("absent"))
		backend := &expectationHomeBackend{output: builtActivation(t, useFakeHomeStore(t), ".config/kwinrc"), targets: []string{k.plasma.Path("kwinrc")}}
		newRealizerFn = func() (realizer.Realizer, error) { return backend, nil }
		path := k.manifest(t, manifest.Manifest{Version: 1, HomeManager: &manifest.HomeManagerConfig{Flake: "path:/fixture#profile"}})
		for _, dryRun := range []bool{true, false} {
			declareHomeStep(t, path, dryRun)
			_, err, _ := k.run(t, ApplyFlags{Manifest: path, DryRun: dryRun})
			refused(t, k, "apply", err)
			if backend.homeObservation.Generation != 0 {
				t.Fatal("the activation ran")
			}
		}
		if _, err, _ := k.apply(t, path); err != nil || backend.homeObservation.Generation == 0 {
			t.Fatalf("the next apply: %+v, generation %d", err, backend.homeObservation.Generation)
		}
	})
	t.Run("rollback", func(t *testing.T) {
		k := newInterruptedKDE(t)
		k.plasma.Write("kwinrc", kdeUserFile("absent"))
		seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: builtActivation(t, useFakeHomeStore(t), ".config/kwinrc")})
		for _, dryRun := range []bool{true, false} {
			_, err, fr := rollbackHome(t, RollbackFlags{EnableRestore: true, DryRun: dryRun})
			refused(t, k, "rollback", err)
			if fr.rollbackCalls != 0 || fr.homeRollbackCalls != 0 {
				t.Fatalf("a refused rollback changed something: packages %d, home %d", fr.rollbackCalls, fr.homeRollbackCalls)
			}
		}
		if _, err, fr := rollbackHome(t, RollbackFlags{EnableRestore: true}); err != nil || fr.homeRollbackCalls != 1 {
			t.Fatalf("the next rollback: %+v after %d activations", err, fr.homeRollbackCalls)
		}
	})
}

// Only a write of the kept setting is one: another setting in the same database is free,
// and the file of the database is not.
func TestWhatWritesAKeptGnomeSetting(t *testing.T) {
	kept := desktopsettings.Target{Schema: "org.gnome.desktop.interface", Path: "/org/gnome/desktop/interface/", Key: "clock-show-date", Type: "boolean"}
	other := kept
	other.Key = "clock-show-weekday"
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	action := func(target desktopsettings.Target) configrestore.Action {
		return configrestore.Action{Kind: configrestore.ActionDesktopValue, Target: target.Identity(), DesktopTarget: &target}
	}
	for name, test := range map[string]struct {
		action configrestore.Action
		key    string // that an activation sets
		blocks bool
	}{
		"the setting":        {action(kept), kept.Path + kept.Key, true},
		"another setting":    {action(other), other.Path + other.Key, false},
		"the whole database": {configrestore.Action{Kind: configrestore.ActionCopy, Target: filepath.Join(home, ".config", "dconf", "user")}, "", true},
	} {
		options := configRestoreExecutionOptions{HomeManagerDconfKeys: func() []string { return []string{test.key} }}
		plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
		prepared := []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{Actions: []configrestore.Action{test.action}}}}
		applyUnifiedConcreteConfigRestoreCollisions(&plan, prepared, configRestoreInputs{}, configRestoreExecutionOptions{}, nil, []configrestore.Action{action(kept)})
		if reason := plan.Sets[0].Resolution.Reason; test.blocks != (reason != nil && *reason == planner.ReasonSettingConflict) {
			t.Errorf("%s: reason %v", name, reason)
		}
		if test.key == "" {
			continue
		}
		state := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, configRestoreInputs{}, options, nil, []configrestore.Action{action(kept)})
		if test.blocks != (state.homeManagerBlock.reason == planner.ReasonSettingConflict) {
			t.Errorf("activation of %s: %+v", name, state.homeManagerBlock)
		}
	}
}
