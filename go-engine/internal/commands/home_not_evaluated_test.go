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

// A dry run does not look at a file for Home Manager on a network share, and says that it did not check the
// configuration. It looks at none that nobody can follow either. What needs no such file is still found.
func TestDryRunLeavesAFileForHomeManagerOnAShare(t *testing.T) {
	for name, place := range map[string]func(t *testing.T) string{
		"below /net": func(*testing.T) string { return "/net/files.example/share/tool" },
		"behind a link": func(t *testing.T) string {
			file := filepath.Join(t.TempDir(), "tool")
			putFile(t, file, "{ ... }: { }")
			return throughLink(t, file)
		},
		"behind a link, with a way back": func(t *testing.T) string {
			folder := filepath.Dir(throughLink(t, filepath.Join(t.TempDir(), "folder", "tool")))
			putFile(t, filepath.Join(filepath.Dir(folder), "tool"), "{ ... }: { }")
			return folder + "/../tool"
		},
		"behind a circle": func(t *testing.T) string {
			loop := filepath.Join(t.TempDir(), "loop")
			if err := os.Symlink("loop", loop); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(loop, "tool")
		},
	} {
		for _, kind := range []string{"files", "config"} {
			for _, foreign := range []bool{false, true} {
				t.Run(name+" "+kind+map[bool]string{true: " of a person with a configuration"}[foreign], func(t *testing.T) {
					path, _, _, _, backend := capturedStrategyFixture(t, capturedFixtureOptions{})
					source := place(t)
					home := map[string]any{"config": source}
					if kind == "files" {
						home = map[string]any{"settings": map[string]any{"files": map[string]any{".tool": source}}}
					}
					declareInManifest(t, path, map[string]any{"homeManager": home})
					if foreign {
						backend.homeObservation.Generation, backend.active = 7, t.TempDir()
					}
					raw, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, NoBootstrap: true, DryRun: true})
					if err != nil {
						t.Fatal(err)
					}
					result := raw.(*ApplyResult)
					if backend.prepared != 0 || result.HomeManager == nil {
						t.Fatalf("prepared=%d home=%+v", backend.prepared, result.HomeManager)
					}
					if foreign {
						if action := result.HomeManager.OwnershipAction; action == nil || action.ModulePath != "" {
							t.Errorf("the answer names a module without all its files: %+v", action)
						}
						assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.ripgrep"), planner.StatusSkipped, planner.ReasonHomeManagerImportRequired)
						return
					}
					if result.HomeManager.Reason != homeManagerNotEvaluated || warningByCode(result.Warnings, homeManagerNotEvaluated) == nil {
						t.Errorf("home=%+v warnings=%+v", result.HomeManager, result.Warnings)
					}
					assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.ripgrep"), planner.StatusPlanned, "")
				})
			}
		}
	}
}

// A command can name the setup from another folder. The file is then still looked for from the folder of the
// setup, and a link there that leads to a share is seen.
func TestDryRunOfASetupNamedFromAnotherFolderLeavesAFileOnAShare(t *testing.T) {
	for kind, home := range map[string]map[string]any{
		"files":  {"settings": map[string]any{"files": map[string]any{".tool": "./far/tool"}}},
		"config": {"config": "./far/tool"},
	} {
		t.Run(kind, func(t *testing.T) {
			path, _, _, _, backend := capturedStrategyFixture(t, capturedFixtureOptions{})
			file := filepath.Join(t.TempDir(), "tool")
			putFile(t, file, "{ ... }: { }")
			if err := os.Rename(filepath.Dir(throughLink(t, file)), filepath.Join(filepath.Dir(path), "far")); err != nil {
				t.Fatal(err)
			}
			declareInManifest(t, path, map[string]any{"homeManager": home})
			t.Chdir(filepath.Dir(filepath.Dir(path)))
			named := filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
			raw, err := RunApply(ApplyFlags{Manifest: named, EnableRestore: true, NoBootstrap: true, DryRun: true})
			if err != nil {
				t.Fatal(err)
			}
			result := raw.(*ApplyResult)
			if backend.prepared != 0 || result.HomeManager == nil || warningByCode(result.Warnings, "home_manager_not_evaluated") == nil {
				t.Errorf("prepared=%d home=%+v warnings=%+v", backend.prepared, result.HomeManager, result.Warnings)
			}
		})
	}
}
