// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const editorWritten = "{\"wrap\": true, \"ruler\": true}\n"

// bothKinds is a Linux host and a manifest that carries two preferences of an app
// and one desktop setting.
type bothKinds struct {
	pendingRevertFixture
	manifest, editor string
	flatpak          *fakeBrewDriver
}

func withBothKinds(t *testing.T, body func(h bothKinds)) {
	t.Helper()
	withEditorHost(t, func(apps, editor string, flatpak *fakeBrewDriver) {
		// The capture and the restore of a desktop setting both ask for the system.
		oldGOOS := captureGOOSFn
		captureGOOSFn = func() string { return "linux" }
		defer func() { captureGOOSFn = oldGOOS }()
		f := newPendingRevertFixture(t)
		dir := filepath.Join(f.repoRoot, "modules", "desktop", "clock")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "module.jsonc"), []byte(desktopClockModule), 0o600); err != nil {
			t.Fatal(err)
		}
		editors := loadPlacementCatalogFn
		loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
			catalog, err := modules.GetCatalog(root)
			if err != nil {
				return nil, err
			}
			own, err := editors(root)
			maps.Copy(catalog, own)
			return catalog, err
		}
		h := bothKinds{pendingRevertFixture: f, editor: editor, flatpak: flatpak}
		h.manifest = h.captureClock(t, apps)
		body(h)
	})
}

// captureClock captures a hidden date in the clock, adds the apps and preferences of
// the manifest apps to that capture, and puts the desktop back to its default.
func (h bothKinds) captureClock(t *testing.T, apps string) string {
	t.Helper()
	oldGOOS, oldRealizer, oldDiscovery, oldLoader := captureGOOSFn, newRealizerFn, discoverLinuxFn, loadCaptureModuleCatalogFn
	defer func() {
		captureGOOSFn, newRealizerFn, discoverLinuxFn, loadCaptureModuleCatalogFn = oldGOOS, oldRealizer, oldDiscovery, oldLoader
	}()
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{Counts: discovery.Counts{Discovered: 1, Selected: 1, Settings: 1, SettingsOnly: 1}, Settings: []discovery.SettingsCandidate{{ID: "desktop.clock", ModuleID: "desktop.clock", DisplayName: "Clock preference", Portability: discovery.PortabilityConfigOnly, Actions: []discovery.SettingsAction{discovery.SettingsCapture}}}}, nil
	}
	hidden := false
	h.desktop.values[h.desktopTarget.Identity()] = desktopsettings.Value{Type: "boolean", Present: true, Value: &hidden}
	raw, envErr := RunCapture(CaptureFlags{Out: filepath.Join(t.TempDir(), "clock.endstate"), Only: "desktop.clock"})
	if envErr != nil {
		t.Fatalf("RunCapture: %+v", envErr)
	}
	delete(h.desktop.values, h.desktopTarget.Identity())
	extracted, err := bundle.ExtractBundle(raw.(*CaptureResult).OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(extracted)) })
	merged := map[string]json.RawMessage{}
	for _, path := range []string{extracted, apps} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fields := map[string]json.RawMessage{}
		if err := json.Unmarshal(manifest.StripJsoncComments(data), &fields); err != nil {
			t.Fatal(err)
		}
		if path == extracted {
			merged = fields
			continue
		}
		merged["apps"], merged["settings"] = fields["apps"], fields["settings"]
	}
	data, err := json.Marshal(merged)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extracted, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return extracted
}

func (h bothKinds) apply(t *testing.T, dryRun bool) *ApplyResult {
	t.Helper()
	raw, envErr := RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, NoBootstrap: true, DryRun: dryRun})
	if envErr != nil {
		t.Fatalf("RunApply: %+v", envErr)
	}
	return raw.(*ApplyResult)
}

func (h bothKinds) rollback(run string) *envelope.Error {
	_, envErr := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
	return envErr
}

// want checks the preferences of the app and the desktop setting together.
func (h bothKinds) want(t *testing.T, step, editor, clock string) {
	t.Helper()
	if data, err := os.ReadFile(h.editor); err != nil || string(data) != editor {
		t.Errorf("%s: the preferences are %q, %v, want %q", step, data, err, editor)
	}
	if h.shown() != clock {
		t.Errorf("%s: the desktop setting is %s, want %s", step, h.shown(), clock)
	}
}

// statuses gives the status and reason of each kind in the result of an apply.
func (h bothKinds) statuses(t *testing.T, result *ApplyResult) (preferences, clock string) {
	t.Helper()
	if len(result.Settings) != 2 || result.ConfigResultFields == nil || len(result.ConfigResolutions) != 1 {
		t.Fatalf("the result does not hold both kinds: %+v, %+v", result.Settings, result.ConfigResultFields)
	}
	for _, r := range result.Settings {
		if status := strings.TrimSpace(r.Status + " " + r.Reason); preferences == "" {
			preferences = status
		} else if preferences != status {
			t.Fatalf("the two preferences differ: %+v", result.Settings)
		}
	}
	set := result.ConfigResolutions[0]
	clock = string(set.Status)
	if set.Reason != nil {
		clock += " " + set.Reason.String()
	}
	return preferences, clock
}

// One apply writes the preferences of an app and a desktop setting. Rollback undoes the
// preferences and the packages of that run, revert undoes its desktop setting, and each
// leaves the record of the other whole, in either order.
func TestARunWithPreferencesAndADesktopSettingIsUndoneInEitherOrder(t *testing.T) {
	for _, revertFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "rollback first", true: "revert first"}[revertFirst], func(t *testing.T) {
			withBothKinds(t, func(h bothKinds) {
				preview := h.apply(t, true)
				if app, clock := h.statuses(t, preview); app != "planned" || clock != string(planner.StatusPlanned) || preview.Outcome != "preview" {
					t.Fatalf("preview: preferences %s, desktop %s, outcome %s", app, clock, preview.Outcome)
				}
				h.want(t, "preview", editorUnwritten, "absent")

				result := h.apply(t, false)
				if app, clock := h.statuses(t, result); app != "applied" || clock != string(planner.StatusRestored) || result.Outcome != "complete" {
					t.Fatalf("apply: preferences %s, desktop %s, outcome %s, warnings %+v", app, clock, result.Outcome, result.Warnings)
				}
				h.want(t, "apply", editorWritten, "false")
				if !h.flatpak.installed["org.example.Editor"] {
					t.Fatal("apply did not install the app")
				}

				rollback := func() {
					clock := h.shown()
					if envErr := h.rollback(result.StateRunID); envErr != nil {
						t.Fatalf("rollback: %+v", envErr)
					}
					h.want(t, "rollback", editorUnwritten, clock)
					if h.flatpak.installed["org.example.Editor"] {
						t.Error("rollback kept the app of the run")
					}
				}
				revert := func() {
					preferences, err := os.ReadFile(h.editor)
					if err != nil {
						t.Fatal(err)
					}
					data := revertData(t, RevertFlags{})
					if data.RevertCount != 1 || data.PendingCount != 0 || data.KeptCount != 0 || data.Outcome != "complete" || data.Results[0].TargetPath != h.desktopTarget.Identity() {
						t.Fatalf("revert = %+v", data)
					}
					h.want(t, "revert", string(preferences), "absent")
				}
				if revertFirst {
					revert()
					rollback()
				} else {
					rollback()
					revert()
				}
				h.want(t, "both", editorUnwritten, "absent")
				if envErr := h.rollback(result.StateRunID); envErr == nil || envErr.Code != envelope.ErrGenerationNotFound {
					t.Errorf("a second rollback = %+v", envErr)
				}
				if data := revertData(t, RevertFlags{}); data.RevertCount != 0 || len(data.Results) != 0 {
					t.Errorf("a second revert = %+v", data)
				}
			})
		})
	}
}

// One kind that cannot be written stops only itself: the result names it, the outcome is
// partial, and the other kind is applied and can be undone.
func TestOneBlockedKindOfSettingLeavesTheOtherAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		block                func(t *testing.T, h bothKinds)
		preferences, clock   string // status and reason of each kind
		editorText, setting  string // what is there after the apply
		undoneClock, blocked string // the setting after the undo, and what the result names
	}{
		"the desktop refuses": {
			block: func(_ *testing.T, h bothKinds) {
				h.desktop.plan = desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key").Fix("ask the administrator to remove the lock")
			},
			preferences: "applied", clock: "skipped desktop_change_refused", editorText: editorWritten, setting: "absent", undoneClock: "absent",
		},
		"an interrupted restore holds the desktop setting": {
			block: func(t *testing.T, h bothKinds) {
				h.restoreRun(t, "apply-interrupted", []configrestore.Action{h.desktopAction(true)})
				h.interrupt(t)
				h.desktop.plan = desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key").Fix("ask the administrator to remove the lock")
			},
			preferences: "applied", clock: "skipped recovery_required", editorText: editorWritten, setting: "true", undoneClock: "true",
		},
		"the app runs": {
			block: func(t *testing.T, _ bothKinds) {
				load, observed := loadPlacementCatalogFn, settingProcesses
				t.Cleanup(func() { loadPlacementCatalogFn, settingProcesses = load, observed })
				loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
					catalog, err := load(root)
					if err != nil {
						return nil, err
					}
					editor := catalog["apps.editor"]
					editor.PortableSettingsRequireAppClosed = true
					variant := editor.Platforms["linux"]
					variant.Matches.Exe = []string{"editor"}
					editor.Platforms["linux"] = variant
					return catalog, nil
				}
				settingProcesses = processes("editor")
			},
			preferences: "skipped app_running", clock: "restored", editorText: editorUnwritten, setting: "false", undoneClock: "absent",
		},
		"the settings file of the app does not parse": {
			block: func(t *testing.T, h bothKinds) {
				if err := os.WriteFile(h.editor, []byte("{\"wrap\": "), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			preferences: "failed setting_unreadable", clock: "restored", editorText: "{\"wrap\": ", setting: "false", undoneClock: "absent",
		},
	} {
		t.Run(name, func(t *testing.T) {
			withBothKinds(t, func(h bothKinds) {
				tc.block(t, h)
				result := h.apply(t, false)
				if app, clock := h.statuses(t, result); app != tc.preferences || clock != tc.clock || result.Outcome != "partial" {
					t.Fatalf("apply: preferences %q, desktop %q, outcome %s; want %q, %q, partial", app, clock, result.Outcome, tc.preferences, tc.clock)
				}
				h.want(t, "apply", tc.editorText, tc.setting)

				if tc.preferences == "applied" {
					if envErr := h.rollback(result.StateRunID); envErr != nil {
						t.Fatalf("rollback: %+v", envErr)
					}
					h.want(t, "rollback", editorUnwritten, tc.undoneClock)
					return
				}
				if data := revertData(t, RevertFlags{}); data.RevertCount != 1 || data.Outcome != "complete" {
					t.Fatalf("revert = %+v", data)
				}
				h.want(t, "revert", tc.editorText, tc.undoneClock)
			})
		})
	}
}

// A damaged record of one kind stops only the undo of that kind. The restore finished, so
// its record holds no preference and no app.
func TestADamagedUndoRecordOfEitherKind(t *testing.T) {
	t.Run("record of the preferences", func(t *testing.T) {
		withBothKinds(t, func(h bothKinds) {
			result := h.apply(t, false)
			backup, err := settingsBackup(result.StateRunID, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(backup, []byte("[]"), 0o600); err != nil {
				t.Fatal(err)
			}
			if envErr := h.rollback(result.StateRunID); envErr == nil || envErr.Code != envelope.ErrRollbackFailed {
				t.Fatalf("rollback over a damaged record = %+v", envErr)
			}
			h.want(t, "refused rollback", editorWritten, "false")
			if !h.flatpak.installed["org.example.Editor"] {
				t.Error("the refused rollback removed the app")
			}
			if data := revertData(t, RevertFlags{}); data.RevertCount != 1 || data.Outcome != "complete" {
				t.Fatalf("revert = %+v", data)
			}
			h.want(t, "revert", editorWritten, "absent")
		})
	})
	t.Run("record of the desktop setting", func(t *testing.T) {
		withBothKinds(t, func(h bothKinds) {
			result := h.apply(t, false)
			journals, err := filepath.Glob(filepath.Join(h.stateDir, "config-restore", "v1", "transactions", "*", "journal", "intent.json"))
			if err != nil || len(journals) != 1 || os.WriteFile(journals[0], []byte("{"), 0o600) != nil {
				t.Fatalf("journals = %q, %v", journals, err)
			}
			if _, envErr := RunRevert(RevertFlags{}); envErr == nil {
				t.Fatal("revert read a damaged record")
			}
			h.want(t, "refused revert", editorWritten, "false")
			if envErr := h.rollback(result.StateRunID); envErr != nil {
				t.Fatalf("rollback beside a damaged record = %+v", envErr)
			}
			h.want(t, "rollback", editorUnwritten, "false")
			if h.flatpak.installed["org.example.Editor"] {
				t.Error("the rollback left the app")
			}
		})
	})
}

// An interrupted restore of files that cannot be undone stops the settings step before
// the preferences of the app are written, so there is nothing to undo.
func TestAnInterruptedRestoreOfFilesStopsThePreferencesToo(t *testing.T) {
	withBothKinds(t, func(h bothKinds) {
		held, content := h.holdFile(t, "damaged record")
		_, envErr := RunApply(ApplyFlags{Manifest: h.manifest, EnableRestore: true, NoBootstrap: true})
		if envErr == nil || envErr.Code != envelope.ErrRestoreFailed {
			t.Fatalf("apply = %+v", envErr)
		}
		h.want(t, "refused apply", editorUnwritten, "absent")
		h.wantFile(t, held, content)
	})
}

// Whole files go to the copy that is there, and an interrupted restore can hold that file
// beside a desktop setting. The check for held targets sees the file of the copy, not the
// one that the bundle names, so an apply leaves it for the recovery.
func TestWholeFilesOfTheInstalledCopyWaitForAnInterruptedRestore(t *testing.T) {
	const personal, held, carried = ".config/Code/User/settings.json", `{"editor.tabSize":8}`, `{"editor.tabSize":3}`
	for _, refused := range []bool{true, false} {
		t.Run(map[bool]string{true: "the desktop refuses", false: "the desktop allows"}[refused], func(t *testing.T) {
			withShippedCatalog(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
				fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"code": true}})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"older-bundle","apps":[{"id":"vscode","refs":{"windows":"Microsoft.VisualStudioCode"}}],
			"restore":[{"type":"copy","source":"./configs/vscode/settings.json","target":"%APPDATA%\\Code\\User\\settings.json","optional":true,"fromModule":"apps.vscode"}]}`)
			putHome(t, filepath.Dir(mf), map[string]string{"configs/vscode/settings.json": carried})
			f := newPendingRevertFixture(t)
			putHome(t, home, map[string]string{personal: `{"editor.tabSize":4}`})
			f.restoreRun(t, "apply-interrupted", []configrestore.Action{
				{Kind: configrestore.ActionCopy, Strategy: "copy", Source: f.file(t, "held.json", held), Target: filepath.Join(home, personal), SourceMode: 0o600, SnapshotRequired: true},
				f.desktopAction(true),
			})
			f.interrupt(t)
			status, reason, outcome, text, clock := planner.StatusRestored, "", "complete", carried, "absent"
			if refused {
				f.desktop.plan = desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key").Fix("ask the administrator to remove the lock")
				status, reason, outcome, text, clock = planner.StatusSkipped, "recovery_required", "partial", held, "true"
			}
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, envErr := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true, NoBootstrap: true})
				if envErr != nil {
					t.Fatalf("RunApply: %+v", envErr)
				}
				result, got := raw.(*ApplyResult), ""
				if len(result.ConfigResolutions) != 1 {
					t.Fatalf("configuration = %+v", result.ConfigResultFields)
				}
				if set := result.ConfigResolutions[0]; set.Reason != nil {
					got = set.Reason.String()
				}
				if result.ConfigResolutions[0].Status != status || got != reason || result.Outcome != outcome {
					t.Errorf("status %s, reason %q, outcome %s; want %s, %q, %s", result.ConfigResolutions[0].Status, got, result.Outcome, status, reason, outcome)
				}
			})
			f.wantFile(t, filepath.Join(home, personal), text)
			if f.shown() != clock {
				t.Errorf("the desktop setting is %s, want %s", f.shown(), clock)
			}
		})
	}
}
