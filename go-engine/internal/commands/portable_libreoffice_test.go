// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

const libreOfficeItem = `<item oor:path="/org.openoffice.Office.Calc/Input"><prop oor:name="MoveSelectionDirection" oor:op="fuse"><value>2</value></prop></item>`

// onLibreOfficeHost runs body on a computer that has LibreOffice as label says,
// with a transfer of one preference and the path of the app's settings file.
func onLibreOfficeHost(t *testing.T, label string, body func(transfer, file string)) {
	t.Helper()
	withShippedCatalog(t)
	observed := settingProcesses
	t.Cleanup(func() { settingProcesses = observed })
	settingProcesses = processes()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
	"apps":[{"id":"office","refs":{"windows":"TheDocumentFoundation.LibreOffice"}}],
	"settings":[{"appId":"office","moduleId":"apps.libreoffice","sourceOs":"windows","id":"calc.enterDirection","value":2}]}`)
	if label == "Windows" {
		placeOnHostOS(t, "windows")
		winget := &mockDriver{installed: map[string]bool{"TheDocumentFoundation.LibreOffice": true}, versions: map[string]string{}}
		withMockDriver(winget, func() {
			newDriverFn = func() (driver.Driver, error) { return wingetDriver{winget}, nil }
			body(mf, filepath.Join(home, "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"))
		})
		return
	}
	const below = "libreoffice/4/user/registrymodifications.xcu"
	file, packages := filepath.Join(home, ".var/app/org.libreoffice.LibreOffice/config", below), map[string]bool{}
	if label == "distribution package" {
		file, packages = filepath.Join(home, ".config", below), map[string]bool{"libreoffice-core": true}
	}
	flatpak := &fakeBrewDriver{installed: map[string]bool{}} // a run installs the Flatpak
	withLinuxLanes(t, func() (driver.Driver, error) { return flatpak, nil }, fakeHostPackages{manager: distro.APT, installed: packages})
	placeOnHostOS(t, "linux")
	withRealizerOnly(&fakeRealizer{currentSet: setOf(1)}, func() { body(mf, file) })
}

// Where no run has shown that LibreOffice takes a file that Endstate made, the
// person starts it once and applies again.
func TestLibreOfficePreferencesWaitForItsFirstStart(t *testing.T) {
	for label, waits := range map[string]bool{"Windows": true, "Flatpak": true, "distribution package": false} {
		t.Run(label, func(t *testing.T) {
			onLibreOfficeHost(t, label, func(transfer, file string) {
				said := func(step string, warnings []CommandWarning, again string) {
					t.Helper()
					warnings = slices.DeleteFunc(slices.Clone(warnings), func(w CommandWarning) bool { return w.ModuleID != "apps.libreoffice" })
					if again == "" {
						if len(warnings) != 0 {
							t.Errorf("%s: warnings %+v", step, warnings)
						}
						return
					}
					want := "LibreOffice has not made its settings file yet, so the preferences of LibreOffice are not written. Start LibreOffice once, close it, then " + again + "."
					if len(warnings) != 1 || warnings[0].Code != "app_migration_pending" || warnings[0].Message != want {
						t.Errorf("%s: warnings %+v", step, warnings)
					}
				}
				apply := func() *ApplyResult {
					t.Helper()
					raw, e := RunApply(ApplyFlags{Manifest: transfer, EnableRestore: true})
					if e != nil {
						t.Fatal(e)
					}
					return raw.(*ApplyResult)
				}
				plan, again := "", ""
				if waits {
					plan, again = "apply", "apply again"
				}
				raw, e := RunPlan(PlanFlags{Manifest: transfer})
				if e != nil {
					t.Fatal(e)
				}
				said("plan", raw.(*PlanResult).Warnings, plan)
				applied := apply()
				said("apply", applied.Warnings, again)
				_, err := os.Lstat(file)
				if waits {
					if !os.IsNotExist(err) || applied.Settings[0].Status != "skipped" || applied.Settings[0].Reason != "app_migration_pending" || applied.Outcome != "partial" {
						t.Fatalf("file %v, outcome %s, settings %+v", err, applied.Outcome, applied.Settings)
					}
					// The person starts LibreOffice, which makes its file.
					putFile(t, file, string(configdoc.NewXCU()))
					applied = apply()
					said("apply again", applied.Warnings, "")
				}
				if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), libreOfficeItem) || applied.Settings[0].Status != "applied" {
					t.Fatalf("holds %q (%v), settings %+v", data, err, applied.Settings)
				}
			})
		})
	}
}

// A value that LibreOffice dropped is only gone from its file. Verify says what
// that means and does not claim to see who holds another value.
func TestVerifySaysWhyLibreOfficeDroppedAValue(t *testing.T) {
	empty := string(configdoc.NewXCU())
	other := strings.Replace(empty, "</oor:items>", strings.Replace(libreOfficeItem, ">2<", ">1<", 1)+"\n</oor:items>", 1)
	const says = "The settings file of LibreOffice does not hold this value. If Endstate wrote it, LibreOffice dropped it, because the app or an administrator has its own value. Endstate reads only this file and cannot see that other value."
	for label, content := range map[string]string{"Windows": empty, "Flatpak": empty, "distribution package": empty, "Windows, another value": other} {
		t.Run(label, func(t *testing.T) {
			host, _, changed := strings.Cut(label, ",")
			onLibreOfficeHost(t, host, func(transfer, file string) {
				putFile(t, file, content)
				if host == "Flatpak" {
					if _, e := RunApply(ApplyFlags{Manifest: transfer}); e != nil { // installs it
						t.Fatal(e)
					}
				}
				for _, noRestore := range []bool{false, true} {
					raw, e := RunVerify(VerifyFlags{Manifest: transfer, NoRestore: noRestore})
					if e != nil {
						t.Fatal(e)
					}
					var item VerifyItem
					for _, r := range raw.(*VerifyResult).Results {
						if r.Type == "setting" {
							item = r
						}
					}
					status, reason, message := "fail", driver.ReasonConfigDrift, says
					if noRestore {
						status, reason = "skipped", settingRestoreDisabled
					}
					if noRestore || changed {
						message = ""
					}
					if item.Status != status || item.Reason != reason || item.Message != message {
						t.Errorf("no restore %v: %+v", noRestore, item)
					}
				}
			})
		})
	}
}

// A person can have chosen the whole suite or one program of it. Each package that
// the catalogue names stands for LibreOffice: the transfer lists the app, not the
// package, and carries its preferences.
func TestCaptureKnowsEachPackageOfLibreOffice(t *testing.T) {
	parts := []string{"libreoffice", "libreoffice-core", "libreoffice-writer", "libreoffice-calc", "libreoffice-impress", "libreoffice-draw", "libreoffice-math", "libreoffice-base"}
	sources := map[string]linuxSources{}
	for _, name := range parts {
		sources["apt "+name], sources["rpm "+name] = linuxSources{apt: []string{name}}, linuxSources{rpm: []string{name}}
	}
	for _, name := range []string{"libreoffice-fresh", "libreoffice-still"} {
		sources["pacman "+name] = linuxSources{arch: []string{name}}
	}
	for label, source := range sources {
		t.Run(label, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", "")
			putHome(t, home, map[string]string{".config/libreoffice/4/user/registrymodifications.xcu": strings.Replace(string(configdoc.NewXCU()), "</oor:items>", libreOfficeItem+"\n</oor:items>", 1)})
			values, warnings, written := captureFromSources(t, source, home, CaptureFlags{})
			if !slices.Equal(values, []string{"apps.libreoffice/calc.enterDirection=2"}) || len(warnings) != 0 {
				t.Errorf("captured %v, warnings %+v", values, warnings)
			}
			var mf manifest.Manifest
			if err := json.Unmarshal(readCaptureManifestBytes(t, written), &mf); err != nil {
				t.Fatal(err)
			}
			if len(mf.Apps) != 1 || mf.Apps[0].ID != "libreoffice" || mf.Apps[0].Refs["linux"] != "org.libreoffice.LibreOffice" || len(mf.SourceInventory) != 0 {
				t.Errorf("listed %+v, inventory %v", mf.Apps, mf.SourceInventory)
			}
		})
	}
}
