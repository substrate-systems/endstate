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
)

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
	root, err := guard.CreateTransactionRoot("capture-fresh-machine")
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
	lineage := configRestoreTestLineage("capture-fresh-machine")
	lineage.RunID = "apply-fresh-machine"
	intent, err := configrestore.PersistJournalIntent(ctx, configrestore.JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
	if err != nil {
		t.Fatal(err)
	}
	if transaction, err := configrestore.ExecuteConfigSetTransaction(ctx, configrestore.TransactionRequest{Prepared: prepared, Intent: intent}); err != nil || transaction.Status() != configrestore.TransactionRestored {
		t.Fatalf("transaction = %+v, %v", transaction, err)
	}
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
