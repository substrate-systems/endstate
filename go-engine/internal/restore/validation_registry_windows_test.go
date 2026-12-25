// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

func TestValidationRegistrySetMapsOnlyAtNativeBoundaryAndKeepsBackupSemantic(t *testing.T) {
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regset")
	semanticKey := `HKCU\Software\Vendor\Example`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	originalRead, originalWrite := registrySetReadNative, registrySetWriteNative
	var readKey, writeKey string
	registrySetReadNative = func(key, name string) (bool, string, string, bool, error) {
		readKey = key
		return true, "REG_SZ", "prior", true, nil
	}
	storeText(t, "prior")
	registrySetWriteNative = func(key, name, valueType, data string) error {
		writeKey = key
		if name != "Setting" || valueType != "REG_SZ" || data != "desired" {
			t.Fatalf("native registry write = %q %q %q", name, valueType, data)
		}
		return nil
	}
	t.Cleanup(func() {
		registrySetReadNative, registrySetWriteNative = originalRead, originalWrite
	})
	backupDir := filepath.Join(context.Root(), "state", "backups", "legacy-regset-run")
	results, err := RunRestore([]RestoreAction{{
		Type: "registry-set", Key: semanticKey, ValueName: "Setting", ValueType: "REG_SZ", Data: "desired",
	}}, RestoreOptions{BackupDir: backupDir, RunID: "legacy-regset-run", ValidationContext: context}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Status != "restored" {
		t.Fatalf("results = %+v", results)
	}
	if !strings.EqualFold(readKey, mappedKey) || !strings.EqualFold(writeKey, mappedKey) {
		t.Fatalf("native keys = read %q write %q, want %q", readKey, writeKey, mappedKey)
	}
	if results[0].Target != semanticKey+`\Setting` || !strings.HasPrefix(results[0].BackupPath, "$ENDSTATE_ROOT/") {
		t.Fatalf("semantic result = %+v", results[0])
	}
	assertNoLegacyValidationIdentity(t, context, results[0].Target, results[0].BackupPath, results[0].Error)
	backupData, err := os.ReadFile(expandPath(results[0].BackupPath))
	if err != nil {
		t.Fatal(err)
	}
	var backup registrySetBackup
	if err := json.Unmarshal(backupData, &backup); err != nil {
		t.Fatal(err)
	}
	if backup.Key != semanticKey || backup.ValueName != "Setting" || backup.PriorData != "prior" {
		t.Fatalf("semantic backup = %+v", backup)
	}
	assertNoLegacyValidationIdentity(t, context, string(backupData))
}

func TestValidationRegistryRejectsUnsafeIdentityBeforeNativeCallbacks(t *testing.T) {
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regreject")
	originalRead, originalWrite := registrySetReadNative, registrySetWriteNative
	originalQuery, originalExport, originalImport := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	panicNative := func() { panic("native registry callback reached") }
	registrySetReadNative = func(string, string) (bool, string, string, bool, error) {
		panicNative()
		return false, "", "", false, nil
	}
	registrySetWriteNative = func(string, string, string, string) error { panicNative(); return nil }
	registryImportQueryNative = func(registryfile.Place) (bool, error) { panicNative(); return false, nil }
	registryImportExportNative = func(registryfile.Place, string) error { panicNative(); return nil }
	registryImportApplyNative = func(string) error { panicNative(); return nil }
	t.Cleanup(func() {
		registrySetReadNative, registrySetWriteNative = originalRead, originalWrite
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = originalQuery, originalExport, originalImport
	})

	setResults, err := RunRestore([]RestoreAction{{
		Type: "registry-set", Key: `HKLM\Software\Vendor`, ValueName: "Setting", ValueType: "REG_SZ", Data: "x",
	}}, RestoreOptions{ValidationContext: context}, nil)
	if err != nil || len(setResults) != 1 || setResults[0].Status != "failed" {
		t.Fatalf("unsafe registry-set = %+v, %v", setResults, err)
	}

	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regreject")
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	data := "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\Expected]\r\n\"Good\"=\"1\"\r\n\r\n[HKEY_CURRENT_USER\\Software\\Injected]\r\n\"Bad\"=\"1\"\r\n"
	if err := os.WriteFile(source, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	importResults, err := RunRestore([]RestoreAction{{
		Type: "registry-import", Source: "payload/settings.reg", Target: `HKCU\Software\Vendor\Expected`,
	}}, RestoreOptions{ManifestDir: manifestRoot, ValidationContext: context}, nil)
	if err != nil || len(importResults) != 1 || importResults[0].Status != "failed" {
		t.Fatalf("unsafe registry-import = %+v, %v", importResults, err)
	}
	assertNoLegacyValidationIdentity(t, context, setResults[0].Error, importResults[0].Error)
}

func TestValidationRegistrySetRejectsOutsideBackupBeforeNativeCallbacks(t *testing.T) {
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regset-outside-backup")
	originalRead, originalWrite := registrySetReadNative, registrySetWriteNative
	readCalled := false
	registrySetReadNative = func(string, string) (bool, string, string, bool, error) {
		readCalled = true
		return false, "", "", false, nil
	}
	registrySetWriteNative = func(string, string, string, string) error {
		panic("registry write callback reached")
	}
	t.Cleanup(func() { registrySetReadNative, registrySetWriteNative = originalRead, originalWrite })
	outsideBackup := filepath.Join(t.TempDir(), "outside-backups")
	result, err := RestoreRegistrySet(RestoreAction{
		Type: "registry-set", Key: `HKCU\Software\Vendor\Example`, ValueName: "Setting", ValueType: "REG_SZ", Data: "desired",
	}, RestoreOptions{BackupDir: outsideBackup, ValidationContext: context})
	if err != nil || result.Status != "failed" {
		t.Fatalf("outside registry backup result = %+v, %v", result, err)
	}
	if !readCalled {
		t.Fatal("registry-set did not classify whether a backup was needed")
	}
	if _, err := os.Stat(outsideBackup); !os.IsNotExist(err) {
		t.Fatalf("outside registry backup directory was mutated: %v", err)
	}
	assertNoLegacyValidationIdentity(t, context, result.Error)
}

func TestValidationRegistrySetDryRunDoesNotAuthorizeUnusedDefaultBackup(t *testing.T) {
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regset-dry-run")
	originalRead, originalWrite := registrySetReadNative, registrySetWriteNative
	registrySetReadNative = func(string, string) (bool, string, string, bool, error) {
		return false, "", "", false, nil
	}
	registrySetWriteNative = func(string, string, string, string) error {
		panic("registry write callback reached")
	}
	t.Cleanup(func() { registrySetReadNative, registrySetWriteNative = originalRead, originalWrite })
	result, err := RestoreRegistrySet(RestoreAction{
		Type: "registry-set", Key: `HKCU\Software\Vendor\Example`, ValueName: "Setting", ValueType: "REG_SZ", Data: "desired",
	}, RestoreOptions{DryRun: true, BackupDir: filepath.Join(t.TempDir(), "unused-outside-backup"), ValidationContext: context})
	if err != nil || result.Status != "restored" || result.BackupCreated {
		t.Fatalf("registry-set dry-run result = %+v, %v", result, err)
	}
}

func TestValidationDurableRegistrySetRevertMapsOnlyAtNativeBoundary(t *testing.T) {
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-durable-regset")
	semanticKey := `HKCU\Software\Vendor\DurableSet`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(context.Root(), "state", "backups", "legacy-durable-regset")
	physicalBackup, err := writeRegistrySetBackup(registrySetBackup{
		Key: semanticKey, ValueName: "Setting", Existed: true, PriorType: "REG_SZ", PriorData: "prior",
	}, RestoreOptions{BackupDir: backupDir})
	if err != nil {
		t.Fatal(err)
	}
	semanticBackup, err := context.DisplayPath(physicalBackup)
	if err != nil {
		t.Fatal(err)
	}

	originalRead, originalWrite, originalDelete := registrySetReadNative, registrySetWriteNative, registrySetDeleteNative
	originalReadRaw := registrySetReadRawNative
	current := "restored"
	registrySetReadNative = func(key, name string) (bool, string, string, bool, error) {
		if !strings.EqualFold(key, mappedKey) || name != "Setting" {
			t.Fatalf("native registry read = %q %q", key, name)
		}
		return true, "REG_SZ", current, true, nil
	}
	registrySetReadRawNative = func(key, name string) (uint32, []byte, bool, error) {
		if !strings.EqualFold(key, mappedKey) || name != "Setting" {
			t.Fatalf("native raw registry read = %q %q", key, name)
		}
		return 1, []byte(current), true, nil
	}
	registrySetWriteNative = func(key, name, valueType, data string) error {
		if !strings.EqualFold(key, mappedKey) || name != "Setting" || valueType != "REG_SZ" {
			t.Fatalf("native registry write = %q %q %q", key, name, valueType)
		}
		current = data
		return nil
	}
	registrySetDeleteNative = func(string, string) error { t.Fatal("unexpected registry delete"); return nil }
	t.Cleanup(func() {
		registrySetReadNative, registrySetWriteNative, registrySetDeleteNative = originalRead, originalWrite, originalDelete
		registrySetReadRawNative = originalReadRaw
	})
	workRoot := filepath.Join(context.Root(), "state", "legacy-revert", "durable-regset")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: semanticKey + `\Setting`, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: semanticBackup, Action: "restored", RestoreType: "registry-set",
	}}}
	results, err := RunRevertDurableWithValidation(journal, backupDir, workRoot, context, testRevertBackup(t, context))
	if err != nil || len(results) != 1 || results[0].Action != "reverted" || current != "prior" {
		t.Fatalf("durable registry-set revert = %+v current=%q err=%v", results, current, err)
	}
	prepared, err := os.ReadFile(filepath.Join(workRoot, "entry-000000.json"))
	if err != nil {
		t.Fatal(err)
	}
	assertNoLegacyValidationIdentity(t, context, string(prepared), results[0].Target, results[0].BackupUsed)
}

func TestDescribeValidationRegistryImportQueriesMappedTargetAndKeepsSemanticDescriptor(t *testing.T) {
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-describe")
	semanticKey := `HKCU\Software\Vendor\Describe`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	originalQuery := registryImportQueryNative
	defer func() { registryImportQueryNative = originalQuery }()
	var queried []string
	registryImportQueryNative = func(place registryfile.Place) (bool, error) {
		key := place.Key()
		queried = append(queried, key)
		return len(queried) == 1, nil
	}
	action := RestoreAction{Type: "registry-import", Source: "payload/settings.reg", Target: semanticKey}

	exists := DescribeAction(action, RestoreOptions{ValidationContext: context})
	if !exists.TargetExisted || exists.Source != action.Source || exists.Target != semanticKey {
		t.Fatalf("existing descriptor = %+v", exists)
	}
	if len(queried) != 1 || !strings.EqualFold(queried[0], mappedKey) {
		t.Fatalf("queried = %q, want mapped key %q", queried, mappedKey)
	}
	assertNoLegacyValidationIdentity(t, context, exists.Source, exists.Target)

	absent := DescribeAction(action, RestoreOptions{ValidationContext: context})
	if absent.TargetExisted {
		t.Fatalf("absent descriptor = %+v, want targetExisted false", absent)
	}
	if len(queried) != 2 || !strings.EqualFold(queried[1], mappedKey) {
		t.Fatalf("queried = %q, want mapped key %q twice", queried, mappedKey)
	}

	registryImportQueryNative = func(registryfile.Place) (bool, error) {
		t.Fatal("invalid registry target reached native query")
		return false, nil
	}
	invalid := DescribeAction(RestoreAction{Type: "registry-import", Target: `HKLM\Software\Vendor\Describe`}, RestoreOptions{ValidationContext: context})
	if invalid.TargetExisted {
		t.Fatalf("invalid descriptor = %+v, want targetExisted false", invalid)
	}
}
