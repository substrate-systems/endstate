// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/hmregistry"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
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
