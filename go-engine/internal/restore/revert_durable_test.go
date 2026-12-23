// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRunRevertDurableResumesAfterMutationBeforeCompletion(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "settings.json")
	backup := filepath.Join(root, "settings.backup.json")
	if err := os.WriteFile(target, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	workRoot := t.TempDir()
	originalCheckpoint := durableRevertCheckpoint
	fired := false
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_replaced" && !fired {
			fired = true
			return errors.New("simulated crash")
		}
		return nil
	}
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })

	// The target changed back before the step that failed, so only this run says so.
	results, err := RunRevertDurable(journal, "", workRoot)
	if err == nil || !strings.Contains(err.Error(), "simulated crash") || len(results) != 1 || results[0].Action != "reverted" || results[0].Unchanged {
		t.Fatalf("first revert = %+v, %v", results, err)
	}
	durableRevertCheckpoint = originalCheckpoint
	results, err = RunRevertDurable(journal, "", workRoot)
	if err != nil || len(results) != 1 || results[0].Action != "reverted" || !results[0].Unchanged {
		t.Fatalf("resumed results = %+v, %v", results, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "prior" {
		t.Fatalf("resumed target = %q, %v", data, err)
	}

	if err := os.WriteFile(target, []byte("post-revert-user-edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if results, err = RunRevertDurable(journal, "", workRoot); err != nil || len(results) != 1 || !results[0].Unchanged {
		t.Fatalf("completed replay = %+v, %v", results, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "post-revert-user-edit" {
		t.Fatalf("completed replay overwrote target = %q, %v", data, err)
	}
}

// A target that changed after a revert stopped gets the earlier state like any other, and its
// content is kept. Before, every later revert refused it.
func TestRunRevertDurableKeepsACopyOfAnEditAfterACrash(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "settings.json")
	backup := filepath.Join(root, "settings.backup.json")
	if err := os.WriteFile(target, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	workRoot := t.TempDir()
	originalCheckpoint := durableRevertCheckpoint
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_replaced" {
			return errors.New("simulated crash")
		}
		return nil
	}
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	if _, err := RunRevertDurable(journal, "", workRoot); err == nil {
		t.Fatal("first revert unexpectedly completed")
	}
	if err := os.WriteFile(target, []byte("user-edit-after-crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	durableRevertCheckpoint = originalCheckpoint
	replaced := testRevertBackup(t, nil)
	if _, err := RunRevertDurableWithValidation(journal, "", workRoot, nil, replaced); err != nil {
		t.Fatalf("retry error = %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "prior" {
		t.Fatalf("target after the retry = %q, %v", data, err)
	}
	copies, _ := filepath.Glob(filepath.Join(replaced.Dir(), "*", "settings.json"))
	if len(copies) != 1 {
		t.Fatalf("copies of the edit = %q", copies)
	}
	if data, err := os.ReadFile(copies[0]); err != nil || string(data) != "user-edit-after-crash" {
		t.Fatalf("copy of the edit = %q, %v", data, err)
	}
}

func TestRunRevertDurableKeepsACopyOfAnEditBetweenTwoEntries(t *testing.T) {
	root := t.TempDir()
	firstTarget := filepath.Join(root, "first.json")
	firstBackup := filepath.Join(root, "first.backup.json")
	secondTarget := filepath.Join(root, "second.json")
	secondBackup := filepath.Join(root, "second.backup.json")
	for path, content := range map[string]string{
		firstTarget: "first-desired", firstBackup: "first-prior",
		secondTarget: "second-desired", secondBackup: "second-prior",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	journal := &Journal{Entries: []JournalEntry{
		{TargetPath: firstTarget, TargetExistedBefore: true, BackupCreated: true, BackupPath: firstBackup, Action: "restored", RestoreType: "copy"},
		{TargetPath: secondTarget, TargetExistedBefore: true, BackupCreated: true, BackupPath: secondBackup, Action: "restored", RestoreType: "copy"},
	}}
	originalCheckpoint := durableRevertCheckpoint
	durableRevertCheckpoint = func(phase string, index int) error {
		if phase == "after_entry_completed" && index == 1 {
			return errors.New("simulated crash between entries")
		}
		return nil
	}
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	workRoot := t.TempDir()
	results, err := RunRevertDurable(journal, "", workRoot)
	if err == nil || len(results) != 1 || results[0].Target != secondTarget {
		t.Fatalf("first pass results = %+v, %v", results, err)
	}
	if err := os.WriteFile(firstTarget, []byte("user-edit-after-crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	durableRevertCheckpoint = originalCheckpoint
	replaced := testRevertBackup(t, nil)
	if _, err := RunRevertDurableWithValidation(journal, "", workRoot, nil, replaced); err != nil {
		t.Fatalf("retry error = %v", err)
	}
	if data, err := os.ReadFile(firstTarget); err != nil || string(data) != "first-prior" {
		t.Fatalf("first target after the retry = %q, %v", data, err)
	}
	copies, _ := filepath.Glob(filepath.Join(replaced.Dir(), "*", "first.json"))
	if len(copies) != 1 {
		t.Fatalf("copies of the edit = %q", copies)
	}
	if data, err := os.ReadFile(copies[0]); err != nil || string(data) != "user-edit-after-crash" {
		t.Fatalf("copy of the edit = %q, %v", data, err)
	}
}

func TestRunRevertDurablePreflightsRepeatedTargetAsStateChain(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "settings.json")
	firstBackup := filepath.Join(root, "first.backup.json")
	secondBackup := filepath.Join(root, "second.backup.json")
	for path, content := range map[string]string{
		target: "after-second", firstBackup: "original", secondBackup: "after-first",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	journal := &Journal{Entries: []JournalEntry{
		{TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: firstBackup, Action: "restored", RestoreType: "copy"},
		{TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: secondBackup, Action: "restored", RestoreType: "copy"},
	}}
	results, err := RunRevertDurable(journal, "", t.TempDir())
	if err != nil || len(results) != 2 {
		t.Fatalf("repeated-target results = %+v, %v", results, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "original" {
		t.Fatalf("repeated-target final state = %q, %v", data, err)
	}
}

func TestRunRevertDurableReconcilesAbandonedRecordPublicationTemp(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "settings.json")
	backup := filepath.Join(root, "settings.backup.json")
	if err := os.WriteFile(target, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	workRoot := t.TempDir()
	abandoned := filepath.Join(workRoot, ".legacy-revert-record-12345.tmp")
	if err := os.WriteFile(abandoned, []byte("torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	if _, err := RunRevertDurable(journal, "", workRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(abandoned); !os.IsNotExist(err) {
		t.Fatalf("abandoned publication temp survived: %v", err)
	}
}

func TestRunRevertDurableResumesDirectorySwapAfterOriginalIsHeld(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "settings")
	backup := filepath.Join(root, "backup")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "desired.json"), []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "prior.json"), []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	workRoot := t.TempDir()
	originalCheckpoint := durableRevertCheckpoint
	fired := false
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_held" && !fired {
			fired = true
			return errors.New("simulated crash")
		}
		return nil
	}
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	if _, err := RunRevertDurable(journal, "", workRoot); err == nil {
		t.Fatal("first revert unexpectedly completed")
	}
	durableRevertCheckpoint = originalCheckpoint
	if _, err := RunRevertDurable(journal, "", workRoot); err != nil {
		t.Fatalf("resumed directory revert = %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "prior.json")); err != nil || string(data) != "prior" {
		t.Fatalf("directory target = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(target, "desired.json")); !os.IsNotExist(err) {
		t.Fatalf("desired-only file survived revert: %v", err)
	}
}

// TestARevertGoesOnWhenACopyComesBack has two entries of one target. The newer copy is missing while
// the first revert runs, which stops, and is back for the second.
func TestARevertGoesOnWhenACopyComesBack(t *testing.T) {
	root := t.TempDir()
	target, older, newer := filepath.Join(root, "a.txt"), filepath.Join(root, "older"), filepath.Join(root, "newer")
	for path, content := range map[string]string{target: "third", older: "first", newer + ".away": "second"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry := JournalEntry{TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: older, Action: "restored", RestoreType: "copy"}
	again := entry
	again.BackupPath = newer
	journal, workRoot := &Journal{Entries: []JournalEntry{entry, again}}, t.TempDir()
	original := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = original })
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_held" {
			return errors.New("stopped")
		}
		return nil
	}
	if _, err := RunRevertDurable(journal, "", workRoot); err == nil {
		t.Fatal("the first revert did not stop")
	}
	durableRevertCheckpoint = original
	if err := os.Rename(newer+".away", newer); err != nil {
		t.Fatal(err)
	}
	if _, err := RunRevertDurable(journal, "", workRoot); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "first" {
		t.Errorf("target = %q, %v", data, err)
	}
}

// An engine that overwrote a target without a copy recorded only that the target existed. That is
// no entry without a change: its earlier content is lost, and the revert says so.
func TestARevertNamesATargetThatWasOverwrittenWithoutACopy(t *testing.T) {
	target := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(target, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{
		{TargetPath: target, TargetExistedBefore: true, Action: "restored", RestoreType: "copy"},
		{TargetPath: target, TargetExistedBefore: true, Action: "skipped_up_to_date", RestoreType: "copy"},
	}}
	planned, err := PlanRevertWithValidation(journal, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	reverted, err := RunRevertDurable(journal, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, results := range map[string][]RevertResult{"preview": planned, "revert": reverted} {
		if len(results) != 2 || results[0].Action != "skipped" || results[1].Action != "kept" || !strings.Contains(results[1].Reason, "cannot be brought back") {
			t.Errorf("%s = %+v", name, results)
		}
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "desired" {
		t.Errorf("target = %q, %v", data, err)
	}
}

// A stopped revert has a complete copy of the earlier content beside the target, so it still ends
// when the copy of the restore is gone.
func TestAStoppedRevertEndsWithoutTheCopyOfTheRestore(t *testing.T) {
	root := t.TempDir()
	target, backup := filepath.Join(root, "settings.json"), filepath.Join(root, "backup.json")
	if err := errors.Join(os.WriteFile(target, []byte("desired"), 0o600), os.WriteFile(backup, []byte("prior"), 0o600)); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	workRoot := t.TempDir()
	original := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = original })
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_held" {
			return errors.New("simulated stop")
		}
		return nil
	}
	if _, err := RunRevertDurable(journal, "", workRoot); err == nil {
		t.Fatal("the first revert was not stopped")
	}
	durableRevertCheckpoint = original
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	results, err := RunRevertDurable(journal, "", workRoot)
	if err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Errorf("the next revert = %+v, %v", results, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "prior" {
		t.Errorf("target = %q, %v", data, err)
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".settings.json.endstate-revert-*")); len(left) != 0 {
		t.Errorf("the revert left %q", left)
	}
}

func TestRunRevertDurableKeepsATargetBehindALink(t *testing.T) {
	root := t.TempDir()
	realParent := filepath.Join(root, "real")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(realParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(realParent, "settings.json")
	if err := os.WriteFile(target, []byte("desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, "backup.json")
	if err := os.WriteFile(backup, []byte("prior"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkedParent := filepath.Join(root, "linked")
	if err := os.Symlink(outside, linkedParent); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	outsideTarget := filepath.Join(outside, "settings.json")
	if err := os.WriteFile(outsideTarget, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: filepath.Join(linkedParent, "settings.json"), TargetExistedBefore: true,
		BackupCreated: true, BackupPath: backup, Action: "restored", RestoreType: "copy",
	}}}
	results, err := RunRevertDurable(journal, "", t.TempDir())
	if err != nil || len(results) != 1 || results[0].Action != "kept" || results[0].BackupUsed != backup || !strings.Contains(results[0].Reason, linkedParent+" is now a link") {
		t.Fatalf("results = %+v, %v", results, err)
	}
	if data, err := os.ReadFile(outsideTarget); err != nil || string(data) != "keep" {
		t.Fatalf("linked parent target changed = %q, %v", data, err)
	}
}

// Two runs can create the same file, and their journal entries are then equal. The stopped undo of
// the older run left the file beside its place, which must not stop the undo of the newer run.
func TestTwoRunsThatCreatedTheSameFileAreBothUndone(t *testing.T) {
	target := filepath.Join(t.TempDir(), "settings.json")
	journal := &Journal{Entries: []JournalEntry{{TargetPath: target, Action: "restored", RestoreType: "copy"}}}
	older, newer := filepath.Join(t.TempDir(), "older"), filepath.Join(t.TempDir(), "newer")
	for _, work := range []string{older, newer} {
		if err := os.Mkdir(work, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	replaced := testRevertBackup(t, nil)
	undo := func(work string) error {
		_, err := RunRevertDurableWithValidation(journal, "", work, nil, replaced)
		return err
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(target, "older")
	originalCheckpoint := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_target_held" {
			return errors.New("simulated crash")
		}
		return nil
	}
	if err := undo(older); err == nil {
		t.Fatal("the first undo did not stop")
	}
	durableRevertCheckpoint = originalCheckpoint
	held := scratchBeside(t, target)
	if len(held) != 1 {
		t.Fatalf("the stopped undo left %q", held)
	}
	// An app that has the file open goes on writing to it under its new name.
	write(held[0], "written since")

	write(target, "newer")
	if err := undo(newer); err != nil {
		t.Fatalf("undo of the newer run: %v", err)
	}
	if data, err := os.ReadFile(held[0]); err != nil || string(data) != "written since" {
		t.Errorf("the undo of the newer run changed what the older one left: %q, %v", data, err)
	}
	if err := undo(older); err != nil {
		t.Fatalf("undo of the older run: %v", err)
	}
	if left := scratchBeside(t, target); len(left) != 0 {
		t.Errorf("the undo left %q", left)
	}
	copies := revertBackupContents(t, replaced)
	for _, content := range []string{"older", "written since", "newer"} {
		if !slices.Contains(copies, content) {
			t.Errorf("no copy holds %q; copies: %q", content, copies)
		}
	}
}

// One journal can create the same file twice, which gives two equal entries.
func TestEqualEntriesOfAJournalGetTheirOwnScratchNames(t *testing.T) {
	target := filepath.Join(t.TempDir(), "settings.json")
	created := JournalEntry{TargetPath: target, Action: "restored", RestoreType: "copy"}
	workRoot := t.TempDir()
	if _, err := RunRevertDurable(&Journal{Entries: []JournalEntry{created, created}}, "", workRoot); err != nil {
		t.Fatal(err)
	}
	first, _, firstErr := readDurableLegacyPrepared(filepath.Join(workRoot, "entry-000000.json"))
	second, _, secondErr := readDurableLegacyPrepared(filepath.Join(workRoot, "entry-000001.json"))
	if err := errors.Join(firstErr, secondErr); err != nil {
		t.Fatal(err)
	}
	if first.HeldPath == "" || first.HeldPath == second.HeldPath || first.StagePath == second.StagePath {
		t.Errorf("scratch names = %q, %q and %q, %q", first.HeldPath, first.StagePath, second.HeldPath, second.StagePath)
	}
}

// An engine up to 2.37.0 made the names from the entry alone. A revert that it left half-done goes
// on with the names in its record.
func TestARevertThatEngine2370LeftHalfDoneIsFinished(t *testing.T) {
	target := filepath.Join(t.TempDir(), "settings.json")
	entry := JournalEntry{TargetPath: target, Action: "restored", RestoreType: "copy"}
	digest, err := durableLegacyJournalEntryDigest(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("restored"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := scanDurableLegacyFilesystemState(target, legacyValidationBoundary{})
	if err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(filepath.Dir(target), ".settings.json.endstate-revert-"+digest[:16]+"-held")
	if err := os.Rename(target, held); err != nil {
		t.Fatal(err)
	}
	workRoot := t.TempDir()
	if err := writeImmutableDurableJSON(filepath.Join(workRoot, "entry-000000.json"), durableLegacyRevertPrepared{
		Version: durableLegacyRevertVersion, EntryDigest: digest, Target: target,
		Before: before, Desired: absentDurableLegacyState(),
		StagePath: strings.TrimSuffix(held, "held") + "stage", HeldPath: held,
	}); err != nil {
		t.Fatal(err)
	}

	replaced := testRevertBackup(t, nil)
	results, err := RunRevertDurableWithValidation(&Journal{Entries: []JournalEntry{entry}}, "", workRoot, nil, replaced)
	if err != nil || len(results) != 1 || results[0].Action != "deleted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	if left := scratchBeside(t, target); len(left) != 0 {
		t.Errorf("the revert left %q", left)
	}
	if copies := revertBackupContents(t, replaced); !slices.Contains(copies, "restored") {
		t.Errorf("no copy holds what the earlier engine moved aside; copies: %q", copies)
	}
}

// scratchBeside lists what a revert has put beside target.
func scratchBeside(t *testing.T, target string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".endstate-revert-*"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

// revertBackupContents gives the content of each file that a revert backup holds.
func revertBackupContents(t *testing.T, backup *RevertBackup) []string {
	t.Helper()
	var contents []string
	err := filepath.WalkDir(backup.Dir(), func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		contents = append(contents, string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return contents
}
