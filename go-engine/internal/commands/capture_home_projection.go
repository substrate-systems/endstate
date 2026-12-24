// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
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
	if selection.active() || flags.Exclude != "" {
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
	if len(fields) == 0 && len(projected.Secrets) == 0 {
		projected = nil
	}
	if omitted {
		return projected, omission
	}
	return projected, nil
}
