// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"
)

// A link can lead into /net, or to a folder above it. The walk stops before the name of the computer.
func TestLeadsToShareThroughLinksIntoNet(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a path with a drive has another root")
	}
	base := tree(t, []string{"setup/own/a"}, map[string]string{
		"setup/far": "/net/files.example/share", "setup/root": "/", "setup/net": "/net", "setup/near": "far",
	})
	setup := base + "/setup"
	for path, want := range map[string]string{
		"far/a": "/net/files.example/share/a", "near/a": "/net/files.example/share/a", "net/files.example/a": "/net/files.example/a",
		"root/net/files.example/a": "/net/files.example/a", "own/a": "",
	} {
		for _, dir := range []string{setup, ""} {
			if got, err := LeadsToShare(dir, setup+"/"+path); err != nil || got != want {
				t.Errorf("%q from %q leads to %q, %v; want %q", path, dir, got, err, want)
			}
		}
	}
	t.Chdir(setup)
	for _, path := range []string{setup + "/root/../net/files.example/a", "root/../net/files.example/a"} {
		if got, err := LeadsToShare("", path); err != nil || got != "/net/files.example/a" {
			t.Errorf("%q leads to %q, %v", path, got, err)
		}
	}
}

// The computer that holds the home folder is in use anyway, so the files there count as local ones.
func TestTheHomeFolderCanLieBelowNet(t *testing.T) {
	before := realHome
	t.Cleanup(func() { realHome = before })
	realHome = func(path string) (string, error) {
		if filepath.ToSlash(path) == "/people/ann" {
			return "/net/home.example/ann", nil
		}
		return "", errors.New("the text of the home folder says enough")
	}
	for _, home := range []string{"/net/home.example/ann", "/people/ann"} {
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		for path, there := range map[string]bool{
			"/net/home.example/ann/.config/a": false, "/net/HOME.example": false,
			"/net/files.example/a": true, "/net/home.example/../files.example/a": true,
		} {
			if got := NetworkShare(path); (got != "") != there {
				t.Errorf("home at %s: %s is on %q", home, path, got)
			}
		}
	}
}

// The system connects a name below each of these folders at the first look at it. The folder itself is local.
func TestThePlacesWhereTheSystemConnectsAComputer(t *testing.T) {
	t.Setenv("HOME", "/people/ann")
	t.Setenv("USERPROFILE", "/people/ann")
	for path, want := range map[string]string{
		"/net/files.example/a": `\net\files.example`, "/afs/cell.example/a": `\afs\cell.example`, "/cifs/files.example": `\cifs\files.example`,
		"/System/Volumes/Data/net/files.example/a": `\net\files.example`, "/.nofollow/net/files.example/a": `\net\files.example`,
		"/.nofollow/System/Volumes/Data/net/files.example/a": `\net\files.example`, "/\u017fystem/Volumes/Data/net/files.example/a": `\net\files.example`,
		"/net": "", "/afs/": "", "/cifs/.": "", "/.nofollow/net": "", "/net/../etc/a": "", "/network/a": "", "/srv/net/a": "",
		"/System/Volumes/Data/Users/ann": "", "/.nofollow/Users/ann": "", "net/a": "",
	} {
		if got := NetworkShare(path); got != want {
			t.Errorf("%s is on %q, want %q", path, got, want)
		}
	}
}
