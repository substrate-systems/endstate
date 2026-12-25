// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// A sentence states an act of this command, or a fact that it read after the act. The
// tests here put a command in the states in which a wider sentence would be false.

const (
	profileSwitched = "Before that, this command switched the package profile."
	sameRollback    = "If you can fix the cause, run the same rollback again to finish it."
	removesNoApps   = "Until then, Endstate removes no apps of this run."
	notesRef        = "org.example.Notes"
)

func wantUnsaid(t *testing.T, step, text string, unwanted ...string) {
	t.Helper()
	for _, phrase := range unwanted {
		if strings.Contains(text, phrase) {
			t.Errorf("%s: %q says %q", step, text, phrase)
		}
	}
}

// profileReads is a switch of the package profile as the reads around it show it.
type profileReads struct {
	before, after       realizer.Set
	beforeErr, afterErr error
	switched, retry     bool
}

func profileReadCases() map[string]profileReads {
	unread := errors.New("the profile cannot be read")
	return map[string]profileReads{
		"another generation is there":  {before: setOf(5, "jq", "rg"), after: setOf(4, "jq"), switched: true, retry: true},
		"no other generation is there": {before: setOf(5, "jq", "rg"), after: setOf(5, "jq", "rg"), retry: true},
		// The number that comes with a failed read is no fact.
		"no read before the switch": {before: realizer.Set{Generation: 5}, beforeErr: unread, after: setOf(4, "jq"), retry: true},
		"no read after the switch":  {before: setOf(5, "jq", "rg"), after: realizer.Set{Generation: 4}, afterErr: unread},
	}
}

// rollsBack runs a rollback of a run that installed rg, with a Home Manager generation in
// its target.
func (reads profileReads) rollsBack(t *testing.T, homeErr error, arrange func()) (*RollbackResult, *envelope.Error) {
	t.Helper()
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7})
	if err := provision.Write(&provision.Generation{Backend: "nix", Native: "5", PreviousNative: "4", AddedRefs: []string{"nixpkgs#rg"},
		Items: []provision.ProvItem{{ID: "search", Ref: "nixpkgs#rg", Status: "installed"}}}); err != nil {
		t.Fatal(err)
	}
	if arrange != nil {
		arrange()
	}
	profile := capableRealizer(reads.before)
	profile.currentErr, profile.homeRollbackGen, profile.homeRollbackErr = reads.beforeErr, 12, homeErr
	profile.onRollback = func() { profile.currentSet, profile.currentErr = reads.after, reads.afterErr }
	var result *RollbackResult
	var envErr *envelope.Error
	withFakeRealizer(profile, func() {
		var raw interface{}
		raw, envErr = RunRollback(RollbackFlags{To: "1", EnableRestore: true, Confirm: true})
		result, _ = raw.(*RollbackResult)
	})
	if profile.rollbackCalls != 1 || result == nil {
		t.Fatalf("%d switches, result %+v, error %+v", profile.rollbackCalls, result, envErr)
	}
	return result, envErr
}

// wantRemoved checks that both lists of a rollback name these refs.
func wantRemoved(t *testing.T, result *RollbackResult, want ...string) {
	t.Helper()
	var listed []string
	for _, pkg := range result.RemovedPackages {
		listed = append(listed, pkg.Ref)
	}
	if !slices.Equal(result.RemovedRefs, want) || !slices.Equal(listed, want) {
		t.Errorf("removedRefs %v, removedPackages %+v, want %v", result.RemovedRefs, result.RemovedPackages, want)
	}
}

// The error of a rollback says that it switched the package profile only when it read two
// generations. The lists name what the history has, whatever the reads show.
func TestARollbackSaysThatItSwitchedTheProfileOnlyWhenItReadIt(t *testing.T) {
	refused := &realizer.Error{Code: envelope.ErrRollbackFailed, Stage: "rollback", Raw: "refused"}
	for name, reads := range profileReadCases() {
		t.Run(name, func(t *testing.T) {
			t.Run("Home Manager fails", func(t *testing.T) {
				result, envErr := reads.rollsBack(t, refused, nil)
				if envErr == nil {
					t.Fatalf("the rollback finished: %+v", result)
				}
				reads.wantMessage(t, envErr, "")
				wantRemoved(t, result, "nixpkgs#rg")
			})
			t.Run("Home Manager and the history fail", func(t *testing.T) {
				result, envErr := reads.rollsBack(t, refused, func() { readOnly(t, provision.Dir()) })
				if envErr == nil {
					t.Fatalf("the rollback finished: %+v", result)
				}
				reads.wantMessage(t, envErr, "State committed, but provisioning provenance could not be saved.")
				wantRemoved(t, result, "nixpkgs#rg")
			})
			t.Run("everything works", func(t *testing.T) {
				result, envErr := reads.rollsBack(t, nil, nil)
				if envErr != nil {
					t.Fatal(envErr)
				}
				wantRemoved(t, result, "nixpkgs#rg")
			})
		})
	}
}

// wantMessage checks the end of the error, from the switch on. between stands before the
// step to take.
func (reads profileReads) wantMessage(t *testing.T, envErr *envelope.Error, between string) {
	t.Helper()
	var says []string
	if reads.switched {
		says = append(says, profileSwitched)
	}
	if between != "" {
		says = append(says, between)
	}
	if reads.retry {
		says = append(says, sameRollback)
	}
	if want := strings.Join(says, " "); !strings.HasSuffix(envErr.Message, want) {
		t.Errorf("the error is %q, want the end %q", envErr.Message, want)
	}
	for phrase, said := range map[string]bool{"Before that": reads.switched, "It removed": false, "same rollback": reads.retry} {
		if strings.Contains(envErr.Message, phrase) != said {
			t.Errorf("the error says %q: %t, want %t: %q", phrase, !said, said, envErr.Message)
		}
	}
}

// A captured profile pins its refs. After it was applied, the package profile holds an
// earlier package under the pinned ref, and a rollback still names that package.
func TestARollbackNamesAPackageThatALaterProfilePinned(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	const pinned = "github:NixOS/nixpkgs/0123456789abcdef0123456789abcdef01234567"
	for _, g := range []*provision.Generation{
		{Native: "1", AddedRefs: []string{"nixpkgs#fd"},
			Items: []provision.ProvItem{{ID: "find", Ref: "nixpkgs#fd", Status: "installed"}}},
		{Native: "2", PreviousNative: "1", AddedRefs: []string{"nixpkgs#ripgrep"},
			Items: []provision.ProvItem{{ID: "find", Ref: "nixpkgs#fd", Status: "present"}, {ID: "search", Ref: "nixpkgs#ripgrep", Status: "installed"}}},
		{Native: "3", PreviousNative: "2", AddedRefs: []string{pinned + "#jq"},
			Items: []provision.ProvItem{{ID: "find", Ref: pinned + "#fd", Status: "present"}, {ID: "search", Ref: pinned + "#ripgrep", Status: "present"},
				{ID: "json", Ref: pinned + "#jq", Status: "installed"}}},
	} {
		g.Backend = "nix"
		if err := provision.Write(g); err != nil {
			t.Fatal(err)
		}
	}
	holds := realizer.Set{Generation: 3, Elements: map[string]realizer.Element{}}
	for id, attr := range map[string]string{"find": "fd", "search": "ripgrep", "json": "jq"} {
		holds.Elements[attr] = realizer.Element{ID: id, Name: attr, AttrPath: attr, RequestedRef: pinned + "#" + attr}
	}
	withFakeRealizer(capableRealizer(holds).goesTo(setOf(1, "fd")), func() {
		for _, flags := range []RollbackFlags{{To: "1", DryRun: true}, {To: "1", Confirm: true}} {
			raw, envErr := RunRollback(flags)
			if envErr != nil {
				t.Fatalf("dry run %t: %+v", flags.DryRun, envErr)
			}
			wantRemoved(t, raw.(*RollbackResult), pinned+"#jq", "nixpkgs#ripgrep")
		}
	})
}

// editorRuns makes the editor an app that must be closed, and starts it.
func (h interruptedPreferences) editorRuns(t *testing.T) (closes func()) {
	t.Helper()
	editors, processes := loadPlacementCatalogFn, settingProcesses
	t.Cleanup(func() { settingProcesses = processes })
	running := []string{"editor"}
	settingProcesses = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return running, nil })
	loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
		catalog, err := editors(root)
		editor := catalog["apps.editor"]
		editor.PortableSettingsRequireAppClosed = true
		variant := editor.Platforms["linux"]
		variant.Matches.Exe = []string{"editor"}
		editor.Platforms["linux"] = variant
		return catalog, err
	}
	return func() { running = nil }
}

// undoneInPart applies the preferences with two apps and undoes the run while a restore
// holds wrap. That removes the viewer, and the run stays open.
func (h *interruptedPreferences) undoneInPart(t *testing.T) (run string) {
	t.Helper()
	h.withViewer(t)
	run = h.apply(t, false).StateRunID
	h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
	if _, envErr := h.undo(run, false); envErr == nil {
		t.Fatal("the undo finished beside an interrupted restore")
	}
	h.wantApps(t, "the first undo", editorRef)
	h.desktop.allow()
	return run
}

// An earlier undo may have removed one app of the run already, so an undo that waits or
// keeps something says what Endstate does with the apps, not which apps are there.
func TestAnUndoDoesNotSayThatEveryAppStays(t *testing.T) {
	const allApps = "all apps of this run stay"
	t.Run("a running app", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			run := h.undoneInPart(t)
			h.editorRuns(t)
			for _, dryRun := range []bool{true, false} {
				result, envErr := h.undo(run, dryRun)
				if result == nil || (envErr == nil) != dryRun {
					t.Fatalf("dry run %t: %+v, %+v", dryRun, result, envErr)
				}
				text := warningText(result.Warnings)
				wantNamed(t, "a running app", text, "then undo again. "+removesNoApps)
				wantUnsaid(t, "a running app", text, allApps)
				h.wantApps(t, "a running app", editorRef)
			}
		})
	})
	t.Run("a kept preference", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			run := h.undoneInPart(t)
			if data := revertData(t, RevertFlags{}); data.Outcome != "complete" {
				t.Fatalf("revert = %+v", data)
			}
			putFile(t, h.wrap, "{\"wrap\": \"soft\"}\n")
			for _, dryRun := range []bool{true, false} {
				result, envErr := h.undo(run, dryRun)
				if envErr != nil {
					t.Fatal(envErr)
				}
				var kept []string
				for _, warning := range result.Warnings {
					if warning.Code == "packages_kept" {
						kept = append(kept, warning.Message)
					}
				}
				want := []string{"Endstate removes no apps of this run, because a preference of this run is kept. Uninstall them yourself if you no longer need them."}
				if !slices.Equal(kept, want) {
					t.Errorf("dry run %t: %q, want %q", dryRun, kept, want)
				}
				h.wantApps(t, "a kept preference", editorRef)
			}
		})
	})
}

// withNotes adds an app that need not be closed, with a preference in the returned file.
func (h *interruptedPreferences) withNotes(t *testing.T) (file string) {
	t.Helper()
	load := loadPlacementCatalogFn
	loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
		catalog, err := load(root)
		catalog["apps.notes"] = &modules.Module{
			ID: "apps.notes", DisplayName: "Notes",
			Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Driver: "flatpak", Ref: notesRef}}},
			PortableSettings: map[string]modules.PortableSettingDef{
				"tabs": {Type: "boolean", Targets: map[string]modules.SettingTarget{"linux": {File: ".config/notes.json", Format: "jsonc", Key: "tabs"}}},
			},
		}
		return catalog, err
	}
	data, err := os.ReadFile(h.manifest)
	if err != nil {
		t.Fatal(err)
	}
	h.manifest = writeTempManifest(t, strings.NewReplacer(
		`"apps":[`, `"apps":[{"id":"notes","driver":"flatpak","refs":{"linux":"`+notesRef+`"}},`,
		`"settings":[`, `"settings":[{"appId":"notes","moduleId":"apps.notes","sourceOs":"linux","id":"tabs","value":true},`,
	).Replace(string(data)))
	file = filepath.Join(h.home, ".config", "notes.json")
	putFile(t, file, notesUnwritten)
	return file
}

// The sentence about the apps of the run belongs to an undo that would remove them once
// the running app is closed: not to a run without packages, and not to one whose apps a
// kept preference keeps for good.
func TestARunningAppHoldsBackOnlyAppsThatTheUndoWouldRemove(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(h interruptedPreferences)
		after  func(t *testing.T, notes string)
		says   bool
		codes  []string
	}{
		"apps of the run": {says: true, codes: []string{settingAppRunning}},
		"apps that were there before": {before: func(h interruptedPreferences) {
			h.flatpak.installed[editorRef], h.flatpak.installed[notesRef] = true, true
		}, codes: []string{settingAppRunning}},
		"another app keeps a preference": {after: func(t *testing.T, notes string) {
			putFile(t, notes, "{\"tabs\": \"left\"}\n")
		}, codes: []string{"packages_kept", settingAppRunning}},
	} {
		t.Run(name, func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				notes := h.withNotes(t)
				if tc.before != nil {
					tc.before(h)
				}
				run := h.apply(t, false).StateRunID
				if tc.after != nil {
					tc.after(t, notes)
				}
				h.editorRuns(t)
				for _, dryRun := range []bool{true, false} {
					result, envErr := h.undo(run, dryRun)
					if result == nil || (envErr == nil) != dryRun {
						t.Fatalf("dry run %t: %+v, %+v", dryRun, result, envErr)
					}
					var codes []string
					for _, warning := range result.Warnings {
						codes = append(codes, warning.Code)
						if warning.Code == settingAppRunning && strings.Contains(warning.Message, removesNoApps) != tc.says {
							t.Errorf("dry run %t: %q, and the sentence belongs to it: %t", dryRun, warning.Message, tc.says)
						}
					}
					if slices.Sort(codes); !slices.Equal(codes, slices.Sorted(slices.Values(tc.codes))) {
						t.Errorf("dry run %t: %v, want %v", dryRun, codes, tc.codes)
					}
					h.wantApps(t, name, editorRef, notesRef)
				}
			})
		})
	}
}

// A preference that a person changed is not undone, so a run whose undo cannot be recorded
// is not undone as a whole.
func TestAnUndoThatCannotBeRecordedDoesNotSayThatTheRunIsUndone(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		run := h.apply(t, false).StateRunID
		putFile(t, h.wrap, "{\"wrap\": \"soft\"}\n")
		readOnly(t, provision.Dir())
		result, envErr := h.undo(run, false)
		if envErr == nil || result == nil {
			t.Fatalf("undo = %+v, %+v", result, envErr)
		}
		h.wantFile(t, h.wrap, "{\"wrap\": \"soft\"}\n")
		wantNamed(t, "undo", envErr.Message, "Endstate cannot record this undo in "+provision.Dir()+": ")
		wantUnsaid(t, "undo", envErr.Message, "undid this run")
	})
}

// An interrupted restore can be undone in part, so its changes do not all stay.
func TestAnInterruptedRestoreThatWentBackInPartIsNotSaidToStay(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		copied, back := h.copyAction(t, "settings.json")
		h.restoreRun(t, "apply-interrupted", []configrestore.Action{h.desktopAction(true), copied})
		h.interrupt(t)
		h.desktop.write = errors.New("kwriteconfig6 failed with exit code 2")
		data := revertData(t, RevertFlags{})
		h.wantFile(t, back, "before")
		var reasons []string
		for _, item := range data.Results {
			if item.Status == "pending" {
				reasons = append(reasons, item.Reason)
			}
		}
		if len(reasons) != 1 || !strings.HasPrefix(reasons[0], "An earlier restore was interrupted. ") {
			t.Fatalf("pending: %q", reasons)
		}
		wantUnsaid(t, "revert", reasons[0], "stay")
	})
}

// The record of an interrupted restore can break after a part of it went back.
func TestAMovedRecordIsNotSaidToKeepTheChanges(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		h.restoreRun(t, "apply-interrupted", []configrestore.Action{
			{Kind: configrestore.ActionCopy, Strategy: "copy", Source: h.file(t, "held.json", wrapHeld), Target: h.wrap, SourceMode: 0o600, SnapshotRequired: true},
		})
		h.interrupt(t)
		putFile(t, h.wrap, wrapUnwritten) // what a recovery wrote before the record broke
		h.damage(t, "transaction.json")
		text := warningText(held(h.apply(t, false).Warnings))
		wantNamed(t, "apply", text, movedAway+" Then run the command again.")
		wantUnsaid(t, "apply", text, "changes stay")
	})
}

// A recovery comes before the older sets that the same revert undoes, so the error does
// not put them before it.
func TestAFailedRevertGivesItsChangesNoOrder(t *testing.T) {
	f := newPendingRevertFixture(t)
	folder := filepath.Join(f.repoRoot, "held")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	oldest, stays := f.copyAction(t, filepath.Join("held", "other.json"))
	older, back := f.copyAction(t, "older.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{oldest}, []configrestore.Action{older})
	copied, recovered := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
	f.interrupt(t)
	readOnly(t, folder)
	_, envErr := RunRevert(RevertFlags{})
	wantRefusal(t, envErr, "It changed back: "+recovered+". This command changed back: "+back+".")
	wantUnsaid(t, "revert", envErr.Message, "Before that")
	f.wantFile(t, stays, "after")
}

// Two interrupted restores can have written one file. The recovery names it once.
func TestARecoveryNamesAFileOnce(t *testing.T) {
	f := newPendingRevertFixture(t)
	first, target := f.copyAction(t, "settings.json")
	second := first
	second.Source = f.file(t, "settings.json.later", "later")
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{first}, []configrestore.Action{second})
	markers, err := filepath.Glob(filepath.Join(f.stateDir, "config-restore", "v1", "transactions", "*", "journal", "terminal-*.json"))
	if err != nil || len(markers) != 2 {
		t.Fatalf("terminal records = %q, %v", markers, err)
	}
	for _, marker := range markers {
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
	}
	for _, dryRun := range []bool{true, false} {
		notes := &commandNotes{}
		if _, release, err := recoverInterruptedRestores(notes, dryRun, "apply-next"); err != nil {
			t.Fatal(err)
		} else if release != nil {
			release()
		}
		if text := warningText(notes.warnings); strings.Count(text, target) != 1 {
			t.Errorf("dry run %t: %q does not name %s once", dryRun, text, target)
		}
	}
	f.wantFile(t, target, "before")
}

// An inline restore entry that waits for an interrupted restore is not restored, so the
// apply and its preview are partial until the recovery can finish.
func TestAnApplyWithAHeldInlineEntryIsPartial(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		h.manifest = writeTempManifest(t, `{"version":1,"name":"inline","restore":[{"type":"copy","source":"./wrap.json","target":"~/.config/editor/wrap.json"}]}`)
		putFile(t, filepath.Join(filepath.Dir(h.manifest), "wrap.json"), wrapWritten)
		h.hold(t, h.wrap, wrapHeld)
		for _, dryRun := range []bool{true, false} {
			result := h.apply(t, dryRun)
			if result.Outcome != "partial" || len(held(result.Warnings)) != 1 {
				t.Errorf("dry run %t: outcome %q, warnings %+v", dryRun, result.Outcome, result.Warnings)
			}
			h.wantFile(t, h.wrap, wrapHeld)
		}
		h.desktop.allow()
		for _, dryRun := range []bool{true, false} {
			if result := h.apply(t, dryRun); result.Outcome != map[bool]string{true: "preview", false: "complete"}[dryRun] || len(held(result.Warnings)) != 0 {
				t.Errorf("without a held entry, dry run %t: outcome %q, warnings %+v", dryRun, result.Outcome, result.Warnings)
			}
		}
		h.wantFile(t, h.wrap, wrapWritten)
	})
}
