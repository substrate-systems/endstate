// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"path"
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
	// registry type or a %VAR% path) that no module entry replaced.
	DroppedEntries int
	// Unnamed are the dropped restore entries that name no module.
	Unnamed []manifest.RestoreEntry
}

// ProjectConfigForHost rewrites a captured manifest's config entries for the
// host OS goos. On Windows it changes nothing. On another OS, each module that
// declares platforms.<goos> has its captured restore entries replaced by
// those entries, pointed at the same captured payload directory, and its own
// verify entries replaced by its platforms.<goos> verify entries. A captured entry
// with a target that the module had on goos in an earlier release stays. Every other
// Windows-only entry (modules.WindowsOnlyRestore, modules.WindowsOnlyVerify)
// is dropped, so the host never runs a registry entry or a literal %VAR% path. Restore stays opt-in; this only decides what an opted-in
// restore would do.
func ProjectConfigForHost(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) HostConfigProjection {
	var report HostConfigProjection
	if mf == nil || goos == "" || goos == modules.PlatformWindows || len(mf.Restore)+len(mf.Verify) == 0 {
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
			replacedVerify[verifyKey{verify.Type, verify.Command, verify.Path, verify.ValueName, verify.ValueType}] = true
		}
	}

	var verifies []manifest.VerifyEntry
	for _, entry := range mf.Verify {
		// Data is left out of the key: capture binds a registry assertion's
		// expected data to the captured value, so it differs from the module's.
		if replacedVerify[verifyKey{entry.Type, entry.Command, entry.Path, entry.ValueName, entry.ValueType}] {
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
			for _, entry := range captured {
				// The entry of an older save, whose place the module does not have any more.
				if _, former := mod.FormerTarget(goos, modules.RestoreDef{
					Type: entry.Type, Target: entry.Target, Pattern: entry.Pattern, Key: entry.Key, ValueName: entry.ValueName,
				}); former && !windowsOnlyEntry(entry) {
					kept = append(kept, entry)
				}
			}
			verifies = append(verifies, projectModuleVerifies(&modules.Module{Verify: platform.Verify})...)
			report.Replaced = append(report.Replaced, moduleID)
		} else {
			for _, entry := range captured {
				if windowsOnlyEntry(entry) {
					report.DroppedEntries++
					continue
				}
				kept = append(kept, entry)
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

// verifyKey identifies a verify entry by what it checks.
type verifyKey struct{ kind, command, path, valueName, valueType string }

func windowsOnlyEntry(entry manifest.RestoreEntry) bool {
	return modules.WindowsOnlyRestore(entry.Type, entry.Source, entry.Target)
}
