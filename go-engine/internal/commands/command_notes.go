// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// commandNotes is what a command has to say however it ends: what the recovery of
// interrupted restores changed before it, and what it leaves alone because of one. Only
// answer makes one for a command, and only begin and preview open the restore store for a
// command that writes over it. So a recovery is named on every way out, also on one that
// is added later.
type commandNotes struct {
	warnings []CommandWarning
	// kept holds the desktop values that the recovery left, because something changed them
	// after the restore. No lane of the same command writes over one.
	kept []configrestore.Action
}

// answer runs a command and puts its notes in the result and in the error that it ends
// with. An error is often all that a person reads, so it repeats what the result says.
func answer(run func(notes *commandNotes) (interface{}, *envelope.Error)) (interface{}, *envelope.Error) {
	notes := &commandNotes{}
	data, envErr := run(notes)
	appendCommandWarnings(data, notes.warnings)
	if envErr != nil {
		for _, warning := range notes.warnings {
			if !strings.Contains(envErr.Message, warning.Message) {
				envErr.Message += " " + warning.Message
			}
		}
	}
	return data, envErr
}

func (notes *commandNotes) add(warnings ...CommandWarning) {
	if len(warnings) > 0 { // a restore session outside a command has no notes
		notes.warnings = append(notes.warnings, warnings...)
	}
}

// keptSettings returns the desktop values that no lane of this command may write.
func (notes *commandNotes) keptSettings() []configrestore.Action {
	if notes == nil {
		return nil
	}
	return notes.kept
}

// begin undoes the interrupted restores that it can and holds the restore lock until the
// guard is closed. It notes what that changed, also when it ends in an error.
func (notes *commandNotes) begin(ctx context.Context, options configRestoreExecutionOptions) (liveConfigRestoreGuard, error) {
	guard, err := notes.beginRevert(ctx, options)
	if err == nil && guard != nil {
		notes.stoppedEarly(guard.StoppedRestores(), stoppedRestoreStep, false)
	}
	return guard, err
}

// beginRevert is begin for a revert, which says at its end what it did about a stopped restore.
func (notes *commandNotes) beginRevert(ctx context.Context, options configRestoreExecutionOptions) (liveConfigRestoreGuard, error) {
	ctx = configrestore.WithJournalFolder(ctx, options.JournalLogsDir)
	guard, err := beginLiveConfigRestoreFn(ctx, options.StateDir, options.RunID, options.Registry, options.HostBoundary)
	if err != nil {
		notes.recovered(recoveredBefore(err), false)
		return nil, err
	}
	if guard != nil {
		notes.recovered(guard.Recovered(), false)
	}
	return guard, nil
}

// preview returns the interrupted restores that begin would leave, and notes what it would
// change back. It writes nothing.
func (notes *commandNotes) preview(ctx context.Context, options configRestoreExecutionOptions) ([]*configrestore.PendingRevert, error) {
	guard, err := configrestore.BeginPreviewWithBoundary(ctx, options.StateDir, options.Registry, options.HostBoundary)
	if err != nil {
		return nil, err
	}
	aside, err := guard.PreviewSetAside(ctx)
	notes.recovered(guard.Recovered(), true)
	notes.stoppedEarly(guard.StoppedRestores(), stoppedRestoreStep, true)
	return aside, errors.Join(err, guard.Close())
}

// recovered notes what a recovery changed back, and the settings that it left because
// something changed them.
func (notes *commandNotes) recovered(actions []configrestore.GenerationRevertAction, dryRun bool) {
	var targets []string
	var kept []CommandWarning
	for _, action := range actions {
		if action.Kept {
			kept = append(kept, keptSettingWarning(action.Target))
			notes.kept = append(notes.kept, configrestore.Action{Kind: action.Kind, Target: action.Target, DesktopTarget: action.DesktopTarget})
		} else if !slices.Contains(targets, action.Target) {
			// Two interrupted restores can have written one target.
			targets = append(targets, action.Target)
		}
	}
	if len(targets) > 0 {
		message := "An earlier restore was interrupted, so this command first undid what it could. It changed back: " + strings.Join(targets, ", ") + "."
		if dryRun {
			message = "An earlier restore was interrupted, so this command would first undo what it can. It would change back: " + strings.Join(targets, ", ") + ". The preview shows them as they are now."
		}
		notes.add(CommandWarning{Code: "interrupted_restore_undone", Message: message})
	}
	notes.add(kept...)
}

// stoppedRestoreStep is what a command that is not a revert says about the next step. The command can
// be the restore that finishes the stopped one, so this does not ask for one.
const stoppedRestoreStep = "A restore of the same manifest finishes it. To undo it, run revert, which undoes newer restores first."

// stoppedEarly notes the restores that stopped before they were finished. step says what a
// person can do about one that is in the history.
func (notes *commandNotes) stoppedEarly(restores []configrestore.StoppedRestore, step string, dryRun bool) {
	for _, stopped := range restores {
		notes.add(CommandWarning{Code: "restore_stopped_early", Message: describeStoppedRestore(stopped, step, dryRun)})
	}
}

func describeStoppedRestore(stopped configrestore.StoppedRestore, step string, dryRun bool) string {
	if stopped.Newer != "" {
		return "A restore of a newer Endstate stopped before it finished. Its records are in " + stopped.Newer +
			". Undo it with that version. If you do not need to undo it, move that folder to another place."
	}
	name := "An earlier restore"
	if stopped.RunID != "" {
		name += " (" + stopped.RunID + ")"
	}
	sentences := []string{name + " stopped before it finished."}
	if len(stopped.Unfinished) > 0 {
		sentences = append(sentences, "It may not have finished these targets: "+strings.Join(stopped.Unfinished, ", ")+".")
	} else if stopped.RunID != "" && len(stopped.LeftValues) == 0 {
		sentences = append(sentences, "It finished each target that it had started.")
	}
	for _, value := range stopped.LeftValues {
		sentences = append(sentences, "Endstate leaves "+value.Target+" as it is, and no revert can undo it. Its earlier value is in "+value.Copy+".")
	}
	if len(stopped.Damaged) > 0 {
		moved := "This command moves them to "
		if dryRun {
			moved = "A command that is not a preview moves them to "
		}
		sentences = append(sentences, "Some of its records are damaged, so Endstate does not know their targets and cannot undo them. "+
			moved+strings.Join(stopped.Damaged, ", ")+".")
	}
	if stopped.RunID != "" && !stopped.Undone {
		sentences = append(sentences, step)
	}
	return strings.Join(sentences, " ")
}

// recoveredBefore gives what a recovery had done when it stopped with an error.
func recoveredBefore(err error) []configrestore.GenerationRevertAction {
	var stopped *configrestore.RecoveryError
	if errors.As(err, &stopped) {
		return stopped.Recovered
	}
	return nil
}
