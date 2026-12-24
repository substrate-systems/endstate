// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

var (
	_ driver.Updater     = (*Driver)(nil)
	_ driver.StateReader = (*Driver)(nil)
)

// installedCopy is one row of `flatpak list`.
type installedCopy struct{ installation, app, arch, branch, origin, label, build, version string }

func (c installedCopy) name() string { return c.app + "/" + c.arch + "/" + c.branch }

func (d *Driver) copies(ctx context.Context) ([]installedCopy, error) {
	out, err := d.ask(ctx, "list", "--app", "--columns=installation,application,arch,branch,origin,name,active,version")
	if err != nil {
		return nil, err
	}
	all, err := rows(out, 7)
	if err != nil {
		return nil, err
	}
	copies := make([]installedCopy, 0, len(all))
	for _, row := range all {
		copies = append(copies, installedCopy{row[0], row[1], row[2], row[3], row[4], row[5], row[6], row[7]})
	}
	return copies, nil
}

// States implements driver.StateReader.
func (d *Driver) States(ctx context.Context) (map[string]driver.AppState, error) {
	copies, err := d.copies(ctx)
	if err != nil {
		return nil, err
	}
	running, openErr := d.ask(ctx, "ps", "--columns=application")
	open := strings.Fields(running)
	states := map[string]driver.AppState{}
	for _, copy := range copies {
		key := strings.ToLower(copy.app)
		state := states[key]
		state.Name = copy.label
		state.Versions = append(state.Versions, copy.version)
		state.Open, state.OpenKnown = slices.Contains(open, copy.app), openErr == nil
		states[key] = state
	}
	return states, nil
}

// Installed implements driver.Updater.
func (d *Driver) Installed(ctx context.Context, ref string) ([]string, error) {
	states, err := d.States(ctx)
	return states[strings.ToLower(ref)].Versions, err
}

// Update takes the newest build of every copy of the app that has an update. Flatpak keeps no older
// versions to choose from, so the version of the request is not used.
func (d *Driver) Update(ctx context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	copies, err := d.copies(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonNotAvailable}, err
	}
	if err != nil {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: driver.ReasonUpdateFailed}, err
	}
	copies = slices.DeleteFunc(copies, func(c installedCopy) bool { return c.app != request.Ref })
	if len(copies) == 0 {
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonNotInstalled}, nil
	}
	// One result for the app: a failure must be seen, and a copy that stays on purpose is no news
	// when another one was updated.
	rank := []string{driver.StatusPresent, driver.StatusSkipped, driver.StatusUpdated, driver.StatusFailed}
	result := driver.UpdateResult{Status: driver.StatusPresent, Reason: driver.ReasonAlreadyCurrent, Version: copies[0].version}
	var failure error
	for _, copy := range copies {
		one, err := d.updateCopy(ctx, request.Watch, copy)
		if slices.Index(rank, one.Status) > slices.Index(rank, result.Status) {
			result, failure = one, err
		}
	}
	return result, failure
}

func (d *Driver) updateCopy(ctx context.Context, watch driver.UpdateWatch, old installedCopy) (driver.UpdateResult, error) {
	result := func(status, reason string) driver.UpdateResult {
		return driver.UpdateResult{Status: status, Reason: reason, Version: old.version}
	}
	fail := func(reason string, err error) (driver.UpdateResult, error) {
		return result(driver.StatusFailed, reason), err
	}
	scope, err := scopeOption(old.installation)
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	enabled, err := d.ask(ctx, "remotes", scope, "--columns=name")
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	if !slices.Contains(strings.Fields(enabled), old.origin) {
		return fail(driver.ReasonNotOffered, errors.New("the remote of the app is switched off or gone"))
	}
	// Two columns that are empty at the end would both be left out, so the build stands between them.
	out, err := d.ask(ctx, "remote-ls", "--updates", "--app", "--all", scope, "--columns=application,arch,branch,options,commit,version", old.origin)
	if err != nil {
		return fail(driver.ReasonUnreachable, err)
	}
	offers, err := rows(out, 5)
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	at := slices.IndexFunc(offers, func(row []string) bool { return strings.Join(row[:3], "/") == old.name() })
	if at < 0 {
		return result(driver.StatusPresent, driver.ReasonAlreadyCurrent), nil
	}
	// Flatpak would remove the app and install another one, which the person did not see.
	if strings.Contains(offers[at][3], "eol-rebase=") {
		return result(driver.StatusSkipped, driver.ReasonNotSupported), nil
	}
	masks, err := d.ask(ctx, "mask", scope)
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	if masked(masks, old.name()) {
		return result(driver.StatusSkipped, driver.ReasonHeldByManager), nil
	}

	// With this option Flatpak never opens a password window. It fails when it would need one, and
	// that is rare: a person at the computer may update the apps of everybody.
	text, code, err := query.Change(watch, d.ExecCommand("flatpak", "update", scope, "--app", "--noninteractive", "--", old.name()), "LC_ALL=C.UTF-8", "LANGUAGE=")
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	var now installedCopy // stays empty when nobody can say what is there
	copies, readErr := d.copies(context.WithoutCancel(ctx))
	if at := slices.IndexFunc(copies, func(c installedCopy) bool {
		return c.installation == old.installation && c.name() == old.name()
	}); at >= 0 {
		now = copies[at]
	}
	if code != 0 {
		reason := driver.ReasonUpdateFailed
		switch {
		case strings.Contains(text, "not allowed for user"):
			reason = driver.ReasonNeedsAdministrator
		case strings.Contains(text, "Not enough disk space"):
			reason = driver.ReasonDiskFull
		}
		old.version = now.version
		return fail(reason, fmt.Errorf("flatpak update ended with exit code %d", code))
	}
	if readErr != nil {
		old.version = ""
		return fail(driver.ReasonUpdateFailed, readErr)
	}
	if now.build == "" || now.build == old.build {
		return fail(driver.ReasonVersionUnchanged, errors.New("flatpak update changed nothing"))
	}
	return driver.UpdateResult{Status: driver.StatusUpdated, Version: now.version}, nil
}
