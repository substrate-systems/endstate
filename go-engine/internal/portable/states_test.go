// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// The rows "Settings file" of the state table in the design of
// add-cross-os-transfer. Each content is what capture, plan and apply meet, and
// what an undo meets when the person changed the file after the apply.
func TestEveryStateOfASettingsFile(t *testing.T) {
	catalog := shippedCatalog(t)
	const absent, link = "absent", "link"
	const fromApply, fromPerson, waits = "takes back", "keeps and closes", "stays open"
	// undone is what an undo does when apply replaced a value, and undoneNew when
	// apply made the file.
	type state struct{ content, captured, inspected, undone, undoneNew string }
	for _, app := range []struct {
		module, ref, id, value, file, before string
		copied                               string // the distribution package that provides the app, if any
		states                               map[string]state
	}{
		{"apps.vscode", "com.visualstudio.code", "editor.tabSize", "3", "Code/User/settings.json", `{"editor.tabSize": 8}`, "", map[string]state{
			"the same value":           {`{"editor.tabSize": 3}`, "3", "present", fromApply, fromApply},
			"another value":            {`{"editor.tabSize": 5}`, "5", "drift", fromPerson, fromPerson},
			"no file":                  {absent, ReasonNoFile, "drift", fromPerson, fromApply},
			"no key":                   {`{"editor.wordWrap": "on"}`, "", "drift", fromPerson, fromApply},
			"emptied":                  {"", "", ReasonUnreadable, fromPerson, fromPerson},
			"a value outside the type": {`{"editor.tabSize": "wide"}`, ReasonNotCarried, ReasonUnreadable, fromPerson, fromPerson},
			"broken":                   {`{"editor.tabSize":`, ReasonUnreadable, ReasonUnreadable, waits, waits},
			"a link to a valid file":   {link, ReasonUnreadable, ReasonUnreadable, fromPerson, fromPerson},
		}},
		{"apps.keepassxc", "org.keepassxc.KeePassXC", "appearance.compact", "true", "keepassxc/keepassxc.ini", "[GUI]\nCompactMode=false\n", "", map[string]state{
			"the same value":           {"[GUI]\nCompactMode=true\n", "true", "present", fromApply, fromApply},
			"another value":            {"[GUI]\nCompactMode=false\n", "false", "drift", fromApply, fromPerson}, // the value before the apply
			"no file":                  {absent, ReasonNoFile, "drift", fromPerson, fromApply},
			"no key":                   {"[GUI]\nMovableToolbar=true\n", "", "drift", fromPerson, fromApply},
			"emptied":                  {"", "", "drift", fromPerson, fromApply},
			"a value outside the type": {"[GUI]\nCompactMode=perhaps\n", ReasonNotCarried, ReasonUnreadable, fromPerson, fromPerson},
			"broken":                   {"[GUI\n", ReasonUnreadable, ReasonUnreadable, waits, waits},
			"a link to a valid file":   {link, ReasonUnreadable, ReasonUnreadable, fromPerson, fromPerson},
		}},
		// One value that is no number makes the whole file unreadable, so an undo waits.
		// Only for a distribution package does apply make the file.
		{"apps.libreoffice", "org.libreoffice.LibreOffice", "calc.enterDirection", "3", "libreoffice/4/user/registrymodifications.xcu", officeDirection("2"), "apt:libreoffice-core", map[string]state{
			"the same value":           {officeDirection("3"), "3", "present", fromApply, fromApply},
			"another value":            {officeDirection("1"), "1", "drift", fromPerson, fromPerson},
			"no file":                  {absent, ReasonNoFile, "drift", fromPerson, fromApply},
			"no key":                   {officeHead + officeItem("Calc/Input", "MoveSelection", "true") + officeTail, "", "drift", fromPerson, fromApply},
			"emptied":                  {"", ReasonUnreadable, ReasonUnreadable, waits, waits},
			"a value outside the list": {officeDirection("4"), ReasonNotCarried, ReasonUnreadable, fromPerson, fromPerson},
			"a value outside the type": {officeDirection("down"), ReasonUnreadable, ReasonUnreadable, waits, waits},
			"broken":                   {officeHead, ReasonUnreadable, ReasonUnreadable, waits, waits},
			"a link to a valid file":   {link, ReasonUnreadable, ReasonUnreadable, fromPerson, fromPerson},
		}},
	} {
		for name, want := range app.states {
			t.Run(app.module+", "+name, func(t *testing.T) {
				if want.content == link && runtime.GOOS == "windows" {
					t.Skip("creating a symbolic link needs a privilege the Windows runner may lack")
				}
				home := t.TempDir()
				t.Setenv("XDG_CONFIG_HOME", "")
				file := ".var/app/" + app.ref + "/config/" + app.file
				if app.copied != "" {
					file = ".config/" + app.file
				}
				put := func() {
					t.Helper()
					path := filepath.Join(home, file)
					if err := os.RemoveAll(path); err != nil {
						t.Fatal(err)
					}
					switch want.content {
					case absent:
					case link:
						putSettings(t, home, "elsewhere", app.before)
						if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(filepath.Join(home, "elsewhere"), path); err != nil {
							t.Fatal(err)
						}
					default:
						putSettings(t, home, file, want.content)
					}
				}
				apps := []manifest.App{{ID: "app", Installed: true, Driver: "flatpak", Refs: map[string]string{"linux": app.ref}, Copy: manifest.InstalledCopy{Package: app.copied}}}
				setting := manifest.PortableSetting{AppID: "app", ModuleID: app.module, ID: app.id, SourceOS: "windows", Value: json.RawMessage(app.value)}

				put()
				m := catalog[app.module]
				def := m.PortableSettings[app.id]
				value, _, _, reason := capturePreference(home, "linux", m, apps, def, def.Targets["linux"])
				if got := cmp.Or(string(value), reason); got != want.captured {
					t.Errorf("capture gives %q, want %q", got, want.captured)
				}
				result, change := catalog.Inspect(home, "linux", apps, setting)
				if got := cmp.Or(result.Reason, result.Status); got != want.inspected || (change != nil) != (want.inspected == "drift") {
					t.Errorf("plan gives %+v, want %q", result, want.inspected)
				}

				for before, wantUndo := range map[string]string{app.before: want.undone, absent: want.undoneNew} {
					if err := os.RemoveAll(filepath.Join(home, file)); err != nil {
						t.Fatal(err)
					}
					if before != absent {
						putSettings(t, home, file, before)
					}
					_, change := catalog.Inspect(home, "linux", apps, setting)
					if change == nil {
						t.Fatal("nothing to apply")
					}
					if err := catalog.Execute(home, "linux", *change, false, false); err != nil {
						t.Fatal(err)
					}
					put()
					undone := fromApply
					if err := catalog.Execute(home, "linux", *change, true, false); IsConflict(err) {
						undone = fromPerson
					} else if err != nil {
						undone = waits
					}
					if undone != wantUndo {
						t.Errorf("undo to %q %s, want %s", before, undone, wantUndo)
					}
					left := want.content
					switch {
					case name == "the same value" && before != absent:
						left = before
					case left == absent, left == link, wantUndo == fromApply:
						continue // no file of its own to compare, or apply's own to clear away
					}
					if data, err := os.ReadFile(filepath.Join(home, file)); err != nil || string(data) != left {
						t.Errorf("undo to %q left %q (%v), want %q", before, data, err, left)
					}
				}
			})
		}
	}
}

func officeDirection(value string) string {
	return officeHead + officeItem("Calc/Input", "MoveSelectionDirection", value) + officeTail
}
