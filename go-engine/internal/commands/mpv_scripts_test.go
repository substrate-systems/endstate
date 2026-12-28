// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

func TestMpvScriptsRoundTripOnWindows(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	catalog, _, err := modules.GetCatalogWithDiagnostics(repo)
	if err != nil {
		t.Fatal(err)
	}
	module := catalog["apps.mpv"]
	for i := range module.Capture.Files {
		module.Capture.Files[i].Source = placesOf(module.Capture.Files[i].Source)
	}
	for i := range module.Secrets.Files {
		module.Secrets.Files[i] = placesOf(module.Secrets.Files[i])
	}
	for i := range module.Restore {
		module.Restore[i].Target = placesOf(module.Restore[i].Target)
	}
	const scripts = "AppData/Roaming/mpv/scripts/"
	for name, files := range map[string]map[string]string{
		"script and plugin": {scripts + "fixture.lua": "-- fixture\n", scripts + "native.dll": "fixture DLL"},
		"only plugin":       {scripts + "native.dll": "fixture DLL"},
	} {
		t.Run(name, func(t *testing.T) {
			archive := filepath.Join(t.TempDir(), "capture.endstate")
			t.Run("capture", func(t *testing.T) {
				home := computerOf(t, "windows")
				putHome(t, home, files)
				putHome(t, home, map[string]string{
					scripts + "notes.txt":                       "program data",
					scripts + "sponsorblock_shared/private.lua": "excluded fixture directory",
					"AppData/Roaming/mpv/mpv.conf":              "volume=73\n",
				})
				setup := writeTempManifest(t, `{"version":1,"name":"fixture","apps":[]}`)
				_, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
					ManifestPath: setup, OutputPath: archive, OS: "windows", Modules: []*modules.Module{module},
				})
				if err != nil {
					t.Fatal(err)
				}
				var payload []string
				for _, name := range readSavedSetup(t, archive).Entries {
					if strings.HasPrefix(name, "configs/mpv/") {
						payload = append(payload, name)
					}
				}
				want := []string{"configs/mpv/scripts-windows/native.dll"}
				if _, present := files[scripts+"fixture.lua"]; present {
					want = append(want, "configs/mpv/scripts/fixture.lua")
				}
				slices.Sort(payload)
				slices.Sort(want)
				if !slices.Equal(payload, want) {
					t.Fatalf("capture: got %v, want %v", payload, want)
				}
			})
			if t.Failed() {
				return
			}
			home := computerOf(t, "windows")
			placeOnHostOS(t, "windows")
			t.Setenv("ENDSTATE_ROOT", t.TempDir())
			putHome(t, home, map[string]string{scripts + "existing.lua": "-- existing\n"})
			before := readTree(t, home)
			want := maps.Clone(before)
			maps.Copy(want, files)
			withMockDriver(&mockDriver{}, func() {
				if _, failure := RunApply(ApplyFlags{Manifest: archive, EnableRestore: true}); failure != nil {
					t.Fatalf("apply: %+v", failure)
				}
				if got := readTree(t, home); !maps.Equal(got, want) {
					t.Errorf("Windows files: got %v, want %v", got, want)
				}
				if _, failure := RunRevert(RevertFlags{}); failure != nil {
					t.Fatalf("revert: %+v", failure)
				}
				if got := readTree(t, home); !maps.Equal(got, before) {
					t.Errorf("reverted: got %v, want %v", got, before)
				}
			})
		})
	}
}
