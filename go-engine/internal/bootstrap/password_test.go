// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bootstrap

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The installer of Homebrew asks sudo for the password, and a desktop app has no terminal for it.
func TestTheInstallerOfHomebrewGetsAWindow(t *testing.T) {
	t.Setenv("SUDO_ASKPASS", "")
	run, can := runInstallerCommandFn, canAskFn
	t.Cleanup(func() { runInstallerCommandFn, canAskFn = run, can })
	var window, text, wait string
	runInstallerCommandFn = func(cmd *exec.Cmd) error {
		window = ""
		for _, one := range cmd.Env {
			if value, is := strings.CutPrefix(one, "SUDO_ASKPASS="); is {
				window = value
			}
		}
		data, _ := os.ReadFile(filepath.Join(filepath.Dir(window), "text"))
		text = string(data)
		data, _ = os.ReadFile(filepath.Join(filepath.Dir(window), "wait"))
		wait = string(data)
		return nil
	}
	for _, can := range []bool{true, false} {
		canAskFn = func(bool) bool { return can }
		if err := realInstallWithIO(BackendBrew, nil, nil, nil); err != nil || (window != "") != can {
			t.Errorf("a window can come: %v, and the installer got %q, %v", can, window, err)
		}
		if can && (!strings.Contains(text, "asks a second time") || wait != "43200") {
			t.Errorf("the window waits %s seconds and says %q", wait, text)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), safepath.Mine("endstate-ask-"))); len(left) != 0 {
		t.Errorf("a folder is still there: %v", left)
	}
}
