// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	tunerFile   = ".tuner/settings.json"
	tunerPrefs  = "AppData/Roaming/tuner/s.json"
	cursorFile  = "AppData/Roaming/Cursor/User/settings.json"
	obsPrefs    = "AppData/Roaming/obs-studio/user.ini"
	savedCursor = `{"editor.tabSize":3,"editor.wordWrap":"on","workbench.colorTheme":"Example"}`
	obsHidden   = "[BasicWindow]\nSysTrayEnabled=false\n"
	obsShown    = "[BasicWindow]\nSysTrayEnabled=true\n"
)

// byHand is an app that a person installed from its maker's site: the uninstall list has it, and no
// package manager.
func byHand(name, version string) arp.Entry {
	return arp.Entry{Key: strings.ReplaceAll(name, " ", "") + "_is1", DisplayName: name, DisplayVersion: version, Publisher: "Example"}
}

// handInstalled is a Windows computer with an invented app and two shipped ones, all installed by hand:
// the invented one and Cursor have files and preferences, and OBS Studio has nothing but preferences.
// capture saves it.
func handInstalled(t *testing.T) (capture func(CaptureFlags) savedSetup) {
	t.Helper()
	put, save := computerWith(t, "windows", []aProgram{
		{id: "tuner", name: "Example Tuner", listed: []string{"^Example Tuner"},
			named: map[string][]string{"windows winget": {"Vendor.Tuner"}, "windows chocolatey": {"example-tuner"}, "linux flatpak": {"org.example.Tuner"}}},
		{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Vendor.Other"}}},
	})
	shipped(t, "cursor", "obs-studio")
	putHome(t, os.Getenv("HOME"), map[string]string{cursorFile: savedCursor, obsPrefs: obsHidden})
	put([]aCopy{{"winget", "Vendor.Other", "Other"}})
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{byHand("Example Tuner 4.6", "4.6"), byHand("Cursor (User)", "2.1.0"), byHand("OBS Studio", "32.0.1")}
	}
	return func(flags CaptureFlags) savedSetup {
		t.Helper()
		saved, err := save(flags)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		return saved
	}
}

// shipped adds shipped modules to the catalogue of the test, with paths that every system can read.
func shipped(t *testing.T, ids ...string) {
	t.Helper()
	plain := strings.NewReplacer(`\\b"`, `\\b"`, `%APPDATA%\\`, "~/AppData/Roaming/", "${windows.appdata}/", "${home}/AppData/Roaming/", `%USERPROFILE%\\`, "~/", `%ProgramFiles(x86)%\\`, "~/Programs/", `\\`, "/")
	for _, id := range ids {
		file := filepath.Join("modules", "apps", id, "module.jsonc")
		text, err := os.ReadFile(filepath.Join("..", "..", "..", file))
		if err != nil {
			t.Fatal(err)
		}
		writeRepoFile(t, resolveRepoRootFn(), filepath.ToSlash(file), plain.Replace(string(text)))
	}
	if _, diagnostics, err := modules.GetCatalogWithDiagnostics(resolveRepoRootFn()); err != nil || len(diagnostics) != 0 {
		t.Fatalf("the catalogue is not valid: %v %+v", err, diagnostics)
	}
}

// targetComputer is a computer that opens the save: its uninstall list, its packages and its files.
type targetComputer struct {
	goos     string
	listed   []arp.Entry
	packages map[string]string // versions of the installed packages, such as "winget:Vendor.Tuner"
	files    map[string]string
}

// use turns the computer of the test into c.
func (c targetComputer) use(t *testing.T) (home string) {
	t.Helper()
	keepSeams(t)
	captured, observed := captureGOOSFn, settingProcesses
	t.Cleanup(func() { captureGOOSFn, settingProcesses = captured, observed })
	home = emptyHome(t)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	putHome(t, home, c.files)
	c.is(t)
	return home
}

// is gives the computer of the test the programs of c and leaves its files alone.
func (c targetComputer) is(t *testing.T) {
	t.Helper()
	settingProcesses = processes()
	captureGOOSFn = func() string { return c.goos }
	readARPInventoryFn = func() []arp.Entry { return c.listed }
	c.packages = maps.Clone(c.packages)
	if c.goos == modules.PlatformWindows {
		if c.packages == nil {
			c.packages = map[string]string{}
		}
		c.packages["winget:Vendor.Other"] = "1.0" // the save has it, and nothing is to install
	}
	of := func(manager string) (installed map[string]bool, versions map[string]string) {
		installed, versions = map[string]bool{}, map[string]string{}
		for name, version := range c.packages {
			if ref, found := strings.CutPrefix(name, manager+":"); found {
				installed[ref], versions[ref] = true, version
			}
		}
		return installed, versions
	}
	if c.goos == modules.PlatformLinux {
		flatpaks, versions := of("flatpak")
		rpms, _ := of("dnf")
		withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: flatpaks, versions: versions}, nil },
			fakeHostPackages{manager: distro.DNF, installed: rpms})
		newRealizerFn = func() (realizer.Realizer, error) { return &fakeRealizer{currentSet: setOf(1)}, nil }
		placeOnHostOS(t, c.goos)
		return
	}
	placeOnHostOS(t, c.goos)
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	drivers := map[string]*laneTestDriver{}
	for _, name := range []string{"winget", "chocolatey"} {
		installed, versions := of(name)
		drivers[name] = &laneTestDriver{name: name, installed: installed, versions: versions}
	}
	newDriverFn = func() (driver.Driver, error) { return drivers["winget"], nil }
	newNamedDriverFn = func(name string) (driver.Driver, error) {
		if len(drivers[name].installed) == 0 {
			return nil, errors.New(name + " is not on this computer")
		}
		return drivers[name], nil
	}
}

// homeFiles reads every file of home but those that Endstate keeps for itself.
func homeFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if name, _ := filepath.Rel(home, path); !strings.Contains(filepath.ToSlash(name), "endstate") {
			var plain bytes.Buffer
			if json.Compact(&plain, data) == nil {
				data = plain.Bytes()
			}
			found[filepath.ToSlash(name)] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// roundTrip is what the runs on one computer did with one save.
type roundTrip struct {
	rows     map[string]string // the status, the package and the words of each app, by command and ID
	settings map[string]string // the status and the reason of each preference, by command, module and ID
	warnings []string          // of the plan and the apply
	staying  []string          // the modules with files that the apply does not bring
	// The files of the person before the runs, after the apply and after its undo.
	before, after, undone map[string]string
}

// restoreAll opens the save on this computer: a plan, an apply, a verify, and the undo of the apply.
func restoreAll(t *testing.T, home, path string) (trip roundTrip) {
	t.Helper()
	trip = roundTrip{rows: map[string]string{}, settings: map[string]string{}, before: homeFiles(t, home)}
	keep := func(command string, settings []portable.Result, warnings []CommandWarning) {
		for _, s := range settings {
			trip.settings[command+" "+s.ModuleID+" "+s.ID] = strings.TrimSuffix(s.Status+"/"+s.Reason, "/")
		}
		for _, w := range warnings {
			trip.warnings = append(trip.warnings, command+" "+w.Code+" "+w.ModuleID+": "+w.Message)
		}
	}
	row := func(command, id, status, driver, ref, message string) {
		if ref != "" {
			status += " " + driver + ":" + ref
		}
		trip.rows[command+" "+id] = strings.TrimSuffix(status+": "+message, ": ")
	}
	raw, failed := RunPlan(PlanFlags{Manifest: path})
	if failed != nil {
		t.Fatalf("plan: %+v", failed)
	}
	planned := raw.(*PlanResult)
	for _, a := range planned.Actions {
		row("plan", a.ID, a.CurrentStatus, a.Driver, a.Ref, a.Message)
	}
	keep("plan", planned.Settings, planned.Warnings)
	if got := homeFiles(t, home); !maps.Equal(got, trip.before) {
		t.Errorf("the plan changed files: %v", got)
	}
	raw, failed = RunApply(ApplyFlags{Manifest: path, EnableRestore: true})
	if failed != nil {
		t.Fatalf("apply: %+v", failed)
	}
	applied := raw.(*ApplyResult)
	for _, a := range applied.Actions {
		row("apply", a.ID, a.Status, a.Driver, *cmp.Or(a.Ref, new(string)), a.Message)
	}
	keep("apply", applied.Settings, applied.Warnings)
	for _, item := range applied.Staying {
		trip.staying = append(trip.staying, item.ModuleID)
	}
	trip.after = homeFiles(t, home)
	raw, failed = RunVerify(VerifyFlags{Manifest: path})
	if failed != nil {
		t.Fatalf("verify: %+v", failed)
	}
	for _, r := range raw.(*VerifyResult).Results {
		switch r.Type {
		case "app":
			row("verify", r.ID, r.Status, r.Driver, r.Ref, r.Message)
		case "setting":
			trip.settings["verify "+r.Name+" "+r.ID] = strings.TrimSuffix(r.Status+"/"+r.Reason, "/")
		}
	}
	if slices.ContainsFunc(applied.Settings, func(s portable.Result) bool { return s.Status == "applied" }) {
		if _, failed = RunRollback(RollbackFlags{RunID: applied.StateRunID, EnableRestore: true, Confirm: true}); failed != nil {
			t.Fatalf("undo of the preferences: %+v", failed)
		}
	}
	if _, failed = RunRevert(RevertFlags{}); failed != nil {
		t.Fatalf("undo of the files: %+v", failed)
	}
	trip.undone = homeFiles(t, home)
	return trip
}

// says are the words of the plan, the apply and the verify about one app or one preference.
func says(plan, apply, verify string) [3]string { return [3]string{plan, apply, verify} }

func (trip roundTrip) of(rows map[string]string, name string) [3]string {
	return says(rows["plan "+name], rows["apply "+name], rows["verify "+name])
}

// A save of an app that no package manager knows gives back its files and its preferences on every
// computer that has the app, however it came there. Where the app is missing, the files wait for it and
// the setup says that it did not find the app of the preferences.
func TestAnAppInstalledByHandGetsBackItsFilesAndPreferences(t *testing.T) {
	saved := handInstalled(t)(CaptureFlags{})
	tuner, cursor, obs := saved.IDs["ExampleTuner4.6_is1"], saved.IDs["Cursor(User)_is1"], saved.IDs["OBSStudio_is1"]
	aboutApps := func(w CommandWarning) bool { return w.ModuleID != "" }
	if tuner == "" || cursor == "" || obs == "" || slices.ContainsFunc(saved.Warnings, aboutApps) {
		t.Fatalf("the save has the apps %v and the warnings %v", saved.IDs, saved.Warnings)
	}
	// Another installer of the same program writes another key.
	otherKey := func(name, version string) arp.Entry {
		entry := byHand(name, version)
		entry.Key = "{" + entry.Key + "}"
		return entry
	}
	const skipped, missing = "skipped: No package identity to map onto windows", "skipped/setting_owner_unavailable"
	here := says("present: "+messageHere, "present: "+messageHere, "pass")
	as := func(ref string) [3]string {
		return says("present "+ref+": "+messageHere, "present "+ref+": "+messageHere, "pass "+ref)
	}
	host := func(manager, ref string) [3]string {
		words := " " + manager + ":" + ref + ": Provided by the host (" + manager + ")"
		return says("present "+manager+":"+ref, "present"+words, "pass"+words)
	}
	comes := says("drift", "applied", "pass")
	other := map[string]string{".other/settings.json": `{"file":"of other"}`, "AppData/Roaming/other/s.json": `{"tabs":true}`}
	files := map[string]string{tunerFile: `{"file":"of tuner"}`, cursorFile: savedCursor}
	prefs := map[string]string{tunerPrefs: `{"tabs":true}`, obsPrefs: obsHidden}
	for name, test := range map[string]struct {
		targetComputer
		rows             [3][3]string // of the invented app, of Cursor and of OBS Studio
		prefs, inCursors [3]string    // the restored file of Cursor holds its preferences already
		want             []map[string]string
	}{
		"the same computer after a change": {
			targetComputer: targetComputer{goos: modules.PlatformWindows,
				files:  map[string]string{tunerFile: `{"file":"changed"}`, tunerPrefs: `{"tabs":false,"mine":1}`, cursorFile: `{"editor.tabSize":8}`, obsPrefs: obsShown},
				listed: []arp.Entry{byHand("Example Tuner 4.6", "4.6"), byHand("Cursor (User)", "2.1.0"), byHand("OBS Studio", "32.0.1")}},
			rows: [3][3]string{here, here, here}, prefs: comes, inCursors: says("drift", "present", "pass"),
			want: []map[string]string{other, files, prefs, {tunerPrefs: `{"tabs":true,"mine":1}`}},
		},
		"a new computer without the apps": {
			targetComputer: targetComputer{goos: modules.PlatformWindows},
			rows:           [3][3]string{says(skipped, skipped, skipped), says(skipped, skipped, skipped), says(skipped, skipped, skipped)},
			prefs:          says(missing, missing, missing), inCursors: says(missing, missing, missing),
			want: []map[string]string{other, files},
		},
		"a new computer with the packages": {
			targetComputer: targetComputer{goos: modules.PlatformWindows,
				packages: map[string]string{"chocolatey:example-tuner": "4.7", "winget:Anysphere.Cursor": "2.1.0", "winget:OBSProject.OBSStudio": "32.0.1"}},
			rows:  [3][3]string{as("chocolatey:example-tuner"), as("winget:Anysphere.Cursor"), as("winget:OBSProject.OBSStudio")},
			prefs: comes, inCursors: says("drift", "present", "pass"),
			want: []map[string]string{other, files, prefs},
		},
		"a new computer with the apps installed by hand": {
			targetComputer: targetComputer{goos: modules.PlatformWindows,
				listed: []arp.Entry{otherKey("Example Tuner 5.0", "5.0"), otherKey("Cursor", "2.2.0"), otherKey("OBS Studio", "32.0.1")}},
			rows: [3][3]string{here, here, here}, prefs: comes, inCursors: says("drift", "present", "pass"),
			want: []map[string]string{other, files, prefs},
		},
		"a Linux computer": { // the module of the invented app names no place there for its file
			targetComputer: targetComputer{goos: modules.PlatformLinux,
				packages: map[string]string{"flatpak:org.example.Tuner": "4.6", "dnf:cursor": "2.1.0", "flatpak:com.obsproject.Studio": "32.0.1"}},
			rows:  [3][3]string{host("flatpak", "org.example.Tuner"), host("dnf", "code-cursor"), host("flatpak", "com.obsproject.Studio")},
			prefs: comes,
			want: []map[string]string{{".config/Cursor/User/settings.json": savedCursor, ".config/tuner/s.json": `{"tabs":true}`,
				".var/app/com.obsproject.Studio/config/obs-studio/user.ini": obsHidden}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if test.goos == modules.PlatformLinux && runtime.GOOS == "windows" {
				t.Skip("the folders of the XDG specification have no place on Windows")
			}
			trip := restoreAll(t, test.use(t), saved.Path)
			t.Logf("rows %v\nsettings %v\nstaying %v, warnings %v", trip.rows, trip.settings, trip.staying, trip.warnings)
			want := map[string]string{}
			for _, more := range test.want {
				maps.Copy(want, more)
			}
			if !maps.Equal(trip.after, want) {
				t.Errorf("the apply left %v, want %v", trip.after, want)
			}
			if !maps.Equal(trip.undone, trip.before) {
				t.Errorf("the undo left %v, before %v", trip.undone, trip.before)
			}
			for i, id := range []string{tuner, cursor, obs} {
				if got := trip.of(trip.rows, id); got != test.rows[i] {
					t.Errorf("the rows of %s say %q, want %q", id, got, test.rows[i])
				}
			}
			for name, want := range map[string][3]string{"apps.tuner tabs": test.prefs, "apps.obs-studio tray.show": test.prefs,
				"apps.cursor editor.tabSize": test.inCursors, "apps.cursor editor.wordWrap": test.inCursors} {
				if got := trip.of(trip.settings, name); got != want {
					t.Errorf("the runs say %q of %s, want %q", got, name, want)
				}
			}
			if len(trip.warnings) != 0 {
				t.Errorf("warnings: %v", trip.warnings)
			}
			if stays := slices.Contains(trip.staying, "apps.tuner"); stays != (test.goos == modules.PlatformLinux) {
				t.Errorf("staying: %v", trip.staying)
			}
		})
	}
}

// The setup says that it did not find an app, and the next apply after the person installed it by hand
// brings its preferences.
func TestPreferencesComeOnceThePersonInstalledTheApp(t *testing.T) {
	saved := handInstalled(t)(CaptureFlags{})
	home := targetComputer{goos: modules.PlatformWindows}.use(t)
	apply := func() (settings string) {
		t.Helper()
		raw, failed := RunApply(ApplyFlags{Manifest: saved.Path, EnableRestore: true})
		if failed != nil {
			t.Fatalf("%+v", failed)
		}
		for _, s := range raw.(*ApplyResult).Settings {
			if s.ModuleID == "apps.obs-studio" {
				settings += s.Status + "/" + s.Reason
			}
		}
		return settings
	}
	if got := apply(); got != "skipped/setting_owner_unavailable" || homeFiles(t, home)[obsPrefs] != "" {
		t.Errorf("without the app: %s %v", got, homeFiles(t, home))
	}
	targetComputer{goos: modules.PlatformWindows, listed: []arp.Entry{byHand("OBS Studio 32.1", "32.1")}}.is(t)
	if got := apply(); got != "applied/" || homeFiles(t, home)[obsPrefs] != obsHidden {
		t.Errorf("with the app: %s %v", got, homeFiles(t, home))
	}
}

// A program whose name only starts like the one of the saved app is not that app: its row does not say
// that the app is here, and no preference is written. An app that is too old gets none either.
func TestAnotherProgramGetsNoPreferencesOfTheSavedApp(t *testing.T) {
	saved := handInstalled(t)(CaptureFlags{})
	for name, test := range map[string]struct {
		listed []arp.Entry
		row    string
		reason string
	}{
		"longer names": {[]arp.Entry{byHand("Example Tuner Pro 4.6", "4.6"), byHand("Example Tuner 2", "2.0"), byHand("Cursor Themes", "2.1.0"), byHand("OBS Studio Tools", "32.0")},
			"skipped: No package identity to map onto windows", "setting_owner_unavailable"},
		"an old version": {[]arp.Entry{byHand("OBS Studio", "30.2.3")}, "present: " + messageHere, portable.ReasonVersion},
	} {
		t.Run(name, func(t *testing.T) {
			trip := restoreAll(t, targetComputer{goos: modules.PlatformWindows, listed: test.listed}.use(t), saved.Path)
			for _, place := range []string{tunerPrefs, obsPrefs} {
				if text, there := trip.after[place]; there {
					t.Errorf("%s has %s", place, text)
				}
			}
			for _, command := range []string{"plan", "apply"} {
				if got := trip.rows[command+" "+saved.IDs["OBSStudio_is1"]]; got != test.row {
					t.Errorf("%s says %q, want %q", command, got, test.row)
				}
				if got := trip.settings[command+" apps.obs-studio tray.show"]; got != "skipped/"+test.reason {
					t.Errorf("%s says %q of the preference", command, got)
				}
				if got := trip.settings[command+" apps.tuner tabs"]; got != "skipped/setting_owner_unavailable" {
					t.Errorf("%s says %q of the preference of the invented app", command, got)
				}
			}
			if warned := len(trip.warnings) == 2 && strings.Contains(trip.warnings[0], "OBS Studio 30.2.3"); warned != (test.reason == portable.ReasonVersion) {
				t.Errorf("warnings %q", trip.warnings)
			}
		})
	}
}

// A module can know the listed name of another program by its start. Such a program is not here as the package
// of the module, and the app of that package gets no preferences from it.
func TestAPackageOfTheModuleIsNoOtherProgram(t *testing.T) {
	capture := handInstalled(t)
	entry := byHand("Example Tuner Pro 4.6", "4.6")
	readARPInventoryFn = func() []arp.Entry { return []arp.Entry{entry} }
	saved := capture(CaptureFlags{})
	trip := restoreAll(t, targetComputer{goos: modules.PlatformWindows, packages: map[string]string{"winget:Vendor.Tuner": "4.6"}}.use(t), saved.Path)
	if text, there := trip.after[tunerPrefs]; there {
		t.Errorf("%s has %s", tunerPrefs, text)
	}
	for _, command := range []string{"plan", "apply"} {
		if got := trip.rows[command+" "+saved.IDs[entry.Key]]; got != "skipped: No package identity to map onto windows" {
			t.Errorf("%s says %q of the other program", command, got)
		}
		if got := trip.settings[command+" apps.tuner tabs"]; got != "skipped/setting_owner_unavailable" {
			t.Errorf("%s says %q of the preference", command, got)
		}
	}
}

// A setup of one chosen app gives that app its files and its preferences, and touches no other one.
func TestASetupOfAChosenAppGivesBackOnlyItsSettings(t *testing.T) {
	saved := handInstalled(t)(CaptureFlags{})
	home := targetComputer{goos: modules.PlatformWindows, listed: []arp.Entry{byHand("Example Tuner 4.6", "4.6"), byHand("OBS Studio", "32.0")}}.use(t)
	if _, failed := RunApply(ApplyFlags{Manifest: saved.Path, EnableRestore: true, Only: saved.IDs["ExampleTuner4.6_is1"]}); failed != nil {
		t.Fatalf("%+v", failed)
	}
	if after := homeFiles(t, home); after[tunerFile] == "" || after[tunerPrefs] == "" || after[obsPrefs] != "" {
		t.Errorf("the setup of one app wrote %v", after)
	}
}

// A module can name a package of its own for Windows. An app that came by hand then installs as that
// package where it is missing, and has its preferences on every computer.
func TestAnAppInstalledByHandGetsItsPreferencesWithTheOwnPackageOfItsModule(t *testing.T) {
	capture := handInstalled(t)
	writeRepoFile(t, resolveRepoRootFn(), "modules/apps/painter/module.jsonc", `{"id":"apps.painter","displayName":"Example Painter","sensitivity":"low",
  "matches":{"winget":["Vendor.Painter"],"uninstallDisplayName":["^Example Painter$"]},
  "platforms":{"windows":{"class":"exact","install":{"driver":"winget","ref":"Vendor.Painter"}}},
  "capture":{"files":[{"source":"~/.painter/settings.json","dest":"apps/painter/settings.json"}]},
  "restore":[{"type":"copy","source":"./payload/apps/painter/settings.json","target":"~/.painter/settings.json"}],
  "portableSettings":{"tabs":{"type":"boolean","targets":{"windows":{"format":"jsonc","file":"AppData/Roaming/painter/s.json","key":"tabs"}}}}}`)
	writeRepoFile(t, resolveRepoRootFn(), "catalog/app-facts.json", `{"version":1,"publishers":{"apps.painter":["`+byHand("Example Painter", "2.0").Publisher+`"]},"apps":[],"suggestions":[]}`)
	const file, prefs = ".painter/settings.json", "AppData/Roaming/painter/s.json"
	putHome(t, os.Getenv("HOME"), map[string]string{file: `{"file":"of painter"}`, prefs: `{"tabs":true}`})
	entry := byHand("Example Painter", "2.0")
	readARPInventoryFn = func() []arp.Entry { return []arp.Entry{entry} }
	saved := capture(CaptureFlags{})
	otherKey := entry
	otherKey.Key = "another"
	for name, c := range map[string]targetComputer{
		"the same computer": {listed: []arp.Entry{entry}, files: map[string]string{prefs: `{"tabs":false}`}},
		"without the app":   {},
		"with the package":  {packages: map[string]string{"winget:Vendor.Painter": "2.1"}},
		"by hand":           {listed: []arp.Entry{otherKey}},
	} {
		t.Run(name, func(t *testing.T) {
			c.goos = modules.PlatformWindows
			home := c.use(t)
			raw, failed := RunApply(ApplyFlags{Manifest: saved.Path, EnableRestore: true})
			if failed != nil {
				t.Fatalf("%+v", failed)
			}
			if got := homeFiles(t, home); got[file] != `{"file":"of painter"}` || got[prefs] != `{"tabs":true}` {
				t.Errorf("files %v, actions %+v", got, raw.(*ApplyResult).Actions)
			}
		})
	}
}

// A save of one chosen app gives that app all of its settings back, also when an update added the app, and
// touches no other app.
func TestTheSaveOfAChosenAppGivesBackAllOfItsSettings(t *testing.T) {
	capture := handInstalled(t)
	tuner := capture(CaptureFlags{}).IDs["ExampleTuner4.6_is1"]
	earlier := capture(CaptureFlags{Only: "vendor-other"})
	for name, saved := range map[string]savedSetup{
		"a new save": capture(CaptureFlags{Only: tuner}),
		"an update":  capture(CaptureFlags{Only: tuner, Update: true, Manifest: earlier.Path}),
	} {
		t.Run(name, func(t *testing.T) {
			computer := targetComputer{goos: modules.PlatformWindows, listed: []arp.Entry{byHand("Example Tuner 4.6", "4.6"), byHand("OBS Studio", "32.0.1")},
				files: map[string]string{tunerFile: `{"file":"changed"}`, tunerPrefs: `{"tabs":false}`, obsPrefs: obsShown}}
			trip := restoreAll(t, computer.use(t), saved.Path)
			if trip.after[tunerFile] != `{"file":"of tuner"}` || trip.after[tunerPrefs] != `{"tabs":true}` || trip.after[obsPrefs] != obsShown {
				t.Errorf("the setup left %v", trip.after)
			}
			if !maps.Equal(trip.undone, trip.before) {
				t.Errorf("the undo left %v, want %v", trip.undone, trip.before)
			}
		})
	}
}
