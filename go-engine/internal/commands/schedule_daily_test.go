// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

// scheduler is the scheduler of an invented system, which has at most one daily run.
type scheduler interface {
	schedule.Registrar
	command() []string // of the daily run, or nil
	remove()           // somebody deletes the daily run beside Endstate
	turnOff()          // somebody stops it there
}

// taskScheduler works as the one of Windows: one task, whichever state folder made it.
type taskScheduler struct {
	task *schedule.DailyRun
	err  error // of each change
}

func (s *taskScheduler) command() []string {
	if s.task == nil {
		return nil
	}
	return s.task.Command
}
func (s *taskScheduler) remove()  { s.task = nil }
func (s *taskScheduler) turnOff() { s.task.Idle = true }
func (s *taskScheduler) Availability(context.Context, *schedule.Config) schedule.Availability {
	return schedule.Availability{Supported: true, Backend: "windows-task-scheduler"}
}
func (s *taskScheduler) LockRegistration(context.Context) (func(), error) { return func() {}, nil }
func (s *taskScheduler) Enable(_ context.Context, intent schedule.Intent, cfg *schedule.Config, save func() error) error {
	if !intent.KeepCheck {
		cfg.Enabled = true
	}
	if err := errors.Join(save(), s.err); err != nil {
		return err
	}
	s.task = &schedule.DailyRun{Command: append([]string{intent.Executable}, intent.Args...), Interval: intent.Interval, Time: intent.Time}
	return nil
}
func (s *taskScheduler) Disable(_ context.Context, cfg *schedule.Config, save func() error) error {
	cfg.Enabled = false
	if err := errors.Join(save(), s.err); err != nil {
		return err
	}
	s.task = nil
	return nil
}
func (s *taskScheduler) Inspect(context.Context, *schedule.Config) schedule.Observation {
	return schedule.Observation{Availability: s.Availability(context.Background(), nil), StateReason: "NATIVE_STATE_UNKNOWN"}
}
func (s *taskScheduler) Registered(context.Context) (*schedule.DailyRun, error) { return s.task, nil }

// schedulers are the systems that each test of the daily run goes through.
var schedulers = map[string]func(*testing.T) scheduler{
	"tasks": func(*testing.T) scheduler { return &taskScheduler{} },
}

// dailyPC is a computer with a scheduler and two clients of Endstate: the app has a state folder of its
// own, and the terminal the usual one.
type dailyPC struct {
	*testing.T
	scheduler
	root, own, older string // the engine, this program, and one that does not know the switch
	folder           string // the state folder of this client
}

func onEachScheduler(t *testing.T, test func(*dailyPC)) {
	for name, system := range schedulers {
		t.Run(name, func(t *testing.T) {
			ownUserDir(t)
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			c := &dailyPC{T: t, scheduler: system(t), root: root}
			withStateRoot(t, c.root)
			t.Setenv("ENDSTATE_STATE_ROOT", "")
			c.own, c.older = c.program("new engine"), c.program("old engine")
			registrar, supported, own := scheduleRegistrarFn, scheduleRunSupportedFn, scheduleExecutableFn
			t.Cleanup(func() { scheduleRegistrarFn, scheduleRunSupportedFn, scheduleExecutableFn = registrar, supported, own })
			scheduleRegistrarFn = func() schedule.Registrar { return c.scheduler }
			scheduleRunSupportedFn = func() bool { return true }
			scheduleExecutableFn = func() (string, error) { return c.own, nil }
			c.terminal()
			test(c)
		})
	}
}

func (c *dailyPC) program(name string) string {
	path := filepath.Join(c.TempDir(), name, "endstate")
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte("#!/bin/sh\ntouch \"$0.started\"\n"), 0o755)); err != nil {
		c.Fatal(err)
	}
	c.Cleanup(func() {
		if _, err := os.Stat(path + ".started"); err == nil {
			c.Errorf("somebody started %s", path)
		}
	})
	return path
}

func (c *dailyPC) terminal() {
	c.Setenv("ENDSTATE_STATE_ROOT", "")
	c.folder = filepath.Join(c.root, "state")
}

func (c *dailyPC) app() {
	c.folder = filepath.Join(c.root, "app state")
	c.Setenv("ENDSTATE_STATE_ROOT", c.folder)
}

func (c *dailyPC) set(value string) DailyRunState {
	c.Helper()
	answer, err := RunSchedule(ScheduleFlags{Subcommand: "set", SaveChanges: value})
	if err != nil {
		c.Fatalf("set %s: %+v", value, err)
	}
	result := answer.(*ScheduleSetData)
	status := c.status()
	if result.SaveChanges != (value == "on") || status.SaveChanges == nil || *status.SaveChanges != result.SaveChanges {
		c.Errorf("set %s: %+v, and the status says %v", value, result, status.SaveChanges)
	}
	if result.Daily.Registered != status.Daily.Registered || result.Daily.Interval != status.Daily.Interval && result.Daily.Registered {
		c.Errorf("set %s says %+v, and the status %+v", value, result.Daily, status.Daily)
	}
	return result.Daily
}

func (c *dailyPC) status() *ScheduleStatusData {
	c.Helper()
	answer, err := RunSchedule(ScheduleFlags{Subcommand: "status"})
	if err != nil {
		c.Fatalf("status: %+v", err)
	}
	return answer.(*ScheduleStatusData)
}

func (c *dailyPC) check(interval string, autoPush bool) {
	c.Helper()
	file := filepath.Join(c.root, "example.jsonc")
	if err := os.WriteFile(file, []byte(`{"version": 1, "name": "example", "apps": []}`), 0o600); err != nil {
		c.Fatal(err)
	}
	if _, err := RunSchedule(ScheduleFlags{Subcommand: "enable", Manifest: file, Interval: interval, Time: "18:30", AutoPush: autoPush}); err != nil {
		c.Fatalf("enable: %+v", err)
	}
}

// olderCheck is the check of an engine that does not know the switch, and that notes nothing for it.
func (c *dailyPC) olderCheck(interval string) {
	c.Helper()
	own := c.own
	c.own = c.older
	c.check(interval, true)
	c.own = own
	if err := keptSavesFn().SetSwitches(saves.Switches{}); err != nil {
		c.Fatal(err)
	}
}

func (c *dailyPC) config(folder string) schedule.Config {
	c.Helper()
	cfg, err := schedule.ReadConfig(schedule.ConfigPath(folder))
	if err != nil {
		c.Fatal(err)
	}
	return *cfg
}

func (c *dailyPC) stored() string {
	c.Helper()
	switches, err := keptSavesFn().Switches()
	if err != nil {
		c.Fatal(err)
	}
	return switches.StateRoot
}

// wantRun compares the daily run of the system: its program and its state folder.
func (c *dailyPC) wantRun(program, folder string) {
	c.Helper()
	run, err := c.Registered(context.Background())
	if err != nil {
		c.Fatal(err)
	}
	if program == "" {
		if run != nil {
			c.Errorf("the system still has %q", run.Command)
		}
		return
	}
	if run == nil || run.Command[0] != program || stateDirOf(run) != folder {
		c.Fatalf("the system has %+v, want %s with the state in %s", run, program, folder)
	}
	if want := []string{"schedule", "run", "--root"}; !slices.Equal(run.Command[1:4], want) {
		c.Errorf("the command is %q", run.Command)
	}
}

func TestTheSwitchKeepsADailyRun(t *testing.T) {
	on := DailyRunState{Registered: true, Interval: "daily"}
	onEachScheduler(t, func(c *dailyPC) {
		if status := c.status(); status.SaveChanges != nil || status.Daily != (DailyRunState{}) {
			t.Errorf("nobody chose: %+v, %+v", status.SaveChanges, status.Daily)
		}
		c.app()
		app := c.folder
		if daily := c.set("on"); daily != on {
			c.Errorf("on = %+v", daily)
		}
		c.wantRun(c.own, app)
		if cfg := c.config(app); cfg.Enabled || cfg.Time != "09:00" || cfg.Interval != "daily" || c.stored() != app {
			c.Errorf("the check is on, or the run is another one: %+v, stored %q", cfg, c.stored())
		}
		if status := c.status(); status.Enabled || status.Registration.StateReason != "" && status.Registration.StateReason != "NATIVE_STATE_UNKNOWN" {
			c.Errorf("the status names a fault: %+v", status.Registration)
		}
		command := c.command()
		if daily := c.set("on"); daily != on || !slices.Equal(c.command(), command) {
			c.Errorf("on again = %+v, %q", daily, c.command())
		}

		// The other client finds the same daily run, and ends it.
		c.terminal()
		lastRun := &schedule.LastRun{Status: "completed", Save: &schedule.LastRunSave{Status: refreshSaved}}
		if err := schedule.WriteLastRun(schedule.LastRunPath(app), lastRun); err != nil {
			c.Fatal(err)
		}
		status := c.status()
		if status.Daily != on || status.LastRun == nil || status.LastRun.Save == nil || status.Registration.StateDetail != "" {
			c.Errorf("the other client says %+v, last run %+v, %+v", status.Daily, status.LastRun, status.Registration)
		}
		if daily := c.set("off"); daily != (DailyRunState{}) {
			c.Errorf("off = %+v", daily)
		}
		c.wantRun("", "")
		if daily := c.set("off"); daily != (DailyRunState{}) {
			c.Errorf("off again = %+v", daily)
		}
	})
}

func TestTheSwitchLeavesTheCheckAlone(t *testing.T) {
	onEachScheduler(t, func(c *dailyPC) {
		c.check("weekly", true)
		if err := keptSavesFn().SetSwitches(saves.Switches{}); err != nil { // an older engine writes no folder
			c.Fatal(err)
		}
		terminal, before, command := c.folder, c.config(c.folder), c.command()
		c.app()
		if daily := c.set("on"); daily != (DailyRunState{Registered: true, Interval: "weekly"}) {
			c.Errorf("on = %+v", daily)
		}
		if !slices.Equal(c.command(), command) || !reflect.DeepEqual(c.config(terminal), before) || c.stored() != terminal {
			c.Errorf("the check changed: %q, %+v, stored %q", c.command(), c.config(terminal), c.stored())
		}
		if daily := c.set("off"); daily != (DailyRunState{Registered: true, Interval: "weekly"}) {
			c.Errorf("off = %+v", daily)
		}
		if !slices.Equal(c.command(), command) || !reflect.DeepEqual(c.config(terminal), before) {
			c.Errorf("the check changed: %q, %+v", c.command(), c.config(terminal))
		}

		// The end of the check does not end the saves, and the end of both ends the daily run.
		c.set("on")
		c.terminal()
		if _, err := RunSchedule(ScheduleFlags{Subcommand: "disable"}); err != nil {
			c.Fatalf("disable: %+v", err)
		}
		before.Enabled = false
		if status := c.status(); status.Enabled || !status.Daily.Registered || !slices.Equal(c.command(), command) || !reflect.DeepEqual(c.config(terminal), before) {
			c.Errorf("after disable: %+v, %q", status, c.command())
		}
		c.app()
		c.set("off")
		c.wantRun("", "")

		// Without the switch, disable is what it was.
		c.terminal()
		c.check("", false)
		if _, err := RunSchedule(ScheduleFlags{Subcommand: "disable"}); err != nil {
			c.Fatalf("disable: %+v", err)
		}
		c.wantRun("", "")
	})
}

func TestTheCheckComesAfterTheSwitch(t *testing.T) {
	onEachScheduler(t, func(c *dailyPC) {
		c.app()
		c.set("on")
		c.terminal()
		c.check("", false)
		if cfg := c.config(c.folder); !cfg.Enabled || c.stored() != c.folder {
			c.Errorf("%+v, stored %q", cfg, c.stored())
		}
		c.wantRun(c.own, c.folder)
		c.app()
		if status := c.status(); !status.Daily.Registered || status.Registration.StateDetail != "" {
			c.Errorf("the app says %+v, %+v", status.Daily, status.Registration)
		}
		if daily := c.set("off"); !daily.Registered {
			c.Errorf("off ended the check: %+v", daily)
		}
	})
}

func TestTheDailyRunOfAnOlderEngine(t *testing.T) {
	onEachScheduler(t, func(c *dailyPC) {
		c.olderCheck("weekly")
		terminal, before := c.folder, c.config(c.folder)
		without := before
		without.Interval = "" // the system knows it
		if err := schedule.WriteConfig(schedule.ConfigPath(terminal), &without); err != nil {
			c.Fatal(err)
		}
		on := true
		if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
			c.Fatal(err)
		}
		if daily := c.status().Daily; daily.Registered || daily.Reason != dailyRunOlderProgram || daily.Remedy == "" {
			c.Errorf("the daily run saves nothing, and the status says %+v", daily)
		}
		c.app()
		if daily := c.set("on"); daily != (DailyRunState{Registered: true, Interval: "weekly"}) {
			c.Errorf("on = %+v", daily)
		}
		c.wantRun(c.own, terminal)
		cfg := c.config(terminal)
		cfg.Registration, before.Registration, cfg.RegisteredAt, cfg.Interval = nil, nil, before.RegisteredAt, before.Interval
		if !reflect.DeepEqual(cfg, before) {
			c.Errorf("the check is %+v\nand was      %+v", cfg, before)
		}
	})
}

func TestADailyRunThatDisappeared(t *testing.T) {
	onEachScheduler(t, func(c *dailyPC) {
		c.check("weekly", false)
		folder := c.folder
		c.set("on")
		c.remove()
		if daily := c.status().Daily; daily.Registered || daily.Reason != dailyRunMissing || daily.Remedy == "" {
			c.Errorf("the status says %+v", daily)
		}
		c.app()
		refresh := func(flags SavesFlags) {
			flags.Subcommand = "refresh"
			withPackageManagerLock(c.T, filepath.Join(c.TempDir(), "package-managers.lock"))
			host := hostOSFn
			defer func() { hostOSFn = host }()
			hostOSFn = func() string { return "windows" }
			if _, err := RunSaves(flags); err != nil {
				c.Fatalf("refresh: %+v", err)
			}
		}
		refresh(SavesFlags{LocalOnly: true})
		c.wantRun("", "")
		refresh(SavesFlags{})
		c.wantRun(c.own, folder)
		if cfg := c.config(folder); !cfg.Enabled || cfg.Interval != "weekly" || cfg.Time != "18:30" {
			c.Errorf("%+v", cfg)
		}
		c.remove()
		c.set("off")
		refresh(SavesFlags{})
		c.wantRun("", "")

		// Another client brings it back with the state folder that it had.
		app := c.folder
		if err := keptSavesFn().SetSwitches(saves.Switches{}); err != nil {
			c.Fatal(err)
		}
		c.set("on")
		c.remove()
		c.terminal()
		refresh(SavesFlags{})
		c.wantRun(c.own, app)
	})
}

// Somebody turned the daily run off beside Endstate. Only the switch turns it on again.
func TestADailyRunThatIsTurnedOff(t *testing.T) {
	onEachScheduler(t, func(c *dailyPC) {
		c.set("on")
		c.turnOff()
		if daily := c.status().Daily; daily.Registered || daily.Reason != dailyRunIdle || daily.Remedy == "" {
			c.Errorf("the status says %+v", daily)
		}
		keepDailyRun("", saves.Switches{}, true)
		if daily := c.status().Daily; daily.Registered {
			c.Errorf("Endstate turned it on: %+v", daily)
		}
		if mac, is := c.scheduler.(macScheduler); is {
			for _, before := range []string{"on", "off"} {
				c.set(before)
				if daily := c.set("on"); daily.Registered || daily.Reason != dailyRunIdle || !strings.Contains(daily.Remedy, "System Settings") || daily != c.status().Daily {
					c.Errorf("only macOS can allow it, and on after %s = %+v", before, daily)
				}
			}
			mac.allow()
			if daily := c.status().Daily; !daily.Registered {
				c.Errorf("allowed again, and the status says %+v", daily)
			}
		}
		if daily := c.set("on"); !daily.Registered {
			c.Errorf("on = %+v", daily)
		}
		c.turnOff()
		c.set("off")
		c.wantRun("", "")
	})
}

func TestTheSystemRefusesADailyRun(t *testing.T) {
	c := &dailyPC{}
	system := &taskScheduler{err: &schedule.RegistrationError{Phase: "enable", Reason: "NATIVE_OPERATION_FAILED"}}
	before := schedulers
	defer func() { schedulers = before }()
	schedulers = map[string]func(*testing.T) scheduler{"tasks": func(*testing.T) scheduler { return system }}
	onEachScheduler(t, func(now *dailyPC) {
		c = now
		if daily := c.set("on"); daily.Registered || daily.Reason != "NATIVE_OPERATION_FAILED" {
			c.Errorf("on = %+v", daily)
		}
		if cfg := c.config(c.folder); cfg.Enabled || cfg.RegisteredAt != "" {
			c.Errorf("the config says %+v", cfg)
		}
		system.err = nil
		c.set("on")
		system.err = errors.New("no")
		if daily := c.set("off"); !daily.Registered || daily.Reason == "" {
			c.Errorf("off = %+v", daily)
		}
		system.err = nil
		if daily := c.set("off"); daily != (DailyRunState{}) {
			c.Errorf("off = %+v", daily)
		}

		// The new program cannot come in: the old daily run stays, and the answer says that it saves nothing.
		c.olderCheck("")
		system.err = &schedule.RegistrationError{Phase: "enable", Reason: "NATIVE_OPERATION_FAILED"}
		if daily := c.set("on"); daily.Registered || daily.Reason != "NATIVE_OPERATION_FAILED" {
			c.Errorf("on = %+v", daily)
		}
		c.wantRun(c.older, c.folder)
		if cfg := c.config(c.folder); !cfg.Enabled {
			c.Errorf("the check went off: %+v", cfg)
		}
	})
}

// Somebody has a task of their own with the name of the one of Endstate. Nobody starts it, changes it or
// deletes it, and each answer says why there is no daily run.
func TestATaskOfSomebodyElse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the scheduler is a shell script")
	}
	bin := t.TempDir()
	task, changed := filepath.Join(bin, "task.xml"), filepath.Join(bin, "changed")
	script := `#!/bin/sh
[ "$1" = /Query ] || { echo "$*" >>'` + changed + `'; exit; }
if [ "$2" = /FO ]; then printf '"\\Endstate\\DriftCheck","N/A","Ready"\n'; else cat '` + task + `'; fi
`
	if err := os.WriteFile(filepath.Join(bin, "schtasks"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	exec := func(command, arguments string) string {
		return "<Exec><Command>" + command + "</Command><Arguments>" + arguments + "</Arguments></Exec>"
	}
	daily := `schedule run --root C:\root --json`
	for name, test := range map[string]struct{ actions, reason string }{
		"a script":       {exec("powershell.exe", `-File C:\scripts\mine.ps1`), "OWNERSHIP_CONFLICT"},
		"another option": {exec(`C:\Endstate\endstate.exe`, daily+" --events jsonl"), "OWNERSHIP_CONFLICT"},
		"two actions":    {exec(`C:\Endstate\endstate.exe`, daily) + exec("mine.exe", ""), "OWNERSHIP_CONFLICT"},
		"damaged":        {exec(`C:\Endstate\endstate.exe`, daily) + "<Exec>", "INSPECTION_FAILED"},
	} {
		before := schedulers
		defer func() { schedulers = before }()
		schedulers = map[string]func(*testing.T) scheduler{name: func(*testing.T) scheduler { return &taskScheduler{} }}
		if err := os.WriteFile(task, []byte("<Task><Actions>"+test.actions+"</Actions></Task>"), 0o600); err != nil {
			t.Fatal(err)
		}
		onEachScheduler(t, func(c *dailyPC) {
			scheduleRegistrarFn = func() schedule.Registrar { return &schedule.SchtasksRegistrar{} }
			no := func(what string, daily DailyRunState) {
				if daily.Registered || daily.Reason != test.reason || (daily.Remedy == "") != (test.reason == "INSPECTION_FAILED") {
					c.Errorf("%s = %+v", what, daily)
				}
			}
			no("on", c.set("on"))
			no("the status", c.status().Daily)
			switches, _ := keptSavesFn().Switches()
			no("a look", keepDailyRun("", switches, true))
			file := filepath.Join(c.root, "example.jsonc")
			if err := os.WriteFile(file, []byte(`{"version": 1, "name": "example", "apps": []}`), 0o600); err != nil {
				c.Fatal(err)
			}
			refused := func(command string, err *envelope.Error) {
				if err == nil || err.Code != envelope.ErrTaskRegistrationFailed || err.Detail.(map[string]string)["reason"] != test.reason ||
					strings.Contains(err.Remediation, "Task Scheduler") != (test.reason == "OWNERSHIP_CONFLICT") {
					c.Errorf("%s: %+v", command, err)
				}
			}
			_, failure := RunSchedule(ScheduleFlags{Subcommand: "enable", Manifest: file})
			refused("enable", failure)
			answer, failure := RunSchedule(ScheduleFlags{Subcommand: "set", SaveChanges: "off"})
			if failure != nil {
				c.Fatal(failure)
			}
			no("off", answer.(*ScheduleSetData).Daily)
			_, failure = RunSchedule(ScheduleFlags{Subcommand: "disable"})
			refused("disable", failure)
			if cfg := c.config(c.folder); cfg.Enabled || cfg.RegisteredAt != "" {
				c.Errorf("the config says %+v", cfg)
			}
			if calls, err := os.ReadFile(changed); err == nil {
				c.Errorf("the task was changed: %s", calls)
			}
		})
	}
}

// slowScheduler is a system that does not answer.
type slowScheduler struct{ taskScheduler }

func (s *slowScheduler) Registered(ctx context.Context) (*schedule.DailyRun, error) {
	<-ctx.Done()
	return nil, &schedule.RegistrationError{Phase: "inspect", Reason: "INSPECTION_FAILED", Detail: "signal: killed"}
}

// Without an answer in time, nobody knows whether there is a daily run, and the status says so.
func TestAnAnswerThatDoesNotCome(t *testing.T) {
	wait, status := dailyRunWait, scheduleStatusWait
	defer func() { dailyRunWait, scheduleStatusWait = wait, status }()
	onEachScheduler(t, func(c *dailyPC) {
		notKnown := func(what string, daily DailyRunState) {
			text, err := json.Marshal(daily)
			if daily.Reason != "NOT_KNOWN" || err != nil || strings.Contains(string(text), "registered") || !strings.Contains(string(text), `"reason":"NOT_KNOWN"`) {
				c.Errorf("%s: %s, %v", what, text, err)
			}
		}
		set := func(value string) DailyRunState {
			answer, err := RunSchedule(ScheduleFlags{Subcommand: "set", SaveChanges: value})
			if err != nil {
				c.Fatal(err)
			}
			return answer.(*ScheduleSetData).Daily
		}
		scheduleRegistrarFn = func() schedule.Registrar { return &slowScheduler{} }
		dailyRunWait, scheduleStatusWait = 30*time.Millisecond, 30*time.Millisecond
		notKnown("the status, and nobody wants a daily run", c.status().Daily)
		notKnown("on", set("on"))
		notKnown("the status", c.status().Daily)
		notKnown("off", set("off"))
	})
	text, err := json.Marshal(ScheduleSetData{Daily: DailyRunState{}})
	if err != nil || string(text) != `{"saveChanges":false,"daily":{"registered":false}}` {
		t.Errorf("%s, %v", text, err)
	}
}

func TestScheduleSetNeedsAValue(t *testing.T) {
	ownUserDir(t)
	supported := scheduleRunSupportedFn
	defer func() { scheduleRunSupportedFn = supported }()
	scheduleRunSupportedFn = func() bool { return true }
	for _, value := range []string{"", "ON", "--json"} {
		if _, err := RunSchedule(ScheduleFlags{Subcommand: "set", SaveChanges: value}); err == nil || err.Code != envelope.ErrManifestValidationError {
			t.Errorf("%q: %+v", value, err)
		}
	}
	if switches, err := keptSavesFn().Switches(); err != nil || switches != (saves.Switches{}) {
		t.Errorf("%+v, %v", switches, err)
	}
	scheduleRunSupportedFn = func() bool { return false }
	if _, err := RunSchedule(ScheduleFlags{Subcommand: "set", SaveChanges: "on"}); err == nil || err.Code != envelope.ErrNotSupported {
		t.Errorf("%+v", err)
	}
}

// The daily run saves first and checks then, and none of the two stops the other.
func TestTheDailyRunSaves(t *testing.T) {
	paint := winApp("winget", "Paint", "3.1")
	c := newPC(t, paint)
	root := t.TempDir()
	withStateRoot(t, root)
	t.Setenv("ENDSTATE_STATE_ROOT", "")
	c.byHand(nil)
	c.switchOn(true)
	verify, supported := scheduleVerifyFn, scheduleRunSupportedFn
	t.Cleanup(func() { scheduleVerifyFn, scheduleRunSupportedFn = verify, supported })
	scheduleRunSupportedFn = func() bool { return true }
	var checked []string
	var failure *envelope.Error
	scheduleVerifyFn = func(flags VerifyFlags) (interface{}, *envelope.Error) {
		checked = append(checked, c.has()[0])
		return &VerifyResult{}, failure
	}
	path := schedule.ConfigPath(filepath.Join(root, "state"))
	queue := []schedule.PendingUpload{{Artifact: filepath.Join(root, "state", "gone.endstate"), SHA256: "ab"}}
	write := func(enabled bool) string {
		if err := schedule.WriteConfig(path, &schedule.Config{SchemaVersion: "1.0", Enabled: enabled, PendingUploads: queue}); err != nil {
			t.Fatal(err)
		}
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	run := func() (*schedule.LastRun, *envelope.Error) {
		t.Helper()
		asked := c.asked
		answer, err := RunSchedule(ScheduleFlags{Subcommand: "run"})
		if c.asked != asked {
			t.Error("the daily run asked a package manager")
		}
		last, readErr := schedule.ReadLastRun(schedule.LastRunPath(filepath.Join(root, "state")))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err == nil {
			if data := answer.(*ScheduleRunData); !reflect.DeepEqual(data.Save, last.Save) || !reflect.DeepEqual(data.Verify, last.Verify) {
				t.Errorf("the answer is %+v, and the last run %+v", data, last)
			}
		}
		c.later()
		return last, err
	}

	// Only the switch: no check, and the queue of uploads stays as it is.
	config := write(false)
	paint.version = "3.2"
	last, err := run()
	if err != nil || last.Status != "completed" || last.Verify != nil || last.Save == nil || last.Save.Status != refreshSaved || last.Save.ID != c.list().Newest.ID {
		t.Errorf("%+v, %+v, save %+v", err, last, last.Save)
	}
	c.wantApps("the save", c.has(), "winget Example.Paint 3.2")
	if now, _ := os.ReadFile(path); string(now) != config || len(checked) > 0 {
		t.Errorf("the check worked: %q, config %s", checked, now)
	}
	if last, _ = run(); last.Save.Status != refreshUnchanged || last.Save.ID != "" {
		t.Errorf("the next day: %+v", last.Save)
	}

	// Both: the check sees the new save.
	write(true)
	paint.version = "3.3"
	if last, err = run(); err != nil || last.Verify == nil || last.Save.Status != refreshSaved || !slices.Equal(checked, []string{"winget Example.Paint 3.3"}) {
		t.Errorf("%+v, %+v, save %+v, checked with %q", err, last, last.Save, checked)
	}
	failure = envelope.NewError(envelope.ErrManifestNotFound, "There is no such manifest.")
	paint.version = "3.4"
	if last, err = run(); err == nil || last.Status != "failed" || last.Error.Code != string(envelope.ErrManifestNotFound) || last.Save.Status != refreshSaved {
		t.Errorf("the check failed: %+v, %+v, save %+v", err, last, last.Save)
	}
	failure = nil
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	paint.version = "3.5"
	if last, err = run(); err == nil || last.Save.Status != refreshSaved {
		t.Errorf("a damaged config: %+v, save %+v", err, last.Save)
	}

	// The save fails, and the check goes on.
	write(true)
	scheduleVerifyFn = func(VerifyFlags) (interface{}, *envelope.Error) { return &VerifyResult{}, nil }
	index := filepath.Join(filepath.Dir(c.list().Newest.File), "index.json")
	good, readErr := os.ReadFile(index)
	if readErr != nil {
		t.Fatal(readErr)
	}
	for reason, text := range map[string]string{"saves_damaged": "{", "saves_newer": `{"schemaVersion": 99}`} {
		if err := os.WriteFile(index, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		last, err := run()
		if want := (schedule.LastRunSave{Status: "failed", Reason: reason}); err != nil || last.Status != "completed" || last.Verify == nil || !reflect.DeepEqual(*last.Save, want) {
			t.Errorf("%s: %+v, %+v, save %+v", reason, err, last, last.Save)
		}
	}
	if err := os.WriteFile(index, good, 0o600); err != nil {
		t.Fatal(err)
	}

	// Nobody wants anything: as before.
	write(false)
	c.switchOn(false)
	if last, err = run(); err == nil || err.Code != envelope.ErrScheduleDisabled || last.Save != nil {
		t.Errorf("both are off: %+v, %+v", err, last)
	}
	switches := filepath.Join(filepath.Dir(index), "switches.json")
	if err := errors.Join(os.Remove(switches), os.Mkdir(switches, 0o700)); err != nil {
		t.Fatal(err)
	}
	if last, err = run(); err != nil || last.Save == nil || last.Save.Status != "failed" || last.Save.Reason != "write_failed" {
		t.Errorf("nobody can read the switch: %+v, %+v, save %+v", err, last, last.Save)
	}
}

func TestReasonsOfADailySaveThatFailed(t *testing.T) {
	for want, err := range map[string]*envelope.Error{
		"write_failed":     saveNotWritten("write_failed", errors.New("no space")),
		"lock_unavailable": saveNotWritten("lock_unavailable", errors.New("no file")),
		"saves_damaged":    savesError(saves.ErrDamaged),
		"saves_newer":      savesError(saves.ErrNewer),
		"apps_not_read":    envelope.NewError(envelope.ErrCaptureFailed, "No source answers."),
	} {
		if got := dailySaveReason(err); got != want {
			t.Errorf("%s: %s, want %s", err.Code, got, want)
		}
	}
}

func TestTheSwitchDuringARun(t *testing.T) {
	wait := dailyRunWait
	defer func() { dailyRunWait = wait }()
	onEachScheduler(t, func(c *dailyPC) {
		dailyRunWait = 300 * time.Millisecond
		release, err := dailyRunLocks(context.Background(), c.folder)
		if err != nil {
			c.Fatal(err)
		}
		if daily := c.set("on"); daily.Registered || daily.Reason != "LOCK_FAILED" {
			c.Errorf("on = %+v", daily)
		}
		c.wantRun("", "")
		release()
		dailyRunWait = wait // it is also the time to read what the system has
		c.set("on")
		if release, err = dailyRunLocks(context.Background(), c.folder); err != nil {
			c.Fatal(err)
		}
		defer release()
		if daily := c.set("on"); daily != (DailyRunState{Registered: true, Interval: "daily"}) {
			c.Errorf("an existing daily run needs no lock: %+v", daily)
		}
		dailyRunWait = 300 * time.Millisecond
		if daily := c.set("off"); !daily.Registered || daily.Reason != "LOCK_FAILED" {
			c.Errorf("off = %+v", daily)
		}
	})
}

// windowsTasks puts a schtasks in front that has one task, in the file that it returns.
func windowsTasks(t *testing.T) (file string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the scheduler is a shell script")
	}
	bin := t.TempDir()
	file = filepath.Join(bin, "task.xml")
	script := `#!/bin/sh
case "$1 $2" in
"/Query /FO") [ -e "$TASK" ] && printf '"\\Endstate\\DriftCheck","N/A","Ready"\n'; exit 0 ;;
/Query*) cat "$TASK" ;;
/Create*) while [ $# -gt 1 ]; do [ "$1" = /XML ] && cp "$2" "$TASK"; shift; done ;;
/Delete*) rm "$TASK" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "schtasks"), []byte(strings.ReplaceAll(script, "$TASK", file)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return file
}

// onWindowsTasks gives the test the real registrar of Windows.
func onWindowsTasks(t *testing.T, test func(c *dailyPC, file string)) {
	file := windowsTasks(t)
	before := schedulers
	defer func() { schedulers = before }()
	schedulers = map[string]func(*testing.T) scheduler{"schtasks": func(*testing.T) scheduler { return &taskScheduler{} }}
	onEachScheduler(t, func(c *dailyPC) {
		scheduleRegistrarFn = func() schedule.Registrar { return &schedule.SchtasksRegistrar{} }
		c.own = `C:\Users\Ζωή\endstate.exe`
		test(c, file)
	})
}

// The person can change and end each daily run that an Endstate made, whatever is in its folders. After each
// command, the status says what the system has.
func TestEachOwnTaskObeys(t *testing.T) {
	onWindowsTasks(t, func(c *dailyPC, file string) {
		check := filepath.Join(c.root, "example.jsonc")
		if err := os.WriteFile(check, []byte(`{"version": 1, "name": "example", "apps": []}`), 0o600); err != nil {
			c.Fatal(err)
		}
		absent := check // nobody can make a folder in it, as on a drive that is not there
		there := func() bool { _, err := os.Stat(file); return err == nil }
		commands := map[string]struct {
			flags        ScheduleFlags
			check, saves bool // what is on afterwards, beside what was
			ends         bool
		}{
			"enable":  {flags: ScheduleFlags{Subcommand: "enable", Manifest: check}, check: true},
			"on":      {flags: ScheduleFlags{Subcommand: "set", SaveChanges: "on"}, saves: true},
			"off":     {flags: ScheduleFlags{Subcommand: "set", SaveChanges: "off"}, ends: true},
			"disable": {flags: ScheduleFlags{Subcommand: "disable"}, ends: true},
		}
		for _, program := range []string{`C:\Endstate\endstate.exe`, `C:\Users\Ζωή\endstate.exe`, `C:\Users\???\endstate.exe`, `C:\Users\Zwh\endstate.exe`} {
			for _, root := range []string{``, `.`, `C:/tools`, `E:\`, `C:\Users\???`, `C:\it is gone`, c.root} {
				for _, state := range []string{``, `state`, `D:\`, `C:\Users\???\state`, filepath.Join(absent, "state"), filepath.Join(c.root, "app state")} {
					for name, command := range commands {
						text := `<Task><Actions><Exec><Command>"` + program + `"</Command><Arguments>`
						for _, arg := range schedule.RunArgs(root, state) {
							text += `"` + strings.TrimSuffix(arg, `\`) + strings.Repeat(`\`, 2*(len(arg)-len(strings.TrimSuffix(arg, `\`)))) + `" `
						}
						text += `</Arguments></Exec></Actions></Task>`
						what := name + " with " + program + ", " + root + " and " + state
						if err := errors.Join(os.WriteFile(file, []byte(text), 0o600), os.RemoveAll(filepath.Join(c.root, "state")), keptSavesFn().SetSwitches(saves.Switches{}), os.MkdirAll(filepath.Join(c.root, "app state"), 0o755)); err != nil {
							c.Fatal(err)
						}
						answer, failure := RunSchedule(command.flags)
						if failure != nil {
							c.Fatalf("%s: %+v", what, failure)
						}
						if set, ok := answer.(*ScheduleSetData); ok && set.Daily.Reason != "" {
							c.Errorf("%s: %+v", what, set.Daily)
						}
						status := c.status()
						if status.Daily.Registered != there() || status.Daily.Reason != "" || there() == command.ends {
							c.Errorf("%s: the status says %+v, and a task is there: %v", what, status.Daily, there())
						}
						if raw, _ := os.ReadFile(file); !command.ends && strings.Contains(strings.ReplaceAll(string(raw), "\x00", ""), "???") {
							c.Errorf("%s: a damaged text came back", what)
						}
						if status.Enabled != command.check || status.SaveChanges != nil && *status.SaveChanges != command.saves {
							c.Errorf("%s: %+v", what, status)
						}
					}
				}
			}
		}
	})
}

// An engine alone, without its catalog, has no root. Its check stays when the switch goes off.
func TestTheCheckOfAnEngineWithoutARoot(t *testing.T) {
	onWindowsTasks(t, func(c *dailyPC, file string) {
		home := c.TempDir()
		c.Setenv("HOME", home)
		c.Setenv("XDG_STATE_HOME", "")
		c.Setenv("ENDSTATE_ROOT", "")
		if root := scheduleRoot(""); root != "" {
			c.Fatalf("this test has the root %s", root)
		}
		c.folder = config.DefaultStateRoot()
		c.check("weekly", false)
		if daily := c.set("on"); !daily.Registered || daily.Interval != "weekly" {
			c.Errorf("on = %+v", daily)
		}
		if daily := c.set("off"); !daily.Registered || !c.status().Enabled {
			c.Errorf("off ended the check: %+v", daily)
		}
		if _, err := RunSchedule(ScheduleFlags{Subcommand: "disable"}); err != nil {
			c.Fatal(err)
		}
		if _, err := os.Stat(file); err == nil || c.status().Enabled || c.status().Daily != (DailyRunState{}) {
			c.Errorf("disable left %+v", c.status())
		}
	})
}

// With lost letters, nobody can say whose check the daily run does. So it stays when any client has one.
func TestACheckBehindLostLetters(t *testing.T) {
	onWindowsTasks(t, func(c *dailyPC, file string) {
		c.check("daily", false)
		c.app()
		raw, err := os.ReadFile(file)
		if err != nil {
			c.Fatal(err)
		}
		text := strings.NewReplacer("\x00", "", "\xff\xfe", "", "\x96\x03\xc9\x03\xae\x03", "???").Replace(string(raw))
		if !strings.Contains(text, "???") {
			c.Fatal(text)
		}
		for _, noted := range []string{filepath.Join(c.root, "state"), ""} {
			if err := errors.Join(os.WriteFile(file, []byte(text), 0o600), keptSavesFn().SetSwitches(saves.Switches{StateRoot: noted})); err != nil {
				c.Fatal(err)
			}
			if noted == "" {
				c.terminal()
			}
			if daily := c.set("off"); !daily.Registered {
				c.Errorf("the check that is noted in %q ended: %+v", noted, daily)
			}
		}
		if err := os.WriteFile(filepath.Join(c.root, "state", "schedule", "config.json"), []byte("{"), 0o600); err != nil {
			c.Fatal(err)
		}
		c.app()
		if err := keptSavesFn().SetSwitches(saves.Switches{StateRoot: filepath.Join(c.root, "other")}); err != nil {
			c.Fatal(err)
		}
		c.terminal()
		if answer, _ := RunSchedule(ScheduleFlags{Subcommand: "set", SaveChanges: "off"}); !answer.(*ScheduleSetData).Daily.Registered {
			c.Errorf("nobody can read the check, and it ended: %+v", answer)
		}
	})
}

// The commands and the daily run itself look for the check in one folder, whatever the root is.
func TestTheRunUsesTheFolderOfTheCommands(t *testing.T) {
	t.Setenv("ENDSTATE_STATE_ROOT", "")
	t.Setenv("ENDSTATE_ROOT", "")
	t.Setenv("XDG_STATE_HOME", "")
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", config.ResolveRepoRoot(), t.TempDir(), filepath.Dir(own)} {
		if run, commands := config.StateRootOfRun(own, root), scheduleStateDir(root); run != commands {
			t.Errorf("root %q: the run uses %s, and the commands %s", root, run, commands)
		}
	}
}

// busyScheduler has a registration that another command holds. That command can be faster.
type busyScheduler struct {
	taskScheduler
	other *schedule.DailyRun // what the other command registers meanwhile
	mute  bool               // after the lock, the system gives no answer
	busy  bool
}

func (s *busyScheduler) LockRegistration(context.Context) (func(), error) {
	s.busy = true
	if s.other != nil {
		s.task = s.other
	}
	return nil, &schedule.RegistrationError{Phase: "lock", Reason: "LOCK_FAILED"}
}

func (s *busyScheduler) Registered(context.Context) (*schedule.DailyRun, error) {
	if s.busy && s.mute {
		return nil, errors.New("no answer")
	}
	return s.task, nil
}

func TestADailyRunBesideALock(t *testing.T) {
	system := &busyScheduler{}
	before := schedulers
	defer func() { schedulers = before }()
	schedulers = map[string]func(*testing.T) scheduler{"busy": func(*testing.T) scheduler { return system }}
	onEachScheduler(t, func(c *dailyPC) {
		run := func(program string, lost bool) *schedule.DailyRun {
			return &schedule.DailyRun{Command: append([]string{program}, schedule.RunArgs(c.root, "")...), Interval: "weekly", LostLetters: lost}
		}
		on := true
		switches := saves.Switches{SaveChanges: &on}
		there := DailyRunState{Registered: true, Interval: "weekly", Reason: "LOCK_FAILED"}
		for name, test := range map[string]struct {
			is, other *schedule.DailyRun
			mute      bool
			want      DailyRunState
		}{
			"no daily run":                {want: DailyRunState{Reason: "LOCK_FAILED"}},
			"the other command makes one": {other: run(c.own, false), want: there},
			"one with lost letters":       {is: run(c.own, true), want: there},
			"and then no answer":          {is: run(c.own, true), mute: true, want: there},
			"one that saves nothing":      {is: run(c.older, false), want: DailyRunState{Reason: "LOCK_FAILED"}},
		} {
			*system = busyScheduler{taskScheduler: taskScheduler{task: test.is}, other: test.other, mute: test.mute}
			if got := keepDailyRun("", switches, false); got != test.want {
				t.Errorf("on, %s: %+v, want %+v", name, got, test.want)
			}
		}
		for _, mute := range []bool{false, true} {
			*system = busyScheduler{taskScheduler: taskScheduler{task: run(c.own, false)}, mute: mute}
			if got := endDailyRun("", saves.Switches{}); got != there {
				t.Errorf("off, no answer %v: %+v", mute, got)
			}
		}
	})
}

// A folder can have the very signs that a console writes for lost letters, and it is another one.
func TestAFolderWithLostLettersIsNotUsed(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "\ufffd\ufffd\ufffd")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, lost := range []bool{false, true} {
		run := &schedule.DailyRun{Command: append([]string{"endstate"}, schedule.RunArgs(folder, folder)...), LostLetters: lost}
		if used := []string{stateDirOf(run), rootOfRun(run)}; (used[0] == "") != lost || (used[1] == "") != lost {
			t.Errorf("lost %v: %q", lost, used)
		}
	}
}

// The app registers its check at each start. A new task would lose the make-up of a run that was missed.
func TestTheSameCheckAgainMakesNoNewTask(t *testing.T) {
	onWindowsTasks(t, func(c *dailyPC, file string) {
		text := func() string {
			raw, err := os.ReadFile(file)
			if err != nil {
				c.Fatal(err)
			}
			return string(raw)
		}
		c.check("weekly", false)
		shown := strings.NewReplacer("\x00", "", "\xff\xfe", "", "\x96\x03\xc9\x03\xae\x03", "???").Replace(text())
		if !strings.Contains(shown, "???") {
			c.Fatal(shown)
		}
		for name, other := range map[string]struct {
			change func()
			stays  bool
		}{
			"nothing changed": {func() {}, true},
			"another time": {func() {
				path := schedule.ConfigPath(filepath.Join(c.root, "state"))
				cfg, err := schedule.ReadConfig(path)
				if err == nil {
					cfg.Time = "23:59"
					err = schedule.WriteConfig(path, cfg)
				}
				if err != nil {
					c.Fatal(err)
				}
			}, false},
			"another program is noted": {func() { noteDailyRun("", `C:\Users\Ανα\endstate.exe`) }, false},
			"another folder is noted":  {func() { noteDailyRun(filepath.Join(c.root, "other"), "") }, false},
		} {
			c.check("weekly", false)
			other.change()
			if err := os.WriteFile(file, []byte(shown), 0o600); err != nil {
				c.Fatal(err)
			}
			c.check("weekly", false)
			if stays := text() == shown; stays != other.stays {
				c.Errorf("%s: the task stays: %v", name, stays)
			}
		}
	})
}

// A task of an earlier version does not start on battery and lets a day pass on which the computer was off. The
// switch says "daily" to the person, so it puts a task with the conditions of today in its place.
func TestTheSwitchRenewsAnOldTask(t *testing.T) {
	onWindowsTasks(t, func(c *dailyPC, file string) {
		on := ScheduleFlags{Subcommand: "set", SaveChanges: "on"}
		state := filepath.Join(c.root, "app state")
		if err := os.MkdirAll(state, 0o755); err != nil {
			c.Fatal(err)
		}
		text := `<Task><Triggers><CalendarTrigger><StartBoundary>2026-08-10T21:15:00</StartBoundary><ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay></CalendarTrigger></Triggers>` +
			`<Settings><DisallowStartIfOnBatteries>true</DisallowStartIfOnBatteries></Settings><Actions><Exec><Command>` + c.own + `</Command><Arguments>"` + strings.Join(schedule.RunArgs(c.root, state), `" "`) + `"</Arguments></Exec></Actions></Task>`
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			c.Fatal(err)
		}
		read := func() string {
			raw, err := os.ReadFile(file)
			if err != nil {
				c.Fatal(err)
			}
			return strings.ReplaceAll(string(raw), "\x00", "")
		}
		answer, failure := RunSchedule(on)
		if set, ok := answer.(*ScheduleSetData); !ok || !set.Daily.Registered || set.Daily.Reason != "" {
			c.Fatalf("%+v, %+v", answer, failure)
		}
		made := read()
		for _, want := range []string{"<DisallowStartIfOnBatteries>false<", "<StartWhenAvailable>true<", "T21:15:00", state} {
			if !strings.Contains(made, want) {
				c.Errorf("the task has no %q:\n%s", want, made)
			}
		}
		if _, failure := RunSchedule(on); failure != nil || read() != made {
			c.Errorf("the second time changed the new task (%+v)", failure)
		}
	})
}
