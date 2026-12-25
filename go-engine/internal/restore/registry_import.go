// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

var (
	registryImportSupported    = runtime.GOOS == "windows"
	registryImportQueryNative  = durableRegistryKeyExists
	registryImportExportNative = func(place registryfile.Place, path string) error {
		return exportWholeRegistryKey(place, path, func(place registryfile.Place, path string) error {
			return exec.Command("reg", "export", place.Key(), path, "/y").Run()
		}, registryKeyValuesNative)
	}
	registryImportApplyNative = func(path string) error {
		return exec.Command("reg", "import", path).Run()
	}
)

// ReplaceRegistryImportForTest gives each file that a restore imports to imported, in place of the
// registry of this computer, which then has no key. The returned function takes that back.
func ReplaceRegistryImportForTest(imported func(file []byte)) func() {
	supported, query, apply := registryImportSupported, registryImportQueryNative, registryImportApplyNative
	registryImportSupported = true
	registryImportQueryNative = func(registryfile.Place) (bool, error) { return false, nil }
	registryImportApplyNative = func(path string) error {
		file, err := os.ReadFile(path)
		if err == nil {
			imported(file)
		}
		return err
	}
	return func() {
		registryImportSupported, registryImportQueryNative, registryImportApplyNative = supported, query, apply
	}
}

// exportWholeRegistryKey exports the key at place to path, for a restore, its preview and a revert. No
// other function exports a key that something then writes or deletes. reg.exe leaves out what it cannot
// write and says that it succeeded, so this fails unless the export has each key and value that Windows
// lists, and corrects the data that is not what Windows holds.
func exportWholeRegistryKey(
	place registryfile.Place, path string, export func(registryfile.Place, string) error,
	list func(registryfile.Place) (map[string][]registryfile.Value, error),
) error {
	err := exportOnce(place, path, export, list)
	var lack *registryfile.LackError
	if errors.As(err, &lack) {
		// An app can add a key or a value between the export and the list.
		err = exportOnce(place, path, export, list)
	}
	return err
}

func exportOnce(
	place registryfile.Place, path string, export func(registryfile.Place, string) error,
	list func(registryfile.Place) (map[string][]registryfile.Value, error),
) error {
	if err := export(place, path); err != nil {
		return err
	}
	data, _, err := safepath.ReadRegularFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	listed, err := list(place)
	if err != nil {
		return fmt.Errorf("compare the copy with the key: %w", err)
	}
	whole, err := registryfile.WholeCopy(data, place.Key(), listed)
	if err != nil || bytes.Equal(whole, data) {
		return err
	}
	return os.WriteFile(filepath.Clean(path), whole, 0o600)
}

// ValidateRegistryTarget validates that the key of a registry-set is an HKCU (current
// user) registry key path. Returns a non-nil error if the key is not under HKCU or
// HKEY_CURRENT_USER. For a registry-import, registryfile.ImportPlace is the only check.
func ValidateRegistryTarget(target string) error {
	if !isHKCUKey(target) {
		return fmt.Errorf("registry-import only supports HKCU keys: %s", target)
	}
	return nil
}

// isHKCUKey returns true when target begins with HKCU\ or HKEY_CURRENT_USER\
// (case-insensitive).
func isHKCUKey(target string) bool {
	upper := strings.ToUpper(target)
	return strings.HasPrefix(upper, `HKCU\`) ||
		strings.HasPrefix(upper, `HKEY_CURRENT_USER\`)
}

// ValidateRegistryImportScope proves that a registry import can be read and that each of its keys
// stays at or below the action's declared HKCU target. This makes the target usable as the complete
// collision and rollback scope for the import.
func ValidateRegistryImportScope(source, target string) error {
	_, _, err := readRegistryImport(source, target, nil)
	return err
}

// readRegistryImport reads source once and gives the file to import in its place, and a
// warning for each key of leaveOut that source has.
func readRegistryImport(source, target string, leaveOut []manifest.RegistryKeyLeftOut) ([]byte, []string, error) {
	if _, err := registryfile.ImportPlace(target); err != nil {
		return nil, nil, err
	}
	data, _, err := safepath.ReadRegularFile(source)
	if err != nil {
		return nil, nil, fmt.Errorf("read registry import safely: %w", err)
	}
	return importWithout(data, target, target, leaveOut)
}

// RegistryKeysLeftOut gives the keys that action leaves alone and that data, the content of its
// source, has.
func RegistryKeysLeftOut(data []byte, action RestoreAction) []manifest.RegistryKeyLeftOut {
	_, found, _ := importWithoutKeys(data, action.Target, action.Target, action.LeaveOut) // the restore itself reports an unusable file
	return found
}

func importWithoutKeys(data []byte, target, destination string, leaveOut []manifest.RegistryKeyLeftOut) ([]byte, []manifest.RegistryKeyLeftOut, error) {
	keys := make([]string, 0, len(leaveOut))
	for _, left := range leaveOut {
		keys = append(keys, left.Key)
	}
	file, found, err := registryfile.ImportFileWithout(data, target, destination, keys)
	return file, slices.DeleteFunc(slices.Clone(leaveOut), func(left manifest.RegistryKeyLeftOut) bool { return !slices.Contains(found, left.Key) }), err
}

func importWithout(data []byte, target, destination string, leaveOut []manifest.RegistryKeyLeftOut) ([]byte, []string, error) {
	file, found, err := importWithoutKeys(data, target, destination, leaveOut)
	var warnings []string
	for _, left := range found {
		warnings = append(warnings, fmt.Sprintf("This run does not restore %s. %s", left.Key, left.Reason))
	}
	return file, warnings, err
}

// ValidateRegistryImportActionScope resolves an import source exactly as a
// restore run would, then proves that its registry sections stay within the
// declared target. It does not modify the source or registry. A preview does not
// read a source on a network share.
func ValidateRegistryImportActionScope(action RestoreAction, opts RestoreOptions) error {
	if _, err := registryfile.ImportPlace(action.Target); err != nil {
		return err
	}
	if leaves, err := previewLeavesSource(action.Source, sourceDirs(opts), opts); leaves || err != nil {
		return err
	}
	source, err := resolveRestoreSource(action.Source, opts)
	if err != nil {
		return err
	}
	boundary := legacyValidationBoundary{context: opts.ValidationContext}
	if _, err := boundary.stat("registry-import-preflight-source-stat", source); err != nil {
		return err
	}
	return ValidateRegistryImportScope(source, action.Target)
}

// RestoreRegistryImport implements the registry-import restore strategy.
// source is the resolved path to a .reg file on disk.
// entry.Target is the raw Windows registry key path (e.g. HKCU\Software\...).
//
// The function validates that the target is an HKCU key, exports the existing
// key as a backup, and then imports what it read from the .reg file via reg.exe.
func RestoreRegistryImport(entry RestoreAction, source string, opts RestoreOptions) (*RestoreResult, error) {
	result := &RestoreResult{
		Source:      source,
		Target:      entry.Target,
		RestoreType: "registry-import",
	}
	defer projectValidationRestoreResult(result, entry, opts)

	// Validate target key (cross-platform — no OS dependency).
	place, err := registryfile.RestorePlace(entry.Target)
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}
	if opts.ValidationContext != nil {
		return restoreRegistryImportValidation(result, place, entry, source, opts)
	}

	// Check whether the source .reg file exists.
	if _, err := os.Stat(source); os.IsNotExist(err) {
		if entry.Optional {
			result.Status = "skipped_missing_source"
			return result, nil
		}
		result.Status = "failed"
		result.Error = requiredSourceMissingMessage
		return result, nil
	}
	imported, warnings, err := readRegistryImport(source, entry.Target, entry.LeaveOut)
	result.Warnings = warnings
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}

	// Registry operations are Windows-only.
	if !registryImportSupported {
		result.Status = "failed"
		result.Error = "registry-import is only supported on Windows"
		return result, nil
	}

	// Probe whether the target key exists (used for TargetExistedBefore and backup).
	keyExists, queryErr := registryImportQueryNative(place)
	if queryErr != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("registry query failed: %v", queryErr)
		return result, nil
	}
	result.TargetExistedBefore = keyExists

	// Keep the existing registry key, so that revert can put it back.
	if keyExists {
		backupPath, err := copyRegistryKey(entry, place, opts)
		if err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: %v", err)
			return result, nil
		}
		if !opts.DryRun {
			result.BackupPath = backupPath
			result.BackupCreated = true
		}
	}

	// Dry-run: report what would happen before anything writes.
	if opts.DryRun {
		result.Status = "restored"
		return result, nil
	}
	finished, ok := recordWrite(entry, result, opts)
	if !ok {
		return result, nil
	}
	importPath, removeImport, err := writeRegistryImportFile(imported, opts)
	if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("write registry import: %v", err)
		return result, nil
	}
	defer removeImport()

	if err := registryImportApplyNative(importPath); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("reg import failed: %v", err)
		return result, nil
	}
	reachedWritten(entry.Target)
	finished()

	result.Status = "restored"
	return result, nil
}

// copyRegistryKey exports the key at place and gives the path of the copy. It fails unless the steps of
// a revert lead from this copy to the state that the key has now. A preview does the same with a copy
// in a temporary folder, which it removes.
func copyRegistryKey(entry RestoreAction, place registryfile.Place, opts RestoreOptions) (_ string, returnErr error) {
	backupDir := restoreBackupDirectory(opts)
	if opts.DryRun {
		temporary, err := os.MkdirTemp("", "endstate-preview-*")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(temporary)
		backupDir = temporary
	}
	if err := (legacyValidationBoundary{}).mkdirAllDurable("registry-import-backup-directory-mkdir", backupDir, 0755); err != nil {
		return "", fmt.Errorf("cannot create backup directory: %w", err)
	}
	backupPath, cleanup, err := reserveRegistryImportBackup(legacyValidationBoundary{}, backupDir, place.Key())
	if err != nil {
		return "", fmt.Errorf("reserve destination: %w", err)
	}
	defer func() {
		if returnErr != nil {
			cleanup()
		}
	}()
	if err := registryImportExportNative(place, backupPath); err != nil {
		return "", fmt.Errorf("reg export failed: %w", err)
	}
	if err := syncWrittenCopy(backupPath, backupDir); err != nil {
		return "", fmt.Errorf("sync reg export: %w", err)
	}
	if err := proveRegistryKeyCopy(entry.Target, backupPath, backupDir, legacyValidationBoundary{}); err != nil {
		return "", err
	}
	return backupPath, nil
}

// proveRegistryKeyCopy asks the functions of the revert what they would do with a copy that this
// restore made, before it writes the key. It exports the key into workRoot. reg.exe takes no path of
// more than 259 characters, so workRoot is not the folder of the copy but one above it.
func proveRegistryKeyCopy(target, backup, workRoot string, boundary legacyValidationBoundary) error {
	copied := JournalEntry{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: backup, RestoreType: "registry-import",
	}
	now, afterRevert, err := durableLegacyRegistryStates(copied, workRoot, boundary)
	if err == nil && !now.same(afterRevert) {
		err = errors.New("its copy differs from it")
	}
	if err != nil {
		return fmt.Errorf("revert could not put the key back: %w", err)
	}
	return nil
}

// writeRegistryImportFile writes the file to import into the folder for the copies of this run, where
// only the engine writes, and gives a function that removes it. After a stop, the next command removes
// it by its name.
func writeRegistryImportFile(data []byte, opts RestoreOptions) (string, func(), error) {
	directory := restoreBackupDirectory(opts)
	if err := (legacyValidationBoundary{}).mkdirAllDurable("registry-import-temporary-directory-mkdir", directory, 0o755); err != nil {
		return "", nil, err
	}
	prefix := safepath.TemporaryPrefix
	if opts.Recorder != nil {
		prefix = safepath.OwnedTemporaryPrefix(opts.Recorder.ID())
	}
	file, err := os.CreateTemp(directory, prefix+"*.reg")
	if err != nil {
		return "", nil, err
	}
	remove := func() {
		_ = os.Remove(file.Name())
		_ = os.Remove(directory) // it stays when it has copies
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		remove()
		return "", nil, err
	}
	return file.Name(), remove, nil
}

func restoreRegistryImportValidation(result *RestoreResult, place registryfile.Place, entry RestoreAction, source string, opts RestoreOptions) (*RestoreResult, error) {
	context := opts.ValidationContext
	boundary := legacyValidationBoundary{context: context, backupDir: restoreBackupDirectory(opts)}
	semanticKey, err := validationmode.NormalizeHKCU(place.Key())
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}
	mappedPlace, err := registryfile.RestorePlace(mappedKey)
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}
	if _, err := boundary.stat("registry-import-source-stat", source); os.IsNotExist(err) {
		if entry.Optional {
			result.Status = "skipped_missing_source"
			return result, nil
		}
		result.Status = "failed"
		result.Error = requiredSourceMissingMessage
		return result, nil
	} else if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("validate registry import source: %v", err)
		return result, nil
	}
	sourceData, err := boundary.readFile("registry-import-source-read", source)
	if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("read registry import safely: %v", err)
		return result, nil
	}
	semanticDesired, err := registryfile.RewriteSubtree(sourceData, semanticKey, semanticKey)
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}
	mappedImport, warnings, err := importWithout(semanticDesired, semanticKey, mappedKey, entry.LeaveOut)
	result.Warnings = warnings
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, nil
	}

	if !registryImportSupported {
		result.Status = "failed"
		result.Error = "registry-import is only supported on Windows"
		return result, nil
	}

	keyExists, err := registryImportQueryNative(mappedPlace)
	if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("registry query failed: %v", err)
		return result, nil
	}
	result.TargetExistedBefore = keyExists

	var semanticCurrent []byte
	if keyExists {
		exportPath, cleanup, err := validationRegistryTemp(context, "registry-current-*.reg")
		if err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("validate registry state: create disposable export: %v", err)
			return result, nil
		}
		defer cleanup()
		if err := context.ValidateSandboxPath(exportPath); err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("validate registry state: validate disposable export: %v", err)
			return result, nil
		}
		if err := boundary.authorizeIO("registry-import-current-native-export", exportPath); err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("validate registry state: validate disposable export: %v", err)
			return result, nil
		}
		if err := registryImportExportNative(mappedPlace, exportPath); err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("validate registry state: reg export failed: %v", err)
			return result, nil
		}
		exported, err := boundary.readFile("registry-import-current-export-read", exportPath)
		if err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("validate registry state: read disposable export: %v", err)
			return result, nil
		}
		semanticCurrent, err = registryfile.RewriteSubtree(exported, mappedKey, semanticKey)
		if err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("validate registry state: validate registry export: %v", err)
			return result, nil
		}
		if bytes.Equal(semanticCurrent, semanticDesired) {
			result.Status = "skipped_up_to_date"
			return result, nil
		}
	}

	// Dry-run stops before the backup write; the comparison export above is a
	// disposable file that its cleanup removes.
	if opts.DryRun {
		result.Status = "restored"
		return result, nil
	}

	if keyExists {
		backupDir := restoreBackupDirectory(opts)
		if err := boundary.validateConcrete(backupDir); err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: invalid backup directory: %v", err)
			return result, nil
		}
		if err := boundary.mkdirAllDurable("registry-import-backup-directory-mkdir", backupDir, 0o755); err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: cannot create backup directory: %v", err)
			return result, nil
		}
		backupPath, cleanup, err := reserveRegistryImportBackup(boundary, backupDir, semanticKey)
		if err != nil {
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: reserve destination: %v", err)
			return result, nil
		}
		if err := boundary.atomicWrite("registry-import-backup-write", backupPath, semanticCurrent, 0o600); err != nil {
			cleanup()
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: write semantic export: %v", err)
			return result, nil
		}
		if err := syncCopy(backupPath, backupDir); err != nil {
			cleanup()
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: sync semantic export: %v", err)
			return result, nil
		}
		identity, err := filepath.Rel(backupDir, backupPath)
		if err == nil {
			// The copy lies too deep for reg.exe, so this uses the folder of the other exports.
			temporary, _ := context.VirtualRoot("TEMP")
			err = proveRegistryKeyCopy(semanticKey, identity, temporary, boundary)
		}
		if err != nil {
			cleanup()
			result.Status = "failed"
			result.Error = fmt.Sprintf("backup: %v", err)
			return result, nil
		}
		result.BackupPath = backupPath
		result.BackupCreated = true
	}

	importPath, cleanup, err := validationRegistryTemp(context, "registry-import-*.reg")
	if err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("create disposable registry import: %v", err)
		return result, nil
	}
	defer cleanup()
	if err := context.ValidateSandboxPath(importPath); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("validate disposable registry import: %v", err)
		return result, nil
	}
	if err := boundary.atomicWrite("registry-import-temporary-write", importPath, mappedImport, 0o600); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("write disposable registry import: %v", err)
		return result, nil
	}
	if err := context.ValidateSandboxPath(importPath); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("revalidate disposable registry import: %v", err)
		return result, nil
	}
	if err := boundary.authorizeIO("registry-import-native-input", importPath); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("revalidate disposable registry import: %v", err)
		return result, nil
	}
	finished, ok := recordWrite(entry, result, opts)
	if !ok {
		return result, nil
	}
	if err := registryImportApplyNative(importPath); err != nil {
		result.Status = "failed"
		result.Error = fmt.Sprintf("reg import failed: %v", err)
		return result, nil
	}
	reachedWritten(entry.Target)
	finished()

	result.Status = "restored"
	return result, nil
}

func reserveRegistryImportBackup(boundary legacyValidationBoundary, backupDir, semanticKey string) (string, func(), error) {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(semanticKey), "/", `\`))
	keyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(normalized)))
	keyDir := filepath.Join(backupDir, keyHash)
	if err := boundary.mkdirAll("registry-import-backup-key-directory-mkdir", keyDir, 0o755); err != nil {
		return "", func() {}, err
	}
	for index := 1; index <= 1_000_000; index++ {
		actionDir := filepath.Join(keyDir, fmt.Sprintf("action-%06d", index))
		if err := boundary.mkdir("registry-import-backup-action-mkdir", actionDir, 0o700); err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", func() {}, err
		}
		path := filepath.Join(actionDir, "prior.reg")
		cleanup := func() {
			_ = boundary.remove("registry-import-backup-reservation-file-remove", path)
			_ = boundary.remove("registry-import-backup-reservation-directory-remove", actionDir)
		}
		return path, cleanup, nil
	}
	return "", func() {}, fmt.Errorf("registry backup reservation exhausted")
}

func validationRegistryTemp(context *validationmode.Context, pattern string) (string, func(), error) {
	tempRoot, ok := context.VirtualRoot("TEMP")
	if !ok {
		return "", func() {}, fmt.Errorf("validation TEMP root is unavailable")
	}
	boundary := legacyValidationBoundary{context: context}
	if err := boundary.mkdirAll("registry-temporary-directory-mkdir", tempRoot, 0o755); err != nil {
		return "", func() {}, err
	}
	if err := context.ValidateSandboxPath(tempRoot); err != nil {
		return "", func() {}, err
	}
	file, err := boundary.createTemp("registry-temporary-create", tempRoot, pattern)
	if err != nil {
		return "", func() {}, err
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = boundary.remove("registry-temporary-cleanup", path)
		return "", func() {}, err
	}
	if err := context.ValidateSandboxPath(path); err != nil {
		_ = boundary.remove("registry-temporary-cleanup", path)
		return "", func() {}, err
	}
	return path, func() { _ = boundary.remove("registry-temporary-remove", path) }, nil
}
