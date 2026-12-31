// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package winget

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/snapshot"
	"github.com/Artexis10/endstate/go-engine/internal/wingettable"
)

// ErrWingetNotAvailable is returned when the winget binary cannot be found on
// PATH. Callers should surface this as WINGET_NOT_AVAILABLE in the JSON
// envelope rather than treating it as a per-package failure.
var ErrWingetNotAvailable = errors.New("winget is not installed or not available on PATH")

// Detect says whether the app ref is installed, and gives its name when Winget has one. An error means that
// Winget did not say it, and ErrWingetNotAvailable that there is no Winget.
func (w *WingetDriver) Detect(ref string) (bool, string, error) {
	return w.DetectSource(ref, packagesource.ResolveWinget(ref, ""))
}

// DetectSource is Detect for one source. It reads the list of all apps like DetectBatchSource: asked about one
// app alone, Winget gives the same answer when the app is missing and when it could read no app at all.
func (w *WingetDriver) DetectSource(ref, source string) (bool, string, error) {
	results, err := w.DetectBatchSource([]string{ref}, packagesource.ResolveWinget(ref, source))
	if errors.Is(err, exec.ErrNotFound) {
		return false, "", ErrWingetNotAvailable
	}
	if err != nil {
		return false, "", err
	}
	return results[ref].Installed, results[ref].DisplayName, results[ref].Err
}

// takeSnapshotFn is the snapshot source used by DetectBatch. It is a package
// var so tests can inject a fixture set of installed apps (with versions)
// without spawning a real winget process.
var takeSnapshotFn = snapshot.TakeSnapshot
var takeSnapshotSourceFn = snapshot.TakeSnapshotSource

// DetectBatch looks for refs in one list per source, which is much faster than Detect for each. Its caller
// wants one answer about all of them, so it fails when Winget did not say it about one.
func (w *WingetDriver) DetectBatch(refs []string) (map[string]driver.DetectResult, error) {
	bySource := map[string][]string{}
	for _, ref := range refs {
		source := packagesource.ResolveWinget(ref, "")
		bySource[source] = append(bySource[source], ref)
	}
	results := make(map[string]driver.DetectResult, len(refs))
	for _, source := range []string{packagesource.Winget, packagesource.MSStore} {
		list := takeSnapshotFn
		if source != packagesource.Winget {
			list = func() ([]snapshot.SnapshotApp, error) { return takeSnapshotSourceFn(source) }
		}
		if len(bySource[source]) == 0 {
			continue
		}
		part, err := w.detectBatch(bySource[source], source, list)
		if err != nil {
			return nil, err
		}
		for ref, result := range part {
			if result.Err != nil {
				return nil, result.Err
			}
			results[ref] = result
		}
	}
	return results, nil
}

// DetectBatchSource is DetectBatch for one source, with an error of its own for each app.
func (w *WingetDriver) DetectBatchSource(refs []string, source string) (map[string]driver.DetectResult, error) {
	source = packagesource.ResolveWinget("", source)
	return w.detectBatch(refs, source, func() ([]snapshot.SnapshotApp, error) { return takeSnapshotSourceFn(source) })
}

// detectBatch looks for refs in the list of one source. An app counts as missing only when Winget read the
// installed apps and searched the source. It is asked about a single app when the list can lack it, and about
// each app of the Store that the list does not have: the list names only the ones that Winget itself
// installed, and the question about one app finds the others too.
func (w *WingetDriver) detectBatch(refs []string, source string, list func() ([]snapshot.SnapshotApp, error)) (map[string]driver.DetectResult, error) {
	apps, err := list()
	if readNoApp(err) { // another program can use its data for a moment
		time.Sleep(retryDelay)
		apps, err = list()
	}
	var unsure *snapshot.Unsure
	if err != nil && !errors.As(err, &unsure) {
		return nil, err
	}

	// Build case-insensitive lookup: winget ID → snapshot entry (name + version).
	installed := make(map[string]snapshot.SnapshotApp, len(apps))
	for _, app := range apps {
		installed[strings.ToLower(app.ID)] = app
	}

	results := make(map[string]driver.DetectResult, len(refs))
	var open []string // the list does not say it
	for _, ref := range refs {
		app, found := installed[strings.ToLower(ref)]
		if !found && (source == packagesource.MSStore || unsure != nil && unsure.MayLack(ref)) {
			open = append(open, ref)
			continue
		}
		results[ref] = driver.DetectResult{
			Installed:   found,
			DisplayName: app.Name,
			Version:     certain(app.Version),
		}
	}
	winget := w.run(context.Background())
	for ref, found := range lookFor(context.Background(), open, source, func(ref string) ([]snapshot.SnapshotApp, error) { return askApp(winget, ref, source) }, list) {
		results[ref] = driver.DetectResult{Err: found.err}
		if len(found.apps) > 0 {
			results[ref] = driver.DetectResult{Installed: true, DisplayName: found.apps[0].Name, Version: certain(found.apps[0].Version)}
		}
	}
	return results, nil
}

// runWinget is a seam for tests: a process on Linux cannot end with an exit code of Winget.
var runWinget = query.Run

// questionLimit is the longest time of one question. A setup can need many of them, and one that hangs would
// hold all of them up.
var questionLimit = 2 * time.Minute

// run gives the function that asks winget with ctx. A question without an answer in time counts like one that
// the source did not answer.
func (w *WingetDriver) run(ctx context.Context) func(args ...string) (string, int, error) {
	return func(args ...string) (string, int, error) {
		limited, cancel := context.WithTimeout(ctx, questionLimit)
		defer cancel()
		out, code, err := runWinget(limited, w.ExecCommand("winget", args...))
		if limited.Err() != nil && ctx.Err() == nil {
			return "", 0, driver.ErrUpdatesUnreachable
		}
		return out, code, err
	}
}

// askApp is askAbout as the question of lookFor.
func askApp(winget func(args ...string) (string, int, error), ref, source string) ([]snapshot.SnapshotApp, error) {
	found, app, err := askAbout(winget, ref, source)
	if !found {
		return nil, err
	}
	return []snapshot.SnapshotApp{app}, err
}

// askAbout asks Winget about the app ref alone. The table only adds its name and version. For an app that is not
// found, the error is the one of notFound.
func askAbout(winget func(args ...string) (string, int, error), ref, source string) (bool, snapshot.SnapshotApp, error) {
	out, code, err := winget("list", "--id", ref, "--source", source, "-e", "--accept-source-agreements", "--disable-interactivity")
	if err != nil {
		return false, snapshot.SnapshotApp{}, err
	}
	answer := wingettable.Read(out)
	if code != 0 || answer.Tables == 0 {
		return false, snapshot.SnapshotApp{}, notFound(out, exitError(code), source)
	}
	app := snapshot.SnapshotApp{ID: ref}
	for _, row := range answer.Rows {
		if wingettable.IsRef(row.Ref, ref) && !strings.HasSuffix(row.Version, "…") {
			app.Name, app.Version = row.Name, row.Version
		}
	}
	return true, app, nil
}

// notFound reads an answer of Winget about one app that does not have the app. err is the error of its exit
// code. Without an error, Winget read the installed apps, and the app is not one of them. With
// errNoInstalledApp it searched the source, and only lookFor can say what the answer means.
func notFound(out string, err error, source string) error {
	switch {
	case err != nil && !errors.Is(err, errNoInstalledApp):
		return err
	case wingettable.NotSearched(out, source): // Winget gives the exit code for a missing app all the same
		return driver.ErrUpdatesUnreachable
	case err == nil && !wingettable.SaysNoApp(out):
		return unreadable("no app and no message")
	}
	return err
}
