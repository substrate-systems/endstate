// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
	"github.com/gofrs/flock"
)

// Package and setting generations share one ordered history. Serialize writers
// from the first inventory read through the final rollback marker.
func lockMachineState() (func(), *envelope.Error) {
	return lockStateDir(state.StateDir())
}

func lockStateDir(root string) (func(), *envelope.Error) {
	failed := envelope.NewError(envelope.ErrInternalError, "Cannot lock machine state. Check the state directory and any running apply or rollback.")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, failed
	}
	path, err := safepath.Resolve(root, "machine-state.lock")
	if err != nil {
		return nil, failed
	}
	lock := flock.New(path)
	if ok, err := lock.TryLock(); err != nil || !ok {
		return nil, failed
	}
	return func() { _ = lock.Close() }, nil
}

// Report captured keys to clients without exposing their values.
func withSettingIDs(apps []CaptureApp, settings []manifest.PortableSetting) []CaptureApp {
	if len(settings) == 0 {
		return apps
	}
	ids := make(map[string][]string)
	for _, s := range settings {
		ids[s.AppID] = append(ids[s.AppID], s.ID)
	}
	for i := range apps {
		apps[i].SettingIDs = ids[apps[i].ManifestID]
	}
	return apps
}

// installedCopies is what one Linux capture found out about how the apps are
// installed. A preference is captured only from the copy that is installed.
type installedCopies struct {
	flatpaks map[string]bool // refs of the installed Flatpak apps
	// listing is SourceSucceeded when the Flatpak apps are known, SourceFailed
	// when they could not be listed, and empty when the capture did not ask.
	listing  discovery.SourceState
	packages map[string][]string // distribution packages that this capture read
}

// keepsEarlier ends a warning about a preference whose value in the transfer
// comes from the capture that --update reads.
const keepsEarlier = " The transfer keeps the %s from the earlier capture."

func capturePortable(flags CaptureFlags, apps []capturedApp, out *captureManifestOutput, prior []manifest.PortableSetting, copies installedCopies) []CommandWarning {
	if flags.Sanitize || flags.Share || currentValidationMode != nil {
		return nil
	}
	root := resolveRepoRootFn()
	catalog := portable.Catalog(hostCatalog(nil, root))
	if flags.Portable && len(catalog) == 0 {
		return []CommandWarning{{Code: "settings_catalog_unavailable", Message: "The settings catalogue is unavailable. The transfer contains apps only."}}
	}
	home, _ := os.UserHomeDir()
	platform := captureGOOSFn()
	rows := buildModuleMatchApps(apps)
	if platform == modules.PlatformLinux {
		// A Flatpak row can name an app that another source installed.
		for i := range rows {
			if rows[i].Driver == "flatpak" && !copies.flatpaks[rows[i].Refs[platform]] {
				rows[i].Installed = false
			}
		}
	}
	values, issues := catalog.Capture(home, platform, rows, prior)
	out.Settings = values
	// kept words the sentence about earlier values, when the transfer holds one of
	// the module's that this capture did not read.
	kept := func(moduleID, noun string, unread func(id string) bool) string {
		if slices.ContainsFunc(values, func(s manifest.PortableSetting) bool { return s.ModuleID == moduleID && unread(s.ID) }) {
			return fmt.Sprintf(keepsEarlier, noun)
		}
		return ""
	}
	var warnings []CommandWarning
	for _, issue := range issues {
		var message string
		switch issue.Reason {
		case portable.ReasonMigrationPending:
			m := catalog[issue.ModuleID]
			message = olderFileMessage(m.DisplayName, "were not read", "capture") + kept(m.ID, "values", func(id string) bool {
				return m.PortableSettingsOlderFiles[m.PortableSettings[id].Targets[platform].File] != ""
			})
		default:
			message = "Could not read the declared preference " + issue.ID + "." +
				kept(issue.ModuleID, "value", func(id string) bool { return id == issue.ID })
		}
		warnings = append(warnings, CommandWarning{Code: issue.Reason, ModuleID: issue.ModuleID, Message: message})
	}
	if platform != modules.PlatformLinux {
		return warnings
	}
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		if message := copies.unread(catalog[id], apps, rows); message != "" {
			message += kept(id, "values", func(setting string) bool { return inFlatpak(catalog[id].PortableSettings[setting]) })
			warnings = append(warnings, CommandWarning{Code: "setting_owner_unavailable", ModuleID: id, Message: message})
		}
	}
	return warnings
}

// inFlatpak reports a preference that Linux keeps in a Flatpak's own directory.
func inFlatpak(def modules.PortableSettingDef) bool {
	return strings.HasPrefix(def.Targets[modules.PlatformLinux].File, ".var/app/")
}

// unread says why the module's Flatpak preferences were not read, or nothing
// when its Flatpak is installed or no copy of the app is there to speak of.
// rows are the module match views of apps.
func (copies installedCopies) unread(m *modules.Module, apps []capturedApp, rows []manifest.App) string {
	if copies.listing == "" || !slices.ContainsFunc(slices.Collect(maps.Values(m.PortableSettings)), inFlatpak) {
		return ""
	}
	names := m.SourceIdentities()
	for ref := range copies.flatpaks {
		if slices.Contains(names, modules.PackageIdentity(modules.PlatformLinux, "flatpak", ref)) {
			return ""
		}
	}
	listed := copies.listing == discovery.SourceSucceeded
	found := false
	for i, row := range rows {
		ref := modules.PackageIdentity(modules.PlatformLinux, row.Driver, row.Refs[modules.PlatformLinux])
		// Installed means that this capture saw the program, which a row of an
		// earlier capture does not.
		if apps[i].Installed && slices.Contains(names, ref) {
			found = true
		}
	}
	for manager, installed := range copies.packages {
		for _, name := range installed {
			found = found || slices.Contains(names, modules.InventoryIdentity(manager, name))
		}
	}
	switch {
	case !found:
		return ""
	case !listed:
		return "Flatpak apps could not be listed, so the preferences of " + m.DisplayName + " were not read. Check that \"flatpak list\" works, then capture again."
	}
	return m.DisplayName + " is not installed as a Flatpak, so its preferences were not read. Install the Flatpak of " + m.DisplayName + ", set it up there and capture again."
}

// olderFileMessage is the notice for an app that has not moved its older
// settings file into the one that Endstate reads and writes.
func olderFileMessage(name, done, again string) string {
	return name + " still keeps its settings in its older file, so its preferences " + done + ". Start the current version of " + name + " once, close it, then " + again + " again."
}

// Only the selected installation can own a catalogue file. A distribution
// equivalent can satisfy the app without reading its Flatpak preferences.
type settingPackages map[string]string

func (packages settingPackages) inspect(mf *manifest.Manifest, catalog portable.Catalog, filter string) []portable.Observation {
	if len(mf.Settings) == 0 || currentValidationMode != nil {
		return nil
	}
	platform := hostOSFn()
	var owners []manifest.App
	for _, app := range mf.Apps {
		actual, present := packages[app.ID]
		if !present {
			continue
		}
		if actual != "" {
			app.Driver = actual
		}
		owners = append(owners, app)
	}
	scope := parseConfigRestoreFilter(filter)
	var selected []manifest.PortableSetting
	for _, s := range mf.Settings {
		if configRestoreFilterIncludes(scope, s.ModuleID) {
			selected = append(selected, s)
		}
	}
	home, _ := os.UserHomeDir()
	return catalog.InspectAll(home, platform, owners, selected)
}

// settingRestoreDisabled is the reason for a setting the run left alone because
// restore was off.
const settingRestoreDisabled = "restore_disabled"

// settingAppRunning is the reason for a setting left alone because its app is
// running and would write its own values over it.
const settingAppRunning = string(configrestore.CodeAppRunning)

// settingProcesses lists the running processes. Tests replace it.
var settingProcesses configrestore.ProcessObserver = configrestore.ProcessObserverFunc(func(ctx context.Context) ([]string, error) {
	_, observer := newConfigRestorePlatformAdapters(currentValidationMode)
	return observer.RunningProcessBasenames(ctx)
})

// settingProcessUnknown is the reason for a preference that an undo left alone
// because it could not tell whether the app runs.
const settingProcessUnknown = string(configrestore.CodeProcessObservation)

// runningApps remembers, for one command, what the process list said about each
// module's app, so all its preferences get the same answer: empty when the app
// may be written to, settingAppRunning or settingProcessUnknown.
type runningApps map[string]string

func (running runningApps) state(catalog portable.Catalog, platform, moduleID string) string {
	state, known := running[moduleID]
	if m := catalog[moduleID]; !known && m != nil {
		err := configrestore.PreflightAppClosure(context.Background(), m.PortableSettingsRequireAppClosed, m.ProcessNames(platform), settingProcesses)
		var failure *configrestore.Error
		if errors.As(err, &failure) {
			state = string(failure.Code)
		}
		running[moduleID] = state
	}
	return state
}

// warnings says once per app in the given state what was left alone and what to
// do next. message takes the app's name.
func (running runningApps) warnings(catalog portable.Catalog, state, message string) []CommandWarning {
	var out []CommandWarning
	for _, id := range slices.Sorted(maps.Keys(running)) {
		if running[id] == state {
			out = append(out, CommandWarning{Code: state, ModuleID: id, Message: fmt.Sprintf(message, catalog[id].DisplayName)})
		}
	}
	return out
}

// olderFileWarnings says once per app that it has not moved its older settings
// file yet, so its preferences wait.
func olderFileWarnings(catalog portable.Catalog, results []portable.Result) []CommandWarning {
	var out []CommandWarning
	for _, r := range results {
		if r.Reason == portable.ReasonMigrationPending && !slices.ContainsFunc(out, func(w CommandWarning) bool { return w.ModuleID == r.ModuleID }) {
			out = append(out, CommandWarning{Code: r.Reason, ModuleID: r.ModuleID, Message: olderFileMessage(catalog[r.ModuleID].DisplayName, "are not written", "apply")})
		}
	}
	return out
}

func verifyPortable(v *VerifyResult, mf *manifest.Manifest, catalog portable.Catalog, filter string, noRestore bool, emitter *events.Emitter) {
	available := settingPackages{}
	for _, item := range v.Results {
		if item.Type == "app" && item.Status == "pass" {
			available[item.ID] = item.Driver
		}
	}
	for _, obs := range available.inspect(mf, catalog, filter) {
		r := obs.Result
		item := VerifyItem{Type: "setting", ID: r.ID, Name: r.ModuleID, Reason: r.Reason, Driver: "catalog"}
		eventStatus := "skipped"
		switch r.Status {
		case "present":
			item.Status, eventStatus = "pass", "present"
		case "skipped":
			item.Status = "skipped"
		default:
			item.Status, eventStatus = "fail", "failed"
			if r.Status == "drift" {
				item.Reason = driver.ReasonConfigDrift
				if noRestore {
					// Apply with restore off leaves a differing setting alone and
					// reports it restore_disabled; verify reports it the same way.
					item.Status, item.Reason, eventStatus = "skipped", settingRestoreDisabled, "skipped"
				}
			}
		}
		emitter.EmitItem(item.ID, item.Driver, eventStatus, item.Reason, item.Message, item.Name)
		v.Results = append(v.Results, item)
	}
}

// A generation points to the durable undo data. The package store never needs
// to interpret a setting or open a settings backup.
const settingsBackend = "settings"

func settingsBackup(run string, create bool) (string, error) {
	if !strings.HasPrefix(run, "apply-") || filepath.Base(run) != run {
		return "", fmt.Errorf("invalid apply identity")
	}
	root := state.StateDir()
	rel := "backups/" + run + "/settings.json"
	if create {
		if err := os.MkdirAll(root, 0700); err != nil {
			return "", err
		}
		if err := safepath.MkdirParent(root, rel, 0700); err != nil {
			return "", err
		}
	}
	return safepath.Resolve(root, rel)
}

func recordSettings(run string, changes []portable.Change) error {
	path, err := settingsBackup(run, true)
	if err != nil {
		return err
	}
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("settings backup exists or is inaccessible")
	}
	if err = safepath.AtomicWriteFile(path, data, 0600); err != nil {
		return err
	}
	return provision.Write(&provision.Generation{Backend: settingsBackend, RunID: run, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), SettingsSHA256: fmt.Sprintf("%x", sha256.Sum256(data))})
}

func applyPortable(flags ApplyFlags, run string, mf *manifest.Manifest, catalog portable.Catalog, result *ApplyResult) *envelope.Error {
	if len(mf.Settings) == 0 || currentValidationMode != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	available := settingPackages{}
	for _, a := range result.Actions {
		if a.Status == driver.StatusInstalled || a.Status == driver.StatusPresent || flags.DryRun && a.Status == "to_install" {
			available[a.ID] = a.Driver
		}
	}
	var changes []portable.Change
	var indices []int
	running := runningApps{}
	for _, obs := range available.inspect(mf, catalog, flags.RestoreFilter) {
		r, c := obs.Result, obs.Change
		if c != nil {
			switch {
			case !flags.EnableRestore:
				r.Status = "skipped"
				r.Reason = settingRestoreDisabled
			// An apply writes when the process list cannot be read. A verify
			// that follows reads what was written, and an app that runs can
			// write over it when it exits.
			case running.state(catalog, hostOSFn(), r.ModuleID) == settingAppRunning:
				r.Status, r.Reason = "skipped", settingAppRunning
			case flags.DryRun:
				r.Status = "planned"
			default:
				indices = append(indices, len(result.Settings))
				changes = append(changes, *c)
			}
		}
		result.Settings = append(result.Settings, r)
	}
	result.Warnings = append(result.Warnings, running.warnings(catalog, settingAppRunning, "%s is running. Its preferences are not written while it runs. Close it, then apply again.")...)
	if flags.EnableRestore {
		result.Warnings = append(result.Warnings, olderFileWarnings(catalog, result.Settings)...)
	}
	if len(changes) == 0 {
		return nil
	}
	if err := recordSettings(run, changes); err != nil {
		return envelope.NewError(envelope.ErrRestoreFailed, "Cannot record previous settings. No portable settings were written.")
	}
	for index, c := range changes {
		item := &result.Settings[indices[index]]
		if err := catalog.Execute(home, hostOSFn(), c, false, false); err != nil {
			item.Status = "failed"
			item.Reason = "setting_write_failed"
		} else {
			item.Status = "applied"
		}
	}
	return nil
}

func undoSettings(flags RollbackFlags, selected []*provision.Generation) (interface{}, *envelope.Error) {
	var header *provision.Generation
	packages := false
	for _, g := range selected {
		if g.Backend == settingsBackend {
			header = g
		} else if g.Native != "" || len(g.AddedRefs) > 0 || len(g.AddedPackages) > 0 {
			packages = true
		}
	}
	if header == nil {
		if len(selected) > 0 {
			flags.reverting = selected[0].RunID
			// A run selector opts into portable preferences only. Home Manager needs --to.
			if flags.RunID != "" {
				flags.EnableRestore = false
			}
		}
		return rollbackPackages(flags)
	}
	if !flags.EnableRestore {
		return nil, envelope.NewError(envelope.ErrConfirmationRequired, "This run includes preferences. Use --enable-restore to undo the run together.")
	}
	if !flags.DryRun && !flags.Confirm {
		return nil, envelope.NewError(envelope.ErrConfirmationRequired, "Use --confirm to undo this run.")
	}
	path, err := settingsBackup(header.RunID, false)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrRollbackFailed, "The settings backup is unavailable.")
	}
	data, _, err := safepath.ReadRegularFileBounded(path, 8<<20)
	var changes []portable.Change
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != header.SettingsSHA256 || json.Unmarshal(data, &changes) != nil || len(changes) == 0 {
		return nil, envelope.NewError(envelope.ErrRollbackFailed, "Cannot verify the settings backup.")
	}
	home, _ := os.UserHomeDir()
	loaded := hostCatalog(nil, resolveRepoRootFn())
	if len(loaded) == 0 {
		// Without the catalogue nothing can be checked; refusing keeps the run
		// open so the same undo works once the catalogue loads again. The module
		// loader returns an empty map, not an error, for a missing or unreadable
		// modules directory, and apply needed the module, so empty means unavailable.
		return nil, envelope.NewError(envelope.ErrRollbackFailed, "Cannot load the app catalogue to check this run's preferences. No changes were made; run endstate bootstrap, then undo again.")
	}
	catalog := portable.Catalog(loaded)
	res := &RollbackResult{Backend: settingsBackend, DryRun: flags.DryRun}
	flags.EnableRestore = false
	// A preference edited after apply, or whose catalogue target changed, keeps
	// that value and the run's installed apps; the other preferences revert and
	// the run still closes. Refusing the whole undo instead would leave the run
	// outstanding forever and block every later rollback --to behind it.
	revertible := make([]bool, len(changes))
	kept := false
	running := runningApps{}
	var results []portable.Result
	for i, c := range changes {
		s := c.Setting
		r := portable.Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Class: "exact", Status: "planned"}
		if state := running.state(catalog, hostOSFn(), s.ModuleID); state == settingAppRunning || state == settingProcessUnknown {
			r.Status, r.Reason = "skipped", state
		} else if err := catalog.Execute(home, hostOSFn(), c, true, true); portable.IsConflict(err) {
			r.Status, r.Reason = "kept", "setting_conflict"
			kept = true
		} else if err != nil {
			// A failed read is not an edit: closing the run here would make the
			// undo impossible once the read works again.
			return nil, envelope.NewError(envelope.ErrRollbackFailed, fmt.Sprintf("Cannot read the %s preference %s: %v. No changes were made; fix the cause, then undo again.", s.ModuleID, s.ID, err))
		} else {
			revertible[i] = true
		}
		results = append(results, r)
	}
	// A running app would write its own values over the previous ones. Its
	// preferences and the run's apps wait, and the run stays open. So does a run
	// whose app may be running.
	held := append(running.warnings(catalog, settingAppRunning, "%s is running. Its preferences are not undone while it runs. Close it, then undo again."),
		running.warnings(catalog, settingProcessUnknown, "Endstate cannot check whether %s is running, so its preferences were not undone. Close it, then undo again.")...)
	removePackages := packages && !kept && len(held) == 0
	if removePackages {
		preview := flags
		preview.DryRun = true
		raw, e := rollbackPackages(preview)
		if e != nil {
			return raw, e
		}
		res = raw.(*RollbackResult)
	}
	if packages && kept {
		res.Warnings = append(res.Warnings, CommandWarning{Code: "packages_kept", Message: "This run's apps stay installed with the kept preferences. Uninstall them yourself if you no longer need them."})
	}
	res.Settings = results
	res.Warnings = append(res.Warnings, held...)
	if flags.DryRun {
		return res, nil
	}
	res.DryRun = false
	for i := len(changes) - 1; i >= 0; i-- {
		if !revertible[i] {
			continue
		}
		if err := catalog.Execute(home, hostOSFn(), changes[i], true, false); err != nil {
			res.Settings[i].Status = "failed"
			res.Settings[i].Reason = "setting_conflict"
			res.Partial = true
			return res, envelope.NewError(envelope.ErrRollbackFailed, "Cannot restore a previous preference. Package removal did not start.")
		}
		res.Settings[i].Status = "reverted"
	}
	if removePackages {
		raw, e := rollbackPackages(flags)
		if actual, ok := raw.(*RollbackResult); ok {
			actual.Settings = res.Settings
			res = actual
		}
		if e != nil {
			res.Partial = true
			return res, e
		}
		if res.Partial {
			return res, envelope.NewError(envelope.ErrRollbackFailed, "Some packages could not be removed.")
		}
	}
	if len(held) > 0 {
		res.Partial = true
		return res, envelope.NewError(envelope.ErrRollbackFailed, held[0].Message)
	}
	g := &provision.Generation{Backend: settingsBackend, RunID: buildRunID("rollback"), Rollback: true, RevertsRunID: header.RunID, Timestamp: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := provision.Write(g); err != nil {
		res.Partial = true
		return res, envelope.NewError(envelope.ErrRollbackFailed, "Cannot record the completed rollback.")
	}
	res.NewGeneration = g.Number
	return res, nil
}
