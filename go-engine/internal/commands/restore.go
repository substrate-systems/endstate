// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// RestoreFlags holds the parsed CLI flags for the restore command.
type RestoreFlags struct {
	// Manifest is the path to the .jsonc manifest file or to a save in an archive.
	Manifest string
	// EnableRestore must be true for restore to proceed (opt-in safety).
	EnableRestore bool
	// DryRun previews restore operations without making changes.
	DryRun bool
	// Export is the path to the export directory for Model B source resolution.
	Export string
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// RestoreFilter limits restore to entries matching specific module IDs
	// (comma-separated).
	RestoreFilter string
	// RestoreTargets contains repeatable capture-to-target mappings. Command
	// orchestration validates these against generation-aware capture IDs.
	RestoreTargets []string
}

// RestoreData is the data payload for the restore command JSON envelope.
type RestoreData struct {
	Results     []restore.RestoreResult `json:"results"`
	JournalPath string                  `json:"journalPath,omitempty"`
	DryRun      bool                    `json:"dryRun"`
	Warnings    []CommandWarning        `json:"warnings,omitempty"`
	// RestoreEntries lists what a restore of this manifest can write.
	RestoreEntries []RestoreEntryRow `json:"restoreEntries,omitempty"`
	*ConfigResultFields
	runID     string
	flags     *RestoreFlags // as the person gave them, for the commands of the text
	onlyApply string        // what the setup has and only an apply sets
}

// RunRestore executes the restore command: loads the manifest, converts
// RestoreEntries to RestoreActions, runs restore, writes the journal, and
// returns an envelope.
func RunRestore(flags RestoreFlags) (interface{}, *envelope.Error) {
	result, err := answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runRestore(notes, flags) })
	if r, ok := result.(*RestoreData); ok && r != nil {
		r.flags = &flags
	}
	return result, err
}

func runRestore(notes *commandNotes, flags RestoreFlags) (interface{}, *envelope.Error) {
	runID := buildRunID("restore")
	emitter := events.NewEmitter(runID, flags.Events == "jsonl")
	if validationErr := preflightActiveValidationSandboxPaths(validationSandboxTarget("manifest.input", flags.Manifest)); validationErr != nil {
		return nil, validationErr
	}

	// --- 1. Load manifest ---
	mf, envelopeErr := loadManifest(flags.Manifest)
	if envelopeErr != nil {
		return nil, envelopeErr
	}
	notes.add(aboutTheSave(mf)...)
	restoreOff := envelope.NewError(envelope.ErrRestoreFailed, "Restore entries found but --enable-restore not specified.").
		WithRemediation("Add --enable-restore to enable restore operations.")
	archive := bundle.IsBundle(flags.Manifest)
	mf.Verify = nil // a restore runs no check, so it has none to leave out
	repoRoot := resolveRepoRootFn()
	placementCatalog := placementCatalogOf(mf, "", repoRoot, placementGOOS())
	whole := placementCatalog
	if len(mf.Restore) > 0 { // an older or hand-made setup does not say what its apps only keep
		whole = hostCatalog(whole, repoRoot)
	}
	leaveKeptOnly(mf, whole)
	takeSaved(mf, placementCatalog, placementGOOS(), newRestoreEntryOwners(placementCatalog, flags.Manifest, flags.Export))
	notes.add(missingFromSave(mf, mf, nil, mf.HomeManager, whole)...)
	if needsHostConfigProjection(mf) {
		notes.add(projectHostConfig(mf, placementCatalog)...)
	}
	brings := "apply"
	if archive { // apply does not unpack one
		brings = "rebuild"
	}
	notes.add(leftToApply(mf, placementCatalog, flags.RestoreFilter, placementGOOS(), brings)...)
	if archive && !flags.EnableRestore && len(mf.ConfigCaptures) > 0 {
		return nil, restoreOff // only the unpacked files could say more about these sets
	}
	// Placement identifies the saved files and config sets this restore can use.
	// Wait before extracting their archive.
	if archive && flags.EnableRestore && len(mf.Restore)+len(mf.ConfigCaptures)+len(mf.LegacyConfigLanes) > 0 {
		release, busy := usePackageManagers(emitter, "restore")
		if busy != nil {
			return nil, busy
		}
		defer release()
		extracted, remove, failure := unpackSave(flags.Manifest, "restore.bundle.extraction", mf)
		if failure != nil {
			return nil, failure
		}
		defer remove()
		flags.Manifest = extracted
	}
	configRuntime, configInputErr := newConfigRestoreRuntime(configRestoreBuildRequest{
		Manifest:       mf,
		ManifestPath:   flags.Manifest,
		RepoRoot:       repoRoot,
		RestoreFilter:  flags.RestoreFilter,
		RestoreTargets: flags.RestoreTargets,
		Export:         flags.Export,
		Catalog:        placementCatalog,
	})
	if configInputErr != nil {
		return nil, configInputErr
	}
	configRuntime.notes = notes
	if flags.EnableRestore {
		notes.add(configRuntime.inputs.selection.leftOutWarnings(mf.Restore, mf.ConfigCaptures)...)
		notes.add(configRuntime.inputs.entryOwners(placementCatalog, flags.Manifest, flags.Export).
			unknownWarnings(mf, parseConfigRestoreFilter(flags.RestoreFilter), nil)...)
	}

	if !configRuntime.inputs.hasConfigPayloads && len(mf.Restore) == 0 {
		return &RestoreData{
			Results:   []restore.RestoreResult{},
			DryRun:    flags.DryRun,
			onlyApply: onlyApplySets(mf, flags.RestoreFilter),
		}, nil
	}

	// Check opt-in.
	if !flags.EnableRestore && !configRuntime.inputs.hasConfigPayloads {
		return nil, restoreOff
	}

	// With restore off only the look for the targets of the sets asks a package manager.
	if flags.EnableRestore || len(mf.ConfigCaptures) > 0 {
		release, busy := usePackageManagers(emitter, "restore")
		if busy != nil {
			return nil, busy
		}
		defer release()
	}
	evidence := newStandaloneConfigRestoreEvidenceSource(mf.Apps)
	session := newConfigRestoreExecutionSession(configRuntime, evidence)
	preview, previewErr := session.Preview(context.Background())
	if previewErr != nil {
		return nil, configRestoreInternalError(previewErr.Error())
	}
	options := restoreConfigRestoreExecutionOptions(flags, runID, repoRoot, emitter)
	if currentValidationMode != nil {
		catalog := configRuntime.catalog.ModuleCatalog()
		if len(catalog) == 0 && repoRoot != "" {
			loaded, catalogErr := loadModuleCatalogFn(repoRoot)
			if catalogErr != nil {
				return nil, validationPreflightFailureEnvelope(currentValidationSession, "modules", "module-catalog")
			}
			catalog = loaded
		}
		selectedModules := validationSelectedRestoreModules(configRuntime, catalog)
		instances, instanceErr := validationDiscoverCommandInstances(selectedModules, mf.Apps)
		if instanceErr != nil {
			return nil, validationPreflightFailureEnvelope(currentValidationSession, "instances", "instance-discovery")
		}
		targets := []validationProductionSandboxTarget{validationSandboxTarget("manifest.input", flags.Manifest)}
		for _, target := range []struct{ coordinate, path string }{
			{"restore.state", options.StateDir}, {"restore.backup", options.BackupDir},
			{"restore.journal", options.JournalLogsDir}, {"restore.export", options.ExportRoot},
		} {
			if target.path != "" {
				targets = append(targets, validationSandboxTarget(target.coordinate, target.path))
			}
		}
		for _, source := range configRuntime.inputs.generationSources {
			if source.selected && source.payloadRoot != "" {
				targets = append(targets, validationSandboxTarget("restore.payload", source.payloadRoot))
			}
		}
		for _, set := range preview.Sets {
			for _, target := range set.TargetInstances {
				if target.Root != "" {
					targets = append(targets, validationSandboxTarget("restore.target-instance", target.Root))
				}
			}
		}
		if validationErr := preflightActiveValidationCommand(validationProductionModulePreflight{
			Catalog: catalog, Modules: selectedModules, Manifest: mf,
			PortableRoot: validationManifestPortableRoot(flags.Manifest),
			ConfigPlans:  validationConfigPlansFromManifest(mf), Instances: instances, SandboxTargets: targets,
		}); validationErr != nil {
			return nil, validationErr
		}
	}
	// This command activates no homeManager configuration, so the list has none.
	// The list is made before the restore changes what is at a target.
	listed := *mf
	listed.HomeManager = nil
	catalog := configRuntime.catalog.ModuleCatalog()
	if len(catalog) == 0 {
		catalog = hostCatalog(whole, repoRoot)
	}
	restoreRows := hostRestoreRows(&listed, configRuntime.inputs.entryOwners(catalog, flags.Manifest, flags.Export),
		newRestoreSelection(configRuntime.inputs, flags.RestoreFilter, nil, nil))
	for i := range restoreRows {
		restoreRows[i].OtherTarget = "" // only a run that installs the app moves its files
	}
	if flags.EnableRestore && !flags.DryRun {
		if ended := nobodyWatches(emitter, "restore"); ended != nil {
			return nil, ended
		}
	}
	execution, executeErr := session.Execute(context.Background(), options)
	var configFields *ConfigResultFields
	if configRuntime.inputs.hasConfigPayloads {
		configFields = NewConfigResultFields(execution.Plan.Sets, execution.RestoreItems)
	}

	data := &RestoreData{
		RestoreEntries:     restoreRows,
		Results:            execution.Results,
		JournalPath:        execution.JournalPath,
		DryRun:             flags.DryRun,
		ConfigResultFields: configFields,
		runID:              runID,
		onlyApply:          onlyApplySets(mf, flags.RestoreFilter),
	}
	return data, executeErr
}

// onlyApplySets names what filter selects of mf and this command does not set, or "".
func onlyApplySets(mf *manifest.Manifest, filter string) string {
	selected := &restoreSelection{filter: parseConfigRestoreFilter(filter)}
	preferences := slices.ContainsFunc(mf.Settings, func(s manifest.PortableSetting) bool {
		return selected.setting(portable.Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID})
	})
	home := mf.HomeManager != nil && !leaveOutHomeManager(&manifest.Manifest{HomeManager: mf.HomeManager}, filter)
	switch {
	case preferences && home:
		return "the preferences and the configuration of Home Manager"
	case preferences:
		return "the preferences"
	case home:
		return "the configuration of Home Manager"
	}
	return ""
}

func restoreConfigRestoreExecutionOptions(
	flags RestoreFlags,
	runID string,
	repoRoot string,
	emitter *events.Emitter,
) configRestoreExecutionOptions {
	manifestDir, _ := filepath.Abs(filepath.Dir(flags.Manifest))
	exportRoot := ""
	if flags.Export != "" {
		exportRoot, _ = filepath.Abs(flags.Export)
	}
	stateDir, logsDir := restoreDirectories(repoRoot)
	options := configRestoreExecutionOptions{
		RestoreEnabled: flags.EnableRestore, DryRun: flags.DryRun,
		RunID: runID, StateDir: stateDir, ManifestPath: flags.Manifest,
		ManifestDir: manifestDir, ExportRoot: exportRoot,
		BackupDir: filepath.Join(stateDir, "backups", runID), JournalLogsDir: logsDir,
		Emitter: emitter, ValidationContext: currentValidationMode,
	}
	options.HostBoundary = newConfigRestoreHostBoundary(currentValidationMode)
	options.Registry, options.ProcessObserver = newConfigRestorePlatformAdapters(currentValidationMode)
	return options
}

// convertToActions converts manifest RestoreEntry items to
// restore.RestoreAction items.
func convertToActions(entries []manifest.RestoreEntry) []restore.RestoreAction {
	var actions []restore.RestoreAction
	usedIDs := make(map[string]struct{}, len(entries))
	taken := map[string]int{} // the last suffix of an ID, so that thousands of equal entries do not count from 2 each
	for _, e := range entries {
		// Generate a deterministic ID.
		restoreType := e.Type
		if restoreType == "" {
			restoreType = "copy"
		}
		var id string
		switch restoreType {
		case "delete-glob":
			id = fmt.Sprintf("delete-glob:%s/%s", filepath.ToSlash(e.Target), e.Pattern)
		case "registry-set":
			id = fmt.Sprintf("registry-set:%s\\%s", e.Key, e.ValueName)
		default:
			id = fmt.Sprintf("%s:%s->%s", restoreType, filepath.ToSlash(e.Source), filepath.ToSlash(e.Target))
		}

		action := restore.RestoreAction{
			Type:           e.Type,
			Source:         e.Source,
			Target:         e.Target,
			TargetExpanded: e.TargetExpanded,
			Pattern:        e.Pattern,
			Reason:         e.Reason,
			Backup:         e.Backup,
			Optional:       e.Optional,
			Exclude:        e.Exclude,
			Files:          e.Files,
			ID:             id,
			FromModule:     e.FromModule,
			Key:            e.Key,
			ValueName:      e.ValueName,
			ValueType:      e.ValueType,
			Data:           e.Data,
			LeaveOut:       e.LeaveOut,
			AsSaved:        e.AsSaved,
		}
		baseID := action.ID
		for suffix := max(2, taken[baseID]+1); ; suffix++ {
			if _, exists := usedIDs[action.ID]; !exists {
				usedIDs[action.ID] = struct{}{}
				break
			}
			taken[baseID] = suffix
			action.ID = fmt.Sprintf("%s#%d", baseID, suffix)
		}

		actions = append(actions, action)
	}

	return actions
}
