// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"fmt"

	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// PlanRevertWithValidation reports what RunRevertDurableWithValidation would
// do for the journal, in the same reverse order and with the same per-entry
// action, and writes nothing: no target, backup, scratch directory or record.
// It fails where the real revert would refuse an entry, such as a target that
// cannot be read.
func PlanRevertWithValidation(journal *Journal, backupDir string, context *validationmode.Context) ([]RevertResult, error) {
	if journal == nil {
		return nil, fmt.Errorf("restore journal is required")
	}
	boundary := legacyValidationBoundary{context: context, backupDir: backupDir}
	results := make([]RevertResult, 0, len(journal.Entries))
	for index := len(journal.Entries) - 1; index >= 0; index-- {
		entry := journal.Entries[index]
		if entry.Action == "restored" && entry.RestoreType == "registry-import" {
			if _, err := legacyRegistryKeyPlace(entry); err != nil {
				results = append(results, keepRefusedRegistryKey(entry, durableLegacyRevertPrepared{}, boundary))
				continue
			}
		}
		action, err := plannedRevertAction(entry, boundary)
		var lost lostCopyError
		if errors.As(err, &lost) {
			results = append(results, lostRevertResult(entry, lost))
			continue
		}
		if err != nil {
			return results, fmt.Errorf("plan revert of journal entry %d: %w", index, err)
		}
		if action != "skipped" && !durableLegacyRegistryEntry(entry) {
			_, err := scanDurableLegacyFilesystemState(entry.TargetPath, boundary)
			if reason := boundary.whyKept(entry.TargetPath, err); reason != "" {
				results = append(results, keptRevertResult(entry, reason))
				continue
			}
			if err != nil {
				return results, fmt.Errorf("inspect revert target %q: %w", entry.TargetPath, err)
			}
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
	if !durableLegacyRegistryEntry(entry) {
		desired, _, err := durableLegacyDesiredState(entry, boundary)
		if err != nil {
			return "", err
		}
		return legacyRevertAction(desired.Kind != "absent"), nil
	}
	if entry.RestoreType == "registry-set" {
		backup, err := legacyRegistryValueCopy(entry, boundary)
		if err != nil {
			return "", err
		}
		return legacyRevertAction(backup.Existed), nil
	}
	_, _, exists, err := legacyRegistryKeyCopy(entry, boundary)
	if err != nil {
		return "", err
	}
	return legacyRevertAction(exists), nil
}
