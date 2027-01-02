// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"errors"
	"io/fs"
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
	for name, text := range map[string]string{"far 1": "//files.example/apps", "up 1": "/", "net 1": "/net", "loop 1": "loop 1", "near 1": "app 1", "far": "//files.example/apps"} {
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
		// What stands before the wildcard is opened also when the rest takes it back, or cannot be followed.
		"far/*/../../app 1/tool": "//files.example/apps/~/../../app 1/tool", "far/*/../../loop 1/tool": "//files.example/apps/~/../../loop 1/tool",
		"app */../far/a": "//files.example/apps/a", "app 1/*/../../shut 1/a/tool": "", "app 1/../shut 1/*/../../far/a": "//files.example/apps/a",
		"net */*.example/tool": "/net/~.example/tool", "net */host[0-9].example/*": "/net/host~.example/~",
	} {
		got, err := LeadsToShare(folder + "/" + path)
		if err != nil && !errors.Is(err, fs.ErrPermission) || filepath.Clean(got) != filepath.Clean(want) {
			t.Errorf("%q leads to %q, %v; want %q", path, got, err, want)
		}
	}
	for _, path := range []string{"loop */tool", "app 1/*/../../loop 1/tool", "loop 1/*/../../app 1/tool", "app 1/../loop 1/*/tool"} {
		if got, err := LeadsToShare(folder + "/" + path); err == nil {
			t.Errorf("%q has a link that leads in a circle, and gives no error but %q", path, got)
		}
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

// A name can have the characters of a wildcard itself. The search opens it also in a folder that gives no list,
// and "[0-9]" stands for a digit only, so no list shows that one.
func TestLeadsToShareFollowsANameWithTheCharactersOfAWildcard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link to a share needs a share here")
	}
	folder := filepath.Join(t.TempDir(), "folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"t*", "v[0-9]"} {
		if err := os.Symlink("//files.example/apps", filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	for _, mode := range []os.FileMode{0o700, 0o311} {
		if err := os.Chmod(folder, mode); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"t*", "v[0-9]", "v[0-9]/tool"} {
			if got, err := LeadsToShare(folder + "/" + name); err != nil || got == "" {
				t.Errorf("%s in a folder of mode %o leads to %q, %v", name, mode, got, err)
			}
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
