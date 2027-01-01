// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"
	"fmt"
	"runtime"
	"slices"
)

// Intent carries literal arguments; each native backend owns its encoding.
type Intent struct {
	Executable                     string
	Args                           []string
	Root, Manifest, Interval, Time string
	// KeepCheck leaves Config.Enabled as it is. The daily run can be there for "Save what changed"
	// alone, and Enabled speaks only of the drift check.
	KeepCheck bool
	// Recorded says that the files of Endstate name the same command, interval and time for the last
	// registration. They have the letters that the answer of a system can lose.
	Recorded bool
}

// DailyRun is what the scheduler of the system has, whatever a config says.
type DailyRun struct {
	Command  []string // the program and its arguments
	Interval string   // daily or weekly
	Time     string   // as 09:00, or empty when the system does not say it
	Idle     bool     // it is there, and the system does not start it
	// Remedy is the step that makes the system start an idle one, when only the person can take it.
	Remedy string
	// LostLetters says that the system could not show a letter of the command. So the daily run is there,
	// and nobody knows its paths.
	LostLetters bool
	// Units is the evidence for the files of the daily run on Linux, when they are exactly what Endstate writes
	// for this command. It has no owner.
	Units    *Registration
	day      string // of a weekly one, in English
	complete bool   // it has the conditions that Endstate sets now
	console  bool   // a console showed the command, so a letter can be another one
}

// SkipsDays says that the daily run is a task of an earlier version. Windows does not start it on battery, and
// does not make up for a day on which the computer was off.
func (d *DailyRun) SkipsDays() bool { return d.console && !d.complete }

// Starts says whether the daily run starts a program, or whether it can be that one after a console showed it.
func (d *DailyRun) Starts(program string) bool {
	return d.Command[0] == program || d.console && couldShow(d.Command[0], program)
}

// Argument gives the value after name in the command.
func (d *DailyRun) Argument(name string) string {
	if at := slices.Index(d.Command, name); at >= 0 && at+1 < len(d.Command) {
		return d.Command[at+1]
	}
	return ""
}

// RunArgs is the shared native payload. The saved config selects the manifest.
// A native scheduler starts the command without the registering call's
// environment, so the user state root travels as an argument like the root does.
func RunArgs(root, stateRoot string) []string {
	args := []string{"schedule", "run", "--root", root}
	if stateRoot != "" {
		args = append(args, "--state-root", stateRoot)
	}
	return append(args, "--json")
}

type Availability struct {
	Supported bool   `json:"supported"`
	Backend   string `json:"backend,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Detail    string `json:"detail,omitempty"`
	// Remedy is the step that makes registration available, when the cause is
	// one that the person can fix.
	Remedy string `json:"remedy,omitempty"`
}

type Registration struct {
	Backend      string                `json:"backend"`
	OwnerRoot    string                `json:"ownerRoot"`
	UnitDir      string                `json:"unitDir"`
	Version      int                   `json:"version"`
	Executable   string                `json:"executable"`
	Operation    string                `json:"operation,omitempty"`
	Phase        string                `json:"phase,omitempty"`
	CleanupPhase string                `json:"cleanupPhase,omitempty"`
	Units        map[string]UnitHashes `json:"units"`
}

type UnitHashes struct {
	Previous string `json:"previous,omitempty"`
	Desired  string `json:"desired,omitempty"`
}

type UnitObservation struct {
	Path         string   `json:"path"`
	Present      *bool    `json:"present,omitempty"`
	Owned        *bool    `json:"owned,omitempty"`
	Integrity    *bool    `json:"integrity,omitempty"`
	SHA256       string   `json:"sha256,omitempty"`
	FragmentPath string   `json:"fragmentPath,omitempty"`
	DropInPaths  []string `json:"dropInPaths,omitempty"`
}

type Observation struct {
	Availability
	StateReason        string                     `json:"stateReason,omitempty"`
	StateDetail        string                     `json:"stateDetail,omitempty"`
	Enabled            *bool                      `json:"enabled,omitempty"`
	Active             *bool                      `json:"active,omitempty"`
	ServiceResult      string                     `json:"serviceResult,omitempty"`
	ServiceActiveState string                     `json:"serviceActiveState,omitempty"`
	ServiceExitStatus  *int32                     `json:"serviceExitStatus,omitempty"`
	NextTriggerUTC     string                     `json:"nextTriggerUtc,omitempty"`
	Units              map[string]UnitObservation `json:"units,omitempty"`
}

// Registrar serializes registration before commands acquire their root run lock.
// Save always writes the same command-owned config store.
type Registrar interface {
	Availability(context.Context, *Config) Availability
	LockRegistration(context.Context) (func(), error)
	Enable(context.Context, Intent, *Config, func() error) error
	Disable(context.Context, *Config, func() error) error
	Inspect(context.Context, *Config) Observation
	// Registered asks the system for the daily run. It is nil when there is none.
	Registered(context.Context) (*DailyRun, error)
}

type RegistrationError struct {
	Phase  string `json:"phase"`
	Reason string `json:"reason"`
	Detail string `json:"detail"`
	Remedy string `json:"remedy,omitempty"`
}

func (e *RegistrationError) Error() string {
	return fmt.Sprintf("%s: %s: %s", e.Phase, e.Reason, e.Detail)
}
func registrationError(phase, reason string, err error) error {
	return &RegistrationError{Phase: phase, Reason: reason, Detail: err.Error()}
}

func NewRegistrar() Registrar {
	switch runtime.GOOS {
	case "windows":
		return &SchtasksRegistrar{}
	case "linux":
		return newSystemdRegistrar()
	case "darwin":
		return newLaunchdRegistrar()
	default:
		return unsupportedRegistrar{}
	}
}
func ManualSupported() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin"
}

type unsupportedRegistrar struct{}

func (unsupportedRegistrar) Availability(context.Context, *Config) Availability {
	return Availability{Reason: "PLATFORM_UNSUPPORTED"}
}
func (unsupportedRegistrar) LockRegistration(context.Context) (func(), error) { return func() {}, nil }
func (unsupportedRegistrar) Enable(context.Context, Intent, *Config, func() error) error {
	return fmt.Errorf("scheduler unsupported")
}
func (unsupportedRegistrar) Disable(context.Context, *Config, func() error) error {
	return fmt.Errorf("scheduler unsupported")
}
func (unsupportedRegistrar) Registered(context.Context) (*DailyRun, error) { return nil, nil }
func (r unsupportedRegistrar) Inspect(ctx context.Context, cfg *Config) Observation {
	return Observation{Availability: r.Availability(ctx, cfg)}
}
