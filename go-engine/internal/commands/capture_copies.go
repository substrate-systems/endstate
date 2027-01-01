// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// copiedFiles takes out of catalog, off Windows, the modules of which only the files that they
// name a place for there are saved, and gives those whose app is here, each with the places of
// the copy whose files this save takes. The copy follows the rule for preferences: the one with
// more of the files, and the Flatpak before another one that has as many.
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
	for _, id := range slices.Sorted(maps.Keys(forms)) {
		m := forms[id]
		var best *modules.Module
		var chosen, other manifest.App
		named, beside, most := false, false, 0
		for _, app := range rows {
			if !app.Installed || !m.Names(app, request.Platform) {
				continue
			}
			named = true
			known := true
			moved := m.ReadFrom(func(declared string) string {
				place, ok := portable.FilePlace(m, app, request.Platform, declared)
				known = known && ok
				return cmp.Or(place, declared)
			})
			if !known {
				continue
			}
			there := filesThere(moved)
			if best == nil || there > most || there == most && portable.IsFlatpak(app) && !portable.IsFlatpak(chosen) {
				if best != nil && most > 0 && !sameSources(best, moved) {
					beside, other = true, chosen
				}
				best, chosen, most = moved, app, there
			} else if there > 0 && !sameSources(best, moved) {
				beside, other = true, app
			}
		}
		switch {
		case best != nil:
			placed[id] = best
			if beside {
				warnings = append(warnings, CommandWarning{Code: WarningTwoCopiesInstalled, ModuleID: id,
					Message: fmt.Sprintf("%s is installed twice, and both copies have settings files. This save has the files of %s. Those of %s stay behind.", m.DisplayName, copyName(chosen), copyName(other))})
			}
		case named:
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
	return placed, waiting, warnings
}

// copyName names a copy of an app in a sentence.
func copyName(app manifest.App) string {
	if portable.IsFlatpak(app) {
		return "the Flatpak"
	}
	return cmp.Or(app.Copy.Name, "the other package")
}

// filesThere counts the files and folders of m that this computer has.
func filesThere(m *modules.Module) (count int) {
	for _, file := range m.Capture.Files {
		place, err := config.ResolveHostEnginePath(homeCoordinate(file.Source))
		if err != nil {
			continue
		}
		if _, err := os.Lstat(place); err == nil {
			count++
		}
	}
	return count
}

// homeCoordinate writes a place below "~/" with the coordinate for the home folder.
func homeCoordinate(place string) string {
	if len(place) > 2 && place[:2] == "~/" {
		return "${home}/" + place[2:]
	}
	return place
}

func sameSources(a, b *modules.Module) bool {
	return slices.EqualFunc(a.Capture.Files, b.Capture.Files, func(x, y modules.CaptureFile) bool { return x.Source == y.Source })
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
