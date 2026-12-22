// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// storeRevert reverts the runs of the restore store for one revert command.
type storeRevert struct {
	guard                      *configrestore.Guard
	latestPath, latestIdentity string
	latestJournal              *restore.Journal
	latestConsumed             bool
	backupDir                  string
	replaced                   *restore.RevertBackup
	dryRun                     bool
}

// storeRevertOutcome is what one run came to. undone counts the members that the
// revert finished, or would finish in a dry run.
type storeRevertOutcome struct {
	results     []restore.RevertResult
	pending     []*configrestore.PendingRevert
	undone      int
	journalUsed string
}

// revert undoes every member of the run that can be undone now, newest first, and
// leaves the others pending. earlier holds what the newer runs left pending.
//
// A refusal anywhere in the run must leave the whole run untouched. An edited oldest
// member would otherwise refuse only after the newer ones were reverted and backed up,
// so a live run classifies every member against the current state first, writing
// nothing. A restore refuses two config sets that share a target (target_collision), so
// a member's classification does not depend on the members reverted before it. The
// folders it keeps do: an older member's folder is empty once the newer members' files
// are gone, so the preview carries their removals, as the live run makes them.
func (s storeRevert) revert(run *configrestore.StoreRun, earlier []*configrestore.PendingRevert) (storeRevertOutcome, *envelope.Error) {
	var outcome storeRevertOutcome
	failureMessage := revertFailureMessage
	if s.dryRun {
		failureMessage = previewFailureMessage
	}
	members := configRestoreRevertMembers(run, s.latestPath, s.latestIdentity, s.latestJournal, s.latestConsumed)
	undoable := make([]configRestoreRevertMember, 0, len(members))
	walk := s.guard.NewRevertWalk(earlier)
	for index := len(members) - 1; index >= 0; index-- {
		member := members[index]
		previewed, held, err := previewRevertMember(s.guard, member, s.latestJournal, s.backupDir, failureMessage, walk)
		if err != nil {
			return outcome, err
		}
		if held != nil {
			outcome.pending = append(outcome.pending, held)
			continue
		}
		undoable = append(undoable, member)
		if s.dryRun {
			outcome.results = append(outcome.results, previewed...)
			outcome.undone++
			if member.legacyPath != "" {
				outcome.journalUsed = member.legacyPath
			}
		}
	}
	if s.dryRun {
		return outcome, nil
	}
	for _, member := range undoable {
		if member.legacyPath != "" {
			if err := s.revertLegacy(member, &outcome); err != nil {
				return outcome, err
			}
			outcome.undone++
			continue
		}
		generation, err := s.guard.RevertGenerationMember(context.Background(), member.member, s.replaced)
		outcome.results = appendGenerationRevertResults(outcome.results, generation)
		// The write can fail, or the desktop can go away, after the check above.
		var held *configrestore.PendingRevert
		if errors.As(err, &held) {
			outcome.pending = append(outcome.pending, held)
			continue
		}
		if err != nil {
			return outcome, generationRevertFailure(failureMessage, err)
		}
		outcome.undone++
	}
	return outcome, nil
}

func (s storeRevert) revertLegacy(member configRestoreRevertMember, outcome *storeRevertOutcome) *envelope.Error {
	if member.synthetic {
		registered, registerErr := s.guard.RegisterLegacyJournal(member.legacyPath)
		if registerErr != nil {
			return envelope.NewError(envelope.ErrRestoreFailed, "Failed to register legacy restore journal: "+registerErr.Error())
		}
		member.member = registered
		member.legacyPath = registered.LegacyJournalPath()
	}
	workRoot, journalData, workErr := s.guard.PrepareLegacyMemberRevert(context.Background(), member.member)
	if workErr != nil {
		return envelope.NewError(envelope.ErrRestoreFailed, "Failed to prepare durable legacy configuration revert.").
			WithDetail(map[string]string{"reason": workErr.Error()})
	}
	journal, readErr := restore.ParseJournal(journalData)
	if readErr != nil {
		return envelope.NewError(envelope.ErrRestoreFailed, "Failed to read restore journal: "+readErr.Error())
	}
	legacyResults, revertErr := runDurableLegacyRevert(journal, s.backupDir, workRoot, s.replaced)
	outcome.results = append(outcome.results, legacyResults...)
	if revertErr != nil {
		return envelope.NewError(envelope.ErrRestoreFailed, revertErr.Error())
	}
	if markErr := s.guard.MarkLegacyMemberReverted(context.Background(), member.member); markErr != nil {
		return envelope.NewError(envelope.ErrRestoreFailed, "Failed to record legacy configuration revert.").
			WithDetail(map[string]string{"reason": markErr.Error()})
	}
	outcome.journalUsed = member.legacyPath
	return nil
}

// holdsLatestJournal reports that the newest legacy journal belongs to one of the runs.
func (s storeRevert) holdsLatestJournal(runs []*configrestore.StoreRun) bool {
	for _, run := range runs {
		if s.latestJournal != nil && s.latestJournal.RunID == run.RunID() {
			return true
		}
		for _, member := range run.Members() {
			if member.Kind() == configrestore.StoreMemberLegacy && filepath.Clean(member.LegacyJournalPath()) == filepath.Clean(s.latestIdentity) {
				return true
			}
		}
	}
	return false
}

// legacyRevertPending answers for the files of a legacy journal: whether a newer
// pending change holds one of them.
func legacyRevertPending(walk *configrestore.RevertWalk, journal *restore.Journal) (*configrestore.PendingRevert, *envelope.Error) {
	var targets []string
	for _, entry := range journal.Entries {
		if !strings.HasPrefix(entry.RestoreType, "registry-") {
			targets = append(targets, entry.TargetPath)
		}
	}
	held, err := walk.LegacyRevertPending(journal.RunID, targets)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrRestoreFailed, "Failed to compare a legacy restore with the pending changes: "+err.Error())
	}
	return held, nil
}

// pendingRevertItems lists each target that stays as the restore left it, with its
// cause and the next step. older says that the revert stopped before an older restore.
func pendingRevertItems(pending []*configrestore.PendingRevert, older bool) []RevertItem {
	var items []RevertItem
	for _, held := range pending {
		reason, remediation := describePendingRevert(held)
		if older && !strings.Contains(remediation, "--skip-pending") {
			remediation += " " + skipPendingStep
		}
		for _, target := range held.Targets {
			items = append(items, RevertItem{
				ID: target, Type: "revert", TargetPath: target, Status: "pending", Reason: reason, Action: "skipped",
				RestoreRunID: held.RestoreRunID, ModuleID: held.ModuleID, ConfigSetID: held.ConfigSetID, Remediation: remediation,
			})
		}
	}
	return items
}

// skipPendingStep goes on past each undo that waits, except an interrupted restore of
// files alone: every revert stops at that one.
const skipPendingStep = "To undo older restores without this one, run revert with --skip-pending."

// describePendingRevert says why a change is not undone and what the person does next.
// A remedy that may not be theirs to take, or that may not help, names --skip-pending too,
// unless a revert with that flag stops at the change as well.
func describePendingRevert(held *configrestore.PendingRevert) (reason, remediation string) {
	reason, remediation, unsure := describeHeldUndo(held)
	if remediation == "" {
		remediation, unsure = "Endstate knows no step that makes this undo possible.", true
	}
	if unsure && !held.FilesAlone {
		remediation = sanitizeConfigRestoreRefusal(remediation + " " + skipPendingStep)
	}
	return reason, remediation
}

// describeHeldUndo is describePendingRevert without --skip-pending. remediation is ""
// when no step is known, and unsure says that a known one may not help.
func describeHeldUndo(held *configrestore.PendingRevert) (reason, remediation string, unsure bool) {
	if held.Waits() {
		return "This waits for a newer change of the same target that is not undone yet.",
			"Finish the newer change first, then run revert again.", false
	}
	var unusable *configrestore.RecoveryError
	if errors.As(held.Cause, &unusable) && unusable.Record != "" {
		reason, remediation = "Endstate cannot use its restore records in "+unusable.Record, unusableRecordStep(unusable)
		if held.Unknown {
			return sanitizeConfigRestoreRefusal(reason + ", so it does not know what an interrupted restore wrote."), sanitizeConfigRestoreRefusal(remediation), false
		}
		reason += "."
	} else if target, step := changedTargetStep(held.Cause); target != "" {
		reason, remediation = target+" changed after the restore.", step+". Then run the command again."
	} else if reason, remediation, unsure = describeUndoError(held.Cause); remediation != "" {
		remediation = capitalized(remediation) + "."
		if !strings.Contains(remediation, "un the command") {
			remediation += " Then run the command again."
		}
	}
	if held.Interrupted {
		reason = "An earlier restore was interrupted, and its changes stay for now. " + reason
	}
	return sanitizeConfigRestoreRefusal(reason), sanitizeConfigRestoreRefusal(remediation), unsure
}

// unusableRecordStep has a second way out, because a person may have no backup.
func unusableRecordStep(unusable *configrestore.RecoveryError) string {
	gone := recordGone
	if unusable.TransactionID == "" {
		gone = "After the move, Endstate can no longer undo any earlier restore."
	}
	return "Check that Endstate can read and write " + unusable.Record + " and the files in it. If one of them is missing or changed, " +
		"put it back from a backup, or move that folder to another place. " + gone + " Then run the command again."
}

// recordGone is what a person gives up with the record of a restore.
const recordGone = "After the move, Endstate can no longer undo that restore, so its changes stay."

// describeUndoError says what stops an undo. step is "" when none is known, and skip
// says that the step may not help.
func describeUndoError(err error) (reason, step string, skip bool) {
	subject, desktop := "Endstate cannot undo this change now: ", ""
	var undo *configrestore.UndoError
	if errors.As(err, &undo) {
		err = undo.Err
		if desktop = undo.Desktop; desktop != "" {
			subject = desktop + " cannot undo this setting now: "
		} else {
			subject = "Endstate cannot undo the change of " + undo.Target + " now: "
		}
	}
	var refusal *desktopsettings.Error
	switch {
	case errors.As(err, &refusal):
		return subject + refusal.Detail + ".", refusal.Remediation, refusal.Alternative != ""
	case errors.Is(err, desktopsettings.ErrConflict):
		return subject + "this session keeps its settings in another place than the session that was restored.",
			"run the command from the " + desktop + " session that the settings were restored in", false
	case errors.Is(err, desktopsettings.ErrWrite):
		return subject + err.Error() + ".",
			"check that the file with the settings of " + desktop + " and its folder are not read-only, and that the disk is not full", true
	}
	if undo != nil && desktop == "" {
		step = "check that Endstate can read and write " + undo.Target + " and its folder " + filepath.Dir(undo.Target) + ", and that the disk is not full"
	}
	return subject + err.Error() + ".", step, true
}

// stoppedUndo names the file or registry value that stops an undo, with the cause and the
// step of the person. All are empty when err names no target.
func stoppedUndo(err error) (target, cause, step string) {
	if target, step = changedTargetStep(err); target != "" {
		return target, target + " changed after the restore.", step
	}
	var undo *configrestore.UndoError
	if !errors.As(err, &undo) || undo.Desktop != "" {
		return "", "", ""
	}
	cause, step, _ = describeUndoError(undo)
	return undo.Target, sanitizeConfigRestoreRefusal(cause), capitalized(step)
}

func capitalized(text string) string { return strings.ToUpper(text[:1]) + text[1:] }

// changedTargetStep names the target that something edited after the restore, and the
// step that lets the undo go on; both are empty when err has another cause.
func changedTargetStep(err error) (target, step string) {
	var changed *configrestore.ChangedTargetError
	if !errors.As(err, &changed) {
		return "", ""
	}
	return changed.Target, "Change " + changed.Target + " back to the state the restore wrote or to its earlier state"
}
