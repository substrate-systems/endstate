// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings/kconfig/kconfigtest"
)

// A crash after the integer write leaves the new number behind. Recovery must put
// back exactly what was there, also a number outside the reviewed range, and
// leave the other keys of the group alone.
func TestKConfigRecoversAnInterruptedIntegerMutation(t *testing.T) {
	for _, test := range []struct {
		name, before, pinned string
	}{
		{"prior absence", "[Daemon]\nAutolock=true\n", "[Daemon]\nAutolock=true\nLockGrace=300\n"},
		{"prior in range", "[Daemon]\nLockGrace=5\nAutolock=true\n", "[Daemon]\nLockGrace=300\nAutolock=true\n"},
		{"prior out of range", "[Daemon]\nLockGrace=7200\nAutolock=true\n", "[Daemon]\nLockGrace=300\nAutolock=true\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			session := kconfigtest.New(t)
			session.Write("kscreenlockerrc", test.before)
			ctx := desktopsettings.WithBackend(context.Background(), kconfig.New(session.Host()))
			state := t.TempDir()
			guard, err := BeginLive(ctx, state, "integer-interrupted", nil)
			if err != nil {
				t.Fatal(err)
			}
			root, err := guard.CreateTransactionRoot("capture-lock-grace")
			if err != nil {
				t.Fatal(err)
			}
			target := lockGraceTarget()
			desired := integerOf(300)
			prepared, err := PrepareSnapshots(ctx, SnapshotRequest{TransactionRoot: root, Set: &MaterializedSet{Actions: []Action{{Kind: ActionDesktopValue, Strategy: "desktop-value", Target: target.Identity(), DesktopTarget: &target, DesktopValue: &desired, SnapshotRequired: true}}}})
			if err != nil {
				t.Fatal(err)
			}
			lineage := testJournalLineage()
			lineage.RunID, lineage.CaptureID = "integer-interrupted", "capture-lock-grace"
			intent, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
			if err != nil {
				t.Fatal(err)
			}
			if got := intent.Actions()[0].DesktopTarget; got.Min == nil || *got.Min != 0 {
				t.Fatalf("the persisted target lost its zero minimum: %+v", got)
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
			if got := session.Content("kscreenlockerrc"); got != test.pinned {
				t.Fatalf("interruption left %q, want %q", got, test.pinned)
			}
			if err := guard.Close(); err != nil {
				t.Fatal(err)
			}

			recovered, err := BeginLive(ctx, state, "recover-lock-grace", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer recovered.Close()
			if got := session.Content("kscreenlockerrc"); got != test.before {
				t.Fatalf("recovery left %q, want %q", got, test.before)
			}
			if len(session.Rejected) != 0 || len(session.Execs) != 2 {
				t.Fatalf("tool runs=%d rejected=%q", len(session.Execs), session.Rejected)
			}
			marker, err := readJournalMarkerFile(root, journalMarkerPath(filepath.Join(root, "journal"), JournalRolledBack, intent.Digest()), intent)
			if err != nil || marker.State() != JournalRolledBack {
				t.Fatalf("recovery terminal state: %+v %v", marker, err)
			}
		})
	}
}
