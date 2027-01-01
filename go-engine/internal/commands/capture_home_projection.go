// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/hmregistry"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// Historical declarations describe prior intent; they never authorize live reads.
func projectCaptureHomeManager(home *manifest.HomeManagerConfig, flags *CaptureFlags, selection captureSelection) (*manifest.HomeManagerConfig, []CommandWarning) {
	if home == nil || captureGOOSFn() != "linux" {
		return home, nil
	}
	return limitHomeManager(home, flags, selection)
}

// limitHomeManager keeps what home says about the programs of selection, or of all
// programs when nothing is selected.
func limitHomeManager(home *manifest.HomeManagerConfig, flags *CaptureFlags, selection captureSelection) (*manifest.HomeManagerConfig, []CommandWarning) {
	omission := []CommandWarning{{Code: "historical_settings_omitted", Message: "Some previously recorded settings were omitted because they could not be scoped or bundled for this capture."}}
	if flags.Sanitize {
		return nil, nil
	}
	// The share collector processes payload files, not inline historical declarations.
	if flags.Share {
		return nil, omission
	}
	if home.Config != "" || home.Flake != "" {
		if selection.active() || len(flags.exclusion.programs) > 0 {
			return nil, omission
		}
		flags.linuxUnreadSettings = nil
		if len(flags.linuxConfigFiles) > 0 {
			flags.linuxConfigFiles = nil
			return home, []CommandWarning{{Code: "home_manager_ownership_preserved", Message: "The previously recorded settings configuration was kept; independently detected settings were not added beside it."}}
		}
		return home, nil
	}
	if home.Settings == nil {
		return nil, nil
	}
	data, err := json.Marshal(home.Settings)
	if err != nil {
		return nil, omission
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, omission
	}
	entries := map[string][]hmregistry.Entry{}
	if root := resolveRepoRootFn(); root != "" {
		if registry, err := hmregistry.Load(filepath.Join(root, "catalog", "home-manager", "registry.jsonc")); err == nil {
			for _, entry := range registry.Entries {
				entries[entry.Program] = append(entries[entry.Program], entry)
			}
		}
	}
	owners := map[string]bool{}
	excluded := func(program string) bool {
		return slices.ContainsFunc(entries[program], func(entry hmregistry.Entry) bool { return flags.exclusion.programs[entry.ID] })
	}
	keepProgram := func(program string) bool {
		keep := !selection.active()
		for _, entry := range entries[program] {
			keep = keep || slices.Contains(selection.appIDs, entry.PackageID) || slices.Contains(selection.appIDs, entry.ID) || slices.Contains(selection.moduleIDs, entry.ModuleID)
		}
		keep = keep && !excluded(program)
		if keep {
			for _, entry := range entries[program] {
				owners[entry.ID] = true
				if entry.ModuleID != "" {
					owners[entry.ModuleID] = true
					if flags.exclusion.recorded != nil {
						flags.exclusion.recorded[entry.ModuleID] = true
					}
				}
			}
		}
		return keep
	}
	omitted := len(home.Settings.Files) > 0
	programs := map[string]json.RawMessage{}
	if raw := fields["programs"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &programs); err != nil {
			return nil, omission
		}
	}
	// These two keys are fixed by HomeManagerSettings; program ownership is registry data.
	delete(fields, "files")
	delete(fields, "programs")
	for program := range fields {
		if !keepProgram(program) {
			delete(fields, program)
			omitted = omitted || !excluded(program)
		}
	}
	for program := range programs {
		if !keepProgram(program) {
			delete(programs, program)
			omitted = omitted || !excluded(program)
		}
	}
	if len(programs) > 0 {
		fields["programs"], err = json.Marshal(programs)
		if err != nil {
			return nil, omission
		}
	}
	settings := &manifest.HomeManagerSettings{}
	data, err = json.Marshal(fields)
	if err != nil {
		return nil, omission
	}
	if err := json.Unmarshal(data, settings); err != nil {
		return nil, omission
	}
	projected := &manifest.HomeManagerConfig{Settings: settings, Secrets: home.Secrets}
	// A reference to a secret does not say which program reads it.
	if selection.active() || flags.exclusion.active() {
		omitted = omitted || len(projected.Secrets) > 0
		projected.Secrets = nil
	}
	filterPlans := func(plans []bundle.SettingsFileCapturePlan) []bundle.SettingsFileCapturePlan {
		kept := make([]bundle.SettingsFileCapturePlan, 0, len(plans))
		for _, plan := range plans {
			if owners[plan.CandidateID] {
				omitted = true
				continue
			}
			kept = append(kept, plan)
		}
		return kept
	}
	flags.linuxConfigFiles = filterPlans(flags.linuxConfigFiles)
	// Home Manager places its files as links, which discovery does not take. home has them.
	flags.linuxUnreadSettings = slices.DeleteFunc(slices.Clone(flags.linuxUnreadSettings), func(module string) bool { return owners[module] })
	if len(fields) == 0 && len(projected.Secrets) == 0 {
		projected = nil
	}
	if omitted {
		return projected, omission
	}
	return projected, nil
}

// captureHomeManager gives the Home Manager part of the new save. With keeps, that is the one of the earlier
// save with the chosen programs as they are now. homeWithoutLogins looks at what is written, so its warning
// is about this save and not about a declaration that the save does not take.
func captureHomeManager(flags *CaptureFlags, r realizer.Realizer, keeps bool, earlier *manifest.HomeManagerConfig, selection captureSelection) (*manifest.HomeManagerConfig, []CommandWarning) {
	now, warnings := recoverHomeDeclaration(*flags, r)
	read := len(warnings) == 0
	if keeps && earlier != nil {
		usable, left := homeWithoutLogins(earlier)
		if usable != nil {
			home, more := keepHomeManager(earlier, now, read, flags, selection)
			home, left = homeWithoutLogins(home)
			return home, slices.Concat(warnings, more, left, droppedHomeFiles(usable, home, nil))
		}
		warnings = append(warnings, left...) // the address is that of the whole configuration
	}
	now, left := homeWithoutLogins(now)
	left = slices.DeleteFunc(left, func(w CommandWarning) bool { return hasWarning(warnings, w) }) // now can be the earlier one
	saved := savedFiles(flags, selection)
	now, files, notHere := homeWithoutSetupFiles(now, saved)
	home, more := projectCaptureHomeManager(now, flags, selection)
	usable, leftOfSave := homeWithoutLogins(onlyHomeFiles(earlier))
	for _, w := range leftOfSave {
		if !hasWarning(warnings, w) && !hasWarning(left, w) {
			left = append(left, w)
		}
	}
	addFilesOfSave(files, usable, now, saved)
	home = withHomeFiles(home, files)
	if len(notHere) > 0 {
		left = append(left, CommandWarning{Code: WarningConfigNotCarried, Message: fmt.Sprintf(
			"These files for Home Manager are left out, because this capture does not have them: %s. The setup that you applied has them.",
			namedEntries(notHere))})
	}
	return home, slices.Concat(warnings, left, droppedHomeFiles(usable, home, notHere), more)
}

// onlyHomeFiles gives the part of home that names files of a save.
func onlyHomeFiles(home *manifest.HomeManagerConfig) *manifest.HomeManagerConfig {
	files := homeSettings(home).Files
	if home == nil || home.Config == "" && len(files) == 0 {
		return nil
	}
	return &manifest.HomeManagerConfig{Config: home.Config, Settings: &manifest.HomeManagerSettings{Files: files}}
}

// addFilesOfSave adds to files those of the save that a run updates. A computer can be set up from another
// setup, so now need not have them. For a target of both, the file of now stays. A configuration or a flake
// cannot stand beside files. The bundle leaves out a source that is no plain path, and names it.
func addFilesOfSave(files map[string]string, earlier, now *manifest.HomeManagerConfig, saved func(source string) bool) {
	if now != nil && (now.Config != "" || now.Flake != "") {
		return
	}
	for target, source := range homeSettings(earlier).Files {
		_, applied := homeSettings(now).Files[target]
		if _, taken := files[target]; !applied && !taken && saved(source) {
			files[target] = source
		}
	}
}

// droppedHomeFiles names the files for Home Manager that the earlier save has and home does not. named are
// those that another warning names.
func droppedHomeFiles(earlier, home *manifest.HomeManagerConfig, named []manifest.RestoreEntry) []CommandWarning {
	if earlier == nil {
		return nil
	}
	known := map[[2]string]bool{}
	for _, entry := range named {
		known[[2]string{entry.Target, entry.Source}] = true
	}
	var dropped []manifest.RestoreEntry
	drop := func(target, source string) {
		if !known[[2]string{target, source}] {
			dropped = append(dropped, manifest.RestoreEntry{Target: target, Source: source})
		}
	}
	if earlier.Config != "" && (home == nil || home.Config != earlier.Config) {
		drop("homeManager.config", earlier.Config)
	}
	files := homeSettings(earlier).Files
	for _, target := range slices.Sorted(maps.Keys(files)) {
		if homeSettings(home).Files[target] != files[target] {
			drop(target, files[target])
		}
	}
	if len(dropped) == 0 {
		return nil
	}
	return []CommandWarning{{Code: WarningConfigNotCarried, Message: fmt.Sprintf(
		"The earlier save has these files for Home Manager, and the new save does not: %s. Keep the earlier save if you need them.",
		namedEntries(dropped))}}
}

// savedFiles says which files the save has that a run updates as a whole. The new save gets them from it.
// They belong to no program, so a run for some programs or for other people takes none.
func savedFiles(flags *CaptureFlags, selection captureSelection) func(source string) bool {
	if !flags.Update || flags.Manifest == "" || flags.Share || flags.Sanitize || flags.Portable || selection.active() || flags.exclusion.active() {
		return func(string) bool { return false }
	}
	return bundle.FilesOfSave(flags.Manifest)
}

// homeWithoutSetupFiles gives home without the settings.files that lie in the folder of its setup, and
// those of them that saved has. A capture copies no others, and a save that names a file and does not hold
// it cannot set up a computer. It keeps the reference to a config: the capture warns when the new save does
// not hold that file.
func homeWithoutSetupFiles(home *manifest.HomeManagerConfig, saved func(source string) bool) (*manifest.HomeManagerConfig, map[string]string, []manifest.RestoreEntry) {
	files := map[string]string{}
	if home == nil || home.Config != "" {
		return home, files, nil
	}
	declared := manifest.Manifest{HomeManager: home}
	declared.LeaveOutHomeSources(func(source string) bool { return !manifest.SourceLeavesBundle(source) })
	left := slices.DeleteFunc(declared.HomeOutside, func(file manifest.RestoreEntry) bool {
		if saved(file.Source) {
			files[file.Target] = file.Source
			return true
		}
		return false
	})
	return declared.HomeManager, files, left
}

// withHomeFiles gives home with files added to its settings.files.
func withHomeFiles(home *manifest.HomeManagerConfig, files map[string]string) *manifest.HomeManagerConfig {
	if len(files) == 0 {
		return home
	}
	whole := manifest.HomeManagerConfig{}
	if home != nil {
		whole = *home
	}
	settings := *homeSettings(&whole)
	settings.Files = maps.Clone(settings.Files)
	if settings.Files == nil {
		settings.Files = map[string]string{}
	}
	maps.Copy(settings.Files, files)
	whole.Settings = &settings
	return &whole
}

// keepHomeManager brings the programs of selection in an earlier save to what now has of them, and
// leaves everything else in it as it is. read says that now could be read.
func keepHomeManager(earlier, now *manifest.HomeManagerConfig, read bool, flags *CaptureFlags, selection captureSelection) (*manifest.HomeManagerConfig, []CommandWarning) {
	if captureGOOSFn() != "linux" || earlier.Settings == nil {
		return limitHomeManager(earlier, flags, captureSelection{})
	}
	kept := *earlier
	if read {
		aside := *flags // this only asks which programs are selected
		aside.exclusion.recorded = nil
		selected, _ := limitHomeManager(earlier, &aside, selection)
		var current *manifest.HomeManagerConfig
		if now != nil {
			current, _ = limitHomeManager(now, flags, selection)
		}
		settings, err := changeHomeSettings(earlier.Settings, homeSettings(selected), homeSettings(current))
		if err != nil {
			return earlier, []CommandWarning{{Code: "historical_settings_omitted", Message: "The recorded settings of the chosen apps could not be brought up to date, so the earlier save's stay."}}
		}
		kept.Settings = settings
	}
	limited, warnings := limitHomeManager(&kept, flags, captureSelection{})
	if flags.Share || flags.exclusion.active() {
		return limited, warnings
	}
	return &kept, nil // with the files and the secrets, which belong to no program
}

func homeSettings(home *manifest.HomeManagerConfig) *manifest.HomeManagerSettings {
	if home == nil || home.Settings == nil {
		return &manifest.HomeManagerSettings{}
	}
	return home.Settings
}

// modulesOfHome gives the modules of catalog with settings in home, the Home Manager part of a save. A
// configuration of the person can have settings of each program that Home Manager knows, and nobody can look
// into it, so then it gives the modules of all of these.
func modulesOfHome(home *manifest.HomeManagerConfig, catalog map[string]*modules.Module) map[string]bool {
	there := map[string]bool{}
	if home == nil {
		return there
	}
	settings, programs := homeSettings(home), map[string]json.RawMessage{}
	if data, err := json.Marshal(settings); err == nil {
		_ = json.Unmarshal(data, &programs)
	}
	registry, err := hmregistry.Load(filepath.Join(resolveRepoRootFn(), "catalog", "home-manager", "registry.jsonc"))
	if err == nil {
		for _, entry := range registry.Entries {
			_, own := programs[entry.Program]
			_, raw := settings.Programs[entry.Program]
			there[entry.ModuleID] = there[entry.ModuleID] || own || raw || home.Config != "" || home.Flake != ""
		}
	}
	for id, m := range catalog {
		if m.Capture == nil {
			continue
		}
		for _, file := range m.Capture.Files {
			place := modules.TargetPlace(file.Source)
			for target := range settings.Files {
				at := modules.TargetPlace("~/" + strings.TrimPrefix(target, "~/"))
				there[id] = there[id] || at == place || strings.HasPrefix(at, place+"/")
			}
		}
	}
	return there
}

// changeHomeSettings takes the programs of out from settings, and then adds those of in.
func changeHomeSettings(settings, out, in *manifest.HomeManagerSettings) (*manifest.HomeManagerSettings, error) {
	var fields, gone, added map[string]json.RawMessage
	for from, to := range map[*manifest.HomeManagerSettings]*map[string]json.RawMessage{settings: &fields, out: &gone, in: &added} {
		data, err := json.Marshal(from)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, to); err != nil {
			return nil, err
		}
	}
	for key := range gone {
		if key != "programs" {
			delete(fields, key)
		}
	}
	delete(added, "programs")
	maps.Copy(fields, added)
	delete(fields, "programs")
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	changed := &manifest.HomeManagerSettings{}
	if err := json.Unmarshal(data, changed); err != nil {
		return nil, err
	}
	programs := map[string]any{}
	maps.Copy(programs, settings.Programs)
	maps.DeleteFunc(programs, func(name string, _ any) bool { _, is := out.Programs[name]; return is })
	maps.Copy(programs, in.Programs)
	if len(programs) > 0 {
		changed.Programs = programs
	}
	return changed, nil
}
