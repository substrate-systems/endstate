// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configtarget"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// Why some or all settings of a module were not saved. The codes are public
// (`configModules[].reason`); docs/contracts/cli-json-contract.md defines them.
const (
	CaptureReasonNotFound            = "not_found"
	CaptureReasonRequiredFileMissing = "required_file_missing"
	CaptureReasonNotReadable         = "not_readable"
	CaptureReasonUnsafeLocation      = "unsafe_location"
	CaptureReasonTooLarge            = "too_large"
	CaptureReasonVersionNotSupported = "version_not_supported"
	CaptureReasonTwoCopies           = "two_copies"
	CaptureReasonBuildNotSupported   = "build_not_supported"
	CaptureReasonNotSupported        = "not_supported"
	CaptureReasonWithheld            = "withheld"
	CaptureReasonNoRestore           = "no_restore"
	CaptureReasonAccountBound        = "account_bound"
	CaptureReasonDuplicateSettings   = "duplicate_settings"
	CaptureReasonFailed              = "failed"
)

// registryValuesFile is the saved list of a module's named registry values.
const registryValuesFile = "registry-values.json"

// requiredFileError is the failure of a required setting that capture did not
// get, with the message of the collector and the cause beside it.
type requiredFileError struct{ message, cause error }

func (e *requiredFileError) Error() string { return e.message.Error() }
func (e *requiredFileError) Unwrap() error { return e.cause }

// collectionFailureReason names why a module's files or registry entries were
// not collected. An error below workRoot is about Endstate's own copy, never
// about the settings.
func collectionFailureReason(err error, workRoot string) string {
	var required *requiredFileError
	if errors.As(err, &required) && errors.Is(required.cause, fs.ErrNotExist) {
		return CaptureReasonRequiredFileMissing
	}
	var unsearched *unsearchedError
	if errors.As(err, &unsearched) || errors.Is(err, errLinkedFolder) || errors.Is(err, errConnection) || errors.Is(err, errUnknownFile) {
		return CaptureReasonUnsafeLocation
	}
	var variable *secretVariableError
	if errors.As(err, &variable) {
		return CaptureReasonFailed
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && strings.HasPrefix(pathErr.Path, workRoot) {
		return CaptureReasonFailed
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return CaptureReasonFailed
	}
	return CaptureReasonNotReadable
}

// registryLossReason names the registry settings that a module lost, or returns
// "" when it lost none.
func registryLossReason(workRoot string, keysErr, valuesErr error, unreadable []CapturedRegistryValue, private []modules.RegistryCaptureConflict) string {
	switch {
	case valuesErr != nil:
		return collectionFailureReason(valuesErr, workRoot)
	case keysErr != nil:
		return collectionFailureReason(keysErr, workRoot)
	case len(unreadable) > 0:
		return CaptureReasonNotReadable
	case len(private) > 0:
		return CaptureReasonWithheld
	}
	return ""
}

// markByHand lists, for each saved module, the paths that nothing in the
// finished bundle restores. restores are the entries as written to the bundle.
// Settings saved as a config set are restored by that set, so only the plain
// modules can have such paths.
func (legacy *legacyCaptureCollection) markByHand(plans []ConfigSetCapturePlan, restores []manifest.RestoreEntry) {
	byID := make(map[string]stagedLegacyRestores, len(legacy.stages))
	for _, stage := range legacy.stages {
		byID[stage.mod.ID] = stage
	}
	for index := range legacy.modules {
		result := &legacy.modules[index]
		stage, captured := byID[result.ModuleID]
		if !captured {
			continue
		}
		for _, saved := range slices.Compact(slices.Clone(result.Paths)) {
			if restoreReads(restores, saved) || valuesAreRestored(restores, stage, saved) || placeIsRestored(restores, plans, stage, saved) {
				continue
			}
			result.ByHand = append(result.ByHand, saved)
		}
	}
}

// restoreReads reports whether a restore entry reads a saved path or its folder.
func restoreReads(restores []manifest.RestoreEntry, saved string) bool {
	for _, entry := range restores {
		if entry.Source == "" || entry.Type == "delete-glob" {
			continue
		}
		if source := path.Clean(filepath.ToSlash(entry.Source)); saved == source || strings.HasPrefix(saved, source+"/") {
			return true
		}
	}
	return false
}

// valuesAreRestored reports whether the registry entries of the bundle carry
// every value that a module's saved list of registry values holds.
func valuesAreRestored(restores []manifest.RestoreEntry, stage stagedLegacyRestores, saved string) bool {
	if saved != path.Join("configs", stage.layoutID, registryValuesFile) {
		return false
	}
	for _, value := range stage.values {
		if !value.Existed {
			continue
		}
		carried := false
		for _, entry := range restores {
			carried = carried || entry.Type == "registry-set" &&
				registryfile.SameKey(entry.Key, value.Key) && registryfile.SameValueName(entry.ValueName, value.ValueName)
		}
		if !carried {
			return false
		}
	}
	return true
}

// placeIsRestored reports whether another saved module restores the place that
// a file was saved from, or the place that this module would restore it to.
func placeIsRestored(restores []manifest.RestoreEntry, plans []ConfigSetCapturePlan, stage stagedLegacyRestores, saved string) bool {
	var places []string
	leaf := path.Base(saved)
	if stage.mod.Capture != nil {
		for _, file := range stage.mod.Capture.Files {
			if path.Base(catalogPath(file.Dest)) == leaf {
				places = append(places, canonicalPlace(file.Source, modules.ConfigInstance{}))
			}
		}
	}
	for _, restore := range stage.mod.Restore {
		if path.Clean(rewriteSourcePath(restore.Source, stage.layoutID)) == saved {
			places = append(places, canonicalPlace(restore.Target, modules.ConfigInstance{}))
		}
	}
	covered := func(target string) bool {
		for _, place := range places {
			if target != "" && place != "" && (place == target || strings.HasPrefix(place, strings.TrimSuffix(target, "/")+"/")) {
				return true
			}
		}
		return false
	}
	for _, entry := range restores {
		if entry.FromModule != stage.mod.ID && writesFiles(entry.Type) && covered(canonicalPlace(entry.Target, modules.ConfigInstance{})) {
			return true
		}
	}
	for _, plan := range plans {
		for _, restore := range plan.Generation.Restore {
			if writesFiles(restore.Type) && covered(canonicalPlace(restore.Target, plan.Instance)) {
				return true
			}
		}
	}
	return false
}

func writesFiles(restoreType string) bool {
	switch restoreType {
	case "copy", "merge-json", "merge-ini", "append":
		return true
	}
	return false
}

func canonicalPlace(authored string, instance modules.ConfigInstance) string {
	expanded, err := modules.ExpandInstancePath(authored, instance, modules.HostPath)
	if err != nil {
		return ""
	}
	return configtarget.CanonicalFilesystem(expanded)
}
