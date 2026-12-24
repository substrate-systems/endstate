// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// FormerTargetsFile is the file of a catalogue that lists the former targets.
const FormerTargetsFile = "former-targets.json"

// DiagnosticInvalidFormerTarget marks what the catalogue leaves out of former-targets.json.
const DiagnosticInvalidFormerTarget = "invalid_former_target"

// FormerTarget is a target that a released module restored and that the module does not have
// any more on the systems in On. A save of that release has an entry for it.
type FormerTarget struct {
	On        []string `json:"on"`
	Type      string   `json:"type"`
	Target    string   `json:"target,omitempty"`
	Pattern   string   `json:"pattern,omitempty"`
	Key       string   `json:"key,omitempty"`
	ValueName string   `json:"valueName,omitempty"`
	// Last is the last release whose module had the target.
	Last string `json:"last,omitempty"`
	// Now is the module that has the target today, when that is another one.
	Now string `json:"now,omitempty"`

	// Module is the module that a save names.
	Module string `json:"-"`
	// Reason says to a person why a restore leaves the target alone. It is "" for a target
	// that comes back.
	Reason string `json:"-"`
	// ConfigSet names a retired config set. Such an entry has no target.
	ConfigSet string `json:"-"`
}

// Restore gives the target as a module declares one.
func (f FormerTarget) Restore() RestoreDef {
	return RestoreDef{Type: f.Type, Target: f.Target, Pattern: f.Pattern, Key: f.Key, ValueName: f.ValueName}
}

// FormerException is a former target that a restore filter does not bring back, because
// the restore itself does harm on the computer that gets it, or a config set that was retired
// for such a reason. Its target can also be a registry key below one that the module restores
// today: then only that key stays behind.
type FormerException struct {
	Module    string `json:"module"`
	Target    string `json:"target,omitempty"`
	ConfigSet string `json:"configSet,omitempty"`
	Reason    string `json:"reason"`
}

// FormerTargets is the content of former-targets.json. A person writes the exceptions and
// endstate-former-targets writes the rest.
type FormerTargets struct {
	Exceptions []FormerException         `json:"exceptions"`
	Modules    map[string][]FormerTarget `json:"modules"`
}

// ReadFormerTargets reads former-targets.json. A file that is not there holds nothing.
func ReadFormerTargets(file string) (FormerTargets, error) {
	var former FormerTargets
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return former, nil
	}
	if err != nil {
		return former, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&former); err != nil {
		return FormerTargets{}, fmt.Errorf("%s: %w", FormerTargetsFile, err)
	}
	return former, nil
}

// attachFormerTargets gives each module of catalog its former targets, and those of
// another module that it has now.
func attachFormerTargets(catalog map[string]*Module, repoRoot string) (problems []CatalogDiagnostic) {
	problem := func(id, message string) {
		problems = append(problems, CatalogDiagnostic{Code: DiagnosticInvalidFormerTarget, Severity: "error", ModuleID: id, Message: message})
	}
	former, err := ReadFormerTargets(filepath.Join(repoRoot, "catalog", FormerTargetsFile))
	if err != nil {
		problem("", err.Error())
		return problems
	}
	for _, id := range slices.Sorted(maps.Keys(former.Modules)) {
		for _, target := range former.Modules[id] {
			if err := target.Check(); err != nil {
				problem(id, fmt.Sprintf("former target of %s: %v", id, err))
				continue
			}
			target.Module = id
			for _, exception := range former.Exceptions {
				if exception.Module == id && strings.EqualFold(exception.Target, target.Target) {
					target.Reason = exception.Reason
				}
			}
			holder := id
			if target.Now != "" {
				holder = target.Now
			}
			if mod := catalog[holder]; mod != nil {
				mod.Former = append(mod.Former, target)
			}
		}
	}
	for _, exception := range former.Exceptions {
		mod := catalog[exception.Module]
		if mod == nil {
			continue
		}
		if mod.HoldsKey(exception.Target) {
			mod.LeaveOut = append(mod.LeaveOut, exception)
		}
		if exception.ConfigSet == "" {
			continue
		}
		if mod.Config != nil && slices.ContainsFunc(mod.Config.Sets, func(set ConfigSetDef) bool { return set.ID == exception.ConfigSet }) {
			problem(mod.ID, fmt.Sprintf("%s still has the config set %s", mod.ID, exception.ConfigSet))
			continue
		}
		mod.Former = append(mod.Former, FormerTarget{Module: mod.ID, ConfigSet: exception.ConfigSet, Reason: exception.Reason})
	}
	return problems
}

// HoldsKey reports whether key lies below a registry key that the module imports today and is one
// that its capture leaves out.
func (m *Module) HoldsKey(key string) bool {
	below := func(def RestoreDef) bool {
		return def.Type == "registry-import" && strings.HasPrefix(registryfile.MatchKey(key), registryfile.MatchKey(def.Target)+`\`)
	}
	if m == nil || !slices.ContainsFunc(m.HostRestores(PlatformWindows), below) {
		return false
	}
	scope, conflicts := ResolveRegistrySecretScope(m)
	return len(conflicts) == 0 && scope.ExcludesKey(key)
}

// FormerTarget gives the former target of the module on goos that restore writes, by the
// text of both. A save has the text of the module that made it.
func (m *Module) FormerTarget(goos string, restore RestoreDef) (FormerTarget, bool) {
	if m != nil {
		for _, former := range m.Former {
			if former.Module == m.ID && slices.Contains(former.On, goos) && SameTargetText(goos, former.Restore(), restore) {
				return former, true
			}
		}
	}
	return FormerTarget{}, false
}

// SameTargetText reports whether two declared targets are the same place on goos, whatever
// this computer is. It knows the spellings of a root that the catalogue uses.
func SameTargetText(goos string, a, b RestoreDef) bool {
	return TargetText(goos, a) == TargetText(goos, b)
}

// TargetText is the form in which SameTargetText compares a declared target.
func TargetText(goos string, declared RestoreDef) string {
	kind := declared.Type
	if kind != "registry-import" && kind != "registry-set" && kind != "delete-glob" {
		kind = "file" // how a file is written makes no difference
	}
	place := targetPlace(declared.Target)
	if goos != PlatformLinux || kind == "registry-import" {
		place = strings.ToLower(place)
	}
	key := strings.ToLower(strings.ReplaceAll(declared.Key, `\`, "/"))
	return strings.Join([]string{kind, place, declared.Pattern, key, strings.ToLower(declared.ValueName)}, "\x00")
}

// targetRoots are the spellings of the folders of a person, by their place in the home folder.
var targetRoots = map[string]string{
	"~": "~", "${home}": "~", "%userprofile%": "~",
	"%appdata%": "~/AppData/Roaming", "${windows.appdata}": "~/AppData/Roaming",
	"%localappdata%": "~/AppData/Local", "${windows.localappdata}": "~/AppData/Local",
	"${xdg.config}": "~/.config",
}

func targetPlace(target string) string {
	root, rest, _ := strings.Cut(strings.ReplaceAll(target, `\`, "/"), "/")
	if known, ok := targetRoots[strings.ToLower(root)]; ok {
		root = known
	}
	return strings.TrimSuffix(root+"/"+rest, "/")
}

// sharedPlaces are folders and registry keys that many apps share. No former target is one
// of them or holds one, so a setup cannot name a module to claim such a place.
var sharedPlaces = []string{
	"~/AppData/Roaming/Microsoft/Windows/Start Menu/Programs/Startup", "~/AppData/Roaming/Microsoft/Internet Explorer",
	"~/AppData/Local/Microsoft/Windows", "~/AppData/Local/Microsoft/WindowsApps", "~/AppData/Local/Packages",
	"~/AppData/Local/Programs", "~/AppData/LocalLow", "~/.config/autostart", "~/.config/systemd", "~/.local/bin",
	"~/.local/share/applications", "~/.local/state", "~/.cache", "~/.ssh", "~/.gnupg", "~/.var/app",
	"~/Documents", "~/Desktop", "~/Downloads", "~/Music", "~/Pictures", "~/Videos",
	"~/Library/Application Support", "~/Library/LaunchAgents", "~/Library/Preferences",
	"%ProgramData%/Microsoft/Windows",
	"HKCU/Software/Classes", "HKCU/Software/Microsoft/Windows/CurrentVersion", "HKCU/Software/Policies", "HKCU/Environment",
	"HKCU/Control Panel",
}

// Check refuses a former target that is no place of one app: a home folder, a folder or a
// key that many apps share, one that holds such a place, or one outside the known folders.
func (f FormerTarget) Check() error {
	if len(f.On) == 0 || slices.ContainsFunc(f.On, func(goos string) bool { return !isPlatformOS(goos) }) {
		return fmt.Errorf("%q names no system", f.Target)
	}
	declared := f.Target
	if f.Type == "registry-set" {
		if f.ValueName == "" {
			return fmt.Errorf("%q names no value", f.Key)
		}
		return nil // one named value, not what is below the key
	}
	place := targetPlace(declared)
	root, rest, _ := strings.Cut(place, "/")
	wanted := []string{"~", "%programdata%"}
	if f.Type == "registry-import" {
		wanted = []string{"hkcu"}
	}
	if !slices.Contains(wanted, strings.ToLower(root)) || rest == "" || rest == "." || path.Clean(rest) != rest || strings.HasPrefix(rest, "..") {
		return fmt.Errorf("%q is no place below a known folder", declared)
	}
	if at := strings.IndexAny(place[len(root):], "*?["); at >= 0 {
		place = path.Dir(place[:len(root)+at] + "x") // a pattern is as wide as its folder
	}
	for _, shared := range sharedPlaces {
		if strings.HasPrefix(strings.ToLower(shared)+"/", strings.ToLower(place)+"/") {
			return fmt.Errorf("%q is a place that many apps share", declared)
		}
	}
	return nil
}
