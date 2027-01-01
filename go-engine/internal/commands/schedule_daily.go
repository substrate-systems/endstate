// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// DailyRunState says whether the system starts Endstate each day. With the reason NOT_KNOWN, the answer
// has no registered at all.
type DailyRunState struct {
	Registered bool   `json:"registered"`
	Interval   string `json:"interval,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Remedy     string `json:"remedy,omitempty"`
}

func (s DailyRunState) MarshalJSON() ([]byte, error) {
	type plain DailyRunState
	if s.Reason != dailyRunNotKnown {
		return jsontext.Marshal(plain(s))
	}
	return jsontext.Marshal(struct {
		plain
		Registered *bool `json:"registered,omitempty"`
	}{plain: plain(s)})
}

// ScheduleSetData is the answer of schedule set.
type ScheduleSetData struct {
	SaveChanges bool          `json:"saveChanges"`
	Daily       DailyRunState `json:"daily"`
}

// Reasons of DailyRunState beside those of the registrars.
const (
	dailyRunMissing      = "NOT_REGISTERED"
	dailyRunIdle         = "NOT_STARTED"
	dailyRunOlderProgram = "OLDER_PROGRAM"
	dailyRunNoFolder     = "STATE_DIRECTORY_UNAVAILABLE"
	dailyRunNotKnown     = "NOT_KNOWN" // the system did not answer in time
)

// scheduleStatusWait is how long schedule status asks the system.
var scheduleStatusWait = 10 * time.Second

// dailyRunWait is how long a command works on the daily run, with the wait for a run that is going on.
var dailyRunWait = 30 * time.Second

// runScheduleSet stores a switch, and starts or ends the daily run for it. The switch is stored also
// when the system cannot start a daily run: Endstate saves then when the person opens it.
func runScheduleSet(flags ScheduleFlags) (interface{}, *envelope.Error) {
	if !scheduleRunSupportedFn() {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Endstate does not save by itself on this platform.")
	}
	if flags.SaveChanges != "on" && flags.SaveChanges != "off" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "schedule set needs --save-changes on or --save-changes off.").
			WithRemediation("Run 'endstate schedule --help'.")
	}
	store, on := keptSavesFn(), flags.SaveChanges == "on"
	switches, err := store.Switches()
	if err == nil {
		switches.SaveChanges = &on
		err = store.SetSwitches(switches)
	}
	if err != nil {
		return nil, savesError(err)
	}
	result := &ScheduleSetData{SaveChanges: on}
	if on {
		result.Daily = keepDailyRun(flags.Root, switches, false)
	} else {
		result.Daily = endDailyRun(flags.Root, switches)
	}
	return result, nil
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// notesOfNow leaves out each note about something that is gone: a new installation, a folder that somebody
// moved or a drive that is not there. The file keeps it, for a drive that comes back.
func notesOfNow(switches saves.Switches) saves.Switches {
	if info, err := os.Stat(switches.Program); err != nil || !info.Mode().IsRegular() {
		switches.Program = ""
	}
	if !isFolder(switches.StateRoot) {
		switches.StateRoot = ""
	}
	return switches
}

// takeOver gives the settings of a root that is gone to another one. The hashes in them still say which units
// are the ones of Endstate.
func takeOver(cfg *schedule.Config, root string) {
	cfg.Root = root
	if cfg.Registration != nil {
		registration := *cfg.Registration
		registration.OwnerRoot = root
		cfg.Registration = &registration
	}
}

// adoptUnits gives cfg the units of a daily run whose own settings are gone with their folder. Nobody else can
// change or end that one any more.
func adoptUnits(cfg *schedule.Config, run *schedule.DailyRun, root string) {
	if run == nil || run.Units == nil {
		return
	}
	if dir := stateDirOf(run); dir != "" {
		if theirs, err := schedule.ReadConfig(schedule.ConfigPath(dir)); err != nil || theirs.Registration != nil {
			return
		}
	}
	cfg.Registration = run.Units
	takeOver(cfg, cmp.Or(cfg.Root, root))
}

// noteDailyRun keeps the state folder of the daily run, so that every client finds the same one, and the
// program that this engine registered. program is empty when it registered none. When that cannot be written,
// the next schedule set registers this engine.
func noteDailyRun(stateDir, program string) {
	store := keptSavesFn()
	switches, err := store.Switches()
	if err != nil {
		return
	}
	before := switches
	switches.StateRoot, switches.Program = cmp.Or(stateDir, before.StateRoot), cmp.Or(program, before.Program)
	if switches != before {
		_ = store.SetSwitches(switches)
	}
}

// registrationOfTheSwitch is what another client recorded when it registered the daily run for "Save what
// changed" alone. The check of this client takes that daily run over. One with a check of its own stays
// with its client.
func registrationOfTheSwitch(stateDir string) *schedule.Registration {
	switches, err := keptSavesFn().Switches()
	if switches = notesOfNow(switches); err != nil || switches.StateRoot == "" || switches.StateRoot == stateDir {
		return nil
	}
	if cfg, err := schedule.ReadConfig(schedule.ConfigPath(switches.StateRoot)); err == nil && !cfg.Enabled {
		return cfg.Registration
	}
	return nil
}

// stateDirOf is the state folder that a daily run finds by itself. It is empty when nobody can say that: a
// letter is lost, the path is not a full one, or the folder is not there.
func stateDirOf(run *schedule.DailyRun) string {
	if dir := stateDirInCommand(run); isFolder(dir) {
		return dir
	}
	return ""
}

// stateDirInCommand is the same folder, also when it is not there.
func stateDirInCommand(run *schedule.DailyRun) string {
	dir := cmp.Or(run.Argument("--state-root"), config.StateRootOfRun(run.Command[0], run.Argument("--root")))
	if run.LostLetters || !filepath.IsAbs(dir) {
		return ""
	}
	return dir
}

// canBeMade says whether a folder is there, or something that it can be made in. A drive can be away.
func canBeMade(dir string) bool {
	for {
		if info, err := os.Stat(dir); err == nil {
			return info.IsDir()
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// stateDirFor is where the daily check of a daily run is. When the run itself does not say it, the notes of
// Endstate do.
func stateDirFor(run *schedule.DailyRun, switches saves.Switches, flagRoot string) string {
	return cmp.Or(stateDirOf(run), switches.StateRoot, scheduleStateDir(flagRoot))
}

// rootOfRun is the root in the command of a daily run, or empty when it is no folder that is there.
func rootOfRun(run *schedule.DailyRun) string {
	root := run.Argument("--root")
	if run.LostLetters || !filepath.IsAbs(root) || !isFolder(root) {
		return ""
	}
	return root
}

// noDailyRun says why there is none.
func noDailyRun(err error) DailyRunState {
	var detail *schedule.RegistrationError
	if errors.As(err, &detail) {
		return DailyRunState{Reason: detail.Reason, Remedy: detail.Remedy}
	}
	return DailyRunState{Reason: "NATIVE_OPERATION_FAILED"}
}

// registeredRun asks the system for the daily run. A question that took too long says nothing about it.
func registeredRun(ctx context.Context, reg schedule.Registrar) (*schedule.DailyRun, error) {
	run, err := reg.Registered(ctx)
	if err != nil && ctx.Err() != nil {
		return nil, &schedule.RegistrationError{Phase: "inspect", Reason: dailyRunNotKnown, Detail: ctx.Err().Error(), Remedy: "Look again in a moment."}
	}
	return run, err
}

// askAgain asks for the daily run after something failed, when the time of ctx can be over. It gives before
// when there is no answer.
func askAgain(reg schedule.Registrar, before *schedule.DailyRun) *schedule.DailyRun {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if now, err := reg.Registered(ctx); err == nil {
		return now
	}
	return before
}

// ownProgram is the engine that a daily run can start, or the reason why it cannot be this one.
func ownProgram() (string, *DailyRunState) {
	program, err := scheduleExecutableFn()
	if err != nil {
		return "", &DailyRunState{Reason: "EXECUTABLE_UNKNOWN"}
	}
	if refusal := scheduleEphemeralExecutableError(program); refusal != nil {
		return "", &DailyRunState{Reason: scheduleEphemeralExecutableReason, Remedy: "Install the deb package or the CLI, then turn the switch on again."}
	}
	return program, nil
}

// savesWhatChanged says that the program of a daily run knows the switch. Nobody starts that program: it can
// be any one. So it has to be this engine, or the one that the last engine with the switch registered.
func savesWhatChanged(run *schedule.DailyRun, switches saves.Switches) bool {
	own, err := scheduleExecutableFn()
	if err == nil && run.Starts(own) || switches.Program != "" && run.Starts(switches.Program) {
		return true
	}
	ours, err := os.Stat(own)
	if err != nil {
		return false
	}
	theirs, err := os.Stat(run.Command[0])
	return err == nil && os.SameFile(ours, theirs)
}

// whyNothingIsSaved is the reason why a daily run that starts saves nothing, or empty when it saves.
func whyNothingIsSaved(run *schedule.DailyRun, switches saves.Switches) string {
	if !savesWhatChanged(run, switches) {
		return dailyRunOlderProgram
	}
	if dir := stateDirInCommand(run); dir != "" && !canBeMade(dir) {
		return dailyRunNoFolder
	}
	return ""
}

// dailyRunState asks the system. cfg has the daily check of this state folder.
func dailyRunState(ctx context.Context, switches saves.Switches, cfg *schedule.Config) DailyRunState {
	reg := scheduleRegistrarFn()
	run, err := registeredRun(ctx, reg)
	switch {
	case err != nil && ctx.Err() != nil:
		return noDailyRun(err)
	case run != nil && run.Idle && (switches.On() || cfg.Enabled):
		return DailyRunState{Reason: dailyRunIdle, Remedy: cmp.Or(run.Remedy, "Run 'endstate schedule set --save-changes on'.")}
	case run != nil && run.Idle:
		return DailyRunState{}
	case run != nil && switches.On() && whyNothingIsSaved(run, switches) != "":
		return DailyRunState{Reason: whyNothingIsSaved(run, switches), Remedy: "Run 'endstate schedule set --save-changes on' with the newest Endstate."}
	case run != nil:
		return DailyRunState{Registered: true, Interval: run.Interval}
	case !switches.On() && !cfg.Enabled:
		return DailyRunState{} // nobody wants one
	}
	if _, refusal := ownProgram(); refusal != nil {
		return *refusal
	}
	if err != nil {
		return noDailyRun(err)
	}
	if availability := reg.Availability(ctx, cfg); !availability.Supported {
		return DailyRunState{Reason: availability.Reason, Remedy: availability.Remedy}
	}
	remedy := "Run 'endstate saves refresh'. It registers the daily run again."
	if !switches.On() {
		remedy = "Run 'endstate schedule enable' for the same check. It registers the daily run again."
	}
	return DailyRunState{Reason: dailyRunMissing, Remedy: remedy}
}

// dailyRunLocks keeps other commands and the daily run itself away from the registration in stateDir.
func dailyRunLocks(ctx context.Context, stateDir string) (release func(), err error) {
	lock := flock.New(filepath.Join(stateDir, "schedule", "run.lock"))
	if err = os.MkdirAll(filepath.Dir(lock.Path()), 0o755); err == nil {
		_, err = lock.TryLockContext(ctx, 250*time.Millisecond)
	}
	if err != nil {
		return nil, &schedule.RegistrationError{Phase: "lock", Reason: "LOCK_FAILED", Detail: err.Error()}
	}
	return func() { _ = lock.Unlock() }, nil
}

// keepDailyRun makes sure that the system starts a program that knows the switch. An existing daily run
// stays, or one with this program, with the conditions of today and with the same state folder, time and interval comes in its place. With
// onlyMissing it stays also when its program is older or somebody turned it off.
func keepDailyRun(flagRoot string, switches saves.Switches, onlyMissing bool) DailyRunState {
	ctx, cancel := context.WithTimeout(context.Background(), dailyRunWait)
	defer cancel()
	reg := scheduleRegistrarFn()
	switches = notesOfNow(switches)
	good := func(run *schedule.DailyRun) bool {
		return run != nil && (onlyMissing || !run.Idle && !run.SkipsDays() && savesWhatChanged(run, switches) && stateDirOf(run) != "")
	}
	there := func(run *schedule.DailyRun) DailyRunState {
		if !onlyMissing {
			noteDailyRun(stateDirOf(run), "")
		}
		return DailyRunState{Registered: true, Interval: run.Interval}
	}
	// A daily run that saves can be there although this command failed: the old one, or that of another command.
	failed := func(err error, run *schedule.DailyRun) DailyRunState {
		state := noDailyRun(err)
		if run = askAgain(reg, run); run != nil && !run.Idle && whyNothingIsSaved(run, switches) == "" {
			state.Registered, state.Interval = true, run.Interval
		}
		return state
	}
	run, err := registeredRun(ctx, reg)
	if good(run) {
		return there(run)
	}
	program, refusal := ownProgram()
	if refusal != nil {
		return *refusal
	}
	if err != nil {
		return noDailyRun(err)
	}
	unlock, err := reg.LockRegistration(ctx)
	if err != nil {
		return failed(err, run)
	}
	defer unlock()
	asked, err := registeredRun(ctx, reg) // another command can have been faster
	if err != nil {
		return failed(err, run)
	}
	if run = asked; good(run) {
		return there(run)
	}

	stateDir := cmp.Or(switches.StateRoot, scheduleStateDir(flagRoot))
	if run != nil {
		stateDir = stateDirFor(run, switches, flagRoot)
	}
	release, err := dailyRunLocks(ctx, stateDir)
	if err != nil {
		return failed(err, run)
	}
	defer release()
	path := schedule.ConfigPath(stateDir)
	cfg, err := schedule.ReadConfig(path)
	if err != nil {
		return failed(&schedule.RegistrationError{Reason: "CONFIG_READ_FAILED"}, run)
	}
	before := *cfg
	if availability := reg.Availability(ctx, cfg); !availability.Supported {
		return failed(&schedule.RegistrationError{Reason: availability.Reason, Remedy: availability.Remedy}, run)
	}
	root := scheduleRoot(flagRoot)
	if run != nil {
		cfg.Interval, cfg.Time = run.Interval, cmp.Or(run.Time, cfg.Time)
		if stateDir == stateDirOf(run) { // settings with the root of another engine would lock this one out
			root = cmp.Or(rootOfRun(run), root)
		}
	}
	if !isFolder(cfg.Root) {
		takeOver(cfg, root)
	}
	adoptUnits(cfg, run, root)
	cfg.Interval, cfg.Time = cmp.Or(cfg.Interval, "daily"), cmp.Or(cfg.Time, "09:00")
	cfg.TaskName, cfg.RegisteredAt = schedule.TaskName, schedule.NowUTC()
	if cfg.StateRoot, err = stateRootFor(program, cfg.Root, stateDir, flagRoot); err != nil {
		return failed(err, run)
	}
	intent := schedule.Intent{
		Executable: program, Args: schedule.RunArgs(cfg.Root, cfg.StateRoot), Root: cfg.Root, Manifest: cfg.Manifest,
		Interval: cfg.Interval, Time: cfg.Time, KeepCheck: true,
	}
	if err := reg.Enable(ctx, intent, cfg, func() error { return scheduleWriteConfigFn(path, cfg) }); err != nil {
		if cfg.Registration == nil { // systemd keeps what it did so far, for the next try
			_ = scheduleWriteConfigFn(path, &before)
		}
		return failed(err, run)
	}
	noteDailyRun(stateDir, program)
	return DailyRunState{Registered: true, Interval: cfg.Interval}
}

// stateRootFor is the value of --state-root with which a daily run finds stateDir, or empty when it does
// so by itself.
func stateRootFor(program, root, stateDir, flagRoot string) (string, error) {
	if stateDir == scheduleStateDir(flagRoot) {
		if baked, err := scheduleStateRootToBake(flagRoot); baked != "" || err != nil {
			return baked, err
		}
	}
	if config.StateRootOfRun(program, root) == stateDir {
		return "", nil
	}
	return canonicalSchedulePath(stateDir)
}

// endDailyRun takes the daily run away, unless the daily check in its state folder is on. It decides which
// folder that is before a lock can make one.
func endDailyRun(flagRoot string, switches saves.Switches) DailyRunState {
	ctx, cancel := context.WithTimeout(context.Background(), dailyRunWait)
	defer cancel()
	reg := scheduleRegistrarFn()
	switches = notesOfNow(switches)
	run, err := registeredRun(ctx, reg)
	if err != nil {
		return noDailyRun(err)
	}
	if run == nil {
		return DailyRunState{}
	}
	failed := func(err error) DailyRunState {
		state := noDailyRun(err)
		if run = askAgain(reg, run); run != nil && !run.Idle {
			state.Registered, state.Interval = true, run.Interval
		}
		return state
	}
	unlock, err := reg.LockRegistration(ctx)
	if err != nil {
		return failed(err)
	}
	defer unlock()
	stateDir, theirs := stateDirFor(run, switches, flagRoot), stateDirOf(run)
	known := theirs != ""
	if _, err := os.Stat(schedule.ConfigPath(theirs)); err != nil {
		known = false // a daily run makes its folder again when that was gone, and then no settings are in it
	}
	release, err := dailyRunLocks(ctx, stateDir)
	if err != nil {
		return failed(err)
	}
	defer release()
	path := schedule.ConfigPath(stateDir)
	cfg, err := schedule.ReadConfig(path)
	if err != nil {
		return failed(&schedule.RegistrationError{Reason: "CONFIG_READ_FAILED"})
	}
	own, err := schedule.ReadConfig(schedule.ConfigPath(scheduleStateDir(flagRoot)))
	if err != nil {
		own = &schedule.Config{Enabled: true}
	}
	// When nobody can say whose daily run it is, the check of this client can be its work too.
	if cfg.Enabled || !known && own.Enabled {
		return dailyRunState(ctx, switches, own)
	}
	adoptUnits(cfg, run, scheduleRoot(flagRoot))
	if availability := reg.Availability(ctx, cfg); !availability.Supported {
		return failed(&schedule.RegistrationError{Reason: availability.Reason})
	}
	if err := reg.Disable(ctx, cfg, func() error { return scheduleWriteConfigFn(path, cfg) }); err != nil {
		return failed(err)
	}
	return DailyRunState{}
}

// scheduledRunIsDue says that no run came to its end since the last planned time. Without a run at all, the time
// counts from the registration, so a daily run that somebody just turned on waits for its time. What nobody can read
// makes a run due: one too many changes nothing, and one too few loses a day.
func scheduledRunIsDue(stateDir string, now time.Time) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run, err := scheduleRegistrarFn().Registered(ctx)
	if err != nil || run == nil {
		return true
	}
	planned, ok := run.LastPlanned(now.Add(time.Minute)) // the system can be a moment early
	if !ok {
		return true
	}
	since := ""
	if last, err := schedule.ReadLastRun(schedule.LastRunPath(stateDir)); err != nil || last != nil && last.Status == "running" {
		return true
	} else if last != nil {
		since = last.TimestampUTC
	} else if cfg, err := schedule.ReadConfig(schedule.ConfigPath(stateDir)); err == nil {
		since = cfg.RegisteredAt
	}
	at, err := time.Parse(time.RFC3339, since)
	return err != nil || at.Before(planned) || at.After(now.Add(24*time.Hour)) // the clock was wrong then
}

// saveByTheDailyRun is "Save what changed" without Winget and without the internet.
func saveByTheDailyRun() *schedule.LastRunSave {
	answer, err := RunSaves(SavesFlags{Subcommand: "refresh", LocalOnly: true})
	if err != nil {
		return &schedule.LastRunSave{Status: "failed", Reason: dailySaveReason(err)}
	}
	look := answer.(*SavesRefresh)
	save := &schedule.LastRunSave{Status: look.Status}
	if look.Save != nil {
		save.ID = look.Save.ID
		save.Likenesses = likenesses(look.Save.Changes)
	}
	return save
}

func dailySaveReason(err *envelope.Error) string {
	switch err.Code {
	case envelope.ErrManifestParseError:
		return "saves_damaged"
	case envelope.ErrSchemaIncompatible:
		return "saves_newer"
	case envelope.ErrManifestWriteFailed:
		if detail, ok := err.Detail.(map[string]string); ok {
			return detail["reason"]
		}
		return "write_failed"
	}
	return "apps_not_read"
}
