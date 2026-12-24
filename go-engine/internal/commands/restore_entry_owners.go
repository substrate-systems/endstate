// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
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
	targets map[string][]restore.WriteTarget
	former  map[string][]*formerTarget // by the module that an older save names
}

// formerTarget is a target that saves of an earlier release have, on this system.
type formerTarget struct {
	modules.FormerTarget
	place    restore.WriteTarget // after resolve
	resolved bool
}

// same reports whether target is this one. It looks at this computer on the first call.
func (f *formerTarget) same(target restore.WriteTarget) bool {
	if !f.resolved {
		f.place, _ = declaredTarget(f.Restore())
		f.resolved = true
	}
	return f.place.Same(target)
}

func newRestoreEntryOwners(catalog map[string]*modules.Module, manifestPath, export string) *restoreEntryOwners {
	owners := &restoreEntryOwners{catalog: catalog, targets: map[string][]restore.WriteTarget{}, former: map[string][]*formerTarget{}}
	owners.folders.ManifestDir, _ = filepath.Abs(filepath.Dir(manifestPath))
	if export != "" {
		owners.folders.ExportRoot, _ = filepath.Abs(export)
	}
	if manifest.IsBundlePath(manifestPath) {
		owners.folders.ManifestDir = "" // what lies beside the archive is no part of the setup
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
		Type: entry.Type, Source: entry.Source, Target: entry.Target, Pattern: entry.Pattern, Key: entry.Key, ValueName: entry.ValueName,
	}
	target, ok := restore.WriteTargetOf(action)
	if !ok || !restore.SourceStaysInside(action, o.folders) {
		return "", nil
	}
	if slices.ContainsFunc(o.moduleTargets(id), target.Same) {
		return id, nil
	}
	for _, former := range o.former[id] {
		switch {
		case !former.same(target):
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

// declaredTarget expands a target of the catalogue as a restore expands that of an entry.
func declaredTarget(declared modules.RestoreDef) (restore.WriteTarget, bool) {
	if strings.HasPrefix(declared.Target, "${") {
		// An engine coordinate. One that names an installed copy of the app has no
		// fixed place, so no entry can name the same target.
		resolved, err := config.ResolveHostEnginePath(declared.Target)
		if err != nil {
			return restore.WriteTarget{}, false
		}
		declared.Target = resolved
	}
	return restore.WriteTargetOf(restore.RestoreAction{
		Type: declared.Type, Target: declared.Target, Pattern: declared.Pattern, Key: declared.Key, ValueName: declared.ValueName,
	})
}

// moduleTargets lists what the module changes on this system.
func (o *restoreEntryOwners) moduleTargets(id string) []restore.WriteTarget {
	if known, ok := o.targets[id]; ok {
		return known
	}
	targets := []restore.WriteTarget{}
	for _, declared := range o.catalog[id].HostRestores(hostOSFn()) {
		if target, ok := declaredTarget(declared); ok {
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
// why. The filter then does not contain the reserved word.
func (s *restoreEntrySelection) leftOutWarnings(entries []manifest.RestoreEntry) []CommandWarning {
	if s == nil {
		return nil
	}
	if _, named := s.filter[manifestEntriesWord]; named {
		return nil
	}
	warnings := s.owners.withheldWarnings(WarningRestoreEntriesNotSelected, entries, func(id string) bool {
		return configRestoreFilterIncludes(s.filter, id)
	})
	count := 0
	var named []string
	for _, entry := range entries {
		if s.owners.owner(entry) != "" || s.owners.withheld(entry) != nil {
			continue
		}
		count++
		if id := resolveRestoreEntryModule(entry, s.owners.catalog); id != "" {
			named = append(named, id)
		}
	}
	if count == 0 {
		return warnings
	}
	message := fmt.Sprintf("This run does not restore %d of the settings in the setup, because Endstate does not know them as settings of an app.", count)
	if len(named) > 0 {
		slices.Sort(named)
		message += " The setup names " + strings.Join(slices.Compact(named), ", ") + " for them."
	}
	message += " " + staysInSetup + " On the command line, " + manifestEntriesWord + " in --restore-filter restores them too."
	return append(warnings, CommandWarning{Code: WarningRestoreEntriesNotSelected, Message: message})
}

// staysInSetup is what a person can do about settings that a run leaves out.
const staysInSetup = "They stay in the setup, and you can copy them from there yourself."

// withheldWarnings gives a warning for each module of an older save that has settings which
// a restore leaves alone. chosen reports a module that the person selected. One of which
// nothing else is in the setup counts as well, because no row offers it.
func (o *restoreEntryOwners) withheldWarnings(code string, entries []manifest.RestoreEntry, chosen func(id string) bool) (warnings []CommandWarning) {
	owned, withheld := map[string]bool{}, map[string][]string{}
	for _, entry := range entries {
		if former := o.withheld(entry); former != nil {
			withheld[former.Module] = append(withheld[former.Module], former.Target+": "+former.Reason)
		}
		for _, id := range o.names(entry) {
			owned[id] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(withheld)) {
		if chosen(id) || !owned[id] {
			warnings = append(warnings, CommandWarning{Code: code, ModuleID: id, Message: fmt.Sprintf(
				"This run does not restore these settings of %s. %s %s", moduleLabel(o.catalog, id), strings.Join(withheld[id], " "), staysInSetup)})
		}
	}
	return warnings
}

// homeSourceBesideArchive holds the files that the homeManager section reads to the rule
// for the restore entries of an archive.
func homeSourceBesideArchive(manifestPath string, declared *manifest.HomeManagerConfig) error {
	if !manifest.IsBundlePath(manifestPath) {
		return nil
	}
	sources := []string{declared.Config}
	if declared.Settings != nil {
		sources = slices.AppendSeq(sources, maps.Values(declared.Settings.Files))
	}
	slices.Sort(sources)
	for _, source := range sources {
		if err := restore.BehindLinkBesideArchive(restore.RestoreAction{Source: source}, restore.RestoreOptions{ManifestDir: filepath.Dir(manifestPath), Archive: true}); source != "" && err != nil {
			return err
		}
	}
	return nil
}
