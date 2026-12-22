// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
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
	rpm, apt, arch, flatpak []string
	noFlatpak               bool   // Flatpak is not installed
	queryFails              bool   // discovery cannot list Flatpaks
	laneFails               bool   // the Flatpak capture lane cannot list them
	version                 string // of each distribution package, instead of a new one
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
	} else if command.Path == "apt-mark" {
		lines = s.apt
	} else if command.Path == "dpkg-query" {
		for _, name := range s.apt {
			lines = append(lines, name+"\t1.0\tii \tno\toptional\tutils")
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
	if sources.apt != nil {
		packageLists = discovery.DebianAdapter{Runner: sources}
		host.manager = distro.APT
	}
	for _, name := range slices.Concat(sources.rpm, sources.arch, sources.apt) {
		host.installed[name] = true
		if sources.version != "" {
			host.versions = map[string]string{name: sources.version}
		}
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
		putFile(t, filepath.Join(home, name), content)
	}
}

func putFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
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

	// The person installed the Flatpak too and never set it up.
	t.Run("both copies, only the package has settings", func(t *testing.T) {
		home := twoCopies(t)
		if err := os.RemoveAll(filepath.Join(home, ".var")); err != nil {
			t.Fatal(err)
		}
		values, warnings, _ := captureFromSources(t, linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks}, home, CaptureFlags{})
		if !slices.Equal(values, personalValues) || len(warnings) != 0 {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
	})
	// ~/.config can hold a file that a removed package left behind.
	t.Run("a snap", func(t *testing.T) {
		oldRoot := hostRoot
		defer func() { hostRoot = oldRoot }()
		hostRoot = t.TempDir()
		putFile(t, filepath.Join(hostRoot, "snap/code/current/meta/snap.yaml"), "")
		values, warnings, _ := captureFromSources(t, linuxSources{rpm: []string{"ripgrep"}}, twoCopies(t), CaptureFlags{})
		said := warnings["apps.vscode"]
		if len(values) != 0 || len(warnings) != 1 || len(said) != 1 || said[0].Code != "setting_owner_unavailable" ||
			said[0].Message != "Visual Studio Code is installed as the snap code. Endstate does not read the preferences of that copy. Install the Flatpak of Visual Studio Code, set it up there and capture again." {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
	})
	t.Run("an OBS that does not read user.ini", func(t *testing.T) {
		values, warnings, _ := captureFromSources(t, linuxSources{rpm: []string{"obs-studio"}, version: "30.2.3"}, twoCopies(t), CaptureFlags{})
		said := warnings["apps.obs-studio"]
		if len(values) != 0 || len(warnings) != 1 || len(said) != 1 || said[0].Code != "app_version_unsupported" || !strings.Contains(said[0].Message, "OBS Studio 30.2.3 is installed") ||
			!strings.HasSuffix(said[0].Message, "Update OBS Studio, or install its Flatpak and set it up there, then capture again.") {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
	})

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

// A file that is not there says nothing about its preferences. The app can be a
// fresh installation, so capture --update keeps the earlier values.
func TestUpdateKeepsEarlierValuesWithoutASettingsFile(t *testing.T) {
	home := twoCopies(t)
	sources := linuxSources{flatpak: threeFlatpaks}
	_, _, earlier := captureFromSources(t, sources, home, CaptureFlags{})
	if err := os.RemoveAll(filepath.Join(home, ".var")); err != nil {
		t.Fatal(err)
	}
	values, warnings, _ := captureFromSources(t, sources, home, CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
	if !slices.Equal(values, flatpakValues) {
		t.Errorf("captured %v", values)
	}
	for module, name := range threeNames {
		said := warnings[module]
		if len(said) != 1 || said[0].Code != "settings_file_missing" || !strings.Contains(said[0].Message, "no settings file with the preferences of "+name) ||
			!strings.Contains(said[0].Message, keptFromEarlier) || !strings.Contains(said[0].Message, "capture without --update") {
			t.Errorf("%s: %+v", module, said)
		}
	}
	if values, warnings, _ := captureFromSources(t, sources, home, CaptureFlags{}); len(values) != 0 || len(warnings) != 0 {
		t.Errorf("a new capture holds %v, warnings %+v", values, warnings)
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

// Firefox can be there as a Flatpak, also when no Flatpak can be listed. The
// notice names that cause, not a missing app.
func TestUpdateNamesTheMissingFlatpakListForTheDefaultBrowser(t *testing.T) {
	earlier := writeTempManifest(t, `{"version":1,"name":"earlier","captureOs":"linux",
	"apps":[{"id":"firefox","driver":"flatpak","refs":{"linux":"org.mozilla.firefox"}}],
	"settings":[{"appId":"firefox","moduleId":"apps.firefox","sourceOs":"linux","id":"default.http","value":true}]}`)
	t.Setenv("XDG_CONFIG_HOME", "")
	values, warnings, _ := captureFromSources(t, linuxSources{queryFails: true, laneFails: true}, t.TempDir(), CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
	said := warnings["apps.firefox"]
	if !slices.Equal(values, []string{"apps.firefox/default.http=true"}) || len(said) != 1 ||
		!strings.Contains(said[0].Message, "Flatpak apps could not be listed, so the preferences of Mozilla Firefox were not read.") || !strings.Contains(said[0].Message, `Check that "flatpak list" works`) {
		t.Errorf("captured %v, warnings %+v", values, warnings)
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
				strings.Contains(w.Message, "Start OBS Studio 31 or later once, close it, then "+again+".") {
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
	said(t, warnings["apps.obs-studio"], "capture again")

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
		said(t, applied.Warnings, "apply again")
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
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return shippedModules() }
}

var shippedModules = sync.OnceValues(func() (map[string]*modules.Module, error) {
	return modules.GetCatalog(filepath.Join("..", "..", ".."))
})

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

// distributionNames are the packages that provide the six apps on each family.
// Zed has no apt package that the module can name.
var distributionNames = map[distro.Manager]map[string]string{
	distro.APT:    {"code": "code", "codium": "codium", "keepassxc": "keepassxc-full", "flameshot": "flameshot", "obs": "obs-studio"},
	distro.DNF:    {"code": "code", "codium": "codium", "zed": "zed", "keepassxc": "keepassxc", "flameshot": "flameshot", "obs": "obs-studio"},
	distro.Pacman: {"code": "visual-studio-code-bin", "codium": "vscodium-bin", "zed": "zed", "keepassxc": "keepassxc", "flameshot": "flameshot", "obs": "obs-studio"},
	distro.Zypper: {"code": "code", "codium": "codium", "zed": "zed", "keepassxc": "keepassxc", "flameshot": "flameshot", "obs": "obs-studio"},
}

// sixAppsFrom captures the six apps with one preference each on another desktop
// and gives the transfer and the apps in it.
func sixAppsFrom(t *testing.T, source string) (transfer string, apps []string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", "")
	home, from := t.TempDir(), linuxSources{}
	var packages map[string]string
	list := &from.flatpak
	switch source {
	case "Windows":
		return writeTempManifest(t, fromWindows), slices.Sorted(maps.Keys(sixFiles))
	case "Fedora, RPM":
		packages, list = distributionNames[distro.DNF], &from.rpm
	case "Ubuntu, apt":
		packages, list = distributionNames[distro.APT], &from.apt
	case "Arch":
		packages, list = distributionNames[distro.Pacman], &from.arch
	}
	for app, file := range sixFiles {
		switch name := packages[app]; {
		case packages == nil:
			*list = append(*list, file.ref)
			putHome(t, home, map[string]string{".var/app/" + file.ref + "/config/" + file.file: file.after})
		case name != "":
			*list = append(*list, name)
			putHome(t, home, map[string]string{".config/" + file.file: file.after})
		default:
			continue
		}
		apps = append(apps, app)
	}
	values, warnings, transfer := captureFromSources(t, from, home, CaptureFlags{})
	if len(values) != len(apps) || len(warnings) != 0 {
		t.Fatalf("%s captured %v, warnings %+v", source, values, warnings)
	}
	return transfer, apps
}

// sixValues is what each app's file holds after an apply that had to create it.
var sixValues = map[string]string{
	"code": `"editor.tabSize": 3`, "codium": `"editor.tabSize": 3`, "zed": `"tab_size": 3`,
	"keepassxc": "CompactMode=true", "flameshot": "showMagnifier=true", "obs": "SysTrayEnabled=true",
}

// The preferences arrive in the copy that is installed, whatever system they
// come from. Only an app that is not there yet is installed, plan and verify
// look at the same file, and undo gives the earlier state back.
func TestPreferencesReachTheInstalledCopy(t *testing.T) {
	for _, source := range []string{"Windows", "Fedora, RPM", "Fedora, Flatpak", "Ubuntu, apt", "Arch"} {
		transfer, apps := sixAppsFrom(t, source)
		withShippedCatalog(t)
		for manager, packages := range distributionNames {
			for _, copies := range []string{"own copy", "own copy in another directory", "Flatpak", "both", "none"} {
				t.Run(source+" to "+string(manager)+", "+copies, func(t *testing.T) {
					home, config := t.TempDir(), ""
					t.Setenv("HOME", home)
					t.Setenv("USERPROFILE", home)
					t.Setenv("ENDSTATE_ROOT", t.TempDir())
					personal := filepath.Join(home, ".config")
					if copies == "own copy in another directory" {
						config = t.TempDir()
						personal = config
					}
					t.Setenv("XDG_CONFIG_HOME", config)
					present, flatpaks := map[string]bool{}, map[string]bool{}
					read, unread := map[string]string{}, map[string]string{}
					var missing []string // Flatpaks that the run has to install
					for _, app := range apps {
						file := sixFiles[app]
						inFlatpak := filepath.Join(home, ".var/app", file.ref, "config", file.file)
						inPersonal := filepath.Join(personal, file.file)
						name := packages[app]
						if copies == "Flatpak" || copies == "none" {
							name = ""
						}
						present[name] = name != ""
						flatpaks[file.ref] = copies == "Flatpak" || copies == "both"
						read[app], unread[app] = inFlatpak, inPersonal
						if name != "" && !flatpaks[file.ref] {
							read[app], unread[app] = inPersonal, inFlatpak
						}
						if name == "" && !flatpaks[file.ref] {
							missing = append(missing, file.ref)
						}
						if copies != "none" {
							putFile(t, inFlatpak, file.before)
							putFile(t, inPersonal, file.before)
						}
					}
					holds := func(when string, after bool) {
						t.Helper()
						for _, app := range apps {
							file := sixFiles[app]
							for path, changed := range map[string]bool{read[app]: after, unread[app]: false} {
								want, values := file.before, sixValues[app]
								if copies == "none" {
									want = ""
								}
								if changed && copies != "none" {
									want = file.after
								}
								data, err := os.ReadFile(path)
								if changed && copies == "none" && strings.Contains(string(data), values) {
									continue
								}
								if string(data) != want || (err != nil) != (want == "") {
									t.Errorf("%s, %s: %s holds %q (%v), want %q", when, app, path, data, err, want)
								}
							}
						}
					}
					flatpak := &fakeBrewDriver{installed: flatpaks}
					withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: manager, installed: present})
					placeOnHostOS(t, "linux")
					withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
						raw, e := RunPlan(PlanFlags{Manifest: transfer})
						if e != nil {
							t.Fatal(e)
						}
						for _, s := range raw.(*PlanResult).Settings {
							if s.Status != "drift" {
								t.Errorf("plan: %+v", s)
							}
						}
						raw, e = RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
						if e != nil {
							t.Fatal(e)
						}
						applied := raw.(*ApplyResult)
						if slices.Sort(missing); !slices.Equal(slices.Sorted(slices.Values(flatpak.installCalls)), missing) {
							t.Errorf("installed %v, want %v", flatpak.installCalls, missing)
						}
						for _, s := range applied.Settings {
							if s.Status != "applied" {
								t.Errorf("apply: %+v", s)
							}
						}
						if said := slices.ContainsFunc(applied.Warnings, func(w CommandWarning) bool { return w.Code == "two_copies_installed" }); said != (copies == "both") {
							t.Errorf("warnings %+v", applied.Warnings)
						}
						holds("after apply", true)
						raw, e = RunVerify(VerifyFlags{Manifest: transfer})
						if e != nil {
							t.Fatal(e)
						}
						settings := 0
						for _, item := range raw.(*VerifyResult).Results {
							if item.Type == "setting" && item.Status == "pass" {
								settings++
							}
						}
						if settings != len(apps) {
							t.Errorf("verify passed %d preferences: %+v", settings, raw.(*VerifyResult).Results)
						}
						if _, e = RunRollback(RollbackFlags{RunID: applied.StateRunID, EnableRestore: true, Confirm: true}); e != nil {
							t.Fatal(e)
						}
						holds("after undo", false)
						if slices.Sort(flatpak.uninstallCalls); !slices.Equal(flatpak.uninstallCalls, missing) {
							t.Errorf("removed %v, want %v", flatpak.uninstallCalls, missing)
						}
					})
				})
			}
		}
	}
}

// Cursor has no Flatpak, and its Nix package needs a consent. A Cursor from the
// distribution gets the preferences. Nothing is installed, so nobody has to
// consent.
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
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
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

// A copy from a source whose settings files Endstate does not know, such as a
// snap, is there already. A run neither installs a second copy in silence nor
// writes to a file that this copy may not read: it names the copy and the choice
// that installs the Flatpak beside it.
func TestApplyInstallsNoSecondCopyInSilence(t *testing.T) {
	withShippedCatalog(t)
	const fromArch = `{"version":1,"name":"from-arch","captureOs":"linux",
		"apps":[{"id":"code","driver":"flatpak","refs":{"linux":"com.visualstudio.code"},"equivalents":{"pacman":["code"]}}],
		"settings":[{"appId":"code","moduleId":"apps.vscode","sourceOs":"linux","id":"editor.tabSize","value":3}]}`
	windows := func(id, ref, module, setting string) string {
		return fmt.Sprintf(`{"version":1,"name":"from-windows","captureOs":"windows","apps":[{"id":%q,"refs":{"windows":%q}}],
		"settings":[{"appId":%[1]q,"moduleId":%[3]q,"sourceOs":"windows","id":%[4]q,"value":3}]}`, id, ref, module, setting)
	}
	code := windows("code", "Microsoft.VisualStudioCode", "apps.vscode", "editor.tabSize")
	for label, state := range map[string]struct {
		root, home string // a path below the system's root or HOME
		packages   map[string]bool
		app        string
		transfer   string
		via, names string
	}{
		"snap":                       {root: "snap/code/current/meta/snap.yaml", app: "code", transfer: code, via: "snap", names: "the snap code"},
		"snap, Fedora's directory":   {root: "var/lib/snapd/snap/code/current/meta/snap.yaml", app: "code", transfer: code, via: "snap", names: "the snap code"},
		"Nix profile":                {home: ".nix-profile/bin/code", app: "code", transfer: code, via: "nix", names: "the Nix program code"},
		"Nix, whole system":          {root: "run/current-system/sw/bin/code", app: "code", transfer: code, via: "nix", names: "the Nix program code"},
		"the vendor's script":        {home: ".local/zed.app/bin/zed", app: "zed", transfer: windows("zed", "ZedIndustries.Zed", "apps.zed", "tab_size"), via: "vendor", names: "the vendor's own copy in ~/.local/zed.app"},
		"a package with other files": {packages: map[string]bool{"code": true}, app: "code", transfer: fromArch, via: "pacman", names: "the pacman package code"},
	} {
		t.Run(label, func(t *testing.T) {
			home, root := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			oldRoot := hostRoot
			defer func() { hostRoot = oldRoot }()
			hostRoot = root
			if state.root != "" {
				putFile(t, filepath.Join(root, state.root), "")
			}
			if state.home != "" {
				putFile(t, filepath.Join(home, state.home), "")
			}
			file := sixFiles[state.app]
			personal, inFlatpak := filepath.Join(home, ".config", file.file), filepath.Join(home, ".var/app", file.ref, "config", file.file)
			putFile(t, personal, file.before)
			flatpak := &fakeBrewDriver{installed: map[string]bool{}}
			withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.Pacman, installed: state.packages})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, state.transfer)
			key := ""
			said := func(step string, warnings []CommandWarning) {
				t.Helper()
				if len(warnings) != 1 || warnings[0].Code != "other_copy_installed" || !strings.Contains(warnings[0].Message, "installed as "+state.names+".") {
					t.Fatalf("%s: warnings %+v", step, warnings)
				}
				_, key, _ = strings.Cut(warnings[0].Message, `"allowSecondCopy": true for `)
			}
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunPlan(PlanFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				said("plan", raw.(*PlanResult).Warnings)
				raw, e = RunVerify(VerifyFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				said("verify", raw.(*VerifyResult).Warnings)
				raw, e = RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				said("apply", applied.Warnings)
				if len(flatpak.installCalls) != 0 || len(applied.Actions) != 1 || applied.Actions[0].Reason != ReasonHostProvided || applied.Actions[0].Driver != state.via {
					t.Errorf("installed %v, actions %+v", flatpak.installCalls, applied.Actions)
				}
				if s := applied.Settings; len(s) != 1 || s[0].Status != "skipped" || s[0].Reason != "setting_owner_unavailable" {
					t.Errorf("settings %+v", s)
				}

				// The choice that the warning prints installs the Flatpak and
				// gives it the preferences.
				choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{`+strings.TrimSuffix(key, ".")+`:{"allowSecondCopy":true}}}`)
				raw, e = RunApply(ApplyFlags{Manifest: mf, Choices: choices, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied = raw.(*ApplyResult)
				if !slices.Equal(flatpak.installCalls, []string{file.ref}) || len(applied.Warnings) != 0 || applied.Settings[0].Status != "applied" {
					t.Errorf("installed %v, warnings %+v, settings %+v", flatpak.installCalls, applied.Warnings, applied.Settings)
				}

				// The Flatpak is then the copy that gets values, also without the choice.
				putFile(t, inFlatpak, file.before)
				raw, e = RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				if w := raw.(*ApplyResult).Warnings; len(w) != 1 || w[0].Code != "two_copies_installed" || !strings.Contains(w[0].Message, "as a Flatpak and as "+state.names+".") {
					t.Errorf("beside the Flatpak: warnings %+v", w)
				}
			})
			if data, err := os.ReadFile(personal); err != nil || string(data) != file.before {
				t.Errorf("the other copy's file holds %q (%v)", data, err)
			}
			if data, err := os.ReadFile(inFlatpak); err != nil || !strings.Contains(string(data), sixValues[state.app]) {
				t.Errorf("the Flatpak's file holds %q (%v)", data, err)
			}
		})
	}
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

// OBS 31 moved its preferences into user.ini. An older OBS never reads that
// file, and a newer one that has yet to move its older file would leave the
// person's earlier preferences behind when it finds a user.ini.
func TestApplyAsksForTheInstalledVersionOfOBS(t *testing.T) {
	withShippedCatalog(t)
	const (
		global = ".config/obs-studio/global.ini"
		moved  = "[General]\nLastVersion=553648131\n"
		due    = "[General]\nLastVersion=503316480\n"
	)
	for label, state := range map[string]struct {
		version, global, reason string
		says                    []string
	}{
		"too old, never started":               {version: "1:30.2.3+dfsg-2", reason: "app_version_unsupported"},
		"too old, started":                     {version: "30.2.3", global: due, reason: "app_version_unsupported"},
		"too old again after a newer one ran":  {version: "30.2.3", global: moved, reason: "app_version_unsupported"},
		"new enough, never started":            {version: "31.0.0"},
		"new enough, still has the older file": {version: "33.0.3", global: due, reason: "app_migration_pending", says: []string{"Start OBS Studio 31 or later once"}},
		"new enough, has moved the older file": {version: "33.0.3", global: moved},
		"a version without a number":           {version: "unknown"},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			if state.global != "" {
				putHome(t, home, map[string]string{global: state.global})
			}
			says := state.says
			if state.reason == "app_version_unsupported" {
				says = []string{"OBS Studio 30.2.3 is installed", "need version 31 or later", "Update OBS Studio, or install its Flatpak, then apply"}
			}
			host := fakeHostPackages{manager: distro.APT, installed: map[string]bool{"obs-studio": true}, versions: map[string]string{"obs-studio": state.version}}
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, host)
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
			"apps":[{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}],
			"settings":[{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"tray.show","value":false}]}`)
			said := func(step string, warnings []CommandWarning) {
				t.Helper()
				warnings = slices.DeleteFunc(slices.Clone(warnings), func(w CommandWarning) bool { return w.ModuleID != "apps.obs-studio" })
				if state.reason == "" {
					if len(warnings) != 0 {
						t.Errorf("%s: warnings %+v", step, warnings)
					}
					return
				}
				if len(warnings) != 1 || warnings[0].Code != state.reason {
					t.Fatalf("%s: warnings %+v", step, warnings)
				}
				for _, part := range says {
					if !strings.Contains(warnings[0].Message, part) {
						t.Errorf("%s: %q does not say %q", step, warnings[0].Message, part)
					}
				}
			}
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunPlan(PlanFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				said("plan", raw.(*PlanResult).Warnings)
				raw, e = RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				said("apply", applied.Warnings)
				_, err := os.Lstat(filepath.Join(home, ".config/obs-studio/user.ini"))
				if (state.reason != "") != errors.Is(err, fs.ErrNotExist) || len(applied.Settings) != 1 || applied.Settings[0].Reason != state.reason {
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
