// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	privateEnding = " Keep the save private, or take the login out there and save again."
	sharedEnding  = " Everyone who gets this save gets the login too. Take it out there and save again before you give the save to anyone."
	cutBegin      = "This save for others leaves out an address that can hold a login and the rest of its line or text, in one file "
	cutsBegin     = "This save for others leaves out addresses that can hold a login and the rest of their lines or texts, in 2 files "
	cutEnding     = " Tell the person who gets the save that something is missing there."
)

// unread is no UTF-8, so the redaction of a save for others changes nothing in the file.
const unread = "caf\xe9 "

// The settings with a login stay in the save. Their app gets one sentence, which tells nothing of the login.
func TestCaptureSaysThatSettingsHoldALogin(t *testing.T) {
	const address = "http://annlee:kite7@kiteproxy:8080"
	for _, test := range []struct {
		name  string
		share bool
		files int
		want  string
	}{
		{"one file", false, 1, "The saved settings of Example Notes have an address with a login in one file, at ~/.config/notes/a.json." + privateEnding},
		{"three files", false, 3, "The saved settings of Example Notes have addresses with a login in 3 files, the first at ~/.config/notes/a.json." + privateEnding},
		{"for others", true, 1, "The saved settings of Example Notes have an address with a login in one file, at ~/.config/notes/a.json." + sharedEnding},
		{"two for others", true, 2, "The saved settings of Example Notes have addresses with a login in 2 files, the first at ~/.config/notes/a.json." + sharedEnding},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			files := []string{"a.json", "b.json", "c.json"}
			notes := savedModule(t, dir, "apps.example-notes", files, files...)
			notes.DisplayName = "Example Notes"
			other := savedModule(t, dir, "apps.example-other", files[:1], files[0])
			text := address
			if test.share {
				text = unread + address
			}
			for _, file := range notes.Capture.Files[:test.files] {
				if err := os.WriteFile(file.Source, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for i, name := range files {
				notes.Restore[i].Target = "~/.config/notes/" + name
			}

			entries, got := captureModules(t, CaptureFlags{Share: test.share}, notes, other)
			wantEntry(t, entries[notes.ID], "captured", "")
			if said := entries[notes.ID].Warnings; !slices.Equal(said, []string{test.want}) {
				t.Errorf("warnings of the app = %q, want %q", said, test.want)
			}
			if !slices.Equal(got.CaptureWarnings, []string{test.want}) {
				t.Errorf("captureWarnings = %q", got.CaptureWarnings)
			}
			if len(entries[other.ID].Warnings) > 0 || len(got.Warnings) > 0 || len(got.LostSettings) > 0 {
				t.Errorf("other app %q, warnings %+v, lost %v", entries[other.ID].Warnings, got.Warnings, got.LostSettings)
			}
			tellsNothing(t, got, "annlee", "kite7", "kiteproxy")
		})
	}
}

// The person who shares a save has to know that a file in it is not as on the computer.
func TestASaveForOthersSaysWhatItCut(t *testing.T) {
	dir := t.TempDir()
	files := []string{"a.sh", "b.json", "c.json", "d.json"}
	notes := savedModule(t, dir, "apps.example-notes", files, files...)
	notes.DisplayName = "Example Notes"
	other := savedModule(t, dir, "apps.example-other", files[:1], files[0])
	for i, text := range []string{
		`DOCS="https://docs.kites.test" # by @annlee`,
		`{"proxy":"http://annlee:kite7@kiteproxy:8080"}`,
		unread + "http://annlee:kite7@kiteproxy:8080",
		"annlee@kites.test", // replaced as an e-mail address
	} {
		notes.Restore[i].Target = "~/.config/notes/" + files[i]
		if err := os.WriteFile(notes.Capture.Files[i].Source, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	entries, got := captureModules(t, CaptureFlags{Share: true}, notes, other)
	want := []string{
		"The saved settings of Example Notes have an address with a login in one file, at ~/.config/notes/c.json." + sharedEnding,
		cutsBegin + "of the settings of Example Notes, the first at ~/.config/notes/a.sh." + cutEnding,
	}
	if said := entries[notes.ID].Warnings; !slices.Equal(said, want) {
		t.Errorf("warnings of the app = %q, want %q", said, want)
	}
	if !slices.Equal(got.CaptureWarnings, want) {
		t.Errorf("captureWarnings = %q", got.CaptureWarnings)
	}
	if len(entries[other.ID].Warnings) > 0 || len(got.Warnings) > 0 || len(got.LostSettings) > 0 {
		t.Errorf("other app %q, warnings %+v, lost %v", entries[other.ID].Warnings, got.Warnings, got.LostSettings)
	}
	tellsNothing(t, got, "annlee", "kite7", "kiteproxy")
}

func tellsNothing(t *testing.T, answer any, parts ...string) {
	t.Helper()
	text, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if strings.Contains(strings.ToLower(string(text)), part) {
			t.Errorf("the answer has %q", part)
		}
	}
}

// aFileOfAnApp is one settings file, each of another app.
type aFileOfAnApp struct{ name, text string }

// sentences captures all files in one save. It gives for each file whether its app says want, where APP and PLACE
// stand for its name and its place, and what the save has of the file. No app can say anything else.
func sentences(t *testing.T, files []aFileOfAnApp, share bool, before, want string) (said []bool, saved []string) {
	t.Helper()
	dir := t.TempDir()
	mods := make([]*modules.Module, len(files))
	for i, file := range files {
		mods[i] = savedModule(t, dir, fmt.Sprintf("apps.example-%03d", i), []string{file.name}, file.name)
		mods[i].Restore[0].Target = fmt.Sprintf("~/.config/example-%03d/%s", i, file.name)
		if err := os.WriteFile(mods[i].Capture.Files[0].Source, []byte(before+file.text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entries, got := captureModules(t, CaptureFlags{Share: share}, mods...)
	extracted, err := bundle.ExtractBundle(got.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(extracted))
	tree := readTree(t, filepath.Dir(extracted))
	for i, mod := range mods {
		wantEntry(t, entries[mod.ID], "captured", "")
		want := strings.NewReplacer("APP", mod.DisplayName, "PLACE", mod.Restore[0].Target).Replace(want)
		warnings := entries[mod.ID].Warnings
		if len(warnings) > 0 && !slices.Equal(warnings, []string{want}) {
			t.Errorf("%q says %q, want %q", files[i].text, warnings, want)
		}
		if slices.Contains(got.CaptureWarnings, want) != (len(warnings) > 0) {
			t.Errorf("%q: captureWarnings and the app do not say the same", files[i].text)
		}
		said, saved = append(said, len(warnings) > 0), append(saved, tree[fmt.Sprintf("configs/example-%03d/%s", i, files[i].name)])
	}
	return said, saved
}

const oneFileHasALogin = "The saved settings of APP have an address with a login in one file, at PLACE."

// Each of these gets the sentence in a save of one's own, and in a save for others where the redaction could not
// read the file. Where it could, the login is gone, and the sentence says that.
func TestEachFormOfALoginGetsTheSentence(t *testing.T) {
	const word = "9lamp" // in each login
	files := []aFileOfAnApp{
		// Signs in a password that are also signs of a placeholder, or of an address.
		{"a.json", `{"proxy":"http://ann:Kite*9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Ki$te9lamp@proxy.kites.test"}`},
		{"a.json", `{"proxy":"http://ann:Kite[9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite{9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite<9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite%9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite/9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite?9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite#9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:Kite@9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://CORP\\ann:kite9lamp@proxy:8080"}`},
		// Weak passwords.
		{"a.json", `{"proxy":"http://ann:Test9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:secret9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:password9lamp@proxy:8080"}`},
		{"a.json", `{"proxy":"http://9lamp:9lamp@proxy:8080"}`},
		// Comments, and lines that only look like one.
		{"keys.ahk", `#n::Run "https://ann:kite9lamp@nas:5001/"`},
		{"list.m3u", `#EXTM3U url-tvg="http://guide.kites.test/list?username=ann&password=kite9lamp"`},
		{"look.css", "#head { background: url(https://ann:kite9lamp@files.kites.test/a.png) }"},
		{"paths.txt", "/*.tmp\n/list\nhttps://ann:kite9lamp@files.kites.test/\n"},
		{"a.json", "/* old\n\"proxy\": \"http://ann:kite9lamp@proxy:8080\"\n*/ {}"},
		{"a.jsonc", `// "proxy": "http://ann:kite9lamp@proxy:8080"`},
		{"a.ini", "; proxy=http://ann:kite9lamp@proxy:8080"},
		{"a.yaml", "# proxy: http://ann:kite9lamp@proxy:8080"},
		{"a.xml", "<!-- <a proxy=\"http://ann:kite9lamp@proxy:8080\"/> --><b/>"},
		{"run.cmd", "rem set proxy=http://ann:kite9lamp@proxy:8080"},
	}
	for _, test := range []struct {
		name         string
		share        bool
		before, want string
		holds        bool
	}{
		{"a save of one's own", false, "", oneFileHasALogin + privateEnding, true},
		{"for others, not readable", true, unread, oneFileHasALogin + sharedEnding, true},
		{"for others", true, "", cutBegin + "of the settings of APP, at PLACE." + cutEnding, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			said, saved := sentences(t, files, test.share, test.before, test.want)
			for i, file := range files {
				if !said[i] {
					t.Errorf("%s with %q gets no sentence", file.name, file.text)
				}
				if holds := strings.Contains(saved[i], word); holds != test.holds {
					t.Errorf("%s with %q: the save has the login %v, want %v: %q", file.name, file.text, holds, test.holds, saved[i])
				}
			}
		})
	}
}

// A sentence here would be a false alarm, so a person would stop reading them. A save for others can cut such an
// address too, and says so.
func TestWhatIsNoLoginGetsNoSentence(t *testing.T) {
	files := []aFileOfAnApp{
		{"a.json", `{"proxy":"http://${USER}:${PASS}@proxy:8080"}`},
		{"a.sh", "curl http://$USER:$PASS@proxy:8080"},
		{"a.cmd", "set proxy=http://%USER%:%PASS%@proxy:8080"},
		{"a.md", "http://ann:<password>@proxy:8080"},
		{"a.yaml", "proxy: http://ann:{{ proxy_word }}@proxy:8080"},
		{"a.py", `"http://{user}:{word}@proxy:8080"`},
		{"a.json", `{"proxy":"http://ann:***@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:xxxx@proxy:8080"}`},
		{"a.json", `{"proxy":"http://user:password@proxy:8080"}`},
		{"a.json", `{"proxy":"http://user:pass@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:secret@proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann:changeme@proxy:8080"}`},
		{"a.json", `{"list":"https://files.kites.test/list?token=<token>"}`},
		{"a.json", `{"proxy":"http://ann:Kite9lamp@example.com"}`},
		{"a.json", `{"proxy":"http://admin:admin@proxy.example.org"}`},
		{"a.json", `{"proxy":"http://proxy:8080"}`},
		{"a.json", `{"proxy":"http://ann@proxy:8080"}`},
		{"config", "url = ssh://git@code.kites.test/ann/kites.git"},
		{"a.json", `{"list":"https://files.kites.test/list?page=2#top"}`},
		{"a.json", `{"mail":"ann@kites.test","time":"10:30"}`},
	}
	for _, share := range []bool{false, true} {
		for _, before := range []string{"", unread} {
			said, saved := sentences(t, files, share, before, cutBegin+"of the settings of APP, at PLACE."+cutEnding)
			for i, file := range files {
				if cut := strings.Contains(saved[i], "://redacted"); said[i] != cut || cut && (!share || before != "") {
					t.Errorf("share %v, %s with %q: a sentence %v, and the save has %q", share, file.name, file.text, said[i], saved[i])
				}
			}
		}
	}
}

// A person or a program named these files and folders. Each name can tell of a login, also of another one.
func TestTheSentenceHasNoNameFromTheComputer(t *testing.T) {
	for _, share := range []bool{false, true} {
		dir := t.TempDir()
		notes := savedModule(t, dir, "apps.example-notes", []string{"snippets/first.kites.test/ann.txt", "snippets/bob@second.kites.test.txt"})
		notes.DisplayName = "Example Notes"
		notes.Capture.Files = []modules.CaptureFile{{Source: filepath.Join(dir, "example-notes", "snippets"), Dest: "apps/example-notes/snippets"}}
		notes.Restore = []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/example-notes/snippets", Target: "~/.config/notes/snippets"}}
		for name, text := range map[string]string{
			"first.kites.test/ann.txt":  "http://ann:kite7@first.kites.test",
			"bob@second.kites.test.txt": "http://ann:kite7@first.kites.test http://bob:lamp7@second.kites.test",
		} {
			if err := os.WriteFile(filepath.Join(dir, "example-notes", "snippets", name), []byte(unread+text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		ending := privateEnding
		if share {
			ending = sharedEnding
		}
		entries, got := captureModules(t, CaptureFlags{Share: share}, notes)
		want := "The saved settings of Example Notes have addresses with a login in 2 files, the first at ~/.config/notes/snippets." + ending
		if said := entries[notes.ID].Warnings; !slices.Equal(said, []string{want}) {
			t.Errorf("share %v: the app says %q, want %q", share, said, want)
		}
		tellsNothing(t, got.CaptureWarnings, "ann", "bob", "second", "kites.test")
	}
}

// Nobody has a row for these files, so data.warnings[] has the sentence.
func TestALoginInAFileWithoutAnAppIsAWarning(t *testing.T) {
	const login = "http://ann:kite7@proxy.kites.test"
	newHomeFilterSetup(t)
	before := captureGOOSFn
	captureGOOSFn = func() string { return "linux" }
	defer func() { captureGOOSFn = before }()
	for name, test := range map[string]struct {
		setup string
		files map[string]string
		want  []string
	}{
		"a configuration for Home Manager": {
			`"homeManager":{"config":"./home/home.nix"}`, map[string]string{"home/home.nix": "{ proxy = \"" + login + "\"; }"},
			[]string{"The saved settings have an address with a login in one file for Home Manager." + privateEnding},
		},
		"files for Home Manager": {
			`"homeManager":{"settings":{"files":{".proxy.kites.test":"./own/proxy.kites.test",".other":"./own/other",".plain":"./own/plain"}}}`,
			map[string]string{"own/proxy.kites.test": login, "own/other": login, "own/plain": "http://proxy.kites.test"},
			[]string{"The saved settings have addresses with a login in 2 files for Home Manager." + privateEnding},
		},
		"an entry that names no app": {
			`"restore":[{"type":"copy","source":"./configs/mine/proxy.kites.test","target":"~/.proxy.kites.test"}]`, map[string]string{"configs/mine/proxy.kites.test": login},
			[]string{"The saved settings have an address with a login in one file that belongs to no app." + privateEnding},
		},
		"both": {
			`"restore":[{"type":"copy","source":"./mine","target":"~/.mine"}],"homeManager":{"settings":{"files":{".other":"./own/other"}}}`,
			map[string]string{"mine/a": login, "mine/b": login, "own/other": login},
			[]string{
				"The saved settings have addresses with a login in 2 files that belong to no app." + privateEnding,
				"The saved settings have an address with a login in one file for Home Manager." + privateEnding,
			},
		},
		"no login": {
			`"restore":[{"type":"copy","source":"./mine/a","target":"~/.a"}],"homeManager":{"settings":{"files":{".other":"./own/other"}}}`,
			map[string]string{"mine/a": "http://ann@proxy.kites.test", "own/other": "http://ann:<password>@proxy.kites.test"},
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			test.files["manifest.jsonc"] = `{"version":1,"name":"demo","captureOs":"linux","apps":[],` + test.setup + `}`
			writeTree(t, folder, test.files)
			_, _, warnings := updatedSave(t, filepath.Join(folder, "manifest.jsonc"))
			var said []string
			for _, warning := range warnings {
				if strings.Contains(warning.Message, "with a login in") {
					if warning.Code != "earlier_settings_unchecked" || warning.ModuleID != "" {
						t.Errorf("%+v", warning)
					}
					said = append(said, warning.Message)
				}
			}
			if !slices.Equal(said, test.want) {
				t.Errorf("the update says %q, want %q", said, test.want)
			}
		})
	}
}
