// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// The types of the rows that are not a restore entry.
const (
	rowConfigSet       = "config-set"
	rowHomeManager     = "home-manager"
	rowHomeManagerFile = "home-manager-file"
)

// RestoreEntryRow says what a restore can write, before anything runs: one restore
// entry, one captured config set, the homeManager configuration, or a file that this
// configuration declares.
type RestoreEntryRow struct {
	Type string `json:"type"`
	// Target is expanded as the restore expands it. A config set takes its targets
	// from the catalogue, and a configuration names none.
	Target string `json:"target,omitempty"`
	// OtherTarget is the place that the entry writes instead of Target when a
	// package other than the module's Flatpak provides the app.
	OtherTarget string `json:"otherTarget,omitempty"`
	Source      string `json:"source,omitempty"`
	// Folder says that Source is a folder inside the setup. Everything in it is written
	// below Target.
	Folder bool `json:"folder,omitempty"`
	// Pattern selects the files that delete-glob deletes inside Target.
	Pattern string `json:"pattern,omitempty"`
	// Key, ValueName, ValueType and Data describe a registry-set entry.
	Key       string `json:"key,omitempty"`
	ValueName string `json:"valueName,omitempty"`
	ValueType string `json:"valueType,omitempty"`
	Data      string `json:"data,omitempty"`
	// CaptureID and ConfigSetID identify a config set in configResolutions too.
	CaptureID   string `json:"captureId,omitempty"`
	ConfigSetID string `json:"configSetId,omitempty"`
	// Module is the module that the entry or the config set belongs to: this engine's
	// catalogue has it, with the target of the entry.
	Module string `json:"module,omitempty"`
	// ClaimedModule is the module that the setup names, when the catalogue does not
	// confirm it.
	ClaimedModule string `json:"claimedModule,omitempty"`
	// Selected says whether --restore-filter and --only select the row. A command
	// that takes no filter leaves it out.
	Selected *bool `json:"selected,omitempty"`
}

// restoreSelection is what the flags of a run select. It is nil for a command that takes
// no filter.
type restoreSelection struct {
	captures map[string]bool // config sets and lanes, by capture ID
	entries  *restoreEntrySelection
	home     bool
}

func newRestoreSelection(inputs configRestoreInputs, home bool) *restoreSelection {
	selection := &restoreSelection{captures: map[string]bool{}, entries: inputs.selection, home: home}
	for _, source := range inputs.generationSources {
		selection.captures[source.source.CaptureID] = source.selected
	}
	for _, lane := range inputs.legacyLanes {
		selection.captures[lane.captureID] = lane.selected
	}
	return selection
}

func (s *restoreSelection) capture(id string) *bool {
	if s == nil {
		return nil
	}
	selected := s.captures[id]
	return &selected
}

// entry reports a restore entry. Its lane decides too, because --only leaves out lanes.
func (s *restoreSelection) entry(entry manifest.RestoreEntry, lane string) *bool {
	if s == nil {
		return nil
	}
	laneSelected, inLane := s.captures[lane]
	selected := (laneSelected || !inLane) && s.entries.selects(entry)
	return &selected
}

func (s *restoreSelection) homeManager() *bool {
	if s == nil {
		return nil
	}
	selected := s.home
	return &selected
}

// restoreEntryRows returns the rows of a manifest that is not yet projected for this
// system. It changes nothing, and reads no content of a source or a target. It looks only
// whether a source inside the setup is a folder.
func restoreEntryRows(mf *manifest.Manifest, manifestPath string, catalog map[string]*modules.Module) []RestoreEntryRow {
	host := *mf
	projectHostConfig(&host, catalog)
	owners := newRestoreEntryOwners(catalog, manifestPath, "")
	if manifest.IsBundlePath(manifestPath) {
		owners.inArchive(manifestPath)
	}
	return hostRestoreRows(&host, owners, nil)
}

// hostRestoreRows returns a row for each restore entry that the manifest has for this
// system, the entries of schema 2 legacy lanes included, for each config set and for
// the homeManager configuration, whether or not the run selects it.
func hostRestoreRows(mf *manifest.Manifest, owners *restoreEntryOwners, selection *restoreSelection) []RestoreEntryRow {
	home, _ := os.UserHomeDir()
	catalog := owners.catalog
	var rows []RestoreEntryRow
	for i, action := range convertToActions(mf.Restore) {
		entry := mf.Restore[i]
		lane := entry.LegacyCaptureID
		if lane == "" && entry.FromModule != "" {
			lane = bundle.LegacyCaptureID(entry.FromModule)
		}
		row := RestoreEntryRow{
			Type: action.Type, Target: restore.DescribeTarget(action), Source: action.Source, Pattern: action.Pattern,
			Key: action.Key, ValueName: action.ValueName, ValueType: action.ValueType, Data: action.Data,
			Module: owners.owner(entry), Selected: selection.entry(entry, lane),
		}
		if row.Module == "" {
			row.ClaimedModule = resolveRestoreEntryModule(entry, catalog)
		}
		if row.Type == "" {
			row.Type = "copy"
		}
		// placeFiles moves only the entries that name their module.
		if hostOSFn() == "linux" && flatpakModule(catalog, entry.FromModule) != nil {
			if personal, ok := personalTarget(home, action.Target); ok {
				action.Target = personal
				row.OtherTarget = restore.DescribeTarget(action)
			}
		}
		rows = append(rows, row)
	}
	for _, capture := range mf.ConfigCaptures {
		row := RestoreEntryRow{
			Type: rowConfigSet, Source: capture.PayloadRoot, CaptureID: capture.CaptureID, ConfigSetID: capture.ConfigSetID,
			Selected: selection.capture(capture.CaptureID),
		}
		if catalog[capture.ModuleID] != nil {
			row.Module = capture.ModuleID
		} else {
			row.ClaimedModule = capture.ModuleID
		}
		rows = append(rows, row)
	}
	rows = append(rows, homeManagerRows(mf.HomeManager, home, selection.homeManager())...)
	for i, row := range rows {
		if row.Type != rowHomeManager || row.Source != "" { // its settings have no source
			rows[i].Folder = owners.sourceIsFolder(restore.RestoreAction{Type: row.Type, Source: row.Source})
		}
	}
	return rows
}

// homeManagerRows returns a row for the configuration and one for each file that its
// settings declare. Windows has no Home Manager.
func homeManagerRows(declared *manifest.HomeManagerConfig, home string, selected *bool) []RestoreEntryRow {
	if declared == nil || hostOSFn() == modules.PlatformWindows {
		return nil
	}
	source := declared.Flake
	if source == "" {
		source = declared.Config
	}
	rows := []RestoreEntryRow{{
		Type: rowHomeManager, Source: source, Selected: selected,
	}}
	if declared.Settings == nil {
		return rows
	}
	targets := make([]string, 0, len(declared.Settings.Files))
	for target := range declared.Settings.Files {
		targets = append(targets, target)
	}
	slices.Sort(targets)
	for _, target := range targets {
		// Home Manager reads any other form as a path below the home folder.
		expanded := filepath.Join(home, strings.TrimPrefix(target, "~/"))
		if strings.HasPrefix(target, "${") {
			expanded = target // the activation refuses one that does not resolve
			// The generated configuration keeps the default XDG folders of Home
			// Manager, whatever the environment of this process says.
			if resolved, err := config.ResolveEnginePath(target, config.PathEnvironment{GOOS: "linux", Home: home}); err == nil {
				expanded = resolved
			}
		}
		rows = append(rows, RestoreEntryRow{Type: rowHomeManagerFile, Target: expanded, Source: declared.Settings.Files[target], Selected: selected})
	}
	return rows
}
