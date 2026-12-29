// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"path"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// WarningSettingsNeedALook says what a person has to look at in an app before they use the settings
// that a setup brings, because these can do harm on another computer.
const WarningSettingsNeedALook = "settings_need_a_look"

// ofLoginRule gives what the rule of module for the file that entry restores tells a person to look at
// first, and what the rule makes of such a file for a save. Without a rule it gives nothing.
func ofLoginRule(entry manifest.RestoreEntry, module *modules.Module) (look string, asSaved func([]byte) ([]byte, error)) {
	if module == nil || module.Capture == nil {
		return "", nil
	}
	name := path.Base(bundle.PortableSource(entry.Source))
	for _, file := range module.Capture.Files {
		if rule := module.WithoutLoginRule(file.Source); rule != nil && strings.EqualFold(path.Base(bundle.PortableSource(file.Dest)), name) {
			return rule.Setup, bundle.AsSaved(rule)
		}
	}
	return "", nil
}

// addLook adds what the module of entry says about its file, once.
func addLook(all []CommandWarning, entry manifest.RestoreEntry, moduleID string) []CommandWarning {
	warning := CommandWarning{Code: WarningSettingsNeedALook, ModuleID: cmp.Or(entry.FromModule, moduleID), Message: entry.LookFirst}
	if warning.Message == "" || hasWarning(all, warning) {
		return all
	}
	return append(all, warning)
}

// looksBefore gives the sentences for a plan, which has no results: of the entries that filter and only
// select, when the save has the file.
func (o *restoreEntryOwners) looksBefore(entries []manifest.RestoreEntry, filter string, only *onlySettings) (out []CommandWarning) {
	scope := parseConfigRestoreFilter(filter)
	for _, entry := range entries {
		if entry.LookFirst == "" || !configRestoreFilterIncludes(scope, entry.FromModule) || only != nil && !only.modules[entry.FromModule] {
			continue
		}
		o.filesOf(bundle.PortableSource(entry.Source), func(string, int64) bool {
			out = addLook(out, entry, "")
			return false
		})
	}
	return out
}

// looksAfter gives the sentences for a run and its preview: of the files that results write. A file
// that was already the same is one that the person had before.
func (inputs *configRestoreInputs) looksAfter(results []restore.RestoreResult) (out []CommandWarning) {
	type actionKey struct{ capture, id string }
	written := map[actionKey]bool{}
	for _, item := range results {
		if item.Status == "restored" {
			written[actionKey{item.CaptureID, item.ID}] = true
		}
	}
	look := func(captureID, moduleID string, entries []manifest.RestoreEntry) {
		for i, action := range convertToActions(entries) {
			if written[actionKey{captureID, action.ID}] {
				out = addLook(out, entries[i], moduleID)
			}
		}
	}
	for _, lane := range inputs.legacyLanes {
		look(lane.captureID, lane.moduleID, lane.restoreEntries)
	}
	look("", "", inputs.ordinaryRestores)
	return out
}
