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

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// WarningSettingsFilesInPart names the apps of which a save from Linux has no settings, or only a part. A
// capture gives it for the modules that can save the others on another system only. A command that opens the
// save gives it for each app that the capture named, for whatever reason.
const WarningSettingsFilesInPart = "settings_files_in_part"

// settingsAnswer is what a capture says about the settings files of the apps of this computer.
type settingsAnswer struct {
	warnings []CommandWarning
	missing  manifest.MissingSettings // the modules that warnings name
	here     map[string]bool          // the modules whose app is here, so that the capture has judged them
}

// copiedFiles takes out of catalog, off Windows, the modules of which only the files that they
// name a place for there are saved, and gives those whose app is here, each with the places of
// the copy whose files this save takes. portable.ChooseCopy decides it, for the preferences too.
//
// A module whose app is here only in a copy with unknown places leaves catalog for good, so an
// update keeps what the earlier save has of it. waiting has the others without an app.
func copiedFiles(request captureConfigFinalizeRequest, everything, catalog map[string]*modules.Module) (placed, waiting map[string]*modules.Module, answer settingsAnswer) {
	placed, waiting = map[string]*modules.Module{}, map[string]*modules.Module{}
	forms := map[string]*modules.Module{}
	for id, m := range catalog {
		if m.IsSavedOn() {
			forms[id] = m
		}
	}
	maps.DeleteFunc(catalog, func(id string, _ *modules.Module) bool { return forms[id] != nil })
	if request.Platform != modules.PlatformLinux || request.ValidationContext != nil { // a validation run has an invented computer without a package manager
		return placed, waiting, answer
	}
	rows, hidden := request.Apps, error(nil)
	if len(forms) > 0 && request.Copies != nil {
		rows, hidden = request.Copies.rowsOf(everything, rows, request.Inventory, request.Flags.Only != "", func(m *modules.Module) bool { return forms[m.ID] != nil })
	}
	if hidden != nil {
		answer.warnings = append(answer.warnings, packageQueryWarning(hidden, "Of an app that is installed as a Flatpak, this capture read only the settings files of the Flatpak. Check the package manager, then capture again."))
	}
	home, _ := os.UserHomeDir()
	ofHome := modulesOfHome(request.Home, everything)
	var nothing, inPart, unnamed []string // unnamed are those that have a warning of their own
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
				answer.warnings = append(answer.warnings, CommandWarning{Code: WarningTwoCopiesInstalled, ModuleID: id, Message: twoCopiesMessage(m.DisplayName, use.App, *use.Beside, use.Alone)})
				if !use.Alone {
					answer.missing.Some = append(answer.missing.Some, id)
				}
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
			answer.warnings, unnamed = append(answer.warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id, Message: fmt.Sprintf(why, m.DisplayName)}), append(unnamed, id)
		default:
			waiting[id] = m
			if slices.Contains(request.Selection.moduleIDs, id) {
				answer.warnings, unnamed = append(answer.warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
					Message: fmt.Sprintf("None of the apps of this save is a copy of %[1]s that Endstate knows, so the save has no settings files of %[1]s from this computer. If Endstate lists %[1]s, choose it too. Otherwise copy the files yourself.", m.DisplayName)}), append(unnamed, id)
			}
		}
	}
	// An app in none of the two has its own warning above. A known copy can be there unused, so it ends no search.
	search := slices.AppendSeq(slices.Collect(maps.Values(placed)), maps.Values(waiting))
	search = slices.DeleteFunc(search, func(m *modules.Module) bool {
		return waiting[m.ID] != nil && slices.Contains(request.Selection.moduleIDs, m.ID) // and so has this one
	})
	none, part, others, here := otherSettings(request, everything, forms, ofHome, search, rows, home)
	nothing, inPart = append(nothing, none...), append(inPart, part...)
	answer.warnings = append(answer.warnings, missingWarning(nothing, inPart, everything, false)...)
	if len(others) > 0 {
		answer.warnings = append(answer.warnings, CommandWarning{Code: "setting_owner_unavailable",
			Message: fmt.Sprintf("Endstate found settings of these apps that are not in the save: %s. No installed copy that Endstate knows reads these files. They can belong to another copy, such as a snap or an AppImage, or to one that is gone. If you use them, copy them yourself.", appNames(others, everything))})
	}
	answer.missing.Merge(manifest.MissingSettings{All: slices.Concat(nothing, unnamed, others), Some: inPart})
	answer.here = here
	return placed, waiting, answer
}

// otherSettings answers for the modules that carry settings and that forms, the modules with files for this
// system, does not have: of which apps of the save it has no settings, and of which only a part, the
// preferences. elsewhere has those of all modules, with the ones of search, that have settings on this computer
// which no known copy of their app reads. here has each module whose app is installed.
func otherSettings(request captureConfigFinalizeRequest, everything, forms map[string]*modules.Module, ofHome map[string]bool, search []*modules.Module, rows []manifest.App, home string) (nothing, inPart, elsewhere []string, here map[string]bool) {
	others, here := map[string]*modules.Module{}, map[string]bool{} // those with something that this save cannot have
	var preferences []*modules.Module                               // those with preferences only
	saving := slices.Collect(maps.Values(forms))
	kept := request.Flags.owners.files(request.Flags.exclusion.kept(everything))
	for id, m := range kept {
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
	for id, m := range kept {
		if isThere(m) {
			here[id] = true
		}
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
		if !here[id] || saved(m) {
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
		if known || !here[m.ID] && !request.Selection.active() {
			search = append(search, m)
		}
	}
	return nothing, inPart, portable.SettingsOfOtherCopies(home, rows, everything, search), here
}

// missingWarning says in one warning of which apps a save has no settings, and of which only a part. opened
// says that the save comes from a capture before this command, which can have left them for any reason.
func missingWarning(nothing, inPart []string, catalog map[string]*modules.Module, opened bool) []CommandWarning {
	from, next := "from this computer", "Endstate cannot save the missing ones on Linux. Copy what you need of them yourself."
	if opened {
		from, next = "from the computer that it was made on", "The capture on Linux did not save the missing ones. Copy what you need of them yourself from there."
	}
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
	said = append(said, next+" This list can lack an app that Endstate does not know.")
	return []CommandWarning{{Code: WarningSettingsFilesInPart, Message: strings.Join(said, " ")}}
}

// noteMissing gives the step of a capture on Linux that writes into the new save which apps its answer names as
// without their settings, or with a part. So each command that opens the save can name them again. prepared has
// what the copies and the folders say, the save what the preferences say, and the step gets what could not be
// read. It is nil where a save has no such list.
func (request captureConfigFinalizeRequest) noteMissing(prepared *captureConfigPreparation) func(*manifest.Manifest, *bundle.CaptureBundleResult) {
	catalog := prepared.Everything
	if request.Platform != modules.PlatformLinux || request.ValidationContext != nil || len(catalog) == 0 {
		return nil
	}
	return func(save *manifest.Manifest, found *bundle.CaptureBundleResult) {
		rows, _, _, _, _ := buildCaptureModuleResults(prepared.Planning, found, buildCaptureConfigSummary(prepared.Planning, found).ConfigSets)
		lost := request.Flags.unsaved(lostSettings(rows, found.Diagnostics))
		delete(lost, "") // a module file without an ID
		noted := &manifest.MissingSettings{All: slices.Concat(slices.Collect(maps.Keys(lost)), request.stillMissing(save, prepared))}
		noted.Merge(prepared.Missing)
		if save.MissingSettings != nil {
			noted.Merge(*save.MissingSettings)
		}
		if request.Flags.Portable { // it has the preferences only, and its answer says nothing of the files
			noted.Merge(missingByCatalog(save, save, nil, save.HomeManager, catalog))
		}
		// The save can have settings of an app that the answer names all the same: of its known copy, or
		// those that an update keeps.
		saved := modulesInSave(save, save.HomeManager, catalog)
		noted.Merge(manifest.MissingSettings{Some: matching(noted.All, func(id string) bool { return saved[id] })})
		save.MissingSettings = noted
	}
}

// stillMissing gives the modules that the save before an update named, and that this run cannot judge, because
// their app is not here or --only does not name it. Without --only, and on the computer of that save, they
// count only while the save holds their app.
func (request captureConfigFinalizeRequest) stillMissing(save *manifest.Manifest, prepared *captureConfigPreparation) (ids []string) {
	if request.Keep == nil || request.Keep.earlier == nil {
		return nil
	}
	earlier, packages := request.Keep.earlier, packagesOf(save)
	sameComputer := earlier.ComputerID != "" && earlier.ComputerID == save.ComputerID
	was := missingSettingsOf(earlier, earlier, nil, earlier.HomeManager, prepared.Everything)
	return matching(slices.Concat(was.All, was.Some), func(id string) bool {
		return !prepared.Here[id] && !request.Flags.exclusion.modules[id] && !slices.Contains(request.Selection.moduleIDs, id) &&
			(request.Selection.active() || !sameComputer || hasProgram(packages, prepared.Everything[id]))
	})
}

// missingFromSave names the apps of which save, if it is from a computer with Linux, has no settings or only a
// part. The capture named the same apps when it made the save. chosen is what of the save --only takes, or the
// save. only is nil without --only. home is the Home Manager part of a save that runs on this system.
func missingFromSave(save, chosen *manifest.Manifest, only *onlySettings, home *manifest.HomeManagerConfig, catalog map[string]*modules.Module) []CommandWarning {
	if save.CaptureOS != modules.PlatformLinux {
		return nil
	}
	if save.MissingSettings == nil && len(chosen.Apps)+len(chosen.SourceInventory) == 0 && (only == nil || len(only.named) == 0) {
		return nil // no need of the catalogue
	}
	catalog = hostCatalog(catalog, resolveRepoRootFn())
	missing := missingSettingsOf(save, chosen, only, home, catalog)
	return missingWarning(missing.All, missing.Some, catalog, true)
}

// missingSettingsOf gives these modules. A save says them itself, in the list that noteMissing wrote, and the
// catalogue only names them. It decides for a save without the list, which an older Endstate or capture
// --sanitize made, and it can then miss an app that the capture named.
func missingSettingsOf(save, chosen *manifest.Manifest, only *onlySettings, home *manifest.HomeManagerConfig, catalog map[string]*modules.Module) (missing manifest.MissingSettings) {
	var named map[string]bool // the modules that --only names without an app
	if only != nil {
		named = only.named
	}
	if save.MissingSettings == nil {
		return missingByCatalog(save, chosen, named, home, catalog)
	}
	packages := packagesOf(chosen)
	known := func(ids []string) (current []string) {
		for _, id := range ids {
			id = modules.CurrentID(id)
			// Only the names of the catalogue come into an answer. The settings of a module can come with an app
			// that no package shows as its program, such as one that only has its name.
			if m := catalog[id]; m != nil && (only == nil || only.modules[id] || hasProgram(packages, m)) {
				current = append(current, id)
			}
		}
		return current
	}
	missing.Merge(manifest.MissingSettings{All: known(save.MissingSettings.All), Some: known(save.MissingSettings.Some)})
	if save.MissingSettings.Partly {
		missing.Merge(missingByCatalog(save, chosen, named, home, catalog))
	}
	return missing
}

// missingWithAdded gives the list missingSettings of save for a command that adds apps, and packages by their
// manager, to it after its capture. So the names of these apps come along. What the command takes from another
// save, from, has the names of that save. from is nil for apps that are new on this computer. The catalogue then
// names those that a capture would name for a lack in their module. It names none of which save has a package
// already: the capture has judged that app, and the person can have left out its settings.
//
// It gives nil when the list stays as it is, and for a save without a list. That one stays without, and so does
// one with an included file without a list: when it opens, the catalogue decides for all of it.
func missingWithAdded(save, from *manifest.Manifest, apps []manifest.App, packages map[string][]string) *manifest.MissingSettings {
	if save.MissingSettings == nil || save.MissingSettings.Partly || len(apps)+len(packages) == 0 {
		return nil
	}
	added := &manifest.Manifest{Apps: apps, SourceInventory: map[string][]string{}}
	maps.Copy(added.SourceInventory, packages)
	for _, app := range apps {
		for manager, names := range app.Equivalents { // the app has one of these, and no list of save names it yet
			added.SourceInventory[manager] = slices.Concat(added.SourceInventory[manager], names)
		}
	}
	catalog, had, brought := hostCatalog(nil, resolveRepoRootFn()), packagesOf(save), packagesOf(added)
	maps.DeleteFunc(brought, func(identity string, _ bool) bool { return had[identity] })
	var names manifest.MissingSettings
	if from != nil {
		names = missingSettingsOf(from, added, &onlySettings{}, from.HomeManager, catalog)
	} else {
		names = missingByCatalog(save, added, nil, save.HomeManager, catalog)
	}
	ids := matching(slices.Concat(names.All, names.Some), func(id string) bool {
		return hasProgram(brought, catalog[id]) && (from != nil || !hasProgram(had, catalog[id]))
	})
	if len(ids) == 0 {
		return nil
	}
	// The settings of an app do not come along, so save itself says whether it has a part of them.
	saved := modulesInSave(save, save.HomeManager, catalog)
	list := &manifest.MissingSettings{All: ids, Some: matching(ids, func(id string) bool { return saved[id] })}
	list.Merge(*save.MissingSettings)
	return list
}

// missingByCatalog gives the modules of the apps of chosen that carry settings which no save from Linux has. As
// in a capture, they count also when nobody has such settings.
func missingByCatalog(save, chosen *manifest.Manifest, named map[string]bool, home *manifest.HomeManagerConfig, catalog map[string]*modules.Module) (missing manifest.MissingSettings) {
	const linux = modules.PlatformLinux
	packages := packagesOf(chosen)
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
	saved := modulesInSave(save, home, catalog)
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
			missing.Some = append(missing.Some, id)
		} else {
			missing.All = append(missing.All, id)
		}
	}
	return missing
}

// packagesOf gives the packages on Linux of the apps of save, as ProgramIdentities has them.
func packagesOf(save *manifest.Manifest) map[string]bool {
	packages := map[string]bool{}
	for _, app := range save.Apps {
		packages[modules.PackageIdentity(modules.PlatformLinux, app.Driver, app.Refs[modules.PlatformLinux])] = true
	}
	for manager, names := range save.SourceInventory {
		for _, name := range names {
			packages[modules.InventoryIdentity(manager, name)] = true
		}
	}
	delete(packages, "") // of an app without a package
	return packages
}

func hasProgram(packages map[string]bool, m *modules.Module) bool {
	return m != nil && slices.ContainsFunc(m.ProgramIdentities(), func(identity string) bool { return packages[identity] })
}

// modulesInSave gives the modules of which save has settings, in whichever part of it. home is its Home Manager
// part, or nil when the save is for another system.
func modulesInSave(save *manifest.Manifest, home *manifest.HomeManagerConfig, catalog map[string]*modules.Module) map[string]bool {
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
	return saved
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
