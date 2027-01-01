// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package macpassword

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The other tests put a program in the place of osascript, so only macOS can say that it understands the window.
func TestMacOSUnderstandsTheWindow(t *testing.T) {
	out, err := exec.Command("/usr/bin/osacompile", "-o", filepath.Join(t.TempDir(), "window.scpt"), "window.applescript").CombinedOutput()
	if err != nil {
		t.Errorf("%s: %v", out, err)
	}
}
