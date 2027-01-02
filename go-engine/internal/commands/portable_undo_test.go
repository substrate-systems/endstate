// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configrestore"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/provision"
)

// A preference the user edits after apply must survive undo together with the
// app the run installed, and it must not strand the run: the other preferences
// revert and the run closes, so later history stays reachable.
func TestUndoKeepsAnEditedPreferenceAndClosesTheRun(t *testing.T) {
	withAppliedEditorRun(t, func(path, run string, flatpak *fakeBrewDriver) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// An unavailable catalogue is not an edit: undo refuses and the run stays open.
		loaded := loadPlacementCatalogFn
		loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return nil, errors.New("catalogue unavailable") }
		if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e == nil {
			t.Fatal("undo closed the run without its catalogue")
		}
		// The real loader reports a missing modules directory as an empty catalogue, not an error.
		emptyRoot := t.TempDir()
		loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return modules.GetCatalog(emptyRoot) }
		if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e == nil {
			t.Fatal("undo closed the run with an empty catalogue")
		}
		loadPlacementCatalogFn = loaded
		edited := strings.Replace(string(data), `"wrap": true`, `"wrap": "soft"`, 1)
		if edited == string(data) {
			t.Fatalf("apply did not write wrap: %s", data)
		}
		if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
			t.Fatal(err)
		}

		raw, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
		if e != nil {
			t.Fatalf("undo refused after a user edit: %+v", e)
		}
		status := map[string]string{}
		for _, s := range raw.(*RollbackResult).Settings {
			status[s.ID] = s.Status + "/" + s.Reason
		}
		if status["wrap"] != "kept/setting_conflict" || status["ruler"] != "reverted/" {
			t.Fatalf("undo results = %v", status)
		}
		if w := raw.(*RollbackResult).Warnings; len(w) != 1 || w[0].Code != "packages_kept" || !flatpak.installed["org.example.Editor"] {
			t.Fatalf("undo removed the edited app or hid that it stayed: %+v, installed %v", w, flatpak.installed)
		}
		after, _ := os.ReadFile(path)
		if !strings.Contains(string(after), `"wrap": "soft"`) || !strings.Contains(string(after), `"ruler": false`) {
			t.Fatalf("undo overwrote the edit or missed the other preference: %s", after)
		}
		if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e == nil {
			t.Fatal("the undone run stayed outstanding")
		}
	})
}

// A run of Windows can have preferences and apps. Its undo says too what stays.
func TestUndoOfPreferencesSaysThatChocolateyStays(t *testing.T) {
	withAppliedEditorRun(t, func(_, run string, _ *fakeBrewDriver) {
		seedDriverGeneration(t, "chocolatey", run, "example-tool")
		for _, flags := range []RollbackFlags{{DryRun: true}, {Confirm: true}} {
			flags.RunID, flags.EnableRestore = run, true
			raw, e := RunRollback(flags)
			if e != nil {
				t.Fatalf("%+v: %+v", flags, e)
			}
			if r := raw.(*RollbackResult); !slices.Contains(refsWith(r.Warnings, warningAppLeft), "chocolatey:example-tool") || !strings.Contains(r.Warning, "Chocolatey itself stays on this computer.") {
				t.Errorf("%+v: %q, %+v", flags, r.Warning, r.Warnings)
			}
		}
	})
}

// A dotfile manager often replaces a settings file with a link. That change
// lasts, so undo must keep the preferences and close the run, not refuse forever.
func TestUndoKeepsPreferencesWhoseFileBecameALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a symbolic link needs a privilege the Windows runner may lack")
	}
	withAppliedEditorRun(t, func(path, run string, flatpak *fakeBrewDriver) {
		copyPath := path + ".managed"
		if err := os.Rename(path, copyPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(copyPath, path); err != nil {
			t.Fatal(err)
		}
		raw, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
		if e != nil {
			t.Fatalf("undo refused a lasting file change: %+v", e)
		}
		for _, s := range raw.(*RollbackResult).Settings {
			if s.Status != "kept" || s.Reason != "setting_conflict" {
				t.Fatalf("undo result for %s = %s/%s", s.ID, s.Status, s.Reason)
			}
		}
		if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e == nil {
			t.Fatal("the undone run stayed outstanding")
		}
	})
}

// A settings file that does not parse, such as one saved in the middle of an
// edit, says nothing about the preference. It holds back only the preferences in
// it: the run's app goes, and the same undo works once the file is whole again.
func TestUndoWaitsForASettingsFileThatDoesNotParse(t *testing.T) {
	withAppliedEditorRun(t, func(path, run string, flatpak *fakeBrewDriver) {
		applied, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		undo := func(dryRun bool) (*RollbackResult, *envelope.Error) {
			t.Helper()
			raw, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: !dryRun, DryRun: dryRun})
			result, _ := raw.(*RollbackResult)
			if result == nil {
				t.Fatalf("undo returned no result: %+v", e)
			}
			return result, e
		}
		for i, broken := range []string{`{"wrap": true, "ruler"`, `["wrap"]`} {
			putFile(t, path, broken)
			for _, dryRun := range []bool{true, false} {
				held, e := undo(dryRun)
				if (e == nil) != dryRun || held.Partial == dryRun {
					t.Fatalf("undo over %s: error %+v, partial %v", broken, e, held.Partial)
				}
				for _, s := range held.Settings {
					if s.Status != "skipped" || s.Reason != "setting_unreadable" {
						t.Errorf("undo over %s: %+v", broken, s)
					}
				}
				if len(held.Warnings) != 1 || held.Warnings[0].Code != "setting_unreadable" || held.Warnings[0].ModuleID != "apps.editor" ||
					!strings.Contains(held.Warnings[0].Message, "Example Editor") || !strings.Contains(held.Warnings[0].Message, "Correct the file, then undo again") {
					t.Errorf("warnings %+v", held.Warnings)
				}
				if data, _ := os.ReadFile(path); string(data) != broken {
					t.Fatalf("undo changed the file to %q", data)
				}
				// The first undo removes the app that the run installed.
				if removed := i > 0 || !dryRun; flatpak.installed["org.example.Editor"] == removed {
					t.Fatalf("undo over %s, dry run %v: installed %v", broken, dryRun, flatpak.installed)
				}
			}
		}
		putFile(t, path, string(applied))
		done, e := undo(false)
		if e != nil || done.Partial || len(done.Warnings) != 0 {
			t.Fatalf("undo of the whole file: %+v, %+v", e, done)
		}
		for _, s := range done.Settings {
			if s.Status != "reverted" {
				t.Errorf("%s: %s/%s", s.ID, s.Status, s.Reason)
			}
		}
		if data, _ := os.ReadFile(path); string(data) != "{\"wrap\": false, \"ruler\": false}\n" {
			t.Errorf("undo left %s", data)
		}
		if len(flatpak.uninstallCalls) != 1 {
			t.Errorf("removed the app %d times", len(flatpak.uninstallCalls))
		}
		if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e == nil {
			t.Error("the undone run stayed outstanding")
		}
	})
}

// An undo that leaves a run open is repeated. What the first one gave back is the
// person's from then on, also when they now choose the value that the run
// carried, so a later undo leaves it alone.
func TestALaterUndoRepeatsNoChange(t *testing.T) {
	const ini = ".var/app/org.keepassxc.KeePassXC/config/keepassxc/keepassxc.ini"
	const applied = "[GUI]\nCompactMode=true\n"
	type host struct {
		home    string
		flatpak *fakeBrewDriver
		nix     *fakeRealizer
	}
	unreadable := func(t *testing.T, h host) { putFile(t, filepath.Join(h.home, ini), "[GUI]\nCompactMode=\xff\n") }
	repaired := func(t *testing.T, h host) { putFile(t, filepath.Join(h.home, ini), applied) }
	for label, open := range map[string]struct {
		hold, release func(*testing.T, host)
		nixSwitches   int // of the package generation, by all undos together
		removed       int // times that the first undo and the last one remove an app
	}{
		"a file that cannot be read": {hold: unreadable, release: repaired, nixSwitches: 1},
		"a running app": {
			hold:    func(_ *testing.T, h host) { settingProcesses = processes("obs") },
			release: func(_ *testing.T, h host) { settingProcesses = processes() }, nixSwitches: 1},
		"a Flatpak that stays": {
			hold: func(_ *testing.T, h host) {
				h.flatpak.uninstallResults = map[string]*driver.UninstallResult{"com.visualstudio.code": {Status: driver.StatusFailed}}
			},
			release: func(_ *testing.T, h host) { h.flatpak.uninstallResults = nil }, nixSwitches: 1},
		"a failed Nix switch": {
			hold:    func(_ *testing.T, h host) { h.nix.rollbackErr = errors.New("the profile is locked") },
			release: func(_ *testing.T, h host) { h.nix.rollbackErr = nil }, nixSwitches: 2},
	} {
		for file, before := range map[string]string{"changed file": "{\n  \"editor.tabSize\": 8\n}\n", "created file": ""} {
			t.Run(label+", "+file, func(t *testing.T) {
				withShippedCatalog(t)
				observed := settingProcesses
				t.Cleanup(func() { settingProcesses = observed })
				settingProcesses = processes()
				h := host{t.TempDir(), &fakeBrewDriver{installed: map[string]bool{}}, capableRealizer(setOf(2, "jq"))}
				withLinuxLanes(t, func() (driver.Driver, error) { return h.flatpak, nil }, fakeHostPackages{manager: distro.DNF})
				placeOnHostOS(t, "linux")
				t.Setenv("HOME", h.home)
				t.Setenv("USERPROFILE", h.home)
				t.Setenv("XDG_CONFIG_HOME", "")
				t.Setenv("ENDSTATE_ROOT", t.TempDir())
				settings := filepath.Join(h.home, ".var/app/com.visualstudio.code/config/Code/User/settings.json")
				if before != "" {
					putFile(t, settings, before)
				}
				putFile(t, filepath.Join(h.home, ini), "[GUI]\nCompactMode=false\n")
				mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows","apps":[
				{"id":"code","refs":{"windows":"Microsoft.VisualStudioCode"}},{"id":"keepassxc","refs":{"windows":"KeePassXCTeam.KeePassXC"}},{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}],
				"settings":[{"appId":"code","moduleId":"apps.vscode","sourceOs":"windows","id":"editor.tabSize","value":3},
				{"appId":"keepassxc","moduleId":"apps.keepassxc","sourceOs":"windows","id":"appearance.compact","value":true},
				{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"tray.show","value":true}]}`)
				withRealizerOnly(h.nix, func() {
					raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					run := raw.(*ApplyResult).StateRunID
					if err := provision.Write(&provision.Generation{Backend: "nix", RunID: run, Native: "2", PreviousNative: "1", AddedRefs: []string{"nixpkgs#jq"}}); err != nil {
						t.Fatal(err)
					}
					content := func() string {
						data, err := os.ReadFile(settings)
						if err != nil && !os.IsNotExist(err) {
							t.Fatal(err)
						}
						return string(data)
					}
					chosen := content()
					if !strings.Contains(chosen, `"editor.tabSize": 3`) {
						t.Fatalf("apply wrote %q", chosen)
					}
					undo := func() (map[string]string, *envelope.Error) {
						raw, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
						rows := map[string]string{}
						if result, _ := raw.(*RollbackResult); result != nil {
							for _, s := range result.Settings {
								rows[s.ID] = s.Status
							}
						}
						return rows, e
					}

					open.hold(t, h)
					if rows, e := undo(); e == nil || rows["editor.tabSize"] != "reverted" || content() != before {
						t.Fatalf("first undo: %v, %v, file %q", e, rows, content())
					}
					putFile(t, settings, chosen)
					if rows, e := undo(); e == nil || len(rows) > 1 || content() != chosen {
						t.Fatalf("undo while the cause remains: %v, %v, file %q", e, rows, content())
					}
					open.release(t, h)
					if rows, e := undo(); e != nil || rows["editor.tabSize"] != "" || content() != chosen {
						t.Errorf("last undo: %v, %v, file %q", e, rows, content())
					}
					if data, _ := os.ReadFile(filepath.Join(h.home, ini)); string(data) != "[GUI]\nCompactMode=false\n" {
						t.Errorf("KeePassXC reads %q", data)
					}
					if len(h.flatpak.installed) != 0 || h.nix.rollbackCalls < open.nixSwitches {
						t.Errorf("Flatpak apps left %v, Nix switched %d times", h.flatpak.installed, h.nix.rollbackCalls)
					}
					if _, e := undo(); e == nil || e.Code != envelope.ErrGenerationNotFound {
						t.Errorf("the run stayed open: %v", e)
					}
				})
			})
		}
	}
}

// processes plays a list of running programs.
func processes(names ...string) configrestore.ProcessObserver {
	return configrestore.ProcessObserverFunc(func(context.Context) ([]string, error) { return names, nil })
}

// The run wrote below another configuration directory than the one that Endstate
// sees now. The values are still there, so the run must stay open and say why.
func TestUndoWaitsForTheConfigurationDirectoryOfTheRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Windows path is not a Linux configuration directory")
	}
	withShippedCatalog(t)
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil },
		fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"code": true}})
	placeOnHostOS(t, "linux")
	home, own := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", own)
	written, unset := filepath.Join(own, "Code/User/settings.json"), "{\n  \"editor.tabSize\": 8\n}\n"
	putFile(t, written, unset)
	mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
	"apps":[{"id":"code","refs":{"windows":"Microsoft.VisualStudioCode"}}],
	"settings":[{"appId":"code","moduleId":"apps.vscode","sourceOs":"windows","id":"editor.tabSize","value":3}]}`)
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
		raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		run := raw.(*ApplyResult).StateRunID
		applied, _ := os.ReadFile(written)
		if string(applied) == unset || run == "" {
			t.Fatalf("apply wrote %q, run %q", applied, run)
		}
		t.Setenv("XDG_CONFIG_HOME", "")
		raw, e = RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
		held, _ := raw.(*RollbackResult)
		if e == nil || held == nil || len(held.Warnings) != 1 || held.Warnings[0].Code != "settings_file_moved" || !strings.Contains(e.Message, "XDG_CONFIG_HOME") {
			t.Fatalf("undo without the directory: %+v, %+v", held, e)
		}
		if data, _ := os.ReadFile(written); string(data) != string(applied) {
			t.Fatalf("undo changed %q", data)
		}
		t.Setenv("XDG_CONFIG_HOME", own)
		if _, e = RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e != nil {
			t.Fatal(e)
		}
		if data, _ := os.ReadFile(written); string(data) != unset {
			t.Fatalf("undo left %q", data)
		}
	})
}

// Another release can keep a preference elsewhere, or no longer know it. No later
// undo could then take the value back, so the run closes and says why.
func TestUndoClosesARunWhosePreferenceMoved(t *testing.T) {
	rename := func(catalog map[string]*modules.Module) {
		editor := *catalog["apps.vscode"]
		editor.PortableSettings = maps.Clone(editor.PortableSettings)
		size := editor.PortableSettings["editor.tabSize"]
		size.Targets = maps.Clone(size.Targets)
		target := size.Targets["linux"]
		target.File = strings.Replace(target.File, "settings.json", "profile.json", 1)
		size.Targets["linux"] = target
		editor.PortableSettings["editor.tabSize"] = size
		catalog["apps.vscode"] = &editor
	}
	remove := func(catalog map[string]*modules.Module) { delete(catalog, "apps.vscode") }
	for _, state := range []struct {
		label    string
		packages map[string]bool // of the distribution; without one the run installs the Flatpak
		file     string
		change   func(map[string]*modules.Module)
	}{
		{"renamed file of the package", map[string]bool{"code": true}, ".config/Code/User/settings.json", rename},
		{"renamed file of the Flatpak", nil, ".var/app/com.visualstudio.code/config/Code/User/settings.json", rename},
		{"module gone", nil, ".var/app/com.visualstudio.code/config/Code/User/settings.json", remove},
	} {
		t.Run(state.label, func(t *testing.T) {
			withShippedCatalog(t)
			flatpak := &fakeBrewDriver{installed: map[string]bool{}}
			withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.DNF, installed: state.packages})
			placeOnHostOS(t, "linux")
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", "")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
			"apps":[{"id":"code","refs":{"windows":"Microsoft.VisualStudioCode"}}],
			"settings":[{"appId":"code","moduleId":"apps.vscode","sourceOs":"windows","id":"editor.tabSize","value":3}]}`)
			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				run := raw.(*ApplyResult).StateRunID
				applied, err := os.ReadFile(filepath.Join(home, state.file))
				if err != nil {
					t.Fatalf("%v: %+v", err, raw)
				}

				load := loadPlacementCatalogFn
				loadPlacementCatalogFn = func(root string) (map[string]*modules.Module, error) {
					catalog, err := load(root)
					catalog = maps.Clone(catalog) // the shipped one serves every test
					state.change(catalog)
					return catalog, err
				}
				raw, e = RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
				if e != nil {
					t.Fatalf("undo refused: %+v", e)
				}
				result, codes := raw.(*RollbackResult), map[string]string{}
				for _, w := range result.Warnings {
					codes[w.Code] = w.Message
				}
				if len(result.Settings) != 1 || result.Settings[0].Status != "kept" || result.Settings[0].Reason != "setting_target_changed" {
					t.Errorf("results %+v", result.Settings)
				}
				if said := codes["setting_target_changed"]; !strings.Contains(said, "editor.tabSize") || !strings.Contains(said, "Endstate left the value as it is.") || strings.Contains(said, "XDG_CONFIG_HOME") || strings.Contains(said, "version of Endstate") {
					t.Errorf("warnings %v", codes)
				}
				if state.packages == nil && (codes["packages_kept"] == "" || !flatpak.installed["com.visualstudio.code"]) {
					t.Errorf("warnings %v, Flatpak apps %v", codes, flatpak.installed)
				}
				if data, _ := os.ReadFile(filepath.Join(home, state.file)); string(data) != string(applied) {
					t.Errorf("undo changed the file to %q", data)
				}
				if _, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true}); e == nil || e.Code != envelope.ErrGenerationNotFound {
					t.Errorf("the run stayed open: %v", e)
				}
			})
		})
	}
}

func withAppliedEditorRun(t *testing.T, body func(path, run string, flatpak *fakeBrewDriver)) {
	t.Helper()
	withEditorHost(t, func(mf, path string, flatpak *fakeBrewDriver) {
		raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
		if e != nil {
			t.Fatal(e)
		}
		run := raw.(*ApplyResult).StateRunID
		if run == "" {
			t.Fatalf("apply recorded no undo run: %+v", raw)
		}
		body(path, run, flatpak)
	})
}

// withEditorHost sets up a Linux host whose editor preferences are not yet set
// and runs body with the manifest that selects them.
func withEditorHost(t *testing.T, body func(manifest, path string, flatpak *fakeBrewDriver)) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	mf := writeTempManifest(t, `{"version":1,"name":"selected","apps":[{"id":"editor","driver":"flatpak","refs":{"linux":"org.example.Editor"},"equivalents":{"dnf":["editor"]}}],
	"settings":[{"appId":"editor","moduleId":"apps.editor","sourceOs":"linux","id":"wrap","value":true},
	{"appId":"editor","moduleId":"apps.editor","sourceOs":"linux","id":"ruler","value":true}]}`)
	original := loadPlacementCatalogFn
	t.Cleanup(func() { loadPlacementCatalogFn = original })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
		target := func(key string) map[string]modules.SettingTarget {
			return map[string]modules.SettingTarget{"linux": {File: "editor.json", Format: "jsonc", Key: key}}
		}
		return map[string]*modules.Module{"apps.editor": {
			ID: "apps.editor", DisplayName: "Example Editor", Platforms: map[string]modules.PlatformVariant{"linux": {Class: "exact", Install: &modules.PlatformInstall{Driver: "flatpak", Ref: "org.example.Editor"}}},
			PortableSettings: map[string]modules.PortableSettingDef{
				"wrap":  {Type: "boolean", Targets: target("wrap")},
				"ruler": {Type: "boolean", Targets: target("ruler")},
			},
		}}, nil
	}
	path := filepath.Join(home, "editor.json")
	if err := os.WriteFile(path, []byte("{\"wrap\": false, \"ruler\": false}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	flatpak := &fakeBrewDriver{installed: map[string]bool{}}
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil },
		fakeHostPackages{manager: distro.DNF, installed: map[string]bool{}})
	placeOnHostOS(t, "linux")
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() { body(mf, path, flatpak) })
}
