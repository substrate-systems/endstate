// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"errors"
	"maps"
	"strings"
	"testing"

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
