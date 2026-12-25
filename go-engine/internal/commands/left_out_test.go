// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"iter"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// rowKeys names each list of rows and what identifies a row of it.
var rowKeys = map[string][]string{
	"actions": {"id"}, "settings": {"appId", "moduleId", "id"}, "configResolutions": {"captureId"},
	"restoreEntries": {"type", "target", "source", "key", "valueName", "captureId", "module", "claimedModule"},
}

// pairReasons are the reasons that a row has because of another row of the run.
var pairReasons = []string{"duplicate_package", "conflicting_handlers", "target_collision"}

// saysLeftOut are the reasons of a row that a run leaves alone only because its options
// leave out the row, or the app that it belongs to.
var saysLeftOut = []string{"restore_filtered", "restore_not_enabled", "restore_disabled", "setting_owner_unavailable", "target_not_detected"}

// stageName is the part of a path that differs from run to run.
var stageName = regexp.MustCompile(`\.endstate-stage-\d+|generated-\d+`)

// listAnswer is one answer of plan or of a dry run, taken apart.
type listAnswer struct {
	rows   map[string][]map[string]any
	rest   map[string]any // everything but the rows
	events []map[string]any
	err    *envelope.Error
}

func (a listAnswer) keys(list string) []string {
	seen, keys := map[string]int{}, []string{}
	for _, row := range a.rows[list] {
		var key []any
		for _, name := range rowKeys[list] {
			key = append(key, row[name])
		}
		text := fmt.Sprint(key...)
		seen[text]++
		keys = append(keys, fmt.Sprint(text, " #", seen[text]))
	}
	return keys
}

func (a listAnswer) byKey(list string) map[string]map[string]any {
	rows := map[string]map[string]any{}
	for i, key := range a.keys(list) {
		rows[key] = a.rows[list][i]
	}
	return rows
}

func allOf(some ...map[string]any) iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for _, one := range some {
			for key, value := range one {
				if !yield(key, value) {
					return
				}
			}
		}
	}
}

func without(row map[string]any, names ...string) map[string]any {
	row = maps.Clone(row)
	for _, name := range names {
		delete(row, name)
	}
	return row
}

// leftOutCommand is plan, or a dry run with or without a restore.
type leftOutCommand struct {
	name  string
	whole int // the command that has the reasons of the whole setup
	run   func(path, only, filter string, show bool) (any, *envelope.Error)
}

func leftOutCommands() []leftOutCommand {
	dryRun := func(restore bool) func(path, only, filter string, show bool) (any, *envelope.Error) {
		return func(path, only, filter string, show bool) (any, *envelope.Error) {
			return RunApply(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: restore, NoBootstrap: true, Events: "jsonl", Only: only, RestoreFilter: filter, ShowLeftOut: show})
		}
	}
	plan := func(target string) func(path, only, filter string, show bool) (any, *envelope.Error) {
		return func(path, only, filter string, show bool) (any, *envelope.Error) {
			return RunPlan(PlanFlags{Manifest: path, Target: target, Events: "jsonl", Only: only, RestoreFilter: filter, ShowLeftOut: show})
		}
	}
	return []leftOutCommand{
		{"plan", 0, plan("")},
		{"apply --dry-run --enable-restore", 1, dryRun(true)},
		{"apply --dry-run", 1, dryRun(false)},
		{"plan --target linux", 3, plan("linux")},
		{"plan --target windows", 4, plan("windows")},
	}
}

func (c leftOutCommand) answer(t *testing.T, path, only, filter string, show bool) (a listAnswer) {
	t.Helper()
	var stream bytes.Buffer
	defer events.ActivateDefaultWriter(&stream)()
	data, err := c.run(path, only, filter, show)
	a.err = err
	raw, marshalErr := json.Marshal(data)
	raw = stageName.ReplaceAll(raw, nil)
	if marshalErr == nil {
		marshalErr = json.Unmarshal(raw, &a.rest)
	}
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	a.rows = map[string][]map[string]any{}
	for list := range rowKeys {
		some, _ := a.rest[list].([]any)
		for _, row := range some {
			a.rows[list] = append(a.rows[list], row.(map[string]any))
		}
		delete(a.rest, list)
	}
	for _, line := range strings.Split(strings.TrimSpace(stageName.ReplaceAllString(stream.String(), "")), "\n") {
		var event map[string]any
		if line != "" && json.Unmarshal([]byte(line), &event) == nil {
			a.events = append(a.events, without(event, "runId", "timestamp"))
		}
	}
	return a
}

// checkLeftOut holds --show-left-out to its promises, for one file and all the lists:
// the chosen rows are those of the command without the option, field by field; everything
// but the rows is as without it; and the other rows are there for every list, in one
// order, with the values that they have when the whole setup is chosen.
// It returns what it saw of the rows that are left out: list, status and reason.
func checkLeftOut(t *testing.T, path string, commands []leftOutCommand, lists [][2]string) (seen []string) {
	t.Helper()
	winget := &sourcesDriver{}
	if d, err := newDriverFn(); err == nil {
		if of, ok := d.(*sourcesDriver); ok {
			winget = of
		}
	}
	file := idsOfFile(t, path)
	alls := map[int]listAnswer{}
	for _, command := range commands {
		all, done := alls[command.whole]
		if !done {
			all = commands[command.whole].answer(t, path, "", "", false)
			alls[command.whole] = all
		}
		restores := command.name != "apply --dry-run"
		order := map[string][]string{}
		for _, list := range append([][2]string{{NoIDs, NoIDs}, {"", ""}}, lists...) {
			only, filter := list[0], list[1]
			if strings.HasPrefix(command.name, "plan --target") {
				filter = "" // which entries it selects is known only on the other computer
			}
			winget.asked = map[string][]string{}
			at := fmt.Sprintf("%s --only %.90q --restore-filter %q", command.name, only, filter)
			got := command.answer(t, path, only, filter, true)
			if all.err != nil && len(all.rest) == 0 {
				if got.err == nil || got.err.Code != all.err.Code {
					t.Errorf("%s: %+v, but the whole setup fails with %+v", at, got.err, all.err)
				}
				continue
			}
			var apps []string
			for _, row := range got.rows["actions"] {
				if id, _ := row["id"].(string); slices.Contains(file, id) || len(apps) < len(file) {
					apps = append(apps, id)
				}
				if ref, _ := row["ref"].(string); row["selected"] == false && row["source"] == "msstore" && slices.Contains(winget.asked["msstore"], ref) {
					t.Errorf("%s: asked the other source for %s, which nobody chose", at, ref)
				}
			}
			if len(got.rest) > 0 && !slices.Equal(apps, file) {
				t.Errorf("%s: the apps are\n%q, want them first and in the order of the file\n%q", at, apps, file)
			}
			// Without the option an empty list is an error, so there is nothing to compare with.
			run, empty := got, only == NoIDs || filter == NoIDs
			if !empty {
				run = command.answer(t, path, only, filter, false)
				if !reflect.DeepEqual(got.err, run.err) {
					t.Errorf("%s: the option changes the error from %+v to %+v", at, run.err, got.err)
				}
				for _, field := range slices.Sorted(maps.Keys(maps.Collect(allOf(run.rest, got.rest)))) {
					if !reflect.DeepEqual(got.rest[field], run.rest[field]) {
						t.Errorf("%s: the option changes %s from\n%v\nto\n%v", at, field, run.rest[field], got.rest[field])
					}
				}
				if !reflect.DeepEqual(got.events, run.events) {
					t.Errorf("%s: the option changes the events from\n%v\nto\n%v", at, run.events, got.events)
				}
				if run.err != nil && len(run.rest) == 0 {
					continue
				}
			} else if got.err != nil {
				t.Errorf("%s: %+v", at, got.err)
				continue
			}
			for name := range rowKeys {
				keys, mine, whole := got.keys(name), run.byKey(name), all.byKey(name)
				if order[name] == nil {
					order[name] = keys
				}
				if !slices.Equal(keys, order[name]) {
					t.Errorf("%s: %s are\n%q, want the rows of every list\n%q", at, name, keys, order[name])
				}
				if name != "configResolutions" || strings.HasPrefix(command.name, "apply") {
					if len(keys) != len(whole) {
						t.Errorf("%s: %d %s, but the setup has %d", at, len(keys), name, len(whole))
					}
				}
				selected := map[string]bool{}
				for i, row := range got.rows[name] {
					key, chosen := keys[i], row["selected"] == true
					if _, said := row["selected"].(bool); !said {
						t.Errorf("%s: %s %s does not say whether it is selected", at, name, key)
					}
					selected[key] = chosen
					if !chosen {
						seen = append(seen, fmt.Sprint(name, " ", cmp.Or(row["status"], row["currentStatus"]), " ", row["reason"]))
					}
					plain, there := without(row, "selected"), whole[key]
					switch {
					case name == "restoreEntries":
						want, listed := mine[key]
						if !listed || !reflect.DeepEqual(plain, without(want, "selected")) || !empty && chosen != (restores && want["selected"] != false) {
							t.Errorf("%s: %s has\n%v\nand without the option\n%v", at, name, row, want)
						}
					case chosen:
						if want := mine[key]; !empty && !reflect.DeepEqual(plain, want) {
							t.Errorf("%s: a chosen row of %s is\n%v\nand without the option\n%v", at, name, plain, want)
						}
						// Without its app only the folder shows this set, and no computer here has it.
						byFolder := row["moduleId"] == "apps.sets-two" && row["reason"] == "target_not_detected"
						if !byFolder && !samePairless(plain, there) {
							t.Errorf("%s: a chosen row of %s says\n%v\nand of the whole setup\n%v", at, name, plain, there)
						}
					case row["reason"] == "not_checked":
						if name == "settings" || name == "actions" && (row["source"] != "msstore" || row["ref"] != there["ref"]) {
							t.Errorf("%s: %s %v was not checked, and in the whole setup it is %v", at, name, row, there)
						}
					case !reflect.DeepEqual(plain, without(there, "selected")):
						t.Errorf("%s: a row of %s that is left out is\n%v\nand in the whole setup\n%v", at, name, plain, there)
					}
					if reason := row["reason"]; !chosen && (reason == "restore_not_enabled" || reason == "restore_disabled" || reason == "restore_filtered" && there["reason"] != reason) {
						t.Errorf("%s: a row of %s says only that it is left out: %v", at, name, row)
					}
				}
				for key, row := range mine {
					if _, said := row["selected"]; said && !empty && name != "restoreEntries" {
						t.Errorf("%s: without the option %s has %v", at, name, row)
					}
					if name == "restoreEntries" || selected[key] || empty || !restores && name != "actions" {
						continue
					}
					if reason, _ := row["reason"].(string); !slices.Contains(saysLeftOut, reason) {
						t.Errorf("%s: %s has %s as left out, but the command reports it: %v", at, name, key, row)
					}
				}
			}
		}
	}
	return seen
}

// idsOfFile gives the IDs of the apps in the order of the file. Two apps with one ID stand
// together.
func idsOfFile(t *testing.T, path string) []string {
	t.Helper()
	mf, err := loadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	ids := appIDs(mf.Apps)
	first := func(id string) int { return slices.Index(ids, id) }
	return slices.SortedStableFunc(slices.Values(ids), func(a, b string) int { return cmp.Compare(first(a), first(b)) })
}

// Only a preview takes the option, and an empty list is for it alone.
func TestShowLeftOutIsForAPreview(t *testing.T) {
	newComputer(t, "windows")
	path := writeTempManifest(t, `{"version":1,"name":"example","apps":[{"id":"one","refs":{"windows":"Example.One"}}]}`)
	for _, flags := range []ApplyFlags{{}, {EnableRestore: true}, {Prune: true}} {
		flags.Manifest, flags.NoBootstrap, flags.ShowLeftOut = path, true, true
		if data, err := RunApply(flags); err == nil || err.Code != envelope.ErrManifestValidationError || data != nil {
			t.Errorf("apply %+v answers %v, %+v", flags, data, err)
		}
	}
}

// The two looks of the option must read the same file.
func TestShowLeftOutRefusesAFileThatChanges(t *testing.T) {
	newComputer(t, "windows")
	for _, command := range leftOutCommands()[:3] {
		path := writeTempManifest(t, `{"version":1,"name":"example","apps":[{"id":"one","refs":{"windows":"Example.One"}}]}`)
		newDriverFn = func() (driver.Driver, error) {
			file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if _, err := file.WriteString("\n"); err != nil {
				t.Fatal(err)
			}
			return emptyDriver("winget"), nil
		}
		data, err := command.run(path, "one", "", true)
		if err == nil || err.Code != envelope.ErrManifestChanged || data != nil {
			t.Errorf("%s answers %v, %+v", command.name, data, err)
		}
	}
}

// samePairless reports whether two rows say the same, but for a reason about two rows.
func samePairless(row, whole map[string]any) bool {
	for _, r := range []map[string]any{row, whole} {
		if reason, _ := r["reason"].(string); slices.Contains(pairReasons, reason) {
			return true
		}
	}
	return row["status"] == whole["status"] && row["currentStatus"] == whole["currentStatus"] && row["reason"] == whole["reason"]
}

// sourcesDriver is a winget that has some packages and writes down what it asked where.
type sourcesDriver struct {
	installed map[string]string // package -> version
	asked     map[string][]string
}

func (*sourcesDriver) Name() string { return "winget" }
func (d *sourcesDriver) Detect(ref string) (bool, string, error) {
	_, there := d.installed[ref]
	return there, "", nil
}
func (*sourcesDriver) Install(string) (*driver.InstallResult, error) {
	return nil, fmt.Errorf("a preview installs nothing")
}
func (d *sourcesDriver) DetectBatchSource(refs []string, source string) (map[string]driver.DetectResult, error) {
	d.asked[source] = append(d.asked[source], refs...)
	found := map[string]driver.DetectResult{}
	for _, ref := range refs {
		if version, there := d.installed[ref]; there {
			found[ref] = driver.DetectResult{Installed: true, Version: version}
		}
	}
	return found, nil
}

// exampleSets adds to catalog the modules of three apps whose settings have two
// generations. The version of the package says which one an app has. A folder can show the
// second app too.
func exampleSets(catalog map[string]*modules.Module) map[string]*modules.Module {
	catalog = maps.Clone(catalog)
	for i, name := range []string{"one", "two", "store"} {
		digest := func(g int) string { return strings.Repeat(fmt.Sprint(3*i+g), 64) }
		generation := func(g int) modules.GenerationDef {
			return modules.GenerationDef{ID: fmt.Sprintf("g%d", g), Order: g, Fingerprint: digest(g),
				Matches: []modules.VersionSelectorDef{{VersionPattern: fmt.Sprintf(`^%d(\..*)?$`, g)}},
				Restore: []modules.RestoreDef{{Type: "copy", Source: "settings.json", Target: "~/.sets-" + name + ".json"}}}
		}
		detectors := []modules.InstanceDetectorDef{{ID: "installed", Type: "package"}}
		if name == "two" {
			detectors = append(detectors, modules.InstanceDetectorDef{ID: "folder", Type: "path", Glob: "~/.sets-two-*", VersionPattern: `^\.sets-two-(?P<version>[0-9]+)$`})
		}
		catalog["apps.sets-"+name] = &modules.Module{
			ID: "apps.sets-" + name, DisplayName: "Sets " + name, ModuleSchemaVersion: 2, Revision: digest(0),
			Matches: modules.MatchCriteria{Winget: []string{setsPackage(name)}},
			Config: &modules.ConfigDef{InstanceDetectors: detectors,
				Sets: []modules.ConfigSetDef{{ID: "preferences", Generations: []modules.GenerationDef{generation(1), generation(2)}}}},
		}
	}
	return catalog
}

func setsPackage(name string) string {
	if name == "store" {
		return "9EXAMPLE0001" // the form of a package of the store
	}
	return "Example.Sets" + name
}

// exampleSetup writes a setup file with some of everything: apps from two sources and
// two installers, one ID for two packages, apps that the catalogue places and apps that
// it does not, one by hand, preferences, captured sets of either generation, settings of
// modules and entries of the setup's own.
func exampleSetup(t *testing.T, random *rand.Rand, catalog map[string]*modules.Module) (path string, only, filter []string) {
	t.Helper()
	folder := t.TempDir()
	some := func() bool { return random.Intn(3) > 0 }
	mf := map[string]any{"version": 2, "name": "example"}
	add := func(list string, entry any) {
		have, _ := mf[list].([]any)
		mf[list] = append(have, entry)
	}
	app := func(id, ref string, more map[string]any) {
		entry := map[string]any{"id": id, "refs": map[string]string{"windows": ref}}
		maps.Copy(entry, more)
		add("apps", entry)
		only = append(only, id)
	}
	mf["apps"] = []any{}
	for _, one := range []func(){
		func() { app("code", "Microsoft.VisualStudioCode", nil) },
		func() { app("browser", "Brave.Brave", nil) },
		func() { app("sets-one", setsPackage("one"), nil) },
		func() { app("sets-two", setsPackage("two"), nil) },
		func() { app("sets-store", setsPackage("store"), map[string]any{"source": "msstore"}) },
		func() { app("store-only", "9EXAMPLE0002", map[string]any{"source": "msstore"}) },
		func() { app("choco", "example-choco", map[string]any{"driver": "chocolatey"}) },
		func() { app("twice", "Example.Twice", nil); app("twice", "Example.Other", nil) },
		func() { app("unknown", "Example.Unknown", nil) },
		func() {
			add("apps", map[string]any{"id": "by-hand", "manual": map[string]string{"verifyPath": filepath.Join(folder, "none")}})
			only = append(only, "by-hand")
		},
	} {
		if some() {
			one()
		}
	}
	random.Shuffle(len(mf["apps"].([]any)), func(i, j int) {
		apps := mf["apps"].([]any)
		apps[i], apps[j] = apps[j], apps[i]
	})
	for _, s := range []manifest.PortableSetting{
		{AppID: "code", ModuleID: "apps.vscode", ID: "editor.tabSize", SourceOS: "windows"},
		{AppID: "browser", ModuleID: "apps.brave", ID: "default.http", SourceOS: "windows"},
	} {
		if some() {
			value := any(true)
			if s.AppID == "code" {
				value = 4
			}
			add("settings", map[string]any{"appId": s.AppID, "moduleId": s.ModuleID, "id": s.ID, "sourceOs": s.SourceOS, "value": value})
			only, filter = append(only, s.ModuleID), append(filter, s.ModuleID)
		}
	}
	for _, name := range []string{"one", "two", "store"} {
		if !some() {
			continue
		}
		id := "apps.sets-" + name
		writeTree(t, folder, map[string]string{"configs/set-" + name + "/settings.json": `{"theme":"dark"}`})
		payload, err := bundle.BuildPayloadManifest(filepath.Join(folder, "configs", "set-"+name))
		if err != nil {
			t.Fatal(err)
		}
		snapshot, revision := writeCommandTestModuleSnapshot(t, folder, id)
		generation := catalog[id].Config.Sets[0].Generations[random.Intn(2)]
		add("configCaptures", manifest.ConfigCapture{
			CaptureID: "set-" + name, ModuleID: id, ConfigSetID: "preferences",
			SourceInstance: manifest.ConfigSourceInstance{
				ID: "source", DetectorID: "installed", RawVersion: fmt.Sprintf("%d.0", generation.Order), NormalizedVersion: fmt.Sprint(generation.Order),
				Evidence: &manifest.ConfigSourceInstanceEvidence{Type: "package", Backend: "winget", Ref: setsPackage(name)},
			},
			SourceGeneration: generation.ID, SourceGenerationFingerprint: generation.Fingerprint,
			CaptureModule: manifest.CaptureModuleProvenance{SchemaVersion: 2, ContentHash: revision, SnapshotPath: snapshot},
			PayloadRoot:   "configs/set-" + name, PayloadManifest: payload,
		})
		only, filter = append(only, id), append(filter, id)
	}
	if some() {
		lane := bundle.LegacyCaptureID("apps.git")
		writeTree(t, folder, map[string]string{"configs/" + lane + "/config": "[user]\n"})
		add("configModules", "apps.git")
		add("legacyConfigLanes", manifest.LegacyConfigLane{CaptureID: lane, ModuleID: "apps.git", ModuleSchemaVersion: 1, PayloadRoot: "configs/" + lane})
		add("restore", map[string]string{"type": "copy", "source": "./configs/" + lane + "/config", "target": "~/.gitconfig", "fromModule": "apps.git", "legacyCaptureId": lane})
		only, filter = append(only, "apps.git"), append(filter, "apps.git")
	}
	if some() {
		writeTree(t, folder, map[string]string{"own/notes.conf": "a\n"})
		add("restore", map[string]string{"type": "copy", "source": "./own/notes.conf", "target": "~/.example-notes"})
		filter = append(filter, manifestEntriesWord)
	}
	encoded, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, folder, map[string]string{"setup.jsonc": string(encoded)})
	return filepath.Join(folder, "setup.jsonc"), only, filter
}

// checkSelected compares selected in every list with the words of the contract, for a
// setup of exampleSetup: once with every package installed, and once with none.
func checkSelected(t *testing.T, path string, winget *sourcesDriver, rows []string, lists [][2]string) {
	t.Helper()
	apps := map[string]string{"apps.vscode": "code", "apps.brave": "browser", "apps.sets-one": "sets-one", "apps.sets-two": "sets-two", "apps.sets-store": "sets-store"}
	all := map[string]string{"Microsoft.VisualStudioCode": "1.5", "Brave.Brave": "1.5", setsPackage("one"): "1.5", setsPackage("two"): "1.5", setsPackage("store"): "1.5"}
	was := winget.installed
	defer func() { winget.installed = was }()
	for _, list := range append([][2]string{{NoIDs, NoIDs}}, lists...) {
		only, filter := strings.Split(list[0], ","), strings.Split(list[1], ",")
		named := func(id string) bool { return list[0] == "" || slices.Contains(only, id) }
		filtered := func(module string) bool { return list[1] == "" || slices.Contains(filter, module) }
		for i, installed := range []map[string]string{all, {}} {
			winget.installed = installed
			for _, command := range leftOutCommands()[:2] {
				got := command.answer(t, path, list[0], list[1], true)
				want := func(name string, row map[string]any) bool {
					module, _ := row["module"].(string)
					if module == "" {
						module, _ = row["claimedModule"].(string)
					}
					switch {
					case name == "actions":
						return named(row["id"].(string))
					case name == "configResolutions" || name == "settings":
						module = row["moduleId"].(string)
					}
					// An entry that the catalogue does not confirm is part of the setup itself.
					own := name == "restoreEntries" && row["module"] == nil && row["type"] != rowConfigSet
					for _, entry := range got.rows["restoreEntries"] {
						own = own || name == "configResolutions" && entry["claimedModule"] == module && entry["type"] != rowConfigSet
					}
					if own {
						return list[0] == "" && list[1] == "" || slices.Contains(filter, manifestEntriesWord)
					}
					// An app writes its preferences, and for these sets only the package shows the place.
					app, needsApp := apps[module], name == "settings" || slices.Contains([]string{"apps.sets-one", "apps.sets-store"}, module)
					switch {
					case !filtered(module):
						return false
					case !slices.Contains(rows, app): // no app of the setup has these settings, though a preference names its app
						return named(module) || list[1] != "" && name != "settings" && slices.Contains(filter, module)
					case needsApp:
						return named(app)
					}
					return named(app) || named(module)
				}
				for name := range rowKeys {
					for _, row := range got.rows[name] {
						if row["selected"] != want(name, row) {
							t.Errorf("%s --only %q --restore-filter %q, installed %v: selected of %s is wrong in\n%v", command.name, list[0], list[1], i == 0, name, row)
						}
					}
				}
			}
		}
	}
}

// The invariant over the setup files of the other tests.
func TestShowLeftOutOverTheFixtures(t *testing.T) {
	everyFixture(t, false, func(t *testing.T, path string, lists ...[2]string) {
		checkLeftOut(t, path, leftOutCommands()[:3], lists)
	})
}

// The invariant over generated setups and lists, on every system.
func TestShowLeftOutGivesEveryRowOnce(t *testing.T) {
	for _, goos := range playedSystems() {
		t.Run(goos, func(t *testing.T) {
			newComputer(t, goos)
			was, sets := captureGOOSFn, loadConfigRestoreCatalogFn
			t.Cleanup(func() { captureGOOSFn, loadConfigRestoreCatalogFn = was, sets })
			captureGOOSFn = func() string { return goos }
			catalog := exampleSets(useWholeCatalogue(t))
			loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
			loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
				return modules.FilterCatalogForPlatform(catalog, goos), nil
			}
			loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
				return catalog, nil, nil
			}
			random, seen := rand.New(rand.NewSource(11)), []string{}
			for range 4 {
				winget := &sourcesDriver{installed: map[string]string{}, asked: map[string][]string{}}
				for _, ref := range []string{"Microsoft.VisualStudioCode", "Brave.Brave", setsPackage("one"), setsPackage("two"), setsPackage("store"), "Example.Twice"} {
					if random.Intn(2) == 0 {
						winget.installed[ref] = fmt.Sprintf("%d.5", 1+random.Intn(2))
					}
				}
				newDriverFn = func() (driver.Driver, error) { return winget, nil }
				path, only, filter := exampleSetup(t, random, catalog)
				if _, err := runApplyOnce(ApplyFlags{Manifest: path, DryRun: true, EnableRestore: true, NoBootstrap: true}); err != nil {
					t.Fatalf("the generated setup cannot run: %+v", err)
				}
				var lists [][2]string
				pick := func(all []string) string {
					var some []string
					for _, one := range all {
						if random.Intn(3) == 0 && !slices.Contains(some, one) {
							some = append(some, one)
						}
					}
					return strings.Join(some, ",")
				}
				for range 2 {
					lists = append(lists, [2]string{pick(only), pick(filter)})
				}
				seen = append(seen, checkLeftOut(t, path, leftOutCommands(), lists)...)
				modulesAlone := slices.DeleteFunc(slices.Clone(only), func(id string) bool { return !strings.HasPrefix(id, "apps.") })
				checkSelected(t, path, winget, only, append(lists, [2]string{strings.Join(modulesAlone, ","), ""}))
			}
			slices.Sort(seen)
			seen = slices.Compact(seen)
			for _, want := range map[string][]string{"windows": {
				"actions present already_installed", "actions to_install missing", "actions to_install manual_required", "actions unknown not_checked",
				"settings planned <nil>", "configResolutions planned <nil>", "configResolutions skipped downgrade_unsupported",
				"configResolutions skipped not_checked", "configResolutions skipped target_not_detected",
			}}[goos] {
				if !slices.Contains(seen, want) {
					t.Errorf("no generated setup has a row left out with %q; they have %q", want, seen)
				}
			}
		})
	}
}

// A module whose captured sets wait for an app that --only leaves out has nothing to check:
// the run wrote none of its settings.
func TestChecksOfAModuleThatWaitsForItsApp(t *testing.T) {
	own := manifest.VerifyEntry{Type: "file-exists", Path: "~/own"}
	first, second := manifest.VerifyEntry{Type: "file-exists", Path: "~/first"}, manifest.VerifyEntry{Type: "file-exists", Path: "~/second"}
	catalog := map[string]*modules.Module{
		"apps.first":  {ID: "apps.first", Verify: []modules.VerifyDef{{Type: first.Type, Path: first.Path}}},
		"apps.second": {ID: "apps.second", Verify: []modules.VerifyDef{{Type: second.Type, Path: second.Path}}},
	}
	only := &onlySettings{modules: map[string]bool{"apps.first": true, "apps.second": true}, waiting: map[string]bool{"apps.second": true}}
	got := (&restoreSelection{only: only}).checks([]manifest.VerifyEntry{own, first, second}, catalog)
	if want := []manifest.VerifyEntry{first}; !reflect.DeepEqual(got, want) {
		t.Errorf("checks = %+v, want %+v", got, want)
	}
}

// A save made before Notepad++ lost its check still carries it, without a name. It stays a
// check of that module, so a run that leaves the module out does not report it.
func TestCheckThatAModuleHadInAnEarlierRelease(t *testing.T) {
	own := manifest.VerifyEntry{Type: "file-exists", Path: "~/own"}
	former := manifest.VerifyEntry{Type: "command-exists", Command: "notepad++"}
	catalog := map[string]*modules.Module{"apps.notepad-plus-plus": {ID: "apps.notepad-plus-plus"}, "apps.other": {ID: "apps.other"}}
	for filter, want := range map[string][]manifest.VerifyEntry{
		"apps.other,_manifest":             {own},
		"apps.other":                       nil,
		"apps.notepad-plus-plus":           {former},
		"apps.notepad-plus-plus,_manifest": {own, former},
	} {
		got := (&restoreSelection{filter: parseConfigRestoreFilter(filter)}).checks([]manifest.VerifyEntry{own, former}, catalog)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("filter %q: checks = %+v, want %+v", filter, got, want)
		}
	}
	only := &onlySettings{own: true, modules: map[string]bool{"apps.other": true}}
	if got := (&restoreSelection{only: only}).checks([]manifest.VerifyEntry{own, former}, catalog); !reflect.DeepEqual(got, []manifest.VerifyEntry{own}) {
		t.Errorf("without its app: checks = %+v, want %+v", got, own)
	}
}
