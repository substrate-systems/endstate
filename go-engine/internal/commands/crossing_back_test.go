// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const keysOnWindows = "AppData/Roaming/Paint/keys.ini"

type namedWinget struct{ *mockDriver }

func (namedWinget) Name() string { return "winget" }

// windowsHost runs use on an invented Windows computer, which has the packages installed.
func windowsHost(t *testing.T, catalog map[string]*modules.Module, md *mockDriver, use func(home string)) {
	t.Helper()
	home := computerOf(t, "windows")
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	t.Setenv("ENDSTATE_STATE_DIR", t.TempDir())
	load, observed, goos := loadPlacementCatalogFn, settingProcesses, captureGOOSFn
	t.Cleanup(func() { loadPlacementCatalogFn, settingProcesses, captureGOOSFn = load, observed, goos })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	settingProcesses = processes()
	captureGOOSFn = func() string { return "windows" }
	placeOnHostOS(t, "windows")
	named := newNamedDriverFn
	newNamedDriverFn = func(string) (driver.Driver, error) { return namedWinget{md}, nil }
	t.Cleanup(func() { newNamedDriverFn = named })
	withMockDriver(md, func() {
		newDriverFn = func() (driver.Driver, error) { return namedWinget{md}, nil }
		use(home)
	})
}

// saveFromLinux writes a save of a Linux computer with two files of Paint.
func saveFromLinux(t *testing.T) string {
	t.Helper()
	file := writeTempManifest(t, `{"version":1,"name":"from-linux","captureOs":"linux",
		"apps":[{"id":"paint","driver":"flatpak","refs":{"linux":"org.example.Paint"}}],"restore":[
		{"type":"copy","source":"./configs/paint/keys.ini","target":"`+paintInHome+`","backup":true,"optional":true,"fromModule":"apps.paint"},
		{"type":"copy","source":"./configs/paint/brushes","target":"~/`+paintData+`brushes","backup":true,"optional":true,"fromModule":"apps.paint"}],
		"settings":[{"appId":"paint","moduleId":"apps.paint","sourceOs":"linux","id":"smooth","value":true}]}`)
	putHome(t, filepath.Dir(file), map[string]string{"configs/paint/keys.ini": "[View]\nsmooth=true\nlook=/usr/share/paint/one\n", "configs/paint/brushes/round.brush": "round"})
	return file
}

func TestTheFilesOfLinuxComeToWindows(t *testing.T) {
	catalog := inventedCatalog(t, `%APPDATA%\\Paint\\`, "~/AppData/Roaming/Paint/") // which every system that runs this test can write
	for name, test := range map[string]struct {
		driver *mockDriver
		reason string // why no file comes
	}{
		"the app is there":                    {driver: &mockDriver{installed: map[string]bool{"Example.Paint": true}}},
		"this run installs the app":           {driver: &mockDriver{installed: map[string]bool{}}},
		"the app is not there after this run": {driver: &mockDriver{installed: map[string]bool{}, installErr: errors.New("no network")}, reason: "target_not_detected"},
	} {
		t.Run(name, func(t *testing.T) {
			windowsHost(t, catalog, test.driver, func(home string) {
				putHome(t, home, map[string]string{keysOnWindows: "[View]\nsmooth=false\nold=1\n"})
				file := saveFromLinux(t)
				raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
				if e != nil {
					t.Fatalf("apply: %+v", e)
				}
				applied := raw.(*ApplyResult)
				want := map[string]string{keysOnWindows: "[View]\nsmooth=true\nlook=/usr/share/paint/one\n", "AppData/Roaming/Paint/brushes/round.brush": "round"}
				if test.reason != "" {
					want = map[string]string{keysOnWindows: "[View]\nsmooth=false\nold=1\n"}
				}
				for place, text := range want {
					if got, _ := os.ReadFile(filepath.Join(home, filepath.FromSlash(place))); string(got) != text {
						t.Errorf("%s = %q, want %q (%+v)", place, got, text, applied.ConfigResolutions)
					}
				}
				if got := resolutionOf(applied, "apps.paint"); test.reason != "" {
					if got != test.reason {
						t.Errorf("reason %s", got)
					}
					return
				}
				if !slices.ContainsFunc(applied.Warnings, func(w CommandWarning) bool {
					return w.Code == WarningNamesOtherSystem && w.Files == 1 && w.Line == 3
				}) {
					t.Errorf("nothing names the place of the old computer: %+v", applied.Warnings)
				}
				if _, e := RunRevert(RevertFlags{}); e != nil {
					t.Fatalf("revert: %+v", e)
				}
				if got, _ := os.ReadFile(filepath.Join(home, filepath.FromSlash(keysOnWindows))); string(got) != "[View]\nsmooth=false\nold=1\n" {
					t.Errorf("the undo left %q", got)
				}
				if fileExists(filepath.Join(home, "AppData", "Roaming", "Paint", "brushes", "round.brush")) {
					t.Error("the undo left the new file")
				}
			})
		})
	}
}

func TestAPreviewOnWindowsSaysWhatComesFromLinux(t *testing.T) {
	catalog := inventedCatalog(t, `"portableSettings": {`, `"portableSettingsRequireAppClosed": true, "portableSettings": {`, `"class": "exact", "install": { "ref": "org.example.Paint"`, `"class": "exact", "matches": { "exe": ["paint"] }, "install": { "ref": "org.example.Paint"`)
	windowsHost(t, catalog, &mockDriver{installed: map[string]bool{"Example.Paint": true}}, func(home string) {
		file := saveFromLinux(t)
		raw, e := RunPlan(PlanFlags{Manifest: file, Target: "windows"})
		if e != nil {
			t.Fatal(e)
		}
		if planned := raw.(*PlanResult); len(planned.Modules) != 1 || planned.Modules[0].Files != planFilesRestored || len(planned.Staying) != 0 {
			t.Errorf("plan %+v, stays %+v", planned.Modules, planned.Staying)
		}
		raw, e = RunRestore(RestoreFlags{Manifest: file, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		if fileExists(filepath.Join(home, filepath.FromSlash(keysOnWindows))) {
			t.Error("restore wrote a file without looking for the app")
		}
		if !slices.ContainsFunc(raw.(*RestoreData).Warnings, func(w CommandWarning) bool {
			return w.Code == WarningConfigNotCarried && strings.Contains(w.Message, "from Linux of Paint")
		}) {
			t.Errorf("restore warns %+v", raw.(*RestoreData).Warnings)
		}
		settingProcesses = processes("paint.exe")
		applied, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		if got := resolutionOf(applied.(*ApplyResult), "apps.paint"); got != "app_running" || fileExists(filepath.Join(home, filepath.FromSlash(keysOnWindows))) {
			t.Errorf("while Paint runs: %s", got)
		}
	})
}

// A save on Linux can have a name that Windows cannot store. Only a plan meets it.
func TestANameThatWindowsCannotStoreIsNamed(t *testing.T) {
	linuxHost{catalog: inventedCatalog(t)}.use(t)
	file := saveFromLinux(t)
	putHome(t, filepath.Dir(file), map[string]string{"configs/paint/brushes/a:b.brush": "x"})
	raw, e := RunPlan(PlanFlags{Manifest: file, Target: "windows"})
	if e != nil {
		t.Fatal(e)
	}
	stays := raw.(*PlanResult).Staying
	if len(stays) != 1 || stays[0].Path != "configs/paint/brushes/a:b.brush" || stays[0].Reason != manifest.StaysSaveAgain || !strings.Contains(stays[0].Message, "Windows cannot store") {
		t.Errorf("stays %+v", stays)
	}
}

// Every shipped file goes to Linux and back to where it was, whichever way the save spells its
// place, and its preferences come with it. One that has several places on Windows stays on the way
// back, because nobody knows which of them the app uses there.
func TestEveryShippedFileGoesToLinuxAndBack(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home := homeOfLinux(t, nil)
	t.Setenv("HOME", home)
	tried, several := 0, map[string]bool{}
	for id, m := range catalog {
		form := m.SavedOn(modules.PlatformLinux)
		if form == nil {
			continue
		}
		crossings := m.CrossingsBetween(modules.PlatformWindows, modules.PlatformLinux)
		for i, entry := range form.Restore {
			folder, source := t.TempDir(), bundle.PortableSource(bundle.SavedSource(entry.Source, "configs/"+strings.TrimPrefix(id, "apps.")))
			at := slices.IndexFunc(crossings, func(c modules.Crossing) bool { return c.File.Dest == form.Capture.Files[i].Dest })
			if at < 0 {
				t.Errorf("%s: %s is no file of Windows", id, entry.Source)
				continue
			}
			from := crossings[at].On(modules.PlatformWindows)
			onWindows := map[string]bool{}
			for _, other := range crossings {
				if other.Place == crossings[at].Place {
					onWindows[strings.ToLower(other.Restore.Target)] = true
				}
			}
			isFolder := path.Ext(source) == "" && !strings.Contains(path.Base(source), ".")
			back := func(goos string, entry manifest.RestoreEntry) manifest.RestoreEntry {
				var settings, left []string
				var preferences []manifest.PortableSetting
				for setting := range m.PortableSettings {
					preferences = append(preferences, manifest.PortableSetting{ModuleID: id, ID: setting})
					if _, inside := m.InCrossing(crossings[at], setting); !inside || isFolder {
						settings = append(settings, setting)
					}
				}
				mf := &manifest.Manifest{Settings: preferences, Version: 1, CaptureOS: map[string]string{"windows": "linux", "linux": "windows"}[goos], Restore: []manifest.RestoreEntry{entry}}
				projectTransfer(mf, goos)
				takeSaved(mf, catalog, goos, newRestoreEntryOwners(catalog, filepath.Join(folder, "manifest.jsonc"), ""))
				if goos == "windows" && len(onWindows) > 1 {
					several[id] = true
					if len(mf.Restore) != 0 || len(mf.Staying) != 1 || mf.Staying[0].Reason != manifest.StaysSeveralPlaces || applyOutcome(&ApplyResult{Staying: mf.Staying}, nil, nil, true, false, false) != "partial" || !strings.Contains(mf.Staying[0].Message, "does not know which of them it uses there") {
						t.Errorf("%s: %s has the places %v, comes as %+v and stays as %+v", id, entry.Source, slices.Collect(maps.Keys(onWindows)), mf.Restore, mf.Staying)
					}
					return manifest.RestoreEntry{}
				}
				if len(mf.Restore) != 1 {
					t.Errorf("%s: %s does not come to %s: %+v", id, entry.Source, goos, mf.Staying)
					return manifest.RestoreEntry{}
				}
				for _, preference := range mf.Settings {
					left = append(left, preference.ID)
				}
				slices.Sort(settings)
				if slices.Sort(left); !slices.Equal(left, settings) { // the file brings its own, and a preference elsewhere comes alone
					t.Errorf("%s: with %s the preferences %v come alone to %s, want %v", id, entry.Source, left, goos, settings)
				}
				return mf.Restore[0]
			}
			if isFolder {
				if err := os.MkdirAll(filepath.Join(folder, filepath.FromSlash(source)), 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				putHome(t, folder, map[string]string{source: "{}"})
			}
			there := back("linux", manifest.RestoreEntry{Type: from.Type, Source: "./" + source, Target: from.Target, Optional: true, FromModule: id})
			if want := form.Restore[i].Target; modules.TargetPlace(there.Place) != want || there.From != "windows" {
				t.Errorf("%s: %s goes to %s, want %s", id, source, there.Place, want)
			}
			here := back("windows", manifest.RestoreEntry{Type: entry.Type, Source: "./" + source, Target: entry.Target, Optional: true, FromModule: id})
			if len(onWindows) > 1 {
				continue
			}
			if here.Target != from.Target || here.Type != from.Type || here.From != "linux" {
				t.Errorf("%s: %s comes back as %s %s, want %s %s", id, source, here.Type, here.Target, from.Type, from.Target)
			}
			tried++
		}
	}
	if len(several) == 0 {
		t.Error("no shipped file has two places on Windows, so this test does not show that it stays")
	}
	if tried < 180 {
		t.Errorf("only %d files were tried", tried)
	}
}
