// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package commands

import (
	"os"
	"path/filepath"
	"testing"
)

// holdFileOpen makes the write of path fail. These systems replace a file that is open, so its
// folder refuses the write here.
func holdFileOpen(t *testing.T, path string) (closeFile func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can write in every folder")
	}
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil {
		t.Fatal(err)
	}
	return func() { _ = os.Chmod(filepath.Dir(path), 0o700) }
}
