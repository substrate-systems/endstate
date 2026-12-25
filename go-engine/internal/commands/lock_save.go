// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// LockedSaveResult is the data of `lock` and `unlock`.
type LockedSaveResult struct {
	LockedSave string `json:"lockedSave"`
	// ReadableCopy is the ordinary save that anybody can open: the source of lock, the output of
	// unlock.
	ReadableCopy string `json:"readableCopy"`
	Note         string `json:"note"`
}

func (r *LockedSaveResult) String() string {
	return fmt.Sprintf("Locked save:   %s\nReadable copy: %s\n%s", terminal.Line(r.LockedSave), terminal.Line(r.ReadableCopy), r.Note)
}

// RunLock makes a locked copy of the save at from.
func RunLock(from, out string) (interface{}, *envelope.Error) {
	return lockAnswer(runLock(from, out, lockedsave.AskAt(os.Stdin, os.Stderr), manifest.CheckBundle))
}

// RunUnlock makes an ordinary save of the locked one at from.
func RunUnlock(from, out string) (interface{}, *envelope.Error) {
	return lockAnswer(runUnlock(from, out, lockedsave.AskAt(os.Stdin, os.Stderr), manifest.CheckBundle, func(path string) {
		fmt.Fprintf(os.Stderr, "If this run or the computer is cut off now, a readable copy of the save can stay at %s. Delete it then.\n", path)
	}))
}

// lockAnswer gives no data at all beside an error, and not a nil pointer that looks like data.
func lockAnswer(result *LockedSaveResult, envErr *envelope.Error) (interface{}, *envelope.Error) {
	if envErr != nil {
		return nil, envErr
	}
	return result, nil
}

// RefuseLockedSave is the answer for a command that would read the save at path, and nil when it is
// not locked. It comes before the command, so a locked save changes nothing.
func RefuseLockedSave(path string) *envelope.Error {
	if path != "" && manifest.IsLockedSave(path) {
		return saveLockedError(path)
	}
	return nil
}

// saveCheck looks whether an opened content is a save within the limits for received saves.
type saveCheck func(content io.ReaderAt, size int64) error

// errNoSave marks an error of a saveCheck.
var errNoSave = errors.New("the content is not a save of Endstate")

func (check saveCheck) marked(content io.ReaderAt, size int64) error {
	if err := check(content, size); err != nil {
		return fmt.Errorf("%w: %w", errNoSave, err)
	}
	return nil
}

func runLock(from, out string, asker lockedsave.Asker, check saveCheck) (*LockedSaveResult, *envelope.Error) {
	from, out, envErr := lockPaths("lock", from, out)
	if envErr != nil {
		return nil, envErr
	}
	if err := lockedsave.CanLock(from, out); err != nil {
		return nil, lockedSaveError(err, from)
	}
	password, err := asker.New()
	if err != nil {
		return nil, passwordInputError(err)
	}
	if err := lockedsave.Lock(from, out, password, check.marked); err != nil {
		return nil, lockedSaveError(err, from)
	}
	return &LockedSaveResult{
		LockedSave:   out,
		ReadableCopy: from,
		Note:         "Nobody can open the locked save without the password. Endstate cannot reset it or look it up. It protects only this file, and not photos and documents beside it. The readable copy still opens without a password. The other computer needs an Endstate that has the command unlock. Update it first: an older one says that the locked file is damaged.",
	}, nil
}

func runUnlock(from, out string, asker lockedsave.Asker, check saveCheck, tell func(path string)) (*LockedSaveResult, *envelope.Error) {
	from, out, envErr := lockPaths("unlock", from, out)
	if envErr != nil {
		return nil, envErr
	}
	if err := lockedsave.CanUnlock(from, out); err != nil {
		return nil, lockedSaveError(err, from)
	}
	password, err := asker.Existing()
	if err != nil {
		return nil, passwordInputError(err)
	}
	if err := lockedsave.Unlock(from, out, password, check.marked, tell); err != nil {
		return nil, lockedSaveError(err, from)
	}
	return &LockedSaveResult{
		LockedSave:   from,
		ReadableCopy: out,
		Note:         "The readable copy opens without a password. Delete it when you no longer need it.",
	}, nil
}

// lockPaths makes both paths whole, so that the result and the errors name places that can be found.
func lockPaths(command, from, out string) (string, string, *envelope.Error) {
	if from == "" || out == "" {
		return "", "", envelope.NewError(envelope.ErrManifestValidationError, command+" needs --from <file> and --out <new file>")
	}
	wholeFrom, err := filepath.Abs(from)
	if err != nil {
		return "", "", envelope.NewError(envelope.ErrInternalError, err.Error())
	}
	wholeOut, err := filepath.Abs(out)
	if err != nil {
		return "", "", envelope.NewError(envelope.ErrInternalError, err.Error())
	}
	return wholeFrom, wholeOut, nil
}

func passwordInputError(err error) *envelope.Error {
	if errors.Is(err, lockedsave.ErrPasswordText) {
		return lockedSaveError(err, "")
	}
	if errors.Is(err, lockedsave.ErrPasswordShown) {
		return envelope.NewError(envelope.ErrSavePasswordNotHidden, "This terminal would show the password while you type it.").
			WithRemediation("Write winpty before the command, or use PowerShell or Windows Terminal.")
	}
	return envelope.NewError(envelope.ErrInternalError, "cannot read the password: "+err.Error()).
		WithRemediation("Type the password at a terminal, or give it as one line on standard input.")
}

// saveLockedError is the answer of every command that got a locked save and cannot use it.
func saveLockedError(path string) *envelope.Error {
	return envelope.NewError(envelope.ErrSaveLocked, "This save is locked with a password. It is not damaged.").
		WithDetail(map[string]string{"path": path}).
		WithRemediation("Make an ordinary save of it first: endstate unlock --from <file> --out <new file>.endstate")
}

// readableCopyLeft is the detail of SAVE_READABLE_COPY_LEFT.
type readableCopyLeft struct {
	Paths  []string        `json:"paths"`
	Reason *envelope.Error `json:"reason"`
}

// lockedSaveError gives an error of lockedsave its code. from is the file that was read.
func lockedSaveError(err error, from string) *envelope.Error {
	var left *lockedsave.LeftError
	if errors.As(err, &left) {
		return envelope.NewError(envelope.ErrSaveReadableCopyLeft, err.Error()).
			WithDetail(readableCopyLeft{Paths: left.Paths, Reason: lockedSaveError(left.Cause, from)}).
			WithRemediation("Connect the disk again and delete this file.")
	}
	// An error of the disk comes first: it says nothing about the password or the content.
	var disk *fs.PathError
	if errors.As(err, &disk) {
		reads := disk.Path == from
		switch {
		case errors.Is(err, fs.ErrPermission):
			return envelope.NewError(envelope.ErrPermissionDenied, err.Error())
		case reads && errors.Is(err, fs.ErrNotExist):
			return envelope.NewError(envelope.ErrManifestNotFound, "The file does not exist: "+from)
		case reads:
			return envelope.NewError(envelope.ErrInternalError, "The file cannot be read: "+err.Error())
		}
	}
	switch {
	case errors.Is(err, errNoSave):
		return envelope.NewError(envelope.ErrManifestParseError, "The file holds no save that Endstate can use.").
			WithDetail(map[string]string{"path": from, "error": err.Error()}).
			WithRemediation("Choose a file that endstate capture wrote.")
	case errors.Is(err, lockedsave.ErrDamaged):
		return envelope.NewError(envelope.ErrManifestParseError, err.Error()).
			WithRemediation("Copy the file again from where it came.")
	case errors.Is(err, lockedsave.ErrLocked):
		return saveLockedError(from)
	case errors.Is(err, lockedsave.ErrNotLocked):
		return envelope.NewError(envelope.ErrSaveNotLocked, "This file is not locked with a password.").
			WithRemediation("Use an ordinary save as it is.")
	case errors.Is(err, lockedsave.ErrPasswordWrong):
		return envelope.NewError(envelope.ErrSavePasswordWrong, "This password does not open the save.").
			WithRemediation("Check capital letters and the keyboard language. If you are sure, copy the file again: it may be damaged.")
	case errors.Is(err, lockedsave.ErrPasswordTooShort):
		return envelope.NewError(envelope.ErrSavePasswordTooShort, fmt.Sprintf("The password needs at least %d characters.", lockedsave.MinPasswordLength)).
			WithRemediation("Take four words that have nothing to do with each other.")
	case errors.Is(err, lockedsave.ErrPasswordText):
		return envelope.NewError(envelope.ErrSavePasswordNotText, "The password holds characters that nobody can type, or it is too long.").
			WithRemediation("Give the password as one line of UTF-8 text.")
	case errors.Is(err, lockedsave.ErrOutputExists):
		return envelope.NewError(envelope.ErrSaveOutputExists, "A file with the new name exists already. It was not changed.").
			WithRemediation("Choose another name for --out.")
	case errors.Is(err, lockedsave.ErrOutputName):
		return envelope.NewError(envelope.ErrManifestValidationError, "The name of a locked save ends in "+lockedsave.Ending+".")
	case errors.Is(err, lockedsave.ErrPlainName):
		return envelope.NewError(envelope.ErrManifestValidationError, "The name of an ordinary save ends in "+lockedsave.Ending+" or .zip. Endstate would not read it under another one.").
			WithRemediation("Add the ending, for example --out my-computer" + lockedsave.Ending)
	case errors.Is(err, lockedsave.ErrStopped):
		return envelope.NewError(envelope.ErrSaveStopped, "This run was stopped before the new file was complete.").
			WithRemediation("Start it again when you want the file.")
	case errors.Is(err, lockedsave.ErrCostTooHigh):
		return envelope.NewError(envelope.ErrSaveCostTooHigh, "The file asks for more memory than Endstate allows for a password.").
			WithRemediation("Use this file only if you know who made it, and open it with the program that made it.")
	}
	return envelope.NewError(envelope.ErrManifestWriteFailed, "The new file could not be written: "+err.Error())
}
