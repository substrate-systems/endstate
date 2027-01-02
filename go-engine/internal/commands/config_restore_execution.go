// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/migration"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

type liveConfigRestoreGuard interface {
	CreateTransactionRoot(captureID string) (string, error)
	DiscardTransactionRoot(root string) error
	RecordEntries(journal configrestore.RestoreJournal) (restore.EntryRecorder, error)
	FinishEntries(results []restore.RestoreResult) (journalPath string, err error)
	StoppedRestores() []configrestore.StoppedRestore
	SetAside() []*configrestore.PendingRevert
	KeptInRecovery() []string
	Recovered() []configrestore.GenerationRevertAction
	Close() error
}

type beginLiveConfigRestoreFunc func(context.Context, string, string, configrestore.RegistryMutator, configrestore.HostBoundary) (liveConfigRestoreGuard, error)

var beginLiveConfigRestoreFn beginLiveConfigRestoreFunc = func(
	ctx context.Context,
	stateDir string,
	runID string,
	registry configrestore.RegistryMutator,
	boundary configrestore.HostBoundary,
) (liveConfigRestoreGuard, error) {
	return configrestore.BeginLiveWithBoundary(ctx, stateDir, runID, registry, boundary)
}

var stageConfigRestoreSetFn = func(ctx context.Context, request migration.StageRequest) (*migration.StageResult, error) {
	return migration.NewEngine().Stage(ctx, request)
}
var materializeConfigRestoreSetFn = configrestore.Materialize
var executeLiveConfigRestoreSetFn = executeLiveConfigRestoreSet

type configRestoreExecutionSession struct {
	runtime       *configRestoreRuntime
	coordinator   configRestoreCoordinator
	lastExecution *configRestoreExecutionResult
}

type configRestoreDetectionFailureProvider interface {
	DetectionFailures() []configRestoreDetectionFailure
}

// configRestoreExecutionOptions carries two Home Manager file claim sources.
// Preview claims HomeManagerTargets, the evaluated flat targets. A real apply sets
// HomeManagerLeaves, which takes precedence: it returns the file claims of the
// built activation and the check calls it only when another selected owner has
// a file or desktop claim. HomeManagerDconfKeys adds desktop claims in both modes.
type configRestoreExecutionOptions struct {
	RestoreEnabled    bool
	DryRun            bool
	RunID             string
	StateDir          string
	ManifestPath      string
	ManifestDir       string
	ExportRoot        string
	BackupDir         string
	JournalLogsDir    string
	Emitter           *events.Emitter
	Registry          configrestore.RegistryMutator
	ProcessObserver   configrestore.ProcessObserver
	ValidationContext *validationmode.Context
	// recorder keeps what is needed to undo each entry before it writes. Only a live run has one.
	recorder           restore.EntryRecorder
	HostBoundary       configrestore.HostBoundary
	HomeManagerTargets []string
	HomeManagerLeaves  func() ([]string, error)
	// HomeManagerDconfKeys lists the dconf keys that the selected activation sets.
	// The check calls it after PrepareHomeManager chose the final activation.
	HomeManagerDconfKeys func() []string
	PrepareHomeManager   func(*planner.ConfigPlan, []preparedConfigRestoreExecution) []string
	// HomeManagerNotEvaluated says that PrepareHomeManager evaluated nothing.
	HomeManagerNotEvaluated bool
	// homeModulePlaces is what the function of that name gives.
	homeModulePlaces []string
}

// HomeManagerBlock is why the selected Home Manager activation must not run; it is
// empty when the activation is not blocked.
type configRestoreExecutionResult struct {
	Plan             planner.ConfigPlan
	RestoreItems     []restore.RestoreResult
	Results          []restore.RestoreResult
	EventResults     []restore.RestoreResult
	JournalPath      string
	HomeManagerBlock configRestoreBlock
}

type preparedConfigRestoreExecution struct {
	setIndex        int
	stage           *migration.StageResult
	materialized    *configrestore.MaterializedSet
	transactionRoot string
	home            bool
	homeFiles       []configrestore.HomeFile
}

func newConfigRestoreExecutionSession(
	runtime *configRestoreRuntime,
	evidence configRestoreEvidenceSource,
) *configRestoreExecutionSession {
	return &configRestoreExecutionSession{
		runtime: runtime, coordinator: newConfigRestoreCoordinator(runtime, evidence),
	}
}

func (session *configRestoreExecutionSession) Preview(ctx context.Context) (planner.ConfigPlan, error) {
	if session == nil || session.coordinator == nil {
		return emptyConfigRestorePlan(), fmt.Errorf("config restore execution session is not initialized")
	}
	return session.coordinator.Preview(ctx)
}

func (session *configRestoreExecutionSession) Execute(
	ctx context.Context,
	options configRestoreExecutionOptions,
) (result configRestoreExecutionResult, envErr *envelope.Error) {
	ctx = desktopSettingsContext(ctx)
	if session != nil {
		session.lastExecution = &result
	}
	result = configRestoreExecutionResult{
		Plan: emptyConfigRestorePlan(), RestoreItems: []restore.RestoreResult{}, Results: []restore.RestoreResult{},
		EventResults: []restore.RestoreResult{},
	}
	if session == nil || session.runtime == nil || session.coordinator == nil {
		return result, configRestoreInternalError("configuration restore session is not initialized")
	}
	// An error keeps what the run restored before it.
	defer func() {
		session.runtime.notes.add(session.runtime.inputs.looksAfter(result.RestoreItems)...)
		result.Results = append(result.Results, result.RestoreItems...)
	}()
	if options.RestoreEnabled {
		session.runtime.notes.add(waitForLibreOffice(&session.runtime.inputs, configRestoreActionOptions(options))...)
	}
	if options.Emitter != nil && shouldFrameConfigRestoreEvents(session.runtime.inputs, options.RestoreEnabled) {
		options.Emitter.EmitPhase("restore")
		defer func() {
			emitConfigRestoreSummary(options.Emitter, result.EventResults)
		}()
	}
	plan, err := session.coordinator.Final(ctx, options.RestoreEnabled)
	if err != nil {
		return result, configRestoreInternalError(err.Error())
	}
	if provider, ok := session.coordinator.(configRestoreDetectionFailureProvider); ok {
		emitConfigRestoreDetectionFailures(options.Emitter, provider.DetectionFailures())
	}
	markSelectedConfigRestoreSetsPlanned(&plan)
	if !options.RestoreEnabled {
		// Coordinator implementations used by production already apply this;
		// retaining the overlay here keeps alternate prepared coordinators safe.
		overlayConfigRestoreNotEnabled(&plan)
	}
	result.Plan = plan
	legacyPreview := previewLegacyConfigRestorePlan(session.runtime.inputs, options.RestoreEnabled)
	if !options.RestoreEnabled {
		emitGenerationConfigResolutions(options.Emitter, result.Plan)
		emitGenerationConfigResolutions(options.Emitter, legacyPreview)
		result.Plan = mergeConfigRestorePlans(result.Plan, legacyPreview)
		return result, nil
	}

	needsGeneration := selectedGenerationConfigRestoreExists(result.Plan)
	needsNonGeneration := selectedLegacyConfigRestoreExists(session.runtime.inputs) || len(session.runtime.inputs.ordinaryRestores) > 0
	// An activation writes files and dconf keys too, so it also waits for the lock and the recovery.
	needsHomeManager := options.HomeManagerLeaves != nil || options.HomeManagerDconfKeys != nil || len(options.HomeManagerTargets) > 0
	needsGuard := needsGeneration || needsNonGeneration || needsHomeManager
	if needsHomeManager && !needsGeneration && !needsNonGeneration {
		// The collision check compares every file of the activation with what is held.
		ctx = configrestore.WithHeldRecords(ctx)
	}
	if options.DryRun {
		var aside []*configrestore.PendingRevert
		if needsGuard {
			var asideErr error
			if aside, asideErr = session.runtime.notes.preview(ctx, options); asideErr != nil {
				emitGenerationConfigResolutions(options.Emitter, result.Plan)
				return result, configRestoreRecoveryError(asideErr)
			}
		}
		prepared := session.stageAndMaterialize(ctx, &result.Plan, options)
		defer closePreparedConfigRestoreExecutions(prepared)
		if options.PrepareHomeManager != nil {
			options.HomeManagerTargets = options.PrepareHomeManager(&result.Plan, prepared)
		}
		consumerOwned := homeManagerConsumerSets(result.Plan, prepared)
		options.homeModulePlaces = homeModulePlaces(consumerOwned, prepared)
		prepared = executablePreparedConfigRestoreSets(result.Plan, prepared)
		collisions := applyUnifiedConcreteConfigRestoreCollisions(&result.Plan, prepared, session.runtime.inputs, options, aside, session.runtime.notes.keptSettings())
		result.HomeManagerBlock = collisions.homeManagerBlock
		for index := range consumerOwned {
			if collisions.homeManagerBlock.reason != "" {
				// Preview reports the row outcome that apply would, before it emits the resolutions.
				collisions.homeManagerBlock.mark(&result.Plan.Sets[index])
			} else if options.HomeManagerNotEvaluated {
				markConfigRestoreFailure(&result.Plan.Sets[index], planner.ReasonNotChecked, planner.StatusSkipped)
			}
		}
		applyLegacyConcreteConfigRestoreCollisions(&legacyPreview, collisions)
		session.runtime.notes.add(collisions.heldItemWarnings...)
		emitUntouchedInterruptedRestores(options.Emitter, aside, collisions)
		prepared = executablePreparedConfigRestoreSets(result.Plan, prepared)
		dryRunOutcomes := make(map[int]configRestoreSetOutcome, len(prepared))
		dryRunItems := make(map[int][]restore.RestoreResult, len(prepared))
		for _, item := range prepared {
			outcome := inspectDryRunConfigRestoreSet(ctx, item.materialized, options.Registry, options.HostBoundary, options.StateDir)
			applyConfigRestoreSetOutcome(&result.Plan.Sets[item.setIndex], outcome)
			items := configRestoreResultsForSet(result.Plan.Sets[item.setIndex], item.materialized, outcome, options.DryRun)
			dryRunOutcomes[item.setIndex] = outcome
			dryRunItems[item.setIndex] = items
			result.RestoreItems = append(result.RestoreItems, items...)
			result.EventResults = append(result.EventResults, items...)
		}
		emitGenerationConfigResolutions(options.Emitter, result.Plan)
		emitGenerationConfigResolutions(options.Emitter, legacyPreview)
		for _, item := range prepared {
			emitGenerationConfigRestoreStarts(
				options.Emitter, result.Plan.Sets[item.setIndex], item.materialized, dryRunOutcomes[item.setIndex].Prepared, options.DryRun,
			)
			items := dryRunItems[item.setIndex]
			emitConfigRestoreItems(options.Emitter, items, result.Plan.Sets[item.setIndex].Source.ModuleID, options.DryRun)
		}
		legacy, ordinary, eventResults, runErr := executeLegacyAndOrdinaryConfigRestores(session.runtime.inputs, options, collisions)
		if runErr != nil {
			return result, runErr
		}
		result.Plan = mergeConfigRestorePlans(result.Plan, legacy.Plan)
		result.RestoreItems = append(result.RestoreItems, legacy.RestoreItems...)
		result.RestoreItems = append(result.RestoreItems, ordinary...)
		result.EventResults = append(result.EventResults, eventResults...)
		recomputeConfigPlanSummary(&result.Plan)
		return result, nil
	}
	if !needsGuard {
		emitGenerationConfigResolutions(options.Emitter, result.Plan)
		emitGenerationConfigResolutions(options.Emitter, legacyPreview)
		result.Plan = mergeConfigRestorePlans(result.Plan, legacyPreview)
		recomputeConfigPlanSummary(&result.Plan)
		return result, nil
	}
	if beginLiveConfigRestoreFn == nil {
		emitGenerationConfigResolutions(options.Emitter, result.Plan)
		return result, configRestoreInternalError("live configuration restore lock/recovery coordinator is unavailable")
	}
	guard, err := session.runtime.notes.begin(ctx, options)
	if err != nil {
		emitGenerationConfigResolutions(options.Emitter, result.Plan)
		recoveryErr := configRestoreRecoveryError(err)
		if needsHomeManager {
			recoveryErr.Message += " " + packagesOnlyNote
		}
		return result, recoveryErr
	}
	if guard == nil {
		emitGenerationConfigResolutions(options.Emitter, result.Plan)
		return result, configRestoreInternalError("live configuration restore coordinator returned a nil guard")
	}
	if options.Emitter != nil {
		for _, target := range guard.KeptInRecovery() {
			emitKeptSetting(options.Emitter, target)
		}
	}
	defer func() {
		if closeErr := guard.Close(); closeErr != nil && envErr == nil {
			envErr = configRestoreInternalError("failed to release configuration restore guard: " + closeErr.Error())
		}
	}()

	// Recovery must complete while the guard is held before materialization:
	// merge and append strategies may read the live target to derive desired bytes.
	prepared := session.stageAndMaterialize(ctx, &result.Plan, options)
	defer closePreparedConfigRestoreExecutions(prepared)
	if options.PrepareHomeManager != nil {
		options.HomeManagerTargets = options.PrepareHomeManager(&result.Plan, prepared)
	}
	// The Home Manager consumer emits the one final resolution for each set it accepted.
	consumerOwned := homeManagerConsumerSets(result.Plan, prepared)
	options.homeModulePlaces = homeModulePlaces(consumerOwned, prepared)
	prepared = executablePreparedConfigRestoreSets(result.Plan, prepared)
	aside := guard.SetAside()
	collisions := applyUnifiedConcreteConfigRestoreCollisions(&result.Plan, prepared, session.runtime.inputs, options, aside, session.runtime.notes.keptSettings())
	result.HomeManagerBlock = collisions.homeManagerBlock
	applyLegacyConcreteConfigRestoreCollisions(&legacyPreview, collisions)
	session.runtime.notes.add(collisions.heldItemWarnings...)
	emitUntouchedInterruptedRestores(options.Emitter, aside, collisions)
	earlyItems := make(map[int][]restore.RestoreResult, len(prepared))
	for index := range prepared {
		item := &prepared[index]
		set := &result.Plan.Sets[item.setIndex]
		if !selectedConfigRestorePlanSet(*set) {
			continue
		}
		outcome := inspectLiveConfigRestoreSetFn(ctx, item.materialized, options.Registry, options.HostBoundary, options.StateDir)
		if outcome.Status == planner.StatusPlanned {
			continue
		}
		applyConfigRestoreSetOutcome(set, outcome)
		earlyItems[item.setIndex] = configRestoreResultsForSet(*set, item.materialized, outcome, options.DryRun)
	}
	for index := range prepared {
		item := &prepared[index]
		set := &result.Plan.Sets[item.setIndex]
		if !selectedConfigRestorePlanSet(*set) {
			continue
		}
		transactionRoot, err := guard.CreateTransactionRoot(set.Source.CaptureID)
		if err != nil {
			outcome := failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
			applyConfigRestoreSetOutcome(set, outcome)
			continue
		}
		item.transactionRoot = transactionRoot
	}
	defer func() {
		var discardErrors []error
		for _, item := range prepared {
			if item.transactionRoot != "" {
				if err := guard.DiscardTransactionRoot(item.transactionRoot); err != nil {
					discardErrors = append(discardErrors, err)
				}
			}
		}
		if envErr == nil {
			if err := errors.Join(discardErrors...); err != nil {
				envErr = configRestoreInternalError("failed to discard unused configuration restore transactions: " + err.Error())
			}
		}
	}()
	prepared = executablePreparedConfigRestoreSets(result.Plan, prepared)
	emittedResolutions := make(map[int]bool, len(result.Plan.Sets))
	for index, set := range result.Plan.Sets {
		if !selectedConfigRestorePlanSet(set) {
			emitGenerationConfigResolution(options.Emitter, set)
			emittedResolutions[index] = true
		}
	}
	for index := range result.Plan.Sets {
		items, ok := earlyItems[index]
		if !ok {
			continue
		}
		result.RestoreItems = append(result.RestoreItems, items...)
		result.EventResults = append(result.EventResults, items...)
		emitConfigRestoreItems(options.Emitter, items, result.Plan.Sets[index].Source.ModuleID, options.DryRun)
	}
	for _, set := range legacyPreview.Sets {
		if set.Resolution.Status != planner.StatusPlanned {
			emitGenerationConfigResolution(options.Emitter, set)
		}
	}

	failStop := false
	for _, item := range prepared {
		set := &result.Plan.Sets[item.setIndex]
		if failStop {
			markConfigRestoreRecoveryRequired(set)
			emitGenerationConfigResolution(options.Emitter, *set)
			emittedResolutions[item.setIndex] = true
			continue
		}
		readyCalled := false
		outcome := executeLiveConfigRestoreSetFn(ctx, configRestoreLiveSetRequest{
			Materialized: item.materialized, TransactionRoot: item.transactionRoot,
			Lineage: configRestoreJournalLineage(options.RunID, *set), Registry: options.Registry,
			Observer: newConfigRestoreTransactionObserver(options.Emitter, set.Source.CaptureID, set.Source.ConfigSetID),
			Boundary: options.HostBoundary,
			Ready: func(prepared *configrestore.PreparedSet) {
				emitGenerationConfigResolution(options.Emitter, *set)
				emittedResolutions[item.setIndex] = true
				emitGenerationConfigRestoreStarts(options.Emitter, *set, item.materialized, prepared, options.DryRun)
				readyCalled = true
			},
		})
		applyConfigRestoreSetOutcome(set, outcome)
		if !readyCalled {
			emitGenerationConfigResolution(options.Emitter, *set)
			emittedResolutions[item.setIndex] = true
			emitGenerationConfigRestoreStarts(options.Emitter, *set, item.materialized, outcome.Prepared, options.DryRun)
		}
		items := configRestoreResultsForSet(*set, item.materialized, outcome, options.DryRun)
		result.RestoreItems = append(result.RestoreItems, items...)
		result.EventResults = append(result.EventResults, items...)
		emitConfigRestoreItems(options.Emitter, items, set.Source.ModuleID, options.DryRun)
		if outcome.Reason != nil && *outcome.Reason == planner.ReasonJournalIntentFailed {
			for index := range result.Plan.Sets {
				if emittedResolutions[index] {
					continue
				}
				set := &result.Plan.Sets[index]
				if selectedConfigRestorePlanSet(*set) {
					markConfigRestoreRecoveryRequired(set)
				}
				emitGenerationConfigResolution(options.Emitter, *set)
				emittedResolutions[index] = true
			}
			recomputeConfigPlanSummary(&result.Plan)
			legacyPreview = overlayLegacyRecoveryRequired(legacyPreview, session.runtime.inputs)
			emitPlannedLegacyConfigResolutions(options.Emitter, legacyPreview)
			result.Plan = mergeConfigRestorePlans(result.Plan, legacyPreview)
			return result, envelope.NewError(envelope.ErrRestoreFailed, "Failed to persist configuration restore intent.").
				WithDetail(map[string]string{"reason": planner.ReasonJournalIntentFailed.String(), "diagnostic": outcome.Err.Error()}).
				WithRemediation("Review the journal storage failure, resolve its cause, and retry.")
		}
		if !outcome.CanContinue {
			failStop = true
		}
	}
	if failStop {
		for _, item := range prepared {
			set := &result.Plan.Sets[item.setIndex]
			if set.Resolution.Status == planner.StatusPlanned {
				markConfigRestoreRecoveryRequired(set)
			}
		}
	}
	for index, set := range result.Plan.Sets {
		if !emittedResolutions[index] && !consumerOwned[index] {
			emitGenerationConfigResolution(options.Emitter, set)
		}
	}
	if failStop {
		legacyPreview = overlayLegacyRecoveryRequired(legacyPreview, session.runtime.inputs)
		emitPlannedLegacyConfigResolutions(options.Emitter, legacyPreview)
		result.Plan = mergeConfigRestorePlans(result.Plan, legacyPreview)
	} else {
		emitPlannedLegacyConfigResolutions(options.Emitter, legacyPreview)
		if options.recorder, err = guard.RecordEntries(configrestore.RestoreJournal{
			LogsDir: options.JournalLogsDir, ManifestPath: options.ManifestPath, ManifestDir: options.ManifestDir, ExportRoot: options.ExportRoot,
		}); err != nil {
			return result, configRestoreJournalError(err)
		}
		legacy, ordinary, eventResults, runErr := executeLegacyAndOrdinaryConfigRestores(session.runtime.inputs, options, collisions)
		// A held item wrote nothing, so it must not become the newest restore to undo. An item of a module
		// can have the same ID.
		legacyItems := slices.Concat(legacy.RestoreItems, slices.DeleteFunc(slices.Clone(ordinary), func(item restore.RestoreResult) bool { return collisions.heldItems[item.ID] }))
		// What was written before an error can be undone too.
		journalPath, journalErr := guard.FinishEntries(legacyItems)
		result.JournalPath = journalPath
		if runErr != nil {
			if journalErr != nil {
				runErr.Message += " " + configRestoreJournalError(journalErr).Message
			}
			return result, runErr
		}
		result.Plan = mergeConfigRestorePlans(result.Plan, legacy.Plan)
		result.RestoreItems = append(result.RestoreItems, legacy.RestoreItems...)
		result.RestoreItems = append(result.RestoreItems, ordinary...)
		result.EventResults = append(result.EventResults, eventResults...)
		if journalErr != nil {
			return result, configRestoreJournalError(journalErr)
		}
	}
	recomputeConfigPlanSummary(&result.Plan)
	return result, nil
}

// configRestoreJournalError reports that the restore is not in the history. The next command
// puts it there from its records.
func configRestoreJournalError(err error) *envelope.Error {
	var registration *configrestore.JournalRegistrationError
	if errors.As(err, &registration) {
		return envelope.NewError(envelope.ErrRestoreFailed, "Failed to register the legacy restore journal.").
			WithDetail(map[string]string{"reason": "legacy_journal_registration_failed", "diagnostic": registration.Err.Error()}).
			WithRemediation("Review the configuration restore store failure, then retry.")
	}
	return envelope.NewError(envelope.ErrRestoreFailed, "Failed to write the configuration restore journal.").
		WithDetail(map[string]string{"reason": err.Error()}).
		WithRemediation("Verify the Endstate journal directory is writable, then retry.")
}

// packagesOnlyNote ends the error of a live apply that stops before Home Manager runs.
const packagesOnlyNote = "This apply has finished its package step, but it did not activate Home Manager."

// configRestoreRecoveryError reports that the restore history stops the command.
func configRestoreRecoveryError(err error) *envelope.Error {
	message, reason := "Configuration restore recovery failed.", "recovery_failed"
	remediation := "Resolve the pending configuration recovery failure, then retry."
	detail := map[string]string{"diagnostic": err.Error()}
	if errors.Is(err, configrestore.ErrRecoveryRequired) {
		message, reason = "Configuration restore recovery is required.", planner.ReasonRecoveryRequired.String()
	}
	if target, cause, step := stoppedUndo(err); target != "" {
		message, remediation, detail["target"] = message+" "+cause, step+". Then run the command again.", target
	}
	var recovery *configrestore.RecoveryError
	if errors.As(err, &recovery) && recovery.Record != "" {
		if recovery.Foreign {
			message = "Endstate keeps its restore records in " + filepath.Dir(recovery.Record) + ", and " + recovery.Record + " is not one of them."
			remediation = "Move " + recovery.Record + " to another folder. Then run the command again."
		} else {
			message, remediation = "Endstate cannot use its restore records in "+recovery.Record+".", unusableRecordStep(recovery)
		}
	}
	detail["reason"] = reason
	return envelope.NewError(envelope.ErrRestoreFailed, message).WithDetail(detail).WithRemediation(remediation)
}

// emitUntouchedInterruptedRestores names each interrupted restore that recovery could
// not undo and that no blocked owner names already.
func emitUntouchedInterruptedRestores(emitter *events.Emitter, aside []*configrestore.PendingRevert, state configRestoreCollisionState) {
	if emitter == nil {
		return
	}
	for _, held := range aside {
		if !state.named[held] {
			reason, remediation := describePendingRevert(held)
			emitter.EmitError("item", reason+" "+remediation, held.ModuleID)
		}
	}
}

func emitGenerationConfigResolutions(emitter *events.Emitter, plan planner.ConfigPlan) {
	for _, set := range plan.Sets {
		emitGenerationConfigResolution(emitter, set)
	}
}

const configRestoreDetectionDetailLimit = 1024

func emitConfigRestoreDetectionFailures(
	emitter *events.Emitter,
	failures []configRestoreDetectionFailure,
) {
	if emitter == nil {
		return
	}
	for _, failure := range normalizedConfigRestoreDetectionFailures(failures) {
		driverName := failure.Driver
		if driverName == "" {
			driverName = "unknown"
		}
		ref := failure.Ref
		if ref == "" {
			ref = "unknown"
		}
		detail := sanitizeConfigRestoreDetectionDetail(failure.Detail)
		if detail == "" {
			detail = "package driver is unavailable"
		}
		emitter.EmitError(
			"item",
			fmt.Sprintf(
				"configuration target detection failed (driver=%s, ref=%s): %s",
				driverName, ref, detail,
			),
			failure.ModuleID,
		)
	}
}

func sanitizeConfigRestoreDetectionDetail(detail string) string {
	return boundConfigRestoreDetail(redactConfigRestoreHostPaths(normalizeConfigRestoreDetail(detail)))
}

// sanitizeConfigRestoreRefusal bounds the cause of a desktop refusal without
// redacting paths: the backend words its refusals to name a file as "~/..." under the
// home directory or by its system path, and the person needs that name to act.
func sanitizeConfigRestoreRefusal(detail string) string {
	return boundConfigRestoreDetail(normalizeConfigRestoreDetail(detail))
}

func normalizeConfigRestoreDetail(detail string) string {
	return strings.Join(strings.Fields(strings.ToValidUTF8(detail, "�")), " ")
}

func boundConfigRestoreDetail(detail string) string {
	if len(detail) <= configRestoreDetectionDetailLimit {
		return detail
	}
	suffix := "…"
	cut := configRestoreDetectionDetailLimit - len(suffix)
	for cut > 0 && !utf8.ValidString(detail[:cut]) {
		cut--
	}
	return strings.TrimSpace(detail[:cut]) + suffix
}

func redactConfigRestoreHostPaths(detail string) string {
	var redacted strings.Builder
	last := 0
	for index := 0; index < len(detail); {
		if !configRestoreHostPathStartsAt(detail, index) {
			_, width := utf8.DecodeRuneInString(detail[index:])
			index += width
			continue
		}
		end := index
		for end < len(detail) {
			r, width := utf8.DecodeRuneInString(detail[end:])
			if unicode.IsSpace(r) || strings.ContainsRune("\"')]}>,;", r) {
				break
			}
			end += width
		}
		redacted.WriteString(detail[last:index])
		redacted.WriteString("[local path]")
		last, index = end, end
	}
	if last == 0 {
		return detail
	}
	redacted.WriteString(detail[last:])
	return redacted.String()
}

func configRestoreHostPathStartsAt(detail string, index int) bool {
	if index < 0 || index >= len(detail) || !configRestoreHostPathBoundary(detail, index) {
		return false
	}
	remaining := detail[index:]
	switch remaining[0] {
	case '/':
		return len(remaining) == 1 || remaining[1] != '/'
	case '~':
		return len(remaining) > 1 && (remaining[1] == '/' || remaining[1] == '\\')
	case '\\':
		return len(remaining) > 1 && remaining[1] == '\\'
	default:
		if len(remaining) < 3 || !isASCIIAlpha(remaining[0]) || remaining[1] != ':' ||
			(remaining[2] != '/' && remaining[2] != '\\') {
			return false
		}
		return len(remaining) == 3 || remaining[2] == '\\' || remaining[3] != '/'
	}
}

func configRestoreHostPathBoundary(detail string, index int) bool {
	if index == 0 {
		return true
	}
	previous, _ := utf8.DecodeLastRuneInString(detail[:index])
	return unicode.IsSpace(previous) || unicode.IsSymbol(previous) ||
		(unicode.IsPunct(previous) && previous != '/' && previous != '\\')
}

func isASCIIAlpha(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func emitGenerationConfigResolution(emitter *events.Emitter, set planner.PlanSet) {
	if emitter != nil {
		emitter.EmitConfigResolution(set)
	}
}

func emitPlannedLegacyConfigResolutions(emitter *events.Emitter, plan planner.ConfigPlan) {
	for _, set := range plan.Sets {
		if set.Resolution.Status == planner.StatusPlanned {
			emitGenerationConfigResolution(emitter, set)
		}
	}
}

func shouldFrameConfigRestoreEvents(inputs configRestoreInputs, restoreEnabled bool) bool {
	return inputs.hasConfigPayloads || len(inputs.generationSources) > 0 || len(inputs.legacyLanes) > 0 ||
		(restoreEnabled && len(inputs.ordinaryRestores) > 0)
}

func markSelectedConfigRestoreSetsPlanned(plan *planner.ConfigPlan) {
	if plan == nil {
		return
	}
	for index := range plan.Sets {
		set := &plan.Sets[index]
		if set.Resolution.Status == "" && set.Resolution.Reason == nil &&
			(set.Resolution.Resolution == planner.ResolutionDirect || set.Resolution.Resolution == planner.ResolutionMigrate) {
			set.Resolution.Status = planner.StatusPlanned
			set.Resolution = planner.ProjectConfigResolution(*set)
		}
	}
	recomputeConfigPlanSummary(plan)
}

func closePreparedConfigRestoreExecutions(prepared []preparedConfigRestoreExecution) {
	for _, item := range prepared {
		if !item.home {
			_ = item.stage.Close()
		}
	}
}

func selectedGenerationConfigRestoreExists(plan planner.ConfigPlan) bool {
	for _, set := range plan.Sets {
		if selectedConfigRestorePlanSet(set) {
			return true
		}
	}
	return false
}

func configStageParent(stateDir string, validation *validationmode.Context) (string, error) {
	if validation == nil {
		return bundle.UnpackFolder()
	}
	parent := filepath.Join(stateDir, "config-staging")
	if err := validation.ValidateSandboxPath(parent); err != nil {
		return "", err
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	return parent, validation.ValidateSandboxPath(parent)
}

func (session *configRestoreExecutionSession) stageAndMaterialize(
	ctx context.Context,
	plan *planner.ConfigPlan,
	options configRestoreExecutionOptions,
) []preparedConfigRestoreExecution {
	prepared := make([]preparedConfigRestoreExecution, 0, len(plan.Sets))
	stageParent, stageErr := configStageParent(options.StateDir, options.ValidationContext)
	for index := range plan.Sets {
		set := &plan.Sets[index]
		if !selectedConfigRestorePlanSet(*set) {
			continue
		}
		// The planner pins the current trusted strategy on every resolved set; a missing or unknown one never means direct copying.
		if set.SettingsStrategy != modules.RealizationEndstateRestore && set.SettingsStrategy != modules.RealizationHomeManager {
			markConfigRestoreFailure(set, planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			continue
		}
		if set.SettingsStrategy == modules.RealizationHomeManager && options.PrepareHomeManager == nil {
			markConfigRestoreFailure(set, planner.ReasonSettingsStrategyUnavailable, planner.StatusSkipped)
			continue
		}
		if stageErr != nil {
			markConfigRestoreFailure(set, planner.ReasonStagingValidationFailed, planner.StatusFailed)
			continue
		}
		source, ok := session.runtime.sourceForCapture(set.Source.CaptureID)
		if !ok {
			markConfigRestoreFailure(set, planner.ReasonStagingValidationFailed, planner.StatusFailed)
			continue
		}
		stage, err := source.stage(ctx, migration.StageRequest{
			CaptureID: set.Source.CaptureID, SourceGeneration: set.Source.Generation,
			TargetGeneration: set.TargetGenerationDef, MigrationEdges: set.MigrationEdges, Mapping: set.Mapping,
			TempParent: stageParent,
			Observer:   events.NewMigrationStageObserver(options.Emitter, set.Source.ConfigSetID),
		})
		if err != nil {
			reason := planner.ReasonStagingValidationFailed
			if migration.CodeOf(err) == migration.CodePayloadIntegrityFailed {
				reason = planner.ReasonPayloadIntegrityFailed
			}
			markConfigRestoreRefused(set, reason, planner.StatusFailed, configdoc.TooLargeText(err))
			continue
		}
		if set.SettingsStrategy == modules.RealizationHomeManager {
			files, resolveErr := configrestore.ResolveHomeFiles(ctx, configrestore.Request{
				Stage: stage, Plan: *set, ProcessPatterns: session.runtime.processPatterns(set.Source.ModuleID),
				ProcessObserver: options.ProcessObserver, Boundary: options.HostBoundary,
			})
			if resolveErr != nil {
				_ = stage.Close()
				reason := planner.ReasonSettingsStrategyUnavailable
				if configrestore.CodeOf(resolveErr) == configrestore.CodeTargetOverlap {
					reason = planner.ReasonTargetCollision
				}
				markConfigRestoreFailure(set, reason, planner.StatusSkipped)
				continue
			}
			prepared = append(prepared, preparedConfigRestoreExecution{setIndex: index, stage: stage, home: true, homeFiles: files})
			continue
		}
		materialized, err := materializeConfigRestoreSetFn(ctx, configrestore.Request{
			Stage: stage, Plan: *set,
			ProcessPatterns: session.runtime.processPatterns(set.Source.ModuleID), ProcessObserver: options.ProcessObserver,
			Boundary: options.HostBoundary,
		})
		if err != nil {
			_ = stage.Close()
			reason := planner.ReasonStagingValidationFailed
			status := planner.StatusFailed
			switch configrestore.CodeOf(err) {
			case configrestore.CodeAppRunning:
				reason, status = planner.ReasonAppRunning, planner.StatusSkipped
			case configrestore.CodeTargetOverlap:
				reason = planner.ReasonTargetCollision
			}
			markConfigRestoreRefused(set, reason, status, cmp.Or(configdoc.TooLargeText(err), refusedMergeOfSet(err)))
			continue
		}
		if options.HostBoundary == nil {
			nameSourcesInSetup(materialized, stage.Root, source.payloadRoot, configRestoreActionOptions(options))
		}
		prepared = append(prepared, preparedConfigRestoreExecution{setIndex: index, stage: stage, materialized: materialized})
	}
	recomputeConfigPlanSummary(plan)
	return prepared
}

func selectedConfigRestorePlanSet(set planner.PlanSet) bool {
	return set.Resolution.Status == planner.StatusPlanned &&
		(set.Resolution.Resolution == planner.ResolutionDirect || set.Resolution.Resolution == planner.ResolutionMigrate) &&
		set.TargetGenerationDef != nil
}

func executablePreparedConfigRestoreSets(
	plan planner.ConfigPlan,
	prepared []preparedConfigRestoreExecution,
) []preparedConfigRestoreExecution {
	result := make([]preparedConfigRestoreExecution, 0, len(prepared))
	for _, item := range prepared {
		if !item.home && selectedConfigRestorePlanSet(plan.Sets[item.setIndex]) {
			result = append(result, item)
		}
	}
	return result
}

// homeManagerConsumerSets lists the sets that the Home Manager consumer accepted.
func homeManagerConsumerSets(plan planner.ConfigPlan, prepared []preparedConfigRestoreExecution) map[int]bool {
	owned := map[int]bool{}
	for _, item := range prepared {
		if item.home && selectedConfigRestorePlanSet(plan.Sets[item.setIndex]) {
			owned[item.setIndex] = true
		}
	}
	return owned
}

// setPreviewPrefix starts the name of the folder with the files that a preview of a config set writes. The
// process that made it follows.
const setPreviewPrefix = ".endstate-config-dry-run-"

func inspectDryRunConfigRestoreSet(
	ctx context.Context,
	set *configrestore.MaterializedSet,
	registry configrestore.RegistryMutator,
	boundary configrestore.HostBoundary,
	stateDir string,
) configRestoreSetOutcome {
	parent, err := stateDir, error(nil)
	if boundary == nil {
		if parent, err = bundle.UnpackFolder(); err != nil {
			return failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
		}
	} else {
		if err := boundary.ValidateFilesystemTarget(parent); err != nil {
			return failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
		}
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
		}
	}
	root, err := os.MkdirTemp(parent, safepath.Mine(setPreviewPrefix))
	if err != nil {
		return failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
	}
	if boundary != nil {
		if err := boundary.ValidateFilesystemTarget(root); err != nil {
			return failedConfigRestoreSet(planner.ReasonBackupFailed, err, true, nil)
		}
	}
	defer func() {
		if boundary == nil || boundary.ValidateFilesystemTarget(root) == nil {
			_ = os.RemoveAll(root)
		}
	}()
	prepared, err := prepareConfigRestoreSnapshotsFn(ctx, configrestore.SnapshotRequest{
		Set: set, TransactionRoot: root, RegistryReader: registry, Boundary: boundary,
	})
	if err != nil {
		return prepareFailedConfigRestoreSet(err)
	}
	if preparedConfigRestoreAlreadyCurrent(prepared) {
		reason := planner.ReasonAlreadyUpToDate
		return configRestoreSetOutcome{Status: planner.StatusSkipped, Reason: &reason, CanContinue: true, Prepared: prepared}
	}
	return configRestoreSetOutcome{Status: planner.StatusPlanned, CanContinue: true, Prepared: prepared}
}

func applyConfigRestoreSetOutcome(set *planner.PlanSet, outcome configRestoreSetOutcome) {
	if set == nil {
		return
	}
	set.Resolution.Status = outcome.Status
	set.Resolution.Reason = outcome.Reason
	set.CauseDetail = outcome.Refusal
	set.Resolution = planner.ProjectConfigResolution(*set)
}

func markConfigRestoreFailure(set *planner.PlanSet, reason planner.ResolutionReason, status planner.TerminalStatus) {
	markConfigRestoreRefused(set, reason, status, "")
}

// markConfigRestoreRefused is markConfigRestoreFailure with the cause, or "" when a person has no use for it.
// refusedMergeOfSet gives the text for a config set of which one file cannot be merged, with the name of that
// file, or "". The text names the next step for the file.
func refusedMergeOfSet(err error) string {
	text := restore.RefusedMergeText(err)
	var of *configrestore.Error
	if text != "" && errors.As(err, &of) && of.Target != "" {
		text = filepath.Base(of.Target) + ": " + text
	}
	return text
}

func markConfigRestoreRefused(set *planner.PlanSet, reason planner.ResolutionReason, status planner.TerminalStatus, cause string) {
	applyConfigRestoreSetOutcome(set, configRestoreSetOutcome{Status: status, Reason: &reason, CanContinue: true, Refusal: cause})
}

func markConfigRestoreRecoveryRequired(set *planner.PlanSet) {
	markConfigRestoreFailure(set, planner.ReasonRecoveryRequired, planner.StatusSkipped)
}

func configRestoreJournalLineage(runID string, set planner.PlanSet) configrestore.JournalLineage {
	return configrestore.JournalLineage{
		RunID: runID, CaptureID: set.Source.CaptureID, ModuleID: set.Source.ModuleID,
		ConfigSetID: set.Source.ConfigSetID, TargetInstanceID: set.Resolution.TargetInstanceID,
		TargetConfigSetID: set.Resolution.TargetConfigSetID, MappingID: set.Resolution.MappingID,
		SourcePlatform: set.Resolution.SourcePlatform, TargetPlatform: set.Resolution.TargetPlatform,
		SourceGeneration: set.Source.Generation, TargetGeneration: set.Resolution.TargetGeneration,
		MigrationPath:               append([]string{}, set.Resolution.MigrationPath...),
		SourceGenerationFingerprint: set.Source.GenerationFingerprint,
		CaptureModuleRevision:       set.Source.ModuleRevision, RestoreModuleRevision: set.Resolution.RestoreModuleRevision,
	}
}

// kdeAppliesLaterWarning tells the user that a KConfig write is on disk but its
// reader has not read it yet: the file is the whole effect until the next reload.
// The reader is a fact about the file, so kconfig names it; a restored KConfig
// target always has one, because the backend refuses a file with none.
func kdeAppliesLaterWarning(target desktopsettings.Target) string {
	reader, _ := kconfig.ReaderLabel(target.File)
	return "KDE applies this setting when " + reader + " next reloads its configuration or you log in again."
}

// nextSignInWarning is for a session that does not take a changed value while it runs.
const nextSignInWarning = "This change comes at the next sign-in."

// desktopChoiceRemovedWarning tells the user that the capture held no choice of its own
// for a setting that this machine has one for. It reads true before and after the write.
const desktopChoiceRemovedWarning = "Your own choice for this setting is removed, and the desktop's default applies."

// nameSourcesInSetup gives each action of a set the name of its source in the setup. The action reads a
// copy, which is gone when the command answers. For a file that a migration made it is the payload root.
func nameSourcesInSetup(materialized *configrestore.MaterializedSet, copies, payload string, options restore.RestoreOptions) {
	for index := range materialized.Actions {
		action := &materialized.Actions[index]
		relative, err := filepath.Rel(copies, action.Source)
		if action.Source == "" || err != nil || !filepath.IsLocal(relative) {
			continue
		}
		named := filepath.Join(payload, relative)
		if _, err := os.Lstat(named); err != nil {
			named = payload
		}
		action.SourceInSetup, _ = options.InSetup(named)
	}
}

// configRestoreResultsForSet projects one config set's outcome onto its
// concrete restore items. preview is the run's dry-run flag: a preview's prior
// snapshots live in a disposable root that is deleted after inspection, so a
// preview item reports no backup.
func configRestoreResultsForSet(
	set planner.PlanSet,
	materialized *configrestore.MaterializedSet,
	outcome configRestoreSetOutcome,
	preview bool,
) []restore.RestoreResult {
	if materialized == nil {
		return []restore.RestoreResult{}
	}
	prepared := []configrestore.PreparedAction{}
	if outcome.Prepared != nil {
		prepared = outcome.Prepared.Actions()
	}
	failure := ""
	if outcome.Err != nil {
		targets := make([]string, 0, len(materialized.Actions))
		for _, action := range materialized.Actions {
			targets = append(targets, action.Target)
		}
		failure = restore.FailureText(outcome.Err, targets)
		for _, action := range materialized.Actions {
			if action.SourceInSetup != "" {
				failure = strings.ReplaceAll(failure, action.Source, action.SourceInSetup)
			}
		}
	}
	results := make([]restore.RestoreResult, 0, len(materialized.Actions))
	for index, action := range materialized.Actions {
		status := "restored"
		switch {
		// A refused set is skipped, but its items were not restored and are not up to date.
		case outcome.Refusal != "":
			status = "failed"
		case outcome.Status == planner.StatusSkipped:
			status = "skipped_up_to_date"
		case outcome.Status == planner.StatusFailed || outcome.Status == planner.StatusRolledBack || outcome.Status == planner.StatusRollbackFailed:
			status = "failed"
		}
		item := restore.RestoreResult{
			ID:     fmt.Sprintf("config:%s:%06d", set.Source.CaptureID, index),
			Source: cmp.Or(action.SourceInSetup, action.Source), Target: action.Target, Status: status, RestoreType: action.Strategy,
			Label: action.Label, CaptureID: set.Source.CaptureID, ConfigSetID: set.Source.ConfigSetID,
			TargetInstanceID: set.Resolution.TargetInstanceID,
			SourceGeneration: set.Source.Generation, TargetGeneration: set.Resolution.TargetGeneration,
		}
		if action.RegistryValue != nil {
			item.RegistryKey, item.RegistryValueName = action.RegistryValue.Key, action.RegistryValue.ValueName
		}
		item.Error = failure
		if status == "restored" && !preview && action.DesktopTarget != nil && action.DesktopTarget.Backend() == "kconfig" {
			if !kconfig.AnnouncesChange(action.DesktopTarget.File) {
				item.Warnings = append(item.Warnings, kdeAppliesLaterWarning(*action.DesktopTarget))
			} else if index < len(prepared) && prepared[index].WaitsForSignIn() {
				item.Warnings = append(item.Warnings, nextSignInWarning)
			}
		}
		if index < len(prepared) {
			prior := prepared[index].Prior()
			item.TargetExistedBefore = prior.Kind != configrestore.StateAbsent
			if status == "restored" && prepared[index].RemovesDesktopChoice() {
				item.Warnings = append(item.Warnings, desktopChoiceRemovedWarning)
			}
			if outcome.Status != planner.StatusSkipped && !preview {
				item.BackupPath = prior.BackupPath
				item.BackupCreated = prior.BackupPath != ""
			}
		}
		results = append(results, item)
	}
	return results
}

// configRestoreBlock is why an owner must not write. With recovery_required, held is the
// interrupted restore that still owns one of its targets: writing there would lose the
// state that recovery has to put back. With setting_conflict, kept names a desktop value
// that this command's own recovery left, because something changed it after the restore.
// With home_files_would_be_removed, cause and remedy name the files that stay.
type configRestoreBlock struct {
	reason        planner.ResolutionReason
	held          *configrestore.PendingRevert
	kept          string
	cause, remedy string
	fault         string // with staging_validation_failed: the entry that failed its check, and why
}

// leaves says what this block leaves alone, and what the person does next. cause is ""
// for a block of another kind.
func (b configRestoreBlock) leaves() (cause, remediation string) {
	switch {
	case b.held != nil:
		return describePendingRevert(b.held)
	case b.kept != "":
		return b.kept + " " + keptSettingReason + ".", keptSettingStep
	}
	return b.cause, b.remedy
}

// mark records the block on the config set of its owner.
func (b configRestoreBlock) mark(set *planner.PlanSet) {
	outcome := configRestoreSetOutcome{Status: planner.StatusFailed, Reason: &b.reason, CanContinue: true}
	if cause, remediation := b.leaves(); cause != "" {
		outcome.Status = planner.StatusSkipped
		outcome.Refusal, set.ExecutionRemediation = cause, remediation
	} else if b.fault != "" {
		outcome.Refusal = b.fault
	}
	applyConfigRestoreSetOutcome(set, outcome)
}

// text is the block for an owner that has no config set to carry it.
func (b configRestoreBlock) text() string {
	cause, remediation := b.leaves()
	switch {
	case cause != "":
		return b.reason.String() + ": " + cause + " " + remediation
	case b.fault != "":
		return b.reason.String() + ": " + b.fault
	}
	return b.reason.String()
}

// homeManagerBlock is empty unless the selected Home Manager activation must not run.
// named holds the interrupted restores that a block names, and heldItems the inline
// restore entries that one of them, or a kept desktop value, stopped.
type configRestoreCollisionState struct {
	legacyCaptures   map[string]configRestoreBlock
	ordinaryActions  map[int]configRestoreBlock
	homeManagerBlock configRestoreBlock
	named            map[*configrestore.PendingRevert]bool
	heldItems        map[string]bool
	heldItemWarnings []CommandWarning
}

type ownedConfigRestoreClaim struct {
	claim       string
	unasked     bool // a preview left its place on a network share
	kind        string
	setIndex    int
	captureID   string
	actionIndex int
	action      *restore.RestoreAction
	block       configRestoreBlock // of a held claim: what it does to a writer
	backing     bool               // of a held claim, see heldClaim
}

func (claim ownedConfigRestoreClaim) ownerKey() string {
	switch claim.kind {
	case "generation":
		return fmt.Sprintf("generation:%d", claim.setIndex)
	case "legacy":
		return "legacy:" + claim.captureID
	default:
		return fmt.Sprintf("ordinary:%d", claim.actionIndex)
	}
}

// collidingClaims gives the claims that concreteConfigRestoreClaimsOverlap finds in conflict
// with another one of the list. It looks each claim up by the names above it, so the work
// grows with the list and not with its square.
//
// Exact repeated targets within one lane are ordered and journaled as a reversible state
// chain. Parent/child overlaps are not: changing a child also changes the parent's captured
// tree state, so they collide also within one lane, before any forward mutation.
func collidingClaims(claims []ownedConfigRestoreClaim) map[string]bool {
	colliding, owners := map[string]bool{}, make(map[string]string, len(claims))
	desktop := map[string][]string{} // the claims of desktop values by the file that stores them
	for _, one := range claims {
		key := one.ownerKey()
		if first, seen := owners[one.claim]; seen {
			if first != key {
				colliding[one.claim] = true
			}
			continue
		}
		owners[one.claim] = key
		if value, ok := strings.CutPrefix(one.claim, "desktop\x00"); ok {
			_, backing, _ := strings.Cut(value, "\x00")
			desktop[backing] = append(desktop[backing], one.claim)
		}
	}
	for claim := range owners {
		for _, above := range claimsAbove(claim) {
			if _, there := owners[above]; there {
				colliding[claim], colliding[above] = true, true
			}
		}
	}
	for _, values := range desktop {
		covered := false
		for claim := range owners {
			if desktopClaimCoversBacking(values[0], claim) {
				colliding[claim], covered = true, true
			}
		}
		for _, value := range values {
			colliding[value] = colliding[value] || covered
		}
	}
	return colliding
}

// claimsAbove gives the other claims that would change what claim changes: the folders of a
// file, and the registry keys that hold a key or a value.
func claimsAbove(claim string) (above []string) {
	kind, place, _ := strings.Cut(claim, "\x00")
	separator := byte('\\')
	switch kind {
	case "file":
		separator = '/'
	case "registry-key":
	case "registry-value":
		kind = "registry-key"
		place, _, _ = strings.Cut(place, "\x00")
		above = append(above, kind+"\x00"+place)
	default:
		return nil
	}
	for index := range len(place) {
		if place[index] == separator {
			above = append(above, kind+"\x00"+place[:index])
		}
	}
	return above
}

// holdBesideModules holds back each entry without a module that meets a place of a module: the same one,
// one in it or one around it. It gives the claims of all others, so the module is restored as if that
// entry were not there. colliding is of claims, and placed are the files that Home Manager places for a
// module.
func (state *configRestoreCollisionState) holdBesideModules(claims []ownedConfigRestoreClaim, colliding map[string]bool, ordinary []restore.RestoreAction, placed []string) (others []ownedConfigRestoreClaim) {
	places := slices.Clone(placed)
	for _, owner := range claims {
		if owner.kind != "ordinary" && colliding[owner.claim] {
			places = append(places, owner.claim)
		}
	}
	for _, owner := range claims {
		if owner.kind != "ordinary" || !colliding[owner.claim] && len(placed) == 0 || !anyClaimOverlaps(places, owner.claim) {
			others = append(others, owner)
			continue
		}
		action := ordinary[owner.actionIndex]
		state.ordinaryActions[owner.actionIndex] = configRestoreBlock{reason: planner.ReasonTargetCollision}
		state.heldItems[action.ID] = true
		target := action.Target
		if action.Type == "registry-set" {
			target = action.Key + `\` + action.ValueName
		}
		warning := CommandWarning{
			Code:    WarningRestoreEntryBesideModule,
			Message: target + " is not restored, because an app of this setup has its settings at that place, in it or around it. It stays in the setup.",
			Target:  restore.DescribeTarget(action),
		}
		// The word does not select an entry that belongs to a module by the folder of its source.
		if !restoreSourceModulePattern.MatchString(normalizeRestoreSource(action.Source)) {
			warning.TerminalHint = "To restore it, run the command again with --restore-filter " + manifestEntriesWord + "." +
				" That writes every entry of the setup that names no app, and it may write over the settings of an app." +
				" To undo it after the app: run revert, remove the empty folder that this leaves, if there is one, and run revert again for the app."
		}
		state.heldItemWarnings = append(state.heldItemWarnings, warning)
	}
	return others
}

// homeModulePlaces gives the claims of the files that Home Manager places for the modules of sets.
func homeModulePlaces(sets map[int]bool, prepared []preparedConfigRestoreExecution) (places []string) {
	for _, item := range prepared {
		if sets[item.setIndex] {
			for _, file := range item.homeFiles {
				places = append(places, homeTargetClaims(file.Target)...)
			}
		}
	}
	return places
}

// applyUnifiedConcreteConfigRestoreCollisions blocks every owner whose targets meet
// those of another owner, of an interrupted restore that recovery set aside, of a
// desktop value that recovery kept, or of an app from a link. An entry without a module never blocks a module.
func applyUnifiedConcreteConfigRestoreCollisions(
	plan *planner.ConfigPlan,
	prepared []preparedConfigRestoreExecution,
	inputs configRestoreInputs,
	options configRestoreExecutionOptions,
	aside []*configrestore.PendingRevert,
	kept []configrestore.Action,
) configRestoreCollisionState {
	state := configRestoreCollisionState{
		legacyCaptures: make(map[string]configRestoreBlock), ordinaryActions: make(map[int]configRestoreBlock),
		named: make(map[*configrestore.PendingRevert]bool), heldItems: make(map[string]bool),
	}
	claims, unread := []ownedConfigRestoreClaim{}, []ownedConfigRestoreClaim{}
	names := restore.NewTargetNames()
	// A preview does not ask the server of a place on a share, or of one that a link leads to one.
	onShare := func(path string) bool {
		if !options.DryRun {
			return false
		}
		share, err := safepath.LeadsToShare("", path)
		return err != nil || share != ""
	}
	for _, item := range prepared {
		for _, action := range item.materialized.Actions {
			claim := configRestoreClaimIn(names, action)
			if claim == "" {
				if action.Target != "" {
					// A folder above the target cannot be listed. Its path as given still
					// tells that an interrupted restore holds it.
					unread = append(unread, ownedConfigRestoreClaim{claim: "file\x00" + filepath.ToSlash(action.Target), kind: "generation", setIndex: item.setIndex, unasked: onShare(action.Target)})
				}
				continue
			}
			claims = append(claims, ownedConfigRestoreClaim{claim: claim, kind: "generation", setIndex: item.setIndex, unasked: onShare(action.Target)})
		}
	}
	restoreOptions := configRestoreActionOptions(options)
	// The claim of a target on a share has lost the form of a share on Linux, so the action tells it.
	leftOnShare := func(action restore.RestoreAction, claim string) bool {
		path, file := strings.CutPrefix(claim, "file\x00")
		return restore.PreviewLeavesTarget(action, restoreOptions) || file && onShare(path)
	}
	for _, lane := range inputs.legacyLanes {
		if !lane.selected {
			continue
		}
		laneClaims := []ownedConfigRestoreClaim{}
		valid := true
		for _, action := range convertToActions(lane.restoreEntries) {
			claim, err := legacyRestoreClaimIn(names, action, restoreOptions)
			if err != nil {
				state.legacyCaptures[lane.captureID] = configRestoreBlock{
					reason: planner.ReasonStagingValidationFailed,
					fault:  sanitizeConfigRestoreDetectionDetail(cmp.Or(action.Target, action.Key) + ": " + err.Error()),
				}
				valid = false
				break
			}
			if claim != "" {
				laneClaims = append(laneClaims, ownedConfigRestoreClaim{claim: claim, kind: "legacy", captureID: lane.captureID, action: &action,
					unasked: leftOnShare(action, claim)})
			}
		}
		if valid {
			claims = append(claims, laneClaims...)
		}
	}
	ordinary := convertToActions(inputs.ordinaryRestores)
	for index, action := range ordinary {
		claim, err := legacyRestoreClaimIn(names, action, restoreOptions)
		if err != nil {
			state.ordinaryActions[index] = configRestoreBlock{reason: planner.ReasonStagingValidationFailed, fault: err.Error()}
			continue
		}
		if claim != "" {
			claims = append(claims, ownedConfigRestoreClaim{claim: claim, kind: "ordinary", actionIndex: index, unasked: leftOnShare(action, claim)})
		}
	}
	heldClaims := []ownedConfigRestoreClaim{}
	hold := func(action configrestore.Action, block configRestoreBlock) {
		for _, holds := range heldActionClaims(action) {
			heldClaims = append(heldClaims, ownedConfigRestoreClaim{claim: holds.claim, kind: "held", block: block, backing: holds.backing})
		}
	}
	for _, held := range aside {
		for _, action := range held.Actions() {
			hold(action, configRestoreBlock{reason: planner.ReasonRecoveryRequired, held: held})
		}
	}
	for _, action := range kept {
		hold(action, configRestoreBlock{reason: planner.ReasonSettingConflict, kept: action.Target})
	}
	places := linkedAppPlaces()
	if len(places) > 0 {
		heldClaims = append(heldClaims, ownedConfigRestoreClaim{claim: unknownPlaceClaim, kind: "held", block: unknownPlaceBlock})
	}
	for _, place := range places {
		for _, holds := range heldFileClaims(place, false) {
			heldClaims = append(heldClaims, ownedConfigRestoreClaim{claim: holds.claim, kind: "held", block: linkedAppBlock(place)})
		}
	}
	homeClaims, homeErr := homeManagerConfigRestoreClaims(append(slices.Clone(claims), heldClaims...), options)
	if homeErr != nil {
		// Without the built leaves no overlap is known, but the activation must not
		// run unchecked; every other owner proceeds because nothing proves a conflict.
		state.homeManagerBlock.reason = planner.ReasonTargetDetectionFailed
	}
	blockedGeneration := make(map[int]configRestoreBlock)
	blockOwner := func(owner ownedConfigRestoreClaim) {
		block := configRestoreBlock{reason: planner.ReasonTargetCollision}
		switch owner.kind {
		case "generation":
			blockedGeneration[owner.setIndex] = block
		case "legacy":
			state.legacyCaptures[owner.captureID] = block
		case "ordinary":
			state.ordinaryActions[owner.actionIndex] = block
		}
	}
	colliding := collidingClaims(claims)
	// A file of a module that the run refuses writes nothing, so nobody waits for it. A config set with
	// such a file is refused before this and has no claims.
	if writes := slices.DeleteFunc(slices.Clone(claims), func(owner ownedConfigRestoreClaim) bool {
		return owner.action != nil && colliding[owner.claim] && restore.Refuses(*owner.action, restoreOptions)
	}); len(writes) < len(claims) {
		claims, colliding = writes, collidingClaims(writes)
	}
	if withoutOwn := state.holdBesideModules(claims, colliding, ordinary, options.homeModulePlaces); len(withoutOwn) < len(claims) {
		claims, colliding = withoutOwn, collidingClaims(withoutOwn)
	}
	for _, owner := range claims {
		if colliding[owner.claim] {
			blockOwner(owner)
		}
	}
	// Home Manager handles overlaps within its own atomic activation, so its
	// claims meet only the other owners' claims and never each other.
	for _, owner := range claims {
		if anyClaimOverlaps(homeClaims, owner.claim) {
			blockOwner(owner)
			state.homeManagerBlock.reason = planner.ReasonTargetCollision
		}
	}
	writers := append(slices.Clone(claims), unread...)
	spellings := make([][]string, len(writers))
	if len(heldClaims) > 0 {
		for index, owner := range writers {
			spellings[index] = claimSpellings(owner.claim, owner.unasked)
		}
	}
	// An owner that is blocked already writes nothing, so it keeps its first reason.
	for _, held := range heldClaims {
		block, holds := held.block, heldClaim{held.claim, held.backing}
		for index, owner := range writers {
			if !holds.meets(spellings[index]) {
				continue
			}
			switch owner.kind {
			case "generation":
				if _, blocked := blockedGeneration[owner.setIndex]; !blocked {
					blockedGeneration[owner.setIndex], state.named[block.held] = block, true
				}
			case "legacy":
				if _, blocked := state.legacyCaptures[owner.captureID]; !blocked {
					state.legacyCaptures[owner.captureID], state.named[block.held] = block, true
				}
			case "ordinary":
				if _, blocked := state.ordinaryActions[owner.actionIndex]; !blocked {
					state.ordinaryActions[owner.actionIndex], state.named[block.held] = block, true
					action := ordinary[owner.actionIndex]
					state.heldItems[action.ID] = true
					cause, remediation := block.leaves()
					state.heldItemWarnings = append(state.heldItemWarnings, CommandWarning{
						Code: block.reason.String(), Message: action.Target + " is not restored. " + cause + " " + remediation,
					})
				}
			}
		}
		if state.homeManagerBlock.reason == "" && holds.meets(homeClaims) {
			state.homeManagerBlock, state.named[block.held] = block, true
		}
	}
	// Any file can be one that a record without names holds.
	for _, held := range aside {
		if held.Unknown && state.homeManagerBlock.reason == "" {
			state.homeManagerBlock, state.named[held] = configRestoreBlock{reason: planner.ReasonRecoveryRequired, held: held}, true
		}
	}
	for index, block := range blockedGeneration {
		block.mark(&plan.Sets[index])
	}
	recomputeConfigPlanSummary(plan)
	return state
}

// homeManagerConfigRestoreClaims returns the Home Manager claims that the
// collision check compares with the other owners: file claims and desktop claims.
func homeManagerConfigRestoreClaims(others []ownedConfigRestoreClaim, options configRestoreExecutionOptions) ([]string, error) {
	files, err := homeManagerFileClaims(others, options)
	// A desktop claim is known without the built tree, so a failed read keeps it.
	return append(files, homeManagerDesktopClaims(options)...), err
}

func homeManagerFileClaims(others []ownedConfigRestoreClaim, options configRestoreExecutionOptions) ([]string, error) {
	if options.HomeManagerLeaves != nil {
		for _, other := range others {
			// A registry claim never overlaps a file leaf; every other claim kind may.
			if !isRegistryConfigRestoreClaim(other.claim) {
				return options.HomeManagerLeaves()
			}
		}
		return nil, nil
	}
	var claims []string
	for _, target := range options.HomeManagerTargets {
		claims = append(claims, homeTargetClaims(target)...)
	}
	return claims, nil
}

// homeManagerDesktopClaims maps the dconf keys that the activation sets to the
// claims of the GNOME values at those keys. Activation writes them outside the
// built files (home-files lists none), so preview and apply both take them from
// evaluation. A selected value at the same key then collides with the activation.
func homeManagerDesktopClaims(options configRestoreExecutionOptions) []string {
	if options.HomeManagerDconfKeys == nil {
		return nil
	}
	var claims []string
	for _, key := range options.HomeManagerDconfKeys() {
		// A dconf key is an absolute path whose last element names the key. The
		// claim matches by identity, so a malformed key equals no valid target's.
		// The schema only authorizes typed access and never names the owner of a key.
		slash := strings.LastIndex(key, "/")
		claims = append(claims, desktopConfigRestoreClaim(desktopsettings.Target{Path: key[:slash+1], Key: key[slash+1:]}))
	}
	return claims
}

func applyLegacyConcreteConfigRestoreCollisions(plan *planner.ConfigPlan, state configRestoreCollisionState) {
	for index := range plan.Sets {
		if block, blocked := state.legacyCaptures[plan.Sets[index].Source.CaptureID]; blocked {
			block.mark(&plan.Sets[index])
		}
	}
	recomputeConfigPlanSummary(plan)
}

// heldClaim names one target of an interrupted restore. backing marks the file that
// stores a held desktop value: writing that file changes the value, and writing another
// value in it does not.
type heldClaim struct {
	claim   string
	backing bool
}

// meets reports whether a write of one of these claims changes what is held.
func (held heldClaim) meets(writes []string) bool {
	return slices.ContainsFunc(writes, func(claim string) bool {
		return (!held.backing || strings.HasPrefix(claim, "file\x00")) && concreteConfigRestoreClaimsOverlap(held.claim, claim)
	})
}

// heldActionClaims names what an interrupted restore holds. Its file may be a link by
// now, so its claim must not ask for a writable target.
func heldActionClaims(action configrestore.Action) []heldClaim {
	if action.DesktopTarget == nil && action.RegistryValue == nil {
		return heldFileClaims(action.Target, false)
	}
	held := []heldClaim{{claim: concreteConfigRestoreClaim(action)}}
	if action.DesktopTarget != nil {
		if file, err := config.ResolveHostEnginePath(action.DesktopTarget.Backing()); err == nil {
			held = append(held, heldFileClaims(file, true)...)
		}
	}
	return held
}

func heldFileClaims(path string, backing bool) []heldClaim {
	var held []heldClaim
	for _, claim := range homeTargetClaims(path) {
		held = append(held, heldClaim{claim, backing})
	}
	names, err := placeClaims(path)
	if err != nil {
		return held // and its path as text still holds the place
	}
	for _, claim := range names {
		held = append(held, heldClaim{claim, backing})
	}
	return held
}

// unknownPlaceClaim is the claim of a target whose place Windows does not tell. Only what must never
// be written holds it: such a target can be any place.
const unknownPlaceClaim = "file\x00?"

// placeClaims names a place by the identity of its folders. Windows takes many spellings of one path,
// and the list of them is open: device forms, short names, a share of this computer itself. A Linux of
// WSL gives the files of a drive identities of its own, so its place has the names on the drive too.
func placeClaims(path string) ([]string, error) {
	if runtime.GOOS != "windows" {
		return nil, nil
	}
	names, err := safepath.IdentityNames(path)
	if err != nil {
		return []string{unknownPlaceClaim}, err
	}
	if !slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, "id:") }) && hasNoPlaceOfItsOwn(path) {
		return []string{unknownPlaceClaim}, safepath.ErrNoIdentity
	}
	for _, place := range drivePlacesInWSL(path, names) {
		onDrive, err := safepath.IdentityNames(place)
		if err != nil {
			if _, noDrive := os.Stat(place[:len(`C:\`)]); noDrive != nil {
				continue // a folder with a name of one letter, and no drive
			}
			return []string{unknownPlaceClaim}, err
		}
		names = append(names, onDrive...)
	}
	for index := range names {
		names[index] = "file\x00" + names[index]
	}
	return names, nil
}

// hasNoPlaceOfItsOwn reports a path that leads to all shares of a server, such as \\localhost, and one that
// begins with the name of a device. Where Windows gives no identity for it, nothing tells what is below it.
func hasNoPlaceOfItsOwn(path string) bool {
	path = safepath.PlainPath(path)
	return strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\\.\`) ||
		strings.HasPrefix(path, `\\`) && !strings.Contains(strings.Trim(path, `\`), `\`)
}

// drivePlacesInWSL is safepath.DrivePlacesInWSL for path as it is written and for the last of names,
// its real path, because a drive can be connected to a Linux of WSL.
func drivePlacesInWSL(path string, names []string) []string {
	places := safepath.DrivePlacesInWSL(path)
	if len(names) > 0 {
		for _, place := range safepath.DrivePlacesInWSL(names[len(names)-1]) {
			if !slices.ContainsFunc(places, func(one string) bool { return strings.EqualFold(one, place) }) {
				places = append(places, place)
			}
		}
	}
	return places
}

// claimSpellings gives a claim, and for a file also its other known spellings. To look for them
// asks the server of a network share, so an unasked place is compared by its text.
func claimSpellings(claim string, unasked bool) []string {
	if unasked {
		spellings := []string{claim, strings.ToLower(claim)}
		for _, place := range safepath.DrivePlacesInWSL(strings.TrimPrefix(claim, "file\x00")) {
			spellings = append(spellings, "file\x00"+strings.ToLower(strings.TrimSuffix(strings.ReplaceAll(place, `\`, "/"), "/")))
		}
		return spellings
	}
	if path, file := strings.CutPrefix(claim, "file\x00"); file {
		names, _ := placeClaims(path)
		return slices.Concat(homeTargetClaims(path), names, []string{claim})
	}
	return []string{claim}
}

func concreteConfigRestoreClaim(action configrestore.Action) string {
	return configRestoreClaimIn(restore.NewTargetNames(), action)
}

func configRestoreClaimIn(names *restore.TargetNames, action configrestore.Action) string {
	if action.Kind == configrestore.ActionDesktopValue && action.DesktopTarget != nil {
		return desktopConfigRestoreClaim(*action.DesktopTarget)
	}
	if action.Kind == configrestore.ActionRegistrySet && action.RegistryValue != nil {
		return "registry-value\x00" + normalizeConfigRestoreRegistryKey(action.RegistryValue.Key) + "\x00" + strings.ToLower(action.RegistryValue.ValueName)
	}
	if action.Target == "" {
		return ""
	}
	concrete, err := names.Concrete(action.Target)
	if err != nil {
		return ""
	}
	claim := filepath.ToSlash(concrete)
	return "file\x00" + strings.TrimSuffix(claim, "/")
}

// desktopConfigRestoreClaim is the one claim format for a desktop value: its
// identity and the coordinate of the file that backs it, NUL-separated.
func desktopConfigRestoreClaim(target desktopsettings.Target) string {
	return "desktop\x00" + target.Identity() + "\x00" + target.Backing()
}

func isRegistryConfigRestoreClaim(claim string) bool { return strings.HasPrefix(claim, "registry-") }

func concreteConfigRestoreClaimsOverlap(left, right string) bool {
	if strings.HasPrefix(left, "desktop\x00") || strings.HasPrefix(right, "desktop\x00") {
		return left == right || desktopClaimCoversBacking(left, right) || desktopClaimCoversBacking(right, left)
	}
	if isRegistryConfigRestoreClaim(left) || isRegistryConfigRestoreClaim(right) {
		return registryConfigRestoreClaimsOverlap(left, right)
	}
	left = strings.TrimPrefix(left, "file\x00")
	right = strings.TrimPrefix(right, "file\x00")
	return left == right || strings.HasPrefix(left, right+"/") || strings.HasPrefix(right, left+"/")
}

// desktopClaimCoversBacking applies the shared backing-file rule to concrete
// claims ("desktop", identity and backing coordinate, NUL-separated): a file
// claim that covers the backing file conflicts with the value.
//
// A Home Manager input that sets the same GNOME key through dconf.settings is a
// desktop claim of its own (homeManagerDesktopClaims). Residual: a plasma-manager
// style activation that writes a kwinrc entry is not a file leaf and has no
// claim, so it can overwrite an applied KDE value at the next activation.
func desktopClaimCoversBacking(desktop, file string) bool {
	if !strings.HasPrefix(desktop, "desktop\x00") || !strings.HasPrefix(file, "file\x00") {
		return false
	}
	_, backing, _ := strings.Cut(strings.TrimPrefix(desktop, "desktop\x00"), "\x00")
	return configtarget.ClaimsOverlap(
		configtarget.Claim{Kind: configtarget.Desktop, Canonical: desktop, Backing: backing},
		configtarget.Claim{Kind: configtarget.Filesystem, Canonical: configtarget.CanonicalFilesystem(strings.TrimPrefix(file, "file\x00"))},
	)
}

func concreteLegacyRestoreClaim(action restore.RestoreAction, options restore.RestoreOptions) (string, error) {
	return legacyRestoreClaimIn(restore.NewTargetNames(), action, options)
}

func legacyRestoreClaimIn(names *restore.TargetNames, action restore.RestoreAction, options restore.RestoreOptions) (string, error) {
	restoreType := action.Type
	if restoreType == "" {
		restoreType = "copy"
	}
	switch restoreType {
	case "registry-set":
		if err := restore.ValidateRegistryTarget(action.Key); err != nil {
			return "", err
		}
		return "registry-value\x00" + normalizeConfigRestoreRegistryKey(action.Key) + "\x00" + strings.ToLower(action.ValueName), nil
	case "registry-import":
		if err := restore.ValidateRegistryImportActionScope(action, options); err != nil {
			if !(action.Optional && os.IsNotExist(err)) {
				return "", err
			}
		}
		return "registry-key\x00" + normalizeConfigRestoreRegistryKey(action.Target), nil
	default:
		descriptor := restore.DescribeAction(action, options)
		if descriptor.Target == "" {
			return "", nil
		}
		if restoreType == "delete-glob" {
			if err := restore.ValidateDeleteGlobPattern(action.Pattern); err != nil {
				return "", err
			}
		}
		concrete := descriptor.Target
		if !descriptor.TargetUnchecked {
			var err error
			if concrete, err = names.Concrete(concrete); err != nil {
				return "", err
			}
		}
		claim := filepath.ToSlash(concrete)
		return "file\x00" + strings.TrimSuffix(claim, "/"), nil
	}
}

func normalizeConfigRestoreRegistryKey(value string) string {
	value = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "/", "\\"))
	value = strings.TrimPrefix(value, "hkey_current_user\\")
	value = strings.TrimPrefix(value, "hkcu\\")
	return strings.Trim(value, "\\")
}

func registryConfigRestoreClaimsOverlap(left, right string) bool {
	type registryClaim struct{ kind, key, value string }
	parse := func(value string) registryClaim {
		parts := strings.Split(value, "\x00")
		claim := registryClaim{kind: parts[0]}
		if len(parts) > 1 {
			claim.key = parts[1]
		}
		if len(parts) > 2 {
			claim.value = parts[2]
		}
		return claim
	}
	l, r := parse(left), parse(right)
	if l.kind == "registry-value" && r.kind == "registry-value" {
		return l.key == r.key && l.value == r.value
	}
	if l.kind == "registry-key" && r.kind == "registry-key" {
		return l.key == r.key || strings.HasPrefix(l.key, r.key+"\\") || strings.HasPrefix(r.key, l.key+"\\")
	}
	if l.kind == "registry-value" {
		l, r = r, l
	}
	return l.kind == "registry-key" && r.kind == "registry-value" &&
		(r.key == l.key || strings.HasPrefix(r.key, l.key+"\\"))
}

func configRestoreInternalError(reason string) *envelope.Error {
	return envelope.NewError(envelope.ErrInternalError, "Configuration restore failed.").
		WithDetail(map[string]string{"reason": reason}).
		WithRemediation("Review the configuration restore error and retry.")
}

func previewLegacyConfigRestorePlan(inputs configRestoreInputs, restoreEnabled bool) planner.ConfigPlan {
	plan := planner.ConfigPlan{Sets: []planner.PlanSet{}}
	lanes := append([]configRestoreLegacyLane(nil), inputs.legacyLanes...)
	sort.Slice(lanes, func(left, right int) bool { return lanes[left].captureID < lanes[right].captureID })
	for _, lane := range lanes {
		status := planner.StatusPlanned
		var reason *planner.ResolutionReason
		switch {
		case !lane.selected:
			status = planner.StatusSkipped
			reason = legacyConfigReason(cmp.Or(lane.reason, planner.ReasonRestoreFiltered))
		case !restoreEnabled:
			status = planner.StatusSkipped
			reason = legacyConfigReason(planner.ReasonRestoreNotEnabled)
		}
		set := planner.PlanSet{
			Source:          planner.SourceCapture{CaptureID: lane.captureID, ModuleID: lane.moduleID, ConfigSetID: "legacy"},
			TargetInstances: []planner.TargetInstance{},
			Resolution: planner.ConfigResolution{
				Resolution: planner.ResolutionLegacyUnverified, Reason: reason,
				MigrationPath: []string{}, ResolvedTargets: []string{}, Status: status,
			},
		}
		set.CauseDetail, set.ExecutionRemediation = lane.cause, lane.remedy
		set.Resolution = planner.ProjectConfigResolution(set)
		plan.Sets = append(plan.Sets, set)
	}
	recomputeConfigPlanSummary(&plan)
	return plan
}

func executeLegacyAndOrdinaryConfigRestores(
	inputs configRestoreInputs,
	options configRestoreExecutionOptions,
	collisions configRestoreCollisionState,
) (configRestoreLegacyProjection, []restore.RestoreResult, []restore.RestoreResult, *envelope.Error) {
	execution := configRestoreLegacyExecution{
		DryRun: options.DryRun, ResultsByCaptureID: make(map[string][]restore.RestoreResult),
		Blocked: collisions.legacyCaptures,
	}
	restoreOptions := configRestoreActionOptions(options)
	eventResults := []restore.RestoreResult{}
	for _, lane := range inputs.legacyLanes {
		if !lane.selected {
			continue
		}
		if _, blocked := collisions.legacyCaptures[lane.captureID]; blocked {
			continue
		}
		lineage := configRestoreEventLineage{
			ModuleID: lane.moduleID, CaptureID: lane.captureID, ConfigSetID: lane.configSetID,
		}
		results := []restore.RestoreResult{}
		for _, action := range convertToActions(lane.restoreEntries) {
			descriptor := restore.DescribeAction(action, restoreOptions)
			emitRestoreActionStarts(options.Emitter, []restore.RestoreAction{action}, restoreOptions, lineage)
			actionResults, err := restore.RunRestore([]restore.RestoreAction{action}, restoreOptions, nil)
			if err != nil {
				return configRestoreLegacyProjection{}, nil, nil, envelope.NewError(envelope.ErrRestoreFailed, err.Error())
			}
			linked := linkLegacyRestoreItems(lane, actionResults)
			results = append(results, linked...)
			eventResult := configRestoreEventResultForAction(descriptor, linked)
			eventResults = append(eventResults, eventResult)
			emitConfigRestoreItems(options.Emitter, []restore.RestoreResult{eventResult}, lane.moduleID, options.DryRun)
		}
		execution.ResultsByCaptureID[lane.captureID] = results
	}
	legacy, err := projectLegacyConfigRestores(inputs, true, execution)
	if err != nil {
		return configRestoreLegacyProjection{}, nil, nil, configRestoreInternalError(err.Error())
	}
	ordinary := []restore.RestoreResult{}
	if len(inputs.ordinaryRestores) > 0 {
		for actionIndex, action := range convertToActions(inputs.ordinaryRestores) {
			descriptor := restore.DescribeAction(action, restoreOptions)
			emitRestoreActionStarts(options.Emitter, []restore.RestoreAction{action}, restoreOptions, configRestoreEventLineage{})
			if block, blocked := collisions.ordinaryActions[actionIndex]; blocked {
				result := restore.RestoreResult{
					ID: descriptor.ID, Source: descriptor.Source, Target: descriptor.Target,
					Status: "failed", Error: block.text(), RestoreType: descriptor.RestoreType,
					TargetExistedBefore: descriptor.TargetExisted, Label: descriptor.Label,
				}
				if block.reason == planner.ReasonTargetCollision || block.reason == planner.ReasonLinkedAppProtected {
					result.Reason = block.reason.String() // nothing tried to write it, so it is no restore_failed
				}
				ordinary = append(ordinary, result)
				eventResults = append(eventResults, result)
				emitConfigRestoreItems(options.Emitter, []restore.RestoreResult{result}, "", options.DryRun)
				continue
			}
			results, runErr := restore.RunRestore([]restore.RestoreAction{action}, restoreOptions, nil)
			if runErr != nil {
				return configRestoreLegacyProjection{}, nil, nil, envelope.NewError(envelope.ErrRestoreFailed, runErr.Error())
			}
			ordinary = append(ordinary, results...)
			eventResult := configRestoreEventResultForAction(descriptor, results)
			eventResults = append(eventResults, eventResult)
			emitConfigRestoreItems(options.Emitter, []restore.RestoreResult{eventResult}, "", options.DryRun)
		}
	}
	return legacy, ordinary, eventResults, nil
}

func configRestoreActionOptions(options configRestoreExecutionOptions) restore.RestoreOptions {
	return restore.RestoreOptions{
		DryRun: options.DryRun, BackupDir: options.BackupDir, ManifestDir: options.ManifestDir,
		Unpacked:   bundle.IsUnpacked(options.ManifestDir),
		ExportRoot: options.ExportRoot, RunID: options.RunID, ValidationContext: options.ValidationContext,
		Recorder: options.recorder,
	}
}

type configRestoreEventLineage struct {
	ModuleID         string
	CaptureID        string
	ConfigSetID      string
	TargetInstanceID string
	SourceGeneration string
	TargetGeneration string
}

// emitRestoreActionStarts emits the in-progress transition for each action.
// options.DryRun marks a preview, whose message never claims a restore.
func emitRestoreActionStarts(
	emitter *events.Emitter,
	actions []restore.RestoreAction,
	options restore.RestoreOptions,
	lineage configRestoreEventLineage,
) {
	if emitter == nil {
		return
	}
	for _, action := range actions {
		descriptor := restore.DescribeAction(action, options)
		moduleID := lineage.ModuleID
		if moduleID == "" {
			moduleID = action.FromModule
		}
		emitter.EmitRestoreItem(events.RestoreItemProgress{
			ID: descriptor.ID, Module: moduleID, Restorer: descriptor.RestoreType,
			Source: descriptor.Source, Target: descriptor.Target, Status: events.RestoreItemRestoring,
			TargetExisted: descriptor.TargetExisted, Message: events.RestoreItemMessage(events.RestoreItemRestoring, options.DryRun),
			Label: descriptor.Label, CaptureID: lineage.CaptureID, ConfigSetID: lineage.ConfigSetID,
			TargetInstanceID: lineage.TargetInstanceID, SourceGeneration: lineage.SourceGeneration,
			TargetGeneration: lineage.TargetGeneration,
		})
	}
}

func emitGenerationConfigRestoreStarts(
	emitter *events.Emitter,
	set planner.PlanSet,
	materialized *configrestore.MaterializedSet,
	prepared *configrestore.PreparedSet,
	preview bool,
) {
	if emitter == nil || materialized == nil {
		return
	}
	preparedActions := prepared.Actions()
	for index, action := range materialized.Actions {
		targetExisted := false
		if index < len(preparedActions) {
			targetExisted = preparedActions[index].Prior().Kind != configrestore.StateAbsent
		} else if action.Target != "" {
			_, err := os.Stat(action.Target)
			targetExisted = err == nil
		}
		emitter.EmitRestoreItem(events.RestoreItemProgress{
			ID:     fmt.Sprintf("config:%s:%06d", set.Source.CaptureID, index),
			Module: set.Source.ModuleID, Restorer: action.Strategy,
			Source: cmp.Or(action.SourceInSetup, action.Source), Target: action.Target, Status: events.RestoreItemRestoring,
			TargetExisted: targetExisted, Message: events.RestoreItemMessage(events.RestoreItemRestoring, preview),
			Label: action.Label, CaptureID: set.Source.CaptureID, ConfigSetID: set.Source.ConfigSetID,
			TargetInstanceID: set.Resolution.TargetInstanceID,
			SourceGeneration: set.Source.Generation, TargetGeneration: set.Resolution.TargetGeneration,
		})
	}
}

// emitConfigRestoreItems emits the terminal transition for each result. preview
// is the run's dry-run flag: a preview item's message says what would happen.
func emitConfigRestoreItems(emitter *events.Emitter, results []restore.RestoreResult, moduleID string, preview bool) {
	if emitter == nil {
		return
	}
	for _, result := range results {
		restorer := result.RestoreType
		if restorer == "" {
			restorer = "copy"
		}
		status := events.RestoreItemRestored
		var reason *string
		if result.Reason != "" {
			value := result.Reason
			reason = &value
		}
		switch result.Status {
		case "skipped_up_to_date":
			status = events.RestoreItemSkippedUpToDate
			value := planner.ReasonAlreadyUpToDate.String()
			reason = &value
		case "skipped_missing_source":
			status = events.RestoreItemSkippedMissingSource
			value := "source_missing"
			reason = &value
		case "failed":
			status = events.RestoreItemFailed
			if reason == nil {
				value := "restore_failed"
				reason = &value
			}
		}
		message := events.RestoreItemMessage(status, preview)
		if status == events.RestoreItemFailed {
			message = result.Error
		}
		var backupPath *string
		if result.BackupPath != "" {
			value := result.BackupPath
			backupPath = &value
		}
		emitter.EmitRestoreItem(events.RestoreItemProgress{
			ID: result.ID, Module: moduleID, Restorer: restorer,
			Source: result.Source, Target: result.Target, Status: status, Reason: reason,
			BackupPath: backupPath, TargetExisted: result.TargetExistedBefore, Message: message,
			Label: result.Label, CaptureID: result.CaptureID, ConfigSetID: result.ConfigSetID,
			TargetInstanceID: result.TargetInstanceID, SourceGeneration: result.SourceGeneration,
			TargetGeneration: result.TargetGeneration,
		})
	}
}

func configRestoreEventResultForAction(
	descriptor restore.ActionDescriptor,
	results []restore.RestoreResult,
) restore.RestoreResult {
	eventResult := restore.RestoreResult{
		ID: descriptor.ID, Source: descriptor.Source, Target: descriptor.Target,
		RestoreType: descriptor.RestoreType, TargetExistedBefore: descriptor.TargetExisted, Label: descriptor.Label,
		Status: "failed", Error: "restore action produced no result",
	}
	for index, result := range results {
		if index == 0 {
			eventResult.CaptureID = result.CaptureID
			eventResult.ConfigSetID = result.ConfigSetID
			eventResult.TargetInstanceID = result.TargetInstanceID
			eventResult.SourceGeneration = result.SourceGeneration
			eventResult.TargetGeneration = result.TargetGeneration
			eventResult.Status = result.Status
			eventResult.Error = result.Error
			eventResult.Reason = result.Reason
			eventResult.BackupPath = result.BackupPath
			eventResult.BackupCreated = result.BackupCreated
		}
		eventResult.TargetExistedBefore = eventResult.TargetExistedBefore || result.TargetExistedBefore
		eventResult.BackupCreated = eventResult.BackupCreated || result.BackupCreated
		if restoreEventStatusRank(result.Status) > restoreEventStatusRank(eventResult.Status) {
			eventResult.Status = result.Status
			eventResult.Error = result.Error
			eventResult.Reason = result.Reason
		}
		if eventResult.BackupPath != result.BackupPath {
			eventResult.BackupPath = ""
		}
	}
	return eventResult
}

func restoreEventStatusRank(status string) int {
	switch status {
	case "failed":
		return 4
	case "restored":
		return 3
	case "skipped_missing_source":
		return 2
	case "skipped_up_to_date":
		return 1
	default:
		return 0
	}
}

func selectedLegacyConfigRestoreExists(inputs configRestoreInputs) bool {
	for _, lane := range inputs.legacyLanes {
		if lane.selected {
			return true
		}
	}
	return false
}

func overlayLegacyRecoveryRequired(plan planner.ConfigPlan, inputs configRestoreInputs) planner.ConfigPlan {
	selected := make(map[string]bool, len(inputs.legacyLanes))
	for _, lane := range inputs.legacyLanes {
		selected[lane.captureID] = lane.selected
	}
	for index := range plan.Sets {
		if selected[plan.Sets[index].Source.CaptureID] {
			if plan.Sets[index].Resolution.Status == planner.StatusPlanned {
				markConfigRestoreRecoveryRequired(&plan.Sets[index])
			}
		}
	}
	recomputeConfigPlanSummary(&plan)
	return plan
}

func mergeConfigRestorePlans(left, right planner.ConfigPlan) planner.ConfigPlan {
	merged := planner.ConfigPlan{Sets: append(planner.CloneConfigPlan(left).Sets, planner.CloneConfigPlan(right).Sets...)}
	sort.Slice(merged.Sets, func(left, right int) bool {
		return merged.Sets[left].Source.CaptureID < merged.Sets[right].Source.CaptureID
	})
	recomputeConfigPlanSummary(&merged)
	return merged
}
