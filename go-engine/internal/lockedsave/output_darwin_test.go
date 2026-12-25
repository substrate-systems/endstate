// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package lockedsave

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// A folder can pass on entries of its access list, and the mode 0600 does not stop those.
func TestTheUnlockedFileTakesNoAccessListFromItsFolder(t *testing.T) {
	locked, folder := lockedFile(t, []byte("content")), t.TempDir()
	run := func(name string, arguments ...string) string {
		output, err := exec.Command(name, arguments...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, output)
		}
		return string(output)
	}
	const entry = "everyone"
	run("/bin/chmod", "+a", entry+" allow read,file_inherit", folder)
	write(t, filepath.Join(folder, "ordinary"), nil)
	if control := run("/bin/ls", "-le", filepath.Join(folder, "ordinary")); !strings.Contains(control, entry) {
		t.Fatalf("the folder passes nothing on, so this test shows nothing: %s", control)
	}
	defer checkpoint.Observe(func(step, path string) {
		if step == "created" {
			return // it is empty until it is opened
		}
		if list := run("/bin/ls", "-le", path); strings.Contains(list, entry) {
			t.Errorf("%s: %s", step, list)
		}
	})()
	if err := Unlock(locked, filepath.Join(folder, "out.endstate"), password, anySave); err != nil {
		t.Error(err)
	}
}
