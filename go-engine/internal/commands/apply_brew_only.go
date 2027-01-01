// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"fmt"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// configStageApplies reports explicit or captured Home Manager work that can
// require Nix. Restore consent still selects the settings stage.
func configStageApplies(flags ApplyFlags, mf *manifest.Manifest) bool {
	return flags.EnableRestore && (mf.HomeManager != nil || flags.configRestoreRuntime.hasHomeManagerSources())
}

// runApplyBrewOnly is the apply path taken when the Nix realizer lane is NOT
// available — either not needed (no realizer-lane apps and no config stage) or
// needed but unavailable (the user declined the Nix bootstrap, or it failed). It
// runs the brew lane standalone and surfaces any realizer-lane apps as visible
// skips, so a declined Nix with a consented brew still installs the brew apps and
// the run never aborts with a half-done apply.
//
// It is deliberately separate from runApplyRealizer (which REQUIRES a working
// realizer): the present-Nix path stays byte-identical, and this path is purely
// additive. Manual apps (backend-independent verifyPath checks) are still
// evaluated; only true Nix-ref apps are skipped as backend-unavailable. The
// home-manager config stage cannot run without the realizer and is therefore
// skipped here.
func runApplyBrewOnly(flags ApplyFlags, mf *manifest.Manifest, restApps, brewApps []manifest.App, brewDrv driver.Driver, emitter *events.Emitter, runID string, configModuleMap map[string]string, packageModuleMap map[string][]string, restoreScope *restoreModuleScope, unsupportedApps ...[]manifest.App) (interface{}, *envelope.Error) {
	brew := newBrewLane(brewDrv, emitter, brewApps, flags.sideLanes)

	// --- Phase 1: Plan ---
	emitter.EmitPhase("plan")

	type restEntry struct {
		app      manifest.App
		isManual bool
		name     string
		ref      string
	}
	var entries []restEntry
	for _, app := range restApps {
		ref := app.Refs[hostOSFn()]
		name := realizerItemName(app)
		switch {
		case installedByHand(app, hostOSFn()):
			entries = append(entries, restEntry{app: app, isManual: true, name: name})
		case ref != "":
			entries = append(entries, restEntry{app: app, name: name, ref: ref})
		default:
			// No host ref and not a manual app: nothing to do (matches realizer path).
		}
	}

	actions := make([]ApplyAction, 0, len(entries))
	presentCount, skippedRealizer, uncheckedCount := 0, 0, 0
	mac := newMacLook()
	for _, e := range entries {
		if e.isManual {
			a, envErr := planManualApp(e.app, e.name, flags.DryRun, mac, emitter)
			if envErr != nil {
				return nil, envErr
			}
			a.Manual = e.app.Manual
			switch a.Status {
			case driver.StatusPresent:
				presentCount++
			case driver.StatusSkipped:
				uncheckedCount++
			}
			actions = append(actions, a)
			continue
		}
		// Nix-ref app, but the realizer backend is unavailable → visible skip.
		msg := "The package backend is unavailable."
		a := ApplyAction{ID: e.app.ID, Ref: stringPtr(e.ref), Driver: "nix", Name: e.name,
			Status: "skipped", Reason: "backend_unavailable", Message: msg}
		emitter.EmitPackage(e.ref, "nix", "skipped", "backend_unavailable", msg, e.name)
		actions = append(actions, a)
		skippedRealizer++
	}

	brewPresent, brewToInstall := brew.plan()
	brewPlanSkipped := len(brew.laneActions()) - brewPresent - brewToInstall
	unsupportedActions := planUnsupportedDriverApply(firstAppSlice(unsupportedApps), emitter)
	totalApps := len(actions) + len(brew.laneActions()) + len(unsupportedActions)
	emitter.EmitPlanSummary(totalApps, presentCount+brewPresent, brewToInstall, uncheckedCount+skippedRealizer+brewPlanSkipped+len(unsupportedActions), 0)
	evidence := newBrewOnlyConfigRestoreEvidenceSource(
		brewDrv, flags.configRestoreBrewErr, restApps, brewApps, firstAppSlice(unsupportedApps),
	)
	configSession, configSessionErr := prepareApplyConfigRestore(context.Background(), flags, evidence)
	if configSessionErr != nil {
		return nil, configSessionErr
	}
	var configFields *ConfigResultFields

	if flags.DryRun {
		var configErr *envelope.Error
		configFields, _, configErr = executePreparedApplyConfigRestore(
			context.Background(), flags, runID, emitter, configSession, nil, slices.Concat(actions, brew.laneActions()),
		)
		dryActions := append(append([]ApplyAction{}, actions...), brew.laneActions()...)
		dryActions = append(dryActions, unsupportedActions...)
		result := &ApplyResult{
			DryRun:                  true,
			Manifest:                ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
			Summary:                 ApplySummary{Total: totalApps, Skipped: uncheckedCount + skippedRealizer + presentCount + brewPresent + brewPlanSkipped + len(unsupportedActions)},
			Actions:                 dryActions,
			ConfigModuleMap:         configModuleMap,
			PackageModuleMap:        packageModuleMap,
			RestoreModulesAvailable: restoreScope.modules(),
			ConfigResultFields:      configFields,
		}
		return result, configErr
	}

	// --- Phase 2: Apply ---
	if ended := flags.openApply(emitter); ended != nil {
		return nil, ended
	}
	successCount, skippedCount, failedCount := 0, 0, 0

	// Manual apps: present → success; otherwise skipped (manual_required).
	for i, e := range entries { // actions has one row for each entry, in this order
		if !e.isManual {
			continue
		}
		if actions[i].Status == "present" {
			successCount++
		} else {
			actions[i].Status = "skipped"
			actions[i].Reason = "manual_required"
			emitter.EmitItem(e.app.ID, "manual", "skipped", "manual_required", actions[i].Message, e.name)
			skippedCount++
		}
	}
	// Skipped Nix-ref apps stay skipped through apply.
	skippedCount += skippedRealizer + len(unsupportedActions)

	history := newRunHistory(runID)
	brewInstalled, brewSkipped, brewFailed := brew.apply(history)
	successCount += brewInstalled
	skippedCount += brewSkipped
	failedCount += brewFailed
	emitter.EmitSummary("apply", successCount+skippedCount+failedCount, successCount, skippedCount, failedCount)
	var configErr *envelope.Error
	configFields, _, configErr = executePreparedApplyConfigRestore(
		context.Background(), flags, runID, emitter, configSession, nil, slices.Concat(actions, brew.laneActions()),
	)
	// finish is the only end after the installs. It records only the lanes that ran, and no
	// history at all when nothing was installed.
	finish := func(err *envelope.Error) (interface{}, *envelope.Error) {
		if writeErr := brew.writeGeneration(history); writeErr != nil {
			err = provenanceWriteError(writeErr)
		}
		return &ApplyResult{
			DryRun: false, Manifest: ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
			Summary:         ApplySummary{Total: totalApps, Success: successCount, Skipped: skippedCount, Failed: failedCount},
			Actions:         slices.Concat(actions, brew.laneActions(), unsupportedActions),
			ConfigModuleMap: configModuleMap, PackageModuleMap: packageModuleMap, RestoreModulesAvailable: restoreScope.modules(),
			ConfigResultFields: configFields,
		}, err
	}
	if configErr != nil {
		return finish(configErr)
	}

	// --- Phase 3: Verify ---
	emitter.EmitPhase("verify")
	verifyPass, verifyFail := 0, 0
	mac = newMacLook()
	for _, e := range entries {
		if !e.isManual {
			continue
		}
		expanded, exists, _, verifyPathErr := lookForManualApp(e.app, false, mac)
		if verifyPathErr != nil {
			return finish(validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", verifyPathErr))
		}
		if exists {
			emitter.EmitItem(e.app.ID, "manual", "present", "", fmt.Sprintf("Verified at %s", expanded), e.name)
			verifyPass++
		} else {
			emitter.EmitItem(e.app.ID, "manual", "failed", "missing", fmt.Sprintf("Missing at %s", expanded), e.name)
			verifyFail++
		}
	}
	brewPass, brewVerifyFail, brewVerifySkip := brew.verify()
	verifyPass += brewPass
	verifyFail += brewVerifyFail
	verifyUnsupportedDrivers(firstAppSlice(unsupportedApps), emitter)
	verifySkipped := brewVerifySkip + len(unsupportedActions)
	emitter.EmitSummary("verify", verifyPass+verifyFail+verifySkipped, verifyPass, verifySkipped, verifyFail)

	return finish(nil)
}
