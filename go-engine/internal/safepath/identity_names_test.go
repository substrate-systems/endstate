// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDeviceFormsOfADriveAreThePathOfTheDrive(t *testing.T) {
	for path, want := range map[string]string{
		`C:\a\b`: `C:\a\b`, `\\?\C:\a\b`: `C:\a\b`, `\\.\c:\a`: `c:\a`, `\??\C:\a`: `C:\a`, `\\?\C:`: `C:\`, `\\?\C:\`: `C:\`,
		`\\?\UNC\server\share\a`: `\\server\share\a`, `\\?\unc\server\share`: `\\server\share`, `\\server\share\a`: `\\server\share\a`,
		`\\?\Volume{1}\a`: `\\?\Volume{1}\a`, `\\?\GLOBALROOT\Device\X\a`: `\\?\GLOBALROOT\Device\X\a`, `\\?\C:a`: `\\?\C:a`, `\\?\`: `\\?\`, ``: ``,
	} {
		if got := plainWindowsPath(path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}
}

// meet says whether two lists of IdentityNames name one place, or a place in the other.
func meet(t *testing.T, left, right string) bool {
	t.Helper()
	of := func(path string) []string {
		names, err := IdentityNames(path)
		if err != nil || len(names) == 0 {
			t.Fatalf("%s: %v, %v", path, names, err)
		}
		return names
	}
	rights := of(right)
	return slices.ContainsFunc(of(left), func(l string) bool {
		return slices.ContainsFunc(rights, func(r string) bool {
			return l == r || strings.HasPrefix(l, r+"/") || strings.HasPrefix(r, l+"/")
		})
	})
}

func TestAPlaceHasTheSameNamesByEachPathToIt(t *testing.T) {
	base := t.TempDir()
	there, other := filepath.Join(base, "there"), filepath.Join(base, "other")
	for _, folder := range []string{there, other} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(there, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	for _, c := range []struct {
		left, right string
		want        bool
	}{
		{filepath.Join(link, "New", "file"), filepath.Join(there, "new"), true},
		{filepath.Join(there, "new. "), filepath.Join(link, "new", "file"), true},
		{link, there, true}, {base, filepath.Join(link, "new"), true},
		{filepath.Join(there, "new"), filepath.Join(there, "newer"), false},
		{filepath.Join(link, "new"), other, false}, {there, other, false},
	} {
		if got := meet(t, c.left, c.right); got != c.want {
			t.Errorf("%s and %s meet: %v, want %v", c.left, c.right, got, c.want)
		}
	}
	dangling := filepath.Join(base, "dangling")
	if err := os.Symlink(filepath.Join(base, "nothing"), dangling); err != nil {
		t.Fatal(err)
	}
	if names, err := IdentityNames(filepath.Join(dangling, "file")); err == nil {
		t.Errorf("a link to nothing has the names %v", names)
	}
}
