// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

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

// freshList lets Homebrew fetch its own list of packages when that is some minutes old. An older Homebrew does not know
// it, and without a connection it takes the list that it has.
const freshList = "HOMEBREW_FORCE_API_AUTO_UPDATE=1"

// noAutoUpdate is the setting of a person who wants to update Homebrew by hand. Then the lists of other taps can be old.
const noAutoUpdate = "HOMEBREW_NO_AUTO_UPDATE"

// ListUpdates asks Homebrew which formulae and Casks have a newer version. Homebrew compares with
// its own copy of the package lists.
func (b *BrewDriver) ListUpdates(ctx context.Context) (driver.UpdateList, error) {
	var chosen string
	var outdated, greedy outdatedList
	var casks installedList
	var errs [4]error
	// This one goes first and alone, because two calls that fetch the list can disturb each other.
	if outdated, errs[1] = b.outdatedNow(ctx); errors.Is(errs[1], exec.ErrNotFound) {
		return driver.UpdateList{}, errs[1]
	}
	var calls sync.WaitGroup
	calls.Go(func() {
		if chosen, errs[0] = b.ask(ctx, onRequest[0]...); mayAskAgain(ctx, errs[0]) {
			chosen, errs[0] = b.ask(ctx, onRequest[1]...)
		}
	})
	// Casks that update themselves. --greedy would name them too, but it also downloads the whole
	// installer of each Cask without a version, to compare it with the installed one.
	calls.Go(func() { greedy, errs[2] = b.outdated(ctx, casksByThemselves...) })
	calls.Go(func() {
		limited := *b
		limited.ExecCommand = query.Within(ctx, b.ExecCommand)
		casks, errs[3] = limited.installed(true, true, true)
	})
	calls.Wait()
	// Without its list of packages, Homebrew fetches it, and two calls can then disturb each other.
	if errs[0] == nil && mayAskAgain(ctx, errs[1]) {
		outdated, errs[1] = b.outdated(ctx)
	}
	if errs[0] == nil && errs[1] == nil && mayAskAgain(ctx, errs[2]) {
		greedy, errs[2] = b.outdated(ctx, casksByThemselves...)
	}
	// To the list of casks, a command that ctx ended is one that failed.
	if err := cmp.Or(errs[0], errs[1], errs[2], ctx.Err(), errs[3]); err != nil {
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
	offeredFormulae := make(map[string]bool)
	for _, app := range outdated.Formulae {
		if onRequest[app.Name] {
			offeredFormulae[app.Name] = true
			offer(app.Name, app)
		}
	}
	oldTaps := os.Getenv(noAutoUpdate) != ""
	for name := range strings.FieldsSeq(chosen) {
		if oldTaps && withTap(name) && !offeredFormulae[name] {
			keep(list.Skip(driver.NotChecked{Ref: name, Reason: driver.UpdateOldList}))
		}
	}
	// The other answers have the token alone. A capture names a cask of another tap in full.
	cask := func(token string) string {
		one, _ := casks.of(token)
		return caskPrefix + cmp.Or(one.name, token)
	}
	offered := make(map[string]bool)
	for _, app := range outdated.Casks {
		offered[app.Name] = true
		offer(cask(app.Name), app)
	}
	for _, app := range greedy.Casks {
		if !offered[app.Name] {
			offered[app.Name] = true
			keep(list.Skip(driver.NotChecked{Ref: cask(app.Name), Reason: driver.UpdateByItself}))
		}
	}
	for _, one := range casks.inOrder() {
		// A cask without any version is one that Homebrew cannot read, or whose version it did not say.
		if one.version == "latest" || one.version == "" && !offered[one.token] {
			keep(list.Skip(driver.NotChecked{Ref: cask(one.token), Reason: driver.UpdateNoVersion}))
		} else if oldTaps && withTap(one.name) && !offered[one.token] {
			keep(list.Skip(driver.NotChecked{Ref: cask(one.token), Reason: driver.UpdateOldList}))
		}
	}
	if failed != nil {
		return driver.UpdateList{}, failed
	}
	return list, nil
}

var casksByThemselves = []string{"--cask", "--greedy-auto-updates"}

// mayAskAgain says whether a second question can have an answer.
func mayAskAgain(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() == nil && !errors.Is(err, exec.ErrNotFound)
}

func (b *BrewDriver) outdated(ctx context.Context, more ...string) (outdatedList, error) {
	return readOutdated(b.ask(ctx, append([]string{"outdated", "--json=v2"}, more...)...))
}

// outdatedNow is outdated with the lists of now. As for any person who types it, Homebrew then updates itself and the
// other taps when the last time was a day ago. Nobody else does that for a person without a terminal, and an old
// Homebrew can stop working after an update of macOS. That can take longer than ctx, and then goes on.
func (b *BrewDriver) outdatedNow(ctx context.Context) (outdatedList, error) {
	return readOutdated(answerOf("brew outdated")(query.RunToEnd(ctx, b.ExecCommand("brew", "outdated", "--json=v2"), append([]string{freshList}, notGreedy...)...)))
}

func readOutdated(out string, err error) (outdatedList, error) {
	var list outdatedList
	if err != nil {
		return list, err
	}
	// Before it, an older Homebrew can tell of its own update.
	if at := strings.Index("\n"+out, "\n{"); at > 0 {
		out = out[at:]
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || list.Formulae == nil || list.Casks == nil {
		return list, fmt.Errorf("%w: brew outdated gave other JSON", driver.ErrUpdatesUnreadable)
	}
	return list, nil
}

// ask runs a brew command that only reads.
func (b *BrewDriver) ask(ctx context.Context, args ...string) (string, error) {
	return b.askOther(ctx, "brew", args...)
}

func (b *BrewDriver) askOther(ctx context.Context, program string, args ...string) (string, error) {
	return b.askWith(ctx, onlyReads, program, args...)
}

func (b *BrewDriver) askWith(ctx context.Context, env []string, program string, args ...string) (string, error) {
	return answerOf(program + " " + args[0])(query.Run(ctx, b.ExecCommand(program, args...), env...))
}

func answerOf(question string) func(string, int, error) (string, error) {
	return func(out string, code int, err error) (string, error) {
		if err == nil && code != 0 {
			err = fmt.Errorf("%s ended with exit code %d", question, code)
		}
		return out, err
	}
}
