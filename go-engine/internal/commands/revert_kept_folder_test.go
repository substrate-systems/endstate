// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// restoreCopyThroughGuard records one generation-aware copy of source onto a
// target that does not exist yet, as one member of the guard's restore run.
func restoreCopyThroughGuard(t *testing.T, guard *configrestore.Guard, runID, source, target string) {
	t.Helper()
	ctx := context.Background()
	root, err := guard.CreateTransactionRoot("capture-" + runID)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := configrestore.PrepareSnapshots(ctx, configrestore.SnapshotRequest{
		Set: &configrestore.MaterializedSet{Actions: []configrestore.Action{{
			Kind: configrestore.ActionCopy, Strategy: "copy", Source: source, Target: target, SourceMode: 0o600, SnapshotRequired: true,
		}}}, TransactionRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	lineage := configRestoreTestLineage("capture-" + runID)
	lineage.RunID = runID
	intent, err := configrestore.PersistJournalIntent(ctx, configrestore.JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
	if err != nil {
		t.Fatal(err)
	}
	if transaction, err := configrestore.ExecuteConfigSetTransaction(ctx, configrestore.TransactionRequest{Prepared: prepared, Intent: intent}); err != nil || transaction.Status() != configrestore.TransactionRestored {
		t.Fatalf("transaction = %+v, %v", transaction, err)
	}
}

// On a fresh machine the restore creates the application's folder and then the
// application adds files of its own to it. Undo must delete what the restore
// wrote, keep the folder and the application's files, and say which folder it
// kept. The preview, the live run and a second run must agree.
func TestRunRevertKeepsAFolderThatHoldsOtherFilesAndReportsIt(t *testing.T) {
	ctx := context.Background()
	repoRoot := t.TempDir()
	stateDir := filepath.Join(repoRoot, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	guard, err := configrestore.BeginLive(ctx, stateDir, "apply-fresh-machine", nil)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(repoRoot, "home", "app")
	target := filepath.Join(folder, "settings.json")
	source := filepath.Join(repoRoot, "desired.json")
	if err := os.WriteFile(source, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	restoreCopyThroughGuard(t, guard, "apply-fresh-machine", source, target)
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(folder, "cache.db")
	if err := os.WriteFile(appFile, []byte("app data"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return repoRoot }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })

	previewData, envErr := RunRevert(RevertFlags{DryRun: true})
	if envErr != nil {
		t.Fatalf("preview: %+v", envErr)
	}
	preview, _ := decodeRevertWire(t, previewData)
	liveData, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("live revert: %+v", envErr)
	}
	live, _ := decodeRevertWire(t, liveData)

	for name, wire := range map[string]revertWire{"preview": preview, "live": live} {
		if len(wire.Results) != 1 || wire.Results[0].TargetPath != target {
			t.Fatalf("%s results = %+v, want the one restored file", name, wire.Results)
		}
		if reason := wire.Results[0].Reason; !strings.Contains(reason, folder) || !strings.Contains(reason, "keep") && !strings.Contains(reason, "kept") {
			t.Fatalf("%s reason = %q, want it to name the folder %q that stays", name, reason, folder)
		}
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("restored file after the revert: %v", err)
	}
	if data, err := os.ReadFile(appFile); err != nil || string(data) != "app data" {
		t.Fatalf("application file = %q, %v, want it untouched", data, err)
	}

	retryData, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("second revert: %+v", envErr)
	}
	if retry, keys := decodeRevertWire(t, retryData); len(retry.Results) != 0 || string(keys["revertedRestoreRunId"]) != "null" {
		t.Fatalf("second revert = %s, want nothing left to undo", keys)
	}
}

// Three config sets of one restore run share a folder: the oldest creates it
// and the two newer ones write into it. The live run undoes the newest first,
// so by the time it reaches the oldest the folder holds nothing of the restore
// and goes. The preview must name the same folders, in a second folder too,
// where an application added its own file and every run must keep it.
func TestRunRevertPreviewNamesTheFoldersTheLiveRunRemovesAcrossSets(t *testing.T) {
	repoRoot := t.TempDir()
	stateDir := filepath.Join(repoRoot, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	guard, err := configrestore.BeginLive(context.Background(), stateDir, "apply-three-sets", nil)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(repoRoot, "desired.json")
	if err := os.WriteFile(source, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(repoRoot, "first", "shared")
	appOwned := filepath.Join(repoRoot, "second", "app-owned")
	oldest := filepath.Join(shared, "oldest.json")
	middle := filepath.Join(shared, "middle.json")
	newest := filepath.Join(shared, "newest.json")
	appOwnedOldest := filepath.Join(appOwned, "oldest.json")
	appOwnedNewest := filepath.Join(appOwned, "newest.json")
	// One set per target, oldest first: the run's members revert in the opposite order.
	for _, target := range []string{oldest, middle, newest, appOwnedOldest, appOwnedNewest} {
		restoreCopyThroughGuard(t, guard, "apply-three-sets", source, target)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(appOwned, "cache.db")
	if err := os.WriteFile(appFile, []byte("app data"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return repoRoot }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })

	previewData, envErr := RunRevert(RevertFlags{DryRun: true})
	if envErr != nil {
		t.Fatalf("preview: %+v", envErr)
	}
	preview, _ := decodeRevertWire(t, previewData)
	liveData, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("live revert: %+v", envErr)
	}
	live, _ := decodeRevertWire(t, liveData)

	keeps := func(name string, wire revertWire) map[string]string {
		if len(wire.Results) != 5 {
			t.Fatalf("%s results = %+v, want the five restored files", name, wire.Results)
		}
		kept := map[string]string{}
		for _, item := range wire.Results {
			if strings.Contains(item.Reason, "keep") || strings.Contains(item.Reason, "kept") {
				kept[item.TargetPath] = item.Reason
			}
		}
		return kept
	}
	for name, wire := range map[string]revertWire{"preview": preview, "live": live} {
		kept := keeps(name, wire)
		if len(kept) != 1 || !strings.Contains(kept[appOwnedOldest], appOwned) {
			t.Fatalf("%s names kept folders %v, want only %s through %s", name, kept, appOwned, appOwnedOldest)
		}
	}
	if _, err := os.Lstat(shared); !os.IsNotExist(err) {
		t.Fatalf("shared folder after the revert: %v, want it removed with its last set", err)
	}
	if data, err := os.ReadFile(appFile); err != nil || string(data) != "app data" {
		t.Fatalf("application file = %q, %v, want it untouched", data, err)
	}
	retryData, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("second revert: %+v", envErr)
	}
	if retry, _ := decodeRevertWire(t, retryData); len(retry.Results) != 0 {
		t.Fatalf("second revert results = %+v, want nothing left to undo", retry.Results)
	}
}

// The newest member can be a legacy journal. It deletes its own file first, so
// the folder an older generation set created holds nothing of the restore by
// the time the live run reaches it, and the preview must say the same.
func TestRunRevertPreviewCountsALegacyMembersDeletionsWhenNamingKeptFolders(t *testing.T) {
	repoRoot := t.TempDir()
	stateDir := filepath.Join(repoRoot, "state")
	logsDir := filepath.Join(repoRoot, "logs")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	const runID = "apply-generation-then-legacy"
	guard, err := configrestore.BeginLive(context.Background(), stateDir, runID, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(repoRoot, "desired.json")
	if err := os.WriteFile(source, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(repoRoot, "home", "app")
	generationTarget := filepath.Join(folder, "generation.json")
	legacyTarget := filepath.Join(folder, "legacy.json")
	restoreCopyThroughGuard(t, guard, runID, source, generationTarget)
	legacyResults, err := restore.RunRestore([]restore.RestoreAction{{
		ID: "legacy", Type: "copy", Source: filepath.Base(source), Target: legacyTarget, Backup: true,
	}}, restore.RestoreOptions{ManifestDir: repoRoot, BackupDir: filepath.Join(stateDir, "backups", runID), RunID: runID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := restore.WriteJournal(logsDir, runID, "", repoRoot, "", legacyResults); err != nil {
		t.Fatal(err)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	originalRoot := resolveRepoRootFn
	resolveRepoRootFn = func() string { return repoRoot }
	t.Cleanup(func() { resolveRepoRootFn = originalRoot })

	previewData, envErr := RunRevert(RevertFlags{DryRun: true})
	if envErr != nil {
		t.Fatalf("preview: %+v", envErr)
	}
	preview, _ := decodeRevertWire(t, previewData)
	liveData, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("live revert: %+v", envErr)
	}
	live, _ := decodeRevertWire(t, liveData)
	for name, wire := range map[string]revertWire{"preview": preview, "live": live} {
		if len(wire.Results) != 2 {
			t.Fatalf("%s results = %+v, want the legacy and the generation file", name, wire.Results)
		}
		for _, item := range wire.Results {
			if strings.Contains(item.Reason, "keep") || strings.Contains(item.Reason, "kept") {
				t.Fatalf("%s keeps a folder for %s: %q, want the folder removed", name, item.TargetPath, item.Reason)
			}
		}
	}
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Fatalf("folder after the revert: %v, want it removed", err)
	}
}

// A registry entry that the restore created reports "deleted" like a created
// file, but its target is a registry key, so the folder set a preview carries
// must not take it: a validation run resolves every entry as a host path and
// fails the whole preview on a key.
func TestLegacyFilesystemDeletionsLeaveOutRegistryTargets(t *testing.T) {
	journal := &restore.Journal{Entries: []restore.JournalEntry{
		{TargetPath: filepath.Join("home", "app", "settings.json"), Action: "restored"},
		{TargetPath: `HKCU\Software\Example`, Action: "restored", RestoreType: "registry-import"},
		{TargetPath: `HKCU\Software\Example\Value`, Action: "restored", RestoreType: "registry-set"},
	}}
	planned := []restore.RevertResult{
		{Target: `HKCU\Software\Example\Value`, Action: "deleted"},
		{Target: `HKCU\Software\Example`, Action: "deleted"},
		{Target: filepath.Join("home", "app", "settings.json"), Action: "deleted"},
		{Target: filepath.Join("home", "app", "other.json"), Action: "reverted"},
	}
	got := legacyFilesystemDeletions(journal, planned)
	if len(got) != 1 || got[0] != filepath.Join("home", "app", "settings.json") {
		t.Fatalf("filesystem deletions = %v, want only the created file", got)
	}
}
