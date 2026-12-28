// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package nix

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A Mac without a trace of Nix saves without its packages, so a Nix that only does not start must leave one.
func TestATraceOfNix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("there is no Nix on Windows, and a link needs rights there")
	}
	link := func(place string) func(string) error {
		return func(base string) error { return os.Symlink(filepath.Join(base, "gone"), filepath.Join(base, place)) }
	}
	for name, c := range map[string]struct {
		put  func(base string) error
		want bool
	}{
		"nothing":                         {func(string) error { return nil }, false},
		"a file on the PATH":              {func(base string) error { return os.WriteFile(filepath.Join(base, "file"), nil, 0o600) }, false},
		"the folder without its volume":   {func(base string) error { return os.Mkdir(filepath.Join(base, "nix"), 0o755) }, true},
		"a program that cannot start":     {func(base string) error { return os.WriteFile(filepath.Join(base, "bin", "nix"), nil, 0o600) }, true},
		"a program that leads nowhere":    {link("bin/nix"), true},
		"the profile of Endstate":         {link("state/endstate/nix-profile"), true},
		"the profile of the person":       {link("home/.nix-profile"), true},
		"the profile in the state folder": {link("state/nix"), true},
		"a program that the person names": {func(base string) error { return os.Setenv("ENDSTATE_NIX_BIN", filepath.Join(base, "gone")) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			for _, folder := range []string{"bin", "home", "state/endstate"} {
				if err := os.MkdirAll(filepath.Join(base, folder), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", filepath.Join(base, "home"))
			t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
			t.Setenv("PATH", filepath.Join(base, "bin")+":"+filepath.Join(base, "file"))
			t.Setenv("ENDSTATE_NIX_BIN", "")
			t.Setenv("ENDSTATE_NIX_PROFILE", "")
			if err := c.put(base); err != nil {
				t.Fatal(err)
			}
			if got := hasTrace(filepath.Join(base, "nix")); got != c.want {
				t.Errorf("got %v", got)
			}
		})
	}
}
