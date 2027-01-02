// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

// Package restore implements restore strategies (copy, merge-json, merge-ini,
// append, delete-glob), backup creation, journaling, and revert for the
// Endstate Go engine.
package restore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// RestoreAction describes a single restore operation to execute.
//
// For the value-level registry-set restore type, Source/Target are unused; the
// operation is fully described by Key, ValueName, ValueType, and Data.
type RestoreAction struct {
	Type     string   `json:"type"`
	Source   string   `json:"source"`
	Target   string   `json:"target"`
	Pattern  string   `json:"pattern,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Backup   bool     `json:"backup"`
	Optional bool     `json:"optional"`
	Exclude  []string `json:"exclude,omitempty"`
	// Files are the only paths below the source of a folder that the entry writes, with "/".
	// Without it the entry writes all that Exclude leaves.
	Files      map[string]bool `json:"-"`
	ID         string          `json:"id"`
	FromModule string          `json:"fromModule,omitempty"`

	// registry-set fields (value-level Windows OS-settings ops). Key is an HKCU
	// key path; ValueName/ValueType/Data describe the single named value to set.
	Key       string `json:"key,omitempty"`
	ValueName string `json:"valueName,omitempty"`
	ValueType string `json:"valueType,omitempty"`
	Data      string `json:"data,omitempty"`

	// LeaveOut are the keys that a registry-import does not write.
	LeaveOut []manifest.RegistryKeyLeftOut `json:"-"`

	// TargetExpanded and AsSaved are those of manifest.RestoreEntry.
	TargetExpanded bool                         `json:"-"`
	AsSaved        func([]byte) ([]byte, error) `json:"-"`
}

// expandedTarget gives the target with its variables expanded.
func (a RestoreAction) expandedTarget() string {
	if a.TargetExpanded {
		return a.Target
	}
	return expandPath(a.Target)
}

// requiredSourceMissingMessage is the failure message for a required restore
// input that the saved setup does not include. The result's Source field
// carries the path, so the message stays plain enough to show to a user.
const requiredSourceMissingMessage = "The saved setup does not include this required file."

// RestoreResult records the outcome of a single restore action.
type RestoreResult struct {
	ID                  string   `json:"id"`
	Source              string   `json:"source"`
	Target              string   `json:"target"`
	Status              string   `json:"status"`           // restored, skipped_up_to_date, skipped_missing_source, failed
	Reason              string   `json:"reason,omitempty"` // ReasonNetworkPathNotChecked, target_collision, linked_app_protected or empty
	BackupPath          string   `json:"backupPath,omitempty"`
	BackupCreated       bool     `json:"backupCreated"`
	TargetExistedBefore bool     `json:"targetExistedBefore"`
	Error               string   `json:"error,omitempty"`
	Warnings            []string `json:"warnings,omitempty"`
	RestoreType         string   `json:"restoreType,omitempty"`
	CaptureID           string   `json:"captureId,omitempty"`
	ConfigSetID         string   `json:"configSetId,omitempty"`
	TargetInstanceID    string   `json:"targetInstanceId,omitempty"`
	SourceGeneration    string   `json:"sourceGeneration,omitempty"`
	TargetGeneration    string   `json:"targetGeneration,omitempty"`
	// Label is the entry's authored reason, a plain description of what the
	// item restores. It is empty when the entry declares none.
	Label string `json:"label,omitempty"`
	// RegistryKey and RegistryValueName name a registry-set target as two
	// parts. Target joins them for display, but a value name may itself hold a
	// backslash, so only the parts identify the value. They stay off the wire.
	RegistryKey       string `json:"-"`
	RegistryValueName string `json:"-"`
	// Record is the number of the record that was published before the write, or 0.
	Record int `json:"-"`
	// Untouched says that the entry failed, and that its target still is
	// as it was before, so there is nothing to undo.
	Untouched bool `json:"-"`
	// recorded says that the entry was ready to write its target, so TargetExistedBefore
	// says what the write replaced.
	recorded bool
}

// RestoreOptions holds configuration for a restore run.
type RestoreOptions struct {
	DryRun      bool
	BackupDir   string
	ManifestDir string
	// Unpacked says that ManifestDir is the folder where the run unpacked an archive. A result then
	// names a file below it as the setup does.
	Unpacked          bool
	ExportRoot        string
	RunID             string
	ValidationContext *validationmode.Context
	// Recorder keeps what is needed to undo a write before the write. Without one, a restore
	// that stops early cannot be undone.
	Recorder EntryRecorder
}

// ActionDescriptor resolves the stable event identity and concrete paths for
// one restore action without mutating the target.
type ActionDescriptor struct {
	ID            string
	Source        string
	Target        string
	RestoreType   string
	TargetExisted bool
	Label         string
	// TargetUnchecked says that a preview did not look at the target, because
	// it is on a network share.
	TargetUnchecked bool
}

// ReasonNetworkPathNotChecked says that a plan or a preview did not look at a
// path, because it is on a network share.
const ReasonNetworkPathNotChecked = "network_path_not_checked"

// previewLeavesSource reports whether a preview does not look at the source, because it
// leads to a network share from one of dirs. A preview contacts no server. An error says
// that a link on the way cannot be followed, so the preview cannot tell what a restore reads.
func previewLeavesSource(source string, dirs []string, opts RestoreOptions) (bool, error) {
	if !opts.DryRun || opts.ValidationContext != nil || source == "" {
		return false, nil
	}
	return expandedOnShare(expandPath(source), dirs)
}

// expandedOnShare looks for an expanded source on a network share, from one of dirs.
func expandedOnShare(source string, dirs []string) (bool, error) {
	if filepath.IsAbs(source) || len(dirs) == 0 {
		dirs = []string{""}
	}
	for _, dir := range dirs {
		if share, err := safepath.LeadsToShare(dir, source); err != nil || share != "" {
			return err == nil, err
		}
	}
	return false, nil
}

// PreviewLeavesTarget reports whether a preview leaves the target of action on its network share, so
// whoever compares that target takes its text.
func PreviewLeavesTarget(action RestoreAction, opts RestoreOptions) bool {
	return previewLeavesTarget(action, opts)
}

// previewLeavesTarget is previewLeavesSource for the target. A restore refuses a target
// behind a link, and finds that out before it looks behind the link, so the text decides.
func previewLeavesTarget(action RestoreAction, opts RestoreOptions) bool {
	return opts.DryRun && opts.ValidationContext == nil && safepath.NetworkShare(action.expandedTarget()) != ""
}

// sourceDirs gives the folders that hold a relative source, in the order of resolveSource.
func sourceDirs(opts RestoreOptions) []string {
	return slices.DeleteFunc([]string{opts.ExportRoot, opts.ManifestDir}, func(dir string) bool { return dir == "" })
}

// DescribeTarget returns the target that a restore of action writes. It expands
// the path as RunRestore does and looks nothing up.
func DescribeTarget(action RestoreAction) string {
	switch action.Type {
	case "registry-set":
		return registrySetTarget(action)
	case "registry-import":
		return action.Target
	default:
		return resolveTarget(action)
	}
}

// DescribeAction performs the same path resolution used by RunRestore so a
// caller can emit an in-progress transition before the action mutates state.
func DescribeAction(action RestoreAction, opts RestoreOptions) ActionDescriptor {
	restoreType := action.Type
	if restoreType == "" {
		restoreType = "copy"
	}
	descriptor := ActionDescriptor{ID: generateID(action), RestoreType: restoreType, Label: action.Reason}
	if opts.ValidationContext != nil {
		descriptor.Source = action.Source
		if restoreType == "registry-set" {
			descriptor.Target = registrySetTarget(action)
		} else {
			descriptor.Target = action.Target
		}
		if restoreType == "registry-import" {
			descriptor.TargetExisted = describeValidationRegistryImportTargetExists(opts.ValidationContext, action)
			return descriptor
		}
		if restoreType == "registry-set" {
			return descriptor
		}
		physical, err := legacyValidationBoundary{context: opts.ValidationContext}.resolveHost(action)
		if err == nil {
			_, statErr := (legacyValidationBoundary{context: opts.ValidationContext}).stat("describe-target-stat", physical)
			descriptor.TargetExisted = statErr == nil
		}
		return descriptor
	}
	descriptor.Target = DescribeTarget(action)
	switch restoreType {
	case "registry-set":
		descriptor.TargetExisted = describeRegistryTargetExists(action)
		return descriptor
	case "registry-import":
		descriptor.Source = opts.named(resolveSource(action.Source, opts), action)
		descriptor.TargetExisted = describeRegistryTargetExists(action)
		return descriptor
	case "delete-glob": // has no source
	default:
		descriptor.Source = opts.named(resolveSource(action.Source, opts), action)
	}
	if descriptor.TargetUnchecked = previewLeavesTarget(action, opts); descriptor.TargetUnchecked {
		return descriptor
	}
	if opts.DryRun {
		if share, err := safepath.LeadsToShare("", descriptor.Target); err != nil || share != "" {
			return descriptor
		}
	}
	_, err := os.Stat(descriptor.Target)
	descriptor.TargetExisted = err == nil
	return descriptor
}

// sensitiveSegments are path segments that trigger a warning when detected in
// restore target paths. Matches the PowerShell $script:SensitivePathSegments.
var sensitiveSegments = []string{
	".ssh",
	".aws",
	".azure",
	".gnupg",
	".gpg",
	"credentials",
	"secrets",
	"tokens",
	".kube",
	".docker",
	"id_rsa",
	"id_ed25519",
	"id_ecdsa",
}

// CheckSensitivePath returns warnings if path contains any sensitive segments.
func CheckSensitivePath(path string) []string {
	normalized := strings.ToLower(filepath.ToSlash(path))
	var warnings []string
	for _, seg := range sensitiveSegments {
		if strings.Contains(normalized, strings.ToLower(seg)) {
			warnings = append(warnings, fmt.Sprintf("Path contains sensitive segment '%s': %s", seg, path))
		}
	}
	return warnings
}

func expandPath(p string) string { return config.ExpandPath(p) }

// InSetup is path as a setup in an archive names it, when path is in the folder where the run unpacked it.
func (opts RestoreOptions) InSetup(path string) (string, bool) {
	if !opts.Unpacked || !filepath.IsAbs(path) {
		return path, false
	}
	relative, err := filepath.Rel(opts.ManifestDir, path)
	if err != nil || !filepath.IsLocal(relative) {
		return path, false
	}
	return filepath.ToSlash(relative), true
}

// named is path, or the source of the entry when path is that source in an unpacked archive.
func (opts RestoreOptions) named(path string, entry RestoreAction) string {
	if _, inSetup := opts.InSetup(path); inSetup {
		return entry.Source
	}
	return path
}

// resolveSource resolves the source path, trying ExportRoot first (Model B),
// then falling back to ManifestDir.
func resolveSource(source string, opts RestoreOptions) string {
	expanded := expandPath(source)

	// If the expanded path is already absolute, use it directly.
	if filepath.IsAbs(expanded) {
		return filepath.Clean(expanded)
	}

	// Model B: try ExportRoot first when set.
	if opts.ExportRoot != "" {
		candidate := filepath.Join(opts.ExportRoot, expanded)
		candidate = filepath.Clean(candidate)
		if opts.DryRun && opts.ValidationContext == nil && expanded != "" {
			if leaves, err := expandedOnShare(expanded, []string{opts.ExportRoot}); leaves || err != nil {
				return candidate
			}
		}
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}

	// Fallback to ManifestDir.
	if opts.ManifestDir != "" {
		candidate := filepath.Join(opts.ManifestDir, expanded)
		return filepath.Clean(candidate)
	}

	return filepath.Clean(expanded)
}

// resolveTarget resolves the target path by expanding environment variables.
// If the result is not absolute, it is resolved relative to the current
// working directory.
func resolveTarget(action RestoreAction) string {
	expanded := action.expandedTarget()
	if filepath.IsAbs(expanded) {
		return filepath.Clean(expanded)
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return filepath.Clean(expanded)
	}
	return abs
}

// systemd writes a character of a unit name as \x2d.
var unitEscape = regexp.MustCompile(`\\x[0-9a-f]{2}`)

// foreignTarget is an error for an entry with files whose target is no place on this computer: a
// variable stays in it or has no value, or it has the separators of Windows on another system.
// Such a target would be a new name in the current folder, or a place that nobody named. So is
// every other target that is not absolute at the end.
func foreignTarget(entry RestoreAction) error {
	expanded := entry.expandedTarget()
	if strings.HasPrefix(entry.Type, "registry-") {
		return nil
	}
	if !entry.TargetExpanded { // else it is a path that the engine found, and each character in it is meant
		if err := foreignTargetOn(runtime.GOOS, entry.Type, entry.Target, expanded); err != nil {
			return err
		}
	}
	if !filepath.IsAbs(expanded) {
		return errors.New(`not restored, because "` + entry.Target + `" is no full path on this computer`)
	}
	return nil
}

// foreignTargetOn judges the target as the setup has it, because the value of a variable or the
// home folder can hold each of these characters. expanded says only which variables stayed.
func foreignTargetOn(goos, kind, authored, expanded string) error {
	if strings.HasPrefix(kind, "registry-") {
		return nil
	}
	foreign := goos != "windows" && strings.Contains(unitEscape.ReplaceAllString(authored, ""), `\`)
	for _, name := range modules.WindowsVariables(authored) {
		foreign = foreign || strings.Contains(expanded, "%"+name+"%")
	}
	config.Expand(authored, func(name string) string {
		foreign = foreign || os.Getenv(name) == ""
		return ""
	})
	if !foreign {
		return nil
	}
	return errors.New(`not restored, because "` + authored + `" is no place on this computer: it has the form of another system, or a variable that is not set here`)
}

// generateID creates a deterministic ID for a restore action when one is not
// provided, matching the PowerShell Get-RestoreActionId pattern.
func generateID(action RestoreAction) string {
	if action.ID != "" {
		return action.ID
	}
	t := action.Type
	if t == "" {
		t = "copy"
	}
	if t == "delete-glob" {
		return fmt.Sprintf("delete-glob:%s/%s", filepath.ToSlash(action.Target), action.Pattern)
	}
	if t == "registry-set" {
		return fmt.Sprintf("registry-set:%s\\%s", action.Key, action.ValueName)
	}
	return fmt.Sprintf("%s:%s->%s", t, filepath.ToSlash(action.Source), filepath.ToSlash(action.Target))
}

// RunRestore iterates over restore entries, dispatches each to the correct
// strategy by Type field, and collects RestoreResult structs. emitter is
// optional (nil is a no-op); when provided, item events are emitted for each
// restore action as it completes.
func RunRestore(entries []RestoreAction, opts RestoreOptions, emitter *events.Emitter) ([]RestoreResult, error) {
	var results []RestoreResult

	for _, entry := range entries {
		strategyType := entry.Type
		if strategyType == "" {
			strategyType = "copy"
		}
		id := generateID(entry)
		boundary := legacyValidationBoundary{context: opts.ValidationContext, backupDir: opts.BackupDir}
		// record labels each result of this entry with the entry's reason,
		// emits it and collects it.
		record := func(result RestoreResult) {
			result.Label = entry.Reason
			if entry.Type == "registry-set" {
				result.RegistryKey, result.RegistryValueName = entry.Key, entry.ValueName
			}
			result.Untouched = leftUntouched(entry, result, opts)
			if opts.Unpacked {
				result.Source = opts.named(result.Source, entry)
				folder := opts.ManifestDir + string(filepath.Separator)
				result.Error = strings.ReplaceAll(result.Error, folder, "")
				for index := range result.Warnings {
					result.Warnings[index] = strings.ReplaceAll(result.Warnings[index], folder, "")
				}
			}
			emitRestoreItemEvent(emitter, entry, result)
			results = append(results, result)
		}

		if err := foreignTarget(entry); err != nil && opts.ValidationContext == nil {
			record(RestoreResult{ID: id, Source: entry.Source, Target: entry.Target, Status: "failed", Error: err.Error(), RestoreType: strings.TrimPrefix(strategyType, "copy")})
			continue
		}
		leaves, linkErr := previewLeavesSource(entry.Source, sourceDirs(opts), opts)
		if leaves || linkErr != nil || previewLeavesTarget(entry, opts) {
			look := DescribeAction(entry, opts)
			r := RestoreResult{
				ID: id, Source: look.Source, Target: look.Target, Status: "restored",
				Reason: ReasonNetworkPathNotChecked, TargetExistedBefore: look.TargetExisted,
				Warnings: append(CheckSensitivePath(look.Source), CheckSensitivePath(look.Target)...),
			}
			if linkErr != nil {
				r.Status, r.Reason, r.Error = "failed", "", linkErr.Error()
			}
			if strategyType != "copy" {
				r.RestoreType = strategyType
			}
			record(r)
			continue
		}

		// delete-glob: no source path, may produce multiple results.
		if entry.Type == "delete-glob" {
			target, resolveErr := legacyValidationBoundary{context: opts.ValidationContext}.resolveHost(entry)
			if resolveErr != nil {
				r := projectValidationRestoreResult(&RestoreResult{ID: id, Target: entry.Target, Status: "failed", Error: resolveErr.Error(), RestoreType: "delete-glob"}, entry, opts)
				record(*r)
				continue
			}
			if err := boundary.validateConcrete(target); err != nil {
				r := projectValidationRestoreResult(&RestoreResult{ID: id, Target: target, Status: "failed", Error: err.Error(), RestoreType: "delete-glob"}, entry, opts)
				record(*r)
				continue
			}

			// Check if target directory exists.
			if _, err := boundary.stat("delete-glob-target-stat", target); os.IsNotExist(err) {
				if entry.Optional {
					// An absent directory holds nothing to delete, so the target
					// already has the desired state. skipped_missing_source is
					// reserved for an input that the saved setup does not include.
					r := RestoreResult{
						ID:          id,
						Target:      target,
						Status:      "skipped_up_to_date",
						RestoreType: "delete-glob",
					}
					projected := projectValidationRestoreResult(&r, entry, opts)
					record(*projected)
					continue
				}
				r := RestoreResult{
					ID:          id,
					Target:      target,
					Status:      "failed",
					Error:       fmt.Sprintf("target directory not found: %s", target),
					RestoreType: "delete-glob",
				}
				projected := projectValidationRestoreResult(&r, entry, opts)
				record(*projected)
				continue
			}

			deleteResults, err := RestoreDeleteGlob(entry, target, opts)
			if err != nil {
				r := RestoreResult{
					ID:     id,
					Target: target,
					Status: "failed",
					Error:  err.Error(),
				}
				projected := projectValidationRestoreResult(&r, entry, opts)
				record(*projected)
				continue
			}

			for i := range deleteResults {
				deleteResults[i].ID = id
				deleteResults[i].RestoreType = "delete-glob"
				projectValidationRestoreResult(&deleteResults[i], entry, opts)
				record(deleteResults[i])
			}
			continue
		}

		// registry-import: target is a registry key path, not a file path.
		// Dispatch early to avoid the generic file-based source/target resolution.
		if entry.Type == "registry-import" {
			source, resolveErr := resolveRestoreSource(entry.Source, opts)
			if resolveErr != nil {
				r := projectValidationRestoreResult(&RestoreResult{ID: id, Source: entry.Source, Target: entry.Target, Status: "failed", Error: resolveErr.Error(), RestoreType: "registry-import"}, entry, opts)
				record(*r)
				continue
			}
			result, err := RestoreRegistryImport(entry, source, opts)
			if err != nil {
				r := RestoreResult{
					ID:          id,
					Source:      source,
					Target:      entry.Target,
					Status:      "failed",
					Error:       err.Error(),
					RestoreType: "registry-import",
				}
				projected := projectValidationRestoreResult(&r, entry, opts)
				record(*projected)
				continue
			}
			result.ID = id
			if result.Source == "" {
				result.Source = source
			}
			if result.Target == "" {
				result.Target = entry.Target
			}
			result = projectValidationRestoreResult(result, entry, opts)
			record(*result)
			continue
		}

		// registry-set: value-level Windows OS-settings op. Key/ValueName/
		// ValueType/Data describe a single named value; there is no file source
		// or target path, so dispatch early to bypass file resolution.
		if entry.Type == "registry-set" {
			result, err := RestoreRegistrySet(entry, opts)
			if err != nil {
				r := RestoreResult{
					ID:          id,
					Target:      registrySetTarget(entry),
					Status:      "failed",
					Error:       err.Error(),
					RestoreType: "registry-set",
				}
				projected := projectValidationRestoreResult(&r, entry, opts)
				record(*projected)
				continue
			}
			result.ID = id
			result = projectValidationRestoreResult(result, entry, opts)
			record(*result)
			continue
		}

		// Resolve source and target paths.
		source, sourceErr := resolveRestoreSource(entry.Source, opts)
		target, targetErr := legacyValidationBoundary{context: opts.ValidationContext}.resolveHost(entry)
		if sourceErr != nil || targetErr != nil {
			cause := sourceErr
			if cause == nil {
				cause = targetErr
			}
			r := projectValidationRestoreResult(&RestoreResult{ID: id, Source: source, Target: target, Status: "failed", Error: cause.Error(), RestoreType: entry.Type}, entry, opts)
			record(*r)
			continue
		}
		if err := boundary.validateConcrete(target); err != nil {
			r := RestoreResult{ID: id, Source: source, Target: target, Status: "failed", Error: err.Error(), RestoreType: entry.Type}
			projected := projectValidationRestoreResult(&r, entry, opts)
			record(*projected)
			continue
		}

		// Check if source exists.
		sourceExists := true
		if _, err := boundary.stat("source-dispatch-stat", source); os.IsNotExist(err) {
			sourceExists = false
		}

		// Optional entry handling: skip if source does not exist.
		if !sourceExists && entry.Optional {
			r := RestoreResult{
				ID:     id,
				Source: source,
				Target: target,
				Status: "skipped_missing_source",
			}
			if strategyType != "copy" {
				r.RestoreType = strategyType
			}
			projected := projectValidationRestoreResult(&r, entry, opts)
			record(*projected)
			continue
		}

		// Check for sensitive paths.
		var warnings []string
		warnings = append(warnings, CheckSensitivePath(source)...)
		warnings = append(warnings, CheckSensitivePath(target)...)

		// Track whether target existed before.
		_, targetStatErr := boundary.stat("target-dispatch-stat", target)
		targetExisted := targetStatErr == nil

		// Build per-entry options.
		entryOpts := opts

		var result *RestoreResult
		var err error

		switch strategyType {
		case "copy":
			result, err = RestoreCopy(entry, source, target, entryOpts)
		case "merge-json":
			result, err = RestoreMergeJson(entry, source, target, entryOpts)
		case "merge-ini":
			result, err = RestoreMergeIni(entry, source, target, entryOpts)
		case "append":
			result, err = RestoreAppend(entry, source, target, entryOpts)
		default:
			result = &RestoreResult{
				ID:     id,
				Source: source,
				Target: target,
				Status: "failed",
				Error:  fmt.Sprintf("unsupported restore type: %s", strategyType),
			}
		}

		if err != nil {
			result = &RestoreResult{
				ID:     id,
				Source: source,
				Target: target,
				Status: "failed",
				Error:  err.Error(),
			}
		}

		// Ensure ID and path fields are set.
		result.ID = id
		if result.Source == "" {
			result.Source = source
		}
		if result.Target == "" {
			result.Target = target
		}
		if !result.recorded {
			result.TargetExistedBefore = targetExisted
		}
		if strategyType != "copy" {
			result.RestoreType = strategyType
		}

		// Merge warnings.
		result.Warnings = append(warnings, result.Warnings...)

		result = projectValidationRestoreResult(result, entry, opts)
		record(*result)
	}

	return results, nil
}

// emitRestoreItemEvent emits an item event for a completed restore action when
// emitter is non-nil. Status mapping:
//   - "restored"              → item status "installed", reason ""
//   - "skipped_up_to_date"   → item status "skipped",   reason "already_installed"
//   - "skipped_missing_source"→ item status "skipped",   reason "missing"
//   - "failed"               → item status "failed",    reason "restore_failed"
//
// The event id is the restore entry target (or source when target is empty).
// The driver field is the restore strategy type (e.g. "copy", "merge-json").
// The name field is FromModule when set.
func emitRestoreItemEvent(emitter *events.Emitter, entry RestoreAction, result RestoreResult) {
	if emitter == nil {
		return
	}

	// Determine event id: prefer target, fall back to source.
	eventID := result.Target
	if eventID == "" {
		eventID = result.Source
	}

	// Determine driver (restore strategy type).
	driverName := entry.Type
	if driverName == "" {
		driverName = "copy"
	}

	// Determine name (module that owns this entry).
	name := entry.FromModule

	var itemStatus, reason string
	switch result.Status {
	case "restored":
		itemStatus = "installed"
		reason = result.Reason
	case "skipped_up_to_date":
		itemStatus = "skipped"
		reason = "already_installed"
	case "skipped_missing_source":
		itemStatus = "skipped"
		reason = "missing"
	default: // "failed" or any unknown status
		itemStatus = "failed"
		reason = "restore_failed"
	}

	emitter.EmitItem(eventID, driverName, itemStatus, reason, result.Error, name)
}

// defaultBackupDir resolves where to write backups when the caller supplied no
// BackupDir.
//
// Routed through config.StateRoot so it lands in the repo's state/ when one
// resolves and in a stable user-scoped directory otherwise. The previous
// CWD-relative fallback put a recipient's pre-overwrite backups wherever they
// happened to run from, which makes "backup before overwrite" unverifiable.
func defaultBackupDir(runID string) string {
	if root := config.StateRoot(); root != "" {
		return filepath.Join(root, "backups", runID)
	}
	return filepath.Join("state", "backups", runID)
}
