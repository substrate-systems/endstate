// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/verifier"
)

// newDriverFn is the factory used to create the package-manager backend for the
// host platform. It defaults to selectBackend(hostOSFn()) and can be replaced
// in tests to inject a mock. It returns an error when no backend exists for the
// host OS (non-Windows, until a platform backend is added).
var newDriverFn func() (driver.Driver, error) = func() (driver.Driver, error) {
	return selectBackend(hostOSFn())
}

// newRealizerFn is the factory for the host's whole-set package realizer (Nix on
// linux/darwin). It defaults to selectRealizer(hostOSFn()) and can be replaced
// in tests to inject a fake. It returns ErrNoRealizer when the host has no
// realizer (e.g. Windows, which uses newDriverFn instead). Shared by apply/
// verify/plan so exactly one of newDriverFn/newRealizerFn drives a given host.
var newRealizerFn func() (realizer.Realizer, error) = func() (realizer.Realizer, error) {
	return selectRealizer(hostOSFn())
}

// newBrewDriverFn is the factory for the host's Homebrew driver (darwin only).
// It defaults to selectBrewDriver(hostOSFn()) and can be replaced in tests. It
// is ADDITIVE to newRealizerFn (the realizer remains the darwin default; the
// brew driver runs the explicit driver:"brew" lane alongside it in the same
// apply/capture/verify/plan run). It returns ErrNoBrewDriver on every non-darwin
// host, where a driver:"brew" app is surfaced as a visible skip. The realizer
// path tests default this to a fail-if-called fake (see commands_test.go) so an
// unrelated realizer test never spawns a real brew process.
var newBrewDriverFn func() (driver.Driver, error) = func() (driver.Driver, error) {
	return selectBrewDriver(hostOSFn())
}

// newApplyEmitterFn is the factory RunApply uses to construct its event emitter.
// It defaults to a pure pass-through to events.NewEmitter (stdout, the production
// behavior) and is a test-only seam: a test overrides it to capture the apply
// run's JSONL stream into a buffer with a deterministic runId, so the gate's
// no-brew path can be byte-compared against a realizer-only baseline. Production
// behavior is unchanged.
var newApplyEmitterFn func(runID string, jsonl bool) *events.Emitter = events.NewEmitter

// VerifyFlags holds the parsed CLI flags for the verify command.
type VerifyFlags struct {
	Only     string
	bundleOS *string
	Choices  string
	// Manifest is the path to the .jsonc manifest file.
	Manifest string
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// restoredRegistryValues holds the registry-set values that the same run
	// restored. Only rebuild sets it; a standalone verify restored nothing.
	restoredRegistryValues []registryValueIdentity
	// waitingFolders are the folders that an app makes at a first start for which the
	// same run waits. Only rebuild sets them.
	waitingFolders []waitingFolder
	// sideLanes carries the Linux Flatpak lane and host-provided apps.
	sideLanes sideLanes
	// nixUnavailable is set when the pre-step found no working Nix.
	nixUnavailable bool
	// Rebuild retains its selected configuration scope for the fresh comparison.
	chosen onlySettings
	// RestoreFilter limits the settings, the captured configuration and the entries of
	// verify that are checked to the modules a run restored. Without the reserved word it
	// also leaves out the setup's own entries.
	RestoreFilter  string
	restoreTargets []string
	// NoRestore reports portable settings and paths on a network share as not
	// checked, for a setup that left restore off.
	NoRestore bool
	// includesNamed is set when the same run named the files from outside the setup.
	includesNamed bool
}

// VerifyResult is the data payload for the verify command JSON envelope.
// Shape matches docs/contracts/cli-json-contract.md section "Command: verify".
type VerifyResult struct {
	Manifest VerifyManifestRef `json:"manifest"`
	Summary  VerifySummary     `json:"summary"`
	Results  []VerifyItem      `json:"results"`
	Warnings []CommandWarning  `json:"warnings,omitempty"`
	flags    *VerifyFlags      // as the person gave them, for the commands of the text
}

// VerifyManifestRef identifies the manifest that was verified.
type VerifyManifestRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// VerifySummary aggregates pass/fail counts across all checked items.
type VerifySummary struct {
	Total   int `json:"total"`
	Pass    int `json:"pass"`
	Fail    int `json:"fail"`
	Skipped int `json:"skipped,omitempty"`
}

// VerifyItem is a single result entry in the verify response. Fields that do
// not apply to the item type are omitted from JSON output.
type VerifyItem struct {
	Type    string `json:"type"`
	ID      string `json:"id,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Driver  string `json:"driver,omitempty"`
	Name    string `json:"name,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// Version is the observed installed version. Expected gives consumers the
	// pin when an item reports drift or an unavailable version comparison.
	Version  string `json:"version,omitempty"`
	Expected string `json:"expected,omitempty"`
	// Mapping is set when the catalogue gave the app its install on this OS.
	Mapping *PlatformMapping `json:"mapping,omitempty"`
	// Copy is manifest.App.Copy of the app that this item checked.
	Copy manifest.InstalledCopy `json:"-"`
}

func (item *VerifyItem) reportVersionDrift(installed, expected string) bool {
	expected = strings.TrimSpace(expected)
	if expected == "" || installed == "" || installed == expected {
		return false
	}
	item.Status = "fail"
	item.Reason = driver.ReasonVersionDrift
	item.Version = installed
	item.Expected = expected
	item.Message = fmt.Sprintf("installed %s, want %s", installed, expected)
	return true
}

var runVerifierFn = verifier.RunVerifyWithValidation

// RunVerify executes the verify command with the provided flags.
//
// Algorithm (three steps matching engine/verify.ps1 and Invoke-VerifyCore in
// bin/endstate.ps1):
//
//  1. Load and parse the manifest.  Hard errors return an *envelope.Error with
//     a stable code (MANIFEST_NOT_FOUND / MANIFEST_PARSE_ERROR).
//  2. Emit a PhaseEvent("verify"), then detect each app via winget, emitting
//     an ItemEvent per app.
//  3. Emit a SummaryEvent("verify", ...) and return the VerifyResult.
//
// Partial failures (missing apps, version drift) are encoded in the result data
// — they do NOT produce a non-nil *envelope.Error and do NOT flip the envelope's
// top-level `success` flag. Per docs/contracts/cli-json-contract.md, `success`
// reflects whether the command ran and produced a valid result (it is false only
// for a non-nil *envelope.Error, e.g. infrastructure/command errors); per-item
// outcomes live in summary.fail and each result's status/reason.
func RunVerify(flags VerifyFlags) (interface{}, *envelope.Error) {
	result, err := runVerify(flags)
	if v, ok := result.(*VerifyResult); ok && v != nil {
		v.flags = &flags
	}
	return result, err
}

func runVerify(flags VerifyFlags) (result interface{}, envErr *envelope.Error) {
	// Build a run-scoped emitter. Streaming is enabled only when --events jsonl
	// was passed. The emitter is a no-op when disabled, so no guard is needed.
	runID := buildRunID("verify")
	emitter := events.NewEmitter(runID, flags.Events == "jsonl")
	if validationErr := preflightActiveValidationSandboxPaths(validationSandboxTarget("manifest.input", flags.Manifest)); validationErr != nil {
		return nil, validationErr
	}

	// --- 1. Load manifest ---
	mf, envelopeErr := loadCommandInput(flags.Manifest, flags.bundleOS)
	if envelopeErr != nil {
		return nil, envelopeErr
	}
	if validationErr := preflightValidationManifest(mf); validationErr != nil {
		return nil, validationErr
	}
	if !flags.includesNamed {
		outside := aboutTheSave(mf)
		defer func() { appendCommandWarnings(result, outside) }()
	}
	leaveOutHomeManager(mf, flags.RestoreFilter)
	if !flags.includesNamed && !flags.NoRestore {
		defer func() { appendCommandWarnings(result, outsideHomeFiles(mf, placementGOOS())) }()
	}
	release, busy := usePackageManagers(emitter, "verify")
	if busy != nil {
		return nil, busy
	}
	defer release()

	// --- 1b. The module catalog and the rows of modules without a package (non-fatal) ---
	repoRoot := resolveRepoRootFn()
	placementCatalog := placementCatalogOf(mf, flags.Choices, repoRoot, placementGOOS())
	takeSaved(mf, placementCatalog, placementGOOS(), newRestoreEntryOwners(placementCatalog, flags.Manifest, ""))
	wholeCatalog := placementCatalog
	if wholeCatalog == nil && (flags.Only != "" || flags.RestoreFilter != "") {
		wholeCatalog = hostCatalog(nil, repoRoot) // the lists name modules, also those of another system
	}
	catalog := addModuleRows(mf, wholeCatalog, nil, repoRoot, captureGOOSFn())

	selection := &restoreSelection{filter: parseConfigRestoreFilter(flags.RestoreFilter)}
	owners := func(catalog map[string]*modules.Module) *restoreEntryOwners {
		return newRestoreEntryOwners(catalog, flags.Manifest, "")
	}
	if flags.Only != "" {
		limited, settings, e := limitToOnly(mf, onlyRequest{ids: flags.Only, filter: flags.RestoreFilter, goos: placementGOOS(), ask: true,
			catalog: placementCatalog, whole: wholeCatalog, choices: flags.Choices, saved: modulesWithFiles(mf),
			owners: owners})
		if e != nil {
			return nil, e
		}
		mf, flags.chosen = limited, settings
		selection.only = &flags.chosen
	}
	// --- 1c. Place apps and config entries on this OS ---
	var placementWarnings []CommandWarning
	if needsHostConfigProjection(mf) {
		placementWarnings = projectHostConfig(mf, placementCatalog)
	}
	if needsHostResolution(mf, placementGOOS()) {
		placementCatalog = hostCatalog(placementCatalog, repoRoot)
	}
	placement, choiceErr := placeOnHost(mf, placementCatalog, flags.Choices, false, selection.only.choicesScope())
	if choiceErr != nil {
		return nil, choiceErr
	}
	if wholeCatalog == nil {
		wholeCatalog = placementCatalog
	}
	selection.only = placement.holdSettings(selection.only, mf.Apps, wholeCatalog, owners)
	if selection.only != nil || len(selection.filter) > 0 {
		mf.Verify = selection.checks(mf.Verify, wholeCatalog)
	}
	defer func() {
		if v, ok := result.(*VerifyResult); ok && v != nil {
			verifyPortable(v, mf, placementCatalog, flags.RestoreFilter, flags.NoRestore, emitter)
			v.Warnings = append(v.Warnings, restoreFilterWarnings(flags.RestoreFilter, wholeCatalog)...)
			v.Summary = summarizeVerifyItems(v.Results)
			emitter.EmitSummary("verify", v.Summary.Total, v.Summary.Pass, v.Summary.Skipped, v.Summary.Fail)
		}
	}()
	if placement != nil || len(placementWarnings) > 0 {
		if placement == nil {
			placement = &hostPlacement{goos: placementGOOS()}
		}
		placement.warnings = append(placement.warnings, placementWarnings...)
		placement.emit(emitter, "verify")
		defer func() { placement.decorate(result) }()
	}
	if currentValidationMode != nil {
		matchedModules, _, _, validationDriver := validationDriverModuleOwnership(catalog, mf)
		if !validationDriver {
			matchedModules = modules.MatchModulesForAppsIncludingInstall(catalog, mf.Apps)
		}
		instances, instanceErr := validationDiscoverCommandInstances(matchedModules, mf.Apps)
		if instanceErr != nil {
			return nil, validationPreflightFailureEnvelope(currentValidationSession, "instances", "instance-discovery")
		}
		if validationErr := preflightActiveValidationCommand(validationProductionModulePreflight{
			Catalog: catalog, Modules: matchedModules, Manifest: mf,
			PortableRoot: validationManifestPortableRoot(flags.Manifest),
			ConfigPlans:  validationConfigPlansFromManifest(mf), Instances: instances,
			SandboxTargets: []validationProductionSandboxTarget{validationSandboxTarget("manifest.input", flags.Manifest)},
		}); validationErr != nil {
			return nil, validationErr
		}
	}

	// --- 2a. Realizer path (whole-set, e.g. Nix on linux/darwin) ---
	// On Windows newRealizerFn returns ErrNoRealizer and control falls through to
	// the winget driver detect loop below, byte-identical to prior behavior.
	if rz, rerr := newRealizerFn(); rerr == nil {
		side, laneApps, warnings := resolveLinuxSideLanes(mf.Apps, nil, placementCatalog)
		flags.sideLanes = side
		brewApps, unsupportedApps, restApps := partitionRealizerLanes(laneApps, hostOSFn())
		brewDrv := resolveReadOnlyBrewDriver(len(brewApps) > 0, emitter)
		unavailable, setupWarnings := readOnlyNixUnavailable(restApps, emitter)
		flags.nixUnavailable = unavailable
		warnings = append(warnings, setupWarnings...)
		rzMf := *mf
		rzMf.Apps = restApps
		result, runErr := runVerifyRealizer(flags, &rzMf, rz, emitter, brewApps, brewDrv, unsupportedApps)
		annotateVerifyPackageDrivers(result, restApps, brewApps, rz.Name())
		appendCommandWarnings(result, warnings)
		return result, runErr
	}

	// --- 3. Emit phase event (first event in stream per event-contract.md) ---
	emitter.EmitPhase("verify")

	overrides, setupWarnings := packageDriverReadOnlyOverrides(mf, emitter)
	lanes, routed, derr := resolvePackageDriverLanesWithOverrides(mf.Apps, overrides)
	if derr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, derr.Error())
	}
	warnings := append(setupWarnings, possibleDuplicatePackageWarnings(routed)...)
	detections := detectPackageDriverLanes(lanes)
	inventory := readARPInventoryFn()
	routedByIndex := make(map[int]*routedDriverApp, len(routed))
	for _, route := range routed {
		routedByIndex[route.index] = route
	}

	var results []VerifyItem

	mac := newMacLook()
	for appIndex, app := range mf.Apps {
		route, ok := routedByIndex[appIndex]
		if !ok {
			// No Windows ref and no manual verifyPath — skip silently.
			continue
		}

		if route.isManual {
			expanded, exists, _, verifyPathErr := lookForManualApp(app, false, mac)
			if verifyPathErr != nil {
				return nil, validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", verifyPathErr)
			}
			item := VerifyItem{
				Type:   "app",
				ID:     app.ID,
				Driver: "manual",
				Name:   app.DisplayName,
			}
			if exists {
				item.Status = "pass"
				item.Message = fmt.Sprintf("Verified at %s", expanded)
				emitter.EmitItem(app.ID, "manual", "present", "", item.Message, app.DisplayName)
			} else {
				item.Status = "fail"
				item.Reason = driver.ReasonMissing
				item.Message = fmt.Sprintf("Missing at %s", expanded)
				emitter.EmitItem(app.ID, "manual", "failed", driver.ReasonMissing, item.Message, app.DisplayName)
			}
			results = append(results, item)
			continue
		}
		ref := route.ref
		itemName := resolveItemDisplayName("", app, ref)
		item := VerifyItem{
			Type:   "app",
			ID:     app.ID,
			Ref:    ref,
			Driver: route.driverName,
			Name:   itemName,
		}

		if route.err != nil || route.drv == nil {
			item.Status = driver.StatusSkipped
			item.Reason = laneSkipReason(route.err)
			item.Message = route.err.Error()
			emitter.EmitPackage(ref, route.driverName, driver.StatusSkipped, item.Reason, item.Message, itemName)
			results = append(results, item)
			continue
		}

		detection := detections[route.laneKey]
		var installed bool
		var displayName string
		var installedVersion string // best-effort; only the batch path exposes it
		var detectErr error
		if detection.err != nil {
			detectErr = detection.err
		} else if detection.batchUsed {
			if br, ok := detection.results[ref]; ok {
				installed = br.Installed
				displayName = br.DisplayName
				installedVersion = br.Version
				detectErr = br.Err
			}
		} else if sourceDriver, ok := route.drv.(driver.SourceDriver); ok && route.source != "" {
			installed, displayName, detectErr = sourceDriver.DetectSource(ref, route.source)
		} else {
			installed, displayName, detectErr = route.drv.Detect(ref)
		}

		if displayName != "" {
			itemName = displayName
			item.Name = displayName
		}

		presence := observeAppPresence(installed, installedVersion, app, inventory)
		if detectErr != nil {
			// Infrastructure error (e.g. package-manager database unavailable).
			// It is not evidence that the package itself is missing.
			item.Status = "fail"
			item.Reason = driver.ReasonInstallFailed
			item.Message = detectErr.Error()
			emitter.EmitPackage(ref, route.driverName, "failed", driver.ReasonInstallFailed, item.Message, itemName)
		} else if presence.Present && item.reportVersionDrift(presence.Version, app.Version) {
			emitter.EmitPackage(ref, route.driverName, "failed", item.Reason, item.Message, itemName)
		} else if presence.Present {
			item.Status = "pass"
			item.Version = presence.Version
			emitter.EmitPackage(ref, route.driverName, "present", "", "Verified installed", itemName)
		} else {
			item.Status = "fail"
			item.Reason = driver.ReasonMissing
			item.Message = "Missing - not installed"
			emitter.EmitPackage(ref, route.driverName, "failed", driver.ReasonMissing, item.Message, itemName)
		}

		results = append(results, item)
	}

	// --- 4. Run manifest verify entries through verifier dispatcher ---
	manifestResults, verifyErr := manifestVerifies(mf.Verify, flags)
	if verifyErr != nil {
		return nil, verifyErr
	}
	results = append(results, manifestResults...)

	configResults, configErr := verifyCapturedConfigurations(flags, mf, emitter)
	if configErr != nil {
		return nil, configErr
	}
	results = append(results, configResults...)
	summary := summarizeVerifyItems(results)

	return &VerifyResult{
		Manifest: VerifyManifestRef{
			Path: flags.Manifest,
			Name: mf.Name,
			Hash: mf.Hash,
		},
		Summary:  summary,
		Results:  results,
		Warnings: warnings,
	}, nil
}

// annotateVerifyPackageDrivers adds result metadata at the RunVerify boundary
// without changing the established Nix+Brew realizer orchestration or event
// stream. Non-package verifier and home-manager items remain unqualified.
func annotateVerifyPackageDrivers(raw interface{}, realizerApps, brewApps []manifest.App, realizerDriver string) {
	result, ok := raw.(*VerifyResult)
	if !ok || result == nil {
		return
	}

	driverByID := make(map[string]string, len(realizerApps)+len(brewApps))
	for _, app := range realizerApps {
		switch {
		case installedByHand(app, hostOSFn()):
			driverByID[app.ID] = "manual"
		case app.Refs[hostOSFn()] != "":
			driverByID[app.ID] = realizerDriver
		}
	}
	for _, app := range brewApps {
		driverByID[app.ID] = "brew"
	}

	for i := range result.Results {
		item := &result.Results[i]
		if item.Type == "app" && item.Driver == "" {
			item.Driver = driverByID[item.ID]
		}
	}
}

// ---------------------------------------------------------------------------
// Shared helpers (also used by apply.go, plan.go)
// ---------------------------------------------------------------------------

// loadManifest reads, JSONC-strips, and parses the manifest at path. It
// returns a structured *envelope.Error when the file is missing or malformed
// so the caller can surface a stable error code in the JSON envelope.
func loadManifest(path string) (*manifest.Manifest, *envelope.Error) {
	return loadManifestFor(path, placementGOOS())
}

// loadManifestFor is loadManifest for the system host. An empty host keeps what a
// file from another system can use only on its own.
func loadManifestFor(path, host string) (*manifest.Manifest, *envelope.Error) {
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
		return nil, envelope.NewError(
			envelope.ErrManifestNotFound,
			"The specified manifest file does not exist.",
		).WithDetail(map[string]string{"path": path}).
			WithRemediation("Check the file path and ensure the manifest exists.")
	}

	// Capture bundles are valid baselines anywhere the shared command loader is
	// used, while authored manifest files retain their ordinary validation.
	mf, err := manifest.LoadManifestOrBundle(path)
	return finishManifestLoad(path, host, bundle.IsBundle(path), mf, err)
}

// loadValidationCommandManifest is reserved for the rebuild/verify validation
// entrypoints. Shared commands such as export-config must always retain normal
// authored-manifest validation, even while validation mode is active.
func loadValidationCommandManifest(path string) (*manifest.Manifest, *envelope.Error) {
	return loadCommandInput(path, nil)
}
func loadCommandInput(path string, bundleOS *string) (*manifest.Manifest, *envelope.Error) {
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
		return nil, envelope.NewError(
			envelope.ErrManifestNotFound,
			"The specified manifest file does not exist.",
		).WithDetail(map[string]string{"path": path}).
			WithRemediation("Check the file path and ensure the manifest exists.")
	}
	var mf *manifest.Manifest
	var err error
	if currentValidationMode != nil && strings.EqualFold(currentValidationMode.Descriptor().Inventory.Driver, "validation") {
		inventory := currentValidationMode.Descriptor().Inventory
		mf, err = manifest.LoadProjectedManifestForValidationCapture(path, manifest.App{
			ID: inventory.AppID, Refs: map[string]string{"windows": inventory.Ref},
			Driver: inventory.Driver, Source: inventory.Source, DisplayName: inventory.DisplayName,
		})
	} else if bundleOS != nil {
		mf, err = manifest.LoadExtractedCapture(path, *bundleOS)
	} else {
		mf, err = manifest.LoadManifestOrBundle(path)
	}
	return finishManifestLoad(path, placementGOOS(), bundleOS != nil || bundle.IsBundle(path), mf, err)
}

// saveNotUnpacked gives the error for a person when a save is locked, damaged or over the limits, when two of its
// entries are one file that Endstate reads, or when this computer has no room for it or for one of its
// names, and nil for any other err.
func saveNotUnpacked(path string, err error) *envelope.Error {
	refused := (*bundle.NameError)(nil)
	switch {
	case errors.Is(err, lockedsave.ErrLocked):
		return saveLockedError(path)
	case errors.As(err, &refused):
		other := "a shorter name"
		if refused.Reason == bundle.NameNotOnWindows {
			other = "another name"
		}
		return envelope.NewError(envelope.ErrInternalError, refused.Error()).
			WithDetail(map[string]string{"path": path, "reason": refused.Reason, "name": refused.Name}).
			WithRemediation("Give the file " + other + " on the computer where the save was made, and save it again.")
	case errors.Is(err, bundle.ErrNoSpace):
		return envelope.NewError(envelope.ErrInternalError, "There is not enough free space to unpack this save.").
			WithDetail(map[string]string{"path": path, "reason": "not_enough_space", "error": err.Error()}).
			WithRemediation("Free some space on the disk with the folder " + bundle.UnpackPlace() + ", then try again.")
	case errors.Is(err, manifest.ErrBundleDamaged):
		return envelope.NewError(envelope.ErrManifestParseError, "Endstate cannot read this save.").
			WithDetail(map[string]string{"path": path, "error": err.Error()}).
			WithRemediation("Use another copy of the save, or make a new one.")
	case errors.Is(err, manifest.ErrBundleEntries):
		return envelope.NewError(envelope.ErrManifestValidationError,
			"The setup file holds two entries for its manifest or for its metadata.").
			WithDetail(map[string]string{"path": path, "error": err.Error()}).
			WithRemediation("Create the setup file again, so that it holds one of each.")
	}
	return nil
}

// finishManifestLoad gives the setup, or why it cannot be read. save says that it comes from an archive:
// a person does not write that one, so the advice is about the save and not about its text.
func finishManifestLoad(path, host string, save bool, mf *manifest.Manifest, err error) (*manifest.Manifest, *envelope.Error) {
	if err != nil {
		if refused := saveNotUnpacked(path, err); refused != nil {
			return nil, refused
		}
		if save {
			code := envelope.ErrManifestParseError
			if errors.Is(err, manifest.ErrValidation) {
				code = envelope.ErrManifestValidationError
			}
			return nil, envelope.NewError(code, "Endstate cannot read this save.").
				WithDetail(map[string]string{"path": path, "error": err.Error()}).
				WithRemediation("Use another copy of the save, or make a new one.")
		}
		if errors.Is(err, manifest.ErrValidation) {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				"The manifest contains an unsupported or invalid app declaration.",
			).WithDetail(map[string]string{"path": path, "error": err.Error()}).
				WithRemediation("Correct the manifest validation error and try again.")
		}
		return nil, envelope.NewError(
			envelope.ErrManifestParseError,
			"Failed to parse the manifest file.",
		).WithDetail(map[string]string{"path": path, "error": err.Error()}).
			WithRemediation("Ensure the manifest is valid JSONC.")
	}

	projectTransfer(mf, host)
	noteCopies(mf)
	noteNames(mf)
	return mf, nil
}

// resolveAppRef returns the package ref for an app on the host platform via the
// shared manifest.ResolveRef resolver.
func resolveAppRef(app manifest.App) string {
	return manifest.ResolveRef(app, hostOSFn())
}

// buildRunID constructs the run identifier that a command uses for its
// events, backups and journals: <command>-<envelope.RunStamp>. It carries no
// host name, because a capture can be shared with another person.
func buildRunID(command string) string {
	return command + "-" + envelope.RunStamp(time.Now())
}
