// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// takeSaved gives mf a restore entry for each saved file that the catalogue names a place for on
// goos, whatever system it is from, and names everything else of another system in mf.Staying. The
// save says only which file belongs to which module. The type, the place and the options of the entry
// come from the catalogue, and the file lies in the folder that the save keeps for the module. On
// Windows, a file from Windows runs as the save has it.
//
// Which system a file is from is decided for each entry (originOf). A save that names goos, or no
// system, can have entries of Windows too: an older one names none, and an update keeps them.
func takeSaved(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string, setup *restoreEntryOwners) {
	saved, at := mf.Elsewhere, []int(nil)
	if saved == nil {
		if _, at = byCatalogue(mf, catalog, goos); len(at) == 0 {
			return
		}
		mf.Restore = eachOnce(mf.Restore, goos)
		saved, at = byCatalogue(mf, catalog, goos)
	} else {
		once := *saved
		once.Restore = eachOnce(saved.Restore, mf.CaptureOS)
		saved = &once
	}
	mf.Elsewhere = nil
	unread := setup.unread(mf, saved, catalog, goos, at == nil)
	comes, brought := map[string]bool{}, map[[2]string]bool{}             // modules, and saved files of a module
	all, gone := setup.take(mf, saved, at, catalog, goos), map[int]bool{} // entries of mf from goos itself that stay
	for i, taken := range all {
		if entry := saved.Restore[i]; taken.entry != nil {
			brought[[2]string{entry.FromModule, entryInSave(entry)}] = true
		}
	}
	for i, taken := range all {
		entry := saved.Restore[i]
		if taken.entry != nil {
			comes[entry.FromModule] = true
			if at == nil {
				mf.Restore = append(mf.Restore, *taken.entry)
			} else {
				mf.Restore[at[i]] = *taken.entry
			}
		} else if at != nil && originOf(entry, goos) == goos {
			gone[at[i]] = true // ProjectConfigForHost takes out those of Windows
		}
		if entry.Type == "delete-glob" || setup.lacks(entry) { // which have nothing in the save
			continue
		}
		for _, item := range taken.stays {
			if brought[[2]string{item.ModuleID, item.Path}] { // for a second place on Windows
				continue
			}
			// ProjectConfigForHost brings what the module has in a list of its own for goos.
			if at == nil || !listedOn(catalog[entry.FromModule], goos, item.Path, bundle.SavedFolder(saved, entry.FromModule)) {
				mf.Staying = append(mf.Staying, item)
			}
		}
	}
	mf.Staying = append(mf.Staying, unread...)
	if len(gone) > 0 {
		var left []manifest.RestoreEntry
		stays := map[string]bool{} // modules
		for i, entry := range mf.Restore {
			if gone[i] {
				stays[entry.FromModule] = true
			} else {
				left = append(left, entry)
			}
		}
		for _, entry := range left {
			delete(stays, entry.FromModule)
		}
		mf.Restore = left
		mf.LegacyConfigLanes = slices.DeleteFunc(slices.Clone(mf.LegacyConfigLanes), func(lane manifest.LegacyConfigLane) bool { return stays[lane.ModuleID] })
	}
	desktop := setup.takeDesktopValues(mf, saved, catalog, goos)
	if at == nil {
		for _, lane := range saved.LegacyConfigLanes {
			if comes[lane.ModuleID] {
				mf.LegacyConfigLanes = append(mf.LegacyConfigLanes, lane)
			}
		}
		for _, id := range desktop { // as a config set, which no lane has
			comes[id] = true
		}
		for _, set := range saved.ConfigCaptures {
			if hasSavedGenerationMapping(set, catalog[set.ModuleID], goos) {
				mf.ConfigCaptures = append(mf.ConfigCaptures, set)
				comes[set.ModuleID] = true
				continue
			}
			reason := manifest.StaysNoPlace
			if len(catalog) == 0 {
				reason = manifest.StaysNotCompared
			}
			mf.Staying = append(mf.Staying, manifest.Staying{ModuleID: set.ModuleID, Path: bundle.PortableSource(set.PayloadRoot), Reason: reason})
		}
		mf.DroppedModules = slices.DeleteFunc(slices.Clone(mf.DroppedModules), func(id string) bool { return comes[id] })
		mf.DroppedChecks = saved.HomeManager || bundle.HasOwnChecks(saved.Verify, catalog)
	}
	sayWhatStays(mf.Staying, catalog, goos)
}

// hasSavedGenerationMapping admits a saved set to the current catalogue planner.
func hasSavedGenerationMapping(set manifest.ConfigCapture, module *modules.Module, goos string) bool {
	variant := module.PlatformFor(goos)
	if variant == nil {
		return false
	}
	platform := set.SourcePlatform
	if set.CaptureModule.SchemaVersion == 2 {
		platform = modules.PlatformWindows
	}
	return slices.ContainsFunc(variant.Mappings, func(mapping modules.PlatformMappingDef) bool {
		return mapping.AcceptsSource(platform, set.ConfigSetID, set.SourceGeneration, set.SourceGenerationFingerprint)
	})
}

// unread names what saved has in the folder of a module and no entry reads, such as the list of
// the extensions of an editor. all asks for every module, also for one without an entry.
func (o *restoreEntryOwners) unread(mf *manifest.Manifest, saved *manifest.SavedElsewhere, catalog map[string]*modules.Module, goos string, all bool) (stays []manifest.Staying) {
	owners, read, readBelow := map[string]string{}, map[string]bool{}, map[string]bool{}
	for id := range catalog {
		if all || slices.ContainsFunc(saved.Restore, func(entry manifest.RestoreEntry) bool { return entry.FromModule == id }) {
			owners[bundle.SavedFolder(saved, id)] = id
		}
	}
	for _, entry := range slices.Concat(mf.Restore, saved.Restore) {
		read[bundle.PortableSource(entry.Source)] = true
	}
	for _, set := range slices.Concat(mf.ConfigCaptures, saved.ConfigCaptures) {
		read[bundle.PortableSource(set.PayloadRoot)] = true
	}
	for source := range read {
		if parts := strings.SplitN(source, "/", 4); len(parts) >= 3 {
			readBelow[strings.Join(parts[:3], "/")] = true
		}
	}
	found := map[string]string{}
	o.filesOf("configs", func(inside string, _ int64) bool {
		name, _, _ := strings.Cut(inside, "/")
		folder := "configs/" + name
		id, item := owners[folder], "configs/"+inside
		if id == "" || listedOn(catalog[id], goos, item, folder) {
			return true
		}
		for at := item; at != "."; at = path.Dir(at) {
			if read[at] {
				return true
			}
		}
		found[item] = id
		return true
	})
	for _, item := range slices.Sorted(maps.Keys(found)) {
		id := found[item]
		// A folder below that of the module is one item, when no entry reads a part of it.
		if parts := strings.SplitN(item, "/", 4); len(parts) == 4 {
			if whole := strings.Join(parts[:3], "/"); !readBelow[whole] {
				item = whole
			}
		}
		if len(stays) == 0 || stays[len(stays)-1].Path != item {
			stays = append(stays, manifest.Staying{ModuleID: id, Path: item, Reason: manifest.StaysNoPlace})
		}
	}
	return stays
}

// byCatalogue gives the entries of mf, a save that runs on goos as it is, whose place the catalogue
// decides, and the index of each in mf: those of modules that are from Windows, and those of goos
// itself at a place that an across entry names.
func byCatalogue(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) (*manifest.SavedElsewhere, []int) {
	if goos == "" || goos == modules.PlatformWindows {
		return nil, nil
	}
	saved := &manifest.SavedElsewhere{Version: mf.Version, ConfigCaptures: mf.ConfigCaptures, LegacyConfigLanes: mf.LegacyConfigLanes}
	var at []int
	for i, entry := range mf.Restore {
		if entry.FromModule != "" && (originOf(entry, goos) == modules.PlatformWindows || atCrossing(entry, catalog[entry.FromModule], goos)) {
			saved.Restore, at = append(saved.Restore, entry), append(at, i)
		}
	}
	return saved, at
}

// atCrossing reports whether entry writes to a place that an across entry of module names for goos.
func atCrossing(entry manifest.RestoreEntry, module *modules.Module, goos string) bool {
	return slices.ContainsFunc(module.Crossings(goos), func(crossing modules.Crossing) bool {
		return modules.SameTargetText(goos, crossing.On(goos), modules.RestoreDef{Type: entry.Type, Target: entry.Target})
	})
}

// eachOnce gives entries without a second entry from Windows for the same file and place of a
// module. Its file comes with the first one, so nothing of it stays. named is the system for an
// entry that does not say its own.
func eachOnce(entries []manifest.RestoreEntry, named string) []manifest.RestoreEntry {
	seen := map[[4]string]bool{}
	return slices.DeleteFunc(slices.Clone(entries), func(entry manifest.RestoreEntry) bool {
		if entry.FromModule == "" || originOf(entry, named) != modules.PlatformWindows {
			return false
		}
		place := modules.TargetText(modules.PlatformWindows, modules.RestoreDef{Type: entry.Type, Target: entry.Target, Key: entry.Key, ValueName: entry.ValueName})
		key := [4]string{entry.FromModule, entry.Type, bundle.PortableSource(entry.Source), place}
		again := seen[key]
		seen[key] = true
		return again
	})
}

// leftToApply takes out of mf the entries that takeSaved brought, and says which apps they are of. Their place depends on the copy of the app that is here, and restore
// looks at no app. command is the one that brings them. The answer of restore has no staying, so
// it counts here what stays of a save from another system and belongs to no app, and it names an app
// of a save from goos of which nothing comes.
func leftToApply(mf *manifest.Manifest, catalog map[string]*modules.Module, restoreFilter, goos, command string) (warnings []CommandWarning) {
	from := map[string]bool{}
	filter, left, kept := parseConfigRestoreFilter(restoreFilter), map[string]bool{}, map[string]bool{}
	mf.Restore = slices.DeleteFunc(slices.Clone(mf.Restore), func(entry manifest.RestoreEntry) bool {
		if entry.Place != "" {
			left[entry.FromModule], from[systemName(entry.From)] = true, true
			return true
		}
		kept[entry.FromModule] = true
		return false
	})
	mf.LegacyConfigLanes = slices.DeleteFunc(slices.Clone(mf.LegacyConfigLanes), func(lane manifest.LegacyConfigLane) bool {
		return left[lane.ModuleID] && !kept[lane.ModuleID]
	})
	maps.DeleteFunc(left, func(id string, _ bool) bool { return !configRestoreFilterIncludes(filter, id) })
	own := 0
	for _, item := range mf.Staying {
		if mf.DroppedConfig && item.ModuleID == "" {
			own++
		}
	}
	if own > 0 && !leavesOutManifestEntries(restoreFilter) {
		warnings = append(warnings, CommandWarning{
			Code:    WarningConfigNotCarried,
			Message: fmt.Sprintf("Entries of the setup that are for the old computer, belong to no app and do not come to %s: %d.", systemName(goos), own),
		})
	}
	if !mf.DroppedConfig {
		gone := map[string]bool{}
		for _, item := range mf.Staying {
			if id := item.ModuleID; id != "" && item.Reason != manifest.StaysKeptOnly && !left[id] && !kept[id] && !slices.Contains(mf.DroppedModules, id) && configRestoreFilterIncludes(filter, id) {
				gone[id] = true
			}
		}
		if len(gone) > 0 {
			warnings = append(warnings, notCarriedWarning(slices.Collect(maps.Keys(gone)), catalog, goos))
		}
	}
	if len(left) == 0 {
		return warnings
	}
	return append(warnings, CommandWarning{
		Code: WarningConfigNotCarried,
		Message: fmt.Sprintf("restore does not look which apps are on this computer, so it does not write the settings files from %s of %s. %s finds the app and brings them to %s.",
			strings.Join(slices.Sorted(maps.Keys(from)), " and "), appNames(slices.Collect(maps.Keys(left)), catalog), command, systemName(goos)),
		TerminalHint: map[string]string{
			"apply":   "Use apply --enable-restore. It also installs the apps of the setup.",
			"rebuild": "Use rebuild --from with this save, and --confirm. It also installs the apps of the save.",
		}[command],
	})
}

// originOf gives the system that a saved entry is from: Windows for what only Windows has, and
// otherwise the one that the save names.
func originOf(entry manifest.RestoreEntry, named string) string {
	if modules.WindowsOnlyRestore(entry.Type, entry.Source, entry.Target) {
		return modules.PlatformWindows
	}
	return named
}

// listedOn reports whether the list that m has for goos reads what the save has at saved, or
// something in it, from folder, the one that the save keeps for m.
func listedOn(m *modules.Module, goos, saved, folder string) bool {
	platform := m.PlatformFor(goos)
	return platform != nil && slices.ContainsFunc(platform.Restore, func(listed modules.RestoreDef) bool {
		read := bundle.PortableSource(bundle.SavedSource(listed.Source, folder))
		return within(read, saved) || within(saved, read)
	})
}

// within reports whether the path at of a save is folder, or lies in it.
func within(folder, at string) bool { return strings.HasPrefix(at+"/", folder+"/") }

// noteKeptOnly checks the saved payload before setup narrows the restore list, and
// leaves the kept-only files out of that list.
// The caller can reuse the catalogue to name other saved settings.
func (o *restoreEntryOwners) noteKeptOnly(mf *manifest.Manifest, repoRoot string) map[string]*modules.Module {
	ids := slices.Concat(modulesWithFiles(mf), mf.DroppedModules)
	if len(ids)+len(mf.Restore) == 0 {
		return o.catalog
	}
	catalog := hostCatalog(o.catalog, repoRoot)
	saved := mf.Elsewhere
	if saved == nil {
		saved = &manifest.SavedElsewhere{Version: mf.Version, ConfigCaptures: mf.ConfigCaptures, LegacyConfigLanes: mf.LegacyConfigLanes}
	}
	seen := map[string]bool{}
	for _, id := range append(ids, leaveKeptOnly(mf, catalog)...) {
		module := catalog[id]
		if seen[id] || module == nil || len(module.KeptOnly) == 0 {
			continue
		}
		seen[id] = true
		if root := bundle.SavedFolder(saved, id); root != "" {
			for _, rule := range module.KeptOnly {
				o.noteKeptOnlyFolder(mf, id, bundle.KeptOnlyFolder(root, rule), rule)
			}
		}
	}
	return catalog
}

// leaveKeptOnly makes what each module only keeps an exclude of its entries in mf, also for a
// setup that does not say so, and gives the module of each entry. It adds to each entry what its
// module's rule for a login gives (see ofLoginRule). Every command that restores passes here. An entry that is
// such a file itself goes, and so does a lane left without entries.
func leaveKeptOnly(mf *manifest.Manifest, catalog map[string]*modules.Module) (ids []string) {
	var entries []manifest.RestoreEntry
	gone, lanes := map[string]bool{}, map[string]bool{}
	for _, entry := range mf.Restore {
		id := resolveRestoreEntryModule(entry, catalog)
		ids = append(ids, id)
		entry, restores := bundle.WithoutKeptOnly(entry, catalog[id])
		if !restores {
			gone[entry.LegacyCaptureID] = true
			continue
		}
		entry.LookFirst, entry.AsSaved = ofLoginRule(entry, catalog[id])
		entries, lanes[entry.LegacyCaptureID] = append(entries, entry), true
	}
	mf.Restore = entries
	mf.LegacyConfigLanes = slices.DeleteFunc(slices.Clone(mf.LegacyConfigLanes), func(lane manifest.LegacyConfigLane) bool {
		return gone[lane.CaptureID] && !lanes[lane.CaptureID]
	})
	return ids
}

func (o *restoreEntryOwners) noteKeptOnlyFolder(mf *manifest.Manifest, id, folder string, rule modules.KeptOnlyDef) {
	o.filesOf(folder, func(relative string, _ int64) bool {
		file := path.Join(folder, relative)
		if _, matched := bundle.KeptOnlyRelative(folder, file, rule); !matched {
			return true
		}
		mf.Staying = append(mf.Staying, manifest.Staying{
			ModuleID: id, Path: file, Reason: manifest.StaysKeptOnly, Message: strings.ReplaceAll(rule.Setup, "{path}", modules.Quoted(folder)),
		})
		return false // the same notice covers every matching file in this folder
	})
}

// takenEntry is what becomes of one saved entry: the entry for this system, if one of its files
// comes, and what of it stays.
type takenEntry struct {
	entry *manifest.RestoreEntry
	stays []manifest.Staying
}

// stay names all of entry as staying.
func (t *takenEntry) stay(entry manifest.RestoreEntry, reason, message string) {
	t.entry, t.stays = nil, []manifest.Staying{{ModuleID: entry.FromModule, Path: entryInSave(entry), Reason: reason, Message: message}}
}

// take decides about each entry of saved. at has the index of each in mf, when they are in it. It drops the preferences of mf in a file that comes,
// because one file has one writer.
func (o *restoreEntryOwners) take(mf *manifest.Manifest, saved *manifest.SavedElsewhere, at []int, catalog map[string]*modules.Module, goos string) []takenEntry {
	out := make([]takenEntry, len(saved.Restore))
	entries := map[string][]int{}
	for i, entry := range saved.Restore {
		entries[entry.FromModule] = append(entries[entry.FromModule], i)
	}
	for id, all := range entries {
		named := mf.CaptureOS
		if at != nil {
			named = goos // the save can name no system
		}
		module, folder, decided, places := catalog[id], bundle.SavedFolder(saved, id), map[int]bool{}, map[string]bool{}
		for i, entry := range mf.Restore { // what the save has of goos itself goes first
			if !slices.Contains(at, i) && entry.FromModule == id && originOf(entry, goos) == goos {
				places[modules.TargetText(goos, modules.RestoreDef{Type: entry.Type, Target: entry.Target})] = true
			}
		}
		// An update on another computer keeps entries of the first one, so one module can have both.
		byOrigin := map[string][]int{}
		for _, i := range all {
			origin := originOf(saved.Restore[i], named)
			byOrigin[origin] = append(byOrigin[origin], i)
		}
		crosses := map[string]func(place string, size int64) bool{}
		origins := slices.Sorted(maps.Keys(byOrigin))
		if i := slices.Index(origins, goos); i > 0 { // also of a file that the catalogue places
			origins = slices.Insert(slices.Delete(origins, i, i+1), 0, goos)
		}
		for _, from := range origins {
			crossings := module.CrossingsBetween(from, goos)
			if len(crossings) == 0 {
				continue
			}
			crosses[from] = bundle.FileOfASave(module, crossings, from)
			for _, crossing := range crossings {
				host := crossing.On(goos)
				place := modules.TargetText(goos, host)
				for _, i := range byOrigin[from] {
					entry := saved.Restore[i]
					if decided[i] || !o.proves(entry, crossing.On(from), from, folder) {
						continue
					}
					decided[i] = true
					if goos == modules.PlatformWindows && module.SeveralOnWindows(crossing, from) {
						out[i].stay(entry, manifest.StaysSeveralPlaces, fmt.Sprintf("%[1]s can keep this in more than one folder on Windows, and Endstate does not know which of them it uses there. So it stays in the save. Copy it yourself to the folder that %[1]s uses.", appName(id, module)))
						continue
					}
					if places[place] {
						out[i].stay(entry, manifest.StaysNoPlace, fmt.Sprintf("Another file of the save goes to the same place on %s, so this one of %s stays.", systemName(goos), appName(id, module)))
						continue
					}
					files, stays := o.divide(entry, goos, crosses[from])
					if out[i].stays = stays; files == nil {
						continue
					}
					places[place] = true
					look, asSaved := ofLoginRule(entry, module)
					mf.Settings = slices.DeleteFunc(slices.Clone(mf.Settings), func(s manifest.PortableSetting) bool {
						inside, ok := module.InCrossing(crossing, s.ID)
						return ok && s.ModuleID == id && slices.ContainsFunc(slices.Collect(maps.Keys(files)), func(name string) bool { return strings.EqualFold(name, inside) })
					})
					out[i].entry = &manifest.RestoreEntry{
						Type: host.Type, Source: "./" + bundle.PortableSource(entry.Source), Target: placeHere(host.Target, goos), Place: host.Target, From: from,
						Backup: host.Backup, Optional: host.Optional, Files: files, FromModule: id, LegacyCaptureID: entry.LegacyCaptureID,
						LookFirst: look, AsSaved: asSaved,
					}
				}
			}
		}
		for _, i := range all {
			entry := saved.Restore[i]
			origin := originOf(entry, named)
			switch {
			case decided[i]:
			case len(catalog) == 0:
				out[i].stay(entry, manifest.StaysNotCompared, "")
			case id != "" && goos == modules.PlatformWindows && origin == goos:
				out[i].stay(entry, manifest.StaysEarlierSave, fmt.Sprintf("This setting of %s is from Windows, and this save was last made on %s. The earlier save from Windows has it. Open that save here to bring it back.", appName(id, module), systemName(mf.CaptureOS)))
			case crosses[origin] != nil && o.bringsToday(entry, folder, crosses[origin]):
				out[i].stay(entry, manifest.StaysSaveAgain, "")
			default:
				out[i].stay(entry, manifest.StaysNoPlace, "")
			}
		}
	}
	return out
}

// divide gives the files of entry that come to goos, with the folders that hold them, and names
// the others. A folder of which nothing comes is one item. Of an entry that is a file itself the
// name is "". It gives nil when nothing comes, and an entry without a file comes as it is.
func (o *restoreEntryOwners) divide(entry manifest.RestoreEntry, goos string, crosses func(place string, size int64) bool) (map[string]bool, []manifest.Staying) {
	const mixed = "\x00"
	reasons := map[string]string{} // of each file, and of each folder whose files all have the same
	source := bundle.PortableSource(entry.Source)
	o.filesOf(source, func(name string, size int64) bool {
		switch {
		case !crosses(strings.TrimSuffix(strings.TrimRight(entry.Target, `\/`)+"/"+name, "/"), size):
			reasons[name] = manifest.StaysNotSaved
		case name != "" && notStorableOn(goos, name):
			reasons[name] = manifest.StaysSaveAgain
		default:
			reasons[name] = ""
		}
		return true
	})
	files := map[string]bool{}
	names := slices.Sorted(maps.Keys(reasons))
	for _, name := range names {
		reason := reasons[name]
		if reason == "" {
			files[name] = true
		}
		for at := name; at != ""; {
			at = folderOf(at)
			if known, ok := reasons[at]; ok && known != reason {
				reasons[at] = mixed
			} else {
				reasons[at] = reason
			}
			if reason == "" {
				files[at] = true
			}
		}
	}
	if len(names) > 0 && len(files) == 0 {
		files = nil
	}
	var stays []manifest.Staying
	named := map[string]bool{}
	for _, name := range names {
		reason := reasons[name]
		if reason == "" {
			continue
		}
		for name != "" && reason != manifest.StaysSaveAgain && reasons[folderOf(name)] == reason {
			name = folderOf(name)
		}
		if named[name] {
			continue
		}
		named[name] = true
		stays = append(stays, manifest.Staying{ModuleID: entry.FromModule, Path: path.Join(source, name), Reason: reason})
	}
	return files, stays
}

// folderOf gives the folder that holds the path name, and "" for the first one.
func folderOf(name string) string {
	if folder := path.Dir(name); folder != "." {
		return folder
	}
	return ""
}

// tooLongForLinux reports a name that Linux cannot store. Windows counts characters, and Linux
// bytes. A save with such a name cannot be unpacked there, so only a plan meets it.
func tooLongForLinux(name string) bool {
	return slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return len(part) > 255 })
}

// notStorableOn reports a path of a save that goos cannot store.
func notStorableOn(goos, name string) bool {
	return goos == modules.PlatformLinux && tooLongForLinux(name) || goos == modules.PlatformWindows && !bundle.StorableOnWindows(name)
}

// systemName gives the name of a system for a person.
func systemName(goos string) string {
	return map[string]string{modules.PlatformWindows: "Windows", modules.PlatformLinux: "Linux", modules.PlatformDarwin: "macOS"}[goos]
}

// appNames gives the names of the apps of the modules ids, in order, for a sentence.
func appNames(ids []string, catalog map[string]*modules.Module) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = appName(id, catalog[id])
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return strings.Join(slices.Compact(names), ", ")
}

// appName gives the name of the app of the module id, also of one that the catalogue lacks.
func appName(id string, module *modules.Module) string {
	if module != nil {
		return resolveModuleDisplayName(module)
	}
	return strings.TrimPrefix(id, "apps.")
}

// appNameIn is appName, with the name that the save has for an app of a module that the catalogue lacks.
func appNameIn(id string, catalog map[string]*modules.Module, apps []manifest.App) string {
	if catalog[id] == nil {
		for _, app := range apps {
			if app.DisplayName != "" && (app.ID == id || app.ID == strings.TrimPrefix(id, "apps.")) {
				return app.DisplayName
			}
		}
	}
	return appName(id, catalog[id])
}

// withNames gives each item of staying the name of its program.
func withNames(staying []manifest.Staying, catalog map[string]*modules.Module, apps []manifest.App) []manifest.Staying {
	for i := range staying {
		if id := staying[i].ModuleID; id != "" {
			if catalog == nil { // a setup of this system needed none until here
				catalog = hostCatalog(nil, resolveRepoRootFn())
			}
			staying[i].DisplayName = appNameIn(id, catalog, apps)
		}
	}
	return staying
}

// leaveOutWhatComes takes the items out of mf.Staying that an entry for this system writes. An old save can
// have one file for a place on Windows and for one here. An entry that a person wrote stays, because they
// can correct it.
func leaveOutWhatComes(mf *manifest.Manifest) {
	comes := map[string]bool{}
	for _, entry := range mf.Restore {
		if entry.Source != "" && len(entry.Exclude) == 0 && entry.Files == nil { // it writes all of its source
			comes[entryInSave(entry)] = true
		}
	}
	mf.Staying = slices.DeleteFunc(slices.Clone(mf.Staying), func(item manifest.Staying) bool {
		if item.Reason == manifest.StaysForAnother || item.Reason == manifest.StaysKeptOnly {
			return false
		}
		for name := item.Path; ; {
			if comes[name] {
				return true
			}
			end := strings.LastIndex(name, "/")
			if end < 0 {
				return false
			}
			name = name[:end]
		}
	})
}

// sayWhatStays gives each item its sentence, unless it has one.
func sayWhatStays(staying []manifest.Staying, catalog map[string]*modules.Module, goos string) {
	host := systemName(goos)
	forDesktop := map[string]bool{}
	for _, value := range modules.WindowsValues(catalog, goos) {
		forDesktop[strings.ToLower(value.From.Module+"|"+value.From.Key+`\`+value.From.ValueName)] = true
	}
	for i := range staying {
		item := &staying[i]
		app := appName(item.ModuleID, catalog[item.ModuleID])
		switch {
		case item.Message != "":
		case goos == modules.PlatformLinux && tooLongForLinux(item.Path):
			item.Reason = manifest.StaysSaveAgain
			item.Message = fmt.Sprintf("The name of this file of %s is too long for Linux, so a save with it cannot be set up there. Give the file a shorter name and make a new save.", app)
		case goos == modules.PlatformWindows && item.Reason == manifest.StaysSaveAgain && notStorableOn(goos, item.Path):
			item.Message = fmt.Sprintf("Windows cannot store the name of this file of %s, so a save with it cannot be set up there. Give the file another name and make a new save.", app)
		case item.Reason == manifest.StaysNotSaved:
			item.Message = fmt.Sprintf("A new save leaves out this part of the settings of %s, so it does not come to %s.", app, host)
		case item.Reason == manifest.StaysSaveAgain:
			item.Message = fmt.Sprintf("Make a new save on the old computer with the present version of Endstate. It has the settings files of %s in the form that comes to %s.", app, host)
		case item.Reason == manifest.StaysNotCompared:
			item.Message = "Endstate could not read its catalogue of apps, so it compared nothing. Install Endstate again, then repeat this step."
		case item.Reason == manifest.StaysForAnother:
			item.Message = fmt.Sprintf("This entry of the setup can run only on Windows. Change it for %s, or take it out.", host)
		case item.ModuleID == "":
			item.Message = fmt.Sprintf("This entry of the setup is for the old computer and belongs to no app, so it stays out on %s.", host)
		case forDesktop[strings.ToLower(item.ModuleID+"|"+item.Path)]:
			item.Message = fmt.Sprintf(staysForDesktop, app)
		default:
			item.Message = fmt.Sprintf("Endstate knows no place on %s for this setting of %s.", host, app)
		}
	}
}

// stayingOn gives what of mf does not come to goos, also for a file that says no system. It
// leaves mf as it is.
func stayingOn(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) []manifest.Staying {
	if mf.DroppedConfig || !needsConfigProjection(mf, goos) {
		return mf.Staying
	}
	host := *mf
	projectConfig(&host, catalog, goos)
	return host.Staying
}

// chosenStaying gives the items of staying that filter and only name, one for each saved file: a
// save can have one file for several places. A reason that asks for something goes before
// StaysNoPlace. The answer always has the list, so that an empty one says that everything came.
func chosenStaying(staying []manifest.Staying, filter string, only *onlySettings) []manifest.Staying {
	out := []manifest.Staying{}
	scope := parseConfigRestoreFilter(filter)
	at := map[[2]string]int{}
	for _, item := range staying {
		if item.Reason == manifest.StaysKeptOnly {
			// A choice about what to restore cannot change what the save keeps.
		} else if item.ModuleID == "" {
			if leavesOutManifestEntries(filter) || only != nil && !only.own {
				continue
			}
		} else if item.Crossing == "" && !configRestoreFilterIncludes(scope, item.ModuleID) || !only.takes(item.ModuleID) { // another module brings a crossing value
			continue
		}
		file := [2]string{item.ModuleID, item.Path}
		if i, again := at[file]; !again {
			at[file] = len(out)
			out = append(out, item)
		} else if item.Reason == manifest.StaysKeptOnly || out[i].Reason == manifest.StaysNoPlace {
			out[i] = item
		}
	}
	return out
}

// crossingLanes gives the lanes of the modules that have files that the catalogue placed among
// entries, and that filter and only select.
func crossingLanes(entries []manifest.RestoreEntry, filter string, only *onlySettings) (lanes []configRestoreLegacyLane) {
	scope := parseConfigRestoreFilter(filter)
	for _, entry := range entries {
		id := entry.FromModule
		if entry.Place == "" || !configRestoreFilterIncludes(scope, id) || !only.takes(id) {
			continue
		}
		at := slices.IndexFunc(lanes, func(lane configRestoreLegacyLane) bool { return lane.moduleID == id })
		if at < 0 {
			at, lanes = len(lanes), append(lanes, configRestoreLegacyLane{moduleID: id, selected: true})
		}
		lanes[at].restoreEntries = append(lanes[at].restoreEntries, entry)
	}
	return lanes
}

// waitingFiles says of each lane that a plan placed why its files would not come.
func waitingFiles(lanes []configRestoreLegacyLane, catalog map[string]*modules.Module) (out []CommandWarning) {
	messages := map[planner.ResolutionReason]string{
		planner.ReasonTargetNotDetected:        "This run would have no copy of %s that Endstate knows, so its settings files would not come. Install the app, then apply again.",
		planner.ReasonAppRunning:               "%s is running. Its settings files are not written while it runs. Close it, then apply.",
		planner.ReasonFirstStartNeeded:         "%s has to be started once and closed before its settings files can come. Then apply again.",
		planner.ReasonProcessObservationFailed: "Endstate could not read the list of running apps, so it cannot tell whether %s is closed, and does not write its settings files.",
	}
	for _, lane := range lanes {
		if message := messages[lane.reason]; message != "" {
			out = append(out, CommandWarning{Code: string(lane.reason), ModuleID: lane.moduleID, Message: fmt.Sprintf(message, catalog[lane.moduleID].DisplayName)})
		}
	}
	return out
}

// entryInSave gives the name of what entry restores, as the save has it.
func entryInSave(entry manifest.RestoreEntry) string {
	switch {
	case entry.Type == "registry-set":
		return entry.Key + `\` + entry.ValueName
	case entry.Source == "":
		return entry.Target
	}
	return bundle.PortableSource(entry.Source)
}

// placeHere expands an engine coordinate on the computer that it is for. Of another computer
// only the text is known.
func placeHere(target, goos string) string {
	if goos == hostOSFn() && strings.HasPrefix(target, "${") {
		if place, err := config.ResolveHostEnginePath(target); err == nil {
			return place
		}
	}
	return target
}

// inFolder gives the path in the save that entry reads, when it is written plainly and lies in
// folder, the one of its module.
func inFolder(entry manifest.RestoreEntry, folder string) (string, bool) {
	name := bundle.PortableSource(entry.Source)
	source, local := restore.LocalSource(restore.RestoreAction{Type: entry.Type, Source: entry.Source})
	return name, local && folder != "" && filepath.ToSlash(source) == name && strings.HasPrefix(name, folder+"/")
}

// proves reports whether entry, of a save made on the system from, is the file that its module
// declares there: the same type and place, and a source that the save has in the folder of the
// module. It opens nothing outside of the setup.
func (o *restoreEntryOwners) proves(entry manifest.RestoreEntry, declared modules.RestoreDef, from, folder string) bool {
	if entry.Type != declared.Type || !modules.SameTargetText(from, declared, modules.RestoreDef{Type: entry.Type, Target: entry.Target}) {
		return false
	}
	if _, inside := inFolder(entry, folder); !inside {
		return false
	}
	return o.stays(entry) && restore.SourceLeadsTo(restore.RestoreAction{Type: entry.Type, Source: entry.Source}, o.folders) == ""
}

// bringsToday reports whether the save has a file of entry that a new save would bring here.
func (o *restoreEntryOwners) bringsToday(entry manifest.RestoreEntry, folder string, crosses func(place string, size int64) bool) bool {
	source, inside := inFolder(entry, folder)
	if !inside || entry.Type == "registry-import" {
		return false
	}
	found := false
	o.filesOf(source, func(name string, size int64) bool {
		found = found || crosses(strings.TrimRight(entry.Target, `\/`)+"/"+name, size)
		return !found
	})
	return found
}

// filesOf calls each with the path of every file below source in the setup, relative to it, and
// its size, until each returns false. The path is "" when source is a file itself. It reads the
// bundle when this run has not unpacked it.
func (o *restoreEntryOwners) filesOf(source string, each func(inside string, size int64) bool) {
	found := false
	restore.SetupFiles(restore.RestoreAction{Type: "copy", Source: "./" + source}, o.folders, func(inside string, size int64) bool {
		found = true
		return each(inside, size)
	})
	if !found && o.bundle != "" {
		if index, err := o.bundleIndex(); err == nil {
			index.Files(source, each)
		}
	}
}
