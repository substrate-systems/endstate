// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveAcceptsContainedPortablePath(t *testing.T) {
	root := safePathTestRoot(t)
	got, err := Resolve(root, "profiles/v2/settings.json")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := filepath.Join(root, "profiles", "v2", "settings.json")
	if got != want {
		t.Fatalf("Resolve = %q, want %q", got, want)
	}
}

func TestValidateRootAcceptsHostTempDirectory(t *testing.T) {
	if err := ValidateRoot(t.TempDir()); err != nil {
		t.Fatalf("ValidateRoot host temp directory: %v", err)
	}
}

func TestResolveRejectsUnsafePortablePaths(t *testing.T) {
	root := safePathTestRoot(t)
	unsafe := []string{
		"",
		".",
		"/absolute/path",
		`C:\absolute\path`,
		`C:relative-volume`,
		`\\server\share\path`,
		`//server/share/path`,
		`settings.json:stream`,
		"../escape",
		"safe/../../escape",
		"$HOME/settings",
		"%APPDATA%/settings",
		"${instance.root}/settings",
		"~/settings",
		" spaced/settings",
		"settings/ ",
		"settings\x00name",
	}
	for _, path := range unsafe {
		t.Run(path, func(t *testing.T) {
			_, err := Resolve(root, path)
			if !errors.Is(err, ErrUnsafePath) {
				t.Fatalf("Resolve(%q) error = %v, want ErrUnsafePath", path, err)
			}
		})
	}
}

func TestNormalizePortableValidatesSyntaxWithoutFilesystemState(t *testing.T) {
	got, err := NormalizePortable(`apps\fixture\settings.reg`)
	if err != nil || got != "apps/fixture/settings.reg" {
		t.Fatalf("NormalizePortable() = %q, %v", got, err)
	}
	for _, value := range []string{"", ".", "../escape", "~/settings.reg", "%APPDATA%/settings.reg", "$HOME/settings.reg", "apps/fixture/settings\x00.reg", "apps/fixture/ settings.reg"} {
		if _, err := NormalizePortable(value); !errors.Is(err, ErrUnsafePath) {
			t.Fatalf("NormalizePortable(%q) error = %v, want ErrUnsafePath", value, err)
		}
	}
}

func TestResolveRequiresAbsoluteExistingDirectoryRoot(t *testing.T) {
	file := filepath.Join(safePathTestRoot(t), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(safePathTestRoot(t), "missing")
	for _, root := range []string{"relative", missing, file} {
		_, err := Resolve(root, "settings.json")
		if !errors.Is(err, ErrUnsafeRoot) {
			t.Fatalf("Resolve root %q error = %v, want ErrUnsafeRoot", root, err)
		}
	}
}

func TestResolveRejectsLinkInExistingPath(t *testing.T) {
	root := safePathTestRoot(t)
	outside := t.TempDir()
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating Windows reparse-point symlink requires local privilege: %v", err)
		}
		t.Fatal(err)
	}

	_, err := Resolve(root, "linked/settings.json")
	if !errors.Is(err, ErrLinkUnsupported) {
		t.Fatalf("Resolve through link error = %v, want ErrLinkUnsupported", err)
	}
}

func TestResolveRejectsLinkedRoot(t *testing.T) {
	parent := t.TempDir()
	realRoot := t.TempDir()
	linkedRoot := filepath.Join(parent, "linked-root")
	if err := os.Symlink(realRoot, linkedRoot); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating Windows reparse-point symlink requires local privilege: %v", err)
		}
		t.Fatal(err)
	}

	_, err := Resolve(linkedRoot, "settings.json")
	if !errors.Is(err, ErrLinkUnsupported) {
		t.Fatalf("Resolve linked root error = %v, want ErrLinkUnsupported", err)
	}
}

func TestResolveRejectsLinkInRootParentChain(t *testing.T) {
	realParent := t.TempDir()
	if err := os.Mkdir(filepath.Join(realParent, "staging"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkParent := filepath.Join(t.TempDir(), "linked-parent")
	if err := os.Symlink(realParent, linkParent); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating Windows reparse-point symlink requires local privilege: %v", err)
		}
		t.Fatal(err)
	}
	root := filepath.Join(linkParent, "staging")

	_, err := Resolve(root, "settings.json")
	if !errors.Is(err, ErrLinkUnsupported) {
		t.Fatalf("Resolve beneath linked parent error = %v, want ErrLinkUnsupported", err)
	}
}

func safePathTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// linkedHome builds <link>/home where <link> is a symlink to a real parent, as
// /home -> /var/home does on image-based Linux desktops, and points HOME at it.
func linkedHome(t *testing.T) (home string) {
	t.Helper()
	realParent := safePathTestRoot(t)
	if err := os.Mkdir(filepath.Join(realParent, "home"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(safePathTestRoot(t), "link")
	if err := os.Symlink(realParent, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating Windows reparse-point symlink requires local privilege: %v", err)
		}
		t.Fatal(err)
	}
	home = filepath.Join(link, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func TestResolveAcceptsLinkInHomeAncestry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows rule keeps refusing reparse points in a profile path")
	}
	home := linkedHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".local", "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{home, filepath.Join(home, ".local", "state")} {
		got, err := Resolve(root, "settings.json")
		if err != nil || got != filepath.Join(root, "settings.json") {
			t.Fatalf("Resolve(%q) = %q, %v", root, got, err)
		}
	}
}

func TestResolveStillRejectsLinkBelowHome(t *testing.T) {
	home := linkedHome(t)
	outside := safePathTestRoot(t)
	if err := os.Symlink(outside, filepath.Join(home, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(home, "linked/settings.json"); !errors.Is(err, ErrLinkUnsupported) {
		t.Fatalf("Resolve through a link below home error = %v, want ErrLinkUnsupported", err)
	}
	if _, err := Resolve(filepath.Join(home, "linked"), "settings.json"); !errors.Is(err, ErrLinkUnsupported) {
		t.Fatalf("Resolve with a root that is a link below home error = %v, want ErrLinkUnsupported", err)
	}
}
