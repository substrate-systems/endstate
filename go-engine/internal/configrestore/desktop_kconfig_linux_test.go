// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
)

func kconfigTestTarget() desktopsettings.Target {
	return desktopsettings.Target{File: "kwinrc", Group: "Windows", Key: "ElectricBorderMaximize", Type: "boolean"}
}

// kconfigPrepared prepares one KConfig action that sets the key to false.
func kconfigPrepared(t *testing.T, ctx context.Context, root string) (*PreparedSet, desktopsettings.Target) {
	t.Helper()
	target := kconfigTestTarget()
	off := false
	desired := desktopsettings.Value{Type: "boolean", Present: true, Value: &off}
	prepared, err := PrepareSnapshots(ctx, SnapshotRequest{TransactionRoot: root, Set: &MaterializedSet{Actions: []Action{{Kind: ActionDesktopValue, Strategy: "desktop-value", Target: target.Identity(), DesktopTarget: &target, DesktopValue: &desired, SnapshotRequired: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	return prepared, target
}

// kwriteconfig exits 0 when its own sync fails. Only the engine's fresh read of
// the file tells that nothing changed, so the transaction must not report success.
func TestKConfigWriteFailsWhenFreshReadDiffers(t *testing.T) {
	session := kconfigtest.New(t)
	const before = "[Windows]\nBorderSnapZone=10\n"
	session.Write("kwinrc", before)
	session.SilentExec = true
	ctx := desktopsettings.WithBackend(context.Background(), kconfig.New(session.Host()))
	root := t.TempDir()
	prepared, _ := kconfigPrepared(t, ctx, root)
	intent, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: testJournalLineage()})
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewTransactionExecutor().Execute(ctx, TransactionRequest{Prepared: prepared, Intent: intent})
	if err == nil || result.Status() != TransactionRolledBack {
		t.Fatalf("a write the file never showed was reported: result=%+v err=%v", result, err)
	}
	if len(session.Execs) != 1 || session.Content("kwinrc") != before {
		t.Fatalf("tool runs=%d file=%q", len(session.Execs), session.Content("kwinrc"))
	}
}

// A crash after kwriteconfig leaves the pinned value in the user's file. After a
// restart, recovery must remove that entry alone: the lines around it and the
// system default stay.
func TestKConfigRecoversInterruptedMutation(t *testing.T) {
	session := kconfigtest.New(t)
	const before = "[Windows]\nBorderSnapZone=10\n[Other]\nElectricBorderMaximize=true\n"
	session.Write("kwinrc", before)
	session.WriteSystem("kwinrc", "[Windows]\nElectricBorderMaximize=true\n")
	ctx := desktopsettings.WithBackend(context.Background(), kconfig.New(session.Host()))
	state := t.TempDir()
	guard, err := BeginLive(ctx, state, "kconfig-interrupted", nil)
	if err != nil {
		t.Fatal(err)
	}
	root, err := guard.CreateTransactionRoot("capture-border")
	if err != nil {
		t.Fatal(err)
	}
	prepared, _ := kconfigPrepared(t, ctx, root)
	lineage := testJournalLineage()
	lineage.RunID, lineage.CaptureID = "kconfig-interrupted", "capture-border"
	intent, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
	if err != nil {
		t.Fatal(err)
	}
	executor := NewTransactionExecutor()
	executor.checkpoint = func(_ context.Context, phase transactionPhase, _ int, _ string) error {
		if phase == transactionPhaseAfterCommitMutation {
			panic("simulated process interruption")
		}
		return nil
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("crash checkpoint did not run")
			}
		}()
		executor.Execute(ctx, TransactionRequest{Prepared: prepared, Intent: intent})
	}()
	pinned := "[Windows]\nBorderSnapZone=10\nElectricBorderMaximize=false\n[Other]\nElectricBorderMaximize=true\n"
	if got := session.Content("kwinrc"); got != pinned {
		t.Fatalf("interruption left %q, want %q", got, pinned)
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}

	recovered, err := BeginLive(ctx, state, "recover-border", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	if got := session.Content("kwinrc"); got != before {
		t.Fatalf("recovery left %q, want %q", got, before)
	}
	if len(session.Rejected) != 0 || len(session.Execs) != 2 {
		t.Fatalf("tool runs=%d rejected=%q", len(session.Execs), session.Rejected)
	}
	marker, err := readJournalMarkerFile(root, journalMarkerPath(filepath.Join(root, "journal"), JournalRolledBack, intent.Digest()), intent)
	if err != nil || marker.State() != JournalRolledBack {
		t.Fatalf("recovery terminal state: %+v %v", marker, err)
	}
}

// A third value written after the interruption belongs to someone else, so
// recovery stops and leaves the file alone.
func TestKConfigRecoveryLeavesAThirdValueAlone(t *testing.T) {
	session := kconfigtest.New(t)
	ctx := desktopsettings.WithBackend(context.Background(), kconfig.New(session.Host()))
	state := t.TempDir()
	guard, err := BeginLive(ctx, state, "kconfig-third", nil)
	if err != nil {
		t.Fatal(err)
	}
	root, err := guard.CreateTransactionRoot("capture-border")
	if err != nil {
		t.Fatal(err)
	}
	prepared, _ := kconfigPrepared(t, ctx, root)
	lineage := testJournalLineage()
	lineage.RunID, lineage.CaptureID = "kconfig-third", "capture-border"
	intent, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
	if err != nil {
		t.Fatal(err)
	}
	executor := NewTransactionExecutor()
	executor.checkpoint = func(_ context.Context, phase transactionPhase, _ int, _ string) error {
		if phase == transactionPhaseAfterCommitMutation {
			panic("simulated process interruption")
		}
		return nil
	}
	func() {
		defer func() { _ = recover() }()
		executor.Execute(ctx, TransactionRequest{Prepared: prepared, Intent: intent})
	}()
	const third = "[Windows]\nElectricBorderMaximize=true\n"
	session.Write("kwinrc", third)
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	if unexpected, err := BeginLive(ctx, state, "conflicting-recovery", nil); unexpected != nil || !errors.Is(err, ErrRecoveryRequired) || !errors.Is(err, desktopsettings.ErrConflict) {
		t.Fatalf("a third value bypassed the recovery stop: %v %v", unexpected, err)
	}
	if session.Content("kwinrc") != third || len(session.Execs) != 1 {
		t.Fatalf("recovery touched another owner's value: %q, %d tool runs", session.Content("kwinrc"), len(session.Execs))
	}
}
