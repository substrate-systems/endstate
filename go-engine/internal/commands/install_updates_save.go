// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// errOtherComputer says that this computer has another ID than the save, or none.
var errOtherComputer = errors.New("the save is of another computer")

// save brings the kept saves up to date after the last app, and says what they have then. hadTurn
// says that the run came to its turn at the package managers.
func (r *updateRun) save(result *InstallUpdatesResult, hadTurn bool) {
	if !r.facts.hasSave {
		result.Save = &RunSave{Status: "no_save"}
		return
	}
	store := keptSavesFn()
	result.Save, result.AlsoChanged = &RunSave{Status: "nothing_to_save"}, []ChangedVersion{}
	switch {
	case !hadTurn: // the person stopped it before
	case !r.locked:
		result.Save = &RunSave{Status: "failed", Reason: "lock_unavailable"}
	default:
		saved, also, err := saveVersions(store, result.Apps)
		if err != nil {
			r.warn("the new versions could not be saved", err)
			saved = &RunSave{Status: "failed", Reason: saveReason(err)}
		} else if also != nil {
			result.AlsoChanged = also
		}
		result.Save = saved
	}

	list, err := store.Read()
	current, there := list.CurrentSave()
	if err != nil || !there {
		return
	}
	newest, err := readKept(store, current)
	if err != nil {
		return
	}
	content := keptContent(newest.save)
	for i, app := range result.Apps {
		if app.InstalledVersion != "" {
			result.Apps[i].InSave = new(slices.ContainsFunc(content.Apps, func(saved keep.App) bool {
				return saved.Is(app.asSaved()) && (keep.SameVersion(saved.Version, app.InstalledVersion) || sameVersion(app.Source, saved.Version, app.InstalledVersion))
			}))
		}
	}
}

func (a UpdatedApp) asSaved() keep.App { return keep.App{Source: a.Source, Ref: a.Ref} }

// hasNewVersion says that the run changed the app, also when its installer reported an error.
func (a UpdatedApp) hasNewVersion() bool {
	return a.Status == driver.StatusUpdated || a.Status == driver.StatusFailed && a.InstalledVersion != "" && sameVersion(a.Source, a.InstalledVersion, a.Available)
}

// saveVersions reads the installed apps once and writes their versions into the newest save and into
// the one to compare with.
func saveVersions(store *saves.Store, apps []UpdatedApp) (*RunSave, []ChangedVersion, error) {
	var once *savesLook
	look := func() (*savesLook, error) {
		if once == nil {
			look, failure := lookForSaves()
			if failure != nil {
				return nil, errors.New(failure.Message)
			}
			once = look
		}
		return once, nil
	}
	folder, err := os.MkdirTemp("", safepath.Mine("endstate-save-"))
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(folder)
	for try := 1; ; try++ {
		saved, also, err := saveVersionsOnce(store, look, folder, apps)
		if !errors.Is(err, saves.ErrChanged) || try == 3 {
			return saved, also, err
		}
	}
}

func saveVersionsOnce(store *saves.Store, look func() (*savesLook, error), folder string, apps []UpdatedApp) (*RunSave, []ChangedVersion, error) {
	list, err := store.Read()
	if err != nil {
		return nil, nil, err
	}
	if list.ReadOnly() {
		return nil, nil, saves.ErrNewer
	}
	current, there := list.CurrentSave()
	if !there {
		return &RunSave{Status: "no_save"}, nil, nil
	}
	newest, answered, err := bothSaves(store, current)
	if err != nil {
		return nil, nil, err
	}
	if computer, _ := readComputerID(); computer == "" || !strings.EqualFold(newest.save.ComputerID, computer) {
		return nil, nil, errOtherComputer
	}
	l, err := look()
	if err != nil {
		return nil, nil, err
	}

	var updated []keep.App
	for _, app := range apps {
		if app.hasNewVersion() {
			updated = append(updated, app.asSaved())
		}
	}
	notes := list.Notes
	notes.Blocked = slices.DeleteFunc(slices.Clone(notes.Blocked), func(b saves.Block) bool { return slices.ContainsFunc(updated, b.App().Is) })
	was, before := keptContent(newest.save), keptContent(answered.save)
	inNewest, inAnswered := keep.Renewal(l.asRead(was), l.asRead(before), l.found, l.failed(was, before), list.Last, undoneApps(list.Notes.Blocked), updated)
	if len(inNewest)+len(inAnswered) == 0 {
		if len(notes.Blocked) < len(list.Notes.Blocked) {
			_, err = store.Note(list, notes)
		}
		return &RunSave{Status: "nothing_to_save"}, nil, err
	}

	next, err := l.write(folder, "newest", newest, inNewest)
	if err != nil {
		return nil, nil, err
	}
	save := saves.NewSave{Kind: saves.Update, At: savesNowFn(), File: next.path, Apps: len(next.save.Apps), Changes: []saves.Change{}}
	accepted := next
	if newest.path != answered.path {
		if accepted, err = l.write(folder, "answered", answered, inAnswered); err != nil {
			return nil, nil, err
		}
		save.Answered = accepted.path
	}
	save.Unanswered = keep.Unanswered(keptContent(accepted.save), keptContent(next.save))
	for _, d := range inNewest {
		save.Changes = append(save.Changes, d.Change(was, l.found))
	}
	if list, err = store.Add(list, save, notes); err != nil {
		return nil, nil, err
	}

	also := []ChangedVersion{}
	messages := likenesses(save.Changes)
	add := func(content keep.Content, d keep.Difference) {
		change := d.Change(content, l.found)
		if change.Likeness != "" && !slices.Contains(messages, change.Likeness) {
			messages = append(messages, change.Likeness)
		}
		named := slices.ContainsFunc(apps, func(app UpdatedApp) bool { return l.found[d.Found].Is(app.asSaved()) })
		if !named && change.To != "" {
			also = append(also, ChangedVersion{AppName{change.Source, change.Ref}, change.Name, change.From, change.To})
		}
	}
	for _, d := range inAnswered {
		add(before, d)
	}
	for _, d := range inNewest { // an app that only a save by itself has
		if !slices.ContainsFunc(before.Apps, l.found[d.Found].Is) {
			add(was, d)
		}
	}
	return &RunSave{Status: "saved", ID: list.Current, Likenesses: messages}, also, nil
}
