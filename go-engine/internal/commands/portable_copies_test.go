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
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/packagecatalog"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// linuxSources answers the two package queries that discovery and the Flatpak
// lane make on a distribution with RPM packages.
type linuxSources struct {
	rpm, flatpak []string
	noFlatpak    bool // Flatpak is not installed
	queryFails   bool // discovery cannot list Flatpaks
	laneFails    bool // the Flatpak capture lane cannot list them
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
	} else {
		for _, name := range s.rpm {
			lines = append(lines, name+"\t1.0\tx86_64")
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// captureFromSources runs a whole Linux capture with the shipped package
// catalogue and modules. It returns the preferences as "module/id" and the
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
	oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldFlatpak := resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn
	defer func() {
		resolveRepoRootFn, captureGOOSFn, newRealizerFn, discoverLinuxFn, newFlatpakDriverFn = oldRoot, oldGOOS, oldRealizer, oldDiscovery, oldFlatpak
	}()
	resolveRepoRootFn = func() string { return repo }
	captureGOOSFn = func() string { return "linux" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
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
	discoverLinuxFn = func(ctx context.Context, request discovery.Request, _ realizer.Realizer) (discovery.Result, error) {
		return discovery.Orchestrator{
			Catalog:      packages,
			NixpkgsInput: "github:NixOS/nixpkgs/1111111111111111111111111111111111111111",
			Adapters:     []discovery.Adapter{discovery.RPMAdapter{Runner: sources}, discovery.FlatpakAdapter{Runner: sources}},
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
		Settings []struct{ ModuleID, ID string }
	}
	if err := json.Unmarshal(readCaptureManifestBytes(t, result.OutputPath), &written); err != nil {
		t.Fatal(err)
	}
	var values []string
	for _, s := range written.Settings {
		values = append(values, s.ModuleID+"/"+s.ID)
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

// A preference is captured only from the copy that is installed, and the warning
// comes only for an app whose installed copy is not read. Flatpak settings files
// that a removed copy left behind are not that copy's.
func TestCaptureReadsPreferencesOnlyFromTheInstalledCopy(t *testing.T) {
	leftovers := func(t *testing.T) string {
		home := t.TempDir()
		for name, content := range map[string]string{
			".var/app/com.visualstudio.code/config/Code/User/settings.json":   `{"editor.tabSize": 2}`,
			".var/app/org.keepassxc.KeePassXC/config/keepassxc/keepassxc.ini": "[GUI]\nCompactMode=true\n",
			".var/app/com.obsproject.Studio/config/obs-studio/user.ini":       "[BasicWindow]\nSysTrayEnabled=true\n",
		} {
			path := filepath.Join(home, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return home
	}
	rpm := []string{"code", "keepassxc", "obs-studio"}
	flatpaks := []string{"com.obsproject.Studio", "com.visualstudio.code", "org.keepassxc.KeePassXC"}
	all := []string{"apps.keepassxc/appearance.compact", "apps.obs-studio/tray.show", "apps.vscode/editor.tabSize"}
	names := map[string]string{"apps.keepassxc": "KeePassXC", "apps.obs-studio": "OBS Studio", "apps.vscode": "Visual Studio Code"}
	const notFlatpak, notListed = " is not installed as a Flatpak", "Flatpak apps could not be listed"
	for label, state := range map[string]struct {
		sources linuxSources
		values  []string
		says    string // empty: no warning
		warned  []string
	}{
		"Flatpaks only":                 {sources: linuxSources{flatpak: flatpaks}, values: all},
		"both copies":                   {sources: linuxSources{rpm: rpm, flatpak: flatpaks}, values: all},
		"RPM only":                      {sources: linuxSources{rpm: rpm}, says: notFlatpak, warned: slices.Sorted(maps.Keys(names))},
		"RPM only, no Flatpak":          {sources: linuxSources{rpm: rpm, noFlatpak: true}, says: notFlatpak, warned: slices.Sorted(maps.Keys(names))},
		"neither":                       {sources: linuxSources{rpm: []string{"ripgrep"}}},
		"the lane cannot list":          {sources: linuxSources{rpm: rpm, flatpak: flatpaks, laneFails: true}, says: notListed, warned: slices.Sorted(maps.Keys(names))},
		"discovery cannot list":         {sources: linuxSources{rpm: rpm, queryFails: true}, says: notListed, warned: slices.Sorted(maps.Keys(names))},
		"lane fails, Flatpak copy only": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, laneFails: true}, says: notListed, warned: []string{"apps.vscode"}},
	} {
		t.Run(label, func(t *testing.T) {
			values, warnings, _ := captureFromSources(t, state.sources, leftovers(t), CaptureFlags{})
			if !slices.Equal(values, state.values) {
				t.Errorf("captured %v, want %v", values, state.values)
			}
			if got := slices.Sorted(maps.Keys(warnings)); !slices.Equal(got, state.warned) {
				t.Errorf("warned for %v, want %v: %+v", got, state.warned, warnings)
			}
			for module, said := range warnings {
				if len(said) != 1 || said[0].Code != "setting_owner_unavailable" || !strings.Contains(said[0].Message, state.says) ||
					!strings.Contains(said[0].Message, names[module]) || !strings.Contains(said[0].Message, "capture again") || strings.Contains(said[0].Message, "earlier capture") {
					t.Errorf("%s: %+v", module, said)
				}
			}
		})
	}

	// A selection of the catalogue entry leaves out the Flatpak's own row, and
	// the Flatpak is still installed.
	t.Run("selection without the Flatpak row", func(t *testing.T) {
		_, warnings, _ := captureFromSources(t, linuxSources{flatpak: flatpaks}, leftovers(t), CaptureFlags{Only: "vscode"})
		if len(warnings) != 0 {
			t.Errorf("warned about an installed Flatpak: %+v", warnings)
		}
	})

	// The rows of an earlier capture are not evidence that an app is still here.
	t.Run("an update after the apps left", func(t *testing.T) {
		home := leftovers(t)
		_, _, earlier := captureFromSources(t, linuxSources{flatpak: flatpaks}, home, CaptureFlags{})
		values, warnings, _ := captureFromSources(t, linuxSources{rpm: []string{"ripgrep"}}, home, CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
		if !slices.Equal(values, all) || len(warnings) != 0 {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
	})

	t.Run("an update keeps the earlier values and says so", func(t *testing.T) {
		home := leftovers(t)
		_, _, earlier := captureFromSources(t, linuxSources{flatpak: flatpaks}, home, CaptureFlags{})
		values, warnings, _ := captureFromSources(t, linuxSources{rpm: rpm}, home, CaptureFlags{Manifest: earlier, Out: earlier, Update: true})
		if !slices.Equal(values, all) {
			t.Errorf("captured %v", values)
		}
		for module := range names {
			if said := warnings[module]; len(said) != 1 || !strings.HasSuffix(said[0].Message, "The transfer keeps the values from the earlier capture.") {
				t.Errorf("%s: %+v", module, said)
			}
		}
	})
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
		if !slices.Equal(values, []string{"apps.vscode/editor.tabSize"}) {
			t.Fatalf("captured %v", values)
		}
		kept := 0
		for _, w := range warnings["apps.vscode"] {
			if strings.Contains(w.Message, "editor.tabSize") && strings.HasSuffix(w.Message, "The transfer keeps the value from the earlier capture.") {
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
	if err := os.WriteFile(filepath.Join(home, folder, "global.ini"), []byte("[BasicWindow]\nSysTrayEnabled=true\n"), 0o600); err != nil {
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

	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return modules.GetCatalog(filepath.Join("..", "..", ".."))
	}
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

// A distribution copy satisfies the app: apply does not install the module's
// Flatpak beside it.
func TestApplyDoesNotInstallAFlatpakBesideADistributionCopy(t *testing.T) {
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		return modules.GetCatalog(filepath.Join("..", "..", ".."))
	}
	for manager, installed := range map[distro.Manager][]string{
		distro.APT:    {"keepassxc-full", "flameshot", "obs-studio"},
		distro.DNF:    {"keepassxc", "flameshot", "obs-studio"},
		distro.Pacman: {"keepassxc", "flameshot", "obs-studio"},
		distro.Zypper: {"keepassxc", "flameshot", "obs-studio"},
	} {
		t.Run(string(manager), func(t *testing.T) {
			present := map[string]bool{}
			for _, name := range installed {
				present[name] = true
			}
			flatpak := &fakeBrewDriver{installed: map[string]bool{}}
			withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: manager, installed: present})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows","apps":[
			{"id":"keepassxc","refs":{"windows":"KeePassXCTeam.KeePassXC"}},
			{"id":"flameshot","refs":{"windows":"Flameshot.Flameshot"}},
			{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}]}`)
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				if _, e := RunApply(ApplyFlags{Manifest: mf}); e != nil {
					t.Fatal(e)
				}
			})
			if len(flatpak.installCalls) != 0 {
				t.Errorf("installed Flatpaks beside distribution copies: %v", flatpak.installCalls)
			}
		})
	}
}
