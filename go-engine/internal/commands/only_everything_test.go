// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// catalogueFiles writes a file of each kind with every app of the catalogue: with the
// modules named, as before v2.26 without them, and as a list of distribution packages.
// Each has the settings of all modules of which here says yes to the place in the
// catalogue, also of those that only a folder matches.
func catalogueFiles(t *testing.T, catalog map[string]*modules.Module, source string, here func(int) bool) map[string]string {
	t.Helper()
	apps, packages, inventory := []manifest.App{}, map[string]bool{}, map[string][]string{}
	named, plain := []map[string]string{}, []map[string]string{}
	var ids []string
	files := map[string]string{}
	for i, id := range slices.Sorted(maps.Keys(catalog)) {
		if !here(i) {
			continue
		}
		tier, name, _ := strings.Cut(id, ".")
		own := ownPackages(catalog[id], source)
		if source == modules.PlatformDarwin && tier == "apps" && len(own) == 0 { // a Mac has no package for it
			own = []manifest.App{{DisplayName: catalog[id].DisplayName, Driver: "brew", Refs: map[string]string{source: "cask:" + name}}}
		}
		if len(own) != 0 && !packages[own[0].Refs[source]] {
			packages[own[0].Refs[source]] = true
			own[0].ID = "own-" + moduleDirName(id)
			apps = append(apps, own[0])
		}
		if p := catalog[id].PlatformFor(modules.PlatformLinux); p != nil {
			for manager, names := range p.Equivalents {
				inventory[manager] = append(inventory[manager], names...)
			}
		}
		entry := map[string]string{"type": "copy", "source": "./configs/" + name + "/s.json", "target": "~/." + tier + "-" + name + ".json"}
		if tier == "apps" { // a file of that time has no other settings
			plain = append(plain, maps.Clone(entry))
		}
		entry["fromModule"] = id
		ids, named = append(ids, id), append(named, entry)
		files["configs/"+name+"/s.json"] = "{}"
	}
	paths := map[string]string{}
	for kind, file := range map[string]map[string]any{
		"named":  {"captureOs": source, "apps": apps, "configModules": ids, "restore": named},
		"plain":  {"captureOs": source, "apps": apps, "configModules": ids, "restore": plain},
		"before": {"apps": apps, "restore": plain},
		"list":   {"captureOs": source, "apps": []manifest.App{}, "sourceInventory": inventory, "configModules": ids, "restore": named},
	} {
		if kind == "list" && source != modules.PlatformLinux {
			continue
		}
		file["version"], file["name"] = 1, "fixture"
		raw, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		paths[kind] = writeTempManifest(t, string(raw))
		putHome(t, filepath.Dir(paths[kind]), files)
	}
	return paths
}

// Naming everything that plan shows changes nothing, and leaving out one app changes its
// row and the settings that it alone owns. That is so for every kind of file on every
// system, also for settings that only the folder of a program matches, and the program
// is not here. On the system of the save every module is in it, and the two other systems
// share the modules between them.
func TestNamingEverythingIsTheWholeRun(t *testing.T) {
	shipped := shippedPrograms(t)
	for _, source := range playedSystems() {
		others := 0
		for _, goos := range playedSystems() {
			without, here := 3, func(int) bool { return true }
			if source != goos {
				part := others
				others++
				without, here = 1, func(i int) bool { return i%2 == part }
			}
			if !played(1, 2) {
				without = 1
			}
			var programs []aProgram
			for i, p := range shipped {
				if here(i) {
					programs = append(programs, p)
				}
			}
			on := func(t *testing.T) {
				newComputer(t, goos)
				was := captureGOOSFn
				t.Cleanup(func() { captureGOOSFn = was })
				captureGOOSFn = func() string { return goos }
			}
			t.Run(source+" to "+goos+"/save", func(t *testing.T) {
				put, capture := computerWithCatalogue(t, source, programs, true)
				var installed []aCopy
				for i, p := range programs {
					if i%5 != 0 { // else only its folder is there
						installed = append(installed, p.copiesOf(source, i)[0])
					}
				}
				put(installed)
				saved, err := capture(CaptureFlags{})
				if err != nil {
					t.Fatalf("capture: %+v", err)
				}
				on(t)
				extracted, extractErr := bundle.ExtractBundle(saved.Path)
				if extractErr != nil {
					t.Fatal(extractErr)
				}
				t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(extracted)) })
				everythingIsTheWholeRun(t, extracted, goos, without)
			})
			t.Run(source+" to "+goos+"/written", func(t *testing.T) {
				on(t)
				files := catalogueFiles(t, useWholeCatalogue(t), source, here)
				for _, kind := range slices.Sorted(maps.Keys(files)) {
					if source != goos && kind == "plain" || kind != "named" && !played(1, 2) { // "before" has the same entries, and "named" the same head
						continue
					}
					t.Run(kind, func(t *testing.T) { everythingIsTheWholeRun(t, files[kind], goos, without) })
				}
			})
		}
	}
}

// aRun is what one apply does: its rows, and the settings of each module.
type aRun struct {
	rows     []onlyRow
	settings map[string][]string
	warnings []string
	outcome  string
}

func theRun(t *testing.T, path, only, filter string) aRun {
	t.Helper()
	raw, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, Only: only, RestoreFilter: filter})
	if err != nil {
		t.Fatalf("apply --only %.300s: %+v", only, err)
	}
	result := raw.(*ApplyResult)
	run := aRun{rows: applyRows(result), settings: map[string][]string{}, outcome: result.Outcome}
	add := func(module string, what any) {
		text, _ := json.Marshal(what)
		run.settings[module] = append(run.settings[module], string(text))
	}
	captures := map[string]string{}
	if result.ConfigResultFields != nil {
		for _, r := range result.ConfigResolutions {
			captures[r.CaptureID] = r.ModuleID
			add(r.ModuleID, r)
		}
		for _, r := range result.RestoreItems {
			r.Source = "" // a new folder in each run
			add(cmp.Or(captures[r.CaptureID], "file "+r.Target), r)
		}
	}
	for _, m := range result.RestoreModulesAvailable {
		add(m.ID, m)
	}
	for _, s := range result.Settings {
		add(s.ModuleID, s)
	}
	for _, w := range result.Warnings {
		run.warnings = append(run.warnings, w.Code+" "+w.ModuleID+" "+w.Message)
	}
	return run
}

// everythingIsTheWholeRun names all rows, and then all but one, without times.
func everythingIsTheWholeRun(t *testing.T, path, goos string, without int) {
	t.Helper()
	raw, err := RunPlan(PlanFlags{Manifest: path})
	if err != nil {
		t.Fatalf("plan: %+v", err)
	}
	var ids, filter []string
	for _, a := range raw.(*PlanResult).Actions {
		if !slices.Contains(ids, a.ID) {
			ids = append(ids, a.ID)
		}
	}
	owners := map[string][]string{}
	for _, m := range runTargetPlan(t, PlanFlags{Manifest: path, Target: goos}).Modules {
		filter, owners[m.ModuleID] = append(filter, m.ModuleID), m.AppIDs
	}
	whole := theRun(t, path, "", "")
	// A package that nothing explains has no row, so a run with --only says nothing about it.
	whole.warnings = slices.DeleteFunc(whole.warnings, func(w string) bool {
		return strings.HasPrefix(w, WarningSourceInventoryUnmapped+" ")
	})
	if len(filter) == 0 { // plan names no module that only the path of an entry shows
		mf, loadErr := loadManifest(path)
		if loadErr != nil {
			t.Fatalf("%+v", loadErr)
		}
		catalog := hostCatalog(nil, resolveRepoRootFn())
		by := modulesOfRows(mf, catalog, nil)
		for id := range whole.settings {
			filter, owners[id] = append(filter, id), by[id]
		}
	}
	if len(ids) == 0 {
		return // the list of another system has no rows
	}
	// The targets of these files are not those of the catalogue, which owns none of the entries.
	all := strings.Join(append(filter, manifestEntriesWord), ",")
	if got := theRun(t, path, strings.Join(ids, ","), all); !reflect.DeepEqual(got, whole) {
		if problem := sameRows(got.rows, whole.rows, ids); problem != "" {
			t.Errorf("all rows: %.600s", problem)
		}
		t.Errorf("all rows: %s; warnings %.600q instead of %.600q, outcome %s instead of %s",
			difference(got, whole, nil), got.warnings, whole.warnings, got.outcome, whole.outcome)
	}
	random := rand.New(rand.NewSource(3))
	random.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	for i, out := range ids[:min(len(ids), without)] {
		rest := slices.Concat(ids[:i], ids[i+1:])
		got := theRun(t, path, strings.Join(rest, ","), all)
		want := slices.DeleteFunc(slices.Clone(whole.rows), func(r onlyRow) bool { return r.ID == out })
		if problem := sameRows(got.rows, want, rest); problem != "" {
			t.Errorf("without %s: %.600s", out, problem)
		}
		var alone []string
		for module, by := range owners {
			if slices.Equal(by, []string{out}) && len(whole.settings[module]) != 0 {
				alone = append(alone, module)
			}
		}
		if slices.ContainsFunc(got.warnings, func(w string) bool { return strings.HasPrefix(w, WarningOnlySettingsLeftOut) }) {
			t.Errorf("without %s, the settings of an app are of no app: %.300q", out, got.warnings)
		}
		if problem := difference(got, whole, alone); problem != "" {
			t.Errorf("without %s, which alone owns %q: %s", out, alone, problem)
		}
	}
}

// difference says of how many modules the settings are not the same in both runs although
// they should be, or are although they should not, and shows the first. Those of alone
// should differ.
func difference(got, want aRun, alone []string) (problem string) {
	ids := map[string]bool{}
	for _, one := range []aRun{got, want} {
		for id := range one.settings {
			if slices.Equal(got.settings[id], want.settings[id]) == slices.Contains(alone, id) {
				ids[id] = true
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		return fmt.Sprintf("the settings of %d modules, like %s, are %.300q instead of %.300q", len(ids), id, got.settings[id], want.settings[id])
	}
	return ""
}
