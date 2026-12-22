// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

func rollbackHome(t *testing.T, flags RollbackFlags) (*RollbackResult, *envelope.Error, *fakeRealizer) {
	t.Helper()
	fr := capableRealizer(setOf(4, "jq"))
	fr.homeRollbackGen = 12
	flags.To, flags.Confirm = "1", true
	var result *RollbackResult
	var envErr *envelope.Error
	withFakeRealizer(fr, func() {
		var raw interface{}
		raw, envErr = RunRollback(flags)
		result, _ = raw.(*RollbackResult)
	})
	return result, envErr, fr
}

func wantHeldRollback(t *testing.T, envErr *envelope.Error, fr *fakeRealizer, causes ...string) {
	t.Helper()
	if envErr == nil || envErr.Code != envelope.ErrRestoreFailed {
		t.Fatalf("rollback over a held setting: %+v", envErr)
	}
	if detail, _ := envErr.Detail.(map[string]string); detail["reason"] != planner.ReasonRecoveryRequired.String() {
		t.Fatalf("detail = %+v", envErr.Detail)
	}
	for _, cause := range causes {
		if !strings.Contains(envErr.Message+strFromRemediation(envErr), cause) {
			t.Errorf("rollback does not say %q: %+v", cause, envErr)
		}
	}
	if fr.rollbackCalls != 0 || fr.homeRollbackCalls != 0 {
		t.Fatalf("a refused rollback changed something: packages %d, home %d", fr.rollbackCalls, fr.homeRollbackCalls)
	}
}

// A recorded Home Manager generation follows the rule of every apply lane: it does not
// write over an interrupted restore that cannot be undone yet.
func TestRollbackActivatesNoHomeOverAnInterruptedRestore(t *testing.T) {
	for name, test := range map[string]struct {
		output func(*testing.T, string) string
		held   bool
	}{
		"same file":        {func(t *testing.T, store string) string { return builtActivation(t, store, ".config/kwinrc") }, true},
		"no known content": {func(*testing.T, string) string { return "" }, true},
		"other files":      {func(t *testing.T, store string) string { return builtActivation(t, store, ".bashrc") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			k := newInterruptedKDE(t)
			seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: test.output(t, useFakeHomeStore(t))})
			k.plasma.WriteSystem("kwinrc", "[Windows][$i]\n")
			for _, dryRun := range []bool{true, false} {
				_, envErr, fr := rollbackHome(t, RollbackFlags{EnableRestore: true, DryRun: dryRun})
				if got := k.plasma.Content("kwinrc"); got != kdeUserFile("false") {
					t.Fatalf("dry run %v: rollback changed the held setting: %q", dryRun, got)
				}
				if test.held {
					wantHeldRollback(t, envErr, fr, "KDE Plasma cannot undo this setting now", "Remove the lock.", "without --enable-restore")
				} else if envErr != nil {
					t.Fatalf("dry run %v: %+v", dryRun, envErr)
				}
			}
			if !test.held {
				return
			}
			if _, envErr, fr := rollbackHome(t, RollbackFlags{}); envErr != nil || fr.rollbackCalls != 1 {
				t.Fatalf("a rollback of packages alone: %+v after %d calls", envErr, fr.rollbackCalls)
			}
			// Without the lock the rollback undoes the interrupted restore first.
			k.plasma.WriteSystem("kwinrc", "")
			seedNixHomeGen(t, nil)
			if _, envErr, fr := rollbackHome(t, RollbackFlags{EnableRestore: true}); envErr != nil || fr.homeRollbackCalls != 1 {
				t.Fatalf("rollback after the lock: %+v after %d activations", envErr, fr.homeRollbackCalls)
			}
			if got := k.plasma.Content("kwinrc"); got != kdeUserFile("true") {
				t.Fatalf("the rollback did not undo the interrupted restore first: %q", got)
			}
		})
	}
}

// History does not record the dconf keys of a generation. An activation script that
// calls dconf can write a held GNOME setting, so the rollback refuses it.
func TestRollbackActivatesNoHomeThatWritesDconfOverAHeldGnomeSetting(t *testing.T) {
	for name, held := range map[string]bool{"run dconf load / < settings.ini\n": true, "run ln -s a b\n": false} {
		f := newPendingRevertFixture(t)
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		f.restoreRun(t, "apply-interrupted", []configrestore.Action{f.desktopAction(false)})
		f.interrupt(t)
		desktopRefusals()["locked"](f.desktop)
		output := builtActivation(t, useFakeHomeStore(t), ".bashrc")
		if err := os.WriteFile(filepath.Join(output, "activate"), []byte(name), 0o700); err != nil {
			t.Fatal(err)
		}
		seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: output})
		_, envErr, fr := rollbackHome(t, RollbackFlags{EnableRestore: true})
		if held {
			wantHeldRollback(t, envErr, fr, "GNOME cannot undo this setting now")
		} else if envErr != nil || fr.homeRollbackCalls != 1 {
			t.Fatalf("%q: %+v after %d activations", name, envErr, fr.homeRollbackCalls)
		}
	}
}

// An interrupted restore of files alone holds its files and no others. An edited file
// stops the rollback only when the build writes it, and the refusal names it.
func TestRollbackPassesAnEditedInterruptedRestoreOfOtherFiles(t *testing.T) {
	for leaf, held := range map[string]bool{"settings.json": true, ".bashrc": false} {
		f := newPendingRevertFixture(t)
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		t.Setenv("HOME", f.repoRoot)
		copied, target := f.copyAction(t, "settings.json")
		f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
		f.interrupt(t)
		f.file(t, "settings.json", "edited by the person")
		seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: builtActivation(t, useFakeHomeStore(t), leaf)})
		for _, dryRun := range []bool{true, false} {
			_, envErr, fr := rollbackHome(t, RollbackFlags{EnableRestore: true, DryRun: dryRun})
			if held {
				wantHeldRollback(t, envErr, fr, target+" changed after the restore.", "Change "+target+" back to the state the restore wrote", "without --enable-restore")
			} else if envErr != nil || !dryRun && fr.homeRollbackCalls != 1 {
				t.Fatalf("%s, dry run %v: %+v after %d activations", leaf, dryRun, envErr, fr.homeRollbackCalls)
			}
			f.wantFile(t, target, "edited by the person")
		}
	}
}
