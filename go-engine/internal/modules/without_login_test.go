// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"strings"
	"testing"
)

// A rule that cannot hold is a fault of the module, so that no save meets it.
func TestARuleForASaveWithoutLoginIsChecked(t *testing.T) {
	const file = `%APPDATA%\Example\login.xml`
	for name, test := range map[string]struct {
		change func(mod *Module, rule *FileWithoutLogin)
		want   string
	}{
		"good":                       {func(*Module, *FileWithoutLogin) {}, ""},
		"a file that is not private": {func(mod *Module, _ *FileWithoutLogin) { mod.Secrets.Files = []string{`%APPDATA%\Example`} }, "secrets.files"},
		"a file that is not read":    {func(mod *Module, _ *FileWithoutLogin) { mod.Capture.Files[0].Source = `%APPDATA%\Example` }, "capture.files"},
		"no capture":                 {func(mod *Module, _ *FileWithoutLogin) { mod.Capture = nil }, "capture.files"},
		"a file with a list":         {func(mod *Module, _ *FileWithoutLogin) { mod.Capture.Files[0].IncludeGlobs = []string{"*.xml"} }, "capture.files"},
		"two rules": {func(mod *Module, rule *FileWithoutLogin) {
			mod.Secrets.WithoutLogin = append(mod.Secrets.WithoutLogin, *rule)
		}, "two rules"},
		"another format":       {func(_ *Module, rule *FileWithoutLogin) { rule.Format = "ini" }, "format"},
		"no words":             {func(_ *Module, rule *FileWithoutLogin) { rule.What = " " }, "what and names"},
		"no names":             {func(_ *Module, rule *FileWithoutLogin) { rule.Names = nil }, "what and names"},
		"setup without words":  {func(_ *Module, rule *FileWithoutLogin) { rule.Setup = " " }, "setup needs"},
		"empty without a name": {func(_ *Module, rule *FileWithoutLogin) { rule.Empty[0].Name = "" }, "needs a name"},
		"a broken unless":      {func(_ *Module, rule *FileWithoutLogin) { rule.Empty[0].Unless = "(" }, "missing closing"},
		"a broken match":       {func(_ *Module, rule *FileWithoutLogin) { rule.Replace[0].Match = "(" }, "missing closing"},
		"a match of nothing":   {func(_ *Module, rule *FileWithoutLogin) { rule.Replace[0].Match = "a*" }, "empty value"},
		"a broken form":        {func(_ *Module, rule *FileWithoutLogin) { rule.Forms[0].Is = "(" }, "missing closing"},
		"half a form":          {func(_ *Module, rule *FileWithoutLogin) { rule.Forms[0].Is = "" }, "of and is"},
	} {
		t.Run(name, func(t *testing.T) {
			mod := &Module{ID: "apps.example", DisplayName: "Example", Matches: MatchCriteria{Winget: []string{"Example.Example"}},
				Capture: &CaptureDef{Files: []CaptureFile{{Source: file, Dest: "apps/example/login.xml", Optional: true}}},
				Secrets: &SecretsDef{Files: []string{file}, WithoutLogin: []FileWithoutLogin{{
					File: file, Format: FormatXML, What: "the options", Names: []string{"Options"},
					Empty: []EmptiedName{{Name: "Notes"}}, Replace: []ReplacedText{{Match: "a+"}}, Forms: []ValueForm{{Of: "a", Is: "b"}},
				}}},
			}
			test.change(mod, &mod.Secrets.WithoutLogin[0])
			err := validateModule(mod, "module.jsonc")
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("%v, want %q", err, test.want)
			}
		})
	}
}
