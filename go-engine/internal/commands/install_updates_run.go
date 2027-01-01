// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

const (
	updateNotStarted = "not_started"

	answerGiven    = "given"
	answerRefused  = "refused"
	answerNotAsked = "not_asked"
	answerUnknown  = "unknown"
)

// installedTimeLimit ends a question to a package manager, never an update.
const installedTimeLimit = 2 * time.Minute

// updateRun installs the updates of a file, one app after the other.
type updateRun struct {
	ctx      context.Context // its end stops every question to a package manager, and no update
	facts    updateFacts
	emitter  *events.Emitter
	stopFile string
	stopped  bool
	locked   bool // the file of the lock is held, so this run may write the saves
	asks     []PermissionAsk
}

// stop says whether the person wants no further app: they asked for it, or nobody reads the events any
// more. A permission window would then come from a program that is no longer on the screen.
func (r *updateRun) stop() bool {
	r.stopped = r.stopped || r.emitter.Closed() || fileExists(r.stopFile)
	return r.stopped
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Lstat(path)
	return err == nil
}

// installSeenUpdates is `install-updates` without --dry-run.
func installSeenUpdates(rows []AvailableUpdate, flags InstallUpdatesFlags) (interface{}, *envelope.Error) {
	ctx, stopWaiting := context.WithCancel(context.Background())
	defer stopWaiting()
	run := updateRun{ctx: ctx, emitter: events.NewEmitter(buildRunID("install-updates"), flags.Events == "jsonl"), stopFile: flags.StopFile}

	waits := make(chan struct{})
	go run.watchStopFile(ctx, waits, stopWaiting)
	release, busy, ok := takePackageManagers(ctx, sayThatItWaits(run.emitter, "install-updates"), false)
	close(waits)
	if busy != nil {
		return nil, busy
	}
	if ok {
		defer release()
		if run.locked = holdsLock(); run.locked {
			clearLeftFiles()
		}
	}
	run.stopped = !ok

	facts, failure := readUpdateFacts(ctx, rows) // after a stop it asks no package manager
	if failure != nil {
		return nil, failure
	}
	run.facts = facts
	apps, asks := run.facts.planUpdates(rows)
	for i := range asks {
		asks[i].Answer = answerNotAsked
	}
	run.asks = asks

	run.emitter.EmitPhase("install-updates")
	for i, planned := range apps {
		at := slices.IndexFunc(rows, func(row AvailableUpdate) bool { return row.Source == planned.Source && row.Ref == planned.Ref })
		apps[i] = run.update(rows[at], planned)
		apps[i].seeNewVersion(false)
		if apps[i].RebootRequired {
			if err := recordRestart(apps[i]); err != nil {
				run.warn("the restart that an app asks for could not be recorded", err)
			}
		}
		emitUpdatedApp(run.emitter, apps[i])
	}
	result := InstallUpdatesResult{
		Stopped: run.stopped, Permission: PermissionQuestions{Asks: run.asks}, Apps: apps, Summary: countUpdatedApps(apps),
	}
	run.save(&result, ok)
	emitUpdateSummary(run.emitter, result.Summary)
	return result, nil
}

// watchStopFile ends the wait for another run when the person stops this one.
func (r *updateRun) watchStopFile(ctx context.Context, waits <-chan struct{}, stopWaiting func()) {
	for {
		select {
		case <-waits:
			return
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
			if fileExists(r.stopFile) {
				stopWaiting()
				return
			}
		}
	}
}

// warn writes for a person at a terminal. With events, the terminal belongs to them.
func (r *updateRun) warn(what string, err error) {
	if err != nil && !r.emitter.Enabled() {
		fmt.Fprintf(os.Stderr, "Warning: %s\n", terminal.Line(fmt.Sprintf("%s: %v", what, err)))
	}
}

// update brings one app to its new version, when nothing has changed that forbids it.
func (r *updateRun) update(row AvailableUpdate, planned UpdatedApp) UpdatedApp {
	notStarted := func(app UpdatedApp) UpdatedApp {
		app.Status, app.Reason, app.Message, app.CanRetry = updateNotStarted, "stopped", "", true
		return app
	}
	stopped := r.stop()
	ctx, cancel := context.WithTimeout(r.ctx, installedTimeLimit)
	defer cancel()
	// The person can have closed or changed the app since the start of the run.
	r.facts.look(ctx, []AvailableUpdate{row})
	app := r.facts.decide(row)
	app.Ask = planned.Ask
	app.InstalledVersion = cmp.Or(r.facts.states[row.Source][strings.ToLower(row.Ref)].Versions...)
	if stopped {
		if app.Status == updateToDo {
			return notStarted(app)
		}
		return app
	}
	waits := app.Source == "winget" && app.Reason == driver.ReasonRebootRequired // it can have the new version already
	if app.Status != updateToDo && !waits {
		return app
	}
	manager, err := r.facts.updater(app.Source)
	var installed []string
	if err == nil {
		installed, err = manager.Installed(ctx, app.Ref)
	}
	if err == nil {
		app.InstalledVersion = cmp.Or(installed...)
		if status, reason := compareInstalled(row, installed); status == driver.StatusPresent || status != "" && !waits {
			app.Status, app.Reason, app.Message, app.CanRetry = status, reason, "", false
			return app
		}
	}
	if waits {
		return app
	}
	if err != nil {
		r.warn("the installed version of "+app.Ref+" could not be read", err)
		app.Status, app.Reason, app.CanRetry = driver.StatusFailed, driver.ReasonVersionNotRead, true
		app.Message = app.explain(r.facts.goos)
		if notInstalled(err) {
			app.Reason, app.CanRetry = driver.ReasonNotAvailable, false
		} else if reason := failureReason(err); reason == driver.ReasonUnreachable {
			app.Reason = reason
		}
		return app
	}

	if app.Permission != permissionNotNeeded {
		if app.Ask == 0 { // it was open when the run began
			app.Ask = len(r.asks) + 1
			r.asks = append(r.asks, permissionAsk(app.Ask, app))
			r.asks[app.Ask-1].Answer = answerNotAsked
		}
		r.emitter.EmitWaitingFor("permission", app.Ask, "", events.WaitingItem{ID: app.Ref, Driver: app.Source})
	}
	// Nobody may have seen a dry run, so the event, or the terminal, says too that the app can be open.
	if app.Message != "" && !r.emitter.Enabled() {
		fmt.Fprintln(os.Stderr, terminal.Line(app.Message))
	}
	r.emitter.EmitItemWithReboot(app.Ref, app.Source, "updating", "", app.Message, app.Name, false)
	app.Message = ""
	if r.stop() { // these events found nobody
		return notStarted(app)
	}
	watch := watchInstaller(r.emitter, app)
	result, err := manager.Update(ctx, driver.UpdateRequest{Ref: app.Ref, Version: row.Available, Installed: installed, Watch: watch.watch()})
	watch.close()
	r.warn("the update of "+app.Ref+" did not work", err)
	if result.Reason == driver.ReasonClosedOrNotAllowed && app.Permission == permissionNotNeeded {
		result.Reason = driver.ReasonInstallerClosed
	}
	app.finish(result, installed, r.facts.goos)
	if app.Ask > 0 {
		r.asks[app.Ask-1].Answer = watch.answer(app)
	}
	return app
}

func (f *updateFacts) updater(source string) (driver.Updater, error) {
	manager, err := updateDriverFn(f.goos, source)
	if err != nil {
		return nil, err
	}
	updater, ok := manager.(driver.Updater)
	if !ok {
		return nil, errors.New("the package manager updates no app")
	}
	return updater, nil
}

func (a UpdatedApp) title() string { return cmp.Or(a.Name, a.Ref) }

// finish writes what the package manager did into the row.
func (a *UpdatedApp) finish(result driver.UpdateResult, before []string, goos string) {
	a.Status, a.Reason, a.InstalledVersion, a.RebootRequired, a.CheckApp = result.Status, result.Reason, result.Version, result.RebootRequired, result.Begun
	cancelled := a.Status == driver.StatusSkipped && slices.Contains([]string{driver.ReasonCancelledByUser, driver.ReasonInstallerClosed, driver.ReasonClosedOrNotAllowed}, a.Reason)
	is := func(version string) bool { return sameVersion(a.Source, version, a.InstalledVersion) }
	changed := !slices.ContainsFunc(before, is)
	if len(before) == 0 || slices.Contains(before, "") { // nobody could read the old version
		changed = is(a.Available)
	}
	changed = changed && a.InstalledVersion != ""
	a.seeNewVersion(changed)
	if (a.Status == driver.StatusFailed || cancelled) && changed {
		// Something failed, and the app has another version all the same. Another try would find nothing to do.
		if cancelled {
			a.Status, a.Reason = driver.StatusFailed, driver.ReasonUpdateFailed
		}
		a.CanRetry = false
		a.Message = fmt.Sprintf("The update of %s reported an error, and version %s is there. Check that the app works.", a.title(), a.InstalledVersion)
		return
	}
	a.CanRetry = slices.Contains([]string{
		driver.ReasonCancelledByUser, driver.ReasonInstallerClosed, driver.ReasonClosedOrNotAllowed, driver.ReasonVersionNotRead, driver.ReasonAppOpen, driver.ReasonUnreachable, driver.ReasonDiskFull, driver.ReasonInstallerBusy,
		driver.ReasonRebootRequired, driver.ReasonVersionUnchanged, driver.ReasonUpdateFailed, driver.ReasonNeedsAppPermission,
	}, a.Reason) || a.Reason == driver.ReasonNeedsAdministrator && goos == "darwin" // the next password can be right
	a.Message = a.explain(goos)
}

// seeNewVersion notes that a row without the status updated has a new version all the same. there says that
// the run saw it change; else its text has to be the offered one. A new build of Flatpak can have the text of the old one.
func (a *UpdatedApp) seeNewVersion(there bool) {
	there = there || a.NewVersionPresent || a.Status == driver.StatusPresent ||
		a.InstalledVersion != "" && a.Version != a.Available && sameVersion(a.Source, a.InstalledVersion, a.Available)
	a.NewVersionPresent = there && a.Status != driver.StatusUpdated
}

func sameVersion(source, a, b string) bool {
	return a == b || source == "chocolatey" && chocolatey.SameVersion(a, b)
}

// stays names the version of an app that was not updated, when somebody saw it.
func (a *UpdatedApp) stays() string {
	switch {
	case a.CheckApp && a.InstalledVersion != "":
		// Homebrew keeps the old version in its list, also when it could not put the app back.
		return " Homebrew still lists version " + a.InstalledVersion + ". Check that the app opens."
	case a.CheckApp:
		return " Check that the app opens."
	case a.InstalledVersion == "":
		return ""
	}
	return " The app is still on version " + a.InstalledVersion + "."
}

// explain is the sentence for the person. It names a version only when somebody saw it afterwards,
// and holds no text of a package manager.
func (a *UpdatedApp) explain(goos string) string {
	stays := a.stays()
	if a.Status == driver.StatusUpdated {
		if a.Open != nil && *a.Open {
			return a.title() + " is open. It uses the new version after you close it and open it again."
		}
		return ""
	}
	switch a.Reason {
	case driver.ReasonCancelledByUser:
		if !a.CheckApp && a.InstalledVersion != "" {
			stays = " The app stays on version " + a.InstalledVersion + "."
		}
		system := "Endstate"
		switch goos {
		case "windows":
			system = "Windows"
		case "darwin":
			return "The update of " + a.title() + " needs the password of this Mac, and did not get it." + stays
		}
		return system + " did not get your yes." + stays
	case driver.ReasonInstallerClosed:
		return a.title() + " was not updated: its installer was closed or stopped." + stays
	case driver.ReasonClosedOrNotAllowed:
		return a.title() + " was not updated: its installer was closed, or permission was not given." + stays
	case driver.ReasonVersionNotRead:
		return "Endstate could not read which version of " + a.title() + " is installed, so it started nothing."
	case driver.ReasonAppOpen:
		return isOpen(a.title())
	case driver.ReasonNotOffered:
		return "The source no longer has this version of " + a.title() + ". Look for updates again." + stays
	case driver.ReasonUnreachable:
		return "The source of " + a.title() + " did not answer. Check the connection to the internet, then try again." + stays
	case driver.ReasonNeedsAppPermission:
		return "macOS does not let Endstate change " + a.title() + ". Allow Endstate in System Settings, Privacy & Security, App Management, then try again." + stays
	case driver.ReasonNeedsAdministrator:
		if goos == "darwin" {
			return "The update of " + a.title() + " needs the password of an administrator, and the right one did not come. Try again with the password, or update it in the app itself or with Homebrew." + stays
		}
		return "Your account may not update " + a.title() + ". Ask an administrator of this computer to update it." + stays
	case driver.ReasonBlockedByPolicy:
		return "A rule of your organisation does not allow the update of " + a.title() + ". Ask the person who manages this computer." + stays
	case driver.ReasonDiskFull:
		return "The disk has too little space for the update of " + a.title() + "." + stays
	case driver.ReasonInstallerBusy:
		return "Windows was busy with another installation. Try again when it has ended." + stays
	case driver.ReasonRebootRequired:
		return waitsForRestart(a.title())
	case driver.ReasonVersionUnchanged:
		if a.InstalledVersion == "" {
			return "The update of " + a.title() + " ended without an error, but Endstate could not read which version is installed now."
		}
		return "The update of " + a.title() + " ended without an error, and there is no new version." + stays
	case driver.ReasonUpdateByHand:
		return a.title() + " has to be updated by hand." + stays
	case driver.ReasonUpdateFailed:
		return "The update of " + a.title() + " did not work." + stays
	}
	return ""
}

func isOpen(name string) string { return name + " is open. Close it, then try again." }

func waitsForRestart(name string) string {
	return name + " waits for a restart. Choose Restart in Windows; switching off and on is not enough."
}

// answer says what the person answered. The engine sees only the windows that it opens itself.
func (w *installerWatch) answer(app UpdatedApp) string {
	switch cancelled := app.Reason == driver.ReasonCancelledByUser; {
	case w.asked && w.started:
		return answerGiven
	case w.asked && cancelled:
		return answerRefused
	case !w.asked && !w.started:
		return answerNotAsked
	case w.asked || app.Source == "chocolatey":
		return answerUnknown
	case cancelled:
		return answerRefused
	case app.Status == driver.StatusUpdated && app.Permission == permissionNeeded:
		return answerGiven
	case app.Reason == driver.ReasonUpdateByHand: // the uninstaller failed because it could not ask
		return answerNotAsked
	}
	return answerUnknown
}
