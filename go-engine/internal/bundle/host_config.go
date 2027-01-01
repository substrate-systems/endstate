// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"path"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// HostConfigProjection reports what ProjectConfigForHost changed.
type HostConfigProjection struct {
	// Replaced lists the modules whose platforms.<os> entries replaced the
	// captured ones.
	Replaced []string
	// NotCarried lists the modules left with no restore entry on the host.
	NotCarried []string
	// DroppedEntries counts Windows-only restore and verify entries (a
	// registry type or a %VAR% path) that no module entry replaced. The restore
	// entries of a module in NotCarried are not among them.
	DroppedEntries int
	// Unnamed are the dropped restore entries that name no module.
	Unnamed []manifest.RestoreEntry
	// Unknown are the dropped restore entries of a module that has others on the host, of
	// which neither the place nor the file comes with one of these. A Windows-only entry is
	// not among them.
	Unknown []manifest.RestoreEntry
}

// ProjectConfigForHost rewrites a captured manifest's config entries for the
// host OS goos. On Windows it changes nothing. On another OS, each module that
// declares platforms.<goos> has its captured restore entries replaced by
// those entries, pointed at the same captured payload directory, and its own
// verify entries replaced by its platforms.<goos> verify entries. A captured entry
// stays when across names its target for goos, or when the module had that target
// on goos in an earlier release. Every other Windows-only entry
// (modules.WindowsOnlyRestore, modules.WindowsOnlyVerify) is dropped, so the host
// never runs a registry entry or a literal %VAR% path. Restore stays opt-in; this
// only decides what an opted-in restore would do.
func ProjectConfigForHost(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) HostConfigProjection {
	var report HostConfigProjection
	// Of a save from another system the manifest has only entries for this one.
	if mf == nil || mf.DroppedConfig || goos == "" || goos == modules.PlatformWindows || len(mf.Restore)+len(mf.Verify) == 0 {
		return report
	}

	var order []string
	grouped := map[string][]manifest.RestoreEntry{}
	var restores []manifest.RestoreEntry
	for _, entry := range mf.Restore {
		if entry.FromModule == "" {
			if windowsOnlyEntry(entry) {
				report.DroppedEntries++
				report.Unnamed = append(report.Unnamed, entry)
				continue
			}
			restores = append(restores, entry)
			continue
		}
		if _, seen := grouped[entry.FromModule]; !seen {
			order = append(order, entry.FromModule)
		}
		grouped[entry.FromModule] = append(grouped[entry.FromModule], entry)
	}

	// A mapped module's own (Windows) verify entries were written into the
	// manifest without a module mark, so they are found by content; its
	// platforms.<goos> verify entries replace them below.
	replacedVerify := map[verifyKey]bool{}
	for _, moduleID := range order {
		mod := catalog[moduleID]
		if mod.PlatformFor(goos) == nil {
			continue
		}
		for _, verify := range mod.Verify {
			replacedVerify[declaredCheck(verify)] = true
		}
	}

	var verifies []manifest.VerifyEntry
	for _, entry := range mf.Verify {
		if replacedVerify[savedCheck(entry)] {
			continue
		}
		if modules.WindowsOnlyVerify(entry.Type, entry.Path) {
			report.DroppedEntries++
			continue
		}
		verifies = append(verifies, entry)
	}

	emptyLanes := map[string]bool{}
	for _, moduleID := range order {
		captured := grouped[moduleID]
		var kept []manifest.RestoreEntry
		mod := catalog[moduleID]
		if platform := mod.PlatformFor(goos); platform != nil {
			layoutID := capturedLayoutID(mf, moduleID, captured)
			for _, restore := range platform.Restore {
				entry := rewriteLegacyRestore(restore, layoutID)
				entry.FromModule, entry.LegacyCaptureID = moduleID, captured[0].LegacyCaptureID
				kept = append(kept, entry)
			}
			var dropped []manifest.RestoreEntry
			for _, entry := range captured {
				if entry.Place != "" { // the module brought the file to its place on goos
					kept = append(kept, entry)
					continue
				}
				if windowsOnlyEntry(entry) {
					continue
				}
				// The entry of a save from goos, whose place across names, or of an older save,
				// whose place the module does not have any more.
				_, former := mod.FormerTarget(goos, targetOf(entry))
				if former || slices.ContainsFunc(mod.Crossings(goos), func(c modules.Crossing) bool {
					return modules.SameTargetText(goos, c.On(goos), targetOf(entry))
				}) {
					kept = append(kept, entry)
				} else {
					dropped = append(dropped, entry)
				}
			}
			for _, entry := range dropped {
				if len(kept) > 0 && !slices.ContainsFunc(kept, func(other manifest.RestoreEntry) bool { return replaces(goos, other, entry) }) {
					report.Unknown = append(report.Unknown, entry)
				}
			}
			verifies = append(verifies, projectModuleVerifies(&modules.Module{Verify: platform.Verify})...)
			report.Replaced = append(report.Replaced, moduleID)
		} else {
			for _, entry := range captured {
				if !windowsOnlyEntry(entry) {
					kept = append(kept, entry)
				}
			}
			if len(kept) > 0 {
				report.DroppedEntries += len(captured) - len(kept)
			}
		}
		if len(kept) == 0 {
			report.NotCarried = append(report.NotCarried, moduleID)
			emptyLanes[moduleID] = true
			continue
		}
		restores = append(restores, kept...)
	}

	// A schema-v2 legacy lane must own at least one restore entry, so a module
	// left with none loses its lane as well.
	if len(emptyLanes) > 0 && len(mf.LegacyConfigLanes) > 0 {
		lanes := make([]manifest.LegacyConfigLane, 0, len(mf.LegacyConfigLanes))
		for _, lane := range mf.LegacyConfigLanes {
			if !emptyLanes[lane.ModuleID] {
				lanes = append(lanes, lane)
			}
		}
		mf.LegacyConfigLanes = lanes
	}
	mf.Restore, mf.Verify = restores, verifies
	return report
}

func targetOf(entry manifest.RestoreEntry) modules.RestoreDef {
	return modules.RestoreDef{Type: entry.Type, Target: entry.Target, Pattern: entry.Pattern, Key: entry.Key, ValueName: entry.ValueName}
}

// replaces reports whether other writes the place of entry on goos, or brings its file: it
// reads the same source, or a folder that holds it.
func replaces(goos string, other, entry manifest.RestoreEntry) bool {
	if modules.SameTargetText(goos, targetOf(other), targetOf(entry)) {
		return true
	}
	if other.Source == "" || entry.Source == "" {
		return false
	}
	from, file := path.Clean(strings.ReplaceAll(other.Source, `\`, "/")), path.Clean(strings.ReplaceAll(entry.Source, `\`, "/"))
	return from == file || strings.HasPrefix(file, from+"/")
}

// capturedLayoutID is the configs/<layout> directory that holds a module's
// captured payload: the schema-v2 lane's payload root, else the directory the
// captured entries already read from, else the module's directory name.
func capturedLayoutID(mf *manifest.Manifest, moduleID string, captured []manifest.RestoreEntry) string {
	for _, lane := range mf.LegacyConfigLanes {
		if lane.ModuleID == moduleID {
			return strings.TrimPrefix(path.Clean(lane.PayloadRoot), "configs/")
		}
	}
	for _, entry := range captured {
		source := strings.TrimPrefix(strings.ReplaceAll(entry.Source, `\`, "/"), "./")
		if rest, ok := strings.CutPrefix(source, "configs/"); ok {
			if layout, _, found := strings.Cut(rest, "/"); found && layout != "" {
				return layout
			}
		}
	}
	return legacyModuleDirName(moduleID)
}

// verifyKey identifies a verify entry by what it checks. Data is not in it: capture binds a
// registry assertion's expected data to the captured value, so it differs from the module's.
type verifyKey struct{ kind, command, path, valueName, valueType string }

func declaredCheck(verify modules.VerifyDef) verifyKey {
	return verifyKey{verify.Type, verify.Command, verify.Path, verify.ValueName, verify.ValueType}
}

func savedCheck(entry manifest.VerifyEntry) verifyKey {
	return verifyKey{entry.Type, entry.Command, entry.Path, entry.ValueName, entry.ValueType}
}

// HasOwnChecks reports whether one of checks comes from no module. A save has the checks of its
// modules without their names.
func HasOwnChecks(checks []manifest.VerifyEntry, catalog map[string]*modules.Module) bool {
	declared := map[verifyKey]bool{}
	for _, module := range catalog {
		for _, verify := range module.Verify {
			declared[declaredCheck(verify)] = true
		}
	}
	return slices.ContainsFunc(checks, func(entry manifest.VerifyEntry) bool { return !declared[savedCheck(entry)] })
}

func windowsOnlyEntry(entry manifest.RestoreEntry) bool {
	return modules.WindowsOnlyRestore(entry.Type, entry.Source, entry.Target)
}
