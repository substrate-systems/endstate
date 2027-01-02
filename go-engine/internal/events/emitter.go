// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package events

import (
	"io"
	"os"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// Emitter writes NDJSON events to an io.Writer (default: os.Stderr).
// When enabled is false all Emit* methods are no-ops, so callers never need
// an extra guard.
type Emitter struct {
	runID         string
	enabled       bool
	writer        io.Writer
	closed        bool // a write failed
	waits         bool // the last event says that the run waits
	emittedPhases map[string]bool
	// itemNotes appends a note to the message of every item event with that
	// ID, so a fact decided before the lanes run (such as a lossy cross-OS
	// mapping) reaches each lane's events without every lane carrying it.
	itemNotes map[string]string
	// phaseSkips counts items skipped before the lanes ran (such as apps the
	// catalogue cannot place on this OS), added to that phase's summary event
	// so its totals match the item events emitted in it.
	phaseSkips   map[string]int
	phasePresent map[string]int
	mu           sync.Mutex // parallel uploads share one emitter
}

// SetItemNotes sets the notes appended to item event messages, keyed by the
// item event ID. It replaces any notes set before.
func (e *Emitter) SetItemNotes(notes map[string]string) {
	e.itemNotes = notes
}

// AddPhaseSkips adds n skipped items to every later summary event of phase.
func (e *Emitter) AddPhaseSkips(phase string, n int) {
	if n <= 0 {
		return
	}
	if e.phaseSkips == nil {
		e.phaseSkips = map[string]int{}
	}
	e.phaseSkips[phase] += n
}

// AddPhasePresent adds n items that are here already to every later summary event of phase.
func (e *Emitter) AddPhasePresent(phase string, n int) {
	if n <= 0 {
		return
	}
	if e.phasePresent == nil {
		e.phasePresent = map[string]int{}
	}
	e.phasePresent[phase] += n
}

var (
	defaultWriterSessionMu sync.Mutex
	defaultWriterMu        sync.RWMutex
	defaultWriter          io.Writer
)

// ActivateDefaultWriter routes emitters created by NewEmitter to w until the
// returned restore function is called. Explicit NewEmitterWithWriter callers
// are unaffected. Activations are serialized so concurrent CLI sessions cannot
// restore another session's writer.
func ActivateDefaultWriter(w io.Writer) func() {
	defaultWriterSessionMu.Lock()
	defaultWriterMu.Lock()
	previous := defaultWriter
	defaultWriter = w
	defaultWriterMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			defaultWriterMu.Lock()
			defaultWriter = previous
			defaultWriterMu.Unlock()
			defaultWriterSessionMu.Unlock()
		})
	}
}

func currentDefaultWriter() io.Writer {
	defaultWriterMu.RLock()
	w := defaultWriter
	defaultWriterMu.RUnlock()
	if w == nil {
		return os.Stderr
	}
	return w
}

// NewEmitter creates an Emitter that writes to the active default writer,
// which is os.Stderr outside a scoped ActivateDefaultWriter session.
func NewEmitter(runID string, enabled bool) *Emitter {
	return &Emitter{runID: runID, enabled: enabled, writer: currentDefaultWriter()}
}

// NewEmitterWithWriter creates an Emitter that writes to w. Intended for
// tests where capturing output via bytes.Buffer is required.
func NewEmitterWithWriter(runID string, enabled bool, w io.Writer) *Emitter {
	return &Emitter{runID: runID, enabled: enabled, writer: w}
}

// now returns the current UTC instant formatted as RFC3339Nano, matching the
// millisecond precision used by the PowerShell engine.
func now() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// emit marshals v to compact JSON and writes it as a single line followed by
// a newline, as required by the NDJSON format. Marshalling errors are silently
// discarded to avoid disrupting the caller on an informational write path.
func (e *Emitter) emit(v interface{}) {
	b, err := jsontext.Marshal(v)
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, err := e.writer.Write(append(b, '\n')); err != nil {
		e.closed = true
	}
	if _, early := v.(InstalledAppEvent); !early { // it comes also while the run waits
		_, e.waits = v.(WaitingEvent)
	}
}

// base constructs a BaseEvent with the emitter's runID and a fresh timestamp.
func (e *Emitter) base(eventType string) BaseEvent {
	return BaseEvent{
		Version:   1,
		RunID:     e.runID,
		Timestamp: now(),
		Event:     eventType,
	}
}

// EmitPhase emits a phase event. Valid phase values are:
// "plan" | "apply" | "verify" | "capture" | "restore" | "additions" | "updates" | "install-updates"
func (e *Emitter) EmitPhase(phase string) {
	if !e.enabled {
		return
	}
	if e.emittedPhases == nil {
		e.emittedPhases = make(map[string]bool)
	}
	if e.emittedPhases[phase] {
		return
	}
	e.emittedPhases[phase] = true
	e.emit(PhaseEvent{
		BaseEvent: e.base("phase"),
		Phase:     phase,
	})
}

// StillRead emits phase and says whether somebody reads the events. A run asks this before its first
// change. Only a write shows that the reader went away while the run waited, so directly after a wait
// the phase event comes again.
func (e *Emitter) StillRead(phase string) bool {
	e.mu.Lock()
	if e.waits {
		delete(e.emittedPhases, phase)
	}
	e.mu.Unlock()
	e.EmitPhase(phase)
	return !e.Closed()
}

// Waits says that the run waits, or waited and sent nothing since.
func (e *Emitter) Waits() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.waits
}

// EmitProgress emits an additive schema-v1 stage marker. Stage values are
// phase-specific; capture currently uses inventory, settings, and packaging.
func (e *Emitter) EmitProgress(phase, stage string) {
	if !e.enabled {
		return
	}
	e.emit(ProgressEvent{
		BaseEvent: e.base("progress"),
		Phase:     phase,
		Stage:     stage,
	})
}

// EmitInstalledApp shows a program before the package managers have answered.
func (e *Emitter) EmitInstalledApp(app InstalledApp) {
	if e.enabled {
		e.emit(InstalledAppEvent{BaseEvent: e.base("installed-app"), InstalledApp: app})
	}
}

// EmitUpdates gives what package managers just answered, and names those that still work.
func (e *Emitter) EmitUpdates(sources, updates, notChecked any, remaining []string) {
	if e.enabled {
		e.emit(UpdatesEvent{BaseEvent: e.base("updates"), Sources: sources, Updates: updates, NotChecked: notChecked, Remaining: remaining})
	}
}

// Enabled says whether somebody asked for the events of this run.
func (e *Emitter) Enabled() bool { return e.enabled }

// EmitWaiting says that the run now waits until another run frees what.
func (e *Emitter) EmitWaiting(what string) {
	if !e.enabled {
		return
	}
	e.emit(WaitingEvent{BaseEvent: e.base("waiting"), For: what})
}

// EmitWaitingFor names the apps that the run waits for. ask is 0 and since is empty when they say nothing.
func (e *Emitter) EmitWaitingFor(what string, ask int, since string, items ...WaitingItem) {
	if !e.enabled {
		return
	}
	e.emit(WaitingEvent{BaseEvent: e.base("waiting"), For: what, Ask: ask, Since: since, Items: items})
}

// Closed says that nobody reads the events any more: the last one could not be written.
func (e *Emitter) Closed() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}

// EmitFilesProgress emits how far a files command is. counted says that the totals are known.
func (e *Emitter) EmitFilesProgress(phase string, filesDone, bytesDone, filesTotal, bytesTotal int64, counted bool) {
	if !e.enabled {
		return
	}
	event := FilesProgressEvent{BaseEvent: e.base("files-progress"), Phase: phase, FilesDone: filesDone, BytesDone: bytesDone}
	if counted {
		event.FilesTotal, event.BytesTotal = &filesTotal, &bytesTotal
	}
	e.emit(event)
}

// EmitItem emits an item progress event. reason and message may be empty
// strings; reason is always serialised (including as "") to satisfy the
// contract requirement that the field is present (set to null in PS engine
// when no reason is available — here we use empty string). name is the
// optional human-readable display name; when empty it is omitted from JSON.
func (e *Emitter) EmitItem(id, driver, status, reason, message, name string) {
	e.emitItem(id, driver, "", status, reason, message, name, false, false, false)
}

// EmitPackage is EmitItem for a package that its reference identifies. The event
// names a source that is not the standard collection of the driver.
func (e *Emitter) EmitPackage(ref, driver, status, reason, message, name string) {
	e.EmitItemWithReboot(ref, driver, status, reason, message, name, false)
}

// EmitItemWithReboot is EmitPackage that carries the successful package-manager
// reboot fact when one was reported. False is omitted from the wire shape for
// backwards compatibility.
func (e *Emitter) EmitItemWithReboot(ref, driver, status, reason, message, name string, rebootRequired bool) {
	e.EmitUpdate(ref, driver, status, reason, message, name, rebootRequired, false, false)
}

// EmitUpdate is EmitItemWithReboot for the result of an update. newVersionPresent says that the new version is
// there although the status is another one than updated.
func (e *Emitter) EmitUpdate(ref, driver, status, reason, message, name string, rebootRequired, newVersionPresent, checkApp bool) {
	e.emitItem(ref, driver, packagesource.Other(driver, ref), status, reason, message, name, rebootRequired, newVersionPresent, checkApp)
}

func (e *Emitter) emitItem(id, driver, otherSource, status, reason, message, name string, rebootRequired, newVersionPresent, checkApp bool) {
	if !e.enabled {
		return
	}
	if note := e.itemNotes[id]; note != "" {
		if message == "" {
			message = note
		} else {
			message += " (" + note + ")"
		}
	}
	e.emit(ItemEvent{
		BaseEvent:      e.base("item"),
		ID:             id,
		Driver:         driver,
		OtherSource:    otherSource,
		Name:           name,
		Status:         status,
		Reason:         reason,
		Message:        message,
		RebootRequired: rebootRequired,

		NewVersionPresent: newVersionPresent,
		CheckApp:          checkApp,
	})
}

// EmitDiscoverySources preserves the authoritative normalized source order,
// including failed and unavailable sources, without projecting private plans.
func (e *Emitter) EmitDiscoverySources(sources []discovery.SourceStatus) {
	if !e.enabled {
		return
	}
	for _, source := range sources {
		e.emit(DiscoverySourceEvent{BaseEvent: e.base("discovery-source"), Source: source})
	}
}

// EmitDiscoveryItems projects reconciled public rows, independently of capture
// selection. The event contract fixes the row kinds and array ordering.
func (e *Emitter) EmitDiscoveryItems(result discovery.Result) {
	if !e.enabled {
		return
	}
	for _, row := range result.Resolved {
		e.emit(DiscoveryItemEvent{BaseEvent: e.base("discovery-item"), Kind: "resolved", Resolved: &row})
	}
	for _, row := range result.Settings {
		e.emit(DiscoveryItemEvent{BaseEvent: e.base("discovery-item"), Kind: "settings", Settings: &row})
	}
	for _, row := range result.Unresolved {
		e.emit(DiscoveryItemEvent{BaseEvent: e.base("discovery-item"), Kind: "unresolved", Unresolved: &row})
	}
}

// EmitSummary emits a summary event at the end of a phase.
func (e *Emitter) EmitSummary(phase string, total, success, skipped, failed int) {
	if !e.enabled {
		return
	}
	total += e.phaseSkips[phase] + e.phasePresent[phase]
	skipped += e.phaseSkips[phase]
	success += e.phasePresent[phase]
	e.emit(SummaryEvent{
		BaseEvent: e.base("summary"),
		Phase:     phase,
		Total:     total,
		Success:   success,
		Skipped:   skipped,
		Failed:    failed,
	})
}

// EmitPlanSummary emits the plan phase's summary. A summary has no slot for an
// item that waits to be installed, and such an item has not failed, so a planned
// install counts as success beside the packages already present; failed counts
// only the items the plan could not determine.
func (e *Emitter) EmitPlanSummary(total, present, toInstall, skipped, failed int) {
	e.EmitSummary("plan", total, present+toInstall, skipped, failed)
}

// EmitError emits an error event. scope must be "item" or "engine". id is
// optional and is omitted from the JSON output when empty.
func (e *Emitter) EmitError(scope, message, id string) {
	if !e.enabled {
		return
	}
	e.emit(ErrorEvent{
		BaseEvent: e.base("error"),
		Scope:     scope,
		Message:   message,
		ID:        id,
	})
}

// EmitArtifact emits an artifact event. phase is always "capture" per the
// contract; kind is always "manifest".
func (e *Emitter) EmitArtifact(phase, kind, path string) {
	if !e.enabled {
		return
	}
	e.emit(ArtifactEvent{
		BaseEvent: e.base("artifact"),
		Phase:     phase,
		Kind:      kind,
		Path:      path,
	})
}

// EmitConfigResolution projects the planner-owned result at the event boundary
// so presentation and portable target scrubbing cannot drift from envelopes.
func (e *Emitter) EmitConfigResolution(set planner.PlanSet) {
	if !e.enabled {
		return
	}
	resolution := planner.ProjectConfigResolution(set)
	targetCandidates := append([]planner.TargetInstance{}, resolution.TargetCandidates...)
	for index := range targetCandidates {
		targetCandidates[index].Root = ""
	}
	e.emit(ConfigResolutionEvent{
		BaseEvent:                   e.base("config-resolution"),
		CaptureID:                   resolution.CaptureID,
		ModuleID:                    resolution.ModuleID,
		ConfigSetID:                 resolution.ConfigSetID,
		SourceInstance:              resolution.SourceInstance,
		SourceInstanceID:            resolution.SourceInstanceID,
		TargetInstanceID:            resolution.TargetInstanceID,
		TargetCandidates:            targetCandidates,
		SourcePlatform:              resolution.SourcePlatform,
		MappingID:                   resolution.MappingID,
		TargetConfigSetID:           resolution.TargetConfigSetID,
		TargetPlatform:              resolution.TargetPlatform,
		SourceGeneration:            resolution.SourceGeneration,
		SourceGenerationFingerprint: resolution.SourceGenerationFingerprint,
		TargetGeneration:            resolution.TargetGeneration,
		Resolution:                  resolution.Resolution,
		Reason:                      resolution.Reason,
		MigrationPath:               append([]string{}, resolution.MigrationPath...),
		CaptureModuleRevision:       resolution.CaptureModuleRevision,
		RestoreModuleRevision:       resolution.RestoreModuleRevision,
		Label:                       resolution.Label,
		Message:                     resolution.Message,
		Remediation:                 resolution.Remediation,
		VersionFacts:                resolution.VersionFacts,
	})
}

// ConfigMigrationProgress contains one engine-owned config migration progress
// transition. Reason and Remediation are nil when the wire value is null.
type ConfigMigrationProgress struct {
	CaptureID      string
	ConfigSetID    string
	Stage          ConfigMigrationStage
	FromGeneration string
	ToGeneration   string
	Status         ConfigProgressStatus
	Reason         *string
	Message        string
	Remediation    *string
}

// EmitConfigMigration emits a config-migration event. Invalid enum values are
// refused rather than leaking an open-ended wire vocabulary.
func (e *Emitter) EmitConfigMigration(progress ConfigMigrationProgress) {
	if !e.enabled || !validConfigMigrationStage(progress.Stage) || !validConfigProgressStatus(progress.Status) {
		return
	}
	e.emit(ConfigMigrationEvent{
		BaseEvent:      e.base("config-migration"),
		CaptureID:      progress.CaptureID,
		ConfigSetID:    progress.ConfigSetID,
		Stage:          progress.Stage,
		FromGeneration: progress.FromGeneration,
		ToGeneration:   progress.ToGeneration,
		Status:         progress.Status,
		Reason:         progress.Reason,
		Message:        progress.Message,
		Remediation:    progress.Remediation,
	})
}

// RestoreItemProgress contains one concrete restore action transition.
type RestoreItemProgress struct {
	ID               string
	Module           string
	Restorer         string
	Source           string
	Target           string
	Status           RestoreItemStatus
	Reason           *string
	BackupPath       *string
	TargetExisted    bool
	Message          string
	Label            string
	CaptureID        string
	ConfigSetID      string
	TargetInstanceID string
	SourceGeneration string
	TargetGeneration string
}

// EmitRestoreItem emits a restore-item event and refuses unknown status values.
func (e *Emitter) EmitRestoreItem(progress RestoreItemProgress) {
	if !e.enabled || !validRestoreItemStatus(progress.Status) {
		return
	}
	e.emit(RestoreItemEvent{
		BaseEvent:        e.base("restore-item"),
		ID:               progress.ID,
		Module:           progress.Module,
		Restorer:         progress.Restorer,
		Source:           progress.Source,
		Target:           progress.Target,
		Status:           progress.Status,
		Reason:           progress.Reason,
		BackupPath:       progress.BackupPath,
		TargetExisted:    progress.TargetExisted,
		Message:          progress.Message,
		Label:            progress.Label,
		CaptureID:        progress.CaptureID,
		ConfigSetID:      progress.ConfigSetID,
		TargetInstanceID: progress.TargetInstanceID,
		SourceGeneration: progress.SourceGeneration,
		TargetGeneration: progress.TargetGeneration,
	})
}

func validConfigMigrationStage(stage ConfigMigrationStage) bool {
	switch stage {
	case ConfigMigrationStaging, ConfigMigrationEdge, ConfigMigrationValidation,
		ConfigMigrationCommit, ConfigMigrationRollback:
		return true
	default:
		return false
	}
}

func validConfigProgressStatus(status ConfigProgressStatus) bool {
	switch status {
	case ConfigProgressStarted, ConfigProgressCompleted, ConfigProgressFailed:
		return true
	default:
		return false
	}
}

func validRestoreItemStatus(status RestoreItemStatus) bool {
	switch status {
	case RestoreItemRestoring, RestoreItemRestored, RestoreItemSkippedUpToDate,
		RestoreItemSkippedMissingSource, RestoreItemFailed:
		return true
	default:
		return false
	}
}

// EmitConsent emits a consent-request event for one or more absent backends the
// run needs to bootstrap. message is the plain-language, product-neutral ask;
// details are the exact installer commands (the inspectable "what will run").
// One event covers the combined backend set so the GUI renders a single dialog.
func (e *Emitter) EmitConsent(backends []string, message string, details []string) {
	if !e.enabled {
		return
	}
	e.emit(ConsentEvent{
		BaseEvent: e.base("consent"),
		Backends:  backends,
		Message:   message,
		Details:   details,
	})
}

// BackupChunkProgress carries the per-chunk fields emitted as a
// `backup-chunk` event. Pass into EmitBackupChunk so future fields can be
// added without breaking call sites.
type BackupChunkProgress struct {
	ChunkIndex    int
	TotalChunks   int
	EncryptedSize int
	Status        string // "uploading"|"uploaded"|"downloading"|"verified"|"decrypted"|"retrying"|"failed"
	Message       string
	// Retry-specific. Both set only when Status == "retrying".
	Attempt     int
	MaxAttempts int
}

// EmitBackupChunk emits a hosted-backup per-chunk progress event. Used by
// the upload and download pipelines so the GUI can render chunk-by-chunk
// progress (and, for the upload path, retry attempts).
func (e *Emitter) EmitBackupChunk(p BackupChunkProgress) {
	if !e.enabled {
		return
	}
	// Current/Total are convenience fields for GUI rendering. The manifest
	// (chunkIndex == -1) reports current 0 — the GUI treats <=0 as "manifest"
	// and shows a separate label.
	current := 0
	if p.ChunkIndex >= 0 {
		current = p.ChunkIndex + 1
	}
	e.emit(BackupChunkEvent{
		BaseEvent:     e.base("backup-chunk"),
		ChunkIndex:    p.ChunkIndex,
		TotalChunks:   p.TotalChunks,
		EncryptedSize: p.EncryptedSize,
		Status:        p.Status,
		Message:       p.Message,
		Attempt:       p.Attempt,
		MaxAttempts:   p.MaxAttempts,
		Current:       current,
		Total:         p.TotalChunks,
	})
}
