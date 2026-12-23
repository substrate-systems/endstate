// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// EntryRecorder keeps on the disk what a restore needs to undo each of its writes, so that a
// restore that stops at any point can be undone.
type EntryRecorder interface {
	// ID identifies the run. It is part of the name of each temporary file beside a target.
	ID() string
	// Begin returns after the record of entry is on the disk. number identifies the record in
	// this run. The caller calls finished after the write succeeded.
	Begin(entry JournalEntry) (number int, finished func(), err error)
}

// recordWrite publishes the record of an entry right before its target is written. result holds
// the copy of the target. When it returns false, result says why, and nothing may be written.
func recordWrite(entry RestoreAction, result *RestoreResult, opts RestoreOptions) (finished func(), ok bool) {
	finished = func() {}
	result.recorded = true
	if opts.Recorder == nil {
		return finished, true
	}
	undone := *result
	undone.Status = "restored"
	undone.Warnings = nil
	if entry.Type != "" && entry.Type != "copy" {
		undone.RestoreType = entry.Type
	}
	projectValidationRestoreResult(&undone, entry, opts)
	if undone.Status != "restored" {
		result.Status, result.Error = "failed", undone.Error
		return nil, false
	}
	number, finished, err := opts.Recorder.Begin(NewJournalEntry(undone))
	if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("cannot record how to undo this entry: %v", err)
		return nil, false
	}
	result.Record = number
	return finished, true
}

// beginFileWrite copies the target and records the entry. After it returns true, the caller can
// write the target, and calls finished when that succeeded.
func beginFileWrite(entry RestoreAction, target string, result *RestoreResult, opts RestoreOptions) (finished func(), ok bool) {
	fail := func(err error) (func(), bool) {
		result.Status = "failed"
		result.Error = fmt.Sprintf("backup failed: %v", err)
		return nil, false
	}
	boundary := legacyValidationBoundary{context: opts.ValidationContext, backupDir: opts.BackupDir}
	_, err := boundary.stat("target-backup-stat", target)
	if err != nil && !os.IsNotExist(err) {
		return fail(err)
	}
	result.TargetExistedBefore = err == nil
	if result.TargetExistedBefore {
		path, err := CreateBackupWithValidation(target, restoreBackupDirectory(opts), opts.ValidationContext)
		if err != nil {
			return fail(err)
		}
		result.BackupPath, result.BackupCreated = path, true
	}
	return recordWrite(entry, result, opts)
}

// mkdirAllDurable creates the missing folders of path and syncs each folder that got a new
// entry, so that a file in path can be found after a power loss.
func (boundary legacyValidationBoundary) mkdirAllDurable(operation, path string, mode os.FileMode) error {
	if boundary.context != nil {
		// The root is held without the /var alias of macOS, and a path can still have it.
		canonical, err := safepath.CanonicalizePlatformRootAlias(path)
		if err != nil {
			return err
		}
		path = canonical
	}
	var parents []string
	for missing := path; ; missing = filepath.Dir(missing) {
		if boundary.context != nil && missing == boundary.context.Root() {
			break // it exists, and a validation run may not inspect it
		}
		if _, err := boundary.lstat(operation+"-lstat", missing); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return err
		}
		parent := filepath.Dir(missing)
		if parent == missing {
			break
		}
		parents = append(parents, parent)
	}
	if err := boundary.mkdirAll(operation, path, mode); err != nil {
		return err
	}
	for _, parent := range parents {
		if err := syncDurableLegacyDirectory(parent); err != nil {
			return err
		}
	}
	return nil
}

// syncCopy syncs the folders of a new copy and the ones above it up to root. The write of each
// file synced its content.
func syncCopy(path, root string) error {
	err := filepath.WalkDir(path, func(member string, entry os.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		return syncDurableLegacyDirectory(member)
	})
	if err != nil {
		return err
	}
	for folder := filepath.Dir(path); ; folder = filepath.Dir(folder) {
		if err := syncDurableLegacyDirectory(folder); err != nil {
			return err
		}
		if folder == filepath.Clean(root) || folder == filepath.Dir(folder) {
			return nil
		}
	}
}

// syncWrittenCopy is syncCopy for a file that another program or a plain write made.
func syncWrittenCopy(path, root string) error {
	if err := syncDurableLegacyFile(path); err != nil {
		return err
	}
	return syncCopy(path, root)
}

// reachedWritten tells a test that path was removed or changed.
func reachedWritten(path string) { checkpoint.Reached("written", path) }

// leftUntouched compares the target of a file entry that failed, or that skipped a locked file, with
// its copy. A target that cannot be compared counts as changed, because then its undo is the safe
// side: a revert copies what it replaces.
func leftUntouched(entry RestoreAction, result RestoreResult, opts RestoreOptions) bool {
	if result.Record == 0 || result.Status != "failed" && len(result.Warnings) == 0 ||
		entry.Type == "registry-set" || entry.Type == "registry-import" {
		return false
	}
	boundary := legacyValidationBoundary{context: opts.ValidationContext, backupDir: restoreBackupDirectory(opts)}
	earlier, _, err := durableLegacyDesiredState(NewJournalEntry(result), boundary)
	if err != nil {
		return false
	}
	now, err := scanDurableLegacyFilesystemState(result.Target, boundary)
	return err == nil && now == earlier
}
