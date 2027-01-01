// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/schedule"
	"github.com/Artexis10/endstate/go-engine/internal/schedule/fakelaunchd"
)

// macScheduler is launchd as the daily run sees it.
type macScheduler struct {
	*schedule.LaunchdRegistrar
	launchd *fakelaunchd.Launchd
}

func (s macScheduler) command() []string {
	run, err := s.Registered(context.Background())
	if run == nil || err != nil {
		return nil
	}
	return run.Command
}

func (s macScheduler) remove() {
	_ = os.Remove(s.launchd.Path())
	s.launchd.Jobs = map[string]bool{}
}

func (s macScheduler) turnOff() { s.launchd.Switch(false) }

// allow is the switch in the settings of macOS, which starts the job again.
func (s macScheduler) allow() { s.launchd.Switch(true) }

func aMacScheduler(t *testing.T) scheduler {
	launchd := fakelaunchd.New(filepath.Join(t.TempDir(), "LaunchAgents"))
	return macScheduler{launchd.Registrar(), launchd}
}

func init() { schedulers["launchd"] = aMacScheduler }

// launchd starts the daily run also at each login. It may do its work only when a day passed without it.
func TestARunThatIsNotDue(t *testing.T) {
	before := schedulers
	defer func() { schedulers = before }()
	schedulers = map[string]func(*testing.T) scheduler{"launchd": aMacScheduler}
	onEachScheduler(t, func(c *dailyPC) {
		at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, time.Local) }
		registered := func(moment time.Time) {
			cfg := c.config(c.folder)
			cfg.RegisteredAt = moment.UTC().Format(time.RFC3339)
			if err := schedule.WriteConfig(schedule.ConfigPath(c.folder), &cfg); err != nil {
				c.Fatal(err)
			}
		}
		c.set("on")
		registered(at(4, 11))
		for _, test := range []struct {
			what string
			now  time.Time
			last *schedule.LastRun
			due  bool
		}{
			{"directly after the switch", at(4, 11), nil, false},
			{"the first planned time", at(5, 9), nil, true},
			{"a Mac that was off in the morning", at(5, 11), &schedule.LastRun{Status: "completed", TimestampUTC: at(4, 9).UTC().Format(time.RFC3339)}, true},
			{"a second login", at(5, 12), &schedule.LastRun{Status: "completed", TimestampUTC: at(5, 11).UTC().Format(time.RFC3339)}, false},
			{"a run that failed", at(5, 12), &schedule.LastRun{Status: "failed", TimestampUTC: at(5, 11).UTC().Format(time.RFC3339)}, false},
			{"a run while the clock was years ahead", at(5, 12), &schedule.LastRun{Status: "completed", TimestampUTC: "2030-01-01T00:00:00Z"}, true},
			{"a run that was cut off", at(5, 12), &schedule.LastRun{Status: "running", TimestampUTC: at(5, 11).UTC().Format(time.RFC3339)}, true},
		} {
			_ = os.Remove(schedule.LastRunPath(c.folder))
			if test.last != nil {
				if err := schedule.WriteLastRun(schedule.LastRunPath(c.folder), test.last); err != nil {
					c.Fatal(err)
				}
			}
			if due := scheduledRunIsDue(c.folder, test.now); due != test.due {
				c.Errorf("%s: due = %v", test.what, due)
			}
		}
		registered(time.Now())
		_ = os.Remove(schedule.LastRunPath(c.folder))
		answer, err := RunSchedule(ScheduleFlags{Subcommand: "run", IfDue: true})
		if err != nil || !answer.(*ScheduleRunData).NotDue {
			c.Errorf("%+v, %v", answer, err)
		}
		if _, err := os.Stat(schedule.LastRunPath(c.folder)); !os.IsNotExist(err) {
			c.Errorf("a run that is not due wrote something: %v", err)
		}
	})
}

// The switch for the drift check while macOS does not allow the background item. macOS starts the job itself once the
// person allows it, and the job then has to find its settings.
func TestACheckThatThePersonStillHasToAllow(t *testing.T) {
	before := schedulers
	defer func() { schedulers = before }()
	schedulers = map[string]func(*testing.T) scheduler{"launchd": aMacScheduler}
	onEachScheduler(t, func(c *dailyPC) {
		c.turnOff()
		manifest := filepath.Join(c.TempDir(), "save.jsonc")
		if err := os.WriteFile(manifest, []byte(`{"version": 1, "name": "save", "apps": []}`), 0o600); err != nil {
			c.Fatal(err)
		}
		_, err := RunSchedule(ScheduleFlags{Subcommand: "enable", Manifest: manifest, Interval: "daily", Time: "10:00"})
		if err == nil {
			c.Fatal("it says that the check runs")
		}
		if cfg := c.config(c.folder); !cfg.Enabled || cfg.Manifest != manifest || cfg.Time != "10:00" {
			c.Errorf("%v, and the job finds %+v", err, cfg)
		}
	})
}
