// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// saysOwners checks every module that the answer speaks of against owned, the modules of
// each app by its ID. A module is at each of its apps, else in the list without an app,
// and a preference is at its app under its module.
func (s savedSetup) saysOwners(t *testing.T, what string, owned map[string][]string) {
	t.Helper()
	spoken, loose := map[string]bool{}, map[string]bool{}
	for _, row := range s.Answer.ConfigModules {
		spoken[row.ID] = true
	}
	for _, w := range s.Answer.Warnings {
		if w.ModuleID != "" && w.Code != "excluded_preferences_left_out" {
			spoken[w.ModuleID] = true
		}
	}
	keys := map[string]map[string][]string{} // app, module, preferences
	for _, row := range s.Preferences {
		app, key, _ := strings.Cut(row, ": ")
		module, id, _ := strings.Cut(key, "/")
		if spoken[module] = true; keys[app] == nil {
			keys[app] = map[string][]string{}
		}
		keys[app][module] = append(keys[app][module], id)
	}
	maps.Copy(loose, spoken)
	wrong := 0
	differs := func(where string, got, want any) {
		if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
			if wrong++; wrong < 6 {
				t.Errorf("%s: %s: got %s, want %s", what, where, g, w)
			}
		}
	}
	seen := map[string]bool{}
	for _, row := range s.Answer.AppsIncluded {
		want := []string{}
		for _, id := range owned[row.ManifestID] {
			if delete(loose, id); spoken[id] && !slices.Contains(want, id) {
				want = append(want, id)
			}
		}
		slices.Sort(want)
		differs("modules of "+row.ManifestID, row.ModuleIDs, want)
		differs("preferences of "+row.ManifestID, row.SettingIDsByModule, keys[row.ManifestID])
		if row.ModuleIDs == nil || row.ExcludeID == "" || seen[row.ExcludeID] {
			t.Errorf("%s: %s has modules %#v and is named %q", what, row.ManifestID, row.ModuleIDs, row.ExcludeID)
		}
		seen[row.ExcludeID] = true
	}
	got := []string{}
	for _, m := range s.Answer.ModulesWithoutApp {
		got = append(got, m.ID)
		if m.DisplayName == "" {
			t.Errorf("%s: %s has no name", what, m.ID)
		}
	}
	differs("modules without an app", got, append([]string{}, slices.Sorted(maps.Keys(loose))...))
}

// ownership is what the answer says about the modules, in the words of the answer.
func ownership(answer *CaptureResult) string {
	var lines []string
	for _, row := range answer.AppsIncluded {
		byModule, _ := json.Marshal(row.SettingIDsByModule)
		lines = append(lines, fmt.Sprintf("%s = %s: %v %s", row.ManifestID, row.ExcludeID, row.ModuleIDs, byModule))
	}
	for _, m := range answer.ModulesWithoutApp {
		lines = append(lines, fmt.Sprintf("no app: %s (%s) %v", m.ID, m.DisplayName, m.SettingIDs))
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

func TestCaptureSaysWhichSettingsAreOfWhichApp(t *testing.T) {
	want := map[string]string{
		"windows": `example-calendar = winget:Example.Calendar: [apps.example-suite] {"apps.example-suite":["tabs"]}
example-editor = winget:Example.Editor: [apps.example-editor] {"apps.example-editor":["tabs"]}
example-notes = winget:Example.Notes: [apps.example-notes] {"apps.example-notes":["tabs"]}
example-suite = winget:Example.Suite: [apps.example-suite] null
no app: apps.example-folder (example-folder) []
no app: apps.example-gone (example-gone) []`,
		"linux": `Example Suite = flatpak:org.example.Suite: [apps.example-suite] {"apps.example-suite":["tabs"]}
example-editor = other:example-editor: [apps.example-editor] {"apps.example-editor":["tabs"]}
example-notes = other:example-notes: [apps.example-notes] {"apps.example-notes":["tabs"]}
example-suite = other:example-suite: [apps.example-suite] null
no app: apps.example-folder (example-folder) []
no app: apps.example-gone (example-gone) []
no app: desktop.gnome-clock-show-date (GNOME clock date) []`,
		"darwin": `example-editor = nix:example-editor: [apps.example-editor] {"apps.example-editor":["tabs"]}
example-notes = nix:example-notes: [apps.example-notes] {"apps.example-notes":["tabs"]}
example-suite = nix:example-suite: [apps.example-suite] null
example-suite-brew = brew:cask:example-suite: [apps.example-suite] {"apps.example-suite":["tabs"]}
no app: apps.example-folder (example-folder) []
no app: apps.example-gone (example-gone) []`,
	}
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		all := everything(t, goos, capture)
		if got := ownership(all.Answer); got != want[goos] {
			t.Errorf("got\n%s\nwant\n%s", got, want[goos])
		}
		if all.Answer.LeftOutModules != nil {
			t.Errorf("nothing was left out, and the answer names %+v", all.Answer.LeftOutModules)
		}
		for exclude, left := range map[string]string{
			"example-notes":                      `[{"id":"apps.example-notes","displayName":"example-notes"}]`,
			"apps.example-folder,example-editor": `[{"id":"apps.example-editor","displayName":"example-editor"},{"id":"apps.example-folder","displayName":"example-folder"}]`,
			"example-suite":                      `[]`, // another app uses its settings too
			"apps.example-gone":                  `[{"id":"apps.example-gone","displayName":"example-gone"}]`,
			map[string]string{"windows": "winget:Example.Notes", "linux": "other:example-notes", "darwin": "nix:example-notes"}[goos]: `[{"id":"apps.example-notes","displayName":"example-notes"}]`,
		} {
			saved, err := capture(CaptureFlags{Exclude: exclude})
			if err != nil {
				t.Fatalf("without %s: %+v", exclude, err)
			}
			raw, _ := json.Marshal(saved.Answer)
			var answer struct{ LeftOutModules json.RawMessage }
			if err := json.Unmarshal(raw, &answer); err != nil || string(answer.LeftOutModules) != left {
				t.Errorf("without %s the answer names %s (%v), want %s", exclude, answer.LeftOutModules, err, left)
			}
			for _, m := range saved.Answer.LeftOutModules {
				if strings.Contains(ownership(saved.Answer), m.ID) {
					t.Errorf("without %s an app or the list without an app still names %s", exclude, m.ID)
				}
			}
		}
	})
}

// A file for others and a plain manifest hold other settings, and the answer speaks only of
// those that they hold or lost.
func TestOwnersInTheOtherKindsOfSave(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		portable, err := capture(CaptureFlags{Portable: true})
		if err != nil {
			t.Fatalf("portable: %+v", err)
		}
		ofApps, _, _ := strings.Cut(ownership(everything(t, goos, capture).Answer), "\nno app: ")
		if got := ownership(portable.Answer); got != ofApps {
			t.Errorf("a portable save has only preferences of apps:\n%s\nwant\n%s", got, ofApps)
		}
		shared, err := capture(CaptureFlags{Share: true, Only: "example-notes"})
		if err != nil {
			t.Fatalf("share: %+v", err)
		}
		if got := ownership(shared.Answer); !strings.Contains(ofApps, got[:strings.Index(got, ": ")+2]) {
			t.Errorf("the name for --exclude is another one in a file for others:\n%s\nwant one of\n%s", got, ofApps)
		}
		for _, exclude := range []string{"", "example-notes"} {
			raw, err := RunCapture(CaptureFlags{Sanitize: true, Exclude: exclude, Out: filepath.Join(t.TempDir(), "plain.jsonc")})
			if err != nil {
				t.Fatalf("sanitize without %q: %+v", exclude, err)
			}
			plain := raw.(*CaptureResult)
			for _, row := range plain.AppsIncluded {
				if row.ModuleIDs == nil || len(row.ModuleIDs) != 0 || row.ExcludeID == "" {
					t.Errorf("without %q: a plain manifest has no settings, and %s has %#v", exclude, row.ManifestID, row.ModuleIDs)
				}
			}
			if plain.ModulesWithoutApp == nil || len(plain.ModulesWithoutApp) != 0 {
				t.Errorf("without %q: a plain manifest names modules without an app: %#v", exclude, plain.ModulesWithoutApp)
			}
			if exclude != "" && fmt.Sprint(plain.LeftOutModules) != "[{apps.example-notes example-notes []}]" {
				t.Errorf("a plain manifest without %q left out the modules %v", exclude, plain.LeftOutModules)
			}
		}
	})
}

// An app ID can hold a comma, at which the option splits its value.
func TestExcludeNamesAnAppWithACommaInItsID(t *testing.T) {
	capture := exampleComputer(t, "linux")
	newFlatpakDriverFn = func() (driver.Driver, error) {
		return &fakeBrewEnumerator{apps: []driver.InstalledPackage{
			{Ref: "org.example.MailNotes", DisplayName: "Mail, Notes"}, {Ref: "org.example.Half", DisplayName: "50%2C off"},
		}}, nil
	}
	all, err := capture(CaptureFlags{})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	for exclude, out := range map[string][]string{
		"flatpak:org.example.MailNotes": {"Mail, Notes"},
		"Mail%2C Notes":                 {"Mail, Notes"},
		"50%252C off":                   {"50%2C off"},
		"flatpak:org.example.Half,flatpak:org.example.MailNotes": {"50%2C off", "Mail, Notes"},
	} {
		saved, err := capture(CaptureFlags{Exclude: exclude})
		if err != nil {
			t.Errorf("without %s: %+v", exclude, err)
			continue
		}
		if want := slices.DeleteFunc(slices.Clone(all.Apps), func(id string) bool { return slices.Contains(out, id) }); !slices.Equal(saved.Apps, want) {
			t.Errorf("without %s the save has %q, want %q", exclude, saved.Apps, want)
		}
	}
	for _, exclude := range []string{"Mail, Notes", "50%2C off", "winget:org.example.MailNotes", "flatpak:org.example", "flatpak:", ":"} {
		if _, err := capture(CaptureFlags{Exclude: exclude}); err == nil || err.Code != envelope.ErrManifestValidationError {
			t.Errorf("%q names no app: %+v", exclude, err)
		}
	}
}

// The reference in the save can differ from the package that this computer has, and a key in
// the list of installed software can hold a comma. The form of the answer names each app.
func TestExcludeTakesTheExactFormThatTheAnswerGives(t *testing.T) {
	check := func(t *testing.T, capture func(*testing.T, CaptureFlags) (string, *CaptureResult), want ...string) {
		t.Helper()
		_, all := capture(t, CaptureFlags{})
		var forms []string
		for _, row := range all.AppsIncluded {
			forms = append(forms, row.ExcludeID)
			_, rest := capture(t, CaptureFlags{Exclude: row.ExcludeID})
			var left, stay []string
			for _, r := range all.AppsIncluded {
				if r.ManifestID != row.ManifestID {
					stay = append(stay, r.ManifestID)
				}
			}
			for _, r := range rest.AppsIncluded {
				left = append(left, r.ManifestID)
			}
			if !slices.Equal(left, stay) {
				t.Errorf("without %s the save has %q, want %q", row.ExcludeID, left, stay)
			}
		}
		slices.Sort(forms)
		if !slices.Equal(forms, want) {
			t.Errorf("the forms are\n%q, want\n%q", forms, want)
		}
	}
	t.Run("windows", func(t *testing.T) {
		seenWindows(t)
		readARPInventoryFn = func() []arp.Entry {
			return []arp.Entry{{Key: "Tool, 50%", DisplayName: "Example Tool", Publisher: "Example", DisplayVersion: "7.2"}}
		}
		check(t, seenCapture, "chocolatey:ripgrep", "msstore:9NBLGGH4NNS1", "uninstall_list:Tool%2C 50%25",
			"winget:Vendor.Above", "winget:Vendor.Below", "winget:Vendor.Empty", "winget:Vendor.Player", "winget:Vendor.Unknown")
	})
	t.Run("linux", func(t *testing.T) {
		recordLinux(t)
		check(t, linuxSeenCapture, "dnf:google-chrome-stable", "flatpak:org.example.Notes", "nix:jq", "nix_user:fd", "other:editor")
	})
	t.Run("macos", func(t *testing.T) {
		onRecordMac(t, recordBrew(), func() { check(t, seenCapture, "brew:cask:player", "brew:hello", "nix:ripgrep") })
	})
}

// An app that --update keeps can come from another computer, which says no source.
func TestExcludeNamesAnAppThatTheEarlierSaveKeeps(t *testing.T) {
	seenWindows(t)
	earlier := filepath.Join(t.TempDir(), "earlier.jsonc")
	if err := os.WriteFile(earlier, []byte(`{"version":1,"name":"earlier","leftOut":[{"source":"winget","ref":"Vendor.Mixer","name":"Mixer"}],"apps":[{"id":"example-gone, 5%","refs":{"windows":"Example.Gone"}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, all := seenCapture(t, CaptureFlags{Update: true, Manifest: earlier})
	form := ""
	for _, row := range all.AppsIncluded {
		if row.ID == "Vendor.Mixer" {
			t.Fatal("the app that the earlier save left out is back")
		}
		if row.ManifestID == "example-gone, 5%" {
			form = row.ExcludeID
		}
	}
	if form != "example-gone%2C 5%25" {
		t.Errorf("an app without a source is named %q", form)
	}
	_, rest := seenCapture(t, CaptureFlags{Update: true, Manifest: earlier, Exclude: form})
	if all.LeftOutModules != nil || rest.LeftOutModules == nil {
		t.Errorf("only --exclude leaves out modules: %#v without it, %#v with it", all.LeftOutModules, rest.LeftOutModules)
	}
	if len(rest.AppsIncluded) != len(all.AppsIncluded)-1 || slices.ContainsFunc(rest.AppsIncluded, func(row CaptureApp) bool { return row.ManifestID == "example-gone, 5%" }) {
		t.Errorf("%q does not leave out the app of the earlier save: %+v", form, rest.AppsIncluded)
	}
}
