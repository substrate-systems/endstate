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
	"strconv"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// writeFolderCatalogue writes the module of an app with a package, one that is known by
// its folder only and one of a desktop setting that no app owns.
func writeFolderCatalogue(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	module := func(place, id, matches string) {
		// The target is that of folderFile, so a restore filter that names the module selects its entry.
		writeRepoFile(t, root, "modules/"+place+"/module.jsonc", fmt.Sprintf(`{"id":%[1]q,"displayName":"Example %[1]s","sensitivity":"none",
  "matches":%[2]s,"verify":[],"restore":[{"type":"copy","source":"./payload/%[3]s/s.json","target":"~/.%[4]s.json"}],
  "capture":{"files":[{"source":"x","dest":"s.json"}]}}`, id, matches, place, filepath.Base(place)))
	}
	module("apps/one", "apps.one", `{"winget":["Example.One"]}`)
	module("apps/folder", "apps.folder", `{"pathExists":["%APPDATA%\\Example Folder"]}`)
	module("desktop/pointer", "desktop.pointer", fmt.Sprintf(`{"pathExists":[%q]}`, t.TempDir()))
	t.Setenv("ENDSTATE_ROOT", root)
}

// onWindows runs the commands as on a Windows computer without the packages of the file.
func onWindows(t *testing.T) {
	t.Helper()
	newComputer(t, "windows")
	goos := captureGOOSFn
	captureGOOSFn = func() string { return modules.PlatformWindows }
	t.Cleanup(func() { captureGOOSFn = goos })
}

const folderFile = `{"version":1,"name":"fixture","captureOs":"windows","apps":[{"id":"one","refs":{"windows":"Example.One"}}],
  "configModules":["apps.one","apps.folder","desktop.pointer"],"restore":[
  {"type":"copy","source":"./configs/one/s.json","target":"~/.one.json","fromModule":"apps.one"},
  {"type":"copy","source":"./configs/folder/s.json","target":"~/.folder.json","fromModule":"apps.folder"},
  {"type":"copy","source":"./configs/pointer/s.json","target":"~/.pointer.json","fromModule":"desktop.pointer"}]}`

func writeFolderFile(t *testing.T) string {
	t.Helper()
	path := writeTempManifest(t, folderFile)
	putHome(t, filepath.Dir(path), map[string]string{"configs/one/s.json": "{}", "configs/folder/s.json": "{}", "configs/pointer/s.json": "{}"})
	return path
}

// The IDs that one command lists are IDs for each command, also that of an app that is
// known by its folder and not by a package.
func TestEveryCommandListsTheAppsWithoutAPackage(t *testing.T) {
	writeFolderCatalogue(t)
	onWindows(t)
	path := writeFolderFile(t)
	target := func(only string) (ids []string) {
		for _, a := range runTargetPlan(t, PlanFlags{Manifest: path, Target: "windows", Only: only}).Actions {
			ids = append(ids, a.ID)
		}
		return ids
	}
	for only, want := range map[string][]string{"": {"one", "folder"}, "one,folder": {"one", "folder"}, "folder": {"folder"}, "one": {"one"}} {
		for _, name := range []string{"plan", "dry run", "verify"} {
			rows, err := onlyCommands[name](path, "", only)
			if err != nil {
				t.Errorf("%s --only %q: %+v", name, only, err)
				continue
			}
			var got []string
			for _, row := range rows {
				got = append(got, row.ID)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s --only %q lists %v, want %v", name, only, got, want)
			}
		}
		if got := target(only); !slices.Equal(got, want) {
			t.Errorf("plan --target windows --only %q lists %v, want %v", only, got, want)
		}
	}
}

// A client tells a row that the engine made for the settings of an app from an app that the
// file lists. The file cannot make its own app look like the first kind, nor the reverse.
func TestARowThatStandsForAModuleSaysSo(t *testing.T) {
	writeFolderCatalogue(t)
	system := func(folder string) string {
		return fmt.Sprintf(`{"class":"exact","realization":"endstate-restore","matches":{"pathExists":[%q]},"verify":[],"restore":[],"capture":{"files":[]}}`, folder)
	}
	writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/folder/module.jsonc", fmt.Sprintf(
		`{"moduleSchemaVersion":3,"id":"apps.folder","displayName":"Example folder","sensitivity":"none","platforms":{"windows":%s,"linux":%s}}`,
		system("${home}/Example"), system("${home}/.example")))
	made := map[string]any{"one": nil, "folder": "apps.folder"}
	for _, goos := range []string{"windows", "linux"} {
		onWindows(t)
		if goos == "linux" {
			newComputer(t, goos)
			captureGOOSFn = func() string { return goos }
		}
		file := strings.ReplaceAll(folderFile, `"windows"`, strconv.Quote(goos))
		path := writeTempManifest(t, file)
		claims := writeTempManifest(t, strings.Replace(file, `"apps":[{"id":"one",`,
			`"apps":[{"id":"folder","standsFor":"apps.folder","StandsFor":"apps.folder","manual":{"verifyPath":"/nowhere","standsFor":"apps.folder"}},
			{"id":"one","standsFor":"apps.one",`, 1))
		for _, test := range []struct {
			file, only string
			want       map[string]any
		}{
			{path, "", made},
			{path, "folder", map[string]any{"folder": "apps.folder"}},
			{claims, "", map[string]any{"one": nil, "folder": nil}},
		} {
			for name, run := range map[string]func() (any, *envelope.Error){
				"plan": func() (any, *envelope.Error) { return RunPlan(PlanFlags{Manifest: test.file, Only: test.only}) },
				"plan --target": func() (any, *envelope.Error) {
					return RunPlan(PlanFlags{Manifest: test.file, Only: test.only, Target: goos})
				},
				"dry run": func() (any, *envelope.Error) {
					return RunApply(ApplyFlags{Manifest: test.file, Only: test.only, DryRun: true})
				},
				"apply": func() (any, *envelope.Error) { return RunApply(ApplyFlags{Manifest: test.file, Only: test.only}) },
			} {
				result, err := run()
				if err != nil {
					t.Fatalf("%s: %s --only %q: %+v", goos, name, test.only, err)
				}
				raw, _ := json.Marshal(result)
				var answer struct{ Actions []map[string]any }
				if err := json.Unmarshal(raw, &answer); err != nil {
					t.Fatal(err)
				}
				got := map[string]any{}
				for _, row := range answer.Actions {
					got[row["id"].(string)] = row["standsFor"]
				}
				if !reflect.DeepEqual(got, test.want) {
					t.Errorf("%s: %s --only %q has standsFor %v, want %v", goos, name, test.only, got, test.want)
				}
			}
		}
	}
}

// The released desktop app shows apps and settings as two lists. It names the chosen
// apps with --only and the chosen modules with --restore-filter.
func TestARestoreFilterBringsTheSettingsOfNoApp(t *testing.T) {
	writeFolderCatalogue(t)
	onWindows(t)
	path := writeFolderFile(t)
	for filter, want := range map[string]struct{ files, leftOut []string }{
		"apps.one,desktop.pointer": {[]string{".one.json", ".pointer.json"}, nil},
		"apps.one":                 {[]string{".one.json"}, []string{"desktop.pointer"}},
		"desktop.pointer":          {[]string{".pointer.json"}, nil},
		// This module has a row, so --only decides.
		"apps.one,apps.folder": {[]string{".one.json"}, []string{"desktop.pointer"}},
	} {
		home := emptyHome(t)
		raw, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, RestoreFilter: filter, Only: "one"})
		if err != nil {
			t.Fatalf("apply --restore-filter %s: %+v", filter, err)
		}
		if got := settingsIn(home); !slices.Equal(got, want.files) {
			t.Errorf("apply --only one --restore-filter %s wrote %v, want %v", filter, got, want.files)
		}
		if ids := leftOut(t, raw.(*ApplyResult).Warnings); !slices.Equal(ids, want.leftOut) {
			t.Errorf("apply --only one --restore-filter %s warns about %v, want %v", filter, ids, want.leftOut)
		}
		check, err := RunVerify(VerifyFlags{Manifest: path, RestoreFilter: filter, Only: "one"})
		if err != nil {
			t.Fatalf("verify --restore-filter %s: %+v", filter, err)
		}
		if ids := leftOut(t, check.(*VerifyResult).Warnings); len(ids) != 0 && !slices.Equal(ids, want.leftOut) {
			t.Errorf("verify --only one --restore-filter %s warns about %v, want %v", filter, ids, want.leftOut)
		}
	}
}

// settingsIn lists the settings that a run wrote to home, those of no module included.
func settingsIn(home string) (names []string) {
	for _, name := range []string{".claims.json", ".folder.json", ".one.json", ".own.json", ".pointer.json"} {
		if _, err := os.Stat(filepath.Join(home, name)); err == nil {
			names = append(names, name)
		}
	}
	return names
}

// A run writes what --only and --restore-filter both select, and the reserved word brings
// what the file writes itself. The list of entries has the rest too and says that the run
// leaves it. A plan with the same options selects the same. The entry that only claims
// apps.folder is of no module for the filter and goes with the app for --only.
func TestARunWritesWhatOnlyAndTheRestoreFilterBothSelect(t *testing.T) {
	writeFolderCatalogue(t)
	onWindows(t)
	path := writeTempManifest(t, strings.Replace(folderFile, `"restore":[`, `"restore":[
  {"type":"copy","source":"./own.json","target":"~/.own.json"},
  {"type":"copy","source":"./own.json","target":"~/.claims.json","fromModule":"apps.folder"},`, 1))
	putHome(t, filepath.Dir(path), map[string]string{
		"configs/one/s.json": "{}", "configs/folder/s.json": "{}", "configs/pointer/s.json": "{}", "own.json": "{}",
	})
	check := func(what string, rows []RestoreEntryRow, want []string) {
		t.Helper()
		var listed, selected []string
		for _, row := range rows {
			name := filepath.Base(row.Target)
			listed = append(listed, name)
			if row.Selected == nil {
				t.Errorf("%s does not say whether it selects %s", what, name)
			} else if *row.Selected {
				selected = append(selected, name)
			}
		}
		slices.Sort(listed)
		slices.Sort(selected)
		if all := []string{".claims.json", ".folder.json", ".one.json", ".own.json", ".pointer.json"}; !slices.Equal(listed, all) {
			t.Errorf("%s lists %v, want %v", what, listed, all)
		}
		if !slices.Equal(selected, want) {
			t.Errorf("%s selects %v, want %v", what, selected, want)
		}
	}
	for _, c := range []struct {
		only, filter string
		want         []string
	}{
		{"one", "", []string{".one.json"}},
		{"one,folder", "", []string{".folder.json", ".one.json"}},
		{"apps.folder", "", []string{".folder.json"}},
		{"one", "apps.one,apps.folder," + manifestEntriesWord, []string{".claims.json", ".one.json", ".own.json"}},
		{"one,folder", "apps.folder", []string{".folder.json"}},
		{"one,folder", "apps.folder," + manifestEntriesWord, []string{".claims.json", ".folder.json", ".own.json"}},
		{"one", "apps.folder", nil},
		{"one", manifestEntriesWord, []string{".claims.json", ".own.json"}},
		{"desktop.pointer", manifestEntriesWord, []string{".claims.json", ".own.json"}},
		{"", "apps.one", []string{".one.json"}},
		{"", "apps.one," + manifestEntriesWord, []string{".claims.json", ".one.json", ".own.json"}},
	} {
		says := func(what string, warnings []CommandWarning) {
			t.Helper()
			if got, want := slices.Contains(leftOut(t, warnings), ""), c.filter == ""; got != want {
				t.Errorf("%s has the warnings %+v, want one about the own entries: %v", what, warnings, want)
			}
		}
		planned := runTargetPlan(t, PlanFlags{Manifest: path, Only: c.only, RestoreFilter: c.filter})
		what := fmt.Sprintf("plan --only %q --restore-filter %q", c.only, c.filter)
		check(what, planned.RestoreEntries, c.want)
		says(what, planned.Warnings)
		if _, err := RunVerify(VerifyFlags{Manifest: path, Only: c.only, RestoreFilter: c.filter}); err != nil {
			t.Errorf("verify --only %q --restore-filter %q: %+v", c.only, c.filter, err)
		}
		for _, dryRun := range []bool{true, false} {
			what := fmt.Sprintf("apply --only %q --restore-filter %q, dry run %v,", c.only, c.filter, dryRun)
			home := emptyHome(t)
			raw, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, DryRun: dryRun, Only: c.only, RestoreFilter: c.filter})
			if err != nil {
				t.Fatalf("%s: %+v", what, err)
			}
			check(what, raw.(*ApplyResult).RestoreEntries, c.want)
			says(what, raw.(*ApplyResult).Warnings)
			want := c.want
			if dryRun {
				want = nil
			}
			if got := settingsIn(home); !slices.Equal(got, want) {
				t.Errorf("%s wrote %v, want %v", what, got, want)
			}
		}
	}
}

// An ID stands for every row that has it, and so for the settings of each of these rows.
func TestARepeatedIDBringsEachRowAndTheSettingsOfItsModule(t *testing.T) {
	writeFolderCatalogue(t)
	onWindows(t)
	path := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"windows","apps":[
  {"id":"one","refs":{"windows":"Example.Plain"}},{"id":"one","refs":{"windows":"Example.One"}},{"id":"one-more","refs":{"windows":"Example.More"}}],
  "configModules":["apps.one","apps.folder"],"restore":[
  {"type":"copy","source":"./configs/one/s.json","target":"~/.one.json","fromModule":"apps.one"},
  {"type":"copy","source":"./configs/folder/s.json","target":"~/.folder.json","fromModule":"apps.folder"}]}`)
	putHome(t, filepath.Dir(path), map[string]string{"configs/one/s.json": "{}", "configs/folder/s.json": "{}"})
	for _, name := range []string{"plan", "dry run", "apply", "verify"} {
		rows, err := onlyCommands[name](path, "", "one")
		if err != nil {
			t.Fatalf("%s --only one: %+v", name, err)
		}
		var got []string
		for _, row := range rows {
			got = append(got, row.ID+" "+row.Ref)
		}
		if want := []string{"one Example.Plain", "one Example.One"}; !slices.Equal(got, want) {
			t.Errorf("%s --only one lists %q, want %q", name, got, want)
		}
	}
	home := emptyHome(t)
	if _, err := RunApply(ApplyFlags{Manifest: path, EnableRestore: true, Only: "one"}); err != nil {
		t.Fatalf("apply --only one: %+v", err)
	}
	if got := settingsIn(home); !slices.Equal(got, []string{".one.json"}) {
		t.Errorf("apply --only one wrote %v, want only the settings of Example.One", got)
	}
}

// A client compares the hash of a check with that of the plan it showed.
func TestPlanApplyAndVerifyNameTheSameFile(t *testing.T) {
	writeFolderCatalogue(t)
	onWindows(t)
	path := writeFolderFile(t)
	for _, only := range []string{"", "one"} {
		plan := runTargetPlan(t, PlanFlags{Manifest: path, Only: only}).Manifest.Hash
		raw, err := RunVerify(VerifyFlags{Manifest: path, Only: only})
		if err != nil {
			t.Fatalf("verify: %+v", err)
		}
		if got := raw.(*VerifyResult).Manifest.Hash; got == "" || got != plan {
			t.Errorf("verify --only %q sends hash %q, plan sends %q", only, got, plan)
		}
	}
}
