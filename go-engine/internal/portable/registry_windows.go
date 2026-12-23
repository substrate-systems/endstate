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

// readPreference reads one value. The record of an earlier value is its text, so a text that does not give
// back the stored bytes is a value that no setting carries.
func readPreference(key, name string) (value registryvalue.Value, found, keyFound bool, err error) {
	value, found, keyFound, err = registryvalue.Read(key, name)
	if err != nil || !found || value.Type != "REG_SZ" {
		return value, found, keyFound, err
	}
	_, stored, _, err := registryvalue.ReadRaw(key, name)
	if err == nil && !registryvalue.Holds(value.Data, stored) {
		err = errUnsupportedValue
	}
	return value, found, keyFound, err
}

// Only the locally declared HKCU value can be changed. No subtree is exported.
func writeRegistry(t modules.SettingTarget, kind string, expected, value json.RawMessage) error {
	current, found, _, err := readPreference(t.RegistryKey, t.Key)
	if err != nil {
		return err
	}
	if found != (expected != nil) || found && (current.Type != kind || current.Data != string(expected)) {
		return errConflict
	}
	if kind == "REG_DWORD" && value != nil {
		if _, err := strconv.ParseUint(string(value), 10, 32); err != nil {
			return err
		}
	}
	return restore.WritePreference(t.RegistryKey, t.Key, kind, string(value), value == nil)
}
