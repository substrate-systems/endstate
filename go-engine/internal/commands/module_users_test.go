// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The package of an app says which settings are its own, also when only the channel, the
// language or the edition of the package is new. The name counts when no module names
// the package, and only the whole name. A saved preference always says its app.
func TestThePackageElseTheNameFindsTheSettings(t *testing.T) {
	catalog := map[string]*modules.Module{
		"apps.example-notes":    {ID: "apps.example-notes", DisplayName: "Writing Desk", Matches: modules.MatchCriteria{Winget: []string{"Example.Notes"}, UninstallDisplayName: []string{"^Example Notes \\d"}}},
		"apps.example-padpp":    {ID: "apps.example-padpp", DisplayName: "Example Pad++", Matches: modules.MatchCriteria{Winget: []string{"Example.Pad"}, Chocolatey: []string{"examplepad"}}},
		"apps.example-pad-sync": {ID: "apps.example-pad-sync", DisplayName: "Example Pad Sync", Matches: modules.MatchCriteria{Winget: []string{"Example.Pad"}}},
		"desktop.example-clock": {ID: "desktop.example-clock", DisplayName: "Example Clock"},
		// No package manager has the app under this name any more: its maker renamed it.
		"apps.example-surf": {ID: "apps.example-surf", DisplayName: "Example Surf", Matches: modules.MatchCriteria{Winget: []string{"Old.Surf"}, UninstallDisplayName: []string{"^Example Surf"}},
			Platforms: map[string]modules.PlatformVariant{"windows": {Class: modules.ClassUnsupported}}},
		"apps.example-desktop": {ID: "apps.example-desktop", DisplayName: "Example Desktop", Matches: modules.MatchCriteria{Winget: []string{"New.Desktop"}}},
	}
	users := newModuleUsers(catalog, []manifest.PortableSetting{{AppID: "my-writer", ModuleID: "apps.example-notes"}})
	for _, test := range []struct{ why, id, driver, ref, name, want string }{
		{"its package", "a", "", "Example.Notes", "Abc", "apps.example-notes"},
		{"a package in another spelling", "a", "winget", "example.notes", "Abc", "apps.example-notes"},
		{"an edition of its package", "a", "", "Example.Notes.Beta.de", "Abc", "apps.example-notes"},
		{"a longer package name", "a", "", "Example.NotesPlus", "Abc", ""},
		{"a package of two modules", "a", "", "Example.Pad", "Abc", "apps.example-pad-sync apps.example-padpp"},
		{"the package before the name", "a", "", "Example.Notes", "Example Pad++", "apps.example-notes"},
		{"another package manager", "a", "chocolatey", "ExamplePad.install", "Abc", "apps.example-padpp"},
		{"the name of an unknown package", "a", "chocolatey", "writing", "writing desk", "apps.example-notes"},
		{"the name of the folder", "example-notes", "chocolatey", "x", "", "apps.example-notes"},
		{"its name in the list of installed software", "a", "", "", "Example Notes 3", "apps.example-notes"},
		{"a name without its signs", "a", "", "", "Example Pad", ""},
		{"more words than the name has", "a", "", "", "Writing Desk Viewer", ""},
		{"the name of a desktop setting", "example-clock", "", "", "Example Clock", ""},
		{"a saved preference", "my-writer", "", "Example.Pad", "Abc", "apps.example-notes apps.example-pad-sync apps.example-padpp"},
		{"the old name under the new package", "a", "", "New.Desktop", "Example Surf", "apps.example-desktop apps.example-surf"},
		{"the new name under the new package", "a", "", "New.Desktop", "Example Desktop", "apps.example-desktop"},
		{"only the start of the old name", "a", "", "New.Desktop", "Example Surf Viewer", "apps.example-desktop"},
		{"nothing", "", "", "", "", ""},
	} {
		app := manifest.App{ID: test.id, Driver: test.driver, DisplayName: test.name}
		if test.ref != "" {
			app.Refs = map[string]string{"windows": test.ref}
		}
		if got := strings.Join(slices.Sorted(maps.Keys(users.of(app))), " "); got != test.want {
			t.Errorf("%s: %q, want %q", test.why, got, test.want)
		}
	}
}
