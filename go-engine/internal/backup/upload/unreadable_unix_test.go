// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package upload

import (
	"os"
	"path/filepath"
	"testing"
)

// A backup without a file that it could not read looks complete, and the person learns of the gap when
// they restore it. So the backup stops.
func TestTarProfile_StopsAtWhatItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("an administrator can read everything")
	}
	for _, name := range []string{"settings.json", "configs"} {
		t.Run(name, func(t *testing.T) {
			profile := t.TempDir()
			if err := os.WriteFile(filepath.Join(profile, "settings.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(profile, "configs"), 0o700); err != nil {
				t.Fatal(err)
			}
			closed := filepath.Join(profile, name)
			if err := os.Chmod(closed, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
			if _, err := tarProfile(profile); err == nil {
				t.Errorf("tarProfile() leaves %s out without an error", name)
			}
		})
	}
}
