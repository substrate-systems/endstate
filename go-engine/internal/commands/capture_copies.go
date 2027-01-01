// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// WarningSettingsFilesInPart names the apps of the save of which it has no settings, or only a part,
// because their module can save the others on another system only.
const WarningSettingsFilesInPart = "settings_files_in_part"

// copiedFiles takes out of catalog, off Windows, the modules of which only the files that they
// name a place for there are saved, and gives those whose app is here, each with the places of
// the copy whose files this save takes. portable.ChooseCopy decides it, for the preferences too.
//
// A module whose app is here only in a copy with unknown places leaves catalog for good, so an
// update keeps what the earlier save has of it. waiting has the others without an app.
func copiedFiles(request captureConfigFinalizeRequest, everything, catalog map[string]*modules.Module) (placed, waiting map[string]*modules.Module, warnings []CommandWarning) {
	placed, waiting = map[string]*modules.Module{}, map[string]*modules.Module{}
	forms := map[string]*modules.Module{}
	for id, m := range catalog {
		if m.IsSavedOn() {
			forms[id] = m
		}
	}
	maps.DeleteFunc(catalog, func(id string, _ *modules.Module) bool { return forms[id] != nil })
	if request.Platform != modules.PlatformLinux || request.ValidationContext != nil { // a validation run has an invented computer without a package manager
		return placed, waiting, nil
	}
	rows, hidden := request.Apps, error(nil)
	if len(forms) > 0 && request.Copies != nil {
		rows, hidden = request.Copies.rowsOf(everything, rows, request.Inventory, request.Flags.Only != "", func(m *modules.Module) bool { return forms[m.ID] != nil })
	}
	if hidden != nil {
		warnings = append(warnings, packageQueryWarning(hidden, "Of an app that is installed as a Flatpak, this capture read only the settings files of the Flatpak. Check the package manager, then capture again."))
	}
	home, _ := os.UserHomeDir()
	ofHome := modulesOfHome(request.Home, everything)
	var nothing, inPart []string
	for _, id := range slices.Sorted(maps.Keys(forms)) {
		m := forms[id]
		use, known := portable.ChooseCopy(home, m, rows)
		switch {
		case known:
			placed[id] = m.ReadFrom(func(declared string) string {
				place, _ := portable.FilePlace(m, use.App, request.Platform, declared)
				return cmp.Or(place, declared)
			})
			if use.Beside != nil {
				warnings = append(warnings, CommandWarning{Code: WarningTwoCopiesInstalled, ModuleID: id, Message: twoCopiesMessage(m.DisplayName, use.App, *use.Beside, use.Alone)})
			}
			if _, all := everything[id].SavesOn(request.Platform); !all && (use.Files > 0 || ofHome[id]) {
				inPart = append(inPart, id)
			} else if !all {
				nothing = append(nothing, id)
			}
		case slices.ContainsFunc(rows, func(app manifest.App) bool { return app.Installed && m.Names(app, request.Platform) }):
			why := "%[1]s is installed, and Endstate does not know which copy of it is in use, so this save has no settings files of %[1]s from this computer."
			if slices.ContainsFunc(rows, func(app manifest.App) bool {
				return app.Installed && m.Names(app, request.Platform) && app.Copy.Package == portable.CopyOther
			}) {
				why = "%[1]s is installed from a source that Endstate does not know, so Endstate does not know where that copy has its settings files. This save has no settings files of %[1]s from this computer. Copy them yourself."
			}
			warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id, Message: fmt.Sprintf(why, m.DisplayName)})
		default:
			waiting[id] = m
			if slices.Contains(request.Selection.moduleIDs, id) {
				warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
					Message: fmt.Sprintf("None of the apps of this save is a copy of %[1]s that Endstate knows, so the save has no settings files of %[1]s from this computer. If Endstate lists %[1]s, choose it too. Otherwise copy the files yourself.", m.DisplayName)})
			}
		}
	}
	// An app in none of the two has its own warning above. A known copy can be there unused, so it ends no search.
	search := slices.AppendSeq(slices.Collect(maps.Values(placed)), maps.Values(waiting))
	search = slices.DeleteFunc(search, func(m *modules.Module) bool {
		return waiting[m.ID] != nil && slices.Contains(request.Selection.moduleIDs, m.ID) // and so has this one
	})
	none, part, others := otherSettings(request, everything, forms, ofHome, search, rows, home)
	warnings = append(warnings, missingWarning(append(nothing, none...), append(inPart, part...), everything, "from this computer", "")...)
	if len(others) > 0 {
		warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable",
			Message: fmt.Sprintf("Endstate found settings of these apps that are not in the save: %s. No installed copy that Endstate knows reads these files. They can belong to another copy, such as a snap or an AppImage, or to one that is gone. If you use them, copy them yourself.", appNames(others, everything))})
	}
	return placed, waiting, warnings
}

// otherSettings answers for the modules that carry settings and that forms, the modules with files for this
// system, does not have: of which apps of the save it has no settings, and of which only a part, the
// preferences. elsewhere has those of all modules, with the ones of search, that have settings on this computer
// which no known copy of their app reads.
func otherSettings(request captureConfigFinalizeRequest, everything, forms map[string]*modules.Module, ofHome map[string]bool, search []*modules.Module, rows []manifest.App, home string) (nothing, inPart, elsewhere []string) {
	others := map[string]*modules.Module{} // those with something that this save cannot have
	var preferences []*modules.Module      // those with preferences only
	saving := slices.Collect(maps.Values(forms))
	for id, m := range request.Flags.owners.files(request.Flags.exclusion.kept(everything)) {
		if forms[id] != nil {
			continue
		}
		some, all := m.SavesOn(request.Platform)
		if !all {
			others[id] = m
		}
		if some {
			saving = append(saving, m)
		}
		if some && !request.Flags.Share { // a file for others has no preferences
			preferences = append(preferences, m)
		}
	}
	if request.Copies != nil {
		more, _ := request.Copies.rowsOf(everything, request.Apps, request.Inventory, request.Flags.Only != "", func(m *modules.Module) bool {
			return forms[m.ID] == nil && (others[m.ID] != nil || slices.Contains(preferences, m))
		})
		rows = append(slices.Clone(rows), more...)
	}
	isThere := func(m *modules.Module) bool {
		return slices.ContainsFunc(rows, func(app manifest.App) bool { return app.Installed && m.IsProgram(app, request.Platform) })
	}
	// Two modules can describe one app, each for its own versions. The one that saves it here answers for both.
	saved := func(m *modules.Module) bool {
		return slices.ContainsFunc(rows, func(app manifest.App) bool {
			return app.Installed && m.IsProgram(app, request.Platform) && slices.ContainsFunc(saving, func(other *modules.Module) bool {
				return other.ID != m.ID && other.IsProgram(app, request.Platform)
			})
		})
	}
	for _, id := range slices.Sorted(maps.Keys(others)) {
		m := others[id]
		if !isThere(m) || saved(m) {
			continue
		}
		if use, known := portable.ChooseCopy(home, m, rows); ofHome[id] || known && use.Files > 0 && !request.Flags.Share {
			inPart = append(inPart, id)
		} else {
			nothing = append(nothing, id)
		}
	}
	for _, m := range preferences {
		_, known := portable.ChooseCopy(home, m, rows)
		// One of which the copy is not known has its own warning, and an app that the person did not choose has none.
		if known || !isThere(m) && !request.Selection.active() {
			search = append(search, m)
		}
	}
	return nothing, inPart, portable.SettingsOfOtherCopies(home, rows, everything, search)
}

// missingWarning says in one warning of which apps a save has no settings, and of which only a part. from and
// where say which computer that is: for a capture this one.
func missingWarning(nothing, inPart []string, catalog map[string]*modules.Module, from, where string) []CommandWarning {
	var said []string
	if len(nothing) > 0 {
		said = append(said, fmt.Sprintf("The save has no settings of these apps %s: %s.", from, appNames(nothing, catalog)))
	}
	if len(inPart) > 0 {
		said = append(said, fmt.Sprintf("It has only a part of the settings of these apps: %s.", appNames(inPart, catalog)))
		if len(nothing) == 0 {
			said[0] = "The save" + strings.TrimPrefix(said[0], "It")
		}
	}
	if len(said) == 0 {
		return nil
	}
	said = append(said, "Endstate cannot save the missing ones on Linux. Copy what you need of them yourself"+where+". This list can lack an app that Endstate does not know.")
	return []CommandWarning{{Code: WarningSettingsFilesInPart, Message: strings.Join(said, " ")}}
}

// missingFromSave names the apps that a run brings from save and of which save, if it is from a computer with
// Linux, has no settings or only a part. capture names the same apps when it makes the save. chosen is what of
// the save --only takes, or the save. named has the modules that --only names without an app, and home the
// Home Manager part of a save that runs on this system.
func missingFromSave(save, chosen *manifest.Manifest, named map[string]bool, home *manifest.HomeManagerConfig, catalog map[string]*modules.Module) []CommandWarning {
	const linux = modules.PlatformLinux
	if save.CaptureOS != linux || len(chosen.Apps)+len(chosen.SourceInventory)+len(named) == 0 {
		return nil
	}
	packages := map[string]bool{}
	for _, app := range chosen.Apps {
		if identity := modules.PackageIdentity(linux, app.Driver, app.Refs[linux]); identity != "" {
			packages[identity] = true
		}
	}
	for manager, names := range chosen.SourceInventory {
		for _, name := range names {
			packages[modules.InventoryIdentity(manager, name)] = true
		}
	}
	catalog = hostCatalog(catalog, resolveRepoRootFn())
	programs, savedBy := map[string][]string{}, map[string][]string{} // the packages of a module, and the modules that save one
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		m := catalog[id]
		programs[id] = slices.DeleteFunc(m.ProgramIdentities(), func(identity string) bool { return !packages[identity] })
		if some, _ := m.SavesOn(linux); some {
			for _, identity := range programs[id] {
				savedBy[identity] = append(savedBy[identity], id)
			}
		}
	}
	saved := modulesOfHome(cmp.Or(home, save.DroppedHome), catalog)
	for _, id := range slices.Concat(modulesWithFiles(save), save.DroppedModules) {
		saved[modules.CurrentID(id)] = true
	}
	for _, item := range save.Staying {
		saved[modules.CurrentID(item.ModuleID)] = true
	}
	for _, setting := range save.Settings {
		saved[modules.CurrentID(setting.ModuleID)] = true
	}
	var nothing, inPart []string
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		m := catalog[id]
		if _, all := m.SavesOn(linux); all || len(programs[id]) == 0 && !named[id] {
			continue
		}
		// As in otherSettings, another module that saves the app answers for both.
		if m.SavedOn(linux) == nil && slices.ContainsFunc(programs[id], func(identity string) bool {
			return slices.ContainsFunc(savedBy[identity], func(other string) bool { return other != id })
		}) {
			continue
		}
		if saved[id] {
			inPart = append(inPart, id)
		} else {
			nothing = append(nothing, id)
		}
	}
	return missingWarning(nothing, inPart, catalog, "from the computer that it was made on", " from there")
}

// twoCopiesMessage says which of two copies of an app a save takes, for its preferences and its files. alone
// says that the other one has no settings.
func twoCopiesMessage(app string, used, beside manifest.App, alone bool) string {
	has := fmt.Sprintf("%[1]s is installed twice, and both copies have settings files. The save has the settings of %[2]s. Those of %[3]s stay on this computer.", app, copyName(used), copyName(beside))
	if alone {
		has = fmt.Sprintf("%[1]s is installed twice, and Endstate found settings only in %[2]s. The save has these.", app, copyName(used))
	}
	return fmt.Sprintf("%s If you use %s, uninstall %s and capture again.", has, copyName(beside), copyName(used))
}

// copyName names a copy of an app in a sentence.
func copyName(app manifest.App) string {
	if portable.IsFlatpak(app) {
		return "the Flatpak"
	}
	return cmp.Or(app.Copy.Name, "its Nix package")
}

// withCopiedFiles adds to planning the modules that copiedFiles placed.
func (planning *captureConfigPlanning) withCopiedFiles(placed map[string]*modules.Module) {
	for _, id := range slices.Sorted(maps.Keys(placed)) {
		planning.LegacyModules = append(planning.LegacyModules, placed[id])
		planning.Modules = append(planning.Modules, placed[id])
	}
	byID := func(a, b *modules.Module) int { return cmp.Compare(a.ID, b.ID) }
	slices.SortFunc(planning.LegacyModules, byID)
	slices.SortFunc(planning.Modules, byID)
}

// notYetSaid gives the warnings of more whose code said does not have for the same module.
func notYetSaid(said, more []CommandWarning) []CommandWarning {
	return slices.DeleteFunc(slices.Clone(more), func(w CommandWarning) bool {
		return slices.ContainsFunc(said, func(other CommandWarning) bool { return other.Code == w.Code && other.ModuleID == w.ModuleID })
	})
}
