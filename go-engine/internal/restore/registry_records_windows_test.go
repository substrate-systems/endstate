// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package restore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

type entryRecorderFunc func(JournalEntry) error

func (entryRecorderFunc) ID() string { return "run" }

func (f entryRecorderFunc) Begin(entry JournalEntry) (int, func(), error) {
	return 1, func() {}, f(entry)
}

// TestTheRegistryWaitsForItsRecord catches a registry write before the record of the earlier
// value, or without one: a restore that stops there could not be undone.
func TestTheRegistryWaitsForItsRecord(t *testing.T) {
	read, write := registrySetReadNative, registrySetWriteNative
	query, export, apply := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	t.Cleanup(func() {
		registrySetReadNative, registrySetWriteNative = read, write
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = query, export, apply
	})
	const key = `HKCU\Software\Vendor\Example`
	source := filepath.Join(t.TempDir(), "settings.reg")
	if err := os.WriteFile(source, []byte("Windows Registry Editor Version 5.00\r\n\r\n["+key+"]\r\n\"Setting\"=\"desired\"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var steps []string
	registrySetReadNative = func(string, string) (bool, string, string, bool, error) {
		return true, "REG_SZ", "before", true, nil
	}
	registrySetWriteNative = func(string, string, string, string) error {
		steps = append(steps, "write")
		return nil
	}
	registryImportQueryNative = func(registryfile.Place) (bool, error) { return true, nil }
	registryImportExportNative = func(_ registryfile.Place, path string) error {
		return os.WriteFile(path, registryTestFile(registryTestHeader+"[HKEY_CURRENT_USER\\Software\\Vendor\\Example]\r\n\"Setting\"=\"before\"\r\n\r\n"), 0o600)
	}
	registryImportApplyNative = func(string) error {
		steps = append(steps, "write")
		return nil
	}

	// No entry asks for a backup.
	for name, restore := range map[string]func(RestoreOptions) (*RestoreResult, error){
		"registry-set": func(opts RestoreOptions) (*RestoreResult, error) {
			return RestoreRegistrySet(RestoreAction{
				Type: "registry-set", Key: key, ValueName: "Setting", ValueType: "REG_SZ", Data: "desired",
			}, opts)
		},
		"registry-import": func(opts RestoreOptions) (*RestoreResult, error) {
			return RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: source, Target: key}, source, opts)
		},
	} {
		for _, recordError := range []error{nil, errors.New("disk full")} {
			steps = nil
			result, err := restore(RestoreOptions{BackupDir: t.TempDir(), Recorder: entryRecorderFunc(func(entry JournalEntry) error {
				steps = append(steps, "record")
				if copied, err := os.ReadFile(entry.BackupPath); err != nil || len(copied) == 0 {
					t.Errorf("%s: the record names the copy %q, which holds %q (err %v)", name, entry.BackupPath, copied, err)
				}
				return recordError
			})})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			want, wantSteps := "restored", 2
			if recordError != nil {
				want, wantSteps = "failed", 1
			}
			if result.Status != want || len(steps) != wantSteps || steps[0] != "record" {
				t.Errorf("%s, record error %v: status %q (%s), steps %q", name, recordError, result.Status, result.Error, steps)
			}
		}
	}
}
