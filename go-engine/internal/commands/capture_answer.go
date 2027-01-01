// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// AnswerModule names a settings module that stands for itself in an answer, not under an app.
type AnswerModule struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	SettingIDs  []string `json:"settingIds,omitempty"`
}

// nameOwners says in result which modules belong to which app, and what --exclude names and
// took out. The rows of result.AppsIncluded are those of saved, in the same order. settings
// are the preferences in the save, catalog has every module, also those of other systems, and
// names are those of exactNames.
func nameOwners(result *CaptureResult, saved []capturedApp, settings []manifest.PortableSetting, flags CaptureFlags, catalog map[string]*modules.Module, names map[string][]string) {
	keys := map[string][]string{} // the preferences of a module
	spoken := map[string]bool{}   // modules of this answer
	for _, s := range settings {
		keys[s.ModuleID], spoken[s.ModuleID] = append(keys[s.ModuleID], s.ID), true
	}
	for _, row := range result.ConfigModules {
		spoken[row.ID] = true
	}
	for _, w := range result.Warnings {
		if w.ModuleID != "" {
			spoken[w.ModuleID] = true
		}
	}
	if flags.exclusion.active() {
		catalog = flags.exclusion.catalog // a plain manifest needs no other
	}
	if flags.Exclude != "" {
		result.LeftOutModules = answerModules(flags.exclusion.modules, catalog, nil)
	}
	var words *describer
	if flags.Icons && !flags.Portable && currentValidationMode == nil {
		words = newDescriber(catalog)
	}
	alone, users := maps.Clone(spoken), newModuleUsers(catalog, settings).among(flags.owners)
	for i, app := range buildModuleMatchApps(saved) {
		row := &result.AppsIncluded[i]
		row.ExcludeID, row.ModuleIDs = excludeEscapes.Replace(exactName(saved[i])), []string{}
		row.Kind = kindOfApp(saved[i])
		words.describe(&row.About, app, saysHere(saved[i]))
		row.Names = append([]string{}, names[saved[i].detectedID]...)
		uses := users.of(app)
		for id := range uses {
			if delete(alone, id); spoken[id] {
				row.ModuleIDs = append(row.ModuleIDs, id)
			}
		}
		slices.Sort(row.ModuleIDs)
		for _, s := range settings {
			list := &row.SettingIDsByModule
			if s.AppID != row.ManifestID {
				if list = &row.KeepsSettingIDs; !(placedApp{app: app, uses: uses}).keepsPreferences(catalog[s.ModuleID]) {
					continue
				}
			}
			if *list == nil {
				*list = map[string][]string{}
			}
			(*list)[s.ModuleID] = append((*list)[s.ModuleID], s.ID)
		}
	}
	result.ModulesWithoutApp = answerModules(alone, catalog, keys)
}

func answerModules(ids map[string]bool, catalog map[string]*modules.Module, keys map[string][]string) []AnswerModule {
	list := []AnswerModule{}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		list = append(list, AnswerModule{ID: id, DisplayName: moduleName(id, catalog), SettingIDs: keys[id]})
	}
	return list
}

// exactName is the package of app on this computer with its source, by which --exclude names
// exactly this app. An app that an earlier save brought without its source has only its ID.
func exactName(app capturedApp) string {
	if entry := leftOutEntry(app); entry.Source != "" && entry.Ref != "" {
		return entry.Source + ":" + strings.TrimSpace(entry.Ref)
	}
	return cmp.Or(app.exact, app.ID)
}

// exactNames are the names of each of apps, all apps of this computer, by detected ID and as
// --exclude writes them. excludeId is one of them, and it is another one after a source failed,
// so a client knows the app by the rest. found is what discovery saw on Linux. A name of two
// apps is no name. A program without a package has the ID of the catalogue: any other ID is a
// label, which another package can have the next time.
func exactNames(apps []capturedApp, found *discovery.Result) map[string][]string {
	seen := map[string][]string{} // by the ID of the catalogue
	if found != nil {
		source := seenSources(*found)
		for _, intent := range found.Resolved {
			seen[intent.ID] = []string{"other:" + intent.ID}
			for _, evidence := range intent.Evidence {
				switch from := source[evidence.Source]; from {
				case "":
				case "nix", "nix_user":
					seen[intent.ID] = append(seen[intent.ID], from+":"+intent.ID)
				default:
					seen[intent.ID] = append(seen[intent.ID], from+":"+evidence.Ref)
				}
			}
		}
	}
	names, users := map[string][]string{}, map[string]int{}
	for _, app := range apps {
		its := append(seen[app.detectedID], exactName(app))
		for _, entry := range app.entries {
			if entry.Key != "" && !app.byName {
				its = append(its, "uninstall_list:"+entry.Key)
			}
		}
		for i := range its {
			its[i] = excludeEscapes.Replace(its[i])
		}
		slices.Sort(its)
		names[app.detectedID] = slices.Compact(its)
		for _, name := range names[app.detectedID] {
			users[name]++
		}
	}
	for id := range names {
		names[id] = slices.DeleteFunc(names[id], func(name string) bool { return users[name] > 1 })
	}
	return names
}

// seenSources are the words for the sources of evidence in found, as excludeId has them.
func seenSources(found discovery.Result) map[string]string {
	return map[string]string{(discovery.RealizerInventoryAdapter{}).ID(): "nix", (discovery.NixUserProfileAdapter{}).ID(): "nix_user",
		"flatpak": "flatpak", "snap": "snap", "rpm": rpmManager(found), "debian": string(distro.APT), "arch": string(distro.Pacman)}
}

// The value of --exclude is split at commas, so a comma in a name has another writing there.
var (
	excludeEscapes   = strings.NewReplacer("%", "%25", ",", "%2C")
	excludeUnescapes = strings.NewReplacer("%25", "%", "%2C", ",", "%2c", ",")
)

// snapMenu holds the menu entries that snapd writes, one file "<snap>_<app>.desktop" for each.
const snapMenu = "/var/lib/snapd/desktop/applications/"

// placeUnresolved says of each entry in result that discovery could not place to which package
// it belongs, and whether the save holds that package. inventory is the save's list of
// distribution packages. An entry whose package nobody knows says nothing.
func placeUnresolved(result *CaptureResult, inventory map[string][]string) {
	found := result.Discovery
	if found == nil {
		return
	}
	sources := seenSources(*found)
	seenAs := func(evidence discovery.Evidence) string { // "" for what is no package that a file can be of
		source := sources[evidence.Source]
		if source == "" || strings.HasPrefix(source, "nix") {
			return ""
		}
		return source + ":" + excludeEscapes.Replace(evidence.Ref)
	}

	held := map[string]string{} // each package that the save holds, with the name of the copy in the save
	hold := func(name, saved string) {
		held[name] = saved
		if plain, _, ok := strings.Cut(strings.TrimPrefix(name, "apt:"), ":"); ok && strings.HasPrefix(name, "apt:") {
			held["apt:"+plain] = cmp.Or(held["apt:"+plain], saved) // the owner of a file has no architecture
		}
	}
	apps := map[string]string{}
	for _, app := range result.AppsIncluded {
		apps[app.ManifestID] = app.ExcludeID
	}
	for _, intent := range found.Resolved {
		for _, evidence := range intent.Evidence {
			hold(seenAs(evidence), apps[intent.ID])
		}
	}
	for manager, names := range inventory {
		for _, name := range names {
			name = manager + ":" + excludeEscapes.Replace(name)
			hold(name, name)
		}
	}
	for _, app := range result.AppsIncluded {
		hold(app.ExcludeID, app.ExcludeID)
	}

	var files []string
	for _, entry := range found.Unresolved {
		if entry.Path != "" && !strings.HasPrefix(entry.Path, snapMenu) {
			files = append(files, entry.Path)
		}
	}
	var manager distro.Manager
	var owners map[string][]string
	if len(files) > 0 {
		host := newHostPackagesFn()
		var err error
		if manager, err = host.Manager(); err == nil {
			owners = host.Owners(manager, files)
		}
	}
	for i := range found.Unresolved {
		entry := &found.Unresolved[i]
		var packages []string
		for _, evidence := range entry.Evidence {
			if name := seenAs(evidence); name != "" {
				packages = append(packages, name)
			}
		}
		for _, owner := range owners[entry.Path] {
			packages = append(packages, string(manager)+":"+excludeEscapes.Replace(owner))
		}
		if file, ok := strings.CutPrefix(entry.Path, snapMenu); ok {
			snap, _, _ := strings.Cut(file, "_")
			packages = append(packages, "snap:"+strings.ReplaceAll(snap, "+", "_")) // of a second copy of a snap
		}
		if len(packages) == 0 {
			continue
		}
		name := packages[max(0, slices.IndexFunc(packages, func(name string) bool { return held[name] != "" }))]
		inSave := held[name] != ""
		entry.Package, entry.InSave = cmp.Or(held[name], name), &inSave
	}
}

// lostSettings are the modules with settings that are on this computer and that the save has
// not, or not all of them. What Endstate leaves out on purpose is no loss.
func lostSettings(rows []CaptureModuleResult, diagnostics []bundle.CaptureBundleDiagnostic) map[string]bool {
	lost, listed := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		listed[row.ID] = true
		switch row.Reason {
		case bundle.CaptureReasonNotReadable, bundle.CaptureReasonRequiredFileMissing, bundle.CaptureReasonUnsafeLocation, bundle.CaptureReasonTooLarge, bundle.CaptureReasonFailed,
			bundle.CaptureReasonTwoCopies, bundle.CaptureReasonBuildNotSupported:
			lost[row.ID] = true
		}
		if row.Status == "error" {
			lost[row.ID] = true
		}
	}
	for _, diagnostic := range diagnostics {
		// Without a capture ID it can be about another file with the ID of a module that was saved.
		if diagnostic.Status == bundle.CaptureBundleStatusFailed && (diagnostic.CaptureID != "" || !listed[diagnostic.ModuleID]) {
			lost[diagnostic.ModuleID] = true
		}
	}
	return lost
}

// withLosses adds to the warnings of a capture every source that failed and every module that
// lost settings, once each, because a client looks nowhere else for them. A source that is not
// installed lost nothing, and nothing is lost of a module that the person left out. A
// validation run replaces the sources and expects its exact warnings.
func withLosses(warnings []CommandWarning, reading *installedReading, flags CaptureFlags, finalization *captureConfigFinalization) []CommandWarning {
	if currentValidationMode != nil {
		return warnings
	}
	warnings = slices.DeleteFunc(warnings, func(w CommandWarning) bool {
		return w.Code == WarningCaptureSourceUnavailable && flags.sources[w.Driver] == discovery.SourceNotAvailable
	})
	named := map[string]bool{}
	for _, w := range warnings {
		switch w.Code {
		case WarningCaptureSourceUnavailable:
			named[w.Driver] = true
		case "winget_source_unavailable":
			named["winget"] = true
		case "store_source_unavailable":
			named["msstore"] = true
		}
	}
	unreadable := map[string]bool{}
	if reading.discovery != nil {
		for _, source := range reading.discovery.Sources {
			word := discoverySourceWords[source.ID]
			if source.State != discovery.SourceFailed {
				continue
			}
			w := captureSourceUnavailable(word, fmt.Sprintf("The source %s could not be read, so what it knows is missing from the save.", source.ID))
			w.Source = source.ID
			warnings, unreadable[word] = append(warnings, w), true
		}
		for _, w := range reading.discovery.Warnings {
			switch w.Code {
			case "package_catalog_unavailable", "home_manager_registry_unavailable", "ordinary_discovery_failed":
				warnings = append(warnings, CommandWarning{Code: w.Code, Message: w.Message})
			}
		}
	}
	for _, row := range scanSources(reading, flags) {
		if row.Status == string(discovery.SourceFailed) && !named[row.Source] && !unreadable[row.Source] {
			warnings = append(warnings, captureSourceUnavailable(row.Source, fmt.Sprintf("The source %s could not be read completely (%s), so apps of it can be missing from the save.", row.Source, row.Reason)))
		}
	}
	for _, app := range flags.unread {
		if flags.Only != "" {
			break // the person asked for others
		}
		warnings = append(warnings, unreadAppWarning(app))
	}
	for _, id := range slices.Sorted(maps.Keys(flags.unsaved(finalization.LostSettings))) {
		warnings = append(warnings, CommandWarning{Code: "settings_not_saved", ModuleID: id,
			Message: fmt.Sprintf("Not all settings of %s could be saved.", moduleName(id, finalization.Catalog))})
	}
	return warnings
}

// unsaved adds to lost, the modules of lostSettings, those with a file that discovery could not take.
func (flags CaptureFlags) unsaved(lost map[string]bool) map[string]bool {
	all := map[string]bool{}
	maps.Copy(all, lost)
	for _, id := range flags.linuxUnreadSettings {
		if all[id] = true; flags.exclusion.modules[id] {
			delete(all, id)
		}
	}
	return all
}

func unreadAppWarning(app place) CommandWarning {
	message := fmt.Sprintf("%s is installed, but %s could not read it, so it is missing from the save.", app.ref, app.source)
	switch path := strings.Replace(app.ref, "${home}", "~", 1); {
	case app.source == "uninstall_list":
		message = fmt.Sprintf("Windows does not let Endstate read the entry %s of the uninstall list, so its app can be missing from the save.", app.ref)
	case app.source == "other" && app.isMacApp():
		message = fmt.Sprintf("Endstate could not read the app %s, so it can be missing from the save.", path)
	case app.source == "other":
		message = fmt.Sprintf("Endstate could not read the folder %s, so apps in it can be missing from the save.", path)
	}
	return CommandWarning{Code: "capture_app_unreadable", Message: message, Driver: app.source, Ref: app.ref}
}

func moduleName(id string, catalog map[string]*modules.Module) string {
	if m := catalog[id]; m != nil {
		return cmp.Or(m.DisplayName, id)
	}
	return id // of a module that only an earlier save knows
}
