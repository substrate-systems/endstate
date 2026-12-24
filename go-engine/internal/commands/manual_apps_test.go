// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// studioCatalog has a module of an app that no package manager knows, and modules that
// must not give a row. programs is the folder of its program and its settings.
func studioCatalog(programs string) map[string]*modules.Module {
	saves := &modules.CaptureDef{Files: []modules.CaptureFile{{Source: "settings.xml", Dest: "settings.xml"}}}
	matches := modules.MatchCriteria{
		UninstallDisplayName: []string{"^Example Studio"},
		PathExists:           []string{filepath.Join(programs, "settings.xml"), filepath.Join(programs, "Studio.exe")},
	}
	module := func(id, name string, change func(*modules.Module)) *modules.Module {
		m := &modules.Module{ID: id, DisplayName: name, Tier: modules.AppsTier, Matches: matches, Capture: saves}
		if change != nil {
			change(m)
		}
		return m
	}
	catalog := map[string]*modules.Module{
		"apps.example-studio": module("apps.example-studio", "Example Studio", nil),
		"apps.packaged": module("apps.packaged", "Packaged", func(m *modules.Module) {
			m.Matches.Winget = []string{"Example.Packaged"}
		}),
		"apps.no-settings": module("apps.no-settings", "Nothing to save", func(m *modules.Module) { m.Capture = nil }),
		"system.studio":    module("system.studio", "Another tier", func(m *modules.Module) { m.Tier = "system" }),
	}
	return catalog
}

type windowsComputer struct {
	listed    []arp.Entry
	packages  []driver.InstalledPackage // of Chocolatey
	files     []string
	noReading bool // the uninstall list gives nothing
}

func studioEntry(key, name, version string) arp.Entry {
	return arp.Entry{LocalIdentifier: `ARP\Machine\X64\` + key, Key: key, DisplayName: name, DisplayVersion: version, Publisher: "Example Software"}
}

// readStudio reads computer as every command does, and adds the apps of the modules.
func readStudio(t *testing.T, computer windowsComputer) ([]foundApp, *installedReading, captureSources, []manualModule) {
	t.Helper()
	withCaptureGOOS(t, "windows")
	folder := t.TempDir()
	for _, file := range computer.files {
		// A program that somebody starts leaves a trace.
		if err := os.WriteFile(filepath.Join(folder, file), []byte("#!/bin/sh\ntouch '"+filepath.Join(folder, "started")+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
		"winget":     {packages: []driver.InstalledPackage{{Ref: "Example.Player", DisplayName: "Player", Version: "3.0", Source: "winget", InventoryRelationshipKnown: true}}},
		"chocolatey": {packages: append([]driver.InstalledPackage{{Ref: "chocolatey", DisplayName: "Chocolatey", Version: "2.4", InventoryRelationshipKnown: true}}, computer.packages...)},
	}, nil)
	original := readARPInventoryFn
	readARPInventoryFn = func() []arp.Entry {
		return append(slices.Clone(computer.listed), studioEntry("Other", "Other App", "1.0"))
	}
	if computer.noReading {
		readARPInventoryFn = func() []arp.Entry { return nil }
	}
	t.Cleanup(func() { readARPInventoryFn = original })

	flags := CaptureFlags{}
	reading, readErr := readInstalledApps(&flags, events.NewEmitter("test", false))
	if readErr != nil {
		t.Fatalf("the apps could not be read: %+v", readErr)
	}
	before, _ := json.Marshal(reading.apps)
	known := manualModules(studioCatalog(folder))
	found := reading.withManualApps(known)
	if after, _ := json.Marshal(reading.apps); string(after) != string(before) {
		t.Errorf("the apps for a save changed:\n%s\n%s", before, after)
	}
	if _, err := os.Stat(filepath.Join(folder, "started")); err == nil {
		t.Error("a program was started")
	}
	return found, reading, flags.sources, known
}

func manualRows(found []foundApp) []string {
	rows := []string{}
	for _, app := range found {
		if row := scanRow(app); row.Group != "" {
			rows = append(rows, strings.TrimSpace(strings.Join([]string{row.Group, row.Source, row.Ref, row.Name, row.Version}, "|")))
		}
	}
	return rows
}

func TestAppsThatOnlyAModuleKnows(t *testing.T) {
	const program, settings = "Studio.exe", "settings.xml"
	owned := func(ref string, entries ...string) driver.InstalledPackage {
		return driver.InstalledPackage{Ref: ref, DisplayName: ref, Version: "20.0", InventoryRelationshipKnown: true, InventoryLocalIdentifiers: entries}
	}
	for _, tc := range []struct {
		name     string
		computer windowsComputer
		want     []string
		others   int // apps without a group
	}{
		{name: "an uninstall entry", computer: windowsComputer{listed: []arp.Entry{studioEntry("{20}", "Example Studio", "20.0")}, files: []string{program, settings}},
			want: []string{"manual|uninstall_list|{20}|Example Studio|20.0"}, others: 3},
		{name: "a program without an entry", computer: windowsComputer{files: []string{program}}, want: []string{"manual|other|apps.example-studio|Example Studio|"}, others: 3},
		{name: "a settings file alone", computer: windowsComputer{files: []string{settings}}, want: []string{}, others: 3},
		{name: "two entries", computer: windowsComputer{listed: []arp.Entry{studioEntry("{panel}", "Example Studio Panels", "2.0"), studioEntry("{20}", "Example Studio", "20.0")}},
			want: []string{"manual|uninstall_list|{20}|Example Studio|20.0"}, others: 4},
		{name: "a package manager knows it", computer: windowsComputer{listed: []arp.Entry{studioEntry("{20}", "Example Studio", "20.0")}, files: []string{program},
			packages: []driver.InstalledPackage{owned("studio-setup", `ARP\Machine\X64\{20}`)}}, want: []string{}, others: 4},
		{name: "nobody knows whose entry it is", computer: windowsComputer{listed: []arp.Entry{studioEntry("{20}", "Example Studio", "20.0")}, files: []string{program},
			packages: []driver.InstalledPackage{{Ref: "tool", Version: "1.0"}}}, want: []string{"manual|other|apps.example-studio|Example Studio|"}, others: 3},
		{name: "a package with its name, without its entry", computer: windowsComputer{files: []string{program},
			packages: []driver.InstalledPackage{{Ref: "studio", DisplayName: "Example Studio", Version: "20.0"}}}, want: []string{}, others: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found, _, _, _ := readStudio(t, tc.computer)
			if got := manualRows(found); !slices.Equal(got, tc.want) {
				t.Errorf("the apps that are updated by hand are %q, want %q", got, tc.want)
			}
			if got := len(found) - len(tc.want); got != tc.others {
				t.Errorf("%d other apps, want %d", got, tc.others)
			}
		})
	}
	if withCaptureGOOS(t, "linux"); len(manualModules(studioCatalog(t.TempDir()))) != 0 {
		t.Error("only Windows has such modules")
	}
}

func TestCompareAppsThatOnlyAModuleKnows(t *testing.T) {
	studio := func(key, version string) windowsComputer {
		return windowsComputer{listed: []arp.Entry{studioEntry(key, "Example Studio", version)}, files: []string{"Studio.exe", "settings.xml"}}
	}
	panels := studioEntry("{panel}", "Example Studio Panels", "2.0")
	nothing, program := windowsComputer{}, windowsComputer{files: []string{"Studio.exe"}}
	unknown := []driver.InstalledPackage{{Ref: "tool", Version: "1.0"}}
	both := studio("{20}", "20.0")
	both.listed = append(both.listed, panels)

	for _, tc := range []struct {
		name          string
		before, after windowsComputer
		settings      bool // the save holds the settings of the module
		want          []string
	}{
		{name: "nothing changed", before: studio("{20}", "20.0"), after: studio("{20}", "20.0"), settings: true, want: []string{"uninstall_list {20} same"}},
		{name: "a new major version", before: studio("{20}", "20.3"), after: studio("{21}", "21.0"), settings: true, want: []string{"uninstall_list {21} moved/newer"}},
		{name: "a new major version of the app with two entries", before: both, after: windowsComputer{listed: []arp.Entry{panels, studioEntry("{21}", "Example Studio", "21.0")}},
			settings: true, want: []string{"uninstall_list {21} moved/newer", "uninstall_list {panel} same"}},
		{name: "installed after the save", before: nothing, after: studio("{20}", "20.0"), want: []string{"uninstall_list {20} new"}},
		{name: "only its settings were in the save", before: nothing, after: studio("{20}", "20.0"), settings: true, want: []string{"uninstall_list {20} not_checked/no_version"}},
		{name: "a second one beside it", before: studio("{20}", "20.0"), settings: true,
			after: windowsComputer{listed: []arp.Entry{studioEntry("{21}", "Example Studio", "21.0"), studioEntry("{20}", "Example Studio", "20.0")}},
			want:  []string{"uninstall_list {20} same", "uninstall_list {21} new"}},
		{name: "a program without an entry", before: nothing, after: program, want: []string{"other apps.example-studio not_checked/no_version"}},
		{name: "a program without an entry is not gone", before: program, after: nothing, settings: true, want: []string{}},
		{name: "removed", before: studio("{20}", "20.0"), after: windowsComputer{files: []string{"settings.xml"}}, settings: true, want: []string{"uninstall_list {20} gone"}},
		{name: "its entry is gone and the program is there", before: studio("{20}", "20.0"), after: program, settings: true, want: []string{"other apps.example-studio not_checked/no_version"}},
		{name: "no list now", before: studio("{20}", "20.0"), after: windowsComputer{noReading: true}, settings: true, want: []string{"uninstall_list {20} not_checked/source_failed"}},
		{name: "no list now, and the program is there", before: studio("{20}", "20.0"), after: windowsComputer{noReading: true, files: []string{"Studio.exe"}}, settings: true,
			want: []string{"other apps.example-studio not_checked/source_failed"}},
		{name: "a list that was skipped now", before: studio("{20}", "20.0"), after: windowsComputer{packages: unknown}, settings: true, want: []string{"uninstall_list {20} gone"}},
		{name: "a list that was skipped at the save", before: windowsComputer{packages: unknown}, after: studio("{20}", "20.0"), want: []string{"uninstall_list {20} not_checked/source_failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, reading, read, _ := readStudio(t, tc.before)
			save := &manifest.Manifest{CaptureOS: "windows", Captured: "2031-05-04T09:00:00Z"}
			save.ComputerID = thisComputer
			for source, state := range read {
				if state == "succeeded" {
					save.ReadSources = append(save.ReadSources, source)
				}
			}
			var saved []savedApp
			for _, app := range reading.apps {
				saved = append(saved, asSaved(t, app))
			}

			found, reading, sources, known := readStudio(t, tc.after)
			settings := map[string]bool{"apps.example-studio": tc.settings}
			rows, changes := saveComparison{save: save, saved: saved, found: found, computer: thisComputer, sources: sources, listed: reading.listed, modules: known, settings: settings}.rows()
			checkRows(t, rows, changes)
			got := []string{}
			for _, row := range rows {
				if row.Group == "manual" || strings.Contains(row.Ref, "{") {
					got = append(got, scanText(row))
				}
			}
			if slices.Sort(got); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("rows\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// The person updates these apps by hand, so a look for updates does not know them.
func TestUpdatesNamesNoAppOfAModule(t *testing.T) {
	original := readARPInventoryFn
	readARPInventoryFn = func() []arp.Entry { return []arp.Entry{studioEntry("{20}", "Example Studio", "20.0")} }
	t.Cleanup(func() { readARPInventoryFn = original })
	result := runUpdates(t, "windows", distro.Manager(""), map[string]fakeLister{
		"winget":     lists(driver.UpdateList{Updates: []driver.Update{{Ref: "Example.Player", Version: "3.0", Available: "3.1"}}}),
		"chocolatey": lists(driver.UpdateList{}),
	})
	text, _ := json.Marshal(result)
	if result.Count != 1 || len(result.NotChecked) != 0 || strings.Contains(string(text), "Studio") || strings.Contains(string(text), "uninstall_list") {
		t.Errorf("the answer names an app that nobody can update: %s", text)
	}
}
