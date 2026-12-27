// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// textsBelow gives the files below dir with their texts.
func textsBelow(t *testing.T, dir string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(file)
		rel, _ := filepath.Rel(dir, file)
		texts[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return texts
}

// foldersBelow gives the folders of dir that the settings of the module can be in, each before those in it.
func foldersBelow(t *testing.T, dir string) (folders []string) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(dir, ".other"), func(folder string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() {
			rel, _ := filepath.Rel(dir, folder)
			folders = append(folders, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return folders
}

// A person wrote an entry for a place that a module of today reads too. An update keeps what only the
// person has. A restore on another computer brings back the files of the module as they are now, and those
// of the person beside its place. What the person has in its place waits, is named, and comes back alone.
func TestARestoreHoldsBackWhatAPersonWroteInAPlaceOfAModule(t *testing.T) {
	const flat = `{"id":"apps.other","displayName":"Other","sensitivity":"low","matches":{"winget":["Ex.Other"]},
 "capture":{"files":[{"source":"~/%[1]s","dest":"apps/other/%[2]s"}]},
 "restore":[{"type":"copy","source":"./payload/apps/other/%[2]s","target":"~/%[1]s"}]}`
	const sets = `{"id":"apps.other","displayName":"Other","sensitivity":"low","moduleSchemaVersion":3,"platforms":{"windows":{
 "realization":"endstate-restore","matches":{"winget":["Ex.Other"],"pathExists":["${home}/.other"]},
 "capture":{"files":[{"source":"${home}/%[1]s","dest":"apps/other/%[2]s"}]},
 "restore":[{"type":"copy","source":"./payload/apps/other/%[2]s","target":"${home}/%[1]s"}]}}}`
	for name, test := range map[string]struct {
		module string            // the place that the module reads
		person string            // the target of the entry of the person
		mine   map[string]string // the files of that entry; "" is the file itself
		own    map[string]string // what a restore writes of it beside the module
		alone  map[string]string // what only a restore of the entry alone writes
		held   []string          // what a restore names as held back
		names  []string          // what the update names as unchecked
		gone   []string          // what it names as replaced
		now    map[string]string
	}{
		"the module inside": {module: ".other/settings.json", person: ".other",
			mine: map[string]string{"settings.json": "earlier", "themes/own.css": "own", "keys.txt": "own"},
			own:  map[string]string{"themes/own.css": "own", "keys.txt": "own"}, names: []string{"~/.other/themes", "~/.other/keys.txt"}, gone: []string{"~/.other/settings.json"}},
		"the folder of the module inside": {module: ".other/user", person: ".other",
			mine: map[string]string{"user/a.json": "earlier", "user/own.lua": "own", "themes/own.css": "own"},
			own:  map[string]string{"themes/own.css": "own"}, alone: map[string]string{"user/own.lua": "own"},
			held: []string{"~/.other/user/own.lua"}, names: []string{"~/.other/themes", "~/.other/user/own.lua"}, gone: []string{"~/.other/user/a.json"}},
		"the module around it": {module: ".other/user", person: ".other/user/own.lua",
			mine: map[string]string{"": "own"}, alone: map[string]string{"user/own.lua": "own"},
			held: []string{"~/.other/user/own.lua"}, names: []string{"~/.other/user/own.lua"}},
		"the module around it, in a folder of its own": {module: ".other/user", person: ".other/user/new/deep/own.lua",
			mine: map[string]string{"": "own"}, alone: map[string]string{"user/new/deep/own.lua": "own"},
			held: []string{"~/.other/user/new/deep/own.lua"}, names: []string{"~/.other/user/new/deep/own.lua"}},
		"the module around a folder": {module: ".other/user", person: ".other/user/deep",
			mine: map[string]string{"b.json": "earlier", "own.lua": "own"}, alone: map[string]string{"user/deep/own.lua": "own"},
			held: []string{"~/.other/user/deep/own.lua"}, names: []string{"~/.other/user/deep/own.lua"}, gone: []string{"~/.other/user/deep/b.json"}},
		"the same folder": {module: ".other/user", person: ".other/user",
			mine: map[string]string{"a.json": "earlier", "own.lua": "own"}, alone: map[string]string{"user/own.lua": "own"},
			held: []string{"~/.other/user/own.lua"}, names: []string{"~/.other/user/own.lua"}, gone: []string{"~/.other/user/a.json"}},
		"the same file": {module: ".other/settings.json", person: ".other/settings.json",
			mine: map[string]string{"": "earlier"}, gone: []string{"~/.other/settings.json"}},
	} {
		for kind, text := range map[string]string{"without config sets": flat, "with config sets": sets} {
			for _, only := range []string{"", "ex-other"} {
				t.Run(fmt.Sprintf("%s, %s, only %q", name, kind, only), func(t *testing.T) {
					other := aProgram{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Ex.Other"}}}
					put, capture := computerWith(t, "windows", []aProgram{{id: "first", name: "First", named: map[string][]string{"windows winget": {"Ex.First"}}}, other})
					put([]aCopy{{"winget", "Ex.Other", "Other"}})
					writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/other/module.jsonc", fmt.Sprintf(text, test.module, filepath.Base(test.module)))
					load := loadConfigRestoreCatalogFn
					t.Cleanup(func() { loadConfigRestoreCatalogFn = load })
					loadConfigRestoreCatalogFn = func(root string) (map[string]*modules.Module, []modules.CatalogDiagnostic, error) {
						catalog, diagnostics, err := modules.GetCatalogWithDiagnostics(root)
						return modules.FilterCatalogForPlatform(catalog, "windows"), diagnostics, err
					}
					test.now = map[string]string{".other/user/a.json": "now", ".other/user/deep/b.json": "now"}
					if test.module != ".other/user" {
						test.now = map[string]string{test.module: "now"}
					}
					putHome(t, os.Getenv("HOME"), test.now)
					dir := t.TempDir()
					for file, content := range test.mine {
						putFile(t, filepath.Join(dir, "mine", file), content)
					}
					putFile(t, filepath.Join(dir, "setup.jsonc"), fmt.Sprintf(`{"version":1,"name":"mine","apps":[{"id":"ex-other","refs":{"windows":"Ex.Other"}}],
 "restore":[{"type":"copy","source":"./mine","target":"~/%s"}]}`, test.person))

					setup := filepath.Join(dir, "setup.jsonc")
					for run := range 2 {
						now, err := capture(CaptureFlags{Update: true, Manifest: setup, Only: only})
						if err != nil {
							t.Fatal(err)
						}
						setup = now.Path
						said := ""
						for _, warning := range now.Warnings {
							if warning.Code == "earlier_settings_unchecked" {
								said += warning.Message
							}
						}
						for _, name := range test.names {
							if !strings.Contains(said, name) {
								t.Errorf("update %d does not name %s: %+v", run+1, name, now.Warnings)
							}
						}
						gone := ""
						for _, warning := range now.Warnings {
							if warning.Code == "earlier_settings_left_out" {
								gone += warning.Message
							}
						}
						for _, name := range test.gone {
							if strings.Contains(gone, name) != (run == 0) {
								t.Errorf("update %d: does it say that %s gave way: %+v", run+1, name, now.Warnings)
							}
						}
						extracted, extractErr := bundle.ExtractBundle(setup)
						if extractErr != nil {
							t.Fatal(extractErr)
						}
						defer os.RemoveAll(filepath.Dir(extracted))
						saved, loadErr := manifest.LoadManifest(extracted)
						if loadErr != nil {
							t.Fatal(loadErr)
						}
						for file := range textsBelow(t, filepath.Join(filepath.Dir(extracted), "mine")) {
							if !slices.ContainsFunc(saved.Restore, func(entry manifest.RestoreEntry) bool {
								return strings.HasPrefix("./mine/"+file+"/", strings.TrimRight(entry.Source, "/")+"/")
							}) {
								t.Errorf("update %d: no entry has the file mine/%s", run+1, file)
							}
						}

						// The new computer has the app, and one file of the person.
						home := emptyHome(t)
						before := map[string]string{"installed": "", "user/there.txt": "there"}
						for file, content := range before {
							putHome(t, home, map[string]string{".other/" + file: content})
						}
						restore := func(what, filter string, preview bool, held []string, more ...map[string]string) {
							t.Helper()
							var data any
							var err *envelope.Error
							withMockDriver(&mockDriver{installed: map[string]bool{"Ex.First": true, "Ex.Other": true}}, func() {
								data, err = RunRestore(RestoreFlags{Manifest: extracted, EnableRestore: true, RestoreFilter: filter, DryRun: preview})
							})
							if err != nil {
								t.Fatal(err)
							}
							want := maps.Clone(before)
							for _, files := range more {
								maps.Copy(want, files)
							}
							if got := textsBelow(t, filepath.Join(home, ".other")); !maps.Equal(got, want) {
								t.Errorf("update %d: %s gives %q, want %q\n%+v", run+1, what, got, want, data)
							}
							var said, failed []string
							for _, warning := range data.(*RestoreData).Warnings {
								if warning.Code == WarningRestoreEntryBesideModule {
									name, _, _ := strings.Cut(warning.Message, " is not restored")
									said = append(said, name)
									for _, text := range []string{"--restore-filter _manifest", "every entry of the setup that names no app", "write over the settings of an app", "remove the empty folder"} {
										if !strings.Contains(warning.TerminalHint, text) {
											t.Errorf("%s does not say %q of %s: %q", what, text, name, warning.TerminalHint)
										}
									}
								}
							}
							for _, result := range data.(*RestoreData).Results {
								if result.Status == "failed" {
									failed = append(failed, result.Target)
								}
							}
							if !slices.Equal(said, held) || len(failed) != len(held) {
								t.Errorf("update %d: %s holds back %q (failed %q), want %q", run+1, what, said, failed, held)
							}
							for _, set := range data.(*RestoreData).ConfigResolutions {
								if set.Status == "failed" || set.Reason != nil && *set.Reason == "target_detection_failed" {
									t.Errorf("update %d: %s does not restore the module: %+v", run+1, what, set)
								}
							}
						}
						revert := func(what string, more ...map[string]string) {
							t.Helper()
							if _, err := RunRevert(RevertFlags{}); err != nil {
								t.Errorf("update %d: %s: %+v", run+1, what, err)
							}
							want := maps.Clone(before)
							for _, files := range more {
								maps.Copy(want, files)
							}
							if got := textsBelow(t, filepath.Join(home, ".other")); !maps.Equal(got, want) {
								t.Errorf("update %d: %s leaves %q, want %q", run+1, what, got, want)
							}
						}
						module := map[string]string{}
						for name, text := range test.now {
							module[strings.TrimPrefix(name, ".other/")] = text
						}
						restore("a preview", "", true, test.held)
						restore("a restore", "", false, test.held, module, test.own)
						restore("a second restore", "", false, test.held, module, test.own)
						revert("the revert")
						restore("a restore of the module alone", "apps.other", false, nil, module)
						revert("its revert")
						// The order that the contract gives: the entry after the module, and its undo first. A new
						// folder of the entry then stays, and without it the undo of the module goes on.
						if len(test.own)+len(test.alone) > 0 {
							first := foldersBelow(t, home)
							restore("the module first", "apps.other", false, nil, module)
							with := foldersBelow(t, home)
							restore("the rest alone after it", "_manifest", false, nil, module, test.own, test.alone)
							revert("the revert of the rest", module)
							for _, folder := range slices.Backward(foldersBelow(t, home)) {
								if !slices.Contains(with, folder) {
									if err := os.Remove(filepath.Join(home, folder)); err != nil {
										t.Fatal(err)
									}
								}
							}
							revert("the revert of the module after it")
							if left := foldersBelow(t, home); !slices.Equal(left, first) {
								t.Errorf("update %d: the folders are %q, want %q", run+1, left, first)
							}
						}
						restore("a restore of the rest alone", "_manifest", false, nil, test.own, test.alone)
						revert("its revert")
						putHome(t, home, test.now) // the next update reads this computer
					}
				})
			}
		}
	}
}

// A module lists a file as a login, and an entry of the person has that file too. The first sentence of an
// update says that the save still has it, by its own name and among any number of files, and no other
// sentence speaks of it.
func TestAnUpdateSaysThatAnEntryOfThePersonStillHasALogin(t *testing.T) {
	const flat = `{"id":"apps.other","displayName":"Other","sensitivity":"low","matches":{"winget":["Ex.Other"]},%s
 "capture":{"files":[{"source":"~/.other","dest":"apps/other/.other"}]%s},
 "restore":[{"type":"copy","source":"./payload/apps/other/.other","target":"~/.other"}]}`
	const sets = `{"id":"apps.other","displayName":"Other","sensitivity":"low","moduleSchemaVersion":3,"platforms":{"windows":{%s
 "realization":"endstate-restore","matches":{"winget":["Ex.Other"],"pathExists":["${home}/.other"]},
 "capture":{"files":[{"source":"${home}/.other","dest":"apps/other/.other"}]%s},
 "restore":[{"type":"copy","source":"./payload/apps/other/.other","target":"${home}/.other"}]}}}`
	const login = "~/.other/sub/login.json"
	twelve := map[string]string{"sub/login.json": "login"}
	for i := range 11 {
		twelve[fmt.Sprintf("f%02d.txt", i)] = "text"
	}
	for kind, text := range map[string]string{"without config sets": flat, "with config sets": sets} {
		for _, here := range []bool{true, false} {
			for _, both := range []bool{true, false} { // whether the module had the eleven other files too
				t.Run(fmt.Sprintf("%s, here %v, both %v", kind, here, both), func(t *testing.T) {
					put, capture := computerWith(t, "windows", []aProgram{{id: "first", name: "First", named: map[string][]string{"windows winget": {"Ex.First"}}},
						{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Ex.Other"}}}})
					put([]aCopy{{"winget", "Ex.Other", "Other"}})
					module := func(secrets, exclude string) {
						writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/other/module.jsonc", fmt.Sprintf(text, secrets, exclude))
					}
					module("", "")
					other := filepath.Join(os.Getenv("HOME"), ".other")
					if err := os.RemoveAll(other); err != nil {
						t.Fatal(err)
					}
					now := map[string]string{".other/a.json": "a", ".other/sub/login.json": "login"}
					if both {
						for name, content := range twelve {
							now[".other/"+name] = content
						}
					}
					putHome(t, os.Getenv("HOME"), now)
					first, err := capture(CaptureFlags{})
					if err != nil {
						t.Fatal(err)
					}

					// The person adds an entry to the save by hand.
					setup, extractErr := bundle.ExtractBundle(first.Path)
					if extractErr != nil {
						t.Fatal(extractErr)
					}
					defer os.RemoveAll(filepath.Dir(setup))
					saved, loadErr := manifest.LoadManifest(setup)
					if loadErr != nil {
						t.Fatal(loadErr)
					}
					saved.Restore = append(saved.Restore, manifest.RestoreEntry{Type: "copy", Source: "./mine", Target: "~/.other"})
					data, _ := json.Marshal(saved)
					putFile(t, setup, string(data))
					for name, content := range twelve {
						putFile(t, filepath.Join(filepath.Dir(setup), "mine", filepath.FromSlash(name)), content)
					}

					exclude := `,"excludeGlobs":["**/login.json"]`
					if both {
						exclude = `,"excludeGlobs":["**/login.json","**/f*.txt"]`
					}
					home := "~"
					if kind == "with config sets" {
						home = "${home}"
					}
					module(`"secrets":{"files":["`+home+`/.other/sub/login.json"],"warning":"A login.","restorer":"warn-only"},`, exclude)
					if !here {
						put([]aCopy{{"winget", "Ex.First", "First"}})
						if err := os.RemoveAll(other); err != nil {
							t.Fatal(err)
						}
					}
					for run := range 2 {
						update, err := capture(CaptureFlags{Update: true, Manifest: setup})
						if err != nil {
							t.Fatal(err)
						}
						setup = update.Path
						var said []CommandWarning
						for _, warning := range update.Warnings {
							if strings.HasPrefix(warning.Code, "earlier_settings_") {
								said = append(said, warning)
							}
						}
						if len(said) == 0 || said[0].Code != "earlier_settings_unchecked" || said[0].ModuleID != "" ||
							!strings.Contains(said[0].Message, "still has") || !strings.Contains(said[0].Message, "hold a login") || !strings.Contains(said[0].Message, login) || strings.Contains(said[0].Message, " more") {
							t.Fatalf("update %d does not begin with the login: %+v", run+1, said)
						}
						for _, warning := range said[1:] {
							if strings.Contains(warning.Message, "sub") || warning.Code == "earlier_settings_left_out" && strings.Contains(warning.Message, ".txt") {
								t.Errorf("update %d says more of what the save still has: %+v", run+1, warning)
							}
						}
					}
				})
			}
		}
	}
}

// A module that was read has two files, and one of them is not on this computer. The answer lists only the
// one that is in the save, in a new save and in an update, and the update names the earlier one.
func TestTheAnswerListsOnlyWhatIsInTheSave(t *testing.T) {
	const body = `"capture":{"files":[{"source":"%[1]s/a.json","dest":"apps/other/a.json","optional":true},{"source":"%[1]s/b.json","dest":"apps/other/b.json","optional":true}]},
 "restore":[{"type":"copy","source":"./payload/apps/other/a.json","target":"%[1]s/a.json","optional":true},{"type":"copy","source":"./payload/apps/other/b.json","target":"%[1]s/b.json","optional":true}]`
	for kind, text := range map[string]string{
		"without config sets": `{"id":"apps.other","displayName":"Other","sensitivity":"low","matches":{"winget":["Ex.Other"]},` + fmt.Sprintf(body, "~/.other") + `}`,
		"with config sets": `{"id":"apps.other","displayName":"Other","sensitivity":"low","moduleSchemaVersion":3,"platforms":{"windows":{
 "realization":"endstate-restore","matches":{"winget":["Ex.Other"],"pathExists":["${home}/.other"]},` + fmt.Sprintf(body, "${home}/.other") + `}}}`,
	} {
		for _, only := range []string{"", "ex-other"} {
			t.Run(fmt.Sprintf("%s, only %q", kind, only), func(t *testing.T) {
				put, capture := computerWith(t, "windows", []aProgram{{id: "first", name: "First", named: map[string][]string{"windows winget": {"Ex.First"}}},
					{id: "other", name: "Other", named: map[string][]string{"windows winget": {"Ex.Other"}}}})
				put([]aCopy{{"winget", "Ex.Other", "Other"}})
				writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "modules/apps/other/module.jsonc", text)
				putHome(t, os.Getenv("HOME"), map[string]string{".other/a.json": "a", ".other/b.json": "b"})
				check := func(what string, saved savedSetup, files ...string) {
					t.Helper()
					listed := saved.Answer.ConfigCapture.Modules
					at := slices.IndexFunc(listed, func(m CaptureConfigModule) bool { return m.ID == "apps.other" })
					if at < 0 || !slices.Equal(listed[at].Files, files) || listed[at].Entries != len(files) {
						t.Errorf("%s lists %+v, want %q", what, listed, files)
					}
				}
				first, err := capture(CaptureFlags{})
				if err != nil {
					t.Fatal(err)
				}
				check("the first save", first, "apps/other/a.json", "apps/other/b.json")
				if err := os.Remove(filepath.Join(os.Getenv("HOME"), ".other", "b.json")); err != nil {
					t.Fatal(err)
				}
				plain, err := capture(CaptureFlags{})
				if err != nil {
					t.Fatal(err)
				}
				check("a new save", plain, "apps/other/a.json")
				update, err := capture(CaptureFlags{Update: true, Manifest: first.Path, Only: only})
				if err != nil {
					t.Fatal(err)
				}
				check("the update", update, "apps/other/a.json")
				said := 0
				for _, warning := range update.Warnings {
					if warning.Code == "earlier_settings_left_out" && warning.ModuleID == "apps.other" && strings.Contains(warning.Message, "did not find") && strings.Contains(warning.Message, "b.json") {
						said++
					}
				}
				if said != 1 {
					t.Errorf("the update does not name the file that is gone: %+v", update.Warnings)
				}
			})
		}
	}
}
