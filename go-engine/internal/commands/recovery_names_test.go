// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// readOnly takes the write permission of a folder away until allow, or the end of the test.
func readOnly(t *testing.T, folder string) (allow func()) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the mode of the folder does not stop this user")
	}
	allow = func() { _ = os.Chmod(folder, 0o700) }
	t.Cleanup(allow)
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	return allow
}

// partlyUndone interrupts a restore of two files alone. Recovery changes the first back,
// and the folder of the second refuses that.
func (f pendingRevertFixture) partlyUndone(t *testing.T) (back, stays string) {
	t.Helper()
	folder := filepath.Join(f.repoRoot, "held")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	first, back := f.copyAction(t, "settings.json")
	second, stays := f.copyAction(t, filepath.Join("held", "other.json"))
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{first, second})
	f.interrupt(t)
	readOnly(t, folder)
	return back, stays
}

func wantNamed(t *testing.T, step, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s: %q does not say %q", step, text, want)
		}
	}
}

func warningText(warnings []CommandWarning) string {
	var text []string
	for _, warning := range warnings {
		text = append(text, warning.Message)
	}
	return strings.Join(text, " ")
}

// A recovery that changes one file back and is refused at the next one has changed that
// file. No later run names it, because it has its earlier state, so this one does.
func TestAPartOfARecoveryIsNamed(t *testing.T) {
	restores := func(t *testing.T, f pendingRevertFixture) string {
		return writeTempManifest(t, `{"version":1,"name":"files","restore":[{"type":"copy","source":"`+filepath.ToSlash(f.file(t, "payload", "x"))+`","target":"`+filepath.ToSlash(filepath.Join(f.repoRoot, "restored"))+`"}]}`)
	}
	t.Run("preferences", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			back, stays := h.partlyUndone(t)
			result := h.apply(t, false)
			wantNamed(t, "apply", warningText(result.Warnings), "changed back: "+back+".")
			h.wantFile(t, back, "before")
			h.wantFile(t, stays, "after")
			putFile(t, back, "after")
			undone, envErr := h.undo(result.StateRunID, false)
			if envErr != nil {
				t.Fatal(envErr)
			}
			wantNamed(t, "rollback", warningText(undone.Warnings), "changed back: "+back+".")
			h.wantFile(t, back, "before")
		})
	})
	for name, run := range map[string]func(manifest string) *envelope.Error{
		"apply": func(manifest string) *envelope.Error {
			_, envErr := RunApply(ApplyFlags{Manifest: manifest, EnableRestore: true, NoBootstrap: true})
			return envErr
		},
		"restore": func(manifest string) *envelope.Error {
			_, envErr := RunRestore(RestoreFlags{Manifest: manifest, EnableRestore: true})
			return envErr
		},
		"revert": func(string) *envelope.Error {
			_, envErr := RunRevert(RevertFlags{})
			return envErr
		},
	} {
		t.Run(name, func(t *testing.T) {
			withEditorHost(t, func(string, string, *fakeBrewDriver) {
				f := newPendingRevertFixture(t)
				back, stays := f.partlyUndone(t)
				envErr := run(restores(t, f))
				if envErr == nil {
					t.Fatalf("%s went on beside an interrupted restore of files", name)
				}
				wantNamed(t, name, envErr.Message, "changed back: "+back+".", stays)
				wantRefusal(t, envErr, "Check that Endstate can read and write "+stays)
				if strings.Contains(envErr.Message, "back: "+stays) {
					t.Errorf("%s names a file that stays as changed back: %q", name, envErr.Message)
				}
				f.wantFile(t, back, "before")
			})
		})
	}
}

// A revert that fails after it changed something has no result, so its error names what
// it changed: what the recovery undid, and the config sets before the one that failed.
func TestAFailedRevertNamesWhatItChangedBack(t *testing.T) {
	f := newPendingRevertFixture(t)
	older, edited := f.copyAction(t, "older.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{older})
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
	f.interrupt(t)
	putFile(t, edited, "edited by the person")
	_, envErr := RunRevert(RevertFlags{})
	wantRefusal(t, envErr, "changed back: "+target+".")
	f.wantFile(t, target, "before")
	f.wantFile(t, edited, "edited by the person")
	if _, envErr = RunRevert(RevertFlags{DryRun: true}); envErr == nil || strings.Contains(envErr.Message, "changed back") {
		t.Errorf("a preview says that it changed something: %+v", envErr)
	}

	for _, oneSet := range []bool{false, true} {
		f = newPendingRevertFixture(t)
		if err := os.MkdirAll(filepath.Join(f.repoRoot, "held"), 0o700); err != nil {
			t.Fatal(err)
		}
		second, stays := f.copyAction(t, filepath.Join("held", "other.json"))
		first, target := f.copyAction(t, "settings.json")
		if oneSet {
			f.restoreRun(t, "apply-both", []configrestore.Action{second, first})
		} else {
			f.restoreRun(t, "apply-both", []configrestore.Action{second}, []configrestore.Action{first})
		}
		readOnly(t, filepath.Dir(stays))
		_, envErr = RunRevert(RevertFlags{})
		wantRefusal(t, envErr, "changed back: "+target+".", "Check that Endstate can read and write "+stays)
		f.wantFile(t, target, "before")
		f.wantFile(t, stays, "after")
		if _, envErr = RunRevert(RevertFlags{}); envErr == nil || strings.Contains(envErr.Message, "changed back") {
			t.Errorf("one config set %v: a second try says again what the first changed back: %+v", oneSet, envErr)
		}
	}
}

// A restore of files without config sets has a journal of its own. A revert of it that
// fails names what it changed back, and a second try does not name that again.
func TestAFailedRevertOfFilesNamesThemOnce(t *testing.T) {
	withEditorHost(t, func(string, string, *fakeBrewDriver) {
		f := newPendingRevertFixture(t)
		stays, back := filepath.Join(f.repoRoot, "held", "other.json"), filepath.Join(f.repoRoot, "settings.json")
		putFile(t, stays, "before")
		putFile(t, back, "before")
		entry := func(target string) string {
			return `{"type":"copy","backup":true,"source":"` + filepath.ToSlash(f.file(t, "payload", "after")) + `","target":"` + filepath.ToSlash(target) + `"}`
		}
		if _, envErr := RunRestore(RestoreFlags{EnableRestore: true, Manifest: writeTempManifest(t, `{"version":1,"name":"files","restore":[`+entry(stays)+`,`+entry(back)+`]}`)}); envErr != nil {
			t.Fatal(envErr)
		}
		f.wantFile(t, back, "after")
		allow := readOnly(t, filepath.Dir(stays))
		_, envErr := RunRevert(RevertFlags{})
		if envErr == nil {
			t.Fatal("the revert wrote in a read-only folder")
		}
		wantNamed(t, "revert", envErr.Message, "changed back: "+back+".")
		f.wantFile(t, back, "before")
		f.wantFile(t, stays, "after")
		if _, envErr = RunRevert(RevertFlags{}); envErr == nil || strings.Contains(envErr.Message, "changed back") {
			t.Errorf("a second try says again what the first changed back: %+v", envErr)
		}
		allow()
		if _, envErr = RunRevert(RevertFlags{}); envErr != nil {
			t.Fatal(envErr)
		}
		f.wantFile(t, stays, "before")
	})
}

// An interrupted restore with a desktop setting waits, and does not stop a revert. The
// revert lists what the recovery changed back, and as pending only what stays.
func TestAPartOfAMixedRecoveryIsListedOnce(t *testing.T) {
	f := newPendingRevertFixture(t)
	if err := os.MkdirAll(filepath.Join(f.repoRoot, "held"), 0o700); err != nil {
		t.Fatal(err)
	}
	first, back := f.copyAction(t, "settings.json")
	second, stays := f.copyAction(t, filepath.Join("held", "other.json"))
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{first, second, f.desktopAction(false)})
	f.interrupt(t)
	allow := readOnly(t, filepath.Dir(stays))
	status := map[string]string{}
	for _, item := range revertData(t, RevertFlags{}).Results {
		status[item.TargetPath] += item.Status
	}
	want := map[string]string{back: "reverted", f.desktopTarget.Identity(): "reverted", stays: "pending"}
	if !maps.Equal(status, want) {
		t.Fatalf("results = %v, want %v", status, want)
	}
	allow()
	if data := revertData(t, RevertFlags{}); data.Outcome != "complete" || data.RevertCount != 1 {
		t.Fatalf("rerun = %+v", data)
	}
	f.wantFile(t, stays, "before")
}

// A restore that cannot write its journal has written its files, so its answer lists them.
func TestARestoreWithoutItsJournalListsWhatItWrote(t *testing.T) {
	withEditorHost(t, func(string, string, *fakeBrewDriver) {
		f := newPendingRevertFixture(t)
		putFile(t, filepath.Join(f.repoRoot, "logs"), "no folder")
		target := filepath.Join(f.repoRoot, "restored")
		raw, envErr := RunRestore(RestoreFlags{EnableRestore: true, Manifest: writeTempManifest(t,
			`{"version":1,"name":"files","restore":[{"type":"copy","source":"`+filepath.ToSlash(f.file(t, "payload", "x"))+`","target":"`+filepath.ToSlash(target)+`"}]}`)})
		if envErr == nil {
			t.Fatal("the restore finished without its journal")
		}
		f.wantFile(t, target, "x")
		if data, _ := raw.(*RestoreData); data == nil || len(data.Results) != 1 || data.Results[0].Status != "restored" {
			t.Fatalf("%+v beside %+v", raw, envErr)
		}
	})
}

// An apply that cannot record its packages has installed them, so its answer lists them.
func TestAnApplyWithoutItsHistoryListsWhatItInstalled(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	manifest := writeTempManifest(t, replaceGOOS(`{"version":1,"name":"brew","apps":[{"id":"hello","driver":"brew","refs":{"darwin":"hello"}}]}`))
	putFile(t, provision.Dir(), "no folder")
	brew := &fakeBrewDriver{installed: map[string]bool{}}
	withBootstrapAvail(map[bootstrap.Backend]bool{bootstrap.BackendNix: false, bootstrap.BackendBrew: true}, func() {
		withRealizerAndBrew(&fakeRealizer{}, func() (driver.Driver, error) { return brew, nil }, func() {
			raw, envErr := RunApply(ApplyFlags{Manifest: manifest, BootstrapBackends: true})
			if envErr == nil || !brew.installed["hello"] {
				t.Fatalf("apply = %+v, installed %v", envErr, brew.installed)
			}
			if result, _ := raw.(*ApplyResult); result == nil || !hasAction(result.Actions, "hello", "brew", "installed") {
				t.Fatalf("%+v beside %+v", raw, envErr)
			}
		})
	})
}

// Home Manager runs after the recovery and the config sets. When its activation fails,
// the error names what the recovery changed back, and the result what the run restored.
func TestAFailedActivationNamesWhatTheRunChanged(t *testing.T) {
	withBothKinds(t, func(h bothKinds) {
		copied, target := h.copyAction(t, "settings.json")
		h.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
		h.interrupt(t)
		content, err := os.ReadFile(h.manifest)
		if err != nil {
			t.Fatal(err)
		}
		fields := map[string]any{}
		if err := json.Unmarshal(content, &fields); err != nil {
			t.Fatal(err)
		}
		fields["homeManager"] = map[string]any{"flake": "path:/fixture#profile"}
		if content, err = json.Marshal(fields); err != nil {
			t.Fatal(err)
		}
		putFile(t, h.manifest, string(content))
		withRealizerOnly(&fakeRealizer{currentSet: setOf(1), homeErr: errors.New("the activation script failed")}, func() {
			raw, envErr := RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, NoBootstrap: true})
			if envErr == nil || envErr.Code != envelope.ErrInstallFailed {
				t.Fatalf("apply = %+v", envErr)
			}
			wantNamed(t, "apply", envErr.Message, "configuration activation failed", "changed back: "+target+".")
			h.wantFile(t, target, "before")
			result, ok := raw.(*ApplyResult)
			if !ok || result == nil || result.ConfigResultFields == nil || len(result.RestoreItems) != 1 || h.shown() != "false" {
				t.Fatalf("the result does not name the restored setting %s: %+v", h.shown(), raw)
			}
		})
	})
}

// withHome adds a Home Manager profile to the manifest and lets the fake backend activate it.
func (h *interruptedPreferences) withHome(t *testing.T, body func()) {
	t.Helper()
	data, err := os.ReadFile(h.manifest)
	if err != nil {
		t.Fatal(err)
	}
	h.manifest = writeTempManifest(t, strings.Replace(string(data), `"apps":[`, `"homeManager":{"flake":"path:/fixture#profile"},"apps":[`, 1))
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1), homeGenNum: 3}, body)
}

// The Home Manager generation of a run holds no package. When all packages of the run
// stay with a held preference, the undo still gives the others back and names the rest.
func TestAHeldPreferenceBesideHomeManagerStopsNoOther(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		h.withHome(t, func() {
			run := h.apply(t, false).StateRunID
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
			preview, envErr := h.undo(run, true)
			if envErr != nil || len(preview.RemovedRefs) != 0 {
				t.Fatalf("preview = %+v, %+v", preview, envErr)
			}
			result, envErr := h.undo(run, false)
			if envErr == nil || envErr.Code != envelope.ErrRollbackFailed || result == nil {
				t.Fatalf("rollback = %+v, %+v", result, envErr)
			}
			wantNamed(t, "rollback", envErr.Message, "wrap of Example Editor is not undone.", "Endstate does not remove "+editorRef+".")
			h.wantFile(t, h.ruler, rulerBefore)
			h.wantApps(t, "rollback", editorRef)
			h.desktop.allow()
			if _, envErr := h.undo(run, false); envErr != nil {
				t.Fatalf("second rollback: %+v", envErr)
			}
			h.wantFile(t, h.wrap, wrapUnwritten)
			h.wantApps(t, "second rollback")
		})
	})
}

// Two apps of a manifest can name one package. It stays when either of them has a held
// preference, whatever their order.
func TestAPackageOfTwoAppsStaysWithAHeldPreferenceOfEither(t *testing.T) {
	for _, first := range []bool{true, false} {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			data, err := os.ReadFile(h.manifest)
			if err != nil {
				t.Fatal(err)
			}
			alias := `{"id":"alias","driver":"flatpak","refs":{"linux":"` + editorRef + `"}}`
			if first {
				h.manifest = writeTempManifest(t, strings.Replace(string(data), `"apps":[`, `"apps":[`+alias+`,`, 1))
			} else {
				h.manifest = writeTempManifest(t, strings.Replace(string(data), `}],`, `},`+alias+`],`, 1))
			}
			run := h.apply(t, false).StateRunID
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
			_, envErr := h.undo(run, false)
			if envErr == nil {
				t.Fatal("the rollback finished over a held preference")
			}
			wantNamed(t, "rollback", envErr.Message, "Endstate does not remove "+editorRef+".")
			h.wantApps(t, "rollback", editorRef)
		})
	}
}

// A rollback in which packages fail too still says which preferences wait and what to
// do, and lists no package as removed that is still there.
func TestAFailedUninstallHidesNoHeldPreference(t *testing.T) {
	const otherRef = "org.example.Other"
	for name, stays := range map[string][]string{
		"every package": {editorRef, otherRef, viewerRef},
		"one package":   {editorRef, viewerRef},
	} {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			h.withViewer(t)
			data, err := os.ReadFile(h.manifest)
			if err != nil {
				t.Fatal(err)
			}
			h.manifest = writeTempManifest(t, strings.Replace(string(data), `"apps":[`, `"apps":[{"id":"other","driver":"flatpak","refs":{"linux":"`+otherRef+`"}},`, 1))
			run := h.apply(t, false).StateRunID
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
			h.flatpak.uninstallResults = map[string]*driver.UninstallResult{}
			for _, ref := range stays {
				h.flatpak.uninstallResults[ref] = &driver.UninstallResult{Status: driver.StatusFailed}
			}
			result, envErr := h.undo(run, false)
			if envErr == nil || result == nil || !result.Partial {
				t.Fatalf("%s: rollback = %+v, %+v", name, result, envErr)
			}
			wantNamed(t, name, envErr.Message, "wrap of Example Editor is not undone.", "un the command again.", "Endstate does not remove "+editorRef+".")
			wantNamed(t, name, string(mustJSON(t, envErr))+string(mustJSON(t, result.FailedRefs)), viewerRef)
			var gone []string
			if len(stays) == 2 {
				gone = []string{otherRef}
			}
			if !slices.Equal(result.RemovedRefs, gone) || len(result.RemovedPackages) != len(gone) {
				t.Errorf("%s: the result lists %v and %+v as removed", name, result.RemovedRefs, result.RemovedPackages)
			}
			h.wantApps(t, name, stays...)
			h.wantFile(t, h.ruler, rulerBefore)
		})
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A preference whose file refuses the write stops no other one. The error names it with
// its file and a step. No package goes, and none is listed as gone.
func TestAPreferenceThatCannotBeWrittenBackStopsNoOther(t *testing.T) {
	for _, refused := range []string{"wrap", "ruler"} {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			h.ruler = filepath.Join(h.home, ".config", "ruler", "ruler.json")
			putFile(t, h.ruler, rulerBefore)
			editors := loadPlacementCatalogFn
			loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
				catalog, err := editors(root)
				catalog["apps.editor"].PortableSettings["ruler"].Targets["linux"] = modules.SettingTarget{File: ".config/ruler/ruler.json", Format: "jsonc", Key: "ruler"}
				return catalog, err
			}
			run := h.apply(t, false).StateRunID
			stays, back := h.wrap, h.ruler
			if refused == "ruler" {
				stays, back = back, stays
			}
			written, before := map[string]string{h.wrap: wrapWritten, h.ruler: rulerWritten}, map[string]string{h.wrap: wrapUnwritten, h.ruler: rulerBefore}
			allow := readOnly(t, filepath.Dir(stays))
			result, envErr := h.undo(run, false)
			allow()
			if envErr == nil || result == nil || len(result.RemovedRefs) != 0 || len(result.RemovedPackages) != 0 {
				t.Fatalf("%s: rollback = %+v, %+v", refused, result, envErr)
			}
			wantNamed(t, refused, envErr.Message, refused+" of Example Editor", stays, "undo again")
			h.wantFile(t, stays, written[stays])
			h.wantFile(t, back, before[back])
			h.wantApps(t, refused, editorRef)
			if _, envErr := h.undo(run, false); envErr != nil {
				t.Fatalf("%s: the undo that finishes: %+v", refused, envErr)
			}
			h.wantFile(t, stays, before[stays])
			h.wantFile(t, back, before[back])
			h.wantApps(t, "the undo that finishes")
		})
	}
}

// When the list of undone preferences cannot be saved, the error names its file and the
// result lists no package as gone.
func TestAnUndoThatCannotBeRecordedNamesTheFile(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		run := h.apply(t, false).StateRunID
		backup, err := settingsBackup(run, false)
		if err != nil {
			t.Fatal(err)
		}
		allow := readOnly(t, filepath.Dir(backup))
		result, envErr := h.undo(run, false)
		allow()
		if envErr == nil || result == nil || len(result.RemovedRefs) != 0 {
			t.Fatalf("rollback = %+v, %+v", result, envErr)
		}
		wantNamed(t, "rollback", envErr.Message, undonePath(backup), "undo again")
		if _, envErr := h.undo(run, false); envErr != nil {
			t.Fatalf("the undo that finishes: %+v", envErr)
		}
		h.wantFile(t, h.wrap, wrapUnwritten)
		h.wantFile(t, h.ruler, rulerBefore)
		h.wantApps(t, "the undo that finishes")
	})
}

// Every error return of a live rollback of a run with preferences lists what the run
// really took away, in both package fields, and in settings what really went back. It names
// a new version of the package profile only when there is one. A refusal before the first
// change has no lists.
func TestAFailedRollbackListsOnlyWhatItDid(t *testing.T) {
	const otherRef, nixRef = "org.example.Other", "nixpkgs#tool"
	stays := func(h interruptedPreferences, refs ...string) {
		h.flatpak.uninstallResults = map[string]*driver.UninstallResult{}
		for _, ref := range refs {
			h.flatpak.uninstallResults[ref] = &driver.UninstallResult{Status: driver.StatusFailed}
		}
	}
	// nix adds a generation of the package profile to the run.
	nix := func(t *testing.T, run, previous string) {
		t.Helper()
		if err := provision.Write(&provision.Generation{Backend: "nix", RunID: run, Native: "1", PreviousNative: previous,
			Items: []provision.ProvItem{{ID: "tool", Ref: nixRef, Status: "installed"}}, AddedRefs: []string{nixRef}}); err != nil {
			t.Fatal(err)
		}
	}
	backup := func(t *testing.T, run string) string {
		t.Helper()
		path, err := settingsBackup(run, false)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, test := range map[string]struct {
		flags   func(*RollbackFlags)
		arrange func(t *testing.T, h interruptedPreferences, r *fakeRealizer, run string)
		says    string
		refused bool // before the first change
		removed []string
		failed  []string
	}{
		"no restore flag": {flags: func(flags *RollbackFlags) { flags.EnableRestore = false }, says: "--enable-restore", refused: true},
		"no confirmation": {flags: func(flags *RollbackFlags) { flags.Confirm = false }, says: "--confirm", refused: true},
		"changed backup": {arrange: func(t *testing.T, _ interruptedPreferences, _ *fakeRealizer, run string) {
			putFile(t, backup(t, run), "[]")
		}, says: "Cannot verify the settings backup.", refused: true},
		"changed list of undone preferences": {arrange: func(t *testing.T, _ interruptedPreferences, _ *fakeRealizer, run string) {
			putFile(t, undonePath(backup(t, run)), "{")
		}, says: "Cannot read which preferences", refused: true},
		"no catalogue": {arrange: func(*testing.T, interruptedPreferences, *fakeRealizer, string) {
			loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return nil, nil }
		}, says: "Cannot load the app catalogue", refused: true},
		"changed package profile": {arrange: func(t *testing.T, h interruptedPreferences, r *fakeRealizer, run string) {
			nix(t, run, "0")
			r.currentSet = setOf(7)
		}, says: "The managed profile changed after this run.", refused: true},
		"preference that cannot be written": {arrange: func(t *testing.T, h interruptedPreferences, _ *fakeRealizer, run string) {
			nix(t, run, "")
			readOnly(t, filepath.Dir(h.wrap))
		}, says: "Cannot undo wrap of Example Editor in "},
		"list that cannot be written": {arrange: func(t *testing.T, h interruptedPreferences, _ *fakeRealizer, run string) {
			readOnly(t, filepath.Dir(backup(t, run)))
		}, says: "Cannot record in "},
		"every uninstall refused": {arrange: func(_ *testing.T, h interruptedPreferences, _ *fakeRealizer, _ string) {
			stays(h, otherRef, viewerRef, editorRef)
		}, says: "no packages could be uninstalled", failed: []string{editorRef, otherRef, viewerRef}},
		"one uninstall refused": {arrange: func(_ *testing.T, h interruptedPreferences, _ *fakeRealizer, _ string) {
			stays(h, otherRef)
		}, says: "Some packages could not be removed: " + otherRef + ". Close these apps and what uses them, or uninstall them yourself, then undo again.", removed: []string{editorRef, viewerRef}, failed: []string{otherRef}},
		"no uninstaller": {arrange: func(_ *testing.T, h interruptedPreferences, _ *fakeRealizer, _ string) {
			h.flatpak.uninstallErr = errors.New("the uninstaller is not there")
		}, says: "no packages could be uninstalled", failed: []string{editorRef, otherRef, viewerRef}},
		"package profile that does not go back": {arrange: func(t *testing.T, _ interruptedPreferences, r *fakeRealizer, run string) {
			nix(t, run, "")
			r.rollbackErr = errors.New("the profile is locked")
		}, says: "ollback"},
		"package profile back, every uninstall refused": {arrange: func(t *testing.T, h interruptedPreferences, _ *fakeRealizer, run string) {
			nix(t, run, "")
			stays(h, otherRef, viewerRef, editorRef)
		}, says: "Some packages could not be removed: ", removed: []string{nixRef}, failed: []string{editorRef, otherRef, viewerRef}},
		"held preference": {arrange: func(t *testing.T, h interruptedPreferences, _ *fakeRealizer, _ string) {
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
		}, says: "wrap of Example Editor is not undone.", removed: []string{otherRef, viewerRef}},
		"held preference and package profile": {arrange: func(t *testing.T, h interruptedPreferences, r *fakeRealizer, run string) {
			nix(t, run, "")
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
			r.rollbackErr = errors.New("the profile is locked")
		}, says: "wrap of Example Editor is not undone."},
		"held preference, every uninstall refused": {arrange: func(t *testing.T, h interruptedPreferences, _ *fakeRealizer, _ string) {
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
			stays(h, otherRef, viewerRef)
		}, says: "Endstate does not remove " + editorRef + ".", failed: []string{otherRef, viewerRef}},
		"running app": {arrange: func(t *testing.T, _ interruptedPreferences, _ *fakeRealizer, _ string) {
			editors, processes := loadPlacementCatalogFn, settingProcesses
			t.Cleanup(func() { settingProcesses = processes })
			settingProcesses = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return []string{"editor"}, nil })
			loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
				catalog, err := editors(root)
				editor := catalog["apps.editor"]
				editor.PortableSettingsRequireAppClosed = true
				variant := editor.Platforms["linux"]
				variant.Matches.Exe = []string{"editor"}
				editor.Platforms["linux"] = variant
				return catalog, err
			}
		}, says: "Example Editor is running. Its preferences are not undone while it runs. Close it, then undo again. Until then, Endstate removes no apps of this run."},
		"preference file that cannot be read": {arrange: func(t *testing.T, h interruptedPreferences, _ *fakeRealizer, _ string) {
			putFile(t, h.wrap, "{")
		}, says: "Cannot read wrap of Example Editor", removed: []string{editorRef, otherRef, viewerRef}},
		"history that cannot be written": {arrange: func(t *testing.T, _ interruptedPreferences, _ *fakeRealizer, _ string) {
			readOnly(t, provision.Dir())
		}, says: "Endstate cannot record this undo in ", removed: []string{editorRef, otherRef, viewerRef}},
	} {
		t.Run(name, func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				h.withViewer(t)
				data, err := os.ReadFile(h.manifest)
				if err != nil {
					t.Fatal(err)
				}
				h.manifest = writeTempManifest(t, strings.Replace(string(data), `"apps":[`, `"apps":[{"id":"other","driver":"flatpak","refs":{"linux":"`+otherRef+`"}},`, 1))
				run := h.apply(t, false).StateRunID
				profile := capableRealizer(setOf(1, "tool")).goesTo(setOf(2))
				if test.arrange != nil {
					test.arrange(t, h, profile, run)
				}
				flags := RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}
				if test.flags != nil {
					test.flags(&flags)
				}
				before := maps.Clone(h.flatpak.installed)
				var raw interface{}
				var envErr *envelope.Error
				withRealizerOnly(profile, func() { raw, envErr = RunRollback(flags) })
				if envErr == nil {
					t.Fatalf("the rollback finished: %+v", raw)
				}
				wantNamed(t, name, envErr.Message, test.says)

				gone := []string{}
				for ref := range before {
					if !h.flatpak.installed[ref] {
						gone = append(gone, ref)
					}
				}
				switched := profile.rollbackCalls > 0 && profile.rollbackErr == nil
				if switched {
					gone = append(gone, nixRef)
				}
				if !sameSet(gone, test.removed) {
					t.Fatalf("the rollback removed %v, want %v", gone, test.removed)
				}
				files := map[string]bool{}
				for id, file := range map[string]string{"wrap": h.wrap, "ruler": h.ruler} {
					data, err := os.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					files[id] = string(data) == map[string]string{"wrap": wrapUnwritten, "ruler": rulerBefore}[id]
				}
				if test.refused {
					if raw != nil || files["wrap"] || files["ruler"] || len(h.flatpak.uninstallCalls) != 0 {
						t.Errorf("a refusal answered %+v; files changed back: %v", raw, files)
					}
					return
				}
				result, _ := raw.(*RollbackResult)
				if result == nil || result.DryRun || !result.Partial {
					t.Fatalf("result = %+v", raw)
				}
				listed := []string{}
				for _, pkg := range result.RemovedPackages {
					listed = append(listed, pkg.Ref)
				}
				if !sameSet(result.RemovedRefs, gone) || !sameSet(listed, gone) || !sameSet(result.FailedRefs, test.failed) {
					t.Errorf("removedRefs %v, removedPackages %v, failedRefs %v; removed %v, failed %v", result.RemovedRefs, listed, result.FailedRefs, gone, test.failed)
				}
				if (result.ToNative != "") != switched {
					t.Errorf("toNative = %q, and the package profile went back: %t", result.ToNative, switched)
				}
				if len(result.Settings) != 2 {
					t.Fatalf("settings = %+v", result.Settings)
				}
				for _, s := range result.Settings {
					if s.Status == "planned" || (s.Status == "reverted") != files[s.ID] {
						t.Errorf("%s is %s %s, and its file went back: %t", s.ID, s.Status, s.Reason, files[s.ID])
					}
				}
			})
		})
	}
}

// vanishingUninstaller works for its first package only.
type vanishingUninstaller struct{ *fakeUninstaller }

func (f vanishingUninstaller) Uninstall(ref string) (*driver.UninstallResult, error) {
	result, err := f.fakeUninstaller.Uninstall(ref)
	f.uerr = errors.New("Homebrew is not there")
	return result, err
}

// A rollback without preferences lists what went too, when it fails and when it stops
// part way. The history records what went, so that a later rollback does not try it again.
func TestAFailedPackageRollbackListsWhatWent(t *testing.T) {
	check := func(t *testing.T, raw interface{}, removed, failed []string) {
		t.Helper()
		result, _ := raw.(*RollbackResult)
		if result == nil || result.DryRun || !result.Partial {
			t.Fatalf("result = %+v", raw)
		}
		listed := []string{}
		for _, pkg := range result.RemovedPackages {
			listed = append(listed, pkg.Ref)
		}
		if result.Backend == "brew" {
			listed = result.RemovedRefs // the package driver path has no removedPackages
		}
		if !sameSet(result.RemovedRefs, removed) || !sameSet(listed, removed) || !sameSet(result.FailedRefs, failed) {
			t.Errorf("removedRefs %v, removedPackages %v, failedRefs %v; want %v and %v", result.RemovedRefs, listed, result.FailedRefs, removed, failed)
		}
		if history, err := provision.List(); err != nil || history[0].Rollback != (len(removed) > 0) {
			t.Errorf("newest generation = %+v, %v", history[0], err)
		}
	}
	t.Run("every uninstall refused", func(t *testing.T) {
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		seedBrewGen(t, "A")
		seedBrewGen(t, "B", "C")
		refused := &driver.UninstallResult{Status: driver.StatusFailed}
		apps := &fakeUninstaller{results: map[string]*driver.UninstallResult{"B": refused, "C": refused}}
		withRollbackDrivers(t, apps, map[string]driver.Driver{"brew": apps}, func() {
			raw, envErr := RunRollback(RollbackFlags{To: "1", Confirm: true})
			if envErr == nil || envErr.Code != envelope.ErrRollbackFailed {
				t.Fatalf("error = %+v", envErr)
			}
			check(t, raw, nil, []string{"B", "C"})
		})
	})
	t.Run("Homebrew gone after the first package", func(t *testing.T) {
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		seedBrewGen(t, "A")
		seedBrewGen(t, "B", "C")
		homebrew := &fakeUninstaller{}
		withRollbackDrivers(t, homebrew, map[string]driver.Driver{"brew": vanishingUninstaller{homebrew}}, func() {
			raw, envErr := RunRollback(RollbackFlags{To: "1", Confirm: true})
			if envErr != nil || len(homebrew.calls) != 2 {
				t.Fatalf("error = %+v after %v", envErr, homebrew.calls)
			}
			check(t, raw, homebrew.calls[:1], homebrew.calls[1:])
		})
	})
	homeFails := func(t *testing.T, body func(backend *fakeRealizer)) {
		t.Helper()
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7})
		if err := provision.Write(&provision.Generation{Backend: "nix", Native: "5", PreviousNative: "4", AddedRefs: []string{"nixpkgs#rg"},
			Items: []provision.ProvItem{{ID: "rg", Ref: "nixpkgs#rg", Status: "installed"}}}); err != nil {
			t.Fatal(err)
		}
		backend := capableRealizer(setOf(5, "jq", "rg")).goesTo(setOf(4, "jq"))
		backend.homeRollbackErr = &realizer.Error{Code: envelope.ErrRollbackFailed, Stage: "rollback", Raw: "refused"}
		withFakeRealizer(backend, func() { body(backend) })
	}
	t.Run("Home Manager fails after the packages", func(t *testing.T) {
		homeFails(t, func(backend *fakeRealizer) {
			raw, envErr := RunRollback(RollbackFlags{To: "1", EnableRestore: true, Confirm: true})
			if envErr == nil || backend.rollbackCalls != 1 {
				t.Fatalf("error = %+v after %d rollbacks", envErr, backend.rollbackCalls)
			}
			wantNamed(t, "rollback", envErr.Message, "Before that, this command switched the package profile. If you can fix the cause, run the same rollback again to finish it.")
			check(t, raw, []string{"nixpkgs#rg"}, nil)
		})
	})
	t.Run("Home Manager and the history fail after the packages", func(t *testing.T) {
		homeFails(t, func(*fakeRealizer) {
			readOnly(t, provision.Dir())
			_, envErr := RunRollback(RollbackFlags{To: "1", EnableRestore: true, Confirm: true})
			wantRefusal(t, envErr, "configuration rollback failed", "this command switched the package profile.", "provenance could not be saved. If you can fix the cause, run the same rollback again to finish it.")
		})
	})
}
