// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// realExtractCatalog gives the command the catalogue of this repository.
func realExtractCatalog(t *testing.T) map[string]*modules.Module {
	t.Helper()
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	useExtractCatalog(t, catalog)
	return catalog
}

// heldBack expects of an extraction with everything in it that the folder has no content of secret, that each of
// them is named, and that the folder has each content of ordinary.
func heldBack(t *testing.T, save builtSave, secret, ordinary []string) {
	t.Helper()
	for name := range save.files {
		save.files[name] += "\ncontent of " + name // so that each one is known by it
	}
	result, tree := extractAt(t, ExtractSettingsFlags{From: save.at(t), All: true})
	has := func(name string) bool {
		return slices.ContainsFunc(slices.Collect(maps.Values(tree)), func(content string) bool { return strings.HasSuffix(content, "\ncontent of "+name) })
	}
	for _, name := range secret {
		if has(name) {
			t.Errorf("the folder has %s", name)
		}
		if !slices.ContainsFunc(result.NotWritten, func(left ExtractLeftOut) bool { return left.Path == name && left.Reason == leftOutSecret }) {
			t.Errorf("nothing names %s", name)
		}
	}
	for _, name := range ordinary {
		if !has(name) {
			t.Errorf("the folder lacks %s", name)
		}
	}
}

const exportHead = "Windows Registry Editor Version 5.00\r\n\r\n"

// A save of an earlier release can have a login in a file whose module or place nothing in the save names.
func TestExtractHoldsBackWhatItCannotPlace(t *testing.T) {
	realExtractCatalog(t)
	entry := crossingFile
	for what, c := range map[string]struct {
		os               string
		entries          []manifest.RestoreEntry
		more             map[string]any
		files            map[string]string
		secret, ordinary []string
	}{
		"a renamed module": {
			entries: []manifest.RestoreEntry{entry("apps.intellij-idea-ultimate", "./configs/intellij-idea-ultimate/options", `%APPDATA%\JetBrains\IntelliJIdea2023.1\options`)},
			files:   map[string]string{"configs/intellij-idea-ultimate/options/proxy.settings.pwd": "", "configs/intellij-idea-ultimate/options/llm.mcpServers.xml": "", "configs/intellij-idea-ultimate/options/editor.xml": ""},
			secret:  []string{"configs/intellij-idea-ultimate/options/proxy.settings.pwd", "configs/intellij-idea-ultimate/options/llm.mcpServers.xml"}, ordinary: []string{"configs/intellij-idea-ultimate/options/editor.xml"},
		},
		"a renamed module without an entry": {
			files:  map[string]string{"configs/intellij-idea-ultimate/options/proxy.settings.pwd": ""},
			secret: []string{"configs/intellij-idea-ultimate/options/proxy.settings.pwd"},
		},
		"an export without a place": {
			files:  map[string]string{"configs/realvnc-viewer/vncviewer.reg": exportHead + "[HKEY_CURRENT_USER\\Software\\RealVNC\\vncviewer]\r\n\"ProxyPassword\"=\"x\"\r\n"},
			secret: []string{"configs/realvnc-viewer/vncviewer.reg"},
		},
		"a folder of an earlier capture": {
			os:     "linux",
			files:  map[string]string{"configs/sqlitestudio/config-SQLiteStudio/settings3": ""},
			secret: []string{"configs/sqlitestudio/config-SQLiteStudio/settings3"},
		},
		"a file of an earlier capture": {
			files:  map[string]string{"configs/claude-code/claude-root.json": ""},
			secret: []string{"configs/claude-code/claude-root.json"},
		},
		"no module": {
			entries: []manifest.RestoreEntry{entry("", "./mine/sites.xml", `%APPDATA%\FileZilla\sitemanager.xml`), entry("", "./mine/layout.xml", `%APPDATA%\FileZilla\layout.xml`)},
			files:   map[string]string{"mine/sites.xml": "", "mine/layout.xml": "", "mine/beside.xml": ""},
			secret:  []string{"mine/sites.xml", "mine/beside.xml"}, ordinary: []string{"mine/layout.xml"},
		},
		"a file of the person": {
			entries: []manifest.RestoreEntry{entry("", "./mine/npmrc", "~/.npmrc")},
			files:   map[string]string{"mine/npmrc": ""},
			secret:  []string{"mine/npmrc"},
		},
		"a login file that only the other edition lists": {
			entries: []manifest.RestoreEntry{entry("apps.pycharm", "./configs/pycharm/options", `%APPDATA%\JetBrains\PyCharmCE2023.1\options`)},
			files:   map[string]string{"configs/pycharm/options/token": "", "configs/pycharm/options/editor.xml": ""},
			secret:  []string{"configs/pycharm/options/token"}, ordinary: []string{"configs/pycharm/options/editor.xml"},
		},
		"a module that is gone": {
			entries: []manifest.RestoreEntry{entry("apps.an-earlier-one", "./configs/an-earlier-one/sites.xml", `%APPDATA%\FileZilla\sitemanager.xml`), entry("apps.an-earlier-one", "./configs/an-earlier-one/a.ini", `%APPDATA%\Earlier\a.ini`)},
			files:   map[string]string{"configs/an-earlier-one/sites.xml": "", "configs/an-earlier-one/a.ini": "", "configs/an-earlier-one/b.ini": ""},
			secret:  []string{"configs/an-earlier-one/sites.xml", "configs/an-earlier-one/b.ini"}, ordinary: []string{"configs/an-earlier-one/a.ini"},
		},
		"files of Home Manager": {
			os:     "linux",
			more:   map[string]any{"homeManager": map[string]any{"settings": map[string]any{"files": map[string]string{".npmrc": "./home/npmrc", ".config/example/a.ini": "./home/a.ini"}}}},
			files:  map[string]string{"home/npmrc": "", "home/a.ini": ""},
			secret: []string{"home/npmrc"}, ordinary: []string{"home/a.ini"},
		},
		"a list of values that nobody can read": {
			files:  map[string]string{"configs/realvnc-viewer/registry-values.json": "{"},
			secret: []string{"configs/realvnc-viewer/registry-values.json"},
		},
		"an export that nobody can read": {
			entries: []manifest.RestoreEntry{{Type: "registry-import", Source: "./configs/realvnc-viewer/vncviewer.reg", Target: `HKCU\Software\RealVNC\vncviewer`, FromModule: "apps.realvnc-viewer"}},
			files:   map[string]string{"configs/realvnc-viewer/vncviewer.reg": "no export"},
			secret:  []string{"configs/realvnc-viewer/vncviewer.reg"},
		},
		"an ordinary module": {
			files:    map[string]string{"configs/autohotkey/odd.ini": ""},
			ordinary: []string{"configs/autohotkey/odd.ini"},
		},
	} {
		t.Run(what, func(t *testing.T) {
			save := builtSave{os: c.os, entries: c.entries, files: c.files, more: c.more}
			if save.os == "" {
				save.os = "windows"
			}
			computerOf(t, map[string]string{"windows": "linux", "linux": "windows"}[save.os])
			heldBack(t, save, c.secret, c.ordinary)
		})
	}
}

// A set of a generation that the catalogue no longer has is without a place.
func TestExtractHoldsBackAnUnknownConfigSet(t *testing.T) {
	config := filepath.Join(computerOf(t, "linux"), "configs-of-programs")
	catalog := earlierSaveCatalog(config)
	from := saveOfEachPart(t)
	useExtractCatalog(t, catalog)
	module := catalog["apps.example"]
	for i := range module.Config.Sets {
		for j := range module.Config.Sets[i].Generations {
			module.Config.Sets[i].Generations[j].ID = "another"
		}
	}
	for _, secrets := range []*modules.SecretsDef{nil, {Files: []string{`~/.example/login.json`}}} {
		module.Secrets = secrets
		result, tree := extractAt(t, ExtractSettingsFlags{From: from, All: true})
		written := slices.Contains(slices.Collect(maps.Values(tree)), `{"theme":"dark"}`)
		held := slices.ContainsFunc(result.NotWritten, func(left ExtractLeftOut) bool {
			return left.Reason == leftOutSecret && path.Base(left.Path) == "settings.json"
		})
		if written != (secrets == nil) || held == written {
			t.Errorf("with the logins %+v, it is written: %v, and held back: %v: %+v", secrets, written, held, result.NotWritten)
		}
	}
}

// testdata/earlier-captures.json has the files and keys that the modules of a released version captured and
// those of today do not, for each module with logins. A save of that version that says nothing of the place
// has the login under the earlier name.
func TestExtractHoldsBackTheLoginsOfEarlierCaptures(t *testing.T) {
	catalog := realExtractCatalog(t)
	computerOf(t, "linux")
	data, err := os.ReadFile(filepath.Join("testdata", "earlier-captures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var captures []struct {
		Module, Dest, Source string
		Registry             bool
	}
	if err := json.Unmarshal(data, &captures); err != nil {
		t.Fatal(err)
	}
	save := builtSave{os: "windows", files: map[string]string{}}
	var secret []string
	add := func(id, name, content string) {
		name = "configs/" + strings.TrimPrefix(id, "apps.") + "/" + strings.NewReplacer("**", "x", "*", "x", "?", "x").Replace(name)
		if _, is := save.files[name]; !is {
			save.files[name] = content
			secret = append(secret, name)
		}
	}
	values := 0
	for _, capture := range captures {
		for _, module := range modules.HoldersOf(catalog, capture.Module) {
			lists := []*modules.SecretsDef{module.Secrets}
			for _, platform := range module.Platforms {
				lists = append(lists, platform.Secrets)
			}
			for _, list := range lists {
				if list == nil {
					continue
				}
				for _, pattern := range list.Files {
					if at := strings.ToLower(modules.TargetPlace(pattern)); !capture.Registry {
						if source := strings.ToLower(capture.Source); at == source {
							add(capture.Module, capture.Dest, "")
						} else if inside, is := strings.CutPrefix(at, source+"/"); is {
							add(capture.Module, capture.Dest+"/"+inside, "")
						}
					}
				}
				for _, value := range list.RegistryValues {
					if capture.Registry && strings.EqualFold(value.Key, capture.Source) && !strings.Contains(value.ValueName, "*") {
						values++
						key := "HKEY_CURRENT_USER" + strings.TrimPrefix(value.Key, "HKCU")
						add(capture.Module, capture.Dest, exportHead+"["+key+"]\r\n\""+value.ValueName+"\"=\"x\"\r\n")
					}
				}
			}
		}
	}
	if len(secret) == values || values == 0 {
		t.Errorf("%d files and %d values, so this test proves nothing", len(secret), values)
	}
	heldBack(t, save, secret, nil)
}
