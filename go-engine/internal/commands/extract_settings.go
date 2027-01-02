// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// The reasons of ExtractedReason that a plan does not have, beside the manifest.Stays ones.
const (
	extractByHand   = "by_hand"  // nothing in the save restores the file here
	extractRestored = "restored" // the save also restores it here
)

// The reasons of ExtractLeftOut.
const (
	leftOutLink       = "link"
	leftOutUnreadable = "unreadable"
	leftOutName       = "name_not_storable"
	leftOutNameTaken  = "name_taken"
)

const (
	extractGuideName    = "READ ME.md"
	registryValuesText  = "registry values.txt"
	registryValuesSaved = "registry-values.json"
	otherSettingsName   = "Other settings of the setup"
)

// ExtractSettingsFlags are the options of `extract-settings`.
type ExtractSettingsFlags struct {
	From string // a save as a file or an unpacked folder, or the setup file in such a folder
	Out  string
	All  bool
	Only string
}

// ExtractSettingsResult is the data of `extract-settings`.
type ExtractSettingsResult struct {
	Folder         string             `json:"folder"` // "" when there was nothing to write
	Guide          string             `json:"guide"`
	System         string             `json:"system"`
	SourceOS       string             `json:"sourceOs"`
	CapturedAt     string             `json:"capturedAt"`
	OwnAccountOnly bool               `json:"ownAccountOnly"`
	Programs       []ExtractedProgram `json:"programs"`
	Restorable     []ExtractCount     `json:"restorable"`
	NotWritten     []ExtractLeftOut   `json:"notWritten"`
}

// ExtractedProgram is a program with a folder of its own.
type ExtractedProgram struct {
	ModuleID    string            `json:"moduleId"`
	DisplayName string            `json:"displayName"`
	Files       int               `json:"files"`
	Folder      string            `json:"folder"`
	Reasons     []ExtractedReason `json:"reasons"`
	HoldsLogin  bool              `json:"holdsLogin"`
}

// ExtractedReason says why files of a program did not come.
type ExtractedReason struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Files   int    `json:"files"`
}

// ExtractCount is a program whose files the save restores here.
type ExtractCount struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName"`
	Files       int    `json:"files"`
}

// ExtractLeftOut is a file, or a folder that cannot be read, that is neither restored nor written.
type ExtractLeftOut struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName"`
	Path        string `json:"path"`
	Reason      string `json:"reason"`
	Message     string `json:"message"`
}

func (r *ExtractSettingsResult) String() string {
	var out strings.Builder
	if r.Folder == "" {
		out.WriteString("Nothing was written: no settings file stays behind.\n")
	} else {
		fmt.Fprintf(&out, "Settings written to: %s\nStart with:          %s\n", terminal.Line(r.Folder), terminal.Line(r.Guide))
		if !r.OwnAccountOnly {
			out.WriteString("Other accounts may be able to read this folder, because its disk does not store rights.\n")
		}
	}
	for _, program := range r.Programs {
		fmt.Fprintf(&out, "\n%s (%d)\n", terminal.Line(program.DisplayName), program.Files)
		for _, reason := range program.Reasons {
			fmt.Fprintf(&out, "  %s\n", terminal.Line(reason.Message))
		}
		if program.HoldsLogin {
			out.WriteString("  A file has an address with a login.\n")
		}
	}
	if len(r.Restorable) > 0 {
		fmt.Fprintf(&out, "\nEndstate restores here (%d):\n", len(r.Restorable))
		for _, program := range r.Restorable {
			fmt.Fprintf(&out, "  %s (%d)\n", terminal.Line(program.DisplayName), program.Files)
		}
	}
	if len(r.NotWritten) > 0 {
		fmt.Fprintf(&out, "\nNot written (%d):\n", len(r.NotWritten))
		for _, left := range r.NotWritten {
			fmt.Fprintf(&out, "  %s: %s\n", terminal.Line(left.Path), terminal.Line(left.Message))
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// RunExtractSettings writes the settings files of a save that do not come to this system into an
// ordinary folder. Apart from that folder it changes nothing.
func RunExtractSettings(flags ExtractSettingsFlags) (interface{}, *envelope.Error) {
	result, failure := extractSettings(flags)
	if failure != nil {
		return nil, failure
	}
	return result, nil
}

func extractSettings(flags ExtractSettingsFlags) (*ExtractSettingsResult, *envelope.Error) {
	if flags.From == "" || flags.Out == "" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "extract-settings needs --from <save> and --out <new folder>.")
	}
	if flags.All && flags.Only != "" {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--all and --only do not go together: --all writes every program.")
	}
	from, errFrom := filepath.Abs(flags.From)
	out, errOut := filepath.Abs(flags.Out)
	if err := errors.Join(errFrom, errOut); err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, err.Error())
	}
	if failure := RefuseLockedSave(from); failure != nil {
		return nil, failure
	}
	save, failure := openSaveToExtract(from)
	if failure != nil {
		return nil, failure
	}
	defer save.close()

	goos := hostOSFn()
	decided, failure := decideExtract(save, goos)
	if failure != nil {
		return nil, failure
	}
	programs, failure := decided.programs(save.files, flags)
	if failure != nil {
		return nil, failure
	}
	result := &ExtractSettingsResult{
		System: goos, SourceOS: decided.sourceOS, CapturedAt: decided.capturedAt,
		Programs: []ExtractedProgram{}, Restorable: []ExtractCount{}, NotWritten: []ExtractLeftOut{},
	}
	if failure := refuseExtractTarget(out, save.folder, goos, decided.targets()); failure != nil {
		return nil, failure
	}
	if failure := writeExtract(out, programs, decided, result); failure != nil {
		return nil, failure
	}
	return result, nil
}

// extractSource is a file of a save. why is set for one that cannot be copied.
type extractSource struct {
	name string // as the save has it, with /
	why  string
	open func() (io.ReadCloser, error)
}

// saveToExtract is an opened save.
type saveToExtract struct {
	setup    *manifest.Manifest
	manifest string // the path that the owners of restore entries get
	folder   string // the one of an unpacked save
	metadata bundle.BundleMetadata
	files    []extractSource
	close    func()
}

func openSaveToExtract(from string) (*saveToExtract, *envelope.Error) {
	save := &saveToExtract{manifest: from, close: func() {}}
	if info, err := os.Stat(from); err == nil && info.IsDir() {
		save.manifest = filepath.Join(from, manifest.BundleManifestEntry)
	}
	var failure *envelope.Error
	if manifest.IsBundlePath(save.manifest) {
		if save.setup, failure = loadManifestFor(save.manifest, ""); failure != nil {
			return nil, failure
		}
		archive, err := manifest.OpenBundle(save.manifest)
		if err != nil {
			_, failure = finishManifestLoad(save.manifest, "", true, nil, err)
			return nil, failure
		}
		save.close = func() { _ = archive.Close() }
		save.ofArchive(archive)
		return save, nil
	}
	save.folder = filepath.Dir(save.manifest)
	metadata, unpacked := readBundleMetadata(save.folder)
	if unpacked {
		save.metadata = *metadata
		mf, err := manifest.LoadExtractedCapture(save.manifest, metadata.OS)
		if errors.Is(err, fs.ErrNotExist) { // as for a setup that is not there
			_, failure = loadManifestFor(save.manifest, "")
			return nil, failure
		}
		save.setup, failure = finishManifestLoad(save.manifest, "", true, mf, err)
	} else {
		save.setup, failure = loadManifestFor(save.manifest, "")
	}
	if failure != nil {
		return nil, failure
	}
	root, err := os.OpenRoot(save.folder)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrManifestNotFound, "The folder of the save could not be read.").WithDetail(map[string]string{"error": err.Error()})
	}
	save.close = func() { _ = root.Close() }
	save.ofFolder(root, unpacked)
	return save, nil
}

// isSettingsFile reports whether name is none of the files that Endstate itself puts beside the settings.
func isSettingsFile(name string) bool {
	return name != manifest.BundleManifestEntry && name != "metadata.json" && !manifest.IsBundleLook(name) && !within("provenance", name)
}

func (s *saveToExtract) ofArchive(archive *manifest.Bundle) {
	for _, entry := range archive.File {
		name, err := manifest.BundleEntryPath(entry.Name)
		if err != nil {
			s.files = append(s.files, extractSource{name: entry.Name, why: leftOutName})
			continue
		}
		if name == "metadata.json" {
			if content, err := readArchived(entry)(); err == nil {
				if data, err := io.ReadAll(io.LimitReader(content, manifest.MaxMetadataBytes)); err == nil {
					_ = json.Unmarshal(data, &s.metadata)
				}
				_ = content.Close()
			}
		}
		if entry.FileInfo().IsDir() || !isSettingsFile(name) {
			continue
		}
		file := extractSource{name: name, open: readArchived(entry)}
		if !entry.Mode().IsRegular() {
			file.why = leftOutLink
		}
		s.files = append(s.files, file)
	}
}

// archivedFile reads no more than the archive says, and one byte more is an error.
type archivedFile struct {
	io.ReadCloser
	left uint64
}

func (f *archivedFile) Read(data []byte) (int, error) {
	n, err := f.ReadCloser.Read(data)
	if uint64(n) > f.left {
		return 0, manifest.ErrBundleDamaged
	}
	f.left -= uint64(n)
	return n, err
}

func readArchived(entry *zip.File) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) {
		content, err := entry.Open()
		if err != nil {
			return nil, err
		}
		return &archivedFile{content, entry.UncompressedSize64}, nil
	}
}

// ofFolder lists an unpacked save. Beside a setup that is no unpacked save, other files of the person can
// lie, so there only what the setup names and the folder of saved settings count.
func (s *saveToExtract) ofFolder(root *os.Root, unpacked bool) {
	seen := map[string]bool{}
	list := func(start string) {
		if info, err := root.Lstat(start); err == nil && !info.IsDir() && !info.Mode().IsRegular() && !seen[start] { // WalkDir follows its start
			seen[start] = true
			s.files = append(s.files, extractSource{name: start, why: leftOutLink})
			return
		}
		_ = fs.WalkDir(root.FS(), start, func(name string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // an optional file that the old computer did not have
			}
			if seen[name] || name != "." && !isSettingsFile(name) {
				if entry != nil && entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			file := extractSource{name: name, open: func() (io.ReadCloser, error) { return openExtractSource(root, name) }}
			switch {
			case err != nil:
				file.why = leftOutUnreadable
			case entry.IsDir():
				return nil
			case !entry.Type().IsRegular():
				file.why = leftOutLink
			}
			seen[name] = true
			s.files = append(s.files, file)
			return nil
		})
	}
	if unpacked {
		list(".")
		return
	}
	list("configs")
	sources := []string{}
	for _, entry := range s.setup.Restore {
		sources = append(sources, entry.Source)
	}
	if home := s.setup.HomeManager; home != nil {
		sources = append(sources, home.Config)
		if home.Settings != nil {
			for _, source := range home.Settings.Files {
				sources = append(sources, source)
			}
		}
	}
	for _, set := range s.setup.ConfigCaptures {
		sources = append(sources, set.PayloadRoot)
	}
	for _, source := range sources {
		if source = bundle.PortableSource(source); source != "." && filepath.IsLocal(filepath.FromSlash(source)) {
			list(source)
		}
	}
}

// openExtractSource opens a file of an unpacked save, and no link that came in its place since.
func openExtractSource(root *os.Root, name string) (io.ReadCloser, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("it is no ordinary file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	if now, err := file.Stat(); err != nil || !os.SameFile(before, now) {
		_ = file.Close()
		return nil, errors.New("another file came in its place")
	}
	return file, nil
}

// placeBefore is where a file or folder of a save was on the old computer.
type placeBefore struct {
	root     string // in the save
	target   string
	registry bool
}

// extractDecision knows what becomes of each file of a save on goos.
type extractDecision struct {
	goos, sourceOS, capturedAt string
	catalog                    map[string]*modules.Module
	saved                      *manifest.SavedElsewhere // as the old computer wrote it
	running                    map[string][]manifest.RestoreEntry
	runningValues              []manifest.RestoreEntry
	sets                       map[string]map[string]bool // the files of a config set, by its folder
	home                       map[string]bool
	staying                    map[string][]manifest.Staying
	owners                     map[string]string
	places                     map[string]placeBefore
	values                     func(file string) ([]bundle.CapturedRegistryValue, error)
}

// fold gives one spelling to the names that the disk of the system does not tell apart.
func (d *extractDecision) fold(name string) string {
	if d.goos == modules.PlatformLinux {
		return name
	}
	return strings.ToLower(name)
}

// decideExtract makes the same projection as a setup and a plan for another computer. It asks nothing of
// the programs and the desktop of this computer.
func decideExtract(save *saveToExtract, goos string) (*extractDecision, *envelope.Error) {
	mf := save.setup
	d := &extractDecision{
		goos: goos, sourceOS: cmp.Or(mf.CaptureOS, save.metadata.OS), capturedAt: cmp.Or(save.metadata.CapturedAt, mf.Captured),
		saved:   &manifest.SavedElsewhere{Version: mf.Version, Restore: mf.Restore, ConfigCaptures: mf.ConfigCaptures, LegacyConfigLanes: mf.LegacyConfigLanes},
		running: map[string][]manifest.RestoreEntry{}, sets: map[string]map[string]bool{}, home: map[string]bool{},
		staying: map[string][]manifest.Staying{}, owners: map[string]string{}, places: map[string]placeBefore{},
	}
	ids, home := modulesWithFiles(mf), mf.HomeManager
	projectTransfer(mf, goos)
	root := resolveRepoRootFn()
	if d.catalog = hostCatalog(nil, root); len(d.catalog) == 0 {
		return nil, catalogUnavailableError(goos, root)
	}
	setup := newRestoreEntryOwners(d.catalog, save.manifest, "")
	setup.away = true
	d.values = setup.registryValues
	setup.noteKeptOnly(mf, "")
	takeSaved(mf, d.catalog, goos, setup)
	staying := stayingOn(mf, d.catalog, goos)
	for _, entry := range restoreOn(mf, d.catalog, goos) {
		if entry.Type == "registry-set" {
			d.runningValues = append(d.runningValues, entry)
		} else if entry.Source != "" {
			at := d.fold(bundle.PortableSource(entry.Source))
			d.running[at] = append(d.running[at], entry)
		}
	}
	for _, item := range staying {
		at := d.fold(bundle.PortableSource(item.Path))
		d.staying[at] = append(d.staying[at], item)
	}
	for _, set := range mf.ConfigCaptures {
		if set.Crossed != nil || !declaresSet(d.catalog[set.ModuleID], set.ConfigSetID) {
			continue
		}
		at := d.fold(bundle.PortableSource(set.PayloadRoot))
		d.sets[at] = map[string]bool{}
		for _, file := range set.PayloadManifest {
			d.sets[at][file.RelativePath] = true
		}
	}
	d.learnOwners(ids)
	d.learnPlaces(home)
	if home != nil && mf.HomeManager != nil && goos != modules.PlatformWindows {
		d.home[d.fold(bundle.PortableSource(home.Config))] = home.Config != ""
		if home.Settings != nil {
			for _, source := range home.Settings.Files {
				d.home[d.fold(bundle.PortableSource(source))] = true
			}
		}
	}
	return d, nil
}

// declaresSet reports whether a version of module has the config set id.
func declaresSet(module *modules.Module, id string) bool {
	return slices.ContainsFunc(configsOf(module, ""), func(config *modules.ConfigDef) bool {
		return slices.ContainsFunc(config.Sets, func(set modules.ConfigSetDef) bool { return set.ID == id })
	})
}

// configsOf gives the declared config sets of module, those of the system first.
func configsOf(module *modules.Module, first string) (configs []*modules.ConfigDef) {
	if module == nil {
		return nil
	}
	add := func(config *modules.ConfigDef) {
		if config != nil {
			configs = append(configs, config)
		}
	}
	if platform := module.PlatformFor(first); platform != nil {
		add(platform.Config)
	}
	add(module.Config)
	for _, goos := range modules.PlatformOSes() {
		if platform := module.PlatformFor(goos); platform != nil && goos != first {
			add(platform.Config)
		}
	}
	return configs
}

// learnOwners notes the module of each folder and file of the save. What the save says comes before what
// the catalogue would have called a folder.
func (d *extractDecision) learnOwners(ids []string) {
	own := func(at, id string) {
		at = d.fold(bundle.PortableSource(at))
		if _, known := d.owners[at]; !known && id != "" && at != "." {
			d.owners[at] = id
		}
	}
	for _, set := range d.saved.ConfigCaptures {
		own(set.PayloadRoot, set.ModuleID)
	}
	for _, lane := range d.saved.LegacyConfigLanes {
		own(lane.PayloadRoot, lane.ModuleID)
	}
	for _, entry := range d.saved.Restore {
		own(entry.Source, resolveRestoreEntryModule(entry, d.catalog))
	}
	for _, id := range ids {
		own(bundle.SavedFolder(d.saved, id), id)
	}
	for _, id := range ids {
		own(bundle.SavedFolder(&manifest.SavedElsewhere{}, id), id)
	}
	known := make([]string, 0, len(d.catalog))
	for id := range d.catalog {
		known = append(known, id)
	}
	slices.Sort(known)
	for _, id := range known {
		own(bundle.SavedFolder(&manifest.SavedElsewhere{}, id), id)
	}
}

// ownerOf gives the module of a file, its folder in the save and the name for a person.
func (d *extractDecision) ownerOf(name string) (id, folder, display string) {
	for at := name; at != "."; at = path.Dir(at) {
		if id = d.owners[d.fold(at)]; id != "" {
			break
		}
	}
	if parts := strings.SplitN(name, "/", 3); len(parts) == 3 && parts[0] == "configs" {
		folder, display = "configs/"+parts[1], parts[1]
	}
	if id != "" {
		display = appName(id, d.catalog[id])
	}
	return id, folder, cmp.Or(display, otherSettingsName)
}

// learnPlaces notes where the old computer had each file and folder.
func (d *extractDecision) learnPlaces(home *manifest.HomeManagerConfig) {
	put := func(root, target string, registry bool) {
		root = bundle.PortableSource(root)
		if _, known := d.places[d.fold(root)]; !known && root != "." && target != "" {
			d.places[d.fold(root)] = placeBefore{root, target, registry}
		}
	}
	for _, entry := range d.saved.Restore {
		if entry.Source != "" {
			put(entry.Source, entry.Target, entry.Type == "registry-import")
		}
	}
	if home != nil && home.Settings != nil {
		for target, source := range home.Settings.Files {
			if !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "~") {
				target = "~/" + target
			}
			put(source, target, false)
		}
	}
	for _, set := range d.saved.ConfigCaptures {
		instance := "${instance.root}"
		for _, config := range configsOf(d.catalog[set.ModuleID], d.sourceOS) {
			for _, detector := range config.InstanceDetectors {
				if detector.ID == set.SourceInstance.DetectorID && detector.Glob != "" {
					instance = detector.Glob
				}
			}
			for _, declared := range config.Sets {
				for _, generation := range declared.Generations {
					if declared.ID != set.ConfigSetID || generation.ID != set.SourceGeneration {
						continue
					}
					for _, restore := range generation.Restore {
						if restore.Source != "" {
							put(path.Join(bundle.PortableSource(set.PayloadRoot), bundle.PortableSource(restore.Source)),
								strings.ReplaceAll(restore.Target, "${instance.root}", instance), restore.Type == "registry-import")
						}
					}
				}
			}
		}
	}
	// A file that no entry restores has only the place where a capture reads it.
	for folder, id := range d.owners {
		module := d.catalog[id]
		if module == nil || path.Dir(folder) != "configs" {
			continue
		}
		capture := module.Capture
		if platform := module.PlatformFor(d.sourceOS); platform != nil && platform.Capture != nil {
			capture = platform.Capture
		}
		if capture == nil {
			continue
		}
		for _, file := range capture.Files {
			put(path.Join(folder, path.Base(bundle.PortableSource(file.Dest))), file.Source, false)
		}
		for _, key := range capture.RegistryKeys {
			put(path.Join(folder, path.Base(bundle.PortableSource(key.Dest))), key.Key, true)
		}
	}
}

// placeOf gives the place of a file of the save and its name below it, "" for the place itself.
func (d *extractDecision) placeOf(name string) (place placeBefore, below string, known bool) {
	for at := name; at != "."; at = path.Dir(at) {
		if place, known = d.places[d.fold(at)]; known {
			return place, strings.TrimPrefix(name[len(at):], "/"), true
		}
	}
	return placeBefore{}, "", false
}

// targets gives every place where a program of the save or of the catalogue reads its settings.
func (d *extractDecision) targets() (targets []string) {
	for _, place := range d.places {
		if !place.registry {
			targets = append(targets, place.target)
		}
	}
	for _, module := range d.catalog {
		entries, _ := module.PlatformEntries(d.goos)
		for _, entry := range entries {
			if entry.Type != "registry-import" && entry.Target != "" {
				targets = append(targets, entry.Target)
			}
		}
	}
	return targets
}

// keptOnly gives the sentence of the rule by which the save only keeps a file.
func (d *extractDecision) keptOnly(name, id string) (string, bool) {
	module := d.catalog[id]
	if module == nil {
		return "", false
	}
	root := bundle.SavedFolder(d.saved, id)
	for _, rule := range module.KeptOnly {
		folder := bundle.KeptOnlyFolder(root, rule)
		if _, matched := bundle.KeptOnlyRelative(folder, name, rule); root != "" && matched {
			return strings.ReplaceAll(rule.Setup, "{path}", modules.Quoted(folder)), true
		}
	}
	return "", false
}

// comes reports whether the save restores the file name here.
func (d *extractDecision) comes(name string) bool {
	if path.Base(name) == registryValuesSaved && path.Dir(path.Dir(name)) == "configs" {
		values, err := d.values(name)
		if err == nil && len(values) > 0 {
			return saysAll(values, nil, d.runningValues)
		}
	}
	for at := name; ; at = path.Dir(at) {
		below := name
		if at != "." {
			below = strings.TrimPrefix(name[len(at):], "/")
		}
		if d.home[d.fold(at)] {
			return true
		}
		if d.sets[d.fold(at)][below] {
			return true
		}
		for _, entry := range d.running[d.fold(at)] {
			if below == "" || (entry.Files == nil || entry.Files[below]) && !leavesOut(entry, below) {
				return true
			}
		}
		if at == "." {
			return false
		}
	}
}

// leavesOut reports whether a restore of the folder of entry passes over below, or over a folder that holds it.
func leavesOut(entry manifest.RestoreEntry, below string) bool {
	for at := below; at != "."; at = path.Dir(at) {
		for _, glob := range entry.Exclude {
			if matched, err := bundle.ConfigPathMatchesExcludeGlob(entry.Target, at, glob); err == nil && matched {
				return true
			}
		}
	}
	return false
}

// why gives the reason of a file that stays.
func (d *extractDecision) why(name, id string) (reason, message string) {
	if message, kept := d.keptOnly(name, id); kept {
		return manifest.StaysKeptOnly, message
	}
	var found *manifest.Staying
	look := func(items []manifest.Staying) {
		for i := range items {
			if items[i].Reason != manifest.StaysKeptOnly && (found == nil || found.Reason == manifest.StaysNoPlace) {
				found = &items[i]
			}
		}
	}
	for at := name; at != "." && found == nil; at = path.Dir(at) {
		look(d.staying[d.fold(at)])
	}
	if path.Base(name) == registryValuesSaved && found == nil {
		values, _ := d.values(name)
		for _, value := range values {
			look(d.staying[d.fold(bundle.PortableSource(value.Key+`\`+value.ValueName))])
		}
		if found == nil && len(values) > 0 {
			return extractByHand, fmt.Sprintf("On %s, Endstate does not restore this list of registry values as a whole.", systemName(d.goos))
		}
	}
	if found != nil && found.Message != "" {
		return found.Reason, found.Message
	}
	return extractByHand, fmt.Sprintf("Nothing in the save restores this file on %s.", systemName(d.goos))
}

// extractProgram is a program with what of it goes into the folder.
type extractProgram struct {
	id, name string
	files    []extractFile
	left     []extractFile // links, and what cannot be read
	values   []extractValue
	restored int // files that the save restores here, and that stay out of the folder
}

type extractFile struct {
	extractSource
	reason, message string
	to              string // below the folder of the program
	row             extractRow
}

// extractRow is a line of the guide: a file, or a folder whose files have the same names in it as before.
type extractRow struct{ name, place, kind string }

type extractValue struct {
	manifest.RestoreEntry
	reason, message string
}

// programs divides the files among the programs that flags select.
func (d *extractDecision) programs(files []extractSource, flags ExtractSettingsFlags) ([]*extractProgram, *envelope.Error) {
	byKey := map[string]*extractProgram{}
	program := func(id, display string) *extractProgram {
		key := cmp.Or(id, "\x00"+display)
		if byKey[key] == nil {
			byKey[key] = &extractProgram{id: id, name: display}
		}
		return byKey[key]
	}
	wanted := parseConfigRestoreFilter(flags.Only)
	selects := func(id string) bool {
		return flags.Only == "" || id != "" && configRestoreFilterIncludes(wanted, id)
	}
	listed := []bundle.CapturedRegistryValue{}
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b extractSource) int { return strings.Compare(a.name, b.name) })
	for _, file := range files {
		id, folder, display := d.ownerOf(file.name)
		if file.name == folder+"/"+registryValuesSaved && file.why == "" {
			values, _ := d.values(file.name)
			listed = append(listed, values...)
		}
		if !selects(id) {
			continue
		}
		p := program(id, display)
		_, kept := d.keptOnly(file.name, id)
		comes := file.why == "" && !kept && d.comes(file.name)
		switch {
		case file.why != "":
			p.left = append(p.left, extractFile{extractSource: file})
		case comes && !flags.All && flags.Only == "":
			p.restored++
		case comes:
			p.files = append(p.files, extractFile{extractSource: file, reason: extractRestored, message: "Endstate also restores this here when you set up the save with restore on."})
		default:
			reason, message := d.why(file.name, id)
			p.files = append(p.files, extractFile{extractSource: file, reason: reason, message: message})
		}
	}
	for _, entry := range d.saved.Restore {
		id := resolveRestoreEntryModule(entry, d.catalog)
		if entry.Type != "registry-set" || !selects(id) || slices.ContainsFunc(listed, func(value bundle.CapturedRegistryValue) bool {
			return registryfile.SameKey(entry.Key, value.Key) && registryfile.SameValueName(entry.ValueName, value.ValueName)
		}) {
			continue
		}
		value := extractValue{RestoreEntry: entry, reason: extractRestored, message: "Endstate also restores this here when you set up the save with restore on."}
		if !saysAll([]bundle.CapturedRegistryValue{{Key: entry.Key, ValueName: entry.ValueName, Existed: true}}, nil, d.runningValues) {
			value.reason, value.message = d.why(entryInSave(entry), id)
		} else if !flags.All && flags.Only == "" {
			continue
		}
		display := otherSettingsName
		if id != "" {
			display = appName(id, d.catalog[id])
		}
		p := program(id, display)
		p.values = append(p.values, value)
	}
	programs := make([]*extractProgram, 0, len(byKey))
	for _, p := range byKey {
		programs = append(programs, p)
	}
	slices.SortFunc(programs, func(a, b *extractProgram) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), strings.Compare(a.id, b.id))
	})
	var missing []string
	for _, name := range strings.Split(flags.Only, ",") {
		name = strings.TrimSpace(name)
		named := parseConfigRestoreFilter(name) // with the id of today for an earlier one
		if len(named) > 0 && !slices.ContainsFunc(programs, func(p *extractProgram) bool { return configRestoreFilterIncludes(named, p.id) }) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "The save has no settings files of these modules: "+strings.Join(missing, ", ")+". Nothing was written.").
			WithRemediation("plan --manifest <save> --target <system> lists the modules of a save.")
	}
	return programs, nil
}

// captureDay gives the day of a time, and "" for a text that is none.
func captureDay(at string) string {
	if when, err := time.Parse(time.RFC3339, at); err == nil {
		return when.Format(time.DateOnly)
	}
	return ""
}
