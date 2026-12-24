// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
)

// outdatedList is the answer of `brew outdated --json=v2`.
type outdatedList struct {
	Formulae []outdatedApp `json:"formulae"`
	Casks    []outdatedApp `json:"casks"`
}

type outdatedApp struct {
	Name              string   `json:"name"`
	InstalledVersions []string `json:"installed_versions"` // the newest one is last
	CurrentVersion    string   `json:"current_version"`
	Pinned            bool     `json:"pinned"`
}

// ListUpdates asks Homebrew which formulae and Casks have a newer version. Homebrew compares with
// its own copy of the package lists, which is as old as the last `brew update` of the person.
func (b *BrewDriver) ListUpdates(ctx context.Context) (driver.UpdateList, error) {
	chosen, err := b.ask(ctx, onRequest[0]...)
	if err != nil && ctx.Err() == nil && !errors.Is(err, exec.ErrNotFound) {
		chosen, err = b.ask(ctx, onRequest[1]...)
	}
	if err != nil {
		return driver.UpdateList{}, err
	}
	outdated, err := b.outdated(ctx)
	if err != nil {
		return driver.UpdateList{}, err
	}
	// Casks that update themselves. --greedy would name them too, but it also downloads the whole
	// installer of each Cask without a version, to compare it with the installed one.
	greedy, err := b.outdated(ctx, "--cask", "--greedy-auto-updates")
	if err != nil {
		return driver.UpdateList{}, err
	}
	caskVersions, err := b.ask(ctx, "list", "--cask", "--versions")
	if err != nil {
		return driver.UpdateList{}, err
	}

	var list driver.UpdateList
	var failed error
	keep := func(err error) {
		if failed == nil {
			failed = err
		}
	}
	offer := func(ref string, app outdatedApp) {
		update := driver.Update{Ref: ref, Available: app.CurrentVersion, Held: app.Pinned}
		if n := len(app.InstalledVersions); n > 0 {
			update.Version = app.InstalledVersions[n-1]
		}
		keep(list.Offer(update))
	}

	// Like a capture, this names no formula that is there only because another one needs it.
	onRequest := make(map[string]bool)
	for _, name := range strings.Fields(chosen) {
		onRequest[name] = true
	}
	for _, app := range outdated.Formulae {
		if onRequest[app.Name] {
			offer(app.Name, app)
		}
	}
	offered := make(map[string]bool)
	for _, app := range outdated.Casks {
		offered[app.Name] = true
		offer(caskPrefix+app.Name, app)
	}
	for _, app := range greedy.Casks {
		if !offered[app.Name] {
			keep(list.Skip(driver.NotChecked{Ref: caskPrefix + app.Name, Reason: driver.UpdateByItself}))
		}
	}
	for _, line := range strings.Split(caskVersions, "\n") {
		if column := strings.Fields(line); len(column) > 1 && column[len(column)-1] == "latest" {
			keep(list.Skip(driver.NotChecked{Ref: caskPrefix + column[0], Reason: driver.UpdateNoVersion}))
		}
	}
	if failed != nil {
		return driver.UpdateList{}, failed
	}
	return list, nil
}

func (b *BrewDriver) outdated(ctx context.Context, more ...string) (outdatedList, error) {
	var list outdatedList
	out, err := b.ask(ctx, append([]string{"outdated", "--json=v2"}, more...)...)
	if err != nil {
		return list, err
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || list.Formulae == nil || list.Casks == nil {
		return list, fmt.Errorf("%w: brew outdated gave other JSON", driver.ErrUpdatesUnreadable)
	}
	return list, nil
}

// ask runs a brew command that only reads. HOMEBREW_NO_AUTO_UPDATE keeps Homebrew itself as it is.
// The other two variables are the settings of a person who wants --greedy on every call.
func (b *BrewDriver) ask(ctx context.Context, args ...string) (string, error) {
	out, code, err := query.Run(ctx, b.ExecCommand("brew", args...),
		"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_UPGRADE_GREEDY=", "HOMEBREW_UPGRADE_GREEDY_CASKS=")
	if err == nil && code != 0 {
		err = fmt.Errorf("brew %s ended with exit code %d", args[0], code)
	}
	return out, err
}
