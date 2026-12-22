// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
}

// owns reports whether app is the package of this module that reads target.
func owns(m *modules.Module, app manifest.App, platform string, target modules.SettingTarget) bool {
	// Only the Flatpak reads a file inside its own directory. The same app from
	// another package source keeps its settings elsewhere.
	if platform == modules.PlatformLinux && strings.HasPrefix(target.File, ".var/app/") && app.Driver != "flatpak" {
		return false
	}
	return packaged(m, app, platform)
}

// packaged reports whether app is a package that the module names.
func packaged(m *modules.Module, app manifest.App, platform string) bool {
	ref := modules.PackageIdentity(platform, app.Driver, app.Refs[platform])
	return ref != "" && slices.Contains(m.SourceIdentities(), ref)
}

func (catalog Catalog) Capture(home, platform string, apps []manifest.App, prior []manifest.PortableSetting) ([]manifest.PortableSetting, []Result) {
	observed := map[[2]string]bool{}
	var values []manifest.PortableSetting
	var issues []Result
	for _, m := range catalog {
		pending := "" // an app that has not moved its older settings file yet
		for id, def := range m.PortableSettings {
			target, ok := def.Targets[platform]
			if !ok {
				continue
			}
			// One local setting target can belong to several package sources.
			owner := slices.IndexFunc(apps, func(app manifest.App) bool { return app.Installed && owns(m, app, platform, target) })
			if owner < 0 {
				continue
			}
			app := apps[owner]
			if pendingMigration(home, m, target) {
				pending = app.ID
				continue
			}
			d, err := read(home, target, def)
			if err == nil && d.route != nil {
				d.value = nil
				if d.route.direct(target) {
					d.value = json.RawMessage("true")
				}
			}
			if err == nil && target.Format == "xdg-default" {
				d.value, err = explicitDefault(d, target)
			}
			if errors.Is(err, errNoSettings) {
				observed[[2]string{m.ID, id}] = true
				continue
			}
			if err != nil {
				issues = append(issues, Result{AppID: app.ID, ModuleID: m.ID, ID: id, Class: modules.ClassExact, Status: "failed", Reason: "setting_unreadable"})
				// The file was read, so an earlier value is no longer the person's.
				if errors.Is(err, errUnsupportedValue) {
					observed[[2]string{m.ID, id}] = true
				}
				continue
			}
			observed[[2]string{m.ID, id}] = true
			if d.value != nil {
				values = append(values, manifest.PortableSetting{AppID: app.ID, ModuleID: m.ID, ID: id, SourceOS: platform, Value: d.value})
			}
		}
		if pending != "" {
			issues = append(issues, Result{AppID: pending, ModuleID: m.ID, Class: modules.ClassExact, Status: "skipped", Reason: ReasonMigrationPending})
		}
	}
	// An earlier value stays only when nothing was read for its setting: the app
	// is not installed as a package that reads the file, the app has not moved
	// its older file, or the file could not be opened or parsed. A setting that
	// was read and is absent, or holds a value it cannot carry, retires the
	// earlier one, as does a catalogue that no longer places it on this system.
	for _, s := range prior {
		mod := catalog[s.ModuleID]
		if observed[[2]string{s.ModuleID, s.ID}] || s.SourceOS != platform || mod == nil || !mod.PortableSettings[s.ID].Accepts(s.Value) {
			continue
		}
		if _, placed := mod.PortableSettings[s.ID].Targets[platform]; !placed {
			issues = append(issues, Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Class: modules.ClassExact, Status: "failed", Reason: "setting_unreadable"})
			continue
		}
		values = append(values, s)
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
	return values, issues
}

// ReasonMigrationPending marks a settings file that the app has yet to fill from
// its older one.
const ReasonMigrationPending = "app_migration_pending"

// pendingMigration reports that the older file that the module names for target
// stands alone. The app would still move it over, and would not if the new file
// existed, so the person's settings in it would be out of sight.
func pendingMigration(home string, m *modules.Module, target modules.SettingTarget) bool {
	older := m.PortableSettingsOlderFiles[target.File]
	return older != "" && !present(home, target.File) && present(home, older)
}

// present reports that something is at name under home, or that it cannot be
// told.
func present(home, name string) bool {
	path, err := safepath.Resolve(home, name)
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
	var out []Observation
	owners := map[string]int{}
	for i, s := range settings {
		r, c := catalog.Inspect(home, platform, apps, s)
		out = append(out, Observation{r, c})
		if c == nil && r.Status != "present" {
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

func (catalog Catalog) Inspect(home, platform string, apps []manifest.App, s manifest.PortableSetting) (Result, *Change) {
	r := Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Class: modules.ClassUnsupported, Status: "skipped", Reason: "setting_unavailable"}
	m := catalog[s.ModuleID]
	if m == nil {
		return r, nil
	}
	def, ok := m.PortableSettings[s.ID]
	if !ok {
		return r, nil
	}
	target, ok := def.Targets[platform]
	if !ok {
		return r, nil
	}
	if _, known := def.Targets[s.SourceOS]; !known || !def.Accepts(s.Value) {
		r.Status = "failed"
		r.Reason = "invalid_setting"
		return r, nil
	}
	owner := slices.IndexFunc(apps, func(app manifest.App) bool {
		return !app.Substitute && app.ID == s.AppID && owns(m, app, platform, target)
	})
	if owner < 0 {
		r.Reason = "setting_owner_unavailable"
		return r, nil
	}
	r.Class = modules.ClassExact
	d, err := read(home, target, def)
	if err != nil {
		r.Status = "failed"
		r.Reason = "setting_unreadable"
		return r, nil
	}
	r.Reason = ""
	if d.data == nil && pendingMigration(home, m, target) {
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
		app := apps[owner]
		r.SourceID = modules.PackageIdentity(platform, app.Driver, app.Refs[platform])
		r.PlaybackDevices, err = playbackDevices(soundRoot)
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

// Execute resolves the destination again from local data. No manifest or backup
// ever supplies a path. A later change to this key stops undo before any write.
func (catalog Catalog) Execute(home, platform string, c Change, undo, preview bool) error {
	s := c.Setting
	m := catalog[s.ModuleID]
	if m == nil {
		return errConflict
	}
	def := m.PortableSettings[s.ID]
	// The record holds the previous value as the file spelled it.
	previous := c.Previous
	if def.Type == "integer" {
		previous = wholeNumber(previous)
	}
	target, ok := def.Targets[platform]
	if !ok || target.Format == "url-choice" || bindingFor(home, target) != c.Binding || !def.Accepts(s.Value) || previous != nil && target.Format != "xdg-default" && target.Format != "alsa-device" && !def.Accepts(previous) {
		return errConflict
	}
	from, to := previous, s.Value
	if target.Format == "alsa-device" {
		// A disconnected device can still be undone without opening the hardware.
		if !undo {
			devices, err := playbackDevices(soundRoot)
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
	d, err := read(home, target, def)
	if err != nil {
		return err
	}
	done := bytes.Equal(d.value, to)
	if !done && !bytes.Equal(d.value, from) {
		return errConflict
	}
	// A key that is already gone can leave behind the section that apply added.
	leftover := undo && d.data != nil && (c.Created || c.SectionAdded) && (d.route != nil || d.ini != nil && to == nil)
	if done && !leftover || preview {
		return nil
	}
	if !undo && d.data == nil && pendingMigration(home, m, target) {
		return errConflict
	}
	text, undoing := to, (*Change)(nil)
	if undo {
		text, undoing = c.Previous, &c
	}
	if err = d.update(home, target, text, undoing); err != nil {
		return err
	}
	after, err := read(home, target, def)
	if err == nil && !undo && target.Format == "xdg-default" {
		_, err = explicitDefault(after, target)
	}
	if err != nil || !bytes.Equal(after.value, to) {
		return fmt.Errorf("setting verification failed")
	}
	return nil
}
