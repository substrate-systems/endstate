// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var (
	_ driver.Uninstaller       = (*ChocolateyDriver)(nil)
	_ driver.SourceUninstaller = (*ChocolateyDriver)(nil)
)

const (
	exitSoftwareNotInstalled = 1605
	exitProductUninstalled   = 1614
)

// Uninstall is UninstallSource without a watch.
func (c *ChocolateyDriver) Uninstall(ref string) (*driver.UninstallResult, error) {
	return c.UninstallSource(ref, "", driver.UpdateWatch{})
}

// Copies implements driver.SourceUninstaller. Chocolatey has one source of installed packages.
func (c *ChocolateyDriver) Copies(ctx context.Context, ref, _ string) ([]string, error) {
	return c.Installed(ctx, ref)
}

// UninstallSource removes only the selected package. Chocolatey's dependency-removal
// switch is intentionally omitted so rollback cannot recursively remove shared
// dependencies.
func (c *ChocolateyDriver) UninstallSource(ref, _ string, watch driver.UpdateWatch) (*driver.UninstallResult, error) {
	if !OnePackage(ref) {
		return nil, fmt.Errorf("%q is not the name of one package", ref)
	}
	if c.resolveErr != nil {
		return nil, c.resolveErr
	}
	if !c.isAdministrator() {
		return c.uninstallAsAdministrator(ref, watch)
	}
	out, code, err := query.Change(watch, c.ExecCommand(cmp.Or(c.Executable, executable), "uninstall", ref, "--yes", "--no-progress", "--limit-output"))
	if errors.Is(err, exec.ErrNotFound) {
		return nil, ErrChocolateyNotAvailable
	}
	if err != nil {
		return nil, fmt.Errorf("chocolatey could not execute: %w", err)
	}
	return classifyUninstallResult(commandResult{stdout: out, exitCode: code}), nil
}

func classifyUninstallResult(result commandResult) *driver.UninstallResult {
	if result.exitCode == exitSoftwareNotInstalled {
		return &driver.UninstallResult{Status: driver.StatusAbsent, Message: "Package was not installed"}
	}
	if successfulExit(result.exitCode) || result.exitCode == exitProductUninstalled {
		return &driver.UninstallResult{Status: driver.StatusUninstalled, Message: "Uninstalled successfully"}
	}
	if absentPattern.MatchString(result.stdout + result.stderr) {
		return &driver.UninstallResult{Status: driver.StatusAbsent, Message: "Package was not installed"}
	}
	return &driver.UninstallResult{
		Status:  driver.StatusFailed,
		Message: fmt.Sprintf("chocolatey exited with code %d", result.exitCode),
	}
}
