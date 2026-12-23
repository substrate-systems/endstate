// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func durableRegistryKeyExists(target string) (bool, error) {
	hive, subkey, err := splitHKCUKey(target)
	if err != nil {
		return false, err
	}
	key, err := registry.OpenKey(hive, subkey, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err == registry.ErrNotExist {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_ = key.Close()
	return true, nil
}

var regRenameKeyProc = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegRenameKey")

func renameDurableRegistryKeyNative(source, destination string) error {
	_, sourceSubkey, err := splitHKCUKey(source)
	if err != nil {
		return err
	}
	_, destinationSubkey, err := splitHKCUKey(destination)
	if err != nil {
		return err
	}
	sourceSeparator := strings.LastIndex(sourceSubkey, `\`)
	destinationSeparator := strings.LastIndex(destinationSubkey, `\`)
	if sourceSeparator < 0 || destinationSeparator < 0 ||
		!strings.EqualFold(sourceSubkey[:sourceSeparator], destinationSubkey[:destinationSeparator]) {
		return fmt.Errorf("registry scratch rename must remain beneath one parent key")
	}
	parent, err := registry.OpenKey(registry.CURRENT_USER, sourceSubkey[:sourceSeparator], registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer parent.Close()
	from, err := windows.UTF16PtrFromString(sourceSubkey[sourceSeparator+1:])
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destinationSubkey[destinationSeparator+1:])
	if err != nil {
		return err
	}
	result, _, _ := regRenameKeyProc.Call(
		uintptr(parent), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)),
	)
	if result != 0 {
		return fmt.Errorf("rename registry key %s to %s: %w", source, destination, syscall.Errno(result))
	}
	return nil
}

func durableRegistryValueStates(entry JournalEntry, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	backup, nativeKey, err := durableRegistrySetBackup(entry, boundary)
	if err != nil {
		return durableLegacyRevertState{}, durableLegacyRevertState{}, err
	}
	existed, valueType, data, _, err := registrySetReadNative(nativeKey, backup.ValueName)
	if err != nil {
		return durableLegacyRevertState{}, durableLegacyRevertState{}, fmt.Errorf("read the current value of %s: %w", entry.TargetPath, err)
	}
	before := digestDurableRegistryValue(backup.Key, backup.ValueName, existed, valueType, data)
	desired := digestDurableRegistryValue(
		backup.Key, backup.ValueName, backup.Existed, backup.PriorType, backup.PriorData,
	)
	return before, desired, nil
}

// durableRegistrySetBackup reads the earlier value of a registry-set entry, and gives the key that
// holds the value now.
func durableRegistrySetBackup(entry JournalEntry, boundary legacyValidationBoundary) (*registrySetBackup, string, error) {
	backup, err := legacyRegistryValueCopy(entry, boundary)
	if err != nil {
		return nil, "", err
	}
	nativeKey, err := durableRegistryNativeKey(backup.Key, boundary)
	if err != nil {
		return nil, "", err
	}
	if boundary.context != nil && !strings.EqualFold(entry.TargetPath, registrySetTarget(RestoreAction{Key: backup.Key, ValueName: backup.ValueName})) {
		return nil, "", fmt.Errorf("registry-set journal target differs from semantic backup identity")
	}
	return backup, nativeKey, nil
}

// registryValueCopy is the copy of a value that a revert replaces. ValueType and Data are the
// stored type and bytes, so it holds a value of any type. The fields of registrySetBackup hold
// the same value in readable form, for the types that registry-set writes.
type registryValueCopy struct {
	registrySetBackup
	ValueType uint32 `json:"valueType"`
	Data      []byte `json:"data"`
}

// replaceDurableRegistryValue gives a value its earlier state. The last read before the write goes
// into the revert backup.
func replaceDurableRegistryValue(entry JournalEntry, prepared durableLegacyRevertPrepared, boundary legacyValidationBoundary) error {
	backup, nativeKey, err := durableRegistrySetBackup(entry, boundary)
	if err != nil {
		return err
	}
	existed, priorType, priorData, _, err := registrySetReadNative(nativeKey, backup.ValueName)
	if err != nil {
		return fmt.Errorf("read the current value of %s: %w", entry.TargetPath, err)
	}
	if digestDurableRegistryValue(backup.Key, backup.ValueName, existed, priorType, priorData) == prepared.Desired {
		return nil
	}
	valueType, data, found, err := registrySetReadRawNative(nativeKey, backup.ValueName)
	if err != nil {
		return fmt.Errorf("keep the current value of %s: %w", entry.TargetPath, err)
	}
	if found {
		record, err := json.MarshalIndent(registryValueCopy{
			registrySetBackup: registrySetBackup{
				Key: backup.Key, ValueName: backup.ValueName, Existed: true, PriorType: priorType, PriorData: priorData,
			},
			ValueType: valueType, Data: data,
		}, "", "  ")
		if err != nil {
			return err
		}
		if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-value.json", record); err != nil {
			return err
		}
	}
	if !backup.Existed {
		return registrySetDeleteNative(nativeKey, backup.ValueName)
	}
	return registrySetWriteNative(nativeKey, backup.ValueName, backup.PriorType, backup.PriorData)
}

func digestDurableRegistryValue(key, name string, existed bool, valueType, data string) durableLegacyRevertState {
	if !existed {
		return absentDurableRegistryState("registry-value")
	}
	payload := strings.Join([]string{
		"endstate-legacy-revert-registry-value-v1", strings.ToLower(key), strings.ToLower(name),
		strings.ToUpper(valueType), data,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return durableLegacyRevertState{Kind: "registry-value", Digest: hex.EncodeToString(sum[:])}
}
