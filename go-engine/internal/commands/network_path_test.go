// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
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
