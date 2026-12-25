// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func TestValidationRegistryImportRewritesNestedInputAndBackupAtNativeBoundary(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport")
	semanticKey := `HKCU\Software\Vendor\Example`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport")
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	sourceText := "Windows Registry Editor Version 5.00\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\Vendor\\Example]\r\n\"Root\"=\"desired\"\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\Vendor\\Example\\Child]\r\n\"Nested\"=dword:00000002\r\n"
	if err := os.WriteFile(source, []byte(sourceText), 0o600); err != nil {
		t.Fatal(err)
	}

	originalQuery, originalExport, originalImport := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	var queryKey string
	var imported []byte
	registryImportQueryNative = func(place registryfile.Place) (bool, error) {
		key := place.Key()
		queryKey = key
		return true, nil
	}
	registryImportExportNative = func(place registryfile.Place, path string) error {
		key := place.Key()
		if !strings.EqualFold(key, mappedKey) {
			return fmt.Errorf("unexpected export key")
		}
		physicalRoot := "HKEY_CURRENT_USER" + mappedKey[len("HKCU"):]
		physical := "Windows Registry Editor Version 5.00\r\n\r\n[" + physicalRoot + "]\r\n\"Root\"=\"prior\"\r\n\r\n[" + physicalRoot + "\\Child]\r\n\"Nested\"=dword:00000001\r\n"
		return os.WriteFile(path, []byte(physical), 0o600)
	}
	registryImportApplyNative = func(path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		imported = append([]byte(nil), data...)
		return nil
	}
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = originalQuery, originalExport, originalImport
	})
	backupDir := filepath.Join(context.Root(), "state", "backups", "legacy-regimport-run")
	results, err := RunRestore([]RestoreAction{{
		Type: "registry-import", Source: "payload/settings.reg", Target: semanticKey, Backup: true,
	}}, RestoreOptions{
		ManifestDir: manifestRoot, BackupDir: backupDir, RunID: "legacy-regimport-run", ValidationContext: context,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Status != "restored" {
		t.Fatalf("results = %+v", results)
	}
	if !strings.EqualFold(queryKey, mappedKey) {
		t.Fatalf("query key = %q, want %q", queryKey, mappedKey)
	}
	if _, err := registryfile.RewriteSubtree(imported, mappedKey, semanticKey); err != nil {
		t.Fatalf("native import was not a mapped nested subtree: %v", err)
	}
	if results[0].Source != "payload/settings.reg" || results[0].Target != semanticKey {
		t.Fatalf("semantic result = %+v", results[0])
	}
	assertNoLegacyValidationIdentity(t, context, results[0].Source, results[0].Target, results[0].BackupPath, results[0].Error)
	backupData, err := os.ReadFile(expandPath(results[0].BackupPath))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registryfile.RewriteSubtree(backupData, semanticKey, semanticKey); err != nil {
		t.Fatalf("published backup was not semantic: %v", err)
	}
	assertNoLegacyValidationIdentity(t, context, string(backupData))
}

// In a validation run the key lies deeper than its target says. Without room for the keys of a revert
// there, the restore and its preview refuse it.
func TestValidationRegistryImportNeedsRoomBesideTheMappedKey(t *testing.T) {
	fake := newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-room")
	deep := `HKCU\Software\` + strings.Repeat("p", 100) + `\`
	semanticKey := deep + strings.Repeat("n", 230-len(`HKEY_CURRENT_USER`+deep[len("HKCU"):]))
	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport-room")
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, validationRegistryDocument(semanticKey, "after"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, preview := range []bool{true, false} {
		results, err := RunRestore([]RestoreAction{{Type: "registry-import", Source: "payload/settings.reg", Target: semanticKey, Backup: true}},
			RestoreOptions{ManifestDir: manifestRoot, BackupDir: filepath.Join(context.Root(), "state", "backups", "room"), RunID: "room", ValidationContext: context, DryRun: preview}, nil)
		if err != nil || len(results) != 1 || results[0].Status != "failed" || len(fake.imported) != 0 {
			t.Errorf("preview %v: %+v, %v, imported %q", preview, results, err, fake.imported)
		}
	}
}

func TestValidationRegistryImportSkipsExactMappedStateWithoutBackupOrImport(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-converged")
	semanticKey := `HKCU\Software\Vendor\Converged`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport-converged")
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	desired := validationRegistryDocument(semanticKey, "desired")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, desired, 0o600); err != nil {
		t.Fatal(err)
	}
	mappedCurrent, err := registryfile.RewriteSubtree(desired, semanticKey, mappedKey)
	if err != nil {
		t.Fatal(err)
	}
	originalQuery, originalExport, originalImport := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	queried, exported, imported := "", "", false
	registryImportQueryNative = func(place registryfile.Place) (bool, error) {
		key := place.Key()
		queried = key
		return true, nil
	}
	registryImportExportNative = func(place registryfile.Place, path string) error {
		key := place.Key()
		exported = key
		return os.WriteFile(path, mappedCurrent, 0o600)
	}
	registryImportApplyNative = func(string) error {
		imported = true
		return nil
	}
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = originalQuery, originalExport, originalImport
	})
	backupDir := filepath.Join(context.Root(), "state", "backups", "legacy-regimport-converged")
	results, err := RunRestore([]RestoreAction{{
		Type: "registry-import", Source: "payload/settings.reg", Target: semanticKey, Backup: true,
	}}, RestoreOptions{ManifestDir: manifestRoot, BackupDir: backupDir, ValidationContext: context}, nil)
	if err != nil || len(results) != 1 {
		t.Fatalf("restore = %+v, %v", results, err)
	}
	result := results[0]
	if result.Status != "skipped_up_to_date" || !result.TargetExistedBefore || result.BackupCreated || result.BackupPath != "" || imported {
		t.Fatalf("converged result = %+v imported=%v", result, imported)
	}
	if !strings.EqualFold(queried, mappedKey) || !strings.EqualFold(exported, mappedKey) {
		t.Fatalf("native keys query=%q export=%q want=%q", queried, exported, mappedKey)
	}
	assertNoLegacyValidationIdentity(t, context, result.Source, result.Target, result.BackupPath, result.Error)
}

func TestValidationRegistryImportRestoresByteOrderingMismatch(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-ordering")
	semanticKey := `HKCU\Software\Vendor\Ordering`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport-ordering")
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	desired := []byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\Ordering]\r\n\"Alpha\"=\"1\"\r\n\"Beta\"=\"2\"\r\n")
	current := []byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Vendor\\Ordering]\r\n\"Beta\"=\"2\"\r\n\"Alpha\"=\"1\"\r\n")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, desired, 0o600); err != nil {
		t.Fatal(err)
	}
	mappedCurrent, err := registryfile.RewriteSubtree(current, semanticKey, mappedKey)
	if err != nil {
		t.Fatal(err)
	}
	originalQuery, originalExport, originalImport := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	imported := false
	registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
	registryImportExportNative = func(_ registryfile.Place, path string) error { return os.WriteFile(path, mappedCurrent, 0o600) }
	registryImportApplyNative = func(string) error { imported = true; return nil }
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = originalQuery, originalExport, originalImport
	})
	result, err := RestoreRegistryImport(RestoreAction{
		Type: "registry-import", Source: "payload/settings.reg", Target: semanticKey,
	}, source, RestoreOptions{ManifestDir: manifestRoot, ValidationContext: context})
	if err != nil || result.Status != "restored" || !result.TargetExistedBefore || !imported {
		t.Fatalf("ordering mismatch result = %+v imported=%v err=%v", result, imported, err)
	}
	assertNoLegacyValidationIdentity(t, context, result.Source, result.Target, result.Error)
}

// TestValidationRegistryImportDryRunWritesNoBackup catches a validation-mode
// preview that writes the prior-state backup before it checks for dry-run.
func TestValidationRegistryImportDryRunWritesNoBackup(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-preview")
	semanticKey := `HKCU\Software\Vendor\Preview`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport-preview")
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, validationRegistryDocument(semanticKey, "desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	mappedCurrent, err := registryfile.RewriteSubtree(validationRegistryDocument(semanticKey, "prior"), semanticKey, mappedKey)
	if err != nil {
		t.Fatal(err)
	}
	originalQuery, originalExport, originalImport := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
	registryImportExportNative = func(_ registryfile.Place, path string) error { return os.WriteFile(path, mappedCurrent, 0o600) }
	registryImportApplyNative = func(string) error { t.Fatal("dry-run imported the registry file"); return nil }
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = originalQuery, originalExport, originalImport
	})
	backupDir := filepath.Join(context.Root(), "state", "backups", "legacy-regimport-preview")

	results, err := RunRestore([]RestoreAction{{
		Type: "registry-import", Source: "payload/settings.reg", Target: semanticKey, Backup: true,
	}}, RestoreOptions{ManifestDir: manifestRoot, BackupDir: backupDir, DryRun: true, ValidationContext: context}, nil)
	if err != nil || len(results) != 1 || results[0].Status != "restored" || results[0].BackupCreated {
		t.Fatalf("dry-run results = %+v, %v", results, err)
	}
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run created the backup root: %v", err)
	}
}

func TestValidationRegistryImportStateInspectionFailuresDoNotImport(t *testing.T) {
	newFakeRegistry(t)
	for _, test := range []struct {
		name  string
		setup func(*testing.T, string)
	}{
		{
			name: "query", setup: func(t *testing.T, _ string) {
				registryImportQueryNative = func(registryfile.Place) (bool, error) { return false, errors.New("registry access denied") }
				registryImportExportNative = func(registryfile.Place, string) error { t.Fatal("query failure exported registry"); return nil }
			},
		},
		{
			name: "export", setup: func(t *testing.T, _ string) {
				registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
				registryImportExportNative = func(registryfile.Place, string) error { return errors.New("registry export denied") }
			},
		},
		{
			name: "rewrite", setup: func(t *testing.T, _ string) {
				registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
				registryImportExportNative = func(_ registryfile.Place, path string) error {
					return os.WriteFile(path, []byte("not a registry export"), 0o600)
				}
			},
		},
		{
			name: "read", setup: func(t *testing.T, _ string) {
				registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
				registryImportExportNative = func(_ registryfile.Place, path string) error {
					return os.WriteFile(path, validationRegistryDocument(`HKCU\Software\Vendor\Failure`, "current"), 0o600)
				}
				originalRead := legacyRestoreReadFileNative
				legacyRestoreReadFileNative = func(path string) ([]byte, error) {
					if strings.Contains(filepath.Base(path), "registry-current-") {
						return nil, errors.New("registry export read denied")
					}
					return originalRead(path)
				}
				t.Cleanup(func() { legacyRestoreReadFileNative = originalRead })
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-inspect-"+test.name)
			manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport-inspect")
			source := filepath.Join(manifestRoot, "payload", "settings.reg")
			if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, validationRegistryDocument(`HKCU\Software\Vendor\Failure`, "desired"), 0o600); err != nil {
				t.Fatal(err)
			}
			originalQuery, originalExport, originalImport := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
			imported := false
			registryImportApplyNative = func(string) error { imported = true; return nil }
			t.Cleanup(func() {
				registryImportQueryNative, registryImportExportNative, registryImportApplyNative = originalQuery, originalExport, originalImport
			})
			test.setup(t, source)
			result, err := RestoreRegistryImport(RestoreAction{
				Type: "registry-import", Source: "payload/settings.reg", Target: `HKCU\Software\Vendor\Failure`, Backup: true,
			}, source, RestoreOptions{ManifestDir: manifestRoot, BackupDir: filepath.Join(context.Root(), "state", "backups"), ValidationContext: context})
			if err != nil || result.Status != "failed" || imported || result.BackupCreated {
				t.Fatalf("%s inspection result = %+v imported=%v err=%v", test.name, result, imported, err)
			}
			assertNoLegacyValidationIdentity(t, context, result.Source, result.Target, result.BackupPath, result.Error)
		})
	}
}

func TestValidationRegistryImportAllowsOutsideBackupWhenUnused(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-regimport-unused-backup")
	outsideBackup := filepath.Join(t.TempDir(), "unused-outside-backups")
	manifestRoot := filepath.Join(context.Root(), "manifests", "legacy-regimport-unused-backup")
	if err := os.MkdirAll(filepath.Join(manifestRoot, "payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	originalQuery, originalImport := registryImportQueryNative, registryImportApplyNative
	registryImportQueryNative = func(registryfile.Place) (bool, error) { return false, nil }
	registryImportApplyNative = func(string) error { panic("dry-run import callback reached") }
	t.Cleanup(func() { registryImportQueryNative, registryImportApplyNative = originalQuery, originalImport })

	optional, err := RunRestore([]RestoreAction{{
		Type: "registry-import", Source: "payload/missing.reg", Target: `HKCU\Software\Vendor\Optional`, Backup: true, Optional: true,
	}}, RestoreOptions{ManifestDir: manifestRoot, BackupDir: outsideBackup, ValidationContext: context}, nil)
	if err != nil || len(optional) != 1 || optional[0].Status != "skipped_missing_source" {
		t.Fatalf("optional registry import = %+v, %v", optional, err)
	}
	source := filepath.Join(manifestRoot, "payload", "settings.reg")
	if err := os.WriteFile(source, validationRegistryDocument(`HKCU\Software\Vendor\Absent`, "desired"), 0o600); err != nil {
		t.Fatal(err)
	}
	absent, err := RunRestore([]RestoreAction{{
		Type: "registry-import", Source: "payload/settings.reg", Target: `HKCU\Software\Vendor\Absent`, Backup: true,
	}}, RestoreOptions{ManifestDir: manifestRoot, BackupDir: outsideBackup, DryRun: true, ValidationContext: context}, nil)
	if err != nil || len(absent) != 1 || absent[0].Status != "restored" || absent[0].BackupCreated {
		t.Fatalf("absent registry import = %+v, %v", absent, err)
	}
	if _, err := os.Stat(outsideBackup); !os.IsNotExist(err) {
		t.Fatalf("unused outside registry backup was mutated: %v", err)
	}
}

func TestValidationDurableRegistryImportCrashRecoveryKeepsScratchSemantic(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-durable-regimport")
	semanticKey := `HKCU\Software\Vendor\DurableImport`
	mappedKey, err := context.MapHKCU(semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	semanticCurrent := validationRegistryDocument(semanticKey, "restored")
	semanticPrior := validationRegistryDocument(semanticKey, "prior")
	physicalCurrent, err := registryfile.RewriteSubtree(semanticCurrent, semanticKey, mappedKey)
	if err != nil {
		t.Fatal(err)
	}
	registryState := map[string][]byte{strings.ToLower(mappedKey): physicalCurrent}

	originalExists, originalExport := registryImportQueryNative, registryImportExportNative
	originalDelete, originalRename, originalImport := durableRegistryDeleteNative, durableRegistryRenameNative, registryImportApplyNative
	registryImportQueryNative = func(place registryfile.Place) (bool, error) {
		key := place.Key()
		_, ok := registryState[strings.ToLower(key)]
		return ok, nil
	}
	registryImportExportNative = func(place registryfile.Place, path string) error {
		key := place.Key()
		data, ok := registryState[strings.ToLower(key)]
		if !ok {
			return fmt.Errorf("missing registry key")
		}
		return os.WriteFile(path, data, 0o600)
	}
	durableRegistryDeleteNative = func(place registryfile.Place) error {
		key := place.Key()
		delete(registryState, strings.ToLower(key))
		return nil
	}
	durableRegistryRenameNative = func(from, to registryfile.Place) error {
		source, destination := from.Key(), to.Key()
		data, ok := registryState[strings.ToLower(source)]
		if !ok {
			return fmt.Errorf("missing rename source")
		}
		rewritten, err := registryfile.RewriteSubtree(data, source, destination)
		if err != nil {
			return err
		}
		registryState[strings.ToLower(destination)] = rewritten
		delete(registryState, strings.ToLower(source))
		return nil
	}
	registryImportApplyNative = func(path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		root, err := validationRegistryDocumentRoot(data)
		if err != nil {
			return err
		}
		registryState[strings.ToLower(root)] = registryTestFile(registryExportOfImport(string(data)))
		return nil
	}
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative = originalExists, originalExport
		durableRegistryDeleteNative, durableRegistryRenameNative, registryImportApplyNative = originalDelete, originalRename, originalImport
	})

	backupDir := filepath.Join(context.Root(), "state", "backups", "legacy-durable-regimport")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	physicalBackup := filepath.Join(backupDir, "prior.reg")
	if err := os.WriteFile(physicalBackup, semanticPrior, 0o600); err != nil {
		t.Fatal(err)
	}
	semanticBackup, err := context.DisplayPath(physicalBackup)
	if err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: semanticKey, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: semanticBackup, Action: "restored", RestoreType: "registry-import",
	}}}
	workRoot := filepath.Join(context.Root(), "state", "legacy-revert", "durable-regimport")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	originalCheckpoint := durableRevertCheckpoint
	fired := false
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_registry_target_held" && !fired {
			fired = true
			return errors.New("simulated validation registry crash")
		}
		return nil
	}
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	if _, err := RunRevertDurableWithValidation(journal, backupDir, workRoot, context, testRevertBackup(t, context)); err == nil {
		t.Fatal("durable registry crash checkpoint did not fire")
	}
	prepared, err := os.ReadFile(filepath.Join(workRoot, "entry-000000.json"))
	if err != nil {
		t.Fatal(err)
	}
	assertNoLegacyValidationIdentity(t, context, string(prepared))
	var preparedRecord durableLegacyRevertPrepared
	if err := json.Unmarshal(prepared, &preparedRecord); err != nil {
		t.Fatal(err)
	}
	if preparedRecord.Target != semanticKey || !strings.Contains(preparedRecord.StagePath, ".endstate-revert-") ||
		!strings.HasPrefix(preparedRecord.StagePath, `HKCU\Software\Vendor\`) {
		t.Fatalf("prepared registry identities are not semantic: %s", prepared)
	}
	durableRevertCheckpoint = originalCheckpoint
	results, err := RunRevertDurableWithValidation(journal, backupDir, workRoot, context, testRevertBackup(t, context))
	if err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("durable registry recovery = %+v, %v", results, err)
	}
	final, ok := registryState[strings.ToLower(mappedKey)]
	if !ok {
		t.Fatal("mapped registry target was not restored")
	}
	semanticFinal, err := registryfile.RewriteSubtree(final, mappedKey, semanticKey)
	if err != nil {
		t.Fatal(err)
	}
	text, err := registryExportText(semanticFinal)
	if err != nil || !strings.Contains(text, `"Setting"="prior"`) {
		t.Fatalf("final registry state = %q, %v", text, err)
	}
	assertNoLegacyValidationIdentity(t, context, results[0].Target, results[0].BackupUsed)
}

func TestValidationDurableRegistryRejectsHKLMBeforeNativeCallbacks(t *testing.T) {
	newFakeRegistry(t)
	context, _ := activeLegacyRestoreValidationContext(t, "legacy-durable-regreject")
	originalExists, originalExport := registryImportQueryNative, registryImportExportNative
	originalDelete, originalRename, originalImport := durableRegistryDeleteNative, durableRegistryRenameNative, registryImportApplyNative
	panicNative := func() { panic("durable native registry callback reached") }
	registryImportQueryNative = func(registryfile.Place) (bool, error) { panicNative(); return false, nil }
	registryImportExportNative = func(registryfile.Place, string) error { panicNative(); return nil }
	durableRegistryDeleteNative = func(registryfile.Place) error { panicNative(); return nil }
	durableRegistryRenameNative = func(registryfile.Place, registryfile.Place) error { panicNative(); return nil }
	registryImportApplyNative = func(string) error { panicNative(); return nil }
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative = originalExists, originalExport
		durableRegistryDeleteNative, durableRegistryRenameNative, registryImportApplyNative = originalDelete, originalRename, originalImport
	})
	workRoot := filepath.Join(context.Root(), "state", "legacy-revert", "durable-regreject")
	if err := os.MkdirAll(workRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: `HKLM\Software\Vendor\Injected`, TargetExistedBefore: false,
		Action: "restored", RestoreType: "registry-import",
	}}}
	if results, err := RunRevertDurableWithValidation(journal, "", workRoot, context, testRevertBackup(t, context)); err != nil || len(results) != 1 || results[0].Action != "kept" {
		t.Fatalf("revert of a tampered HKLM durable journal = %+v, %v", results, err)
	}
	entries, err := os.ReadDir(workRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("tampered durable registry journal wrote records: %v", entries)
	}
}

func validationRegistryDocument(key, value string) []byte {
	return []byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER" + key[len("HKCU"):] + "]\r\n\"Setting\"=\"" + value + "\"\r\n")
}

func validationRegistryDocumentRoot(data []byte) (string, error) {
	text, err := registryExportText(data)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			return validationmode.NormalizeHKCU(line[1 : len(line)-1])
		}
	}
	return "", fmt.Errorf("registry document has no root")
}
