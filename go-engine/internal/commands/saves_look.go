// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// savesLook is one reading of the installed apps, for the kept saves.
type savesLook struct {
	reading *installedReading
	all     installedReading // with the entries that only a look by itself counts as apps
	states  captureSources
	apps    []capturedApp // without what has no row in scan
	found   []keep.App    // the same apps, as the rules take them
	sources []ScanSource
	local   bool // nobody asked Winget
}

func lookForSaves() (*savesLook, *envelope.Error) {
	capture := CaptureFlags{looking: true, savedFromStore: true} // one of the kept saves can have such an app
	reading, err := readInstalledApps(&capture, events.NewEmitter("", false))
	if err != nil {
		return nil, err
	}
	return newSavesLook(reading, capture, false), nil
}

func newSavesLook(reading *installedReading, capture CaptureFlags, local bool) *savesLook {
	look := &savesLook{reading: reading, states: capture.sources, sources: scanSources(reading, capture), local: local}
	look.all = *reading
	if _, asked := capture.sources["uninstall_list"]; local || !asked && captureGOOSFn() == "windows" {
		// Without the answer of Winget, capture leaves out the entries that no package has. They prove that
		// an app is there, and that something new came.
		look.all.apps = append(slices.Clone(reading.apps), reading.appsOfNoPackage()...)
	}
	look.take(&look.all)
	return look
}

// beside is the look in which each package has the uninstall entry that save has for it, as in an update
// of save.
func (l *savesLook) beside(save *manifest.Manifest) *savesLook {
	look := *l
	look.take(l.all.besideSave(save, l.states, nil))
	return &look
}

func (l *savesLook) take(reading *installedReading) {
	l.apps, l.found = nil, nil
	for n, app := range slices.Concat(reading.apps, reading.unowned) {
		if !neverListed(app) {
			found := keepApp(entryOf(app))
			found.Unsure = n >= len(reading.apps) || app.nameless()
			l.apps, l.found = append(l.apps, app), append(l.found, found)
		}
	}
}

// entryOf is app as a save would have it.
func entryOf(app capturedApp) manifest.App {
	return manifest.App{
		ID: app.ID, Refs: app.Refs, Driver: app.Driver, Source: app.Source, Version: app.Version, DisplayName: app.Name,
		Fingerprint: app.Fingerprint, SeenVersion: app.SeenVersion, SeenSource: app.SeenSource, Equivalents: app.Equivalents, Manual: app.Manual, Download: app.Download,
	}
}

// failed gives the sources of which this reading may be missing an app. One that is not on this
// computer counts only when a save has an app of it, and one of another system never does.
func (l *savesLook) failed(contents ...keep.Content) map[string]bool {
	failed := map[string]bool{}
	for source, state := range l.states {
		failed[source] = state == discovery.SourceFailed
	}
	if captureGOOSFn() == "windows" {
		failed["uninstall_list"] = l.states["uninstall_list"] != discovery.SourceSucceeded
	}
	for _, content := range contents {
		for _, source := range l.sourcesHere().of(content) {
			if source != "other" { // no source that can answer
				failed[source] = l.states[source] != discovery.SourceSucceeded
			}
		}
	}
	return failed
}

func (l *savesLook) sourcesHere() sourcesHere {
	var read []string
	for source, state := range l.states {
		if state != discovery.SourceNotAvailable {
			read = append(read, source)
		}
	}
	return newSourcesHere(read)
}

// asRead is content in which each app has the word of this reading whether its uninstall entry could
// not be read, and whether a source of this computer can have it.
func (l *savesLook) asRead(content keep.Content) keep.Content {
	content = l.sourcesHere().mark(content)
	for n, app := range content.Apps {
		content.Apps[n].Closed = app.Key != "" && slices.ContainsFunc(slices.Concat(l.reading.unread, l.reading.closed), func(p place) bool {
			return p.source == "uninstall_list" && strings.EqualFold(p.ref, app.Key)
		})
	}
	return content
}

// gone gives the IDs of the apps of save that scan calls gone.
func (l *savesLook) gone(save *manifest.Manifest) map[string]bool {
	ids := map[string]bool{}
	rows, _ := comparisonWith(save, l.reading, l.states).rows()
	for _, row := range rows {
		if row.Change == "gone" && row.Saved != nil {
			ids[row.Saved.ID] = true
		}
	}
	return ids
}

// heldBack gives the places of the apps that an update of save does not add, each with the reason why it
// waits. An app that the person certainly left out has none.
func (l *savesLook) heldBack(save *manifest.Manifest) map[string]string {
	held := map[string]string{}
	for _, row := range comparisonWith(save, l.reading, l.states).match().found {
		switch at := seenPlace(row.capturedApp); {
		case row.saved != nil:
		case len(row.leftOut) > 0:
			held[at] = ""
		case len(row.couldBe) > 0, len(row.namesakes) > 0:
			held[at] = keep.Uncertain
		case len(row.couldBeOut) > 0:
			held[at] = keep.MayBeLeftOut
		}
	}
	return held
}

func seenPlace(app capturedApp) string {
	from := leftOutEntry(app)
	return place{from.Source, from.Ref}.key()
}

// changes gives what writes the entries of differences into save.
func (l *savesLook) changes(save *manifest.Manifest, differences []keep.Difference) (changes bundle.AppChanges, err error) {
	changes.Looks, changes.Record = map[string]bundle.Look{}, map[string]json.RawMessage{}
	reader := newLookReader(true)
	var added []manifest.App // what save had not, or not from this place
	used := map[string]bool{}
	for _, app := range save.Apps {
		used[strings.ToLower(app.ID)] = true
	}
	waiting, back := waitingOf(save), false
	// waited takes the app that waits in the save and that found is. The save has it among its apps from now on.
	waited := func(found keep.App) (was waitingApp, ok bool) {
		k := slices.IndexFunc(waiting, func(w waitingApp) bool { return w.asWaiting().Is(found) })
		if k < 0 {
			return was, false
		}
		was = waiting[k]
		waiting, back = slices.Delete(waiting, k, k+1), true
		return was, true
	}
	for _, d := range differences {
		app := l.apps[d.Found]
		if d.Saved >= 0 {
			was := save.Apps[d.Saved]
			fields := renewed(was, app)
			patch, err := jsontext.Marshal(fields)
			if err != nil {
				return changes, err
			}
			if fields["refs"] != nil {
				added = append(added, entryOf(app))
			}
			changes.Patch = append(changes.Patch, bundle.AppPatch{ID: was.ID, Patch: patch})
			waited(l.found[d.Found]) // an entry of the save is this package now
			continue
		}
		if was, ok := waited(l.found[d.Found]); ok {
			// An app that waited comes back as the save knew it, with what this computer says of it now.
			patch, err := jsontext.Marshal(renewed(was.entry, app))
			if err != nil {
				return changes, err
			}
			text, err := bundle.PatchApp(was.App, patch)
			if err != nil {
				return changes, err
			}
			if id := was.entry.ID; used[strings.ToLower(id)] {
				app.ID = deterministicCaptureID(id, cmp.Or(app.Driver, app.Source, app.Backend, "winget"), used)
				if text, err = withID(text, app.ID); err != nil {
					return changes, err
				}
			} else {
				app.ID, used[strings.ToLower(id)] = id, true
			}
			changes.Add = append(changes.Add, text)
			changes.Looks[app.ID] = reader.read(app)
			added = append(added, entryOf(app))
			continue
		}
		app.ID = deterministicCaptureID(app.ID, cmp.Or(app.Driver, app.Source, app.Backend, "winget"), used)
		text, err := jsontext.Marshal(app)
		if err != nil {
			return changes, err
		}
		changes.Add = append(changes.Add, text)
		changes.Looks[app.ID] = reader.read(app)
		added = append(added, entryOf(app))
	}
	if list := missingWithAdded(save, nil, added, nil); list != nil {
		if changes.Record["missingSettings"], err = jsontext.Marshal(list); err != nil {
			return changes, err
		}
	}
	if back {
		rest := unreadWaiting(save)
		for _, w := range waiting {
			rest = append(rest, w.WaitingApp)
		}
		text, err := jsontext.Marshal(rest)
		if err != nil {
			return changes, err
		}
		if len(rest) == 0 {
			text = json.RawMessage("null")
		}
		changes.Record["waitingApps"] = text
	}
	return changes, nil
}

// renewed gives the fields of an app of a save that another version, source or uninstall entry changes.
// The name comes along: it can hold the version, and it is what finds the app under its next key.
func renewed(was manifest.App, now capturedApp) map[string]any {
	set := func(text string) any {
		if text == "" {
			return nil // takes the field away
		}
		return text
	}
	fields := map[string]any{"seenSource": now.SeenSource}
	if now.SeenVersion != "" {
		fields["seenVersion"] = now.SeenVersion
	}
	if now.Name != "" {
		fields["displayName"] = now.Name
	}
	if entry := now.Fingerprint; entry != nil {
		fields["fingerprint"] = map[string]any{"key": entry.Key, "publisher": entry.Publisher, "version": set(entry.Version)}
	}
	// A setup installs the app from where it is now, except when the save has another place on purpose.
	before, here := installPlace(savedAppOf(was).capturedApp), installPlace(now)
	if here.ref != "" && here.key() != before.key() && (was.SeenSource != now.SeenSource || before.source == here.source) {
		goos := captureGOOSFn()
		fields["refs"], fields["driver"], fields["source"] = map[string]any{goos: now.Refs[goos]}, set(now.Driver), set(now.Source)
	}
	return fields
}

// write records app changes and what the person added to an app since, and clears the marks of the
// sources that answered now. It adds no mark: the save holds what an earlier capture read of a source that fails today. Without a change it returns the
// same save.
func (l *savesLook) write(folder, name string, save keptSave, differences []keep.Difference) (keptSave, error) {
	held := map[string]bool{}
	for _, app := range save.save.Apps {
		held[sourceOf(app.SeenSource, app.Driver)] = true
	}
	unread := l.states.stillUnread(save.save.UnreadSources, held)
	isCleared := len(unread) < len(save.save.UnreadSources)
	added, err := refreshedAdditions(save)
	if err != nil {
		return keptSave{}, err
	}
	if len(differences) == 0 && !isCleared && added == nil {
		return save, nil
	}
	changes, err := l.changes(save.save, differences)
	if err != nil {
		return keptSave{}, err
	}
	if isCleared {
		text, err := jsontext.Marshal(unread)
		if err != nil {
			return keptSave{}, err
		}
		changes.Record["unreadSources"] = text
	}
	if added != nil {
		if changes.Record == nil {
			changes.Record = map[string]json.RawMessage{}
		}
		changes.Record["additions"] = added
	}
	next := keptSave{path: filepath.Join(folder, name+manifest.BundleExt)}
	if err := bundle.ReplaceApps(save.path, next.path, changes); err != nil {
		return keptSave{}, err
	}
	next.save, err = manifest.LoadManifestOrBundle(next.path)
	return next, err
}

// seen gives the entries of the uninstall list that this reading with Winget saw and that save does not
// have, for the looks without it. Without the answer of each package manager, the ones of before stay.
func (l *savesLook) seen(before []saves.Entry, save keep.Content) []saves.Entry {
	if captureGOOSFn() != "windows" {
		return nil
	}
	if l.local || slices.Contains(slices.Collect(maps.Values(l.failed(save))), true) {
		return before
	}
	return slices.DeleteFunc(entriesBeside(l.reading.listed, save), func(entry saves.Entry) bool {
		// The next look has to name it again, because this one could not say what it is.
		return !slices.Contains(before, entry) && slices.ContainsFunc(l.found, func(app keep.App) bool { return app.Unsure && seenAs(app)(entry) })
	})
}

// entriesBeside gives the entries of the uninstall list that save does not have.
func entriesBeside(listed []arp.Entry, save keep.Content) []saves.Entry {
	saved := map[string]bool{}
	for _, app := range save.Apps {
		saved[strings.ToLower(app.Key+"\x00"+app.Publisher)] = true
	}
	entries := []saves.Entry{}
	for _, entry := range listed {
		key := strings.TrimSpace(entry.Key)
		if name := strings.ToLower(key + "\x00" + entry.Publisher); key != "" && !saved[name] {
			saved[name] = true
			entries = append(entries, saves.Entry{Key: entry.Key, Publisher: entry.Publisher})
		}
	}
	return entries
}

// undoneApps gives the apps whose change the person undid.
func undoneApps(blocks []saves.Block) (apps []keep.App) {
	for _, block := range blocks {
		apps = append(apps, block.App())
	}
	return apps
}

// holdsLock says that this process has the lock of the package managers. Without the file of the lock,
// nothing says that no other run writes the saves.
func holdsLock() bool {
	packageManagers.Lock()
	defer packageManagers.Unlock()
	return packageManagers.file != nil
}

// saveReason is the word for a save that could not be written after other work was done.
func saveReason(err error) string {
	switch {
	case errors.Is(err, saves.ErrNewer):
		return "saves_newer"
	case errors.Is(err, saves.ErrDamaged):
		return "saves_damaged"
	case errors.Is(err, errOtherComputer):
		return refreshUnknown
	}
	return "write_failed"
}
