// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"

	"github.com/Artexis10/endstate/go-engine/internal/backup/upload"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// scheduleRegistrarFn supplies the native registration boundary.
var scheduleRegistrarFn = schedule.NewRegistrar

var (
	scheduleVerifyFn         = RunVerify
	scheduleCaptureFn        = RunCapture
	scheduleBackupFn         = RunBackup
	scheduleRunSupportedFn   = schedule.ManualSupported
	scheduleExecutableFn     = os.Executable
	scheduleWriteLastRunFn   = schedule.WriteLastRun
	scheduleRemoveLastRunFn  = os.Remove
	scheduleWriteConfigFn    = schedule.WriteConfig
	scheduleDisableLockFn    = (*flock.Flock).Lock
	scheduleRemoveArtifactFn = os.Remove
	scheduleRenameArtifactFn = os.Rename
)

// ---------------------------------------------------------------------------
// ScheduleFlags — shared flag bag for all schedule subcommands
// ---------------------------------------------------------------------------

// ScheduleFlags holds the parsed CLI flags for the schedule command family.
type ScheduleFlags struct {
	// Subcommand is one of: set, enable, disable, status, run.
	Subcommand string
	// SaveChanges is on or off (set).
	SaveChanges string
	// Manifest is the path to the manifest file (enable, run).
	Manifest string
	// Interval is "daily" or "weekly" (enable).
	Interval string
	// Time is the time-of-day in HH:MM format (enable).
	Time string
	// AutoPush enables capture+push after verify (enable, propagated to run).
	AutoPush bool
	// BackupID pins scheduled Cloud delivery to an existing backup.
	BackupID string
	// ArtifactSHA256 identifies one pending upload for explicit discard.
	ArtifactSHA256 string
	// Confirm gates destructive queue-state changes.
	Confirm bool
	// IfDue ends the run at once when one came after the last planned time (run).
	IfDue bool
	// Root overrides the engine root (run; baked by enable into the task command line).
	Root string
	// JSON controls --json output (all subcommands).
	JSON bool
}

// ---------------------------------------------------------------------------
// Response types
// ---------------------------------------------------------------------------

// ScheduleEnableData is the data payload for `schedule enable --json`.
type ScheduleEnableData struct {
	Enabled  bool   `json:"enabled"`
	Manifest string `json:"manifest"`
	Interval string `json:"interval"`
	Time     string `json:"time"`
	AutoPush bool   `json:"autoPush"`
	BackupID string `json:"backupId,omitempty"`
	TaskName string `json:"taskName"`
	Root     string `json:"root"`
}

// ScheduleDisableData is the data payload for `schedule disable --json`.
type ScheduleDisableData struct {
	Enabled  bool   `json:"enabled"`
	TaskName string `json:"taskName"`
}

type ScheduleDiscardUploadData struct {
	Discarded      bool   `json:"discarded"`
	ArtifactSHA256 string `json:"artifactSha256"`
}

// ScheduleStatusData is the data payload for `schedule status --json`.
// It composes config.json + last-run.json and is the sole client-facing
// drift-truth source (CLI is source of truth invariant).
type ScheduleStatusData struct {
	Registration  schedule.Observation   `json:"registration"`
	LastRunError  *schedule.LastRunError `json:"lastRunError,omitempty"`
	Enabled       bool                   `json:"enabled"`
	Manifest      string                 `json:"manifest,omitempty"`
	Interval      string                 `json:"interval,omitempty"`
	Time          string                 `json:"time,omitempty"`
	AutoPush      bool                   `json:"autoPush"`
	BackupID      string                 `json:"backupId,omitempty"`
	TaskName      string                 `json:"taskName,omitempty"`
	PendingUpload SchedulePendingUpload  `json:"pendingUpload"`
	LastRun       *schedule.LastRun      `json:"lastRun,omitempty"`
	SaveChanges   *bool                  `json:"saveChanges,omitempty"` // absent until somebody has chosen
	Daily         DailyRunState          `json:"daily"`
}

// SchedulePendingUpload exposes cloud-push truth without disclosing the
// local artifact path. GUI consumers can distinguish a fresh local baseline
// awaiting cloud delivery from a healthy fully-uploaded run.
type SchedulePendingUpload struct {
	Pending     bool   `json:"pending"`
	ArtifactSHA string `json:"artifactSha256,omitempty"`
	Count       int    `json:"count"`
	LastOutcome string `json:"lastOutcome,omitempty"`
}

// ScheduleRunData is the data payload for `schedule run --json`.
// It re-serialises the last-run document into the envelope for manual/debug
// invocations; the task itself writes last-run.json and exits 0.
type ScheduleRunData struct {
	RunID        string                  `json:"runId"`
	TimestampUTC string                  `json:"timestampUtc"`
	Verify       *schedule.LastRunVerify `json:"verify,omitempty"`
	AutoBackup   *schedule.LastRunBackup `json:"autoBackup,omitempty"`
	Save         *schedule.LastRunSave   `json:"save,omitempty"`
	Error        *schedule.LastRunError  `json:"error,omitempty"`
	// NotDue says that the run ended at once, because one came after the last planned time. It has no ID then.
	NotDue bool `json:"notDue,omitempty"`
}

// ---------------------------------------------------------------------------
// RunSchedule — top-level dispatcher
// ---------------------------------------------------------------------------

// RunSchedule is the top-level handler for the `schedule` command family.
func RunSchedule(flags ScheduleFlags) (interface{}, *envelope.Error) {
	switch flags.Subcommand {
	case "set":
		return runScheduleSet(flags)
	case "enable":
		return runScheduleEnable(flags)
	case "disable":
		return runScheduleDisable(flags)
	case "status":
		return runScheduleStatus(flags)
	case "run":
		return runScheduleRun(flags)
	case "discard-upload":
		return runScheduleDiscardUpload(flags)
	default:
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			fmt.Sprintf("unknown schedule subcommand %q; use set|enable|disable|status|run|discard-upload", flags.Subcommand),
		)
	}
}

// ---------------------------------------------------------------------------
// schedule enable
// ---------------------------------------------------------------------------

// scheduleRegistrationLimit bounds the wait for another registration, and then
// the work with the native scheduler.
var scheduleRegistrationLimit = 30 * time.Second

func runScheduleEnable(flags ScheduleFlags) (interface{}, *envelope.Error) {
	if !scheduleRunSupportedFn() {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Schedule registration is unsupported on this platform.")
	}
	// The registered command bakes this path, so reject an unusable one before
	// any lock, state or scheduler change.
	exePath, exeErr := scheduleExecutableFn()
	if exeErr != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			"Could not resolve current executable path: "+exeErr.Error(),
		)
	}
	if refusal := scheduleEphemeralExecutableError(exePath); refusal != nil {
		return nil, refusal
	}
	reg := scheduleRegistrarFn()
	lockCtx, cancelLock := context.WithTimeout(context.Background(), scheduleRegistrationLimit)
	defer cancelLock()

	unlock, lockErr := reg.LockRegistration(lockCtx)
	if lockErr != nil {
		return nil, scheduleRegistrationFailure(lockErr)
	}
	defer unlock()

	if flags.Manifest == "" {
		return nil, envelope.NewError(
			envelope.ErrManifestNotFound,
			"--manifest is required for schedule enable.",
		)
	}
	manifestPath, pathErr := canonicalSchedulePath(flags.Manifest)
	if pathErr != nil {
		return nil, envelope.NewError(envelope.ErrManifestNotFound, "Invalid schedule manifest path: "+pathErr.Error())
	}
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		return nil, envelope.NewError(
			envelope.ErrManifestNotFound,
			"The specified manifest file does not exist.",
		).WithDetail(map[string]string{"path": manifestPath})
	}

	interval := flags.Interval
	if interval == "" {
		interval = "daily"
	}
	timeOfDay := flags.Time
	if timeOfDay == "" {
		timeOfDay = "09:00"
	}

	// Resolve the root: explicit --root flag > ENDSTATE_ROOT > exe-walk
	// (mirrors config.ResolveRepoRoot but accepts an explicit override).
	root, rootErr := scheduleRootWithError(flags.Root)
	if rootErr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Invalid schedule root: "+rootErr.Error())
	}
	stateDir := scheduleStateDir(flags.Root)
	if err := os.MkdirAll(filepath.Join(stateDir, "schedule"), 0o755); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Create schedule state directory: "+err.Error())
	}
	lock := flock.New(filepath.Join(stateDir, "schedule", "run.lock"))
	if err := lock.Lock(); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to acquire schedule state lock: "+err.Error())
	}
	defer func() { _ = lock.Unlock() }()
	// A run holds run.lock during its upload, so the limit starts after the wait.
	ctx, cancel := context.WithTimeout(context.Background(), scheduleRegistrationLimit)
	defer cancel()
	// Validate and normalise existing state before mutating Task Scheduler. A
	// corrupt config is a local safety failure, not a reason to create work that
	// cannot be described or safely resumed.
	previous, previousErr := schedule.ReadConfig(schedule.ConfigPath(stateDir))
	if previousErr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to read existing schedule config: "+previousErr.Error())
	}
	if rootErr := scheduleRegistrationRootError(root, previous); rootErr != nil {
		return nil, rootErr
	}
	previous.NormalizePendingUploads()
	if availability := reg.Availability(ctx, previous); !availability.Supported {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Schedule registration is unavailable.").WithDetail(availability)
	}

	// Bake the root and the user state root into the registered task command line
	// so scheduled runs and GUI-spawned runs share one state directory. Native
	// schedulers cannot be trusted to carry env vars, and Task Scheduler cannot set them.
	stateRoot, stateRootErr := scheduleStateRootToBake(flags.Root)
	if stateRootErr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Invalid schedule state root: "+stateRootErr.Error())
	}

	cfg := &schedule.Config{
		SchemaVersion: "1.0",
		Enabled:       false,
		Manifest:      manifestPath,
		Interval:      interval,
		Time:          timeOfDay,
		AutoPush:      flags.AutoPush,
		BackupID:      flags.BackupID,
		TaskName:      schedule.TaskName,
		Root:          root,
		StateRoot:     stateRoot,
		RegisteredAt:  schedule.NowUTC(),
	}
	if previous != nil {
		cfg.Registration = previous.Registration
		cfg.ReplacePendingUploads(previous.PendingUploads)
		if cfg.BackupID == "" {
			cfg.BackupID = previous.BackupID
		}
		cfg.FallbackManifest = previous.FallbackManifest
		cfg.FallbackManifests = previous.FallbackManifests
	}
	if cfg.Registration == nil {
		cfg.Registration = registrationOfTheSwitch(stateDir)
	}
	cfgPath := schedule.ConfigPath(stateDir)
	_, priorFileErr := os.Stat(cfgPath)
	hadPriorFile := priorFileErr == nil
	if priorFileErr != nil && !os.IsNotExist(priorFileErr) {
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to inspect existing schedule config: "+priorFileErr.Error())
	}
	intent := schedule.Intent{Executable: exePath, Args: schedule.RunArgs(root, stateRoot), Root: root, Manifest: manifestPath, Interval: interval, Time: timeOfDay}
	if run, err := reg.Registered(ctx); err == nil {
		adoptUnits(cfg, run, root)
		if run == nil && cfg.Registration != nil && cfg.Registration.OwnerRoot != root {
			cfg.Registration = nil // the daily run of the other client has ended, so there is nothing to take over
		}
	}
	if noted, err := keptSavesFn().Switches(); err == nil {
		intent.Recorded = noted.Program == exePath && noted.StateRoot == stateDir &&
			previous.Root == root && previous.StateRoot == stateRoot && previous.Interval == interval && previous.Time == timeOfDay
	}
	save := func() error { return scheduleWriteConfigFn(cfgPath, cfg) }
	if err := reg.Enable(ctx, intent, cfg, save); err != nil {
		// Windows and macOS go back to the config before. Linux retains the
		// persisted per-unit recovery evidence after any native mutation.
		// A job that the person does not allow in macOS keeps the new config, because it goes on once they allow it.
		var refused *schedule.RegistrationError
		waits := errors.As(err, &refused) && refused.Reason == "NOT_STARTED"
		if !waits && reg.Availability(ctx, cfg).Backend != "systemd-user" {
			var rollbackErr error
			if hadPriorFile {
				rollbackErr = scheduleWriteConfigFn(cfgPath, previous)
			} else {
				rollbackErr = os.Remove(cfgPath)
				if os.IsNotExist(rollbackErr) {
					rollbackErr = nil
				}
			}
			if rollbackErr != nil {
				err = fmt.Errorf("%w; restore prior schedule config: %v", err, rollbackErr)
			}
		}
		return nil, scheduleRegistrationFailure(err)
	}
	noteDailyRun(stateDir, exePath)

	return &ScheduleEnableData{
		Enabled:  true,
		Manifest: cfg.Manifest,
		Interval: cfg.Interval,
		Time:     cfg.Time,
		AutoPush: cfg.AutoPush,
		BackupID: cfg.BackupID,
		TaskName: cfg.TaskName,
		Root:     cfg.Root,
	}, nil
}

// ---------------------------------------------------------------------------
// schedule disable
// ---------------------------------------------------------------------------

func runScheduleDisable(flags ScheduleFlags) (interface{}, *envelope.Error) {
	if !scheduleRunSupportedFn() {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Schedule registration is unsupported on this platform.")
	}
	reg := scheduleRegistrarFn()
	lockCtx, cancelLock := context.WithTimeout(context.Background(), scheduleRegistrationLimit)
	defer cancelLock()

	unlock, lockErr := reg.LockRegistration(lockCtx)
	if lockErr != nil {
		return nil, scheduleRegistrationFailure(lockErr)
	}
	defer unlock()

	root, rootErr := scheduleRootWithError(flags.Root)
	if rootErr != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Invalid schedule root: "+rootErr.Error())
	}
	stateDir := scheduleStateDir(flags.Root)
	if err := os.MkdirAll(filepath.Join(stateDir, "schedule"), 0o755); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Create schedule state directory: "+err.Error())
	}
	lock := flock.New(filepath.Join(stateDir, "schedule", "run.lock"))
	if err := scheduleDisableLockFn(lock); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to acquire schedule state lock: "+err.Error())
	}
	defer func() { _ = lock.Unlock() }()
	// A run holds run.lock during its upload, so the limit starts after the wait.
	ctx, cancel := context.WithTimeout(context.Background(), scheduleRegistrationLimit)
	defer cancel()

	cfgPath := schedule.ConfigPath(stateDir)
	cfg, err := schedule.ReadConfig(cfgPath)
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			"Failed to read schedule config: "+err.Error(),
		)
	}
	if rootErr := scheduleRegistrationRootError(root, cfg); rootErr != nil {
		return nil, rootErr
	}
	if availability := reg.Availability(ctx, cfg); !availability.Supported {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Schedule registration is unavailable.").WithDetail(availability)
	}
	if switches, err := keptSavesFn().Switches(); err == nil && switches.On() {
		// The daily run goes on for "Save what changed". Only the check and its upload end.
		cfg.Enabled = false
		if err := scheduleWriteConfigFn(cfgPath, cfg); err != nil {
			return nil, scheduleRegistrationFailure(&schedule.RegistrationError{Phase: "prepare", Reason: "CONFIG_WRITE_FAILED", Detail: err.Error()})
		}
		return &ScheduleDisableData{TaskName: cfg.TaskName}, nil
	}
	if run, err := reg.Registered(ctx); err == nil {
		adoptUnits(cfg, run, root)
	}
	previous := *cfg
	if err := reg.Disable(ctx, cfg, func() error { return scheduleWriteConfigFn(cfgPath, cfg) }); err != nil {
		if reg.Availability(ctx, cfg).Backend == "windows-task-scheduler" {
			_ = scheduleWriteConfigFn(cfgPath, &previous)
		}
		return nil, scheduleRegistrationFailure(err)
	}

	return &ScheduleDisableData{
		Enabled:  false,
		TaskName: cfg.TaskName,
	}, nil
}

// runScheduleDiscardUpload explicitly resolves an uncertain legacy create by
// stopping automatic retries while retaining the local baseline and artifact.
func runScheduleDiscardUpload(flags ScheduleFlags) (interface{}, *envelope.Error) {
	if !scheduleRunSupportedFn() {
		return nil, envelope.NewError(envelope.ErrNotSupported, "schedule discard-upload is unsupported on this platform.")
	}
	if !flags.Confirm || strings.TrimSpace(flags.ArtifactSHA256) == "" {
		return nil, envelope.NewError(envelope.ErrInternalError, "schedule discard-upload requires --artifact-sha256 <sha> --confirm")
	}
	stateDir := scheduleStateDir(flags.Root)
	if err := os.MkdirAll(filepath.Join(stateDir, "schedule"), 0o755); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Create schedule state directory: "+err.Error())
	}
	lock := flock.New(filepath.Join(stateDir, "schedule", "run.lock"))
	if err := lock.Lock(); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to acquire schedule state lock: "+err.Error())
	}
	defer func() { _ = lock.Unlock() }()
	cfgPath := schedule.ConfigPath(stateDir)
	cfg, err := schedule.ReadConfig(cfgPath)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "Failed to read schedule config: "+err.Error())
	}
	for i, pending := range cfg.PendingUploads {
		if pending.SHA256 != flags.ArtifactSHA256 {
			continue
		}
		if !pending.LegacyCreateStarted {
			return nil, envelope.NewError(envelope.ErrInternalError, "schedule discard-upload only applies to an uncertain legacy create")
		}
		cfg.ReplacePendingUploads(append(cfg.PendingUploads[:i:i], cfg.PendingUploads[i+1:]...))
		if err := scheduleWriteConfigFn(cfgPath, cfg); err != nil {
			return nil, envelope.NewError(envelope.ErrInternalError, "Failed to persist discarded scheduled upload: "+err.Error())
		}
		return &ScheduleDiscardUploadData{Discarded: true, ArtifactSHA256: pending.SHA256}, nil
	}
	return nil, envelope.NewError(envelope.ErrInternalError, "No uncertain legacy scheduled upload matches --artifact-sha256.")
}

// ---------------------------------------------------------------------------
// schedule status
// ---------------------------------------------------------------------------

func runScheduleStatus(flags ScheduleFlags) (interface{}, *envelope.Error) {
	stateDir := scheduleStateDir(flags.Root)

	cfg, err := schedule.ReadConfig(schedule.ConfigPath(stateDir))
	if err != nil {
		return nil, envelope.NewError(
			envelope.ErrInternalError,
			"Failed to read schedule config: "+err.Error(),
		)
	}

	lr, err := schedule.ReadLastRun(schedule.LastRunPath(stateDir))
	var lastRunError *schedule.LastRunError
	if err != nil {
		lastRunError = &schedule.LastRunError{Code: "LAST_RUN_READ_FAILED", Message: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), scheduleStatusWait)
	defer cancel()
	switches, _ := keptSavesFn().Switches()
	switches = notesOfNow(switches)
	inspected := scheduleConfigAsEnableWrites(cfg, flags.Root)
	shown := lr
	if switches.On() && !cfg.Enabled && switches.StateRoot != "" && switches.StateRoot != stateDir {
		// The daily run that saves has the state folder of another client.
		if theirs, err := schedule.ReadConfig(schedule.ConfigPath(switches.StateRoot)); err == nil {
			inspected = theirs
		}
		lastRunError = nil
		if shown, err = schedule.ReadLastRun(schedule.LastRunPath(switches.StateRoot)); err != nil {
			lastRunError = &schedule.LastRunError{Code: "LAST_RUN_READ_FAILED", Message: err.Error()}
		}
	}
	registration := scheduleRegistrarFn().Inspect(ctx, inspected)

	cfg.NormalizePendingUploads()
	pending := SchedulePendingUpload{Pending: len(cfg.PendingUploads) > 0, Count: len(cfg.PendingUploads)}
	if pending.Pending {
		pending.ArtifactSHA = cfg.PendingUploads[0].SHA256
	}
	if lr != nil && lr.AutoBackup != nil {
		pending.LastOutcome = lr.AutoBackup.Outcome
	}
	return &ScheduleStatusData{
		Enabled: cfg.Enabled, Manifest: cfg.Manifest, Interval: cfg.Interval,
		Time: cfg.Time, AutoPush: cfg.AutoPush, BackupID: cfg.BackupID, TaskName: cfg.TaskName,
		PendingUpload: pending, LastRun: shown, Registration: registration, LastRunError: lastRunError,
		SaveChanges: switches.SaveChanges, Daily: dailyRunState(ctx, switches, cfg),
	}, nil
}

// ---------------------------------------------------------------------------
// schedule run
// ---------------------------------------------------------------------------

// runScheduleRun is the task payload: verify in-process, optionally push,
// write last-run.json. Drift is data (exit 0). Hard errors are recorded in
// last-run.json with stable codes. No NDJSON events are emitted.
func runScheduleRun(flags ScheduleFlags) (interface{}, *envelope.Error) {
	if !scheduleRunSupportedFn() {
		return nil, envelope.NewError(
			envelope.ErrNotSupported,
			"schedule run is unsupported on this platform.",
		).WithRemediation("Use a platform with shared schedule support.")
	}

	stateDir := scheduleStateDir(flags.Root)
	if flags.IfDue && !scheduledRunIsDue(stateDir, time.Now()) {
		return &ScheduleRunData{NotDue: true}, nil
	}

	// Both locks come before the first write, so a run that gives up changes nothing.
	freePackageManagers, unlock, lockErr := lockScheduledRun(stateDir)
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()
	defer freePackageManagers()

	runID := buildRunID("schedule")
	ts := schedule.NowUTC()

	lr := &schedule.LastRun{
		SchemaVersion: "1.0",
		RunID:         runID,
		TimestampUTC:  ts,
		Status:        "running",
	}
	// Replace any previous healthy result before work starts. If the process is
	// terminated during verification, capture, or push, status reports this
	// run as in-progress instead of falsely retaining the prior healthy state.
	if err := finalizeScheduleRun(schedule.LastRunPath(stateDir), lr); err != nil {
		return nil, scheduleRunFailure(schedule.LastRunPath(stateDir), lr, envelope.NewError(envelope.ErrInternalError, "Failed to write schedule running state: "+err.Error()))
	}

	// The save comes first, and nothing that fails after it takes it back.
	switches, switchesErr := keptSavesFn().Switches()
	if switches.On() || switchesErr != nil {
		lr.Save = saveByTheDailyRun()
	}

	// Load config.
	cfg, err := schedule.ReadConfig(schedule.ConfigPath(stateDir))
	if err != nil {
		lr.Error = &schedule.LastRunError{
			Code:    string(envelope.ErrInternalError),
			Message: "Failed to read schedule config: " + err.Error(),
		}
		return nil, scheduleRunFailure(schedule.LastRunPath(stateDir), lr, envelope.NewError(envelope.ErrInternalError, lr.Error.Message))
	}

	if !cfg.Enabled && lr.Save == nil {
		lr.Error = &schedule.LastRunError{
			Code:    string(envelope.ErrScheduleDisabled),
			Message: "Schedule is not enabled; run 'schedule enable --manifest <path>' first.",
		}
		return nil, scheduleRunFailure(schedule.LastRunPath(stateDir), lr, envelope.NewError(envelope.ErrScheduleDisabled, lr.Error.Message))
	}

	if cfg.Enabled {
		if failure := checkAndUpload(flags, stateDir, cfg, lr, freePackageManagers); failure != nil {
			return nil, scheduleRunFailure(schedule.LastRunPath(stateDir), lr, failure)
		}
	}

	// Write last-run.json atomically. Drift is data — always exit 0.
	lr.Status = "completed"
	if err := finalizeScheduleRun(schedule.LastRunPath(stateDir), lr); err != nil {
		return nil, scheduleRunFailure(schedule.LastRunPath(stateDir), lr, envelope.NewError(envelope.ErrInternalError, "Failed to write schedule last-run state: "+err.Error()))
	}

	return &ScheduleRunData{
		RunID:        lr.RunID,
		TimestampUTC: lr.TimestampUTC,
		Verify:       lr.Verify,
		AutoBackup:   lr.AutoBackup,
		Save:         lr.Save,
		Error:        lr.Error,
	}, nil
}

// checkAndUpload is the daily check, and its upload when that is on.
func checkAndUpload(flags ScheduleFlags, stateDir string, cfg *schedule.Config, lr *schedule.LastRun, freePackageManagers func()) *envelope.Error {
	if err := prepareScheduledPending(stateDir, cfg); err != nil {
		lr.Error = &schedule.LastRunError{Code: string(envelope.ErrInternalError), Message: err.Error()}
		return envelope.NewError(envelope.ErrInternalError, lr.Error.Message)
	}
	manifestPath := scheduleManifestForRun(flags, cfg)

	// Verify in-process. Reuse RunVerify with events disabled (no NDJSON for
	// headless scheduled runs — event contract v1 is untouched).
	verifyResult, verifyEnvErr := checkWithAnEnd(VerifyFlags{
		Manifest: manifestPath,
		Events:   "",
	})

	if verifyEnvErr != nil {
		lr.Error = &schedule.LastRunError{
			Code:    string(verifyEnvErr.Code),
			Message: verifyEnvErr.Message,
		}
		return verifyEnvErr
	}

	// Build verify summary for last-run.json.
	if vr, ok := verifyResult.(*VerifyResult); ok {
		lrVerify := &schedule.LastRunVerify{
			Summary: schedule.LastRunVerifySummary{
				Total: vr.Summary.Total,
				Pass:  vr.Summary.Pass,
				Fail:  vr.Summary.Fail,
			},
		}
		for _, item := range vr.Results {
			if item.Status == "fail" {
				lrVerify.Drifted = append(lrVerify.Drifted, schedule.LastRunDriftItem{
					ID:     item.ID,
					Name:   item.Name,
					Status: item.Status,
					Reason: item.Reason,
				})
			}
		}
		lr.Verify = lrVerify
	}

	// Auto-push captures only after observed drift. It first persists the exact
	// fresh bundle locally, then pushes that bundle. A cloud failure leaves the
	// published artifact and hash in config for the next scheduled run.
	if cfg.AutoPush {
		drifted := lr.Verify != nil && lr.Verify.Summary.Fail > 0
		lr.AutoBackup = runScheduleAutoPush(stateDir, cfg, drifted, freePackageManagers)
	}
	return nil
}

var (
	// scheduleCheckLimit is the longest time of a daily check. Nobody sees it, so nobody would end it.
	scheduleCheckLimit = 30 * time.Minute
	// scheduleCheckAlone is how long it keeps the package managers when another command waits for them.
	scheduleCheckAlone = 2 * time.Minute
)

// checkWithAnEnd runs the daily check. A package manager that never answers must not keep every other
// command waiting. The check only reads, and this process ends soon after it, so what is left of it does no harm.
func checkWithAnEnd(flags VerifyFlags) (any, *envelope.Error) {
	type answer struct {
		result  any
		failure *envelope.Error
	}
	answered := make(chan answer, 1)
	check := scheduleVerifyFn
	go func() {
		result, failure := check(flags)
		answered <- answer{result, failure}
	}()
	for began := time.Now(); ; {
		select {
		case a := <-answered:
			return a.result, a.failure
		case <-time.After(250 * time.Millisecond):
		}
		busy := ""
		switch took := time.Since(began); {
		case took >= scheduleCheckLimit:
			busy = "A package manager did not answer in time, so the daily check ended without a result."
		case took >= scheduleCheckAlone && packageManagersWanted():
			busy = "Another run of Endstate needed the package managers, so the daily check ended without a result."
		default:
			continue
		}
		return nil, envelope.NewError(envelope.ErrPackageManagerBusy, busy).WithRemediation("The next scheduled run checks again.")
	}
}

// schedulePackageManagerWait is how long a scheduled run waits for another run that
// uses the package managers.
var schedulePackageManagerWait = time.Hour

// lockScheduledRun takes the package managers and then run.lock. It never holds one of
// them while it waits for the other: an upload holds run.lock for long, and schedule
// enable needs it at any time.
func lockScheduledRun(stateDir string) (freePackageManagers, unlock func(), failure *envelope.Error) {
	ctx, cancel := context.WithTimeout(context.Background(), schedulePackageManagerWait)
	defer cancel()
	// The same lock is held by enable and disable before they read or write
	// configuration, so a completed run cannot resurrect stale state after a
	// reconfiguration.
	lock := flock.New(filepath.Join(stateDir, "schedule", "run.lock"))
	for {
		free, busy, ok := takePackageManagers(ctx, func(*installerFile) {}, false)
		if busy != nil {
			return nil, nil, busy // the last result stays here too
		}
		if !ok {
			return nil, nil, envelope.NewError(envelope.ErrPackageManagerBusy, "Another run of Endstate used the package managers for the whole time that this check waits.").
				WithRemediation("The last result stays as it is, and the next scheduled run checks again. To check sooner, end the other run first.")
		}
		if err := os.MkdirAll(filepath.Dir(lock.Path()), 0o755); err != nil {
			free()
			return nil, nil, envelope.NewError(envelope.ErrInternalError, "Failed to create schedule state directory: "+err.Error())
		}
		locked, err := lock.TryLock()
		if locked {
			return free, func() { _ = lock.Unlock() }, nil
		}
		free()
		if err == nil && runtime.GOOS != "linux" {
			return nil, nil, envelope.NewError(envelope.ErrInternalError, "A schedule run is already in progress.").WithRemediation("Wait for the active scheduled run to finish before retrying.")
		}
		if err == nil {
			if err = lock.Lock(); err == nil {
				err = lock.Unlock()
			}
		}
		if err != nil {
			return nil, nil, envelope.NewError(envelope.ErrInternalError, "Failed to acquire schedule run lock: "+err.Error()).WithRemediation("Wait for the active scheduled run to finish before retrying.")
		}
	}
}

func finalizeScheduleRun(path string, lr *schedule.LastRun) error {
	return scheduleWriteLastRunFn(path, lr)
}

func scheduleRunFailure(path string, lr *schedule.LastRun, original *envelope.Error) *envelope.Error {
	lr.Status = "failed"
	if err := finalizeScheduleRun(path, lr); err != nil {
		// Do not leave an older green document visible after a failed run. The
		// absence of last-run is an honest unknown state; status never infers a
		// healthy result from it.
		_ = scheduleRemoveLastRunFn(path)
		return envelope.NewError(envelope.ErrInternalError, "Failed to write schedule last-run state: "+err.Error())
	}
	return original
}

// runScheduleAutoPush retries a persisted capture first. With no pending
// capture it creates one only when verify found real drift. That capture is
// atomically recorded as both the new local baseline and pending cloud input.
// It calls freePackageManagers before the first upload, which can take long.
func runScheduleAutoPush(stateDir string, cfg *schedule.Config, drifted bool, freePackageManagers func()) *schedule.LastRunBackup {
	cfg.NormalizePendingUploads()
	// Capture is independent of Cloud availability. A detected change always
	// advances the local baseline and is queued before any network attempt.
	if drifted {
		captured, captureErr := publishScheduledCapture(stateDir)
		if captureErr != nil {
			return &schedule.LastRunBackup{Outcome: "error"}
		}
		cfg.FallbackManifest = cfg.Manifest
		cfg.FallbackManifests = append(cfg.FallbackManifests, cfg.Manifest)
		cfg.Manifest = captured.path
		appendScheduledPending(cfg, captured)
		if err := pruneScheduledArtifacts(stateDir, cfg); err != nil {
			return &schedule.LastRunBackup{Outcome: "error"}
		}
		if err := scheduleWriteConfigFn(schedule.ConfigPath(stateDir), cfg); err != nil {
			return &schedule.LastRunBackup{Outcome: "error"}
		}
	}
	if len(cfg.PendingUploads) == 0 {
		return &schedule.LastRunBackup{Outcome: "skipped"}
	}
	freePackageManagers()

	skippedAll := true
	for len(cfg.PendingUploads) > 0 {
		head := &cfg.PendingUploads[0]
		if !isScheduledPendingArtifact(stateDir, head.Artifact) {
			cfg.ReplacePendingUploads(cfg.PendingUploads[1:])
			if err := scheduleWriteConfigFn(schedule.ConfigPath(stateDir), cfg); err != nil {
				return &schedule.LastRunBackup{Outcome: "error"}
			}
			return &schedule.LastRunBackup{Outcome: "error"}
		}
		if !scheduledArtifactMatches(head.Artifact, head.SHA256) {
			if err := quarantineScheduledArtifact(head.Artifact); err != nil {
				return &schedule.LastRunBackup{Outcome: "error"}
			}
			cfg.ReplacePendingUploads(cfg.PendingUploads[1:])
			if err := pruneScheduledArtifacts(stateDir, cfg); err != nil {
				return &schedule.LastRunBackup{Outcome: "error"}
			}
			if err := scheduleWriteConfigFn(schedule.ConfigPath(stateDir), cfg); err != nil {
				return &schedule.LastRunBackup{Outcome: "error"}
			}
			continue
		}
		scheduledCreate := &upload.ScheduledCreate{
			StateDir: stateDir, BackupID: cfg.BackupID, OperationID: head.OperationID,
			CreateSpool: head.CreateSpool, LegacyCreateStarted: head.LegacyCreateStarted,
			Persist: func(state upload.ScheduledCreate) error {
				head.BackupID = state.BackupID
				if state.BackupID != "" {
					cfg.BackupID = state.BackupID
				}
				head.OperationID = state.OperationID
				head.CreateSpool = state.CreateSpool
				head.LegacyCreateStarted = state.LegacyCreateStarted
				return scheduleWriteConfigFn(schedule.ConfigPath(stateDir), cfg)
			},
		}
		raw, backupErr := scheduleBackupFn(BackupFlags{Subcommand: "push", Profile: head.Artifact, BackupID: cfg.BackupID, IfChanged: true, ScheduledCreate: scheduledCreate})
		if backupErr != nil {
			switch backupErr.Code {
			case envelope.ErrBackupSetupRequired:
				return &schedule.LastRunBackup{Outcome: "setup_required"}
			case envelope.ErrBackupUploadUncertain:
				return &schedule.LastRunBackup{Outcome: "upload_uncertain"}
			case envelope.ErrAuthRequired:
				return &schedule.LastRunBackup{Outcome: "auth_required"}
			case envelope.ErrSubscriptionRequired:
				return &schedule.LastRunBackup{Outcome: "subscription_required"}
			case envelope.ErrBackendUnreachable:
				return &schedule.LastRunBackup{Outcome: "offline"}
			default:
				return &schedule.LastRunBackup{Outcome: "error"}
			}
		}
		if pushed, ok := raw.(*PushResult); !ok || !pushed.Skipped {
			skippedAll = false
			if ok && pushed.BackupID != "" {
				cfg.BackupID = pushed.BackupID
			}
		} else if pushed.BackupID != "" {
			cfg.BackupID = pushed.BackupID
		}
		completedSpool := head.CreateSpool
		cfg.ReplacePendingUploads(cfg.PendingUploads[1:])
		if err := pruneScheduledArtifacts(stateDir, cfg); err != nil {
			return &schedule.LastRunBackup{Outcome: "error"}
		}
		if err := scheduleWriteConfigFn(schedule.ConfigPath(stateDir), cfg); err != nil {
			return &schedule.LastRunBackup{Outcome: "error"}
		}
		// Durable queue drain precedes best-effort cleanup. A crash here leaves an
		// orphaned ciphertext spool, never a queue item whose replay bytes vanished.
		if completedSpool != "" && scheduledCreateSpoolPath(stateDir, completedSpool) {
			_ = pruneScheduledCreateSpools(stateDir, cfg)
		}
	}
	if skippedAll {
		return &schedule.LastRunBackup{Outcome: "skipped"}
	}
	return &schedule.LastRunBackup{Outcome: "pushed"}
}

func scheduledCreateSpoolPath(stateDir, path string) bool {
	root := filepath.Clean(filepath.Join(stateDir, "schedule", "create-spool"))
	rel, err := filepath.Rel(root, filepath.Clean(path))
	return err == nil && rel != "." && rel != "" && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// pruneScheduledCreateSpools removes only unreferenced direct children of the
// scheduler-owned spool directory. It intentionally ignores directories and
// every non-canonical reference so queue state can never authorize deletion
// outside the state root.
func pruneScheduledCreateSpools(stateDir string, cfg *schedule.Config) error {
	dir := filepath.Clean(filepath.Join(stateDir, "schedule", "create-spool"))
	keep := make(map[string]bool, len(cfg.PendingUploads))
	for _, pending := range cfg.PendingUploads {
		if scheduledCreateSpoolPath(stateDir, pending.CreateSpool) {
			keep[filepath.Clean(pending.CreateSpool)] = true
		}
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read scheduled create spools: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if keep[filepath.Clean(path)] {
			continue
		}
		if err := scheduleRemoveArtifactFn(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove orphaned scheduled create spool: %w", err)
		}
	}
	return nil
}

// pruneScheduledArtifacts keeps the current baseline, queued captures, and one
// local fallback. It never deletes a configured profile outside Endstate's
// schedule-pending directory.
func pruneScheduledArtifacts(stateDir string, cfg *schedule.Config) error {
	pendingDir := filepath.Clean(filepath.Join(stateDir, "schedule", "pending"))
	keep := map[string]bool{cfg.Manifest: true}
	for _, pending := range cfg.PendingUploads {
		if !isScheduledPendingArtifact(stateDir, pending.Artifact) {
			continue
		}
		keep[pending.Artifact] = true
	}
	var fallback string
	for i := len(cfg.FallbackManifests) - 1; i >= 0; i-- {
		candidate := cfg.FallbackManifests[i]
		if fallback == "" && candidate != "" && scheduledArtifactExists(candidate) {
			fallback = candidate
			keep[candidate] = true
		}
	}
	cfg.FallbackManifest = fallback
	if fallback == "" {
		cfg.FallbackManifests = nil
	} else {
		cfg.FallbackManifests = []string{fallback}
	}
	entries, err := os.ReadDir(pendingDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read scheduled artifacts: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(pendingDir, entry.Name())
		if !keep[path] {
			if err := scheduleRemoveArtifactFn(path); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove superseded scheduled artifact: %w", err)
			}
		}
	}
	return nil
}

// prepareScheduledPending clears a stale retry queue before selecting the
// verification baseline. A capture that became the baseline is never silently
// replaced here: if it is missing, verification reports that fact rather than
// inventing a new capture without observed drift.
func prepareScheduledPending(stateDir string, cfg *schedule.Config) error {
	cfg.NormalizePendingUploads()
	changed := false
	lostBaseline := false
	valid := cfg.PendingUploads[:0]
	for _, pending := range cfg.PendingUploads {
		if !isScheduledPendingArtifact(stateDir, pending.Artifact) {
			changed = true
			if cfg.Manifest == pending.Artifact {
				lostBaseline = true
			}
			continue
		}
		if scheduledArtifactMatches(pending.Artifact, pending.SHA256) {
			valid = append(valid, pending)
			continue
		}
		if err := quarantineScheduledArtifact(pending.Artifact); err != nil {
			return fmt.Errorf("quarantine stale pending capture: %w", err)
		}
		changed = true
		if cfg.Manifest == pending.Artifact && scheduledFallback(cfg) != "" {
			cfg.Manifest = scheduledFallback(cfg)
		} else if cfg.Manifest == pending.Artifact {
			lostBaseline = true
		}
	}
	cfg.ReplacePendingUploads(valid)
	if lostBaseline {
		// Older builds promoted the one pending capture directly to Manifest.
		// If that file is corrupt there is no trustworthy profile to verify, so
		// publish a new local baseline before continuing. This remains local even
		// while auth or network access is unavailable, and its Cloud delivery is
		// simply appended to the repaired queue.
		captured, err := publishScheduledCapture(stateDir)
		if err != nil {
			return fmt.Errorf("rebuild missing schedule baseline: %w", err)
		}
		cfg.Manifest = captured.path
		appendScheduledPending(cfg, captured)
		changed = true
	}
	if changed {
		if err := scheduleWriteConfigFn(schedule.ConfigPath(stateDir), cfg); err != nil {
			return fmt.Errorf("persist repaired pending queue: %w", err)
		}
	}
	return pruneScheduledCreateSpools(stateDir, cfg)
}

func scheduledFallback(cfg *schedule.Config) string {
	for i := len(cfg.FallbackManifests) - 1; i >= 0; i-- {
		candidate := cfg.FallbackManifests[i]
		if candidate != "" && scheduledArtifactExists(candidate) {
			return candidate
		}
	}
	if cfg.FallbackManifest != "" && scheduledArtifactExists(cfg.FallbackManifest) {
		return cfg.FallbackManifest
	}
	return ""
}

func scheduledArtifactExists(path string) bool { _, err := os.Stat(path); return err == nil }

func isScheduledPendingArtifact(stateDir, path string) bool {
	pendingDir, err := filepath.Abs(filepath.Join(stateDir, "schedule", "pending"))
	if err != nil {
		return false
	}
	candidate, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return false
	}
	return filepath.Dir(candidate) == pendingDir && filepath.Base(candidate) == filepath.Clean(filepath.Base(candidate))
}

type scheduledCapture struct {
	path   string
	sha256 string
}

func publishScheduledCapture(stateDir string) (scheduledCapture, error) {
	pendingDir := filepath.Join(stateDir, "schedule", "pending")
	if err := os.MkdirAll(pendingDir, 0o755); err != nil {
		return scheduledCapture{}, err
	}
	stage := filepath.Join(pendingDir, ".capture-"+time.Now().UTC().Format("20060102-150405.000000000")+".endstate")
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = scheduleRemoveArtifactFn(stage)
		}
	}()
	raw, captureErr := scheduleCaptureFn(CaptureFlags{Out: stage})
	if captureErr != nil {
		return scheduledCapture{}, fmt.Errorf("schedule capture: %s", captureErr.Message)
	}
	result, ok := raw.(*CaptureResult)
	if !ok || result.OutputPath == "" {
		return scheduledCapture{}, fmt.Errorf("schedule capture returned no output artifact")
	}
	data, err := os.ReadFile(result.OutputPath)
	if err != nil {
		return scheduledCapture{}, err
	}
	if len(data) == 0 {
		return scheduledCapture{}, fmt.Errorf("schedule capture wrote an empty artifact")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	finalPath := filepath.Join(pendingDir, hash+".endstate")
	if _, err := os.Stat(finalPath); err == nil {
		if !scheduledArtifactMatches(finalPath, hash) {
			return scheduledCapture{}, fmt.Errorf("schedule capture final path has unexpected content")
		}
		if err := os.Remove(result.OutputPath); err != nil {
			return scheduledCapture{}, err
		}
		return scheduledCapture{path: finalPath, sha256: hash}, nil
	} else if !os.IsNotExist(err) {
		return scheduledCapture{}, err
	}
	if err := os.Rename(result.OutputPath, finalPath); err != nil {
		return scheduledCapture{}, err
	}
	cleanupStage = false
	return scheduledCapture{path: finalPath, sha256: hash}, nil
}

func appendScheduledPending(cfg *schedule.Config, captured scheduledCapture) {
	for _, pending := range cfg.PendingUploads {
		if pending.Artifact == captured.path && pending.SHA256 == captured.sha256 {
			return
		}
	}
	cfg.ReplacePendingUploads(append(cfg.PendingUploads, schedule.PendingUpload{Artifact: captured.path, SHA256: captured.sha256, CapturedAt: schedule.NowUTC()}))
}

func scheduledArtifactMatches(path, expected string) bool {
	if expected == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == expected
}

// quarantineScheduledArtifact retains corrupt pending bytes for diagnosis
// without letting an impossible retry queue block future observed drift.
func quarantineScheduledArtifact(path string) error {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	quarantineDir := filepath.Join(filepath.Dir(filepath.Dir(path)), "quarantine")
	if err := os.MkdirAll(quarantineDir, 0o755); err != nil {
		return err
	}
	quarantine := filepath.Join(quarantineDir, filepath.Base(path)+".corrupt-"+time.Now().UTC().Format("20060102-150405.000000000"))
	if err := scheduleRenameArtifactFn(path, quarantine); err != nil {
		return err
	}
	entries, err := os.ReadDir(quarantineDir)
	if err != nil {
		return err
	}
	const maxQuarantine = 5
	if len(entries) <= maxQuarantine {
		return nil
	}
	for _, entry := range entries[:len(entries)-maxQuarantine] {
		if err := scheduleRemoveArtifactFn(filepath.Join(quarantineDir, entry.Name())); err != nil {
			return fmt.Errorf("prune corrupt evidence: %w", err)
		}
	}
	return nil
}

// scheduleManifestForRun keeps the scheduled verification baseline explicit:
// once a fresh capture is published it is the next run's configured profile.
func scheduleManifestForRun(flags ScheduleFlags, cfg *schedule.Config) string {
	if flags.Manifest != "" {
		return flags.Manifest
	}
	return cfg.Manifest
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// scheduleRoot resolves the engine root for schedule operations.
// Priority: explicit --root flag value > ENDSTATE_ROOT env var > exe-walk
// (config.ResolveRepoRoot). Mirrors the resolution order used throughout the
// engine; --root acts exactly as an ENDSTATE_ROOT override per the spec.
func scheduleRoot(flagRoot string) string {
	root, _ := scheduleRootWithError(flagRoot)
	return root
}

func scheduleRootWithError(flagRoot string) (string, error) {
	if flagRoot != "" {
		return canonicalSchedulePath(flagRoot)
	}
	return canonicalSchedulePath(config.ResolveRepoRoot())
}

func canonicalSchedulePath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if strings.IndexByte(path, 0) >= 0 {
		return "", fmt.Errorf("path contains a NUL byte")
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	return abs, nil
}

// scheduleConfigAsEnableWrites returns the config that status inspects the
// registered command against. Enable bakes the state root it saw into the
// command, so a timer registered before that existed, or under another state
// root, must read as different from what enable writes now. Without it the
// saved config would describe the old command and the app would never
// re-register. A caller with nothing to bake keeps the saved state root.
func scheduleConfigAsEnableWrites(cfg *schedule.Config, flagRoot string) *schedule.Config {
	stateRoot, err := scheduleStateRootToBake(flagRoot)
	if err != nil || stateRoot == "" || stateRoot == cfg.StateRoot {
		return cfg
	}
	inspected := *cfg
	inspected.StateRoot = stateRoot
	return &inspected
}

// scheduleStateRootToBake returns the state directory the registered command
// must carry as --state-root, or "" when the scheduled run computes the same
// directory on its own. A native scheduler starts the run without the
// registering call's environment, so it sees neither ENDSTATE_STATE_ROOT nor
// XDG_STATE_HOME. A state directory that either variable chose would otherwise
// fall back to the default, and the run would miss the schedule config that
// enable wrote.
func scheduleStateRootToBake(flagRoot string) (string, error) {
	override := os.Getenv("ENDSTATE_STATE_ROOT") != ""
	resolved := scheduleStateDirFor(flagRoot, override, config.StateRoot)
	if !override && resolved == scheduleStateDirFor(flagRoot, false, config.DefaultStateRoot) {
		return "", nil
	}
	return canonicalSchedulePath(resolved)
}

// A registered timer passes the resolved catalog root back as --root.
// Installed Unix catalogs and writable run state can live in different trees.
func scheduleStateDir(flagRoot string) string {
	return scheduleStateDirFor(flagRoot, os.Getenv("ENDSTATE_STATE_ROOT") != "", config.StateRoot)
}

// scheduleStateDirFor resolves the state directory with a given state root
// computation, so enable can compare it with what a scheduled run computes.
func scheduleStateDirFor(flagRoot string, override bool, stateRoot func() string) string {
	root := scheduleRoot(flagRoot)
	if root == "" || root == scheduleRoot("") || override {
		if state := stateRoot(); state != "" {
			return state
		}
	}
	return filepath.Join(root, "state")
}

// scheduleEphemeralExecutableReason is the machine-readable cause of the
// AppImage refusal, in the enable error detail and in the capabilities
// handshake.
const scheduleEphemeralExecutableReason = "EPHEMERAL_EXECUTABLE"

// scheduleEphemeralExecutableError refuses an executable inside the AppImage
// mount: the mount disappears when the app exits, so a timer pointing into it
// fails on its next trigger. APPDIR is the mount root the AppImage runtime sets.
// The refusal stays a refusal: copying the executable out of the mount would put
// a GUI-pinned endstate on the person's PATH that they did not ask for, and it
// could replace their own CLI.
func scheduleEphemeralExecutableError(exePath string) *envelope.Error {
	appDir := os.Getenv("APPDIR")
	if appDir == "" || runtime.GOOS != "linux" {
		return nil
	}
	resolve := func(path string) string {
		path = filepath.Clean(path)
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return path
	}
	relative, err := filepath.Rel(resolve(appDir), resolve(exePath))
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return nil
	}
	return envelope.NewError(
		envelope.ErrNotSupported,
		"Scheduled drift checks cannot be registered from an AppImage: its executable runs from a temporary mount that disappears when the app closes.",
	).WithDetail(map[string]string{"phase": "preflight", "reason": scheduleEphemeralExecutableReason, "executable": exePath}).
		WithRemediation("Install the Endstate deb package or the Endstate CLI, then register the schedule again from the installed copy.")
}

func scheduleRegistrationRootError(root string, cfg *schedule.Config) *envelope.Error {
	// Legacy configs without a root have no Linux registration ownership.
	if cfg.Root == "" && cfg.Registration == nil {
		return nil
	}
	savedRoot, err := canonicalSchedulePath(cfg.Root)
	matches := savedRoot == root
	if !matches && runtime.GOOS == "windows" {
		// Preserve Windows path aliases only when they identify the same root.
		savedInfo, savedErr := os.Stat(savedRoot)
		rootInfo, rootErr := os.Stat(root)
		matches = savedErr == nil && rootErr == nil && os.SameFile(savedInfo, rootInfo)
	}
	if err == nil && savedRoot != "" && matches {
		return nil
	}
	if err == nil && savedRoot != "" && !isFolder(savedRoot) {
		takeOver(cfg, root) // the folder of Endstate moved with its state, and nobody else has these settings
		return nil
	}
	// Copied state cannot authorize native writes under another root's lock.
	return scheduleRegistrationFailure(&schedule.RegistrationError{
		Phase: "preflight", Reason: "OWNERSHIP_CONFLICT",
		Detail: "The saved schedule belongs to a different engine root.",
	})
}

func scheduleRegistrationFailure(err error) *envelope.Error {
	var detail *schedule.RegistrationError
	if !errors.As(err, &detail) {
		detail = &schedule.RegistrationError{Phase: "registration", Reason: "NATIVE_OPERATION_FAILED", Detail: err.Error()}
	}
	if detail.Reason == "USER_MANAGER_UNAVAILABLE" || detail.Reason == "SCHEDULER_UNAVAILABLE" || detail.Reason == "PLATFORM_UNSUPPORTED" {
		return envelope.NewError(envelope.ErrNotSupported, err.Error()).WithDetail(detail)
	}
	return envelope.NewError(envelope.ErrTaskRegistrationFailed, "Schedule registration failed: "+err.Error()).WithDetail(map[string]string{"phase": detail.Phase, "reason": detail.Reason, "detail": detail.Detail}).
		WithRemediation(cmp.Or(detail.Remedy, "Resolve the reported conflict or backend failure, then retry schedule enable or disable."))
}
