// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

func reads(t *testing.T, got, want string) {
	t.Helper()
	if want = strings.TrimPrefix(want, "\n"); got != want {
		t.Errorf("it prints\n%s\n\nwant\n%s", got, want)
	}
}

func TestPlanIsReadable(t *testing.T) {
	left := false
	result := &PlanResult{
		Manifest: PlanManifestRef{Path: "setup.endstate", Name: "example"},
		Plan:     planner.PlanSummary{Total: 7, ToInstall: 1, AlreadyPresent: 1, Skipped: 5},
		Actions: []planner.PlanAction{
			{ID: "example-notes", DisplayName: "Example Notes", Driver: "flatpak", CurrentStatus: "missing", PlannedAction: "install",
				Mapping: &modules.PlatformMapping{Note: "It has no tray icon here."}},
			{ID: "example-tool", CurrentStatus: "present", PlannedAction: "none"},
			{ID: "example-one", CurrentStatus: "skipped", Reason: "unsupported_on_linux", Message: "No Linux package: It needs Windows.", Mapping: &modules.PlatformMapping{Note: "It needs Windows."}},
			{ID: "example-two", CurrentStatus: "skipped", Reason: "unsupported_on_linux", Message: "No Linux package: It needs Windows.", Mapping: &modules.PlatformMapping{Note: "It needs Windows."}},
			{ID: "example-viewer", DisplayName: "Example Viewer", CurrentStatus: "skipped", Reason: "unsupported_on_linux", Message: "No Linux package.",
				Mapping: &modules.PlatformMapping{SourceID: "winget:Example.Viewer", Facts: &modules.Facts{Do: "Download it from its maker."},
					Suggestions: []modules.Suggestion{{Alternative: modules.Alternative{ID: "example-paint", Name: "Example Paint", Note: "Draws only."}}}}},
			{ID: "example-broken", CurrentStatus: "failed", PlannedAction: "skip", Message: "The list of apps did not answer."},
			{ID: "example-new", CurrentStatus: "skipped", Reason: "a_new_code"},
			{ID: "example-other", CurrentStatus: "missing", PlannedAction: "install", Selected: &left},
		},
		Settings: []portable.Result{
			{ModuleID: "apps.example-notes", ID: "theme", Status: "drift"},
			{ModuleID: "apps.example-notes", ID: "font", Status: "failed", Reason: "setting_unreadable"},
			{ModuleID: "apps.example-other", ID: "zoom", Status: "skipped", Reason: "copy_missing", Selected: &left},
		},
		RestoreEntries: []RestoreEntryRow{
			{Type: "copy", DisplayName: "Example Notes", Target: "/a"},
			{Type: "copy", DisplayName: "Example Notes", Target: "/b"},
			{Type: "delete-glob", DisplayName: "Example Tool", Target: "/cache", Pattern: "*.old"},
			{Type: "copy", Target: "/own"},
		},
		Warnings: []CommandWarning{{Code: "example", Message: "One source did not answer.", TerminalHint: "Add --example."}},
	}
	reads(t, result.String(), `
Plan for example (setup.endstate)

Will be installed (1):
  Example Notes (example-notes, flatpak)
    It has no tray icon here.

Here already (1): example-tool

Stays out (4):
  Example Viewer (example-viewer): Endstate knows no package of it for Linux
    Download it from its maker.
    Instead of it: Example Paint (example-paint): Draws only.
    To choose, name it in a file for --choices: winget:Example.Viewer
  Endstate knows no package of it for Linux: It needs Windows: example-one, example-two
  a new code: example-new

Could not be checked (1):
  The list of apps did not answer: example-broken

Preferences that apply sets with --enable-restore (1):
  apps.example-notes theme

Preferences that failed (1):
  the settings file or its value could not be understood: apps.example-notes font

Saved settings that apply can write with --enable-restore (3):
  Example Tool: deletes *.old in /cache
  /own
  Example Notes: 2 places

Left out by your options (2):
  example-other, would be installed
  preferences: apps.example-other zoom (the app is not installed)

Warnings (1):
  One source did not answer.
    Add --example.

Apps: 1 to install, 1 here already, 4 not installed, 1 that could not be checked, 1 left out.
Preferences: 1 to set, 1 failed, 1 left out.
Saved settings: 3 to write.
Nothing was changed.
To install: endstate apply --manifest setup.endstate
To install, and to put back the settings too: endstate apply --manifest setup.endstate --enable-restore`)
}

func TestPlanOffersOnlyTheOtherReplacements(t *testing.T) {
	result := &PlanResult{Actions: []planner.PlanAction{{
		ID: "example-viewer", CurrentStatus: "missing", PlannedAction: "install",
		Mapping: &modules.PlatformMapping{
			Alternative: "example-paint", Note: "Draws only.",
			Suggestions: []modules.Suggestion{
				{Alternative: modules.Alternative{ID: "example-paint", Name: "Example Paint", Note: "Draws only."}},
				{Alternative: modules.Alternative{ID: "example-sketch", Name: "Example Sketch"}},
			},
		},
	}}}
	got := result.String()
	if strings.Contains(got, "Instead of it: Example Paint") || !strings.Contains(got, "Instead of it: Example Sketch") || !strings.Contains(got, "Draws only.") {
		t.Fatalf("plan should keep the chosen app's note and offer only the other replacement:\n%s", got)
	}
	result.Actions[0].Mapping.SourceID = "winget:Example.Viewer"
	if got := result.String(); !strings.Contains(got, "To choose, name it") {
		t.Fatalf("plan should say how to choose the other replacement:\n%s", got)
	}
	result.Actions[0].Mapping.Suggestions = result.Actions[0].Mapping.Suggestions[:1]
	if got := result.String(); strings.Contains(got, "To choose, name it") {
		t.Fatalf("plan should ask for no choice when none is left:\n%s", got)
	}
}

// The first plan on a Linux system without Nix: each program waits, and the next command starts the setup.
func TestPlanBeforeTheSetupIsReadable(t *testing.T) {
	result := &PlanResult{
		Manifest: PlanManifestRef{Path: "my setup.jsonc", Name: "example"},
		Plan:     planner.PlanSummary{Total: 2, Skipped: 2},
		Actions: []planner.PlanAction{
			{ID: "ripgrep", CurrentStatus: "skipped", Reason: "backend_unavailable", Message: "The package backend is unavailable."},
			{ID: "fd", CurrentStatus: "skipped", Reason: "backend_unavailable", Message: "The package backend is unavailable."},
		},
		Warnings: []CommandWarning{{Code: WarningBackendSetupRequired, Message: "2 programs need a setup."}},
	}
	got := result.String()
	for _, want := range []string{
		"\nInstalls after the setup that the warning below names (2):\n  ripgrep\n  fd\n",
		"\nWarnings (1):\n  2 programs need a setup.\n",
		"\nApps: 0 to install, 0 here already, 2 waiting for the setup, 0 not installed.\nNothing was changed.\n",
		"\nTo install: endstate apply --manifest " + commandPath("my setup.jsonc", hostOSFn()) + " --bootstrap-backends",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in\n%s", want, got)
		}
	}
	result.Warnings[0] = CommandWarning{Code: WarningBackendSetupManual, Message: "Run this: `example`"}
	if got := result.String(); !strings.HasSuffix(got, "\nAfter the command of the warning, look again with: endstate plan --manifest "+commandPath("my setup.jsonc", hostOSFn())) {
		t.Errorf("no next command in\n%s", got)
	}
}

func TestCaptureIsReadable(t *testing.T) {
	inSave, failed := true, "capture_not_declared"
	result := &CaptureResult{
		namesLeftOut: true,
		OutputPath:   "setup.endstate",
		PrivateContent: []PrivateContent{
			{"apps.example-notes", "Example Notes", privateFound}, {"", homeManagerName, privatePossible},
		},
		AppsIncluded: []CaptureApp{
			{ID: "Example.Notes", Name: "Example Notes", ManifestID: "example-notes", Source: "winget", SettingIDs: []string{"theme"}},
			{ID: "ripgrep", ManifestID: "ripgrep", Source: "nix"},
		},
		SourceInventoryCounts: map[string]int{"apt": 12},
		ConfigModules: []CaptureModuleResult{
			{ID: "apps.example-notes", DisplayName: "Example Notes", Status: "captured", Reason: "withheld", ByHand: []string{"notes.reg"}, Warnings: []string{"One file is a link."}},
			{ID: "apps.example-tool", DisplayName: "Example Tool", Status: "skipped", Reason: "not_found"},
			{ID: "apps.example-paint", DisplayName: "Example Paint", Status: "skipped", Reason: "not_found"},
			{ID: "apps.example-mail", DisplayName: "Example Mail", Status: "error", Reason: "not_readable", Errors: []string{"The file mail.ini could not be read."}},
		},
		ModulesWithoutApp:    []AnswerModule{{ID: "desktop.clock", DisplayName: "Clock", SettingIDs: []string{"seconds"}}},
		LeftOutModules:       []AnswerModule{{ID: "apps.example-vpn", DisplayName: "Example VPN"}},
		ConfigsCaptureErrors: []string{"The file mail.ini could not be read.", "The folder of Example Mail is gone."},
		CaptureWarnings:      []string{"Example VPN was left out."},
		Counts:               CaptureCountsFull{TotalFound: 8, Included: 2, Skipped: 6, FilteredRuntimes: 3, FilteredStoreApps: 1, SensitiveExcludedCount: 4},
		ConfigCapture: &CaptureConfigSummary{
			generationAware: true,
			ConfigSets:      []CaptureConfigSetResult{{ModuleID: "apps.example-tool", DisplayName: "Preferences", Status: "failed", Reason: &failed}},
			Diagnostics:     []bundle.CaptureBundleDiagnostic{{ModuleID: "apps.example-tool", ConfigSetID: "preferences", Code: "example_code", Detail: "The set has no file."}},
		},
		Discovery: &discovery.Result{
			Sources: []discovery.SourceStatus{
				{ID: "flatpak", State: discovery.SourceSucceeded},
				{ID: "snap", State: discovery.SourceNotAvailable},
				{ID: "debian", State: discovery.SourceFailed, Reason: "timeout", Message: "The list took too long.", Diagnostic: &discovery.SourceDiagnostic{Code: "deadline"}},
			},
			Unresolved: []discovery.UnresolvedItem{
				{ID: "desktop:a", DisplayName: "Example Radio", Reason: "mapping_missing", Message: "No mapping."},
				{ID: "desktop:b", DisplayName: "Example Files", Reason: "mapping_missing", Message: "No mapping.", InSave: &inSave},
			},
			Warnings: []discovery.Warning{
				{Code: "settings", ItemID: "example-tool", Message: "Settings not captured for this app."},
				{Code: "repeated", Message: "One source did not answer."},
			},
		},
		Warnings: []CommandWarning{{Code: "example", Message: "One source did not answer."}, {Code: "example", Message: "One source did not answer."}},
	}
	reads(t, result.String(), `
Saved in setup.endstate

Apps in the save (2):
  Example Notes (example-notes, winget)
  ripgrep (nix)

Packages of the system that the save lists, by package manager (1):
  apt: 12

Settings in the save (3):
  Example Notes: theme
  Example Notes
  Clock: seconds

Saved, but you put them back by hand (1):
  Example Notes: notes.reg

Saved in part, or with a note (1):
  Example Notes
    kept private
    One file is a link.

Settings that are not in the save (3):
  Example Mail: could not be read
    The file mail.ini could not be read.
  no saved settings on this computer: Example Tool, Example Paint

Left out by --exclude (1):
  settings of Example VPN

Not in the save (4):
  3 runtimes, which --include-runtimes saves too
  1 apps of the Microsoft Store
  2 apps that your options leave out
  4 secrets, which a save never holds

The file names the apps that your options leave out. For somebody else, make one with --share: it names only what you selected.

Programs that another computer does not get by themselves (2):
  Endstate knows no package of it for another computer: Example Radio
  the save lists the package, for this kind of system only: Example Files

Sources of apps without an answer (2):
  not on this computer: snap
  The list took too long (deadline): debian

Notes about the search (1):
  Settings not captured for this app: example-tool

Notes about the settings (4):
  The folder of Example Mail is gone.
  Example VPN was left out.
  Preferences (apps.example-tool): not in the save, capture not declared
  preferences (apps.example-tool): The set has no file.

Warnings (1):
  One source did not answer.

Saved settings in which people can keep a login (2):
  Example Notes: an address with a login is in it
  Home Manager
This file opens without a password.
Before you send it, or copy it to a stick or a cloud folder, lock a copy with: endstate lock --from setup.endstate --out setup-locked.endstate

Apps: 2 in the save.
Saved settings: 3 in the save, 1 of them in part or with a note, 3 not in the save.
To see what it sets up on a computer: endstate plan --manifest setup.endstate`)
}

// The engine knows no login in most saves, and that is no proof. So the file gets the suggestion all the same.
func TestEveryCapturedSaveSuggestsAPassword(t *testing.T) {
	got := (&CaptureResult{OutputPath: "setup.endstate", PrivateContent: []PrivateContent{}}).String()
	for _, line := range []string{"\nThis file opens without a password.\n", "endstate lock --from setup.endstate --out setup-locked.endstate\n"} {
		if !strings.Contains(got, line) {
			t.Errorf("no %q in\n%s", line, got)
		}
	}
	if strings.Contains(got, "can keep a login") {
		t.Errorf("a heading without an app in\n%s", got)
	}
	// lock takes no plain list.
	if got := (&CaptureResult{OutputPath: "setup.jsonc"}).String(); strings.Contains(got, "endstate lock") {
		t.Errorf("lock for a plain list in\n%s", got)
	}
}

func TestVerifyIsReadable(t *testing.T) {
	result := &VerifyResult{
		Manifest: VerifyManifestRef{Path: "setup.jsonc", Name: "example"},
		Summary:  VerifySummary{Total: 4, Pass: 1, Fail: 2, Skipped: 1},
		Results: []VerifyItem{
			{Type: "app", ID: "ripgrep", Status: "pass"},
			{Type: "app", ID: "example-notes", Name: "Example Notes", Status: "fail", Reason: "missing"},
			{Type: "app", ID: "example-tool", Status: "fail", Reason: "version_drift", Version: "1.0", Expected: "2.0"},
			{Type: "setting", ID: "theme", Name: "apps.example-notes", Status: "skipped", Reason: "setting_owner_unavailable"},
		},
		Warnings: []CommandWarning{{Code: "example", Message: "One source did not answer."}},
	}
	reads(t, result.String(), `
Check of example (setup.jsonc)

Not as in the setup (2):
  Example Notes (example-notes): not installed
  example-tool: another version than in the setup (version 1.0, the setup wants 2.0)

Not checked (1):
  apps.example-notes (theme): Endstate did not find the app

As in the setup (1): ripgrep

Warnings (1):
  One source did not answer.

Checks: 1 ok, 2 failed, 1 not checked.
To see what would change: endstate plan --manifest setup.jsonc
To install what is missing and change the versions that differ: endstate apply --manifest setup.jsonc --repin --confirm`)
}

func TestCommandPath(t *testing.T) {
	for _, c := range [][3]string{
		{"linux", "a/b.jsonc", "a/b.jsonc"},
		{"linux", "it's $HOME.jsonc", `'it'\''s $HOME.jsonc'`},
		{"linux", `a\b`, `'a\b'`},
		{"windows", `C:\a\b.jsonc`, `C:\a\b.jsonc`},
		{"windows", `C:\my files\b.jsonc`, `"C:\my files\b.jsonc"`},
	} {
		if got := commandPath(c[1], c[0]); got != c[2] {
			t.Errorf("%s on %s: %s, want %s", c[1], c[0], got, c[2])
		}
	}
}
