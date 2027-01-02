// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// makeLink writes the data of a link into the file system, so it makes each text that a
// link can hold, and none has to exist.
func makeLink(t *testing.T, at string, folder bool, data []byte) {
	t.Helper()
	err := os.WriteFile(at, nil, 0o600)
	if folder {
		err = errors.Join(os.Remove(at), os.Mkdir(at, 0o700))
	}
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(at)
	if err != nil {
		t.Fatal(err)
	}
	file, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(file)
	var size uint32
	err = windows.DeviceIoControl(file, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &size, nil)
	if errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err != nil {
		t.Fatalf("link %s: %v", at, err)
	}
}

// The answer comes from the data of the link alone. The servers here do not exist, so a look
// at one would end in an error, not in the place.
func TestLinksOfWindows(t *testing.T) {
	for _, test := range []struct {
		name     string
		tag      uint32
		relative bool
		text     string
		want     string // the place that <link>\a leads to, BASE for the folder of the test
		share    bool
	}{
		{"junction", tagJunction, false, `\??\BASE\away`, `BASE\away\a`, false},
		{"junction to a share", tagJunction, false, `\??\UNC\server.invalid\share`, `\\server.invalid\share\a`, true},
		{"junction to a kernel name", tagJunction, false, `\Device\Mup\server.invalid\share`, `\\?\GLOBALROOT\Device\Mup\server.invalid\share\a`, true},
		{"symlink", tagSymlink, false, `\??\BASE\away`, `BASE\away\a`, false},
		{"symlink to a share", tagSymlink, false, `\??\UNC\server.invalid\share`, `\\server.invalid\share\a`, true},
		{"symlink to a kernel name", tagSymlink, false, `\Device\Mup\server.invalid\share`, `\\?\GLOBALROOT\Device\Mup\server.invalid\share\a`, true},
		{"relative symlink", tagSymlink, true, `..\away`, `BASE\away\a`, false},
		{"symlink to a relative share", tagSymlink, true, `\\server.invalid\share`, `\\server.invalid\share\a`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := tree(t, []string{"setup/own", "away/a"}, nil)
			setup := filepath.Join(base, "setup")
			fill := func(text string) string { return strings.ReplaceAll(text, "BASE", base) }
			makeLink(t, filepath.Join(setup, "link"), true, linkData(test.tag, test.relative, fill(test.text), false))
			for _, path := range []string{
				`link\a`, `.\link\a`, `link/a`, `own\..\link\a`, `..\setup\link\a`, `link.\a`,
				filepath.Join(setup, `link\a`), `\\?\` + filepath.Join(setup, `link\a`), `\??\` + filepath.Join(setup, `link\a`), `link::$INDEX_ALLOCATION\a`,
			} {
				place, own, err := FollowLinks(setup, path)
				if err != nil || own != "" || !strings.EqualFold(strings.TrimPrefix(place, `\\?\`), strings.TrimPrefix(fill(test.want), `\\?\`)) {
					t.Errorf("%q leads to %q, %v; want %q", path, place, err, fill(test.want))
				}
				if share, err := LeadsToShare(setup, path); err != nil || (share != "") != test.share {
					t.Errorf("%q leads to the share %q, %v; want one: %v", path, share, err, test.share)
				}
			}
		})
	}
}

func TestNamesOfWindows(t *testing.T) {
	base := tree(t, []string{"setup/own"}, nil)
	setup := filepath.Join(base, "setup")
	makeLink(t, filepath.Join(setup, "file"), false, linkData(tagSymlink, false, `\??\UNC\server.invalid\share\a`, false))
	for path, want := range map[string]bool{
		`file`: true, `file:stream`: true, `file::$DATA`: true, `file.`: true, `file `: true,
		`own`: false, `own:stream`: false, `no.`: false,
		`\\.\pipe\example`: true, `//./pipe/example`: true,
	} {
		if share, err := LeadsToShare(setup, path); err != nil || (share != "") != want {
			t.Errorf("%q leads to the share %q, %v; want one: %v", path, share, err, want)
		}
	}
	// Whether a name in a folder is a device depends on the release of Windows. Either way
	// nothing is looked for on another computer.
	for _, path := range []string{`NUL`, `con`, `own\..\COM1`} {
		if share, err := LeadsToShare(setup, path); err != nil || share != "" && !strings.HasPrefix(share, `\\.\`) {
			t.Errorf("%q leads to %q, %v", path, share, err)
		}
	}
}

// A setup on a share reads its own share, also when a link of this computer leads to it.
func TestASetupOnAShareOfWindows(t *testing.T) {
	base := tree(t, []string{"setup/own/a"}, nil)
	if len(base) < 3 || base[1] != ':' {
		t.Skipf("%s is not on a drive", base)
	}
	share := `\\localhost\` + base[:1] + `$` + base[2:]
	if _, err := os.Stat(share); err != nil {
		t.Skipf("this computer does not share its drives: %v", err)
	}
	makeLink(t, filepath.Join(base, "person"), true, linkData(tagSymlink, false, `\??\UNC\`+share[2:]+`\setup`, false))
	for _, dir := range []string{filepath.Join(share, "setup"), filepath.Join(base, "person")} {
		for path, want := range map[string]bool{
			`own\a`: false, `..\setup\own\a`: false, filepath.Join(share, `setup\own\a`): false, `\\server.invalid\share\a`: true,
		} {
			if got, err := LeadsToShare(dir, path); err != nil || (got != "") != want {
				t.Errorf("%q from %s leads to %q, %v; want a share: %v", path, dir, got, err, want)
			}
		}
	}
	if got, err := LeadsToShare("", filepath.Join(base, `person\own\a`)); err != nil || got == "" {
		t.Errorf("without the setup, the link leads to %q, %v; want the share", got, err)
	}
}
