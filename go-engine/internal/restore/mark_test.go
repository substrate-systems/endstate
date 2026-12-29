// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"testing"
)

// Some editors of Windows begin a file in UTF-8 with a byte order mark.
func TestAMergeReadsAFileThatBeginsWithAMark(t *testing.T) {
	const mark = "\ufeff"
	tests := []struct {
		name, kind, saved, own, want, status string
	}{
		{"keys of the computer stay", "merge-json", `{"size":12}`, mark + `{"theme":"dark"}`, mark + "{\n  \"size\": 12,\n  \"theme\": \"dark\"\n}\n", "restored"},
		{"only the save has the mark", "merge-json", mark + `{"size":12}`, `{"theme":"dark"}`, "{\n  \"size\": 12,\n  \"theme\": \"dark\"\n}\n", "restored"},
		{"no file on the computer", "merge-json", mark + `{"size":12}`, "", "{\n  \"size\": 12\n}\n", "restored"},
		{"nothing to change", "merge-json", `{"theme":"dark"}`, mark + `{"theme":"dark"}`, mark + `{"theme":"dark"}`, "skipped_up_to_date"},
		{"a mark alone", "merge-json", `{"size":12}`, mark, mark + "{\n  \"size\": 12\n}\n", "restored"},
		{"lines of the computer stay", "merge-ini", "[view]\nsize=12\n", mark + "[view]\ntheme=dark\n", mark + "[view]\ntheme=dark\nsize=12\n", "restored"},
		{"a line that is there", "append", mark + "one\ntwo\n", "one\n", "one\ntwo\n", "restored"},
		{"a first line with the mark", "append", "one\ntwo\n", mark + "one\n", mark + "one\ntwo\n", "restored"},
		{"all lines are there", "append", mark + "one\n", "one\n", "one\n", "skipped_up_to_date"},
	}
	for _, test := range tests {
		t.Run(test.kind+" "+test.name, func(t *testing.T) {
			folder := t.TempDir()
			source, target := filepath.Join(folder, "saved"), filepath.Join(folder, "own")
			os.WriteFile(source, []byte(test.saved), 0o644)
			if test.own != "" {
				os.WriteFile(target, []byte(test.own), 0o644)
			}
			merge := map[string]func(RestoreAction, string, string, RestoreOptions) (*RestoreResult, error){
				"merge-json": RestoreMergeJson, "merge-ini": RestoreMergeIni, "append": RestoreAppend,
			}[test.kind]
			entry := RestoreAction{Type: test.kind, Source: source, Target: target, Backup: true}
			result, err := merge(entry, source, target, RestoreOptions{BackupDir: filepath.Join(folder, "backups"), RunID: "test"})
			if err != nil || result.Status != test.status {
				t.Fatalf("got %+v, %v", result, err)
			}
			if got, _ := os.ReadFile(target); string(got) != test.want {
				t.Errorf("got  %q\nwant %q", got, test.want)
			}
		})
	}
}
