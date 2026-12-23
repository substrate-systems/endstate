// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package configrestore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// TestARevertCanReadTheRegistryCopyOfAConfigSet has the copies that a journal can point to when a
// recovery leaves a registry value of a config set. A revert that reads such a copy as "did not
// exist" deletes the value.
func TestARevertCanReadTheRegistryCopyOfAConfigSet(t *testing.T) {
	text, err := desiredRegistrySnapshot(&RegistryValue{ValueType: "REG_SZ", Data: "Größe 日本"})
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := desiredRegistrySnapshot(&RegistryValue{ValueType: "REG_EXPAND_SZ", Data: `%APPDATA%\Example`})
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		exists     bool
		valueType  uint32
		data       []byte
		wantType   string
		wantData   string
		wantAction string
	}{
		"number":           {true, RegistryTypeDWORD, []byte{7, 1, 0, 0}, "REG_DWORD", "263", "reverted"},
		"text":             {true, RegistryTypeSZ, text.Data, "REG_SZ", "Größe 日本", "reverted"},
		"expanded text":    {true, RegistryTypeExpandSZ, expanded.Data, "REG_EXPAND_SZ", `%APPDATA%\Example`, "reverted"},
		"absent":           {false, 0, nil, "", "", "deleted"},
		"binary":           {true, 3, []byte{1, 2}, "", "", ""},
		"short number":     {true, RegistryTypeDWORD, []byte{7}, "", "", ""},
		"unfinished text":  {true, RegistryTypeSZ, []byte{'a', 0}, "", "", ""},
		"text with a zero": {true, RegistryTypeSZ, []byte{'a', 0, 0, 0, 'b', 0, 0, 0}, "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "copy.json")
			snapshot := registrySnapshot{
				Key: `HKCU\Software\Example`, ValueName: "Setting", Exists: test.exists, ValueType: test.valueType, Data: test.data,
			}
			if err := persistRegistrySnapshot(path, snapshot); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var backup struct {
				Existed              bool
				PriorType, PriorData string
			}
			if err := json.Unmarshal(data, &backup); err != nil {
				t.Fatal(err)
			}
			if backup.Existed != test.exists || backup.PriorType != test.wantType || backup.PriorData != test.wantData {
				t.Errorf("the copy reads as %+v", backup)
			}
			if loaded, err := loadRegistrySnapshot(path); err != nil || !registrySnapshotsEqual(loaded, snapshot) {
				t.Errorf("the config set reads %+v, %v", loaded, err)
			}
			if usable := registryCopyServesRevert(path); usable != (test.wantAction != "") {
				t.Fatalf("a revert can use the copy: %v", usable)
			}
			if test.wantAction == "" {
				return
			}
			planned, err := restore.PlanRevertWithValidation(&restore.Journal{Entries: []restore.JournalEntry{{
				TargetPath: `HKCU\Software\Example\Setting`, TargetExistedBefore: test.exists, BackupCreated: true, BackupPath: path,
				Action: "restored", RestoreType: "registry-set",
			}}}, "", nil)
			if err != nil || len(planned) != 1 || planned[0].Action != test.wantAction {
				t.Errorf("a revert would do %+v, %v", planned, err)
			}
		})
	}
	// An older engine wrote only its own form.
	older := filepath.Join(t.TempDir(), "older.json")
	if err := os.WriteFile(older, []byte(`{"key":"k","valueName":"v","exists":true,"valueType":4,"data":"BwAAAA=="}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if registryCopyServesRevert(older) {
		t.Error("the copy of an older engine says that the value did not exist, and a revert would delete the value")
	}
}
