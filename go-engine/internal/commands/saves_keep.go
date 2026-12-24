// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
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

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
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
		return nil, damaged()
	}
	const others = "The file does not say on which computer it was made. A file to share or for other systems cannot be the save of this computer, and neither can one of an older version of Endstate."
	if file.save, err = manifest.LoadManifestOrBundle(file.path); err != nil || !readableArchive(file.path) {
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
	}
	// A clock that was wrong must not make each later save an older one.
	file.at = at
	if now := savesNowFn(); now.Before(at) {
		file.at = now
	}
	return file, nil
}

func copyAndHash(from, to string) (hash string, err error) {
	source, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(target, sum), source)
	return hex.EncodeToString(sum.Sum(nil)), errors.Join(err, target.Close())
}

// readableArchive reads every file of an archive, which checks its content.
func readableArchive(path string) bool {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer archive.Close()
	for _, file := range archive.File {
		content, err := file.Open()
		if err != nil {
			return false
		}
		_, err = io.Copy(io.Discard, content)
		if errors.Join(err, content.Close()) != nil {
			return false
		}
	}
	return true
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
	if save, there := list.OfFile(f.hash); there {
		if save.PersonFile != f.from {
			if list, err = store.Place(list, save.ID, f.from); err != nil {
				return nil, err
			}
		}
		return &KeptFile{Status: "saved", ID: save.ID, Newest: save.ID == list.Current, NotChecked: notCheckedOf(list, save)}, nil
	}

	older := list.Older(f.at)
	last := list.Last
	if older {
		last = keep.Content{} // they decided that later
	}
	var before keptSave
	var missedBefore *NotChecked
	if save, there := list.CurrentAt(f.at); there {
		if before, err = readKept(store, save); err == nil { // a damaged one must not stop a new save
			missedBefore = notCheckedOf(list, save)
		}
	}
	if before.save == nil {
		before.save = &manifest.Manifest{}
	}

	path, missing, err := f.merge(before, last)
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
		notChecked, _ = json.Marshal(missing)
	} else {
		missing = nil
	}
	save := saves.NewSave{
		Kind: saves.ByHand, At: f.at, File: path, Apps: len(saved.Apps), PersonFile: f.from, PersonHash: f.hash,
		NotChecked: notChecked, Keeps: keeps, Content: keptContent(saved),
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
		list, err = store.StartOver(save, saves.Notes{Seen: notes.Seen})
	} else {
		list, err = store.Add(list, save, notes)
	}
	if err != nil {
		return nil, err
	}
	kept, _ := list.OfFile(f.hash)
	return &KeptFile{Status: "saved", ID: kept.ID, Newest: kept.ID == list.Current, NotChecked: missing, StartedOver: startOver}, nil
}

// merge writes the kept copy: the file of the person, with the apps of each source that did not answer
// from the save before.
func (f *personFile) merge(before keptSave, last keep.Content) (path string, missing *NotChecked, err error) {
	missing = &NotChecked{}
	failed := unreadSources(f.save, before.save)
	for _, source := range slices.Sorted(maps.Keys(failed)) {
		missing.Sources = append(missing.Sources, NotCheckedSource{source})
	}
	file, base := keptContent(f.save), keptContent(before.save)
	kept := keep.ByHand(file, base, last.LeftOut, failed)
	for _, app := range kept.NotKept {
		missing.NotKept = append(missing.NotKept, NotCheckedApp{Source: app.Source, Ref: app.Ref, Name: app.Name})
	}

	changes := bundle.AppChanges{Record: map[string]json.RawMessage{}}
	used := map[string]bool{}
	for i, app := range f.save.Apps {
		if slices.Contains(kept.Drop, i) {
			changes.Remove = append(changes.Remove, app.ID)
		} else {
			used[strings.ToLower(app.ID)] = true
		}
	}
	became := map[string]string{} // the new ID of a dropped entry, when its app came along
	if len(kept.Take) > 0 {
		texts, err := appTexts(before.path)
		if err != nil {
			return "", nil, err
		}
		for _, n := range kept.Take {
			app := before.save.Apps[n]
			missing.Apps = append(missing.Apps, NotCheckedApp{base.Apps[n].Source, base.Apps[n].Ref, base.Apps[n].Name, base.Apps[n].Version})
			text, id := texts[app.ID], app.ID
			for k := 2; used[strings.ToLower(id)]; k++ {
				id = fmt.Sprintf("%s-%d", app.ID, k)
			}
			used[strings.ToLower(id)] = true
			if id != app.ID {
				if text, err = withID(text, id); err != nil {
					return "", nil, err
				}
			}
			changes.Add = append(changes.Add, text)
			for _, i := range kept.Drop {
				if dropped := file.Apps[i]; dropped.Is(base.Apps[n]) || dropped.Title == base.Apps[n].Title && strings.EqualFold(dropped.Publisher, base.Apps[n].Publisher) {
					became[f.save.Apps[i].ID] = id
				}
			}
		}
	}

	record := func(name string, value any, none bool) {
		text, _ := json.Marshal(value)
		if none {
			text = json.RawMessage("null")
		}
		changes.Record[name] = text
	}
	if len(failed)+len(f.save.UnreadApps) > 0 {
		leftOut := make([]manifest.LeftOutApp, 0, len(kept.LeftOut))
		for _, app := range kept.LeftOut {
			leftOut = append(leftOut, leftOutOf(app))
		}
		slices.SortFunc(leftOut, func(a, b manifest.LeftOutApp) int {
			return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref), cmp.Compare(a.Publisher, b.Publisher))
		})
		record("leftOut", leftOut, len(leftOut) == 0)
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
	if len(changes.Remove)+len(changes.Add)+len(changes.Record) == 0 {
		return f.path, missing, nil
	}
	path = filepath.Join(f.folder, "kept"+manifest.BundleExt)
	return path, missing, bundle.ReplaceApps(f.path, path, changes)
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
	if len(missing.Apps) > 0 {
		// The apps of a source that did not answer: nobody looked for their settings.
		users := newModuleUsers(catalog, before.save.Settings)
		for _, app := range before.save.Apps {
			id := keepApp(app)
			if slices.ContainsFunc(missing.Apps, func(a NotCheckedApp) bool { return a.Source == id.Source && a.Ref == id.Ref }) {
				maps.Copy(unread, users.of(app))
			}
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
	content := keptContent(before)
	for _, app := range slices.Concat(content.Apps, content.LeftOut) {
		known = append(known, app.Source)
	}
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
		app := keep.App{Source: entry.Source, Ref: entry.Ref, Key: entry.Key, Publisher: entry.Publisher, Name: entry.Name, Title: keep.Title(entry.Name, entry.Version), Version: entry.Version}
		switch entry.Source {
		case "uninstall_list":
			app.Key = entry.Ref
		case "winget", "msstore", "chocolatey", "flatpak":
			app.Install = place{entry.Source, entry.Ref}.key()
		}
		content.LeftOut = append(content.LeftOut, app)
	}
	for _, entry := range save.UnreadApps {
		app := keep.App{Source: entry.Source, Ref: entry.Ref}
		if entry.Source == "uninstall_list" {
			app.Key = entry.Ref
		}
		content.Unread = append(content.Unread, app)
	}
	return content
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
	if from := cameFrom(saved.capturedApp, nil); saved.SeenSource == "uninstall_list" || saved.SeenSource == "" && install.ref == "" && out.Key != "" {
		out.Source, out.Ref = "uninstall_list", out.Key
	} else if len(from) > 0 {
		out.Source, out.Ref = from[0].source, from[0].ref
	}
	return out
}

func leftOutOf(app keep.App) manifest.LeftOutApp {
	entry := manifest.LeftOutApp{Source: app.Source, Ref: app.Ref, Publisher: app.Publisher, Key: app.Key, Name: app.Name, Version: versionOfName(app.Name, app.Version)}
	if app.Source == "uninstall_list" {
		entry.Key = ""
	}
	if app.Title == "" {
		entry.Name = "" // keepApp gave its ID
	}
	return entry
}

// seenEntries adds the entries of the uninstall list that the capture saw and did not save, so that the
// daily look does not take them for new ones.
func seenEntries(seen []saves.Entry, leftOut []manifest.LeftOutApp) []saves.Entry {
	seen = slices.Clone(seen)
	for _, entry := range leftOut {
		if entry.Source == "uninstall_list" && !slices.Contains(seen, saves.Entry{Key: entry.Ref, Publisher: entry.Publisher}) {
			seen = append(seen, saves.Entry{Key: entry.Ref, Publisher: entry.Publisher})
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
	members["id"], _ = json.Marshal(id)
	return json.Marshal(members)
}
