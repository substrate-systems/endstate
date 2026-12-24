// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

type SchtasksRegistrar struct{}

func (*SchtasksRegistrar) Availability(context.Context, *Config) Availability {
	_, err := exec.LookPath("schtasks")
	if err != nil {
		return Availability{Backend: "windows-task-scheduler", Reason: "SCHEDULER_UNAVAILABLE", Detail: err.Error()}
	}
	return Availability{Supported: true, Backend: "windows-task-scheduler"}
}
func (*SchtasksRegistrar) LockRegistration(context.Context) (func(), error) { return func() {}, nil }

// Enable writes the whole task from the intent, and never a text that Windows showed: that one can have
// lost letters. A task that is as it should be stays: a new one would not make up for a missed start.
func (r *SchtasksRegistrar) Enable(ctx context.Context, intent Intent, cfg *Config, save func() error) error {
	run, err := r.Registered(ctx)
	if err != nil {
		return err // what Endstate did not make or cannot read stays
	}
	text, err := newTask(intent, time.Now(), run)
	if err != nil {
		return registrationError("prepare", "INVALID_INTENT", err)
	}
	cfg.TaskName = TaskName
	if !intent.KeepCheck {
		cfg.Enabled = true
	}
	if err := save(); err != nil {
		return registrationError("prepare", "CONFIG_WRITE_FAILED", err)
	}
	if run.isAs(intent) {
		return nil
	}
	return createTask(ctx, text)
}
func (r *SchtasksRegistrar) Disable(ctx context.Context, cfg *Config, save func() error) error {
	run, err := r.Registered(ctx)
	if err != nil {
		return err
	}
	cfg.TaskName = TaskName
	cfg.Enabled = false
	if err := save(); err != nil {
		return registrationError("prepare", "CONFIG_WRITE_FAILED", err)
	}
	if run == nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, "schtasks", "/Delete", "/F", "/TN", TaskName).CombinedOutput()
	if err != nil {
		return registrationError("disable", "NATIVE_OPERATION_FAILED", fmt.Errorf("%w: %s", err, out))
	}
	return nil
}

// taskExists says whether Windows has the task. /FO CSV /NH defines the first field as its name,
// independent of locale.
func taskExists(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, "schtasks", "/Query", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return false, err
	}
	rows, err := csv.NewReader(strings.NewReader(string(out))).ReadAll()
	return slices.ContainsFunc(rows, func(row []string) bool {
		return len(row) > 0 && strings.EqualFold(strings.TrimPrefix(row[0], `\`), TaskName)
	}), err
}

// Registered reads the task as Windows describes it. Its XML has no translated word. For a task that
// Endstate may not touch, it gives an error.
func (*SchtasksRegistrar) Registered(ctx context.Context) (*DailyRun, error) {
	if found, err := taskExists(ctx); err != nil || !found {
		if err != nil {
			err = registrationError("inspect", "INSPECTION_FAILED", err)
		}
		return nil, err
	}
	out, err := exec.CommandContext(ctx, "schtasks", "/Query", "/TN", TaskName, "/XML").Output()
	if err != nil {
		return nil, registrationError("inspect", "INSPECTION_FAILED", err)
	}
	return parseTask(consoleText(out))
}

// createTask gives Windows the task of Endstate, in the place of the one that is there.
func createTask(ctx context.Context, text string) error {
	file, err := os.CreateTemp("", safepath.Mine("endstate-task-")+".xml")
	if err != nil {
		return registrationError("prepare", "CONFIG_WRITE_FAILED", err)
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(utf16Text(text)); err == nil {
		err = file.Close()
	} else {
		_ = file.Close()
	}
	if err != nil {
		return registrationError("prepare", "CONFIG_WRITE_FAILED", err)
	}
	if out, err := exec.CommandContext(ctx, "schtasks", "/Create", "/F", "/TN", TaskName, "/XML", file.Name()).CombinedOutput(); err != nil {
		return registrationError("enable", "NATIVE_OPERATION_FAILED", fmt.Errorf("%w: %s", err, out))
	}
	return nil
}
func (r *SchtasksRegistrar) Inspect(ctx context.Context, cfg *Config) Observation {
	return Observation{Availability: r.Availability(ctx, cfg), StateReason: "NATIVE_STATE_UNKNOWN"}
}

// CommandLineToArgvW rules encode literal arguments, including trailing slashes.
func windowsArgument(arg string) string {
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for _, c := range arg {
		if c == '\\' {
			slashes++
			continue
		}
		if c == '"' {
			b.WriteString(strings.Repeat(`\`, 2*slashes+1))
		} else {
			b.WriteString(strings.Repeat(`\`, slashes))
		}
		slashes = 0
		b.WriteRune(c)
	}
	b.WriteString(strings.Repeat(`\`, 2*slashes))
	b.WriteByte('"')
	return b.String()
}
