// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package planner computes a declarative plan by detecting each app in a
// manifest against the current system state via the driver interface.
package planner

import (
	"runtime"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
)

// Plan is the result of computing a manifest against the current system state.
type Plan struct {
	Actions []PlanAction `json:"actions"`
	Summary PlanSummary  `json:"summary"`
}

// PlanAction describes what would happen for a single app entry.
type PlanAction struct {
	Type          string `json:"type"`
	ID            string `json:"id"`
	Ref           string `json:"ref"`
	Driver        string `json:"driver"`
	Source        string `json:"source,omitempty"`
	OtherSource   string `json:"otherSource,omitempty"` // the source when it is not the standard one of the driver
	Version       string `json:"version,omitempty"`     // the version that the manifest asks for
	CurrentStatus string `json:"currentStatus"`
	PlannedAction string `json:"plannedAction"`
	DisplayName   string `json:"displayName,omitempty"`
	// Maker and Icon come from the save, so they are there for an app that this computer
	// does not have. Icon is a small PNG as a data address.
	Maker string `json:"maker,omitempty"`
	Icon  string `json:"icon,omitempty"`
	modules.About
	// StandsFor is manifest.App.StandsFor of the app of the row.
	StandsFor string `json:"standsFor,omitempty"`
	// Link is of an app with a download.
	Link *manifest.LinkRow `json:"link,omitempty"`
	// Reason is a stable code for an app that the plan skips.
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// Mapping is set when the catalogue gave the app its install on this OS.
	Mapping *modules.PlatformMapping `json:"mapping,omitempty"`
	// Selected is set when the plan also lists what its options leave out.
	Selected *bool `json:"selected,omitempty"`
	// Copy is manifest.App.Copy of the app that provides this one.
	Copy manifest.InstalledCopy `json:"-"`
}

// PlanSummary aggregates the plan outcome counts.
type PlanSummary struct {
	Total          int `json:"total"`
	ToInstall      int `json:"toInstall"`
	AlreadyPresent int `json:"alreadyPresent"`
	Skipped        int `json:"skipped"`
}

// ComputePlan builds a plan by detecting each app in the manifest using the
// provided driver. Apps without a resolvable ref or manual.verifyPath are
// silently skipped. It reads refs for this process's OS; the command layer
// calls ComputePlanForHost with the engine's host OS instead.
func ComputePlan(mf *manifest.Manifest, drv driver.Driver) (*Plan, error) {
	return ComputePlanForHost(mf, drv, runtime.GOOS)
}

// ComputePlanForHost is ComputePlan reading each app's ref for host OS goos.
func ComputePlanForHost(mf *manifest.Manifest, drv driver.Driver, goos string) (*Plan, error) {
	var plan Plan
	isWinget := strings.EqualFold(strings.TrimSpace(drv.Name()), "winget")

	// Batch-detect all winget apps in one call for performance.
	var wingetRefs []string
	for _, app := range mf.Apps {
		ref := resolveRef(app, goos)
		if ref != "" {
			wingetRefs = append(wingetRefs, ref)
		}
	}

	var batchResults map[string]driver.DetectResult
	var sourceBatchResults map[string]map[string]driver.DetectResult
	var sourceBatchErrors map[string]error
	var batchErr error
	batchUsed := false
	if sourceBD, ok := drv.(driver.SourceBatchDetector); ok && isWinget && len(wingetRefs) > 0 {
		batchUsed = true
		sourceBatchResults = map[string]map[string]driver.DetectResult{}
		sourceBatchErrors = map[string]error{}
		refsBySource := map[string][]string{}
		var sourceOrder []string
		for _, app := range mf.Apps {
			ref := resolveRef(app, goos)
			if ref == "" {
				continue
			}
			source := packagesource.ResolveWinget(ref, app.Source)
			if _, exists := refsBySource[source]; !exists {
				sourceOrder = append(sourceOrder, source)
			}
			refsBySource[source] = append(refsBySource[source], ref)
		}
		for _, source := range sourceOrder {
			results, err := sourceBD.DetectBatchSource(refsBySource[source], source)
			sourceBatchResults[source], sourceBatchErrors[source] = results, err
		}
	} else if bd, ok := drv.(driver.BatchDetector); ok && len(wingetRefs) > 0 {
		batchUsed = true
		batchResults, batchErr = bd.DetectBatch(wingetRefs)
	}

	for _, app := range mf.Apps {
		ref := resolveRef(app, goos)
		isManual := ref == "" && app.Manual != nil && app.Manual.VerifyPath != ""

		if ref == "" && !isManual {
			continue
		}

		if isManual {
			_, exists := modules.FindOnHost(ExpandVerifyPath(app.Manual.VerifyPath))

			action := PlanAction{
				Type:        "app",
				ID:          app.ID,
				Driver:      "manual",
				DisplayName: resolveDisplayName("", app),
			}
			if exists {
				action.CurrentStatus = "present"
				action.PlannedAction = "skip"
				plan.Summary.AlreadyPresent++
			} else {
				action.CurrentStatus = "missing"
				action.PlannedAction = "install"
				plan.Summary.ToInstall++
			}
			plan.Actions = append(plan.Actions, action)
			continue
		}

		if batchErr != nil {
			plan.Actions = append(plan.Actions, PlanAction{
				Type:          "app",
				ID:            app.ID,
				Ref:           ref,
				Driver:        drv.Name(),
				CurrentStatus: "failed",
				PlannedAction: "skip",
				DisplayName:   resolveDisplayName("", app),
				Message:       batchErr.Error(),
			})
			plan.Summary.Skipped++
			continue
		}
		source := ""
		if isWinget {
			source = packagesource.ResolveWinget(ref, app.Source)
		}
		if err := sourceBatchErrors[source]; err != nil {
			plan.Actions = append(plan.Actions, PlanAction{Type: "app", ID: app.ID, Ref: ref, Driver: drv.Name(), Source: source, CurrentStatus: "failed", PlannedAction: "skip", DisplayName: resolveDisplayName("", app), Message: err.Error()})
			plan.Summary.Skipped++
			continue
		}

		// Use batch results if available; otherwise detect this ref directly.
		var installed bool
		var displayName, version string
		var detectErr error
		if batchUsed {
			results := batchResults
			if sourceBatchResults != nil {
				results = sourceBatchResults[source]
			}
			if br, ok := results[ref]; ok {
				installed = br.Installed
				displayName = br.DisplayName
				version = br.Version
				detectErr = br.Err
			}
		} else if sourceDriver, ok := drv.(driver.SourceDriver); ok && isWinget {
			installed, displayName, detectErr = sourceDriver.DetectSource(ref, source)
		} else {
			installed, displayName, detectErr = drv.Detect(ref)
		}
		if detectErr != nil {
			plan.Actions = append(plan.Actions, PlanAction{
				Type:          "app",
				ID:            app.ID,
				Ref:           ref,
				Driver:        drv.Name(),
				Source:        source,
				CurrentStatus: "failed",
				PlannedAction: "skip",
				DisplayName:   resolveDisplayName("", app),
				Message:       detectErr.Error(),
			})
			plan.Summary.Skipped++
			continue
		}

		action := PlanAction{
			Type:        "app",
			ID:          app.ID,
			Ref:         ref,
			Driver:      drv.Name(),
			Source:      source,
			DisplayName: resolveDisplayName(displayName, app),
			Copy:        manifest.InstalledCopy{Version: version},
		}

		if installed {
			action.CurrentStatus = "present"
			action.PlannedAction = "skip"
			plan.Summary.AlreadyPresent++
		} else {
			action.CurrentStatus = "missing"
			action.PlannedAction = "install"
			plan.Summary.ToInstall++
		}

		plan.Actions = append(plan.Actions, action)
	}

	plan.Summary.Total = len(plan.Actions)
	return &plan, nil
}

// resolveDisplayName returns the best available human-readable name for an
// app. Resolution order: (1) resolved display name from detection, (2)
// manifest displayName, (3) manifest id.
func resolveDisplayName(resolved string, app manifest.App) string {
	if resolved != "" {
		return resolved
	}
	if app.DisplayName != "" {
		return app.DisplayName
	}
	return app.ID
}

// ExpandVerifyPath gives the path on this computer that a verifyPath names. It takes
// %VAR%, $VAR and the folder names of modules, such as ${windows.appdata}.
func ExpandVerifyPath(p string) string {
	if config.IsEngineCoordinatePath(p) {
		resolved, err := config.ResolveHostEnginePath(p)
		if err != nil {
			return ""
		}
		return resolved
	}
	return config.ExpandVariables(p)
}

// resolveRef returns the package ref for an app on host OS goos via the
// shared manifest.ResolveRef resolver.
func resolveRef(app manifest.App, goos string) string {
	return manifest.ResolveRef(app, goos)
}
