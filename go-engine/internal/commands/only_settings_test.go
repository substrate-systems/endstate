// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// writeSettingsCatalogue writes modules with one settings file each. editor is the
// module of two apps, and nothing but its folder on this computer speaks for stray.
func writeSettingsCatalogue(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	module := func(id, matches, linux string) {
		tier, name, _ := strings.Cut(id, ".")
		writeRepoFile(t, root, "modules/"+tier+"/"+name+"/module.jsonc", fmt.Sprintf(`{"id":%[1]q,"displayName":"Example %[2]s","sensitivity":"none",
  "matches":%[3]s,"verify":[],"restore":[{"type":"copy","source":"./payload/apps/%[2]s/s.json","target":"~/.%[2]s.json"}],
  "capture":{"files":[{"source":"x","dest":"s.json"}]}%[4]s}`, id, name, matches, linux))
	}
	install := func(name string) string {
		return fmt.Sprintf(`,"platforms":{"linux":{"class":"exact","install":{"ref":"%[1]s"},"equivalents":{"apt":["%[1]s"]},
  "restore":[{"type":"copy","source":"./payload/apps/%[1]s/s.json","target":"~/.%[1]s.json"}]}}`, name)
	}
	module("apps.writer", `{"winget":["Example.Writer"]}`, install("writer"))
	module("apps.player", `{"winget":["Example.Player"]}`, install("player"))
	module("apps.editor", `{"winget":["Example.Editor","Example.EditorBeta"]}`, install("editor"))
	module("apps.stray", fmt.Sprintf(`{"pathExists":[%q]}`, t.TempDir()), "")
	module("desktop.clock", fmt.Sprintf(`{"pathExists":[%q]}`, t.TempDir()), "")
	t.Setenv("ENDSTATE_ROOT", root)
}

// leftOut are the modules that the warnings of a run with --only name, sorted, and
// "" for what has no module.
func leftOut(t *testing.T, warnings []CommandWarning) (ids []string) {
	t.Helper()
	for _, w := range warnings {
		if w.Code != WarningOnlySettingsLeftOut {
			continue
		}
		if w.ModuleID != "" && (!strings.Contains(w.Message, "Add "+w.ModuleID+" to --only") || !strings.Contains(w.Message, "Example ")) {
			t.Errorf("the warning does not say how to bring the settings: %+v", w)
		}
		ids = append(ids, w.ModuleID)
	}
	slices.Sort(ids)
	return ids
}

// The invariant of --only for settings: a run writes the files of exactly the modules
// that an app of the selection owns or that the selection names, whatever is on this
// computer. It names each of the others that no app of the file owns.
func TestOnlyBringsExactlyTheSettingsOfTheNamedApps(t *testing.T) {
	writeSettingsCatalogue(t)
	owners := map[string][]string{
		"apps.writer": {"writer"}, "apps.player": {"player"}, "apps.editor": {"ed", "beta"}, "apps.stray": nil, "desktop.clock": nil,
	}
	refs := map[string]string{"writer": "Example.Writer", "ed": "Example.Editor", "beta": "Example.EditorBeta", "other": "Example.Other"}
	random := rand.New(rand.NewSource(7))
	some := func(all []string) (chosen []string) {
		for _, one := range all {
			if random.Intn(2) == 0 {
				chosen = append(chosen, one)
			}
		}
		return chosen
	}
	onFreshLinux(t, func() {
		for round := range 60 {
			apps := some([]string{"writer", "ed", "beta", "other"})
			rows := slices.Clone(apps)
			var fileApps, restores []string
			for _, id := range apps {
				fileApps = append(fileApps, fmt.Sprintf(`{"id":%q,"refs":{"windows":%q}}`, id, refs[id]))
			}
			inventory := ""
			if random.Intn(2) == 0 { // the player is a row of the list of packages
				inventory, rows = `"sourceInventory":{"apt":["player"]},`, append(rows, "player")
			}
			files := map[string]string{"plain.json": "{}"}
			saved := some([]string{"apps.writer", "apps.player", "apps.editor", "apps.stray", "desktop.clock"})
			for _, id := range saved {
				_, name, _ := strings.Cut(id, ".")
				from := fmt.Sprintf(`,"fromModule":%q`, id)
				if strings.HasPrefix(id, "apps.") && random.Intn(3) == 0 {
					from = "" // an older file says it with the path
				}
				files["configs/"+name+"/s.json"] = "{}"
				restores = append(restores, fmt.Sprintf(`{"type":"copy","source":"./configs/%[1]s/s.json","target":"~/.%[1]s.json"%s}`, name, from))
			}
			plain := random.Intn(2) == 0
			if plain { // a person wrote this entry
				restores = append(restores, `{"type":"copy","source":"./plain.json","target":"~/.plain.json"}`)
			}
			path := writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"fixture","apps":[%s],%s"restore":[%s]}`, strings.Join(fileApps, ","), inventory, strings.Join(restores, ",")))
			putHome(t, filepath.Dir(path), files)

			only := append(some(rows), some(saved)...)
			if len(only) == 0 {
				continue
			}
			var want, unnamed []string
			for _, id := range saved {
				_, name, _ := strings.Cut(id, ".")
				owned := func(by []string) bool {
					return slices.ContainsFunc(owners[id], func(app string) bool { return slices.Contains(by, app) })
				}
				if slices.Contains(only, id) || owned(only) {
					want = append(want, "."+name+".json")
				} else if !owned(rows) {
					unnamed = append(unnamed, id)
				}
			}
			if plain {
				unnamed = append(unnamed, "")
			}
			slices.Sort(want)
			slices.Sort(unnamed)

			home := t.TempDir()
			setHome(t, home)
			about := fmt.Sprintf("round %d: apps %v, saved %v, --only %v", round, rows, saved, only)
			ids := strings.Join(only, ",")
			raw, err := RunApply(ApplyFlags{Manifest: path, Only: ids, EnableRestore: true})
			if err != nil {
				t.Fatalf("%s: %+v", about, err)
			}
			var got []string
			for _, name := range []string{"clock", "editor", "plain", "player", "stray", "writer"} {
				if _, err := os.Stat(filepath.Join(home, "."+name+".json")); err == nil {
					got = append(got, "."+name+".json")
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: wrote %v, want %v", about, got, want)
			}
			if got := leftOut(t, raw.(*ApplyResult).Warnings); !slices.Equal(got, unnamed) {
				t.Errorf("%s: apply says that %q were left out, want %q", about, got, unnamed)
			}
			for _, target := range []string{"", "linux"} {
				raw, err := RunPlan(PlanFlags{Manifest: path, Only: ids, Target: target})
				if err != nil {
					t.Fatalf("%s: plan --target %q: %+v", about, target, err)
				}
				if got := leftOut(t, raw.(*PlanResult).Warnings); !slices.Equal(got, unnamed) {
					t.Errorf("%s: plan --target %q says that %q were left out, want %q", about, target, got, unnamed)
				}
			}
			if _, err := RunVerify(VerifyFlags{Manifest: path, Only: ids}); err != nil {
				t.Errorf("%s: verify: %+v", about, err)
			}
		}
	})
}

// A file from another system names the same settings, although they stay behind. A
// module that the file does not hold is no ID of it.
func TestOnlyTakesTheModulesOfTheFile(t *testing.T) {
	writeSettingsCatalogue(t)
	for _, from := range []string{"linux", "windows"} {
		path := writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"fixture","captureOs":%q,"apps":[],"restore":[
  {"type":"copy","source":"./configs/clock/s.json","target":"~/.clock.json","fromModule":"desktop.clock"}]}`, from))
		putHome(t, filepath.Dir(path), map[string]string{"configs/clock/s.json": "{}"})
		onFreshLinux(t, func() {
			for name, run := range onlyCommands {
				if rows, err := run(path, "", "desktop.clock"); err != nil || len(rows) != 0 {
					t.Errorf("%s of a file from %s: rows %+v, error %+v", name, from, rows, err)
				}
				if _, err := run(path, "", "desktop.clock,apps.writer"); err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, "apps.writer") || strings.Contains(err.Message, "desktop.clock") {
					t.Errorf("%s of a file from %s: a module that is not in the file: %+v", name, from, err)
				}
			}
			raw, err := RunPlan(PlanFlags{Manifest: path, Only: "desktop.clock", Target: "linux"})
			if err != nil {
				t.Fatalf("plan --target: %+v", err)
			}
			if m := raw.(*PlanResult).Modules; len(m) != 1 || m[0].ModuleID != "desktop.clock" || len(m[0].AppIDs) != 0 {
				t.Errorf("modules of a file from %s: %+v", from, m)
			}
		})
	}
}

// A module can have its settings in a config set or as a preference only, of an app
// that the file does not list.
func TestOnlyTakesAModuleWithoutRestoreEntries(t *testing.T) {
	mf := &manifest.Manifest{Settings: []manifest.PortableSetting{
		{AppID: "gone", ModuleID: "apps.stray", ID: "tabs"}, {AppID: "gone", ModuleID: "apps.other", ID: "tabs"}}}
	for _, test := range []struct {
		only  string
		saved []string
		want  int
	}{
		{"apps.stray", nil, 1}, {"desktop.clock", []string{"desktop.clock"}, 0},
	} {
		limited, chosen, err := limitToOnly(mf, onlyRequest{ids: test.only, saved: test.saved, whole: map[string]*modules.Module{}})
		if err != nil {
			t.Fatalf("--only %s: %+v", test.only, err)
		}
		if !chosen.modules[test.only] || len(chosen.modules) != 1 || len(limited.Settings) != test.want || test.want == 1 && limited.Settings[0].ModuleID != test.only {
			t.Errorf("--only %s: modules %v, preferences %+v", test.only, chosen.modules, limited.Settings)
		}
	}
	// A preference says whose module it is, also where no name does.
	mine := &manifest.Manifest{Apps: []manifest.App{{ID: "writer"}, {ID: "reader"}}, Settings: []manifest.PortableSetting{{AppID: "writer", ModuleID: "apps.stray", ID: "tabs"}}}
	for id, want := range map[string]bool{"writer": true, "reader": false} {
		if _, chosen, err := limitToOnly(mine, onlyRequest{ids: id, whole: map[string]*modules.Module{}}); err != nil || chosen.modules["apps.stray"] != want {
			t.Errorf("--only %s: modules %v %+v", id, chosen.modules, err)
		}
	}
	// An older file does not say its system. Only Windows lists apps by a name alone.
	listed := &manifest.Manifest{Apps: []manifest.App{{ID: "{key}", DisplayName: "Example Folder 3"}}}
	if _, chosen, err := limitToOnly(listed, onlyRequest{ids: "{key}", whole: map[string]*modules.Module{
		"apps.folder": {ID: "apps.folder", Matches: modules.MatchCriteria{UninstallDisplayName: []string{"^Example Folder"}}}}}); err != nil || !chosen.modules["apps.folder"] {
		t.Errorf("an app that Windows only lists: modules %v %+v", chosen.modules, err)
	}
	sets := &manifest.Manifest{ConfigCaptures: []manifest.ConfigCapture{{ModuleID: "desktop.clock"}, {ModuleID: "desktop.board"}}}
	_, chosen, err := limitToOnly(sets, onlyRequest{ids: "desktop.clock", saved: modulesWithFiles(sets), whole: map[string]*modules.Module{}})
	if err != nil || len(chosen.warnings) != 1 || chosen.warnings[0].ModuleID != "desktop.board" {
		t.Errorf("a config set that is not named: %+v %+v", chosen.warnings, err)
	}
	if _, _, err := limitToOnly(mf, onlyRequest{ids: "desktop.clock", whole: map[string]*modules.Module{}}); err == nil {
		t.Error("--only took a module that the file does not hold")
	}
}

// The homeManager configuration is of the setup's own part: only the reserved word brings
// it into a run with --only, and then whole. No app brings its program alone.
func TestOnlyBringsTheHomeManagerConfigurationWholeOrNotAtAll(t *testing.T) {
	const programs = `"programs":{"bat":{"enable":true},"starship":{"enable":true}}`
	const files, secrets = `"files":{"~/.demorc":"./demorc"}`, `"secrets":[{"name":"token","path":"/example/token"}]`
	for _, home := range []string{
		`{"settings":{` + programs + `}}`, `{"config":"./home.nix"}`, `{"flake":"github:example/home#demo"}`, `{` + secrets + `}`,
		`{"settings":{` + programs + `,` + files + `},` + secrets + `}`,
	} {
		for _, only := range []string{"starship", "starship,bat", "starship,bat,other", "other"} {
			for _, filter := range []string{"", manifestEntriesWord, "apps.other," + manifestEntriesWord} {
				var mf manifest.Manifest
				if err := json.Unmarshal([]byte(`{"apps":[{"id":"starship"},{"id":"bat"},{"id":"other"}],"homeManager":`+home+`}`), &mf); err != nil {
					t.Fatal(err)
				}
				limited, chosen, err := limitToOnly(&mf, onlyRequest{ids: only, filter: filter, goos: "linux"})
				if err != nil {
					t.Fatalf("--only %s: %+v", only, err)
				}
				want := home
				if filter == "" {
					want = "null"
				}
				if got, _ := json.Marshal(limited.HomeManager); string(got) != want {
					t.Errorf("--only %s --restore-filter %q of %s keeps %s, want %s", only, filter, home, got, want)
				}
				if left, _ := json.Marshal(mf.HomeManager); string(left) != home {
					t.Errorf("--only %s of %s changes the file to %s", only, home, left)
				}
				if warned := slices.Equal(leftOut(t, chosen.warnings), []string{""}); warned != (filter == "") || !warned && len(chosen.warnings) > 0 {
					t.Errorf("--only %s --restore-filter %q of %s: warnings %+v", only, filter, home, chosen.warnings)
				}
			}
		}
	}
}
