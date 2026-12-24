// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// A setup from someone else decides how large its files are.
func TestReadLocalSourceHasALimit(t *testing.T) {
	setup := t.TempDir()
	saved := filepath.Join(setup, "saved.reg")
	action := RestoreAction{Type: "registry-import", Source: "./saved.reg"}
	for size, want := range map[int64]error{4: nil, maxLocalSourceBytes + 1: safepath.ErrByteLimit} {
		if err := os.WriteFile(saved, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(saved, size); err != nil {
			t.Fatal(err)
		}
		if data, err := ReadLocalSource(action, RestoreOptions{ManifestDir: setup}); !errors.Is(err, want) || want == nil && int64(len(data)) != size {
			t.Errorf("size %d: %d bytes, error %v, want %v", size, len(data), err, want)
		}
	}
}
