// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"sort"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

func inventoryModule(class string, unfree bool, apt ...string) map[string]*Module {
	return map[string]*Module{"apps.tool": {ID: "apps.tool", DisplayName: "Tool", Platforms: map[string]PlatformVariant{PlatformLinux: {
		Class: class, Note: "Loses the plugins.", Install: &PlatformInstall{Ref: "tool", RequiresUnfree: unfree},
		Equivalents: map[string][]string{"apt": apt},
	}}}}
}

// A package that a lossy or unfree module would install is never installed
// silently, and never left as a gap without a reason: the plan shows it skipped,
// says what consent it needs, and installs it once the person gives that consent.
func TestInventoryPackageNeedingConsentIsSkippedWithAReason(t *testing.T) {
	for _, tc := range []struct {
		name    string
		class   string
		unfree  bool
		reason  string
		consent Choice
	}{
		{"lossy", ClassLossy, false, ReasonNeedsConsent, Choice{AllowLossy: true}},
		{"unfree", ClassExact, true, ReasonNeedsUnfree, Choice{AllowUnfree: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog := inventoryModule(tc.class, tc.unfree, "tool-core", "tool-extras")
			inventory := map[string][]string{"apt": {"tool-core", "tool-extras"}}

			got := ResolveWithPreferences(catalog, nil, inventory, PlatformLinux, Preferences{})
			if len(got.Apps) != 0 || len(got.UnmappedInventory) != 0 || len(got.Skipped) != 1 {
				t.Fatalf("apps = %v, unmapped = %v, skipped = %+v; want one skipped row for the module", got.Apps, got.UnmappedInventory, got.Skipped)
			}
			if skipped := got.Skipped[0]; skipped.Reason != tc.reason || skipped.SourceID != "apt:tool-core" || skipped.ModuleID != "apps.tool" {
				t.Errorf("skipped = %+v, want reason %s from apt:tool-core via apps.tool", skipped, tc.reason)
			}

			// Consent on any package of the module counts, the later one included.
			for _, consentedFor := range []string{"apt:tool-core", "apt:tool-extras"} {
				consented := Preferences{Choices: map[string]Choice{consentedFor: tc.consent}}
				got = ResolveWithPreferences(catalog, nil, inventory, PlatformLinux, consented)
				if len(got.Apps) != 1 || len(got.Skipped) != 0 {
					t.Errorf("consent on %s: apps = %v, skipped = %+v; want the module installed once and nothing skipped", consentedFor, got.Apps, got.Skipped)
				}
			}
		})
	}
}

// A package whose only counterpart is a different program is offered as an
// opt-in suggestion, and installs that counterpart only when the person picks it.
func TestInventoryPackageOffersItsCounterpartAsASuggestion(t *testing.T) {
	counterpart := Alternative{ID: "tool-lite", Name: "Tool Lite", Platform: PlatformLinux, Note: "Drops the plugins.",
		From: []string{"apt:tool-full"}, Install: &PlatformInstall{Ref: "tool-lite"}}
	prefs := Preferences{Alternatives: map[string][]Alternative{"apt:tool-full": {counterpart}}}
	inventory := map[string][]string{"apt": {"tool-full"}}

	got := ResolveWithPreferences(nil, nil, inventory, PlatformLinux, prefs)
	if len(got.UnmappedInventory) != 0 || len(got.Apps) != 0 || len(got.Skipped) != 1 ||
		got.Skipped[0].Reason != UnsupportedOnReason(PlatformLinux) || len(got.Skipped[0].Suggestions) != 1 {
		t.Fatalf("offered = %+v, unmapped = %v; want one skipped row carrying the suggestion", got.Skipped, got.UnmappedInventory)
	}

	prefs.Choices = map[string]Choice{"apt:tool-full": {Alternative: "tool-lite"}}
	got = ResolveWithPreferences(nil, nil, inventory, PlatformLinux, prefs)
	if len(got.Apps) != 1 || got.Apps[0].Refs[PlatformLinux] != "tool-lite" || len(got.Mapped) != 1 ||
		got.Mapped[0].AppID != got.Apps[0].ID || got.Mapped[0].Class != ClassLossy || got.Mapped[0].Alternative != "tool-lite" || got.Mapped[0].SourceID != "apt:tool-full" {
		t.Errorf("chosen counterpart: apps = %+v, mapped = %+v; want tool-lite installed as lossy from apt:tool-full", got.Apps, got.Mapped)
	}

	prefs.Choices = map[string]Choice{"apt:tool-full": {Alternative: "not-offered"}}
	got = ResolveWithPreferences(nil, nil, inventory, PlatformLinux, prefs)
	if len(got.Apps) != 0 || len(got.Skipped) != 1 || got.Skipped[0].Reason != ReasonUnknownChoice {
		t.Errorf("an alternative the catalogue does not offer: apps = %v, skipped = %+v; want %s", got.Apps, got.Skipped, ReasonUnknownChoice)
	}
}

// A person may have chosen a suggestion that the catalogue later turned into the
// app's own module. The saved choice still installs that program, and never
// lets the module replace a different one that the person chose.
func TestChoiceOfASuggestionThatBecameAModuleUsesTheModule(t *testing.T) {
	catalog := map[string]*Module{"apps.tool": {ID: "apps.tool", Matches: MatchCriteria{Winget: []string{"Example.Tool"}},
		Platforms: map[string]PlatformVariant{PlatformLinux: {Class: ClassExact, Install: &PlatformInstall{Ref: "tool"},
			Equivalents: map[string][]string{"apt": {"tool"}}}}}}
	app := manifest.App{ID: "captured", Refs: map[string]string{PlatformWindows: "Example.Tool"}}
	inventory := map[string][]string{"apt": {"tool"}}

	for _, tc := range []struct {
		chosen    string
		installed bool
	}{{"tool", true}, {"other-tool", false}} {
		choice := Choice{Alternative: tc.chosen}
		for source, got := range map[string]HostApps{
			"app":       ResolveWithPreferences(catalog, []manifest.App{app}, nil, PlatformLinux, Preferences{Choices: map[string]Choice{"winget:Example.Tool": choice}}),
			"inventory": ResolveWithPreferences(catalog, nil, inventory, PlatformLinux, Preferences{Choices: map[string]Choice{"apt:tool": choice}}),
		} {
			installed := len(got.Apps) == 1 && got.Apps[0].Refs[PlatformLinux] == "tool" && len(got.Skipped) == 0
			refused := len(got.Apps) == 0 && len(got.Skipped) == 1 && got.Skipped[0].Reason == ReasonUnknownChoice
			if tc.installed && !installed || !tc.installed && !refused {
				t.Errorf("%s, chosen %s: apps = %+v, skipped = %+v", source, tc.chosen, got.Apps, got.Skipped)
			}
		}
	}
}

// The note on a skipped package must not say that nothing can install it when
// a counterpart can: one that installs through the system package manager says
// that it needs an administrator step, before the person chooses it.
func TestInventorySuggestionNoteSaysWhatChoosingACounterpartNeeds(t *testing.T) {
	nix := Alternative{ID: "tool-lite", Name: "Tool Lite", Platform: PlatformLinux, Note: "Drops the plugins.", Install: &PlatformInstall{Ref: "tool-lite"}}
	system := Alternative{ID: "tool-kit", Name: "Tool Kit", Platform: PlatformLinux, Note: "Same files.", Install: &PlatformInstall{Driver: NativeDriver, Ref: "tool-kit"}}
	inventory := map[string][]string{"apt": {"tool-full"}}
	note := func(options ...Alternative) string {
		got := ResolveWithPreferences(nil, nil, inventory, PlatformLinux, Preferences{Alternatives: map[string][]Alternative{"apt:tool-full": options}})
		if len(got.Skipped) != 1 {
			t.Fatalf("skipped = %+v, want one row", got.Skipped)
		}
		return got.Skipped[0].Note
	}

	if got := note(nix); !strings.Contains(got, "you can choose a counterpart") || strings.Contains(got, "administrator") {
		t.Errorf("note for a Nix counterpart = %q, want an offer to choose one and no administrator step", got)
	}
	if got := note(nix, system); !strings.Contains(got, "Tool Kit") || !strings.Contains(got, "administrator step") || strings.Contains(got, "Tool Lite") {
		t.Errorf("note with a system counterpart = %q, want it to name Tool Kit and its administrator step only", got)
	}

	// A module's own note keeps its words and still gains the administrator step.
	catalog := map[string]*Module{"apps.tool": {ID: "apps.tool", DisplayName: "Tool", Matches: MatchCriteria{Winget: []string{"Example.Tool"}},
		Platforms: map[string]PlatformVariant{PlatformLinux: {Class: ClassUnsupported, Note: "No Linux build."}}}}
	apps := []manifest.App{{ID: "tool", Refs: map[string]string{"windows": "Example.Tool"}}}
	got := ResolveWithPreferences(catalog, apps, nil, PlatformLinux, Preferences{Alternatives: map[string][]Alternative{"winget:Example.Tool": {system}}})
	if len(got.Skipped) != 1 || !strings.HasPrefix(got.Skipped[0].Note, "No Linux build.") || !strings.Contains(got.Skipped[0].Note, "administrator step") {
		t.Errorf("skipped = %+v, want the module's note followed by the administrator step", got.Skipped)
	}
}

// The dependency class comes from a section only, and a mapping always wins
// over it, so a library the catalogue knows still installs.
func TestInventoryDependencyNeedsASectionAndYieldsToTheCatalogue(t *testing.T) {
	prefs := Preferences{
		LeftBehind: map[string]string{"apt:libexplained1": "Not installed. A note says why."},
		Sections:   map[string]map[string]string{"apt": {"libexample1": "universe/libs", "libexplained1": "libs", "libprogram": "utils", "example-fonts": "fonts"}},
	}
	inventory := map[string][]string{"apt": {"libexample1", "libexplained1", "libprogram", "example-fonts", "libnosection"}}

	got := ResolveWithPreferences(nil, nil, inventory, PlatformLinux, prefs)
	sort.Strings(got.Dependencies)
	sort.Strings(got.UnmappedInventory)

	if strings.Join(got.Dependencies, ",") != "apt:example-fonts,apt:libexample1" {
		t.Errorf("dependencies = %v, want the two packages filed under dependency sections", got.Dependencies)
	}
	if strings.Join(got.UnmappedInventory, ",") != "apt:libnosection,apt:libprogram" {
		t.Errorf("unmapped = %v, want the program section and the package with no section, whatever their names", got.UnmappedInventory)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].SourceID != "apt:libexplained1" || got.Skipped[0].Note == "" {
		t.Errorf("skipped = %+v, want the explained library kept as a noted skip, not a dependency", got.Skipped)
	}
}
