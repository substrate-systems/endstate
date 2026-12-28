// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

const notesApp = "org.example.Notes"

// flatpaks are the apps that Flatpak lists on a Linux computer of a test.
func flatpaks(t *testing.T, apps ...driver.InstalledPackage) {
	t.Helper()
	newFlatpakDriverFn = func() (driver.Driver, error) { return &fakeBrewEnumerator{apps: apps}, nil }
}

func row(t *testing.T, answer scanned, name string) string {
	t.Helper()
	for _, text := range answer.rows() {
		if strings.Contains(text, name) {
			return text
		}
	}
	return ""
}

func unreadWarnings(answer *CaptureResult) (texts []string) {
	for _, w := range answer.Warnings {
		if w.Code == "capture_app_unreadable" {
			texts = append(texts, w.Driver+" "+w.Ref)
		}
	}
	return texts
}

func unreadIn(save *manifest.Manifest) (texts []string) {
	for _, app := range save.UnreadApps {
		texts = append(texts, app.Source+" "+app.Ref)
	}
	return texts
}

// An app that its package manager leaves out with success is on the computer all the same.
func TestAFlatpakThatCannotBeReadIsNotGone(t *testing.T) {
	recordLinux(t)
	whole := driver.InstalledPackage{Ref: notesApp, DisplayName: "Notes", Version: "3"}
	damaged := driver.InstalledPackage{Ref: notesApp, DisplayName: notesApp, Unreadable: true}
	flatpaks(t, whole)
	_, first := linuxSeenCapture(t, CaptureFlags{})

	flatpaks(t, damaged)
	if got := row(t, scan(t, ScanFlags{Manifest: first.OutputPath}), notesApp); got != "flatpak "+notesApp+" not_checked/source_failed" {
		t.Errorf("with the app in the save the scan says %q", got)
	}
	_, updated := linuxSeenCapture(t, CaptureFlags{Update: true, Manifest: first.OutputPath})
	if save := savedFile(t, updated); !slices.ContainsFunc(save.Apps, func(app manifest.App) bool { return app.Refs["linux"] == notesApp && app.SeenVersion == "3" }) || save.UnreadApps != nil {
		t.Errorf("the update keeps %+v, unread %v", save.Apps, save.UnreadApps)
	}
	if got := unreadWarnings(updated); got != nil {
		t.Errorf("the update warns of %q, and it has the app", got)
	}

	_, second := linuxSeenCapture(t, CaptureFlags{})
	if got := unreadWarnings(second); !slices.Equal(got, []string{"flatpak " + notesApp}) {
		t.Errorf("a new save warns of %q", got)
	}
	save := savedFile(t, second)
	if got := unreadIn(save); !slices.Equal(got, []string{"flatpak " + notesApp}) || !save.AdditiveOnly {
		t.Errorf("a new save has the unread apps %q, additiveOnly %t", got, save.AdditiveOnly)
	}
	_, only := linuxSeenCapture(t, CaptureFlags{Only: "editor"})
	if got := unreadWarnings(only); got != nil {
		t.Errorf("a save of another app warns of %q", got)
	}
	flatpaks(t, whole)
	if got := row(t, scan(t, ScanFlags{Manifest: second.OutputPath}), notesApp); got != "flatpak "+notesApp+" not_checked/source_failed" {
		t.Errorf("an app that the save could not read is %q", got)
	}
	_, shared := linuxSeenCapture(t, CaptureFlags{Only: "editor", Share: true})
	if save := savedFile(t, shared); save.UnreadApps != nil {
		t.Errorf("a file for others has %v", save.UnreadApps)
	}
}

// Windows does not open the entry of one program. The rest of the list is a complete answer.
func TestAClosedUninstallEntryPutsOnlyItsAppInDoubt(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		first := saveOf(t)
		all := readARPInventoryFn()
		readARPInventoryFn = func() []arp.Entry { return all[:1] }
		closedUninstallKeys = []string{"studio_IS1", "Player_is1", "Other"}
		answer := scan(t, ScanFlags{Manifest: first})
		if got := row(t, answer, "Studio"); got != "uninstall_list Studio_is1 not_checked/source_failed" {
			t.Errorf("its app is %q", got)
		}
		if got := answer.status("uninstall_list"); got != "succeeded" {
			t.Errorf("the list is %s", got)
		}
		_, second := seenCapture(t, CaptureFlags{Update: true, Manifest: first})
		if got := unreadWarnings(second); !slices.Equal(got, []string{"uninstall_list Other"}) {
			t.Errorf("the update warns of %q", got)
		}
		closedUninstallKeys = nil
		if got := row(t, scan(t, ScanFlags{Manifest: first}), "Studio"); got != "uninstall_list Studio_is1 gone" {
			t.Errorf("with every entry read, its app is %q", got)
		}
	})
}

// The entry of a package that Windows closes stays as it is in the save, because nobody said that it
// left. One that is certainly gone keeps its key, which still names the app, and loses its version.
func TestAnUpdateKeepsAClosedUninstallEntry(t *testing.T) {
	recordWindows(t, nil)
	enumerate := enumerateWingetSourceFn
	enumerateWingetSourceFn = func(reader snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
		packages, err := enumerate(reader, source)
		if source == "winget" { // it names the entry, also when Windows does not open it
			packages[0].InventoryLocalIdentifiers = []string{"player", `arp\machine\x64\player_is1`}
		}
		return packages, err
	}
	emptyCatalog(func() {
		first := saveOf(t)
		all := readARPInventoryFn()
		readARPInventoryFn = func() []arp.Entry { return all[1:] }
		for _, tc := range []struct {
			closed []string
			want   bool
		}{{[]string{"Player_is1"}, true}, {nil, false}} {
			closedUninstallKeys = tc.closed
			_, answer := seenCapture(t, CaptureFlags{Update: true, Manifest: first})
			save := savedFile(t, answer)
			at := slices.IndexFunc(save.Apps, func(app manifest.App) bool { return app.Refs["windows"] == "Vendor.Player" })
			entry := save.Apps[at].Fingerprint
			if entry == nil {
				t.Fatalf("closed %q: the save lost the key", tc.closed)
			}
			if got := entry.Version != ""; got != tc.want {
				t.Errorf("closed %q: the save has the version of the entry %t, want %t", tc.closed, got, tc.want)
			}
		}
	})
}

// A damaged package of Chocolatey can still have its uninstall entry.
func TestADamagedPackageWithItsEntryHasNotMoved(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		studio := driver.InstalledPackage{Ref: "studio", DisplayName: "Studio", Version: "7.2", InventoryRelationshipKnown: true, InventoryLocalIdentifiers: []string{"studio"}}
		readARPInventoryFn = func() []arp.Entry {
			return []arp.Entry{{Key: "Studio_is1", LocalIdentifier: "studio", DisplayName: "Studio", Publisher: "Example", DisplayVersion: "7.2"}}
		}
		resolve := resolveCaptureEnumeratorFn
		chocolateyHas := func(pkg driver.InstalledPackage) {
			resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
				if name == "chocolatey" {
					return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "chocolatey", DisplayName: "chocolatey", Version: "2", InventoryRelationshipKnown: true}, pkg}}, nil
				}
				return resolve(name, events)
			}
		}
		chocolateyHas(studio)
		first := saveOf(t)
		chocolateyHas(driver.InstalledPackage{Ref: "studio", DisplayName: "studio", Unreadable: true})
		if got := row(t, scan(t, ScanFlags{Manifest: first}), "Studio"); got != "uninstall_list Studio_is1 not_checked/source_failed" {
			t.Errorf("a damaged package is %q", got)
		}
		_, updated := seenCapture(t, CaptureFlags{Update: true, Manifest: first})
		if save := savedFile(t, updated); !slices.ContainsFunc(save.Apps, func(app manifest.App) bool { return app.Refs["windows"] == "studio" && app.SeenSource == "chocolatey" }) {
			t.Errorf("the update has %+v", save.Apps)
		}

		_, second := seenCapture(t, CaptureFlags{}) // it has the entry alone
		chocolateyHas(studio)
		if got := row(t, scan(t, ScanFlags{Manifest: second.OutputPath}), "studio"); got != "chocolatey studio not_checked/source_failed" {
			t.Errorf("a package that was damaged at the save is %q", got)
		}
	})
}

// Without Chocolatey, an update cannot tell whether a new entry is a program or one of its packages.
func TestAnEntryThatAnUpdateDoesNotAddIsNotNew(t *testing.T) {
	failed := map[string]error{}
	recordWindows(t, failed)
	emptyCatalog(func() {
		first := saveOf(t)
		all := readARPInventoryFn()
		readARPInventoryFn = func() []arp.Entry {
			return append(all, arp.Entry{Key: "Timer", DisplayName: "Timer", Publisher: "Example", DisplayVersion: "1"})
		}
		failed["chocolatey"] = errors.New("no answer")
		_, second := seenCapture(t, CaptureFlags{Update: true, Manifest: first})
		if got := unreadIn(savedFile(t, second)); !slices.Equal(got, []string{"uninstall_list Timer"}) || unreadWarnings(second) != nil {
			t.Errorf("the save names %q as unread, with the warnings %q", got, unreadWarnings(second))
		}
		delete(failed, "chocolatey")
		if got := row(t, scan(t, ScanFlags{Manifest: second.OutputPath}), "Timer"); got != "uninstall_list Timer not_checked/source_failed" {
			t.Errorf("the program is %q", got)
		}
		_, third := seenCapture(t, CaptureFlags{Update: true, Manifest: second.OutputPath})
		if got := row(t, scan(t, ScanFlags{Manifest: third.OutputPath}), "Timer"); got != "uninstall_list Timer same" {
			t.Errorf("after the next update it is %q", got)
		}
	})
}

// Only a source that could have an app matters for it.
func TestASourceThatCannotHaveTheAppDoesNotMatter(t *testing.T) {
	broken := errors.New("no answer")
	t.Run("windows without Winget", func(t *testing.T) {
		recordWindows(t, nil)
		emptyCatalog(func() {
			first := saveOf(t)
			enumerateWingetSourceFn = func(snapshot.Reader, string) ([]driver.InstalledPackage, error) { return nil, exec.ErrNotFound }
			resolve := resolveCaptureEnumeratorFn
			resolveCaptureEnumeratorFn = func(name string, events bool) (driver.InstalledEnumerator, error) {
				if name == "chocolatey" {
					return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "chocolatey", DisplayName: "chocolatey", Version: "2", InventoryRelationshipKnown: true}}}, nil
				}
				return resolve(name, events)
			}
			answer := scan(t, ScanFlags{Manifest: first})
			if got := row(t, answer, "ripgrep"); got != "chocolatey ripgrep gone" {
				t.Errorf("a package that left Chocolatey is %q", got)
			}
			if got := row(t, answer, "Vendor.Mixer"); got != "winget Vendor.Mixer not_checked/source_failed" {
				t.Errorf("an app of Winget is %q", got)
			}
			if got := answer.status("winget"); got != "not_available" {
				t.Errorf("Winget is %s", got)
			}
		})
	})
	t.Run("the uninstall list is a second witness", func(t *testing.T) {
		failed := map[string]error{}
		recordWindows(t, failed)
		emptyCatalog(func() {
			first := saveOf(t)
			failed["msstore"] = broken
			all := readARPInventoryFn()
			readARPInventoryFn = func() []arp.Entry {
				return []arp.Entry{all[0], {Key: "Timer", DisplayName: "Timer", Publisher: "Example", DisplayVersion: "1"}}
			}
			if got := row(t, scan(t, ScanFlags{Manifest: first}), "Studio"); got != "uninstall_list Studio_is1 gone" {
				t.Errorf("a program without its entry is %q", got)
			}
			uninstallListErrorFn = func() error { return broken }
			if got := row(t, scan(t, ScanFlags{Manifest: first}), "Studio"); got != "uninstall_list Studio_is1 not_checked/source_failed" {
				t.Errorf("with a part of the list it is %q", got)
			}
			uninstallListErrorFn = func() error { return nil }

			_, second := seenCapture(t, CaptureFlags{}) // without the Store
			delete(failed, "msstore")
			readARPInventoryFn = func() []arp.Entry {
				return append(all, arp.Entry{Key: "Timer", DisplayName: "Timer", Publisher: "Example", DisplayVersion: "1"})
			}
			if got := row(t, scan(t, ScanFlags{Manifest: second.OutputPath}), "Studio"); got != "uninstall_list Studio_is1 new" {
				t.Errorf("a program with a new entry is %q", got)
			}
			if got := row(t, scan(t, ScanFlags{Manifest: second.OutputPath}), "9NBLGGH4NNS1"); got != "msstore 9NBLGGH4NNS1 not_checked/source_failed" {
				t.Errorf("an app of the source that failed is %q", got)
			}
		})
	})
	t.Run("linux", func(t *testing.T) {
		recordLinux(t)
		snap := discovery.SourceStatus{ID: discoveryID("snap"), State: discovery.SourceSucceeded}
		withDiscovery(t, func(result *discovery.Result) error {
			result.Sources = append(result.Sources, snap)
			return nil
		})
		whole := driver.InstalledPackage{Ref: notesApp, DisplayName: "Notes", Version: "3"}
		other := driver.InstalledPackage{Ref: "org.example.Other", DisplayName: "Other", Version: "1"}
		flatpaks(t, whole)
		_, first := linuxSeenCapture(t, CaptureFlags{})
		snap.State = discovery.SourceFailed
		flatpaks(t, other)
		answer := scan(t, ScanFlags{Manifest: first.OutputPath})
		if got := row(t, answer, notesApp); got != "flatpak "+notesApp+" gone" {
			t.Errorf("an app that no other source knows is %q", got)
		}
		_, second := linuxSeenCapture(t, CaptureFlags{}) // without the snaps
		flatpaks(t, whole, other)
		if got := row(t, scan(t, ScanFlags{Manifest: second.OutputPath}), notesApp); got != "flatpak "+notesApp+" new" {
			t.Errorf("a new app that no other source knows is %q", got)
		}
	})
}

// The package catalogue says which source can have an app under another name.
func TestASourceThatTheCatalogueNamesMatters(t *testing.T) {
	withCaptureGOOS(t, "linux")
	ripgrep := &packagecatalog.Entry{ID: "ripgrep", Aliases: map[string][]string{distro.APT.AliasSource(): {"ripgrep"}, "flatpak": {"org.example.Search"}}}
	mapped := capturedApp{ID: "ripgrep", SeenSource: "flatpak", Driver: "flatpak", Refs: map[string]string{"linux": "org.example.Search"}}
	for source, want := range map[string]bool{"flatpak": true, "apt": true, "snap": false, "nix": true, "nix_user": true, "other": true} {
		if got := (saveComparison{}).canHave(source, mapped, ripgrep); got != want {
			t.Errorf("%s can have an app of the catalogue: %t, want %t", source, got, want)
		}
		if got, want := (saveComparison{}).canHave(source, mapped, nil), source == "flatpak"; got != want {
			t.Errorf("%s can have an app that only Flatpak knows: %t, want %t", source, got, want)
		}
		if !(saveComparison{noCatalog: true}).canHave(source, mapped, nil) {
			t.Errorf("without the catalogue, %s cannot have an app", source)
		}
	}
	// The save has the app from Nix, and it is a damaged Flatpak now.
	fromNix := capturedApp{ID: "ripgrep", SeenSource: "nix", Refs: map[string]string{"linux": seenPin + "ripgrep"}}
	damaged := place{"flatpak", "Org.example.Search"}
	if !damaged.canBe(fromNix, ripgrep) || damaged.canBe(fromNix, nil) {
		t.Error("only the catalogue says that a damaged Flatpak can be an app of another source")
	}
}

func TestAnUnreadAppThatTheSaveKnowsHasNoWarning(t *testing.T) {
	recordWindows(t, nil)
	emptyCatalog(func() {
		enumerate := enumerateWingetSourceFn
		enumerateWingetSourceFn = func(reader snapshot.Reader, source string) ([]driver.InstalledPackage, error) {
			packages, err := enumerate(reader, source)
			if len(packages) > 0 {
				packages[0].InventoryLocalIdentifiers = []string{`ARP\Machine\X64\Owned`}
			}
			return packages, err
		}
		closedUninstallKeys = []string{"Owned", "Alone"}
		if _, answer := seenCapture(t, CaptureFlags{}); !slices.Equal(unreadWarnings(answer), []string{"uninstall_list Alone"}) {
			t.Errorf("the warnings name %q, and Winget knows the app of one entry", unreadWarnings(answer))
		}
	})

	reading := installedReading{unread: []place{{"flatpak", notesApp}, {"uninstall_list", "Tool"}, {"chocolatey", "other"}}}
	earlier := new(manifest.Manifest)
	earlier.LeftOut = []manifest.LeftOutApp{{Source: "flatpak", Ref: notesApp}, {Source: "winget", Ref: "Example.Tool", Key: "tool"}, {Source: "winget", Ref: "other"}}
	if got := reading.unreadBeside(nil, earlier); !slices.Equal(got, []place{{"chocolatey", "other"}}) {
		t.Errorf("beside the choices of the person, %v could not be read", got)
	}
}
