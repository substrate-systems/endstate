// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/hmregistry"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

const (
	warningExcludedSettingsKept   = "excluded_settings_kept"
	warningExcludedPreferencesOut = "excluded_preferences_left_out"
	warningExcludedSameApp        = "excluded_same_app_left_out"
)

// captureExclusion is what --exclude takes out of one capture. The capture looks at the
// whole computer, as it does without the option.
type captureExclusion struct {
	apps          []capturedApp   // no longer in the save
	unowned       []capturedApp   // uninstall entries that the save would not get anyway
	leaves, stays []placedApp     // with the distribution packages
	modules       map[string]bool // whose settings leave, by module ID
	programs      map[string]bool // of Home Manager, by registry entry ID
	recorded      map[string]bool // modules of recorded Home Manager settings that stay
	preferences   map[string]bool // modules of preferences that left with their app alone
	catalog       map[string]*modules.Module
	others        []CommandWarning // about the apps that --exclude does not name, and that are or could be one that it names
}

// active says that this run leaves something out.
func (e captureExclusion) active() bool { return e.catalog != nil }

// names says that the run leaves out app, as this computer has it.
func (e captureExclusion) names(app capturedApp) bool {
	return slices.ContainsFunc(e.apps, func(out capturedApp) bool { return out.detectedID != "" && out.detectedID == app.detectedID }) ||
		slices.ContainsFunc(e.leaves, func(out placedApp) bool { return out.app.ID == app.detectedID })
}

// named says that the run leaves out an app of this name.
func (e captureExclusion) named(name string) bool {
	is := func(app manifest.App) bool {
		for _, ref := range app.Refs {
			if nameKey(ref) == nameKey(name) {
				return true
			}
		}
		return nameKey(app.ID) == nameKey(name) || nameKey(app.DisplayName) == nameKey(name)
	}
	return slices.ContainsFunc(buildModuleMatchApps(e.apps), is) || slices.ContainsFunc(e.leaves, func(out placedApp) bool { return is(out.app) })
}

// partial says that the save lists less than the computer has, so that another
// computer never removes an app because of it.
func (e captureExclusion) partial() bool {
	return len(e.apps)+len(e.unowned) > 0 || slices.ContainsFunc(e.leaves, func(a placedApp) bool { return len(a.packages) > 0 })
}

// kept is catalog without the modules whose settings leave.
func (e captureExclusion) kept(catalog map[string]*modules.Module) map[string]*modules.Module {
	if len(e.modules) == 0 {
		return catalog
	}
	catalog = maps.Clone(catalog)
	maps.DeleteFunc(catalog, func(id string, _ *modules.Module) bool { return e.modules[id] })
	return catalog
}

// settle takes the preferences and the distribution packages that leave out of what the
// capture read. A preference of a left-out app goes to an app that stays and uses it, if
// a restore can bring it back for that one.
func (e captureExclusion) settle(out *captureManifestOutput) {
	if len(e.leaves)+len(e.modules) == 0 {
		return
	}
	var settings []manifest.PortableSetting
	for _, s := range out.Settings {
		if e.modules[s.ModuleID] {
			continue
		}
		if slices.ContainsFunc(e.leaves, func(a placedApp) bool { return a.app.ID == s.AppID }) {
			i := slices.IndexFunc(e.stays, func(a placedApp) bool { return a.keepsPreferences(e.catalog[s.ModuleID]) })
			if i < 0 {
				e.preferences[s.ModuleID] = true
				continue
			}
			s.AppID = e.stays[i].app.ID
		}
		settings = append(settings, s)
	}
	out.Settings = settings
	for manager, names := range out.SourceInventory {
		out.SourceInventory[manager] = slices.DeleteFunc(slices.Clone(names), func(name string) bool {
			identity := modules.InventoryIdentity(manager, name)
			gone := slices.ContainsFunc(e.leaves, func(a placedApp) bool { return slices.Contains(a.packages, identity) })
			if gone {
				delete(out.SourceInventorySections[manager], name)
			}
			return gone
		})
		if len(out.SourceInventory[manager]) == 0 {
			delete(out.SourceInventory, manager)
			delete(out.SourceInventorySections, manager)
		}
	}
}

// keepsPreferences says that a preference of m stays in the save with a when the app that
// it was read from leaves: a restore can bring it back for a.
func (a placedApp) keepsPreferences(m *modules.Module) bool {
	return m != nil && (portable.Packaged(m, a.app, captureGOOSFn()) ||
		captureGOOSFn() == modules.PlatformWindows && portable.ListedAs(m, a.app, modules.PlatformWindows) && expectsAllOf(m, a.app.DisplayName) || slices.ContainsFunc(a.packages, func(id string) bool { return slices.Contains(m.SourceIdentities(), id) }))
}

// asDetected notes the ID that this computer gives each app, which the merge of
// --update can replace, and returns the list as it is now.
func asDetected(apps []capturedApp) []capturedApp {
	for i := range apps {
		apps[i].detectedID = apps[i].ID
	}
	return slices.Clone(apps)
}

// reported are the detected apps that the save holds.
func reported(detected, saved []capturedApp) []capturedApp {
	ids := map[string]bool{}
	for _, app := range saved {
		ids[app.detectedID] = true
	}
	return matching(detected, func(app capturedApp) bool { return ids[app.detectedID] })
}

// leaveOut applies --exclude to saved, the apps that this capture would save, and to the
// distribution packages in inventory. detected are all apps of this computer, so an ID
// that --only already dropped is no error, and earlier is the capture that --update
// reads. It returns the apps that stay, and records in flags.exclusion what leaves with
// the others: the settings of each module of which all owners leave. It writes nothing.
// update, if there is one, knows which apps the person left out of the earlier capture. They
// leave this one in the same way.
func leaveOut(flags *CaptureFlags, detected, saved []capturedApp, inventory map[string][]string, earlier *manifest.Manifest, update *saveUpdate) ([]capturedApp, *envelope.Error) {
	left, absent := update.leftOut()
	if flags.Exclude == "" && len(left)+len(absent) == 0 {
		return saved, nil
	}
	tiers, err := captureCatalogTiersFn()
	catalog := map[string]*modules.Module{}
	root := resolveRepoRootFn()
	if err == nil && root != "" {
		catalog, _, err = loadCaptureModuleCatalogFn(root)
	}
	var programs []hmregistry.Entry
	if err == nil && root != "" && captureGOOSFn() == "linux" {
		programs, err = homePrograms(root)
	}
	if flags.Exclude == "" && len(left) == 0 { // the others matter only for their settings
		users := newModuleUsers(catalog, nil)
		if err != nil || !slices.ContainsFunc(absent, func(app manifest.App) bool { return len(users.of(app)) > 0 }) {
			return saved, nil
		}
	}
	if err != nil {
		return nil, envelope.NewError(envelope.ErrCaptureFailed, fmt.Sprintf("Could not read the module catalog to leave apps out: %v", err))
	}
	named := parseCaptureOnly(flags.Exclude, tiers)
	if flags.Exclude != "" && !named.active() {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--exclude requires at least one id; the provided value is empty after normalisation").
			WithRemediation("Provide one or more comma-separated ids, e.g. --exclude git-git,apps.vscode.")
	}

	earlierModules := map[string]bool{}
	for _, s := range earlier.Settings {
		earlierModules[s.ModuleID] = true
	}
	for _, id := range earlier.ConfigModules {
		earlierModules[id] = true
	}
	for _, c := range earlier.ConfigCaptures {
		earlierModules[c.ModuleID] = true
	}
	for _, lane := range earlier.LegacyConfigLanes {
		earlierModules[lane.ModuleID] = true
	}
	out := captureExclusion{modules: map[string]bool{}, programs: map[string]bool{}, recorded: map[string]bool{}, preferences: map[string]bool{}, catalog: catalog}
	var unknown []string
	for _, id := range named.moduleIDs {
		if catalog[id] == nil && !earlierModules[id] {
			unknown = append(unknown, id)
		}
		out.modules[id] = true
	}

	users := newModuleUsers(catalog, earlier.Settings)
	place := func(apps []capturedApp) (placed []placedApp) {
		for _, app := range buildModuleMatchApps(apps) {
			placed = append(placed, users.place(app))
		}
		return placed
	}
	var packages []placedApp
	for _, manager := range slices.Sorted(maps.Keys(inventory)) {
		for _, name := range inventory[manager] {
			identity := modules.InventoryIdentity(manager, name)
			app := manifest.App{ID: identity, DisplayName: name}
			if ids := users.packages[strings.ToLower(identity)]; len(ids) != 0 {
				app.ID = modules.InventoryAppID(slices.Min(ids)) // as plan and the preferences name it
			}
			packages = append(packages, users.place(app, identity))
		}
	}
	out.apps, out.leaves = left, place(left)
	leaving := excludedApps{names: map[string]bool{}, saved: map[string]string{}, sure: map[string]bool{}}
	for _, id := range named.appIDs {
		id = excludeUnescapes.Replace(id)
		title := leaving.named(id, slices.Concat(detected, flags.unowned))
		withID := func(app capturedApp) bool { return update.entry(app.ID) == update.entry(id) || exactName(app) == id }
		var its []placedApp
		packages = slices.DeleteFunc(packages, func(a placedApp) bool {
			named := a.app.ID == id || slices.Contains(a.packages, id)
			if named {
				its = append(its, a)
			}
			return named
		})
		apps := matching(saved, withID)
		if len(apps)+len(its) == 0 {
			// --update can keep an app under the ID of the earlier capture, or with another package than there.
			apps = matching(saved, func(app capturedApp) bool { return app.detectedID == id || update.had(app.ID, id) })
		}
		for _, app := range apps {
			leaving.add(app.ID, title)
		}
		out.apps = append(out.apps, apps...)
		if len(apps)+len(its) == 0 {
			apps = matching(detected, withID)
		}
		if len(apps)+len(its) == 0 { // it is no app of its own, because the save knows its package
			own := update.owned(id, saved)
			if len(own) > 0 { // a save can have the entry a second time
				own = matching(saved, func(app capturedApp) bool {
					return app.Fingerprint != nil && installPlace(app).ref == "" && strings.EqualFold("uninstall_list:"+app.Fingerprint.Key, id) ||
						slices.ContainsFunc(own, func(o capturedApp) bool { return o.ID == app.ID })
				})
			}
			for _, app := range own {
				leaving.add(app.ID, title)
				leaving.sure[app.ID] = true
				apps, out.apps = append(apps, app), append(out.apps, app)
			}
			if len(apps) == 0 {
				apps = update.owned(id, detected)
			}
		}
		if len(apps)+len(its) == 0 {
			// A save does not take these in, and with this entry a later one does not either.
			apps = matching(flags.unowned, withID)
			out.unowned = append(out.unowned, apps...)
			for _, app := range apps {
				for _, was := range saved {
					switch {
					case was.hasEntryOf(app): // one entry is one installation
						leaving.add(was.ID, title)
						leaving.sure[was.ID] = true
						out.apps, out.leaves = append(out.apps, was), append(out.leaves, place([]capturedApp{was})...)
					case was.couldHave(app.entries):
						leaving.like(app, was.ID)
					}
				}
			}
		} else {
			update.decide(apps)
		}
		out.leaves = slices.Concat(out.leaves, place(apps), its)
		switch {
		case len(apps)+len(its) != 0:
		case flags.linuxSettingsApps[id] || slices.ContainsFunc(earlier.Settings, func(s manifest.PortableSetting) bool { return s.AppID == id }): // settings without an installed app
			out.leaves = append(out.leaves, users.place(manifest.App{ID: id}))
		case earlierModules[id]: // without a catalogue no ID reads as a module
			out.modules[id] = true
		case update.names(id): // it stays out
		default:
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--exclude references ids that are no detected app, no config module and not in the earlier capture: "+strings.Join(unknown, ", ")).
			WithRemediation("Run capture without --exclude. appsIncluded[].excludeId and configModules[].id are the ids that it takes.")
	}

	kept, together, beside := update.leaveTogether(&leaving, saved)
	out.apps, out.leaves = append(out.apps, together...), slices.Concat(out.leaves, place(together), place(beside))
	out.others = leaving.warnings(saved, kept, update)
	out.stays = append(place(slices.Concat(kept, update.keptAside())), packages...)
	leaves := slices.Clone(out.leaves)
	for _, app := range absent {
		leaves = append(leaves, users.place(app))
	}
	for _, a := range leaves {
		for id := range a.uses {
			if len(owners(out.stays, id)) == 0 {
				out.modules[id] = true
			}
		}
	}
	for _, p := range programs {
		its := func(a placedApp) bool { return a.app.ID == p.PackageID || a.app.ID == p.ID }
		if out.modules[p.ModuleID] || slices.ContainsFunc(leaves, its) && len(owners(out.stays, p.ModuleID)) == 0 {
			out.programs[p.ID] = true
		}
	}
	flags.exclusion = out
	return kept, nil
}

// excludedApps are the apps of the save that leave it with --exclude: those that it names, and those that
// are certainly the same installation as one that it names. An app that only could be the same one stays.
type excludedApps struct {
	names   map[string]bool   // what --exclude says, and the exact name of each app that it means
	saved   map[string]string // by the ID in the save, the app that --exclude names
	sure    map[string]bool   // of saved: it has the uninstall entry of the named app
	told    []CommandWarning  // the apps that left with a named one
	similar []similarApp
}

// similarApp is a named app with the ID of an app of the save that it could be.
type similarApp struct {
	capturedApp
	inSave string
}

// named notes id of --exclude, and gives the text for the app of this computer that it means.
func (e *excludedApps) named(id string, installed []capturedApp) string {
	title := id
	e.names[id] = true
	for _, app := range installed {
		if app.ID == id || exactName(app) == id {
			e.names[exactName(app)] = true
			title = titleOf(app.Name, id)
		}
	}
	return title
}

func (e *excludedApps) has(id string) bool { return e.saved[id] != "" }

func (e *excludedApps) without(saved []capturedApp) []capturedApp {
	return slices.DeleteFunc(slices.Clone(saved), func(app capturedApp) bool { return e.has(app.ID) })
}

// isNamed says that --exclude names app itself.
func (e *excludedApps) isNamed(app capturedApp) bool {
	return e.names[app.ID] || e.names[exactName(app)]
}

// alsoOut notes that app left the save with the named one.
func (e *excludedApps) alsoOut(app capturedApp, named string) {
	from := leftOutEntry(app)
	e.told = append(e.told, CommandWarning{Code: warningExcludedSameApp, Driver: cmp.Or(app.Driver, app.Backend), Source: from.Source, Ref: from.Ref,
		Message: fmt.Sprintf("%s left the save too, because it is the same app as %s.", titleOf(app.Name, app.ID), named)})
}

// packageToo notes that the package of app left the save with its uninstall entry, which --exclude names.
// The package can be here, or only in the save.
func (e *excludedApps) packageToo(app capturedApp, named string) {
	in := installPlace(app)
	if in.ref == "" || e.isNamed(app) && app.SeenSource != "uninstall_list" || e.names[app.ID] || e.names[in.source+":"+in.ref] {
		return
	}
	if named = cmp.Or(named, titleOf(app.Name, exactName(app))); app.SeenSource == "uninstall_list" {
		app.SeenSource, app.seenRef = in.source, in.ref
	}
	e.alsoOut(app, named)
}

func (e *excludedApps) add(id, named string) { e.saved[id] = cmp.Or(e.saved[id], named) }

func (e *excludedApps) like(app capturedApp, inSave string) {
	e.similar = append(e.similar, similarApp{app, inSave})
}

// warnings names each app that left the save although --exclude does not name it, and each app that stays
// although it could be one that --exclude names. saved are the apps before --exclude, and kept are the
// ones that stay.
func (e *excludedApps) warnings(saved, kept []capturedApp, update *saveUpdate) (warnings []CommandWarning) {
	for _, app := range saved {
		if update == nil && e.has(app.ID) && !e.isNamed(app) { // else settle knows it
			e.alsoOut(app, e.saved[app.ID])
		}
	}
	warnings = e.told
	for i, app := range e.similar {
		same := func(other similarApp) bool { return exactName(other.capturedApp) == exactName(app.capturedApp) }
		if slices.ContainsFunc(e.similar[:i], same) {
			continue
		}
		var titles, ids []string
		for _, stays := range kept {
			if slices.ContainsFunc(e.similar, func(other similarApp) bool { return same(other) && other.inSave == stays.ID }) {
				titles, ids = append(titles, titleOf(stays.Name, stays.ID)), append(ids, excludeEscapes.Replace(stays.ID))
			}
		}
		if len(ids) == 0 {
			continue
		}
		from := leftOutEntry(app.capturedApp)
		warnings = append(warnings, CommandWarning{Code: warningUncertainMatch, Driver: cmp.Or(app.Driver, app.Backend), Source: from.Source, Ref: from.Ref,
			Message:      fmt.Sprintf("%s is left out. This has a similar name and stays in the save, because nothing proves that it is the same app: %s.", titleOf(app.Name, cmp.Or(app.detectedID, app.ID)), strings.Join(titles, ", ")),
			TerminalHint: "To leave it out too, add this to --exclude: " + strings.Join(ids, ",")})
	}
	return warnings
}

func titleOf(name, id string) string { return fmt.Sprintf("%s (%s)", cmp.Or(name, id), id) }

// hasEntryOf says that app has the uninstall entry that other is.
func (app capturedApp) hasEntryOf(other capturedApp) bool {
	own := captureFingerprintIdentity(other.Fingerprint)
	return own != "" && (captureFingerprintIdentity(app.Fingerprint) == own ||
		!app.byName && slices.ContainsFunc(app.entries, func(entry arp.Entry) bool { return entryIdentity(entry) == own }))
}

// owners are the names of those of apps that use the settings of module.
func owners(apps []placedApp, module string) (names []string) {
	for _, a := range apps {
		if a.uses[module] && !slices.Contains(names, a.label()) {
			names = append(names, a.label())
		}
	}
	return names
}

// warnings names the other apps that --exclude could mean, the settings of left-out apps that the save
// still holds, and the preferences that left it alone. results and settings are what the save holds.
func (e captureExclusion) warnings(results []CaptureModuleResult, settings []manifest.PortableSetting) (warnings []CommandWarning) {
	warnings = append(warnings, e.others...)
	saved := map[string]bool{}
	maps.Copy(saved, e.recorded)
	for _, row := range results {
		if row.FilesCaptured > 0 || row.Status == "captured" {
			saved[row.ID] = true
		}
	}
	for _, s := range settings {
		saved[s.ModuleID] = true
	}
	for _, id := range slices.Sorted(maps.Keys(e.catalog)) {
		out, users := strings.Join(owners(e.leaves, id), ", "), strings.Join(owners(e.stays, id), ", ")
		name := cmp.Or(e.catalog[id].DisplayName, id)
		if saved[id] && out != "" && !e.modules[id] {
			warnings = append(warnings, CommandWarning{Code: warningExcludedSettingsKept, ModuleID: id,
				Message: fmt.Sprintf("The save keeps the settings of %s, because this stays and uses them too: %s. To leave them out, add %s to --exclude.", name, users, id)})
		}
		if e.preferences[id] {
			warnings = append(warnings, CommandWarning{Code: warningExcludedPreferencesOut, ModuleID: id,
				Message: fmt.Sprintf("The preferences of %s left the save with %s, because Endstate cannot bring them back for %s.", name, out, users)})
		}
	}
	return warnings
}

func nothingLeft(flags CaptureFlags) *envelope.Error {
	if flags.Exclude == "" {
		return envelope.NewError(envelope.ErrCaptureFailed, "Nothing is left to save, because the earlier save left out every app of this computer.").WithRemediation("Name the apps to add with --only, then run capture again.")
	}
	return envelope.NewError(envelope.ErrCaptureFailed, "Nothing is left to save after --exclude.").WithRemediation("Leave out less, then run capture again.")
}

func matching(apps []capturedApp, match func(capturedApp) bool) (found []capturedApp) {
	for _, app := range apps {
		if match(app) {
			found = append(found, app)
		}
	}
	return found
}

// homePrograms are the programs that the catalogue knows for Home Manager.
func homePrograms(root string) ([]hmregistry.Entry, error) {
	registry, err := hmregistry.Load(filepath.Join(root, "catalog", "home-manager", "registry.jsonc"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return registry.Entries, nil
}
