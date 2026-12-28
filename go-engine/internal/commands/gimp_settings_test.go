// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/flatpak"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/planner"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

func TestGimpPaletteFromWindowsWaitsForItsFlatpakProfile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux Flatpak profile and command path")
	}
	const id = "apps.gimp-3"
	const ref = "org.gimp.GIMP"
	const palette = "GIMP Palette\nName: Example\nColumns: 1\n30 60 90 Example color\n"
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", "gimp-3", "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	module, err := modules.ParseModuleJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	windows := modules.ProjectModuleForPlatform(module, "windows")

	source := validationContextFor(t, id, validationmode.Inventory{
		AppID: "gimp-3", Driver: "winget", Ref: "GIMP.GIMP.3", DisplayName: "GIMP 3", Version: "3.2", InitialState: "present",
	})
	roaming, _ := source.VirtualRoot("APPDATA")
	putHome(t, roaming, map[string]string{
		"GIMP/3.2/palettes/example.gpl":       palette,
		"GIMP/3.2/palettes/private.txt":       "excluded fixture",
		"GIMP/3.2/plug-in-settings/a.last":    "excluded fixture",
		"GIMP/3.2/palettes/Soft 50%.gpl":      palette,
		"GIMP/3.2/palettes/Cost $5.gpl":       palette,
		"GIMP/3.2/palettes/50% Grey/cool.gpl": palette,
	})
	manifestPath := validationCommandManifestPath(t, source, "windows.json")
	setup := `{"version":1,"name":"fixture","captureOs":"windows","apps":[{"id":"gimp-3","refs":{"windows":"GIMP.GIMP.3"}}]}`
	if err := os.WriteFile(manifestPath, []byte(setup), 0600); err != nil {
		t.Fatal(err)
	}
	planned := planCaptureConfigWithValidation(map[string]*modules.Module{id: windows}, nil, nil, source, captureSelection{})
	if len(planned.GenerationPlans) != 2 {
		t.Fatalf("Windows capture planning: %+v", planned.PreplanningDiagnostics)
	}
	archive := validationCommandManifestPath(t, source, "source.endstate")
	captured, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: manifestPath, OutputPath: archive, OS: "windows",
		Modules: planned.Modules, GenerationPlans: planned.GenerationPlans, ValidationContext: source,
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings := strings.Join(captured.CaptureWarnings, "\n")
	if !strings.Contains(warnings, "Soft 50%.gpl") || !strings.Contains(warnings, "Cost $5.gpl") ||
		!strings.Contains(warnings, "50% Grey") {
		t.Fatalf("capture did not name the excluded palette files: %v", captured.CaptureWarnings)
	}
	t.Setenv(validationmode.TestModeEnvironment, "")
	extracted, err := bundle.ExtractBundle(archive)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(extracted)) })
	saved, err := manifest.LoadManifest(extracted)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.ConfigCaptures) != 1 || saved.ConfigCaptures[0].ConfigSetID != "palettes" || len(saved.ConfigCaptures[0].PayloadManifest) != 1 {
		t.Fatalf("saved configuration: %+v", saved.ConfigCaptures)
	}

	catalog := map[string]*modules.Module{id: module}
	home := (linuxHost{catalog: catalog}).use(t)
	flatpakBackend := &profileFlatpak{
		fakeBrewDriver: fakeBrewDriver{installed: map[string]bool{ref: true}},
		launcher:       packagedProfileLauncher(t, ref),
		installed:      []flatpak.ConfigInstallation{{Ref: ref + "/x86_64/stable", Version: "3.2.8", Scope: "user"}},
		accessible:     true,
	}
	newFlatpakDriverFn = func() (driver.Driver, error) { return flatpakBackend, nil }
	expectSkippedCapture := func(t *testing.T, code, reason, detail string) {
		t.Helper()
		planning := planCaptureConfigWithValidation(modules.FilterCatalogForPlatform(catalog, "linux"),
			nil, nil, nil, captureSelection{moduleIDs: []string{id}})
		rows := planning.PreplanningDiagnostics
		if len(planning.GenerationPlans) != 0 || len(rows) != 1 ||
			rows[0].Status != bundle.CaptureBundleStatusSkipped || rows[0].Code != code || !rows[0].Unread ||
			!strings.Contains(rows[0].Detail, detail) {
			t.Fatalf("unqualified release diagnostics: %+v", rows)
		}
		if got := captureModuleReason(CaptureConfigStatusSkipped, "", rows); got != reason {
			t.Fatalf("unqualified release reason: %q, want %q", got, reason)
		}
	}
	for _, tt := range []struct {
		name      string
		installed []flatpak.ConfigInstallation
		code      string
		reason    string
		detail    string
	}{
		{
			name:      "unsupported installed version",
			installed: []flatpak.ConfigInstallation{{Ref: ref + "/x86_64/stable", Version: "3.4.0", Scope: "user"}},
			code:      CapturePlanningUnknownGeneration,
			reason:    bundle.CaptureReasonVersionNotSupported,
			detail:    "no supported profile",
		},
		{
			name: "competing installed branches",
			installed: []flatpak.ConfigInstallation{
				{Ref: ref + "/x86_64/stable", Version: "3.2.8", Scope: "user"},
				{Ref: ref + "/x86_64/beta", Version: "3.2.9", Scope: "user"},
			},
			code:   CapturePlanningTwoCopies,
			reason: bundle.CaptureReasonTwoCopies,
			detail: "more than one installed branch or copy",
		},
	} {
		t.Run("capture skips "+tt.name, func(t *testing.T) {
			prior := flatpakBackend.installed
			flatpakBackend.installed = tt.installed
			defer func() { flatpakBackend.installed = prior }()
			expectSkippedCapture(t, tt.code, tt.reason, tt.detail)
		})
	}
	t.Run("capture skips unsupported package origin", func(t *testing.T) {
		flatpakBackend.launcherErr = flatpak.ErrProfileOriginUnsupported
		defer func() { flatpakBackend.launcherErr = nil }()
		expectSkippedCapture(t, CapturePlanningProfileUnsupported, bundle.CaptureReasonBuildNotSupported, "verified Flathub remote")
	})
	t.Run("capture reports a failed question to Flatpak", func(t *testing.T) {
		flatpakBackend.launcherErr = errors.New("Flatpak could not identify the origin of the installed build")
		defer func() { flatpakBackend.launcherErr = nil }()
		rows := planCaptureConfigWithValidation(modules.FilterCatalogForPlatform(catalog, "linux"),
			nil, nil, nil, captureSelection{moduleIDs: []string{id}}).PreplanningDiagnostics
		if len(rows) != 1 || rows[0].Status != bundle.CaptureBundleStatusFailed || rows[0].Code != CapturePlanningDiscoveryFailed {
			t.Fatalf("a failed query was no failure: %+v", rows)
		}
	})
	loader := loadConfigRestoreCatalogFn
	t.Cleanup(func() { loadConfigRestoreCatalogFn = loader })
	loadConfigRestoreCatalogFn = func(string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
		return modules.FilterCatalogForPlatform(catalog, "linux"), nil, nil
	}

	const old = "settings/GIMP/3.0/"
	const target = "settings/GIMP/3.2/"
	putHome(t, home, map[string]string{old + "gimprc": "old profile", old + "palettes/example.gpl": "old palette"})
	before := readTree(t, home)
	restore := func(targets ...string) planner.ConfigResolution {
		t.Helper()
		result, failure := RunRestore(RestoreFlags{Manifest: archive, EnableRestore: true, RestoreTargets: targets})
		if failure != nil {
			t.Fatalf("restore: %+v", failure)
		}
		data := result.(*RestoreData)
		if data.ConfigResultFields == nil {
			t.Fatalf("restore dropped the captured configuration: %+v", data)
		}
		rows := data.ConfigResolutions
		if len(rows) != 1 {
			t.Fatalf("restore resolutions: %+v", rows)
		}
		return rows[0]
	}
	apply := func(dryRun bool) planner.ConfigResolution {
		t.Helper()
		result, failure := RunApply(ApplyFlags{Manifest: archive, EnableRestore: true, DryRun: dryRun})
		if failure != nil {
			t.Fatalf("apply (preview=%v): %+v", dryRun, failure)
		}
		data := result.(*ApplyResult)
		if data.ConfigResultFields == nil || len(data.ConfigResolutions) != 1 {
			t.Fatalf("apply dropped the captured configuration: %+v", data)
		}
		return data.ConfigResolutions[0]
	}
	if row := apply(true); row.Reason == nil || *row.Reason != planner.ReasonFirstStartNeeded {
		t.Fatalf("preview before first launch: %+v", row)
	}
	if row := restore(); row.Reason == nil || *row.Reason != planner.ReasonFirstStartNeeded {
		t.Fatalf("before first launch: %+v", row)
	}
	stale := modules.StableInstanceID(id, "profiles", "path:"+filepath.Join(home, filepath.FromSlash(old)))
	if row := restore(saved.ConfigCaptures[0].CaptureID + "=" + stale); row.Reason == nil || *row.Reason != planner.ReasonMappedTargetNotDetected {
		t.Fatalf("explicit old profile: %+v", row)
	}
	if got := readTree(t, home); !maps.Equal(got, before) {
		t.Fatalf("restore changed an old profile or created a new one: %v", got)
	}
	putHome(t, home, map[string]string{
		target + "gimprc":               "active profile",
		target + "palettes/example.gpl": "original palette",
		target + "palettes/own.gpl":     "keep this palette",
	})
	before = readTree(t, home)
	t.Run("redirected desktop launcher", func(t *testing.T) {
		dataHome := t.TempDir()
		t.Setenv("XDG_DATA_HOME", dataHome)
		putHome(t, dataHome, map[string]string{
			"applications/" + ref + ".desktop": "[Desktop Entry]\nType=Application\nExec=flatpak run --env=GIMP3_DIRECTORY=other " + ref + "\n",
		})
		expectSkippedCapture(t, CapturePlanningProfileUnsupported, bundle.CaptureReasonBuildNotSupported, "launcher differs")
		if row := restore(); row.Reason == nil || *row.Reason != planner.ReasonTargetDetectionFailed {
			t.Fatalf("redirected profile: %+v", row)
		}
		if got := readTree(t, home); !maps.Equal(got, before) {
			t.Fatalf("redirected launch changed the old profile: %v", got)
		}
	})
	if row := apply(true); row.Status != planner.StatusPlanned || row.MappingID != "windows-palettes" {
		t.Fatalf("preview after first launch: %+v", row)
	}
	if got := readTree(t, home); !maps.Equal(got, before) {
		t.Fatalf("preview changed the profile: %v", got)
	}
	if row := apply(false); row.Status != planner.StatusRestored || row.MappingID != "windows-palettes" {
		t.Fatalf("after first launch: %+v", row)
	}
	after := maps.Clone(before)
	after[target+"palettes/example.gpl"] = palette
	if got := readTree(t, home); !maps.Equal(got, after) {
		t.Fatalf("restored profile: %v; want %v", got, after)
	}
	if _, failure := RunRevert(RevertFlags{}); failure != nil {
		t.Fatalf("revert: %+v", failure)
	}
	if got := readTree(t, home); !maps.Equal(got, before) {
		t.Fatalf("reverted profile: %v; want %v", got, before)
	}
}
