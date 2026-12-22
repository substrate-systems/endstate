// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/desktopsettings"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// pendingDesktop is a desktop that can refuse a read, a planned write or the write.
type pendingDesktop struct {
	clockBackend
	read, plan, write error
}

func (b *pendingDesktop) Read(ctx context.Context, target desktopsettings.Target) (desktopsettings.Observation, error) {
	if b.read != nil {
		return desktopsettings.Observation{}, b.read
	}
	return b.clockBackend.Read(ctx, target)
}
func (b *pendingDesktop) CheckPlan(context.Context, desktopsettings.Target, desktopsettings.Value, desktopsettings.Value) error {
	return b.plan
}
func (b *pendingDesktop) Write(ctx context.Context, target desktopsettings.Target, scope string, value desktopsettings.Value) error {
	if b.write != nil {
		return b.write
	}
	return b.clockBackend.Write(ctx, target, scope, value)
}
func (b *pendingDesktop) allow() { b.read, b.plan, b.write = nil, nil, nil }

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
	pending := 0
	for _, item := range data.Results {
		if item.Status == "pending" {
			pending++
			if item.Reason == "" || item.Remediation == "" || item.RestoreRunID == "" {
				t.Fatalf("a pending item does not say why and what to do: %+v", item)
			}
		}
	}
	if pending != data.PendingCount {
		t.Fatalf("pendingCount = %d with %d pending items", data.PendingCount, pending)
	}
	return data
}

// revertOutcome lists each target with what the revert did to it, without the
// difference in wording between a preview and a live run.
func revertOutcome(data *RevertData) map[string]string {
	outcome := map[string]string{}
	for _, item := range data.Results {
		outcome[item.TargetPath] = "undone"
		if item.Status == "pending" {
			outcome[item.TargetPath] = "pending: " + item.Reason + " " + item.Remediation
		}
	}
	return outcome
}

// previewed runs a preview, proves that it changes nothing, and then the live revert,
// which must do what the preview said.
func (f pendingRevertFixture) previewed(t *testing.T) *RevertData {
	t.Helper()
	before := treeSnapshot(t, f.repoRoot)
	preview := revertData(t, RevertFlags{DryRun: true})
	if changed := treeDifference(before, treeSnapshot(t, f.repoRoot)); len(changed) != 0 {
		t.Fatalf("the preview changed %v", changed)
	}
	live := revertData(t, RevertFlags{})
	if preview.Outcome != "preview" || preview.PendingCount != live.PendingCount || !reflect.DeepEqual(preview.RevertedRestoreRunID, live.RevertedRestoreRunID) ||
		!reflect.DeepEqual(revertOutcome(preview), revertOutcome(live)) {
		t.Fatalf("preview and live revert differ:\npreview %+v\nlive    %+v", preview, live)
	}
	return live
}

func desktopRefusals() map[string]func(*pendingDesktop) {
	noSession := desktopsettings.Refuse(desktopsettings.ReasonRuntimeUnavailable, "no GNOME session runs").NoSession(nil).Fix("log in to GNOME")
	locked := desktopsettings.Refuse(desktopsettings.ReasonScopeUnproven, "an administrator lock covers the key").Fix("ask the administrator to remove the lock")
	unsupported := desktopsettings.Refuse(desktopsettings.ReasonValueUnsupported, "the stored value is no boolean")
	return map[string]func(*pendingDesktop){
		"no session":                 func(b *pendingDesktop) { b.read = noSession },
		"locked":                     func(b *pendingDesktop) { b.plan = locked },
		"unsupported value":          func(b *pendingDesktop) { b.read = unsupported },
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
				!strings.HasPrefix(last.Reason, "GNOME cannot undo this setting now: ") || !strings.Contains(last.Remediation, "un revert") {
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

// A config set is undone whole when its desktop is known to refuse beforehand: a file in
// the same set waits with the setting, because the module declared them as one state.
func TestRevertKeepsOneConfigSetTogether(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-mixed", []configrestore.Action{copied, f.desktopAction(false)})
	desktopRefusals()["no session"](f.desktop)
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

// A run that holds only a refused desktop setting must not hide the restores before it
// for ever. The first revert stops there and says so, and the next one passes on.
func TestRevertPassesAPendingRunTheSecondTime(t *testing.T) {
	f := newPendingRevertFixture(t)
	copied, target := f.copyAction(t, "settings.json")
	f.restoreRun(t, "apply-older", []configrestore.Action{copied})
	f.restoreRun(t, "apply-desktop", []configrestore.Action{f.desktopAction(false)})
	desktopRefusals()["no session"](f.desktop)

	first := f.previewed(t)
	if first.Outcome != "partial" || first.PendingCount != 1 || first.RevertCount != 0 || first.RevertedRestoreRunID != nil ||
		!strings.Contains(first.Results[0].Remediation, "the restore before this one") {
		t.Fatalf("first revert = %+v", first)
	}
	f.wantFile(t, target, "after")

	second := f.previewed(t)
	if second.Outcome != "partial" || second.PendingCount != 1 || second.RevertCount != 1 || second.RevertedRestoreRunID == nil || *second.RevertedRestoreRunID != "apply-older" {
		t.Fatalf("second revert = %+v", second)
	}
	f.wantFile(t, target, "before")

	f.desktop.allow()
	if last := f.previewed(t); last.Outcome != "complete" || last.RevertedRestoreRunID == nil || *last.RevertedRestoreRunID != "apply-desktop" || f.shown() != "absent" {
		t.Fatalf("revert after login = %+v, setting %s", last, f.shown())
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

	f.previewed(t)
	second := f.previewed(t)
	if second.PendingCount != 2 || second.RevertCount != 1 || !strings.Contains(second.Results[2].Reason, "waits for a newer change") {
		t.Fatalf("second revert = %+v", second)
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
		desktopRefusals()["no session"](f.desktop)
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
	desktopRefusals()["no session"](f.desktop)

	if first := f.previewed(t); first.RevertedRestoreRunID != nil || first.PendingCount != 1 {
		t.Fatalf("first revert = %+v", first)
	}
	f.wantFile(t, target, "legacy-after")
	if second := f.previewed(t); second.RevertCount != 1 || second.PendingCount != 1 || second.Outcome != "partial" {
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

// The text for a refusal without a remedy still says what to do.
func TestDescribePendingRevertWithoutARemedy(t *testing.T) {
	reason, remedy := describePendingRevert(&configrestore.PendingRevert{Desktop: "KDE Plasma", Cause: desktopsettings.ErrConflict})
	if !strings.Contains(reason, "another place") || remedy != "Run revert from the KDE Plasma session that the settings were restored in." {
		t.Fatalf("%q %q", reason, remedy)
	}
}
