// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/personalfiles"
	"github.com/Artexis10/endstate/go-engine/internal/state"
)

// FilesFlags are the options of the files commands.
type FilesFlags struct {
	Subcommand string
	Path       string   // places: a folder that can hold copies
	Quick      bool     // places: without the count of the unfinished files
	Disk       string   // copy: where the disk is mounted
	DiskID     string   // copy and restore: the ID that the disk must have
	Only       []string // places to take; nil takes the usual ones
	Added      []string // folders that the person added
	Setup      string   // copy: a setup file that goes along
	// SetupRecord is a setup file that gets the record of the copy and does not go along.
	SetupRecord string
	From        string // restore: the folder of a copy
	To          string // restore: same-folders or own-folder
	RunID       string // undo
	DryRun      bool
	Events      string
	EnvelopeID  string
}

// filesOptions are the options of each subcommand; true stands for one that takes a value.
var filesOptions = map[string]map[string]bool{
	"places":  {"--path": true, "--quick": false},
	"scan":    {"--only": true, "--add": true},
	"copy":    {"--disk": true, "--disk-id": true, "--only": true, "--add": true, "--setup": true, "--setup-record": true, "--dry-run": false},
	"restore": {"--from": true, "--disk-id": true, "--to": true, "--only": true, "--dry-run": false},
	"undo":    {"--run-id": true, "--dry-run": false},
}

// ParseFilesFlags reads what follows files. It refuses each option that the subcommand does
// not have, so that a misspelt --dry-run never becomes a live run.
func ParseFilesFlags(args []string) (FilesFlags, *envelope.Error) {
	refuse := func(format string, values ...any) *envelope.Error {
		return envelope.NewError(envelope.ErrManifestValidationError, fmt.Sprintf(format, values...)+" Nothing was changed.").
			WithRemediation("Run endstate files --help to see the options.")
	}
	var f FilesFlags
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			f.Subcommand = arg
		}
		break
	}
	options, known := filesOptions[f.Subcommand]
	if !known {
		return f, refuse("Use files with places, scan, copy, restore or undo.")
	}
	given := map[string]bool{}
	for i := 1; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		takesValue, known := options[name]
		if !known {
			return f, refuse("endstate files %s has no option %q.", f.Subcommand, name)
		}
		if given[name] && name != "--add" && name != "--dry-run" {
			return f, refuse("%s stands there twice.", name)
		}
		given[name] = true
		if !takesValue {
			if joined {
				return f, refuse("%s takes no value.", name)
			}
			f.DryRun = f.DryRun || name == "--dry-run"
			f.Quick = f.Quick || name == "--quick"
			continue
		}
		if !joined {
			if i++; i == len(args) || strings.HasPrefix(args[i], "--") {
				return f, refuse("%s needs a value.", name)
			}
			value = args[i]
		}
		if strings.TrimSpace(value) == "" {
			return f, refuse("%s needs a value.", name)
		}
		switch name {
		case "--path":
			f.Path = value
		case "--disk":
			f.Disk = value
		case "--disk-id":
			f.DiskID = value
		case "--add":
			f.Added = append(f.Added, value)
		case "--setup":
			f.Setup = value
		case "--setup-record":
			f.SetupRecord = value
		case "--from":
			f.From = value
		case "--to":
			f.To = value
		case "--run-id":
			f.RunID = value
		case "--only":
			for _, id := range strings.Split(value, ",") {
				id = strings.TrimSpace(id)
				if !slices.Contains(personalfiles.PlaceIDs(), id) {
					return f, refuse("--only has no place %q. The places are %s.", id, strings.Join(personalfiles.PlaceIDs(), ", "))
				}
				f.Only = append(f.Only, id)
			}
		}
	}
	switch {
	case f.Subcommand == "copy" && f.Disk == "":
		return f, refuse("files copy needs --disk with a disk that files places lists.")
	case f.Setup != "" && f.SetupRecord != "":
		return f, refuse("files copy takes --setup or --setup-record, and not both.")
	case f.Subcommand == "restore" && f.From == "":
		return f, refuse("files restore needs --from with the folder of a copy.")
	case f.To != "" && f.To != personalfiles.TargetSameFolders && f.To != personalfiles.TargetOwnFolder:
		return f, refuse("--to takes %s or %s.", personalfiles.TargetSameFolders, personalfiles.TargetOwnFolder)
	}
	for _, path := range append([]*string{&f.Path, &f.Disk, &f.Setup, &f.SetupRecord, &f.From}, pointers(f.Added)...) {
		if *path == "" {
			continue
		}
		if filepath.VolumeName(*path) == *path && len(*path) == 2 {
			*path += string(filepath.Separator) // E: means the whole disk, not a folder on it
		}
		absolute, err := filepath.Abs(*path)
		if err != nil {
			return f, refuse("%q is no path.", *path)
		}
		*path = absolute
	}
	return f, nil
}

func pointers(values []string) []*string {
	out := make([]*string, len(values))
	for i := range values {
		out[i] = &values[i]
	}
	return out
}

// thisComputerFn describes the real computer. A test puts its own folders here.
var thisComputerFn = personalfiles.ThisComputer

// RunFiles takes the files of a person along on a disk, or brings them in.
func RunFiles(f FilesFlags) (interface{}, *envelope.Error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runFiles(ctx, f)
}

func runFiles(ctx context.Context, f FilesFlags) (interface{}, *envelope.Error) {
	setup := f.Setup
	if f.SetupRecord != "" {
		setup = f.SetupRecord
	}
	if setup != "" && manifest.IsLockedSave(setup) {
		return nil, lockedSetupError(setup)
	}
	folder := state.StateDir()
	computer, err := thisComputerFn(folder)
	if err != nil {
		return nil, envelope.NewError(envelope.ErrInternalError, "The engine cannot find the home folder: "+err.Error())
	}
	writes := f.Subcommand == "copy" || f.Subcommand == "restore" || f.Subcommand == "undo"
	if writes && !f.DryRun {
		// Two runs at a time would each take the unfinished files of the other for leftovers.
		unlock, failed := lockStateDir(folder)
		if failed != nil {
			return nil, failed
		}
		defer unlock()
	}
	progress := filesProgress(events.NewEmitter(f.EnvelopeID, f.Events == "jsonl"), f.Subcommand)
	switch f.Subcommand {
	case "places":
		return filesAnswer(computer.FindPlaces(ctx, personalfiles.PlacesOptions{Folder: f.Path, Quick: f.Quick}))
	case "scan":
		return filesAnswer(computer.Scan(ctx, personalfiles.ScanOptions{Places: f.Only, Added: f.Added, Progress: progress}))
	case "copy":
		return filesAnswer(computer.Copy(ctx, personalfiles.CopyOptions{Disk: f.Disk, DiskID: f.DiskID, Places: f.Only, Added: f.Added, Setup: setup, RecordOnly: f.SetupRecord != "", DryRun: f.DryRun, Progress: progress}))
	case "restore":
		return filesAnswer(computer.Restore(ctx, personalfiles.RestoreOptions{From: f.From, DiskID: f.DiskID, Target: f.To, Places: f.Only, DryRun: f.DryRun, Progress: progress}))
	case "undo":
		return filesAnswer(computer.Undo(ctx, personalfiles.UndoOptions{RunID: f.RunID, DryRun: f.DryRun, Progress: progress}))
	}
	return nil, envelope.NewError(envelope.ErrManifestValidationError, "Use files with places, scan, copy, restore or undo.")
}

// lockedSetupError is the answer for a setup that cannot take the record of a copy any more.
func lockedSetupError(path string) *envelope.Error {
	return envelope.NewError(envelope.ErrSaveLocked, "This save is locked, so Endstate cannot write into it which disk has the files. No file was copied.").
		WithDetail(map[string]string{"path": path}).
		WithRemediation("Use the save without a password: give it with --setup-record, and lock it after the run. To copy only the files, leave the option out.")
}

const filesProgressEvery = 250 * time.Millisecond

// filesProgress makes events out of the progress of a run: the first and the last of each
// phase, and at most four in a second between them.
func filesProgress(emitter *events.Emitter, subcommand string) func(personalfiles.Progress) {
	first := map[string]string{"scan": "files-scan", "copy": "files-scan", "restore": "files-restore", "undo": "files-undo"}[subcommand]
	if first != "" {
		emitter.EmitPhase(first)
	}
	var last time.Time
	stage := ""
	return func(p personalfiles.Progress) {
		counted := p.Total != personalfiles.Count{}
		ended := counted && p.Done.Files >= p.Total.Files
		if p.Stage == stage && !ended && time.Since(last) < filesProgressEvery {
			return
		}
		name := "files-" + p.Stage
		emitter.EmitPhase(name)
		stage, last = p.Stage, time.Now()
		emitter.EmitFilesProgress(name, p.Done.Files, p.Done.Bytes, p.Total.Files, p.Total.Bytes, counted)
	}
}

// filesAnswer makes the answer of a command. A run that stopped has a result too: it says how
// far it came.
func filesAnswer[T any](result *T, err error) (interface{}, *envelope.Error) {
	var data interface{}
	if result != nil {
		data = result
	}
	if err == nil {
		return data, nil
	}
	answer := func(code envelope.ErrorCode, message, remedy string) (interface{}, *envelope.Error) {
		return data, envelope.NewError(code, message).WithRemediation(remedy)
	}
	again := "run the same command again."
	if run, ok := data.(interface{ Again() string }); ok {
		again = run.Again()
	}
	reason := personalfiles.StopReason(err)
	if errors.Is(err, personalfiles.ErrHomeFull) {
		message := "The disk of this computer is full. Endstate could not write its record of the run. No finished file is lost."
		if _, ok := data.(*personalfiles.RestoreResult); ok {
			message = "The disk of this computer became full during the run. No finished file is lost."
		}
		return answer(envelope.ErrNotEnoughSpace, message, "Free some space on this computer, and "+again)
	}
	switch reason {
	case personalfiles.StopCancelled:
		return answer(envelope.ErrCancelled, "The run was stopped.", "To go on, "+again)
	case personalfiles.StopNoRoom:
		return answer(envelope.ErrNotEnoughSpace, fmt.Sprintf("There is too little free space: %d bytes are missing. No file was copied.", missingBytes(data)),
			"Free some space, or choose fewer folders.")
	case personalfiles.StopDiskFull:
		return answer(envelope.ErrNotEnoughSpace, "The disk became full during the run. No finished file is lost.", "Free some space, and "+again)
	case personalfiles.StopComputer:
		return answer(envelope.ErrInternalError, "This computer does not take what the run writes: "+withoutPath(err)+".", "Look whether your home folder can be written, and "+again)
	case "":
	default:
		remedy := "Connect the disk again, and " + again
		if copied, ok := data.(*personalfiles.CopyResult); ok && copied.TerminalHint != "" {
			remedy = copied.TerminalHint // it already says to connect the disk
		}
		return answer(envelope.ErrDiskUnavailable, "The disk cannot be used any more: "+withoutPath(err)+".", remedy)
	}
	switch {
	case errors.Is(err, personalfiles.ErrOtherDisk):
		return answer(envelope.ErrDiskChanged, "This is not the disk that was chosen. Nothing was written.",
			"Connect the disk that you chose, or run endstate files places and choose again.")
	case errors.Is(err, personalfiles.ErrLeftInUse):
		return answer(envelope.ErrDiskUnavailable, "The copy did not start: "+err.Error()+".",
			"Start Windows with this disk, turn off Fast Startup in its power options, and choose Restart. Endstate does not repair a disk.")
	case errors.Is(err, personalfiles.ErrNoDisk), errors.Is(err, personalfiles.ErrDisk):
		return answer(envelope.ErrDiskUnavailable, "The copy did not start: "+err.Error()+".", "Run endstate files places to see the disks.")
	case errors.Is(err, personalfiles.ErrNoCopy), errors.Is(err, personalfiles.ErrTooLarge), errors.Is(err, os.ErrNotExist):
		return answer(envelope.ErrCopyNotFound, "No copy can be read there: "+err.Error()+".", "Run endstate files places to see the copies.")
	case errors.Is(err, personalfiles.ErrNoRestore), errors.Is(err, personalfiles.ErrWasUndone):
		return answer(envelope.ErrNotFound, "Nothing was taken back: "+err.Error()+".", "")
	case errors.Is(err, personalfiles.ErrSetupPlace):
		return answer(envelope.ErrManifestValidationError, "The save lies on the disk or in a folder that the run copies, so anybody with the disk could open it. Nothing was written.",
			"Move the save to another folder of this computer, and run the same command with its new place.")
	case errors.Is(err, personalfiles.ErrBadFolder), errors.Is(err, personalfiles.ErrUnknownPlace), errors.Is(err, personalfiles.ErrTarget):
		return answer(envelope.ErrManifestValidationError, err.Error()+".", "Run endstate files --help to see the options.")
	}
	return answer(envelope.ErrInternalError, "The run ended early: "+withoutPath(err)+".", "")
}

// withoutPath gives the reason in an error of a file, without the name of the file: a person
// sends such a message to others.
func withoutPath(err error) string {
	var path *os.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &path):
		return path.Err.Error()
	case errors.As(err, &link):
		return link.Err.Error()
	}
	return err.Error()
}

func missingBytes(data interface{}) (missing int64) {
	switch result := data.(type) {
	case *personalfiles.CopyResult:
		missing = result.Space.MissingBytes
	case *personalfiles.RestoreResult:
		for _, space := range result.Space {
			missing += space.MissingBytes
		}
	}
	return missing
}
