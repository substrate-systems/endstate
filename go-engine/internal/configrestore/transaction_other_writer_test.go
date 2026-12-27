// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The first check of all targets is over when an app saves one of them. No copy holds what it wrote,
// so the restore must look again right before it deletes or replaces that target.
func TestATransactionKeepsATargetThatAnAppWroteAfterTheFirstCheck(t *testing.T) {
	fixture := prepareFileTransactionFixture(t, true)
	executor := NewTransactionExecutor()
	executor.checkpoint = func(_ context.Context, phase transactionPhase, _ int, target string) error {
		if phase == transactionPhaseBeforeCommitAction && target == fixture.deleteTarget {
			writeTestFile(t, target, "the app wrote this")
		}
		return nil
	}
	result, err := executor.Execute(context.Background(), TransactionRequest{Prepared: fixture.prepared, Intent: fixture.intent})
	if err == nil || result.Status() == TransactionRestored {
		t.Errorf("Execute() = %q, %v, want a failure", result.Status(), err)
	}
	assertTestFile(t, fixture.deleteTarget, "the app wrote this")
	assertTestFile(t, fixture.copyTarget, `{"copied":false}`)
	assertTestFile(t, fixture.writeTarget, `{"written":false}`)
}

// An undo whose copy is damaged cannot bring the earlier content back. It must find that out before it
// removes anything, or neither state is left.
func TestAnUndoWithADamagedCopyRemovesNothing(t *testing.T) {
	for name, had := range map[string]string{"the target was a file": "", "the target was a folder": "settings.txt"} {
		t.Run(name, func(t *testing.T) {
			transactionRoot := t.TempDir()
			source, target := filepath.Join(t.TempDir(), "source"), filepath.Join(t.TempDir(), "target")
			writeTestFile(t, filepath.Join(source, "added.txt"), "added")
			writeTestFile(t, filepath.Join(target, had), "earlier")
			prepared, err := PrepareSnapshots(context.Background(), SnapshotRequest{
				Set: &MaterializedSet{Actions: []Action{{
					Kind: ActionCopy, Strategy: "copy", Source: source, Target: target, SourceIsDirectory: true, SnapshotRequired: true,
				}}},
				TransactionRoot: transactionRoot,
			})
			if err != nil {
				t.Fatal(err)
			}
			intent, err := PersistJournalIntent(context.Background(), JournalIntentRequest{
				Prepared: prepared, TransactionRoot: transactionRoot, Lineage: testJournalLineage(),
			})
			if err != nil {
				t.Fatal(err)
			}
			executor := NewTransactionExecutor()
			executor.checkpoint = func(_ context.Context, phase transactionPhase, _ int, _ string) error {
				if phase != transactionPhaseBeforeCommittedMarker {
					return nil
				}
				backup := filepath.Join(intent.Actions()[0].Prior.BackupPath, had)
				if err := os.Chmod(backup, 0o600); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, backup, "damaged")
				return errors.New("the restore stops here")
			}
			result, err := executor.Execute(context.Background(), TransactionRequest{Prepared: prepared, Intent: intent})
			if err == nil || result.Status() != TransactionRollbackFailed {
				t.Errorf("Execute() = %q, %v, want a failed undo", result.Status(), err)
			}
			assertTestFile(t, filepath.Join(target, "added.txt"), "added")
		})
	}
}
