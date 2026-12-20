// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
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
// warnings and leaves the outcome alone. A warning that says the run missed
// something (a link another command shadows, settings it could not carry) still
// gives partial.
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
		{WarningConfigNotCarried, "partial"},
	} {
		result := installed()
		result.Warnings = []CommandWarning{{Code: tc.code}}
		if got := applyOutcome(result, false, false); got != tc.want {
			t.Errorf("one installed app and warning %q: outcome %q, want %q", tc.code, got, tc.want)
		}
	}
	if got := applyOutcome(installed(), true, false); got != "preview" {
		t.Errorf("dry run: outcome %q, want preview", got)
	}
}
