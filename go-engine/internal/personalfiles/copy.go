// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/durable"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The states of a run.
const (
	StatePlanned    = "planned"    // a dry run
	StateComplete   = "complete"   // every chosen file was compared with its original
	StateIncomplete = "incomplete" // the run went to its end, and names what is missing
	StateStopped    = "stopped"    // see Stopped
)

// Why a run stopped.
const (
	StopCancelled = "cancelled"
	StopDiskFull  = "disk_full"           // the one that is written: of a copy the disk, of a restore this computer
	StopDisk      = "disk_not_usable"     // pulled out, or it no longer takes what is written
	StopNoRoom    = "not_enough_space"    // known before the first file
	StopComputer  = "computer_not_usable" // this computer does not take the files or the record of the run
)

var (
	ErrNoDisk = errors.New("no such disk is connected")
	ErrDisk   = errors.New("this disk cannot take the copy")
	// ErrLeftInUse says why Linux cannot write to a disk of Windows.
	ErrLeftInUse = errors.New("Linux opened it only for reading, and mostly that is because Windows left it in use")
)

// ErrSetupPlace refuses a setup that must not come to the disk in a readable form.
var ErrSetupPlace = errors.New("the setup lies on the disk or in a folder that this run copies")

// CopyOptions say what to copy and where.
type CopyOptions struct {
	Disk   string
	DiskID string // the ID of the disk that must be there; "" when the caller knows none
	Places []string
	Added  []string
	Setup  string // a setup file that gets the record of this run and goes along
	// RecordOnly keeps the setup off the disk: it gets its record here, and a password after the run.
	RecordOnly bool
	DryRun     bool
	Progress   func(Progress)
}

// Space is what a run needs and what is there.
type Space struct {
	NeedBytes    int64 `json:"needBytes"`
	FreeBytes    int64 `json:"freeBytes"`
	MissingBytes int64 `json:"missingBytes"`
	Fits         bool  `json:"fits"`
}

func spaceFor(need, free int64) Space {
	return Space{NeedBytes: need, FreeBytes: free, MissingBytes: max(0, need-free), Fits: need <= free}
}

// NamedFile is an example of a file with another name than its original.
type NamedFile struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Renamed counts files with another name.
type Renamed struct {
	Files    int64       `json:"files"`
	Examples []NamedFile `json:"examples,omitempty"`
}

func (r *Renamed) add(path, name string) {
	if r.Files++; len(r.Examples) < maxExamples {
		r.Examples = append(r.Examples, NamedFile{Path: validText(path), Name: validText(name)})
	}
}

// SetupCopy tells how the setup file came along.
type SetupCopy struct {
	State string `json:"state"` // saved, recorded, planned, failed
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

// MissingPlace is a chosen place that is not there.
type MissingPlace struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`          // its name on the disk
	Path   string `json:"path,omitempty"`  // where it should be
	Empty  bool   `json:"empty,omitempty"` // the folder is there without a file, and its drive can be off
}

// CopyResult is the answer of files copy.
type CopyResult struct {
	State   string `json:"state"`
	Stopped string `json:"stopped,omitempty"`
	Disk    string `json:"disk"`
	DiskID  string `json:"diskId"` // of the disk that this run wrote to; "" when it has none
	Folder  string `json:"folder"`
	Path    string `json:"path"`
	RunID   string `json:"runId,omitempty"`
	Number  int    `json:"number"`
	// Continued says that the folder holds an earlier copy of this computer.
	Continued bool `json:"continued"`
	// Chosen is what the run was asked to copy. The files that cannot come along at all are
	// in LeftOut and not in this number.
	Chosen Count `json:"chosen"`
	Copied Count `json:"copied"`
	Kept   Count `json:"kept"`
	// Checked were read back from the disk and are equal to their originals.
	Checked Count  `json:"checked"`
	Check   string `json:"check"`
	// Reconnect says that the system gave the engine what it remembered, so that a check needs
	// the disk to be connected again. Where nobody can say whether the bytes come from the disk,
	// that does not help: then it is false, and a warning says so.
	Reconnect bool      `json:"reconnect"`
	NotCopied []LeftOut `json:"notCopied"`
	LeftOut   []LeftOut `json:"leftOut"`
	// PlacesMissing are the chosen places that are not there. One that the person named, or that
	// an earlier run had, stands in StillOpen too.
	PlacesMissing []MissingPlace `json:"placesMissing"`
	// NotOnDisk are files of earlier runs that this run does not bring, and that are not on the
	// disk any more or hold other bytes there.
	NotOnDisk []LeftOut `json:"notOnDisk"`
	// StillOpen is what earlier runs left open in places that this run did not cover, and each
	// chosen place that is not there.
	StillOpen []StillOpen `json:"stillOpen"`
	// OnlyEarlier are files on the disk that this run did not find or was not asked for.
	OnlyEarlier  Count      `json:"onlyEarlier"`
	ChangedNames Renamed    `json:"changedNames"`
	Space        Space      `json:"space"`
	NamesFile    string     `json:"namesFile"`
	Setup        *SetupCopy `json:"setup,omitempty"`
	Warnings     []string   `json:"warnings"`
	// TerminalHint tells a person at a terminal what to do after disk_not_flushed. An app does not
	// show it.
	TerminalHint string `json:"terminalHint,omitempty"`
}

// Again says how to go on with this copy, as the end of a sentence.
func (r *CopyResult) Again() string {
	return again(r.Warnings, "take the disk out with \"Safely remove\", connect it again, then ", "run the same command again.", " Do not erase the old computer before that.")
}

// warn adds what the flushes of the disk say.
func (r *copier) warn() {
	r.result.Warnings = r.names.sync.warn(r.result.Warnings)
	if r.names.sync.refused {
		r.result.TerminalHint = "To go on, " + r.result.Again()
	}
}

// workLine is one file in the list of work, which lies in the state folder.
type workLine struct {
	record
	Place  string `json:"place"`
	Reason string `json:"reason,omitempty"`
}

type copier struct {
	c       *Computer
	ctx     context.Context
	options CopyOptions
	result  *CopyResult
	disk    Disk
	chosen  *expectedDisk
	folder  string
	run     string
	number  int
	index   *copyIndex // of the earlier runs; nil without one
	names   *storedNames
	roots   map[string]string // from the start of a path to the folder on this computer
	list    *lineFile
	count   int64 // of the unfinished files that this run made
	missed  leftOuts
	done    Progress
	failed  int // places on the disk that failed one after the other
	now     map[string]version
	covers  []string                    // the places of this run, as the starts of their paths
	absent  []string                    // the chosen places that are not there
	asked   []string                    // the places that the person named; nil for the usual ones
	away    []StillOpen                 // those of absent that the person named or that an earlier run had
	lost    leftOuts                    // earlier files that the disk does not hold any more
	looked  bool                        // at every file on the disk
	since   string                      // how the disk is connected; "" when nobody can say it
	partly  map[string]map[string]Count // what a place leaves out of what was chosen, by reason
	unnamed map[string]string           // files with an entry whose name failed, and why
	old     Count                       // files of which only an earlier version is on the disk
}

// stopError ends a run; the rest of the files is not reached.
type stopError struct {
	reason string
	err    error
}

func (e *stopError) Error() string { return e.reason + ": " + e.err.Error() }
func (e *stopError) Unwrap() error { return e.err }

// StopReason gives why a run ended early, for the error that came with its result, or "".
func StopReason(err error) string {
	var stopped *stopError
	switch {
	case errors.As(err, &stopped):
		return stopped.reason
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return StopCancelled
	}
	return ""
}

// Copy takes the files along, and then compares each one on the disk with its original.
func (c *Computer) Copy(ctx context.Context, options CopyOptions) (*CopyResult, error) {
	asked := options.Places
	if options.Places == nil {
		options.Places = defaultPlaces()
	}
	if options.Progress == nil {
		options.Progress = func(Progress) {}
	}
	r := &copier{c: c, ctx: ctx, options: options, asked: asked, missed: leftOuts{}, lost: leftOuts{}, run: newRunID(), number: 1, now: map[string]version{},
		partly: map[string]map[string]Count{}, unnamed: map[string]string{},
		result: &CopyResult{State: StatePlanned, Check: checkNotRun, NotCopied: []LeftOut{}, LeftOut: []LeftOut{}, NotOnDisk: []LeftOut{}, PlacesMissing: []MissingPlace{}, StillOpen: []StillOpen{}, Warnings: []string{}}}
	defer func() { r.chosen.close() }()
	if err := r.chooseDisk(); err != nil {
		return nil, err
	}
	if err := r.chooseFolder(); err != nil {
		return nil, err
	}
	header, roots, err := r.header()
	if err != nil {
		return nil, err
	}
	if options.Setup != "" && options.RecordOnly && r.comesToTheDisk(options.Setup, roots) {
		return nil, ErrSetupPlace
	}
	work, need, err := r.plan(roots)
	if err != nil {
		return nil, homeProblem(err) // it reads the originals, and writes only to the state folder
	}
	header.Chosen = &r.result.Chosen
	if options.Setup != "" {
		info, err := os.Stat(options.Setup)
		if err != nil {
			r.setupFailed(err)
		} else {
			if !options.RecordOnly {
				need += r.disk.onDisk(info.Size() + 4096)
			}
			r.result.Setup = &SetupCopy{State: StatePlanned}
		}
	}
	if options.DryRun {
		left, err := r.leftovers(false)
		if err != nil {
			return nil, err
		}
		r.result.Space = spaceFor(need, r.disk.FreeBytes+left)
		if err := r.lookForEarlier(); err != nil {
			return nil, err
		}
		r.finishCounts(r.covers)
		return r.result, nil
	}

	// From here on the run writes. Long lists of files can lie between the look at the disk and
	// this line, and the disk can be another one by now.
	if err := r.chosen.still(); err != nil {
		return nil, err
	}
	// The ID of the run comes first: with it the next run finds its folder.
	if err := c.remember(r.run, r.folder); err != nil {
		return nil, fmt.Errorf("%w: the ID of the run: %w", ErrJournal, homeProblem(err))
	}
	r.result.RunID = r.run
	if _, err := r.leftovers(true); err != nil {
		return r.stop(r.diskProblem(err))
	}
	if disks, err := c.Disks(); err == nil {
		if disk := diskOf(disks, r.disk.Path); disk != nil && disk.Path == r.disk.Path {
			r.disk.FreeBytes = disk.FreeBytes
		}
	}
	if r.result.Space = spaceFor(need, r.disk.FreeBytes); !r.result.Space.Fits {
		return r.stop(&stopError{StopNoRoom, errors.New("the disk has too little free space")})
	}
	if err := r.chosen.still(); err != nil {
		return nil, err // the first new file is next
	}
	if err := r.begin(header); err != nil {
		return r.stop(r.diskProblem(err))
	}
	defer func() { _ = r.list.file.Close() }()
	r.copySetup()
	r.done = Progress{Stage: "copy", Total: r.result.Chosen}
	if err := r.eachWork(work, r.one); err != nil {
		return r.stop(err)
	}
	if err := r.list.flush(); err != nil {
		return r.stop(r.diskProblem(err))
	}
	if err := r.check(); err != nil {
		return r.stop(err)
	}
	r.finishCounts(r.covers)
	r.result.State = StateIncomplete
	if r.result.Check == checkPassed && r.result.Checked.Files == r.result.Chosen.Files && len(r.partly) == 0 && len(r.result.StillOpen) == 0 {
		r.result.State = StateComplete
	}
	return r.result, nil
}

// finishCounts names what is missing. covered are the places that this run looked at up to
// its end.
func (r *copier) finishCounts(covered []string) {
	r.result.NotCopied, r.result.NotOnDisk = r.missed.list(), r.lost.list()
	open := slices.Clone(r.away)
	if r.index != nil {
		if r.looked {
			r.index.compared(r.result.Check)
		}
		for _, one := range r.index.stillOpen(covered, r.absent) {
			if one.Reason != ReasonPlaceMissing || !slices.ContainsFunc(r.away, func(a StillOpen) bool { return a.Folder == one.Folder }) {
				open = append(open, one)
			}
		}
	}
	slices.SortStableFunc(open, func(a, b StillOpen) int { return strings.Compare(a.Folder, b.Folder) })
	r.result.StillOpen = append([]StillOpen{}, open...)
}

// stop ends the run and says how far it came.
func (r *copier) stop(err error) (*CopyResult, error) {
	stopped := &stopError{}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		stopped = &stopError{StopCancelled, err}
	case !errors.As(err, &stopped):
		return r.result, err
	}
	if r.list != nil {
		_ = r.list.flush()
	}
	r.result.State, r.result.Stopped = StateStopped, stopped.reason
	for way, reason := range r.unnamed {
		r.missed.add(reason, r.source(way), 0)
	}
	reached := Count{r.result.Copied.Files + r.result.Kept.Files + r.missed.files(), r.result.Copied.Bytes + r.result.Kept.Bytes}
	for _, one := range r.missed {
		reached.Bytes += one.Bytes
	}
	r.missed.addCount(ReasonNotReached, Count{r.result.Chosen.Files - reached.Files, max(0, r.result.Chosen.Bytes-reached.Bytes)})
	r.finishCounts(nil)
	if r.names != nil {
		r.names.sync.failed(err)
		r.warn()
	}
	return r.result, stopped
}

// diskProblem makes the reason of a stop from an error of the disk.
func (r *copier) diskProblem(err error) error { return diskProblem(err) }

func diskProblem(err error) error {
	var stopped *stopError
	switch {
	case err == nil, errors.As(err, &stopped), errors.Is(err, context.Canceled):
		return err
	case noRoom(err):
		return &stopError{StopDiskFull, err}
	}
	return &stopError{StopDisk, err}
}

func (r *copier) chooseDisk() error {
	wanted := filepath.Clean(r.options.Disk)
	chosen, closed := expectDisk(wanted, r.options.DiskID, ErrNoDisk)
	r.chosen = chosen
	disks, err := r.c.Disks()
	if err != nil {
		return err
	}
	at := slices.IndexFunc(disks, func(d Disk) bool { return filepath.Clean(d.Path) == wanted })
	if at < 0 {
		return ErrNoDisk
	}
	if closed != nil {
		return fmt.Errorf("%w: %w", ErrDisk, closed)
	}
	r.disk = disks[at]
	if err := chosen.is(&r.disk); err != nil {
		return err
	}
	home := diskOf(disks, resolvedPath(r.c.Home))
	switch {
	case r.disk.system || home != nil && home.Path == r.disk.Path:
		return fmt.Errorf("%w: it is the disk of this computer", ErrDisk)
	case r.disk.Connection == ConnectionNetwork || r.disk.Connection == ConnectionCloud:
		return fmt.Errorf("%w: it is no disk that you can carry", ErrDisk)
	case !r.disk.Writable && r.disk.Problem == problemReadOnlyNTFS:
		return fmt.Errorf("%w: %w", ErrDisk, ErrLeftInUse)
	case !r.disk.Writable:
		return fmt.Errorf("%w: this computer cannot write to it", ErrDisk)
	}
	r.result.Disk, r.result.DiskID = r.disk.Name, r.disk.ID
	return nil
}

// chooseFolder finds the folder that this computer continues, or a free name.
func (r *copier) chooseFolder() error {
	top := filepath.Join(r.disk.Path, diskFolder)
	folders, err := copyFolders(top)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%w: %s: %w", ErrDisk, diskFolder, err)
	}
	own := cutName(safeName(r.c.Name))
	best, bestDate := "", ""
	taken := map[string]bool{}
	for _, folder := range folders {
		name := filepath.Base(folder)
		taken[sameNameKey(name)] = true
		numbers, err := listNumbers(folder)
		if err != nil {
			continue
		}
		date := ""
		if len(numbers) == 0 {
			// A run that ended before its list leaves a folder with nothing but its own
			// unfinished files.
			if !strings.HasPrefix(name, own) {
				continue
			}
			if !r.unused(folder) {
				r.notReadable()
				continue
			}
		} else if head, err := newestHead(r.ctx, folder, numbers); err != nil {
			if strings.HasPrefix(name, own) {
				r.notReadable()
			}
			continue
		} else if !r.c.continues(&head) {
			continue
		} else {
			date = "1" + head.Date
		}
		if best == "" || date > bestDate {
			best, bestDate = folder, date
		}
	}
	if best != "" && bestDate != "" {
		index, err := readCopy(r.ctx, best, r.c.continues)
		switch {
		case r.ctx.Err() != nil:
			return r.ctx.Err()
		case errors.Is(err, ErrTooLarge):
			best = "" // start again in a new folder
		case err != nil:
			return fmt.Errorf("%w: %w", ErrDisk, err)
		default:
			r.index, r.number, r.result.Continued = index, index.last+1, true
		}
	}
	if best == "" {
		name := own
		for n := 2; taken[sameNameKey(name)] || exists(filepath.Join(top, name)); n++ {
			if name = fmt.Sprintf("%s (%d)", own, n); n > maxFolders {
				return fmt.Errorf("%w: too many copies", ErrDisk)
			}
		}
		best = filepath.Join(top, name)
	}
	r.folder = best
	r.result.Folder, r.result.Path, r.result.Number = filepath.Base(best), best, r.number
	return nil
}

// notReadable warns once that a folder with the name of this computer has no list.
func (r *copier) notReadable() {
	const warning = "earlier_copy_not_readable"
	if !slices.Contains(r.result.Warnings, warning) {
		r.result.Warnings = append(r.result.Warnings, warning)
	}
}

// newestHead gives the first line of the newest list that has a readable one: damage to one
// list must not make the engine forget the whole copy.
func newestHead(ctx context.Context, folder string, numbers []int) (head listHead, err error) {
	err = ErrNoCopy
	for i := len(numbers) - 1; i >= 0 && err != nil && ctx.Err() == nil; i-- {
		if head, err = readHead(ctx, folder, numbers[i]); err == nil && !head.readable {
			err = ErrNoCopy
		}
	}
	return head, err
}

func cutName(name string) string {
	if runes := []rune(name); len(runes) > 60 {
		return safeName(string(runes[:60]))
	}
	return name
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !gone(err)
}

// gone says that nothing has this name. A file can stand where a folder above it was.
func gone(err error) bool { return os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) }

// leavesHome says that the way to path leads out of the home folder, also through a link to
// something that is not there.
func (c *Computer) leavesHome(path string) bool {
	home := resolvedPath(c.Home)
	if !within(home, resolvedPath(path)) {
		return true
	}
	for path = filepath.Clean(path); ; path = filepath.Dir(path) {
		if resolved := resolvedPath(path); resolved == home || filepath.Dir(path) == path {
			return false
		}
		if info, err := os.Lstat(path); err == nil && safepath.LeadsElsewhere(path, info) {
			if _, err := os.Stat(path); err != nil {
				return true
			}
		}
	}
}

// placeAway says that a folder is not there. One that nobody may read is there.
func placeAway(path string) bool {
	info, err := os.Lstat(path)
	if err == nil && safepath.LeadsElsewhere(path, info) {
		info, err = os.Stat(path)
	}
	return gone(err) || err == nil && info.Mode().IsRegular()
}

// unused says that a folder without a list holds nothing, or only what a first run of this
// computer left when it stopped.
func (r *copier) unused(folder string) bool {
	return eachEntry(folder, func(entry os.DirEntry) error {
		if entry.Name() == filesFolder && entry.IsDir() && empty(filepath.Join(folder, filesFolder)) {
			return nil
		}
		if entry.Type().IsRegular() && r.c.knows(ownerOf(entry.Name())) {
			return nil
		}
		return errStop
	}) == nil
}

func empty(folder string) bool {
	return eachEntry(folder, func(os.DirEntry) error { return errStop }) == nil
}

// header makes the first line of the list, with the names of the added folders.
func (r *copier) header() (*record, []sourceRoot, error) {
	added := map[string]string{}
	if r.index != nil {
		for _, head := range r.index.lists {
			for name, from := range head.Added {
				if r.c.continues(&head) && safeName(name) == name {
					added[name] = from
				}
			}
		}
	}
	roots, err := r.c.sourceRoots(r.options.Places, r.options.Added, added)
	if err != nil {
		return nil, nil, err
	}
	header := &record{Type: "list", Format: listFormat, Version: 1, Run: r.run, Computer: r.c.Name, Account: r.c.Account, System: r.c.System,
		Date: r.c.time().Format(time.RFC3339), Added: map[string]string{}}
	r.since = r.c.connectionOf(r.disk.Path)
	header.Connection = r.since
	r.roots = map[string]string{}
	var known map[string]bool
	if r.index != nil {
		known = r.index.starts()
	}
	missing := func(id, start, path string, not absence) {
		r.result.PlacesMissing = append(r.result.PlacesMissing, MissingPlace{ID: id, Folder: start, Path: validText(path), Empty: not.empty})
		r.absent = append(r.absent, start)
		// A place in the home folder that this computer never had is only named. One that the person
		// moved to another drive, or to a share, is one that the engine did not see.
		if slices.Contains(r.asked, id) || known[start] || not.away {
			r.away = append(r.away, StillOpen{ID: id, Folder: start, Reason: ReasonPlaceMissing})
		}
	}
	if slices.Contains(r.asked, addedID) && len(r.options.Added) == 0 {
		missing(addedID, addedFolder, "", absence{})
	}
	for _, root := range roots {
		r.roots[root.folder] = root.path
		if name, ok := strings.CutPrefix(root.folder, addedFolder+"/"); ok {
			header.Added[name] = root.shown
		}
		if not := r.c.notThere(root); !not.is { // a folder that is away is not looked at, and covers nothing
			header.Selected = append(header.Selected, root.folder)
		} else {
			missing(root.place, root.folder, root.shown, not)
		}
	}
	for name, from := range added {
		// Its files come along with a folder around it, under another path.
		if start := addedFolder + "/" + name; !slices.Contains(header.Selected, start) &&
			slices.ContainsFunc(roots, func(root sourceRoot) bool { return !placeAway(from) && within(root.path, resolvedPath(from)) }) {
			header.Selected = append(header.Selected, start)
		}
	}
	slices.Sort(header.Selected)
	header.Absent = r.absent
	r.covers = header.Selected
	return header, roots, nil
}

// source gives the file on this computer for a path in the list.
func (r *copier) source(way string) string {
	names := 1
	if strings.HasPrefix(way, addedFolder+"/") {
		names = 2
	}
	parts := strings.SplitN(way, "/", names+1)
	return filepath.Join(r.roots[strings.Join(parts[:names], "/")], filepath.FromSlash(parts[names]))
}

// plan walks the folders once. It writes the list of work into the state folder, so that the
// number of files does not matter for the memory, and counts the room that the run needs.
func (r *copier) plan(roots []sourceRoot) (string, int64, error) {
	folder := filepath.Join(r.c.StateDir, "files")
	if err := r.c.stateFolder(&flushes{}, folder); err != nil {
		return "", 0, err
	}
	name := "copy.jsonl"
	if r.options.DryRun {
		name = "copy-plan.jsonl"
	}
	path := filepath.Join(folder, name)
	file, err := os.CreateTemp(folder, temporaryPrefix+"work-*")
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	buffered := bufio.NewWriter(file)
	lines := json.NewEncoder(buffered)
	left := leftOuts{}
	var fresh, growth, largest, overhead int64
	var matched, scanned Count
	var earlier Count
	if r.index != nil {
		for _, versions := range r.index.files {
			earlier.add(versions[0].size)
		}
	}
	err = r.c.walkRoots(r.ctx, roots, filepath.Join(resolvedPath(r.disk.Path), diskFolder), func(f found) error {
		if f.library {
			return nil
		}
		if f.reason == ReasonPlaceMissing {
			if slices.Contains(r.absent, f.root.folder) {
				return nil // named already
			}
			f.reason = ReasonNotReadable // it was there a moment ago
		}
		line := workLine{Place: f.root.place, Reason: f.reason}
		line.setPath(f.way)
		if f.info != nil && !f.info.IsDir() {
			line.Size = f.info.Size()
		}
		scanned.add(line.Size)
		r.options.Progress(Progress{Stage: "scan", Done: scanned})
		old, known := r.earlier(f.way)
		if known {
			matched.add(old.size)
			if r.mark(f.way, markFound); f.reason == "" && r.options.DryRun {
				r.mark(f.way, markTaken)
			}
		}
		if f.reason != "" {
			left.add(f.reason, f.path, line.Size)
			if known {
				r.old.add(old.size)
			}
			if f.reason == ReasonNotReadable || f.reason == ReasonPlaceNotAsked {
				start := f.root.folder
				if r.partly[start] == nil {
					r.partly[start] = map[string]Count{}
				}
				count := r.partly[start][f.reason]
				count.add(line.Size)
				r.partly[start][f.reason] = count
			}
			return lines.Encode(line)
		}
		line.Modified = f.info.ModTime().UTC().Format(time.RFC3339Nano)
		r.result.Chosen.add(line.Size)
		overhead += int64(500 + 3*len(f.way))
		if limit := r.disk.largestFile(); limit > 0 && line.Size > limit {
			line.Reason = ReasonTooLarge
			if r.options.DryRun {
				r.missed.add(ReasonTooLarge, f.path, line.Size)
			}
			return lines.Encode(line)
		}
		size := r.disk.onDisk(line.Size)
		there := int64(-1)
		if known {
			if info, err := os.Lstat(r.stored(old.stored)); err == nil && info.Mode().IsRegular() {
				there = info.Size()
			}
		}
		switch {
		case there >= 0 && r.same(old, f.info) && there == old.size:
			r.addPlanned(&r.result.Kept, line.Size)
		case there >= 0:
			growth += max(0, size-r.disk.onDisk(there))
			largest = max(largest, r.disk.onDisk(there))
			r.addPlanned(&r.result.Copied, line.Size)
		default:
			fresh += size
			r.addPlanned(&r.result.Copied, line.Size)
		}
		return lines.Encode(line)
	})
	if err = errors.Join(err, buffered.Flush(), file.Close()); err == nil {
		err = safepath.AtomicRename(file.Name(), path)
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", 0, err
	}
	r.result.LeftOut, r.result.NamesFile = left.list(), path
	r.result.OnlyEarlier = Count{earlier.Files - matched.Files, earlier.Bytes - matched.Bytes}
	return path, fresh + growth + largest + r.disk.onDisk(overhead), nil
}

func (r *copier) addPlanned(count *Count, size int64) {
	if r.options.DryRun {
		count.add(size)
	}
}

func (r *copier) earlier(way string) (version, bool) {
	if r.index == nil {
		return version{}, false
	}
	versions := r.index.files[way]
	if len(versions) == 0 {
		return version{}, false
	}
	return versions[0], true
}

func (r *copier) mark(way string, m mark) {
	if r.index != nil {
		if versions := r.index.files[way]; len(versions) > 0 {
			versions[0].mark = m
		}
	}
}

func (r *copier) stored(stored string) string {
	return filepath.Join(r.folder, filesFolder, filepath.FromSlash(stored))
}

func (r *copier) same(v version, info os.FileInfo) bool {
	return v.size == info.Size() && v.modified.Equal(info.ModTime())
}

// leftovers counts, and with remove takes away, the unfinished files that this computer left
// in the folder. It never touches one with an ID that this computer does not know.
func (r *copier) leftovers(remove bool) (int64, error) {
	if !exists(r.folder) {
		return 0, nil
	}
	var size int64
	err := r.c.ownTemporaries(r.ctx, r.folder, func(path string, info os.FileInfo) error {
		size += info.Size()
		if remove {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	})
	return size, err
}

// begin makes the folder and the list of this run. The list has its name only when its first
// line is on the disk.
func (r *copier) begin(header *record) error {
	top := filepath.Dir(r.folder)
	if _, err := makeFolder(top); err != nil {
		return err
	}
	if r.index != nil {
		if err := realFolder(r.folder); err != nil {
			return err
		}
	} else if err := os.Mkdir(r.folder, 0o755); err != nil && (!errors.Is(err, os.ErrExist) || realFolder(r.folder) != nil || !r.unused(r.folder)) {
		return err
	}
	files := filepath.Join(r.folder, filesFolder)
	if _, err := makeFolder(files); err != nil {
		return err
	}
	r.names = newStoredNames(files, r.index)
	// Also for a folder that is there: a run that stopped can have made it a moment ago.
	// The last one flushes the volume, and with it everything that such a run left.
	if err := errors.Join(r.names.sync.name(top), r.names.sync.name(r.folder), r.names.sync.newFolder(files)); err != nil {
		return err
	}
	temporary := filepath.Join(r.folder, temporaryName(r.run, 0))
	list, err := openLines(temporary, os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	checkpoint.Reached("list-made", temporary)
	if err := errors.Join(list.addNow(header), list.file.Close()); err != nil {
		return err
	}
	checkpoint.Reached("list-started", temporary)
	path := filepath.Join(r.folder, listName(r.number))
	if err := r.c.move(temporary, path); err != nil {
		return err
	}
	checkpoint.Reached("list-named", path)
	if r.list, err = openLines(path, 0); err != nil {
		return err
	}
	for start, reasons := range r.partly {
		for reason, count := range reasons {
			if err := r.list.add(record{Type: "left", Path: start, Result: reason, Count: &count}); err != nil {
				return err
			}
		}
	}
	for _, one := range r.away {
		if placeID(one.Folder) != "" {
			if err := r.list.add(record{Type: "left", Path: one.Folder, Result: ReasonPlaceMissing}); err != nil {
				return err
			}
		}
	}
	return nil
}

// setupRecord is what a setup file says about the files that were saved with it.
func (r *copier) setupRecord() *bundle.PersonalFiles {
	return &bundle.PersonalFiles{Disk: validText(r.disk.Name), Folder: r.result.Folder, RunID: r.run, Files: r.result.Chosen.Files, Bytes: r.result.Chosen.Bytes, Date: r.c.time().UTC().Format(time.RFC3339)}
}

func (r *copier) setupFailed(err error) {
	r.result.Setup = &SetupCopy{State: "failed", Error: err.Error()}
	r.result.Warnings = append(r.result.Warnings, "setup_not_saved")
}

// comesToTheDisk says that the setup at path lies on the disk of the copy, or in a folder that the run
// copies. It compares the folders by identity too, because one folder can have several paths.
func (r *copier) comesToTheDisk(path string, roots []sourceRoot) bool {
	folders := []string{r.disk.Path, resolvedPath(r.disk.Path)}
	for _, root := range roots {
		folders = append(folders, root.path)
	}
	var known []os.FileInfo
	for _, folder := range folders {
		if info, err := os.Stat(folder); err == nil {
			known = append(known, info)
		}
	}
	for _, start := range []string{path, resolvedPath(path)} {
		if slices.ContainsFunc(folders, func(folder string) bool { return within(folder, start) }) {
			return true
		}
		for above := filepath.Dir(start); ; above = filepath.Dir(above) {
			if info, err := os.Stat(above); err == nil && slices.ContainsFunc(known, func(one os.FileInfo) bool { return os.SameFile(one, info) }) {
				return true
			}
			if above == filepath.Dir(above) {
				break
			}
		}
	}
	return false
}

// copySetup puts the record into the setup file and, without RecordOnly, the setup file on the disk.
// A problem here never stops the files.
func (r *copier) copySetup() {
	if r.result.Setup == nil || r.result.Setup.State != StatePlanned {
		return
	}
	err := bundle.SetPersonalFiles(r.options.Setup, r.setupRecord())
	if r.options.RecordOnly {
		if err != nil {
			r.setupFailed(err) // the setup lies on this computer, so this says nothing about the disk
			return
		}
		r.result.Setup = &SetupCopy{State: "recorded"}
		checkpoint.Reached("setup-recorded", r.options.Setup)
		return
	}
	temporary := filepath.Join(r.folder, r.nextTemporary())
	target := filepath.Join(r.folder, setupName(r.number))
	if err == nil {
		var file *os.File
		if file, err = os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
			_, err = safepath.CopyPersonFile(r.ctx, r.options.Setup, file, nil)
			if err = errors.Join(err, durable.Flush(file.Name(), file.Sync), file.Close()); err == nil {
				err = r.c.move(temporary, target)
			}
			if err != nil {
				_ = os.Remove(temporary)
			}
		}
	}
	if err != nil {
		r.names.sync.failed(err)
		r.setupFailed(err)
		return
	}
	r.result.Setup = &SetupCopy{State: "saved", Path: target}
	checkpoint.Reached("setup-named", target)
}

func (r *copier) nextTemporary() string {
	r.count++
	return temporaryName(r.run, r.count)
}

// eachWork reads the list of work again, and gives the files that come along.
func (r *copier) eachWork(path string, each func(way string, line *workLine) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	lines := json.NewDecoder(bufio.NewReader(file))
	for {
		var line workLine
		if err := lines.Decode(&line); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		if line.Reason != "" && line.Reason != ReasonTooLarge {
			continue
		}
		way, err := line.path()
		if err != nil {
			return err
		}
		if err := each(way, &line); err != nil {
			return err
		}
	}
}

// one takes one file along, or names why not.
func (r *copier) one(way string, line *workLine) error {
	if line.Reason != "" {
		return r.miss(way, line.Size, line.Reason)
	}
	source := r.source(way)
	if old, ok := r.earlier(way); ok {
		kept, err := r.keep(way, source, old)
		if err != nil || kept {
			return err
		}
	}
	v, reason, err := r.copyFile(way, source)
	if err != nil {
		return err
	}
	if reason == "" || r.unnamed[way] != "" {
		r.mark(way, markTaken)
	}
	if r.unnamed[way] != "" {
		r.progress(line.Size) // the check tries it once more
		return nil
	}
	if reason != "" {
		return r.miss(way, line.Size, reason)
	}
	r.result.Copied.add(line.Size)
	r.nameChanged(way, v.stored)
	r.progress(line.Size)
	return nil
}

func (r *copier) nameChanged(way, stored string) {
	if stored != way {
		r.result.ChangedNames.add(way, stored)
	}
}

// moving shows the progress inside of a large file. A second attempt starts it again.
func (r *copier) moving() (start func(), add func(int64)) {
	var part int64
	return func() { part = 0 }, func(n int64) {
		part += n
		now := r.done
		now.Done.Bytes = min(now.Done.Bytes+part, max(now.Total.Bytes, now.Done.Bytes))
		r.options.Progress(now)
	}
}

func (r *copier) progress(size int64) {
	r.done.Done.add(size)
	r.options.Progress(r.done)
}

// miss names a file that does not come along, in the list and in the result.
func (r *copier) miss(way string, size int64, reason string) error {
	entry := record{Type: "file", Size: size, Result: reason}
	entry.setPath(way)
	if err := r.list.add(entry); err != nil {
		return r.diskProblem(err)
	}
	r.missed.add(reason, r.source(way), size)
	if old, ok := r.earlier(way); ok {
		r.old.add(old.size)
	}
	r.progress(size)
	return nil
}

// keep looks whether an earlier run already copied the file as it is now. It reads the
// original again: a program can change a file and set its old date back.
func (r *copier) keep(way, source string, old version) (bool, error) {
	info, err := os.Lstat(source)
	if err != nil || !r.same(old, info) {
		return false, nil
	}
	there, err := os.Lstat(r.stored(old.stored))
	if err != nil || !there.Mode().IsRegular() || there.Size() != old.size || r.throughLink(old.stored) {
		return false, nil
	}
	start, add := r.moving()
	file, err := r.c.readSource(r.ctx, source, func() (io.Writer, error) { start(); return io.Discard, nil }, add)
	if r.ctx.Err() != nil {
		return false, r.ctx.Err()
	}
	if err != nil || file.SHA256 != old.sha256 {
		return false, nil // copyFile names the reason, or copies it anew
	}
	if !r.index.ended[old.run] {
		// The run that wrote it stopped. What the system only remembers is no copy.
		if err := r.names.flush(old.stored); r.names.sync.failed(err) {
			return false, r.diskProblem(err)
		} else if err != nil {
			return false, nil
		}
	}
	if err := r.list.add(old.record(way, resultKept)); err != nil {
		return false, r.diskProblem(err)
	}
	r.mark(way, markTaken)
	r.result.Kept.add(old.size)
	r.nameChanged(way, old.stored)
	r.progress(old.size)
	return true, nil
}

// throughLink says that a folder on the way to a stored file is not a real folder.
func (r *copier) throughLink(stored string) bool {
	return linkOnTheWay(filepath.Join(r.folder, filesFolder), stored)
}

func linkOnTheWay(top, stored string) bool {
	path := top
	if realFolder(path) != nil {
		return true
	}
	names := strings.Split(stored, "/")
	for _, name := range names[:len(names)-1] {
		if path = filepath.Join(path, name); realFolder(path) != nil {
			return true
		}
	}
	return false
}

// copyFile brings one file to the disk: under an unfinished name, with its entry, and only
// then under its own name. It gives a reason when only this file cannot come along.
func (r *copier) copyFile(way, source string) (version, string, error) {
	folder, err := r.names.folder(way[:strings.LastIndexByte(way, '/')])
	if err != nil {
		reason, err := r.oneName(err)
		return version{}, reason, err
	}
	temporary := filepath.Join(r.names.full(folder), r.nextTemporary())
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		reason, err := r.oneName(err)
		return version{}, reason, err
	}
	r.failed = 0
	withoutMemory(file)
	checkpoint.Reached("copy-started", temporary)
	drop := func(reason string, err error) (version, string, error) {
		_ = file.Close()
		_ = os.Remove(temporary)
		return version{}, reason, err
	}
	start, add := r.moving()
	original, err := r.c.readSource(r.ctx, source, func() (io.Writer, error) {
		start()
		if err := file.Truncate(0); err != nil {
			return nil, err
		}
		_, err := file.Seek(0, io.SeekStart)
		return file, err
	}, add)
	var write *safepath.WriteError
	switch {
	case r.ctx.Err() != nil:
		return drop("", r.ctx.Err())
	case errors.As(err, &write) && tooLarge(err):
		return drop(ReasonTooLarge, nil)
	case errors.As(err, &write):
		return drop("", r.diskProblem(err))
	case err != nil:
		return drop(sourceProblem(err), nil)
	}
	checkpoint.Reached("copied", temporary)
	if err := errors.Join(durable.Flush(file.Name(), file.Sync), file.Close(), r.names.sync.folder(filepath.Dir(temporary))); err != nil {
		return drop("", r.diskProblem(err))
	}
	// Only for a person who looks at the disk; the list holds the exact date.
	_ = os.Chtimes(temporary, original.Modified, original.Modified)
	checkpoint.Reached("flushed", temporary)
	v := version{size: original.Size, modified: original.Modified, sha256: original.SHA256, run: r.number,
		canRun: r.c.System != "windows" && original.Mode&0o111 != 0, internet: r.c.hasInternetMark(source)}
	stored, state, err := r.freeName(way, folder, v)
	if err != nil {
		reason, err := r.oneName(err)
		return drop(reason, err)
	}
	v.stored = stored
	if state == nameHasContent {
		if err := r.names.flush(stored); err != nil {
			reason, err := r.oneName(err)
			return drop(reason, err)
		}
	}
	if err := r.list.addNow(v.record(way, resultCopied)); err != nil {
		return drop("", r.diskProblem(err))
	}
	checkpoint.Reached("listed", temporary)
	target := r.names.full(stored)
	switch state {
	case nameHasContent:
		_ = os.Remove(temporary)
	case nameIsOurs:
		err = durable.Replace(temporary, target)
		if err == nil {
			err = r.names.sync.renamed(target)
		}
	default:
		err = r.c.move(temporary, target)
	}
	if err != nil {
		if !exists(temporary) {
			return drop("", r.diskProblem(err)) // it has its name, but nobody knows whether the disk does
		}
		reason, err := r.oneName(err)
		if err == nil {
			r.unnamed[way] = reason
		}
		return drop(reason, err)
	}
	delete(r.unnamed, way)
	r.names.own(stored, hashOf(kindFile, way))
	checkpoint.Reached("named", target)
	return v, "", nil
}

// oneName decides whether an error of a name on the disk is a matter of this one name or of
// the disk.
func (r *copier) oneName(err error) (string, error) {
	var stopped *stopError
	switch {
	case errors.As(err, &stopped):
		return "", err
	case r.names.sync.failed(err):
		return "", r.diskProblem(err) // a flush of another file could say yes and hide it
	case errors.Is(err, errNoFreeName):
		return ReasonTooManyNames, nil
	case nameTooLong(err):
		return ReasonNameTooLong, nil
	case noRoom(err):
		return "", r.diskProblem(err)
	case realFolder(filepath.Join(r.folder, filesFolder)) != nil:
		return "", r.diskProblem(err)
	case usedByAnother(err):
		return ReasonInUse, nil
	case os.IsPermission(err):
		return ReasonOtherProblem, nil // one folder can hold many files that nobody lets the engine write
	}
	if r.failed++; r.failed > 20 {
		return "", r.diskProblem(err)
	}
	return ReasonOtherProblem, nil
}

type nameState int

const (
	nameIsFree     nameState = iota
	nameIsOurs               // it holds exactly an earlier version of this path
	nameHasContent           // it already holds the content of the new version
)

// freeName finds the name for a new version. A name that exists is used only when it holds
// one of the versions that this computer wrote for the same path. Everything else on the disk
// belongs to the person and stays.
func (r *copier) freeName(way, folder string, v version) (string, nameState, error) {
	name := way[strings.LastIndexByte(way, '/')+1:]
	var versions []version
	var candidates []string
	if r.index != nil {
		if versions = r.index.files[way]; len(versions) > 0 && strings.HasPrefix(versions[0].stored, folder+"/") {
			candidates = append(candidates, versions[0].stored)
		}
	}
	if own, ok := r.now[way]; ok {
		versions = append([]version{own}, versions...)
	}
	for try := range maxTries {
		candidates = append(candidates, folder+"/"+storedName(name, try))
	}
	for _, stored := range candidates {
		if !r.names.free(stored, way) {
			continue
		}
		path := r.names.full(stored)
		info, err := os.Lstat(path)
		if gone(err) {
			return stored, nameIsFree, nil
		}
		if err != nil {
			return "", 0, err
		}
		if !info.Mode().IsRegular() || safepath.LeadsElsewhere(path, info) {
			continue
		}
		possible := info.Size() == v.size || slices.ContainsFunc(versions, func(o version) bool { return o.stored == stored && o.size == info.Size() })
		if !possible {
			continue
		}
		there, err := safepath.CopyPersonFile(r.ctx, path, io.Discard, nil)
		if r.ctx.Err() != nil {
			return "", 0, r.ctx.Err()
		}
		if err != nil {
			continue
		}
		if there.SHA256 == v.sha256 {
			return stored, nameHasContent, nil
		}
		if slices.ContainsFunc(versions, func(o version) bool { return o.stored == stored && o.sha256 == there.SHA256 }) {
			return stored, nameIsOurs, nil
		}
	}
	return "", 0, errNoFreeName
}

// check reads every chosen file back from the disk and compares it with the content that the
// original had in this run. Then it does the same for the files of earlier runs that this one
// does not bring. A system that does not say whether the bytes came from the disk proves no
// copy good, but still each one bad that it gives other bytes for.
func (r *copier) check() error {
	x := &checker{}
	if err := x.open(r.ctx, r.folder, r.number); err != nil {
		return r.diskProblem(err)
	}
	defer x.close()
	r.done = Progress{Stage: "check", Total: Count{r.result.Copied.Files + r.result.Kept.Files, r.result.Copied.Bytes + r.result.Kept.Bytes}}
	failed := map[string]string{}
	sure := true
	for {
		entry, way, v, err := x.next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return r.diskProblem(err)
		}
		if entry == nil {
			return r.diskProblem(errors.New("the list on the disk is damaged"))
		}
		equal, past, err := r.equalOnDisk(v)
		if err != nil {
			return r.diskProblem(err)
		}
		if entry.Result == resultKept {
			old, _ := r.earlier(way)
			past = past || r.reconnectedSince(old)
		}
		late := r.unnamed[way] != ""
		if !equal && (entry.Result == resultKept || late) {
			// The disk no longer holds what an earlier run wrote, or another program held the new
			// file when it should get its name. The original is still here.
			r.now[way] = v
			again, reason, err := r.copyFile(way, r.source(way))
			delete(r.now, way)
			if err != nil {
				return err
			}
			if reason == "" {
				if equal, past, err = r.equalOnDisk(again); err != nil {
					return r.diskProblem(err)
				}
				v = again
				if late {
					r.result.Copied.add(v.size)
					r.nameChanged(way, v.stored)
				}
			}
		}
		reason := r.unnamed[way]
		delete(r.unnamed, way)
		if reason != "" {
			// It is named below, once.
		} else if !equal {
			reason = ReasonCheckFailed
		} else if info, err := os.Lstat(r.source(way)); err == nil && !r.same(v, info) {
			reason = ReasonChanged // the copy is good, but it is no longer what the person has
		}
		if reason != "" {
			failed[way] = reason
			r.missed.add(reason, r.source(way), v.size)
		} else if past {
			r.result.Checked.add(v.size)
		} else {
			sure = false
		}
		checkpoint.Reached("checked", r.stored(v.stored))
		r.progress(v.size)
	}
	earlier, err := r.checkEarlier(failed)
	if err != nil {
		return err
	}
	return r.end(sure && earlier, failed)
}

// earlierWays are the files of earlier runs that this run does not bring.
func (r *copier) earlierWays() (ways []string, count Count) {
	if r.index != nil {
		for way, versions := range r.index.files {
			if versions[0].mark != markTaken {
				ways = append(ways, way)
				count.add(versions[0].size)
			}
		}
	}
	slices.Sort(ways)
	return ways, count
}

// lookForEarlier is checkEarlier for a dry run: it reads no file, and compares only the size.
func (r *copier) lookForEarlier() error {
	ways, _ := r.earlierWays()
	for i, way := range ways {
		if i%100 == 0 && r.ctx.Err() != nil {
			return r.ctx.Err()
		}
		old, _ := r.earlier(way)
		if info, err := os.Lstat(r.stored(old.stored)); gone(err) {
			r.lose(way, old, ReasonMissing)
		} else if err != nil || !info.Mode().IsRegular() || info.Size() != old.size {
			r.lose(way, old, ReasonCheckFailed)
		}
	}
	return nil
}

// lose names a file of an earlier run that the disk does not hold any more.
func (r *copier) lose(way string, old version, reason string) {
	r.lost.add(reason, r.shown(way), old.size)
	count := &r.result.OnlyEarlier
	if old.mark == markFound {
		count = &r.old
	}
	count.Files, count.Bytes = count.Files-1, count.Bytes-old.size
}

// shown gives the file on this computer for a path in the list, or the path itself for a
// place that this run does not have.
func (r *copier) shown(way string) string {
	if r.roots[startOf(way)] == "" {
		return way
	}
	return r.source(way)
}

// checkEarlier reads the files that only earlier runs brought: they can be the last copies.
func (r *copier) checkEarlier(failed map[string]string) (sure bool, err error) {
	sure = true
	ways, total := r.earlierWays()
	if len(ways) > 0 {
		r.done = Progress{Stage: "check-earlier", Total: total}
		r.options.Progress(r.done)
	}
	for _, way := range ways {
		old, _ := r.earlier(way)
		equal, past, err := r.equalOnDisk(old)
		if err != nil {
			return false, r.diskProblem(err)
		}
		if equal {
			sure = sure && (past || r.reconnectedSince(old))
		} else {
			reason := ReasonCheckFailed
			if !exists(r.stored(old.stored)) {
				reason = ReasonMissing
			}
			failed[way] = reason
			r.lose(way, old, reason)
		}
		r.progress(old.size)
	}
	r.looked = true
	return sure, nil
}

// reconnectedSince says that the disk was away after the engine wrote this version. What the
// system remembers of it now came from the disk.
func (r *copier) reconnectedSince(v version) bool {
	then := r.index.connected[v.written]
	return r.since != "" && then != "" && then != r.since
}

// end writes how the run ended. The last line stands for all others: it comes only after
// everything that they name is on the disk.
func (r *copier) end(sure bool, failed map[string]string) error {
	if err := r.names.flushAll(); err != nil {
		return r.diskProblem(err)
	}
	state := checkPassed
	if len(failed) > 0 {
		state = checkFailed
	}
	if r.names.sync.refused {
		state = checkNotRun
		r.warn()
	}
	if !sure || r.result.Chosen.Files == 0 && r.since == "" && !r.c.tellsPastMemory(r.folder) {
		state = checkNotRun
		warning := "check_not_possible"
		if r.result.Reconnect = r.since != "" || r.c.tellsPastMemory(r.folder); r.result.Reconnect {
			warning = "check_needs_reconnect"
		}
		r.result.Warnings = append(r.result.Warnings, warning)
	}
	for _, way := range slices.Sorted(maps.Keys(failed)) {
		entry := record{Type: "check", Result: failed[way]}
		entry.setPath(way)
		if err := r.list.add(entry); err != nil {
			return r.diskProblem(err)
		}
	}
	if err := r.list.flush(); err != nil {
		return r.diskProblem(err)
	}
	checkpoint.Reached("check-written", r.list.path)
	offered := r.result.OnlyEarlier
	for _, count := range []Count{r.result.Copied, r.result.Kept, r.old} {
		offered.Files, offered.Bytes = offered.Files+count.Files, offered.Bytes+count.Bytes
	}
	if err := r.list.addNow(record{Type: "check", State: state, Count: &offered}); err != nil {
		return r.diskProblem(err)
	}
	checkpoint.Reached("ended", r.list.path)
	r.result.Check = state
	return nil
}

func (r *copier) equalOnDisk(v version) (equal, past bool, err error) {
	path := r.stored(v.stored)
	info, err := os.Lstat(path)
	if gone(err) && realFolder(r.folder) == nil {
		return false, true, nil
	}
	if err != nil {
		return false, false, err
	}
	if !info.Mode().IsRegular() || r.throughLink(v.stored) {
		return false, true, nil
	}
	_, add := r.moving()
	sum, size, past, err := r.c.hashPastMemory(r.ctx, path, add)
	if r.ctx.Err() != nil {
		return false, false, r.ctx.Err()
	}
	if err != nil {
		if realFolder(r.folder) != nil {
			return false, false, err
		}
		return false, true, nil // one file that the disk cannot read
	}
	return size == v.size && sum == hex.EncodeToString(v.sha256[:]), past, nil
}
