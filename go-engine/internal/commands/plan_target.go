// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// The values of PlanModule.Files.
const (
	planFilesRestored = "restored" // its restore entries run there
	planFilesByHand   = "by_hand"  // nothing restores them
	planFilesStay     = "stays"    // whole files do not go to another system
	planFilesUnknown  = "unknown"  // the other computer decides, or the file does not say
)

// planForNewComputer is RunPlan for a computer with the system flags.Target on
// which the installers work and nothing is installed. It reads the file, the
// choices and the catalogue, and asks nothing of this computer.
func planForNewComputer(flags PlanFlags, emitter *events.Emitter) (interface{}, *envelope.Error) {
	goos := flags.Target
	if !slices.Contains(modules.PlatformOSes(), goos) {
		return nil, envelope.NewError(envelope.ErrManifestValidationError,
			fmt.Sprintf("--target takes windows, linux or darwin, not %q.", goos))
	}
	mf, err := loadManifestFor(flags.Manifest, "")
	if err != nil {
		return nil, err
	}
	if err := preflightValidationManifest(mf); err != nil {
		return nil, err
	}
	savedModules, fileApps := modulesWithFiles(mf), appIDs(mf.Apps)
	projectTransfer(mf, goos)
	catalog := hostCatalog(nil, resolveRepoRootFn())
	if len(catalog) == 0 {
		return nil, catalogUnavailableError(goos, resolveRepoRootFn())
	}
	addModuleRows(mf, catalog, nil, "", goos)
	whole := *mf // for the owners, which --only and the placement do not change
	runs := restoreOn(mf, catalog, goos)
	var chosen onlySettings
	if flags.Only != "" {
		if mf, chosen, err = limitToOnly(mf, onlyRequest{ids: flags.Only, goos: goos, catalog: catalog, choices: flags.Choices, saved: savedModules, runs: runs}); err != nil {
			return nil, err
		}
	}
	placement, err := placeOn(goos, false, mf, catalog, flags.Choices, true)
	if err != nil {
		return nil, err
	}
	placement.emit(emitter, "plan")

	result, err := planOnNewComputer(flags, mf, emitter)
	if err != nil {
		return nil, err
	}
	placement.decorate(result)
	describePackages(result, mf.Apps, goos)
	result.Target, result.fileApps = goos, fileApps
	appendCommandWarnings(result, outsideIncludes(&whole))

	// Each app that placement left installs, or no module names its package.
	for _, seen := range portable.Catalog(catalog).InspectNew(goos, mf.Apps, mf.Settings) {
		result.Settings = append(result.Settings, seen.Result)
	}

	packages := map[string]string{}
	for _, a := range result.Actions {
		if a.Mapping != nil && a.Mapping.SourceID != "" {
			packages[a.Mapping.SourceID] = a.ID
		}
	}
	owned := modulesOfRows(&whole, catalog, packages)
	for _, id := range savedModules {
		if flags.Only != "" && !chosen.modules[id] {
			continue // of an app that this run leaves out, or of none
		}
		m := planModule(id, mf, catalog, goos, runs, owned[id], result.Actions)
		result.Modules = append(result.Modules, m)
	}
	if flags.Only != "" {
		result.selection = &restoreSelection{only: &chosen}
		runs = chosen.entries(runs)
		appendCommandWarnings(result, chosen.warnings)
	}
	appendCommandWarnings(result, notCarriedOn(mf, catalog, goos))
	appendCommandWarnings(result, restoreWithoutModule(runs))
	appendCommandWarnings(result, homeSecretsWarning(mf, catalog, goos, nil))
	if mf.DroppedConfig {
		appendCommandWarnings(result, projectHostConfig(mf, nil))
	}
	return result, nil
}

// planOnNewComputer makes the rows with the code of RunPlan, over installers that
// find nothing installed.
func planOnNewComputer(flags PlanFlags, mf *manifest.Manifest, emitter *events.Emitter) (*PlanResult, *envelope.Error) {
	goos := flags.Target
	if goos == modules.PlatformWindows {
		apps := make([]manifest.App, len(mf.Apps))
		for i, app := range mf.Apps {
			// The lanes read a package by the system of this computer, so each app
			// carries only what counts on the other one.
			if installedByHand(app, goos) {
				app.Refs = nil
			} else {
				app.Refs, app.Manual = map[string]string{goos: app.Refs[goos]}, nil
			}
			app.Driver = cmp.Or(strings.TrimSpace(app.Driver), "winget")
			apps[i] = app
		}
		there := *mf
		there.Apps = apps
		return planDriverLanes(flags, &there, absentDrivers(), emitter)
	}
	byHand, rest := partitionManualApps(mf.Apps, goos)
	flags.byHand = byHand
	flatpaks, rest := partitionFlatpakApps(rest, goos)
	if len(flatpaks) > 0 {
		lane := packageLaneSpec{driver: "flatpak", refKey: modules.PlatformLinux, apps: flatpaks, unavailable: errNoFlatpakDriver.Error()}
		if goos == modules.PlatformLinux {
			lane.drv = absentDriver("flatpak")
		}
		flags.sideLanes.packages = []packageLaneSpec{lane}
	}
	var brew driver.Driver
	if goos == modules.PlatformDarwin {
		brew = absentDriver("brew")
	}
	brewApps, unsupported, nixApps := partitionRealizerLanes(rest, goos)
	there := *mf
	there.Apps = nixApps
	result, err := runPlanRealizer(flags, &there, absentRealizer{}, emitter, brewApps, brew, unsupported)
	if err != nil {
		return nil, err
	}
	return result.(*PlanResult), nil
}

// absentDriver is an installer that works and has none of its packages installed.
type absentDriver string

func (d absentDriver) Name() string                      { return string(d) }
func (absentDriver) Detect(string) (bool, string, error) { return false, "", nil }
func (absentDriver) Install(string) (*driver.InstallResult, error) {
	return nil, errors.New("a plan for another computer installs nothing")
}

// absentDrivers holds the installers of a new Windows computer.
func absentDrivers() map[string]driverLaneOverride {
	lanes := map[string]driverLaneOverride{}
	for _, name := range []string{"winget", "chocolatey", "brew", "flatpak"} {
		if manifest.AppDriverOS(name) == modules.PlatformWindows {
			lanes[name] = driverLaneOverride{drv: absentDriver(name)}
			continue
		}
		_, err := selectDriver(modules.PlatformWindows, name)
		lanes[name] = driverLaneOverride{err: err}
	}
	return lanes
}

// absentRealizer is a Nix that works and has an empty profile.
type absentRealizer struct{ realizer.Realizer }

func (absentRealizer) Name() string { return "nix" }
func (absentRealizer) Plan(desired []realizer.Installable) (realizer.Diff, error) {
	return realizer.Diff{ToAdd: desired}, nil
}

// restoreOn gives the restore entries that apply runs on goos.
func restoreOn(mf *manifest.Manifest, catalog map[string]*modules.Module, goos string) []manifest.RestoreEntry {
	there := *mf
	bundle.ProjectConfigForHost(&there, catalog, goos)
	return there.Restore
}

func withoutModule(entry manifest.RestoreEntry) bool {
	return entry.FromModule == "" && entry.LegacyCaptureID == ""
}

// restoreWithoutModule names what no module answers for. A person who receives
// the file decides about these entries by their destinations.
func restoreWithoutModule(entries []manifest.RestoreEntry) []CommandWarning {
	var to []string
	for _, entry := range entries {
		switch {
		case !withoutModule(entry):
		case entry.Key != "":
			to = append(to, entry.Key+`\`+entry.ValueName)
		default:
			to = append(to, entry.Target)
		}
	}
	if len(to) == 0 {
		return nil
	}
	return []CommandWarning{{
		Code:    WarningRestoreWithoutModule,
		Message: fmt.Sprintf("%d restore entries name no settings module. With restore on, apply writes to: %s", len(to), strings.Join(to, ", ")),
	}}
}

// modulesWithFiles lists the modules whose files, registry values or desktop
// settings the file holds, in the order of the file.
func modulesWithFiles(mf *manifest.Manifest) (ids []string) {
	add := func(id string) {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, id := range mf.ConfigModules {
		add(id)
	}
	for _, set := range mf.ConfigCaptures {
		add(set.ModuleID)
	}
	for _, lane := range mf.LegacyConfigLanes {
		add(lane.ModuleID)
	}
	for _, entry := range mf.Restore {
		add(entry.FromModule)
	}
	return ids
}

// planModule says what happens to the saved files of one module on goos. runs has
// the restore entries that apply runs there, and rows the rows that own its settings.
func planModule(id string, mf *manifest.Manifest, catalog map[string]*modules.Module, goos string, runs []manifest.RestoreEntry, rows []string, actions []planner.PlanAction) PlanModule {
	_, name, _ := strings.Cut(id, ".")
	m := catalog[id]
	if m != nil {
		name = resolveModuleDisplayName(m)
	}
	row := PlanModule{ModuleID: id, DisplayName: name, AppIDs: []string{}}
	for _, a := range actions {
		if slices.Contains(rows, a.ID) {
			row.AppIDs = append(row.AppIDs, a.ID)
		}
	}

	switch {
	case mf.CaptureOS == "":
		row.Files = planFilesUnknown
	case mf.CaptureOS != goos:
		row.Files = planFilesStay
	case slices.ContainsFunc(mf.ConfigCaptures, func(set manifest.ConfigCapture) bool { return set.ModuleID == id }):
		// The versions on that computer decide whether a config set fits.
		row.Files = planFilesUnknown
	case !slices.ContainsFunc(runs, func(entry manifest.RestoreEntry) bool { return entry.FromModule == id }):
		row.Files = planFilesByHand
		if slices.ContainsFunc(runs, withoutModule) {
			row.Files = planFilesUnknown // an older file did not say whose entries these are
		}
	case goos == modules.PlatformLinux && flatpakModule(catalog, id) != nil && !slices.ContainsFunc(actions, func(a planner.PlanAction) bool {
		return a.PlannedAction == "install" && slices.Contains(m.SourceIdentities(), modules.PackageIdentity(goos, a.Driver, a.Ref))
	}):
		row.Files = planFilesUnknown // placeFiles wants a copy of the app
	default:
		row.Files = planFilesRestored
	}
	return row
}
