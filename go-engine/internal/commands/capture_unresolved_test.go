// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// ownedFiles is a distribution whose package manager knows the owners of menu entries.
type ownedFiles struct {
	fakeHostPackages
	owners map[string][]string
	asked  *[]string
}

func (o ownedFiles) Owners(_ distro.Manager, files []string) map[string][]string {
	*o.asked = append(*o.asked, files...)
	return o.owners
}

// A person sees in the menu what the save holds as a package. The engine says so for each
// entry that it could not place, and says nothing where it does not know.
func TestAnUnresolvedEntryNamesItsPackage(t *testing.T) {
	const menu = "/usr/share/applications/"
	entry := func(source, ref, path string) discovery.UnresolvedItem {
		return discovery.UnresolvedItem{ID: source + ":" + ref, DisplayName: ref, Path: path, Evidence: []discovery.Evidence{{Source: source, Ref: ref}}}
	}
	entries := []discovery.UnresolvedItem{
		entry("desktop", "google-chrome.desktop", menu+"google-chrome.desktop"),
		entry("desktop", "jq.desktop", menu+"jq.desktop"),
		entry("desktop", "tool.desktop", menu+"tool.desktop"),
		entry("desktop", "part.desktop", menu+"part.desktop"),
		entry("desktop", "website.desktop", menu+"website.desktop"),
		entry("desktop", "example-player_player.desktop", "/var/lib/snapd/desktop/applications/example-player_player.desktop"),
		entry("desktop", "example-player+work_player.desktop", "/var/lib/snapd/desktop/applications/example-player+work_player.desktop"),
		entry("rpm", "example-tool", ""),
		entry("flatpak", "org.example.Notes", ""),
		entry("flatpak", "org.example.Mail, Notes", ""),
		entry("snap", "example-player", ""),
		entry("nix-user-profile", "local-tool", ""),
		entry("executable", "editor", ""),
	}
	run := func(t *testing.T, flags CaptureFlags, owners map[string][]string) (map[string]string, []string) {
		t.Helper()
		recordLinux(t)
		var asked []string
		newHostPackagesFn = func() hostPackages {
			return ownedFiles{fakeHostPackages{manager: distro.DNF}, owners, &asked}
		}
		answered := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			result, err := answered(ctx, request, r)
			result.Unresolved = slices.Clone(entries)
			result.NativeInventory["dnf"] = []string{"example-tool"}
			for i, intent := range result.Resolved {
				if intent.ID == "jq" { // the distribution has a second copy
					result.Resolved[i].Evidence = append(slices.Clone(intent.Evidence), discovery.Evidence{Source: "rpm", Ref: "jq"})
				}
			}
			return result, err
		}
		_, answer := linuxSeenCapture(t, flags)
		got := map[string]string{}
		for _, row := range answer.Discovery.Unresolved {
			raw, err := json.Marshal(row)
			if err != nil || strings.Contains(string(raw), menu) {
				t.Errorf("the answer holds a path of this computer: %s %v", raw, err)
			}
			if (row.Package == "") != (row.InSave == nil) {
				t.Errorf("%s: one of the two fields is alone: %s", row.ID, raw)
			}
			if row.InSave != nil {
				got[row.ID] = fmt.Sprint(row.Package, " ", *row.InSave)
			}
		}
		return got, asked
	}
	check := func(t *testing.T, got, want map[string]string) {
		t.Helper()
		for _, e := range entries {
			if got[e.ID] != want[e.ID] {
				t.Errorf("%s: %q, want %q", e.ID, got[e.ID], want[e.ID])
			}
		}
	}
	owners := map[string][]string{
		menu + "google-chrome.desktop": {"google-chrome-stable"},
		menu + "jq.desktop":            {"jq"},
		menu + "tool.desktop":          {"another-owner", "example-tool"},
		menu + "part.desktop":          {"example-part"},
	}
	want := map[string]string{
		"desktop:google-chrome.desktop":              "dnf:google-chrome-stable true",
		"desktop:jq.desktop":                         "nix:jq true",
		"desktop:tool.desktop":                       "dnf:example-tool true",
		"desktop:part.desktop":                       "dnf:example-part false",
		"desktop:example-player_player.desktop":      "snap:example-player false",
		"desktop:example-player+work_player.desktop": "snap:example-player_work false", // a second copy of the snap
		"rpm:example-tool":                           "dnf:example-tool true",
		"flatpak:org.example.Notes":                  "flatpak:org.example.Notes true",
		"flatpak:org.example.Mail, Notes":            "flatpak:org.example.Mail%2C Notes false",
		"snap:example-player":                        "snap:example-player false",
	}
	got, asked := run(t, CaptureFlags{}, owners)
	check(t, got, want)
	if len(asked) != 5 || slices.ContainsFunc(asked, func(file string) bool { return !strings.HasPrefix(file, menu) }) {
		t.Errorf("the package manager was asked about %q, want the five files of its own menu once", asked)
	}
	t.Run("an app that is left out", func(t *testing.T) {
		got, _ := run(t, CaptureFlags{Exclude: want["desktop:google-chrome.desktop"][:len("dnf:google-chrome-stable")]}, owners)
		without := map[string]string{}
		for id, text := range want {
			without[id] = text
		}
		without["desktop:google-chrome.desktop"] = "dnf:google-chrome-stable false"
		check(t, got, without)
	})
	t.Run("the package manager does not answer", func(t *testing.T) {
		got, _ := run(t, CaptureFlags{}, nil)
		without := map[string]string{}
		for id, text := range want {
			if !strings.HasSuffix(id, ".desktop") || strings.HasPrefix(text, "snap:") {
				without[id] = text
			}
		}
		check(t, got, without)
	})
}

// Debian names the architecture of a foreign package, and the owner of a file comes without it.
func TestAnUnresolvedEntryNamesAPackageOfAnotherArchitecture(t *testing.T) {
	recordLinux(t)
	const file = "/usr/share/applications/game-store.desktop"
	newHostPackagesFn = func() hostPackages {
		return ownedFiles{fakeHostPackages{manager: distro.APT}, map[string][]string{file: {"game-store"}}, new([]string)}
	}
	for _, inventory := range [][]string{{"game-store:i386"}, {"game-store", "game-store:i386"}, {"game-store:i386", "game-store"}} {
		discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
			return discovery.Result{SchemaVersion: discovery.SchemaVersion, NativeInventory: map[string][]string{"apt": inventory},
				Unresolved: []discovery.UnresolvedItem{{ID: "desktop:game-store.desktop", Path: file}}}, nil
		}
		want := "apt:game-store"
		if len(inventory) == 1 {
			want += ":i386"
		}
		_, answer := linuxSeenCapture(t, CaptureFlags{})
		if row := answer.Discovery.Unresolved[0]; row.Package != want || row.InSave == nil || !*row.InSave {
			t.Errorf("%q: the entry belongs to %q, want %q in the save", inventory, row.Package, want)
		}
	}
}
