// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// commitStoredCopy commits a copy transaction that replaces a file holding
// prior with desired, and returns the target.
func commitStoredCopy(t *testing.T, guard *Guard, runID, captureID, prior, desired string) string {
	t.Helper()
	ctx := context.Background()
	root, err := guard.CreateTransactionRoot(captureID)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	target := filepath.Join(directory, "settings.json")
	source := filepath.Join(directory, "desired.json")
	if err := os.WriteFile(target, []byte(prior), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte(desired), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareSnapshots(ctx, SnapshotRequest{
		Set: &MaterializedSet{Actions: []Action{{
			Kind: ActionCopy, Strategy: "copy", Source: source, Target: target, SourceMode: 0o600, SnapshotRequired: true,
		}}}, TransactionRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	lineage := testJournalLineage()
	lineage.RunID, lineage.CaptureID = runID, captureID
	intent, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
	if err != nil {
		t.Fatal(err)
	}
	result, err := ExecuteConfigSetTransaction(ctx, TransactionRequest{Prepared: prepared, Intent: intent})
	if err != nil || result.Status() != TransactionRestored {
		t.Fatalf("commit transaction = %+v, %v", result, err)
	}
	return target
}

func backupContents(t *testing.T, backup *restore.RevertBackup) []string {
	t.Helper()
	var contents []string
	err := filepath.WalkDir(backup.Dir(), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		data, err := os.ReadFile(path)
		contents = append(contents, string(data))
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return contents
}

// A revert replaces the file the restore wrote. The restored bytes must survive
// in the revert's backup folder, so undoing a restore never destroys the state
// the user had before the undo.
func TestRevertGenerationMemberKeepsTheReplacedFileInTheBackup(t *testing.T) {
	ctx := context.Background()
	guard, err := BeginLive(ctx, t.TempDir(), "apply-keep", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = guard.Close() })
	target := commitStoredCopy(t, guard, "apply-keep", "capture-keep", "before", "after")
	runs, err := guard.ActiveStoreRuns(ctx)
	if err != nil || len(runs) != 1 || len(runs[0].Members()) != 1 {
		t.Fatalf("ActiveStoreRuns() = %+v, %v", runs, err)
	}
	backup := testRevertBackup(t)
	if _, err := guard.RevertGenerationMember(ctx, runs[0].Members()[0], backup); err != nil {
		t.Fatalf("RevertGenerationMember() error = %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "before" {
		t.Fatalf("target after revert = %q, %v, want the prior bytes", data, err)
	}
	if got := backupContents(t, backup); len(got) != 1 || got[0] != "after" || !backup.Saved() {
		t.Fatalf("backup holds %q (saved %v), want the replaced bytes %q", got, backup.Saved(), "after")
	}
}

// A revert that deletes nothing and replaces nothing has nothing to keep and
// must not leave an empty folder that looks like a backup.
func TestRevertGenerationMemberWithNothingToReplaceLeavesNoBackup(t *testing.T) {
	ctx := context.Background()
	guard, err := BeginLive(ctx, t.TempDir(), "apply-empty", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = guard.Close() })
	commitStoredDelete(t, guard, "apply-empty", "capture-empty", "before")
	runs, err := guard.ActiveStoreRuns(ctx)
	if err != nil || len(runs) != 1 || len(runs[0].Members()) != 1 {
		t.Fatalf("ActiveStoreRuns() = %+v, %v", runs, err)
	}
	backup := testRevertBackup(t)
	if _, err := guard.RevertGenerationMember(ctx, runs[0].Members()[0], backup); err != nil {
		t.Fatalf("RevertGenerationMember() error = %v", err)
	}
	if _, err := os.Stat(backup.Dir()); !os.IsNotExist(err) || backup.Saved() {
		t.Fatalf("backup folder after a revert that replaced nothing: stat %v, saved %v", err, backup.Saved())
	}
}

func TestRevertGenerationMemberRequiresABackup(t *testing.T) {
	ctx := context.Background()
	guard, err := BeginLive(ctx, t.TempDir(), "apply-required", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = guard.Close() })
	target := commitStoredCopy(t, guard, "apply-required", "capture-required", "before", "after")
	runs, err := guard.ActiveStoreRuns(ctx)
	if err != nil || len(runs) != 1 || len(runs[0].Members()) != 1 {
		t.Fatalf("ActiveStoreRuns() = %+v, %v", runs, err)
	}
	if _, err := guard.RevertGenerationMember(ctx, runs[0].Members()[0], nil); err == nil {
		t.Fatal("RevertGenerationMember() ran without a backup")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "after" {
		t.Fatalf("target = %q, %v, want it untouched", data, err)
	}
}

// A stopped revert replaces a value that nothing knows, so it must have a copy of it. A read that
// fails once must not let the undo go on without one.
func TestAStoppedRevertReplacesNoValueWithoutACopy(t *testing.T) {
	const key, name = `HKCU\Software\Example`, "Setting"
	action := JournalAction{
		Kind: ActionRegistrySet, RegistryKey: key, RegistryValueName: name,
		Prior:   JournalActionState{Kind: StateAbsent, Digest: digestRegistrySnapshot(registrySnapshot{Key: key, ValueName: name})},
		Desired: JournalActionState{Kind: StateRegistryValue, Digest: digestRegistrySnapshot(registrySnapshot{Key: key, ValueName: name, Exists: true, ValueType: RegistryTypeSZ})},
	}
	binary := RegistryReadResult{Exists: true, ValueType: 3, Data: []byte{1, 0, 2}}
	registry := &memoryRegistryMutator{values: map[string]RegistryReadResult{key + "\x00" + name: binary}}

	if _, err := keepReplacedGenerationState(context.Background(), action, testRevertBackup(t), unreadableRegistry{registry}, true); err == nil {
		t.Error("a value that cannot be read counts as kept")
	}
	replaced := testRevertBackup(t)
	if _, err := keepReplacedGenerationState(context.Background(), action, replaced, registry, true); err != nil {
		t.Fatal(err)
	}
	copies, _ := filepath.Glob(filepath.Join(replaced.Dir(), "*", "current-registry.json"))
	if len(copies) != 1 {
		t.Fatalf("copies = %q", copies)
	}
	if kept, err := loadRegistrySnapshot(copies[0]); err != nil || kept.ValueType != 3 || !slices.Equal(kept.Data, binary.Data) {
		t.Errorf("the copy = %+v, %v", kept, err)
	}
}

type unreadableRegistry struct{ RegistryMutator }

func (unreadableRegistry) ReadValue(context.Context, string, string) (RegistryReadResult, error) {
	return RegistryReadResult{}, errors.New("access is denied")
}
