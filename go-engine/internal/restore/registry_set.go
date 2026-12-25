// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// registrySetBackup is the prior-value record persisted to the backup/journal
// directory BEFORE a registry-set write, so revert can restore the exact prior
// state (or delete the value when it was absent before).
//
// It is written as a JSON sidecar under state/backups/<runID>/ and referenced
// from the restore journal via RestoreResult.BackupPath, reusing the existing
// backup-then-revert flow that registry-import established.
type registrySetBackup struct {
	Key       string `json:"key"`
	ValueName string `json:"valueName"`
	// Existed reports whether the named value was present before the write.
	Existed bool `json:"existed"`
	// PriorType / PriorData hold the value's prior REG_* type and string-form
	// data. Only meaningful when Existed is true.
	PriorType string `json:"priorType,omitempty"`
	PriorData string `json:"priorData,omitempty"`
}

// registrySetUnreadablePriorMessage is the failure message for a registry-set
// whose current value cannot be read, so that no backup of it can be made.
const registrySetUnreadablePriorMessage = "The current value of this setting cannot be read, so restore leaves it unchanged."

// registrySetUnsupportedPriorMessage is the failure message for a registry-set
// whose current value has a type, or a text with bytes, that a backup cannot restore exactly.
const registrySetUnsupportedPriorMessage = "The current value of this setting has a type or data that restore cannot back up, so restore leaves it unchanged. Change the setting in its app or in Windows, then restore again."

// registrySetTarget renders a human-readable target string (Key\ValueName) for
// a registry-set action, used in results and events. It is cross-platform so
// the non-Windows failure path can report it too.
func registrySetTarget(entry RestoreAction) string {
	return fmt.Sprintf("%s\\%s", entry.Key, entry.ValueName)
}

// validateRegistrySet performs the cross-platform validation shared by the
// Windows and non-Windows entry points: HKCU-only target, a non-empty value
// name, and a supported REG_* value type. Returning an error here keeps the
// HKCU rejection testable on any platform (like ValidateRegistryTarget).
func validateRegistrySet(entry RestoreAction) error {
	if err := ValidateRegistryTarget(entry.Key); err != nil {
		// Reuse the HKCU gate; reword for the registry-set surface.
		return fmt.Errorf("registry-set only supports HKCU keys: %s", entry.Key)
	}
	if strings.TrimSpace(entry.ValueName) == "" {
		return fmt.Errorf("registry-set requires a non-empty valueName")
	}
	if !manifest.IsRegistrySetValueType(entry.ValueType) {
		return fmt.Errorf("registry-set unsupported valueType %q (supported: %s)", entry.ValueType, strings.Join(manifest.RegistrySetValueTypes(), ", "))
	}
	return nil
}

// writeRegistrySetBackup persists the prior-value record as a JSON sidecar and
// returns its path. The file name comes from the sanitized key and value name,
// and the function never overwrites an existing record.
func writeRegistrySetBackup(backup registrySetBackup, opts RestoreOptions) (string, error) {
	backupDir := opts.BackupDir
	if backupDir == "" {
		backupDir = defaultBackupDir(opts.RunID)
	}
	boundary := legacyValidationBoundary{context: opts.ValidationContext, backupDir: backupDir}
	if err := boundary.authorizeBackupDir(backupDir); err != nil {
		return "", err
	}
	if err := boundary.mkdirAllDurable("registry-set-backup-directory-mkdir", backupDir, 0755); err != nil {
		return "", fmt.Errorf("cannot create backup directory: %w", err)
	}
	safe := strings.NewReplacer(`\`, "_", ` `, "_", "/", "_", ":", "_").Replace(
		backup.Key + "_" + backup.ValueName)
	name := "regset_" + safe + ".json"
	backupPath := filepath.Join(backupDir, name)
	// The name can already exist: a caller can pass the same BackupDir to more
	// than one run, and the replacer gives different values, such as key A\B
	// and key A_B, one name. Overwriting the earlier record would lose its prior
	// value, so a repeated name goes to a fresh action directory, as
	// CreateBackup does for files. The live-restore mutation lock serializes
	// the writers.
	if _, err := boundary.lstat("registry-set-backup-destination-lstat", backupPath); err == nil {
		for ordinal := 1; ; ordinal++ {
			actionDir := filepath.Join(backupDir, fmt.Sprintf("action-%06d", ordinal))
			if err := boundary.mkdir("registry-set-backup-action-mkdir", actionDir, 0o755); os.IsExist(err) {
				continue
			} else if err != nil {
				return "", fmt.Errorf("allocate unique registry-set backup directory: %w", err)
			}
			backupPath = filepath.Join(actionDir, name)
			break
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect registry-set backup destination: %w", err)
	}

	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return "", fmt.Errorf("cannot marshal registry-set backup: %w", err)
	}
	if err := boundary.writeFile("registry-set-backup-write", backupPath, data, 0644); err != nil {
		return "", fmt.Errorf("cannot write registry-set backup: %w", err)
	}
	if err := syncWrittenCopy(backupPath, backupDir); err != nil {
		return "", fmt.Errorf("cannot sync registry-set backup: %w", err)
	}
	return backupPath, nil
}

// errUnsavedRegistryValue says that there was an earlier value, but not what it was. An engine
// before 2.32 made such a backup for a type that registry-set does not write.
const errUnsavedRegistryValue = lostCopyError("Endstate did not save it, because it could not write a value of that type")

// legacyRegistryValueCopy reads the copy that writeRegistrySetBackup made of a value.
func legacyRegistryValueCopy(entry JournalEntry, boundary legacyValidationBoundary) (*registrySetBackup, error) {
	data, exists, err := readLegacyRevertCopy(entry, boundary)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, errNoCopy // every registry-set records the state before it, also that there was none
	}
	var b registrySetBackup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, damagedCopy(entry, err)
	}
	if b.Key == "" {
		return nil, damagedCopy(entry, errors.New("it names no registry key"))
	}
	if b.Existed && b.PriorType == "" {
		return nil, errUnsavedRegistryValue
	}
	return &b, nil
}

// putBackRegistryCopy gives the file that puts the exported copy of a key back.
var putBackRegistryCopy = registryfile.PutBackFile

// legacyRegistryKeyPlace gives the place of the key of an entry. It fails for a target that a restore
// refuses now. A key with a copy also needs names for the keys that a revert puts beside it.
func legacyRegistryKeyPlace(entry JournalEntry) (registryfile.Place, error) {
	if entry.BackupCreated && entry.BackupPath != "" {
		return registryfile.RestorePlace(entry.TargetPath)
	}
	return registryfile.ImportPlace(entry.TargetPath)
}

// legacyRegistryKeyCopy gives the place of the key and its exported copy. exists is false when the
// restore created the key. A restore asks here before it writes, and the revert and its preview ask
// here too, so none of them takes a target or a copy that another refuses.
func legacyRegistryKeyCopy(entry JournalEntry, boundary legacyValidationBoundary) (place registryfile.Place, data []byte, exists bool, _ error) {
	place, err := legacyRegistryKeyPlace(entry)
	if err != nil {
		return place, nil, false, lostCopyError(err.Error())
	}
	data, exists, err = readLegacyRevertCopy(entry, boundary)
	if err != nil || !exists {
		return place, nil, false, err
	}
	if _, err := putBackRegistryCopy(data, place.Key(), place.Key()); err != nil {
		return place, nil, false, damagedCopy(entry, err)
	}
	return place, data, true, nil
}

// readLegacyRevertCopy reads the file that holds the earlier state of a registry target. exists is
// false when the restore made none, because it created the target.
func readLegacyRevertCopy(entry JournalEntry, boundary legacyValidationBoundary) (data []byte, exists bool, _ error) {
	path, err := legacyRevertBackup(entry, boundary)
	if err != nil || path == "" {
		return nil, false, err
	}
	data, _, err = safepath.ReadRegularFile(path)
	return data, err == nil, unusableCopy(entry, err)
}
