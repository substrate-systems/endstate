// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func describeRegistryTargetExists(action RestoreAction) bool {
	if action.Type == "registry-import" {
		return describeValidationRegistryImportTargetExists(nil, action)
	}
	// The descriptor only reports targetExisted; an unreadable value shows as false.
	_, existed, _, _ := registryvalue.Read(action.Key, action.ValueName)
	return existed
}

func describeValidationRegistryImportTargetExists(context *validationmode.Context, action RestoreAction) bool {
	place, err := registryfile.ImportPlace(action.Target)
	if err != nil {
		return false
	}
	_, exists, err := nativeRegistryKey(place, legacyValidationBoundary{context: context})
	return err == nil && exists
}
