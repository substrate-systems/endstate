// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func previewTreeState(t *testing.T, root string) map[string]string {
	t.Helper()
	state := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, _ := filepath.Rel(root, path)
		if entry.IsDir() {
			state[relative] = "dir"
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		state[relative] = fmt.Sprintf("%x", sha256.Sum256(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// A revert preview runs where a restore may have been interrupted. It must
// leave that interrupted work for the next live command: recovery rewrites
// targets, which a preview promises never to do.
func TestBeginPreviewLeavesInterruptedRestoreUntouchedAndRefusesMutation(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	first, err := BeginLive(ctx, stateDir, "apply-20260716-120000-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	root, err := first.CreateTransactionRoot("capture-example")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(target, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareSnapshots(ctx, SnapshotRequest{
		Set: &MaterializedSet{Actions: []Action{{
			Kind: ActionDeleteFile, Strategy: "delete-glob", Target: target, SnapshotRequired: true,
		}}},
		TransactionRoot: root,
	})
	if err != nil {
		t.Fatal(err)
	}
	lineage := testJournalLineage()
	lineage.RunID = "apply-20260716-120000-test"
	lineage.CaptureID = "capture-example"
	if _, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	before := previewTreeState(t, stateDir)

	preview, err := BeginPreviewWithBoundary(ctx, stateDir, nil, nil)
	if err != nil {
		t.Fatalf("BeginPreviewWithBoundary() = %v", err)
	}
	if _, err := preview.CreateTransactionRoot("capture-refused"); err == nil {
		t.Fatal("a preview guard created a transaction root")
	}
	// The interrupted run is unreadable until a live command recovers it. The
	// preview must say so, not report an empty history that reads as "nothing
	// to undo".
	// ErrRecoveryRequired lets a client tell it apart from an unreadable store.
	if runs, err := preview.ActiveStoreRuns(ctx); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("ActiveStoreRuns() = %v, %v, want ErrRecoveryRequired for the interrupted run", runs, err)
	}
	if err := preview.Close(); err != nil {
		t.Fatal(err)
	}
	if after := previewTreeState(t, stateDir); !reflect.DeepEqual(before, after) {
		t.Fatalf("a preview changed the store:\nbefore=%v\nafter=%v", before, after)
	}
	if content, _ := os.ReadFile(target); string(content) != "before" {
		t.Fatalf("a preview changed the target to %q", content)
	}
}

// With no store at all a preview must not create one, or the first undo
// preview on a fresh machine would leave state behind.
func TestBeginPreviewCreatesNothingWhenNoStoreExists(t *testing.T) {
	stateDir := t.TempDir()
	preview, err := BeginPreviewWithBoundary(context.Background(), stateDir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := preview.ActiveStoreRuns(context.Background())
	if err != nil || len(runs) != 0 {
		t.Fatalf("ActiveStoreRuns() = %v, %v, want no history", runs, err)
	}
	if err := preview.Close(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(stateDir); err != nil || len(entries) != 0 {
		t.Fatalf("a preview created %v in an empty state directory (%v)", entries, err)
	}
}

// Two undo previews can run together because they share the store lock. A
// crashed publication leaves a temp record; neither preview may remove it, or
// the second one fails on a file the first one deleted.
func TestConcurrentPreviewsLeavePublicationTempsAlone(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	live, err := BeginLive(ctx, stateDir, "apply-20260716-120000-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(stateDir, "config-restore", "v1", "legacy-members", ".store-record-1234567890.tmp")
	if err := os.WriteFile(temp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := previewTreeState(t, stateDir)

	const previews = 8
	errs := make(chan error, previews)
	for i := 0; i < previews; i++ {
		go func() {
			preview, err := BeginPreviewWithBoundary(ctx, stateDir, nil, nil)
			if err != nil {
				errs <- err
				return
			}
			defer preview.Close()
			runs, err := preview.ActiveStoreRuns(ctx)
			if err == nil && len(runs) != 0 {
				err = fmt.Errorf("preview listed %d runs in an empty store", len(runs))
			}
			errs <- err
		}()
	}
	for i := 0; i < previews; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("preview %d: %v", i, err)
		}
	}
	if after := previewTreeState(t, stateDir); !reflect.DeepEqual(before, after) {
		t.Fatalf("previews changed the store:\nbefore=%v\nafter=%v", before, after)
	}
}
