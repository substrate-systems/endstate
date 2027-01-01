// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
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
	// noChocolatey says that Chocolatey is here and did not give its list.
	noChocolatey bool

	// Linux and macOS. backend is the name of the realizer, and empty on Windows.
	backend       string
	realizer      realizer.Realizer
	selection     realizerCaptureSelection
	inventory     map[string][]string
	sections      map[string]map[string]string
	inventoryRead bool
	discovery     *discovery.Result
	dependencies  []driver.InstalledPackage // formulae of Homebrew that no person asked for

	provenance []CommandWarning // apps without an address that a save can hold
	silent     []CommandWarning // casks whose apps nobody knows
	mac        macLook          // what was asked about the apps of a Mac
	unread     []place          // apps that are here and that their source could not read
	unowned    []capturedApp    // uninstall entries that can belong to a package, and no source says it
	closed     []place          // uninstall entries of a package that could not be opened
	// shown are the entries with the name of one package of a Winget without details.
	shown []place
	// withoutRecord are the packages of Chocolatey that do not say which uninstall entries they have.
	withoutRecord []string
	// unsaved are apps that are here and that no save can hold, because of their address. A warning
	// in provenance names each one.
	unsaved []place
	// owners has the detected IDs of the packages that own an uninstall entry by what the save says, for the
	// names of an entry that is no app of its own because of it. See besideSave.
	owners map[string][]string
}

// readInstalledApps reads the installed apps and changes nothing. It leaves what the
// settings of Linux need in the private fields of flags.
func readInstalledApps(flags *CaptureFlags, emitter *events.Emitter) (*installedReading, *envelope.Error) {
	reading, err := readAppsOfSystem(flags, emitter)
	if err != nil {
		return nil, err
	}
	reading.leaveOutLogins()
	return reading, nil
}

func readAppsOfSystem(flags *CaptureFlags, emitter *events.Emitter) (*installedReading, *envelope.Error) {
	flags.sources, flags.failures, flags.storeNamesAsked = captureSources{}, map[string]string{}, new(bool)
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
		if flags.sources[packagesource.Winget] == discovery.SourceNotAvailable {
			return nil, envelope.NewError(
				envelope.ErrCaptureFailed,
				"This Winget does not have its community source, and it lists no app from the Store.",
			).WithRemediation("Run 'winget source reset --force' as administrator to bring back the sources of Winget. Then try again.")
		}
		return nil, envelope.NewError(
			envelope.ErrCaptureFailed,
			"Winget returned no packages after retry. This usually means another winget operation is still running.",
		).WithRemediation("Wait a few seconds and try again. Run 'winget list' in a terminal to verify winget is working.")
	}

	// Convert and filter package records.
	reading := &installedReading{listed: inventory, noChocolatey: flags.sources["chocolatey"] == discovery.SourceFailed}
	var captured []capturedApp
	reading.ofPackages = make(map[int]bool)
	var named []string
	var open []enumeratedCapturePackage // nothing says which entries these packages have
	// Without Winget, nothing says which entries belong to its packages. The first save of a computer
	// has them all the same, because it has no better entry of these apps. A validation has invented
	// packages, and the list of this computer says nothing about them.
	listCounts := currentValidationMode == nil && includesCaptureDriver(*flags, "winget") && (!flags.looking && !flags.updates() || flags.sources["winget"] == discovery.SourceSucceeded)
	for _, item := range enumerated {
		pkg := item.Package
		if pkg.Unreadable {
			reading.unread = append(reading.unread, place{item.Driver, pkg.Ref})
			continue
		}
		named = append(named, pkg.InventoryLocalIdentifiers...)
		fingerprint := captureFingerprintMatch(pkg.InventoryLocalIdentifiers, inventory)
		if !pkg.InventoryRelationshipKnown {
			open = append(open, item)
		}
		var entries []arp.Entry
		matches, byName := entriesOf(item.Driver, pkg, inventory)
		for _, inventoryIndex := range matches {
			reading.ofPackages[inventoryIndex] = true
			entries = append(entries, inventory[inventoryIndex])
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
			storePackage:     pkg.StorePackage,
			byName:           byName,
			blind:            !pkg.InventoryRelationshipKnown,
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
	if list.Err != nil || listCounts {
		flags.answered("uninstall_list", list.Err)
	}
	reading.leaveOutClosed(list.Closed, named)
	if listCounts {
		reading.copies.listed = reading.withoutMaker()
		if slices.ContainsFunc(open, func(item enumeratedCapturePackage) bool { return item.Driver == "winget" }) {
			warnings = append(warnings, CommandWarning{Code: warningNoDetails, Driver: "winget", Message: "Winget gave its list of apps, and not the details of each one. Without them, nobody can say which entries of the installed-software list belong to its packages."})
		}
		if flags.updates() || flags.looking || flags.Exclude != "" {
			reading.setUnownedAside(open)
		} else {
			reading.assignByName(captured, open)
		}
		captured = append(captured, reading.appsOfNoPackage()...)
	} else {
		reading.copies.listed = inventory
		warnings = append(warnings, CommandWarning{Code: warningUnowned, Message: "The installed-software list was not added, because without an answer from Winget nobody can say which of its entries belong to a package."})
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

// leaveOutLogins keeps an app with a login in one of its texts out of everything that is made from the
// reading: a save, a comparison and what the computer keeps of its saves.
func (r *installedReading) leaveOutLogins() {
	kept, warnings := withoutLogins(r.apps)
	unowned, others := withoutLogins(r.unowned)
	for _, app := range slices.Concat(r.apps, r.unowned) {
		if appHoldsLogin(app) {
			r.unsaved = append(r.unsaved, installPlace(app))
			r.unsaved = append(r.unsaved, cameFrom(app, nil)...)
		}
	}
	r.apps, r.unowned, r.provenance = kept, unowned, slices.Concat(r.provenance, warnings, others)
	r.withoutRecord = slices.DeleteFunc(r.withoutRecord, addresses.HoldsLogin)
	holds := func(p place) bool { return addresses.HoldsLogin(p.ref) }
	for _, one := range r.unread {
		if holds(one) {
			r.provenance = append(r.provenance, leftOutForLogin(one.ref))
		}
	}
	r.unread = slices.DeleteFunc(r.unread, holds)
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
		entry := place{"uninstall_list", key}
		if slices.ContainsFunc(named, func(id string) bool { return strings.EqualFold(id[strings.LastIndex(id, `\`)+1:], key) }) {
			r.closed = append(r.closed, entry)
		} else {
			r.unread = append(r.unread, entry)
		}
	}
}

// setUnownedAside keeps the entries that no package names out of the apps while a package in open does
// not say which ones it has. Such an entry can be a second one of the package, under any name.
func (r *installedReading) setUnownedAside(open []enumeratedCapturePackage) {
	if len(open) == 0 {
		return
	}
	r.unowned = r.appsOfNoPackage()
	owners := r.ownersByName(slices.DeleteFunc(slices.Clone(open), func(item enumeratedCapturePackage) bool { return item.Driver != "winget" }))
	for i, entry := range r.listed {
		if len(owners[i]) == 1 { // Winget shows an app with the name of its entry
			r.shown = append(r.shown, place{"uninstall_list", entry.Key})
		}
	}
	for _, app := range r.unowned {
		r.copies.listed = append(r.copies.listed, app.entries...)
	}
	for _, item := range open {
		if item.Driver == "chocolatey" { // a warning about Winget says that it gave no details
			r.withoutRecord = append(r.withoutRecord, item.Package.Ref)
		}
	}
	for i := range r.listed {
		r.ofPackages[i] = true
	}
}

// missing gives the entries of unowned that a save can lack. An entry with the name of one package of Winget
// is that app, which the save has, or the person left out.
func (r *installedReading) missing() []capturedApp {
	return slices.DeleteFunc(slices.Clone(r.unowned), func(app capturedApp) bool {
		return slices.Contains(r.shown, sourcePlaces([]capturedApp{app})[0])
	})
}

// warnUnowned gives the number of the entries in unowned that neither saved nor earlier has, and the packages of
// Chocolatey that can have them. unreadApps names the entries. With names, the warning does too: a new
// save without --exclude has them, so nothing else says that they are missing.
func (r *installedReading) warnUnowned(unowned, saved []capturedApp, earlier *manifest.Manifest, names bool) []CommandWarning {
	beside := placesBeside(sourcePlaces(unowned), saved, earlier)
	skipped := len(beside)
	if skipped == 0 {
		return nil
	}
	message := "1 entry of the installed-software list can belong to a package that does not say which entries it has. It was not added as an app of its own."
	if skipped > 1 {
		message = fmt.Sprintf("%d entries of the installed-software list can belong to a package that does not say which entries it has. They were not added as apps of their own.", skipped)
	}
	if names {
		var titles []string
		for _, app := range unowned {
			if slices.Contains(beside, sourcePlaces([]capturedApp{app})[0]) {
				titles = append(titles, cmp.Or(app.Name, app.ID))
			}
		}
		message += " Not in this save: " + strings.Join(titles, ", ") + "."
	}
	if len(r.withoutRecord) > 0 {
		message += " Chocolatey packages without a readable record: " + strings.Join(r.withoutRecord, ", ") + "."
	}
	return []CommandWarning{{Code: warningUnowned, Message: message}}
}

func sourcePlaces(apps []capturedApp) (places []place) {
	for _, app := range apps {
		from := leftOutEntry(app)
		places = append(places, place{from.Source, from.Ref})
	}
	return places
}

// nameless says that the source of app gives neither its name nor its uninstall entries, so nobody can
// say whether the save has it under another name.
func (app capturedApp) nameless() bool { return app.blind && app.Name == "" }

// assignByName gives an entry to the only package in open that has its name. A new save has every other
// entry as an app of its own, so it would have such an app twice.
func (r *installedReading) assignByName(apps []capturedApp, open []enumeratedCapturePackage) {
	owners := r.ownersByName(open)
	for i, entry := range r.listed {
		if r.ofPackages[i] || len(owners[i]) != 1 {
			continue
		}
		r.ofPackages[i] = true
		for n := range apps {
			if owner := owners[i][0]; apps[n].Backend == owner.Driver && apps[n].Refs["windows"] == owner.Package.Ref {
				apps[n].entries = append(apps[n].entries, entry)
			}
		}
	}
}

// ownersByName gives the packages in open that have the name of each entry.
func (r *installedReading) ownersByName(open []enumeratedCapturePackage) map[int][]enumeratedCapturePackage {
	owners := map[int][]enumeratedCapturePackage{}
	for _, item := range open {
		name := item.Package.DisplayName
		if item.Driver == "chocolatey" {
			name = item.Package.Ref
		}
		for _, entry := range entriesNamedAs(name, r.listed) {
			owners[entry] = append(owners[entry], item)
		}
	}
	return owners
}

// appsOfNoPackage gives the entries of the uninstall list that no package has as apps of their own.
func (r *installedReading) appsOfNoPackage() (apps []capturedApp) {
	for i, entry := range r.listed {
		if r.ofPackages[i] || strings.TrimSpace(entry.Key) == "" || strings.TrimSpace(entry.Publisher) == "" {
			continue
		}
		apps = append(apps, appOfEntry(entry))
	}
	return apps
}

// withoutMaker gives the entries that appsOfNoPackage leaves out: without a key and a maker,
// no run can tell such a program from another one, so a save has no row for it.
func (r *installedReading) withoutMaker() (entries []arp.Entry) {
	for i, entry := range r.listed {
		if !r.ofPackages[i] && (strings.TrimSpace(entry.Key) == "" || strings.TrimSpace(entry.Publisher) == "") {
			entries = append(entries, entry)
		}
	}
	return entries
}

// appOfEntry is the program that an uninstall entry names by itself.
func appOfEntry(entry arp.Entry) capturedApp {
	app := capturedApp{
		ID: wingetIDToManifestID(entry.Key), Refs: map[string]string{}, Name: entry.DisplayName, Installed: true, entries: []arp.Entry{entry},
		Fingerprint: &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: entry.DisplayVersion},
	}
	app.saw(entry.DisplayVersion, "uninstall_list")
	return app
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
	return placesBeside(r.unread, saved, earlier)
}

func placesBeside(places []place, saved []capturedApp, earlier *manifest.Manifest) []place {
	return slices.DeleteFunc(slices.Clone(places), func(p place) bool {
		return slices.ContainsFunc(saved, func(app capturedApp) bool { return p.canBe(app, nil) && !p.isFolderOf(app) }) ||
			slices.ContainsFunc(earlier.LeftOut, func(left manifest.LeftOutApp) bool {
				return slices.ContainsFunc(left.Names(), func(left manifest.LeftOutApp) bool {
					return strings.EqualFold(p.ref, left.Ref) && p.source == left.Source || (p.source == "uninstall_list" || p.source == "other") && strings.EqualFold(p.ref, left.Key)
				})
			})
	})
}

func entryIdentity(entry arp.Entry) string {
	return captureFingerprintIdentity(&manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher})
}

// entriesOf gives the places in inventory of the uninstall entries that pkg has. The record of a Chocolatey
// package can name none: the app was there before its package, or it updated itself. The entries with its
// name are then possible ones, and byName says so: a name only keeps the app from a second new row.
func entriesOf(source string, pkg driver.InstalledPackage, inventory []arp.Entry) (matches []int, byName bool) {
	if !pkg.InventoryRelationshipKnown {
		return nil, false
	}
	matches = captureInventoryMatches(pkg.InventoryLocalIdentifiers, inventory)
	if len(matches) == 0 && source == "chocolatey" {
		return entriesNamedAs(pkg.Ref, inventory), true
	}
	return matches, false
}

// entriesNamedAs finds the uninstall entries that can have the name of a package. The one of a store or of a web page
// is another program.
func entriesNamedAs(name string, inventory []arp.Entry) (matches []int) {
	for i, entry := range inventory {
		if arp.MayBeNamed(name, entry.DisplayName, entry.DisplayVersion) && arp.Judge(entry.Key, entry.Publisher, true, nil) != arp.Another {
			matches = append(matches, i)
		}
	}
	return matches
}
