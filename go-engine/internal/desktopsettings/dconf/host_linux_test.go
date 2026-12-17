// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package dconf

import (
	"strings"
	"testing"
)

// Profile files are read from XDG_DATA_DIRS, which GLib defaults to these two.
func TestDataDirProfilesDefaultToTheXDGSystemDirectories(t *testing.T) {
	ns := namespace{env: map[string]string{}}
	candidates, err := ns.dataDirProfiles()
	want := []string{"/usr/local/share/dconf/profile/user", "/usr/share/dconf/profile/user"}
	if err != nil || strings.Join(candidates, " ") != strings.Join(want, " ") {
		t.Fatalf("candidates %q, err %v", candidates, err)
	}
}
