// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// On image-based Linux desktops /home is a link to /var/home, so every state
// path under the user's home passes through a link. Apply and undo must still
// take the state lock and record their settings backup there.
func TestStateRootUnderLinkedHomeAncestryIsUsable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows rule refuses every reparse point")
	}
	realParent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(realParent, "home"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realParent, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	home := filepath.Join(link, "home")
	stateRoot := filepath.Join(home, ".local", "state", "endstate")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_STATE_ROOT", stateRoot)

	release, lockErr := lockMachineState()
	if lockErr != nil {
		t.Fatalf("lock under a linked home ancestor: %+v", lockErr)
	}
	release()
	if path, err := settingsBackup("apply-20260101-000000", true); err != nil || filepath.Dir(path) != filepath.Join(stateRoot, "backups", "apply-20260101-000000") {
		t.Fatalf("settings backup under a linked home ancestor = %q, %v", path, err)
	}
}
