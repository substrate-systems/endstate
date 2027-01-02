// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/proclist"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// Winget and Chocolatey start the uninstaller of the app's maker. It decides alone what it deletes, and Endstate
// cannot see before what that is, nor take it back. So an undo leaves these apps and names them, and only
// `rollback --remove-apps` removes the ones that the person picked.

// Codes of the warnings of a removal.
const (
	warningAppLeft         = "package_left"
	warningAppRunning      = "app_running"
	warningRemovalUnknown  = "removal_unknown" // nobody knows yet whether the app is gone
	warningRemovalFailed   = "removal_failed"
	warningUninstallerOpen = "uninstaller_open" // the app is gone, and its uninstaller waits all the same
)

const (
	laterSetupWarning      = "Endstate added these apps. A later setup can use them too."
	uninstallerDataWarning = "The uninstaller of an app can delete what the app kept on this computer, such as chats, sign-ins, files in its folder and its settings in the registry, also from before the setup."
	// Homebrew does what the cask of an app says, and that can be a program of the app's maker.
	caskDataWarning = "Homebrew can start the uninstaller of an app. It can delete what the app kept on this computer, also from before the setup."
)

// uninstallerNotice says what an uninstaller can delete before the first one starts. A preview says it too, but nobody
// has to ask for one.
type uninstallerNotice struct {
	emitter *events.Emitter
	said    bool
}

// before is for the one app whose uninstaller starts next. With events, the terminal belongs to them.
func (n *uninstallerNotice) before(backend, ref, caveat string) {
	if n == nil {
		return
	}
	switch {
	case n.emitter.Enabled():
		if !n.said {
			n.emitter.EmitPhase("restore")
		}
		n.emitter.EmitItem(ref, backend, "removing", "", caveat, "")
	case !n.said:
		fmt.Fprintln(os.Stderr, caveat)
	}
	n.said = true
}

// beforeCask is before for a package of Homebrew. A formula has no uninstaller.
func (n *uninstallerNotice) beforeCask(backend, ref string) {
	if backend == string(bootstrap.BackendBrew) && isCaskRef(ref) {
		n.before(backend, ref, caskDataWarning)
	}
}

// packagesWarning says what an undo of these packages can delete and what it leaves.
func packagesWarning(refs []string) string {
	if slices.ContainsFunc(refs, isCaskRef) {
		return caskDataWarning + " " + untrackedDepsWarning
	}
	return untrackedDepsWarning
}

var (
	// removalLook is how long a removal waits for an app to leave the list after its package manager ended.
	removalLook = time.Minute
	// removalPause is the time between two looks.
	removalPause = 3 * time.Second
	// removalQuestion is how long one question to a package manager can take.
	removalQuestion = 2 * time.Minute
)

// recordedBackend is the package manager of a generation. An early one names none and means that of the system.
func recordedBackend(g *provision.Generation) string {
	backend := strings.ToLower(strings.TrimSpace(g.Backend))
	if backend == "" && hostOSFn() == "windows" {
		return "winget"
	}
	return backend
}

func startsUninstallers(backend string) bool {
	return backend == "winget" || backend == string(bootstrap.BackendChocolatey)
}

// splitStayingApps takes the generations whose apps an undo leaves out of the ones that it takes back.
func splitStayingApps(selected []*provision.Generation) (rest, staying []*provision.Generation) {
	for _, g := range selected {
		if startsUninstallers(recordedBackend(g)) {
			staying = append(staying, g)
		} else {
			rest = append(rest, g)
		}
	}
	return rest, staying
}

// appsStay names each app that an undo leaves, with the command that shows what its removal can delete.
func appsStay(staying []*provision.Generation) (left []CommandWarning) {
	for _, group := range groupRollbackGenerations(staying) {
		for _, pkg := range group.packages {
			preview, _ := removalPreviewCommand(hostOSFn(), group.backend+":"+pkg.Ref).line()
			left = append(left, CommandWarning{Code: warningAppLeft, Driver: group.backend, Ref: pkg.Ref,
				Message:      fmt.Sprintf("The undo does not remove %s. This setup added it, and a later setup can use it too.", pkg.Ref),
				TerminalHint: "To remove it, read first what its uninstaller can delete: " + preview})
		}
	}
	return left
}

// closeRuns records that the runs of these apps are undone. It gives the last generation that it wrote, or 0.
func closeRuns(runID string, flags RollbackFlags, staying []*provision.Generation) (number int, err error) {
	closed := map[string]bool{"": true}
	for _, g := range staying {
		run := flags.reverting // the newest run, unless the undo of its preferences closes it
		if flags.selection.target != nil {
			if run = g.RunID; flags.selection.begun[run] {
				continue
			}
		}
		if closed[run] {
			continue
		}
		closed[run] = true
		if number, err = appendRollbackGenerationRemoved(runID, recordedBackend(g), nil, false, run); err != nil {
			return number, err
		}
	}
	return number, nil
}

// checkRemoval refuses what this form of the command cannot follow.
func (flags RollbackFlags) checkRemoval() *envelope.Error {
	switch {
	case flags.To != "" || flags.EnableRestore:
		return envelope.NewError(envelope.ErrManifestValidationError, "--remove-apps only removes apps. Use it without --to and --enable-restore.").
			WithRemediation("Undo the run first, then remove the apps.")
	case flags.RemoveApps == allOfRun && flags.RunID == "":
		return envelope.NewError(envelope.ErrManifestValidationError, "--remove-apps all needs --run-id.")
	case !flags.DryRun && !flags.Confirm:
		return envelope.NewError(envelope.ErrConfirmationRequired, uninstallerDataWarning+" Use --confirm to remove these apps, or --dry-run to read first which ones are open.")
	}
	return nil
}

// allOfRun picks every app of the run.
const allOfRun = "all"

// pickedApps finds the apps in the history, closed runs too, from the newest to the oldest. later are those that a
// newer run added again. Nothing changes when a name is wrong.
func (flags RollbackFlags) pickedApps() (picked []rollbackDriverGroup, later []CommandWarning, failure *envelope.Error) {
	all, err := provision.List()
	if err != nil {
		return nil, nil, envelope.NewError(envelope.ErrInternalError, "Cannot read provisioning history.")
	}
	key := func(backend string, pkg provision.PackageRecord) string {
		return place{backend, pkg.Ref}.key() + "\x00" + pkg.Source
	}
	removed, undone, again, found := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	runThere := false
	var apps []*provision.Generation // one for each app
	for _, g := range all {
		if g.Rollback && g.RevertsRunID != "" {
			undone[g.RevertsRunID] = true
		}
		inRun := flags.RunID == "" || g.RunID == flags.RunID
		runThere = runThere || inRun && !g.Rollback
		backend := recordedBackend(g)
		if !startsUninstallers(backend) {
			continue
		}
		if g.Rollback {
			for _, pkg := range rollbackRecords(backend, g.RemovedPackages, g.RemovedRefs) {
				removed[key(backend, pkg)] = true
			}
			continue
		}
		for _, pkg := range rollbackRecords(backend, g.AddedPackages, g.AddedRefs) {
			id := key(backend, pkg)
			switch {
			case pkg.Ref == "" || removed[id] || found[id]:
			case inRun:
				found[id] = true
				apps = append(apps, &provision.Generation{Backend: backend, AddedPackages: []provision.PackageRecord{pkg}})
			case !undone[g.RunID]:
				again[id] = true
			}
		}
	}
	if !runThere {
		return nil, nil, envelope.NewError(envelope.ErrGenerationNotFound, "The history has no such run.").
			WithRemediation("Run 'endstate generations' to see the runs.")
	}
	if flags.RemoveApps == allOfRun {
		apps = slices.DeleteFunc(apps, func(g *provision.Generation) bool {
			pkg := g.AddedPackages[0]
			if !again[key(g.Backend, pkg)] {
				return false
			}
			later = append(later, CommandWarning{Code: warningAppLeft, Driver: g.Backend, Ref: pkg.Ref,
				Message: fmt.Sprintf("Endstate leaves %s, because a later setup added it again.", pkg.Ref)})
			return true
		})
		return groupRollbackGenerations(apps), later, nil
	}
	wanted := map[string]bool{}
	for _, name := range strings.Split(flags.RemoveApps, ",") {
		source, ref, _ := strings.Cut(strings.TrimSpace(name), ":")
		app := place{source, ref}.key()
		if !slices.ContainsFunc(apps, func(g *provision.Generation) bool { return place{g.Backend, g.AddedPackages[0].Ref}.key() == app }) {
			return nil, nil, envelope.NewError(envelope.ErrManifestValidationError, "--remove-apps names an app that Endstate did not add, or that it has removed already. Nothing was changed.").
				WithDetail(map[string]string{"app": strings.TrimSpace(name)}).
				WithRemediation("Write each app as source:ref, for example winget:Example.Notes, with commas between them.")
		}
		wanted[app] = true
	}
	apps = slices.DeleteFunc(apps, func(g *provision.Generation) bool { return !wanted[place{g.Backend, g.AddedPackages[0].Ref}.key()] })
	return groupRollbackGenerations(apps), nil, nil
}

// removeApps removes the picked apps, one after the other, and records what is gone.
func removeApps(flags RollbackFlags) (interface{}, *envelope.Error) {
	groups, later, failure := flags.pickedApps()
	if failure != nil {
		return nil, failure
	}
	res := &RollbackResult{DryRun: flags.DryRun, Backend: rollbackResultBackend(groups, nil), Warnings: later}
	if len(groups) == 0 {
		res.Warning = "This run has no app that --remove-apps can remove."
		return res, nil
	}
	caveat := uninstallerDataWarning + removalOfChocolatey(groups)
	if flags.DryRun {
		res.RemovedRefs = flattenRollbackGroupRefs(groups)
		res.Warning = laterSetupWarning + " " + caveat + " " + untrackedDepsWarning
		res.Warnings = append(res.Warnings, openApps(groups)...)
		return res, nil
	}
	r := &removal{res: res, runID: buildRunID("rollback"), notice: flags.notice, caveat: caveat}
	for _, group := range groups {
		if failure := r.removeGroup(group); failure != nil {
			res.Partial = true
			return res, failure
		}
	}
	if r.unavailable != nil && len(groups) == 1 && groups[0].backend == "winget" && len(res.RemovedRefs) == 0 {
		return nil, wingetRollbackUnavailable(r.unavailable)
	}
	if len(r.notStarted) > 0 {
		says := "Endstate did not begin to remove " + strings.Join(r.notStarted, ", ") + "."
		if at := slices.IndexFunc(res.Warnings, func(w CommandWarning) bool { return w.Code == warningRemovalUnknown }); at >= 0 {
			res.Warnings[at].Message += " " + says
		} else {
			res.Warnings = append(res.Warnings, CommandWarning{Code: warningRemovalFailed, Message: "An uninstaller is still open. " + says})
		}
	}
	res.Partial = len(res.FailedRefs) > 0
	if len(res.RemovedRefs) > 0 {
		res.Warning = strings.TrimSpace(res.Warning + " " + untrackedDepsWarning)
	} else if res.Partial {
		first := slices.IndexFunc(res.Warnings, func(w CommandWarning) bool { return w.Code != warningAppLeft })
		advice := "Close the app and try again, or remove it in the settings of Windows."
		if res.Warnings[first].Code == warningRemovalUnknown {
			advice = "If its uninstaller shows a window, answer it there. Then remove the app again: Endstate looks first whether it is gone."
		}
		return res, envelope.NewError(envelope.ErrRollbackFailed, res.Warnings[first].Message).
			WithDetail(map[string]string{"failed": strings.Join(res.FailedRefs, ", ")}).WithRemediation(advice)
	}
	return res, nil
}

// removalOfChocolatey says what becomes of the service that brought the apps. Other programs can need it, so it
// goes only when the person picked it itself.
func removalOfChocolatey(groups []rollbackDriverGroup) string {
	switch itself, brought := chocolateyIn(groups); {
	case itself:
		return " The removal of Chocolatey itself can also delete apps that came through it."
	case brought:
		return " " + chocolateyStays
	}
	return ""
}

const chocolateyStays = "Chocolatey itself stays on this computer."

// chocolateyIn says whether Chocolatey itself is one of these apps, and whether it brought one of them.
func chocolateyIn(groups []rollbackDriverGroup) (itself, brought bool) {
	for _, group := range groups {
		for _, pkg := range group.packages {
			itself = itself || strings.EqualFold(pkg.Ref, "Chocolatey.Chocolatey") || group.backend == string(bootstrap.BackendChocolatey) && strings.EqualFold(pkg.Ref, "chocolatey")
			brought = brought || group.backend == string(bootstrap.BackendChocolatey)
		}
	}
	return itself, brought
}

// withChocolatey adds to what an undo says that Chocolatey stays with the apps that it brought. The setup can have
// brought it, and no record says so. When it is one of the apps, its own warning names it.
func withChocolatey(warning string, staying []*provision.Generation) string {
	if itself, brought := chocolateyIn(groupRollbackGenerations(staying)); brought && !itself {
		return strings.TrimSpace(warning + " " + chocolateyStays)
	}
	return warning
}

// removal is one run of removeApps.
type removal struct {
	res         *RollbackResult
	runID       string
	notice      *uninstallerNotice
	caveat      string
	unavailable error    // of a package manager that is not there
	goesOn      bool     // an uninstaller runs for which nobody waits any more
	notStarted  []string // the apps after it
}

func (r *removal) fail(backend, ref, code, format string, args ...any) {
	r.res.FailedRefs = append(r.res.FailedRefs, ref)
	r.res.Warnings = append(r.res.Warnings, CommandWarning{Code: code, Driver: backend, Ref: ref, Message: fmt.Sprintf(format, args...)})
}

// unknown is for an app that can be gone at any moment.
func (r *removal) unknown(backend, ref string) {
	r.fail(backend, ref, warningRemovalUnknown, "Endstate does not know yet whether %s is gone. Its uninstaller may still be open and wait for you.", ref)
}

func (r *removal) removeGroup(group rollbackDriverGroup) *envelope.Error {
	var gone []provision.PackageRecord
	failed := len(r.res.FailedRefs)
	manager, err := r.manager(group.backend)
	if err != nil {
		r.unavailable = err
		for _, pkg := range group.packages {
			r.fail(group.backend, pkg.Ref, warningRemovalFailed, "Endstate found no %s on this computer, so it did not remove %s.", group.backend, pkg.Ref)
		}
		return nil
	}
	oneCall := false // the apps of the group go together, so each of them can be gone
	if together, ok := manager.(driver.GroupChanger); ok {
		var refs []string
		for _, pkg := range group.packages {
			refs = append(refs, pkg.Ref)
		}
		together.Together(refs)
		oneCall = !hasAdministratorRightsFn()
	}
	began := false
	for _, pkg := range group.packages {
		if r.goesOn {
			now, err := []string{""}, error(nil)
			if began && oneCall {
				now, err = copiesOf(manager, pkg)
			}
			switch {
			case err == nil && len(now) == 0:
				gone = append(gone, pkg)
			case began && oneCall:
				r.unknown(group.backend, pkg.Ref)
			default:
				r.res.FailedRefs = append(r.res.FailedRefs, pkg.Ref)
				r.notStarted = append(r.notStarted, pkg.Ref)
			}
			continue
		}
		began = true
		if r.remove(manager, group.backend, pkg) {
			gone = append(gone, pkg)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	var refs []string
	for _, pkg := range gone {
		refs = append(refs, pkg.Ref)
	}
	r.res.RemovedRefs = append(r.res.RemovedRefs, refs...)
	number, err := appendRollbackGenerationRemoved(r.runID, group.backend, refs, len(r.res.FailedRefs) > failed, "", gone)
	if err != nil {
		return provenanceWriteError(err)
	}
	r.res.NewGeneration = number
	return nil
}

func (r *removal) manager(backend string) (driver.SourceUninstaller, error) {
	uninstaller, err := resolveRollbackUninstaller(backend, nil, nil)
	if err != nil {
		return nil, err
	}
	manager, ok := uninstaller.(driver.SourceUninstaller)
	if !ok {
		return nil, fmt.Errorf("the backend %q cannot remove a picked app", backend)
	}
	return manager, nil
}

func copiesOf(manager driver.SourceUninstaller, pkg provision.PackageRecord) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), removalQuestion)
	defer cancel()
	return manager.Copies(ctx, pkg.Ref, pkg.Source)
}

// remove says whether the app is gone. An app that went before, by hand or after an earlier removal, is gone too, and
// then nothing starts.
func (r *removal) remove(manager driver.SourceUninstaller, backend string, pkg provision.PackageRecord) bool {
	before, err := copiesOf(manager, pkg)
	if err != nil {
		if notInstalled(err) {
			r.unavailable = err
		}
		r.fail(backend, pkg.Ref, warningRemovalFailed, "Endstate could not read whether %s is installed, so it started nothing.", pkg.Ref)
		return false
	}
	if len(before) == 0 {
		return true
	}
	r.res.Warning = r.caveat
	r.notice.before(backend, pkg.Ref, r.caveat)
	result, ended, err := followRemoval(manager, backend, pkg)
	if !ended {
		r.goesOn = true
		if now, err := copiesOf(manager, pkg); err == nil && len(now) == 0 {
			r.res.Warnings = append(r.res.Warnings, CommandWarning{Code: warningUninstallerOpen, Driver: backend, Ref: pkg.Ref,
				Message: fmt.Sprintf("%s is gone, but its uninstaller is still open. If it shows a window, answer it there. Until it ends, Endstate starts no other installer.", pkg.Ref)})
			return true
		}
		r.unknown(backend, pkg.Ref)
		return false
	}
	if err != nil || result == nil {
		r.fail(backend, pkg.Ref, warningRemovalFailed, "The removal of %s could not start or has no result.", pkg.Ref)
		return false
	}
	// A package manager that reports a failure waits for nothing more.
	wait := removalLook
	if result.Status == driver.StatusFailed {
		wait = 0
	}
	now, err := before, error(nil)
	for end := time.Now().Add(wait); ; time.Sleep(removalPause) {
		if now, err = copiesOf(manager, pkg); err == nil && len(now) < len(before) || !time.Now().Before(end) {
			break
		}
	}
	switch {
	case err == nil && len(now) == 0:
		return true
	case err == nil && len(now) < len(before):
		r.fail(backend, pkg.Ref, warningRemovalFailed, "One copy of %s is gone, and another one is still installed. Remove it in the settings of Windows.", pkg.Ref)
	case err != nil || result.Status != driver.StatusFailed:
		r.unknown(backend, pkg.Ref)
	case result.Refused:
		r.fail(backend, pkg.Ref, warningRemovalFailed, "%s was not removed: Windows asked for an administrator's permission and did not get it.", pkg.Ref)
	case backend == "winget" && len(slices.Compact(slices.Sorted(slices.Values(before)))) > 1:
		r.fail(backend, pkg.Ref, warningRemovalFailed, "Several versions of %s are installed, and Winget removes none of them then. Remove them in the settings of Windows.", pkg.Ref)
	default:
		r.fail(backend, pkg.Ref, warningRemovalFailed, "%s was not removed, and it is still installed.", pkg.Ref)
	}
	return false
}

// followRemoval starts the uninstaller and waits for it, but not without an end: it can wait for an answer in a window
// that nobody sees. Nothing stops it then, because half an app would stay. The file of the watch names it, so no other
// installer starts beside it.
func followRemoval(manager driver.SourceUninstaller, backend string, pkg provision.PackageRecord) (*driver.UninstallResult, bool, error) {
	w := watchInstaller(events.NewEmitter("", false), UpdatedApp{Source: backend, Ref: pkg.Ref})
	w.file.Action = removing
	watch := w.watch()
	started := make(chan struct{}, 1)
	watch.Started = func(process int) {
		w.onStarted(process)
		select {
		case started <- struct{}{}:
		default:
		}
	}
	type outcome struct {
		result *driver.UninstallResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := manager.UninstallSource(pkg.Ref, pkg.Source, watch)
		done <- outcome{result, err}
	}()
	var over <-chan time.Time
	for {
		select {
		case end := <-done:
			w.close()
			return end.result, true, end.err
		case <-started: // the time in front of the permission window does not count, and Windows closes that one
			over = time.After(installerPatience)
		case <-over:
			w.leave()
			return nil, false, nil
		}
	}
}

// openApps names the picked apps that are open, or can be. The person decides, so they stop no removal.
func openApps(groups []rollbackDriverGroup) (open []CommandWarning) {
	var rows []AvailableUpdate
	for _, group := range groups {
		for _, pkg := range group.packages {
			rows = append(rows, AvailableUpdate{Source: group.backend, Ref: pkg.Ref})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), removalQuestion)
	defer cancel()
	facts, unread := readUpdateFacts(ctx, rows)
	list, err := processListFn()
	// The person can close no program of the Windows services.
	facts.closable = true
	list = slices.DeleteFunc(slices.Clone(list), func(p proclist.Process) bool { return p.Service })
	facts.processes = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) {
		var names []string
		for _, process := range list {
			names = append(names, process.Name)
		}
		return names, err
	})
	for _, row := range rows {
		name, is := row.Ref, (*bool)(nil)
		if unread == nil {
			saved, state := facts.saved[place{row.Source, row.Ref}.key()], facts.states[row.Source][strings.ToLower(row.Ref)]
			entry := facts.entry(row, saved)
			name = cmp.Or(state.Name, entry.DisplayName, saved.Name, row.Ref)
			is = facts.open(row.Source, row.Ref, state, entry)
		}
		message := name + " is open. Save your work and close it first. Its uninstaller can close it, or wait for you."
		if is == nil {
			message = "Endstate cannot tell whether " + name + " is open. Save your work and close it first."
		} else if !*is {
			continue
		}
		open = append(open, CommandWarning{Code: warningAppRunning, Driver: row.Source, Ref: row.Ref, Message: message})
	}
	return open
}
