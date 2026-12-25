// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import "testing"

func TestAModuleKnowsWhichChecksAreForSettings(t *testing.T) {
	module := &Module{
		Restore: []RestoreDef{
			{Type: "copy", Source: "./payload/apps/demo/config", Target: `%APPDATA%\Demo\config`},
			{Type: "copy", Source: "./payload/apps/demo/shared.ini", Target: `%ProgramFiles%\Demo\shared.ini`},
			{Type: "delete-glob", Target: `%APPDATA%\Demo\cache`, Pattern: "*"},
		},
		Capture: &CaptureDef{Files: []CaptureFile{{Source: `%ProgramData%\Demo`, Dest: "data"}}},
		Secrets: &SecretsDef{Files: []string{`%ProgramFiles%\Demo\license.key`}},
	}
	for checked, want := range map[string]struct {
		settings bool
		source   string // what a save has to hold for the check to stay
	}{
		`%APPDATA%\Demo`:                        {true, "./payload/apps/demo/config"},
		`%AppData%\demo\CONFIG`:                 {true, "./payload/apps/demo/config"},
		`%APPDATA%\Demo\config\a\b.json`:        {true, "payload/apps/demo/config/a/b.json"},
		`%APPDATA%\Demo\config.json`:            {true, ""},
		`%APPDATA%\Demo\cache`:                  {true, ""},
		`%APPDATA%\Demo\demo.exe`:               {false, ""},
		`%LOCALAPPDATA%\Programs\Demo`:          {false, ""},
		`%ProgramFiles%\Demo`:                   {false, "./payload/apps/demo/shared.ini"},
		`%ProgramFiles%\Demo\readme.txt`:        {false, ""},
		`%ProgramFiles%\Demo\shared.ini`:        {true, "./payload/apps/demo/shared.ini"},
		`%ProgramFiles%\Demo\license.key`:       {true, ""},
		`%ProgramData%\Demo\accounts\list.json`: {true, ""},
	} {
		verify := VerifyDef{Type: "file-exists", Path: checked}
		if got := module.ChecksSettings(verify); got != want.settings {
			t.Errorf("%s is a settings check: %v, want %v", checked, got, want.settings)
		}
		if module.Brings(verify, func(string) bool { return false }) {
			t.Errorf("an empty save brings %s", checked)
		}
		if got := module.Brings(verify, func(source string) bool { return source == want.source }); got != (want.source != "") {
			t.Errorf("a save with %q brings %s: %v", want.source, checked, got)
		}
	}
	if module.ChecksSettings(VerifyDef{Type: "command-exists", Command: "demo"}) {
		t.Error("a check for a command is one for settings")
	}
}
