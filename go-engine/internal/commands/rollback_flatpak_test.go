// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

const flatpakRunID = "apply-20250101-120000-250-1234abcd"

var flatpakRunStart = time.Date(2025, 1, 1, 12, 0, 0, 250_000_000, time.UTC)

// A bare rollback of a Linux apply that ran the Nix and Flatpak lanes must
// revert both: the native Nix step and the Flatpak apps that run installed.
// Without the Flatpak lane, rollback leaves those apps installed silently.
func TestRollback_Realizer_Bare_RevertsNixAndFlatpakRun(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seed := []*provision.Generation{
		{Backend: "nix", Native: "3", RunID: "apply-old", AddedRefs: []string{"nixpkgs#old"}},
		{Backend: "flatpak", RunID: "apply-old", AddedRefs: []string{"org.example.Old"}},
		{Backend: "nix", Native: "4", RunID: flatpakRunID, AddedRefs: []string{"nixpkgs#jq"}},
		{Backend: "flatpak", RunID: flatpakRunID, Timestamp: flatpakRunStart.Format(time.RFC3339), AddedRefs: []string{"com.visualstudio.code"}},
	}
	for _, g := range seed {
		if err := provision.Write(g); err != nil {
			t.Fatalf("seed generation: %v", err)
		}
	}

	fp := &fakeBrewDriver{installed: map[string]bool{"com.visualstudio.code": true, "org.example.Old": true}}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{manager: distro.APT})
	flatpakUserAppBirthTime = func(string) (time.Time, bool) { return flatpakRunStart, false }
	fr := capableRealizer(setOf(4, "jq"))
	var result *RollbackResult
	withRealizerOnly(fr, func() {
		raw, env := RunRollback(RollbackFlags{Confirm: true})
		if env != nil {
			t.Fatalf("unexpected envelope error: %+v", env)
		}
		result = raw.(*RollbackResult)
	})

	if fr.rollbackCalls != 1 || fr.lastRollbackArg != -1 {
		t.Errorf("want native Rollback(-1) once, got calls=%d arg=%d", fr.rollbackCalls, fr.lastRollbackArg)
	}
	if len(fp.uninstallCalls) != 1 || fp.uninstallCalls[0] != "com.visualstudio.code" {
		t.Fatalf("flatpak uninstall calls = %v, want only the newest run's app", fp.uninstallCalls)
	}
	if result.Backend != "mixed" || strings.Join(result.RemovedRefs, ",") != "nixpkgs#jq,com.visualstudio.code" {
		t.Errorf("result = %+v, want mixed removing nixpkgs#jq and com.visualstudio.code", result)
	}
	gens, _ := provision.List()
	var flatpakRollback *provision.Generation
	for _, g := range gens {
		if g.Rollback && g.Backend == "flatpak" {
			flatpakRollback = g
		}
	}
	if flatpakRollback == nil || len(flatpakRollback.RemovedRefs) != 1 {
		t.Fatalf("expected a flatpak rollback generation removing one app, got %+v", flatpakRollback)
	}
}

func writeFlatpakRun(t *testing.T, runID string, end time.Time, refs ...string) *provision.Generation {
	t.Helper()
	g := &provision.Generation{Backend: "flatpak", RunID: runID, AddedRefs: refs}
	if !end.IsZero() {
		g.Timestamp = end.Format(time.RFC3339)
	}
	for _, ref := range refs {
		g.Items = append(g.Items, provision.ProvItem{ID: strings.TrimPrefix(ref, "org.example."), Ref: ref, Status: "installed", Version: "1"})
	}
	if err := provision.Write(g); err != nil {
		t.Fatal(err)
	}
	return g
}

func rollbackFlatpaks(t *testing.T, flags RollbackFlags) (*RollbackResult, *envelope.Error) {
	t.Helper()
	var result *RollbackResult
	var err *envelope.Error
	withRealizerOnly(capableRealizer(setOf(1)), func() {
		raw, e := RunRollback(flags)
		result, _ = raw.(*RollbackResult)
		err = e
	})
	if result == nil {
		t.Fatalf("no rollback result: %+v", err)
	}
	return result, err
}

func TestRollbackFlatpakKeepsCopiesOutsideTheSetupWindow(t *testing.T) {
	const ref = "org.example.Reader"
	end := flatpakRunStart.Truncate(time.Second).Add(time.Second)
	for _, tc := range []struct {
		name, runID string
		created     time.Time
		kept        bool
		noTimestamp bool
	}{
		{name: "the setup's copy", runID: flatpakRunID, created: flatpakRunStart},
		{name: "the end of the recorded second", runID: flatpakRunID, created: end.Add(-time.Nanosecond)},
		{name: "a preceding copy in the same second", runID: flatpakRunID, created: flatpakRunStart.Add(-time.Nanosecond), kept: true},
		{name: "a reinstalled copy in the following second", runID: flatpakRunID, created: end, kept: true},
		{name: "no folder time", runID: flatpakRunID, kept: true},
		{name: "no run start", runID: "apply-legacy", created: flatpakRunStart, kept: true},
		{name: "no run end", runID: flatpakRunID, created: flatpakRunStart, kept: true, noTimestamp: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			finished := flatpakRunStart
			if tc.noTimestamp {
				finished = time.Time{}
			}
			writeFlatpakRun(t, tc.runID, finished, ref)
			fp := &fakeBrewDriver{installed: map[string]bool{ref: true}}
			withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{})
			flatpakUserAppBirthTime = func(string) (time.Time, bool) { return tc.created, false }
			result, e := rollbackFlatpaks(t, RollbackFlags{Confirm: true})
			if e != nil || result.Partial || result.NewGeneration == 0 || len(result.FailedRefs) != 0 {
				t.Fatalf("undo = %+v, %+v", result, e)
			}
			if tc.kept {
				if len(result.Warnings) != 1 || result.Warnings[0].Code != "package_left" || result.Warnings[0].Driver != "flatpak" || result.Warnings[0].Ref != ref {
					t.Fatalf("warning = %+v", result.Warnings)
				}
				w := result.Warnings[0]
				if tc.created.IsZero() {
					if want := "Endstate leaves org.example.Reader. It cannot tell whether the setup installed this copy, so it can be one that you installed yourself. If you do not need it, remove it yourself."; w.Message != want {
						t.Errorf("message = %q, want %q", w.Message, want)
					}
				} else if !strings.Contains(w.Message, tc.created.Local().Format(time.DateTime)) || !strings.Contains(w.Message, "If you do not need it, remove it yourself.") {
					t.Errorf("warning does not explain the choice: %q", w.Message)
				}
				if len(result.RemovedRefs)+len(result.RemovedPackages)+len(fp.uninstallCalls) != 0 || !fp.installed[ref] {
					t.Errorf("the kept copy was counted or removed: %+v, uninstalls %v", result, fp.uninstallCalls)
				}
			} else if !slices.Equal(result.RemovedRefs, []string{ref}) || !slices.Equal(fp.uninstallCalls, []string{ref}) || fp.installed[ref] || len(result.Warnings) != 0 {
				t.Errorf("the setup's copy was not removed: %+v, uninstalls %v", result, fp.uninstallCalls)
			}
		})
	}
}

func TestRollbackFlatpakCountsASystemOnlyCopyAsAbsent(t *testing.T) {
	const ref = "org.example.Reader"
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	system := t.TempDir()
	t.Setenv("FLATPAK_SYSTEM_DIR", system)
	t.Setenv("FLATPAK_USER_DIR", t.TempDir())
	deployment := filepath.Join(system, "app", ref, "x86_64", "stable", "commit")
	if err := os.MkdirAll(deployment, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFlatpakRun(t, flatpakRunID, flatpakRunStart, ref)
	fp := &fakeBrewDriver{}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{})
	flatpakUserAppBirthTime = flatpak.UserAppBirthTime
	preview, e := rollbackFlatpaks(t, RollbackFlags{DryRun: true})
	if e != nil || !slices.Equal(preview.RemovedRefs, []string{ref}) || len(preview.Warnings) != 0 {
		t.Fatalf("preview = %+v, %+v", preview, e)
	}
	result, e := rollbackFlatpaks(t, RollbackFlags{Confirm: true})
	if e != nil || !slices.Equal(result.RemovedRefs, preview.RemovedRefs) || len(result.FailedRefs)+len(result.Warnings)+len(fp.uninstallCalls) != 0 {
		t.Fatalf("undo = %+v, %+v, calls %v", result, e, fp.uninstallCalls)
	}
	if _, err := os.Stat(deployment); err != nil {
		t.Errorf("the system copy changed: %v", err)
	}
}

func TestRollbackFlatpakLeavesTwoUserBranches(t *testing.T) {
	const ref = "org.example.Reader"
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	user := t.TempDir()
	t.Setenv("FLATPAK_USER_DIR", user)
	for _, branch := range []string{"stable", "beta"} {
		if err := os.MkdirAll(filepath.Join(user, "app", ref, "x86_64", branch, "commit"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFlatpakRun(t, flatpakRunID, flatpakRunStart, ref)
	fp := &fakeBrewDriver{installed: map[string]bool{ref: true}}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{})
	flatpakUserAppBirthTime = flatpak.UserAppBirthTime
	for _, dry := range []bool{true, false} {
		result, e := rollbackFlatpaks(t, RollbackFlags{DryRun: dry, Confirm: !dry})
		if e != nil || len(result.Warnings) != 1 || result.Warnings[0].Code != "package_left" || result.Warnings[0].Ref != ref ||
			len(result.RemovedRefs)+len(result.RemovedPackages)+len(result.FailedRefs)+len(fp.uninstallCalls) != 0 {
			t.Errorf("undo (dry run %v) = %+v, %+v, uninstalls %v", dry, result, e, fp.uninstallCalls)
		}
	}
}

func TestRollbackFlatpakSeparatesAKeptCopyFromAnUninstall(t *testing.T) {
	const left, owned = "org.example.Left", "org.example.Owned"
	for _, fail := range []bool{false, true} {
		name := "one left and one removed"
		if fail {
			name = "one left and one failed"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			seed := writeFlatpakRun(t, flatpakRunID, flatpakRunStart, left, owned)
			fp := &fakeBrewDriver{installed: map[string]bool{left: true, owned: true}}
			if fail {
				fp.uninstallResults = map[string]*driver.UninstallResult{owned: {Status: driver.StatusFailed}}
			}
			withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{})
			flatpakUserAppBirthTime = func(ref string) (time.Time, bool) {
				if ref == left {
					return flatpakRunStart.Add(time.Hour), false
				}
				return flatpakRunStart, false
			}
			preview, e := rollbackFlatpaks(t, RollbackFlags{DryRun: true})
			if e != nil || !slices.Equal(preview.RemovedRefs, []string{owned}) || len(fp.uninstallCalls) != 0 || preview.NewGeneration != 0 {
				t.Fatalf("preview = %+v, %+v, calls %v", preview, e, fp.uninstallCalls)
			}
			result, e := rollbackFlatpaks(t, RollbackFlags{Confirm: true})
			if !slices.Equal(fp.uninstallCalls, []string{owned}) || !fp.installed[left] || len(preview.Warnings) != 1 || !slices.EqualFunc(result.Warnings, preview.Warnings, sameWarning) {
				t.Errorf("left copy or warning changed: preview %+v, live %+v, uninstalls %v", preview, result, fp.uninstallCalls)
			}
			gens, err := provision.List()
			if err != nil || len(gens) == 0 {
				t.Fatalf("history = %v, %v", gens, err)
			}
			if fail {
				if e == nil || e.Code != envelope.ErrRollbackFailed || !result.Partial || !slices.Equal(result.FailedRefs, []string{owned}) ||
					len(result.RemovedRefs)+len(result.RemovedPackages) != 0 || gens[0].Number != seed.Number {
					t.Errorf("undo failure = %+v, %+v, history head %+v", result, e, gens[0])
				}
				if _, e := rollbackFlatpaks(t, RollbackFlags{RunID: flatpakRunID, DryRun: true}); e != nil {
					t.Errorf("failed undo closed the run: %+v", e)
				}
			} else if e != nil || !slices.Equal(result.RemovedRefs, preview.RemovedRefs) || !slices.Equal(result.RemovedPackages, preview.RemovedPackages) ||
				!slices.Equal(result.RemovedPackages, []RollbackPackage{{ID: "Owned", Ref: owned}}) || gens[0].RevertsRunID != flatpakRunID || !slices.Equal(gens[0].RemovedRefs, []string{owned}) {
				t.Errorf("undo = %+v, %+v, history head %+v", result, e, gens[0])
			}
		})
	}
}

func TestRollbackFlatpakUsesTheNewestOpenAddition(t *testing.T) {
	const ref = "org.example.Reader"
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	base := writeFlatpakRun(t, "apply-20241230-120000", time.Time{})
	older := flatpakRunStart.Add(-24 * time.Hour)
	oldRun := "apply-" + older.Format("20060102-150405")
	writeFlatpakRun(t, oldRun, older, ref)
	writeFlatpakRun(t, flatpakRunID, flatpakRunStart, ref)
	fp := &fakeBrewDriver{installed: map[string]bool{ref: true}, versions: map[string]string{ref: "2"}}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{})
	flatpakUserAppBirthTime = func(string) (time.Time, bool) { return older, false }

	preview, e := rollbackFlatpaks(t, RollbackFlags{To: strconv.Itoa(base.Number), DryRun: true})
	if e != nil || len(preview.RemovedRefs) != 0 || len(preview.Warnings) != 1 || preview.Warnings[0].Ref != ref {
		t.Fatalf("preview across both additions = %+v, %+v", preview, e)
	}
	left, e := rollbackFlatpaks(t, RollbackFlags{RunID: flatpakRunID, Confirm: true})
	if e != nil || left.NewGeneration == 0 || len(left.RemovedRefs)+len(left.RemovedPackages)+len(left.FailedRefs)+len(fp.uninstallCalls) != 0 {
		t.Fatalf("all-left undo = %+v, %+v, calls %v", left, e, fp.uninstallCalls)
	}
	gens, err := provision.List()
	if err != nil || len(gens) == 0 {
		t.Fatalf("history = %v, %v", gens, err)
	}
	if g := gens[0]; g.Number != left.NewGeneration || !g.Rollback || g.RevertsRunID != flatpakRunID || len(g.RemovedRefs)+len(g.RemovedPackages) != 0 || g.Partial {
		t.Errorf("all-left history = %+v", g)
	}
	done, e := rollbackFlatpaks(t, RollbackFlags{RunID: oldRun, Confirm: true})
	if e != nil || !slices.Equal(done.RemovedRefs, []string{ref}) || !slices.Equal(fp.uninstallCalls, []string{ref}) || fp.installed[ref] {
		t.Errorf("undo of the older, updated copy = %+v, %+v, calls %v", done, e, fp.uninstallCalls)
	}
}

func TestRollbackFlatpakStaysOpenWhenItCannotRecordThatAllStayed(t *testing.T) {
	const ref = "org.example.Reader"
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	writeFlatpakRun(t, flatpakRunID, flatpakRunStart, ref)
	fp := &fakeBrewDriver{installed: map[string]bool{ref: true}}
	withLinuxLanes(t, func() (driver.Driver, error) { return fp, nil }, fakeHostPackages{})
	flatpakUserAppBirthTime = func(string) (time.Time, bool) { return flatpakRunStart.Add(time.Hour), false }
	readOnly(t, provision.Dir())
	result, e := rollbackFlatpaks(t, RollbackFlags{Confirm: true})
	if e == nil || e.Code != envelope.ErrRollbackFailed || !result.Partial || result.NewGeneration != 0 || len(result.Warnings) != 1 || len(result.RemovedRefs)+len(fp.uninstallCalls) != 0 {
		t.Errorf("undo without a record = %+v, %+v, uninstalls %v", result, e, fp.uninstallCalls)
	}
	if _, e := rollbackFlatpaks(t, RollbackFlags{RunID: flatpakRunID, DryRun: true}); e != nil {
		t.Errorf("the run is closed without a record: %+v", e)
	}
}

func TestUndoSettingsLeavesAReinstalledFlatpak(t *testing.T) {
	withAppliedEditorRun(t, func(_ string, run string, fp *fakeBrewDriver) {
		fp.installedAt[editorRef] = fp.installedAt[editorRef].Add(time.Hour)
		preview, e := rollbackFlatpaks(t, RollbackFlags{RunID: run, EnableRestore: true, DryRun: true})
		if e != nil || len(preview.Warnings) != 1 || preview.Warnings[0].Code != "package_left" || preview.Warnings[0].Ref != editorRef || len(preview.RemovedRefs) != 0 {
			t.Fatalf("settings undo preview = %+v, %+v", preview, e)
		}
		result, e := rollbackFlatpaks(t, RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
		if e != nil || result.NewGeneration == 0 || result.Partial || !fp.installed[editorRef] || !slices.EqualFunc(result.Warnings, preview.Warnings, sameWarning) ||
			len(result.RemovedRefs)+len(result.RemovedPackages)+len(result.FailedRefs)+len(fp.uninstallCalls) != 0 {
			t.Fatalf("settings undo = %+v, %+v, calls %v", result, e, fp.uninstallCalls)
		}
		if len(result.Settings) == 0 || slices.ContainsFunc(result.Settings, func(r portable.Result) bool { return r.Status != "reverted" }) {
			t.Errorf("settings undo did not revert the preferences: %+v", result.Settings)
		}
		if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, DryRun: true}); e == nil || e.Code != envelope.ErrGenerationNotFound {
			t.Errorf("the all-left settings undo did not close the run: %+v", e)
		}
	})
}
