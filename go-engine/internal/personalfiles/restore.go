// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Where the files go.
const (
	TargetSameFolders = "same-folders" // the matching folder of this system
	TargetOwnFolder   = "own-folder"   // From <computer> in the home folder
)

// reserve is the space that a computer keeps after a restore.
const reserve = 5_000_000_000

var (
	ErrTarget    = errors.New("the files can go to same-folders or own-folder")
	ErrJournal   = errors.New("the state folder cannot hold the record of the run")
	ErrHomeFull  = errors.New("the disk of this computer is full")
	ErrNoRestore = errors.New("there is no run that brought files to this computer")
	ErrWasUndone = errors.New("the files of this run were taken back before")
)

// RestoreOptions say what to bring and where.
type RestoreOptions struct {
	From     string // the folder of a copy
	DiskID   string // the ID of the disk that must hold it; "" when the caller knows none
	Target   string // empty takes the same folders, but not one that a cloud service manages
	Places   []string
	DryRun   bool
	Progress func(Progress)
}

// Destination is where one place goes.
type Destination struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// CloudService manages Path. OfferedInstead is the folder of the system that a cloud
	// service manages, when the files go elsewhere because of that.
	CloudService   string `json:"cloudService,omitempty"`
	OfferedInstead string `json:"systemFolder,omitempty"`
	Count
	Problem string `json:"problem,omitempty"`
}

// FolderCount counts files in one folder of the disk.
type FolderCount struct {
	Folder string `json:"folder"`
	Files  int64  `json:"files"`
}

// VolumeSpace is the space on one volume of this computer.
type VolumeSpace struct {
	Path string `json:"path"`
	Space
}

// RestoreResult is the answer of files restore.
type RestoreResult struct {
	State    string `json:"state"`
	Stopped  string `json:"stopped,omitempty"`
	RunID    string `json:"runId,omitempty"`
	From     string `json:"from"`
	Computer string `json:"computer"`
	Account  string `json:"account"`
	Date     string `json:"date"`
	// Check is the state of the check on the old computer.
	Check string `json:"check"`
	// Chosen is what the newest run on the old computer was asked to copy.
	Chosen Count `json:"chosen"`
	// Offered is what the lists name in the selected places.
	Offered Count `json:"offered"`
	Brought Count `json:"brought"`
	// AlreadyHere have the same content on this computer; nothing was written for them.
	AlreadyHere Count `json:"alreadyHere"`
	// BothKept are brought files whose name existed with other content.
	BothKept      Renamed `json:"bothKept"`
	ChangedNames  Renamed `json:"changedNames"`
	OlderVersions Renamed `json:"olderVersions"`
	// OnlyEarlier are offered files that the newest run did not list.
	OnlyEarlier Count     `json:"onlyEarlier"`
	NotBrought  []LeftOut `json:"notBrought"`
	// Of the newest run on the old computer: files that it did not finish, and files that it
	// did not copy, by reason.
	NotFinished int64     `json:"notFinished"`
	NotCopied   []LeftOut `json:"notCopied"`
	// NotInCopy are the IDs of the usual places that no run on the old computer had.
	NotInCopy []string `json:"notInCopy"`
	// StillOpen is what else did not come along in the selected places, also in earlier runs,
	// and each place that the person named and that is not in the copy.
	StillOpen []StillOpen `json:"stillOpen"`
	// WithoutEntry are files in the copy that no list names. They stay on the disk.
	WithoutEntry        int64         `json:"withoutEntry"`
	WithoutEntryFolders []FolderCount `json:"withoutEntryFolders"`
	Destinations        []Destination `json:"destinations"`
	Space               []VolumeSpace `json:"space"`
	Warnings            []string      `json:"warnings"`
	// ComputerStart changes only when this computer starts, and is "" when the system does not say it.
	// A sleep, and on Windows "Shut down" with fast startup, leave it as it is.
	ComputerStart string `json:"computerStart"`
	// TerminalHint tells a person at a terminal what to do after disk_not_flushed. An app does not
	// show it.
	TerminalHint string `json:"terminalHint,omitempty"`
}

// Again says how to go on with this restore, as the end of a sentence.
func (r *RestoreResult) Again() string {
	return again(r.Warnings, "restart this computer, then ", "run the same command again.", " Do not erase the disk with the copy before that.")
}

// warn adds what the flushes of this computer say.
func (r *restorer) warn() {
	r.result.Warnings = r.sync.warn(r.result.Warnings)
	if r.sync.refused {
		r.result.TerminalHint = "To go on, " + r.result.Again()
	}
}

// destination is a folder on this computer that gets one place of the copy.
type destination struct {
	id       string // of the place
	path     string // as the person knows it
	root     string // with the links of the person followed
	problem  string
	incoming string // the folder for unfinished files of this run; empty until it is needed
	report   *Destination
	folders  map[string]folderAnswer // from the folder in the list to the one here
}

type folderAnswer struct {
	path   string
	reason string
}

type restorer struct {
	c       *Computer
	ctx     context.Context
	options RestoreOptions
	result  *RestoreResult
	index   *copyIndex
	top     string // the folder Files of the copy
	links   map[string]bool
	places  map[string]*destination // by the start of a path in the list
	missed  leftOuts
	journal *lineFile
	run     string
	count   int
	done    Progress
	// unfinished are files of a run that stopped between their entry and their name.
	unfinished map[string]bool
	sync       flushes
}

// Restore brings the files of a copy to this computer. It never replaces a file.
func (c *Computer) Restore(ctx context.Context, options RestoreOptions) (*RestoreResult, error) {
	if options.Progress == nil {
		options.Progress = func(Progress) {}
	}
	if options.Target != "" && options.Target != TargetOwnFolder && options.Target != TargetSameFolders {
		return nil, ErrTarget
	}
	for _, id := range options.Places {
		if !slices.Contains(PlaceIDs(), id) {
			return nil, fmt.Errorf("%w: %q", ErrUnknownPlace, id)
		}
	}
	if !filepath.IsAbs(options.From) {
		return nil, ErrNoCopy
	}
	from := filepath.Clean(options.From)
	if err := realFolder(from); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoCopy, err)
	}
	chosen, err := expectDisk(from, options.DiskID, ErrNoCopy)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoCopy, err)
	}
	defer chosen.close()
	if chosen != nil {
		disks, err := c.Disks()
		if err != nil {
			return nil, err
		}
		// By the path as it was given: that is how the caller found the disk in the list.
		if err := chosen.is(diskOf(disks, from)); err != nil {
			return nil, err
		}
	}
	index, err := readCopy(ctx, from, nil)
	if err != nil {
		return nil, err
	}
	if len(index.lists) == 0 {
		return nil, ErrNoCopy
	}
	r := &restorer{c: c, ctx: ctx, options: options, index: index, top: filepath.Join(from, filesFolder), links: map[string]bool{},
		places: map[string]*destination{}, missed: leftOuts{}, unfinished: map[string]bool{},
		result: &RestoreResult{State: StatePlanned, ComputerStart: c.startedAs(), From: from, Check: index.newest().state, NotCopied: []LeftOut{}, NotInCopy: []string{}, StillOpen: []StillOpen{}, WithoutEntryFolders: []FolderCount{},
			Destinations: []Destination{}, Space: []VolumeSpace{}, Warnings: []string{}}}
	r.describe(filepath.Base(from))
	if err := r.lookAtDisk(); err != nil {
		return nil, err
	}
	paths := r.selected()
	r.missed.addCount(ReasonUnsafe, Count{Files: index.refused})
	r.stillOpen()
	if err := r.space(paths); err != nil {
		return nil, err
	}
	if options.DryRun {
		r.finishCounts()
		return r.result, nil
	}
	for _, space := range r.result.Space {
		if !space.Fits {
			return r.stop(&stopError{StopNoRoom, errors.New("this computer has too little free space")}, paths, 0)
		}
	}
	// The list and the files must come from the chosen disk, and the run writes from here on.
	if err := chosen.still(); err != nil {
		return nil, err
	}
	if err := r.openJournal(); err != nil {
		if noRoom(err) {
			return r.stop(recordProblem(err), paths, 0)
		}
		return nil, fmt.Errorf("%w: %w", ErrJournal, err)
	}
	defer func() { _ = r.journal.file.Close() }()
	r.done = Progress{Stage: "restore", Total: r.result.Offered}
	for i, path := range paths {
		if err := r.one(path); err != nil {
			return r.stop(err, paths, i)
		}
		size := r.index.files[path][0].size
		r.done.Done.add(size)
		options.Progress(r.done)
	}
	r.clearIncoming()
	for _, place := range r.places {
		if place.folders[""].path == "" {
			continue // nothing came here
		}
		if err := r.sync.all(place.root); noRoom(err) {
			return r.stop(recordProblem(err), nil, 0)
		} else if err != nil {
			r.sync.refused = true
		}
	}
	// "finished" says that the disk has it all. Without it the next run continues this journal.
	last := func() error { return r.journal.addNow(step{Type: "finished"}) }
	if r.sync.refused {
		last = r.journal.flush
	}
	if err := last(); err != nil {
		return r.stop(recordProblem(err), nil, 0)
	}
	if !r.sync.refused {
		checkpoint.Reached("restore-finished", r.journal.path)
	}
	r.finishCounts()
	r.warn()
	r.result.State = StateIncomplete
	if len(r.result.NotBrought) == 0 && len(r.result.NotCopied) == 0 && r.result.NotFinished == 0 && r.result.OlderVersions.Files == 0 && len(r.result.StillOpen) == 0 && !r.sync.refused {
		r.result.State = StateComplete
	}
	return r.result, nil
}

// homeProblem says of an error of this computer when it means that its disk is full.
func homeProblem(err error) error {
	if noRoom(err) {
		return fmt.Errorf("%w: %w", ErrHomeFull, err)
	}
	return err
}

// recordProblem makes the reason of a stop from an error of the state folder.
func recordProblem(err error) error {
	if noRoom(err) {
		return &stopError{StopDiskFull, homeProblem(err)}
	}
	return &stopError{StopComputer, fmt.Errorf("%w: %w", ErrJournal, err)}
}

// stillOpen names what the lists leave open in the selected places, without what NotCopied and
// NotFinished say of the newest run. That nobody read a file back on the old computer is
// nothing open here: this run compares each one, and names each one that is not on the disk.
func (r *restorer) stillOpen() {
	newest := r.index.newest()
	starts := r.index.starts()
	added := false
	for start := range starts {
		added = added || placeID(start) == addedID
	}
	for _, usual := range usualPlaces {
		if !starts[usual.folder] {
			r.result.NotInCopy = append(r.result.NotInCopy, usual.id)
			if slices.Contains(r.options.Places, usual.id) {
				r.result.StillOpen = append(r.result.StillOpen, StillOpen{ID: usual.id, Folder: usual.folder, Reason: ReasonPlaceMissing})
			}
		}
	}
	if slices.Contains(r.options.Places, addedID) && !added {
		r.result.StillOpen = append(r.result.StillOpen, StillOpen{ID: addedID, Folder: addedFolder, Reason: ReasonPlaceMissing})
	}
	for _, one := range r.index.stillOpen(nil, nil) {
		if one.Reason == openNotChecked || one.Reason == ReasonCheckFailed || one.Reason == ReasonMissing {
			continue
		}
		if one.ID == "" && r.options.Places != nil && !slices.Contains(r.options.Places, addedID) && r.index.allAnswered(r.options.Places, nil, nil) {
			continue // the list that is lost is older than one with these places
		}
		if one.ID != "" && r.options.Places != nil && !slices.Contains(r.options.Places, one.ID) {
			continue
		}
		if one.number == newest.Number && newest.readable {
			if _, told := r.index.notCopied[one.Reason]; told || one.Reason == openStopped || one.Reason == openDamaged {
				continue
			}
		}
		r.result.StillOpen = append(r.result.StillOpen, one)
	}
}

func (r *restorer) finishCounts() {
	r.result.NotBrought = r.missed.list()
	for _, place := range r.places {
		if place.report != nil {
			r.result.Destinations = append(r.result.Destinations, *place.report)
		}
	}
	slices.SortFunc(r.result.Destinations, func(a, b Destination) int { return strings.Compare(a.ID+a.Path, b.ID+b.Path) })
}

func (r *restorer) stop(err error, paths []string, reached int) (*RestoreResult, error) {
	stopped := &stopError{}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		stopped = &stopError{StopCancelled, err}
	case !errors.As(err, &stopped):
		stopped = &stopError{StopDisk, err}
	}
	if r.journal != nil {
		r.clearIncoming()
	}
	for _, path := range paths[reached:] {
		r.missed.add(ReasonNotReached, path, r.index.files[path][0].size)
	}
	r.finishCounts()
	r.sync.failed(err)
	r.warn()
	r.result.State, r.result.Stopped = StateStopped, stopped.reason
	return r.result, stopped
}

// describe fills in what the lists say about the old computer.
func (r *restorer) describe(folder string) {
	head := r.index.newest()
	for i := len(r.index.lists) - 1; i >= 0 && !head.readable; i-- {
		head = &r.index.lists[i]
	}
	r.result.Computer = folder
	if head.readable && shortText(head.Computer) != "" {
		r.result.Computer, r.result.Account, r.result.Date = shortText(head.Computer), shortText(head.Account), shortText(head.Date)
	}
	if newest := r.index.newest(); newest.readable {
		r.result.Chosen = *newest.Chosen
	}
}

// selected gives the paths of the selected places in a fixed order.
func (r *restorer) selected() []string {
	paths := make([]string, 0, len(r.index.files))
	newest := r.index.newest().Number
	for path, versions := range r.index.files {
		if r.unfinished[path] {
			continue // NotFinished counts it
		}
		place := r.destination(path)
		if place == nil {
			r.missed.add(ReasonUnsafe, path, versions[0].size)
			continue
		}
		if r.options.Places != nil && !slices.Contains(r.options.Places, place.id) {
			continue
		}
		paths = append(paths, path)
		r.result.Offered.add(versions[0].size)
		if versions[0].run != newest {
			r.result.OnlyEarlier.add(versions[0].size)
		}
		if place.report == nil {
			place.report = &Destination{ID: place.id, Path: validText(place.path), CloudService: r.c.cloudService(place.path), Problem: place.problem}
			for _, usual := range r.c.Places {
				if usual.ID == place.id && usual.Path != place.path && r.c.cloudService(usual.Path) != "" {
					place.report.OfferedInstead, place.report.CloudService = validText(usual.Path), r.c.cloudService(usual.Path)
				}
			}
		}
		place.report.Count.add(versions[0].size)
	}
	slices.Sort(paths)
	return paths
}

// startOf gives the part of a path that names a place: one folder, or two for an added one.
func startOf(path string) string {
	first := strings.IndexByte(path, '/')
	if first < 0 {
		return ""
	}
	if path[:first] != addedFolder {
		return path[:first]
	}
	if second := strings.IndexByte(path[first+1:], '/'); second >= 0 {
		return path[:first+1+second]
	}
	return ""
}

// destination gives the folder here for a path of the list, or nil for a place that the
// engine does not write.
func (r *restorer) destination(path string) *destination {
	start := startOf(path)
	if start == "" {
		return nil
	}
	if place, ok := r.places[start]; ok {
		return place
	}
	own := filepath.Join(r.c.Home, "From "+cutName(safeName(r.result.Computer)))
	var place *destination
	if name, added := strings.CutPrefix(start, addedFolder+"/"); added {
		if len(r.places) > 5000 {
			return nil
		}
		place = &destination{id: addedID, path: filepath.Join(own, addedFolder, nameOn(r.c.System, name))}
	} else if at := slices.IndexFunc(r.c.Places, func(p Place) bool { return p.Folder == start }); at >= 0 {
		usual := r.c.Places[at]
		place = &destination{id: usual.ID, path: usual.Path}
		if r.options.Target == TargetOwnFolder || r.options.Target == "" && r.c.cloudService(usual.Path) != "" {
			place.path = filepath.Join(own, usual.Folder)
		}
	} else {
		return nil
	}
	place.root, place.folders = resolvedPath(place.path), map[string]folderAnswer{}
	if disks, err := r.c.Disks(); err == nil {
		if disk := diskOf(disks, place.root); disk != nil && disk.Connection == ConnectionCloud {
			place.problem = ReasonDestination
		}
	}
	// The own folder is the engine's: a link there does not come from the person.
	if within(own, place.path) {
		if info, err := os.Lstat(own); err == nil && (safepath.LeadsElsewhere(own, info) || !info.IsDir()) {
			place.problem = ReasonDestination
		}
	}
	r.places[start] = place
	return place
}

// lookAtDisk counts the files on the disk that no list names, and what the newest run did not
// finish.
func (r *restorer) lookAtDisk() error {
	stored := make(map[shortHash]bool, len(r.index.files)) // whether the disk has it
	for _, versions := range r.index.files {
		for _, v := range versions {
			stored[storedKey(v.stored)] = false
		}
	}
	folders := map[string]int64{}
	var temporaries, looked int64
	err := eachStored(r.ctx, r.top, func(_, way string, entry os.DirEntry) error {
		if looked++; looked > 2*maxPaths {
			return errStop
		}
		key := storedKey(way)
		_, listed := stored[key]
		switch {
		case ownName(entry.Name()):
			temporaries++
		case listed:
			stored[key] = true
		case systemFile(entry.Name()) || strings.HasPrefix(entry.Name(), "._"): // macOS adds these on exFAT
		default:
			r.result.WithoutEntry++
			folder := ""
			if cut := strings.LastIndexByte(way, '/'); cut >= 0 {
				folder = validText(way[:cut])
			}
			if _, known := folders[folder]; known || len(folders) < 1000 {
				folders[folder]++
			}
		}
		return nil
	})
	if r.ctx.Err() != nil {
		return r.ctx.Err()
	}
	complete := err == nil
	if err == errStop {
		r.result.Warnings = append(r.result.Warnings, "too_many_files_on_disk")
	} else if err != nil {
		r.result.Warnings = append(r.result.Warnings, "disk_not_fully_readable")
	}
	if r.result.WithoutEntry > 0 {
		r.result.Warnings = append(r.result.Warnings, "files_without_entry")
	}
	for folder, files := range folders {
		r.result.WithoutEntryFolders = append(r.result.WithoutEntryFolders, FolderCount{folder, files})
	}
	slices.SortFunc(r.result.WithoutEntryFolders, func(a, b FolderCount) int { return strings.Compare(a.Folder, b.Folder) })

	newest := r.index.newest()
	unfinished := r.index.damaged
	var absent int64
	if !newest.ended && complete {
		for path, versions := range r.index.files {
			if versions[0].run == newest.Number && !slices.ContainsFunc(versions, func(v version) bool { return stored[storedKey(v.stored)] }) {
				r.unfinished[path] = true
				absent++
			}
		}
		unfinished = max(temporaries, r.index.damaged+absent)
	}
	notCopied := leftOuts{}
	for reason, count := range r.index.notCopied {
		notCopied.addCount(reason, count)
	}
	r.result.NotFinished = unfinished
	if newest.readable {
		rest := newest.Chosen.Files - r.index.listed
		without := min(unfinished-absent, max(rest, r.index.damaged)) // files without an entry
		r.result.NotFinished = absent + without
		notCopied.addCount(ReasonNotReached, Count{Files: max(0, rest-without)})
	}
	r.result.NotCopied = notCopied.list()
	return nil
}

// space counts for each volume what is still missing there.
func (r *restorer) space(paths []string) error {
	type volume struct {
		path string
		need int64
		free int64
	}
	disks, err := r.c.Disks()
	if err != nil {
		return err
	}
	volumes := map[string]*volume{}
	seen := map[string]bool{}
	for i, path := range paths {
		if i%1000 == 0 && r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		place := r.destination(path)
		if place.problem != "" {
			continue
		}
		disk := diskOf(disks, place.root)
		if disk == nil {
			continue // the system does not say how much is free; a full disk stops the run
		}
		v := volumes[disk.Path]
		if v == nil {
			v = &volume{path: disk.Path, free: disk.FreeBytes}
			volumes[disk.Path] = v
		}
		if !seen[place.root] {
			seen[place.root] = true
			v.free += r.leftovers(place, false)
		}
		newest := r.index.files[path][0]
		if !r.looksPresent(place, path, newest.size) {
			v.need += disk.onDisk(newest.size)
		}
	}
	for _, v := range volumes {
		need := v.need
		if need > 0 {
			need += reserve
		}
		r.result.Space = append(r.result.Space, VolumeSpace{Path: v.path, Space: spaceFor(need, v.free)})
	}
	slices.SortFunc(r.result.Space, func(a, b VolumeSpace) int { return strings.Compare(a.Path, b.Path) })
	return nil
}

// looksPresent says that a file of this size has one of the names that path can get. Only the
// run itself compares the content.
func (r *restorer) looksPresent(place *destination, path string, size int64) bool {
	names := strings.Split(strings.TrimPrefix(path, startOf(path)+"/"), "/")
	for i, name := range names {
		names[i] = nameOn(r.c.System, name)
	}
	folder, name := filepath.Join(place.root, filepath.Join(names[:len(names)-1]...)), names[len(names)-1]
	for try := range 3 {
		info, err := os.Lstat(filepath.Join(folder, nameHere(name, try)))
		if err != nil {
			return false
		}
		if info.Mode().IsRegular() && info.Size() == size {
			return true
		}
	}
	return false
}

// nameHere gives the name for each try: the original, then (old computer), then a number.
func nameHere(name string, try int) string {
	switch try {
	case 0:
		return name
	case 1:
		return withSuffix(name, " (old computer)")
	}
	return withSuffix(name, " (old computer "+strconv.Itoa(try)+")")
}

// leftovers counts, or removes, the unfinished files of earlier restores in one place.
func (r *restorer) leftovers(place *destination, remove bool) (size int64) {
	top := filepath.Join(place.root, incomingFolder)
	if realFolder(top) != nil {
		return 0
	}
	entries, err := os.ReadDir(top)
	if err != nil {
		return 0
	}
	for _, entry := range entries {
		folder := filepath.Join(top, entry.Name())
		if !validRunID(entry.Name()) || !entry.IsDir() || realFolder(folder) != nil {
			continue
		}
		if info, err := os.Lstat(r.c.journalFile(entry.Name())); err != nil || !info.Mode().IsRegular() {
			continue // not of this computer
		}
		if remove && entry.Name() != r.run && r.settle(entry.Name()) != nil {
			continue
		}
		_ = eachEntry(folder, func(file os.DirEntry) error {
			if _, err := strconv.Atoi(file.Name()); err != nil || !file.Type().IsRegular() {
				return nil
			}
			if info, err := file.Info(); err == nil {
				size += info.Size()
			}
			if remove {
				_ = os.Remove(filepath.Join(folder, file.Name()))
			}
			return nil
		})
		if remove {
			_ = os.Remove(folder)
		}
	}
	if remove {
		_ = os.Remove(top) // only when it is empty
	}
	return size
}

// settle writes down for an earlier run what a stop left open. Afterwards its unfinished files
// are gone, and nobody could tell a file that it brought from one of the person.
func (r *restorer) settle(run string) error {
	j, err := readJournal(r.ctx, r.c.journalFile(run))
	if err != nil {
		return err
	}
	lines, err := continueLines(j.file)
	if err != nil {
		return err
	}
	return errors.Join(r.settleLines(lines, j), lines.file.Close())
}

func (r *restorer) settleLines(lines *lineFile, j *journal) error {
	for _, b := range j.files {
		line := step{Type: "dropped"}
		if b.placed {
			line.Type = "placed"
			// Its unfinished file goes next. Before that, its name must be on the disk.
			if b.open {
				if err := errors.Join(r.sync.renamed(b.path), r.sync.all(filepath.Dir(b.path))); err != nil {
					return err
				}
			}
		}
		line.setPath(b.path)
		if err := lines.add(line); err != nil {
			return err
		}
	}
	return lines.flush()
}

func (r *restorer) clearIncoming() {
	for _, place := range r.places {
		if place.incoming != "" {
			r.leftovers(place, true)
			place.incoming = ""
		}
	}
}

// openJournal continues the journal of a run that stopped, so that one step takes back all
// that both parts brought, or starts a new one.
func (r *restorer) openJournal() error {
	if err := errors.Join(r.c.stateFolder(&r.sync, r.c.restoresFolder()), r.sync.all(r.c.restoresFolder())); err != nil {
		return err
	}
	heads, err := r.c.journals()
	if err != nil {
		return err
	}
	origin := ""
	for _, head := range r.index.lists {
		if head.readable {
			origin = head.Run
			break
		}
	}
	number := 1
	if len(heads) > 0 {
		last := heads[len(heads)-1]
		number = last.Number + 1
		if last.Origin == origin && origin != "" {
			j, err := readJournal(r.ctx, r.c.journalFile(last.Run))
			if err != nil {
				return err
			}
			if !j.finished && len(j.undo) == 0 && !j.undone {
				if r.journal, err = continueLines(j.file); err != nil {
					return err
				}
				// The stop can have come before its name was on the disk.
				if err := r.sync.folder(filepath.Dir(j.file)); err != nil {
					return err
				}
				r.run, r.result.RunID = last.Run, last.Run
				// Say now what a stop left open: later the unfinished file is gone.
				return r.settleLines(r.journal, j)
			}
		}
	}
	r.run = newRunID()
	r.result.RunID = r.run
	path := r.c.journalFile(r.run)
	if r.journal, err = openLines(path, os.O_CREATE|os.O_EXCL); err != nil {
		return err
	}
	if err := r.journal.addNow(step{Type: "restore", Run: r.run, Number: number, Origin: origin, Computer: r.result.Computer, Date: r.c.time().Format(time.RFC3339)}); err != nil {
		return err
	}
	if err := r.sync.folder(filepath.Dir(path)); err != nil {
		return err
	}
	checkpoint.Reached("journal-started", path)
	return nil
}

func (r *restorer) miss(path string, reason string) error {
	r.missed.add(reason, path, r.index.files[path][0].size)
	return nil
}

// one brings one file here, or names why not. It gives an error only when the run must stop.
func (r *restorer) one(path string) error {
	if r.ctx.Err() != nil {
		return r.ctx.Err()
	}
	place := r.destination(path)
	if place.problem != "" {
		return r.miss(path, place.problem)
	}
	relative := strings.TrimPrefix(path, startOf(path)+"/")
	names := strings.Split(relative, "/")
	if systemFile(names[len(names)-1]) {
		return r.miss(path, ReasonSystemFile)
	}
	folder, reason, err := r.folder(place, strings.Join(names[:len(names)-1], "/"))
	if err != nil || reason != "" {
		if err != nil {
			return err
		}
		return r.miss(path, reason)
	}
	versions := r.index.files[path]
	name := nameOn(r.c.System, names[len(names)-1])

	// Look first whether it is here already. This needs nothing from the disk.
	try, state, err := r.nextName(folder, name, 0, versions[0])
	if err != nil {
		return err
	}
	if state != "" {
		return r.here(path, versions[0], state, filepath.Join(folder, nameHere(name, try)))
	}
	temporary, v, older, reason, err := r.fetch(place, path, versions)
	if err != nil {
		return err
	}
	if reason != "" {
		return r.miss(path, reason)
	}
	if older {
		// The newest version is not on the disk. The older one can be here since an earlier run.
		if try, state, err = r.nextName(folder, name, 0, v); err != nil || state != "" {
			_ = os.Remove(temporary)
			if err != nil {
				return err
			}
			if state == stateHere {
				r.result.OlderVersions.add(path, filepath.Join(folder, nameHere(name, try)))
			}
			return r.here(path, v, state, filepath.Join(folder, nameHere(name, try)))
		}
	}
	drop := func(reason string) error {
		_ = os.Remove(temporary)
		return r.miss(path, reason)
	}
	for {
		target := filepath.Join(folder, nameHere(name, try))
		plan := step{Type: "plan", Root: place.root, Place: startOf(path), Temporary: temporary, Size: v.size, SHA256: hex.EncodeToString(v.sha256[:])}
		plan.setPath(target)
		if err := r.journal.addNow(plan); err != nil {
			_ = os.Remove(temporary)
			return recordProblem(err)
		}
		checkpoint.Reached("planned", target)
		state, err := r.c.giveName(temporary, target)
		unknown := err
		r.sync.failed(err)
		if err != nil && state == durable.Ambiguous {
			if err = r.afterAmbiguous(temporary, target, v, err); errors.Is(err, durable.ErrAmbiguous) {
				return &stopError{StopComputer, err} // the journal says what was planned
			}
		}
		result := step{Type: "placed"}
		if err != nil {
			result.Type = "dropped"
		}
		result.setPath(target)
		// A dropped plan must be on the disk before its unfinished file goes: without it, the
		// file of the person at this name would count as brought.
		write := r.journal.add
		if err != nil {
			write = r.journal.addNow
		}
		if failed := write(result); failed != nil {
			return recordProblem(failed)
		}
		if err == nil {
			checkpoint.Reached("placed", target)
			r.result.Brought.add(v.size)
			if try > 0 {
				r.result.BothKept.add(path, target)
			} else if filepath.Base(target) != names[len(names)-1] {
				r.result.ChangedNames.add(path, target)
			}
			if older {
				r.result.OlderVersions.add(path, target)
			}
			if noRoom(unknown) {
				return &stopError{StopDiskFull, homeProblem(unknown)}
			}
			return nil
		}
		switch {
		case errors.Is(err, os.ErrExist):
			// Another program made this name a moment ago.
			next, found, err := r.nextName(folder, name, try, v)
			if err != nil {
				_ = os.Remove(temporary)
				return err
			}
			if found != "" {
				_ = os.Remove(temporary)
				return r.here(path, v, found, filepath.Join(folder, nameHere(name, next)))
			}
			try = next
		case noHardLinks(err), otherVolume(err):
			if noHardLinks(err) && r.linksFail(place, temporary) {
				place.problem = ReasonNoSafeName
				place.report.Problem = place.problem
			} else {
				// Only this folder: another volume, or one with its own rules.
				place.folders[strings.Join(names[:len(names)-1], "/")] = folderAnswer{reason: ReasonNoSafeName}
			}
			return drop(ReasonNoSafeName)
		case nameTooLong(err):
			return drop(ReasonNameTooLong)
		case usedByAnother(err):
			return drop(ReasonInUse)
		case noRoom(err):
			_ = os.Remove(temporary)
			return &stopError{StopDiskFull, homeProblem(err)}
		default:
			return drop(ReasonDestination)
		}
	}
}

// afterAmbiguous looks what a move did of which the system says only that it failed. It
// gives nil when the file has its name, and the error without the doubt when nothing is there.
func (r *restorer) afterAmbiguous(temporary, target string, v version, err error) error {
	if exists(temporary) {
		return err
	}
	if !exists(target) {
		return fmt.Errorf("the unfinished file is gone: %v", err)
	}
	info, failed := os.Lstat(target)
	if failed != nil || safepath.CheckPersonFile(target, info) != nil || info.Size() != v.size {
		return err
	}
	if there, failed := safepath.CopyPersonFile(r.ctx, target, io.Discard, nil); failed != nil || there.SHA256 != v.sha256 {
		return err
	}
	if r.sync.renamed(target) != nil {
		return err
	}
	return nil
}

// linksFail says that the volume of the place has no hard links at all.
func (r *restorer) linksFail(place *destination, temporary string) bool {
	probe := temporary + "-link"
	err := os.Link(temporary, probe)
	_ = os.Remove(probe)
	return err != nil
}

const (
	stateHere        = "here"
	stateNotCompared = "not_compared"
	stateNoName      = "no_name"
)

// here counts a file that needs no copy. at is the file with the same content.
func (r *restorer) here(path string, v version, state, at string) error {
	switch state {
	case stateNotCompared:
		return r.miss(path, ReasonNotCompared)
	case stateNoName:
		return r.miss(path, ReasonTooManyNames)
	}
	r.result.AlreadyHere.add(v.size)
	if original := path[strings.LastIndexByte(path, '/')+1:]; nameOn(r.c.System, original) != original {
		r.result.ChangedNames.add(path, at)
	}
	return nil
}

// nextName gives the first free name from try on. It stops at a file with the same content,
// and at one that is only in the cloud and that nobody can compare.
func (r *restorer) nextName(folder, name string, try int, v version) (int, string, error) {
	for ; try <= maxTries; try++ {
		path := filepath.Join(folder, nameHere(name, try))
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return try, "", nil
		}
		if err != nil {
			continue
		}
		if !info.IsDir() && r.c.isCloudOnly(path, info) {
			return try, stateNotCompared, nil
		}
		if safepath.CheckPersonFile(path, info) != nil || info.Size() != v.size {
			continue
		}
		there, err := safepath.CopyPersonFile(r.ctx, path, io.Discard, nil)
		if r.ctx.Err() != nil {
			return 0, "", r.ctx.Err()
		}
		if err == nil && there.SHA256 == v.sha256 {
			return try, stateHere, nil
		}
	}
	return 0, stateNoName, nil
}

// folder gives the folder here for one in the list and makes it. It passes through no link.
func (r *restorer) folder(place *destination, original string) (string, string, error) {
	if answer, ok := place.folders[original]; ok && (answer.reason != "" || realFolder(answer.path) == nil) {
		return answer.path, answer.reason, nil
	}
	answer, err := r.makeFolder(place, original)
	if err == nil {
		place.folders[original] = answer
	}
	return answer.path, answer.reason, err
}

func (r *restorer) makeFolder(place *destination, original string) (folderAnswer, error) {
	if original == "" {
		return r.makeRoot(place)
	}
	parent, name := "", original
	if cut := strings.LastIndexByte(original, '/'); cut >= 0 {
		parent, name = original[:cut], original[cut+1:]
	}
	above, reason, err := r.folder(place, parent)
	if err != nil || reason != "" {
		return folderAnswer{reason: reason}, err
	}
	name = nameOn(r.c.System, name)
	if r.startsItself(above, name) {
		return folderAnswer{reason: ReasonStartsItself}, nil
	}
	for try := range 10 {
		path := filepath.Join(above, nameHere(name, try))
		info, err := os.Lstat(path)
		switch {
		case os.IsNotExist(err):
			return r.newFolder(path)
		case err != nil:
			return folderAnswer{reason: ReasonDestination}, nil
		case safepath.LeadsElsewhere(path, info):
			return folderAnswer{reason: ReasonThroughLink}, nil
		case info.IsDir():
			if r.isProfileFolder(above, info) {
				return folderAnswer{reason: ReasonStartsItself}, nil
			}
			// A run that stopped can have made it a moment ago.
			if err := r.sync.name(path); err != nil {
				return r.folderProblem(err)
			}
			return folderAnswer{path: path}, nil
		}
	}
	return folderAnswer{reason: ReasonDestination}, nil
}

// PowerShell runs a profile in these folders below Documents at every start.
var profileFolders = []string{"WindowsPowerShell", "PowerShell"}

// startsItself says that a program would run what lies in the folder name below above.
func (r *restorer) startsItself(above, name string) bool {
	return r.c.System == "windows" && slices.ContainsFunc(profileFolders, func(p string) bool { return strings.EqualFold(p, name) }) && r.isDocuments(above)
}

// isProfileFolder compares the folder itself: Windows finds it under a short name too, such
// as WINDOW~1.
func (r *restorer) isProfileFolder(above string, found os.FileInfo) bool {
	if r.c.System != "windows" {
		return false
	}
	for _, name := range profileFolders {
		if info, err := os.Lstat(filepath.Join(above, name)); err == nil && os.SameFile(info, found) {
			return r.isDocuments(above)
		}
	}
	return false
}

// isDocuments says that folder gets the documents, or is the folder Documents of this
// computer, whatever way leads there.
func (r *restorer) isDocuments(folder string) bool {
	info, err := os.Stat(folder)
	if err != nil {
		return false
	}
	roots := []string{}
	for _, place := range r.c.Places {
		if place.ID == "documents" {
			roots = append(roots, place.Path)
		}
	}
	for _, place := range r.places {
		if place.id == "documents" {
			roots = append(roots, place.root)
		}
	}
	return slices.ContainsFunc(roots, func(root string) bool {
		documents, err := os.Stat(root)
		return err == nil && os.SameFile(documents, info)
	})
}

// folderProblem gives the reason for a folder that cannot be made or brought to the disk.
func (r *restorer) folderProblem(err error) (folderAnswer, error) {
	switch {
	case noRoom(err):
		return folderAnswer{}, &stopError{StopDiskFull, homeProblem(err)}
	case nameTooLong(err):
		return folderAnswer{reason: ReasonNameTooLong}, nil
	}
	return folderAnswer{reason: ReasonDestination}, nil
}

// newFolder makes one folder. Only then the journal names it: a folder that somebody else
// makes at the same moment is not the run's.
func (r *restorer) newFolder(path string) (folderAnswer, error) {
	if err := os.Mkdir(path, 0o755); err != nil {
		return r.folderProblem(err)
	}
	line := step{Type: "folder"}
	line.setPath(path)
	if err := r.journal.add(line); err != nil {
		return folderAnswer{}, recordProblem(err)
	}
	if err := r.sync.newFolder(path); err != nil {
		return r.folderProblem(err)
	}
	return folderAnswer{path: path}, nil
}

// makeRoot makes the folder of a place where it does not exist, and removes what an earlier
// run left in it.
func (r *restorer) makeRoot(place *destination) (folderAnswer, error) {
	var missing []string
	for path := place.root; ; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if err == nil {
			if !info.IsDir() || safepath.LeadsElsewhere(path, info) {
				return folderAnswer{reason: ReasonDestination}, nil
			}
			break
		}
		if !os.IsNotExist(err) || filepath.Dir(path) == path {
			return folderAnswer{reason: ReasonDestination}, nil
		}
		missing = append(missing, path)
	}
	slices.Reverse(missing)
	for _, path := range missing {
		if answer, err := r.newFolder(path); err != nil || answer.reason != "" {
			return answer, err
		}
	}
	if len(missing) == 0 {
		// A run that stopped can have made it, and folders below it. The parent can be one that this
		// person cannot open.
		if err := r.sync.name(place.root); err != nil && !os.IsPermission(err) {
			return r.folderProblem(err)
		}
		if err := r.sync.all(place.root); err != nil {
			return r.folderProblem(err)
		}
	}
	r.leftovers(place, true)
	return folderAnswer{path: place.root}, nil
}

// incoming makes the folder for the unfinished files of this run.
func (r *restorer) incoming(place *destination) (string, error) {
	if place.incoming != "" {
		return place.incoming, nil
	}
	top := filepath.Join(place.root, incomingFolder)
	for _, path := range []string{top, filepath.Join(top, r.run)} {
		if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		if err := realFolder(path); err != nil {
			return "", err
		}
		if err := r.sync.newFolder(path); err != nil {
			return "", err
		}
	}
	place.incoming = filepath.Join(top, r.run)
	return place.incoming, nil
}

// fetch copies the newest version that the disk really holds into the folder for unfinished
// files, compares it with the list, and gives it its date and marks.
func (r *restorer) fetch(place *destination, path string, versions []version) (temporary string, v version, older bool, reason string, err error) {
	reason = ReasonMissing
	tried := map[string]bool{}
	for _, candidate := range versions {
		if tried[candidate.stored] {
			continue
		}
		tried[candidate.stored] = true
		stored := filepath.Join(r.top, filepath.FromSlash(candidate.stored))
		info, err := os.Lstat(stored)
		if err != nil {
			continue
		}
		if r.linkOnDisk(candidate.stored) || safepath.CheckPersonFile(stored, info) != nil {
			reason = ReasonLink
			continue
		}
		reason = ReasonCheckFailed
		if !slices.ContainsFunc(versions, func(o version) bool { return o.stored == candidate.stored && o.size == info.Size() }) {
			continue
		}
		temporary, sum, err := r.toIncoming(place, stored)
		if err != nil {
			var write *safepath.WriteError
			switch {
			case r.ctx.Err() != nil:
				return "", v, false, "", r.ctx.Err()
			case noRoom(err):
				return "", v, false, "", &stopError{StopDiskFull, homeProblem(err)}
			case errors.As(err, &write) && tooLarge(err):
				return "", v, false, ReasonTooLarge, nil
			case errors.As(err, &write):
				return "", v, false, ReasonDestination, nil
			case realFolder(r.top) != nil:
				return "", v, false, "", &stopError{StopDisk, err}
			}
			continue // the disk cannot read this one
		}
		at := slices.IndexFunc(versions, func(o version) bool {
			return o.stored == candidate.stored && o.sha256 == sum.SHA256 && o.size == sum.Size
		})
		if at < 0 {
			_ = os.Remove(temporary)
			continue
		}
		v = versions[at]
		if err := r.marks(temporary, v); err != nil {
			_ = os.Remove(temporary)
			if noRoom(err) {
				return "", v, false, "", &stopError{StopDiskFull, homeProblem(err)}
			}
			return "", v, false, ReasonDestination, nil
		}
		checkpoint.Reached("arrived", temporary)
		return temporary, v, at > 0, "", nil
	}
	return "", v, false, reason, nil
}

func (r *restorer) linkOnDisk(stored string) bool {
	folder := stored[:strings.LastIndexByte(stored, '/')]
	answer, known := r.links[folder]
	if !known {
		answer = linkOnTheWay(r.top, stored)
		r.links[folder] = answer
	}
	return answer
}

// toIncoming copies one file from the disk, flushes it and reads it back.
func (r *restorer) toIncoming(place *destination, stored string) (string, safepath.PersonFile, error) {
	var none safepath.PersonFile
	folder, err := r.incoming(place)
	if err != nil {
		return "", none, &safepath.WriteError{Err: err}
	}
	var file *os.File
	temporary := ""
	for {
		r.count++
		temporary = filepath.Join(folder, strconv.Itoa(r.count))
		if file, err = os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); !errors.Is(err, os.ErrExist) {
			break
		}
	}
	if err != nil {
		return "", none, &safepath.WriteError{Err: err}
	}
	withoutMemory(file)
	checkpoint.Reached("arrival-started", temporary)
	var part int64
	sum, err := safepath.CopyPersonFile(r.ctx, stored, file, func(n int64) {
		part += n
		now := r.done
		now.Done.Bytes = min(now.Done.Bytes+part, max(now.Total.Bytes, now.Done.Bytes))
		r.options.Progress(now)
	})
	if err == nil {
		if err = r.sync.known(durable.Flush(file.Name(), file.Sync)); err != nil {
			err = &safepath.WriteError{Err: err}
		}
	}
	if closeErr := file.Close(); err == nil && closeErr != nil {
		err = &safepath.WriteError{Err: closeErr}
	}
	if err == nil {
		checkpoint.Reached("arrival-flushed", temporary)
		var again string
		if again, _, _, err = r.c.hashPastMemory(r.ctx, temporary, nil); err == nil && again != hex.EncodeToString(sum.SHA256[:]) {
			err = errors.New("this computer reads back other bytes than it wrote")
		}
		if err != nil {
			err = &safepath.WriteError{Err: err}
		}
	}
	if err != nil {
		_ = os.Remove(temporary)
		return "", none, err
	}
	return temporary, sum, nil
}

// marks sets what the list says about a file, before it gets its name.
func (r *restorer) marks(path string, v version) error {
	if v.internet {
		if err := r.c.setInternetMark(path); err != nil {
			return err // without its mark, the system would not warn
		}
	}
	if v.canRun && r.c.System != "windows" {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if err := os.Chmod(path, mode|mode&0o444>>2); err != nil {
			return err
		}
	}
	_ = os.Chtimes(path, v.modified, v.modified) // a date that the system cannot hold is no reason to lose the file
	return errors.Join(r.sync.known(durable.SyncFile(path)), r.sync.folder(filepath.Dir(path)))
}
