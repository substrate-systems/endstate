// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package native

import (
	"fmt"
	"os"
	"testing"
)

// An administrator run trusts a program, a catalogue and a receipt only when nobody else can change
// them. Each path fails for one reason alone, and Linux has all of them without administrator rights.
func TestOnlyAPathThatNobodyElseCanChangeIsTrusted(t *testing.T) {
	process := fmt.Sprintf("/proc/%d", os.Getpid())
	for _, test := range []struct {
		name, path string
		want       bool
	}{
		{"a system folder", "/proc", true},
		{"a folder of the user", process, os.Geteuid() == 0},
		{"a folder that everyone can write", "/tmp", false},
		{"a system folder behind a link", "/proc/self/root/proc", false},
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
