// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

var flushAgain = func() {}

func TestMain(m *testing.M) {
	flushAgain = checkpoint.WithoutFlush()
	folder, err := os.MkdirTemp("", "endstate-bundle-test-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("ENDSTATE_STATE_ROOT", folder) // for the unpacked saves
	code := m.Run()
	_ = os.RemoveAll(folder)
	os.Exit(code)
}

// The other tests of this package do not flush. The system must take the flush of each kind of file
// that a save writes.
func TestTheSystemFlushesTheFilesOfASave(t *testing.T) {
	flushAgain()
	t.Cleanup(func() { checkpoint.WithoutFlush() })
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, content := filepath.Join(folder, "source"), []byte("a")
	if err := os.WriteFile(source, content, 0o600); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(folder, "staging")
	if err := os.Mkdir(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := copyRegularFile(source, filepath.Join(staging, "copy"), sha256.Sum256(content)); err != nil {
		t.Errorf("copy: %v", err)
	}
	if _, err := WriteModuleSnapshot(staging, loadShippedApp(t, "git")); err != nil {
		t.Errorf("snapshot: %v", err)
	}
	zipFile, err := os.Create(filepath.Join(folder, "save.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := createZipFromDirFile(staging, zipFile, nil); err != nil {
		t.Errorf("archive: %v", err)
	}
}
