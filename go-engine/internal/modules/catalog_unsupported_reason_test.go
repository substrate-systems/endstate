// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// maxBareUnsupportedLinuxApps is how many source packages of the shipped modules
// still plan as unsupported_on_linux with neither a note nor a suggestion. Those
// are old modules that predate the rule below. Lower it when a note is added;
// never raise it: a new unsupported app brings its note.
const maxBareUnsupportedLinuxApps = 259

// A person moving a Windows capture to Linux reads every skipped app. An app
// the catalogue cannot install must therefore say why it stays behind (a
// note) or what could replace it (a suggestion); a bare unsupported_on_linux
// gives the person nothing to act on.
func TestEveryUnsupportedLinuxAppSaysWhyOrSuggestsAnAlternative(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}

	sources := map[string]bool{}
	for _, mod := range catalog {
		for _, identity := range mod.SourceIdentities() {
			if len(identity) > len("winget:") && identity[:len("winget:")] == "winget:" {
				sources[identity] = true
			}
		}
	}
	identities := make([]string, 0, len(sources))
	for identity := range sources {
		identities = append(identities, identity)
	}
	sort.Strings(identities)

	var bare []string
	unsupported := 0
	for _, identity := range identities {
		app := manifest.App{ID: "probe", Refs: map[string]string{PlatformWindows: identity[len("winget:"):]}}
		got := ResolveWithPreferences(catalog, []manifest.App{app}, nil, PlatformLinux, prefs)
		for _, skipped := range got.Skipped {
			if skipped.Reason != UnsupportedOnReason(PlatformLinux) {
				continue
			}
			unsupported++
			if skipped.Note == "" && len(skipped.Suggestions) == 0 {
				bare = append(bare, identity)
			}
		}
	}
	if unsupported == 0 {
		t.Fatal("the probe found no unsupported app, so it checks nothing")
	}
	if len(bare) > maxBareUnsupportedLinuxApps {
		t.Errorf("%d of %d unsupported-on-linux source packages carry neither a note nor a suggestion, above the ceiling of %d: %v", len(bare), unsupported, maxBareUnsupportedLinuxApps, bare)
	}
}

// A left-behind note that a module's own mapping or note overrides is dead
// text, and one for an identity that a module installs would mislead. Each
// entry must therefore be the explanation the plan really shows.
func TestEveryLeftBehindNoteIsTheOneThePlanShows(t *testing.T) {
	repo := productionRepoRoot()
	catalog, err := GetCatalog(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(repo, PlatformLinux, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(prefs.LeftBehind) == 0 {
		t.Fatal("the shipped catalogue explains no app, so this checks nothing")
	}
	for identity, note := range prefs.LeftBehind {
		var got HostApps
		if manager, name, ok := strings.Cut(identity, ":"); ok && manager != "winget" && manager != "chocolatey" {
			got = ResolveWithPreferences(catalog, nil, map[string][]string{manager: {name}}, PlatformLinux, prefs)
		} else {
			ref := name
			app := manifest.App{ID: "probe", Refs: map[string]string{PlatformWindows: ref}}
			if manager == "chocolatey" {
				app.Driver = "chocolatey"
			}
			got = ResolveWithPreferences(catalog, []manifest.App{app}, nil, PlatformLinux, prefs)
		}
		if len(got.Skipped) != 1 || got.Skipped[0].Reason != UnsupportedOnReason(PlatformLinux) || !strings.HasPrefix(got.Skipped[0].Note, note) { // a replacement of the system package manager adds a sentence
			t.Errorf("%s: the plan shows %+v, not the catalogue note", identity, got.Skipped)
		}
	}
}
