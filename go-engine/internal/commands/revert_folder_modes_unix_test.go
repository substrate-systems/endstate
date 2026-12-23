// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// TestRevertGivesFoldersTheirExactModes has folders that the umask would change, and one that
// may not be written. The umask of the revert can differ from the one of the restore, for
// example when a service runs one of them.
func TestRevertGivesFoldersTheirExactModes(t *testing.T) {
	modes := map[string]os.FileMode{
		"app": 0o750, "app/shared": 0o775, "app/open": 0o777, "app/private": 0o700, "app/locked": 0o555,
	}
	for _, umasks := range [][2]int{{0o022, 0o022}, {0o022, 0o077}, {0o077, 0o022}} {
		t.Run(fmt.Sprintf("%03o then %03o", umasks[0], umasks[1]), func(t *testing.T) {
			root := t.TempDir()
			originalRoot := resolveRepoRootFn
			resolveRepoRootFn = func() string { return root }
			t.Cleanup(func() { resolveRepoRootFn = originalRoot })
			t.Setenv("ENDSTATE_STATE_ROOT", "")
			writeFile := func(path, content string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			home, setup := filepath.Join(root, "home"), filepath.Join(root, "setup")
			for folder := range modes {
				writeFile(filepath.Join(home, folder, "file"), "before")
			}
			writeFile(filepath.Join(setup, "app", "shared", "file"), "after")
			data, err := json.Marshal(map[string]any{"version": 1, "name": "modes", "apps": []any{}, "restore": []manifest.RestoreEntry{
				{Type: "copy", Source: "app", Target: filepath.Join(home, "app"), Backup: true},
			}})
			if err != nil {
				t.Fatal(err)
			}
			writeFile(filepath.Join(setup, "setup.jsonc"), string(data))
			for folder, mode := range modes {
				if err := os.Chmod(filepath.Join(home, folder), mode); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { // a folder that may not be written cannot be removed
				_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
					if err == nil && entry.IsDir() {
						_ = os.Chmod(path, 0o700)
					}
					return nil
				})
			})

			original := syscall.Umask(umasks[0])
			defer syscall.Umask(original)
			if _, err := RunRestore(RestoreFlags{Manifest: filepath.Join(setup, "setup.jsonc"), EnableRestore: true}); err != nil {
				t.Fatalf("restore: %+v", err)
			}
			if content, _ := os.ReadFile(filepath.Join(home, "app", "shared", "file")); string(content) != "after" {
				t.Fatalf("the restore wrote %q", content)
			}
			syscall.Umask(umasks[1])
			if _, err := RunRevert(RevertFlags{}); err != nil {
				t.Errorf("revert: %+v", err)
			}
			if content, _ := os.ReadFile(filepath.Join(home, "app", "shared", "file")); string(content) != "before" {
				t.Errorf("the revert left %q", content)
			}
			for folder, mode := range modes {
				info, err := os.Stat(filepath.Join(home, folder))
				if err != nil {
					t.Error(err)
				} else if info.Mode().Perm() != mode {
					t.Errorf("%s has mode %03o, want %03o", folder, info.Mode().Perm(), mode)
				}
			}
			if left, _ := filepath.Glob(filepath.Join(home, ".*")); len(left) != 0 {
				t.Errorf("the revert left %q", left)
			}
		})
	}
}
