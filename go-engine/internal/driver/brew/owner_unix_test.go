// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package brew

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
)

// Homebrew asks for an administrator when this account may not replace a part of a cask.
func TestIsLocked(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("nothing is locked for root")
	}
	mac := t.TempDir()
	t.Setenv("HOME", mac)
	for _, folder := range []string{"Mine.app/Contents/MacOS", "bin", "closed/Mine.app/Contents"} {
		if err := os.MkdirAll(filepath.Join(mac, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []string{"bin/notes", "closed/notes", "closed/other"} {
		to := "/Applications/Notes.app/Contents/MacOS/notes"
		if filepath.Base(link) == "other" {
			to = "/Applications/Other.app/Contents/MacOS/other"
		}
		if err := os.Symlink(to, filepath.Join(mac, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(mac, "closed"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(mac, "closed"), 0o755) })
	for _, test := range []struct {
		place caskmatch.Place
		want  bool
	}{
		{caskmatch.Place{Path: "/usr"}, true}, // a folder of root
		{caskmatch.Place{Path: filepath.Join(mac, "Mine.app")}, false},
		{caskmatch.Place{Path: filepath.Join(mac, "Gone.app")}, false},
		{caskmatch.Place{Path: filepath.Join(mac, "*.app")}, false}, // a name, and no pattern
		{caskmatch.Place{Path: filepath.Join(mac, "bin/notes")}, false},
		{caskmatch.Place{Path: filepath.Join(mac, "closed/notes")}, true},
		{caskmatch.Place{Path: filepath.Join(mac, "closed/Mine.app")}, true},                // the folder around it belongs to another one
		{caskmatch.Place{Path: filepath.Join(mac, "closed/New.app")}, true},                 // Homebrew puts it there
		{caskmatch.Place{Path: filepath.Join(mac, "closed/New.app"), Assumed: true}, false}, // an old part that is gone
		{caskmatch.Place{Path: "~/closed/{note,notes}", Pattern: true, Link: "/Notes.app/"}, true},
		{caskmatch.Place{Path: "~/{bin,closed}/other", Pattern: true, Link: "/Notes.app/"}, false},
		{caskmatch.Place{Path: "~/bin/*", Pattern: true}, false},
	} {
		if got := isLocked(test.place); got != test.want {
			t.Errorf("%+v: %v, want %v", test.place, got, test.want)
		}
	}
}
