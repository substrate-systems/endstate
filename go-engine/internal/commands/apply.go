// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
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

// checkVerifyPath expands verifyPath and looks for it as for a path in matches.pathExists of a module.
// expanded is what it found, or the path that it looked for.
func checkVerifyPath(verifyPath string) (expanded string, exists bool) {
	return modules.FindOnHost(planner.ExpandVerifyPath(verifyPath))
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

// lookForManualApp looks for a manual app at its verify path, and on a Mac then for an app that moved.
// Every command that asks whether a manual app is here asks this function. A preview does not look when
// the path leads to a network share, because a look contacts the server. An app with a download is
// never looked for there: a stranger can write its path, and nobody agreed to that server. Behind a link that
// cannot be followed there is nothing. A validation run confines the path itself. mac is one for a
// whole pass over a save.
func lookForManualApp(app manifest.App, preview bool, mac macLook) (expanded string, exists, onShare bool, err error) {
	verifyPath := app.VerifyPath()
	if verifyPath == "" { // an app with a download can have none
		return "", false, false, nil
	}
	if (preview || app.Download != nil) && currentValidationMode == nil {
		expanded = planner.ExpandVerifyPath(verifyPath)
		if share, err := safepath.LeadsToShare("", modules.WithoutWildcards(expanded)); err != nil || share != "" {
			return expanded, false, err == nil, nil
		}
	}
	expanded, exists, err = checkVerifyPathWithValidation(verifyPath, currentValidationMode)
	if err == nil && !exists && currentValidationMode == nil && hostOSFn() == "darwin" {
		if moved := movedMacApp(app, expanded, mac); moved != "" {
			return moved, true, false, nil
		}
	}
	return expanded, exists, false, err
}

func networkPathNotCheckedMessage(path string, link *manifest.LinkRow) string {
	if link != nil {
		return "Not checked, because it is on a network share: " + applinks.Shown(path) + ". " + link.Message + pageOf(link)
	}
	return "Not checked, because it is on a network share: " + path
}

// planManualApp returns the plan row of a manual app and emits its item event.
// The run looks at the verify path; a dry run leaves one on a network share, and so does each run for
// an app with a download.
func planManualApp(app manifest.App, name string, flags ApplyFlags, mac macLook, emitter *events.Emitter) (ApplyAction, *envelope.Error) {
	action := ApplyAction{ID: app.ID, Driver: "manual", Name: name, Manual: app.Manual, Link: app.Link}
	if app.Link != nil && app.Link.State != manifest.LinkNotSupported {
		action = flags.planLinkedApp(app, action)
		emitter.EmitItem(app.ID, "manual", action.Status, action.Reason, action.Message, name)
		return action, nil
	}
	expanded, exists, onShare, err := lookForManualApp(app, flags.DryRun, mac)
	switch {
	case err != nil:
		return ApplyAction{}, validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", err)
	case onShare:
		action.Status, action.Reason, action.Message = driver.StatusSkipped, restore.ReasonNetworkPathNotChecked, networkPathNotCheckedMessage(expanded, app.Link)
	case exists:
		action.Status, action.Reason, action.Message = driver.StatusPresent, driver.ReasonAlreadyInstalled, "Verified at "+expanded
		action.Manual = nil
	case app.Link != nil:
		action.Status, action.Reason, action.Message = "to_install", reasonManualRequired, app.Link.Message+pageOf(app.Link)
	default:
		action.Status, action.Reason, action.Message = "to_install", reasonManualRequired, "Not found at "+expanded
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
	// Links is the file that names the apps from links which the person approved.
	Links    string
	approved map[linkApproval]bool // what Links says
	// Manifest is the path to the .jsonc manifest file.
	Manifest string
	// DryRun previews the plan without making any changes.
	DryRun bool
	// Icons adds the icons that the save holds to the rows of a preview.
	Icons bool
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
	// InstallAdded names the extensions and tools of the save to install, as kind:name and separated by commas,
	// or it is "all". Without it a run installs none.
	InstallAdded string
	// ExpectManifestHash is the manifest hash that the client showed. The run starts only
	// with a file of this hash. Empty takes every file.
	ExpectManifestHash string
	// ShowLeftOut is as in PlanFlags, for a dry run only.
	ShowLeftOut bool
	// leftOut is set for the look at what the options leave out.
	leftOut bool
	// everyRow is set for the look of --show-left-out at the run itself.
	everyRow bool
	// looks has the answers of the package managers that both looks of --show-left-out share.
	looks packageLooks
	// unevaluatedHome is the homeManager configuration in the look of leftOut. Only its
	// text counts there, for the captured sets that meet one of its files.
	unevaluatedHome *manifest.HomeManagerConfig
	// previewHomes holds the Home Manager configurations that a dry run generated.
	previewHomes previewHomes
	// validationRebuild is set only by RunRebuild. It admits the private,
	// descriptor-bound validation manifest without widening ordinary apply or
	// any other shared manifest consumer.
	validationRebuild bool
	// files is the manifest of the unpacked copy when Manifest is a save, and save is the save
	// that RunRebuild unpacked into the folder of Manifest.
	files, save string
	// emitter and runID are set only by RunRebuild, which can already have sent the
	// plan phase and the waiting event.
	emitter *events.Emitter
	runID   string
	// begun says that the run set up a package manager, which is its first change.
	begun *bool

	// Prepared command-scoped restore facts are carried into alternate backend
	// paths without reloading or renormalizing the manifest/catalog.
	configRestoreRuntime  *configRestoreRuntime
	configRestoreRepoRoot string
	configRestoreBrewErr  error
	// homeLeftOut records that --restore-filter or --only left out the homeManager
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

// onlyIDs reads the value of --only. It is wrong when it names nothing or comes with
// --prune.
func onlyIDs(only string, prune bool) ([]string, *envelope.Error) {
	// Guard: --only + --prune is invalid. Prune converges to the EXACT manifest
	// set; pruning against a deliberate subset would classify every unselected app
	// as drift. Check before parsing so the error surfaces even for blank --only.
	if prune {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only and --prune cannot be combined: --prune converges to the exact manifest set, which conflicts with a deliberate subset selection").
			WithRemediation("Remove --prune when using --only, or omit --only to converge the full manifest.")
	}
	if only == NoIDs {
		return nil, nil
	}
	ids := parseOnlyIDs(only)
	// Empty selection after normalisation (e.g. --only "  ,  ").
	if len(ids) == 0 {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			"--only requires at least one app id; the provided value is empty after normalisation").
			WithRemediation("Provide one or more comma-separated app ids, e.g. --only git,vscode.")
	}
	return ids, nil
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
	NetworkPaths            []string            `json:"networkPaths,omitempty"` // as in PlanResult, in a dry run only
	Unread                  *SaveUnread         `json:"unread,omitempty"`
	RestoreModulesAvailable []RestoreModuleRef  `json:"restoreModulesAvailable,omitempty"`
	// RestoreEntries lists what a restore of this manifest can write.
	RestoreEntries []RestoreEntryRow `json:"restoreEntries,omitempty"`
	// Additions says what the run did with each extension of an editor and each tool of npm and its like.
	Additions []AdditionRow `json:"additions,omitempty"`
	// Pruned lists the engine-managed element names removed by --prune
	// convergence (or, on --dry-run, that would be removed). Omitted when empty.
	Pruned []string `json:"pruned,omitempty"`
	// Staying has what the save holds of the settings and this run does not write here.
	Staying []manifest.Staying `json:"staying"`
	// HomeManager reports the home-manager configuration stage (realizer-only,
	// --enable-restore). It carries the flakeref the engine activated (or, on
	// --dry-run, WOULD activate) and whether that flakeref was engine-generated
	// from a homeManager.config (vs a direct homeManager.flake). Omitted when no
	// config stage ran.
	HomeManager *ApplyHomeManager `json:"homeManager,omitempty"`
	*ConfigResultFields
	fileApps   []string                                // the IDs of the apps in the file, in its order
	entries    map[string]*manifest.InstallFingerprint // as entriesByID gives them
	moduleRows map[string][]string                     // the rows that own the settings of each module, for the look at what is left out
	selection  *restoreSelection
	restoreOn  bool        // --enable-restore
	flags      *ApplyFlags // as the person gave them, for the commands of the text
	lost       lostHistory
	toPrune    []string // what --prune did not remove, because --confirm is missing
	// What only the text of the run says: the result of each file, also when the setup has no
	// config payload; whether the restore wrote something that revert can undo; and the
	// preferences that a run with an error did not get to.
	restoreItems       []restore.RestoreResult
	restoreWrote       bool
	settingsNotReached []portable.Result
	waitForApp         map[string]string // in a preview: what the settings of a module wait for
	afterSetup         map[string]bool   // in a preview: the preferences whose app comes after the setup, by settingName
	noBootstrap        bool              // in a preview: --no-bootstrap
}

// ApplyHomeManager surfaces the home-manager configuration stage in the apply
// result. For a homeManager.config input, Flake is the engine-generated,
// inspectable wrapper flakeref (`<dir>#<name>`) and Generated is true; for a
// direct homeManager.flake it is that flakeref and Generated is false. Activated
// is false on --dry-run (revealed but not activated).
type ApplyHomeManager struct {
	Flake     string `json:"flake"`
	Generated bool   `json:"generated"`
	Activated bool   `json:"activated"`
	// Reason and Message are set when a dry run did not check the configuration.
	Reason          string                      `json:"reason,omitempty"`
	Message         string                      `json:"message,omitempty"`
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
// What stays counts only in a run with restore on, and only when a person can still bring it.
func applyOutcome(v *ApplyResult, leftOut, arriving map[string]bool, restores, dryRun, failed bool) string {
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
	for _, item := range v.Staying {
		if restores && item.Reason != manifest.StaysNoPlace && item.Reason != manifest.StaysNotSaved && item.Reason != manifest.StaysKeptOnly && !leftOut[item.ModuleID] {
			outcome = "partial"
		}
	}
	for _, w := range v.Warnings {
		switch w.Code {
		case WarningSourceInventoryUnmapped, planner.ReasonRecoveryRequired.String(), "profile_path_unavailable", "profile_path_conflict":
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
// bundle does not hold. A preview cannot find an app yet that the same run installs. An
// older saved version that made way for a newer one is no loss, and neither are the
// settings of an app that the setup does not install.
func configSetAsRequested(set planner.ConfigResolution, leftOut, arriving map[string]bool) bool {
	switch set.Status {
	case planner.StatusPlanned, planner.StatusRestored:
		return true
	case planner.StatusSkipped:
		if leftOut[set.ModuleID] || set.Reason == nil || set.Superseded {
			return true
		}
		switch *set.Reason {
		case planner.ReasonAlreadyUpToDate, planner.ReasonRestoreFiltered, planner.ReasonRestoreNotEnabled, planner.ReasonAppNotInSetup:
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
// With afterSetup also the apps count that the same run installs once it set up their package manager.
func arrivingModules(actions []ApplyAction, apps []manifest.App, catalog map[string]*modules.Module, afterSetup bool) map[string]bool {
	return modulesOfActions(actions, apps, catalog, func(a ApplyAction) bool { return a.arrives(afterSetup) })
}

// modulesOfActions returns the modules that own an app with an action that counts.
func modulesOfActions(actions []ApplyAction, apps []manifest.App, catalog map[string]*modules.Module, counts func(ApplyAction) bool) map[string]bool {
	chosen := map[string]bool{}
	for _, action := range actions {
		chosen[action.ID] = chosen[action.ID] || counts(action)
	}
	owners := map[string]bool{}
	for _, app := range apps {
		if !chosen[app.ID] {
			continue
		}
		for id, module := range catalog {
			if _, _, matched := matchedPackageRef(module, app); matched {
				owners[id] = true
			}
		}
	}
	return owners
}

// arrivingApps returns the apps that the plan would install. With afterSetup it has also those
// that the same run installs once it set up their package manager.
func arrivingApps(actions []ApplyAction, afterSetup bool) map[string]bool {
	installs := map[string]bool{}
	for _, a := range actions {
		if a.arrives(afterSetup) {
			installs[a.ID] = true
		}
	}
	return installs
}

// arrives reports that the run brings the app, with afterSetup also once it set up the package manager.
func (a ApplyAction) arrives(afterSetup bool) bool {
	return a.Status == "to_install" && a.Reason != reasonManualRequired || afterSetup && a.Reason == "backend_unavailable"
}

// manifestFile is the manifest whose folder has the files of the setup.
func (f ApplyFlags) manifestFile() string { return cmp.Or(f.files, f.Manifest) }

// folder is the folder with the files of the setup.
func (f ApplyFlags) folder() string { return filepath.Dir(f.manifestFile()) }

// readsFilesOf says whether the run reads a file that a save holds. What the save lies beside is no
// part of it. The settings that the save has as a set are looked at also when the run restores none.
func (f ApplyFlags) readsFilesOf(mf *manifest.Manifest) bool {
	return bundle.IsBundle(f.Manifest) && (len(mf.ConfigCaptures)+len(mf.LegacyConfigLanes) > 0 ||
		f.EnableRestore && (len(mf.Restore) > 0 || mf.HomeManager != nil))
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
	AddedOnFailure bool    `json:"addedOnFailure,omitempty"`
	ID             string  `json:"id"`
	Ref            *string `json:"ref"`
	Driver         string  `json:"driver"`
	Source         string  `json:"source,omitempty"`
	OtherSource    string  `json:"otherSource,omitempty"` // the source when it is not the standard one of the driver
	Name           string  `json:"name,omitempty"`
	Maker          string  `json:"maker,omitempty"` // from the save, as Icon, and only in a preview
	Icon           string  `json:"icon,omitempty"`  // a small PNG as a data address
	modules.About
	Status         string              `json:"status"`
	Reason         string              `json:"reason,omitempty"`
	Message        string              `json:"message,omitempty"`
	Version        string              `json:"version,omitempty"` // installed version (best-effort; backend-provided), or the requested one of a package that is not there
	RebootRequired bool                `json:"rebootRequired,omitempty"`
	Manual         *manifest.ManualApp `json:"manual"`
	Link           *manifest.LinkRow   `json:"link,omitempty"`      // of an app with a download
	StandsFor      string              `json:"standsFor,omitempty"` // manifest.App.StandsFor of the app of the row
	// Mapping is set when the catalogue gave the app its install on this OS.
	Mapping *PlatformMapping `json:"mapping,omitempty"`
	// Selected is set when a dry run also lists what its options leave out.
	Selected *bool `json:"selected,omitempty"`
	// WasPresent distinguishes a version convergence of an existing package from
	// a newly added package. It is internal generation/rollback provenance only.
	WasPresent bool `json:"-"`
	// Copy is manifest.App.Copy of the app that provides this one.
	Copy       manifest.InstalledCopy    `json:"-"`
	Resolution *realizer.InputResolution `json:"-"`
	Listed     *arp.Entry                `json:"-"` // the app in the uninstall list of this computer
	// checkFailed says why the check at the end of the run did not find the app. The text puts
	// such an app under what failed.
	checkFailed string
	tap         string // as driver.InstallResult.Tap
}

// notFound records that the check at the end of the run did not find the app. Status keeps
// what the install step said, as for another version.
func (a *ApplyAction) notFound() {
	if success(a.Status, a.Reason, false) {
		a.Reason, a.Message = driver.ReasonMissing, "It was not found after the run."
	}
	a.checkFailed = missingAfterApply
}

// reasonCheckFailed says that nobody knows whether the app is there after the run.
const reasonCheckFailed = "check_failed"

// notChecked is notFound for an app that the installer gave no answer about.
func (a *ApplyAction) notChecked(err error) {
	if success(a.Status, a.Reason, false) {
		a.Reason, a.Message = reasonCheckFailed, err.Error()
	}
	a.checkFailed = err.Error()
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
	run := runApplyOnce
	if flags.ShowLeftOut {
		run = applyEveryRow
	}
	result, err := run(flags)
	if v, ok := result.(*ApplyResult); ok && v != nil {
		if flags.DryRun {
			v.showLooks(flags)
		}
		v.flags = &flags
	}
	return result, err
}

func runApply(notes *commandNotes, flags ApplyFlags) (result interface{}, envErr *envelope.Error) {
	runID, emitter := flags.runID, flags.emitter
	if emitter == nil {
		runID = buildRunID("apply")
		emitter = newApplyEmitterFn(runID, flags.Events == "jsonl")
	}
	if validationErr := preflightActiveValidationSandboxPaths(validationSandboxTarget("manifest.input", flags.Manifest)); validationErr != nil {
		return nil, validationErr
	}

	// EnableRestore is handled after the install phase (before verify).
	if flags.approved, envErr = readApprovals(flags.Links); envErr != nil {
		return nil, envErr
	}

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
	notes.add(aboutTheSave(mf)...)
	// The run goes on with what the loader made of the hashed bytes, so the file cannot
	// change in between.
	if want := flags.ExpectManifestHash; want != "" && want != mf.Hash {
		return nil, manifestChanged("The setup file is not the one that you looked at. Nothing was changed.",
			"Look at the setup again with plan, and run apply with the manifest.hash that it gives.", flags.Manifest, want, mf.Hash)
	}
	if validationErr := preflightValidationManifest(mf); validationErr != nil {
		return nil, validationErr
	}
	added := additionSetup{preview: flags.DryRun, limited: flags.Only != ""}
	if !flags.leftOut && currentValidationMode == nil {
		added.list, added.unread = savedAdditions(mf, flags.Manifest)
		var addedErr *envelope.Error
		if added.asked, addedErr = parseInstallAdded(flags.InstallAdded, added.list); addedErr != nil {
			return nil, addedErr
		}
	}
	fileApps, entries := appIDs(mf.Apps), entriesByID(mf.Apps)
	unread := unreadOf(mf, nil)
	if flags.leftOut { // its row comes from the look at the run, which alone evaluates it
		flags.unevaluatedHome, mf.HomeManager = mf.HomeManager, nil
	}
	declaredHome := mf.HomeManager
	flags.homeLeftOut = leaveOutHomeManager(mf, flags.RestoreFilter)
	flags.begun = new(bool)
	release, busy := usePackageManagers(emitter, "plan")
	if busy != nil {
		return nil, busy
	}
	defer release()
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
	var placementWarnings []CommandWarning
	placementCatalog := placementCatalogOf(mf, flags.Choices, repoRoot, placementGOOS())
	setup := newRestoreEntryOwners(placementCatalog, flags.Manifest, flags.Export)
	keptCatalog := setup.noteKeptOnly(mf, repoRoot)
	takeSaved(mf, placementCatalog, placementGOOS(), setup)
	saved := modulesWithFiles(mf)
	if needsHostConfigProjection(mf) && !mf.DroppedConfig {
		placementWarnings = projectHostConfig(mf, placementCatalog)
	}
	var checksOnShares []string
	if flags.DryRun { // the check after the run looks there; plan says the same
		checksOnShares = verifySharePaths(mf.Verify)
	}
	if flags.readsFilesOf(mf) {
		extracted, remove, failure := unpackSave(flags.Manifest, "apply.bundle.extraction", mf)
		if failure != nil {
			return nil, failure
		}
		defer remove()
		flags.files = extracted
	}
	configRuntime, configInputErr := newConfigRestoreRuntime(configRestoreBuildRequest{
		Manifest:       mf,
		ManifestPath:   flags.manifestFile(),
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
		notes.add(configRuntime.inputs.selection.leftOutWarnings(mf.Restore, mf.ConfigCaptures)...)
	}
	flags.configRestoreRuntime = configRuntime
	flags.configRestoreRepoRoot = repoRoot

	// Phase 1a: the module catalog and the rows of modules without a package. The
	// catalog is read once, also for module matching below; a run works without it.
	var pinned map[string]*modules.Module
	if len(configRuntime.inputs.generationSources) > 0 {
		pinned = configRuntime.catalog.ModuleCatalog()
	}
	catalog := addModuleRows(mf, placementCatalog, pinned, repoRoot, captureGOOSFn())

	// The module that an entry names can be one of another system, so the catalogue of
	// this one is not enough to name it. plan reads the whole one too.
	whole := placementCatalog
	if len(mf.Restore)+len(mf.ConfigCaptures) > 0 {
		whole = hostCatalog(keptCatalog, repoRoot)
	}
	if len(whole) == 0 {
		whole = catalog
	}

	beforeOnly := *mf
	added.whole = &beforeOnly

	// Phase 1b: --only filter — runs on the fully-expanded app list (including
	// synthesized apps) and returns a copy, so mf keeps the whole manifest.
	save := mf
	var chosen onlySettings
	var only *onlySettings
	owners := func(catalog map[string]*modules.Module) *restoreEntryOwners {
		return configRuntime.inputs.entryOwners(catalog, flags.Manifest, flags.Export)
	}
	if flags.Only != "" {
		limited, settings, onlyErr := limitToOnly(mf, onlyRequest{ids: flags.Only, filter: flags.RestoreFilter, prune: flags.Prune, goos: placementGOOS(), ask: true,
			catalog: placementCatalog, whole: whole, choices: flags.Choices, saved: saved, runs: mf.Restore, owners: owners})
		if onlyErr != nil {
			return nil, onlyErr
		}
		mf, chosen, only = limited, settings, &chosen
		flags.homeLeftOut = declaredHome != nil && mf.HomeManager == nil
		if flags.EnableRestore {
			placementWarnings = append(placementWarnings, chosen.warnings...)
		}
	}
	notes.add(missingFromSave(save, mf, only, declaredHome, placementCatalog)...)
	if mf.DroppedConfig {
		placementWarnings = append(placementWarnings, projectHostConfig(mf, placementCatalog)...)
	}
	if flags.EnableRestore {
		notes.add(owners(whole).unknownWarnings(mf, parseConfigRestoreFilter(flags.RestoreFilter), only)...)
	}

	// Phase 1b': Place apps on this OS. An app without a ref for this host
	// takes its install from the catalogue, or is reported skipped. Runs after
	// --only so a subset places only the selected apps.
	if needsHostResolution(mf, placementGOOS()) {
		placementCatalog = hostCatalog(placementCatalog, repoRoot)
	}
	placement, choiceErr := placeOnHost(mf, placementCatalog, flags.Choices, flags.DryRun, only.choicesScope())
	if choiceErr != nil {
		return nil, choiceErr
	}
	asked := len(chosen.warnings)
	if only = placement.holdSettings(only, mf.Apps, whole, owners); only != nil {
		chosen = *only
		if flags.EnableRestore {
			placementWarnings = append(placementWarnings, chosen.warnings[asked:]...)
		}
	}
	if ended := flags.recoverLinks(hostOSFn(), runID); len(ended) > 0 {
		notes.add(ended...)
		lookAtLinks(mf.Apps, hostOSFn(), linksHere) // and what is still unfinished is said already
	} else {
		notes.add(lookAtLinks(mf.Apps, hostOSFn(), linksHere)...)
	}
	if flags.DryRun {
		configRuntime.installs = mf.Apps
	}
	defer func() { describePackages(result, mf.Apps, hostOSFn()) }() // last, when nothing reads a version as installed any more
	defer func() {
		v, ok := result.(*ApplyResult)
		if !ok || v == nil {
			return
		}
		v.Manifest.Hash, v.fileApps, v.entries, v.Unread = mf.Hash, fileApps, entries, unread
		v.NetworkPaths = checksOnShares
		appendCommandWarnings(v, verifyShareWarning(checksOnShares))
		if flags.leftOut {
			v.moduleRows = modulesOfRows(mf, whole, packagesOfRows(v.Actions))
		}
		if !flags.DryRun {
			v.StateRunID = runID
		}
		incomplete := false
		if envErr == nil {
			envErr = applyPortable(flags, runID, mf, placementCatalog, v)
			if envErr == nil && (len(added.list) > 0 || len(added.unread) > 0) { // after the apps and their settings
				added.catalog = hostCatalog(placementCatalog, repoRoot)
				incomplete = added.runOn(v, runID, emitter)
			}
		} else {
			reason := runStopped
			if !flags.EnableRestore {
				reason = settingRestoreDisabled
			}
			for _, s := range mf.Settings {
				v.settingsNotReached = append(v.settingsNotReached, portable.Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Status: "skipped", Reason: reason})
			}
		}
		v.restoreItems, v.restoreWrote = configRuntime.items, configRuntime.journaled
		if !flags.DryRun {
			v.compareWithHistory(runID)
		}
		v.Warnings = append(v.Warnings, flags.sideLanes.copyWarnings(v.Actions, wrotePreferences(placementCatalog, v.Settings, v.ConfigResultFields, flags.EnableRestore), flags.DryRun)...)
		var arriving map[string]bool
		if flags.DryRun {
			arriving = arrivingModules(v.Actions, mf.Apps, catalog, false)
			v.noBootstrap = flags.NoBootstrap
			v.waitForApp = map[string]string{}
			if setupComes(v.Warnings, v.noBootstrap) {
				for id := range arrivingModules(v.Actions, mf.Apps, catalog, true) {
					v.waitForApp[id] = afterTheSetup
				}
				waiting := settingPackages{}
				for _, a := range v.Actions {
					if a.Reason == "backend_unavailable" {
						waiting.add(a.ID, a.Driver, a.Copy, "", true)
					}
				}
				v.afterSetup = waiting.owned(mf, placementCatalog, flags.RestoreFilter)
			}
			for id := range arriving {
				v.waitForApp[id] = afterItsApp
			}
		}
		failed := envErr != nil || incomplete || configRuntime.itemFailed || slices.ContainsFunc(notes.warnings, func(w CommandWarning) bool { return w.Code == settingHeld })
		if flags.EnableRestore {
			var liveResults []restore.RestoreResult
			if !flags.DryRun {
				liveResults = configRuntime.items
				if liveResults == nil {
					liveResults = []restore.RestoreResult{}
				}
			}
			v.Warnings = append(v.Warnings, owners(placementCatalog).foreignPlacesWithResults(configRuntime.inputs.legacyLanes, programsThere(placementGOOS(), true, flags.sideLanes.nixSetupAvailable, v.Actions, mf.Apps, placementCatalog), liveResults)...)
		}
		v.restoreOn = flags.EnableRestore
		var sets []planner.ConfigResolution
		if v.ConfigResultFields != nil {
			sets = v.ConfigResolutions
		}
		v.Staying = chosenStaying(withoutPlaced(mf.Staying, placedByRun(sets)), flags.RestoreFilter, only)
		v.Outcome = applyOutcome(v, placement.leftOutModules(), arriving, flags.EnableRestore, flags.DryRun, failed)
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
	// mf.Apps is), so the modules of the chosen apps are passed as the allow-list
	// to keep the offered settings inside the selection.
	if validationDriver && flags.Only != "" {
		chosen.modules = idsOfModules(matchedModules)
	}
	if flags.EnableRestore && !flags.leftOut {
		notes.add(outsideHomeFiles(mf, placementGOOS())...)
	}
	restoreScope := scopeRestoreModules(mf, owners(whole), chosen.modules)
	if only != nil {
		scopeConfigRestoreRuntimeForOnly(configRuntime, chosen)
	}
	// The list names what the flags leave out as well.
	listed := *mf
	listed.HomeManager = declaredHome
	selection := newRestoreSelection(configRuntime.inputs, flags.RestoreFilter, only, mf.HomeManager)
	restoreRows := hostRestoreRows(&listed, owners(whole), selection)
	defer func() {
		if v, ok := result.(*ApplyResult); ok && v != nil {
			v.RestoreEntries, v.selection = restoreRows, selection
			var secrets []CommandWarning
			if flags.EnableRestore {
				secrets = homeSecretsWarning(&listed, whole, hostOSFn(), selection)
			}
			if flags.everyRow && len(secrets) == 0 { // as in plan, for the setup and not for the choice
				secrets = homeSecretsWarning(&listed, whole, hostOSFn(), nil)
			}
			appendCommandWarnings(v, secrets)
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
			PortableRoot: validationManifestPortableRoot(flags.manifestFile()),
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
		outside := filesOutsideRun(configRuntime.inputs.legacyLanes, mf.Apps, placement, placementCatalog)
		side, laneApps, hostWarnings := resolveLinuxSideLanes(mf.Apps, outside, placementCatalog)
		flags.sideLanes = side
		brewApps, unsupportedApps, restApps := partitionRealizerLanes(laneApps, hostOSFn())

		// Backend-bootstrap pre-step IN FRONT of the factory gate, with ONE combined
		// consent over every backend this run needs and lacks. The realizer (Nix) is
		// needed when there is realizer-lane work (restApps) or a home-manager config
		// stage; brew is needed when an app routes to the brew lane. A live apply is
		// mutating, so an absent+consented backend is installed via its official
		// installer and verified before use; dry-run only probes availability. A
		// backend not bootstrappable on the host (brew off
		// darwin, anything on Windows) is filtered out by the pre-step and resolves via
		// the existing factory gate (which no-ops it) unchanged.
		nixNeeded := configStageApplies(flags, mf) || slices.ContainsFunc(restApps, func(app manifest.App) bool {
			// On macOS an app that the person installs, and that names the driver of
			// another system, asks for no Nix, so --prune removes nothing for it.
			return hostOSFn() != "darwin" || strings.TrimSpace(app.Driver) == ""
		})
		brewNeeded := len(brewApps) > 0
		needed := make([]bootstrap.Backend, 0, 2)
		if nixNeeded {
			needed = append(needed, bootstrap.BackendNix)
		}
		if brewNeeded {
			needed = append(needed, bootstrap.BackendBrew)
		}
		consent := bootstrapConsent(flags)
		consent.Programs = nixProgramCount(restApps)
		consent.Warn = func(w CommandWarning) { hostWarnings = append(hostWarnings, w) }
		// Manual apps ride the realizer lane when Nix works, but they need no
		// package, so on Linux they never start a setup by themselves.
		mutating := !flags.DryRun
		if hostOSFn() == "linux" && consent.Programs == 0 && !configStageApplies(flags, mf) {
			mutating = false
		}
		avail, berr := bootstrapBackendsFn(needed, mutating, consent, emitter)
		if berr != nil {
			return nil, berr
		}
		flags.sideLanes.nixSetupAvailable = flags.DryRun && runSetsUpNix(hostWarnings, consent.Denied)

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

	if hostOSFn() == modules.PlatformWindows {
		flags.sideLanes.catalog = placementCatalog
		filesOutsideRun(configRuntime.inputs.legacyLanes, mf.Apps, placement, placementCatalog)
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
		if mod.IsSavedOn() {
			continue // the map has packages of Windows only
		}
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

func idsOfModules(list []*modules.Module) map[string]bool {
	ids := make(map[string]bool, len(list))
	for _, m := range list {
		ids[m.ID] = true
	}
	return ids
}

func scopeConfigRestoreRuntimeForOnly(runtime *configRestoreRuntime, chosen onlySettings) {
	if runtime == nil {
		return
	}
	for index := range runtime.inputs.generationSources {
		source := &runtime.inputs.generationSources[index]
		source.selected = source.selected && chosen.takes(source.source.ModuleID)
		if !source.selected {
			delete(runtime.inputs.targetMappings, source.source.CaptureID)
		}
	}
	for index := range runtime.inputs.legacyLanes {
		lane := &runtime.inputs.legacyLanes[index]
		if kept := chosen.entries(lane.restoreEntries); lane.selected && len(kept) > 0 {
			lane.restoreEntries = kept
		} else {
			lane.selected = false
		}
	}
	runtime.inputs.ordinaryRestores = chosen.entries(runtime.inputs.ordinaryRestores)
}

func applyConfigRestoreExecutionOptions(
	flags ApplyFlags,
	runID string,
	repoRoot string,
	emitter *events.Emitter,
) configRestoreExecutionOptions {
	manifestDir, _ := filepath.Abs(flags.folder())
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
		ManifestPath:      flags.manifestFile(),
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
