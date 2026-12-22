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
		// The desktop can refuse the write, or go away, after the check above.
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
		if older {
			remediation += " To leave it and undo the restore before this one, run revert with --skip-pending."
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

// describePendingRevert says why a change is not undone and what the person does next.
// Any command recovers an interrupted restore, and only revert undoes a finished one.
func describePendingRevert(held *configrestore.PendingRevert) (reason, remediation string) {
	if held.Waits() {
		return "This waits for a newer change of the same target that is not undone yet.",
			"Finish the newer change first, then run revert again."
	}
	command, prefix := "run revert", ""
	if held.Interrupted {
		command, prefix = "run the command", "An earlier restore was interrupted, and its changes stay for now. "
	}
	if target, step := changedTargetStep(held.Cause); target != "" {
		return sanitizeConfigRestoreRefusal(prefix + target + " changed after the restore."), sanitizeConfigRestoreRefusal(step + ", then " + command + " again.")
	}
	cause, step := "it does not let the value change now", command+" from the "+held.Desktop+" session that the settings were restored in"
	var refusal *desktopsettings.Error
	if errors.As(held.Cause, &refusal) {
		cause = refusal.Detail
		if refusal.Remediation != "" {
			step = refusal.Remediation
		}
	} else if errors.Is(held.Cause, desktopsettings.ErrConflict) {
		cause = "this session keeps its settings in another place than the session that was restored"
	}
	step = capitalized(strings.Replace(step, "run the command from", command+" from", 1)) + "."
	if !strings.HasPrefix(step, capitalized(command)) {
		step += " Then " + command + " again."
	}
	return sanitizeConfigRestoreRefusal(prefix + held.Desktop + " cannot undo this setting now: " + cause + "."), sanitizeConfigRestoreRefusal(step)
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
