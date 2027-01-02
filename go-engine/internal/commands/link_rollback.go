// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/applinks"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// linksBackend is the backend of the apps from links in the history of the runs. The ref of an app is its ID.
const linksBackend = "link"

// recordLink writes into the history that a run brings an app. It comes before the app does, so that no app
// is on the computer that rollback does not find.
func recordLink(run, id string) error {
	return provision.Write(&provision.Generation{
		RunID: run, Timestamp: time.Now().UTC().Format(time.RFC3339), Backend: linksBackend,
		Items: []provision.ProvItem{{ID: id, Ref: id, Status: "installed"}}, AddedRefs: []string{id},
	})
}

// linkOfRun is an app that a run brought.
type linkOfRun struct{ run, id string }

// withoutLinks takes the apps from links out of the generations that a rollback undoes.
func withoutLinks(pending []*provision.Generation) (others []*provision.Generation, links []linkOfRun) {
	for _, g := range pending {
		if g.Backend != linksBackend {
			others = append(others, g)
			continue
		}
		for _, id := range g.AddedRefs {
			links = append(links, linkOfRun{g.RunID, id})
		}
	}
	return others, links
}

// rollbackPackages undoes the packages of the selected runs, and then their apps from links.
func rollbackPackages(notes *commandNotes, flags RollbackFlags) (interface{}, *envelope.Error) {
	pending, target := flags.selection.pending, flags.selection.target
	others, links := withoutLinks(pending)
	if len(links) == 0 {
		return rollbackOthers(notes, flags)
	}
	if !flags.DryRun && !flags.Confirm {
		return nil, rollbackUnconfirmed()
	}
	reverting, selection := flags.reverting, *flags.selection
	// Only the last part of the undo closes the run. That is the one of the apps from links.
	selection.pending, flags.reverting = others, ""
	flags.selection = &selection
	res := &RollbackResult{DryRun: flags.DryRun, Backend: linksBackend}
	if slices.ContainsFunc(others, hasPackages) {
		raw, err := rollbackOthers(notes, flags)
		if err != nil {
			return raw, err
		}
		res = raw.(*RollbackResult)
		res.Backend = "mixed"
	}
	res.TargetGeneration = pending[len(pending)-1].Number - 1
	if target != nil {
		res.TargetGeneration = target.Number
	}
	return res, res.takeLinks(notes, links, reverting)
}

// takeLinks undoes the apps from links, and says of each one what became of it.
func (r *RollbackResult) takeLinks(notes *commandNotes, links []linkOfRun, reverting string) *envelope.Error {
	run := buildRunID("rollback")
	installer := linkInstaller(run)
	if !r.DryRun {
		said, _ := installer.Recover() // with a record that cannot be read each app fails below
		notes.addChanged(unfinishedLinks(said)...)
	}
	var failed []string
	done := &provision.Generation{RunID: run, Timestamp: time.Now().UTC().Format(time.RFC3339), Backend: linksBackend,
		Items: []provision.ProvItem{}, AddedRefs: []string{}, Rollback: true}
	for _, link := range links {
		app := installer.TakeBack(link.run, link.id, programsHere(), r.DryRun)
		r.Links = append(r.Links, app)
		if app.Status == applinks.Failed {
			failed = append(failed, fmt.Sprintf("%q: %s", link.id, app.Message))
			continue
		}
		done.Items = append(done.Items, provision.ProvItem{ID: link.id, Ref: link.id, Status: app.Status})
		if app.Status == applinks.StepRemoved {
			done.RemovedRefs = append(done.RemovedRefs, link.id)
		}
	}
	if r.DryRun {
		return nil
	}
	if len(failed) == 0 && !r.Partial {
		done.RevertsRunID = reverting
	}
	r.Partial = r.Partial || len(failed) > 0
	done.Partial = r.Partial
	if len(done.Items) > 0 && provision.Write(done) == nil {
		r.NewGeneration = done.Number
	}
	if len(done.Items)+len(r.RemovedRefs) == 0 {
		return envelope.NewError(envelope.ErrRollbackFailed, "No app of this run was taken back. "+strings.Join(failed, " "))
	}
	return nil
}

// left names what an undo could not take away.
func (r *RollbackResult) left() []string {
	names := slices.Clone(r.FailedRefs)
	for _, app := range r.Links {
		if app.Status == applinks.Failed {
			names = append(names, fmt.Sprintf("%q", app.ID))
		}
	}
	return names
}
