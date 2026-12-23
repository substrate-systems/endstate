// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// TestAJournalOf2370NamesAKeyThatNoRevertPutsBack has a journal with registry targets that an engine up
// to 2.37.0 wrote and that a restore refuses now. The revert names each key and its copy, promises
// no other undo of it, undoes the rest of the run, and leaves the way free to the run before it.
func TestAJournalOf2370NamesAKeyThatNoRevertPutsBack(t *testing.T) {
	f := newTwoTargetFixture(t)
	f.restore(f.manifest)
	file, folder := filepath.Join(f.home, "later.txt"), t.TempDir()
	journal := restore.Journal{RunID: "restore-old", Timestamp: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
	copies := map[string]string{}
	for index, target := range []string{
		`HKCU\Software\App `, `HKCU\Software \App`, `HKCU\Software\\App`, `HKCU\Software\Classes`, `HKCU\Software`,
		`HKCU\Software\` + strings.Repeat("n", 216),
	} {
		copied := filepath.Join(folder, string(rune('a'+index))+".reg")
		if err := os.WriteFile(copied, []byte("Windows Registry Editor Version 5.00\r\n\r\n["+target+"]\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		copies[target] = copied
		journal.Entries = append(journal.Entries, restore.JournalEntry{
			TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: copied,
			Action: "restored", RestoreType: "registry-import",
		})
	}
	journal.Entries = append(journal.Entries, restore.JournalEntry{TargetPath: `HKCU:\Software\App`, Action: "restored", RestoreType: "registry-import"})
	copies[`HKCU:\Software\App`] = "The restore made no copy"
	writeStopFiles(t, f.home, map[string]string{"later.txt": "after"})
	journal.Entries = append(journal.Entries, restore.JournalEntry{TargetPath: file, Action: "restored", RestoreType: "copy"})
	data, err := restore.EncodeJournal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.root, "logs", "restore-journal-restore-old.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	planned, done := revertItems(t, RevertFlags{DryRun: true}), revertItems(t, RevertFlags{})
	for _, items := range []map[string]RevertItem{planned, done} {
		for target, copied := range copies {
			if item := items[target]; item.Status != "kept" || !strings.Contains(item.Reason, "does not undo") || !strings.Contains(item.Reason, copied) ||
				strings.Contains(item.Remediation, "older change") {
				t.Errorf("%s = %+v, want kept with %s", target, item, copied)
			}
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file of the same run stayed: %v", err)
	}
	f.revertAgrees()
	f.homeIs("after the revert of the run before it", f.before)
}

// A replaced key that Windows does not rename back has one remedy, and the copy has no part in it.
func TestAKeyThatIsAwayHasARemedyOfItsOwn(t *testing.T) {
	target := registryfile.Place{Parent: `Software\Vendor`, Name: "App"}
	held := registryfile.Place{Parent: `Software\Vendor`, Name: ".App.endstate-revert-0123456789abcdef-held"}
	for madeAgain, want := range map[bool]string{false: "Rename the registry key " + held.Key() + " to App, then revert again.", true: "Revert again."} {
		failure := legacyRevertFailure(errors.Join(errors.New("another step"),
			&restore.HeldKeyError{Held: held, Target: target, MadeAgain: madeAgain, Err: errors.New("access is denied")}))
		if failure.Code != envelope.ErrRestoreFailed || failure.Remediation != want || strings.Contains(failure.Message, held.Key()) == madeAgain {
			t.Errorf("made again %v: failure = %+v, want %s", madeAgain, failure, want)
		}
		if detail, _ := failure.Detail.(map[string]string); detail["target"] != target.Key() || detail["reason"] != "access is denied" {
			t.Errorf("made again %v: detail = %+v", madeAgain, failure.Detail)
		}
	}
}

// What stays beside a target is the replaced content or a copy that an undo put there.
func TestWhatStaysBesideATargetHasItsOwnName(t *testing.T) {
	const beside = `HKCU\Software\.App.endstate-revert-0123456789abcdef-`
	stage, held := movedAsideNote([]string{beside + "stage"}), movedAsideNote([]string{beside + "held"})
	if !strings.Contains(stage, beside+"stage") || !strings.Contains(stage, "a copy that an undo put") || strings.Contains(stage, "moved aside") {
		t.Errorf("the stage: %s", stage)
	}
	if !strings.Contains(held, beside+"held") || !strings.Contains(held, "moved aside") || strings.Contains(held, "a copy that") {
		t.Errorf("the held key: %s", held)
	}
	if both := movedAsideNote([]string{beside + "held", beside + "stage"}); both != held+stage {
		t.Errorf("both: %s", both)
	}
}

func revertItems(t *testing.T, flags RevertFlags) map[string]RevertItem {
	t.Helper()
	raw, err := RunRevert(flags)
	if err != nil {
		t.Fatalf("revert %+v = %+v", flags, err)
	}
	items := map[string]RevertItem{}
	for _, item := range raw.(*RevertData).Results {
		items[item.TargetPath] = item
	}
	return items
}

// What Windows leaves out of a copy has a remedy of its own: the copy that the restore made has no part
// in it.
func TestAKeyThatWindowsCannotCopyHasARemedyOfItsOwn(t *testing.T) {
	const target, key = `HKCU\Software\App`, `HKCU\Software\App\Long`
	value := "Since"
	for want, lack := range map[string]*registryfile.LackError{
		"Windows cannot copy the registry key " + key + ". Rename or delete it in the Registry Editor, then revert again.":                        {Key: key},
		"Windows cannot copy the value \"Since\" of the registry key " + key + ". Rename or delete it in the Registry Editor, then revert again.": {Key: key, Value: &value},
	} {
		for _, err := range []error{lack, &restore.UnusableCopyError{Target: target, Copy: "prior.reg", Err: lack}} {
			failure := legacyRevertFailure(err)
			if failure.Code != envelope.ErrRestoreFailed || failure.Remediation != want {
				t.Errorf("failure = %+v, want %s", failure, want)
			}
			if detail, _ := failure.Detail.(map[string]string); detail["reason"] != lack.Error() || (err != error(lack)) != (detail["target"] == target) {
				t.Errorf("detail = %+v", failure.Detail)
			}
		}
	}
}

// A revert that fails has no list of results, so a warning names what stays beside a target.
func TestAFailedRevertNamesWhatStaysBesideATarget(t *testing.T) {
	const target, held = `HKCU\Software\App`, `HKCU\Software\.App.endstate-revert-0123456789abcdef-held`
	for _, unchanged := range []bool{false, true} {
		said := revertedBefore([]restore.RevertResult{{Target: target, Action: "reverted", MovedAside: []string{held}, Unchanged: unchanged}})
		if len(said) == 0 || !strings.HasPrefix(said[0].Message, target+": what Endstate moved aside stays in "+held+",") || (len(said) == 2) == unchanged {
			t.Errorf("unchanged %v: %+v", unchanged, said)
		}
	}
}
