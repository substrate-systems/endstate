// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package flatpak

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// ListUpdates asks the remotes of each installation for newer builds of its apps. It asks them one
// by one, because one call for all of them fails when one of them does. The offered version comes
// from the AppStream data that the computer has. An older Flatpak does not refresh that here.
func (d *Driver) ListUpdates(ctx context.Context) (driver.UpdateList, error) {
	installed, err := d.ask(ctx, "list", "--app", "--columns=installation,application,arch,branch,origin,name,version")
	if err != nil {
		return driver.UpdateList{}, err
	}
	installedRows, err := rows(installed, 6)
	if err != nil {
		return driver.UpdateList{}, err
	}
	apps := map[string][]string{} // by installation, application, architecture, branch and origin
	var installations []string
	for _, row := range installedRows {
		apps[strings.Join(row[:5], "\t")] = row[5:]
		if !slices.Contains(installations, row[0]) {
			installations = append(installations, row[0])
		}
	}

	var list driver.UpdateList
	type remote struct{ installation, scope, name string }
	var remotes []remote
	// The masks come before the remotes, because a slow remote can use up the time. An error counts
	// only where an update is offered: an older Flatpak has no masks.
	masks, maskErrors := map[string]string{}, map[string]error{}
	for _, installation := range installations {
		scope, err := scopeOption(installation)
		if err != nil {
			return driver.UpdateList{}, err
		}
		enabled, err := d.ask(ctx, "remotes", scope, "--columns=name")
		if err != nil {
			return driver.UpdateList{}, err
		}
		masks[installation], maskErrors[installation] = d.ask(ctx, "mask", scope)
		names := strings.Fields(enabled)
		for _, row := range installedRows {
			origin := remote{installation, scope, row[4]}
			switch {
			case row[0] != installation || slices.Contains(remotes, origin):
			case slices.Contains(names, origin.name):
				remotes = append(remotes, origin)
			default: // from a file, or its remote is switched off
				if err := list.Skip(driver.NotChecked{Ref: row[1], Name: row[5], Reason: driver.UpdateNotOffered}); err != nil {
					return driver.UpdateList{}, err
				}
			}
		}
	}

	incomplete := &driver.IncompleteUpdates{}
	updates := map[string][][]string{} // by installation
	for i, remote := range remotes {
		offered, err := d.offered(ctx, remote.scope, remote.name, len(remotes)-i)
		if err != nil {
			incomplete.Err = cmp.Or(incomplete.Err, err)
			if !slices.Contains(incomplete.Remotes, remote.name) {
				incomplete.Remotes = append(incomplete.Remotes, remote.name)
			}
			for _, row := range installedRows {
				if row[0] == remote.installation && row[4] == remote.name {
					if err := list.Skip(driver.NotChecked{Ref: row[1], Name: row[5], Reason: driver.UpdateRemoteFailed}); err != nil {
						return driver.UpdateList{}, err
					}
				}
			}
			continue
		}
		updates[remote.installation] = append(updates[remote.installation], offered...)
	}
	for _, installation := range installations {
		if len(updates[installation]) == 0 {
			continue
		}
		if err := maskErrors[installation]; err != nil {
			return driver.UpdateList{}, err
		}
		for _, row := range updates[installation] {
			app := append(apps[installation+"\t"+strings.Join(row[:4], "\t")], "", "") // nothing for an unknown app
			if err := list.Offer(driver.Update{
				Ref:       row[0],
				Name:      app[0],
				Version:   app[1],
				Available: row[4],
				Held:      masked(masks[installation], strings.Join(row[:3], "/")),
			}); err != nil {
				return driver.UpdateList{}, err
			}
		}
	}
	if incomplete.Err != nil {
		return list, incomplete
	}
	return list, nil
}

// offered asks one remote for updates. left is the number of remotes that still share the time.
func (d *Driver) offered(ctx context.Context, scope, remote string, left int) ([][]string, error) {
	if end, limited := ctx.Deadline(); limited {
		part, cancel := context.WithTimeout(ctx, time.Until(end)/time.Duration(left))
		defer cancel()
		ctx = part
	}
	// --all, because Flatpak hides an app whose support has ended, also when it has an update.
	out, err := d.ask(ctx, "remote-ls", "--updates", "--app", "--all", scope, "--columns=application,arch,branch,origin,version", remote)
	if err != nil {
		return nil, err
	}
	return rows(out, 4)
}

// rows splits lines of tab-separated columns. Flatpak leaves out the last column when it is empty,
// so each row has the required columns and one more, which can be empty.
func rows(out string, required int) ([][]string, error) {
	var all [][]string
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		row := strings.Split(line, "\t")
		if len(row) == required {
			row = append(row, "")
		}
		if len(row) != required+1 {
			return nil, fmt.Errorf("%w: a row has other columns", driver.ErrUpdatesUnreadable)
		}
		all = append(all, row)
	}
	return all, nil
}

// scopeOption returns the option for an installation. `flatpak list` names the default ones "user"
// and "system", and another one "system (id)", in every language.
func scopeOption(installation string) (string, error) {
	switch installation {
	case "user", "system":
		return "--" + installation, nil
	}
	if id, ok := strings.CutPrefix(installation, "system ("); ok && strings.HasSuffix(id, ")") {
		return "--installation=" + strings.TrimSuffix(id, ")"), nil
	}
	return "", fmt.Errorf("%w: an unknown installation", driver.ErrUpdatesUnreadable)
}

// masked reports whether a pattern of `flatpak mask` covers app, which is "id/arch/branch". A
// pattern has up to three such parts, and one that is empty or missing matches everything.
func masked(patterns, app string) bool {
	for _, pattern := range strings.Fields(patterns) {
		part := strings.Split(strings.TrimPrefix(pattern, "app/"), "/")
		for len(part) < 3 {
			part = append(part, "")
		}
		for i := range part {
			if part[i] == "" {
				part[i] = "*"
			}
		}
		if ok, _ := path.Match(strings.Join(part, "/"), app); ok {
			return true
		}
	}
	return false
}

func (d *Driver) ask(ctx context.Context, args ...string) (string, error) {
	out, code, err := query.Run(ctx, d.ExecCommand("flatpak", args...))
	if err == nil && code != 0 {
		err = fmt.Errorf("flatpak %s ended with exit code %d", args[0], code)
	}
	return out, err
}
