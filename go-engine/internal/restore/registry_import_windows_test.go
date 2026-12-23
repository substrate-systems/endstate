// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A restore keeps a copy that revert accepts, or it does not write.
func TestRegistryImportFailsWithoutAUsableCopy(t *testing.T) {
	const head = "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Vendor]\r\n"
	query, export, apply := registryImportQueryNative, registryImportExportNative, registryImportApplyNative
	t.Cleanup(func() {
		registryImportQueryNative, registryImportExportNative, registryImportApplyNative = query, export, apply
	})
	registryImportQueryNative = func(string) (bool, error) { return true, nil }
	for value, usable := range map[string]bool{"one\rtwo": true, "one\r[HKEY_CURRENT_USER\\\\Software]": false} {
		imported := false
		registryImportExportNative = func(_, path string) error {
			return os.WriteFile(path, []byte(head+"\"Note\"=\""+value+"\"\r\n\r\n"), 0o600)
		}
		registryImportApplyNative = func(string) error { imported = true; return nil }
		source := filepath.Join(t.TempDir(), "demo.reg")
		if err := os.WriteFile(source, []byte(head+"\"Note\"=\"new\"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Target: `HKCU\Software\Vendor`}, source, RestoreOptions{BackupDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if imported != usable || (result.Status == "restored") != usable {
			t.Errorf("%q: result = %+v, imported = %t, want %t", value, result, imported, usable)
		}
		if !usable && !strings.Contains(result.Error, "revert could not put the copy back") {
			t.Errorf("%q: error = %q", value, result.Error)
		}
	}
}
