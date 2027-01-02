// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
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
	// Target answers for a new computer with this system (windows, linux or
	// darwin) instead of for this one. "" answers for this computer.
	Target string
	// Only limits the plan to the rows with these IDs, separated by commas.
	Only string
	// Icons adds the icons that the save holds to the rows.
	Icons bool
	// RestoreFilter limits what a restore writes, as in ApplyFlags.
	RestoreFilter string
	// ShowLeftOut lists what Only and RestoreFilter leave out too, and says of each row
	// whether they select it. With it, each of them can be NoIDs.
	ShowLeftOut bool
	// leftOut is set for the look at what the lists leave out.
	leftOut bool
	// noSkips passes over each choice that leaves out an app.
	noSkips bool
	// sideLanes carries the Linux Flatpak lane and host-provided apps.
	sideLanes sideLanes
	// nixUnavailable is set when the pre-step found no working Nix.
	nixUnavailable bool
	// byHand holds the apps that the person installs.
	byHand []manifest.App
}

// PlanResult is the data payload for the plan command JSON envelope.
// Shape matches docs/contracts/cli-json-contract.md section "Command: plan".
type PlanResult struct {
	// Target repeats PlanFlags.Target.
	Target   string               `json:"target,omitempty"`
	Settings []portable.Result    `json:"settings,omitempty"`
	Manifest PlanManifestRef      `json:"manifest"`
	Plan     planner.PlanSummary  `json:"plan"`
	Actions  []planner.PlanAction `json:"actions"`
	// RestoreEntries lists what a restore of this manifest can write on this computer.
	RestoreEntries []RestoreEntryRow `json:"restoreEntries,omitempty"`
	// NetworkPaths lists the paths on a network share that a verify of this manifest
	// checks and a plan does not.
	NetworkPaths []string `json:"networkPaths,omitempty"`
	// Staying has what the save holds of the settings and an apply does not write there.
	Staying []manifest.Staying `json:"staying"`
	// Additions says what an apply can do with each extension of an editor and each tool of npm and its like.
	Additions []AdditionRow `json:"additions,omitempty"`
	// Modules says what happens to the saved files, with Target only.
	Modules []PlanModule `json:"modules,omitempty"`
	// Unmapped holds the source packages that the catalogue does not know.
	Unmapped []string `json:"unmapped,omitempty"`
	// Dependencies holds the source packages that other programs pull in.
	Dependencies []string         `json:"dependencies,omitempty"`
	Warnings     []CommandWarning `json:"warnings,omitempty"`
	Unread       *SaveUnread      `json:"unread,omitempty"`
	// fileApps has the IDs of the apps in the file, in its order.
	fileApps   []string
	entries    map[string]*manifest.InstallFingerprint // as entriesByID gives them
	selection  *restoreSelection
	afterSetup map[string]bool // the preferences whose app comes after the setup, by settingName
	flags      *PlanFlags      // as the person gave them, for the commands of the text
	// held has why no settings of a module come, and waits why its files for another system do not.
	held, waits map[string]CommandWarning
	// leftOut has the modules of the apps that the choices leave out, and skips says that they leave out any app.
	leftOut map[string]bool
	skips   bool
	apps    []manifest.App // those of this computer, as the catalogue placed them
}

// PlanModule is what happens to the saved files, registry values or desktop
// settings of one module on the target system.
type PlanModule struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName"`
	// AppIDs holds the IDs of the rows in actions[] of the module's apps.
	AppIDs []string `json:"appIds"`
	// Files is restored, partly, by_hand, stays or unknown.
	Files string `json:"files"`
	// Staying has the items of PlanResult.Staying of this module.
	Staying []manifest.Staying `json:"staying,omitempty"`
}

// PlanManifestRef identifies the manifest used for the plan.
type PlanManifestRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// RunPlan executes the plan command with the provided flags.
//
// The plan command detects each app in the manifest against the current system
// state and reports what actions would be taken by apply, without making any
// changes. This is equivalent to a read-only dry-run.
func RunPlan(flags PlanFlags) (interface{}, *envelope.Error) {
	run := runPlan
	if flags.ShowLeftOut {
		run = planEveryRow
	}
	result, err := run(flags)
	if p, ok := result.(*PlanResult); ok && p != nil {
		p.showLooks(flags)
		p.flags = &flags
	}
	return result, err
}

func runPlan(flags PlanFlags) (result interface{}, envErr *envelope.Error) {
	runID := buildRunID("plan")
	emitter := events.NewEmitter(runID, flags.Events == "jsonl")
	if flags.Target != "" {
		if flags.RestoreFilter != "" {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--target and --restore-filter cannot be combined: which entries a filter selects is known only on the computer that restores.").
				WithRemediation("Leave out --restore-filter. To plan for this computer, leave out --target.")
		}
		return planForNewComputer(flags, emitter)
	}

	// --- 1. Load manifest ---
	mf, envelopeErr := loadManifest(flags.Manifest)
	if envelopeErr != nil {
		return nil, envelopeErr
	}
	if validationErr := preflightValidationManifest(mf); validationErr != nil {
		return nil, validationErr
	}
	release, busy := usePackageManagers(emitter, "plan")
	if busy != nil {
		return nil, busy
	}
	defer release()
	fileApps, entries, outside := appIDs(mf.Apps), entriesByID(mf.Apps), aboutTheSave(mf)
	unread := unreadOf(mf, nil)
	defer func() {
		describePackages(result, mf.Apps, hostOSFn())
		appendCommandWarnings(result, outside)
		if p, ok := result.(*PlanResult); ok && p != nil {
			p.fileApps, p.entries, p.Unread = fileApps, entries, unread
		}
	}()
	var catalog, wholeCatalog map[string]*modules.Module
	added := additionSetup{preview: true, limited: flags.Only != ""}
	if !flags.leftOut && currentValidationMode == nil {
		added.list, added.unread = savedAdditions(mf, flags.Manifest)
	}
	beforeOnly := *mf
	added.whole = &beforeOnly
	defer func() {
		if p, ok := result.(*PlanResult); ok && p != nil && envErr == nil && (len(added.list) > 0 || len(added.unread) > 0) {
			added.catalog = hostCatalog(wholeCatalog, resolveRepoRootFn())
			added.plan(p)
		}
	}()
	declaredHome := mf.HomeManager
	leaveOutHomeManager(mf, flags.RestoreFilter)
	defer func() { appendCommandWarnings(result, outsideHomeFiles(mf, placementGOOS())) }()
	ownEntries := func(runs []manifest.RestoreEntry) []CommandWarning {
		if leavesOutManifestEntries(flags.RestoreFilter) {
			return nil // and the filter says so
		}
		return restoreWithoutModule(runs)
	}
	unattributed := ownEntries(restoreOn(mf, nil, placementGOOS()))
	defer func() {
		appendCommandWarnings(result, unattributed)
		if mf.DroppedConfig {
			appendCommandWarnings(result, projectHostConfig(mf, catalog))
		}
		if p, ok := result.(*PlanResult); ok && p != nil {
			p.NetworkPaths = verifySharePaths(mf.Verify)
			appendCommandWarnings(p, verifyShareWarning(p.NetworkPaths))
		}
	}()
	// The list has everything that a restore of the file can write, and says with --only
	// and --restore-filter what these select.
	whole := mf
	var only *onlySettings
	defer func() {
		p, ok := result.(*PlanResult)
		if !ok || p == nil {
			return
		}
		var owners map[string]*modules.Module // the homeManager configuration needs no catalogue
		if len(whole.Restore)+len(whole.ConfigCaptures) > 0 {
			owners = wholeCatalog
			if owners == nil {
				owners = hostCatalog(catalog, resolveRepoRootFn())
			}
		}
		listed := *whole
		listed.HomeManager = declaredHome
		by := newRestoreEntryOwners(owners, flags.Manifest, "")
		selection := planSelection(whole, flags.RestoreFilter, by, only, mf.HomeManager)
		rows, warnings := restoreEntryRows(&listed, by, selection)
		p.RestoreEntries, p.selection = rows, selection
		appendCommandWarnings(p, warnings)
		p.Staying = withNames(chosenStaying(withoutPlaced(stayingOn(whole, catalog, placementGOOS()), placedByPlan(whole, selection)), flags.RestoreFilter, only), wholeCatalog, beforeOnly.Apps)
		if selection != nil {
			appendCommandWarnings(p, selection.entries.leftOutWarnings(restoreOn(whole, owners, placementGOOS()), whole.ConfigCaptures))
		}
	}()
	var crossing []configRestoreLegacyLane
	var setup *restoreEntryOwners
	var placement *hostPlacement
	defer func() { // after the preferences below are in the result
		p, ok := result.(*PlanResult)
		if !ok {
			return
		}
		actions := actionsOfPlan(p.Actions)
		wrote := wrotePreferences(catalog, p.Settings, nil, true)
		flags.sideLanes.placeFiles(crossing, actions, true)
		for _, lane := range crossing {
			if lane.selected {
				wrote[lane.moduleID] = true
			}
		}
		waiting := waitingFiles(crossing, catalog)
		p.waits, p.held, p.apps = map[string]CommandWarning{}, only.heldBack(), mf.Apps
		p.noteLeftOut(placement, crossing, catalog)
		for _, warning := range waiting {
			p.waits[warning.ModuleID] = warning
		}
		p.Warnings = append(p.Warnings, waiting...)
		p.Warnings = append(p.Warnings, setup.looksBefore(restoreOn(whole, catalog, placementGOOS()), flags.RestoreFilter, only)...)
		p.Warnings = append(p.Warnings, setup.foreignPlaces(crossing, programsThere(placementGOOS(), true, flags.sideLanes.nixSetupAvailable, actions, mf.Apps, catalog))...)
		p.Warnings = append(p.Warnings, flags.sideLanes.copyWarnings(actions, wrote, true)...)
	}()
	catalog = placementCatalogOf(mf, flags.Choices, resolveRepoRootFn(), placementGOOS())
	setup = newRestoreEntryOwners(catalog, flags.Manifest, "")
	wholeCatalog = setup.noteKeptOnly(mf, resolveRepoRootFn())
	takeSaved(mf, catalog, placementGOOS(), setup)
	if catalog != nil || len(mf.ConfigModules) > 0 {
		addModuleRows(mf, catalog, nil, resolveRepoRootFn(), captureGOOSFn())
	}
	placed := flags.Choices != "" || needsHostResolution(mf, placementGOOS()) || len(mf.Settings) > 0
	if needsHostResolution(mf, placementGOOS()) {
		catalog = hostCatalog(catalog, resolveRepoRootFn())
	}
	owners := func(catalog map[string]*modules.Module) *restoreEntryOwners {
		return newRestoreEntryOwners(catalog, flags.Manifest, "")
	}
	beforeOnly = *mf
	if flags.Only != "" {
		runs := restoreOn(mf, catalog, placementGOOS())
		limited, settings, onlyErr := limitToOnly(mf, onlyRequest{ids: flags.Only, filter: flags.RestoreFilter, goos: placementGOOS(), ask: true,
			catalog: catalog, choices: flags.Choices, saved: modulesWithFiles(mf), runs: runs, owners: owners})
		if onlyErr != nil {
			return nil, onlyErr
		}
		mf, only = limited, &settings
		unattributed = append(ownEntries(settings.entries(runs)), settings.warnings...)
	}
	missing := missingFromSave(whole, mf, only, declaredHome, catalog)
	defer func() { appendCommandWarnings(result, missing) }()
	notCarried := notCarriedOn(mf, catalog, placementGOOS())
	defer func() { appendCommandWarnings(result, notCarried) }()
	if placed {
		var choiceErr *envelope.Error
		if placement, choiceErr = placeOn(placementGOOS(), true, mf, catalog, flags.Choices, true, only.choicesScope(), flags.noSkips); choiceErr != nil {
			return nil, choiceErr
		}
		asked := 0
		if only != nil {
			asked = len(only.warnings)
		}
		if only = placement.holdSettings(only, mf.Apps, catalog, owners); only != nil {
			unattributed = append(unattributed, only.warnings[asked:]...)
		}
		placement.emit(emitter, "plan")
		defer func() {
			placement.decorate(result)
			if p, ok := result.(*PlanResult); ok {
				markInstalledSuggestions(p, catalog)
				available, waiting := settingPackages{}, settingPackages{}
				for _, a := range p.Actions {
					if a.Type == "app" && (a.CurrentStatus == "present" || a.PlannedAction == "install") {
						available.add(a.ID, a.Driver, a.Copy, "", a.CurrentStatus != "present")
					}
					if a.Reason == "backend_unavailable" {
						waiting.add(a.ID, a.Driver, a.Copy, "", true)
					}
				}
				running := runningApps{}
				for _, obs := range available.inspect(mf, catalog, flags.RestoreFilter) {
					r := obs.Result
					if obs.Change != nil {
						running.closed(catalog, &r)
					}
					p.Settings = append(p.Settings, r)
				}
				p.Warnings = append(p.Warnings, available.writeWarnings(catalog, running, p.Settings, "apply")...)
				if p.waitsFor() != "" {
					p.afterSetup = waiting.owned(mf, catalog, flags.RestoreFilter)
				}
			}
		}()
	}

	crossing = crossingLanes(restoreOn(whole, catalog, placementGOOS()), flags.RestoreFilter, only)

	// --- 2a. Realizer path (whole-set, e.g. Nix on linux/darwin) ---
	// On Windows newRealizerFn returns ErrNoRealizer and control falls through to
	// the winget driver plan below, byte-identical to prior behavior.
	if rz, rerr := newRealizerFn(); rerr == nil {
		var laneApps []manifest.App
		flags.byHand, laneApps = partitionManualApps(mf.Apps, hostOSFn())
		outside := filesOutsideRun(crossing, mf.Apps, placement, catalog)
		side, laneApps, warnings := resolveLinuxSideLanes(laneApps, outside, catalog)
		flags.sideLanes = side
		brewApps, unsupportedApps, restApps := partitionRealizerLanes(laneApps, hostOSFn())
		brewDrv := resolveReadOnlyBrewDriver(len(brewApps) > 0, emitter)
		unavailable, setupWarnings := readOnlyNixUnavailable(restApps, emitter)
		flags.nixUnavailable = unavailable
		flags.sideLanes.nixSetupAvailable = runSetsUpNix(setupWarnings, false)
		warnings = append(warnings, setupWarnings...)
		rzMf := *mf
		rzMf.Apps = restApps
		result, runErr := runPlanRealizer(flags, &rzMf, rz, emitter, brewApps, brewDrv, unsupportedApps)
		appendCommandWarnings(result, warnings)
		return result, runErr
	}

	if hostOSFn() == modules.PlatformWindows {
		flags.sideLanes.catalog = catalog
		filesOutsideRun(crossing, mf.Apps, placement, catalog)
	}
	planned, planErr := planDriverLanes(flags, mf, nil, emitter)
	if planErr != nil {
		return nil, planErr
	}
	return planned, nil
}

// planDriverLanes is the plan of a computer whose installers each own their own
// packages. there stands in for the installers of another computer; nil asks the
// ones of this computer.
func planDriverLanes(flags PlanFlags, mf *manifest.Manifest, there map[string]driverLaneOverride, emitter *events.Emitter) (*PlanResult, *envelope.Error) {
	// --- 2. Resolve authoritative per-package driver lanes and compute plan ---
	emitter.EmitPhase("plan")

	overrides, inventory := there, []arp.Entry(nil)
	var setupWarnings []CommandWarning
	if there == nil {
		overrides, setupWarnings = packageDriverReadOnlyOverrides(mf, emitter)
		inventory = readARPInventoryFn()
	}
	p, warnings, planErr := driverLanePlan(mf, overrides, inventory, there == nil, flags.leftOut && there == nil)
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
		emitter.EmitPackage(cmp.Or(action.Ref, action.ID), action.Driver, action.CurrentStatus, reason, action.PlannedAction, action.DisplayName)
	}

	// --- 4. Summary event ---
	emitter.EmitPlanSummary(p.Summary.Total, p.Summary.AlreadyPresent, p.Summary.ToInstall, p.Summary.Skipped, 0)

	return &PlanResult{
		Manifest: PlanManifestRef{Path: flags.Manifest, Name: mf.Name, Hash: mf.Hash},
		Plan:     p.Summary,
		Actions:  p.Actions,
		Warnings: append(setupWarnings, warnings...),
	}, nil
}
