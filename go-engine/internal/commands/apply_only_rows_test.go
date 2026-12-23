// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// freshNix is a computer on which Nix has nothing yet and installs what it is
// asked for.
type freshNix struct {
	realized []string
	asked    int // calls of Plan
}

func (n *freshNix) Name() string { return "nix" }
func (n *freshNix) Current() (realizer.Set, error) {
	set := realizer.Set{Generation: len(n.realized), Elements: map[string]realizer.Element{}}
	for _, name := range n.realized {
		set.Elements[name] = realizer.Element{Name: name}
	}
	return set, nil
}
func (n *freshNix) Plan(desired []realizer.Installable) (realizer.Diff, error) {
	n.asked++
	var diff realizer.Diff
	for _, in := range desired {
		if slices.Contains(n.realized, in.Ref) {
			diff.Present = append(diff.Present, in)
		} else {
			diff.ToAdd = append(diff.ToAdd, in)
		}
	}
	return diff, nil
}
func (n *freshNix) Realize(add []realizer.Installable) (realizer.Result, error) {
	for _, in := range add {
		n.realized = append(n.realized, in.Ref[strings.LastIndex(in.Ref, "#")+1:])
	}
	after, _ := n.Current()
	return realizer.Result{Advanced: true, FromGeneration: 0, ToGeneration: 1, After: after}, nil
}

// writeRowsCatalogue builds an invented catalogue whose packages meet in every way
// that the catalogue allows: one module for several packages, several modules for one
// package, a package that is an app of the file too, and two rows with one ID.
func writeRowsCatalogue(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	module := func(id, winget, linux string) {
		windows := ""
		if !strings.Contains(winget, ",") && winget != "" {
			windows = `,"windows":{"class":"exact","install":{"driver":"winget","ref":` + winget + `}}`
		}
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%[1]s","displayName":"Module %[1]s","sensitivity":"none",
  "matches":{"winget":[%[2]s]},"verify":[],"restore":[],"capture":{"files":[]},"platforms":{"linux":{%[3]s}%[4]s}}`, id, winget, linux, windows))
	}
	module("alpha", `"Example.Alpha"`, `"class":"exact","install":{"ref":"alpha"},"equivalents":{"apt":["alpha","alpha-data"],"dnf":["alpha"]}`)
	module("beta", `"Example.BetaOne","Example.BetaTwo"`, `"class":"exact","install":{"ref":"shared"},"equivalents":{"apt":["beta"]}`)
	module("gamma", `"Example.Gamma"`, `"class":"exact","install":{"ref":"shared"},"equivalents":{"apt":["gamma"]}`)
	module("delta", `"Example.Delta"`, `"class":"lossy","note":"Loses the skins.","install":{"ref":"delta"},"equivalents":{"apt":["delta","delta-extra"]}`)
	module("free", `"Example.Free"`, `"class":"exact","install":{"ref":"free","requiresUnfree":true},"equivalents":{"apt":["free"]}`)
	module("flat", `"Example.Flat"`, `"class":"exact","install":{"driver":"flatpak","ref":"org.example.Flat"},"equivalents":{"apt":["flat"]}`)
	module("never", `"Example.Never"`, `"class":"unsupported","note":"It has no Linux version.","equivalents":{"apt":["never"]}`)
	// Two modules without a package, one for each lane of the file.
	for _, id := range []string{"folder", "folder-two"} {
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"moduleSchemaVersion":3,"id":"apps.%[1]s","displayName":"Module %[1]s","sensitivity":"none",
  "platforms":{"linux":{"realization":"endstate-restore","matches":{"pathExists":["${home}/.%[1]s"]}}}}`, id))
	}
	writeRepoFile(t, root, "catalog/packages/tool.jsonc", `{"schemaVersion":1,"id":"tool","displayName":"Tool","nix":{"attribute":"tool"},"aliases":{"debian":["tool"],"rpm":["tool"]}}`)
	// The same package as the module alpha, and an ID that an app of the file has too.
	writeRepoFile(t, root, "catalog/packages/alpha-again.jsonc", `{"schemaVersion":1,"id":"alpha-again","displayName":"Alpha Again","nix":{"attribute":"alpha"},"aliases":{"debian":["alpha-again"]}}`)
	writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"alternatives":[
  {"id":"sketch","name":"Sketch","platform":"linux","from":["apt:draw","apt:paint","winget:Example.Never"],"install":{"ref":"sketch"},"note":"Draws only."}],
  "leftBehind":[{"platform":"linux","from":["apt:service"],"note":"Not installed. Install it yourself."}]}`)
	t.Setenv("ENDSTATE_ROOT", root)
}

// onlyRow is what every command says about a row.
type onlyRow struct {
	ID, Driver, Ref, Status, Reason string
	Mapping                         *PlatformMapping
}

func applyRows(r *ApplyResult) (rows []onlyRow) {
	for _, a := range r.Actions {
		row := onlyRow{a.ID, a.Driver, "", a.Status, a.Reason, a.Mapping}
		if a.Ref != nil {
			row.Ref = *a.Ref
		}
		rows = append(rows, row)
	}
	return rows
}

// onlyCommands runs each command that takes --only.
var onlyCommands = map[string]func(path, choices, only string) ([]onlyRow, *envelope.Error){
	"plan": func(path, choices, only string) (rows []onlyRow, _ *envelope.Error) {
		raw, err := RunPlan(PlanFlags{Manifest: path, Choices: choices, Only: only})
		if err != nil {
			return nil, err
		}
		for _, a := range raw.(*PlanResult).Actions {
			rows = append(rows, onlyRow{a.ID, a.Driver, a.Ref, a.CurrentStatus + "/" + a.PlannedAction, a.Reason, a.Mapping})
		}
		return rows, nil
	},
	"plan --target": func(path, choices, only string) (rows []onlyRow, _ *envelope.Error) {
		raw, err := RunPlan(PlanFlags{Manifest: path, Choices: choices, Only: only, Target: "linux"})
		if err != nil {
			return nil, err
		}
		for _, a := range raw.(*PlanResult).Actions {
			rows = append(rows, onlyRow{a.ID, a.Driver, a.Ref, a.CurrentStatus + "/" + a.PlannedAction, a.Reason, a.Mapping})
		}
		return rows, nil
	},
	"dry run": func(path, choices, only string) ([]onlyRow, *envelope.Error) {
		raw, err := RunApply(ApplyFlags{Manifest: path, Choices: choices, Only: only, DryRun: true})
		if err != nil {
			return nil, err
		}
		return applyRows(raw.(*ApplyResult)), nil
	},
	"apply": func(path, choices, only string) ([]onlyRow, *envelope.Error) {
		raw, err := RunApply(ApplyFlags{Manifest: path, Choices: choices, Only: only})
		if err != nil {
			return nil, err
		}
		return applyRows(raw.(*ApplyResult)), nil
	},
	"verify": func(path, choices, only string) (rows []onlyRow, _ *envelope.Error) {
		raw, err := RunVerify(VerifyFlags{Manifest: path, Choices: choices, Only: only})
		if err != nil {
			return nil, err
		}
		for _, v := range raw.(*VerifyResult).Results {
			rows = append(rows, onlyRow{v.ID, v.Driver, v.Ref, v.Status, v.Reason, v.Mapping})
		}
		return rows, nil
	},
}

// onFreshLinux runs body on a Linux computer with Nix and Flatpak and nothing installed.
func onFreshLinux(t *testing.T, body func()) {
	t.Helper()
	placeOnHostOS(t, "linux")
	flatpak, nix := newFlatpakDriverFn, newRealizerFn
	packages, goos := newHostPackagesFn, captureGOOSFn
	captureGOOSFn = func() string { return "linux" }
	newHostPackagesFn = func() hostPackages { return fakeHostPackages{manager: distro.APT} }
	newRealizerFn = func() (realizer.Realizer, error) { return &freshNix{}, nil }
	newFlatpakDriverFn = func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }
	t.Cleanup(func() {
		newFlatpakDriverFn, newRealizerFn, newHostPackagesFn, captureGOOSFn = flatpak, nix, packages, goos
	})
	body()
}

// setHome makes home the folder of the person on every system that runs the tests.
func setHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
}

// The invariant of --only: the rows of a run with --only are the rows with these IDs
// of a run without it, with the same package, state, reason and mapping. A row that
// shared its package with a row that is not chosen carries the package itself.
func TestOnlyDoesExactlyTheseRows(t *testing.T) {
	writeRowsCatalogue(t)
	apps := []string{
		`{"id":"alpha","refs":{"windows":"Example.Alpha"}}`, `{"id":"b1","refs":{"windows":"Example.BetaOne"}}`,
		`{"id":"b2","refs":{"windows":"Example.BetaTwo"}}`, `{"id":"b3","refs":{"windows":"Example.BetaTwo"}}`,
		`{"id":"gamma","refs":{"windows":"Example.Gamma"}}`, `{"id":"delta","refs":{"windows":"Example.Delta"}}`,
		`{"id":"free","refs":{"windows":"Example.Free"}}`, `{"id":"flat","refs":{"windows":"Example.Flat"}}`,
		`{"id":"never","refs":{"windows":"Example.Never"}}`, `{"id":"direct","refs":{"linux":"shared"}}`,
		`{"id":"tool","refs":{"linux":"other-tool"}}`, `{"id":"nameless","displayName":"Example Nameless"}`,
		`{"id":"alpha-again","refs":{"linux":"plain"}}`,
	}
	packages := []string{"alpha", "alpha-data", "alpha-again", "beta", "gamma", "delta", "delta-extra", "free", "flat", "never", "tool", "draw", "paint", "service", "unknown"}
	choices := []string{
		`"apt:delta-extra":{"allowLossy":true}`, `"winget:Example.Delta":{"allowLossy":true}`, `"apt:free":{"allowUnfree":true}`,
		`"apt:draw":{"alternative":"sketch"}`, `"apt:paint":{"alternative":"sketch"}`, `"apt:gamma":{"skip":true}`,
		`"winget:Example.Alpha":{"skip":true}`, `"winget:Example.Never":{"alternative":"sketch"}`,
	}
	pick := func(r *rand.Rand, all []string, chance float64) (some []string) {
		for _, one := range all {
			if r.Float64() < chance {
				some = append(some, one)
			}
		}
		return some
	}
	shared, fromList := 0, 0
	onFreshLinux(t, func() {
		for seed := int64(0); seed < 60; seed++ {
			r := rand.New(rand.NewSource(seed))
			some := pick(r, apps, 0.4)
			r.Shuffle(len(some), func(i, j int) { some[i], some[j] = some[j], some[i] })
			list, _ := json.Marshal(map[string][]string{"apt": pick(r, packages, 0.5), "dnf": pick(r, []string{"alpha", "tool"}, 0.3)})
			folders, _ := json.Marshal(pick(r, []string{"apps.folder", "apps.alpha", "apps.folder-two"}, 0.4))
			path := writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"fixture","captureOs":"linux","apps":[%s],"sourceInventory":%s,"configModules":%s}`, strings.Join(some, ","), list, folders))
			choice := writeTempManifest(t, fmt.Sprintf(`{"version":1,"target":"linux","apps":{%s}}`, strings.Join(pick(r, choices, 0.4), ",")))
			var listed []string
			for name, run := range onlyCommands {
				setHome(t, t.TempDir())
				whole, err := run(path, choice, "")
				if err != nil {
					t.Fatalf("run %d, %s: %+v", seed, name, err)
				}
				var ids []string
				for _, row := range whole {
					ids = append(ids, row.ID)
				}
				if slices.Sort(ids); listed == nil {
					listed = ids
				} else if !slices.Equal(listed, ids) {
					t.Errorf("run %d: %s lists %v, another command %v", seed, name, ids, listed)
				}
				for _, one := range rowSubsets(r, whole) {
					setHome(t, t.TempDir())
					got, err := run(path, choice, strings.Join(one, ","))
					if err != nil {
						t.Errorf("run %d, %s --only %v: %+v", seed, name, one, err)
						continue
					}
					var want []onlyRow
					for _, row := range whole {
						if slices.Contains(one, row.ID) {
							want = append(want, row)
						}
					}
					if problem := sameRows(got, want, one); problem != "" {
						t.Errorf("run %d, %s --only %v: %s\napps %v\nlist %s\nchoices %s", seed, name, one, problem, some, list, choice)
					}
				}
				for _, row := range whole {
					if row.Reason == modules.ReasonDuplicatePackage {
						shared++
					}
					if row.Mapping != nil && strings.HasPrefix(row.Mapping.SourceID, "apt:") {
						fromList++
					}
				}
			}
			if t.Failed() {
				return
			}
		}
	})
	if shared < 20 || fromList < 100 {
		t.Fatalf("the profiles do not meet the hard cases: %d shared packages, %d rows from the list", shared, fromList)
	}
}

// rowSubsets are some of the ID sets of rows: each one alone, and random ones.
func rowSubsets(r *rand.Rand, rows []onlyRow) (sets [][]string) {
	var ids []string
	for _, row := range rows {
		if !slices.Contains(ids, row.ID) {
			ids = append(ids, row.ID)
			sets = append(sets, []string{row.ID})
		}
	}
	for range 4 {
		var some []string
		for _, id := range ids {
			if r.Intn(2) == 0 {
				some = append(some, id)
			}
		}
		if len(some) > 0 {
			sets = append(sets, some)
		}
	}
	return sets
}

// sameRows says how got differs from want, in any order. A row in want that shares the
// package of a row outside only must instead carry it, or share it with a row in only.
func sameRows(got, want []onlyRow, only []string) string {
	left := slices.Clone(got)
	for _, w := range want {
		i := slices.IndexFunc(left, func(g onlyRow) bool {
			if g.ID != w.ID {
				return false
			}
			if w.Reason == modules.ReasonDuplicatePackage && !slices.Contains(only, w.Mapping.CarriedBy) {
				return g.Mapping != nil && (g.Mapping.CarriedBy == "" || slices.Contains(only, g.Mapping.CarriedBy)) && g.Reason != modules.UnsupportedOnReason("linux")
			}
			return reflect.DeepEqual(g, w)
		})
		if i < 0 {
			return fmt.Sprintf("no row like %s\ngot %s", rowText(w), rowText(left...))
		}
		left = slices.Delete(left, i, i+1)
	}
	if len(left) > 0 {
		return "more rows: " + rowText(left...)
	}
	return ""
}

func rowText(rows ...onlyRow) string {
	raw, _ := json.Marshal(rows)
	return string(raw)
}

// The settings of a run with --only are those of the rows it names, also when a row
// comes from the list of distribution packages.
func TestOnlyBringsTheSettingsOfAPackageFromTheList(t *testing.T) {
	root := t.TempDir()
	module := func(id string) {
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"id":"apps.%[1]s","displayName":"Module %[1]s","sensitivity":"none",
  "matches":{"winget":["Example.%[1]s"]},"verify":[],"restore":[],"capture":{"files":[]},
  "platforms":{"linux":{"class":"exact","install":{"ref":"%[1]s"},"equivalents":{"apt":["%[1]s"]},
  "restore":[{"type":"copy","source":"./payload/apps/%[1]s/s.json","target":"~/.%[1]s.json"}]}},
  "portableSettings":{"tabs":{"type":"boolean","targets":{"linux":{"format":"jsonc","file":".config/%[1]s/s.json","key":"tabs"}}}}}`, id))
	}
	module("writer")
	module("player")
	module("reader") // its preferences are not in the file
	// The path of this one is on the computer, and it is of no app in the file.
	here := t.TempDir()
	writeRepoFile(t, root, "modules/apps/stranger/module.jsonc", fmt.Sprintf(`{"id":"apps.stranger","displayName":"Module stranger","sensitivity":"none",
  "matches":{"pathExists":[%q]},"verify":[],"restore":[],"capture":{"files":[{"source":"x","dest":"y"}]}}`, here))
	t.Setenv("ENDSTATE_ROOT", root)
	path := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"linux","apps":[{"id":"other","refs":{"linux":"other"}}],
  "sourceInventory":{"apt":["writer","player","reader"]},"restore":[
  {"type":"copy","source":"./configs/writer/s.json","target":"~/.writer.json","fromModule":"apps.writer"},
  {"type":"copy","source":"./configs/player/s.json","target":"~/.player.json","fromModule":"apps.player"},
  {"type":"copy","source":"./configs/reader/s.json","target":"~/.reader.json","fromModule":"apps.reader"},
  {"type":"copy","source":"./configs/stranger/s.json","target":"~/.stranger.json","fromModule":"apps.stranger"}],"settings":[
  {"appId":"writer","moduleId":"apps.writer","id":"tabs","sourceOs":"linux","value":true},
  {"appId":"player","moduleId":"apps.player","id":"tabs","sourceOs":"linux","value":true}]}`)
	putHome(t, filepath.Dir(path), map[string]string{"configs/writer/s.json": "{}", "configs/player/s.json": "{}", "configs/reader/s.json": "{}", "configs/stranger/s.json": "{}"})
	onFreshLinux(t, func() {
		for only, want := range map[string][]string{"writer": {".writer.json"}, "other": nil, "reader": {".reader.json"}, "other,player,writer": {".player.json", ".writer.json"}} {
			home := t.TempDir()
			setHome(t, home)
			raw, err := RunApply(ApplyFlags{Manifest: path, Only: only, EnableRestore: true})
			if err != nil {
				t.Fatalf("apply --only %s: %+v", only, err)
			}
			var files, preferences []string
			for _, name := range []string{"player", "reader", "stranger", "writer"} {
				if _, err := os.Stat(filepath.Join(home, "."+name+".json")); err == nil {
					files = append(files, "."+name+".json")
				}
				if _, err := os.Stat(filepath.Join(home, ".config", name, "s.json")); err == nil {
					preferences = append(preferences, name)
				}
			}
			if !slices.Equal(files, want) {
				t.Errorf("--only %s wrote the files %v, want %v", only, files, want)
			}
			var settings []string
			for _, s := range raw.(*ApplyResult).Settings {
				if s.Status == "applied" && slices.Contains(strings.Split(only, ","), s.AppID) {
					settings = append(settings, s.AppID)
				} else {
					t.Errorf("--only %s: setting %+v", only, s)
				}
			}
			slices.Sort(settings)
			if !slices.Equal(settings, preferences) || slices.Contains(preferences, "writer") != strings.Contains(only, "writer") {
				t.Errorf("--only %s: settings %v, written %v", only, settings, preferences)
			}
		}
		planned, err := RunPlan(PlanFlags{Manifest: path, Only: "other,player"})
		if err != nil {
			t.Fatalf("plan: %+v", err)
		}
		if s := planned.(*PlanResult).Settings; len(s) != 1 || s[0].AppID != "player" {
			t.Errorf("settings of the plan: %+v", s)
		}
		away, err := RunPlan(PlanFlags{Manifest: path, Only: "other,player", Target: "linux"})
		if err != nil {
			t.Fatalf("plan --target: %+v", err)
		}
		if r := away.(*PlanResult); len(r.Settings) != 1 || r.Settings[0].AppID != "player" || len(r.Modules) != 1 || r.Modules[0].ModuleID != "apps.player" {
			t.Errorf("plan --target: settings %+v, modules %+v", r.Settings, r.Modules)
		}
	})
}

// A row that waits for its twin names it, so that an app can show the two as one.
func TestARowNamesTheOneThatCarriesItsPackage(t *testing.T) {
	writeRowsCatalogue(t)
	path := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"b1","refs":{"windows":"Example.BetaOne"}},{"id":"b2","refs":{"windows":"Example.BetaTwo"}}]}`)
	onFreshLinux(t, func() {
		for only, want := range map[string][]string{"": {"", "b1"}, "b1,b2": {"", "b1"}, "b2": {""}} {
			rows, err := onlyCommands["plan"](path, "", only)
			if err != nil {
				t.Fatalf("--only %q: %+v", only, err)
			}
			var got []string
			for _, row := range rows {
				got = append(got, row.Mapping.CarriedBy)
			}
			if !slices.Equal(got, want) {
				t.Errorf("--only %q: carried by %q, want %q", only, got, want)
			}
		}
	})
}

func TestOnlyRefusesWhatIsNoRow(t *testing.T) {
	writeRowsCatalogue(t)
	path := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[{"id":"direct","refs":{"linux":"shared"}}],"sourceInventory":{"apt":["alpha","unknown","beta"]}}`)
	onFreshLinux(t, func() {
		for name, run := range onlyCommands {
			// The package apt:unknown has no row, and beta is the package of the app direct.
			for only, named := range map[string]string{"alpha,apt:unknown": "apt:unknown", "beta": "beta", "apt:alpha": "apt:alpha", " , ": "at least one"} {
				_, err := run(path, "", only)
				if err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, named) || strings.Contains(err.Message, "alpha,") {
					t.Errorf("%s --only %q: %+v", name, only, err)
				}
			}
		}
		// Without the catalogue nobody can say which rows the list has.
		t.Setenv("ENDSTATE_ROOT", t.TempDir())
		for name, run := range onlyCommands {
			if _, err := run(path, "", "alpha"); err == nil || err.Code != envelope.ErrModuleCatalogUnavailable {
				t.Errorf("%s without a catalogue: %+v", name, err)
			}
			if name == "plan --target" {
				continue // it always needs the catalogue
			}
			if rows, err := run(path, "", "direct"); err != nil || len(rows) != 1 || rows[0].ID != "direct" {
				t.Errorf("%s --only direct without a catalogue: %+v %+v", name, rows, err)
			}
		}
	})
}
