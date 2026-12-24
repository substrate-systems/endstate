// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// keptText is what the save restores for each module, with the text of the files.
func keptText(t *testing.T, path string) (texts []string, saved *manifest.Manifest) {
	t.Helper()
	saved, _ = loadCaptureBundle(t, path)
	root := filepath.Dir(extractCaptureBundle(t, path))
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, entry := range saved.Restore {
		if !strings.HasPrefix(entry.Source, "./") {
			t.Errorf("a source that is no file of the save: %+v", entry)
			continue
		}
		texts = append(texts, entry.FromModule+": "+read(entry.Source)+" to "+filepath.Base(entry.Target))
	}
	for _, capture := range saved.ConfigCaptures {
		read(capture.CaptureModule.SnapshotPath)
		for _, file := range capture.PayloadManifest {
			texts = append(texts, capture.ModuleID+": "+read(filepath.Join(capture.PayloadRoot, file.RelativePath)))
		}
	}
	slices.Sort(texts)
	return texts, saved
}

// flatModule has one settings file, which is written with text, and a check.
func flatModule(t *testing.T, dir, id, target, text string) *modules.Module {
	t.Helper()
	short := strings.TrimPrefix(id, "apps.")
	file := filepath.Join(dir, short+".json")
	writeCaptureFile(t, file, []byte(text))
	return &modules.Module{ID: id, DisplayName: short, Matches: modules.MatchCriteria{Winget: []string{"Ex." + short}},
		Capture: &modules.CaptureDef{Files: []modules.CaptureFile{{Source: file, Dest: "apps/" + short + "/" + short + ".json"}}},
		Restore: []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/" + short + "/" + short + ".json", Target: filepath.Join(dir, "to", target)}},
		Verify:  []modules.VerifyDef{{Type: "file-exists", Path: filepath.Join(dir, "to", target)}}}
}

// A new save takes over what an earlier one has of the modules that this run does not read. The bytes
// stay, whatever kind of module the run reads now.
func TestABundleKeepsTheSettingsOfAnEarlierSave(t *testing.T) {
	const a, b = "apps.a", "apps.b"
	type of struct {
		dir   string
		flat  map[string]*modules.Module
		plan  ConfigSetCapturePlan
		other *modules.Module // writes the same file as a
	}
	cases := map[string]struct {
		first func(of) ([]*modules.Module, []ConfigSetCapturePlan)
		now   func(of) ([]*modules.Module, []ConfigSetCapturePlan)
		drop  map[string]bool
		want  []string
		check []string // the base names of the checks
	}{
		"a flat module beside another": {
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) {
				return []*modules.Module{o.flat[a], o.flat[b]}, nil
			},
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) { return []*modules.Module{o.flat[b]}, nil }, nil,
			[]string{"apps.a: a first to a", "apps.b: b now to b"}, []string{"a", "b"}},
		"a flat module beside generations": {
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) { return []*modules.Module{o.flat[a]}, nil },
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) {
				return []*modules.Module{o.plan.Module}, []ConfigSetCapturePlan{o.plan}
			}, nil,
			[]string{"apps.a: a first to a", "apps.v2: v2 now"}, []string{"a"}},
		"generations beside a flat module": {
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) {
				return []*modules.Module{o.plan.Module, o.flat[a]}, []ConfigSetCapturePlan{o.plan}
			},
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) { return []*modules.Module{o.flat[b]}, nil }, nil,
			[]string{"apps.a: a first to a", "apps.b: b now to b", "apps.v2: v2 first"}, []string{"a", "b"}},
		"the last generation goes": {
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) {
				return []*modules.Module{o.plan.Module, o.flat[a]}, []ConfigSetCapturePlan{o.plan}
			},
			func(of) ([]*modules.Module, []ConfigSetCapturePlan) { return nil, nil }, map[string]bool{"apps.v2": true},
			[]string{"apps.a: a first to a"}, []string{"a"}},
		"a module goes": {
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) {
				return []*modules.Module{o.flat[a], o.flat[b]}, nil
			},
			func(of) ([]*modules.Module, []ConfigSetCapturePlan) { return nil, nil }, map[string]bool{a: true},
			[]string{"apps.b: b first to b"}, []string{"b"}},
		"one file of two apps": {
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) { return []*modules.Module{o.flat[a]}, nil },
			func(o of) ([]*modules.Module, []ConfigSetCapturePlan) { return []*modules.Module{o.other}, nil }, nil,
			[]string{"apps.a: a first to a"}, []string{"a"}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			at := func(when string) of {
				o := of{dir: dir, flat: map[string]*modules.Module{}}
				for _, id := range []string{a, b} {
					o.flat[id] = flatModule(t, dir, id, strings.TrimPrefix(id, "apps."), strings.TrimPrefix(id, "apps.")+" "+when)
				}
				o.other = flatModule(t, dir, "apps.other", "a", "other "+when)
				root := filepath.Join(dir, "v2")
				writeCaptureFile(t, filepath.Join(root, "prefs.json"), []byte("v2 "+when))
				o.plan = testGenerationCapturePlan(t, "apps.v2", "instance-a", root, false, false)
				return o
			}
			o := at("first")
			mods, plans := test.first(o)
			request := testCaptureBundleRequest(t, dir, mods, plans)
			if _, err := CreateCaptureBundle(request); err != nil {
				t.Fatal(err)
			}
			o = at("now")
			mods, plans = test.now(o)
			request.Modules, request.GenerationPlans = mods, plans
			catalog := map[string]*modules.Module{"apps.v2": o.plan.Module, "apps.other": o.other}
			for id, m := range o.flat {
				catalog[id] = m
			}
			request.Keep = &KeptSettings{Save: request.OutputPath, Catalog: catalog, Drop: test.drop}
			for range 2 { // the second time it reads its own save, and nothing is new
				if _, err := CreateCaptureBundle(request); err != nil {
					t.Fatal(err)
				}
				got, saved := keptText(t, request.OutputPath)
				if !slices.Equal(got, test.want) {
					t.Errorf("the save restores\n got %q\nwant %q", got, test.want)
				}
				var checks []string
				for _, check := range saved.Verify {
					checks = append(checks, filepath.Base(check.Path))
				}
				slices.Sort(checks)
				if !slices.Equal(checks, test.check) {
					t.Errorf("checks = %q, want %q", checks, test.check)
				}
			}
		})
	}
}

// A manifest by hand has its files beside it and names no module. A save of an engine from before
// restore entries named their module says it with the folder.
func TestABundleKeepsRestoreEntriesWithoutAModule(t *testing.T) {
	dir := t.TempDir()
	save := filepath.Join(dir, "by-hand.jsonc")
	writeCaptureFile(t, filepath.Join(dir, "mine", "notes.txt"), []byte("notes"))
	writeCaptureFile(t, filepath.Join(dir, "configs", "a", "a.json"), []byte("a first"))
	old, _ := json.Marshal(filepath.Join(dir, "to", "b")) // b reads this file now
	writeCaptureFile(t, save, []byte(`{"version":1,"name":"x","apps":[{"id":"x"}], // by hand
  "configModules":["apps.a"],
  "verify":[{"type":"command-exists","command":"mine"},{"type":"command-exists","command":"gone","fromModule":"apps.gone"}],
  "restore":[{"type":"copy","source":"./mine/notes.txt","target":`+string(old)+`},{"type":"copy","source":"./mine/notes.txt","target":"~/notes.txt"},
    {"type":"copy","source":"./mine/missing.txt","target":"~/missing.txt","optional":true},
    {"type":"copy","source":"./configs/a/a.json","target":"~/a"}]}`))
	b := flatModule(t, dir, "apps.b", "b", "b now")
	request := testCaptureBundleRequest(t, dir, []*modules.Module{b}, nil)
	request.Keep = &KeptSettings{Save: save, Drop: map[string]bool{"apps.gone": true}}
	if _, err := CreateCaptureBundle(request); err != nil {
		t.Fatal(err)
	}
	entries := zipEntryNames(t, request.OutputPath)
	for _, name := range []string{"mine/notes.txt", "configs/a/a.json", "configs/b/b.json"} {
		if !slices.Contains(entries, name) {
			t.Errorf("the save has no %s: %q", name, entries)
		}
	}
	saved, metadata := loadCaptureBundle(t, request.OutputPath)
	if len(saved.Restore) != 4 || !slices.Equal(saved.ConfigModules, []string{"apps.a", "apps.b"}) || !slices.Equal(metadata.ConfigModulesIncluded, []string{"a", "b"}) ||
		!slices.ContainsFunc(saved.Restore, func(e manifest.RestoreEntry) bool { return e.FromModule == "apps.a" && e.Target == "~/a" }) {
		t.Errorf("restore %+v, modules %q, metadata %q", saved.Restore, saved.ConfigModules, metadata.ConfigModulesIncluded)
	}
	if len(saved.Verify) != 2 || slices.ContainsFunc(saved.Verify, func(v manifest.VerifyEntry) bool { return v.Command == "gone" }) {
		t.Errorf("checks %+v", saved.Verify)
	}

	writeCaptureFile(t, save, []byte(`{"version":1,"name":"x","apps":[{"id":"x"}],"restore":[{"type":"copy","source":"../elsewhere.txt","target":"~/x"}]}`))
	before, err := os.ReadFile(request.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateCaptureBundle(request); err == nil {
		t.Error("a source outside the folder of the save was taken over")
	}
	if after, _ := os.ReadFile(request.OutputPath); string(after) != string(before) {
		t.Error("the refused run changed the save")
	}
}
