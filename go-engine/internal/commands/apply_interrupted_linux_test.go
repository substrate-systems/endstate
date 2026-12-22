// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// interruptedKDE is a machine on which an apply of the KDE value died before it finished:
// kwinrc holds the restored value and the journal says how to undo it.
type interruptedKDE struct {
	repo, bundle string
	plasma       *kconfigtest.Session
}

func newInterruptedKDE(t *testing.T) interruptedKDE {
	t.Helper()
	repo := kdeRepo(t)
	source := kconfigtest.New(t)
	source.Write("kwinrc", kdeUserFile("false"))
	useKDE(source)
	k := interruptedKDE{repo: repo, bundle: capturedBundle(t, repo, kdeModuleID), plasma: kconfigtest.New(t)}

	k.plasma.Write("kwinrc", kdeUserFile("true"))
	useKDE(k.plasma)
	t.Setenv("HOME", k.plasma.Home)
	t.Setenv("XDG_CONFIG_HOME", k.plasma.Config)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	if result, err, _ := k.apply(t, k.bundle); err != nil || result.ConfigResolutions[0].Status != planner.StatusRestored {
		t.Fatalf("apply: %+v %+v", result, err)
	}
	markers, err := filepath.Glob(filepath.Join(repo, "state", "config-restore", "v1", "transactions", "*", "journal", "terminal-*.json"))
	if err != nil || len(markers) != 1 {
		t.Fatalf("terminal records = %q, %v", markers, err)
	}
	if err := os.Remove(markers[0]); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k interruptedKDE) apply(t *testing.T, path string) (*ApplyResult, *envelope.Error, string) {
	t.Helper()
	return k.run(t, ApplyFlags{Manifest: path})
}

func (k interruptedKDE) run(t *testing.T, flags ApplyFlags) (*ApplyResult, *envelope.Error, string) {
	t.Helper()
	flags.EnableRestore, flags.NoBootstrap, flags.Events = true, true, "jsonl"
	var raw interface{}
	var applyErr *envelope.Error
	events := captureStderr(t, func() {
		raw, applyErr = RunApply(flags)
	})
	result, ok := raw.(*ApplyResult)
	if !ok {
		t.Fatalf("no apply result: %+v %+v\n%s", raw, applyErr, events)
	}
	return result, applyErr, events
}

// manifest writes a manifest beside a file that would replace the whole kwinrc.
func (k interruptedKDE) manifest(t *testing.T, mf manifest.Manifest) string {
	t.Helper()
	dir := t.TempDir()
	mf.Name = "lane"
	body, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "manifest.jsonc")
	for file, content := range map[string]string{path: string(body), filepath.Join(dir, "kwinrc"): "[Windows]\nReplaced=true\n", filepath.Join(dir, "other"): "other\n"} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// An interrupted restore that recovery cannot undo yet still owns its targets. A lane
// that wrote over one would make the next recovery take that write for the person's
// choice, and the state before the restore would be lost. The preview says the same.
func TestNoApplyLaneWritesOverAnInterruptedRestore(t *testing.T) {
	for name, lane := range map[string]struct {
		manifest func(*testing.T, interruptedKDE) string
		status   planner.TerminalStatus // of the config set, when the lane has one
	}{
		"config set": {func(_ *testing.T, k interruptedKDE) string { return k.bundle }, planner.StatusSkipped},
		"module restore of an older bundle": {func(t *testing.T, k interruptedKDE) string {
			return k.manifest(t, manifest.Manifest{Version: 1, Restore: []manifest.RestoreEntry{
				{Type: "copy", Source: "kwinrc", Target: k.plasma.Path("kwinrc"), FromModule: "apps.kwin"},
			}})
		}, planner.StatusSkipped},
		"inline restore": {func(t *testing.T, k interruptedKDE) string {
			return k.manifest(t, manifest.Manifest{Version: 1, Restore: []manifest.RestoreEntry{
				{Type: "copy", Source: "kwinrc", Target: k.plasma.Path("kwinrc")},
			}})
		}, ""},
		"Home Manager": {func(t *testing.T, k interruptedKDE) string {
			backend := &expectationHomeBackend{output: builtActivation(t, useFakeHomeStore(t), ".config/kwinrc"), targets: []string{k.plasma.Path("kwinrc")}}
			newRealizerFn = func() (realizer.Realizer, error) { return backend, nil }
			t.Cleanup(func() {
				if backend.homeObservation.Generation != 0 {
					t.Error("the activation ran")
				}
			})
			return k.manifest(t, manifest.Manifest{Version: 1, HomeManager: &manifest.HomeManagerConfig{Flake: "path:/fixture#profile"}})
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			k := newInterruptedKDE(t)
			path := lane.manifest(t, k)
			// A preview sees the lock. Only the write shows that the writer tool is missing.
			for _, step := range []struct {
				cause  string
				dryRun bool
			}{{"Remove the lock", true}, {"Remove the lock", false}, {"kwriteconfig6", false}} {
				if name == "config set" && step.cause == "Remove the lock" {
					continue // the detection of its target refuses the lock already
				}
				system := map[string]string{"Remove the lock": "[Windows][$i]\n"}[step.cause]
				k.plasma.WriteSystem("kwinrc", system)
				k.plasma.MissingTool["kwriteconfig6"] = step.cause == "kwriteconfig6"
				result, applyErr, events := k.run(t, ApplyFlags{Manifest: path, DryRun: step.dryRun})
				if got := k.plasma.Content("kwinrc"); got != kdeUserFile("false") {
					t.Fatalf("%+v: the lane wrote over the held setting: %q", step, got)
				}
				body, err := json.Marshal([]interface{}{result, applyErr})
				if err != nil {
					t.Fatal(err)
				}
				for where, text := range map[string]string{"result": string(body), "events": events} {
					for _, want := range []string{"recovery_required", "An earlier restore was interrupted", step.cause, "un the command again."} {
						if !strings.Contains(text, want) {
							t.Errorf("%+v: the %s do not say %q: %s", step, where, want, text)
						}
					}
				}
				if result.Outcome != "partial" {
					t.Errorf("%+v: outcome = %q", step, result.Outcome)
				}
				if lane.status != "" && (len(result.ConfigResolutions) != 1 || result.ConfigResolutions[0].Status != lane.status) {
					t.Fatalf("%+v: resolutions = %+v", step, result.ConfigResolutions)
				}
			}

			k.plasma.MissingTool["kwriteconfig6"] = false
			if data := revertData(t, RevertFlags{}); data.Outcome != "complete" || data.PendingCount != 0 || data.RevertedRestoreRunID != nil || data.RevertCount != 1 {
				t.Fatalf("revert after the refusal = %+v", data)
			}
			if got := k.plasma.Content("kwinrc"); got != kdeUserFile("true") {
				t.Fatalf("recovery left %q", got)
			}
		})
	}
}

// Another file beside the held setting is no conflict, and the apply names the restore
// that it did not touch.
func TestApplyRestoresOtherTargetsBesideAnInterruptedRestore(t *testing.T) {
	k := newInterruptedKDE(t)
	other := k.plasma.Path("other")
	path := k.manifest(t, manifest.Manifest{Version: 1, Restore: []manifest.RestoreEntry{{Type: "copy", Source: "other", Target: other}}})
	k.plasma.MissingTool["kwriteconfig6"] = true
	result, applyErr, events := k.apply(t, path)
	if data, err := os.ReadFile(other); applyErr != nil || err != nil || string(data) != "other\n" {
		t.Fatalf("other file %q, %v, result %+v %+v", data, err, result, applyErr)
	}
	if !strings.Contains(events, `"event":"error"`) || !strings.Contains(events, "An earlier restore was interrupted") {
		t.Fatalf("events do not name the interrupted restore: %s", events)
	}
}

// The recovery that an apply finishes leaves a value that the person changed after the
// interruption. The apply says so, because nothing names that value later.
func TestApplyNamesTheSettingThatItsRecoveryKept(t *testing.T) {
	const want = "Changed after the restore, so it stays as it is"
	entries := []manifest.RestoreEntry{{Type: "copy", Source: "other", Target: "${env:HOME}/other"}}
	for name, run := range map[string]func(*testing.T, interruptedKDE, string) ([]CommandWarning, string){
		"apply": func(t *testing.T, k interruptedKDE, path string) ([]CommandWarning, string) {
			result, err, events := k.apply(t, path)
			if err != nil {
				t.Fatal(err)
			}
			return result.Warnings, events
		},
		"restore": func(t *testing.T, k interruptedKDE, path string) ([]CommandWarning, string) {
			var raw interface{}
			var err *envelope.Error
			events := captureStderr(t, func() {
				raw, err = RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, Events: "jsonl"})
			})
			if err != nil {
				t.Fatal(err)
			}
			return raw.(*RestoreData).Warnings, events
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := newInterruptedKDE(t)
			k.plasma.Write("kwinrc", kdeUserFile("absent"))
			warnings, events := run(t, k, k.manifest(t, manifest.Manifest{Version: 1, Restore: entries}))
			if got := k.plasma.Content("kwinrc"); got != kdeUserFile("absent") {
				t.Fatalf("recovery replaced the later value: %q", got)
			}
			warnings = slices.DeleteFunc(warnings, func(w CommandWarning) bool { return w.Code != "setting_conflict" })
			if len(warnings) != 1 || !strings.Contains(warnings[0].Message, "ElectricBorderMaximize") ||
				!strings.Contains(warnings[0].Message, "changed after the restore, so it stays as it is") {
				t.Errorf("warnings = %+v", warnings)
			}
			if !strings.Contains(events, `"setting_conflict"`) || !strings.Contains(events, want) {
				t.Errorf("events = %s", events)
			}
		})
	}
}
