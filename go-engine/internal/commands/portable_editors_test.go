// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A transfer from Windows writes editor preferences into the Linux settings
// file through the shipped catalogue. Comments, trailing commas and other keys
// survive apply and undo, a word that the module does not list is refused and a
// preference that the catalogue does not declare is skipped.
func TestEditorPreferencesFromWindowsApplyVerifyAndUndoOnLinux(t *testing.T) {
	const settingsFile = ".var/app/com.vscodium.codium/config/VSCodium/User/settings.json"
	const withComma = "{\n  // chosen on this machine\n  \"editor.fontSize\": 16.0,\n  \"editor.tabSize\": 8,\n  \"workbench.colorTheme\": \"local\",\n  \"editor.wordWrap\": \"off\",\n}\n"
	const withoutComma = "{\n  // chosen on this machine\n  \"editor.fontSize\": 16.0,\n  \"editor.tabSize\": 8,\n  \"workbench.colorTheme\": \"local\"\n}\n"
	const transfer = `{"version":1,"name":"from-windows","captureOs":"windows",
	"apps":[{"id":"vscodium","refs":{"windows":"VSCodium.VSCodium"}}],
	"settings":[
	{"appId":"vscodium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.tabSize","value":2},
	{"appId":"vscodium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.fontSize","value":14},
	{"appId":"vscodium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.wordWrap","value":"bounded"},
	{"appId":"vscodium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.minimap.enabled","value":false},
	{"appId":"vscodium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.lineNumbers","value":"sometimes"},
	{"appId":"vscodium","moduleId":"apps.vscodium","sourceOs":"windows","id":"editor.fromALaterRelease","value":"word"}]}`

	for name, file := range map[string]struct{ before, applied string }{
		"trailing comma":    {withComma, ",\n  \"editor.minimap.enabled\": false,\n}\n"},
		"no trailing comma": {withoutComma, ",\n  \"editor.minimap.enabled\": false\n}\n"},
		"Windows line ends": {strings.ReplaceAll(withComma, "\n", "\r\n"), ",\r\n  \"editor.minimap.enabled\": false,\r\n}\r\n"},
		"no settings file":  {"", ",\n    \"editor.minimap.enabled\": false\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			before := file.before
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			path := filepath.Join(home, settingsFile)
			if before != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			original := loadPlacementCatalogFn
			t.Cleanup(func() { loadPlacementCatalogFn = original })
			loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) {
				return modules.GetCatalog(filepath.Join("..", "..", ".."))
			}
			flatpak := &fakeBrewDriver{installed: map[string]bool{}}
			withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil },
				fakeHostPackages{manager: distro.DNF, installed: map[string]bool{}})
			placeOnHostOS(t, "linux")
			mf := writeTempManifest(t, transfer)

			withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() {
				raw, e := RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				status := map[string]string{}
				for _, s := range applied.Settings {
					status[s.ID] = s.Status + "/" + s.Reason
				}
				for id, want := range map[string]string{
					"editor.tabSize": "applied/", "editor.fontSize": "applied/", "editor.wordWrap": "applied/",
					"editor.minimap.enabled": "applied/", "editor.lineNumbers": "failed/invalid_setting",
					"editor.fromALaterRelease": "skipped/setting_unavailable",
				} {
					if status[id] != want {
						t.Fatalf("apply %s = %q, want %q (%+v)", id, status[id], want, applied.Actions)
					}
				}
				after, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				wanted := []string{`"editor.tabSize": 2,`, `"editor.fontSize": 14,`, `"editor.wordWrap": "bounded",`}
				if !strings.HasSuffix(string(after), file.applied) {
					t.Fatalf("apply did not put the last key on its own line: %q", after)
				}
				if before != "" {
					wanted = append(wanted, "// chosen on this machine", `"workbench.colorTheme": "local",`)
				}
				for _, part := range wanted {
					if !strings.Contains(string(after), part) {
						t.Fatalf("apply wrote %s, missing %s", after, part)
					}
				}
				if strings.Contains(string(after), "lineNumbers") || strings.Contains(string(after), "sometimes") {
					t.Fatalf("apply wrote an unlisted value: %s", after)
				}

				raw, e = RunVerify(VerifyFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				verified := map[string]string{}
				for _, item := range raw.(*VerifyResult).Results {
					if item.Type == "setting" {
						verified[item.ID] = item.Status + "/" + item.Reason
					}
				}
				for id, want := range map[string]string{
					"editor.tabSize": "pass/", "editor.fontSize": "pass/", "editor.wordWrap": "pass/",
					"editor.minimap.enabled": "pass/", "editor.lineNumbers": "fail/invalid_setting",
					"editor.fromALaterRelease": "skipped/setting_unavailable",
				} {
					if verified[id] != want {
						t.Fatalf("verify %s = %q, want %q", id, verified[id], want)
					}
				}

				raw, e = RunRollback(RollbackFlags{RunID: applied.StateRunID, EnableRestore: true, Confirm: true})
				if e != nil {
					t.Fatalf("undo: %+v", e)
				}
				for _, s := range raw.(*RollbackResult).Settings {
					if s.Status != "reverted" {
						t.Fatalf("undo %s = %s/%s", s.ID, s.Status, s.Reason)
					}
				}
			})

			restored, err := os.ReadFile(path)
			if before == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("undo left the file that apply created: %s (%v)", restored, err)
				}
				return
			}
			if err != nil || string(restored) != before {
				t.Fatalf("undo changed the settings file:\n%s\nwant:\n%s (%v)", restored, before, err)
			}
		})
	}
}
