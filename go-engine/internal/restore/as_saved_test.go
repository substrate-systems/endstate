// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file of the computer that a save would hold as the saved one stays, with what a save leaves out.
func TestACopyLeavesAFileThatASaveWouldHoldTheSame(t *testing.T) {
	asSaved := func(content []byte) ([]byte, error) {
		if bytes.Contains(content, []byte("broken")) {
			return nil, errors.New("not a settings file")
		}
		return bytes.ReplaceAll(content, []byte("password=kite9lamp\n"), nil), nil
	}
	const saved, own = "left=C:/Photos\n", "left=C:/Photos\npassword=kite9lamp\n"
	tests := map[string]struct {
		own    string
		as     func([]byte) ([]byte, error)
		status string
	}{
		"only the login more":      {own, asSaved, "skipped_up_to_date"},
		"another pair":             {strings.Replace(own, "C:", "D:", 1), asSaved, "restored"},
		"a file that is no such":   {"broken\n", asSaved, "restored"},
		"a file that is too large": {strings.Repeat("password=kite9lamp\n", 1<<18) + saved, asSaved, "restored"},
		"no file":                  {"", asSaved, "restored"},
		"no rule":                  {own, nil, "restored"},
	}
	for name, test := range tests {
		for _, dry := range []bool{true, false} {
			t.Run(name+map[bool]string{true: ", a preview"}[dry], func(t *testing.T) {
				folder := t.TempDir()
				source, target, backups := filepath.Join(folder, "saved"), filepath.Join(folder, "own"), filepath.Join(folder, "backups")
				os.WriteFile(source, []byte(saved), 0o644)
				if test.own != "" {
					os.WriteFile(target, []byte(test.own), 0o644)
				}
				entry := RestoreAction{Type: "copy", Source: source, Target: target, Backup: true, AsSaved: test.as}
				result, err := RestoreCopy(entry, source, target, RestoreOptions{BackupDir: backups, RunID: "test", DryRun: dry})
				if err != nil || result.Status != test.status {
					t.Fatalf("got %+v, %v", result, err)
				}
				want := test.own
				if !dry && test.status == "restored" {
					want = saved
				}
				if got, _ := os.ReadFile(target); string(got) != want {
					t.Errorf("the file is now %.80q", got)
				}
				_, err = os.Stat(backups)
				if made := err == nil; made != (!dry && test.status == "restored" && test.own != "") {
					t.Errorf("a backup: %v", made)
				}
			})
		}
	}
}
