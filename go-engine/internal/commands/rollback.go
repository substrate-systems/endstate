// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// untrackedDepsWarning is surfaced by best-effort package-driver rollback paths:
// package-manager-pulled transitive dependencies and co-installs are not recorded
// in a Provisioning Generation, so a best-effort rollback may leave them behind.
const untrackedDepsWarning = "Package-manager-pulled transitive dependencies and co-installs are not tracked and may remain installed."

// rollbackDriverFn is the named-driver construction seam used only after a
// rollback target has been resolved. Keeping it lazy means dry-run can preview
// recorded generations even when one of their package managers is unavailable.
var rollbackDriverFn = func(name string) (driver.Driver, error) {
	return selectDriver(hostOSFn(), name)
}

// RollbackFlags holds the parsed CLI flags for the rollback command.
type RollbackFlags struct {
	selection *rollbackSelection
	reverting string
	RunID     string
	// To is the engine Provisioning Generation number to roll back to. Empty
	// means roll back to the immediately previous version.
	To string
	// Confirm gates the (state-changing) rollback; without it the command refuses.
	Confirm bool
	// DryRun previews the resolved target without changing any state and without
	// requiring Confirm.
	DryRun bool
	// EnableRestore opts rollback into ALSO reverting the home-manager config
	// recorded in the target generation (realizer backends only), symmetric with
	// `apply --enable-restore`. Without it, rollback is package-only. Config
	// rollback requires an explicit --to <generation>.
	EnableRestore bool
	// Events controls streaming event output. Accepted for parity; rollback does
	// not stream a per-item sequence (it is a single whole-set operation).
	Events string
}

// RollbackResult is the data payload for the rollback command JSON envelope.
// The native (realizer) path populates FromNative/ToNative; the best-effort
// package-driver path populates RemovedRefs/FailedRefs/Partial/Warning.
type RollbackResult struct {
	Warnings         []CommandWarning  `json:"warnings,omitempty"`
	Settings         []portable.Result `json:"settings,omitempty"`
	DryRun           bool              `json:"dryRun"`
	Backend          string            `json:"backend"`
	TargetGeneration int               `json:"targetGeneration,omitempty"` // engine generation resolved from --to; 0 = previous
	// Native (realizer) rollback fields.
	FromNative    string `json:"fromNative,omitempty"` // backend-native version before rollback
	ToNative      string `json:"toNative,omitempty"`   // native version targeted (dry-run) or active after
	NewGeneration int    `json:"newGeneration,omitempty"`
	// Best-effort package-driver rollback fields.
	RemovedRefs []string `json:"removedRefs,omitempty"` // refs uninstalled (or, on --dry-run, that would be uninstalled)
	FailedRefs  []string `json:"failedRefs,omitempty"`  // refs whose uninstall failed
	Partial     bool     `json:"partial,omitempty"`     // true when any targeted uninstall failed
	Warning     string   `json:"warning,omitempty"`     // best-effort caveat (untracked dependencies)

	// RemovedPackages names each package the rollback removes (on --dry-run,
	// would remove) by the app that asked for it and by its package ref.
	RemovedPackages []RollbackPackage `json:"removedPackages,omitempty"`

	// HomeManager carries the opt-in (--enable-restore) home-manager config
	// rollback outcome; nil when no config stage ran.
	HomeManager *RollbackHomeResult `json:"homeManager,omitempty"`
}

// RollbackPackage names a package a rollback removes: the app the manifest
// declared and the reference its backend holds.
type RollbackPackage struct {
	ID  string `json:"id,omitempty"`
	Ref string `json:"ref"`
}

// RollbackHomeResult is the home-manager config-rollback portion of a rollback.
// On --dry-run it reports the target (recorded) generation that would be
// re-activated; on a real run it also reports the new (forward) generation.
type RollbackHomeResult struct {
	TargetGeneration   int    `json:"targetGeneration"`        // recorded home-manager generation being reverted to
	NewGeneration      int    `json:"newGeneration,omitempty"` // new forward generation after re-activation (0 on dry-run)
	Flake              string `json:"flake,omitempty"`         // the config that was/would be re-activated
	Config             string `json:"config,omitempty"`        // the user's declared home.nix, when the recorded config was engine-generated
	Reactivated        bool   `json:"reactivated"`             // true when the config was actually re-activated
	ViaFallback        bool   `json:"viaFallback,omitempty"`   // true when re-activated from the recorded flake because the snapshot was unavailable
	Verification       string `json:"verification,omitempty"`  // verified | unverified; declared-file bytes only
	VerificationReason string `json:"verificationReason,omitempty"`
}

// RunRollback reverts the installed package set to a prior Provisioning
// Generation, and the app preferences of a run with them. What a restore wrote (whole
// files, registry values, desktop settings) and its backups are for RunRevert. The one
// exception is a restore that was interrupted: a rollback that writes preferences or
// activates a Home Manager generation first undoes it, as every command that restores does.
//
// Two strategies, both keyed off the recorded Provisioning Generations:
//   - Native (realizer, e.g. Nix): atomic `nix profile rollback` to the engine
//     generation's recorded native anchor (the user never references a Nix
//     version — the moat).
//   - Best-effort (per-package drivers): select generations after the target (or
//     the newest apply RunID), group addedRefs by their recorded backend, and
//     uninstall each group through that backend (non-atomic, failure-tolerant).
//
// Dispatch: a host with a realizer uses the native path exclusively; otherwise
// the best-effort path resolves history first and constructs only the recorded
// drivers it needs. This lets a named backend roll back independently of the
// platform default.
func RunRollback(flags RollbackFlags) (interface{}, *envelope.Error) {
	return answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runRollback(notes, flags) })
}

func runRollback(notes *commandNotes, flags RollbackFlags) (interface{}, *envelope.Error) {
	if flags.RunID != "" && flags.To != "" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "Choose either a run or a generation.")
	}
	if !flags.DryRun && flags.Confirm && currentValidationMode == nil {
		unlock, e := lockMachineState()
		if e != nil {
			return nil, e
		}
		defer unlock()
	}
	if err := flags.selectRollback(); err != nil {
		return nil, err
	}
	if flags.selection.target == nil {
		return undoSettings(notes, flags, flags.selection.pending)
	}
	return rollbackPackages(notes, flags)
}

type rollbackSelection struct {
	target     *provision.Generation
	pending    []*provision.Generation
	checkpoint *provision.Generation
}

// Preview and execution must interpret the same selector against the same history.
func (flags *RollbackFlags) selectRollback() *envelope.Error {
	if flags.selection != nil {
		return nil
	}
	all, err := provision.List()
	if err != nil {
		return envelope.NewError(envelope.ErrInternalError, "Cannot read provisioning history.")
	}
	s := &rollbackSelection{}
	if flags.To != "" {
		n, err := strconv.Atoi(strings.TrimSpace(flags.To))
		if err != nil || n <= 0 {
			return envelope.NewError(envelope.ErrGenerationNotFound, "Invalid generation number.")
		}
		for _, g := range all {
			if g.Number == n {
				s.target = g
				break
			}
		}
		if s.target == nil {
			return envelope.NewError(envelope.ErrGenerationNotFound, fmt.Sprintf("No Provisioning Generation numbered %d.", n))
		}
	}
	type identity struct {
		backend string
		pkg     provision.PackageRecord
	}
	removed := map[identity]bool{}
	done := map[string]bool{}
	nativeBoundary := 0
	seenNative := false
	for _, g := range all {
		if s.target != nil && g.Number < s.target.Number {
			break
		}
		backend := strings.ToLower(strings.TrimSpace(g.Backend))
		if g.Rollback {
			if g.RevertsRunID != "" {
				done[g.RevertsRunID] = true
			}
			if g.RevertedNativeAfter != nil {
				if !seenNative {
					s.checkpoint = g
				}
				// Older additions above the earliest committed boundary are already retired.
				if !seenNative || *g.RevertedNativeAfter < nativeBoundary {
					nativeBoundary = *g.RevertedNativeAfter
				}
				seenNative = true
			}
			for _, pkg := range rollbackRecords(backend, g.RemovedPackages, g.RemovedRefs) {
				removed[identity{backend, pkg}] = true
			}
			continue
		}
		if done[g.RunID] {
			continue
		}
		if s.target != nil {
			if g.Backend == settingsBackend {
				return envelope.NewError(envelope.ErrConfirmationRequired, "Undo the latest run with --enable-restore before crossing a settings generation.")
			}
			if g.Number == s.target.Number {
				break
			}
		}
		if g.Native != "" {
			if seenNative && g.Number > nativeBoundary {
				continue
			}
			if s.checkpoint == nil {
				seenNative = true
				nativeBoundary = g.Number
			}
		}
		if len(g.AddedRefs)+len(g.AddedPackages) != 0 && g.Native == "" {
			copy := *g
			copy.AddedRefs, copy.AddedPackages = nil, nil
			for _, pkg := range rollbackRecords(backend, g.AddedPackages, g.AddedRefs) {
				if !removed[identity{backend, pkg}] {
					copy.AddedRefs = append(copy.AddedRefs, pkg.Ref)
					copy.AddedPackages = append(copy.AddedPackages, pkg)
				}
			}
			if len(copy.AddedRefs) == 0 {
				continue
			}
			g = &copy
		}
		if s.target == nil && len(s.pending) > 0 && (g.RunID == "" || g.RunID != s.pending[0].RunID) {
			continue
		}
		s.pending = append(s.pending, g)
	}
	if s.target == nil {
		if len(all) > 0 && len(s.pending) == 0 {
			return envelope.NewError(envelope.ErrGenerationNotFound, "There is no outstanding apply run.")
		}
		if flags.RunID != "" && (len(s.pending) == 0 || s.pending[0].RunID != flags.RunID) {
			return envelope.NewError(envelope.ErrGenerationNotFound, "Only the newest outstanding apply run can be undone.")
		}
	}
	flags.selection = s
	return nil
}

func rollbackRecords(backend string, records []provision.PackageRecord, refs []string) []provision.PackageRecord {
	if len(records) == 0 {
		for _, ref := range refs {
			records = append(records, provision.PackageRecord{Ref: ref})
		}
	}
	if backend == "winget" {
		for i, pkg := range records {
			records[i].Source = packagesource.ResolveWinget(pkg.Ref, pkg.Source)
		}
	}
	return records
}

func rollbackPackages(notes *commandNotes, flags RollbackFlags) (interface{}, *envelope.Error) {
	if r, rerr := newRealizerFn(); rerr == nil {
		return runRealizerRollback(notes, flags, r)
	}
	return runDriverRollback(flags, nil, nil)
}

// runRealizerRollback performs a native, atomic rollback via a realizer that
// advertises native rollback (Nix). The target is identified by engine
// generation number and mapped to the backend-native anchor.
func runRealizerRollback(notes *commandNotes, flags RollbackFlags, r realizer.Realizer) (result interface{}, resultErr *envelope.Error) {
	// Native rollback capability is checked only after history routing decides a
	// native package lane is selected. Brew-only runs do not require it.
	rb, hasNativeRollbacker := r.(provision.Rollbacker)

	// Resolve the native target version from the engine generation number.
	target := -1                               // backend-native version; -1 == previous
	targetGen := 0                             // engine generation number; 0 == unspecified (previous)
	hasPackageTarget := true                   // false for a config-only target generation (no native anchor)
	var targetGeneration *provision.Generation // the resolved generation (config rollback reads its HomeManager ref)
	var bareRunGenerations []*provision.Generation
	var expectedNative string
	if err := flags.selectRollback(); err != nil {
		return nil, err
	}
	selection := flags.selection
	if gen := selection.target; gen != nil {
		targetGen = gen.Number
		targetGeneration = gen
		// A config-only generation (a config apply that installed/pruned nothing)
		// records no native anchor; that is not an error when --enable-restore will
		// roll its config back. The "nothing to roll back" rejection is deferred
		// until config eligibility is known.
		if native, nerr := strconv.Atoi(gen.Native); gen.Native != "" && nerr == nil {
			target = native
		} else {
			hasPackageTarget = false
		}
	} else {
		bareRunGenerations = selection.pending
		if len(bareRunGenerations) > 0 {
			hasPackageTarget = false
			targetGen = bareRunGenerations[0].Number - 1
			for _, g := range bareRunGenerations {
				if g.Number-1 < targetGen {
					targetGen = g.Number - 1
				}
				if strings.EqualFold(strings.TrimSpace(g.Backend), strings.TrimSpace(r.Name())) {
					native := strings.TrimSpace(g.Native)
					if _, err := strconv.Atoi(native); native != "" && err == nil {
						hasPackageTarget = true
						if g.PreviousNative != "" {
							n, err := strconv.Atoi(g.PreviousNative)
							if err != nil || n < 0 {
								return nil, envelope.NewError(envelope.ErrRollbackFailed, "The previous package generation is invalid.")
							}
							expectedNative = native
							target = n
						}
					}
				}
			}
		}
	}

	if hasPackageTarget && (!hasNativeRollbacker || !nativeRollbackCapable(r)) {
		return nil, envelope.NewError(envelope.ErrRollbackUnsupported,
			fmt.Sprintf("The %s backend does not support native rollback.", r.Name())).
			WithRemediation("Rollback requires a backend that advertises native rollback (e.g. Nix).")
	}

	// Config rollback eligibility, validated BEFORE any mutation (--enable-restore
	// opts rollback into ALSO reverting the home-manager config recorded in the
	// target generation; it is realizer-only and requires an explicit --to so there
	// is a recorded config to revert to).
	var homeRef *provision.HomeGenRef
	if flags.EnableRestore {
		if targetGeneration == nil {
			return nil, envelope.NewError(envelope.ErrGenerationNotFound,
				"Home-manager config rollback requires an explicit target generation.").
				WithRemediation("Re-run with --to <generation> (see 'endstate generations'); bare rollback is package-only.")
		}
		homeRef = targetGeneration.HomeManager
		if homeRef != nil {
			if _, ok := r.(realizer.HomeRollbacker); !ok {
				return nil, envelope.NewError(envelope.ErrRollbackUnsupported,
					fmt.Sprintf("The %s backend does not support home-manager config rollback.", r.Name())).
					WithRemediation("Config rollback requires a backend that can re-activate a home-manager configuration (e.g. Nix).")
			}
		}
	}

	// Per-package side lanes (Brew, Flatpak), composed with native rollback.
	// Explicit rollback removes their additions after the numbered boundary.
	// Bare rollback removes only the additions of the newest non-rollback runId
	// group, matching the native "previous" step when that apply also committed
	// a Nix generation.
	sideLanes := sideRollbackLanes(selection.pending)
	if checkpoint := selection.checkpoint; checkpoint != nil && checkpoint.Partial && (selection.target == nil || *checkpoint.RevertedNativeAfter == targetGen) {
		cur, err := r.Current()
		if err != nil || checkpoint.Native == "" || strconv.Itoa(cur.Generation) != checkpoint.Native {
			return nil, envelope.NewError(envelope.ErrRollbackFailed, "The managed profile changed after the partial rollback.")
		}
		if selection.target != nil {
			hasPackageTarget = false
		}
	}
	sideRefs := sideRollbackRefs(sideLanes)
	// The native switch removes what its generations installed; the preview and
	// the live result name the same packages.
	var nativeRefs []string
	if hasPackageTarget {
		nativeRefs = nativeRollbackRefs(r.Name(), selection.pending)
	}

	// Nothing to roll back: a target generation with no native anchor, no eligible
	// config rollback, AND no side-lane refs to uninstall. Preserves the
	// package-only "no native anchor" rejection while letting a config-only
	// generation be reverted under --enable-restore and a side-lane-only target
	// uninstall its later refs.
	if !hasPackageTarget && homeRef == nil && len(sideRefs) == 0 {
		return nil, envelope.NewError(envelope.ErrGenerationNotFound,
			fmt.Sprintf("Generation %d has no native rollback anchor.", targetGen)).
			WithRemediation("Only generations committed by a native-rollback backend can be rolled back to.")
	}

	// Best-effort current native version for reporting.
	fromNative := ""
	var initial []string
	var before *realizer.Set // nil when the read failed
	if hasPackageTarget {
		if cur, err := r.Current(); err == nil {
			before = &cur
			fromNative = strconv.Itoa(cur.Generation)
			if target == 0 {
				for key := range cur.Elements {
					initial = append(initial, key)
				}
			}
		}
		if flags.To == "" && len(bareRunGenerations) == 0 && (fromNative == "" || fromNative == "0" || fromNative == "1") {
			return nil, envelope.NewError(envelope.ErrGenerationNotFound, "No previous package generation could be established.")
		}
		if expectedNative != "" && fromNative != expectedNative {
			return nil, envelope.NewError(envelope.ErrRollbackFailed, "The managed profile changed after this run. No packages were removed.")
		}
	}

	toNative := ""
	if hasPackageTarget {
		toNative = "previous"
		if target == 0 {
			toNative = "empty"
		}
		if target > 0 {
			toNative = strconv.Itoa(target)
		}
	}

	if flags.DryRun {
		if homeRef != nil {
			if _, heldErr := guardHomeRollback(notes, homeRef, true, ""); heldErr != nil {
				return nil, heldErr
			}
		}
		res := &RollbackResult{
			DryRun:           true,
			Backend:          realizerRollbackBackend(r.Name(), hasPackageTarget, sideLanes),
			TargetGeneration: targetGen,
			FromNative:       fromNative,
			ToNative:         toNative,
		}
		if flags.EnableRestore && homeRef != nil {
			res.HomeManager = &RollbackHomeResult{
				TargetGeneration: homeRef.Generation,
				Flake:            homeRef.Flake,
				Config:           homeRef.Config,
			}
		}
		// The preview names every package the undo removes: the native switch
		// takes the packages its generations installed, and each side lane
		// uninstalls its own refs.
		removing := append(append([]string(nil), nativeRefs...), sideRefs...)
		if len(removing) > 0 {
			res.RemovedRefs = removing
			res.RemovedPackages = namedRollbackPackages(removing, selection.pending)
		}
		if len(sideRefs) > 0 {
			res.Warning = untrackedDepsWarning
		}
		return res, nil
	}

	if !flags.Confirm {
		return nil, envelope.NewError(envelope.ErrInternalError,
			"rollback requires --confirm to acknowledge that it changes the installed package set").
			WithRemediation("Re-run with --confirm, or use --dry-run to preview the target.")
	}

	rollbackRunID := buildRunID("rollback")
	if homeRef != nil {
		// Checked before the packages change, like every other refusal of the config part.
		release, heldErr := guardHomeRollback(notes, homeRef, false, rollbackRunID)
		defer release()
		if heldErr != nil {
			return nil, heldErr
		}
	}
	nativeCommitted := false
	var newHomeRef *provision.HomeGenRef
	defer func() {
		if !nativeCommitted && newHomeRef == nil {
			return
		}
		cur, readErr := r.Current()
		native := ""
		if nativeCommitted && readErr == nil {
			native = strconv.Itoa(cur.Generation)
		}
		retry := ""
		if nativeCommitted && resultErr != nil && result == nil {
			// The profile was switched before the configuration failed.
			var after *realizer.Set
			if readErr == nil {
				after = &cur
				// Without this read the history has no generation, and a second run is refused.
				retry = " If you can fix the cause, run the same rollback again to finish it."
			}
			switched, removed := profileSwitch(before, after, nativeRefs)
			if switched {
				resultErr.Message += " Before that, this command switched the package profile."
			}
			if len(removed) > 0 {
				resultErr.Message += " It removed: " + strings.Join(removed, ", ") + "."
			}
			result = &RollbackResult{Backend: r.Name(), TargetGeneration: targetGen, FromNative: fromNative, ToNative: native,
				RemovedRefs: removed, RemovedPackages: namedRollbackPackages(removed, flags.selection.pending), Partial: true}
		}
		partial := resultErr != nil
		if payload, ok := result.(*RollbackResult); ok && payload != nil {
			partial = partial || payload.Partial
		}
		var boundary *int
		if nativeCommitted {
			boundary = &targetGen
		}
		number, err := appendRollbackGeneration(rollbackRunID, r.Name(), cur, native, newHomeRef, partial, flags.reverting, boundary)
		if err != nil {
			unsaved := provenanceWriteError(err)
			if resultErr != nil {
				unsaved.Message = resultErr.Message + " " + unsaved.Message + retry
			}
			resultErr = unsaved
			return
		}
		if resultErr != nil {
			resultErr.Message += retry
		}
		if payload, ok := result.(*RollbackResult); ok && number > payload.NewGeneration {
			payload.NewGeneration = number
		}
	}()

	// Packages first (mirrors apply's package-then-config ordering). Skipped for a
	// config-only target generation, which has no native package anchor.
	if hasPackageTarget {
		// Nix has no generation before its first installation. Remove only
		// the elements in the unchanged first generation to restore the empty set.
		if target == 0 {
			pruner, e := requirePruner(r)
			if e != nil {
				return nil, e
			}
			if len(initial) == 0 {
				return nil, envelope.NewError(envelope.ErrRollbackFailed, "The initial package list is unavailable.")
			}
			result, err := pruner.Remove(initial)
			if err != nil || result.Err != nil || !result.Advanced {
				return nil, envelope.NewError(envelope.ErrRollbackFailed, "Could not restore the empty package profile.")
			}
		} else if err := rb.Rollback(target); err != nil {
			return nil, rollbackError(err)
		}
		nativeCommitted = true
		defer func() {
			if v, ok := result.(*RollbackResult); ok && v != nil {
				v.Warnings = append(v.Warnings, profileLinkWarnings(r, false)...)
			}
		}()
	}

	// Config (opt-in): re-activate the home-manager config recorded in the target
	// generation. Mints a new forward home-manager generation (append-only).
	var homeResult *RollbackHomeResult
	if flags.EnableRestore && homeRef != nil {
		previousHome := homeRef
		// Recover current historical completion without gating an explicit rollback.
		if observer, ok := r.(realizer.HomeObserver); ok {
			if active, err := observer.ObserveHome(); err == nil && active.Present {
				if history, err := listGenerationsFn(); err == nil {
					previous, outputHistory := matchingHomeManagerReference(history, active.ActivationOutput, active.Generation)
					if previous == nil {
						previous, _ = matchingHomeManagerReference(history, active.ActivationOutput, 0)
					}
					if !outputHistory {
						for _, generation := range history {
							if generation != nil && homeManagerOwnsActive(generation.HomeManager, active) {
								previous = generation.HomeManager
								break
							}
						}
					}
					if previous != nil {
						previousHome = previous
					}
				}
			}
		}
		newGen, viaFallback, herr := rollbackHomeConfig(r, homeRef)
		if newGen == 0 && herr != nil && previousHome.Generation > 0 {
			if detail, ok := herr.Detail.(map[string]interface{}); ok && detail["stage"] == "commit" {
				// This invalidates the recovered historical completion;
				// it supplies no new native identity for the unreadable outcome.
				copyRef := *previousHome
				copyRef.ActivationFailed = true
				newHomeRef = &copyRef
			}
		}
		verification, verificationReason := "verified", ""
		if herr == nil {
			reason, message := checkHomeFileExpectations(homeRef.FileExpectations)
			if reason == "file_expectations_unavailable" {
				verification, verificationReason = "unverified", reason
			} else if reason != "" {
				herr = envelope.NewError(envelope.ErrRollbackFailed, "Home Manager reactivated, but its declared files did not verify.").
					WithDetail(map[string]string{"reason": reason, "message": message, "stage": "verification"})
			}
		}
		if newGen > 0 {
			copyRef := *homeRef
			copyRef.Generation = newGen
			copyRef.ActivationFailed = herr != nil
			newHomeRef = &copyRef
			if homeRef.Kind == "" {
				// The backend proved the forward generation. A later enrichment
				// read cannot erase it or prove that the old output remains active.
				newHomeRef.ActivationOutput = ""
				reader, ok := r.(realizer.HomeObserver)
				if !ok {
					newHomeRef.ActivationFailed = true
					return nil, homeRollbackError(&realizer.Error{Code: realizer.ErrInputProvenanceUnresolved, Subcode: "home-ownership", Stage: "commit", Raw: "the backend cannot observe the reactivated Home Manager profile"})
				}
				active, observeErr := reader.ObserveHome()
				if observeErr != nil {
					newHomeRef.ActivationFailed = true
					failure := &realizer.Error{Code: realizer.ErrInputProvenanceUnresolved, Subcode: "home-ownership", Stage: "commit", Raw: observeErr.Error()}
					if native, ok := observeErr.(*realizer.Error); ok {
						failure.Code, failure.Raw = native.Code, native.Raw
					}
					return nil, homeRollbackError(failure)
				}
				if !active.Present || active.Generation != newGen {
					newHomeRef.ActivationFailed = true
					return nil, homeRollbackError(&realizer.Error{Code: realizer.ErrInputProvenanceUnresolved, Subcode: "home-ownership", Stage: "commit", Raw: "the reactivated Home Manager profile identity could not be verified"})
				}
				newHomeRef.ActivationOutput = active.ActivationOutput
			}
			if herr != nil {
				if detail, ok := herr.Detail.(map[string]string); ok && detail["stage"] == "activation" {
					newHomeRef = preserveHomeManagerRetryIdentity(newHomeRef)
				}
			}
		}
		if herr != nil {
			return nil, herr
		}
		homeResult = &RollbackHomeResult{
			TargetGeneration:   homeRef.Generation,
			NewGeneration:      newGen,
			Flake:              homeRef.Flake,
			Config:             homeRef.Config,
			Reactivated:        true,
			ViaFallback:        viaFallback,
			Verification:       verification,
			VerificationReason: verificationReason,
		}
	}

	// Success: append a new Provisioning Generation snapshotting the now-active
	// set (and any reverted config) so the append-only history keeps
	// "newest == active" truthful. A config-only rollback records no native anchor
	// (packages were untouched), so a later package rollback treats it correctly.
	cur, readErr := r.Current()
	native := ""
	if hasPackageTarget {
		native = strconv.Itoa(cur.Generation)
	}

	// Side-lane best-effort uninstalls, composed with the native rollback. They
	// run AFTER the native package + config rollback; per-package and
	// failure-tolerant — a side-lane failure never unwinds the (already
	// committed) native rollback. Each lane records its own rollback generation.
	res := &RollbackResult{
		DryRun:           false,
		Backend:          realizerRollbackBackend(r.Name(), hasPackageTarget, sideLanes),
		TargetGeneration: targetGen,
		FromNative:       fromNative,
		ToNative:         native,
		NewGeneration:    0,
		HomeManager:      homeResult,
	}
	if hasPackageTarget && readErr == nil {
		_, res.RemovedRefs = profileSwitch(before, &cur, nativeRefs)
	}
	if len(sideRefs) > 0 {
		var removed, failed []string
		for i, lane := range sideLanes {
			var reverting string
			if i == len(sideLanes)-1 && len(failed) == 0 && !nativeCommitted && newHomeRef == nil {
				reverting = flags.reverting
			}
			laneRemoved, laneFailed, laneGen := runSideRollbackLane(rollbackRunID, lane, reverting)
			removed = append(removed, laneRemoved...)
			failed = append(failed, laneFailed...)
			if laneGen > res.NewGeneration {
				res.NewGeneration = laneGen
			}
		}
		res.RemovedRefs = append(res.RemovedRefs, removed...)
		res.FailedRefs = failed
		res.Partial = len(failed) > 0
		if len(removed) == 0 && len(failed) > 0 && !hasPackageTarget && newHomeRef == nil {
			return res, noPackageUninstalled(failed)
		}
		res.Warning = untrackedDepsWarning
	}
	if len(res.RemovedRefs) > 0 {
		res.RemovedPackages = namedRollbackPackages(res.RemovedRefs, selection.pending)
	}
	return res, nil
}

// profileSwitch compares the package profile before and after a switch: whether it has
// another generation, and which of refs it held before and does not hold after. A nil set
// is a failed read, which shows neither.
func profileSwitch(before, after *realizer.Set, refs []string) (switched bool, removed []string) {
	if before == nil || after == nil || before.Generation == after.Generation {
		return false, nil
	}
	for _, ref := range refs {
		_, had := installedElement(*before, realizer.Installable{Ref: ref})
		_, has := installedElement(*after, realizer.Installable{Ref: ref})
		if had && !has {
			removed = append(removed, ref)
		}
	}
	return true, removed
}

// sideRollbackBackends are the per-package lanes apply runs beside the
// realizer: Brew on macOS, Flatpak on Linux. Each records its own
// backend-scoped generations, and rollback reverts each through its own driver.
// The factories are read at call time so tests can replace the seams.
var sideRollbackBackends = []struct {
	backend  string
	driverFn func() (driver.Driver, error)
}{
	{backend: "brew", driverFn: func() (driver.Driver, error) { return newBrewDriverFn() }},
	{backend: "flatpak", driverFn: func() (driver.Driver, error) { return newFlatpakDriverFn() }},
}

// sideRollbackLane is one side lane's de-duplicated refs to uninstall.
type sideRollbackLane struct {
	backend  string
	driverFn func() (driver.Driver, error)
	refs     []string
}

// sideRollbackLanes collects, per side backend, the refs the given generations
// added. Nix and winget generations are ignored: the native lane owns them.
// Lanes with nothing to remove are dropped. Ref order follows gens.
func sideRollbackLanes(gens []*provision.Generation) []sideRollbackLane {
	var lanes []sideRollbackLane
	for _, side := range sideRollbackBackends {
		if refs := addedRefs(gens, side.backend, nil); len(refs) > 0 {
			lanes = append(lanes, sideRollbackLane{backend: side.backend, driverFn: side.driverFn, refs: refs})
		}
	}
	return lanes
}

// nativeRollbackRefs lists the refs the native switch removes: what each
// selected generation of the realizer's own backend newly installed. A package
// the run found already present stays installed after the undo.
func nativeRollbackRefs(backend string, gens []*provision.Generation) []string {
	return addedRefs(gens, backend, func(g *provision.Generation) bool { return g.Native != "" })
}

// addedRefs lists, once each and in generation order, the refs that the
// generations of one backend added. A non-nil keep drops the generations it
// rejects.
func addedRefs(gens []*provision.Generation, backend string, keep func(*provision.Generation) bool) []string {
	var refs []string
	seen := map[string]bool{}
	for _, g := range gens {
		if !strings.EqualFold(strings.TrimSpace(g.Backend), backend) || (keep != nil && !keep(g)) {
			continue
		}
		for _, ref := range g.AddedRefs {
			if ref != "" && !seen[ref] {
				seen[ref] = true
				refs = append(refs, ref)
			}
		}
	}
	return refs
}

// namedRollbackPackages pairs each ref with the app the generations recorded as
// its installer; a ref from an older record without that item keeps no app id.
func namedRollbackPackages(refs []string, gens []*provision.Generation) []RollbackPackage {
	apps := map[string]string{}
	for _, g := range gens {
		for _, item := range g.Items {
			if item.Status == "installed" && apps[item.Ref] == "" {
				apps[item.Ref] = item.ID
			}
		}
	}
	packages := make([]RollbackPackage, 0, len(refs))
	for _, ref := range refs {
		packages = append(packages, RollbackPackage{ID: apps[ref], Ref: ref})
	}
	return packages
}

func sideRollbackRefs(lanes []sideRollbackLane) []string {
	var refs []string
	for _, lane := range lanes {
		refs = append(refs, lane.refs...)
	}
	return refs
}

// realizerRollbackBackend names the rollback's backend: the realizer alone,
// one side lane alone, or "mixed" when more than one lane reverts.
func realizerRollbackBackend(realizerName string, nativeSelected bool, lanes []sideRollbackLane) string {
	switch {
	case len(lanes) == 0:
		return realizerName
	case nativeSelected || len(lanes) > 1:
		return "mixed"
	default:
		return lanes[0].backend
	}
}

// runSideRollbackLane uninstalls one side lane's refs best-effort through its
// driver and records a rollback generation under the lane's backend. It mirrors
// runDriverRollback's per-ref, failure-tolerant loop. Because any native
// rollback has already committed when this runs, an unavailable driver or a
// per-ref infrastructure error is tolerated (the refs are reported failed)
// rather than aborting. Uninstalls are non-destructive (Brew never passes
// --zap; Flatpak touches only the user installation). A generation is recorded
// only when at least one ref was actually removed (an all-failed lane records
// none, matching the winget path's "nothing removed → no generation").
func runSideRollbackLane(runID string, lane sideRollbackLane, reverting string) (removed, failed []string, newGeneration int) {
	d, derr := lane.driverFn()
	if derr != nil {
		return nil, lane.refs, 0
	}
	un, ok := d.(driver.Uninstaller)
	if !ok {
		return nil, lane.refs, 0
	}
	for _, ref := range lane.refs {
		res, uerr := un.Uninstall(ref)
		if uerr != nil || res == nil {
			failed = append(failed, ref)
			continue
		}
		switch res.Status {
		case driver.StatusUninstalled, driver.StatusAbsent:
			removed = append(removed, ref)
		default:
			failed = append(failed, ref)
		}
	}
	if len(removed) > 0 {
		newGeneration = appendRollbackGenerationRemoved(runID, lane.backend, removed, len(failed) > 0, reverting)
	}
	return removed, failed, newGeneration
}

// rollbackHomeConfig re-activates the home-manager config recorded by the target
// generation via the realizer's HomeRollbacker, returning the new (forward)
// home-manager generation. When the recorded generation's snapshot is no longer
// available it falls back to re-activating a directly-referenced flake (faithful
// for a pinned flake); for an engine-generated wrapper (Config set) the state-dir
// flake now holds the LATEST config, not the target's, so it refuses rather than
// activate the wrong config (non-destructive). The caller has already confirmed r
// is a HomeRollbacker. viaFallback reports whether the fallback path ran.
func rollbackHomeConfig(r realizer.Realizer, homeRef *provision.HomeGenRef) (newGen int, viaFallback bool, eerr *envelope.Error) {
	if homeRef.Kind != "" {
		if frozen, ok := r.(realizer.HomePreparer); ok && homeRef.Resolution != nil && homeRef.ActivationOutput != "" && len(homeRef.Resolution.Outputs) == 1 && homeRef.Resolution.OutputPaths[homeRef.Resolution.Outputs[0]] == homeRef.ActivationOutput {
			gen, err := frozen.ActivatePreparedHome(homeRef.Resolution)
			if err != nil {
				return gen, false, homeRollbackError(err)
			}
			return gen, false, nil
		}
		return 0, false, envelope.NewError(envelope.ErrRollbackFailed, "The recorded frozen Home Manager activation is unavailable.")
	}
	hr := r.(realizer.HomeRollbacker)
	gen, herr := hr.RollbackHome(homeRef.Generation)
	if herr == nil {
		return gen, false, nil
	}
	if !errors.Is(herr, realizer.ErrHomeSnapshotMissing) {
		return gen, false, homeRollbackError(herr)
	}

	// Snapshot garbage-collected. Fall back only when faithful.
	if homeRef.Config != "" || homeRef.Flake == "" {
		// Engine-generated wrapper (or nothing to fall back to): the state-dir flake
		// holds the latest config, not the target's — refuse rather than mislead.
		return 0, false, envelope.NewError(envelope.ErrRollbackFailed,
			"The home-manager configuration snapshot for the target generation is unavailable (garbage-collected).").
			WithRemediation("Re-apply the desired home.nix with 'endstate apply --enable-restore'.")
	}
	activator, ok := r.(realizer.HomeActivator)
	if !ok {
		return 0, false, envelope.NewError(envelope.ErrRollbackFailed,
			"The home-manager configuration snapshot is unavailable and cannot be re-activated.").
			WithRemediation("Re-apply the desired configuration with 'endstate apply --enable-restore'.")
	}
	gen, aerr := activator.ActivateHome(homeRef.Flake)
	if aerr != nil {
		return gen, true, homeRollbackError(aerr)
	}
	return gen, true, nil
}

// homeRollbackError maps a home-manager config-rollback failure to an envelope
// error, mirroring rollbackError: systemic classes reuse the realizer envelope
// error; otherwise the (already-classified) code is surfaced with raw backend
// text confined to error.detail (the moat). A generic INSTALL_FAILED from the
// fallback ActivateHome is remapped to ROLLBACK_FAILED so the error names the verb.
func homeRollbackError(err error) *envelope.Error {
	rerr, ok := err.(*realizer.Error)
	if !ok {
		return envelope.NewError(envelope.ErrRollbackFailed, "Home-manager configuration rollback failed.").
			WithDetail(map[string]string{"raw": err.Error()})
	}
	if rerr.Subcode == "home-ownership" {
		return homeOwnershipError(rerr)
	}
	if isSystemic(rerr.Code) {
		return realizerEnvelopeError(rerr)
	}
	code := rerr.Code
	if code == envelope.ErrInstallFailed {
		code = envelope.ErrRollbackFailed
	}
	return envelope.NewError(code, "Home-manager configuration rollback failed.").
		WithDetail(map[string]string{"subcode": rerr.Subcode, "stage": rerr.Stage, "raw": rerr.Raw}).
		WithRemediation("Run 'endstate generations' to inspect available rollback targets.")
}

// nativeRollbackCapable reports whether r advertises native rollback. A backend
// that does not report capabilities is treated as not rollback-capable.
func nativeRollbackCapable(r realizer.Realizer) bool {
	cr, ok := r.(provision.CapabilityReporter)
	if !ok {
		return false
	}
	return cr.Capabilities().NativeRollback
}

// appendRollbackGeneration writes a new Provisioning Generation snapshotting the
// now-active package set after a successful rollback. AddedRefs is empty (nothing
// was newly installed) and Rollback is true. When home is non-nil it also records
// the home-manager config re-activated by the rollback (a flakeref + generation
// number — still a provisioning fact, not config file contents), so the
// append-only history's newest record reflects the active config too. It is
// best-effort: a write error never fails the rollback, mirroring run-history
// persistence. Returns the assigned generation number, or 0 on write failure.
//
// Separation of concerns: this records package facts plus the engine-owned
// home-manager config reference — it never touches the config backup directory or
// the restore revert journal.
func appendRollbackGeneration(runID, backend string, set realizer.Set, native string, home *provision.HomeGenRef, partial bool, reverting string, boundary *int) (int, error) {
	if partial {
		reverting = ""
	}
	items := make([]provision.ProvItem, 0, len(set.Elements))
	for name, e := range set.Elements {
		ref := e.AttrPath
		if ref == "" {
			ref = name
		}
		id := name
		if e.ID != "" {
			id = e.ID
			ref = e.RequestedRef
		}
		items = append(items, provision.ProvItem{ID: id, Ref: ref, Status: "present", Resolution: e.Resolution})
	}
	g := &provision.Generation{
		RunID:               runID,
		Timestamp:           time.Now().UTC().Format(time.RFC3339),
		Backend:             backend,
		Items:               items,
		AddedRefs:           []string{},
		Native:              native,
		RevertedNativeAfter: boundary,
		Rollback:            true, RevertsRunID: reverting,
		Partial:     partial,
		HomeManager: home,
	}
	if err := provision.Write(g); err != nil {
		return 0, err
	}
	return g.Number, nil
}

type rollbackDriverGroup struct {
	backend  string
	packages []provision.PackageRecord
}

// runDriverRollback performs a best-effort rollback using each selected
// generation's recorded backend. d/un are the already-constructed platform
// default from the legacy dispatch path; named non-default backends are resolved
// lazily through rollbackDriverFn and are never substituted.
func runDriverRollback(flags RollbackFlags, d driver.Driver, un driver.Uninstaller) (interface{}, *envelope.Error) {
	if err := flags.selectRollback(); err != nil {
		return nil, err
	}
	selected := flags.selection.pending
	targetGen := 0
	if target := flags.selection.target; target != nil {
		targetGen = target.Number
	} else if len(selected) > 0 {
		targetGen = selected[len(selected)-1].Number - 1
	}

	groups := groupRollbackGenerations(selected)
	backend := rollbackResultBackend(groups, d)
	removeRefs := flattenRollbackGroupRefs(groups)

	// Nothing recorded after the target → already at/before it; a no-op success.
	if len(removeRefs) == 0 {
		// Preserve the legacy no-history/default-driver gate for mutating commands,
		// but only after history and the rollback target have been resolved. Dry-run
		// remains history-only and never constructs a package driver.
		if !flags.DryRun && d == nil {
			defaultDriver, derr := newDriverFn()
			if derr != nil {
				return nil, rollbackUnsupported()
			}
			defaultUninstaller, ok := defaultDriver.(driver.Uninstaller)
			if !ok {
				return nil, rollbackUnsupported()
			}
			d, un = defaultDriver, defaultUninstaller
			backend = rollbackResultBackend(groups, d)
		}
		return &RollbackResult{DryRun: flags.DryRun, Backend: backend, TargetGeneration: targetGen}, nil
	}

	if flags.DryRun {
		return &RollbackResult{
			DryRun:           true,
			Backend:          backend,
			TargetGeneration: targetGen,
			RemovedRefs:      removeRefs, // would-remove preview
			Warning:          untrackedDepsWarning,
		}, nil
	}

	if !flags.Confirm {
		return nil, envelope.NewError(envelope.ErrInternalError,
			"rollback requires --confirm to acknowledge that it uninstalls packages").
			WithRemediation("Re-run with --confirm, or use --dry-run to preview what would be removed.")
	}

	// Resolve and process each backend independently. A failed or unavailable
	// backend contributes failed refs while later groups continue. The sole legacy
	// exception is a single Winget lane whose infrastructure disappears: preserve
	// WINGET_NOT_AVAILABLE for that established wire behavior.
	var removed, failed []string
	runID := buildRunID("rollback")
	newGen := 0
	for _, group := range groups {
		groupUninstaller, rerr := resolveRollbackUninstaller(group.backend, d, un)
		if rerr != nil {
			if len(groups) == 1 && group.backend == "winget" {
				return nil, wingetRollbackUnavailable(rerr)
			}
			for _, pkg := range group.packages {
				failed = append(failed, pkg.Ref)
			}
			continue
		}

		var groupRemoved, groupFailed []string
		var groupRemovedPackages []provision.PackageRecord
		for _, pkg := range group.packages {
			var res *driver.UninstallResult
			var uerr error
			if sourceUninstaller, ok := groupUninstaller.(driver.SourceUninstaller); ok && group.backend == "winget" {
				res, uerr = sourceUninstaller.UninstallSource(pkg.Ref, packagesource.ResolveWinget(pkg.Ref, pkg.Source))
			} else {
				res, uerr = groupUninstaller.Uninstall(pkg.Ref)
			}
			if uerr != nil {
				// What went before winget did is still recorded and listed below.
				if len(groups) == 1 && group.backend == "winget" && len(groupRemoved) == 0 {
					return nil, wingetRollbackUnavailable(uerr)
				}
				groupFailed = append(groupFailed, pkg.Ref)
				continue
			}
			if res == nil {
				groupFailed = append(groupFailed, pkg.Ref)
				continue
			}
			switch res.Status {
			case driver.StatusUninstalled, driver.StatusAbsent:
				groupRemoved = append(groupRemoved, pkg.Ref)
				groupRemovedPackages = append(groupRemovedPackages, pkg)
			default:
				groupFailed = append(groupFailed, pkg.Ref)
			}
		}

		removed = append(removed, groupRemoved...)
		failed = append(failed, groupFailed...)
		if len(groupRemoved) > 0 {
			var reverting string
			if group.backend == groups[len(groups)-1].backend && len(failed) == 0 {
				reverting = flags.reverting
			}
			newGen = appendRollbackGenerationRemoved(runID, group.backend, groupRemoved, len(groupFailed) > 0, reverting, groupRemovedPackages)
		}
	}

	// Every targeted uninstall failed → a top-level failure.
	var envErr *envelope.Error
	if len(removed) == 0 {
		envErr = noPackageUninstalled(failed)
	}
	return &RollbackResult{
		DryRun:           false,
		Backend:          backend,
		TargetGeneration: targetGen,
		RemovedRefs:      removed,
		FailedRefs:       failed,
		Partial:          len(failed) > 0,
		NewGeneration:    newGen,
		Warning:          untrackedDepsWarning,
	}, envErr
}

func noPackageUninstalled(failed []string) *envelope.Error {
	return envelope.NewError(envelope.ErrRollbackFailed, "Rollback failed: no packages could be uninstalled.").
		WithDetail(map[string]string{"failed": strings.Join(failed, ", ")}).
		WithRemediation("Another installed package may depend on them; inspect the failed packages.")
}

// groupRollbackGenerations groups selected generations by their authoritative
// recorded backend. provision.List is newest-first, so first-seen group order is
// newest-generation-first and ref order is deterministic. De-duplication is
// deliberately scoped to one backend; equal refs owned by different managers
// remain distinct rollback operations.
func groupRollbackGenerations(gens []*provision.Generation) []rollbackDriverGroup {
	indices := map[string]int{}
	seen := map[string]map[string]bool{}
	var groups []rollbackDriverGroup
	for _, g := range gens {
		if g.Backend == settingsBackend {
			continue
		}
		backend := strings.ToLower(strings.TrimSpace(g.Backend))
		idx, ok := indices[backend]
		if !ok {
			idx = len(groups)
			indices[backend] = idx
			seen[backend] = map[string]bool{}
			groups = append(groups, rollbackDriverGroup{backend: backend})
		}
		for _, pkg := range rollbackRecords(backend, g.AddedPackages, g.AddedRefs) {
			key := pkg.Source + "\x00" + pkg.Ref
			if pkg.Ref == "" || seen[backend][key] {
				continue
			}
			seen[backend][key] = true
			groups[idx].packages = append(groups[idx].packages, pkg)
		}
	}

	// Generations with no additions do not require a backend lane.
	filtered := groups[:0]
	for _, group := range groups {
		if len(group.packages) > 0 {
			filtered = append(filtered, group)
		}
	}
	return filtered
}

func flattenRollbackGroupRefs(groups []rollbackDriverGroup) []string {
	var refs []string
	for _, group := range groups {
		for _, pkg := range group.packages {
			refs = append(refs, pkg.Ref)
		}
	}
	return refs
}

func rollbackResultBackend(groups []rollbackDriverGroup, d driver.Driver) string {
	if len(groups) == 1 {
		return groups[0].backend
	}
	if len(groups) > 1 {
		return "mixed"
	}
	if d != nil {
		return d.Name()
	}
	return ""
}

func resolveRollbackUninstaller(backend string, d driver.Driver, un driver.Uninstaller) (driver.Uninstaller, error) {
	if d == nil && (backend == "" || strings.EqualFold(backend, "winget")) {
		defaultDriver, err := newDriverFn()
		if err != nil {
			return nil, err
		}
		defaultUninstaller, ok := defaultDriver.(driver.Uninstaller)
		if !ok {
			return nil, fmt.Errorf("recorded backend %q does not support uninstall", backend)
		}
		d, un = defaultDriver, defaultUninstaller
	}
	if d != nil && (backend == "" || strings.EqualFold(strings.TrimSpace(d.Name()), backend)) {
		if un == nil {
			return nil, fmt.Errorf("recorded backend %q does not support uninstall", backend)
		}
		return un, nil
	}
	resolved, err := rollbackDriverFn(backend)
	if err != nil {
		return nil, err
	}
	resolvedUninstaller, ok := resolved.(driver.Uninstaller)
	if !ok {
		return nil, fmt.Errorf("recorded backend %q does not support uninstall", backend)
	}
	return resolvedUninstaller, nil
}

func rollbackUnsupported() *envelope.Error {
	return envelope.NewError(envelope.ErrRollbackUnsupported,
		"This platform's package backend does not support rollback.").
		WithRemediation("Native rollback needs a Nix backend (Linux/macOS); best-effort rollback needs a supported uninstall-capable package driver (Winget, Chocolatey, or Brew).")
}

func wingetRollbackUnavailable(err error) *envelope.Error {
	return envelope.NewError(envelope.ErrWingetNotAvailable,
		"The package backend is unavailable.").
		WithDetail(map[string]string{"raw": err.Error()}).
		WithRemediation("Ensure winget is installed and on PATH.")
}

// appendRollbackGenerationRemoved writes a rollback-marked Provisioning
// Generation recording the refs a best-effort rollback uninstalled. AddedRefs is
// empty; RemovedRefs carries what was removed; Partial is set when any targeted
// uninstall failed. Best-effort: a write error never fails the rollback. Returns
// the assigned generation number, or 0 on write failure.
func appendRollbackGenerationRemoved(runID, backend string, removed []string, partial bool, reverting string, sourceAware ...[]provision.PackageRecord) int {
	if partial {
		reverting = ""
	}
	var removedPackages []provision.PackageRecord
	if len(sourceAware) > 0 {
		removedPackages = sourceAware[0]
	}
	g := &provision.Generation{
		RunID:           runID,
		Timestamp:       time.Now().UTC().Format(time.RFC3339),
		Backend:         backend,
		Items:           []provision.ProvItem{},
		AddedRefs:       []string{},
		RemovedRefs:     removed,
		RemovedPackages: removedPackages,
		Rollback:        true, RevertsRunID: reverting,
		Partial: partial,
	}
	if err := provision.Write(g); err != nil {
		return 0
	}
	return g.Number
}

// rollbackError maps a backend rollback failure to an envelope error. Systemic
// infrastructure failures (REALIZER_UNAVAILABLE / PERMISSION_DENIED) reuse the
// realizer envelope error; otherwise the (already-classified) ROLLBACK_FAILED
// code is surfaced with raw backend text confined to error.detail (the moat).
func rollbackError(err error) *envelope.Error {
	rerr, ok := err.(*realizer.Error)
	if !ok {
		return envelope.NewError(envelope.ErrRollbackFailed, "Rollback failed.").
			WithDetail(map[string]string{"raw": err.Error()})
	}
	if isSystemic(rerr.Code) {
		return realizerEnvelopeError(rerr)
	}
	return envelope.NewError(rerr.Code, "Rollback failed.").
		WithDetail(map[string]string{"subcode": rerr.Subcode, "stage": rerr.Stage, "raw": rerr.Raw}).
		WithRemediation("Run 'endstate generations' to inspect available rollback targets.")
}
