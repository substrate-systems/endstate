// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/dconf/dconftest"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// homeDconfApply is one apply that selects the GNOME clock value (target session
// holds true, the capture holds false), an independent direct restore, a package
// and a Home Manager flake whose evaluation reports dconfKeys.
type homeDconfApply struct {
	manifest    string
	desktop     *dconftest.Session
	backend     *expectationHomeBackend
	independent string
}

func newHomeDconfApply(t *testing.T, dconfKeys []string) homeDconfApply {
	t.Helper()
	root := gnomeRepo(t)
	source := dconftest.New(t)
	source.Values[gnomeClockKey] = "false"
	extracted := capturedClock(t, root, source)

	desktop := dconftest.New(t)
	desktop.Values[gnomeClockKey] = "true"
	useDesktop(desktop)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("ENDSTATE_ROOT", t.TempDir())

	mf, err := manifest.LoadManifest(extracted)
	if err != nil {
		t.Fatal(err)
	}
	independent := filepath.Join(home, "independent")
	if err := os.WriteFile(filepath.Join(filepath.Dir(extracted), "independent-source"), []byte("restored\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mf.Apps = []manifest.App{nixApp("tool", "nixpkgs#tool")}
	mf.Restore = []manifest.RestoreEntry{{Type: "copy", Source: "independent-source", Target: independent}}
	mf.HomeManager = &manifest.HomeManagerConfig{Flake: "path:/fixture#profile"}
	body, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extracted, body, 0o600); err != nil {
		t.Fatal(err)
	}

	// The built activation links one unrelated file: dconf keys are not in it.
	unrelated := filepath.Join(home, "unrelated-leaf")
	backend := &expectationHomeBackend{output: builtActivation(t, useFakeHomeStore(t), "unrelated-leaf"), targets: []string{unrelated}, dconf: dconfKeys}
	backend.planDiff.ToAdd = []realizer.Installable{{ID: "tool", Ref: "nixpkgs#tool"}}
	backend.realizeResult = realizer.Result{Advanced: true, ToGeneration: 2}
	old := newRealizerFn
	newRealizerFn = func() (realizer.Realizer, error) { return backend, nil }
	t.Cleanup(func() { newRealizerFn = old })
	return homeDconfApply{manifest: extracted, desktop: desktop, backend: backend, independent: independent}
}

func (a homeDconfApply) run(t *testing.T, preview bool) (*ApplyResult, *envelope.Error, string) {
	t.Helper()
	if preview { // which evaluates only what the engine renders
		declareInManifest(t, a.manifest, map[string]any{"homeManager": map[string]any{"settings": map[string]any{"direnv": map[string]any{"enable": true}}}})
	}
	var raw interface{}
	var applyErr *envelope.Error
	events := captureStderr(t, func() {
		raw, applyErr = RunApply(ApplyFlags{Manifest: a.manifest, EnableRestore: true, NoBootstrap: true, DryRun: preview, Events: "jsonl"})
	})
	result, ok := raw.(*ApplyResult)
	if !ok {
		t.Fatalf("no apply result: %+v %+v", raw, applyErr)
	}
	return result, applyErr, events
}

// Home Manager loads its dconf.settings keys at every activation, which would
// overwrite a GNOME value that apply restored at the same key. Both owners must
// stay untouched before either writer runs, while packages and unrelated direct
// restores complete.
func TestApplyGnomeValueCollidesWithHomeManagerDconfSettings(t *testing.T) {
	for _, test := range []struct {
		name    string
		preview bool
	}{{"apply", false}, {"preview", true}} {
		t.Run(test.name, func(t *testing.T) {
			scenario := newHomeDconfApply(t, []string{gnomeClockKey})
			result, applyErr, events := scenario.run(t, test.preview)

			if applyErr == nil || applyErr.Code != envelope.ErrRestoreFailed || !strings.Contains(events, "target_collision") {
				t.Fatalf("collision not reported: error=%+v events=%s", applyErr, events)
			}
			if result.HomeManager == nil || result.HomeManager.Activated || scenario.backend.homeObservation.Generation != 0 || strings.Contains(events, "would_configure") {
				t.Fatalf("conflicting activation ran or was promised: %+v", result.HomeManager)
			}
			if scenario.desktop.Writes != 0 || clockValue(t, scenario.desktop) != "true" {
				t.Fatalf("conflicting GNOME value was written: writes=%d value=%s", scenario.desktop.Writes, clockValue(t, scenario.desktop))
			}
			blocked := 0
			for _, set := range result.ConfigResolutions {
				if set.Status == planner.StatusFailed && set.Reason != nil && *set.Reason == "target_collision" {
					blocked++
				}
			}
			if blocked != 1 || len(result.ConfigResolutions) != 1 {
				t.Fatalf("GNOME value was not the one blocked owner: %+v", result.ConfigResolutions)
			}
			independent, readErr := os.ReadFile(scenario.independent)
			if test.preview {
				if scenario.backend.realizeCalls != 0 || scenario.backend.built || !os.IsNotExist(readErr) {
					t.Fatalf("preview built, committed or wrote: built=%t calls=%d independent=%v", scenario.backend.built, scenario.backend.realizeCalls, readErr)
				}
				return
			}
			if readErr != nil || string(independent) != "restored\n" {
				t.Fatalf("independent restore lost: %q %v", independent, readErr)
			}
			history, err := provision.List()
			if scenario.backend.realizeCalls != 1 || result.Summary.Success != 1 || err != nil || len(history) != 1 || history[0].Native != "2" || history[0].HomeManager != nil {
				t.Fatalf("package outcome lost or activation fabricated: calls=%d summary=%+v history=%+v %v", scenario.backend.realizeCalls, result.Summary, history, err)
			}
		})
	}
}

// A different key in the same dconf directory, and an input that sets no dconf
// key, must not block: a claim by directory or by database would withhold both.
func TestApplyGnomeValueWithUnrelatedHomeManagerDconfKeysIsNotBlocked(t *testing.T) {
	for _, test := range []struct {
		name string
		keys []string
	}{
		{"another key of the same directory", []string{"/org/gnome/desktop/interface/clock-show-seconds"}},
		{"no dconf key", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario := newHomeDconfApply(t, test.keys)
			result, applyErr, events := scenario.run(t, false)

			if applyErr != nil || strings.Contains(events, "target_collision") {
				t.Fatalf("unrelated dconf settings blocked a writer: error=%+v events=%s", applyErr, events)
			}
			if result.HomeManager == nil || !result.HomeManager.Activated || scenario.backend.homeObservation.Generation != 1 {
				t.Fatalf("activation did not run: %+v", result.HomeManager)
			}
			if clockValue(t, scenario.desktop) != "false" {
				t.Fatalf("GNOME value was not restored: %s", clockValue(t, scenario.desktop))
			}
		})
	}
}
