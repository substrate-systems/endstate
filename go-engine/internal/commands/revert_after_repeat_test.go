// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A second restore of a save changes nothing, also when an entry is skipped or fails before it changed its
// target. So the undo still takes back the first one.
func TestARestoreThatWroteNothingIsNotTheOneToUndo(t *testing.T) {
	for _, test := range []struct {
		name, entry string
		closed      bool // the folder of the entry cannot be written
	}{
		{"the save lacks an optional file", `{"type":"copy","source":"./never-written.json","target":"~/never-written.json","backup":true,"optional":true}`, false},
		{"the save lacks a file that it needs", `{"type":"copy","source":"./never-written.json","target":"~/never-written.json","backup":true}`, false},
		{"a folder cannot be written", `{"type":"copy","source":"./settings.json","target":"~/closed/other.json","backup":true}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			home := emptyHome(t)
			if test.closed {
				closed := filepath.Join(home, "closed")
				if err := os.Mkdir(closed, 0o500); err != nil {
					t.Fatal(err)
				}
				if probe := filepath.Join(closed, "probe"); runtime.GOOS == "windows" || os.WriteFile(probe, nil, 0o600) == nil {
					t.Skip("this account can write in a folder without the right to")
				}
				t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
			}
			target := filepath.Join(home, "settings.json")
			putFile(t, target, "before")
			dir := t.TempDir()
			putFile(t, filepath.Join(dir, "settings.json"), "saved")
			setup := filepath.Join(dir, "setup.jsonc")
			putFile(t, setup, `{"version":1,"name":"x","apps":[],"restore":[
 {"type":"copy","source":"./settings.json","target":"~/settings.json","backup":true},
 `+test.entry+`]}`)
			for range 2 {
				_, _ = RunRestore(RestoreFlags{Manifest: setup, EnableRestore: true}) // one failed entry is an error of the run
				if data, _ := os.ReadFile(target); string(data) != "saved" {
					t.Fatalf("after a restore: %q", data)
				}
			}
			if _, err := RunRevert(RevertFlags{}); err != nil {
				t.Fatalf("%+v", err)
			}
			if data, _ := os.ReadFile(target); string(data) != "before" {
				t.Errorf("after the undo: %q", data)
			}
		})
	}
}
