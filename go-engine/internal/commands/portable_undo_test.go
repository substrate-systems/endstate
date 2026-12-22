// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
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

// The run wrote below another configuration directory than the one that Endstate
// sees now. The values are still there, so the run must stay open and say why.
func TestUndoWaitsForTheConfigurationDirectoryOfTheRun(t *testing.T) {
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
