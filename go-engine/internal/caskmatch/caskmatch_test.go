// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package caskmatch

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The last two and kicad are entries of Homebrew's public list, without the parts that say nothing here. The others are
// invented.
const casks = `{"formulae":[],"casks":[
	{"token":"player","name":["Player","Example Player"],"artifacts":[{"app":["Player.app"],"target":"/Applications/Player.app"},{"uninstall":[{"quit":"org.example.helper"}]}]},
	{"token":"older","old_tokens":["oldest"],"artifacts":[{"app":["Older.app"]},{"app":["Old name.app",{"target":"New name.app"}]}]},
	{"token":"call","artifacts":[{"pkg":["call.pkg"]},{"uninstall":[{"quit":"org.example.call","delete":["/Applications/Call.app","~/Applications/Call Home.app","$APPDIR/Call Tool*.app","/Library/Call"]}]}]},
	{"token":"write","artifacts":[{"pkg":["write.pkg"]},7,{"uninstall":[{"quit":["org.example.Write","org.example.other.*"],"login_item":"Notes","launchctl":"org.example.notes"}]}]},
	{"token":"kicad","artifacts":[{"suite":["KiCad"],"target":"/Applications/KiCad"},{"zap":[{"trash":["~/Library/Preferences/kicad"]}]}]},
	{"token":"older-suite","artifacts":[{"suite":["Office"]}]},
	{"token":"bad-suite","artifacts":[{"suite":["."],"target":"/Applications"}]},
	{"token":"unity","artifacts":[{"pkg":["Unity.pkg"]},{"uninstall":[{"quit":"com.unity3d.UnityEditor5.x","pkgutil":"com.unity3d.UnityEditor5.x","delete":"/Applications/Unity"}]},
		{"zap":[{"quit":"com.unity3d.unityhub","delete":"/Applications/Unity Hub.app","trash":["~/Library/Preferences/com.unity3d.unityhub.plist"]}]}]},
	{"token":"mactex","artifacts":[{"pkg":["mactex.pkg"]},{"uninstall":[{"pkgutil":["org.tug.mactex.gui2026"],"delete":["/Applications/TeX"]}]},
		{"zap":[{"trash":["~/Library/Preferences/TeXShop.plist","~/Library/Containers/TeXShop"]}]}]}]}`

func TestToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	list, err := ReadInstalled(strings.NewReader(casks))
	if err != nil {
		t.Fatal(err)
	}
	if a, b, c := list.Name("player"), list.Name("call"), list.Name("none"); a != "Player" || b != "" || c != "" {
		t.Errorf("the names are %q, %q and %q", a, b, c)
	}
	for _, app := range []struct{ path, id, token, only string }{
		{"/Applications/player.APP", "", "player", "player.app"},
		{"/Applications/Older.app", "", "older", "older.app"},
		{"/Applications/New name.app", "", "older", "new name.app"},
		{"/Applications/Old name.app", "", "", ""},
		{"/Applications/Helper.app", "org.example.helper", "", ""}, // the cask names its app, and this is another one
		{"/Applications/Notes.app", "org.example.notes", "", ""},

		{"/Applications/Call.app", "org.example.call", "call", ""},
		{"/Applications/Call Tool 2.app", "", "call", ""},
		{filepath.Join(home, "Applications", "Call Home.app"), "", "call", ""},
		{"/Applications/Call Home.app", "", "", ""},
		{"/Applications/Old/Call.app", "org.example.call", "", ""}, // a second copy, which the cask leaves where it is

		{"/Applications/Any name.app", "org.example.write", "write", "org.example.write"},
		{"/Applications/Any name.app", "org.example.other.one", "", ""}, // a pattern is no identifier
		{"/Applications/Any name.app", "", "", ""},

		{"/Applications/KiCad/PCB Editor.app", "org.kicad.pcbnew", "kicad", ""},
		{"/applications/KiCad", "", "kicad", ""},
		{"/Applications/KiCad 7/KiCad.app", "org.kicad.kicad", "", ""},
		{"/Applications/Office/Letter.app", "", "older-suite", ""},

		{"/Applications/Unity/Unity.app", "com.unity3d.UnityEditor5.x", "unity", "com.unity3d.unityeditor5.x"},
		{"/Applications/Unity Hub.app", "com.unity3d.unityhub", "", ""},
		{"/Applications/TeXShop.app", "TeXShop", "", ""},
	} {
		if token, only := list.Token(app.path, app.id); token != app.token || only != app.only {
			t.Errorf("Token(%q, %q) = %q, %q, want %q, %q", app.path, app.id, token, only, app.token, app.only)
		}
	}
	for token, want := range map[string]bool{"player": true, "oldest": true, "notes": false} {
		if list.Has(token) != want {
			t.Errorf("Has(%q) = %t", token, !want)
		}
	}

	var asked []string
	list.AskReceipts(func(ids []string) []string {
		asked = append(asked, ids...)
		if ids[0] == "org.tug.mactex.gui2026" {
			return []string{"/Applications/TeX/TeXShop.app"}
		}
		return nil
	})
	if !slices.Equal(asked, []string{"com.unity3d.UnityEditor5.x", "org.tug.mactex.gui2026"}) {
		t.Errorf("it asked for %q", asked)
	}
	if token, _ := list.Token("/Applications/TeX/TeXShop.app", "TeXShop"); token != "mactex" {
		t.Errorf("the app of a receipt has the cask %q", token)
	}
	if token, _ := list.Token("/Applications/TeXShop.app", "TeXShop"); token != "" {
		t.Errorf("the copy that a person put there has the cask %q", token)
	}
}

func TestReadInstalledRefusesAnotherAnswer(t *testing.T) {
	if list, err := ReadInstalled(strings.NewReader(`{"formulae":[],"casks":[]}`)); err != nil || list.Has("player") {
		t.Errorf("a list without casks gives %v", err)
	}
	for _, text := range []string{"", "[]", "{}", "null", `{"casks":null}`, `{"casks":[`, "Error: x"} {
		if _, err := ReadInstalled(strings.NewReader(text)); err == nil {
			t.Errorf("%q is a list", text)
		}
	}
}

// endless is an answer that never ends.
type endless struct{ given int }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	e.given += len(p)
	return len(p), nil
}

func TestReadInstalledEndsWithAnEndlessAnswer(t *testing.T) {
	from := &endless{}
	if _, err := ReadInstalled(from); err == nil || from.given > maxList+1<<20 {
		t.Errorf("it took %d bytes: %v", from.given, err)
	}
}

// An app can come without an administrator and still need one to go, for a service or a file outside its folder.
func TestWhoNeedsAnAdministrator(t *testing.T) {
	there := func(pattern string) bool {
		return pattern == "/Library/Example/*" || pattern == "/Applications/Old.app"
	}
	locked := func(place Place) bool {
		return place == Place{Path: "/Applications/Of Root.app"} || place == Place{Path: "/usr/local/bin/{note,notes}", Pattern: true, Link: "/Notes.app/"} || place == Place{Path: "/Library/Of Root", Pattern: true}
	}
	for name, test := range map[string]struct {
		artifact   string
		needs, may bool
	}{
		"nothing":                     {`{"uninstall": [{}]}`, false, false},
		"it only ends the app":        {`{"uninstall": [{"quit": "org.example.notes"}]}`, false, false},
		"a service":                   {`{"uninstall": [{"launchctl": "org.example.helper", "quit": "org.example.notes"}]}`, false, true},
		"a file that is there":        {`{"uninstall": [{"launchctl": "org.example.helper", "delete": ["/Library/Gone", "/Library/Example/*"]}]}`, true, true},
		"an app of it that is there":  {`{"uninstall": [{"delete": "$APPDIR/Old.app"}]}`, true, false},
		"a file that is gone":         {`{"uninstall": [{"delete": "/Library/Gone"}]}`, false, false},
		"a file for the bin":          {`{"uninstall": [{"trash": "/Library/Example/*"}]}`, false, false},
		"a script":                    {`{"uninstall": [{"script": {"executable": "uninstall.sh"}}]}`, false, false},
		"a script of root":            {`{"uninstall": [{"script": {"executable": "uninstall.sh", "sudo": true}}]}`, true, false},
		"a first script of root":      {`{"uninstall": [{"early_script": {"executable": "uninstall.sh", "sudo": true}}]}`, true, false},
		"an installer of its own":     {`{"installer": [{"script": {"executable": "install.sh"}}]}`, false, false},
		"an installer that is root":   {`{"installer": [{"script": {"executable": "install.sh", "sudo": true}}]}`, true, false},
		"an installer package":        {`{"pkg": ["Notes.pkg"]}`, true, false},
		"only a package for the undo": {`{"uninstall": [{"pkgutil": "org.example.notes"}]}`, true, false},
		"a part of the system":        {`{"uninstall": [{"kext": "org.example.driver"}]}`, true, false},
		"a keyboard layout":           {`{"keyboard_layout": ["Notes.bundle"], "target": "/Library/Keyboard Layouts/Notes.bundle"}`, true, false},
		"an app of this account":      {`{"app": ["Mine.app"], "target": "/Applications/Mine.app"}`, false, false},
		"an app of root":              {`{"app": ["Of Root.app"], "target": "/Applications/Of Root.app"}`, true, false},
		"a last step of root":         {`{"postflight_steps": [{"steps": [{"type": "mkdir_p"}, {"name": "sound", "sudo": true, "type": "terminate_process"}]}]}`, true, false},
		"a step of root at the undo":  {`{"uninstall_postflight_steps": [{"steps": [{"command": {"path": "/bin/ls"}, "sudo": true, "type": "run"}]}]}`, true, false},
		"a certificate":               {`{"uninstall_postflight_steps": [{"steps": [{"name": "Notes", "type": "delete_keychain_certificate"}]}]}`, true, false},
		"a file that root gets":       {`{"postflight_steps": [{"steps": [{"paths": [{"base": "staged_path", "path": "notes"}], "user": "root", "type": "set_ownership"}]}]}`, true, false},
		"its own files for itself":    {`{"postflight_steps": [{"steps": [{"paths": [{"base": "staged_path", "path": "."}, {"path": "/Library/Mine"}], "type": "set_ownership"}]}]}`, false, false},
		"files of root for itself":    {`{"uninstall_preflight_steps": [{"steps": [{"paths": [{"path": "/Library/Of Root"}], "type": "set_ownership"}]}]}`, true, false},
		"links where root has to":     {`{"uninstall_postflight_steps": [{"steps": [{"paths": [{"path": "/usr/local/bin/{note,notes}"}], "sudo": "if_needed", "symlink_target_contains": "/Notes.app/", "type": "remove"}]}]}`, true, false},
		"links of this account":       {`{"uninstall_postflight_steps": [{"steps": [{"paths": [{"path": "/usr/local/bin/{note,notes}"}], "symlink_target_contains": "/Notes.app/", "type": "remove"}]}]}`, false, false},
	} {
		list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "notes", "artifacts": [{"app": ["Notes.app"]}, ` + test.artifact + `]}]}`))
		if err != nil || list.NeedsRoot("notes", there, locked) != test.needs || list.MayNeedRoot("notes") != test.may {
			t.Errorf("%s: needs %v, may need %v, %v", name, list.NeedsRoot("notes", there, locked), list.MayNeedRoot("notes"), err)
		}
	}
}

// A no has to come before Homebrew takes anything away. The casks have the entries of Homebrew's public list. Each list is
// what is installed, and true says that the person would be asked too late.
func TestWhenHomebrewAsks(t *testing.T) {
	nothing := func(place string) bool { return place == "~/Library/LaunchAgents/org.example.helper.plist" }
	for artifacts, want := range map[string]bool{
		`{"app": ["Proxy.app"]}, {"uninstall_postflight_steps": [{"steps": [{"name": "Proxy", "type": "delete_keychain_certificate"}]}]}`: true,
		`{"keyboard_layout": ["Notes.bundle"], "target": "/Library/Keyboard Layouts/Notes.bundle"}`:                                       true,
		`{"app": ["Of Root.app"], "target": "/Applications/Of Root.app"}`:                                                                 true,
		`{"app": ["Notes.app"]}, {"uninstall": [{"script": {"executable": "gone.sh", "sudo": true}}]}`:                                    false,
		`{"app": ["Notes.app"]}, {"uninstall": [{"kext": "org.example.driver"}]}`:                                                         false,
		`{"pkg": ["Notes.pkg"]}, {"uninstall": [{"pkgutil": "org.example.notes"}]}`:                                                       false,
		// The uninstaller of the app needs nobody, and then Homebrew deletes the rest as an administrator.
		`{"pkg": ["Notes.pkg"]}, {"uninstall": [{"script": {"executable": "$APPDIR/Notes.app/gone", "args": ["uninstall"]}, "pkgutil": "org.example.notes"}]}`: true,
		`{"pkg": ["Notes.pkg"]}, {"uninstall": [{"early_script": "/Library/Notes/gone", "pkgutil": "org.example.notes"}]}`:                                     true,
		`{"pkg": ["Notes.pkg"]}, {"uninstall": [{"trash": "/Applications/Notes.app"}]}`:                                                                        true,
		// The file that starts a helper of the app lies in the folder of the person, so it goes without a question.
		`{"pkg": ["Notes.pkg"]}, {"uninstall": [{"launchctl": "org.example.helper", "pkgutil": "org.example.notes"}]}`: true,
		`{"pkg": ["Notes.pkg"]}, {"uninstall": [{"launchctl": "org.example.other", "pkgutil": "org.example.notes"}]}`:  false,
		// What the person has made lies in another folder until the new version is there.
		`{"pkg": ["Notes.pkg"]}, {"uninstall_preflight_steps": [{"steps": [{"source": {"base": "caskroom_path", "path": "base/envs"}, "type": "move"}]}]}, {"uninstall": [{"pkgutil": "org.example.notes"}]}`: true,
		`{"pkg": ["Notes.pkg"]}, {"uninstall_preflight_steps": [{"steps": [{"name": "Notes", "type": "terminate_process"}]}]}, {"uninstall": [{"pkgutil": "org.example.notes"}]}`:                             false,
		`{"app": ["Of Root.app"], "target": "/Applications/Of Root.app"}, {"uninstall_preflight_steps": [{"steps": [{"paths": [{"path": "/Applications/Of Root.app"}], "type": "set_ownership"}]}]}`:          false,
	} {
		// The newest version asks at once. It does not count, because Homebrew removes the installed one first.
		list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "notes", "artifacts": [` + artifacts + `, {"uninstall": [{"kext": "org.example.new"}]}]}]}`))
		locked := func(place Place) bool { return place.Path == "/Applications/Of Root.app" }
		if err != nil || !list.AsksLate("notes", nothing, locked) {
			t.Errorf("%s: nothing says what is installed, and it starts. %v", artifacts, err)
		}
		list.AddInstalled(func(string) [][]byte { return [][]byte{[]byte(`{"uninstall_artifacts": [` + artifacts + `]}`)} })
		if !list.NeedsRoot("notes", nothing, locked) || list.AsksLate("notes", nothing, locked) != want {
			t.Errorf("%s: %v", artifacts, !want)
		}
	}
}

// Each kind that is not in the list could be anything, and so is a cask without a note about what is installed.
func TestWhatEndstateKnows(t *testing.T) {
	for artifact, want := range map[string]bool{
		`{"app": ["Notes.app"]}`:        true,
		`{"binary": ["notes"]}`:         true,
		`{"uninstall_preflight": null}`: false,
		`{"preflight": null}`:           false,
		`{"new_kind": ["Notes"]}`:       false,
		`{"uninstall": [{"quit": "org.example.notes", "launchctl": ["org.example.helper"]}]}`: true,
		`{"uninstall": [{"new_way": "org.example.notes"}]}`:                                   false,
		`{"uninstall": "anything"}`:                                                           false,
		`{"postflight_steps": [{"steps": [{"type": "copy"}]}]}`:                               true,
		`{"postflight_steps": [{"steps": [{"type": "new_step"}]}]}`:                           false,
		`{"installer": [{"manual": "Install Notes.app"}]}`:                                    false,
		`{"installer": [{"script": {"executable": "install.sh"}}]}`:                           true,
		`{"postflight_steps": [{"steps": [{"type": "run", "sudo": "perhaps"}]}]}`:             false,
		`{"postflight_steps": "anything"}`:                                                    false,
	} {
		for where, files := range map[string][2]string{
			"installed": {`{"app": ["Notes.app"]}`, artifact},
			"new":       {artifact, `{"app": ["Notes.app"]}`},
		} {
			list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "notes", "old_tokens": ["pad"], "artifacts": [` + files[0] + `]}]}`))
			if err != nil || list.KnowsSteps("notes") {
				t.Fatalf("%s: no note, and %v, %v", artifact, list.KnowsSteps("notes"), err)
			}
			list.AddInstalled(func(token string) [][]byte {
				if token != "pad" { // Homebrew did not move the folder yet
					return [][]byte{[]byte("damaged"), []byte(`{"uninstall_artifacts": []}`)}
				}
				return [][]byte{[]byte(`{"uninstall_artifacts": [` + files[1] + `]}`)}
			})
			if got := list.KnowsSteps("notes"); got != want {
				t.Errorf("%s, %s: %v", where, artifact, got)
			}
		}
	}
}

// Homebrew calls the app of some casks an artifact, which can be anything. What is no app, and a cask without a part,
// can hide one.
func TestAnAppUnderAnotherName(t *testing.T) {
	for artifacts, want := range map[string]string{
		`{"artifact": ["Notes.app", {"target": "/Applications/Notes.app"}], "target": "/Applications/Notes.app"}`: "notes true",
		`{"artifact": ["Notes-2.app", {"target": "$APPDIR/Notes.app"}]}`:                                          "notes true",
		`{"artifact": ["notes", {"target": "/Applications/Notes"}]}`:                                              " false",
		`{"artifact": ["notes.jar", {"target": "$APPDIR/Notes.jar"}]}`:                                            " false",
		`{"artifact": ["NOTES", {"target": "/$HOME/NOTES"}]}`:                                                     " false",
		`{"artifact": ["notes", {"target": "/$HOME/Library/Application Support/Notes"}]}`:                         " true",
		`{"artifact": ["notes.jdk", {"target": "/Library/Java/notes.jdk"}]}`:                                      " true",
		`{"input_method": ["Notes.app"]}`:                                                                         " true", // it always runs, and nobody can close it
	} {
		list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "notes", "artifacts": [` + artifacts + `]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		token, _ := list.Token("/Applications/Notes.app", "")
		if got := fmt.Sprint(token, " ", list.NamesApps("notes")); got != want {
			t.Errorf("%s: %q, want %q", artifacts, got, want)
		}
	}
}

// A person can have a folder of their own for the apps of Homebrew. Its list says so, and its notes about the installed
// version do not. Nothing in the usual folder belongs to the cask then.
func TestAFolderOfThePersonForApps(t *testing.T) {
	for _, note := range []string{
		`{"app": ["Notes-1.app"]}, {"uninstall": [{"delete": "$APPDIR/Notes Helper.app"}]}`,
		`{"app": ["Notes-1.app"], "target": "$APPDIR/Notes-1.app"}, {"uninstall": [{"delete": "$APPDIR/Notes Helper.app"}]}`,
		`{"app": ["Notes-1.app"], "target": "/Applications/Notes-1.app"}, {"uninstall": [{"quit": "org.example.notes"}]}`,
	} {
		list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "notes", "artifacts": [{"app": ["Notes-2.app"], "target": "/Users/anna/Applications/Notes-2.app"}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		list.AddInstalled(func(string) [][]byte { return [][]byte{[]byte(`{"uninstall_artifacts": [` + note + `]}`)} })
		usual := func(place string) bool { return strings.HasPrefix(place, "/Applications/") }
		if list.NeedsRoot("notes", usual, func(place Place) bool { return usual(place.Path) }) {
			t.Errorf("%s: a place in the usual folder counts", note)
		}
		if !list.NeedsRoot("notes", func(string) bool { return false }, func(place Place) bool { return place.Path == "/Users/anna/Applications/Notes-1.app" }) {
			t.Errorf("%s: the installed app is not where the person has it", note)
		}
	}
}

// The folder for apps is what Homebrew puts before the name that the cask has for the part.
func TestTheFolderForAppsComesFromTheNameInTheCask(t *testing.T) {
	for part, want := range map[string]string{
		`{"app": ["Notes.app"], "target": "/Users/anna/Applications/Notes.app"}`:                                   "/Users/anna/Applications",
		`{"app": ["Notes.app", {"target": "Tools/Notes.app"}], "target": "/Users/anna/Apps/Tools/Notes.app"}`:      "/Users/anna/Apps",
		`{"app": ["Notes 2/Notes.app"], "target": "/Applications/Notes.app"}`:                                      "/Applications",
		`{"app": ["Notes.app", {"target": "/Library/Example/Notes.app"}], "target": "/Library/Example/Notes.app"}`: "",
		`{"app": ["Notes.app"]}`:                                    "",
		`{"binary": ["notes"], "target": "/opt/example/bin/notes"}`: "",
	} {
		list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "notes", "artifacts": [` + part + `]}]}`))
		if err != nil || list.casks[0].folder != want {
			t.Errorf("%s: %v, want %q", part, err, want)
		}
	}
}

// A program of its own can bring anything, also an app that is open now.
func TestACaskWithAnInstallerOfItsOwn(t *testing.T) {
	list, err := ReadInstalled(strings.NewReader(`{"casks": [{"token": "blocks", "artifacts": [{"installer": [{"script": {"executable": "Install.app/Contents/MacOS/Install"}}]}]}, {"token": "font", "artifacts": [{"font": ["Font.ttf"]}]}]}`))
	if err != nil || list.NamesApps("blocks") || !list.NamesApps("font") {
		t.Errorf("%v, %v, %v", list.NamesApps("blocks"), list.NamesApps("font"), err)
	}
}
