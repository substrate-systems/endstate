// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// A person who leaves settings restore off asked for exactly that, so the run
// is complete and a later verify reports the settings as not checked, not as
// drift. With restore on, the same verify still reports an unapplied setting.
func TestRestoreOffSetupIsCompleteAndVerifyDoesNotReportDrift(t *testing.T) {
	withEditorHost(t, func(mf, path string, flatpak *fakeBrewDriver) {
		raw, e := RunApply(ApplyFlags{Manifest: mf})
		if e != nil {
			t.Fatal(e)
		}
		applied := raw.(*ApplyResult)
		if applied.Outcome != "complete" {
			t.Fatalf("restore left off: outcome %q, want complete (%+v)", applied.Outcome, applied.Settings)
		}
		if len(applied.Settings) == 0 || applied.Settings[0].Reason != settingRestoreDisabled {
			t.Fatalf("settings not reported as skipped for restore_disabled: %+v", applied.Settings)
		}

		for _, noRestore := range []bool{true, false} {
			raw, e := RunVerify(VerifyFlags{Manifest: mf, NoRestore: noRestore})
			if e != nil {
				t.Fatal(e)
			}
			var failed, skipped int
			for _, item := range raw.(*VerifyResult).Results {
				if item.Type != "setting" {
					continue
				}
				switch item.Status {
				case "fail":
					failed++
				case "skipped":
					skipped++
					if item.Reason != settingRestoreDisabled {
						t.Fatalf("skipped setting reason %q", item.Reason)
					}
				}
			}
			if noRestore && (failed != 0 || skipped == 0) {
				t.Fatalf("verify --no-restore: %d failed, %d skipped settings", failed, skipped)
			}
			if !noRestore && failed == 0 {
				t.Fatal("verify with restore on missed the unapplied settings")
			}
		}
	})
}

// An app the person excludes takes its preferences with it. Excluding it is the
// requested state, so the run stays complete and keeps the app's skipped row.
func TestExcludedAppAndItsSettingsKeepTheRunComplete(t *testing.T) {
	withEditorHost(t, func(mf, path string, flatpak *fakeBrewDriver) {
		choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"linux:flatpak:org.example.Editor":{"skip":true}}}`)
		raw, e := RunApply(ApplyFlags{Manifest: mf, Choices: choices, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		applied := raw.(*ApplyResult)
		if applied.Outcome != "complete" || len(applied.Settings) != 0 {
			t.Fatalf("excluded app: outcome %q, settings %+v", applied.Outcome, applied.Settings)
		}
		var skipped bool
		for _, a := range applied.Actions {
			skipped = skipped || a.ID == "editor" && a.Status == "skipped" && a.Reason == "excluded_by_profile"
		}
		if !skipped {
			t.Fatalf("the excluded app's skipped row is missing: %+v", applied.Actions)
		}
	})
}

// An apply that installed everything and failed nothing is complete. The note
// that ~/.local/bin is not on PATH advises the person how to reach the managed
// commands; it says nothing about what the apply did, so it stays in the
// warnings and leaves the outcome alone, and so do settings that have no place on this
// system. A warning that says the run missed something (a link another command shadows)
// still gives partial.
func TestApplyOutcomeIgnoresTheAdvisoryPathNote(t *testing.T) {
	installed := func() *ApplyResult {
		return &ApplyResult{
			Summary: ApplySummary{Total: 1, Success: 1},
			Actions: []ApplyAction{{ID: "package", Status: driver.StatusInstalled}},
		}
	}
	for _, tc := range []struct {
		code string
		want string
	}{
		{"user_bin_not_on_path", "complete"},
		{"profile_path_conflict", "partial"},
		{"profile_path_unavailable", "partial"},
		{WarningConfigNotCarried, "complete"},
	} {
		result := installed()
		result.Warnings = []CommandWarning{{Code: tc.code}}
		if got := applyOutcome(result, nil, nil, true, false, false); got != tc.want {
			t.Errorf("one installed app and warning %q: outcome %q, want %q", tc.code, got, tc.want)
		}
	}
	if got := applyOutcome(installed(), nil, nil, true, true, false); got != "preview" {
		t.Errorf("dry run: outcome %q, want preview", got)
	}
}

// A config set that the run left out or could not restore is a gap in the requested
// state. It is none when the set already matched, or when the person left it out: with
// the restore filter, with restore off, or with the app that it belongs to.
func TestApplyOutcomeNamesEveryConfigSetThatWasNotRestored(t *testing.T) {
	var arriving map[string]bool
	outcome := func(status planner.TerminalStatus, reason planner.ResolutionReason, leftOut map[string]bool, dryRun bool) string {
		set := planner.ConfigResolution{ModuleID: "apps.editor", Status: status}
		if reason != "" {
			set.Reason = &reason
		}
		return applyOutcome(&ApplyResult{ConfigResultFields: &ConfigResultFields{ConfigResolutions: []planner.ConfigResolution{set}}}, leftOut, arriving, true, dryRun, false)
	}
	requested := map[planner.ResolutionReason]bool{
		planner.ReasonAlreadyUpToDate: true, planner.ReasonRestoreFiltered: true, planner.ReasonRestoreNotEnabled: true,
		"": true, // a module restore whose files match, except an optional one that the bundle does not hold
	}
	for _, reason := range []planner.ResolutionReason{
		"",
		planner.ReasonUnknownGeneration, planner.ReasonAmbiguousGeneration, planner.ReasonDowngradeUnsupported,
		planner.ReasonMigrationPathMissing, planner.ReasonPlatformMappingMissing, planner.ReasonAmbiguousTargetInstance,
		planner.ReasonTargetNotDetected, planner.ReasonMappedTargetNotDetected, planner.ReasonMappedTargetIncompatible,
		planner.ReasonTargetCollision, planner.ReasonPayloadIntegrityFailed, planner.ReasonUnsupportedModuleSchema,
		planner.ReasonCatalogModuleMissing, planner.ReasonConfigSetMissing, planner.ReasonSourceGenerationUnknown,
		planner.ReasonSourceGenerationDefinitionChanged, planner.ReasonAppRunning, planner.ReasonRecoveryRequired,
		planner.ReasonRestoreFiltered, planner.ReasonRestoreNotEnabled, planner.ReasonTargetDetectionFailed,
		planner.ReasonStagingValidationFailed, planner.ReasonBackupFailed, planner.ReasonJournalIntentFailed,
		planner.ReasonCommitFailed, planner.ReasonTargetValidationFailed, planner.ReasonJournalCompletionFailed,
		planner.ReasonSettingsStrategyUnavailable, planner.ReasonHomeManagerImportRequired,
		planner.ReasonDesktopChangeRefused, planner.ReasonAlreadyUpToDate,
	} {
		want, wantDryRun := "partial", "partial"
		if requested[reason] {
			want, wantDryRun = "complete", "preview"
		}
		if got := outcome(planner.StatusSkipped, reason, nil, false); got != want {
			t.Errorf("skipped for %q: outcome %q, want %q", reason, got, want)
		}
		if got := outcome(planner.StatusSkipped, reason, nil, true); got != wantDryRun {
			t.Errorf("dry run, skipped for %q: outcome %q, want %q", reason, got, wantDryRun)
		}
		for _, status := range []planner.TerminalStatus{planner.StatusFailed, planner.StatusRolledBack, planner.StatusRollbackFailed} {
			if got := outcome(status, reason, nil, false); got != "partial" {
				t.Errorf("%s for %q: outcome %q, want partial", status, reason, got)
			}
		}
	}
	if got := outcome(planner.StatusRestored, "", nil, false); got != "complete" {
		t.Errorf("restored: outcome %q", got)
	}
	if got := outcome(planner.StatusPlanned, "", nil, true); got != "preview" {
		t.Errorf("planned: outcome %q", got)
	}
	excluded := map[string]bool{"apps.editor": true}
	if got := outcome(planner.StatusSkipped, planner.ReasonTargetNotDetected, excluded, false); got != "complete" {
		t.Errorf("set of an excluded app: outcome %q, want complete", got)
	}
	if got := outcome(planner.StatusFailed, planner.ReasonCommitFailed, excluded, false); got != "partial" {
		t.Errorf("failed set of an excluded app: outcome %q, want partial", got)
	}
	arriving = map[string]bool{"apps.editor": true}
	if got := outcome(planner.StatusSkipped, planner.ReasonTargetNotDetected, nil, true); got != "preview" {
		t.Errorf("dry run that installs the app of the set: outcome %q, want preview", got)
	}
	if got := outcome(planner.StatusSkipped, planner.ReasonAppRunning, nil, true); got != "partial" {
		t.Errorf("dry run that installs the app of a set with another reason: outcome %q, want partial", got)
	}
	arriving = map[string]bool{"apps.other": true}
	if got := outcome(planner.StatusSkipped, planner.ReasonTargetNotDetected, nil, true); got != "partial" {
		t.Errorf("dry run that installs another app: outcome %q, want partial", got)
	}
}

// An optional file that the bundle does not hold is no gap: the second apply of an
// ordinary flat bundle finds every other file up to date and has nothing left to do.
func TestApplyTwiceOfAFlatModuleBundleWithAnOptionalFileIsComplete(t *testing.T) {
	withEditorHost(t, func(string, string, *fakeBrewDriver) {
		mf := writeTempManifest(t, `{"version":1,"name":"flat","apps":[],"restore":[
			{"type":"copy","source":"settings.json","target":"~/settings.json","fromModule":"apps.flat"},
			{"type":"copy","source":"keys.json","target":"~/keys.json","optional":true,"fromModule":"apps.flat"}]}`)
		if err := os.WriteFile(filepath.Join(filepath.Dir(mf), "settings.json"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for run, want := range []planner.TerminalStatus{planner.StatusRestored, planner.StatusSkipped} {
			raw, envErr := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
			if envErr != nil {
				t.Fatal(envErr)
			}
			applied := raw.(*ApplyResult)
			if len(applied.ConfigResolutions) != 1 || applied.ConfigResolutions[0].Status != want || applied.ConfigResolutions[0].Reason != nil {
				t.Fatalf("apply %d: resolutions %+v", run+1, applied.ConfigResolutions)
			}
			if applied.Outcome != "complete" {
				t.Fatalf("apply %d: outcome %q, want complete", run+1, applied.Outcome)
			}
		}
	})
}

// On a new machine the preview cannot find an app that the same run installs, so its
// settings are no gap yet. An app that the preview leaves out still is one.
func TestDryRunOnANewMachineDoesNotCountTheAppsItWouldInstall(t *testing.T) {
	manifestPath, _, module := chocolateyPostInstallGenerationFixture(t)
	repoRoot := t.TempDir()
	originalConfigCatalog, originalModuleCatalog, originalRoot := loadConfigRestoreCatalogFn, loadModuleCatalogFn, resolveRepoRootFn
	catalog := map[string]*modules.Module{module.ID: module}
	loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return catalog, nil, nil
	}
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	resolveRepoRootFn = func() string { return repoRoot }
	t.Cleanup(func() {
		loadConfigRestoreCatalogFn, loadModuleCatalogFn, resolveRepoRootFn = originalConfigCatalog, originalModuleCatalog, originalRoot
	})
	chocolatey := &laneTestDriver{name: "chocolatey", installed: map[string]bool{}, versions: map[string]string{}}
	withNamedDriverLanes(t, map[string]driver.Driver{"chocolatey": chocolatey}, nil, func() {
		raw, envErr := RunApply(ApplyFlags{Manifest: manifestPath, EnableRestore: true, DryRun: true})
		if envErr != nil {
			t.Fatal(envErr)
		}
		applied := raw.(*ApplyResult)
		if len(applied.ConfigResolutions) != 1 || applied.ConfigResolutions[0].Reason == nil || *applied.ConfigResolutions[0].Reason != planner.ReasonTargetNotDetected {
			t.Fatalf("resolutions = %+v", applied.ConfigResolutions)
		}
		if applied.Outcome != "preview" {
			t.Fatalf("outcome %q, want preview (%+v)", applied.Outcome, applied.Actions)
		}
	})
}

// The choices exclude an app, and that names the module whose settings the person left
// out. A module that another app still brings is not left out.
func TestExcludedAppLeavesItsModuleOut(t *testing.T) {
	withEditorHost(t, func(string, string, *fakeBrewDriver) {
		choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"linux:flatpak:org.example.Editor":{"skip":true}}}`)
		catalog, err := loadPlacementCatalogFn("")
		if err != nil {
			t.Fatal(err)
		}
		editor := manifest.App{ID: "editor", Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Editor"}}
		placement, envErr := placeOnHost(&manifest.Manifest{Version: 1, Apps: []manifest.App{editor}}, catalog, choices, false, nil)
		if envErr != nil {
			t.Fatal(envErr)
		}
		if !placement.leftOut["apps.editor"] || len(placement.leftOut) != 1 {
			t.Fatalf("left out = %v", placement.leftOut)
		}
		placement, envErr = placeOnHost(&manifest.Manifest{Version: 1, Apps: []manifest.App{editor}}, catalog, "", false, nil)
		if envErr != nil || placement != nil && len(placement.leftOut) != 0 {
			t.Fatalf("no choices: %+v, %v", placement, envErr)
		}
	})
}

// An inline restore entry has no config set, so its failure shows only in the outcome
// and in the events.
func TestApplyWithAFailedInlineRestoreIsPartial(t *testing.T) {
	withEditorHost(t, func(string, string, *fakeBrewDriver) {
		mf := writeTempManifest(t, `{"version":1,"name":"inline","apps":[],"restore":[{"type":"copy","source":"missing.txt","target":"~/copied.txt"}]}`)
		raw, envErr := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
		applied, ok := raw.(*ApplyResult)
		if !ok {
			t.Fatalf("result %T, %v", raw, envErr)
		}
		if applied.Outcome != "partial" {
			t.Fatalf("outcome %q, want partial (%v)", applied.Outcome, envErr)
		}
	})
}
