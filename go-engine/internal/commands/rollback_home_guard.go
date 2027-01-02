// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// recoverInterruptedRestores is the start of every command that writes outside of the
// configuration restore: nothing writes over an interrupted restore that cannot be
// undone yet, because recovery would lose the state to put back. A live command undoes
// the interrupted restores that it can and holds the restore lock until release, which
// runs after its writes. A preview only looks. aside is what stays.
func recoverInterruptedRestores(notes *commandNotes, dryRun bool, runID string) (aside []*configrestore.PendingRevert, release func(), err error) {
	ctx := configrestore.WithHeldRecords(desktopSettingsContext(context.Background()))
	stateDir, logsDir := restoreDirectories(resolveRepoRootFn())
	options := configRestoreExecutionOptions{StateDir: stateDir, JournalLogsDir: logsDir, RunID: runID, HostBoundary: newConfigRestoreHostBoundary(currentValidationMode)}
	options.Registry, _ = newConfigRestorePlatformAdapters(currentValidationMode)
	if dryRun {
		aside, err = notes.preview(ctx, options)
		return aside, func() {}, err
	}
	guard, err := notes.begin(ctx, options)
	if err != nil {
		return nil, func() {}, err
	}
	return guard.SetAside(), func() { _ = guard.Close() }, nil
}

// guardHomeRollback applies the rule of every apply lane to a recorded Home Manager
// generation: its activation runs between the recovery and release.
func guardHomeRollback(notes *commandNotes, homeRef *provision.HomeGenRef, dryRun bool, runID string) (release func(), envErr *envelope.Error) {
	aside, release, err := recoverInterruptedRestores(notes, dryRun, runID)
	if err != nil {
		return release, configRestoreRecoveryError(err)
	}
	kept := notes.keptSettings()
	if len(aside)+len(kept) == 0 {
		return release, nil
	}
	writes := homeGenerationWrites(homeRef.ActivationOutput, dryRun)
	var block configRestoreBlock
	var over string
	if index := slices.IndexFunc(aside, func(held *configrestore.PendingRevert) bool {
		return held.Unknown || slices.ContainsFunc(held.Actions(), writes)
	}); index >= 0 {
		block, over = configRestoreBlock{reason: planner.ReasonRecoveryRequired, held: aside[index]}, "an interrupted restore"
	} else if index := slices.IndexFunc(kept, writes); index >= 0 {
		block, over = configRestoreBlock{reason: planner.ReasonSettingConflict, kept: kept[index].Target}, "a setting that changed after a restore"
	} else {
		return release, nil
	}
	envErr = homeManagerBlockError(block, "")
	envErr.Message = "The rollback changed no packages, because its Home Manager generation can write over " + over + ". " + envErr.Message
	return release, envErr.WithRemediation(envErr.Remediation + " A rollback without --enable-restore changes packages only.")
}

// homeGenerationWrites answers whether a built activation can write what a restore
// wrote. A build that is gone, or that calls dconf with keys that no record names,
// leaves that unknown, and unknown counts as yes.
func homeGenerationWrites(output string, preview bool) func(configrestore.Action) bool {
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
		return slices.ContainsFunc(heldActionClaims(action, preview), func(held heldClaim) bool { return held.meets(claims) })
	}
}
