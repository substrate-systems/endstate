// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// chocolateyRecordsFn is a seam for tests.
var chocolateyRecordsFn = func() ([]driver.InstalledPackage, error) { return chocolatey.New().Recorded() }

// notAsked are the sources that a local look on Windows leaves alone.
var notAsked = []string{"winget", packagesource.MSStore}

// localLook is a reading that contacts no other computer. On Windows it starts no program at all: it
// has the uninstall list and the records of Chocolatey, and nobody asks Winget. On Linux every reading
// is such a one.
func localLook() (*savesLook, *envelope.Error) {
	if captureGOOSFn() != "windows" {
		return lookForSaves()
	}
	capture := CaptureFlags{looking: true, sources: captureSources{}, failures: map[string]string{}}
	list := readUninstallList()
	capture.answered("uninstall_list", list.Err)
	reading := &installedReading{listed: list.Entries, ofPackages: map[int]bool{}}
	var named []string
	packages, err := chocolateyRecordsFn()
	capture.answered("chocolatey", err)
	for _, pkg := range packages {
		named = append(named, pkg.InventoryLocalIdentifiers...)
		app := capturedApp{
			ID: wingetIDToManifestID(pkg.Ref), Refs: map[string]string{"windows": pkg.Ref}, Driver: "chocolatey", Backend: "chocolatey",
			Name: pkg.DisplayName, Installed: true, InstalledVersion: pkg.Version, Fingerprint: captureFingerprintMatch(pkg.InventoryLocalIdentifiers, reading.listed),
		}
		if pkg.InventoryRelationshipKnown {
			matches := captureInventoryMatches(pkg.InventoryLocalIdentifiers, reading.listed)
			if len(matches) == 0 {
				matches = entriesNamedAs(pkg.Ref, reading.listed)
			}
			for _, i := range matches {
				reading.ofPackages[i], app.entries = true, append(app.entries, reading.listed[i])
			}
		}
		app.saw(pkg.Version, "chocolatey")
		reading.apps = append(reading.apps, app)
	}
	reading.leaveOutClosed(list.Closed, named)
	look := newSavesLook(reading, capture, true)
	for i, source := range notAsked {
		look.sources = slices.Insert(look.sources, i, ScanSource{Source: source, Status: "not_checked"})
	}
	return look, nil
}

// compare gives what is not the same in save and on this computer, and the look with which changes
// writes that.
func (l *savesLook) compare(save, last keep.Content, undone []keep.App) ([]keep.Difference, *savesLook) {
	if !l.local {
		return keep.Look(save, l.found, l.failed(save), last, undone), l
	}
	differences, found := keep.LocalLook(save, l.found, l.failed(save), last, undone, notAsked)
	look := *l
	look.apps, look.found = slices.Clone(l.apps), found
	for i, app := range found {
		if app.Source != l.found[i].Source { // the entry is an app of Winget
			entry := l.apps[i]
			entry.SeenSource, entry.SeenVersion, entry.Refs, entry.Driver = app.Source, app.Version, nil, ""
			look.apps[i] = entry
		}
	}
	return differences, &look
}

// stillWaiting adds to now what the look before named and this one cannot see, because its source did
// not answer. An app is gone only when each source answers. save is the save before both.
func (l *savesLook) stillWaiting(now, before []WaitingChange, save keep.Content, blocks []saves.Block) []WaitingChange {
	failed := slices.Contains(slices.Collect(maps.Values(l.states)), discovery.SourceFailed)
	for _, change := range before {
		if l.states[change.Source] == discovery.SourceSucceeded && !(failed && change.Reason == keep.Gone) {
			continue
		}
		app := keep.App{Source: change.Source, Ref: change.Ref, Key: change.Key, Publisher: change.Publisher}
		at, listed := slices.IndexFunc(save.Apps, app.Is), slices.ContainsFunc(l.found, app.Is)
		waits := false
		switch change.Reason {
		case keep.Gone:
			waits = at >= 0 && !listed
		case keep.Held:
			waits = at >= 0 && save.Apps[at].Held && !keep.SameVersion(save.Apps[at].Version, change.To)
		case keep.Undone:
			waits = slices.ContainsFunc(blocks, func(b saves.Block) bool { return b.App().Is(app) })
		case keep.MayBeLeftOut:
			waits = at < 0 && listed
		}
		if !waits || slices.ContainsFunc(now, func(c WaitingChange) bool { return c.Source == change.Source && strings.EqualFold(c.Ref, change.Ref) }) {
			continue
		}
		// This look can have the same entry without the name that its source gives it.
		now = slices.DeleteFunc(now, func(c WaitingChange) bool {
			return c.Source == "uninstall_list" && c.Key != "" && strings.EqualFold(c.Key, change.Key) && strings.EqualFold(c.Publisher, change.Publisher)
		})
		now = append(now, change)
	}
	return now
}
