// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A registry key that the restore created is deleted on revert, one that it replaced is reverted,
// and one that it did not write is skipped. One that it replaced has an earlier content also when
// no copy of it is left, so a revert keeps that key and says that the content is lost. The
// preview names the action that the live undo will take.
func TestPlanRevertClassifiesRegistryImportEntries(t *testing.T) {
	replaced := filepath.Join(t.TempDir(), "replaced.reg")
	if err := os.WriteFile(replaced, []byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Example\\Replaced]\r\n\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(filepath.Dir(replaced), "missing.reg")
	journal := &Journal{RunID: "plan-registry", Entries: []JournalEntry{
		{TargetPath: `HKCU\Software\Example\Untouched`, Action: "skipped_up_to_date", RestoreType: "registry-import", TargetExistedBefore: true},
		{TargetPath: `HKCU\Software\Example\NotCopied`, Action: "restored", RestoreType: "registry-import", TargetExistedBefore: true},
		{TargetPath: `HKCU\Software\Example\Missing`, Action: "restored", RestoreType: "registry-import", TargetExistedBefore: true, BackupCreated: true, BackupPath: missing},
		{TargetPath: `HKCU\Software\Example\Replaced`, Action: "restored", RestoreType: "registry-import", TargetExistedBefore: true, BackupCreated: true, BackupPath: replaced},
		{TargetPath: `HKCU\Software\Example\Created`, Action: "restored", RestoreType: "registry-import"},
	}}
	planned, err := PlanRevertWithValidation(journal, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The plan lists entries in the order a revert undoes them.
	want := []struct{ target, action, reason string }{
		{`HKCU\Software\Example\Created`, "deleted", ""},
		{`HKCU\Software\Example\Replaced`, "reverted", ""},
		{`HKCU\Software\Example\Missing`, "kept", missing},
		{`HKCU\Software\Example\NotCopied`, "kept", "made no copy"},
		{`HKCU\Software\Example\Untouched`, "skipped", ""},
	}
	if len(planned) != len(want) {
		t.Fatalf("plan = %+v, want %d entries", planned, len(want))
	}
	for index, expected := range want {
		if planned[index].Target != expected.target || planned[index].Action != expected.action || !strings.Contains(planned[index].Reason, expected.reason) {
			t.Fatalf("plan[%d] = %+v, want %+v", index, planned[index], expected)
		}
	}
}

// registryCopies has one journal with a file that a revert can undo and, above it, a registry
// target whose copy is at the returned path.
func registryCopies(t *testing.T, restoreType string) (journal *Journal, file, copied string) {
	t.Helper()
	root := t.TempDir()
	file, copied = filepath.Join(root, "settings.json"), filepath.Join(root, "copy of the target")
	earlier := filepath.Join(root, "earlier.json")
	if err := errors.Join(os.WriteFile(file, []byte("desired"), 0o600), os.WriteFile(earlier, []byte("prior"), 0o600)); err != nil {
		t.Fatal(err)
	}
	return &Journal{Entries: []JournalEntry{
		{TargetPath: file, TargetExistedBefore: true, BackupCreated: true, BackupPath: earlier, Action: "restored", RestoreType: "copy"},
		{TargetPath: `HKCU\Software\Example\Damaged`, TargetExistedBefore: true, BackupCreated: true, BackupPath: copied, Action: "restored", RestoreType: restoreType},
	}}, file, copied
}

// A copy that is there but holds no registry value or key is lost, like one that is missing. An
// error would come again on every revert and keep the older restores waiting.
func TestARevertKeepsARegistryTargetWhoseCopyIsDamaged(t *testing.T) {
	const header, key = "Windows Registry Editor Version 5.00\r\n\r\n", `[HKEY_CURRENT_USER\Software\Example\Damaged]`
	for name, test := range map[string]struct{ restoreType, content string }{
		"value, emptied":         {"registry-set", ""},
		"value, cut off":         {"registry-set", `{"key":"HKCU\\Software\\Example","valueName":"Dam`},
		"value, without its key": {"registry-set", `{}`},
		"key, emptied":           {"registry-import", ""},
		"key, header alone":      {"registry-import", header},
		"key, cut off in a name": {"registry-import", header + key[:20]},
		"key, cut off in a text": {"registry-import", header + key + "\r\n\"Setting\"=\"pri"},
		"key, another one":       {"registry-import", header + `[HKEY_CURRENT_USER\Software\Other]` + "\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			journal, file, copied := registryCopies(t, test.restoreType)
			if err := os.WriteFile(copied, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			planned, planErr := PlanRevertWithValidation(journal, "", nil)
			reverted, revertErr := RunRevertDurable(journal, "", t.TempDir())
			if err := errors.Join(planErr, revertErr); err != nil {
				t.Fatal(err)
			}
			for name, results := range map[string][]RevertResult{"preview": planned, "revert": reverted} {
				if len(results) != 2 || results[0].Action != "kept" || results[0].BackupUsed != "" || results[1].Action != "reverted" ||
					!strings.Contains(results[0].Reason, "the copy of it at "+copied+" cannot be used: ") {
					t.Errorf("%s = %+v", name, results)
				}
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != "prior" {
				t.Errorf("the other target = %q, %v", data, err)
			}
		})
	}
}

// A copy that is there and cannot be read now is an error, because the person can correct that. A
// folder in its place stands for the causes that only one system has.
func TestARevertStopsAtARegistryCopyThatCannotBeRead(t *testing.T) {
	for _, restoreType := range []string{"registry-set", "registry-import"} {
		journal, _, copied := registryCopies(t, restoreType)
		if err := os.Mkdir(copied, 0o700); err != nil {
			t.Fatal(err)
		}
		_, planErr := PlanRevertWithValidation(journal, "", nil)
		_, revertErr := RunRevertDurable(journal, "", t.TempDir())
		for name, err := range map[string]error{"preview": planErr, "revert": revertErr} {
			var unusable *UnusableCopyError
			if !errors.As(err, &unusable) || unusable.Target != journal.Entries[1].TargetPath || unusable.Copy != copied ||
				!strings.Contains(err.Error(), unusable.Target) || !strings.Contains(err.Error(), copied) {
				t.Errorf("%s, %s = %v, want the target and the copy named", restoreType, name, err)
			}
		}
	}
}

// Every character that a value can hold is whole content, also one that a restore would not accept.
func TestARegistryCopyWithUnusualTextIsNotDamaged(t *testing.T) {
	journal, _, copied := registryCopies(t, "registry-import")
	content := "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Example\\Damaged]\r\n" +
		"\"Text\"=\"two\r\nlines and \x01\"\r\n@=dword:00000001\r\n\"Bytes\"=hex:01,\\\r\n  02\r\n" +
		"\r\n[HKEY_CURRENT_USER\\Software\\Example\\Damaged\\With [brackets]]\r\n\r\n"
	if err := os.WriteFile(copied, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	planned, err := PlanRevertWithValidation(journal, "", nil)
	if err != nil || len(planned) != 2 || planned[0].Action != "reverted" {
		t.Errorf("plan = %+v, %v", planned, err)
	}
}

// Two entries of one journal can have the same target. The undo of the older one still brings its
// content back when only the copy of the newer one is lost.
func TestAnOlderEntryStillReplacesATargetWhoseNewerCopyIsLost(t *testing.T) {
	root := t.TempDir()
	file, earlier := filepath.Join(root, "settings.json"), filepath.Join(root, "earlier.json")
	if err := errors.Join(os.WriteFile(file, []byte("second"), 0o600), os.WriteFile(earlier, []byte("prior"), 0o600)); err != nil {
		t.Fatal(err)
	}
	entry := JournalEntry{TargetPath: file, TargetExistedBefore: true, BackupCreated: true, BackupPath: earlier, Action: "restored", RestoreType: "copy"}
	newer := entry
	newer.BackupPath = filepath.Join(root, "missing.json")
	results, err := RunRevertDurable(&Journal{Entries: []JournalEntry{entry, newer}}, "", t.TempDir())
	if err != nil || len(results) != 2 || results[0].Action != "kept" || results[1].Action != "reverted" {
		t.Fatalf("results = %+v, %v", results, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "prior" {
		t.Errorf("target = %q, %v", data, err)
	}
}
