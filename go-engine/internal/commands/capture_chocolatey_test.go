// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"sort"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

// An app from Chocolatey does not hide the apps with their own installer, and no app
// is in the save twice.
func TestASaveWithChocolateyHasTheUninstallList(t *testing.T) {
	entry := func(key, name, version string) arp.Entry {
		return arp.Entry{LocalIdentifier: `ARP\Machine\X64\` + key, Key: key, DisplayName: name, DisplayVersion: version, Publisher: "Example"}
	}
	byHand := entry("Studio_is1", "Studio Suite", "4.1")
	choco := func(ref string, known bool, entries ...string) driver.InstalledPackage {
		return driver.InstalledPackage{Ref: ref, DisplayName: ref, Version: "1.2.0", InventoryRelationshipKnown: known, InventoryLocalIdentifiers: entries}
	}
	for _, c := range []struct {
		name        string
		packages    []driver.InstalledPackage
		listed      []arp.Entry
		drivers     []string
		want        []string // source and reference of each app
		skipped     bool     // the uninstall list
		fingerprint bool     // on the first package of Chocolatey
	}{
		{name: "a package with its entry", packages: []driver.InstalledPackage{choco("notes", true, `ARP\Machine\X64\{A}`)},
			listed: []arp.Entry{entry("{A}", "Example Notes 1.2", "1.2"), byHand},
			want:   []string{"chocolatey notes", "uninstall_list Studio_is1"}, fingerprint: true},
		{name: "a tool without one", packages: []driver.InstalledPackage{choco("tool", true)}, listed: []arp.Entry{byHand},
			want: []string{"chocolatey tool", "uninstall_list Studio_is1"}},
		{name: "an app that was there before its package", packages: []driver.InstalledPackage{choco("example-notes", true)},
			listed: []arp.Entry{entry("{A}", "Example Notes", "1.2"), byHand},
			want:   []string{"chocolatey example-notes", "uninstall_list Studio_is1"}},
		{name: "an app that updated itself", packages: []driver.InstalledPackage{choco("examplenotes", true)},
			listed: []arp.Entry{entry("{A}", "Example Notes version 1.4.2 (64-bit)", "1.4.2"), entry("{B}", "Example Notes 1.4 x86", "1.4"), byHand},
			want:   []string{"chocolatey examplenotes", "uninstall_list Studio_is1"}},
		{name: "an update that replaced the entry", packages: []driver.InstalledPackage{choco("notes", true, `ARP\Machine\X64\{old}`)},
			listed: []arp.Entry{entry("{new}", "Notes", "1.4"), byHand},
			want:   []string{"chocolatey notes", "uninstall_list Studio_is1"}},
		{name: "the record names another entry than the name", packages: []driver.InstalledPackage{choco("notes", true, `ARP\Machine\X64\{A}`)},
			listed: []arp.Entry{entry("{A}", "Example Notes", "1.2"), entry("{B}", "Notes", "7.0")},
			want:   []string{"chocolatey notes", "uninstall_list {B}"}, fingerprint: true},
		{name: "names that only begin alike", packages: []driver.InstalledPackage{choco("example", true)},
			listed: []arp.Entry{entry("{A}", "Example Studio", "1.2"), entry("{B}", "Example 2", "2.0"), entry("{C}", "Example++", "3.0")},
			want:   []string{"chocolatey example", "uninstall_list {A}", "uninstall_list {B}", "uninstall_list {C}"}},
		{name: "a version with a letter", packages: []driver.InstalledPackage{choco("example", true)},
			listed: []arp.Entry{entry("{A}", "Example r3", "r3"), entry("{B}", "Example 1", "1.2b"), entry("{C}", "Example 7", "7")},
			want:   []string{"chocolatey example", "uninstall_list {B}", "uninstall_list {C}"}},
		{name: "a number that is part of the name", packages: []driver.InstalledPackage{choco("base9.6", true), choco("7zip", true)},
			listed: []arp.Entry{entry("{A}", "Base 13.1 (x64)", "13.1"), entry("{B}", "Base 9.6 (x64)", "9.6"), entry("{C}", "7-Zip 24.08 (x64)", "24.08")},
			want:   []string{"chocolatey 7zip", "chocolatey base9.6", "uninstall_list {A}"}},
		{name: "a package without a readable record", packages: []driver.InstalledPackage{choco("tool", true), choco("notes", false)}, listed: []arp.Entry{byHand},
			want: []string{"chocolatey notes", "chocolatey tool"}, skipped: true},
		// Winget was not asked, so nobody says which entries are of its packages.
		{name: "Chocolatey alone", drivers: []string{"chocolatey"}, packages: []driver.InstalledPackage{choco("tool", true)}, listed: []arp.Entry{byHand},
			want: []string{"chocolatey tool"}, skipped: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
				"winget":     {packages: []driver.InstalledPackage{{Ref: "Vendor.Player", DisplayName: "Player", Version: "3.0", Source: "winget", InventoryRelationshipKnown: true}}},
				"chocolatey": {packages: c.packages},
			}, nil)
			original := readARPInventoryFn
			readARPInventoryFn = func() []arp.Entry { return c.listed }
			t.Cleanup(func() { readARPInventoryFn = original })

			out, result := seenCapture(t, CaptureFlags{Drivers: c.drivers})
			got := []string{}
			for _, app := range readManifestApps(t, out) {
				fingerprint, bound := app["fingerprint"].(map[string]any)
				switch app["seenSource"] {
				case "chocolatey":
					ref := app["refs"].(map[string]any)["windows"].(string)
					got = append(got, "chocolatey "+ref)
					if bound != (c.fingerprint && ref == c.packages[0].Ref) {
						t.Errorf("%s has the fingerprint %+v", ref, fingerprint)
					}
				case "uninstall_list":
					got = append(got, "uninstall_list "+fingerprint["key"].(string))
				}
			}
			sort.Strings(got)
			sort.Strings(c.want)
			if !slices.Equal(got, c.want) {
				t.Errorf("the save has %q, want %q", got, c.want)
			}
			warned := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return w.Code == "inventory_union_skipped" })
			_, sources, _ := savedRecord(t, out)
			if read := slices.Contains(sources, "uninstall_list"); warned != c.skipped || read == c.skipped {
				t.Errorf("warned %v and read %v, want skipped %v", warned, read, c.skipped)
			}
		})
	}
}
