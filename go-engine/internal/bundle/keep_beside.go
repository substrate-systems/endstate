// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// savedPlaces is what restore entries of the new save write on a computer. The files and folders have
// the form of targetKey.
type savedPlaces struct {
	written    map[string]bool // the files and folders that an entry names
	cleared    map[string]bool // the folders in which an entry deletes files
	files      map[string]bool // each file that the save has for one of written
	holdsPlace map[string]bool // the folders above written and cleared
	holdsFile  map[string]bool // the folders above files

	registry savedRegistry
}

// targetKey gives one form to all spellings of a target. On Linux two names in other letters are two files.
func targetKey(target string) string {
	if runtime.GOOS == "linux" {
		return path.Clean(strings.TrimSpace(target))
	}
	return configtarget.CanonicalFilesystem(target)
}

// hostTarget gives the file or folder that target of a restore entry names on this computer.
func hostTarget(target string, instance modules.ConfigInstance) (string, error) {
	if config.IsEngineCoordinatePath(target) { // such as ${xdg.config}, which the save spells ~/.config
		return sourceHere(target), nil
	}
	expanded, err := modules.ExpandInstancePath(target, instance, modules.HostPath)
	if err != nil || !strings.HasPrefix(expanded, "~") {
		return expanded, err
	}
	if instanceWord.MatchString(target) { // the rest of expanded can be a name that the instance brought
		return inHome(expanded), nil
	}
	return expandPath(target), nil
}

// hereIn gives entries with the place that their module declares for this computer. The save spells
// it below ~/.config, and this computer can have moved that folder.
func (k *keptSettings) hereIn(entries []manifest.RestoreEntry) []manifest.RestoreEntry {
	entries = slices.Clone(entries)
	for i := range entries {
		entry := &entries[i]
		form := k.Catalog[entry.FromModule]
		if !form.IsSavedOn() {
			continue
		}
		for j, saved := range form.Restore {
			if modules.SameTargetText(form.Platform, saved, modules.RestoreDef{Type: entry.Type, Target: entry.Target}) {
				entry.Target = form.Capture.Files[j].Source
				break
			}
		}
	}
	return entries
}

func markAbove(folders map[string]bool, place string) {
	for above := path.Dir(place); !folders[above] && above != place; place, above = above, path.Dir(above) {
		folders[above] = true
	}
}

// placesOf reads what restores and the config sets of plans write. stagingRoot is the new save.
func placesOf(restores []manifest.RestoreEntry, plans []ConfigSetCapturePlan, stagingRoot string) *savedPlaces {
	s := &savedPlaces{written: map[string]bool{}, cleared: map[string]bool{}, files: map[string]bool{}, holdsPlace: map[string]bool{}, holdsFile: map[string]bool{}}
	for _, entry := range restores {
		s.add(modules.RestoreDef{Type: entry.Type, Source: entry.Source, Target: entry.Target, Key: entry.Key, ValueName: entry.ValueName}, modules.ConfigInstance{}, stagingRoot)
	}
	for _, plan := range plans {
		if plan.Generation == nil || plan.Set == nil || plan.Module == nil {
			continue
		}
		root := ConfigPayloadRoot(plan.Module.ID, CaptureID(plan.Module.ID, plan.Set.ID, plan.Instance.ID))
		for _, restore := range plan.Generation.Restore {
			if source, err := modules.ExpandInstanceTemplate(restore.Source, plan.Instance); err == nil {
				restore.Source = path.Join(root, strings.TrimPrefix(PortableSource(source), "payload/"))
			}
			s.add(restore, plan.Instance, stagingRoot)
		}
	}
	return s
}

// savedFiles gives the files that the save in stagingRoot has for source of a restore entry, as they lie
// inside of saved. An entry reads nothing of the save when local is false.
func savedFiles(source, stagingRoot string) (saved string, files []string, local bool) {
	if !isRelative(source) {
		return "", nil, false
	}
	saved, err := savedPath(stagingRoot, PortableSource(source))
	if err != nil {
		return "", nil, true
	}
	_ = filepath.WalkDir(saved, func(file string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if inside, err := filepath.Rel(saved, file); err == nil {
				files = append(files, inside)
			}
		}
		return nil
	})
	return saved, files, true
}

// withoutEmptyPlaces takes the entries of modules out of entries for which the save has no file, where one
// of others has the place. A restore would take such an entry for the settings of the module.
func withoutEmptyPlaces(entries, others []manifest.RestoreEntry, stagingRoot string) []manifest.RestoreEntry {
	empty := func(entry manifest.RestoreEntry) bool {
		_, files, local := savedFiles(entry.Source, stagingRoot)
		return local && len(files) == 0
	}
	has := map[string]bool{}
	for _, entry := range entries {
		has[entry.FromModule] = has[entry.FromModule] || !empty(entry)
	}
	claimed := claimsOf(others)
	return slices.DeleteFunc(entries, func(entry manifest.RestoreEntry) bool {
		return has[entry.FromModule] && empty(entry) && claimed.overlaps(entry)
	})
}

func (s *savedPlaces) add(restore modules.RestoreDef, instance modules.ConfigInstance, stagingRoot string) {
	saved, files, local := savedFiles(restore.Source, stagingRoot)
	if local && len(files) == 0 {
		return // the module has nothing there
	}
	switch {
	case restore.Desktop != nil:
		if file, err := config.ResolveHostEnginePath(restore.Desktop.Backing()); restore.Desktop.Backing() != "" && err == nil {
			place := targetKey(file)
			s.write(place)
			s.files[place] = true
		}
	case restore.Type == "registry-set":
		s.registry.addValue(0, restore.Key, restore.ValueName)
	case restore.Type == "registry-import":
		export, _ := os.ReadFile(saved)
		s.registry.addExport(0, restore.Target, export)
	case restore.Target != "":
		target, err := hostTarget(restore.Target, instance)
		if err != nil {
			return
		}
		place := targetKey(target)
		if restore.Type == "delete-glob" {
			s.cleared[place] = true
			markAbove(s.holdsPlace, place)
			return
		}
		s.write(place)
		for _, inside := range files {
			one := targetKey(filepath.Join(target, inside))
			s.files[one] = true
			markAbove(s.holdsFile, one)
		}
	}
}

func (s *savedPlaces) write(place string) {
	s.written[place] = true
	markAbove(s.holdsPlace, place)
}

// lies says that place, or a folder above it, is one that an entry writes or clears.
func (s *savedPlaces) lies(place string) bool {
	for {
		if s.written[place] || s.cleared[place] {
			return true
		}
		above := path.Dir(place)
		if above == place {
			return false
		}
		place = above
	}
}

// hasFile says that the save has the file at inside of the target of an entry.
func (s *savedPlaces) hasFile(target, inside string) bool {
	expanded, err := hostTarget(target, modules.ConfigInstance{})
	return err == nil && s.files[targetKey(filepath.Join(expanded, filepath.FromSlash(inside)))]
}

func (s *savedPlaces) hasKey(key string) bool { return s.registry.writer(keyAt(key)) >= 0 }

func (s *savedPlaces) hasValue(key, name string) bool {
	return s.registry.writer(valueAt(key, name)) >= 0
}

// besideRead gives what of entry, which names no module, goes into the new save beside what the modules
// that this run read write, and what gives way to them.
//
// Each file that a module has in the new save gives way, and all else stays. A restore holds back an entry
// without a module that meets a place of a module. So a folder of the person that is or holds such a place
// goes into the save in parts, and only the parts in the folder of a module wait then. What cannot be
// parted, such as a registry key above one of a module, gives way.
func (k *keptSettings) besideRead(entry manifest.RestoreEntry, now *savedPlaces) (stay, gone []manifest.RestoreEntry) {
	all := []manifest.RestoreEntry{entry}
	switch entry.Type {
	case "registry-set":
		if now.hasValue(entry.Key, entry.ValueName) {
			return nil, all
		}
		return all, nil
	case "registry-import":
		_, keyBelow := now.registry.imports.meets(keyPlace(entry.Target), `\`)
		_, valueBelow := now.registry.sets.meets(keyPlace(entry.Target), `\`)
		if keyBelow || valueBelow || now.hasKey(entry.Target) {
			return nil, all
		}
		return all, nil
	}
	target, err := hostTarget(entry.Target, modules.ConfigInstance{})
	if err != nil {
		return all, nil // a restore cannot write it either
	}
	if entry.Type == "delete-glob" {
		if place := targetKey(target); now.holdsPlace[place] || now.lies(place) {
			return nil, all
		}
		return all, nil
	}
	p := parting{k: k, entry: entry, target: target, now: now}
	p.none, p.some = k.leftOutOf(entry)
	p.part("")
	return p.stay, p.gone
}

// parting is the work of besideRead on a folder.
type parting struct {
	k      *keptSettings
	entry  manifest.RestoreEntry
	target string // on this computer
	now    *savedPlaces
	none   map[string]bool // see leftOutOf
	some   map[string]bool

	stay, gone []manifest.RestoreEntry
}

// part is besideRead for what lies at inside of the target.
func (p *parting) part(inside string) {
	k, entry, now, own := p.k, p.entry, p.now, p.entry
	if inside != "" {
		own.Target = placeNames(entry.Target, []string{inside}, 2)[0]
		own.Source = "./" + path.Join(PortableSource(entry.Source), inside)
	}
	expected := filepath.Join(p.target, filepath.FromSlash(inside))
	place := targetKey(expected)
	if now.files[place] || p.none[inside] {
		p.gone = append(p.gone, own)
		return
	}
	if inside != "" {
		// A file can have a name that no entry can say, for example one that reads as a variable.
		target, err := hostTarget(own.Target, modules.ConfigInstance{})
		if err != nil || filepath.Clean(target) != expected || !isRelative(own.Source) || PortableSource(own.Source) != path.Join(PortableSource(entry.Source), inside) {
			k.outside = append(k.outside, own)
			return
		}
	}
	if !now.holdsPlace[place] && !now.holdsFile[place] && !now.cleared[place] && !p.some[inside] {
		p.stay = append(p.stay, own)
		return
	}
	var members []fs.DirEntry
	if isRelative(entry.Source) {
		if folder, err := savedPath(k.root, PortableSource(own.Source)); err == nil {
			members, _ = os.ReadDir(folder)
		}
	}
	if len(members) == 0 {
		p.gone = append(p.gone, own)
		return
	}
	stay, gone := len(p.stay), len(p.gone)
	for _, member := range members {
		one := path.Join(inside, member.Name())
		if k.LeaveOut && k.emptied(path.Join(PortableSource(entry.Source), one)) {
			continue
		}
		p.part(one)
	}
	if len(p.stay) == stay && len(p.gone) > gone {
		p.gone = append(p.gone[:gone], own)
	}
}

// leftOutOf compares each file that the earlier save has for entry with the patterns of entry, once. It
// gives the files and folders of which nothing stays, and the folders that lose a file to a pattern of
// several names. Such a pattern can begin with the name of a folder above, so it says something else in an
// entry for a folder below that one.
func (k *keptSettings) leftOutOf(entry manifest.RestoreEntry) (none, some map[string]bool) {
	none, some = map[string]bool{}, map[string]bool{}
	if len(entry.Exclude) == 0 {
		return none, some
	}
	keep := map[string]bool{}
	_, files, _ := savedFiles(entry.Source, k.root)
	for _, file := range files {
		file = filepath.ToSlash(file)
		if file == "." {
			continue
		}
		left, several := false, false
		for _, pattern := range entry.Exclude {
			if matched, err := ConfigPathMatchesExcludeGlob(filepath.ToSlash(entry.Target), file, pattern); err == nil && matched {
				names, _ := excludeNames(pattern)
				left, several = true, several || len(names) > 1
			}
		}
		if !left {
			markAbove(keep, file)
			continue
		}
		none[file] = true
		markAbove(none, file)
		if several {
			markAbove(some, file)
		}
	}
	maps.DeleteFunc(none, func(folder string, _ bool) bool { return folder == "." || keep[folder] })
	return none, some
}

// gaveWay gives the question whether a check of the earlier save looks for something of the person that
// gave way, which is ceded.
func gaveWay(ceded []manifest.RestoreEntry) func(check manifest.VerifyEntry) bool {
	var files, keys placeSet
	values := map[registryPlace]bool{}
	for _, entry := range ceded {
		switch entry.Type {
		case "registry-set":
			values[valueAt(entry.Key, entry.ValueName)] = true
		case "registry-import":
			keys.add(keyPlace(entry.Target), `\`)
		case "delete-glob":
		default:
			files.add(FoldCase(placeOf(entry.Target)), "/")
		}
	}
	return func(check manifest.VerifyEntry) bool {
		if check.Type == "file-exists" {
			above, _ := files.meets(FoldCase(placeOf(check.Path)), "/")
			return above
		}
		if !strings.HasPrefix(check.Type, "registry-") {
			return false
		}
		above, _ := keys.meets(keyPlace(check.Path), `\`)
		return above || strings.HasPrefix(check.Type, "registry-value") && values[valueAt(check.Path, check.ValueName)]
	}
}

// again says that this run read the config set of the earlier capture anew: the same one, or the same
// version of the app.
func again(now, earlier manifest.ConfigCapture) bool {
	version := now.SourceInstance.RawVersion
	return now.CaptureID == earlier.CaptureID || now.ModuleID == earlier.ModuleID && now.ConfigSetID == earlier.ConfigSetID && version != "" && version == earlier.SourceInstance.RawVersion
}

// notHere gives the places that a capture of today of the module id reads, that the earlier save has, and
// that the new save lacks, because this run read the module and did not find them on this computer.
func (k *keptSettings) notHere(id string) (names []string) {
	files, of := map[string][]string{}, map[string]int{}
	var targets []string
	var keys []formerFile
	var replaced, named nameList
	for _, file := range slices.Concat(k.today[id], k.passed[id]) {
		if !file.taken || !k.anew[file.owner] || k.carried[id+"\n"+file.target] || k.stays[id] && file.owner == id ||
			replaced.holds(k.replaced[id], file.target) {
			continue
		}
		if k.has(file) {
			if k.places != nil && file.saved != "" {
				keys = append(keys, file)
			}
			continue
		}
		if files[file.target] == nil {
			targets = append(targets, file.target)
		}
		files[file.target], of[file.target] = append(files[file.target], file.inside), cmp.Or(file.of, 1)
	}
	for _, target := range targets {
		names = append(names, placeNames(target, files[target], of[target])...)
	}
	names = append(names, k.notInKeys(keys)...)
	for _, file := range k.inSet[id] {
		read, there := false, false
		for _, capture := range k.now {
			if again(capture, file.capture) && capture.SourceGeneration == file.capture.SourceGeneration {
				read = true
				there = there || slices.ContainsFunc(capture.PayloadManifest, func(entry manifest.PayloadManifestEntry) bool { return entry.RelativePath == file.path })
			}
		}
		if read && !there && !named.holds(names, file.name) && k.ownAt(formerFile{target: file.name, place: file.place, folder: file.folder, within: file.within, capture: &file.capture}) < 0 {
			names = append(names, file.name)
		}
	}
	return names
}

// notInKeys gives the values and keys of the exports files of the earlier save that the new save lacks. Of a
// key that it lacks it gives only the name. It asks for many places at once, because each time reads the
// exports of the new save.
func (k *keptSettings) notInKeys(files []formerFile) (names []string) {
	type written struct {
		file  int
		place registryPlace
		key   string
		name  string
	}
	var batch []written
	without := map[int]*placeSet{} // the keys that the new save lacks, by file
	look := func() {
		places := make([]registryPlace, len(batch))
		for i, one := range batch {
			places[i] = one.place
		}
		saved := k.places.registry
		saved.first = nil // the answers for a large key would stay in memory
		saved.answer(places)
		for _, one := range batch {
			gone := without[one.file]
			if gone == nil {
				gone = &placeSet{}
				without[one.file] = gone
			}
			if above, _ := gone.meets(one.place.key, `\`); above || saved.first[one.place] >= 0 {
				continue
			}
			target := strings.TrimRight(files[one.file].target, `\`)
			key := target
			// The export has the long name of the root, and the entry can have the short one.
			if inside := strings.SplitN(one.key, `\`, strings.Count(target, `\`)+2); len(inside) == strings.Count(target, `\`)+2 {
				key += `\` + inside[len(inside)-1]
			}
			if !one.place.value {
				gone.add(one.place.key, `\`)
				names = append(names, key)
			} else {
				names = append(names, key+`\`+cmp.Or(one.name, "(Default)"))
			}
		}
		batch = batch[:0]
	}
	for i, file := range files {
		export := k.instead[file.saved] // without what may not be in a save, which the report names itself
		if export == nil {
			export, _ = k.read(file.saved)
		}
		registryfile.EachWritten(export, func(key, name string, value bool) {
			if !keyHolds(file.target, key) {
				return
			}
			place := keyAt(key)
			if value {
				place = valueAt(key, name)
			}
			if batch = append(batch, written{i, place, key, name}); len(batch) >= maxGone {
				look()
			}
		})
	}
	look()
	return names
}

// has says that the new save has a file, a registry key or a registry value of the earlier one.
func (k *keptSettings) has(file formerFile) bool {
	switch {
	case k.places == nil:
		return true
	case file.kind == "registry-import":
		return k.places.registry.hasImport(file.target) || k.places.hasKey(file.target)
	case file.kind == "registry-set":
		return k.places.registry.writer(file.registryPlace()) >= 0
	}
	return k.places.hasFile(file.target, file.inside)
}

// setFile is a file of a config set of the earlier save that a capture of today can take.
type setFile struct {
	capture manifest.ConfigCapture
	path    string // in the save
	name    string // how a warning names it
	place   string // on the computer; see formerFile
	folder  string // see formerFile
	within  string // see formerFile
}

// ownPlace is a file, a registry key or a registry value that the new save has for an entry without a module.
type ownPlace struct {
	kind   string // as in formerFile
	key    string // of the registry
	value  string
	export []byte // of a registry key
	file   string // in the form of targetKey
	name   string // how a warning names it
	entry  string // how a warning names what the entry writes
}

// ownPlacesOf reads the places of entries, and gives the index of each file.
func ownPlacesOf(entries []manifest.RestoreEntry, stagingRoot string) (own []ownPlace, files map[string]int) {
	files = map[string]int{}
	for _, entry := range entries {
		name := writtenPlace(entry)
		if entry.Type == "registry-set" {
			own = append(own, ownPlace{kind: entry.Type, key: entry.Key, value: entry.ValueName, name: name, entry: name})
			continue
		}
		saved, inside, _ := savedFiles(entry.Source, stagingRoot)
		if entry.Type == "registry-import" {
			export, _ := os.ReadFile(saved)
			own = append(own, ownPlace{kind: entry.Type, key: entry.Target, export: export, name: name, entry: name})
			continue
		}
		target, err := hostTarget(entry.Target, modules.ConfigInstance{})
		if err != nil {
			continue
		}
		for _, file := range inside {
			one := ownPlace{file: targetKey(filepath.Join(target, file)), name: name, entry: name}
			if file != "." {
				one.name = placeNames(name, []string{filepath.ToSlash(file)}, 2)[0]
			}
			files[one.file] = len(own)
			own = append(own, one)
		}
	}
	return own, files
}

// ownAt gives the index in own of the first that has something of file, when own has all of it, or -1.
func (k *keptSettings) ownAt(file formerFile) int {
	if all := k.ownAll(file); len(all) > 0 {
		return all[0]
	}
	return -1
}

// ownAll gives the indexes in own of what has the place of file. Several can have a registry key together.
// It gives none when own lacks a part of what left of that key.
func (k *keptSettings) ownAll(file formerFile) (all []int) {
	if file.kind == "" {
		if at := k.ownFile(file); at >= 0 {
			all = append(all, at)
		}
		return all
	}
	places := file.gone
	if file.kind == "registry-set" {
		places = []registryPlace{file.registryPlace()}
	}
	for _, place := range places {
		at := k.ownRegistry.writer(place)
		if at < 0 {
			return nil
		}
		if len(all) == 0 || all[len(all)-1] != at {
			all = append(all, at)
		}
	}
	return all
}

func (k *keptSettings) ownFile(file formerFile) int {
	place := file.place
	if strings.Contains(place, "*") {
		return k.ownInSet(file)
	}
	if place == "" {
		target, err := hostTarget(file.target, modules.ConfigInstance{})
		if err != nil {
			return -1
		}
		place = filepath.Join(target, filepath.FromSlash(file.inside))
	}
	if at, ok := k.ownFiles[targetKey(place)]; ok {
		return at
	}
	return -1
}

// ownFolder is the folder of a config set, for the versions that a detector of its module finds.
type ownFolder struct{ folder, module, detector string }

// ownInSet is ownFile for a file of a config set whose folder has the version of the app in its name. A file
// in the folder of another version, or of none that the save names, is another file.
func (k *keptSettings) ownInSet(file formerFile) int {
	if file.capture == nil {
		return -1
	}
	at := ownFolder{file.folder, file.capture.ModuleID, file.capture.SourceInstance.DetectorID}
	files, known := k.ownInside[at]
	if !known {
		files = map[[2]string]int{}
		version := k.versionsOf(at.module, at.detector)
		for i, one := range k.own {
			inside, ok := rest(file.folder, one.file)
			if one.kind != "" || !ok {
				continue
			}
			if found, ok := version(one.file); ok {
				name := [2]string{strings.ToLower(inside), FoldCase(found)}
				if _, there := files[name]; !there {
					files[name] = i
				}
			}
		}
		if k.ownInside == nil {
			k.ownInside = map[ownFolder]map[[2]string]int{}
		}
		k.ownInside[at] = files
	}
	if i, ok := files[[2]string{strings.ToLower(file.within), FoldCase(file.capture.SourceInstance.RawVersion)}]; ok {
		return i
	}
	return -1
}

// versionsOf gives the question which version of the app the folder of a file on the computer has.
func (k *keptSettings) versionsOf(module, detector string) func(file string) (version string, ok bool) {
	type folderName struct {
		at      int
		pattern *regexp.Regexp
	}
	var names []folderName
	if m := k.Catalog[module]; m != nil && m.Config != nil {
		for _, one := range m.Config.InstanceDetectors {
			pattern, err := regexp.Compile("(?i)" + one.VersionPattern) // file can be in small letters
			if err == nil && one.ID == detector {
				names = append(names, folderName{strings.Count(placeOf(one.Glob), "/"), pattern})
			}
		}
	}
	return func(file string) (string, bool) {
		folders := strings.Split(file, "/")
		for _, name := range names {
			if name.at < len(folders) {
				found, version := name.pattern.FindStringSubmatch(folders[name.at]), name.pattern.SubexpIndex("version")
				if found == nil || version < 0 {
					return "", false
				}
				return found[version], true
			}
		}
		return "", false
	}
}

// withoutOwn takes the places of files that an entry without a module still has out of names, and marks them
// in found. Of a folder that names has as a whole, it leaves the other files.
func (k *keptSettings) withoutOwn(names []string, files []formerFile, found map[int]bool) []string {
	all, gone, of := map[string][]string{}, map[string][]string{}, map[string]int{}
	for _, file := range files {
		all[file.target], of[file.target] = append(all[file.target], file.inside), max(of[file.target], file.of)
		if holders := k.ownAll(file); len(holders) > 0 {
			for _, at := range holders {
				found[at] = true
			}
		} else {
			gone[file.target] = append(gone[file.target], file.inside)
		}
	}
	// A name that comes back for one target can be one that a later target takes out.
	type named struct {
		name string
		turn int
	}
	var later []named
	out := map[string]int{} // the last turn that takes a name out
	for i, target := range slices.Sorted(maps.Keys(all)) {
		if len(gone[target]) == len(all[target]) {
			continue
		}
		for _, name := range append(placeNames(target, all[target], of[target]), target) {
			out[name] = i + 1
		}
		for _, name := range placeNames(target, gone[target], of[target]) {
			later = append(later, named{name, i + 1})
		}
	}
	if len(out) == 0 {
		return names
	}
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return out[name] > 0 })
	for _, one := range later {
		if out[one.name] <= one.turn {
			names = append(names, one.name)
		}
	}
	return names
}

// ownLogins marks in found what a module of this engine holds back as a login.
func (k *keptSettings) ownLogins(found map[int]bool) {
	if len(k.own) == 0 {
		return
	}
	for _, m := range k.Catalog {
		if m == nil || m.Secrets == nil {
			continue
		}
		rules := rulesOf(m)
		if rules.unknown {
			continue // it says nothing about a file of this system
		}
		secrets := readSecretPatterns(rules.secrets)
		for i, one := range k.own {
			switch {
			case found[i]:
			case one.kind == "registry-set":
				found[i] = rules.scope.ExcludesValue(one.key, one.value)
			case one.kind == "registry-import":
				_, whole := rules.withoutLogins(one.key, one.export)
				found[i] = !whole
			default:
				found[i] = secrets.match(one.file) || len(rules.named) > 0 && rules.withholds(one.file)
			}
		}
	}
}

// ownReport gives the names of what found marks, and what is left of loose without the entries of which
// everything is marked.
func (k *keptSettings) ownReport(found map[int]bool) (logins, loose []string) {
	rest := map[string]bool{}
	for i, one := range k.own {
		if found[i] {
			logins = append(logins, one.name)
		}
		rest[one.entry] = rest[one.entry] || !found[i]
	}
	slices.Sort(logins)
	return slices.Compact(logins), slices.DeleteFunc(slices.Clone(k.loose), func(name string) bool {
		other, known := rest[name]
		return known && !other
	})
}
