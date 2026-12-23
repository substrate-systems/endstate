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
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// These, and the ones in registry_import.go, are the only calls to Windows for a registry-import. Each
// takes the place of a key, so a restore and a revert cannot mean two keys by one target.
var (
	durableRegistryRenameNative = renameDurableRegistryKeyNative
	durableRegistryDeleteNative = func(place registryfile.Place) error {
		return exec.Command("reg", "delete", place.Key(), "/f").Run()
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

// nativeRegistryKey gives the place that Windows has for place, which in a validation run lies in the
// sandbox, and says whether there is a key.
func nativeRegistryKey(place registryfile.Place, boundary legacyValidationBoundary) (registryfile.Place, bool, error) {
	if boundary.context != nil {
		native, err := durableRegistryNativeKey(place.Key(), boundary)
		if err != nil {
			return registryfile.Place{}, false, err
		}
		if place, err = registryfile.ImportPlace(native); err != nil {
			return registryfile.Place{}, false, err
		}
	}
	if !place.Possible() {
		return place, false, nil
	}
	exists, err := registryImportQueryNative(place)
	if err != nil {
		return place, false, fmt.Errorf("inspect registry key %s: %w", place.Key(), err)
	}
	return place, exists, nil
}

// durableLegacyRegistryStates gives the state of the target now, and the one that a revert puts back. A
// restore asks here too before it writes, and goes on only when the two are the same.
func durableLegacyRegistryStates(entry JournalEntry, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, durableLegacyRevertState, error) {
	switch entry.RestoreType {
	case "registry-set":
		return durableRegistryValueStates(entry, boundary)
	case "registry-import":
		place, data, exists, err := legacyRegistryKeyCopy(entry, boundary)
		if err != nil {
			return durableLegacyRevertState{}, durableLegacyRevertState{}, err
		}
		now, _, err := exportDurableRegistryKeyAs(place, place, workRoot, boundary)
		if err != nil {
			return durableLegacyRevertState{}, durableLegacyRevertState{}, unusableCopy(entry, err)
		}
		if !exists {
			return now, absentDurableRegistryState("registry-key"), nil
		}
		if data, err = spelledAs(data, place, boundary); err != nil {
			return durableLegacyRevertState{}, durableLegacyRevertState{}, err
		}
		return now, registryKeyState(data, place), nil
	default:
		return durableLegacyRevertState{}, durableLegacyRevertState{}, fmt.Errorf("unsupported durable registry revert type %q", entry.RestoreType)
	}
}

// spelledAs gives the copy of a key with the spelling of place. An engine up to 2.37.0 wrote the key as
// the target spelled it.
func spelledAs(data []byte, place registryfile.Place, boundary legacyValidationBoundary) ([]byte, error) {
	if boundary.context != nil {
		return registryfile.RewriteSubtree(data, place.Key(), place.Key())
	}
	if moved, err := registryfile.MoveExport(data, place.Key(), place.Key()); err == nil {
		return moved, nil
	}
	return data, nil
}

// earlierRegistryKey gives the copy of the key at place that the restore made.
func earlierRegistryKey(entry JournalEntry, place registryfile.Place, boundary legacyValidationBoundary) ([]byte, error) {
	_, data, _, err := legacyRegistryKeyCopy(entry, boundary)
	if err != nil {
		return nil, err
	}
	return spelledAs(data, place, boundary)
}

// replaceDurableLegacyRegistryState gives a value its earlier state, or deletes a key that the
// restore created. The last read before the write goes into the revert backup. What cannot be
// copied stays as it is, and the error names it.
func replaceDurableLegacyRegistryState(
	entry JournalEntry, prepared durableLegacyRevertPrepared, workRoot string, boundary legacyValidationBoundary,
) error {
	if entry.RestoreType == "registry-import" {
		place, err := registryfile.ImportPlace(entry.TargetPath)
		if err != nil {
			return err
		}
		state, data, err := exportDurableRegistryKeyAs(place, place, workRoot, boundary)
		if err != nil || state.same(prepared.Desired) {
			return err
		}
		if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-key.reg", data); err != nil {
			return err
		}
		if err := deleteDurableLegacyRegistryKey(place, boundary); err != nil {
			return fmt.Errorf("%w. The restore created this key. Delete it, or let Endstate delete it, then revert again", err)
		}
		return nil
	}
	return replaceDurableRegistryValue(entry, prepared, boundary)
}

func durableLegacyRegistryScratchTargets(entry JournalEntry, suffix string) (string, string, error) {
	if entry.RestoreType != "registry-import" || !entry.BackupCreated || entry.BackupPath == "" {
		return "", "", nil
	}
	place, err := legacyRegistryKeyPlace(entry)
	if err != nil {
		return "", "", err
	}
	stage, held, err := place.Scratch(suffix)
	if err != nil {
		return "", "", err
	}
	return stage.Key(), held.Key(), nil
}

// finishLegacyRegistryExchange goes on with an exchange that stopped while it held the key, by the
// names in its record, whatever became of the copy since. When it cannot read the stage, or the stage is
// not the earlier key, the held key goes back.
func finishLegacyRegistryExchange(prepared durableLegacyRevertPrepared, workRoot string, boundary legacyValidationBoundary) error {
	stage, held := registryfile.RecordedPlace(prepared.StagePath), registryfile.RecordedPlace(prepared.HeldPath)
	target := held.ScratchTarget()
	if _, exists, err := nativeRegistryKey(target, boundary); err != nil || exists {
		return err
	}
	if _, exists, err := nativeRegistryKey(held, boundary); err != nil || !exists {
		return err
	}
	if state, _, err := exportDurableRegistryKeyAs(stage, target, workRoot, boundary); err != nil || !state.same(prepared.Desired) {
		return returnHeldLegacyRegistryKey(held, target, boundary)
	}
	return releaseLegacyRegistryStage(stage, held, target, boundary)
}

// releaseLegacyRegistryStage makes the stage the target. When Windows refuses it, the held key goes
// back, so that the key is never left away.
func releaseLegacyRegistryStage(stage, held, target registryfile.Place, boundary legacyValidationBoundary) error {
	err := renameDurableRegistryKey(stage, target, boundary)
	if err == nil {
		return nil
	}
	if _, exists, heldErr := nativeRegistryKey(held, boundary); heldErr != nil || exists {
		err = errors.Join(err, heldErr, returnHeldLegacyRegistryKey(held, target, boundary))
	}
	return err
}

// HeldKeyError stops a revert because Windows does not give the replaced key its name back. When
// there is a key at the target again, the next revert goes on. Else only the person can end that.
type HeldKeyError struct {
	Held, Target registryfile.Place
	MadeAgain    bool
	Err          error
}

func (e *HeldKeyError) Error() string {
	if e.MadeAgain {
		return fmt.Sprintf("%v. There is a registry key at %s again. Revert again", e.Err, e.Target.Key())
	}
	return fmt.Sprintf("%v. The key that was at %s is at %s now. Rename it, then revert again", e.Err, e.Target.Key(), e.Held.Key())
}

func (e *HeldKeyError) Unwrap() error { return e.Err }

func returnHeldLegacyRegistryKey(held, target registryfile.Place, boundary legacyValidationBoundary) error {
	if err := renameDurableRegistryKey(held, target, boundary); err != nil {
		_, exists, queryErr := nativeRegistryKey(target, boundary)
		return &HeldKeyError{Held: held, Target: target, MadeAgain: queryErr == nil && exists, Err: err}
	}
	return nil
}

// legacyRegistryKeyIsBack says whether the key has the earlier state in the record of a stopped revert.
// The record leaves out some lines of a text, and a stage from the copy has them all. So the key is not
// back when it differs from such a stage.
func legacyRegistryKeyIsBack(prepared durableLegacyRevertPrepared, workRoot string, boundary legacyValidationBoundary) bool {
	place := registryfile.RecordedPlace(prepared.HeldPath).ScratchTarget()
	now, _, err := exportDurableRegistryKeyAs(place, place, workRoot, boundary)
	if err != nil || !now.same(prepared.Desired) {
		return false
	}
	staged, _, err := exportDurableRegistryKeyAs(registryfile.RecordedPlace(prepared.StagePath), place, workRoot, boundary)
	return err == nil && (staged.same(now) || !staged.same(prepared.Desired))
}

// keepRefusedRegistryKey is the outcome for a key whose target a restore refuses. A revert changes nothing
// there. It only asks Windows which keys of the record of a stopped revert there are, and the reason says
// what is there, not what it is worth.
func keepRefusedRegistryKey(entry JournalEntry, prepared durableLegacyRevertPrepared, boundary legacyValidationBoundary) RevertResult {
	reason := "Endstate does not undo a registry key with this path. The restore "
	if !entry.BackupCreated || entry.BackupPath == "" {
		reason += "made no copy"
	} else {
		reason += "put its copy at " + entry.BackupPath
		var lost lostCopyError
		if _, err := boundary.existingBackup(entry.BackupPath); errors.As(err, &lost) {
			reason += ", and nothing is there now"
		}
	}
	hive, path, _ := registryfile.SplitKey(entry.TargetPath)
	if target := registryfile.RecordedPlace(hive + `\` + path); hive == "HKCU" {
		if _, exists, err := nativeRegistryKey(target, boundary); err == nil && !exists {
			reason += `. There is no registry key at the target "` + target.Key() + `" now`
		}
	}
	for _, name := range []string{prepared.StagePath, prepared.HeldPath} {
		if name == "" {
			continue
		}
		place := registryfile.RecordedPlace(name)
		_, exists, err := nativeRegistryKey(place, boundary)
		if err != nil {
			reason += ". The record of a stopped revert names the registry key " + place.Key() + ", and Windows does not say whether it is there"
		} else if exists {
			reason += ". The record of a stopped revert names the registry key " + place.Key() + ", which is there now"
		}
	}
	return RevertResult{Target: entry.TargetPath, Action: "kept", Reason: reason, Refused: true}
}

// keepLegacyRegistryKey is lostRevertResult for a key beside which a stopped revert left other keys. A
// stage that is the whole earlier key can be the last copy of it, so it stays.
func keepLegacyRegistryKey(entry JournalEntry, prepared durableLegacyRevertPrepared, lost lostCopyError, workRoot string, boundary legacyValidationBoundary) RevertResult {
	result := lostRevertResult(entry, lost)
	stage, held := registryfile.RecordedPlace(prepared.StagePath), registryfile.RecordedPlace(prepared.HeldPath)
	scratch := []registryfile.Place{held, stage}
	if staged, _, err := exportDurableRegistryKeyAs(stage, held.ScratchTarget(), workRoot, boundary); err == nil && staged.same(prepared.Desired) {
		result.Reason += ". The registry key " + stage.Key() + ", which a stopped revert made from that content, stays"
		scratch = scratch[:1]
	}
	result.MovedAside = discardLegacyRegistryScratch(entry, scratch, held.ScratchTarget(), workRoot, boundary)
	return result
}

// discardLegacyRegistryScratch deletes keys that a revert put beside a target, and names each one that
// it cannot read, save or delete. The target needs none of them, so the revert goes on.
func discardLegacyRegistryScratch(
	entry JournalEntry, scratch []registryfile.Place, target registryfile.Place, workRoot string, boundary legacyValidationBoundary, saved ...durableLegacyRevertState,
) (left []string) {
	for _, place := range scratch {
		if err := deleteLegacyRegistryScratch(entry, place, target, workRoot, boundary, saved...); err != nil {
			left = append(left, place.Key())
		}
	}
	return left
}

// deleteLegacyRegistryScratch is the only function that deletes a key beside a target. It reads the key,
// and saves what the key has unless it is one of the states in saved, which are somewhere else too. A key
// that it cannot read or save stays.
func deleteLegacyRegistryScratch(
	entry JournalEntry, scratch, target registryfile.Place, workRoot string, boundary legacyValidationBoundary, saved ...durableLegacyRevertState,
) error {
	state, data, err := exportDurableRegistryKeyAs(scratch, target, workRoot, boundary)
	if err != nil || state.Kind == "absent" {
		return err
	}
	if !slices.ContainsFunc(saved, state.same) {
		if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-key.reg", data); err != nil {
			return err
		}
	}
	return deleteDurableLegacyRegistryKey(scratch, boundary)
}

// applyDurableLegacyRegistryImportSwap puts the earlier key back. Like the revert of a file, it goes on
// from any state that a stopped revert or an app left, because it copies each key that it replaces. A
// refusal would come again on every later revert. left names what it could not delete beside the key.
func applyDurableLegacyRegistryImportSwap(
	entry JournalEntry, prepared durableLegacyRevertPrepared, index int, workRoot string, boundary legacyValidationBoundary,
) (left, cut []string, _ error) {
	place, err := registryfile.ImportPlace(entry.TargetPath)
	if err != nil {
		return nil, nil, err
	}
	stage, held := registryfile.RecordedPlace(prepared.StagePath), registryfile.RecordedPlace(prepared.HeldPath)
	target, _, err := exportDurableRegistryKeyAs(place, place, workRoot, boundary)
	if err != nil {
		return nil, nil, err
	}
	saved := target
	if !target.same(prepared.Desired) {
		if err := deleteLegacyRegistryScratch(entry, held, place, workRoot, boundary); err != nil {
			return nil, nil, err // it is in the way of the exchange
		}
		staged, _, err := exportDurableRegistryKeyAs(stage, place, workRoot, boundary)
		if err != nil {
			return nil, nil, err
		}
		if !staged.same(prepared.Desired) {
			if err := deleteLegacyRegistryScratch(entry, stage, place, workRoot, boundary); err != nil {
				return nil, nil, err
			}
			if err := stageDurableLegacyRegistryImport(entry, prepared, stage, place, workRoot, boundary); err != nil {
				return nil, nil, err
			}
		}
		// Staging takes time, so the copy is of the key as it is now.
		target, data, err := exportDurableRegistryKeyAs(place, place, workRoot, boundary)
		if err != nil {
			return nil, nil, err
		}
		if target.Kind != "absent" {
			if _, err := boundary.replaced.SaveRecord(entry.TargetPath, "current-key.reg", data); err != nil {
				return nil, nil, err
			}
			if copied, err := earlierRegistryKey(entry, place, boundary); err == nil {
				cut = registryfile.CutTexts(copied, data)
			}
			if err := renameDurableRegistryKey(place, held, boundary); err != nil {
				return nil, nil, err
			}
			if err := durableRevertCheckpoint("after_registry_target_held", index); err != nil {
				return nil, nil, err
			}
		}
		if err := releaseLegacyRegistryStage(stage, held, place, boundary); err != nil {
			return nil, nil, err
		}
		actual, _, err := exportDurableRegistryKeyAs(place, place, workRoot, boundary)
		if err != nil {
			return nil, nil, err
		}
		if !actual.same(prepared.Desired) {
			return nil, nil, fmt.Errorf("legacy registry revert target %q does not match its recorded prior state", entry.TargetPath)
		}
		saved = target
	}
	return discardLegacyRegistryScratch(entry, []registryfile.Place{held, stage}, place, workRoot, boundary, saved), cut, nil
}

func stageDurableLegacyRegistryImport(
	entry JournalEntry, prepared durableLegacyRevertPrepared, stage, target registryfile.Place, workRoot string, boundary legacyValidationBoundary,
) error {
	_, data, _, err := legacyRegistryKeyCopy(entry, boundary)
	if err != nil {
		return err
	}
	native, _, err := nativeRegistryKey(stage, boundary)
	if err != nil {
		return err
	}
	file, err := putBackRegistryCopy(data, target.Key(), native.Key())
	if err != nil {
		return damagedCopy(entry, err)
	}
	path := filepath.Join(workRoot, fmt.Sprintf("entry-%06d-registry-stage.reg", prepared.EntryIndex))
	if err := safepath.AtomicWriteFile(path, file, 0o600); err != nil {
		return err
	}
	defer os.Remove(path)
	if err = registryImportApplyNative(path); err != nil {
		err = fmt.Errorf("cannot import registry file %s: %w", path, err)
	}
	state, _, readErr := exportDurableRegistryKeyAs(stage, target, workRoot, boundary)
	if readErr != nil || state.same(prepared.Desired) {
		return errors.Join(err, readErr)
	}
	if err == nil {
		err = errors.New("staged registry import does not match recorded desired state")
	}
	return errors.Join(err, deleteLegacyRegistryScratch(entry, stage, target, workRoot, boundary))
}

// exportDurableRegistryKeyAs exports the key at actual as if it were at semantic. A key that Endstate
// cannot read there keeps the bytes and the name of its export: it differs from every earlier state,
// so a revert copies it and goes on.
func exportDurableRegistryKeyAs(actual, semantic registryfile.Place, workRoot string, boundary legacyValidationBoundary) (durableLegacyRevertState, []byte, error) {
	native, exists, err := nativeRegistryKey(actual, boundary)
	if err != nil {
		return durableLegacyRevertState{}, nil, err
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
	if err := registryImportExportNative(native, path); err != nil {
		return durableLegacyRevertState{}, nil, fmt.Errorf("capture registry key %s: %w", actual.Key(), err)
	}
	data, _, err := safepath.ReadRegularFile(filepath.Clean(path))
	if err != nil {
		return durableLegacyRevertState{}, nil, err
	}
	if boundary.context != nil {
		if data, err = registryfile.RewriteSubtree(data, native.Key(), semantic.Key()); err != nil {
			return durableLegacyRevertState{}, nil, err
		}
	} else if actual != semantic {
		if moved, err := registryfile.MoveExport(data, actual.Key(), semantic.Key()); err == nil {
			data = moved
		}
	}
	return registryKeyState(data, semantic), data, nil
}

func renameDurableRegistryKey(source, destination registryfile.Place, boundary legacyValidationBoundary) error {
	nativeSource, _, err := nativeRegistryKey(source, boundary)
	if err != nil {
		return err
	}
	nativeDestination, _, err := nativeRegistryKey(destination, boundary)
	if err != nil {
		return err
	}
	if err := durableRegistryRenameNative(nativeSource, nativeDestination); err != nil {
		return fmt.Errorf("rename registry key %s to %s: %w", source.Key(), destination.Key(), err)
	}
	return nil
}

// deleteDurableLegacyRegistryKey deletes the key at place, if there is one.
func deleteDurableLegacyRegistryKey(place registryfile.Place, boundary legacyValidationBoundary) error {
	native, exists, err := nativeRegistryKey(place, boundary)
	if err != nil || !exists {
		return err
	}
	if err := durableRegistryDeleteNative(native); err != nil {
		if _, exists, queryErr := nativeRegistryKey(place, boundary); queryErr != nil || exists {
			return errors.Join(fmt.Errorf("cannot delete registry key %s: %w", place.Key(), err), queryErr)
		}
	}
	return nil
}

// registryKeyState gives the state of a key that was read in this run, from its export as the one of
// place. An export that cannot be parsed counts by its bytes.
func registryKeyState(export []byte, place registryfile.Place) durableLegacyRevertState {
	state := digestDurableRegistryExport(export)
	content, err := registryfile.Content(export, place.Key())
	if err != nil {
		content = string(export)
	}
	sum := sha256.Sum256([]byte(content))
	state.exact = hex.EncodeToString(sum[:])
	return state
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
