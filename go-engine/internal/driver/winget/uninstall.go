// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
)

var (
	_ driver.Uninstaller       = (*WingetDriver)(nil)
	_ driver.SourceUninstaller = (*WingetDriver)(nil)
)

// Uninstall is UninstallSource for a ref whose source follows from its form, without a watch.
func (w *WingetDriver) Uninstall(ref string) (*driver.UninstallResult, error) {
	return w.UninstallSource(ref, "", driver.UpdateWatch{})
}

// UninstallSource removes the package ref with
//
//	winget uninstall --id <ref> --source <source> -e --silent --accept-source-agreements
//
// Exit/output semantics:
//   - 0                 → StatusUninstalled. The uninstaller can go on after Winget, so the app can still be there
//   - 0x8A150014        → StatusAbsent (no-op) when Winget searched the source and the package is missing
//   - any other outcome → StatusFailed
//
// If the winget binary is not found, it returns (nil, ErrWingetNotAvailable).
func (w *WingetDriver) UninstallSource(ref, source string, watch driver.UpdateWatch) (*driver.UninstallResult, error) {
	source = packagesource.ResolveWinget(ref, source)
	out, code, err := query.Change(watch, w.ExecCommand("winget", "uninstall", "--id", ref, "--source", source, "-e", "--silent", "--accept-source-agreements"))
	if errors.Is(err, exec.ErrNotFound) {
		return nil, ErrWingetNotAvailable
	}
	if err != nil {
		return &driver.UninstallResult{Status: driver.StatusFailed, Message: fmt.Sprintf("winget did not exit normally: %v", err)}, nil
	}
	return uninstallOutcome(code, out, source, func() error { return w.isMissing(ref, source) }), nil
}

// Copies implements driver.SourceUninstaller.
func (w *WingetDriver) Copies(ctx context.Context, ref, source string) ([]string, error) {
	source = packagesource.ResolveWinget(ref, source)
	if source == packagesource.Winget {
		return w.Installed(ctx, ref)
	}
	winget := w.run(ctx)
	found := lookFor(ctx, []string{ref}, source, func(string) ([]snapshot.SnapshotApp, error) {
		return askApp(winget, ref, source)
	}, func() ([]snapshot.SnapshotApp, error) { return takeSnapshotSourceFn(source) })[ref]
	var versions []string
	for _, app := range found.apps {
		versions = append(versions, certain(app.Version))
	}
	return versions, found.err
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
