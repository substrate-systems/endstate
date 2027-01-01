// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package macapps

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestScanDoesNotWaitForAPipe(t *testing.T) {
	root := t.TempDir()
	contents := filepath.Join(root, "Pipe.app", "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(contents, "Info.plist"), 0o600); err != nil {
		t.Skipf("no pipes here: %v", err)
	}
	wantScan(t, root, []string{"Pipe.app"})
}
