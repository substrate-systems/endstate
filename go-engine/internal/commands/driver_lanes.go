// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// newNamedDriverFn is the command-layer seam for authoritative explicit
// package-driver selection. The default lane keeps using newDriverFn so the
// mature single-driver test and production paths retain their existing seam.
var newNamedDriverFn func(string) (driver.Driver, error) = func(name string) (driver.Driver, error) {
	return selectDriver(hostOSFn(), name)
}

type routedDriverApp struct {
	index      int
	app        manifest.App
	ref        string
	driverName string
	source     string
	laneKey    string
	drv        driver.Driver
	err        error
	failed     bool
	isManual   bool
}

type packageDriverLane struct {
	name   string
	source string
	key    string
	drv    driver.Driver
	err    error
	failed bool
	apps   []*routedDriverApp
	look   *packageLook // nil asks every time
}

type driverLaneDetection struct {
	results   map[string]driver.DetectResult
	err       error
	batchUsed bool
}

// detectPackageDriverLanes asks the lanes which of their apps are installed. Different package managers
// answer side by side. The lanes of one are asked in turn: Winget fails when two of its calls use its data.
func detectPackageDriverLanes(lanes []packageDriverLane) map[string]driverLaneDetection {
	answers := make([]driverLaneDetection, len(lanes))
	byManager := map[string][]int{}
	for i, lane := range lanes {
		name := lane.name
		if currentValidationMode != nil {
			name = "" // it writes down each call, in the order of the calls
		}
		byManager[name] = append(byManager[name], i)
	}
	var managers sync.WaitGroup
	for _, turn := range byManager {
		managers.Go(func() {
			for _, i := range turn {
				answers[i] = lanes[i].detect()
			}
		})
	}
	managers.Wait()
	detections := make(map[string]driverLaneDetection, len(lanes))
	for i, lane := range lanes {
		detections[lane.key] = answers[i]
	}
	return detections
}

func (lane packageDriverLane) detect() driverLaneDetection {
	if lane.err != nil || lane.drv == nil {
		return driverLaneDetection{err: lane.err}
	}
	refs := make([]string, 0, len(lane.apps))
	for _, route := range lane.apps {
		refs = append(refs, route.ref)
	}
	results, batchUsed, err := lane.look.detectBatch(lane.drv, lane.source, refs)
	return driverLaneDetection{results: results, err: err, batchUsed: batchUsed}
}

// resolvePackageDriverLanes resolves each package app exactly once and groups
// it by authoritative driver in first-manifest-appearance order. Omitted
// drivers share the platform default lane; explicit names never fall back.
type driverLaneOverride struct {
	drv    driver.Driver
	err    error
	failed bool
}

func resolvePackageDriverLanes(apps []manifest.App) ([]packageDriverLane, []*routedDriverApp, error) {
	return resolvePackageDriverLanesWithOverrides(apps, nil)
}

func resolvePackageDriverLanesWithOverrides(apps []manifest.App, overrides map[string]driverLaneOverride) ([]packageDriverLane, []*routedDriverApp, error) {
	lanes := make([]packageDriverLane, 0)
	byKey := make(map[string]int)
	resolvedDrivers := make(map[string]driver.Driver)
	routed := make([]*routedDriverApp, 0, len(apps))
	var defaultDriver driver.Driver
	var defaultErr error
	defaultResolved := false

	addLane := func(name, source, copies string, drv driver.Driver, err error, failed bool) int {
		key := name + "\x00" + source + copies
		if i, ok := byKey[key]; ok {
			return i
		}
		byKey[key] = len(lanes)
		lanes = append(lanes, packageDriverLane{name: name, source: source, key: key, drv: drv, err: err, failed: failed})
		return len(lanes) - 1
	}

	for i, app := range apps {
		ref := resolveAppRef(app)
		isManual := installedByHand(app, placementGOOS())
		if ref == "" && !isManual {
			continue
		}
		if isManual {
			routed = append(routed, &routedDriverApp{index: i, app: app, isManual: true, driverName: "manual"})
			continue
		}

		requested := strings.ToLower(strings.TrimSpace(app.Driver))
		var drv driver.Driver
		var err error
		failed := false
		name, copies := requested, ""
		if app.Installed && fromChocolatey(app) {
			drv, copies = absentDriver(requested), "\x00here"
		} else if requested == "" {
			if !defaultResolved {
				defaultDriver, defaultErr = newDriverFn()
				defaultResolved = true
			}
			drv, err = defaultDriver, defaultErr
			if err != nil {
				// Preserve the legacy default-lane behavior: inability to construct
				// the host default is a command-level infrastructure error.
				return nil, nil, err
			}
			name = strings.ToLower(strings.TrimSpace(drv.Name()))
		} else if override, ok := overrides[requested]; ok {
			drv, err, failed = override.drv, override.err, override.failed
		} else if existing, ok := resolvedDrivers[requested]; ok {
			drv = existing
		} else {
			drv, err = newNamedDriverFn(requested)
			if drv != nil {
				resolvedDrivers[requested] = drv
			}
		}

		if drv != nil {
			name = strings.ToLower(strings.TrimSpace(drv.Name()))
		}
		source := ""
		if name == "winget" {
			source = packagesource.ResolveWinget(ref, app.Source)
		}
		laneIndex := addLane(name, source, copies, drv, err, failed)
		if lanes[laneIndex].drv == nil && drv != nil {
			lanes[laneIndex].drv = drv
		}
		route := &routedDriverApp{
			index:      i,
			app:        app,
			ref:        ref,
			driverName: name,
			source:     source,
			laneKey:    lanes[laneIndex].key,
			drv:        lanes[laneIndex].drv,
			err:        lanes[laneIndex].err,
			failed:     lanes[laneIndex].failed,
		}
		lanes[laneIndex].apps = append(lanes[laneIndex].apps, route)
		routed = append(routed, route)
	}
	return lanes, routed, nil
}

func computeDriverLanePlan(mf *manifest.Manifest) (*planner.Plan, []CommandWarning, error) {
	return computeDriverLanePlanWithInventory(mf, nil, readARPInventoryFn())
}

func computeDriverLanePlanWithOverrides(mf *manifest.Manifest, overrides map[string]driverLaneOverride) (*planner.Plan, []CommandWarning, error) {
	return computeDriverLanePlanWithInventory(mf, overrides, readARPInventoryFn())
}

func computeDriverLanePlanWithInventory(mf *manifest.Manifest, overrides map[string]driverLaneOverride, inventory []arp.Entry) (*planner.Plan, []CommandWarning, error) {
	return driverLanePlan(mf, overrides, inventory, true, false)
}

// driverLanePlan looks for a manual app on this computer only with look, and asks no
// source but the standard one with standardOnly.
func driverLanePlan(mf *manifest.Manifest, overrides map[string]driverLaneOverride, inventory []arp.Entry, look, standardOnly bool) (*planner.Plan, []CommandWarning, error) {
	lanes, routed, err := resolvePackageDriverLanesWithOverrides(mf.Apps, overrides)
	if err != nil {
		return nil, nil, err
	}
	if standardOnly {
		askStandardSourceOnly(lanes, routed)
	}
	warnings := possibleDuplicatePackageWarnings(routed)
	actionsByIndex := make(map[int]planner.PlanAction, len(routed))

	for _, lane := range lanes {
		if lane.err != nil || lane.drv == nil {
			for _, route := range lane.apps {
				actionsByIndex[route.index] = planner.PlanAction{
					Type:          "app",
					ID:            route.app.ID,
					Ref:           route.ref,
					Driver:        route.driverName,
					Source:        route.source,
					CurrentStatus: driver.StatusSkipped,
					PlannedAction: "skip",
					DisplayName:   resolveItemDisplayName("", route.app, route.ref),
					Reason:        laneSkipReason(lane.err),
					Message:       lane.err.Error(),
				}
			}
			continue
		}

		laneManifest := *mf
		laneManifest.Apps = make([]manifest.App, 0, len(lane.apps))
		for _, route := range lane.apps {
			laneManifest.Apps = append(laneManifest.Apps, route.app)
		}
		lanePlan, planErr := planner.ComputePlanForHost(&laneManifest, lane.drv, hostOSFn())
		if planErr != nil {
			return nil, nil, planErr
		}
		for i, action := range lanePlan.Actions {
			if action.CurrentStatus == "missing" && appPresent(false, lane.apps[i].app, inventory) {
				action.CurrentStatus = "present"
				action.PlannedAction = "none"
			}
			actionsByIndex[lane.apps[i].index] = action
		}
	}

	mac := newMacLook()
	for _, route := range routed {
		if !route.isManual {
			continue
		}
		action, manualErr := manualPlanAction(route.app, look, mac)
		if manualErr != nil {
			return nil, nil, manualErr
		}
		actionsByIndex[route.index] = action
	}

	plan := &planner.Plan{}
	for i := range mf.Apps {
		action, ok := actionsByIndex[i]
		if !ok {
			continue
		}
		plan.Actions = append(plan.Actions, action)
		switch {
		case action.CurrentStatus == "present":
			plan.Summary.AlreadyPresent++
		case action.PlannedAction == "install":
			plan.Summary.ToInstall++
		default:
			plan.Summary.Skipped++
		}
	}
	plan.Summary.Total = len(plan.Actions)
	return plan, warnings, nil
}

// manualPlanAction is the plan row of an app that the person installs, in every lane.
// Without look it counts as absent, and nothing on this computer or on a network share
// is read. With look a path on a network share stays unread too.
func manualPlanAction(app manifest.App, look bool, mac macLook) (planner.PlanAction, error) {
	action := planner.PlanAction{Type: "app", ID: app.ID, Driver: "manual", DisplayName: resolveItemDisplayName("", app, app.ID), Link: app.Link}
	if app.Link != nil && app.Link.State != manifest.LinkNotSupported {
		return planLinkedRow(app, action), nil
	}
	path, exists := app.VerifyPath(), false
	if look {
		var onShare bool
		var err error
		if path, exists, onShare, err = lookForManualApp(app, true, mac); err != nil {
			if currentValidationMode != nil {
				_ = validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", err)
			}
			return planner.PlanAction{}, err
		}
		if onShare {
			action.CurrentStatus, action.PlannedAction = driver.StatusSkipped, "skip"
			action.Reason, action.Message = restore.ReasonNetworkPathNotChecked, networkPathNotCheckedMessage(path, app.Link)
			return action, nil
		}
	}
	if exists {
		action.CurrentStatus, action.PlannedAction = "present", "skip"
	} else {
		action.CurrentStatus, action.PlannedAction, action.Message = "missing", "install", "Not found at "+path
		if app.Link != nil {
			action.Message = app.Link.Message + pageOf(app.Link)
		}
	}
	return action, nil
}

// needsChocolatey reports whether a run with apps has to ask Chocolatey.
func needsChocolatey(apps []manifest.App) bool {
	return slices.ContainsFunc(apps, func(app manifest.App) bool {
		return fromChocolatey(app) && !app.Installed
	})
}

func fromChocolatey(app manifest.App) bool {
	return strings.EqualFold(strings.TrimSpace(app.Driver), string(bootstrap.BackendChocolatey)) && resolveAppRef(app) != ""
}

// packageDriverReadOnlyOverrides probes optional selected package managers for
// plan/verify without installing or asking for mutating consent. An absent
// Chocolatey lane is visible as unavailable/skipped and is never mistaken for
// every package being absent. The warnings say what the apps of the lane wait for.
func packageDriverReadOnlyOverrides(mf *manifest.Manifest, emitter *events.Emitter) (map[string]driverLaneOverride, []CommandWarning) {
	if !needsChocolatey(mf.Apps) {
		return nil, nil
	}
	var warnings []CommandWarning
	available, bootstrapErr := bootstrapBackendsFn([]bootstrap.Backend{bootstrap.BackendChocolatey}, false, chocolateyConsent(Consent{}, mf.Apps, &warnings), emitter)
	if bootstrapErr != nil {
		return map[string]driverLaneOverride{"chocolatey": {err: errors.New(bootstrapErr.Message), failed: true}}, nil
	}
	if available[bootstrap.BackendChocolatey] {
		return nil, nil
	}
	return map[string]driverLaneOverride{"chocolatey": {err: errNoChocolatey}}, warnings
}

// installedByHand reports an app that the person installs on goos: Endstate knows
// where to look for it and has no package for it there. Every lane of every command asks
// here first, whatever driver the app names for another system. While placement is off,
// goos is empty and stands for this computer. An app with a download is always one of them.
func installedByHand(app manifest.App, goos string) bool {
	if app.Download != nil {
		return true
	}
	if app.Manual == nil || app.Manual.VerifyPath == "" {
		return false
	}
	return strings.TrimSpace(app.Refs[cmp.Or(goos, hostOSFn())]) == ""
}

func partitionManualApps(apps []manifest.App, goos string) (byHand, rest []manifest.App) {
	for _, app := range apps {
		if installedByHand(app, goos) {
			byHand = append(byHand, app)
		} else {
			rest = append(rest, app)
		}
	}
	return byHand, rest
}
