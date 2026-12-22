// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// RestoreEntryRow says what one restore entry writes, before anything runs.
type RestoreEntryRow struct {
	Type   string `json:"type"`
	Target string `json:"target"` // expanded as the restore expands it
	// OtherTarget is the place that the entry writes instead of Target when a
	// package other than the module's Flatpak provides the app.
	OtherTarget string `json:"otherTarget,omitempty"`
	Source      string `json:"source,omitempty"`
	// Pattern selects the files that delete-glob deletes inside Target.
	Pattern string `json:"pattern,omitempty"`
	// Key, ValueName, ValueType and Data describe a registry-set entry.
	Key       string `json:"key,omitempty"`
	ValueName string `json:"valueName,omitempty"`
	ValueType string `json:"valueType,omitempty"`
	Data      string `json:"data,omitempty"`
	// ClaimedModule is the module that the setup names for the entry. The
	// catalogue has not confirmed it.
	ClaimedModule string `json:"claimedModule,omitempty"`
}

// restoreEntryRows returns a row for each restore entry that apply can run on
// this system, the entries of schema 2 legacy lanes included. It reads only the
// manifest and the catalogue, and looks up neither a source nor a target.
func restoreEntryRows(mf *manifest.Manifest, catalog map[string]*modules.Module) []RestoreEntryRow {
	if len(mf.Restore) == 0 {
		return nil
	}
	host := *mf
	projectHostConfig(&host, catalog)
	home, _ := os.UserHomeDir()
	rows := make([]RestoreEntryRow, 0, len(host.Restore))
	for i, action := range convertToActions(host.Restore, "") {
		row := RestoreEntryRow{
			Type: action.Type, Target: restore.DescribeTarget(action), Source: action.Source, Pattern: action.Pattern,
			Key: action.Key, ValueName: action.ValueName, ValueType: action.ValueType, Data: action.Data,
			ClaimedModule: resolveRestoreEntryModule(host.Restore[i], catalog),
		}
		if row.Type == "" {
			row.Type = "copy"
		}
		// placeFiles moves only the entries that name their module.
		if hostOSFn() == "linux" && flatpakModule(catalog, host.Restore[i].FromModule) != nil {
			if personal, ok := personalTarget(home, action.Target); ok {
				action.Target = personal
				row.OtherTarget = restore.DescribeTarget(action)
			}
		}
		rows = append(rows, row)
	}
	return rows
}
