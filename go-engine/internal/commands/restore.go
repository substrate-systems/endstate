// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// RestoreFlags holds the parsed CLI flags for the restore command.
type RestoreFlags struct {
	// Manifest is the path to the .jsonc manifest file.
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
}

// RunRestore executes the restore command: loads the manifest, converts
// RestoreEntries to RestoreActions, runs restore, writes the journal, and
// returns an envelope.
func RunRestore(flags RestoreFlags) (interface{}, *envelope.Error) {
	return answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runRestore(notes, flags) })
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
	notes.add(outsideIncludes(mf)...)
	repoRoot := resolveRepoRootFn()
	configRuntime, configInputErr := newConfigRestoreRuntime(configRestoreBuildRequest{
		Manifest:       mf,
		ManifestPath:   flags.Manifest,
		RepoRoot:       repoRoot,
		RestoreFilter:  flags.RestoreFilter,
		RestoreTargets: flags.RestoreTargets,
		Export:         flags.Export,
	})
	if configInputErr != nil {
		return nil, configInputErr
	}
	configRuntime.notes = notes
	if flags.EnableRestore {
		notes.add(configRuntime.inputs.selection.leftOutWarnings(mf.Restore, mf.ConfigCaptures)...)
	}

	if !configRuntime.inputs.hasConfigPayloads && len(mf.Restore) == 0 {
		return &RestoreData{
			Results: []restore.RestoreResult{},
			DryRun:  flags.DryRun,
		}, nil
	}

	// Check opt-in.
	if !flags.EnableRestore && !configRuntime.inputs.hasConfigPayloads {
		return nil, envelope.NewError(
			envelope.ErrRestoreFailed,
			"Restore entries found but --enable-restore not specified.",
		).WithRemediation("Add --enable-restore to enable restore operations.")
	}

	release, busy := usePackageManagers(emitter, "restore")
	if busy != nil {
		return nil, busy
	}
	defer release()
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
		catalog = hostCatalog(nil, repoRoot)
	}
	restoreRows := hostRestoreRows(&listed, configRuntime.inputs.entryOwners(catalog, flags.Manifest, flags.Export),
		newRestoreSelection(configRuntime.inputs, flags.RestoreFilter, nil, nil))
	for i := range restoreRows {
		restoreRows[i].OtherTarget = "" // only a run that installs the app moves its files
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
	}
	return data, executeErr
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
			Type:       e.Type,
			Source:     e.Source,
			Target:     e.Target,
			Pattern:    e.Pattern,
			Reason:     e.Reason,
			Backup:     e.Backup,
			Optional:   e.Optional,
			Exclude:    e.Exclude,
			ID:         id,
			FromModule: e.FromModule,
			Key:        e.Key,
			ValueName:  e.ValueName,
			ValueType:  e.ValueType,
			Data:       e.Data,
			LeaveOut:   e.LeaveOut,
		}
		baseID := action.ID
		for suffix := 2; ; suffix++ {
			if _, exists := usedIDs[action.ID]; !exists {
				usedIDs[action.ID] = struct{}{}
				break
			}
			action.ID = fmt.Sprintf("%s#%d", baseID, suffix)
		}

		actions = append(actions, action)
	}

	return actions
}
