// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// besideSave is the reading as a comparison with one save needs it. Here, and nowhere else, it is decided
// which entry of the uninstall list a package of Windows has:
//
//   - The entries that the record of the package names now are its own.
//   - When the record names none, its own entry is the one that the save has for this package, also in
//     leftOut, while the list still has it and the record of no other package names it. The same
//     holds while its source does not say which entries it has.
//   - The name of a package proves nothing. A program of the save that only has it stays a program of its
//     own beside the package. Only goesOnAs lets such a program go on as the package.
//
// excluded are the names that --exclude gives. The two that only share a name are then two choices, so a
// named one stays with the package here, and the update says what could be what.
func (r *installedReading) besideSave(save *manifest.Manifest, sources captureSources, excluded []string) *installedReading {
	if captureGOOSFn() != "windows" {
		named := *r
		named.apps = nameMacApps(r.apps, save, r.unread)
		return &named
	}
	o := entryOwners{reading: *r, save: save, excluded: excluded, at: map[string]int{}, named: map[string]bool{}, saved: map[string][]savedApp{}}
	o.reading.apps, o.reading.ofPackages = slices.Clone(r.apps), maps.Clone(r.ofPackages)
	if o.reading.ofPackages == nil {
		o.reading.ofPackages = map[int]bool{}
	}
	for i, entry := range r.listed {
		o.at[entryIdentity(entry)] = i
	}
	delete(o.at, "")
	for _, app := range r.apps {
		if app.SeenSource != "uninstall_list" && !app.byName {
			o.named[captureFingerprintIdentity(app.Fingerprint)] = true
			for _, entry := range app.entries {
				o.named[entryIdentity(entry)] = true
			}
		}
	}
	o.takeSaved()
	for i, app := range o.reading.apps { // the name of a package says nothing of an entry that is another package's own
		if app.byName {
			o.reading.apps[i].entries = slices.DeleteFunc(slices.Clone(app.entries), func(entry arp.Entry) bool { return o.named[entryIdentity(entry)] })
		}
	}
	if sources["uninstall_list"] == discovery.SourceSucceeded {
		o.setApart()
	}
	return &o.reading
}

// entryOwners is the work of besideSave. An uninstall entry has the text of entryIdentity here.
type entryOwners struct {
	reading  installedReading
	save     *manifest.Manifest
	excluded []string
	at       map[string]int        // each entry of the list, with its place there
	named    map[string]bool       // the entries that the record of a package names, or that the save has for a package
	saved    map[string][]savedApp // the apps of the save that an entry of the list certainly is, whatever package it has now
}

// takeSaved gives a package without an entry of its own the one that the save has for it.
func (o *entryOwners) takeSaved() {
	entries, inSave := map[string][]string{}, map[string]bool{} // of each package of the save, and all in its apps
	programs := map[string]bool{}                               // those that the save has as programs of their own
	for _, app := range o.save.Apps {
		was := savedAppOf(app).capturedApp
		inSave[captureFingerprintIdentity(was.Fingerprint)] = true
		if was.SeenSource == "uninstall_list" {
			programs[captureFingerprintIdentity(was.Fingerprint)] = true
		}
		if in := installPlace(was); in.ref != "" {
			entries[in.key()] = append(entries[in.key()], captureFingerprintIdentity(was.Fingerprint))
		}
	}
	for _, left := range o.save.LeftOut {
		for _, name := range left.Names() {
			// An app of the save with this entry is a choice of its own.
			if id := captureFingerprintIdentity(&manifest.InstallFingerprint{Key: name.Key, Publisher: name.Publisher}); isPackageManager(name.Source) && !inSave[id] {
				at := place{name.Source, strings.TrimSpace(name.Ref)}.key()
				entries[at] = append(entries[at], id)
			}
		}
	}
	taken := map[string][]string{} // the detected IDs of the packages that have an entry now
	open := map[string][]string{}  // the same for the packages that do not say which entries they have
	for i := range o.reading.apps {
		app := &o.reading.apps[i]
		if app.blind {
			for _, id := range entries[installPlace(*app).key()] {
				open[id] = append(open[id], app.detectedID)
			}
		}
		if app.SeenSource == "uninstall_list" || app.blind || len(app.entries) > 0 && !app.byName {
			continue
		}
		var own []arp.Entry
		for _, id := range entries[installPlace(*app).key()] {
			if n, listed := o.at[id]; listed && !o.named[id] {
				own = append(own, o.reading.listed[n])
				taken[id] = append(taken[id], app.detectedID)
			}
		}
		if len(own) > 0 {
			app.entries, app.byName = own, false
			if app.Fingerprint == nil {
				app.Fingerprint = &manifest.InstallFingerprint{Key: own[0].Key, Publisher: own[0].Publisher, Version: own[0].DisplayVersion}
			}
		}
	}
	o.reading.owners = map[string][]string{}
	own := func(app capturedApp, packages []string) {
		for _, name := range []string{exactName(app), cmp.Or(app.detectedID, app.ID)} {
			o.reading.owners[name] = packages
		}
	}
	for id, packages := range open {
		isUnowned := func(app capturedApp) bool { return captureFingerprintIdentity(app.Fingerprint) == id }
		if n, listed := o.at[id]; listed && !o.named[id] && !programs[id] && len(taken[id]) == 0 && !slices.ContainsFunc(o.reading.unowned, isUnowned) {
			o.named[id] = true // so a package that only has its name does not get it
			own(appOfEntry(o.reading.listed[n]), packages)
		}
	}
	if len(taken) == 0 {
		return
	}
	for id, packages := range taken {
		o.named[id], o.reading.ofPackages[o.at[id]] = true, true
		own(appOfEntry(o.reading.listed[o.at[id]]), packages)
	}
	isTaken := func(app capturedApp) bool { return len(taken[captureFingerprintIdentity(app.Fingerprint)]) > 0 }
	o.reading.apps = slices.DeleteFunc(o.reading.apps, func(app capturedApp) bool {
		if app.SeenSource != "uninstall_list" || !isTaken(app) {
			return false
		}
		own(app, taken[captureFingerprintIdentity(app.Fingerprint)])
		return true
	})
	o.reading.unowned = slices.DeleteFunc(slices.Clone(o.reading.unowned), isTaken)
}

// setApart gives each program of the save that a package only has the name of a row of its own.
func (o *entryOwners) setApart() {
	if !slices.ContainsFunc(o.reading.apps, func(app capturedApp) bool { return app.byName && len(app.entries) > 0 }) {
		return
	}
	o.findSaved()
	used := map[string]bool{}
	for _, app := range o.reading.apps {
		used[strings.ToLower(app.ID)] = true
	}
	rows := map[string]bool{}
	for i := range o.reading.apps {
		app := &o.reading.apps[i]
		if !app.byName || o.isExcluded(*app) {
			continue
		}
		program, joins := o.goesOnAs(*app)
		var kept []arp.Entry
		for _, entry := range app.entries {
			id := entryIdentity(entry)
			others := slices.ContainsFunc(o.saved[id], func(was savedApp) bool { return !samePackage(was.capturedApp, *app) })
			if !others || joins && id == program || slices.ContainsFunc(o.saved[id], func(was savedApp) bool { return o.isExcluded(was.capturedApp) }) {
				kept = append(kept, entry)
				continue
			}
			app.namesakes = append(app.namesakes, entry)
			rows[id] = true
		}
		app.entries = kept
	}
	for _, n := range slices.Sorted(maps.Values(o.at)) {
		if entry := o.reading.listed[n]; rows[entryIdentity(entry)] {
			row := appOfEntry(entry)
			row.ID = deterministicCaptureID(row.ID, "winget", used)
			row.detectedID = row.ID
			o.reading.apps, o.reading.ofPackages[n] = append(o.reading.apps, row), false
		}
	}
}

// findSaved fills saved. An app whose key is no longer in the list is the entry that arp.Match is sure of.
func (o *entryOwners) findSaved() {
	var known []arp.Known
	for _, app := range o.save.Apps {
		known = append(known, savedAppOf(app).known())
	}
	for _, left := range o.save.LeftOut {
		for _, name := range left.Names() {
			known = append(known, knownLeftOut(name))
		}
	}
	matches := arp.Match(known, o.reading.listed)
	for i, app := range o.save.Apps {
		was := savedAppOf(app)
		id := captureFingerprintIdentity(was.Fingerprint)
		if _, listed := o.at[id]; !listed {
			if id == "" || !matches[i].Sure || len(matches[i].Entries) != 1 {
				continue
			}
			id = entryIdentity(o.reading.listed[matches[i].Entries[0]])
		}
		o.saved[id] = append(o.saved[id], was)
	}
}

// goesOnAs gives the entry of the one program of the save that goes on as app, a package that only has its
// name: both have one version, the program has no package of its own, no other one is like it on either
// side, and the save says nothing of the package. It stays a guess, so nobody takes the entry for the
// package's own.
func (o *entryOwners) goesOnAs(app capturedApp) (program string, ok bool) {
	inSave := func(saved manifest.App) bool { return samePackage(savedAppOf(saved).capturedApp, app) }
	isOut := func(left manifest.LeftOutApp) bool {
		return slices.ContainsFunc(left.Names(), func(name manifest.LeftOutApp) bool {
			return place{name.Source, strings.TrimSpace(name.Ref)}.key() == installPlace(app).key()
		})
	}
	if slices.ContainsFunc(o.save.Apps, inSave) || slices.ContainsFunc(o.save.LeftOut, isOut) || app.SeenVersion == "" {
		return "", false
	}
	for _, entry := range app.entries {
		id := entryIdentity(entry)
		if !slices.ContainsFunc(o.saved[id], func(was savedApp) bool { return sameVersion(app.SeenSource, was.SeenVersion, app.SeenVersion) }) {
			continue
		}
		if program != "" || len(o.saved[id]) != 1 || !isEntry(o.saved[id][0]) {
			return "", false
		}
		program = id
	}
	rivals := matching(o.reading.apps, func(other capturedApp) bool {
		return other.byName && slices.ContainsFunc(other.entries, func(entry arp.Entry) bool { return entryIdentity(entry) == program })
	})
	return program, program != "" && len(rivals) == 1
}

func (o *entryOwners) isExcluded(app capturedApp) bool { return isNamedBy(o.excluded, app) }

// isNamedBy says that one of ids, as --exclude gives them, is app.
func isNamedBy(ids []string, app capturedApp) bool {
	return slices.ContainsFunc(ids, func(id string) bool { return id == app.ID || id == exactName(app) })
}
