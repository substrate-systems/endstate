// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// homeFilterSetup is a setup with a captured ripgrep set that Home Manager places,
// a captured sibling set that a direct restore writes, and its own homeManager
// section, which places explicit.
type homeFilterSetup struct {
	path, home, explicit string
	backend              *capturedHomeBackend
	undeclared           []byte // the manifest without its homeManager section
}

func newHomeFilterSetup(t *testing.T) homeFilterSetup {
	t.Helper()
	path, _, home, _, backend := capturedStrategyFixture(t, capturedFixtureOptions{sibling: true})
	setup := homeFilterSetup{path: path, home: home, explicit: filepath.Join(home, ".explicitrc"), backend: backend}
	var err error
	if setup.undeclared, err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "explicit-rc"), []byte("--explicit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	declareInManifest(t, path, map[string]any{"homeManager": map[string]any{"settings": map[string]any{"files": map[string]string{".explicitrc": "./explicit-rc"}}}})
	backend.targets = append(backend.targets, setup.explicit)
	return setup
}

func (s homeFilterSetup) apply(filter string, dryRun bool) (*ApplyResult, *envelope.Error) {
	raw, err := RunApply(ApplyFlags{Manifest: s.path, EnableRestore: true, NoBootstrap: true, RestoreFilter: filter, DryRun: dryRun})
	result, _ := raw.(*ApplyResult)
	return result, err
}

func present(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// A filter selects the setup's own Home Manager configuration only by the reserved
// word. Selected config sets that Home Manager places run without it.
func TestRestoreFilterSelectsTheHomeManagerConfiguration(t *testing.T) {
	for _, test := range []struct {
		filter                       string
		explicit, ripgrep, activates bool
	}{
		{filter: "", explicit: true, ripgrep: true, activates: true},
		{filter: "apps.sibling"},
		{filter: "apps.sibling,_manifest", explicit: true, activates: true},
		{filter: "_manifest", explicit: true, activates: true},
		{filter: "apps.ripgrep", ripgrep: true, activates: true},
	} {
		for _, dryRun := range []bool{true, false} {
			setup := newHomeFilterSetup(t)
			result, err := setup.apply(test.filter, dryRun)
			if err != nil {
				t.Fatalf("filter %q, dry run %t: %+v", test.filter, dryRun, err)
			}
			if prepared := setup.backend.prepared > 0; prepared != test.activates || (result.HomeManager != nil) != test.activates {
				t.Errorf("filter %q, dry run %t: prepared %d times, result %+v; want Home Manager work %t", test.filter, dryRun, setup.backend.prepared, result.HomeManager, test.activates)
			}
			live := !dryRun
			if activated := setup.backend.activated > 0; activated != (test.activates && live) {
				t.Errorf("filter %q, dry run %t: activated %d times", test.filter, dryRun, setup.backend.activated)
			}
			if got := present(setup.explicit); got != (test.explicit && live) {
				t.Errorf("filter %q, dry run %t: the setup's own file is there: %t", test.filter, dryRun, got)
			}
			if got := present(filepath.Join(setup.home, ".ripgreprc")); got != (test.ripgrep && live) {
				t.Errorf("filter %q, dry run %t: the file of the config set is there: %t", test.filter, dryRun, got)
			}
		}
	}
}

// An activation removes the files of the active configuration that it does not
// hold. With a filter, an activation of config sets alone therefore stops, and it
// names the reserved word only when that can keep the files.
func TestFilteredActivationKeepsTheActiveHomeManagerFiles(t *testing.T) {
	for name, test := range map[string]struct {
		filter         string
		declared, word bool
	}{
		"left out by the filter": {filter: "apps.ripgrep", declared: true, word: true},
		"not in the setup":       {filter: "apps.ripgrep"},
		"word without a section": {filter: "apps.ripgrep,_manifest"},
	} {
		t.Run(name, func(t *testing.T) {
			setup := newHomeFilterSetup(t)
			if _, err := setup.apply("", false); err != nil {
				t.Fatal(err)
			}
			if !test.declared {
				if err := os.WriteFile(setup.path, setup.undeclared, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, dryRun := range []bool{true, false} {
				result, err := setup.apply(test.filter, dryRun)
				assertBlockedActivation(t, err, "home_files_would_be_removed")
				if !strings.Contains(err.Message, ".explicitrc") || strings.Contains(err.Message, ".ripgreprc") || strings.Contains(err.Remediation, "_manifest") != test.word {
					t.Errorf("dry run %t: message = %q, remediation = %q; want the file, and the word: %t", dryRun, err.Message, err.Remediation, test.word)
				}
				if strings.Contains(err.Remediation, "without a restore filter") {
					t.Errorf("dry run %t: remediation = %q, want no step that removes the files", dryRun, err.Remediation)
				}
				assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.ripgrep"), planner.StatusSkipped, planner.ReasonHomeFilesWouldBeRemoved)
				if setup.backend.activated != 1 || !present(setup.explicit) {
					t.Fatalf("dry run %t: activated %d times, the active file is there: %t", dryRun, setup.backend.activated, present(setup.explicit))
				}
			}
		})
	}
}

// Without a filter, and with a filter that selects the setup's own configuration,
// the activation replaces the active configuration as before.
func TestActivationWithoutAFilterReplacesTheActiveConfiguration(t *testing.T) {
	setup := newHomeFilterSetup(t)
	for index, filter := range []string{"", "apps.ripgrep,_manifest"} {
		if _, err := setup.apply(filter, false); err != nil || setup.backend.activated != index+1 {
			t.Fatalf("filter %q: activated %d times, %+v", filter, setup.backend.activated, err)
		}
	}
	if err := os.WriteFile(setup.path, setup.undeclared, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.apply("", false); err != nil || setup.backend.activated != 3 {
		t.Fatalf("no filter: activated %d times, %+v", setup.backend.activated, err)
	}
	// The active configuration now holds the config set alone, so a filter drops nothing.
	if _, err := setup.apply("apps.ripgrep", false); err != nil || setup.backend.activated != 4 {
		t.Fatalf("filter over the same files: activated %d times, %+v", setup.backend.activated, err)
	}
}

// When the files of the active configuration cannot be listed, a filtered run
// cannot tell whether it keeps them, so it activates nothing.
func TestFilteredActivationStopsWhenTheActiveFilesAreUnknown(t *testing.T) {
	setup := newHomeFilterSetup(t)
	if _, err := setup.apply("", false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(setup.backend.active, "home-files")); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		result, err := setup.apply("apps.ripgrep", dryRun)
		assertBlockedActivation(t, err, "target_detection_failed")
		assertResolution(t, resolutionFor(t, result.ConfigResultFields, "apps.ripgrep"), planner.StatusFailed, planner.ReasonTargetDetectionFailed)
		if setup.backend.activated != 1 {
			t.Fatalf("dry run %t: activated %d times", dryRun, setup.backend.activated)
		}
	}
}

// Verify checks the Home Manager configuration under the same filter.
func TestVerifyFilterSelectsTheHomeManagerConfiguration(t *testing.T) {
	setup := newHomeFilterSetup(t)
	if _, err := setup.apply("", false); err != nil {
		t.Fatal(err)
	}
	for filter, want := range map[string]bool{"": true, "apps.ripgrep": false, "apps.ripgrep,_manifest": true} {
		raw, err := RunVerify(VerifyFlags{Manifest: setup.path, RestoreFilter: filter})
		if err != nil {
			t.Fatalf("filter %q: %+v", filter, err)
		}
		result := raw.(*VerifyResult)
		if got := slices.ContainsFunc(result.Results, func(item VerifyItem) bool { return item.Type == "home-manager" }); got != want {
			t.Errorf("filter %q: the configuration is checked: %t, want %t", filter, got, want)
		}
		for _, warning := range result.Warnings {
			if warning.ModuleID == "_manifest" {
				t.Errorf("filter %q: %+v, want no warning about the reserved word", filter, warning)
			}
		}
	}
}
