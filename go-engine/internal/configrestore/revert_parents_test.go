// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// commitCopyIntoNewFolders commits a copy whose target sits under folders the
// restore creates, nested as the given names, and returns those folders
// outermost first with the target.
func commitCopyIntoNewFolders(t *testing.T, guard *Guard, runID string, names ...string) ([]string, string) {
	t.Helper()
	ctx := context.Background()
	captureID := "capture-" + runID
	root, err := guard.CreateTransactionRoot(captureID)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	folder := base
	folders := make([]string, 0, len(names))
	for _, name := range names {
		folder = filepath.Join(folder, name)
		folders = append(folders, folder)
	}
	target := filepath.Join(folder, "settings.json")
	source := filepath.Join(base, "desired.json")
	if err := os.WriteFile(source, []byte("desired"), 0o600); err != nil {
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
	return folders, target
}

func lonelyMember(t *testing.T, guard *Guard) *StoreMember {
	t.Helper()
	runs, err := guard.ActiveStoreRuns(context.Background())
	if err != nil || len(runs) != 1 || len(runs[0].Members()) != 1 {
		t.Fatalf("ActiveStoreRuns() = %+v, %v", runs, err)
	}
	return runs[0].Members()[0]
}

func requireFileHolds(t *testing.T, path, want string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v, want %q", path, data, err, want)
	}
}

func requireGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("%s still exists or cannot be read: %v", path, err)
	}
}

// A revert removes only what the restore wrote. The restore created the folder
// for its file and the application then added a file of its own to it. Undo
// must delete the restored file, keep the folder with the application's file,
// and report the folder it kept, in the preview and in the live run alike. A
// revert that deleted the file first and then refused the folder would fail
// again on every retry.
func TestRevertKeepsARestoreCreatedFolderThatNowHoldsOtherFiles(t *testing.T) {
	for name, interrupted := range map[string]bool{
		"restored file still there":                  false,
		"a retry after the file was already deleted": true,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			guard, err := BeginLive(ctx, t.TempDir(), "apply-keep-parent", nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = guard.Close() })
			folders, target := commitCopyIntoNewFolders(t, guard, "apply-keep-parent", "app")
			folder := folders[0]
			appFile := filepath.Join(folder, "cache.db")
			if err := os.WriteFile(appFile, []byte("app data"), 0o600); err != nil {
				t.Fatal(err)
			}
			if interrupted {
				// What an earlier revert left behind: the file deleted, the member not recorded as reverted.
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
			}
			member := lonelyMember(t, guard)

			preview, err := guard.PreviewGenerationMemberRevert(ctx, member, nil)
			if err != nil {
				t.Fatalf("PreviewGenerationMemberRevert() error = %v", err)
			}
			if len(preview.Actions) != 1 || preview.Actions[0].Target != target || preview.Actions[0].KeptParent != folder {
				t.Fatalf("preview = %+v, want the restored file with kept parent %q", preview.Actions, folder)
			}
			requireFileHolds(t, appFile, "app data")

			live, err := guard.RevertGenerationMember(ctx, member, testRevertBackup(t))
			if err != nil {
				t.Fatalf("RevertGenerationMember() error = %v", err)
			}
			if len(live.Actions) != 1 || live.Actions[0].Target != target || live.Actions[0].KeptParent != folder || live.Actions[0].BackupUsed {
				t.Fatalf("live = %+v, want the restored file with kept parent %q", live.Actions, folder)
			}
			requireGone(t, target)
			requireFileHolds(t, appFile, "app data")

			runs, err := guard.ActiveStoreRuns(ctx)
			if err != nil || len(runs) != 0 {
				t.Fatalf("active runs after the revert = %+v, %v, want none to retry", runs, err)
			}
		})
	}
}

// Folders the restore created and nobody else touched go away with the file,
// the innermost first. When only an outer folder holds another file, the inner
// folder goes and the outer one stays, and the preview says the same.
func TestRevertRemovesOnlyTheRestoreCreatedFoldersThatAreEmpty(t *testing.T) {
	for name, tc := range map[string]struct {
		appFolder int // index of the folder that gets an application file; -1 for none
		kept      int // index of the folder the revert reports; -1 for none
	}{
		"nothing else wrote":            {appFolder: -1, kept: -1},
		"the outer folder holds a file": {appFolder: 0, kept: 0},
		"the inner folder holds a file": {appFolder: 1, kept: 1},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			guard, err := BeginLive(ctx, t.TempDir(), "apply-nested-parents", nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = guard.Close() })
			folders, target := commitCopyIntoNewFolders(t, guard, "apply-nested-parents", "outer", "inner")
			appFile := ""
			if tc.appFolder >= 0 {
				appFile = filepath.Join(folders[tc.appFolder], "cache.db")
				if err := os.WriteFile(appFile, []byte("app data"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			wantKept := ""
			if tc.kept >= 0 {
				wantKept = folders[tc.kept]
			}
			member := lonelyMember(t, guard)

			preview, err := guard.PreviewGenerationMemberRevert(ctx, member, nil)
			if err != nil || len(preview.Actions) != 1 || preview.Actions[0].KeptParent != wantKept {
				t.Fatalf("preview = %+v, %v, want kept parent %q", preview, err, wantKept)
			}
			live, err := guard.RevertGenerationMember(ctx, member, testRevertBackup(t))
			if err != nil || len(live.Actions) != 1 || live.Actions[0].KeptParent != wantKept {
				t.Fatalf("live = %+v, %v, want kept parent %q", live, err, wantKept)
			}
			requireGone(t, target)
			for index, folder := range folders {
				if index <= tc.kept {
					if _, err := os.Stat(folder); err != nil {
						t.Fatalf("folder %q should stay: %v", folder, err)
					}
				} else {
					requireGone(t, folder)
				}
			}
			if appFile != "" {
				requireFileHolds(t, appFile, "app data")
			}
		})
	}
}

// A failed or interrupted restore is rolled back through the same helpers, so
// the rollback keeps a created folder that holds other files and still
// verifies, instead of failing on it.
func TestRollbackKeepsACreatedFolderThatHoldsOtherFiles(t *testing.T) {
	ctx := context.Background()
	outer := filepath.Join(t.TempDir(), "outer")
	inner := filepath.Join(outer, "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outer, "cache.db"), []byte("app data"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept, err := removeRecordedTransactionParents(ctx, []string{outer, inner})
	if err != nil || kept != outer {
		t.Fatalf("removeRecordedTransactionParents() = %q, %v, want %q kept", kept, err, outer)
	}
	requireGone(t, inner)
	requireFileHolds(t, filepath.Join(outer, "cache.db"), "app data")
	if err := verifyRolledBackTransactionParents(ctx, []string{outer, inner}); err != nil {
		t.Fatalf("verifyRolledBackTransactionParents() = %v, want the kept folder accepted", err)
	}
	emptied := filepath.Join(t.TempDir(), "emptied")
	if err := os.Mkdir(emptied, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyRolledBackTransactionParents(ctx, []string{emptied}); err == nil {
		t.Fatal("verifyRolledBackTransactionParents() accepted an empty created folder that was left behind")
	}
}
