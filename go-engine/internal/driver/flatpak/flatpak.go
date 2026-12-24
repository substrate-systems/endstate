// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package flatpak implements the per-package driver for Flatpak applications
// from Flathub on Linux. Desktop applications go through Flatpak because its
// GL extensions follow the host graphics driver, which a Nix-built GUI app on
// a non-NixOS host misses.
//
// The driver reads every installation (user and system) but writes only the
// user installation, so it never needs root. The command shapes follow the
// flatpak(1) manual; the hermetic tests fix them through an injected
// ExecCommand, and no test spawns a real flatpak.
package flatpak

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// Flathub is the remote every install comes from. The remote is added to the
// user installation when missing, so a host whose Flathub remote is system-wide
// still installs without root.
const (
	FlathubRemote = "flathub"
	FlathubRepo   = "https://dl.flathub.org/repo/flathub.flatpakrepo"
)

// ErrFlatpakNotAvailable means the flatpak binary is not on PATH. Callers
// report each Flatpak app skipped with a remediation; installing Flatpak needs
// root, which Endstate never takes.
var ErrFlatpakNotAvailable = errors.New("flatpak is not installed or not on PATH")

var (
	_ driver.Driver              = (*Driver)(nil)
	_ driver.BatchDetector       = (*Driver)(nil)
	_ driver.Uninstaller         = (*Driver)(nil)
	_ driver.InstalledEnumerator = (*Driver)(nil)
)

// Driver runs the flatpak CLI. ExecCommand is the test seam.
type Driver struct {
	ExecCommand func(name string, args ...string) *exec.Cmd
	// Installations gives the folders that hold apps, and is nil when nobody looks there.
	Installations func() []string
}

// New returns a Driver for the Flatpak of this computer.
func New() *Driver { return &Driver{ExecCommand: exec.Command, Installations: installations} }

// Name is the manifest driver name.
func (d *Driver) Name() string { return "flatpak" }

// Detect reports whether ref (a Flathub application ID) is installed in any
// installation. `flatpak info` without --user or --system searches them all.
func (d *Driver) Detect(ref string) (bool, string, error) {
	exitCode, _, err := d.run("info", "--", ref)
	if err != nil {
		return false, "", err
	}
	if exitCode != 0 {
		return false, "", nil
	}
	return true, ref, nil
}

// DetectBatch answers every ref with one `flatpak list`, which covers user and
// system installations.
func (d *Driver) DetectBatch(refs []string) (map[string]driver.DetectResult, error) {
	installed, err := d.list()
	if err != nil {
		return nil, err
	}
	results := make(map[string]driver.DetectResult, len(refs))
	for _, ref := range refs {
		if pkg, ok := installed[ref]; ok {
			results[ref] = driver.DetectResult{Installed: true, DisplayName: pkg.DisplayName, Version: pkg.Version}
		} else {
			results[ref] = driver.DetectResult{}
		}
	}
	return results, nil
}

// Install installs ref per user from Flathub. An app already present in any
// installation is reported present and not installed again.
func (d *Driver) Install(ref string) (*driver.InstallResult, error) {
	// An info failure alone does not prove that a later addition is ours.
	installed, err := d.list()
	if err != nil {
		return nil, err
	}
	if _, present := installed[ref]; present {
		return &driver.InstallResult{Status: driver.StatusPresent, Reason: driver.ReasonAlreadyInstalled, Message: "Already installed"}, nil
	}
	if exitCode, output, err := d.run("remote-add", "--user", "--if-not-exists", FlathubRemote, FlathubRepo); err != nil {
		return nil, err
	} else if exitCode != 0 {
		return failed(fmt.Sprintf("adding the Flathub remote failed (exit %d): %s", exitCode, output)), nil
	}
	exitCode, output, err := d.run("install", "--user", "--noninteractive", "--", FlathubRemote, ref)
	if err != nil || exitCode != 0 {
		// Flatpak can deploy the app and then fail on an unrelated runtime.
		// Keep the failure visible and retain undo for a new user deployment.
		failure := failed(fmt.Sprintf("flatpak install exited with code %d: %s", exitCode, output))
		if err != nil {
			failure.Message = err.Error()
		}
		if code, origin, probe := d.run("info", "--user", "--show-origin", "--", ref); probe == nil && code == 0 && strings.TrimSpace(origin) == FlathubRemote {
			failure.AddedOnFailure = true
			failure.Message = "The app was added and can be rolled back. " + failure.Message
		}
		return failure, nil
	}
	return &driver.InstallResult{Status: driver.StatusInstalled, Message: "Installed successfully"}, nil
}

// Uninstall removes ref from the user installation, the only one Endstate
// writes. An app absent there is a no-op, so rollback is idempotent and never
// touches a system installation.
func (d *Driver) Uninstall(ref string) (*driver.UninstallResult, error) {
	exitCode, _, err := d.run("info", "--user", "--", ref)
	if err != nil {
		return nil, err
	}
	if exitCode != 0 {
		return &driver.UninstallResult{Status: driver.StatusAbsent, Message: "Package was not installed"}, nil
	}
	exitCode, output, err := d.run("uninstall", "--user", "--noninteractive", "--", ref)
	if err != nil {
		return nil, err
	}
	if exitCode != 0 {
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: fmt.Sprintf("flatpak uninstall exited with code %d: %s", exitCode, output)}, nil
	}
	return &driver.UninstallResult{Status: driver.StatusUninstalled, Message: "Uninstalled successfully"}, nil
}

// EnumerateInstalled lists the applications in the user and system
// installations, sorted by ID. No installation is recorded: install is always
// per user and detect checks every installation. Flatpak leaves out an app
// that it cannot load and still succeeds, so its folder names that one.
func (d *Driver) EnumerateInstalled() ([]driver.InstalledPackage, error) {
	installed, err := d.list()
	if err != nil {
		return nil, err
	}
	if d.Installations != nil {
		for _, folder := range d.Installations() {
			ids, err := appsIn(folder)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				if _, listed := installed[id]; !listed {
					installed[id] = driver.InstalledPackage{Ref: id, DisplayName: id, Unreadable: true}
				}
			}
		}
	}
	apps := make([]driver.InstalledPackage, 0, len(installed))
	for _, pkg := range installed {
		apps = append(apps, pkg)
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Ref < apps[j].Ref })
	return apps, nil
}

// userInstallation is what Flatpak prints for the person's own installation.
const userInstallation = "user"

// ReplacesCopy is the one rule for an app that Flatpak lists more than once: the
// user's copy wins, and otherwise the first row stays. previous and next are the
// values of Flatpak's installation column. Discovery uses this rule too, so its
// evidence and a capture name the same version.
func ReplacesCopy(previous, next string) bool {
	return next == userInstallation && previous != userInstallation
}

// EnumerateInstalledWithin satisfies driver.TimedEnumerator.
func (d *Driver) EnumerateInstalledWithin(ctx context.Context) ([]driver.InstalledPackage, error) {
	limited := *d
	limited.ExecCommand = query.Within(ctx, d.ExecCommand)
	return limited.EnumerateInstalled()
}

// list reads `flatpak list --app` with explicit columns, one tab-separated row
// per installed application. An app in both installations appears once, as
// ReplacesCopy decides. The installation is the last column and never empty, so
// a missing version stays an empty field.
func (d *Driver) list() (map[string]driver.InstalledPackage, error) {
	exitCode, output, err := d.run("list", "--app", "--columns=application,name,version,installation")
	if err != nil {
		return nil, err
	}
	if exitCode != 0 {
		return nil, fmt.Errorf("flatpak list exited with code %d: %s", exitCode, output)
	}
	installed := map[string]driver.InstalledPackage{}
	installations := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		id := strings.TrimSpace(fields[0])
		if id == "" {
			continue
		}
		pkg := driver.InstalledPackage{Ref: id, DisplayName: id}
		if len(fields) > 1 && strings.TrimSpace(fields[1]) != "" {
			pkg.DisplayName = strings.TrimSpace(fields[1])
		}
		if len(fields) > 2 {
			pkg.Version = strings.TrimSpace(fields[2])
		}
		installation := ""
		if len(fields) > 3 {
			installation = strings.TrimSpace(fields[3])
		}
		if _, seen := installed[id]; seen && !ReplacesCopy(installations[id], installation) {
			continue
		}
		installed[id], installations[id] = pkg, installation
	}
	return installed, nil
}

// run executes flatpak and returns its exit code and combined output. A
// missing binary is ErrFlatpakNotAvailable; a process that did not exit is an
// error.
func (d *Driver) run(args ...string) (int, string, error) {
	cmd := d.ExecCommand("flatpak", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return 0, "", ErrFlatpakNotAvailable
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), strings.TrimSpace(stdout.String() + stderr.String()), nil
	}
	return 0, "", fmt.Errorf("flatpak %s: %w", strings.Join(args, " "), err)
}

func failed(message string) *driver.InstallResult {
	return &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonInstallFailed, Message: message}
}
