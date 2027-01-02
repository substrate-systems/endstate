// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/chocolatey"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// exampleApps are the installed apps of exampleComputer. The first two share
// the module apps.example-suite.
var exampleApps = map[string][]string{
	"windows": {"example-suite", "example-calendar", "example-editor", "example-notes"},
	"linux":   {"example-suite", "Example Suite", "example-editor", "example-notes"},
	"darwin":  {"example-suite", "example-suite-brew", "example-editor", "example-notes"},
}

// writeExampleCatalogue has modules of apps and one that only a folder matches.
// Each of them saves a file and a preference on every system. Linux has
// a desktop setting as well.
func writeExampleCatalogue(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	module := func(id, winget, linux, darwin string) {
		platform := func(matches, install string) string {
			return fmt.Sprintf(`{%[2]s"realization":"endstate-restore","matches":{%[1]s"pathExists":["${home}/.%[3]s/settings.json"]},
  "capture":{"files":[{"source":"${home}/.%[3]s/settings.json","dest":"apps/%[3]s/settings.json","optional":true}]},
  "restore":[{"type":"copy","source":"./payload/apps/%[3]s/settings.json","target":"${home}/.%[3]s/settings.json","optional":true}]}`, matches, install, id)
		}
		writeRepoFile(t, root, "modules/apps/"+id+"/module.jsonc", fmt.Sprintf(`{"moduleSchemaVersion":3,"id":"apps.%[1]s","displayName":"%[1]s","sensitivity":"low",
  "platforms":{"windows":%[2]s,"linux":%[3]s,"darwin":%[4]s},
  "portableSettings":{"tabs":{"type":"boolean","targets":{
    "windows":{"format":"jsonc","file":"AppData/Roaming/%[1]s/s.json","key":"tabs"},
    "linux":{"format":"jsonc","file":".config/%[1]s/s.json","key":"tabs"},
    "darwin":{"format":"jsonc","file":"Library/Application Support/%[1]s/s.json","key":"tabs"}}}}}`,
			id, platform(winget, ""), platform("", linux), platform("", darwin)))
	}
	install := func(body string) string { return `"class":"exact","install":{` + body + `},` }
	module("example-editor", `"winget":["Example.Editor"],`, install(`"ref":"example-editor"`), install(`"ref":"example-editor"`))
	module("example-notes", `"winget":["Example.Notes"],"uninstallDisplayName":["^Example Notes"],`, install(`"ref":"example-notes"`), install(`"ref":"example-notes"`))
	module("example-suite", `"winget":["Example.Suite","Example.Calendar"],`, install(`"driver":"flatpak","ref":"org.example.Suite"`), install(`"driver":"brew","ref":"cask:example-suite"`))
	module("example-gone", `"winget":["Example.Gone","Example.Lost"],`, install(`"ref":"example-gone"`), install(`"ref":"example-gone"`))
	module("example-folder", `"uninstallDisplayName":["^Example Folder"],`, ``, ``)
	writeRepoFile(t, root, "catalog/packages/example-suite.jsonc", `{"schemaVersion":1,"id":"example-suite","displayName":"Example Suite","nix":{"attribute":"example-suite"},
  "aliases":{"flatpak":["org.example.Suite"]},"configModule":"apps.example-suite"}`)
	desktop, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "desktop", "gnome-clock-show-date", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, root, "modules/desktop/gnome-clock-show-date/module.jsonc", string(desktop))
	if _, diagnostics, err := modules.GetCatalogWithDiagnostics(root); err != nil || len(diagnostics) != 0 {
		t.Fatalf("the example catalogue is not valid: %v %+v", err, diagnostics)
	}
	return root
}

// exampleComputer has goos, exampleApps and the settings of every example
// module. The returned function captures it.
func exampleComputer(t *testing.T, goos string) func(CaptureFlags) (savedSetup, *envelope.Error) {
	t.Helper()
	keepCaptureSeams(t)
	root, home := writeExampleCatalogue(t), t.TempDir()
	t.Setenv("ENDSTATE_ROOT", root)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, id := range []string{"example-editor", "example-notes", "example-suite", "example-folder"} {
		folder := map[string]string{"windows": "AppData/Roaming/", "linux": ".config/", "darwin": "Library/Application Support/"}[goos]
		putHome(t, home, map[string]string{
			"." + id + "/settings.json": `{"file":"of ` + id + `"}`,
			folder + id + "/s.json":     `{"tabs":true}`,
		})
	}
	resolveRepoRootFn = func() string { return root }
	captureGOOSFn = func() string { return goos }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	desktopSettingsBackend = versionedDesktop("51.2")
	desktopShellInstalledFn = func(string) bool { return false }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	newBrewDriverFn = failBrewDriverFn
	nix := func() (realizer.Realizer, error) {
		return &fakeRealizer{currentSet: nixSet("example-suite", "example-editor", "example-notes")}, nil
	}
	switch goos {
	case "windows":
		withUninstallList(t)
		resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
			if name != "winget" {
				return nil, chocolatey.ErrChocolateyNotAvailable
			}
			var found []driver.InstalledPackage
			for _, name := range []string{"Suite", "Calendar", "Editor", "Notes"} {
				found = append(found, driver.InstalledPackage{Ref: "Example." + name, DisplayName: "Example " + name, InventoryRelationshipKnown: true})
			}
			return fakeInstalledEnumerator{packages: found}, nil
		}
	case "linux":
		newRealizerFn = nix
		newFlatpakDriverFn = func() (driver.Driver, error) {
			return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "org.example.Suite", DisplayName: "Example Suite"}}}, nil
		}
		newHostPackagesFn = func() hostPackages { return fakeHostPackages{manager: distro.APT} }
		discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
			found := discovery.Result{SchemaVersion: discovery.SchemaVersion, NativeInventory: map[string][]string{"apt": {"example-tool"}},
				Sources: []discovery.SourceStatus{{ID: (discovery.FlatpakAdapter{}).ID(), State: discovery.SourceSucceeded}}}
			for _, id := range []string{"example-suite", "example-editor", "example-notes"} {
				found.Resolved = append(found.Resolved, discovery.ResolvedIntent{ID: id, Installable: id})
			}
			return found, nil
		}
	case "darwin":
		newRealizerFn = nix
		newBrewDriverFn = func() (driver.Driver, error) {
			return &fakeBrewEnumerator{apps: []driver.InstalledPackage{{Ref: "cask:example-suite", DisplayName: "example-suite"}}}, nil
		}
	}
	return func(flags CaptureFlags) (savedSetup, *envelope.Error) { return captureTo(t, flags) }
}

func captureTo(t *testing.T, flags CaptureFlags) (savedSetup, *envelope.Error) {
	t.Helper()
	if flags.Out == "" {
		flags.Out = filepath.Join(t.TempDir(), "setup.endstate")
	}
	raw, err := RunCapture(flags)
	if err != nil {
		return savedSetup{}, err
	}
	saved := readSavedSetup(t, raw.(*CaptureResult).OutputPath)
	saved.Answer = raw.(*CaptureResult)
	saved.Warnings = saved.Answer.Warnings
	return saved, nil
}

func keepCaptureSeams(t *testing.T) {
	t.Helper()
	keepSeams(t)
	a, b, c, d := resolveRepoRootFn, captureGOOSFn, loadCaptureModuleCatalogFn, resolveCaptureEnumeratorFn
	e, f, g := discoverLinuxFn, desktopSettingsBackend, desktopShellInstalledFn
	t.Cleanup(func() {
		resolveRepoRootFn, captureGOOSFn, loadCaptureModuleCatalogFn, resolveCaptureEnumeratorFn = a, b, c, d
		discoverLinuxFn, desktopSettingsBackend, desktopShellInstalledFn = e, f, g
	})
}

// savedSetup is what a setup file holds, read from the file itself.
type savedSetup struct {
	Path        string
	Apps        []string
	Preferences []string          // app: module/key
	Files       []string          // the module that each saved file came from
	Texts       []string          // what these files say
	Entries     []string          // every name in the file
	IDs         map[string]string // of the apps, by package, by driver and package, or by key in the list of installed software
	Inventory   map[string][]string
	Additive    bool
	Warnings    []CommandWarning
	Answer      *CaptureResult // nil when only the file was read
}

func readSavedSetup(t *testing.T, path string) savedSetup {
	t.Helper()
	extracted, err := bundle.ExtractBundle(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	dir := filepath.Dir(extracted)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	raw, err := os.ReadFile(extracted)
	if err != nil {
		t.Fatal(err)
	}
	var mf manifest.Manifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		t.Fatal(err)
	}
	saved := savedSetup{Path: path, IDs: map[string]string{}, Inventory: mf.SourceInventory, Additive: mf.AdditiveOnly}
	for _, app := range mf.Apps {
		saved.Apps = append(saved.Apps, app.ID)
		for _, ref := range app.Refs {
			saved.IDs[ref], saved.IDs[app.Driver+" "+ref] = app.ID, app.ID // Nix and Homebrew can use one name
		}
		if app.Fingerprint != nil {
			saved.IDs[app.Fingerprint.Key] = app.ID
		}
	}
	for _, s := range mf.Settings {
		saved.Preferences = append(saved.Preferences, s.AppID+": "+s.ModuleID+"/"+s.ID)
	}
	err = filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, name)
		saved.Entries = append(saved.Entries, filepath.ToSlash(rel))
		content, err := os.ReadFile(name)
		if _, owner, found := strings.Cut(string(content), `{"file":"of `); found {
			saved.Files = append(saved.Files, strings.TrimSuffix(strings.TrimSpace(owner), `"}`))
			saved.Texts = append(saved.Texts, string(content))
		} else if strings.HasSuffix(rel, "clock-show-date.json") {
			saved.Files = append(saved.Files, "desktop")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(saved.Apps)
	slices.Sort(saved.Files)
	slices.Sort(saved.Texts)
	return saved
}

// without is s as a capture leaves it that saves nothing of a module and, with
// app, does not save that app.
func (s savedSetup) without(module, app string) savedSetup {
	gone := func(list []string, match func(string) bool) []string {
		return slices.DeleteFunc(slices.Clone(list), match)
	}
	s.Files = gone(s.Files, func(name string) bool { return "apps."+name == module })
	s.Preferences = gone(s.Preferences, func(name string) bool { return strings.Contains(name, ": "+module+"/") })
	s.Apps = gone(s.Apps, func(id string) bool { return id == app })
	return s
}

func sameSetup(t *testing.T, what string, got, want savedSetup) {
	t.Helper()
	text := func(s savedSetup) string {
		return fmt.Sprintf("apps %q, preferences %q, files %q, inventory %v, additiveOnly %v", s.Apps, s.Preferences, s.Files, s.Inventory, s.Additive)
	}
	if got, want := text(got), text(want); got != want {
		t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

// everything is the capture without --exclude, which holds each app, file and
// preference of the computer.
func everything(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) savedSetup {
	t.Helper()
	all, err := capture(CaptureFlags{})
	if err != nil {
		t.Fatalf("capture: %+v", err)
	}
	files := []string{"example-editor", "example-folder", "example-notes", "example-suite"}
	if goos == "linux" {
		files = append([]string{"desktop"}, files...)
	}
	apps := slices.Clone(exampleApps[goos])
	slices.Sort(apps)
	if !slices.Equal(all.Apps, apps) || !slices.Equal(all.Files, files) || len(all.Preferences) != 3 || all.Additive ||
		goos == "linux" && len(all.Inventory["apt"]) != 1 {
		t.Fatalf("this capture does not hold everything: %+v", all)
	}
	return all
}

// playedSystems are the systems that a test over the whole catalogue plays. Linux plays
// all. The others play their own, which only they have in earnest: reading files costs
// several times as much there, and the package has a limit of time.
func playedSystems() []string {
	if runtime.GOOS != modules.PlatformLinux {
		return []string{runtime.GOOS}
	}
	return []string{modules.PlatformWindows, modules.PlatformLinux, modules.PlatformDarwin}
}

// played reports whether a test takes its case number i here: Linux takes all, and the
// others one of n, for the same reason.
func played(i, n int) bool { return runtime.GOOS == modules.PlatformLinux || i%n == 0 }

func onEachSystem(t *testing.T, test func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error))) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		t.Run(goos, func(t *testing.T) { test(t, goos, exampleComputer(t, goos)) })
	}
}

// A module that is left out keeps its app. A left-out app takes its settings
// with it, also when a folder matches them. Everything else is as before: the
// settings that a folder or the desktop gives, and the distribution packages.
func TestCaptureLeavesOutOnlyWhatIsNamed(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		all := everything(t, goos, capture)
		module, err := capture(CaptureFlags{Exclude: "apps.example-editor"})
		if err != nil {
			t.Fatalf("a module: %+v", err)
		}
		sameSetup(t, "without a module", module, all.without("apps.example-editor", ""))
		app, err := capture(CaptureFlags{Exclude: "example-notes"})
		if err != nil {
			t.Fatalf("an app: %+v", err)
		}
		want := all.without("apps.example-notes", "example-notes")
		want.Additive = true // the shorter list must not remove apps elsewhere
		sameSetup(t, "without an app", app, want)
		both, err := capture(CaptureFlags{Exclude: " example-notes, apps.example-editor,,example-notes"})
		if err != nil {
			t.Fatalf("an app and a module: %+v", err)
		}
		sameSetup(t, "without an app and a module", both, want.without("apps.example-editor", ""))
		for file, module := range map[string]string{module.Path: "example-editor", app.Path: "example-notes"} {
			for _, name := range readSavedSetup(t, file).Entries {
				if strings.Contains(name, module) {
					t.Errorf("the file still has %s", name)
				}
			}
		}
	})
}

// A client can switch off a group of settings for all apps that have it. It sends the ID of the module,
// as configModules[] and moduleIds have it, and the apps stay.
func TestCaptureLeavesOutAGroupOfSettingsForEachApp(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		const group = "apps.example-suite"
		all := everything(t, goos, capture)
		having := 0
		for _, app := range all.Answer.AppsIncluded {
			if slices.Contains(app.ModuleIDs, group) {
				having++
			}
		}
		if having != 2 {
			t.Fatalf("%d apps have the group, want 2: %+v", having, all.Answer.AppsIncluded)
		}
		pair := exampleApps[goos][:2]
		without := func(what string, got savedSetup, want savedSetup) {
			t.Helper()
			want.Additive = got.Additive // whether an app is missing, which other tests hold
			sameSetup(t, what, got, want)
			for _, app := range got.Answer.AppsIncluded {
				if slices.Contains(app.ModuleIDs, group) || len(app.SettingIDsByModule[group])+len(app.KeepsSettingIDs[group]) > 0 {
					t.Errorf("%s: the answer still has it at %+v", what, app)
				}
			}
			for _, warning := range []string{"excluded_settings_kept", "excluded_preferences_left_out"} {
				if got.says(warning, group) {
					t.Errorf("%s: %+v", what, got.Warnings)
				}
			}
			for _, name := range got.Entries {
				if strings.Contains(name, "example-suite") {
					t.Errorf("%s: the file still has %s", what, name)
				}
			}
		}
		for _, flags := range []CaptureFlags{{}, {Update: true, Manifest: all.Path}} {
			flags.Exclude = group
			one, err := capture(flags)
			if err != nil {
				t.Fatalf("without the group: %+v", err)
			}
			without(fmt.Sprintf("update %v", flags.Update), one, all.without(group, ""))
			for _, out := range pair {
				flags.Exclude = out + "," + group
				both, err := capture(flags)
				if err != nil {
					t.Fatalf("without the group and %s: %+v", out, err)
				}
				without(fmt.Sprintf("update %v, and without %s", flags.Update, out), both, all.without(group, out))
			}
		}
	})
}

// The settings of a module stay as long as one saved app uses them. Its preferences
// then belong to that app, if the module names the package of that app, and else leave.
func TestCaptureKeepsSettingsThatAnotherAppUses(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		all := everything(t, goos, capture)
		pair := exampleApps[goos][:2]
		for i, out := range pair {
			one, err := capture(CaptureFlags{Exclude: out})
			if err != nil {
				t.Fatalf("without %s: %+v", out, err)
			}
			want := all.without("", out)
			want.Additive = true
			want.Preferences = nil
			for _, p := range all.Preferences {
				if strings.Contains(p, "apps.example-suite/") {
					if goos == "darwin" && i == 1 { // the module names only the copy that leaves
						continue
					}
					p = pair[1-i] + ": apps.example-suite/tabs"
				}
				want.Preferences = append(want.Preferences, p)
			}
			slices.Sort(one.Preferences)
			slices.Sort(want.Preferences)
			sameSetup(t, "without "+out, one, want)
			if !one.says("excluded_settings_kept", "apps.example-suite") || one.says("excluded_preferences_left_out", "apps.example-suite") != (len(want.Preferences) < len(all.Preferences)) {
				t.Errorf("without %s: %+v", out, one.Warnings)
			}
		}
		none, err := capture(CaptureFlags{Exclude: strings.Join(pair, ",")})
		if err != nil {
			t.Fatalf("without both: %+v", err)
		}
		want := all.without("apps.example-suite", pair[0]).without("", pair[1])
		want.Additive = true
		sameSetup(t, "without both", none, want)
	})
}

// An ID that names nothing, and no ID at all, end the run before it writes.
func TestCaptureRefusesAnUnknownExclusion(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		for value, named := range map[string]string{
			"example-notes,example-nothing":           "example-nothing",
			"apps.example-notes,apps.example-nothing": "apps.example-nothing",
			"Example-Notes":                           "Example-Notes",
			" ":                                       "--exclude",
			",":                                       "--exclude",
		} {
			dir := t.TempDir()
			_, err := capture(CaptureFlags{Exclude: value, Out: filepath.Join(dir, "setup.endstate")})
			if err == nil || err.Code != envelope.ErrManifestValidationError || !strings.Contains(err.Message, named) || strings.Contains(err.Message, "example-notes") {
				t.Errorf("--exclude %q: %+v, want %s that names %s", value, err, envelope.ErrManifestValidationError, named)
			}
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("--exclude %q wrote %v", value, left)
			}
		}
	})
}

// earlierSetup is a setup of goos with an app that is not installed any more
// and with the editor under an ID of its own.
func earlierSetup(t *testing.T, goos string) string {
	t.Helper()
	refs := map[string][2]string{"windows": {"Example.Editor", "Example.Gone"}, "linux": {"example-editor", "example-gone"}, "darwin": {"example-editor", "example-gone"}}[goos]
	return writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"earlier","captureOs":%[1]q,"apps":[
  {"id":"my-editor","refs":{%[1]q:%[2]q}},{"id":"example-gone","refs":{%[1]q:%[3]q}}],"settings":[
  {"appId":"example-gone","moduleId":"apps.example-gone","id":"tabs","sourceOs":%[1]q,"value":true},
  {"appId":"example-gone","moduleId":"apps.example-retired","id":"tabs","sourceOs":%[1]q,"value":true},
  {"appId":"my-editor","moduleId":"apps.example-editor","id":"tabs","sourceOs":%[1]q,"value":false}]}`, goos, refs[0], refs[1]))
}

// An app that an earlier save left out does not come back with --update, and neither do its settings.
func TestUpdateLeavesOutTheSettingsOfALeftOutApp(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		first, err := capture(CaptureFlags{Exclude: "example-notes"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		second, err := capture(CaptureFlags{Update: true, Manifest: first.Path})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if !slices.Equal(second.Apps, first.Apps) || !slices.Equal(second.Files, first.Files) || !slices.Equal(second.Preferences, first.Preferences) || slices.Contains(second.Files, "example-notes") {
			t.Errorf("an update brought back what was left out: %+v, before %+v", second, first)
		}
		third, err := capture(CaptureFlags{Update: true, Manifest: second.Path, Only: "example-notes"})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if !slices.Contains(third.Preferences, "example-notes: apps.example-notes/tabs") || len(third.Apps) != len(first.Apps)+1 {
			t.Errorf("--only did not add the app and its settings: %+v", third)
		}
	})
}

// --update merges first, so --exclude also takes out what only the earlier
// capture has.
func TestCaptureLeavesOutWhatTheEarlierCaptureHas(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		update := func(exclude string) savedSetup {
			t.Helper()
			saved, err := capture(CaptureFlags{Update: true, Manifest: earlierSetup(t, goos), Exclude: exclude})
			if err != nil {
				t.Fatalf("--update --exclude %q: %+v", exclude, err)
			}
			return saved
		}
		all := update("")
		if !slices.Contains(all.Apps, "example-gone") || !slices.Contains(all.Apps, "my-editor") || len(all.Preferences) != 4 {
			t.Fatalf("this update does not hold the earlier apps: %+v", all)
		}
		without := func(module, app string) savedSetup {
			want := all.without(module, app)
			want.Additive = app != ""
			return want
		}
		sameSetup(t, "an app that only the earlier capture has", update("example-gone"), without("apps.example-gone", "example-gone"))
		sameSetup(t, "the settings of that app", update("apps.example-gone"), without("apps.example-gone", ""))
		sameSetup(t, "a module that only the earlier capture knows", update("apps.example-retired"), all)
		sameSetup(t, "the settings of an app that both have", update("apps.example-editor"), without("apps.example-editor", ""))
		// Both IDs of one app name it: the earlier one, and the one that this computer gives.
		for _, id := range []string{"my-editor", "example-editor"} {
			sameSetup(t, id, update(id), without("apps.example-editor", "my-editor"))
		}
	})
}

// An earlier capture can hold a preference of an app that it has in no list, and
// its ID is one that --exclude takes.
func TestCaptureLeavesOutAnAppOfWhichOnlyAPreferenceIsThere(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		earlier := writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"earlier","captureOs":%[1]q,"apps":[],"settings":[
  {"appId":"only-here","moduleId":"apps.example-gone","id":"tabs","sourceOs":%[1]q,"value":true}]}`, goos))
		all, err := capture(CaptureFlags{Update: true, Manifest: earlier})
		if err != nil || !slices.Contains(all.Preferences, "only-here: apps.example-gone/tabs") {
			t.Fatalf("this update does not hold the preference: %+v %+v", all, err)
		}
		saved, err := capture(CaptureFlags{Update: true, Manifest: earlier, Exclude: "only-here"})
		if err != nil {
			t.Fatalf("--update --exclude: %+v", err)
		}
		sameSetup(t, "without the app", saved, all.without("apps.example-gone", ""))
	})
}

// --exclude narrows what --only chose.
func TestCaptureExcludesFromASelection(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		chosen := CaptureFlags{Only: "example-editor,example-notes,apps.example-folder"}
		all, err := capture(chosen)
		if err != nil {
			t.Fatalf("--only: %+v", err)
		}
		chosen.Exclude = "example-notes,apps.example-folder,example-suite"
		some, err := capture(chosen)
		if err != nil {
			t.Fatalf("--only and --exclude: %+v", err)
		}
		sameSetup(t, "--only and --exclude", some, all.without("apps.example-notes", "example-notes").without("apps.example-folder", ""))
	})
}

// An earlier value that this computer cannot read again goes to an app that stays and
// has a package of the module. An app with another package gets it by no name, so else it leaves.
func TestCaptureHandsAnEarlierValueToTheAppThatStays(t *testing.T) {
	capture := exampleComputer(t, "windows")
	const byName = `{"id":"a-copy","displayName":"Example Gone","refs":{"windows":"Other.Copy"}}`
	for _, test := range []struct{ why, apps, appID, exclude, want string }{
		{"to a package", `{"id":"gone","refs":{"windows":"Example.Gone"}},{"id":"lost","refs":{"windows":"Example.Lost"}}`, "gone", "gone", "lost"},
		{"to the package, not the name", byName + `,{"id":"gone","refs":{"windows":"Example.Gone"}},{"id":"lost","refs":{"windows":"Example.Lost"}}`, "gone", "gone", "lost"},
		{"not to a name", byName + `,{"id":"gone","refs":{"windows":"Example.Gone"}}`, "gone", "gone", ""},
		{"of an app that is in no list", `{"id":"lost","refs":{"windows":"Example.Lost"}}`, "only-here", "only-here", "lost"},
	} {
		earlier := writeTempManifest(t, fmt.Sprintf(`{"version":1,"name":"earlier","captureOs":"windows","apps":[%s],"settings":[
  {"appId":%q,"moduleId":"apps.example-gone","id":"tabs","sourceOs":"windows","value":true}]}`, test.apps, test.appID))
		saved, err := capture(CaptureFlags{Update: true, Manifest: earlier, Exclude: test.exclude})
		if err != nil {
			t.Fatalf("%s: %+v", test.why, err)
		}
		left := slices.ContainsFunc(saved.Preferences, func(p string) bool { return strings.HasPrefix(p, test.appID+": ") })
		if slices.Contains(saved.Apps, test.exclude) || left || slices.Contains(saved.Preferences, test.want+": apps.example-gone/tabs") != (test.want != "") ||
			saved.says("excluded_preferences_left_out", "apps.example-gone") != (test.want == "") {
			t.Errorf("%s: apps %q, preferences %q", test.why, saved.Apps, saved.Preferences)
		}
	}
}

// An app that is not here has its name only in the earlier capture.
func TestCaptureKnowsTheNameOfAnEarlierApp(t *testing.T) {
	capture := exampleComputer(t, "windows")
	earlier := writeTempManifest(t, `{"version":1,"name":"earlier","captureOs":"windows","apps":[
  {"id":"old-one","displayName":"Example Folder 9","refs":{"windows":"Other.Thing"}}]}`)
	saved, err := capture(CaptureFlags{Update: true, Manifest: earlier, Exclude: "old-one"})
	if err != nil {
		t.Fatalf("capture: %+v", err)
	}
	if slices.Contains(saved.Files, "example-folder") {
		t.Errorf("the settings of the app that is left out are still there: %q", saved.Files)
	}
}

// A save that never holds settings needs no word about them. A portable save holds preferences.
func TestCaptureWithoutSettingsSaysNothingAboutThem(t *testing.T) {
	exampleComputer(t, "windows")
	install("windows", []aCopy{{"winget", "Example.Notes", "Example Notes"}, {"winget", "Example.Notes.Beta", "Example Notes Beta"}})
	for _, flags := range []CaptureFlags{{}, {Sanitize: true}, {Portable: true}} {
		flags.Exclude, flags.Drivers = "example-notes", []string{"winget", "chocolatey"}
		flags.Out = filepath.Join(t.TempDir(), "setup.endstate")
		raw, err := RunCapture(flags)
		if err != nil {
			t.Fatalf("%+v: %+v", flags, err)
		}
		says := slices.ContainsFunc(raw.(*CaptureResult).Warnings, func(w CommandWarning) bool { return strings.HasPrefix(w.Code, "excluded_settings_") })
		if want := !flags.Sanitize; says != want {
			t.Errorf("sanitize %v, portable %v: a warning about settings = %v", flags.Sanitize, flags.Portable, says)
		}
	}
}

// Windows can list an app that no installer names. Its module is known by that
// name, and leaving the app out leaves out what the folder of the module holds.
func TestCaptureLeavesOutAListedAppWithItsFolder(t *testing.T) {
	capture := exampleComputer(t, "windows")
	readARPInventoryFn = func() []arp.Entry {
		return []arp.Entry{{Key: "Example.Folder", DisplayName: "Example Folder 3", Publisher: "Example"}}
	}
	saved, err := capture(CaptureFlags{Exclude: "example-folder"})
	if err != nil {
		t.Fatalf("capture: %+v", err)
	}
	if slices.Contains(saved.Apps, "example-folder") || slices.Contains(saved.Files, "example-folder") || !slices.Contains(saved.Files, "example-notes") {
		t.Errorf("the listed app or its settings are still there: %+v", saved)
	}
}

// Neither an event nor a warning speaks of an app as part of a capture that
// leaves it out, and the counts add up.
func TestCaptureReportsWithoutTheExcludedApp(t *testing.T) {
	exampleComputer(t, "windows")
	resolveCaptureEnumeratorFn = func(name string, _ bool) (driver.InstalledEnumerator, error) {
		if name == "chocolatey" {
			return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "notes", DisplayName: "Example Notes"}}}, nil
		}
		return fakeInstalledEnumerator{packages: []driver.InstalledPackage{{Ref: "Example.Notes", DisplayName: "Example Notes"}, {Ref: "Example.Editor", DisplayName: "Example Editor"}}}, nil
	}
	run := func(exclude string) (*CaptureResult, string) {
		t.Helper()
		var result *CaptureResult
		events := captureStderr(t, func() {
			raw, err := RunCapture(CaptureFlags{Drivers: []string{"winget", "chocolatey"}, Exclude: exclude, Events: "jsonl", Out: filepath.Join(t.TempDir(), "setup.endstate")})
			if err != nil {
				t.Fatalf("capture: %+v", err)
			}
			result = raw.(*CaptureResult)
		})
		return result, events
	}
	duplicate := func(r *CaptureResult) bool {
		return slices.ContainsFunc(r.Warnings, func(w CommandWarning) bool { return w.Code == "possible_duplicate" })
	}
	all, events := run("")
	if !duplicate(all) || !strings.Contains(events, `"id":"Example.Notes"`) {
		t.Fatalf("this capture has no second copy: %+v", all.Warnings)
	}
	some, events := run("example-notes")
	if duplicate(some) || strings.Contains(events, `"id":"Example.Notes"`) {
		t.Errorf("the run still speaks of the excluded app: %+v\n%s", some.Warnings, events)
	}
	if some.Counts.TotalFound != 3 || some.Counts.Included != 2 || some.Counts.Skipped != 1 {
		t.Errorf("counts = %+v, want 3 found, 2 included, 1 skipped", some.Counts)
	}
}

// Without anything left, a capture fails and says that the exclusion is the
// reason. The file that is already there stays as it is.
func TestCaptureWritesNothingWhenNothingIsLeft(t *testing.T) {
	onEachSystem(t, func(t *testing.T, goos string, capture func(CaptureFlags) (savedSetup, *envelope.Error)) {
		discover := discoverLinuxFn
		discoverLinuxFn = func(ctx context.Context, request discovery.Request, r realizer.Realizer) (discovery.Result, error) {
			found, err := discover(ctx, request, r)
			found.NativeInventory = nil
			return found, err
		}
		apps := strings.Join(exampleApps[goos], ",")
		folders := ",apps.example-folder"
		if goos == "linux" {
			folders += ",desktop.gnome-clock-show-date"
		}
		for name, flags := range map[string]CaptureFlags{
			"everything":           {Exclude: apps + folders},
			"shared":               {Exclude: "example-notes", Only: "example-notes", Share: true},
			"the only choice":      {Exclude: "example-notes", Only: "example-notes"},
			"apps, no settings":    {Exclude: apps, Portable: true},
			"apps, an example":     {Exclude: apps, Sanitize: true},
			"everything, --update": {Exclude: strings.Replace(apps, "example-editor", "my-editor,example-gone", 1) + folders, Update: true, Manifest: earlierSetup(t, goos)},
		} {
			dir := t.TempDir()
			flags.Out = filepath.Join(dir, "setup.endstate")
			putHome(t, dir, map[string]string{"setup.endstate": "earlier save"})
			saved, err := capture(flags)
			if err == nil || err.Code != envelope.ErrCaptureFailed || !strings.Contains(err.Message, "--exclude") {
				t.Errorf("%s: %+v, err = %+v, want %s that names --exclude", name, saved, err, envelope.ErrCaptureFailed)
			}
			there, _ := os.ReadDir(dir)
			if kept, _ := os.ReadFile(flags.Out); len(there) != 1 || string(kept) != "earlier save" {
				t.Errorf("%s: the capture wrote %v, and the file has %q", name, there, kept)
			}
		}
		// One preference or one folder is enough for a save.
		if saved, err := capture(CaptureFlags{Exclude: apps}); err != nil || !slices.Contains(saved.Files, "example-folder") || len(saved.Apps) != 0 {
			t.Errorf("without the apps: %+v %+v, want the folder", saved, err)
		}
	})
}

// The same where a Linux computer has one package or only one settings file.
func TestCaptureSaysThatNothingIsLeft(t *testing.T) {
	capture := exampleComputer(t, "linux")
	newFlatpakDriverFn = func() (driver.Driver, error) { return nil, errNoFlatpakDriver }
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{SchemaVersion: discovery.SchemaVersion, Resolved: []discovery.ResolvedIntent{{ID: "example-notes", Installable: "example-notes"}}}, nil
	}
	nothingLeft := func(what string, flags CaptureFlags) {
		t.Helper()
		saved, err := capture(flags)
		if err == nil || err.Code != envelope.ErrCaptureFailed || !strings.Contains(err.Message, "--exclude") {
			t.Errorf("%s: %+v, err = %+v, want %s that names --exclude", what, saved, err, envelope.ErrCaptureFailed)
		}
	}
	nothingLeft("an app and folders", CaptureFlags{Exclude: "example-notes,apps.example-editor,apps.example-suite,apps.example-folder"})
	nothingLeft("an app, without files", CaptureFlags{Exclude: "example-notes", Portable: true})

	// Only a settings file is there, and its module is left out.
	useShippedCatalogue(t)
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	file := filepath.Join(t.TempDir(), "ripgreprc")
	if err := os.WriteFile(file, []byte("--smart-case\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	discoverLinuxFn = func(context.Context, discovery.Request, realizer.Realizer) (discovery.Result, error) {
		return discovery.Result{SchemaVersion: discovery.SchemaVersion,
			Settings:      []discovery.SettingsCandidate{{ID: "apps.ripgrep", ModuleID: "apps.ripgrep", Actions: []discovery.SettingsAction{discovery.SettingsCapture}}},
			SettingsFiles: []discovery.SettingsFilePlan{{Realization: modules.RealizationHomeManager, CandidateID: "apps.ripgrep", Codec: "bounded-regular-file-v1", Target: "${xdg.config}/ripgrep/ripgreprc", Source: file}}}, nil
	}
	nothingLeft("one settings file", CaptureFlags{Exclude: "apps.ripgrep"})
}

// useShippedCatalogue answers for Linux with the catalogue of this repository.
func useShippedCatalogue(t *testing.T) {
	t.Helper()
	keepCaptureSeams(t)
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	resolveRepoRootFn = func() string { return repo }
	captureGOOSFn = func() string { return "linux" }
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
}

// Settings that an earlier setup recorded for Home Manager follow the same rule.
// git has a module of its name, openssh one of another name, fzf none, and of
// starship only the settings are there.
func TestCaptureLeavesOutRecordedHomeManagerSettings(t *testing.T) {
	useShippedCatalogue(t)
	var installed []capturedApp
	for _, id := range []string{"git", "openssh", "fzf", "bat", "example-game"} {
		installed = append(installed, capturedApp{ID: id, Refs: map[string]string{"linux": id}})
	}
	for exclude, want := range map[string]string{
		"git":             `{"starship":{"enable":true},"fzf":{"enable":true},"bat":{},"ssh":{}}`,
		"apps.git":        `{"starship":{"enable":true},"fzf":{"enable":true},"bat":{},"ssh":{}}`,
		"openssh":         `{"git":{},"starship":{"enable":true},"fzf":{"enable":true},"bat":{}}`,
		"apps.ssh-config": `{"git":{},"starship":{"enable":true},"fzf":{"enable":true},"bat":{}}`,
		"fzf":             `{"git":{},"starship":{"enable":true},"bat":{},"ssh":{}}`,
		"starship":        `{"git":{},"fzf":{"enable":true},"bat":{},"ssh":{}}`,
		"example-game":    `{"git":{},"starship":{"enable":true},"fzf":{"enable":true},"bat":{},"ssh":{}}`,
	} {
		flags := &CaptureFlags{Exclude: exclude, linuxSettingsApps: map[string]bool{"starship": true}}
		if _, err := leaveOut(flags, installed, installed, nil, &manifest.Manifest{}, nil); err != nil {
			t.Fatalf("--exclude %s: %+v", exclude, err)
		}
		on := &manifest.ProgramToggle{Enable: true}
		recorded := &manifest.HomeManagerConfig{Settings: &manifest.HomeManagerSettings{
			Git: &manifest.GitSettings{}, Starship: on, Fzf: on, Bat: &manifest.BatSettings{}, SSH: &manifest.SSHSettings{},
		}}
		home, warnings := projectCaptureHomeManager(recorded, flags, captureSelection{})
		if home == nil || len(warnings) != 0 {
			t.Errorf("--exclude %s: %+v %+v, want the settings of the others and no warning", exclude, home, warnings)
			continue
		}
		if got, _ := json.Marshal(home.Settings); string(got) != want {
			t.Errorf("--exclude %s:\n got %s\nwant %s", exclude, got, want)
		}
		// A reference to a secret does not say which program reads it.
		recorded.Secrets = []manifest.HomeManagerSecret{{Name: "EXAMPLE_TOKEN", Path: "/run/example/token"}}
		if home, warnings := projectCaptureHomeManager(recorded, flags, captureSelection{}); home == nil || len(home.Secrets) != 0 || len(warnings) != 1 {
			t.Errorf("--exclude %s: %+v %+v, want no secret and a warning", exclude, home, warnings)
		}
		// Endstate cannot look into the person's own configuration, so it does not
		// save one that can hold the settings of the excluded program.
		if home, warnings := projectCaptureHomeManager(&manifest.HomeManagerConfig{Flake: "github:example/dots#me"}, flags, captureSelection{}); home != nil || len(warnings) != 1 {
			if exclude != "example-game" { // no program of Home Manager
				t.Errorf("--exclude %s: %+v %+v, want no configuration and a warning", exclude, home, warnings)
			}
		}
	}
}

// Settings that only an earlier capture recorded for Home Manager are in no list of
// files, and the result speaks of them all the same.
func TestCaptureSaysThatRecordedSettingsStay(t *testing.T) {
	capture := exampleComputer(t, "linux")
	root := resolveRepoRootFn()
	// The shipped module has files on Windows only, and Home Manager settings on Linux.
	for _, name := range []string{"catalog/home-manager/registry.jsonc", "modules/apps/git/module.jsonc"} {
		shipped, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		writeRepoFile(t, root, name, string(shipped))
	}
	install("linux", []aCopy{{"nix", "git", ""}, {"flatpak", "org.example.Git", "Git"}})
	earlier := writeTempManifest(t, `{"version":1,"name":"earlier","captureOs":"linux","apps":[],"homeManager":{"settings":{"git":{"userName":"Example"}}}}`)
	for exclude, stays := range map[string]bool{"Git-flatpak": true, "Git-flatpak,git": false} {
		saved, err := capture(CaptureFlags{Update: true, Manifest: earlier, Exclude: exclude})
		if err != nil {
			t.Fatalf("--exclude %s: %+v", exclude, err)
		}
		if says := saved.says("excluded_settings_kept", "apps.git"); says != stays {
			t.Errorf("--exclude %s: says that the settings stay = %v: %+v", exclude, says, saved.Warnings)
		}
	}
}

// An ID that only the earlier capture names is no mistake, wherever that names
// it and also when the catalogue has dropped the module or its whole tier.
func TestCaptureKnowsTheModulesOfTheEarlierCapture(t *testing.T) {
	useShippedCatalogue(t)
	earlier := &manifest.Manifest{
		ConfigModules:     []string{"apps.example-one"},
		ConfigCaptures:    []manifest.ConfigCapture{{ModuleID: "apps.example-two"}},
		LegacyConfigLanes: []manifest.LegacyConfigLane{{ModuleID: "apps.example-three"}},
		Settings:          []manifest.PortableSetting{{AppID: "example-app", ModuleID: "example-tier.four"}},
	}
	for _, id := range []string{"apps.example-one", "apps.example-two", "apps.example-three", "example-tier.four"} {
		flags := &CaptureFlags{Exclude: id}
		if _, err := leaveOut(flags, nil, nil, nil, earlier, nil); err != nil || !flags.exclusion.modules[id] {
			t.Errorf("--exclude %s: %+v, %+v", id, err, flags.exclusion)
			continue
		}
		out := captureManifestOutput{Settings: slices.Clone(earlier.Settings)}
		if flags.exclusion.settle(&out); (len(out.Settings) == 0) != (id == "example-tier.four") {
			t.Errorf("--exclude %s: settings %+v", id, out.Settings)
		}
		if _, err := leaveOut(&CaptureFlags{Exclude: id}, nil, nil, nil, &manifest.Manifest{}, nil); err == nil {
			t.Errorf("--exclude %s: no error without the earlier capture", id)
		}
	}
}
