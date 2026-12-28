// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func demoModule(files []modules.CaptureFile, excludes, secrets []string) *modules.Module {
	return &modules.Module{ID: "apps.demo", DisplayName: "Demo",
		Capture: &modules.CaptureDef{Files: files, ExcludeGlobs: excludes},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/demo/app", Target: "~/demo"}},
		Secrets: &modules.SecretsDef{Files: secrets},
	}
}

// A withheld name can be a link into the captured settings. The file behind it stays out too,
// however the pattern is written.
func TestCaptureWithholdsTheFileBehindAWithheldLink(t *testing.T) {
	for name, pattern := range map[string]string{
		"a whole path":      "BASE/app/login.json",
		"one wildcard":      "BASE/app/log*.json",
		"any depth":         "BASE/app/**/login.json",
		"without a root":    "**/login.json",
		"a name alone":      "login.js*",
		"other letter case": "BASE/APP/Login.JSON",
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			app := filepath.Join(base, "app")
			writeSettings(t, app, "settings.json", "lisp/mine.json", "lisp/other.json")
			linkSettings(t, filepath.Join("lisp", "mine.json"), filepath.Join(app, "login.json"))
			secrets := []string{strings.ReplaceAll(pattern, "BASE", filepath.ToSlash(base))}

			saved, excluded := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil, secrets))
			wantSettings(t, saved, "app/settings.json", "app/lisp/other.json")
			if excluded != 2 {
				t.Errorf("%d withheld, want the link and its file", excluded)
			}

			// The module can also name the file itself, and the withheld link stands beside it or
			// in a folder that it captures.
			saved, _ = savedSettings(t, demoModule([]modules.CaptureFile{
				{Source: filepath.Join(app, "lisp", "mine.json"), Dest: "mine"},
				{Source: filepath.Join(app, "settings.json"), Dest: "settings"},
			}, nil, secrets))
			wantSettings(t, saved, "settings")
		})
	}
}

// The same for a withheld folder that is a link into the captured settings.
func TestCaptureWithholdsTheFolderBehindAWithheldLink(t *testing.T) {
	for name, pattern := range map[string]string{
		"a whole path": "BASE/app/keys", "one wildcard": "BASE/app/ke*", "any depth": "BASE/**/keys", "without a root": "**/keys/**",
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			app := filepath.Join(base, "app")
			writeSettings(t, app, "settings.json", "store/one", "store/deep/two", "far/three")
			linkSettings(t, "store", filepath.Join(app, "keys"))
			linkSettings(t, filepath.Join("..", "far", "three"), filepath.Join(app, "store", "link"))
			saved, _ := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil,
				[]string{strings.ReplaceAll(pattern, "BASE", filepath.ToSlash(base))}))
			wantSettings(t, saved, "app/settings.json")
		})
	}
}

// A link in a withheld folder that leads up to the captured settings withholds none of them.
func TestCaptureIgnoresAWithheldLinkThatLeadsUp(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "app")
	writeSettings(t, app, "settings.json", "disks/one")
	linkSettings(t, base, filepath.Join(app, "disks", "z"))
	linkSettings(t, app, filepath.Join(app, "round"))
	saved, _ := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil,
		[]string{filepath.Join(app, "disks"), filepath.Join(app, "round")}))
	wantSettings(t, saved, "app/settings.json")
}

// A pattern with a wildcard withholds what lies below its match, as one without does.
func TestAWildcardWithholdsWhatLiesBelow(t *testing.T) {
	base := t.TempDir()
	other := filepath.Join(base, "other")
	app := filepath.Join(base, "app")
	writeSettings(t, app, "settings.json", "Live 1/Unlock/one", "Live 1/Unlock.json", "Live 1/theme.json")
	writeSettings(t, other, "Live 2/Unlock/two")
	linkSettings(t, filepath.Join(other, "Live 2", "Unlock", "two"), filepath.Join(app, "two"))
	saved, excluded := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil,
		[]string{filepath.Join(app, "Live*", "Unlock*"), filepath.Join(other, "Live*", "Unlock*")}))
	wantSettings(t, saved, "app/settings.json", "app/Live 1/theme.json")
	if excluded != 3 {
		t.Errorf("%d withheld, want 3", excluded)
	}
	for path, want := range map[string]bool{
		"/a/Unlock1": true, "/a/Unlock1/b/c": true, "/a/b/Unlock1": false, "/x/Unlock1": false, "/a": false,
	} {
		if got := matchesSecrets(path, []string{"/a/Unlock*"}); got != want {
			t.Errorf("matchesSecrets(%q) = %v, want %v", path, got, want)
		}
	}
}

// A second name of the same file gives the same content, so it stays out as well.
func TestCaptureWithholdsAHardLink(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "app")
	writeSettings(t, app, "settings.json", "login.json")
	if err := os.Link(filepath.Join(app, "login.json"), filepath.Join(app, "copy.json")); err != nil {
		t.Skipf("no second name here: %v", err)
	}
	if err := os.Link(filepath.Join(app, "settings.json"), filepath.Join(app, "again.json")); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{filepath.Join(app, "login.json"), "**/login.json"} {
		saved, _ := savedSettings(t, demoModule([]modules.CaptureFile{{Source: app, Dest: "app"}}, nil, []string{pattern}))
		wantSettings(t, saved, "app/settings.json", "app/again.json")
	}
}

// Where a link leads into another captured folder, or beside a captured file, the patterns of
// that place decide.
func TestCaptureLeavesOutByThePlaceOfAFile(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "App")
	writeSettings(t, app, "themes/dark.json", "library/files/cover.jpg", "library/games.db", "more/notes.txt", "more/keys.json")
	linkSettings(t, filepath.Join("..", "library", "files", "cover.jpg"), filepath.Join(app, "themes", "cover.jpg"))
	linkSettings(t, filepath.Join("..", "library", "games.db"), filepath.Join(app, "themes", "games.db"))
	linkSettings(t, filepath.Join("..", "more", "notes.txt"), filepath.Join(app, "themes", "notes.txt"))
	linkSettings(t, filepath.Join("..", "more", "keys.json"), filepath.Join(app, "themes", "keys.json"))
	linkSettings(t, filepath.Join("library", "files", "cover.jpg"), filepath.Join(app, "cover.jpg"))

	saved, _ := savedSettings(t, demoModule([]modules.CaptureFile{
		{Source: filepath.Join(app, "themes"), Dest: "themes"},
		{Source: filepath.Join(app, "library"), Dest: "library"},
		{Source: filepath.Join(app, "more"), Dest: "more", IncludeGlobs: []string{"*.json"}},
		{Source: filepath.Join(app, "cover.jpg"), Dest: "cover.jpg"},
	}, []string{`**\App\library\files\**`}, nil))
	wantSettings(t, saved, "themes/dark.json", "themes/games.db", "themes/keys.json", "library/games.db", "more/keys.json")
}

// Only a literal name of a pattern can stand for the captured folder itself.
func TestAnExcludeWildcardDoesNotStandForTheFolder(t *testing.T) {
	for _, tt := range []struct {
		glob, value string
		want        bool
	}{
		{`**\App\x.dat`, "x.dat", true},
		{`**\App\x.dat`, "sub/x.dat", false},
		{`**\*\x.dat`, "x.dat", false},
		{`**\*\x.dat`, "sub/x.dat", true},
		{`**\A*\x.dat`, "x.dat", false},
		{`**\base\App\x.dat`, "x.dat", true},
		{`**\b*\App\x.dat`, "x.dat", false},
		{`**\App`, "x.dat", false},
	} {
		if got, err := ConfigPathMatchesExcludeGlob("/base/App", tt.value, tt.glob); err != nil || got != tt.want {
			t.Errorf("%s on %s = %v, %v, want %v", tt.glob, tt.value, got, err, tt.want)
		}
	}
}

// A warning goes into the save, so it says where the module looked and not where that is here.
func TestCaptureWarningsDoNotNameTheAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEMO_HOME", home)
	writeSettings(t, home, "app/settings.json")
	linkSettings(t, "app", filepath.Join(home, "linked"))
	for _, source := range []string{"%DEMO_HOME%/missing.json", "%DEMO_HOME%/linked"} {
		legacy, err := collectLegacyCaptureLanes([]*modules.Module{demoModule([]modules.CaptureFile{{Source: source, Dest: "app"}}, nil, nil)}, t.TempDir(), false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(legacy.warnings) != 1 || !strings.Contains(legacy.warnings[0], source) || strings.Contains(legacy.warnings[0], home) {
			t.Errorf("warnings = %q, want one that names %s and no place on this computer", legacy.warnings, source)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if text := withoutAccount("open " + filepath.Join(home, "x") + ": no"); text != "open ~"+string(filepath.Separator)+"x: no" {
		t.Errorf("text = %q", text)
	}
}

// A link that leads to nothing is named also where the module names the file or folder itself.
func TestCaptureNamesALostLinkInPlaceOfTheSettings(t *testing.T) {
	base := t.TempDir()
	writeSettings(t, base, "settings.json")
	linkSettings(t, "nothing-there", filepath.Join(base, "lost.json"))
	legacy, err := collectLegacyCaptureLanes([]*modules.Module{demoModule([]modules.CaptureFile{
		{Source: filepath.Join(base, "settings.json"), Dest: "settings.json"},
		{Source: filepath.Join(base, "lost.json"), Dest: "lost.json", Optional: true},
		{Source: filepath.Join(base, "missing.json"), Dest: "missing.json", Optional: true},
	}, nil, nil)}, t.TempDir(), false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := legacy.modules[0]
	want := "The save does not hold lost.json of Demo, because " + whyLostLink
	if got.Reason != CaptureReasonUnsafeLocation || len(got.Warnings) != 1 || got.Warnings[0] != want {
		t.Errorf("result = %+v, want only %q", got, want)
	}
}
