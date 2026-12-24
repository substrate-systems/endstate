// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package durable

import (
	"errors"
	"os"
	"path/filepath"
)

func PublishNoReplace(temporary, destination string) (State, error) {
	return publishNoReplaceUnix(temporary, destination, unixPublicationOps{
		link: os.Link, remove: os.Remove, syncDirectory: SyncDirectory,
	})
}

// Replace gives a finished file the name of an older one. The caller brings the name to the disk.
func Replace(temporary, destination string) error { return os.Rename(temporary, destination) }

type unixPublicationOps struct {
	link          func(string, string) error
	remove        func(string) error
	syncDirectory func(string) error
}

func publishNoReplaceUnix(temporary, destination string, ops unixPublicationOps) (State, error) {
	if err := ops.link(temporary, destination); err != nil {
		return NotDurable, err
	}
	directory := filepath.Dir(destination)
	if err := ops.syncDirectory(directory); err != nil {
		removeErr := ops.remove(destination)
		if os.IsNotExist(removeErr) {
			removeErr = nil
		}
		removeSyncErr := ops.syncDirectory(directory)
		if removeErr == nil && removeSyncErr == nil {
			return NotDurable, err
		}
		return Ambiguous, errors.Join(ErrAmbiguous, err, removeErr, removeSyncErr)
	}

	// The destination is authoritative once its directory entry is durable.
	// Temporary-link cleanup is best effort and cannot turn terminal success
	// into a rollback instruction.
	if err := ops.remove(temporary); err == nil {
		_ = ops.syncDirectory(directory)
	}
	return Durable, nil
}
