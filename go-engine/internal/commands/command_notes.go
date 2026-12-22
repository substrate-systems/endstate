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

// recoveredBefore gives what a recovery had done when it stopped with an error.
func recoveredBefore(err error) []configrestore.GenerationRevertAction {
	var stopped *configrestore.RecoveryError
	if errors.As(err, &stopped) {
		return stopped.Recovered
	}
	return nil
}
