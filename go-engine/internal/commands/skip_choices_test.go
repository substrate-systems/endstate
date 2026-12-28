// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

func TestApplySkipSharedPackage(t *testing.T) {
	const (
		lossy  = `You left out "A", but "B" needs the same package, so the package stays.`
		chosen = `You left out "A", and the replacement that you chose for "B" is the same package. So Endstate installed neither. Take "A" back in, or choose another replacement for "B".`
		unused = `Your choices file leaves out "winget:Example.Unused", but Endstate found no app with that name in this setup. So this choice leaves out nothing.`
	)
	for _, tc := range []struct {
		name, class, choice, skip, message string
		installs                           int
	}{
		{"lossy", "lossy", `"linux::editor":{"allowLossy":true},`, "darwin::editor", lossy, 1},
		{"chosen", "exact", `"linux::editor":{"alternative":"replacement"},`, "darwin::editor", chosen, 0},
		{"match only", "exact", "", "winget:Example.MatchOnly", `Your choices file leaves out "winget:Example.MatchOnly", but Endstate found no app with that name in this setup. So this choice leaves out nothing.`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("ENDSTATE_ROOT", root)
			placeOnHostOS(t, "windows")
			writeRepoFile(t, root, "modules/apps/editor/module.jsonc", `{"id":"apps.editor","displayName":"B","sensitivity":"none",
				"matches":{"winget":["Example.MatchOnly"]},"platforms":{"linux":{"class":"exact","install":{"ref":"editor"}},
				"windows":{"class":"`+tc.class+`","note":"Some features stay behind.","install":{"ref":"Example.Editor","driver":"winget"}}}}`)
			writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"alternatives":[
				{"id":"replacement","name":"Replacement","note":"Different editor.","platform":"windows","from":["linux::editor"],"install":{"ref":"Example.Editor","driver":"winget"}}]}`)
			file := writeTempManifest(t, `{"version":1,"name":"setup","apps":[
				{"id":"a","displayName":"A","refs":{"windows":"Example.Editor","darwin":"editor"}},
				{"id":"b","displayName":"B","refs":{"linux":"editor"}}]}`)
			choices := writeTempManifest(t, `{"version":1,"target":"windows","apps":{`+tc.choice+`"`+tc.skip+`":{"skip":true},"winget:Example.Unused":{"skip":true}}}`)
			md := &mockDriver{installed: map[string]bool{}}
			withNamedDriverLanes(t, map[string]driver.Driver{"winget": md}, nil, func() {
				raw, err := RunApply(ApplyFlags{Manifest: file, Choices: choices})
				if err != nil {
					t.Fatal(err)
				}
				r := raw.(*ApplyResult)
				if md.installCalls != tc.installs || len(r.Actions) != 2 {
					t.Errorf("installed %d, actions %+v", md.installCalls, r.Actions)
				}
				var messages []string
				for _, w := range r.Warnings {
					messages = append(messages, w.Message)
				}
				for _, want := range []string{tc.message, unused} {
					if strings.Count(strings.Join(messages, "\n"), want) != 1 || strings.Count(r.String(), want) != 1 {
						t.Errorf("wanted one %q in warnings and in the text answer: %v\n%s", want, messages, r.String())
					}
				}
			})
		})
	}
}

// One broken module elsewhere in the catalogue is no reason to stop a whole setup.
func TestApplySkipBesideABrokenModule(t *testing.T) {
	writeRowsCatalogue(t)
	writeRepoFile(t, resolveRepoRootFn(), "modules/apps/unreadable/module.jsonc", "{")
	placeOnHostOS(t, "windows")
	file := writeTempManifest(t, `{"version":1,"name":"setup","apps":[
		{"id":"tool","refs":{"windows":"Example.Alpha"}},
		{"id":"out","refs":{"windows":"Example.Out"}}]}`)
	choices := writeTempManifest(t, `{"version":1,"target":"windows","apps":{"winget:Example.Out":{"skip":true}}}`)
	md := &mockDriver{installed: map[string]bool{}}
	withMockDriver(md, func() {
		if _, err := RunApply(ApplyFlags{Manifest: file, Choices: choices}); err != nil || md.installCalls != 1 {
			t.Fatalf("expected one install, got %+v and %d installs", err, md.installCalls)
		}
	})
}

func TestOnlyKeepsAnExactSkip(t *testing.T) {
	writeRowsCatalogue(t)
	placeOnHostOS(t, "windows")
	file := writeTempManifest(t, `{"version":1,"name":"setup","apps":[
		{"id":"a","refs":{"windows":"Example.Shared","linux":"older-name"}},
		{"id":"b","refs":{"windows":"Example.Shared"}}]}`)
	choices := writeTempManifest(t, `{"version":1,"target":"windows","apps":{"linux::older-name":{"skip":true}}}`)
	md := &mockDriver{installed: map[string]bool{}}
	withMockDriver(md, func() {
		raw, err := RunApply(ApplyFlags{Manifest: file, Choices: choices, Only: "b"})
		if err != nil {
			t.Fatal(err)
		}
		r := raw.(*ApplyResult)
		if md.installCalls != 0 || len(r.Actions) != 1 || r.Actions[0].ID != "b" || r.Actions[0].Reason != "excluded_by_profile" ||
			r.Actions[0].Mapping == nil || r.Actions[0].Mapping.Note != `You left out "a", and this is the same package.` {
			t.Fatalf("expected the selected row to stay out, got %d installs and %+v", md.installCalls, r.Actions)
		}
	})
}
