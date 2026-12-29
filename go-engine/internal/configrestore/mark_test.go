// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/migration"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// Some editors of Windows begin a file in UTF-8 with a byte order mark.
func TestMaterializeReadsAFileThatBeginsWithAMark(t *testing.T) {
	const mark = "\ufeff"
	for _, test := range []struct{ kind, saved, own, want string }{
		{"merge-json", `{"size":12}`, mark + `{"theme":"dark"}`, mark + "{\n  \"size\": 12,\n  \"theme\": \"dark\"\n}\n"},
		{"merge-json", mark + `{"size":12}`, `{"theme":"dark"}`, "{\n  \"size\": 12,\n  \"theme\": \"dark\"\n}\n"},
		{"merge-ini", "[view]\nsize=12\n", mark + "[view]\ntheme=dark\n", mark + "[view]\ntheme=dark\nsize=12\n"},
		{"append", mark + "one\ntwo\n", "one\n", "one\ntwo\n"},
		{"append", "one\ntwo\n", mark + "one\n", mark + "one\ntwo\n"},
	} {
		stage, host := t.TempDir(), t.TempDir()
		writeTestFile(t, filepath.Join(stage, "saved"), test.saved)
		writeTestFile(t, filepath.Join(host, "own"), test.own)
		got, err := Materialize(context.Background(), Request{
			Stage: &migration.StageResult{Root: stage, TargetGeneration: "g2"},
			Plan: testPlan(host, modules.GenerationDef{ID: "g2", Restore: []modules.RestoreDef{
				{Type: test.kind, Source: "saved", Target: instancePath("own")},
			}}),
		})
		if err != nil || len(got.Actions) != 1 {
			t.Errorf("%s: got %+v, %v", test.kind, got, err)
		} else if content := string(got.Actions[0].DesiredContent); content != test.want {
			t.Errorf("%s: got  %q\nwant %q", test.kind, content, test.want)
		}
	}
}
