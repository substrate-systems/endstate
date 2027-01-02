// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// tree makes a folder without links on the way to it, with the files and links in it.
func tree(t *testing.T, files []string, links map[string]string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		file = filepath.Join(base, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for at, to := range links {
		if err := os.Symlink(strings.ReplaceAll(filepath.FromSlash(to), "BASE", base), filepath.Join(base, filepath.FromSlash(at))); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlinks unavailable: %v", err)
			}
			t.Fatal(err)
		}
	}
	return base
}

func TestFollowLinks(t *testing.T) {
	base := tree(t, []string{"setup/own/a", "away/deep/a"}, map[string]string{
		"setup/near": "own", "setup/a": "own/a", "setup/away": "BASE/away", "setup/up": "../away/deep",
		"setup/twice": "near", "setup/out-and-back": "../away/../setup/own", "setup/gone": "BASE/gone",
		"setup/round": "around", "setup/around": "round", "setup/self": ".", "alias": "setup",
	})
	in := func(path string) string { return filepath.Join(base, filepath.FromSlash(path)) }
	for path, want := range map[string]string{
		".": "setup", "own/a": "setup/own/a", "near/a": "setup/own/a", "a": "setup/own/a", "twice/a": "setup/own/a",
		"away/deep/a": "away/deep/a", "up/a": "away/deep/a", "out-and-back/a": "setup/own/a", "self/self/a": "setup/own/a",
		"no/such/a": "setup/no/such/a", "gone/a": "gone/a", "own/a/below": "setup/own/a/below",
		"near/../a": "setup/own/a", "../away/deep": "away/deep", "../setup/up/a": "away/deep/a", "../alias/near/a": "setup/own/a",
	} {
		for _, dir := range []string{"setup", "alias"} { // the folder itself can lie behind a link
			for _, spelled := range []string{filepath.FromSlash(path), in(dir) + string(filepath.Separator) + filepath.FromSlash(path)} {
				place, own, err := FollowLinks(in(dir), spelled)
				if err != nil || place != in(want) || own != "" {
					t.Errorf("%q from %s leads to %q on the share %q, %v; want %q", spelled, dir, place, own, err, in(want))
				}
			}
		}
	}
	for _, path := range []string{"round", "round/a", "around", in("setup/round")} {
		if place, _, err := FollowLinks(in("setup"), path); err == nil {
			t.Errorf("%q leads to %q, want an error", path, place)
		}
	}
	if place, _, err := FollowLinks("", in("alias/near/a")); err != nil || place != in("setup/own/a") {
		t.Errorf("an absolute path leads to %q, %v", place, err)
	}
	t.Chdir(in("setup"))
	if place, _, err := FollowLinks("", filepath.FromSlash("near/a")); err != nil || place != in("setup/own/a") {
		t.Errorf("a path below the working directory leads to %q, %v", place, err)
	}
}

// Each path here is read by its text alone.
func TestLeadsToShareByTheText(t *testing.T) {
	for _, test := range []struct {
		name, dir, path string
		want            bool
	}{
		{"relative", `C:\setups`, `base.jsonc`, false},
		{"nothing", `C:\setups`, ``, false},
		{"another drive", `C:\setups`, `D:\shared\base.jsonc`, false},
		{"volume", `C:\setups`, `\\?\Volume{00000000-0000-0000-0000-000000000000}\base.jsonc`, false},
		{"device path that goes back past the drive", `C:\setups`, `\\.\C:\..\UNC\files.example\setups\base.jsonc`, true},
		{"device path to a drive that is none", `C:\setups`, `\\?\1:\shared\base.jsonc`, true},
		{"long local path", `C:\setups`, `\\?\D:\shared\base.jsonc`, false},
		{"unix path", `/srv/setups`, `/srv/shared/base.jsonc`, false},
		{"server alone", `C:\setups`, `\\files.example`, true},
		{"share", `C:\setups`, `\\files.example\setups\base.jsonc`, true},
		{"share with slashes", `C:\setups`, `//files.example/setups/base.jsonc`, true},
		{"share without a folder", ``, `\\files.example\setups\base.jsonc`, true},
		{"device", `C:\setups`, `\\?\GLOBALROOT\Device\Mup\files.example\setups`, true},
		{"same share", `\\files.example\setups\team`, `\\files.example\setups\base.jsonc`, false},
		{"same share in another spelling", `\\files.example\setups\team`, `//?/UNC/FILES.example/Setups/base.jsonc`, false},
		{"another share of the server", `\\files.example\setups\team`, `\\files.example\other\base.jsonc`, true},
		{"below /net", `/srv/setups`, `/net/files.example/setups/base.jsonc`, true},
		{"below /net on macOS", ``, `/System/Volumes/Data/net/files.example/base.jsonc`, true},
		{"a computer in /net", ``, `/NET/files.example`, true},
		{"/net after a way back", `/srv/setups`, `/srv/../net//files.example/a`, true},
		{"a way back out of /net", `/srv/setups`, `/net/files.example/../../srv/a`, true},
		{"/net itself", `/srv/setups`, `/net`, false},
		{"a name like /net", `/srv/setups`, `/network/files.example/a`, false},
		{"a folder net that is not at the top", `/srv/setups`, `/srv/net/files.example/a`, false},
		{"a folder net of a drive", `C:\setups`, `C:\net\files.example\a`, false},
		{"another server", `\\files.example\setups\team`, `\\other.example\setups\base.jsonc`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && !test.want && NetworkShare(test.dir) != "" {
				t.Skip("here the setup itself would be looked for on that server")
			}
			place, err := LeadsToShare(test.dir, test.path)
			if err != nil || (place != "") != test.want || test.want && place != test.path {
				t.Errorf("LeadsToShare(%q, %q) = %q, %v; want a share: %v", test.dir, test.path, place, err, test.want)
			}
		})
	}
}

// However the way to it is written, the answer is the place on the share, and nothing there
// is looked at: a look would find that each of these places leads on to this computer.
func TestLeadsToShareThroughLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the share of this test is a folder that only other systems find under such a path")
	}
	base := tree(t, []string{"setup/own/a", "away/deep/a"}, map[string]string{
		"setup/share": "/BASE/away", "setup/file": "/BASE/away/deep/a", "setup/near": "share", "setup/own/up": "../share",
		"setup/out": "BASE/side", "side": "/BASE/away", "away/back": "BASE/setup/own", "person": "/BASE/setup", "alias": "setup",
	})
	share := "/" + base + "/away"
	for path, want := range map[string]string{
		"share": share, "share/deep/a": share + "/deep/a", "file": share + "/deep/a", "near/deep/a": share + "/deep/a",
		"own/up/deep": share + "/deep", "out/a": share + "/a", "share/back/a": share + "/back/a", "share/no": share + "/no",
		"../side/a": share + "/a", "own/../share/a": share + "/a", "../setup/own/up/a": share + "/a", "../person/own/a": "/" + base + "/setup/own/a",
		"own/a": "", "no": "", "share/../own/a": "", "../away/deep/a": "", "../alias/own/a": "",
	} {
		for _, dir := range []string{base + "/setup", base + "/alias"} {
			if got, err := LeadsToShare(dir, path); err != nil || got != want {
				t.Errorf("%q from %s leads to %q, %v; want %q", path, dir, got, err, want)
			}
			whole := want
			if path == "share/../own/a" {
				// The caller can open a whole path as it is written, and that looks behind the link.
				whole = share + "/../own/a"
			}
			for _, from := range []string{dir, ""} {
				if got, err := LeadsToShare(from, dir+"/"+path); err != nil || got != whole {
					t.Errorf("%q from %q leads to %q, %v; want %q", dir+"/"+path, from, got, err, whole)
				}
			}
		}
	}
	// A setup on a share is read there, and no other share is.
	for path, there := range map[string]bool{
		"own/a": false, "../setup/own/a": false, "share/deep/a": false, "/" + base + "/setup/own/../own/a": false, "/" + base + "/setup/own/a": false, "//files.example/setups/a": true,
	} {
		if got, err := LeadsToShare("/"+base+"/setup", path); err != nil || (got != "") != there {
			t.Errorf("%q from a setup on the share leads to %q, %v", path, got, err)
		}
	}
}

// The path as it is written and the clean one can lead to two places. A share at one of them counts also when the
// other one cannot be followed, and an error at one of them is an error.
func TestLeadsToShareTellsAShareAndAnErrorOfEachWay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows opens the clean path")
	}
	base := tree(t, []string{"own/a", "deep/below/a", "deep/loop/a", "deep/far/a", "shut/a"}, map[string]string{
		"far": "/BASE/own", "loop": "loop", "near": "deep/below", "deep/own": "own", "deep/shut": "shut",
	})
	share := "/" + base + "/own"
	for path, want := range map[string]string{
		"far/../loop/a":  share + "/../loop/a", // the clean one goes in a circle
		"near/../far/a":  share + "/a",         // as it is written it stays here
		"near/../loop/a": "", "near/../own/a": "", "loop/../own/a": "",
	} {
		for _, dir := range []string{"", base} {
			got, err := LeadsToShare(dir, base+"/"+path)
			if got != want || (err != nil) != (want == "") {
				t.Errorf("%q from %q leads to %q, %v; want %q", path, dir, got, err, want)
			}
		}
	}
	if err := os.Chmod(base+"/shut", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(base+"/shut", 0o700) })
	if got, err := LeadsToShare("", base+"/near/../shut/a"); err == nil || errors.Is(err, fs.ErrPermission) {
		t.Errorf("a path whose clean form is shut, and that goes in a circle as it is written, leads to %q, %v", got, err)
	}
	t.Chdir(base)
	if got, err := LeadsToShare("", "/proc/self/cwd/far/../own/a"); runtime.GOOS == "linux" && (err != nil || got == "") {
		t.Errorf("a path over the working directory leads to %q, %v", got, err)
	}
}
