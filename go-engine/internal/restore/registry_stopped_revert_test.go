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
)

// stoppedRegistryRevert is a key that a restore wrote, and what a revert needs to undo that.
type stoppedRegistryRevert struct {
	fake             *fakeRegistry
	target, key      string
	journal          *Journal
	workRoot, backup string
	replaced         *RevertBackup
}

// newStoppedRegistryRevert has the key with "before" in the copy and "after" in the registry.
func newStoppedRegistryRevert(t *testing.T, target, key string) *stoppedRegistryRevert {
	t.Helper()
	fake := newFakeRegistry(t)
	backup := filepath.Join(t.TempDir(), "prior.reg")
	if err := os.WriteFile(backup, registryTestFile(registryTestExport(key, "before")), 0o600); err != nil {
		t.Fatal(err)
	}
	fake.exports[fakeKey(`HKCU\`+key)] = registryTestExport(key, "after")
	return &stoppedRegistryRevert{
		fake: fake, target: target, key: key, workRoot: t.TempDir(), backup: backup, replaced: testRevertBackup(t, nil),
		journal: &Journal{Entries: []JournalEntry{{
			TargetPath: target, TargetExistedBefore: true, BackupCreated: true, BackupPath: backup,
			Action: "restored", RestoreType: "registry-import",
		}}},
	}
}

func (s *stoppedRegistryRevert) revert() ([]RevertResult, error) {
	return RunRevertDurableWithValidation(s.journal, "", s.workRoot, nil, s.replaced)
}

func (s *stoppedRegistryRevert) moveCopyAway(t *testing.T) {
	t.Helper()
	if err := os.Rename(s.backup, s.backup+".away"); err != nil {
		t.Fatal(err)
	}
}

// requireKey checks that the key alone is there, with value.
func (s *stoppedRegistryRevert) requireKey(t *testing.T, value string) {
	t.Helper()
	got, ok := s.fake.exports[fakeKey(`HKCU\`+s.key)]
	want := registryTestExport(s.key, value)
	if !ok || len(s.fake.exports) != 1 || digestDurableRegistryExport(registryTestFile(got)) != digestDurableRegistryExport(registryTestFile(want)) {
		t.Errorf("the registry has %q, want only %s with %q", s.fake.exports, s.key, value)
	}
}

func (s *stoppedRegistryRevert) requireKept(t *testing.T, results []RevertResult, err error, named string) {
	t.Helper()
	if err != nil || len(results) != 1 || results[0].Action != "kept" || !strings.Contains(results[0].Reason, named) {
		t.Fatalf("revert = %+v, %v, want kept with %q", results, err, named)
	}
}

// A revert can stop between any two calls to Windows. The next one ends with the earlier key, or, when
// the copy went away, with one whole key and a result that says which.
func TestAnImportRevertThatStoppedAnywhereIsFinished(t *testing.T) {
	for _, key := range []string{`Software\Vendor\App`, "Environment"} {
		for _, copied := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, the copy stays: %v", key, copied), func(t *testing.T) {
				for calls := 0; ; calls++ {
					s := newStoppedRegistryRevert(t, `HKCU\`+key, key)
					seen := 0
					s.fake.refuse = func(string, string) error {
						if seen++; seen > calls {
							return errors.New("stopped")
						}
						return nil
					}
					_, err := s.revert()
					s.fake.refuse = nil
					if err == nil {
						if calls < 10 {
							t.Fatalf("the revert made only %d calls", calls)
						}
						return
					}
					if !copied {
						s.moveCopyAway(t)
					}
					results, err := s.revert()
					if err != nil || len(results) != 1 {
						t.Fatalf("after %d calls: revert = %+v, %v", calls, results, err)
					}
					switch results[0].Action {
					case "reverted":
						s.requireKey(t, "before")
					case "kept":
						if copied {
							t.Errorf("after %d calls: %+v", calls, results)
						}
						s.requireKey(t, "after")
					default:
						t.Errorf("after %d calls: %+v", calls, results)
					}
				}
			})
		}
	}
}

// Windows can refuse a step for as long as something else has the key. The revert then names the key
// and the copy and changes nothing. Without the copy, the next one keeps the key and goes on.
func TestAnImportRevertThatWindowsRefuses(t *testing.T) {
	for _, step := range []string{"export", "import", "rename"} {
		t.Run(step, func(t *testing.T) {
			s := newStoppedRegistryRevert(t, `HKCU\Environment`, "Environment")
			s.fake.refuse = func(got, _ string) error {
				if got == step {
					return errors.New("access is denied")
				}
				return nil
			}
			for range 2 {
				_, err := s.revert()
				var unusable *UnusableCopyError
				if !errors.As(err, &unusable) || unusable.Target != s.target || unusable.Copy != s.backup || !strings.Contains(err.Error(), "access is denied") {
					t.Fatalf("revert error = %v", err)
				}
				if got := s.fake.exports[fakeKey(s.target)]; !strings.Contains(got, `"after"`) {
					t.Errorf("the refused revert left %q", s.fake.exports)
				}
			}
			s.moveCopyAway(t)
			results, err := s.revert()
			s.requireKept(t, results, err, s.backup)
			s.requireKey(t, "after")
		})
	}
}

// When Windows lets a key go aside and not come back, the message has the name under which it is.
func TestAHeldKeyThatCannotGoBackIsNamed(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	renames := 0
	s.fake.refuse = func(step, _ string) error {
		if step == "rename" {
			if renames++; renames > 2 { // each rename asks for two names
				return errors.New("access is denied")
			}
		}
		return nil
	}
	for range 2 {
		if _, err := s.revert(); err == nil || !strings.Contains(err.Error(), "-held") || !strings.Contains(err.Error(), registryTestTarget) {
			t.Fatalf("revert error = %v", err)
		}
	}
	s.fake.refuse = nil
	if results, err := s.revert(); err != nil || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	s.requireKey(t, "before")
}

// recordOf2370 writes the record that an engine of 2.37.0 made for the entry, by its own rule for the
// names, and gives these names.
func (s *stoppedRegistryRevert) recordOf2370(t *testing.T) (stage, held string) {
	t.Helper()
	entry := s.journal.Entries[0]
	digest, err := durableLegacyJournalEntryDigest(entry)
	if err != nil {
		t.Fatal(err)
	}
	_, path, _ := strings.Cut(strings.ReplaceAll(entry.TargetPath, "/", `\`), `\`)
	at := strings.LastIndex(path, `\`) + 1
	scratch := `HKCU\` + path[:at] + "." + path[at:] + ".endstate-revert-" + digest[:16]
	stage, held = scratch+"-stage", scratch+"-held"
	data, err := json.Marshal(durableLegacyRevertPrepared{
		Version: durableLegacyRevertVersion, EntryDigest: digest, Target: entry.TargetPath, DesiredSource: s.backup, StagePath: stage, HeldPath: held,
		Before:  digestDurableRegistryExport(registryTestFile(registryTestExport(s.key, "after"))),
		Desired: digestDurableRegistryExport(registryTestFile(registryTestExport(s.key, "before"))),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.workRoot, "entry-000000.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return stage, held
}

// An engine of 2.37.0 made a stage beside a key directly under the hive, and could not go on.
func TestAnImportRevertThat2370LeftDirectlyUnderTheHive(t *testing.T) {
	s := newStoppedRegistryRevert(t, `HKCU\Environment`, "Environment")
	stage, _ := s.recordOf2370(t)
	s.fake.exports[fakeKey(stage)] = registryTestExport(strings.TrimPrefix(stage, `HKCU\`), "before")
	if results, err := s.revert(); err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	s.requireKey(t, "before")
}

// A journal can have a target that no restore writes now: an engine up to 2.37.0 wrote some of them, and
// a journal can come from anywhere. Its key stays as it is, the result names the copy, and nothing of a
// stopped revert stays beside it.
func TestAJournalOf2370WithATargetThatIsRefusedNow(t *testing.T) {
	for target, key := range registryTargets() {
		tooLong := strings.HasSuffix(target, strings.Repeat("n", 216))
		if _, path, _ := registryfile.SplitKey(target); key != "" && !tooLong || path == "" {
			continue
		}
		records := []string{"no record", "a stage", "a held key"}
		if !isHKCUKey(target) || strings.HasSuffix(target, `\`) { // 2.37.0 made no record for it
			records = records[:1]
		} else if tooLong || strings.Contains(target, `\\`) { // Windows has no key with such a name
			records = []string{"no record", "a record alone"}
		}
		for _, record := range records {
			t.Run(target+", "+record, func(t *testing.T) {
				_, path, _ := strings.Cut(strings.ReplaceAll(target, "/", `\`), `\`)
				s := newStoppedRegistryRevert(t, target, strings.TrimSuffix(path, `\`))
				if record != "no record" {
					stage, held := s.recordOf2370(t)
					switch record {
					case "a stage":
						s.fake.exports[fakeKey(stage)] = registryTestExport(strings.TrimPrefix(stage, `HKCU\`), "before")
					case "a held key":
						s.fake.exports[fakeKey(held)] = registryTestExport(strings.TrimPrefix(held, `HKCU\`), "after")
						delete(s.fake.exports, fakeKey(`HKCU\`+s.key))
					}
				}
				if planned, err := PlanRevertWithValidation(s.journal, "", nil); true {
					s.requireKept(t, planned, err, s.backup)
				}
				results, err := s.revert()
				s.requireKept(t, results, err, s.backup)
				s.requireKey(t, "after")
				if strings.Contains(results[0].Reason, "you can delete") {
					t.Errorf("the result names a key that is not there: %+v", results)
				}
			})
		}
	}
}

// reg.exe wrote the root of an export as 2.37.0 gave it, with a backslash at the end of the target.
func TestACopyOf2370WithABackslashAtTheEndOfTheKey(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget+`\`, `Software\Vendor\App`)
	text := registryTestHeader + `[HKEY_CURRENT_USER\Software\Vendor\App\]` + "\r\n\"Mode\"=\"before\"\r\n\r\n"
	if err := os.WriteFile(s.backup, registryTestFile(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if results, err := s.revert(); err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	if got := s.fake.exports[fakeKey(registryTestTarget)]; !strings.Contains(got, `"before"`) || len(s.fake.exports) != 1 {
		t.Errorf("the registry has %q", s.fake.exports)
	}
}
