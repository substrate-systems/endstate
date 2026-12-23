// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

import "errors"

var errDurableRegistry = errors.New("durable legacy registry revert is only supported on Windows")

func durableRegistryKeyExists(string) (bool, error) { return false, errDurableRegistry }

func renameDurableRegistryKeyNative(string, string) error { return errDurableRegistry }

func durableRegistryValueStates(entry JournalEntry, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	if _, err := plannedRevertAction(entry, boundary); err != nil {
		return durableLegacyRevertState{}, durableLegacyRevertState{}, err
	}
	return durableLegacyRevertState{}, durableLegacyRevertState{}, errDurableRegistry
}

func replaceDurableRegistryValue(JournalEntry, durableLegacyRevertPrepared, legacyValidationBoundary) error {
	return errDurableRegistry
}
