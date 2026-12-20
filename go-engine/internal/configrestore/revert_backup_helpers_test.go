// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// testRevertBackup returns a revert backup in a folder that the test owns.
func testRevertBackup(t *testing.T) *restore.RevertBackup {
	t.Helper()
	backup, err := restore.NewRevertBackup(filepath.Join(t.TempDir(), "replaced"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return backup
}
