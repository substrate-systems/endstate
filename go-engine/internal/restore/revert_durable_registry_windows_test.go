// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func setupDurableRegistryImport(t *testing.T) (string, string, string, *Journal) {
	t.Helper()
	subkey := fmt.Sprintf(`Software\EndstateTest\DurableRevert\%d`, time.Now().UnixNano())
	target := `HKCU\` + subkey
	t.Cleanup(func() { _ = exec.Command("reg", "delete", target, "/f").Run() })

	key, _, err := registry.CreateKey(registry.CURRENT_USER, subkey, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue("Existing", "prior-Ж"); err != nil {
		_ = key.Close()
		t.Fatal(err)
	}
	_ = key.Close()
	child, _, err := registry.CreateKey(registry.CURRENT_USER, subkey+`\PriorChild`, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	if err := child.SetStringValue("Kept", "prior-child"); err != nil {
		_ = child.Close()
		t.Fatal(err)
	}
	_ = child.Close()

	backup := filepath.Join(t.TempDir(), "prior.reg")
	if output, err := exec.Command("reg", "export", target, backup, "/y").CombinedOutput(); err != nil {
		t.Fatalf("export backup: %v: %s", err, output)
	}

	key, err = registry.OpenKey(registry.CURRENT_USER, subkey, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue("Existing", "restored"); err != nil {
		_ = key.Close()
		t.Fatal(err)
	}
	if err := key.SetStringValue("Introduced", "remove-me"); err != nil {
		_ = key.Close()
		t.Fatal(err)
	}
	_ = key.Close()
	introduced, _, err := registry.CreateKey(registry.CURRENT_USER, subkey+`\IntroducedChild`, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	_ = introduced.Close()

	journal := &Journal{Entries: []JournalEntry{{
		TargetPath: target, TargetExistedBefore: true, BackupCreated: true,
		BackupPath: backup, Action: "restored", RestoreType: "registry-import",
	}}}
	return subkey, target, backup, journal
}

func TestRunRevertDurableRegistryImportReplacesKeyExactly(t *testing.T) {
	subkey, _, backup, journal := setupDurableRegistryImport(t)
	results, err := RunRevertDurable(journal, "", t.TempDir())
	if err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("registry results = %+v, %v", results, err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	existing, _, err := key.GetStringValue("Existing")
	if err != nil || existing != "prior-Ж" {
		_ = key.Close()
		t.Fatalf("restored existing value = %q, %v", existing, err)
	}
	if _, _, err := key.GetStringValue("Introduced"); err != registry.ErrNotExist {
		_ = key.Close()
		t.Fatalf("introduced value survived exact revert: %v", err)
	}
	_ = key.Close()
	if child, err := registry.OpenKey(registry.CURRENT_USER, subkey+`\IntroducedChild`, registry.QUERY_VALUE); err != registry.ErrNotExist {
		if err == nil {
			_ = child.Close()
		}
		t.Fatalf("introduced child survived exact revert: %v", err)
	}
	priorChild, err := registry.OpenKey(registry.CURRENT_USER, subkey+`\PriorChild`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer priorChild.Close()
	value, _, err := priorChild.GetStringValue("Kept")
	if err != nil || value != "prior-child" {
		t.Fatalf("prior child value = %q, %v", value, err)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("verified backup disappeared: %v", err)
	}
}

func TestRunRevertDurableRegistryImportResumesHeldKeySwap(t *testing.T) {
	subkey, _, _, journal := setupDurableRegistryImport(t)
	originalCheckpoint := durableRevertCheckpoint
	fired := false
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_registry_target_held" && !fired {
			fired = true
			return errors.New("simulated registry delete/import crash")
		}
		return nil
	}
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })

	workRoot := t.TempDir()
	if _, err := RunRevertDurable(journal, "", workRoot); err == nil || !strings.Contains(err.Error(), "simulated") {
		t.Fatalf("first registry revert error = %v", err)
	}
	if key, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE); err != registry.ErrNotExist {
		if err == nil {
			_ = key.Close()
		}
		t.Fatalf("registry key after delete checkpoint = %v", err)
	}

	durableRevertCheckpoint = originalCheckpoint
	results, err := RunRevertDurable(journal, "", workRoot)
	if err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("registry swap retry = %+v, %v", results, err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	value, _, err := key.GetStringValue("Existing")
	if err != nil || value != "prior-Ж" {
		t.Fatalf("registry swap retry value = %q, %v", value, err)
	}
}

// Without the exported file nothing holds the earlier key, unless a stopped revert has imported it
// beside the target.
func TestAnImportRevertWithoutTheCopyOfTheRestore(t *testing.T) {
	t.Run("nothing done yet", func(t *testing.T) {
		subkey, _, backup, journal := setupDurableRegistryImport(t)
		if err := os.Remove(backup); err != nil {
			t.Fatal(err)
		}
		planned, err := PlanRevertWithValidation(journal, "", nil)
		if err != nil || len(planned) != 1 || planned[0].Action != "kept" || !strings.Contains(planned[0].Reason, backup) {
			t.Errorf("a preview says %+v, %v", planned, err)
		}
		results, err := RunRevertDurable(journal, "", t.TempDir())
		if err != nil || len(results) != 1 || results[0].Action != "kept" || !strings.Contains(results[0].Reason, backup) || results[0].BackupUsed != "" {
			t.Errorf("a revert says %+v, %v", results, err)
		}
		key, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer key.Close()
		if value, _, err := key.GetStringValue("Existing"); err != nil || value != "restored" {
			t.Errorf("Existing = %q, %v", value, err)
		}
	})
	t.Run("stopped after the target moved aside", func(t *testing.T) {
		subkey, _, backup, journal := setupDurableRegistryImport(t)
		original := durableRevertCheckpoint
		t.Cleanup(func() { durableRevertCheckpoint = original })
		durableRevertCheckpoint = func(phase string, _ int) error {
			if phase == "after_registry_target_held" {
				return errors.New("simulated stop")
			}
			return nil
		}
		workRoot := t.TempDir()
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
		requireEarlierRegistryKey(t, subkey)
	})
}

func TestRunRevertDurableRegistryImportFailureLeavesTargetUntouched(t *testing.T) {
	subkey, _, _, journal := setupDurableRegistryImport(t)
	originalImport := durableRegistryImportFile
	durableRegistryImportFile = func(string) error { return errors.New("simulated staging import failure") }
	t.Cleanup(func() { durableRegistryImportFile = originalImport })
	workRoot := t.TempDir()
	if _, err := RunRevertDurable(journal, "", workRoot); err == nil || !strings.Contains(err.Error(), "simulated") {
		t.Fatalf("staging import error = %v", err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	value, _, valueErr := key.GetStringValue("Existing")
	introduced, _, introducedErr := key.GetStringValue("Introduced")
	_ = key.Close()
	if valueErr != nil || value != "restored" || introducedErr != nil || introduced != "remove-me" {
		t.Fatalf("failed staging import changed target: existing=%q/%v introduced=%q/%v", value, valueErr, introduced, introducedErr)
	}

	durableRegistryImportFile = originalImport
	if _, err := RunRevertDurable(journal, "", workRoot); err != nil {
		t.Fatalf("retry after staging import failure = %v", err)
	}
}

// A stopped revert of an import goes on from any state of the key. Before, it refused a key that
// changed since, and with it every older run, for good.
func TestAStoppedImportRevertFinishesWhateverAnAppDidSince(t *testing.T) {
	originalCheckpoint := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	writes := func(subkey string) error {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, subkey, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		defer key.Close()
		return key.SetBinaryValue("WrittenSince", []byte{1, 0, 2})
	}
	deletes := func(subkey string) error {
		return exec.Command("reg", "delete", `HKCU\`+subkey, "/f").Run()
	}
	for _, test := range []struct {
		name, phase string
		change      func(string) error
		kept        string
	}{
		{"a value while the key is aside", "after_registry_target_held", writes, `"WrittenSince"=hex:01,00,02`},
		{"a value after the key is back", "after_target_replaced", writes, `"WrittenSince"=hex:01,00,02`},
		{"the key deleted after it is back", "after_target_replaced", deletes, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			subkey, _, _, journal := setupDurableRegistryImport(t)
			durableRevertCheckpoint = func(phase string, _ int) error {
				if phase == test.phase {
					return errors.New("simulated crash")
				}
				return nil
			}
			workRoot, replaced := t.TempDir(), testRevertBackup(t, nil)
			if _, err := RunRevertDurableWithValidation(journal, "", workRoot, nil, replaced); err == nil {
				t.Fatal("the first revert did not stop")
			}
			durableRevertCheckpoint = originalCheckpoint
			if err := test.change(subkey); err != nil {
				t.Fatal(err)
			}

			results, err := RunRevertDurableWithValidation(journal, "", workRoot, nil, replaced)
			if err != nil || len(results) != 1 || results[0].Action != "reverted" {
				t.Fatalf("second revert = %+v, %v", results, err)
			}
			requireEarlierRegistryKey(t, subkey)
			copies := registryKeyCopies(t, replaced)
			for _, content := range []string{`"Introduced"="remove-me"`, test.kept} {
				if !strings.Contains(copies, content) {
					t.Errorf("no copy holds %s; copies: %s", content, copies)
				}
			}
		})
	}
}

// An app that holds the key open goes on writing to it after the revert has moved it aside.
func TestAnImportRevertKeepsWhatAnAppWritesToTheKeyThatItMovedAside(t *testing.T) {
	subkey, _, _, journal := setupDurableRegistryImport(t)
	open, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	originalCheckpoint := durableRevertCheckpoint
	t.Cleanup(func() { durableRevertCheckpoint = originalCheckpoint })
	durableRevertCheckpoint = func(phase string, _ int) error {
		if phase == "after_registry_target_held" {
			return open.SetStringValue("WrittenSince", "late")
		}
		return nil
	}
	replaced := testRevertBackup(t, nil)
	if _, err := RunRevertDurableWithValidation(journal, "", t.TempDir(), nil, replaced); err != nil {
		t.Fatal(err)
	}
	requireEarlierRegistryKey(t, subkey)
	if copies := registryKeyCopies(t, replaced); !strings.Contains(copies, `"WrittenSince"="late"`) {
		t.Errorf("no copy holds the late value; copies: %s", copies)
	}
}

// requireEarlierRegistryKey checks that the key of setupDurableRegistryImport has its earlier values
// only, and that the revert left nothing beside it.
func requireEarlierRegistryKey(t *testing.T, subkey string) {
	t.Helper()
	key, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		t.Fatal(err)
	}
	if value, _, err := key.GetStringValue("Existing"); err != nil || value != "prior-Ж" || len(names) != 1 {
		t.Errorf("the key has the values %q, Existing = %q, %v", names, value, err)
	}
	separator := strings.LastIndex(subkey, `\`)
	parent, err := registry.OpenKey(registry.CURRENT_USER, subkey[:separator], registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	siblings, err := parent.ReadSubKeyNames(-1)
	if err != nil {
		t.Fatal(err)
	}
	for _, sibling := range siblings {
		if strings.HasPrefix(sibling, "."+subkey[separator+1:]+".") {
			t.Errorf("the revert left the key %s", sibling)
		}
	}
}

// registryKeyCopies gives the text of every exported key in a revert backup.
func registryKeyCopies(t *testing.T, backup *RevertBackup) string {
	t.Helper()
	var text strings.Builder
	for _, content := range revertBackupContents(t, backup) {
		decoded, err := decodeRegistryImport([]byte(content))
		if err != nil {
			t.Fatal(err)
		}
		text.WriteString(decoded)
	}
	return text.String()
}
