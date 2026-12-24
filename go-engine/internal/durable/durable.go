// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package durable brings files to the disk so that they survive a loss of power, and gives a
// finished file its name without replacing another one.
package durable

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
)

// State says what is known about a file after PublishNoReplace.
type State uint8

const (
	NotDurable State = iota
	Durable
	Ambiguous
)

// ErrAmbiguous marks a fail-stop result: publication returned an error and the destination
// could not subsequently be proven absent or equal to the intended file.
var ErrAmbiguous = errors.New("journal publication outcome is ambiguous")

// ErrNoVolumeSync says that the system does not let the engine flush a whole volume.
var ErrNoVolumeSync = errors.New("the system does not flush a whole volume")

// ErrNoFolderSync says that the system refuses the flush of a folder on this disk, and has no
// other way to flush it. It writes the names in the folder at a time of its own.
var ErrNoFolderSync = errors.New("the system does not flush a folder on this disk")

// FlushError is an error of a flush itself, and not of the way to it. After it nobody knows what
// the disk has. A second flush proves nothing: a system can give such an error only once.
type FlushError struct{ Err error }

func (e *FlushError) Error() string { return e.Err.Error() }
func (e *FlushError) Unwrap() error { return e.Err }

// FlushFailed says that err holds a FlushError.
func FlushFailed(err error) bool {
	var failed *FlushError
	return errors.As(err, &failed)
}

// Flush runs flush, which brings the file or the folder at path to the disk, and marks its error.
func Flush(path string, flush func() error) error {
	return flushError(checkpoint.Flush(path, flush))
}

// flushError marks the error of a flush. That a system has no such flush, or that this person has no
// right to it, is an answer: nothing was tried, and so nothing can be hidden by another flush.
func flushError(err error) error {
	if err == nil || noSuchCall(err) || errors.Is(err, ErrNoVolumeSync) || errors.Is(err, ErrNoFolderSync) || errors.Is(err, os.ErrPermission) {
		return err
	}
	return &FlushError{err}
}

// FlushFolder is SyncDirectory for a disk whose file system can have no such call. There it
// flushes the whole volume, or gives ErrNoFolderSync.
func FlushFolder(path string) error {
	err := SyncDirectory(path)
	if !noSuchCall(err) {
		return err
	}
	if err = SyncVolume(path); errors.Is(err, ErrNoVolumeSync) || noSuchCall(err) {
		return ErrNoFolderSync
	}
	return err
}

// SyncFolder is FlushFolder for a caller that goes on when the system refuses it.
func SyncFolder(path string) error {
	if err := FlushFolder(path); !errors.Is(err, ErrNoFolderSync) {
		return err
	}
	return nil
}

// SyncName brings the name of a folder to the disk: after a loss of power, a new folder is
// gone, with all that is in it, unless its parent was flushed. Where the system lets nobody open
// the parent for this, a flush of the folder itself brings the change along.
func SyncName(folder string) error {
	if err := FlushName(folder); !errors.Is(err, ErrNoFolderSync) {
		return err
	}
	return nil
}

// FlushName is SyncName, and gives ErrNoFolderSync when the system refuses it.
func FlushName(folder string) error {
	err := FlushFolder(filepath.Dir(folder))
	if os.IsPermission(err) {
		return FlushFolder(folder)
	}
	return err
}

// How long a move waits for another program, such as one that looks for viruses, to let go
// of the file. Windows gives the refusal of a right for a held file too, but mostly for one
// that nobody will ever let go of.
const (
	waitForHeld    = 1500 * time.Millisecond
	waitForRefused = 100 * time.Millisecond
)

// whileHeld repeats move as long as patience gives the error more time than has passed.
func whileHeld(move func() error, patience func(error) time.Duration, sleep func(time.Duration)) error {
	pause, waited := 10*time.Millisecond, time.Duration(0)
	for {
		err := move()
		if err == nil || waited >= patience(err) {
			return err
		}
		sleep(pause)
		waited += pause
		pause = min(2*pause, 200*time.Millisecond)
	}
}

// afterError says what is known after a move that failed: when the unfinished file still has
// its name, nothing was moved. When it has not, the file has its new name, and what failed is to
// bring that to the disk: Windows does both in one call.
func afterError(unfinishedIsThere bool, err error) (State, error) {
	if unfinishedIsThere {
		return NotDurable, err
	}
	return Ambiguous, errors.Join(ErrAmbiguous, &FlushError{err})
}
