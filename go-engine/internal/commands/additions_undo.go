// Copyright 2027 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/additions"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// RollbackAddition is what an undo does with one extension or tool.
type RollbackAddition struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// Command is a line for a terminal that brings back what the undo could not.
	Command string `json:"command,omitempty"`
}

// The status of an addition in an undo.
const (
	undoPlanned    = "planned"      // a preview removes nothing
	undoRemoved    = "removed"      // it is gone, also when the person took it away before
	undoLeft       = "left"         // it stays, and the undo goes on
	undoFailed     = "failed"       // it is still there, and the undo stops before the apps
	undoPutBack    = "put_back"     // it was there before the run, and went away with another one
	undoNotPutBack = "not_put_back" // the same, and it is missing now
)

// takeAdditions takes the records of additions out of what the packages and the preferences undo.
func (s *rollbackSelection) takeAdditions() (added []*provision.Generation) {
	rest := make([]*provision.Generation, 0, len(s.pending))
	for _, g := range s.pending {
		if g.Backend == additionsBackend {
			added = append(added, g)
		} else {
			rest = append(rest, g)
		}
	}
	if len(added) > 0 {
		s.pending = rest
	}
	return added
}

// undoRest undoes the preferences and the packages of the selection.
func undoRest(notes *commandNotes, flags RollbackFlags) (interface{}, *envelope.Error) {
	if flags.selection.target == nil {
		return undoSettings(notes, flags, flags.selection.pending)
	}
	return rollbackPackages(notes, flags)
}

// undoWithAdditions removes what a run added to the apps, and then the rest of the run. The rest says first whether it
// would refuse, so a refusal comes before anything changed. An addition that cannot be removed keeps its app.
func undoWithAdditions(notes *commandNotes, flags RollbackFlags, added []*provision.Generation) (interface{}, *envelope.Error) {
	more := len(flags.selection.pending) > 0 || flags.selection.target != nil && flags.EnableRestore
	reverting := ""
	if flags.selection.target == nil {
		reverting = added[0].RunID
	}
	if more && !flags.DryRun {
		look, asked := flags, *flags.selection
		look.DryRun, look.selection = true, &asked
		// It says nothing beside its refusal: the undo below says the rest.
		if _, refused := answer(func(aside *commandNotes) (interface{}, *envelope.Error) { return undoRest(aside, look) }); refused != nil {
			return nil, refused
		}
	}
	if !flags.DryRun && !flags.Confirm {
		return nil, envelope.NewError(envelope.ErrConfirmationRequired, "Use --confirm to undo this run.")
	}
	rows, removed, stopped := undoAdditions(additionsHostFn(), added, flags.DryRun)
	res := &RollbackResult{Backend: additionsBackend, DryRun: flags.DryRun, Additions: rows}
	if flags.selection.target != nil {
		res.TargetGeneration = flags.selection.target.Number
	}
	if !flags.DryRun && (len(removed) > 0 || !more && !stopped) {
		closes := ""
		if !more {
			closes = reverting
		}
		number, err := appendRollbackGenerationRemoved(buildRunID("rollback"), additionsBackend, removed, stopped, closes)
		if err != nil {
			return res, provenanceWriteError(err)
		}
		res.NewGeneration = number
	}
	if stopped {
		res.Partial = true
		return res, envelope.NewError(envelope.ErrRollbackFailed, "An extension or a tool that this run added could not be removed. The apps and settings of the run stay.").
			WithRemediation("Read the reason of each one. Remove it yourself if you need to, then undo the run again.")
	}
	if !more {
		return res, nil
	}
	data, failure := undoRest(notes, flags)
	if rest, ok := data.(*RollbackResult); ok && rest != nil {
		rest.Additions = rows
		return rest, failure
	}
	if failure != nil {
		return res, failure
	}
	return data, nil
}

// addedOnce is what one run added in one place.
type addedOnce struct {
	kind, place string
	records     []provision.AdditionRecord
}

// groupAdditions puts together what one program removes in one place. The record of a run that ended in the middle
// can lack the place, because only pipx or uv knew it. Then the lists of today say where the tool is.
func groupAdditions(host additions.Host, added []*provision.Generation) (groups []addedOnce) {
	kinds := additions.Kinds()
	slices.Reverse(kinds)
	seen := map[string]bool{}
	for _, kind := range kinds {
		for _, g := range added {
			for _, one := range g.Additions {
				if one.Kind != kind || !slices.Contains(g.AddedRefs, one.Kind+":"+one.Name) { // an earlier undo took it away
					continue
				}
				if one.Place == "" {
					one.Place = host.PlaceOf(kind, one.Name)
				}
				id := one.Place + "\x00" + additions.Identity(manifest.Addition{Kind: one.Kind, Name: one.Name})
				if seen[id] {
					continue
				}
				seen[id] = true
				at := slices.IndexFunc(groups, func(g addedOnce) bool { return g.kind == kind && g.place == one.Place })
				if at < 0 {
					at = len(groups)
					groups = append(groups, addedOnce{kind: kind, place: one.Place})
				}
				groups[at].records = append(groups[at].records, one)
			}
		}
	}
	return groups
}

// undoAdditions removes the additions of these runs. stopped says that one is still there which should be gone.
func undoAdditions(host additions.Host, added []*provision.Generation, preview bool) (rows []RollbackAddition, removed []string, stopped bool) {
	for _, group := range groupAdditions(host, added) {
		more := group.undo(host, preview)
		for _, row := range more {
			switch row.Status {
			case undoRemoved:
				removed = append(removed, row.Kind+":"+row.Name)
			case undoFailed:
				stopped = true
			}
		}
		rows = append(rows, more...)
	}
	return rows, removed, stopped
}

func (group addedOnce) undo(host additions.Host, preview bool) []RollbackAddition {
	rows := make([]RollbackAddition, len(group.records))
	say := func(row *RollbackAddition, status, reason, format string, args ...any) {
		row.Status, row.Reason, row.Message = status, reason, fmt.Sprintf(format, args...)
	}
	name := additions.ToolName(group.kind)
	tool, toolErr := host.FindTool(group.kind, group.place) // today's variables can name another folder
	if toolErr == nil && additions.IsEditor(group.kind) && tool.Place != group.place {
		toolErr = additions.ErrNoTool // it is another copy of the editor
	}
	before := host.ReadAt(group.kind, group.place)
	now := map[string]string{} // the version of each one that is there
	for _, one := range before.Found {
		now[additions.Identity(one.Addition)] = one.Version
	}
	id := func(row RollbackAddition) string {
		return additions.Identity(manifest.Addition{Kind: row.Kind, Name: row.Name})
	}
	var open []int
	for i, one := range group.records {
		row := &rows[i]
		*row = RollbackAddition{Kind: one.Kind, Name: one.Name, Version: one.Version}
		version, there := now[id(*row)]
		switch {
		case len(before.Unread) > 0:
			say(row, undoFailed, "list_unreadable", "The list of %s could not be read, so nobody knows whether it is there.", name)
		case !there:
			say(row, undoRemoved, "already_gone", "It was no longer there.")
		case !additions.IsEditor(group.kind) && one.Version != "" && version != one.Version:
			say(row, undoLeft, "another_version", "It has another version since this run (%s), so it stays.", version)
		case errors.Is(toolErr, additions.ErrNoDesktop):
			say(row, undoFailed, "no_desktop_session", "%s needs a desktop to remove it, and nobody is signed in to one. Undo the run on the desktop.", name)
		case toolErr != nil:
			say(row, undoLeft, "no_tool", "Endstate found no %s that it can start, so it stays.", name)
		case preview:
			row.Status = undoPlanned
		default:
			open = append(open, i)
		}
	}
	if len(open) == 0 {
		return rows
	}

	// An editor keeps an extension that another one needs, so what was refused gets another turn once one is gone.
	after := before
	for progress := true; progress && len(open) > 0; {
		progress = false
		left := open[:0:0]
		for _, i := range open {
			row := &rows[i]
			var err error
			if after.Has(row.Kind, row.Name) { // a pack takes its members along
				err = tool.Remove(context.Background(), row.Name)
				after = host.ReadAt(group.kind, group.place)
			}
			if len(after.Unread) == 0 && !after.Has(row.Kind, row.Name) {
				row.Status, row.Reason, row.Message = undoRemoved, "", ""
				progress = true
				continue
			}
			if len(after.Unread) > 0 {
				say(row, undoFailed, "list_unreadable", "The list of %s can no longer be read, so nobody knows whether it is gone.", name)
			} else if reason, text := failureWords(name, err); err == nil {
				say(row, undoFailed, "still_there", "%s said that it is done, and its list still has it.", name)
			} else {
				say(row, undoFailed, reason, "%s", text)
			}
			left = append(left, i)
		}
		open = left
	}
	if len(after.Unread) > 0 {
		return rows
	}

	// What was there before this undo, is not of the run and went away with one of its additions, comes back.
	for _, one := range before.Found {
		if after.Has(one.Kind, one.Name) || slices.ContainsFunc(group.records, func(r provision.AdditionRecord) bool { return additions.Same(one.Kind, r.Name, one.Name) }) {
			continue
		}
		row := RollbackAddition{Kind: one.Kind, Name: one.Name, Version: one.Version}
		fromShop := additions.IsEditor(one.Kind) && one.Source == additions.FromShop
		if fromShop { // an editor has one shop. Another tool could bring something else
			_ = tool.Install(context.Background(), one.Name)
			after = host.ReadAt(group.kind, group.place)
		}
		if after.Has(one.Kind, one.Name) {
			say(&row, undoPutBack, "", "It was there before the run and went away with one that the run added. It is there again.")
		} else {
			say(&row, undoNotPutBack, "", "It was there before the run and went away with one that the run added. Endstate did not get it back. Install it again yourself, from where you had it.")
			if fromShop {
				row.Command = host.Line(one.Kind, one.Name)
			}
		}
		rows = append(rows, row)
	}
	return rows
}
