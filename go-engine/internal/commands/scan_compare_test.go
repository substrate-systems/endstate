// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/brew"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	thisComputer  = "00000000000000000000000000000001"
	otherComputer = "00000000000000000000000000000002"
)

func withCaptureGOOS(t *testing.T, goos string) {
	t.Helper()
	original := captureGOOSFn
	captureGOOSFn = func() string { return goos }
	t.Cleanup(func() { captureGOOSFn = original })
}

// Short ways to write an installed app. As in a capture, its reference is what a setup
// installs, and seenRef is its name in the source that it came from.
func seenWinget(ref, version, key string) capturedApp {
	app := capturedApp{ID: wingetIDToManifestID(ref), Refs: map[string]string{"windows": ref}, Name: ref, Installed: true}
	if key != "" {
		app.Fingerprint = &manifest.InstallFingerprint{Key: key, Publisher: "Example Software"}
	}
	app.saw(version, effectiveCapturedSource(app))
	return app
}

func seenChocolatey(ref, version, key string) capturedApp {
	app := seenWinget(ref, version, key)
	app.Driver = "chocolatey"
	app.saw(version, "chocolatey")
	return app
}

// withEntries is app with the uninstall entries that a reading found for it.
func withEntries(app capturedApp, entries ...arp.Entry) capturedApp {
	app.entries = entries
	return app
}

func seenListed(key, version string) capturedApp {
	app := capturedApp{ID: wingetIDToManifestID(key), Refs: map[string]string{}, Name: key, Installed: true,
		Fingerprint: &manifest.InstallFingerprint{Key: key, Publisher: "Example Software", Version: version}}
	app.saw(version, "uninstall_list")
	return withEntries(app, arp.Entry{Key: key, Publisher: "Example Software", DisplayName: key, DisplayVersion: version})
}

func seenFlatpak(name, ref, version string) capturedApp {
	app := capturedApp{ID: name, Refs: map[string]string{"linux": ref}, Driver: "flatpak", Name: name, Installed: true}
	app.saw(version, "flatpak")
	return app
}

const nixRevision = "github:NixOS/nixpkgs/0000000000000000000000000000000000000000#"

// seenMapped is one that Linux discovery knows by its ID, wherever it came from.
func seenMapped(id, source, seenRef, version string) capturedApp {
	app := capturedApp{ID: id, Refs: map[string]string{"linux": nixRevision + id}, Name: id, Installed: true,
		Equivalents: map[string][]string{"dnf": {id}, "apt": {id}}, seenRef: seenRef}
	app.saw(version, source)
	return app
}

func seenBrew(ref, version string) capturedApp {
	app := capturedApp{ID: strings.TrimPrefix(ref, "cask:"), Refs: map[string]string{"darwin": ref}, Driver: "brew", Name: ref, Installed: true}
	app.saw(version, "brew")
	return app
}

// asSaved is app after a save and a load, which keep only the fields of a manifest.
func asSaved(t *testing.T, app capturedApp) savedApp {
	t.Helper()
	data, err := json.Marshal(app)
	if err != nil {
		t.Fatal(err)
	}
	var saved manifest.App
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	return savedAppOf(saved)
}

func leftOutFrom(save *manifest.Manifest) (apps []leftOutApp) {
	for _, left := range save.LeftOut {
		apps = append(apps, leftOutAppOf(nil, left))
	}
	return apps
}

// answered gives each source the state "succeeded", and with "name:state" another one.
func answered(sources ...string) captureSources {
	states := captureSources{}
	for _, source := range sources {
		name, state, other := strings.Cut(source, ":")
		if !other {
			state = string(discovery.SourceSucceeded)
		}
		states[name] = discovery.SourceState(state)
	}
	return states
}

func scanText(row ScanApp) string {
	text := row.Source + " " + row.Ref + " " + row.Change
	for _, part := range []string{row.Direction, row.Reason} {
		if part != "" {
			text += "/" + part
		}
	}
	return text
}

func checkRows(t *testing.T, rows []ScanApp, changes ScanChanges) {
	t.Helper()
	counted := map[string]int{}
	for _, row := range rows {
		counted[row.Change]++
		if (row.Reason != "") != (row.Change == "not_checked") {
			t.Errorf("only a row that was not checked has a reason: %s", scanText(row))
		}
		if row.Direction != "" && row.Change != "moved" {
			t.Errorf("only a moved row has a direction: %s", scanText(row))
		}
		if row.Change == "gone" && (row.Saved == nil || row.Version != "") {
			t.Errorf("a gone app has only what the save says: %s", scanText(row))
		}
	}
	c := changes.Counts
	want := ScanCounts{Gone: counted["gone"], New: counted["new"], Moved: counted["moved"], Same: counted["same"], LeftOut: counted["left_out"], NotChecked: counted["not_checked"]}
	if c != want || c.Gone+c.New+c.Moved+c.Same+c.LeftOut+c.NotChecked != len(rows) {
		t.Errorf("the counts %+v do not add up to the %d rows", c, len(rows))
	}
}

func TestCompareWithASave(t *testing.T) {
	windows := answered("winget", "msstore", "uninstall_list", "chocolatey:not_available")
	linux := answered("flatpak", "dnf", "apt:not_available", "other", "nix", "nix_user", "snap:not_available")
	notes, notesNewer := seenWinget("Example.Notes", "2.9", "Notes"), seenWinget("Example.Notes", "2.10", "Notes")
	paint := seenFlatpak("Example-Paint", "org.example.Paint", "3.1")
	held := notes
	held.Version = "2.9"
	notesEntry := arp.Entry{Key: "Notes", Publisher: "Example Software", DisplayName: "Notes", DisplayVersion: "2.10"}

	chocolateyFails := answered("winget", "msstore", "uninstall_list", "chocolatey:failed")
	named := func(app capturedApp, name string) capturedApp {
		app.Name = name
		for i := range app.entries {
			app.entries[i].DisplayName = name
		}
		return app
	}
	countedTwice := named(seenWinget("Example.Notes", "r9", "Notes_1"), "Notes 2.9")
	countedTwice.Fingerprint.Version = "2.9"
	storeFails := answered("winget", "uninstall_list", "msstore:failed")
	seenStore := func(product string) capturedApp {
		app := seenWinget(product, "1.0", "")
		app.Source, app.SeenSource = "msstore", "msstore"
		return app
	}
	readAll := func(c *saveComparison) {
		c.save.ReadSources = []string{"chocolatey", "msstore", "uninstall_list", "winget"}
	}

	for _, tc := range []struct {
		name         string
		goos         string
		saved, found []capturedApp
		sources      captureSources
		edit         func(*saveComparison)
		want         []string
	}{
		{name: "the version of the save", saved: []capturedApp{notes}, found: []capturedApp{notes}, want: []string{"winget Example.Notes same"}},
		{name: "a newer version", saved: []capturedApp{notes}, found: []capturedApp{notesNewer}, want: []string{"winget Example.Notes moved/newer"}},
		{name: "an older version came back", saved: []capturedApp{notesNewer}, found: []capturedApp{notes}, want: []string{"winget Example.Notes moved/older"}},
		{name: "one version in two writings", saved: []capturedApp{seenWinget("Example.Notes", "2.9", "")}, found: []capturedApp{seenWinget("Example.Notes", "2.9.0", "")},
			want: []string{"winget Example.Notes same"}},
		{name: "versions without an order", saved: []capturedApp{seenWinget("Example.Notes", "r12-beta", "")}, found: []capturedApp{seenWinget("Example.Notes", "r13", "")},
			want: []string{"winget Example.Notes moved"}},
		{name: "one removed, one added, one updated",
			saved: []capturedApp{notes, seenWinget("Example.Mixer", "1.0", ""), seenWinget("Example.Viewer", "4.0", "")},
			found: []capturedApp{notesNewer, seenWinget("Example.Timer", "0.3", ""), seenWinget("Example.Viewer", "4.0", "")},
			want:  []string{"winget Example.Mixer gone", "winget Example.Notes moved/newer", "winget Example.Timer new", "winget Example.Viewer same"}},
		{name: "two apps that name nothing", found: []capturedApp{{ID: "a", Name: "A", SeenSource: "uninstall_list"}, {ID: "b", Name: "B", SeenSource: "uninstall_list"}},
			want: []string{"uninstall_list  new", "uninstall_list  new"}},
		{name: "another letter case", saved: []capturedApp{seenWinget("example.notes", "2.9", "")}, found: []capturedApp{notes}, want: []string{"winget Example.Notes same"}},

		{name: "no version now", saved: []capturedApp{notes}, found: []capturedApp{seenWinget("Example.Notes", "Unknown", "")}, want: []string{"winget Example.Notes not_checked/no_version"}},
		{name: "no version at the save", saved: []capturedApp{seenWinget("Example.Notes", "< 2.9", "")}, found: []capturedApp{notes}, want: []string{"winget Example.Notes not_checked/no_version"}},
		{name: "not installed at the save", saved: []capturedApp{{ID: "example-notes", Refs: notes.Refs}}, found: []capturedApp{notes}, want: []string{"winget Example.Notes not_checked/no_version"}},
		{name: "a held version", saved: []capturedApp{held}, found: []capturedApp{notesNewer}, want: []string{"winget Example.Notes moved/newer"}},

		{name: "a left-out app", saved: []capturedApp{notes}, found: []capturedApp{notes, seenWinget("Example.Mixer", "1.0", "")},
			edit: func(c *saveComparison) {
				c.leftOut = []leftOutApp{{LeftOutApp: manifest.LeftOutApp{Source: "winget", Ref: "example.mixer"}}, {LeftOutApp: manifest.LeftOutApp{Source: "winget", Ref: "Example.Removed"}}}
			}, want: []string{"winget Example.Mixer left_out", "winget Example.Notes same"}},
		{name: "a left-out app of the uninstall list", found: []capturedApp{seenListed("Mixer", "1.0"), seenListed("Studio", "1.0")},
			edit: func(c *saveComparison) {
				c.leftOut = []leftOutApp{{LeftOutApp: manifest.LeftOutApp{Source: "uninstall_list", Ref: "Mixer", Publisher: "Example Software"}}, {LeftOutApp: manifest.LeftOutApp{Source: "uninstall_list", Ref: "Studio", Publisher: "Another Publisher"}}}
			}, want: []string{"uninstall_list Mixer left_out", "uninstall_list Studio not_checked/uncertain_match"}},

		{name: "a new computer after a setup", saved: []capturedApp{notes, seenWinget("Example.Mixer", "1.0", "")}, found: []capturedApp{notesNewer, seenWinget("Example.Timer", "0.3", "")},
			edit: func(c *saveComparison) { c.save.ComputerID = otherComputer },
			want: []string{"winget Example.Mixer gone", "winget Example.Notes not_checked/other_computer", "winget Example.Timer not_checked/other_computer"}},
		{name: "a computer without an ID", saved: []capturedApp{notes}, found: []capturedApp{notes},
			edit: func(c *saveComparison) { c.computer = "" }, want: []string{"winget Example.Notes not_checked/other_computer"}},
		{name: "a save from an older engine", saved: []capturedApp{notes, seenWinget("Example.Mixer", "1.0", "")}, found: []capturedApp{notes, seenWinget("Example.Timer", "0.3", "")},
			edit: func(c *saveComparison) {
				c.save.CaptureRecord = manifest.CaptureRecord{}
				for i := range c.saved {
					c.saved[i].saw("", "")
				}
			}, want: []string{"winget Example.Mixer gone", "winget Example.Notes not_checked/older_save", "winget Example.Timer not_checked/older_save"}},

		{name: "a source that the save did not read", found: []capturedApp{seenListed("Studio", "1.0")},
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"winget"} }, want: []string{"uninstall_list Studio not_checked/source_failed"}},
		{name: "a save without the uninstall list", found: []capturedApp{seenWinget("Example.Mixer", "1.0", "Mixer")},
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"winget"} }, want: []string{"winget Example.Mixer not_checked/source_failed"}},
		{name: "a save that read the uninstall list knows every app with an entry", found: []capturedApp{seenWinget("Example.Mixer", "1.0", "Mixer")},
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"uninstall_list", "winget"} }, want: []string{"winget Example.Mixer new"}},
		{name: "a source that came after the save", found: []capturedApp{seenChocolatey("example-tool", "1.0", "")}, sources: answered("winget", "chocolatey"),
			want: []string{"chocolatey example-tool new"}},
		{name: "a source that fails now", saved: []capturedApp{notes, seenChocolatey("example-tool", "1.0", "")}, found: []capturedApp{notes}, sources: answered("winget", "chocolatey:failed"),
			want: []string{"chocolatey example-tool not_checked/source_failed", "winget Example.Notes same"}},
		{name: "an entry that a package manager may have now", saved: []capturedApp{notes, seenChocolatey("example-tool", "1.0", "")}, found: []capturedApp{notes, seenListed("Studio", "1.0")},
			sources: chocolateyFails, edit: readAll, want: []string{"chocolatey example-tool not_checked/source_failed", "uninstall_list Studio not_checked/source_failed", "winget Example.Notes same"}},
		{name: "a saved app that a package manager may have now", saved: []capturedApp{notes}, found: []capturedApp{seenListed("Notes", "2.10")},
			sources: chocolateyFails, edit: readAll, want: []string{"uninstall_list Notes not_checked/source_failed"}},
		{name: "a left-out app that the failed source could name", saved: []capturedApp{notes}, found: []capturedApp{notes, seenListed("Studio", "1.0")}, sources: chocolateyFails,
			edit: func(c *saveComparison) {
				c.leftOut = []leftOutApp{{LeftOutApp: manifest.LeftOutApp{Source: "chocolatey", Ref: "example-tool"}}}
			}, want: []string{"uninstall_list Studio not_checked/source_failed", "winget Example.Notes same"}},
		{name: "the Store fails, and none of its apps has an uninstall entry", saved: []capturedApp{seenStore("9NBLGGH40001")}, found: []capturedApp{seenListed("Studio", "1.0")}, sources: storeFails,
			want: []string{"msstore 9NBLGGH40001 not_checked/source_failed", "uninstall_list Studio new"}},
		{name: "the Store fails, and one of its apps can have an uninstall entry", saved: []capturedApp{seenStore("XPDDEXAMPLE001")}, found: []capturedApp{seenListed("Studio", "1.0")}, sources: storeFails,
			want: []string{"msstore XPDDEXAMPLE001 not_checked/source_failed", "uninstall_list Studio not_checked/source_failed"}},
		{name: "a source that is no longer installed", saved: []capturedApp{notes, seenChocolatey("example-tool", "1.0", "Tool")}, found: []capturedApp{notes},
			want: []string{"chocolatey example-tool not_checked/source_failed", "winget Example.Notes same"}},
		{name: "an uninstall list that was not read", saved: []capturedApp{seenListed("Studio", "1.0")}, sources: answered("winget"), want: []string{"uninstall_list Studio not_checked/source_failed"}},
		{name: "a removed app of the uninstall list", saved: []capturedApp{seenListed("Studio", "1.0")}, want: []string{"uninstall_list Studio gone"}},

		{name: "another package manager", saved: []capturedApp{notes}, found: []capturedApp{seenChocolatey("notes", "2.10", "Notes")}, sources: answered("winget", "chocolatey", "uninstall_list"),
			want: []string{"chocolatey notes not_checked/other_source"}},
		{name: "another package manager, which the save did not read", saved: []capturedApp{notes}, found: []capturedApp{seenChocolatey("notes", "2.10", "Notes")}, sources: answered("winget", "chocolatey", "uninstall_list"),
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"uninstall_list", "winget"} }, want: []string{"chocolatey notes not_checked/source_failed"}},
		{name: "a package with an entry that the save lacks, and another source failed at the save", found: []capturedApp{notes},
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"uninstall_list", "winget"} }, want: []string{"winget Example.Notes new"}},
		{name: "a package with an entry, whose source the save did not read", found: []capturedApp{notes},
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"uninstall_list"} }, want: []string{"winget Example.Notes not_checked/source_failed"}},
		{name: "an entry that a package manager could have had at the save", saved: []capturedApp{seenListed("Notes", "2.9")}, found: []capturedApp{notesNewer},
			edit: func(c *saveComparison) { c.save.ReadSources = []string{"uninstall_list", "winget"} }, want: []string{"winget Example.Notes not_checked/source_failed"}},
		{name: "a package and an entry with one name, and Winget no longer names its entries", saved: []capturedApp{seenWinget("Example.Notes", "2.10", ""), seenListed("Example.Notes", "2.10")},
			found: []capturedApp{seenWinget("Example.Notes", "2.10", "")}, sources: answered("winget", "msstore"),
			edit: func(c *saveComparison) {
				c.listed = []arp.Entry{{Key: "Example.Notes", Publisher: "Example Software", DisplayName: "Example.Notes", DisplayVersion: "2.10"}}
			}, want: []string{"uninstall_list Example.Notes not_checked/source_failed", "winget Example.Notes same"}},
		{name: "module recognizes a former package", saved: []capturedApp{notes}, found: []capturedApp{seenListed("Notes", "1.0")},
			edit: func(c *saveComparison) { c.found[0].module = "apps.example-notes" }, want: []string{"uninstall_list Notes not_checked/other_source"}},
		{name: "Winget no longer knows the app", saved: []capturedApp{notes}, found: []capturedApp{seenListed("Notes", "2.10")}, want: []string{"uninstall_list Notes not_checked/other_source"}},
		{name: "Winget counts its versions in another way than the uninstall list, and the key is new", saved: []capturedApp{countedTwice}, found: []capturedApp{named(seenListed("Notes_2", "2.10"), "Notes 2.10")},
			want: []string{"uninstall_list Notes_2 not_checked/other_source"}},
		{name: "a left-out app that Winget counted in another way, and the key is new", found: []capturedApp{named(seenListed("Notes_2", "2.10"), "Notes 2.10")},
			edit: func(c *saveComparison) { c.leftOut = []leftOutApp{{LeftOutApp: leftOutEntry(countedTwice)}} }, want: []string{"uninstall_list Notes_2 not_checked/uncertain_match"}},
		{name: "a package with a new name", saved: []capturedApp{notes}, found: []capturedApp{seenWinget("Example.Notes.Next", "2.10", "Notes")}, want: []string{"winget Example.Notes.Next moved/newer"}},
		{name: "an entry that no row shows", saved: []capturedApp{notes}, sources: answered("winget"),
			edit: func(c *saveComparison) { c.listed = []arp.Entry{notesEntry} },
			want: []string{"winget Example.Notes not_checked/source_failed"}},
		{name: "an entry that belongs to another package", saved: []capturedApp{seenListed("Notes", "2.9")}, found: []capturedApp{withEntries(seenChocolatey("notes", "2.10", ""), notesEntry)},
			sources: answered("winget", "chocolatey", "uninstall_list"), edit: func(c *saveComparison) { c.listed = []arp.Entry{notesEntry} },
			want: []string{"chocolatey notes not_checked/other_source"}},
		{name: "an entry of its own that belongs to another saved app now", saved: []capturedApp{notes, seenListed("Notes Help", "2.9")},
			found: []capturedApp{withEntries(notes, arp.Entry{Key: "Notes", Publisher: "Example Software", DisplayName: "Notes", DisplayVersion: "2.9"},
				arp.Entry{Key: "Notes Help", Publisher: "Example Software", DisplayName: "Notes Help", DisplayVersion: "2.9"})},
			want: []string{"winget Example.Notes same"}}, // the save did not know that it is a part of that app
		{name: "a saved entry can belong to a new package, and Winget no longer names its entries", saved: []capturedApp{seenListed("Studio", "1.0")},
			found: []capturedApp{named(seenWinget("Example.Studio", "1.0", ""), "Studio")}, sources: answered("winget", "msstore"),
			edit: func(c *saveComparison) { c.listed = seenListed("Studio", "1.0").entries },
			want: []string{"uninstall_list Studio not_checked/source_failed", "winget Example.Studio not_checked/uncertain_match"}},
		{name: "a left-out app with one number as its version, and the key is new", found: []capturedApp{named(seenListed("Notes_8", "8"), "Notes 8")},
			edit: func(c *saveComparison) {
				c.leftOut = []leftOutApp{{LeftOutApp: leftOutEntry(named(seenListed("Notes_7", "7"), "Notes 7"))}}
			}, want: []string{"uninstall_list Notes_8 not_checked/uncertain_match"}},
		{name: "one name in two sources", saved: []capturedApp{seenWinget("notes", "1.0", "")}, found: []capturedApp{seenListed("notes", "1.0")},
			want: []string{"uninstall_list notes not_checked/uncertain_match", "winget notes not_checked/uncertain_match"}},

		{name: "a runtime and Endstate", found: []capturedApp{seenWinget(endstateWingetIDs[0], "3.0", ""), seenWinget(endstateWingetIDs[1], "3.0", "")},
			saved: []capturedApp{seenWinget("Microsoft.VCRedist.2015+.x64", "14.0", ""), seenWinget(endstateWingetIDs[0], "2.0", ""), seenWinget(endstateWingetIDs[1], "2.0", "")}},
		{name: "two Linux packages on Windows", saved: []capturedApp{
			{ID: "example-ink", Refs: map[string]string{"linux": "example-ink"}, SeenSource: "nix"},
			{ID: "example-pen", Refs: map[string]string{"linux": "example-pen"}, SeenSource: "nix"}},
			edit: func(c *saveComparison) { c.save.ComputerID, c.save.CaptureOS = otherComputer, "linux" },
			want: []string{"nix example-ink not_checked/other_system", "nix example-pen not_checked/other_system"}},
		{name: "an app installed by hand", saved: []capturedApp{{ID: "example-studio", Refs: map[string]string{}}, {ID: "example-render", Refs: map[string]string{}}},
			edit: func(c *saveComparison) {
				c.saved[0].manualPath, c.saved[1].manualPath, c.saved[1].pathExists = `%ProgramFiles%\Studio`, `%ProgramFiles%\Render`, new(false)
			}, want: []string{"by_hand example-render gone", "by_hand example-studio not_checked/no_version"}},

		{name: "a removed Flatpak", goos: "linux", saved: []capturedApp{paint}, want: []string{"flatpak org.example.Paint gone"}},
		{name: "Flatpak fails", goos: "linux", saved: []capturedApp{paint}, sources: answered("flatpak:failed", "dnf"), want: []string{"flatpak org.example.Paint not_checked/source_failed"}},
		{name: "Flatpak fails, and the distribution has the app too", goos: "linux", saved: []capturedApp{paint}, sources: answered("flatpak:failed", "dnf"),
			found: []capturedApp{seenMapped("Example-Paint", "dnf", "example-paint", "3.1")}, want: []string{"dnf example-paint not_checked/source_failed"}},
		{name: "two Flatpaks with one name", goos: "linux", saved: []capturedApp{paint}, found: []capturedApp{seenFlatpak("Example-Paint", "com.example.Paint", "9")},
			want: []string{"flatpak com.example.Paint new", "flatpak org.example.Paint gone"}},
		{name: "an app from the distribution", goos: "linux", saved: []capturedApp{seenMapped("example-editor", "dnf", "example-editor", "8.1-1"), seenMapped("example-shell", "dnf", "example-shell", "5.2-1")},
			found: []capturedApp{seenMapped("example-editor", "dnf", "example-editor", "8.1-2")}, want: []string{"dnf example-editor moved", "dnf example-shell gone"}},
		{name: "a left-out Flatpak, and another one with its name", goos: "linux", found: []capturedApp{seenFlatpak("Example-Paint", "com.example.Paint", "9")},
			edit: func(c *saveComparison) {
				c.leftOut = []leftOutApp{{manifest.LeftOutApp{Source: "flatpak", Ref: "org.example.Paint"}, []string{"example-paint"}, nil}}
			}, want: []string{"flatpak com.example.Paint new"}},
		{name: "a left-out Flatpak that comes from the distribution now", goos: "linux", found: []capturedApp{seenMapped("Example-Paint", "dnf", "example-paint", "3.1")},
			edit: func(c *saveComparison) {
				c.leftOut = []leftOutApp{{manifest.LeftOutApp{Source: "flatpak", Ref: "org.example.Paint"}, []string{"example-paint"}, nil}}
			}, want: []string{"dnf example-paint left_out"}},
		{name: "from the distribution to Flatpak", goos: "linux", saved: []capturedApp{seenMapped("example-paint", "dnf", "example-paint", "3.0")}, found: []capturedApp{paint},
			want: []string{"flatpak org.example.Paint not_checked/other_source"}},
		{name: "a save of another distribution", goos: "linux", saved: []capturedApp{seenMapped("example-editor", "apt", "example-editor", "8.1"), seenMapped("example-shell", "apt", "example-shell", "5.2")},
			found: []capturedApp{seenMapped("example-editor", "dnf", "example-editor", "8.1")}, edit: func(c *saveComparison) { c.save.ComputerID = otherComputer },
			want: []string{"apt example-shell gone", "dnf example-editor not_checked/other_computer"}},
		{name: "a save of another system", goos: "linux", saved: []capturedApp{notes, seenListed("Studio", "1.0"), {ID: "example-render"}}, found: []capturedApp{seenFlatpak("Example-Notes", "org.example.Notes", "2.9")},
			edit: func(c *saveComparison) {
				c.save.ComputerID, c.save.CaptureOS = otherComputer, "windows"
				c.saved[2].manualPath, c.saved[2].pathExists = `%ProgramFiles%\Render`, new(false)
			}, want: []string{"by_hand example-render not_checked/other_system", "flatpak org.example.Notes not_checked/other_computer", "uninstall_list Studio not_checked/other_system", "winget Example.Notes not_checked/other_system"}},

		{name: "a program without a package manager", goos: "linux", saved: []capturedApp{seenMapped("example-query", "other", "", "")}, found: []capturedApp{seenMapped("example-search", "other", "", "")},
			want: []string{"other example-query not_checked/no_version", "other example-search not_checked/no_version"}},
		{name: "a program that an older save names", goos: "linux", saved: []capturedApp{seenMapped("example-query", "", "", "")},
			edit: func(c *saveComparison) { c.save.CaptureRecord = manifest.CaptureRecord{} }, want: []string{"nix example-query not_checked/older_save"}},
		{name: "Nix is not found and its program is", goos: "linux", saved: []capturedApp{seenMapped("example-pager", "nix", "", "3.0"), seenMapped("example-lister", "nix_user", "", "1.1")},
			found: []capturedApp{seenMapped("example-pager", "other", "", "")}, sources: answered("dnf", "other", "nix:not_available", "nix_user:not_available"),
			want: []string{"nix_user example-lister not_checked/source_failed", "other example-pager not_checked/source_failed"}},
		{name: "a removed Nix package", goos: "linux", saved: []capturedApp{seenMapped("example-pager", "nix", "", "3.0")}, want: []string{"nix example-pager gone"}},
		{name: "the distribution fails and could have the app", goos: "linux", saved: []capturedApp{seenMapped("example-pager", "nix", "", "3.0")}, sources: answered("nix", "dnf:failed"),
			want: []string{"nix example-pager not_checked/source_failed"}},

		{name: "the same app from Homebrew", goos: "darwin", saved: []capturedApp{{ID: "example-search", Refs: map[string]string{"darwin": nixRevision + "example-search"}, SeenSource: "nix", SeenVersion: "14.0"}, seenBrew("cask:example-notes", "2.9")},
			found: []capturedApp{seenBrew("example-search", "14.1"), seenBrew("cask:example-notes", "2.10")}, sources: answered("nix", "brew"),
			want: []string{"brew cask:example-notes moved/newer", "brew example-search not_checked/other_source"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			goos, sources := tc.goos, tc.sources
			if goos == "" {
				goos = "windows"
			}
			if sources == nil {
				sources = map[string]captureSources{"windows": windows, "linux": linux}[goos]
			}
			withCaptureGOOS(t, goos)
			c := saveComparison{save: &manifest.Manifest{Captured: "2031-05-04T09:00:00Z"}, computer: thisComputer, sources: sources}
			c.save.ComputerID = thisComputer
			c.save.ReadSources = []string{"winget", "msstore", "chocolatey", "uninstall_list", "flatpak", "snap", "dnf", "apt", "nix", "nix_user", "brew", "other"}
			for _, app := range tc.saved {
				c.saved = append(c.saved, asSaved(t, app))
			}
			for _, app := range tc.found {
				c.found, c.listed = append(c.found, foundApp{capturedApp: app}), append(c.listed, app.entries...)
			}
			if tc.edit != nil {
				tc.edit(&c)
			}
			rows, changes := c.rows()
			checkRows(t, rows, changes)
			var got []string
			for _, row := range rows {
				got = append(got, scanText(row))
				installed := "unknown"
				if row.app != nil {
					installed = "true"
				} else if row.Change == "gone" {
					installed = "false"
				}
				if installedText(row) != installed {
					t.Errorf("%s: installed = %s, want %s", scanText(row), installedText(row), installed)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("rows\n %q, want\n %q", got, tc.want)
			}
		})
	}
}

// An upgrade gives a Nix package another source and another store path.
func TestAnUpgradedNixPackageIsTheSameApp(t *testing.T) {
	withCaptureGOOS(t, "linux")
	installed := func(id, url, version string) capturedApp {
		app := capturedApp{ID: id, Refs: map[string]string{"linux": url}, Name: id, Installed: true}
		app.saw(version, "nix_user")
		return app
	}
	const attribute = "#legacyPackages.x86_64-linux.example-greeter"
	first := installed("example-greeter", "github:NixOS/nixpkgs/"+strings.Repeat("1", 40)+attribute, "2.2.0")
	upgraded := installed("example-greeter", "github:NixOS/nixpkgs/"+strings.Repeat("2", 40)+"?narHash=sha256-AAAA"+attribute, "2.3.0")
	renamed := asSaved(t, first)
	renamed.ID = "my-greeter"
	doubled := asSaved(t, upgraded)
	doubled.ID = "example-greeter-nix"
	default1, default2 := installed("first", "github:example/first/1#default", "1.0"), installed("second", "github:example/second/1#default", "1.0")

	for _, tc := range []struct {
		name  string
		saved []savedApp
		found []capturedApp
		want  []string
	}{
		{"an upgrade", []savedApp{asSaved(t, first)}, []capturedApp{upgraded}, []string{"nix_user example-greeter moved/newer"}},
		{"another ID in the save", []savedApp{renamed}, []capturedApp{upgraded}, []string{"nix_user example-greeter moved/newer"}},
		{"both revisions in an updated save", []savedApp{asSaved(t, first), doubled}, []capturedApp{upgraded}, []string{"nix_user example-greeter same"}},
		{"both revisions, and the app is gone", []savedApp{asSaved(t, first), doubled}, nil, []string{"nix_user example-greeter gone"}},
		{"two flakes with one attribute", []savedApp{asSaved(t, default1)}, []capturedApp{default2}, []string{"nix_user first gone", "nix_user second new"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := saveComparison{save: &manifest.Manifest{}, saved: tc.saved, computer: thisComputer, sources: answered("nix_user", "nix", "dnf")}
			c.save.ComputerID, c.save.ReadSources = thisComputer, []string{"nix_user", "nix", "dnf"}
			for _, app := range tc.found {
				c.found = append(c.found, foundApp{capturedApp: app})
			}
			rows, changes := c.rows()
			checkRows(t, rows, changes)
			var got []string
			for _, row := range rows {
				got = append(got, scanText(row))
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("rows %q, want %q", got, tc.want)
			}
		})
	}
}

// The person left out an app from one source, and the same app comes from another one. The package
// catalogue knows both names.
func TestALeftOutAppComesFromAnotherSource(t *testing.T) {
	withCaptureGOOS(t, "linux")
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	root := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = root })
	resolveRepoRootFn = func() string { return repo }
	flatpak, nix, other := seenFlatpak("Firefox-flatpak", "org.mozilla.firefox", "130.0"), seenMapped("firefox", "nix_user", "", "130.0"), seenFlatpak("Tool", "org.example.Tool", "1")
	for _, tc := range []struct {
		left  manifest.LeftOutApp
		found capturedApp
		want  string
	}{
		{manifest.LeftOutApp{Source: "nix_user", Ref: "firefox"}, flatpak, "flatpak org.mozilla.firefox left_out"},
		{manifest.LeftOutApp{Source: "dnf", Ref: "firefox"}, flatpak, "flatpak org.mozilla.firefox left_out"},
		{manifest.LeftOutApp{Source: "flatpak", Ref: "org.mozilla.firefox"}, nix, "nix_user firefox left_out"},
		{manifest.LeftOutApp{Source: "nix_user", Ref: "firefox"}, other, "flatpak org.example.Tool new"},
	} {
		sources := answered("flatpak", "dnf", "nix", "nix_user", "other")
		save := &manifest.Manifest{CaptureOS: "linux", CaptureRecord: manifest.CaptureRecord{
			ComputerID: thisComputer, ReadSources: []string{"flatpak", "dnf", "nix", "nix_user", "other"}, LeftOut: []manifest.LeftOutApp{tc.left}}}
		c := comparisonWith(save, &installedReading{apps: []capturedApp{tc.found}}, sources)
		c.computer = thisComputer
		rows, changes := c.rows()
		checkRows(t, rows, changes)
		if len(rows) != 1 || scanText(rows[0]) != tc.want {
			t.Errorf("%s %s is left out: rows %+v, want one: %s", tc.left.Source, tc.left.Ref, rows, tc.want)
		}
	}
}

// Discovery reports a mapped Flatpak twice, as itself and as the app of the catalogue.
func TestAFlatpakThatStandsTwiceIsOneApp(t *testing.T) {
	withCaptureGOOS(t, "linux")
	itself := seenFlatpak("Example-Terminal-flatpak", "org.example.Terminal", "3.0")
	mapped := seenMapped("example-terminal", "flatpak", "org.example.Terminal", "3.0")
	fromDistribution := seenMapped("example-terminal", "dnf", "example-terminal", "3.0-1")
	savedMapped := asSaved(t, mapped)
	savedItself := asSaved(t, itself)
	entry := &packagecatalog.Entry{ID: "example-terminal", Aliases: map[string][]string{"flatpak": {"org.example.Terminal"}}}
	savedMapped.mapped, savedItself.mapped = entry, entry
	for _, order := range [][]savedApp{{savedItself, savedMapped}, {savedMapped, savedItself}} {
		for _, tc := range []struct {
			found []capturedApp
			want  string
		}{
			{[]capturedApp{itself, mapped}, "flatpak org.example.Terminal same"},
			{[]capturedApp{mapped, itself}, "flatpak org.example.Terminal same"},
			{[]capturedApp{itself}, "flatpak org.example.Terminal same"},
			{nil, "flatpak org.example.Terminal gone"},
			{[]capturedApp{fromDistribution}, "dnf example-terminal not_checked/other_source"},
		} {
			c := saveComparison{save: &manifest.Manifest{}, saved: order, computer: thisComputer, sources: answered("flatpak", "dnf", "nix:not_available")}
			c.save.ComputerID, c.save.ReadSources = thisComputer, []string{"flatpak", "dnf"}
			for _, app := range tc.found {
				c.found = append(c.found, foundApp{capturedApp: app})
			}
			rows, changes := c.rows()
			checkRows(t, rows, changes)
			if len(rows) != 1 || scanText(rows[0]) != tc.want {
				t.Errorf("%d found: rows %+v, want one: %s", len(tc.found), rows, tc.want)
			}
		}
	}
}

func TestARowSaysWhatTheSaveHolds(t *testing.T) {
	held := seenWinget("Example.Notes", "2.9", "")
	held.Version = "2.9"
	paint := seenMapped("example-paint", "dnf", "example-paint", "3.1")
	paint.Driver, paint.Refs = "flatpak", map[string]string{"linux": "org.example.Paint"}
	pager := seenMapped("example-pager", "nix", "", "3.0")
	for _, tc := range []struct {
		goos string
		app  capturedApp
		want SavedApp
	}{
		{"windows", held, SavedApp{ID: "example-notes", Version: "2.9", Held: true}},
		{"windows", seenListed("Studio", "19"), SavedApp{ID: "studio", Version: "19"}},
		{"linux", paint, SavedApp{ID: "example-paint", Version: "3.1", Source: "flatpak", Ref: "org.example.Paint"}},
		{"linux", pager, SavedApp{ID: "example-pager", Version: "3.0"}},
		{"linux", seenMapped("example-query", "other", "", ""), SavedApp{ID: "example-query", Source: "nix", Ref: nixRevision + "example-query"}},
	} {
		withCaptureGOOS(t, tc.goos)
		for _, found := range [][]foundApp{nil, {{capturedApp: tc.app}}} {
			c := saveComparison{save: &manifest.Manifest{Captured: "2031-05-04T09:00:00Z"}, saved: []savedApp{asSaved(t, tc.app)}, found: found, computer: thisComputer,
				sources: answered("winget", "uninstall_list", "dnf", "nix", "other")}
			c.save.ComputerID = thisComputer
			rows, changes := c.rows()
			if len(rows) != 1 || rows[0].Saved == nil || *rows[0].Saved != tc.want {
				t.Fatalf("%s: rows %+v", tc.app.ID, rows)
			}
			if (rows[0].Version != "") != (found != nil && tc.app.SeenVersion != "") {
				t.Errorf("%s: only an installed app has a version: %+v", tc.app.ID, rows[0])
			}
			if changes.SavedAt != "2031-05-04T09:00:00Z" || changes.SameComputer == nil || !*changes.SameComputer {
				t.Errorf("changes %+v", changes)
			}
		}
	}
}

// computerState is a computer with some apps, and what a reading of it says.
type computerState struct {
	installed map[int]capturedApp // by the number of the app
	hidden    map[int]bool        // a failed source or another PATH hides them
	sources   captureSources
}

func (s computerState) reading() (apps []capturedApp) {
	for i := range 14 {
		if app, ok := s.installed[i]; ok && !s.hidden[i] {
			if app.Driver == "flatpak" && i%2 == 0 { // the row of the catalogue beside it
				apps = append(apps, seenMapped(app.ID, "flatpak", app.Refs["linux"], app.SeenVersion))
			}
			apps = append(apps, app)
		}
	}
	assignDeterministicCaptureIDs(apps, nil)
	return asDetected(apps)
}

// has says whether app i is there. A package manager that is not installed has no apps.
func (s computerState) has(i int) bool {
	app, ok := s.installed[i]
	return ok && s.sources[app.SeenSource] != discovery.SourceNotAvailable
}

func randomComputer(r *rand.Rand, goos string, from *computerState, moves bool) computerState {
	words := map[string][]string{"windows": {"winget", "chocolatey", "uninstall_list"}, "linux": {"flatpak", "dnf", "nix", "nix_user", "other"}}[goos]
	state := computerState{installed: map[int]capturedApp{}, hidden: map[int]bool{}, sources: captureSources{}}
	for _, source := range words {
		state.sources[source] = discovery.SourceSucceeded
		if !moves && source != "other" && r.IntN(5) == 0 {
			state.sources[source] = []discovery.SourceState{discovery.SourceFailed, discovery.SourceNotAvailable}[r.IntN(2)]
		}
	}
	for i := range 14 {
		if r.IntN(3) == 0 {
			continue
		}
		source := words[i%len(words)]
		if from != nil {
			if was, ok := from.installed[i]; ok {
				source = was.SeenSource
			}
		}
		if moves && r.IntN(4) == 0 {
			source = words[r.IntN(len(words))]
		}
		version, name := []string{"1.9", "1.10", "1.10.0", "r3", "Unknown", ""}[r.IntN(6)], fmt.Sprintf("example-%d", i)
		switch source {
		case "winget":
			state.installed[i] = seenWinget(name, version, name)
		case "chocolatey":
			state.installed[i] = seenChocolatey(name, version, name)
		case "uninstall_list":
			state.installed[i] = seenListed(name, version)
		case "flatpak":
			state.installed[i] = seenFlatpak(name, "org.example.App"+fmt.Sprint(i), version)
		case "other":
			state.installed[i] = seenMapped(name, source, "", "")
			state.hidden[i] = r.IntN(3) == 0
		default:
			state.installed[i] = seenMapped(name, source, name, version)
		}
		if state.sources[source] != discovery.SourceSucceeded {
			state.hidden[i] = true
		}
	}
	return state
}

// For any two readings, each app has exactly one row and the counts add up. An app that was
// there all the time is never gone or new, whatever could not be read. A reading that is
// compared with itself has no change.
func TestAnyTwoReadingsGiveEachAppOneAnswer(t *testing.T) {
	number := func(row ScanApp) string {
		id := row.Ref
		if row.Saved != nil {
			id = row.Saved.ID
		}
		return strings.TrimPrefix(strings.TrimPrefix(strings.TrimSuffix(id, "-flatpak"), "example-"), "org.example.App")
	}
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 1))
		goos, moves := []string{"windows", "linux"}[seed%2], r.IntN(2) == 0
		withCaptureGOOS(t, goos)
		first := randomComputer(r, goos, nil, moves)
		second := randomComputer(r, goos, &first, moves)

		read := first.reading()
		kept := slices.DeleteFunc(slices.Clone(read), func(capturedApp) bool { return seed%5 == 0 && r.IntN(4) == 0 })
		save := &manifest.Manifest{CaptureRecord: captureRecord(CaptureFlags{sources: first.sources}, read, kept, &manifest.Manifest{})}
		var saved []savedApp
		held := map[int]bool{}
		for _, app := range kept {
			var i int
			fmt.Sscanf(app.ID, "example-%d", &i)
			held[i] = true
			s := asSaved(t, app)
			if s.SeenSource == "flatpak" && i%2 == 0 {
				s.mapped = &packagecatalog.Entry{ID: fmt.Sprintf("example-%d", i), Aliases: map[string][]string{"flatpak": {fmt.Sprintf("org.example.App%d", i)}}}
			}
			saved = append(saved, s)
		}
		compare := func(state computerState) ([]ScanApp, map[string]bool) {
			var found []foundApp
			for _, app := range state.reading() {
				found = append(found, foundApp{capturedApp: app})
			}
			rows, changes := saveComparison{save: save, saved: saved, leftOut: leftOutFrom(save), found: found, computer: save.ComputerID, sources: state.sources}.rows()
			checkRows(t, rows, changes)
			named := map[string]bool{}
			for _, row := range rows {
				if named[number(row)] {
					t.Errorf("seed %d: app %s has two rows: %+v", seed, number(row), rows)
				}
				named[number(row)] = true
			}
			for i := range state.installed {
				if !state.hidden[i] && !named[fmt.Sprint(i)] {
					t.Errorf("seed %d: installed app %d has no row", seed, i)
				}
			}
			for _, app := range saved {
				if id := strings.TrimPrefix(strings.TrimSuffix(app.ID, "-flatpak"), "example-"); !named[id] {
					t.Errorf("seed %d: saved app %s has no row", seed, id)
				}
			}
			return rows, named
		}

		again, _ := compare(first)
		for _, row := range again {
			if row.Change != "same" && row.Change != "not_checked" && (row.Change != "left_out" || len(save.LeftOut) == 0) {
				t.Errorf("seed %d: a reading changed against itself: %s", seed, scanText(row))
			}
		}
		rows, _ := compare(second)
		for _, row := range rows {
			var i int
			fmt.Sscan(number(row), &i)
			was, is := first.has(i), second.has(i)
			sameSource := first.installed[i].SeenSource == second.installed[i].SeenSource
			switch row.Change {
			case "new":
				// A program that the save could not see can come from a package manager now.
				if was && (sameSource || !first.hidden[i]) {
					t.Errorf("seed %d: app %d was there, but %s", seed, i, scanText(row))
				}
			case "gone":
				if !was || is && (sameSource || !second.hidden[i]) {
					t.Errorf("seed %d: app %d was there %t and is there %t, but %s", seed, i, was, is, scanText(row))
				}
			case "same", "moved":
				if !was || !is {
					t.Errorf("seed %d: app %d was there %t and is there %t, but %s", seed, i, was, is, scanText(row))
				}
			}
		}
		if t.Failed() {
			t.FailNow()
		}
	}
}

// "Installed by the person" is what Homebrew records for each formula. Another formula can need the
// same one, or not any more, and it is still on the computer.
func TestAFormulaThatIsStillThereIsNotGone(t *testing.T) {
	if answer, helper := os.LookupEnv("ES_BREW_ANSWER"); helper {
		fmt.Print(answer)
		os.Exit(0)
	}
	var answers map[string]string
	put := func(requested, formulae string) {
		answers = map[string]string{"list --installed-on-request --full-name": requested, "list --formula --versions": formulae, "list --cask": "notes\n", "list --cask --full-name": "notes\n", "list --cask --versions": "notes 1.0\n", "--caskroom": "",
			"info --json=v2 --installed --cask": `{"formulae":[],"casks":[]}`}
	}
	const (
		all     = "example-lang 3.12.1\nexample-lib 1.0\nexample-tool 2.0\n"
		withIDE = "example-ide 5.0\n" + all
	)
	withCaptureRealizerAndBrew(&fakeRealizer{currentSet: realizer.Set{}}, func() (driver.Driver, error) {
		b := brew.New()
		b.ExecCommand = func(_ string, args ...string) *exec.Cmd {
			answer, known := answers[strings.Join(args, " ")]
			if !known {
				t.Errorf("unexpected: brew %q", args)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestAFormulaThatIsStillThereIsNotGone$")
			cmd.Env = append(os.Environ(), "ES_BREW_ANSWER="+answer)
			return cmd
		}
		return b, nil
	}, "darwin", func() {
		want := func(what, saved string, rows ...string) {
			t.Helper()
			var got []string
			for _, row := range scan(t, ScanFlags{Manifest: captureOutputPathForTest(saved)}).Apps {
				got = append(got, scanText(row))
			}
			slices.Sort(got)
			if !slices.Equal(got, rows) {
				t.Errorf("%s: rows %q, want %q", what, got, rows)
			}
		}
		put("example-tap/lang/example-lang\nexample-tool\n", all)
		saved, _ := seenCapture(t, CaptureFlags{})
		want("nothing changed", saved, "brew cask:notes same", "brew example-tap/lang/example-lang same", "brew example-tool same")
		put("example-ide\nexample-tool\n", withIDE)
		want("only the new app needs it now", saved, "brew cask:notes same", "brew example-ide new", "brew example-tap/lang/example-lang same", "brew example-tool same")
		put("example-ide\nexample-tool\n", strings.Replace(withIDE, "3.12.1", "3.13.0", 1))
		want("and it has a new version", saved, "brew cask:notes same", "brew example-ide new", "brew example-tap/lang/example-lang moved/newer", "brew example-tool same")
		put("example-ide\nexample-tool\n", "example-ide 5.0\nexample-tool 2.0\n")
		want("removed", saved, "brew cask:notes same", "brew example-ide new", "brew example-tap/lang/example-lang gone", "brew example-tool same")

		put("example-lang\nexample-tool\n", all)
		saved, _ = seenCapture(t, CaptureFlags{Exclude: "example-lang"})
		want("left out", saved, "brew cask:notes same", "brew example-lang left_out", "brew example-tool same")
		put("example-tool\n", all)
		want("left out, and nobody asked for it now", saved, "brew cask:notes same", "brew example-tool same")
	})
}

// A save holds a version only for the two sources that can install one.
func TestHeld(t *testing.T) {
	withCaptureGOOS(t, "windows")
	for name, tc := range map[string]struct {
		app  manifest.App
		want bool
	}{
		"winget":           {manifest.App{Refs: map[string]string{"windows": "Vendor.Tool"}}, true},
		"named winget":     {manifest.App{Driver: "winget", Source: "winget", Refs: map[string]string{"windows": "Vendor.Tool"}}, true},
		"chocolatey":       {manifest.App{Driver: "chocolatey", Refs: map[string]string{"windows": "tool"}}, true},
		"the Store":        {manifest.App{Driver: "winget", Source: "msstore", Refs: map[string]string{"windows": "9NBLGGH4NNS1"}}, false},
		"no package":       {manifest.App{Fingerprint: &manifest.InstallFingerprint{Key: "Tool_is1", Publisher: "Example"}}, false},
		"another computer": {manifest.App{Refs: map[string]string{"linux": "tool"}}, false},
	} {
		for version, readable := range map[string]bool{"1.0": true, "": false, "Unknown": false, "< 1.0": false} {
			tc.app.Version = version
			if got := savedAppOf(tc.app).held(); got != (tc.want && readable) {
				t.Errorf("%s with the version %q: %t", name, version, got)
			}
		}
	}
	for system, sources := range map[string][]string{"linux": {"nix", "flatpak", "dnf", "apt", "pacman", "zypper", "snap"}, "darwin": {"nix", "brew"}} {
		withCaptureGOOS(t, system)
		for _, source := range sources {
			app := manifest.App{Driver: source, Refs: map[string]string{system: "tool"}, Version: "1.0"}
			if savedAppOf(app).held() {
				t.Errorf("%s holds no version on %s", source, system)
			}
		}
	}
}
