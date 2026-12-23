// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

import "fmt"

func durableLegacyRegistryStates(entry JournalEntry, _ string, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	if _, err := plannedRevertAction(entry, boundary); err != nil {
		return durableLegacyRevertState{}, durableLegacyRevertState{}, err
	}
	return durableLegacyRevertState{}, durableLegacyRevertState{}, fmt.Errorf("durable legacy registry revert is only supported on Windows")
}

func replaceDurableLegacyRegistryState(entry JournalEntry, _ durableLegacyRevertPrepared, _ string, _ legacyValidationBoundary) error {
	return fmt.Errorf("durable legacy %s revert is only supported on Windows", entry.RestoreType)
}

func durableLegacyRegistryScratchTargets(JournalEntry, string, legacyValidationBoundary) (string, string, error) {
	return "", "", nil
}

func applyDurableLegacyRegistryImportSwap(JournalEntry, durableLegacyRevertPrepared, int, string, legacyValidationBoundary) error {
	return fmt.Errorf("durable legacy registry revert is only supported on Windows")
}
