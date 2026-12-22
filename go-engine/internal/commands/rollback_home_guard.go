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
// runs after its writes. A preview only looks. aside is what stays, and kept names the
// settings that recovery left because something changed them.
func recoverInterruptedRestores(ctx context.Context, dryRun bool, runID string) (aside []*configrestore.PendingRevert, kept []CommandWarning, release func(), err error) {
	stateDir, _ := restoreDirectories(resolveRepoRootFn())
	options := configRestoreExecutionOptions{StateDir: stateDir, RunID: runID, HostBoundary: newConfigRestoreHostBoundary(currentValidationMode)}
	options.Registry, _ = newConfigRestorePlatformAdapters(currentValidationMode)
	if dryRun {
		aside, err = previewSetAside(ctx, options)
		return aside, nil, func() {}, err
	}
	guard, err := beginLiveConfigRestoreFn(ctx, stateDir, runID, options.Registry, options.HostBoundary)
	if err != nil {
		return nil, nil, func() {}, err
	}
	for _, target := range guard.KeptInRecovery() {
		kept = append(kept, keptSettingWarning(target))
	}
	return guard.SetAside(), kept, func() { _ = guard.Close() }, nil
}

// nameKeptSettings puts the settings that recovery kept in a rollback's warnings, or in
// its error when no result carries them.
func nameKeptSettings(result interface{}, resultErr *envelope.Error, kept []CommandWarning) {
	if payload, ok := result.(*RollbackResult); ok && payload != nil {
		payload.Warnings = append(payload.Warnings, kept...)
	} else if resultErr != nil {
		for _, warning := range kept {
			resultErr.Message += " " + warning.Message
		}
	}
}

// guardHomeRollback applies the rule of every apply lane to a recorded Home Manager
// generation: its activation runs between the recovery and release.
func guardHomeRollback(homeRef *provision.HomeGenRef, dryRun bool, runID string) (release func(), kept []CommandWarning, envErr *envelope.Error) {
	aside, kept, release, err := recoverInterruptedRestores(configrestore.WithHeldFiles(desktopSettingsContext(context.Background())), dryRun, runID)
	if err != nil {
		return release, nil, configRestoreRecoveryError(err)
	}
	if len(aside) == 0 {
		return release, kept, nil
	}
	writes := homeGenerationWrites(homeRef.ActivationOutput)
	index := slices.IndexFunc(aside, func(held *configrestore.PendingRevert) bool { return slices.ContainsFunc(held.Actions(), writes) })
	if index < 0 {
		return release, kept, nil
	}
	envErr = homeManagerBlockError(configRestoreBlock{reason: planner.ReasonRecoveryRequired, held: aside[index]}, "")
	envErr.Message = "The rollback changed no packages, because its Home Manager generation can write over an interrupted restore. " + envErr.Message
	return release, kept, envErr.WithRemediation(envErr.Remediation + " A rollback without --enable-restore changes packages only.")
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
