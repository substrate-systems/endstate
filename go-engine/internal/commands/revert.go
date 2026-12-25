// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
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
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// RevertFlags holds the parsed CLI flags for the revert command.
type RevertFlags struct {
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// DryRun lists what a revert would undo and writes nothing.
	DryRun bool
	// SkipPending goes on to the restore before a run that can only stay pending.
	SkipPending bool
}

// RevertData is the data payload for the revert command JSON envelope. A
// revert with nothing to undo carries a nil RevertedRestoreRunID, zero counts
// and no results.
type RevertData struct {
	DryRun bool `json:"dryRun"`
	// Outcome is "preview" for a dry run, "partial" when a desktop leaves a setting
	// pending, or "complete".
	Outcome string `json:"outcome"`
	// RevertedRestoreRunID is the restore run whose changes the revert undoes
	// or, in a dry run, would undo.
	RevertedRestoreRunID *string `json:"revertedRestoreRunId"`
	RevertCount          int     `json:"revertCount"`
	SkipCount            int     `json:"skipCount"`
	FailCount            int     `json:"failCount"`
	// PendingCount counts the results that the revert left as the restore wrote
	// them, because their desktop does not let the value change now.
	PendingCount int `json:"pendingCount"`
	// KeptCount counts the targets that the revert leaves as they are: a desktop setting
	// that changed after the restore, and a file or folder that Endstate can neither copy
	// nor compare.
	KeptCount int `json:"keptCount"`
	// BackupLocation is the folder that holds a copy of every target the revert
	// replaced or deleted. It is nil when the revert replaced nothing, and in a
	// dry run, which writes nothing.
	BackupLocation *string      `json:"backupLocation"`
	Results        []RevertItem `json:"results"`
	JournalUsed    string       `json:"journalUsed"`
	// Warnings names the restores that stopped early, with what the command did about each.
	Warnings []CommandWarning `json:"warnings,omitempty"`
}

// RevertItem is the outcome of one journal entry, in the order the revert
// undoes entries, with the pending ones last. Status is "reverted", "dry-run",
// "skip", "kept" or "pending"; a failed entry fails the command instead of appearing here.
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
	// A pending entry names the restore run and config set that it belongs to and
	// what the person does to finish it. A kept file or folder has only the last one.
	RestoreRunID string `json:"restoreRunId,omitempty"`
	ModuleID     string `json:"moduleId,omitempty"`
	ConfigSetID  string `json:"configSetId,omitempty"`
	Remediation  string `json:"remediation,omitempty"`
}

func newRevertData(results []restore.RevertResult, pending []RevertItem, dryRun bool, restoredRunID, journalUsed string) *RevertData {
	data := &RevertData{DryRun: dryRun, Results: make([]RevertItem, 0, len(results)+len(pending)), JournalUsed: journalUsed}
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
		case result.Action == "kept":
			item.Status, item.Reason, item.Action = "kept", cmp.Or(result.Reason, keptSettingReason), "skipped"
			if result.Reason != "" {
				item.Remediation = keptTargetNote(result)
			}
			data.KeptCount++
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
		item.Reason += keptFolderNote(result.KeptParent, dryRun) + movedAsideNote(result.MovedAside) + cutTextsNote(result.CutTexts)
		data.Results = append(data.Results, item)
	}
	data.PendingCount = len(pending)
	data.Results = append(data.Results, pending...)
	switch {
	case dryRun:
		data.Outcome = "preview"
	case len(pending) > 0:
		data.Outcome = "partial"
	default:
		data.Outcome = "complete"
	}
	return data
}

const keptSettingReason = "changed after the restore, so it stays as it is"

// keptSettingStep is for a command that would write what its own recovery kept.
const keptSettingStep = "To write over it, run the command again after this one."

func keptSettingWarning(target string) CommandWarning {
	return CommandWarning{Code: "setting_conflict", Message: target + " " + keptSettingReason + "."}
}

// keptTargetNote says that this change is undone as far as it can be, and where the earlier content
// of a kept target is.
func keptTargetNote(result restore.RevertResult) string {
	note := "The undo of this change ends here."
	if !result.Refused {
		note += " The undo of an older change of the same target can still replace it, after a copy."
	}
	if result.BackupUsed != "" {
		note += " Its earlier content is in " + result.BackupUsed + "."
	}
	return note
}

func emitKeptSetting(emitter *events.Emitter, target string) {
	emitter.EmitItem(target, "restore", "skipped", "setting_conflict", capitalized(keptSettingReason), "")
}

// movedAsideNote names what stays beside a target because Endstate cannot copy or delete it.
func movedAsideNote(paths []string) (note string) {
	for _, path := range paths {
		what := "what Endstate moved aside stays in "
		if strings.HasSuffix(path, "-stage") {
			what = "a copy that an undo put beside the target stays in "
		}
		note += "; " + what + path + ", because Endstate cannot copy or delete all of it"
	}
	return note
}

// cutTextsNote names the texts that a copy of an older Endstate can have only in part. An app that made a
// text longer after the restore looks the same.
func cutTextsNote(texts []string) string {
	if len(texts) == 0 {
		return ""
	}
	return "; the copy that the restore made may hold only the first part of " + strings.Join(texts, ", ") + ". The copy that this revert made of the key holds the whole text"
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
//
// A config set whose desktop does not let its value change now stays pending: the
// revert undoes the rest of the run, names the set and records nothing as undone
// for it, so a later revert finishes it. A run in which nothing else is left stays the
// newest one, and only SkipPending goes past it, because the person asked for this
// change and not for an older one.
func RunRevert(flags RevertFlags) (interface{}, *envelope.Error) {
	return answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runRevert(notes, flags) })
}

func runRevert(notes *commandNotes, flags RevertFlags) (data interface{}, envErr *envelope.Error) {
	runID := buildRunID("revert")
	emitter := newRevertEmitterFn(runID, flags.Events == "jsonl")
	emitter.EmitPhase("restore")
	results := []restore.RevertResult{}
	var pendingItems []RevertItem
	dryRun := flags.DryRun
	recovered := 0 // how many of the results are of the recovery, which has its own note
	var stoppedRestores []configrestore.StoppedRestore
	undone := "" // the run that this command undid
	defer func() {
		for _, stopped := range stoppedRestores {
			step := "It is in the history, so a revert can undo it."
			switch complete, ok := data.(*RevertData); {
			case ok && dryRun && stopped.RestoreRunID == undone:
				step = "A revert undoes it."
			case ok && complete.Outcome == "complete" && stopped.RestoreRunID == undone:
				step = "This revert undid it."
			}
			notes.stoppedEarly([]configrestore.StoppedRestore{stopped}, step, dryRun)
		}
		if !dryRun && envErr != nil {
			notes.add(revertedBefore(results[recovered:])...)
		}
		emitConfigRevertResults(emitter, results, pendingItems, envErr != nil, dryRun)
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
		var live liveConfigRestoreGuard
		live, beginErr = notes.beginRevert(desktopSettingsContext(context.Background()), configRestoreExecutionOptions{
			StateDir: filepath.Clean(stateDir), RunID: runID, Registry: registry, HostBoundary: boundary, JournalLogsDir: logsDir,
		})
		guard, _ = live.(*configrestore.Guard)
	}
	if beginErr != nil {
		results = appendGenerationRevertResults(results, &configrestore.GenerationRevertResult{Actions: recoveredBefore(beginErr)})
		recovered = len(results)
		return nil, configRestoreRecoveryError(beginErr)
	}
	defer guard.Close()
	stoppedRestores = guard.StoppedRestores()
	results = appendGenerationRevertResults(results, &configrestore.GenerationRevertResult{Actions: guard.Recovered()})
	recovered = len(results)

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
	latestConsumed := false
	latestIdentity := latestPath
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
			if boundary != nil {
				latestIdentity, consumedErr = boundary.ProjectFilesystemIdentity(latestPath)
				if consumedErr != nil {
					return nil, configRestoreHistoryOrderError(consumedErr)
				}
			}
		}
	}
	stores := storeRevert{
		guard: guard, latestPath: latestPath, latestIdentity: latestIdentity, latestJournal: latestJournal,
		latestConsumed: latestConsumed, backupDir: backupDir, replaced: replaced, dryRun: dryRun,
	}
	// A journal that no run holds is a restore of its own, ordered by its timestamp.
	standalone := latestJournal != nil && !latestConsumed && !stores.holdsLatestJournal(runs)
	// Interrupted restores that recovery left stay pending, and older changes of their
	// targets wait for them, but they do not count as the newest run.
	pending := guard.SetAside()
	pendingItems = pendingRevertItems(pending, false)
	for index, run := range runs {
		if standalone {
			newer, chronologyErr := newerStandaloneLegacyJournal(run, latestJournal)
			if chronologyErr != nil {
				return nil, configRestoreHistoryOrderError(chronologyErr)
			}
			if newer {
				break
			}
		}
		outcome, runErr := stores.revert(run, pending)
		results = append(results, outcome.results...)
		if runErr != nil {
			pendingItems = append(pendingItems, pendingRevertItems(outcome.pending, false)...)
			return nil, runErr
		}
		nothingUndone := outcome.undone == 0 && len(outcome.results) == 0 && len(outcome.pending) > 0
		stop := nothingUndone && !flags.SkipPending
		pendingItems = append(pendingItems, pendingRevertItems(outcome.pending, stop && (standalone || index+1 < len(runs)))...)
		if !nothingUndone {
			undone = run.ID()
			return newRevertData(results, pendingItems, dryRun, run.RunID(), outcome.journalUsed), nil
		}
		if stop {
			return newRevertData(results, pendingItems, dryRun, "", ""), nil
		}
		pending = append(pending, outcome.pending...)
	}
	if len(runs) > 0 && !standalone {
		return newRevertData(results, pendingItems, dryRun, "", ""), nil
	}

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
		return newRevertData(results, pendingItems, dryRun, "", ""), nil
	}
	if latestJournal == nil {
		var readErr error
		latestJournal, readErr = restore.ReadJournal(latestPath)
		if readErr != nil {
			return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+readErr.Error())
		}
	}
	if held, heldErr := legacyRevertPending(guard.NewRevertWalk(pending), latestJournal); heldErr != nil {
		return nil, heldErr
	} else if held != nil {
		pendingItems = append(pendingItems, pendingRevertItems([]*configrestore.PendingRevert{held}, false)...)
		return newRevertData(results, pendingItems, dryRun, "", ""), nil
	}
	if dryRun {
		consumed, consumedErr := guard.LegacyJournalConsumed(context.Background(), latestPath)
		if consumedErr != nil {
			return nil, configRestoreHistoryOrderError(consumedErr)
		}
		if consumed {
			return newRevertData(results, pendingItems, dryRun, "", ""), nil
		}
		planned, planErr := restore.PlanRevertWithValidation(latestJournal, backupDir, currentValidationMode)
		if planErr != nil {
			return nil, legacyRevertFailure(planErr)
		}
		results = append(results, planned...)
		return newRevertData(results, pendingItems, dryRun, latestJournal.RunID, latestPath), nil
	}
	member, registerErr := guard.RegisterLegacyJournal(latestPath)
	if registerErr != nil {
		return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to register legacy restore journal: "+registerErr.Error())
	}
	workRoot, journalData, workErr := guard.PrepareLegacyMemberRevert(context.Background(), member)
	if errors.Is(workErr, configrestore.ErrStoreMemberReverted) {
		// The newest journal is already reverted: nothing is left to undo.
		return newRevertData(results, pendingItems, dryRun, "", ""), nil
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
		return nil, legacyRevertFailure(revertErr)
	}
	if markErr := guard.MarkLegacyMemberReverted(context.Background(), member); markErr != nil {
		return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to record legacy configuration revert.").
			WithDetail(map[string]string{"reason": markErr.Error()})
	}
	journalUsed = member.LegacyJournalPath()
	restoredRunID = latestJournal.RunID

	return newRevertData(results, pendingItems, dryRun, restoredRunID, journalUsed), nil
}

// previewRevertMember lists what revert would undo for one store member, in the
// order the revert would act, without writing. An unregistered newest journal
// is read in place because registering it would write. A live run calls it
// first for every member, with revertFailureMessage, so that a refusal reads as
// the revert's own failure; a dry run passes previewFailureMessage. walk
// carries, from the newer members to this one, the paths the revert deletes, so
// the folders a member keeps match the live run's, which has deleted them by then.
// A member that the revert would leave pending comes back as such, not as an error.
func previewRevertMember(
	guard *configrestore.Guard,
	member configRestoreRevertMember,
	latestJournal *restore.Journal,
	backupDir string,
	failureMessage string,
	walk *configrestore.RevertWalk,
) ([]restore.RevertResult, *configrestore.PendingRevert, *envelope.Error) {
	if member.legacyPath == "" {
		generation, err := guard.PreviewGenerationMemberRevert(context.Background(), member.member, walk)
		var held *configrestore.PendingRevert
		if errors.As(err, &held) {
			return nil, held, nil
		}
		if err != nil {
			return nil, nil, generationRevertFailure(failureMessage, err)
		}
		return appendGenerationRevertResults(nil, generation), nil, nil
	}
	journal := latestJournal
	if !member.synthetic {
		journalData, err := guard.PreviewLegacyMemberRevert(context.Background(), member.member)
		if err != nil {
			return nil, nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+err.Error())
		}
		if journal, err = restore.ParseJournal(journalData); err != nil {
			return nil, nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+err.Error())
		}
	}
	if held, err := legacyRevertPending(walk, journal); held != nil || err != nil {
		return nil, held, err
	}
	planned, err := restore.PlanRevertWithValidation(journal, backupDir, currentValidationMode)
	if err != nil {
		return nil, nil, legacyRevertFailure(err)
	}
	for _, target := range legacyFilesystemDeletions(journal, planned) {
		if err := walk.AddRemoval(target); err != nil {
			return nil, nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to preview legacy configuration revert: "+err.Error())
		}
	}
	return planned, nil, nil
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

// legacyRevertFailure reports a failed revert of a journal, or a failed preview of one.
func legacyRevertFailure(err error) *envelope.Error {
	failure := envelope.NewError(envelope.ErrRestoreFailed, err.Error())
	var away *restore.HeldKeyError
	if errors.As(err, &away) {
		step := "Rename the registry key " + away.Held.Key() + " to " + away.Target.Name + ", then revert again."
		if away.MadeAgain {
			step = "Revert again."
		}
		return failure.WithDetail(map[string]string{"target": away.Target.Key(), "reason": away.Err.Error()}).WithRemediation(step)
	}
	var unusable *restore.UnusableCopyError
	named := errors.As(err, &unusable)
	var lack *registryfile.LackError
	if errors.As(err, &lack) && (!named || ofTarget(lack.Key, unusable.Target)) {
		what := "the registry key " + lack.Key
		if lack.Value != nil {
			what = fmt.Sprintf("the value %q of the registry key %s", *lack.Value, lack.Key)
		}
		detail := map[string]string{"reason": lack.Error()}
		if named {
			detail["target"] = unusable.Target
		}
		return failure.WithDetail(detail).WithRemediation("Revert again. If Windows still cannot copy " + what + ", rename or delete it in the Registry Editor, then revert again.")
	}
	if !named {
		return failure
	}
	return failure.WithDetail(map[string]string{"target": unusable.Target, "reason": unusable.Err.Error()}).
		WithRemediation("Make sure that Endstate can read " + unusable.Copy + " and change " + unusable.Target + ", then revert again. If that is " +
			"not possible, move the copy to another place and revert again. Endstate then does not undo this change of " + unusable.Target + ", and undoes the rest.")
}

// ofTarget reports whether key is the key target, lies below it, or is what a revert moved aside for it.
func ofTarget(key, target string) bool {
	place, err := registryfile.ImportPlace(target)
	if err != nil {
		return false
	}
	target = place.Key()
	below := len(key) >= len(target) && registryfile.SameKey(key[:len(target)], target) && (len(key) == len(target) || key[len(target)] == '\\')
	return below || place.MovedAside(key)
}

// generationRevertFailure reports a failed generation-aware revert or preview.
// A file or registry value that holds neither the state the restore wrote nor the
// state before it carries the stable reason target_changed_since_restore and its
// name, so a client can explain which edit is why the revert changed nothing.
func generationRevertFailure(message string, err error) *envelope.Error {
	if target, step := changedTargetStep(err); target != "" {
		return envelope.NewError(envelope.ErrRestoreFailed, message).
			WithDetail(map[string]string{"reason": "target_changed_since_restore", "target": target, "diagnostic": err.Error()}).
			WithRemediation(step + ", then revert again.")
	}
	detail := map[string]string{"reason": err.Error()}
	if target, cause, step := stoppedUndo(err); target != "" {
		detail["target"] = target
		return envelope.NewError(envelope.ErrRestoreFailed, message+" "+cause).WithDetail(detail).WithRemediation(step + ". Then revert again.")
	}
	var unusable *configrestore.RecoveryError
	if errors.As(err, &unusable) && unusable.Record != "" {
		detail["reason"] = unusable.Err.Error()
		return envelope.NewError(envelope.ErrRestoreFailed, sanitizeConfigRestoreRefusal(message+" Endstate cannot use its restore records in "+unusable.Record+".")).
			WithDetail(detail).WithRemediation(sanitizeConfigRestoreRefusal(unusableRecordStep(unusable)))
	}
	return envelope.NewError(envelope.ErrRestoreFailed, message).WithDetail(detail)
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
		switch {
		case action.Kept:
			revertAction = "kept"
		case action.BackupUsed:
			revertAction = "reverted"
		}
		results = append(results, restore.RevertResult{Target: action.Target, Action: revertAction, KeptParent: action.KeptParent, Unchanged: action.Unchanged})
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

// revertedBefore says what a revert changed before it failed, because its error has no list
// of results. A target that an earlier try changed back is not one of them.
func revertedBefore(results []restore.RevertResult) []CommandWarning {
	var targets []string
	var said []CommandWarning
	for _, result := range results {
		if note := movedAsideNote(result.MovedAside) + cutTextsNote(result.CutTexts); note != "" {
			said = append(said, CommandWarning{Message: result.Target + ": " + strings.TrimPrefix(note, "; ") + "."})
		}
		switch {
		case result.Unchanged:
		case result.Action == "reverted", result.Action == "deleted":
			targets = append(targets, result.Target)
		case result.Action == "kept":
			if result.Reason != "" {
				continue // the next try decides it again
			}
			said = append(said, keptSettingWarning(result.Target))
		}
	}
	if len(targets) > 0 {
		said = append(said, CommandWarning{Message: "This command changed back: " + strings.Join(targets, ", ") + "."})
	}
	return said
}

func emitConfigRevertResults(emitter *events.Emitter, results []restore.RevertResult, pending []RevertItem, commandFailed, dryRun bool) {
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
			emitter.EmitItem(result.Target, "restore", "installed", "", "Restored from backup"+movedAsideNote(result.MovedAside)+cutTextsNote(result.CutTexts), "")
			revertedCount++
		case result.Action == "deleted":
			emitter.EmitItem(result.Target, "restore", "installed", "", "Deleted created target"+keptFolderNote(result.KeptParent, false)+movedAsideNote(result.MovedAside), "")
			revertedCount++
		case result.Action == "kept":
			if result.Reason != "" {
				emitter.EmitItem(result.Target, "restore", "skipped", "target_kept", capitalized(result.Reason)+movedAsideNote(result.MovedAside)+". "+keptTargetNote(result), "")
			} else {
				emitKeptSetting(emitter, result.Target)
			}
			skippedCount++
		default:
			emitter.EmitItem(result.Target, "restore", "skipped", "", "Nothing to revert", "")
			skippedCount++
		}
	}
	for _, item := range pending {
		emitter.EmitItem(item.ID, "restore", "skipped", "revert_pending", item.Reason+" "+item.Remediation, "")
		skippedCount++
	}
	failedCount := 0
	if commandFailed {
		failedCount = 1
	}
	emitter.EmitSummary("restore", len(results)+len(pending)+failedCount, revertedCount, skippedCount, failedCount)
}
