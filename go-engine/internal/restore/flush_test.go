// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

var flushAgain = func() {}

func TestMain(m *testing.M) {
	flushAgain = checkpoint.WithoutFlush()
	// A test that names no backup folder must not write into the person's own.
	state, err := os.MkdirTemp("", "endstate-restore-test-*")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_STATE_HOME", state)
	// A state root that the caller names would come before that folder.
	_ = os.Unsetenv("ENDSTATE_STATE_ROOT")
	code := m.Run()
	_ = os.RemoveAll(state)
	os.Exit(code)
}

// The other tests of this package do not flush. The system must take the flush of a file and of a folder.
func TestTheSystemFlushesAFileAndAFolder(t *testing.T) {
	flushAgain()
	t.Cleanup(func() { checkpoint.WithoutFlush() })
	folder := t.TempDir()
	file := filepath.Join(folder, "file")
	if err := os.WriteFile(file, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syncDurableLegacyFile(file); err != nil {
		t.Errorf("file: %v", err)
	}
	if err := syncDurableLegacyDirectory(folder); err != nil {
		t.Errorf("folder: %v", err)
	}
}
