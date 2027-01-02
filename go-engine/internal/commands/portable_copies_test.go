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
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// linuxSources answers the package queries that discovery and the Flatpak lane
// make on a distribution with RPM or, when arch is set, pacman packages.
type linuxSources struct {
	rpm, apt, arch, flatpak []string
	noFlatpak               bool   // Flatpak is not installed
	queryFails              bool   // discovery cannot list Flatpaks
	laneFails               bool   // the Flatpak capture lane cannot list them
	hostFails               bool   // the query for the distribution's packages by name
	unsupported             bool   // Endstate does not know the distribution's package manager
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
// catalogue and modules. It returns the preferences as "module/id=value", the
// warnings about them by module, with an empty one for a failed package query,
// and the file that it wrote.
func captureFromSources(t *testing.T, sources linuxSources, home string, flags CaptureFlags) ([]string, map[string][]CommandWarning, string) {
	t.Helper()
	result := answerFromSources(t, sources, home, flags)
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
		if strings.HasPrefix(w.ModuleID, "apps.") || w.Code == WarningHostCheckUnavailable {
			warnings[w.ModuleID] = append(warnings[w.ModuleID], w)
		}
	}
	return values, warnings, result.OutputPath
}

// answerFromSources gives the whole answer of the same capture.
func answerFromSources(t *testing.T, sources linuxSources, home string, flags CaptureFlags) *CaptureResult {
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
		host.installed[name] = !sources.hostFails
		if sources.version != "" {
			host.versions = map[string]string{name: sources.version}
		}
	}
	if sources.unsupported {
		host.managerErr = distro.ErrUnavailable
	}
	if sources.hostFails {
		host.installedErr = errors.New("rpm: error: cannot open Packages database")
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
	return result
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
	sameAge(t, home)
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
	const notNamed, notListed, noAnswer = "from a source that Endstate does not know", "Flatpak apps could not be listed", "which packages are installed: rpm: error: cannot open Packages database."
	const both = "The save has the settings of the Flatpak. Those of the dnf package "
	for label, state := range map[string]struct {
		sources linuxSources
		values  []string
		says    string // empty: no warning
		warned  []string
	}{
		"Flatpaks only":        {sources: linuxSources{flatpak: threeFlatpaks}, values: flatpakValues},
		"both copies":          {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks}, values: flatpakValues, says: both, warned: every},
		"RPM only":             {sources: linuxSources{rpm: threeRPMs}, values: personalValues},
		"RPM only, no Flatpak": {sources: linuxSources{rpm: threeRPMs, noFlatpak: true}, values: personalValues},
		// Arch names its build of Code - OSS "code". That program has its own
		// settings directory.
		"another program under the same name":             {sources: linuxSources{arch: []string{"code"}}, says: notNamed, warned: []string{"apps.vscode"}},
		"neither":                                         {sources: linuxSources{rpm: []string{"ripgrep"}}},
		"the lane cannot list":                            {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks, laneFails: true}, says: notListed, warned: every},
		"discovery cannot list":                           {sources: linuxSources{rpm: threeRPMs, queryFails: true}, says: notListed, warned: every},
		"lane fails, Flatpak copy only":                   {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, laneFails: true}, says: notListed, warned: []string{"apps.vscode"}},
		"the package query fails":                         {sources: linuxSources{rpm: append([]string{"codium"}, threeRPMs...), hostFails: true}, says: noAnswer, warned: append(slices.Clone(every), "apps.vscodium")},
		"the package query fails, Flatpaks":               {sources: linuxSources{rpm: threeRPMs, flatpak: threeFlatpaks, hostFails: true}, values: flatpakValues, says: noAnswer, warned: []string{""}},
		"no supported package manager, Flatpaks":          {sources: linuxSources{flatpak: threeFlatpaks, unsupported: true}, values: flatpakValues},
		"the package query fails, no second copy to know": {sources: linuxSources{flatpak: []string{"org.example.Tool"}, hostFails: true}},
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
				code := "setting_owner_unavailable"
				if state.says == both {
					code = "two_copies_installed"
				}
				if module == "" {
					code = "host_check_unavailable"
				}
				if len(said) != 1 || said[0].Code != code || !strings.Contains(said[0].Message, state.says) ||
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
		if !slices.Equal(values, personalValues) || len(warnings) != len(every) {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
		for _, said := range warnings {
			if len(said) != 1 || said[0].Code != WarningTwoCopiesInstalled || !strings.Contains(said[0].Message, "found settings only in the dnf package ") {
				t.Errorf("warnings %+v", said)
			}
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
	values, warnings, _ := captureFromSources(t, linuxSources{rpm: []string{"bash"}, queryFails: true, laneFails: true}, t.TempDir(), CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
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
		save, err := manifest.LoadManifestOrBundle(written)
		if err != nil || slices.Contains(save.UnreadSettings, "apps.vscode") != (index > 0) {
			t.Errorf("capture %d: unreadSettings = %q, %v", index+1, save.UnreadSettings, err)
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
						if runtime.GOOS == "windows" {
							t.Skip("a Windows path is not a Linux configuration directory")
						}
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

// Endstate can refuse one preference of an app and write the others. What it says of the
// app's two copies is a rule, so it holds then too, and it is the same before and after
// the run.
func TestTwoCopiesWarningHoldsWhenOnePreferenceIsRefused(t *testing.T) {
	withShippedCatalog(t)
	const vendor, asObject = "the vendor's own copy in ~/.local/zed.app/bin", "{\n  \"format_on_save\": {\"mode\": \"on\"},\n  \"tab_size\": 8\n}\n"
	for label, state := range map[string]struct {
		flatpak      bool
		ahead, after string // the start of the warning
	}{
		"both are installed": {flatpak: true,
			ahead: "Zed is installed as a Flatpak and as " + vendor + ". Endstate writes settings only to the Flatpak.",
			after: "Zed is installed as a Flatpak and as " + vendor + ". Endstate writes settings only to the Flatpak."},
		"the run installs the Flatpak": {
			ahead: "Zed is already installed as " + vendor + ". Endstate will install its Flatpak beside it and writes preferences only there. ",
			after: "Zed was already installed as " + vendor + ". Endstate installed its Flatpak beside it and writes preferences only there."},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			zed := sixFiles["zed"]
			settings := filepath.Join(home, ".var/app", zed.ref, "config", zed.file)
			putFile(t, filepath.Join(home, ".local/zed.app/bin/zed"), "")
			putFile(t, settings, asObject)
			withLinuxLanes(t, func() (driver.Driver, error) {
				return &fakeBrewDriver{installed: map[string]bool{zed.ref: state.flatpak}}, nil
			}, fakeHostPackages{manager: distro.Pacman})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows","apps":[{"id":"zed","refs":{"windows":"ZedIndustries.Zed"}}],
			"settings":[{"appId":"zed","moduleId":"apps.zed","sourceOs":"windows","id":"format_on_save","value":"off"},
			{"appId":"zed","moduleId":"apps.zed","sourceOs":"windows","id":"tab_size","value":3}]}`)
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				for _, step := range []struct {
					dryRun bool
					want   string
				}{{true, state.ahead}, {false, state.after}} {
					raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true, DryRun: step.dryRun})
					if e != nil {
						t.Fatal(e)
					}
					var said []string
					for _, w := range raw.(*ApplyResult).Warnings {
						if w.Code == "two_copies_installed" {
							said = append(said, w.Message)
						}
					}
					if len(said) != 1 || !strings.HasPrefix(said[0], step.want) || !step.dryRun && said[0] != step.want {
						t.Errorf("dry run %t: %q, want %q", step.dryRun, said, step.want)
					}
				}
			})
			data, err := os.ReadFile(settings)
			if err != nil || !strings.Contains(string(data), `"format_on_save": {"mode": "on"}`) || !strings.Contains(string(data), `"tab_size": 3`) {
				t.Errorf("the Flatpak's file holds %q (%v), want one preference refused and one written", data, err)
			}
		})
	}
}

// A copy from a source that Endstate does not manage, such as a snap, holds
// nothing back: the Flatpak is installed and gets the preferences. Plan and
// apply name the other copy, and what they say of the preferences is what the
// run does.
func TestAppIsInstalledBesideAnUnmanagedCopy(t *testing.T) {
	withShippedCatalog(t)
	windows := func(id, ref, module, setting string) string {
		return fmt.Sprintf(`{"version":1,"name":"from-windows","captureOs":"windows","apps":[{"id":%q,"refs":{"windows":%q}}],
		"settings":[{"appId":%[1]q,"moduleId":%[3]q,"sourceOs":"windows","id":%[4]q,"value":3}]}`, id, ref, module, setting)
	}
	code := windows("code", "Microsoft.VisualStudioCode", "apps.vscode", "editor.tabSize")
	for label, state := range map[string]struct {
		root, home           string // a path below the system's root or HOME
		app, transfer, names string
	}{
		"snap":                     {root: "snap/code/current/meta/snap.yaml", app: "code", transfer: code, names: "the snap code"},
		"snap, Fedora's directory": {root: "var/lib/snapd/snap/code/current/meta/snap.yaml", app: "code", transfer: code, names: "the snap code"},
		"Nix profile":              {home: ".nix-profile/bin/code", app: "code", transfer: code, names: "the Nix program code"},
		"Nix, whole system":        {root: "run/current-system/sw/bin/code", app: "code", transfer: code, names: "the Nix program code"},
		"the vendor's script":      {home: ".local/zed.app/bin/zed", app: "zed", transfer: windows("zed", "ZedIndustries.Zed", "apps.zed", "tab_size"), names: "the vendor's own copy in ~/.local/zed.app/bin"},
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
			withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.Pacman})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, state.transfer)
			said := func(step string, warnings []CommandWarning, want ...string) string {
				t.Helper()
				if len(warnings) != 1 || warnings[0].Code != "two_copies_installed" {
					t.Fatalf("%s: warnings %+v", step, warnings)
				}
				for _, part := range append(want, state.names+".") {
					if !strings.Contains(warnings[0].Message, part) {
						t.Errorf("%s: %q does not say %q", step, warnings[0].Message, part)
					}
				}
				return warnings[0].Message
			}
			apply := func(flags ApplyFlags) *ApplyResult {
				t.Helper()
				flags.Manifest, flags.EnableRestore = mf, true
				raw, e := RunApply(flags)
				if e != nil {
					t.Fatal(e)
				}
				return raw.(*ApplyResult)
			}
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunPlan(PlanFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				ahead := []string{"is already installed as ", "Endstate will install its Flatpak beside it and writes preferences only there"}
				said("plan", raw.(*PlanResult).Warnings, ahead...)
				_, key, _ := strings.Cut(said("dry run", apply(ApplyFlags{DryRun: true}).Warnings, ahead...), `"skip": true for `)

				// Without restore no preference goes anywhere, so none is promised.
				raw, e = RunApply(ApplyFlags{Manifest: mf, DryRun: true})
				if e != nil {
					t.Fatal(e)
				}
				if message := said("dry run without restore", raw.(*ApplyResult).Warnings, "Endstate will install its Flatpak beside it. "); strings.Contains(message, "writes preferences") {
					t.Errorf("without restore: %q", message)
				}

				// The choice that the warning prints keeps the person to the one app.
				choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{`+strings.TrimSuffix(key, ".")+`:{"skip":true}}}`)
				left := apply(ApplyFlags{Choices: choices})
				if len(flatpak.installCalls)+len(left.Settings) != 0 || slices.ContainsFunc(left.Warnings, func(w CommandWarning) bool { return w.Code == "two_copies_installed" }) {
					t.Errorf("with the choice: installed %v, warnings %+v, settings %+v", flatpak.installCalls, left.Warnings, left.Settings)
				}

				applied := apply(ApplyFlags{})
				said("apply", applied.Warnings, "was already installed as ", "Endstate installed its Flatpak beside it and writes preferences only there.")
				if !slices.Equal(flatpak.installCalls, []string{file.ref}) || applied.Settings[0].Status != "applied" {
					t.Errorf("installed %v, settings %+v", flatpak.installCalls, applied.Settings)
				}
				if again := apply(ApplyFlags{}); len(again.Warnings) != 0 {
					t.Errorf("a run that writes nothing: warnings %+v", again.Warnings)
				}
				putFile(t, inFlatpak, file.before)
				said("apply to both", apply(ApplyFlags{}).Warnings, "is installed as a Flatpak and as ", "Endstate writes settings only to the Flatpak.")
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

// Another program can have a package name that a transfer carries. Such a
// package counts as the app, as it did in every release, so nothing is
// installed. Its files are not known to be the app's, so nothing is written.
func TestAPackageThatTheModuleDoesNotNameGetsNoPreferences(t *testing.T) {
	const file = "Code/User/settings.json"
	transfers := map[string]string{"whole files": writeTempManifest(t, `{"version":1,"name":"bundle",
	"apps":[{"id":"vscode","driver":"flatpak","refs":{"linux":"com.visualstudio.code"},"equivalents":{"pacman":["code"]}}],
	"restore":[{"type":"copy","source":"./configs/vscode/settings.json","target":"~/.var/app/com.visualstudio.code/config/Code/User/settings.json","optional":true,"fromModule":"apps.vscode"}]}`)}
	putHome(t, filepath.Dir(transfers["whole files"]), map[string]string{"configs/vscode/settings.json": `{"editor.tabSize":3}`})
	t.Setenv("XDG_CONFIG_HOME", "")
	for label, from := range map[string]linuxSources{
		"captured from RPM": {rpm: []string{"code"}}, "captured from apt": {apt: []string{"code"}},
		"captured from Arch": {arch: []string{"code"}}, "captured from Flatpak": {flatpak: []string{"com.visualstudio.code"}},
	} {
		home := t.TempDir()
		putHome(t, home, map[string]string{".config/" + file: `{"editor.tabSize": 3}`, ".var/app/com.visualstudio.code/config/" + file: `{"editor.tabSize": 3}`})
		_, _, transfers[label] = captureFromSources(t, from, home, CaptureFlags{})
	}
	withShippedCatalog(t)
	for label, transfer := range transfers {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			flatpak := &fakeBrewDriver{installed: map[string]bool{}}
			withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.Pacman, installed: map[string]bool{"code": true}})
			placeOnHostOS(t, "linux")
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunPlan(PlanFlags{Manifest: transfer})
				if e != nil {
					t.Fatal(e)
				}
				said := func(step string, warnings []CommandWarning) {
					t.Helper()
					warnings = slices.DeleteFunc(slices.Clone(warnings), func(w CommandWarning) bool { return w.ModuleID != "apps.vscode" })
					if step == "plan" && label == "whole files" {
						// An across entry names the place, so the files wait for a copy that the module names.
						if len(warnings) != 2 || warnings[1].Code != "target_not_detected" {
							t.Fatalf("%s: warnings %+v", step, warnings)
						}
						warnings = warnings[:1]
					}
					if len(warnings) != 1 || warnings[0].Code != "other_copy_installed" || !strings.Contains(warnings[0].Message, "the pacman package code") ||
						!strings.Contains(warnings[0].Message, "flatpak install flathub com.visualstudio.code") {
						t.Errorf("%s: warnings %+v", step, warnings)
					}
				}
				said("plan", raw.(*PlanResult).Warnings)
				raw, e = RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				said("apply", applied.Warnings)
				if len(flatpak.installCalls) != 0 || len(applied.Actions) != 1 || applied.Actions[0].Driver != "pacman" || applied.Actions[0].Status != "present" {
					t.Errorf("installed %v, actions %+v", flatpak.installCalls, applied.Actions)
				}
				for _, s := range applied.Settings {
					if s.Status != "skipped" {
						t.Errorf("setting %+v", s)
					}
				}
			})
			for _, path := range []string{".config/" + file, ".var/app/com.visualstudio.code/config/" + file} {
				if data, err := os.ReadFile(filepath.Join(home, path)); !os.IsNotExist(err) {
					t.Errorf("%s was written: %q (%v)", path, data, err)
				}
			}
		})
	}
}

// Preferences and whole files follow the outcome of the install step. An app
// that is still missing gets nothing, and no message says that it did. A failed
// question about the installed packages does not hold the install back.
func TestPreferencesFollowTheOutcomeOfTheInstall(t *testing.T) {
	withShippedCatalog(t)
	const ref, file = "com.visualstudio.code", ".var/app/com.visualstudio.code/config/Code/User/settings.json"
	apps := `"apps":[{"id":"vscode","refs":{"windows":"Microsoft.VisualStudioCode"}}],`
	transfers := map[string]string{
		"values": writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",`+apps+`
		"settings":[{"appId":"vscode","moduleId":"apps.vscode","sourceOs":"windows","id":"editor.tabSize","value":3}]}`),
		"whole files": writeTempManifest(t, `{"version":1,"name":"older-bundle",`+apps+`
		"restore":[{"type":"copy","source":"./configs/vscode/settings.json","target":"%APPDATA%\\Code\\User\\settings.json","optional":true,"fromModule":"apps.vscode"}]}`),
	}
	putHome(t, filepath.Dir(transfers["whole files"]), map[string]string{"configs/vscode/settings.json": `{"editor.tabSize":3}`})
	for label, state := range map[string]struct {
		flatpak func(*fakeBrewDriver) (driver.Driver, error)
		host    fakeHostPackages
		written bool
		says    map[string][]string // by the code of each warning
	}{
		"Flatpak is missing": {
			flatpak: func(*fakeBrewDriver) (driver.Driver, error) { return nil, errors.New("flatpak is not on PATH") }},
		"the install fails": {
			flatpak: func(f *fakeBrewDriver) (driver.Driver, error) {
				f.installFails = map[string]bool{ref: true}
				return f, nil
			}},
		"the install fails after it added the app": {written: true,
			flatpak: func(f *fakeBrewDriver) (driver.Driver, error) { return addedDespiteFailure{f}, nil },
			says:    map[string][]string{"two_copies_installed": {"Endstate installed its Flatpak beside it and writes preferences only there."}}},
		"the package query fails": {written: true,
			host: fakeHostPackages{installedErr: errors.New("rpm: error: cannot open Packages database")},
			says: map[string][]string{
				"host_check_unavailable": {"rpm: error: cannot open Packages database", "A copy from the distribution could not be ruled out"},
				"two_copies_installed":   {"Endstate installed its Flatpak beside it and writes preferences only there."}}},
		"the Flatpak query fails": {written: true,
			flatpak: func(f *fakeBrewDriver) (driver.Driver, error) { return silentFlatpak{f}, nil },
			says: map[string][]string{
				"host_check_unavailable": {"could not ask Flatpak", "flatpak list: exit status 1", "A Flatpak could not be ruled out"},
				"two_copies_installed":   {"Endstate installed its Flatpak beside it and writes preferences only there."}}},
	} {
		for kind, transfer := range transfers {
			t.Run(label+", "+kind, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("USERPROFILE", home)
				t.Setenv("XDG_CONFIG_HOME", "")
				t.Setenv("ENDSTATE_ROOT", t.TempDir())
				oldRoot := hostRoot
				defer func() { hostRoot = oldRoot }()
				hostRoot = t.TempDir()
				putFile(t, filepath.Join(hostRoot, "snap/code/current/meta/snap.yaml"), "")
				flatpak := &fakeBrewDriver{installed: map[string]bool{}}
				state.host.manager = distro.DNF
				withLinuxLanes(t, func() (driver.Driver, error) {
					if state.flatpak == nil {
						return flatpak, nil
					}
					return state.flatpak(flatpak)
				}, state.host)
				placeOnHostOS(t, "linux")
				withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
					raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true, DryRun: true})
					if e != nil {
						t.Fatal(e)
					}
					promises := slices.ContainsFunc(raw.(*ApplyResult).Warnings, func(w CommandWarning) bool {
						return strings.Contains(w.Message, "Endstate will install its Flatpak beside it and writes preferences only there.")
					})
					if promises != (label != "Flatpak is missing") {
						t.Errorf("dry run: warnings %+v", raw.(*ApplyResult).Warnings)
					}
					raw, e = RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					applied, codes := raw.(*ApplyResult), map[string]string{}
					for _, w := range applied.Warnings {
						codes[w.Code] += w.Message
					}
					if len(applied.Warnings) != len(state.says) {
						t.Errorf("warnings %+v", applied.Warnings)
					}
					for code, parts := range state.says {
						for _, part := range parts {
							if !strings.Contains(codes[code], part) {
								t.Errorf("%s: %q does not say %q", code, codes[code], part)
							}
						}
					}
					if data, err := os.ReadFile(filepath.Join(home, file)); (err == nil) != state.written {
						t.Errorf("the Flatpak's file holds %q (%v)", data, err)
					}
					if kind == "whole files" && !state.written {
						if set := applied.ConfigResolutions; len(set) != 1 || set[0].Status != "skipped" || set[0].Reason == nil || *set[0].Reason != "target_not_detected" {
							t.Errorf("whole files: %+v", set)
						}
					}
					if entries, _ := os.ReadDir(filepath.Join(home, ".config")); len(entries) != 0 {
						t.Errorf("written for the other copy: %v", entries)
					}
				})
			})
		}
	}
}

// addedDespiteFailure plays an install that fails after the app is there.
type addedDespiteFailure struct{ *fakeBrewDriver }

func (d addedDespiteFailure) Install(ref string) (*driver.InstallResult, error) {
	d.installed[ref] = true
	return &driver.InstallResult{Status: driver.StatusFailed, Reason: driver.ReasonInstallFailed, AddedOnFailure: true}, nil
}

// silentFlatpak plays a flatpak that answers no question about what is there.
type silentFlatpak struct{ *fakeBrewDriver }

func (silentFlatpak) DetectBatch([]string) (map[string]driver.DetectResult, error) {
	return nil, errors.New("flatpak list: exit status 1")
}

func (silentFlatpak) Detect(string) (bool, string, error) { return false, "", nil }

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
				for _, dryRun := range []bool{true, false} {
					raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true, DryRun: dryRun})
					if e != nil {
						t.Fatal(e)
					}
					warnings := raw.(*ApplyResult).Warnings
					if told := slices.ContainsFunc(warnings, func(w CommandWarning) bool {
						return w.Code == "two_copies_installed" && strings.Contains(w.Message, "Endstate writes settings only to the Flatpak.")
					}); told != (state.rpm && state.flatpak) || !told && len(warnings) != 0 {
						t.Errorf("dry run %t: warnings %+v", dryRun, warnings)
					}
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

// The whole files of a bundle can belong to an app that is not in the run: the
// choices skip it, the bundle does not list it, or --only leaves it out. They
// follow the same rule as those of an app in the run, and the files of a copy
// that the person keeps from another source stay as they are.
func TestWholeFilesOfAnAppOutsideTheRunNeedItsCopy(t *testing.T) {
	withShippedCatalog(t)
	const (
		inFlatpak = ".var/app/com.visualstudio.code/config/Code/User/settings.json"
		personal  = ".config/Code/User/settings.json"
		listed    = `{"id":"vscode","refs":{"windows":"Microsoft.VisualStudioCode"}}`
		other     = `{"id":"tool","driver":"flatpak","refs":{"linux":"org.example.Tool"}}`
		skip      = `{"version":1,"target":"linux","apps":{"winget:Microsoft.VisualStudioCode":{"skip":true}}}`
	)
	code := map[string]bool{"code": true}
	for label, state := range map[string]struct {
		apps, choices, only string
		host                fakeHostPackages
		flatpak, snap       bool
		fails, silent       bool
		want                string // the file that gets the bundle's bytes
		reason              string // of its configuration resolution
		says                string // the code of the only warning
	}{
		"skipped beside a snap":                  {apps: listed, choices: skip, snap: true, reason: "restore_filtered"},
		"skipped with a distribution package":    {apps: listed, choices: skip, host: fakeHostPackages{installed: code}, reason: "restore_filtered"},
		"skipped with the Flatpak":               {apps: listed, choices: skip, flatpak: true, reason: "restore_filtered"},
		"not listed, no copy":                    {apps: other, reason: "target_not_detected"},
		"not listed, a snap":                     {apps: other, snap: true, reason: "target_not_detected"},
		"not listed, a distribution package":     {apps: other, host: fakeHostPackages{installed: code}, want: personal},
		"not listed, the Flatpak":                {apps: other, flatpak: true, want: inFlatpak},
		"not listed, both":                       {apps: other, host: fakeHostPackages{installed: code}, flatpak: true, want: inFlatpak, says: "two_copies_installed"},
		"not listed, the package query fails":    {apps: other, host: fakeHostPackages{installedErr: errors.New("rpm: error")}, reason: "target_not_detected", says: "host_check_unavailable"},
		"not listed, the Flatpak query fails":    {apps: other, silent: true, reason: "target_not_detected", says: "host_check_unavailable"},
		"no apps at all, a distribution package": {host: fakeHostPackages{installed: code}, want: personal},
		"outside of --only":                      {apps: listed + "," + other, only: "tool", flatpak: true, reason: "restore_filtered"},
		"the install fails":                      {apps: listed, fails: true, reason: "target_not_detected"},
		"listed twice, both copies":              {apps: `{"id":"code","driver":"flatpak","refs":{"linux":"com.visualstudio.code"}},{"id":"vscode","refs":{"linux":"vscode"},"equivalents":{"dnf":["code"]}}`, host: fakeHostPackages{installed: code}, flatpak: true, want: inFlatpak, says: "two_copies_installed"},
		"listed as its Nix package, the Flatpak": {apps: `{"id":"vscode","refs":{"linux":"vscode"}}`, flatpak: true, want: inFlatpak},
		"listed as its Nix package":              {apps: `{"id":"vscode","refs":{"linux":"vscode"}}`, want: personal},
	} {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			oldRoot := hostRoot
			defer func() { hostRoot = oldRoot }()
			hostRoot = t.TempDir()
			if state.snap {
				putFile(t, filepath.Join(hostRoot, "snap/code/current/meta/snap.yaml"), "")
			}
			flatpak := &fakeBrewDriver{installed: map[string]bool{"org.example.Tool": true, "com.visualstudio.code": state.flatpak}, installFails: map[string]bool{"com.visualstudio.code": state.fails}}
			state.host.manager = distro.DNF
			withLinuxLanes(t, func() (driver.Driver, error) {
				if state.silent {
					return silentFlatpak{flatpak}, nil
				}
				return flatpak, nil
			}, state.host)
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"older-bundle","apps":[`+state.apps+`],
			"restore":[{"type":"copy","source":"./configs/vscode/settings.json","target":"%APPDATA%\\Code\\User\\settings.json","optional":true,"fromModule":"apps.vscode"}]}`)
			const earlier, carried = `{"editor.tabSize":8}`, `{"editor.tabSize":3}`
			putHome(t, filepath.Dir(mf), map[string]string{"configs/vscode/settings.json": carried})
			putHome(t, home, map[string]string{inFlatpak: earlier, personal: earlier})
			choices := ""
			if state.choices != "" {
				choices = writeTempManifest(t, state.choices)
			}
			nix := &fakeRealizer{currentSet: setOf(1), planDiff: realizer.Diff{Present: []realizer.Installable{{ID: "vscode", Ref: "vscode"}}}}
			withRealizerOnly(nix, func() {
				for _, dryRun := range []bool{true, false} {
					raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true, DryRun: dryRun, Choices: choices, Only: state.only})
					if e != nil {
						t.Fatal(e)
					}
					applied, reason := raw.(*ApplyResult), ""
					if len(applied.ConfigResolutions) != 1 {
						t.Fatalf("dry run %t: configuration %+v", dryRun, applied.ConfigResultFields)
					}
					if r := applied.ConfigResolutions[0].Reason; r != nil {
						reason = string(*r)
					}
					// Only the install itself shows that it fails.
					if want := state.reason; reason != want && !(dryRun && state.fails) {
						t.Errorf("dry run %t: reason %q, want %q", dryRun, reason, want)
					}
					// Files that the person wanted and that did not arrive count. Those of an
					// app that the choices or --only leave out do not.
					outcome := "complete"
					if dryRun {
						outcome = "preview"
					}
					if reason == "target_not_detected" {
						outcome = "partial"
					}
					if applied.Outcome != outcome {
						t.Errorf("dry run %t: outcome %s, want %s", dryRun, applied.Outcome, outcome)
					}
					var codes []string
					for _, w := range applied.Warnings {
						codes = append(codes, w.Code)
					}
					if strings.Join(codes, " ") != state.says {
						t.Errorf("dry run %t: warnings %+v, want %q", dryRun, applied.Warnings, state.says)
					}
				}
			})
			for _, file := range []string{inFlatpak, personal} {
				want := earlier
				if file == state.want {
					want = carried
				}
				if data, _ := os.ReadFile(filepath.Join(home, file)); string(data) != want {
					t.Errorf("%s has %s, want %s", file, data, want)
				}
			}
		})
	}
}

// Alacritty's module installs the distribution's package, and each copy of
// Alacritty reads one file. When the list of the module for Linux has that file, a
// bundle that does not list the app still brings it.
func TestWholeFilesWithOnePlaceDoNotNeedACopy(t *testing.T) {
	shipped, err := shippedModules()
	if err != nil {
		t.Fatal(err)
	}
	alacritty := *shipped["apps.alacritty"]
	linux := alacritty.Platforms[modules.PlatformLinux]
	linux.Restore = []modules.RestoreDef{{Type: "copy", Source: "./payload/apps/alacritty/alacritty.toml", Target: "~/.config/alacritty/alacritty.toml", Optional: true}}
	alacritty.Platforms = map[string]modules.PlatformVariant{modules.PlatformLinux: linux}
	capture := *alacritty.Capture // a file with a place here from its capture entry needs the app
	capture.Files = slices.Clone(capture.Files)
	for i := range capture.Files {
		capture.Files[i].Across = nil
	}
	alacritty.Capture = &capture
	catalog := maps.Clone(shipped)
	catalog[alacritty.ID] = &alacritty
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	flatpak := &fakeBrewDriver{installed: map[string]bool{"org.example.Tool": true}}
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.DNF})
	placeOnHostOS(t, "linux")
	mf := writeTempManifest(t, `{"version":1,"name":"older-bundle","apps":[{"id":"tool","driver":"flatpak","refs":{"linux":"org.example.Tool"}}],
	"restore":[{"type":"copy","source":"./configs/alacritty/alacritty.toml","target":"%APPDATA%\\alacritty\\alacritty.toml","optional":true,"fromModule":"apps.alacritty"}]}`)
	const carried = "[font]\nsize = 14\n"
	putHome(t, filepath.Dir(mf), map[string]string{"configs/alacritty/alacritty.toml": carried})
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		if data, _ := os.ReadFile(filepath.Join(home, ".config/alacritty/alacritty.toml")); string(data) != carried {
			t.Errorf("the file has %q, want %q: %+v", data, carried, raw.(*ApplyResult).Warnings)
		}
	})
}

// Cursor is unfree, so its installation needs consent, and an installed package
// does not. When the distribution gives no answer, the person can have Cursor
// already, and each command says why it still asks.
func TestConsentQuestionNamesAFailedPackageQuery(t *testing.T) {
	withShippedCatalog(t)
	for label, state := range map[string]struct {
		apps string
		err  error
		says string // empty: no warning
	}{
		"only Cursor": {apps: `{"id":"cursor","refs":{"windows":"Anysphere.Cursor"}}`, err: errors.New("rpm: error: cannot open Packages database"),
			says: "Endstate could not ask the distribution which packages are installed: rpm: error: cannot open Packages database."},
		"Cursor beside an app with the same question": {apps: `{"id":"cursor","refs":{"windows":"Anysphere.Cursor"}},{"id":"code","refs":{"windows":"Microsoft.VisualStudioCode"}}`,
			err: errors.New("rpm: error: cannot open Packages database"), says: "rpm: error: cannot open Packages database"},
		"no supported package manager": {apps: `{"id":"cursor","refs":{"windows":"Anysphere.Cursor"}}`, err: distro.ErrUnavailable,
			says: "The host package check is unavailable on this distribution"},
		"the distribution answers": {apps: `{"id":"cursor","refs":{"windows":"Anysphere.Cursor"}}`},
	} {
		t.Run(label, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, fakeHostPackages{manager: distro.DNF, installedErr: state.err})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows","apps":[`+state.apps+`]}`)
			check := func(command string, asked bool, warnings []CommandWarning) {
				t.Helper()
				var said []string
				for _, w := range warnings {
					if w.Code == "host_check_unavailable" {
						said = append(said, w.Message)
					}
				}
				if !asked || (state.says == "") != (len(said) == 0) || len(said) > 1 || len(said) == 1 && !strings.Contains(said[0], state.says) {
					t.Errorf("%s: asks for consent %t, says %q", command, asked, said)
				}
			}
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunPlan(PlanFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				planned := raw.(*PlanResult)
				check("plan", slices.ContainsFunc(planned.Actions, func(a planner.PlanAction) bool {
					return a.ID == "cursor" && a.PlannedAction == "skip" && strings.Contains(a.Message, "consent")
				}), planned.Warnings)
				for _, dryRun := range []bool{true, false} {
					raw, e = RunApply(ApplyFlags{Manifest: mf, DryRun: dryRun})
					if e != nil {
						t.Fatal(e)
					}
					applied := raw.(*ApplyResult)
					check("apply", slices.ContainsFunc(applied.Actions, func(a ApplyAction) bool { return a.ID == "cursor" && a.Reason == "unfree_consent_required" }), applied.Warnings)
				}
				raw, e = RunVerify(VerifyFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				verified := raw.(*VerifyResult)
				check("verify", slices.ContainsFunc(verified.Results, func(v VerifyItem) bool { return v.ID == "cursor" && v.Reason == "unfree_consent_required" }), verified.Warnings)
			})
		})
	}
}
