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

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/saves"
)

const (
	sublimeFlatpak = "com.sublimehq.SublimeText"
	sublimeFile    = "config/sublime-text/Packages/User/Preferences.sublime-settings"
	sublimeOfOther = "." + sublimeFile // of each copy that is no Flatpak and no snap
)

// missingInSave gives the list of a save, all apps first.
func missingInSave(t *testing.T, save string) (all, some []string) {
	t.Helper()
	mf, err := manifest.LoadManifestOrBundle(save)
	if err != nil {
		t.Fatal(err)
	}
	if mf.MissingSettings == nil {
		t.Fatalf("%s has no list", save)
	}
	return mf.MissingSettings.All, mf.MissingSettings.Some
}

// A capture on Linux has several reasons to name an app as one without its settings, or with a part. Whoever
// opens the save reads the same name, whatever the reason was, whatever the module could save, and also when
// another program edited the save.
func TestWhoOpensASaveReadsEachAppThatTheCaptureNamed(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const keys = "config/Code/User/keybindings.json"
	editor := linuxSources{rpm: []string{"hello"}, flatpak: []string{sublimeFlatpak}}
	unused := map[string]string{sublimeOfOther: "of another copy"}
	for name, test := range map[string]struct {
		sources   linuxSources
		home      map[string]string
		flags     CaptureFlags
		all, some []string
		code      string // of the warning of the capture
	}{
		"nothing is missing":                    {sources: linuxSources{rpm: []string{"bat"}}, home: map[string]string{".config/bat/config": "--theme=x"}},
		"another copy is in use":                {sources: editor, home: unused, all: []string{"apps.sublime-text"}, code: "setting_owner_unavailable"},
		"another copy has settings too":         {sources: editor, home: map[string]string{sublimeOfOther: "x", ".var/app/" + sublimeFlatpak + "/" + sublimeFile: "x"}, some: []string{"apps.sublime-text"}, code: "setting_owner_unavailable"},
		"no package is known":                   {sources: linuxSources{rpm: []string{"hello"}}, home: map[string]string{".config/bat/config": "--theme=x"}, all: []string{"apps.bat"}, code: "setting_owner_unavailable"},
		"preferences, another copy is in use":   {sources: linuxSources{rpm: []string{"hello"}, flatpak: []string{"org.videolan.VLC"}}, home: map[string]string{".config/vlc/vlc-qt-interface.conf": "[MainWindow]\n"}, all: []string{"apps.vlc"}, code: "setting_owner_unavailable"},
		"the package is another program":        {sources: linuxSources{arch: []string{"code"}}, home: map[string]string{"." + keys: "[]"}, all: []string{"apps.vscode"}, code: "setting_owner_unavailable"},
		"two known copies":                      {sources: linuxSources{rpm: []string{"code"}, flatpak: []string{"com.visualstudio.code"}}, home: map[string]string{"." + keys: "[]", ".var/app/com.visualstudio.code/" + keys: "[]"}, some: []string{"apps.vscode"}, code: WarningTwoCopiesInstalled},
		"only the settings are chosen":          {sources: linuxSources{rpm: []string{"bat"}, flatpak: []string{"com.visualstudio.code"}}, home: map[string]string{"." + keys: "[]"}, flags: CaptureFlags{Only: "apps.vscode,bat"}, all: []string{"apps.vscode"}, code: "setting_owner_unavailable"},
		"the module saves on another system":    {sources: linuxSources{rpm: []string{"hello"}, flatpak: []string{"org.blender.Blender"}}, all: []string{"apps.blender"}, code: WarningSettingsFilesInPart},
		"a file for others":                     {sources: editor, home: unused, flags: CaptureFlags{Share: true, Only: sublimeFlatpak}, all: []string{"apps.sublime-text"}, code: "setting_owner_unavailable"},
		"the app is left out, and has no words": {sources: editor, home: unused, flags: CaptureFlags{Exclude: "apps.sublime-text"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeOfLinux(t, test.home)
			answer := answerFromSources(t, test.sources, home, test.flags)
			ids := slices.Concat(test.all, test.some)
			for _, id := range ids {
				if !slices.ContainsFunc(answer.Warnings, func(w CommandWarning) bool {
					return w.Code == test.code && strings.Contains(w.Message, catalog[id].DisplayName)
				}) {
					t.Errorf("the capture gives no %s for %s: %+v", test.code, id, answer.Warnings)
				}
			}
			all, some := missingInSave(t, answer.OutputPath)
			if !slices.Equal(all, test.all) || !slices.Equal(some, test.some) {
				t.Fatalf("the save says that it lacks all of %q and a part of %q, want %q and %q", all, some, test.all, test.some)
			}
			text, err := json.Marshal(manifest.MissingSettings{All: all, Some: some})
			if err != nil || strings.Contains(string(text), home) || strings.ContainsAny(string(text), `/\`) {
				t.Errorf("the list has more than names of the catalogue: %s, %v", text, err)
			}

			edited := filepath.Join(t.TempDir(), "edited.endstate")
			if err := bundle.ReplaceApps(answer.OutputPath, edited, bundle.AppChanges{Record: map[string]json.RawMessage{"name": json.RawMessage(`"edited"`)}}); err != nil {
				t.Fatal(err)
			}
			for file, save := range map[string]string{"the save": answer.OutputPath, "an edited save": edited} {
				for command, run := range commandsThatOpen(unpacked(t, save), "") {
					t.Run(file+", "+command, func(t *testing.T) {
						linuxHost{catalog: catalog, present: []string{"bat"}}.use(t)
						warnings, e := run()
						if e != nil {
							t.Fatalf("%+v", e)
						}
						said := missingIn(warnings, WarningSettingsFilesInPart)
						if len(ids) == 0 {
							if len(said) != 0 {
								t.Errorf("warnings %q, want none", said)
							}
							return
						}
						for want, ids := range map[string][]string{"nothing": test.all, "part": test.some} {
							for _, id := range ids {
								if len(said) != 1 || listWith(said[0], catalog[id].DisplayName) != want {
									t.Errorf("%s: warnings %q, want it in the list with %s of its settings", id, said, want)
								}
							}
						}
					})
				}
			}
		})
	}
}

// catalogOfTheRepository gives the modules of this repository, and every command of the test reads them too.
func catalogOfTheRepository(t *testing.T) map[string]*modules.Module {
	t.Helper()
	repo := filepath.Join("..", "..", "..")
	catalog, _, err := modules.GetCatalogWithDiagnostics(repo)
	if err != nil {
		t.Fatal(err)
	}
	root := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = root })
	resolveRepoRootFn = func() string { return repo }
	return catalog
}

// wantMissing checks the list of a save, and that a command which opens the save names the same apps.
func wantMissing(t *testing.T, save *manifest.Manifest, want *manifest.MissingSettings, catalog map[string]*modules.Module) {
	t.Helper()
	got := save.MissingSettings
	if got == nil || want == nil {
		if got != want {
			t.Errorf("the save has the list %+v, want %+v", got, want)
		}
		return
	}
	if !slices.Equal(got.All, want.All) || !slices.Equal(got.Some, want.Some) {
		t.Errorf("the save has the list %+v, want %+v", *got, *want)
	}
	said := strings.Join(missingIn(missingFromSave(save, save, nil, nil, catalog), WarningSettingsFilesInPart), " ")
	if len(want.All)+len(want.Some) == 0 && said != "" {
		t.Errorf("who opens the save reads %q, want nothing", said)
	}
	for list, ids := range map[string][]string{"nothing": want.All, "part": want.Some} {
		for _, id := range ids {
			if m := catalog[id]; m != nil && listWith(said, m.DisplayName) != list {
				t.Errorf("who opens the save reads %q, want %s in the list with %s of its settings", said, id, list)
			}
		}
	}
}

// A refresh adds the apps that came after the capture, and their names with them.
func TestARefreshNamesTheAppThatItAdds(t *testing.T) {
	blender := func(version string) driver.InstalledPackage {
		return driver.InstalledPackage{Ref: "org.blender.Blender", DisplayName: "Blender", Version: version}
	}
	draw := driver.InstalledPackage{Ref: "org.example.Draw", DisplayName: "Draw", Version: "4.1"}
	for name, test := range map[string]struct {
		before, then []driver.InstalledPackage // the Flatpaks at the capture, and at the refresh
		list, want   *manifest.MissingSettings
	}{
		"no save from Linux has its settings": {then: []driver.InstalledPackage{blender("4.1")}, list: &manifest.MissingSettings{}, want: &manifest.MissingSettings{All: []string{"apps.blender"}}},
		"the earlier names stay": {then: []driver.InstalledPackage{blender("4.1")}, list: &manifest.MissingSettings{All: []string{"apps.unknown"}, Some: []string{"apps.sublime-text"}},
			want: &manifest.MissingSettings{All: []string{"apps.blender", "apps.unknown"}, Some: []string{"apps.sublime-text"}}},
		"no module has the app": {then: []driver.InstalledPackage{draw}, list: &manifest.MissingSettings{}, want: &manifest.MissingSettings{}},
		"the save has the app, and the person left out its settings": {before: []driver.InstalledPackage{blender("4.1")}, then: []driver.InstalledPackage{blender("4.2"), draw},
			list: &manifest.MissingSettings{}, want: &manifest.MissingSettings{}},
		"the save has no list": {then: []driver.InstalledPackage{blender("4.1")}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newSavesComputer(t, "linux")
			withPackageManagerLock(t, filepath.Join(t.TempDir(), "package-managers.lock"))
			recordLinux(t)
			catalog := catalogOfTheRepository(t)
			flatpaks := test.before
			newFlatpakDriverFn = func() (driver.Driver, error) { return &fakeBrewEnumerator{apps: flatpaks}, nil }
			path, _ := seenCapture(t, CaptureFlags{})
			list, err := json.Marshal(test.list)
			if err != nil {
				t.Fatal(err)
			}
			save := filepath.Join(t.TempDir(), "listed.endstate")
			if err := bundle.ReplaceApps(captureOutputPathForTest(path), save, bundle.AppChanges{Record: map[string]json.RawMessage{"missingSettings": list}}); err != nil {
				t.Fatal(err)
			}
			c.keep(save)
			on := true
			if err := keptSavesFn().SetSwitches(saves.Switches{SaveChanges: &on}); err != nil {
				t.Fatal(err)
			}
			flatpaks = test.then
			answer, failure := RunSaves(SavesFlags{Subcommand: "refresh"})
			if failure != nil {
				t.Fatalf("refresh: %+v", failure)
			}
			if result := answer.(*SavesRefresh); result.Status != refreshSaved {
				t.Fatalf("the refresh saved nothing: %+v", result)
			}
			wantMissing(t, c.newest(), test.want, catalog)
		})
	}
}

// A save by hand takes over the apps of a source that gave no answer, and their names with them.
func TestAKeptSaveNamesTheAppThatItTakesOver(t *testing.T) {
	flatpak := func(id, ref string) []manifest.App {
		return []manifest.App{{ID: id, Driver: "flatpak", Refs: map[string]string{"linux": ref}, SeenSource: "flatpak", SeenVersion: "1"}}
	}
	editor, blender, both := flatpak("sublime-text", sublimeFlatpak), flatpak("blender", "org.blender.Blender"), []string{"dnf", "flatpak"}
	const sublime = "apps.sublime-text"
	for name, test := range map[string]struct {
		first, second saveContent
		settings      map[string]string // of the second save
		want          *manifest.MissingSettings
	}{
		"the save before names it": {
			first:  saveContent{ReadSources: both, Apps: editor, Missing: &manifest.MissingSettings{All: []string{sublime}}},
			second: saveContent{ReadSources: []string{"dnf"}, Missing: &manifest.MissingSettings{All: []string{"apps.bat"}}},
			want:   &manifest.MissingSettings{All: []string{"apps.bat", sublime}},
		},
		"the save before names another app, and it does not come along": {
			first:  saveContent{ReadSources: both, Apps: editor, Missing: &manifest.MissingSettings{All: []string{"apps.bat"}}},
			second: saveContent{ReadSources: []string{"dnf"}, Missing: &manifest.MissingSettings{}},
			want:   &manifest.MissingSettings{},
		},
		"the person left out its settings before": {
			first:  saveContent{ReadSources: both, Apps: blender, Missing: &manifest.MissingSettings{}},
			second: saveContent{ReadSources: []string{"dnf"}, Missing: &manifest.MissingSettings{}},
			want:   &manifest.MissingSettings{},
		},
		"the save before has a part, which stays there": {
			first:  saveContent{ReadSources: both, Apps: editor, Missing: &manifest.MissingSettings{Some: []string{sublime}}},
			second: saveContent{ReadSources: []string{"dnf"}, Missing: &manifest.MissingSettings{}},
			want:   &manifest.MissingSettings{All: []string{sublime}},
		},
		"the new save has settings of it": {
			first:    saveContent{ReadSources: both, Apps: editor, Missing: &manifest.MissingSettings{All: []string{sublime}}},
			second:   saveContent{ReadSources: []string{"dnf"}, Missing: &manifest.MissingSettings{}},
			settings: map[string]string{sublime: "x"},
			want:     &manifest.MissingSettings{Some: []string{sublime}},
		},
		"a package of the distribution": {
			first:  saveContent{ReadSources: both, Inventory: map[string][]string{"dnf": {"emacs", "kernel"}}, Missing: &manifest.MissingSettings{All: []string{"apps.emacs"}}},
			second: saveContent{ReadSources: []string{"flatpak"}, Missing: &manifest.MissingSettings{}},
			want:   &manifest.MissingSettings{All: []string{"apps.emacs"}},
		},
		"the save before has no list": {
			first:  saveContent{ReadSources: both, Apps: blender},
			second: saveContent{ReadSources: []string{"dnf"}, Missing: &manifest.MissingSettings{}},
			want:   &manifest.MissingSettings{All: []string{"apps.blender"}},
		},
		"the new save has no list": {
			first:  saveContent{ReadSources: both, Apps: editor, Missing: &manifest.MissingSettings{All: []string{sublime}}},
			second: saveContent{ReadSources: []string{"dnf"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newSavesComputer(t, "linux")
			catalog := catalogOfTheRepository(t)
			c.keep(c.file("first", 0, test.first, nil))
			c.keep(c.file("second", 1, test.second, test.settings))
			save := c.newest()
			if len(save.Apps) != len(test.first.Apps) || len(save.SourceInventory["dnf"]) != len(test.first.Inventory["dnf"]) {
				t.Fatalf("the save did not take over the apps: %+v", save)
			}
			wantMissing(t, save, test.want, catalog)
		})
	}
}

// Of what comes into a save, the catalogue judges only what the capture could not judge.
func TestTheCatalogueNamesOnlyWhatIsNew(t *testing.T) {
	catalogOfTheRepository(t)
	emacs := manifest.App{ID: "emacs", Refs: map[string]string{}, SeenSource: "dnf", Equivalents: map[string][]string{"dnf": {"emacs"}}}
	bat := manifest.App{ID: "bat", Refs: map[string]string{}, SeenSource: "dnf", Equivalents: map[string][]string{"dnf": {"bat"}}}
	flatpak := manifest.App{ID: "emacs-2", Driver: "flatpak", Refs: map[string]string{"linux": "org.gnu.emacs"}}
	for name, test := range map[string]struct {
		save manifest.Manifest
		list *manifest.MissingSettings
		app  manifest.App
		want []string
	}{
		"a package of the distribution":      {list: &manifest.MissingSettings{}, app: emacs, want: []string{"apps.emacs"}},
		"a save from Linux has all of it":    {list: &manifest.MissingSettings{}, app: bat},
		"the same package":                   {save: manifest.Manifest{SourceInventory: map[string][]string{"dnf": {"emacs"}}}, list: &manifest.MissingSettings{}, app: emacs},
		"another package of the same app":    {save: manifest.Manifest{SourceInventory: map[string][]string{"dnf": {"emacs"}}}, list: &manifest.MissingSettings{}, app: flatpak},
		"an included file without a list":    {list: &manifest.MissingSettings{Partly: true}, app: emacs},
		"a save of an older Endstate":        {app: emacs},
		"an app without a package":           {list: &manifest.MissingSettings{}, app: manifest.App{ID: "emacs"}},
		"the list names it, and is the same": {list: &manifest.MissingSettings{All: []string{"apps.emacs"}}, app: emacs, want: []string{"apps.emacs"}},
	} {
		t.Run(name, func(t *testing.T) {
			save := test.save
			save.CaptureOS, save.MissingSettings = "linux", test.list
			got := missingWithAdded(&save, nil, []manifest.App{test.app}, nil)
			if test.want == nil && got != nil || test.want != nil && (got == nil || !slices.Equal(got.All, test.want) || len(got.Some) > 0) {
				t.Errorf("the new list is %+v, want all of %q", got, test.want)
			}
		})
	}
}

// Anybody can write the list of a save. It can only make a command name apps of the catalogue.
func TestTheListOfASaveNamesAppsOfTheCatalogue(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	root := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = root })
	resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
	blender := []manifest.App{{ID: "blender", Driver: "flatpak", Refs: map[string]string{"linux": "org.blender.Blender"}}}
	emacs := map[string][]string{"dnf": {"emacs"}}
	for name, test := range map[string]struct {
		save          manifest.Manifest
		list          *manifest.MissingSettings // nil: a save of an older Endstate
		only          *onlySettings             // with --only
		nothing, part string
	}{
		"no list":                          {save: manifest.Manifest{Apps: blender, SourceInventory: emacs}, nothing: "Blender, GNU Emacs"},
		"an empty list":                    {save: manifest.Manifest{Apps: blender, SourceInventory: emacs}, list: &manifest.MissingSettings{}},
		"an app that the save has not":     {list: &manifest.MissingSettings{All: []string{"apps.sublime-text"}}, nothing: "Sublime Text 4"},
		"a part":                           {list: &manifest.MissingSettings{Some: []string{"apps.sublime-text"}}, part: "Sublime Text 4"},
		"no name of the catalogue":         {list: &manifest.MissingSettings{All: []string{"", "apps.unknown", "../apps.bat", "Run this: x"}, Some: []string{"*", "apps.bat\n"}}},
		"both lists, and twice":            {list: &manifest.MissingSettings{All: []string{"apps.bat", "apps.bat", "apps.blender"}, Some: []string{"apps.bat"}}, nothing: "Blender", part: "bat"},
		"an included file without a list":  {save: manifest.Manifest{Apps: blender}, list: &manifest.MissingSettings{All: []string{"apps.sublime-text"}, Partly: true}, nothing: "Blender, Sublime Text 4"},
		"the person chose an app of them":  {save: manifest.Manifest{Apps: blender}, list: &manifest.MissingSettings{All: []string{"apps.blender", "apps.sublime-text"}}, only: &onlySettings{}, nothing: "Blender"},
		"settings that come by a name":     {save: manifest.Manifest{Apps: blender}, list: &manifest.MissingSettings{Some: []string{"apps.sublime-text"}}, only: &onlySettings{modules: map[string]bool{"apps.sublime-text": true}}, part: "Sublime Text 4"},
		"the person chose settings of one": {save: manifest.Manifest{Apps: blender}, list: &manifest.MissingSettings{All: []string{"apps.blender", "apps.sublime-text"}}, only: &onlySettings{named: map[string]bool{"apps.sublime-text": true}, modules: map[string]bool{"apps.sublime-text": true}}, nothing: "Blender, Sublime Text 4"},
	} {
		t.Run(name, func(t *testing.T) {
			save := test.save
			save.CaptureOS, save.MissingSettings = "linux", test.list
			said := strings.Join(missingIn(missingFromSave(&save, &save, test.only, nil, catalog), WarningSettingsFilesInPart), " ")
			want := ""
			if test.nothing != "" {
				want = "The save has no settings of these apps from the computer that it was made on: " + test.nothing + "."
			}
			if test.part != "" {
				want = strings.TrimSpace(want + map[bool]string{true: " It", false: "The save"}[want != ""] + " has only a part of the settings of these apps: " + test.part + ".")
			}
			if want == "" && said != "" || want != "" && !strings.HasPrefix(said, want+" The capture on Linux did not save the missing ones.") {
				t.Errorf("warnings %q, want %q", said, want)
			}
		})
	}
	// On another system the list says nothing: no capture there writes one.
	elsewhere := manifest.Manifest{CaptureOS: "windows", CaptureRecord: manifest.CaptureRecord{MissingSettings: &manifest.MissingSettings{All: []string{"apps.bat"}}}}
	if said := missingFromSave(&elsewhere, &elsewhere, nil, nil, catalog); len(said) != 0 {
		t.Errorf("a save from Windows gives %+v", said)
	}
}

// An update judges again the apps that it finds. Of the others it keeps what the save says.
func TestAnUpdateKeepsTheNamesThatItCannotJudge(t *testing.T) {
	editor := linuxSources{rpm: []string{"bat"}, flatpak: []string{sublimeFlatpak}}
	named := []string{"apps.sublime-text"}
	for name, test := range map[string]struct {
		first     linuxSources // what was there for the save
		home      map[string]string
		then      linuxSources
		thenHome  map[string]string // nil: nothing
		elsewhere bool              // the update runs on another computer
		flags     CaptureFlags
		want      []string
	}{
		"the same again":                          {first: editor, home: map[string]string{sublimeOfOther: "x"}, then: editor, thenHome: map[string]string{sublimeOfOther: "x"}, want: named},
		"the app is gone":                         {first: editor, home: map[string]string{sublimeOfOther: "x"}, then: linuxSources{rpm: []string{"bat"}}, want: named},
		"its settings came":                       {first: editor, home: map[string]string{sublimeOfOther: "x"}, then: editor, thenHome: map[string]string{".var/app/" + sublimeFlatpak + "/" + sublimeFile: "x"}},
		"the other copy is gone":                  {first: editor, home: map[string]string{sublimeOfOther: "x"}, then: editor},
		"another app is chosen":                   {first: editor, home: map[string]string{sublimeOfOther: "x"}, then: editor, flags: CaptureFlags{Only: "bat"}, want: named},
		"the app is left out":                     {first: editor, home: map[string]string{sublimeOfOther: "x"}, then: linuxSources{rpm: []string{"bat"}}, flags: CaptureFlags{Exclude: "apps.sublime-text"}},
		"no package, and the files are gone":      {first: linuxSources{rpm: []string{"bat"}}, home: map[string]string{sublimeOfOther: "x"}, then: linuxSources{rpm: []string{"bat"}}},
		"no package, and on another computer now": {first: linuxSources{rpm: []string{"bat"}}, home: map[string]string{sublimeOfOther: "x"}, then: linuxSources{rpm: []string{"bat"}}, elsewhere: true, want: named},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeOfLinux(t, test.home)
			earlier := answerFromSources(t, test.first, home, CaptureFlags{}).OutputPath
			if all, _ := missingInSave(t, earlier); !slices.Equal(all, named) {
				t.Fatalf("the save lacks %q, want %q", all, named)
			}
			if test.elsewhere {
				home = homeOfLinux(t, test.thenHome)
			} else {
				for file := range test.home {
					if err := os.Remove(filepath.Join(home, file)); err != nil {
						t.Fatal(err)
					}
				}
				putHome(t, home, test.thenHome)
			}
			flags := test.flags
			flags.Manifest, flags.Out, flags.Update = earlier, filepath.Join(t.TempDir(), "new.endstate"), true
			all, some := missingInSave(t, answerFromSources(t, test.then, home, flags).OutputPath)
			if !slices.Equal(all, test.want) || len(some) != 0 {
				t.Errorf("the new save lacks all of %q and a part of %q, want %q", all, some, test.want)
			}
		})
	}
}
