// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// previewFields are the fields of an app's row that plan and apply share.
var previewFields = []string{"id", "ref", "driver", "source", "otherSource", "version", "mapping", "standsFor"}

// preview is what plan and apply --dry-run both answer: the file, the rows of apps, the
// preferences and what a restore can write.
type preview struct {
	Manifest                          PlanManifestRef
	Actions, Settings, RestoreEntries []map[string]any
}

func previewOf(t *testing.T, result any, selects bool) (p preview) {
	t.Helper()
	raw, err := json.Marshal(result)
	if err == nil {
		err = json.Unmarshal(raw, &p)
	}
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range p.Actions {
		shared := map[string]any{"status": row["status"]}
		if status, ok := row["currentStatus"]; ok { // plan
			if shared["status"] = status; row["plannedAction"] == "install" {
				shared["status"] = "to_install"
			}
		}
		for _, name := range previewFields {
			if value := row[name]; value != nil && value != "" { // a row without a package has "" or null
				shared[name] = value
			}
		}
		if shared["status"] == driver.StatusSkipped {
			shared["reason"], shared["message"] = row["reason"], row["message"]
		}
		p.Actions[i] = shared
	}
	// plan lists the rows by installer, and apply as the file has them.
	slices.SortStableFunc(p.Actions, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["id"], a["ref"]), fmt.Sprint(b["id"], b["ref"]))
	})
	for _, row := range p.Settings {
		if row["status"] == "drift" { // plan; the dry run says what it would do about it
			row["status"] = "planned"
		}
	}
	if !selects { // without a flag that selects, a dry run says so of each row and plan does not
		for _, row := range p.RestoreEntries {
			if row["selected"] == true {
				delete(row, "selected")
			}
		}
	}
	return p
}

// samePreview fails when plan and a dry run of apply do not answer alike for a file.
func samePreview(t *testing.T, path, only, filter string) {
	t.Helper()
	at := fmt.Sprintf("%s --only %.60q --restore-filter %q", filepath.Ext(path), only, filter)
	planned, planErr := RunPlan(PlanFlags{Manifest: path, Only: only, RestoreFilter: filter})
	run, runErr := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, NoBootstrap: true, Only: only, RestoreFilter: filter})
	if planErr != nil || runErr != nil {
		t.Errorf("%s: plan fails with %+v, the dry run with %+v", at, planErr, runErr)
		return
	}
	selects := only != "" || filter != ""
	plan, dry := previewOf(t, planned, selects), previewOf(t, run, selects)
	if plan.Manifest != dry.Manifest {
		t.Errorf("%s: the file is %+v in plan and %+v in the dry run", at, plan.Manifest, dry.Manifest)
	}
	for name, rows := range map[string][2][]map[string]any{
		"actions": {plan.Actions, dry.Actions}, "settings": {plan.Settings, dry.Settings}, "restoreEntries": {plan.RestoreEntries, dry.RestoreEntries},
	} {
		if len(rows[0]) != len(rows[1]) {
			t.Errorf("%s: plan has %d %s, the dry run %d", at, len(rows[0]), name, len(rows[1]))
			continue
		}
		for i := range rows[0] {
			if !reflect.DeepEqual(rows[0][i], rows[1][i]) {
				t.Errorf("%s: %s of plan has\n%v\nand of the dry run\n%v", at, name, rows[0][i], rows[1][i])
				break
			}
		}
	}
}

// archiveOf packs the folder of a file as an archive, with the file as its manifest.
func archiveOf(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, filepath.Dir(path), map[string]string{"manifest.jsonc": string(content)})
	return zipFolder(t, filepath.Dir(path))
}

// A person looks at plan and at the dry run before a run, for a file and for an archive.
// Both show the same.
func TestPlanAndADryRunAnswerAlike(t *testing.T) {
	everyFixture(t, true, func(t *testing.T, path string, lists ...[2]string) {
		for _, list := range lists {
			samePreview(t, path, list[0], list[1])
		}
	})
}

// everyFixture gives visit the setup files of the tests and some lists for each. Without
// all, few of them have settings of the whole catalogue, and each system has a third of it.
func everyFixture(t *testing.T, all bool, visit func(t *testing.T, path string, lists ...[2]string)) {
	lists := func(only, filters []string) (all [][2]string) {
		for _, only := range only {
			for _, filter := range filters {
				all = append(all, [2]string{only, filter})
			}
		}
		return all
	}
	for name, save := range earlierSaves() {
		t.Run(name, func(t *testing.T) {
			folder, config := earlierSaveFolders(t)
			writeTree(t, folder, save.files)
			writeTree(t, config, save.existing)
			text := save.manifest
			if save.build != nil {
				text = save.build(t, folder)
			}
			writeTree(t, folder, map[string]string{"manifest.jsonc": text})
			paths := []string{filepath.Join(folder, "manifest.jsonc")}
			if !save.folder && !strings.Contains(text, `"configCaptures"`) { // apply checks the payload of a config set, and needs it extracted
				paths = append(paths, zipFolder(t, folder))
			}
			withMockDriver(&mockDriver{installed: map[string]bool{}, versions: map[string]string{}}, func() {
				for _, path := range paths {
					visit(t, path, lists([]string{""}, []string{"", "apps.demo", "apps.demo,_manifest", "_manifest"})...)
				}
			})
		})
	}
	t.Run("rows of modules", func(t *testing.T) {
		writeFolderCatalogue(t)
		onWindows(t)
		// The catalogue has this module for another system only.
		writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/gear/module.jsonc", `{"moduleSchemaVersion":3,"id":"apps.gear","displayName":"Gear","sensitivity":"none",
  "platforms":{"linux":{"class":"exact","realization":"endstate-restore","matches":{"pathExists":["${home}/.gear"]},"verify":[],"restore":[],"capture":{"files":[]}}}}`)
		path := writeTempManifest(t, strings.Replace(folderFile, `"restore":[`, `"restore":[{"source":"./configs/gear/s.json","target":"~/.gear.json"},
  {"source":"./own/themes","target":"~/.themes"},`, 1))
		putHome(t, filepath.Dir(path), map[string]string{"configs/one/s.json": "{}", "own/themes/a.json": "{}"})
		for _, path := range []string{path, archiveOf(t, path)} {
			visit(t, path, lists([]string{"", "one", "folder", "one,desktop.pointer"}, []string{"", "apps.one", "apps.folder,_manifest"})...)
		}
	})
	t.Run("home manager", func(t *testing.T) {
		setup := newHomeFilterSetup(t)
		catalog, _, err := loadConfigRestoreCatalogFn("")
		if err != nil {
			t.Fatal(err)
		}
		placement := loadPlacementCatalogFn
		t.Cleanup(func() { loadPlacementCatalogFn = placement })
		loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
		visit(t, setup.path, lists([]string{""}, []string{"", "apps.sibling", "apps.ripgrep,_manifest"})...)
	})
	for n, goos := range playedSystems() {
		t.Run("every system to "+goos, func(t *testing.T) {
			newComputer(t, goos)
			was := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = was })
			captureGOOSFn = func() string { return goos }
			catalog := useWholeCatalogue(t)
			for _, content := range comparisonFiles() {
				paths := []string{writeTempManifest(t, content)}
				if all {
					paths = append(paths, archiveOf(t, paths[0]))
				}
				for _, path := range paths {
					visit(t, path, lists([]string{"", "browser,code"}, []string{"", "apps.vscode,_manifest"})...)
				}
			}
			from := []string{goos}
			if all {
				from = playedSystems()
			}
			for m, source := range from {
				here := func(i int) bool { return source == goos && played(i, 3) || source != goos && i%3 == (m+n)%3 }
				if !all {
					here = func(i int) bool { return i%3 == n && played(i/3, 3) }
				}
				for kind, path := range catalogueFiles(t, catalog, source, here) {
					if !all && kind != "named" {
						continue
					}
					visit(t, path, [2]string{"", "apps.git,_manifest"})
				}
			}
		})
	}
}
