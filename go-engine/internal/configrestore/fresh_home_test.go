// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A fresh account has no ~/.local, so the state directory's own parents do not
// exist when the first restore or revert opens the store. The store creates
// them, private to the person like the store itself, instead of failing.
func TestBeginLiveCreatesTheStoreUnderAHomeWithNoLocalFolder(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, ".local", "state", "endstate")
	guard, err := BeginLive(context.Background(), stateDir, "apply-fresh-account", nil)
	if err != nil {
		t.Fatalf("BeginLive() under a home with no .local = %v", err)
	}
	t.Cleanup(func() { _ = guard.Close() })
	if runtime.GOOS == "windows" {
		return // Windows has no permission bits to compare
	}
	for _, folder := range []string{
		filepath.Join(home, ".local"), filepath.Join(home, ".local", "state"), stateDir,
		filepath.Join(stateDir, "config-restore"),
	} {
		if info, err := os.Stat(folder); err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("%s = %v, %v, want a private folder", folder, info, err)
		}
	}
}
