// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

type Catalog map[string]*modules.Module

// Result omits source bytes and paths. A missing target is different from drift.
type Result struct {
	AppID           string   `json:"appId"`
	ModuleID        string   `json:"moduleId"`
	ID              string   `json:"id"`
	Class           string   `json:"class"`
	Status          string   `json:"status"`
	SourceID        string   `json:"sourceId,omitempty"`
	PlaybackDevices []string `json:"playbackDevices,omitempty"`
	Reason          string   `json:"reason,omitempty"`
	// Selected is set when a command also lists what its options leave out.
	Selected *bool `json:"selected,omitempty"`
	// Refused: the settings file as a whole is not understood or cannot be opened.
	// Without it, setting_unreadable is about this value or a file that was replaced.
	Refused bool `json:"-"`
}

// Change is one write as its undo record keeps it.
type Change struct {
	Setting  manifest.PortableSetting `json:"setting"`
	Previous json.RawMessage          `json:"previous,omitempty"`
	Created  bool                     `json:"created,omitempty"` // apply created the file
	// SectionAdded: apply added the header of the key's INI section.
	// OpenEnd: the file had no final line break before that.
	SectionAdded   bool   `json:"sectionAdded,omitempty"`
	OpenEnd        bool   `json:"openEnd,omitempty"`
	PlaybackDevice string `json:"playbackDevice,omitempty"`
	Binding        string `json:"binding"`
	// Place is Binding with the person's configuration directory by name instead
	// of by path. It tells an undo that sees another XDG_CONFIG_HOME from one whose
	// catalogue names another target. Only a target in that directory has it, and
	// no record of v2.36.0 or earlier.
	Place string `json:"place,omitempty"`
}

// Why Capture did not read a preference.
const (
	// The app has to make its settings file first: from the older file that the
	// module names, or because Endstate does not make this one.
	ReasonMigrationPending = "app_migration_pending"
	ReasonUnreadable       = "setting_unreadable"
	// The installed version of the app keeps its settings in another file.
	ReasonVersion = "app_version_unsupported"
	// The app has not made its settings file yet.
	ReasonNoFile = "settings_file_missing"
	// The preference was read and holds a value that Endstate does not carry.
	ReasonNotCarried = "setting_value_not_carried"
	// The installed copy is CopyOther or CopyUnknown, or there is none.
	ReasonOtherCopy   = "copy_other"
	ReasonCopyUnknown = "copy_unknown"
	ReasonNoCopy      = "copy_missing"
	// The preference was read from the Flatpak, and another copy has its own file.
	ReasonTwoCopies = "two_copies"
	// The system lists an app under this one's name, but no package of it, and no app of
	// the save stands for it.
	ReasonNoIdentity = "app_identity_unavailable"
	// The catalogue has no place on this system for an earlier value.
	ReasonUnavailable = "setting_unavailable"
)

// Unread names the preferences of one module that a capture did not read for one
// reason, or with ReasonTwoCopies had to choose. Kept lists those whose value
// comes from the earlier capture.
type Unread struct {
	ModuleID string
	Reason   string
	Copy     manifest.InstalledCopy // the copy that the reason is about
	Driver   string                 // what installs that copy, unless Copy names a package
	Listed   string                 // the app's name in the system's own list
	IDs      []string
	Kept     []string
	// Used and Beside are the copy whose settings were read and the one whose settings were not, with
	// ReasonTwoCopies. Alone is set when Beside has no settings file.
	Used, Beside manifest.App
	Alone        bool
}

// Capture reads each preference from the copy of its app that is installed. An
// earlier value stays when nothing was read for its preference, also because the
// app has no settings file. A file that does not set it, or sets a value that
// Endstate cannot carry, retires the earlier value, as does a catalogue that no
// longer places it on this system. A preference that needs another one goes only with it.
func (catalog Catalog) Capture(home, platform string, apps []manifest.App, prior []manifest.PortableSetting) ([]manifest.PortableSetting, []Unread) {
	return catalog.CaptureOf(home, platform, func(m *modules.Module) []manifest.App {
		if platform != modules.PlatformWindows {
			return apps
		}
		return m.CopiesAmong(slices.DeleteFunc(slices.Clone(apps), func(app manifest.App) bool { return !app.Installed }))
	}, prior)
}

// CaptureOf is Capture for a caller that knows the copies of each module's app.
func (catalog Catalog) CaptureOf(home, platform string, copies func(*modules.Module) []manifest.App, prior []manifest.PortableSetting) ([]manifest.PortableSetting, []Unread) {
	type key struct{ module, id string }
	var values []manifest.PortableSetting
	reasons := map[key]string{} // empty: read
	unread := map[key]*Unread{} // by module and reason
	add := func(module, reason, id string) *Unread {
		k := key{module, reason}
		if unread[k] == nil {
			unread[k] = &Unread{ModuleID: module, Reason: reason}
		}
		unread[k].IDs = append(unread[k].IDs, id)
		return unread[k]
	}
	for _, m := range catalog {
		var apps []manifest.App
		if len(m.PortableSettings) > 0 {
			apps = copies(m)
		}
		var use CopyInUse
		if platform == modules.PlatformLinux && len(apps) > 1 {
			if chosen, ok := ChooseCopy(home, m, apps); ok && chosen.Files > 0 {
				apps, use = []manifest.App{chosen.App}, chosen
			}
		}
		for id, def := range m.PortableSettings {
			target, ok := def.Targets[platform]
			if !ok {
				continue
			}
			value, app, reason := capturePreference(home, platform, m, apps, def, target)
			reasons[key{m.ID, id}] = reason
			if use.Beside != nil {
				note := add(m.ID, ReasonTwoCopies, id)
				note.Copy, note.Used, note.Beside, note.Alone = use.Beside.Copy, use.App, *use.Beside, use.Alone
			}
			if reason != "" {
				note := add(m.ID, reason, id)
				note.Copy, note.Driver = app.Copy, app.Driver
				note.Copy.Version = versionOf(app)
				note.Listed = app.DisplayName
			} else if value != nil {
				values = append(values, manifest.PortableSetting{AppID: app.ID, ModuleID: m.ID, ID: id, SourceOS: platform, Value: value})
			}
		}
	}
	values = catalog.withOthers(values, func(module, id, other string) {
		if reason := reasons[key{module, other}]; reason != "" {
			reasons[key{module, id}] = reason
			add(module, reason, id)
		}
	})
	for _, s := range catalog.withOthers(prior, nil) {
		reason, placed := reasons[key{s.ModuleID, s.ID}]
		switch {
		case placed && (reason == "" || reason == ReasonNotCarried):
		case !placed || s.SourceOS != platform || !catalog[s.ModuleID].PortableSettings[s.ID].Accepts(s.Value):
			add(s.ModuleID, ReasonUnavailable, s.ID)
		default:
			values = append(values, s)
			note := unread[key{s.ModuleID, reason}]
			note.Kept = append(note.Kept, s.ID)
		}
	}
	sort.Slice(values, func(i, j int) bool {
		a, b := values[i], values[j]
		if a.AppID != b.AppID {
			return a.AppID < b.AppID
		}
		if a.ModuleID != b.ModuleID {
			return a.ModuleID < b.ModuleID
		}
		return a.ID < b.ID
	})
	var notes []Unread
	for _, note := range unread {
		// An app that is not there, or was never set up, needs no word unless the
		// transfer speaks of it.
		if (note.Reason == ReasonNoCopy || note.Reason == ReasonNoFile) && len(note.Kept) == 0 {
			continue
		}
		slices.Sort(note.IDs)
		slices.Sort(note.Kept)
		notes = append(notes, *note)
	}
	slices.SortFunc(notes, func(a, b Unread) int {
		return cmp.Or(strings.Compare(a.ModuleID, b.ModuleID), strings.Compare(a.Reason, b.Reason))
	})
	return values, notes
}

// withOthers gives the preferences whose module names no other one that they need, or that have it in settings.
// alone hears of each one that is left out.
func (catalog Catalog) withOthers(settings []manifest.PortableSetting, alone func(module, id, other string)) []manifest.PortableSetting {
	return slices.DeleteFunc(slices.Clone(settings), func(s manifest.PortableSetting) bool {
		m := catalog[s.ModuleID]
		if m == nil || m.PortableSettings[s.ID].With == "" {
			return false
		}
		other := m.PortableSettings[s.ID].With
		if slices.ContainsFunc(settings, func(o manifest.PortableSetting) bool { return o.ModuleID == s.ModuleID && o.ID == other }) {
			return false
		}
		if alone != nil {
			alone(s.ModuleID, s.ID, other)
		}
		return true
	})
}

// capturePreference reads one preference and names the app that it belongs to,
// or says why it was not read. A preference that the file does not set has
// neither a value nor a reason. An app without an ID has no row in the save, so
// nothing is read for it. Several copies of the app can be installed: the one
// that says most counts, and the Flatpak before another one that says as much,
// here as on apply.
func capturePreference(home, platform string, m *modules.Module, apps []manifest.App, def modules.PortableSettingDef, target modules.SettingTarget) (value json.RawMessage, from manifest.App, reason string) {
	reason, most := ReasonNoCopy, 0
	for _, app := range apps {
		if !app.Installed {
			continue
		}
		if !Packaged(m, app, platform) || app.ID == "" {
			if most > 0 || !ListedAs(m, app, platform) && !(platform == modules.PlatformWindows && m.Fits(app)) {
				continue
			}
			from, reason, most = app, ReasonNoIdentity, 1
			switch p, ok := place(m, app, platform, target); {
			case ok && app.ID != "":
				value, reason = p.capture(home, versionOf(app), def)
			case ok && target.Format == "url-choice":
				// No app of the save can own the choice. One that names another app is none of this one.
				if chosen, why := p.capture(home, "", def); chosen == nil && why == "" {
					reason = ReasonNoCopy
				}
			}
			continue
		}
		var read json.RawMessage
		why, says := ReasonOtherCopy, 1
		if app.Copy.Package == CopyUnknown {
			why = ReasonCopyUnknown
		}
		if p, ok := place(m, app, platform, target); ok {
			read, why = p.capture(home, versionOf(app), def)
			switch why {
			case ReasonNoFile:
				says = 2
			case ReasonVersion, ReasonMigrationPending:
				says = 3
			default:
				says = 4 // its settings file is there
			}
		}
		if says > most || says == most && isFlatpak(app) && !isFlatpak(from) {
			value, from, reason, most = read, app, why, says
		}
	}
	return value, from, reason
}

// capture reads one preference from p's file.
func (p placement) capture(home, version string, def modules.PortableSettingDef) (value json.RawMessage, reason string) {
	if !p.readBy(version) {
		return nil, ReasonVersion
	}
	if waits, err := p.waits(home); err != nil {
		return nil, ReasonUnreadable
	} else if waits {
		return nil, ReasonMigrationPending
	}
	if p.target.File != "" && !present(home, p.target.File) {
		return nil, ReasonNoFile
	}
	d, err := p.read(home, def)
	if err == nil && d.route != nil {
		d.value = nil
		if d.route.direct(p.target) {
			d.value = json.RawMessage("true")
		}
	}
	if err == nil && p.target.Format == "xdg-default" {
		d.value, err = explicitDefault(d, p.target)
	}
	switch {
	case errors.Is(err, errNoSettings):
		return nil, ""
	case errors.Is(err, errUnsupportedValue):
		return nil, ReasonNotCarried
	case err != nil:
		return nil, ReasonUnreadable
	}
	return d.value, ""
}

// present reports that something is at a target's file, or that it cannot be
// told.
func present(home, file string) bool {
	base, name, err := locate(home, file)
	var path string
	if err == nil {
		path, err = safepath.Resolve(base, name)
	}
	if err == nil {
		_, err = os.Lstat(path)
	}
	return !errors.Is(err, os.ErrNotExist)
}

// newChange records one write with what undo needs to take it back.
func newChange(home string, target modules.SettingTarget, s manifest.PortableSetting, d *document) *Change {
	c := &Change{Setting: s, Previous: d.previous(), Created: d.data == nil, Binding: bindingFor(home, target)}
	entry := d.ini
	if d.route != nil {
		if route, err := configdoc.ReadINIEntry(d.data, target.Section, target.Key); err == nil {
			entry = &route
		}
	}
	if entry != nil && entry.SectionAbsent() {
		text := bytes.TrimPrefix(d.data, byteOrderMark)
		c.SectionAdded = true
		c.OpenEnd = len(text) > 0 && text[len(text)-1] != '\n'
	}
	if inXDG(target.File) {
		c.Place = binding(target)
	}
	return c
}

func binding(t modules.SettingTarget) string {
	data, _ := json.Marshal(t)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

type Observation struct {
	Result
	Change *Change
}

// Two selected browsers cannot both own the same URL scheme. Determine all
// claims before writing so input order never decides which app takes over.
func (catalog Catalog) InspectAll(home, platform string, apps []manifest.App, settings []manifest.PortableSetting) []Observation {
	return catalog.withOneHandler(platform, settings, func(s manifest.PortableSetting) (Result, *Change) {
		return catalog.Inspect(home, platform, apps, s)
	})
}

// InspectNew answers as InspectAll does on another computer, where apps were just
// installed and no preference was set yet. It reads nothing of this computer, so
// drift comes without a Change, and a chosen playback device counts as there.
func (catalog Catalog) InspectNew(platform string, apps []manifest.App, settings []manifest.PortableSetting) []Observation {
	return catalog.withOneHandler(platform, settings, func(s manifest.PortableSetting) (Result, *Change) {
		r, _, at, app := catalog.owned(platform, apps, s)
		if r.Reason != "" {
			return r, nil
		}
		if at.needsStart() {
			r.Reason = ReasonMigrationPending
			return r, nil
		}
		switch at.target.Format {
		case "url-choice":
			r.Reason = "choose_in_system_settings"
			return r, nil
		case "alsa-device":
			r.SourceID = modules.PackageIdentity(platform, app.Driver, app.Refs[platform])
			if app.PlaybackDevice == "" {
				r.Reason = "choose_playback_device"
				return r, nil
			}
		}
		r.Status = "drift"
		return r, nil
	})
}

func (catalog Catalog) withOneHandler(platform string, settings []manifest.PortableSetting, inspect func(manifest.PortableSetting) (Result, *Change)) []Observation {
	var out []Observation
	owners := map[string]int{}
	for i, s := range settings {
		r, c := inspect(s)
		out = append(out, Observation{r, c})
		if r.Status != "drift" && r.Status != "present" {
			continue
		}
		t := catalog[s.ModuleID].PortableSettings[s.ID].Targets[platform]
		if t.Format != "xdg-default" {
			continue
		}
		if first, used := owners[t.Key]; used {
			for _, j := range []int{first, i} {
				out[j].Status = "failed"
				out[j].Reason = "conflicting_handlers"
				out[j].Change = nil
			}
		} else {
			owners[t.Key] = i
		}
	}
	return out
}

// owned finds the app of apps that s belongs to and the place of s in it, from the
// catalogue alone. A result with a reason is the answer.
func (catalog Catalog) owned(platform string, apps []manifest.App, s manifest.PortableSetting) (r Result, def modules.PortableSettingDef, at placement, app manifest.App) {
	r = Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Class: modules.ClassUnsupported, Status: "skipped", Reason: "setting_unavailable"}
	m := catalog[s.ModuleID]
	if m == nil {
		return
	}
	def, ok := m.PortableSettings[s.ID]
	if !ok {
		return
	}
	target, ok := def.Targets[platform]
	if !ok {
		return
	}
	if _, known := def.Targets[s.SourceOS]; !known || !def.Accepts(s.Value) {
		r.Status = "failed"
		r.Reason = "invalid_setting"
		return
	}
	owner := slices.IndexFunc(apps, func(app manifest.App) bool {
		if app.Substitute || app.ID != s.AppID {
			return false
		}
		var ok bool
		at, ok = place(m, app, platform, target)
		return ok
	})
	if owner < 0 {
		r.Reason = "setting_owner_unavailable"
		return
	}
	app = apps[owner]
	r.Class = modules.ClassExact
	r.Reason = ""
	if !at.readBy(versionOf(app)) {
		r.Reason = ReasonVersion
	}
	return
}

func (catalog Catalog) Inspect(home, platform string, apps []manifest.App, s manifest.PortableSetting) (Result, *Change) {
	r, def, at, app := catalog.owned(platform, apps, s)
	if r.Reason != "" {
		return r, nil
	}
	target := at.target
	waits := false
	d, err := at.read(home, def)
	if err == nil && d.data == nil {
		if waits = at.needsStart(); !waits {
			waits, err = at.waits(home)
		}
	}
	if err != nil {
		r.Status = "failed"
		r.Reason = ReasonUnreadable
		r.Refused = !IsConflict(err)
		return r, nil
	}
	if waits {
		r.Reason = ReasonMigrationPending
		return r, nil
	}
	if target.Format == "url-choice" && !bytes.Equal(d.value, s.Value) {
		r.Reason = "choose_in_system_settings"
		return r, nil
	}
	if target.Format == "xdg-default" {
		if !installedDesktop(home, target.Handler) {
			r.Reason = "handler_unavailable"
			return r, nil
		}
		explicit, err := explicitDefault(d, target)
		if err != nil {
			r.Status = "failed"
			r.Reason = "handler_overridden"
			return r, nil
		}
		if explicit != nil {
			r.Status = "present"
			return r, nil
		}
	}
	if d.route != nil {
		r.SourceID = modules.PackageIdentity(platform, app.Driver, app.Refs[platform])
		r.PlaybackDevices, err = playbackDevices(SoundRoot)
		switch {
		case err != nil:
			r.Status, r.Reason = "failed", "playback_discovery_failed"
		case len(r.PlaybackDevices) == 0:
			r.Reason = "playback_unavailable"
		case app.PlaybackDevice == "":
			r.Reason = "choose_playback_device"
		case !slices.Contains(r.PlaybackDevices, app.PlaybackDevice):
			r.Reason = "playback_unavailable"
		case bytes.Equal(d.value, selectedRoute(target, app.PlaybackDevice)):
			r.Status = "present"
		default:
			r.Status = "drift"
			c := newChange(home, target, s, d)
			c.PlaybackDevice = app.PlaybackDevice
			return r, c
		}
		return r, nil
	}
	if bytes.Equal(d.value, s.Value) {
		r.Status = "present"
		return r, nil
	}
	r.Status = "drift"
	return r, newChange(home, target, s, d)
}

// Why an undo does not find the place of a change. ErrElsewhere: the person's
// configuration directory was another one, so the undo can succeed with the
// XDG_CONFIG_HOME of the run. ErrRetired: this catalogue does not write the
// preference there, so no undo with it can. A record without a Place gives
// ErrRetired for both, because the released versions closed such a run.
var (
	ErrElsewhere = errors.New("the change was made in another configuration directory")
	ErrRetired   = errors.New("the catalogue no longer names the place of the change")
)

// placeOf finds the place of a change again from local data. No manifest or backup
// ever supplies a path.
func (catalog Catalog) placeOf(home, platform string, c Change) (placement, error) {
	m := catalog[c.Setting.ModuleID]
	if m == nil {
		return placement{}, ErrRetired
	}
	target, ok := m.PortableSettings[c.Setting.ID].Targets[platform]
	if !ok {
		return placement{}, ErrRetired
	}
	// The record says which of the app's files the change was made to.
	options := placements(m, platform, target)
	i := slices.IndexFunc(options, func(p placement) bool { return bindingFor(home, p.target) == c.Binding })
	if i < 0 && slices.ContainsFunc(options, func(p placement) bool { return binding(p.target) == c.Place }) {
		return placement{}, ErrElsewhere
	}
	if i < 0 {
		return placement{}, ErrRetired
	}
	return options[i], nil
}

// Destination is all that a change writes, or that its undo writes or removes: one
// file, or one registry value.
type Destination struct{ File, RegistryKey, RegistryValue string }

// Destination gives what Execute changes for c. On an error, Execute writes nothing.
func (catalog Catalog) Destination(home, platform string, c Change) (Destination, error) {
	at, err := catalog.placeOf(home, platform, c)
	if err != nil {
		return Destination{}, err
	}
	if at.target.RegistryKey != "" {
		return Destination{RegistryKey: at.target.RegistryKey, RegistryValue: at.target.Key}, nil
	}
	base, name, err := locate(home, at.target.File)
	return Destination{File: filepath.Join(base, filepath.FromSlash(name))}, err
}

// Execute writes a change, or undoes it. A later change to this key stops undo
// before any write.
func (catalog Catalog) Execute(home, platform string, c Change, undo, preview bool) error {
	at, err := catalog.placeOf(home, platform, c)
	if err != nil {
		return err
	}
	s := c.Setting
	def := catalog[s.ModuleID].PortableSettings[s.ID]
	// The record holds the previous value as the file spelled it.
	previous := c.Previous
	if def.Type == "integer" {
		previous = wholeNumber(previous)
	}
	target := at.target
	if target.Format == "url-choice" || !def.Accepts(s.Value) || previous != nil && target.Format != "xdg-default" && target.Format != "alsa-device" && !def.Accepts(previous) {
		return errConflict
	}
	from, to := previous, s.Value
	if target.Format == "alsa-device" {
		// A disconnected device can still be undone without opening the hardware.
		if !undo {
			devices, err := playbackDevices(SoundRoot)
			if err != nil || !slices.Contains(devices, c.PlaybackDevice) {
				return errConflict
			}
		}
		to = selectedRoute(target, c.PlaybackDevice)
	}
	if target.Format == "xdg-default" {
		if !undo && !installedDesktop(home, target.Handler) {
			return errConflict
		}
		to, _ = json.Marshal(target.Handler + ";")
	}
	if undo {
		from, to = to, from
	}
	d, err := at.read(home, def)
	if err != nil {
		return err
	}
	done := bytes.Equal(d.value, to)
	if !done && !bytes.Equal(d.value, from) {
		return errConflict
	}
	// A key that is already gone can leave behind the section or the file that
	// apply added.
	leftover := undo && d.data != nil && (c.Created || c.SectionAdded) && (d.route != nil || (d.ini != nil || d.xcu != nil) && to == nil)
	if done && !leftover || preview {
		return nil
	}
	if !undo && d.data == nil {
		// The app's own file was there at the check.
		if target.AppMakesFile() && !c.Created {
			return errConflict
		}
		if waits, err := at.waits(home); err != nil || waits {
			return errConflict
		}
	}
	text, undoing := to, (*Change)(nil)
	if undo {
		text, undoing = c.Previous, &c
	}
	if err = d.update(home, target, text, undoing); err != nil {
		return err
	}
	after, err := at.read(home, def)
	if err == nil && !undo && target.Format == "xdg-default" {
		_, err = explicitDefault(after, target)
	}
	if err != nil || !bytes.Equal(after.value, to) {
		return fmt.Errorf("setting verification failed")
	}
	return nil
}
