// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"io"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// A password on a save and the system that it is from change nothing for an app from a link. While a save is
// locked, no command says anything of its apps or asks for an address.
func TestEachSaveGivesTheSameAnswerForAnAppFromALink(t *testing.T) {
	for _, test := range []struct{ here, want string }{{"windows", manifest.LinkCanInstall}, {"linux", manifest.LinkOtherSystem}} {
		b := newLinkBox(t, test.here)
		answer := func(save string) string {
			t.Helper()
			planned := b.plan(PlanFlags{Manifest: save}).row("tool")
			preview := b.apply(ApplyFlags{Manifest: save, DryRun: true}).rows()["tool"]
			if planned.Link == nil || planned.Link.State != test.want || planned.Link.SHA256 != sumOf("tool") || preview.Link == nil {
				t.Fatalf("on %s, %s: the plan has %+v with the link %+v, the preview %+v", test.here, filepath.Base(save), planned, planned.Link, preview)
			}
			said, err := json.Marshal([]any{planned, preview, b.verify(save)["tool"]})
			if err != nil {
				t.Fatal(err)
			}
			return string(said)
		}
		first := ""
		for _, from := range []string{"windows", "linux", "darwin"} {
			setup := b.write(from+".jsonc", `{"version": 1, "name": "example", "captureOs": "`+from+`", "apps": [`+linkRow("tool")+`]}`)
			save, locked, opened := filepath.Join(b.root, from+".endstate"), filepath.Join(b.root, from+"-locked.endstate"), filepath.Join(b.root, from+"-opened.endstate")
			if err := bundle.CreateBundle(setup, nil, save, "test-1.0"); err != nil {
				t.Fatal(err)
			}
			plain := answer(save)
			if first == "" {
				first = plain
			}
			if plain != first {
				t.Errorf("on %s, a save from %s:\n%s\nwant\n%s", test.here, from, plain, first)
			}
			if _, err := runLock(save, locked, typed(t, inventedPassword, io.Discard), manifest.CheckBundle); err != nil {
				t.Fatalf("lock: %+v", err)
			}
			for command, run := range map[string]func() (any, *envelope.Error){
				"plan":   func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: locked}) },
				"apply":  func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: locked, Links: b.approve("tool")}) },
				"verify": func() (any, *envelope.Error) { return RunVerify(VerifyFlags{Manifest: locked}) },
			} {
				b.on(func() {
					if _, err := run(); err == nil || err.Code != envelope.ErrSaveLocked {
						t.Errorf("on %s, %s of a locked save from %s: %+v", test.here, command, from, err)
					}
				})
			}
			if _, err := runUnlock(locked, opened, typed(t, inventedPassword, io.Discard), manifest.CheckBundle, nil); err != nil {
				t.Fatalf("unlock: %+v", err)
			}
			if got := answer(opened); got != plain {
				t.Errorf("on %s, the opened save from %s:\n%s\nwant\n%s", test.here, from, got, plain)
			}
		}
		if len(b.fetched) != 0 {
			t.Errorf("on %s, somebody asked for %v", test.here, b.fetched)
		}
	}
}
