// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// iconPlaces gives an icon for each name in has, and records in which order the places are asked.
func iconPlaces(t *testing.T, has ...string) (asked *[]string) {
	t.Helper()
	asked = &[]string{}
	display, entry, store, desktop, catalogue := displayIconFn, entryIconFn, storeIconFn, desktopIconFn, catalogueIconFn
	t.Cleanup(func() {
		displayIconFn, entryIconFn, storeIconFn, desktopIconFn, catalogueIconFn = display, entry, store, desktop, catalogue
	})
	from := func(place string) func(string) ([]byte, error) {
		return func(name string) ([]byte, error) {
			name = place + " " + name
			*asked = append(*asked, name)
			if slices.Contains(has, name) {
				return []byte(name), nil
			}
			return nil, errors.New("no icon")
		}
	}
	displayIconFn, storeIconFn, desktopIconFn, catalogueIconFn = from("display"), from("store"), from("desktop"), from("catalogue")
	entryIconFn = func(e arp.Entry) ([]byte, error) { return from("entry")(e.Key) }
	return asked
}

func TestAnIconComesFromTheFirstPlaceThatHasIt(t *testing.T) {
	notes := capturedApp{entries: []arp.Entry{{Key: "notes", DisplayIcon: "notes.exe"}}}
	for name, test := range map[string]struct {
		goos  string
		app   capturedApp
		has   []string
		want  string
		asked int
	}{
		"the entry names it":   {"windows", notes, []string{"display notes.exe", "entry notes"}, "display notes.exe", 1},
		"it names a lost file": {"windows", notes, []string{"entry notes"}, "entry notes", 2},
		"it names none":        {"windows", capturedApp{entries: []arp.Entry{{Key: "notes"}}}, []string{"entry notes"}, "entry notes", 1},
		"an app of the Store":  {"windows", capturedApp{storePackage: "Example.Notes_1"}, []string{"store Example.Notes_1"}, "store Example.Notes_1", 1},
		"a system package": {"linux", capturedApp{SeenSource: "dnf", Refs: map[string]string{"linux": "nixpkgs#notes"}, seenRef: "notes"},
			[]string{"desktop notes", "catalogue notes"}, "desktop notes", 1},
		"a Nix package without one": {"linux", capturedApp{SeenSource: "nix", Refs: map[string]string{"linux": "nixpkgs#notes"}},
			[]string{"catalogue notes"}, "catalogue notes", 2},
	} {
		t.Run(name, func(t *testing.T) {
			goos := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = goos })
			captureGOOSFn = func() string { return test.goos }
			asked := iconPlaces(t, test.has...)
			if got := string(newLookReader(true).read(test.app).Icon); got != test.want || len(*asked) != test.asked {
				t.Errorf("got %q after %q, want %q", got, *asked, test.want)
			}
			*asked = nil
			if newLookReader(false).read(test.app); len(*asked) > 0 {
				t.Errorf("asked for %q without need", *asked)
			}
		})
	}
}

// A person can write a desktop entry and a start menu entry, with a picture of their own. No file for others takes it.
func TestAFileForOthersTakesNoIconFromAnEntryOfThePerson(t *testing.T) {
	goos := captureGOOSFn
	t.Cleanup(func() { captureGOOSFn = goos })
	of := func(source, ref string) capturedApp {
		return capturedApp{ID: ref, Installed: true, SeenSource: source, seenRef: ref, Refs: map[string]string{"linux": ref}}
	}
	listed := capturedApp{ID: "notes", Installed: true, SeenSource: "winget", entries: []arp.Entry{{Key: "notes", DisplayIcon: "gone.exe"}}}
	for system, test := range map[string]struct {
		apps        []capturedApp
		own, others map[string]string
	}{
		"linux": {[]capturedApp{of("dnf", "notes"), of("dnf", "paint"), of("other", "editor")},
			map[string]string{"notes": "desktop notes", "paint": "desktop paint", "editor": "desktop editor"},
			map[string]string{"notes": "", "paint": "catalogue paint"}},
		"windows": {[]capturedApp{listed}, map[string]string{"notes": "entry notes"}, map[string]string{"notes": ""}},
	} {
		captureGOOSFn = func() string { return system }
		asked := iconPlaces(t, "desktop notes", "desktop paint", "catalogue paint", "desktop editor", "catalogue editor", "entry notes")
		for name, flags := range map[string]CaptureFlags{"own": {}, "share": {Share: true}, "sanitize": {Sanitize: true, Icons: true}} {
			*asked = nil
			want := test.others
			if name == "own" {
				want = test.own
			}
			got := map[string]string{}
			_, saved := captureLooks(flags, test.apps)
			for id, look := range saved {
				got[id] = string(look.Icon)
			}
			if !maps.Equal(got, want) {
				t.Errorf("%s, %s: %q, want %q", system, name, got, want)
			}
			for _, place := range *asked {
				if name != "own" && !strings.HasPrefix(place, "display ") && !strings.HasPrefix(place, "catalogue ") {
					t.Errorf("%s, %s: looked at %q", system, name, place)
				}
			}
		}
	}
}

// A person who comes from another system sees the icon of an app before it is here.
func TestAPlanShowsTheIconsOfWhatLinuxCanInstall(t *testing.T) {
	host := hostOSFn
	t.Cleanup(func() { hostOSFn = host })
	plan := func(icons bool) *PlanResult {
		p := &PlanResult{Actions: []planner.PlanAction{
			{ID: "paint", Driver: "flatpak", Ref: "org.example.Paint"},
			{ID: "notes", Driver: "nix", Ref: "nixpkgs#notes"},
			{ID: "viewer", Driver: "catalog", Mapping: &modules.PlatformMapping{Suggestions: []modules.Suggestion{
				{App: manifest.App{Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Paint"}}},
				{App: manifest.App{Refs: map[string]string{"linux": "nixpkgs#gone"}}},
			}}},
		}}
		p.showLooks(PlanFlags{Icons: icons})
		return p
	}
	has := []string{"catalogue org.example.Paint", "catalogue notes"}
	for _, goos := range []string{"linux", "windows"} {
		for _, icons := range []bool{true, false} {
			hostOSFn = func() string { return goos }
			asked := iconPlaces(t, has...)
			p, shown := plan(icons), 0
			for _, icon := range []string{p.Actions[0].Icon, p.Actions[1].Icon, p.Actions[2].Mapping.Suggestions[0].Icon} {
				if icon != "" {
					shown++
				}
			}
			if want := goos == "linux" && icons; want != (shown == 3) || !want && (shown > 0 || len(*asked) > 0) {
				t.Errorf("%s, icons %v: %d icons after %q", goos, icons, shown, *asked)
			}
			if p.Actions[2].Icon != "" || p.Actions[2].Mapping.Suggestions[1].Icon != "" {
				t.Errorf("%s: an icon that nobody has", goos)
			}
		}
	}
}
