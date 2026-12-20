// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import "testing"

// A registry key the restore created is deleted on revert, one it replaced is
// reverted, and one it left alone is skipped. The preview and the real revert
// both take that from legacyRegistryRevertAction, so the undo preview names the
// action the live undo will take.
func TestPlanRevertClassifiesRegistryImportEntries(t *testing.T) {
	journal := &Journal{RunID: "plan-registry", Entries: []JournalEntry{
		{TargetPath: `HKCU\Software\Example\Untouched`, Action: "restored", RestoreType: "registry-import", TargetExistedBefore: true},
		{TargetPath: `HKCU\Software\Example\Replaced`, Action: "restored", RestoreType: "registry-import", TargetExistedBefore: true, BackupCreated: true, BackupPath: "replaced.reg"},
		{TargetPath: `HKCU\Software\Example\Created`, Action: "restored", RestoreType: "registry-import"},
	}}
	planned, err := PlanRevertWithValidation(journal, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The plan lists entries in the order a revert undoes them.
	want := []struct{ target, action string }{
		{`HKCU\Software\Example\Created`, "deleted"},
		{`HKCU\Software\Example\Replaced`, "reverted"},
		{`HKCU\Software\Example\Untouched`, "skipped"},
	}
	if len(planned) != len(want) {
		t.Fatalf("plan = %+v, want %d entries", planned, len(want))
	}
	for index, expected := range want {
		if planned[index].Target != expected.target || planned[index].Action != expected.action {
			t.Fatalf("plan[%d] = %+v, want %s %s", index, planned[index], expected.action, expected.target)
		}
	}
}
