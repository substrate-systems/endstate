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
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// recoveringHost is a Linux host and a manifest with every kind of step that can follow a
// recovery: packages, a config set, a restore entry, preferences and a Home Manager profile.
type recoveringHost struct {
	bothKinds
	nix   *fakeRealizer
	older string // the file of the restore that a revert undoes
	run   string // the apply that a rollback undoes
}

// recoveringCommands are all commands that undo an interrupted restore first.
var recoveringCommands = map[string]struct {
	before func(t *testing.T, h *recoveringHost)
	run    func(h *recoveringHost) (interface{}, *envelope.Error)
}{
	"apply": {run: func(h *recoveringHost) (interface{}, *envelope.Error) {
		return RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, NoBootstrap: true})
	}},
	"restore": {run: func(h *recoveringHost) (interface{}, *envelope.Error) {
		return RunRestore(RestoreFlags{Manifest: h.manifest, EnableRestore: true})
	}},
	"rebuild": {run: func(h *recoveringHost) (interface{}, *envelope.Error) {
		return RunRebuild(RebuildFlags{From: h.manifest, Confirm: true, NoBootstrap: true})
	}},
	"revert": {
		before: func(t *testing.T, h *recoveringHost) {
			if err := os.MkdirAll(filepath.Dir(h.older), 0o700); err != nil {
				t.Fatal(err)
			}
			older, _ := h.copyAction(t, filepath.Join("older", "settings.json"))
			h.restoreRun(t, "apply-older", []configrestore.Action{older})
		},
		run: func(*recoveringHost) (interface{}, *envelope.Error) { return RunRevert(RevertFlags{}) },
	},
	"rollback": {
		before: func(t *testing.T, h *recoveringHost) { h.run = h.apply(t, false).StateRunID },
		run: func(h *recoveringHost) (interface{}, *envelope.Error) {
			return RunRollback(RollbackFlags{RunID: h.run, EnableRestore: true, Confirm: true})
		},
	},
	"rollback of Home Manager": {
		before: func(t *testing.T, h *recoveringHost) {
			// Its build writes the file at which partlyUndone stops.
			t.Setenv("HOME", h.repoRoot)
			seedNixHomeGen(t, &provision.HomeGenRef{Flake: "/dot#me", Generation: 7,
				ActivationOutput: builtActivation(t, useFakeHomeStore(t), filepath.Join("held", "other.json"))})
		},
		run: func(*recoveringHost) (interface{}, *envelope.Error) {
			return RunRollback(RollbackFlags{To: "1", EnableRestore: true, Confirm: true})
		},
	},
}

func withRecoveringHost(t *testing.T, command string, body func(h *recoveringHost)) {
	t.Helper()
	withBothKinds(t, func(both bothKinds) {
		h := &recoveringHost{bothKinds: both, nix: capableRealizer(setOf(4, "jq")), older: filepath.Join(both.repoRoot, "older", "settings.json")}
		h.nix.homeGenNum, h.nix.homeRollbackGen = 3, 12
		content, err := os.ReadFile(h.manifest)
		if err != nil {
			t.Fatal(err)
		}
		fields := map[string]any{}
		if err := json.Unmarshal(content, &fields); err != nil {
			t.Fatal(err)
		}
		fields["apps"] = append(fields["apps"].([]any), map[string]any{"id": "tool", "refs": map[string]any{"linux": "nixpkgs#tool"}})
		fields["homeManager"] = map[string]any{"flake": "path:/fixture#profile"}
		fields["restore"] = []any{map[string]any{"type": "copy", "source": "./payload.txt", "target": filepath.Join(h.repoRoot, "restored")}}
		putFile(t, h.manifest, string(mustJSON(t, fields)))
		putFile(t, filepath.Join(filepath.Dir(h.manifest), "payload.txt"), "x")
		withRealizerOnly(h.nix, func() {
			if before := recoveringCommands[command].before; before != nil {
				before(t, h)
			}
			body(h)
		})
	})
}

// afterRecovery breaks something between the recovery of a command and its next step.
func afterRecovery(t *testing.T, breaks func()) (recovered func() bool) {
	t.Helper()
	begin, ran := beginLiveConfigRestoreFn, false
	t.Cleanup(func() { beginLiveConfigRestoreFn = begin })
	beginLiveConfigRestoreFn = func(ctx context.Context, stateDir, runID string, registry configrestore.RegistryMutator, boundary configrestore.HostBoundary) (liveConfigRestoreGuard, error) {
		guard, err := begin(ctx, stateDir, runID, registry, boundary)
		if !ran {
			ran = true
			breaks()
		}
		return guard, err
	}
	return func() bool { return ran }
}

// A recovery changes files before the command does its own work. No later run names them,
// because they have their earlier state, so the command names them however it ends: beside
// a failure of each step that comes after the recovery, and when all of them work.
func TestEveryAnswerNamesWhatTheRecoveryChangedBack(t *testing.T) {
	const goesOn = "" // the command finishes with a result
	byMode := []string{"the restore records", "the package history", "the record of the preferences", "a preference", "the list of undone preferences"}
	folder := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		readOnly(t, path)
	}
	for name, fault := range map[string]struct {
		breaks func(t *testing.T, h *recoveringHost)
		says   map[string]string // how each command ends that has this step
	}{
		"nothing": {func(*testing.T, *recoveringHost) {}, map[string]string{
			"apply": goesOn, "restore": goesOn, "rebuild": goesOn, "revert": goesOn, "rollback": goesOn, "rollback of Home Manager": goesOn,
		}},
		// The recovery stops at its second file.
		"the recovery": {nil, map[string]string{
			"apply": "other.json", "restore": "other.json", "rebuild": "other.json", "revert": "other.json",
			"rollback": goesOn, "rollback of Home Manager": "other.json",
		}},
		"the restore records": {func(t *testing.T, h *recoveringHost) {
			folder(t, filepath.Join(h.stateDir, "config-restore", "v1", "transactions"))
		}, map[string]string{"apply": goesOn, "restore": goesOn}},
		"the desktop": {func(_ *testing.T, h *recoveringHost) { desktopRefusals()["locked"](h.desktop) }, map[string]string{"apply": goesOn, "restore": goesOn}},
		"the restore journal": {func(t *testing.T, h *recoveringHost) {
			putFile(t, filepath.Join(h.repoRoot, "logs"), "no folder")
		}, map[string]string{
			"apply": "Failed to write the configuration restore journal.", "restore": "Failed to write the configuration restore journal.",
			"rebuild": "Failed to write the configuration restore journal.", "revert": "Configuration restore history cannot be ordered safely.",
		}},
		"the restore history": {func(t *testing.T, h *recoveringHost) {
			putFile(t, filepath.Join(h.stateDir, "config-restore", "v1", "transactions", "stray"), "x")
		}, map[string]string{"revert": "Failed to inspect configuration restore history."}},
		"a file of the older run": {func(t *testing.T, h *recoveringHost) {
			putFile(t, h.older, "edited by the person")
		}, map[string]string{"revert": "Failed to revert generation-aware configuration."}},
		"the package history": {func(t *testing.T, _ *recoveringHost) { folder(t, provision.Dir()) }, map[string]string{
			"apply": "provenance could not be saved", "rebuild": "provenance could not be saved",
			"rollback": "cannot record this undo in ", "rollback of Home Manager": "provenance could not be saved",
		}},
		"the record of the preferences": {func(t *testing.T, _ *recoveringHost) { folder(t, filepath.Join(state.StateDir(), "backups")) }, map[string]string{
			"apply": "Cannot record previous settings.", "rebuild": "Cannot record previous settings.",
		}},
		"a preference": {func(t *testing.T, h *recoveringHost) { readOnly(t, filepath.Dir(h.editor)) }, map[string]string{
			"apply": goesOn, "rollback": "Cannot undo ",
		}},
		"the list of undone preferences": {func(t *testing.T, h *recoveringHost) {
			backup, err := settingsBackup(h.run, false)
			if err != nil {
				t.Fatal(err)
			}
			readOnly(t, filepath.Dir(backup))
		}, map[string]string{"rollback": "Cannot record in "}},
		"the packages": {func(_ *testing.T, h *recoveringHost) {
			h.flatpak.uninstallErr = errors.New("the uninstaller is not there")
			h.nix.rollbackErr = errors.New("the profile is locked")
		}, map[string]string{"rollback": "no packages could be uninstalled", "rollback of Home Manager": "Rollback failed."}},
		"Home Manager": {func(_ *testing.T, h *recoveringHost) {
			h.nix.homeErr = errors.New("the activation script failed")
			h.nix.homeRollbackErr = &realizer.Error{Code: envelope.ErrRollbackFailed, Stage: "rollback", Raw: "refused"}
		}, map[string]string{
			"apply": "configuration activation failed", "rebuild": "configuration activation failed", "rollback of Home Manager": "configuration rollback failed",
		}},
		"the verify step": {func(_ *testing.T, h *recoveringHost) { h.nix.currentErr = errors.New("the profile cannot be read") }, map[string]string{
			"rebuild": "Cannot read the managed package profile.",
		}},
	} {
		for command, says := range fault.says {
			t.Run(name+"/"+command, func(t *testing.T) {
				if runtime.GOOS == "windows" && slices.Contains(byMode, name) {
					// readOnly would skip while the command holds the restore lock.
					t.Skip("the mode of a folder does not stop a user of Windows")
				}
				withRecoveringHost(t, command, func(h *recoveringHost) {
					var back string
					recovered := func() bool { return true }
					if fault.breaks == nil {
						back, _ = h.partlyUndone(t)
					} else {
						var copied configrestore.Action
						copied, back = h.copyAction(t, "settings.json")
						h.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
						h.interrupt(t)
						recovered = afterRecovery(t, func() { fault.breaks(t, h) })
					}
					data, envErr := recoveringCommands[command].run(h)
					h.wantFile(t, back, "before")
					if !recovered() {
						t.Fatalf("no recovery ran: %+v, %+v", data, envErr)
					}
					if (envErr != nil) != (says != goesOn) {
						t.Fatalf("error = %+v, want %q", envErr, says)
					}
					if envErr != nil {
						wantNamed(t, "the error", envErr.Message, says)
						if strings.Count(envErr.Message, "changed back: "+back+".") != 1 {
							t.Errorf("the error does not name %s once: %q", back, envErr.Message)
						}
						return
					}
					wantNamed(t, "the result", string(mustJSON(t, data)), strings.Trim(string(mustJSON(t, back)), `"`))
				})
			})
		}
	}
}

// A command can open the restore store for its writes only through its notes, and only
// answer makes notes. So a new command or a new way out cannot leave the recovery unnamed.
func TestOnlyTheNotesOpenARecovery(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	opens := regexp.MustCompile(`beginLiveConfigRestoreFn\(|\bBegin(?:Live|Preview)\w*\(|\bPreviewSetAside\(|\bcommandNotes\{|new\(commandNotes\)`)
	found := map[string][]string{}
	for _, file := range files {
		if file == "command_notes.go" || strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if calls := opens.FindAllString(string(source), -1); calls != nil {
			found[file] = calls
		}
	}
	want := map[string][]string{
		"config_restore_execution.go": {"BeginLiveWithBoundary("},    // the default of beginLiveConfigRestoreFn
		"revert.go":                   {"BeginPreviewWithBoundary("}, // its result lists what a preview would change back
	}
	if !maps.EqualFunc(found, want, slices.Equal) {
		t.Errorf("the restore store is opened by %v, want %v", found, want)
	}
}

// A rebuild whose verify step cannot run has installed and restored, so its answer keeps
// the apply part beside the error.
func TestARebuildThatCannotVerifyKeepsItsApply(t *testing.T) {
	withRecoveringHost(t, "rebuild", func(h *recoveringHost) {
		afterRecovery(t, func() { h.nix.currentErr = errors.New("the profile cannot be read") })
		raw, envErr := recoveringCommands["rebuild"].run(h)
		if envErr == nil || envErr.Code != envelope.ErrRealizerUnavailable {
			t.Fatalf("rebuild = %+v, %+v", raw, envErr)
		}
		result, _ := raw.(*RebuildResult)
		if result == nil || result.Verify != nil || result.ConfigResultFields == nil || len(result.RestoreItems) == 0 || h.shown() != "false" {
			t.Fatalf("the answer does not name the restored setting %s: %+v", h.shown(), raw)
		}
		applied, _ := result.Apply.(*ApplyResult)
		if applied == nil || !hasAction(applied.Actions, "editor", "flatpak", "installed") || len(applied.Settings) != 2 {
			t.Fatalf("apply = %+v", result.Apply)
		}
	})
}
