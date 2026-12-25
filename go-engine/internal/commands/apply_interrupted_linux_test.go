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

// declareHomeStep gives a preview the settings that the engine renders itself, the only Home
// Manager configuration that it evaluates, and an apply a configuration of the setup.
func declareHomeStep(t *testing.T, path string, dryRun bool) {
	t.Helper()
	home := map[string]any{"flake": "path:/fixture#profile"}
	if dryRun {
		home = map[string]any{"settings": map[string]any{"direnv": map[string]any{"enable": true}}}
	}
	declareInManifest(t, path, map[string]any{"homeManager": home})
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
				if name == "Home Manager" {
					declareHomeStep(t, path, step.dryRun)
				}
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

// An apply whose only configuration is Home Manager passes an interrupted restore of
// files that its build does not write, also when they cannot be undone. A build that
// writes one is refused, and an apply that restores files itself still stops.
func TestApplyOfHomeManagerAlonePassesAnInterruptedRestoreOfOtherFiles(t *testing.T) {
	for name, test := range map[string]struct {
		hold, leaf string
		direct     []string
		refused    []string // what the refusal says, in either run
		live       []string // what only the live run says; with no refused, only it refuses
	}{
		"other file":                       {hold: "edited", leaf: ".bashrc"},
		"same file":                        {hold: "edited", leaf: "held/settings.json"}, // its earlier content is in the history
		"other file, read-only folder":     {hold: "read-only folder", leaf: ".bashrc"},
		"same file, read-only folder":      {hold: "read-only folder", leaf: "held/settings.json", live: []string{"Check that Endstate can read and write ", "/held/settings.json and its folder ", "/held, and that the disk is not full."}},
		"other file beside inline restore": {hold: "read-only folder", leaf: ".bashrc", direct: []string{"direct"}, live: []string{packagesOnlyNote}},
		"other file, damaged record":       {hold: "damaged record", leaf: ".bashrc"},
		"same file, damaged record":        {hold: "damaged record", leaf: "held/settings.json", refused: []string{"Endstate cannot use its restore records in ", "put it back from a backup"}},
		"record without its files": {hold: "record without its files", leaf: ".bashrc", live: []string{packagesOnlyNote},
			refused: []string{"so it does not know what an interrupted restore wrote.", "put it back from a backup", "move that folder to another place"}},
		"damaged finished record": {hold: "damaged finished record", leaf: "held/settings.json"},
		"stray file":              {hold: "stray file", leaf: ".bashrc"},
	} {
		for _, dryRun := range []bool{true, false} {
			f := newPendingRevertFixture(t)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			t.Setenv("HOME", f.repoRoot)
			f.file(t, "payload", "restored")
			target, content := f.holdFile(t, test.hold)
			backend := &expectationHomeBackend{
				output: builtActivation(t, useFakeHomeStore(t), test.leaf), targets: []string{filepath.Join(f.repoRoot, test.leaf)},
			}
			var direct []string
			for _, leaf := range test.direct {
				direct = append(direct, filepath.Join(f.repoRoot, leaf))
			}
			_, err := applyHomeBesideDirectRestores(t, f.repoRoot, backend, dryRun, direct...)
			wants, refused := test.refused, test.refused != nil
			if !dryRun {
				wants, refused = append(slices.Clone(wants), test.live...), refused || test.live != nil
			}
			if refused {
				assertBlockedActivation(t, err, planner.ReasonRecoveryRequired.String())
				wantRefusal(t, err, wants...)
				if dryRun && strings.Contains(err.Message, packagesOnlyNote) {
					t.Errorf("%s: the dry run says that it handled packages: %q", name, err.Message)
				}
			} else if err != nil {
				t.Fatalf("%s, dry run %v: %+v", name, dryRun, err)
			}
			if active := backend.homeObservation.Generation != 0; active != (!dryRun && !refused) {
				t.Fatalf("%s, dry run %v: the activation ran: %v", name, dryRun, active)
			}
			if test.hold == "stray file" && !dryRun {
				content = "before" // nothing stopped the recovery
			}
			f.wantFile(t, target, content)
		}
	}
}

// A config set reads and writes files of its own choice, so an apply with one stops at an
// interrupted restore of files that cannot be undone, whatever Home Manager writes.
func TestApplyOfAConfigSetBesideHomeManagerStopsAtAnInterruptedRestoreOfFiles(t *testing.T) {
	repo := kdeRepo(t)
	source := kconfigtest.New(t)
	source.Write("kwinrc", kdeUserFile("false"))
	useKDE(source)
	path := capturedBundle(t, repo, kdeModuleID)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var mf map[string]any
	if err := json.Unmarshal(content, &mf); err != nil {
		t.Fatal(err)
	}
	mf["homeManager"] = map[string]any{"flake": "path:/fixture#profile"}
	if content, err = json.Marshal(mf); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	plasma := kconfigtest.New(t)
	plasma.Write("kwinrc", kdeUserFile("true"))
	t.Setenv("HOME", plasma.Home)
	t.Setenv("XDG_CONFIG_HOME", plasma.Config)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	f := newPendingRevertFixture(t)
	f.repoRoot, f.stateDir = repo, filepath.Join(repo, "state")
	resolveRepoRootFn = func() string { return repo }
	target, edited := f.holdFile(t, "damaged record")
	useKDE(plasma)
	backend := &expectationHomeBackend{output: builtActivation(t, useFakeHomeStore(t), ".bashrc"), targets: []string{filepath.Join(plasma.Home, ".bashrc")}}
	newRealizerFn = func() (realizer.Realizer, error) { return backend, nil }

	_, applyErr, _ := interruptedKDE{repo: repo, plasma: plasma}.apply(t, path)
	assertBlockedActivation(t, applyErr, planner.ReasonRecoveryRequired.String())
	if got := plasma.Content("kwinrc"); got != kdeUserFile("true") || backend.homeObservation.Generation != 0 {
		t.Fatalf("the apply went on: %q, activation %d", got, backend.homeObservation.Generation)
	}
	f.wantFile(t, target, edited)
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
