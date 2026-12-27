// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestStateRootFor_IsUserScopedNotRelative is the regression for backups landing
// in the working directory.
//
// When no repo root resolves — the normal case for someone applying a bundle
// they were handed — the previous fallback was a CWD-relative "state/backups".
// A recipient's pre-overwrite backups then landed wherever they happened to run
// the command from, which makes "backup before overwrite" unverifiable and
// revert unusable.
func TestStateRootFor_IsUserScopedNotRelative(t *testing.T) {
	tests := []struct {
		goos     string
		home     string
		xdgState string
		want     string
	}{
		{goos: "windows", home: `C:\Users\someone`, want: `C:\Users\someone\AppData\Local\Endstate\state`},
		{goos: "darwin", home: "/Users/someone", want: "/Users/someone/Library/Application Support/Endstate/state"},
		{goos: "linux", home: "/home/someone", want: "/home/someone/.local/state/endstate"},
		{goos: "linux", home: "/home/someone", xdgState: "/custom/state", want: "/custom/state/endstate"},
		{goos: "linux", home: "/home/someone", xdgState: "relative/state", want: "/home/someone/.local/state/endstate"},
	}

	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			got := stateRootFor(tt.goos, tt.home, tt.xdgState)
			if got != tt.want {
				t.Errorf("stateRootFor(%s) = %q, want %q", tt.goos, got, tt.want)
			}
		})
	}
}

// TestStateRoot_PrefersRepoRoot keeps development and repo-checkout behaviour
// unchanged: state stays inside the checkout when one resolves.
//
// The root and the expectation are both built with the host's separator. An
// earlier version hardcoded a Windows-shaped path and passed on Windows while
// failing on Linux and macOS, where filepath.Join produces a mixed separator.
func TestStateRoot_PrefersRepoRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	t.Setenv("ENDSTATE_ROOT", root)

	got := StateRoot()

	if want := filepath.Join(root, "state"); got != want {
		t.Errorf("StateRoot() = %q, want %q", got, want)
	}
}

// A scheduler starts the engine without the environment of a client, so its root alone gives the state.
func TestStateRootOfRun(t *testing.T) {
	installed, checkout := t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(installed, "modules", "apps"), filepath.Join(installed, "lib"), filepath.Join(checkout, "bin")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{filepath.Join(checkout, ".release-please-manifest.json"), filepath.Join(installed, "lib", "endstate"), filepath.Join(checkout, "bin", "endstate")} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "ignored"))
	for _, folder := range []*string{&installed, &checkout} {
		real, err := filepath.EvalSymlinks(*folder)
		if err != nil {
			t.Fatal(err)
		}
		*folder = real
	}
	ofPerson := stateRootFor(runtime.GOOS, home, "")
	if runtime.GOOS == "windows" {
		ofPerson = filepath.Join(installed, "state")
	}
	for name, test := range map[string]struct{ exe, root, want string }{
		"installed":              {filepath.Join(installed, "lib", "endstate"), installed, ofPerson},
		"installed, other root":  {filepath.Join(installed, "lib", "endstate"), checkout, filepath.Join(checkout, "state")},
		"a checkout":             {filepath.Join(checkout, "bin", "endstate"), checkout, filepath.Join(checkout, "state")},
		"installed, no root":     {filepath.Join(installed, "lib", "endstate"), "", ofPerson},
		"a checkout, no root":    {filepath.Join(checkout, "bin", "endstate"), "", filepath.Join(checkout, "state")},
		"the program alone":      {filepath.Join(home, "alone", "endstate"), "", stateRootFor(runtime.GOOS, home, "")},
		"a program that is gone": {filepath.Join(home, "gone", "endstate"), checkout, filepath.Join(checkout, "state")},
	} {
		if got := StateRootOfRun(test.exe, test.root); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}
