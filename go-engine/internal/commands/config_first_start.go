// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// onlyInstalledVersion gives the installed version of an app, and "" when the package
// manager names none or several.
func onlyInstalledVersion(packages []modules.PackageEvidence) string {
	installed := ""
	for _, app := range packages {
		version := modules.NewVersionEvidence(app.RawVersion).Normalized
		if version == "" || installed != "" && version != installed {
			return ""
		}
		installed = version
	}
	return installed
}

// markInstalledVersion marks each folder of the only installed version of an app, and gives
// each target the version. It does nothing for a version that belongs to no folder and is
// not newer than any: that can be a build number.
func markInstalledVersion(targets []planner.TargetInstance, packages []modules.PackageEvidence) {
	installed := onlyInstalledVersion(packages)
	if installed == "" {
		return
	}
	found, newer := false, false
	for index := range targets {
		target := &targets[index]
		if target.Evidence.Type != "path" || target.NormalizedVersion == "" {
			continue
		}
		target.Installed = strings.HasPrefix(installed+".", target.NormalizedVersion+".")
		found = found || target.Installed
		order, err := modules.CompareNumericVersions(installed, target.NormalizedVersion)
		newer = newer || err == nil && order > 0
	}
	for index := range targets {
		switch {
		case found:
			targets[index].InstalledVersion = installed
		case newer:
			targets[index].InstalledWithoutFolder = installed
		}
	}
}

// packagesOf completes the evidence for the modules that find their folder by path alone.
// The evidence covers only the apps of this run, and a person can also use an app that the
// setup does not name or that --only leaves out. known is false when the package manager
// did not answer.
func (session *configRestorePlanningSession) packagesOf(moduleIDs []string, evidence map[string][]modules.PackageEvidence) (packages map[string][]modules.PackageEvidence, known bool) {
	packages = maps.Clone(evidence)
	if packages == nil {
		packages = map[string][]modules.PackageEvidence{}
	}
	var ask []string
	refs := map[string][]string{}
	for _, moduleID := range moduleIDs {
		module := session.runtime.catalog.modules[moduleID]
		_, qualified := profileDetector(module)
		if !qualified && len(packages[moduleID]) == 0 && findsFolderByPathAlone(module) {
			refs[moduleID] = module.Matches.Winget
			ask = append(ask, module.Matches.Winget...)
		}
	}
	if len(ask) == 0 {
		return packages, true
	}
	backend, err := newDriverFn()
	if err != nil {
		return packages, false
	}
	detector, ok := backend.(driver.BatchDetector)
	if !ok {
		return packages, false
	}
	found, err := detector.DetectBatch(ask)
	if err != nil {
		return packages, false
	}
	for moduleID, winget := range refs {
		for _, ref := range winget {
			if app := found[ref]; app.Installed {
				packages[moduleID] = append(packages[moduleID], modules.PackageEvidence{Backend: "winget", Platform: "windows", Ref: ref, Driver: "winget", RawVersion: app.Version})
			}
		}
	}
	return packages, true
}

// sayWhyNoFolder gives the settings of an app that finds its folder by path alone the
// reason for the missing folder: the app was not started yet, or the setup does not
// install it and it was not found. An app that the setup names and that is not there keeps
// target_not_detected, and so does one when the package manager did not answer.
func (session *configRestorePlanningSession) sayWhyNoFolder(plan *planner.ConfigPlan, packages map[string][]modules.PackageEvidence, known bool) {
	for index := range plan.Sets {
		set := &plan.Sets[index]
		moduleID := set.Source.ModuleID
		module := session.runtime.catalog.modules[moduleID]
		if set.Resolution.Reason == nil || *set.Resolution.Reason != planner.ReasonTargetNotDetected || !findsFolderByPathAlone(module) {
			continue
		}
		if _, qualified := profileDetector(module); qualified && len(packages[moduleID]) == 0 {
			continue // the installed version is required to distinguish first launch
		}
		has := func(app manifest.App) bool {
			_, _, matched := matchedPackageRef(module, app)
			return matched
		}
		reason := planner.ReasonAppNotInSetup
		switch {
		case len(module.SourceIdentities()) == 0, len(packages[moduleID]) > 0, slices.ContainsFunc(session.runtime.installs, has):
			reason = planner.ReasonFirstStartNeeded
			set.ExecutionRemediation = planner.FirstStartRemedy(moduleID)
			set.Resolution.InstalledVersion = onlyInstalledVersion(packages[moduleID])
			set.Resolution.InstalledWithoutFolder = set.Resolution.InstalledVersion != ""
		case slices.ContainsFunc(session.runtime.inputs.setupApps, has):
			continue
		case !known:
			reason = planner.ReasonTargetNotDetected
			set.ExecutionRemediation = "The package manager did not answer, so Endstate does not know whether the application is installed. If you use it, install it, start it once and close it. Then restore its settings alone: " + planner.RestoreAlone(moduleID)
		default:
			set.ExecutionRemediation = "If you use it, install it, start it once and close it. Then restore its settings alone: " + planner.RestoreAlone(moduleID)
		}
		set.Resolution.Reason = &reason
		set.Resolution = planner.ProjectConfigResolution(*set)
	}
}

func findsFolderByPathAlone(module *modules.Module) bool {
	return module != nil && module.Config != nil && len(module.Config.InstanceDetectors) > 0 &&
		!slices.ContainsFunc(module.Config.InstanceDetectors, func(d modules.InstanceDetectorDef) bool { return d.Type != "path" })
}
