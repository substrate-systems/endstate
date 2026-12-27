// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

// compile-time assertion: the winget driver implements driver.Uninstaller, so
// the rollback command can discover best-effort rollback by type-assertion.
var _ driver.Uninstaller = (*WingetDriver)(nil)

// Uninstall removes the package identified by ref via winget, satisfying
// driver.Uninstaller. It is the engine's only uninstall path and is used by the
// best-effort rollback (Phase 4).
//
// The command spawned is:
//
//	winget uninstall --id <ref> -e --silent --accept-source-agreements
//
// Exit/output semantics:
//   - 0                 → StatusUninstalled
//   - 0x8A150014        → StatusAbsent (no-op) when Winget searched the source and the package is missing
//   - any other outcome → StatusFailed
//
// If the winget binary is not found, Uninstall returns (nil, ErrWingetNotAvailable).
func (w *WingetDriver) Uninstall(ref string) (*driver.UninstallResult, error) {
	return w.UninstallSource(ref, packagesource.ResolveWinget(ref, ""))
}

func (w *WingetDriver) UninstallSource(ref, source string) (*driver.UninstallResult, error) {
	source = packagesource.ResolveWinget(ref, source)
	cmd := w.ExecCommand(
		"winget",
		"uninstall",
		"--id", ref,
		"--source", source,
		"-e",
		"--silent",
		"--accept-source-agreements",
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := driver.RunToEnd(cmd)

	// Detect missing binary before inspecting exit code.
	if runErr != nil {
		var execErr *exec.Error
		if errors.As(runErr, &execErr) && execErr.Err == exec.ErrNotFound {
			return nil, ErrWingetNotAvailable
		}
	}

	combined := stdout.String() + stderr.String()

	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			// Process did not exit normally (e.g. killed); treat as failure.
			return &driver.UninstallResult{
				Status:  driver.StatusFailed,
				Message: fmt.Sprintf("winget did not exit normally: %v", runErr),
			}, nil
		}
	}

	return uninstallOutcome(exitCode, combined, source, func() error { return w.isMissing(ref, source) }), nil
}

// isMissing gives an error unless ref is missing for certain, after `winget uninstall` did not find it.
func (w *WingetDriver) isMissing(ref, source string) error {
	winget := w.run(context.Background())
	asked := false
	found := lookFor(context.Background(), []string{ref}, source, func(string) ([]snapshot.SnapshotApp, error) {
		if !asked { // the uninstall was the first question
			asked = true
			return nil, errNoInstalledApp
		}
		return askApp(winget, ref, source)
	}, func() ([]snapshot.SnapshotApp, error) { return takeSnapshotSourceFn(source) })[ref]
	if len(found.apps) > 0 {
		return errStillThere
	}
	return found.err
}

//lint:ignore ST1005 the sentence begins with a name
var errStillThere = errors.New("Winget lists it")

// uninstallOutcome says how `winget uninstall` ended. A rollback writes a package that is not there into its
// history as removed, so the package has to be missing for certain: isMissing then gives no error.
func uninstallOutcome(code int, out, source string, isMissing func() error) *driver.UninstallResult {
	ended := exitError(code)
	if ended == nil {
		return &driver.UninstallResult{Status: driver.StatusUninstalled, Message: "Uninstalled successfully"}
	}
	if !errors.Is(ended, errNoInstalledApp) {
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: fmt.Sprintf("winget exited with code %d", code)}
	}
	err := notFound(out, ended, source)
	if errors.Is(err, errNoInstalledApp) {
		err = isMissing()
	}
	switch {
	case err == nil:
		return &driver.UninstallResult{Status: driver.StatusAbsent, Message: "Package was not installed"}
	case errors.Is(err, errStillThere):
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: "Winget did not find the package to remove it, and it is still installed"}
	}
	return &driver.UninstallResult{Status: driver.StatusFailed, Message: "Winget did not say whether the package is installed: " + err.Error()}
}
