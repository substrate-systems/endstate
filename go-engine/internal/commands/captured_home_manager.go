// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/hmregistry"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/settingscodec"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

func prepareApplyHomeManager(flags ApplyFlags, mf *manifest.Manifest, r realizer.Realizer, session *configRestoreExecutionSession) (*preparedHomeManager, *envelope.Error) {
	mf, unread := withoutUncheckedHomeSources(flags, mf)
	home, envErr := prepareHomeManager(flags, mf, r, unread)
	if envErr != nil || !flags.EnableRestore || session == nil {
		return home, envErr
	}
	if _, ok := r.(realizer.HomeActivator); ok && flags.unevaluatedHome != nil {
		home = &preparedHomeManager{generated: true, flatTargets: nix.DeclaredFiles(flags.unevaluatedHome.Settings)}
		home.capturedPreparationError = home.observeOwnership(r)
	}
	if !session.runtime.hasHomeManagerSources() {
		return home, nil
	}
	if _, ok := r.(realizer.HomePreparer); !ok {
		return home, nil
	}
	if _, ok := r.(realizer.HomeActivator); !ok {
		return home, nil
	}
	if _, ok := r.(realizer.HomeObserver); !ok {
		// A backend that cannot observe ownership has no Home Manager consumer.
		return home, nil
	}
	if home == nil {
		home = &preparedHomeManager{generated: true}
		home.capturedPreparationError = home.observeOwnership(r)
	}
	home.capturedFiles = map[string]*provision.HomeFileExpectations{}
	home.prepareCaptured = func(plan *planner.ConfigPlan, staged []preparedConfigRestoreExecution) []string {
		return prepareCapturedHomeManager(flags, mf, r, session, home, plan, staged)
	}
	return home, nil
}

func closeCapturedHomeStages(home *preparedHomeManager) {
	if home == nil {
		return
	}
	for _, stage := range home.capturedStages {
		_ = stage.Close()
	}
	home.capturedStages = nil
}

func homeFilesExpectations(files []configrestore.HomeFile) (*provision.HomeFileExpectations, error) {
	result := &provision.HomeFileExpectations{Files: []provision.HomeFileExpectation{}}
	for _, file := range files {
		sum, _, err := safepath.HashRegularFile(file.Source, math.MaxInt64)
		if err != nil {
			return nil, err
		}
		result.Files = append(result.Files, provision.HomeFileExpectation{Target: filepath.ToSlash(file.Target), SHA256: fmt.Sprintf("%x", sum)})
	}
	return result, nil
}

// previewLeaves says that a preview does not look at path, because it leads to a network share
// or nobody can tell.
func previewLeaves(path string, preview bool) bool {
	if !preview {
		return false
	}
	share, err := safepath.LeadsToShare("", path)
	return err != nil || share != ""
}

// homeTargetClaims returns the file claims of one concrete target, with the
// aliases of its live ancestors. A target that a preview leaves has only its text.
func homeTargetClaims(target string, preview bool) []string {
	if target == "" {
		return nil
	}
	if previewLeaves(target, preview) {
		text := strings.TrimSuffix(filepath.ToSlash(safepath.PlainPath(target)), "/")
		if runtime.GOOS == "windows" {
			text = strings.ToLower(text)
		}
		return []string{"file\x00" + text}
	}
	identities, err := restore.FilesystemTargetIdentities(target)
	if err != nil {
		// A folder above the target cannot be listed, so its path as given is the
		// only known one.
		identities = []string{filepath.Clean(target)}
	}
	claims := make([]string, 0, len(identities))
	for _, identity := range identities {
		// File claims use the existing checker's closed filesystem protocol.
		claims = append(claims, "file\x00"+strings.TrimSuffix(filepath.ToSlash(identity), "/"))
	}
	return claims
}

func homeTargetsOverlap(left, right string, preview bool) bool {
	rightClaims := homeTargetClaims(right, preview)
	for _, claim := range homeTargetClaims(left, preview) {
		if anyClaimOverlaps(rightClaims, claim) {
			return true
		}
	}
	return false
}

func prepareCapturedHomeManager(flags ApplyFlags, mf *manifest.Manifest, r realizer.Realizer, session *configRestoreExecutionSession, home *preparedHomeManager, plan *planner.ConfigPlan, staged []preparedConfigRestoreExecution) []string {
	indices := []int{}
	files := []nix.HomeFilePlacement{}
	typedSettings := []*typedHomeSetting{}
	expectations := map[string]*provision.HomeFileExpectations{}
	home.capturedInPlace = map[string]func() bool{}
	advanced := mf.HomeManager != nil && mf.HomeManager.Flake != ""
	// Captured placements compose with an explicit configuration into one activation.
	composes := !advanced && home.ownershipAction == nil
	for _, item := range staged {
		if !item.home {
			continue
		}
		home.capturedStages = append(home.capturedStages, item.stage)
		set := &plan.Sets[item.setIndex]
		if home.capturedPreparationError != nil || session.runtime.catalog.homeAuthorityErr != nil {
			// An unreadable ownership state or registry is a failed observation, not a missing writer.
			markConfigRestoreFailure(set, planner.ReasonTargetDetectionFailed, planner.StatusFailed)
			continue
		}
		authority, supported := session.runtime.catalog.currentHomeAuthority(*set)
		if !supported {
			markConfigRestoreFailure(set, planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			continue
		}
		if len(item.homeFiles) == 0 {
			markConfigRestoreFailure(set, planner.ReasonAlreadyUpToDate, planner.StatusSkipped)
			continue
		}
		if authority.Disposition == hmregistry.TypedRoundTrip {
			typed, reason, status := stageTypedHomeSetting(authority, item)
			if typed == nil {
				markConfigRestoreFailure(set, reason, status)
				continue
			}
			if composes && home.definedByExplicitConfiguration(authority.Program) {
				// Home Manager would merge two definitions of the program, so this set steps aside; the explicit activation continues.
				markConfigRestoreFailure(set, planner.ReasonTargetCollision, planner.StatusFailed)
				continue
			}
			expected, err := homeFilesExpectations(item.homeFiles)
			if err != nil {
				markConfigRestoreFailure(set, planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
				continue
			}
			indices = append(indices, item.setIndex)
			typedSettings = append(typedSettings, typed)
			// A preview keeps the staged hash; apply replaces it with the built file's.
			expectations[set.Source.CaptureID] = expected
			home.capturedInPlace[set.Source.CaptureID] = func() bool {
				codec, known := settingscodec.Typed(authority.Codec)
				return known && verifyTypedHomeFile(VerifyItem{}, codec, item.homeFiles[0]).Status == "pass"
			}
			continue
		}
		valid := true
		for _, file := range item.homeFiles {
			if _, err := nix.HomeRelativeTarget(file.Target); err != nil {
				valid = false
			}
		}
		expected, err := homeFilesExpectations(item.homeFiles)
		if !valid || err != nil {
			markConfigRestoreFailure(set, planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			continue
		}
		indices = append(indices, item.setIndex)
		expectations[set.Source.CaptureID] = expected
		home.capturedInPlace[set.Source.CaptureID] = func() bool {
			reason, _ := checkHomeFileExpectations(expected)
			return reason == ""
		}
		for _, file := range item.homeFiles {
			files = append(files, nix.HomeFilePlacement{Source: file.Source, Target: file.Target})
		}
	}
	if len(indices) == 0 {
		return home.flatTargets
	}
	mark := func(reason planner.ResolutionReason, status planner.TerminalStatus) {
		for _, index := range indices {
			markConfigRestoreFailure(&plan.Sets[index], reason, status)
		}
	}
	var explicitClaims []string
	if composes {
		if flags.DryRun || home.resolution == nil {
			for _, explicit := range home.flatTargets {
				explicitClaims = append(explicitClaims, homeTargetClaims(explicit, flags.DryRun)...)
			}
		} else {
			// Home Manager's overlap rule can drop a placement inside an explicit
			// recursive root, so compare with the built leaves before composing.
			var err error
			if explicitClaims, err = home.builtLeafClaims(); err != nil {
				home.forceBlock.reason = planner.ReasonTargetDetectionFailed
				mark(planner.ReasonTargetDetectionFailed, planner.StatusFailed)
				return home.flatTargets
			}
		}
	}
	// Typed settings reach Home Manager as a generated file, so they claim their target like a placement.
	targets := make([]string, 0, len(files)+len(typedSettings))
	for _, file := range files {
		targets = append(targets, file.Target)
	}
	typedValues := make([]nix.TypedSetting, 0, len(typedSettings))
	for _, typed := range typedSettings {
		targets = append(targets, typed.target)
		typedValues = append(typedValues, typed.setting)
	}
	collision := false
	for left := range targets {
		for right := left + 1; right < len(targets); right++ {
			if homeTargetsOverlap(targets[left], targets[right], flags.DryRun) {
				collision = true
			}
		}
		for _, claim := range homeTargetClaims(targets[left], flags.DryRun) {
			if anyClaimOverlaps(explicitClaims, claim) {
				collision = true
			}
		}
	}
	if collision {
		if composes {
			home.forceBlock.reason = planner.ReasonTargetCollision
		}
		mark(planner.ReasonTargetCollision, planner.StatusFailed)
		return home.flatTargets
	}
	if flags.leftOut { // an evaluation can fetch, and nobody asked for these settings
		return home.flatTargets
	}
	var settings *manifest.HomeManagerSettings
	var configPath string
	var secrets []manifest.HomeManagerSecret
	if mf.HomeManager != nil && !advanced {
		settings, configPath, secrets = mf.HomeManager.Settings, mf.HomeManager.Config, mf.HomeManager.Secrets
	}
	source, err := nix.GenerateHomeFlakeWithPlacements(state.StateDir(), settings, flags.folder(), files, configPath, secrets, typedValues)
	if err != nil {
		if errors.Is(err, nix.ErrHomeFileCollision) {
			home.forceBlock.reason = planner.ReasonTargetCollision
			mark(planner.ReasonTargetCollision, planner.StatusFailed)
		} else {
			mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			if errors.Is(err, nix.ErrHomeSourcesTooLarge) {
				for _, index := range indices {
					plan.Sets[index].ExecutionDetail = nix.ErrHomeSourcesTooLarge.Error()
				}
			}
		}
		return home.flatTargets
	}
	flags.previewHomes.add(source)
	ref := source.Ref()
	if home.unread != nil {
		source = nix.GeneratedHome{} // nobody is to import one without all its files
	}
	if advanced || home.ownershipAction != nil {
		if flags.DryRun {
			for _, index := range indices {
				if home.settleCapturedImport(&plan.Sets[index], source) {
					flags.previewHomes.ask(source, true)
				}
			}
		} else {
			// An explicit flake that activates in this run decides what the files hold after it.
			home.toImport, home.capturedFiles = source, expectations
		}
		if !advanced {
			flags.previewHomes.ask(home.source, false) // the answer names the new one
			flags.previewHomes.ask(source, true)
			home.flake, home.source, home.generated = ref, source, true
			home.ownershipAction.ModulePath = source.Module()
		}
		return home.flatTargets
	}
	if home.notEvaluated { // the activation would hold the setup's own configuration as well
		home.flake, home.source, home.generated, home.capturedFiles = ref, source, true, expectations
		return home.flatTargets
	}
	prepared, err := r.(realizer.HomePreparer).PrepareHome(ref, !flags.DryRun)
	if err != nil {
		mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
		return home.flatTargets
	}
	if flags.DryRun {
		known := map[string]bool{}
		for _, target := range prepared.FlatTargets {
			known[filepath.Clean(filepath.FromSlash(target))] = true
		}
		for _, target := range targets {
			if !known[filepath.Clean(target)] {
				mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
				return home.flatTargets
			}
		}
	} else {
		// The built leaves replace the evaluated targets, which omit recursive declarations.
		leaves, err := home.builtLeaves(prepared.Resolution)
		if err != nil {
			home.forceBlock.reason = planner.ReasonTargetDetectionFailed
			mark(planner.ReasonTargetDetectionFailed, planner.StatusFailed)
			return home.flatTargets
		}
		if len(leaves.missingTargets(targets)) > 0 {
			mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			return home.flatTargets
		}
	}
	if mf.HomeManager == nil && (flags.Only != "" || len(parseConfigRestoreFilter(flags.RestoreFilter)) > 0) {
		if home.forceBlock = home.keepActiveFiles(r, prepared, flags); home.forceBlock.reason != "" {
			for _, index := range indices {
				home.forceBlock.mark(&plan.Sets[index])
			}
			return home.flatTargets
		}
	}
	var nativeExpectations *provision.HomeFileExpectations
	var builtTyped []provision.HomeFileExpectation
	if !flags.DryRun {
		// The typed proof runs on the built activation, before any settings writer runs.
		var withheld []string
		for _, typed := range typedSettings {
			built, ok := typed.builtTypedExpectation(prepared.Resolution)
			if !ok {
				withheld = append(withheld, typed.target)
				continue
			}
			builtTyped = append(builtTyped, built)
			expectations[plan.Sets[typed.index].Source.CaptureID] = &provision.HomeFileExpectations{Files: []provision.HomeFileExpectation{built}}
		}
		if len(withheld) > 0 {
			detail := withheldDetail(withheld)
			for _, index := range indices {
				plan.Sets[index].ExecutionDetail = detail
			}
			mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			return home.flatTargets
		}
		nativeExpectations, err = readHomeFileExpectations(prepared.Resolution)
		if err != nil {
			mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			return home.flatTargets
		}
		actual := map[string]string{}
		for _, file := range nativeExpectations.Files {
			actual[file.Target] = file.SHA256
		}
		for captureID, expected := range expectations {
			if slices.ContainsFunc(typedSettings, func(typed *typedHomeSetting) bool { return plan.Sets[typed.index].Source.CaptureID == captureID }) {
				// The typed proof above already compared the built value with the captured one.
				continue
			}
			for _, file := range expected.Files {
				if actual[file.Target] != file.SHA256 {
					mark(planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
					return home.flatTargets
				}
			}
		}
		// The built bytes that passed the proof are the file expectation for verify, drift and rollback.
		nativeExpectations.Files = append(nativeExpectations.Files, builtTyped...)
	}
	home.flake, home.source, home.generated, home.fileExpectations = ref, source, true, nativeExpectations
	home.adoptPreparation(prepared)
	home.capturedFiles = expectations
	return home.flatTargets
}

func finalizeCapturedHomeManager(session *configRestoreExecutionSession, home *preparedHomeManager, activated bool, blocked configRestoreBlock, emitter *events.Emitter) (*ConfigResultFields, *envelope.Error) {
	if session == nil || session.lastExecution == nil {
		return nil, nil
	}
	execution := session.lastExecution
	var envErr *envelope.Error
	if home != nil {
		for index := range execution.Plan.Sets {
			set := &execution.Plan.Sets[index]
			expected, selected := home.capturedFiles[set.Source.CaptureID]
			if !selected || !selectedConfigRestorePlanSet(*set) {
				continue
			}
			switch {
			case home.toImport != nix.GeneratedHome{}:
				home.settleCapturedImport(set, home.toImport)
			case blocked.reason != "":
				blocked.mark(set)
			case home.ownershipAction != nil:
				// An external owner found at the pre-activation check owns the file placement.
				home.settleCapturedImport(set, home.source)
			case !home.activationAttempted:
				// Never attempted: the row stays planned, as in the restore stage's other early returns, instead of reporting a failed write.
			case !activated:
				markConfigRestoreFailure(set, planner.ReasonCommitFailed, planner.StatusFailed)
			default:
				if reason, _ := checkHomeFileExpectations(expected); reason != "" {
					markConfigRestoreFailure(set, planner.ReasonTargetValidationFailed, planner.StatusFailed)
					envErr = envelope.NewError(envelope.ErrRestoreFailed, "Home Manager activated, but captured settings did not match their staged contents.")
				} else {
					set.Resolution.Status = planner.StatusRestored
					set.Resolution = planner.ProjectConfigResolution(*set)
				}
			}
			emitGenerationConfigResolution(emitter, *set)
		}
	}
	if !session.runtime.inputs.hasConfigPayloads && !session.runtime.itemFailed {
		return nil, envErr
	}
	return NewConfigResultFields(execution.Plan.Sets, execution.RestoreItems), envErr
}

// settleCapturedImport reports a set that another configuration owns: up to date when
// the live files hold the captured content, else the module that it has to import. It reports
// whether the import is necessary.
func (home *preparedHomeManager) settleCapturedImport(set *planner.PlanSet, source nix.GeneratedHome) bool {
	if inPlace := home.capturedInPlace[set.Source.CaptureID]; inPlace != nil && inPlace() {
		markConfigRestoreFailure(set, planner.ReasonAlreadyUpToDate, planner.StatusSkipped)
		return false
	}
	if source == (nix.GeneratedHome{}) {
		markConfigRestoreFailure(set, planner.ReasonHomeManagerImportRequired, planner.StatusSkipped)
	} else {
		markCapturedImportRequired(set, source.Module())
	}
	return true
}

// markCapturedImportRequired names the module to import and the release Home
// Manager revision whose options the module sets (decision 30).
func markCapturedImportRequired(set *planner.PlanSet, module string) {
	remediation := "Import " + module + " into the owning Home Manager configuration, then activate it."
	if inputs, err := releaseinputs.Load(); err == nil {
		remediation += " The module targets the release Home Manager revision " + inputs.HomeManager.Revision + "."
	}
	set.ExecutionRemediation = remediation
	markConfigRestoreFailure(set, planner.ReasonHomeManagerImportRequired, planner.StatusSkipped)
}
