// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/realizer"
)

// captureWindows captures a Windows desktop with packages from winget and with
// listed, each a name or "name|publisher", in its list of installed software. known says whether winget told which
// of these entries belong to its packages. It gives the preferences as
// "module/id=value" and the warnings of modules.
func captureWindows(t *testing.T, packages []driver.InstalledPackage, listed []string, known bool, files map[string]string, flags CaptureFlags) ([]string, []CommandWarning) {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ENDSTATE_ROOT", repo)
	putHome(t, home, files)
	oldRoot, oldGOOS, oldPackages, oldList, oldRealizer := resolveRepoRootFn, captureGOOSFn, enumerateCapturePackagesFn, readARPInventoryFn, newRealizerFn
	defer func() {
		resolveRepoRootFn, captureGOOSFn, enumerateCapturePackagesFn, readARPInventoryFn, newRealizerFn = oldRoot, oldGOOS, oldPackages, oldList, oldRealizer
	}()
	resolveRepoRootFn = func() string { return repo }
	captureGOOSFn = func() string { return "windows" }
	newRealizerFn = func() (realizer.Realizer, error) { return nil, ErrNoRealizer }
	enumerateCapturePackagesFn = func(CaptureFlags) (found []enumeratedCapturePackage, _ []CommandWarning, _ *envelope.Error) {
		for _, p := range packages {
			p.InventoryRelationshipKnown = known
			found = append(found, enumeratedCapturePackage{Driver: "winget", Package: p})
		}
		return found, nil, nil
	}
	readARPInventoryFn = func() (entries []arp.Entry) {
		for _, name := range listed {
			name, publisher, _ := strings.Cut(name, "|")
			publisher, key, _ := strings.Cut(publisher, "|")
			entries = append(entries, arp.Entry{Key: cmp.Or(key, name+"_is1"), DisplayName: name, Publisher: cmp.Or(publisher, "Example")})
		}
		return entries
	}
	flags.Out = filepath.Join(t.TempDir(), "captured.jsonc")
	raw, e := RunCapture(flags)
	if e != nil {
		t.Fatalf("capture: %+v", e)
	}
	result := raw.(*CaptureResult)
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
	return values, slices.DeleteFunc(slices.Clone(result.Warnings), func(w CommandWarning) bool { return w.ModuleID == "" })
}

// An app that was installed from its own download can be in Windows' list of installed software
// without a package identity. Its preferences are read like those of a package. The rest of the list
// says nothing.
func TestWindowsCaptureReadsAnAppWithoutAPackage(t *testing.T) {
	files := map[string]string{
		"AppData/Roaming/Cursor/User/settings.json": `{"editor.tabSize": 3, "editor.wordWrap": "on"}`,
		"AppData/Roaming/Code/User/settings.json":   `{"editor.tabSize": 3}`,
	}
	code := driver.InstalledPackage{Ref: "Microsoft.VisualStudioCode", DisplayName: "Microsoft Visual Studio Code (User)", Version: "1.99.0"}
	listed := []string{"Cursor (User)|Anysphere", "Example Tool"}
	of := []string{"apps.vscode/editor.tabSize=3", "apps.cursor/editor.tabSize=3", `apps.cursor/editor.wordWrap="on"`}
	for label, state := range map[string]struct {
		known bool
		flags CaptureFlags
		want  []string
	}{
		"winget says which entries are its packages": {known: true, want: of},
		"winget does not say it":                     {want: of},
		"only another app":                           {flags: CaptureFlags{Only: "microsoft-visualstudiocode"}, want: of[:1]},
	} {
		t.Run(label, func(t *testing.T) {
			names := listed
			if !state.known {
				names = append(slices.Clone(listed), code.DisplayName) // the package's own entry
			}
			values, warnings := captureWindows(t, []driver.InstalledPackage{code}, names, state.known, files, state.flags)
			slices.Sort(values)
			if want := slices.Sorted(slices.Values(state.want)); !slices.Equal(values, want) {
				t.Errorf("captured %v, want %v", values, want)
			}
			if len(warnings) != 0 {
				t.Errorf("warnings %+v", warnings)
			}
		})
	}
	t.Run("another publisher, which the maker can have now", func(t *testing.T) {
		if values, warnings := captureWindows(t, []driver.InstalledPackage{code}, []string{"Cursor (User)|Other Ltd"}, true, files, CaptureFlags{}); len(values) != len(of) || len(warnings) != 0 {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
	})
	t.Run("a program of a store", func(t *testing.T) {
		if values, warnings := captureWindows(t, []driver.InstalledPackage{code}, []string{"Cursor (User)|Anysphere|Steam App 7"}, true, files, CaptureFlags{}); len(values) != 1 || len(warnings) != 0 {
			t.Errorf("captured %v, warnings %+v", values, warnings)
		}
	})
	t.Run("only another app", func(t *testing.T) {
		_, warnings := captureWindows(t, []driver.InstalledPackage{code}, listed, false, files, CaptureFlags{Only: "microsoft-visualstudiocode"})
		if len(warnings) != 0 {
			t.Errorf("warnings %+v", warnings)
		}
	})
}

// OBS reads its preferences from user.ini since version 31. An older one that a
// newer one ran before leaves a user.ini that it does not read.
func TestWindowsCaptureAsksForTheInstalledVersionOfOBS(t *testing.T) {
	files := map[string]string{"AppData/Roaming/obs-studio/user.ini": "[BasicWindow]\nSysTrayEnabled=true\n"}
	for version, reads := range map[string]bool{"30.2.3": false, "31.0.0": true} {
		t.Run(version, func(t *testing.T) {
			values, warnings := captureWindows(t, []driver.InstalledPackage{{Ref: "OBSProject.OBSStudio", DisplayName: "OBS Studio", Version: version}}, nil, true, files, CaptureFlags{})
			if reads {
				if !slices.Equal(values, []string{"apps.obs-studio/tray.show=true"}) || len(warnings) != 0 {
					t.Errorf("captured %v, warnings %+v", values, warnings)
				}
				return
			}
			if len(values) != 0 || len(warnings) != 1 || warnings[0].Code != "app_version_unsupported" ||
				!strings.Contains(warnings[0].Message, "OBS Studio 30.2.3 is installed") || !strings.HasSuffix(warnings[0].Message, "Update OBS Studio, then capture again.") {
				t.Errorf("captured %v, warnings %+v", values, warnings)
			}
		})
	}
}

// wingetDriver is a mockDriver under the name that modules know.
type wingetDriver struct{ *mockDriver }

func (wingetDriver) Name() string { return "winget" }

// On Windows too, a run writes user.ini only for an OBS that reads it. An OBS
// that this run installs is new enough.
func TestWindowsApplyAsksForTheInstalledVersionOfOBS(t *testing.T) {
	withShippedCatalog(t)
	for version, writes := range map[string]bool{"30.2.3": false, "31.0.0": true, "": true} {
		t.Run("version "+version, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			placeOnHostOS(t, "windows")
			mf := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows",
			"apps":[{"id":"obs","refs":{"windows":"OBSProject.OBSStudio"}}],
			"settings":[{"appId":"obs","moduleId":"apps.obs-studio","sourceOs":"windows","id":"tray.show","value":false}]}`)
			winget := &mockDriver{installed: map[string]bool{}, versions: map[string]string{}}
			if version != "" {
				winget.installed["OBSProject.OBSStudio"], winget.versions["OBSProject.OBSStudio"] = true, version
			}
			withMockDriver(winget, func() {
				newDriverFn = func() (driver.Driver, error) { return wingetDriver{winget}, nil }
				raw, e := RunPlan(PlanFlags{Manifest: mf})
				if e != nil {
					t.Fatal(e)
				}
				planned := raw.(*PlanResult).Settings
				raw, e = RunApply(ApplyFlags{Manifest: mf, EnableRestore: true})
				if e != nil {
					t.Fatal(e)
				}
				applied := raw.(*ApplyResult)
				data, err := os.ReadFile(filepath.Join(home, "AppData/Roaming/obs-studio/user.ini"))
				if len(planned) != 1 || len(applied.Settings) != 1 {
					t.Fatalf("plan %+v, apply %+v", planned, applied.Settings)
				}
				if writes {
					if err != nil || string(data) != "[BasicWindow]\nSysTrayEnabled=false\n" || applied.Settings[0].Status != "applied" || planned[0].Status != "drift" || len(applied.Warnings) != 0 {
						t.Errorf("wrote %q (%v), plan %+v, apply %+v, warnings %+v", data, err, planned, applied.Settings, applied.Warnings)
					}
					return
				}
				if err == nil || applied.Settings[0].Reason != "app_version_unsupported" || planned[0].Reason != "app_version_unsupported" || len(applied.Warnings) != 1 ||
					!strings.HasSuffix(applied.Warnings[0].Message, "so they are not written. Update OBS Studio, then apply again.") {
					t.Errorf("wrote %q, plan %+v, apply %+v, warnings %+v", data, planned, applied.Settings, applied.Warnings)
				}
			})
		})
	}
}
