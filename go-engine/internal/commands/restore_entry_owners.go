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
}

func newRestoreEntryOwners(catalog map[string]*modules.Module, manifestPath, export string) *restoreEntryOwners {
	owners := &restoreEntryOwners{catalog: catalog, targets: map[string][]restore.WriteTarget{}}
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
// when that module has the same target on this system and the source of the entry stays
// inside the setup.
func (o *restoreEntryOwners) owner(entry manifest.RestoreEntry) string {
	id := resolveRestoreEntryModule(entry, o.catalog)
	if o.catalog[id] == nil {
		return ""
	}
	action := restore.RestoreAction{
		Type: entry.Type, Source: entry.Source, Target: entry.Target, Pattern: entry.Pattern, Key: entry.Key, ValueName: entry.ValueName,
	}
	target, ok := restore.WriteTargetOf(action)
	if !ok || !slices.ContainsFunc(o.moduleTargets(id), target.Same) || !restore.SourceStaysInside(action, o.folders) {
		return ""
	}
	return id
}

// moduleTargets lists what the module changes on this system.
func (o *restoreEntryOwners) moduleTargets(id string) []restore.WriteTarget {
	if known, ok := o.targets[id]; ok {
		return known
	}
	targets := []restore.WriteTarget{}
	for _, declared := range o.catalog[id].HostRestores(hostOSFn()) {
		if strings.HasPrefix(declared.Target, "${") {
			// An engine coordinate. One that names an installed copy of the app has no
			// fixed place, so no entry can name the same target.
			resolved, err := config.ResolveHostEnginePath(declared.Target)
			if err != nil {
				continue
			}
			declared.Target = resolved
		}
		target, ok := restore.WriteTargetOf(restore.RestoreAction{
			Type: declared.Type, Target: declared.Target, Pattern: declared.Pattern, Key: declared.Key, ValueName: declared.ValueName,
		})
		if ok {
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

// selects reports whether the filter names the module that owns entry, or, for an entry
// that belongs to no module, contains the reserved word. Without a filter everything runs.
func (s *restoreEntrySelection) selects(entry manifest.RestoreEntry) bool {
	if s == nil {
		return true
	}
	if owner := s.owners.owner(entry); owner != "" {
		return configRestoreFilterIncludes(s.filter, owner)
	}
	_, named := s.filter[manifestEntriesWord]
	return named
}

// apply takes the entries that the filter leaves out from the inputs. A lane of which
// nothing is left keeps its entries and is not selected, so the results still name it.
func (s *restoreEntrySelection) apply(inputs *configRestoreInputs) {
	leftOut := func(entry manifest.RestoreEntry) bool { return !s.selects(entry) }
	inputs.ordinaryRestores = slices.DeleteFunc(inputs.ordinaryRestores, leftOut)
	for index := range inputs.legacyLanes {
		lane := &inputs.legacyLanes[index]
		kept := slices.DeleteFunc(slices.Clone(lane.restoreEntries), leftOut)
		if lane.selected = len(kept) > 0; lane.selected {
			lane.restoreEntries = kept
		}
	}
}

// leftOutWarnings says how many of the entries need the reserved word that the filter
// does not contain, and which modules they name.
func (s *restoreEntrySelection) leftOutWarnings(entries []manifest.RestoreEntry) []CommandWarning {
	if s == nil {
		return nil
	}
	if _, named := s.filter[manifestEntriesWord]; named {
		return nil
	}
	count := 0
	var named []string
	for _, entry := range entries {
		if s.owners.owner(entry) != "" {
			continue
		}
		count++
		if id := resolveRestoreEntryModule(entry, s.owners.catalog); id != "" {
			named = append(named, id)
		}
	}
	if count == 0 {
		return nil
	}
	message := fmt.Sprintf("--restore-filter leaves out restore entries that belong to no module of the catalogue: %d.", count)
	if len(named) > 0 {
		slices.Sort(named)
		message += " They name " + strings.Join(slices.Compact(named), ", ") + "."
	}
	message += " Add " + manifestEntriesWord + " to the filter to restore them as well."
	return []CommandWarning{{Code: WarningRestoreEntriesNotSelected, Message: message}}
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
