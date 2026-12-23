// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// registryTargets has each way to write the target of a registry-import entry, with the key that it
// names. An empty key is for a target that no restore writes.
func registryTargets() map[string]string {
	long, longest := strings.Repeat("n", 214), strings.Repeat("n", 215)
	deep := `Software\` + strings.Repeat("p", 100) + `\` // 128 characters with the name of the hive
	return map[string]string{
		`HKCU\Software\Vendor\App`:              `Software\Vendor\App`,
		`hkcu\software\VENDOR\app`:              `software\VENDOR\app`,
		`HKEY_CURRENT_USER\Software\Vendor\App`: `Software\Vendor\App`,
		`hkey_current_user\Software\Vendor\App`: `Software\Vendor\App`,
		`HKCU\Software\Vendor\App\`:             `Software\Vendor\App`,
		`HKCU\Software\Vendor\App\\`:            `Software\Vendor\App`,
		`HKCU\Software/Vendor/App`:              `Software\Vendor\App`,
		`HKCU\Software\Vendor/App/`:             `Software\Vendor\App`,
		`HKCU\Software\Classes\.example`:        `Software\Classes\.example`,
		`HKCU\Software\Vendor\Two words`:        `Software\Vendor\Two words`,
		`HKCU\Environment`:                      `Environment`,
		`HKEY_CURRENT_USER\Environment\`:        `Environment`,
		`HKCU\` + long:                          long,
		`HKCU\Software\` + long:                 `Software\` + long,
		`HKCU\Software\` + longest:              `Software\` + longest,
		`HKCU\Software\` + longest + long[:39]:  `Software\` + longest + long[:39],
		`HKCU\` + deep + long[:127]:             deep + long[:127],
		`HKCU\` + deep + long[:128]:             deep + long[:128],
		`HKCU\` + deep + long[:167]:             deep + long[:167],
		`HKCU\` + deep + long[:168]:             "",
		`HKCU\Software`:                         "",
		`HKEY_CURRENT_USER\software\`:           "",
		`HKCU:\Software\Vendor\App`:             "",
		`HKCU:/Software/Vendor/App`:             "",
		`HKCU/Software/Vendor/App`:              "",
		`HKCU/Software\Vendor\App`:              "",
		`hkcu:\Software/Vendor/App`:             "",
		`HKEY_CURRENT_USER/Software/Vendor/App`: "",
		`HKEY_CURRENT_USER:\Software\Vendor`:    "",
		`HKCU\Software\Classes`:                 "",
		`HKCU\software/CLASSES\`:                "",
		`HKCU\Software\\App`:                    "",
		`HKCU\\Software\App`:                    "",
		`HKCU\Software\App `:                    "",
		`HKCU\Software\ App`:                    "",
		`HKCU\Software \App`:                    "",
		`HKCU\`:                                 "",
		`HKCU`:                                  "",
		`HKLM\Software\App`:                     "",
		`HKCU\Software\` + longest + long[:40]:  "",
	}
}

// noRoomBeside says whether the last name or the path of key is too long to put another key beside it.
func noRoomBeside(key string) bool {
	return len(key)-strings.LastIndex(key, `\`)-1 > 214 || len(`HKEY_CURRENT_USER\`+key) > 255
}

func registryTestExport(key, value string) string {
	return registryTestHeader + `[HKEY_CURRENT_USER\` + key + "]\r\n\"Mode\"=" + registryTestText(value) + "\r\n\r\n" +
		`[HKEY_CURRENT_USER\` + key + "\\Sub]\r\n\"Mode\"=" + registryTestText(value) + "\r\n\r\n"
}

// restoreKey restores a file with value to target.
func restoreKey(t *testing.T, target, key, value string, preview bool) *RestoreResult {
	t.Helper()
	source := filepath.Join(t.TempDir(), "settings.reg")
	if err := os.WriteFile(source, []byte(registryTestExport(key, value)), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := RestoreRegistryImport(RestoreAction{Type: "registry-import", Source: source, Target: target}, source,
		RestoreOptions{BackupDir: filepath.Join(t.TempDir(), "backups"), DryRun: preview})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// Whatever a restore writes, two reverts give back what two restores replaced, and nothing stays
// beside it. A target for which that is not so gets no write, and the preview says so.
func TestEachTargetIsPutBackOrNothingIsWritten(t *testing.T) {
	for target, key := range registryTargets() {
		for _, existed := range []bool{true, false} {
			name := target
			if existed {
				name += ", with an earlier key"
			}
			t.Run(name, func(t *testing.T) {
				fake := newFakeRegistry(t)
				written := key
				if key == "" {
					_, written, _ = registryfile.SplitKey(target) // the key that a wider reading of target names
				}
				before := registryTestExport(written, "before")
				if existed {
					fake.exports[fakeKey(`HKCU\`+written)] = before
				}
				// A name can be too long to put another key beside it, which only an earlier key needs.
				writes := 2
				switch tooLong := noRoomBeside(key); {
				case key == "" || tooLong && existed:
					writes = 0
				case tooLong:
					writes = 1
				}

				var journals []*Journal
				for index, value := range []string{"one", "two"} {
					preview := restoreKey(t, target, written, value, true)
					result := restoreKey(t, target, written, value, false)
					if want := index < writes; (preview.Status == "restored") != want || (result.Status == "restored") != want ||
						(preview.Error == "") != want || (result.Error == "") != want {
						t.Fatalf("preview %d = %+v, restore = %+v, want a write: %v", index, preview, result, want)
					}
					if result.Status == "restored" {
						journals = append(journals, &Journal{Entries: []JournalEntry{NewJournalEntry(*result)}})
					}
				}
				if len(fake.imported) != writes {
					t.Fatalf("the restores wrote %q", fake.imported)
				}
				for index := len(journals) - 1; index >= 0; index-- {
					want := "reverted"
					if index == 0 && !existed {
						want = "deleted"
					}
					planned, err := PlanRevertWithValidation(journals[index], "", nil)
					if err != nil || len(planned) != 1 || planned[0].Action != want {
						t.Errorf("preview of revert %d = %+v, %v, want %s", index, planned, err, want)
					}
					reverted, err := RunRevertDurable(journals[index], "", t.TempDir())
					if err != nil || len(reverted) != 1 || reverted[0].Action != want {
						t.Fatalf("revert %d = %+v, %v, want %s", index, reverted, err, want)
					}
				}
				left := fake.exports[fakeKey(`HKCU\`+written)]
				if existed != (len(fake.exports) == 1) || existed && digestDurableRegistryExport(registryTestFile(left)) != digestDurableRegistryExport(registryTestFile(before)) {
					t.Errorf("the registry has %q, want %q", fake.exports, before)
				}
			})
		}
	}
}

// The copy of a key that changed since is not what a revert has to put back, so the restore does not
// write. The preview says so too.
func TestAKeyThatChangesWhileItIsCopiedIsNotWritten(t *testing.T) {
	for _, preview := range []bool{false, true} {
		fake := newFakeRegistry(t)
		key := `Software\Vendor\App`
		fake.exports[fakeKey(registryTestTarget)] = registryTestExport(key, "before")
		exports := 0
		fake.refuse = func(step, _ string) error {
			if step == "export" {
				if exports++; exports == 1 {
					fake.exports[fakeKey(registryTestTarget)] = registryTestExport(key, "changed")
				}
			}
			return nil
		}
		result := restoreKey(t, registryTestTarget, key, "after", preview)
		if result.Status != "failed" || !strings.Contains(result.Error, "differs") || len(fake.imported) != 0 || result.BackupCreated {
			t.Errorf("result = %+v, imported %q", result, fake.imported)
		}
	}
}
