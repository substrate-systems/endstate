// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package brew

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/caskmatch"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/query"
	"github.com/Artexis10/endstate/go-engine/internal/macpassword"
)

var (
	_ driver.Updater     = (*BrewDriver)(nil)
	_ driver.StateReader = (*BrewDriver)(nil)
)

// updates are the settings of a brew command that updates one package. Homebrew takes the list that the person saw,
// asks nothing, and ends no app: it would end one with its unsaved work.
var updates = append([]string{"HOMEBREW_NO_ASK=1", "HOMEBREW_NO_UPGRADE_QUIT_CASKS=1"}, onlyReads...)

// States implements driver.StateReader. A formula has no window to close, so it is never open.
func (b *BrewDriver) States(ctx context.Context) (map[string]driver.AppState, error) {
	limited := *b
	limited.ExecCommand = query.Within(ctx, b.ExecCommand)
	var formulae, casks installedList
	var brought *caskmatch.List
	var open map[string]runs
	var errs [4]error
	var calls sync.WaitGroup
	calls.Go(func() { formulae, errs[0] = limited.installed(false, true, true) })
	calls.Go(func() { casks, errs[1] = limited.installed(true, true, true) })
	calls.Go(func() {
		if brought, errs[2] = b.InstalledCasks(ctx); errs[2] == nil {
			open, errs[3] = b.openCasks(ctx, brought)
		}
	})
	calls.Wait()
	if err := errors.Join(errs[0], errs[1], ctx.Err()); err != nil {
		if errors.Is(err, ErrBrewNotAvailable) {
			err = exec.ErrNotFound
		}
		return nil, err
	}
	states := map[string]driver.AppState{}
	for _, one := range formulae.inOrder() {
		states[strings.ToLower(one.ref(false))] = driver.AppState{Versions: one.versions(), OpenKnown: true}
	}
	allows := sync.OnceValues(func() (bool, bool) { return b.allows(ctx) })
	for _, one := range casks.inOrder() {
		state := driver.AppState{Versions: one.versions(), MayNeedPermission: brought == nil}
		if brought != nil {
			state.Name, state.NeedsPermission = brought.Name(one.token), brought.NeedsRoot(one.token, isThere, isLocked)
			err := b.mayStart(brought, one.token, allows)
			state.ByHand, state.NoPermission = errors.Is(err, errUnknownSteps) || errors.Is(err, errAsksLate), errors.Is(err, errNobodyAllows)
			state.MayNeedPermission = !state.NeedsPermission && brought.MayNeedRoot(one.token)
			state.Open = open[one.token].app
			state.OpenKnown = errs[3] == nil && brought.NamesApps(one.token) && (state.Open || !open[one.token].part)
		}
		states[strings.ToLower(one.ref(true))] = state
	}
	return states, nil
}

// filesAt are the files of this Mac that fit pattern, which a cask gives with * and {one,another} as a shell has them.
func filesAt(pattern string) ([]string, error) {
	if before, rest, ok := strings.Cut(pattern, "{"); ok {
		if choices, after, ok := strings.Cut(rest, "}"); ok {
			var files []string
			for choice := range strings.SplitSeq(choices, ",") {
				found, err := filesAt(before + choice + after)
				if err != nil {
					return nil, err
				}
				files = append(files, found...)
			}
			return files, nil
		}
	}
	if below, ok := strings.CutPrefix(pattern, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		pattern = filepath.Join(home, below)
	}
	return filepath.Glob(pattern)
}

// isThere says that this Mac has a file that fits pattern. Without an answer Homebrew asks perhaps.
func isThere(pattern string) bool {
	files, err := filesAt(pattern)
	return err != nil || len(files) > 0
}

// isLocked says that this account may not take away what is at place. Homebrew then asks for an administrator. It
// empties a folder, so what lies in it counts, and for a file the folder around it. Two levels below the folder are
// enough: an app that belongs to another person does so as a whole. A part that is not there yet, or has another name in
// the new version, needs its folder too, when Homebrew says that it puts it there.
func isLocked(place caskmatch.Place) bool {
	files, err := []string{place.Path}, error(nil)
	if place.Pattern {
		files, err = filesAt(place.Path)
	}
	return err != nil || slices.ContainsFunc(files, func(file string) bool {
		info, err := os.Lstat(file)
		around := filepath.Dir(file)
		if os.IsNotExist(err) {
			_, err := os.Stat(around)
			return err == nil && !place.Assumed && !mayChange(around)
		}
		if err != nil {
			return true
		}
		if place.Link != "" {
			if to, err := os.Readlink(file); err != nil || !strings.Contains(to, place.Link) {
				return false
			}
		}
		if !info.IsDir() {
			return !mayChange(around)
		}
		if !place.Pattern && !mayChange(around) {
			return true
		}
		inside, _ := filepath.Glob(filepath.Join(file, "*", "*"))
		return !ownedByMe(file) || slices.ContainsFunc(append(inside, filepath.Join(file, "Contents")), func(part string) bool {
			info, err := os.Lstat(part)
			return err == nil && info.IsDir() && !ownedByMe(part)
		})
	})
}

// allows says whether somebody can give sudo the password in an update, which gets no terminal, and whether that is the
// window of Endstate. Else the person has a program that asks, or sudo needs no password from them. A password of some
// minutes ago does not count there.
func (b *BrewDriver) allows(ctx context.Context) (somebody, window bool) {
	if os.Getenv("SUDO_ASKPASS") != "" {
		return true, false
	}
	if _, err := b.askOther(ctx, "/usr/bin/sudo", "-k", "-n", "/usr/bin/true"); err == nil {
		return true, false
	}
	window = b.CanAsk != nil && b.CanAsk(true)
	return window, window
}

// mayStart is nil when an update of the cask with this token can start: each step of it is known, and somebody can give
// the password where it is needed, before anything is taken away.
func (b *BrewDriver) mayStart(casks *caskmatch.List, token string, allows func() (somebody, window bool)) error {
	if !casks.KnowsSteps(token) {
		return errUnknownSteps
	}
	if !needsRoot(casks, token) {
		return nil
	}
	somebody, window := allows()
	switch {
	case !somebody:
		return errNobodyAllows
	case window && casks.AsksLate(token, isThere, isLocked):
		return errAsksLate
	}
	return nil
}

// needsRoot says that an update of the cask with this token cannot finish without an administrator.
func needsRoot(casks *caskmatch.List, token string) bool {
	return casks.NeedsRoot(token, isThere, isLocked)
}

// ref is the package as a save names it.
func (p installedPackage) ref(cask bool) string {
	name := p.name
	if name == "" {
		name = p.token
	}
	if cask {
		return caskPrefix + name
	}
	return name
}

// versions has one empty text when Homebrew does not say the version.
func (p installedPackage) versions() []string { return []string{p.version} }

// runs says what runs of an app. Only part means that nobody can tell whether the app is open.
type runs struct{ app, part bool }

// openCasks says for the tokens of casks what runs of their apps. macOS itself knows the open apps, also one whose
// launcher became another program. Its list has no program without a window and none of another person, so the list of
// all programs comes with it. That one has the name that each program was started with, which can be a short one.
func (b *BrewDriver) openCasks(ctx context.Context, casks *caskmatch.List) (map[string]runs, error) {
	apps, err := b.askOther(ctx, osascript, "-l", "JavaScript", "-e", runningApps)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(apps) == "" {
		return nil, errors.New("macOS names no open app, not even the Finder")
	}
	programs, err := b.askOther(ctx, ps, "-Axo", "comm=")
	if err != nil {
		return nil, err
	}
	open := map[string]runs{}
	for program := range strings.Lines(apps + "\n" + programs) {
		app, what := appOfProgram(strings.TrimSpace(program))
		if what == (runs{}) {
			continue
		}
		if token, _ := casks.Token(app, ""); token != "" {
			open[token] = runs{open[token].app || what.app, open[token].part || what.part}
		}
	}
	return open, nil
}

const (
	ps        = "/bin/ps"
	osascript = "/usr/bin/osascript"
	// runningApps asks macOS for the path of each open app, and of each other program that it counts among them.
	runningApps = `function run() { ObjC.import("AppKit"); return ObjC.unwrap($.NSWorkspace.sharedWorkspace.runningApplications).map(a => { const at = a.bundleURL.isNil() ? a.executableURL : a.bundleURL; return at.isNil() ? "" : ObjC.unwrap(at.path) }).join("\n") }`
)

// The parts of an app that macOS starts by itself, also while the app is closed: helpers that start at login, widgets
// and services.
var partOfClosedApp = regexp.MustCompile(`^(library|xpcservices)/|\.(appex|xpc)(/|$)`)

// appOfProgram is the app that a program belongs to, and what its running says. program is the app itself, a program
// in it or an app in it. The main program lies in Contents/MacOS.
func appOfProgram(program string) (string, runs) {
	app := outerApp(program)
	if app != "" && app == program {
		return app, runs{app: true}
	}
	rest, below := strings.CutPrefix(strings.ToLower(program[len(app):]), "/contents/")
	if app == "" || !below || partOfClosedApp.MatchString(rest) {
		return "", runs{}
	}
	main, isMain := strings.CutPrefix(rest, "macos/")
	whole := isMain && !strings.Contains(main, "/")
	return app, runs{app: whole, part: !whole}
}

// Installed implements driver.Updater.
func (b *BrewDriver) Installed(ctx context.Context, ref string) ([]string, error) {
	limited := *b
	limited.ExecCommand = query.Within(ctx, b.ExecCommand)
	one, err := limited.installedOne(ref)
	if err != nil || one == nil {
		return nil, err
	}
	return one.versions(), ctx.Err()
}

// installedOne is the installed package of ref, or nil. One of the same name from another tap is another package.
func (b *BrewDriver) installedOne(ref string) (*installedPackage, error) {
	name, cask := parseRef(ref)
	list, err := b.installed(cask, true, true)
	if err != nil {
		if errors.Is(err, ErrBrewNotAvailable) {
			err = exec.ErrNotFound
		}
		return nil, err
	}
	if one, is := list.of(name); is && one.isFrom(name, cask) {
		return &one, nil
	}
	return nil, nil
}

// lookTime ends a look at what is open, when the Mac gives no answer.
const lookTime = time.Minute

var (
	// errUnknownSteps: nobody can say beforehand what Homebrew does in an update.
	errUnknownSteps = errors.New("the cask has a step that Endstate does not know, or Homebrew has no note of what it installed")
	// errNobodyAllows: Homebrew could take parts of the app away before it fails.
	errNobodyAllows = errors.New("the update needs an administrator, and nobody can give the password here")
	// errAsksLate: a no in the window would come when the app is already gone.
	errAsksLate = errors.New("the password is asked for only after a part of the app is gone")
)

// whyNotStarted is the reason of a row whose update did not start, because of what a look directly before it showed.
func whyNotStarted(err error) string {
	switch {
	case errors.Is(err, errUnknownSteps), errors.Is(err, errAsksLate):
		return driver.ReasonUpdateByHand
	case errors.Is(err, errNobodyAllows):
		return driver.ReasonNeedsAdministrator
	}
	return driver.ReasonUpdateFailed
}

// Update implements driver.Updater.
func (b *BrewDriver) Update(ctx context.Context, request driver.UpdateRequest) (driver.UpdateResult, error) {
	old := ""
	if len(request.Installed) > 0 {
		old = request.Installed[0]
	}
	fail := func(reason string, err error) (driver.UpdateResult, error) {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: reason, Version: old}, err
	}
	name, cask := parseRef(request.Ref)
	offers, err := b.outdated(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return fail(driver.ReasonNotAvailable, err)
	}
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	apps := offers.Formulae
	if cask {
		apps = offers.Casks
	}
	at := slices.IndexFunc(apps, func(app outdatedApp) bool { return strings.EqualFold(lastPart(app.Name), lastPart(name)) })
	switch {
	case at < 0, apps[at].CurrentVersion != request.Version:
		return fail(driver.ReasonNotOffered, errors.New("another version than the one of the list is offered now"))
	case apps[at].Pinned:
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonHeldByManager, Version: old}, nil
	}

	kind := "--formula"
	// A no stops Homebrew before it takes anything away only when it cannot finish without the password. It goes on
	// when a service alone needs one.
	stops := false
	if cask {
		kind = "--cask"
		// The download is the long part, and the person can open the app meanwhile. So it comes first, and then the
		// look. A cask without a known app was named as one before the update. So was one with a part that runs already.
		// Each look has a time of its own, because a download can take longer than the time of the run's questions.
		// Without an answer nothing starts.
		looks := func() (runs, error) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookTime)
			defer cancel()
			casks, err := b.InstalledCasks(ctx)
			if err != nil {
				return runs{}, err
			}
			if err := b.mayStart(casks, lastPart(name), func() (bool, bool) { return b.allows(ctx) }); err != nil {
				return runs{}, err
			}
			stops = needsRoot(casks, lastPart(name))
			open, err := b.openCasks(ctx, casks)
			return open[lastPart(name)], err
		}
		before, err := looks()
		if err != nil {
			return fail(whyNotStarted(err), err)
		}
		if text, code, err := query.Change(driver.UpdateWatch{}, b.ExecCommand("brew", "fetch", kind, name), updates...); err != nil || code != 0 {
			return fail(whyNotUpdated(text), cmp.Or(err, fmt.Errorf("brew fetch ended with exit code %d", code)))
		}
		now, err := looks()
		if err != nil {
			return fail(whyNotStarted(err), err)
		}
		if now.app || now.part && !before.part {
			return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonAppOpen, Version: old}, nil
		}
	}
	fail = func(reason string, err error) (driver.UpdateResult, error) {
		return driver.UpdateResult{Status: driver.StatusFailed, Reason: reason, Version: old, Begun: cask}, err
	}
	upgrade := b.ExecCommand("brew", "upgrade", kind, name)
	window := b.passwordWindow(macpassword.Update, name, cask, true)
	window.Give(upgrade)
	text, code, err := query.Change(request.Watch, upgrade, updates...)
	refused, late := window.End()
	if err != nil {
		return fail(driver.ReasonUpdateFailed, err)
	}
	now, readErr := (*installedPackage)(nil), error(nil)
	if now, readErr = b.installedOne(request.Ref); readErr == nil && now != nil {
		old = now.version
	} else {
		old = "" // nobody can say what is there
	}
	why := whyNotUpdated(text)
	// Another cause can also say that Homebrew went on: a cask can name a package that this Mac does not have.
	another := why != driver.ReasonUpdateFailed && why != driver.ReasonNeedsAdministrator
	if stops && macpassword.Missed(text) {
		why = driver.ReasonNeedsAdministrator
	}
	switch {
	case code != 0 && refused && (stops || !another):
		return driver.UpdateResult{Status: driver.StatusSkipped, Reason: driver.ReasonCancelledByUser, Version: old, Begun: late || !stops || another}, nil
	case code != 0:
		return fail(why, fmt.Errorf("brew upgrade ended with exit code %d", code))
	case readErr != nil || now == nil:
		return fail(driver.ReasonUpdateFailed, errors.Join(readErr, errors.New("the package is not in the list any more")))
	case now.version != request.Version:
		return fail(driver.ReasonVersionUnchanged, errors.New("brew upgrade did not bring the version"))
	}
	return driver.UpdateResult{Status: driver.StatusUpdated, Version: now.version}, nil
}

// noAppPermission is what Homebrew says when macOS did not let it change an app in /Applications.
const noAppPermission = "does not have App Management permissions"

// whyNotUpdated reads the output of an update that failed. Homebrew has no exit code for a reason, and does not
// translate its words.
func whyNotUpdated(text string) string {
	for _, known := range []struct{ says, reason string }{
		{"No space left on device", driver.ReasonDiskFull},
		{"Could not resolve host", driver.ReasonUnreachable},
		{"Failed to connect to", driver.ReasonUnreachable},
		{"Download failed", driver.ReasonUnreachable},
		{noAppPermission, driver.ReasonNeedsAppPermission},
	} {
		if strings.Contains(text, known.says) {
			return known.reason
		}
	}
	if macpassword.Missed(text) { // last: Homebrew goes on without the password for a service
		return driver.ReasonNeedsAdministrator
	}
	return driver.ReasonUpdateFailed
}
