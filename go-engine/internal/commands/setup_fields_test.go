// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

type fieldClass int

const (
	_            fieldClass = iota // a field without a class fails the test
	fileOfSave                     // it names a file or folder that the engine takes from the archive of a save
	noFileOfSave                   // it names none that the engine takes from there
)

// setupFields has each text of a setup, as textFields names it.
var setupFields = map[string]fieldClass{
	"captureOs":                                  noFileOfSave,
	"version":                                    noFileOfSave,
	"name":                                       noFileOfSave,
	"captured":                                   noFileOfSave,
	"apps[].id":                                  noFileOfSave,
	"apps[].refs{key}":                           noFileOfSave,
	"apps[].refs{}":                              noFileOfSave,
	"apps[].driver":                              noFileOfSave,
	"apps[].source":                              noFileOfSave,
	"apps[].version":                             noFileOfSave,
	"apps[].manual.verifyPath":                   noFileOfSave,
	"apps[].manual.launch":                       noFileOfSave,
	"apps[].manual.instructions":                 noFileOfSave,
	"apps[].manual.fallback":                     noFileOfSave,
	"apps[].manual.from.sha256":                  noFileOfSave,
	"apps[].manual.from.program":                 noFileOfSave,
	"apps[].download.url":                        noFileOfSave,
	"apps[].download.sha256":                     noFileOfSave,
	"apps[].download.kind":                       noFileOfSave,
	"apps[].download.version":                    noFileOfSave,
	"apps[].download.program":                    noFileOfSave,
	"apps[].download.signer":                     noFileOfSave,
	"apps[].displayName":                         noFileOfSave,
	"apps[].fingerprint.key":                     noFileOfSave,
	"apps[].fingerprint.publisher":               noFileOfSave,
	"apps[].fingerprint.version":                 noFileOfSave,
	"apps[].seenVersion":                         noFileOfSave,
	"apps[].seenSource":                          noFileOfSave,
	"apps[].equivalents{key}":                    noFileOfSave,
	"apps[].equivalents{}[]":                     noFileOfSave,
	"includes[]":                                 fileOfSave,
	"restore[].type":                             noFileOfSave,
	"restore[].source":                           fileOfSave,
	"restore[].target":                           noFileOfSave,
	"restore[].pattern":                          noFileOfSave,
	"restore[].reason":                           noFileOfSave,
	"restore[].exclude[]":                        noFileOfSave,
	"restore[].fromModule":                       noFileOfSave,
	"restore[].legacyCaptureId":                  noFileOfSave,
	"restore[].key":                              noFileOfSave,
	"restore[].valueName":                        noFileOfSave,
	"restore[].valueType":                        noFileOfSave,
	"restore[].data":                             noFileOfSave,
	"verify[].type":                              noFileOfSave,
	"verify[].command":                           noFileOfSave,
	"verify[].path":                              noFileOfSave,
	"verify[].valueName":                         noFileOfSave,
	"verify[].valueType":                         noFileOfSave,
	"verify[].data":                              noFileOfSave,
	"verify[].fromModule":                        noFileOfSave,
	"configModules[]":                            noFileOfSave,
	"exclude[]":                                  noFileOfSave,
	"excludeConfigs[]":                           noFileOfSave,
	"configCaptures[].captureId":                 noFileOfSave,
	"configCaptures[].moduleId":                  noFileOfSave,
	"configCaptures[].configSetId":               noFileOfSave,
	"configCaptures[].sourcePlatform":            noFileOfSave,
	"configCaptures[].sourceInstance.id":         noFileOfSave,
	"configCaptures[].sourceInstance.detectorId": noFileOfSave,
	"configCaptures[].sourceInstance.rawVersion": noFileOfSave,
	"configCaptures[].sourceInstance.normalizedVersion": noFileOfSave,
	"configCaptures[].sourceInstance.evidence.type":     noFileOfSave,
	"configCaptures[].sourceInstance.evidence.appId":    noFileOfSave,
	"configCaptures[].sourceInstance.evidence.backend":  noFileOfSave,
	"configCaptures[].sourceInstance.evidence.platform": noFileOfSave,
	"configCaptures[].sourceInstance.evidence.ref":      noFileOfSave,
	"configCaptures[].sourceInstance.evidence.driver":   noFileOfSave,
	"configCaptures[].sourceGeneration":                 noFileOfSave,
	"configCaptures[].sourceGenerationFingerprint":      noFileOfSave,
	"configCaptures[].captureModule.contentHash":        noFileOfSave,
	"configCaptures[].captureModule.snapshotPath":       fileOfSave,
	"configCaptures[].payloadRoot":                      fileOfSave,
	"configCaptures[].payloadManifest[].relativePath":   fileOfSave,
	"configCaptures[].payloadManifest[].sha256":         noFileOfSave,
	"legacyConfigLanes[].captureId":                     noFileOfSave,
	"legacyConfigLanes[].moduleId":                      noFileOfSave,
	"legacyConfigLanes[].payloadRoot":                   fileOfSave,
	"homeManager.flake":                                 noFileOfSave,
	"homeManager.config":                                fileOfSave,
	"homeManager.settings.git.userName":                 noFileOfSave,
	"homeManager.settings.git.userEmail":                noFileOfSave,
	"homeManager.settings.git.defaultBranch":            noFileOfSave,
	"homeManager.settings.shell.aliases{key}":           noFileOfSave,
	"homeManager.settings.shell.aliases{}":              noFileOfSave,
	"homeManager.settings.shell.sessionVariables{key}":  noFileOfSave,
	"homeManager.settings.shell.sessionVariables{}":     noFileOfSave,
	"homeManager.settings.bat.config{key}":              noFileOfSave,
	"homeManager.settings.bat.config{}":                 noFileOfSave,
	"homeManager.settings.tmux.extraConfig":             noFileOfSave,
	"homeManager.settings.ssh.extraConfig":              noFileOfSave,
	"homeManager.settings.eza.extraOptions[]":           noFileOfSave,
	"homeManager.settings.gh.settings{key}":             noFileOfSave,
	"homeManager.settings.gh.settings{}":                noFileOfSave,
	"homeManager.settings.lazygit.settings{key}":        noFileOfSave,
	"homeManager.settings.lazygit.settings{}":           noFileOfSave,
	"homeManager.settings.neovim.extraConfig":           noFileOfSave,
	"homeManager.settings.ripgrep.arguments[]":          noFileOfSave,
	"homeManager.settings.fd.extraOptions[]":            noFileOfSave,
	"homeManager.settings.zsh.initContent":              noFileOfSave,
	"homeManager.settings.bash.initExtra":               noFileOfSave,
	"homeManager.settings.helix.settings{key}":          noFileOfSave,
	"homeManager.settings.helix.settings{}":             noFileOfSave,
	"homeManager.settings.kitty.settings{key}":          noFileOfSave,
	"homeManager.settings.kitty.settings{}":             noFileOfSave,
	"homeManager.settings.alacritty.settings{key}":      noFileOfSave,
	"homeManager.settings.alacritty.settings{}":         noFileOfSave,
	"homeManager.settings.wezterm.extraConfig":          noFileOfSave,
	"homeManager.settings.jujutsu.settings{key}":        noFileOfSave,
	"homeManager.settings.jujutsu.settings{}":           noFileOfSave,
	"homeManager.settings.atuin.settings{key}":          noFileOfSave,
	"homeManager.settings.atuin.settings{}":             noFileOfSave,
	"homeManager.settings.yazi.settings{key}":           noFileOfSave,
	"homeManager.settings.yazi.settings{}":              noFileOfSave,
	"homeManager.settings.programs{key}":                noFileOfSave,
	"homeManager.settings.programs{}":                   noFileOfSave,
	"homeManager.settings.files{key}":                   noFileOfSave,
	"homeManager.settings.files{}":                      fileOfSave,
	"homeManager.secrets[].name":                        noFileOfSave,
	"homeManager.secrets[].path":                        noFileOfSave,
	"homeManager.secrets[].env":                         noFileOfSave,
	"homeManager.secrets[].backend":                     noFileOfSave,
	"sourceInventory{key}":                              noFileOfSave,
	"sourceInventory{}[]":                               noFileOfSave,
	"sourceInventorySections{key}":                      noFileOfSave,
	"sourceInventorySections{}{key}":                    noFileOfSave,
	"sourceInventorySections{}{}":                       noFileOfSave,
	"settings[].appId":                                  noFileOfSave,
	"settings[].moduleId":                               noFileOfSave,
	"settings[].id":                                     noFileOfSave,
	"settings[].sourceOs":                               noFileOfSave,
	"settings[].value":                                  noFileOfSave,
	"leftOut[].source":                                  noFileOfSave,
	"leftOut[].ref":                                     noFileOfSave,
	"leftOut[].name":                                    noFileOfSave,
	"leftOut[].key":                                     noFileOfSave,
	"leftOut[].publisher":                               noFileOfSave,
	"leftOut[].version":                                 noFileOfSave,
	"leftOut[].also[].source":                           noFileOfSave,
	"leftOut[].also[].ref":                              noFileOfSave,
	"leftOut[].also[].name":                             noFileOfSave,
	"leftOut[].also[].key":                              noFileOfSave,
	"leftOut[].also[].publisher":                        noFileOfSave,
	"leftOut[].also[].version":                          noFileOfSave,
	"readSources[]":                                     noFileOfSave,
	"unreadSettings[]":                                  noFileOfSave,
	"missingSettings.all[]":                             noFileOfSave,
	"missingSettings.some[]":                            noFileOfSave,
	"unreadApps[].source":                               noFileOfSave,
	"unreadApps[].ref":                                  noFileOfSave,
	"unreadApps[].name":                                 noFileOfSave,
	"unreadApps[].key":                                  noFileOfSave,
	"unreadApps[].publisher":                            noFileOfSave,
	"unreadApps[].version":                              noFileOfSave,
	"unreadApps[].also[].source":                        noFileOfSave,
	"unreadApps[].also[].ref":                           noFileOfSave,
	"unreadApps[].also[].name":                          noFileOfSave,
	"unreadApps[].also[].key":                           noFileOfSave,
	"unreadApps[].also[].publisher":                     noFileOfSave,
	"unreadApps[].also[].version":                       noFileOfSave,
	"form":                                              noFileOfSave,
	"leftOut[].by":                                      noFileOfSave,
	"leftOut[].also[].by":                               noFileOfSave,
	"unreadApps[].by":                                   noFileOfSave,
	"unreadApps[].also[].by":                            noFileOfSave,
	"waitingApps[].app":                                 noFileOfSave,
	"waitingApps[].mayBe.source":                        noFileOfSave,
	"waitingApps[].mayBe.ref":                           noFileOfSave,
	"waitingApps[].mayBe.name":                          noFileOfSave,
	"waitingApps[].mayBe.key":                           noFileOfSave,
	"waitingApps[].mayBe.publisher":                     noFileOfSave,
	"waitingApps[].mayBe.version":                       noFileOfSave,
	"waitingApps[].mayBe.by":                            noFileOfSave,
	"waitingApps[].mayBe.also[].source":                 noFileOfSave,
	"waitingApps[].mayBe.also[].ref":                    noFileOfSave,
	"waitingApps[].mayBe.also[].name":                   noFileOfSave,
	"waitingApps[].mayBe.also[].key":                    noFileOfSave,
	"waitingApps[].mayBe.also[].publisher":              noFileOfSave,
	"waitingApps[].mayBe.also[].version":                noFileOfSave,
	"waitingApps[].mayBe.also[].by":                     noFileOfSave,
	"computerId":                                        noFileOfSave,
	"unreadSources[]":                                   noFileOfSave,
	"additions[].kind":                                  noFileOfSave,
	"additions[].name":                                  noFileOfSave,
	"additions[].version":                               noFileOfSave,
	"additions[].source":                                noFileOfSave,
	"additions[].app":                                   noFileOfSave,
}

// A field that Manifest gets later needs a class.
func TestEveryTextOfASetupHasAClass(t *testing.T) {
	fields := map[string]bool{}
	for _, field := range textFields(reflect.TypeFor[manifest.Manifest](), "", map[reflect.Type]int{}) {
		fields[field] = true
		if setupFields[field] == 0 {
			t.Errorf("%s has no class. Say in setupFields whether it names a file that a save holds", field)
		}
	}
	for field := range setupFields {
		if !fields[field] {
			t.Errorf("%s is no text of a setup", field)
		}
	}
}

// The engine takes each file that a save names from the archive. It refuses a save that names one
// elsewhere, or leaves that part out and says so.
func TestASaveNamesOnlyItsOwnFiles(t *testing.T) {
	t.Setenv("ENDSTATE_ROOT", t.TempDir())
	emptyHome(t)
	for _, variable := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(variable, t.TempDir())
	}
	// A path that the field takes. A save has no includes at all.
	inside := map[string]string{
		"includes[]":                                      "",
		"restore[].source":                                "./files/demo.conf",
		"homeManager.settings.files{}":                    "./files/demo.conf",
		"homeManager.config":                              "./files/demo.nix",
		"configCaptures[].payloadRoot":                    "configs/demo",
		"legacyConfigLanes[].payloadRoot":                 "configs/demo",
		"configCaptures[].captureModule.snapshotPath":     "provenance/modules/demo.json",
		"configCaptures[].payloadManifest[].relativePath": "files/demo.conf",
	}
	readers := map[string]func(path string) (*manifest.Manifest, error){
		"archive": func(path string) (*manifest.Manifest, error) {
			setup, refused := loadManifest(path)
			if refused != nil {
				return nil, errors.New(refused.Message)
			}
			return setup, nil
		},
		"unpacked": func(path string) (*manifest.Manifest, error) { // as rebuild reads it
			unpacked, err := bundle.ExtractBundle(path)
			if err != nil {
				return nil, err
			}
			return manifest.LoadExtractedCapture(unpacked, "")
		},
	}
	for field, class := range setupFields {
		if class != fileOfSave {
			continue
		}
		own, known := inside[field]
		if !known {
			t.Errorf("%s names a file of a save. Give it a path in inside", field)
			continue
		}
		for reader, read := range readers {
			// It says whether the setup that a command gets has text in the field.
			holds := func(t *testing.T, text string) (bool, *manifest.Manifest, error) {
				given := setupOf([]string{field}, 1, func(string, int) string { return text })
				if field == "legacyConfigLanes[].payloadRoot" && text != own {
					for i := range given.Restore {
						given.Restore[i].Source = "" // else its source is refused too, and says nothing about the folder
					}
				}
				path := setupFile(t, given, nil)
				setup, err := read(path)
				if err != nil {
					return false, nil, err
				}
				all, err := jsontext.Marshal(setup)
				if err != nil {
					t.Fatal(err)
				}
				quoted, err := jsontext.Marshal(text)
				if err != nil {
					t.Fatal(err)
				}
				return strings.Contains(string(all), string(quoted)), setup, nil
			}
			if own != "" {
				t.Run(field+"/"+reader+"/inside", func(t *testing.T) {
					if held, _, err := holds(t, own); err != nil || !held {
						t.Errorf("%q: held %v, %v; this path is in the save", own, held, err)
					}
				})
			}
			for form, text := range map[string]string{
				"parent":           "../demo/a",
				"parent later":     filepath.ToSlash(own) + "/../../../../demo/a",
				"parent backslash": `..\demo\a`,
				"home":             "~/demo/a",
				"variable":         "$DEMO/a",
				"braced variable":  "${DEMO}/a",
				"Windows variable": "%DEMO%/a",
				"absolute":         "/demo/a",
				"drive":            `C:\demo\a`,
				"drive slash":      "C:/demo/a",
				"share":            `\\demo\share\a`,
				"share slash":      "//demo/share/a",
			} {
				t.Run(field+"/"+reader+"/"+form, func(t *testing.T) {
					held, setup, err := holds(t, text)
					if held {
						t.Errorf("a command gets %q", text)
					}
					if err == nil && len(outsideHomeFiles(setup, "linux")) == 0 {
						t.Errorf("%q is left out, and no warning says so", text)
					}
				})
			}
		}
	}
}
