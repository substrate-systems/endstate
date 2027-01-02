// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// EarlierSettings says what a module, or no module, has in an earlier save that a capture of today does
// not take from a computer.
type EarlierSettings struct {
	// Outside are entries that left, because their source is not a plain path in the folder of the setup. Then
	// nothing else is set.
	Outside []manifest.RestoreEntry

	ModuleID  string   // "" for what names no module
	Names     []string // the places that the save writes
	Parts     []string // the registry keys that only a part of leaves
	Emptied   []string // those of Names that are registry keys, and nothing is left of them without what may not be in a save
	Stays     bool     // the new save has them
	Unchecked bool     // no module of this engine says what may be in a save: of Names, or without them of the whole module
	NotHere   bool     // this run looked for the settings of the module, got none, and keeps the earlier ones
	Replaced  bool     // Names left because this run read something newer
	Missing   bool     // Names left because this run read the module anew, and this computer does not have them
	KeptOnly  bool     // Replaced or Missing refers to files kept for reference
	Gone      bool     // the new save has nothing of the module any more
	Login     bool     // Names can hold a login by the rules of a module, and an entry without a module keeps them
}

// saveRules is what one module of this engine takes from a computer.
type saveRules struct {
	module  *modules.Module
	places  []savedPlace
	secrets []string       // with the values of their variables
	matched secretPatterns // secrets, once they were asked for
	unknown bool           // a secret has a variable without a value: a capture takes no file then
	named   []string       // the folders in which only what a capture names is known to hold no login
	cleaned []modules.FileWithoutLogin
	scope   modules.RegistrySecretScope
	at      func(authored string) string // the spelling of a place
}

// savedPlace is a file or a folder of the computer that a capture reads or its restore writes.
type savedPlace struct {
	path    string
	source  string // the captured folder, whose name an exclude pattern can begin with
	below   string // the folder inside the captured one, for the include and exclude lists
	file    modules.CaptureFile
	exclude []string
}

var instanceWord = regexp.MustCompile(`\$\{instance\.[^}]*\}`)

// placeOf expands an authored path as far as this computer knows it. An instance can be anything here.
func placeOf(authored string) string {
	authored = instanceWord.ReplaceAllString(authored, "*")
	expanded := authored
	if !config.IsEngineCoordinatePath(authored) {
		expanded = expandPath(authored)
	} else if place, err := config.ResolveHostEnginePath(authored); err == nil {
		expanded = place
	}
	return strings.TrimRight(catalogPath(expanded), "/")
}

// inPlace is path.Join, except that a network share stays one.
func inPlace(place, inside string) string {
	if inside == "" {
		return place
	}
	return place + "/" + inside
}

func rulesOf(m *modules.Module) *saveRules {
	r := &saveRules{module: m, at: placeOf}
	r.scope, _ = modules.ResolveRegistrySecretScope(m)
	patterns := r.read(m.Secrets, m.Config)
	expanded, err := expandSecretPatterns(patterns, modules.ConfigInstance{})
	r.secrets, r.unknown = expanded, err != nil
	r.addAll(m.Capture, m.Restore, m.Config)
	return r
}

// read takes the lists of secrets that name files, for a capture of today and for a save alike. scope has
// the ones of the registry.
func (r *saveRules) read(secrets *modules.SecretsDef, config *modules.ConfigDef) (patterns []string) {
	if secrets == nil {
		return nil
	}
	var detectors []modules.InstanceDetectorDef
	if config != nil {
		detectors = config.InstanceDetectors
	}
	for _, pattern := range secrets.Files {
		patterns = append(patterns, inAnyInstance(pattern, detectors)...)
	}
	for _, folder := range secrets.UnnamedFilesIn {
		r.named = append(r.named, r.at(folder))
	}
	r.cleaned = append(r.cleaned, secrets.WithoutLogin...)
	return patterns
}

// addAll adds the places of a capture and of each config set.
func (r *saveRules) addAll(capture *modules.CaptureDef, restores []modules.RestoreDef, config *modules.ConfigDef) {
	r.add(capture, restores, nil)
	if config != nil {
		for _, set := range config.Sets {
			for _, generation := range set.Generations {
				r.add(generation.Capture, generation.Restore, config.InstanceDetectors)
			}
		}
	}
}

func (r *saveRules) add(capture *modules.CaptureDef, restores []modules.RestoreDef, detectors []modules.InstanceDetectorDef) {
	if capture == nil {
		return
	}
	for _, file := range capture.Files {
		for _, source := range sourcesOf(file, detectors, r.at) {
			r.places = append(r.places, savedPlace{path: source, source: source, file: file, exclude: capture.ExcludeGlobs})
		}
		dest := PortableSource(file.Dest)
		for _, restore := range restores {
			source := strings.TrimPrefix(PortableSource(restore.Source), "payload/")
			target := savedPlace{path: r.at(restore.Target), source: r.at(file.Source), file: file, exclude: capture.ExcludeGlobs}
			if rest, inside := below(dest, source); inside {
				target.below = rest
			} else if rest, inside := below(source, dest); inside {
				target.path = inPlace(target.path, rest)
			} else {
				continue
			}
			r.places = append(r.places, target)
		}
	}
}

const instanceRoot = "${instance.root}"

// sourcesOf puts the folders that the detectors look for in the place of the root of an instance.
func sourcesOf(file modules.CaptureFile, detectors []modules.InstanceDetectorDef, at func(string) string) (sources []string) {
	for _, detector := range detectors {
		if detector.Glob != "" && strings.HasPrefix(file.Source, instanceRoot) {
			sources = append(sources, at(detector.Glob+strings.TrimPrefix(file.Source, instanceRoot)))
		}
	}
	if len(sources) == 0 {
		sources = []string{at(file.Source)}
	}
	return sources
}

// inAnyInstance gives a secret for every instance that the detectors can find, because the save does not
// say in which folder its instance was. One without a folder to look in can be anywhere.
func inAnyInstance(secret string, detectors []modules.InstanceDetectorDef) (patterns []string) {
	if !strings.Contains(secret, instanceRoot) || len(detectors) == 0 {
		detectors = []modules.InstanceDetectorDef{{}}
	}
	for _, detector := range detectors {
		root := cmp.Or(detector.Glob, "**")
		patterns = append(patterns, instanceWord.ReplaceAllString(strings.ReplaceAll(secret, instanceRoot, root), "*"))
	}
	return patterns
}

// rest gives the part of file inside folder. A * in either stands for any name.
func rest(folder, file string) (string, bool) {
	folders, files := strings.Split(folder, "/"), strings.Split(file, "/")
	if len(files) < len(folders) {
		return "", false
	}
	for i, name := range folders {
		is := strings.ToLower(files[i])
		name = strings.ToLower(name)
		if as, _ := path.Match(name, is); name != is && !as {
			return "", false
		}
	}
	return strings.Join(files[len(folders):], "/"), true
}

// holdsBack is the one question about a login here. It asks as a capture does, but by names alone: which
// file it is on this computer, and how many names it has, says nothing about a file of a save. A * in
// file stands for a folder with a version.
func (r *saveRules) holdsBack(file string) bool {
	if r.matched == nil {
		r.matched = readSecretPatterns(r.secrets)
	}
	return r.unknown || r.matched.match(file) || strings.Contains(file, "*") && slices.ContainsFunc(r.secrets, func(pattern string) bool {
		text, _ := literalText(cleanPattern(pattern))
		_, below := rest(file, strings.TrimRight(text, "/"))
		return below
	})
}

// takes says that a capture of today can take this file of the computer. It asks what copyDirWithValidation
// and preflightConfigDirectory ask; tooLarge is their question about the size.
func (r *saveRules) takes(file string) bool {
	return !r.holdsBack(file) && slices.ContainsFunc(r.places, func(place savedPlace) bool {
		inside, ok := rest(place.path, file)
		if !ok {
			return false
		}
		if inside = path.Join(place.below, inside); inside == "" {
			return !matchesExcludeGlobs(path.Base(file), place.exclude)
		}
		return !excludedBelow(place.source, inside, place.exclude) && !isBloatDirSegment(inside) && ConfigPathIncluded(inside, place.file.IncludeGlobs)
	})
}

// withholds is holdsBack for a former place. In a folder that the module lists for this, it also holds
// what a capture of today leaves out only because it does not name it.
func (r *saveRules) withholds(file string) bool {
	return r.holdsBack(file) || slices.ContainsFunc(r.named, func(folder string) bool {
		_, inside := rest(folder, file)
		return inside
	}) && !r.takes(file)
}

// takesKey gives what a capture of today would keep of an exported registry key. whole says all of it.
func (r *saveRules) takesKey(key string, export []byte) (kept []byte, whole bool) {
	if r.module.Capture == nil || !slices.ContainsFunc(r.module.Capture.RegistryKeys, func(k modules.CaptureRegistryKey) bool { return registryfile.SameKey(k.Key, key) }) {
		return nil, false
	}
	return r.withoutLogins(key, export)
}

// readsKey says that a capture of today reads the registry key, alone or with one above it.
func (r *saveRules) readsKey(key string) bool {
	return r.module.Capture != nil && slices.ContainsFunc(r.module.Capture.RegistryKeys, func(k modules.CaptureRegistryKey) bool { return keyHolds(k.Key, key) })
}

// keyHolds says that the registry key below is above, or lies in it.
func keyHolds(above, below string) bool {
	return strings.HasPrefix(registryfile.MatchKey(below)+`\`, registryfile.MatchKey(above)+`\`)
}

// withoutLogins gives an exported registry key without what the module holds back below it. It gives an
// empty text when no key is left, because such a file writes nothing.
func (r *saveRules) withoutLogins(key string, export []byte) (kept []byte, whole bool) {
	if !r.scope.Intersects(key) {
		return export, true
	}
	kept, report, err := registryfile.FilterSecrets(export, key, r.scope)
	if err != nil {
		return nil, false
	}
	if report.KeysLeft == 0 {
		return []byte{}, false
	}
	return kept, report.Removed() == 0
}

// tooLarge says that no capture takes a file of the earlier save, whatever its module says.
func (k *keptSettings) tooLarge(name string) bool {
	info, err := os.Stat(filepath.Join(k.root, filepath.FromSlash(name)))
	return err == nil && isOversizedInstaller(name, info.Size())
}

// savedWithoutLogin says that the file of the earlier save is one that a capture of today makes of a
// withheld file. A file of an earlier version, or a changed one, is not.
func (k *keptSettings) savedWithoutLogin(rules *saveRules, place, name string) bool {
	for i, rule := range rules.cleaned {
		if inside, is := rest(placeOf(rule.File), place); is && inside == "" {
			content, err := k.read(name)
			return err == nil && isSavedWithout(&rules.cleaned[i], content)
		}
	}
	return false
}

func (r *saveRules) takesValue(key, name string) bool {
	return !r.scope.ExcludesKey(key) && !r.scope.ExcludesValue(key, name) &&
		(r.module.Capture.CapturesRegistryValue(key, name) || slices.ContainsFunc(r.module.Restore, func(e modules.RestoreDef) bool {
			return e.Type == "registry-set" && registryfile.SameKey(e.Key, key) && registryfile.SameValueName(e.ValueName, name)
		}))
}

// formerPlace gives the former target that entry of the module id writes, and the rules of the module that
// has it now. A restore of this engine brings such a place back, so nothing but a login keeps it out of
// the save. It is nil for every other place.
func (k *keptSettings) formerPlace(id string, entry manifest.RestoreEntry) (*modules.FormerTarget, *saveRules) {
	place := modules.RestoreDef{Type: entry.Type, Target: entry.Target, Pattern: entry.Pattern, Key: entry.Key, ValueName: entry.ValueName}
	for i, former := range k.former[id] {
		if former.ConfigSet != "" || !slices.Contains(former.On, k.os) || !modules.SameTargetText(k.os, former.Restore(), place) {
			continue
		}
		owner := cmp.Or(former.Now, id)
		if k.rules[owner] == nil {
			m := k.Catalog[owner]
			if m == nil {
				return nil, nil
			}
			k.rules[owner] = rulesOf(m)
		}
		return &k.former[id][i], k.rules[owner]
	}
	return nil, nil
}

// givenUp says that a restore leaves the former target alone, or that the person left out the module that
// has it now.
func (k *keptSettings) givenUp(former *modules.FormerTarget) bool {
	return former.Reason != "" || k.Excluded[former.Now]
}

// allFormer says that each entry of the module id is one that this engine knows from an earlier release.
func (k *keptSettings) allFormer(id string) bool {
	return len(k.entries[id]) > 0 && !slices.ContainsFunc(k.entries[id], func(entry manifest.RestoreEntry) bool {
		former, _ := k.formerPlace(id, entry)
		return former == nil
	}) && len(k.capturesOf(id)) == 0
}

// takesOverValue says that a registry value of the module id may be in a save of today.
func (k *keptSettings) takesOverValue(id, key, name string, rules *saveRules) bool {
	former, owner := k.formerPlace(id, manifest.RestoreEntry{Type: "registry-set", Key: key, ValueName: name})
	if former == nil {
		return rules.takesValue(key, name)
	}
	return !k.givenUp(former) && !owner.scope.ExcludesKey(key) && !owner.scope.ExcludesValue(key, name)
}

// judge compares the earlier save with what each module of this engine takes today. It changes nothing in
// the earlier save, which can be a folder of the person.
func (k *keptSettings) judge() {
	ids := map[string]bool{}
	for id := range k.roots {
		ids[id] = true
	}
	for id := range k.entries {
		ids[id] = true
	}
	for _, capture := range k.save.ConfigCaptures {
		ids[capture.ModuleID] = true
	}
	k.ids = ids
	for id := range ids {
		if k.Excluded[id] {
			continue
		}
		if id == "" {
			k.judgeRepositories(id)
			continue
		}
		m := k.Catalog[id]
		if m == nil && k.allFormer(id) {
			m = &modules.Module{ID: id} // it takes nothing of its own, and its places have the rules of others
		}
		if m == nil {
			if mod := k.KeptOnlyCatalog[id]; mod != nil && len(mod.KeptOnly) > 0 {
				k.markKeptOnly(id, mod, k.filesOf(id))
			}
			k.unchecked[id] = true
			k.judgeRepositories(id)
			continue
		}
		rules := rulesOf(m)
		k.judgeFlat(id, rules)
		for _, capture := range k.capturesOf(id) {
			if !k.judgeSet(capture, rules) {
				k.unchecked[id] = true
				k.leaveRepositories(capture)
			}
		}
	}
}

// filesOf gives the files that the earlier save has for the module id without generations.
func (k *keptSettings) filesOf(id string) map[string]bool {
	files := map[string]bool{}
	if root := k.roots[id]; root != "" {
		k.addFiles(files, root)
	}
	for _, entry := range k.entries[id] {
		if isRelative(entry.Source) {
			k.addFiles(files, PortableSource(entry.Source))
		}
	}
	return files
}

// judgeRepositories judges what no module of this engine has rules for. The one rule that holds for every
// file is the one for the folders of a version control system.
func (k *keptSettings) judgeRepositories(id string) {
	for _, name := range slices.Sorted(maps.Keys(k.filesOf(id))) {
		place, inside, _, _ := k.writes(id, "", name, &saveRules{module: &modules.Module{}})
		if place == "" {
			place = name // nothing writes it
		} else if inside != "" {
			place = placeNames(place, []string{inside}, 2)[0]
		}
		k.leaveRepository(id, name, place)
	}
	for _, capture := range k.capturesOf(id) {
		k.leaveRepositories(capture)
	}
}

// capturesOf gives the config sets of the module id in the earlier save.
func (k *keptSettings) capturesOf(id string) []manifest.ConfigCapture {
	if k.byModule == nil {
		k.byModule = map[string][]manifest.ConfigCapture{}
		for _, capture := range k.save.ConfigCaptures {
			k.byModule[capture.ModuleID] = append(k.byModule[capture.ModuleID], capture)
		}
	}
	return k.byModule[id]
}

// leaveRepositories is the same for a config set.
func (k *keptSettings) leaveRepositories(capture manifest.ConfigCapture) {
	for _, file := range capture.PayloadManifest {
		k.leaveRepository(capture.ModuleID, path.Join(capture.PayloadRoot, file.RelativePath), file.RelativePath)
	}
}

func (k *keptSettings) leaveRepository(id, name, place string) {
	if InRepositoryDir(place) {
		k.leave[name], k.looked = true, nil
		k.addOld(id, repositoryOf(place))
	}
}

func (k *keptSettings) addOld(id, name string) (added bool) {
	if k.oldNames == nil {
		k.oldNames = map[string]*nameList{}
	}
	if k.oldNames[id] == nil {
		k.oldNames[id] = &nameList{}
	}
	if k.oldNames[id].holds(k.old[id], name) {
		return false
	}
	k.old[id] = append(k.old[id], name)
	return true
}

// repositoryOf gives the first folder of a version control system in place, with what is above it.
func repositoryOf(place string) string {
	start := 0
	for i := 0; i <= len(place); i++ {
		if i < len(place) && place[i] != '/' && place[i] != '\\' {
			continue
		}
		if repositoryDirs[strings.ToLower(place[start:i])] {
			return place[:i]
		}
		start = i + 1
	}
	return place
}

func (k *keptSettings) judgeFlat(id string, rules *saveRules) {
	root, files := k.roots[id], k.filesOf(id)
	mod := rules.module
	if authored := k.KeptOnlyCatalog[id]; authored != nil {
		mod = authored
	}
	k.markKeptOnly(id, mod, files)
	for _, entry := range k.entries[id] {
		if name := entry.Key + `\` + entry.ValueName; entry.Type == "registry-set" {
			if !k.takesOverValue(id, entry.Key, entry.ValueName, rules) {
				if former, _ := k.formerPlace(id, entry); former == nil || !k.Excluded[former.Now] {
					k.old[id] = append(k.old[id], name)
					k.left[id] = append(k.left[id], formerFile{kind: entry.Type, key: entry.Key, target: name, of: 1})
				}
				k.leaveValue[id+"\n"+name] = true
			} else if former, owner := k.formerPlace(id, entry); former != nil {
				k.passed[id] = append(k.passed[id], formerFile{kind: entry.Type, key: entry.Key, target: name, owner: owner.module.ID, of: 1, taken: owner.takesValue(entry.Key, entry.ValueName)})
			} else {
				k.today[id] = append(k.today[id], formerFile{kind: entry.Type, key: entry.Key, target: name, owner: id, of: 1, taken: true})
			}
		}
	}
	all, not, keys := map[string]int{}, map[string][]string{}, map[string]bool{} // by the place that an entry writes
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if k.keptOnlyLeft[name] {
			continue
		}
		target, inside, key, by := k.writes(id, root, name, rules)
		place := inPlace(placeOf(target), inside)
		if _, keeps := slices.BinarySearch(k.keptOnlyEarlier[id], name); keeps && !rules.holdsBack(place) {
			continue // it stays, and keptOnlyChanges compares it with what this run read
		}
		all[target]++
		keys[target] = key
		was, owner := k.formerPlace(id, by)
		switch {
		case root != "" && name == path.Join(root, registryValuesFile):
			delete(all, target)
			k.judgeValues(id, name, rules)
		case target == "": // nothing writes it, and nothing reads it today
			k.old[id] = append(k.old[id], path.Base(name))
			k.leave[name] = true
		case was != nil && k.Excluded[was.Now]: // the person knows of it
			k.leave[name] = true
		case was != nil && k.givenUp(was):
			if key {
				export, _ := k.read(name)
				k.cut[id+"\n"+target] = formerFile{kind: "registry-import", target: target, gone: k.whatLeft(export, nil)}
			}
			not[target] = append(not[target], inside)
			k.leave[name] = true
		case key:
			export, err := k.read(name)
			kept, whole := rules.takesKey(target, export)
			if was != nil {
				if kept, whole = owner.withoutLogins(target, export); err == nil && len(kept) > 0 {
					k.passed[id] = append(k.passed[id], formerFile{kind: "registry-import", target: target, owner: owner.module.ID, taken: owner.readsKey(target), saved: name, gone: k.whatLeft(kept, nil)})
				}
			} else if err == nil && len(kept) > 0 {
				k.today[id] = append(k.today[id], formerFile{kind: "registry-import", target: target, owner: id, taken: true, saved: name})
			}
			if err != nil || len(kept) == 0 || !whole {
				k.cut[id+"\n"+target] = formerFile{kind: "registry-import", target: target, gone: k.whatLeft(export, kept)}
			}
			if err != nil || len(kept) == 0 {
				not[target] = append(not[target], "")
				k.leave[name] = true
				if err == nil && kept != nil {
					k.nothing[id] = append(k.nothing[id], target)
				}
			} else if !whole {
				k.parts[id] = append(k.parts[id], target)
				k.instead[name] = kept
			}
		case was != nil && !owner.withholds(place) && !InRepositoryDir(inside):
			k.passed[id] = append(k.passed[id], formerFile{target: target, inside: inside, owner: owner.module.ID, taken: owner.takes(place) && !k.tooLarge(name)})
		case k.tooLarge(name) || was != nil || !rules.takes(place) && !k.savedWithoutLogin(rules, place, name):
			not[target] = append(not[target], inside)
			k.leave[name] = true
		default:
			k.today[id] = append(k.today[id], formerFile{target: target, inside: inside, owner: id, taken: true})
		}
	}
	for _, target := range slices.Sorted(maps.Keys(not)) {
		k.old[id] = append(k.old[id], placeNames(target, not[target], all[target])...)
		for _, inside := range not[target] {
			file := formerFile{target: target, inside: inside, of: all[target]}
			if keys[target] {
				file.kind, file.gone = "registry-import", k.cut[id+"\n"+target].gone
			}
			k.left[id] = append(k.left[id], file)
		}
	}
	for i, file := range k.today[id] {
		k.today[id][i].of = cmp.Or(file.of, all[file.target])
	}
	for i, file := range k.passed[id] {
		k.passed[id][i].of = cmp.Or(file.of, all[file.target])
	}
}

// formerFile is a file, a registry key or a registry value of the earlier save, of a former target or of
// a place of today, that no rule about logins holds back.
type formerFile struct {
	kind   string // "registry-import", "registry-set", or "" for a file
	key    string // of a registry value
	target string // the place that the entry writes
	inside string // the file below it
	of     int    // the files that the earlier save has for target
	owner  string // the module that has the target today
	taken  bool   // a capture of the owner reads it
	place  string // of a file in a config set, whose target is only a name; a * is any name
	folder string // the part of place that the module names
	within string // the rest of place

	capture *manifest.ConfigCapture // the config set of place
	gone    []registryPlace         // of a registry key, what left of it; see whatLeft
	saved   string                  // of a registry key, its file in the earlier save
}

// registryPlace gives the registry value of a file of that kind.
func (f formerFile) registryPlace() registryPlace {
	return valueAt(f.key, strings.TrimPrefix(f.target, f.key+`\`))
}

// formerPlaces gives the places of former targets of the module id that the new save has neither from the
// earlier one nor from this computer, and those that it has from the earlier one although no capture of
// today reads them, so that no module says whether they can hold a login.
func (k *keptSettings) formerPlaces(id string) (lost, unread []string) {
	gone, kept, of := map[string][]string{}, map[string][]string{}, map[string]int{}
	var replaced nameList
	for _, file := range k.passed[id] {
		of[file.target] = file.of
		switch {
		case replaced.holds(k.replaced[id], file.target): // the report names it
		case k.carried[id+"\n"+file.target], k.stays[id] && !k.anew[file.owner]:
			if !file.taken {
				kept[file.target] = append(kept[file.target], file.inside)
			}
		case file.taken && (file.owner == id || k.anew[file.owner]):
		case k.ownAt(file) >= 0:
		default:
			gone[file.target] = append(gone[file.target], file.inside)
		}
	}
	names := func(files map[string][]string) (names []string) {
		for _, target := range slices.Sorted(maps.Keys(files)) {
			names = append(names, placeNames(target, files[target], of[target])...)
		}
		return names
	}
	return names(gone), names(kept)
}

// judgeValues looks at the values that a capture reads one by one. The restore entries say what a setup
// writes of them, so a value counts here only when none does.
func (k *keptSettings) judgeValues(id, name string, rules *saveRules) {
	var values []CapturedRegistryValue
	data, err := k.read(name)
	if err != nil || json.Unmarshal(data, &values) != nil {
		k.old[id] = append(k.old[id], path.Base(name))
		k.leave[name] = true
		return
	}
	kept := slices.DeleteFunc(slices.Clone(values), func(value CapturedRegistryValue) bool {
		if k.takesOverValue(id, value.Key, value.ValueName, rules) {
			return false
		}
		if place := value.Key + `\` + value.ValueName; value.Existed && k.addOld(id, place) {
			k.left[id] = append(k.left[id], formerFile{kind: "registry-set", key: value.Key, target: place, of: 1})
		}
		return true
	})
	if len(kept) == len(values) {
		return
	}
	k.leave[name] = !slices.ContainsFunc(kept, func(value CapturedRegistryValue) bool { return value.Existed })
	if k.instead[name], err = json.MarshalIndent(kept, "", "  "); err != nil {
		k.leave[name] = true
	}
}

// placeNames gives the names of files inside target, or target alone when it is all of them.
func placeNames(target string, files []string, all int) (names []string) {
	if len(files) == all {
		return []string{target}
	}
	separator := "/"
	if strings.Contains(target, `\`) {
		separator = `\`
	}
	for _, file := range files {
		if file == "" {
			names = append(names, target)
			continue
		}
		names = append(names, strings.TrimRight(target, `/\`)+separator+strings.ReplaceAll(file, "/", separator))
	}
	return names
}

// writes gives the place on the computer that a file of the save is for, and whether that is a registry
// key: the one of its restore entry, which it gives as by, else the one that the module of today reads.
func (k *keptSettings) writes(id, root, name string, rules *saveRules) (target, inside string, key bool, by manifest.RestoreEntry) {
	if k.sources == nil {
		k.sources = map[string]map[string]int{}
	}
	sources, known := k.sources[id]
	if !known {
		sources = map[string]int{}
		for i, entry := range k.entries[id] {
			source := PortableSource(entry.Source)
			if _, there := sources[source]; !there && entry.Target != "" && isRelative(entry.Source) {
				sources[source] = i
			}
		}
		k.sources[id] = sources
	}
	for folder := name; ; {
		if at, ok := sources[folder]; ok {
			by = k.entries[id][at]
			return by.Target, strings.TrimPrefix(name[len(folder):], "/"), by.Type == "registry-import", by
		}
		end := strings.LastIndex(folder, "/")
		if end < 0 {
			break
		}
		folder = folder[:end]
	}
	if rules.module.Capture == nil {
		return target, inside, key, by
	}
	short, _ := below(root, name)
	for _, file := range rules.module.Capture.Files {
		if part, ok := below(path.Base(catalogPath(file.Dest)), short); ok {
			return file.Source, part, false, by
		}
	}
	for _, registry := range rules.module.Capture.RegistryKeys {
		if path.Base(catalogPath(registry.Dest)) == short {
			return registry.Key, "", true, by
		}
	}
	return "", "", false, by
}

// judgeSet looks at a generation capture. It gives false when the module has no such generation today, or
// when it holds files back and nothing says where the ones of the save were.
func (k *keptSettings) judgeSet(capture manifest.ConfigCapture, rules *saveRules) bool {
	var generation *modules.GenerationDef
	if rules.module.Config != nil {
		for _, set := range rules.module.Config.Sets {
			for i := range set.Generations {
				if set.ID == capture.ConfigSetID && set.Generations[i].ID == capture.SourceGeneration {
					generation = &set.Generations[i]
				}
			}
		}
	}
	if generation == nil || generation.Capture == nil {
		retired := slices.ContainsFunc(rules.module.Former, func(former modules.FormerTarget) bool { return former.ConfigSet == capture.ConfigSetID })
		names := k.old
		if !retired {
			names = k.unknown
		}
		k.named[capture.PayloadRoot] = true
		for _, file := range capture.PayloadManifest {
			names[capture.ModuleID] = append(names[capture.ModuleID], file.RelativePath)
			k.leave[path.Join(capture.PayloadRoot, file.RelativePath)] = retired
		}
		return retired
	}
	detectors := slices.DeleteFunc(slices.Clone(rules.module.Config.InstanceDetectors), func(d modules.InstanceDetectorDef) bool { return d.ID != capture.SourceInstance.DetectorID })
	// Without the detector nothing says where the files were, also when the module holds nothing back.
	renamed := len(detectors) == 0 && len(rules.module.Config.InstanceDetectors) > 0
	if (len(rules.secrets) > 0 || renamed) && slices.ContainsFunc(generation.Capture.Files, func(file modules.CaptureFile) bool {
		return strings.HasPrefix(file.Source, instanceRoot) && !slices.ContainsFunc(detectors, func(d modules.InstanceDetectorDef) bool { return d.Glob != "" })
	}) {
		return false
	}
	for _, file := range capture.PayloadManifest {
		name, place, taken := file.RelativePath, "", false
		folder, within := "", ""
		if at := slices.IndexFunc(generation.Capture.DesktopValues, func(v modules.CaptureDesktopValue) bool {
			return PortableSource(v.Dest) == file.RelativePath
		}); at >= 0 {
			target := generation.Capture.DesktopValues[at].Target
			data, err := k.read(path.Join(capture.PayloadRoot, file.RelativePath))
			if err != nil && !errors.Is(err, errTooLargeToRead) {
				continue // the matter of copy
			}
			value, err := desktopsettings.Decode(data)
			taken = err == nil && target.Admits(value) == nil
		}
		for _, declared := range generation.Capture.Files {
			if taken {
				break
			}
			if inside, ok := rest(instanceWord.ReplaceAllString(PortableSource(declared.Dest), "*"), file.RelativePath); ok {
				name = path.Join(strings.TrimPrefix(strings.TrimPrefix(catalogPath(declared.Source), instanceRoot), "/"), inside)
				folder, within = sourcesOf(declared, detectors, placeOf)[0], inside
				place = inPlace(folder, inside)
				taken = !k.tooLarge(path.Join(capture.PayloadRoot, file.RelativePath)) && rules.takes(place)
				break
			}
		}
		if !taken {
			k.old[capture.ModuleID] = append(k.old[capture.ModuleID], name)
			if place != "" {
				k.left[capture.ModuleID] = append(k.left[capture.ModuleID], formerFile{target: name, place: place, folder: folder, within: within, of: 1, capture: &capture})
			}
			k.leave[path.Join(capture.PayloadRoot, file.RelativePath)] = true
			continue
		}
		k.inSet[capture.ModuleID] = append(k.inSet[capture.ModuleID], setFile{capture: capture, path: file.RelativePath, name: name, place: place, folder: folder, within: within})
	}
	return true
}

// addFiles adds the files of the earlier save under name. What cannot be read is the matter of copy.
func (k *keptSettings) addFiles(files map[string]bool, name string) {
	from, err := savedPath(k.root, name)
	if err != nil {
		return
	}
	_ = filepath.WalkDir(from, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if below, err := filepath.Rel(from, file); err == nil {
			files[path.Join(name, filepath.ToSlash(below))] = true
		}
		return nil
	})
}

// leaves says that the new save does not take over entry, because nothing of it may be in a save today.
func (k *keptSettings) leaves(id string, entry manifest.RestoreEntry) bool {
	if !k.strict(id) {
		return false
	}
	if entry.Type == "registry-set" {
		return k.leaveValue[id+"\n"+entry.Key+`\`+entry.ValueName]
	}
	return isRelative(entry.Source) && k.emptied(PortableSource(entry.Source))
}

// gone says that the new save has nothing of the module id, neither from now nor from the earlier save, and
// that no other module has its places now.
func (k *keptSettings) gone(id string) bool {
	if id == "" || k.stays[id] || k.anew[id] || len(k.replaced[id]) > 0 {
		return false
	}
	return !slices.ContainsFunc(k.entries[id], func(entry manifest.RestoreEntry) bool {
		return k.moved(id, entry) || k.carried[id+"\n"+writtenPlace(entry)]
	})
}

// maxGone is how many places of registry keys are looked for at once. Tests replace it.
var maxGone = 200_000

// whatLeft gives what the export whole of a registry key writes and its part kept does not. When a save has
// too much of this to ask for each place, it gives nothing. The report then says that the key left.
func (k *keptSettings) whatLeft(whole, kept []byte) (gone []registryPlace) {
	count := 0
	registryfile.EachWritten(whole, func(string, string, bool) { count++ })
	if k.gonePlaces += count; k.gonePlaces > maxGone {
		k.gonePlaces -= count
		return nil
	}
	var keys placeSet
	values := map[registryPlace]bool{}
	registryfile.EachWritten(kept, func(key, name string, value bool) {
		keys.add(keyPlace(key), `\`)
		if value {
			values[valueAt(key, name)] = true
		}
	})
	registryfile.EachWritten(whole, func(key, name string, value bool) {
		if value && !values[valueAt(key, name)] {
			gone = append(gone, valueAt(key, name))
		} else if _, stays := keys.meets(keyPlace(key), `\`); !value && !stays {
			gone = append(gone, keyAt(key))
		}
	})
	return gone
}

// askRegistry finds what the new save has of the registry keys and values that report asks for.
func (k *keptSettings) askRegistry() {
	values, gone := map[registryPlace]bool{}, map[registryPlace]bool{}
	ask := func(file formerFile) {
		if file.kind == "registry-set" {
			values[file.registryPlace()] = true
		}
		for _, place := range file.gone {
			gone[place] = true
		}
	}
	for _, lists := range []map[string][]formerFile{k.today, k.passed, k.left} {
		for _, files := range lists {
			for _, file := range files {
				ask(file)
			}
		}
	}
	for _, file := range k.cut {
		ask(file)
	}
	if k.places != nil {
		k.places.registry.answer(slices.Collect(maps.Keys(values)))
	}
	maps.Copy(gone, values)
	k.ownRegistry.answer(slices.Collect(maps.Keys(gone)))
}

// forgetFiles lets go of what k knows of each file. After it, k has no report.
func (k *keptSettings) forgetFiles() {
	if k != nil {
		k.places, k.own, k.ownFiles, k.ownInside, k.ownRegistry = nil, nil, nil, nil, savedRegistry{}
	}
}

// report says what of the earlier save a capture of today would not take, and where it is now. Call it
// once the new save is whole. homeOutside are the files for Home Manager that home left out.
func (k *keptSettings) report(homeOutside []manifest.RestoreEntry) (all []EarlierSettings) {
	if k == nil {
		if len(homeOutside) > 0 {
			all = append(all, EarlierSettings{Outside: homeOutside})
		}
		return all
	}
	own := map[int]bool{} // what an entry without a module still has
	k.askRegistry()
	for _, id := range slices.Sorted(maps.Keys(k.unchecked)) {
		if k.stays[id] {
			all = append(all, EarlierSettings{ModuleID: id, Stays: true, Unchecked: true})
		}
	}
	if outside := slices.Concat(k.outside, homeOutside); len(outside) > 0 {
		all = append(all, EarlierSettings{Outside: outside})
	}
	// A module that this run read has none of what this engine does not know of it any more.
	for _, id := range slices.Sorted(maps.Keys(k.unknown)) {
		if !k.stays[id] {
			k.old[id] = append(k.old[id], k.unknown[id]...)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(k.ids)) {
		lost, unread := k.formerPlaces(id)
		found := len(own)
		stays := (id == "" || k.stays[id]) && !k.strict(id)
		if k.stays[id] && k.Read[id] {
			all = append(all, EarlierSettings{ModuleID: id, Stays: true, NotHere: true})
		}
		if stays && len(lost) > 0 { // the rest of the module is still there
			all = append(all, EarlierSettings{ModuleID: id, Names: lost})
			lost = nil
		}
		old, parts, nothing, replaced := k.old[id], k.parts[id], k.nothing[id], k.replaced[id]
		if !stays {
			has := func(key string) bool {
				holders := k.ownAll(k.cut[id+"\n"+key])
				for _, at := range holders {
					own[at] = true
				}
				return len(holders) > 0
			}
			old = k.withoutOwn(old, k.left[id], own)
			parts, nothing = slices.DeleteFunc(slices.Clone(parts), has), slices.DeleteFunc(slices.Clone(nothing), has)
		}
		if len(k.own) > 0 {
			var names nameList
			replaced = k.withoutOwn(replaced, slices.DeleteFunc(slices.Concat(k.today[id], k.passed[id]), func(file formerFile) bool {
				return !names.holds(replaced, file.target)
			}), map[int]bool{})
		}
		if names := slices.Concat(old, lost); len(names)+len(parts) > 0 {
			all = append(all, EarlierSettings{ModuleID: id, Names: names, Parts: parts, Emptied: nothing, Stays: stays, Gone: len(own) == found && k.gone(id)})
		}
		if names := replaced; len(names) > 0 {
			all = append(all, EarlierSettings{ModuleID: id, Names: names, Replaced: true})
		}
		if names := k.notHere(id); len(names) > 0 {
			all = append(all, EarlierSettings{ModuleID: id, Names: names, Missing: true})
		}
		if len(unread) > 0 {
			all = append(all, EarlierSettings{ModuleID: id, Names: unread, Stays: true, Unchecked: true})
		}
	}
	k.ownLogins(own)
	logins, loose := k.ownReport(own)
	if len(loose) > 0 {
		all = slices.Insert(all, 0, EarlierSettings{Names: loose, Stays: true, Unchecked: true})
	}
	if len(logins) > 0 {
		all = slices.Insert(all, 0, EarlierSettings{Names: logins, Stays: true, Login: true})
	}
	return all
}
