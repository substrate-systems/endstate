// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/schedule"
	"github.com/Artexis10/endstate/go-engine/internal/schedule/fakelaunchd"
)

var saved = func() error { return nil }

func daily(change func(*schedule.Intent)) schedule.Intent {
	intent := schedule.Intent{Executable: "/Users/mia & co/endstate", Args: schedule.RunArgs("/Users/mia & co/root", "/Users/mia & co/state"), Interval: "daily", Time: "09:05"}
	if change != nil {
		change(&intent)
	}
	return intent
}

func TestLaunchdKeepsTheDailyRun(t *testing.T) {
	ctx, mac := context.Background(), fakelaunchd.New(filepath.Join(t.TempDir(), "LaunchAgents"))
	launchd, cfg := mac.Registrar(), &schedule.Config{}
	if run, err := launchd.Registered(ctx); run != nil || err != nil {
		t.Fatalf("a new Mac has %+v, %v", run, err)
	}
	for _, intent := range []schedule.Intent{daily(nil), daily(func(i *schedule.Intent) { i.Interval, i.Time = "weekly", "18:30" })} {
		mac.Ending = 2 // the job before needs a moment
		if err := launchd.Enable(ctx, intent, cfg, saved); err != nil || !cfg.Enabled {
			t.Fatalf("enable: %v, %+v", err, cfg)
		}
		run, err := launchd.Registered(ctx)
		if err != nil || run.Idle || run.Interval != intent.Interval || run.Time != intent.Time || !slices.Equal(run.Command, append([]string{intent.Executable}, intent.Args...)) {
			t.Errorf("registered = %+v, %v", run, err)
		}
	}
	mac.Calls()
	if err := launchd.Enable(ctx, daily(func(i *schedule.Intent) { i.Interval, i.Time = "weekly", "18:30" }), cfg, saved); err != nil {
		t.Fatal(err)
	}
	if calls := mac.Calls(); slices.ContainsFunc(calls, func(call string) bool { return !strings.HasPrefix(call, "print") }) {
		t.Errorf("the job was right, and Endstate ran %q", calls)
	}
	if err := launchd.Disable(ctx, cfg, saved); err != nil || cfg.Enabled || len(mac.Jobs) != 0 {
		t.Errorf("disable: %v, %+v, %v", err, cfg, mac.Jobs)
	}
	if _, err := os.Lstat(mac.Path()); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}

func TestLaunchdLeavesTheFileOfSomebodyElse(t *testing.T) {
	ctx := context.Background()
	make := func(t *testing.T) *fakelaunchd.Launchd {
		mac := fakelaunchd.New(t.TempDir())
		if err := mac.Registrar().Enable(ctx, daily(nil), &schedule.Config{}, saved); err != nil {
			t.Fatal(err)
		}
		return mac
	}
	for name, change := range map[string]func(text string) string{
		"another program":  func(text string) string { return strings.Replace(text, "co/endstate<", "co/other<", 1) },
		"another argument": func(text string) string { return strings.Replace(text, "<string>run<", "<string>enable<", 1) },
		"another label":    func(text string) string { return strings.Replace(text, schedule.LaunchdLabel, "com.example.other", 1) },
		"not readable":     func(string) string { return "bplist00" },
		"too large":        func(text string) string { return text + strings.Repeat(" ", 70<<10) },
	} {
		t.Run(name, func(t *testing.T) {
			mac := make(t)
			text, _ := os.ReadFile(mac.Path())
			changed := change(string(text))
			if err := os.WriteFile(mac.Path(), []byte(changed), 0o644); err != nil {
				t.Fatal(err)
			}
			mac.Calls()
			launchd, conflict := mac.Registrar(), &schedule.RegistrationError{}
			_, asked := launchd.Registered(ctx)
			for what, err := range map[string]error{"registered": asked, "enable": launchd.Enable(ctx, daily(nil), &schedule.Config{}, saved), "disable": launchd.Disable(ctx, &schedule.Config{}, saved)} {
				if !errors.As(err, &conflict) || conflict.Reason != "OWNERSHIP_CONFLICT" {
					t.Errorf("%s: %v", what, err)
				}
			}
			if now, _ := os.ReadFile(mac.Path()); string(now) != changed || len(mac.Calls()) != 0 {
				t.Error("Endstate touched it")
			}
		})
	}
	t.Run("a link", func(t *testing.T) {
		mac := make(t)
		target := filepath.Join(t.TempDir(), "file")
		if err := errors.Join(os.Rename(mac.Path(), target), os.Symlink(target, mac.Path())); err != nil {
			t.Skip(err)
		}
		if _, err := mac.Registrar().Registered(ctx); err == nil {
			t.Error("it followed the link")
		}
	})
}

// A job that macOS does not take leaves the Mac as it was.
func TestLaunchdGoesBackWhenMacOSRefuses(t *testing.T) {
	ctx, mac := context.Background(), fakelaunchd.New(t.TempDir())
	launchd := mac.Registrar()
	mac.Refuses = true
	var failure *schedule.RegistrationError
	if err := launchd.Enable(ctx, daily(nil), &schedule.Config{}, saved); !errors.As(err, &failure) || !strings.Contains(failure.Remedy, "Login Items") {
		t.Errorf("%v", err)
	}
	if _, err := os.Lstat(mac.Path()); !os.IsNotExist(err) {
		t.Errorf("a file is left: %v", err)
	}
	mac.Refuses = false
	if err := launchd.Enable(ctx, daily(nil), &schedule.Config{}, saved); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(mac.Path())
	mac.Refuses = true
	if err := launchd.Enable(ctx, daily(func(i *schedule.Intent) { i.Time = "10:00" }), &schedule.Config{}, saved); err == nil {
		t.Error("nobody said that it failed")
	}
	if now, _ := os.ReadFile(mac.Path()); string(now) != string(before) {
		t.Errorf("the file before did not come back: %s", now)
	}
}

func TestLaunchdWithoutADesktopSession(t *testing.T) {
	ctx, mac := context.Background(), fakelaunchd.New(t.TempDir())
	launchd := mac.Registrar()
	if err := launchd.Enable(ctx, daily(nil), &schedule.Config{}, saved); err != nil {
		t.Fatal(err)
	}
	mac.Jobs, mac.LoggedOut = map[string]bool{}, true
	if run, err := launchd.Registered(ctx); err != nil || run.Idle {
		t.Errorf("it starts at the next login, and the answer is %+v, %v", run, err)
	}
	if there := launchd.Availability(ctx, nil); there.Supported || there.Remedy == "" {
		t.Errorf("availability = %+v", there)
	}
	mac.LoggedOut = false
	if run, err := launchd.Registered(ctx); err != nil || !run.Idle || run.Remedy != "" {
		t.Errorf("it did not load, and the answer is %+v, %v", run, err)
	}
	if err := launchd.Enable(ctx, daily(nil), &schedule.Config{}, saved); err != nil || len(mac.Jobs) != 1 {
		t.Errorf("enable = %v, and the jobs are %v", err, mac.Jobs)
	}
}

// launchctl would start such a job against the choice of the person.
func TestAJobThatThePersonSwitchedOffInMacOS(t *testing.T) {
	ctx, mac := context.Background(), fakelaunchd.New(t.TempDir())
	launchd, cfg := mac.Registrar(), &schedule.Config{}
	if err := launchd.Enable(ctx, daily(nil), cfg, saved); err != nil {
		t.Fatal(err)
	}
	mac.Switch(false)
	refused := func(what string) {
		t.Helper()
		var failure *schedule.RegistrationError
		if err := launchd.Enable(ctx, daily(nil), cfg, saved); !errors.As(err, &failure) || failure.Reason != "NOT_STARTED" || failure.Remedy == "" || len(mac.Jobs) != 0 {
			t.Errorf("%s: enable = %v, and the jobs are %v", what, err, mac.Jobs)
		}
		if run, err := launchd.Registered(ctx); err != nil || run == nil || !run.Idle || run.Remedy == "" {
			t.Errorf("%s: the answer is %+v, %v", what, run, err)
		}
	}
	refused("on")
	if err := launchd.Disable(ctx, cfg, saved); err != nil {
		t.Fatal(err)
	}
	refused("off and on")
	mac.Switch(true)
	if run, err := launchd.Registered(ctx); err != nil || run.Idle || len(mac.Jobs) != 1 {
		t.Errorf("allowed again: %+v, %v", run, err)
	}
}

func TestLastPlanned(t *testing.T) {
	at := func(text string) time.Time {
		moment, err := time.ParseInLocation("2006-01-02 15:04", text, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return moment
	}
	for _, test := range []struct{ interval, now, want string }{
		{"daily", "2026-03-04 09:00", "2026-03-04 09:00"},
		{"daily", "2026-03-04 08:59", "2026-03-03 09:00"},
		{"daily", "2026-03-01 08:00", "2026-02-28 09:00"},
		{"weekly", "2026-03-04 12:00", "2026-03-02 09:00"}, // the Monday before
		{"weekly", "2026-03-02 08:59", "2026-02-23 09:00"},
	} {
		run := schedule.DailyRun{Interval: test.interval, Time: "09:00"}
		if planned, ok := run.LastPlanned(at(test.now)); !ok || !planned.Equal(at(test.want)) {
			t.Errorf("%s at %s: %v", test.interval, test.now, planned)
		}
	}
	if _, ok := (&schedule.DailyRun{}).LastPlanned(time.Now()); ok {
		t.Error("nobody knows the time")
	}
}
