// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// PlanFlags holds the parsed CLI flags for the plan command.
type PlanFlags struct {
	Choices string
	// Manifest is the path to the .jsonc manifest file.
	Manifest string
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// sideLanes carries the Linux Flatpak lane and host-provided apps.
	sideLanes sideLanes
	// nixUnavailable is set when the pre-step found no working Nix.
	nixUnavailable bool
}

// PlanResult is the data payload for the plan command JSON envelope.
// Shape matches docs/contracts/cli-json-contract.md section "Command: plan".
type PlanResult struct {
	Settings []portable.Result    `json:"settings,omitempty"`
	Manifest PlanManifestRef      `json:"manifest"`
	Plan     planner.PlanSummary  `json:"plan"`
	Actions  []planner.PlanAction `json:"actions"`
	// RestoreEntries lists what a restore of this manifest can write.
	RestoreEntries []RestoreEntryRow `json:"restoreEntries,omitempty"`
	// NetworkPaths lists the paths on a network share that a verify of this manifest
	// checks and a plan does not.
	NetworkPaths []string         `json:"networkPaths,omitempty"`
	Warnings     []CommandWarning `json:"warnings,omitempty"`
}

// PlanManifestRef identifies the manifest used for the plan.
type PlanManifestRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RunPlan executes the plan command with the provided flags.
//
// The plan command detects each app in the manifest against the current system
// state and reports what actions would be taken by apply, without making any
// changes. This is equivalent to a read-only dry-run.
func RunPlan(flags PlanFlags) (result interface{}, envErr *envelope.Error) {
	runID := buildRunID("plan")
	emitter := events.NewEmitter(runID, flags.Events == "jsonl")

	// --- 1. Load manifest ---
	mf, envelopeErr := loadManifest(flags.Manifest)
	if envelopeErr != nil {
		return nil, envelopeErr
	}
	if validationErr := preflightValidationManifest(mf); validationErr != nil {
		return nil, validationErr
	}
	defer func() { describePackages(result, mf.Apps) }()
	if mf.DroppedConfig {
		defer func() { appendCommandWarnings(result, projectHostConfig(mf, nil)) }()
	}
	defer func() {
		if p, ok := result.(*PlanResult); ok && p != nil {
			p.NetworkPaths = verifySharePaths(mf.Verify)
			appendCommandWarnings(p, verifyShareWarning(p.NetworkPaths))
		}
	}()
	var catalog map[string]*modules.Module
	defer func() {
		if p, ok := result.(*PlanResult); ok && p != nil && len(mf.Restore)+len(mf.ConfigCaptures) > 0 {
			p.RestoreEntries = restoreEntryRows(mf, flags.Manifest, hostCatalog(catalog, resolveRepoRootFn()))
		} else if ok && p != nil { // the homeManager configuration needs no catalogue
			p.RestoreEntries = restoreEntryRows(mf, flags.Manifest, nil)
		}
	}()
	defer func() { // after the preferences below are in the result
		p, ok := result.(*PlanResult)
		if !ok {
			return
		}
		actions := make([]ApplyAction, 0, len(p.Actions))
		for _, a := range p.Actions {
			status := a.CurrentStatus
			if a.PlannedAction == "install" {
				status = "to_install"
			}
			actions = append(actions, ApplyAction{ID: a.ID, Driver: a.Driver, Status: status})
		}
		p.Warnings = append(p.Warnings, flags.sideLanes.copyWarnings(actions, wrotePreferences(catalog, p.Settings, nil), true)...)
	}()
	if flags.Choices != "" || needsHostResolution(mf, placementGOOS(), true) || len(mf.Settings) > 0 {
		catalog = hostCatalog(nil, resolveRepoRootFn())
		placement, choiceErr := placeOnHost(mf, catalog, true, flags.Choices, true)
		if choiceErr != nil {
			return nil, choiceErr
		}
		placement.emit(emitter, "plan")
		defer func() {
			placement.decorate(result)
			if p, ok := result.(*PlanResult); ok {
				available := settingPackages{}
				for _, a := range p.Actions {
					if a.Type == "app" && (a.CurrentStatus == "present" || a.PlannedAction == "install") {
						available.add(a.ID, a.Driver, a.Copy, "")
					}
				}
				running := runningApps{}
				for _, obs := range available.inspect(mf, catalog, "") {
					r := obs.Result
					if obs.Change != nil {
						running.closed(catalog, &r)
					}
					p.Settings = append(p.Settings, r)
				}
				p.Warnings = append(p.Warnings, available.writeWarnings(catalog, running, p.Settings, "apply")...)
			}
		}()
	}

	// --- 2a. Realizer path (whole-set, e.g. Nix on linux/darwin) ---
	// On Windows newRealizerFn returns ErrNoRealizer and control falls through to
	// the winget driver plan below, byte-identical to prior behavior.
	if rz, rerr := newRealizerFn(); rerr == nil {
		side, laneApps, warnings := resolveLinuxSideLanes(mf.Apps, nil, catalog)
		flags.sideLanes = side
		brewApps, unsupportedApps, restApps := partitionRealizerLanes(laneApps)
		brewDrv := resolveReadOnlyBrewDriver(len(brewApps) > 0, emitter)
		unavailable, setupWarnings := readOnlyNixUnavailable(restApps, emitter)
		flags.nixUnavailable = unavailable
		warnings = append(warnings, setupWarnings...)
		rzMf := *mf
		rzMf.Apps = restApps
		result, runErr := runPlanRealizer(flags, &rzMf, rz, emitter, brewApps, brewDrv, unsupportedApps)
		appendCommandWarnings(result, warnings)
		return result, runErr
	}

	// --- 2. Resolve authoritative per-package driver lanes and compute plan ---
	emitter.EmitPhase("plan")

	p, warnings, planErr := computeDriverLanePlanWithInventory(mf, packageDriverReadOnlyOverrides(mf, emitter), readARPInventoryFn())
	if planErr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, planErr.Error())
	}

	// --- 3. Emit item events ---
	for _, action := range p.Actions {
		reason := ""
		if action.CurrentStatus == driver.StatusSkipped {
			reason = driver.ReasonFiltered
			if action.Reason != "" {
				reason = action.Reason
			}
		}
		emitter.EmitPackage(action.Ref, action.Driver, action.CurrentStatus, reason, action.PlannedAction, action.DisplayName)
	}

	// --- 4. Summary event ---
	emitter.EmitPlanSummary(p.Summary.Total, p.Summary.AlreadyPresent, p.Summary.ToInstall, p.Summary.Skipped, 0)

	return &PlanResult{
		Manifest: PlanManifestRef{Path: flags.Manifest, Name: mf.Name},
		Plan:     p.Summary,
		Actions:  p.Actions,
		Warnings: warnings,
	}, nil
}
