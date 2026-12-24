// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package durable

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"golang.org/x/sys/windows"
)

// PublishNoReplace needs no sync of the folder after the move. With MOVEFILE_WRITE_THROUGH,
// MoveFileEx returns after the move is on the disk.
func PublishNoReplace(temporary, destination string) (State, error) {
	return moveThrough(temporary, destination, 0)
}

// Replace gives a finished file the name of an older one.
func Replace(temporary, destination string) error {
	_, err := moveThrough(temporary, destination, windows.MOVEFILE_REPLACE_EXISTING)
	return err
}

func moveThrough(temporary, destination string, flags uint32) (State, error) {
	from, err := nameOf(temporary)
	if err != nil {
		return NotDurable, err
	}
	to, err := nameOf(destination)
	if err != nil {
		return NotDurable, err
	}
	move := func() error { return windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH|flags) }
	if err := whileHeld(move, patience, time.Sleep); err != nil {
		_, gone := windows.GetFileAttributes(from)
		return afterError(gone == nil, err)
	}
	// These flush nothing. They tell a test that plays a disk what the move brought there. So a
	// disk that refuses the flush of a folder does not matter here.
	for _, folder := range []string{filepath.Dir(destination), filepath.Dir(temporary)} {
		if err := checkpoint.Flush(folder, func() error { return nil }); err != nil && !noSuchCall(err) {
			return Ambiguous, errors.Join(ErrAmbiguous, err)
		}
	}
	checkpoint.Reached("placed", destination)
	return Durable, nil
}

func patience(err error) time.Duration {
	switch {
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return waitForHeld
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return waitForRefused
	}
	return 0
}

// RenameNoReplace gives a finished file its name on a disk that has no hard links. It fails
// when the name exists.
func RenameNoReplace(temporary, destination string) error {
	_, err := PublishNoReplace(temporary, destination)
	return err
}

// nameOf gives path for a call of Windows, which takes a long path only in its literal form.
func nameOf(path string) (*uint16, error) {
	if len(path) >= 240 && filepath.IsAbs(path) {
		path = safepath.LiteralPath(filepath.Clean(path))
	}
	return windows.UTF16PtrFromString(path)
}
