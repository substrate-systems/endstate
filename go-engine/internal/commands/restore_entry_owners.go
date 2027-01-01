// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// restoreEntryOwners tells which module owns a restore entry of a setup. The setup names
// a module; the catalogue confirms it.
type restoreEntryOwners struct {
	catalog map[string]*modules.Module
	folders restore.RestoreOptions // the folders that a restore reads a source from
	archive func(path string) bool // whether the archive has path as a folder, for a setup in one
	bundle  string                 // the archive of such a setup
	away    bool                   // the setup is for another computer, so this one says nothing about it
	targets map[string][]restore.WriteTarget
	former  map[string][]*formerTarget // by the module that an older save names
	index   *manifest.BundleIndex      // of bundle, after the first question
	look    *restore.TargetNames
	places  map[restoreEntryTarget]restoreEntryPlace // of the entries that were asked for
}

// restoreEntryTarget is what the place of an entry depends on.
type restoreEntryTarget struct {
	kind, target, pattern, key, valueName string
	expanded                              bool // see TargetExpanded
}

type restoreEntryPlace struct {
	target restore.WriteTarget
	known  bool
}

// placeOf gives what action changes, as it was on the first call, like the targets of the
// modules that it is compared with.
func (o *restoreEntryOwners) placeOf(action restore.RestoreAction) (restore.WriteTarget, bool) {
	asked := restoreEntryTarget{action.Type, action.Target, action.Pattern, action.Key, action.ValueName, action.TargetExpanded}
	place, ok := o.places[asked]
	if !ok {
		place.target, place.known = o.look.WriteTargetOf(action)
		o.places[asked] = place
	}
	return place.target, place.known
}

// formerTarget is a target that saves of an earlier release have, on this system.
type formerTarget struct {
	modules.FormerTarget
	place    restore.WriteTarget // after resolve
	resolved bool
}

// same reports whether target is this one. It looks at this computer on the first call.
func (f *formerTarget) same(target restore.WriteTarget, names *restore.TargetNames) bool {
	if !f.resolved {
		f.place, _ = declaredTarget(f.Restore(), names)
		f.resolved = true
	}
	return f.place.Same(target)
}

func newRestoreEntryOwners(catalog map[string]*modules.Module, manifestPath, export string) *restoreEntryOwners {
	owners := &restoreEntryOwners{
		catalog: catalog, targets: map[string][]restore.WriteTarget{}, former: map[string][]*formerTarget{},
		look: restore.NewTargetNames(), places: map[restoreEntryTarget]restoreEntryPlace{},
	}
	owners.folders.ManifestDir, _ = filepath.Abs(filepath.Dir(manifestPath))
	if export != "" {
		owners.folders.ExportRoot, _ = filepath.Abs(export)
	}
	if manifest.IsBundlePath(manifestPath) {
		owners.folders.ManifestDir = "" // what lies beside the archive is no part of the setup
		owners.bundle = manifestPath
		var err error
		if owners.archive, err = manifest.BundleHasFolder(manifestPath); err != nil {
			owners.archive = func(string) bool { return false }
		}
	}
	for _, module := range catalog {
		if module == nil {
			continue
		}
		for _, former := range module.Former {
			if slices.Contains(former.On, hostOSFn()) {
				owners.former[former.Module] = append(owners.former[former.Module], &formerTarget{FormerTarget: former})
			}
		}
	}
	return owners
}

// sourceIsFolder answers for a setup in an archive from its entries, because these are
// the setup.
func (o *restoreEntryOwners) sourceIsFolder(action restore.RestoreAction) bool {
	if o.archive == nil {
		return restore.SourceIsFolder(action, o.folders)
	}
	if restore.SourceIsFolder(action, o.folders) {
		return true
	}
	source, ok := restore.LocalSource(action)
	return ok && o.archive(source)
}

// inSetup reports whether the setup has the file, folder or value of entry. A save also lists
// the optional files that the computer did not have.
func (o *restoreEntryOwners) inSetup(entry manifest.RestoreEntry) bool {
	action := restore.RestoreAction{Type: entry.Type, Source: entry.Source, Target: entry.Target, Pattern: entry.Pattern}
	if restore.SetupHas(action, o.folders) {
		return true
	}
	source, ok := restore.LocalSource(action)
	if !ok || o.bundle == "" {
		return false
	}
	index, err := o.bundleIndex()
	return err != nil || index.Holds(source)
}

func (o *restoreEntryOwners) bundleIndex() (index *manifest.BundleIndex, err error) {
	if o.index == nil {
		o.index, err = manifest.IndexBundle(o.bundle)
	}
	return o.index, err
}

// lacks reports whether entry reads a file of the setup that the setup does not have. It is false
// for an entry that reads a file of the computer, and for one that only deletes.
func (o *restoreEntryOwners) lacks(entry manifest.RestoreEntry) bool {
	_, local := restore.LocalSource(restore.RestoreAction{Type: entry.Type, Source: entry.Source})
	return local && !o.inSetup(entry)
}

// stays reports whether a person finds in the setup what entry restores. A link that leads out of
// the setup does not count.
func (o *restoreEntryOwners) stays(entry manifest.RestoreEntry) bool {
	return o.inSetup(entry) && !restore.SourceLeavesSetup(restore.RestoreAction{Type: entry.Type, Source: entry.Source}, o.folders)
}

// entryOwners gives the owners that the filter asked, or those of catalog without a filter.
func (inputs configRestoreInputs) entryOwners(catalog map[string]*modules.Module, manifestPath, export string) *restoreEntryOwners {
	if inputs.selection != nil {
		return inputs.selection.owners
	}
	return newRestoreEntryOwners(catalog, manifestPath, export)
}

// owner gives the module that entry belongs to, or "": the module that the entry names,
// when that module has the same target on this system, or had it in an earlier release, and
// the source of the entry stays inside the setup. An entry whose target another module has
// now belongs to that one.
func (o *restoreEntryOwners) owner(entry manifest.RestoreEntry) string {
	owner, _ := o.ownership(entry)
	return owner
}

// withheld gives the former target of entry that a restore filter leaves alone, because it
// would do harm on this computer.
func (o *restoreEntryOwners) withheld(entry manifest.RestoreEntry) *modules.FormerTarget {
	if owner, former := o.ownership(entry); owner == "" {
		return former
	}
	return nil
}

// names gives the modules that bring entry when a person names them: its owner, and the
// module that the save has for it.
func (o *restoreEntryOwners) names(entry manifest.RestoreEntry) []string {
	owner, former := o.ownership(entry)
	switch {
	case owner == "":
		return nil
	case former != nil && former.Module != owner:
		return []string{owner, former.Module}
	}
	return []string{owner}
}

func (o *restoreEntryOwners) ownership(entry manifest.RestoreEntry) (string, *modules.FormerTarget) {
	id := resolveRestoreEntryModule(entry, o.catalog)
	if o.catalog[id] == nil && len(o.former[id]) == 0 {
		return "", nil
	}
	action := restore.RestoreAction{
		Type: entry.Type, Source: entry.Source, Target: entry.Target, TargetExpanded: entry.TargetExpanded, Pattern: entry.Pattern, Key: entry.Key, ValueName: entry.ValueName,
	}
	target, ok := o.placeOf(action)
	if !ok || !restore.SourceStaysInside(action, o.folders) {
		return "", nil
	}
	if slices.ContainsFunc(o.moduleTargets(id), target.Same) {
		return id, nil
	}
	for _, former := range o.former[id] {
		switch {
		case !former.same(target, o.look):
			continue
		case former.Reason != "":
			return "", &former.FormerTarget
		case former.Now != "":
			return former.Now, &former.FormerTarget
		}
		return id, &former.FormerTarget
	}
	return "", nil
}

// leavingOut gives entry with the registry keys that a run of a selection leaves alone in it.
func (o *restoreEntryOwners) leavingOut(entry manifest.RestoreEntry) manifest.RestoreEntry {
	entry.LeaveOut = nil
	if module := o.catalog[o.owner(entry)]; module != nil && entry.Type == "registry-import" {
		for _, key := range module.LeaveOut {
			entry.LeaveOut = append(entry.LeaveOut, manifest.RegistryKeyLeftOut{Key: key.Target, Reason: key.Reason})
		}
	}
	return entry
}

// keysLeftIn gives the registry keys that a run of a selection leaves alone in entry and that
// its saved file has. When this process cannot look at the file, it gives all of them.
func (o *restoreEntryOwners) keysLeftIn(entry manifest.RestoreEntry) []manifest.RegistryKeyLeftOut {
	leaveOut := o.leavingOut(entry).LeaveOut
	if len(leaveOut) == 0 {
		return nil
	}
	action := restore.RestoreAction{Type: entry.Type, Source: entry.Source, Target: entry.Target, LeaveOut: leaveOut}
	data, err := o.savedFile(action)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return leaveOut
	}
	return restore.RegistryKeysLeftOut(data, action)
}

// savedFile gives the content of the file that action reads in the setup.
func (o *restoreEntryOwners) savedFile(action restore.RestoreAction) ([]byte, error) {
	data, err := restore.ReadLocalSource(action, o.folders)
	if source, ok := restore.LocalSource(action); errors.Is(err, fs.ErrNotExist) && ok && o.bundle != "" {
		var index *manifest.BundleIndex
		if index, err = o.bundleIndex(); err == nil {
			data, err = index.ReadFile(source)
		}
	}
	return data, err
}

// declaredTarget expands a target of the catalogue as a restore expands that of an entry.
func declaredTarget(declared modules.RestoreDef, names *restore.TargetNames) (restore.WriteTarget, bool) {
	coordinate := strings.HasPrefix(declared.Target, "${")
	if coordinate {
		// An engine coordinate. One that names an installed copy of the app has no
		// fixed place, so no entry can name the same target.
		resolved, err := config.ResolveHostEnginePath(declared.Target)
		if err != nil {
			return restore.WriteTarget{}, false
		}
		declared.Target = resolved
	}
	return names.WriteTargetOf(restore.RestoreAction{
		Type: declared.Type, Target: declared.Target, TargetExpanded: coordinate, Pattern: declared.Pattern, Key: declared.Key, ValueName: declared.ValueName,
	})
}

// moduleTargets lists what the module changes on this system.
func (o *restoreEntryOwners) moduleTargets(id string) []restore.WriteTarget {
	if known, ok := o.targets[id]; ok {
		return known
	}
	targets := []restore.WriteTarget{}
	for _, declared := range o.catalog[id].HostRestores(hostOSFn()) {
		if target, ok := declaredTarget(declared, o.look); ok {
			targets = append(targets, target)
		}
	}
	o.targets[id] = targets
	return targets
}

// restoreEntrySelection applies a restore filter to the restore entries of a setup.
type restoreEntrySelection struct {
	filter map[string]struct{}
	owners *restoreEntryOwners
}

// selects reports whether the filter names the module that owns entry or the one that the
// save has for it, or, for an entry that belongs to no module, contains the reserved word.
// Without a filter everything runs.
func (s *restoreEntrySelection) selects(entry manifest.RestoreEntry) bool {
	if s == nil {
		return true
	}
	if names := s.owners.names(entry); len(names) > 0 {
		return slices.ContainsFunc(names, func(id string) bool { return configRestoreFilterIncludes(s.filter, id) })
	}
	_, named := s.filter[manifestEntriesWord]
	return named
}

// apply takes the entries that the filter leaves out from the inputs. A lane of which
// nothing is left keeps its entries and is not selected, so the results still name it. In the
// entries that stay it sets the registry keys to leave alone.
func (s *restoreEntrySelection) apply(inputs *configRestoreInputs) {
	leftOut := func(entry manifest.RestoreEntry) bool { return !s.selects(entry) }
	limit := func(entries []manifest.RestoreEntry) []manifest.RestoreEntry {
		kept := slices.DeleteFunc(slices.Clone(entries), leftOut)
		for index, entry := range kept {
			kept[index] = s.owners.leavingOut(entry)
		}
		return kept
	}
	inputs.ordinaryRestores = limit(inputs.ordinaryRestores)
	for index := range inputs.legacyLanes {
		lane := &inputs.legacyLanes[index]
		kept := limit(lane.restoreEntries)
		if lane.selected = len(kept) > 0; lane.selected {
			lane.restoreEntries = kept
		}
	}
}

// leftOutWarnings says which entries a run leaves out that no name of a module brings, and
// why, and what the run leaves alone of the modules that it brings. sets are the config
// sets of the setup. The reserved word brings the entries.
func (s *restoreEntrySelection) leftOutWarnings(entries []manifest.RestoreEntry, sets []manifest.ConfigCapture) []CommandWarning {
	if s == nil {
		return nil
	}
	_, own := s.filter[manifestEntriesWord]
	warnings := s.owners.withheldWarnings(WarningRestoreEntriesNotSelected, entries, sets, own, s.selects, func(id string) bool {
		return configRestoreFilterIncludes(s.filter, id)
	})
	if own {
		return warnings
	}
	count, held := 0, 0
	var named []string
	for _, entry := range entries {
		if s.owners.owner(entry) != "" || s.owners.withheld(entry) != nil || s.owners.lacks(entry) {
			continue
		}
		count++
		if s.owners.stays(entry) {
			held++
		}
		if id := resolveRestoreEntryModule(entry, s.owners.catalog); id != "" {
			named = append(named, id)
		}
	}
	if count == 0 {
		return warnings
	}
	message := fmt.Sprintf("This run does not restore %d of the settings in the setup, because Endstate does not know %s of an app.", count, plural(count, "it as a setting", "them as settings"))
	if len(named) > 0 {
		slices.Sort(named)
		message += " The setup names " + strings.Join(slices.Compact(named), ", ") + " for " + plural(count, "it", "them") + "."
	}
	return append(warnings, CommandWarning{Code: WarningRestoreEntriesNotSelected, Message: message + whatStays(count, held),
		TerminalHint: "Add " + manifestEntriesWord + " to --restore-filter to restore " + plural(count, "it", "them") + " too."})
}

// staysInSetup is what a person can do about settings that a run leaves out.
const (
	staysInSetup    = "They stay in the setup, and you can copy them from there yourself."
	staysInSetupOne = "It stays in the setup, and you can copy it from there yourself."
)

// whatStays is that sentence after another one, for count settings of which the setup has held. The
// others read a file elsewhere on the computer, also through a link, or only delete.
func whatStays(count, held int) string {
	switch held {
	case 0:
		return ""
	case count:
		return " " + plural(count, staysInSetupOne, staysInSetup)
	}
	return fmt.Sprintf(" %d of them %s from there yourself.", held, plural(held, "stays in the setup, and you can copy it", "stay in the setup, and you can copy them"))
}

// withheldWarnings gives one warning for each module of an older save that has settings which
// a restore leaves alone: entries, unless own says that the setup's own part comes too, keys
// in an entry that runs, and config sets that the module has no more. chosen reports a module
// that the person selected. One of which nothing else is in the setup counts as well, because
// no row offers it.
func (o *restoreEntryOwners) withheldWarnings(code string, entries []manifest.RestoreEntry, sets []manifest.ConfigCapture, own bool,
	runs func(manifest.RestoreEntry) bool, chosen func(id string) bool) (warnings []CommandWarning) {
	owned, whole, part := map[string]bool{}, map[string][]string{}, map[string][]string{}
	for _, entry := range entries {
		if former := o.withheld(entry); former != nil && !own && o.inSetup(entry) {
			whole[former.Module] = append(whole[former.Module], former.Target+": "+former.Reason)
		}
		names := o.names(entry)
		for _, id := range names {
			owned[id] = true
		}
		if len(names) == 0 || !runs(entry) {
			continue
		}
		for _, key := range o.keysLeftIn(entry) {
			part[names[0]] = append(part[names[0]], key.Key+": "+key.Reason)
		}
	}
	for _, set := range sets {
		module := o.catalog[set.ModuleID]
		if module == nil || !chosen(set.ModuleID) {
			continue
		}
		for _, former := range module.Former {
			if former.ConfigSet != "" && former.ConfigSet == set.ConfigSetID {
				part[set.ModuleID] = append(part[set.ModuleID], former.ConfigSet+": "+former.Reason)
			}
		}
	}
	for id, reasons := range whole {
		if chosen(id) || !owned[id] {
			part[id] = append(reasons, part[id]...)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(part)) {
		var reasons []string
		for _, reason := range part[id] {
			if !slices.Contains(reasons, reason) {
				reasons = append(reasons, reason)
			}
		}
		warnings = append(warnings, CommandWarning{Code: code, ModuleID: id, Message: fmt.Sprintf(
			"This run does not restore these settings of %s. %s %s", moduleLabel(o.catalog, id), strings.Join(reasons, " "), staysInSetup)})
	}
	return warnings
}

// unknownWarnings gives one warning for each module of which mf, projected for this system,
// has entries that do not run here although the setup has their files. filter is that of
// --restore-filter, and only is nil without --only. The entries belong to no module, so the
// reserved word names them as well as the module does.
func (o *restoreEntryOwners) unknownWarnings(mf *manifest.Manifest, filter map[string]struct{}, only *onlySettings) (warnings []CommandWarning) {
	_, own := filter[manifestEntriesWord]
	places := map[string][]string{}
	for _, entry := range mf.UnknownRestores {
		id := entry.FromModule
		if !own && (!configRestoreFilterIncludes(filter, id) || !only.takes(id)) {
			continue
		}
		if !slices.Contains(places[id], entry.Target) && o.inSetup(entry) {
			places[id] = append(places[id], entry.Target)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(places)) {
		warnings = append(warnings, CommandWarning{Code: WarningRestoreEntriesNotSelected, ModuleID: id, Message: fmt.Sprintf(
			"This run does not restore these settings of %s: %s. This version of Endstate does not know them as settings of this app on this system. %s",
			moduleLabel(o.catalog, id), strings.Join(places[id], ", "), staysInSetup)})
	}
	return warnings
}
