// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// The folder of an app can have its version in the name. The plan, a preview and a run find the same.
func TestManualAppInAFolderWithAVersion(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MANUAL_TEST_DIR", root)
	for _, folder := range []string{"Example Studio 2024", "Example Tool [x64]", "Example Tool x", "Example Reader [v2]/Bin5"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, folder, "app.exe"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct{ path, found string }{
		{"Example Studio*/app.exe", "Example Studio 2024/app.exe"},
		{"Example Studio 202?/app.exe", "Example Studio 2024/app.exe"},
		{"Example Studio*/other.exe", ""},
		{"Another Studio*/app.exe", ""},
		{"Example Tool [x64]/app.exe", "Example Tool [x64]/app.exe"},
		{"Example Tool [x86]/app.exe", ""}, // brackets are no wildcard, so "Example Tool x" is another name
		{"Example Reader [v2]/Bin*/app.exe", "Example Reader [v2]/Bin5/app.exe"},
		{"Example Reader [v?]/Bin*/app.exe", "Example Reader [v2]/Bin5/app.exe"},
		{"Example Reader [v[0-9]]/Bin[0-9]/app.exe", "Example Reader [v2]/Bin5/app.exe"},
		{"Example Reader [v]/Bin*/app.exe", ""},
	} {
		path := "$MANUAL_TEST_DIR/" + test.path
		app := manifest.App{ID: "studio", Manual: &manifest.ManualApp{VerifyPath: path}}
		plan, err := planner.ComputePlan(&manifest.Manifest{Apps: []manifest.App{app}}, &mockDriver{})
		if err != nil {
			t.Fatal(err)
		}
		if got := plan.Actions[0].CurrentStatus == "present"; got != (test.found != "") {
			t.Errorf("%s: the plan says %s", test.path, plan.Actions[0].CurrentStatus)
		}
		for _, preview := range []bool{true, false} {
			found, exists, onShare, err := lookForManualApp(app, preview, newMacLook())
			if err != nil || onShare || exists != (test.found != "") {
				t.Errorf("%s, preview %v: exists %v, on a share %v, %v", test.path, preview, exists, onShare, err)
			}
			if exists && filepath.Clean(found) != filepath.Join(root, filepath.FromSlash(test.found)) {
				t.Errorf("%s was found at %s", test.path, found)
			}
		}
	}
}
