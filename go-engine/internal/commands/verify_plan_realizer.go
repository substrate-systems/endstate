// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// runVerifyRealizer is the verify path for a realizer backend (Nix). It reads
// the current generation once and reports each host package present/missing,
// preserving the per-item event stream. Verify is read-only (verification-first
// invariant); captured configurations use the shared read-only comparison.
func runVerifyRealizer(flags VerifyFlags, mf *manifest.Manifest, r realizer.Realizer, emitter *events.Emitter, brewApps []manifest.App, brewDrv driver.Driver, unsupportedApps ...[]manifest.App) (interface{}, *envelope.Error) {
	driverName := r.Name()
	emitter.EmitPhase("verify")

	unavailable := flags.nixUnavailable
	var cur realizer.Set
	for _, app := range mf.Apps {
		if unavailable || app.Refs[hostOSFn()] == "" || installedByHand(app, hostOSFn()) {
			continue
		}
		var err error
		cur, err = r.Current()
		if realizer.IsSpawnFailure(err) && flags.sideLanes.hasApps() {
			unavailable = true
			break
		}
		if err != nil {
			if rerr, ok := err.(*realizer.Error); ok && isSystemic(rerr.Code) {
				return nil, realizerEnvelopeError(rerr)
			}
			return nil, envelope.NewError(envelope.ErrRealizerUnavailable, "Cannot read the managed package profile.")
		}
		break
	}

	var results []VerifyItem
	for _, app := range mf.Apps {
		ref := app.Refs[hostOSFn()] // strict host ref
		name := realizerItemName(app)
		switch {
		case ref != "" && !installedByHand(app, hostOSFn()):
			item := VerifyItem{Type: "app", ID: app.ID, Ref: ref, Driver: driverName, Name: name}
			if unavailable {
				item.Status, item.Reason, item.Message = "skip", "backend_unavailable", "The package backend is unavailable."
				emitter.EmitPackage(ref, driverName, "skipped", item.Reason, item.Message, name)
			} else if _, present := installedElement(cur, realizer.Installable{ID: app.ID, Ref: ref}); present {
				item.Status = "pass"
				emitter.EmitPackage(ref, driverName, "present", "", "Verified installed", name)
			} else {
				item.Status, item.Reason, item.Message = "fail", "missing", "Missing - not installed"
				emitter.EmitPackage(ref, driverName, "failed", "missing", item.Message, name)
			}
			results = append(results, item)
		case installedByHand(app, hostOSFn()):
			expanded, exists, verifyPathErr := checkVerifyPathWithValidation(app.Manual.VerifyPath, currentValidationMode)
			if verifyPathErr != nil {
				return nil, validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", verifyPathErr)
			}
			item := VerifyItem{Type: "app", ID: app.ID, Driver: "manual", Name: name}
			if exists {
				item.Status, item.Message = "pass", fmt.Sprintf("Verified at %s", expanded)
				emitter.EmitItem(app.ID, "manual", "present", "", item.Message, name)
			} else {
				item.Status, item.Reason, item.Message = "fail", "missing", fmt.Sprintf("Missing at %s", expanded)
				emitter.EmitItem(app.ID, "manual", "failed", "missing", item.Message, name)
			}
			results = append(results, item)
		}
	}

	// Manifest verify entries run through the same verifier dispatcher.
	verifyEntries, notChecked := scopeVerifies(mf.Verify, flags)
	if len(verifyEntries) > 0 {
		verifyResults, verifyErr := runVerifierFn(verifyEntries, currentValidationMode)
		if verifyErr != nil {
			return nil, validationRuntimeIsolationFailure("verify.execution", "verifier", verifyErr)
		}
		for _, vr := range verifyResults {
			item := VerifyItem{Type: vr.Type, Status: "fail", Message: vr.Message}
			if vr.Pass {
				item.Status = "pass"
			}
			results = append(results, item)
		}
	}

	// Home-manager config check: only when the manifest declares a homeManager
	// block AND the realizer implements HomeObserver. Realizers that do
	// not implement the interface (e.g. stubs, non-Nix backends) skip silently.
	if mf.HomeManager != nil {
		if hgr, ok := r.(realizer.HomeObserver); ok {
			item := VerifyItem{Type: "home-manager", ID: "home-manager", Status: "skipped", Reason: string(planner.ReasonRestoreNotEnabled)}
			if flags.NoRestore {
				// Apply activates Home Manager only with restore on, so a setup that
				// left restore off never applied this config.
				emitter.EmitItem(item.ID, "nix", "skipped", item.Reason, "", item.ID)
			} else {
				item = checkHomeManagerGeneration(hgr, emitter)
			}
			results = append(results, item)
		}
	}

	// Brew presence lane — interleaved into THIS verify phase, folded into the
	// single verify summary (one summary per phase). A brew app present via
	// `brew list` passes; missing fails; an advisory version mismatch is surfaced
	// as version_drift (best-effort, like winget). When brewDrv is nil (non-darwin
	// host) each brew app is a visible skip rather than silently dropped.
	brewResults, _, _, _ := verifyBrewLane(brewApps, brewDrv, emitter)
	results = append(results, brewResults...)
	sideResults, _, _, _ := verifySideLanes(flags.sideLanes, emitter)
	results = append(results, sideResults...)
	unsupportedResults := verifyUnsupportedDrivers(firstAppSlice(unsupportedApps), emitter)
	results = append(results, unsupportedResults...)
	results = append(results, notChecked...)

	configManifest := *mf
	configManifest.Apps = append(append([]manifest.App(nil), mf.Apps...), brewApps...)
	configManifest.Apps = append(configManifest.Apps, firstAppSlice(unsupportedApps)...)
	configResults, configErr := verifyCapturedConfigurations(flags, &configManifest, emitter)
	if configErr != nil {
		return nil, configErr
	}
	results = append(results, configResults...)
	summary := summarizeVerifyItems(results)

	return &VerifyResult{
		Manifest: VerifyManifestRef{Path: flags.Manifest, Name: mf.Name, Hash: mf.Hash},
		Summary:  summary,
		Results:  results,
	}, nil
}

// verifyBrewLane checks the presence (and advisory version) of each brew app via
// the brew driver, emitting per-item events into the caller's already-open
// verify phase and returning the verify items + (pass, fail) to fold into the
// single verify summary. A nil drv (non-darwin host) reports each brew app as
// a visible skip rather than silently dropping it.
func verifyBrewLane(brewApps []manifest.App, brewDrv driver.Driver, emitter *events.Emitter) (items []VerifyItem, pass, fail, skipped int) {
	return verifyPackageLane(brewLaneSpec(brewApps, brewDrv), emitter)
}

// verifyPackageLane is verifyBrewLane for any per-package lane.
func verifyPackageLane(spec packageLaneSpec, emitter *events.Emitter) (items []VerifyItem, pass, fail, skipped int) {
	brewApps, brewDrv, laneDriver, refKey := spec.apps, spec.drv, spec.driver, spec.refKey
	if len(brewApps) == 0 {
		return nil, 0, 0, 0
	}
	if brewDrv == nil {
		for _, app := range brewApps {
			ref := app.Refs[refKey]
			name := brewItemName(app, ref)
			item := VerifyItem{Type: "app", ID: app.ID, Ref: ref, Driver: laneDriver, Name: name,
				Status: driver.StatusSkipped, Reason: driver.ReasonFiltered, Message: spec.unavailable}
			emitter.EmitPackage(brewEventID(app.ID, ref), laneDriver, driver.StatusSkipped, driver.ReasonFiltered, item.Message, name)
			items = append(items, item)
			skipped++
		}
		return items, pass, fail, skipped
	}

	refs := make([]string, 0, len(brewApps))
	for _, app := range brewApps {
		if ref := app.Refs[refKey]; ref != "" {
			refs = append(refs, ref)
		}
	}
	batch := brewDetectBatch(brewDrv, refs)

	for _, app := range brewApps {
		ref := app.Refs[refKey]
		res := batch[ref]
		name := brewItemName(app, ref)
		if res.DisplayName != "" {
			name = res.DisplayName
		}
		item := VerifyItem{Type: "app", ID: app.ID, Ref: ref, Name: name}
		switch {
		case res.Installed && app.Version != "" && res.Version != "" &&
			strings.TrimSpace(res.Version) != strings.TrimSpace(app.Version):
			// Advisory version drift — brew's pin is weak, so this is informational
			// (apply never downgrades a present package), but verify surfaces it.
			item.Status = "fail"
			item.Reason = driver.ReasonVersionDrift
			item.Version = strings.TrimSpace(res.Version)
			item.Expected = strings.TrimSpace(app.Version)
			item.Message = fmt.Sprintf("installed %s, want %s (advisory; %s pinning is weak)", res.Version, app.Version, laneDriver)
			emitter.EmitPackage(ref, laneDriver, "failed", driver.ReasonVersionDrift, item.Message, name)
			fail++
		case res.Installed:
			item.Status = "pass"
			item.Version = strings.TrimSpace(res.Version)
			emitter.EmitPackage(ref, laneDriver, "present", "", "Verified installed", name)
			pass++
		default:
			item.Status = "fail"
			item.Reason = driver.ReasonMissing
			item.Message = "Missing - not installed"
			emitter.EmitPackage(ref, laneDriver, "failed", driver.ReasonMissing, item.Message, name)
			fail++
		}
		items = append(items, item)
	}
	return items, pass, fail, skipped
}

// checkHomeManagerGeneration reads the active home-manager generation via hgr
// and compares its identity, activation result, and declared file bytes with
// provisioning history. Legacy records without file evidence remain unverified.
//
// It also emits a streaming item event via emitter. The listGenerationsFn seam
// (shared with capture_realizer.go) is used so tests can inject a fake history.
func checkHomeManagerGeneration(hgr realizer.HomeObserver, emitter interface {
	EmitItem(id, driver, status, reason, message, name string)
}) VerifyItem {
	item := VerifyItem{
		Type: "home-manager",
		ID:   "home-manager",
	}

	active, observeErr := hgr.ObserveHome()
	if observeErr != nil {
		item.Status, item.Reason = "fail", "unreadable"
		item.Message = "Active Home Manager state could not be read"
		emitter.EmitItem("home-manager", "nix", "failed", item.Reason, item.Message, "home-manager")
		return item
	}
	if !active.Present {
		item.Status, item.Reason = "fail", driver.ReasonMissing
		item.Message = "No active home-manager generation — home-manager config was never applied or has been removed"
		emitter.EmitItem("home-manager", "nix", "failed", item.Reason, item.Message, "home-manager")
		return item
	}

	// Find the most-recent provisioning generation that recorded a home-manager
	// config (package-only applies record HomeManager=nil, so skip those).
	// Mirrors recoverHomeManager in capture_realizer.go.
	recorded := 0
	ownershipMatches := false
	activationFailed := false
	var expectations *provision.HomeFileExpectations
	gens, err := listGenerationsFn()
	if err != nil {
		item.Status, item.Reason = "fail", "unreadable"
		item.Message = "Recorded Home Manager state could not be read"
		emitter.EmitItem("home-manager", "nix", "failed", item.Reason, item.Message, "home-manager")
		return item
	}
	_, outputHistory := matchingHomeManagerReference(gens, active.ActivationOutput, 0)
	for _, g := range gens {
		if g != nil && g.HomeManager != nil {
			recorded = g.HomeManager.Generation
			activationFailed = g.HomeManager.ActivationFailed
			expectations = g.HomeManager.FileExpectations
			ownershipMatches = (!outputHistory || hasHomeOutputIdentity(g.HomeManager)) && homeManagerOwnsActive(g.HomeManager, active)
			break
		}
	}

	switch {
	case active.Generation != recorded || !ownershipMatches:
		item.Status = "fail"
		item.Reason = driver.ReasonConfigDrift
		item.Version = strconv.Itoa(active.Generation)
		item.Expected = strconv.Itoa(recorded)
		item.Message = fmt.Sprintf("home-manager generation %d is active, want %d (recorded)", active.Generation, recorded)
		emitter.EmitItem("home-manager", "nix", "failed", driver.ReasonConfigDrift, item.Message, "home-manager")
	case activationFailed:
		item.Status = "fail"
		item.Reason = driver.ReasonConfigDrift
		item.Version = strconv.Itoa(active.Generation)
		item.Message = "The Home Manager profile matches, but its recorded settings activation failed"
		emitter.EmitItem("home-manager", "nix", "failed", driver.ReasonConfigDrift, item.Message, "home-manager")
	default:
		item.Version = strconv.Itoa(active.Generation)
		item.Reason, item.Message = checkHomeFileExpectations(expectations)
		item.Status = "pass"
		eventStatus := "present"
		if item.Reason == "file_expectations_unavailable" {
			item.Status, eventStatus = "skip", "skipped"
		} else if item.Reason != "" {
			item.Status, eventStatus = "fail", "failed"
		}
		emitter.EmitItem("home-manager", "nix", eventStatus, item.Reason, item.Message, "home-manager")
	}

	return item
}

// runPlanRealizer is the plan (read-only preview) path for a realizer backend.
// It computes one whole-set diff and reports it as planner actions.
func runPlanRealizer(flags PlanFlags, mf *manifest.Manifest, r realizer.Realizer, emitter *events.Emitter, brewApps []manifest.App, brewDrv driver.Driver, unsupportedApps ...[]manifest.App) (interface{}, *envelope.Error) {
	if finalizer, ok := r.(realizer.PreparationFinalizer); ok {
		defer finalizer.FinalizePreparation(false)
	}
	driverName := r.Name()
	emitter.EmitPhase("plan")

	var desired []realizer.Installable
	// Entries can share an ID or a reference, so only the two together name a row.
	appByRow := make(map[[2]string]manifest.App, len(mf.Apps))
	name := func(ins realizer.Installable) string { return realizerItemName(appByRow[[2]string{ins.ID, ins.Ref}]) }
	for _, app := range mf.Apps {
		ref := app.Refs[cmp.Or(flags.Target, hostOSFn())]
		if ref == "" {
			continue
		}
		desired = append(desired, realizer.Installable{ID: app.ID, Ref: ref})
		appByRow[[2]string{app.ID, ref}] = app
	}

	var diff realizer.Diff
	var perr error
	if len(desired) != 0 && !flags.nixUnavailable {
		diff, perr = r.Plan(desired)
	}
	var unavailable []realizer.Installable
	if flags.nixUnavailable || realizer.IsSpawnFailure(perr) && flags.sideLanes.hasApps() {
		unavailable = desired
		diff = realizer.Diff{}
	} else if perr != nil {
		if rerr, ok := perr.(*realizer.Error); ok && isSystemic(rerr.Code) {
			return nil, realizerEnvelopeError(rerr)
		}
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to plan the package set.")
	}
	var inventory []arp.Entry
	if flags.Target == "" {
		inventory = readARPInventoryFn()
	}
	var toAdd []realizer.Installable
	for _, ins := range diff.ToAdd {
		if appPresent(false, appByRow[[2]string{ins.ID, ins.Ref}], inventory) {
			diff.Present = append(diff.Present, ins)
			continue
		}
		toAdd = append(toAdd, ins)
	}
	diff.ToAdd = toAdd

	var actions []planner.PlanAction
	toInstall, present := 0, 0
	for _, ins := range diff.Present {
		actions = append(actions, planner.PlanAction{Type: "app", ID: ins.ID, Ref: ins.Ref, Driver: driverName, CurrentStatus: "present", PlannedAction: "none", DisplayName: name(ins)})
		emitter.EmitPackage(ins.Ref, driverName, "present", "", "none", name(ins))
		present++
	}
	for _, ins := range diff.ToAdd {
		actions = append(actions, planner.PlanAction{Type: "app", ID: ins.ID, Ref: ins.Ref, Driver: driverName, CurrentStatus: "missing", PlannedAction: "install", DisplayName: name(ins)})
		emitter.EmitPackage(ins.Ref, driverName, "missing", "", "install", name(ins))
		toInstall++
	}

	// Brew plan lane — interleaved into THIS plan phase, folded into the single
	// plan summary. A present brew app is a no-op (none); a missing one is an
	// install. A nil drv (non-darwin host) reports each brew app as a missing
	// install (visible) rather than silently dropping it.
	brewActions, brewPresent, brewToInstall := planBrewLane(brewApps, brewDrv, emitter)
	actions = append(actions, brewActions...)
	present += brewPresent
	toInstall += brewToInstall
	brewSkipped := len(brewActions) - brewPresent - brewToInstall
	sideActions, sidePresent, sideToInstall, sideSkipped := planSideLanes(flags.sideLanes, emitter)
	actions = append(actions, sideActions...)
	present += sidePresent
	toInstall += sideToInstall
	unsupportedActions := planUnsupportedDrivers(firstAppSlice(unsupportedApps), emitter)
	actions = append(actions, unsupportedActions...)
	for _, item := range unavailable {
		message := "The package backend is unavailable."
		actions = append(actions, planner.PlanAction{Type: "app", ID: item.ID, Ref: item.Ref, Driver: driverName, CurrentStatus: "skipped", PlannedAction: "skip", DisplayName: name(item), Reason: "backend_unavailable", Message: message})
		emitter.EmitPackage(item.Ref, driverName, "skipped", "backend_unavailable", message, name(item))
	}
	skipped := brewSkipped + sideSkipped + len(unsupportedActions) + len(unavailable)
	for _, app := range flags.byHand {
		action, err := manualPlanAction(app, flags.Target == "")
		if err != nil {
			return nil, envelope.NewError(envelope.ErrInternalError, err.Error())
		}
		actions = append(actions, action)
		emitter.EmitItem(app.ID, action.Driver, action.CurrentStatus, action.Reason, action.PlannedAction, action.DisplayName)
		switch action.CurrentStatus {
		case driver.StatusPresent:
			present++
		case driver.StatusSkipped:
			skipped++
		default:
			toInstall++
		}
	}

	total := present + toInstall + skipped
	emitter.EmitPlanSummary(total, present, toInstall, skipped, 0)
	return &PlanResult{
		Manifest: PlanManifestRef{Path: flags.Manifest, Name: mf.Name, Hash: mf.Hash},
		Plan:     planner.PlanSummary{Total: total, ToInstall: toInstall, AlreadyPresent: present, Skipped: skipped},
		Actions:  actions,
	}, nil
}

// planBrewLane reports the planned action (none|install) for each brew app via
// the brew driver's presence detection, emitting per-item events into the
// caller's already-open plan phase and returning the planner actions +
// (present, toInstall) to fold into the single plan summary. A nil drv (non-
// darwin host) reports each brew app as a missing install.
func planBrewLane(brewApps []manifest.App, brewDrv driver.Driver, emitter *events.Emitter) (actions []planner.PlanAction, present, toInstall int) {
	return planPackageLane(brewLaneSpec(brewApps, brewDrv), emitter)
}

// planPackageLane is planBrewLane for any per-package lane.
func planPackageLane(spec packageLaneSpec, emitter *events.Emitter) (actions []planner.PlanAction, present, toInstall int) {
	brewApps, brewDrv, laneDriver, refKey := spec.apps, spec.drv, spec.driver, spec.refKey
	if len(brewApps) == 0 {
		return nil, 0, 0
	}

	// Non-darwin host (brew driver unavailable): every brew app is a visible skip,
	// counted as NEITHER present NOR toInstall — mirroring apply_brew.go planBrew's
	// nil-drv arm so PLAN PREDICTS APPLY (apply skips these with the same wording
	// instead of installing them). Reporting "missing"/"install" here would promise
	// an install that apply never performs.
	if brewDrv == nil {
		for _, app := range brewApps {
			ref := app.Refs[refKey]
			name := brewItemName(app, ref)
			actions = append(actions, planner.PlanAction{Type: "app", ID: app.ID, Ref: ref, Driver: laneDriver,
				CurrentStatus: "skipped", PlannedAction: "skip", DisplayName: name, Reason: "filtered", Message: spec.unavailable})
			emitter.EmitPackage(brewEventID(app.ID, ref), laneDriver, "skipped", "filtered", spec.unavailable, name)
		}
		return actions, 0, 0
	}

	// brewDrv is non-nil here (the nil case returned above).
	refs := make([]string, 0, len(brewApps))
	for _, app := range brewApps {
		if ref := app.Refs[refKey]; ref != "" {
			refs = append(refs, ref)
		}
	}
	detect := brewDetectBatch(brewDrv, refs)

	for _, app := range brewApps {
		ref := app.Refs[refKey]
		res := detect[ref]
		name := brewItemName(app, ref)
		if res.DisplayName != "" {
			name = res.DisplayName
		}
		if res.Installed {
			actions = append(actions, planner.PlanAction{Type: "app", ID: app.ID, Ref: ref, Driver: laneDriver, CurrentStatus: "present", PlannedAction: "none", DisplayName: name})
			emitter.EmitPackage(ref, laneDriver, "present", "", "none", name)
			present++
		} else {
			actions = append(actions, planner.PlanAction{Type: "app", ID: app.ID, Ref: ref, Driver: laneDriver, CurrentStatus: "missing", PlannedAction: "install", DisplayName: name})
			emitter.EmitPackage(brewEventID(app.ID, ref), laneDriver, "missing", "", "install", name)
			toInstall++
		}
	}
	return actions, present, toInstall
}
