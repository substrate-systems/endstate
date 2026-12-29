// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// An administrator run trusts a program, a catalogue and a receipt only when nobody else can change
// them. Linux has all these paths without administrator rights.
func TestOnlyAPathThatNobodyElseCanChangeIsTrusted(t *testing.T) {
	if info, err := os.Lstat("/"); err != nil || info.Sys().(*syscall.Stat_t).Uid != 0 {
		t.Skip("the system folders do not belong to the administrator here, as in some sandboxes")
	}
	process := fmt.Sprintf("/proc/%d", os.Getpid())
	for _, test := range []struct {
		name, path string
		want       bool
	}{
		{"a system folder", "/proc", true},
		{"a folder of the user", process, os.Geteuid() == 0},
		{"a folder that everyone can write", "/tmp", false},
	} {
		info, err := os.Lstat(test.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := trustedPath(test.path, info); (err == nil) != test.want {
			t.Errorf("%s: trustedPath(%s) = %v, want trusted %v", test.name, test.path, err, test.want)
		}
	}
}

// The administrator owns the link, the folder and the file here, so only the link itself is a reason to refuse.
func TestASystemFileBehindALinkIsNotTrusted(t *testing.T) {
	for _, path := range []string{"/lib/os-release", "/bin/bash"} {
		folder, err := os.Lstat(filepath.Dir(path))
		if err != nil || folder.Mode()&os.ModeSymlink == 0 {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		if trustedPath(real, info) != nil {
			continue
		}
		if trustedPath(path, info) == nil {
			t.Errorf("trustedPath(%s) trusts a file behind the link %s", path, filepath.Dir(path))
		}
		return
	}
	t.Skip("this system has no trusted file behind a link")
}
