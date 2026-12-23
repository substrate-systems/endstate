// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// manualToolOnShare returns a manifest whose manual app names an existing file in
// the form of a network path. A lookup would find the file outside Windows, which
// has no such name for a local file; there the path has no server.
func manualToolOnShare(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := "/" + file
	if runtime.GOOS == "windows" {
		path = `\\server.invalid\share\tool.exe`
	}
	return `{"version": 1, "name": "demo", "apps": [
  {"id": "tool", "manual": {"verifyPath": ` + strconv.Quote(path) + `, "instructions": "Install it"}}
]}`
}

func TestRunPlan_LeavesANetworkVerifyPathUnchecked(t *testing.T) {
	withMockDriver(&mockDriver{}, func() {
		plan := planForRows(t, manualToolOnShare(t))
		if len(plan.Actions) != 1 {
			t.Fatalf("actions = %+v, want one", plan.Actions)
		}
		got := plan.Actions[0]
		if got.CurrentStatus != driver.StatusSkipped || got.PlannedAction != "skip" || got.Reason != restore.ReasonNetworkPathNotChecked {
			t.Errorf("action = %+v, want skipped, skip, %s", got, restore.ReasonNetworkPathNotChecked)
		}
		if plan.Plan.Skipped != 1 || plan.Plan.ToInstall != 0 || plan.Plan.AlreadyPresent != 0 {
			t.Errorf("summary = %+v, want one skipped app", plan.Plan)
		}
	})
}

func TestRunApply_PreviewLeavesANetworkVerifyPathUnchecked(t *testing.T) {
	path := writeTempManifest(t, manualToolOnShare(t))
	mf, envErr := loadManifest(path)
	if envErr != nil {
		t.Fatalf("loadManifest: %+v", envErr)
	}
	flags := ApplyFlags{Manifest: path, DryRun: true}
	for name, preview := range map[string]func() (interface{}, *envelope.Error){
		"driver lanes": func() (raw interface{}, envErr *envelope.Error) {
			withMockDriver(&mockDriver{}, func() { raw, envErr = RunApply(flags) })
			return raw, envErr
		},
		"realizer lane": func() (interface{}, *envelope.Error) {
			return runApplyRealizer(flags, mf, &fakeRealizer{}, noopEmitter(), "preview", nil, nil, nil, nil, nil)
		},
		"without a realizer": func() (interface{}, *envelope.Error) {
			return runApplyBrewOnly(flags, mf, mf.Apps, nil, nil, noopEmitter(), "preview", nil, nil, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw, envErr := preview()
			if envErr != nil {
				t.Fatalf("apply: %+v", envErr)
			}
			result := raw.(*ApplyResult)
			if len(result.Actions) != 1 {
				t.Fatalf("actions = %+v, want one", result.Actions)
			}
			got := result.Actions[0]
			if got.Status != driver.StatusSkipped || got.Reason != restore.ReasonNetworkPathNotChecked || got.Manual == nil {
				t.Errorf("action = %+v, want skipped with %s and the manual steps", got, restore.ReasonNetworkPathNotChecked)
			}
			if result.Summary.Skipped != 1 {
				t.Errorf("summary = %+v, want one skipped app", result.Summary)
			}
		})
	}
}

// The run itself looks, so a manual app that is there counts as present.
func TestRunApply_ARunChecksANetworkVerifyPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a local file has no network name here")
	}
	withMockDriver(&mockDriver{}, func() {
		raw, envErr := RunApply(ApplyFlags{Manifest: writeTempManifest(t, manualToolOnShare(t))})
		if envErr != nil {
			t.Fatalf("RunApply: %+v", envErr)
		}
		if got := raw.(*ApplyResult).Actions; len(got) != 1 || got[0].Status != driver.StatusPresent {
			t.Errorf("actions = %+v, want one present app", got)
		}
	})
}

// A restore preview lists an entry on a network share as planned and says that it
// did not check it.
func TestRunRestore_PreviewNamesAnUncheckedNetworkTarget(t *testing.T) {
	dir := t.TempDir()
	content := []byte(`{}`)
	for _, name := range []string{"a.json", "there.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	target := "/" + filepath.Join(dir, "there.json")
	if runtime.GOOS == "windows" {
		target = `\\server.invalid\share\there.json`
	}
	path := filepath.Join(dir, "demo.jsonc")
	text := `{"version": 1, "name": "demo", "apps": [], "restore": [
  {"type": "copy", "source": "./a.json", "target": ` + strconv.Quote(target) + `}
]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, envErr := RunRestore(RestoreFlags{Manifest: path, EnableRestore: true, DryRun: true})
	if envErr != nil {
		t.Fatalf("RunRestore: %+v", envErr)
	}
	got := raw.(*RestoreData).Results
	if len(got) != 1 || got[0].Status != "restored" || got[0].Reason != restore.ReasonNetworkPathNotChecked {
		t.Errorf("results = %+v, want one restored with %s", got, restore.ReasonNetworkPathNotChecked)
	}
}

// checksOnShare returns a manifest with two checks of its own that name existing files in
// the form of a network path, as manualToolOnShare does, and those two paths.
func checksOnShare(t *testing.T) (text string, paths []string) {
	t.Helper()
	paths = []string{`\\server.invalid\share\settings.json`, `\\server.invalid\share\tool.exe`}
	if runtime.GOOS != "windows" {
		for i, name := range []string{"settings.json", "tool"} {
			file := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(file, []byte("x"), 0o700); err != nil {
				t.Fatal(err)
			}
			paths[i] = "/" + file
		}
	}
	return `{"version": 1, "name": "demo", "apps": [], "verify": [
  {"type": "file-exists", "path": ` + strconv.Quote(paths[0]) + `},
  {"type": "command-exists", "command": ` + strconv.Quote(paths[1]) + `}
]}`, paths
}

// A check of a path on a network share belongs to no module, so a restore filter without
// the reserved word leaves it out and says so.
func TestRunVerify_AFilterLeavesChecksOnANetworkShareOut(t *testing.T) {
	text, paths := checksOnShare(t)
	manifestPath := writeTempManifest(t, text)
	verify := func(filter string) (interface{}, *envelope.Error) {
		return RunVerify(VerifyFlags{Manifest: manifestPath, RestoreFilter: filter})
	}
	lanes := map[string]func(filter string) (interface{}, *envelope.Error){
		"driver lanes": func(filter string) (raw interface{}, envErr *envelope.Error) {
			withMockDriver(&mockDriver{}, func() { raw, envErr = verify(filter) })
			return raw, envErr
		},
		"realizer lane": func(filter string) (raw interface{}, envErr *envelope.Error) {
			withRealizerAndBrew(&fakeRealizer{}, nil, func() { raw, envErr = verify(filter) })
			return raw, envErr
		},
		"rebuild": func(filter string) (raw interface{}, envErr *envelope.Error) {
			withMockDriver(&mockDriver{}, func() {
				raw, envErr = RunRebuild(RebuildFlags{From: manifestPath, Confirm: true, RestoreFilter: filter})
			})
			if envErr != nil {
				return nil, envErr
			}
			return raw.(*RebuildResult).Verify, nil
		},
	}
	for name, run := range lanes {
		t.Run(name, func(t *testing.T) {
			raw, envErr := run("apps.demo")
			if envErr != nil {
				t.Fatalf("verify: %+v", envErr)
			}
			result := raw.(*VerifyResult)
			if len(result.Results) != 2 || result.Summary.Skipped != 2 || result.Summary.Pass+result.Summary.Fail != 0 {
				t.Fatalf("results = %+v, summary = %+v; want two skipped checks", result.Results, result.Summary)
			}
			for i, item := range result.Results {
				if item.Status != driver.StatusSkipped || item.Reason != restore.ReasonNetworkPathNotChecked || !strings.Contains(item.Message, paths[i]) {
					t.Errorf("item = %+v, want skipped with %s and %s", item, restore.ReasonNetworkPathNotChecked, paths[i])
				}
			}
			if runtime.GOOS == "windows" {
				return // a local file has no network name here
			}
			for _, filter := range []string{"", "apps.demo,_manifest"} {
				raw, envErr := run(filter)
				if envErr != nil {
					t.Fatalf("verify with filter %q: %+v", filter, envErr)
				}
				if got := raw.(*VerifyResult).Summary; got.Pass != 2 || got.Skipped != 0 {
					t.Errorf("filter %q: summary = %+v, want two checks that pass", filter, got)
				}
			}
		})
	}
}

// A run without a restore leaves the checks of paths on a network share out as well.
func TestRunVerify_NoRestoreLeavesChecksOnANetworkShareOut(t *testing.T) {
	text, _ := checksOnShare(t)
	manifestPath := writeTempManifest(t, text)
	withMockDriver(&mockDriver{}, func() {
		raw, envErr := RunVerify(VerifyFlags{Manifest: manifestPath, NoRestore: true})
		if envErr != nil {
			t.Fatalf("verify: %+v", envErr)
		}
		if got := raw.(*VerifyResult).Summary; got.Skipped != 2 || got.Pass+got.Fail != 0 {
			t.Errorf("verify: summary = %+v, want two skipped checks", got)
		}
		raw, envErr = RunRebuild(RebuildFlags{From: manifestPath, NoRestore: true})
		if envErr != nil {
			t.Fatalf("rebuild: %+v", envErr)
		}
		if got := raw.(*RebuildResult).Verify.(*VerifyResult).Summary; got.Skipped != 2 || got.Pass+got.Fail != 0 {
			t.Errorf("rebuild: summary = %+v, want two skipped checks", got)
		}
	})
}

// A plan checks nothing of the verify part, and names each of its paths that a verify
// looks for on a network share.
func TestRunPlan_NamesTheChecksOnANetworkShare(t *testing.T) {
	text, paths := checksOnShare(t)
	withMockDriver(&mockDriver{}, func() {
		var got []CommandWarning
		plan := planForRows(t, text)
		if !slices.Equal(plan.NetworkPaths, paths) {
			t.Errorf("networkPaths = %q, want %q", plan.NetworkPaths, paths)
		}
		for _, warning := range plan.Warnings {
			if warning.Code == restore.ReasonNetworkPathNotChecked {
				got = append(got, warning)
			}
		}
		if len(got) != 1 || !strings.Contains(got[0].Message, paths[0]) || !strings.Contains(got[0].Message, paths[1]) {
			t.Errorf("warnings = %+v, want one that names %v", got, paths)
		}
	})
}
