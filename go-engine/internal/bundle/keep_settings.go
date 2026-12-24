// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// KeptSettings says which settings of an earlier save a new one takes over as they are. It takes over
// every module that this run got no settings of, except those of Drop.
type KeptSettings struct {
	// Save is the earlier save: a bundle, or a manifest with its files beside it.
	Save string
	// Catalog has the modules for this system. It says which module a check without a name is of.
	Catalog map[string]*modules.Module
	Drop    map[string]bool
}

// keptSettings is an earlier save whose settings go into a new one.
type keptSettings struct {
	KeptSettings
	save    *manifest.Manifest
	root    string // the folder with its files
	extract bool
	stays   map[string]bool // the modules that the new save takes over
}

// openKept reads the earlier save. It gives nil when the request takes over nothing.
func openKept(request CaptureBundleRequest) (*keptSettings, error) {
	if request.Keep == nil {
		return nil, nil
	}
	k := &keptSettings{KeptSettings: *request.Keep, stays: map[string]bool{}}
	file := k.Save
	if manifest.IsBundlePath(file) {
		extracted, err := ExtractBundle(file)
		if err != nil {
			return nil, fmt.Errorf("capture bundle: read the earlier save: %w", err)
		}
		file, k.extract = extracted, true
	}
	k.root = filepath.Dir(file)
	save, err := manifest.LoadManifest(file)
	if err != nil {
		k.close()
		return nil, fmt.Errorf("capture bundle: read the earlier save: %w", err)
	}
	k.save = save
	add := func(id string) {
		if id != "" && !k.Drop[id] {
			k.stays[id] = true
		}
	}
	for _, id := range save.ConfigModules {
		add(id)
	}
	for _, capture := range save.ConfigCaptures {
		add(capture.ModuleID)
	}
	for _, entry := range save.Restore {
		add(entry.FromModule)
	}
	return k, nil
}

func (k *keptSettings) close() {
	if k != nil && k.extract {
		_ = os.RemoveAll(k.root)
	}
}

// captures copies the generation captures that stay. read are the modules that this run has settings of,
// and flat are those that it reads without generations: no save can hold a module in both ways.
func (k *keptSettings) captures(stagingRoot string, read []*modules.Module, flat []*modules.Module) (kept []manifest.ConfigCapture, err error) {
	if k == nil {
		return nil, nil
	}
	for _, m := range read {
		delete(k.stays, m.ID)
	}
	isFlat := func(id string) bool {
		return slices.ContainsFunc(flat, func(m *modules.Module) bool { return m != nil && m.ID == id && m.EffectiveSchemaVersion() == 1 })
	}
	for _, capture := range k.save.ConfigCaptures {
		if isFlat(capture.ModuleID) {
			delete(k.stays, capture.ModuleID)
		}
		if !k.stays[capture.ModuleID] {
			continue
		}
		for _, name := range []string{capture.PayloadRoot, capture.CaptureModule.SnapshotPath} {
			if err := k.copy(name, stagingRoot, name); err != nil {
				return nil, err
			}
		}
		kept = append(kept, capture)
	}
	return kept, nil
}

// flat copies what a restore of the earlier save writes without generations, and adds it to legacy.
func (k *keptSettings) flat(stagingRoot string, mixedV2 bool, legacy *legacyCaptureCollection) error {
	if k == nil {
		return nil
	}
	for _, id := range legacy.moduleIDs {
		delete(k.stays, id)
	}
	roots := map[string]string{} // by module
	for _, id := range k.save.ConfigModules {
		roots[id] = path.Join("configs", legacyModuleDirName(id))
	}
	for _, lane := range k.save.LegacyConfigLanes {
		roots[lane.ModuleID] = lane.PayloadRoot
	}
	entries := map[string][]manifest.RestoreEntry{}
	for _, entry := range k.save.Restore {
		owner := entry.FromModule
		for id, root := range roots { // an older save names no module
			if _, inside := below(root, entry.Source); owner == "" && inside {
				owner = id
			}
		}
		entries[owner] = append(entries[owner], entry)
	}

	var kept, others []manifest.RestoreEntry
	for _, id := range slices.Sorted(maps.Keys(k.stays)) {
		root, listed := roots[id]
		if !listed && len(entries[id]) == 0 {
			continue // it has only generation captures
		}
		short := legacyModuleDirName(id)
		if mixedV2 && len(entries[id]) == 0 {
			delete(k.stays, id)
			legacy.skipped = append(legacy.skipped, short)
			legacy.warnings = append(legacy.warnings, fmt.Sprintf("module %s: captured legacy payload has no flat restore actions", id))
			continue
		}
		layout, laneID := path.Join("configs", short), ""
		if mixedV2 {
			laneID = LegacyCaptureID(id)
			layout = ConfigPayloadRoot(id, laneID)
			legacy.lanes = append(legacy.lanes, manifest.LegacyConfigLane{CaptureID: laneID, ModuleID: id, ModuleSchemaVersion: 1, PayloadRoot: layout})
		}
		if listed {
			if err := k.copy(root, stagingRoot, layout); err != nil {
				return err
			}
		}
		for _, entry := range entries[id] {
			rest, inside := below(root, entry.Source)
			switch {
			case listed && inside:
				entry.Source = "./" + path.Join(layout, rest)
			case isRelative(entry.Source): // a file elsewhere, as in a manifest by hand
				to := path.Join(layout, portableSource(entry.Source))
				if err := k.copy(portableSource(entry.Source), stagingRoot, to); err != nil {
					return err
				}
				entry.Source = "./" + to
			}
			entry.FromModule, entry.LegacyCaptureID = id, laneID
			kept = append(kept, entry)
		}
		legacy.moduleIDs = append(legacy.moduleIDs, id)
		legacy.included = append(legacy.included, short)
	}
	for _, entry := range entries[""] {
		if isRelative(entry.Source) {
			name := portableSource(entry.Source)
			if err := k.copy(name, stagingRoot, name); err != nil {
				return err
			}
		}
		others = append(others, entry)
	}

	// One target gets one value. What another app has in the save stays before what this run read, and an
	// entry that names no module gives way, because it can be the earlier one of the app that was read.
	legacy.giveWay(kept, stagingRoot)
	others = slices.DeleteFunc(others, func(entry manifest.RestoreEntry) bool { return claimsTargetOf(entry, legacy.restores) })
	legacy.restores = slices.Concat(legacy.restores, kept, others)
	slices.SortStableFunc(legacy.restores, func(a, b manifest.RestoreEntry) int { return strings.Compare(restoreSortKey(a), restoreSortKey(b)) })
	slices.Sort(legacy.moduleIDs)
	slices.Sort(legacy.included)
	slices.Sort(legacy.skipped)
	slices.Sort(legacy.warnings)
	slices.SortFunc(legacy.lanes, func(a, b manifest.LegacyConfigLane) int { return strings.Compare(a.CaptureID, b.CaptureID) })
	return nil
}

// home copies the files that home reads from the folder of the earlier save.
func (k *keptSettings) home(home *manifest.HomeManagerConfig, stagingRoot string) error {
	if k == nil || home == nil {
		return nil
	}
	sources := []string{home.Config}
	if home.Settings != nil {
		sources = slices.AppendSeq(sources, maps.Values(home.Settings.Files))
	}
	for _, source := range sources {
		if isRelative(source) {
			if err := k.copy(portableSource(source), stagingRoot, portableSource(source)); err != nil {
				return err
			}
		}
	}
	return nil
}

// giveWay takes out the restore entries that write a target of kept, and a module that has none left.
func (legacy *legacyCaptureCollection) giveWay(kept []manifest.RestoreEntry, stagingRoot string) {
	had := map[string]bool{}
	for _, entry := range legacy.restores {
		had[entry.FromModule] = true
	}
	legacy.restores = slices.DeleteFunc(legacy.restores, func(entry manifest.RestoreEntry) bool { return claimsTargetOf(entry, kept) })
	for _, entry := range legacy.restores {
		delete(had, entry.FromModule)
	}
	for _, stage := range slices.Clone(legacy.stages) {
		if had[stage.mod.ID] {
			legacy.dropLegacyLane(stage, stagingRoot, CaptureReasonDuplicateSettings)
			legacy.stages = slices.DeleteFunc(legacy.stages, func(s stagedLegacyRestores) bool { return s.mod == stage.mod })
		}
	}
}

func claimsTargetOf(entry manifest.RestoreEntry, others []manifest.RestoreEntry) bool {
	claim := func(e manifest.RestoreEntry) (configtarget.Claim, bool) {
		return legacyRestoreClaim(modules.RestoreDef{Type: e.Type, Target: e.Target, Key: e.Key, ValueName: e.ValueName})
	}
	own, ok := claim(entry)
	return ok && slices.ContainsFunc(others, func(other manifest.RestoreEntry) bool {
		its, ok := claim(other)
		return ok && configtarget.ClaimsOverlap(own, its)
	})
}

// any says that the new save has settings of the earlier one.
func (k *keptSettings) any() bool { return k != nil && len(k.stays) > 0 }

// verifies adds the checks of the earlier save that are not of a module that left it or was read anew.
func (k *keptSettings) verifies(checks []manifest.VerifyEntry) []manifest.VerifyEntry {
	if k == nil {
		return checks
	}
	gone, stays := map[manifest.VerifyEntry]bool{}, map[manifest.VerifyEntry]bool{}
	for id, m := range k.Catalog {
		of := gone
		if k.stays[id] {
			of = stays
		}
		for _, check := range projectModuleVerifies(m) {
			of[check] = true
		}
	}
	for _, check := range k.save.Verify {
		if check.FromModule != "" && !k.stays[check.FromModule] || check.FromModule == "" && gone[check] && !stays[check] || slices.Contains(checks, check) {
			continue
		}
		checks = append(checks, check)
	}
	return checks
}

// unread gives the modules of the earlier save that stay as they are and could not be read then.
func (k *keptSettings) unread(read []*modules.Module) (known []string) {
	if k == nil {
		return nil
	}
	for _, id := range k.save.UnreadSettings {
		if !k.Drop[id] && !slices.ContainsFunc(read, func(m *modules.Module) bool { return m != nil && m.ID == id }) {
			known = append(known, id)
		}
	}
	return known
}

// copy brings a file or a folder of the earlier save to another name in the new one. A name that the save
// does not have is no error, because a restore entry can be optional.
func (k *keptSettings) copy(name, stagingRoot, to string) error {
	from, err := containedHostPath(k.root, name)
	if err != nil {
		return fmt.Errorf("capture bundle: the earlier save reads %q outside its folder: %w", name, err)
	}
	target, err := containedHostPath(stagingRoot, to)
	if err != nil {
		return fmt.Errorf("capture bundle: keep %q: %w", name, err)
	}
	if _, err := os.Lstat(from); os.IsNotExist(err) {
		return nil
	}
	return filepath.WalkDir(from, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, file)
		if err != nil {
			return err
		}
		there := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(there, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("capture bundle: %q of the earlier save is not a regular file", name)
		}
		if err := os.MkdirAll(filepath.Dir(there), 0o755); err != nil {
			return err
		}
		return copyFile(file, there)
	})
}

func portableSource(source string) string {
	return path.Clean(strings.ReplaceAll(strings.TrimSpace(source), `\`, "/"))
}

// isRelative says that source is a file of the save, and not one of the computer.
func isRelative(source string) bool {
	source = strings.TrimSpace(source)
	return source != "" && !strings.ContainsAny(source, "$%:") && !strings.HasPrefix(source, "~") && !strings.HasPrefix(portableSource(source), "/")
}

// below gives the rest of source inside root.
func below(root, source string) (string, bool) {
	source = portableSource(source)
	if source == root {
		return "", true
	}
	return strings.CutPrefix(source, root+"/")
}
