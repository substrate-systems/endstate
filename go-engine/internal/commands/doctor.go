// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

// DoctorFlags holds the parsed CLI flags for the doctor command.
type DoctorFlags struct {
	// Events controls streaming event output. "jsonl" enables it; "" disables.
	Events string
}

// DoctorResult is the data payload for the doctor command JSON envelope.
type DoctorResult struct {
	Checks  []DoctorCheck `json:"checks"`
	Summary DoctorSummary `json:"summary"`
}

// DoctorCheck represents a single diagnostic check result.
type DoctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // "pass", "fail", "warn"
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

// DoctorSummary aggregates pass/fail/warn counts across all checks.
type DoctorSummary struct {
	Total int `json:"total"`
	Pass  int `json:"pass"`
	Fail  int `json:"fail"`
	Warn  int `json:"warn"`
}

// ExecCommandContext is the function used to create exec.Cmd instances. It
// defaults to exec.CommandContext and can be replaced in tests to inject stubs.
var ExecCommandContext = exec.CommandContext

// RunDoctor executes the doctor command, running a series of environment health
// checks and returning the results. It never returns a non-nil *envelope.Error;
// individual check failures are encoded in the DoctorResult payload.
func RunDoctor(flags DoctorFlags) (interface{}, *envelope.Error) {
	var checks []DoctorCheck
	if runtime.GOOS == "windows" {
		checks = append(checks, checkWinget()...)
		checks = append(checks, checkPowerShell())
	}
	if runtime.GOOS == "linux" {
		checks = append(checks, checkPackageKit())
	}
	checks = append(checks, checkProfilesDir(), checkStateDir(), checkEngineVersion())

	// Build summary
	summary := DoctorSummary{Total: len(checks)}
	for _, c := range checks {
		switch c.Status {
		case "pass":
			summary.Pass++
		case "fail":
			summary.Fail++
		case "warn":
			summary.Warn++
		}
	}

	return &DoctorResult{Checks: checks, Summary: summary}, nil
}

func checkPackageKit() DoctorCheck {
	info, err := packagekit.Probe(context.Background())
	check := DoctorCheck{Name: "packagekit", Status: "warn"}
	if err != nil {
		check.Message = "PackageKit could not report its capabilities."
		check.Detail = err.Error()
		return check
	}
	check.Detail = info.Backend + " " + info.Version
	if !info.Resolve {
		check.Message = "PackageKit does not advertise package lookup."
	} else {
		check.Status = "pass"
		check.Message = "PackageKit advertises package lookup."
	}
	return check
}

// checkWinget verifies that winget is available and returns its version.
// Returns 1 check on failure, 2 checks (availability + version) on success.
func checkWinget() []DoctorCheck {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := ExecCommandContext(ctx, "winget", "--version")
	output, err := cmd.Output()
	if err != nil {
		return []DoctorCheck{
			{
				Name:    "winget",
				Status:  "fail",
				Message: "winget not found",
			},
		}
	}

	version := strings.TrimSpace(string(output))
	return []DoctorCheck{
		{
			Name:    "winget",
			Status:  "pass",
			Message: "winget available",
		},
		{
			Name:    "winget-version",
			Status:  "pass",
			Message: version,
			Detail:  version,
		},
	}
}

// checkPowerShell verifies that PowerShell is available and returns its version.
func checkPowerShell() DoctorCheck {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := ExecCommandContext(ctx, "powershell", "-Command", "$PSVersionTable.PSVersion.ToString()")
	output, err := cmd.Output()
	if err != nil {
		return DoctorCheck{
			Name:    "powershell",
			Status:  "warn",
			Message: "PowerShell not found",
		}
	}

	version := strings.TrimSpace(string(output))
	return DoctorCheck{
		Name:    "powershell",
		Status:  "pass",
		Message: "PowerShell " + version,
	}
}

// checkProfilesDir verifies that the profiles directory exists.
func checkProfilesDir() DoctorCheck {
	dir := config.ProfileDir()
	if dir == "" {
		return DoctorCheck{
			Name:    "profiles-dir",
			Status:  "warn",
			Message: "Profiles directory not found",
		}
	}

	if _, err := os.Stat(dir); err != nil {
		return DoctorCheck{
			Name:    "profiles-dir",
			Status:  "warn",
			Message: "Profiles directory not found",
			Detail:  dir,
		}
	}

	return DoctorCheck{
		Name:    "profiles-dir",
		Status:  "pass",
		Message: "Profiles directory exists",
		Detail:  dir,
	}
}

// checkStateDir verifies that the state directory is writable by creating and
// removing a temporary file.
func checkStateDir() DoctorCheck {
	stateDir := config.StateRoot()
	check := DoctorCheck{
		Name:    "state-dir",
		Status:  "fail",
		Message: "State directory not writable",
		Detail:  stateDir,
	}
	if stateDir == "" {
		check.Detail = "cannot resolve state directory"
		return check
	}
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		return check
	}
	probe, err := os.CreateTemp(stateDir, ".doctor-probe-*")
	if err != nil {
		return check
	}
	_, writeErr := probe.WriteString("probe")
	closeErr := probe.Close()
	removeErr := os.Remove(probe.Name())
	if writeErr != nil || closeErr != nil || removeErr != nil {
		return check
	}
	check.Status = "pass"
	check.Message = "State directory writable"
	return check
}

// checkEngineVersion reports the engine version. It comes from the version
// embedded at compile time via ldflags, falling back to the release-please
// manifest (.release-please-manifest.json) — see config.ReadVersion.
func checkEngineVersion() DoctorCheck {
	version := config.ReadVersion(config.ResolveRepoRoot())
	return DoctorCheck{
		Name:    "engine-version",
		Status:  "pass",
		Message: version,
		Detail:  version,
	}
}
