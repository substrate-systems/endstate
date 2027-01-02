// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A wildcard can stand for a link that leads to a share, and for a folder above one.
func TestLeadsToShareFollowsWhatAWildcardStandsFor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a path with a drive has another root")
	}
	folder := t.TempDir()
	for _, name := range []string{"app 1", "app 2", "shut 1", "shut 2"} {
		if err := os.Mkdir(filepath.Join(folder, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{"far 1": "//files.example/apps", "up 1": "/", "net 1": "/net", "loop 1": "loop 1", "near 1": "app 1"} {
		if err := os.Symlink(text, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	shut := filepath.Join(folder, "shut 1")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
	for path, want := range map[string]string{
		"app */tool": "", "near */tool": "", "no */tool": "", "app ?": "", "shut */tool": "",
		"far */tool": "//files.example/apps/tool", "*/tool": "//files.example/apps/tool",
		"up */net/files.example/tool": "/net/files.example/tool", "net */files.example/to*": "/net/files.example/to~",
		"net */*.example/tool": "/net/~.example/tool", "net */host[0-9].example/*": "/net/host~.example/~",
	} {
		got, err := LeadsToShare(filepath.Join(folder, path))
		if err != nil || filepath.Clean(got) != filepath.Clean(want) {
			t.Errorf("%q leads to %q, %v; want %q", path, got, err, want)
		}
	}
	if _, err := LeadsToShare(filepath.Join(folder, "loop *", "tool")); err == nil {
		t.Error("a link that leads in a circle gives no error")
	}
	if got, err := LeadsToShare("/net/files.example/app *"); err != nil || got == "" {
		t.Errorf("a path below /net leads to %q, %v", got, err)
	}
	for _, path := range []string{"/net/*.example/tool", "/net/host[0-9].example/tool", "/net/music?/app *", "/afs/*/tool"} {
		if got, err := LeadsToShare(path); err != nil || got == "" {
			t.Errorf("%s leads to %q, %v", path, got, err)
		}
	}
	if _, err := os.Stat("/net"); err == nil {
		if got, err := LeadsToShare("/ne?/files.example/tool"); err != nil || got != "/net/files.example/tool" {
			t.Errorf("a wildcard for /net leads to %q, %v", got, err)
		}
	}
}

// A wildcard in the name of the computer is one on a share too, on every system.
func TestLeadsToShareSeesAWildcardInTheNameOfTheComputer(t *testing.T) {
	for _, path := range []string{`\\*.example\share\tool`, `\\host[0-9].example\share\app *`, `\\?\UNC\host?.example\share\tool`, "//music?.example/share/tool"} {
		if got, err := LeadsToShare(path); err != nil || got == "" {
			t.Errorf("%s leads to %q, %v", path, got, err)
		}
	}
}
