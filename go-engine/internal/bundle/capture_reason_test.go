// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// fakeRegistry lets a module's registry entries be captured on every system.
// answer returns the value of a name, or an error for one that is unreadable.
func fakeRegistry(t *testing.T, answer func(valueName string) (data string, found bool, err error)) {
	t.Helper()
	host, read, export := registryHostOS, readRegistryNamedValue, runRegistryExport
	t.Cleanup(func() { registryHostOS, readRegistryNamedValue, runRegistryExport = host, read, export })
	registryHostOS = "windows"
	readRegistryNamedValue = func(_, valueName string) (string, string, bool, error) {
		data, found, err := answer(valueName)
		return "REG_SZ", data, found, err
	}
	runRegistryExport = func(string, string) error { return errors.New("exit status 1") }
}

func captureResults(t *testing.T, mods ...*modules.Module) map[string]LegacyModuleCaptureResult {
	t.Helper()
	results, _ := captureResultsAndUnread(t, "", mods...)
	return results
}

// captureResultsAndUnread also gives what the save of a computer says about settings that were not read.
func captureResultsAndUnread(t *testing.T, computer string, mods ...*modules.Module) (map[string]LegacyModuleCaptureResult, []string) {
	t.Helper()
	request := testCaptureBundleRequest(t, t.TempDir(), mods, nil)
	writeCaptureFile(t, request.ManifestPath, []byte(`{"version":1,"name":"capture","apps":[],"computerId":"`+computer+`"}`))
	result, err := CreateCaptureBundle(request)
	if err != nil {
		t.Fatal(err)
	}
	save, err := manifest.LoadManifestOrBundle(request.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]LegacyModuleCaptureResult{}
	for _, module := range result.LegacyModules {
		results[module.ModuleID] = module
	}
	return results, save.UnreadSettings
}

func registryModule(id string, optional bool, names ...string) *modules.Module {
	mod := &modules.Module{ID: id, DisplayName: "Example", Capture: &modules.CaptureDef{}}
	for _, name := range names {
		mod.Capture.RegistryValues = append(mod.Capture.RegistryValues, modules.CaptureRegistryValue{Key: `HKCU\Software\Example`, ValueName: name, Optional: optional})
	}
	return mod
}

func restoreValues(mod *modules.Module, names ...string) *modules.Module {
	for _, name := range names {
		mod.Restore = append(mod.Restore, modules.RestoreDef{Type: "registry-set", Key: `HKCU\Software\Example`, ValueName: name})
	}
	return mod
}

// A value that is not set on the old computer is not lost. The save says nothing about it, and
// has nothing to restore for it.
func TestAValueThatIsNotSetIsNoWarning(t *testing.T) {
	fakeRegistry(t, func(name string) (string, bool, error) {
		if name == "Locked" {
			return "", false, errors.New("access is denied")
		}
		return "on", name == "Set", nil
	})
	names := []string{"Set", "Absent", "Locked"}
	some := restoreValues(registryModule("apps.example-some", true, names...), names...)
	none := restoreValues(registryModule("apps.example-none", true, "Absent"), "Absent")
	request := testCaptureBundleRequest(t, t.TempDir(), []*modules.Module{some, none}, nil)
	result, err := CreateCaptureBundle(request)
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range result.LegacyModules {
		warnings, want := strings.Join(module.Warnings, "\n"), ""
		if module.ModuleID == some.ID {
			want = "Locked (Example) could not be read on this PC, so restore leaves it unchanged."
		}
		if warnings != want {
			t.Errorf("%s warns %q, want %q", module.ModuleID, warnings, want)
		}
	}
	save, err := manifest.LoadManifestOrBundle(request.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(save.Restore) != 1 || save.Restore[0].ValueName != "Set" {
		t.Errorf("the save restores %+v, want only the value that is set", save.Restore)
	}
}

func TestCaptureNamesWhyRegistrySettingsWereNotSaved(t *testing.T) {
	fakeRegistry(t, func(name string) (string, bool, error) {
		switch name {
		case "Locked":
			return "", false, errors.New("access is denied")
		case "Absent":
			return "", false, nil
		}
		return "on", true, nil
	})
	dir := t.TempDir()
	part := testLegacyCaptureModule(t, dir, "apps.example-part", "part")
	part.Capture.RegistryValues = registryModule("", true, "Locked").Capture.RegistryValues
	private := testLegacyCaptureModule(t, dir, "apps.example-private", "private")
	private.Capture.RegistryValues = registryModule("", true, "Theme").Capture.RegistryValues
	private.Secrets = &modules.SecretsDef{RegistryKeys: []string{`HKCU\Software\Example`}}
	export := &modules.Module{ID: "apps.example-export", Capture: &modules.CaptureDef{RegistryKeys: []modules.CaptureRegistryKey{{Key: `HKCU\Software\Example`, Dest: "apps/example-export/keys.reg"}}}}

	mods := []*modules.Module{part, private, export,
		registryModule("apps.example-locked", false, "Locked"),
		registryModule("apps.example-gone", false, "Absent"),
		registryModule("apps.example-unset", true, "Absent")}
	results, unread := captureResultsAndUnread(t, "0123456789abcdef0123456789abcdef", mods...)
	if want := []string{"apps.example-export", "apps.example-gone", "apps.example-locked", "apps.example-part"}; !slices.Equal(unread, want) {
		t.Errorf("unreadSettings = %q, want %q", unread, want)
	}
	if _, unread := captureResultsAndUnread(t, "", mods...); unread != nil {
		t.Errorf("a file for others names %q", unread)
	}
	for id, want := range map[string][2]string{
		"apps.example-part":    {LegacyCaptureStatusCaptured, CaptureReasonNotReadable},
		"apps.example-private": {LegacyCaptureStatusCaptured, CaptureReasonWithheld},
		"apps.example-export":  {LegacyCaptureStatusFailed, CaptureReasonNotReadable},
		"apps.example-locked":  {LegacyCaptureStatusFailed, CaptureReasonNotReadable},
		"apps.example-gone":    {LegacyCaptureStatusFailed, CaptureReasonRequiredFileMissing},
		"apps.example-unset":   {LegacyCaptureStatusSkipped, CaptureReasonNotFound},
	} {
		if got := results[id]; got.Status != want[0] || got.Reason != want[1] {
			t.Errorf("%s: status %q reason %q, want %v", id, got.Status, got.Reason, want)
		}
	}
}

func TestSavedRegistryValuesAreByHandOnlyWithoutTheirEntries(t *testing.T) {
	fakeRegistry(t, func(string) (string, bool, error) { return "on", true, nil })
	results := captureResults(t,
		restoreValues(registryModule("apps.example-first", true, "Theme", "Size"), "Theme", "Size"),
		registryModule("apps.example-second", true, "Theme2"),
		restoreValues(registryModule("apps.example-third", true, "Color", "Shape"), "Color"))
	if got := results["apps.example-first"].ByHand; got != nil {
		t.Errorf("values with entries are by hand: %v", got)
	}
	for _, short := range []string{"example-second", "example-third"} {
		if got := results["apps."+short].ByHand; !slices.Equal(got, []string{"configs/" + short + "/registry-values.json"}) {
			t.Errorf("%s: byHand = %v", short, got)
		}
	}
}

func TestShippedWindowsSettingsAreNeverByHand(t *testing.T) {
	fakeRegistry(t, func(string) (string, bool, error) { return "1", true, nil })
	root := filepath.Join("..", "..", "..", "modules", "windows-settings")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var mods []*modules.Module
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(root, entry.Name(), "module.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		mod, err := modules.ParseModuleJSON(data)
		if err != nil {
			t.Fatal(err)
		}
		mods = append(mods, mod)
	}
	results := captureResults(t, mods...)
	if len(mods) != 8 || len(results) != 8 {
		t.Fatalf("read %d Windows settings modules, saved %d, want 8", len(mods), len(results))
	}
	for id, got := range results {
		if got.Status != LegacyCaptureStatusCaptured || got.ByHand != nil || !strings.HasSuffix(got.Paths[0], registryValuesFile) {
			t.Errorf("%s: %+v", id, got)
		}
	}
}
