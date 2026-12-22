// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// settingHeld is the reason for a preference left alone because an interrupted restore
// holds its file or registry value.
var settingHeld = planner.ReasonRecoveryRequired.String()

// interruptedRestores keeps the preferences of a run off the targets of the interrupted
// restores that cannot be undone yet, as the collision check does for the config sets.
type interruptedRestores struct {
	aside []*configrestore.PendingRevert
	kept  []CommandWarning
	held  []heldPreferences
}

// heldPreferences is the preferences of one app that one interrupted restore holds.
type heldPreferences struct {
	module string
	by     *configrestore.PendingRevert
	ids    []string
}

// guardPreferences undoes the interrupted restores that it can, and holds the restore
// lock until release. An interrupted restore of files alone that cannot be undone, and
// a restore history that cannot be read, stop the run, as they stop every command that
// restores. outcome ends that error: it says what the run did not do.
func guardPreferences(dryRun bool, runID, outcome string) (*interruptedRestores, func(), *envelope.Error) {
	ctx := desktopSettingsContext(context.Background())
	if dryRun {
		// A preview is silent about files alone, unless it asks for them.
		ctx = configrestore.WithHeldFiles(ctx)
	}
	aside, kept, release, err := recoverInterruptedRestores(ctx, dryRun, runID)
	if index := slices.IndexFunc(aside, func(held *configrestore.PendingRevert) bool { return held.FilesAlone }); err == nil && index >= 0 {
		err = fmt.Errorf("%w: %w", configrestore.ErrRecoveryRequired, aside[index].Cause)
	}
	if err != nil {
		release()
		envErr := configRestoreRecoveryError(err)
		envErr.Message += " " + outcome
		return nil, nil, envErr
	}
	return &interruptedRestores{aside: aside, kept: kept}, release, nil
}

// free marks a preference as skipped when an interrupted restore holds what c writes.
func (restores *interruptedRestores) free(catalog portable.Catalog, home string, c portable.Change, r *portable.Result) bool {
	if len(restores.aside) == 0 {
		return true
	}
	at, err := catalog.Destination(home, hostOSFn(), c)
	if err != nil {
		return true // nothing writes a preference without a place
	}
	writes := destinationClaims(at)
	index := slices.IndexFunc(restores.aside, func(held *configrestore.PendingRevert) bool {
		return slices.ContainsFunc(held.Actions(), func(action configrestore.Action) bool {
			return slices.ContainsFunc(heldActionClaims(action), func(claim heldClaim) bool { return claim.meets(writes) })
		})
	})
	if index < 0 {
		return true
	}
	r.Status, r.Reason = "skipped", settingHeld
	by := restores.aside[index]
	for i := range restores.held {
		if held := &restores.held[i]; held.module == r.ModuleID && held.by == by {
			held.ids = append(held.ids, r.ID)
			return false
		}
	}
	restores.held = append(restores.held, heldPreferences{r.ModuleID, by, []string{r.ID}})
	return false
}

// destinationClaims names what a preference writes, in the form of the collision check.
func destinationClaims(at portable.Destination) []string {
	if at.RegistryKey == "" {
		return homeTargetClaims(at.File)
	}
	value := &configrestore.RegistryValue{Key: at.RegistryKey, ValueName: at.RegistryValue}
	return []string{concreteConfigRestoreClaim(configrestore.Action{Kind: configrestore.ActionRegistrySet, RegistryValue: value})}
}

// warnings says once per app and interrupted restore which preferences were left alone,
// why, and what to do. left is what did not happen to them.
func (restores *interruptedRestores) warnings(catalog portable.Catalog, left string) []CommandWarning {
	var out []CommandWarning
	for _, held := range restores.held {
		cause, remediation := describePendingRevert(held.by)
		out = append(out, CommandWarning{Code: settingHeld, ModuleID: held.module, Message: fmt.Sprintf("%s of %s %s %s. %s %s",
			strings.Join(held.ids, ", "), catalog[held.module].DisplayName, plural(len(held.ids), "is", "are"), left, cause, remediation)})
	}
	return out
}
