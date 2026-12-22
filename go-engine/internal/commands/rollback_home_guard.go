// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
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
// the recovery changed back, or would change back.
func recoverInterruptedRestores(ctx context.Context, dryRun bool, runID string) (aside []*configrestore.PendingRevert, done recoveryWarnings, release func(), err error) {
	stateDir, _ := restoreDirectories(resolveRepoRootFn())
	options := configRestoreExecutionOptions{StateDir: stateDir, RunID: runID, HostBoundary: newConfigRestoreHostBoundary(currentValidationMode)}
	options.Registry, _ = newConfigRestorePlatformAdapters(currentValidationMode)
	if dryRun {
		aside, recovered, err := previewSetAside(ctx, options)
		return aside, warnRecovered(recovered, true), func() {}, err
	}
	guard, err := beginLiveConfigRestoreFn(ctx, stateDir, runID, options.Registry, options.HostBoundary)
	if err != nil {
		return nil, recoveryWarnings{}, func() {}, err
	}
	return guard.SetAside(), warnRecovered(guard.Recovered(), false), func() { _ = guard.Close() }, nil
}

// recoveryWarnings says what the recovery did before the command itself. undone names
// what it changed back, and kept the settings that it left because something changed them.
type recoveryWarnings struct{ undone, kept []CommandWarning }

func warnRecovered(actions []configrestore.GenerationRevertAction, dryRun bool) (done recoveryWarnings) {
	var targets []string
	for _, action := range actions {
		if action.Kept {
			done.kept = append(done.kept, keptSettingWarning(action.Target))
		} else {
			targets = append(targets, action.Target)
		}
	}
	if len(targets) == 0 {
		return done
	}
	message := "An earlier restore was interrupted, so this command undid it first. It changed back: " + strings.Join(targets, ", ") + "."
	if dryRun {
		message = "An earlier restore was interrupted, so this command would undo it first. It would change back: " + strings.Join(targets, ", ") + ". The preview shows them as they are now."
	}
	done.undone = []CommandWarning{{Code: "interrupted_restore_undone", Message: message}}
	return done
}

func (done recoveryWarnings) all() []CommandWarning {
	return append(slices.Clone(done.undone), done.kept...)
}

// name puts the warnings in a rollback's result. An error names the kept settings too,
// because it is what a person reads, and what was changed back when it has no result.
func (done recoveryWarnings) name(result interface{}, resultErr *envelope.Error) {
	said := done.kept
	if payload, ok := result.(*RollbackResult); ok && payload != nil {
		payload.Warnings = append(payload.Warnings, done.all()...)
	} else {
		said = done.all()
	}
	if resultErr != nil {
		for _, warning := range said {
			resultErr.Message += " " + warning.Message
		}
	}
}

// guardHomeRollback applies the rule of every apply lane to a recorded Home Manager
// generation: its activation runs between the recovery and release.
func guardHomeRollback(homeRef *provision.HomeGenRef, dryRun bool, runID string) (release func(), done recoveryWarnings, envErr *envelope.Error) {
	aside, done, release, err := recoverInterruptedRestores(configrestore.WithHeldFiles(desktopSettingsContext(context.Background())), dryRun, runID)
	if err != nil {
		return release, done, configRestoreRecoveryError(err)
	}
	if len(aside) == 0 {
		return release, done, nil
	}
	writes := homeGenerationWrites(homeRef.ActivationOutput)
	index := slices.IndexFunc(aside, func(held *configrestore.PendingRevert) bool { return slices.ContainsFunc(held.Actions(), writes) })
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
