// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// revertWire is the revert data as a client reads it from the JSON envelope.
type revertWire struct {
	DryRun               bool    `json:"dryRun"`
	RevertedRestoreRunID *string `json:"revertedRestoreRunId"`
	RevertCount          int     `json:"revertCount"`
	SkipCount            int     `json:"skipCount"`
	FailCount            int     `json:"failCount"`
	BackupLocation       *string `json:"backupLocation"`
	Results              []struct {
		ID         string `json:"id"`
		Type       string `json:"type"`
		TargetPath string `json:"targetPath"`
		Status     string `json:"status"`
		Reason     string `json:"reason"`
	} `json:"results"`
}

// treeDifference names every path whose existence, mode or content differs.
func treeDifference(before, after map[string]string) []string {
	var changed []string
	for path, state := range before {
		if now, ok := after[path]; !ok {
			changed = append(changed, "removed "+path)
		} else if now != state {
			changed = append(changed, "modified "+path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			changed = append(changed, "created "+path)
		}
	}
	sort.Strings(changed)
	return changed
}

func decodeRevertWire(t *testing.T, data interface{}) (revertWire, map[string]json.RawMessage) {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var wire revertWire
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatalf("revert data %s: %v", encoded, err)
	}
	if err := json.Unmarshal(encoded, &keys); err != nil {
		t.Fatal(err)
	}
	return wire, keys
}

// treeSnapshot records every path under root with its mode and content digest,
// so a test can prove that a command wrote nothing: no target, journal, store
// record, backup or directory.
func treeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		if entry.IsDir() {
			snapshot[relative] = "dir " + info.Mode().String()
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snapshot[relative] = fmt.Sprintf("%s %x", info.Mode(), sha256.Sum256(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

type revertFixture struct {
	repoRoot    string
	sourceRunID string
	// prior maps each restored target to the content a revert puts back.
	prior map[string]string
	// skipped is a restore entry that changed nothing and has nothing to undo.
	skipped string
}

// newRevertFixture builds the restore history a revert reads. "store" adds a
// generation-aware member and a legacy journal; "registered" also registers the
// legacy journals in the store; "plain" has only a legacy journal and no store.
func newRevertFixture(t *testing.T, kind string) revertFixture {
	t.Helper()
	repoRoot := t.TempDir()
	stateDir := filepath.Join(repoRoot, "state")
	logsDir := filepath.Join(repoRoot, "logs")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fixture := revertFixture{repoRoot: repoRoot, sourceRunID: "apply-source-" + kind, prior: map[string]string{}}
	var guard *configrestore.Guard
	if kind != "plain" {
		var err error
		if guard, err = configrestore.BeginLive(context.Background(), stateDir, fixture.sourceRunID, nil); err != nil {
			t.Fatal(err)
		}
		generationTarget := filepath.Join(repoRoot, "generation-settings.json")
		if err := os.WriteFile(generationTarget, []byte("generation-prior"), 0o600); err != nil {
			t.Fatal(err)
		}
		fixture.prior[generationTarget] = "generation-prior"
		transactionRoot, err := guard.CreateTransactionRoot("capture-generation")
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := configrestore.PrepareSnapshots(context.Background(), configrestore.SnapshotRequest{
			Set: &configrestore.MaterializedSet{Actions: []configrestore.Action{{
				Kind: configrestore.ActionDeleteFile, Strategy: "delete-glob", Target: generationTarget, SnapshotRequired: true,
			}}},
			TransactionRoot: transactionRoot,
		})
		if err != nil {
			t.Fatal(err)
		}
		lineage := configRestoreTestLineage("capture-generation")
		lineage.RunID = fixture.sourceRunID
		intent, err := configrestore.PersistJournalIntent(context.Background(), configrestore.JournalIntentRequest{
			Prepared: prepared, TransactionRoot: transactionRoot, Lineage: lineage,
		})
		if err != nil {
			t.Fatal(err)
		}
		if transaction, err := configrestore.ExecuteConfigSetTransaction(context.Background(), configrestore.TransactionRequest{
			Prepared: prepared, Intent: intent,
		}); err != nil || transaction.Status() != configrestore.TransactionRestored {
			t.Fatalf("transaction = %+v, %v", transaction, err)
		}
	}

	// A copy that replaces an existing file leaves a backup; a copy that creates
	// the target has nothing to restore and is deleted on revert.
	replaced := filepath.Join(repoRoot, "replaced-settings.json")
	created := filepath.Join(repoRoot, "created-settings.json")
	source := filepath.Join(repoRoot, "desired.json")
	for path, content := range map[string]string{source: "desired", replaced: "legacy-prior"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fixture.prior[replaced] = "legacy-prior"
	fixture.prior[created] = ""
	fixture.skipped = filepath.Join(repoRoot, "skipped-settings.json")
	results, err := restore.RunRestore([]restore.RestoreAction{
		{ID: "replaced", Type: "copy", Source: filepath.Base(source), Target: replaced, Backup: true},
		{ID: "created", Type: "copy", Source: filepath.Base(source), Target: created, Backup: true},
		{ID: "skipped", Type: "copy", Source: "missing-source.json", Target: fixture.skipped},
	}, restore.RestoreOptions{
		ManifestDir: repoRoot, BackupDir: filepath.Join(stateDir, "backups", fixture.sourceRunID), RunID: fixture.sourceRunID,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := restore.WriteJournal(logsDir, fixture.sourceRunID, "", repoRoot, "", results); err != nil {
		t.Fatal(err)
	}
	if kind == "registered" {
		if _, err := guard.RegisterLegacyJournal(filepath.Join(logsDir, "restore-journal-"+fixture.sourceRunID+".json")); err != nil {
			t.Fatal(err)
		}
	}
	if guard != nil {
		if err := guard.Close(); err != nil {
			t.Fatal(err)
		}
		// A crashed publication leaves a temp record. A live command reconciles it;
		// a preview must leave it alone and still read the store.
		temp := filepath.Join(stateDir, "config-restore", "v1", "legacy-members", ".store-record-1234567890.tmp")
		if err := os.WriteFile(temp, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return repoRoot }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })
	return fixture
}

func (f revertFixture) targetsOnDisk(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	for target := range f.prior {
		if content, err := os.ReadFile(target); err == nil {
			found[target] = string(content)
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	return found
}

// The undo preview asks revert --dry-run what would change and then, once the
// user agrees, runs revert. The preview must change nothing, and the revert
// must then undo exactly the items the preview listed.
func TestRunRevertDryRunListsWhatRevertUndoesAndWritesNothing(t *testing.T) {
	for _, kind := range []string{"store", "registered", "plain"} {
		t.Run(kind, func(t *testing.T) {
			fixture := newRevertFixture(t, kind)
			restoredState := fixture.targetsOnDisk(t)
			before := treeSnapshot(t, fixture.repoRoot)

			var preview revertWire
			for attempt := 0; attempt < 2; attempt++ {
				got, envErr := RunRevert(RevertFlags{DryRun: true})
				if envErr != nil {
					t.Fatalf("dry run %d: %+v", attempt, envErr)
				}
				var keys map[string]json.RawMessage
				preview, keys = decodeRevertWire(t, got)
				if string(keys["backupLocation"]) != "null" {
					t.Fatalf("backupLocation = %s, want null", keys["backupLocation"])
				}
				if changed := treeDifference(before, treeSnapshot(t, fixture.repoRoot)); len(changed) > 0 {
					t.Fatalf("dry run %d changed files under the root: %v", attempt, changed)
				}
			}
			if !preview.DryRun || preview.RevertedRestoreRunID == nil || *preview.RevertedRestoreRunID != fixture.sourceRunID {
				t.Fatalf("preview identity = dryRun %v run %v, want dry run of %q", preview.DryRun, preview.RevertedRestoreRunID, fixture.sourceRunID)
			}
			if preview.RevertCount != len(fixture.prior) || preview.SkipCount != 1 || preview.FailCount != 0 || len(preview.Results) != len(fixture.prior)+1 {
				t.Fatalf("preview counts = %+v, want %d items to revert and one skipped", preview, len(fixture.prior))
			}
			for _, item := range preview.Results {
				_, undone := fixture.prior[item.TargetPath]
				wantStatus := map[bool]string{true: "dry-run", false: "skip"}[undone]
				if (!undone && item.TargetPath != fixture.skipped) || item.Status != wantStatus || item.Type != "revert" || item.ID == "" || item.Reason == "" {
					t.Fatalf("preview item = %+v, want status %q", item, wantStatus)
				}
			}
			if !reflect.DeepEqual(fixture.targetsOnDisk(t), restoredState) {
				t.Fatal("dry run changed a target file")
			}

			got, envErr := RunRevert(RevertFlags{})
			if envErr != nil {
				t.Fatalf("revert: %+v", envErr)
			}
			executed, _ := decodeRevertWire(t, got)
			if executed.DryRun || executed.RevertedRestoreRunID == nil || *executed.RevertedRestoreRunID != *preview.RevertedRestoreRunID {
				t.Fatalf("revert identity = dryRun %v run %v", executed.DryRun, executed.RevertedRestoreRunID)
			}
			if executed.RevertCount != preview.RevertCount || executed.SkipCount != preview.SkipCount || len(executed.Results) != len(preview.Results) {
				t.Fatalf("revert undid %d and skipped %d, the preview listed %d and %d", executed.RevertCount, executed.SkipCount, preview.RevertCount, preview.SkipCount)
			}
			for index, item := range executed.Results {
				wantStatus := map[string]string{"dry-run": "reverted", "skip": "skip"}[preview.Results[index].Status]
				if item.TargetPath != preview.Results[index].TargetPath || item.Status != wantStatus {
					t.Fatalf("revert item %d = %+v, preview listed %+v", index, item, preview.Results[index])
				}
			}
			for target, content := range fixture.prior {
				data, err := os.ReadFile(target)
				switch {
				case content == "" && !os.IsNotExist(err):
					t.Fatalf("created target %s still exists: %q, %v", target, data, err)
				case content != "" && (err != nil || string(data) != content):
					t.Fatalf("target %s = %q, %v, want %q", target, data, err, content)
				}
			}

			// With everything undone the preview reports nothing to undo.
			got, envErr = RunRevert(RevertFlags{DryRun: true})
			if envErr != nil {
				t.Fatalf("dry run after revert: %+v", envErr)
			}
			empty, keys := decodeRevertWire(t, got)
			if string(keys["revertedRestoreRunId"]) != "null" || empty.RevertCount != 0 || empty.SkipCount != 0 || empty.FailCount != 0 || len(empty.Results) != 0 {
				t.Fatalf("dry run after revert = %s, want no restore run and zero counts", keys)
			}
		})
	}
}

// testReplacedBackup returns a revert backup in a folder that the test owns.
func testReplacedBackup(t *testing.T) *restore.RevertBackup {
	t.Helper()
	backup, err := restore.NewRevertBackup(filepath.Join(t.TempDir(), "replaced"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

// An interrupted restore blocks the undo preview, because reading its history
// would need the recovery that a preview must not run. The error names that
// cause, so the GUI can tell the person to finish the restore first rather than
// report a broken store.
func TestRunRevertDryRunBlockedByInterruptedRestoreReportsRecoveryRequired(t *testing.T) {
	repoRoot := t.TempDir()
	stateDir := filepath.Join(repoRoot, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	guard, err := configrestore.BeginLive(context.Background(), stateDir, "apply-interrupted", nil)
	if err != nil {
		t.Fatal(err)
	}
	transactionRoot, err := guard.CreateTransactionRoot("capture-interrupted")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repoRoot, "settings.json")
	if err := os.WriteFile(target, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, err := configrestore.PrepareSnapshots(context.Background(), configrestore.SnapshotRequest{
		Set: &configrestore.MaterializedSet{Actions: []configrestore.Action{{
			Kind: configrestore.ActionDeleteFile, Strategy: "delete-glob", Target: target, SnapshotRequired: true,
		}}},
		TransactionRoot: transactionRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	lineage := configRestoreTestLineage("capture-interrupted")
	lineage.RunID = "apply-interrupted"
	if _, err := configrestore.PersistJournalIntent(context.Background(), configrestore.JournalIntentRequest{
		Prepared: prepared, TransactionRoot: transactionRoot, Lineage: lineage,
	}); err != nil {
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return repoRoot }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })
	before := treeSnapshot(t, repoRoot)

	_, envErr := RunRevert(RevertFlags{DryRun: true})
	if envErr == nil {
		t.Fatal("dry run of a store with an interrupted restore succeeded")
	}
	detail, _ := envErr.Detail.(map[string]string)
	if detail["reason"] != "recovery_required" {
		t.Fatalf("error detail = %#v, want reason recovery_required", envErr.Detail)
	}
	if changed := treeDifference(before, treeSnapshot(t, repoRoot)); len(changed) > 0 {
		t.Fatalf("blocked dry run changed files under the root: %v", changed)
	}
}
