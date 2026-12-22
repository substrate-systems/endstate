// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

func rollbackHome(t *testing.T, flags RollbackFlags, packages ...error) (*RollbackResult, *envelope.Error, *fakeRealizer) {
	t.Helper()
	fr := capableRealizer(setOf(4, "jq"))
	fr.homeRollbackGen, fr.rollbackErr = 12, errors.Join(packages...)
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

// An interrupted restore of files alone holds its files and no others. One that cannot be
// undone stops the rollback only when the build writes a file of it. A damaged record holds
// the files that it still names, and the record of a finished restore or a file that is no
// record holds nothing. Only an interrupted restore whose record names no file always
// stops the rollback, because nothing says which files are held.
func TestRollbackPassesAnInterruptedRestoreOfOtherFiles(t *testing.T) {
	const same, other = "held/settings.json", ".bashrc"
	for name, test := range map[string]struct {
		hold, leaf string
		refused    []string
		liveOnly   bool
	}{
		"edited, other file":           {hold: "edited", leaf: other},
		"edited, same file":            {hold: "edited", leaf: same, refused: []string{"settings.json changed after the restore.", "settings.json back to the state the restore wrote", "without --enable-restore"}},
		"read-only folder, other file": {hold: "read-only folder", leaf: other},
		"read-only folder, same file":  {hold: "read-only folder", leaf: same, refused: []string{"Check that Endstate can read and write ", "without --enable-restore"}, liveOnly: true},
		"damaged record, other file":   {hold: "damaged record", leaf: other},
		"damaged record, same file":    {hold: "damaged record", leaf: same, refused: []string{"Endstate cannot use its restore records in ", "put it back from a backup"}},
		"record without its files":     {hold: "record without its files", leaf: other, refused: []string{"so it does not know what an interrupted restore wrote.", "put it back from a backup", "move that folder to another place"}},
		"damaged finished record":      {hold: "damaged finished record", leaf: same},
		"stray file":                   {hold: "stray file", leaf: other},
	} {
		for _, dryRun := range []bool{true, false} {
			f := newPendingRevertFixture(t)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			t.Setenv("HOME", f.repoRoot)
			target, content := f.holdFile(t, test.hold)
			seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: builtActivation(t, useFakeHomeStore(t), test.leaf)})
			_, envErr, fr := rollbackHome(t, RollbackFlags{EnableRestore: true, DryRun: dryRun})
			if test.refused != nil && !(dryRun && test.liveOnly) {
				wantHeldRollback(t, envErr, fr, test.refused...)
				if strings.Contains(strFromRemediation(envErr), "--skip-pending") {
					t.Errorf("%s: a revert with --skip-pending stops at files alone too: %+v", name, envErr)
				}
			} else if envErr != nil || !dryRun && fr.homeRollbackCalls != 1 {
				t.Fatalf("%s, dry run %v: %+v after %d activations", name, dryRun, envErr, fr.homeRollbackCalls)
			}
			if test.hold == "stray file" && !dryRun {
				content = "before" // nothing stopped the recovery
			}
			f.wantFile(t, target, content)
		}
	}
}

// A rollback that stops after its recovery has no result to carry a warning, so the error
// names the setting that the recovery kept.
func TestStoppedRollbackNamesTheSettingThatItsRecoveryKept(t *testing.T) {
	for leaf, cause := range map[string]string{"settings.json": "settings.json changed after the restore.", ".bashrc": "package rollback failed"} {
		f := newPendingRevertFixture(t)
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		t.Setenv("HOME", f.repoRoot)
		copied, _ := f.copyAction(t, "settings.json")
		f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied}, []configrestore.Action{f.desktopAction(false)})
		markers, err := filepath.Glob(filepath.Join(f.stateDir, "config-restore", "v1", "transactions", "*", "journal", "terminal-*.json"))
		if err != nil || len(markers) != 2 || os.Remove(markers[0]) != nil || os.Remove(markers[1]) != nil {
			t.Fatalf("terminal records = %q, %v", markers, err)
		}
		f.file(t, "settings.json", "edited by the person")
		shown := true
		f.desktop.values[f.desktopTarget.Identity()] = desktopsettings.Value{Type: "boolean", Present: true, Value: &shown}
		output := builtActivation(t, useFakeHomeStore(t), leaf)
		if err := os.WriteFile(filepath.Join(output, "activate"), []byte("run ln -s a b\n"), 0o700); err != nil { // writes no GNOME setting
			t.Fatal(err)
		}
		seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: output})
		_, envErr, _ := rollbackHome(t, RollbackFlags{EnableRestore: true}, errors.New("package rollback failed"))
		if envErr == nil || f.shown() != "true" {
			t.Fatalf("%s: rollback = %+v, setting %s", leaf, envErr, f.shown())
		}
		detail, _ := json.Marshal(envErr)
		if !strings.Contains(string(detail), cause) || !strings.Contains(envErr.Message, "clock-show-date changed after the restore, so it stays as it is.") {
			t.Fatalf("%s: the error names no kept setting: %s", leaf, detail)
		}
	}
}

// A rollback says which targets its recovery changed back, because its own result names
// none of them: in a warning, or in the error when it has no result. The preview says it
// before.
func TestRollbackOfHomeManagerNamesWhatItsRecoveryChangedBack(t *testing.T) {
	for name, packages := range map[string]error{"finishes": nil, "fails": errors.New("package rollback failed")} {
		f := newPendingRevertFixture(t)
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		t.Setenv("HOME", f.repoRoot)
		copied, target := f.copyAction(t, "settings.json")
		f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
		f.interrupt(t)
		seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7, ActivationOutput: builtActivation(t, useFakeHomeStore(t), ".bashrc")})
		for _, dryRun := range []bool{true, false} {
			result, envErr, _ := rollbackHome(t, RollbackFlags{EnableRestore: true, DryRun: dryRun}, packages)
			said := ""
			if !dryRun && packages != nil {
				if envErr == nil {
					t.Fatalf("%s: the rollback succeeded", name)
				}
				said = envErr.Message
			} else if envErr != nil || len(result.Warnings) != 1 || result.Warnings[0].Code != "interrupted_restore_undone" {
				t.Fatalf("%s, dry run %t: %+v, %+v", name, dryRun, result, envErr)
			} else {
				said = result.Warnings[0].Message
			}
			if want := map[bool]string{true: "would change back: ", false: "changed back: "}[dryRun] + target; !strings.Contains(said, want) {
				t.Errorf("%s, dry run %t: %q does not say %q", name, dryRun, said, want)
			}
			f.wantFile(t, target, map[bool]string{true: "after", false: "before"}[dryRun])
		}
	}
}
