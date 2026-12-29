// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// An app that came from its maker's site is in the list of installed software and in no package
// manager. Its files and its preferences are saved like those of a package, and nothing says that
// they were not. What it left behind when it was removed does not replace what the save has.
func TestASaveHoldsTheSettingsOfAnAppWithoutAPackage(t *testing.T) {
	put, capture := computerWith(t, "windows", []aProgram{
		{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}},
		{id: "tuner", name: "Example Tuner", listed: []string{"^Example Tuner"}, named: map[string][]string{"windows winget": {"Vendor.Tuner"}}},
	})
	holds := func(label string, saved savedSetup) {
		t.Helper()
		folder, err := bundle.ExtractBundle(saved.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(folder))
		files, _ := filepath.Glob(filepath.Join(filepath.Dir(folder), "configs", "tuner*", "settings.json"))
		if len(files) != 1 {
			t.Fatalf("%s holds the files %q", label, files)
		}
		if data, err := os.ReadFile(files[0]); err != nil || string(data) != `{"file":"of tuner"}` {
			t.Errorf("%s holds the file %q (%v)", label, data, err)
		}
		mf, err := manifest.LoadManifest(folder)
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(mf.Settings, func(s manifest.PortableSetting) bool { return s.ModuleID == "apps.tuner" })
		if at < 0 || string(mf.Settings[at].Value) != "true" || !slices.ContainsFunc(mf.Apps, func(app manifest.App) bool { return app.ID == mf.Settings[at].AppID }) {
			t.Errorf("%s holds the preferences %+v", label, mf.Settings)
		}
	}

	other := aCopy{"winget", "Vendor.Other", "Other"}
	put([]aCopy{other, {"listed", "Tuner_is1", "Example Tuner 4.6"}})
	first, err := capture(CaptureFlags{})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	holds("the save", first)
	if first.says("app_identity_unavailable", "apps.tuner") {
		t.Errorf("the save says that it does not know the app: %+v", first.Warnings)
	}

	put([]aCopy{other})
	putHome(t, os.Getenv("HOME"), map[string]string{".tuner/settings.json": `{"file":"left behind"}`, "AppData/Roaming/tuner/s.json": `{"tabs":false}`})
	again, err := capture(CaptureFlags{Update: true, Manifest: first.Path})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	holds("the save after the app was removed", again)
}

// A program without a maker in the list of installed software has no row in a save, because nothing could
// tell it from another one later. The save says so, and an update keeps what an earlier save has of it.
func TestASaveSaysThatAnAppWithoutAMakerIsMissing(t *testing.T) {
	put, capture := computerWith(t, "windows", []aProgram{
		{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}},
		{id: "tuner", name: "Example Tuner", listed: []string{"^Example Tuner"}, named: map[string][]string{"windows winget": {"Vendor.Tuner"}}},
	})
	other := aCopy{"winget", "Vendor.Other", "Other"}
	put([]aCopy{other, {"listed", "Tuner_is1", "Example Tuner 4.6"}})
	earlier, err := capture(CaptureFlags{})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	withoutMaker := arp.Entry{Key: "Tuner_is1", DisplayName: "Example Tuner 4.6"}
	readARPInventoryFn = func() []arp.Entry { return []arp.Entry{withoutMaker} }
	putHome(t, os.Getenv("HOME"), map[string]string{"AppData/Roaming/tuner/s.json": `{}`})
	for name, test := range map[string]struct {
		flags CaptureFlags
		warns bool
		tuner bool // the save has the preference
	}{
		"a new save":          {CaptureFlags{}, true, false},
		"an update":           {CaptureFlags{Update: true, Manifest: earlier.Path}, true, true},
		"another chosen app":  {CaptureFlags{Only: "vendor-other"}, false, false},
		"the app is left out": {CaptureFlags{Exclude: "apps.tuner"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			saved, err := capture(test.flags)
			if err != nil {
				t.Fatalf("%+v", err)
			}
			var said []string
			for _, w := range saved.Warnings {
				if w.ModuleID == "apps.tuner" {
					said = append(said, w.Code)
					if !strings.Contains(w.Message, "Install Example Tuner with winget, then capture again.") {
						t.Errorf("the warning says %q", w.Message)
					}
				}
			}
			if test.warns != slices.Equal(said, []string{"app_identity_unavailable"}) || !test.warns && len(said) != 0 {
				t.Errorf("the capture warns %q", said)
			}
			if got := len(valuesOf(t, saved, "apps.tuner")) != 0; got != test.tuner {
				t.Errorf("preferences of %v", saved.Preferences)
			}
		})
	}
}

// An update that does not ask winget cannot tell which entries belong to a package, so it reads no
// preference of the listed apps and keeps every value of the earlier save, also one that the settings
// file no longer has.
func TestAnUpdateWithoutWingetKeepsThePreferencesOfAnAppWithoutAPackage(t *testing.T) {
	capture := handInstalled(t)
	earlier := capture(CaptureFlags{})
	putHome(t, os.Getenv("HOME"), map[string]string{cursorFile: `{"editor.tabSize":5}`})
	enumerate := resolveCaptureEnumeratorFn
	resolveCaptureEnumeratorFn = func(name string, explicit bool) (driver.InstalledEnumerator, error) {
		if name == "winget" {
			t.Error("the update asks winget")
		}
		return enumerate(name, explicit)
	}
	updated, failed := captureTo(t, CaptureFlags{Update: true, Manifest: earlier.Path, Drivers: []string{"chocolatey"}})
	if failed != nil {
		t.Fatalf("%+v", failed)
	}
	values := valuesOf(t, updated, "apps.cursor")
	if want := map[string]string{"editor.tabSize": "3", "editor.wordWrap": `"on"`}; !maps.Equal(values, want) {
		t.Errorf("the update has %v, want %v", values, want)
	}
	if !slices.ContainsFunc(updated.Warnings, func(w CommandWarning) bool {
		return w.Code == "app_identity_unavailable" && w.ModuleID == "apps.cursor" && strings.Contains(w.Message, "keeps the values from the earlier capture")
	}) {
		t.Errorf("warnings: %+v", updated.Warnings)
	}
}

// valuesOf reads the preferences of one module out of a save.
func valuesOf(t *testing.T, saved savedSetup, module string) map[string]string {
	t.Helper()
	folder, err := bundle.ExtractBundle(saved.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(folder))
	mf, err := manifest.LoadManifest(folder)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, s := range mf.Settings {
		if s.ModuleID == module {
			values[s.ID] = string(s.Value)
		}
	}
	return values
}

// A person who names an app without a package gets all of its settings, and none of an app that they did not
// name. What only the start of a name or a file to share leaves out has a word and the way to add it.
func TestAChosenAppWithoutAPackageBringsAllOfItsSettings(t *testing.T) {
	capture := handInstalled(t)
	saved := capture(CaptureFlags{})
	tuner, cursor, obs := saved.IDs["ExampleTuner4.6_is1"], saved.IDs["Cursor(User)_is1"], saved.IDs["OBSStudio_is1"]
	entries := readARPInventoryFn()
	pro := byHand("Example Tuner Pro 2", "2")
	pro.Key = "Pro_is1"
	readARPInventoryFn = func() []arp.Entry { return append(slices.Clone(entries), pro) }
	proID := capture(CaptureFlags{}).IDs["Pro_is1"]
	if proID == "" {
		t.Fatal("the save has no Example Tuner Pro")
	}
	const start = `app_identity_unavailable: Windows lists "Example Tuner Pro 2", which can be another program than Example Tuner, so this capture of chosen apps has no settings of Example Tuner. To add them, add `
	const share = `app_identity_unavailable: Windows lists "Example Tuner 4.6", but Endstate found no package of Example Tuner that it knows, so the file to share has no settings of Example Tuner. To add them, add `
	const other = `setting_owner_unavailable: Example Tuner is not one of the chosen apps, so its preferences were not read. To add them, add `
	for name, test := range map[string]struct {
		only         string
		share        bool
		files, prefs []string // the modules
		says         string
	}{
		"files and preferences":              {only: tuner, files: []string{"tuner"}, prefs: []string{"apps.tuner"}},
		"two apps":                           {only: cursor + "," + obs, files: []string{"cursor"}, prefs: []string{"apps.cursor", "apps.obs-studio"}},
		"an app with a package":              {only: "vendor-other", files: []string{"other"}, prefs: []string{"apps.other"}},
		"a longer name":                      {only: proID, says: start + tuner},
		"a longer name with the settings":    {only: proID + ",apps.tuner", files: []string{"tuner"}, says: other + tuner},
		"a file to share":                    {only: "vendor-other," + tuner, share: true, files: []string{"other"}, says: share + "apps.tuner"},
		"a file to share with the settings":  {only: tuner + ",apps.tuner", share: true, files: []string{"tuner"}},
		"a file to share, only preferences":  {only: "vendor-other," + obs, share: true, files: []string{"other"}},
		"a file to share with a longer name": {only: "vendor-other," + proID, share: true, files: []string{"other"}, says: start + "apps.tuner"},
	} {
		t.Run(name, func(t *testing.T) {
			got := capture(CaptureFlags{Only: test.only, Share: test.share})
			var files, prefs, words []string
			for _, name := range got.Entries {
				if name, saved := strings.CutPrefix(name, "configs/"); saved {
					module, _, _ := strings.Cut(strings.Split(name, "/")[0], "-")
					files = append(files, module)
				}
			}
			for _, module := range []string{"apps.cursor", "apps.obs-studio", "apps.other", "apps.tuner"} {
				if len(valuesOf(t, got, module)) != 0 {
					prefs = append(prefs, module)
				}
			}
			for _, w := range got.Warnings {
				if w.ModuleID != "" {
					words = append(words, w.Code+": "+w.Message+" "+w.TerminalHint)
				}
			}
			if !slices.Equal(files, test.files) || !slices.Equal(prefs, test.prefs) {
				t.Errorf("the save has the files of %v and the preferences of %v, want %v and %v", files, prefs, test.files, test.prefs)
			}
			var want []string
			if test.says != "" {
				want = []string{test.says + " to --only."}
			}
			if !slices.Equal(words, want) {
				t.Errorf("the capture says %q, want %q", words, want)
			}
		})
	}
}

// The name that an installer gives its entry has more in it than the name of the app.
func TestAllOfANameOrOnlyItsStart(t *testing.T) {
	module := func(name string, listed ...string) *modules.Module {
		return &modules.Module{ID: "apps.example-app", DisplayName: name, Matches: modules.MatchCriteria{UninstallDisplayName: listed}}
	}
	for _, test := range []struct {
		module *modules.Module
		name   string
		want   bool
	}{
		{module("Example", "^Example"), "Example", true},
		{module("Example", "^Example"), "Example (User)", true},
		{module("Example", "^Example"), "Example 4.6.1 (x64)", true},
		{module("Example", "^Example"), "Example version 4.6", true},
		{module("Example", "^Example"), "Example (64-bit x64)", true},
		{module("Example", "^Example media player"), "Example media player", true}, // the list has a longer name than the module
		{module("Example Folder", `^Example Folder 20\d\d`), "Example Folder 2025", true},
		{module("Example", `^Example( \d|$)`), "Example 4.6", true},
		{module("Example", "^Example"), "Example Pro", false},
		{module("Example", "^Example"), "Example 2", false}, // it can be another app
		{module("Example", `^Example\b`), "Example Pro 4.6 (x64)", false},
		{module("Example", "^Other"), "Example", false},
	} {
		if got := test.module.IsNamed(test.name); got != test.want {
			t.Errorf("%q of %v is all of the name: %v, want %v", test.name, test.module.Matches.UninstallDisplayName, got, test.want)
		}
	}
}
