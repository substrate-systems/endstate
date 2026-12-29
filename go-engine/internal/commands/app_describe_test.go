// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// describedCatalogue has a module with one Winget package and one with two.
func describedCatalogue(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"catalog/app-facts.json":          `{"version":1,"apps":[{"from":["winget:Example.Paint"],"name":"Example Paint","what":"Image editor"},{"moduleId":"apps.two","name":"Example Two","what":"Two tools"}]}`,
		"catalog/app-descriptions.json":   `{"winget":{"Example.Paint":"Paints","Example.Notes":"Takes notes","Example.Three.A":"Is one of three","Example.Two.A":"Is one of two"},"brew":{"cask:example-notes":"Shows notes on a wall"}}`,
		"modules/apps/notes/module.jsonc": `{"id":"apps.notes","displayName":"Example Notes","sensitivity":"low","matches":{"winget":["Example.Notes"],"chocolatey":["example-notes"],"uninstallDisplayName":["^Example Notes$"]},"restore":[],"verify":[]}`,
		"modules/apps/two/module.jsonc":   `{"id":"apps.two","displayName":"Example Two","sensitivity":"low","matches":{"winget":["Example.Two.A","Example.Two.B"],"chocolatey":["example-two"]},"restore":[],"verify":[]}`,
		"modules/apps/three/module.jsonc": `{"id":"apps.three","displayName":"Example Three","sensitivity":"low","matches":{"winget":["Example.Three.A","Example.Three.B"],"chocolatey":["example-three"]},"restore":[],"verify":[]}`,
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was, summary, goos := resolveRepoRootFn, chocolateySummaryFn, captureGOOSFn
	t.Cleanup(func() { resolveRepoRootFn, chocolateySummaryFn, captureGOOSFn = was, summary, goos })
	resolveRepoRootFn = func() string { return root }
	captureGOOSFn = func() string { return "windows" }
	chocolateySummaryFn = func() func(string) string {
		return func(ref string) string {
			return map[string]string{"example-three": "  Three\n things ", "example-login": "https://me:secret@example.com/x",
				"example-long": strings.Repeat("Many words. ", 11) + "https://me:" + strings.Repeat("secret", 9) + "@example.com/x", "example-odd": "a\u202eb"}[ref]
		}
	}
}

func TestEachAppGetsTheBestDescription(t *testing.T) {
	describedCatalogue(t)
	words := newDescriber(nil)
	for _, row := range []struct{ source, ref, name, text, by string }{
		{"winget", "Example.Paint", "", "Image editor", "endstate"},
		{"winget", "example.notes", "", "Takes notes", "package"},
		{"chocolatey", "example-notes", "", "Takes notes", "package"},
		{"uninstall_list", "", "Example Notes", "Takes notes", "package"},
		{"winget", "Example.Two.A", "", "Two tools", "endstate"},       // the catalogue names the module
		{"chocolatey", "example-three", "", "Three things", "package"}, // two packages, so nobody knows which one
		{"chocolatey", "example-login", "", "", ""},
		{"chocolatey", "example-long", "", "", ""}, // the limit cuts the login
		{"chocolatey", "example-odd", "", "", ""},
		{"winget", "Example.Other", "", "", ""},
	} {
		app := capturedApp{ID: "one", Name: row.name, Installed: true, SeenSource: row.source}
		if row.ref != "" {
			app.Refs, app.Driver = map[string]string{"windows": row.ref}, row.source
		} else {
			app.Fingerprint = &manifest.InstallFingerprint{Key: "{1}"}
			app.entries = []arp.Entry{{Key: "{1}", DisplayName: row.name}}
		}
		var about modules.About
		words.describe(&about, buildModuleMatchApps([]capturedApp{app})[0], saysHere(app))
		if about.Description != row.text || about.DescriptionBy != row.by {
			t.Errorf("%s %s%s: %+v", row.source, row.ref, row.name, about)
		}
	}
}

func TestASavedAppHasADescription(t *testing.T) {
	describedCatalogue(t)
	host := hostOSFn
	t.Cleanup(func() { hostOSFn = host })
	for _, goos := range []string{"windows", "linux"} { // a save from Windows says it on Linux too
		hostOSFn = func() string { return goos }
		path := filepath.Join(t.TempDir(), "save.jsonc")
		if err := os.WriteFile(path, []byte(`{"version":1,"apps":[{"id":"example-notes","refs":{"windows":"Example.Notes"}}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, sent := range []bool{true, false} {
			result, err := RunProfile(ProfileFlags{Subcommand: "inspect", Args: []string{path}, Icons: sent})
			if err != nil {
				t.Fatal(err)
			}
			got := result.(*ProfileInspectResult).Apps[0].Description
			if want := map[bool]string{true: "Takes notes"}[sent]; got != want {
				t.Errorf("on %s, sent %v: %q", goos, sent, got)
			}
		}
	}
}

// A package can have the name of another app. Its own line then says what it is, and not the one of that app.
func TestAPackageHasItsOwnDescriptionFirst(t *testing.T) {
	describedCatalogue(t)
	comment := flatpakCommentFn
	t.Cleanup(func() { flatpakCommentFn = comment })
	flatpakCommentFn = func(ref string) string { return map[string]string{"org.example.Notes": "Notes of a choir"}[ref] }
	for _, row := range []struct{ goos, driver, ref, want string }{
		{"darwin", "brew", "cask:example-notes", "Shows notes on a wall"},
		{"darwin", "brew", "example-notes", "Takes notes"}, // it has none
		{"linux", "flatpak", "org.example.Notes", "Notes of a choir"},
		{"linux", "flatpak", "org.example.Other", "Takes notes"},
		{"windows", "winget", "Other.Notes", ""}, // Winget knows both, so they are two programs
	} {
		app := capturedApp{ID: "example-notes", Name: "Example Notes", Installed: true, SeenSource: row.driver, Driver: row.driver, Refs: map[string]string{row.goos: row.ref}}
		var about modules.About
		newDescriber(nil).describe(&about, buildModuleMatchApps([]capturedApp{app})[0], saysHere(app))
		if about.Description != row.want {
			t.Errorf("%s: %+v, want %q", row.ref, about, row.want)
		}
	}
}

func TestAFlathubAppThatIsNotHereHasADescription(t *testing.T) {
	describedCatalogue(t)
	host, list := hostOSFn, flatpakSummariesFn
	t.Cleanup(func() { hostOSFn, flatpakSummariesFn = host, list })
	flatpakSummariesFn = func() map[string]string { return map[string]string{"org.example.Paint": "Draw and paint"} }
	for goos, want := range map[string]string{"linux": "Draw and paint", "windows": ""} {
		hostOSFn = func() string { return goos }
		var about modules.About
		newDescriber(nil).describe(&about, appOfRow("linux", "flatpak", "org.example.Paint", ""), nil)
		if about.Description != want {
			t.Errorf("on %s: %+v", goos, about)
		}
	}
}

func TestLocalDescriptionsSkipPlaceholders(t *testing.T) {
	describedCatalogue(t)
	host, desktop, flatpak, list := hostOSFn, desktopCommentFn, flatpakCommentFn, flatpakSummariesFn
	t.Cleanup(func() {
		hostOSFn, desktopCommentFn, flatpakCommentFn, flatpakSummariesFn = host, desktop, flatpak, list
	})
	chocolateySummaryFn = func() func(string) string { return func(string) string { return "  N/A. " } }
	desktopCommentFn = func(string) string { return "  ExAmPlE — SKETCH! " }
	flatpakCommentFn = func(string) string { return "T.B.D." }
	flatpakSummariesFn = func() map[string]string {
		return map[string]string{
			"org.example.Journal":     "Keeps a journal",
			"org.example.Tools.Paint": "Tools - Paint.",
			"org.example.Scratch":     "None",
			"org.example.Pad":         "Notes",
		}
	}
	words := newDescriber(nil)
	for _, row := range []struct {
		goos, source, ref, name, want string
		installed                     bool
	}{
		{"windows", "chocolatey", "example-notes", "Example Notes", "Takes notes", true},
		{"linux", "dpkg", "example-drawing", "Example Sketch", "", true},
		{"linux", "flatpak", "org.example.Journal", "Example Journal", "Keeps a journal", true},
		{"linux", "flatpak", "org.example.Tools.Paint", "Example Notes", "Takes notes", false},
		{"linux", "flatpak", "org.example.Scratch", "Example Scratch", "", false},
		{"linux", "flatpak", "org.example.Pad", "Example Pad", "Notes", false},
	} {
		hostOSFn = func() string { return row.goos }
		captureGOOSFn = hostOSFn
		app := capturedApp{Installed: row.installed, SeenSource: row.source, Name: row.name, seenRef: row.ref}
		var about modules.About
		words.describe(&about, appOfRow(row.goos, row.source, row.ref, row.name), saysHere(app))
		by := ""
		if row.want != "" {
			by = modules.ByPackage
		}
		if about.Description != row.want || about.DescriptionBy != by {
			t.Errorf("%s %s: description = %q (%q), want %q (%q)", row.source, row.ref, about.Description, about.DescriptionBy, row.want, by)
		}
	}
}

func BenchmarkDescriptions(b *testing.B) {
	was := resolveRepoRootFn
	defer func() { resolveRepoRootFn = was }()
	resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
	for b.Loop() {
		words := newDescriber(nil)
		words.describe(&modules.About{}, appOfRow("windows", "winget", "Example.App", ""), nil)
	}
}

func TestTheReleaseScriptHasTheSameEmptyWords(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "..", "scripts", "app-descriptions.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if list := "['" + strings.Join(emptyWords, "', '") + "'].includes(said)"; !strings.Contains(string(script), list) {
		t.Errorf("scripts/app-descriptions.mjs does not have %s", list)
	}
}
