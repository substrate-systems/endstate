// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"
)

// TestRestoreRegistrySetLeavesAPriorValueItCannotBackUpUnchanged catches
// restore writing over a prior value that its backup cannot restore. A value
// that cannot be read would be backed up as "absent", so revert would delete
// it; a value of an unsupported type would be backed up without its data, so
// revert could not put it back. Either way the old data would be lost.
func TestRestoreRegistrySetLeavesAPriorValueItCannotBackUpUnchanged(t *testing.T) {
	originalRead, originalWrite := registrySetReadNative, registrySetWriteNative
	t.Cleanup(func() { registrySetReadNative, registrySetWriteNative = originalRead, originalWrite })
	registrySetWriteNative = func(string, string, string, string) error {
		t.Error("restore wrote over a value that its backup cannot restore")
		return nil
	}

	for _, test := range []struct {
		name        string
		read        func(string, string) (bool, string, string, bool, error)
		wantMessage string
	}{
		{
			name: "unreadable",
			read: func(string, string) (bool, string, string, bool, error) {
				return false, "", "", true, errors.New("Access is denied.")
			},
			wantMessage: registrySetUnreadablePriorMessage,
		},
		{
			// The read reports an existing REG_BINARY value with an empty type.
			name: "unsupported type",
			read: func(string, string) (bool, string, string, bool, error) {
				return true, "", "", true, nil
			},
			wantMessage: registrySetUnsupportedPriorMessage,
		},
	} {
		registrySetReadNative = test.read
		for _, preview := range []bool{true, false} {
			backupDir := t.TempDir()
			result, err := RestoreRegistrySet(RestoreAction{
				Type: "registry-set", Key: `HKCU\Software\Endstate\Example`, ValueName: "Setting", ValueType: "REG_SZ", Data: "desired",
			}, RestoreOptions{DryRun: preview, BackupDir: backupDir})
			if err != nil || result.Status != "failed" || result.Error != test.wantMessage ||
				result.BackupCreated || result.BackupPath != "" {
				t.Fatalf("%s, preview=%v: result = %+v, err = %v", test.name, preview, result, err)
			}
			if entries, err := os.ReadDir(backupDir); err != nil || len(entries) != 0 {
				t.Fatalf("%s, preview=%v: backup directory holds %v (err %v), want nothing", test.name, preview, entries, err)
			}
		}
	}
}

// storeText makes text the stored bytes of every value.
func storeText(t *testing.T, text string) {
	t.Helper()
	original := registrySetReadRawNative
	t.Cleanup(func() { registrySetReadRawNative = original })
	registrySetReadRawNative = func(string, string) (uint32, []byte, bool, error) {
		var data []byte
		for _, unit := range utf16.Encode([]rune(text + "\x00")) {
			data = append(data, byte(unit), byte(unit>>8))
		}
		return registry.SZ, data, true, nil
	}
}

// A text with more after its first zero has bytes that the backup of a registry-set does not hold, so
// the value stays. It also stays without a failure when its text is the desired one.
func TestARegistrySetLeavesATextWithMoreThanItsText(t *testing.T) {
	original := registrySetWriteNative
	t.Cleanup(func() { registrySetWriteNative = original })
	registrySetWriteNative = func(string, string, string, string) error {
		t.Error("restore wrote over a value that its backup does not hold")
		return nil
	}
	readText := registrySetReadNative
	t.Cleanup(func() { registrySetReadNative = readText })
	registrySetReadNative = func(string, string) (bool, string, string, bool, error) { return true, "REG_SZ", "a", true, nil }
	storeText(t, "a\x00b")
	for data, want := range map[string]string{"desired": "failed", "a": "skipped_up_to_date"} {
		for _, preview := range []bool{true, false} {
			result, err := RestoreRegistrySet(RestoreAction{
				Type: "registry-set", Key: scratchKey, ValueName: "Setting", ValueType: "REG_SZ", Data: data,
			}, RestoreOptions{DryRun: preview, BackupDir: t.TempDir()})
			if err != nil || result.Status != want || result.BackupCreated || (want == "failed") != (result.Error == registrySetUnsupportedPriorMessage) {
				t.Errorf("%s, preview %v: %+v, %v", data, preview, result, err)
			}
		}
	}
}

// registrySetEntryOver gives the journal entry of a registry-set that wrote over prior.
func registrySetEntryOver(t *testing.T, name string, prior registrySetBackup) JournalEntry {
	t.Helper()
	prior.Key, prior.ValueName = scratchKey, name
	backup, err := writeRegistrySetBackup(prior, RestoreOptions{BackupDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return JournalEntry{
		TargetPath: scratchKey + `\` + name, TargetExistedBefore: prior.Existed, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "registry-set",
	}
}

// TestARevertKeepsTheValueThatItReplacesWhateverItsType catches a revert that overwrites a value
// of a type that registry-set does not write, and keeps only that there was one.
func TestARevertKeepsTheValueThatItReplacesWhateverItsType(t *testing.T) {
	cleanupScratchKey(t)
	t.Cleanup(func() { cleanupScratchKey(t) })
	for name, test := range map[string]struct {
		write     func(registry.Key, string) error
		valueType uint32
		data      []byte
	}{
		"Binary":       {func(k registry.Key, n string) error { return k.SetBinaryValue(n, []byte{1, 0, 2}) }, registry.BINARY, []byte{1, 0, 2}},
		"Empty binary": {func(k registry.Key, n string) error { return k.SetBinaryValue(n, nil) }, registry.BINARY, nil},
		"List":         {func(k registry.Key, n string) error { return k.SetStringsValue(n, []string{"a"}) }, registry.MULTI_SZ, []byte{'a', 0, 0, 0, 0, 0}},
		"Large number": {func(k registry.Key, n string) error { return k.SetQWordValue(n, 7) }, registry.QWORD, []byte{7, 0, 0, 0, 0, 0, 0, 0}},
		"Text":         {func(k registry.Key, n string) error { return k.SetStringValue(n, "b") }, registry.SZ, []byte{'b', 0, 0, 0}},
	} {
		for _, prior := range []registrySetBackup{{Existed: true, PriorType: "REG_SZ", PriorData: "prior"}, {}} {
			entry := registrySetEntryOver(t, name, prior)
			key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Endstate\Test`, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			err = test.write(key, name)
			_ = key.Close()
			if err != nil {
				t.Fatal(err)
			}

			replaced := testRevertBackup(t, nil)
			if _, err := RunRevertDurableWithValidation(&Journal{Entries: []JournalEntry{entry}}, "", t.TempDir(), nil, replaced); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if _, data, found := regQueryValue(t, scratchKey, name); found != prior.Existed || data != prior.PriorData {
				t.Errorf("%s after the revert = %q, found %v", name, data, found)
			}
			copies, _ := filepath.Glob(filepath.Join(replaced.Dir(), "*", "current-value.json"))
			if len(copies) != 1 {
				t.Fatalf("%s: copies = %q", name, copies)
			}
			var kept registryValueCopy
			data, err := os.ReadFile(copies[0])
			if err != nil || json.Unmarshal(data, &kept) != nil {
				t.Fatalf("%s: copy = %q, %v", name, data, err)
			}
			if kept.ValueType != test.valueType || !slices.Equal(kept.Data, test.data) {
				t.Errorf("%s: the copy holds type %d and data %v", name, kept.ValueType, kept.Data)
			}
		}
	}
}

// A value that cannot be copied stays, and the error names it.
func TestARevertLeavesAValueThatItCannotKeep(t *testing.T) {
	read, readRaw, write := registrySetReadNative, registrySetReadRawNative, registrySetWriteNative
	t.Cleanup(func() {
		registrySetReadNative, registrySetReadRawNative, registrySetWriteNative = read, readRaw, write
	})
	registrySetReadNative = func(string, string) (bool, string, string, bool, error) { return true, "", "", true, nil }
	registrySetReadRawNative = func(string, string) (uint32, []byte, bool, error) {
		return 0, nil, false, errors.New("Access is denied.")
	}
	registrySetWriteNative = func(string, string, string, string) error {
		t.Error("the revert wrote over a value that it did not keep")
		return nil
	}
	entry := registrySetEntryOver(t, "Setting", registrySetBackup{Existed: true, PriorType: "REG_SZ", PriorData: "prior"})
	_, err := RunRevertDurable(&Journal{Entries: []JournalEntry{entry}}, "", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), entry.TargetPath) {
		t.Errorf("revert error = %v, want one that names %s", err, entry.TargetPath)
	}
}

// An engine before 2.32 wrote over a value of a type that it could not save. No revert can bring
// that value back, so it says so and goes on to the older runs. The same holds for a copy that
// something removed.
func TestARevertNamesAnEarlierValueThatWasNotSaved(t *testing.T) {
	missing := registrySetEntryOver(t, "Setting", registrySetBackup{Existed: true, PriorType: "REG_SZ", PriorData: "prior"})
	if err := os.Remove(missing.BackupPath); err != nil {
		t.Fatal(err)
	}
	for reason, entry := range map[string]JournalEntry{
		"did not save it":  registrySetEntryOver(t, "Setting", registrySetBackup{Existed: true}),
		missing.BackupPath: missing,
	} {
		journal := &Journal{Entries: []JournalEntry{entry}}
		planned, err := PlanRevertWithValidation(journal, "", nil)
		if err != nil || len(planned) != 1 || planned[0].Action != "kept" || !strings.Contains(planned[0].Reason, reason) {
			t.Errorf("a preview says %+v, %v, want %q", planned, err, reason)
		}
		results, err := RunRevertDurable(journal, "", t.TempDir())
		if err != nil || len(results) != 1 || results[0].Action != "kept" || !strings.Contains(results[0].Reason, reason) || results[0].BackupUsed != "" {
			t.Errorf("a revert says %+v, %v, want %q", results, err, reason)
		}
	}
}
