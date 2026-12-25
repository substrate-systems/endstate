// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A plan of an ordinary user asks which catalogue the administrator would accept. The user's
// own one is never it, although it belongs to the one who asks.
func TestCheckCatalogRefusesTheCatalogueOfAnOrdinaryUser(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs an ordinary user")
	}
	root := t.TempDir()
	for _, name := range []string{"modules", "catalog"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The administrator's own files are fine, whoever asks. With another answer for an ordinary
	// user, the plan would find no engine to put in its line.
	for path, trusted := range map[string]bool{"/": true, root: false} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if administratorsOwn(info) != trusted {
			t.Errorf("%s belongs to the administrator: want %v", path, trusted)
		}
	}
	for _, folder := range []string{root, "", "relative"} {
		if err := CheckCatalog(folder); !errors.Is(err, ErrCatalog) {
			t.Errorf("%q: %v", folder, err)
		}
	}
}
