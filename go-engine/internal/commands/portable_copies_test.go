// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// linuxSources answers the package queries that discovery and the Flatpak lane
// make on a distribution with RPM or, when arch is set, pacman packages.
type linuxSources struct {
	rpm, arch, flatpak []string
	noFlatpak          bool // Flatpak is not installed
	queryFails         bool // discovery cannot list Flatpaks
	laneFails          bool // the Flatpak capture lane cannot list them
}

func (s linuxSources) Run(_ context.Context, command discovery.Command) ([]byte, error) {
	var lines []string
	if command.Path == "flatpak" {
		switch {
		case s.noFlatpak:
			return nil, discovery.ErrNotAvailable
		case s.queryFails:
			return nil, errors.New("flatpak does not answer")
		}
		if slices.Contains(command.Args, "--app") {
			for _, ref := range s.flatpak {
				lines = append(lines, ref+"\t1.0")
			}
		}
	} else if command.Path == "pacman" {
		for _, name := range s.arch {
			lines = append(lines, name+" 1.0-1")
		}
	} else {
		for _, name := range s.rpm {
			lines = append(lines, name+"\t1.0\tx86_64")
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// captureFromSources runs a whole Linux capture with the shipped package
// catalogue and modules. It returns the preferences as "module/id=value" and the
// warnings about them by module, and the file that it wrote.
func captureFromSources(t *testing.T, sources linuxSources, home string, flags CaptureFlags) ([]string, map[string][]CommandWarning, string) {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	packages, err := packagecatalog.Load(filepath.Join(repo, "catalog", "packages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_ROOT", repo)
	oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldFlatpak, oldHost := resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn, newHostPackagesFn
	defer func() {
		resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn, newHostPackagesFn = oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldFlatpak, oldHost
	}()
	resolveRepoRootFn = func() string { return repo }
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) {
		if len(flags.Drivers) > 0 {
			return &fakeRealizer{currentSet: setOf(1)}, nil
		}
		return nil, ErrNoRealizer
	}
	newFlatpakDriverFn = func() (driver.Driver, error) {
		if sources.noFlatpak {
			return nil, errors.New("flatpak is not on PATH")
		}
		lane := &fakeBrewEnumerator{}
		for _, ref := range sources.flatpak {
			lane.apps = append(lane.apps, driver.InstalledPackage{Ref: ref, DisplayName: ref})
		}
		if sources.laneFails {
			lane.err = errors.New("flatpak does not answer")
		}
		return lane, nil
	}
	var packageLists discovery.Adapter = discovery.RPMAdapter{Runner: sources}
	host := fakeHostPackages{manager: distro.DNF, installed: map[string]bool{}}
	if sources.arch != nil {
		packageLists = discovery.ArchAdapter{Runner: sources}
		host.manager = distro.Pacman
	}
	for _, name := range append(slices.Clone(sources.rpm), sources.arch...) {
		host.installed[name] = true
	}
	newHostPackagesFn = func() hostPackages { return host }
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, _ realizer.Realizer) (discovery.Result, error) {
		return discovery.Orchestrator{
			Catalog:      packages,
			NixpkgsInput: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111",
			Adapters:     []discovery.Adapter{packageLists, discovery.FlatpakAdapter{Runner: sources}},
		}.Discover(ctx, request)
	}
	if flags.Out == "" && flags.Manifest == "" {
		flags.Out = filepath.Join(t.TempDir(), "captured.jsonc")
	}
	var result *CaptureResult
	withFakeGenerations(nil, nil, func() {
		raw, captureErr := RunCapture(flags)
		if captureErr != nil {
			t.Fatalf("capture: %+v", captureErr)
		}
		result = raw.(*CaptureResult)
	})
	var written struct {
		Settings []struct {
			ModuleID, ID string
			Value        json.RawMessage
		}
	}
	if err := json.Unmarshal(readCaptureManifestBytes(t, result.OutputPath), &written); err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, s := range written.Settings {
		values = append(values, s.ModuleID+"/"+s.ID+"="+string(s.Value))
	}
	slices.Sort(values)
	warnings := map[string][]CommandWarning{}
	for _, w := range result.Warnings {
		if strings.HasPrefix(w.ModuleID, "apps.") {
			warnings[w.ModuleID] = append(warnings[w.ModuleID], w)
		}
	}
	return values, warnings, result.OutputPath
}

// putHome writes settings files below home.
func putHome(t *testing.T, home string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// twoCopies is a home with settings files of both copies of three apps, which
// differ in every value.
func twoCopies(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	putHome(t, home, map[string]string{
		".var/app/com.visualstudio.code/config/Code/User/settings.json":   `{"editor.tabSize": 2}`,
		".var/app/org.keepassxc.KeePassXC/config/keepassxc/keepassxc.ini": "[GUI]\nCompactMode=true\n",
		".var/app/com.obsproject.Studio/config/obs-studio/user.ini":       "[BasicWindow]\nSysTrayEnabled=true\n",
		".config/Code/User/settings.json":                                 `{"editor.tabSize": 4}`,
		".config/keepassxc/keepassxc.ini":                                 "[GUI]\nCompactMode=false\n",
		".config/obs-studio/user.ini":                                     "[BasicWindow]\nSysTrayEnabled=false\n",
	})
	return home
}

var (
	threeRPMs       = []string{"code", "keepassxc", "obs-studio"}
	threeFlatpaks   = []string{"com.obsproject.Studio", "com.visualstudio.code", "org.keepassxc.KeePassXC"}
	threeNames      = map[string]string{"apps.keepassxc": "KeePassXC", "apps.obs-studio": "OBS Studio", "apps.vscode": "Visual Studio Code"}
	flatpakValues   = []string{"apps.keepassxc/appearance.compact=true", "apps.obs-studio/tray.show=true", "apps.vscode/editor.tabSize=2"}
	personalValues  = []string{"apps.keepassxc/appearance.compact=false", "apps.obs-studio/tray.show=false", "apps.vscode/editor.tabSize=4"}
	keptFromEarlier = "The transfer keeps the value from the earlier capture."
)

// A capture reads the file of the copy that is installed: the Flatpak's own
// file, or the person's configuration directory for a distribution package. A
// file that a removed copy left behind is never that copy's.
func TestCaptureReadsPreferencesOnlyFromTheInstalledCopy(t *testing.T) {
	every := slices.Sorted(maps.Keys(threeNames))
	const notNamed, notListed = "from a source that Endstate does not know", "Flatpak apps could not be listed"
	for label, state := range map[string]struct {
		sources linuxSources
		values  []string
		says    string // empty: no warning
		warned  []string
	}{
		"Flatpaks only":        {sources: linuxSources{flatpak: threeFlatpaks}, values: flatpakValues},
		"both copies":          {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks}, values: flatpakValues},
		"RPM only":             {sources: linuxSources{rpm: threeRPMs}, values: personalValues},
		"RPM only, no Flatpak": {sources: linuxSources{rpm: threeRPMs, noFlatpak: true}, values: personalValues},
		// Arch names its build of Code - OSS "code". That program has its own
		// settings directory.
		"another program under the same name": {sources: linuxSources{arch: []string{"code"}}, says: notNamed, warned: []string{"apps.vscode"}},
		"neither":                             {sources: linuxSources{rpm: []string{"ripgrep"}}},
		"the lane cannot list":                {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks, laneFails: true}, says: notListed, warned: every},
		"discovery cannot list":               {sources: linuxSources{rpm: threeRPMs, queryFails: true}, says: notListed, warned: every},
		"lane fails, Flatpak copy only":       {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, laneFails: true}, says: notListed, warned: []string{"apps.vscode"}},
	} {
		t.Run(label, func(t *testing.T) {
			values, warnings, _ := captureFromSources(t, state.sources, twoCopies(t), CaptureFlags{})
			if !slices.Equal(values, state.values) {
				t.Errorf("captured %v, want %v", values, state.values)
			}
			if got := slices.Sorted(maps.Keys(warnings)); !slices.Equal(got, state.warned) {
				t.Errorf("warned for %v, want %v: %+v", got, state.warned, warnings)
			}
			for module, said := range warnings {
				if len(said) != 1 || said[0].Code != "setting_owner_unavailable" || !strings.Contains(said[0].Message, state.says) ||
					!strings.Contains(said[0].Message, threeNames[module]) || !strings.Contains(said[0].Message, "capture again") || strings.Contains(said[0].Message, "earlier capture") {
					t.Errorf("%s: %+v", module, said)
				}
			}
		})
	}

	// A selection of the catalogue entry leaves out the Flatpak's own row, and
	// the Flatpak is still installed.
	t.Run("selection without the Flatpak row", func(t *testing.T) {
		_, warnings, _ := captureFromSources(t, linuxSources{flatpak: threeFlatpaks}, twoCopies(t), CaptureFlags{Only: "vscode"})
		if len(warnings) != 0 {
			t.Errorf("warned about an installed Flatpak: %+v", warnings)
		}
	})
}

// capture --update keeps the value of a preference that this capture did not
// read. It says so once per module, whatever the cause, and says what to do.
func TestUpdateSaysWhichEarlierValuesStay(t *testing.T) {
	for label, state := range map[string]struct {
		sources linuxSources
		flags   CaptureFlags
		next    string
	}{
		"the apps left":          {sources: linuxSources{rpm: []string{"ripgrep"}}, next: "capture without --update"},
		"Flatpak was not asked":  {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks}, flags: CaptureFlags{Drivers: []string{"nix"}}, next: "--drivers"},
		"Flatpak does not list":  {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks, laneFails: true}, next: "flatpak list"},
		"another app was chosen": {sources: linuxSources{rpm: []string{"ripgrep"}, flatpak: threeFlatpaks}, flags: CaptureFlags{Only: "ripgrep"}, next: "--only"},
	} {
		t.Run(label, func(t *testing.T) {
			home := twoCopies(t)
			_, _, earlier := captureFromSources(t, linuxSources{flatpak: threeFlatpaks}, home, CaptureFlags{})
			state.flags.Manifest, state.flags.Out, state.flags.Update = earlier, earlier, true
			values, warnings, _ := captureFromSources(t, state.sources, home, state.flags)
			if !slices.Equal(values, flatpakValues) {
				t.Errorf("captured %v", values)
			}
			for module, name := range threeNames {
				said := warnings[module]
				if len(said) != 1 || said[0].Code != "setting_owner_unavailable" || !strings.Contains(said[0].Message, name) ||
					!strings.Contains(said[0].Message, keptFromEarlier) || !strings.Contains(said[0].Message, state.next) {
					t.Errorf("%s: %+v", module, said)
				}
			}
		})
	}
}

// A preference that this version no longer places on Linux leaves the transfer.
// That is not a read error, and the person learns which app and what to do.
func TestUpdateSaysThatAnUnplacedValueIsLeftOut(t *testing.T) {
	earlier := writeTempManifest(t, `{"version":1,"name":"earlier","captureOs":"linux",
	"apps":[{"id":"vscode","driver":"flatpak","refs":{"linux":"com.visualstudio.code"}}],
	"settings":[{"appId":"vscode","moduleId":"apps.vscode","sourceOs":"linux","id":"editor.retired","value":true}]}`)
	values, warnings, _ := captureFromSources(t, linuxSources{flatpak: threeFlatpaks}, twoCopies(t), CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
	if !slices.Equal(values, flatpakValues) {
		t.Errorf("captured %v", values)
	}
	said := warnings["apps.vscode"]
	if len(said) != 1 || said[0].Code != "setting_unavailable" || !strings.Contains(said[0].Message, "Visual Studio Code") ||
		!strings.Contains(said[0].Message, "editor.retired") || !strings.Contains(said[0].Message, "Set it again on the new system.") {
		t.Errorf("warnings %+v", said)
	}
}

// A value of a form that the preference does not carry was read, so the earlier
// value goes. The person learns the app, the preference and the next step.
func TestCaptureSaysThatAValueIsNotCarried(t *testing.T) {
	home := t.TempDir()
	file := filepath.FromSlash(".var/app/com.visualstudio.code/config/Code/User/settings.json")
	sources := linuxSources{flatpak: []string{"com.visualstudio.code"}}
	putHome(t, home, map[string]string{file: `{"editor.tabSize": 2}`})
	_, _, earlier := captureFromSources(t, sources, home, CaptureFlags{})
	putHome(t, home, map[string]string{file: `{"editor.tabSize": "wide"}`})
	values, warnings, _ := captureFromSources(t, sources, home, CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
	said := warnings["apps.vscode"]
	if len(values) != 0 || len(said) != 1 || said[0].Code != "setting_unreadable" ||
		said[0].Message != "Visual Studio Code sets editor.tabSize to a value that Endstate does not carry, so the transfer leaves it out. Set it again on the new system." {
		t.Errorf("captured %v, warnings %+v", values, warnings)
	}
}

// Without the settings catalogue a capture reads no preference, so an update
// keeps the earlier values and says so.
func TestUpdateWithoutTheCatalogueKeepsEarlierValues(t *testing.T) {
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return map[string]*modules.Module{}, nil }
	prior := []manifest.PortableSetting{{AppID: "vscode", ModuleID: "apps.vscode", SourceOS: "linux", ID: "editor.tabSize", Value: json.RawMessage("2")}}
	var out captureManifestOutput
	warnings := capturePortable(CaptureFlags{Update: true}, nil, &out, prior, installedCopies{})
	if len(out.Settings) != 1 || out.Settings[0].ID != "editor.tabSize" {
		t.Errorf("the transfer holds %+v", out.Settings)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0].Message, keptFromEarlier) || !strings.Contains(warnings[0].Message, "Run endstate bootstrap, then capture again.") {
		t.Errorf("warnings %+v", warnings)
	}
}

// The default browser is not a file of the Flatpak. A distribution's Firefox
// keeps the defaults that it has.
func TestCaptureReadsTheDefaultBrowserOfADistributionCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the desktop association tool is a shell script here")
	}
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	putHome(t, home, map[string]string{
		".config/mimeapps.list": "[Default Applications]\nx-scheme-handler/http=org.mozilla.firefox.desktop\nx-scheme-handler/https=org.mozilla.firefox.desktop\n",
		"bin/xdg-mime":          "#!/bin/sh\necho org.mozilla.firefox.desktop\n",
	})
	if err := os.Chmod(filepath.Join(home, "bin", "xdg-mime"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	for label, sources := range map[string]linuxSources{
		"RPM":                      {rpm: []string{"firefox"}},
		"RPM, no Flatpak list":     {rpm: []string{"firefox"}, queryFails: true},
		"Flatpak":                  {flatpak: []string{"org.mozilla.firefox"}},
		"both copies of a browser": {rpm: []string{"firefox"}, flatpak: []string{"org.mozilla.firefox"}},
	} {
		t.Run(label, func(t *testing.T) {
			values, warnings, _ := captureFromSources(t, sources, home, CaptureFlags{})
			if want := []string{"apps.firefox/default.http=true", "apps.firefox/default.https=true"}; !slices.Equal(values, want) || len(warnings) != 0 {
				t.Errorf("captured %v, warnings %+v", values, warnings)
			}
		})
	}
}

// A value that stays from the earlier capture because its file cannot be read is
// not this run's value, and the warning says so.
func TestCaptureSaysThatAKeptValueIsTheEarlierOne(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, ".var/app/com.visualstudio.code/config/Code/User/settings.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	out := ""
	sources := linuxSources{flatpak: []string{"com.visualstudio.code"}}
	for index, content := range []string{`{"editor.tabSize": 2}`, `{"editor.tabSize":`} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		flags := CaptureFlags{}
		if index > 0 {
			flags = CaptureFlags{Manifest: out, Out: out, Update: true}
		}
		values, warnings, written := captureFromSources(t, sources, home, flags)
		out = written
		if !slices.Equal(values, []string{"apps.vscode/editor.tabSize=2"}) {
			t.Fatalf("captured %v", values)
		}
		kept := 0
		for _, w := range warnings["apps.vscode"] {
			if w.Code == "setting_unreadable" && strings.Contains(w.Message, "Visual Studio Code") && strings.Contains(w.Message, "editor.tabSize") &&
				strings.Contains(w.Message, "then capture again") && strings.Contains(w.Message, keptFromEarlier) {
				kept++
			}
		}
		if kept != index {
			t.Errorf("capture %d: %+v", index+1, warnings["apps.vscode"])
		}
	}
}

// OBS has yet to move global.ini into user.ini: capture and apply leave user.ini
// alone and say what the person does next.
func TestOlderSettingsFileIsReportedWithTheNextStep(t *testing.T) {
	const folder = ".var/app/com.obsproject.Studio/config/obs-studio/"
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, folder), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, folder, "global.ini"), []byte("[General]\nLastVersion=503316480\n[BasicWindow]\nSysTrayEnabled=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := func(t *testing.T, warnings []CommandWarning, again string) {
		t.Helper()
		count := 0
		for _, w := range warnings {
			if w.Code == "app_migration_pending" && w.ModuleID == "apps.obs-studio" &&
				strings.Contains(w.Message, "Start the current version of OBS Studio once, close it, then "+again+" again.") {
				count++
			}
		}
		if count != 1 {
			t.Errorf("warnings %+v", warnings)
		}
	}

	values, warnings, _ := captureFromSources(t, linuxSources{flatpak: []string{"com.obsproject.Studio"}}, home, CaptureFlags{})
	if len(values) != 0 {
		t.Errorf("captured %v", values)
	}
	said(t, warnings["apps.obs-studio"], "capture")

	withShippedCatalog(t)
	flatpak := &fakeBrewDriver{installed: map[string]bool{}}
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil },
		fakeHostPackages{manager: distro.DNF, installed: map[string]bool{}})
	placeOnHostOS(t, "linux")
	mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
	"apps":[{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}],
	"settings":[{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"tray.show","value":false},
	{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"snapping.enabled","value":false}]}`)
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		raw, e := RunPlan(PlanFlags{Manifest: mf})
		if e != nil {
			t.Fatal(e)
		}
		said(t, raw.(*PlanResult).Warnings, "apply")
		raw, e = RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		applied := raw.(*ApplyResult)
		said(t, applied.Warnings, "apply")
		if len(applied.Settings) != 2 || applied.Settings[0].Reason != "app_migration_pending" || applied.Settings[1].Reason != "app_migration_pending" {
			t.Errorf("settings %+v", applied.Settings)
		}
		if _, err := os.Lstat(filepath.Join(home, folder, "user.ini")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("apply created user.ini beside global.ini: %v", err)
		}
	})
}

// withShippedCatalog places apps with the modules of this repository.
func withShippedCatalog(t *testing.T) {
	t.Helper()
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return modules.GetCatalog(filepath.Join("..", "..", ".."))
	}
}

// fromWindows is what a Windows desktop hands over: six apps with one preference
// each. sixFiles gives each app's settings file as its Flatpak names it.
const fromWindows = `{"version":1,"name":"from-windows","captureOs":"windows","apps":[
{"id":"code","refs":{"windows":"Microsoft.VisualStudioCode"}},
{"id":"codium","refs":{"windows":"VSCodium.VSCodium"}},
{"id":"zed","refs":{"windows":"ZedIndustries.Zed"}},
{"id":"keepassxc","refs":{"windows":"KeePassXCTeam.KeePassXC"}},
{"id":"flameshot","refs":{"windows":"Flameshot.Flameshot"}},
{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}],
"settings":[
{"appId":"code","moduleId":"apps.vscode","sourceOs":"windows","id":"editor.tabSize","value":3},
{"appId":"codium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.tabSize","value":3},
{"appId":"zed","moduleId":"apps.zed","sourceOs":"windows","id":"tab_size","value":3},
{"appId":"keepassxc","moduleId":"apps.keepassxc","sourceOs":"windows","id":"appearance.compact","value":true},
{"appId":"flameshot","moduleId":"apps.flameshot","sourceOs":"windows","id":"capture.magnifier","value":true},
{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"tray.show","value":true}]}`

var sixFiles = map[string]struct{ ref, file, before, after string }{
	"code":      {"com.visualstudio.code", "Code/User/settings.json", "{\n  \"editor.tabSize\": 8\n}\n", "{\n  \"editor.tabSize\": 3\n}\n"},
	"codium":    {"com.vscodium.codium", "VSCodium/User/settings.json", "{\n  \"editor.tabSize\": 8\n}\n", "{\n  \"editor.tabSize\": 3\n}\n"},
	"zed":       {"dev.zed.Zed", "zed/settings.json", "{\n  \"tab_size\": 8\n}\n", "{\n  \"tab_size\": 3\n}\n"},
	"keepassxc": {"org.keepassxc.KeePassXC", "keepassxc/keepassxc.ini", "[GUI]\nCompactMode=false\n", "[GUI]\nCompactMode=true\n"},
	"flameshot": {"org.flameshot.Flameshot", "flameshot/flameshot.ini", "[General]\nshowMagnifier=false\n", "[General]\nshowMagnifier=true\n"},
	"obs":       {"com.obsproject.Studio", "obs-studio/user.ini", "[BasicWindow]\nSysTrayEnabled=false\n", "[BasicWindow]\nSysTrayEnabled=true\n"},
}

// The preferences arrive in the copy that is installed, no second copy is
// installed beside it, plan and verify look at the same file, and undo gives the
// earlier file back.
func TestPreferencesFromWindowsReachTheInstalledCopy(t *testing.T) {
	withShippedCatalog(t)
	distribution := map[distro.Manager]map[string]string{
		distro.APT:    {"code": "code", "codium": "codium", "keepassxc": "keepassxc-full", "flameshot": "flameshot", "obs": "obs-studio"},
		distro.DNF:    {"code": "code", "codium": "codium", "zed": "zed", "keepassxc": "keepassxc", "flameshot": "flameshot", "obs": "obs-studio"},
		distro.Pacman: {"code": "visual-studio-code-bin", "codium": "vscodium-bin", "zed": "zed", "keepassxc": "keepassxc", "flameshot": "flameshot", "obs": "obs-studio"},
		distro.Zypper: {"code": "code", "codium": "codium", "zed": "zed", "keepassxc": "keepassxc", "flameshot": "flameshot", "obs": "obs-studio"},
	}
	for manager, packages := range distribution {
		for _, copies := range []string{"distribution copy", "both copies", "own configuration directory"} {
			t.Run(string(manager)+", "+copies, func(t *testing.T) {
				home, config := t.TempDir(), ""
				t.Setenv("HOME", home)
				t.Setenv("USERPROFILE", home)
				t.Setenv("ENDSTATE_ROOT", t.TempDir())
				personal := filepath.Join(home, ".config")
				if copies == "own configuration directory" {
					config = t.TempDir()
					personal = config
				}
				t.Setenv("XDG_CONFIG_HOME", config)
				present, flatpaks := map[string]bool{}, map[string]bool{}
				read, unread := map[string]string{}, map[string]string{}
				for app, file := range sixFiles {
					inFlatpak := filepath.Join(home, ".var/app", file.ref, "config", file.file)
					inPersonal := filepath.Join(personal, file.file)
					read[app], unread[app] = inPersonal, inFlatpak
					if name := packages[app]; name != "" {
						present[name] = true
					}
					// Zed has no apt package that the module can name.
					if copies == "both copies" || packages[app] == "" {
						flatpaks[file.ref] = true
						read[app], unread[app] = inFlatpak, inPersonal
					}
					for _, path := range []string{inFlatpak, inPersonal} {
						if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(path, []byte(file.before), 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
				holds := func(when string, after bool) {
					t.Helper()
					for app, file := range sixFiles {
						want := file.before
						if after {
							want = file.after
						}
						if data, err := os.ReadFile(read[app]); err != nil || string(data) != want {
							t.Errorf("%s, %s: %q (%v), want %q", when, app, data, err, want)
						}
						if data, err := os.ReadFile(unread[app]); err != nil || string(data) != file.before {
							t.Errorf("%s, %s: wrote for a copy that is not used: %q (%v)", when, app, data, err)
						}
					}
				}
				flatpak := &fakeBrewDriver{installed: flatpaks}
				withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: manager, installed: present})
				placeOnHostOS(t, "linux")
				mf := writeTempManifest(t, fromWindows)
				withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
					raw, e := RunPlan(PlanFlags{Manifest: mf})
					if e != nil {
						t.Fatal(e)
					}
					for _, s := range raw.(*PlanResult).Settings {
						if s.Status != "drift" {
							t.Errorf("plan: %+v", s)
						}
					}
					raw, e = RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					applied := raw.(*ApplyResult)
					if len(flatpak.installCalls) != 0 {
						t.Errorf("installed a second copy: %v", flatpak.installCalls)
					}
					for _, s := range applied.Settings {
						if s.Status != "applied" {
							t.Errorf("apply: %+v", s)
						}
					}
					holds("after apply", true)
					raw, e = RunVerify(VerifyFlags{Manifest: mf})
					if e != nil {
						t.Fatal(e)
					}
					settings := 0
					for _, item := range raw.(*VerifyResult).Results {
						if item.Type == "setting" && item.Status == "pass" {
							settings++
						}
					}
					if settings != len(sixFiles) {
						t.Errorf("verify passed %d preferences: %+v", settings, raw.(*VerifyResult).Results)
					}
					if _, e = RunRollback(RollbackFlags{RunID: applied.StateRunID, EnableRestore: true, Confirm: true}); e != nil {
						t.Fatal(e)
					}
					holds("after undo", false)
				})
			})
		}
	}
}

// Cursor has no Flatpak, and its Nix package needs a consent. A Cursor from the
// distribution gets the preferences, and Nix installs none beside it.
func TestCursorPreferencesReachTheDistributionPackage(t *testing.T) {
	withShippedCatalog(t)
	for manager, name := range map[distro.Manager]string{distro.APT: "cursor", distro.DNF: "cursor", distro.Pacman: "cursor-bin"} {
		t.Run(string(manager), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
				fakeHostPackages{manager: manager, installed: map[string]bool{name: true}})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
			"apps":[{"id":"cursor","refs":{"windows":"Anysphere.Cursor"}}],
			"settings":[{"appId":"cursor","moduleId":"apps.cursor","sourceOs":"windows","id":"editor.tabSize","value":3}]}`)
			choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:Anysphere.Cursor":{"allowUnfree":true}}}`)
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunApply(ApplyFlags{Manifest: mf, Choices: choices, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				if len(applied.Actions) != 1 || applied.Actions[0].Reason != ReasonHostProvided || len(applied.Settings) != 1 || applied.Settings[0].Status != "applied" {
					t.Errorf("actions %+v, settings %+v", applied.Actions, applied.Settings)
				}
			})
			if data, err := os.ReadFile(filepath.Join(home, ".config/Cursor/User/settings.json")); err != nil || !strings.Contains(string(data), `"editor.tabSize": 3`) {
				t.Errorf("Cursor reads %q (%v)", data, err)
			}
		})
	}
}

// A package that has an app's name and that the module does not name is another
// program. Its settings are not the app's, so nothing is written.
func TestApplyWritesNothingForAPackageThatTheModuleDoesNotName(t *testing.T) {
	withShippedCatalog(t)
	home := twoCopies(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.Pacman, installed: map[string]bool{"code": true}})
	placeOnHostOS(t, "linux")
	mf := writeTempManifest(t, `{"version":1,"name":"from-arch","captureOs":"linux",
	"apps":[{"id":"vscode","driver":"flatpak","refs":{"linux":"com.visualstudio.code"},"equivalents":{"pacman":["code"]}}],
	"settings":[{"appId":"vscode","moduleId":"apps.vscode","sourceOs":"linux","id":"editor.tabSize","value":3}]}`)
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		if s := raw.(*ApplyResult).Settings; len(s) != 1 || s[0].Status != "skipped" || s[0].Reason != "setting_owner_unavailable" {
			t.Errorf("settings %+v", s)
		}
	})
}

// VSCodium's own package is in no package catalogue, so a capture knows it only
// from the package list. Its preferences still travel under the app that the
// same list places on the next machine.
func TestPreferencesOfAnInventoryPackageTravel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	const file = ".config/VSCodium/User/settings.json"
	putHome(t, home, map[string]string{file: `{"editor.tabSize": 5}`})
	values, warnings, captured := captureFromSources(t, linuxSources{rpm: []string{"codium"}}, home, CaptureFlags{})
	if !slices.Equal(values, []string{"apps.vscodium/editor.tabSize=5"}) || len(warnings) != 0 {
		t.Fatalf("captured %v, warnings %+v", values, warnings)
	}

	withShippedCatalog(t)
	next := t.TempDir()
	t.Setenv("HOME", next)
	t.Setenv("USERPROFILE", next)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"codium": true}})
	placeOnHostOS(t, "linux")
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		if _, e := RunApply(ApplyFlags{Manifest: captured, EnableRestore: true}); e != nil {
			t.Fatal(e)
		}
	})
	if data, err := os.ReadFile(filepath.Join(next, file)); err != nil || !strings.Contains(string(data), `"editor.tabSize": 5`) {
		t.Errorf("the next machine holds %q (%v)", data, err)
	}
}

// A distribution can still ship an OBS that writes global.ini, and a later OBS
// refuses to start when user.ini stands beside it. Without a settings file the
// package's version is not known, so nothing is written.
func TestApplyWaitsForTheFirstSettingsFileOfADistributionOBS(t *testing.T) {
	withShippedCatalog(t)
	const global = ".config/obs-studio/global.ini"
	for label, state := range map[string]struct {
		files map[string]string
		waits bool
	}{
		"never started":                 {waits: true},
		"an older version has started":  {files: map[string]string{global: "[General]\nLastVersion=503316480\n"}, waits: true},
		"a current version has started": {files: map[string]string{global: "[General]\nLastVersion=553648131\n"}},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			putHome(t, home, state.files)
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
				fakeHostPackages{manager: distro.APT, installed: map[string]bool{"obs-studio": true}})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
			"apps":[{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}],
			"settings":[{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"tray.show","value":false}]}`)
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				_, err := os.Lstat(filepath.Join(home, ".config/obs-studio/user.ini"))
				if state.waits != errors.Is(err, fs.ErrNotExist) || len(applied.Settings) != 1 || state.waits != (applied.Settings[0].Reason == "app_migration_pending") {
					t.Errorf("settings %+v, user.ini: %v", applied.Settings, err)
				}
			})
		})
	}
}

// A bundle without a source system restores whole files. They too go to the copy
// that is installed.
func TestWholeFileRestoreReachesTheInstalledCopy(t *testing.T) {
	withShippedCatalog(t)
	const file = "Code/User/settings.json"
	for label, state := range map[string]struct {
		rpm, flatpak bool
		want         string
	}{
		"distribution copy": {rpm: true, want: ".config/" + file},
		"both copies":       {rpm: true, flatpak: true, want: ".var/app/com.visualstudio.code/config/" + file},
		"no copy yet":       {want: ".var/app/com.visualstudio.code/config/" + file},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			withLinuxLanes(t, func() (driver.Driver, error) {
				return &fakeBrewDriver{installed: map[string]bool{"com.visualstudio.code": state.flatpak}}, nil
			}, fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"code": state.rpm}})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"older-bundle",
			"apps":[{"id":"vscode","refs":{"windows":"Microsoft.VisualStudioCode"}}],
			"restore":[{"type":"copy","source":"./configs/vscode/settings.json","target":"%APPDATA%\\Code\\User\\settings.json","optional":true,"fromModule":"apps.vscode"}]}`)
			putHome(t, filepath.Dir(mf), map[string]string{"configs/vscode/settings.json": `{"editor.tabSize":3}`})
			const earlier = `{"editor.tabSize":8}`
			both := []string{".config/" + file, ".var/app/com.visualstudio.code/config/" + file}
			putHome(t, home, map[string]string{both[0]: earlier, both[1]: earlier})
			changed := func() (files []string) {
				for _, candidate := range both {
					if data, _ := os.ReadFile(filepath.Join(home, candidate)); string(data) != earlier {
						files = append(files, candidate)
					}
				}
				return files
			}
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				if _, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true}); e != nil {
					t.Fatal(e)
				}
				if files := changed(); !slices.Equal(files, []string{state.want}) {
					t.Errorf("restored %v, want %s", files, state.want)
				}
				if _, e := RunRevert(RevertFlags{}); e != nil {
					t.Fatal(e)
				}
				if files := changed(); len(files) != 0 {
					t.Errorf("revert left %v", files)
				}
			})
		})
	}
}
