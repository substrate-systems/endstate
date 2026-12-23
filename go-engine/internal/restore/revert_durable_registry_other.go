// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package restore

import (
	"errors"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

var errDurableRegistry = errors.New("durable legacy registry revert is only supported on Windows")

func durableRegistryKeyExists(registryfile.Place) (bool, error) { return false, errDurableRegistry }

func registryKeyValuesNative(registryfile.Place) (map[string][]registryfile.Value, error) {
	return nil, errDurableRegistry
}

func renameDurableRegistryKeyNative(registryfile.Place, registryfile.Place) error {
	return errDurableRegistry
}

func durableRegistryValueStates(entry JournalEntry, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	if _, err := plannedRevertAction(entry, boundary); err != nil {
		return durableLegacyRevertState{}, durableLegacyRevertState{}, err
	}
	return durableLegacyRevertState{}, durableLegacyRevertState{}, errDurableRegistry
}

func replaceDurableRegistryValue(JournalEntry, durableLegacyRevertPrepared, legacyValidationBoundary) error {
	return errDurableRegistry
}
