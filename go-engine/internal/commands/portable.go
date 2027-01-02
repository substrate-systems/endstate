// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/state"
	"github.com/gofrs/flock"
)

// Package and setting generations share one ordered history. Serialize writers
// from the first inventory read through the final rollback marker.
func lockMachineState() (func(), *envelope.Error) {
	unlock, busy := lockStateDir(state.StateDir())
	if busy == nil {
		provision.RemoveUnfinished()
	}
	return unlock, busy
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
	if ok, err := lock.TryLock(); err != nil {
		return nil, failed
	} else if !ok {
		return nil, envelope.NewError(envelope.ErrInternalError, "Another command of Endstate is at work and holds the lock of the machine state. Nothing was changed. Run this command again when the other one has ended.")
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

// installedCopies is what one capture found out about the copies of apps beside
// the packages that it captured. A preference is captured only from the copy of
// its app that is installed.
type installedCopies struct {
	// listed are the entries of the installed-software list of Windows that this capture
	// has no row for: those without a maker, or all of them when it could not tell which
	// belong to a package.
	listed   []arp.Entry
	flatpaks map[string]string // versions of the installed Flatpak apps, by ref
	// listing is SourceSucceeded when the Flatpak apps are known, SourceFailed
	// when they could not be listed, and empty when the capture did not ask.
	listing discovery.SourceState
}

// rows are the module match views of apps, each with the copy that its settings
// belong to. A capture labels a distribution package by the package catalogue's
// Flatpak, so the label does not say which copy is installed. An app that only
// the distribution's own list names gets the ID under which that list places it
// on another system; inventory holds the packages that the manifest carries.
// With selected the person chose apps, and no other app gets a row. hidden is
// the failure that hides whether a Flatpak in rows has a second copy.
func (copies installedCopies) rows(catalog portable.Catalog, apps []capturedApp, inventory map[string][]string, selected bool) (rows []manifest.App, hidden error) {
	return copies.rowsOf(catalog, buildModuleMatchApps(apps), inventory, selected, func(m *modules.Module) bool { return len(m.PortableSettings) > 0 })
}

// rowsOf is rows for apps that have their module match view, and for the modules that wanted names.
func (copies installedCopies) rowsOf(catalog map[string]*modules.Module, apps []manifest.App, inventory map[string][]string, selected bool, wanted func(*modules.Module) bool) (rows []manifest.App, hidden error) {
	const linux = modules.PlatformLinux
	rows = slices.Clone(apps)
	var known []manifest.App // by module: what installs its app on Linux
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		if p := catalog[id].PlatformFor(linux); wanted(catalog[id]) && p != nil && p.Install != nil {
			known = append(known, manifest.App{ID: id, DisplayName: catalog[id].DisplayName, Driver: p.Install.Driver, Refs: map[string]string{linux: p.Install.Ref}, Equivalents: p.Equivalents})
		}
	}
	nameNativePackages(known)
	// A system without a supported package manager has no package to name.
	packages, manager, err := distributionCopies(known)
	unanswered := err != nil && !errors.Is(err, distro.ErrUnavailable)
	for _, app := range known {
		names := catalog[app.ID].SourceIdentities()
		app.Copy = packages[app.ID]
		packaged := app.Copy.Package != ""
		if !packaged && unanswered {
			app.Copy = manifest.InstalledCopy{Package: portable.CopyUnknown, Name: err.Error()}
		}
		seen := false
		for i := range rows {
			row := &rows[i]
			if !row.Installed || !slices.Contains(names, modules.PackageIdentity(linux, row.Driver, row.Refs[linux])) {
				continue
			}
			seen = true
			labelled := row.Driver == "flatpak"
			version, installed := copies.flatpaks[row.Refs[linux]]
			switch {
			case labelled && installed:
				row.InstalledVersion = version
				if packaged || unanswered {
					// The person can have set up this copy and never the Flatpak.
					second := *row
					second.Copy = app.Copy
					rows = append(rows, second)
				}
				if !packaged && unanswered {
					hidden = err
				}
			case copies.listing != discovery.SourceSucceeded:
				row.Copy = manifest.InstalledCopy{Package: portable.CopyUnknown}
			case labelled && app.Copy.Package != "":
				row.Copy = app.Copy
			case labelled:
				row.Copy = manifest.InstalledCopy{Package: portable.CopyOther}
			}
		}
		carried := slices.ContainsFunc(inventory[string(manager)], func(name string) bool {
			id := modules.InventoryIdentity(string(manager), name)
			return packaged && (app.Copy.Package == id || app.Driver == modules.NativeDriver && slices.Contains(app.Equivalents[string(manager)], name)) || !packaged && unanswered && slices.Contains(names, id)
		})
		if app.Driver == modules.NativeDriver && packaged {
			// The list of packages has a label of its own for this package, so the row does not name the module.
			carried = carried || slices.ContainsFunc(apps, func(row manifest.App) bool {
				return row.Installed && modules.PackageIdentity(linux, row.Driver, row.Refs[linux]) == modules.PackageIdentity(linux, nixDriver, app.Refs[linux])
			})
		}
		if !seen && !selected && carried {
			app.ID, app.Installed = modules.InventoryAppID(app.ID), true
			if copies.listing != discovery.SourceSucceeded {
				app.Copy = manifest.InstalledCopy{Package: portable.CopyUnknown}
			}
			rows = append(rows, app)
		}
	}
	return rows, hidden
}

func capturePortable(flags CaptureFlags, apps []capturedApp, out *captureManifestOutput, prior []manifest.PortableSetting, copies installedCopies) []CommandWarning {
	if flags.Sanitize || flags.Share || currentValidationMode != nil {
		return nil
	}
	root := resolveRepoRootFn()
	catalog := portable.Catalog(hostCatalog(nil, root))
	if len(catalog) == 0 && (flags.Portable || len(prior) > 0) {
		message := "The settings catalogue is unavailable. The transfer contains apps only."
		if len(prior) > 0 {
			// Nothing was read, so nothing retires an earlier value.
			out.Settings = prior
			flags.exclusion.settle(out)
			message = "The settings catalogue is unavailable, so no preferences were read." + keptEarlier(len(out.Settings)) + " Run endstate bootstrap, then capture again."
		}
		return []CommandWarning{{Code: "settings_catalog_unavailable", Message: message}}
	}
	home, _ := os.UserHomeDir()
	platform := captureGOOSFn()
	rows := buildModuleMatchApps(apps)
	var warnings []CommandWarning
	if platform == modules.PlatformLinux {
		var hidden error
		if rows, hidden = copies.rows(catalog, apps, out.SourceInventory, flags.Only != ""); hidden != nil {
			warnings = append(warnings, packageQueryWarning(hidden, "Of an app that is installed as a Flatpak, this capture read only the Flatpak's preferences. Check the package manager, then capture again."))
		}
	}
	values, unread := catalog.CaptureOf(home, platform, func(m *modules.Module) []manifest.App {
		if flags.owners == nil {
			return rows
		}
		return flags.owners.of(m).read
	}, prior)
	out.Settings = values
	var missing manifest.MissingSettings // what the warnings name
	for _, note := range unread {
		if m := catalog[note.ModuleID]; flags.exclusion.modules[note.ModuleID] ||
			note.Reason == portable.ReasonNoCopy && flags.owners != nil && m != nil && flags.owners.of(m).similar != "" { // see warnNotRead
			continue
		}
		warnings = append(warnings, unreadWarning(flags, catalog, platform, copies, note))
		switch note.Reason {
		case portable.ReasonNoCopy, portable.ReasonNoFile: // the save keeps what it has of them
		case portable.ReasonTwoCopies:
			if !note.Alone {
				missing.Some = append(missing.Some, note.ModuleID)
			}
		default:
			missing.All = append(missing.All, note.ModuleID)
		}
		switch note.Reason {
		case portable.ReasonUnreadable, portable.ReasonMigrationPending, portable.ReasonVersion, portable.ReasonCopyUnknown:
			if !flags.Share && !flags.Portable && !flags.Sanitize && !slices.Contains(out.UnreadSettings, note.ModuleID) {
				out.UnreadSettings = append(out.UnreadSettings, note.ModuleID)
			}
		}
	}
	slices.Sort(out.UnreadSettings)
	if platform == modules.PlatformLinux && len(missing.All)+len(missing.Some) > 0 {
		out.MissingSettings = &missing // noteMissing adds the rest
	}
	return warnings
}

// keptEarlier is the sentence about values in the transfer that come from the
// capture that --update reads.
func keptEarlier(count int) string {
	if count == 0 {
		return ""
	}
	return " The transfer keeps the " + plural(count, "value", "values") + " from the earlier capture."
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

// unreadWarning says which preferences of which app a capture did not read, why,
// whether the transfer keeps their earlier values, and what to do.
func unreadWarning(flags CaptureFlags, catalog portable.Catalog, platform string, copies installedCopies, note portable.Unread) CommandWarning {
	m := catalog[note.ModuleID]
	name := modules.InventoryAppID(note.ModuleID)
	inFile := true
	if m != nil {
		name = m.DisplayName
		for _, id := range note.IDs {
			inFile = inFile && m.PortableSettings[id].Targets[platform].File != ""
		}
	}
	count := len(note.IDs)
	ids := strings.Join(note.IDs, ", ")
	kept := keptEarlier(len(note.Kept))
	warning := CommandWarning{ModuleID: note.ModuleID, Code: "setting_owner_unavailable"}
	unlisted := false // the app can be there as a Flatpak
	if m != nil && platform == modules.PlatformLinux {
		p := m.PlatformFor(platform)
		unlisted = copies.listing != discovery.SourceSucceeded && p != nil && p.Install != nil && p.Install.Driver == "flatpak"
	}
	switch {
	case note.Reason == portable.ReasonUnavailable:
		warning.Code = portable.ReasonUnavailable
		warning.Message = fmt.Sprintf("This version of Endstate does not carry %s of %s from this system, so the transfer leaves %s out. Set %s again on the new system.", ids, name, plural(count, "it", "them"), plural(count, "it", "them"))
	case note.Reason == portable.ReasonNotCarried:
		warning.Code = portable.ReasonUnreadable
		warning.Message = fmt.Sprintf("%s sets %s to %s that Endstate does not carry, so the transfer leaves %s out. Set %s again on the new system.", name, ids, plural(count, "a value", "values"), plural(count, "it", "them"), plural(count, "it", "them"))
	case note.Reason == portable.ReasonUnreadable:
		warning.Code = portable.ReasonUnreadable
		check := "Check that its settings file is a regular file without errors, then capture again."
		if !inFile {
			check = "Check " + plural(count, "it", "them") + " in the system settings, then capture again."
		} else if appMakesFile(m, note.IDs[0], platform) {
			check = "Check that its settings file is a regular file. If it is, " + startAnew("start", m, platform, provider{driver: note.Driver, copy: note.Copy}, "capture again")
		}
		warning.Message = fmt.Sprintf("Could not read %s of %s.%s %s", ids, name, kept, check)
	case note.Reason == portable.ReasonMigrationPending:
		warning.Code = note.Reason
		warning.Message = olderFileMessage(m, "were not read."+kept, "capture again")
	case note.Reason == portable.ReasonVersion:
		warning.Code = note.Reason
		warning.Message = versionMessage(m, note.Copy, "were not read."+kept, ", or install its Flatpak and set it up there", "capture again")
	case note.Reason == portable.ReasonNoFile:
		warning.Code = note.Reason
		warning.Message = "This computer has no settings file with the preferences of " + name + ", so they were not read." + kept + " To leave them out, capture without --update."
	case note.Reason == portable.ReasonTwoCopies:
		warning.Code = WarningTwoCopiesInstalled
		warning.Message = twoCopiesMessage(name, note.Used, note.Beside, note.Alone)
	case note.Reason == portable.ReasonOtherCopy:
		warning.Message = name + " is installed from a source that Endstate does not know. Endstate does not read the preferences of that copy." + kept + " Install the Flatpak of " + name + ", set it up there and capture again."
	case note.Reason == portable.ReasonCopyUnknown && note.Copy.Name != "":
		warning.Message = "Endstate could not ask the distribution which packages are installed: " + note.Copy.Name + ". It does not know which copy of " + name + " is in use, so its preferences were not read." + kept + " Check the package manager, then capture again."
	case note.Reason == portable.ReasonNoIdentity:
		warning.Code = note.Reason
		if platform != modules.PlatformWindows {
			// A name proves no app there, and apply writes preferences only for a package.
			next := ""
			if p := m.PlatformFor(platform); p != nil && p.Install != nil && p.Install.Driver == "brew" {
				next = " To carry them, install " + name + " with Homebrew in place of this copy, then capture again."
			}
			warning.Message = fmt.Sprintf("No package manager brought %q. On this system Endstate reads the preferences of an app only from a package that it knows, so the preferences of %s were not read.%s%s", note.Listed, name, kept, next)
			break
		}
		next := "Install " + name + " with winget, then capture again."
		if !includesCaptureDriver(flags, "winget") {
			next = "To look for every package, capture again without --drivers."
		}
		warning.Message = fmt.Sprintf("Windows lists %q, but Endstate found no package of %s that it knows, so the preferences of %[2]s were not read.%s %s", note.Listed, name, kept, next)
	case note.Reason == portable.ReasonNoCopy && flags.Only != "":
		warning.Message = "This capture covers only the chosen apps, so the preferences of " + name + " were not read." + kept + " To read them, capture again without --only."
	case unlisted && copies.listing == "":
		warning.Message = "This capture did not list the Flatpak apps, so the preferences of " + name + " were not read." + kept + " Add flatpak to --drivers, then capture again."
	case unlisted:
		warning.Message = "Flatpak apps could not be listed, so the preferences of " + name + " were not read." + kept + " Check that \"flatpak list\" works, then capture again."
	case len(flags.Drivers) > 0:
		warning.Message = name + " was not found with the chosen --drivers, so its preferences were not read." + kept + " To look everywhere, capture again without --drivers."
	default:
		warning.Message = name + " was not found, so its preferences were not read." + kept + " To leave them out, capture without --update."
	}
	return warning
}

// inLibreOffice reports a preference in LibreOffice's own settings file.
func inLibreOffice(m *modules.Module, id, platform string) bool {
	return m != nil && m.PortableSettings[id].Targets[platform].Format == modules.FormatLibreOffice
}

// appMakesFile reports a preference in a file that a start of its app makes, and
// writes anew when it is not understood.
func appMakesFile(m *modules.Module, id, platform string) bool {
	return m != nil && m.PortableSettings[id].Targets[platform].AppMakesFile()
}

// copyToStart names the copy of an app that by provides, and how to start it when
// a menu can show two of the same name. Another copy keeps another settings file.
func copyToStart(m *modules.Module, platform string, by provider) (name, with string) {
	switch {
	case platform != modules.PlatformLinux:
		return m.DisplayName, ""
	case by.copy.Package != "":
		return "the distribution's package of " + m.DisplayName, ""
	case by.driver == "flatpak":
		return "the Flatpak of " + m.DisplayName, " with \"flatpak run " + m.PlatformFor(platform).Install.Ref + "\""
	}
	return "the Nix package of " + m.DisplayName, ""
}

// firstStartMessage is the notice for an app that has to make its settings file
// itself. An app that is not installed yet cannot be started, so a plan only says
// what will happen.
func firstStartMessage(m *modules.Module, platform string, by provider, again string) string {
	if by.ahead {
		return fmt.Sprintf("%[1]s is not installed yet and makes its settings file at its first start, so its preferences are not written yet. Apply installs it and then says what to do.", m.DisplayName)
	}
	name, with := copyToStart(m, platform, by)
	return fmt.Sprintf("The preferences of %s are not written, because %s has not made its settings file yet. Start %[2]s once%s, close it, then %s.", m.DisplayName, name, with, again)
}

// startAnew is the way out of a file that LibreOffice or Krita has in a state that
// Endstate does not understand. start begins the first sentence or goes on with
// one, and again says what to do afterwards.
func startAnew(start string, m *modules.Module, platform string, by provider, again string) string {
	name, with := copyToStart(m, platform, by)
	return anewText(start, name, with, m.DisplayName, again)
}

// anewText is the text of startAnew for a copy that is already named.
func anewText(start, name, with, app, again string) string {
	return fmt.Sprintf("%s %s once%s and close it, which can write the file anew. A setting that %s cannot read is lost then. After that, %s.", start, name, with, app, again)
}

// refusedMessage is the notice for a file of such an app that is not understood.
func refusedMessage(m *modules.Module, platform string, by provider, done, again string) string {
	if by.ahead {
		return fmt.Sprintf("Endstate does not understand the settings file of %[1]s, so the preferences of %[1]s are not %[2]s. %[1]s is not installed yet. Apply installs it and then says what to do.", m.DisplayName, done)
	}
	return fmt.Sprintf("Endstate does not understand the settings file of %[1]s, so the preferences of %[1]s are not %[2]s. %[3]s", m.DisplayName, done, startAnew("Start", m, platform, by, again))
}

// olderFileMessage is the notice for an app that has yet to move its older
// settings file into the one that Endstate reads and writes.
func olderFileMessage(m *modules.Module, done, again string) string {
	app := "the current version of " + m.DisplayName
	if m.PortableSettingsSince != "" {
		app = m.DisplayName + " " + m.PortableSettingsSince + " or later"
	}
	return fmt.Sprintf("%[1]s has not made the settings file of %[2]s yet, so the preferences of %[1]s %[3]s Start %[2]s once, close it, then %[4]s.", m.DisplayName, app, done, again)
}

// versionMessage is the notice for an installed app that is too old for the
// settings file that Endstate reads and writes. flatpak names the Flatpak as the
// other way out; only a distribution's copy has one.
func versionMessage(m *modules.Module, installed manifest.InstalledCopy, done, flatpak, again string) string {
	if installed.Package == "" {
		flatpak = ""
	}
	return fmt.Sprintf("%[1]s %[2]s is installed, but its preferences need version %[3]s or later, so they %[4]s Update %[1]s%[5]s, then %[6]s.",
		m.DisplayName, modules.AppVersion(installed.Version), m.PortableSettingsSince, done, flatpak, again)
}

// settingPackages holds, per app ID, what a plan, apply or verify found the app
// provided by. Only that copy's files are read and written.
type settingPackages map[string]provider

type provider struct {
	driver string
	copy   manifest.InstalledCopy
	ahead  bool // a preview: the app is not there yet
}

func (packages settingPackages) add(id, driver string, copied manifest.InstalledCopy, version string, ahead bool) {
	copied.Version = cmp.Or(copied.Version, version)
	packages[id] = provider{driver, copied, ahead}
}

func (packages settingPackages) inspect(mf *manifest.Manifest, catalog portable.Catalog, filter string) []portable.Observation {
	if len(mf.Settings) == 0 || currentValidationMode != nil {
		return nil
	}
	platform := hostOSFn()
	var owners []manifest.App
	for _, app := range slices.Concat(mf.Apps, mf.Here) {
		by, present := packages[app.ID]
		if !present {
			continue
		}
		// A distribution package stands in for the app's own one, so the app
		// keeps the name under which the module knows it.
		if app.Copy = by.copy; by.copy.Package == "" && by.driver != "" {
			app.Driver = by.driver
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

// settingName tells one preference of a setup from the others.
func settingName(s portable.Result) string { return s.AppID + "\x00" + s.ModuleID + "\x00" + s.ID }

// owned gives, by settingName, the preferences that belong to one of packages.
func (packages settingPackages) owned(mf *manifest.Manifest, catalog portable.Catalog, filter string) map[string]bool {
	names := map[string]bool{}
	for _, obs := range packages.inspect(mf, catalog, filter) {
		names[settingName(obs.Result)] = obs.Result.Reason != "setting_owner_unavailable"
	}
	return names
}

// settingRestoreDisabled is the reason for a setting the run left alone because
// restore was off.
const settingRestoreDisabled = "restore_disabled"

// settingTargetChanged marks a value that undo keeps because the catalogue no
// longer places its preference where the run wrote it.
const settingTargetChanged = "setting_target_changed"

// settingAppRunning is the reason for a setting left alone because its app is
// running and would write its own values over it.
const settingAppRunning = string(configrestore.CodeAppRunning)

// settingProcesses lists the running processes. Tests replace it.
var settingProcesses configrestore.ProcessObserver = configrestore.ProcessObserverFunc(func(ctx context.Context) ([]string, error) {
	_, observer := newConfigRestorePlatformAdapters(currentValidationMode)
	return observer.RunningProcessBasenames(ctx)
})

// settingProcessUnknown is the reason for a preference that a run left alone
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

// wrotePreferences gives the modules of which a run wrote preferences into a
// Flatpak's directory, one by one or as whole files, or in a plan will write. With
// waits it also gives those whose preferences wait for the Flatpak's own file: the
// person has to know which copy that is.
func wrotePreferences(catalog portable.Catalog, settings []portable.Result, files *ConfigResultFields, waits bool) map[string]bool {
	wrote := map[string]bool{}
	for _, s := range settings {
		written := s.Status == "applied" || s.Status == "planned" || s.Status == "drift" || waits && s.Reason == portable.ReasonMigrationPending
		if written && portable.InFlatpak(catalog[s.ModuleID], hostOSFn()) {
			wrote[s.ModuleID] = true
		}
	}
	if files != nil {
		for _, set := range files.ConfigResolutions {
			if set.Status == planner.StatusRestored || set.Status == planner.StatusPlanned {
				wrote[set.ModuleID] = true
			}
		}
	}
	return wrote
}

// closed marks a preference that would be written as skipped when its app runs or
// can be running: the app would write its own value over it when it exits.
func (running runningApps) closed(catalog portable.Catalog, r *portable.Result) bool {
	state := running.state(catalog, hostOSFn(), r.ModuleID)
	if state != "" {
		r.Status, r.Reason = "skipped", state
	}
	return state == ""
}

// writeWarnings says once per app why a plan or an apply leaves its preferences
// alone. again is what to do once the person has dealt with it.
func (packages settingPackages) writeWarnings(catalog portable.Catalog, running runningApps, results []portable.Result, again string) []CommandWarning {
	out := running.warnings(catalog, settingAppRunning, "%s is running. Its preferences are not written while it runs. Close it, then "+again+".")
	out = append(out, running.warnings(catalog, settingProcessUnknown, "Endstate could not read the list of running apps, so it cannot tell whether %s is closed. Its preferences are not written. Restart the computer, leave %[1]s closed, then "+again+" from a terminal that is not in a sandbox or container.")...)
	told := map[[2]string]bool{}
	for _, r := range results {
		m, by := catalog[r.ModuleID], packages[r.AppID]
		w := CommandWarning{Code: r.Reason, ModuleID: r.ModuleID}
		switch {
		case r.Reason == portable.ReasonMigrationPending && appMakesFile(m, r.ID, hostOSFn()):
			w.Message = firstStartMessage(m, hostOSFn(), by, again)
		case r.Reason == portable.ReasonMigrationPending:
			w.Message = olderFileMessage(m, "are not written.", again)
		case r.Refused && appMakesFile(m, r.ID, hostOSFn()):
			w.Message = refusedMessage(m, hostOSFn(), by, "written", again)
		case r.Reason == portable.ReasonVersion:
			w.Message = versionMessage(m, by.copy, "are not written.", ", or install its Flatpak", again)
		default:
			continue
		}
		if key := [2]string{w.ModuleID, w.Code}; !told[key] {
			told[key] = true
			out = append(out, w)
		}
	}
	return out
}

// droppedMessage explains a preference that LibreOffice's settings file does not
// hold. LibreOffice drops a value when its installation or an administrator sets
// one for good, and a person can reset the profile. The engine sees only that the
// value is not there.
func droppedMessage(m *modules.Module, id string, change *portable.Change) string {
	if !inLibreOffice(m, id, hostOSFn()) || change == nil || change.Created || change.Previous != nil {
		return ""
	}
	return fmt.Sprintf("The settings file of %[1]s does not hold this value. If Endstate wrote it, %[1]s dropped it, because the app or an administrator has its own value, or it was reset. Endstate reads only this file and cannot see another value.", m.DisplayName)
}

func verifyPortable(v *VerifyResult, mf *manifest.Manifest, catalog portable.Catalog, filter string, noRestore bool, emitter *events.Emitter) {
	available := settingPackages{}
	for _, item := range v.Results {
		if item.Type == "app" && item.Status == "pass" {
			available.add(item.ID, item.Driver, item.Copy, item.Version, false)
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
			if r.Refused && appMakesFile(catalog[r.ModuleID], r.ID, hostOSFn()) {
				item.Message = refusedMessage(catalog[r.ModuleID], hostOSFn(), available[r.AppID], "checked", "verify again")
			}
			if r.Status == "drift" {
				item.Reason = driver.ReasonConfigDrift
				item.Message = droppedMessage(catalog[r.ModuleID], r.ID, obs.Change)
				if noRestore {
					// Apply with restore off leaves a differing setting alone and
					// reports it restore_disabled; verify reports it the same way.
					item.Status, item.Reason, item.Message, eventStatus = "skipped", settingRestoreDisabled, "", "skipped"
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

// The list of undone preferences stands beside a run's settings backup, one entry
// for each change. An undo that leaves the run open is repeated, and what it gave
// back is the person's from then on: a value that they set since may equal the
// carried one, so the file cannot tell a later undo what is left to do.
func undonePath(backup string) string {
	return filepath.Join(filepath.Dir(backup), "settings-undone.json")
}

func readUndone(backup string, changes int) ([]bool, error) {
	data, _, err := safepath.ReadRegularFileBounded(undonePath(backup), 8<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return make([]bool, changes), nil
	}
	var undone []bool
	if err == nil {
		err = json.Unmarshal(data, &undone)
	}
	if err == nil && len(undone) != changes {
		err = fmt.Errorf("%d entries for %d changes", len(undone), changes)
	}
	return undone, err
}

func writeUndone(backup string, undone []bool) error {
	data, err := json.Marshal(undone)
	if err != nil {
		return err
	}
	return safepath.AtomicWriteFile(undonePath(backup), data, 0600)
}

func applyPortable(flags ApplyFlags, run string, mf *manifest.Manifest, catalog portable.Catalog, result *ApplyResult) *envelope.Error {
	if len(mf.Settings) == 0 || currentValidationMode != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	available := settingPackages{}
	for _, a := range result.Actions {
		if a.isThere(flags.DryRun) {
			available.add(a.ID, a.Driver, a.Copy, a.Version, a.Status == "to_install")
		}
	}
	var changes []portable.Change
	var indices []int
	running := runningApps{}
	observed := available.inspect(mf, catalog, flags.RestoreFilter)
	interrupted := &interruptedRestores{}
	if flags.EnableRestore && slices.ContainsFunc(observed, func(obs portable.Observation) bool { return obs.Result.Status != "skipped" }) {
		var release func()
		interrupted, release = guardPreferences(flags.configRestoreRuntime.notes, flags.DryRun, run)
		defer release()
		if !flags.DryRun {
			// The recovery can have put earlier values back.
			observed = available.inspect(mf, catalog, flags.RestoreFilter)
		}
	}
	for _, obs := range observed {
		r, c := obs.Result, obs.Change
		if c != nil {
			switch {
			case !flags.EnableRestore:
				r.Status = "skipped"
				r.Reason = settingRestoreDisabled
			case !running.closed(catalog, &r):
			case !interrupted.free(catalog, home, *c, &r):
			case flags.DryRun:
				r.Status = "planned"
			default:
				indices = append(indices, len(result.Settings))
				changes = append(changes, *c)
			}
		}
		result.Settings = append(result.Settings, r)
	}
	if flags.EnableRestore {
		defer func() {
			result.Warnings = append(result.Warnings, available.writeWarnings(catalog, running, result.Settings, "apply again")...)
			result.Warnings = append(result.Warnings, interrupted.warnings(catalog, "not written", nil, nil)...)
		}()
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

// writeFailures is what an undo could not write back, once per app, file and cause.
type writeFailures []writeFailure

type writeFailure struct {
	reason, module, place, cause string
	ids                          []string
}

func (failures *writeFailures) add(catalog portable.Catalog, home, reason string, c portable.Change, err error) {
	failure := writeFailure{reason: reason, module: c.Setting.ModuleID, cause: err.Error()}
	if at, err := catalog.Destination(home, hostOSFn(), c); err == nil {
		if failure.place = at.File; at.RegistryKey != "" {
			failure.place = at.RegistryKey
		}
	}
	index := slices.IndexFunc(*failures, func(other writeFailure) bool {
		return other.reason == reason && other.module == failure.module && other.place == failure.place && other.cause == failure.cause
	})
	if index < 0 {
		index = len(*failures)
		*failures = append(*failures, failure)
	}
	ids := &(*failures)[index].ids
	*ids = append(*ids, c.Setting.ID)
}

func (failures writeFailures) warnings(catalog portable.Catalog) []CommandWarning {
	var out []CommandWarning
	for _, failure := range failures {
		out = append(out, CommandWarning{Code: failure.reason, ModuleID: failure.module, Message: fmt.Sprintf(
			"Cannot undo %s of %s in %s: %s. Check that Endstate can read and write %[3]s and the folder it is in, then undo again.",
			strings.Join(failure.ids, ", "), catalog[failure.module].DisplayName, failure.place, failure.cause)})
	}
	return out
}

func undoSettings(notes *commandNotes, flags RollbackFlags, selected []*provision.Generation) (interface{}, *envelope.Error) {
	var header *provision.Generation
	for _, g := range selected {
		if g.Backend == settingsBackend {
			header = g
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
		return rollbackPackages(notes, flags)
	}
	// The apps of Winget and Chocolatey stay, so nothing below is about them.
	selected, staying := splitStayingApps(selected)
	if len(staying) > 0 {
		flags.selection = &rollbackSelection{pending: selected, checkpoint: flags.selection.checkpoint}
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
	undone, err := readUndone(path, len(changes))
	if err != nil {
		return nil, envelope.NewError(envelope.ErrRollbackFailed, "Cannot read which preferences of this run were already undone. No changes were made.")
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
	interrupted := &interruptedRestores{}
	if slices.Contains(undone, false) {
		var release func()
		interrupted, release = guardPreferences(notes, flags.DryRun, buildRunID("rollback"))
		defer release()
	}
	res := &RollbackResult{Backend: settingsBackend, DryRun: flags.DryRun}
	flags.EnableRestore = false
	// A preference edited after apply, or whose catalogue target changed, keeps
	// that value and the run's installed apps; the other preferences revert and
	// the run still closes. Refusing the whole undo instead would leave the run
	// outstanding forever and block every later rollback --to behind it.
	revertible := map[int]int{} // position of a change, to that of its result
	kept := false
	running := runningApps{}
	retired := map[string][]string{} // preferences by module that have no place in the catalogue any more
	var unread []CommandWarning      // apps whose file cannot be read or is in another directory
	var results []portable.Result
	for i, c := range changes {
		if undone[i] {
			continue
		}
		s := c.Setting
		r := portable.Result{AppID: s.AppID, ModuleID: s.ModuleID, ID: s.ID, Class: "exact", Status: "planned"}
		// A held file can show the value of the interrupted restore, which is no edit.
		if !running.closed(catalog, &r) || !interrupted.free(catalog, home, c, &r) {
			results = append(results, r)
			continue
		}
		if err := catalog.Execute(home, hostOSFn(), c, true, true); portable.IsConflict(err) {
			r.Status, r.Reason = "kept", "setting_conflict"
			kept = true
		} else if errors.Is(err, portable.ErrRetired) {
			// No later undo with this catalogue finds the value either.
			r.Status, r.Reason = "kept", settingTargetChanged
			kept = true
			retired[s.ModuleID] = append(retired[s.ModuleID], s.ID)
		} else if err != nil {
			// This is not an edit: closing the run here would make the undo
			// impossible once the file can be read again.
			r.Status, r.Reason = "skipped", portable.ReasonUnreadable
			name := catalog[s.ModuleID].DisplayName
			next := "Correct the file, then undo again."
			if m := catalog[s.ModuleID]; appMakesFile(m, s.ID, hostOSFn()) {
				next = anewText("Start", name, "", name, "undo again")
				if at, err := catalog.Destination(home, hostOSFn(), c); err == nil && strings.Contains(filepath.ToSlash(at.File), "/.var/app/") {
					next = startAnew("Start", m, hostOSFn(), provider{driver: "flatpak"}, "undo again")
				}
			}
			message := fmt.Sprintf("Cannot read %s of %s: %v. The preferences of %[2]s in that file were not undone. %[4]s", s.ID, name, err, next)
			if errors.Is(err, portable.ErrElsewhere) {
				r.Reason = "settings_file_moved"
				message = fmt.Sprintf("The run wrote the preferences of %s in another configuration directory, so they were not undone. Undo again with the XDG_CONFIG_HOME of that run.", name)
			}
			if !slices.ContainsFunc(unread, func(w CommandWarning) bool { return w.ModuleID == s.ModuleID && w.Code == r.Reason }) {
				unread = append(unread, CommandWarning{Code: r.Reason, ModuleID: s.ModuleID, Message: message})
			}
		} else {
			revertible[i] = len(results)
		}
		results = append(results, r)
	}
	packages := slices.ContainsFunc(selected, hasPackages)
	// A running app would write its own values over the previous ones. Its
	// preferences and the run's apps wait, and the run stays open. So does a run
	// whose app may be running. A file that an interrupted restore holds keeps the run
	// open too, but only its own app waits, because an uninstaller can delete that file.
	// A file that cannot be read holds back no app.
	stays := ""
	if packages && !kept {
		stays = " Until then, Endstate removes no apps of this run."
	}
	held := append(running.warnings(catalog, settingAppRunning, "%s is running. Its preferences are not undone while it runs. Close it, then undo again."+stays),
		running.warnings(catalog, settingProcessUnknown, "Endstate could not read the list of running apps, so it cannot tell whether %s is closed. Its preferences were not undone. Restart the computer, leave %[1]s closed, then undo again from a terminal that is not in a sandbox or container."+stays)...)
	removePackages := packages && !kept && len(held) == 0
	var waiting []*provision.Generation // whose packages only a held preference keeps
	if removePackages && len(interrupted.held) > 0 {
		waiting = selected
		left, _ := packagesWithout(selected, interrupted.owners(changes, ""))
		flags.selection = &rollbackSelection{pending: left, checkpoint: flags.selection.checkpoint}
		removePackages = slices.ContainsFunc(left, hasPackages)
	}
	held = append(held, interrupted.warnings(catalog, "not undone", changes, waiting)...)
	held = append(held, unread...)
	notes.addChanged(held...)
	if removePackages {
		// The packages are checked before anything changes. A live run lists only what it did.
		preview := flags
		preview.DryRun = true
		raw, e := rollbackPackages(notes, preview)
		if e != nil {
			return nil, e
		}
		if flags.DryRun {
			res = raw.(*RollbackResult)
		}
	}
	res.Warnings = append(res.Warnings, appsStay(staying)...)
	res.Warning = withChocolatey(res.Warning, staying)
	for _, id := range slices.Sorted(maps.Keys(retired)) {
		name := id
		if m := catalog[id]; m != nil {
			name = m.DisplayName
		}
		res.Warnings = append(res.Warnings, CommandWarning{Code: settingTargetChanged, ModuleID: id,
			Message: fmt.Sprintf("Endstate no longer writes %s of %s where the run wrote it, so this was not undone. Endstate left the value as it is.", strings.Join(retired[id], ", "), name)})
	}
	if packages && kept {
		res.Warnings = append(res.Warnings, CommandWarning{Code: "packages_kept", Message: "Endstate removes no apps of this run, because a preference of this run is kept. Uninstall them yourself if you no longer need them."})
	}
	res.Settings = results
	if flags.DryRun {
		return res, nil
	}
	// fail ends an undo that leaves something.
	fail := func(envErr *envelope.Error) (interface{}, *envelope.Error) {
		res.Partial = true
		return res, envErr
	}
	var failed writeFailures
	var recordErr error
	for i := len(changes) - 1; i >= 0; i-- {
		at, ok := revertible[i]
		if !ok {
			continue
		}
		if err := catalog.Execute(home, hostOSFn(), changes[i], true, false); err != nil {
			res.Settings[at].Status, res.Settings[at].Reason = "failed", "setting_write_failed"
			if portable.IsConflict(err) {
				res.Settings[at].Reason = "setting_conflict"
			}
			failed.add(catalog, home, res.Settings[at].Reason, changes[i], err)
			continue
		}
		res.Settings[at].Status = "reverted"
		undone[i] = true
		recordErr = writeUndone(path, undone)
	}
	said := failed.warnings(catalog)
	notes.addChanged(said...)
	if recordErr != nil {
		return fail(envelope.NewError(envelope.ErrRollbackFailed, fmt.Sprintf("Cannot record in %s which preferences were undone: %v. No package was removed. Check that Endstate can write that file, then undo again.", undonePath(path), recordErr)))
	}
	if len(failed) > 0 {
		return fail(envelope.NewError(envelope.ErrRollbackFailed, said[0].Message+" No package was removed."))
	}
	if removePackages {
		raw, e := rollbackPackages(notes, flags)
		if actual, ok := raw.(*RollbackResult); ok && actual != nil {
			actual.Settings, actual.Warnings = res.Settings, append(actual.Warnings, res.Warnings...)
			actual.Warning = withChocolatey(actual.Warning, staying)
			res = actual
		}
		if e != nil {
			return fail(e)
		}
		if res.Partial {
			return fail(envelope.NewError(envelope.ErrRollbackFailed, "Some packages could not be removed: "+strings.Join(res.left(), ", ")+". Close these apps and what uses them, or uninstall them yourself, then undo again."))
		}
	}
	if len(held) > 0 {
		return fail(envelope.NewError(envelope.ErrRollbackFailed, held[0].Message))
	}
	g := &provision.Generation{Backend: settingsBackend, RunID: buildRunID("rollback"), Rollback: true, RevertsRunID: header.RunID, Timestamp: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := provision.Write(g); err != nil {
		return fail(envelope.NewError(envelope.ErrRollbackFailed, fmt.Sprintf("Endstate cannot record this undo in %s: %v. Check that Endstate can write that folder, then undo again.", provision.Dir(), err)))
	}
	res.NewGeneration = g.Number
	return res, nil
}
