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
// because their module knows the place of the others on another system only.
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
			if _, all := everything[id].SavesOn(request.Platform); !all && use.Files > 0 {
				inPart = append(inPart, id)
			} else if !all {
				nothing = append(nothing, id)
			}
		case slices.ContainsFunc(rows, func(app manifest.App) bool { return app.Installed && m.Names(app, request.Platform) }):
			warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
				Message: fmt.Sprintf("%[1]s is installed, and Endstate does not know which copy of it is in use, so this save has no settings files of %[1]s from this computer.", m.DisplayName)})
		default:
			waiting[id] = m
			if slices.Contains(request.Selection.moduleIDs, id) {
				warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id,
					Message: fmt.Sprintf("Endstate found no package of %[1]s that it knows on this computer, so this save has no settings files of %[1]s from it.", m.DisplayName)})
			}
		}
	}
	none, part, without := otherSettings(request, everything, forms, waiting, rows, home)
	if message := missingMessage(append(nothing, none...), append(inPart, part...), everything); message != "" {
		warnings = append(warnings, CommandWarning{Code: WarningSettingsFilesInPart, Message: message})
	}
	if len(without) > 0 {
		warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable",
			Message: fmt.Sprintf("Endstate found settings of these apps: %s. The save has no package of them that Endstate knows, so their settings are not in it. Copy them yourself, or install such a package and save again.", appNames(without, everything))})
	}
	return placed, waiting, warnings
}

// otherSettings answers for the modules that carry settings and that forms, the modules with files for this
// system, does not have: of which apps of the save it has no settings, and of which only a part, the
// preferences. without has the modules, those of waiting too, with settings on this computer and no app in the
// save.
func otherSettings(request captureConfigFinalizeRequest, everything, forms, waiting map[string]*modules.Module, rows []manifest.App, home string) (nothing, inPart, without []string) {
	others := map[string]*modules.Module{} // those with something that this save cannot have
	search, saving := slices.Collect(maps.Values(waiting)), slices.Collect(maps.Values(forms))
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
		if some && !request.Selection.active() && !request.Flags.Share { // a file for others has no preferences
			search = append(search, m)
		}
	}
	if request.Copies != nil {
		more, _ := request.Copies.rowsOf(everything, request.Apps, request.Inventory, request.Flags.Only != "", func(m *modules.Module) bool {
			return forms[m.ID] == nil && (others[m.ID] != nil || slices.Contains(search, m))
		})
		rows = append(slices.Clone(rows), more...)
	}
	isThere := func(m *modules.Module) bool {
		return slices.ContainsFunc(rows, func(app manifest.App) bool { return app.Installed && m.Names(app, request.Platform) })
	}
	// Two modules can describe one app, each for its own versions. The one that saves it here answers for both.
	elsewhere := func(m *modules.Module) bool {
		return slices.ContainsFunc(rows, func(app manifest.App) bool {
			return app.Installed && m.Names(app, request.Platform) && slices.ContainsFunc(saving, func(other *modules.Module) bool {
				return other.ID != m.ID && other.Names(app, request.Platform)
			})
		})
	}
	for _, id := range slices.Sorted(maps.Keys(others)) {
		m := others[id]
		if !isThere(m) || elsewhere(m) {
			continue
		}
		if use, known := portable.ChooseCopy(home, m, rows); known && use.Files > 0 && !request.Flags.Share {
			inPart = append(inPart, id)
		} else {
			nothing = append(nothing, id)
		}
	}
	search = slices.DeleteFunc(search, func(m *modules.Module) bool {
		return isThere(m) || slices.Contains(request.Selection.moduleIDs, m.ID) // one that the person named has its own warning
	})
	return nothing, inPart, portable.SettingsWithoutApp(home, rows, everything, search)
}

// missingMessage says of which apps a save has no settings, and of which only a part.
func missingMessage(nothing, inPart []string, catalog map[string]*modules.Module) string {
	var said []string
	if len(nothing) > 0 {
		said = append(said, fmt.Sprintf("The save has no settings of these apps from this computer: %s.", appNames(nothing, catalog)))
	}
	if len(inPart) > 0 {
		said = append(said, fmt.Sprintf("It has only a part of the settings of these apps: %s.", appNames(inPart, catalog)))
		if len(nothing) == 0 {
			said[0] = "The save" + strings.TrimPrefix(said[0], "It")
		}
	}
	if len(said) == 0 {
		return ""
	}
	return strings.Join(said, " ") + " Endstate does not know where the missing ones are on Linux. Copy what you need of them yourself."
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
