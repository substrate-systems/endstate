// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/migration"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// realizerEntry is one planned manifest app on the realizer path.
type realizerEntry struct {
	app      manifest.App
	ins      realizer.Installable
	isNix    bool
	isManual bool
	name     string
	row      int // position of the entry's action
}

// uniqueRefs keeps one item per package reference: two profiles can name the
// same package, and adding it twice would install it twice.
func uniqueRefs(items []realizer.Installable) []realizer.Installable {
	at := map[string]int{}
	var unique []realizer.Installable
	for _, item := range items {
		if i, seen := at[item.Ref]; seen {
			unique[i].AllowUnfree = unique[i].AllowUnfree || item.AllowUnfree
			continue
		}
		at[item.Ref] = len(unique)
		unique = append(unique, item)
	}
	return unique
}

// realizerItemName returns a stable display name for a realizer item.
func realizerItemName(app manifest.App) string {
	if app.DisplayName != "" {
		return app.DisplayName
	}
	return app.ID
}

// isSystemic reports whether a realizer error is a whole-run infrastructure
// failure that should surface as a top-level envelope error (truncating the
// per-item stream) rather than a per-item install failure.
func isSystemic(code envelope.ErrorCode) bool {
	return code == envelope.ErrRealizerUnavailable || code == envelope.ErrPermissionDenied
}

// realizerEnvelopeError builds the top-level envelope error for a systemic
// realizer failure. Raw Nix text lands ONLY in error.detail (the moat).
func realizerEnvelopeError(rerr *realizer.Error) *envelope.Error {
	msg := "The package backend is unavailable."
	rem := "Ensure the Nix daemon is running and 'nix' is on PATH."
	if rerr.Subcode == "network" {
		msg, rem = noNetwork, checkNetwork
	}
	if rerr.Code == envelope.ErrPermissionDenied {
		msg = "Insufficient permissions to realize the package set."
		rem = "Check write permissions on the Endstate Nix profile directory."
	}
	return envelope.NewError(rerr.Code, msg).
		WithDetail(map[string]string{"subcode": rerr.Subcode, "stage": rerr.Stage, "raw": rerr.Raw}).
		WithRemediation(rem)
}

// homeActivationError is the error of an activation that failed for a cause of its own.
func homeActivationError(rerr *realizer.Error) *envelope.Error {
	if nix.NoServerAnswered(rerr.Raw) {
		return realizerEnvelopeError(rerr)
	}
	return envelope.NewError(envelope.ErrInstallFailed, "Home-manager configuration activation failed.").
		WithDetail(map[string]string{"subcode": rerr.Subcode, "stage": rerr.Stage, "raw": rerr.Raw})
}

// itemFailureText gives the reason and the plain message for one package that
// the backend left out. It never carries raw backend text.
// names holds the display name of each requested package by reference.
func itemFailureText(failure realizer.ItemFailure, own string, names map[string]string) (reason, message string) {
	if failure.Err != nil && failure.Err.Subcode == "collision" {
		other := names[failure.ConflictsWith]
		if other == "" || other == own { // two entries can share one name
			other = failure.ConflictsWith + failure.ConflictsWithInstalled
		}
		return "file_conflict", fmt.Sprintf("Not installed: %s already provides one of its files. Keep only one of the two.", other)
	}
	if failure.Err != nil && failure.Err.Subcode == "network" {
		return "build_failed", "Not installed: its package could not be downloaded or built. Check the internet connection, then try again."
	}
	return "build_failed", "Not installed: its package could not be built on this system. Check for an Endstate update, or remove the program from your list."
}

// leafAttr returns the trailing attribute of an installable ref (after the last
// '#', then the last '.', without an output selector such as ^bin), for matching
// against installed element names.
func leafAttr(s string) string {
	if i := strings.LastIndex(s, "#"); i >= 0 {
		s = s[i+1:]
	}
	s, _, _ = strings.Cut(s, "^")
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// presentInSet reports whether ref's leaf attribute matches an installed element.
func presentInSet(set realizer.Set, ref string) bool {
	for _, element := range set.Elements {
		if realizer.Matches(element, realizer.Installable{Ref: ref}) {
			return true
		}
	}
	leaf := leafAttr(ref)
	if leaf == "" {
		return false
	}
	if element, ok := set.Elements[leaf]; ok && realizer.HoldsSelectedOutputs(element, ref) {
		return true
	}
	for _, e := range set.Elements {
		if e.ID == "" && (e.Name == leaf || leafAttr(e.AttrPath) == leaf) && realizer.HoldsSelectedOutputs(e, ref) {
			return true
		}
	}
	return false
}

// computeDrift returns the element names in the current set that match no desired
// ref — the installed-but-undeclared packages to prune. It compares on leaf
// attributes (the inverse of presentInSet) so e.g. "nixpkgs#ripgrep" matches an
// element named "ripgrep". The outputs of an entry do not count here: a row that
// names other outputs still names the package.
func computeDrift(current realizer.Set, desired []realizer.Installable) []string {
	var drift []string
	for name, element := range current.Elements {
		keep := false
		for _, item := range desired {
			if element.ID != "" {
				keep = realizer.Matches(element, item)
			} else {
				leaf := leafAttr(item.Ref)
				keep = leaf != "" && (leafAttr(name) == leaf || leafAttr(element.AttrPath) == leaf)
			}
			if keep {
				break
			}
		}
		if !keep {
			drift = append(drift, name)
		}
	}
	sort.Strings(drift)
	return drift
}

// requirePruner returns the realizer's optional Pruner capability, or a
// CONVERGENCE_UNSUPPORTED envelope error when the backend cannot converge.
func requirePruner(r realizer.Realizer) (realizer.Pruner, *envelope.Error) {
	if p, ok := r.(realizer.Pruner); ok {
		return p, nil
	}
	return nil, envelope.NewError(
		envelope.ErrConvergenceUnsupported,
		"this backend does not support convergence (--prune)")
}

// resolveHomeFlake resolves the home-manager flakeref the config stage activates
// this apply. There are three mutually-exclusive inputs (enforced at load):
//   - homeManager.settings — a declarative Endstate catalog the engine compiles
//     into a home.nix, then wraps into a generated flake (source);
//   - homeManager.config — a path to a home.nix the engine wraps (source);
//   - homeManager.flake — a direct flakeref returned unchanged (#81; source is empty).
//
// Both generated inputs reuse the wrapper's GenerateHomeFlake* and the EXISTING
// ActivateHome — no new activation/recording path. File/config paths are resolved
// relative to the manifest dir. It returns an empty flakeref (nil error) when no
// config stage applies (no --enable-restore, or no home-manager input). A
// generation failure surfaces as INSTALL_FAILED with raw text confined to
// error.detail (the moat), mirroring an activation failure.
func resolveHomeFlake(flags ApplyFlags, mf *manifest.Manifest) (flake string, source nix.GeneratedHome, eerr *envelope.Error) {
	if !flags.EnableRestore || mf.HomeManager == nil {
		return "", nix.GeneratedHome{}, nil
	}
	switch {
	case mf.HomeManager.Settings != nil:
		source, gerr := nix.GenerateHomeFlakeFromSettings(state.StateDir(), mf.HomeManager.Settings, flags.folder(), mf.HomeManager.Secrets)
		if gerr != nil {
			return "", nix.GeneratedHome{}, envelope.NewError(
				envelope.ErrInstallFailed, homeGenerationMessage(gerr, "Failed to generate the home-manager configuration from settings.")).
				WithDetail(map[string]string{"raw": gerr.Error()}).
				WithRemediation("Check homeManager.settings: curated keys, the raw programs block, and file sources.")
		}
		flags.previewHomes.add(source)
		return source.Ref(), source, nil
	case mf.HomeManager.Config != "":
		cfgPath := nix.HomeSource(flags.folder(), mf.HomeManager.Config)
		source, gerr := nix.GenerateHomeFlake(state.StateDir(), cfgPath, mf.HomeManager.Secrets)
		if gerr != nil {
			return "", nix.GeneratedHome{}, envelope.NewError(
				envelope.ErrInstallFailed, homeGenerationMessage(gerr, "Failed to generate the home-manager configuration flake.")).
				WithDetail(map[string]string{"raw": gerr.Error()}).
				WithRemediation("Check that homeManager.config points to a readable home.nix.")
		}
		flags.previewHomes.add(source)
		return source.Ref(), source, nil
	case mf.HomeManager.Flake != "":
		return mf.HomeManager.Flake, nix.GeneratedHome{}, nil
	}
	return "", nix.GeneratedHome{}, nil
}

func homeGenerationMessage(err error, otherwise string) string {
	if errors.Is(err, nix.ErrHomeSourcesTooLarge) {
		return nix.ErrHomeSourcesTooLarge.Error()
	}
	return otherwise
}

// previewHomes are the Home Manager configurations that a dry run generated. The value says that the
// answer asks a person to import it.
type previewHomes map[nix.GeneratedHome]bool

func (p previewHomes) add(source nix.GeneratedHome) {
	if p != nil {
		p[source] = false
	}
}

func (p previewHomes) ask(source nix.GeneratedHome, asked bool) {
	if _, generated := p[source]; generated {
		p[source] = asked
	}
}

func (p previewHomes) removeUnasked() {
	for source, asked := range p {
		if !asked {
			_ = source.Remove(state.StateDir())
		}
	}
}

type preparedHomeManager struct {
	flake            string
	source           nix.GeneratedHome // of flake, empty for one of a person
	generated        bool
	ownershipAction  *HomeManagerOwnershipAction
	previousHome     *provision.HomeGenRef
	resolution       *realizer.InputResolution
	flatTargets      []string
	dconfKeys        []string
	fileExpectations *provision.HomeFileExpectations
	prepareCaptured  func(*planner.ConfigPlan, []preparedConfigRestoreExecution) []string
	capturedStages   []*migration.StageResult
	capturedFiles    map[string]*provision.HomeFileExpectations
	// capturedInPlace compares the live files of a captured set with its staged content, as verify does.
	capturedInPlace map[string]func() bool
	// toImport has the generated module that the owning configuration has to import.
	toImport                 nix.GeneratedHome
	capturedPreparationError error
	forceBlock               configRestoreBlock
	// explicitProjected and definedOutside come from the explicit configuration's
	// own preparation, never from the combined one: the combined module defines
	// the typed programs itself.
	explicitProjected   bool
	definedOutside      []string
	activationAttempted bool
	leafReads           map[*realizer.InputResolution]builtHomeLeavesRead
	leafError           error
	// checkIncomplete is set when evaluation alone cannot list every target:
	// a recursive declaration, or no parent configuration metadata.
	checkIncomplete bool
	// notEvaluated is set in a dry run when the setup brings its own configuration, or a file for it
	// was not read.
	notEvaluated bool
	// unread is the section of the setup when a dry run did not read each file that it names.
	unread *manifest.HomeManagerConfig
}

// bringsHomeConfiguration says whether the setup has Nix code of its own for Home Manager.
// Evaluating it can fetch from any address and read any file, so only an apply does that.
// What the engine renders from settings uses nothing but its own pinned inputs.
func bringsHomeConfiguration(home *manifest.HomeManagerConfig) bool {
	return home != nil && (home.Flake != "" || home.Config != "")
}

// withoutUncheckedHomeSources gives the setup without the files for Home Manager when a dry run does not
// look at one of them, because it leads to a network share or nobody can tell. unread is then the section as it was.
func withoutUncheckedHomeSources(flags ApplyFlags, mf *manifest.Manifest) (_ *manifest.Manifest, unread *manifest.HomeManagerConfig) {
	home := mf.HomeManager
	if !flags.DryRun || !flags.EnableRestore || currentValidationMode != nil || home == nil {
		return mf, nil
	}
	settings := manifest.HomeManagerSettings{}
	if home.Settings != nil {
		settings = *home.Settings
	}
	sources := slices.Collect(maps.Values(settings.Files))
	if home.Config != "" {
		sources = append(sources, home.Config)
	}
	if !slices.ContainsFunc(sources, func(source string) bool {
		// Not the path that nix.HomeSource gives: that one has the folder already.
		share, err := safepath.LeadsToShare(flags.folder(), config.ExpandPath(source))
		return err != nil || share != ""
	}) {
		return mf, nil
	}
	settings.Files = nil
	setup, rest := *mf, *home
	rest.Settings, rest.Config = &settings, ""
	setup.HomeManager = &rest
	return &setup, home
}

func prepareHomeManager(flags ApplyFlags, mf *manifest.Manifest, r realizer.Realizer, unread *manifest.HomeManagerConfig) (*preparedHomeManager, *envelope.Error) {
	if _, ok := r.(realizer.HomeActivator); !ok {
		return nil, nil
	}
	flake, source, err := resolveHomeFlake(flags, mf)
	if err != nil || flake == "" {
		return nil, err
	}
	home := &preparedHomeManager{flake: flake, source: source, generated: source != nix.GeneratedHome{}, unread: unread}
	if unread != nil {
		home.source, home.flatTargets = nix.GeneratedHome{}, nix.DeclaredFiles(unread.Settings)
	}
	if ownershipErr := home.observeOwnership(r); ownershipErr != nil {
		return nil, homeOwnershipError(ownershipErr)
	}
	flags.previewHomes.ask(home.source, home.ownershipAction != nil)
	if unread != nil || flags.DryRun && bringsHomeConfiguration(mf.HomeManager) {
		home.notEvaluated = home.ownershipAction == nil
		return home, nil
	}
	if preparer, ok := r.(realizer.HomePreparer); ok && home.ownershipAction == nil {
		preparation, prepareErr := preparer.PrepareHome(flake, !flags.DryRun)
		if prepareErr != nil {
			return nil, inputResolutionError(prepareErr)
		}
		home.adoptPreparation(preparation)
		home.explicitProjected, home.definedOutside = true, preparation.DefinedOutside
		if !flags.DryRun && mf.HomeManager.Settings != nil {
			// Missing evidence would make a new generated activation unverifiable.
			// Refuse before package mutation; the caller can repair and retry apply.
			home.fileExpectations, prepareErr = readHomeFileExpectations(preparation.Resolution)
			if prepareErr != nil {
				return nil, inputResolutionError(prepareErr)
			}
		}
	}
	return home, nil
}

func (home *preparedHomeManager) adoptPreparation(preparation *realizer.HomePreparation) {
	home.resolution, home.flatTargets, home.dconfKeys = preparation.Resolution, preparation.FlatTargets, preparation.DconfKeys
	home.checkIncomplete = preparation.FlatTargets == nil || preparation.RecursiveDeclarations
}

func (home *preparedHomeManager) observeOwnership(r realizer.Realizer) error {
	action, previous, err := externalHomeManagerAction(r, home.source.Module(), home.generated)
	if err != nil {
		if home.generated {
			return err
		}
		// A directly declared flake already has explicit activation consent.
		// Keep any known historical completion evidence without requiring ownership.
		return nil
	}
	home.ownershipAction, home.previousHome = action, previous
	return nil
}

func externalHomeManagerAction(r realizer.Realizer, module string, generated bool) (*HomeManagerOwnershipAction, *provision.HomeGenRef, error) {
	reader, ok := r.(realizer.HomeObserver)
	if !ok {
		return nil, nil, fmt.Errorf("the backend cannot observe Home Manager ownership")
	}
	active, err := reader.ObserveHome()
	if err != nil {
		return nil, nil, err
	}
	if !active.Present {
		return nil, nil, nil
	}
	generations, err := listGenerationsFn()
	if err != nil {
		return nil, nil, err
	}
	if matching, outputHistory := matchingHomeManagerReference(generations, active.ActivationOutput, 0); outputHistory {
		if matching != nil {
			return nil, matching, nil
		}
	} else {
		for _, generation := range generations {
			if generation != nil && homeManagerOwnsActive(generation.HomeManager, active) {
				return nil, generation.HomeManager, nil
			}
		}
	}
	if !generated {
		return nil, nil, nil
	}
	return &HomeManagerOwnershipAction{
		Owner: "external", Action: "import_generated_module", Required: true,
		ActiveGeneration: active.Generation, ModulePath: module,
		Message: "Active Home Manager configuration left unchanged. Import the generated module to apply these settings.",
	}, nil, nil
}

func homeOwnershipError(err error) *envelope.Error {
	code := realizer.ErrInputProvenanceUnresolved
	raw := err.Error()
	stage := "eval"
	if failure, ok := err.(*realizer.Error); ok {
		raw = failure.Raw
		if failure.Stage != "" {
			stage = failure.Stage
		}
		if isSystemic(failure.Code) {
			code = failure.Code
		}
	}
	if stage == "commit" {
		return envelope.NewError(code, "Home Manager activation ran, but its native identity could not be verified.").
			WithDetail(map[string]interface{}{"subcode": "home-ownership", "stage": stage, "raw": raw, "committed": true})
	}
	return envelope.NewError(code, "Home Manager ownership could not be established; settings activation stopped.").
		WithDetail(map[string]string{"subcode": "home-ownership", "stage": stage, "raw": raw})
}

// runApplyRealizer is the whole-set apply path for a realizer backend (Nix). It
// computes one plan over the declared package set, performs ONE atomic
// generation switch, and fans the single result back into the per-item event
// stream so the event contract is preserved. Package install ONLY — config and
// verify stages keep their own concerns. Raw backend text is confined to
// error.detail.
func runApplyRealizer(flags ApplyFlags, mf *manifest.Manifest, r realizer.Realizer, emitter *events.Emitter, runID string, configModuleMap map[string]string, packageModuleMap map[string][]string, restoreScope *restoreModuleScope, brewApps []manifest.App, brewDrv driver.Driver, unsupportedApps ...[]manifest.App) (result interface{}, resultErr *envelope.Error) {
	driverName := r.Name()
	preparationCommitted := false
	if finalizer, ok := r.(realizer.PreparationFinalizer); ok {
		defer func() { finalizer.FinalizePreparation(preparationCommitted) }()
	}

	// Brew lane (driver:"brew" apps) runs interleaved INSIDE the realizer's
	// plan/apply/verify phases — one event stream, one summary per phase. Counts
	// from each brew phase merge into the matching realizer EmitSummary below.
	// brewActions are appended to the realizer actions and recorded in a SEPARATE
	// Backend:"brew" provisioning generation (after the nix one). nil/empty
	// brewApps ⇒ the lane no-ops.
	brew := newBrewLane(brewDrv, emitter, brewApps, flags.sideLanes)

	// --- Phase 1: Plan ---
	emitter.EmitPhase("plan")

	var entries []realizerEntry
	var desired []realizer.Installable
	// The package reference identifies a package. An app ID does not: two included
	// profiles can use one ID for different packages, or two IDs for one package.
	names := map[string]string{}
	for _, app := range mf.Apps {
		ref := app.Refs[hostOSFn()] // STRICT: no fallback to a non-host (e.g. winget) ref
		name := realizerItemName(app)
		switch {
		case installedByHand(app, hostOSFn()):
			entries = append(entries, realizerEntry{app: app, isManual: true, name: name})
		case ref != "":
			names[ref] = name
			ins := realizer.Installable{ID: app.ID, Ref: ref, AllowUnfree: app.AllowUnfree}
			entries = append(entries, realizerEntry{app: app, ins: ins, isNix: true, name: name})
			desired = append(desired, ins)
		default:
			// No host package ref and not a manual app: skip (never pass a
			// foreign ref to the realizer).
			emitter.EmitItem(app.ID, driverName, "skipped", "filtered", "No linux/darwin package ref", name)
		}
	}

	diff, planErr := r.Plan(desired)
	if planErr != nil {
		if rerr, ok := planErr.(*realizer.Error); ok && isSystemic(rerr.Code) {
			return nil, realizerEnvelopeError(rerr)
		}
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to plan the package set.")
	}

	// Read the current set once so we can extract installed versions for
	// already-present packages (best-effort; ignored on error).
	curSet, inventoryErr := r.Current()
	if inventoryErr != nil && (flags.Prune || len(desired) > 0) {
		return nil, envelope.NewError(envelope.ErrRealizerUnavailable, "Cannot read the installed package set before apply.")
	}
	if len(desired) > 0 || flags.Prune {
		defer func() {
			if v, ok := result.(*ApplyResult); ok && v != nil {
				v.Warnings = append(v.Warnings, profileWarnings(r, flags.DryRun)...)
			}
		}()
	}

	present := map[string]bool{} // package reference -> already present
	for _, ins := range diff.Present {
		present[ins.Ref] = true
	}

	actions := make([]ApplyAction, 0, len(entries))
	rows := map[string][]int{} // package reference -> its actions
	presentCount, toInstallCount, uncheckedCount := 0, 0, 0
	mac := newMacLook()
	for position, e := range entries {
		entries[position].row = len(actions)
		switch {
		case e.isManual:
			a, envErr := planManualApp(e.app, e.name, flags.DryRun, mac, emitter)
			if envErr != nil {
				return nil, envErr
			}
			switch a.Status {
			case driver.StatusPresent:
				presentCount++
			case driver.StatusSkipped:
				uncheckedCount++
			default:
				toInstallCount++
			}
			actions = append(actions, a)
		case e.isNix:
			ref := e.ins.Ref
			a := ApplyAction{ID: e.app.ID, Ref: stringPtr(ref), Driver: driverName, Name: e.name, Resolution: e.ins.Resolution}
			if present[ref] {
				a.Status, a.Reason = "present", "already_installed"
				// Best-effort: parse the installed version from the current set.
				if el, ok := installedElement(curSet, e.ins); ok {
					a.Resolution = el.Resolution
					a.Version = nix.StorePathVersion(el.Name, el.StorePaths)
				}
				emitter.EmitPackage(ref, driverName, "present", "already_installed", "Already installed", e.name)
				presentCount++
			} else {
				a.Status, a.Reason = "to_install", "missing"
				emitter.EmitPackage(ref, driverName, "to_install", "missing", "Will be installed", e.name)
				toInstallCount++
			}
			rows[ref] = append(rows[ref], len(actions))
			actions = append(actions, a)
		}
	}

	// Interleave the brew plan items into THIS plan phase, then fold the brew
	// counts into the single plan summary (one summary per phase).
	brewPresent, brewToInstall := brew.plan()
	brewPlanSkipped := len(brew.laneActions()) - brewPresent - brewToInstall
	unsupportedActions := planUnsupportedDriverApply(firstAppSlice(unsupportedApps), emitter)
	totalApps := len(actions) + len(brew.laneActions()) + len(unsupportedActions)
	emitter.EmitPlanSummary(totalApps, presentCount+brewPresent, toInstallCount+brewToInstall, uncheckedCount+brewPlanSkipped+len(unsupportedActions), 0)
	configSession, configSessionErr := prepareApplyConfigRestore(
		context.Background(),
		flags,
		newRealizerConfigRestoreEvidenceSourceWithBrewError(
			r,
			brewDrv,
			flags.configRestoreBrewErr,
			append(append(append([]manifest.App{}, mf.Apps...), brewApps...), firstAppSlice(unsupportedApps)...),
		),
	)
	if configSessionErr != nil {
		return nil, configSessionErr
	}
	var configFields *ConfigResultFields
	var homeBlocked configRestoreBlock
	if flags.DryRun {
		flags.previewHomes = previewHomes{}
		defer flags.previewHomes.removeUnasked()
	}
	preparedHome, homePreparationErr := prepareApplyHomeManager(flags, mf, r, configSession)
	if homePreparationErr != nil {
		return nil, homePreparationErr
	}

	defer closeCapturedHomeStages(preparedHome)
	if flags.DryRun {
		var configErr *envelope.Error
		configFields, homeBlocked, configErr = executePreparedApplyConfigRestore(
			context.Background(), flags, runID, emitter, configSession, preparedHome, slices.Concat(actions, brew.laneActions()),
		)
		var previewWarnings []CommandWarning
		if preparedHome != nil && preparedHome.notEvaluated {
			previewWarnings = append(previewWarnings, homeManagerNotEvaluatedWarning())
		} else if preparedHome != nil && preparedHome.ownershipAction == nil && preparedHome.checkIncomplete {
			previewWarnings = append(previewWarnings, homeManagerCheckIncompleteWarning())
		}
		if configErr != nil {
			dryActions := append(append([]ApplyAction{}, actions...), brew.laneActions()...)
			dryActions = append(dryActions, unsupportedActions...)
			return &ApplyResult{
				DryRun: true, Manifest: ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
				Summary:         ApplySummary{Total: totalApps, Skipped: presentCount + uncheckedCount + brewPresent + brewPlanSkipped + len(unsupportedActions)},
				Actions:         dryActions,
				ConfigModuleMap: configModuleMap, PackageModuleMap: packageModuleMap, RestoreModulesAvailable: restoreScope.modules(),
				Warnings: previewWarnings, ConfigResultFields: configFields,
			}, configErr
		}
		// --prune --dry-run previews the prune set without mutating anything and
		// without requiring --confirm.
		var pruned []string
		if flags.Prune {
			if _, perr := requirePruner(r); perr != nil {
				return nil, perr
			}
			cur, _ := r.Current()
			pruned = computeDrift(cur, desired)
		}

		// Config stage preview (home-manager, realizer-only): generate the
		// inspectable flake and REVEAL what would activate; activate nothing.
		var hmPreview *ApplyHomeManager
		if preparedHome != nil && preparedHome.flake != "" {
			emitter.EmitPhase("config")
			if preparedHome.ownershipAction != nil {
				emitter.EmitItem(preparedHome.flake, driverName, "action_required", "external_home_manager", preparedHome.ownershipAction.Message, "home-manager")
			} else if homeBlocked.reason != "" {
				emitter.EmitItem(preparedHome.flake, driverName, "failed", homeBlocked.reason.String(), homeManagerBlockMessage(homeBlocked), "home-manager")
			} else if preparedHome.notEvaluated {
				emitter.EmitItem(preparedHome.flake, driverName, "would_configure", homeManagerNotEvaluated, homeManagerNotEvaluatedMessage, "home-manager")
			} else {
				emitter.EmitItem(preparedHome.flake, driverName, "would_configure", "dry_run", "Would activate home-manager configuration", "home-manager")
			}
			hmPreview = &ApplyHomeManager{
				Flake: preparedHome.flake, Generated: preparedHome.generated, Activated: false,
				OwnershipAction: preparedHome.ownershipAction,
			}
			if preparedHome.notEvaluated && homeBlocked.reason == "" {
				hmPreview.Reason, hmPreview.Message = homeManagerNotEvaluated, homeManagerNotEvaluatedMessage
			}
		}

		// Append the brew plan actions; brew present apps add to the skipped count.
		dryActions := append(append([]ApplyAction{}, actions...), brew.laneActions()...)
		dryActions = append(dryActions, unsupportedActions...)
		return &ApplyResult{
			DryRun:                  true,
			Manifest:                ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
			Summary:                 ApplySummary{Total: totalApps, Skipped: presentCount + uncheckedCount + brewPresent + brewPlanSkipped + len(unsupportedActions)},
			Actions:                 dryActions,
			ConfigModuleMap:         configModuleMap,
			PackageModuleMap:        packageModuleMap,
			RestoreModulesAvailable: restoreScope.modules(),
			Pruned:                  pruned,
			HomeManager:             hmPreview,
			Warnings:                previewWarnings,
			ConfigResultFields:      configFields,
		}, homeManagerBlockError(homeBlocked, preparedHome.blockDiagnostic())
	}

	// --- Phase 2: Apply (one atomic generation switch over diff.ToAdd) ---
	if ended := flags.openApply(emitter); ended != nil {
		return nil, ended
	}
	successCount, skippedCount, failedCount := 0, 0, 0

	// Manual apps: present -> success; otherwise skipped (manual_required).
	for _, e := range entries {
		if !e.isManual {
			continue
		}
		if actions[e.row].Status == "present" {
			successCount++
		} else {
			actions[e.row].Status = "skipped"
			actions[e.row].Reason = "manual_required"
			emitter.EmitItem(e.app.ID, "manual", "skipped", "manual_required", actions[e.row].Message, e.name)
			skippedCount++
		}
	}

	// Track whether each mutating phase advanced a generation and to which
	// number, so the single Provisioning Generation below records the converged
	// set with the final advancing op's native generation.
	installAdvanced, pruneAdvanced := false, false
	installGen, pruneGen, installedOn := 0, 0, 0
	previous := previousProfile(r, curSet)
	var removed, toPrune []string
	var homeRef *provision.HomeGenRef
	var availabilityWarnings []CommandWarning
	history := newRunHistory(runID)
	record := func(partial bool) error {
		native := ""
		if installAdvanced {
			native = fmt.Sprint(installGen)
		}
		if pruneAdvanced {
			native = fmt.Sprint(pruneGen)
		}
		return writeProvisioningGeneration(history, driverName, actions, removed, native, partial, homeRef, previous)
	}
	defer func() {
		if cur, err := r.Current(); err == nil {
			// Missing inventory provenance must not erase an observed realization.
			for i := range actions {
				if el, ok := installedElement(cur, realizer.Installable{ID: actions[i].ID, Ref: derefRef(actions[i].Ref)}); ok && el.Resolution != nil {
					actions[i].Resolution = el.Resolution
				}
			}
		}
		activated := homeRef != nil && !homeRef.ActivationFailed
		if preparedHome != nil && preparedHome.prepareCaptured != nil {
			fields, contentErr := finalizeCapturedHomeManager(configSession, preparedHome, activated, homeBlocked, emitter)
			if fields != nil {
				configFields = fields
			}
			if contentErr != nil {
				resultErr = contentErr
				if homeRef != nil {
					homeRef.ActivationFailed = true
				}
			}
		}
		if current, ok := result.(*ApplyResult); ok {
			current.ConfigResultFields = configFields
		} else if lateActions := slices.Concat(actions, brew.laneActions(), unsupportedActions); resultErr != nil && (installAdvanced || pruneAdvanced || homeRef != nil ||
			configSession != nil && configSession.lastExecution != nil || slices.ContainsFunc(lateActions, ApplyAction.added)) {
			// The run changed something before it stopped, so the result names it. The summary
			// counts brew and unsupported apps, so the list names them too.
			result = &ApplyResult{
				Manifest: ApplyManifestRef{Path: flags.Manifest, Name: mf.Name}, Actions: lateActions,
				Summary:         ApplySummary{Total: totalApps, Success: successCount, Skipped: skippedCount, Failed: failedCount},
				ConfigModuleMap: configModuleMap, PackageModuleMap: packageModuleMap, RestoreModulesAvailable: restoreScope.modules(),
				Pruned: removed, toPrune: toPrune, ConfigResultFields: configFields, Warnings: availabilityWarnings,
			}
		}
		var persistErr error
		if installAdvanced || pruneAdvanced || homeRef != nil {
			persistErr = record(failedCount > 0 || resultErr != nil)
		}
		if err := brew.writeGeneration(history); err != nil && persistErr == nil {
			persistErr = err
		}
		if persistErr != nil {
			resultErr = provenanceWriteError(persistErr)
		}
	}()
	toAdd, unavailable, notAvailable := filterUnavailable(r, uniqueRefs(diff.ToAdd))
	availabilityWarnings = notAvailable
	for _, ins := range unavailable {
		reason := ins.why.Reason
		msg := fmt.Sprintf("Not installable from Nix on this host (%s)", reason)
		if reason == realizer.ReasonSourceUnreadable {
			msg = fmt.Sprintf("The package source %s could not be read, so this app was not installed.", ins.why.Source)
		}
		for _, i := range rows[ins.Ref] {
			emitter.EmitPackage(ins.Ref, driverName, "failed", reason, msg, actions[i].Name)
			actions[i].Status, actions[i].Reason, actions[i].Message = "failed", reason, msg
			failedCount++
		}
	}
	if len(toAdd) > 0 {
		// Resolve only the installable subset. Missing attributes must not
		// abort an independent package or make an inventory-only plan fetch inputs.
		if resolver, ok := r.(realizer.InputResolver); ok {
			var err error
			toAdd, err = resolver.Prepare(toAdd)
			if err != nil {
				return nil, inputResolutionError(err)
			}
			for _, ins := range toAdd {
				for _, i := range rows[ins.Ref] {
					actions[i].Resolution = ins.Resolution
				}
			}
		}
		for _, ins := range toAdd {
			for _, i := range rows[ins.Ref] {
				emitter.EmitPackage(ins.Ref, driverName, "installing", "", fmt.Sprintf("Installing %s", ins.Ref), actions[i].Name)
			}
		}
		res, realizeErr := realizer.RealizeThen(r, toAdd, func(res realizer.Result) {
			preparationCommitted, installAdvanced = true, true
			installGen, installedOn = res.ToGeneration, res.FromGeneration
			for position, ins := range toAdd {
				if _, own := res.Failed[position]; own {
					continue
				}
				for _, i := range rows[ins.Ref] {
					actions[i].Status = "installed"
				}
			}
			_ = record(true)
		})
		if realizeErr != nil {
			return nil, inputResolutionError(realizeErr)
		}
		failItem := func(ins realizer.Installable, failure realizer.ItemFailure) {
			reason, msg := itemFailureText(failure, names[ins.Ref], names)
			for _, i := range rows[ins.Ref] {
				emitter.EmitPackage(ins.Ref, driverName, "failed", reason, msg, actions[i].Name)
				actions[i].Status, actions[i].Reason, actions[i].Message = "failed", reason, msg
				failedCount++
			}
		}
		if res.Advanced && res.Err != nil {
			return nil, inputResolutionError(res.Err)
		}
		if res.Err != nil {
			if isSystemic(res.Err.Code) {
				// Whole-run infra failure: top-level error, stream truncates here.
				return nil, realizerEnvelopeError(res.Err)
			}
			// Nothing was installed. A package shown to be a cause keeps its own
			// reason; the others failed with the set.
			msg := "Install failed"
			if res.Err.Subcode != "" {
				msg = fmt.Sprintf("Install failed (%s)", res.Err.Subcode)
			}
			for position, ins := range toAdd {
				if failure, own := res.Failed[position]; own {
					failItem(ins, failure)
					continue
				}
				for _, i := range rows[ins.Ref] {
					emitter.EmitPackage(ins.Ref, driverName, "failed", "install_failed", msg, actions[i].Name)
					actions[i].Status, actions[i].Reason, actions[i].Message = "failed", "install_failed", msg
					failedCount++
				}
			}
		} else {
			for position, ins := range toAdd {
				if failure, own := res.Failed[position]; own {
					failItem(ins, failure)
					continue
				}
				for _, i := range rows[ins.Ref] {
					emitter.EmitPackage(ins.Ref, driverName, "installed", "", "Installed", actions[i].Name)
					actions[i].Status, actions[i].Reason = "installed", ""
					// Best-effort: parse the installed version from the post-realize set.
					if el, ok := installedElement(res.After, ins); ok {
						actions[i].Resolution = el.Resolution
						actions[i].Version = nix.StorePathVersion(el.Name, el.StorePaths)
					}
					successCount++
				}
			}
		}
	}

	// --- Phase 2c: Convergence (prune) ---
	// After install, optionally remove installed-but-undeclared drift from the
	// engine-managed set. Realizer-only and gated behind --confirm. Element names
	// removed this run are recorded in the Provisioning Generation below.
	if flags.Prune {
		pruner, perr := requirePruner(r)
		if perr != nil {
			return nil, perr
		}
		if !flags.Confirm {
			// Refuse the destructive prune; the install phase results stand.
			if cur, readErr := r.Current(); readErr == nil {
				toPrune = computeDrift(cur, desired)
			}
			return nil, envelope.NewError(
				envelope.ErrInternalError,
				"convergence (--prune) requires --confirm (it uninstalls undeclared packages)").
				WithRemediation("Re-run with --prune --confirm, or use --prune --dry-run to preview.")
		}
		cur, readErr := r.Current()
		if readErr != nil {
			return nil, envelope.NewError(envelope.ErrRealizerUnavailable, "Cannot determine package drift. Nothing was pruned.")
		}
		if drift := computeDrift(cur, desired); len(drift) > 0 {
			pres, removeErr := pruner.Remove(drift)
			if removeErr != nil {
				return nil, inputResolutionError(removeErr)
			}
			if pres.Advanced {
				preparationCommitted = true
				removed = drift
				pruneAdvanced = true
				pruneGen = pres.ToGeneration
				if previous == "" && installAdvanced && installedOn > 0 {
					previous = fmt.Sprint(installedOn) // two steps back, and not the one before
				}
				_ = record(true)
			}
			if pres.Err != nil {
				if isSystemic(pres.Err.Code) {
					return nil, realizerEnvelopeError(pres.Err)
				}
				return nil, envelope.NewError(envelope.ErrInstallFailed, "Convergence (prune) failed.").
					WithDetail(map[string]string{"subcode": pres.Err.Subcode, "stage": pres.Err.Stage, "raw": pres.Err.Raw})
			}
		}
	}

	// Already-present nix packages count as skipped in the apply phase.
	skippedCount += len(diff.Present)

	// Brew install lane — runs AFTER the nix generation committed, interleaving
	// its install items into THIS apply phase. A brew failure is per-item and
	// never rolls back or aborts the nix generation. Counts fold into the single
	// apply summary.
	brewInstalled, brewSkipped, brewFailed := brew.apply(history)
	successCount += brewInstalled
	skippedCount += brewSkipped
	failedCount += brewFailed
	skippedCount += len(unsupportedActions)

	emitter.EmitSummary("apply", successCount+skippedCount+failedCount, successCount, skippedCount, failedCount)
	var configErr *envelope.Error
	configFields, homeBlocked, configErr = executePreparedApplyConfigRestore(
		context.Background(), flags, runID, emitter, configSession, preparedHome, slices.Concat(actions, brew.laneActions()),
	)
	if configErr != nil {

		brewActions := brew.laneActions()
		resultActions := append(append([]ApplyAction{}, actions...), brewActions...)
		resultActions = append(resultActions, unsupportedActions...)
		return &ApplyResult{
			DryRun: false, Manifest: ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
			Summary:         ApplySummary{Total: totalApps, Success: successCount, Skipped: skippedCount, Failed: failedCount},
			Actions:         resultActions,
			ConfigModuleMap: configModuleMap, PackageModuleMap: packageModuleMap, RestoreModulesAvailable: restoreScope.modules(),
			Pruned: removed, ConfigResultFields: configFields, Warnings: availabilityWarnings,
		}, configErr
	}

	// --- Phase 3: Verify (read current generation) ---
	emitter.EmitPhase("verify")
	cur, _ := r.Current()
	verifyPass, verifyFail := 0, 0
	mac = newMacLook()
	for _, e := range entries {
		switch {
		case e.isManual:
			expanded, exists, _, verifyPathErr := lookForManualApp(e.app, false, mac)
			if verifyPathErr != nil {
				return nil, validationRuntimeIsolationFailure("apps.manual.verifyPath", "manual-verify", verifyPathErr)
			}
			if exists {
				emitter.EmitItem(e.app.ID, "manual", "present", "", fmt.Sprintf("Verified at %s", expanded), e.name)
				verifyPass++
			} else {
				emitter.EmitItem(e.app.ID, "manual", "failed", "missing", fmt.Sprintf("Missing at %s", expanded), e.name)
				verifyFail++
			}
		case e.isNix:
			if _, present := installedElement(cur, e.ins); present {
				emitter.EmitPackage(e.ins.Ref, driverName, "present", "", "Verified installed", e.name)
				verifyPass++
			} else {
				emitter.EmitPackage(e.ins.Ref, driverName, "failed", "missing", "Missing after apply", e.name)
				actions[e.row].notFound()
				verifyFail++
			}
		}
	}
	// Brew verify lane — re-detect presence, interleaved into THIS verify phase.
	brewPass, brewVerifyFail, brewVerifySkip := brew.verify()
	verifyPass += brewPass
	verifyFail += brewVerifyFail
	verifyUnsupportedDrivers(firstAppSlice(unsupportedApps), emitter)
	verifySkipped := brewVerifySkip + len(unsupportedActions)

	emitter.EmitSummary("verify", verifyPass+verifyFail+verifySkipped, verifyPass, verifySkipped, verifyFail)

	// --- Phase 4: Config (home-manager) ---
	// Realizer-only config stage, gated by --enable-restore AND a declared
	// home-manager input — either a direct homeManager.flake (#81) or a
	// homeManager.config the engine wraps into a generated flake (resolveHomeFlake).
	// The engine owns the home-manager invocation (the user installs nothing). A
	// backend without home-manager support simply does not implement HomeActivator
	// and this stage no-ops; the winget/driver path never reaches here. On failure
	// the stage mirrors the prune precedent: a systemic failure becomes a top-level
	// envelope error, anything else INSTALL_FAILED with raw text confined to
	// error.detail (the moat).
	var homeResult *ApplyHomeManager
	if activator, ok := r.(realizer.HomeActivator); ok && preparedHome != nil && preparedHome.flake != "" {
		flake, generated := preparedHome.flake, preparedHome.generated
		if preparedHome.ownershipAction == nil {
			if ownershipErr := preparedHome.observeOwnership(r); ownershipErr != nil {
				return nil, homeOwnershipError(ownershipErr)
			}
		}
		if preparedHome.ownershipAction != nil {
			emitter.EmitPhase("config")
			emitter.EmitItem(flake, driverName, "action_required", "external_home_manager", preparedHome.ownershipAction.Message, "home-manager")
			emitter.EmitSummary("config", 1, 0, 1, 0)
			homeResult = &ApplyHomeManager{
				Flake: flake, Generated: generated, Activated: false,
				OwnershipAction: preparedHome.ownershipAction,
			}
		} else if homeBlocked.reason != "" {
			emitter.EmitPhase("config")
			emitter.EmitItem(flake, driverName, "failed", homeBlocked.reason.String(), homeManagerBlockMessage(homeBlocked), "home-manager")
			emitter.EmitSummary("config", 1, 0, 0, 1)
			homeResult = &ApplyHomeManager{Flake: flake, Generated: generated, Activated: false}
		} else {
			emitter.EmitPhase("config")
			emitter.EmitItem(flake, driverName, "configuring", "", "Activating home-manager configuration", "home-manager")
			preparedHome.activationAttempted = true
			var hmGen int
			var aerr error
			if preparer, ok := r.(realizer.HomePreparer); ok && preparedHome.resolution != nil {
				hmGen, aerr = preparer.ActivatePreparedHome(preparedHome.resolution)
			} else {
				hmGen, aerr = activator.ActivateHome(flake)
			}
			if hmGen > 0 {
				preparationCommitted = true
				homeRef = homeGenerationReference(flags, mf, preparedHome, hmGen)
				homeRef.ActivationFailed = aerr != nil
				if failure, ok := aerr.(*realizer.Error); ok && failure.Stage == "activation" {
					homeRef = preserveHomeManagerRetryIdentity(homeRef)
				}
				_ = record(true)
			}
			if aerr != nil {
				rerr, ok := aerr.(*realizer.Error)
				if !ok || rerr == nil {
					rerr = &realizer.Error{Code: envelope.ErrInstallFailed, Raw: aerr.Error()}
				}
				if rerr.Stage == "commit" {
					preparationCommitted = true
					if homeRef == nil && preparedHome.previousHome != nil && preparedHome.previousHome.Generation > 0 {
						// Invalidate historical completion without claiming that its
						// generation is the unobserved post-state.
						copyRef := *preparedHome.previousHome
						copyRef.ActivationFailed = true
						homeRef = &copyRef
					}
				}
				emitter.EmitItem(flake, driverName, "failed", "install_failed", "Home-manager configuration activation failed", "home-manager")
				emitter.EmitSummary("config", 1, 0, 0, 1)
				if rerr.Subcode == "home-ownership" {
					return nil, homeOwnershipError(rerr)
				}
				if isSystemic(rerr.Code) {
					return nil, realizerEnvelopeError(rerr)
				}
				if rerr.Code == realizer.ErrInputProvenanceUnresolved {
					return nil, inputResolutionError(rerr)
				}
				return nil, homeActivationError(rerr)
			}
			homeResult = &ApplyHomeManager{Flake: flake, Generated: generated, Activated: true}
			emitter.EmitItem(flake, driverName, "configured", "", fmt.Sprintf("Activated home-manager generation %d", hmGen), "home-manager")
			emitter.EmitSummary("config", 1, 1, 0, 0)
		}
	}

	// Finalization records backend changes together, including later failures.

	brewActions := brew.laneActions()

	// Append the brew actions to the realizer actions for the result envelope.
	actions = append(actions, brewActions...)
	actions = append(actions, unsupportedActions...)

	blockErr := homeManagerBlockError(homeBlocked, preparedHome.blockDiagnostic())
	if cause, _ := homeBlocked.leaves(); cause != "" {
		blockErr.Message += " " + packagesOnlyNote
	}
	return &ApplyResult{
		DryRun:                  false,
		Manifest:                ApplyManifestRef{Path: flags.Manifest, Name: mf.Name},
		Summary:                 ApplySummary{Total: totalApps, Success: successCount, Skipped: skippedCount, Failed: failedCount},
		Actions:                 actions,
		ConfigModuleMap:         configModuleMap,
		PackageModuleMap:        packageModuleMap,
		RestoreModulesAvailable: restoreScope.modules(),
		Pruned:                  removed,
		HomeManager:             homeResult,
		ConfigResultFields:      configFields,
		Warnings:                availabilityWarnings,
	}, blockErr
}

// homeManagerBlockMessage and homeManagerBlockError report why the selected Home
// Manager activation did not run: a known overlap, or a built tree that could not
// be checked. Both name the stable reason; the raw read error stays in error.detail.
func homeManagerBlockMessage(block configRestoreBlock) string {
	if cause, remediation := block.leaves(); cause != "" {
		return cause + " " + remediation
	}
	if block.reason == planner.ReasonTargetDetectionFailed {
		return "Home-manager targets could not be checked against another selected settings writer"
	}
	return "Home-manager targets overlap another selected settings writer"
}

func homeManagerBlockError(block configRestoreBlock, diagnostic string) *envelope.Error {
	if block.reason == "" {
		return nil
	}
	message := "Another part of this setup writes the same files as its Home Manager configuration."
	detail := map[string]string{"reason": block.reason.String()}
	if cause, remediation := block.leaves(); cause != "" {
		return envelope.NewError(envelope.ErrRestoreFailed, cause).WithDetail(detail).WithRemediation(remediation)
	}
	if block.reason == planner.ReasonTargetDetectionFailed {
		message = "The Home Manager activation could not be checked against other selected settings writers."
		if diagnostic != "" {
			detail["diagnostic"] = diagnostic
		}
	}
	return envelope.NewError(envelope.ErrRestoreFailed, message).WithDetail(detail)
}

func inputResolutionError(err error) *envelope.Error {
	code := realizer.ErrInputProvenanceUnresolved
	detail := map[string]string{"raw": err.Error()}
	if rerr, ok := err.(*realizer.Error); ok {
		code = rerr.Code
		detail = map[string]string{"raw": rerr.Raw, "stage": rerr.Stage, "subcode": rerr.Subcode}
		if rerr.Stage == "commit" {
			return envelope.NewError(code, "State committed, but its native identity could not be verified.").WithDetail(map[string]interface{}{"committed": true, "raw": rerr.Raw})
		}
	}
	if detail["subcode"] == "network" {
		return envelope.NewError(code, noNetwork).WithDetail(detail).WithRemediation(checkNetwork)
	}
	return envelope.NewError(code, "The requested input could not be frozen before mutation.").WithDetail(detail)
}

// What a person reads when the package manager reached no server. The detail has its own words.
const (
	noNetwork    = "Endstate could not get what it needs from the internet."
	checkNetwork = "Check the internet connection, then try again."
)

func installedElement(set realizer.Set, item realizer.Installable) (realizer.Element, bool) {
	for _, element := range set.Elements {
		if realizer.Matches(element, item) {
			return element, true
		}
	}
	for key, element := range set.Elements {
		if element.ID == "" && (key == leafAttr(item.Ref) || leafAttr(element.AttrPath) == leafAttr(item.Ref)) && realizer.HoldsSelectedOutputs(element, item.Ref) {
			return element, true
		}
	}
	return realizer.Element{}, false
}

func homeManagerOwnsActive(home *provision.HomeGenRef, active realizer.HomeObservation) bool {
	if home == nil || !active.Present {
		return false
	}
	if !hasHomeOutputIdentity(home) {
		return home.Generation == active.Generation
	}
	return home.ActivationOutput != "" && active.ActivationOutput == home.ActivationOutput
}

func hasHomeOutputIdentity(home *provision.HomeGenRef) bool {
	return home.Kind != "" || home.ActivationOutput != ""
}

// New provenance uses the active output. Once it exists, legacy generation-only
// records cannot grant ownership to an unmatched native output. A positive
// nativeGeneration also selects that exact historical generation for retries.
func matchingHomeManagerReference(generations []*provision.Generation, activeOutput string, nativeGeneration int) (*provision.HomeGenRef, bool) {
	outputHistory := false
	for _, generation := range generations {
		if generation == nil || generation.HomeManager == nil || !hasHomeOutputIdentity(generation.HomeManager) {
			continue
		}
		outputHistory = true
		home := generation.HomeManager
		if nativeGeneration > 0 && home.Generation != nativeGeneration {
			continue
		}
		if home.ActivationOutput != "" && home.ActivationOutput == activeOutput {
			return home, true
		}
	}
	return nil, outputHistory
}

// An unchanged profile keeps its known source identity. A failed retry must not
// attribute freshly evaluated, unused inputs to that already-active output.
func preserveHomeManagerRetryIdentity(home *provision.HomeGenRef) *provision.HomeGenRef {
	if generations, err := listGenerationsFn(); err == nil {
		if previous, _ := matchingHomeManagerReference(generations, home.ActivationOutput, home.Generation); previous != nil {
			copyRef := *previous
			copyRef.ActivationFailed = home.ActivationFailed
			return &copyRef
		}
	}
	// Without exact history, only the observed native identity is proved. Losing
	// source recovery costs a warning; inventing it could restore unused inputs.
	return &provision.HomeGenRef{
		Generation:       home.Generation,
		ActivationOutput: home.ActivationOutput,
		ActivationFailed: home.ActivationFailed,
	}
}

func settingsDigest(settings *manifest.HomeManagerSettings) string {
	data, err := json.Marshal(settings)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func homeGenerationReference(flags ApplyFlags, mf *manifest.Manifest, home *preparedHomeManager, generation int) *provision.HomeGenRef {
	_, name, _ := strings.Cut(home.flake, "#")
	result := &provision.HomeGenRef{Flake: home.flake, Generation: generation, Generated: home.generated, Platform: runtime.GOOS, System: nix.System(), ConfigIdentity: name, Resolution: home.resolution, Kind: "flake"}
	result.FileExpectations = home.fileExpectations
	if home.resolution != nil && len(home.resolution.Outputs) == 1 {
		result.ActivationOutput = home.resolution.OutputPaths[home.resolution.Outputs[0]]
	}
	if home.generated {
		result.Kind = "config"
		// Captured placements are disposable: a composed record keeps only the explicit declaration, if any.
		if mf.HomeManager != nil {
			result.Config = mf.HomeManager.Config
			result.Secrets = mf.HomeManager.Secrets
		}
		if mf.HomeManager != nil && mf.HomeManager.Settings != nil {
			result.Kind = "settings"
			result.SourceManifest, _ = filepath.Abs(cmp.Or(flags.save, flags.Manifest))
			result.SettingsDigest = settingsDigest(mf.HomeManager.Settings)
		}
	}
	return result
}

// WarningAvailabilityCheckFailed reports that the backend could not run the
// pre-switch availability check, so the whole set went to the switch unfiltered.
const WarningAvailabilityCheckFailed = "availability_check_failed"

// WarningSourceUnreadable names a package source that the backend could not read
// and holds the cause. The apps of that source carry the reason of the same name.
const WarningSourceUnreadable = realizer.ReasonSourceUnreadable

type unavailableInstallable struct {
	realizer.Installable
	why realizer.Unavailability
}

// filterUnavailable removes the installables the realizer reports it cannot
// realize, so one unfree or missing attribute does not fail the atomic switch
// for the rest. A failed check is fail-open: the switch then reports.
func filterUnavailable(r realizer.Realizer, toAdd []realizer.Installable) ([]realizer.Installable, []unavailableInstallable, []CommandWarning) {
	checker, ok := r.(realizer.AvailabilityChecker)
	if !ok || len(toAdd) == 0 {
		return toAdd, nil, nil
	}
	answers, err := checker.Unavailable(toAdd)
	if err != nil {
		return toAdd, nil, []CommandWarning{{Code: WarningAvailabilityCheckFailed, Driver: r.Name(),
			Message: "The pre-install availability check failed, so every package was sent to the install: " + err.Error()}}
	}
	var keep []realizer.Installable
	var dropped []unavailableInstallable
	var warnings []CommandWarning
	warned := map[string]bool{}
	for _, ins := range toAdd {
		why, bad := answers[ins.Ref]
		if !bad {
			keep = append(keep, ins)
			continue
		}
		dropped = append(dropped, unavailableInstallable{Installable: ins, why: why})
		if why.Reason == realizer.ReasonSourceUnreadable && !warned[why.Source] {
			warned[why.Source] = true
			plain := ""
			if why.Offline {
				plain = noNetwork + " " + checkNetwork
			}
			warnings = append(warnings, CommandWarning{Code: WarningSourceUnreadable, Driver: r.Name(), Source: why.Source, plain: plain,
				Message: fmt.Sprintf("The package source %s could not be read, so its apps were not installed. It did not answer, or it holds no usable flake: %s", why.Source, why.Cause)})
		}
	}
	return keep, dropped, warnings
}
