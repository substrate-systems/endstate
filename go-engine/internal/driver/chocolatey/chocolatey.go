// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package chocolatey implements Endstate's per-package driver for Chocolatey.
package chocolatey

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/Artexis10/endstate/go-engine/internal/commandpath"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
)

const executable = "choco"

const (
	exitSuccess         = 0
	exitRebootInitiated = 1641
	exitRebootRequired  = 3010
)

// ErrChocolateyNotAvailable identifies a missing choco.exe executable. Callers
// treat it as an unavailable backend, not as a per-package failure.
var ErrChocolateyNotAvailable = errors.New("chocolatey is not installed or choco.exe is not available on PATH or under ProgramData")

var absentPattern = regexp.MustCompile(`(?i)(not installed|cannot uninstall.*not installed|package.*was not found|no package.*found)`)

// ChocolateyDriver wraps choco.exe. ExecCommand is injected in hermetic tests.
type ChocolateyDriver struct {
	ExecCommand func(name string, args ...string) *exec.Cmd
	Executable  string
	Folder      string // of Chocolatey, with its records; "" when it is not known
	resolveErr  error
	rights      administratorRights // nil for those of the system
	together    []string            // what the next change takes with it, in one permission window
	changed     map[string]changed  // the packages that such a change took with it, until their own call
	major       *atomic.Int32       // of the program, once it is known to be 2 or later; nil remembers nothing
	refused     error               // the answer of the person or of the system. It counts for the whole run
}

// New returns a Chocolatey driver backed by the host command runner.
func New() *ChocolateyDriver {
	c := newWithExecutableResolver(exec.Command, resolveChocolateyExecutable)
	c.major = &majorOfRun
	return c
}

// majorOfRun is ChocolateyDriver.major for each driver of this process.
var majorOfRun atomic.Int32

func newWithExecutableResolver(execCommand func(name string, args ...string) *exec.Cmd, resolver func() (string, error)) *ChocolateyDriver {
	executablePath, err := resolver()
	return &ChocolateyDriver{
		ExecCommand: execCommand,
		Executable:  executablePath,
		Folder:      chocolateyFolder(os.Getenv("ChocolateyInstall"), executablePath),
		resolveErr:  err,
	}
}

func resolveChocolateyExecutable() (string, error) {
	return findChocolateyExecutable(commandpath.Look, os.Getenv, func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && !info.IsDir()
	})
}

func findChocolateyExecutable(
	lookPath func(string) (string, error),
	getenv func(string) string,
	fileExists func(string) bool,
) (string, error) {
	if path, err := lookPath(executable); err == nil {
		return path, nil
	}

	if programData := getenv("ProgramData"); programData != "" {
		knownPath := filepath.Join(programData, "chocolatey", "bin", "choco.exe")
		if fileExists(knownPath) {
			return knownPath, nil
		}
	}

	return "", ErrChocolateyNotAvailable
}

// Name returns the stable manifest/backend identifier.
func (c *ChocolateyDriver) Name() string { return "chocolatey" }

type commandResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// run is the sole choco.exe execution path. It preserves the machine's source
// configuration by accepting only operation arguments supplied by the driver;
// no source selection or source mutation is added here.
func (c *ChocolateyDriver) run(args ...string) (commandResult, error) {
	if c.resolveErr != nil {
		return commandResult{}, c.resolveErr
	}

	executablePath := c.Executable
	if executablePath == "" {
		// Directly constructed drivers retain the injected-command test seam.
		executablePath = executable
	}
	cmd := c.ExecCommand(executablePath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := driver.RunToEnd(cmd)
	result := commandResult{stdout: stdout.String(), stderr: stderr.String()}
	if err == nil {
		return result, nil
	}

	var execErr *exec.Error
	if errors.As(err, &execErr) && execErr.Err == exec.ErrNotFound {
		return commandResult{}, ErrChocolateyNotAvailable
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.exitCode = exitErr.ExitCode()
		return result, nil
	}

	return commandResult{}, fmt.Errorf("chocolatey could not execute: %w", err)
}

func successfulExit(exitCode int) bool {
	return exitCode == exitSuccess || exitCode == exitRebootInitiated || exitCode == exitRebootRequired
}

func rebootExit(exitCode int) bool {
	return exitCode == exitRebootInitiated || exitCode == exitRebootRequired
}

// Install installs the latest configured-source version. Presence is checked
// first so an installed package is a deterministic no-op.
func (c *ChocolateyDriver) Install(ref string) (*driver.InstallResult, error) {
	if _, ok := c.changed[strings.ToLower(ref)]; ok { // there since the call before, which took it with it
		return c.install("install", ref, "", false)
	}
	present, _, err := c.Detect(ref)
	if err != nil {
		return nil, err
	}
	if present {
		return &driver.InstallResult{
			Status:  driver.StatusPresent,
			Reason:  driver.ReasonAlreadyInstalled,
			Message: "Already installed",
		}, nil
	}
	return c.install("install", ref, "", false)
}

func (c *ChocolateyDriver) install(action, ref, version string, allowDowngrade bool) (*driver.InstallResult, error) {
	if !OnePackage(ref) {
		return nil, fmt.Errorf("%q is not the name of one package", ref)
	}
	var options []string
	if version != "" {
		options = append(options, "--version", version)
	}
	if allowDowngrade {
		options = append(options, "--allow-downgrade")
	}
	if c.resolveErr == nil && !c.isAdministrator() {
		return c.installAsAdministrator(action, ref, version, options)
	}

	result, err := c.run(append([]string{action, ref, "--yes", "--no-progress", "--limit-output"}, options...)...)
	if err != nil {
		return nil, err
	}
	return classifyInstallResult(result, version), nil
}

func classifyInstallResult(result commandResult, version string) *driver.InstallResult {
	if successfulExit(result.exitCode) {
		message := "Installed successfully"
		if version != "" {
			message = "Installed version " + version
		}
		return &driver.InstallResult{
			Status:         driver.StatusInstalled,
			Message:        message,
			RebootRequired: rebootExit(result.exitCode),
		}
	}

	message := fmt.Sprintf("chocolatey exited with code %d", result.exitCode)
	if version != "" {
		message += " (requested version " + version + ")"
	}
	return &driver.InstallResult{
		Status:  driver.StatusFailed,
		Reason:  driver.ReasonInstallFailed,
		Message: message,
	}
}
