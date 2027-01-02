// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// DiagnosticInvalidFromWindows marks a desktop module that takes a value from Windows which the
// engine cannot trust.
const DiagnosticInvalidFromWindows = "invalid_from_windows"

// FromWindowsDef names a registry value that a Windows settings module saves, and what it means
// for the one desktop value of its config set.
type FromWindowsDef struct {
	// Module is the Windows settings module that saves the value.
	Module    string `json:"module"`
	Key       string `json:"key"`
	ValueName string `json:"valueName"`
	ValueType string `json:"valueType"`
	// Start is the value that Windows starts with. It does not replace a choice of the person.
	Start *int64 `json:"start"`
	// Default is what the desktop does when nobody set its key.
	Default *int64 `json:"default"`
	// Map is closed: a value without an entry does not come.
	Map []FromWindowsValue `json:"map"`
}

// FromWindowsValue gives the desktop value for one registry value.
type FromWindowsValue struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// Clone returns a definition that shares nothing with the original.
func (d *FromWindowsDef) Clone() *FromWindowsDef {
	if d == nil {
		return nil
	}
	clone := *d
	start, usual := *d.Start, *d.Default
	clone.Start, clone.Default, clone.Map = &start, &usual, slices.Clone(d.Map)
	return &clone
}

// Names reports whether d takes the value valueName of key.
func (d *FromWindowsDef) Names(key, valueName string) bool {
	return registryfile.SameKey(d.Key, key) && registryfile.SameValueName(d.ValueName, valueName)
}

// Convert gives the desktop value for a saved one, and whether that is the one that Windows
// starts with. ok is false for a value that has another type or no entry in the table.
func (d *FromWindowsDef) Convert(valueType, data string) (to int64, start, ok bool) {
	from, err := strconv.ParseInt(data, 10, 64)
	if valueType != d.ValueType || err != nil {
		return 0, false, false
	}
	at := slices.IndexFunc(d.Map, func(entry FromWindowsValue) bool { return entry.From == from })
	if at < 0 {
		return 0, false, false
	}
	return d.Map[at].To, from == *d.Start, true
}

// WindowsValue is a config set that takes a value from Windows.
type WindowsValue struct {
	From *FromWindowsDef
	// Module is the module for the system that was asked, with Set as its config set.
	Module *Module
	Set    *ConfigSetDef
}

// Generation is the one generation of the set.
func (v WindowsValue) Generation() *GenerationDef { return &v.Set.Generations[0] }

// Target is the one desktop value of the set.
func (v WindowsValue) Target() desktopsettings.Target { return *v.Generation().Restore[0].Desktop }

// WindowsValues gives the config sets of catalog that take a value from Windows on goos, in the
// order of their modules.
func WindowsValues(catalog map[string]*Module, goos string) (values []WindowsValue) {
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		mod := catalog[id]
		if config := mod.Platforms[goos].Config; config != nil && slices.ContainsFunc(config.Sets, func(set ConfigSetDef) bool { return set.FromWindows != nil }) {
			mod = ProjectModuleForPlatform(mod, goos)
		}
		if mod == nil || mod.Config == nil || mod.Platform != goos {
			continue
		}
		for i := range mod.Config.Sets {
			if set := &mod.Config.Sets[i]; set.FromWindows != nil {
				values = append(values, WindowsValue{From: set.FromWindows, Module: mod, Set: set})
			}
		}
	}
	return values
}

// validateFromWindows checks what a module says alone. refuseWindowsValues checks the rest.
func validateFromWindows(mod *Module, filePath string) error {
	if mod.Config == nil {
		return nil
	}
	for i := range mod.Config.Sets {
		set := &mod.Config.Sets[i]
		if set.FromWindows == nil {
			continue
		}
		if err := set.checkFromWindows(); err != nil {
			return validationError(mod, filePath, DiagnosticInvalidFromWindows, "config set %q: fromWindows: %v", set.ID, err)
		}
	}
	return nil
}

func (set *ConfigSetDef) checkFromWindows() error {
	from := set.FromWindows
	if from.Module == "" || from.Key == "" || from.ValueName == "" || from.Start == nil || from.Default == nil || len(from.Map) == 0 {
		return fmt.Errorf("needs module, key, valueName, valueType, start, default and map")
	}
	if from.ValueType != "REG_SZ" && from.ValueType != "REG_DWORD" {
		return fmt.Errorf("valueType %q is not REG_SZ or REG_DWORD", from.ValueType)
	}
	if len(set.Generations) != 1 || len(set.Generations[0].Restore) != 1 || set.Generations[0].Restore[0].Desktop == nil {
		return fmt.Errorf("needs exactly one generation with exactly one desktop value")
	}
	target := *set.Generations[0].Restore[0].Desktop
	admits := func(number int64) error {
		return target.Admits(desktopsettings.Value{Type: "integer", Present: true, Integer: &number})
	}
	if err := admits(*from.Default); err != nil {
		return fmt.Errorf("default: %w", err)
	}
	seen := map[int64]bool{}
	for _, entry := range from.Map {
		if seen[entry.From] {
			return fmt.Errorf("the map has %d twice", entry.From)
		}
		seen[entry.From] = true
		if err := admits(entry.To); err != nil {
			return fmt.Errorf("the map entry for %d: %w", entry.From, err)
		}
	}
	if !seen[*from.Start] {
		return fmt.Errorf("start %d has no entry in the map", *from.Start)
	}
	return nil
}

// refuseWindowsValues takes each module out of catalog that takes a registry value which its
// Windows module does not save, or which another config set takes already.
func refuseWindowsValues(catalog map[string]*Module) (diagnostics []CatalogDiagnostic) {
	var taken []WindowsValue
	for _, value := range WindowsValues(catalog, PlatformLinux) {
		from, problem := value.From, ""
		saves := catalog[from.Module]
		switch earlier := slices.IndexFunc(taken, func(other WindowsValue) bool {
			return other.From.Module == from.Module && other.From.Names(from.Key, from.ValueName)
		}); {
		case saves == nil || !saves.Capture.CapturesRegistryValue(from.Key, from.ValueName):
			problem = fmt.Sprintf("module %q does not save %s\\%s", from.Module, from.Key, from.ValueName)
		case earlier >= 0:
			problem = fmt.Sprintf("%s\\%s is taken by %q already", from.Key, from.ValueName, taken[earlier].Module.ID)
		default:
			taken = append(taken, value)
			continue
		}
		mod := catalog[value.Module.ID]
		if mod == nil {
			continue // another set of it is refused
		}
		delete(catalog, mod.ID)
		diagnostics = append(diagnostics, CatalogDiagnostic{
			Code: DiagnosticInvalidFromWindows, Severity: "error", ModuleID: mod.ID, FilePath: mod.FilePath,
			Message:           fmt.Sprintf("config module %q at %s: config set %q: fromWindows: %s, skipping", mod.ID, mod.FilePath, value.Set.ID, problem),
			InstanceDetectors: diagnosticInstanceDetectors(mod),
		})
	}
	return diagnostics
}
