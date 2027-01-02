// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// KeptSettings says which settings of an earlier save a new one takes over as they are. It takes over
// every module that this run got no settings of, except those of Excluded.
type KeptSettings struct {
	// Save is the earlier save: a bundle, or a manifest with its files beside it.
	Save string
	// Catalog has the modules for this system. It says which module a check without a name is of.
	Catalog map[string]*modules.Module
	// KeptOnlyCatalog also knows the kept-only files of modules from other systems.
	KeptOnlyCatalog map[string]*modules.Module
	// Read are the modules whose settings this run looks for on the computer. What it finds replaces that
	// of the earlier save. A module of which it finds nothing stays, as far as LeaveOut lets it.
	Read map[string]bool
	// Excluded are the modules that the person left out. The answer says nothing of them.
	Excluded map[string]bool
	// LeaveOut takes over of a module only what a capture of today can take too. What names no module is
	// from the person, and stays.
	LeaveOut bool
}

// keptSettings is an earlier save whose settings go into a new one.
type keptSettings struct {
	KeptSettings
	save            *manifest.Manifest
	root            string // the folder with its files
	extract         bool
	os              string
	stays           map[string]bool // the modules that the new save takes over
	omitKeptOnly    func(string) bool
	keptOnlyLeft    map[string]bool
	keptOnlyEarlier map[string][]string

	roots   map[string]string                  // the folder of each module without generations
	entries map[string][]manifest.RestoreEntry // by module, and "" for those of none
	outside []manifest.RestoreEntry            // what reads a file of the computer, which no save has

	// What judge found: what of each module a capture of today does not take, the modules that it could
	// not judge, the files and the registry values that LeaveOut does not take over, and the files that
	// it takes over in part.
	ids        map[string]bool // the modules of the earlier save
	old        map[string][]string
	parts      map[string][]string // the registry keys that only a part of leaves
	unknown    map[string][]string // the files of config sets that the module does not have
	unchecked  map[string]bool
	leave      map[string]bool
	leaveValue map[string]bool
	instead    map[string][]byte
	loose      []string // what the new save took over that names no module

	former  map[string][]modules.FormerTarget // by the module that an earlier save names
	rules   map[string]*saveRules             // those of the modules that have a former target today
	passed  map[string][]formerFile           // what of former targets may be in a save of today
	anew    map[string]bool                   // the modules that this run has settings of
	inSets  map[string]bool                   // those of anew with generations
	looked  map[string][2]bool                // see look
	carried map[string]bool                   // module and target of what goes beside the settings of now
	beside  []manifest.RestoreEntry           // the same, as the new save has it

	nothing  map[string][]string // the registry keys of old that nothing is left of without what leaves
	replaced map[string][]string // what gave way to something newer that is not the same place or version
	named    map[string]bool     // the config sets with all their files in old or unknown

	cut        map[string]formerFile // by module and target, the registry keys of old and parts, with what leaves
	gonePlaces int                   // how many places whatLeft named

	today  map[string][]formerFile  // what a capture of today reads
	inSet  map[string][]setFile     // the same of config sets
	now    []manifest.ConfigCapture // the config sets that this run read
	places *savedPlaces             // what the new save writes without config sets, and with those of this run
	ceded  []manifest.RestoreEntry  // what names no module and gave way

	extra     int    // how many entries came of parting those that name no module, beside a module
	mostParts int    // the same for the one with the most
	parted    string // its place

	left     map[string][]formerFile // what of old has a place that is known
	own      []ownPlace              // what the new save has of entries that name no module
	ownFiles map[string]int          // the files of own, by targetKey

	ownRegistry savedRegistry                   // the registry keys and values of own
	ownInside   map[ownFolder]map[[2]string]int // the files of own in such a folder, by the name inside and the version

	byModule map[string][]manifest.ConfigCapture // see capturesOf
	oldNames map[string]*nameList                // the names in old
	sources  map[string]map[string]int           // the entry of a module that has a source; see writes
}

// strict says that of the module id only what a capture of today can take goes into the new save.
func (k *keptSettings) strict(id string) bool { return k.LeaveOut || k.Read[id] }

// by gives k as it copies the files of the module id.
func (k *keptSettings) by(id string) *keptSettings {
	own := *k
	own.LeaveOut = k.strict(id)
	return &own
}

// openKept reads the earlier save. It gives nil when the request takes over nothing.
func openKept(request CaptureBundleRequest) (*keptSettings, error) {
	if request.Keep == nil {
		return nil, nil
	}
	k := &keptSettings{KeptSettings: *request.Keep, os: cmp.Or(request.OS, runtime.GOOS), stays: map[string]bool{}, omitKeptOnly: request.omitsKeptOnly,
		roots: map[string]string{}, entries: map[string][]manifest.RestoreEntry{}, old: map[string][]string{},
		parts: map[string][]string{}, unknown: map[string][]string{}, unchecked: map[string]bool{},
		leave: map[string]bool{}, leaveValue: map[string]bool{}, instead: map[string][]byte{},
		former: map[string][]modules.FormerTarget{}, rules: map[string]*saveRules{}, passed: map[string][]formerFile{},
		anew: map[string]bool{}, inSets: map[string]bool{}, carried: map[string]bool{},
		nothing: map[string][]string{}, replaced: map[string][]string{}, named: map[string]bool{},
		today: map[string][]formerFile{}, inSet: map[string][]setFile{}, left: map[string][]formerFile{},
		cut: map[string]formerFile{}}
	for _, m := range k.Catalog {
		for _, former := range m.Former {
			k.former[former.Module] = append(k.former[former.Module], former)
		}
	}
	file := k.Save
	if manifest.IsBundlePath(file) {
		extracted, err := ExtractBundle(file)
		if err != nil {
			return nil, fmt.Errorf("capture bundle: read the earlier save: %w", err)
		}
		file, k.extract = extracted, true
	}
	k.root = filepath.Dir(file)
	save, err := manifest.LoadManifest(file)
	if err != nil {
		k.close()
		return nil, fmt.Errorf("capture bundle: read the earlier save: %w", err)
	}
	k.save = save
	add := func(id string) {
		if id != "" && !k.Excluded[id] {
			k.stays[id] = true
		}
	}
	for _, id := range save.ConfigModules {
		add(id)
	}
	for _, capture := range save.ConfigCaptures {
		add(capture.ModuleID)
	}
	for _, entry := range save.Restore {
		add(entry.FromModule)
	}
	for _, id := range save.ConfigModules {
		k.roots[id] = path.Join("configs", legacyModuleDirName(id))
	}
	for _, lane := range save.LegacyConfigLanes {
		k.roots[lane.ModuleID] = lane.PayloadRoot
	}
	outside, rootOf := map[string]bool{}, map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(k.roots)) {
		rootOf[k.roots[id]] = id
	}
	for _, entry := range save.Restore {
		owner := entry.FromModule
		for folder, more := PortableSource(entry.Source), owner == ""; more; { // an older save names no module
			if id, is := rootOf[folder]; is {
				owner = id
				break
			}
			end := strings.LastIndex(folder, "/")
			if more = end >= 0; more {
				folder = folder[:end]
			}
		}
		if manifest.SourceLeavesBundle(entry.Source) {
			if !k.Excluded[owner] {
				k.outside = append(k.outside, entry)
			}
			outside[owner] = true
			continue
		}
		k.entries[owner] = append(k.entries[owner], entry)
	}
	for id := range outside { // nothing else is in the earlier save for it
		if len(k.entries[id]) == 0 && len(k.capturesOf(id)) == 0 {
			delete(k.stays, id)
			delete(k.roots, id)
		}
	}
	k.judge()
	return k, nil
}

func (k *keptSettings) close() {
	if k != nil && k.extract {
		_ = os.RemoveAll(k.root)
	}
}

// captures copies the generation captures that stay. read are the modules that this run has settings of,
// and flat are those that it reads without generations: no save can hold a module in both ways. now are the
// generation captures of this run.
func (k *keptSettings) captures(stagingRoot string, read []*modules.Module, flat []*modules.Module, now []manifest.ConfigCapture) (kept []manifest.ConfigCapture, err error) {
	if k == nil {
		return nil, nil
	}
	k.now = now
	for _, m := range read {
		delete(k.stays, m.ID)
		k.anew[m.ID], k.inSets[m.ID] = true, true
	}
	var gone []string
	has := map[string]bool{}
	isFlat := func(id string) bool {
		return slices.ContainsFunc(flat, func(m *modules.Module) bool { return m != nil && m.ID == id && m.EffectiveSchemaVersion() == 1 })
	}
	for _, capture := range k.save.ConfigCaptures {
		if isFlat(capture.ModuleID) {
			delete(k.stays, capture.ModuleID)
		}
		if !k.stays[capture.ModuleID] {
			if k.inSets[capture.ModuleID] && !k.named[capture.PayloadRoot] && !k.emptied(capture.PayloadRoot) && !slices.ContainsFunc(now, func(c manifest.ConfigCapture) bool { return again(c, capture) }) {
				k.replaced[capture.ModuleID] = append(k.replaced[capture.ModuleID], strings.TrimSpace(capture.ConfigSetID+" "+capture.SourceInstance.RawVersion))
			}
			continue
		}
		own := k.by(capture.ModuleID)
		if own.LeaveOut {
			capture.PayloadManifest = slices.DeleteFunc(slices.Clone(capture.PayloadManifest), func(file manifest.PayloadManifestEntry) bool {
				return k.leave[path.Join(capture.PayloadRoot, file.RelativePath)]
			})
			if len(capture.PayloadManifest) == 0 {
				gone = append(gone, capture.ModuleID)
				continue
			}
		}
		// Only what the save lists: nothing has judged another file that lies in the folder.
		names := []string{capture.CaptureModule.SnapshotPath}
		for _, file := range capture.PayloadManifest {
			names = append(names, path.Join(capture.PayloadRoot, file.RelativePath))
		}
		for _, name := range names {
			if err := own.copy(name, stagingRoot, name); err != nil {
				return nil, err
			}
		}
		kept = append(kept, capture)
		has[capture.ModuleID] = true
	}
	for _, id := range gone {
		if !has[id] && k.roots[id] == "" && len(k.entries[id]) == 0 {
			delete(k.stays, id)
		}
	}
	return kept, nil
}

// moved says that the place of an entry of the module id belongs to one of the modules read now. The
// earlier save is from a release in which id had it.
func (k *keptSettings) moved(id string, entry manifest.RestoreEntry) bool {
	former, _ := k.formerPlace(id, entry)
	return former != nil && former.Now != "" && k.anew[former.Now]
}

// givesWay says that entry of a module that stays is not in the new save, because this run read its place.
// When this run looked for the module id and found nothing of it, everything that it did find goes first.
func (k *keptSettings) givesWay(id string, entry manifest.RestoreEntry, read *claimedPlaces) bool {
	return k.moved(id, entry) || k.Read[id] && read.overlaps(entry)
}

// writtenPlace names what entry writes.
func writtenPlace(entry manifest.RestoreEntry) string {
	if entry.Type == "registry-set" {
		return entry.Key + `\` + entry.ValueName
	}
	return entry.Target
}

// earlierFolder is the folder, inside that of a module, for files of an earlier save beside those of now.
const earlierFolder = "earlier"

// carry takes over the former targets of the modules that do not stay as they were. This run could not
// read them, and a restore still brings them back. A place that overlaps one of the new save gives way,
// and so does everything of a module with generations, because no save can hold it in both ways.
func (k *keptSettings) carry(stagingRoot string, mixedV2 bool, legacy *legacyCaptureCollection, kept []manifest.RestoreEntry) ([]manifest.RestoreEntry, error) {
	own := *k // what may not be in a save today does not come along here with --only either
	own.LeaveOut = true
	claimed := claimsOf(legacy.restores, kept)
	for _, id := range slices.Sorted(maps.Keys(k.entries)) {
		if id == "" || k.stays[id] || k.Excluded[id] || k.inSets[id] {
			continue
		}
		short := legacyModuleDirName(id)
		layout, laneID := path.Join("configs", short), ""
		if mixedV2 {
			laneID = LegacyCaptureID(id)
			layout = ConfigPayloadRoot(id, laneID)
		}
		waits := map[string]bool{} // the places of which this run read nothing
		for _, file := range k.passed[id] {
			if file.owner == id && !file.taken || file.owner != id && !k.anew[file.owner] {
				waits[file.target] = true
			}
		}
		for _, entry := range k.entries[id] {
			place := writtenPlace(entry)
			if former, _ := k.formerPlace(id, entry); former == nil || !waits[place] || claimed.overlaps(entry) {
				continue
			}
			if isRelative(entry.Source) {
				text := sha256.Sum256([]byte(modules.TargetText(k.os, modules.RestoreDef{Type: entry.Type, Target: entry.Target, Pattern: entry.Pattern})))
				to := path.Join(layout, earlierFolder, hex.EncodeToString(text[:4]), path.Base(PortableSource(entry.Source)))
				if err := own.copy(PortableSource(entry.Source), stagingRoot, to); err != nil {
					return nil, err
				}
				entry.Source = "./" + to
			}
			if !holdsSettings([]manifest.RestoreEntry{entry}, "", stagingRoot) {
				continue
			}
			entry.FromModule, entry.LegacyCaptureID = id, laneID
			kept = append(kept, entry)
			claimed.add(entry)
			k.carried[id+"\n"+place], k.beside = true, append(k.beside, entry)
			if !slices.Contains(legacy.moduleIDs, id) {
				legacy.moduleIDs = append(legacy.moduleIDs, id)
				legacy.included = append(legacy.included, short)
				legacy.skipped = slices.DeleteFunc(legacy.skipped, func(name string) bool { return name == short })
				if mixedV2 {
					if err := legacy.addLane(id, laneID, layout, stagingRoot); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	return kept, nil
}

// holdsSettings says that the new save has something for entries of a module or in its folder layout: a file,
// a registry value, or the name of a file of the computer.
func holdsSettings(entries []manifest.RestoreEntry, layout, stagingRoot string) bool {
	if _, files, _ := savedFiles(layout, stagingRoot); len(files) > 0 {
		return true
	}
	return slices.ContainsFunc(entries, func(entry manifest.RestoreEntry) bool {
		_, files, local := savedFiles(entry.Source, stagingRoot)
		return entry.Type == "registry-set" || len(files) > 0 || !local && strings.TrimSpace(entry.Source) != ""
	})
}

// addLane adds the lane of a module of the earlier save. It makes the folder, because one with registry
// values alone has no file, and a restore refuses a lane without its folder.
func (legacy *legacyCaptureCollection) addLane(id, laneID, layout, stagingRoot string) error {
	folder, err := containedHostPath(stagingRoot, layout)
	if err == nil {
		err = os.MkdirAll(folder, 0o755)
	}
	legacy.lanes = append(legacy.lanes, manifest.LegacyConfigLane{CaptureID: laneID, ModuleID: id, ModuleSchemaVersion: 1, PayloadRoot: layout})
	return err
}

// flat copies what a restore of the earlier save writes without generations, and adds it to legacy. plans
// are the config sets that this run read.
func (k *keptSettings) flat(stagingRoot string, mixedV2 bool, legacy *legacyCaptureCollection, plans []ConfigSetCapturePlan) error {
	if k == nil {
		return nil
	}
	for _, id := range legacy.moduleIDs {
		delete(k.stays, id)
		k.anew[id] = true
	}

	var kept, others []manifest.RestoreEntry
	claimed := claimsOf(legacy.restores)
	for _, id := range slices.Sorted(maps.Keys(k.stays)) {
		root, listed := k.roots[id]
		if !listed && len(k.entries[id]) == 0 {
			continue // it has only generation captures
		}
		entries := slices.DeleteFunc(slices.Clone(k.entries[id]), func(entry manifest.RestoreEntry) bool {
			if k.leaves(id, entry) {
				return true
			}
			way := k.givesWay(id, entry, claimed)
			if way && !k.moved(id, entry) {
				k.replaced[id] = append(k.replaced[id], writtenPlace(entry))
			}
			return way
		})
		if len(entries) == 0 && len(k.entries[id]) > 0 {
			delete(k.stays, id)
			continue
		}
		short := legacyModuleDirName(id)
		if mixedV2 && len(entries) == 0 {
			delete(k.stays, id)
			legacy.skipped = append(legacy.skipped, short)
			legacy.warnings = append(legacy.warnings, fmt.Sprintf("module %s: captured legacy payload has no flat restore actions", id))
			continue
		}
		layout, laneID := path.Join("configs", short), ""
		if mixedV2 {
			laneID = LegacyCaptureID(id)
			layout = ConfigPayloadRoot(id, laneID)
		}
		own, staying := k.by(id), []manifest.RestoreEntry(nil)
		if listed {
			if err := own.copy(root, stagingRoot, layout); err != nil {
				return err
			}
			var stay placeSet // the sources that have to remain
			for _, entry := range entries {
				stay.add(PortableSource(entry.Source), "/")
			}
			for _, entry := range k.entries[id] { // no entry writes the files of a place that gave way any more
				rest, inside := below(root, entry.Source)
				if !inside || rest == "" || !k.givesWay(id, entry, claimed) || stay.meetsAny(PortableSource(entry.Source), "/") {
					continue
				}
				file, err := containedHostPath(stagingRoot, path.Join(layout, rest))
				if err == nil {
					err = os.RemoveAll(file)
				}
				if err != nil {
					return err
				}
			}
		}
		for _, entry := range entries {
			from := PortableSource(entry.Source)
			keeps := slices.ContainsFunc(k.keptOnlyEarlier[id], func(file string) bool { return strings.HasPrefix(file, from+"/") })
			rest, inside := below(root, entry.Source)
			switch {
			case listed && inside:
				entry.Source = "./" + path.Join(layout, rest)
			case isRelative(entry.Source): // a file elsewhere, as in a manifest by hand
				to := path.Join(layout, PortableSource(entry.Source))
				if err := own.copy(PortableSource(entry.Source), stagingRoot, to); err != nil {
					return err
				}
				entry.Source = "./" + to
			}
			entry.FromModule, entry.LegacyCaptureID = id, laneID
			if keeps { // an older engine reads this rule only in the save
				entry, _ = WithoutKeptOnly(entry, cmp.Or(k.KeptOnlyCatalog[id], k.Catalog[id]))
			}
			staying = append(staying, entry)
		}
		if !holdsSettings(staying, layout, stagingRoot) {
			delete(k.stays, id) // nothing of it is left
			continue
		}
		if mixedV2 {
			if err := legacy.addLane(id, laneID, layout, stagingRoot); err != nil {
				return err
			}
		}
		kept = append(kept, staying...)
		legacy.moduleIDs = append(legacy.moduleIDs, id)
		legacy.included = append(legacy.included, short)
		legacy.skipped = slices.DeleteFunc(legacy.skipped, func(name string) bool { return name == short }) // this run found nothing of it
	}

	// One target gets one value. What another app has in the save stays before what this run read, and what
	// names no module gives way where the save has something of a module.
	legacy.giveWay(kept, stagingRoot)
	read := placesOf(k.hereIn(legacy.restores), plans, stagingRoot)
	besideApps := k.besideApps()
	var asked []registryPlace // of the entries without a module
	for _, entry := range k.entries[""] {
		switch entry.Type {
		case "registry-set":
			asked = append(asked, valueAt(entry.Key, entry.ValueName))
		case "registry-import":
			asked = append(asked, keyAt(entry.Target))
		}
	}
	read.registry.answer(asked)
	var replaced nameList
	kept, err := k.carry(stagingRoot, mixedV2, legacy, kept)
	if err != nil {
		return err
	}
	for _, entry := range k.entries[""] {
		if k.leaves("", entry) {
			continue
		}
		stay, gone := k.besideRead(entry, read)
		if more := len(stay) - 1; more > 0 {
			k.extra += more
			if more > k.mostParts {
				k.mostParts, k.parted = more, writtenPlace(entry)
			}
		}
		for _, one := range stay {
			if isRelative(one.Source) {
				name := PortableSource(one.Source)
				to := besideApps(name)
				if err := k.copy(name, stagingRoot, to); err != nil {
					return err
				}
				if to != name {
					// The new place names no module, so the entry has to say itself what its module only keeps.
					rest, restores := WithoutKeptOnly(one, k.moduleOfFolder(name))
					if !restores {
						continue
					}
					one = rest
					one.Source = "./" + to
				}
			}
			others = append(others, one)
		}
		for _, one := range gone {
			k.ceded = append(k.ceded, one)
			if place := writtenPlace(one); !replaced.holds(k.replaced[""], place) {
				k.replaced[""] = append(k.replaced[""], place)
			}
		}
	}
	for _, entry := range others {
		if entry.Type == "registry-set" {
			k.loose = append(k.loose, entry.Key+`\`+entry.ValueName)
		} else if isRelative(entry.Source) {
			k.loose = append(k.loose, entry.Target)
		}
	}
	legacy.restores = append(withoutEmptyPlaces(append(legacy.restores, kept...), others, stagingRoot), others...)
	k.places = placesOf(k.hereIn(legacy.restores), plans, stagingRoot)
	k.own, k.ownFiles = ownPlacesOf(others, stagingRoot)
	for i, one := range k.own {
		switch one.kind {
		case "registry-set":
			k.ownRegistry.addValue(i, one.key, one.value)
		case "registry-import":
			k.ownRegistry.addExport(i, one.key, one.export)
		}
	}
	slices.SortStableFunc(legacy.restores, func(a, b manifest.RestoreEntry) int { return strings.Compare(restoreSortKey(a), restoreSortKey(b)) })
	slices.Sort(legacy.moduleIDs)
	slices.Sort(legacy.included)
	slices.Sort(legacy.skipped)
	legacy.skipped = slices.Compact(legacy.skipped)
	slices.Sort(legacy.warnings)
	slices.SortFunc(legacy.lanes, func(a, b manifest.LegacyConfigLane) int { return strings.Compare(a.CaptureID, b.CaptureID) })
	return nil
}

// home copies the files that the homeManager configuration of base reads from the folder of the earlier
// save. It takes out of base what reads anything else, and gives these files.
func (k *keptSettings) home(base *manifest.Manifest, stagingRoot string) ([]manifest.RestoreEntry, error) {
	if k == nil {
		base.LeaveOutHomeSources(manifest.SourceLeavesBundle)
		return base.HomeOutside, nil
	}
	base.LeaveOutHomeSources(func(source string) bool { return !k.holds(source) })
	outside, home := base.HomeOutside, base.HomeManager
	if k.extract { // the loader of an archive leaves them out, so base never had them
		k.save.LeaveOutHomeSources(manifest.SourceLeavesBundle)
		outside = append(outside, k.save.HomeOutside...)
	}
	if home == nil {
		return outside, nil
	}
	besideApps := k.besideApps()
	take := func(source string) (string, error) {
		if !isRelative(source) {
			return source, nil
		}
		now := source
		source = PortableSource(source)
		files := map[string]bool{}
		k.addFiles(files, source)
		for _, name := range slices.Sorted(maps.Keys(files)) {
			k.leaveRepository("", name, name)
			k.ids[""] = true
		}
		if k.LeaveOut && k.emptied(source) {
			return now, nil
		}
		to := besideApps(source)
		if to != source {
			now = "./" + to
		}
		k.loose = append(k.loose, to)
		return now, k.copy(source, stagingRoot, to)
	}
	var err error
	if home.Config, err = take(home.Config); err != nil {
		return nil, err
	}
	if home.Settings != nil {
		for _, target := range slices.Sorted(maps.Keys(home.Settings.Files)) {
			if home.Settings.Files[target], err = take(home.Settings.Files[target]); err != nil {
				return nil, err
			}
		}
	}
	return outside, nil
}

// personFolder begins the name of the folder below configs/ for files that name no module. No module can
// have such an id.
const personFolder = "_own"

// besideApps gives the question where a file of the earlier save that names no module lies in the new one. A
// folder below configs/ belongs to a module or to a config set, also to one that a later save has, so
// a file of the person in such a folder gets a place of its own. An update of the new save leaves it there.
func (k *keptSettings) besideApps() func(name string) string {
	folder := personFolder
	if entries, err := os.ReadDir(filepath.Join(k.root, "configs")); err == nil {
		there := map[string]bool{}
		for _, entry := range entries {
			there[strings.ToLower(entry.Name())] = true
		}
		for i := 2; there[folder]; i++ { // the files in it stay, and one of them can have the same name
			folder = fmt.Sprintf("%s-%d", personFolder, i)
		}
	}
	return func(name string) string {
		first, inside, _ := strings.Cut(name, "/")
		// Windows takes a name with a dot or a space at its end for the one without.
		if !strings.EqualFold(strings.TrimRight(first, ". "), "configs") || strings.HasPrefix(strings.ToLower(inside), personFolder) {
			return name
		}
		return path.Join("configs", folder, inside)
	}
}

// moduleOfFolder is the module whose folder in a save source names. A setup by hand has entries that say
// their module in no other way.
func (k *keptSettings) moduleOfFolder(source string) *modules.Module {
	if parts := strings.Split(source, "/"); len(parts) > 1 && parts[0] == "configs" {
		return cmp.Or(k.KeptOnlyCatalog["apps."+parts[1]], k.Catalog["apps."+parts[1]])
	}
	return nil
}

// homeFilesNotHeld gives the files that the homeManager configuration of setup names and that the save in
// stagingRoot does not hold.
func homeFilesNotHeld(setup manifest.Manifest, stagingRoot string) []manifest.RestoreEntry {
	setup.HomeOutside = nil
	setup.LeaveOutHomeSources(func(source string) bool {
		file, err := savedPath(stagingRoot, PortableSource(source))
		if err == nil {
			_, err = os.Stat(file)
		}
		return err != nil
	})
	return setup.HomeOutside
}

// FilesOfSave gives a check whether a path is a file or a folder in save, which is an archive or a manifest
// with its files beside it. A save that cannot be read has none.
func FilesOfSave(save string) func(source string) bool {
	if manifest.IsBundlePath(save) {
		index, err := manifest.IndexBundle(save)
		return func(source string) bool {
			return err == nil && !manifest.SourceLeavesBundle(source) && index.Holds(PortableSource(source))
		}
	}
	k := &keptSettings{root: filepath.Dir(save)}
	return func(source string) bool {
		if !k.holds(source) {
			return false
		}
		_, err := os.Stat(filepath.Join(k.root, filepath.FromSlash(PortableSource(source))))
		return err == nil
	}
}

// holds says that source is a file or a folder of the earlier save, or a name in it that has none. What a
// link leads out of the save, and a link itself, is none.
func (k *keptSettings) holds(source string) bool {
	if manifest.SourceLeavesBundle(source) {
		return false
	}
	file, err := savedPath(k.root, PortableSource(source))
	if err != nil {
		return false
	}
	if _, err := os.Lstat(file); err != nil {
		return true // copy says what is wrong with it
	}
	root, err := filepath.EvalSymlinks(k.root)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return false
	}
	if rel, err := filepath.Rel(root, real); err != nil || !filepath.IsLocal(rel) {
		return false
	}
	plain := true
	_ = filepath.WalkDir(file, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && !entry.Type().IsRegular() {
			plain = false
			return fs.SkipAll
		}
		return nil
	})
	return plain
}

// giveWay takes out the restore entries that write a target of kept, and a module that has none left.
func (legacy *legacyCaptureCollection) giveWay(kept []manifest.RestoreEntry, stagingRoot string) {
	lost, has, claimed := map[string][]manifest.RestoreEntry{}, map[string]bool{}, claimsOf(kept)
	legacy.restores = slices.DeleteFunc(legacy.restores, func(entry manifest.RestoreEntry) bool {
		if claimed.claims(entry) {
			lost[entry.FromModule] = append(lost[entry.FromModule], entry)
			return true
		}
		has[entry.FromModule] = true
		return false
	})
	for _, stage := range slices.Clone(legacy.stages) {
		if entries := lost[stage.mod.ID]; len(entries) > 0 && has[stage.mod.ID] {
			legacy.dropPlaces(stage, entries, stagingRoot)
		} else if len(entries) > 0 {
			legacy.dropLegacyLane(stage, stagingRoot, CaptureReasonDuplicateSettings)
			legacy.stages = slices.DeleteFunc(legacy.stages, func(s stagedLegacyRestores) bool { return s.mod == stage.mod })
		}
	}
}

// any says that the new save has settings of the earlier one.
func (k *keptSettings) any() bool { return k != nil && len(k.stays)+len(k.carried) > 0 }

// verifies adds the checks of the earlier save that are not of a module that left it or was read anew, and
// not for a file that left it. restores and stagingRoot are those of the finished new save.
func (k *keptSettings) verifies(checks []manifest.VerifyEntry, restores []manifest.RestoreEntry, stagingRoot string) []manifest.VerifyEntry {
	if k == nil {
		return checks
	}
	gone, stays := map[manifest.VerifyEntry]bool{}, map[manifest.VerifyEntry]bool{}
	was, now, beside := writtenBy(k.save.Restore, k.root), writtenBy(restores, stagingRoot), writtenBy(k.beside, stagingRoot)
	for id := range k.ids {
		m := k.Catalog[id]
		if m == nil {
			continue
		}
		for index, check := range projectModuleVerifies(m) {
			// The rule of capturedModuleVerifies: no save has a check for a settings file that it lacks.
			lacks := k.strict(id) && m.ChecksSettings(m.Verify[index]) && !now.brings(m.Verify[index])
			if k.stays[id] && !lacks {
				stays[check] = true
			} else {
				gone[check] = true
			}
		}
	}
	has := map[manifest.VerifyEntry]bool{}
	for _, check := range checks {
		has[check] = true
	}
	ceded, left := gaveWay(k.ceded), k.checksLeftValue()
	for _, check := range k.save.Verify {
		if has[check] || left(check) || ceded(check) {
			continue
		}
		place := modules.VerifyDef{Type: check.Type, Path: check.Path}
		if (check.FromModule != "" && !k.stays[check.FromModule] || gone[check] && !stays[check]) &&
			!(check.Type == "file-exists" && beside.brings(place) || beside.bringsKey(check)) {
			continue
		}
		// The module can have had another check at the time of the earlier save.
		if check.Type == "file-exists" && was.brings(place) && !now.brings(place) {
			continue
		}
		if check.Type == "registry-key-exists" && !stays[check] && was.bringsKey(check) && !now.bringsKey(check) {
			continue
		}
		has[check] = true
		checks = append(checks, check)
	}
	return checks
}

// checksLeftValue gives the question whether a check is for a registry value that leaves. An older save
// names no module in it.
func (k *keptSettings) checksLeftValue() func(check manifest.VerifyEntry) bool {
	type leftValue struct{ id, value string }
	values := map[leftValue]bool{}
	for left := range k.leaveValue {
		if id, value, _ := strings.Cut(left, "\n"); k.strict(id) {
			value = FoldCase(value)
			values[leftValue{id, value}], values[leftValue{"", value}] = true, true
		}
	}
	return func(check manifest.VerifyEntry) bool {
		return len(values) > 0 && values[leftValue{check.FromModule, FoldCase(check.Path + `\` + check.ValueName)}]
	}
}

// emptied says that name of the earlier save, a file or a folder, has files and that all of them leave.
func (k *keptSettings) emptied(name string) bool {
	left, stays := k.look(name)
	return left && !stays
}

// look says whether a file of name leaves, and whether one stays. What it cannot read stays: copy says
// what is wrong with it. It asks for the place alone, because a file that lies in a folder of the save can
// have a name that no entry can say. It reads each folder once: the copy asks again for each folder in name.
func (k *keptSettings) look(name string) (left, stays bool) {
	if k.leave[name] {
		return true, false
	}
	if known, ok := k.looked[name]; ok {
		return known[0], known[1]
	}
	if name == "." || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false, true
	}
	at := filepath.Join(k.root, filepath.FromSlash(name))
	if info, err := os.Lstat(at); err != nil || !info.IsDir() {
		return false, true
	}
	members, err := os.ReadDir(at)
	stays = err != nil
	for _, member := range members {
		its, others := k.look(path.Join(name, member.Name()))
		left, stays = left || its, stays || others
	}
	if k.looked == nil {
		k.looked = map[string][2]bool{}
	}
	k.looked[name] = [2]bool{left, stays}
	return left, stays
}

// unread gives the modules of the earlier save that stay as they are and could not be read then.
func (k *keptSettings) unread(read []*modules.Module) (known []string) {
	if k == nil {
		return nil
	}
	for _, id := range k.save.UnreadSettings {
		if !k.Excluded[id] && !k.Read[id] && !slices.ContainsFunc(read, func(m *modules.Module) bool { return m != nil && m.ID == id }) {
			known = append(known, id)
		}
	}
	return known
}

// copy brings a file or a folder of the earlier save to another name in the new one. A name that the save
// does not have is no error, because a restore entry can be optional.
func (k *keptSettings) copy(name, stagingRoot, to string) error {
	from, err := savedPath(k.root, name)
	if err != nil {
		return fmt.Errorf("capture bundle: the earlier save reads %q outside its folder: %w", name, err)
	}
	target, err := savedPath(stagingRoot, to)
	if err != nil {
		return fmt.Errorf("capture bundle: keep %q: %w", name, err)
	}
	if _, err := os.Lstat(from); os.IsNotExist(err) {
		return nil
	}
	return filepath.WalkDir(from, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, file)
		if err != nil {
			return err
		}
		there, saved := filepath.Join(target, rel), path.Join(name, filepath.ToSlash(rel))
		if k.LeaveOut && k.emptied(saved) {
			return nil // the files inside a folder come here too
		}
		if entry.IsDir() {
			return os.MkdirAll(there, 0o755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("capture bundle: %q of the earlier save is not a regular file", name)
		}
		if err := os.MkdirAll(filepath.Dir(there), 0o755); err != nil {
			return err
		}
		return k.keepFile(saved, there)
	})
}

// keepFile copies one file of the earlier save, by its name there, to dst in the new one. Every file that
// a new save takes over goes through here. What may not come along is for judge to say, by names and
// places: which file it is on this computer says nothing about a file of a save.
func (k *keptSettings) keepFile(name, dst string) error {
	if k.keptOnlyLeft[name] {
		return nil
	}
	if content := k.instead[name]; k.LeaveOut && content != nil {
		return os.WriteFile(dst, content, 0o644)
	}
	in, err := k.open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	return copySettings(in, dst)
}

var errTooLargeToRead = errors.New("too large")

// maxRestores is how many restore entries a save can have. Tests replace it.
var maxRestores = manifest.MaxBundleRestores

// tooManyParts fails when the save has too many entries only because besideRead parted some. To leave out
// an app does not help then.
func (k *keptSettings) tooManyParts(entries int) error {
	if entries <= maxRestores || entries-k.extra > maxRestores {
		return nil
	}
	return fmt.Errorf("the earlier save has too many files of your own for %s, where an app has settings too, so nothing was saved", k.parted)
}

// read takes no more into memory than a restore does. No registry export or value comes near it.
func (k *keptSettings) read(name string) ([]byte, error) {
	in, err := k.open(name)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, configdoc.RegistryBytes+1))
	if err == nil && len(data) > configdoc.RegistryBytes {
		return nil, fmt.Errorf("capture bundle: %q of the earlier save is %w", name, errTooLargeToRead)
	}
	return data, err
}

// open opens a file of the earlier save. As in linkedSettings.open, the open file counts and not the
// path: that can lead to another file by now, or to a pipe that never ends.
func (k *keptSettings) open(name string) (*os.File, error) {
	root, err := safepath.PlaceOf(k.root)
	if err != nil {
		return nil, err
	}
	in, err := openSettingsFile(filepath.Join(k.root, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	info, err := in.Stat()
	place := ""
	if err == nil {
		place, err = safepath.RealPath(in)
	}
	if err == nil {
		if _, inside := belowPlace(root, place); !inside || info.IsDir() || info.Mode()&noFile != 0 {
			err = fmt.Errorf("capture bundle: %q of the earlier save is not a file of that save", name)
		}
	}
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	return in, nil
}

// PortableSource gives the path of source in a save, with "/".
func PortableSource(source string) string {
	return path.Clean(strings.ReplaceAll(strings.TrimSpace(source), `\`, "/"))
}

// isRelative says that source is a file of the save, and not one of the computer.
func isRelative(source string) bool {
	source = strings.TrimSpace(source)
	return source != "" && !manifest.SourceLeavesBundle(source) && !(runtime.GOOS == "windows" && strings.Contains(source, ":"))
}

// savedPath gives the place below root of the file name, which is a source as PortableSource gives it. It
// has all that isRelative takes. Unlike a name that Endstate gives, name can have a percent sign, and a
// colon where files have one. A space at its start or end is a part of it.
func savedPath(root, name string) (string, error) {
	if name == "." || !filepath.IsLocal(filepath.FromSlash(name)) || !isRelative("./"+name) || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("%w: %q", errUnsafeBundlePath, name)
	}
	root, err := filepath.Abs(root)
	return filepath.Join(root, filepath.FromSlash(name)), err
}

// below gives the rest of source inside root.
func below(root, source string) (string, bool) {
	source = PortableSource(source)
	if source == root {
		return "", true
	}
	return strings.CutPrefix(source, root+"/")
}
