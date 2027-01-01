// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"maps"
	"slices"
	"testing"
)

// openOnLinux names the modules without an answer for a save from Windows on Linux.
// An entry needs the reason why no true answer is known.
var openOnLinux = map[string]string{}

// A person who sets up a save from Windows on Linux reads for every app of the catalogue
// what happens to it: it installs, a counterpart is offered, or a sentence says why not.
func TestEveryAppOfTheCatalogueHasAnAnswerOnLinux(t *testing.T) {
	everyAppHasAnAnswer(t, PlatformLinux, openOnLinux)
}

// The same is so on a Mac, for a save from Windows and for one from Linux. No app is open there.
func TestEveryAppOfTheCatalogueHasAnAnswerOnAMac(t *testing.T) {
	everyAppHasAnAnswer(t, PlatformDarwin, nil)
}

func everyAppHasAnAnswer(t *testing.T, goos string, openApps map[string]string) {
	t.Helper()
	catalog, err := GetCatalog(productionRepoRoot())
	if err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences(productionRepoRoot(), goos, "", catalog)
	if err != nil {
		t.Fatal(err)
	}
	for id, why := range openApps {
		if catalog[id] == nil || why == "" {
			t.Errorf("%s is in the list of open apps without a module or a reason", id)
		}
	}
	probed := 0
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		// A module of another tier holds settings of the system. It is no app and has no row.
		if catalog[id].Tier != AppsTier {
			continue
		}
		open := false
		for _, identity := range catalog[id].KnownAs() {
			row, here := probe(catalog, prefs, goos, identity)
			if here {
				continue
			}
			probed++
			if row == nil {
				t.Errorf("%s: no row for %s", id, identity)
				continue
			}
			got := row.Mapping()
			if got.Outcome != OutcomeUnknown && (row.Reason == "" || got.Note != "" || len(got.Suggestions) > 0 || got.Outcome != "") {
				continue
			}
			open = true
			if openApps[id] == "" {
				t.Errorf("%s: a save with %s says nothing on %s: outcome %q, reason %q", id, identity, goos, got.Outcome, row.Reason)
			}
		}
		if openApps[id] != "" && !open {
			t.Errorf("%s has an answer now, so take it off the list of open apps", id)
		}
	}
	if probed == 0 {
		t.Error("no package was asked for")
	}
}
