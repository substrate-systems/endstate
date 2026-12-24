// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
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
	return s.applyPart("", filter, dryRun)
}

func (s homeFilterSetup) applyPart(only, filter string, dryRun bool) (*ApplyResult, *envelope.Error) {
	raw, err := RunApply(ApplyFlags{Manifest: s.path, EnableRestore: true, NoBootstrap: true, Only: only, RestoreFilter: filter, DryRun: dryRun, Events: "jsonl"})
	result, _ := raw.(*ApplyResult)
	return result, err
}

// sentByApply collects the events of the runs until the test ends.
func sentByApply(t *testing.T) func() []map[string]any {
	t.Helper()
	var sent bytes.Buffer
	old := newApplyEmitterFn
	t.Cleanup(func() { newApplyEmitterFn = old })
	newApplyEmitterFn = func(runID string, enabled bool) *events.Emitter {
		return events.NewEmitterWithWriter(runID, enabled, &sent)
	}
	return func() []map[string]any { return roundTripParseJSONL(t, sent.String()) }
}

func present(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// The setup's own Home Manager configuration comes without a filter and a list, or by the
// reserved word, and by nothing else. Selected config sets that Home Manager places run
// without it. The rows of plan, of the dry run and of the run, the events, and what the
// run does say the same.
func TestTheWordBringsTheHomeManagerConfiguration(t *testing.T) {
	for i, test := range []struct {
		filter, only      string
		explicit, ripgrep bool
	}{
		{explicit: true, ripgrep: true},
		{filter: "apps.sibling"},
		{filter: "apps.sibling,_manifest", explicit: true},
		{filter: "_manifest", explicit: true},
		{filter: "apps.ripgrep", ripgrep: true},
		{only: "apps.sibling"},
		{only: "apps.ripgrep", ripgrep: true},
		{only: "apps.sibling", filter: "_manifest", explicit: true},
		{only: "apps.sibling", filter: "apps.sibling"},
		{only: "apps.ripgrep", filter: "apps.sibling"},
		{only: "apps.ripgrep", filter: "apps.ripgrep,_manifest", explicit: true, ripgrep: true},
	} {
		if !played(i, 3) {
			continue
		}
		// Either of the two needs an activation. Only explicit brings the setup's own part.
		activates := test.explicit || test.ripgrep
		check := func(name string, setup homeFilterSetup, rows []RestoreEntryRow, live bool) {
			t.Helper()
			name = fmt.Sprintf("--only %q --restore-filter %q, %s", test.only, test.filter, name)
			own := 0
			for _, row := range rows {
				if row.Type != rowHomeManager && row.Type != rowHomeManagerFile {
					continue
				}
				own++
				if comes := row.Selected == nil || *row.Selected; comes != test.explicit || row.Selected == nil && test.filter+test.only != "" {
					t.Errorf("%s: row %s comes: %t, want %t", name, row.Type, comes, test.explicit)
				}
			}
			if own != 2 {
				t.Errorf("%s: %d rows of the configuration, want it and its file", name, own)
			}
			if activated := setup.backend.activated > 0; activated != (activates && live) {
				t.Errorf("%s: activated %d times", name, setup.backend.activated)
			}
			if got := present(setup.explicit); got != (test.explicit && live) {
				t.Errorf("%s: the setup's own file is there: %t", name, got)
			}
			if got := present(filepath.Join(setup.home, ".ripgreprc")); got != (test.ripgrep && live) {
				t.Errorf("%s: the file of the config set is there: %t", name, got)
			}
		}

		setup := newHomeFilterSetup(t)
		raw, err := RunPlan(PlanFlags{Manifest: setup.path, Only: test.only, RestoreFilter: test.filter})
		if err != nil {
			t.Fatalf("%+v: %+v", test, err)
		}
		check("plan", setup, raw.(*PlanResult).RestoreEntries, false)

		for _, dryRun := range []bool{true, false} {
			setup, sent := newHomeFilterSetup(t), sentByApply(t)
			result, err := setup.applyPart(test.only, test.filter, dryRun)
			if err != nil {
				t.Fatalf("%+v, dry run %t: %+v", test, dryRun, err)
			}
			check(fmt.Sprintf("dry run %t", dryRun), setup, result.RestoreEntries, !dryRun)
			if prepared := setup.backend.prepared > 0; prepared != activates || (result.HomeManager != nil) != activates {
				t.Errorf("%+v, dry run %t: prepared %d times, result %+v; want Home Manager work %t", test, dryRun, setup.backend.prepared, result.HomeManager, activates)
			}
			want := []string{"would_configure"}
			if !dryRun {
				want = []string{"configuring", "configured"}
			}
			if !activates {
				want = nil
			}
			var got []string
			for _, event := range sent() {
				if event["name"] == "home-manager" {
					got = append(got, event["status"].(string))
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%+v, dry run %t: the configuration has events %v, want %v", test, dryRun, got, want)
			}
		}
	}
}

// A preview says of a captured set that the lists leave out whether it meets a file that
// the setup places itself, or another set, as the run of the whole setup would. It learns
// that from the text of the setup, and evaluates nothing for it.
func TestALeftOutSetSaysThatItMeetsAnotherWriter(t *testing.T) {
	// One activation places all files, so a copied set that meets one of them stops it.
	both := map[string]bool{"apps.ripgrep": true, "apps.sibling": true}
	for name, c := range map[string]struct {
		file     string // what the setup's own configuration places
		collides map[string]bool
		spelled  bool // the evaluation of this test does not know the spelling
	}{
		"apart":             {file: ".explicitrc"},
		"with a placed set": {file: ".ripgreprc", collides: map[string]bool{"apps.ripgrep": true}},
		"with a copied set": {file: ".siblingrc", collides: both},
		"by a coordinate":   {file: "${xdg.config}/ripgrep/config", collides: map[string]bool{"apps.ripgrep": true}, spelled: true},
		"below the home":    {file: "~/.siblingrc", collides: both, spelled: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newHomeFilterSetup(t)
			s.backend.targets = append(s.backend.targets, filepath.Join(s.home, ".siblingrc"))
			declareInManifest(t, s.path, map[string]any{"homeManager": map[string]any{"settings": map[string]any{"files": map[string]string{c.file: "./explicit-rc"}}}})
			raw, _ := RunApply(ApplyFlags{Manifest: s.path, DryRun: true, NoBootstrap: true, RestoreFilter: NoIDs, EnableRestore: true, ShowLeftOut: true})
			if s.backend.prepared != 0 {
				t.Fatalf("evaluated %d times for rows that nobody chose", s.backend.prepared)
			}
			rows := raw.(*ApplyResult).ConfigResultFields
			whole, _ := s.apply("", true)
			for _, module := range []string{"apps.ripgrep", "apps.sibling"} {
				row, chosen := resolutionFor(t, rows, module), resolutionFor(t, whole.ConfigResultFields, module)
				if row.Selected == nil || *row.Selected {
					t.Errorf("%s: selected = %v", module, row.Selected)
				}
				says := func(r planner.ConfigResolution) bool {
					return r.Reason != nil && *r.Reason == planner.ReasonTargetCollision
				}
				if says(row) != c.collides[module] || !c.spelled && says(chosen) != c.collides[module] {
					t.Errorf("%s: left out %v, in the whole setup %v; target_collision is %v", module, reasonText(row), reasonText(chosen), c.collides[module])
				}
				// Only an evaluation tells the rest of a set that Home Manager places.
				if module == "apps.ripgrep" && !says(row) && reasonText(row) != "skipped not_checked" {
					t.Errorf("%s: left out %v, but nothing evaluated it", module, reasonText(row))
				}
			}
		})
	}
}

func reasonText(r planner.ConfigResolution) string {
	if r.Reason == nil {
		return string(r.Status)
	}
	return string(r.Status) + " " + string(*r.Reason)
}

// An activation removes the files of the active configuration that it does not
// hold. With a filter, an activation of config sets alone therefore stops, and it
// names the reserved word only when that can keep the files.
func TestFilteredActivationKeepsTheActiveHomeManagerFiles(t *testing.T) {
	for name, test := range map[string]struct {
		filter, only   string
		declared, word bool
	}{
		"left out by the filter": {filter: "apps.ripgrep", declared: true, word: true},
		"left out by the list":   {only: "apps.ripgrep", declared: true, word: true},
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
				result, err := setup.applyPart(test.only, test.filter, dryRun)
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

// The files of the section are part of the setup, so a link beside an archive gives none.
func TestHomeManagerReadsNothingBehindALinkBesideAnArchive(t *testing.T) {
	setup := newHomeFilterSetup(t)
	folder, away := filepath.Dir(setup.path), t.TempDir()
	putFile(t, filepath.Join(away, "rc"), "another")
	for _, declared := range []string{`"settings": {"files": {".explicitrc": "./linked/rc"}}`, `"config": "./linked/rc"`} {
		content := `{"version": 1, "name": "demo", "apps": [], "homeManager": {` + declared + `}}`
		putFile(t, filepath.Join(folder, "manifest.jsonc"), content)
		archive := zipFolder(t, folder)
		if err := os.Symlink(away, filepath.Join(filepath.Dir(archive), "linked")); err != nil {
			t.Skipf("symlinks unavailable on this host: %v", err)
		}
		setup.path = archive
		for _, dryRun := range []bool{true, false} {
			_, err := setup.apply("", dryRun)
			if err == nil || !strings.Contains(fmt.Sprint(err.Detail), "beside the archive") || setup.backend.activated != 0 {
				t.Errorf("%s, dry run %t: %+v, activated %d times", declared, dryRun, err, setup.backend.activated)
			}
		}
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
	for _, only := range []string{"", "apps.ripgrep"} {
		for filter, want := range map[string]bool{"": only == "", "apps.ripgrep": false, "apps.ripgrep,_manifest": true} {
			raw, err := RunVerify(VerifyFlags{Manifest: setup.path, RestoreFilter: filter, Only: only})
			if err != nil {
				t.Fatalf("--only %q, filter %q: %+v", only, filter, err)
			}
			result := raw.(*VerifyResult)
			if got := slices.ContainsFunc(result.Results, func(item VerifyItem) bool { return item.Type == "home-manager" }); got != want {
				t.Errorf("--only %q, filter %q: the configuration is checked: %t, want %t", only, filter, got, want)
			}
			for _, warning := range result.Warnings {
				if warning.ModuleID == "_manifest" {
					t.Errorf("--only %q, filter %q: %+v, want no warning about the reserved word", only, filter, warning)
				}
			}
		}
	}
}

// Home Manager places secrets with a configuration. A setup that has only secrets gets one
// for a config set that Home Manager places, and else none: then no row names a file of
// the secrets as one that comes, and a warning says so.
func TestSecretsNeedAConfigurationThatPlacesThem(t *testing.T) {
	const secret = ".examplerc"
	newSetup := func(t *testing.T) homeFilterSetup {
		setup := newHomeFilterSetup(t)
		if err := os.WriteFile(setup.path, setup.undeclared, 0o600); err != nil {
			t.Fatal(err)
		}
		declareInManifest(t, setup.path, map[string]any{"homeManager": map[string]any{"secrets": []map[string]string{{"name": secret, "path": "/example/secret"}}}})
		placement := loadPlacementCatalogFn // the fixture has its modules in memory, for the restore alone
		t.Cleanup(func() { loadPlacementCatalogFn = placement })
		loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
			catalog, _, err := loadConfigRestoreCatalogFn(root)
			return catalog, err
		}
		setup.backend.targets = slices.DeleteFunc(setup.backend.targets, func(target string) bool { return target == setup.explicit })
		return setup
	}
	for _, test := range []struct {
		filter, only string
		comes, warns bool
	}{
		{comes: true},
		{filter: "apps.ripgrep,_manifest", comes: true},
		{only: "apps.ripgrep", filter: "apps.ripgrep,_manifest", comes: true},
		{filter: "apps.ripgrep"},
		{only: "apps.ripgrep"},
		{filter: "apps.sibling"},
		{filter: "apps.sibling,_manifest", warns: true},
		{only: "apps.sibling", filter: "_manifest", warns: true},
	} {
		check := func(name string, rows []RestoreEntryRow, warnings []CommandWarning, warns bool) {
			t.Helper()
			name = fmt.Sprintf("--only %q --restore-filter %q, %s", test.only, test.filter, name)
			own := 0
			for _, row := range rows {
				if row.Type != rowHomeManager && row.Type != rowHomeManagerFile {
					continue
				}
				if own++; (row.Selected == nil || *row.Selected) != test.comes {
					t.Errorf("%s: row %s comes: %t, want %t", name, row.Type, !test.comes, test.comes)
				}
			}
			if own != 2 {
				t.Errorf("%s: %d rows, want the configuration and the file of the secret", name, own)
			}
			if got := (warningByCode(warnings, WarningHomeSecretsNotPlaced) != nil); got != warns {
				t.Errorf("%s: warns: %t, want %t: %+v", name, got, warns, warnings)
			}
		}
		setup := newSetup(t)
		raw, err := RunPlan(PlanFlags{Manifest: setup.path, Only: test.only, RestoreFilter: test.filter})
		if err != nil {
			t.Fatalf("%+v: %+v", test, err)
		}
		plan := raw.(*PlanResult)
		check("plan", plan.RestoreEntries, plan.Warnings, test.warns)
		for _, dryRun := range []bool{true, false} {
			setup := newSetup(t)
			result, err := setup.applyPart(test.only, test.filter, dryRun)
			if err != nil {
				t.Fatalf("%+v, dry run %t: %+v", test, dryRun, err)
			}
			check(fmt.Sprintf("dry run %t", dryRun), result.RestoreEntries, result.Warnings, test.warns)
			placed := false
			if result.HomeManager != nil {
				folder, _, _ := strings.Cut(result.HomeManager.Flake, "#")
				text, _ := os.ReadFile(filepath.Join(folder, "secrets.nix"))
				placed = strings.Contains(string(text), secret)
			}
			if placed != test.comes {
				t.Errorf("%+v, dry run %t: the configuration has the secret: %t, want %t", test, dryRun, placed, test.comes)
			}
			raw, err := RunApply(ApplyFlags{Manifest: setup.path, NoBootstrap: true, Only: test.only, RestoreFilter: test.filter, DryRun: dryRun})
			if err != nil {
				t.Fatal(err)
			}
			check(fmt.Sprintf("without restore, dry run %t", dryRun), raw.(*ApplyResult).RestoreEntries, raw.(*ApplyResult).Warnings, false)
		}
	}
}

// Without a config set of that kind the setup gets no row, whatever the system.
func TestSecretsAloneAreNamedInAWarning(t *testing.T) {
	path := writeTempManifest(t, `{ "version": 1, "name": "demo", "apps": [], "homeManager": { "secrets": [{ "name": "token", "path": "/example/token", "env": "EXAMPLE_TOKEN_FILE" }] } }`)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	placement := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = placement })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return map[string]*modules.Module{"apps.demo": {ID: "apps.demo"}}, nil // of nothing in this setup
	}
	for goos, want := range map[string]bool{"linux": true, "darwin": true, "windows": false} {
		placeOnHostOS(t, goos)
		withMockDriver(&mockDriver{}, func() {
			raw, err := RunPlan(PlanFlags{Manifest: path})
			if err != nil {
				t.Fatal(err)
			}
			if plan := raw.(*PlanResult); (warningByCode(plan.Warnings, WarningHomeSecretsNotPlaced) != nil) != want || len(plan.RestoreEntries) > 0 {
				t.Errorf("plan on %s: %+v, %+v", goos, plan.Warnings, plan.RestoreEntries)
			}
			raw, err = RunPlan(PlanFlags{Manifest: path, Target: goos})
			if err != nil {
				t.Fatal(err)
			}
			if plan := raw.(*PlanResult); (warningByCode(plan.Warnings, WarningHomeSecretsNotPlaced) != nil) != want {
				t.Errorf("plan for %s: %+v", goos, plan.Warnings)
			}
			for _, enabled := range []bool{true, false} {
				raw, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: enabled})
				if err != nil {
					t.Fatal(err)
				}
				if result := raw.(*ApplyResult); (warningByCode(result.Warnings, WarningHomeSecretsNotPlaced) != nil) != (want && enabled) || len(result.RestoreEntries) > 0 {
					t.Errorf("dry run on %s, restore %t: %+v, %+v", goos, enabled, result.Warnings, result.RestoreEntries)
				}
			}
		})
	}
}
