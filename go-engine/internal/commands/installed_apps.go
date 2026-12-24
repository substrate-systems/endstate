// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// installedReading is what the package managers and the lists of this computer say
// about its apps. Everything that shows, saves or compares them uses one reading,
// because two could disagree. How each source ended is in CaptureFlags.sources.
type installedReading struct {
	apps     []capturedApp
	warnings []CommandWarning // about the sources
	copies   installedCopies

	// Windows
	storeApps []capturedApp // that --exclude-store-apps keeps out
	runtimes  int           // that the runtime filter took out
	// listed is the whole uninstall list, and ofPackages has the entries of it that
	// belong to a package.
	listed     []arp.Entry
	ofPackages map[int]bool

	// Linux and macOS. backend is the name of the realizer, and empty on Windows.
	backend       string
	realizer      realizer.Realizer
	selection     realizerCaptureSelection
	provenance    []CommandWarning // packages without a portable source
	inventory     map[string][]string
	sections      map[string]map[string]string
	inventoryRead bool
	discovery     *discovery.Result
	dependencies  []driver.InstalledPackage // formulae of Homebrew that no person asked for

	unread []place // apps that are here and that their source could not read
}

// readInstalledApps reads the installed apps and changes nothing. It leaves what the
// settings of Linux need in the private fields of flags.
func readInstalledApps(flags *CaptureFlags, emitter *events.Emitter) (*installedReading, *envelope.Error) {
	flags.sources, flags.failures = captureSources{}, map[string]string{}
	goos := captureGOOSFn()
	// An explicit selection on a realizer host is authoritative. Resolve it
	// before the realizer-first dispatch so --driver brew can skip Nix
	// entirely and unsupported selections cannot silently fall back to Nix.
	if len(flags.Drivers) > 0 && platformBackendsFor(goos).RealizerName() != "" {
		selection, selectionErr := resolveRealizerCaptureSelection(*flags, goos)
		if selectionErr != nil {
			return nil, selectionErr
		}

		var rz realizer.Realizer
		if selection.nix {
			var rerr error
			rz, rerr = newRealizerFn()
			if rerr != nil || rz == nil {
				return nil, envelope.NewError(
					envelope.ErrCaptureFailed,
					fmt.Sprintf("Explicit capture driver nix is unavailable: %v", rerr),
				)
			}
		}
		return readRealizerApps(flags, rz, emitter, selection)
	}

	// Linux discovery is useful without Nix or prior Endstate state. A working
	// realizer remains additive profile evidence and preserves the established
	// profile-only capture behavior while the common reconciliation lane fills in.
	if goos == "linux" {
		var rz realizer.Realizer
		if candidate, rerr := newRealizerFn(); rerr == nil {
			rz = candidate
		}
		return readLinuxApps(flags, rz, emitter)
	}

	// Whole-set realizer, e.g. Nix on darwin. On Windows newRealizerFn returns
	// ErrNoRealizer.
	if rz, rerr := newRealizerFn(); rerr == nil {
		selection, selectionErr := resolveRealizerCaptureSelection(*flags, goos)
		if selectionErr != nil {
			return nil, selectionErr
		}
		return readRealizerApps(flags, rz, emitter, selection)
	}
	return readWindowsApps(flags, emitter)
}

// readWindowsApps reads the selected package managers and the uninstall list.
func readWindowsApps(flags *CaptureFlags, emitter *events.Emitter) (*installedReading, *envelope.Error) {
	emitter.EmitProgress("capture", "inventory")
	enumerated, warnings, enumErr := enumerateCapturePackagesFn(*flags)
	if enumErr != nil {
		return nil, enumErr
	}
	list := readUninstallList()
	inventory := list.Entries

	// Preserve Winget's empty-ledger guard. Other explicitly selected drivers
	// may legitimately enumerate an empty package ledger.
	if !flags.looking && includesCaptureDriver(*flags, "winget") && countCapturePackages(enumerated, "winget") == 0 {
		return nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			"Winget returned no packages after retry. This usually means another winget operation is still running.",
		).WithRemediation("Wait a few seconds and try again. Run 'winget list' in a terminal to verify winget is working.")
	}

	// Convert and filter package records.
	reading := &installedReading{listed: inventory}
	var captured []capturedApp
	reading.ofPackages = make(map[int]bool)
	var named []string
	// Without Winget, nothing says which entries belong to its packages. The first save of a computer
	// has them all the same, because it has no better entry of these apps.
	allRelationshipsKnown := includesCaptureDriver(*flags, "winget") && (!flags.looking && !flags.updates() || flags.sources["winget"] == discovery.SourceSucceeded)
	for _, item := range enumerated {
		pkg := item.Package
		if pkg.Unreadable {
			reading.unread = append(reading.unread, place{item.Driver, pkg.Ref})
			continue
		}
		named = append(named, pkg.InventoryLocalIdentifiers...)
		fingerprint := captureFingerprintMatch(pkg.InventoryLocalIdentifiers, inventory)
		if !pkg.InventoryRelationshipKnown {
			allRelationshipsKnown = false
		}
		var entries []arp.Entry
		if pkg.InventoryRelationshipKnown {
			matches := captureInventoryMatches(pkg.InventoryLocalIdentifiers, inventory)
			if len(matches) == 0 && item.Driver == "chocolatey" {
				matches = entriesNamedAs(pkg.Ref, inventory)
			}
			for _, inventoryIndex := range matches {
				reading.ofPackages[inventoryIndex] = true
				entries = append(entries, inventory[inventoryIndex])
			}
		}
		// Filter runtime packages unless --include-runtimes.
		if item.Driver == "winget" && !flags.IncludeRuntimes && snapshot.IsRuntimePackage(pkg.Ref) {
			reading.runtimes++
			continue
		}

		packageSource := ""
		if item.Driver == "winget" {
			packageSource = packagesource.ResolveWinget(pkg.Ref, pkg.Source)
			if flags.ExcludeStoreApps && packageSource == packagesource.MSStore {
				reading.storeApps = append(reading.storeApps, capturedApp{Refs: map[string]string{"windows": pkg.Ref}, Driver: "winget", Source: packageSource, Fingerprint: fingerprint, SeenSource: packageSource})
				continue
			}
		}
		app := capturedApp{
			ID: wingetIDToManifestID(pkg.Ref),
			Refs: map[string]string{
				"windows": pkg.Ref,
			},
			Name:             pkg.DisplayName,
			Installed:        true,
			InstalledVersion: pkg.Version,
			Backend:          item.Driver,
			entries:          entries,
		}
		if fingerprint != nil {
			app.Fingerprint = fingerprint
		}
		if item.Driver == "winget" && packageSource == packagesource.MSStore {
			app.Driver = "winget"
			app.Source = packagesource.MSStore
		} else if item.Driver != "winget" {
			app.Driver = item.Driver
		}

		if flags.Pin && packageSource != packagesource.MSStore {
			app.Version = pkg.Version
		}
		app.saw(pkg.Version, effectiveCapturedSource(app))
		captured = append(captured, app)
	}
	if list.Err != nil || allRelationshipsKnown {
		flags.answered("uninstall_list", list.Err)
	}
	reading.leaveOutClosed(list.Closed, named)
	if allRelationshipsKnown {
		captured = append(captured, reading.appsOfNoPackage()...)
	} else {
		if flags.Only == "" {
			for _, entry := range inventory {
				reading.copies.listed = append(reading.copies.listed, entry.DisplayName)
			}
		}
		warnings = append(warnings, CommandWarning{Code: "inventory_union_skipped", Message: "Installed-software inventory union skipped because a package-manager row lacks an authoritative ARP binding."})
	}
	captured = collapseSharedInstallRows(captured)
	assignDeterministicCaptureIDs(captured, nil)

	// Best-effort recovery of Microsoft Store display names before anything
	// downstream reads app.Name (item events, appsIncluded, the written
	// manifest). A Store entry whose enumeration evidence was lost arrives
	// labelled with the bare product ID; this fills the human name when winget
	// metadata can supply one and is a no-op otherwise.
	enrichStoreDisplayNames(captured, *flags)
	reading.apps, reading.warnings = captured, warnings
	return reading, nil
}

// readUninstallList reads the uninstall list of Windows, which always has entries.
func readUninstallList() arp.List {
	list := readUninstallListFn()
	if len(list.Entries) == 0 || list.Err != nil {
		list.Err = driver.ErrUpdatesUnreadable
	}
	return list
}

// leaveOutClosed keeps the uninstall entries that could not be opened. One that a package names is
// this package, which its own source has read.
func (r *installedReading) leaveOutClosed(keys, named []string) {
	for _, key := range keys {
		if !slices.ContainsFunc(named, func(id string) bool { return strings.EqualFold(id[strings.LastIndex(id, `\`)+1:], key) }) {
			r.unread = append(r.unread, place{"uninstall_list", key})
		}
	}
}

// appsOfNoPackage gives the entries of the uninstall list that no package has as apps of their own.
func (r *installedReading) appsOfNoPackage() (apps []capturedApp) {
	for i, entry := range r.listed {
		if r.ofPackages[i] || strings.TrimSpace(entry.Key) == "" || strings.TrimSpace(entry.Publisher) == "" {
			continue
		}
		app := capturedApp{
			ID: wingetIDToManifestID(entry.Key), Refs: map[string]string{}, Name: entry.DisplayName, Installed: true, entries: []arp.Entry{entry},
			Fingerprint: &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: entry.DisplayVersion},
		}
		app.saw(entry.DisplayVersion, "uninstall_list")
		apps = append(apps, app)
	}
	return apps
}

// dependenciesOf gives the formulae that only another one needs now, and that a saved app is. They
// are still installed, so such an app is not gone.
func (r *installedReading) dependenciesOf(saved []savedApp) (found []foundApp) {
	rack := func(ref string) string { return strings.ToLower(ref[strings.LastIndex(ref, "/")+1:]) }
	for _, formula := range r.dependencies {
		for _, app := range saved {
			for _, from := range append(cameFrom(app.capturedApp, app.mapped), installPlace(app.capturedApp)) {
				if from.source != "brew" || rack(from.ref) != rack(formula.Ref) {
					continue
				}
				here := capturedApp{ID: app.ID, Refs: map[string]string{captureGOOSFn(): from.ref}, Driver: "brew", Name: formula.DisplayName, Installed: true}
				here.saw(formula.Version, "brew")
				found = append(found, foundApp{capturedApp: here})
			}
		}
	}
	return found
}

// unreadBeside gives the unread apps that neither saved nor the person's choices in earlier name.
func (r *installedReading) unreadBeside(saved []capturedApp, earlier *manifest.Manifest) []place {
	return slices.DeleteFunc(slices.Clone(r.unread), func(p place) bool {
		return slices.ContainsFunc(saved, func(app capturedApp) bool { return p.canBe(app, nil) }) ||
			slices.ContainsFunc(earlier.LeftOut, func(left manifest.LeftOutApp) bool {
				return strings.EqualFold(p.ref, left.Ref) && p.source == left.Source || p.source == "uninstall_list" && strings.EqualFold(p.ref, left.Key)
			})
	})
}

func entryIdentity(entry arp.Entry) string {
	return captureFingerprintIdentity(&manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher})
}

// entriesNamedAs finds the uninstall entries of a Chocolatey package whose record names
// none: the app was there before its package, or it updated itself. A name proves less
// than a record, so it only keeps the app from a second row.
func entriesNamedAs(ref string, inventory []arp.Entry) []int {
	name := func(text string) string { return nameKey(arp.WithoutArchitecture(text)) }
	var matches []int
	for i, entry := range inventory {
		names := []string{entry.DisplayName, arp.WithoutVersionNumber(entry.DisplayName), withoutLetterVersion(entry)}
		if own := name(ref); own != "" && slices.ContainsFunc(names, func(text string) bool { return name(text) == own }) {
			matches = append(matches, i)
		}
	}
	return matches
}

// withoutLetterVersion leaves out a version such as r3, only as a whole word.
func withoutLetterVersion(entry arp.Entry) string {
	words := strings.Fields(entry.DisplayName)
	if _, err := strconv.Atoi(entry.DisplayVersion); err != nil {
		words = slices.DeleteFunc(words, func(word string) bool { return strings.EqualFold(word, entry.DisplayVersion) })
	}
	return strings.Join(words, " ")
}
