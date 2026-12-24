// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// testdata/released-modules has the definitions of 2.35.5, 2.37.0 and 2.38.1, which are the
// same bytes in the three releases, of every module that saved a config set there.
const releasedModules = "testdata/released-modules"

var windowsPlace = regexp.MustCompile(`"%([A-Z]+)%[^"]*"`)

// releasedModule reads a module whose paths this system can open. The save and the
// catalogue name its definitions by the fingerprints of the file itself.
func releasedModule(t *testing.T, file string) (local, declared *modules.Module) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parse := func(data []byte) *modules.Module {
		module, err := modules.ParseAndValidateModuleJSON(data, file)
		if err != nil {
			t.Fatal(err)
		}
		return module
	}
	declared = parse(data)
	if runtime.GOOS == "windows" {
		return parse(data), declared
	}
	return parse(windowsPlace.ReplaceAllFunc(data, func(place []byte) []byte {
		name := windowsPlace.FindSubmatch(place)[1]
		return []byte(strings.Replace(strings.ReplaceAll(string(place), `\\`, "/"), "%"+string(name)+"%", "$"+string(name), 1))
	})), declared
}

// saveConfigSet makes a save of the files below AppData with the definitions of a module. It
// returns "" when the module has nothing to save.
func saveConfigSet(t *testing.T, local, declared *modules.Module, version string, files map[string]string) string {
	t.Helper()
	appData := filepath.Join(t.TempDir(), "AppData")
	writeTree(t, appData, files)
	t.Setenv("APPDATA", filepath.Join(appData, "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(appData, "Local"))

	packages := []modules.PackageEvidence{}
	app := `{"id":"app","refs":{"windows":"Vendor.App"}}`
	if refs := local.Matches.Winget; len(refs) > 0 {
		packages = append(packages, modules.PackageEvidence{AppID: "app", Backend: "winget", Platform: "windows", Ref: refs[0], Driver: "winget", RawVersion: version})
		app = strings.Replace(app, "Vendor.App", refs[0], 1)
	}
	instances, err := modules.DiscoverInstances(local, packages, modules.DiscoveryOptions{})
	if err != nil || len(instances) != 1 {
		t.Fatalf("instances %v, %v", instances, err)
	}
	folder := t.TempDir()
	request := bundle.CaptureBundleRequest{
		ManifestPath: writeTempManifest(t, `{ "version": 1, "name": "earlier", "apps": [`+app+`] }`),
		OutputPath:   filepath.Join(folder, "save.zip"), EndstateVersion: "2.38.1", OS: "windows",
	}
	fingerprints := []string{}
	for i := range local.Config.Sets {
		set := &local.Config.Sets[i]
		generation, err := modules.SelectGeneration(set, instances[0].Version)
		if err != nil {
			t.Fatal(err)
		}
		for j := range set.Generations {
			fingerprints = append(fingerprints, set.Generations[j].Fingerprint, declared.Config.Sets[i].Generations[j].Fingerprint)
		}
		request.GenerationPlans = append(request.GenerationPlans, bundle.ConfigSetCapturePlan{Module: local, Set: set, Generation: generation, Instance: instances[0]})
	}
	result, err := bundle.CreateCaptureBundle(request)
	if err != nil {
		t.Fatalf("CreateCaptureBundle: %v", err)
	}
	if len(result.ConfigCaptures) == 0 {
		return ""
	}
	for _, warning := range result.CaptureWarnings {
		t.Errorf("the save warns: %s", warning)
	}
	setup, err := bundle.ExtractBundle(request.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(setup)) })
	data, err := os.ReadFile(setup)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(setup, []byte(strings.NewReplacer(fingerprints...).Replace(string(data))), 0o600); err != nil {
		t.Fatal(err)
	}
	return setup
}

// A save of a config set brings back every file that it holds, whichever optional files the
// source computer had, with and without a filter. That holds for a save of the releases
// before and for one of today, except for what the catalogue leaves behind with a reason.
func TestASavedConfigSetBringsBackWhatItHolds(t *testing.T) {
	const (
		terminal = "Local/Packages/Microsoft.WindowsTerminal_8wekyb3d8bbwe/LocalState/"
		studio   = "Roaming/PreSonus/Studio One 7/"
		signIn   = "Endstate does not restore these settings any more, and this computer keeps its own. The file holds the accounts and the folders to sync, and can hold the password of a proxy server. Sign in to ownCloud here instead."
	)
	type definitions struct {
		module, version, now string            // now is the version on the computer that restores
		files                map[string]string // where the app has a file, and where the restore writes it
		dropped              []string          // files that a save leaves out
		said                 string            // why the set stays behind
	}
	for name, test := range map[string]struct {
		released, today definitions
	}{
		"windows terminal": {
			released: definitions{module: "windows-terminal", version: "1.22.0", files: map[string]string{terminal + "settings.json": ""}, dropped: []string{terminal + "state.json"}},
			today:    definitions{module: "windows-terminal", version: "1.22.0", files: map[string]string{terminal + "settings.json": ""}, dropped: []string{terminal + "state.json"}},
		},
		"studio one": {
			released: definitions{module: "studio-one", files: map[string]string{
				studio + "Studio One.settings": "", studio + "MusicDevices.settings": "", studio + "My.keyscheme": "", studio + "User Devices/Maker/pad.device": "",
				studio + "Presets/one.preset": "",
			}, dropped: []string{studio + "PluginBlacklist.settings"}},
			today: definitions{module: "studio-one", files: map[string]string{
				studio + "MusicDevices.settings": "", studio + "My.keyscheme": "", studio + "User Devices/Maker/pad.device": "",
			}, dropped: []string{studio + "Studio One.settings"}},
		},
		"owncloud": {
			released: definitions{module: "owncloud", version: "5.3.0", files: map[string]string{"Roaming/ownCloud/owncloud.cfg": ""}, said: signIn},
			today:    definitions{module: "owncloud", version: "5.3.0", files: map[string]string{"Roaming/ownCloud/sync-exclude.lst": ""}},
		},
		"owncloud before 2.5": {
			released: definitions{module: "owncloud", version: "2.4.0", files: map[string]string{"Local/ownCloud/owncloud.cfg": ""}, said: signIn},
			today:    definitions{module: "owncloud", version: "2.4.0", files: map[string]string{"Local/ownCloud/sync-exclude.lst": ""}},
		},
		"owncloud after 2.5": {
			released: definitions{module: "owncloud", version: "2.4.0", now: "5.3.0", files: map[string]string{"Local/ownCloud/owncloud.cfg": ""}, said: signIn},
			today:    definitions{module: "owncloud", version: "2.4.0", now: "5.3.0", files: map[string]string{"Local/ownCloud/sync-exclude.lst": "Roaming/ownCloud/sync-exclude.lst"}},
		},
	} {
		for release, saved := range map[string]definitions{"released": test.released, "today": test.today} {
			current := filepath.Join("..", "..", "..", "modules", "apps", saved.module, "module.jsonc")
			source := current
			if release == "released" {
				source = filepath.Join(releasedModules, saved.module+".jsonc")
			}
			all := slices.Sorted(maps.Keys(saved.files))
			held := map[string][]string{"all": all, "none": nil}
			for i, file := range all {
				held["only "+file] = []string{file}
				if len(all) > 2 {
					held["without "+file] = slices.Delete(slices.Clone(all), i, i+1)
				}
			}
			for having, files := range held {
				for _, filter := range []string{"", "apps." + saved.module} {
					t.Run(strings.Join([]string{name, release, having, "filter " + filter}, "/"), func(t *testing.T) {
						for _, name := range []string{"HOME", "USERPROFILE", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "ENDSTATE_ROOT", "ENDSTATE_STATE_ROOT"} {
							t.Setenv(name, t.TempDir())
						}
						had, want := map[string]string{}, map[string]string{}
						for _, file := range files {
							content := `{ "file": "` + file + `" }`
							if strings.HasSuffix(file, ".cfg") {
								content = "[General]\nfile=" + file
							}
							had[file] = content
							if target := saved.files[file]; target != "" {
								file = target
							}
							if saved.said == "" {
								want[file] = content
							}
						}
						for _, file := range saved.dropped {
							had[file] = "{}"
						}
						local, declared := releasedModule(t, source)
						setup := saveConfigSet(t, local, declared, saved.version, had)
						if setup == "" {
							if len(files) != 0 {
								t.Fatalf("nothing of %v was saved", files)
							}
							return
						}
						if len(files) == 0 {
							t.Fatal("a save without a file of the set holds the set")
						}

						// The computer that restores has the app and none of the files.
						appData := filepath.Join(t.TempDir(), "AppData")
						t.Setenv("APPDATA", filepath.Join(appData, "Roaming"))
						t.Setenv("LOCALAPPDATA", filepath.Join(appData, "Local"))
						for _, folder := range []string{studio, "Local"} {
							if err := os.MkdirAll(filepath.Join(appData, filepath.FromSlash(folder)), 0o700); err != nil {
								t.Fatal(err)
							}
						}
						module, shipped := releasedModule(t, current)
						for i := range module.Config.Sets {
							for j := range module.Config.Sets[i].Generations {
								generation, original := &module.Config.Sets[i].Generations[j], shipped.Config.Sets[i].Generations[j]
								generation.Fingerprint, generation.AcceptsSourceFingerprints = original.Fingerprint, original.AcceptsSourceFingerprints
							}
						}
						catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
						if err != nil {
							t.Fatal(err)
						}
						module.Former = catalog[module.ID].Former
						installConfigRestoreCommandCatalog(t, module, t.TempDir())
						computer := &mockDriver{}
						if refs := module.Matches.Winget; len(refs) > 0 {
							version := saved.now
							if version == "" {
								version = saved.version
							}
							computer.installed, computer.versions = map[string]bool{refs[0]: true}, map[string]string{refs[0]: version}
						}
						withMockDriver(computer, func() {
							result, envErr := RunApply(ApplyFlags{Manifest: setup, EnableRestore: true, RestoreFilter: filter})
							if envErr != nil {
								t.Fatalf("RunApply: %+v", envErr)
							}
							got := readTree(t, appData)
							if !maps.Equal(got, want) {
								t.Errorf("wrote %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
							}
							for _, set := range result.(*ApplyResult).ConfigResolutions {
								if saved.said != "" && set.Message == saved.said {
									continue
								}
								if saved.said != "" || set.Status != "restored" {
									t.Errorf("%s %s: %s", set.ConfigSetID, set.Status, set.Message)
								}
							}
							if len(result.(*ApplyResult).ConfigResolutions) != 1 {
								t.Errorf("%d config sets, want 1", len(result.(*ApplyResult).ConfigResolutions))
							}
						})
					})
				}
			}
		}
	}
}
