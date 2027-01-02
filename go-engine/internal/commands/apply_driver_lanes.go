// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

type packageAppPlan struct {
	route       *routedDriverApp
	action      ApplyAction
	displayName string
	repin       bool
	detectErr   error
}

func packageDriverPreflight(flags ApplyFlags, mf *manifest.Manifest, emitter *events.Emitter) (map[string]driverLaneOverride, []CommandWarning) {
	if !needsChocolatey(mf.Apps) {
		return nil, nil
	}

	var warnings []CommandWarning
	available, bootstrapErr := bootstrapBackendsFn(
		[]bootstrap.Backend{bootstrap.BackendChocolatey},
		!flags.DryRun,
		chocolateyConsent(bootstrapConsent(flags), mf.Apps, &warnings),
		emitter,
	)
	if bootstrapErr != nil {
		message := bootstrapErr.Message
		return map[string]driverLaneOverride{
			"chocolatey": {err: errors.New(bootstrapErr.Message), failed: true},
		}, []CommandWarning{{Code: "optional_driver_unavailable", Message: message, Driver: "chocolatey"}}
	}
	if available[bootstrap.BackendChocolatey] {
		return nil, nil
	}
	return map[string]driverLaneOverride{"chocolatey": {err: errNoChocolatey}}, warnings
}

// chocolateyAnswers asks each package manager which of its apps are installed, and keeps the answers in looks.
// It says whether Chocolatey is one of them and answered. That proves that it works, so a preview need not
// start it only for that, and Winget does not wait meanwhile.
func chocolateyAnswers(apps []manifest.App, standardOnly bool, looks packageLooks) bool {
	if currentValidationMode != nil || !needsChocolatey(apps) {
		return false
	}
	lanes, routed, err := resolvePackageDriverLanes(apps)
	if err != nil {
		return false // the caller resolves them again and reports it
	}
	if standardOnly {
		askStandardSourceOnly(lanes, routed)
	}
	looks.join(lanes)
	detections := detectPackageDriverLanes(lanes)
	return slices.ContainsFunc(lanes, func(lane packageDriverLane) bool {
		answer := detections[lane.key]
		return lane.name == string(bootstrap.BackendChocolatey) && lane.look != nil && answer.err == nil && answer.batchUsed
	})
}

func runApplyDriverLanes(
	flags ApplyFlags,
	mf *manifest.Manifest,
	emitter *events.Emitter,
	runID string,
	configModuleMap map[string]string,
	packageModuleMap map[string][]string,
	restoreScope *restoreModuleScope,
) (interface{}, *envelope.Error) {
	if flags.Prune {
		return nil, envelope.NewError(
			envelope.ErrConvergenceUnsupported,
			"convergence (--prune) is not supported on this backend").
			WithRemediation("Run on a host with the Nix realizer (Linux/macOS) to use --prune.")
	}

	// The event contract locks the first streamed event to the plan phase. Backend
	// preflight may emit a consent request, so establish the phase before probing.
	emitter.EmitPhase("plan")
	looks := flags.looks
	if looks == nil {
		looks = packageLooks{}
	}
	var overrides map[string]driverLaneOverride
	var warnings []CommandWarning
	if !flags.DryRun || !chocolateyAnswers(mf.Apps, flags.leftOut, looks) {
		overrides, warnings = packageDriverPreflight(flags, mf, emitter)
	}
	lanes, routed, routeErr := resolvePackageDriverLanesWithOverrides(mf.Apps, overrides)
	if routeErr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, routeErr.Error())
	}
	if flags.leftOut {
		askStandardSourceOnly(lanes, routed)
	}
	looks.join(lanes)
	warnings = append(warnings, possibleDuplicatePackageWarnings(routed)...)
	warnings = append(warnings, restoreScope.warnings()...)
	routedByIndex := make(map[int]*routedDriverApp, len(routed))
	for _, route := range routed {
		routedByIndex[route.index] = route
	}

	detections := detectPackageDriverLanes(lanes)
	inventory := readARPInventoryFn()
	planEntries := make([]packageAppPlan, 0, len(routed))
	presentCount, toInstallCount, planSkipped, planFailed := 0, 0, 0, 0
	mac := newMacLook()

	for appIndex, app := range mf.Apps {
		route, ok := routedByIndex[appIndex]
		if !ok {
			continue
		}
		entry := packageAppPlan{route: route}
		if route.isManual {
			action, envErr := planManualApp(app, app.DisplayName, flags.DryRun, mac, emitter)
			if envErr != nil {
				return nil, envErr
			}
			entry.action = action
			switch action.Status {
			case driver.StatusPresent:
				presentCount++
			case driver.StatusSkipped:
				planSkipped++
			default:
				toInstallCount++
			}
			planEntries = append(planEntries, entry)
			continue
		}

		entry.action = ApplyAction{
			ID:     app.ID,
			Ref:    stringPtr(route.ref),
			Driver: route.driverName,
			Source: route.source,
			Name:   resolveItemDisplayName("", app, route.ref),
		}
		entry.displayName = entry.action.Name
		if route.err != nil || route.drv == nil {
			entry.action.Status = driver.StatusSkipped
			entry.action.Reason = laneSkipReason(route.err)
			entry.action.Message = route.err.Error()
			if route.failed {
				entry.action.Status = driver.StatusFailed
				entry.action.Reason = driver.ReasonInstallFailed
				planFailed++
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonInstallFailed, entry.action.Message, entry.displayName)
			} else {
				planSkipped++
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusSkipped, entry.action.Reason, entry.action.Message, entry.displayName)
			}
			planEntries = append(planEntries, entry)
			continue
		}

		detection := detections[route.laneKey]
		var installed bool
		var displayName, version string
		if detection.err != nil {
			entry.detectErr = detection.err
		} else if detection.batchUsed {
			if result, ok := detection.results[route.ref]; ok {
				installed, displayName, version, entry.detectErr = result.Installed, result.DisplayName, result.Version, result.Err
			}
		} else if sourceDriver, ok := route.drv.(driver.SourceDriver); ok && route.source != "" {
			installed, displayName, entry.detectErr = sourceDriver.DetectSource(route.ref, route.source)
		} else {
			installed, displayName, entry.detectErr = route.drv.Detect(route.ref)
		}
		if displayName != "" {
			entry.displayName = displayName
			entry.action.Name = displayName
		}
		presence := observeAppPresence(installed, version, app, inventory)
		entry.action.Version = presence.Version

		if entry.detectErr != nil {
			entry.action.Status = driver.StatusFailed
			entry.action.Reason = driver.ReasonInstallFailed
			entry.action.Message = entry.detectErr.Error()
			planFailed++
			emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonInstallFailed, entry.action.Message, entry.displayName)
		} else if presence.Present {
			entry.action.Listed = listedEntry(app, inventory)
			entry.action.Status = driver.StatusPresent
			entry.action.Reason = driver.ReasonAlreadyInstalled
			if flags.Repin && app.Version != "" && presence.Version != "" && presence.Version != strings.TrimSpace(app.Version) {
				entry.repin = true
				entry.action.Reason = driver.ReasonVersionDrift
				entry.action.Message = fmt.Sprintf("Version drift: installed %s, want %s", presence.Version, app.Version)
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusPresent, driver.ReasonVersionDrift, entry.action.Message, entry.displayName)
			} else {
				entry.action.Message = "Already installed"
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusPresent, driver.ReasonAlreadyInstalled, entry.action.Message, entry.displayName)
			}
			presentCount++
		} else {
			entry.action.Status = "to_install"
			entry.action.Reason = driver.ReasonMissing
			entry.action.Message = "Will be installed"
			toInstallCount++
			emitter.EmitPackage(route.ref, route.driverName, "to_install", driver.ReasonMissing, entry.action.Message, entry.displayName)
		}
		planEntries = append(planEntries, entry)
	}

	totalApps := len(planEntries)
	emitter.EmitPlanSummary(totalApps, presentCount, toInstallCount, planSkipped, planFailed)
	finalActions := make([]ApplyAction, len(planEntries))
	for i := range planEntries {
		finalActions[i] = planEntries[i].action
		finalActions[i].WasPresent = planEntries[i].repin
	}
	configSession, configSessionErr := prepareApplyConfigRestore(
		context.Background(),
		flags,
		newDriverLaneConfigRestoreEvidenceSource(lanes),
	)
	if configSessionErr != nil {
		return nil, configSessionErr
	}
	var configFields *ConfigResultFields
	if flags.DryRun {
		var configErr *envelope.Error
		configFields, _, configErr = executePreparedApplyConfigRestore(
			context.Background(), flags, runID, emitter, configSession, nil, finalActions,
		)
		if configErr != nil {
			return &ApplyResult{
				DryRun:   true,
				Manifest: ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
				Summary:  ApplySummary{Total: totalApps, Skipped: presentCount + planSkipped, Failed: planFailed},
				Actions:  finalActions, ConfigModuleMap: configModuleMap, PackageModuleMap: packageModuleMap,
				Warnings: warnings, RestoreModulesAvailable: restoreScope.modules(), ConfigResultFields: configFields,
			}, configErr
		}
	}

	successCount, skippedCount, failedCount := 0, 0, 0
	history := newRunHistory(runID)
	// finish is the only end after the installs, with or without an error: it writes the
	// history of the run, which rollback reads, a last time and says so when it could not.
	finish := func() *ApplyResult {
		summary := ApplySummary{Total: totalApps, Success: successCount, Skipped: skippedCount, Failed: failedCount}
		if flags.DryRun {
			summary = ApplySummary{Total: totalApps, Skipped: presentCount + planSkipped, Failed: planFailed}
		} else if err := writePackageDriverGenerations(history, lanes, finalActions); err != nil {
			warnings = append(warnings, historyNotWritten())
		}
		return &ApplyResult{
			DryRun: flags.DryRun, Manifest: ApplyManifestRef{Path: flags.Manifest, Name: mf.Name}, Summary: summary,
			Actions: finalActions, ConfigModuleMap: configModuleMap, PackageModuleMap: packageModuleMap,
			Warnings: warnings, RestoreModulesAvailable: restoreScope.modules(), ConfigResultFields: configFields,
		}
	}
	recordInstall := func(route *routedDriverApp) {
		_ = writeProvisioningGeneration(history, route.driverName, finalActions, nil, "", true, nil)
	}
	mutated := false
	if !flags.DryRun {
		if ended := flags.openApply(emitter); ended != nil {
			return nil, ended
		}
		announceInstalls(planEntries)
		for i, entry := range planEntries {
			route := entry.route
			if route.isManual {
				if entry.action.Status == driver.StatusPresent {
					successCount++
				} else {
					finalActions[i].Status = driver.StatusSkipped
					finalActions[i].Reason = "manual_required"
					emitter.EmitItem(entry.route.app.ID, "manual", driver.StatusSkipped, "manual_required", finalActions[i].Message, entry.route.app.DisplayName)
					skippedCount++
				}
				continue
			}
			if entry.action.Status == driver.StatusSkipped {
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusSkipped, entry.action.Reason, entry.action.Message, entry.displayName)
				skippedCount++
				continue
			}
			if entry.action.Status == driver.StatusFailed {
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, entry.action.Reason, entry.action.Message, entry.displayName)
				failedCount++
				continue
			}

			if entry.repin {
				vi, ok := route.drv.(driver.VersionedInstaller)
				if !flags.Confirm || !ok {
					skippedCount++
					continue
				}
				emitter.EmitPackage(route.ref, route.driverName, "installing", "", fmt.Sprintf("Re-pinning %s to %s", route.ref, route.app.Version), entry.displayName)
				mutated = true
				var result *driver.InstallResult
				var err error
				if sourceVI, sourceOK := route.drv.(driver.SourceVersionedInstaller); sourceOK && route.source != "" {
					result, err = sourceVI.ReinstallVersionSource(route.ref, route.app.Version, route.source)
				} else {
					result, err = vi.ReinstallVersion(route.ref, route.app.Version)
				}
				if err != nil {
					finalActions[i].Status, finalActions[i].Reason, finalActions[i].Message = driver.StatusFailed, driver.ReasonInstallFailed, err.Error()
					emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonInstallFailed, err.Error(), entry.displayName)
					failedCount++
					continue
				}
				finalActions[i].Status = result.Status
				finalActions[i].Reason = result.Reason
				finalActions[i].Message = result.Message
				finalActions[i].RebootRequired = result.RebootRequired
				if result.Status == driver.StatusInstalled {
					finalActions[i].Reason = ""
					finalActions[i].Version = route.app.Version
					recordInstall(route)
					emitter.EmitItemWithReboot(route.ref, route.driverName, driver.StatusInstalled, "", result.Message, entry.displayName, result.RebootRequired)
					successCount++
				} else {
					emitter.EmitItemWithReboot(route.ref, route.driverName, result.Status, result.Reason, result.Message, entry.displayName, result.RebootRequired)
					failedCount++
				}
				continue
			}

			if entry.action.Status != "to_install" {
				skippedCount++
				continue
			}
			emitter.EmitPackage(route.ref, route.driverName, "installing", "", fmt.Sprintf("Installing %s", route.ref), entry.displayName)
			mutated = true
			pinned := route.app.Version != ""
			var result *driver.InstallResult
			var installErr error
			if sourceVI, ok := route.drv.(driver.SourceVersionedInstaller); ok && pinned && route.source != "" {
				result, installErr = sourceVI.InstallVersionSource(route.ref, route.app.Version, route.source)
			} else if vi, ok := route.drv.(driver.VersionedInstaller); ok && pinned {
				result, installErr = vi.InstallVersion(route.ref, route.app.Version)
			} else if sourceDriver, ok := route.drv.(driver.SourceDriver); ok && route.source != "" {
				result, installErr = sourceDriver.InstallSource(route.ref, route.source)
			} else {
				result, installErr = route.drv.Install(route.ref)
			}
			if installErr != nil {
				finalActions[i].Status, finalActions[i].Reason, finalActions[i].Message = driver.StatusFailed, driver.ReasonInstallFailed, installErr.Error()
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonInstallFailed, installErr.Error(), entry.displayName)
				failedCount++
				continue
			}
			finalActions[i].Status = result.Status
			finalActions[i].Reason = result.Reason
			finalActions[i].Message = result.Message
			finalActions[i].RebootRequired = result.RebootRequired
			finalActions[i].tap = result.Tap
			switch result.Status {
			case driver.StatusInstalled:
				finalActions[i].Reason = ""
				if pinned {
					finalActions[i].Version = route.app.Version
				}
				recordInstall(route)
				emitter.EmitItemWithReboot(route.ref, route.driverName, driver.StatusInstalled, "", result.Message, entry.displayName, result.RebootRequired)
				successCount++
			case driver.StatusPresent:
				emitter.EmitItemWithReboot(route.ref, route.driverName, driver.StatusPresent, result.Reason, result.Message, entry.displayName, result.RebootRequired)
				skippedCount++
			default:
				emitter.EmitItemWithReboot(route.ref, route.driverName, result.Status, result.Reason, result.Message, entry.displayName, result.RebootRequired)
				failedCount++
			}
		}

		emitter.EmitSummary("apply", successCount+skippedCount+failedCount, successCount, skippedCount, failedCount)

		if flags.Repin && !flags.Confirm {
			return finish(), envelope.NewError(
				envelope.ErrInternalError,
				"version convergence (--repin) requires --confirm (it reinstalls drifted packages)").
				WithRemediation("Re-run with --repin --confirm, or use --repin --dry-run to preview.")
		}

		looks.forget() // the installs changed what is installed
		var configErr *envelope.Error
		configFields, _, configErr = executePreparedApplyConfigRestore(
			context.Background(), flags, runID, emitter, configSession, nil, finalActions,
		)
		if configErr != nil {
			return finish(), configErr
		}

		emitter.EmitPhase("verify")
		// A real install may have created or updated an ARP row. Re-read it
		// before post-apply verification rather than using pre-mutation state.
		if mutated {
			inventory = readARPInventoryFn()
		}
		looks.forget() // a check looks for itself
		verifyDetections := detectPackageDriverLanes(lanes)
		verifyPass, verifyFail, verifySkip := 0, 0, 0
		mac := newMacLook()
		for i, entry := range planEntries {
			route := entry.route
			if route.isManual {
				expanded, exists, _, verifyPathErr := lookForManualApp(route.app, false, mac)
				if verifyPathErr != nil {
					return finish(), validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", verifyPathErr)
				}
				if exists {
					emitter.EmitItem(route.app.ID, "manual", driver.StatusPresent, "", fmt.Sprintf("Verified at %s", expanded), route.app.DisplayName)
					verifyPass++
				} else {
					emitter.EmitItem(route.app.ID, "manual", driver.StatusFailed, driver.ReasonMissing, fmt.Sprintf("Missing at %s", expanded), route.app.DisplayName)
					verifyFail++
				}
				continue
			}
			if route.err != nil || route.drv == nil {
				if route.failed {
					emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonInstallFailed, route.err.Error(), entry.displayName)
					verifyFail++
				} else {
					emitter.EmitPackage(route.ref, route.driverName, driver.StatusSkipped, laneSkipReason(route.err), route.err.Error(), entry.displayName)
					verifySkip++
				}
				continue
			}

			detection := verifyDetections[route.laneKey]
			var detected bool
			var verifyName, verifyVersion string
			var detectErr error
			if detection.err != nil {
				detectErr = detection.err
			} else if detection.batchUsed {
				if result, ok := detection.results[route.ref]; ok {
					detected, verifyName, verifyVersion, detectErr = result.Installed, result.DisplayName, result.Version, result.Err
				}
			} else if sourceDriver, ok := route.drv.(driver.SourceDriver); ok && route.source != "" {
				detected, verifyName, detectErr = sourceDriver.DetectSource(route.ref, route.source)
			} else {
				detected, verifyName, detectErr = route.drv.Detect(route.ref)
			}
			if detectErr != nil {
				emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonInstallFailed, detectErr.Error(), entry.displayName)
				finalActions[i].notChecked(detectErr)
				verifyFail++
			} else {
				presence := observeAppPresence(detected, verifyVersion, route.app, inventory)
				if got, want := presence.Version, strings.TrimSpace(route.app.Version); presence.Present && want != "" && got != "" && got != want {
					message := fmt.Sprintf("installed %s, want %s", got, want)
					emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonVersionDrift, message, resolveItemDisplayName(verifyName, route.app, route.ref))
					if verifyName != "" {
						finalActions[i].Name = verifyName
					}
					finalActions[i].Version = got
					finalActions[i].Reason = driver.ReasonVersionDrift
					finalActions[i].Message = message
					verifyFail++
				} else if presence.Present {
					emitter.EmitPackage(route.ref, route.driverName, driver.StatusPresent, "", "Verified installed", resolveItemDisplayName(verifyName, route.app, route.ref))
					if verifyName != "" {
						finalActions[i].Name = verifyName
					}
					if presence.Version != "" {
						finalActions[i].Version = presence.Version
					}
					verifyPass++
				} else {
					emitter.EmitPackage(route.ref, route.driverName, driver.StatusFailed, driver.ReasonMissing, "Missing after apply", entry.displayName)
					finalActions[i].notFound()
					verifyFail++
				}
			}
		}
		emitter.EmitSummary("verify", verifyPass+verifyFail+verifySkip, verifyPass, verifySkip, verifyFail)
	}
	return finish(), nil
}

// announceInstalls tells each driver that asks the person for rights what this run installs with it. An
// app with a version of its own needs a command of its own.
func announceInstalls(entries []packageAppPlan) {
	refs := map[driver.GroupChanger][]string{}
	for _, entry := range entries {
		if group, ok := entry.route.drv.(driver.GroupChanger); ok && entry.action.Status == "to_install" && entry.route.app.Version == "" {
			refs[group] = append(refs[group], entry.route.ref)
		}
	}
	for group, names := range refs {
		group.Together(names)
	}
}

func writePackageDriverGenerations(history *runHistory, lanes []packageDriverLane, actions []ApplyAction) error {
	var failed error
	written := map[string]bool{}
	for _, lane := range lanes {
		if written[lane.name] {
			continue
		}
		written[lane.name] = true
		laneActions := make([]ApplyAction, 0, len(lane.apps))
		partial := false
		for _, action := range actions {
			if action.Driver != lane.name {
				continue
			}
			laneActions = append(laneActions, action)
			partial = partial || action.Status == driver.StatusFailed || action.Reason == driver.ReasonVersionDrift
		}
		if err := writeProvisioningGeneration(history, lane.name, laneActions, nil, "", partial, nil); err != nil {
			failed = err
		}
	}
	return failed
}
