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
	"github.com/Artexis10/endstate/go-engine/internal/keep"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

// savesLook is one reading of the installed apps, for the kept saves.
type savesLook struct {
	reading *installedReading
	states  captureSources
	apps    []capturedApp // without what has no row in scan
	found   []keep.App    // the same apps, as the rules take them
	sources []ScanSource
	local   bool // nobody asked Winget
}

func lookForSaves() (*savesLook, *envelope.Error) {
	capture := CaptureFlags{looking: true}
	reading, err := readInstalledApps(&capture, events.NewEmitter("", false))
	if err != nil {
		return nil, err
	}
	return newSavesLook(reading, capture, false), nil
}

func newSavesLook(reading *installedReading, capture CaptureFlags, local bool) *savesLook {
	look := &savesLook{reading: reading, states: capture.sources, sources: scanSources(reading, capture), local: local}
	apps := reading.apps
	if _, asked := capture.sources["uninstall_list"]; local || !asked && captureGOOSFn() == "windows" {
		// Without the answer of Winget, capture leaves out the entries that no package has. They prove that
		// an app is there, and that something new came.
		apps = append(slices.Clone(apps), reading.appsOfNoPackage()...)
	}
	for _, app := range apps {
		if !neverListed(app) {
			look.apps, look.found = append(look.apps, app), append(look.found, keepApp(entryOf(app)))
		}
	}
	return look
}

// entryOf is app as a save would have it.
func entryOf(app capturedApp) manifest.App {
	return manifest.App{
		ID: app.ID, Refs: app.Refs, Driver: app.Driver, Source: app.Source, Version: app.Version, DisplayName: app.Name,
		Fingerprint: app.Fingerprint, SeenVersion: app.SeenVersion, SeenSource: app.SeenSource, Equivalents: app.Equivalents, Manual: app.Manual,
	}
}

// failed gives the sources of which this reading may be missing an app. One that is not on this
// computer counts only when a save has an app of it.
func (l *savesLook) failed(contents ...keep.Content) map[string]bool {
	failed := map[string]bool{}
	for source, state := range l.states {
		failed[source] = state == discovery.SourceFailed
	}
	if captureGOOSFn() == "windows" {
		failed["uninstall_list"] = l.states["uninstall_list"] != discovery.SourceSucceeded
	}
	for _, content := range contents {
		for _, app := range slices.Concat(content.Apps, content.LeftOut) {
			if app.Source != "other" { // no source that can answer
				failed[app.Source] = l.states[app.Source] != discovery.SourceSucceeded
			}
		}
	}
	return failed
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

// changes gives what writes the entries of differences into save.
func (l *savesLook) changes(save *manifest.Manifest, differences []keep.Difference) (changes bundle.AppChanges, err error) {
	used := map[string]bool{}
	for _, app := range save.Apps {
		used[strings.ToLower(app.ID)] = true
	}
	for _, d := range differences {
		app := l.apps[d.Found]
		if d.Saved >= 0 {
			was := save.Apps[d.Saved]
			patch, err := json.Marshal(renewed(was, app))
			if err != nil {
				return changes, err
			}
			changes.Patch = append(changes.Patch, bundle.AppPatch{ID: was.ID, Patch: patch})
			continue
		}
		app.ID = deterministicCaptureID(app.ID, cmp.Or(app.Driver, app.Source, app.Backend, "winget"), used)
		text, err := json.Marshal(app)
		if err != nil {
			return changes, err
		}
		changes.Add = append(changes.Add, text)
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

// write puts a save with the entries of differences into folder and reads it back. Without any, it is
// the save itself.
func (l *savesLook) write(folder, name string, save keptSave, differences []keep.Difference) (keptSave, error) {
	if len(differences) == 0 {
		return save, nil
	}
	changes, err := l.changes(save.save, differences)
	if err != nil {
		return keptSave{}, err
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
	return entriesBeside(l.reading.listed, save)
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
