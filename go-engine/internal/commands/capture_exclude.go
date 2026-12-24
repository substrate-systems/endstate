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

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/hmregistry"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

const (
	warningExcludedSettingsKept   = "excluded_settings_kept"
	warningExcludedPreferencesOut = "excluded_preferences_left_out"
)

// captureExclusion is what --exclude takes out of one capture. The capture looks at the
// whole computer, as it does without the option.
type captureExclusion struct {
	apps          []capturedApp   // no longer in the save
	leaves, stays []placedApp     // with the distribution packages
	modules       map[string]bool // whose settings leave, by module ID
	programs      map[string]bool // of Home Manager, by registry entry ID
	recorded      map[string]bool // modules of recorded Home Manager settings that stay
	preferences   map[string]bool // modules of preferences that left with their app alone
	catalog       map[string]*modules.Module
}

// active says that this run leaves something out.
func (e captureExclusion) active() bool { return e.catalog != nil }

// names says that the run leaves out app, as this computer has it.
func (e captureExclusion) names(app capturedApp) bool {
	return slices.ContainsFunc(e.apps, func(out capturedApp) bool { return out.detectedID != "" && out.detectedID == app.detectedID }) ||
		slices.ContainsFunc(e.leaves, func(out placedApp) bool { return out.app.ID == app.detectedID })
}

// partial says that the save lists less than the computer has, so that another
// computer never removes an app because of it.
func (e captureExclusion) partial() bool {
	return len(e.apps) > 0 || slices.ContainsFunc(e.leaves, func(a placedApp) bool { return len(a.packages) > 0 })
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
	return m != nil && (portable.Packaged(m, a.app, captureGOOSFn()) || slices.ContainsFunc(a.packages, func(id string) bool { return slices.Contains(m.SourceIdentities(), id) }))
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
	leaving := map[string]bool{} // IDs of saved
	for _, id := range named.appIDs {
		id = excludeUnescapes.Replace(id)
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
			// --update can keep an app under the ID of the earlier capture.
			apps = matching(saved, func(app capturedApp) bool { return app.detectedID == id })
		}
		for _, app := range apps {
			leaving[app.ID] = true
		}
		out.apps = append(out.apps, apps...)
		if len(apps)+len(its) == 0 {
			apps = matching(detected, withID)
		}
		update.decide(apps)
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

	together := update.leaveTogether(leaving, saved)
	out.apps, out.leaves = append(out.apps, together...), append(out.leaves, place(together)...)
	kept := slices.DeleteFunc(slices.Clone(saved), func(app capturedApp) bool { return leaving[app.ID] })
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

// owners are the names of those of apps that use the settings of module.
func owners(apps []placedApp, module string) (names []string) {
	for _, a := range apps {
		if a.uses[module] && !slices.Contains(names, a.label()) {
			names = append(names, a.label())
		}
	}
	return names
}

// warnings names the settings of left-out apps that the save still holds, and the
// preferences that left it alone. results and settings are what the save holds.
func (e captureExclusion) warnings(results []CaptureModuleResult, settings []manifest.PortableSetting) (warnings []CommandWarning) {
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
