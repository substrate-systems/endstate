// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// holdOpen plays Windows: the folder of each file refuses a write, and the refusal counts as an
// open file. The test on Windows has a real one.
func holdOpen(t *testing.T, paths ...string) (closeFiles func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can write in every folder")
	}
	mode := func(mode os.FileMode) {
		for _, path := range paths {
			if err := os.Chmod(filepath.Dir(path), mode); err != nil {
				t.Error(err)
			}
		}
	}
	before := heldOpen
	heldOpen = func(_ error, path string) bool { return slices.Contains(paths, path) }
	mode(0o500)
	closed := false
	closeFiles = func() {
		if !closed {
			closed, heldOpen = true, before
			mode(0o700)
		}
	}
	t.Cleanup(closeFiles)
	return closeFiles
}
