// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// WarningSettingsFilesInPart names the apps of which a save can hold only some settings files, because
// their module knows the place of the others on Windows only.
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
	if len(forms) == 0 || request.ValidationContext != nil { // a validation run has an invented computer without a package manager
		return placed, waiting, nil
	}
	rows, hidden := request.Apps, error(nil)
	if request.Platform == modules.PlatformLinux && request.Copies != nil {
		rows, hidden = request.Copies.rowsOf(everything, rows, request.Inventory, request.Flags.Only != "", func(m *modules.Module) bool { return forms[m.ID] != nil })
	}
	if hidden != nil {
		warnings = append(warnings, packageQueryWarning(hidden, "Of an app that is installed as a Flatpak, this capture read only the settings files of the Flatpak. Check the package manager, then capture again."))
	}
	home, _ := os.UserHomeDir()
	inPart := []string{}
	for _, id := range slices.Sorted(maps.Keys(forms)) {
		m := forms[id]
		use, known := portable.CopyInUse{}, false
		if request.Platform == modules.PlatformLinux {
			use, known = portable.ChooseCopy(home, m, rows)
		}
		switch {
		case known:
			placed[id] = m.ReadFrom(func(declared string) string {
				place, _ := portable.FilePlace(m, use.App, request.Platform, declared)
				return cmp.Or(place, declared)
			})
			if use.Beside != nil {
				warnings = append(warnings, CommandWarning{Code: WarningTwoCopiesInstalled, ModuleID: id, Message: twoCopiesMessage(m.DisplayName, use.App, *use.Beside)})
			}
			if everything[id].HasFilesWithoutPlace(request.Platform) {
				inPart = append(inPart, id)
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
	if len(inPart) > 0 {
		warnings = append(warnings, CommandWarning{Code: WarningSettingsFilesInPart,
			Message: fmt.Sprintf("Of these apps, a save on %s holds only a part of the settings files: %s. Endstate knows the place of the other files on Windows only, so it cannot say which of them you have here. Copy what you need of them yourself.", systemName(request.Platform), appNames(inPart, everything))})
	}
	return placed, waiting, warnings
}

// twoCopiesMessage says which of two copies of an app a save takes, for its preferences and its files.
func twoCopiesMessage(app string, used, beside manifest.App) string {
	return fmt.Sprintf("%[1]s is installed twice, and both copies have settings files. The save has the settings of %[2]s. Those of %[3]s stay on this computer. To save them, uninstall %[2]s and capture again.", app, copyName(used), copyName(beside))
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
