// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"fmt"

	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// PlanRevertWithValidation reports what RunRevertDurableWithValidation would
// do for the journal, in the same reverse order and with the same per-entry
// action, and writes nothing: no target, backup, scratch directory or record.
// It fails where the real revert would refuse an entry, such as a target that
// cannot be scanned safely.
func PlanRevertWithValidation(journal *Journal, backupDir string, context *validationmode.Context) ([]RevertResult, error) {
	if journal == nil {
		return nil, fmt.Errorf("restore journal is required")
	}
	boundary := legacyValidationBoundary{context: context, backupDir: backupDir}
	results := make([]RevertResult, 0, len(journal.Entries))
	for index := len(journal.Entries) - 1; index >= 0; index-- {
		entry := journal.Entries[index]
		action, err := plannedRevertAction(entry, boundary)
		if err != nil {
			return results, fmt.Errorf("plan revert of journal entry %d: %w", index, err)
		}
		result := RevertResult{Target: entry.TargetPath, Action: action}
		if action != "skipped" {
			result.BackupUsed = entry.BackupPath
		}
		results = append(results, result)
	}
	return results, nil
}

func plannedRevertAction(entry JournalEntry, boundary legacyValidationBoundary) (string, error) {
	if entry.Action != "restored" {
		return "skipped", nil
	}
	if entry.RestoreType == "registry-import" || entry.RestoreType == "registry-set" {
		if !entry.BackupCreated && entry.TargetExistedBefore {
			return "skipped", nil
		}
		restoresPriorValue := entry.BackupCreated && entry.BackupPath != ""
		if entry.RestoreType == "registry-set" {
			backupPath, err := boundary.resolveBackup(entry.BackupPath)
			if err != nil {
				return "", err
			}
			backup, err := readRegistrySetBackup(backupPath)
			if err != nil {
				return "", err
			}
			restoresPriorValue = backup.Existed
		}
		if restoresPriorValue {
			return "reverted", nil
		}
		return "deleted", nil
	}
	desired, _, mutates, err := durableLegacyDesiredState(entry, boundary)
	if err != nil {
		return "", err
	}
	if !mutates {
		return "skipped", nil
	}
	// The real revert records the target's current state before it changes
	// anything, so an unsafe target fails there; the plan fails the same way.
	if _, err := scanDurableLegacyFilesystemState(entry.TargetPath, boundary); err != nil {
		return "", fmt.Errorf("inspect revert target %q: %w", entry.TargetPath, err)
	}
	if desired.Kind == "absent" {
		return "deleted", nil
	}
	return "reverted", nil
}
