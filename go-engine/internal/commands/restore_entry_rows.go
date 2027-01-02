// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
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
	// SourceLeadsTo is the place outside the setup that Source leads to through a link
	// inside the setup.
	SourceLeadsTo string `json:"sourceLeadsTo,omitempty"`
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
	// DisplayName is the name that this engine's catalogue has for Module. It never comes
	// from the setup, so a row without Module has none.
	DisplayName string `json:"displayName,omitempty"`
	// ClaimedModule is the module that the setup names, when the catalogue does not
	// confirm it.
	ClaimedModule string `json:"claimedModule,omitempty"`
	// Message is for a config set that the engine made from a saved Windows value: which value
	// comes and which one it replaces, or why it cannot come now.
	Message string `json:"message,omitempty"`
	// Selected says whether --restore-filter and --only both select the row. A plan
	// says it only with one of these flags.
	Selected *bool `json:"selected,omitempty"`
}

// restoreSelection is what the flags of a run select. It comes from the lists and from the
// file alone, never from what is installed, and it is the one answer for actions,
// settings, configResolutions and restoreEntries. It is nil for a run without a flag that
// selects.
type restoreSelection struct {
	filter   map[string]struct{} // the value of --restore-filter
	captures map[string]bool     // config sets and lanes, by capture ID
	entries  *restoreEntrySelection
	only     *onlySettings               // nil for everything
	home     *manifest.HomeManagerConfig // what the run keeps of the homeManager configuration
}

// newRestoreSelection reads inputs after --restore-filter, whose value is filter, and
// --only have limited them.
func newRestoreSelection(inputs configRestoreInputs, filter string, only *onlySettings, home *manifest.HomeManagerConfig) *restoreSelection {
	selection := &restoreSelection{filter: parseConfigRestoreFilter(filter), captures: map[string]bool{}, entries: inputs.selection, only: only, home: home}
	for _, source := range inputs.generationSources {
		selection.captures[source.source.CaptureID] = source.selected && !only.waitsFor(source.source.ModuleID)
	}
	for _, lane := range inputs.legacyLanes {
		selection.captures[lane.captureID] = lane.selected
	}
	return selection
}

// planSelection is the selection of a plan, which prepares no restore, for the value of
// --restore-filter and for --only. mf has every config set of the file, and home is what
// the flags keep. It is nil without both flags.
func planSelection(mf *manifest.Manifest, value string, owners *restoreEntryOwners, only *onlySettings, home *manifest.HomeManagerConfig) *restoreSelection {
	filter := parseConfigRestoreFilter(value)
	if len(filter) == 0 && only == nil {
		return nil
	}
	selection := &restoreSelection{filter: filter, captures: map[string]bool{}, only: only, home: home}
	if len(filter) > 0 {
		selection.entries = &restoreEntrySelection{filter: filter, owners: owners}
	}
	for _, set := range mf.ConfigCaptures {
		selection.captures[set.CaptureID] = configRestoreFilterIncludes(filter, set.ModuleID) &&
			only.takes(set.ModuleID) && !only.waitsFor(set.ModuleID)
	}
	return selection
}

// app reports a row of actions[].
func (s *restoreSelection) app(id string) bool {
	return s == nil || s.only == nil || !s.only.left[id]
}

// setting reports a preference. Only a run with its app writes one.
func (s *restoreSelection) setting(r portable.Result) bool {
	return s == nil || s.app(r.AppID) && configRestoreFilterIncludes(s.filter, r.ModuleID) && s.only.takes(r.ModuleID)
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
	selected := (laneSelected || !inLane) && s.entries.selects(entry) && (s.only == nil || s.only.owns(entry))
	return &selected
}

// homeManager reports the homeManager configuration, which a run keeps whole or not at all.
func (s *restoreSelection) homeManager() *bool {
	if s == nil {
		return nil
	}
	selected := s.home != nil
	return &selected
}

// checks gives the entries of verify that s selects. An entry belongs to each module of
// catalog that has this check, because a capture copies the checks of a module without its
// name. Every other one is part of the setup's own part, and so is a path on a network share.
// An entry that names its module holds a captured value, and follows what the run restored.
func (s *restoreSelection) checks(entries []manifest.VerifyEntry, catalog map[string]*modules.Module) (selected []manifest.VerifyEntry) {
	owners := map[manifest.VerifyEntry][]string{}
	for id, module := range catalog {
		checks := slices.Clone(module.Verify)
		for _, platform := range module.Platforms {
			checks = append(checks, platform.Verify...)
		}
		for _, c := range checks {
			check := manifest.VerifyEntry{Type: c.Type, Command: c.Command, Path: c.Path, ValueName: c.ValueName, ValueType: c.ValueType}
			owners[check] = append(owners[check], id)
		}
	}
	_, named := s.filter[manifestEntriesWord]
	own := (named || len(s.filter) == 0) && (s.only == nil || s.only.own)
	for _, entry := range entries {
		check := entry
		check.Data = "" // the captured value, where the module has its own
		ids := owners[check]
		if verifySharePath(entry) != "" {
			ids = nil
		}
		if entry.FromModule != "" && (s.only == nil || s.only.held[entry.FromModule].app == "") || len(ids) == 0 && own || slices.ContainsFunc(ids, func(id string) bool {
			return configRestoreFilterIncludes(s.filter, id) && s.only.takes(id) && !s.only.waitsFor(id)
		}) {
			selected = append(selected, entry)
		}
	}
	return selected
}

// restoreEntryRows returns the rows of a plan, whose manifest is not yet projected for
// this system, and what to say about them. It changes nothing, and reads no content of a
// source or a target. It looks only whether a source is inside the setup, and is a folder.
func restoreEntryRows(mf *manifest.Manifest, owners *restoreEntryOwners, selection *restoreSelection) ([]RestoreEntryRow, []CommandWarning) {
	host := *mf
	projectHostConfig(&host, owners.catalog)
	flags := restoreSelection{}
	if selection != nil {
		flags = *selection
	}
	warnings := homeSecretsWarning(&host, owners.catalog, hostOSFn(), selection)
	return hostRestoreRows(&host, owners, selection), append(warnings, owners.unknownWarnings(&host, flags.filter, flags.only)...)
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
				action.Target, action.TargetExpanded = personal, true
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
		if capture.Crossed != nil {
			row.Message = capture.Crossed.Message
		}
		rows = append(rows, row)
	}
	if activatesHomeSection(mf, catalog, hostOSFn(), nil) {
		selected := selection.homeManager()
		if selected != nil && *selected {
			*selected = activatesHomeSection(mf, catalog, hostOSFn(), selection)
		}
		rows = append(rows, homeManagerRows(mf.HomeManager, home, selected)...)
	}
	for i, row := range rows {
		if module := catalog[row.Module]; module != nil {
			rows[i].DisplayName = strings.TrimSpace(module.DisplayName)
		}
		if row.Source != "" || row.Type != rowHomeManager && row.Type != rowHomeManagerFile { // settings and secrets have no source
			action := restore.RestoreAction{Type: row.Type, Source: row.Source}
			rows[i].Folder = owners.sourceIsFolder(action)
			rows[i].SourceLeadsTo = restore.SourceLeadsTo(action, owners.folders)
		}
	}
	return rows
}

// activatesHomeSection reports whether a restore on goos activates a Home Manager
// configuration that has the homeManager section of mf. A section with nothing but secrets
// makes none: it needs a config set of selection that Home Manager places. A nil selection
// has every set.
func activatesHomeSection(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string, selection *restoreSelection) bool {
	declared := mf.HomeManager
	if declared == nil || goos == modules.PlatformWindows { // Windows has no Home Manager
		return false
	}
	if declared.Settings != nil || declared.Config != "" || declared.Flake != "" {
		return true
	}
	return len(declared.Secrets) > 0 && slices.ContainsFunc(mf.ConfigCaptures, func(set manifest.ConfigCapture) bool {
		module, selected := catalog[set.ModuleID], selection.capture(set.CaptureID)
		return module != nil && (selected == nil || *selected) &&
			(module.Realization == modules.RealizationHomeManager || module.Platforms[goos].Realization == modules.RealizationHomeManager)
	})
}

// homeSecretsWarning says that the run places none of the secrets that the homeManager
// section names, because it activates no configuration that has them.
func homeSecretsWarning(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string, selection *restoreSelection) []CommandWarning {
	kept := selection.homeManager()
	if mf.HomeManager == nil || len(mf.HomeManager.Secrets) == 0 || kept != nil && !*kept || goos == modules.PlatformWindows ||
		activatesHomeSection(mf, catalog, goos, selection) {
		return nil
	}
	return []CommandWarning{{Code: WarningHomeSecretsNotPlaced,
		Message: "The setup names secrets for Home Manager, but this run has no configuration that would place them, so they do not come."}}
}

// homeManagerRows returns a row for the configuration and one for each file that its
// settings or its secrets place.
func homeManagerRows(declared *manifest.HomeManagerConfig, home string, selected *bool) []RestoreEntryRow {
	source := declared.Flake
	if source == "" {
		source = declared.Config
	}
	rows := []RestoreEntryRow{{
		Type: rowHomeManager, Source: source, Selected: selected,
	}}
	var files map[string]string
	if declared.Settings != nil {
		files = declared.Settings.Files
	}
	for _, target := range slices.Sorted(maps.Keys(files)) {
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
		rows = append(rows, RestoreEntryRow{Type: rowHomeManagerFile, Target: expanded, Source: files[target], Selected: selected})
	}
	var secrets []string
	for _, secret := range declared.Secrets {
		if secret.Env == "" { // with a variable it places no file
			secrets = append(secrets, filepath.Join(home, strings.TrimPrefix(secret.Name, "~/")))
		}
	}
	slices.Sort(secrets)
	for _, target := range secrets { // the place alone, not what the secret refers to
		rows = append(rows, RestoreEntryRow{Type: rowHomeManagerFile, Target: target, Selected: selected})
	}
	return rows
}
