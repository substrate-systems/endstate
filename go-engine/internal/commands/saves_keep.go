// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// SavesKeep is the answer of saves keep.
type SavesKeep struct {
	Kept KeptFile `json:"kept"`
}

// KeptFile is the save that the file of the person became.
type KeptFile struct {
	Status      string      `json:"status"` // "saved": a save that could not be kept is an error
	ID          string      `json:"id"`
	Newest      bool        `json:"newest"` // false when a newer save stays the newest one
	NotChecked  *NotChecked `json:"notChecked,omitempty"`
	StartedOver bool        `json:"startedOver,omitempty"`
	Likenesses  []string    `json:"likenesses,omitempty"`
	// NotSaved are the apps that the save has in no list: each can be an entry that the person left out,
	// and nobody could say so. The history has them as changes of the save.
	NotSaved []NotSavedApp `json:"notSaved,omitempty"`
}

// NotSavedApp is an app that a save by hand did not take, with the reason, in the words of a look.
type NotSavedApp struct {
	saves.Change
	Reason string `json:"reason"`
}

// waitingRows gives the rows of a save by hand in the history as an answer names them.
func waitingRows(changes []saves.Change) (rows []NotSavedApp) {
	for _, change := range changes {
		if change.Change == keep.MayBeLeftOut {
			rows = append(rows, NotSavedApp{change, keep.MayBeLeftOut})
		}
	}
	return rows
}

// asWaiting gives w as the rules of keep know it.
func (w waitingApp) asWaiting() keep.Waiting {
	return keep.Waiting{App: keepApp(w.entry), MayBe: keepLeftOut(w.MayBe)}
}

// waitingApp is an app that a save has waiting, with its entry as this engine reads it.
type waitingApp struct {
	manifest.WaitingApp
	entry manifest.App
}

// waitingOf gives the apps that save has waiting. An entry that this engine cannot read is none of them:
// unreadWaiting has it, and every writer of the list keeps it as it is.
func waitingOf(save *manifest.Manifest) (waiting []waitingApp) {
	for _, w := range save.WaitingApps {
		if entry, ok := w.Entry(); ok {
			waiting = append(waiting, waitingApp{w, entry})
		}
	}
	return waiting
}

func unreadWaiting(save *manifest.Manifest) (unread []manifest.WaitingApp) {
	for _, w := range save.WaitingApps {
		if _, ok := w.Entry(); !ok {
			unread = append(unread, w)
		}
	}
	return unread
}

// keepSave makes a file that capture wrote on this computer a save by hand. All that it knows comes
// from the file, because the computer can have changed since.
func keepSave(flags SavesFlags) (interface{}, *envelope.Error) {
	if flags.From == "" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "The command needs --from with the file of a save.").
			WithRemediation("Run 'endstate capture --out <file>' and give this file to --from.")
	}
	folder, err := os.MkdirTemp("", safepath.Mine("endstate-save-"))
	if err != nil {
		return nil, saveNotWritten("write_failed", err)
	}
	defer os.RemoveAll(folder)
	file, failure := readPersonFile(flags.From, folder)
	if failure != nil {
		return nil, failure
	}
	if flags.Locked != "" {
		if !manifest.IsLockedSave(flags.Locked) {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "The file of --locked is no locked save, so nothing was kept.").
				WithRemediation("Lock the save first, and give that file to --locked.").
				WithDetail(map[string]string{"path": flags.Locked})
		}
		if file.from, err = filepath.Abs(flags.Locked); err != nil {
			return nil, saveNotWritten("write_failed", err)
		}
	}

	release, failure := changeSaves(flags.Events)
	if failure != nil {
		return nil, failure
	}
	defer release()
	store := keptSavesFn()
	for try := 1; ; try++ {
		kept, err := file.keepIn(store)
		switch {
		case errors.Is(err, saves.ErrChanged) && try < 3:
			continue
		case err != nil:
			return nil, savesError(err)
		}
		return SavesKeep{*kept}, nil
	}
}

// personFile is the file of the person, as a copy that nobody changes while it is read.
type personFile struct {
	keptSave
	from   string // where the person has it
	hash   string
	at     time.Time // of the capture
	now    time.Time
	folder string
}

func readPersonFile(from, folder string) (*personFile, *envelope.Error) {
	refuse := func(why string) *envelope.Error {
		return envelope.NewError(envelope.ErrManifestValidationError, why).
			WithRemediation("Save this computer again, and keep that file.").
			WithDetail(map[string]string{"path": from})
	}
	damaged := func() *envelope.Error {
		return envelope.NewError(envelope.ErrManifestParseError, "The file is damaged or is no save, so it was not kept.").
			WithRemediation("Save this computer again.").
			WithDetail(map[string]string{"path": from})
	}
	absolute, err := filepath.Abs(from)
	if err != nil {
		return nil, damaged()
	}
	info, err := os.Stat(absolute)
	if errors.Is(err, os.ErrNotExist) {
		return nil, envelope.NewError(envelope.ErrManifestNotFound, "The file does not exist.").WithDetail(map[string]string{"path": from})
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, damaged()
	}
	file := &personFile{from: absolute, folder: folder}
	file.path = filepath.Join(folder, "file"+manifest.BundleExt)
	if file.hash, err = copyAndHash(absolute, file.path); err != nil {
		var full *notWritten
		if errors.As(err, &full) {
			return nil, saveNotWritten("write_failed", err)
		}
		return nil, damaged()
	}
	const others = "The file does not say on which computer it was made. A file to share or for other systems cannot be the save of this computer, and neither can one of an older version of Endstate."
	if file.save, err = readWholeSave(file.path); err != nil {
		if _, err := manifest.LoadManifest(absolute); err == nil { // capture --sanitize writes a plain one
			return nil, refuse(others)
		}
		return nil, damaged()
	}

	computer, _ := readComputerID()
	at, timeErr := time.Parse(time.RFC3339, file.save.Captured)
	switch {
	case file.save.ComputerID == "" || timeErr != nil:
		return nil, refuse(others)
	case file.save.CaptureOS != captureGOOSFn() || !strings.EqualFold(file.save.ComputerID, computer):
		return nil, refuse("The file was made on another computer, or before this one got a new ID.")
	case saveHoldsLogin(file.save):
		return nil, refuse("The file holds an address with a password or a token, which no save of this computer may have.")
	}
	// merge may keep the file as it is, so nothing else would check it.
	var refused *bundle.SaveRefusedError
	if err := bundle.CheckSave(file.path); errors.As(err, &refused) {
		return nil, refuse("A restore would refuse the file as a whole, so it was not kept: " + refused.Reason)
	} else if err != nil {
		return nil, saveNotWritten("write_failed", err)
	}
	// A clock that was wrong must not make each later save an older one.
	file.at, file.now = at, savesNowFn()
	if file.now.Before(at) {
		file.at = file.now
	}
	return file, nil
}

// notWritten is an error of the copy, and not of the file that is copied.
type notWritten struct{ error }

func (e *notWritten) Unwrap() error { return e.error }

type copyWriter struct{ *os.File }

func (w copyWriter) Write(data []byte) (int, error) {
	n, err := w.File.Write(data)
	if err != nil {
		err = &notWritten{err}
	}
	return n, err
}

func copyAndHash(from, to string) (hash string, err error) {
	source, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", &notWritten{err}
	}
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(copyWriter{target}, sum), source)
	if closed := target.Close(); err == nil && closed != nil {
		err = &notWritten{closed}
	}
	return hex.EncodeToString(sum.Sum(nil)), err
}

// readWholeSave gives the manifest after it has read every file of the archive, which checks its content.
func readWholeSave(path string) (*manifest.Manifest, error) {
	archive, err := manifest.OpenBundle(path)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	save, err := archive.LoadManifest()
	if err != nil {
		return nil, err
	}
	left := manifest.BundleLimits.Bytes
	for _, file := range archive.File {
		if bundle.IsLookEntry(file.Name) {
			continue // a damaged icon costs only itself
		}
		if err := manifest.CopyBundleEntry(io.Discard, file, &left); err != nil {
			return nil, err
		}
	}
	return save, nil
}

func (f *personFile) keepIn(store *saves.Store) (*KeptFile, error) {
	list, err := store.Read()
	startOver := errors.Is(err, saves.ErrDamaged)
	if err != nil && !startOver {
		return nil, err
	}
	if list.ReadOnly() {
		return nil, saves.ErrNewer
	}
	save, there := list.OfFile(f.hash)
	if there { // the file can bring back a copy that is lost or damaged
		if there, err = store.Whole(save); err != nil {
			return nil, err
		}
	}
	if there {
		if save.PersonFile != f.from {
			if list, err = store.Place(list, save.ID, f.from); err != nil {
				return nil, err
			}
		}
		return &KeptFile{Status: "saved", ID: save.ID, Newest: save.ID == list.Current, NotChecked: notCheckedOf(list, save), Likenesses: likenesses(save.Changes), NotSaved: waitingRows(save.Changes)}, nil
	}

	older, err := store.ForHistory(list, f.hash, f.at, f.now)
	if err != nil {
		return nil, err
	}
	last := list.Last
	if older {
		last = keep.Content{} // they decided that later
	}
	before, missedBefore := f.readBefore(store, list, older)

	path, missing, changes, err := f.merge(before, last)
	if err != nil {
		return nil, err
	}
	saved, err := manifest.LoadManifestOrBundle(path)
	if err != nil {
		return nil, err
	}
	keeps := f.missingSettings(store, list, before, missedBefore, saved, missing)
	allRead := len(missing.Sources) == 0
	var notChecked json.RawMessage
	if len(missing.Sources)+len(missing.Apps)+len(missing.NotKept)+len(missing.Settings) > 0 {
		notChecked, _ = jsontext.Marshal(missing)
	} else {
		missing = nil
	}
	content := keptContent(saved)
	if slices.Contains(f.save.ReadSources, "uninstall_list") {
		for _, change := range keep.Compare(keptContent(before.save), content) {
			if change.Likeness != "" {
				changes = append(changes, change)
			}
		}
	}
	for i := range changes { // a row never shows an address that holds a login
		row := &changes[i]
		for _, text := range []*string{&row.Source, &row.Ref, &row.Name, &row.Key, &row.Publisher, &row.Title, &row.From, &row.To, &row.Likeness} {
			if addresses.HoldsLogin(*text) {
				*text = ""
			}
		}
	}
	fresh := saves.NewSave{
		Kind: saves.ByHand, At: f.at, Now: f.now, File: path, Apps: len(saved.Apps), PersonFile: f.from, PersonHash: f.hash,
		NotChecked: notChecked, Keeps: keeps, Content: content, Changes: changes,
	}
	notes := list.Notes
	if captureGOOSFn() == "windows" && allRead && !older {
		// The capture of this file saw the runtimes and other parts of Windows, and saved none of them.
		if seen := readUninstallList(); seen.Err == nil {
			notes.Seen = entriesBeside(seen.Entries, keptContent(saved))
		}
	}
	notes.Seen = seenEntries(notes.Seen, saved.LeftOut)
	if startOver {
		list, err = store.StartOver(fresh, saves.Notes{Seen: notes.Seen})
	} else {
		list, err = store.Add(list, fresh, notes)
	}
	if err != nil {
		return nil, err
	}
	kept, _ := list.OfFile(f.hash)
	return &KeptFile{Status: "saved", ID: kept.ID, Newest: kept.ID == list.Current, NotChecked: missing, StartedOver: startOver, Likenesses: likenesses(kept.Changes), NotSaved: waitingRows(kept.Changes)}, nil
}

// readBefore reads the save that this one builds on. One that nobody can read must not stop a new save, and
// what it had taken from the save before it is still there. So the engine then takes that earlier one. The
// list still says what the person left out of their last save by hand, and that counts, and not what they
// left out before it. With older, this file is from before that save.
func (f *personFile) readBefore(store *saves.Store, list saves.List, older bool) (keptSave, *NotChecked) {
	save, there := list.CurrentAt(f.at, f.now)
	lastLost := false
	for range list.Saves { // an edited list can name saves in a circle
		if !there {
			break
		}
		before, err := readKept(store, save)
		if err != nil {
			lastLost = lastLost || list.IsLastByHand(save)
			save, there = list.Earlier(save)
			continue
		}
		if lastLost && !older {
			here := sourcesHereOf(f.save, before.save)
			out := keep.In(here.mark(keptContent(before.save)), here.mark(list.Last).LeftOut)
			var apps []manifest.App
			for i, app := range before.save.Apps {
				if !slices.Contains(out, i) {
					apps = append(apps, app)
				}
			}
			before.save.Apps, before.save.LeftOut = apps, nil // merge takes the left-out apps of the list
		}
		return before, notCheckedOf(list, list.LastOfSettings(save))
	}
	return keptSave{save: &manifest.Manifest{}}, nil
}

// merge writes the kept copy: the file of the person, with the apps of each source that did not answer
// from the save before. left names the apps that wait in the copy, in no list.
func (f *personFile) merge(before keptSave, last keep.Content) (path string, missing *NotChecked, left []saves.Change, err error) {
	missing = &NotChecked{}
	failed := unreadSources(f.save, before.save)
	for _, source := range slices.Sorted(maps.Keys(failed)) {
		missing.Sources = append(missing.Sources, NotCheckedSource{source})
	}
	here := sourcesHereOf(f.save, before.save)
	file, base := here.mark(keptContent(f.save)), here.mark(keptContent(before.save))
	kept := keep.ByHand(file, base, here.mark(last).LeftOut, failed)
	for _, app := range kept.NotKept {
		missing.NotKept = append(missing.NotKept, NotCheckedApp{Source: app.Source, Ref: app.Ref, Name: app.Name})
	}

	changes := bundle.AppChanges{Record: map[string]json.RawMessage{}}
	record := func(name string, value any, none bool) {
		text, _ := jsontext.Marshal(value)
		if none {
			text = json.RawMessage("null")
		}
		changes.Record[name] = text
	}
	used := map[string]bool{}
	for i, app := range f.save.Apps {
		if slices.Contains(kept.Drop, i) {
			changes.Remove = append(changes.Remove, app.ID)
		} else {
			used[strings.ToLower(app.ID)] = true
		}
	}
	// An app of the save before, by its index in what the rules took: one of its apps, or one that waited.
	type earlier struct {
		app  manifest.App
		as   keep.App
		text json.RawMessage
	}
	var texts map[string]json.RawMessage
	isApp := func(n int) bool { return n < len(before.save.Apps) }
	if slices.ContainsFunc(kept.Take, isApp) || slices.ContainsFunc(kept.Wait, func(w keep.Wait) bool { return isApp(w.At) }) {
		if texts, err = appTexts(before.path); err != nil {
			return "", nil, nil, err
		}
	}
	waited, own := waitingOf(before.save), waitingOf(f.save)
	of := func(n int) earlier {
		switch k := n - len(before.save.Apps); {
		case k < 0:
			return earlier{before.save.Apps[n], base.Apps[n], texts[before.save.Apps[n].ID]}
		case k < len(waited):
			return earlier{waited[k].entry, base.Waiting[k].App, waited[k].App}
		default:
			k -= len(waited)
			return earlier{own[k].entry, file.Waiting[k].App, own[k].App}
		}
	}
	// As withoutLogins does for a capture: an app whose address holds a login is not kept, and is named.
	withLogin := func(one earlier) bool {
		app := one.app
		if !holdsLogin(app.Refs, app.ID, app.DisplayName, app.Source) {
			return false
		}
		if app.DisplayName = cmp.Or(app.DisplayName, app.ID); addresses.HoldsLogin(app.DisplayName) {
			app.DisplayName = ""
		}
		missing.NotKept = append(missing.NotKept, NotCheckedApp{Source: one.as.Source, Name: app.DisplayName})
		return true
	}
	became := map[string]string{} // the new ID of a dropped entry, when its app came along
	var came []manifest.App       // the apps that come from the save before
	if len(kept.Take) > 0 {
		var taken []string
		for _, n := range kept.Take {
			taken = append(taken, of(n).app.ID)
		}
		looks := bundle.ReadLooksToKeep(before.path, taken)
		changes.Looks = map[string]bundle.Look{}
		for _, n := range kept.Take {
			one := of(n)
			if withLogin(one) {
				continue
			}
			app := one.app
			missing.Apps = append(missing.Apps, NotCheckedApp{one.as.Source, one.as.Ref, one.as.Name, one.as.Version})
			text, id := one.text, app.ID
			for k := 2; used[strings.ToLower(id)]; k++ {
				id = fmt.Sprintf("%s-%d", app.ID, k)
			}
			used[strings.ToLower(id)] = true
			if id != app.ID {
				if text, err = withID(text, id); err != nil {
					return "", nil, nil, err
				}
			}
			changes.Add, came = append(changes.Add, text), append(came, app)
			if look, ok := looks[app.ID]; ok {
				changes.Looks[id] = look
			}
			for _, i := range kept.Drop {
				if dropped := file.Apps[i]; dropped.Is(one.as) || dropped.Title == one.as.Title && strings.EqualFold(dropped.Publisher, one.as.Publisher) {
					became[f.save.Apps[i].ID] = id
				}
			}
		}
	}
	// The apps that wait. The copy keeps the whole entry of each, so that the app comes back as it was.
	waiting := unreadWaiting(f.save)
	for _, w := range kept.Wait {
		one, entry := of(w.At), leftOutOf(w.MayBe)
		entry.By = "" // it names the entry for the app, and is no name of leftOut
		if withLogin(one) {
			continue
		}
		waiting = append(waiting, manifest.WaitingApp{App: one.text, MayBe: entry})
		left = append(left, keep.Waiting{App: one.as, MayBe: w.MayBe}.Change())
	}
	if len(waiting)+len(f.save.WaitingApps) > 0 {
		record("waitingApps", waiting, len(waiting) == 0)
	}

	if len(failed)+len(f.save.UnreadApps) > 0 || kept.OutChanged {
		// A name that no list of left-out apps had comes from a row of the save before: the person left
		// out the app of that row, and the row gave the name. The ID of a row is the name that the person
		// took out themselves.
		given := slices.Concat(file.LeftOut, base.LeftOut, last.LeftOut)
		fromRow := func(name *keep.App) {
			if name.By == "" && !slices.ContainsFunc(given, func(entry keep.App) bool {
				return slices.ContainsFunc(append([]keep.App{entry}, entry.Also...), func(other keep.App) bool {
					return other.Source == name.Source && strings.EqualFold(other.Ref, name.Ref)
				})
			}) {
				name.By = map[bool]string{true: manifest.ByPerson, false: manifest.BySource}[name.Source == "by_hand"]
			}
		}
		leftOut := make([]manifest.LeftOutApp, 0, len(kept.LeftOut))
		for _, app := range kept.LeftOut {
			app.Also = slices.Clone(app.Also)
			fromRow(&app)
			for i := range app.Also {
				fromRow(&app.Also[i])
			}
			entry := byLabel(leftOutOf(app))
			if entry.Source != "by_hand" || !slices.ContainsFunc(leftOut, func(other manifest.LeftOutApp) bool {
				return other.Source == entry.Source && strings.EqualFold(other.Ref, entry.Ref)
			}) {
				leftOut = append(leftOut, entry)
			}
		}
		slices.SortFunc(leftOut, func(a, b manifest.LeftOutApp) int {
			return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref), cmp.Compare(a.Publisher, b.Publisher))
		})
		record("leftOut", leftOut, len(leftOut) == 0)
	}
	if len(failed)+len(f.save.UnreadApps) > 0 {
		read := slices.Clone(f.save.ReadSources)
		for _, source := range before.save.ReadSources {
			if failed[source] {
				read = append(read, source)
			}
		}
		slices.Sort(read)
		record("readSources", read, len(read) == 0)
		f.carryInventory(before.save, failed, record)
	}
	packages := maps.Clone(before.save.SourceInventory) // carryInventory takes those of a silent manager
	maps.DeleteFunc(packages, func(manager string, _ []string) bool { return !failed[manager] })
	if list := missingWithAdded(f.save, before.save, came, packages); list != nil {
		record("missingSettings", list, false)
	}
	if len(changes.Remove) > 0 && len(f.save.Settings) > 0 {
		var settings []manifest.PortableSetting
		for _, setting := range f.save.Settings {
			if slices.Contains(changes.Remove, setting.AppID) {
				if setting.AppID = became[setting.AppID]; setting.AppID == "" {
					continue // the person left the app out
				}
			}
			settings = append(settings, setting)
		}
		record("settings", settings, len(settings) == 0)
	}
	// A file of version 1 or 2 can have leftOut, from a build between two releases. Its copy gets version 3.
	old := f.save.HasChoices() && !bundle.HasChoicesVersion(f.path)
	if len(changes.Remove)+len(changes.Add)+len(changes.Record) == 0 && !old {
		return f.path, missing, left, nil
	}
	path = filepath.Join(f.folder, "kept"+manifest.BundleExt)
	return path, missing, left, bundle.ReplaceApps(f.path, path, changes)
}

// carryInventory takes over the packages of a distribution manager that did not answer.
func (f *personFile) carryInventory(before *manifest.Manifest, failed map[string]bool, record func(name string, value any, none bool)) {
	inventory, sections, carries := maps.Clone(f.save.SourceInventory), maps.Clone(f.save.SourceInventorySections), false
	for manager, names := range before.SourceInventory {
		if failed[manager] {
			inventory, sections = joinInventory(inventory, sections, manager, names, before.SourceInventorySections[manager])
			carries = true
		}
	}
	if carries {
		record("sourceInventory", inventory, false)
		record("sourceInventorySections", sections, len(sections) == 0)
	}
}

// joinInventory adds the packages of an earlier save to the list of manager, which was read in part or
// not at all.
func joinInventory(inventory map[string][]string, sections map[string]map[string]string, manager string, names []string, of map[string]string) (map[string][]string, map[string]map[string]string) {
	if len(names) == 0 {
		return inventory, sections
	}
	if inventory == nil {
		inventory = map[string][]string{}
	}
	all := slices.Concat(inventory[manager], names)
	slices.Sort(all)
	inventory[manager] = slices.Compact(all)
	joined := maps.Clone(of)
	if joined == nil {
		joined = map[string]string{}
	}
	maps.Copy(joined, sections[manager])
	if len(joined) > 0 {
		if sections == nil {
			sections = map[string]map[string]string{}
		}
		sections[manager] = joined
	}
	return inventory, sections
}

// missingSettings names the settings that the new save lacks because nobody could read them, and gives
// the saves that still have them.
func (f *personFile) missingSettings(store *saves.Store, list saves.List, before keptSave, missedBefore *NotChecked, saved *manifest.Manifest, missing *NotChecked) (keeps []string) {
	catalog, _ := loadModuleCatalogFn(resolveRepoRootFn())
	named := map[string]bool{} // what the save before has, or misses itself
	for _, module := range before.completeModules() {
		named[module] = true
	}
	if missedBefore != nil {
		for _, settings := range missedBefore.Settings {
			named[settings.Module] = true
		}
	}
	unread := map[string]bool{}
	if slices.Contains(f.save.UnreadSettings, manifest.AllSettings) {
		maps.Copy(unread, named)
	}
	if waiting := waitingOf(saved); len(missing.Apps)+len(waiting) > 0 {
		// The apps of a source that did not answer, and the apps that wait: nobody looked for their settings.
		users := newModuleUsers(catalog, before.save.Settings).among(ownersInSave(before.save))
		earlier := slices.Clone(before.save.Apps)
		for _, w := range waitingOf(before.save) {
			earlier = append(earlier, w.entry)
		}
		for _, app := range earlier {
			id := keepApp(app)
			if slices.ContainsFunc(missing.Apps, func(a NotCheckedApp) bool { return a.Source == id.Source && a.Ref == id.Ref }) {
				maps.Copy(unread, users.of(app))
			}
		}
		for _, w := range waiting {
			maps.Copy(unread, users.of(w.entry))
		}
	}
	for _, module := range (keptSave{save: saved}).modules() {
		delete(unread, module)
	}
	for _, module := range f.save.UnreadSettings { // also one of which the save has a part
		if module != manifest.AllSettings {
			unread[module] = true
		}
	}

	has := map[string][]string{}
	for _, module := range slices.Sorted(maps.Keys(unread)) {
		in := ""
		for _, save := range list.ByChoice() {
			if save.File == nil {
				continue
			}
			if _, read := has[save.ID]; !read {
				has[save.ID] = nil
				if older, err := readKept(store, save); err == nil {
					has[save.ID] = older.completeModules()
				}
			}
			if slices.Contains(has[save.ID], module) {
				in = save.ID
				break
			}
		}
		if in == "" && !named[module] {
			continue
		}
		missing.Settings = append(missing.Settings, NotCheckedSettings{SavedSettings{module, settingsName(catalog, module)}, in})
		if in != "" && !slices.Contains(keeps, in) {
			keeps = append(keeps, in)
		}
	}
	return keeps
}

func settingsName(catalog map[string]*modules.Module, id string) string {
	if m := catalog[id]; m != nil {
		return resolveModuleDisplayName(m)
	}
	return moduleDirName(id)
}

// unreadSources gives the sources that the capture of file could not read. The file does not say that it
// tried a source that before does not know either, except for those that Windows always has.
func unreadSources(file, before *manifest.Manifest) map[string]bool {
	known := slices.Clone(before.ReadSources)
	if captureGOOSFn() == "windows" {
		known = append(known, "winget", "chocolatey", "uninstall_list")
	}
	known = append(known, sourcesHereOf(file, before).of(keptContent(before))...)
	failed := map[string]bool{}
	for _, source := range known {
		if source != "" && !slices.Contains(file.ReadSources, source) {
			failed[source] = true
		}
	}
	return failed
}

// keptContent is what a save says about apps, as the rules for kept saves take it.
func keptContent(save *manifest.Manifest) (content keep.Content) {
	for _, app := range save.Apps {
		content.Apps = append(content.Apps, keepApp(app))
	}
	for _, entry := range save.LeftOut {
		content.LeftOut = append(content.LeftOut, keepLeftOut(entry))
	}
	for _, entry := range save.UnreadApps {
		app := keep.App{Source: entry.Source, Ref: entry.Ref}
		if entry.Source == "uninstall_list" {
			app.Key = entry.Ref
		}
		content.Unread = append(content.Unread, app)
	}
	for _, w := range waitingOf(save) {
		content.Waiting = append(content.Waiting, w.asWaiting())
	}
	return content
}

func keepLeftOut(entry manifest.LeftOutApp) keep.App {
	app := keep.App{Source: entry.Source, Ref: entry.Ref, Key: entry.Key, Publisher: entry.Publisher, Name: entry.Name, Title: keep.Title(entry.Name, entry.Version), Version: entry.Version, By: entry.By}
	switch entry.Source {
	case "uninstall_list":
		app.Key = entry.Ref
	case "winget", "msstore", "chocolatey", "flatpak":
		app.Install = place{entry.Source, entry.Ref}.key()
	}
	for _, name := range entry.Also {
		app.Also = append(app.Also, keepLeftOut(name))
	}
	return app
}

func keepApp(app manifest.App) keep.App {
	saved := savedAppOf(app)
	out := keep.App{
		Source: cmp.Or(saved.SeenSource, "other"), Ref: app.ID, Name: cmp.Or(strings.TrimSpace(app.DisplayName), app.ID),
		Version: app.SeenVersion, Held: saved.held(),
	}
	versions := []string{app.SeenVersion}
	if app.Fingerprint != nil {
		out.Key, out.Publisher = app.Fingerprint.Key, app.Fingerprint.Publisher
		versions = append(versions, app.Fingerprint.Version)
		out.Listed = app.Fingerprint.Version
	}
	out.Title = keep.Title(app.DisplayName, versions...)
	install := installPlace(saved.capturedApp)
	if install.ref != "" {
		out.Install = install.key()
		if install.source == "nix" {
			out.Install = place{"nix", nixPackage(install.ref)}.key()
		}
	}
	// savedName gives the name, as it does for an entry of leftOut. A row without a source can declare a
	// package for each system: the first one is the name here, and the others are further names.
	names, label := savedName(saved.capturedApp)
	switch {
	case label && saved.SeenSource == "uninstall_list":
		out.Source, out.Ref = "uninstall_list", out.Key
	case !label:
		out.Source, out.Ref = names[0].source, names[0].ref
		if install.ref == "" {
			// The save names it by the package of another system, and so does an entry of leftOut.
			out.Install = keepLeftOut(manifest.LeftOutApp{Source: out.Source, Ref: out.Ref}).Install
		}
		for _, name := range names[1:] {
			out.Also = append(out.Also, keepLeftOut(manifest.LeftOutApp{Source: name.source, Ref: name.ref}))
		}
	}
	if label {
		// The save names it by nothing but the ID of its row. leftOut says so with the source by_hand.
		out.Also = append(out.Also, keep.App{Source: "by_hand", Ref: app.ID})
	}
	return out
}

// byLabel gives an entry that names an app by the ID of its row that one name, under the source by_hand.
// The save has no package and no uninstall entry for such an app, so the ID under any other source would
// read as a name that the source gave.
func byLabel(entry manifest.LeftOutApp) manifest.LeftOutApp {
	names := entry.Names()
	at := slices.IndexFunc(names, func(name manifest.LeftOutApp) bool { return name.Source == "by_hand" && name.Ref != "" })
	if at < 0 {
		return entry
	}
	label := names[at]
	label.Name, label.Version = cmp.Or(label.Name, entry.Name), cmp.Or(label.Version, entry.Version)
	for i, name := range names {
		if i != at && name.Ref != "" && !strings.EqualFold(name.Ref, label.Ref) {
			label.Also = append(label.Also, name)
		}
	}
	return label
}

func leftOutOf(app keep.App) manifest.LeftOutApp {
	entry := manifest.LeftOutApp{Source: app.Source, Ref: app.Ref, Publisher: app.Publisher, Key: app.Key, Name: app.Name, Version: versionOfName(app.Name, app.Version), By: app.By}
	if app.Source == "uninstall_list" {
		entry.Key = ""
	}
	if app.Title == "" {
		entry.Name = "" // keepApp gave its ID
	}
	for _, name := range app.Also {
		entry.Also = append(entry.Also, leftOutOf(name))
	}
	return entry
}

// seenEntries adds the entries of the uninstall list that the capture saw and did not save, so that the
// daily look does not take them for new ones.
func seenEntries(seen []saves.Entry, leftOut []manifest.LeftOutApp) []saves.Entry {
	seen = slices.Clone(seen)
	for _, app := range leftOut {
		for _, entry := range app.Names() {
			if entry.Source == "uninstall_list" && !slices.Contains(seen, saves.Entry{Key: entry.Ref, Publisher: entry.Publisher}) {
				seen = append(seen, saves.Entry{Key: entry.Ref, Publisher: entry.Publisher})
			}
		}
	}
	return seen
}

// appTexts gives each app of a save as its text, with the fields that this engine does not know.
func appTexts(path string) (map[string]json.RawMessage, error) {
	data, err := manifest.ReadBundleManifest(path)
	if err != nil {
		return nil, err
	}
	var save struct {
		Apps []json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal(manifest.StripJsoncComments(data), &save); err != nil {
		return nil, err
	}
	texts := map[string]json.RawMessage{}
	for _, text := range save.Apps {
		var app struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(text, &app) == nil {
			texts[app.ID] = text
		}
	}
	return texts, nil
}

func withID(app json.RawMessage, id string) (json.RawMessage, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(app, &members); err != nil {
		return nil, err
	}
	members["id"], _ = jsontext.Marshal(id)
	return jsontext.Marshal(members)
}
