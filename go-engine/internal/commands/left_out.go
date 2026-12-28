// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// NoIDs is the value of --only and of --restore-filter for a list that names nothing.
// Only --show-left-out takes one.
const NoIDs = "\x00"

// The answer of --show-left-out comes from two looks. The command as it was given makes
// the counts, the warnings, the events, the exit code and the chosen rows. The same
// command without lists and with restore on makes the rows that the lists leave out, so
// their reasons never depend on the lists. The second look has the internal flag
// leftOut: it emits nothing, and it asks nobody outside the computer but the standard
// source of an installer.

// planEveryRow is plan --show-left-out.
func planEveryRow(flags PlanFlags) (interface{}, *envelope.Error) {
	raw, err := runPlan(flags)
	p, ok := raw.(*PlanResult)
	if err != nil || !ok || p == nil {
		return raw, err
	}
	whole := p
	if flags.Only != "" || flags.RestoreFilter != "" {
		all := flags
		all.Only, all.RestoreFilter, all.Events, all.leftOut = "", "", "", true
		raw, err := runPlan(all)
		if err != nil {
			return nil, err
		}
		whole = raw.(*PlanResult)
		if whole.Manifest.Hash != p.Manifest.Hash {
			return nil, manifestChanged("The setup file changed while Endstate read it.", "Run the same command again.",
				flags.Manifest, p.Manifest.Hash, whole.Manifest.Hash)
		}
		for i := range whole.Actions { // for another computer nobody is asked at all
			if a := &whole.Actions[i]; flags.Target == "" && otherWingetSource(a.Driver, a.Source) && a.PlannedAction == "install" {
				a.CurrentStatus, a.PlannedAction, a.Reason, a.Message = "unknown", "skip", string(planner.ReasonNotChecked), notAskedMessage(a.Source)
			}
		}
	}
	id := func(a planner.PlanAction) string { return a.ID }
	p.Actions = inFileOrder(p.fileApps, id, everyRow(whole.Actions, p.Actions, id,
		func(a planner.PlanAction) bool { return p.selection.app(a.ID) },
		func(a *planner.PlanAction, selected *bool) { a.Selected = selected }))
	p.Settings = p.selection.everySetting(whole.Settings, p.Settings, true)
	everyEntry(p.RestoreEntries, true)
	return p, nil
}

// applyEveryRow is apply --dry-run --show-left-out.
func applyEveryRow(flags ApplyFlags) (interface{}, *envelope.Error) {
	if !flags.DryRun {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--show-left-out is for a preview: it lists what a run leaves out, and changes nothing.").
			WithRemediation("Add --dry-run, or leave out --show-left-out.")
	}
	flags.everyRow = true
	flags.looks = packageLooks{} // both looks are at one moment, and neither changes anything
	raw, runErr := runApplyOnce(flags)
	r, ok := raw.(*ApplyResult)
	if !ok || r == nil {
		return raw, runErr
	}
	whole := r
	if flags.Only != "" || flags.RestoreFilter != "" || !flags.EnableRestore {
		all := flags
		all.Only, all.RestoreFilter, all.Events, all.leftOut = "", "", "", true
		all.EnableRestore = true
		raw, err := runApplyOnce(all)
		if whole, ok = raw.(*ApplyResult); !ok || whole == nil {
			return nil, err // the answer would not be complete
		}
		if whole.Manifest.Hash != r.Manifest.Hash {
			return nil, manifestChanged("The setup file changed while Endstate read it.", "Run the same command again.",
				flags.Manifest, r.Manifest.Hash, whole.Manifest.Hash)
		}
		whole.sayNotChecked()
	}
	id := func(a ApplyAction) string { return a.ID }
	r.Actions = inFileOrder(r.fileApps, id, everyRow(whole.Actions, r.Actions, id,
		func(a ApplyAction) bool { return r.selection.app(a.ID) },
		func(a *ApplyAction, selected *bool) { a.Selected = selected }))
	r.Settings = r.selection.everySetting(whole.Settings, r.Settings, flags.EnableRestore)
	everyEntry(r.RestoreEntries, flags.EnableRestore)
	if r.ConfigResultFields != nil && whole.ConfigResultFields != nil {
		r.ConfigResolutions = everyRow(whole.ConfigResolutions, r.ConfigResolutions, func(c planner.ConfigResolution) string { return c.CaptureID },
			func(c planner.ConfigResolution) bool { return flags.EnableRestore && *r.selection.capture(c.CaptureID) },
			func(c *planner.ConfigResolution, selected *bool) { c.Selected = selected })
	}
	return r, runErr
}

func runApplyOnce(flags ApplyFlags) (interface{}, *envelope.Error) {
	return answer(func(notes *commandNotes) (interface{}, *envelope.Error) { return runApply(notes, flags) })
}

// manifestChanged is the error for a setup file that is not the one that somebody read.
func manifestChanged(message, remediation, path, expected, actual string) *envelope.Error {
	return envelope.NewError(envelope.ErrManifestChanged, message).
		WithDetail(map[string]string{"path": path, "expected": expected, "actual": actual}).WithRemediation(remediation)
}

func otherWingetSource(driverName, source string) bool {
	return driverName == "winget" && source != "" && source != "winget"
}

func notAskedMessage(source string) string {
	return fmt.Sprintf("Endstate did not ask the source %s, because this app is not chosen.", source)
}

// notAskedDriver stands for an installer whose source is not asked. It knows no package,
// so only the computer's own list of software speaks for an app.
type notAskedDriver struct{ driver.Driver }

func (notAskedDriver) Detect(string) (bool, string, error) { return false, "", nil }

func (notAskedDriver) DetectBatchSource(refs []string, _ string) (map[string]driver.DetectResult, error) {
	none := make(map[string]driver.DetectResult, len(refs))
	for _, ref := range refs {
		none[ref] = driver.DetectResult{}
	}
	return none, nil
}

// askStandardSourceOnly keeps lanes from asking another source than the standard one.
func askStandardSourceOnly(lanes []packageDriverLane, routed []*routedDriverApp) {
	for i := range lanes {
		if lanes[i].drv != nil && otherWingetSource(lanes[i].name, lanes[i].source) {
			lanes[i].drv = notAskedDriver{lanes[i].drv}
		}
	}
	for _, route := range routed {
		if route.drv != nil && otherWingetSource(route.driverName, route.source) {
			route.drv = notAskedDriver{route.drv}
		}
	}
}

// sayNotChecked marks the packages whose source was not asked, and the captured sets that
// wait for one of them.
func (r *ApplyResult) sayNotChecked() {
	unasked := map[string]bool{}
	for i := range r.Actions {
		if a := &r.Actions[i]; otherWingetSource(a.Driver, a.Source) && a.Status == "to_install" {
			a.Status, a.Reason, a.Message = "unknown", string(planner.ReasonNotChecked), notAskedMessage(a.Source)
			unasked[a.ID] = true
		}
	}
	if r.ConfigResultFields == nil {
		return
	}
	for i := range r.ConfigResolutions {
		c := &r.ConfigResolutions[i]
		if c.Reason != nil && (*c.Reason == planner.ReasonTargetNotDetected || *c.Reason == planner.ReasonFirstStartNeeded) &&
			slices.ContainsFunc(r.moduleRows[c.ModuleID], func(id string) bool { return unasked[id] }) {
			*c = c.WithReason(planner.ReasonNotChecked)
		}
	}
}

// everyRow gives the rows of whole in their order, each with whether the command acts on
// it. A row that it acts on is the one of run. Rows with one key pair up in their order.
func everyRow[R any, K comparable](whole, run []R, key func(R) K, selects func(R) bool, mark func(row *R, selected *bool)) []R {
	mine := map[K][]R{}
	for _, row := range run {
		mine[key(row)] = append(mine[key(row)], row)
	}
	rows := slices.Clone(whole)
	for i := range rows {
		k, selected := key(rows[i]), selects(rows[i])
		if selected && len(mine[k]) > 0 {
			rows[i], mine[k] = mine[k][0], mine[k][1:]
		}
		mark(&rows[i], &selected)
	}
	return rows
}

func (s *restoreSelection) everySetting(whole, run []portable.Result, restores bool) []portable.Result {
	type key struct{ app, module, id string }
	return everyRow(whole, run, func(r portable.Result) key { return key{r.AppID, r.ModuleID, r.ID} },
		func(r portable.Result) bool { return restores && s.setting(r) },
		func(r *portable.Result, selected *bool) { r.Selected = selected })
}

// everyEntry says of each row of the list, which always has all of them, whether this
// command writes it.
func everyEntry(rows []RestoreEntryRow, restores bool) {
	for i := range rows {
		selected := restores && (rows[i].Selected == nil || *rows[i].Selected)
		rows[i].Selected = &selected
	}
}

// inFileOrder puts the apps of the file first, in its order, and leaves the rows that the
// engine adds as they are.
func inFileOrder[R any](file []string, id func(R) string, rows []R) []R {
	first := make(map[string]int, len(file))
	for i, app := range file {
		if _, known := first[app]; !known {
			first[app] = i
		}
	}
	place := func(row R) int {
		if i, known := first[id(row)]; known {
			return i
		}
		return len(file)
	}
	slices.SortStableFunc(rows, func(a, b R) int { return cmp.Compare(place(a), place(b)) })
	return rows
}

func appIDs(apps []manifest.App) []string {
	ids := make([]string, len(apps))
	for i, app := range apps {
		ids[i] = app.ID
	}
	return ids
}
