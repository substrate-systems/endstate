// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// settingHeld is the reason for a preference left alone because an interrupted restore
// holds its file or registry value.
var settingHeld = planner.ReasonRecoveryRequired.String()

// interruptedRestores keeps the preferences of a run off the targets of the interrupted
// restores that cannot be undone yet, as the collision check does for the config sets.
type interruptedRestores struct {
	aside   []*configrestore.PendingRevert
	held    []heldPreferences
	preview bool
}

// heldPreferences is the preferences of one app that one interrupted restore holds.
type heldPreferences struct {
	module string
	by     *configrestore.PendingRevert
	ids    []string
}

// guardPreferences undoes the interrupted restores that it can, and holds the restore
// lock until release. Only what the others hold is left out. A restore history that
// cannot be used at all counts as one restore that can hold every preference.
func guardPreferences(notes *commandNotes, dryRun bool, runID string) (*interruptedRestores, func()) {
	aside, release, err := recoverInterruptedRestores(notes, dryRun, runID)
	if err != nil {
		var unusable *configrestore.RecoveryError
		if !errors.As(err, &unusable) || unusable.Record == "" {
			stateDir, _ := restoreDirectories(resolveRepoRootFn())
			err = &configrestore.RecoveryError{Record: filepath.Join(stateDir, "config-restore"), Err: err}
		}
		aside = append(aside, &configrestore.PendingRevert{Unknown: true, Cause: err})
	}
	return &interruptedRestores{aside: aside, preview: dryRun}, release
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
	writes := destinationClaims(at, restores.preview)
	index := slices.IndexFunc(restores.aside, func(held *configrestore.PendingRevert) bool {
		return held.Unknown || slices.ContainsFunc(held.Actions(), func(action configrestore.Action) bool {
			return slices.ContainsFunc(heldActionClaims(action, restores.preview), func(claim heldClaim) bool { return claim.meets(writes) })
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
func destinationClaims(at portable.Destination, preview bool) []string {
	if at.RegistryKey == "" {
		return fileClaims(at.File, preview)
	}
	value := &configrestore.RegistryValue{Key: at.RegistryKey, ValueName: at.RegistryValue}
	return []string{concreteConfigRestoreClaim(configrestore.Action{Kind: configrestore.ActionRegistrySet, RegistryValue: value})}
}

// warnings says once per app and interrupted restore which preferences were left alone,
// why, and what to do. left is what did not happen to them. In a rollback, selected holds
// the generations whose packages would go, and changes the preferences of the run.
func (restores *interruptedRestores) warnings(catalog portable.Catalog, left string, changes []portable.Change, selected []*provision.Generation) []CommandWarning {
	var out []CommandWarning
	for _, held := range restores.held {
		cause, step, unsure := describeHeldUndo(held.by)
		if unsure || step == "" {
			// revert --skip-pending goes past the interrupted restore, which then holds on.
			step = strings.TrimSpace(step + " To go on without this undo, move " + held.by.Record + " to another place. " + recordGone + " Then run the command again.")
		}
		message := fmt.Sprintf("%s of %s %s %s. %s %s",
			strings.Join(held.ids, ", "), catalog[held.module].DisplayName, plural(len(held.ids), "is", "are"), left, cause, step)
		if _, stays := packagesWithout(selected, restores.owners(changes, held.module)); len(stays) > 0 {
			message += fmt.Sprintf(" Until then, Endstate does not remove %s.", strings.Join(stays, ", "))
		}
		out = append(out, CommandWarning{Code: settingHeld, ModuleID: held.module, Message: message})
	}
	return out
}

// owners returns the apps that the preferences of a held module configure. Without a
// module it returns those of every held one.
func (restores *interruptedRestores) owners(changes []portable.Change, module string) map[string]bool {
	owners := map[string]bool{}
	for _, held := range restores.held {
		for _, c := range changes {
			if c.Setting.ModuleID == held.module && (module == "" || module == held.module) {
				owners[c.Setting.AppID] = true
			}
		}
	}
	return owners
}

// hasPackages says that a rollback of the generation can take packages away. One that
// records only preferences or a Home Manager activation has none.
func hasPackages(g *provision.Generation) bool {
	return g.Native != "" || len(g.AddedRefs) > 0 || len(g.AddedPackages) > 0
}

// packagesWithout takes the packages of the owners out of the generations that a rollback
// undoes, so that no uninstaller deletes a file that still waits. stays names them. Two
// apps can name one package, which stays when either is an owner. A package whose app the
// history does not name stays too. The package profile goes back as a whole, so all of its
// generations stay when one of them holds such a package.
func packagesWithout(selected []*provision.Generation, owners map[string]bool) (left []*provision.Generation, stays []string) {
	keeps := func(g *provision.Generation) func(ref string) bool {
		return func(ref string) bool {
			named := false
			for _, other := range selected {
				for _, item := range other.Items {
					if item.Ref == ref && other.Backend == g.Backend {
						if owners[item.ID] {
							return true
						}
						named = true
					}
				}
			}
			return !named
		}
	}
	profileStays := slices.ContainsFunc(selected, func(g *provision.Generation) bool {
		return g.Native != "" && slices.ContainsFunc(g.AddedRefs, keeps(g))
	})
	for _, g := range selected {
		if g.Native != "" && profileStays {
			stays = append(stays, g.AddedRefs...)
			continue
		}
		if keep := keeps(g); g.Native == "" && slices.ContainsFunc(g.AddedRefs, keep) {
			part := *g
			part.AddedRefs, part.AddedPackages = nil, nil
			for _, ref := range g.AddedRefs {
				if keep(ref) {
					stays = append(stays, ref)
				} else {
					part.AddedRefs = append(part.AddedRefs, ref)
				}
			}
			for _, pkg := range g.AddedPackages {
				if !keep(pkg.Ref) {
					part.AddedPackages = append(part.AddedPackages, pkg)
				}
			}
			if g = &part; len(part.AddedRefs) == 0 {
				continue
			}
		}
		left = append(left, g)
	}
	return left, stays
}
