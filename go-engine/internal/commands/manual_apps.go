// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"regexp"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// manualModule is a module that saves the settings of an app which no package manager
// has. The person updates that app by hand.
type manualModule struct {
	*modules.Module
	listed []*regexp.Regexp // its names in the uninstall list
}

// manualModules finds them in catalog. Only Windows has any.
func manualModules(catalog map[string]*modules.Module) (manual []manualModule) {
	if captureGOOSFn() != "windows" {
		return nil
	}
	catalog = modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows)
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		m := catalog[id]
		if m.Tier != modules.AppsTier || !m.SavesSettings() || len(m.Matches.Winget)+len(m.Matches.Chocolatey) > 0 {
			continue
		}
		entry := manualModule{Module: m}
		for _, pattern := range m.Matches.UninstallDisplayName {
			if name, err := regexp.Compile(pattern); err == nil {
				entry.listed = append(entry.listed, name)
			}
		}
		manual = append(manual, entry)
	}
	return manual
}

func (m manualModule) named(name string) bool {
	return slices.ContainsFunc(m.listed, func(own *regexp.Regexp) bool { return own.MatchString(name) })
}

// app gives the index of the app among names, or -1. An app can have entries for its
// parts too, and theirs are longer.
func (m manualModule) app(names []string) int {
	app := -1
	for i, name := range names {
		if m.named(name) && (app < 0 || len(name) < len(names[app])) {
			app = i
		}
	}
	return app
}

// withManualApps gives the apps of a reading, and says which of them only a module
// knows. It adds those that are there only as a program, which no save has as an app.
func (r *installedReading) withManualApps(known []manualModule) []foundApp {
	found := make([]foundApp, 0, len(r.apps))
	byEntry := map[string]int{}
	for i, app := range r.apps {
		found = append(found, foundApp{capturedApp: app})
		if app.SeenSource == "uninstall_list" {
			byEntry[captureFingerprintIdentity(app.Fingerprint)] = i
		}
	}
	names := make([]string, len(r.listed))
	for i, entry := range r.listed {
		names[i] = entry.DisplayName
	}
	for _, module := range known {
		entry := module.app(names)
		if entry >= 0 && r.ofPackages[entry] {
			continue // a package manager knows it
		}
		if entry >= 0 {
			if i, inList := byEntry[entryIdentity(r.listed[entry])]; inList {
				if found[i].module == "" {
					found[i].module = module.ID
				}
				continue
			}
		}
		if ofPackage := func(app capturedApp) bool { return module.named(app.Name) }; !slices.ContainsFunc(r.apps, ofPackage) && module.ProgramOnHost() {
			app := foundApp{capturedApp: capturedApp{ID: module.ID, Name: module.DisplayName, Installed: true}, module: module.ID}
			app.saw("", "other")
			found = append(found, app)
		}
	}
	return found
}

// nameManualApps says which saved app each module is of, so that a new version with
// another uninstall key is the same app.
func nameManualApps(saved []savedApp, known []manualModule) {
	names := make([]string, len(saved))
	for i, app := range saved {
		if app.Fingerprint != nil && len(app.Refs) == 0 {
			names[i] = app.Name
		}
	}
	for _, module := range known {
		if i := module.app(names); i >= 0 && saved[i].module == "" {
			saved[i].module = module.ID
		}
	}
}
