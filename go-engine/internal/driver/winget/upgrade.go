// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var _ driver.Updater = (*WingetDriver)(nil)

// Installed implements driver.Updater.
func (w *WingetDriver) Installed(ctx context.Context, ref string) ([]string, error) {
	return installedVersions(ref, func(args ...string) (string, int, error) {
		return query.Run(ctx, w.ExecCommand("winget", args...))
	})
}

func installedVersions(ref string, winget func(args ...string) (string, int, error)) ([]string, error) {
	out, table, err := listDetails(winget, "--id", ref, "--exact", "--source", "winget", "--disable-interactivity")
	if errors.Is(err, errNoInstalledApp) {
		return nil, nil // the call names one app, so only that one is not installed
	}
	if err != nil {
		return nil, err
	}
	if table {
		return versionsInTable(out, ref)
	}
	var versions []string
	isNext := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		line = line[strings.LastIndexByte(line, '\r')+1:] // what a progress bar leaves behind
		if _, version, isField := strings.Cut(line, ":"); isNext && isField {
			versions = append(versions, certain(strings.TrimSpace(version)))
		}
		heading := upgradeHeading.FindStringSubmatch(line)
		isNext = heading != nil && strings.EqualFold(heading[4], ref)
	}
	return versions, nil
}

// certain gives an empty text for a version that Winget does not know or only guesses.
func certain(version string) string {
	if version == "Unknown" || strings.HasPrefix(version, "<") || strings.HasPrefix(version, ">") {
		return ""
	}
	return version
}

// versionsInTable reads the plain `winget list`. Its headings are translated, so the reader looks for
// the ref and takes the version after it. A version can have spaces, so it ends where the next column of
// the heading starts. The table does not name the entry in the uninstall list.
func versionsInTable(out, ref string) ([]string, error) {
	var versions []string
	var heading []int
	before := ""
	for _, line := range strings.Split(out, "\n") {
		line = withoutProgress(line)
		if len(line) > 10 && strings.Trim(line, "-") == "" {
			heading = wordColumns(before)
		}
		before = line
		words := wordsOf(line)
		at := slices.IndexFunc(words, func(word string) bool { return strings.EqualFold(word, ref) })
		if at < 0 || at+1 >= len(words) {
			continue
		}
		starts, end := wordColumns(line), at+2
		for heading != nil && end < len(words) && !slices.Contains(heading, starts[end]) {
			end++
		}
		versions = append(versions, certain(strings.Join(words[at+1:end], " ")))
	}
	if len(versions) == 0 { // Winget shortens a long ref
		return nil, unreadable("the table does not name the app")
	}
	return versions, nil
}

// Update asks Winget for exactly the version of the request. Its installers ask the person for
// permission themselves.
func (w *WingetDriver) Update(ctx context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	old := cmp.Or(request.Installed...)
	if request.Version == "" {
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonNewVersionUnknown, Version: old}, nil
	}
	out, code, err := query.Change(request.Watch, w.ExecCommand("winget", "upgrade", "--id", request.Ref, "--exact", "--source", "winget", "--version", request.Version,
		"--silent", "--disable-interactivity", "--accept-package-agreements", "--accept-source-agreements"))
	if err != nil {
		reason := driver.ReasonUpdateFailed
		if errors.Is(err, exec.ErrNotFound) {
			reason = driver.ReasonNotAvailable
		}
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: reason, Version: old}, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	now, err := w.Installed(ctx, request.Ref)
	if err != nil {
		if code == 0 {
			return driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateFailed}, fmt.Errorf("the version after the update cannot be read: %w", err)
		}
		now = request.Installed
	}
	result := upgradeOutcome(code, out, request.Version, request.Installed, now)
	if result.Version = cmp.Or(now...); slices.Contains(now, request.Version) {
		result.Version = request.Version
	}
	if err != nil {
		result.Version = "" // nobody saw it after the failure
	}
	if result.Status == driver.StatusFailed {
		return result, fmt.Errorf("winget upgrade ended with exit code %#x", uint32(code))
	}
	return result, nil
}

// installerSaidNo is the exit code of an installer at the end of a line. Winget writes it after a
// colon in every language.
var installerSaidNo = regexp.MustCompile(`(?m):\s*(?:1602|1223)\s*$`)

// upgradeOutcome says how `winget upgrade` ended, from its exit code (returnCodes.md of winget-cli),
// its output, and the versions of the app before and after it.
func upgradeOutcome(code int, out, version string, before, after []string) driver.UpdateResult {
	failed := func(reason string) driver.UpdateResult {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: reason}
	}
	skipped := func(reason string) driver.UpdateResult {
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: reason}
	}
	switch uint32(code) {
	case 0x800704C7:
		// Winget asked Windows for the rights itself and got none, so no installer started: ShellExecuteEx in
		// ShellExecuteInstallerHandler.cpp.
		return skipped(driver.ReasonCancelledByUser)
	case 0x8A15010C, 0x8A150077:
		// The first one stands for the codes with which an installer says that somebody cancelled it
		// (ManifestCommon.cpp). An MSI package ends so after a closed window and after a no to Windows.
		return skipped(driver.ReasonClosedOrNotAllowed)
	case 0:
		if seen := known(after); len(seen) == 0 || slices.Equal(seen, known(before)) {
			return failed(driver.ReasonVersionUnchanged)
		}
		return driver.UpdateResult{Status: driver.StatusUpdated}
	case 0x8A150109, 0x8A15010B:
		return driver.UpdateResult{Status: driver.StatusUpdated, RebootRequired: true}
	case 0x8A15010A:
		return failed(driver.ReasonRebootRequired)
	case 0x8A150101, 0x8A150103, 0x8A150111, 0x8A150052: // the last one: a portable program that runs
		return skipped(driver.ReasonAppOpen)
	case 0x8A150102:
		return failed(driver.ReasonInstallerBusy)
	case 0x8A150105:
		return failed(driver.ReasonDiskFull)
	case 0x8A150008, 0x8A15000F, 0x8A150045, 0x8A15004B, 0x8A150086, 0x8A150107, 0x80072EE7:
		return failed(driver.ReasonUnreachable)
	case 0x8A150019:
		return failed(driver.ReasonNeedsAdministrator)
	case 0x8A15003A, 0x8A15010F:
		return failed(driver.ReasonBlockedByPolicy)
	case 0x8A150068:
		return skipped(driver.ReasonHeldByManager)
	case 0x8A150017: // no such version
		return failed(driver.ReasonNotOffered)
	case 0x8A150014: // no such app, or no such package
		if len(after) == 0 {
			return skipped(driver.ReasonNotInstalled)
		}
		return failed(driver.ReasonNotOffered)
	case 0x8A15002B, 0x8A15004F: // no newer version
		if slices.Contains(after, version) {
			return driver.UpdateResult{Status: driver.StatusPresent, Reason: driver.ReasonAlreadyCurrent}
		}
		return failed(driver.ReasonNotOffered)
	case 0x8A150030:
		// The old version has to go first, and with --silent its uninstaller fails instead of asking for
		// permission. Another try ends in the same way, but not after a no in the window of the uninstaller.
		if installerSaidNo.MatchString(out) {
			return skipped(driver.ReasonClosedOrNotAllowed)
		}
		return failed(driver.ReasonUpdateByHand)
	case 0x8A150006, 0x8A150049: // the installer failed
		if installerSaidNo.MatchString(out) {
			return skipped(driver.ReasonClosedOrNotAllowed)
		}
	}
	return failed(driver.ReasonUpdateFailed)
}

// known gives the versions that have a text, in an order that two readings share.
func known(versions []string) []string {
	versions = slices.DeleteFunc(slices.Clone(versions), func(version string) bool { return version == "" })
	slices.Sort(versions)
	return versions
}
