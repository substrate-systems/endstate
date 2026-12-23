// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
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

// requireKeptWithItsStage checks that the key has "after", and that the key which a stopped revert made
// from the copy is still there and named.
func (s *stoppedRegistryRevert) requireKeptWithItsStage(t *testing.T, results []RevertResult, err error) {
	t.Helper()
	s.requireKept(t, results, err, s.backup)
	stage := ""
	for key, text := range s.fake.exports {
		if strings.HasSuffix(key, "-stage") && strings.Contains(text, `"before"`) {
			stage = key
		}
	}
	if stage == "" || len(s.fake.exports) != 2 || !strings.Contains(strings.ToLower(results[0].Reason), stage) {
		t.Errorf("the registry has %q, and the result is %+v", s.fake.exports, results[0])
	}
	if got := s.fake.exports[fakeKey(`HKCU\`+s.key)]; !strings.Contains(got, `"after"`) {
		t.Errorf("the kept key is %q", got)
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
					_, held := s.fake.exports[s.scratch(t, "held")]
					_, staged := s.fake.exports[s.scratch(t, "stage")]
					results, err := s.revert()
					if err != nil || len(results) != 1 {
						t.Fatalf("after %d calls: revert = %+v, %v", calls, results, err)
					}
					switch results[0].Action {
					case "reverted":
						s.requireKey(t, "before")
					case "kept":
						if copied || held {
							t.Errorf("after %d calls: %+v", calls, results)
						}
						if staged {
							s.requireKeptWithItsStage(t, results, err)
						} else {
							s.requireKey(t, "after")
						}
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
			if step == "rename" {
				s.requireKeptWithItsStage(t, results, err)
				return
			}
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

// An app can write to the key after the revert copied it, so the replaced key is copied before it goes.
func TestAReplacedKeyThatAnAppWroteToIsCopied(t *testing.T) {
	for name, write := range map[string]func(t *testing.T, s *stoppedRegistryRevert){
		"after a stop": func(t *testing.T, s *stoppedRegistryRevert) {
			s.stopAt(t, "after_registry_target_held")
			held := s.scratch(t, "held")
			s.fake.exports[held] = registryTestExport(strings.TrimPrefix(held, `hkcu\`), "written")
		},
		"while the revert runs": func(_ *testing.T, s *stoppedRegistryRevert) {
			s.fake.refuse = func(step, key string) error {
				if step == "rename" && key == fakeKey(s.target) {
					s.fake.exports[key], s.fake.refuse = registryTestExport(s.key, "written"), nil
				}
				return nil
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
			write(t, s)
			if results, err := s.revert(); err != nil || results[0].Action != "reverted" {
				t.Fatalf("revert = %+v, %v", results, err)
			}
			s.requireKey(t, "before")
			copies := 0
			if err := filepath.WalkDir(s.replaced.dir, func(path string, file os.DirEntry, err error) error {
				if err != nil || file.IsDir() {
					return err
				}
				data, err := os.ReadFile(path)
				if bytes.Contains(data, registryTestFile(`"written"`)[2:]) {
					copies++
				}
				return err
			}); err != nil || copies != 1 {
				t.Errorf("%d copies hold what the app wrote, %v", copies, err)
			}
		})
	}
}

// Beside a key that has its earlier state again, a stopped revert can leave a key that Windows does not
// delete. The result names it, and the undo goes on, also with the older run.
func TestAKeyBesideThePutBackKeyThatWindowsDoesNotDelete(t *testing.T) {
	refused := func(step, _ string) error {
		if step == "delete" {
			return errors.New("access is denied")
		}
		return nil
	}
	for name, test := range map[string]struct {
		left    string
		prepare func(t *testing.T, s *stoppedRegistryRevert)
	}{
		"the replaced key": {"held", func(*testing.T, *stoppedRegistryRevert) {}},
		"the replaced key, after a stop": {"held", func(t *testing.T, s *stoppedRegistryRevert) {
			s.stopAt(t, "after_registry_target_held")
		}},
		"the replaced key, after a stop, without the copy": {"held", func(t *testing.T, s *stoppedRegistryRevert) {
			s.stopAt(t, "after_registry_target_held")
			s.moveCopyAway(t)
		}},
		"the stage": {"stage", func(t *testing.T, s *stoppedRegistryRevert) {
			s.stopAt(t, "after_registry_target_held")
			held := s.scratch(t, "held")
			s.fake.exports[fakeKey(`HKCU\`+s.key)] = registryTestExport(s.key, "before")
			delete(s.fake.exports, held)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
			test.prepare(t, s)
			left := s.scratch(t, test.left)
			s.fake.refuse = refused
			results, err := s.revert()
			if err != nil || len(results) != 1 || results[0].Action != "reverted" ||
				len(results[0].MovedAside) != 1 || fakeKey(results[0].MovedAside[0]) != left {
				t.Fatalf("revert = %+v, %v, want it to name %s", results, err, left)
			}
			if _, ok := s.fake.exports[left]; !ok || len(s.fake.exports) != 2 {
				t.Errorf("the registry has %q", s.fake.exports)
			}
			delete(s.fake.exports, left)
			s.requireKey(t, "before")
			s.fake.exports[left] = "[" + left + "]"

			older := filepath.Join(t.TempDir(), "prior.reg")
			if err := os.WriteFile(older, registryTestFile(registryTestExport(s.key, "older")), 0o600); err != nil {
				t.Fatal(err)
			}
			s.journal.Entries[0].BackupPath, s.workRoot, s.fake.refuse = older, t.TempDir(), nil
			if results, err := s.revert(); err != nil || results[0].Action != "reverted" || len(results[0].MovedAside) != 0 {
				t.Fatalf("revert of the older run = %+v, %v", results, err)
			}
			if _, ok := s.fake.exports[left]; !ok {
				t.Errorf("the older run changed %s", left)
			}
			delete(s.fake.exports, left)
			s.requireKey(t, "older")
		})
	}
}

// While the key that a stopped revert moved aside is in the way, a key that changed since cannot be
// exchanged. The message names what is in the way, and the undo ends when it is gone.
func TestAHeldKeyInTheWayOfTheExchangeIsNamed(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	s.stopAt(t, "after_registry_target_held")
	s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, "changed")
	held := s.scratch(t, "held")
	s.fake.refuse = func(step, _ string) error {
		if step == "delete" {
			return errors.New("access is denied")
		}
		return nil
	}
	for range 2 {
		if _, err := s.revert(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "cannot delete registry key "+held) {
			t.Fatalf("revert error = %v", err)
		}
	}
	delete(s.fake.exports, held)
	s.fake.refuse = nil
	if results, err := s.revert(); err != nil || results[0].Action != "reverted" || len(results[0].MovedAside) != 0 {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	s.requireKey(t, "before")
}

// Without a copy, the key that a stopped revert made from it can be the last one with the earlier
// content. Each later revert keeps it and names it. Any other content there goes away.
func TestAStageThatHoldsTheEarlierKeyIsKept(t *testing.T) {
	for name, lose := range map[string]func(*testing.T, *stoppedRegistryRevert){
		"no copy": func(t *testing.T, s *stoppedRegistryRevert) { s.moveCopyAway(t) },
		"a damaged copy": func(t *testing.T, s *stoppedRegistryRevert) {
			if err := os.WriteFile(s.backup, []byte("damaged"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, whole := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, a whole stage: %v", name, whole), func(t *testing.T) {
				s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
				s.stopAt(t, "after_registry_target_held")
				stage, held := s.scratch(t, "stage"), s.scratch(t, "held")
				s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, "after")
				delete(s.fake.exports, held)
				if !whole {
					s.fake.exports[stage] = registryTestExport(strings.TrimPrefix(stage, `hkcu\`), "part")
				}
				lose(t, s)
				for range 2 {
					results, err := s.revert()
					if whole {
						s.requireKeptWithItsStage(t, results, err)
						continue
					}
					s.requireKept(t, results, err, s.backup)
					s.requireKey(t, "after")
				}
			})
		}
	}
}

// A key that a restore of 2.37.0 created below a target that is refused now stays. There is no earlier
// content to speak of, so the result says that the key can be deleted.
func TestACreatedKeyThatNoRevertDeletesCanBeDeleted(t *testing.T) {
	s := newStoppedRegistryRevert(t, `HKCU\Software\App `, `Software\App `)
	s.journal.Entries[0] = JournalEntry{TargetPath: s.target, Action: "restored", RestoreType: "registry-import"}
	planned, planErr := PlanRevertWithValidation(s.journal, "", nil)
	results, err := s.revert()
	for _, got := range [][]RevertResult{planned, results} {
		s.requireKept(t, got, errors.Join(planErr, err), "delete")
		if strings.Contains(got[0].Reason, "content before") || !strings.Contains(got[0].Reason, "created") {
			t.Errorf("reason = %q", got[0].Reason)
		}
	}
	s.requireKey(t, "after")
}

// stopAt has the next revert stop at a checkpoint.
func (s *stoppedRegistryRevert) stopAt(t *testing.T, stop string) {
	t.Helper()
	checkpoint := durableRevertCheckpoint
	durableRevertCheckpoint = func(step string, _ int) error {
		if step == stop {
			return errors.New("simulated stop")
		}
		return nil
	}
	defer func() { durableRevertCheckpoint = checkpoint }()
	if results, err := s.revert(); err == nil {
		t.Fatalf("the revert did not stop: %+v", results)
	}
}

// scratch gives the name that the fake has for what the revert puts beside the key.
func (s *stoppedRegistryRevert) scratch(t *testing.T, kind string) string {
	t.Helper()
	digest, err := durableLegacyJournalEntryDigest(s.journal.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	stage, held, err := registryfile.RecordedPlace(`HKCU\` + s.key).Scratch(RevertScratchSuffixes(s.workRoot, 0, digest)[0])
	if err != nil {
		t.Fatal(err)
	}
	return fakeKey(map[string]registryfile.Place{"stage": stage, "held": held}[kind].Key())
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
