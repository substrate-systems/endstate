// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"slices"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/packagesource"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// runHistory is what one run writes into the history that rollback reads: one generation for
// each backend. The run writes it again after each change, before it tells anybody about the
// change, so that whatever ends the run leaves a record of all that it finished.
type runHistory struct {
	runID   string
	numbers map[string]int // of the generation that the run has already, by backend
}

func newRunHistory(runID string) *runHistory {
	return &runHistory{runID: runID, numbers: map[string]int{}}
}

// writeProvisioningGeneration records the Provisioning Generation of a run for one backend, but
// only when something was committed — i.e. at least one ref was installed OR
// removed (pruned) this run, OR a home-manager config was activated. Idempotent
// re-runs (nothing added, removed, or activated) write no generation. It returns
// persistence failures so callers can report committed state without provenance.
//
// The end of a run writes the whole record again and says when that failed. So a write in the
// middle needs no answer of its own; it is partial, because the run did not end yet. An app
// whose installer gave no answer yet is not in the record: only the answer tells a new app
// from one that was there, and an undo must not remove that one.
//
// Separation of concerns: this records package facts plus the engine-owned
// home-manager config reference (a flakeref + generation number — still install/
// provisioning facts, not config file contents). It never touches the config
// backup directory (state/backups/) or the restore revert journal.
func writeProvisioningGeneration(history *runHistory, backend string, actions []ApplyAction, removed []string, native string, partial bool, home *provision.HomeGenRef, before ...string) error {
	var previous string
	if len(before) > 0 && native != "" {
		previous = before[0]
	}
	items := make([]provision.ProvItem, 0, len(actions))
	added := make([]string, 0)
	addedPackages := make([]provision.PackageRecord, 0)
	changedExisting := false
	for _, a := range actions {
		// Result rows can contain several backends. Each generation owns only
		// its backend's package facts; empty drivers preserve legacy callers.
		if a.Driver != "" && a.Driver != backend {
			continue
		}
		switch {
		case a.Status == "installed" || a.AddedOnFailure:
			ref := derefRef(a.Ref)
			items = append(items, provision.ProvItem{ID: a.ID, Ref: ref, Status: "installed", Version: a.Version, Resolution: a.Resolution, Tap: a.tap})
			if a.WasPresent {
				changedExisting = true
			} else {
				if !slices.Contains(added, ref) { // two profiles can name one package
					added = append(added, ref)
				}
				if backend == "winget" {
					addedPackages = append(addedPackages, provision.PackageRecord{Ref: ref, Source: packagesource.ResolveWinget(ref, a.Source)})
				}
			}
		case a.Status == "present":
			items = append(items, provision.ProvItem{ID: a.ID, Ref: derefRef(a.Ref), Status: "present", Version: a.Version, Resolution: a.Resolution})
		}
	}
	if len(added) == 0 && len(removed) == 0 && home == nil && !changedExisting {
		return nil // nothing added, removed, or activated → no new generation
	}
	generation := provision.Generation{
		Number:        history.numbers[backend],
		RunID:         history.runID,
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
		Backend:       backend,
		Items:         items,
		AddedRefs:     added,
		AddedPackages: addedPackages,
		RemovedRefs:   removed,
		Native:        native, PreviousNative: previous,
		Partial:     partial,
		HomeManager: home,
	}
	err := provision.Write(&generation)
	history.numbers[backend] = generation.Number
	return err
}

// derefRef returns the value of an ApplyAction ref pointer, or "" when nil
// (e.g. manual apps carry no package ref).
func derefRef(ref *string) string {
	if ref == nil {
		return ""
	}
	return *ref
}

func provenanceWriteError(err error) *envelope.Error {
	return envelope.NewError(envelope.ErrorCode("PROVENANCE_WRITE_FAILED"), "State committed, but provisioning provenance could not be saved.").WithDetail(map[string]interface{}{"committed": true, "raw": err.Error()})
}
