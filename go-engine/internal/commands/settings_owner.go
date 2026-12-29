// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// settingsOwners says for one run which program has the settings of a module. It is the one answer for the files, the
// preferences, --only, --exclude and an update. Only Windows has programs that a module knows by their name. On
// another system there is no settingsOwners, and each program that a module names has its settings.
type settingsOwners struct {
	rows   []manifest.App  // the programs of the save and of this computer
	chosen int             // the first of rows, which this run saves. --only does not name the others.
	held   map[string]bool // the modules of which the earlier save has settings
	only   map[string]bool // the modules that --only names, or nil without it
	known  map[string]foundOwner
}

type foundOwner struct {
	modules.Owner
	found bool
}

// newSettingsOwners reads the programs of a capture. saved are the apps of the new save and those that its update looks
// at beside them, detected are all of this computer, absent are those that the person left out and that are not here,
// and copies has the entries that never get a row.
func newSettingsOwners(flags CaptureFlags, selection captureSelection, saved, detected []capturedApp, absent []manifest.App, copies installedCopies, earlier *manifest.Manifest) *settingsOwners {
	if captureGOOSFn() != modules.PlatformWindows {
		return nil
	}
	o := &settingsOwners{rows: buildModuleMatchApps(saved), held: modulesWithSettings(earlier), known: map[string]foundOwner{}}
	var unnamed []manifest.App
	for _, entry := range copies.listed {
		unnamed = append(unnamed, manifest.App{DisplayName: entry.DisplayName, Installed: true,
			Fingerprint: &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: entry.DisplayVersion}})
	}
	if flags.Only == "" {
		o.rows = slices.Concat(o.rows, unnamed, absent)
		o.chosen = len(o.rows)
		return o
	}
	o.chosen, o.only = len(o.rows), map[string]bool{}
	for _, id := range selection.moduleIDs {
		o.only[id] = true
	}
	is := map[string]bool{}
	for _, app := range saved {
		if app.Installed {
			is[app.detectedID] = true
		}
	}
	beside := matching(detected, func(app capturedApp) bool { return !is[app.detectedID] })
	o.rows = slices.Concat(o.rows, buildModuleMatchApps(beside), unnamed)
	return o
}

// ownersInSave says which app of mf has the settings of a module, or nil when mf is not a save of Windows.
func ownersInSave(mf *manifest.Manifest) *settingsOwners {
	if mf.CaptureOS != modules.PlatformWindows {
		return nil
	}
	rows := slices.Clone(mf.Apps)
	for i := range rows {
		rows[i].InSave = true
	}
	return &settingsOwners{rows: rows, chosen: len(rows), held: modulesWithSettings(mf), known: map[string]foundOwner{}}
}

// modulesWithSettings are the modules of which mf has files or preferences.
func modulesWithSettings(mf *manifest.Manifest) map[string]bool {
	has := map[string]bool{}
	for _, s := range mf.Settings {
		has[s.ModuleID] = true
	}
	for _, id := range mf.ConfigModules {
		has[id] = true
	}
	for _, c := range mf.ConfigCaptures {
		has[c.ModuleID] = true
	}
	for _, lane := range mf.LegacyConfigLanes {
		has[lane.ModuleID] = true
	}
	return has
}

// of finds the owner of m among all programs. When --only does not name the best one and names another copy of the app,
// that copy has the settings, as when the best one is excluded. An update never changes the owner that the save has.
func (o *settingsOwners) of(m *modules.Module) foundOwner {
	owner, known := o.known[m.ID]
	if known {
		return owner
	}
	owner.Owner, owner.found = m.OwnerAmong(o.rows, o.held[m.ID])
	if owner.found && o.only != nil && !o.held[m.ID] && len(owner.Here(o.rows[:o.chosen])) == 0 {
		copies := slices.DeleteFunc(slices.Clone(o.rows[:o.chosen]), func(app manifest.App) bool { return !app.Installed || !owner.Shares(app) })
		if other, found := m.OwnerAmong(copies, false); found {
			owner.Owner = other
		}
	}
	o.known[m.ID] = owner
	return owner
}

// copies gives the installed copies of the owner of m whose settings this run saves, the best one first. It gives none
// when that program is not here or --only does not name it. A name of which only the start is that of the app can be
// another program, which needs the module in --only as well.
func (o *settingsOwners) copies(m *modules.Module) []manifest.App {
	owner := o.of(m)
	switch {
	case !owner.found && o.only == nil:
		return m.CopiesAmong(o.rows, false)
	case !owner.found, o.only != nil && owner.ByStart() && !o.only[m.ID]:
		return nil
	}
	var copies []manifest.App
	for _, app := range owner.Here(o.rows[:o.chosen]) {
		// A program that an update only looks at beside the save has the ID of one of the apps that it can be. When that
		// one is another program, the settings stay with the owner's own row in the save. Without such a row only the
		// same key proves that the app is that one.
		is := slices.IndexFunc(o.rows, func(row manifest.App) bool { return row.InSave && row.ID == app.ID })
		if !app.InSave && is >= 0 && !owner.Shares(o.rows[is]) {
			own := slices.IndexFunc(o.rows, func(row manifest.App) bool { return row.InSave && owner.Is(row) })
			switch was := o.rows[is].Fingerprint; {
			case own >= 0:
				app.ID = o.rows[own].ID
			case was == nil || app.Fingerprint == nil || !sameFingerprintValue(was.Key, app.Fingerprint.Key):
				continue
			}
		}
		copies = append(copies, app)
	}
	return copies
}

// stays says that the program with the settings of m is not here, or not as a program that this run can save. What an
// earlier save has of it stays, whatever else fits m on this computer.
func (o *settingsOwners) stays(m *modules.Module) bool {
	copies := o.copies(m)
	return o.of(m).found && (len(copies) == 0 || o.held[m.ID] && copies[0].ID == "")
}

// uses says whether app, which fits m by its package or its name, can have its settings.
func (o *settingsOwners) uses(m *modules.Module, app manifest.App) bool {
	owner := o.of(m)
	switch {
	case app.Refs[modules.PlatformWindows] != "" || !m.ListedAs(app.DisplayName):
		return true // it did not come by a name that another program can have
	case owner.found:
		return owner.Shares(app)
	}
	return !modules.OfStore(app.Fingerprint)
}

// files is catalog for the search for settings files. A module whose program left this computer, or is not chosen, is not
// in it: what the save has of it stays. The name of another program finds no files.
func (o *settingsOwners) files(catalog map[string]*modules.Module) map[string]*modules.Module {
	if o == nil {
		return catalog
	}
	catalog = maps.Clone(catalog)
	for id, m := range catalog {
		switch copies := o.copies(m); {
		case o.stays(m) && !(o.only[id] && len(o.of(m).Here(o.rows)) > 0):
			delete(catalog, id)
		case len(copies) > 0 && copies[0].ID == "":
			catalog[id] = m.WithoutListedNames()
		}
	}
	return catalog
}

// byName gives the modules of catalog whose program --only names and which know it by its name alone.
func (o *settingsOwners) byName(catalog map[string]*modules.Module) (ids map[string]bool) {
	ids = map[string]bool{}
	if o == nil {
		return ids
	}
	for id, m := range catalog {
		if copies := o.copies(m); len(copies) > 0 && copies[0].ID != "" && !o.of(m).ByPackage() {
			ids[id] = true
		}
	}
	return ids
}

// namesake gives an installed program that this run saves and that fits m by its name. The owner comes first, and
// then the first name.
func (o *settingsOwners) namesake(m *modules.Module) (app manifest.App, found bool) {
	owner := o.of(m)
	for _, its := range o.rows[:o.chosen] {
		if its.Installed && its.Refs[modules.PlatformWindows] == "" && m.ListedAs(its.DisplayName) {
			if isOwner := owner.found && owner.Is(its); !found || isOwner || its.DisplayName < app.DisplayName {
				if app, found = its, true; isOwner {
					break
				}
			}
		}
	}
	return app, found
}

// warnNotRead names the programs whose name fits a module and whose settings this capture did not read all the same:
// with --only because only the start of the name fits or because the app is another one, and with an update because the
// app of the save left this computer. A file to share takes nothing by a name. said are the warnings so far.
func (o *settingsOwners) warnNotRead(flags CaptureFlags, said []CommandWarning) (warnings []CommandWarning) {
	if o == nil || flags.Sanitize || currentValidationMode != nil {
		return nil
	}
	catalog := hostCatalog(nil, resolveRepoRootFn())
	here := modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows)
	for _, id := range slices.Sorted(maps.Keys(here)) {
		m, files := here[id], here[id].SavesSettings()
		app, fits := o.namesake(m)
		aside := o.only == nil && !o.held[id] && len(o.copies(m)) == 0 && len(o.of(m).Here(o.rows)) > 0
		if !fits && !aside || flags.exclusion.modules[id] || slices.ContainsFunc(said, func(w CommandWarning) bool { return w.ModuleID == id }) {
			continue
		}
		owner, read, name := o.of(m), len(o.copies(m)) > 0, m.DisplayName
		if o.only == nil {
			switch {
			case aside && (files || len(catalog[id].PortableSettings) > 0):
				warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
					Message: "The save does not have the " + name + " of this computer as an app, so its settings were not read."})
			case files && o.held[id] && o.stays(m):
				warnings = append(warnings, keptAsSaved(id, name))
			}
			continue
		}
		if !read && owner.found && o.only[id] && !flags.Share && len(catalog[id].PortableSettings) > 0 && !o.held[id] {
			if its := owner.Here(o.rows); len(its) > 0 && its[0].ID != "" {
				warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
					Message:      name + " is not one of the chosen apps, so its preferences were not read.",
					TerminalHint: "To add them, add " + its[0].ID + " to --only."})
			}
			continue
		}
		if o.only[id] || read && !(flags.Share && !owner.ByPackage()) || o.held[id] || m.FoundByPackageOnly() || !files && (flags.Share || len(catalog[id].PortableSettings) == 0) {
			continue
		}
		message := fmt.Sprintf("Windows lists %q, which can be another program than %s, so this capture of chosen apps has no settings of %[2]s.", app.DisplayName, name)
		if read && !owner.ByStart() {
			message = fmt.Sprintf("Windows lists %q, but Endstate found no package of %s that it knows, so the file to share has no settings of %[2]s.", app.DisplayName, name)
		}
		add := id
		if its := owner.Here(o.rows); !read && owner.found && !flags.Share && !owner.ByStart() && len(its) > 0 && its[0].ID != "" {
			add = its[0].ID // the app itself is here, and nobody chose it
		}
		warnings = append(warnings, CommandWarning{Code: portable.ReasonNoIdentity, ModuleID: id, Message: message,
			TerminalHint: "To add them, add " + add + " to --only."})
	}
	return warnings
}
