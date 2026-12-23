// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// stringPtr returns a pointer to s.
func stringPtr(s string) *string { return &s }

// expandVerifyPath expands Windows-style %VAR% and Go-style $VAR environment
// variables in a verify path. Uses the same expansion as the restore module.
func expandVerifyPath(p string) string {
	if config.IsEngineCoordinatePath(p) {
		resolved, err := config.ResolveHostEnginePath(p)
		if err != nil {
			return ""
		}
		return resolved
	}
	expanded := config.ExpandEnvVars(p)
	expanded = os.ExpandEnv(expanded)
	return expanded
}

// checkVerifyPath expands environment variables in verifyPath and checks if
// the resulting filesystem path exists.
func checkVerifyPath(verifyPath string) (expanded string, exists bool) {
	expanded = expandVerifyPath(verifyPath)
	_, err := os.Stat(expanded)
	return expanded, err == nil
}

var manualVerifyStatNative = os.Stat

func checkVerifyPathWithValidation(verifyPath string, context *validationmode.Context) (display string, exists bool, err error) {
	if context == nil {
		display, exists = checkVerifyPath(verifyPath)
		return display, exists, nil
	}
	resolved, err := context.ResolveHostPath(verifyPath, validationmode.HostPathPolicy{})
	if err != nil {
		return verifyPath, false, err
	}
	if err := context.ValidateSandboxPath(resolved); err != nil {
		return verifyPath, false, err
	}
	_, statErr := manualVerifyStatNative(resolved)
	return verifyPath, statErr == nil, nil
}

// manualPathOnShare expands the verify path of a manual app and reports whether it
// is on a network share. `plan` and a dry run do not look there, because a look
// contacts the server. A validation run confines the path itself.
func manualPathOnShare(verifyPath string) (expanded string, onShare bool) {
	if currentValidationMode != nil {
		return verifyPath, false
	}
	expanded = expandVerifyPath(verifyPath)
	return expanded, safepath.NetworkShare(expanded) != ""
}

func networkPathNotCheckedMessage(path string) string {
	return "Not checked, because it is on a network share: " + path
}

// planManualApp returns the plan row of a manual app and emits its item event.
// The run looks at the verify path; a dry run leaves one on a network share.
func planManualApp(app manifest.App, name string, dryRun bool, emitter *events.Emitter) (ApplyAction, *envelope.Error) {
	action := ApplyAction{ID: app.ID, Driver: "manual", Name: name, Manual: app.Manual}
	if path, onShare := manualPathOnShare(app.Manual.VerifyPath); dryRun && onShare {
		action.Status, action.Reason, action.Message = driver.StatusSkipped, restore.ReasonNetworkPathNotChecked, networkPathNotCheckedMessage(path)
	} else {
		expanded, exists, err := checkVerifyPathWithValidation(app.Manual.VerifyPath, currentValidationMode)
		if err != nil {
			return ApplyAction{}, validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", err)
		}
		if exists {
			action.Status, action.Reason, action.Message = driver.StatusPresent, driver.ReasonAlreadyInstalled, "Verified at "+expanded
			action.Manual = nil
		} else {
			action.Status, action.Reason, action.Message = "to_install", "manual_required", "Not found at "+expanded
		}
	}
	emitter.EmitItem(app.ID, "manual", action.Status, action.Reason, action.Message, name)
	return action, nil
}

// resolveModuleDisplayName returns a human-readable display name for a module.
// Resolution order: (1) DisplayName field, (2) short ID with "apps." prefix stripped.
func resolveModuleDisplayName(mod *modules.Module) string {
	if mod.DisplayName != "" {
		return mod.DisplayName
	}
	return strings.TrimPrefix(mod.ID, "apps.")
}

// ApplyFlags holds the parsed CLI flags for the apply command.
type ApplyFlags struct {
	bundleOS *string
	Choices  string
	// Manifest is the path to the .jsonc manifest file.
	Manifest string
	// DryRun previews the plan without making any changes.
	DryRun bool
	// EnableRestore enables configuration restore operations during apply.
	EnableRestore bool
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
	// Export is the path to the export directory for Model B source resolution.
	Export string
	// RestoreFilter limits restore to entries matching specific module IDs
	// (comma-separated).
	RestoreFilter string
	// RestoreTargets contains repeatable capture-to-target mappings. Command
	// orchestration validates these against generation-aware capture IDs.
	RestoreTargets []string
	// Prune enables convergence: after install, remove installed-but-undeclared
	// packages ("drift") from the engine-managed set. Realizer-only; per-package
	// drivers refuse with CONVERGENCE_UNSUPPORTED.
	Prune bool
	// Confirm authorizes the destructive prune. Without it, --prune refuses
	// (unless --dry-run, which only previews).
	Confirm bool
	// Repin enables version convergence: reinstall a declared App.Version over an
	// already-installed drifted version. Supported by version-aware package
	// drivers; requires --confirm (unless --dry-run). The Nix realizer ignores it.
	Repin bool
	// BootstrapBackends (--bootstrap-backends) authorizes the engine to install an
	// absent package backend (Nix, Homebrew, or Chocolatey where supported) via
	// its official installer. Consent for the backend-bootstrap pre-step.
	BootstrapBackends bool
	// NoBootstrap (--no-bootstrap) forces the backend-bootstrap pre-step to skip an
	// absent backend's lane rather than install it. Takes precedence over
	// BootstrapBackends.
	NoBootstrap bool
	// Only limits the run to the comma-separated list of manifest app IDs. When
	// non-empty, filtering happens before planning so every downstream stage
	// (plan, drivers, config-module expansion, restore scoping, verify, events,
	// summary counts) sees only the selected apps. Incompatible with --prune.
	Only string
	// validationRebuild is set only by RunRebuild. It admits the private,
	// descriptor-bound validation manifest without widening ordinary apply or
	// any other shared manifest consumer.
	validationRebuild bool

	// Prepared command-scoped restore facts are carried into alternate backend
	// paths without reloading or renormalizing the manifest/catalog.
	configRestoreRuntime  *configRestoreRuntime
	configRestoreRepoRoot string
	configRestoreBrewErr  error
	// homeLeftOut records that the restore filter left out the homeManager
	// configuration of the manifest.
	homeLeftOut bool
	// sideLanes carries the Linux Flatpak lane and host-provided apps that
	// RunApply split off before the realizer runners.
	sideLanes sideLanes
}

// parseOnlyIDs normalises the --only value into a deduplicated set of app IDs.
// Blank entries (e.g. leading/trailing commas) are dropped. Returns nil when
// the flag is empty (feature disabled, unchanged behaviour).
func parseOnlyIDs(only string) []string {
	if only == "" {
		return nil
	}
	parts := strings.Split(only, ",")
	seen := make(map[string]bool, len(parts))
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// filterAppsByOnly returns the subset of apps whose ID is in the allowSet, and
// a slice of IDs from allowSet that matched nothing (unknown IDs).
func filterAppsByOnly(apps []manifest.App, allowSet []string) (filtered []manifest.App, unknown []string) {
	allow := make(map[string]bool, len(allowSet))
	for _, id := range allowSet {
		allow[id] = true
	}
	matched := make(map[string]bool, len(allowSet))
	for _, app := range apps {
		if allow[app.ID] {
			filtered = append(filtered, app)
			matched[app.ID] = true
		}
	}
	for _, id := range allowSet {
		if !matched[id] {
			unknown = append(unknown, id)
		}
	}
	return filtered, unknown
}

// validateOnly checks the --only flag value against the (fully-synthesized)
// manifest app set and returns the filtered []manifest.App plus a validation
// error if any IDs are unknown, the selection is empty, --only is combined with
// --prune, or an app has an id that --only cannot name. An id selects every app
// with exactly that id and no other. Returns (nil, nil) when --only was not provided (empty string),
// indicating the feature is disabled.
//
// IMPORTANT: mf.Apps must already include synthesized apps from
// SynthesizeAppsFromModules before this function is called, so that module-
// derived manual apps are selectable/filterable just like regular apps.
func validateOnly(flags ApplyFlags, mf *manifest.Manifest) ([]manifest.App, *envelope.Error) {
	// Feature disabled: --only not provided.
	if flags.Only == "" {
		return nil, nil
	}

	// Guard: --only + --prune is invalid. Prune converges to the EXACT manifest
	// set; pruning against a deliberate subset would classify every unselected app
	// as drift. Check before parsing so the error surfaces even for blank --only.
	if flags.Prune {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only and --prune cannot be combined: --prune converges to the exact manifest set, which conflicts with a deliberate subset selection").
			WithRemediation("Remove --prune when using --only, or omit --only to converge the full manifest.")
	}

	ids := parseOnlyIDs(flags.Only)

	// Empty selection after normalisation (e.g. --only "  ,  ").
	if len(ids) == 0 {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only requires at least one app id; the provided value is empty after normalisation").
			WithRemediation("Provide one or more comma-separated app ids, e.g. --only git,vscode.")
	}

	for i, app := range mf.Apps {
		if app.ID == "" || strings.TrimSpace(app.ID) != app.ID || strings.Contains(app.ID, ",") {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				fmt.Sprintf("--only cannot name app entry %d of the manifest, whose id is %q", i+1, app.ID)).
				WithRemediation("Give each app of the manifest an id without a comma and without spaces around it, or run without --only.")
		}
	}

	filtered, unknown := filterAppsByOnly(mf.Apps, ids)

	if len(unknown) > 0 {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			fmt.Sprintf("--only references app ids not found in the manifest: %s", strings.Join(unknown, ", "))).
			WithRemediation("Check spelling and ensure the ids match the 'id' field of apps declared in the manifest.")
	}

	if len(filtered) == 0 {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only produced an empty app selection; no apps would be processed").
			WithRemediation("Provide ids that match at least one app declared in the manifest.")
	}

	return filtered, nil
}

// RestoreModuleRef identifies a config module available for restore, including
// a human-readable display name resolved from the module catalog.
type RestoreModuleRef struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// EntryCount is how many of the manifest's restore entries resolved to this
	// module. Always > 0: a module with no resolved entries is omitted rather
	// than reported as empty, so membership and count cannot disagree.
	EntryCount int `json:"entryCount"`
}

// ApplyResult is the data payload for the apply command JSON envelope.
// Shape matches docs/contracts/cli-json-contract.md section "Command: apply".
type ApplyResult struct {
	StateRunID              string              `json:"stateRunId,omitempty"`
	Outcome                 string              `json:"outcome,omitempty"`
	Settings                []portable.Result   `json:"settings,omitempty"`
	DryRun                  bool                `json:"dryRun"`
	Manifest                ApplyManifestRef    `json:"manifest"`
	Summary                 ApplySummary        `json:"summary"`
	Actions                 []ApplyAction       `json:"actions"`
	ConfigModuleMap         map[string]string   `json:"configModuleMap,omitempty"`
	PackageModuleMap        map[string][]string `json:"packageModuleMap,omitempty"`
	Warnings                []CommandWarning    `json:"warnings,omitempty"`
	RestoreModulesAvailable []RestoreModuleRef  `json:"restoreModulesAvailable,omitempty"`
	// RestoreEntries lists what a restore of this manifest can write.
	RestoreEntries []RestoreEntryRow `json:"restoreEntries,omitempty"`
	// Pruned lists the engine-managed element names removed by --prune
	// convergence (or, on --dry-run, that would be removed). Omitted when empty.
	Pruned []string `json:"pruned,omitempty"`
	// HomeManager reports the home-manager configuration stage (realizer-only,
	// --enable-restore). It carries the flakeref the engine activated (or, on
	// --dry-run, WOULD activate) and whether that flakeref was engine-generated
	// from a homeManager.config (vs a direct homeManager.flake). Omitted when no
	// config stage ran.
	HomeManager *ApplyHomeManager `json:"homeManager,omitempty"`
	*ConfigResultFields
}

// ApplyHomeManager surfaces the home-manager configuration stage in the apply
// result. For a homeManager.config input, Flake is the engine-generated,
// inspectable wrapper flakeref (`<dir>#<name>`) and Generated is true; for a
// direct homeManager.flake it is that flakeref and Generated is false. Activated
// is false on --dry-run (revealed but not activated).
type ApplyHomeManager struct {
	Flake           string                      `json:"flake"`
	Generated       bool                        `json:"generated"`
	Activated       bool                        `json:"activated"`
	OwnershipAction *HomeManagerOwnershipAction `json:"ownershipAction,omitempty"`
}

// HomeManagerOwnershipAction tells clients why generated settings were not
// activated and gives the existing Home Manager owner an inspectable module to
// import. Endstate never edits or silently replaces that owner's source graph.
type HomeManagerOwnershipAction struct {
	Owner            string `json:"owner"`
	Action           string `json:"action"`
	Required         bool   `json:"required"`
	ActiveGeneration int    `json:"activeGeneration,omitempty"`
	ModulePath       string `json:"modulePath"`
	Message          string `json:"message"`
}

// ApplyManifestRef identifies the manifest used for the apply run.
type ApplyManifestRef struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// applyOutcome says whether an apply reached the requested state. A skip the
// person chose (restore left off, an app excluded in the choices) is the
// requested state, not a gap, so it keeps the run complete. A warning that only
// advises, such as a PATH note after the packages installed, never lowers it.
// leftOut holds the modules of the apps that the choices excluded, and arriving those
// of the apps that a dry run would install.
func applyOutcome(v *ApplyResult, leftOut, arriving map[string]bool, dryRun, failed bool) string {
	outcome := "complete"
	if dryRun {
		outcome = "preview"
	}
	for _, item := range v.Actions {
		if item.Status == driver.StatusSkipped && item.Reason != modules.ReasonExcluded {
			outcome = "partial"
		}
	}
	for _, item := range v.Settings {
		if item.Status == "failed" || item.Status == "skipped" && item.Reason != settingRestoreDisabled {
			outcome = "partial"
		}
	}
	if v.ConfigResultFields != nil {
		for _, set := range v.ConfigResolutions {
			if !configSetAsRequested(set, leftOut, arriving) {
				outcome = "partial"
			}
		}
	}
	for _, w := range v.Warnings {
		switch w.Code {
		case WarningConfigNotCarried, WarningSourceInventoryUnmapped, planner.ReasonRecoveryRequired.String(), "profile_path_unavailable", "profile_path_conflict":
			outcome = "partial"
		}
	}
	if v.Summary.Failed != 0 || failed {
		outcome = "partial"
	}
	return outcome
}

// configSetAsRequested says whether a config set holds what the person asked for: the
// run restored it, a preview would, it already matched, or the person left it out. A
// module restore gives no reason when its files match, except optional ones that the
// bundle does not hold. A preview cannot find an app yet that the same run installs.
func configSetAsRequested(set planner.ConfigResolution, leftOut, arriving map[string]bool) bool {
	switch set.Status {
	case planner.StatusPlanned, planner.StatusRestored:
		return true
	case planner.StatusSkipped:
		if leftOut[set.ModuleID] || set.Reason == nil {
			return true
		}
		switch *set.Reason {
		case planner.ReasonAlreadyUpToDate, planner.ReasonRestoreFiltered, planner.ReasonRestoreNotEnabled:
			return true
		case planner.ReasonTargetNotDetected:
			return arriving[set.ModuleID]
		}
	}
	return false
}

// arrivingModules returns the modules that own an app which the plan would install. It
// matches them as the package evidence of the live run does. A manual app does not count,
// because the person installs it.
func arrivingModules(actions []ApplyAction, apps []manifest.App, catalog map[string]*modules.Module) map[string]bool {
	installs := map[string]bool{}
	for _, action := range actions {
		installs[action.ID] = installs[action.ID] || action.Status == "to_install" && action.Reason != "manual_required"
	}
	arriving := map[string]bool{}
	for _, app := range apps {
		if !installs[app.ID] {
			continue
		}
		for id, module := range catalog {
			if _, _, matched := matchedPackageRef(module, app); matched {
				arriving[id] = true
			}
		}
	}
	return arriving
}

// ApplySummary aggregates outcome counts for the apply run.
type ApplySummary struct {
	Total   int `json:"total"`
	Success int `json:"success"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// ApplyAction records the planned or executed action for a single app entry.
type ApplyAction struct {
	AddedOnFailure bool                `json:"addedOnFailure,omitempty"`
	ID             string              `json:"id"`
	Ref            *string             `json:"ref"`
	Driver         string              `json:"driver"`
	Source         string              `json:"source,omitempty"`
	OtherSource    string              `json:"otherSource,omitempty"` // the source when it is not the standard one of the driver
	Name           string              `json:"name,omitempty"`
	Status         string              `json:"status"`
	Reason         string              `json:"reason,omitempty"`
	Message        string              `json:"message,omitempty"`
	Version        string              `json:"version,omitempty"` // installed version (best-effort; backend-provided), or the requested one of a package that is not there
	RebootRequired bool                `json:"rebootRequired,omitempty"`
	Manual         *manifest.ManualApp `json:"manual"`
	// Mapping is set when the catalogue gave the app its install on this OS.
	Mapping *PlatformMapping `json:"mapping,omitempty"`
	// WasPresent distinguishes a version convergence of an existing package from
	// a newly added package. It is internal generation/rollback provenance only.
	WasPresent bool `json:"-"`
	// Copy is manifest.App.Copy of the app that provides this one.
	Copy       manifest.InstalledCopy    `json:"-"`
	Resolution *realizer.InputResolution `json:"-"`
}

// isThere reports that the app is on the computer after the install step, or with
// ahead that it will be.
func (a ApplyAction) isThere(ahead bool) bool {
	return a.Status == driver.StatusInstalled || a.Status == driver.StatusPresent || a.AddedOnFailure || ahead && a.Status == "to_install"
}

// RunApply executes the apply command with the provided flags.
//
// The algorithm mirrors Invoke-ApplyCore and Invoke-VerifyCore from
// bin/endstate.ps1 and follows three phases:
//
// Phase 1 — Plan
//   - Load manifest.
//   - Detect each app via winget.
//   - Build actions list: status "present" or "to_install".
//   - Emit PhaseEvent("plan"), ItemEvents, SummaryEvent("plan").
//
// Phase 2 — Apply (skipped when DryRun is true)
//   - For each "to_install" action, install via winget.
//   - Emit PhaseEvent("apply"), ItemEvents (installing → result), SummaryEvent("apply").
//
// Phase 3 — Verify (skipped when DryRun is true)
//   - Re-detect all apps with a fresh winget query.
//   - Emit PhaseEvent("verify"), ItemEvents, SummaryEvent("verify").
//
// EnableRestore opts into configuration restore after package installation and
// immediately before verification.
func RunApply(flags ApplyFlags) (interface{}, *envelope.Error) {
	return answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runApply(notes, flags) })
}

func runApply(notes *commandNotes, flags ApplyFlags) (result interface{}, envErr *envelope.Error) {
	runID := buildRunID("apply")
	emitter := newApplyEmitterFn(runID, flags.Events == "jsonl")
	if validationErr := preflightActiveValidationSandboxPaths(validationSandboxTarget("manifest.input", flags.Manifest)); validationErr != nil {
		return nil, validationErr
	}

	// EnableRestore is handled after the install phase (before verify).

	// ----------------------------------------------------------------
	// Phase 1: Plan
	// ----------------------------------------------------------------

	var mf *manifest.Manifest
	var envelopeErr *envelope.Error
	if flags.validationRebuild {
		mf, envelopeErr = loadCommandInput(flags.Manifest, flags.bundleOS)
	} else {
		mf, envelopeErr = loadManifest(flags.Manifest)
	}
	if envelopeErr != nil {
		return nil, envelopeErr
	}
	if validationErr := preflightValidationManifest(mf); validationErr != nil {
		return nil, validationErr
	}
	declaredHome := mf.HomeManager
	flags.homeLeftOut = leaveOutHomeManager(mf, flags.RestoreFilter)
	if !flags.DryRun && currentValidationMode == nil {
		unlock, e := lockMachineState()
		if e != nil {
			return nil, e
		}
		defer unlock()
	}
	if flags.Prune && mf.AdditiveOnly {
		return nil, envelope.NewError(envelope.ErrConvergenceUnsupported, "An incomplete capture cannot authorize package removals.")
	}
	repoRoot := resolveRepoRootFn()
	// A manifest captured on another OS carries that OS's config entries;
	// project them for this host before the restore inputs are built.
	var placementCatalog map[string]*modules.Module
	var placementWarnings []CommandWarning
	if flags.Choices != "" || len(mf.Settings) > 0 || needsHostConfigProjection(mf) || needsHostResolution(mf, placementGOOS(), flags.Only == "") {
		placementCatalog = hostCatalog(nil, repoRoot)
	}
	if needsHostConfigProjection(mf) {
		placementWarnings = projectHostConfig(mf, placementCatalog)
	}
	configRuntime, configInputErr := newConfigRestoreRuntime(configRestoreBuildRequest{
		Manifest:       mf,
		ManifestPath:   flags.Manifest,
		RepoRoot:       repoRoot,
		RestoreFilter:  flags.RestoreFilter,
		RestoreTargets: flags.RestoreTargets,
		Export:         flags.Export,
		Catalog:        placementCatalog,
	})
	if configInputErr != nil {
		return nil, configInputErr
	}
	configRuntime.notes = notes
	if flags.EnableRestore {
		notes.add(configRuntime.inputs.selection.leftOutWarnings(mf.Restore)...)
	}
	flags.configRestoreRuntime = configRuntime
	flags.configRestoreRepoRoot = repoRoot

	// Load the module catalog once; it is used for synthesis (pre-filter) and
	// for module matching (post-filter). Non-fatal if unavailable.
	var catalog map[string]*modules.Module
	if len(configRuntime.inputs.generationSources) > 0 {
		catalog = configRuntime.catalog.ModuleCatalog()
	} else if placementCatalog != nil {
		catalog = modules.FilterCatalogForPlatform(placementCatalog, captureGOOSFn())
	} else if repoRoot != "" {
		if cat, catalogErr := loadModuleCatalogFn(repoRoot); catalogErr == nil && len(cat) > 0 {
			catalog = cat
		}
	}

	// Phase 1a: Synthesis — MUST run before --only so that module-derived manual
	// apps (pathExists synthesized entries) are part of the selectable/filterable
	// app set. validateOnly then sees the fully-expanded list.
	if catalog != nil {
		modules.SynthesizeAppsFromModules(mf, catalog)
	}

	// Phase 1b: --only filter — validate and filter against the fully-expanded
	// app list (including synthesized apps). validateOnly returns the filtered
	// []manifest.App directly — no second filterAppsByOnly call needed.
	if flags.Only != "" {
		filtered, onlyErr := validateOnly(flags, mf)
		if onlyErr != nil {
			return nil, onlyErr
		}
		mfCopy := *mf
		mfCopy.Apps = filtered
		mfCopy.Settings = selectedSettings(filtered, mf.Settings)
		mf = &mfCopy
	}

	// Phase 1b': Place apps on this OS. An app without a ref for this host
	// takes its install from the catalogue, or is reported skipped. Runs after
	// --only so a subset places only the selected apps.
	if needsHostResolution(mf, placementGOOS(), flags.Only == "") {
		placementCatalog = hostCatalog(placementCatalog, repoRoot)
	}
	placement, choiceErr := placeOnHost(mf, placementCatalog, flags.Only == "", flags.Choices, flags.DryRun)
	if choiceErr != nil {
		return nil, choiceErr
	}
	defer func() { describePackages(result, mf.Apps) }() // last, when nothing reads a version as installed any more
	defer func() {
		v, ok := result.(*ApplyResult)
		if !ok || v == nil {
			return
		}
		if !flags.DryRun {
			v.StateRunID = runID
		}
		if envErr == nil {
			envErr = applyPortable(flags, runID, mf, placementCatalog, v)
		}
		v.Warnings = append(v.Warnings, flags.sideLanes.copyWarnings(v.Actions, wrotePreferences(placementCatalog, v.Settings, v.ConfigResultFields), flags.DryRun)...)
		var arriving map[string]bool
		if flags.DryRun {
			arriving = arrivingModules(v.Actions, mf.Apps, catalog)
		}
		failed := envErr != nil || configRuntime.itemFailed || slices.ContainsFunc(notes.warnings, func(w CommandWarning) bool { return w.Code == settingHeld })
		v.Outcome = applyOutcome(v, placement.leftOutModules(), arriving, flags.DryRun, failed)
	}()
	if placement != nil || len(placementWarnings) > 0 {
		if placement == nil {
			placement = &hostPlacement{goos: placementGOOS()}
		}
		placement.warnings = append(placement.warnings, placementWarnings...)
		placement.emit(emitter, "plan")
		defer func() { placement.decorate(result) }()
	}

	// Phase 1c: Module matching — runs AFTER --only so configModuleMap and
	// restoreModulesAvailable are scoped to the filtered app set.
	var configModuleMap map[string]string
	var packageModuleMap map[string][]string
	var matchedModules []*modules.Module
	validationDriver := false
	if flags.validationRebuild {
		matchedModules, configModuleMap, packageModuleMap, validationDriver = validationDriverModuleOwnership(catalog, mf)
	}
	if !validationDriver && catalog != nil {
		matchedModules, configModuleMap, packageModuleMap = matchApplyModuleOwnership(catalog, mf.Apps)
	}
	// restoreModulesAvailable answers "which settings does this profile carry",
	// not "which catalog modules match these apps" — the two diverge sharply
	// (measured 41 vs 8 on a real profile), and the former is what a consumer
	// offering settings to restore actually needs. Scoped from the manifest's
	// restore entries, independent of the module match above.
	//
	// --only still applies: mf.Restore is not filtered by the subset (only
	// mf.Apps is), so the modules matched to the already-filtered app set are
	// passed as the allow-list to keep the offered settings inside the selection.
	var onlyModuleIDs map[string]bool
	if flags.Only != "" {
		onlyModuleIDs = make(map[string]bool, len(matchedModules))
		for _, mod := range matchedModules {
			onlyModuleIDs[mod.ID] = true
		}
	}
	restoreScope := scopeRestoreModules(mf, catalog, onlyModuleIDs)
	if flags.Only != "" {
		scopeConfigRestoreRuntimeForOnly(configRuntime, matchedModules)
	}
	// The list names what the flags leave out as well.
	listed := *mf
	listed.HomeManager = declaredHome
	listCatalog := placementCatalog
	if listCatalog == nil {
		listCatalog = catalog
	}
	restoreRows := hostRestoreRows(&listed, configRuntime.inputs.entryOwners(listCatalog, flags.Manifest, flags.Export),
		newRestoreSelection(configRuntime.inputs, !flags.homeLeftOut))
	defer func() {
		if v, ok := result.(*ApplyResult); ok && v != nil {
			v.RestoreEntries = restoreRows
		}
	}()
	if currentValidationMode != nil {
		instances, instanceErr := validationDiscoverCommandInstances(matchedModules, mf.Apps)
		if instanceErr != nil {
			return nil, validationPreflightFailureEnvelope(currentValidationSession, "instances", "instance-discovery")
		}
		targets := []validationProductionSandboxTarget{validationSandboxTarget("manifest.input", flags.Manifest)}
		options := applyConfigRestoreExecutionOptions(flags, runID, repoRoot, emitter)
		for _, target := range []struct{ coordinate, path string }{
			{"restore.state", options.StateDir}, {"restore.backup", options.BackupDir},
			{"restore.journal", options.JournalLogsDir}, {"restore.export", options.ExportRoot},
		} {
			if target.path != "" {
				targets = append(targets, validationSandboxTarget(target.coordinate, target.path))
			}
		}
		if validationErr := preflightActiveValidationCommand(validationProductionModulePreflight{
			Catalog: catalog, Modules: matchedModules, Manifest: mf,
			PortableRoot: validationManifestPortableRoot(flags.Manifest),
			ConfigPlans:  validationConfigPlansFromManifest(mf), Instances: instances, SandboxTargets: targets,
		}); validationErr != nil {
			return nil, validationErr
		}
	}

	// Platform realizer path (whole-set, e.g. Nix on linux/darwin). When a
	// realizer backend is available, take the whole-set apply path that fans one
	// atomic generation switch into the per-item event stream. On Windows
	// newRealizerFn returns ErrNoRealizer, so control falls through to the winget
	// driver loop below, byte-identical to prior behavior.
	if rz, rerr := newRealizerFn(); rerr == nil {
		// Backend preflight can emit consent. Open the mandatory first phase here;
		// EmitPhase is idempotent, so the selected realizer helper may retain phase
		// ownership for direct-call tests without producing a duplicate.
		emitter.EmitPhase("plan")
		// Two-lane split AT THE REALIZER GATE (not selectBackend, which returns
		// ErrNoBackend on darwin). Partition AFTER SynthesizeAppsFromModules so
		// synthesized manual apps land in the realizer (rest) lane. The realizer
		// receives a shallow manifest copy carrying ONLY restApps — it never sees
		// a brew/`cask:` ref.
		// Linux side lanes split first: Flatpak apps, and apps the host already
		// provides (read-only check), never reach the Nix or Brew lanes.
		var skipped []manifest.App
		if placement != nil {
			skipped = placement.excluded
		}
		outside := filesOutsideRun(configRuntime.inputs.legacyLanes, mf.Apps, skipped, placementCatalog)
		side, laneApps, hostWarnings := resolveLinuxSideLanes(mf.Apps, outside, placementCatalog)
		flags.sideLanes = side
		brewApps, unsupportedApps, restApps := partitionRealizerLanes(laneApps)

		// Backend-bootstrap pre-step IN FRONT of the factory gate, with ONE combined
		// consent over every backend this run needs and lacks. The realizer (Nix) is
		// needed when there is realizer-lane work (restApps) or a home-manager config
		// stage; brew is needed when an app routes to the brew lane. A live apply is
		// mutating, so an absent+consented backend is installed via its official
		// installer and verified before use; dry-run only probes availability. A
		// backend not bootstrappable on the host (brew off
		// darwin, anything on Windows) is filtered out by the pre-step and resolves via
		// the existing factory gate (which no-ops it) unchanged.
		// On macOS a list with only manual apps does not need it. On Linux see below.
		nixNeeded := len(restApps) > 0 || configStageApplies(flags, mf)
		if hostOSFn() != "linux" && !configStageApplies(flags, mf) && !slices.ContainsFunc(restApps, func(app manifest.App) bool { return !isManualHere(app) }) {
			nixNeeded = false
		}
		brewNeeded := len(brewApps) > 0
		needed := make([]bootstrap.Backend, 0, 2)
		if nixNeeded {
			needed = append(needed, bootstrap.BackendNix)
		}
		if brewNeeded {
			needed = append(needed, bootstrap.BackendBrew)
		}
		consent := bootstrapConsent(flags)
		consent.NixPrograms = nixProgramCount(restApps)
		consent.Warn = func(w CommandWarning) { hostWarnings = append(hostWarnings, w) }
		// Manual apps ride the realizer lane when Nix works, but they need no
		// package, so on Linux they never start a setup by themselves.
		mutating := !flags.DryRun
		if hostOSFn() == "linux" && consent.NixPrograms == 0 && !configStageApplies(flags, mf) {
			mutating = false
		}
		avail, berr := bootstrapBackendsFn(needed, mutating, consent, emitter)
		if berr != nil {
			return nil, berr
		}

		// Brew driver resolves only when brew is needed AND available; absent+declined
		// (or a non-darwin host) leaves brewDrv nil → the existing visible-skip path.
		var brewDrv driver.Driver
		if brewNeeded && avail[bootstrap.BackendBrew] {
			if d, derr := newBrewDriverFn(); derr == nil {
				brewDrv = d
			} else {
				flags.configRestoreBrewErr = derr
			}
		}

		// Route on realizer availability. When Nix is needed AND available, the
		// whole-set realizer path runs (byte-identical to today; brew interleaves).
		// When Nix is NOT needed, or is needed but unavailable (declined/failed), the
		// realizer lane is skipped and the brew lane runs standalone — so a declined
		// Nix with a consented brew still installs the brew apps, and the run never
		// aborts with a half-done apply.
		if nixNeeded && avail[bootstrap.BackendNix] {
			rzMf := *mf
			rzMf.Apps = restApps
			result, runErr := runApplyRealizer(flags, &rzMf, rz, emitter, runID, configModuleMap, packageModuleMap, restoreScope, brewApps, brewDrv, unsupportedApps)
			appendCommandWarnings(result, hostWarnings)
			return result, runErr
		}
		result, runErr := runApplyBrewOnly(flags, mf, restApps, brewApps, brewDrv, emitter, runID, configModuleMap, packageModuleMap, restoreScope, unsupportedApps)
		appendCommandWarnings(result, hostWarnings)
		return result, runErr
	}

	return runApplyDriverLanes(flags, mf, emitter, runID, configModuleMap, packageModuleMap, restoreScope)
}

func matchApplyModuleOwnership(catalog map[string]*modules.Module, apps []manifest.App) ([]*modules.Module, map[string]string, map[string][]string) {
	matched := modules.MatchModulesForAppsIncludingInstall(catalog, apps)
	if len(matched) == 0 {
		return nil, nil, nil
	}
	packageMap := buildPackageModuleMap(matched)
	configMatched := modules.MatchModulesForApps(catalog, apps)
	configMap := make(map[string]string, len(configMatched))
	for _, mod := range configMatched {
		if len(mod.Matches.Winget) > 0 {
			for _, wingetRef := range mod.Matches.Winget {
				configMap[wingetRef] = mod.ID
			}
		} else if len(mod.Matches.Chocolatey) == 0 {
			// pathExists-only modules: key by short app ID so the GUI can match.
			shortID := strings.TrimPrefix(mod.ID, "apps.")
			configMap[shortID] = mod.ID
		}
	}
	return matched, configMap, packageMap
}

func scopeConfigRestoreRuntimeForOnly(runtime *configRestoreRuntime, matched []*modules.Module) {
	if runtime == nil {
		return
	}
	allowed := make(map[string]struct{}, len(matched))
	for _, module := range matched {
		if module != nil {
			allowed[module.ID] = struct{}{}
		}
	}
	for index := range runtime.inputs.generationSources {
		source := &runtime.inputs.generationSources[index]
		_, included := allowed[source.source.ModuleID]
		source.selected = source.selected && included
		if !source.selected {
			delete(runtime.inputs.targetMappings, source.source.CaptureID)
		}
	}
	for index := range runtime.inputs.legacyLanes {
		lane := &runtime.inputs.legacyLanes[index]
		_, included := allowed[lane.moduleID]
		lane.selected = lane.selected && included
	}
}

func applyConfigRestoreExecutionOptions(
	flags ApplyFlags,
	runID string,
	repoRoot string,
	emitter *events.Emitter,
) configRestoreExecutionOptions {
	manifestDir, _ := filepath.Abs(filepath.Dir(flags.Manifest))
	exportRoot := ""
	if flags.Export != "" {
		exportRoot, _ = filepath.Abs(flags.Export)
	}
	stateDir, logsDir := restoreDirectories(repoRoot)
	options := configRestoreExecutionOptions{
		RestoreEnabled:    flags.EnableRestore,
		DryRun:            flags.DryRun,
		RunID:             runID,
		StateDir:          stateDir,
		ManifestPath:      flags.Manifest,
		ManifestDir:       manifestDir,
		ExportRoot:        exportRoot,
		BackupDir:         filepath.Join(stateDir, "backups", runID),
		JournalLogsDir:    logsDir,
		ValidationContext: currentValidationMode,
	}
	options.HostBoundary = newConfigRestoreHostBoundary(currentValidationMode)
	options.Registry, options.ProcessObserver = newConfigRestorePlatformAdapters(currentValidationMode)
	options.Emitter = emitter
	return options
}

func emitConfigRestoreSummary(emitter *events.Emitter, results []restore.RestoreResult) {
	restored, skipped, failed := 0, 0, 0
	for _, result := range results {
		switch result.Status {
		case "restored":
			restored++
		case "skipped_up_to_date", "skipped_missing_source":
			skipped++
		case "failed":
			failed++
		}
	}
	emitter.EmitSummary("restore", len(results), restored, skipped, failed)
}

// Keep the checkout journal location for existing installations. A bundled
// catalog can be read-only, so all of its writes use the user state directory.
func restoreDirectories(root string) (string, string) {
	dir := state.StateDir()
	if root != "" && root != config.ResolveRepoRoot() && os.Getenv("ENDSTATE_STATE_ROOT") == "" {
		dir = filepath.Join(root, "state")
	}
	logs := filepath.Join(dir, "logs")
	if root != "" && dir == filepath.Join(root, "state") {
		logs = filepath.Join(root, "logs")
	}
	dir, _ = filepath.Abs(dir)
	logs, _ = filepath.Abs(logs)
	return dir, logs
}
