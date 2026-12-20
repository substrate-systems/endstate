// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

var revertBackupSequence atomic.Int64

// testRevertBackup returns a revert backup in a folder that the test owns. With
// a validation context the folder is under its disposable root.
func testRevertBackup(t *testing.T, context *validationmode.Context) *RevertBackup {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "replaced")
	if context != nil {
		dir = filepath.Join(context.Root(), "state", "replaced", fmt.Sprintf("run-%d", revertBackupSequence.Add(1)))
	}
	backup, err := NewRevertBackup(dir, context)
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

// RunRevertDurable and RunRevert run a revert whose copies go beside the work
// root, for tests that check what the revert restores and deletes. Production
// reverts go through RunRevertDurableWithValidation with a real backup folder.
func RunRevertDurable(journal *Journal, backupDir, workRoot string) ([]RevertResult, error) {
	replaced, err := NewRevertBackup(workRoot+"-replaced", nil)
	if err != nil {
		return nil, err
	}
	return RunRevertDurableWithValidation(journal, backupDir, workRoot, nil, replaced)
}

func RunRevert(journal *Journal, backupDir string) ([]RevertResult, error) {
	workRoot, err := os.MkdirTemp("", "endstate-legacy-revert-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(workRoot)
	defer os.RemoveAll(workRoot + "-replaced")
	return RunRevertDurable(journal, backupDir, workRoot)
}
