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
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// UndoOptions select the restore to take back; without RunID it is the newest one.
type UndoOptions struct {
	RunID    string
	DryRun   bool
	Progress func(Progress)
}

// KeptFile is a file that stays where it is.
type KeptFile struct {
	Path string `json:"path"`
	// Reason is changed, missing, place_missing, cloud_only, in_use, not_readable or
	// other_problem.
	Reason string `json:"reason"`
}

// UndoResult is the answer of files undo.
type UndoResult struct {
	State   string `json:"state"`
	Stopped string `json:"stopped,omitempty"`
	RunID   string `json:"runId"`
	Date    string `json:"date"` // of the restore
	Brought Count  `json:"brought"`
	Taken   Count  `json:"taken"`
	// Folders hold what was taken back, one for each volume. Nothing in them is deleted.
	Folders []string `json:"folders"`
	// Kept are files that stay, because the person changed, moved or deleted them.
	Kept      int64      `json:"kept"`
	KeptFiles []KeptFile `json:"keptFiles"`
	// KeptMore says that KeptFiles does not hold all of them.
	KeptMore bool     `json:"keptMore"`
	Warnings []string `json:"warnings"`
	// ComputerStart changes only when this computer starts, and is "" when the system does not say it.
	// A sleep, and on Windows "Shut down" with fast startup, leave it as it is.
	ComputerStart string `json:"computerStart"`
	// TerminalHint gives a person at a terminal the command that goes on with this run. It is empty
	// when nothing is left to do. An app does not show it.
	TerminalHint string `json:"terminalHint,omitempty"`
	dry          bool
}

// Again says how to go on with this undo, as the end of a sentence. Without the ID, the next undo can
// take an older restore. It ends with the command, without a full stop, so that a person can copy it.
func (r *UndoResult) Again() string {
	run := "run: endstate files undo --run-id " + r.RunID
	if r.dry {
		run += " --dry-run"
	}
	return again(r.Warnings, "keep the disk with the copy, restart this computer, then ", run, "")
}

func (r *UndoResult) hint() { r.TerminalHint = "To go on, " + r.Again() }

const maxKeptNames = 1000

const (
	keptChanged = "changed"
	keptMissing = "missing"
)

type undoer struct {
	c       *Computer
	ctx     context.Context
	journal *journal
	lines   *lineFile
	result  *UndoResult
	folders map[string]string // by volume
	flushed map[string]bool   // folders with a name that this run brought to the disk
	dry     bool
	sync    flushes
}

// Undo moves each unchanged file that a restore brought into one folder. It deletes no file.
func (c *Computer) Undo(ctx context.Context, options UndoOptions) (*UndoResult, error) {
	if options.Progress == nil {
		options.Progress = func(Progress) {}
	}
	run := options.RunID
	if run == "" {
		heads, err := c.journals()
		if err != nil {
			return nil, err
		}
		// The newest one that was not taken back. One that was tried, and of which nothing can be
		// taken now, lets an older one go first.
		waits := ""
		for i := len(heads) - 1; i >= 0 && run == ""; i-- {
			j, err := readJournal(ctx, c.journalFile(heads[i].Run))
			if err != nil {
				return nil, err
			}
			switch {
			case j.undone || len(j.files) == 0:
			case !j.tried || c.canTake(j):
				run = heads[i].Run
			case waits == "":
				waits = heads[i].Run
			}
		}
		if run == "" {
			run = waits
		}
	}
	if !validRunID(run) {
		return nil, ErrNoRestore
	}
	j, err := readJournal(ctx, c.journalFile(run))
	if os.IsNotExist(err) {
		return nil, ErrNoRestore
	}
	if err != nil {
		return nil, err
	}
	if j.undone {
		return nil, ErrWasUndone
	}
	u := &undoer{c: c, ctx: ctx, journal: j, folders: map[string]string{}, flushed: map[string]bool{}, dry: options.DryRun,
		result: &UndoResult{dry: options.DryRun, ComputerStart: c.startedAs(), State: StatePlanned, RunID: run, Date: j.head.Date, Folders: []string{}, KeptFiles: []KeptFile{}, Warnings: []string{}}}
	var files []*brought
	for _, b := range j.files {
		if b.placed {
			files = append(files, b)
			u.result.Brought.add(b.size)
		}
	}
	slices.SortFunc(files, func(a, b *brought) int { return a.order - b.order })
	if !options.DryRun {
		if u.lines, err = continueLines(j.file); err != nil {
			return u.stop(recordProblem(err))
		}
		defer func() { _ = u.lines.file.Close() }()
	}
	for _, folder := range j.undo {
		if realFolder(folder) != nil {
			continue // it was never made, or the person deleted it
		}
		if volume, err := volumeOf(folder); err == nil {
			u.folders[volume] = folder
			u.result.Folders = append(u.result.Folders, folder)
		}
	}
	done := Progress{Stage: "undo", Total: u.result.Brought}
	again := false // a later run can take more
	for _, b := range files {
		if ctx.Err() != nil {
			return u.stop(ctx.Err())
		}
		reason, err := u.one(b)
		if err != nil {
			if ctx.Err() != nil {
				u.sync.failed(err)
				err = ctx.Err()
			}
			return u.stop(err)
		}
		again = again || reason != "" && reason != keptChanged && reason != keptMissing
		if reason == "" {
			u.result.Taken.add(b.size)
		} else {
			if u.result.Kept++; len(u.result.KeptFiles) < maxKeptNames {
				u.result.KeptFiles = append(u.result.KeptFiles, KeptFile{Path: validText(b.path), Reason: reason})
			} else {
				u.result.KeptMore = true
			}
		}
		done.Done.add(b.size)
		options.Progress(done)
	}
	if options.DryRun {
		return u.result, nil
	}
	u.emptyFolders()
	for _, folder := range u.folders {
		if err := u.sync.all(folder); noRoom(err) {
			return u.stop(recordProblem(err))
		} else if err != nil {
			u.sync.refused = true
		}
	}
	if !again && !u.sync.refused {
		// Nothing is left that another attempt could take, and the disk has it all.
		if err := u.lines.addNow(step{Type: "undone"}); err != nil {
			return u.stop(recordProblem(err))
		}
		checkpoint.Reached("undone", u.lines.path)
	} else if err := u.lines.addNow(step{Type: "tried"}); err != nil {
		return u.stop(recordProblem(err))
	}
	u.result.State = StateComplete
	u.result.Warnings = u.sync.warn(u.result.Warnings)
	if again || u.sync.refused {
		u.result.hint()
	}
	if u.result.Kept > 0 || u.sync.refused {
		u.result.State = StateIncomplete
	}
	return u.result, nil
}

// canTake says that a file of the restore is here with its size, and no cloud service holds it
// back.
func (c *Computer) canTake(j *journal) bool {
	for _, b := range j.files {
		if b.placed && !b.taken {
			if info, err := os.Lstat(b.path); err == nil && info.Size() == b.size && !c.isCloudOnly(b.path, info) || err != nil && !gone(err) {
				return true
			}
		}
	}
	return false
}

// stop ends the run and says how far it came.
func (u *undoer) stop(err error) (*UndoResult, error) {
	if StopReason(err) == StopCancelled {
		err = &stopError{StopCancelled, err}
	}
	u.sync.failed(err)
	u.result.State, u.result.Stopped = StateStopped, StopReason(err)
	u.result.Warnings = u.sync.warn(u.result.Warnings)
	u.result.hint()
	return u.result, err
}

// one takes back one file, or says why it stays.
func (u *undoer) one(b *brought) (string, error) {
	if b.taken {
		return "", nil // by an earlier attempt; what has this name now is the person's
	}
	info, err := os.Lstat(b.path)
	if gone(err) {
		// A run that stopped after the move did not come to write it down.
		if target := u.wasTaken(b); target != "" {
			if u.dry {
				return "", nil
			}
			return u.taken(b, errors.Join(u.sync.renamed(target), u.sync.left(b.path)))
		}
		if placeAway(b.root) {
			return ReasonPlaceMissing, nil // its drive can be off
		}
		return keptMissing, nil
	}
	switch {
	case err != nil:
		return ReasonNotReadable, nil
	case u.c.isCloudOnly(b.path, info):
		return ReasonCloudOnly, nil
	case safepath.CheckPersonFile(b.path, info) != nil || info.Size() != b.size:
		return keptChanged, nil
	}
	now, err := safepath.CopyPersonFile(u.ctx, b.path, io.Discard, nil)
	switch {
	case u.ctx.Err() != nil:
		return "", u.ctx.Err()
	case errors.Is(err, safepath.ErrSourceChanged):
		return keptChanged, nil
	case err != nil:
		return ReasonNotReadable, nil
	case hex.EncodeToString(now.SHA256[:]) != b.sha256:
		return keptChanged, nil
	}
	if u.dry {
		return "", nil
	}
	target, err := u.target(b, true)
	if StopReason(err) != "" {
		return "", err
	}
	if noRoom(err) {
		return "", recordProblem(err)
	}
	if err != nil {
		return ReasonOtherProblem, nil
	}
	// Windows reads which file it is only when somebody asks, and by the name. After the move
	// another file could have that name.
	_ = os.SameFile(info, info)
	checkpoint.Reached("undo-compared", b.path)
	free := target
	for n := 2; exists(free) && n < maxTries; n++ {
		// A stop can leave a file with both names.
		free = filepath.Join(filepath.Dir(target), withSuffix(filepath.Base(target), fmt.Sprintf(" (%d)", n)))
	}
	target = free
	if err := u.c.move(b.path, target); err != nil {
		if exists(target) && !exists(b.path) {
			return u.taken(b, err)
		}
		u.sync.failed(err)
		if usedByAnother(err) {
			return ReasonInUse, nil
		}
		return ReasonOtherProblem, nil
	}
	moved, err := os.Lstat(target)
	if err == nil && (!os.SameFile(info, moved) || moved.Size() != now.Size || !moved.ModTime().Equal(now.Modified)) {
		// Either the person saved the file while it was compared, or this is a file system, such as
		// FAT32 and exFAT under Windows, where a file that moves becomes another one for the
		// system. The content tells them apart.
		reason := ""
		read, err := safepath.CopyPersonFile(u.ctx, target, io.Discard, nil)
		switch {
		case err == nil && read.SHA256 == now.SHA256:
		case err == nil || errors.Is(err, safepath.ErrSourceChanged):
			reason = keptChanged
		default:
			reason = ReasonNotReadable
		}
		if reason != "" {
			if err := u.c.move(target, b.path); err == nil || exists(b.path) && !exists(target) {
				u.sync.refused = u.sync.refused || err != nil // it is back, and nobody knows whether the disk knows it
				return reason, u.ctx.Err()
			}
		}
	}
	checkpoint.Reached("taken", target)
	return u.taken(b, nil)
}

// taken ends the work for a file that was moved. err is what the flush of its new name gave. After
// one, the journal does not name the file: a loss of power can bring it back to its old place, and
// then the next attempt takes it again.
func (u *undoer) taken(b *brought, err error) (string, error) {
	if noRoom(err) {
		return "", recordProblem(err)
	}
	if err != nil {
		u.sync.refused = true
		return "", nil
	}
	return "", u.wroteDown(b)
}

// wroteDown notes in the journal that a file was taken back, for another attempt.
func (u *undoer) wroteDown(b *brought) error {
	line := step{Type: "taken"}
	line.setPath(b.path)
	if err := u.lines.add(line); err != nil {
		return recordProblem(err)
	}
	return nil
}

// wasTaken gives the place of a file that an earlier attempt moved, or nothing.
func (u *undoer) wasTaken(b *brought) string {
	target, err := u.target(b, false)
	if err != nil {
		return ""
	}
	if info, err := os.Lstat(target); err != nil || !info.Mode().IsRegular() || info.Size() != b.size {
		return ""
	}
	return target
}

// target gives the place of a file in the folder for what is taken back, with the folders
// that it was in.
func (u *undoer) target(b *brought, create bool) (string, error) {
	relative, err := filepath.Rel(b.root, b.path)
	if err != nil || !filepath.IsLocal(relative) {
		return "", errUnsafeEntry
	}
	root := b.root
	volume, err := volumeOf(root)
	for !create && gone(err) && filepath.Dir(root) != root {
		// The attempt that took the file away can have removed its folders too.
		root = filepath.Dir(root)
		volume, err = volumeOf(root)
	}
	if err != nil {
		return "", err
	}
	folder := u.folders[volume]
	if folder == "" {
		if !create {
			return "", os.ErrNotExist
		}
		if folder, err = u.newFolder(volume, b.root); err != nil {
			return "", err
		}
	}
	target := filepath.Join(folder, filepath.FromSlash(u.nameOf(b)), relative)
	if create {
		if err := u.folder(filepath.Dir(target), folder); err != nil {
			return "", err
		}
	}
	return target, nil
}

// folder makes a folder below top with its parents, and brings their names to the disk: a file
// that moves there must not get lost with a folder.
func (u *undoer) folder(path, top string) error {
	if u.flushed[path] {
		return nil
	}
	flush := u.sync.newFolder // the top one always: an earlier attempt can have stopped below it
	if path != top {
		if err := u.folder(filepath.Dir(path), top); err != nil {
			return err
		}
		made, err := makeFolder(path)
		if err != nil {
			return err
		}
		if !made {
			flush = u.sync.name
		}
	}
	if err := flush(path); err != nil {
		return err
	}
	u.flushed[path] = true
	return nil
}

// nameOf gives the name of a place as this system can hold it.
func (u *undoer) nameOf(b *brought) string {
	names := strings.Split(b.place, "/")
	for i, name := range names {
		names[i] = nameOn(u.c.System, name)
	}
	return strings.Join(names, "/")
}

// newFolder makes the folder for what is taken back: in the home folder, or, for another
// volume, in the folder of the place there.
func (u *undoer) newFolder(volume, root string) (string, error) {
	parent := resolvedPath(u.c.Home)
	if own, err := volumeOf(parent); err != nil || own != volume {
		parent = root
	}
	name := "Endstate taken back " + u.c.time().Format("2006-01-02")
	for n := 1; n < 1000; n++ {
		path := filepath.Join(parent, name)
		if n > 1 {
			path = fmt.Sprintf("%s (%d)", path, n)
		}
		if exists(path) {
			continue
		}
		line := step{Type: "undo"}
		line.setPath(path)
		if err := u.lines.addNow(line); err != nil {
			return "", recordProblem(err)
		}
		if err := os.Mkdir(path, 0o755); err != nil {
			return "", err
		}
		u.folders[volume] = path // folder brings its name to the disk before a file moves there
		u.result.Folders = append(u.result.Folders, path)
		return path, nil
	}
	return "", errNoFreeName
}

// emptyFolders removes the folders that the restore made and that hold nothing now.
func (u *undoer) emptyFolders() {
	folders := slices.Clone(u.journal.folders)
	slices.SortFunc(folders, func(a, b string) int { return len(b) - len(a) })
	for _, folder := range slices.Compact(folders) {
		if realFolder(folder) == nil {
			_ = os.Remove(folder) // it fails for a folder that holds something
		}
	}
}
