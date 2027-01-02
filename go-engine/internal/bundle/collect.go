// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package bundle provides zip-based profile bundle creation and extraction for
// the Endstate Go engine. A capture bundle is a self-contained zip containing
// manifest.jsonc, metadata.json, and configs/<module-id>/ directories with
// collected config files.
package bundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

var runRegistryExport = func(key, destination string) error {
	return exec.Command("reg", "export", key, destination, "/y").Run()
}

// registryHostOS is the system whose registry is read. Tests replace it together
// with the two readers around it.
var registryHostOS = runtime.GOOS

// readRegistryNamedValue reads one named value through the registry API and
// returns its REG_* type and data in the form registry-set restore writes. ok
// is false when the key or the value is missing; err reports a value that
// cannot be read. Tests replace it to stay off the real registry.
var readRegistryNamedValue = func(key, valueName string) (regType, data string, ok bool, err error) {
	value, found, _, err := registryvalue.Read(key, valueName)
	return value.Type, value.Data, found, err
}

// CollectConfigFiles copies config files from system paths to stagingDir
// according to the module's capture.files mapping. Environment variables in
// source paths are expanded. Optional files that don't exist are skipped.
// ExcludeGlobs filter out matching paths during collection.
//
// Files matching the module's secrets.files patterns are NEVER bundled — this
// enforces the secrets-exclusion invariant (INV-BUNDLE-2) at capture time,
// independent of excludeGlobs.
//
// Returns the list of relative paths (under stagingDir) that were collected and
// the number of files excluded because they matched the module's secrets.files.
func CollectConfigFiles(module *modules.Module, stagingDir string) ([]string, int, error) {
	return CollectConfigFilesWithValidation(module, stagingDir, nil)
}

// CollectConfigFilesWithValidation preserves the legacy collector contract and
// virtualizes only host reads and portable staging writes when context is set.
// Only validation mode rejects a module for its registry secret boundary; in
// production the registry collectors handle that boundary entry by entry, so
// it never blocks file capture.
func CollectConfigFilesWithValidation(module *modules.Module, stagingDir string, context *validationmode.Context) ([]string, int, error) {
	return collectConfigFiles(module, stagingDir, context, nil, nil, nil)
}

func collectConfigFiles(module *modules.Module, stagingDir string, context *validationmode.Context, left *[]leftOut, kept *keptOnlyCollector, emptyFolders map[string]struct{}) ([]string, int, error) {
	if context != nil {
		if err := validateRegistryCaptureBoundary(module); err != nil {
			return nil, 0, registryCaptureBoundaryFailure(module, context, err)
		}
	}
	if module.Capture == nil || len(module.Capture.Files) == 0 {
		return nil, 0, nil
	}

	// Determine the module directory name (strip "apps." prefix if present).
	moduleDirName := module.ID
	if strings.HasPrefix(moduleDirName, "apps.") {
		moduleDirName = moduleDirName[5:]
	}

	excludeGlobs := module.Capture.ExcludeGlobs
	var secretsFiles []string
	if module.Secrets != nil {
		secretsFiles = module.Secrets.Files
	}
	resolvedSecrets, err := resolveCaptureSecretPatterns(context, module.ID, secretsFiles, modules.ConfigInstance{})
	if err != nil {
		return nil, 0, err
	}
	var collected []string
	secretsExcluded := 0
	links := newLinkedSettings(resolvedSecrets, excludeGlobs, context != nil, left)
	links.keptOnly = kept
	for _, fileEntry := range module.Capture.Files {
		source := sourceHere(fileEntry.Source)
		links.captures(source, fileEntry.IncludeGlobs)
		if context == nil {
			kept.addSource(fileEntry.Dest, source)
		}
	}
	if kept != nil {
		for _, entry := range links.entries {
			if indices := kept.sources[entry.source]; entry.folder && len(indices) > 0 {
				kept.aliases[entry.place] = indices
			}
		}
	}

	for index, fileEntry := range module.Capture.Files {
		sourcePath := sourceHere(fileEntry.Source)
		if context != nil {
			var err error
			sourcePath, err = resolveCaptureHost(context, module.ID, fmt.Sprintf("capture.files[%d].source", index), fileEntry.Source, validationmode.HostPathPolicy{})
			if err != nil {
				return collected, secretsExcluded, err
			}
			kept.addSource(fileEntry.Dest, sourcePath)
		}

		destFileName := path.Base(catalogPath(fileEntry.Dest))
		relativePath := filepath.ToSlash(filepath.Join("configs", moduleDirName, destFileName))
		destPath := filepath.Join(stagingDir, filepath.FromSlash(relativePath))
		if context != nil {
			var err error
			destPath, err = resolveCapturePortable(context, module.ID, fmt.Sprintf("capture.files[%d].dest", index), stagingDir, relativePath)
			if err != nil {
				return collected, secretsExcluded, err
			}
		}

		// A module can say how the settings of a withheld file come without its login.
		if rule := module.WithoutLoginRule(fileEntry.Source); rule != nil && context == nil {
			taken, err := links.takeWithoutLogin(rule, sourcePath, destPath)
			if err != nil {
				return collected, secretsExcluded, err
			}
			if taken {
				collected = append(collected, relativePath)
				continue
			}
		}

		// Secret files declared in the module's secrets block are never bundled.
		if named := links.secrets.match(sourcePath); named || links.secret(sourcePath) {
			info, err := os.Lstat(sourcePath)
			if !named && err == nil && info.IsDir() {
				links.leave(filepath.Base(sourcePath), whyPrivateLink)
			}
			if !errors.Is(err, fs.ErrNotExist) { // a file that is not there was not held back
				secretsExcluded++
			}
			continue
		}

		// Check if source matches exclude globs.
		// Exclusions describe content within this declared capture entry. Never
		// match them against unrelated absolute ancestors (for example the OS
		// Temp directory that happens to contain a validation sandbox).
		if matchesExcludeGlobs(filepath.Base(sourcePath), excludeGlobs) {
			continue
		}

		info, err := os.Stat(sourcePath)
		if isConnection(sourcePath) {
			err = errConnection
		} else if err == nil && info.IsDir() && links.linkedFolder(sourcePath) {
			err = errLinkedFolder
		} else if err == nil {
			err = links.unsearched()
		}
		if err != nil {
			lost := isLostLink(sourcePath, err)
			if fileEntry.Optional {
				if lost || !errors.Is(err, fs.ErrNotExist) {
					links.leave(filepath.Base(sourcePath), whyNot(sourcePath, err))
				}
				continue
			}
			if collectionFailureReason(err, stagingDir) == CaptureReasonUnsafeLocation {
				return collected, secretsExcluded, inModule(fmt.Errorf("%s: %w", sourcePath, err), sourcePath, fileEntry.Source)
			}
			if context != nil {
				if os.IsNotExist(err) {
					return collected, secretsExcluded, &requiredFileError{fmt.Errorf("missing required file at capture.files[%d].source (module: %s)", index, module.ID), err}
				}
				return collected, secretsExcluded, captureIsolation(module.ID, fmt.Sprintf("capture.files[%d].source", index), "path", fileEntry.Source, validationmode.ErrUnsafePath)
			}
			return collected, secretsExcluded, &requiredFileError{fmt.Errorf("missing required file: %s (module: %s)", fileEntry.Source, module.ID), err}
		}

		// Defense-in-depth: skip an oversized installer/executable even if the
		// module explicitly declared it (a config file is never a 10 MiB binary).
		if !info.IsDir() && isOversizedInstaller(sourcePath, info.Size()) {
			continue
		}

		// Ensure destination directory exists.
		destDir := filepath.Dir(destPath)
		if err := os.MkdirAll(destDir, 0755); err != nil {
			if context != nil {
				return collected, secretsExcluded, captureIsolation(module.ID, fmt.Sprintf("capture.files[%d].dest", index), "portable", fileEntry.Dest, validationmode.ErrUnsafePath)
			}
			return collected, secretsExcluded, fmt.Errorf("failed to create directory %s: %w", destDir, err)
		}

		judged, kind := takeFile, "file"
		if info.IsDir() {
			// Copy directory recursively, excluding secret files within.
			var files, n int
			kind = "directory"
			files, n, err = copyDirWithValidation(links, sourcePath, destPath, fileEntry.IncludeGlobs, context, module.ID, fmt.Sprintf("capture.files[%d].source", index), fileEntry.Source)
			secretsExcluded += n
			if err == nil && files > 0 && context == nil && module.IsSavedOn() {
				var removed int
				removed, err = links.leaveOutForWindows(destPath, sourcePath, "")
				files -= removed
			}
			if files == 0 {
				judged = leaveFile
				if emptyFolders != nil {
					emptyFolders[relativePath] = struct{}{}
				}
			}
		} else if judged, err = links.save("", sourcePath, destPath, nil); judged == withholdFile {
			secretsExcluded++
		}
		if err != nil {
			if context != nil {
				var isolation *CaptureIsolationError
				if errors.As(err, &isolation) {
					return collected, secretsExcluded, err
				}
				return collected, secretsExcluded, captureIsolation(module.ID, fmt.Sprintf("capture.files[%d].source", index), "path", fileEntry.Source, validationmode.ErrUnsafePath)
			}
			var unread *readError
			if fileEntry.Optional && errors.As(err, &unread) {
				if !errors.Is(err, errNothingRead) && !isGone(sourcePath) { // else each file has its own words
					links.leave(filepath.Base(sourcePath), whyNot(sourcePath, err))
				}
				continue
			}
			return collected, secretsExcluded, inModule(fmt.Errorf("failed to copy %s %s: %w", kind, sourcePath, err), sourcePath, fileEntry.Source)
		}
		if judged == takeFile {
			collected = append(collected, relativePath)
		}
	}

	return collected, secretsExcluded, nil
}

// CollectRegistryKeys exports Windows registry keys defined in module.Capture.RegistryKeys
// to stagingDir using reg.exe. Each key is exported as a .reg file.
// Returns the list of relative paths (under stagingDir) that were collected.
// On non-Windows platforms this is a no-op that returns nil.
func CollectRegistryKeys(module *modules.Module, stagingDir string) ([]string, error) {
	return CollectRegistryKeysWithValidation(module, stagingDir, nil)
}

// RegistryCollection is the outcome of one module's registry capture pass.
type RegistryCollection struct {
	// Paths are the portable payload paths written under configs/.
	Paths []string
	// Conflicts are entries skipped because the module's own secret
	// declaration contradicts them. A skipped entry is never exported or read.
	Conflicts []modules.RegistryCaptureConflict
	// SecretsExcluded counts secret keys and values filtered out of exports.
	SecretsExcluded int
	// Values are the named values read for capture.registryValues, present or
	// absent, in declaration order.
	Values []CapturedRegistryValue
	// Unreadable names the optional values that could not be read. They are
	// neither present nor absent, so capture records no data for them.
	Unreadable []CapturedRegistryValue
}

// CollectRegistryKeysWithValidation maps only the native reg export argument,
// then rewrites the disposable physical namespace back to semantic HKCU bytes
// before publication. A nil context is the established production path.
func CollectRegistryKeysWithValidation(module *modules.Module, stagingDir string, context *validationmode.Context) ([]string, error) {
	collection, err := collectRegistryKeyCapture(module, stagingDir, context)
	return collection.Paths, err
}

// collectRegistryKeyCapture exports each capture.registryKeys entry. An export
// whose subtree may hold a declared secret goes to a temporary file outside
// configs/, is filtered, and only then is written to its payload path. In
// production a contradictory entry, or an export that cannot be filtered, is
// skipped and reported; validation mode keeps failing closed.
func collectRegistryKeyCapture(module *modules.Module, stagingDir string, context *validationmode.Context) (RegistryCollection, error) {
	var collection RegistryCollection
	if context != nil {
		if err := validateRegistryCaptureBoundary(module); err != nil {
			return collection, registryCaptureBoundaryFailure(module, context, err)
		}
	}
	if registryHostOS != "windows" {
		return collection, nil
	}
	if module.Capture == nil || len(module.Capture.RegistryKeys) == 0 {
		return collection, nil
	}
	scope, conflicts := modules.ResolveRegistrySecretScope(module)
	skipped := make(map[string]struct{}, len(conflicts))
	for _, conflict := range conflicts {
		if strings.HasPrefix(conflict.Coordinate, "capture.registryKeys[") {
			skipped[conflict.Coordinate] = struct{}{}
			collection.Conflicts = append(collection.Conflicts, conflict)
		}
	}

	// Determine the module directory name (strip "apps." prefix if present).
	moduleDirName := module.ID
	if strings.HasPrefix(moduleDirName, "apps.") {
		moduleDirName = moduleDirName[5:]
	}

	for index, keyEntry := range module.Capture.RegistryKeys {
		coordinate := fmt.Sprintf("capture.registryKeys[%d].key", index)
		if _, conflict := skipped[coordinate]; conflict {
			continue
		}
		// reg.exe reads "/" as part of a key name, but the secret check reads it
		// as a separator, so the export opens the key that the check compared.
		exportKey := registryfile.CanonicalKey(keyEntry.Key)
		semanticKey := keyEntry.Key
		if context != nil {
			var err error
			semanticKey, err = validationmode.NormalizeHKCU(keyEntry.Key)
			if err != nil {
				return collection, captureIsolation(module.ID, coordinate, "registry", keyEntry.Key, err)
			}
			exportKey, err = context.MapHKCU(semanticKey)
			if err != nil {
				return collection, captureIsolation(module.ID, coordinate, "registry", keyEntry.Key, err)
			}
		}
		// Dest is relative to the configs/<module>/ staging area.
		destFileName := path.Base(catalogPath(keyEntry.Dest))
		relativePath := filepath.ToSlash(filepath.Join("configs", moduleDirName, destFileName))
		destPath := filepath.Join(stagingDir, filepath.FromSlash(relativePath))
		if context != nil {
			var err error
			destPath, err = resolveCapturePortable(context, module.ID, fmt.Sprintf("capture.registryKeys[%d].dest", index), stagingDir, relativePath)
			if err != nil {
				return collection, err
			}
		}

		// Ensure destination directory exists.
		destDir := filepath.Dir(destPath)
		if err := os.MkdirAll(destDir, 0755); err != nil {
			if context != nil {
				return collection, captureIsolation(module.ID, fmt.Sprintf("capture.registryKeys[%d].dest", index), "portable", keyEntry.Dest, validationmode.ErrUnsafePath)
			}
			return collection, fmt.Errorf("failed to create directory %s: %w", destDir, err)
		}

		filter := scope.Intersects(semanticKey)
		exportDestination := destPath
		cleanup := func() {}
		if context != nil || filter {
			// Production filtering stages the raw export in the work root, outside
			// configs/, so an export that cannot be filtered never reaches the
			// payload tree.
			temporaryParent := destDir
			if context == nil {
				temporaryParent = stagingDir
			}
			temporary, err := os.CreateTemp(temporaryParent, ".registry-export-*")
			if err != nil {
				if context != nil {
					return collection, captureIsolation(module.ID, fmt.Sprintf("capture.registryKeys[%d].dest", index), "portable", keyEntry.Dest, validationmode.ErrUnsafePath)
				}
				return collection, fmt.Errorf("failed to stage registry export for %s: %w", keyEntry.Key, err)
			}
			exportDestination = temporary.Name()
			if err := temporary.Close(); err != nil {
				_ = os.Remove(exportDestination)
				if context != nil {
					return collection, captureIsolation(module.ID, fmt.Sprintf("capture.registryKeys[%d].dest", index), "portable", keyEntry.Dest, validationmode.ErrUnsafePath)
				}
				return collection, fmt.Errorf("failed to stage registry export for %s: %w", keyEntry.Key, err)
			}
			cleanup = func() { _ = os.Remove(exportDestination) }
		}

		// Export via reg.exe only after semantic mapping and destination preflight.
		if err := runRegistryExport(exportKey, exportDestination); err != nil {
			cleanup()
			if keyEntry.Optional {
				continue
			}
			if context != nil {
				return collection, captureIsolation(module.ID, coordinate, "registry", keyEntry.Key, validationmode.ErrUnsafeRegistry)
			}
			return collection, fmt.Errorf("reg export failed for key %s: %w", keyEntry.Key, err)
		}
		if context != nil {
			raw, _, err := safepath.ReadRegularFile(exportDestination)
			if err != nil {
				cleanup()
				return collection, captureIsolation(module.ID, coordinate, "registry", keyEntry.Key, validationmode.ErrUnsafeRegistry)
			}
			rewritten, err := registryfile.RewriteSubtree(raw, exportKey, semanticKey)
			cleanup()
			if err != nil {
				return collection, captureIsolation(module.ID, coordinate, "registry", keyEntry.Key, validationmode.ErrUnsafeRegistry)
			}
			if filter {
				var report registryfile.FilterReport
				rewritten, report, err = registryfile.FilterSecrets(rewritten, semanticKey, scope)
				if err != nil {
					return collection, captureIsolation(module.ID, coordinate, "registry", keyEntry.Key, validationmode.ErrUnsafeRegistry)
				}
				collection.SecretsExcluded += report.Removed()
			}
			if err := os.WriteFile(destPath, rewritten, 0o644); err != nil {
				return collection, captureIsolation(module.ID, fmt.Sprintf("capture.registryKeys[%d].dest", index), "portable", keyEntry.Dest, validationmode.ErrUnsafePath)
			}
		} else if filter {
			raw, err := os.ReadFile(exportDestination)
			cleanup()
			if err != nil {
				return collection, fmt.Errorf("read registry export for %s: %w", keyEntry.Key, err)
			}
			filtered, report, err := registryfile.FilterSecrets(raw, keyEntry.Key, scope)
			if err != nil {
				collection.Conflicts = append(collection.Conflicts, modules.RegistryCaptureConflict{
					ModuleID: module.ID, Coordinate: coordinate, Authored: keyEntry.Key,
					Reason: "the registry export could not be checked for secrets",
				})
				continue
			}
			if err := os.WriteFile(destPath, filtered, 0o644); err != nil {
				return collection, fmt.Errorf("failed to write %s: %w", destPath, err)
			}
			collection.SecretsExcluded += report.Removed()
		}

		collection.Paths = append(collection.Paths, relativePath)
	}

	return collection, nil
}

type registrySecretBoundaryError struct {
	coordinate string
	authored   string
}

func (err *registrySecretBoundaryError) Error() string {
	return "registry secret boundary rejects capture"
}

func (err *registrySecretBoundaryError) Unwrap() error {
	return validationmode.ErrUnsafeRegistry
}

func validateRegistryCaptureBoundary(module *modules.Module) error {
	if module == nil {
		return nil
	}
	secrets, err := registryCaptureSecrets(module)
	if err != nil {
		return err
	}
	if module.Capture == nil {
		return nil
	}
	for index, capture := range module.Capture.RegistryKeys {
		key, err := normalizeRegistryCaptureKey(capture.Key)
		if err != nil {
			return &registrySecretBoundaryError{coordinate: fmt.Sprintf("capture.registryKeys[%d].key", index), authored: capture.Key}
		}
		// A secret below the captured key does not refuse it: the filter takes
		// that secret out of the export, as it does in production.
		for _, secret := range secrets {
			if registryKeyContains(secret, key) {
				return &registrySecretBoundaryError{coordinate: fmt.Sprintf("capture.registryKeys[%d].key", index), authored: capture.Key}
			}
		}
	}
	for index, capture := range module.Capture.RegistryValues {
		key, err := normalizeRegistryCaptureKey(capture.Key)
		if err != nil {
			return &registrySecretBoundaryError{coordinate: fmt.Sprintf("capture.registryValues[%d].key", index), authored: capture.Key}
		}
		for _, secret := range secrets {
			if registryKeyContains(secret, key) {
				return &registrySecretBoundaryError{coordinate: fmt.Sprintf("capture.registryValues[%d].key", index), authored: capture.Key}
			}
		}
	}
	// The checks above are the established validation-mode boundary. A
	// contradiction that only the value-level secret scope can see rejects the
	// capture too, so validation never captures an entry that production skips.
	if _, conflicts := modules.ResolveRegistrySecretScope(module); len(conflicts) > 0 {
		return &registrySecretBoundaryError{coordinate: conflicts[0].Coordinate, authored: conflicts[0].Authored}
	}
	return nil
}

func registryCaptureSecrets(module *modules.Module) ([]string, error) {
	if module == nil || module.Secrets == nil {
		return nil, nil
	}
	var secrets []string
	for _, declaration := range []struct {
		coordinate string
		values     []string
	}{
		{coordinate: "secrets.files", values: module.Secrets.Files},
		{coordinate: "secrets.registryKeys", values: module.Secrets.RegistryKeys},
	} {
		for index, authored := range declaration.values {
			kind, normalizedSecret := modules.ClassifySecretCoordinate(authored)
			coordinate := fmt.Sprintf("%s[%d]", declaration.coordinate, index)
			if kind == modules.SecretCoordinateFilesystem {
				continue
			}
			if kind == modules.SecretCoordinateRegistryInvalid {
				return nil, &registrySecretBoundaryError{coordinate: coordinate, authored: authored}
			}
			secrets = append(secrets, normalizedSecret)
		}
	}
	return secrets, nil
}

func normalizeRegistryCaptureKey(authored string) (string, error) {
	kind, normalized := modules.ClassifySecretCoordinate(authored)
	if kind != modules.SecretCoordinateRegistry {
		return "", validationmode.ErrUnsafeRegistry
	}
	return validationmode.NormalizeHKCU(normalized)
}

func registryCaptureBoundaryFailure(module *modules.Module, context *validationmode.Context, err error) error {
	if context == nil {
		return err
	}
	coordinate, authored := "capture.registry", ""
	var boundary *registrySecretBoundaryError
	if errors.As(err, &boundary) {
		coordinate, authored = boundary.coordinate, boundary.authored
	}
	moduleID := ""
	if module != nil {
		moduleID = module.ID
	}
	return captureIsolation(moduleID, coordinate, "registry", authored, validationmode.ErrUnsafeRegistry)
}

func preflightRegistryCaptureBoundaries(selected []*modules.Module, context *validationmode.Context) error {
	seen := make(map[*modules.Module]struct{}, len(selected))
	for _, module := range selected {
		if module == nil {
			continue
		}
		if _, duplicate := seen[module]; duplicate {
			continue
		}
		seen[module] = struct{}{}
		if err := validateRegistryCaptureBoundary(module); err != nil {
			return registryCaptureBoundaryFailure(module, context, err)
		}
	}
	return nil
}

func registryKeyContains(root, key string) bool {
	root, key = strings.ToLower(root), strings.ToLower(key)
	return root == key || strings.HasPrefix(key, root+`\`)
}

// CapturedRegistryValue is a single named value captured at value-level (its
// key, name, REG_* type, and string-form data) — the value-scoped analogue of a
// whole-key .reg export. Used to snapshot Windows OS-settings preferences.
type CapturedRegistryValue struct {
	Key       string `json:"key"`
	ValueName string `json:"valueName"`
	ValueType string `json:"valueType,omitempty"`
	Data      string `json:"data,omitempty"`
	// Existed reports whether the value was present at capture time.
	Existed bool `json:"existed"`
}

// CollectRegistryValues reads the specific named values declared in
// module.Capture.RegistryValues — value-level, NOT a whole-key export — and
// writes them as a single JSON snapshot (registry-values.json) under
// configs/<module>/. This is the capture half of the value-level Windows
// OS-settings tier; it never reads or rewrites co-resident unrelated values.
// Returns the list of relative paths (under stagingDir) that were written.
// On non-Windows platforms this is a no-op that returns nil.
func CollectRegistryValues(module *modules.Module, stagingDir string) ([]string, error) {
	return CollectRegistryValuesWithValidation(module, stagingDir, nil)
}

// CollectRegistryValuesWithValidation reads the mapped physical key but keeps
// the module-authored semantic key in registry-values.json.
func CollectRegistryValuesWithValidation(module *modules.Module, stagingDir string, context *validationmode.Context) ([]string, error) {
	collection, err := collectRegistryValueCapture(module, stagingDir, context)
	return collection.Paths, err
}

// collectRegistryValueCapture reads each capture.registryValues entry and
// writes registry-values.json only when at least one value exists, so a
// module with no value set on this PC captures nothing. In production a value
// that the module's own secrets contradict is skipped without being read.
func collectRegistryValueCapture(module *modules.Module, stagingDir string, context *validationmode.Context) (RegistryCollection, error) {
	var collection RegistryCollection
	if context != nil {
		if err := validateRegistryCaptureBoundary(module); err != nil {
			return collection, registryCaptureBoundaryFailure(module, context, err)
		}
	}
	if registryHostOS != "windows" {
		return collection, nil
	}
	if module.Capture == nil || len(module.Capture.RegistryValues) == 0 {
		return collection, nil
	}
	_, conflicts := modules.ResolveRegistrySecretScope(module)
	skipped := make(map[string]struct{}, len(conflicts))
	for _, conflict := range conflicts {
		if strings.HasPrefix(conflict.Coordinate, "capture.registryValues[") {
			skipped[conflict.Coordinate] = struct{}{}
			collection.Conflicts = append(collection.Conflicts, conflict)
		}
	}

	moduleDirName := module.ID
	if strings.HasPrefix(moduleDirName, "apps.") {
		moduleDirName = moduleDirName[5:]
	}

	present := false
	for index, ve := range module.Capture.RegistryValues {
		if _, conflict := skipped[fmt.Sprintf("capture.registryValues[%d]", index)]; conflict {
			continue
		}
		readKey := ve.Key
		if context != nil {
			semantic, err := validationmode.NormalizeHKCU(ve.Key)
			if err != nil {
				return RegistryCollection{}, captureIsolation(module.ID, fmt.Sprintf("capture.registryValues[%d].key", index), "registry", ve.Key, err)
			}
			readKey, err = context.MapHKCU(semantic)
			if err != nil {
				return RegistryCollection{}, captureIsolation(module.ID, fmt.Sprintf("capture.registryValues[%d].key", index), "registry", ve.Key, err)
			}
		}
		valType, data, ok, readErr := readRegistryNamedValue(readKey, ve.ValueName)
		if readErr != nil {
			if !ve.Optional {
				return RegistryCollection{}, fmt.Errorf("cannot read registry value %s\\%s (module: %s): %w", ve.Key, ve.ValueName, module.ID, readErr)
			}
			collection.Unreadable = append(collection.Unreadable, CapturedRegistryValue{Key: ve.Key, ValueName: ve.ValueName})
			continue
		}
		if !ok {
			if ve.Optional {
				collection.Values = append(collection.Values, CapturedRegistryValue{
					Key:       ve.Key,
					ValueName: ve.ValueName,
					Existed:   false,
				})
				continue
			}
			return RegistryCollection{}, &requiredFileError{fmt.Errorf("registry value not found: %s\\%s (module: %s)", ve.Key, ve.ValueName, module.ID), os.ErrNotExist}
		}
		present = true
		collection.Values = append(collection.Values, CapturedRegistryValue{
			Key:       ve.Key,
			ValueName: ve.ValueName,
			ValueType: valType,
			Data:      data,
			Existed:   true,
		})
	}

	if !present {
		return collection, nil
	}

	destPath := filepath.Join(stagingDir, "configs", moduleDirName, "registry-values.json")
	relativePath := filepath.ToSlash(filepath.Join("configs", moduleDirName, "registry-values.json"))
	if context != nil {
		var err error
		destPath, err = resolveCapturePortable(context, module.ID, "capture.registryValues", stagingDir, relativePath)
		if err != nil {
			return RegistryCollection{}, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		if context != nil {
			return RegistryCollection{}, captureIsolation(module.ID, "capture.registryValues", "portable", relativePath, validationmode.ErrUnsafePath)
		}
		return RegistryCollection{}, fmt.Errorf("failed to create directory %s: %w", filepath.Dir(destPath), err)
	}
	data, err := json.MarshalIndent(collection.Values, "", "  ")
	if err != nil {
		return RegistryCollection{}, fmt.Errorf("failed to marshal captured registry values: %w", err)
	}
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		if context != nil {
			return RegistryCollection{}, captureIsolation(module.ID, "capture.registryValues", "portable", relativePath, validationmode.ErrUnsafePath)
		}
		return RegistryCollection{}, fmt.Errorf("failed to write %s: %w", destPath, err)
	}

	collection.Paths = []string{relativePath}
	return collection, nil
}

// matchesExcludeGlobs checks if a path matches any of the exclude glob patterns.
func matchesExcludeGlobs(path string, excludeGlobs []string) bool {
	return excludedBelow("", path, excludeGlobs)
}

// excludedBelow reports whether a pattern leaves out relPath below the captured folder.
func excludedBelow(folder, relPath string, excludeGlobs []string) bool {
	for _, glob := range excludeGlobs {
		if matched, err := ConfigPathMatchesExcludeGlob(folder, relPath, glob); err == nil && matched {
			return true
		}
	}
	return false
}

// ConfigPathMatchesExcludeGlob is the one matcher for what a save, a restore
// and the validation leave out, with strict malformed-pattern reporting; the
// collector takes a malformed pattern as one that matches nothing. value is a
// path below folder, or a file that stands alone, without a folder.
//
// A pattern names one or more successive names, at any depth: it matches such a
// file or folder and all that lies below. ** between them stands for any number
// of folders. Letter case is ignored, as in the secrets matcher, because Windows
// file names keep the case that a person typed: Id.PFX is the same kind of file
// as id.pfx.
//
// A pattern can also begin with the last names of folder itself, one for one and
// without a wildcard. It then has to name something below folder: a folder above
// never decides alone.
func ConfigPathMatchesExcludeGlob(folder, value, glob string) (bool, error) {
	pattern, err := excludeNames(glob)
	if err != nil {
		return false, err
	}
	place := strings.Trim(strings.ToLower(catalogPath(value)), "/")
	if place == "" || place == "." {
		return false, nil
	}
	below := strings.Split(place, "/")
	if matchesAtAnyDepth(pattern, below) {
		return true, nil
	}
	if len(pattern) == 1 || strings.ContainsAny(pattern[0], "*?[") {
		return false, nil // it cannot begin above, and a long folder takes time to read
	}
	above := strings.Split(strings.Trim(strings.ToLower(catalogPath(folder)), "/"), "/")
	for count := 1; count < len(pattern) && count <= len(above) && !strings.ContainsAny(pattern[count-1], "*?["); count++ {
		if slices.Equal(pattern[:count], above[len(above)-count:]) && matchesSegments(append(slices.Clone(pattern[count:]), "**"), below) {
			return true, nil
		}
	}
	return false, nil
}

// excludeNames gives the names of an exclude pattern, one after the other.
func excludeNames(glob string) ([]string, error) {
	names, isFolder := strings.CutSuffix(strings.TrimPrefix(strings.ToLower(catalogPath(glob)), "**/"), "/**")
	names = strings.Trim(names, "/")
	if isFolder && names == "" {
		return nil, fmt.Errorf("exclude glob %q has no directory segment", glob)
	}
	pattern := strings.Split(names, "/")
	for _, segment := range pattern {
		if _, err := path.Match(segment, ""); err != nil {
			return nil, err
		}
	}
	return pattern, nil
}

// matchesAtAnyDepth reports whether pattern matches successive segments
// somewhere, or a folder above them.
func matchesAtAnyDepth(pattern, segments []string) bool {
	return matchesSegments(append(append([]string{"**"}, pattern...), "**"), segments)
}

// ConfigPathIncluded reports whether includeGlobs let the file at relPath below a
// captured folder travel. Without a list every file does. A pattern without a
// folder names a file at any depth. A pattern with a folder names the whole path
// below the captured folder, and ** in it stands for any number of folders. Case
// does not matter. A malformed pattern lets nothing travel.
func ConfigPathIncluded(relPath string, includeGlobs []string) bool {
	if len(includeGlobs) == 0 {
		return true
	}
	segments := strings.Split(strings.ToLower(catalogPath(relPath)), "/")
	for _, glob := range includeGlobs {
		pattern := strings.Split(strings.ToLower(catalogPath(glob)), "/")
		place := segments
		if len(pattern) == 1 {
			place = segments[len(segments)-1:]
		}
		if matchesSegments(pattern, place) {
			return true
		}
	}
	return false
}

// matchesSegments compares name by name, and "**" stands for any number of segments. Its work is at
// most the number of names times the number of segments.
func matchesSegments(pattern, segments []string) bool {
	at, retry := 0, 0 // the next name of pattern, and the next segment for the last "**"
	last := -1        // the place of that "**"
	for next := 0; next < len(segments); {
		if at < len(pattern) && pattern[at] == "**" {
			last, retry = at, next
			at++
			continue
		}
		if at < len(pattern) {
			if matched, err := path.Match(pattern[at], segments[next]); err == nil && matched {
				at++
				next++
				continue
			}
		}
		if last < 0 {
			return false
		}
		// The last "**" takes one more segment. An earlier one never needs to take more.
		retry++
		at, next = last+1, retry
	}
	for at < len(pattern) && pattern[at] == "**" {
		at++
	}
	return at == len(pattern)
}

// captureBloatDirs are directory names (matched case-insensitively, any depth)
// that are never legitimate config — downloaded-update/installer staging,
// caches, and crash dumps. Every module inherits these as a defense-in-depth
// baseline (on top of its own excludeGlobs) so a single misconfigured module
// can't silently bloat the backup and burn the user's quota (cf. the PowerToys
// `Updates/` installer leak that made a capture ~283× larger than it should be).
var captureBloatDirs = map[string]bool{
	"updates":       true,
	"installer":     true,
	"setup":         true,
	"cache":         true,
	"gpucache":      true,
	"code cache":    true,
	"shadercache":   true,
	"crashpad":      true,
	"crash reports": true,
	"temp":          true,
	"logs":          true,
}

// repositoryDirs hold the history and the settings of a version control system.
// The address of a server in these settings can hold a token, so no capture and
// no export copies them.
var repositoryDirs = map[string]bool{".git": true, ".hg": true, ".svn": true}

// InRepositoryDir reports whether a segment of relPath names a repository
// folder. A linked worktree has a file of that name.
func InRepositoryDir(relPath string) bool {
	for _, segment := range strings.Split(catalogPath(relPath), "/") {
		if repositoryDirs[strings.ToLower(segment)] {
			return true
		}
	}
	return false
}

// captureBloatBinaryExts are installer/executable extensions that are never
// config. Files with these extensions are skipped above captureBloatBinaryMaxBytes.
var captureBloatBinaryExts = map[string]bool{
	".exe":  true,
	".msi":  true,
	".msix": true,
	".appx": true,
	".dmg":  true,
	".pkg":  true,
}

// captureBloatBinaryMaxBytes is the size over which an installer/executable is
// treated as bloat and skipped. A small bundled helper binary still rides along.
const captureBloatBinaryMaxBytes = 10 * 1024 * 1024 // 10 MiB

// isBloatDirSegment reports whether any segment of relPath is a known bloat
// directory or a repository folder (case-insensitive). relPath is relative to the captured source root,
// so only dirs WITHIN a recursively-captured subtree are matched — never a
// coincidentally-named ancestor of the source itself.
func isBloatDirSegment(relPath string) bool {
	for _, seg := range strings.Split(catalogPath(relPath), "/") {
		if captureBloatDirs[strings.ToLower(seg)] {
			return true
		}
	}
	return InRepositoryDir(relPath)
}

// isOversizedInstaller reports whether path is an installer/executable larger
// than captureBloatBinaryMaxBytes — defense-in-depth against a bloated binary
// that escapes the directory baseline (e.g. a stray installer in an app root).
func isOversizedInstaller(path string, size int64) bool {
	return captureBloatBinaryExts[strings.ToLower(filepath.Ext(path))] &&
		size > captureBloatBinaryMaxBytes
}

// isGone reports whether the name path is there no more, not even as a link.
func isGone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// errNothingRead is the failure of a captured folder of which no file could be read.
var errNothingRead = errors.New("none of its files can be read")

// save copies the captured file at path to dst when the module lets it travel. The copy is made
// from the very file that open judged.
func (l *linkedSettings) save(root, path, dst string, include []string) (verdict, error) {
	in, judged, err := l.open(root, path, include)
	if err != nil {
		return leaveFile, &readError{err}
	} else if judged != takeFile {
		return judged, nil
	}
	defer in.Close()
	if len(l.keptOnly.omits(root, path)) > 0 {
		return noteKeptFile, nil
	}
	if err := copySettings(in, dst); err != nil {
		return leaveFile, err
	}
	return takeFile, nil
}

// copySettings copies the open and judged file in to dst. A failure to read in is a readError.
func copySettings(in io.Reader, dst string) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	source := &settingsReader{file: in}
	_, err = safepath.Copy(out, source)
	if closed := out.Close(); err == nil {
		err = closed
	}
	if err != nil {
		_ = os.Remove(dst) // half a file is no setting
	}
	if source.failed != nil {
		return &readError{source.failed}
	}
	return err
}

// settingsReader keeps apart what fails at the settings and what fails at the save.
type settingsReader struct {
	file   io.Reader
	failed error
}

func (r *settingsReader) Read(p []byte) (int, error) {
	n, err := r.file.Read(p)
	if err != nil && err != io.EOF {
		r.failed = err
	}
	return n, err
}

// copyDir recursively copies a directory, respecting excludeGlobs and the
// module's secrets.files patterns. Returns the number of entries skipped
// because they matched a secrets pattern.
func copyDir(src, dst string, excludeGlobs, secretsFiles []string) (int, error) {
	resolvedSecrets, err := expandSecretPatterns(secretsFiles, modules.ConfigInstance{})
	if err != nil {
		return 0, err
	}
	links := newLinkedSettings(resolvedSecrets, excludeGlobs, false, nil)
	links.captures(src, nil)
	_, withheld, err := copyDirWithValidation(links, src, dst, nil, nil, "", "", "")
	return withheld, err
}

// filesInTurn bounds the files that a walk hands on together. It keeps the memory small in a folder of very
// many files, and the time short between the look at a name and the opening of the file.
const filesInTurn = 256

// walkedFile is a file that a walk found in a captured folder, and what came of saving it.
type walkedFile struct {
	path, relPath   string
	isLink          bool
	withheld, words int // of what the walk itself passed before this file
	judged          verdict
	unread          string // why it could not be read
	err             error
}

// copyDirWithValidation copies what the module lets travel. A file or folder below src that
// cannot be read stays out by its name; only when no file is left does an unreadable file fail the folder.
// It returns the number of files copied and the number withheld.
//
// The walk decides which names it takes, and the files are then judged and copied side by side. What the
// save says about them is put together in the order of the walk.
func copyDirWithValidation(links *linkedSettings, src, dst string, includeGlobs []string, context *validationmode.Context, moduleID, coordinate, authored string) (int, int, error) {
	// Remove existing destination to prevent nesting (matches PS behaviour).
	if _, err := os.Stat(dst); err == nil {
		if err := os.RemoveAll(dst); err != nil {
			return 0, 0, err
		}
	}

	secretsExcluded, held, files := 0, 0, 0 // held are the withheld ones of files that were opened
	unread := false
	var found []walkedFile
	saveFound := func() error {
		turn := found
		found = found[:0]
		safepath.SideBySide(filesAtOnce(context), len(turn), func(i int) bool {
			file := &turn[i]
			file.judged, file.err = links.save(src, file.path, filepath.Join(dst, file.relPath), includeGlobs)
			var read *readError
			switch {
			case file.err == nil || context != nil:
			case isGone(file.path):
				file.judged, file.err = goneFile, nil
			case errors.As(file.err, &read):
				file.unread, file.err = whyNot(file.path, file.err), nil
			}
			return file.err == nil
		})
		said := 0
		leave := func(file walkedFile, why string) {
			links.leaveAt(file.words+said, belowName(src, file.relPath), why)
			said++
		}
		for _, file := range turn {
			switch {
			case file.err != nil:
				secretsExcluded = file.withheld // the walk went on after this file
				return file.err
			case file.unread != "":
				leave(file, file.unread)
				unread = true
			case file.judged == withholdFile:
				held++
			case file.judged == takeFile:
				files++
			case file.judged == omitKeptFile:
				// A choice to leave out a kept file is reported in keptOnly.
			case file.judged == noteKeptFile:
				links.keptOnly.omitFile(src, file.path)
			case file.judged == leaveFile && file.isLink && len(includeGlobs) > 0 && !isBloatDirSegment(file.relPath):
				leave(file, whyOtherName) // the name of the link itself is one of those
			}
		}
		return nil
	}
	place, err := safepath.PlaceOf(src)
	behindLink := !links.off && (err != nil || place != filepath.Clean(src))
	err = filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if context != nil {
				return err
			} else if path == src {
				return &readError{err}
			}
			relPath, _ := filepath.Rel(src, path)
			switch {
			case errors.Is(err, fs.ErrNotExist):
			case links.secrets.match(path) || links.secret(path):
				secretsExcluded++
			case excludedBelow(src, relPath, links.excludes) || isBloatDirSegment(relPath):
			default:
				links.leave(belowName(src, relPath), whyUnreadable)
				unread = true
			}
			return nil
		}
		if context != nil {
			if validationErr := context.ValidateSandboxPath(filepath.Clean(path)); validationErr != nil {
				return captureIsolation(moduleID, coordinate, "path", authored, validationErr)
			}
			if isLinkOrReparse(info) {
				return captureIsolation(moduleID, coordinate, "path", authored, validationmode.ErrUnsafePath)
			}
		}

		// Secret files/dirs declared in the module's secrets block are never bundled.
		isLink := !info.IsDir() && !info.Mode().IsRegular()
		if links.secrets.match(path) || (isLink || behindLink && info.IsDir()) && links.secret(path) {
			secretsExcluded++
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		// Exclusions are scoped to descendants of the declared directory, not
		// absolute host ancestors outside that capture entry.
		if excludedBelow(src, relPath, links.excludes) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Defense-in-depth: never bundle known bloat dirs (caches, update/installer
		// staging, crash dumps) or oversized installers, regardless of module config.
		if isBloatDirSegment(relPath) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isLink && links.unfollowed(src, path, includeGlobs) {
			return nil
		}
		if !info.IsDir() && (isOversizedInstaller(path, info.Size()) || !ConfigPathIncluded(relPath, includeGlobs)) {
			return nil
		}

		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, relPath), 0755)
		}

		found = append(found, walkedFile{path: path, relPath: relPath, isLink: isLink, withheld: secretsExcluded, words: links.words()})
		if context == nil && len(found) < filesInTurn {
			return nil
		}
		return saveFound() // a validation run checks each path right before the file is opened
	})
	if failed := saveFound(); failed != nil {
		err = failed // the walk found these files before it ended
	}
	secretsExcluded += held
	if err == nil && files == 0 {
		err = os.RemoveAll(dst)
		if err == nil && unread {
			err = &readError{errNothingRead}
		}
	}
	return files, secretsExcluded, err
}

// expandPath expands %VAR% / $VAR environment variables and a leading ~ in a path.
func expandPath(p string) string {
	return inHome(config.ExpandVariables(p))
}

// sourceHere gives the place of a captured file on this computer. An engine coordinate, such as
// ${xdg.config}, follows the folders of the person.
func sourceHere(authored string) string {
	if !config.IsEngineCoordinatePath(authored) {
		return expandPath(authored)
	}
	if place, err := config.ResolveHostEnginePath(authored); err == nil {
		return place
	}
	return expandPath(modules.TargetPlace(authored))
}

// inHome puts the home folder for a leading ~ of an expanded path.
func inHome(s string) string {
	if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "~\\") {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, s[2:])
		}
	}
	return s
}

// CapturePathMatchesSecrets applies the same production secret matcher used by
// direct capture declarations without granting filesystem authority.
func CapturePathMatchesSecrets(filePath string, patterns []string) bool {
	return matchesSecrets(expandPath(filePath), filesystemSecretPatterns(patterns))
}

func catalogPath(value string) string {
	return strings.ReplaceAll(value, `\`, "/")
}

func filesystemSecretPatterns(patterns []string) []string {
	filtered := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		if kind, _ := modules.ClassifySecretCoordinate(pattern); kind == modules.SecretCoordinateFilesystem {
			filtered = append(filtered, pattern)
		}
	}
	return filtered
}

// containsOrdered reports whether target contains each trimmed, non-empty part
// in order — used to evaluate "**"-separated secret patterns.
func containsOrdered(target string, parts []string) bool {
	idx := 0
	for _, part := range parts {
		part = strings.Trim(part, "/")
		if part == "" {
			continue
		}
		j := strings.Index(target[idx:], part)
		if j < 0 {
			return false
		}
		idx += j + len(part)
	}
	return true
}
