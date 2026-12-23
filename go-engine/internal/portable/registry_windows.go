// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"strconv"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// Only the locally declared HKCU value can be changed. No subtree is exported.
func writeRegistry(t modules.SettingTarget, kind string, expected, value json.RawMessage) error {
	current, found, _, err := registryvalue.Read(t.RegistryKey, t.Key)
	if err != nil {
		return err
	}
	if found != (expected != nil) || found && (current.Type != kind || current.Data != string(expected)) {
		return errConflict
	}
	if found && kind == "REG_SZ" {
		// The record of the earlier value is its text, so a value that has more stays as it is.
		_, stored, _, err := registryvalue.ReadRaw(t.RegistryKey, t.Key)
		if err != nil {
			return err
		}
		if !registryvalue.Holds(current.Data, stored) {
			return errConflict
		}
	}
	if kind == "REG_DWORD" && value != nil {
		if _, err := strconv.ParseUint(string(value), 10, 32); err != nil {
			return err
		}
	}
	return restore.WritePreference(t.RegistryKey, t.Key, kind, string(value), value == nil)
}
