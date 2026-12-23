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

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

func durableRegistryKeyExists(place registryfile.Place) (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, strings.TrimPrefix(place.Key(), `HKCU\`), registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err == registry.ErrNotExist {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_ = key.Close()
	return true, nil
}

// deepestRegistryKey is more than the number of levels that Windows gives to a tree of keys. A link to a
// key above it would have no end.
const deepestRegistryKey = 600

// registryKeyValuesNative lists the values of each key at and below place, by the path of that key below
// place.
func registryKeyValuesNative(place registryfile.Place) (map[string][]registryfile.Value, error) {
	values := map[string][]registryfile.Value{}
	var list func(parent registry.Key, path, below string, depth int) error
	list = func(parent registry.Key, path, below string, depth int) error {
		if depth > deepestRegistryKey {
			return fmt.Errorf("the key %q lies too deep", below)
		}
		key, err := registry.OpenKey(parent, path, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			return fmt.Errorf("read the key %q below it: %w", below, err)
		}
		defer key.Close()
		names, err := key.ReadValueNames(0)
		if err != nil {
			return fmt.Errorf("read the values of the key %q below it: %w", below, err)
		}
		values[below] = nil
		for _, name := range names {
			// The list cuts a name off at a zero character. No value has the name then, or the list has it
			// twice, which WholeCopy refuses.
			data := make([]byte, 256)
			size, kind, err := key.GetValue(name, data)
			for err == registry.ErrShortBuffer {
				data = make([]byte, size)
				size, kind, err = key.GetValue(name, data)
			}
			if err != nil {
				return fmt.Errorf("read the value %q of the key %q below it: %w", name, below, err)
			}
			values[below] = append(values[below], registryfile.Value{Name: name, Kind: kind, Data: data[:size]})
		}
		children, err := key.ReadSubKeyNames(0)
		if err != nil {
			return fmt.Errorf("read the keys of the key %q below it: %w", below, err)
		}
		if child, twice := registryfile.Twice(children); twice {
			return fmt.Errorf("the key %q below it is listed twice", below+`\`+child)
		}
		for _, child := range children {
			if err := list(key, child, below+`\`+child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return values, list(registry.CURRENT_USER, strings.TrimPrefix(place.Key(), `HKCU\`), "", 0)
}

var regRenameKeyProc = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegRenameKey")

// renameDurableRegistryKeyNative changes the last name of a key. RegRenameKey takes the handle of the
// parent, which for a key directly under the hive is HKEY_CURRENT_USER itself.
func renameDurableRegistryKeyNative(source, destination registryfile.Place) error {
	if !strings.EqualFold(source.Parent, destination.Parent) {
		return fmt.Errorf("registry scratch rename must remain beneath one parent key")
	}
	parent := registry.CURRENT_USER
	if source.Parent != "" {
		opened, err := registry.OpenKey(registry.CURRENT_USER, source.Parent, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		defer opened.Close()
		parent = opened
	}
	from, err := windows.UTF16PtrFromString(source.Name)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(destination.Name)
	if err != nil {
		return err
	}
	result, _, _ := regRenameKeyProc.Call(
		uintptr(parent), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)),
	)
	if result != 0 {
		return syscall.Errno(result)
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
	if digestDurableRegistryValue(backup.Key, backup.ValueName, existed, priorType, priorData).same(prepared.Desired) {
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
