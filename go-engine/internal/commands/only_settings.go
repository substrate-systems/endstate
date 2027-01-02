// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// WarningOnlySettingsLeftOut names saved settings that --only left out and that are
// not simply those of an app that the person left out.
const WarningOnlySettingsLeftOut = "only_settings_left_out"

// onlyRequest is what limitToOnly needs to know. goos and catalog are the system and
// the catalogue of the placement. whole is a catalogue to use for the settings when
// the placement has read none.
type onlyRequest struct {
	ids            string // the value of --only
	filter         string // the value of --restore-filter
	prune, ask     bool
	goos, choices  string
	catalog, whole map[string]*modules.Module // that of the placement, and the whole one when the command has read it
	saved          []string                   // the modules with settings in the whole file
	runs           []manifest.RestoreEntry    // what a run without --only restores
	// owners gives the owners that the restore filter uses, for a catalogue. Without it an
	// entry belongs to the module that it names, as for another computer.
	owners func(map[string]*modules.Module) *restoreEntryOwners
}

// onlySettings is what a run restores that does not take everything: with --only, or while settings wait for an answer.
type onlySettings struct {
	skipScope *manifest.Manifest    // the complete setup for choices that hold shared installs
	modules   map[string]bool       // ask takes, which knows the others too
	all       bool                  // without --only
	named     map[string]bool       // the modules that --only names itself
	held      map[string]waitingFor // see holdBack
	own       bool                  // the setup's own part, which the reserved word of the filter names
	left      map[string]bool       // the rows of the file that --only leaves out
	waiting   map[string]bool       // the modules whose captured sets need an app that --only leaves out
	catalog   map[string]*modules.Module
	owners    *restoreEntryOwners // nil for another computer
	warnings  []CommandWarning
}

func (chosen *onlySettings) choicesScope() *manifest.Manifest {
	if chosen == nil {
		return nil
	}
	return chosen.skipScope
}

// takes reports whether the run brings the settings of a module.
func (chosen *onlySettings) takes(module string) bool {
	if chosen == nil {
		return true
	}
	_, held := chosen.held[module]
	return !held && (chosen.all || chosen.modules[module])
}

// holdBack leaves out the settings that wait for an answer, from hostPlacement.waitingSettings, and gives what the run
// restores then: nil is still everything. A module that --only names itself comes without an answer, and leaves waiting.
// With --only a warning says what does not come. entries belong to modules as owners and catalog say.
func (chosen *onlySettings) holdBack(waiting map[string]waitingFor, catalog map[string]*modules.Module, owners func(map[string]*modules.Module) *restoreEntryOwners) *onlySettings {
	if chosen != nil {
		maps.DeleteFunc(waiting, func(id string, _ waitingFor) bool { return chosen.named[id] || !chosen.modules[id] })
	}
	if len(waiting) == 0 {
		return chosen
	}
	if chosen == nil {
		chosen = &onlySettings{all: true, own: true, held: waiting, catalog: catalog}
		if owners != nil {
			chosen.owners = owners(catalog)
		}
		return chosen
	}
	chosen.held = waiting
	for _, id := range slices.Sorted(maps.Keys(waiting)) {
		why, hint := "because nobody has said yet that %s is this app. ", "Answer the question of the app with --choices. "
		switch waiting[id].reason {
		case modules.ReasonExcluded:
			why, hint = "because the choices leave out %s. ", ""
		case modules.ReasonUnknownChoice:
			why = "because the choices name an app for %s that Endstate does not offer. "
		}
		chosen.warn(id, fmt.Sprintf("This run does not bring the settings of %s, "+why, moduleLabel(chosen.catalog, id), waiting[id].app)+staysInSetup,
			hint+"To bring the settings without the app, add "+id+" to --only.")
	}
	return chosen
}

// heldBack says of each module that holdBack left out why its settings do not come.
func (chosen *onlySettings) heldBack() map[string]CommandWarning {
	said := map[string]CommandWarning{}
	if chosen == nil {
		return said
	}
	for id, row := range chosen.held {
		code, message := answerNeeded, fmt.Sprintf("These settings come only when somebody says which app takes the place of %s here.", row.app)
		if !row.isAsked() {
			code, message = row.reason, fmt.Sprintf("These settings do not come, because the choices leave out %s.", row.app)
		}
		said[id] = CommandWarning{Code: code, ModuleID: id, Message: message}
	}
	return said
}

// answerNeeded is the reason for the settings of an app that has a question.
const answerNeeded = "answer_needed"

// names gives the module that entry belongs to, and the one that an older save has for it.
// It is empty for an entry of the setup's own part.
func (chosen onlySettings) names(entry manifest.RestoreEntry) []string {
	if chosen.owners != nil {
		return chosen.owners.names(entry)
	}
	if id := resolveRestoreEntryModule(entry, chosen.catalog); id != "" {
		return []string{id}
	}
	return nil
}

// owns reports whether entry belongs to a chosen module, or to the setup's own part when
// that is chosen.
func (chosen onlySettings) owns(entry manifest.RestoreEntry) bool {
	if _, held := chosen.held[modules.CurrentID(entry.FromModule)]; held {
		return false
	}
	if ids := chosen.names(entry); len(ids) > 0 {
		return slices.ContainsFunc(ids, chosen.takes)
	}
	return chosen.own
}

// waitsFor reports whether the captured sets of a module need an app that --only leaves
// out. The run then writes none of them, whether or not the app is installed.
func (chosen *onlySettings) waitsFor(module string) bool {
	return chosen != nil && chosen.waiting[module]
}

// entries are those of all that the run owns. It only takes entries away,
// so what a restore filter left out stays out, and sets the registry keys to leave alone.
func (chosen onlySettings) entries(all []manifest.RestoreEntry) (some []manifest.RestoreEntry) {
	for _, entry := range all {
		if chosen.owns(entry) {
			if chosen.owners != nil {
				entry = chosen.owners.leavingOut(entry)
			}
			some = append(some, entry)
		}
	}
	return some
}

// limitToOnly returns mf with only what the rows named by --only stand for: their
// apps, their packages in the source inventory and their settings. The IDs are those
// that a run without --only lists, or modules of the file, whose settings then come
// without an app. An ID stands for every app with exactly this ID, so an app whose ID
// --only cannot name is an error. The inventory is resolved with the same catalogue and
// choices as the placement that follows, so both see the same rows. It leaves mf as it is.
func limitToOnly(mf *manifest.Manifest, r onlyRequest) (*manifest.Manifest, onlySettings, *envelope.Error) {
	chosen := onlySettings{skipScope: mf, modules: map[string]bool{}, named: map[string]bool{}, left: map[string]bool{}, waiting: map[string]bool{}, catalog: r.catalog}
	ids, err := onlyIDs(r.ids, r.prune)
	if err != nil {
		return nil, chosen, err
	}
	for i, app := range mf.Apps {
		if app.ID == "" || strings.TrimSpace(app.ID) != app.ID || strings.Contains(app.ID, ",") {
			return nil, chosen, envelope.NewError(
				envelope.ErrManifestValidationError,
				fmt.Sprintf("--only cannot name app entry %d of the manifest, whose id is %q", i+1, app.ID)).
				WithRemediation("Give each app of the manifest an id without a comma and without spaces around it, or run without --only.")
		}
	}
	limited := *mf
	limited.SourceInventory = nil
	var unknown []string
	limited.Apps, unknown = filterAppsByOnly(mf.Apps, ids)
	var rows map[string]string
	unresolved := false
	if r.goos != "" && len(mf.SourceInventory) > 0 {
		unresolved = len(r.catalog) == 0
		prefs, err := hostPreferences(mf, r.goos, r.ask, r.catalog, r.choices, func(CommandWarning) {})
		if err != nil {
			return nil, chosen, err
		}
		rows = modules.ResolveWithPreferences(r.catalog, mf.Apps, mf.SourceInventory, r.goos, prefs).Rows
		limited.SourceInventory = map[string][]string{}
		for manager, names := range mf.SourceInventory {
			for _, name := range names {
				id, listed := rows[modules.InventoryIdentity(manager, name)]
				if listed && slices.Contains(ids, id) {
					limited.SourceInventory[manager] = append(limited.SourceInventory[manager], name)
					unknown = slices.DeleteFunc(unknown, func(u string) bool { return u == id })
				}
			}
		}
	}

	saved := slices.Concat(r.saved, mf.DroppedModules)
	if chosen.catalog == nil {
		chosen.catalog = r.whole
	}
	if chosen.catalog == nil && len(saved)+len(mf.Restore) > 0 {
		chosen.catalog = hostCatalog(nil, resolveRepoRootFn())
	}
	if r.owners != nil {
		chosen.owners = r.owners(chosen.catalog)
	}
	for _, entry := range mf.Restore {
		saved = append(append(saved, resolveRestoreEntryModule(entry, chosen.catalog)), chosen.names(entry)...)
	}
	for _, s := range mf.Settings {
		saved = append(saved, s.ModuleID)
	}
	unknown = slices.DeleteFunc(unknown, func(id string) bool {
		if !slices.Contains(saved, id) {
			if id = modules.CurrentID(id); !slices.Contains(saved, id) {
				return false
			}
		}
		chosen.modules[id], chosen.named[id] = true, true
		return true
	})
	if len(unknown) > 0 {
		if unresolved {
			return nil, chosen, catalogUnavailableError(r.goos, resolveRepoRootFn())
		}
		return nil, chosen, envelope.NewError(
			envelope.ErrManifestValidationError,
			fmt.Sprintf("--only references app ids not found in the manifest: %s", strings.Join(unknown, ", "))).
			WithRemediation("Check spelling. The ids are those of the rows that the same command lists without --only, or of modules with settings in the file.")
	}

	for _, app := range mf.Apps {
		chosen.left[app.ID] = !slices.Contains(ids, app.ID)
	}
	for _, id := range rows {
		chosen.left[id] = !slices.Contains(ids, id)
	}
	limited.Settings = nil
	for _, s := range mf.Settings {
		if slices.Contains(ids, s.AppID) || chosen.modules[s.ModuleID] {
			limited.Settings = append(limited.Settings, s)
		}
	}
	owned := modulesOfRows(mf, chosen.catalog, rows)
	for id, owners := range owned {
		if slices.ContainsFunc(owners, func(row string) bool { return slices.Contains(ids, row) }) {
			chosen.modules[id] = true
		} else {
			chosen.waiting[id] = chosen.catalog[id].FoundByPackageOnly()
		}
	}
	// Settings of no app and the setup's own part have no row, so a client that lists rows
	// can name them only with --restore-filter. There they are asked for as plainly as in --only.
	filter := parseConfigRestoreFilter(r.filter)
	if len(filter) > 0 {
		_, chosen.own = filter[manifestEntriesWord]
		for _, id := range saved {
			if id != "" && len(owned[id]) == 0 && configRestoreFilterIncludes(filter, id) {
				chosen.modules[id] = true
			}
		}
	}
	chosen.leftOut(mf, r.runs, owned, len(filter) > 0)
	if !chosen.own {
		limited.HomeManager, limited.HomeOutside, limited.DroppedChecks = nil, nil, false
	}
	if mf.DroppedConfig { // the answer names these
		limited.DroppedModules = slices.DeleteFunc(slices.Clone(mf.DroppedModules), func(id string) bool { return !chosen.modules[id] })
	}
	return &limited, chosen, nil
}

// warn adds a warning. message is for everybody and names no option; hint is for a person at a
// terminal.
func (chosen *onlySettings) warn(module, message, hint string) {
	chosen.warnings = append(chosen.warnings, CommandWarning{Code: WarningOnlySettingsLeftOut, ModuleID: module, Message: message, TerminalHint: hint})
}

// leftOut warns about the settings that a run without --only restores from the
// entries runs and from the config sets, and that no app of the file owns, and about the
// setup's own part. With a filter, the filter leaves that part out and says so.
func (chosen *onlySettings) leftOut(mf *manifest.Manifest, runs []manifest.RestoreEntry, owned map[string][]string, filtered bool) {
	var ids []string
	nobody, held := 0, 0
	for _, entry := range runs {
		names := chosen.names(entry)
		switch {
		case len(names) > 0:
			if !slices.ContainsFunc(names, func(id string) bool { return chosen.modules[id] || len(owned[id]) > 0 }) {
				ids = append(ids, names[0])
			}
		case chosen.owners == nil || chosen.owners.withheld(entry) == nil && !chosen.owners.lacks(entry):
			nobody++
			if chosen.owners == nil || chosen.owners.stays(entry) {
				held++
			}
		}
	}
	if !filtered && chosen.owners != nil {
		chosen.warnings = append(chosen.warnings, chosen.owners.withheldWarnings(WarningOnlySettingsLeftOut, runs, mf.ConfigCaptures, false, chosen.owns,
			func(id string) bool { return chosen.modules[id] })...)
	}
	for _, set := range mf.ConfigCaptures {
		ids = append(ids, set.ModuleID)
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if id != "" && !chosen.modules[id] && len(owned[id]) == 0 {
			chosen.warn(id, fmt.Sprintf("This run does not bring the settings of %s, because it takes only a part of the setup, and no app in the setup is known to use them. ", moduleLabel(chosen.catalog, id))+staysInSetup,
				"Add "+id+" to --only to bring them too.")
		}
	}
	if chosen.own || filtered {
		return
	}
	bring := "Name " + manifestEntriesWord + " in --restore-filter, beside the modules that you want, to bring %s too."
	if nobody > 0 {
		chosen.warn("", fmt.Sprintf("This run does not bring %d other %s in the setup, because it takes only a part of the setup, and Endstate does not know which app %s to.",
			nobody, plural(nobody, "setting", "settings"), plural(nobody, "it belongs", "they belong"))+whatStays(nobody, held),
			fmt.Sprintf(bring, plural(nobody, "it", "them")))
	}
	if mf.HomeManager != nil {
		chosen.warn("", "This run does not bring the Home Manager configuration in the setup, because it takes only a part of the setup. It stays in the setup.",
			fmt.Sprintf(bring, "it"))
	}
}

// modulesOfRows lists for each module the rows of mf whose settings it holds: its apps,
// the packages of its source inventory by the row that packages gives them, and each app
// of which it has only a preference. Only the best ones of moduleUsers.holds count.
func modulesOfRows(mf *manifest.Manifest, catalog map[string]*modules.Module, packages map[string]string) map[string][]string {
	users, owned, rows := newModuleUsers(catalog, mf.Settings).withPublishers(resolveRepoRootFn()).among(ownersInSave(mf)), map[string][]string{}, map[string]bool{}
	listed := map[[2]string]bool{} // module and row
	best := map[string]arp.Judgement{}
	add := func(app manifest.App, identities ...string) {
		rows[app.ID] = true
		for id := range users.of(app, identities...) {
			is := users.holds(app, id)
			if is < best[id] {
				continue
			} else if is > best[id] {
				for _, row := range owned[id] {
					delete(listed, [2]string{id, row})
				}
				best[id], owned[id] = is, nil
			}
			if pair := [2]string{id, app.ID}; !listed[pair] {
				listed[pair] = true
				owned[id] = append(owned[id], app.ID)
			}
		}
	}
	for _, app := range mf.Apps {
		add(app)
	}
	for _, identity := range slices.Sorted(maps.Keys(packages)) {
		source, name, _ := strings.Cut(identity, ":")
		if source == "uninstall_list" { // no package, and the key is no name
			rows[packages[identity]] = true
			continue
		}
		add(manifest.App{ID: packages[identity], DisplayName: name}, identity)
	}
	for _, s := range mf.Settings {
		if !rows[s.AppID] {
			add(manifest.App{ID: s.AppID})
		}
	}
	return owned
}

// moduleLabel is the name of a module for a person, or its ID without the catalogue.
func moduleLabel(catalog map[string]*modules.Module, id string) string {
	if m := catalog[id]; m != nil {
		return strings.TrimSpace(resolveModuleDisplayName(m))
	}
	return id
}
