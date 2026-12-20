// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// RevertFlags holds the parsed CLI flags for the revert command.
type RevertFlags struct {
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// DryRun lists what a revert would undo and writes nothing.
	DryRun bool
}

// RevertData is the data payload for the revert command JSON envelope. A
// revert with nothing to undo carries a nil RevertedRestoreRunID, zero counts
// and no results.
type RevertData struct {
	DryRun bool `json:"dryRun"`
	// RevertedRestoreRunID is the restore run whose changes the revert undoes
	// or, in a dry run, would undo.
	RevertedRestoreRunID *string `json:"revertedRestoreRunId"`
	RevertCount          int     `json:"revertCount"`
	SkipCount            int     `json:"skipCount"`
	FailCount            int     `json:"failCount"`
	// BackupLocation is the folder that holds a copy of every target the revert
	// replaced or deleted. It is nil when the revert replaced nothing, and in a
	// dry run, which writes nothing.
	BackupLocation *string      `json:"backupLocation"`
	Results        []RevertItem `json:"results"`
	JournalUsed    string       `json:"journalUsed"`
}

// RevertItem is the outcome of one journal entry, in the order the revert
// undoes entries. Status is "reverted", "dry-run" or "skip"; a failed entry
// fails the command instead of appearing here.
type RevertItem struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	TargetPath string `json:"targetPath"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	// Action is "reverted", "deleted" or "skipped"; in a dry run it is what
	// the revert would do.
	Action     string `json:"action"`
	BackupUsed string `json:"backupUsed,omitempty"`
}

func newRevertData(results []restore.RevertResult, dryRun bool, restoredRunID, journalUsed string) *RevertData {
	data := &RevertData{DryRun: dryRun, Results: make([]RevertItem, 0, len(results)), JournalUsed: journalUsed}
	if restoredRunID != "" && len(results) > 0 {
		data.RevertedRestoreRunID = &restoredRunID
	}
	for _, result := range results {
		item := RevertItem{
			ID: result.Target, Type: "revert", TargetPath: result.Target,
			Action: result.Action, BackupUsed: result.BackupUsed,
		}
		switch {
		case result.Action == "skipped":
			item.Status, item.Reason = "skip", "nothing to revert"
			data.SkipCount++
		case dryRun && result.Action == "deleted":
			item.Status, item.Reason = "dry-run", "would delete created target"
			data.RevertCount++
		case dryRun:
			item.Status, item.Reason = "dry-run", "would restore backup"
			data.RevertCount++
		case result.Action == "deleted":
			item.Status, item.Reason = "reverted", "deleted created target"
			data.RevertCount++
		default:
			item.Status, item.Reason = "reverted", "restored from backup"
			data.RevertCount++
		}
		item.Reason += keptFolderNote(result.KeptParent, dryRun)
		data.Results = append(data.Results, item)
	}
	return data
}

// keptFolderNote says which folder the restore created that the revert leaves
// in place because it holds files of its own. A revert removes only what the
// restore wrote.
func keptFolderNote(keptParent string, dryRun bool) string {
	if keptParent == "" {
		return ""
	}
	if dryRun {
		return "; would keep " + keptParent + " because it holds other files"
	}
	return "; kept " + keptParent + " because it holds other files"
}

type configRestoreRevertMember struct {
	member     *configrestore.StoreMember
	legacyPath string
	synthetic  bool
	ordinal    uint64
}

// RunRevert reverts the newest active restore run in exact reverse mutation
// order. Generation transactions and registered legacy journals share one
// store ordering; old unregistered journals remain supported. With no journal,
// or none still active, it succeeds with no results and no restore run. With
// DryRun it selects and classifies exactly as a live run would, then stops
// before any write: no target, backup, journal or store record changes.
func RunRevert(flags RevertFlags) (data interface{}, envErr *envelope.Error) {
	runID := buildRunID("revert")
	emitter := newRevertEmitterFn(runID, flags.Events == "jsonl")
	emitter.EmitPhase("restore")
	results := []restore.RevertResult{}
	dryRun := flags.DryRun
	defer func() {
		emitConfigRevertResults(emitter, results, envErr != nil, dryRun)
	}()

	repoRoot := resolveRepoRootFn()
	stateDir, logsDir := restoreDirectories(repoRoot)
	backupDir := filepath.Join(stateDir, "backups")
	// Each target a live revert replaces or deletes is copied into this run's
	// own backup folder first, so the revert never overwrites without a backup.
	var replaced *restore.RevertBackup
	if !dryRun {
		var backupErr error
		replaced, backupErr = restore.NewRevertBackup(filepath.Join(filepath.Clean(backupDir), runID), currentValidationMode)
		if backupErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to prepare the revert backup folder: "+backupErr.Error())
		}
		defer func() {
			if envErr != nil && replaced.Saved() {
				envErr = withRevertBackupLocation(envErr, revertBackupLocation(replaced))
			} else if data != nil && replaced.Saved() {
				if revertData, ok := data.(*RevertData); ok {
					location := revertBackupLocation(replaced)
					revertData.BackupLocation = &location
				}
			}
		}()
	}
	if currentValidationMode != nil {
		targets := []validationProductionSandboxTarget{
			validationSandboxTarget("revert.logs", logsDir), validationSandboxTarget("revert.state", stateDir),
		}
		if backupDir != "" {
			targets = append(targets, validationSandboxTarget("revert.backups", backupDir))
		}
		if validationErr := preflightActiveValidationSandboxPaths(targets...); validationErr != nil {
			return nil, validationErr
		}
		if !dryRun {
			if validationErr := gateActiveValidationMutation(); validationErr != nil {
				return nil, validationErr
			}
		}
	}

	boundary := newConfigRestoreHostBoundary(currentValidationMode)
	registry, _ := newConfigRestorePlatformAdapters(currentValidationMode)
	var guard *configrestore.Guard
	var beginErr error
	if dryRun {
		// A preview must not create the store or recover interrupted work.
		guard, beginErr = configrestore.BeginPreviewWithBoundary(
			desktopSettingsContext(context.Background()), filepath.Clean(stateDir), registry, boundary,
		)
	} else {
		guard, beginErr = configrestore.BeginLiveWithBoundary(
			desktopSettingsContext(context.Background()), filepath.Clean(stateDir), runID, registry,
			boundary,
		)
	}
	if beginErr != nil {
		detail := map[string]string{"reason": "recovery_failed", "diagnostic": beginErr.Error()}
		if errors.Is(beginErr, configrestore.ErrRecoveryRequired) {
			detail["reason"] = "recovery_required"
		}
		return nil, envelope.NewError(envelope.ErrRestoreFailed, "Configuration revert recovery failed.").
			WithDetail(detail).
			WithRemediation("Resolve the pending configuration recovery failure, then retry.")
	}
	defer guard.Close()

	// Journal selection belongs under the same live restore lease as store
	// history inspection. A concurrent restore may publish history while a
	// revert is waiting to acquire this lease.
	latestPath, latestFindErr := restore.FindLatestJournal(logsDir)
	var latestJournal *restore.Journal
	var latestReadErr error
	if latestFindErr == nil {
		latestJournal, latestReadErr = restore.ReadJournal(latestPath)
	}

	runs, activeErr := guard.ActiveStoreRuns(context.Background())
	if activeErr != nil {
		if errors.Is(activeErr, configrestore.ErrRecoveryRequired) {
			// A preview does not recover an interrupted restore; a live command does.
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "An interrupted configuration restore blocks the revert preview.").
				WithDetail(map[string]string{"reason": "recovery_required", "diagnostic": activeErr.Error()}).
				WithRemediation("Run the restore or revert again to finish the interrupted restore, then preview the revert.")
		}
		return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to inspect configuration restore history.").
			WithDetail(map[string]string{"reason": activeErr.Error()})
	}

	journalUsed := ""
	restoredRunID := ""
	newerStandalone := false
	latestConsumed := false
	if len(runs) > 0 {
		if latestFindErr != nil {
			absent, inspectionErr := configRestoreJournalAbsenceProven(logsDir)
			if !absent {
				return nil, configRestoreHistoryOrderError(errors.Join(latestFindErr, inspectionErr))
			}
		} else if latestReadErr != nil {
			return nil, configRestoreHistoryOrderError(latestReadErr)
		}
		if latestFindErr == nil {
			var consumedErr error
			latestConsumed, consumedErr = guard.LegacyJournalConsumed(context.Background(), latestPath)
			if consumedErr != nil {
				return nil, configRestoreHistoryOrderError(consumedErr)
			}
			if !latestConsumed {
				var chronologyErr error
				newerStandalone, chronologyErr = newerStandaloneLegacyJournal(runs[0], latestJournal)
				if chronologyErr != nil {
					return nil, configRestoreHistoryOrderError(chronologyErr)
				}
			}
		}
	}
	useStoreRun := len(runs) > 0 && !newerStandalone
	if useStoreRun {
		latestIdentity := latestPath
		if boundary != nil && latestPath != "" {
			latestIdentity, activeErr = boundary.ProjectFilesystemIdentity(latestPath)
			if activeErr != nil {
				return nil, configRestoreHistoryOrderError(activeErr)
			}
		}
		members := configRestoreRevertMembers(runs[0], latestPath, latestIdentity, latestJournal, latestConsumed)
		restoredRunID = runs[0].RunID()
		// A preview and a live run's preflight each walk the members once, so one
		// set serves whichever of them this run is.
		removals := guard.NewRevertRemovals()
		if !dryRun {
			// A refusal anywhere in the run must leave the whole run untouched. The
			// loop below undoes the newest member first, so an edited oldest member
			// would otherwise refuse only after the newer ones were reverted and
			// backed up. The preview classifies every member against the current
			// state and writes nothing. A restore refuses two config sets that share
			// a target (target_collision), so a member's classification does not
			// depend on the members reverted before it. The folders it keeps do: an
			// older member's folder is empty once the newer members' files are
			// gone, so the preview carries their removals, as the live run makes
			// them.
			for index := len(members) - 1; index >= 0; index-- {
				if _, preflightErr := previewRevertMember(guard, members[index], latestJournal, backupDir, revertFailureMessage, removals); preflightErr != nil {
					return nil, preflightErr
				}
			}
		}
		for index := len(members) - 1; index >= 0; index-- {
			member := members[index]
			if dryRun {
				previewResults, previewErr := previewRevertMember(guard, member, latestJournal, backupDir, previewFailureMessage, removals)
				results = append(results, previewResults...)
				if previewErr != nil {
					return nil, previewErr
				}
				if member.legacyPath != "" {
					journalUsed = member.legacyPath
				}
				continue
			}
			if member.legacyPath != "" {
				if member.synthetic {
					registered, registerErr := guard.RegisterLegacyJournal(member.legacyPath)
					if registerErr != nil {
						return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to register legacy restore journal: "+registerErr.Error())
					}
					member.member = registered
					member.legacyPath = registered.LegacyJournalPath()
					member.synthetic = false
				}
				workRoot, journalData, workErr := guard.PrepareLegacyMemberRevert(context.Background(), member.member)
				if workErr != nil {
					return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to prepare durable legacy configuration revert.").
						WithDetail(map[string]string{"reason": workErr.Error()})
				}
				journal, readErr := restore.ParseJournal(journalData)
				if readErr != nil {
					return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+readErr.Error())
				}
				legacyResults, revertErr := runDurableLegacyRevert(journal, backupDir, workRoot, replaced)
				results = append(results, legacyResults...)
				if revertErr != nil {
					return nil, envelope.NewError(envelope.ErrRestoreFailed, revertErr.Error())
				}
				if markErr := guard.MarkLegacyMemberReverted(context.Background(), member.member); markErr != nil {
					return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to record legacy configuration revert.").
						WithDetail(map[string]string{"reason": markErr.Error()})
				}
				journalUsed = member.legacyPath
				continue
			}

			generation, revertErr := guard.RevertGenerationMember(context.Background(), member.member, replaced)
			results = appendGenerationRevertResults(results, generation)
			if revertErr != nil {
				return nil, generationRevertFailure(revertFailureMessage, revertErr)
			}
		}
	} else {
		if latestFindErr != nil {
			// No journal is an answer, not a failure: callers ask revert whether
			// there is anything to undo. A logs directory that cannot be listed
			// proves nothing, so it stays an error.
			absent, inspectionErr := configRestoreJournalAbsenceProven(logsDir)
			if !absent {
				return nil, envelope.NewError(envelope.ErrRestoreFailed, "Restore journals could not be inspected.").
					WithDetail(map[string]string{"diagnostic": errors.Join(latestFindErr, inspectionErr).Error()}).
					WithRemediation("Check that the Endstate logs directory is readable, then retry.")
			}
			return newRevertData(results, dryRun, "", ""), nil
		}
		if latestJournal == nil {
			var readErr error
			latestJournal, readErr = restore.ReadJournal(latestPath)
			if readErr != nil {
				return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+readErr.Error())
			}
		}
		if dryRun {
			consumed, consumedErr := guard.LegacyJournalConsumed(context.Background(), latestPath)
			if consumedErr != nil {
				return nil, configRestoreHistoryOrderError(consumedErr)
			}
			if consumed {
				return newRevertData(results, dryRun, "", ""), nil
			}
			planned, planErr := restore.PlanRevertWithValidation(latestJournal, backupDir, currentValidationMode)
			if planErr != nil {
				return nil, envelope.NewError(envelope.ErrRestoreFailed, planErr.Error())
			}
			results = append(results, planned...)
			return newRevertData(results, dryRun, latestJournal.RunID, latestPath), nil
		}
		member, registerErr := guard.RegisterLegacyJournal(latestPath)
		if registerErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to register legacy restore journal: "+registerErr.Error())
		}
		workRoot, journalData, workErr := guard.PrepareLegacyMemberRevert(context.Background(), member)
		if errors.Is(workErr, configrestore.ErrStoreMemberReverted) {
			// The newest journal is already reverted: nothing is left to undo.
			return newRevertData(results, dryRun, "", ""), nil
		}
		if workErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to prepare durable legacy configuration revert.").
				WithDetail(map[string]string{"reason": workErr.Error()})
		}
		latestJournal, readErr := restore.ParseJournal(journalData)
		if readErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+readErr.Error())
		}
		legacyResults, revertErr := runDurableLegacyRevert(latestJournal, backupDir, workRoot, replaced)
		results = append(results, legacyResults...)
		if revertErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, revertErr.Error())
		}
		if markErr := guard.MarkLegacyMemberReverted(context.Background(), member); markErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to record legacy configuration revert.").
				WithDetail(map[string]string{"reason": markErr.Error()})
		}
		journalUsed = member.LegacyJournalPath()
		restoredRunID = latestJournal.RunID
	}

	return newRevertData(results, dryRun, restoredRunID, journalUsed), nil
}

// previewRevertMember lists what revert would undo for one store member, in the
// order the revert would act, without writing. An unregistered newest journal
// is read in place because registering it would write. A live run calls it
// first for every member, with revertFailureMessage, so that a refusal reads as
// the revert's own failure; a dry run passes previewFailureMessage. removals
// carries, from the newer members to this one, the paths the revert deletes, so
// the folders a member keeps match the live run's, which has deleted them by then.
func previewRevertMember(
	guard *configrestore.Guard,
	member configRestoreRevertMember,
	latestJournal *restore.Journal,
	backupDir string,
	failureMessage string,
	removals *configrestore.RevertRemovals,
) ([]restore.RevertResult, *envelope.Error) {
	if member.legacyPath == "" {
		generation, err := guard.PreviewGenerationMemberRevert(context.Background(), member.member, removals)
		if err != nil {
			return nil, generationRevertFailure(failureMessage, err)
		}
		return appendGenerationRevertResults(nil, generation), nil
	}
	journal := latestJournal
	if !member.synthetic {
		journalData, err := guard.PreviewLegacyMemberRevert(context.Background(), member.member)
		if err != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+err.Error())
		}
		if journal, err = restore.ParseJournal(journalData); err != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+err.Error())
		}
	}
	planned, err := restore.PlanRevertWithValidation(journal, backupDir, currentValidationMode)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrRestoreFailed, err.Error())
	}
	for _, target := range legacyFilesystemDeletions(journal, planned) {
		if err := removals.Add(target); err != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to preview legacy configuration revert: "+err.Error())
		}
	}
	return planned, nil
}

// legacyFilesystemDeletions names the files and folders that a legacy revert
// plan deletes. A registry entry the restore created also reports "deleted", but
// its target is a registry key, not a path, so it never joins the folder set.
func legacyFilesystemDeletions(journal *restore.Journal, planned []restore.RevertResult) []string {
	registryTargets := make(map[string]struct{})
	for _, entry := range journal.Entries {
		// registry-import and registry-set are the restore types that target a key.
		if strings.HasPrefix(entry.RestoreType, "registry-") {
			registryTargets[entry.TargetPath] = struct{}{}
		}
	}
	var targets []string
	for _, result := range planned {
		if _, registry := registryTargets[result.Target]; result.Action == "deleted" && !registry {
			targets = append(targets, result.Target)
		}
	}
	return targets
}

const (
	revertFailureMessage  = "Failed to revert generation-aware configuration."
	previewFailureMessage = "Failed to preview generation-aware configuration revert."
)

var newRevertEmitterFn = events.NewEmitter
var runDurableLegacyRevertFn = restore.RunRevertDurableWithValidation

func runDurableLegacyRevert(
	journal *restore.Journal,
	backupDir, workRoot string,
	replaced *restore.RevertBackup,
) ([]restore.RevertResult, error) {
	return runDurableLegacyRevertFn(journal, backupDir, workRoot, currentValidationMode, replaced)
}

// generationRevertFailure reports a failed generation-aware revert or preview.
// A target that holds neither the state the restore wrote nor the state before
// it carries the stable reason target_changed_since_restore, so a client can
// explain that an edit made after the restore is why the revert changed nothing.
func generationRevertFailure(message string, err error) *envelope.Error {
	if errors.Is(err, configrestore.ErrTargetChangedSinceRestore) {
		return envelope.NewError(envelope.ErrRestoreFailed, message).
			WithDetail(map[string]string{"reason": "target_changed_since_restore", "diagnostic": err.Error()}).
			WithRemediation("Change the setting you edited after the restore back to the value the restore wrote or to its earlier value, then revert again.")
	}
	return envelope.NewError(envelope.ErrRestoreFailed, message).WithDetail(map[string]string{"reason": err.Error()})
}

// revertBackupLocation names the folder that holds the revert's copies. Under
// validation mode it is the semantic state-relative path, never the disposable
// root.
func revertBackupLocation(replaced *restore.RevertBackup) string {
	if currentValidationMode != nil {
		return filepath.ToSlash(filepath.Join("state", "backups", filepath.Base(replaced.Dir())))
	}
	return replaced.Dir()
}

// withRevertBackupLocation tells a caller whose revert failed part way where
// the copies it already made are.
func withRevertBackupLocation(envErr *envelope.Error, location string) *envelope.Error {
	detail := map[string]string{}
	if existing, ok := envErr.Detail.(map[string]string); ok {
		for key, value := range existing {
			detail[key] = value
		}
	}
	detail["backupLocation"] = location
	return envErr.WithDetail(detail)
}

func configRestoreHistoryOrderError(err error) *envelope.Error {
	diagnostic := "restore history could not be inspected"
	if err != nil {
		diagnostic = err.Error()
	}
	return envelope.NewError(envelope.ErrRestoreFailed, "Configuration restore history cannot be ordered safely.").
		WithDetail(map[string]string{"reason": "history_order_unknown", "diagnostic": diagnostic}).
		WithRemediation("Inspect the latest restore journal and its timestamp before retrying revert.")
}

func configRestoreJournalAbsenceProven(logsDir string) (bool, error) {
	// Windows reports a file standing where the logs folder should be as a
	// missing path, so a missing path proves absence only once Stat finds
	// nothing there, and a path that is not a folder fails on every OS.
	info, statErr := os.Stat(logsDir)
	if os.IsNotExist(statErr) {
		return true, nil
	}
	if statErr != nil {
		return false, statErr
	}
	if !info.IsDir() {
		return false, fmt.Errorf("the logs path %q is not a directory", logsDir)
	}
	entries, err := os.ReadDir(logsDir)
	if os.IsNotExist(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, "restore-journal-") && strings.HasSuffix(name, ".json") {
			return false, fmt.Errorf("a restore journal exists but latest-journal selection failed")
		}
	}
	return true, nil
}

func configRestoreRevertMembers(
	run *configrestore.StoreRun,
	latestPath string,
	latestIdentity string,
	latestJournal *restore.Journal,
	latestConsumed bool,
) []configRestoreRevertMember {
	if run == nil {
		return []configRestoreRevertMember{}
	}
	members := run.Members()
	result := make([]configRestoreRevertMember, 0, len(members)+1)
	registeredLatest := false
	var lastOrdinal uint64
	for _, member := range members {
		entry := configRestoreRevertMember{member: member, ordinal: member.Ordinal()}
		if member.Kind() == configrestore.StoreMemberLegacy {
			entry.legacyPath = member.LegacyJournalPath()
			registeredLatest = registeredLatest ||
				(latestIdentity != "" && filepath.Clean(entry.legacyPath) == filepath.Clean(latestIdentity))
		}
		if entry.ordinal >= lastOrdinal {
			lastOrdinal = entry.ordinal
		}
		result = append(result, entry)
	}
	if latestJournal != nil && latestJournal.RunID == run.RunID() && !registeredLatest && !latestConsumed {
		result = append(result, configRestoreRevertMember{
			legacyPath: latestPath, synthetic: true, ordinal: lastOrdinal + 1,
		})
	}
	return result
}

func appendGenerationRevertResults(results []restore.RevertResult, generation *configrestore.GenerationRevertResult) []restore.RevertResult {
	if generation == nil {
		return results
	}
	for _, action := range generation.Actions {
		revertAction := "deleted"
		if action.BackupUsed {
			revertAction = "reverted"
		}
		results = append(results, restore.RevertResult{Target: action.Target, Action: revertAction, KeptParent: action.KeptParent})
	}
	return results
}

func newerStandaloneLegacyJournal(run *configrestore.StoreRun, journal *restore.Journal) (bool, error) {
	if run == nil || journal == nil || journal.RunID == run.RunID() {
		return false, nil
	}
	timestamp, err := time.Parse(time.RFC3339, journal.Timestamp)
	if err != nil {
		return false, fmt.Errorf("latest standalone journal has invalid timestamp: %w", err)
	}
	startedSecond := run.StartedAt().UTC().Truncate(time.Second)
	if timestamp.Equal(startedSecond) {
		return false, fmt.Errorf("latest standalone journal and active store run share an unorderable UTC second")
	}
	return timestamp.After(startedSecond), nil
}

func emitConfigRevertResults(emitter *events.Emitter, results []restore.RevertResult, commandFailed, dryRun bool) {
	revertedCount, skippedCount := 0, 0
	for _, result := range results {
		switch {
		case result.Action == "reverted" && dryRun:
			emitter.EmitItem(result.Target, "restore", "would_revert", "dry_run", "Would restore from backup", "")
			revertedCount++
		case result.Action == "deleted" && dryRun:
			emitter.EmitItem(result.Target, "restore", "would_revert", "dry_run", "Would delete created target"+keptFolderNote(result.KeptParent, true), "")
			revertedCount++
		case result.Action == "reverted":
			emitter.EmitItem(result.Target, "restore", "installed", "", "Restored from backup", "")
			revertedCount++
		case result.Action == "deleted":
			emitter.EmitItem(result.Target, "restore", "installed", "", "Deleted created target"+keptFolderNote(result.KeptParent, false), "")
			revertedCount++
		default:
			emitter.EmitItem(result.Target, "restore", "skipped", "", "Nothing to revert", "")
			skippedCount++
		}
	}
	failedCount := 0
	if commandFailed {
		failedCount = 1
	}
	emitter.EmitSummary("restore", len(results)+failedCount, revertedCount, skippedCount, failedCount)
}
