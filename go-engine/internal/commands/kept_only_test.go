// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/schedule"
)

const (
	keptFixtureModule = "apps.fixture"
	keptFixtureFile   = "modules/apps/fixture/module.jsonc"
)

const keptFixtureDefinition = `{
  "id":"apps.fixture","displayName":"Fixture Editor","sensitivity":"low",
  "matches":{"winget":["Example.Fixture"]},
  "capture":{"files":[{"source":"~/.fixture/Profiles","dest":"apps/fixture/Profiles"}]},
  "restore":[{"type":"copy","source":"./payload/apps/fixture/Profiles","target":"~/.fixture/Profiles","backup":true,"exclude":["**/card-*.cfg"]}],
  "keptOnly":[{"dest":"apps/fixture/Profiles","files":"**/card-*.cfg","save":"The save keeps these card files.","setup":"The card files stay in {path}."}]
}`

// olderKeptDefinition is the module of a release without keptOnly, whose restore has no exclude.
func olderKeptDefinition(t *testing.T, excludeGlobs ...string) string {
	t.Helper()
	var old map[string]any
	if err := json.Unmarshal([]byte(keptFixtureDefinition), &old); err != nil {
		t.Fatal(err)
	}
	delete(old, "keptOnly")
	delete(old["restore"].([]any)[0].(map[string]any), "exclude")
	old["capture"].(map[string]any)["excludeGlobs"] = excludeGlobs
	text, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// keptOnlyWarnings are the warnings of an update about files that a save only keeps.
func keptOnlyWarnings(save savedSetup) (warnings []CommandWarning) {
	for _, w := range save.Warnings {
		if w.ModuleID == keptFixtureModule && (w.Code == "kept_only_replaced" || w.Code == "earlier_settings_left_out") {
			warnings = append(warnings, w)
		}
	}
	return warnings
}

func keptFixtureComputer(t *testing.T) (string, func(CaptureFlags) (savedSetup, *envelope.Error)) {
	t.Helper()
	program := aProgram{id: "fixture", name: "Fixture Editor", named: map[string][]string{"windows winget": {"Example.Fixture"}}}
	put, capture := computerWith(t, "windows", []aProgram{program})
	t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
	put([]aCopy{{"winget", "Example.Fixture", program.name}})
	writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), keptFixtureFile, keptFixtureDefinition)
	home := os.Getenv("HOME")
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local"))
	putHome(t, home, map[string]string{".fixture/Profiles/overlay.ini": "[overlay]\nenabled=true\n"})
	return home, capture
}

// keptSetupFixture makes a save with definition. The engine then has the module of today.
func keptSetupFixture(t *testing.T, definition string) (root, archive string) {
	t.Helper()
	root = t.TempDir()
	resolve := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = resolve })
	resolveRepoRootFn = func() string { return root }
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("ENDSTATE_STATE_ROOT", filepath.Join(root, "state"))
	writeRepoFile(t, root, keptFixtureFile, definition)
	catalog, err := modules.GetCatalog(root)
	if err != nil || catalog[keptFixtureModule] == nil {
		t.Fatalf("fixture module: %v", err)
	}
	mod := *catalog[keptFixtureModule]
	capture := *mod.Capture
	capture.Files = slices.Clone(capture.Files)
	capture.Files[0].Source = filepath.Join(root, "captured", "Profiles")
	mod.Capture = &capture
	putHome(t, capture.Files[0].Source, map[string]string{
		"overlay.ini": "[overlay]\nenabled=true\n", "card-one.cfg": "saved one", "card-two.cfg": "saved two",
	})
	input := filepath.Join(root, "source.json")
	putFile(t, input, `{"version":1,"name":"fixture","captureOS":"windows","apps":[]}`)
	archive = filepath.Join(root, "fixture.endstate")
	_, err = bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: input, OutputPath: archive, OS: "windows", Modules: []*modules.Module{&mod},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, root, keptFixtureFile, keptFixtureDefinition)
	return root, archive
}

func TestKeptOnlySetupReportsOnceAcrossHostsAndRestoreChoices(t *testing.T) {
	root, archive := keptSetupFixture(t, keptFixtureDefinition)
	assertNotice := func(t *testing.T, staying []manifest.Staying) {
		t.Helper()
		var notices []manifest.Staying
		for _, item := range staying {
			if item.Reason == "kept_only" {
				notices = append(notices, item)
			}
		}
		if len(notices) != 1 || notices[0].ModuleID != keptFixtureModule ||
			!strings.HasPrefix(notices[0].Path, "configs/fixture/Profiles/card-") ||
			notices[0].Message != `The card files stay in "configs/fixture/Profiles".` {
			t.Errorf("kept-only notice = %+v from %+v", notices, staying)
		}
	}
	for _, host := range []string{"windows", "linux"} {
		t.Run(host, func(t *testing.T) {
			newComputer(t, host)
			t.Setenv("LOCALAPPDATA", filepath.Join(os.Getenv("HOME"), "local"))
			t.Setenv("ENDSTATE_ROOT", root)
			t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
			plan, err := RunPlan(PlanFlags{Manifest: archive, Target: host})
			if err != nil {
				t.Fatal(err)
			}
			assertNotice(t, plan.(*PlanResult).Staying)
			for _, row := range plan.(*PlanResult).Modules {
				if row.ModuleID == keptFixtureModule && row.Files == "partly" {
					t.Errorf("plan treated kept files as an incomplete restore: %+v", row)
				}
			}
			for _, choice := range []struct {
				name, filter string
				restore      bool
			}{{"on", "", true}, {"off", "", false}, {"filtered", "apps.other", true}} {
				t.Run(choice.name, func(t *testing.T) {
					result, err := RunApply(ApplyFlags{Manifest: archive, EnableRestore: choice.restore, RestoreFilter: choice.filter})
					if err != nil {
						t.Fatal(err)
					}
					run := result.(*ApplyResult)
					assertNotice(t, run.Staying)
					if run.Outcome != "complete" {
						t.Errorf("outcome = %q, warnings = %+v", run.Outcome, run.Warnings)
					}
					for _, card := range []string{"card-one.cfg", "card-two.cfg"} {
						if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".fixture", "Profiles", card)); !os.IsNotExist(err) {
							t.Errorf("setup created a card file: %v", err)
						}
					}
				})
			}
		})
	}
}

func TestKeptOnlyRestoreRebuildAndRevertUseOnlyFixtureTargets(t *testing.T) {
	root, archive := keptSetupFixture(t, keptFixtureDefinition)
	for _, name := range []string{"restore", "rebuild", "restore with restricted directory"} {
		t.Run(name, func(t *testing.T) {
			newComputer(t, "windows")
			t.Setenv("LOCALAPPDATA", filepath.Join(os.Getenv("HOME"), "local"))
			t.Setenv("ENDSTATE_ROOT", root)
			stateRoot := t.TempDir()
			t.Setenv("ENDSTATE_STATE_ROOT", stateRoot)
			profiles := filepath.Join(os.Getenv("HOME"), ".fixture", "Profiles")
			card := filepath.Join(profiles, "card-one.cfg")
			putFile(t, card, "on this computer before setup")
			putFile(t, filepath.Join(profiles, "overlay.ini"), "old overlay")
			restricted := name == "restore with restricted directory"
			if restricted {
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("requires enforced POSIX directory modes")
				}
				if err := os.Chmod(profiles, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					_ = os.Chmod(profiles, 0o700)
					// The backup preserves the directory mode of the fixture.
					_ = filepath.WalkDir(stateRoot, func(file string, entry fs.DirEntry, err error) error {
						if err == nil && entry.IsDir() {
							return os.Chmod(file, 0o700)
						}
						return nil
					})
				})
			}
			if name == "rebuild" {
				result, err := RunRebuild(RebuildFlags{From: archive, Confirm: true})
				if err != nil {
					t.Fatal(err)
				}
				if len(result.(*RebuildResult).Apply.(*ApplyResult).Staying) != 1 {
					t.Errorf("rebuild did not report the kept files")
				}
			} else {
				_, err := RunRestore(RestoreFlags{Manifest: archive, EnableRestore: true})
				if err != nil && !restricted {
					t.Fatal(err)
				}
			}
			if got, err := os.ReadFile(card); err != nil || string(got) != "on this computer before setup" {
				t.Fatalf("card after setup = %q, %v", got, err)
			}
			if _, err := os.Stat(filepath.Join(profiles, "card-two.cfg")); !os.IsNotExist(err) {
				t.Fatalf("setup created the missing card: %v", err)
			}
			if restricted {
				return
			}
			putFile(t, card, "changed after setup")
			result, err := RunRevert(RevertFlags{})
			if err != nil {
				t.Fatal(err)
			}
			revert := result.(*RevertData)
			if revert.BackupLocation == nil {
				t.Fatalf("revert did not record its backup: %+v", revert)
			}
			if got, err := os.ReadFile(card); err != nil || string(got) != "on this computer before setup" {
				t.Fatalf("card after revert = %q, %v", got, err)
			}
			found := false
			for file, text := range textsBelow(t, *revert.BackupLocation) {
				if filepath.Base(file) == "card-one.cfg" && text == "changed after setup" {
					found = true
				}
			}
			if !found {
				t.Error("revert's backup did not keep the card bytes from after setup")
			}
		})
	}
}

// A save of an older release and a setup by hand do not say which files stay.
func TestKeptOnlyHoldsForASaveThatDoesNotSayIt(t *testing.T) {
	root, older := keptSetupFixture(t, olderKeptDefinition(t))
	byHand := filepath.Join(root, "by-hand", "setup.jsonc")
	putFile(t, byHand, `{"version":1,"name":"by hand","apps":[],"restore":[
  {"type":"copy","source":"./configs/fixture/Profiles","target":"~/.fixture/Profiles","backup":true},
  {"type":"copy","source":"./configs/fixture/Profiles/card-two.cfg","target":"~/.fixture/Profiles/card-two.cfg","backup":true}]}`)
	putHome(t, filepath.Join(filepath.Dir(byHand), "configs", "fixture", "Profiles"), map[string]string{
		"overlay.ini": "[overlay]\nenabled=true\n", "card-one.cfg": "saved one", "card-two.cfg": "saved two",
	})
	for _, setup := range []struct{ name, file string }{{"an older save", older}, {"a setup by hand", byHand}} {
		for _, command := range []string{"plan", "restore", "apply", "rebuild"} {
			t.Run(setup.name+", "+command, func(t *testing.T) {
				newComputer(t, "windows")
				t.Setenv("LOCALAPPDATA", filepath.Join(os.Getenv("HOME"), "local"))
				t.Setenv("ENDSTATE_ROOT", root)
				t.Setenv("ENDSTATE_STATE_ROOT", t.TempDir())
				profiles := filepath.Join(os.Getenv("HOME"), ".fixture", "Profiles")
				putHome(t, profiles, map[string]string{"overlay.ini": "old overlay", "card-one.cfg": "on this computer"})
				var result any
				var err *envelope.Error
				switch command {
				case "plan":
					result, err = RunPlan(PlanFlags{Manifest: setup.file, Target: "windows"})
				case "restore":
					result, err = RunRestore(RestoreFlags{Manifest: setup.file, EnableRestore: true})
				case "apply":
					result, err = RunApply(ApplyFlags{Manifest: setup.file, EnableRestore: true})
				case "rebuild":
					result, err = RunRebuild(RebuildFlags{From: setup.file, Confirm: true})
				}
				if err != nil {
					t.Fatal(err)
				}
				want := map[string]string{"overlay.ini": "[overlay]\nenabled=true\n", "card-one.cfg": "on this computer"}
				var staying []manifest.Staying
				switch run := result.(type) {
				case *PlanResult:
					staying, want["overlay.ini"] = run.Staying, "old overlay"
				case *ApplyResult:
					staying = run.Staying
				case *RebuildResult:
					staying = run.Apply.(*ApplyResult).Staying
				}
				if got := textsBelow(t, profiles); !maps.Equal(got, want) {
					t.Errorf("after %s the folder has %q, want %q", command, got, want)
				}
				notices := slices.DeleteFunc(slices.Clone(staying), func(item manifest.Staying) bool { return item.Reason != manifest.StaysKeptOnly })
				if command != "restore" && len(notices) != 1 { // a restore alone gives no notice
					t.Errorf("%s has these notices: %+v", command, notices)
				}
			})
		}
	}
}

func TestKeptOnlyUpdateOfAnEarlierSaveSafeToRestore(t *testing.T) {
	home, capture := keptFixtureComputer(t)
	root := os.Getenv("ENDSTATE_ROOT")
	writeRepoFile(t, root, keptFixtureFile, olderKeptDefinition(t, "**/card-*.cfg"))
	const card = ".fixture/Profiles/card-example.cfg"
	putHome(t, home, map[string]string{card: "original"})
	earlier := captureKeptFixture(t, capture, CaptureFlags{})
	writeRepoFile(t, root, keptFixtureFile, keptFixtureDefinition)
	updated := captureKeptFixture(t, capture, CaptureFlags{Update: true, Manifest: earlier.Path})
	if !slices.Contains(updated.Entries, "configs/fixture/Profiles/card-example.cfg") {
		t.Fatalf("the updated save lacks the card file: %v", updated.Entries)
	}
	putHome(t, home, map[string]string{card: "current"})
	placeOnHostOS(t, "windows")
	if _, err := RunRestore(RestoreFlags{Manifest: updated.Path, EnableRestore: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(card))); err != nil || string(got) != "current" {
		t.Fatalf("restore of updated save changed the card file: %q, %v", got, err)
	}
}

// An update that does not read the module keeps the files, and a save of an older release then says that they stay.
func TestKeptOnlyUpdateKeepsTheFilesOfAModuleThatItDidNotRead(t *testing.T) {
	const ofLinux = `{
  "id":"apps.fixture","displayName":"Fixture Editor","sensitivity":"low","moduleSchemaVersion":3,
  "platforms":{"linux":{"realization":"endstate-restore","matches":{"pathExists":["${home}/.fixture/Profiles"]},
    "capture":{"files":[{"source":"${home}/.fixture/Profiles","dest":"apps/fixture/Profiles"}]},
    "restore":[{"type":"copy","source":"./payload/apps/fixture/Profiles","target":"${home}/.fixture/Profiles","exclude":["**/card-*.cfg"]}]}},
  "keptOnly":[{"dest":"apps/fixture/Profiles","files":"**/card-*.cfg","save":"The save keeps these card files.","setup":"The card files stay in {path}."}]
}`
	fixture, other := aCopy{"winget", "Example.Fixture", "Fixture Editor"}, aCopy{"winget", "Ex.Other", "Other"}
	for _, tc := range []struct {
		name, only, module string
		here               []aCopy
		folderGone         bool
		want               string
	}{
		{"only another app", "ex-other", keptFixtureDefinition, []aCopy{fixture, other}, false, "earlier"},
		{"the app is not here", "", keptFixtureDefinition, []aCopy{other}, true, "earlier"},
		// The app stays in the save, so the update reads the settings that are still here.
		{"the app is not here, and its folder is", "", keptFixtureDefinition, []aCopy{other}, false, "now"},
		{"the module is for another system", "", ofLinux, []aCopy{fixture, other}, false, "earlier"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, capture := keptFixtureComputer(t)
			install("windows", []aCopy{fixture, other})
			writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), keptFixtureFile, olderKeptDefinition(t))
			const card = ".fixture/Profiles/card-example.cfg"
			putHome(t, home, map[string]string{card: "earlier"})
			earlier := captureKeptFixture(t, capture, CaptureFlags{})

			install("windows", tc.here)
			writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), keptFixtureFile, tc.module)
			putHome(t, home, map[string]string{card: "now"})
			if tc.folderGone {
				if err := os.RemoveAll(filepath.Join(home, ".fixture")); err != nil {
					t.Fatal(err)
				}
			}
			updated := captureKeptFixture(t, capture, CaptureFlags{Update: true, Only: tc.only, Manifest: earlier.Path, Out: earlier.Path})
			if updated.Path != earlier.Path {
				t.Fatalf("the update went to %s", updated.Path)
			}
			if warnings := keptOnlyWarnings(updated); (len(warnings) != 0) != (tc.want == "now") {
				t.Errorf("warnings: %+v", warnings)
			}
			extracted, err := bundle.ExtractBundle(updated.Path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(extracted)) })
			if got := textsBelow(t, filepath.Dir(extracted))["configs/fixture/Profiles/card-example.cfg"]; got != tc.want {
				t.Errorf("the updated save has %q, want %q", got, tc.want)
			}
			mf, err := manifest.LoadManifest(extracted)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(mf.Restore, func(entry manifest.RestoreEntry) bool {
				return entry.FromModule == keptFixtureModule && slices.Contains(entry.Exclude, "**/card-*.cfg")
			}) {
				t.Errorf("no entry of the save leaves the files out: %+v", mf.Restore)
			}
		})
	}
}

// An update gives the files of a setup by hand a place that names no module. Its entry then leaves them out itself.
func TestKeptOnlyUpdateOfASetupByHand(t *testing.T) {
	home, capture := keptFixtureComputer(t)
	install("windows", []aCopy{{"winget", "Ex.Other", "Other"}})
	const card = ".fixture/Profiles/card-example.cfg"
	byHand := filepath.Join(t.TempDir(), "setup.jsonc")
	putFile(t, byHand, `{"version":1,"name":"by hand","apps":[],"restore":[
  {"type":"copy","source":"./configs/fixture/Profiles","target":"~/.fixture/Profiles","backup":true},
  {"type":"copy","source":"./configs/fixture/Profiles/card-example.cfg","target":"~/.fixture/Profiles/card-example.cfg","backup":true}]}`)
	putHome(t, filepath.Join(filepath.Dir(byHand), "configs", "fixture", "Profiles"), map[string]string{"overlay.ini": "saved", "card-example.cfg": "saved"})
	updated := captureKeptFixture(t, capture, CaptureFlags{Update: true, Manifest: byHand, Out: filepath.Join(t.TempDir(), "updated.endstate")})
	putHome(t, home, map[string]string{card: "on this computer", ".fixture/Profiles/overlay.ini": "old"})
	placeOnHostOS(t, "windows")
	if _, err := RunRestore(RestoreFlags{Manifest: updated.Path, EnableRestore: true}); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{card: "on this computer", ".fixture/Profiles/overlay.ini": "saved"} {
		if got, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(file))); err != nil || string(got) != want {
			t.Errorf("%s is %q after the restore, want %q: %v", file, got, want, err)
		}
	}
}

func TestKeptOnlyDailyRunCopiesSavedBytesAndLeavesTargetAlone(t *testing.T) {
	keepCaptureSeams(t)
	machine := winApp("winget", "Fixture", "1")
	pc := newPC(t, machine)
	root := t.TempDir()
	withStateRoot(t, root)
	resolveRepoRootFn = func() string { return root }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	writeRepoFile(t, root, keptFixtureFile, keptFixtureDefinition)
	target := filepath.Join(os.Getenv("HOME"), ".fixture", "Profiles", "card-example.cfg")
	putFile(t, target, "original")
	before, captureErr := captureTo(t, CaptureFlags{})
	if captureErr != nil {
		t.Fatal(captureErr)
	}
	stamp, _ := json.Marshal(pc.now)
	if err := bundle.ReplaceApps(before.Path, before.Path, bundle.AppChanges{
		Record: map[string]json.RawMessage{"captured": stamp},
	}); err != nil {
		t.Fatal(err)
	}
	pc.keep(before.Path)
	pc.later()
	pc.switchOn(true)
	putFile(t, target, "changed since the save")
	machine.version = "2"
	supported := scheduleRunSupportedFn
	t.Cleanup(func() { scheduleRunSupportedFn = supported })
	scheduleRunSupportedFn = func() bool { return true }
	if err := schedule.WriteConfig(schedule.ConfigPath(filepath.Join(root, "state")), &schedule.Config{SchemaVersion: "1.0"}); err != nil {
		t.Fatal(err)
	}
	raw, err := RunSchedule(ScheduleFlags{Subcommand: "run"})
	if err != nil {
		t.Fatal(err)
	}
	daily := raw.(*ScheduleRunData)
	if daily.Save == nil || daily.Save.Status != refreshSaved {
		t.Fatalf("daily save did not run: %+v", daily.Save)
	}
	extracted, extractErr := bundle.ExtractBundle(pc.list().Newest.File)
	if extractErr != nil {
		t.Fatal(extractErr)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(extracted)) })
	if got, err := os.ReadFile(filepath.Join(filepath.Dir(extracted), "configs", "fixture", "Profiles", "card-example.cfg")); err != nil || string(got) != "original" {
		t.Errorf("daily copy has %q, %v", got, err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "changed since the save" {
		t.Errorf("daily run changed the target to %q, %v", got, err)
	}
}

func captureKeptFixture(t *testing.T, capture func(CaptureFlags) (savedSetup, *envelope.Error), flags CaptureFlags) savedSetup {
	t.Helper()
	save, err := capture(flags)
	if err != nil {
		t.Fatal(err)
	}
	return save
}

func TestKeptOnlyCaptureAndShare(t *testing.T) {
	home, capture := keptFixtureComputer(t)
	const card = ".fixture/Profiles/card-example.cfg"
	for _, tc := range []struct {
		name      string
		card      bool
		flags     CaptureFlags
		wantSaved *bool
	}{
		{name: "absent"},
		{name: "personal", card: true, wantSaved: new(true)},
		{name: "opt out", card: true, flags: CaptureFlags{WithoutKept: keptFixtureModule}, wantSaved: new(false)},
		{name: "opt back in", card: true, wantSaved: new(true)},
		{name: "share", card: true, flags: CaptureFlags{Share: true, Only: "example-fixture"}},
		{name: "portable", card: true, flags: CaptureFlags{Portable: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.card {
				putHome(t, home, map[string]string{card: "personal"})
			}
			save := captureKeptFixture(t, capture, tc.flags)
			const root = "configs/fixture/Profiles/"
			wantCard := tc.wantSaved != nil && *tc.wantSaved
			if got := slices.Contains(save.Entries, root+"card-example.cfg"); got != wantCard {
				t.Errorf("card file in save = %t, want %t", got, wantCard)
			}
			if got := slices.Contains(save.Entries, root+"overlay.ini"); got == tc.flags.Portable {
				t.Errorf("overlay in save = %t with portable=%t", got, tc.flags.Portable)
			}
			answer, err := json.Marshal(save.Answer)
			if err != nil {
				t.Fatal(err)
			}
			message := "The save keeps these card files."
			if !wantCard {
				message = "You left out the files of Fixture Editor that Endstate only keeps, so this save does not have them."
			}
			var wire struct {
				ConfigModules []struct {
					ID       string
					KeptOnly []struct {
						Message string
						Saved   *bool
					}
				}
			}
			if err := json.Unmarshal(answer, &wire); err != nil {
				t.Fatal(err)
			}
			for _, row := range wire.ConfigModules {
				if row.ID != keptFixtureModule {
					continue
				}
				if tc.wantSaved == nil {
					if row.KeptOnly != nil {
						t.Errorf("keptOnly should be absent, got %+v", row.KeptOnly)
					}
				} else if len(row.KeptOnly) != 1 || row.KeptOnly[0].Saved == nil || *row.KeptOnly[0].Saved != *tc.wantSaved || row.KeptOnly[0].Message != message {
					t.Errorf("keptOnly = %+v, want %q and saved=%t", row.KeptOnly, message, *tc.wantSaved)
				}
				return
			}
			if !tc.flags.Portable {
				t.Error("capture omitted the module row")
			}
		})
	}
}

// A link that leads to a kept-only file does not bring it into a save under another name.
func TestKeptOnlyCaptureLeavesOutALinkToAKeptFile(t *testing.T) {
	home, capture := keptFixtureComputer(t)
	putHome(t, home, map[string]string{".fixture/Profiles/card-example.cfg": "personal"})
	if err := os.Symlink("card-example.cfg", filepath.Join(home, ".fixture", "Profiles", "alias.ini")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	for _, tc := range []struct {
		name  string
		flags CaptureFlags
		card  bool
	}{{"personal", CaptureFlags{}, true}, {"opt out", CaptureFlags{WithoutKept: keptFixtureModule}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			save := captureKeptFixture(t, capture, tc.flags)
			for file, want := range map[string]bool{"overlay.ini": true, "card-example.cfg": tc.card, "alias.ini": false} {
				if got := slices.Contains(save.Entries, "configs/fixture/Profiles/"+file); got != want {
					t.Errorf("%s in save = %t, want %t", file, got, want)
				}
			}
		})
	}
}

func TestKeptOnlyUpdateWarnsForChangedOrMissingFiles(t *testing.T) {
	home, capture := keptFixtureComputer(t)
	const card = ".fixture/Profiles/card-example.cfg"
	putHome(t, home, map[string]string{card: "previous value", ".fixture/Profiles/card-other.cfg": "previous value"})
	earlier := captureKeptFixture(t, capture, CaptureFlags{})
	for _, tc := range []struct {
		name, value, warning string
		omit                 bool
	}{
		{name: "same", value: "previous value"},
		{name: "changed", value: "a different value", warning: "kept_only_replaced"},
		{name: "omitted", value: "a different value", omit: true},
		{name: "missing", warning: "earlier_settings_left_out"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.value == "" {
				for _, file := range []string{card, ".fixture/Profiles/card-other.cfg"} {
					if err := os.Remove(filepath.Join(home, filepath.FromSlash(file))); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				putHome(t, home, map[string]string{card: tc.value, ".fixture/Profiles/card-other.cfg": tc.value})
			}
			flags := CaptureFlags{Manifest: earlier.Path, Update: true}
			if tc.omit {
				flags.WithoutKept = keptFixtureModule
			}
			updated := captureKeptFixture(t, capture, flags)
			wantPresent := tc.value != "" && !tc.omit
			if got := slices.Contains(updated.Entries, "configs/fixture/Profiles/card-example.cfg"); got != wantPresent {
				t.Errorf("card file in updated save = %t, want %t", got, wantPresent)
			}
			warnings := keptOnlyWarnings(updated)
			if tc.warning == "" {
				if len(warnings) != 0 {
					t.Errorf("unexpected warnings: %+v", warnings)
				}
			} else if len(warnings) != 1 || warnings[0].Code != tc.warning || !strings.Contains(warnings[0].Message, "Fixture Editor") ||
				!strings.Contains(warnings[0].Message, "earlier save") ||
				(tc.warning == "earlier_settings_left_out" && !strings.Contains(warnings[0].Message, "card-example.cfg")) {
				t.Errorf("wanted one %q warning naming the affected settings and earlier save, got %+v", tc.warning, warnings)
			}
		})
	}
}
