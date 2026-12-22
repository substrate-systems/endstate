// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
)

// refusingDesktop answers like the desktop until an administrator locks the setting or
// something stores a value outside the contract.
type refusingDesktop struct {
	desktopTestBackend
	locked, unsupported bool
}

func (b *refusingDesktop) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	if b.locked {
		return desktopsettings.Observation{}, desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator locks this setting")
	}
	if b.unsupported {
		return desktopsettings.Observation{Scope: b.scope}, desktopsettings.Refuse(desktopsettings.ReasonValueUnsupported, "the stored value has another type")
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
	record := filepath.Join(state, "config-restore", "v1", "transactions", member.memberID, "reverted.json")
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

// A set that the desktop refuses stays as the restore wrote it, whole and active.
func TestRefusedRevertStaysActive(t *testing.T) {
	backend := &refusingDesktop{desktopTestBackend: desktopTestBackend{scope: "fixture/user-db", value: desktopsettings.Value{Type: "boolean"}}}
	ctx := desktopsettings.WithBackend(context.Background(), backend)
	guard, file := commitFileAndDesktop(t, ctx, t.TempDir())
	backend.locked = true
	var held *PendingRevert
	if _, err := guard.RevertGenerationMember(ctx, onlyActiveMember(t, guard), testRevertBackup(t)); !errors.As(err, &held) {
		t.Fatalf("revert of a locked setting: %v", err)
	}
	if target := desktopTestTarget(); len(held.Targets) != 2 || held.Targets[0] != target.Identity() || held.Targets[1] != file || held.Waits() || held.Interrupted {
		t.Fatalf("pending = %+v", held)
	}
	if data, _ := os.ReadFile(file); string(data) != "after" {
		t.Fatalf("a set that stays pending was partly undone: %q", data)
	}
	onlyActiveMember(t, guard)
}

// A value outside the contract, or a third one, came after the restore: the revert
// leaves it, undoes the file and closes the set.
func TestRevertKeepsAChangedDesktopValue(t *testing.T) {
	other := true
	for name, change := range map[string]func(*refusingDesktop){
		"third value": func(b *refusingDesktop) {
			b.value = desktopsettings.Value{Type: "boolean", Present: true, Value: &other}
		},
		"outside the contract": func(b *refusingDesktop) { b.unsupported = true },
	} {
		t.Run(name, func(t *testing.T) {
			backend := &refusingDesktop{desktopTestBackend: desktopTestBackend{scope: "fixture/user-db", value: desktopsettings.Value{Type: "boolean"}}}
			ctx := desktopsettings.WithBackend(context.Background(), backend)
			guard, file := commitFileAndDesktop(t, ctx, t.TempDir())
			change(backend)
			writes, member := backend.writes, onlyActiveMember(t, guard)
			preview, err := guard.PreviewGenerationMemberRevert(ctx, member, nil)
			if err != nil {
				t.Fatal(err)
			}
			result, err := guard.RevertGenerationMember(ctx, member, testRevertBackup(t))
			if err != nil {
				t.Fatal(err)
			}
			for step, actions := range map[string][]GenerationRevertAction{"preview": preview.Actions, "revert": result.Actions} {
				if len(actions) != 2 || !actions[0].Kept || actions[1].Kept {
					t.Fatalf("%s actions = %+v", step, actions)
				}
			}
			if data, _ := os.ReadFile(file); string(data) != "before" || backend.writes != writes {
				t.Fatalf("revert left file %q and wrote the setting %d times", data, backend.writes-writes)
			}
			if runs, err := guard.ActiveStoreRuns(ctx); err != nil || len(runs) != 0 {
				t.Fatalf("active runs = %+v, %v", runs, err)
			}
		})
	}
}

// An edited file still refuses the revert, by name.
func TestRevertNamesTheEditedFile(t *testing.T) {
	backend := &refusingDesktop{desktopTestBackend: desktopTestBackend{scope: "fixture/user-db", value: desktopsettings.Value{Type: "boolean"}}}
	ctx := desktopsettings.WithBackend(context.Background(), backend)
	guard, file := commitFileAndDesktop(t, ctx, t.TempDir())
	if err := os.WriteFile(file, []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	var changed *ChangedTargetError
	if _, err := guard.RevertGenerationMember(ctx, onlyActiveMember(t, guard), testRevertBackup(t)); !errors.As(err, &changed) || changed.Target != file {
		t.Fatalf("revert of an edited file: %v", err)
	}
}

// An interrupted restore whose desktop refuses is set aside with the targets it holds,
// and only those: other restores go on, for a live command and for a preview.
func TestInterruptedDesktopRestoreHoldsOnlyItsTargets(t *testing.T) {
	backend := &refusingDesktop{desktopTestBackend: desktopTestBackend{scope: "fixture/user-db", value: desktopsettings.Value{Type: "boolean"}}}
	ctx := desktopsettings.WithBackend(context.Background(), backend)
	state := t.TempDir()
	guard, file := commitFileAndDesktop(t, ctx, state)
	member := onlyActiveMember(t, guard)
	journal := filepath.Join(state, "config-restore", "v1", "transactions", member.memberID, "journal")
	entries, err := filepath.Glob(filepath.Join(journal, "terminal-*.json"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("committed markers = %q, %v", entries, err)
	}
	if err := errors.Join(os.Remove(entries[0]), guard.Close()); err != nil {
		t.Fatal(err)
	}
	backend.locked = true

	preview, err := BeginPreviewWithBoundary(ctx, state, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if runs, err := preview.ActiveStoreRuns(ctx); err != nil || len(runs) != 0 || len(preview.SetAside()) != 1 {
		t.Fatalf("preview: runs = %+v, set aside = %+v, %v", runs, preview.SetAside(), err)
	}
	if held, err := preview.PreviewSetAside(ctx); err != nil || len(held) != 1 || held[0].Actions()[0].Target != file {
		t.Fatalf("preview of the set-aside restores = %+v, %v", held, err)
	}
	if err := preview.Close(); err != nil {
		t.Fatal(err)
	}
	guard, err = BeginLive(ctx, state, "next", nil)
	if err != nil {
		t.Fatal(err)
	}
	if aside := guard.SetAside(); len(aside) != 1 || len(aside[0].Actions()) != 2 || aside[0].Actions()[0].Target != file {
		t.Fatalf("set aside = %+v", guard.SetAside())
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}

	backend.locked = false
	preview, err = BeginPreviewWithBoundary(ctx, state, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	unused := filepath.Join(state, "config-restore", "v1", "transactions", strings.Repeat("a", len(member.memberID)))
	if err := os.Mkdir(unused, 0o700); err != nil {
		t.Fatal(err)
	}
	// A restore that a live command can undo holds nothing, and a preview removes nothing.
	if held, err := preview.PreviewSetAside(ctx); err != nil || len(held) != 0 {
		t.Fatalf("preview of a restore that can be undone = %+v, %v", held, err)
	}
	if _, err := os.Stat(unused); err != nil || !backend.value.Present {
		t.Fatalf("the preview changed the store or the setting: %v, %+v", err, backend.value)
	}
	if err := preview.Close(); err != nil {
		t.Fatal(err)
	}
	guard, err = BeginLive(ctx, state, "unlocked", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	if data, _ := os.ReadFile(file); string(data) != "before" || backend.value.Present || len(guard.SetAside()) != 0 {
		t.Fatalf("recovery left file %q, value %+v, set aside %+v", data, backend.value, guard.SetAside())
	}
}

// A command with WithHeldRecords goes on beside a record that cannot be used: it holds
// what the record names, everything when nothing names it, and nothing after a restore
// that finished. Every other command refuses to begin.
func TestAnUnusableRecordHoldsOnlyWhatItCanHold(t *testing.T) {
	ctx := context.Background()
	const nothing, itsTarget, everything = "nothing", "its target", "everything"
	intent := filepath.Join("journal", "intent.json")
	for name, test := range map[string]struct {
		finished bool
		damage   string // the file of the record that is damaged
		arrange  func(t *testing.T, f storedDeleteFixture)
		holds    string
	}{
		"interrupted, no targets":   {damage: intent, holds: everything},
		"interrupted, descriptor":   {damage: "transaction.json", holds: itsTarget},
		"interrupted, end":          {damage: filepath.Join("journal", "terminal-*.json"), arrange: finishWithoutEffect, holds: itsTarget},
		"finished, no targets":      {finished: true, damage: intent, holds: nothing},
		"finished, descriptor":      {finished: true, damage: "transaction.json", holds: nothing},
		"end of another restore":    {damage: intent, arrange: endOfAnotherRestore, holds: everything},
		"no record":                 {arrange: func(t *testing.T, f storedDeleteFixture) { finishWithoutEffect(t, f); strayRecord(t, f) }, holds: nothing},
		"undo of an older revert":   {arrange: func(t *testing.T, f storedDeleteFixture) { finishWithoutEffect(t, f); strayRevert(t, f) }, holds: nothing},
		"damaged beside a good one": {damage: "transaction.json", arrange: strayRecord, holds: itsTarget},
	} {
		t.Run(name, func(t *testing.T) {
			f := prepareStoredDelete(t, "before")
			if test.finished {
				finishWithoutEffect(t, f)
			}
			if test.arrange != nil {
				test.arrange(t, f)
			}
			if test.damage != "" {
				files, err := filepath.Glob(filepath.Join(f.root, test.damage))
				if err != nil || len(files) != 1 || os.WriteFile(files[0], []byte("{"), 0o600) != nil {
					t.Fatalf("damage %v, %v", files, err)
				}
			}
			if err := f.guard.Close(); err != nil {
				t.Fatal(err)
			}
			if guard, err := BeginLive(WithHeldFiles(ctx), f.stateDir, "home", nil); guard != nil || !errors.Is(err, ErrRecoveryRequired) {
				t.Fatalf("a command without WithHeldRecords began: %v", err)
			}
			preview, err := BeginPreviewWithBoundary(WithHeldRecords(ctx), f.stateDir, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			previewed, err := preview.PreviewSetAside(ctx)
			if err = errors.Join(err, preview.Close()); err != nil {
				t.Fatal(err)
			}
			guard, err := BeginLive(WithHeldRecords(ctx), f.stateDir, "preferences", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = guard.Close() }()
			for step, aside := range map[string][]*PendingRevert{"preview": previewed, "live": guard.SetAside()} {
				if test.holds == nothing {
					if len(aside) != 0 {
						t.Errorf("%s holds %+v", step, aside)
					}
					continue
				}
				if len(aside) != 1 || aside[0].Record != f.root || !aside[0].Interrupted || aside[0].Unknown != (test.holds == everything) {
					t.Fatalf("%s holds %+v", step, aside)
				}
				if test.holds == itsTarget && (len(aside[0].Actions()) != 1 || aside[0].Actions()[0].Target != f.target) {
					t.Errorf("%s holds %+v", step, aside[0].Actions())
				}
				var unusable *RecoveryError
				if !errors.As(aside[0].Cause, &unusable) || unusable.Record != f.root {
					t.Errorf("%s names no record: %v", step, aside[0].Cause)
				}
			}
			if data, err := os.ReadFile(f.target); err != nil || string(data) != "before" {
				t.Errorf("target = %q, %v", data, err)
			}
		})
	}
}

func finishWithoutEffect(t *testing.T, f storedDeleteFixture) {
	t.Helper()
	if _, err := PersistRolledBackMarker(context.Background(), f.intent, ValidationNotRun); err != nil {
		t.Fatal(err)
	}
}

func endOfAnotherRestore(t *testing.T, f storedDeleteFixture) {
	t.Helper()
	_, end, err := newJournalMarkerDisk(strings.Repeat("a", 64), JournalRolledBack, ValidationNotRun, RollbackNotRequired)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.root, "journal", "terminal-"+strings.Repeat("b", 64)+".json"), end, 0o600); err != nil {
		t.Fatal(err)
	}
}

func strayRecord(t *testing.T, f storedDeleteFixture) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(filepath.Dir(f.root), ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func strayRevert(t *testing.T, f storedDeleteFixture) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(f.root)), "legacy-revert-work", ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// An undo that cannot record its end is not finished, so the restore keeps its targets
// until the record can be written.
func TestARecoveryThatCannotBeRecordedHoldsItsTargets(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the mode of the folder does not stop a write")
	}
	ctx := context.Background()
	f := prepareStoredDelete(t, "before")
	if err := f.guard.Close(); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(f.root, "journal")
	if err := os.Chmod(journal, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(journal, 0o700) })
	if guard, err := BeginLive(WithHeldFiles(ctx), f.stateDir, "home", nil); guard != nil || !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("a command without WithHeldRecords began: %v", err)
	}
	for _, held := range []int{1, 0} {
		guard, err := BeginLive(WithHeldRecords(ctx), f.stateDir, "preferences", nil)
		if err != nil {
			t.Fatal(err)
		}
		aside := guard.SetAside()
		if len(aside) != held || held == 1 && (aside[0].Unknown || aside[0].Record != f.root || aside[0].Actions()[0].Target != f.target) {
			t.Errorf("held = %+v, want %d", aside, held)
		}
		if err := errors.Join(guard.Close(), os.Chmod(journal, 0o700)); err != nil {
			t.Fatal(err)
		}
	}
}
