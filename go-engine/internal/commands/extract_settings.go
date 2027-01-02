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
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// The reasons of ExtractedReason that a plan does not have, beside the manifest.Stays ones.
const (
	extractByHand   = "by_hand"  // nothing in the save restores it here
	extractRestored = "restored" // the save also restores it here
	extractWaits    = "waits_for_program"
)

// The reasons of ExtractLeftOut.
const (
	leftOutLink       = "link"
	leftOutUnreadable = "unreadable"
	leftOutName       = "name_not_storable"
	leftOutNameTaken  = "name_taken"
	leftOutSecret     = "can_hold_password"
)

// loginUnknown is the third value of ExtractedProgram.Login, beside privateFound and privatePossible.
const loginUnknown = "nothing_known"

// The codes of ExtractSettingsResult.Warnings.
const (
	warnCloudFolder      = "cloud_folder"
	warnComputerNotAsked = "computer_not_checked"
)

const (
	extractGuideName    = "READ ME.txt"
	extractValuesName   = "settings.txt"
	registryValuesSaved = "registry-values.json"
	otherSettingsName   = "Other settings of the setup"
	alsoRestored        = "Endstate also restores this here when you set up the save with restore on."
	alsoWaits           = "Endstate did not find the program of this on this computer. It restores this when you set up the save with restore on."
)

// ExtractSettingsFlags are the options of `extract-settings`.
type ExtractSettingsFlags struct {
	From string // a save as a file or an unpacked folder, or the setup file in such a folder
	Out  string
	// Choices is the file with the choices of the person, as in PlanFlags.
	Choices string
	All     bool   // also what the save restores here
	Also    string // the same only of these modules, or folders of the save
	DryRun  bool
}

// ExtractSettingsResult is the data of `extract-settings`.
type ExtractSettingsResult struct {
	DryRun     bool               `json:"dryRun"`
	Folder     string             `json:"folder"` // "" when there is nothing to write
	Guide      string             `json:"guide"`
	System     string             `json:"system"`
	SourceOS   string             `json:"sourceOs"`
	CapturedAt string             `json:"capturedAt"`
	Programs   []ExtractedProgram `json:"programs"`
	Restorable []ExtractCount     `json:"restorable"`
	NotWritten []ExtractLeftOut   `json:"notWritten"`
	Missing    []ExtractMissing   `json:"missing"`
	// MissingRecorded says that the save has a list of the programs without settings, as Missing gives it.
	MissingRecorded bool             `json:"missingRecorded"`
	Warnings        []CommandWarning `json:"warnings"`

	unpacked string // the folder of the save, when it is one
}

// ExtractedProgram is a program with a folder of its own.
type ExtractedProgram struct {
	ModuleID    string            `json:"moduleId"`
	DisplayName string            `json:"displayName"`
	Files       int               `json:"files"`
	Values      int               `json:"values"` // in extractValuesName, which is not one of Files
	Folder      string            `json:"folder"`
	Login       string            `json:"login"` // privateFound, privatePossible or loginUnknown
	Reasons     []ExtractedReason `json:"reasons"`
}

// ExtractedReason says why files and values of a program did not come.
type ExtractedReason struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Files   int    `json:"files"`
	Values  int    `json:"values"`
}

// ExtractCount is a program with settings that are not in the folder: the save restores them here, or the choices
// leave them out.
type ExtractCount struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName"`
	Files       int    `json:"files"`
	Values      int    `json:"values"`
	// WaitsForProgram says that the setup has the program, and this computer has no copy that Endstate knows.
	WaitsForProgram bool `json:"waitsForProgram"`
	// LeftOut says that the choices leave out the program, or the app that has these settings, and that they would
	// come without that.
	LeftOut bool `json:"leftOut"`
}

// ExtractLeftOut is a file or a value, or a folder that cannot be read, that is neither restored nor written.
type ExtractLeftOut struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName"`
	Path        string `json:"path"`
	Reason      string `json:"reason"`
	Message     string `json:"message"`
}

// ExtractMissing is a program whose settings the save says it does not have, or with Part only in part.
// With Unread the capture could not read them all. ModuleID is manifest.AllSettings for a capture that read none.
type ExtractMissing struct {
	ModuleID    string `json:"moduleId"`
	DisplayName string `json:"displayName"`
	Part        bool   `json:"part"`
	Unread      bool   `json:"unread"`
}

func (r *ExtractSettingsResult) String() string {
	var p page
	switch {
	case r.Folder == "" && slices.ContainsFunc(r.Restorable, func(program ExtractCount) bool { return program.WaitsForProgram || program.LeftOut }):
		p.line("Nothing was written. The settings below come later or are left out. --also <module> or --all writes them.")
	case r.Folder == "":
		p.line("Nothing was written: no settings stay behind that Endstate can write.")
	case r.DryRun:
		p.line("Nothing was written yet. The settings would be in: " + r.Folder)
	default:
		p.line("Settings written to: " + r.Folder)
		p.line("Start with:          " + r.Guide)
	}
	if r.Folder != "" {
		p.line(extractReadFirst)
		p.line(extractDeleteCopy)
	}
	for _, program := range r.Programs {
		p.section(program.DisplayName + " (" + amounts(program.Files, program.Values) + ")")
		for _, reason := range program.Reasons {
			p.put("  ", reason.Message)
		}
		p.put("  ", loginSentence(program.Login))
	}
	for _, group := range []struct {
		waits, leftOut bool
		title          string
	}{
		{false, false, "Endstate restores these here (%d). --also <module> or --all writes them too"},
		{true, false, "These wait for their program (%d), which Endstate did not find on this computer. They come when you set up the save. --also <module> or --all writes them too"},
		{false, true, "Left out by your choices (%d). --also <module> or --all writes them"},
	} {
		programs := slices.DeleteFunc(slices.Clone(r.Restorable), func(program ExtractCount) bool {
			return program.WaitsForProgram != group.waits || program.LeftOut != group.leftOut
		})
		if len(programs) == 0 {
			continue
		}
		p.section(fmt.Sprintf(group.title, len(programs)))
		for _, program := range programs {
			p.put("  ", label(program.DisplayName, strings.TrimPrefix(program.ModuleID, "apps."))+": "+amounts(program.Files, program.Values))
		}
	}
	if len(r.NotWritten) > 0 {
		p.section(fmt.Sprintf("Not written (%d)", len(r.NotWritten)))
		for _, left := range r.NotWritten {
			p.put("  ", left.Path+": "+left.Message)
		}
		if r.Guide == "" { // which says it else
			p.line(r.wayToTheRest())
		}
	}
	if len(r.Missing) > 0 {
		p.section(fmt.Sprintf("Not in the save (%d)", len(r.Missing)))
		for _, missing := range r.Missing {
			p.put("  ", missing.sentence())
		}
		p.line(r.missingLimit())
	} else {
		p.section(r.missingLimit())
	}
	p.warnings(r.Warnings)
	return strings.TrimSuffix(p.String(), "\n")
}

func (m ExtractMissing) sentence() string {
	switch {
	case m.ModuleID == manifest.AllSettings:
		return m.DisplayName + ": the capture had no catalogue, so it could not look for settings."
	case m.Part && m.Unread:
		return m.DisplayName + ": the capture could not read all of its settings."
	case m.Part:
		return m.DisplayName + ": the save has only a part of its settings."
	case m.Unread:
		return m.DisplayName + ": the save has none of its settings, because the capture could not read them."
	}
	return m.DisplayName + ": the save has none of its settings."
}

// wayToTheRest says how a person gets a file that was not written.
func (r *ExtractSettingsResult) wayToTheRest() string {
	if r.unpacked != "" {
		return "To get such a file, open the folder of the save, " + quoted(r.unpacked) + ", and go to the place."
	}
	return "To get such a file, copy the save and change the ending of the copy to .zip. Open it as an archive and go to the place. A locked save has to be unlocked first. Delete the copy afterwards."
}

// missingLimit says what the list of missing programs does not tell.
func (r *ExtractSettingsResult) missingLimit() string {
	if !r.MissingRecorded {
		return "This save does not record which programs it has no settings of. So a program of the old computer that is not named here can have settings that are not in the save."
	}
	return "Endstate knows the settings of some programs only. The save has no settings of another program, and does not name it here."
}

// amounts counts files and single settings in words.
func amounts(files, values int) string {
	var words []string
	if files > 0 || values == 0 {
		words = append(words, countOf(files, "file"))
	}
	if values > 0 {
		words = append(words, countOf(values, "single setting"))
	}
	return strings.Join(words, ", ")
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
	result := &ExtractSettingsResult{
		DryRun: flags.DryRun, System: goos,
		Programs: []ExtractedProgram{}, Restorable: []ExtractCount{}, NotWritten: []ExtractLeftOut{}, Missing: []ExtractMissing{}, Warnings: []CommandWarning{},
	}
	if flags.Choices != "" {
		if _, err := os.Stat(flags.Choices); errors.Is(err, fs.ErrNotExist) {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "The file of --choices does not exist: "+flags.Choices).
				WithRemediation("Check the path, or leave out --choices.")
		}
	}
	plan, failure := extractPlanFn(save.manifest, flags.Choices, false)
	if failure != nil { // the rest is still an answer
		if root := resolveRepoRootFn(); flags.Choices != "" {
			if _, err := modules.LoadPreferences(root, goos, flags.Choices, hostCatalog(nil, root)); err != nil {
				return nil, envelope.NewError(envelope.ErrManifestValidationError, err.Error())
			}
		}
		plan = nil
		message := "Endstate could not check which programs are on this computer: " + failure.Message +
			" So settings that wait for a program can be missing here. Try again, or take everything with --all."
		if flags.Choices != "" {
			message += " This answer also does not show what the choices leave out."
		}
		result.Warnings = append(result.Warnings, CommandWarning{Code: warnComputerNotAsked, Message: message})
	}
	var chosen *PlanResult
	if plan != nil && plan.skips {
		chosen = plan
		if plan, failure = extractPlanFn(save.manifest, flags.Choices, true); failure != nil {
			plan = chosen // what they leave out counts as something that would come
			result.Warnings = append(result.Warnings, CommandWarning{Code: warnComputerNotAsked, Message: "Endstate could not check what would come to this computer without your choices: " + failure.Message +
				" So settings that do not come can be missing here. Try again, or take everything with --all."})
		}
	}
	decided, failure := decideExtract(save, goos, plan)
	if failure != nil {
		return nil, failure
	}
	decided.chosen = chosen
	programs, failure := decided.programs(save.files, flags)
	if failure != nil {
		return nil, failure
	}
	result.SourceOS, result.CapturedAt, result.Missing = decided.sourceOS, decided.capturedAt, append(result.Missing, decided.missing...)
	result.MissingRecorded = decided.missingRecorded
	if save.folder != "" {
		result.unpacked = oldPlace(save.folder, runtime.GOOS) // without the name of the account, as the other places
	}
	if failure := refuseExtractTarget(out, save.folder, goos, decided.targets()); failure != nil {
		return nil, failure
	}
	if failure := writeExtract(out, programs, decided, result); failure != nil {
		return nil, failure
	}
	return result, nil
}

// extractPlanFn asks this computer what a setup would bring. noSkips passes over each choice that leaves out an app.
// Tests replace it.
var extractPlanFn = func(setup, choices string, noSkips bool) (*PlanResult, *envelope.Error) {
	answer, failure := RunPlan(PlanFlags{Manifest: setup, Choices: choices, noSkips: noSkips})
	if failure != nil {
		return nil, failure
	}
	return answer.(*PlanResult), nil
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
		name = filepath.ToSlash(name)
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
	guessed  bool // only the capture of today gives the place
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
	plan                       *PlanResult               // without the choices that leave out an app. nil when it gave no answer
	chosen                     *PlanResult               // with them. nil when there are none
	blocked                    map[string]CommandWarning // what an entry would restore, if this computer were ready
	settings                   []manifest.PortableSetting
	inFiles                    map[string]bool // by settingName, the settings that a file of the save brings
	homeManager                *manifest.HomeManagerConfig
	homeComes                  bool
	missing                    []ExtractMissing
	missingRecorded            bool
	apps                       []manifest.App
	absent                     map[string]bool // the modules whose program the setup has and this computer does not
}

// name gives the name of the program of the module id.
func (d *extractDecision) name(id string) string {
	if module := d.module(id); module != nil {
		id = module.ID
	}
	return appNameIn(id, d.catalog, d.apps)
}

// module gives the module of the catalogue that the module id of the save is today. It is the one way from a
// name of a save to the catalogue, because an earlier version can have given the name.
func (d *extractDecision) module(id string) *modules.Module {
	if holders := modules.HoldersOf(d.catalog, id); len(holders) > 0 {
		return holders[0]
	}
	return nil
}

// canHoldPrivate says whether the settings of the module id can hold private text, by each module that has them today.
func (d *extractDecision) canHoldPrivate(id string) bool {
	holders := modules.HoldersOf(d.catalog, id)
	return len(holders) == 0 || slices.ContainsFunc(holders, func(module *modules.Module) bool { return canHoldPrivate(module.ID, module) })
}

// at is the spelling of a name of the save in the lists of d.
func (d *extractDecision) at(name string) string { return d.fold(bundle.PortableSource(name)) }

// notReady says why this computer does not get the settings of a module now. placed is for files that
// the catalogue takes to another place than that of the old computer.
func (d *extractDecision) notReady(id string, placed bool) (why CommandWarning, known bool) {
	if d.plan == nil {
		return why, false
	}
	if why, known = d.plan.held[modules.CurrentID(id)]; !known && placed {
		why, known = d.plan.waits[id]
	}
	return why, known
}

// outByChoice reports whether the choices leave out the program of the module id. What of its settings would not come
// without that choice either, comes tells.
func (d *extractDecision) outByChoice(id string) bool {
	if id == "" || d.chosen == nil {
		return false
	}
	current := modules.CurrentID(id)
	_, heldNow := d.chosen.held[current]
	_, held := d.plan.held[current]
	_, waitsNow := d.chosen.waits[id]
	_, waits := d.plan.waits[id]
	return d.chosen.leftOut[current] || heldNow && !held || waitsNow && !waits
}

// fold gives one spelling to the names that the disk of the system does not tell apart.
func (d *extractDecision) fold(name string) string {
	if d.goos == modules.PlatformLinux {
		return name
	}
	return strings.ToLower(name)
}

// decideExtract makes the same projection as a setup. What depends on the programs of this computer comes
// from plan.
func decideExtract(save *saveToExtract, goos string, plan *PlanResult) (*extractDecision, *envelope.Error) {
	mf := save.setup
	d := &extractDecision{
		goos: goos, sourceOS: cmp.Or(mf.CaptureOS, save.metadata.OS), capturedAt: cmp.Or(save.metadata.CapturedAt, mf.Captured),
		saved:   &manifest.SavedElsewhere{Version: mf.Version, Restore: mf.Restore, ConfigCaptures: mf.ConfigCaptures, LegacyConfigLanes: mf.LegacyConfigLanes},
		running: map[string][]manifest.RestoreEntry{}, sets: map[string]map[string]bool{}, home: map[string]bool{},
		staying: map[string][]manifest.Staying{}, owners: map[string]string{}, places: map[string]placeBefore{},
		plan: plan, blocked: map[string]CommandWarning{}, settings: mf.Settings, homeManager: mf.HomeManager, apps: mf.Apps,
	}
	ids, home, missing, unread := modulesWithFiles(mf), mf.HomeManager, mf.MissingSettings, mf.UnreadSettings
	projectTransfer(mf, goos)
	root := resolveRepoRootFn()
	if d.catalog = hostCatalog(nil, root); len(d.catalog) == 0 {
		return nil, catalogUnavailableError(goos, root)
	}
	d.absent = plan.absentPrograms(d.catalog)
	setup := newRestoreEntryOwners(d.catalog, save.manifest, "")
	setup.away = true
	d.values = setup.registryValues
	setup.noteKeptOnly(mf, "")
	takeSaved(mf, d.catalog, goos, setup)
	staying := stayingOn(mf, d.catalog, goos)
	for _, entry := range restoreOn(mf, d.catalog, goos) {
		if why, waits := d.notReady(resolveRestoreEntryModule(entry, d.catalog), entry.Place != ""); waits {
			d.blocked[d.at(entryInSave(entry))] = why
		} else if entry.Type == "registry-set" {
			d.runningValues = append(d.runningValues, entry)
		} else if entry.Source != "" {
			at := d.at(entry.Source)
			d.running[at] = append(d.running[at], entry)
		}
	}
	for _, item := range staying {
		at := d.at(item.Path)
		d.staying[at] = append(d.staying[at], item)
	}
	for _, set := range mf.ConfigCaptures {
		if set.Crossed != nil || !declaresSet(d.module(set.ModuleID), set.ConfigSetID) {
			continue
		}
		at := d.at(set.PayloadRoot)
		if why, waits := d.notReady(set.ModuleID, false); waits {
			d.blocked[at] = why
			continue
		}
		d.sets[at] = map[string]bool{}
		for _, file := range set.PayloadManifest {
			d.sets[at][file.RelativePath] = true
		}
	}
	d.inFiles = map[string]bool{}
	for _, setting := range d.settings {
		d.inFiles[nameOfSaved(setting)] = true
	}
	for _, setting := range mf.Settings {
		delete(d.inFiles, nameOfSaved(setting))
	}
	d.learnOwners(ids)
	d.learnPlaces(home)
	d.learnMissing(missing, unread, ids)
	if d.homeComes = home != nil && mf.HomeManager != nil && goos != modules.PlatformWindows; d.homeComes {
		d.home[d.at(home.Config)] = home.Config != ""
		if home.Settings != nil {
			for _, source := range home.Settings.Files {
				d.home[d.at(source)] = true
			}
		}
	}
	return d, nil
}

// learnMissing notes what the save says of settings that it does not have. ids are the modules with files.
func (d *extractDecision) learnMissing(missing *manifest.MissingSettings, unread, ids []string) {
	note := func(id string, part, unread bool) {
		id = modules.CurrentID(id)
		if at := slices.IndexFunc(d.missing, func(known ExtractMissing) bool { return known.ModuleID == id }); at >= 0 {
			d.missing[at].Unread = d.missing[at].Unread || unread
			return
		}
		name := d.name(id)
		if id == manifest.AllSettings {
			name = "All programs"
		}
		d.missing = append(d.missing, ExtractMissing{ModuleID: id, DisplayName: name, Part: part, Unread: unread})
	}
	if missing != nil {
		d.missingRecorded = !missing.Partly
		for _, id := range missing.All {
			note(id, false, false)
		}
		for _, id := range missing.Some {
			note(id, true, false)
		}
	}
	for _, id := range unread {
		note(id, slices.Contains(ids, id) || slices.ContainsFunc(d.settings, func(setting manifest.PortableSetting) bool { return setting.ModuleID == id }), true)
	}
}

func nameOfSaved(setting manifest.PortableSetting) string {
	return settingName(portable.Result{AppID: setting.AppID, ModuleID: setting.ModuleID, ID: setting.ID})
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
		at = d.at(at)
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
	for id, module := range d.catalog {
		known = append(known, id)
		for _, former := range module.Former {
			known = append(known, former.Module)
		}
	}
	for id := range modules.Renamed() {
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
		display = d.name(id)
	}
	return id, folder, cmp.Or(display, otherSettingsName)
}

// learnPlaces notes where the old computer had each file and folder.
func (d *extractDecision) learnPlaces(home *manifest.HomeManagerConfig) {
	add := func(root, target string, registry, guessed bool) {
		root = bundle.PortableSource(root)
		if _, known := d.places[d.fold(root)]; !known && root != "." && target != "" {
			d.places[d.fold(root)] = placeBefore{root, target, registry, guessed}
		}
	}
	put := func(root, target string, registry bool) { add(root, target, registry, false) }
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
		for _, config := range configsOf(d.module(set.ModuleID), d.sourceOS) {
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
		module := d.module(id)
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
			add(path.Join(folder, path.Base(bundle.PortableSource(file.Dest))), file.Source, false, true)
		}
		for _, key := range capture.RegistryKeys {
			add(path.Join(folder, path.Base(bundle.PortableSource(key.Dest))), key.Key, true, true)
		}
	}
}

// placeOf gives the place of a file of the save and its name below it, "" for the place itself. What the save
// says of a folder comes before a guess about a file in it.
func (d *extractDecision) placeOf(name string) (place placeBefore, below string, known bool) {
	for at := name; at != "." && at != "/"; at = path.Dir(at) {
		if found, is := d.places[d.fold(at)]; is && (!known || !found.guessed) {
			place, below, known = found, strings.TrimPrefix(name[len(at):], "/"), true
			if !found.guessed {
				break
			}
		}
	}
	return place, below, known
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
	module := d.module(id)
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
	if isValueList(name) {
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
	waits := func(name string) (why CommandWarning, known bool) {
		for at := d.at(name); at != "." && at != "/" && !known; at = path.Dir(at) {
			why, known = d.blocked[at]
		}
		return why, known
	}
	if why, known := waits(name); known {
		return why.Code, why.Message
	}
	var found *manifest.Staying
	look := func(items []manifest.Staying) {
		for i := range items {
			if items[i].Reason != manifest.StaysKeptOnly && (found == nil || found.Reason == manifest.StaysNoPlace) {
				found = &items[i]
			}
		}
	}
	for at := d.at(name); at != "." && at != "/" && found == nil; at = path.Dir(at) {
		look(d.staying[at])
	}
	if path.Base(name) == registryValuesSaved && found == nil {
		values, _ := d.values(name)
		for _, value := range values {
			if why, known := waits(value.Key + `\` + value.ValueName); known {
				return why.Code, why.Message
			}
			look(d.staying[d.at(value.Key+`\`+value.ValueName)])
		}
		if found == nil && len(values) > 0 {
			return extractByHand, fmt.Sprintf("On %s, Endstate does not restore this list of registry values as a whole.", systemName(d.goos))
		}
	}
	if found != nil && found.Message != "" {
		return found.Reason, found.Message
	}
	return extractByHand, fmt.Sprintf("Nothing in the save restores this on %s.", systemName(d.goos))
}

// extractProgram is a program with what of it goes into the folder.
type extractProgram struct {
	id, name string
	files    []extractFile
	values   []extractValue
	left     []extractSource // why says the reason of each
	restored ExtractCount    // what the save restores here, and that stays out of the folder
	leftOut  ExtractCount    // what the choices leave out, and that stays out of the folder too
}

type extractFile struct {
	extractSource
	reason, message string
	to              string // below the folder of the program
	row             extractRow
	alone           extractRow     // its line when row would be one for this file only
	values          []extractValue // in the file that Endstate makes of them
}

// extractRow is a line of the guide: a file, or a folder whose files have the same names in it as before.
// before is the name of a file that got another ending.
// ended is for a folder of which this line has the files that had this ending and got another one.
type extractRow struct{ name, before, place, kind, ended string }

// extractValue is a single setting of the setup, which is in no file.
type extractValue struct {
	name, value, kind, place string
	reason, message          string
}

// extractChoice is a name of --also.
type extractChoice struct {
	text  string
	ids   map[string]struct{}
	found bool
}

// programs divides the settings of the save among its programs.
func (d *extractDecision) programs(files []extractSource, flags ExtractSettingsFlags) ([]*extractProgram, *envelope.Error) {
	byKey := map[string]*extractProgram{}
	program := func(id, display string) *extractProgram {
		key := cmp.Or(id, "\x00"+display)
		if byKey[key] == nil {
			byKey[key] = &extractProgram{id: id, name: display}
		}
		return byKey[key]
	}
	var also []*extractChoice
	for _, text := range strings.Split(flags.Also, ",") {
		if text = strings.TrimSpace(text); text != "" {
			also = append(also, &extractChoice{text: text, ids: parseConfigRestoreFilter(text)}) // with the id of today for an earlier one
		}
	}
	chosen := func(id, folder string) bool {
		some := flags.All
		for _, choice := range also {
			if id != "" && configRestoreFilterIncludes(choice.ids, id) || folder != "" && strings.EqualFold(path.Base(folder), choice.text) {
				choice.found, some = true, true
			}
		}
		return some
	}
	secrets, known := map[string]*bundle.SaveSecrets{}, bundle.SecretsOfCatalog(d.catalog)
	secretsOf := func(id string) *bundle.SaveSecrets {
		if secrets[id] == nil {
			secrets[id] = known.Of(id)
		}
		return secrets[id]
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
		p, add := program(id, display), chosen(id, folder)
		_, kept := d.keptOnly(file.name, id)
		comes := file.why == "" && !kept && d.comes(file.name)
		out := d.outByChoice(id)
		switch {
		case file.why != "":
			p.left = append(p.left, file)
		case comes && !out && !add:
			p.restored.Files++
		case d.holdsSecret(file, secretsOf(id)):
			file.why = leftOutSecret
			p.left = append(p.left, file)
		case comes && out && !add:
			p.leftOut.Files++
		case comes && out:
			p.files = append(p.files, extractFile{extractSource: file, reason: modules.ReasonExcluded, message: d.leftOutWords(id, false)})
		case comes:
			reason, message := d.alsoComes(id)
			p.files = append(p.files, extractFile{extractSource: file, reason: reason, message: message})
		default:
			reason, message := d.why(file.name, id)
			if out {
				message += " " + d.leftOutWords(id, true)
			}
			p.files = append(p.files, extractFile{extractSource: file, reason: reason, message: message})
		}
	}
	put := func(p *extractProgram, value extractValue, comes, out, add bool) {
		switch {
		case comes && out && !add:
			p.leftOut.Values++
			return
		case comes && !add:
			p.restored.Values++
			return
		case comes && out:
			value.reason, value.message = modules.ReasonExcluded, d.leftOutWords(p.id, false)
		case comes:
			value.reason, value.message = d.alsoComes(p.id)
		case out:
			value.message += " " + d.leftOutWords(p.id, true)
		}
		p.values = append(p.values, value)
	}
	for _, entry := range d.saved.Restore {
		if entry.Type != "registry-set" || slices.ContainsFunc(listed, func(value bundle.CapturedRegistryValue) bool {
			return registryfile.SameKey(entry.Key, value.Key) && registryfile.SameValueName(entry.ValueName, value.ValueName)
		}) {
			continue
		}
		id, display := resolveRestoreEntryModule(entry, d.catalog), otherSettingsName
		if id != "" {
			display = d.name(id)
		}
		p, add := program(id, display), chosen(id, "")
		comes := saysAll([]bundle.CapturedRegistryValue{{Key: entry.Key, ValueName: entry.ValueName, Existed: true}}, nil, d.runningValues)
		out := d.outByChoice(id)
		if (add || !comes || out) && secretsOf(id).HoldsValue(entry.Key, entry.ValueName) {
			p.left = append(p.left, extractSource{name: entryInSave(entry), why: leftOutSecret})
			continue
		}
		value := extractValue{name: cmp.Or(entry.ValueName, "(the value without a name)"), value: entry.Data, kind: entry.ValueType, place: entry.Key}
		if !comes {
			value.reason, value.message = d.why(entryInSave(entry), id)
		}
		put(p, value, comes, out, add)
	}
	stays, staysNow := d.plan.stayingPreferences(), d.chosen.stayingPreferences()
	for _, setting := range d.settings {
		value := extractValue{name: setting.ID, value: readableValue(setting.Value)}
		name := nameOfSaved(setting)
		why, known := stays[name]
		blocked, waits := d.notReady(setting.ModuleID, d.inFiles[name])
		comes := known && why == "" || !known && !waits && d.inFiles[name]
		switch {
		case comes:
		case known:
			value.reason, value.message = why, "Endstate does not set this here: "+cmp.Or(extractWords[why], because("", why))+"."
		case waits:
			value.reason, value.message = blocked.Code, blocked.Message
		case d.plan == nil:
			value.reason, value.message = extractByHand, "Endstate could not check whether this comes to this computer."
		default:
			value.reason, value.message = d.why(setting.ID, setting.ModuleID)
		}
		now, listed := staysNow[name]
		out := d.outByChoice(setting.ModuleID) || d.chosen != nil && known && comes && (!listed || now != "") // only its app is left out
		put(program(setting.ModuleID, d.name(setting.ModuleID)), value, comes, out, chosen(setting.ModuleID, ""))
	}
	for _, value := range homeValues(d.homeManager) {
		value.reason, value.message = manifest.StaysNoPlace, "Home Manager, which has this setting, does not run on "+systemName(d.goos)+"."
		put(program("", homeManagerName), value, d.homeComes, false, chosen("", homeManagerName))
	}
	programs := make([]*extractProgram, 0, len(byKey))
	for _, p := range byKey {
		programs = append(programs, p)
	}
	slices.SortFunc(programs, func(a, b *extractProgram) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), strings.Compare(a.id, b.id))
	})
	var missing []string
	for _, choice := range also {
		if !choice.found {
			missing = append(missing, choice.text)
		}
	}
	if len(missing) > 0 {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "The save has no settings of: "+strings.Join(missing, ", ")+". Nothing was written.").
			WithRemediation("Leave out --also and add --dry-run to see the programs of the save.")
	}
	return programs, nil
}

// extractWords are the reasons of a preference for a reader who knows nothing of Endstate.
var extractWords = map[string]string{
	"invalid_setting":           "this version of Endstate does not know the value that the save has",
	"setting_owner_unavailable": "the program was not found on this computer",
}

// leftOutWords says that the choices leave out the program of the module id. also is for a second reason.
func (d *extractDecision) leftOutWords(id string, also bool) string {
	if also {
		return fmt.Sprintf("Your choices also leave out %s.", d.name(id))
	}
	return fmt.Sprintf("Your choices leave out %s, or its app. Without that, Endstate restores this here.", d.name(id))
}

// alsoComes gives the reason of something that is in the folder although the save restores it.
func (d *extractDecision) alsoComes(id string) (reason, message string) {
	if d.absent[modules.CurrentID(id)] {
		return extractWaits, alsoWaits
	}
	return extractRestored, alsoRestored
}

// noteLeftOut notes what the choices leave out. lanes are those of files from another system, after the rule of a
// setup took out the ones of such apps.
func (r *PlanResult) noteLeftOut(placement *hostPlacement, lanes []configRestoreLegacyLane, catalog map[string]*modules.Module) {
	if placement == nil {
		return
	}
	r.skips = slices.ContainsFunc(placement.skipped, func(row modules.AppResolution) bool { return row.Held })
	r.leftOut = map[string]bool{}
	for id := range placement.leftOutModules() {
		r.leftOut[modules.CurrentID(id)] = true
	}
	for _, lane := range lanes {
		if m := catalog[lane.moduleID]; m != nil && !lane.selected && lane.reason == "" && slices.ContainsFunc(placement.excluded, m.Owns) {
			r.leftOut[modules.CurrentID(lane.moduleID)] = true
		}
	}
}

// absentPrograms gives the modules of which the setup has a program and this computer has none, because its
// install failed or did not run yet.
func (r *PlanResult) absentPrograms(catalog map[string]*modules.Module) map[string]bool {
	if r == nil {
		return nil
	}
	actions := actionsOfPlan(r.Actions)
	absent := modulesOfActions(actions, r.apps, catalog, func(ApplyAction) bool { return true })
	for id := range modulesOfActions(actions, r.apps, catalog, func(a ApplyAction) bool { return a.isThere(false) }) {
		delete(absent, id)
	}
	return absent
}

// maxSecretFile limits what is read to see whether a login was taken out of a file.
const maxSecretFile = 64 << 20

// holdsSecret reports whether a capture of today leaves out file because it can hold a password.
func (d *extractDecision) holdsSecret(file extractSource, secrets *bundle.SaveSecrets) bool {
	read := func() ([]byte, error) {
		in, err := file.open()
		if err != nil {
			return nil, err
		}
		defer in.Close()
		content, err := io.ReadAll(io.LimitReader(in, maxSecretFile+1))
		if len(content) > maxSecretFile {
			err = errors.New("the file is too large")
		}
		return content, err
	}
	if isValueList(file.name) {
		values, err := d.values(file.name)
		return err != nil && secrets.HoldsRegistry() || slices.ContainsFunc(values, func(value bundle.CapturedRegistryValue) bool { return secrets.HoldsValue(value.Key, value.ValueName) })
	}
	place, below, known := d.placeOf(file.name)
	if export := strings.EqualFold(path.Ext(file.name), ".reg"); place.registry || export {
		if secrets.HoldsExport(read) {
			return true
		}
		if place.registry || !known {
			return false
		}
	}
	at := oldPlace(strings.TrimSuffix(place.target+"/"+below, "/"), d.sourceOS)
	switch {
	case !known:
		return secrets.HoldsUnplaced()
	case place.guessed:
		return secrets.HoldsGuess(at, read)
	}
	return secrets.HoldsFile(at, read)
}

// isValueList reports whether the file name is the list of registry values of a module.
func isValueList(name string) bool {
	return path.Base(name) == registryValuesSaved && path.Dir(path.Dir(name)) == "configs"
}

// stayingPreferences gives, by settingName, why a plan does not set a preference, and "" for one that it sets.
func (r *PlanResult) stayingPreferences() map[string]string {
	stays := map[string]string{}
	if r == nil {
		return stays
	}
	waits := r.preferenceWaits()
	for _, setting := range r.Settings {
		why := ""
		if !success(setting.Status, setting.Reason, true) && waits.why(setting) == "" {
			why = cmp.Or(setting.Reason, setting.Status)
		}
		stays[settingName(setting)] = why
	}
	return stays
}

// readableValue writes a value of a setup without the marks of JSON around a text.
func readableValue(value json.RawMessage) string {
	var text string
	if json.Unmarshal(value, &text) == nil {
		return text
	}
	return string(value)
}

// homeValues gives each option of Home Manager in the setup. Its files are settings files of the save.
func homeValues(home *manifest.HomeManagerConfig) (values []extractValue) {
	if home == nil {
		return nil
	}
	add := func(name, value string) {
		if value != "" {
			values = append(values, extractValue{name: name, value: value})
		}
	}
	add("flake", home.Flake)
	for _, secret := range home.Secrets { // the setup has only the place of the secret
		place := secret.Path
		if secret.Env != "" {
			place += " (in " + secret.Env + ")"
		}
		add("secrets."+secret.Name, place)
	}
	if home.Settings == nil {
		return values
	}
	options := *home.Settings
	options.Files = nil
	data, err := json.Marshal(options)
	if err != nil {
		return values
	}
	var divide func(name string, data json.RawMessage)
	divide = func(name string, data json.RawMessage) {
		var parts map[string]json.RawMessage
		if json.Unmarshal(data, &parts) != nil || len(parts) == 0 {
			if name != "" {
				add(name, readableValue(data))
			}
			return
		}
		for _, part := range slices.Sorted(maps.Keys(parts)) {
			divide(strings.TrimPrefix(name+"."+part, "."), parts[part])
		}
	}
	divide("", data)
	return values
}

// captureDay gives the day of a time, and "" for a text that is none.
func captureDay(at string) string {
	if when, err := time.Parse(time.RFC3339, at); err == nil {
		return when.Format(time.DateOnly)
	}
	return ""
}
