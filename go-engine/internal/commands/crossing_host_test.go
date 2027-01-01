// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bootstrap"
	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

const (
	paintApp       = `{"id":"paint","refs":{"windows":"Example.Paint"}}`
	viewerApp      = `{"id":"viewer","refs":{"windows":"Example.Viewer"}}`
	toolApp        = `{"id":"tool","refs":{"windows":"Example.Tool"}}`
	savedKeys      = `{"type":"copy","source":"./configs/paint/keys.ini","target":"%APPDATA%\\Paint\\keys.ini","optional":true,"fromModule":"apps.paint"}`
	savedBrushes   = `{"type":"copy","source":"./configs/paint/brushes","target":"%APPDATA%\\Paint\\brushes","optional":true,"fromModule":"apps.paint"}`
	savedViewer    = `{"type":"copy","source":"./configs/viewer/config","target":"%APPDATA%\\viewer\\config","optional":true,"fromModule":"apps.viewer"}`
	savedSmooth    = `{"appId":"paint","moduleId":"apps.paint","sourceOs":"windows","id":"smooth","value":true}`
	paintElsewhere = "settings/paint/keys.ini" // below the XDG_CONFIG_HOME of linuxWithApps
)

// linuxHost is an invented Linux computer that opens a save of a Windows computer.
type linuxHost struct {
	catalog      map[string]*modules.Module
	installed    map[string]bool // distribution packages
	flatpak, nix bool            // Paint is there as a Flatpak, Viewer in Nix
	present      []string        // apps of the catalogue that are there in Nix
	fails        bool            // the install of the Flatpak
	running      []string
	silent       bool // no list of the running apps
}

func (c linuxHost) use(t *testing.T) (home string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the folders of the XDG specification have no place on Windows")
	}
	home = computerOf(t, "linux")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "settings"))
	t.Setenv("XDG_DATA_HOME", "")
	root := t.TempDir()
	writeRepoFile(t, root, "catalog/alternatives.json", `{"version":1,"leftBehind":[],"alternatives":[
		{"id":"sketch","name":"Sketch","platform":"linux","from":["winget:Example.Paint"],"note":"Fixture.","install":{"driver":"flatpak","ref":"org.example.Sketch"}}]}`)
	writeRepoFile(t, root, "catalog/app-facts.json", `{"version":1,"publishers":{"apps.paint":["Example"]}}`)
	t.Setenv("ENDSTATE_ROOT", root)
	load, observed, nix, goos := loadPlacementCatalogFn, settingProcesses, newRealizerFn, captureGOOSFn
	t.Cleanup(func() {
		loadPlacementCatalogFn, settingProcesses, newRealizerFn, captureGOOSFn = load, observed, nix, goos
	})
	captureGOOSFn = func() string { return "linux" }
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return c.catalog, nil }
	settingProcesses = processes(c.running...)
	if c.silent {
		settingProcesses = configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return nil, errors.New("no list") })
	}
	rz := &fakeRealizer{currentSet: setOf(1)}
	if c.nix {
		rz.planDiff.Present = []realizer.Installable{{ID: "viewer", Ref: "viewer"}, {ID: "apps.viewer", Ref: "viewer"}}
	}
	for _, app := range c.present {
		rz.planDiff.Present = append(rz.planDiff.Present, realizer.Installable{ID: app, Ref: c.catalog["apps."+app].Platforms[modules.PlatformLinux].Install.Ref})
	}
	newRealizerFn = func() (realizer.Realizer, error) { return presentRealizer{rz}, nil }
	flatpak := &fakeBrewDriver{installed: map[string]bool{"org.example.Paint": c.flatpak}, installFails: map[string]bool{"org.example.Paint": c.fails}}
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.DNF, installed: c.installed})
	placeOnHostOS(t, "linux")
	return home
}

// presentRealizer names of what is there only what the run asks for, as Nix does.
type presentRealizer struct{ *fakeRealizer }

func (r presentRealizer) Plan(wanted []realizer.Installable) (realizer.Diff, error) {
	diff, err := r.fakeRealizer.Plan(wanted)
	there := diff.Present
	diff.Present = slices.DeleteFunc(slices.Clone(wanted), func(one realizer.Installable) bool {
		return !slices.ContainsFunc(there, func(other realizer.Installable) bool {
			return modules.PackageIdentity(modules.PlatformLinux, nixDriver, other.Ref) == modules.PackageIdentity(modules.PlatformLinux, nixDriver, one.Ref)
		})
	})
	return diff, err
}

// saveFromWindows writes a save of a Windows computer, with the files that its entries read. more
// has other fields of the setup.
func saveFromWindows(t *testing.T, apps, entries, settings, more string) (file string) {
	t.Helper()
	file = writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows","apps":[`+apps+`],"restore":[`+entries+`],"settings":[`+settings+`]`+more+`}`)
	files := map[string]string{
		"configs/paint/keys.ini": "[View]\nsmooth=true\nnew=1\n", "configs/paint/brushes/round.brush": "round", "configs/viewer/config": "carried",
		"configs/paint/windows.ini": "w", "configs/paint/Paint/keys.ini": "[View]\nold=1\n", "configs/paint/Paint/account.json": "invented",
	}
	maps.DeleteFunc(files, func(name, _ string) bool {
		for at := name; at != "."; at = path.Dir(at) {
			if strings.Contains(entries, `"./`+at+`"`) {
				return false
			}
		}
		return true
	})
	putHome(t, filepath.Dir(file), files)
	return file
}

// resolutionOf gives the reason of the files of id, or their status.
func resolutionOf(applied *ApplyResult, id string) string {
	for _, set := range applied.ConfigResolutions {
		if set.ModuleID == id && set.Reason != nil {
			return string(*set.Reason)
		} else if set.ModuleID == id {
			return string(set.Status)
		}
	}
	return ""
}

// The files of an app go to the copy of the app that is there, and nowhere without one.
func TestFilesFromAnotherSystemFollowTheirApp(t *testing.T) {
	catalog := inventedCatalog(t,
		`"dnf": ["paint"] }`, `"dnf": ["paint"] }, "matches": { "exe": ["paint"] }`,
		`"secrets": {`, `"portableSettingsRequireAppClosed": true, "secrets": {`)
	const skip = `{"version":1,"target":"linux","apps":{"winget:Example.Paint":{"skip":true}}}`
	const other = `{"version":1,"target":"linux","apps":{"winget:Example.Paint":{"alternative":"sketch"}}}`
	// The maker of Paint has another name in the save, and the person can say that it is Paint.
	const newMaker = `{"id":"paint","displayName":"Paint","fingerprint":{"key":"{A}","publisher":"New Name"}}`
	const itIsPaint = `{"version":1,"target":"linux","apps":{"uninstall_list:{A}":{"alternative":"paint"}}}`
	rpm := map[string]bool{"paint": true, "viewer": true}
	for name, state := range map[string]struct {
		linuxHost
		apps, choices, only, filter string
		off                         bool   // restore is not on
		want                        string // the file that is written: flatpak, personal, viewer
		reason                      string // of the files that are not written
		ahead                       string // the reason in a preview, when it is another one
		says                        string // the code of plan about the files
	}{
		"a Flatpak":                         {apps: paintApp, linuxHost: linuxHost{flatpak: true}, want: "flatpak"},
		"a distribution package":            {apps: paintApp, linuxHost: linuxHost{installed: rpm}, want: "personal"},
		"both":                              {apps: paintApp, linuxHost: linuxHost{installed: rpm, flatpak: true}, want: "flatpak", says: "two_copies_installed"},
		"no copy yet":                       {apps: paintApp, want: "flatpak"},
		"the install fails":                 {apps: paintApp, linuxHost: linuxHost{fails: true}, reason: "target_not_detected", ahead: "planned"},
		"skipped":                           {apps: paintApp, choices: skip, linuxHost: linuxHost{flatpak: true}, reason: "restore_filtered"},
		"another app in its place":          {apps: paintApp, choices: other, linuxHost: linuxHost{flatpak: true}, reason: "target_not_detected", says: "target_not_detected"},
		"outside of the filter":             {apps: paintApp, filter: "viewer", linuxHost: linuxHost{flatpak: true}, reason: "restore_filtered"},
		"outside of --only":                 {apps: paintApp + "," + viewerApp, only: "viewer", linuxHost: linuxHost{flatpak: true}, reason: "restore_filtered"},
		"not in the setup, no copy":         {apps: toolApp, reason: "target_not_detected", says: "target_not_detected"},
		"not in the setup, a Flatpak":       {apps: toolApp, linuxHost: linuxHost{flatpak: true}, want: "flatpak"},
		"not in the setup, a package":       {apps: toolApp, linuxHost: linuxHost{installed: rpm}, want: "personal"},
		"the app runs":                      {apps: paintApp, linuxHost: linuxHost{flatpak: true, running: []string{"paint"}}, reason: "app_running", says: "app_running"},
		"a distribution package runs":       {apps: paintApp, linuxHost: linuxHost{installed: rpm, running: []string{"paint"}}, reason: "app_running", says: "app_running"},
		"the app runs, restore is off":      {apps: paintApp, off: true, linuxHost: linuxHost{flatpak: true, running: []string{"paint"}}, reason: "restore_not_enabled", says: "app_running"},
		"no list of the running apps":       {apps: paintApp, linuxHost: linuxHost{flatpak: true, silent: true}, reason: "process_observation_failed", says: "process_observation_failed"},
		"a Nix package":                     {apps: viewerApp, linuxHost: linuxHost{nix: true}, want: "viewer"},
		"a package in place of Nix":         {apps: viewerApp, linuxHost: linuxHost{installed: rpm}, want: "viewer"},
		"not in the setup, in Nix":          {apps: toolApp, linuxHost: linuxHost{nix: true}, want: "viewer"},
		"not in the setup, nor in Nix":      {apps: toolApp, reason: "target_not_detected", says: "target_not_detected"},
		"a new maker, no answer":            {apps: newMaker, reason: "restore_filtered"},
		"a new maker, no answer, a Flatpak": {apps: newMaker, linuxHost: linuxHost{flatpak: true}, reason: "restore_filtered"},
		"a new maker, no answer, --only":    {apps: newMaker, only: "paint", linuxHost: linuxHost{flatpak: true}, reason: "restore_filtered"},
		"a new maker, yes":                  {apps: newMaker, choices: itIsPaint, want: "flatpak"},
		"a new maker, yes, a Flatpak":       {apps: newMaker, choices: itIsPaint, linuxHost: linuxHost{flatpak: true}, want: "flatpak"},
		"a new maker, yes, a package":       {apps: newMaker, choices: itIsPaint, linuxHost: linuxHost{installed: rpm}, want: "personal"},
		"a new maker, yes, --only":          {apps: newMaker, choices: itIsPaint, only: "paint", want: "flatpak"},
		"one app of two, by --only paint":   {apps: paintApp + "," + viewerApp, only: "paint", linuxHost: linuxHost{flatpak: true, nix: true}, want: "flatpak"},
	} {
		t.Run(name, func(t *testing.T) {
			state.catalog = catalog
			home := state.use(t)
			module, entries := "apps.paint", savedKeys+","+savedBrushes
			if state.want == "viewer" || strings.HasSuffix(name, "in Nix") {
				module, entries = "apps.viewer", savedViewer
			}
			file := saveFromWindows(t, state.apps, entries, "", "")
			choices := ""
			if state.choices != "" {
				choices = writeTempManifest(t, state.choices)
			}
			places := map[string][]string{
				"flatpak": {paintKeys, paintData + "brushes/round.brush"}, "personal": {paintElsewhere, ".local/share/paint/brushes/round.brush"},
				"viewer": {"settings/viewer/config"},
			}
			before := map[string]string{paintKeys: "[View]\nsmooth=false\n", paintElsewhere: "[View]\nsmooth=false\n", "settings/viewer/config": "own"}
			putHome(t, home, before)
			written := func() (all []string) {
				for _, place := range slices.Concat(places["flatpak"], places["personal"], places["viewer"]) {
					if data, _ := os.ReadFile(filepath.Join(home, place)); string(data) != before[place] {
						all = append(all, place)
					}
				}
				return all
			}

			raw, e := RunPlan(PlanFlags{Manifest: file, Choices: choices, Only: state.only, RestoreFilter: state.filter})
			if e != nil {
				t.Fatalf("plan: %+v", e)
			}
			var said []string
			for _, w := range raw.(*PlanResult).Warnings {
				if slices.Contains([]string{"target_not_detected", "app_running", "process_observation_failed", "two_copies_installed"}, w.Code) && w.ModuleID != "" {
					said = append(said, w.Code)
				}
			}
			if strings.Join(said, " ") != state.says {
				t.Errorf("plan says %v, want %q", said, state.says)
			}
			for _, dryRun := range []bool{true, false} {
				raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: !state.off, DryRun: dryRun, Choices: choices, Only: state.only, RestoreFilter: state.filter})
				if e != nil {
					t.Fatalf("dry run %t: %+v", dryRun, e)
				}
				want := state.reason
				switch {
				case dryRun && state.ahead != "":
					want = state.ahead
				case want == "" && dryRun:
					want = "planned"
				case want == "":
					want = "restored"
				}
				if got := resolutionOf(raw.(*ApplyResult), module); got != want {
					t.Errorf("dry run %t: %s, want %s", dryRun, got, want)
				}
				if dryRun && len(written()) != 0 {
					t.Errorf("the preview wrote %v", written())
				}
			}
			if got := written(); !slices.Equal(got, places[state.want]) {
				t.Errorf("wrote %v, want %v", got, places[state.want])
			}
			if state.want == "" {
				return
			}
			if _, e := RunRevert(RevertFlags{}); e != nil {
				t.Fatalf("revert: %+v", e)
			}
			if left := written(); len(left) != 0 {
				t.Errorf("revert left %v", left)
			}
		})
	}
}

// A save can hold the settings of an app without the app. An app that this computer has is there and nobody is
// asked. Another one is an offer, and after the choice one run installs it and writes its files.
func TestSettingsWithoutTheirAppOnThisComputer(t *testing.T) {
	catalog := inventedCatalog(t)
	const take = `{"version":1,"target":"linux","apps":{"winget:Example.Paint":{"alternative":"paint"}}}`
	for name, state := range map[string]struct {
		linuxHost
		choices, status, files string
	}{
		"nobody chose it":         {status: "skipped", files: "target_not_detected"},
		"chosen":                  {choices: take, status: "installed", files: "restored"},
		"here as a Flatpak":       {linuxHost: linuxHost{flatpak: true}, status: "present", files: "restored"},
		"here as a package":       {linuxHost: linuxHost{installed: map[string]bool{"paint": true}}, status: "present", files: "restored"},
		"chosen and already here": {linuxHost: linuxHost{flatpak: true}, choices: take, status: "present", files: "restored"},
	} {
		t.Run(name, func(t *testing.T) {
			state.catalog = catalog
			state.use(t)
			file, choices := saveFromWindows(t, "", savedKeys+","+savedBrushes, "", ""), ""
			if state.choices != "" {
				choices = writeTempManifest(t, state.choices)
			}
			raw, e := RunPlan(PlanFlags{Manifest: file, Choices: choices})
			if e != nil {
				t.Fatalf("plan: %+v", e)
			}
			if rows := raw.(*PlanResult).Actions; len(rows) != 1 || rows[0].ID != "paint" || rows[0].Mapping == nil || (rows[0].PlannedAction == "skip") != (state.status == "skipped") ||
				rows[0].PlannedAction == "skip" && // Sketch, which stands in for it, and the app itself
					(len(rows[0].Mapping.Suggestions) != 2 || rows[0].Mapping.SourceID != "winget:Example.Paint") {
				t.Errorf("plan: %+v", rows)
			}
			applied, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true, Choices: choices})
			if e != nil {
				t.Fatalf("apply: %+v", e)
			}
			result := applied.(*ApplyResult)
			if len(result.Actions) != 1 || result.Actions[0].Status != state.status {
				t.Errorf("apply: %+v", result.Actions)
			}
			if got := resolutionOf(result, "apps.paint"); got != state.files {
				t.Errorf("the files: %s, want %s", got, state.files)
			}
		})
	}
}

func TestSavedFilesPreviewFollowsNixSetup(t *testing.T) {
	catalog := inventedCatalog(t)
	for name, tc := range map[string]struct {
		manual, noBootstrap bool
		preview             string
	}{
		"setup in the run": {preview: "planned"},
		"setup disabled":   {noBootstrap: true, preview: "target_not_detected"},
		"separate setup":   {manual: true, preview: "target_not_detected"},
	} {
		t.Run(name, func(t *testing.T) {
			home := (linuxHost{catalog: catalog, nix: true}).use(t)
			file := saveFromWindows(t, viewerApp, savedViewer, "", "")
			previous, ensure := newBootstrapperFn, bootstrapBackendsFn
			t.Cleanup(func() { newBootstrapperFn, bootstrapBackendsFn = previous, ensure })
			ready := false
			bootstraps := 0
			bootstrapBackendsFn = realEnsureBackends
			newBootstrapperFn = func() *bootstrap.Bootstrapper {
				detect := func(bootstrap.Backend) (bool, error) { return ready, nil }
				return &bootstrap.Bootstrapper{
					Detect: detect, Verify: detect,
					Install: func(bootstrap.Backend) error {
						ready = true
						bootstraps++
						return nil
					},
					NixSetup: func() bootstrap.Setup {
						return bootstrap.Setup{TerminalCommand: "setup-nix", NeedsTerminal: tc.manual}
					},
				}
			}

			const module = "apps.viewer"
			p := runTargetPlan(t, PlanFlags{Manifest: file})
			if warns := slices.ContainsFunc(p.Warnings, func(w CommandWarning) bool {
				return w.ModuleID == module && w.Code == "target_not_detected"
			}); warns != tc.manual {
				t.Errorf("plan has target_not_detected = %t, want %t", warns, tc.manual)
			}
			flags := ApplyFlags{Manifest: file, EnableRestore: true, DryRun: true, NoBootstrap: tc.noBootstrap}
			raw, err := RunApply(flags)
			if err != nil {
				t.Fatal(err)
			}
			if got := resolutionOf(raw.(*ApplyResult), module); got != tc.preview {
				t.Errorf("preview resolution = %q, want %q", got, tc.preview)
			}
			if bootstraps != 0 {
				t.Fatalf("plan or preview started setup %d times", bootstraps)
			}
			if _, err := os.Stat(filepath.Join(home, "settings/viewer/config")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("plan or preview wrote the saved file: %v", err)
			}
			flags.DryRun, flags.BootstrapBackends = false, !tc.noBootstrap
			raw, err = RunApply(flags)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.preview
			if want == "planned" {
				want = "restored"
			}
			if got := resolutionOf(raw.(*ApplyResult), module); got != want {
				t.Errorf("live resolution = %q, want %q", got, want)
			}
		})
	}
}

// One file has one writer. The save decides which one: its file, or without a proven one
// the preferences.
func TestAFileOrItsPreferences(t *testing.T) {
	unproven := strings.Replace(savedKeys, `%APPDATA%\\Paint`, `%APPDATA%\\Other`, 1)
	for name, state := range map[string]struct {
		linuxHost
		entries string
		want    string
		row     bool // the preference has a row
	}{
		"with the file":             {entries: savedKeys, linuxHost: linuxHost{flatpak: true}, want: "[View]\nsmooth=true\nnew=1\n"},
		"without the file":          {entries: savedBrushes, linuxHost: linuxHost{flatpak: true}, want: "[View]\nsmooth=true\n", row: true},
		"with an unproven file":     {entries: unproven, linuxHost: linuxHost{flatpak: true}, want: "[View]\nsmooth=true\n", row: true},
		"the file, but no app here": {entries: savedKeys, linuxHost: linuxHost{fails: true}, want: "[View]\nsmooth=false\n"},
	} {
		t.Run(name, func(t *testing.T) {
			state.catalog = inventedCatalog(t)
			home := state.use(t)
			file := saveFromWindows(t, paintApp, state.entries, savedSmooth, "")
			const before = "[View]\nsmooth=false\n"
			putHome(t, home, map[string]string{paintKeys: before})
			now := func() string {
				data, _ := os.ReadFile(filepath.Join(home, paintKeys))
				return string(data)
			}
			planned, e := RunPlan(PlanFlags{Manifest: file})
			if e != nil {
				t.Fatalf("plan: %+v", e)
			}
			away, e := RunPlan(PlanFlags{Manifest: file, Target: "linux"})
			if e != nil {
				t.Fatalf("plan --target: %+v", e)
			}
			raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
			if e != nil {
				t.Fatalf("apply: %+v", e)
			}
			for command, rows := range map[string]int{
				"plan": len(planned.(*PlanResult).Settings), "plan --target": len(away.(*PlanResult).Settings), "apply": len(raw.(*ApplyResult).Settings),
			} {
				if (rows == 1) != state.row || rows > 1 {
					t.Errorf("%s has %d preferences, want one: %t", command, rows, state.row)
				}
			}
			if now() != state.want {
				t.Errorf("the file has %q, want %q", now(), state.want)
			}
			if state.fails {
				return
			}
			if state.row {
				_, e = RunRollback(RollbackFlags{RunID: raw.(*ApplyResult).StateRunID, EnableRestore: true, Confirm: true})
			} else {
				_, e = RunRevert(RevertFlags{})
			}
			if e != nil {
				t.Fatalf("undo: %+v", e)
			}
			if now() != before {
				t.Errorf("the undo gives %q, want %q", now(), before)
			}
		})
	}
	// A save of the same system has both as today, and nobody asks for a proof.
	same := &manifest.Manifest{Version: 1, CaptureOS: "linux", Settings: []manifest.PortableSetting{{ModuleID: "apps.paint", ID: "smooth"}}}
	projectTransfer(same, "linux")
	takeSaved(same, inventedCatalog(t), "linux", nil)
	if len(same.Settings) != 1 {
		t.Error("a save of the same system lost its preference")
	}
}
