// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
)

// oldForms writes a file of the catalogue's settings in each form that a release has
// written without the system of the save. Of three modules, one has only a Windows path,
// one only a path in the home folder, and one has both.
func oldForms(t *testing.T, catalog map[string]*modules.Module) map[string]string {
	t.Helper()
	type object = map[string]any
	var ids []string
	var unnamed, named, inLanes, lanes []object
	files := map[string]string{}
	for i, id := range slices.Sorted(maps.Keys(catalog)) {
		tier, name, _ := strings.Cut(id, ".")
		if tier != "apps" { // a file of that time has no other settings
			continue
		}
		ids = append(ids, id)
		targets := [][]string{{`%APPDATA%\` + name + `\s.json`}, {"~/." + name + ".json"}, {`%APPDATA%\` + name + `\s.json`, "~/." + name + ".json"}}[i%3]
		for _, target := range targets {
			entry := object{"type": "copy", "source": "./configs/" + name + "/s.json", "target": target}
			unnamed = append(unnamed, maps.Clone(entry))
			entry["fromModule"] = id
			named = append(named, maps.Clone(entry))
			entry["legacyCaptureId"] = bundle.LegacyCaptureID(id)
			inLanes = append(inLanes, entry)
		}
		lanes = append(lanes, object{"captureId": bundle.LegacyCaptureID(id), "moduleId": id, "moduleSchemaVersion": 1, "payloadRoot": "configs/" + name})
		files["configs/"+name+"/s.json"] = "{}"
	}
	// A file of version 2 holds at least one config set. This one is of no shipped module.
	generations := filepath.Join("..", "..", "testdata", "config-generations", "bundles", "generation-v2")
	raw, err := os.ReadFile(filepath.Join(generations, "manifest.jsonc"))
	var sets struct {
		ConfigCaptures json.RawMessage `json:"configCaptures"`
	}
	if err == nil {
		err = json.Unmarshal(manifest.StripJsoncComments(raw), &sets)
	}
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for form, file := range map[string]object{
		"no module":            {"version": 1, "restore": unnamed},
		"modules in one list":  {"version": 1, "restore": unnamed, "configModules": ids},
		"module in each entry": {"version": 1, "restore": named, "configModules": ids},
		"lanes":                {"version": 2, "restore": inLanes, "configModules": ids, "legacyConfigLanes": lanes, "configCaptures": sets.ConfigCaptures},
	} {
		file["name"], file["apps"] = "fixture", []object{}
		raw, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		paths[form] = writeTempManifest(t, string(raw))
		putHome(t, filepath.Dir(paths[form]), files)
		if err := os.CopyFS(filepath.Join(filepath.Dir(paths[form]), "configs"), os.DirFS(filepath.Join(generations, "configs"))); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

var savedFolder = regexp.MustCompile(`"source":"[^"]*configs/([^/"]+)/`)

// restoreModulesAvailable has exactly the modules of which the run restores something on
// this system, for a save of every version, and a warning names each other module.
func TestRestoreModulesAvailableAreThoseThatCanActHere(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			newComputer(t, goos)
			was := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = was })
			captureGOOSFn = func() string { return goos }
			catalog := useWholeCatalogue(t)
			for form, path := range oldForms(t, catalog) {
				t.Run(form, func(t *testing.T) { listsWhatActs(t, path, catalog) })
			}
		})
	}
}

func listsWhatActs(t *testing.T, path string, catalog map[string]*modules.Module) {
	t.Helper()
	var result *ApplyResult
	events := captureStderr(t, func() {
		raw, err := RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, Events: "jsonl"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		result = raw.(*ApplyResult)
	})
	acts, listed := map[string]bool{}, map[string]bool{}
	events = strings.ReplaceAll(events, `\\`, "/") // the paths on Windows, in JSON
	for _, m := range savedFolder.FindAllStringSubmatch(events, -1) {
		acts["apps."+m[1]] = true
	}
	if result.ConfigResultFields != nil {
		for _, r := range result.ConfigResolutions {
			if r.Reason != nil && *r.Reason == planner.ReasonTargetNotDetected {
				acts[r.ModuleID] = true // it waits for its app, and its row says so
			}
		}
	}
	if len(acts) == 0 {
		t.Fatalf("no entry acts: %.600s", events)
	}
	for _, m := range result.RestoreModulesAvailable {
		listed[m.ID] = true
	}
	said := ""
	for _, w := range result.Warnings {
		said += " " + strings.ReplaceAll(w.Message, ",", " ") + " "
	}
	wrong := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		switch {
		case !strings.HasPrefix(id, "apps."):
		case acts[id] && !listed[id]:
			wrong["restored and not listed"] = append(wrong["restored and not listed"], id)
		case !acts[id] && listed[id]:
			wrong["listed and not restored"] = append(wrong["listed and not restored"], id)
		case !acts[id] && !strings.Contains(said, " "+id+" "):
			wrong["left out without a word"] = append(wrong["left out without a word"], id)
		case listed[id] && strings.Contains(said, " "+id+" "):
			wrong["listed and said to stay out"] = append(wrong["listed and said to stay out"], id)
		}
	}
	for what, ids := range wrong {
		t.Errorf("%s: %d modules, like %q; %d are restored", what, len(ids), ids[:min(len(ids), 3)], len(acts))
	}
}

// An old save with the settings of one program offers them where they can come back.
func TestRestoreModulesAvailableOfOneOldSave(t *testing.T) {
	entry := func(source, target string) string {
		return fmt.Sprintf(`{"type": "copy", "source": %q, "target": %q}`, source, target)
	}
	windows := entry("./configs/poetry/config.toml", `%APPDATA%\pypoetry\config.toml`)
	home := entry("./configs/poetry/config.toml", "~/.config/pypoetry/config.toml")
	stranger := entry("./elsewhere/notes.txt", "~/notes.txt")
	for _, c := range []struct {
		what, entries, goos string
		listed              bool
	}{
		{"a Windows path", windows, "windows", true},
		{"a Windows path", windows, "linux", false},
		{"a Windows path", windows, "darwin", false},
		{"a path in the home folder", home, "linux", true},
		{"a path in the home folder", home, "darwin", true},
		{"a Windows path beside an entry of no module", windows + "," + stranger, "linux", false},
	} {
		t.Run(c.what+" on "+c.goos, func(t *testing.T) {
			newComputer(t, c.goos)
			was := captureGOOSFn
			t.Cleanup(func() { captureGOOSFn = was })
			captureGOOSFn = func() string { return c.goos }
			useWholeCatalogue(t)
			raw, err := RunApply(ApplyFlags{DryRun: true, EnableRestore: true, Manifest: writeTempManifest(t,
				`{"version": 1, "name": "fixture", "apps": [], "configModules": ["apps.poetry"], "restore": [`+c.entries+`]}`)})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			result := raw.(*ApplyResult)
			listed := slices.ContainsFunc(result.RestoreModulesAvailable, func(m RestoreModuleRef) bool { return m.ID == "apps.poetry" })
			named := slices.ContainsFunc(result.Warnings, func(w CommandWarning) bool { return strings.Contains(w.Message, "Settings of apps.poetry have") })
			if listed != c.listed || named == c.listed {
				t.Errorf("listed: %v, named in a warning: %v; %+v %+v", listed, named, result.RestoreModulesAvailable, result.Warnings)
			}
		})
	}
}
