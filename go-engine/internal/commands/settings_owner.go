// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// settingsOwners says for one run which program has the settings of a module. It is the one answer for the files, the
// preferences, --only, --exclude and an update. Only Windows has programs that a module knows by their name. On
// another system there is no settingsOwners, and each program that a module names has its settings.
type settingsOwners struct {
	here   []manifest.App  // the programs of this computer. One without an ID has no row in the save.
	chosen int             // the first of here, whose settings this run reads. --only does not name the others.
	save   []manifest.App  // the rows of the new save, also of programs that are not here
	was    []manifest.App  // the rows that the updated save had, as they were in it
	held   map[string]bool // the modules of which the earlier save has settings
	only   map[string]bool // the modules that --only names, or nil without it
	known  map[string]settingsOwner
}

type settingsOwner struct {
	modules.Owner
	found, here bool
	read        []manifest.App // the copies whose settings this run saves, the best one first
	similar     string         // the program that is here in place of the app of the save, see of
}

// newSettingsOwners reads the programs of a capture: the rows of the new save, those that an update looks at beside
// them, all of this computer, and the entries that never get a row.
func newSettingsOwners(flags CaptureFlags, selection captureSelection, saved, beside, detected []capturedApp, copies installedCopies, earlier *manifest.Manifest) *settingsOwners {
	if captureGOOSFn() != modules.PlatformWindows {
		return nil
	}
	o := &settingsOwners{save: buildModuleMatchApps(saved), held: modulesWithSettings(earlier), known: map[string]settingsOwner{}}
	if earlier != nil {
		o.was = matching(earlier.Apps, func(app manifest.App) bool {
			return slices.ContainsFunc(o.save, func(row manifest.App) bool { return row.InSave && row.ID == app.ID })
		})
	}
	is := map[string]bool{}
	for _, app := range matching(saved, func(app capturedApp) bool { return app.Installed }) {
		is[app.detectedID] = true
		o.here = append(o.here, buildModuleMatchApps([]capturedApp{app})...)
	}
	if flags.Only != "" {
		o.chosen, o.only = len(o.here), map[string]bool{}
		for _, id := range selection.moduleIDs {
			o.only[id] = true
		}
		beside = matching(detected, func(app capturedApp) bool { return !is[app.detectedID] })
	}
	for i, app := range buildModuleMatchApps(beside) {
		if o.only == nil && !beside[i].ofSave {
			app.ID = "" // no row of the save is certainly this program
		}
		o.here = append(o.here, app)
	}
	for _, entry := range copies.listed {
		o.here = append(o.here, manifest.App{DisplayName: entry.DisplayName, Installed: true,
			Fingerprint: &manifest.InstallFingerprint{Key: entry.Key, Publisher: entry.Publisher, Version: entry.DisplayVersion}})
	}
	if o.only == nil {
		o.chosen = len(o.here)
	}
	return o
}

// ownersInSave says which app of mf has the settings of a module, or nil when mf is not a save of Windows.
func ownersInSave(mf *manifest.Manifest) *settingsOwners {
	if mf.CaptureOS != modules.PlatformWindows {
		return nil
	}
	return &settingsOwners{here: mf.Apps, chosen: len(mf.Apps), known: map[string]settingsOwner{}}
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

// of finds the owner of m on this computer. When --only does not name it and names another copy of the app, that copy
// has the settings, as when the owner is excluded. When the save has the app and what is here, or what --only names, can
// be another program, the app stays the owner and nothing is read. The entry that the app has in the save is the app.
func (o *settingsOwners) of(m *modules.Module) settingsOwner {
	owner, known := o.known[m.ID]
	if known {
		return owner
	}
	owner.Owner, owner.here = m.OwnerAmong(o.here)
	saved, inSave := m.OwnerAmong(o.was)
	chosen, isChosen := m.OwnerAmong(o.here[:o.chosen])
	isSaved, reads := false, owner.Owner // the one whose settings this run would read
	if isChosen && owner.Shares(chosen.Copies[0]) {
		reads = chosen
	}
	if owner.here && inSave && m.Closeness(reads.Copies[0]) < m.Closeness(saved.Copies[0]) {
		again, isHere := m.OwnerAmong(matching(o.here[:o.chosen], func(app manifest.App) bool { return haveOneEntry([]manifest.App{app}, saved.Copies) }))
		if isHere {
			isSaved, reads, owner.Owner, chosen, isChosen = true, again, again, again, true
		}
	}
	itself := owner.here && (m.IsApp(owner.Copies[0]) || isSaved && m.IsApp(saved.Copies[0]))
	switch {
	case !owner.here:
		if owner.Owner = saved; o.only == nil {
			owner.read = m.CopiesAmong(o.here)
		}
	case !isSaved && inSave && m.Closeness(reads.Copies[0]) < m.Closeness(saved.Copies[0]):
		if isChosen {
			owner.similar = chosen.Copies[0].DisplayName
		} else if o.only[m.ID] {
			owner.similar = owner.Copies[0].DisplayName
		}
		owner.Owner, owner.here = saved, false
	case isChosen && owner.Shares(chosen.Copies[0]):
		owner.Owner = chosen
		if o.only != nil && !itself && !o.only[m.ID] {
			break // it can be another program, which needs the module in --only as well
		}
		row, hasRow := m.OwnerAmong(matching(o.save, func(app manifest.App) bool { return m.IsApp(app) == itself }))
		for _, app := range owner.Copies {
			// A program without a row takes the one that the save has for it, and a setup can install a package.
			if hasRow && (app.ID == "" || row.ByPackage() && !owner.ByPackage()) {
				app.ID = row.Copies[0].ID
			}
			owner.read = append(owner.read, app)
		}
	}
	owner.found = owner.here || inSave
	o.known[m.ID] = owner
	return owner
}

// haveOneEntry says that one of a has the uninstall entry of one of b. It is the same program then, whatever its name is.
func haveOneEntry(a, b []manifest.App) bool {
	return slices.ContainsFunc(a, func(one manifest.App) bool {
		return one.Fingerprint != nil && strings.TrimSpace(one.Fingerprint.Key) != "" && slices.ContainsFunc(b, func(other manifest.App) bool {
			return other.Fingerprint != nil && sameFingerprintValue(one.Fingerprint.Key, other.Fingerprint.Key)
		})
	})
}

// uses says whether app can have the settings of m, which its package or its name fits. An entry that only the person
// can call the app has them with the yes. Without it, each such entry can have them until a better one has.
func (o *settingsOwners) uses(m *modules.Module, app manifest.App) bool {
	if app.AnotherMaker && app.NamedLike == m.ID {
		if owner := o.of(m); app.SaidYes || !owner.found || owner.Copies[0].AnotherMaker {
			return true
		}
	}
	if !m.Fits(app) {
		return app.Refs[modules.PlatformWindows] != "" || !m.ListedAs(app.DisplayName)
	}
	owner := o.of(m)
	return !owner.found || owner.Shares(app)
}

// files is catalog for the search for settings files, without the modules of which only a similar program is here.
func (o *settingsOwners) files(catalog map[string]*modules.Module) map[string]*modules.Module {
	catalog = maps.Clone(catalog)
	maps.DeleteFunc(catalog, func(_ string, m *modules.Module) bool { return o != nil && o.of(m).similar != "" })
	return catalog
}

// byName gives the modules of catalog whose program this run reads and which do not name its package.
func (o *settingsOwners) byName(catalog map[string]*modules.Module) (ids map[string]bool) {
	ids = map[string]bool{}
	for id, m := range catalog {
		if o == nil {
			break
		}
		if owner := o.of(m); len(owner.read) > 0 && owner.read[0].ID != "" && !owner.ByPackage() {
			ids[id] = true
		}
	}
	return ids
}

// warnNotRead names the programs whose name fits a module and whose settings this capture did not read all the same:
// with an update because the save has the app itself, and with --only because only the start of the name fits or because
// the app is another one. A file to share takes nothing by a name. said are the warnings so far.
func (o *settingsOwners) warnNotRead(flags CaptureFlags, said []CommandWarning) (warnings []CommandWarning) {
	if o == nil || flags.Sanitize || currentValidationMode != nil {
		return nil
	}
	catalog := hostCatalog(nil, resolveRepoRootFn())
	here := modules.FilterCatalogForPlatform(catalog, modules.PlatformWindows)
	for _, id := range slices.Sorted(maps.Keys(here)) {
		m, files := here[id], here[id].SavesSettings()
		owner, name := o.of(m), m.DisplayName
		if flags.exclusion.modules[id] || !files && len(catalog[id].PortableSettings) == 0 {
			continue
		}
		if owner.similar != "" {
			warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
				Message: fmt.Sprintf("Windows lists %q, which can be another program than %s, so the settings of %[2]s in this save stay as they were. To save those of %[1]q, make a new save.", owner.similar, name)})
			continue
		}
		chosen := m.CopiesAmong(o.here[:o.chosen])
		if o.only == nil || len(chosen) == 0 || chosen[0].Refs[modules.PlatformWindows] != "" || slices.ContainsFunc(said, func(w CommandWarning) bool { return w.ModuleID == id }) {
			continue
		}
		app, read, itself := chosen[0], len(owner.read) > 0, "" // the ID of the owner, when it is here
		if owner.here {
			itself = owner.Copies[0].ID
		}
		if !read && owner.found && o.only[id] && !flags.Share && len(catalog[id].PortableSettings) > 0 && !o.held[id] {
			if itself != "" {
				warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
					Message:      name + " is not one of the chosen apps, so its preferences were not read.",
					TerminalHint: "To add them, add " + itself + " to --only."})
			}
			continue
		}
		if o.only[id] || read && !(flags.Share && !owner.ByPackage()) || o.held[id] || m.FoundByPackageOnly() || !files && flags.Share {
			continue
		}
		message := fmt.Sprintf("Windows lists %q, which can be another program than %s, so this capture of chosen apps has no settings of %[2]s.", app.DisplayName, name)
		if read && m.IsApp(owner.Copies[0]) {
			message = fmt.Sprintf("Windows lists %q, but Endstate found no package of %s that it knows, so the file to share has no settings of %[2]s.", app.DisplayName, name)
		}
		add := id
		if !read && itself != "" && !flags.Share && m.IsApp(owner.Copies[0]) {
			add = itself // the app itself is here, and nobody chose it
		}
		warnings = append(warnings, CommandWarning{Code: portable.ReasonNoIdentity, ModuleID: id, Message: message,
			TerminalHint: "To add them, add " + add + " to --only."})
	}
	return warnings
}
