// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"path/filepath"
	"testing"
)

// Undo on an account that never restored anything has nothing to undo. It must
// answer that, not fail because ~/.local/state does not exist yet.
func TestRunRevertOnAFreshAccountHasNothingToUndo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ENDSTATE_STATE_ROOT", filepath.Join(home, ".local", "state", "endstate"))
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return t.TempDir() }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })

	data, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("revert on a fresh account: %+v", envErr)
	}
	if wire, keys := decodeRevertWire(t, data); len(wire.Results) != 0 || string(keys["revertedRestoreRunId"]) != "null" {
		t.Fatalf("revert on a fresh account = %s, want nothing to undo", keys)
	}
}
