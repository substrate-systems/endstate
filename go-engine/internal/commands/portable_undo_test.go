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
// edit, says nothing about the preference. Undo changes nothing and stays
// possible, so the same undo works once the file is whole again.
func TestUndoWaitsForASettingsFileThatDoesNotParse(t *testing.T) {
	withAppliedEditorRun(t, func(path, run string, flatpak *fakeBrewDriver) {
		applied, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, broken := range []string{`{"wrap": true, "ruler"`, `["wrap"]`} {
			if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
				t.Fatal(err)
			}
			_, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
			if e == nil {
				t.Fatalf("undo closed the run over %s", broken)
			}
			for _, part := range []string{"Example Editor", "No changes were made", "then undo again"} {
				if !strings.Contains(e.Message, part) {
					t.Errorf("message without %q: %s", part, e.Message)
				}
			}
			if data, _ := os.ReadFile(path); string(data) != broken || !flatpak.installed["org.example.Editor"] {
				t.Fatalf("undo changed %q or removed the app", data)
			}
		}
		if err := os.WriteFile(path, applied, 0o600); err != nil {
			t.Fatal(err)
		}
		raw, e := RunRollback(RollbackFlags{RunID: run, EnableRestore: true, Confirm: true})
		if e != nil {
			t.Fatal(e)
		}
		for _, s := range raw.(*RollbackResult).Settings {
			if s.Status != "reverted" {
				t.Errorf("%s: %s/%s", s.ID, s.Status, s.Reason)
			}
		}
		if data, _ := os.ReadFile(path); string(data) != "{\"wrap\": false, \"ruler\": false}\n" {
			t.Errorf("undo left %s", data)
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
