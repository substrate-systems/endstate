// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// SavesRefresh is the answer of saves refresh. The list of saves has it as the last look, without Save.
type SavesRefresh struct {
	At        time.Time       `json:"at"`
	LocalOnly bool            `json:"localOnly"`
	Status    string          `json:"status"`
	NotSaved  []WaitingChange `json:"notSaved"`
	Sources   []ScanSource    `json:"sources"`
	Save      *SavedState     `json:"save,omitempty"`
}

// WaitingChange is a change that no save by itself takes in.
type WaitingChange struct {
	saves.Change
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// The words of SavesRefresh.Status.
const (
	refreshSaved       = "saved"
	refreshUnchanged   = "unchanged"
	refreshSwitchedOff = "switched_off"
	refreshNoSave      = "no_save"
	refreshUnknown     = "computer_unknown"
)

// refreshSave brings the apps of the save up to date. Settings only come with a save by hand. When a
// person opens Endstate, it also brings back a daily run that something took away.
func refreshSave(flags SavesFlags) (interface{}, *envelope.Error) {
	result, failure := refreshApps(flags)
	if failure == nil && !flags.LocalOnly && scheduleRunSupportedFn() {
		if switches, err := keptSavesFn().Switches(); err == nil && switches.On() {
			keepDailyRun("", switches, true) // the status says why it did not work
		}
	}
	return result, failure
}

func refreshApps(flags SavesFlags) (interface{}, *envelope.Error) {
	release, failure := changeSaves(flags.Events)
	if failure != nil {
		return nil, failure
	}
	defer release()
	clearLeftFiles()
	refresh := savesRefresh{store: keptSavesFn(), byHand: flags.ByHand, localOnly: flags.LocalOnly}
	for try := 1; ; try++ {
		result, err := refresh.once()
		switch {
		case errors.Is(err, saves.ErrChanged) && try < 3:
			continue
		case refresh.failure != nil:
			return nil, refresh.failure
		case err != nil:
			return nil, savesError(err)
		}
		return result, nil
	}
}

type savesRefresh struct {
	store   *saves.Store
	byHand  bool       // the person accepts what changed
	look    *savesLook // one reading is enough, also when another run wrote the list meanwhile
	failure *envelope.Error

	localOnly bool
}

func (r *savesRefresh) once() (*SavesRefresh, error) {
	result := &SavesRefresh{At: savesNowFn().UTC().Truncate(time.Second), LocalOnly: r.localOnly, NotSaved: []WaitingChange{}, Sources: []ScanSource{}}
	list, err := r.store.Read()
	if err != nil {
		return nil, err
	}
	if list.ReadOnly() {
		return nil, saves.ErrNewer
	}
	current, there := list.CurrentSave()
	switch {
	case !there:
		result.Status = refreshNoSave
		return result, nil
	case !r.byHand:
		if switches, err := r.store.Switches(); err != nil || !switches.On() {
			result.Status = refreshSwitchedOff
			return result, err
		}
	}
	newest, answered, err := bothSaves(r.store, current)
	if err != nil {
		return nil, err
	}
	notes := list.Notes
	if computer, _ := readComputerID(); computer == "" || !strings.EqualFold(newest.save.ComputerID, computer) {
		result.Status = refreshUnknown
		notes.LastLook = lastLook(*result)
		_, err := r.store.Note(list, notes)
		return result, err
	}
	if r.look == nil {
		read := lookForSaves
		if r.localOnly {
			read = localLook
		}
		if r.look, r.failure = read(); r.failure != nil {
			return nil, errors.New("the installed apps could not be read")
		}
	}
	result.Sources = r.look.sources

	undone := undoneApps(notes.Blocked)
	if r.byHand {
		undone, notes.Blocked = nil, nil
	}
	was := keptContent(newest.save)
	var gone map[string]bool
	var take []keep.Difference
	changes := []saves.Change{}
	differences, look := r.look.beside(newest.save).compare(was, list.Last, undone)
	heldBack := sync.OnceValue(func() map[string]string { return look.heldBack(newest.save) })
	for _, d := range differences {
		switch {
		case d.Wait == keep.Gone:
			if gone == nil {
				gone = look.gone(newest.save)
			}
			if !gone[newest.save.Apps[d.Saved].ID] {
				continue
			}
		case d.Wait == keep.Uncertain && d.Found < 0: // its entry is named, and it is not gone
			continue
		case d.Wait == keep.NeedFullLook && slices.ContainsFunc(notes.Seen, seenAs(look.found[d.Found])):
			continue // the last look with Winget did not call it an app
		case (d.Wait == "" || d.Wait == keep.NeedFullLook) && d.Saved < 0 && look.found[d.Found].Source == "other" && captureGOOSFn() != "darwin":
			continue // another terminal finds other programs, so nobody knows whether it is new. On a Mac it is a folder
		case d.Wait == "" && d.Saved < 0:
			reason, held := heldBack()[seenPlace(look.apps[d.Found])]
			switch {
			case !held:
				take, changes = append(take, d), append(changes, d.Change(was, look.found))
				continue
			case reason == "":
				continue // only the package catalogue knows it under both names
			}
			d.Wait = reason // an update holds it back too
		case d.Wait == "":
			take, changes = append(take, d), append(changes, d.Change(was, look.found))
			continue
		}
		result.NotSaved = append(result.NotSaved, WaitingChange{Change: d.Change(was, look.found), Reason: d.Wait})
	}
	waiting(result, look, list, was, notes.Blocked)

	folder, err := os.MkdirTemp("", safepath.Mine("endstate-save-"))
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	next, err := look.write(folder, "newest", newest, take)
	if err != nil {
		return nil, err
	}
	is := keptContent(next.save)
	open := keep.Unanswered(keptContent(answered.save), is)
	save := saves.NewSave{Kind: saves.Automatic, At: result.At, File: next.path, Apps: len(is.Apps), Changes: changes, Unanswered: open}
	if r.byHand {
		save.Kind, save.Unanswered, save.Answers = saves.Answer, nil, open
	}
	notes.Seen = look.seen(notes.Seen, is)
	result.Status = refreshUnchanged
	if next.path != newest.path || r.byHand && len(open) > 0 {
		result.Status = refreshSaved
	}
	notes.LastLook = lastLook(*result)
	if result.Status == refreshUnchanged {
		_, err := r.store.Note(list, notes)
		return result, err
	}
	if list, err = r.store.Add(list, save, notes); err != nil {
		return nil, err
	}
	current, _ = list.CurrentSave()
	result.Save = new(savedState(r.store, list, current))
	return result, nil
}

func seenAs(app keep.App) func(saves.Entry) bool {
	return func(entry saves.Entry) bool {
		return strings.EqualFold(entry.Key, app.Key) && strings.EqualFold(entry.Publisher, app.Publisher)
	}
}

// bothSaves reads the newest save and the one that the person answered, which can be the same file.
func bothSaves(store *saves.Store, save saves.Save) (newest, answered keptSave, err error) {
	if newest, err = readKept(store, save); err != nil || save.Answered == nil {
		return keptSave{}, keptSave{}, errors.Join(err, saves.ErrDamaged)
	}
	if *save.Answered == *save.File {
		return newest, newest, nil
	}
	save.File = save.Answered
	answered, err = readKept(store, save)
	return newest, answered, err
}

func lastLook(look SavesRefresh) json.RawMessage {
	look.Save = nil
	text, _ := jsontext.Marshal(look)
	return text
}

// waiting says of each change since when it waits: since its undo, or since the first look that named it
// after the last save by hand. It adds what only an earlier look could see.
func waiting(result *SavesRefresh, look *savesLook, list saves.List, save keep.Content, blocks []saves.Block) {
	var before SavesRefresh
	_ = json.Unmarshal(list.Notes.LastLook, &before)
	for _, save := range list.Saves {
		if save.Kind == saves.ByHand && !save.MadeAt.Before(before.At) && !save.MadeAt.After(result.At) {
			before.NotSaved = nil
		}
	}
	result.NotSaved = look.stillWaiting(result.NotSaved, before.NotSaved, save, blocks)
	for i, change := range result.NotSaved {
		change.Since = result.At
		for _, earlier := range before.NotSaved {
			if earlier.Source == change.Source && strings.EqualFold(earlier.Ref, change.Ref) && earlier.Publisher == change.Publisher && earlier.Reason == change.Reason {
				change.Since = earlier.Since
			}
		}
		if change.Reason == keep.Undone {
			app := keep.App{Source: change.Source, Ref: change.Ref, Key: change.Key, Publisher: change.Publisher}
			// An app whose key changes with each version has a block for each undo. The last one counts.
			var last time.Time
			for _, block := range list.Notes.Blocked {
				if block.App().Is(app) && block.Since.After(last) {
					last = block.Since
				}
			}
			if !last.IsZero() {
				change.Since = last
			}
		}
		result.NotSaved[i] = change
	}
}
