// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package restore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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

// where gives each registry key that has value whole, "the copy", and "a saved key" for each file of the
// backup of the reverts.
func (s *stoppedRegistryRevert) where(t *testing.T, value string) (places []string) {
	t.Helper()
	setting := `"Mode"=` + registryTestText(value)
	for key, text := range s.fake.exports {
		if strings.Count(text, setting) == 2 {
			places = append(places, key)
		}
	}
	whole := func(path string) bool {
		data, err := os.ReadFile(path)
		return err == nil && bytes.Count(data, registryTestFile(setting)[2:]) == 2
	}
	if whole(s.backup) {
		places = append(places, "the copy")
	}
	_ = filepath.WalkDir(s.replaced.dir, func(path string, _ os.DirEntry, err error) error {
		if err == nil && whole(path) {
			places = append(places, "a saved key")
		}
		return nil
	})
	return places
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
	held := s.scratch(t, "held")
	stays := func() {
		t.Helper()
		_, err := s.revert()
		var away *HeldKeyError
		var unusable *UnusableCopyError
		if !errors.As(err, &away) || away.MadeAgain || fakeKey(away.Held.Key()) != held || away.Target.Key() != registryTestTarget || errors.As(err, &unusable) {
			t.Fatalf("revert error = %v", err)
		}
	}
	stays()
	stays()
	s.moveCopyAway(t)
	stays() // the copy has no part in it

	// The person renames the key.
	s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, "after")
	delete(s.fake.exports, held)
	results, err := s.revert()
	s.requireKeptWithItsStage(t, results, err)
	if err := os.Rename(s.backup+".away", s.backup); err != nil {
		t.Fatal(err)
	}
	s.fake.refuse, s.workRoot = nil, t.TempDir()
	delete(s.fake.exports, strings.TrimSuffix(held, "held")+"stage")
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
			if got := s.where(t, "written"); !slices.Equal(got, []string{"a saved key"}) {
				t.Errorf("what the app wrote is in %v", got)
			}
		})
	}
}

// Beside a key that has its earlier state again, a stopped revert can leave a key that Windows does not
// delete or does not show. The result names it, and the undo goes on, also with the older run.
func TestAKeyBesideThePutBackKeyStaysWhenWindowsRefuses(t *testing.T) {
	stopped := func(t *testing.T, s *stoppedRegistryRevert) { s.stopAt(t, "after_registry_target_held") }
	back := func(left string) func(*testing.T, *stoppedRegistryRevert) {
		return func(t *testing.T, s *stoppedRegistryRevert) {
			stopped(t, s)
			for _, kind := range []string{"stage", "held"} {
				if kind != left {
					delete(s.fake.exports, s.scratch(t, kind))
				}
			}
			s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, "before")
		}
	}
	for name, test := range map[string]struct {
		left, step string
		prepare    func(*testing.T, *stoppedRegistryRevert)
	}{
		"the replaced key":               {"held", "delete", func(*testing.T, *stoppedRegistryRevert) {}},
		"the replaced key, after a stop": {"held", "delete", stopped},
		"the replaced key, after a stop, without the copy": {"held", "delete", func(t *testing.T, s *stoppedRegistryRevert) {
			stopped(t, s)
			s.moveCopyAway(t)
		}},
		"the stage":                          {"stage", "delete", back("stage")},
		"a replaced key that cannot be read": {"held", "export", func(*testing.T, *stoppedRegistryRevert) {}},
		"a replaced key that cannot be read, after a stop": {"held", "export", stopped},
		"a replaced key that Windows does not show":        {"held", "query", back("held")},
		"a stage that cannot be read":                      {"stage", "export", back("stage")},
		"a stage that Windows does not show":               {"stage", "query", back("stage")},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
			test.prepare(t, s)
			left := s.scratch(t, test.left)
			s.fake.refuse = func(step, key string) error {
				if step == test.step && key == left {
					return errors.New("access is denied")
				}
				return nil
			}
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

// When Windows refuses to delete a key and then does not say whether it is there, it counts as there.
func TestAKeyThatWindowsNeitherDeletesNorShowsIsNamed(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	held, refused := s.scratch(t, "held"), false
	s.fake.refuse = func(step, key string) error {
		if key == held && (step == "delete" || refused) {
			refused = true
			return errors.New("access is denied")
		}
		return nil
	}
	results, err := s.revert()
	if err != nil || results[0].Action != "reverted" || len(results[0].MovedAside) != 1 || fakeKey(results[0].MovedAside[0]) != held {
		t.Fatalf("revert = %+v, %v, want it to name %s", results, err, held)
	}
	if _, ok := s.fake.exports[held]; !ok {
		t.Errorf("the registry has %q", s.fake.exports)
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

// A person can edit the copy after a revert stopped. The copy then no longer has what the stopped revert
// made from it, so that key is saved before it goes.
func TestAStageOfACopyThatWasEditedIsSaved(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	s.stopAt(t, "after_registry_target_held")
	if err := os.WriteFile(s.backup, registryTestFile(registryTestExport(s.key, "edited")), 0o600); err != nil {
		t.Fatal(err)
	}
	if results, err := s.revert(); err != nil || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	s.requireKey(t, "edited")
	if got := s.where(t, "before"); !slices.Equal(got, []string{"a saved key"}) {
		t.Errorf("the first copy is in %v", got)
	}
}

// A text of several lines can differ from the earlier one in a line that begins with a semicolon, in an
// empty line, in a blank or in a line end. The setup wrote that text, or an app did, so a revert neither
// takes a key with it for the earlier key nor lets it go without a copy.
func TestARevertComparesEveryCharacterOfAText(t *testing.T) {
	const earlier = "[a]\r\n; note\r\n\r\n  b  \r\nc"
	begin := func(t *testing.T) *stoppedRegistryRevert {
		s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
		if err := os.WriteFile(s.backup, registryTestFile(registryTestExport(s.key, earlier)), 0o600); err != nil {
			t.Fatal(err)
		}
		return s
	}
	places := map[string]struct {
		prepare   func(t *testing.T, s *stoppedRegistryRevert, other string)
		unchanged bool
	}{
		"the target": {func(_ *testing.T, s *stoppedRegistryRevert, other string) {
			s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, other)
		}, false},
		"the target of a stopped revert": {func(t *testing.T, s *stoppedRegistryRevert, other string) {
			s.stopAt(t, "after_target_replaced")
			s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, other)
		}, false},
		"the target, while the copy is imported": {func(_ *testing.T, s *stoppedRegistryRevert, other string) {
			registryImportApplyNative = func(path string) error {
				s.put(fakeKey(s.target), other)
				return s.fake.importFile(path)
			}
		}, false},
		"the stage": {func(t *testing.T, s *stoppedRegistryRevert, other string) {
			s.stopAt(t, "after_registry_target_held")
			s.put(s.scratch(t, "stage"), other)
		}, false},
		"the stage beside a target": {func(t *testing.T, s *stoppedRegistryRevert, other string) {
			s.stopAt(t, "after_registry_target_held")
			delete(s.fake.exports, s.scratch(t, "held"))
			s.put(s.scratch(t, "stage"), other)
			s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, "after")
		}, false},
		"the held key, while it is held": {func(t *testing.T, s *stoppedRegistryRevert, other string) {
			checkpoint := durableRevertCheckpoint
			t.Cleanup(func() { durableRevertCheckpoint = checkpoint })
			s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, strings.ReplaceAll(other, "c", "d"))
			durableRevertCheckpoint = func(step string, _ int) error {
				if step == "after_registry_target_held" {
					s.put(s.scratch(t, "held"), other)
				}
				return nil
			}
		}, false},
		"the held key beside the earlier key": {func(t *testing.T, s *stoppedRegistryRevert, other string) {
			s.stopAt(t, "after_target_replaced")
			s.put(s.scratch(t, "held"), other)
		}, true},
		"the held key beside the earlier key, without the copy": {func(t *testing.T, s *stoppedRegistryRevert, other string) {
			s.stopAt(t, "after_target_replaced")
			s.put(s.scratch(t, "held"), other)
			s.moveCopyAway(t)
		}, false},
	}
	for difference, other := range map[string]string{
		"a line with a semicolon": "[a]\r\n; text\r\n\r\n  b  \r\nc",
		"an empty line":           "[a]\r\n; note\r\n  b  \r\nc",
		"an indentation":          "[a]\r\n; note\r\n\r\nb  \r\nc",
		"blanks at a line's end":  "[a]\r\n; note\r\n\r\n  b\r\nc",
		"a line end":              "[a]\r\n; note\r\n\r\n  b  \nc",
	} {
		for name, place := range places {
			t.Run(name+", "+difference, func(t *testing.T) {
				s := begin(t)
				place.prepare(t, s, other)
				results, err := s.revert()
				if err != nil || len(results) != 1 || results[0].Action != "reverted" || results[0].Unchanged != place.unchanged || len(results[0].MovedAside) != 0 {
					t.Fatalf("revert = %+v, %v", results, err)
				}
				if got := s.where(t, earlier); !slices.Contains(got, fakeKey(s.target)) || len(s.fake.exports) != 1 {
					t.Errorf("the earlier text is in %v, and the registry has %q", got, s.fake.exports)
				}
				if got := s.where(t, other); !slices.Equal(got, []string{"a saved key"}) {
					t.Errorf("the other text is in %v", got)
				}
			})
		}
		t.Run("the import, "+difference, func(t *testing.T) {
			s := begin(t)
			registryImportApplyNative = func(string) error {
				s.put(s.scratch(t, "stage"), other)
				return nil
			}
			if results, err := s.revert(); err == nil {
				t.Errorf("revert = %+v, want an error", results)
			}
			s.requireKey(t, "after")
		})
		t.Run("the earlier key after the exchange, "+difference, func(t *testing.T) {
			s := begin(t)
			durableRegistryRenameNative = func(from, to registryfile.Place) error {
				err := s.fake.rename(from, to)
				if fakeKey(to.Key()) == fakeKey(s.target) {
					s.put(fakeKey(s.target), other)
				}
				return err
			}
			if results, err := s.revert(); err == nil {
				t.Errorf("revert = %+v, want an error", results)
			}
			if got := s.where(t, "after"); !slices.Contains(got, s.scratch(t, "held")) {
				t.Errorf("the replaced key is in %v", got)
			}
		})
		t.Run("the earlier key at the end, "+difference, func(t *testing.T) {
			s := begin(t)
			checkpoint := durableRevertCheckpoint
			t.Cleanup(func() { durableRevertCheckpoint = checkpoint })
			durableRevertCheckpoint = func(step string, _ int) error {
				if step == "after_target_replaced" {
					s.put(fakeKey(s.target), other)
				}
				return nil
			}
			if results, err := s.revert(); err == nil {
				t.Errorf("revert = %+v, want an error", results)
			}
		})
	}
}

// put gives the key at place, a name of the fake, the same value in both of its keys.
func (s *stoppedRegistryRevert) put(place, value string) {
	s.fake.exports[fakeKey(place)] = registryTestExport(place[len(`hkcu\`):], value)
}

// A stage that Windows does not let the revert read has no proof of what it is, so it only is named.
func TestAStageThatCannotBeReadIsNoEarlierKey(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	s.stopAt(t, "after_registry_target_held")
	stage := s.scratch(t, "stage")
	s.fake.refuse = func(step, key string) error {
		if step == "export" && key == stage {
			return errors.New("access is denied")
		}
		return nil
	}
	// The replaced key goes back, so the target is there whatever becomes of the undo.
	if results, err := s.revert(); err == nil {
		t.Fatalf("revert = %+v, want the refused step", results)
	}
	if want := registryTestExport(s.key, "after"); s.fake.exports[fakeKey(s.target)] != want || len(s.fake.exports) != 2 {
		t.Fatalf("the refused revert left %q", s.fake.exports)
	}
	s.moveCopyAway(t)
	results, err := s.revert()
	s.requireKept(t, results, err, s.backup)
	if len(results[0].MovedAside) != 1 || fakeKey(results[0].MovedAside[0]) != stage || strings.Contains(results[0].Reason, "made from") {
		t.Errorf("revert = %+v, want it to name %s and no more", results, stage)
	}
	if len(s.fake.exports) != 2 {
		t.Errorf("the registry has %q", s.fake.exports)
	}
}

// A revert saves the key that it replaces once. A key beside the target that it cannot save stays.
func TestAKeyThatCannotBeSavedStays(t *testing.T) {
	s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	if results, err := s.revert(); err != nil || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	if got := s.where(t, "after"); !slices.Equal(got, []string{"a saved key"}) {
		t.Errorf("the replaced key is in %v", got)
	}

	s = newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
	s.stopAt(t, "after_registry_target_held")
	held := s.scratch(t, "held")
	s.fake.exports[fakeKey(s.target)] = registryTestExport(s.key, "before")
	s.replaced.dir = filepath.Join(s.backup, "below a file")
	results, err := s.revert()
	if err != nil || results[0].Action != "reverted" || len(results[0].MovedAside) != 1 || fakeKey(results[0].MovedAside[0]) != held {
		t.Fatalf("revert = %+v, %v, want it to name %s", results, err, held)
	}
	if _, ok := s.fake.exports[held]; !ok {
		t.Errorf("the key went without a copy: %q", s.fake.exports)
	}
}

// Windows can stop an import part way. The part goes after a copy, like every key beside a target, and a
// key that is whole in spite of the error stays for the next revert.
func TestAnImportThatFailsLeavesNoPart(t *testing.T) {
	for made, want := range map[string]int{"part": 1, "before": 2} {
		for _, says := range []error{errors.New("the disk is full"), nil} {
			if made == "before" && says == nil {
				continue // that is no failure
			}
			t.Run(fmt.Sprintf("%s, %v", made, says), func(t *testing.T) {
				s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
				stage, whole := s.scratch(t, "stage"), registryImportApplyNative
				registryImportApplyNative = func(string) error {
					s.fake.exports[stage] = registryTestExport(strings.TrimPrefix(stage, `hkcu\`), made)
					return says
				}
				cause := "does not match"
				if says != nil {
					cause = says.Error()
				}
				if results, err := s.revert(); err == nil || !strings.Contains(err.Error(), cause) {
					t.Fatalf("revert = %+v, %v, want %q", results, err, cause)
				}
				if len(s.fake.exports) != want {
					t.Errorf("the registry has %q", s.fake.exports)
				}
				if got := s.where(t, made); slices.Contains(got, "a saved key") != (made == "part") {
					t.Errorf("%s is in %v", made, got)
				}
				registryImportApplyNative = whole
				if results, err := s.revert(); err != nil || results[0].Action != "reverted" {
					t.Fatalf("revert = %+v, %v", results, err)
				}
				s.requireKey(t, "before")
			})
		}
	}
}

// Between two reverts the copy can change or go away and an app can write to a key, and Windows can refuse
// a step of the second one. What was whole somewhere before it is whole somewhere after it, the result
// names each key that it leaves beside the target, and the undo ends once the earlier key is back.
func TestNoRevertLosesAKey(t *testing.T) {
	const key = `Software\Vendor\App`
	for calls, stopped := 0, true; stopped; calls++ {
		for _, copied := range []string{"there", "gone", "damaged", "edited"} {
			for _, written := range []string{"nothing", "the target", "-stage", "-held"} {
				for _, refused := range []string{"nothing", "delete", "export -stage", "export -held", "query -held", "rename"} {
					s := newStoppedRegistryRevert(t, registryTestTarget, key)
					seen := 0
					s.fake.refuse = func(step, _ string) error {
						if step != "query" { // a question changes nothing
							seen++
						}
						if seen > calls {
							return errors.New("stopped")
						}
						return nil
					}
					_, err := s.revert()
					stopped = err != nil
					switch copied {
					case "gone":
						s.moveCopyAway(t)
					case "damaged", "edited":
						text := map[string]string{"damaged": "damaged", "edited": registryTestExport(key, "edited")}[copied]
						if err := os.WriteFile(s.backup, registryTestFile(text), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					if written == "the target" {
						s.fake.exports[fakeKey(s.target)] = registryTestExport(key, "written")
					} else if written != "nothing" {
						at := s.scratch(t, strings.TrimPrefix(written, "-"))
						if s.fake.exports[at] == "" {
							continue
						}
						s.fake.exports[at] = registryTestExport(strings.TrimPrefix(at, `hkcu\`), "written")
					}
					whole := map[string][]string{}
					for _, value := range []string{"before", "after", "edited", "written"} {
						if places := s.where(t, value); len(places) > 0 {
							whole[value] = places
						}
					}
					target := s.fake.exports[fakeKey(s.target)]
					step, where, _ := strings.Cut(refused, " ")
					s.fake.refuse = func(got, key string) error {
						if got == step && strings.HasSuffix(key, where) {
							return errors.New("access is denied")
						}
						return nil
					}
					results, err := s.revert()
					at := fmt.Sprintf("stopped after %d calls, the copy is %s, an app wrote to %s, refused %s: revert = %+v, %v",
						calls, copied, written, refused, results, err)
					for value, places := range whole {
						if len(s.where(t, value)) == 0 {
							t.Errorf("%s\n%q was in %v and is lost", at, value, places)
						}
					}
					back := strings.Contains(target, `"before"`) && copied != "edited" || strings.Contains(target, `"edited"`)
					if err != nil && (refused == "nothing" || back) {
						t.Error(at)
					}
					if err != nil {
						continue
					}
					for left := range s.fake.exports {
						if named := strings.ToLower(results[0].Reason + strings.Join(results[0].MovedAside, " ")); left != fakeKey(s.target) && !strings.Contains(named, left) {
							t.Errorf("%s\nit does not name %s", at, left)
						}
					}
				}
			}
		}
	}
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
func (s *stoppedRegistryRevert) recordOf2370(t *testing.T, before string) (stage, held string) {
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
		Desired: digestDurableRegistryExport(registryTestFile(registryTestExport(s.key, before))),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.workRoot, "entry-000000.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return stage, held
}

// keepCopyOf makes value the earlier value of the key.
func (s *stoppedRegistryRevert) keepCopyOf(t *testing.T, value string) {
	t.Helper()
	if err := os.WriteFile(s.backup, registryTestFile(registryTestExport(s.key, value)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An earlier release could stop by itself at a text with a line break. The import gave its stage no such
// value, or an empty one, or other line breaks, and the digest in its record takes the last for the
// earlier key. While the copy is there, the next revert makes the stage again, also when it stops itself
// between any two calls to Windows.
func TestTheStageOfAnEarlierReleaseIsMadeAgain(t *testing.T) {
	stages := map[string]func(earlier string) string{
		"no stage":       nil,
		"no value":       func(string) string { return "" },
		"an empty value": func(string) string { return `"Mode"=""` + "\r\n" },
		"other line breaks": func(earlier string) string {
			return `"Mode"=` + registryTestText(strings.ReplaceAll(earlier, "\n", "\r\n")) + "\r\n"
		},
	}
	for _, earlier := range []string{"a\nb", "a\r\nb", "a\rb", "a\r\r\nb", "\n; one\n\n  b  \n", "\ra\r"} {
		for made, value := range stages {
			for _, isHeld := range []bool{false, true} {
				t.Run(fmt.Sprintf("%q, %s, the key is held: %v", earlier, made, isHeld), func(t *testing.T) {
					for calls, stopped := 0, true; stopped; calls++ {
						s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
						s.keepCopyOf(t, earlier)
						stage, held := s.recordOf2370(t, earlier)
						if value != nil {
							key := strings.TrimPrefix(stage, "HKCU")
							s.fake.exports[fakeKey(stage)] = registryTestHeader + "[HKEY_CURRENT_USER" + key + "]\r\n" + value(earlier) +
								"\r\n[HKEY_CURRENT_USER" + key + "\\Sub]\r\n" + value(earlier) + "\r\n"
						}
						if isHeld {
							delete(s.fake.exports, fakeKey(s.target))
							s.put(held, "after")
						}
						seen := 0
						s.fake.refuse = func(string, string) error {
							if seen++; seen > calls {
								return errors.New("stopped")
							}
							return nil
						}
						_, err := s.revert()
						stopped = err != nil
						s.fake.refuse = nil
						if results, err := s.revert(); err != nil || len(results) != 1 || results[0].Action != "reverted" || len(results[0].MovedAside) != 0 {
							t.Fatalf("after %d calls: revert = %+v, %v", calls, results, err)
						}
						if got := s.where(t, earlier); !slices.Contains(got, fakeKey(s.target)) || len(s.fake.exports) != 1 {
							t.Fatalf("after %d calls: the earlier text is in %v, and the registry has %q", calls, got, s.fake.exports)
						}
						if got := s.where(t, "after"); !slices.Contains(got, "a saved key") {
							t.Fatalf("after %d calls: the replaced key is in %v", calls, got)
						}
					}
				})
			}
		}
	}
}

// An app can make its key again after the revert gave it another name. Neither key can then take the
// name, but the target is there, so the next revert goes on and saves what the app wrote.
func TestAKeyThatIsMadeAgainDuringTheExchange(t *testing.T) {
	for name, stop := range map[string]func(t *testing.T, s *stoppedRegistryRevert){
		"the first revert": func(*testing.T, *stoppedRegistryRevert) {},
		"after a stop":     func(t *testing.T, s *stoppedRegistryRevert) { s.stopAt(t, "after_registry_target_held") },
		"after a stop, without the earlier key": func(t *testing.T, s *stoppedRegistryRevert) {
			s.stopAt(t, "after_registry_target_held")
			s.put(s.scratch(t, "stage"), "part")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
			stop(t, s)
			durableRegistryRenameNative = func(from, to registryfile.Place) error {
				if fakeKey(to.Key()) == fakeKey(s.target) {
					s.put(fakeKey(s.target), "made again")
				}
				return s.fake.rename(from, to)
			}
			_, err := s.revert()
			var away *HeldKeyError
			var unusable *UnusableCopyError
			if !errors.As(err, &away) || !away.MadeAgain || errors.As(err, &unusable) || strings.Contains(err.Error(), "Rename it") || !strings.HasSuffix(err.Error(), "Revert again") {
				t.Fatalf("revert error = %v", err)
			}
			durableRegistryRenameNative = s.fake.rename
			if results, err := s.revert(); err != nil || results[0].Action != "reverted" || len(results[0].MovedAside) != 0 {
				t.Fatalf("revert = %+v, %v", results, err)
			}
			s.requireKey(t, "before")
			for _, value := range []string{"after", "made again"} {
				if got := s.where(t, value); !slices.Contains(got, "a saved key") {
					t.Errorf("%q is in %v", value, got)
				}
			}
		})
	}
}

// The restore changed only a line that the record of a stopped revert leaves out, and Windows refused
// the exchange. The person moves the copy away, as the message says. The key beside the target has every
// character of the earlier text, so it shows whether the key is back.
func TestAKeyIsNotBackWhenItsStageDiffers(t *testing.T) {
	const earlier, after = "x\n; before\ny", "x\n; after\ny"
	for _, now := range []string{after, earlier} {
		t.Run(fmt.Sprintf("%q", now), func(t *testing.T) {
			s := newStoppedRegistryRevert(t, registryTestTarget, `Software\Vendor\App`)
			s.keepCopyOf(t, earlier)
			s.put(fakeKey(s.target), after)
			s.fake.refuse = func(step, _ string) error {
				if step == "rename" {
					return errors.New("access is denied")
				}
				return nil
			}
			if results, err := s.revert(); err == nil {
				t.Fatalf("revert = %+v, want the refused step", results)
			}
			s.moveCopyAway(t)
			s.put(fakeKey(s.target), now)
			stage := s.scratch(t, "stage")
			results, err := s.revert()
			if now == earlier {
				if err != nil || results[0].Action != "reverted" || len(results[0].MovedAside) != 0 || len(s.fake.exports) != 1 {
					t.Errorf("revert = %+v, %v, and the registry has %q", results, err, s.fake.exports)
				}
				return
			}
			s.requireKept(t, results, err, s.backup)
			if !strings.Contains(strings.ToLower(results[0].Reason), stage) || !slices.Equal(s.where(t, earlier), []string{stage}) || len(s.fake.exports) != 2 {
				t.Errorf("revert = %+v, and the registry has %q", results, s.fake.exports)
			}
		})
	}
}

// An engine of 2.37.0 made a stage beside a key directly under the hive, and could not go on.
func TestAnImportRevertThat2370LeftDirectlyUnderTheHive(t *testing.T) {
	s := newStoppedRegistryRevert(t, `HKCU\Environment`, "Environment")
	stage, _ := s.recordOf2370(t, "before")
	s.fake.exports[fakeKey(stage)] = registryTestExport(strings.TrimPrefix(stage, `HKCU\`), "before")
	if results, err := s.revert(); err != nil || len(results) != 1 || results[0].Action != "reverted" {
		t.Fatalf("revert = %+v, %v", results, err)
	}
	s.requireKey(t, "before")
}

// A journal can have a target that no restore writes now: an engine up to 2.37.0 wrote some of them, and
// a journal can come from anywhere. The revert leaves the whole registry as it is, whatever a stopped one
// left there and whatever became of the copy, and the reason says only what is there.
func TestARevertLeavesAKeyOfARefusedTargetAlone(t *testing.T) {
	copies := map[string]func(s *stoppedRegistryRevert) (says string, err error){
		"there": func(s *stoppedRegistryRevert) (string, error) { return "The restore put its copy at " + s.backup, nil },
		"damaged": func(s *stoppedRegistryRevert) (string, error) {
			return "The restore put its copy at " + s.backup, os.WriteFile(s.backup, []byte("damaged"), 0o600)
		},
		"of another key": func(s *stoppedRegistryRevert) (string, error) {
			return "The restore put its copy at " + s.backup, os.WriteFile(s.backup, registryTestFile(registryTestExport("Else", "before")), 0o600)
		},
		"a folder": func(s *stoppedRegistryRevert) (string, error) {
			return "The restore put its copy at " + s.backup, errors.Join(os.Remove(s.backup), os.Mkdir(s.backup, 0o700))
		},
		"gone": func(s *stoppedRegistryRevert) (string, error) {
			return "The restore put its copy at " + s.backup + ", and nothing is there now", os.Remove(s.backup)
		},
		"never made": func(s *stoppedRegistryRevert) (string, error) {
			s.journal.Entries[0] = JournalEntry{TargetPath: s.target, TargetExistedBefore: true, Action: "restored", RestoreType: "registry-import"}
			return "The restore made no copy", nil
		},
		"never made, because the key is new": func(s *stoppedRegistryRevert) (string, error) {
			s.journal.Entries[0] = JournalEntry{TargetPath: s.target, Action: "restored", RestoreType: "registry-import"}
			return "The restore made no copy", nil
		},
	}
	// What the target, the stage and the held key have. The first is without a record.
	states := [][3]string{{"after"}, {"after", ""}, {"after", "before"}, {"after", "part"}, {"after", "", "after"}, {"", "before", "after"},
		{"", "part", "after"}, {"", "", "after"}, {"before", "", "after"}, {"before", "before", "after"}, {"before"}}
	for target, key := range registryTargets() {
		_, path, _ := strings.Cut(strings.ReplaceAll(target, "/", `\`), `\`)
		tooLong := noRoomBeside(path)
		if key != "" && !tooLong {
			continue
		}
		for name, copied := range copies {
			if key != "" && strings.HasPrefix(name, "never made") {
				continue // no key goes beside it, so a revert can delete it
			}
			for index, state := range states {
				// 2.37.0 made no record for these, and none for an entry without a copy.
				if index > 0 && (!isHKCUKey(target) || strings.HasSuffix(target, `\`) || strings.HasPrefix(name, "never made")) {
					continue
				}
				longName := len(path)-strings.LastIndex(path, `\`)-1 > 214
				if index > 1 && (longName || strings.Contains(target, `\\`)) {
					continue // 2.37.0 stops before it puts a key at the second name, or Windows has none with it
				}
				t.Run(fmt.Sprintf("%s, the copy is %s, %d %q", target, name, index, state), func(t *testing.T) {
					s := newStoppedRegistryRevert(t, target, strings.TrimSuffix(path, `\`))
					want, err := copied(s)
					if err != nil {
						t.Fatal(err)
					}
					want = "Endstate does not undo a registry key with this path. " + want
					place := registryfile.RecordedPlace(registryfile.CanonicalKey(target))
					names := [3]string{place.Key()}
					if index > 0 {
						names[1], names[2] = s.recordOf2370(t, "before")
					}
					s.fake.exports = map[string]string{}
					besides := ""
					for i, value := range state {
						if value == "" || !place.Possible() {
							continue
						}
						s.fake.exports[fakeKey(names[i])] = registryTestExport(strings.TrimPrefix(names[i], `HKCU\`), value)
						if i > 0 {
							besides += ". The record of a stopped revert names the registry key " + names[i] + ", which is there now"
						}
					}
					if state[0] == "" || !place.Possible() {
						want += `. There is no registry key at the target "` + place.Key() + `" now`
					}
					planned, err := PlanRevertWithValidation(s.journal, "", nil)
					if err != nil || len(planned) != 1 || planned[0].Action != "kept" || planned[0].Reason != want {
						t.Errorf("the preview = %+v, %v, want kept: %s", planned, err, want)
					}
					want += besides
					was := maps.Clone(s.fake.exports)
					s.fake.refuse = func(step, key string) error {
						if step != "query" {
							t.Errorf("the revert asks Windows for %s of %s", step, key)
						}
						return nil
					}
					for range 2 {
						results, err := s.revert()
						if err != nil || len(results) != 1 || results[0].Action != "kept" || results[0].Reason != want ||
							results[0].BackupUsed != "" || len(results[0].MovedAside) != 0 {
							t.Errorf("revert = %+v, %v, want kept: %s", results, err, want)
						}
						if !maps.Equal(s.fake.exports, was) {
							t.Fatalf("the registry had %q and has %q", was, s.fake.exports)
						}
					}
				})
			}
		}
	}
}

// 2.37.0 could create a key that has no room for another key beside it. A revert needs none to delete it.
func TestAKeyWithoutRoomBesideItThatTheRestoreCreatedIsDeleted(t *testing.T) {
	for _, key := range []string{`Software\` + strings.Repeat("n", 215), `Software\` + strings.Repeat("n", 254),
		`Software\` + strings.Repeat("p", 200) + `\` + strings.Repeat("n", 67)} {
		if !noRoomBeside(key) {
			t.Fatalf("%s has room beside it", key)
		}
		fake := newFakeRegistry(t)
		fake.exports[fakeKey(`HKCU\`+key)] = registryTestExport(key, "after")
		journal := &Journal{Entries: []JournalEntry{{TargetPath: `HKCU\` + key, Action: "restored", RestoreType: "registry-import"}}}
		planned, err := PlanRevertWithValidation(journal, "", nil)
		if err != nil || len(planned) != 1 || planned[0].Action != "deleted" {
			t.Errorf("the preview = %+v, %v, want deleted", planned, err)
		}
		results, err := RunRevertDurable(journal, "", t.TempDir())
		if err != nil || len(results) != 1 || results[0].Action != "deleted" || len(fake.exports) != 0 {
			t.Errorf("revert = %+v, %v, want deleted; the registry has %d keys", results, err, len(fake.exports))
		}
	}
}

// An entry that the restore did not write needs no undo, also with a target that is refused now.
func TestAnEntryOfARefusedTargetThatWasNotWrittenIsSkipped(t *testing.T) {
	s := newStoppedRegistryRevert(t, `HKCU\Software\Classes`, `Software\Classes`)
	s.journal.Entries[0].Action = "skipped_up_to_date"
	planned, planErr := PlanRevertWithValidation(s.journal, "", nil)
	results, err := s.revert()
	if planErr != nil || err != nil || planned[0].Action != "skipped" || results[0].Action != "skipped" {
		t.Errorf("the preview = %+v, %v, the revert = %+v, %v, want skipped", planned, planErr, results, err)
	}
}

// The reason names no key that is missing when the target is none of the user's keys, or is all of them.
func TestARefusedTargetThatIsNoKeyOfTheUser(t *testing.T) {
	for _, target := range []string{`HKLM\Software\App`, `HKCU`, `HKCU\`} {
		s := newStoppedRegistryRevert(t, target, "Environment")
		clear(s.fake.exports)
		s.fake.refuse = func(step, key string) error {
			t.Errorf("%s: the revert asks Windows for %s of %s", target, step, key)
			return nil
		}
		planned, planErr := PlanRevertWithValidation(s.journal, "", nil)
		results, err := s.revert()
		for _, result := range [][]RevertResult{planned, results} {
			s.requireKept(t, result, errors.Join(planErr, err), "does not undo")
			if strings.Contains(result[0].Reason, "no registry key") {
				t.Errorf("%s: %s", target, result[0].Reason)
			}
		}
	}
}

// When Windows does not say whether a key of the record is there, the reason does not say it either.
func TestAKeyBesideARefusedTargetThatWindowsDoesNotShow(t *testing.T) {
	s := newStoppedRegistryRevert(t, `HKCU\Software\Classes`, `Software\Classes`)
	stage, _ := s.recordOf2370(t, "before")
	s.fake.refuse = func(string, string) error { return errors.New("access is denied") }
	results, err := s.revert()
	s.requireKept(t, results, err, stage+", and Windows does not say whether it is there")
	if strings.Contains(results[0].Reason, "no registry key") {
		t.Errorf("the reason says more than Windows: %s", results[0].Reason)
	}
	s.requireKey(t, "after")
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
