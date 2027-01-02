// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const madeByVolunteers = "Volunteers maintain the Chocolatey package, not the maker."

// folders are the variables that modules name. A run on Windows must not find the real ones of that computer.
var folders = []string{"APPDATA", "LOCALAPPDATA", "ProgramData", "ProgramFiles", "ProgramFiles(x86)", "PUBLIC", "USERPROFILE"}

// readableCatalog is the shipped catalogue with paths that this system can read. It reads no registry, because on
// Windows that is the real one of the computer that runs the tests.
func readableCatalog(t *testing.T) map[string]*modules.Module {
	t.Helper()
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	readable := strings.NewReplacer()
	if runtime.GOOS != "windows" {
		readable = strings.NewReplacer("%LOCALAPPDATA%", "$LOCALAPPDATA", "%APPDATA%", "$APPDATA", "%ProgramFiles%", "$ProgramFiles", "%USERPROFILE%", "$USERPROFILE", `\`, "/")
	}
	for id, m := range catalog {
		module := *m
		module.Matches.PathExists = slices.Clone(m.Matches.PathExists)
		for i, path := range module.Matches.PathExists {
			module.Matches.PathExists[i] = readable.Replace(path)
		}
		if m.Capture != nil {
			capture := *m.Capture
			capture.Files, capture.RegistryKeys, capture.RegistryValues = slices.Clone(capture.Files), nil, nil
			for i, file := range capture.Files {
				capture.Files[i].Source = readable.Replace(file.Source)
			}
			module.Capture = &capture
		}
		if m.Secrets != nil {
			secrets := *m.Secrets
			secrets.Files = slices.Clone(secrets.Files)
			for i, path := range secrets.Files {
				secrets.Files[i] = readable.Replace(path)
			}
			secrets.WithoutLogin = modules.CloneFilesWithoutLogin(secrets.WithoutLogin)
			for i, rule := range secrets.WithoutLogin {
				secrets.WithoutLogin[i].File = readable.Replace(rule.File)
			}
			module.Secrets = &secrets
		}
		catalog[id] = &module
	}
	return catalog
}

// emptyComputer is an empty Windows computer. Its fields can change between two commands.
type emptyComputer struct {
	t             *testing.T
	home          string
	choco, winget *laneTestDriver
	approved      bool // Chocolatey is there, or the person allows it
	setups        int  // how often a command asked for Chocolatey
	listed        []arp.Entry
	outcome       string // of the last apply
}

func onEmptyComputer(t *testing.T, catalog map[string]*modules.Module, run func(pc *emptyComputer)) {
	t.Helper()
	pc := &emptyComputer{t: t, approved: true,
		choco:  &laneTestDriver{name: "chocolatey", installed: map[string]bool{}},
		winget: &laneTestDriver{name: "winget", installed: map[string]bool{}}}
	pc.moveHome()
	placeOnHostOS(t, "windows")
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	root, publishers := t.TempDir(), map[string][]string{}
	for id := range catalog {
		publishers[id] = []string{listedAs(id).Publisher}
	}
	facts, err := json.Marshal(map[string]any{"version": 1, "publishers": publishers})
	if err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, root, "catalog/app-facts.json", string(facts))
	placement, module, repo, setup, inventory, capture := loadPlacementCatalogFn, loadModuleCatalogFn, resolveRepoRootFn, bootstrapBackendsFn, readARPInventoryFn, captureGOOSFn
	t.Cleanup(func() {
		loadPlacementCatalogFn, loadModuleCatalogFn, resolveRepoRootFn, bootstrapBackendsFn, readARPInventoryFn, captureGOOSFn = placement, module, repo, setup, inventory, capture
	})
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	loadModuleCatalogFn = func(string) (map[string]*modules.Module, error) {
		return modules.FilterCatalogForPlatform(catalog, "windows"), nil
	}
	resolveRepoRootFn = func() string { return root }
	captureGOOSFn = func() string { return "windows" }
	readARPInventoryFn = func() []arp.Entry { return pc.listed }
	bootstrapBackendsFn = func([]bootstrap.Backend, bool, Consent, *events.Emitter) (map[bootstrap.Backend]bool, *envelope.Error) {
		pc.setups++
		return map[bootstrap.Backend]bool{bootstrap.BackendChocolatey: pc.approved}, nil
	}
	withNamedDriverLanes(t, map[string]driver.Driver{"winget": pc.winget, "chocolatey": pc.choco}, nil, func() { run(pc) })
}

// installs are the packages that the runs installed, such as "winget:Vendor.Player".
func (pc *emptyComputer) installs() (packs []string) {
	for _, d := range []*laneTestDriver{pc.choco, pc.winget} {
		for _, ref := range d.installCalls {
			packs = append(packs, d.name+":"+ref)
		}
	}
	slices.Sort(packs)
	return packs
}

// moveHome gives the computer other, empty folders.
func (pc *emptyComputer) moveHome() {
	pc.home = pc.t.TempDir()
	for _, name := range folders {
		pc.t.Setenv(name, filepath.Join(pc.home, name))
	}
}

// put writes files of an app, such as a restore or the app itself does.
func (pc *emptyComputer) put(files ...string) { putFiles(pc.t, pc.home, files...) }

func putFiles(t *testing.T, home string, files ...string) {
	t.Helper()
	for _, name := range files {
		file := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("example"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (pc *emptyComputer) write(name string, v any) string {
	pc.t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		pc.t.Fatal(err)
	}
	path := filepath.Join(pc.t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		pc.t.Fatal(err)
	}
	return path
}

// handRow is what plan, apply and verify say of one app in the same words.
type handRow struct {
	Driver, Ref, Status, Message string
	Mapping                      *PlatformMapping
}

func one(t *testing.T, rows map[string]handRow, id string) handRow {
	t.Helper()
	row, ok := rows[id]
	if !ok {
		t.Fatalf("no row %s: %v", id, slices.Collect(maps.Keys(rows)))
	}
	return row
}

func (pc *emptyComputer) plan(flags PlanFlags) map[string]handRow {
	pc.t.Helper()
	raw, failure := RunPlan(flags)
	if failure != nil {
		pc.t.Fatalf("plan: %+v", failure)
	}
	rows := map[string]handRow{}
	for _, a := range raw.(*PlanResult).Actions {
		status := a.CurrentStatus
		if a.PlannedAction == "install" {
			status = "to_install"
		}
		rows[a.ID] = handRow{a.Driver, a.Ref, status, a.Message, a.Mapping}
	}
	return rows
}

func (pc *emptyComputer) apply(flags ApplyFlags) map[string]handRow {
	pc.t.Helper()
	raw, failure := RunApply(flags)
	if failure != nil {
		pc.t.Fatalf("apply: %+v", failure)
	}
	pc.outcome = raw.(*ApplyResult).Outcome
	rows := map[string]handRow{}
	for _, a := range raw.(*ApplyResult).Actions {
		rows[a.ID] = handRow{a.Driver, derefRef(a.Ref), a.Status, a.Message, a.Mapping}
	}
	return rows
}

func (pc *emptyComputer) verify(flags VerifyFlags) map[string]handRow {
	pc.t.Helper()
	raw, failure := RunVerify(flags)
	if failure != nil {
		pc.t.Fatalf("verify: %+v", failure)
	}
	rows := map[string]handRow{}
	for _, r := range raw.(*VerifyResult).Results {
		if r.Type == "app" {
			rows[r.ID] = handRow{r.Driver, r.Ref, r.Status, r.Message, r.Mapping}
		}
	}
	return rows
}

// oldComputer saves a Windows computer with these files and these entries in its uninstall list.
func oldComputer(t *testing.T, catalog map[string]*modules.Module, listed []arp.Entry, files ...string) (saved manifest.Manifest) {
	t.Helper()
	t.Run("save", func(t *testing.T) {
		home := t.TempDir()
		for _, name := range folders {
			t.Setenv(name, filepath.Join(home, name))
		}
		putFiles(t, home, files...)
		withCaptureEnumerators(t, map[string]fakeInstalledEnumerator{
			"winget":     {packages: []driver.InstalledPackage{{Ref: "Vendor.Player", DisplayName: "Player", Version: "3.0", Source: "winget", InventoryRelationshipKnown: true}}},
			"chocolatey": {},
		}, nil)
		readARPInventoryFn = func() []arp.Entry { return listed }
		withCaptureCatalogLoader(t, catalog, nil)
		path, _, failed := capturing(t, CaptureFlags{})
		if failed != nil {
			t.Fatalf("%+v", failed)
		}
		if err := json.Unmarshal(manifest.StripJsoncComments(readCaptureManifestBytes(t, path)), &saved); err != nil {
			t.Fatal(err)
		}
	})
	return saved
}

// savedRowID is the ID of the app that saved has by this name.
func savedRowID(t *testing.T, saved manifest.Manifest, name string) string {
	t.Helper()
	at := slices.IndexFunc(saved.Apps, func(a manifest.App) bool { return a.DisplayName == name })
	if at < 0 {
		t.Fatalf("the save does not have %s", name)
	}
	return saved.Apps[at].ID
}

func listedAs(name string) arp.Entry {
	key := strings.ReplaceAll(name, " ", "")
	return arp.Entry{LocalIdentifier: `ARP\Machine\X64\` + key, Key: key, DisplayName: name, DisplayVersion: "1.0", Publisher: "Example"}
}

// The person allows Chocolatey only after the first run has put the settings there, or the
// installation fails once. The settings must not count as the app.
func TestAnAppInstalledByHandComesInTheSecondRun(t *testing.T) {
	catalog := readableCatalog(t)
	const id = "keypirinha_is1"
	settings := "APPDATA/Keypirinha/User/Keypirinha.ini"
	entry := listedAs("Keypirinha 2.27")
	entry.Key = "Keypirinha_is1"
	saved := oldComputer(t, catalog, []arp.Entry{entry}, settings)
	if !slices.Contains(saved.ConfigModules, "apps.keypirinha") || !slices.ContainsFunc(saved.Apps, func(a manifest.App) bool { return a.ID == id }) {
		t.Fatalf("the save does not know the app: %v %+v", saved.ConfigModules, saved.Apps)
	}

	for name, first := range map[string]struct {
		approved bool
		result   *driver.InstallResult
		status   string
	}{
		"Chocolatey not allowed yet": {false, nil, driver.StatusSkipped},
		"installation failed":        {true, &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonInstallFailed, Message: "example"}, driver.StatusFailed},
	} {
		t.Run(name, func(t *testing.T) {
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				path := pc.write("saved.jsonc", nil)
				putFiles(t, filepath.Dir(path), "configs/keypirinha/Keypirinha.ini")
				file := saved
				file.Restore = []manifest.RestoreEntry{{Type: "copy", Source: "./configs/keypirinha/Keypirinha.ini", Target: filepath.Join(pc.home, filepath.FromSlash(settings)), Backup: true, Optional: true, FromModule: "apps.keypirinha"}}
				data, err := json.Marshal(file)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o644); err != nil {
					t.Fatal(err)
				}

				pc.approved, pc.choco.installResult = first.approved, first.result
				if row := one(t, pc.apply(ApplyFlags{Manifest: path, EnableRestore: true}), id); row.Status != first.status || row.Ref != "keypirinha" {
					t.Errorf("first run: %+v", row)
				}
				if _, err := os.Stat(filepath.Join(pc.home, filepath.FromSlash(settings))); err != nil {
					t.Fatalf("the first run did not put the settings there: %v", err)
				}

				pc.approved, pc.choco.installResult, pc.choco.installCalls, pc.choco.installed = true, nil, nil, map[string]bool{}
				row := one(t, pc.apply(ApplyFlags{Manifest: path, EnableRestore: true, BootstrapBackends: true}), id)
				if row.Status != driver.StatusInstalled || !slices.Equal(pc.choco.installCalls, []string{"keypirinha"}) {
					t.Errorf("second run: %+v, installs %v", row, pc.choco.installCalls)
				}
				if row = one(t, pc.verify(VerifyFlags{Manifest: path}), id); row.Status != "pass" || row.Driver != "chocolatey" || row.Ref != "keypirinha" {
					t.Errorf("verify: %+v", row)
				}
			})
		})
	}
}

// Settings stay when somebody removes an app, so they show no app: neither on the computer that
// made the save nor on this one.
func TestLeftOverSettingsAreAnOffer(t *testing.T) {
	catalog := readableCatalog(t)
	for id, app := range map[string]struct{ driver, ref, settings string }{
		"keypirinha":  {"chocolatey", "keypirinha", "APPDATA/Keypirinha/User/Keypirinha.ini"},
		"staxrip":     {"chocolatey", "staxrip", "APPDATA/StaxRip/Settings.dat"},
		"antidupl":    {"chocolatey", "antidupl", "LOCALAPPDATA/AntiDupl.NET/user/profiles/example.xml"},
		"ghidra":      {"chocolatey", "ghidra", "APPDATA/ghidra/ghidra_12.2_PUBLIC/preferences USERPROFILE/ghidra_scripts/Example.java"},
		"fences":      {"winget", "Stardock.Fences.5", "APPDATA/Stardock/Fences/snapshot.xml"},
		"starship":    {"winget", "Starship.Starship", "USERPROFILE/.config/starship.toml"},
		"claude-code": {"winget", "Anthropic.ClaudeCode", "USERPROFILE/.claude/CLAUDE.md"},
		"mpv":         {"winget", "mpv-player.mpv-CI.MSVC", "APPDATA/mpv/mpv.conf APPDATA/mpv/input.conf"}, // the first shows mpv, and only the second is saved
	} {
		t.Run(id, func(t *testing.T) {
			saved := oldComputer(t, catalog, nil, strings.Fields(app.settings)...)
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				path := pc.write("saved.jsonc", saved)
				offered := func(where string, row handRow) {
					t.Helper()
					m := row.Mapping
					if row.Status != driver.StatusSkipped || m == nil || len(m.Suggestions) != 1 || m.SourceID != app.driver+":"+app.ref || m.Reason != modules.ReasonNoPackageIdentity {
						t.Fatalf("%s: no offer: %+v %+v", where, row, m)
					}
					offer := m.Suggestions[0]
					if offer.ID != id || !offer.SameApp || offer.Install == nil || offer.Install.Driver != app.driver || offer.Install.Ref != app.ref {
						t.Errorf("%s: another offer: %+v %+v", where, offer, offer.Install)
					}
					if offer.Note == "" || app.driver == "chocolatey" && !strings.Contains(offer.Note, madeByVolunteers) || !strings.Contains(row.Message, offer.Note) {
						t.Errorf("%s: the note is %q, the message %q", where, offer.Note, row.Message)
					}
				}
				for _, there := range []bool{false, true} { // the settings, as after a restore
					if there {
						pc.put(strings.Fields(app.settings)...)
					}
					where := fmt.Sprintf("settings there %v", there)
					offered("plan, "+where, one(t, pc.plan(PlanFlags{Manifest: path}), id))
					offered("apply, "+where, one(t, pc.apply(ApplyFlags{Manifest: path}), id))
					offered("verify, "+where, one(t, pc.verify(VerifyFlags{Manifest: path}), id))
				}
				if calls := slices.Concat(pc.choco.installCalls, slices.DeleteFunc(slices.Clone(pc.winget.installCalls), func(ref string) bool { return ref == "Vendor.Player" })); len(calls) != 0 {
					t.Fatalf("installed without a choice: %v", calls)
				}

				chosen := pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": map[string]any{app.driver + ":" + app.ref: map[string]any{"alternative": id}}})
				row := one(t, pc.apply(ApplyFlags{Manifest: path, Choices: chosen}), id)
				if row.Status != driver.StatusInstalled || row.Driver != app.driver || row.Ref != app.ref || row.Mapping == nil || row.Mapping.Class != modules.ClassExact || row.Mapping.Alternative != id {
					t.Fatalf("the chosen app: %+v %+v", row, row.Mapping)
				}
				if len(row.Mapping.Suggestions) != 1 {
					t.Error("the person cannot take the choice back")
				}
				for _, choices := range []string{chosen, ""} { // the package manager knows the app now
					if row = one(t, pc.verify(VerifyFlags{Manifest: path, Choices: choices}), id); row.Status != "pass" || row.Driver != app.driver || row.Ref != app.ref {
						t.Errorf("verify after the installation, choices %q: %+v", choices, row)
					}
				}
			})
		})
	}
}

// The package depends on the row alone, not on the settings of other apps beside it.
func TestAnUninstallEntryIsEnoughForThePackage(t *testing.T) {
	catalog := readableCatalog(t)
	for name, app := range map[string]struct{ driver, ref, note string }{
		"Keypirinha 2.27": {"chocolatey", "keypirinha", madeByVolunteers},
		"AntiDupl":        {"chocolatey", "antidupl", madeByVolunteers},
		"Fences 5":        {"winget", "Stardock.Fences.5", ""},
		// Installers write these names
		"FileZilla Client 3.60.2": {"chocolatey", "filezilla", madeByVolunteers},
		"PowerToys (Preview) x64": {"winget", "Microsoft.PowerToys", ""},
		"Zotero 6":                {"winget", "DigitalScholar.Zotero", ""},
	} {
		t.Run(name, func(t *testing.T) {
			saved := oldComputer(t, catalog, []arp.Entry{listedAs(name)})
			at := slices.IndexFunc(saved.Apps, func(a manifest.App) bool { return a.DisplayName == name })
			if at < 0 || len(saved.ConfigModules) != 0 {
				t.Fatalf("the save has %+v and settings of %v", saved.Apps, saved.ConfigModules)
			}
			id := saved.Apps[at].ID
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				var before *PlatformMapping
				for _, beside := range [][]string{nil, {"apps.git"}} {
					file := saved
					file.ConfigModules = beside
					path := pc.write("saved.jsonc", file)
					row := one(t, pc.plan(PlanFlags{Manifest: path}), id)
					m := row.Mapping
					if row.Status != "to_install" || row.Driver != app.driver || row.Ref != app.ref || m == nil || m.Class != modules.ClassExact || !strings.Contains(m.Note, app.note) {
						t.Fatalf("beside %v: %+v %+v", beside, row, m)
					}
					if before != nil && !reflect.DeepEqual(before, m) {
						t.Errorf("another answer beside %v: %+v, was %+v", beside, m, before)
					}
					before = m
				}
				path := pc.write("saved.jsonc", saved)
				if row := one(t, pc.apply(ApplyFlags{Manifest: path}), id); row.Status != driver.StatusInstalled || row.Mapping == nil || !strings.Contains(row.Mapping.Note, app.note) {
					t.Errorf("apply: %+v %+v", row, row.Mapping)
				}
				if row := one(t, pc.verify(VerifyFlags{Manifest: path}), id); row.Status != "pass" || row.Driver != app.driver || row.Ref != app.ref || row.Mapping == nil || !strings.Contains(row.Mapping.Note, app.note) {
					t.Errorf("verify: %+v %+v", row, row.Mapping)
				}
			})
		})
	}
}

// A plan for another computer says the same wherever somebody asks for it.
func TestPlanForWindowsLooksAtNothingHere(t *testing.T) {
	catalog := readableCatalog(t)
	apo := listedAs("Equalizer APO")
	saved := oldComputer(t, catalog, []arp.Entry{apo}, "ProgramFiles/EqualizerAPO/config/config.txt", "APPDATA/Keypirinha/User/Keypirinha.ini")
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		path := pc.write("saved.jsonc", saved)
		empty := pc.plan(PlanFlags{Manifest: path, Target: "windows"})
		if row := one(t, empty, "equalizerapo"); row.Status != "to_install" || row.Ref != "equalizerapo" {
			t.Errorf("an app of the uninstall list: %+v", row)
		}
		if row := one(t, empty, "keypirinha"); row.Status != driver.StatusSkipped || row.Mapping == nil || len(row.Mapping.Suggestions) != 1 {
			t.Errorf("an app with only settings: %+v", row)
		}
		pc.put("ProgramFiles/EqualizerAPO/Editor.exe", "ProgramFiles/EqualizerAPO/config/config.txt", "APPDATA/Keypirinha/User/Keypirinha.ini")
		pc.listed = []arp.Entry{apo, listedAs("Keypirinha 2.27")}
		pc.choco.installed["keypirinha"], pc.choco.installed["equalizerapo"] = true, true
		if full := pc.plan(PlanFlags{Manifest: path, Target: "windows"}); !reflect.DeepEqual(empty, full) {
			t.Errorf("a computer that has the apps gives another plan:\n%+v\n%+v", empty, full)
		}
		if pc.setups != 0 {
			t.Error("a plan for another computer asked for Chocolatey here")
		}
	})
}

// A copy that a person installed by hand here is in the uninstall list, and no package manager
// is needed to see it. Another program with the name of the app is no copy.
func TestAnAppOfTheUninstallListIsHere(t *testing.T) {
	catalog := readableCatalog(t)
	for name, saved := range map[string]manifest.Manifest{
		"saved with its uninstall entry": oldComputer(t, catalog, []arp.Entry{listedAs("Equalizer APO")}),
		"saved with its settings only":   oldComputer(t, catalog, nil, "ProgramFiles/EqualizerAPO/config/config.txt"),
	} {
		id := "equalizerapo"
		if len(saved.ConfigModules) != 0 {
			id = "equalizer-apo"
		}
		for entry, here := range map[arp.Entry]bool{
			{Key: "EqualizerAPO_x64", Publisher: "EXAMPLE Ltd."}:              true,
			{Key: "EqualizerAPO_x64"}:                                         true,
			{Key: "EqualizerAPO_x64", Publisher: "Another"}:                   false,
			{Key: "Steam App 12", Publisher: "Example"}:                       false,
			{Key: "0123456789abcdef0123456789abcdef", Publisher: "Example"}:   false,
			{Key: "0123456789abcdef0123456789abcdef", Publisher: `A\Browser`}: false,
		} {
			t.Run(name+", here "+entry.Key+" of "+entry.Publisher, func(t *testing.T) {
				entry.DisplayName, entry.DisplayVersion = "Equalizer APO", "2.0"
				onEmptyComputer(t, catalog, func(pc *emptyComputer) {
					pc.approved, pc.listed = here == false, []arp.Entry{entry}
					path := pc.write("saved.jsonc", saved)
					planned := one(t, pc.plan(PlanFlags{Manifest: path}), id)
					applied := one(t, pc.apply(ApplyFlags{Manifest: path}), id)
					verified := one(t, pc.verify(VerifyFlags{Manifest: path}), id)
					if here {
						for command, row := range map[string]handRow{"plan": planned, "apply": applied, "verify": verified} {
							if row.Status != "present" && row.Status != "pass" || row.Driver != "chocolatey" || row.Ref != "equalizerapo" {
								t.Errorf("%s: %+v", command, row)
							}
						}
						if pc.setups != 0 || len(pc.choco.installCalls) != 0 {
							t.Errorf("asked for Chocolatey %d times, installed %v", pc.setups, pc.choco.installCalls)
						}
						return
					}
					// Everything is as on a computer that does not have the other program.
					pc.listed, pc.choco.installed, pc.choco.installCalls = nil, map[string]bool{}, nil
					if row := one(t, pc.plan(PlanFlags{Manifest: path}), id); !reflect.DeepEqual(row, planned) || row.Status == "present" {
						t.Errorf("plan: %+v, want %+v", planned, row)
					}
					if row := one(t, pc.apply(ApplyFlags{Manifest: path}), id); !reflect.DeepEqual(row, applied) || row.Status == "present" {
						t.Errorf("apply: %+v, want %+v", applied, row)
					}
					if row := one(t, pc.verify(VerifyFlags{Manifest: path}), id); !reflect.DeepEqual(row, verified) {
						t.Errorf("verify: %+v, want %+v", verified, row)
					}
				})
			})
		}
	}
}

// Someone who writes a manual app decides that Endstate does not install it.
func TestAManualAppOfAPersonStaysManual(t *testing.T) {
	onEmptyComputer(t, readableCatalog(t), func(pc *emptyComputer) {
		pc.put("APPDATA/Keypirinha/User/Keypirinha.ini")
		path := pc.write("saved.jsonc", manifest.Manifest{Version: 1, Name: "example", Apps: []manifest.App{
			{ID: "keypirinha", DisplayName: "Keypirinha", Manual: &manifest.ManualApp{VerifyPath: filepath.Join(pc.home, "tools", "keypirinha.exe")}},
		}})
		if row := one(t, pc.plan(PlanFlags{Manifest: path}), "keypirinha"); row.Driver != "manual" || row.Mapping != nil {
			t.Errorf("%+v", row)
		}
	})
}

// modulesByHand is every module that the rule reaches: it names one Windows package itself. The
// table of the change that brought the rule shows the same. settings says that a save can bring an
// offer by the settings alone. own are names of the app itself in an uninstall list, and other are
// entries of another edition and of another program.
var modulesByHand = map[string]struct {
	pack       string
	settings   bool
	own, other string
}{
	"apps.7zip":                   {"winget:7zip.7zip", false, "7-Zip", "7-Zip Beta, 7-Zip Theme Manager"},
	"apps.aimp":                   {"winget:AIMP.AIMP", true, "AIMP", "AIMP Portable, AIMP Skin Pack"},
	"apps.alacritty":              {"winget:Alacritty.Alacritty", true, "Alacritty", "Alacritty Nightly, Alacritty Theme Pack"},
	"apps.anki":                   {"winget:Anki.Anki", false, "Anki, Anki Launcher", "Anki Beta, Anki Add-on Manager"},
	"apps.antidupl":               {"chocolatey:antidupl", true, "AntiDupl.NET, AntiDupl", "AntiDupl.NET Portable, AntiDupl.NET Plugins"},
	"apps.anydesk":                {"winget:AnyDesk.AnyDesk", false, "AnyDesk", "AnyDesk Custom Client, AnyDesk Printer Driver"},
	"apps.audacity":               {"winget:Audacity.Audacity", true, "Audacity", "Audacity Alpha, Audacity FFmpeg Import Library"},
	"apps.brave":                  {"winget:Brave.Brave", false, "Brave", "Brave Beta, Brave Nightly"},
	"apps.calibre":                {"winget:calibre.calibre", true, "calibre", "calibre Portable, calibre Web Library"},
	"apps.claude-code":            {"winget:Anthropic.ClaudeCode", true, "Claude Code", "Claude Code Beta, Claude Code Router"},
	"apps.claude-desktop":         {"winget:Anthropic.Claude", false, "Claude", "Claude Nightly, Claude Usage Monitor"},
	"apps.code-blocks":            {"winget:CodeBlocks.CodeBlocks", false, "CodeBlocks, Code::Blocks", "Code::Blocks Portable, Code::Blocks Plugin Pack"},
	"apps.cursor":                 {"winget:Anysphere.Cursor", true, "Cursor, Cursor (User)", "Cursor Nightly, Cursor Pack"},
	"apps.darktable":              {"winget:darktable.darktable", true, "darktable", "darktable Nightly, darktable Style Pack"},
	"apps.digikam":                {"winget:KDE.digiKam", false, "digiKam", "digiKam Beta, digiKam Plugin Pack"},
	"apps.discord":                {"winget:Discord.Discord", false, "Discord", "Discord PTB, Discord Canary"},
	"apps.equalizer-apo":          {"chocolatey:equalizerapo", true, "Equalizer APO", "Equalizer APO Portable, Equalizer APO Preset Loader"},
	"apps.faststone-image-viewer": {"winget:FastStone.Viewer", false, "FastStone Image Viewer", "FastStone Image Viewer Portable, FastStone Capture"},
	"apps.fences":                 {"winget:Stardock.Fences.5", true, "Fences, Stardock Fences", "Fences 5 Business Edition, Fences 3, Stardock Fences|3.0.9, Fences Layout Backup"},
	"apps.ffmpeg":                 {"winget:Gyan.FFmpeg", false, "FFmpeg", "FFmpeg Free, FFmpeg Batch Converter"},
	"apps.filezilla":              {"chocolatey:filezilla", true, "FileZilla, FileZilla Client", "FileZilla Pro, FileZilla Server"},
	"apps.firefox":                {"winget:Mozilla.Firefox", false, "Mozilla Firefox", "Mozilla Firefox ESR, Firefox Developer Edition"},
	"apps.foobar2000":             {"winget:PeterPawlowski.foobar2000", true, "foobar2000", "foobar2000 v2.27 beta 1, Free Encoder Pack for foobar2000"},
	"apps.ghidra":                 {"chocolatey:ghidra", true, "Ghidra", "Ghidra Portable, Ghidra Extensions"},
	"apps.github-cli":             {"winget:GitHub.cli", true, "GitHub CLI", "GitHub CLI Beta, GitHub Desktop"},
	"apps.google-chrome":          {"winget:Google.Chrome", false, "Google Chrome", "Google Chrome Beta, Google Chrome Canary, Chrome Remote Desktop Host"},
	"apps.gradle":                 {"chocolatey:gradle", false, "Gradle", "Gradle Enterprise, Gradle Profiler"},
	"apps.heroic":                 {"winget:HeroicGamesLauncher.HeroicGamesLauncher", false, "Heroic, Heroic Games Launcher", "Heroic Beta, Heroic Games Launcher Theme Pack"},
	"apps.inkscape":               {"winget:Inkscape.Inkscape", true, "Inkscape", "Inkscape Beta, Inkscape Extension Pack"},
	"apps.intellij-idea":          {"winget:JetBrains.IntelliJIDEA", false, "IntelliJ IDEA", "IntelliJ IDEA Community Edition 2024.3.1, IntelliJ IDEA Plugin Kit"},
	"apps.irfanview":              {"winget:IrfanSkiljan.IrfanView", false, "IrfanView", "IrfanView Portable, IrfanView PlugIns"},
	"apps.itunes":                 {"winget:Apple.iTunes", false, "iTunes", "iTunes Beta, iTunes Backup Extractor"},
	"apps.kdenlive":               {"winget:KDE.Kdenlive", true, "Kdenlive", "Kdenlive Portable, Kdenlive Title Pack"},
	"apps.keepassxc":              {"winget:KeePassXCTeam.KeePassXC", false, "KeePassXC", "KeePassXC Snapshot, KeePassXC Browser Extension"},
	"apps.keypirinha":             {"chocolatey:keypirinha", true, "Keypirinha", "Keypirinha Portable, Keypirinha Package Control"},
	"apps.kodi":                   {"winget:XBMCFoundation.Kodi", true, "Kodi", "Kodi Nightly, Kodi Remote Control"},
	"apps.kopia":                  {"winget:Kopia.KopiaUI", false, "KopiaUI, Kopia", "KopiaUI Portable, Kopia Server Monitor"},
	"apps.krita":                  {"winget:KDE.Krita", true, "Krita", "Krita Plus, Krita Shell Extension"},
	"apps.libreoffice":            {"winget:TheDocumentFoundation.LibreOffice", true, "LibreOffice", "LibreOfficeDev, LibreOffice 26.8 Help Pack (German), LibreOffice SDK"},
	"apps.mailbird":               {"winget:Mailbird.Mailbird", false, "Mailbird", "Mailbird Beta, Mailbird Backup Tool"},
	"apps.mailspring":             {"winget:Foundry376.Mailspring", true, "Mailspring", "Mailspring Beta, Mailspring Theme Pack"},
	"apps.makemkv":                {"winget:GuinpinSoft.MakeMKV", false, "MakeMKV", "MakeMKV Beta, MakeMKV Automation Tool"},
	"apps.maven":                  {"chocolatey:maven", false, "Apache Maven, Maven", "Apache Maven Portable, Apache Maven Daemon"},
	"apps.mediainfo":              {"winget:MediaArea.MediaInfo.GUI", true, "MediaInfo", "MediaInfo CLI, MediaInfo Explorer Extension"},
	"apps.mkvtoolnix":             {"winget:MoritzBunkus.MKVToolNix", true, "MKVToolNix", "MKVToolNix Portable, MKVToolNix Batch Tool"},
	"apps.mp3tag":                 {"winget:FlorianHeidenreich.Mp3tag", true, "Mp3tag", "Mp3tag Beta, Mp3tag Web Sources"},
	"apps.mpc-be":                 {"winget:MPC-BE.MPC-BE", false, "MPC-BE", "MPC-BE Beta, MPC-BE Shell Extension"},
	"apps.mpc-hc":                 {"winget:clsid2.mpc-hc", false, "MPC-HC", "MPC-HC Nightly, MPC-HC Icon Library"},
	"apps.mpv":                    {"winget:mpv-player.mpv-CI.MSVC", true, "mpv", "mpv Portable, mpv Thumbnailer"},
	"apps.msi-afterburner":        {"winget:Guru3D.Afterburner", true, "MSI Afterburner", "MSI Afterburner Beta, MSI Afterburner Skin Pack"},
	"apps.mullvad-browser":        {"winget:MullvadVPN.MullvadBrowser", true, "Mullvad Browser", "Mullvad Browser Alpha, Mullvad Browser Extension"},
	"apps.musescore":              {"winget:Musescore.Musescore", false, "MuseScore Studio, MuseScore", "MuseScore Studio Portable, MuseScore Sound Pack"},
	"apps.nextcloud":              {"winget:Nextcloud.NextcloudDesktop", true, "Nextcloud", "Nextcloud Beta, Nextcloud Talk"},
	"apps.notepad-plus-plus":      {"winget:Notepad++.Notepad++", true, "Notepad++", "Notepad, Notepad++ Plugin Pack"},
	"apps.obsidian":               {"winget:Obsidian.Obsidian", true, "Obsidian", "Obsidian Beta, Obsidian Web Clipper"},
	"apps.onlyoffice-desktop":     {"winget:ONLYOFFICE.DesktopEditors", false, "ONLYOFFICE, ONLYOFFICE Desktop Editors", "ONLYOFFICE Document Server, ONLYOFFICE Desktop Editors Enterprise"},
	"apps.openshot":               {"winget:OpenShot.OpenShot", true, "OpenShot Video Editor, OpenShot", "OpenShot Video Editor Daily Build, OpenShot Title Pack"},
	"apps.paint-net":              {"winget:dotPDN.PaintDotNet", true, "paint.net", "paint.net Portable, paint.net Plugin Pack"},
	"apps.pdf-xchange-editor":     {"winget:TrackerSoftware.PDF-XChangeEditor", false, "PDF-XChange Editor", "PDF-XChange Editor Plus, PDF-XChange Standard"},
	"apps.peazip":                 {"winget:Giorgiotani.Peazip", false, "PeaZip", "PeaZip Portable, PeaZip Theme Pack"},
	"apps.pidgin":                 {"winget:Pidgin.Pidgin", true, "Pidgin", "Pidgin Portable, Pidgin Skype Plugin"},
	"apps.playnite":               {"winget:Playnite.Playnite", true, "Playnite", "Playnite Portable, Playnite Extension Pack"},
	"apps.potplayer":              {"winget:Daum.PotPlayer", false, "PotPlayer", "PotPlayer Beta, PotPlayer Codec Pack"},
	"apps.powertoys":              {"winget:Microsoft.PowerToys", false, "PowerToys, PowerToys (Preview)", "PowerToys Portable, PowerToys Run Plugins"},
	"apps.prism-launcher":         {"winget:PrismLauncher.PrismLauncher", false, "Prism Launcher, PrismLauncher", "Prism Launcher Portable, Prism Launcher Mod Pack"},
	"apps.putty":                  {"winget:PuTTY.PuTTY", false, "PuTTY, PuTTY release", "PuTTY Tray, PuTTY Session Manager"},
	"apps.pycharm-professional":   {"winget:JetBrains.PyCharm", false, "PyCharm Professional, PyCharm", "PyCharm Community Edition 2024.3.1, PyCharm Plugin Kit"},
	"apps.revo-uninstaller":       {"winget:RevoUninstaller.RevoUninstaller", false, "Revo Uninstaller", "Revo Uninstaller Pro, Revo Registry Cleaner"},
	"apps.rustdesk":               {"chocolatey:rustdesk", false, "RustDesk", "RustDesk Pro, RustDesk Printer Driver"},
	"apps.shotcut":                {"winget:Meltytech.Shotcut", true, "Shotcut", "Shotcut Portable, Shotcut Template Pack"},
	"apps.sigma-file-manager":     {"winget:AlekseyHoffman.SigmaFileManager", true, "Sigma File Manager", "Sigma File Manager Portable, Sigma File Manager Extensions"},
	"apps.signal":                 {"winget:OpenWhisperSystems.Signal", false, "Signal", "Signal Beta, Signal Backup Reader"},
	"apps.slack":                  {"winget:SlackTechnologies.Slack", false, "Slack", "Slack Beta, Slack Export Viewer"},
	"apps.smplayer":               {"winget:SMPlayer.SMPlayer", true, "SMPlayer", "SMPlayer Portable, SMPlayer Skins"},
	"apps.snipaste":               {"winget:liule.Snipaste", true, "Snipaste", "Snipaste Pro, Snipaste Language Pack"},
	"apps.spotify":                {"winget:Spotify.Spotify", false, "Spotify", "Spotify Beta, Spotify Lyrics Plugin"},
	"apps.starship":               {"winget:Starship.Starship", true, "Starship, starship", "Starship Nightly, Starship Theme Pack"},
	"apps.staxrip":                {"chocolatey:staxrip", true, "StaxRip", "StaxRip Portable, StaxRip Templates"},
	"apps.steam":                  {"winget:Valve.Steam", false, "Steam", "Steam Beta, SteamVR, Steam Achievement Manager"},
	"apps.sumatra-pdf":            {"winget:SumatraPDF.SumatraPDF", false, "SumatraPDF", "SumatraPDF Portable, SumatraPDF Browser Plugin"},
	"apps.syncthing":              {"winget:Syncthing.Syncthing", false, "Syncthing", "Syncthing Portable, Syncthing Tray, SyncTrayzor (x64) version 1.1.29"},
	"apps.tabby":                  {"winget:Eugeny.Tabby", true, "Tabby", "Tabby Nightly, Tabby Plugin Pack"},
	"apps.treesize-free":          {"winget:JAMSoftware.TreeSize.Free", false, "TreeSize Free", "TreeSize, TreeSize Professional"},
	"apps.vscode":                 {"winget:Microsoft.VisualStudioCode", true, "Microsoft Visual Studio Code, Microsoft Visual Studio Code (User)", "Microsoft Visual Studio Code Insiders, Microsoft Visual Studio Code Insiders (User)"},
	"apps.vscodium":               {"winget:VSCodium.VSCodium", true, "VSCodium, VSCodium (User)", "VSCodium Insiders, VSCodium Insiders (User)"},
	"apps.warp-terminal":          {"winget:Warp.Warp", false, "Warp", "Warp Preview, Cloudflare WARP"},
	"apps.winamp":                 {"winget:Winamp.Winamp", true, "Winamp", "Winamp Pro, Winamp Detector Plug-in"},
	"apps.winrar":                 {"winget:RARLab.WinRAR", true, "WinRAR", "WinRAR Beta, WinRAR Theme Pack"},
	"apps.wiztree":                {"winget:AntibodySoftware.WizTree", false, "WizTree", "WizTree Portable, WizTree Report Viewer"},
	"apps.xnviewmp":               {"winget:XnSoft.XnViewMP", true, "XnView MP, XnViewMP", "XnView, XnView Classic, XnView Shell Extension"},
	"apps.zed":                    {"winget:ZedIndustries.Zed", true, "Zed", "Zed Preview, Zed Nightly"},
	"apps.zoom":                   {"winget:Zoom.Zoom", false, "Zoom Workplace, Zoom", "Zoom Workplace VDI, Zoom Outlook Plugin"},
	"apps.zotero":                 {"winget:DigitalScholar.Zotero", true, "Zotero", "Zotero 7.0 Beta, Zotero LibreOffice Integration"},
}

// installedAs is the entry "name" or "name|version".
func installedAs(text string) arp.Entry {
	name, version, given := strings.Cut(text, "|")
	entry := listedAs(name)
	if given {
		entry.DisplayVersion = version
	}
	return entry
}

// The package of Macrium Reflect is another edition of it.
func TestOnlyTheAppItselfInstalls(t *testing.T) {
	catalog := readableCatalog(t)
	check := func(kind string, packs map[string]string) { // by the entry, "" for none
		t.Run(kind, func(t *testing.T) {
			listed, wanted := []arp.Entry{listedAs("Example Tool")}, []string{"winget:Vendor.Player"}
			for text, pack := range packs {
				listed = append(listed, installedAs(text))
				if pack != "" {
					wanted = append(wanted, pack)
				}
			}
			saved := oldComputer(t, catalog, listed)
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				rows := pc.apply(ApplyFlags{Manifest: pc.write("saved.jsonc", saved)})
				unknown := one(t, rows, savedRowID(t, saved, "Example Tool"))
				for text, pack := range packs {
					row := one(t, rows, savedRowID(t, saved, installedAs(text).DisplayName))
					if pack != "" && (row.Status != driver.StatusInstalled || row.Driver+":"+row.Ref != pack) {
						t.Errorf("%s does not bring %s: %+v", text, pack, row)
					}
					if pack == "" && !reflect.DeepEqual(row, unknown) {
						t.Errorf("%s has not the row of any unknown program: %+v %+v", text, row, row.Mapping)
					}
				}
				if installed := pc.installs(); !slices.Equal(installed, slices.Sorted(slices.Values(wanted))) {
					t.Errorf("installed %v, want %v", installed, wanted)
				}
			})
		})
	}
	for at, form := range []string{"|5.0.1", " 5", " 5.0.1", " 5.0.1 (x64)", " (x64 en-US)|5.0.1", " 5.0.1-beta.80+abc"} {
		packs := map[string]string{}
		for _, m := range modulesByHand {
			names := strings.Split(m.own, ", ")
			packs[names[at%len(names)]+form] = m.pack
		}
		check("the app"+form, packs)
	}
	packs := map[string]string{"Macrium Reflect": "", "Macrium Reflect 8.0.7783": "", "Macrium Reflect X Home": ""}
	for _, m := range modulesByHand {
		for _, name := range strings.Split(m.other, ", ") {
			packs[name] = ""
		}
	}
	check("not the app", packs)
}

// An unknown program instead of the relative gives the same run, whatever the person answers.
func TestARelativeNeverChangesTheApp(t *testing.T) {
	catalog := readableCatalog(t)
	type run struct {
		App, Beside handRow
		Installs    []string
		Outcome     string
	}
	for relative, app := range map[string]struct {
		listed, pack, module string
		settings             []string
	}{
		"IntelliJ IDEA Community Edition 2024.3.1": {listed: "IntelliJ IDEA 2025.2.1", pack: "winget:JetBrains.IntelliJIDEA", module: "intellij-idea"},
		"RustDesk Printer Driver":                  {listed: "RustDesk", pack: "chocolatey:rustdesk", module: "rustdesk"},
		"FileZilla Pro":                            {pack: "chocolatey:filezilla", module: "filezilla", settings: []string{"APPDATA/FileZilla/layout.xml", "ProgramFiles/FileZilla FTP Client/filezilla.exe"}},
	} {
		t.Run(relative, func(t *testing.T) {
			var before *run
			saves := map[string]manifest.Manifest{}
			for _, beside := range []string{relative, "Example Tool"} {
				listed := []arp.Entry{listedAs(beside)}
				if app.listed != "" {
					listed = append(listed, listedAs(app.listed))
				}
				saves[beside] = oldComputer(t, catalog, listed, app.settings...)
			}
			id := app.module // of the row for the settings
			if app.listed != "" {
				id = savedRowID(t, saves[relative], app.listed)
			}
			for answer, flags := range map[string]struct {
				choice any
				only   string
			}{"none": {}, "the app": {choice: map[string]any{"alternative": app.module}}, "not the app": {choice: map[string]any{"skip": true}}, "not the relative": {only: id}} {
				runs := map[string]run{}
				for beside, saved := range saves {
					onEmptyComputer(t, catalog, func(pc *emptyComputer) {
						use := ApplyFlags{Manifest: pc.write("saved.jsonc", saved), Only: flags.only}
						if flags.choice != nil {
							use.Choices = pc.write("choices.json", map[string]any{"version": 1, "target": "windows", "apps": map[string]any{app.pack: flags.choice}})
						}
						rows := pc.apply(use)
						runs[beside] = run{one(t, rows, id), rows[savedRowID(t, saved, beside)], pc.installs(), pc.outcome}
					})
				}
				got := runs[relative]
				if !reflect.DeepEqual(got, runs["Example Tool"]) {
					t.Errorf("answer %q:\n%+v %+v %+v, without the relative\n%+v", answer, got, got.App.Mapping, got.Beside.Mapping, runs["Example Tool"])
				}
				if installs := slices.Contains(got.Installs, app.pack); installs != (answer == "the app" || answer != "not the app" && app.listed != "") {
					t.Errorf("answer %q: installed %v", answer, got.Installs)
				}
				if answer == "not the relative" {
					continue
				}
				if before != nil && !reflect.DeepEqual(got.Beside, before.Beside) {
					t.Errorf("answer %q changed the relative: %+v, was %+v", answer, got.Beside, before.Beside)
				}
				before = &got
			}
		})
	}
}

// The uninstall list of this computer answers by the same rule.
func TestARelativeOfTheAppIsNotTheAppHere(t *testing.T) {
	catalog := readableCatalog(t)
	for name, here := range map[string]string{"RustDesk": "RustDesk Printer Driver", "Fences 5": "Fences 3|3.0.9", "Zotero 7.0.11": "Zotero 7.0 Beta"} {
		t.Run(name, func(t *testing.T) {
			saved := oldComputer(t, catalog, []arp.Entry{listedAs(name)})
			id := savedRowID(t, saved, name)
			onEmptyComputer(t, catalog, func(pc *emptyComputer) {
				pc.listed = []arp.Entry{installedAs(here)}
				path := pc.write("saved.jsonc", saved)
				if row := one(t, pc.plan(PlanFlags{Manifest: path}), id); row.Status != "to_install" {
					t.Errorf("%s counts as the app: %+v", here, row)
				}
				if row := one(t, pc.verify(VerifyFlags{Manifest: path}), id); row.Status != "fail" {
					t.Errorf("verify takes %s for the app: %+v", here, row)
				}
			})
		})
	}
}

func TestAnAddOnDoesNotHoldTheSettings(t *testing.T) {
	catalog := readableCatalog(t)
	saved := oldComputer(t, catalog, []arp.Entry{listedAs("Keypirinha Package Control")}, "APPDATA/Keypirinha/User/Keypirinha.ini")
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		raw, failure := RunPlan(PlanFlags{Manifest: pc.write("saved.jsonc", saved), Target: "windows"})
		if failure != nil {
			t.Fatalf("%+v", failure)
		}
		held := raw.(*PlanResult).Modules
		if at := slices.IndexFunc(held, func(m PlanModule) bool { return m.ModuleID == "apps.keypirinha" }); at < 0 || !slices.Equal(held[at].AppIDs, []string{"keypirinha"}) {
			t.Errorf("the settings are of %+v", held)
		}
	})
}

// settingsFiles are files for all that m saves, and for what shows m on a computer.
func settingsFiles(m *modules.Module) (files []string) {
	paths := []string{}
	if m.Capture != nil {
		for _, file := range m.Capture.Files {
			if len(file.IncludeGlobs) > 0 { // only a file that fits makes the folder a saved one
				paths = append(paths, file.Source+`\`+strings.ReplaceAll(file.IncludeGlobs[0], "**", "example"))
				continue
			}
			paths = append(paths, file.Source)
		}
	}
	for _, found := range slices.Concat(paths, m.Matches.PathExists) {
		if strings.HasPrefix(found, "HK") {
			continue
		}
		file := strings.NewReplacer("%", "", "$", "", `\`, "/", "*", "12.2").Replace(found)
		if name := file[strings.LastIndex(file, "/")+1:]; strings.LastIndex(name, ".") <= 0 || strings.HasSuffix(name, "_PUBLIC") {
			file += "/example.txt" // a folder
		}
		files = append(files, file)
	}
	return files
}

func TestTheModulesThatTheRuleReaches(t *testing.T) {
	catalog := readableCatalog(t)
	windows, users := modules.FilterCatalogForPlatform(catalog, "windows"), newModuleUsers(catalog, nil)
	files := []string{}
	for id, m := range windows {
		pack := m.OwnWindowsPackage()
		if pack != modulesByHand[id].pack {
			t.Errorf("%s has the package %q in the catalogue and %q in the list", id, pack, modulesByHand[id].pack)
		}
		if pack == "" {
			continue
		}
		files = append(files, settingsFiles(m)...)

		// The package leads back to this module alone, so no other one can place the row.
		if users.onlyModuleOf(manifest.App{ID: "example", OwnPackage: pack}) != id {
			t.Errorf("%s: other modules name %s too", id, pack)
		}
		by := manifest.App{ID: "example", OwnPackage: pack, Fingerprint: &manifest.InstallFingerprint{Key: "Example"}}
		if placed := modules.ResolveAppsForHost(catalog, []manifest.App{by}, nil, "windows"); len(placed.Mapped) != 1 || placed.Mapped[0].ModuleID != id {
			t.Errorf("%s: %s is placed by %+v, left %+v", id, pack, placed.Mapped, placed.Skipped)
		}
	}
	saved := oldComputer(t, catalog, nil, files...)
	addModuleRows(&saved, catalog, nil, "", "windows")
	for id, m := range modulesByHand {
		if windows[id] == nil {
			t.Errorf("%s is only in the list", id)
		}
		at := slices.IndexFunc(saved.Apps, func(a manifest.App) bool { return a.StandsFor == id })
		if (at >= 0) != m.settings {
			t.Errorf("%s: a save with only its settings gives a row: %v, in the list %v", id, at >= 0, m.settings)
		} else if at >= 0 && saved.Apps[at].OwnPackage != m.pack {
			t.Errorf("%s: the row has the package %q", id, saved.Apps[at].OwnPackage)
		}
	}
}
