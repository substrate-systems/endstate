// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// asSharePath returns file under a name that reads as a network path. Outside
// Windows the name still opens the file, so a lookup would show in the result.
// Windows has no such name for a local file; there the path has no server.
func asSharePath(file string) string {
	if runtime.GOOS == "windows" {
		return `\\server.invalid\share\` + filepath.Base(file)
	}
	return "/" + file
}

// A preview looks up no path on a network share. It lists the action as one that
// the run would carry out and says that it did not check it.
func TestRunRestore_PreviewLeavesNetworkPathsUnchecked(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "local.json")
	remote := filepath.Join(dir, "remote.json")
	for _, file := range []string{local, remote} {
		if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	share := asSharePath(remote)
	for name, test := range map[string]struct {
		action        RestoreAction
		targetExisted bool
	}{
		"source":               {RestoreAction{Type: "copy", Source: share, Target: local}, true},
		"target":               {RestoreAction{Type: "copy", Source: local, Target: share}, false},
		"optional source":      {RestoreAction{Type: "merge-json", Source: share, Target: local, Optional: true}, true},
		"folder to clean":      {RestoreAction{Type: "delete-glob", Target: asSharePath(dir), Pattern: "*.json"}, false},
		"registry file source": {RestoreAction{Type: "registry-import", Source: share, Target: `HKCU\Software\Demo`}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if test.action.Type == "registry-import" && runtime.GOOS == "windows" {
				t.Skip("the key's own state decides targetExistedBefore")
			}
			results, err := RunRestore([]RestoreAction{test.action}, RestoreOptions{DryRun: true, ManifestDir: dir}, nil)
			if err != nil || len(results) != 1 {
				t.Fatalf("RunRestore = %+v, %v; want one result", results, err)
			}
			got := results[0]
			if got.Status != "restored" || got.Reason != ReasonNetworkPathNotChecked || got.Error != "" {
				t.Errorf("result = %q, reason %q, error %q; want restored, %s", got.Status, got.Reason, got.Error, ReasonNetworkPathNotChecked)
			}
			if got.TargetExistedBefore != test.targetExisted {
				t.Errorf("targetExistedBefore = %t, want %t", got.TargetExistedBefore, test.targetExisted)
			}
		})
	}
}

// Only a preview leaves a path unchecked: the run itself uses it.
func TestRunRestore_ARunUsesNetworkPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a local file has no network name here")
	}
	dir := t.TempDir()
	source, target := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	if err := os.WriteFile(source, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	results, err := RunRestore([]RestoreAction{{Type: "copy", Source: asSharePath(source), Target: target}}, RestoreOptions{ManifestDir: dir}, nil)
	if err != nil || len(results) != 1 {
		t.Fatalf("RunRestore = %+v, %v; want one result", results, err)
	}
	if results[0].Status != "restored" || results[0].Reason != "" {
		t.Errorf("result = %q, reason %q; want restored without a reason", results[0].Status, results[0].Reason)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("target: %v", err)
	}
}

// The relative sources of a setup that lies on a share are read as before, also through a
// link to the same share.
func TestRunRestore_PreviewReadsASetupOnAShare(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a local file has no network name here")
	}
	dir, home := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link(t, asSharePath(filepath.Join(dir, "a.json")), filepath.Join(dir, "linked.json"))
	results, err := RunRestore([]RestoreAction{
		{Type: "merge-json", Source: "./linked.json", Target: filepath.Join(home, "a.json")},
		{Type: "copy", Source: "./a.json", Target: filepath.Join(home, "a.json")},
		{Type: "copy", Source: "./b.json", Target: filepath.Join(home, "b.json"), Optional: true},
	}, RestoreOptions{DryRun: true, ManifestDir: asSharePath(dir)}, nil)
	if err != nil || len(results) != 3 {
		t.Fatalf("RunRestore = %+v, %v; want three results", results, err)
	}
	for index, want := range []string{"restored", "restored", "skipped_missing_source"} {
		if results[index].Status != want || results[index].Reason != "" {
			t.Errorf("result %d = %q, reason %q; want %q without a reason", index, results[index].Status, results[index].Reason, want)
		}
	}
}
