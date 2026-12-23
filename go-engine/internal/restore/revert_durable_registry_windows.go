// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	durableRegistryImportFile = func(path string) error {
		if err := exec.Command("reg", "import", path).Run(); err != nil {
			return fmt.Errorf("cannot import registry file %s: %w", path, err)
		}
		return nil
	}
	durableRegistryKeyExistsNative = func(target string) (bool, error) {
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
	durableRegistryExportNative = func(target, path string) error {
		return exec.Command("reg", "export", target, path, "/y").Run()
	}
	durableRegistryDeleteNative = func(target string) error {
		if err := exec.Command("reg", "delete", target, "/f").Run(); err != nil {
			exists, queryErr := durableRegistryKeyExistsNative(target)
			if queryErr != nil {
				return fmt.Errorf("verify registry key deletion %s: %w", target, queryErr)
			}
			if exists {
				return fmt.Errorf("cannot delete registry key %s: %w", target, err)
			}
		}
		return nil
	}
	durableRegistryRenameNative = renameDurableRegistryKeyNative
)

func durableRegistryNativeKey(semantic string, boundary legacyValidationBoundary) (string, error) {
	if boundary.context == nil {
		if err := ValidateRegistryTarget(semantic); err != nil {
			return "", err
		}
		return semantic, nil
	}
	canonical, err := validationmode.NormalizeHKCU(semantic)
	if err != nil {
		return "", err
	}
	return boundary.context.MapHKCU(canonical)
}

var regRenameKeyProc = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegRenameKey")

func durableLegacyRegistryStates(entry JournalEntry, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	switch entry.RestoreType {
	case "registry-set":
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
	case "registry-import":
		data, exists, err := legacyRegistryKeyCopy(entry, boundary)
		if err != nil {
			return durableLegacyRevertState{}, durableLegacyRevertState{}, err
		}
		before, err := captureDurableRegistryKey(entry.TargetPath, workRoot, boundary)
		if err != nil {
			return durableLegacyRevertState{}, durableLegacyRevertState{}, err
		}
		if exists {
			if boundary.context != nil {
				semanticKey, normalizeErr := validationmode.NormalizeHKCU(entry.TargetPath)
				if normalizeErr != nil {
					return durableLegacyRevertState{}, durableLegacyRevertState{}, normalizeErr
				}
				data, err = registryfile.RewriteSubtree(data, semanticKey, semanticKey)
				if err != nil {
					return durableLegacyRevertState{}, durableLegacyRevertState{}, err
				}
			}
			return before, digestDurableRegistryExport(data), nil
		}
		return before, absentDurableRegistryState("registry-key"), nil
	default:
		return durableLegacyRevertState{}, durableLegacyRevertState{}, fmt.Errorf("unsupported durable registry revert type %q", entry.RestoreType)
	}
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

// replaceDurableLegacyRegistryState gives a value its earlier state, or deletes a key that the
// restore created. The last read before the write goes into the revert backup. What cannot be
// copied stays as it is, and the error names it.
func replaceDurableLegacyRegistryState(
	entry JournalEntry, prepared durableLegacyRevertPrepared, workRoot string, boundary legacyValidationBoundary,
) error {
	if entry.RestoreType == "registry-import" {
		state, data, err := exportDurableRegistryKey(entry.TargetPath, workRoot, boundary)
		if err != nil || state == prepared.Desired {
			return err
		}
		if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-key.reg", data); err != nil {
			return err
		}
		return deleteDurableLegacyRegistryKey(entry.TargetPath, boundary)
	}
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

func durableLegacyRegistryScratchTargets(entry JournalEntry, suffix string, boundary legacyValidationBoundary) (string, string, error) {
	if entry.RestoreType != "registry-import" || !entry.BackupCreated || entry.BackupPath == "" {
		return "", "", nil
	}
	semanticTarget := entry.TargetPath
	if boundary.context != nil {
		canonical, err := validationmode.NormalizeHKCU(entry.TargetPath)
		if err != nil {
			return "", "", err
		}
		semanticTarget = canonical
	}
	_, subkey, err := splitHKCUKey(semanticTarget)
	if err != nil {
		return "", "", err
	}
	separator := strings.LastIndex(subkey, `\`)
	parent, name := "", subkey
	if separator >= 0 {
		parent, name = subkey[:separator], subkey[separator+1:]
	}
	if name == "" {
		return "", "", fmt.Errorf("registry import target must name a subkey")
	}
	prefix := `HKCU\`
	if parent != "" {
		prefix += parent + `\`
	}
	return prefix + "." + name + ".endstate-revert-" + suffix + "-stage",
		prefix + "." + name + ".endstate-revert-" + suffix + "-held", nil
}

// applyDurableLegacyRegistryImportSwap puts the earlier key back. Like the revert of a file, it goes on
// from any state that a stopped revert or an app left, because it copies each key that it replaces. A
// refusal would come again on every later revert.
func applyDurableLegacyRegistryImportSwap(
	entry JournalEntry, prepared durableLegacyRevertPrepared, index int, workRoot string, boundary legacyValidationBoundary,
) error {
	if err := discardHeldLegacyRegistryKey(entry, prepared, durableLegacyRevertState{}, workRoot, boundary); err != nil {
		return err
	}
	target, err := captureDurableRegistryKey(entry.TargetPath, workRoot, boundary)
	if err != nil {
		return err
	}
	if target != prepared.Desired {
		stage, _, err := exportDurableRegistryKeyAs(prepared.StagePath, entry.TargetPath, workRoot, boundary)
		if err != nil {
			return err
		}
		if stage != prepared.Desired {
			if err := deleteDurableLegacyRegistryKey(prepared.StagePath, boundary); err != nil {
				return err
			}
			if err := stageDurableLegacyRegistryImport(entry, prepared, workRoot, boundary); err != nil {
				return err
			}
		}
		// Staging takes time, so the copy is of the key as it is now.
		target, data, err := exportDurableRegistryKeyAs(entry.TargetPath, entry.TargetPath, workRoot, boundary)
		if err != nil {
			return err
		}
		if target.Kind != "absent" {
			if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-key.reg", data); err != nil {
				return err
			}
			if err := renameDurableRegistryKey(entry.TargetPath, prepared.HeldPath, boundary); err != nil {
				return err
			}
			if err := durableRevertCheckpoint("after_registry_target_held", index); err != nil {
				return err
			}
		}
		if err := renameDurableRegistryKey(prepared.StagePath, entry.TargetPath, boundary); err != nil {
			return err
		}
		actual, err := captureDurableRegistryKey(entry.TargetPath, workRoot, boundary)
		if err != nil {
			return err
		}
		if actual != prepared.Desired {
			return fmt.Errorf("legacy registry revert target %q does not match its recorded prior state", entry.TargetPath)
		}
		if err := discardHeldLegacyRegistryKey(entry, prepared, target, workRoot, boundary); err != nil {
			return err
		}
	}
	return deleteDurableLegacyRegistryKey(prepared.StagePath, boundary)
}

// discardHeldLegacyRegistryKey is discardHeldLegacyTarget for a key.
func discardHeldLegacyRegistryKey(
	entry JournalEntry, prepared durableLegacyRevertPrepared, copied durableLegacyRevertState, workRoot string, boundary legacyValidationBoundary,
) error {
	held, data, err := exportDurableRegistryKeyAs(prepared.HeldPath, entry.TargetPath, workRoot, boundary)
	if err != nil || held.Kind == "absent" {
		return err
	}
	if held != copied {
		if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-key.reg", data); err != nil {
			return err
		}
	}
	return deleteDurableLegacyRegistryKey(prepared.HeldPath, boundary)
}

func stageDurableLegacyRegistryImport(entry JournalEntry, prepared durableLegacyRevertPrepared, workRoot string, boundary legacyValidationBoundary) error {
	data, _, err := legacyRegistryKeyCopy(entry, boundary)
	if err != nil {
		return err
	}
	var rewritten []byte
	stageIdentity := prepared.StagePath
	if boundary.context != nil {
		stageIdentity, err = durableRegistryNativeKey(prepared.StagePath, boundary)
		if err != nil {
			return err
		}
		rewritten, err = registryfile.RewriteSubtree(data, entry.TargetPath, stageIdentity)
	} else {
		rewritten, err = rewriteDurableRegistryExport(data, entry.TargetPath, prepared.StagePath)
	}
	if err != nil {
		return unusableCopy(entry, err)
	}
	path := filepath.Join(workRoot, fmt.Sprintf("entry-%06d-registry-stage.reg", prepared.EntryIndex))
	if err := safepath.AtomicWriteFile(path, rewritten, 0o600); err != nil {
		return err
	}
	defer os.Remove(path)
	if err := durableRegistryImportFile(path); err != nil {
		return errors.Join(unusableCopy(entry, err), deleteDurableLegacyRegistryKey(prepared.StagePath, boundary))
	}
	state, _, err := exportDurableRegistryKeyAs(prepared.StagePath, entry.TargetPath, workRoot, boundary)
	if err != nil {
		return err
	}
	if state != prepared.Desired {
		_ = deleteDurableLegacyRegistryKey(prepared.StagePath, boundary)
		return unusableCopy(entry, errors.New("staged registry import does not match recorded desired state"))
	}
	return nil
}

// exportDurableRegistryKeyAs exports the key at actual as if it were at semantic.
func exportDurableRegistryKeyAs(actual, semantic, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, []byte, error) {
	state, data, err := exportDurableRegistryKey(actual, workRoot, boundary)
	if err != nil || state.Kind == "absent" {
		return state, nil, err
	}
	if actual != semantic {
		if boundary.context != nil {
			data, err = registryfile.RewriteSubtree(data, actual, semantic)
		} else {
			data, err = rewriteDurableRegistryExport(data, actual, semantic)
		}
		if err != nil {
			return durableLegacyRevertState{}, nil, err
		}
	}
	return digestDurableRegistryExport(data), data, nil
}

func rewriteDurableRegistryExport(data []byte, from, to string) ([]byte, error) {
	content, err := decodeRegistryImport(data)
	if err != nil {
		return nil, err
	}
	canonicalFrom, err := canonicalDurableRegistryKey(from)
	if err != nil {
		return nil, err
	}
	canonicalTo, err := canonicalDurableRegistryKey(to)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "[") || !strings.HasSuffix(trimmed, "]") {
			continue
		}
		key := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
		deleting := strings.HasPrefix(key, "-")
		key = strings.TrimPrefix(key, "-")
		if !strings.EqualFold(key, canonicalFrom) && !strings.HasPrefix(strings.ToLower(key), strings.ToLower(canonicalFrom)+`\`) {
			return nil, fmt.Errorf("registry export key %q is outside declared target %q", key, from)
		}
		replaced := canonicalTo + key[len(canonicalFrom):]
		if deleting {
			replaced = "-" + replaced
		}
		lines[index] = "[" + replaced + "]"
	}
	runes := utf16.Encode([]rune(strings.Join(lines, "\r\n")))
	encoded := make([]byte, 2+len(runes)*2)
	encoded[0], encoded[1] = 0xff, 0xfe
	for index, value := range runes {
		binary.LittleEndian.PutUint16(encoded[2+index*2:], value)
	}
	return encoded, nil
}

func canonicalDurableRegistryKey(target string) (string, error) {
	_, subkey, err := splitHKCUKey(target)
	if err != nil {
		return "", err
	}
	return `HKEY_CURRENT_USER\` + subkey, nil
}

func renameDurableRegistryKey(source, destination string, boundary legacyValidationBoundary) error {
	nativeSource, err := durableRegistryNativeKey(source, boundary)
	if err != nil {
		return err
	}
	nativeDestination, err := durableRegistryNativeKey(destination, boundary)
	if err != nil {
		return err
	}
	return durableRegistryRenameNative(nativeSource, nativeDestination)
}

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

func deleteDurableLegacyRegistryKey(target string, boundary legacyValidationBoundary) error {
	nativeTarget, err := durableRegistryNativeKey(target, boundary)
	if err != nil {
		return err
	}
	return durableRegistryDeleteNative(nativeTarget)
}

func captureDurableRegistryKey(target, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, error) {
	state, _, err := exportDurableRegistryKeyAs(target, target, workRoot, boundary)
	return state, err
}

func exportDurableRegistryKey(target, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, []byte, error) {
	nativeTarget, err := durableRegistryNativeKey(target, boundary)
	if err != nil {
		return durableLegacyRevertState{}, nil, err
	}
	exists, err := durableRegistryKeyExistsNative(nativeTarget)
	if err != nil {
		return durableLegacyRevertState{}, nil, fmt.Errorf("inspect registry key %s: %w", target, err)
	}
	if !exists {
		return absentDurableRegistryState("registry-key"), nil, nil
	}
	temporary, err := os.CreateTemp(workRoot, ".registry-state-*.reg")
	if err != nil {
		return durableLegacyRevertState{}, nil, err
	}
	path := temporary.Name()
	if err := temporary.Close(); err != nil {
		_ = os.Remove(path)
		return durableLegacyRevertState{}, nil, err
	}
	defer os.Remove(path)
	if boundary.context != nil {
		if err := boundary.context.ValidateSandboxPath(filepath.Clean(path)); err != nil {
			return durableLegacyRevertState{}, nil, err
		}
	}
	if err := durableRegistryExportNative(nativeTarget, path); err != nil {
		return durableLegacyRevertState{}, nil, fmt.Errorf("capture registry key %s: %w", target, err)
	}
	data, _, err := safepath.ReadRegularFile(filepath.Clean(path))
	if err != nil {
		return durableLegacyRevertState{}, nil, err
	}
	if boundary.context != nil {
		semanticTarget, normalizeErr := validationmode.NormalizeHKCU(target)
		if normalizeErr != nil {
			return durableLegacyRevertState{}, nil, normalizeErr
		}
		data, err = registryfile.RewriteSubtree(data, nativeTarget, semanticTarget)
		if err != nil {
			return durableLegacyRevertState{}, nil, err
		}
	}
	return durableLegacyRevertState{Kind: "registry-key"}, data, nil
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

func digestDurableRegistryExport(data []byte) durableLegacyRevertState {
	content, err := decodeRegistryImport(data)
	if err != nil {
		sum := sha256.Sum256(data)
		return durableLegacyRevertState{Kind: "registry-key", Digest: hex.EncodeToString(sum[:])}
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	records := make([]string, 0, len(lines))
	section := ""
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(strings.ToLower(line), "windows registry editor") {
			continue
		}
		line = strings.ReplaceAll(line, "HKEY_CURRENT_USER", "HKCU")
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(line)
			records = append(records, "key\x00"+section)
			continue
		}
		records = append(records, "value\x00"+section+"\x00"+line)
	}
	sort.Strings(records)
	sum := sha256.Sum256([]byte(strings.Join(records, "\n")))
	return durableLegacyRevertState{Kind: "registry-key", Digest: hex.EncodeToString(sum[:])}
}

func absentDurableRegistryState(kind string) durableLegacyRevertState {
	sum := sha256.Sum256([]byte("endstate-legacy-revert-" + kind + "-v1:absent"))
	return durableLegacyRevertState{Kind: "absent", Digest: hex.EncodeToString(sum[:])}
}
