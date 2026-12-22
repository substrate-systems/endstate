// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// recoverInterruptedRestores is the start of every command that writes outside of the
// configuration restore: nothing writes over an interrupted restore that cannot be
// undone yet, because recovery would lose the state to put back. A live command undoes
// the interrupted restores that it can and holds the restore lock until release, which
// runs after its writes. A preview only looks. aside is what stays, and done names what
// the recovery changed back, or would change back, also when it ends in an error.
func recoverInterruptedRestores(dryRun bool, runID string) (aside []*configrestore.PendingRevert, done []CommandWarning, release func(), err error) {
	ctx := configrestore.WithHeldRecords(desktopSettingsContext(context.Background()))
	stateDir, _ := restoreDirectories(resolveRepoRootFn())
	options := configRestoreExecutionOptions{StateDir: stateDir, RunID: runID, HostBoundary: newConfigRestoreHostBoundary(currentValidationMode)}
	options.Registry, _ = newConfigRestorePlatformAdapters(currentValidationMode)
	if dryRun {
		aside, recovered, err := previewSetAside(ctx, options)
		return aside, warnRecovered(recovered, true), func() {}, err
	}
	guard, err := beginLiveConfigRestoreFn(ctx, stateDir, runID, options.Registry, options.HostBoundary)
	if err != nil {
		return nil, warnRecovered(recoveredBefore(err), false), func() {}, err
	}
	return guard.SetAside(), warnRecovered(guard.Recovered(), false), func() { _ = guard.Close() }, nil
}

// recoveredBefore gives what a recovery had done when it stopped with an error.
func recoveredBefore(err error) []configrestore.GenerationRevertAction {
	var stopped *configrestore.RecoveryError
	if errors.As(err, &stopped) {
		return stopped.Recovered
	}
	return nil
}

// warnRecovered says what the recovery did before the command itself: what it changed
// back, and the settings that it left because something changed them.
func warnRecovered(actions []configrestore.GenerationRevertAction, dryRun bool) []CommandWarning {
	var targets []string
	var kept []CommandWarning
	for _, action := range actions {
		if action.Kept {
			kept = append(kept, keptSettingWarning(action.Target))
		} else {
			targets = append(targets, action.Target)
		}
	}
	if len(targets) == 0 {
		return kept
	}
	message := "An earlier restore was interrupted, so this command first undid what it could. It changed back: " + strings.Join(targets, ", ") + "."
	if dryRun {
		message = "An earlier restore was interrupted, so this command would first undo what it can. It would change back: " + strings.Join(targets, ", ") + ". The preview shows them as they are now."
	}
	return append([]CommandWarning{{Code: "interrupted_restore_undone", Message: message}}, kept...)
}

// nameWarnings adds what warnings say to an error, which is often all that a person
// reads. What the error says already is not repeated.
func nameWarnings(envErr *envelope.Error, warnings []CommandWarning) {
	if envErr == nil {
		return
	}
	for _, warning := range warnings {
		if !strings.Contains(envErr.Message, warning.Message) {
			envErr.Message += " " + warning.Message
		}
	}
}

// nameRecovered puts what the recovery did in a rollback's result and in its error.
func nameRecovered(done []CommandWarning, result interface{}, resultErr *envelope.Error) {
	if payload, ok := result.(*RollbackResult); ok && payload != nil {
		payload.Warnings = append(payload.Warnings, done...)
	}
	nameWarnings(resultErr, done)
}

// guardHomeRollback applies the rule of every apply lane to a recorded Home Manager
// generation: its activation runs between the recovery and release.
func guardHomeRollback(homeRef *provision.HomeGenRef, dryRun bool, runID string) (release func(), done []CommandWarning, envErr *envelope.Error) {
	aside, done, release, err := recoverInterruptedRestores(dryRun, runID)
	if err != nil {
		return release, done, configRestoreRecoveryError(err)
	}
	if len(aside) == 0 {
		return release, done, nil
	}
	writes := homeGenerationWrites(homeRef.ActivationOutput)
	index := slices.IndexFunc(aside, func(held *configrestore.PendingRevert) bool {
		return held.Unknown || slices.ContainsFunc(held.Actions(), writes)
	})
	if index < 0 {
		return release, done, nil
	}
	envErr = homeManagerBlockError(configRestoreBlock{reason: planner.ReasonRecoveryRequired, held: aside[index]}, "")
	envErr.Message = "The rollback changed no packages, because its Home Manager generation can write over an interrupted restore. " + envErr.Message
	return release, done, envErr.WithRemediation(envErr.Remediation + " A rollback without --enable-restore changes packages only.")
}

// homeGenerationWrites answers whether a built activation can write what a restore
// wrote. A build that is gone, or that calls dconf with keys that no record names,
// leaves that unknown, and unknown counts as yes.
func homeGenerationWrites(output string) func(configrestore.Action) bool {
	leaves, err := readHomeLeaves(output)
	if err != nil {
		return func(configrestore.Action) bool { return true }
	}
	claims := leaves.claims()
	script, scriptErr := os.ReadFile(filepath.Join(output, "activate"))
	callsDconf := scriptErr != nil || bytes.Contains(script, []byte("dconf"))
	return func(action configrestore.Action) bool {
		if action.DesktopTarget != nil && action.DesktopTarget.File == "" && callsDconf {
			return true
		}
		return slices.ContainsFunc(heldActionClaims(action), func(held heldClaim) bool { return held.meets(claims) })
	}
}
