// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// A dry run evaluates no Home Manager code of the setup, whether captured settings go
// along with it or not. It says so in the row, in the result and in one warning.
func TestDryRunEvaluatesNoHomeManagerConfigurationOfTheSetup(t *testing.T) {
	for _, test := range []struct {
		name     string
		home     map[string]any
		captured bool
	}{
		{"flake", map[string]any{"flake": "github:example/setup#user"}, false},
		{"flake and captured settings", map[string]any{"flake": "github:example/setup#user"}, true},
		{"configuration", map[string]any{"config": "home.nix"}, false},
		{"configuration and captured settings", map[string]any{"config": "home.nix"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path, _, _, _, backend := capturedStrategyFixture(t, capturedFixtureOptions{})
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), "home.nix"), []byte("{ ... }: { }\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			declareInManifest(t, path, map[string]any{"homeManager": test.home})
			var emitted bytes.Buffer
			before := newApplyEmitterFn
			newApplyEmitterFn = func(string, bool) *events.Emitter { return events.NewEmitterWithWriter("apply-1", true, &emitted) }
			t.Cleanup(func() { newApplyEmitterFn = before })
			filter := ""
			if !test.captured {
				filter = manifestEntriesWord
			}
			raw, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, NoBootstrap: true, DryRun: true, RestoreFilter: filter})
			if err != nil {
				t.Fatal(err)
			}
			if backend.prepared != 0 || backend.activated != 0 {
				t.Errorf("the dry run evaluated or activated: prepared=%d activated=%d", backend.prepared, backend.activated)
			}
			result := raw.(*ApplyResult)
			if result.HomeManager == nil || result.HomeManager.Activated || result.HomeManager.Reason != "home_manager_not_evaluated" || result.HomeManager.Message == "" {
				t.Errorf("homeManager = %+v", result.HomeManager)
			}
			warned := 0
			for _, warning := range result.Warnings {
				if strings.HasPrefix(warning.Code, "home_manager_") {
					warned++
					if warning.Code != "home_manager_not_evaluated" {
						t.Errorf("warning = %+v", warning)
					}
				}
			}
			if warned != 1 {
				t.Errorf("warnings = %+v", result.Warnings)
			}
			row := ""
			for _, line := range strings.Split(emitted.String(), "\n") {
				if strings.Contains(line, `"home-manager"`) {
					row += line
				}
			}
			if !strings.Contains(row, `"status":"would_configure"`) || !strings.Contains(row, `"reason":"home_manager_not_evaluated"`) {
				t.Errorf("row = %s", row)
			}
			if test.captured && test.home["config"] != nil {
				assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.ripgrep"), planner.StatusPlanned, "")
			}
		})
	}
}

// The configuration that the engine writes itself uses only its own pinned inputs, so a dry
// run still checks it.
func TestDryRunStillChecksHomeManagerSettings(t *testing.T) {
	path, _, _, _, backend := capturedStrategyFixture(t, capturedFixtureOptions{})
	declareInManifest(t, path, map[string]any{"homeManager": map[string]any{"settings": map[string]any{"direnv": map[string]any{"enable": true}}}})
	raw, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, NoBootstrap: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if result := raw.(*ApplyResult); backend.prepared == 0 || backend.built || result.HomeManager == nil || result.HomeManager.Reason != "" || warningByCode(result.Warnings, "home_manager_not_evaluated") != nil {
		t.Errorf("prepared=%d built=%v home=%+v warnings=%+v", backend.prepared, backend.built, result.HomeManager, result.Warnings)
	}
}
