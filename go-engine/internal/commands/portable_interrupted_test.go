// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

const (
	theLock       = "Ask the administrator to remove the lock"
	wrapUnwritten = "{\"wrap\": false}\n"
	wrapHeld      = "{\"wrap\": false, \"theme\": 1}\n"
	wrapWritten   = "{\"wrap\": true}\n"
	rulerBefore   = "{\"ruler\": false}\n"
	rulerWritten  = "{\"ruler\": true}\n"
)

// interruptedPreferences is a Linux host and a manifest with two preferences of one app
// and nothing else to restore. Each preference has its own file, so that a restore can
// hold one of them.
type interruptedPreferences struct {
	pendingRevertFixture
	manifest, home, wrap, ruler string
	flatpak                     *fakeBrewDriver
}

func withInterruptedPreferences(t *testing.T, body func(h interruptedPreferences)) {
	t.Helper()
	withEditorHost(t, func(apps, editor string, flatpak *fakeBrewDriver) {
		t.Setenv("XDG_CONFIG_HOME", "")
		editors := loadPlacementCatalogFn
		loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
			catalog, err := editors(root)
			for id, def := range catalog["apps.editor"].PortableSettings {
				def.Targets["linux"] = modules.SettingTarget{File: ".config/editor/" + id + ".json", Format: "jsonc", Key: id}
			}
			return catalog, err
		}
		h := interruptedPreferences{pendingRevertFixture: newPendingRevertFixture(t), manifest: apps, home: filepath.Dir(editor), flatpak: flatpak}
		h.wrap, h.ruler = filepath.Join(h.home, ".config", "editor", "wrap.json"), filepath.Join(h.home, ".config", "editor", "ruler.json")
		putFile(t, h.wrap, wrapUnwritten)
		putFile(t, h.ruler, rulerBefore)
		body(h)
	})
}

// linkedHome gives HOME another spelling, through a link above it.
func (h interruptedPreferences) linkedHome(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the Windows rule refuses every reparse point")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Dir(h.home), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	return filepath.Join(link, filepath.Base(h.home))
}

// unlistable makes the folder above HOME one that lets a person through but does not show
// its entries, as a system with many users can have it.
func (h interruptedPreferences) unlistable(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the mode of the folder does not stop this user")
	}
	above := filepath.Dir(h.home)
	info, err := os.Stat(above)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(above, info.Mode()) })
	if err := os.Chmod(above, 0o311); err != nil {
		t.Fatal(err)
	}
}

// hold interrupts a restore of target and of a desktop setting. The desktop refuses the
// undo until h.desktop.allow.
func (h interruptedPreferences) hold(t *testing.T, target, content string) {
	t.Helper()
	h.restoreRun(t, "apply-interrupted", []configrestore.Action{
		{Kind: configrestore.ActionCopy, Strategy: "copy", Source: h.file(t, "held.json", content), Target: target, SourceMode: 0o600, SnapshotRequired: true},
		h.desktopAction(true),
	})
	h.interrupt(t)
	h.desktop.plan = desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key").Fix("ask the administrator to remove the lock")
}

func (h interruptedPreferences) apply(t *testing.T, dryRun bool) *ApplyResult {
	t.Helper()
	raw, envErr := RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, NoBootstrap: true, DryRun: dryRun})
	if envErr != nil {
		t.Fatalf("RunApply: %+v", envErr)
	}
	return raw.(*ApplyResult)
}

func (h interruptedPreferences) undo(run string, dryRun bool) (*RollbackResult, *envelope.Error) {
	raw, envErr := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: !dryRun, DryRun: dryRun})
	result, _ := raw.(*RollbackResult)
	return result, envErr
}

// wantHeld checks that the result leaves out wrap alone, and says why and what to do.
func wantHeld(t *testing.T, step string, result interface{}, ruler, why string) {
	t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Settings []struct{ ID, Status, Reason string }
		Warnings []CommandWarning
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, s := range got.Settings {
		statuses[s.ID] = strings.TrimSpace(s.Status + " " + s.Reason)
	}
	if len(statuses) != 2 || statuses["wrap"] != "skipped recovery_required" || statuses["ruler"] != ruler {
		t.Errorf("%s: preferences %v", step, statuses)
	}
	said := 0
	for _, w := range got.Warnings {
		if w.Code != planner.ReasonRecoveryRequired.String() {
			continue
		}
		said++
		for _, want := range []string{"wrap of Example Editor", "An earlier restore was interrupted", why, "un the command again."} {
			if w.ModuleID != "apps.editor" || strings.Contains(w.Message, "ruler") || !strings.Contains(w.Message, want) {
				t.Errorf("%s: the warning does not say %q: %+v", step, want, w)
			}
		}
	}
	if said != 1 {
		t.Errorf("%s: %d warnings name the held preference: %+v", step, said, got.Warnings)
	}
}

// A run that writes nothing but preferences leaves the file that an interrupted restore
// holds, however the two spell its path, and writes the others. The preview says the
// same, and the next revert gives the bytes from before the interrupted restore back.
func TestAPreferenceWaitsForAnInterruptedRestoreOfItsFile(t *testing.T) {
	for name, arrange := range map[string]func(t *testing.T, h interruptedPreferences) (target, why string, homes [3]string){
		"the same path": func(_ *testing.T, h interruptedPreferences) (string, string, [3]string) {
			return h.wrap, theLock, [3]string{h.home, h.home, h.home}
		},
		"a folder above HOME cannot be listed": func(t *testing.T, h interruptedPreferences) (string, string, [3]string) {
			h.unlistable(t)
			return h.wrap, theLock, [3]string{h.home, h.home, h.home}
		},
		"HOME passes a link now": func(t *testing.T, h interruptedPreferences) (string, string, [3]string) {
			return h.wrap, theLock, [3]string{h.home, h.linkedHome(t), h.home}
		},
		"HOME passed a link then": func(t *testing.T, h interruptedPreferences) (string, string, [3]string) {
			linked := h.linkedHome(t)
			return filepath.Join(linked, ".config", "editor", "wrap.json"), "is a link or reparse point", [3]string{linked, h.home, linked}
		},
		"XDG_CONFIG_HOME names the same directory by another path": func(t *testing.T, h interruptedPreferences) (string, string, [3]string) {
			linked := h.linkedHome(t)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(h.home, ".config"))
			return filepath.Join(linked, ".config", "editor", "wrap.json"), theLock, [3]string{linked, linked, linked}
		},
	} {
		t.Run(name, func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				target, why, homes := arrange(t, h)
				t.Setenv("HOME", homes[0])
				h.hold(t, target, wrapHeld)
				t.Setenv("HOME", homes[1])

				before := treeSnapshot(t, h.repoRoot)
				preview := h.apply(t, true)
				wantHeld(t, "preview", preview, "planned", why)
				if changed := treeDifference(before, treeSnapshot(t, h.repoRoot)); len(changed) != 0 || preview.Outcome != "partial" {
					t.Errorf("preview: outcome %s, changed %v", preview.Outcome, changed)
				}
				result := h.apply(t, false)
				wantHeld(t, "apply", result, "applied", why)
				if result.Outcome != "partial" {
					t.Errorf("apply: outcome %s", result.Outcome)
				}
				h.wantFile(t, h.wrap, wrapHeld)
				h.wantFile(t, h.ruler, rulerWritten)

				h.desktop.allow()
				t.Setenv("HOME", homes[2])
				if data := revertData(t, RevertFlags{}); data.RevertCount != 2 || data.Outcome != "complete" {
					t.Fatalf("revert = %+v", data)
				}
				h.wantFile(t, h.wrap, wrapUnwritten)
				h.wantFile(t, h.ruler, rulerWritten)
				if h.shown() != "absent" {
					t.Errorf("the desktop setting is %s", h.shown())
				}
				t.Setenv("HOME", homes[1])
				if undone, envErr := h.undo(result.StateRunID, false); envErr != nil || len(undone.Settings) != 1 {
					t.Fatalf("rollback = %+v, %+v", undone, envErr)
				}
				h.wantFile(t, h.wrap, wrapUnwritten)
				h.wantFile(t, h.ruler, rulerBefore)
			})
		})
	}
}

// An interrupted restore that can be undone goes first, also in a run that writes
// nothing but preferences, so the undo of the run ends at the state before both.
func TestPreferencesFirstUndoAnInterruptedRestore(t *testing.T) {
	for name, held := range map[string]string{
		"apply": wrapHeld,
		"apply of the value that the interrupted restore wrote": "{\"wrap\": true, \"theme\": 1}\n",
	} {
		t.Run(name, func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				h.hold(t, h.wrap, held)
				h.desktop.allow()
				result := h.apply(t, false)
				if result.Outcome != "complete" || result.Settings[0].Status != "applied" || result.Settings[1].Status != "applied" {
					t.Fatalf("apply = %+v, %+v", result.Settings, result.Warnings)
				}
				h.wantFile(t, h.wrap, wrapWritten)
				if data := revertData(t, RevertFlags{}); len(data.Results) != 0 || h.shown() != "absent" {
					t.Errorf("revert = %+v, the desktop setting is %s", data, h.shown())
				}
				if _, envErr := h.undo(result.StateRunID, false); envErr != nil {
					t.Fatalf("rollback: %+v", envErr)
				}
				h.wantFile(t, h.wrap, wrapUnwritten)
			})
		})
	}
	t.Run("rollback", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			result := h.apply(t, false)
			h.hold(t, h.wrap, "{\"wrap\": true, \"theme\": 1}\n")
			h.desktop.allow()
			if undone, envErr := h.undo(result.StateRunID, false); envErr != nil || undone.Settings[0].Status != "reverted" {
				t.Fatalf("rollback = %+v, %+v", undone, envErr)
			}
			h.wantFile(t, h.wrap, wrapUnwritten)
			if data := revertData(t, RevertFlags{}); len(data.Results) != 0 || h.shown() != "absent" {
				t.Errorf("revert = %+v, the desktop setting is %s", data, h.shown())
			}
		})
	})
	t.Run("a setting that changed since is kept and named", func(t *testing.T) {
		for _, undo := range []bool{false, true} {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				run := ""
				if undo {
					run = h.apply(t, false).StateRunID
				}
				h.restoreRun(t, "apply-interrupted", []configrestore.Action{h.desktopAction(true)})
				h.interrupt(t)
				shown := false
				h.desktop.values[h.desktopTarget.Identity()] = desktopsettings.Value{Type: "boolean", Present: true, Value: &shown}
				var warnings []CommandWarning
				if undo {
					undone, envErr := h.undo(run, false)
					if envErr != nil {
						t.Fatalf("rollback: %+v", envErr)
					}
					warnings = undone.Warnings
				} else {
					warnings = h.apply(t, false).Warnings
				}
				if len(warnings) != 1 || warnings[0].Code != "setting_conflict" || !strings.Contains(warnings[0].Message, h.desktopTarget.Identity()) || h.shown() != "false" {
					t.Errorf("undo %t: warnings %+v, the desktop setting is %s", undo, warnings, h.shown())
				}
			})
		}
	})
}

// The undo of a run leaves a preference whose file an interrupted restore holds, also
// when it would delete that file, or when the restore changed the value. The run stays
// open with its app, and the same undo finishes once the restore is undone.
func TestUndoOfAPreferenceWaitsForAnInterruptedRestoreOfItsFile(t *testing.T) {
	for name, content := range map[string]string{"a file of the person": wrapWritten, "a file that the run created": "", "a value that the restore changed": wrapHeld} {
		created := content == ""
		t.Run(name, func(t *testing.T) {
			withInterruptedPreferences(t, func(h interruptedPreferences) {
				if created {
					if err := os.Remove(h.wrap); err != nil {
						t.Fatal(err)
					}
				}
				run := h.apply(t, false).StateRunID
				written, err := os.ReadFile(h.wrap)
				if err != nil {
					t.Fatal(err)
				}
				held := content
				if created {
					held = string(written)
				}
				h.hold(t, h.wrap, held)

				before := treeSnapshot(t, h.repoRoot)
				preview, envErr := h.undo(run, true)
				if envErr != nil {
					t.Fatalf("preview: %+v", envErr)
				}
				wantHeld(t, "preview", preview, "planned", theLock)
				if changed := treeDifference(before, treeSnapshot(t, h.repoRoot)); len(changed) != 0 || len(preview.RemovedRefs) != 0 {
					t.Errorf("preview: removes %v, changed %v", preview.RemovedRefs, changed)
				}
				result, envErr := h.undo(run, false)
				if envErr == nil || envErr.Code != envelope.ErrRollbackFailed || result == nil || !result.Partial {
					t.Fatalf("rollback = %+v, %+v", result, envErr)
				}
				wantHeld(t, "rollback", result, "reverted", theLock)
				h.wantFile(t, h.wrap, held)
				h.wantFile(t, h.ruler, rulerBefore)
				if !h.flatpak.installed["org.example.Editor"] {
					t.Error("the rollback removed the app of a held preference")
				}

				h.desktop.allow()
				if data := revertData(t, RevertFlags{}); data.Outcome != "complete" || h.shown() != "absent" {
					t.Fatalf("revert = %+v, the desktop setting is %s", data, h.shown())
				}
				h.wantFile(t, h.wrap, string(written))
				if again, envErr := h.undo(run, false); envErr != nil || len(again.Settings) != 1 || again.Settings[0].Status != "reverted" {
					t.Fatalf("second rollback = %+v, %+v", again, envErr)
				}
				if created {
					if _, err := os.Lstat(h.wrap); !os.IsNotExist(err) {
						t.Errorf("the undo left the file that the run created: %v", err)
					}
				} else {
					h.wantFile(t, h.wrap, wrapUnwritten)
				}
				if h.flatpak.installed["org.example.Editor"] {
					t.Error("the finished rollback kept the app")
				}
			})
		})
	}
}

// Files alone that cannot be put back, and a restore history that cannot be read, stop
// the preferences of an apply and of a rollback before anything is written or recorded,
// as they stop every command that restores.
func TestPreferencesStopAtARestoreHistoryThatCannotBeUsed(t *testing.T) {
	for _, how := range []string{"edited file", "damaged record", "damaged finished record", "stray file", "read-only folder"} {
		for _, undo := range []bool{false, true} {
			t.Run(map[bool]string{false: "apply, ", true: "rollback, "}[undo]+how, func(t *testing.T) {
				if how == "read-only folder" && runtime.GOOS == "windows" {
					t.Skip("the mode of a Windows folder does not stop a write")
				}
				withInterruptedPreferences(t, func(h interruptedPreferences) {
					run, wrap, ruler := "", wrapUnwritten, rulerBefore
					if undo {
						run, wrap, ruler = h.apply(t, false).StateRunID, wrapWritten, rulerWritten
					}
					held, content := h.holdFile(t, how)
					records := func() (settings int) {
						all, err := provision.List()
						if err != nil {
							t.Fatal(err)
						}
						for _, g := range all {
							if g.Backend == settingsBackend {
								settings++
							}
						}
						return settings
					}
					recorded := records()
					for _, dryRun := range []bool{true, false} {
						if dryRun && how == "read-only folder" {
							continue // only the write shows it
						}
						var envErr *envelope.Error
						if undo {
							_, envErr = h.undo(run, dryRun)
						} else {
							_, envErr = RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, NoBootstrap: true, DryRun: dryRun})
						}
						if envErr == nil || envErr.Code != envelope.ErrRestoreFailed {
							t.Fatalf("dry run %t: %+v", dryRun, envErr)
						}
						detail, _ := envErr.Detail.(map[string]string)
						if detail["reason"] != planner.ReasonRecoveryRequired.String() || envErr.Remediation == "" || !strings.Contains(envErr.Message, "preferences") {
							t.Errorf("dry run %t: %+v", dryRun, envErr)
						}
						h.wantFile(t, h.wrap, wrap)
						h.wantFile(t, h.ruler, ruler)
						h.wantFile(t, held, content)
					}
					if got := records(); got != recorded {
						t.Errorf("%d records of preferences, want %d", got, recorded)
					}
					if !undo {
						return
					}
					if !h.flatpak.installed["org.example.Editor"] {
						t.Error("the refused rollback removed the app")
					}
					if how == "edited file" {
						h.file(t, filepath.Join("held", "settings.json"), "after")
						if _, envErr := h.undo(run, false); envErr != nil {
							t.Fatalf("rollback after the file is put back: %+v", envErr)
						}
						h.wantFile(t, h.wrap, wrapUnwritten)
						h.wantFile(t, held, "before")
					}
				})
			})
		}
	}
}

// A run that has no preference to write does not depend on the restore history.
func TestNoPreferenceToWriteNeedsNoRestoreHistory(t *testing.T) {
	withInterruptedPreferences(t, func(h interruptedPreferences) {
		h.holdFile(t, "edited file")
		raw, envErr := RunApply(ApplyFlags{Manifest: h.manifest, NoBootstrap: true})
		if envErr != nil || raw.(*ApplyResult).Outcome != "complete" {
			t.Fatalf("apply without --enable-restore = %+v, %+v", raw, envErr)
		}
		raw, envErr = RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, RestoreFilter: "apps.other", NoBootstrap: true})
		if envErr != nil || raw.(*ApplyResult).Outcome != "complete" {
			t.Fatalf("apply of another module = %+v, %+v", raw, envErr)
		}
	})
}

// The file that an interrupted restore holds can have another path in a manifest, when a
// link leads to HOME. No restore lane writes it under that path either, nor the file
// that stores a held desktop setting.
func TestNoRestoreWritesAHeldFileUnderAnotherPath(t *testing.T) {
	t.Run("inline restore", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			h.hold(t, h.wrap, wrapHeld)
			h.manifest = writeTempManifest(t, `{"version":1,"name":"lane","restore":[{"type":"copy","source":"./wrap.json","target":"~/.config/editor/wrap.json"}]}`)
			putFile(t, filepath.Join(filepath.Dir(h.manifest), "wrap.json"), wrapWritten)
			t.Setenv("HOME", h.linkedHome(t))
			for _, dryRun := range []bool{true, false} {
				result := h.apply(t, dryRun)
				data, err := json.Marshal(result)
				if err != nil || result.Outcome != "partial" || !strings.Contains(string(data), theLock) {
					t.Errorf("dry run %t: %s, %v", dryRun, data, err)
				}
				h.wantFile(t, h.wrap, wrapHeld)
			}
			h.desktop.allow()
			t.Setenv("HOME", h.home)
			if data := revertData(t, RevertFlags{}); data.Outcome != "complete" || data.RevertCount != 2 {
				t.Fatalf("revert = %+v", data)
			}
			h.wantFile(t, h.wrap, wrapUnwritten)
		})
	})
	t.Run("a folder above HOME cannot be listed", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			h.hold(t, h.wrap, wrapHeld)
			h.unlistable(t)
			aside, _, _, err := recoverInterruptedRestores(desktopSettingsContext(context.Background()), true, "")
			if err != nil || len(aside) != 1 {
				t.Fatalf("held = %+v, %v", aside, err)
			}
			for target, held := range map[string]bool{h.wrap: true, filepath.Dir(h.wrap): true, h.ruler: false} {
				plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
				prepared := []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{Actions: []configrestore.Action{{Kind: configrestore.ActionCopy, Target: target}}}}}
				applyUnifiedConcreteConfigRestoreCollisions(&plan, prepared, configRestoreInputs{}, configRestoreExecutionOptions{}, aside)
				if reason := plan.Sets[0].Resolution.Reason; held != (reason != nil && *reason == planner.ReasonRecoveryRequired) {
					t.Errorf("config set of %s: held %t, reason %v", target, held, reason)
				}
			}
		})
	})
	t.Run("config sets and module restores", func(t *testing.T) {
		withInterruptedPreferences(t, func(h interruptedPreferences) {
			h.hold(t, h.wrap, wrapHeld)
			linked := h.linkedHome(t)
			t.Setenv("HOME", linked)
			aside, _, _, err := recoverInterruptedRestores(desktopSettingsContext(context.Background()), true, "")
			if err != nil || len(aside) != 1 {
				t.Fatalf("held = %+v, %v", aside, err)
			}
			database := filepath.Join(".config", "dconf", "user")
			wrap, ruler := filepath.Join(".config", "editor", "wrap.json"), filepath.Join(".config", "editor", "ruler.json")
			targets := map[string]bool{ // held or not
				filepath.Join(linked, wrap): true, filepath.Join(linked, ruler): false,
				filepath.Join(h.home, database): true, filepath.Join(linked, database): true,
			}
			for target, held := range targets {
				plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
				prepared := []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{Actions: []configrestore.Action{{Kind: configrestore.ActionCopy, Target: target}}}}}
				applyUnifiedConcreteConfigRestoreCollisions(&plan, prepared, configRestoreInputs{}, configRestoreExecutionOptions{}, aside)
				if reason := plan.Sets[0].Resolution.Reason; held != (reason != nil && *reason == planner.ReasonRecoveryRequired) {
					t.Errorf("config set of %s: held %t, reason %v", target, held, reason)
				}
				older := configRestoreInputs{legacyLanes: []configRestoreLegacyLane{{captureID: "older", selected: true, restoreEntries: []manifest.RestoreEntry{{Type: "copy", Source: "source", Target: target}}}}}
				state := applyUnifiedConcreteConfigRestoreCollisions(&planner.ConfigPlan{}, nil, older, configRestoreExecutionOptions{}, aside)
				if block := state.legacyCaptures["older"]; held != (block.reason == planner.ReasonRecoveryRequired) {
					t.Errorf("module restore of %s: held %t, block %+v", target, held, block)
				}
			}
			// Another desktop setting in the same database is no write of the held one.
			other := h.desktopTarget
			other.Key = "clock-show-weekday"
			plan := planner.ConfigPlan{Sets: make([]planner.PlanSet, 1)}
			prepared := []preparedConfigRestoreExecution{{materialized: &configrestore.MaterializedSet{Actions: []configrestore.Action{{Kind: configrestore.ActionDesktopValue, Target: other.Identity(), DesktopTarget: &other}}}}}
			applyUnifiedConcreteConfigRestoreCollisions(&plan, prepared, configRestoreInputs{}, configRestoreExecutionOptions{}, aside)
			if reason := plan.Sets[0].Resolution.Reason; reason != nil {
				t.Errorf("another setting of the same database is held: %s", reason)
			}
		})
	})
}

// A preference in the registry meets a held value under any name of its hive, and no
// other value of the same key.
func TestAHeldRegistryValueMeetsThePreferenceThatWritesIt(t *testing.T) {
	held := heldActionClaims(configrestore.Action{Kind: configrestore.ActionRegistrySet, RegistryValue: &configrestore.RegistryValue{Key: `HKEY_CURRENT_USER\Software\Editor`, ValueName: "Wrap"}})
	for at, want := range map[portable.Destination]bool{
		{RegistryKey: `HKCU\software\editor`, RegistryValue: "wrap"}:  true,
		{RegistryKey: `HKCU\software\editor`, RegistryValue: "ruler"}: false,
		{RegistryKey: `HKCU\software\viewer`, RegistryValue: "wrap"}:  false,
	} {
		if len(held) != 1 || held[0].meets(destinationClaims(at)) != want {
			t.Errorf("%+v meets %+v: want %t", at, held, want)
		}
	}
}
