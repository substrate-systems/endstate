// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// What a person reads of apply, rebuild, restore and bootstrap without --json: what was
// done, what not and why, the warnings, and the command for what is left to do.

// success says whether a status means that the thing is as the setup wants it, or in a
// preview that the run would make it so. Every other status is none, also a missing one and
// one that the engine gets later. Each heading of a success asks here.
func success(status, reason string, preview bool) bool {
	if reason == driver.ReasonVersionDrift { // it is there, in another version
		return false
	}
	switch status {
	case driver.StatusInstalled, driver.StatusPresent, // an app
		"restored", "skipped_up_to_date", // a file, or a group of settings
		"applied",                   // a preference
		"pass",                      // a check
		CaptureConfigStatusCaptured, // settings in a save
		"succeeded":                 // a source of apps
		return true
	case "to_install", "planned", "drift":
		return preview
	}
	return false
}

// missingAfterApply is the reason of an app that a run installed and then did not find.
const missingAfterApply = "the run did not find it afterwards"

// tally is one closing line: how much stands above it, and under which kind of heading.
type tally []string

func (t *tally) add(n int, words string) {
	if n > 0 {
		t.always(n, words)
	}
}

func (t *tally) always(n int, words string) { *t = append(*t, fmt.Sprintf("%d %s", n, words)) }

// closing writes the lines that count what stands above them, and end after the last one.
func (p *page) closing(end string, apps, preferences, saved tally) {
	var lines []string
	for _, l := range []struct {
		what string
		tally
	}{{"Apps", apps}, {"Preferences", preferences}, {"Saved settings", saved}} {
		if len(l.tally) > 0 {
			lines = append(lines, l.what+": "+strings.Join(l.tally, ", ")+".")
		}
	}
	if end != "" {
		lines = append(lines, end)
	}
	for i, text := range lines {
		if i == 0 {
			p.section(text)
		} else {
			p.line(text)
		}
	}
}

func (p *page) stopped(stopped bool) {
	if stopped {
		p.line("The run stopped before its end. The error says why.")
	}
}

func (r *ApplyResult) String() string { return r.text(false) }

func (r *ApplyResult) text(stopped bool) string {
	var p page
	title := "Apply of "
	if r.DryRun {
		title = "Preview of apply for "
	}
	p.line(title + label(cmp.Or(r.Manifest.Name, r.Manifest.Path), r.Manifest.Path))
	p.stopped(stopped)
	p.unread(r.Unread)
	f := ApplyFlags{Manifest: r.Manifest.Path, EnableRestore: r.restoreOn}
	if r.flags != nil {
		f = *r.flags
	}
	p.alone = f.restore()
	left := r.body(&p, stopped)
	next, goos := f.live(left.setup), runtime.GOOS
	removes := ""
	if f.Prune {
		removes = ", which also removes each app that Endstate manages and the setup does not have"
		if names := slices.Concat(r.toPrune, r.Pruned); len(names) > 0 && (r.DryRun || !f.Confirm) {
			removes = ", which also removes " + strings.Join(names, ", ")
		}
	}
	switch {
	case f.Only == NoIDs:
		p.line("Your list chooses nothing, so there is nothing to do.")
	case r.DryRun && left.versions: // only a preview with --repin has these
		p.command(left.toDo(), next.converging().command(goos))
	case r.DryRun:
		p.command(left.toDo(), next.command(goos))
	case left.byHand:
		p.command("After the command of the warning, finish with", next.command(goos))
	case left.again && left.versions:
		p.command("To try again, and to change the versions that differ"+removes, next.converging().command(goos))
	case left.again:
		p.command("To try again"+removes, next.command(goos))
	}
	if left.settings && f.RestoreFilter != NoIDs && f.Only != NoIDs {
		p.command("To put back the settings too"+removes, next.restoring().command(goos))
	}
	if !r.DryRun {
		if left.versions && (left.byHand || !left.again) {
			p.command("To change the versions that differ", next.converging().command(goos))
		}
		p.command("To check the setup", f.check().command(goos))
	}
	if p.stays = p.stays || len(r.Staying) > 0; !stopped {
		p.leftBehind(f.Manifest, f.Choices)
	}
	p.fileWord()
	p.undo(r.StateRunID, left)
	return p.String()
}

// leftToDo is what an apply leaves for another one, and what it changed.
type leftToDo struct {
	again    bool // something failed, waits or has no answer
	setup    bool // the next run needs --bootstrap-backends
	byHand   bool // the person runs the setup in a terminal first
	settings bool // restore was off
	versions bool // an app is there in another version

	run      bool     // the run changed something, or stopped and cannot say whether it did
	apps     bool     // rollback undoes an app or a preference of it
	stays    bool     // it added an app that rollback leaves
	files    bool     // it wrote a file or a desktop setting, which revert undoes
	lost     []string // apps that it added, which the history does not have
	lostGone []string // the same for what --prune removed
	replaced []string // apps that have another version now
	home     bool     // it made a configuration of Home Manager active
}

// toDo leads the command after a preview.
func (l leftToDo) toDo() string {
	if l.byHand {
		return "After the command of the warning, do it with"
	}
	return "To do it"
}

// undo names the run and the commands that undo it, and says of the rest what the person can do.
func (p *page) undo(run string, left leftToDo) {
	if left.run && run != "" {
		p.line("The ID of this run: " + run)
		if left.apps {
			p.command(undoTitle(runtime.GOOS), rollbackCommand(runtime.GOOS, run))
		} else if left.stays {
			p.line("An undo leaves the apps that the run added. Only endstate rollback --remove-apps removes the ones that you name. With --dry-run it says what that can delete.")
		}
	}
	if left.files {
		p.command("To undo the files and desktop settings that it wrote", revertCommand(runtime.GOOS))
	}
	if len(left.lost) > 0 {
		p.line("Endstate could not write these apps into its history, so it cannot take them off again. If you do not want them, remove them yourself: " + strings.Join(left.lost, ", "))
	}
	if len(left.lostGone) > 0 {
		p.line("Endstate could not write into its history what it removed. If you want it back, put it into the setup and apply the setup again: " + strings.Join(left.lostGone, ", "))
	}
	if len(left.replaced) > 0 {
		p.line("Endstate does not go back to the earlier version of an app. If you want it, install it yourself: " + strings.Join(left.replaced, ", "))
	}
	if left.home {
		p.line("The configuration of Home Manager stays active. If you want the earlier one, apply the setup that has it.")
	}
}

// body is the text without the names of the setup, which a rebuild says itself.
func (r *ApplyResult) body(p *page, stopped bool) (left leftToDo) {
	left.byHand = setupThatWaits(r.Warnings) == WarningBackendSetupManual
	left.setup = !left.byHand && !r.noBootstrap && slices.ContainsFunc(r.Warnings, func(w CommandWarning) bool { return strings.HasPrefix(w.Code, "backend_setup_") && !w.noRetry })
	in := func(live, preview string) string {
		if r.DryRun {
			return preview
		}
		return live
	}

	var install, byHand, waits, failed, out, unknown, other, notChosen []textRow
	var present, restart []string
	var failures, outs, unknowns byReason
	for _, a := range r.Actions {
		ref := ""
		if a.Ref != nil {
			ref = *a.Ref
		}
		name := label(cmp.Or(a.Name, ref, a.ID), a.ID)
		reason := placed(a.Message, a.Reason, a.Mapping)
		if a.RebootRequired {
			restart = append(restart, name)
		}
		if a.Selected != nil && !*a.Selected {
			notChosen = append(notChosen, textRow{name})
			continue
		}
		// share writes name below its reason, or alone when the catalogue has more to say.
		share := func(rows *[]textRow, shared *byReason) {
			more := mappingLines(a.Mapping, reason)
			if text, ok := oneReason(reason, more, a.Mapping); ok {
				shared.add(text, name)
			} else {
				*rows = append(*rows, append(textRow{name + ": " + reason}, more...))
			}
		}
		ok := success(a.Status, a.Reason, r.DryRun)
		switch { // a rollback leaves what was there before
		case r.DryRun:
		case a.added() && r.lost.apps[historyKey(a)]:
			left.lost = append(left.lost, name)
		case a.added() && startsUninstallers(a.Driver):
			left.stays = true
		case a.added():
			left.apps = true
		case a.Status == driver.StatusInstalled:
			left.replaced = append(left.replaced, name)
		}
		switch {
		case ok && a.checkFailed != "":
			failures.add(a.checkFailed, name)
		case a.Reason == "manual_required":
			byHand = append(byHand, textRow{strings.TrimSuffix(name+": "+a.Message, ": ")})
		case ok && a.Status == driver.StatusPresent:
			present = append(present, name)
		case ok:
			name = label(cmp.Or(a.Name, ref, a.ID), a.ID, a.Driver, a.OtherSource, a.Version)
			install = append(install, append(textRow{name}, mappingLines(a.Mapping, "")...))
		case a.Status == driver.StatusFailed:
			if a.AddedOnFailure {
				reason += "; it is on the computer now"
			}
			share(&failed, &failures)
		case a.Reason == driver.ReasonVersionDrift && (a.Status == driver.StatusPresent || a.Status == driver.StatusInstalled):
			other = append(other, textRow{name + ": " + reason})
		case a.Reason == "backend_unavailable" && (left.setup || left.byHand):
			waits = append(waits, textRow{name})
		case a.Status == driver.StatusSkipped:
			share(&out, &outs)
		case a.Status == "to_install":
			unknowns.add("the run did not get to its result", name)
		default:
			reason = placed(a.Message, cmp.Or(a.Reason, a.Status), a.Mapping)
			share(&unknown, &unknowns)
		}
	}
	p.list(in("Installed", "Would be installed"), install)
	p.inline("Here already", present)
	p.list(in("Here, but in another version than in the setup, so the check failed", "Here, and would change to the version of the setup"), other)
	p.list("Failed", failed, &failures)
	p.list("Not installed", out, &outs)
	p.list("Without an answer", unknown, &unknowns)
	p.list("Wait for the setup that the warning below names", waits)
	p.list("You install these yourself", byHand)
	p.names(in("Removed by --prune", "Would be removed by --prune"), r.Pruned)
	left.versions = len(other) > 0
	left.again = len(waits)+len(failed)+failures.count()+len(unknown)+unknowns.count() > 0 || left.setup
	if r.lost.removed && !r.DryRun {
		left.lostGone = r.Pruned
	} else {
		left.apps = left.apps || len(r.Pruned) > 0
	}

	var apps, saved tally
	apps.always(len(install), in("installed", "to install"))
	apps.always(len(present), "here already")
	apps.add(len(other), in("in another version", "to change to another version"))
	apps.add(len(waits), "waiting for the setup")
	apps.add(len(byHand), "for you to install")
	apps.always(len(out)+outs.count(), "not installed")
	apps.always(len(failed)+failures.count(), "failed")
	apps.add(len(unknown)+unknowns.count(), "without an answer")
	apps.add(len(r.Pruned), in("removed", "to remove"))
	apps.add(len(notChosen), "left out")

	var open byReason
	settings := slices.Concat(r.Settings, r.settingsNotReached)
	nixComes := r.DryRun && setupComes(r.Warnings, r.noBootstrap)
	var later preferenceWaits
	if r.DryRun {
		later = preferenceWaits{arrivingApps(r.Actions, false), r.afterSetup}
	}
	for i, s := range settings {
		if !r.restoreOn && later.why(s) != "" {
			settings[i].Reason = settingRestoreDisabled
		}
	}
	set, _, retry, preferences := p.preferences(settings, in("Preferences that were set", "Preferences that would be set"), r.DryRun, later, &open)
	left.apps = left.apps || set > 0
	left.again = left.again || retry

	writes := restoreWrites(r.RestoreEntries, &open)
	if r.restoreOn {
		written, retry, counted := p.settings(r.restoreItems, r.ConfigResultFields, r.RestoreEntries, r.HomeManager != nil, r.DryRun, stopped, comesFirst{r.waitForApp, nixComes})
		saved, left.files, left.again = counted, written > 0 || r.restoreWrote && partlyWritten(r.restoreItems), left.again || retry
	} else {
		p.names("Saved settings that stay in the setup, because restore is off", writes)
		saved.add(len(writes), "in the setup only, because restore is off")
	}
	saved.add(len(open.names[openSaved]), "left out")
	left.settings = !r.restoreOn && (len(writes) > 0 || slices.ContainsFunc(settings, func(s portable.Result) bool { return s.Reason == settingRestoreDisabled }))
	if home := r.HomeManager; home != nil {
		left.home = home.Activated
		switch action := home.OwnershipAction; {
		case action != nil:
			p.list("Home Manager needs a step from you", []textRow{{action.Message, action.ModulePath}})
			saved.add(1, "waiting for you with Home Manager")
		case home.Message != "":
			p.names("Home Manager", []string{home.Message})
			saved.add(1, "not looked at with Home Manager")
		case home.Activated:
			p.names("Home Manager", []string{"The configuration is active: " + home.Flake})
			saved.add(1, "active with Home Manager")
		case r.DryRun:
			p.names("Home Manager", []string{"The configuration would become active: " + home.Flake})
			saved.add(1, "to make active with Home Manager")
		default:
			p.names("Home Manager", []string{"The configuration did not become active: " + home.Flake})
			saved.add(1, "not active with Home Manager")
			left.again = true
		}
	}
	again, brought := p.additions(r.Additions, r.DryRun)
	left.again, left.apps = left.again || again, left.apps || brought
	p.list("Left out by your options", notChosen, &open)
	p.names("Restart the computer to finish", restart)
	p.warnings(r.Warnings)

	end := ""
	if r.DryRun {
		end, left.again, left.apps, left.stays, left.files, left.home = "Nothing was changed.", false, false, false, false, false
	}
	left.again = left.again || stopped && !r.DryRun
	left.run = !r.DryRun && (left.apps || left.stays || left.files || left.home || stopped || len(left.lost)+len(left.lostGone)+len(left.replaced) > 0)
	p.closing(end, apps, preferences, saved)
	return left
}

func (b *byReason) count() (n int) {
	for _, names := range b.names {
		n += len(names)
	}
	return n
}

// setupComes says that the package manager is not set up yet and that the run after a preview has
// it: that run sets it up, or the person does it first.
func setupComes(warnings []CommandWarning, noBootstrap bool) bool {
	return setupThatWaits(warnings) == WarningBackendSetupManual || runSetsUpNix(warnings, noBootstrap)
}

// runSetsUpNix says that Nix is not set up yet and that the run after a preview can do it itself.
func runSetsUpNix(warnings []CommandWarning, noBootstrap bool) bool {
	return !noBootstrap && setupThatWaits(warnings) == WarningBackendSetupRequired
}

// What the settings of a preview wait for. An app that waits for the setup can be installed already
// while its package manager gives no answer, so nothing here says that it is not there.
const (
	afterItsApp   = "for their app, which is not installed yet"
	afterTheSetup = "for the setup that the warning below names"
)

// preferenceWaits is what a run brings before it sets the preferences that a preview is about.
type preferenceWaits struct {
	installs   map[string]bool // the apps that it installs
	afterSetup map[string]bool // the preferences whose app comes after the setup
}

// why says what a preference waits for, so a preview cannot know yet what becomes of it.
func (w preferenceWaits) why(s portable.Result) string {
	switch {
	case s.Reason == "setting_owner_unavailable" && w.afterSetup[settingName(s)]:
		return afterTheSetup
	case s.Reason == "handler_unavailable" && w.installs[s.AppID]: // the app brings the program for it
		return afterItsApp
	}
	return ""
}

// comesFirst is what a run brings before it restores the settings that a preview is about.
type comesFirst struct {
	apps map[string]string // what the settings of a module wait for
	nix  bool
}

// why says what a group waits for, so a preview cannot know yet whether it comes back.
func (w comesFirst) why(c planner.ConfigResolution) string {
	if c.Reason == nil {
		return ""
	}
	switch *c.Reason {
	case planner.ReasonTargetDetectionFailed, planner.ReasonTargetNotDetected:
		return w.apps[c.ModuleID]
	case planner.ReasonSettingsStrategyUnavailable: // Home Manager needs Nix
		if w.nix {
			return afterTheSetup
		}
	}
	return ""
}

// settings lists what a restore did with each place of rows: the items, the groups of
// fields, and what neither of them names. It returns how many places it wrote, whether the
// same command can help, and the closing line.
func (p *page) settings(items []restore.RestoreResult, fields *ConfigResultFields, rows []RestoreEntryRow, home, preview, stopped bool, wait comesFirst) (written int, again bool, counted tally) {
	if fields != nil {
		items = fields.RestoreItems
	}
	in := func(live, ahead string) string {
		if preview {
			return ahead
		}
		return live
	}
	var done, failed []textRow
	var same []string
	var not byReason
	for _, r := range items {
		name := label(cmp.Or(r.Target, r.Label, r.ID), r.Label)
		switch {
		case success(r.Status, r.Reason, preview) && r.Status == "skipped_up_to_date":
			same = append(same, name)
		case success(r.Status, r.Reason, preview):
			row := append(textRow{name}, r.Warnings...)
			if r.Reason != "" {
				row = append(row, because("", r.Reason))
			}
			done = append(done, row)
		case r.Status == "failed":
			failed = append(failed, append(textRow{name + ": " + because(r.Error, r.Reason)}, r.Warnings...))
		default:
			not.add(because(r.Error, cmp.Or(r.Reason, r.Status)), name)
			again = again || !strings.HasPrefix(r.Status, "skipped")
		}
	}
	var groups []planner.ConfigResolution
	if fields != nil {
		groups = fields.ConfigResolutions
	}
	var broken, out []textRow
	var waits byReason
	for _, c := range groups {
		reason := ""
		if c.Reason != nil {
			reason = string(*c.Reason)
		}
		if c.Selected != nil && !*c.Selected || reason == string(planner.ReasonRestoreFiltered) && leftOutAsRow(rows, c) {
			continue
		}
		if why := wait.why(c); why != "" {
			waits.add(why, label(c.ModuleID, c.ConfigSetID))
			continue
		}
		status := string(c.Status)
		if c.Status == planner.StatusSkipped && reason == string(planner.ReasonAlreadyUpToDate) {
			status = "skipped_up_to_date" // the word that a file has for it
		}
		if success(status, reason, preview) {
			// The items say what became of the group, but one that needed nothing has none.
			if !slices.ContainsFunc(items, func(r restore.RestoreResult) bool {
				return r.CaptureID == c.CaptureID && slices.Contains([]string{"", c.ConfigSetID, c.TargetConfigSetID}, r.ConfigSetID)
			}) {
				if name := label(c.ModuleID, c.ConfigSetID); c.Status == planner.StatusSkipped {
					same = append(same, name)
				} else {
					done = append(done, textRow{name})
				}
			}
			continue
		}
		text := cmp.Or(reasonWords[reason], because(c.Message, reason))
		if reason == "" {
			text = cmp.Or(c.Message, reasonWords[""])
		}
		if c.Status == planner.StatusPlanned { // its message is about what comes
			text = reasonWords["planned"]
		}
		about := textRow{label(c.ModuleID, c.ConfigSetID) + ": " + text}
		if c.Remediation != nil && *c.Remediation != "" {
			remedy, hidden := p.alone.alone(*c.Remediation, c.ModuleID, runtime.GOOS)
			about, p.hidden = append(about, remedy), p.hidden || hidden
		}
		switch c.Status {
		case planner.StatusFailed, planner.StatusRolledBack, planner.StatusRollbackFailed:
			broken = append(broken, about)
		default:
			out = append(out, about)
			again = again || c.Status != planner.StatusSkipped
			p.stays = p.stays || reason == string(planner.ReasonTargetNotDetected)
		}
	}
	p.list(in("Settings put back", "Settings that would be put back"), done)
	p.names("Settings that are as in the setup already", same)
	p.list("Settings that failed", failed)
	p.list(in("Settings that were not put back", "Settings that would not be put back"), nil, &not)
	p.list("Groups of settings that failed", broken)
	p.list(in("Groups of settings that did not come back", "Groups of settings that would not come back"), out)

	unsaid := withoutAnswer(rows, items, groups, home)
	if wait.nix {
		unsaid = slices.DeleteFunc(unsaid, func(row RestoreEntryRow) bool {
			if row.Type != rowHomeManager && row.Type != rowHomeManagerFile {
				return false
			}
			waits.add(afterTheSetup, cmp.Or(row.DisplayName, row.Module, restorePlace(row)))
			return true
		})
	}
	p.list("Groups of settings that wait", nil, &waits)
	silent := restoreWrites(unsaid, &byReason{})
	why := "nobody knows whether they were written"
	if stopped {
		why = "the run stopped, so " + why
	}
	if preview {
		why = "the preview does not say what would happen to them"
	}
	var unanswered byReason
	for _, name := range silent {
		unanswered.add(why, name)
	}
	p.list("Saved settings without an answer", nil, &unanswered)

	counted.add(len(done), in("put back", "to put back"))
	counted.add(len(same), "as in the setup already")
	counted.add(len(failed), "failed")
	counted.add(not.count(), in("not put back", "that would not be put back"))
	counted.add(len(broken), "failed as a group")
	counted.add(len(out), in("not back as a group", "that would not come back as a group"))
	counted.add(waits.count(), "waiting")
	counted.add(len(silent), "without an answer")
	return len(done), again || len(failed)+len(broken)+len(silent) > 0, counted
}

// savedAs is the capture that a row belongs to.
func (row RestoreEntryRow) savedAs() string {
	if module := cmp.Or(row.Module, row.ClaimedModule); row.CaptureID == "" && module != "" {
		return bundle.LegacyCaptureID(module)
	}
	return row.CaptureID
}

// leftOutAsRow says that the rows have the group among what the options leave out.
func leftOutAsRow(rows []RestoreEntryRow, c planner.ConfigResolution) bool {
	return slices.ContainsFunc(rows, func(row RestoreEntryRow) bool {
		return row.Selected != nil && !*row.Selected && row.savedAs() == c.CaptureID
	})
}

// withoutAnswer gives the chosen rows that no item and no group names. home says that the
// result has an answer about Home Manager.
func withoutAnswer(rows []RestoreEntryRow, items []restore.RestoreResult, groups []planner.ConfigResolution, home bool) (silent []RestoreEntryRow) {
	for _, row := range rows {
		answered := row.Selected != nil && !*row.Selected
		if row.Type == rowHomeManager || row.Type == rowHomeManagerFile {
			answered = answered || home
		}
		id := row.savedAs()
		answered = answered || id != "" && slices.ContainsFunc(groups, func(c planner.ConfigResolution) bool { return c.CaptureID == id })
		answered = answered || row.Target != "" && slices.ContainsFunc(items, func(r restore.RestoreResult) bool {
			// A pattern has one item for each file that it deletes.
			return r.Target == row.Target || r.Target == row.OtherTarget || row.Pattern != "" && filepath.Dir(r.Target) == filepath.Clean(row.Target)
		})
		if !answered {
			silent = append(silent, row)
		}
	}
	return silent
}

func (r *RestoreData) String() string { return r.text(false) }

func (r *RestoreData) text(stopped bool) string {
	var p page
	if r.DryRun {
		p.line("Preview of the restore of settings")
	} else {
		p.line("Restore of settings")
	}
	p.stopped(stopped)
	fields := &ConfigResultFields{RestoreItems: r.Results}
	if r.ConfigResultFields != nil {
		fields.ConfigResolutions = r.ConfigResolutions
	}
	written, again, saved := p.settings(nil, fields, r.RestoreEntries, false, r.DryRun, stopped, comesFirst{})
	var open byReason
	restoreWrites(r.RestoreEntries, &open)
	p.list("Left out by your options", nil, &open)
	p.warnings(r.Warnings)
	saved.add(open.count(), "left out")
	if len(saved) == 0 && r.onlyApply == "" {
		saved.always(0, "in the setup")
	}
	end := ""
	if r.DryRun {
		end = "Nothing was changed."
	}
	p.closing(end, nil, nil, saved)
	f := RestoreFlags{EnableRestore: true}
	if r.flags != nil {
		f = *r.flags
	}
	if f.Manifest == "" {
		f.Manifest = hiddenPath
	}
	goos := runtime.GOOS
	switch {
	case !stopped && len(r.RestoreEntries)+len(r.Results) == 0 && len(fields.ConfigResolutions) == 0:
	case !f.EnableRestore:
		p.command("To put back the settings", f.live().command(goos))
	case r.DryRun:
		p.command("To do it", f.live().command(goos))
	case again || stopped:
		p.command("To try again", f.live().command(goos))
	}
	if r.onlyApply != "" {
		p.command("Only an apply sets "+r.onlyApply+", and it installs the apps too", ApplyFlags{Manifest: f.Manifest, EnableRestore: true,
			RestoreFilter: f.RestoreFilter, RestoreTargets: f.RestoreTargets, Export: f.Export, Events: f.Events}.command(goos))
	}
	p.fileWord()
	if !r.DryRun {
		files := written > 0 || r.JournalPath != "" && partlyWritten(r.Results)
		p.undo(r.runID, leftToDo{run: files || stopped, files: files})
	}
	return p.String()
}

// partlyWritten says that an item failed after it changed something.
func partlyWritten(items []restore.RestoreResult) bool {
	return slices.ContainsFunc(items, func(r restore.RestoreResult) bool { return r.Status == "failed" && r.Record != 0 && !r.Untouched })
}

func (r *RebuildResult) String() string { return r.text(false) }

func (r *RebuildResult) text(stopped bool) string {
	var p page
	if r.DryRun {
		p.line("Preview of rebuild from " + r.From)
	} else {
		p.line("Rebuild from " + r.From)
	}
	p.stopped(stopped)
	p.unread(r.Unread)
	// The setup of a rebuild can lie in a folder that is gone now, so the commands name From.
	f := RebuildFlags{From: r.From, NoRestore: r.Restore == "disabled"}
	if r.flags != nil {
		f = *r.flags
	}
	p.alone = f.restore()
	var left leftToDo
	run := ""
	if applied, ok := r.Apply.(*ApplyResult); ok && applied != nil {
		left = applied.body(&p, stopped)
		run = applied.StateRunID
	}
	if verified, ok := r.Verify.(*VerifyResult); ok && verified != nil {
		p.section("Check of the result")
		failed, differs := verified.body(&p)
		left.again, left.versions = failed > 0 || left.again, differs > 0 || left.versions
	} else if !r.DryRun {
		p.section("The result was not checked.")
		left.again = true
	}
	next, goos := f.live(left.setup), runtime.GOOS
	switch {
	case stopped && r.Apply == nil: // the error is about the options or the setup, so the same command ends the same
	case r.DryRun:
		p.command(left.toDo(), next.command(goos))
	case left.byHand:
		p.command("After the command of the warning, finish with", next.command(goos))
	case left.again:
		p.command("To try again", next.command(goos))
	}
	if left.settings {
		p.command("To put back the settings too", next.restoring().command(goos))
	}
	if left.versions && !r.DryRun {
		p.command("To change the versions that differ", next.packages().converging().command(goos))
	}
	if applied, ok := r.Apply.(*ApplyResult); ok && applied != nil && !stopped {
		p.stays = p.stays || len(applied.Staying) > 0
		p.leftBehind(f.From, f.Choices)
	}
	p.fileWord()
	p.undo(run, left)
	return p.String()
}

func (r *BootstrapData) String() string {
	var p page
	p.line("Endstate is installed in " + r.InstallPath)
	p.line("The command endstate is " + r.ShimPath)
	if len(r.CatalogInstalled) == 0 {
		p.line("It came without the list of apps and settings, so a capture saves no settings.")
	}
	if r.AddedToPath {
		p.line("Its folder is new on your PATH. Open a new terminal to use it.")
	}
	return p.String()
}

// undoTitle says what an undo takes back. The apps of Windows have uninstallers that it does not start.
func undoTitle(goos string) string {
	if goos == "windows" {
		return "To undo its preferences, extensions and tools. Its apps stay, and the answer says how to remove one"
	}
	return "To undo its apps and preferences"
}
