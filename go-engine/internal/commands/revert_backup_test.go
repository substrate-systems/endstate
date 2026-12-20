// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// backupFiles returns the content of every file under folder, by path.
func backupFiles(t *testing.T, folder string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		data, err := os.ReadFile(path)
		found[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A user edits a restored file, then undoes the restore. The undo replaces the
// edited file, so the edit must be in the folder that backupLocation names:
// the revert never overwrites without a backup.
func TestRunRevertKeepsEditsMadeAfterTheRestoreInBackupLocation(t *testing.T) {
	for _, kind := range []string{"store", "registered", "plain"} {
		t.Run(kind, func(t *testing.T) {
			fixture := newRevertFixture(t, kind)
			edited := map[string]string{}
			for target, prior := range fixture.prior {
				if strings.HasSuffix(target, "generation-settings.json") {
					continue // a generation revert restores the target the restore removed
				}
				edited[target] = "edited-after-restore " + filepath.Base(target)
				if err := os.WriteFile(target, []byte(edited[target]), 0o600); err != nil {
					t.Fatal(err)
				}
				_ = prior
			}

			got, envErr := RunRevert(RevertFlags{})
			if envErr != nil {
				t.Fatalf("revert: %+v", envErr)
			}
			wire, keys := decodeRevertWire(t, got)
			if wire.BackupLocation == nil {
				t.Fatalf("backupLocation = %s after a revert that replaced %d edited files", keys["backupLocation"], len(edited))
			}
			if !filepath.IsAbs(*wire.BackupLocation) || filepath.Base(filepath.Dir(*wire.BackupLocation)) != "backups" {
				t.Fatalf("backupLocation = %q, want a folder under state/backups", *wire.BackupLocation)
			}
			kept := backupFiles(t, *wire.BackupLocation)
			for target, content := range edited {
				found := false
				for _, saved := range kept {
					found = found || saved == content
				}
				if !found {
					t.Errorf("edit %q of %s is not in backupLocation %s: %v", content, target, *wire.BackupLocation, kept)
				}
			}
			for target, content := range fixture.prior {
				data, err := os.ReadFile(target)
				switch {
				case content == "" && !os.IsNotExist(err):
					t.Errorf("created target %s still exists: %q", target, data)
				case content != "" && (err != nil || string(data) != content):
					t.Errorf("target %s = %q, %v, want %q", target, data, err, content)
				}
			}
		})
	}
}

// A preview tells the person which targets a live revert will back up before it
// replaces them: a legacy target edited after the restore says so, and a target
// still holding what the restore wrote does not.
func TestRunRevertPreviewNamesTheEditedLegacyTargetsItWillBackUp(t *testing.T) {
	for _, kind := range []string{"registered", "plain"} {
		t.Run(kind, func(t *testing.T) {
			fixture := newRevertFixture(t, kind)
			edited := ""
			for target := range fixture.prior {
				if filepath.Base(target) == "replaced-settings.json" {
					edited = target
				}
			}
			if err := os.WriteFile(edited, []byte("edited-after-restore"), 0o600); err != nil {
				t.Fatal(err)
			}

			previewData, envErr := RunRevert(RevertFlags{DryRun: true})
			if envErr != nil {
				t.Fatalf("preview: %+v", envErr)
			}
			preview, _ := decodeRevertWire(t, previewData)
			named := 0
			for _, item := range preview.Results {
				changed := strings.Contains(item.Reason, "changed since the restore") && strings.Contains(item.Reason, "backed up")
				switch {
				case item.TargetPath == edited && !changed:
					t.Errorf("preview reason for the edited target = %q, want it to say the target changed and will be backed up", item.Reason)
				case item.TargetPath != edited && changed:
					t.Errorf("preview reason for %s = %q, but the target still holds what the restore wrote", item.TargetPath, item.Reason)
				}
				if item.TargetPath == edited {
					named++
				}
			}
			if named == 0 {
				t.Fatalf("preview does not list the edited target: %+v", preview.Results)
			}

			liveData, envErr := RunRevert(RevertFlags{})
			if envErr != nil {
				t.Fatalf("revert: %+v", envErr)
			}
			live, _ := decodeRevertWire(t, liveData)
			if live.BackupLocation == nil {
				t.Fatal("the live revert backed up nothing, but the preview said it would")
			}
			found := false
			for _, saved := range backupFiles(t, *live.BackupLocation) {
				found = found || saved == "edited-after-restore"
			}
			if !found {
				t.Fatalf("the edit is not in backupLocation %s", *live.BackupLocation)
			}
		})
	}
}

// A revert that replaces nothing reports no backup folder, not an empty one.
func TestRunRevertWithNothingToReplaceReportsNoBackupLocation(t *testing.T) {
	fixture := newRevertFixture(t, "plain")
	for target := range fixture.prior {
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
	}
	got, envErr := RunRevert(RevertFlags{})
	if envErr != nil {
		t.Fatalf("revert: %+v", envErr)
	}
	_, keys := decodeRevertWire(t, got)
	if string(keys["backupLocation"]) != "null" {
		t.Fatalf("backupLocation = %s, want null when nothing was replaced", keys["backupLocation"])
	}
}

// A revert that fails after it copied a target tells the caller where the
// copy is, so the person can find what the revert already replaced.
func TestRunRevertFailureAfterACopyReportsTheBackupLocation(t *testing.T) {
	repoRoot := t.TempDir()
	logsDir := filepath.Join(repoRoot, "logs")
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repoRoot, "settings.json")
	if err := os.WriteFile(target, []byte("edited-after-restore"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := restore.Journal{
		RunID: "copy-then-fail", Timestamp: time.Now().UTC().Format(time.RFC3339),
		Entries: []restore.JournalEntry{{TargetPath: target, Action: "restored", RestoreType: "copy"}},
	}
	data, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "restore-journal-copy-then-fail.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	originalRoot, originalRevert := resolveRepoRootFn, runDurableLegacyRevertFn
	resolveRepoRootFn = func() string { return repoRoot }
	runDurableLegacyRevertFn = func(_ *restore.Journal, _, _ string, _ *validationmode.Context, replaced *restore.RevertBackup) ([]restore.RevertResult, error) {
		if err := replaced.Save(target); err != nil {
			t.Fatal(err)
		}
		return nil, errors.New("a later entry failed")
	}
	t.Cleanup(func() { resolveRepoRootFn, runDurableLegacyRevertFn = originalRoot, originalRevert })

	_, envErr := RunRevert(RevertFlags{})
	if envErr == nil {
		t.Fatal("revert unexpectedly succeeded")
	}
	detail, _ := envErr.Detail.(map[string]string)
	if detail["backupLocation"] == "" {
		t.Fatalf("error detail = %#v, want the backup folder that already holds a copy", envErr.Detail)
	}
	var kept []string
	for _, content := range backupFiles(t, detail["backupLocation"]) {
		kept = append(kept, content)
	}
	if len(kept) != 1 || kept[0] != "edited-after-restore" {
		t.Fatalf("backup folder holds %q, want the edited bytes", kept)
	}
}

// restoreGenerationCopy runs one generation-aware config set that copies source
// over target, as one member of the restore run the guard belongs to.
func restoreGenerationCopy(t *testing.T, guard *configrestore.Guard, runID, captureID, source, target string) {
	t.Helper()
	transactionRoot, err := guard.CreateTransactionRoot(captureID)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := configrestore.PrepareSnapshots(context.Background(), configrestore.SnapshotRequest{
		Set: &configrestore.MaterializedSet{Actions: []configrestore.Action{{
			Kind: configrestore.ActionCopy, Strategy: "copy", Source: source, Target: target,
			SourceMode: 0o600, SnapshotRequired: true,
		}}},
		TransactionRoot: transactionRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	lineage := configRestoreTestLineage(captureID)
	lineage.RunID = runID
	intent, err := configrestore.PersistJournalIntent(context.Background(), configrestore.JournalIntentRequest{
		Prepared: prepared, TransactionRoot: transactionRoot, Lineage: lineage,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := configrestore.ExecuteConfigSetTransaction(context.Background(), configrestore.TransactionRequest{
		Prepared: prepared, Intent: intent,
	}); err != nil || result.Status() != configrestore.TransactionRestored {
		t.Fatalf("transaction %s = %+v, %v", captureID, result, err)
	}
}

// A generation-aware restore records the state it wrote. A revert refuses a
// target that holds neither that state nor the state before it, because
// replacing it would destroy an edit the engine cannot reconstruct. The refusal
// carries a stable reason so the app can explain it. It is a verdict on the
// whole restore run: with the oldest of three config sets edited, which the
// revert reaches last, the two newer sets stay restored, no backup folder
// appears and no set is marked reverted.
func TestRunRevertRefusesAnEditedGenerationTargetBeforeChangingAnything(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		name := map[bool]string{true: "dry run", false: "live run"}[dryRun]
		t.Run(name, func(t *testing.T) {
			repoRoot := t.TempDir()
			stateDir := filepath.Join(repoRoot, "state")
			if err := os.MkdirAll(stateDir, 0o700); err != nil {
				t.Fatal(err)
			}
			const runID = "apply-three-sets"
			guard, err := configrestore.BeginLive(context.Background(), stateDir, runID, nil)
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(repoRoot, "desired.json")
			if err := os.WriteFile(source, []byte("restored"), 0o600); err != nil {
				t.Fatal(err)
			}
			// Oldest first: the revert undoes them newest first.
			targets := []string{
				filepath.Join(repoRoot, "oldest.json"), filepath.Join(repoRoot, "middle.json"), filepath.Join(repoRoot, "newest.json"),
			}
			for index, target := range targets {
				if err := os.WriteFile(target, []byte("before-restore"), 0o600); err != nil {
					t.Fatal(err)
				}
				restoreGenerationCopy(t, guard, runID, fmt.Sprintf("capture-set-%d", index), source, target)
			}
			if err := guard.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(targets[0], []byte("edited-after-restore"), 0o600); err != nil {
				t.Fatal(err)
			}
			originalRoot := resolveRepoRootFn
			resolveRepoRootFn = func() string { return repoRoot }
			t.Cleanup(func() { resolveRepoRootFn = originalRoot })
			before := treeSnapshot(t, repoRoot)

			_, envErr := RunRevert(RevertFlags{DryRun: dryRun})
			if envErr == nil || envErr.Code != envelope.ErrRestoreFailed {
				t.Fatalf("revert of an edited generation target = %+v, want RESTORE_FAILED", envErr)
			}
			detail, _ := envErr.Detail.(map[string]string)
			if detail["reason"] != "target_changed_since_restore" {
				t.Fatalf("error detail = %#v, want reason target_changed_since_restore", envErr.Detail)
			}
			if location, reported := detail["backupLocation"]; reported {
				t.Fatalf("refused revert reports a backup folder %q, want none", location)
			}
			// The message above already says what failed, so the remediation is the one instruction.
			if strings.Contains(envErr.Remediation, ". ") {
				t.Fatalf("remediation %q restates the failure, want one instruction", envErr.Remediation)
			}
			// A client may show the remediation beside any message, so it names what to change.
			if !strings.Contains(envErr.Remediation, "setting") || strings.Contains(envErr.Remediation, " it ") {
				t.Fatalf("remediation %q does not stand alone, want it to name the setting without a pronoun for it", envErr.Remediation)
			}
			if changed := treeDifference(before, treeSnapshot(t, repoRoot)); len(changed) > 0 {
				t.Fatalf("refused revert changed files under the root: %v", changed)
			}
			for index, want := range []string{"edited-after-restore", "restored", "restored"} {
				if content, err := os.ReadFile(targets[index]); err != nil || string(content) != want {
					t.Fatalf("target %d = %q, %v, want %q left in place", index, content, err, want)
				}
			}
		})
	}
}
