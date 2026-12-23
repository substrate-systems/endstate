// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

// reg.exe leaves out some names and says that it succeeded. A restore, its preview and a revert then
// change nothing. A revert that stopped after it moved the key aside deletes nothing.
func TestNothingChangesWhenACopyLacksSomething(t *testing.T) {
	long := `\` + strings.Repeat("c", 255) + "]\r\n"
	const own = "[HKEY_CURRENT_USER\\Software\\Vendor\\App\\Own"
	for name, lost := range map[string]struct{ from, text string }{ // the copy ends before the line with from
		"a key":                       {long, own + long + "\"Mode\"=\"since\"\r\n\r\n"},
		"a key without a value":       {long, own + long + "\r\n"},
		"a key in a key":              {long, own + "\\Deep]\r\n\r\n" + own + "\\Deep" + long + "\r\n"},
		"a value":                     {`"Since"`, "\"Since\"=\"since\"\r\n"},
		"a value of a name elsewhere": {`"Mode"="since"`, "\"Mode\"=\"since\"\r\n"},
		"the default value":           {"@=", "@=\"since\"\r\n"},
	} {
		present := registryTestExport(`Software\Vendor\App`, "after") + own + "]\r\n" + lost.text
		leaveOut := func(text string) string {
			if at := strings.Index(text, lost.from); at >= 0 {
				return text[:strings.LastIndex(text[:at], "\r\n")+2]
			}
			return text
		}
		source := registryTestHeader + registryTestKey + "\"Mode\"=\"new\"\r\n"

		for _, dryRun := range []bool{false, true} {
			fake := newFakeRegistry(t)
			fake.exports[fakeKey(registryTestTarget)], fake.leaveOut = present, leaveOut
			result := importTestSource(t, source, RestoreOptions{BackupDir: t.TempDir(), DryRun: dryRun})
			if result.Status != "failed" || !strings.Contains(result.Error, "lacks the") || result.BackupCreated {
				t.Errorf("%s, dry run %v: result = %+v", name, dryRun, result)
			}
			if len(fake.imported) != 0 || !maps.Equal(fake.exports, map[string]string{fakeKey(registryTestTarget): present}) {
				t.Errorf("%s, dry run %v: imported %q, the registry has %q", name, dryRun, fake.imported, fake.exports)
			}
		}

		for _, stops := range []bool{false, true} {
			s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
			s.fake.exports[fakeKey(registryTestTarget)] = present
			if stops {
				s.stopAt(t, "after_registry_target_held")
			}
			before := maps.Clone(s.fake.exports)
			s.fake.leaveOut = leaveOut
			results, err := s.revert()
			if stops {
				// The earlier key is back, and the one that was moved aside is whole and named.
				held := s.scratch(t, "held")
				if err != nil || len(results) != 1 || results[0].Action != "reverted" || len(results[0].MovedAside) != 1 ||
					fakeKey(results[0].MovedAside[0]) != held || s.fake.exports[held] != before[held] {
					t.Errorf("%s, after a stop: revert = %+v, %v, the registry has %q", name, results, err, s.fake.exports)
				}
				continue
			}
			if err == nil || !maps.Equal(s.fake.exports, before) {
				t.Errorf("%s: revert = %+v, %v, the registry has %q, want %q", name, results, err, s.fake.exports, before)
			}
			// Nothing is in the way once the copy is whole.
			s.fake.leaveOut = nil
			if results, err := s.revert(); err != nil || len(results) != 1 || results[0].Action != "reverted" {
				t.Errorf("%s: the next revert = %+v, %v", name, results, err)
			}
			s.requireKey(t, "before")
		}
	}
}

// A copy that cannot be compared with the key counts as one that lacks something.
func TestNothingIsWrittenWhenWindowsDoesNotListAKey(t *testing.T) {
	fake := newFakeRegistry(t)
	fake.exports[fakeKey(registryTestTarget)] = registryTestExport(`Software\Vendor\App`, "before")
	registryImportExportNative = func(place registryfile.Place, path string) error {
		return exportWholeRegistryKey(place, path, fake.exportFile, func(registryfile.Place) (map[string][]registryfile.Value, error) {
			return map[string][]registryfile.Value{"": nil}, errors.New("access denied")
		})
	}
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"new\"\r\n", RestoreOptions{BackupDir: t.TempDir()})
	if result.Status != "failed" || !strings.Contains(result.Error, "access denied") || len(fake.imported) != 0 {
		t.Errorf("result = %+v, imported %q", result, fake.imported)
	}
}

// A key that a revert could not copy stays beside the target. The revert that stops right after that has
// no result, so the next one names the key.
func TestAKeyThatStaysIsNamedAfterALaterStop(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	s.stopAt(t, "after_registry_target_held")
	held := s.scratch(t, "held")
	s.fake.leaveOut = func(text string) string {
		return strings.ReplaceAll(text, "\"Mode\"=\"after\"\r\n", "")
	}
	s.stopAt(t, "after_entry_completed")
	for range 2 {
		results, err := s.revert()
		if err != nil || len(results) != 1 || !results[0].Unchanged || len(results[0].MovedAside) != 1 || fakeKey(results[0].MovedAside[0]) != held {
			t.Fatalf("revert = %+v, %v, want it to name %s", results, err, held)
		}
	}
}

// reg.exe can write other data than Windows holds. The copy of a restore has the bytes that Windows holds.
func TestTheCopyOfARestoreHasTheBytesOfTheRegistry(t *testing.T) {
	fake := newFakeRegistry(t)
	present := registryTestHeader + registryTestKey + "\"Mode\"=hex(1):61,00,00,00,62,00,00,00\r\n\r\n"
	fake.exports[fakeKey(registryTestTarget)] = present
	fake.leaveOut = func(text string) string {
		return strings.ReplaceAll(text, "hex(1):61,00,00,00,62,00,00,00", `"a"`)
	}
	if !restoreAndRevertKeyIn(t, fake, present) {
		t.Error("the restore did not write")
	}
}

// A copy that cannot be corrected is no copy, so nothing is written.
func TestNothingIsWrittenWhenTheCopyCannotBeCorrected(t *testing.T) {
	const goesOn = "hex(1):61,00,00,00,62,00,00,00"
	fake := newFakeRegistry(t)
	fake.exports[fakeKey(registryTestTarget)] = registryTestHeader + registryTestKey + "\"Mode\"=" + goesOn + "\r\n\r\n"
	fake.leaveOut = func(text string) string { return strings.ReplaceAll(text, goesOn, `"a"`) }
	export := registryImportExportNative
	registryImportExportNative = func(place registryfile.Place, path string) error {
		return exportWholeRegistryKey(place, path, func(place registryfile.Place, path string) error {
			if err := fake.exportFile(place, path); err != nil {
				return err
			}
			return os.Chmod(path, 0o400)
		}, fake.values)
	}
	t.Cleanup(func() { registryImportExportNative = export })
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"new\"\r\n", RestoreOptions{BackupDir: t.TempDir()})
	if result.Status != "failed" || result.BackupCreated || len(fake.imported) != 0 {
		t.Errorf("result = %+v, imported %q", result, fake.imported)
	}
}

// Endstate up to 2.37.0 kept a copy that reg.exe had cut. The revert puts that copy back, names the text
// and keeps all of it in its own copy.
func TestARevertNamesATextThatAnOlderCopyHasOnlyInPart(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	before := s.fake.exports[fakeKey(registryTestTarget)]
	s.fake.exports[fakeKey(registryTestTarget)] = strings.Replace(before, `"after"`, "hex(1):"+wideHex("before\x00more\x00"), 1)
	results, err := s.revert()
	if err != nil || len(results) != 1 || results[0].Action != "reverted" || len(results[0].CutTexts) != 1 || !strings.HasSuffix(results[0].CutTexts[0], `\App\Mode`) {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	s.requireKey(t, "before")
}

// An engine up to 2.37.0 wrote the key as the target spelled it.
func TestACutTextIsNamedWhenTheCopySpellsTheKeyInAnotherWay(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	copied, err := os.ReadFile(s.backup)
	if err != nil {
		t.Fatal(err)
	}
	other := bytes.ReplaceAll(copied, registryTestFile(`\Software\Vendor\App]`)[2:], registryTestFile(`\SOFTWARE\vendor\APP]`)[2:])
	if bytes.Equal(other, copied) {
		t.Fatal("the copy does not name the key")
	}
	if err := os.WriteFile(s.backup, other, 0o600); err != nil {
		t.Fatal(err)
	}
	before := s.fake.exports[fakeKey(registryTestTarget)]
	s.fake.exports[fakeKey(registryTestTarget)] = strings.Replace(before, `"after"`, "hex(1):"+wideHex("before\x00more\x00"), 1)
	if results, err := s.revert(); err != nil || len(results) != 1 || len(results[0].CutTexts) != 1 {
		t.Fatalf("revert = %+v, %v", results, err)
	}
}

func wideHex(text string) string {
	var parts []string
	for _, unit := range utf16.Encode([]rune(text)) {
		parts = append(parts, fmt.Sprintf("%02x,%02x", unit&0xff, unit>>8))
	}
	return strings.Join(parts, ",")
}

// An app can write between the export and the list. The second copy then has what it wrote.
func TestAValueThatAnAppAddsDuringTheCopyIsNoFailure(t *testing.T) {
	fake := newFakeRegistry(t)
	const first = registryTestHeader + registryTestKey + "\"Mode\"=\"before\"\r\n"
	fake.exports[fakeKey(registryTestTarget)] = first + "\r\n"
	registryImportExportNative = func(place registryfile.Place, path string) error {
		return exportWholeRegistryKey(place, path, func(place registryfile.Place, path string) error {
			err := fake.exportFile(place, path)
			if fake.exports[fakeKey(registryTestTarget)] == first+"\r\n" {
				fake.exports[fakeKey(registryTestTarget)] = first + "\"Added\"=\"since\"\r\n\r\n"
			}
			return err
		}, fake.values)
	}
	result := importTestSource(t, registryTestHeader+registryTestKey+"\"Mode\"=\"new\"\r\n", RestoreOptions{BackupDir: t.TempDir()})
	if result.Status != "restored" {
		t.Fatalf("result = %+v", result)
	}
	if data, err := os.ReadFile(result.BackupPath); err != nil || !bytes.Contains(data, registryTestFile(`"Added"="since"`)[2:]) {
		t.Errorf("the copy has %q, %v", data, err)
	}
}
