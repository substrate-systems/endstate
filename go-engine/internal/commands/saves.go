// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// savesNowFn is a seam for tests.
var savesNowFn = time.Now

// SavesFlags holds the parsed CLI flags of the command saves.
type SavesFlags struct {
	Subcommand string
	From       string // keep: the file of the person
	ID         string // undo: the newest save that the person saw
	To         string // undo: the save to go back to
	DryRun     bool
	ByHand     bool // refresh: the person accepts what changed
	LocalOnly  bool // refresh: it reads only local lists
	Events     string
}

// SavesList is the answer of saves list.
type SavesList struct {
	Newest      *NewestSave     `json:"newest,omitempty"`
	CompareWith *AnsweredSave   `json:"compareWith,omitempty"`
	Unanswered  []saves.Change  `json:"unanswered"`
	LastLook    json.RawMessage `json:"lastLook,omitempty"`
	Settings    string          `json:"settings"` // "by_hand": no other save has new settings
	History     []SavedState    `json:"history"`
}

// likenesses gives the sentences that go with moves by likeness.
func likenesses(changes []saves.Change) (messages []string) {
	for _, change := range changes {
		if change.Likeness != "" && !slices.Contains(messages, change.Likeness) {
			messages = append(messages, change.Likeness)
		}
	}
	return messages
}

// NewestSave is the save that holds everything.
type NewestSave struct {
	ID     string    `json:"id"`
	File   string    `json:"file"`
	MadeAt time.Time `json:"madeAt"`
}

// AnsweredSave is the last state that the person made or answered.
type AnsweredSave struct {
	File       string    `json:"file"`
	AnsweredAt time.Time `json:"answeredAt"`
}

// SavedState is one save of the history.
type SavedState struct {
	ID         string         `json:"id"`
	Kind       saves.Kind     `json:"kind"`
	MadeAt     time.Time      `json:"madeAt"`
	BasedOn    string         `json:"basedOn,omitempty"`
	Apps       int            `json:"apps"`
	Changes    []saves.Change `json:"changes"`
	Answers    []saves.Change `json:"answers,omitempty"`
	NotChecked *NotChecked    `json:"notChecked,omitempty"`
	Current    bool           `json:"current"`
	CanUndo    bool           `json:"canUndo"`
	CanGoBack  bool           `json:"canGoBack"`
	UndoneAt   *time.Time     `json:"undoneAt,omitempty"`
	Places     []SavePlace    `json:"places"`
}

// SavePlace is where a save is.
type SavePlace struct {
	Place string    `json:"place"` // this_computer for the copy of the engine, or file for that of the person
	At    time.Time `json:"at"`
	File  string    `json:"file,omitempty"`
}

// NotChecked is what a save by hand could not read.
type NotChecked struct {
	Sources  []NotCheckedSource   `json:"sources,omitempty"`
	Apps     []NotCheckedApp      `json:"apps,omitempty"`    // of these sources, from the save before
	NotKept  []NotCheckedApp      `json:"notKept,omitempty"` // in the file of the person, and not in the save
	Settings []NotCheckedSettings `json:"settings,omitempty"`
}

type NotCheckedSource struct {
	Source string `json:"source"`
}

type NotCheckedApp struct {
	Source  string `json:"source"`
	Ref     string `json:"ref"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type NotCheckedSettings struct {
	SavedSettings
	SavedIn string `json:"savedIn,omitempty"` // the kept save that has them
}

// SavedSettings names the settings of one module.
type SavedSettings struct {
	Module string `json:"module"`
	Name   string `json:"name"`
}

// SavesUndo is the answer of saves undo.
type SavesUndo struct {
	DryRun   bool            `json:"dryRun"`
	Undone   SavedState      `json:"undone"`
	Newest   NewestSave      `json:"newest"`
	Changes  []saves.Change  `json:"changes"`
	Settings []SavedSettings `json:"settings"`
}

// RunSaves runs one command for the kept saves of this computer.
func RunSaves(flags SavesFlags) (interface{}, *envelope.Error) {
	if hostOSFn() == "darwin" {
		return nil, envelope.NewError(envelope.ErrNotSupported, "Endstate does not keep saves on macOS yet.")
	}
	if flags.DryRun && (flags.Subcommand == "keep" || flags.Subcommand == "refresh") {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "saves "+flags.Subcommand+" has no --dry-run. Nothing was saved.").
			WithRemediation("Run 'endstate scan --manifest <file>' to see what changed since a save.")
	}
	switch flags.Subcommand {
	case "keep":
		return keepSave(flags)
	case "list":
		return listSaves()
	case "refresh":
		return refreshSave(flags)
	case "undo":
		return undoSave(flags)
	}
	return nil, envelope.NewError(envelope.ErrManifestValidationError, "The command needs one of keep, list, refresh and undo.").
		WithRemediation("Run 'endstate saves --help'.")
}

func listSaves() (interface{}, *envelope.Error) {
	store := keptSavesFn()
	list, err := store.Read()
	if err != nil {
		return nil, savesError(err)
	}
	result := SavesList{Unanswered: []saves.Change{}, LastLook: list.Notes.LastLook, Settings: string(saves.ByHand), History: []SavedState{}}
	for _, save := range list.Saves {
		result.History = append(result.History, savedState(store, list, save))
	}
	if newest, there := list.CurrentSave(); there && newest.File != nil && newest.Answered != nil {
		result.Newest = newestSave(store, newest)
		result.CompareWith = &AnsweredSave{store.Path(*newest.Answered), newest.AnsweredAt}
		result.Unanswered = append(result.Unanswered, newest.Unanswered...)
	}
	return result, nil
}

func newestSave(store *saves.Store, save saves.Save) *NewestSave {
	return &NewestSave{save.ID, store.Path(*save.File), save.MadeAt}
}

func savedState(store *saves.Store, list saves.List, save saves.Save) SavedState {
	state := SavedState{
		ID: save.ID, Kind: save.Kind, MadeAt: save.MadeAt, BasedOn: save.Before, Apps: save.Apps,
		Changes: append([]saves.Change{}, save.Changes...), Answers: save.Answers, NotChecked: notCheckedOf(list, save),
		Current: save.ID == list.Current, CanGoBack: list.CanGoBack(save.ID), UndoneAt: save.UndoneAt, Places: []SavePlace{},
	}
	state.CanUndo = state.Current && list.CanUndo()
	if save.File != nil {
		state.Places = append(state.Places, SavePlace{"this_computer", save.MadeAt, store.Path(*save.File)})
	}
	if save.PersonFile != "" {
		state.Places = append(state.Places, SavePlace{"file", save.MadeAt, save.PersonFile})
	}
	return state
}

// notCheckedOf gives what save could not read, and names no save that has lost its file.
func notCheckedOf(list saves.List, save saves.Save) *NotChecked {
	var missing *NotChecked
	if len(save.NotChecked) == 0 || json.Unmarshal(save.NotChecked, &missing) != nil || missing == nil {
		return nil
	}
	for i, settings := range missing.Settings {
		if !slices.ContainsFunc(list.Saves, func(s saves.Save) bool { return s.ID == settings.SavedIn && s.File != nil }) {
			missing.Settings[i].SavedIn = ""
		}
	}
	return missing
}

func undoSave(flags SavesFlags) (interface{}, *envelope.Error) {
	if flags.ID == "" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "The command needs --id with the newest save.").
			WithRemediation("Run 'endstate saves list'. The first save there with \"current\": true is the newest one.")
	}
	if !flags.DryRun {
		release, err := changeSaves(flags.Events)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	store := keptSavesFn()
	for try := 1; ; try++ {
		result, refused, err := undoOnce(store, flags)
		switch {
		case errors.Is(err, saves.ErrChanged) && try < 3:
			continue
		case err != nil:
			return nil, savesError(err)
		case refused != nil:
			return nil, refused
		}
		return result, nil
	}
}

func undoOnce(store *saves.Store, flags SavesFlags) (result *SavesUndo, refused *envelope.Error, err error) {
	list, err := store.Read()
	if err != nil {
		return nil, nil, err
	}
	if list.ReadOnly() {
		return nil, nil, saves.ErrNewer
	}
	from, there := list.CurrentSave()
	notNewest := func(why string) *envelope.Error {
		return envelope.NewError(envelope.ErrSaveNotNewest, why).WithRemediation("Look at the list of saves again.")
	}
	target := from.Before
	switch {
	case !there || from.ID != flags.ID:
		return nil, notNewest("This is not the newest save."), nil
	case flags.To != "":
		if target = flags.To; !list.CanGoBack(target) {
			return nil, envelope.NewError(envelope.ErrSaveNotKept, "Endstate cannot go back to this save.").
				WithRemediation("Run 'endstate saves list' and choose a save with \"canGoBack\": true."), nil
		}
	case from.Kind == saves.ByHand:
		return nil, notNewest("The newest save is one that you made. Choose an older save to go back to."), nil
	case !list.CanUndo():
		return nil, notNewest("Endstate does not have the save before this one any more."), nil
	}
	to := list.Saves[slices.IndexFunc(list.Saves, func(s saves.Save) bool { return s.ID == target })]

	result = &SavesUndo{DryRun: flags.DryRun, Newest: *newestSave(store, to), Changes: []saves.Change{}, Settings: []SavedSettings{}}
	was, err := readKept(store, from)
	if err != nil {
		return nil, nil, err
	}
	is, err := readKept(store, to)
	if err != nil {
		return nil, nil, err
	}
	result.Changes = append(result.Changes, keep.Compare(keptContent(was.save), keptContent(is.save))...)
	before, after := was.settings(), is.settings()
	catalog, _ := loadModuleCatalogFn(resolveRepoRootFn())
	all := maps.Clone(before)
	maps.Copy(all, after)
	for _, module := range slices.Sorted(maps.Keys(all)) {
		if before[module] != after[module] {
			result.Settings = append(result.Settings, SavedSettings{module, settingsName(catalog, module)})
		}
	}

	if !flags.DryRun {
		now := savesNowFn()
		if flags.To != "" {
			list, err = store.GoBack(list, from.ID, to.ID, now)
		} else {
			list, err = store.Undo(list, from.ID, now)
		}
		if err != nil {
			return nil, nil, err
		}
		from = list.Saves[slices.IndexFunc(list.Saves, func(s saves.Save) bool { return s.ID == from.ID })]
	}
	result.Undone = savedState(store, list, from)
	return result, nil, nil
}

// changeSaves takes the lock for a command that writes the saves. Without the file of the lock,
// nothing says that no other run writes them, so nothing is written then.
func changeSaves(events string) (release func(), failure *envelope.Error) {
	if release, failure = usePackageManagers(savesEmitter(events), "saves"); failure != nil {
		return nil, failure
	}
	if !holdsLock() {
		release()
		return nil, saveNotWritten("lock_unavailable", errors.New("the file of the lock cannot be used"))
	}
	return release, nil
}

func savesEmitter(format string) *events.Emitter {
	return events.NewEmitter(buildRunID("saves"), format == "jsonl")
}

func saveNotWritten(reason string, err error) *envelope.Error {
	return envelope.NewError(envelope.ErrManifestWriteFailed, "Endstate could not write its copies of the saves.").
		WithDetail(map[string]string{"reason": reason, "error": err.Error()}).
		WithRemediation("Nothing has changed. Check the free space on the disk, then try again.")
}

func savesError(err error) *envelope.Error {
	var refused *bundle.SaveRefusedError
	switch {
	case errors.As(err, &refused):
		return saveNotWritten("write_failed", err).
			WithRemediation("Nothing has changed. A restore would refuse the new save as a whole. Save this computer again.")
	case errors.Is(err, saves.ErrNewer):
		return envelope.NewError(envelope.ErrSchemaIncompatible, "A newer version of Endstate wrote the list of saves.").
			WithRemediation("Update Endstate, then try again.")
	case errors.Is(err, saves.ErrDamaged):
		return envelope.NewError(envelope.ErrManifestParseError, "The list of saves or a kept save is damaged.").
			WithRemediation("Save this computer again. Endstate puts a damaged list aside and deletes nothing.")
	}
	return saveNotWritten("write_failed", err)
}

// keptSave is a kept save as it was read.
type keptSave struct {
	path string
	save *manifest.Manifest
}

func readKept(store *saves.Store, save saves.Save) (keptSave, error) {
	if save.File == nil {
		return keptSave{}, saves.ErrDamaged
	}
	kept := keptSave{path: store.Path(*save.File)}
	var err error
	if kept.save, err = manifest.LoadManifestOrBundle(kept.path); err != nil {
		return keptSave{}, fmt.Errorf("%w: %v", saves.ErrDamaged, err)
	}
	return kept, nil
}

// modules are those whose settings the save has.
func (k keptSave) modules() []string {
	ids := modulesWithFiles(k.save)
	for _, setting := range k.save.Settings {
		if !slices.Contains(ids, setting.ModuleID) {
			ids = append(ids, setting.ModuleID)
		}
	}
	return ids
}

// completeModules leaves out those of which the capture could read only a part, or nothing.
func (k keptSave) completeModules() []string {
	return slices.DeleteFunc(k.modules(), func(module string) bool { return slices.Contains(k.save.UnreadSettings, module) })
}

// settings gives each module a text that is the same for the same settings.
func (k keptSave) settings() map[string]string {
	folders := map[string][]string{}
	for _, id := range k.modules() {
		folders[id] = []string{"configs/" + moduleDirName(id)}
	}
	parts := map[string][]string{}
	add := func(id string, part any) {
		text, _ := json.Marshal(part)
		parts[id] = append(parts[id], string(text))
	}
	for _, setting := range k.save.Settings {
		add(setting.ModuleID, setting)
	}
	for _, entry := range k.save.Restore {
		if entry.FromModule != "" {
			add(entry.FromModule, entry)
		}
	}
	for _, lane := range k.save.LegacyConfigLanes {
		folders[lane.ModuleID] = append(folders[lane.ModuleID], path.Clean(lane.PayloadRoot))
	}
	for _, capture := range k.save.ConfigCaptures {
		add(capture.ModuleID, []any{capture.ConfigSetID, capture.SourceInstance.ID, capture.PayloadManifest})
	}
	owners := map[string][]string{} // the modules of a folder
	for id, roots := range folders {
		for _, root := range roots {
			if !slices.Contains(owners[root], id) {
				owners[root] = append(owners[root], id)
			}
		}
	}
	if archive, err := manifest.OpenBundle(k.path); err == nil {
		defer archive.Close()
		for _, file := range archive.File {
			if file.FileInfo().IsDir() {
				continue
			}
			name := path.Clean(strings.ReplaceAll(file.Name, `\`, "/"))
			for folder := path.Dir(name); folder != "." && folder != "/"; folder = path.Dir(folder) {
				for _, id := range owners[folder] {
					add(id, []any{name, file.CRC32, file.UncompressedSize64})
				}
			}
		}
	}
	texts := map[string]string{}
	for id := range folders {
		slices.Sort(parts[id])
		texts[id] = strings.Join(append(parts[id], "has settings"), "\n")
	}
	return texts
}
