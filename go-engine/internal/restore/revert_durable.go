// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

const durableLegacyRevertVersion = 1

var durableRevertCheckpoint = func(string, int) error { return nil }

type durableLegacyRevertState struct {
	Kind   string `json:"kind"`
	Digest string `json:"digest"`
	exact  string // the digest of all of a registry key, only for a state that was read in this run
}

// same says whether two states have the same content. Digest leaves some lines out of a registry key,
// also lines of a text, and cannot change, because it is in the records of stopped reverts. So it
// decides about a key only when one of the two states comes from such a record.
func (state durableLegacyRevertState) same(other durableLegacyRevertState) bool {
	if state.exact != "" && other.exact != "" {
		return state.exact == other.exact
	}
	return state.Kind == other.Kind && state.Digest == other.Digest
}

type durableLegacyRevertPrepared struct {
	Version       int                      `json:"version"`
	EntryIndex    int                      `json:"entryIndex"`
	EntryDigest   string                   `json:"entryDigest"`
	Target        string                   `json:"target"`
	Before        durableLegacyRevertState `json:"before"`
	Desired       durableLegacyRevertState `json:"desired"`
	DesiredSource string                   `json:"desiredSource,omitempty"`
	StagePath     string                   `json:"stagePath,omitempty"`
	HeldPath      string                   `json:"heldPath,omitempty"`
}

type durableLegacyRevertCompleted struct {
	Version     int    `json:"version"`
	EntryIndex  int    `json:"entryIndex"`
	EntryDigest string `json:"entryDigest"`
	Action      string `json:"action"`
	// MovedAside is that of the result, for the next try of a revert that stops after this record.
	MovedAside []string `json:"movedAside,omitempty"`
}

// RunRevertDurableWithValidation reverts legacy entries with an immutable
// per-entry before-state record, resolving semantic journal identities only at
// the filesystem and registry I/O boundary. A nil validation context is the
// production path. A retry may continue only from the exact state recorded
// before undo or from the verified desired prior state. Each filesystem target
// is copied into replaced before the revert moves it, so the revert never
// overwrites without a backup; replaced is required.
func RunRevertDurableWithValidation(
	journal *Journal,
	backupDir, workRoot string,
	context *validationmode.Context,
	replaced *RevertBackup,
) (_ []RevertResult, returnErr error) {
	boundary := legacyValidationBoundary{context: context, backupDir: backupDir, replaced: replaced}
	defer func() {
		if returnErr != nil && context != nil {
			returnErr = fmt.Errorf("%s", replaceFoldMany(returnErr.Error(), [][2]string{
				{context.Root(), "$ENDSTATE_ROOT"},
				{context.RegistryNamespace(), "HKCU"},
				{context.Descriptor().Nonce, "validation"},
			}))
		}
	}()
	if journal == nil {
		return nil, fmt.Errorf("restore journal is required")
	}
	if replaced == nil {
		return nil, fmt.Errorf("a revert backup is required")
	}
	if workRoot == "" || !filepath.IsAbs(workRoot) || filepath.Clean(workRoot) != workRoot {
		return nil, fmt.Errorf("legacy revert work root must be a clean absolute path")
	}
	if err := ValidateFilesystemTarget(workRoot); err != nil {
		return nil, fmt.Errorf("validate legacy revert work root: %w", err)
	}
	if context != nil {
		if err := context.ValidateSandboxPath(workRoot); err != nil {
			return nil, fmt.Errorf("validate legacy revert work root: %w", err)
		}
	}
	info, err := os.Lstat(workRoot)
	if err != nil || !info.IsDir() || isLinkOrReparse(info) {
		return nil, fmt.Errorf("legacy revert work root is not a safe directory")
	}
	if err := prepareDurableLegacyRevertEntries(journal, workRoot, boundary); err != nil {
		return nil, err
	}

	results := make([]RevertResult, 0, len(journal.Entries))
	for index := len(journal.Entries) - 1; index >= 0; index-- {
		entry := journal.Entries[index]
		if entry.Action != "restored" {
			results = append(results, RevertResult{Target: entry.TargetPath, Action: "skipped"})
			continue
		}
		run := runDurableFilesystemRevertEntry
		if durableLegacyRegistryEntry(entry) {
			run = runDurableRegistryRevertEntry
		}
		_, unchanged := durableLegacyEntryDone(entry, index, workRoot, boundary)
		result, err := run(entry, index, workRoot, boundary)
		if err != nil {
			// The step that failed can come after the target changed back.
			if action, done := durableLegacyEntryDone(entry, index, workRoot, boundary); done && !unchanged {
				results = append(results, RevertResult{Target: entry.TargetPath, Action: action, BackupUsed: entry.BackupPath})
			}
			return results, err
		}
		result.Unchanged = result.Unchanged || unchanged
		results = append(results, result)
		if result.Action != "skipped" {
			if err := durableRevertCheckpoint("after_entry_completed", index); err != nil {
				return results, err
			}
		}
	}
	return results, nil
}

func durableLegacyRegistryEntry(entry JournalEntry) bool {
	return entry.RestoreType == "registry-import" || entry.RestoreType == "registry-set"
}

// durableLegacyEntryDone says whether the target of a prepared entry has its earlier
// state, and what a revert to that state is called.
func durableLegacyEntryDone(entry JournalEntry, index int, workRoot string, boundary legacyValidationBoundary) (action string, done bool) {
	prepared, found, err := readDurableLegacyPrepared(filepath.Join(workRoot, fmt.Sprintf("entry-%06d.json", index)))
	if err != nil || !found {
		return "", false
	}
	var current durableLegacyRevertState
	desired := prepared.Desired
	if durableLegacyRegistryEntry(entry) {
		current, desired, err = durableLegacyRegistryStates(entry, workRoot, boundary)
	} else {
		current, err = scanDurableLegacyFilesystemState(prepared.Target, boundary)
	}
	return legacyRevertAction(prepared.Desired.Kind != "absent"), err == nil && current.same(desired)
}

// prepareDurableLegacyRevertEntries durably records the complete undo plan
// before the first target mutation. For repeated targets, the next reverse
// entry expects the prior entry's desired state rather than rescanning the
// still-current final state.
func prepareDurableLegacyRevertEntries(journal *Journal, workRoot string, boundary legacyValidationBoundary) error {
	virtual := make(map[string]durableLegacyRevertState)
	for index := len(journal.Entries) - 1; index >= 0; index-- {
		entry := journal.Entries[index]
		if entry.Action != "restored" {
			continue
		}
		entryDigest, err := durableLegacyJournalEntryDigest(entry)
		if err != nil {
			return err
		}
		preparedPath := filepath.Join(workRoot, fmt.Sprintf("entry-%06d.json", index))
		prepared, found, err := readDurableLegacyPrepared(preparedPath)
		if err != nil {
			return err
		}

		key := durableLegacyVirtualTarget(entry)
		completedPath := filepath.Join(workRoot, fmt.Sprintf("entry-%06d-completed.json", index))
		if _, completed, err := readDurableLegacyCompletion(completedPath, index, entryDigest); err != nil {
			return err
		} else if completed && found {
			virtual[key] = prepared.Desired
			continue
		}
		var lost lostCopyError
		if durableLegacyRegistryEntry(entry) {
			actual, desired, err := durableLegacyRegistryStates(entry, workRoot, boundary)
			if errors.As(err, &lost) {
				// The run step says so. An older entry of this target goes on from its record.
				if found {
					virtual[key] = prepared.Desired
				}
				continue
			}
			if err != nil {
				return err
			}
			before, chained := virtual[key]
			if !chained {
				before = actual
			}
			expected := durableLegacyRevertPrepared{
				Version: durableLegacyRevertVersion, EntryIndex: index, EntryDigest: entryDigest,
				Target: entry.TargetPath, Before: before, Desired: desired, DesiredSource: entry.BackupPath,
			}
			for _, suffix := range RevertScratchSuffixes(workRoot, index, entryDigest) {
				expected.StagePath, expected.HeldPath, err = durableLegacyRegistryScratchTargets(entry, suffix)
				if err != nil {
					return err
				}
				if !found || prepared.HeldPath == expected.HeldPath {
					break
				}
			}
			if found {
				err = renewDurableLegacyPrepared(preparedPath, prepared, expected)
			} else {
				err = writeImmutableDurableJSON(preparedPath, expected)
			}
			if err != nil {
				return fmt.Errorf("prepare the registry revert of journal entry %d: %w", index, err)
			}
			virtual[key] = expected.Desired
			continue
		}

		desired, desiredSource, err := durableLegacyDesiredState(entry, boundary)
		if errors.As(err, &lost) {
			if found {
				virtual[key] = prepared.Desired
			}
			continue
		}
		if err != nil {
			return err
		}
		before, chained := virtual[key]
		if !chained {
			before, err = scanDurableLegacyFilesystemState(entry.TargetPath, boundary)
			if boundary.whyKept(entry.TargetPath, err) != "" {
				continue
			}
			if err != nil {
				return fmt.Errorf("capture revert target %q: %w", entry.TargetPath, err)
			}
		}
		expected := durableLegacyRevertPrepared{
			Version: durableLegacyRevertVersion, EntryIndex: index, EntryDigest: entryDigest,
			Target: filepath.Clean(entry.TargetPath), Before: before, Desired: desired, DesiredSource: desiredSource,
		}
		for _, suffix := range RevertScratchSuffixes(workRoot, index, entryDigest) {
			expected.StagePath = semanticFilesystemScratch(entry.TargetPath, suffix, "stage")
			expected.HeldPath = semanticFilesystemScratch(entry.TargetPath, suffix, "held")
			if !found || prepared.HeldPath == expected.HeldPath {
				break
			}
		}
		if found {
			err = renewDurableLegacyPrepared(preparedPath, prepared, expected)
		} else {
			err = writeImmutableDurableJSON(preparedPath, expected)
		}
		if err != nil {
			return fmt.Errorf("prepare the revert of journal entry %d: %w", index, err)
		}
		virtual[key] = expected.Desired
	}
	return nil
}

// RevertScratchSuffixes gives the names that the revert of one journal entry can have for what it
// puts beside the target. The first belongs to this entry of this journal alone, because each
// journal has a work folder with its own name. The second is of an engine up to 2.37.0, which made
// it from the entry: two runs that created the same target shared it.
func RevertScratchSuffixes(workRoot string, index int, entryDigest string) [2]string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%s", filepath.Base(workRoot), index, entryDigest))
	return [2]string{hex.EncodeToString(sum[:8]), entryDigest[:16]}
}

// renewDurableLegacyPrepared goes on from the record of a stopped revert. The record is bound to the
// journal entry, the target, its copy and the names beside the target. What the copy holds is read
// again for each try, because the person or another program can have changed it since: a revert puts
// back what the copy holds now, and a refusal would come again on every later revert.
func renewDurableLegacyPrepared(path string, prepared, expected durableLegacyRevertPrepared) error {
	expected.Before = prepared.Before
	bound := prepared
	bound.Desired = expected.Desired
	if bound != expected {
		return fmt.Errorf("the record of a stopped revert is about another target or copy")
	}
	if prepared.Desired.same(expected.Desired) {
		return nil
	}
	return writeDurableJSON(path, expected, os.Rename)
}

func durableLegacyVirtualTarget(entry JournalEntry) string {
	if entry.RestoreType == "registry-import" || entry.RestoreType == "registry-set" {
		return "registry\x00" + strings.ToLower(entry.TargetPath)
	}
	target := filepath.Clean(entry.TargetPath)
	if runtime.GOOS == "windows" {
		target = strings.ToLower(target)
	}
	return "filesystem\x00" + target
}

// legacyRevertAction is what a revert and its preview call the undo of an entry: reverted when
// earlier content comes back, or deleted when the restore created the target.
func legacyRevertAction(restoresPrior bool) string {
	if restoresPrior {
		return "reverted"
	}
	return "deleted"
}

func runDurableRegistryRevertEntry(entry JournalEntry, index int, workRoot string, boundary legacyValidationBoundary) (RevertResult, error) {
	entryDigest, err := durableLegacyJournalEntryDigest(entry)
	if err != nil {
		return RevertResult{}, err
	}
	preparedPath := filepath.Join(workRoot, fmt.Sprintf("entry-%06d.json", index))
	completedPath := filepath.Join(workRoot, fmt.Sprintf("entry-%06d-completed.json", index))
	if completed, found, err := readDurableLegacyCompletion(completedPath, index, entryDigest); err != nil {
		return RevertResult{}, err
	} else if found {
		return RevertResult{Target: entry.TargetPath, Action: completed.Action, BackupUsed: entry.BackupPath, MovedAside: completed.MovedAside, Unchanged: true}, nil
	}

	prepared, found, err := readDurableLegacyPrepared(preparedPath)
	if err != nil {
		return RevertResult{}, err
	}
	if entry.RestoreType == "registry-import" {
		if _, err := legacyRegistryKeyPlace(entry); err != nil {
			return keepRefusedRegistryKey(entry, prepared, boundary), nil
		}
	}
	if found && prepared.HeldPath != "" {
		if err := finishLegacyRegistryExchange(prepared, workRoot, boundary); err != nil {
			return RevertResult{}, unusableCopy(entry, err)
		}
	}
	_, desired, err := durableLegacyRegistryStates(entry, workRoot, boundary)
	var lost lostCopyError
	if errors.As(err, &lost) {
		if !found || prepared.StagePath == "" {
			return lostRevertResult(entry, lost), nil
		}
		if !legacyRegistryKeyIsBack(prepared, workRoot, boundary) {
			return keepLegacyRegistryKey(entry, prepared, lost, workRoot, boundary), nil
		}
		desired = prepared.Desired
	} else if err != nil {
		return RevertResult{}, err
	}
	if !found {
		return RevertResult{}, fmt.Errorf("legacy registry revert entry %d was not durably prepared", index)
	}
	if prepared.Version != durableLegacyRevertVersion || prepared.EntryIndex != index ||
		prepared.EntryDigest != entryDigest || prepared.Target != entry.TargetPath || !prepared.Desired.same(desired) ||
		prepared.DesiredSource != entry.BackupPath {
		return RevertResult{}, fmt.Errorf("legacy registry revert prepared record differs from journal entry %d", index)
	}
	prepared.Desired = desired // as it was read now, so that every byte of it counts

	var left, cut []string
	if entry.RestoreType == "registry-import" && entry.BackupCreated && entry.BackupPath != "" {
		left, cut, err = applyDurableLegacyRegistryImportSwap(entry, prepared, index, workRoot, boundary)
		if errors.As(err, &lost) {
			return lostRevertResult(entry, lost), nil
		}
		if err != nil {
			return RevertResult{}, unusableCopy(entry, err)
		}
	} else if err := replaceDurableLegacyRegistryState(entry, prepared, workRoot, boundary); err != nil {
		return RevertResult{}, err
	}
	if err := durableRevertCheckpoint("after_target_replaced", index); err != nil {
		return RevertResult{}, err
	}
	// Without the copy of the restore, only a key can come this far, and it was compared above.
	current, _, err := durableLegacyRegistryStates(entry, workRoot, boundary)
	if errors.As(err, &lost) {
		current = prepared.Desired
	} else if err != nil {
		return RevertResult{}, err
	}
	if !current.same(prepared.Desired) {
		return RevertResult{}, fmt.Errorf("legacy registry revert target %q does not match its recorded prior state", entry.TargetPath)
	}
	action := legacyRevertAction(desired.Kind != "absent")
	completed := durableLegacyRevertCompleted{
		Version: durableLegacyRevertVersion, EntryIndex: index, EntryDigest: entryDigest, Action: action, MovedAside: left,
	}
	if err := writeImmutableDurableJSON(completedPath, completed); err != nil {
		return RevertResult{}, err
	}
	return RevertResult{Target: entry.TargetPath, Action: action, BackupUsed: entry.BackupPath, MovedAside: left, CutTexts: cut}, nil
}

func runDurableFilesystemRevertEntry(entry JournalEntry, index int, workRoot string, boundary legacyValidationBoundary) (RevertResult, error) {
	entryDigest, err := durableLegacyJournalEntryDigest(entry)
	if err != nil {
		return RevertResult{}, err
	}
	preparedPath := filepath.Join(workRoot, fmt.Sprintf("entry-%06d.json", index))
	completedPath := filepath.Join(workRoot, fmt.Sprintf("entry-%06d-completed.json", index))
	if completed, found, err := readDurableLegacyCompletion(completedPath, index, entryDigest); err != nil {
		return RevertResult{}, err
	} else if found {
		return RevertResult{Target: entry.TargetPath, Action: completed.Action, BackupUsed: entry.BackupPath, MovedAside: completed.MovedAside, Unchanged: true}, nil
	}

	prepared, found, err := readDurableLegacyPrepared(preparedPath)
	if err != nil {
		return RevertResult{}, err
	}
	desired, desiredSource, err := durableLegacyDesiredState(entry, boundary)
	var lost lostCopyError
	if errors.As(err, &lost) {
		if !found {
			return lostRevertResult(entry, lost), nil
		}
		// A stopped revert can have made the whole earlier content beside the target.
		desired, desiredSource = prepared.Desired, prepared.DesiredSource
	} else if err != nil {
		return RevertResult{}, err
	}
	if !found {
		_, err := scanDurableLegacyFilesystemState(entry.TargetPath, boundary)
		if reason := boundary.whyKept(entry.TargetPath, err); reason != "" {
			return keptRevertResult(entry, reason), nil
		}
		return RevertResult{}, errors.Join(fmt.Errorf("legacy revert entry %d was not durably prepared", index), err)
	}
	if prepared.Version != durableLegacyRevertVersion || prepared.EntryIndex != index ||
		prepared.EntryDigest != entryDigest || prepared.Target != filepath.Clean(entry.TargetPath) ||
		prepared.Desired != desired || prepared.DesiredSource != desiredSource {
		return RevertResult{}, fmt.Errorf("legacy revert prepared record differs from journal entry %d", index)
	}

	whyKept, movedAside, err := applyDurableLegacyFilesystemRevert(prepared, index, boundary)
	if err != nil && !errors.As(err, &lost) {
		return RevertResult{}, err
	}
	if err != nil || whyKept != "" {
		result := keptRevertResult(entry, whyKept)
		if lost != "" {
			result = lostRevertResult(entry, lost)
		}
		result.MovedAside = movedAside
		return result, nil
	}
	action := legacyRevertAction(desired.Kind != "absent")
	completed := durableLegacyRevertCompleted{
		Version: durableLegacyRevertVersion, EntryIndex: index, EntryDigest: entryDigest, Action: action, MovedAside: movedAside,
	}
	if err := writeImmutableDurableJSON(completedPath, completed); err != nil {
		return RevertResult{}, err
	}
	return RevertResult{Target: entry.TargetPath, Action: action, BackupUsed: entry.BackupPath, MovedAside: movedAside}, nil
}

// keptRevertResult is the outcome for a target that a revert can neither copy nor compare. It has
// no record in the work folder: each try decides it again.
func keptRevertResult(entry JournalEntry, reason string) RevertResult {
	return RevertResult{Target: entry.TargetPath, Action: "kept", BackupUsed: entry.BackupPath, Reason: reason}
}

// lostCopyError says why nothing holds the earlier content of a target any more. No later try can
// find it, so a revert keeps the target, says so and goes on, while it stops at a copy that is
// there and cannot be read now.
type lostCopyError string

func (e lostCopyError) Error() string { return string(e) }

const errNoCopy = lostCopyError("the restore that replaced it made no copy")

// lostRevertResult is the outcome for a target whose earlier content no copy holds.
func lostRevertResult(entry JournalEntry, lost lostCopyError) RevertResult {
	return RevertResult{Target: entry.TargetPath, Action: "kept", Reason: "its content before this change cannot be brought back, because " + lost.Error()}
}

// damagedCopy is for a copy that is there, but that no revert can put back, because its bytes are no
// such copy or its names have line breaks.
func damagedCopy(entry JournalEntry, cause error) error {
	return lostCopyError("the copy of it at " + entry.BackupPath + " cannot be used: " + cause.Error())
}

// UnusableCopyError stops a revert at a copy that is there and that Endstate cannot read or put back
// now, because the person can correct that.
type UnusableCopyError struct {
	Target, Copy string
	Err          error
}

func (e *UnusableCopyError) Error() string {
	return fmt.Sprintf("Endstate cannot put back the earlier content of %s, whose copy is in %s: %v", e.Target, e.Copy, e.Err)
}

func (e *UnusableCopyError) Unwrap() error { return e.Err }

// unusableCopy names the target and the copy of an entry in err, unless there is no copy or the copy has
// no part in it.
func unusableCopy(entry JournalEntry, err error) error {
	var lost lostCopyError
	var named *UnusableCopyError
	var away *HeldKeyError
	if err == nil || entry.BackupPath == "" || errors.As(err, &lost) || errors.As(err, &named) || errors.As(err, &away) {
		return err
	}
	return &UnusableCopyError{Target: entry.TargetPath, Copy: entry.BackupPath, Err: err}
}

// whyKept is safepath.WhyKept for the target at identity.
func (boundary legacyValidationBoundary) whyKept(identity string, err error) string {
	if err == nil {
		return ""
	}
	target, resolveErr := boundary.resolveRecorded(identity)
	if resolveErr != nil {
		return ""
	}
	return safepath.WhyKept(target, err)
}

func durableLegacyDesiredState(entry JournalEntry, boundary legacyValidationBoundary) (durableLegacyRevertState, string, error) {
	backupPath, err := legacyRevertBackup(entry, boundary)
	if err != nil {
		return durableLegacyRevertState{}, "", err
	}
	if backupPath == "" {
		return absentDurableLegacyState(), "", nil
	}
	state, err := scanDurableLegacyFilesystemStatePath(backupPath, boundary)
	return state, filepath.Clean(entry.BackupPath), unusableCopy(entry, err)
}

// legacyRevertBackup gives the copy that the restore made of a target, or "" when it created the
// target. The error is a lostCopyError when there was a target and no copy of it is left. A real
// revert and its preview both ask here, so the two cannot disagree about an entry.
func legacyRevertBackup(entry JournalEntry, boundary legacyValidationBoundary) (string, error) {
	if !entry.BackupCreated || entry.BackupPath == "" {
		if entry.TargetExistedBefore {
			return "", errNoCopy
		}
		return "", nil
	}
	path, err := boundary.existingBackup(entry.BackupPath)
	return path, unusableCopy(entry, err)
}

// existingBackup is resolveBackup for a copy that must be there.
func (boundary legacyValidationBoundary) existingBackup(identity string) (string, error) {
	path, err := boundary.resolveBackup(identity)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return "", lostCopyError("the copy of it at " + identity + " is missing")
	} else if err != nil {
		return "", err
	}
	return path, nil
}

// applyDurableLegacyFilesystemRevert puts the earlier state of a target back. It keeps a copy of
// whatever it replaces, so a target that changed since a revert stopped is not refused: a
// refusal would come again on every later revert. whyKept says why it left the target alone, and
// movedAside names what it could not remove beside the target.
func applyDurableLegacyFilesystemRevert(prepared durableLegacyRevertPrepared, index int, boundary legacyValidationBoundary) (whyKept string, movedAside []string, _ error) {
	target, err := scanDurableLegacyFilesystemState(prepared.Target, boundary)
	if whyKept = boundary.whyKept(prepared.Target, err); whyKept != "" {
		// What a stopped revert left beside the target goes, unless it is behind a link.
		movedAside, _, err := discardHeldLegacyTargets(prepared.HeldPath, boundary)
		if err == nil {
			err = removeDurableLegacyScratch(prepared.StagePath, boundary)
		}
		if boundary.whyKept(prepared.Target, err) != "" {
			err = nil
		}
		return whyKept, movedAside, err
	}
	if err != nil {
		return "", nil, err
	}
	movedAside, free, err := discardHeldLegacyTargets(prepared.HeldPath, boundary)
	if err != nil {
		return "", movedAside, err
	}
	prepared.HeldPath = free
	stays, err := replaceDurableLegacyTarget(prepared, target, index, boundary)
	if stays {
		movedAside = append(movedAside, prepared.HeldPath)
	}
	return "", movedAside, err
}

func replaceDurableLegacyTarget(prepared durableLegacyRevertPrepared, target durableLegacyRevertState, index int, boundary legacyValidationBoundary) (heldStays bool, _ error) {
	if target != prepared.Desired {
		if prepared.Desired.Kind != "absent" {
			if err := ensureDurableLegacyStage(prepared, boundary); err != nil {
				return false, err
			}
		}
		if target.Kind != "absent" {
			// Keep a copy of what the revert replaces before it moves the target aside.
			if err := boundary.keepReplaced(prepared.Target); err != nil {
				return false, err
			}
			if err := renameDurableLegacyPath(prepared.Target, prepared.HeldPath, boundary); err != nil {
				return false, err
			}
			if err := durableRevertCheckpoint("after_target_held", index); err != nil {
				return false, err
			}
		}
		if prepared.Desired.Kind != "absent" {
			if err := renameDurableLegacyPath(prepared.StagePath, prepared.Target, boundary); err != nil {
				return false, err
			}
		}
		if err := durableRevertCheckpoint("after_target_replaced", index); err != nil {
			return false, err
		}
		actual, err := scanDurableLegacyFilesystemState(prepared.Target, boundary)
		if err != nil {
			return false, err
		}
		if actual != prepared.Desired {
			return false, fmt.Errorf("legacy revert target %q does not match its recorded prior state", prepared.Target)
		}
		if heldStays, err = discardHeldLegacyTarget(prepared.HeldPath, target, boundary); err != nil {
			return heldStays, err
		}
	}
	return heldStays, removeDurableLegacyScratch(prepared.StagePath, boundary)
}

// discardHeldLegacyTargets does discardHeldLegacyTarget for each name that a target can have while
// it is aside. left names what stays, and free is the first name that the next target can take:
// a folder that stays would otherwise stop every later revert.
func discardHeldLegacyTargets(heldPath string, boundary legacyValidationBoundary) (left []string, free string, _ error) {
	for number := 9; number > 0; number-- {
		path := heldPath
		if number > 1 {
			path = fmt.Sprintf("%s-%d", heldPath, number)
		}
		stays, err := discardHeldLegacyTarget(path, durableLegacyRevertState{}, boundary)
		if err != nil {
			return left, "", err
		}
		if stays {
			left = append(left, path)
		} else {
			free = path
		}
	}
	return left, cmp.Or(free, heldPath), nil
}

// discardHeldLegacyTarget removes a target that a revert moved aside. copied is the state that this
// try has copied. Any other content gets its own copy first: an app can have written to it since, and
// a stopped revert of an older engine made none. What Endstate cannot copy, such as a folder in
// which an app made a socket, stays.
func discardHeldLegacyTarget(path string, copied durableLegacyRevertState, boundary legacyValidationBoundary) (stays bool, _ error) {
	held, exists, err := scanOptionalDurableLegacyState(path, boundary)
	if boundary.holdsUnsupported(path, err) {
		return true, nil
	}
	if err != nil || !exists {
		return false, err
	}
	if held != copied {
		if err := boundary.keepReplaced(path); err != nil {
			return false, err
		}
	}
	return false, removeDurableLegacyScratch(path, boundary)
}

// holdsUnsupported reports that err is about something at identity or in it that Endstate cannot
// copy, and not about a folder above it.
func (boundary legacyValidationBoundary) holdsUnsupported(identity string, err error) bool {
	var unsupported *safepath.UnsupportedPathError
	if !errors.As(err, &unsupported) {
		return false
	}
	path, err := boundary.resolveRecorded(identity)
	if err != nil {
		return false
	}
	inside, err := filepath.Rel(path, unsupported.Path)
	return err == nil && filepath.IsLocal(inside)
}

// ensureDurableLegacyStage makes a complete copy of the earlier state beside the target. A copy
// that a stopped revert did not complete is made again.
func ensureDurableLegacyStage(prepared durableLegacyRevertPrepared, boundary legacyValidationBoundary) error {
	state, exists, err := scanOptionalDurableLegacyState(prepared.StagePath, boundary)
	if err != nil {
		return err
	}
	if exists && state == prepared.Desired {
		return nil
	}
	if err := removeDurableLegacyScratch(prepared.StagePath, boundary); err != nil {
		return err
	}
	if prepared.DesiredSource == "" {
		return fmt.Errorf("legacy revert desired source is missing")
	}
	desiredSource, err := boundary.existingBackup(prepared.DesiredSource)
	if err != nil {
		return err
	}
	stagePath, err := boundary.resolveRecorded(prepared.StagePath)
	if err != nil {
		return err
	}
	if err := boundary.validateConcrete(stagePath); err != nil {
		return err
	}
	info, err := os.Lstat(desiredSource)
	if err != nil {
		return err
	}
	if err := boundary.mkdirAllDurable("revert-stage-parent-mkdir", filepath.Dir(stagePath), 0o755); err != nil {
		return err
	}
	switch {
	case isLinkOrReparse(info):
		return fmt.Errorf("legacy revert backup is a link or reparse point")
	case info.IsDir():
		err = copyDirRecursive(desiredSource, stagePath, nil)
	case info.Mode().IsRegular():
		err = copyLegacyStageFile(desiredSource, stagePath, info.Mode().Perm())
	default:
		return fmt.Errorf("legacy revert backup has unsupported type")
	}
	if err != nil {
		return errors.Join(err, removeDurableLegacyScratch(prepared.StagePath, boundary))
	}
	if err := syncDurableLegacyTree(stagePath); err != nil {
		return err
	}
	if err := syncDurableLegacyDirectory(filepath.Dir(stagePath)); err != nil {
		return err
	}
	if state, err = scanDurableLegacyFilesystemState(prepared.StagePath, boundary); err != nil {
		return err
	}
	if state != prepared.Desired {
		return fmt.Errorf("legacy revert stage differs from recorded prior state")
	}
	return nil
}

// copyLegacyStageFile writes the stage under its own name, so that a revert that stops leaves no
// file that the next one does not know.
func copyLegacyStageFile(source, stage string, mode os.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	if err == nil {
		err = output.Chmod(mode)
	}
	return errors.Join(err, output.Close())
}

func renameDurableLegacyPath(sourceIdentity, destinationIdentity string, boundary legacyValidationBoundary) error {
	source, err := boundary.resolveRecorded(sourceIdentity)
	if err != nil {
		return err
	}
	destination, err := boundary.resolveRecorded(destinationIdentity)
	if err != nil {
		return err
	}
	if err := boundary.validateConcrete(source); err != nil {
		return err
	}
	if err := boundary.validateConcrete(destination); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		if err == nil {
			err = fmt.Errorf("destination exists")
		}
		return err
	}
	if err := os.Rename(source, destination); err != nil {
		return err
	}
	if err := boundary.validateConcrete(destination); err != nil {
		return err
	}
	sourceParent := filepath.Dir(source)
	destinationParent := filepath.Dir(destination)
	if err := syncDurableLegacyDirectory(sourceParent); err != nil {
		return err
	}
	if destinationParent != sourceParent {
		return syncDurableLegacyDirectory(destinationParent)
	}
	return nil
}

func removeDurableLegacyScratch(identity string, boundary legacyValidationBoundary) error {
	if identity == "" {
		return nil
	}
	path, err := boundary.resolveRecorded(identity)
	if err != nil {
		return err
	}
	return removeDurableLegacyScratchPath(path, boundary)
}

func removeDurableLegacyScratchPath(path string, boundary legacyValidationBoundary) error {
	if err := boundary.validateConcrete(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		// The files of a folder that may not be written cannot be removed.
		if mode := info.Mode().Perm(); mode&0o700 != 0o700 {
			if err := os.Chmod(path, mode|0o700); err != nil {
				return err
			}
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			member := filepath.Join(path, entry.Name())
			if entry.Type()&os.ModeSymlink != 0 {
				err = os.Remove(member)
			} else {
				err = removeDurableLegacyScratchPath(member, boundary)
			}
			if err != nil {
				return err
			}
		}
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("legacy revert scratch path %q has unsupported type", path)
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return syncDurableLegacyDirectory(filepath.Dir(path))
}

func syncDurableLegacyTree(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() {
		return syncDurableLegacyFile(path)
	}
	if !info.IsDir() || isLinkOrReparse(info) {
		return fmt.Errorf("durability path %q has unsupported type", path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if err := syncDurableLegacyTree(filepath.Join(path, entry.Name())); err != nil {
			return err
		}
	}
	return syncDurableLegacyDirectory(path)
}

func scanOptionalDurableLegacyState(identity string, boundary legacyValidationBoundary) (durableLegacyRevertState, bool, error) {
	state, err := scanDurableLegacyFilesystemState(identity, boundary)
	if err != nil {
		return durableLegacyRevertState{}, false, err
	}
	return state, state.Kind != "absent", nil
}

func scanDurableLegacyFilesystemState(identity string, boundary legacyValidationBoundary) (durableLegacyRevertState, error) {
	if boundary.context == nil && !filepath.IsAbs(identity) {
		return durableLegacyRevertState{}, fmt.Errorf("%q is no full path on this computer", identity)
	}
	target, err := boundary.resolveRecorded(identity)
	if err != nil {
		return durableLegacyRevertState{}, err
	}
	return scanDurableLegacyFilesystemStatePath(target, boundary)
}

func scanDurableLegacyFilesystemStatePath(target string, boundary legacyValidationBoundary) (durableLegacyRevertState, error) {
	if err := boundary.validateConcrete(target); err != nil {
		return durableLegacyRevertState{}, err
	}
	info, err := boundary.lstat("durable-scan-root-lstat", target)
	if os.IsNotExist(err) {
		return absentDurableLegacyState(), nil
	}
	if err != nil {
		return durableLegacyRevertState{}, err
	}
	if isLinkOrReparse(info) {
		return durableLegacyRevertState{}, &safepath.UnsupportedPathError{Path: target, Info: info}
	}
	type entry struct {
		path, kind, digest string
		mode               os.FileMode
	}
	entries := []entry{}
	err = walkTreeWithBoundary(target, boundary, "durable-scan", func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(target, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if isLinkOrReparse(info) {
			if runtime.GOOS == "windows" {
				return &safepath.UnsupportedPathError{Path: path, Info: info}
			}
			// The copy of a folder holds the link itself. Its mode means nothing.
			text, err := os.Readlink(path)
			sum := sha256.Sum256([]byte(text))
			entries = append(entries, entry{path: relative, kind: "link", digest: hex.EncodeToString(sum[:])})
			return err
		}
		if err := boundary.validateConcrete(path); err != nil {
			return err
		}
		item := entry{path: relative, mode: info.Mode().Perm()}
		switch {
		case info.IsDir():
			item.kind = "directory"
		case info.Mode().IsRegular():
			item.kind = "file"
			data, mode, err := boundary.readRegularFile("durable-scan-member-read", path)
			if err != nil {
				return err
			}
			item.mode = mode.Perm()
			sum := sha256.Sum256(data)
			item.digest = hex.EncodeToString(sum[:])
		default:
			return &safepath.UnsupportedPathError{Path: path, Info: info}
		}
		entries = append(entries, item)
		return nil
	})
	if err != nil {
		return durableLegacyRevertState{}, err
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].path < entries[right].path })
	hasher := sha256.New()
	writeDurableDigestString(hasher, "endstate-legacy-revert-filesystem-v1")
	for _, item := range entries {
		writeDurableDigestString(hasher, item.path)
		writeDurableDigestString(hasher, item.kind)
		writeDurableDigestString(hasher, fmt.Sprintf("%o", item.mode.Perm()))
		writeDurableDigestString(hasher, item.digest)
	}
	kind := "file"
	if info.IsDir() {
		kind = "directory"
	}
	return durableLegacyRevertState{Kind: kind, Digest: hex.EncodeToString(hasher.Sum(nil))}, nil
}

func absentDurableLegacyState() durableLegacyRevertState {
	sum := sha256.Sum256([]byte("endstate-legacy-revert-filesystem-v1:absent"))
	return durableLegacyRevertState{Kind: "absent", Digest: hex.EncodeToString(sum[:])}
}

func writeDurableDigestString(writer io.Writer, value string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = writer.Write(length[:])
	_, _ = io.WriteString(writer, value)
}

func durableLegacyJournalEntryDigest(entry JournalEntry) (string, error) {
	data, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func writeImmutableDurableJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	directory := filepath.Dir(path)
	if err := reconcileDurableLegacyRecordTemps(directory); err != nil {
		return err
	}
	if existing, _, err := safepath.ReadRegularFile(path); err == nil {
		if bytes.Equal(existing, data) {
			if err := syncDurableLegacyFile(path); err != nil {
				return err
			}
			return syncDurableLegacyDirectory(directory)
		}
		return fmt.Errorf("durable legacy revert record %q differs", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := writeDurableJSON(path, value, publishDurableLegacyRecordNoReplace); err != nil {
		existing, _, readErr := safepath.ReadRegularFile(path)
		if readErr != nil || !bytes.Equal(existing, data) {
			return errors.Join(err, readErr)
		}
		if syncErr := syncDurableLegacyFile(path); syncErr != nil {
			return errors.Join(err, syncErr)
		}
		if syncErr := syncDurableLegacyDirectory(directory); syncErr != nil {
			return errors.Join(err, syncErr)
		}
	}
	return nil
}

// writeDurableJSON syncs a temporary record and lets publish give it its name.
func writeDurableJSON(path string, value any, publish func(temporary, destination string) error) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	directory := filepath.Dir(path)
	file, err := os.CreateTemp(directory, ".legacy-revert-record-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := file.Name()
	defer func() {
		_ = file.Close()
		if err := os.Remove(temporaryPath); err == nil {
			_ = syncDurableLegacyDirectory(directory)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := checkpoint.Flush(file.Name(), file.Sync); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := publish(temporaryPath, path); err != nil {
		return err
	}
	return syncDurableLegacyDirectory(directory)
}

func reconcileDurableLegacyRecordTemps(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	removed := false
	for _, entry := range entries {
		if !isDurableLegacyRecordTemp(entry.Name()) {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || isLinkOrReparse(info) {
			return fmt.Errorf("durable legacy record temp %q is not a safe regular file", path)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		removed = true
	}
	if removed {
		return syncDurableLegacyDirectory(directory)
	}
	return nil
}

func isDurableLegacyRecordTemp(name string) bool {
	const prefix = ".legacy-revert-record-"
	const suffix = ".tmp"
	if len(name) <= len(prefix)+len(suffix) || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return false
	}
	for _, character := range name[len(prefix) : len(name)-len(suffix)] {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func readDurableLegacyPrepared(path string) (durableLegacyRevertPrepared, bool, error) {
	var record durableLegacyRevertPrepared
	found, err := readStrictDurableJSON(path, &record)
	return record, found, err
}

func readDurableLegacyCompletion(path string, index int, entryDigest string) (durableLegacyRevertCompleted, bool, error) {
	var record durableLegacyRevertCompleted
	found, err := readStrictDurableJSON(path, &record)
	if err != nil || !found {
		return record, found, err
	}
	if record.Version != durableLegacyRevertVersion || record.EntryIndex != index || record.EntryDigest != entryDigest ||
		(record.Action != "reverted" && record.Action != "deleted") {
		return durableLegacyRevertCompleted{}, false, fmt.Errorf("legacy revert completion record is invalid")
	}
	return record, true, nil
}

func readStrictDurableJSON(path string, value any) (bool, error) {
	data, _, err := safepath.ReadRegularFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return false, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			err = fmt.Errorf("trailing JSON value")
		}
		return false, err
	}
	return true, nil
}
