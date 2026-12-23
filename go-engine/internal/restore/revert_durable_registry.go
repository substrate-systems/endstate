// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

var (
	durableRegistryKeyExistsNative = durableRegistryKeyExists
	durableRegistryRenameNative    = renameDurableRegistryKeyNative

	durableRegistryImportFile = func(path string) error {
		if err := exec.Command("reg", "import", path).Run(); err != nil {
			return fmt.Errorf("cannot import registry file %s: %w", path, err)
		}
		return nil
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

func durableLegacyRegistryStates(entry JournalEntry, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	switch entry.RestoreType {
	case "registry-set":
		return durableRegistryValueStates(entry, boundary)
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
	return replaceDurableRegistryValue(entry, prepared, boundary)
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
	_, subkey, _ := registryfile.SplitKey(semanticTarget)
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
	stage, err := durableRegistryNativeKey(prepared.StagePath, boundary)
	if err != nil {
		return err
	}
	file, err := putBackRegistryCopy(data, entry.TargetPath, stage)
	if err != nil {
		return damagedCopy(entry, err)
	}
	path := filepath.Join(workRoot, fmt.Sprintf("entry-%06d-registry-stage.reg", prepared.EntryIndex))
	if err := safepath.AtomicWriteFile(path, file, 0o600); err != nil {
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

// exportDurableRegistryKeyAs exports the key at actual as if it were at semantic. A key that Endstate
// cannot read there keeps the bytes and the name of its export: it differs from every earlier state,
// so a revert copies it and goes on.
func exportDurableRegistryKeyAs(actual, semantic, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, []byte, error) {
	state, data, err := exportDurableRegistryKey(actual, workRoot, boundary)
	if err != nil || state.Kind == "absent" {
		return state, nil, err
	}
	if actual != semantic && boundary.context != nil {
		if data, err = registryfile.RewriteSubtree(data, actual, semantic); err != nil {
			return durableLegacyRevertState{}, nil, err
		}
	} else if actual != semantic {
		if moved, err := registryfile.MoveExport(data, actual, semantic); err == nil {
			data = moved
		}
	}
	return digestDurableRegistryExport(data), data, nil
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

// digestDurableRegistryExport is part of the record of a stopped revert, which a later release goes on
// with, so what it compares cannot change.
func digestDurableRegistryExport(data []byte) durableLegacyRevertState {
	content, err := registryExportText(data)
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

// registryExportText gives the text of an export for its digest. Half of a surrogate pair becomes the
// replacement character there.
func registryExportText(data []byte) (string, error) {
	switch {
	case len(data) >= 2 && data[0] == 0xff && data[1] == 0xfe:
		payload := data[2:]
		if len(payload)%2 != 0 {
			return "", fmt.Errorf("registry export has malformed UTF-16LE content")
		}
		words := make([]uint16, len(payload)/2)
		for index := range words {
			words[index] = binary.LittleEndian.Uint16(payload[index*2:])
		}
		return string(utf16.Decode(words)), nil
	case len(data) >= 2 && data[0] == 0xfe && data[1] == 0xff:
		return "", fmt.Errorf("registry export UTF-16BE encoding is unsupported")
	case len(data) >= 3 && data[0] == 0xef && data[1] == 0xbb && data[2] == 0xbf:
		data = data[3:]
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("registry export is not valid UTF-8 or UTF-16LE")
	}
	return string(data), nil
}

func absentDurableRegistryState(kind string) durableLegacyRevertState {
	sum := sha256.Sum256([]byte("endstate-legacy-revert-" + kind + "-v1:absent"))
	return durableLegacyRevertState{Kind: "absent", Digest: hex.EncodeToString(sum[:])}
}
