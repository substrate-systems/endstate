// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// refusingDesktop answers like the desktop until it is gone.
type refusingDesktop struct {
	desktopTestBackend
	gone bool
}

func (b *refusingDesktop) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	if b.gone {
		return desktopsettings.Observation{}, desktopsettings.Refuse(desktopsettings.ReasonRuntimeUnavailable, "no GNOME session runs").NoSession(nil)
	}
	return b.desktopTestBackend.Read(ctx, target)
}

// commitFileAndDesktop restores one config set that holds a file and a desktop value.
func commitFileAndDesktop(t *testing.T, ctx context.Context, state string) (*Guard, string) {
	t.Helper()
	guard, err := BeginLive(ctx, state, "apply-mixed", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = guard.Close() })
	directory := t.TempDir()
	file, source := filepath.Join(directory, "settings.json"), filepath.Join(directory, "desired.json")
	for path, content := range map[string]string{file: "before", source: "after"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	target, value := desktopTestTarget(), false
	root, err := guard.CreateTransactionRoot("capture-mixed")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareSnapshots(ctx, SnapshotRequest{TransactionRoot: root, Set: &MaterializedSet{Actions: []Action{
		{Kind: ActionCopy, Strategy: "copy", Source: source, Target: file, SourceMode: 0o600, SnapshotRequired: true},
		{Kind: ActionDesktopValue, Strategy: "desktop-value", Target: target.Identity(), DesktopTarget: &target,
			DesktopValue: &desktopsettings.Value{Type: "boolean", Present: true, Value: &value}, SnapshotRequired: true},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	lineage := testJournalLineage()
	lineage.RunID, lineage.CaptureID = "apply-mixed", "capture-mixed"
	intent, err := PersistJournalIntent(ctx, JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := ExecuteConfigSetTransaction(ctx, TransactionRequest{Prepared: prepared, Intent: intent}); err != nil || result.Status() != TransactionRestored {
		t.Fatalf("transaction = %+v, %v", result, err)
	}
	return guard, file
}

func onlyActiveMember(t *testing.T, guard *Guard) *StoreMember {
	t.Helper()
	runs, err := guard.ActiveStoreRuns(context.Background())
	if err != nil || len(runs) != 1 || len(runs[0].Members()) != 1 {
		t.Fatalf("active runs = %+v, %v", runs, err)
	}
	return runs[0].Members()[0]
}

// A process that dies after the revert wrote the targets and before it published the
// record leaves the member active. The next revert finds every target undone and only
// publishes the record.
func TestRevertFinishesAfterAnInterruptionBeforeItsRecord(t *testing.T) {
	backend := &refusingDesktop{desktopTestBackend: desktopTestBackend{scope: "fixture/user-db", value: desktopsettings.Value{Type: "boolean"}}}
	ctx := desktopsettings.WithBackend(context.Background(), backend)
	state := t.TempDir()
	guard, file := commitFileAndDesktop(t, ctx, state)
	member := onlyActiveMember(t, guard)
	if _, err := guard.RevertGenerationMember(ctx, member, testRevertBackup(t)); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(state, "config-restore", "v1", "transactions", member.memberID, memberRevertedName)
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	writes := backend.writes
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	guard, err := BeginLive(ctx, state, "revert-again", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	if _, err := guard.RevertGenerationMember(ctx, onlyActiveMember(t, guard), testRevertBackup(t)); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if data, _ := os.ReadFile(file); string(data) != "before" || backend.value.Present || backend.writes != writes {
		t.Fatalf("rerun left file %q, value %+v, %d more writes", data, backend.value, backend.writes-writes)
	}
	if runs, err := guard.ActiveStoreRuns(ctx); err != nil || len(runs) != 0 {
		t.Fatalf("active runs after the rerun = %+v, %v", runs, err)
	}
}

// The store never records a pending change as undone: it stays active, the deferral is
// a record of its own, and the store with it stays valid for inspection.
func TestPendingRevertStaysActiveAndItsDeferralIsNoUndo(t *testing.T) {
	backend := &refusingDesktop{desktopTestBackend: desktopTestBackend{scope: "fixture/user-db", value: desktopsettings.Value{Type: "boolean"}}}
	ctx := desktopsettings.WithBackend(context.Background(), backend)
	state := t.TempDir()
	guard, file := commitFileAndDesktop(t, ctx, state)
	backend.gone = true

	var held *PendingRevert
	member := onlyActiveMember(t, guard)
	if _, err := guard.RevertGenerationMember(ctx, member, testRevertBackup(t)); !errors.As(err, &held) || !errors.Is(err, desktopsettings.ErrNoSession) {
		t.Fatalf("revert without a session: %v", err)
	}
	if target := desktopTestTarget(); len(held.Targets) != 2 || held.Targets[0] != target.Identity() || held.Targets[1] != file || held.Deferred() || held.Waits() {
		t.Fatalf("pending = %+v", held)
	}
	if data, _ := os.ReadFile(file); string(data) != "after" {
		t.Fatalf("a set that stays pending was partly undone: %q", data)
	}
	if err := guard.DeferRevert(ctx, held); err != nil {
		t.Fatal(err)
	}
	if deferred := onlyActiveMember(t, guard); !deferred.deferred {
		t.Fatal("the deferral record was not read back")
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
	if inspection, err := InspectStore(filepath.Join(state, "config-restore", "v1"), true); err != nil || inspection == nil {
		t.Fatalf("store with a deferral record: %+v, %v", inspection, err)
	}

	record := filepath.Join(state, "config-restore", "v1", "transactions", member.memberID, memberDeferredName)
	reverted := filepath.Join(filepath.Dir(record), memberRevertedName)
	content, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	// The one record can never stand in for the other.
	if err := os.WriteFile(reverted, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectStore(filepath.Join(state, "config-restore", "v1"), true); err == nil {
		t.Fatal("a deferral record passed as a revert record")
	}
}
