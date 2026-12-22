// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// pendingDesktop is a desktop that can refuse a read, a planned write or the write.
type pendingDesktop struct {
	clockBackend
	read, plan, write error
	// silent makes the writer report success without a change.
	silent bool
}

func (b *pendingDesktop) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	if b.read != nil {
		return desktopsettings.Observation{Scope: b.scope}, b.read
	}
	return b.clockBackend.Read(ctx, target)
}
func (b *pendingDesktop) CheckPlan(context.Context, desktopsettings.Target, desktopsettings.Value, desktopsettings.Value) error {
	return b.plan
}
func (b *pendingDesktop) Write(ctx context.Context, target desktopsettings.Target, scope string, value desktopsettings.Value) error {
	if b.write != nil || b.silent {
		return b.write
	}
	return b.clockBackend.Write(ctx, target, scope, value)
}
func (b *pendingDesktop) allow() { b.read, b.plan, b.write, b.silent = nil, nil, nil, false }

type pendingRevertFixture struct {
	repoRoot, stateDir string
	desktop            *pendingDesktop
	desktopTarget      desktopsettings.Target
}

func newPendingRevertFixture(t *testing.T) pendingRevertFixture {
	t.Helper()
	repoRoot := t.TempDir()
	f := pendingRevertFixture{
		repoRoot: repoRoot, stateDir: filepath.Join(repoRoot, "state"),
		desktop:       &pendingDesktop{clockBackend: clockBackend{scope: "fixture/user", values: map[string]desktopsettings.Value{}}},
		desktopTarget: desktopsettings.Target{Schema: "org.gnome.desktop.interface", Path: "/org/gnome/desktop/interface/", Key: "clock-show-date", Type: "boolean"},
	}
	if err := os.MkdirAll(f.stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldRoot, oldBackend := resolveRepoRootFn, desktopSettingsBackend
	t.Cleanup(func() { resolveRepoRootFn, desktopSettingsBackend = oldRoot, oldBackend })
	resolveRepoRootFn, desktopSettingsBackend = func() string { return repoRoot }, f.desktop
	return f
}

func (f pendingRevertFixture) file(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(f.repoRoot, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (f pendingRevertFixture) copyAction(t *testing.T, name string) (configrestore.Action, string) {
	t.Helper()
	target := f.file(t, name, "before")
	return configrestore.Action{
		Kind: configrestore.ActionCopy, Strategy: "copy", Source: f.file(t, name+".desired", "after"), Target: target, SourceMode: 0o600, SnapshotRequired: true,
	}, target
}

func (f pendingRevertFixture) desktopAction(shown bool) configrestore.Action {
	target := f.desktopTarget
	return configrestore.Action{
		Kind: configrestore.ActionDesktopValue, Strategy: "desktop-value", Target: target.Identity(), DesktopTarget: &target,
		DesktopValue: &desktopsettings.Value{Type: "boolean", Present: true, Value: &shown}, SnapshotRequired: true,
	}
}

// restoreRun records one restore run with one config set for each list of actions.
func (f pendingRevertFixture) restoreRun(t *testing.T, runID string, sets ...[]configrestore.Action) {
	t.Helper()
	ctx := desktopsettings.WithBackend(context.Background(), f.desktop)
	guard, err := configrestore.BeginLive(ctx, f.stateDir, runID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for index, actions := range sets {
		captureID := runID + "-capture-" + string(rune('a'+index))
		root, err := guard.CreateTransactionRoot(captureID)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := configrestore.PrepareSnapshots(ctx, configrestore.SnapshotRequest{Set: &configrestore.MaterializedSet{Actions: actions}, TransactionRoot: root})
		if err != nil {
			t.Fatal(err)
		}
		lineage := configRestoreTestLineage(captureID)
		lineage.RunID = runID
		intent, err := configrestore.PersistJournalIntent(ctx, configrestore.JournalIntentRequest{Prepared: prepared, TransactionRoot: root, Lineage: lineage})
		if err != nil {
			t.Fatal(err)
		}
		if result, err := configrestore.ExecuteConfigSetTransaction(ctx, configrestore.TransactionRequest{Prepared: prepared, Intent: intent}); err != nil || result.Status() != configrestore.TransactionRestored {
			t.Fatalf("transaction = %+v, %v", result, err)
		}
	}
	if err := guard.Close(); err != nil {
		t.Fatal(err)
	}
}

// interrupt removes the terminal record of the run apply-interrupted, as if the
// process had died before it finished.
func (f pendingRevertFixture) interrupt(t *testing.T) {
	t.Helper()
	descriptors, err := filepath.Glob(filepath.Join(f.stateDir, "config-restore", "v1", "transactions", "*", "transaction.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range descriptors {
		if content, err := os.ReadFile(path); err != nil {
			t.Fatal(err)
		} else if !bytes.Contains(content, []byte("apply-interrupted")) {
			continue
		}
		markers, err := filepath.Glob(filepath.Join(filepath.Dir(path), "journal", "terminal-*.json"))
		if err != nil || len(markers) != 1 {
			t.Fatalf("terminal records = %q, %v", markers, err)
		}
		if err := os.Remove(markers[0]); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("no run apply-interrupted")
}

// holdFile leaves an interrupted restore of one file that cannot be undone, or a restore
// history that cannot be read, and returns that file with its content.
func (f pendingRevertFixture) holdFile(t *testing.T, how string) (target, content string) {
	t.Helper()
	folder := filepath.Join(f.repoRoot, "held")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	copied, target := f.copyAction(t, filepath.Join("held", "settings.json"))
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied})
	transactions := filepath.Join(f.stateDir, "config-restore", "v1", "transactions")
	if how == "record without its files" {
		f.interrupt(t)
	}
	if how == "damaged finished record" || how == "record without its files" {
		journals, err := filepath.Glob(filepath.Join(transactions, "*", "journal", "intent.json"))
		if err != nil || len(journals) != 1 || os.WriteFile(journals[0], []byte("{"), 0o600) != nil {
			t.Fatalf("journals = %q, %v", journals, err)
		}
		return target, "after"
	}
	f.interrupt(t)
	if how == "stray file" {
		if err := os.WriteFile(filepath.Join(transactions, ".DS_Store"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return target, "after"
	}
	if how == "read-only folder" {
		if os.Geteuid() == 0 {
			t.Skip("root writes to a read-only folder")
		}
		if err := os.Chmod(folder, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
		return target, "after"
	}
	f.file(t, filepath.Join("held", "settings.json"), "edited by the person")
	if how == "damaged record" {
		copies, err := filepath.Glob(filepath.Join(transactions, "*", "snapshots", "*", "prior"))
		if err != nil || len(copies) != 1 || os.Remove(copies[0]) != nil {
			t.Fatalf("copies = %q, %v", copies, err)
		}
	}
	return target, "edited by the person"
}

func wantRefusal(t *testing.T, envErr *envelope.Error, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(envErr.Message+" "+strFromRemediation(envErr), want) {
			t.Errorf("the refusal does not say %q: %+v", want, envErr)
		}
	}
}

func (f pendingRevertFixture) shown() string {
	value := f.desktop.values[f.desktopTarget.Identity()]
	switch {
	case !value.Present:
		return "absent"
	case *value.Value:
		return "true"
	}
	return "false"
}

func (f pendingRevertFixture) wantFile(t *testing.T, path, want string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v, want %q", filepath.Base(path), data, err, want)
	}
}

func revertData(t *testing.T, flags RevertFlags) *RevertData {
	t.Helper()
	raw, err := RunRevert(flags)
	if err != nil {
		t.Fatalf("RunRevert(%+v): %+v", flags, err)
	}
	data := raw.(*RevertData)
	pending, kept := 0, 0
	for _, item := range data.Results {
		if item.Status == "kept" {
			kept++
		}
		if item.Status == "pending" {
			pending++
			if item.Reason == "" || item.Remediation == "" || item.RestoreRunID == "" {
				t.Fatalf("a pending item does not say why and what to do: %+v", item)
			}
		}
	}
	if pending != data.PendingCount || kept != data.KeptCount {
		t.Fatalf("pendingCount = %d with %d pending items, keptCount = %d with %d kept items", data.PendingCount, pending, data.KeptCount, kept)
	}
	return data
}

// revertOutcome lists each target with what the revert did to it, without the
// difference in wording between a preview and a live run.
func revertOutcome(data *RevertData) map[string]string {
	outcome := map[string]string{}
	for _, item := range data.Results {
		switch item.Status {
		case "pending", "kept":
			outcome[item.TargetPath] = item.Status + ": " + item.Reason + " " + item.Remediation
		default:
			outcome[item.TargetPath] = "undone"
		}
	}
	return outcome
}

// previewed runs a preview, proves that it changes nothing, and then the live revert,
// which must do what the preview said.
func (f pendingRevertFixture) previewed(t *testing.T, optional ...RevertFlags) *RevertData {
	t.Helper()
	flags := RevertFlags{}
	if len(optional) > 0 {
		flags = optional[0]
	}
	flags.DryRun = true
	before := treeSnapshot(t, f.repoRoot)
	preview := revertData(t, flags)
	flags.DryRun = false
	if changed := treeDifference(before, treeSnapshot(t, f.repoRoot)); len(changed) != 0 {
		t.Fatalf("the preview changed %v", changed)
	}
	live := revertData(t, flags)
	if preview.Outcome != "preview" || preview.PendingCount != live.PendingCount || !reflect.DeepEqual(preview.RevertedRestoreRunID, live.RevertedRestoreRunID) ||
		!reflect.DeepEqual(revertOutcome(preview), revertOutcome(live)) {
		t.Fatalf("preview and live revert differ:\npreview %+v\nlive    %+v", preview, live)
	}
	return live
}

func desktopRefusals() map[string]func(*pendingDesktop) {
	noTool := desktopsettings.Refuse(desktopsettings.ReasonRuntimeUnavailable, "the command dconf is not installed").Fix("install dconf")
	locked := desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key").Fix("ask the administrator to remove the lock")
	return map[string]func(*pendingDesktop){
		"missing tool":               func(b *pendingDesktop) { b.read = noTool },
		"locked":                     func(b *pendingDesktop) { b.plan = locked },
		"another session's settings": func(b *pendingDesktop) { b.scope = "fixture/other" },
	}
}

// One restore run holds an application's file and a desktop setting in two config sets.
// A desktop that refuses must not keep the file from being undone, and the setting is
// finished later.
func TestRevertUndoesTheFilesAndLeavesTheDesktopSettingPending(t *testing.T) {
	for name, refuse := range desktopRefusals() {
		t.Run(name, func(t *testing.T) {
			f := newPendingRevertFixture(t)
			copied, target := f.copyAction(t, "settings.json")
			f.restoreRun(t, "apply-mixed", []configrestore.Action{copied}, []configrestore.Action{f.desktopAction(false)})
			refuse(f.desktop)
			writes := f.desktop.writes

			data := f.previewed(t)
			if data.Outcome != "partial" || data.PendingCount != 1 || data.RevertCount != 1 || data.FailCount != 0 ||
				data.RevertedRestoreRunID == nil || *data.RevertedRestoreRunID != "apply-mixed" {
				t.Fatalf("revert data = %+v", data)
			}
			last := data.Results[1]
			if last.Status != "pending" || last.TargetPath != f.desktopTarget.Identity() || last.RestoreRunID != "apply-mixed" ||
				last.ModuleID != "apps.example" || last.ConfigSetID != "preferences" ||
				!strings.HasPrefix(last.Reason, "GNOME cannot undo this setting now: ") || !strings.Contains(last.Remediation, "un the command") {
				t.Fatalf("pending item = %+v", last)
			}
			f.wantFile(t, target, "before")
			if f.shown() != "false" || f.desktop.writes != writes {
				t.Fatalf("the refused setting changed: %s after %d writes", f.shown(), f.desktop.writes-writes)
			}

			// Still refused: nothing new happens, and the file is not undone twice.
			if again := f.previewed(t); again.Outcome != "partial" || again.PendingCount != 1 || again.RevertCount != 0 || f.shown() != "false" {
				t.Fatalf("rerun while refused = %+v", again)
			}
			f.desktop.allow()
			f.desktop.scope = "fixture/user"
			if done := f.previewed(t); done.Outcome != "complete" || done.PendingCount != 0 || f.shown() != "absent" {
				t.Fatalf("rerun after login = %+v, setting %s", done, f.shown())
			}
			f.wantFile(t, target, "before")
			if rest := f.previewed(t); rest.Outcome != "complete" || len(rest.Results) != 0 || rest.RevertedRestoreRunID != nil {
				t.Fatalf("a finished revert left %+v", rest)
			}
		})
	}
}

// Only the write can show some refusals, such as a file that became a link. The preview
// cannot name them. The live revert keeps what it undid and leaves the rest pending,
// within one set and across sets.
func TestRevertLeavesASettingPendingThatOnlyTheWriteRefuses(t *testing.T) {
	for _, oneSet := range []bool{false, true} {
		f := newPendingRevertFixture(t)
		copied, target := f.copyAction(t, "settings.json")
		if oneSet {
			f.restoreRun(t, "apply-mixed", []configrestore.Action{copied, f.desktopAction(false)})
		} else {
			f.restoreRun(t, "apply-mixed", []configrestore.Action{copied}, []configrestore.Action{f.desktopAction(false)})
		}
		f.desktop.write = desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "the settings file is a link")
		data := revertData(t, RevertFlags{})
		if data.Outcome != "partial" || data.PendingCount != 1 || data.RevertCount != 1 || data.Results[1].TargetPath != f.desktopTarget.Identity() || f.shown() != "false" {
			t.Fatalf("one set %v: revert data = %+v", oneSet, data)
		}
		f.wantFile(t, target, "before")
		f.desktop.allow()
		if done := revertData(t, RevertFlags{}); done.Outcome != "complete" || f.shown() != "absent" {
			t.Fatalf("one set %v: rerun = %+v, setting %s", oneSet, done, f.shown())
		}
		f.wantFile(t, target, "before")
	}
}

func (f pendingRevertFixture) backups(t *testing.T) []string {
	t.Helper()
	folders, err := filepath.Glob(filepath.Join(f.stateDir, "backups", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return folders
}

// failingDesktops are failures that are no recognised refusal: the tool that writes the
// setting fails, hangs or changes nothing, or the read breaks. want is what the pending
// item says.
func failingDesktops() map[string]struct {
	fail func(*pendingDesktop)
	want string
} {
	return map[string]struct {
		fail func(*pendingDesktop)
		want string
	}{
		"exit code": {func(b *pendingDesktop) { b.write = errors.New("kwriteconfig6 failed with exit code 2") }, "kwriteconfig6 failed with exit code 2"},
		"timeout":   {func(b *pendingDesktop) { b.write = fmt.Errorf("the writer: %w", context.DeadlineExceeded) }, "deadline exceeded"},
		"no change": {func(b *pendingDesktop) { b.silent = true }, "does not have the new value"},
		"read":      {func(b *pendingDesktop) { b.read = errors.New("the settings answer is truncated") }, "the settings answer is truncated"},
	}
}

// No failure of a desktop setting, of whatever kind, stops the undo of another set or of
// an older run. The setting is pending with its cause, and a retry that changes
// nothing leaves no backup folder.
func TestAFailingDesktopStopsNoOtherUndo(t *testing.T) {
	for name, failing := range failingDesktops() {
		t.Run(name, func(t *testing.T) {
			f := newPendingRevertFixture(t)
			older, olderTarget := f.copyAction(t, "older.json")
			first, firstTarget := f.copyAction(t, "first.json")
			last, lastTarget := f.copyAction(t, "last.json")
			f.restoreRun(t, "apply-older", []configrestore.Action{older})
			f.restoreRun(t, "apply-mixed", []configrestore.Action{first}, []configrestore.Action{f.desktopAction(false)}, []configrestore.Action{last})
			failing.fail(f.desktop)

			data := revertData(t, RevertFlags{})
			if data.Outcome != "partial" || data.PendingCount != 1 || data.RevertCount != 2 || f.shown() != "false" {
				t.Fatalf("revert data = %+v", data)
			}
			held := data.Results[2]
			if held.TargetPath != f.desktopTarget.Identity() || !strings.HasPrefix(held.Reason, "GNOME cannot undo this setting now: ") || !strings.Contains(held.Reason, failing.want) {
				t.Fatalf("pending item = %+v", held)
			}
			f.wantFile(t, firstTarget, "before")
			f.wantFile(t, lastTarget, "before")
			f.wantFile(t, olderTarget, "after")

			backups := f.backups(t)
			again := revertData(t, RevertFlags{})
			if again.PendingCount != 1 || again.RevertCount != 0 || again.BackupLocation != nil || !strings.Contains(again.Results[0].Remediation, "--skip-pending") {
				t.Fatalf("retry = %+v", again)
			}
			if after := f.backups(t); !reflect.DeepEqual(backups, after) {
				t.Fatalf("a retry that changed nothing made a backup folder: %v, then %v", backups, after)
			}
			if past := revertData(t, RevertFlags{SkipPending: true}); past.PendingCount != 1 || past.RevertCount != 1 {
				t.Fatalf("revert past the pending run = %+v", past)
			}
			f.wantFile(t, olderTarget, "before")
			f.desktop.allow()
			if done := revertData(t, RevertFlags{}); done.Outcome != "complete" || done.RevertCount != 1 || f.shown() != "absent" {
				t.Fatalf("rerun = %+v, setting %s", done, f.shown())
			}
		})
	}
}

// The same failure while a command recovers an interrupted restore stops no older undo
// either, and the item names the desktop and the real cause.
func TestAFailingDesktopLeavesAnInterruptedRestorePending(t *testing.T) {
	for name, failing := range failingDesktops() {
		t.Run(name, func(t *testing.T) {
			f := newPendingRevertFixture(t)
			copied, target := f.copyAction(t, "settings.json")
			f.restoreRun(t, "apply-older", []configrestore.Action{copied})
			f.restoreRun(t, "apply-interrupted", []configrestore.Action{f.desktopAction(false)})
			f.interrupt(t)
			failing.fail(f.desktop)
			data := revertData(t, RevertFlags{})
			if data.PendingCount != 1 || data.RevertCount != 1 {
				t.Fatalf("revert data = %+v", data)
			}
			if held := data.Results[1]; !strings.HasPrefix(held.Reason, "An earlier restore was interrupted, and its changes stay for now. GNOME cannot undo this setting now: ") || !strings.Contains(held.Reason, failing.want) {
				t.Fatalf("pending item = %+v", held)
			}
			f.wantFile(t, target, "before")
			f.desktop.allow()
			if done := revertData(t, RevertFlags{}); done.Outcome != "complete" || f.shown() != "absent" {
				t.Fatalf("rerun = %+v, setting %s", done, f.shown())
			}
		})
	}
}

// A config set is undone whole when its desktop is known to refuse beforehand: a file in
// the same set waits with the setting, because the module declared them as one state.
func TestRevertKeepsOneConfigSetTogether(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-mixed", []configrestore.Action{copied, f.desktopAction(false)})
	desktopRefusals()["missing tool"](f.desktop)
	if data := f.previewed(t); data.Outcome != "partial" || data.PendingCount != 2 || data.RevertCount != 0 || data.RevertedRestoreRunID != nil {
		t.Fatalf("revert data = %+v", data)
	}
	f.wantFile(t, target, "after")
	f.desktop.allow()
	if done := f.previewed(t); done.Outcome != "complete" || done.RevertCount != 2 || f.shown() != "absent" {
		t.Fatalf("rerun = %+v", done)
	}
	f.wantFile(t, target, "before")
}

// A run that holds only a refused desktop setting stays the newest one however often
// revert runs, because the person asked for this change. --skip-pending goes past it.
func TestOnlySkipPendingPassesAPendingRun(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{copied})
	f.restoreRun(t, "apply-desktop", []configrestore.Action{f.desktopAction(false)})
	desktopRefusals()["locked"](f.desktop)

	for range 2 {
		if data := f.previewed(t); data.Outcome != "partial" || data.PendingCount != 1 || data.RevertCount != 0 || data.RevertedRestoreRunID != nil ||
			!strings.Contains(data.Results[0].Remediation, "--skip-pending") {
			t.Fatalf("revert = %+v", data)
		}
		f.wantFile(t, target, "after")
	}
	skipped := f.previewed(t, RevertFlags{SkipPending: true})
	if skipped.Outcome != "partial" || skipped.PendingCount != 1 || skipped.RevertCount != 1 || skipped.RevertedRestoreRunID == nil || *skipped.RevertedRestoreRunID != "apply-older" ||
		strings.Contains(skipped.Results[1].Remediation, "--skip-pending") {
		t.Fatalf("revert --skip-pending = %+v", skipped)
	}
	f.wantFile(t, target, "before")

	f.desktop.allow()
	if last := f.previewed(t); last.Outcome != "complete" || last.RevertedRestoreRunID == nil || *last.RevertedRestoreRunID != "apply-desktop" || f.shown() != "absent" {
		t.Fatalf("revert once unlocked = %+v, setting %s", last, f.shown())
	}
}

// Two restores changed the same setting. Undoing the older one first would write a
// value that the newer one never saw, so it waits.
func TestRevertKeepsTheOrderOfTwoChangesOfOneSetting(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{copied}, []configrestore.Action{f.desktopAction(false)})
	f.restoreRun(t, "apply-newer", []configrestore.Action{f.desktopAction(true)})
	desktopRefusals()["locked"](f.desktop)
	writes := f.desktop.writes

	skipped := f.previewed(t, RevertFlags{SkipPending: true})
	if skipped.PendingCount != 2 || skipped.RevertCount != 1 || !strings.Contains(skipped.Results[2].Reason, "waits for a newer change") {
		t.Fatalf("revert --skip-pending = %+v", skipped)
	}
	f.wantFile(t, target, "before")
	if f.shown() != "true" || f.desktop.writes != writes {
		t.Fatalf("a locked setting changed to %s", f.shown())
	}

	f.desktop.allow()
	for _, want := range []string{"false", "absent"} {
		if data := f.previewed(t); data.Outcome != "complete" || f.shown() != want {
			t.Fatalf("revert left %s, want %s: %+v", f.shown(), want, data)
		}
	}
}

// A setting that changed after the restore, also to a value that Endstate does not
// know, is the person's choice. Revert keeps it, undoes the rest and closes the run.
func TestRevertKeepsASettingChangedAfterTheRestore(t *testing.T) {
	for name, change := range map[string]func(*testing.T, pendingRevertFixture){
		"another value": func(t *testing.T, f pendingRevertFixture) {
			shown := true
			f.desktop.values[f.desktopTarget.Identity()] = desktopsettings.Value{Type: "boolean", Present: true, Value: &shown}
		},
		"a value outside the contract": func(t *testing.T, f pendingRevertFixture) {
			f.desktop.read = desktopsettings.Refuse(desktopsettings.ReasonValueUnsupported, "the stored value is no boolean")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPendingRevertFixture(t)
			copied, target := f.copyAction(t, "settings.json")
			f.restoreRun(t, "apply-mixed", []configrestore.Action{copied}, []configrestore.Action{f.desktopAction(false)})
			change(t, f)
			writes, left := f.desktop.writes, f.shown()
			data := f.previewed(t)
			if data.Outcome != "complete" || data.KeptCount != 1 || data.RevertCount != 1 || data.PendingCount != 0 ||
				data.RevertedRestoreRunID == nil || *data.RevertedRestoreRunID != "apply-mixed" {
				t.Fatalf("revert data = %+v", data)
			}
			if kept := data.Results[0]; kept.TargetPath != f.desktopTarget.Identity() || kept.Status != "kept" || kept.Action != "skipped" || !strings.Contains(kept.Reason, "changed after the restore") {
				t.Fatalf("kept item = %+v", kept)
			}
			f.wantFile(t, target, "before")
			if f.shown() != left || f.desktop.writes != writes {
				t.Fatalf("revert wrote over the person's choice: %s", f.shown())
			}
			if rest := f.previewed(t); len(rest.Results) != 0 {
				t.Fatalf("a finished revert left %+v", rest)
			}
		})
	}
}

// An interrupted restore whose desktop refuses is named as pending beside the restore
// that revert undoes, and is recovered once the desktop lets the value change.
func TestRevertNamesAnInterruptedRestoreThatItCannotUndo(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{copied})
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{f.desktopAction(false)})
	f.interrupt(t)
	desktopRefusals()["locked"](f.desktop)
	data := f.previewed(t)
	if data.Outcome != "partial" || data.PendingCount != 1 || data.RevertCount != 1 || data.RevertedRestoreRunID == nil || *data.RevertedRestoreRunID != "apply-older" {
		t.Fatalf("revert data = %+v", data)
	}
	if held := data.Results[1]; held.RestoreRunID != "apply-interrupted" || !strings.Contains(held.Reason, "interrupted") || !strings.HasSuffix(held.Remediation, "Then run the command again.") {
		t.Fatalf("pending item = %+v", held)
	}
	f.wantFile(t, target, "before")
	f.desktop.allow()
	// Recovery changes the setting back, so the revert lists it, though no run is undone.
	last := revertData(t, RevertFlags{})
	if f.shown() != "absent" || last.Outcome != "complete" || last.RevertCount != 1 || last.RevertedRestoreRunID != nil ||
		len(last.Results) != 1 || last.Results[0].Status != "reverted" || last.Results[0].TargetPath != f.desktopTarget.Identity() {
		t.Fatalf("revert once unlocked = %+v, setting %s", last, f.shown())
	}
	if again := revertData(t, RevertFlags{}); again.RevertCount != 0 || len(again.Results) != 0 {
		t.Fatalf("second revert = %+v", again)
	}
}

// Recovery reaches every action of the interrupted set, also those that the restore did
// not get to. Only what it changed back is a result.
func TestRevertListsOnlyWhatRecoveryChangedBack(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{copied, f.desktopAction(false)})
	f.interrupt(t)
	delete(f.desktop.values, f.desktopTarget.Identity())
	data := revertData(t, RevertFlags{})
	if data.RevertCount != 1 || len(data.Results) != 1 || data.Results[0].TargetPath != target || data.Results[0].Action != "reverted" {
		t.Fatalf("revert data = %+v", data)
	}
	f.wantFile(t, target, "before")

	f = newPendingRevertFixture(t)
	f.restoreRun(t, "apply-interrupted", []configrestore.Action{f.desktopAction(false)})
	f.interrupt(t)
	delete(f.desktop.values, f.desktopTarget.Identity())
	if data := revertData(t, RevertFlags{}); data.RevertCount != 0 || len(data.Results) != 0 {
		t.Fatalf("nothing was changed back, got %+v", data)
	}
}

// A file that the person edited still refuses the whole run, also when a desktop
// setting of the same run or of the same set is pending.
func TestRevertStillRefusesAnEditedTargetBesideAPendingSetting(t *testing.T) {
	for _, oneSet := range []bool{false, true} {
		f := newPendingRevertFixture(t)
		copied, target := f.copyAction(t, "settings.json")
		other, untouched := f.copyAction(t, "other.json")
		if oneSet {
			f.restoreRun(t, "apply-mixed", []configrestore.Action{copied, other, f.desktopAction(false)})
		} else {
			f.restoreRun(t, "apply-mixed", []configrestore.Action{copied}, []configrestore.Action{other}, []configrestore.Action{f.desktopAction(false)})
		}
		desktopRefusals()["missing tool"](f.desktop)
		f.file(t, "settings.json", "edited by the person")
		if _, err := RunRevert(RevertFlags{}); err == nil {
			t.Fatalf("one set %v: revert wrote over an edited file", oneSet)
		}
		f.wantFile(t, target, "edited by the person")
		f.wantFile(t, untouched, "after")
	}
}

// A legacy journal that no store run holds is a restore of its own, older here than a
// pending desktop setting.
func TestRevertReachesAStandaloneLegacyRestoreBehindAPendingSetting(t *testing.T) {
	f := newPendingRevertFixture(t)
	target, _ := f.file(t, "legacy.json", "legacy-prior"), f.file(t, "legacy.desired", "legacy-after")
	results, err := restore.RunRestore([]restore.RestoreAction{{ID: "legacy", Type: "copy", Source: "legacy.desired", Target: target, Backup: true}},
		restore.RestoreOptions{ManifestDir: f.repoRoot, BackupDir: filepath.Join(f.stateDir, "backups", "legacy"), RunID: "apply-20200101-000000"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := restore.WriteJournal(filepath.Join(f.repoRoot, "logs"), "apply-20200101-000000", "", f.repoRoot, "", results); err != nil {
		t.Fatal(err)
	}
	// The order comes from the journal's own second, so the journal must be older by one.
	journalPath := filepath.Join(f.repoRoot, "logs", "restore-journal-apply-20200101-000000.json")
	journal, err := restore.ReadJournal(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	journal.Timestamp = "2020-01-01T00:00:00Z"
	encoded, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journalPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	f.restoreRun(t, "apply-desktop", []configrestore.Action{f.desktopAction(false)})
	desktopRefusals()["missing tool"](f.desktop)

	if first := f.previewed(t); first.RevertedRestoreRunID != nil || first.PendingCount != 1 || !strings.Contains(first.Results[0].Remediation, "--skip-pending") {
		t.Fatalf("first revert = %+v", first)
	}
	f.wantFile(t, target, "legacy-after")
	if second := f.previewed(t, RevertFlags{SkipPending: true}); second.RevertCount != 1 || second.PendingCount != 1 || second.Outcome != "partial" {
		t.Fatalf("second revert = %+v", second)
	}
	f.wantFile(t, target, "legacy-prior")
	f.desktop.allow()
	if last := f.previewed(t); last.Outcome != "complete" || f.shown() != "absent" {
		t.Fatalf("revert after login = %+v, setting %s", last, f.shown())
	}
}

func TestPendingRevertEventNamesTheCauseAndTheNextStep(t *testing.T) {
	buffer := &bytes.Buffer{}
	emitter := events.NewEmitterWithWriter("revert-events", true, buffer)
	emitConfigRevertResults(emitter, []restore.RevertResult{{Target: "file", Action: "reverted"}},
		[]RevertItem{{ID: "setting", Reason: "GNOME cannot undo this setting now: no GNOME session runs.", Remediation: "Log in to GNOME, then run revert again."}}, false, false)
	var decoded []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(buffer.Bytes()), []byte("\n")) {
		event := map[string]any{}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal(err)
		}
		decoded = append(decoded, event)
	}
	if len(decoded) != 3 || decoded[1]["id"] != "setting" || decoded[1]["status"] != "skipped" || decoded[1]["reason"] != "revert_pending" ||
		decoded[1]["message"] != "GNOME cannot undo this setting now: no GNOME session runs. Log in to GNOME, then run revert again." ||
		decoded[2]["total"] != float64(2) || decoded[2]["success"] != float64(1) || decoded[2]["skipped"] != float64(1) || decoded[2]["failed"] != float64(0) {
		t.Fatalf("events = %s", buffer.String())
	}
}

// Each text names the desktop, the real cause and a step that can work. A step that may
// not help, or no known step, also names --skip-pending. None sends a person to
// a session unless another one holds the setting.
func TestDescribePendingRevertSaysWhatToDo(t *testing.T) {
	const skip = "To undo older restores without this one, run revert with --skip-pending."
	settingsFile := filepath.Join("folder", "settings.json")
	fileStep := "Check that Endstate can read and write " + settingsFile + " and its folder folder, and that the disk is not full. Then run the command again."
	refuse := func(detail string) *desktopsettings.Error {
		return desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, detail)
	}
	for name, test := range map[string]struct {
		cause           error
		reason, remedy  string
		file, interrupt bool
		filesAlone      bool
	}{
		"remedy": {cause: refuse("the kwriteconfig6 command is not installed").Fix("install kwriteconfig6"),
			reason: "KDE Plasma cannot undo this setting now: the kwriteconfig6 command is not installed.", remedy: "Install kwriteconfig6. Then run the command again."},
		"remedy that says how to run it": {cause: refuse("KWin did not state a release version").Fix("log out of Plasma, then run the command from a text login or over ssh"),
			reason: "KDE Plasma cannot undo this setting now: KWin did not state a release version.", remedy: "Log out of Plasma, then run the command from a text login or over ssh."},
		"lock": {cause: refuse("KDE ignores the user value").Fix("remove the lock").Or("leave this setting unmanaged"),
			reason: "KDE Plasma cannot undo this setting now: KDE ignores the user value.", remedy: "Remove the lock. Then run the command again. " + skip},
		"no known step": {cause: refuse("the bus did not identify KWin"),
			reason: "KDE Plasma cannot undo this setting now: the bus did not identify KWin.", remedy: "Endstate knows no step that makes this undo possible. " + skip},
		"other session": {cause: desktopsettings.ErrConflict,
			reason: "KDE Plasma cannot undo this setting now: this session keeps its settings in another place than the session that was restored.",
			remedy: "Run the command from the KDE Plasma session that the settings were restored in."},
		"failed writer": {cause: fmt.Errorf("%w: kwriteconfig6 failed with exit code 2", desktopsettings.ErrWrite), interrupt: true,
			reason: "An earlier restore was interrupted, and its changes stay for now. KDE Plasma cannot undo this setting now: the write failed: kwriteconfig6 failed with exit code 2.",
			remedy: "Check that the file with the settings of KDE Plasma and its folder are not read-only, and that the disk is not full. Then run the command again. " + skip},
		"plain error": {cause: errors.New("desktop prior backup differs from journal"),
			reason: "KDE Plasma cannot undo this setting now: desktop prior backup differs from journal.", remedy: "Endstate knows no step that makes this undo possible. " + skip},
		"file of an interrupted restore": {cause: errors.New("permission denied"), file: true, interrupt: true,
			reason: "An earlier restore was interrupted, and its changes stay for now. Endstate cannot undo the change of " + settingsFile + " now: permission denied.",
			remedy: fileStep + " " + skip},
		"interrupted restore of files alone": {cause: errors.New("permission denied"), file: true, interrupt: true, filesAlone: true,
			reason: "An earlier restore was interrupted, and its changes stay for now. Endstate cannot undo the change of " + settingsFile + " now: permission denied.",
			remedy: fileStep},
	} {
		t.Run(name, func(t *testing.T) {
			undo := &configrestore.UndoError{Target: "kconfig:kwinrc", Desktop: "KDE Plasma", Err: test.cause}
			if test.file {
				undo.Target, undo.Desktop = settingsFile, ""
			}
			reason, remedy := describePendingRevert(&configrestore.PendingRevert{Cause: errors.Join(fmt.Errorf("revert action[0]: %w", undo)), Interrupted: test.interrupt, FilesAlone: test.filesAlone})
			if reason != test.reason || remedy != test.remedy {
				t.Fatalf("got  %q\n     %q\nwant %q\n     %q", reason, remedy, test.reason, test.remedy)
			}
		})
	}
}
