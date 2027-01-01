// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/discovery"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/portable"
)

// Each copy of an app has the files of its first start, and the one that the person uses has more. An empty
// folder is nothing.
func TestTheCopyInUseHasMoreFiles(t *testing.T) {
	type app struct {
		id, ref, name, folder string // below the place of the copy, with the files of a person
		flatpak, personal     string // the places
		first                 map[string]string
	}
	godot := app{id: "godot", ref: "org.godotengine.Godot", name: "Godot Engine", folder: "text_editor_themes/", flatpak: ".var/app/org.godotengine.Godot/config/godot/", personal: ".config/godot/"}
	krita := app{id: "krita", ref: "org.kde.krita", name: "Krita", folder: "brushes/", flatpak: ".var/app/org.kde.krita/data/krita/", personal: ".local/share/krita/",
		first: map[string]string{".var/app/org.kde.krita/config/kritarc": "newCursorStyle=1\n", ".config/kritarc": "newCursorStyle=2\n"}}
	const both, alone = " is installed twice, and both copies have settings files. The save has the settings of ", " is installed twice, and Endstate found settings only in "
	for _, app := range []app{godot, krita} {
		for name, test := range map[string]struct {
			flatpak, personal []string // files of a person
			empty             string   // a place with empty folders
			started           bool     // both copies have the files of a first start
			newer             string
			want, says        string
		}{
			"empty folders in the Flatpak":     {personal: []string{"own"}, empty: app.flatpak, want: "package", says: alone},
			"empty folders beside the package": {flatpak: []string{"own"}, empty: app.personal, want: "flatpak", says: alone},
			"a first start, more in one":       {personal: []string{"own"}, started: true, want: "package", says: both},
			"more in one, the other is newer":  {flatpak: []string{"one"}, personal: []string{"one", "two"}, newer: app.flatpak, want: "package", says: both},
			"as many, one newer":               {flatpak: []string{"one"}, personal: []string{"one"}, newer: app.personal, want: "package", says: both},
			"as many, as old":                  {flatpak: []string{"one"}, personal: []string{"one"}, want: "flatpak", says: both},
		} {
			if test.started && app.first == nil {
				continue // the catalogue reads no file of the first start of Godot
			}
			t.Run(app.id+", "+name, func(t *testing.T) {
				files := map[string]string{}
				for _, file := range test.flatpak {
					files[app.flatpak+app.folder+file+".x"] = "flatpak"
				}
				for _, file := range test.personal {
					files[app.personal+app.folder+file+".x"] = "package"
				}
				if test.started {
					for file, text := range app.first {
						files[file] = text
					}
				}
				home := homeOfLinux(t, files)
				if test.empty != "" {
					for _, folder := range []string{"text_editor_themes", "script_templates", "feature_profiles", "brushes", "patterns", "palettes/one"} {
						if err := os.MkdirAll(filepath.Join(home, test.empty, folder), 0o700); err != nil {
							t.Fatal(err)
						}
					}
				}
				if test.newer != "" {
					if err := os.Chtimes(filepath.Join(home, test.newer, app.folder, "one.x"), time.Now(), time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				_, warnings, save := captureFromSources(t, linuxSources{rpm: []string{app.id}, flatpak: []string{app.ref}}, home, CaptureFlags{})
				saved, _ := settingsInSave(t, save)
				for file, text := range saved {
					if strings.Contains(file, "/"+app.folder) && text != test.want {
						t.Errorf("%s is of the %s, want the %s", file, text, test.want)
					}
				}
				if len(saved) == 0 {
					t.Error("the save has no file")
				}
				used, beside := "the Flatpak", "the dnf package "+app.id
				if test.want == "package" {
					used, beside = beside, used
				}
				said := warnings["apps."+app.id]
				if len(said) != 1 || said[0].Code != WarningTwoCopiesInstalled || !strings.Contains(said[0].Message, app.name+test.says+used+". ") ||
					!strings.HasSuffix(said[0].Message, " If you use "+beside+", uninstall "+used+" and capture again.") ||
					strings.Contains(said[0].Message, "Those of "+beside+" stay") != (test.says == both) {
					t.Errorf("warnings %+v", said)
				}
			})
		}
	}
}

// missingIn gives the messages of the warning code without a module.
func missingIn(answer []CommandWarning, code string) (said []string) {
	for _, w := range answer {
		if w.Code == code && w.ModuleID == "" {
			said = append(said, w.Message)
		}
	}
	return said
}

// A module can name a place on Linux for some of its settings, or for none. The answer names these apps once.
func TestASaveOnLinuxNamesTheAppsOfWhichItHasNotAll(t *testing.T) {
	files := map[string]string{".config/bat/config": "--theme=x", ".emacs.d/init.el": "(x)", ".emacs.d/early-init.el": "(y)"}
	const next = " Endstate cannot save the missing ones on Linux. Copy what you need of them yourself. This list can lack an app that Endstate does not know."
	for name, test := range map[string]struct {
		sources linuxSources
		home    map[string]string
		flags   CaptureFlags
		want    string
	}{
		"all":                     {sources: linuxSources{rpm: []string{"bat"}}, home: files},
		"a part":                  {sources: linuxSources{rpm: []string{"bat", "emacs"}}, home: files, want: "The save has only a part of the settings of these apps: Emacs."},
		"a part that is not here": {sources: linuxSources{rpm: []string{"emacs"}}, home: map[string]string{".config/bat/config": "x"}, want: "The save has no settings of these apps from this computer: Emacs."},
		"nothing":                 {sources: linuxSources{flatpak: []string{"org.blender.Blender", "io.beekeeperstudio.Studio"}}, want: "The save has no settings of these apps from this computer: Beekeeper Studio, Blender."},
		"nothing installs them":   {sources: linuxSources{flatpak: []string{"org.claws_mail.Claws-Mail", "org.wezfurlong.wezterm"}}, want: "The save has no settings of these apps from this computer: Claws Mail, WezTerm."},
		"and as a package":        {sources: linuxSources{rpm: []string{"wezterm"}}, home: map[string]string{".wezterm.lua": "return {}"}, want: "The save has no settings of these apps from this computer: WezTerm."},
		"both":                    {sources: linuxSources{rpm: []string{"emacs"}, flatpak: []string{"org.blender.Blender"}}, home: files, want: "The save has no settings of these apps from this computer: Blender. It has only a part of the settings of these apps: Emacs."},
		"preferences are all":     {sources: linuxSources{flatpak: []string{"com.obsproject.Studio"}}, home: map[string]string{".var/app/com.obsproject.Studio/config/obs-studio/user.ini": "[BasicWindow]\nSysTrayEnabled=true\n"}},
		"nothing to save":         {sources: linuxSources{flatpak: []string{"net.ankiweb.Anki"}}},
		"the app is left out":     {sources: linuxSources{flatpak: []string{"org.blender.Blender", "net.ankiweb.Anki"}}, flags: CaptureFlags{Exclude: "apps.blender"}},
		"another app is chosen":   {sources: linuxSources{rpm: []string{"bat"}, flatpak: []string{"org.blender.Blender"}}, home: files, flags: CaptureFlags{Only: "bat"}},
	} {
		t.Run(name, func(t *testing.T) {
			said := missingIn(answerFromSources(t, test.sources, homeOfLinux(t, test.home), test.flags).Warnings, WarningSettingsFilesInPart)
			if want := test.want + next; test.want == "" && len(said) != 0 || test.want != "" && (len(said) != 1 || strings.ReplaceAll(said[0], "GNU Emacs", "Emacs") != want) {
				t.Errorf("warnings %q, want %q", said, test.want)
			}
		})
	}
}

// Somebody who opens a save from Linux reads the same names as the person who made it, whichever command and
// whichever system that is.
func TestEachCommandNamesTheAppsOfASaveWithoutTheirSettings(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home := homeOfLinux(t, map[string]string{".config/bat/config": "--theme=x", ".emacs.d/init.el": "(x)", ".emacs.d/early-init.el": "(y)"})
	captured := answerFromSources(t, linuxSources{rpm: []string{"bat", "emacs", "wezterm"}, flatpak: []string{"org.blender.Blender", "org.claws_mail.Claws-Mail"}}, home, CaptureFlags{})
	const lists = "The save has no settings of these apps from this computer: Blender, Claws Mail, WezTerm. It has only a part of the settings of these apps: GNU Emacs. "
	said := missingIn(captured.Warnings, WarningSettingsFilesInPart)
	if len(said) != 1 || !strings.HasPrefix(said[0], lists) {
		t.Fatalf("the capture says %q, want %q", said, lists)
	}
	elsewhere := strings.NewReplacer("from this computer", "from the computer that it was made on",
		"Endstate cannot save the missing ones on Linux.", "The capture on Linux did not save the missing ones.", "of them yourself.", "of them yourself from there.")
	_, next, _ := strings.Cut(said[0], "GNU Emacs. ")
	save := unpacked(t, captured.OutputPath)
	mf, err := manifest.LoadManifest(save)
	if err != nil {
		t.Fatal(err)
	}
	row := func(identity string) string {
		for _, app := range mf.Apps {
			if modules.PackageIdentity("linux", app.Driver, app.Refs["linux"]) == identity {
				return app.ID
			}
		}
		t.Fatalf("the save has no %s: %+v", identity, mf.Apps)
		return ""
	}
	fromWindows := writeTempManifest(t, `{"version":1,"name":"from-windows","captureOs":"windows","apps":[{"id":"blender","refs":{"windows":"BlenderFoundation.Blender"}}]}`)
	for name, test := range map[string]struct{ file, only, want string }{
		"everything":               {file: save, want: elsewhere.Replace(said[0])},
		"an app with its settings": {file: save, only: row("linux::bat")},
		"an app without them":      {file: save, only: row("linux:flatpak:org.blender.Blender"), want: elsewhere.Replace("The save has no settings of these apps from this computer: Blender. " + next)},
		"a save from Windows":      {file: fromWindows},
	} {
		for command, run := range commandsThatOpen(test.file, test.only) {
			t.Run(name+", "+command, func(t *testing.T) {
				linuxHost{catalog: catalog, present: []string{"bat"}}.use(t)
				warnings, e := run()
				if e != nil {
					t.Fatalf("%+v", e)
				}
				if said := missingIn(warnings, WarningSettingsFilesInPart); test.want == "" && len(said) != 0 || test.want != "" && (len(said) != 1 || said[0] != test.want) {
					t.Errorf("warnings %q, want %q", said, test.want)
				}
			})
		}
	}
}

// commandsThatOpen gives each command that reads the save file, by its name. Only the first changes something.
func commandsThatOpen(file, only string) map[string]func() ([]CommandWarning, *envelope.Error) {
	commands := map[string]func() ([]CommandWarning, *envelope.Error){
		"apply, not a preview": func() ([]CommandWarning, *envelope.Error) {
			raw, e := RunApply(ApplyFlags{Manifest: file, Only: only})
			if e != nil {
				return nil, e
			}
			return raw.(*ApplyResult).Warnings, nil
		},
	}
	for _, target := range []string{"", "linux", "windows"} {
		commands["plan "+target] = func() ([]CommandWarning, *envelope.Error) {
			raw, e := RunPlan(PlanFlags{Manifest: file, Target: target, Only: only})
			if e != nil {
				return nil, e
			}
			return raw.(*PlanResult).Warnings, nil
		}
	}
	for label, settings := range map[string]bool{"apply": false, "apply with settings": true} {
		commands[label] = func() ([]CommandWarning, *envelope.Error) {
			raw, e := RunApply(ApplyFlags{Manifest: file, Only: only, EnableRestore: settings, DryRun: true})
			if e != nil {
				return nil, e
			}
			return raw.(*ApplyResult).Warnings, nil
		}
	}
	if only == "" {
		commands["restore"] = func() ([]CommandWarning, *envelope.Error) {
			raw, e := RunRestore(RestoreFlags{Manifest: file, EnableRestore: true, DryRun: true})
			if e != nil {
				return nil, e
			}
			return raw.(*RestoreData).Warnings, nil
		}
	}
	return commands
}

// What a save has of an app decides what its warning says, in whichever part of the save that is.
func TestAPartOfTheSettingsIsAPartInEachFormOfASave(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	root := resolveRepoRootFn
	t.Cleanup(func() { resolveRepoRootFn = root })
	resolveRepoRootFn = func() string { return filepath.Join("..", "..", "..") }
	emacs := manifest.Manifest{CaptureOS: "linux", SourceInventory: map[string][]string{"dnf": {"emacs"}}}
	wezterm := manifest.Manifest{CaptureOS: "linux", Apps: []manifest.App{{ID: "wezterm", Driver: "flatpak", Refs: map[string]string{"linux": "org.wezfurlong.wezterm"}}}}
	home := func(settings *manifest.HomeManagerSettings, config string) *manifest.HomeManagerConfig {
		return &manifest.HomeManagerConfig{Config: config, Settings: settings}
	}
	for name, test := range map[string]struct {
		save   manifest.Manifest
		change func(save *manifest.Manifest)
		want   string
	}{
		"nothing":                     {save: emacs, want: "nothing"},
		"its files":                   {save: emacs, change: func(save *manifest.Manifest) { save.Restore = []manifest.RestoreEntry{{FromModule: "apps.emacs"}} }, want: "part"},
		"the files of another app":    {save: emacs, change: func(save *manifest.Manifest) { save.Restore = []manifest.RestoreEntry{{FromModule: "apps.bat"}} }, want: "nothing"},
		"its files, for another host": {save: emacs, change: func(save *manifest.Manifest) { save.DroppedModules = []string{"apps.emacs"} }, want: "part"},
		"a preference":                {save: emacs, change: func(save *manifest.Manifest) { save.Settings = []manifest.PortableSetting{{ModuleID: "apps.emacs"}} }, want: "part"},
		"no settings of a Flatpak":    {save: wezterm, want: "nothing"},
		"a program of Home Manager": {save: wezterm, change: func(save *manifest.Manifest) {
			save.HomeManager = home(&manifest.HomeManagerSettings{Wezterm: &manifest.WeztermSettings{}}, "")
		}, want: "part"},
		"the same, for another host": {save: wezterm, change: func(save *manifest.Manifest) {
			save.DroppedHome = home(&manifest.HomeManagerSettings{Programs: map[string]any{"wezterm": map[string]any{"enable": true}}}, "")
		}, want: "part"},
		"a file of Home Manager": {save: wezterm, change: func(save *manifest.Manifest) {
			save.HomeManager = home(&manifest.HomeManagerSettings{Files: map[string]string{".config/wezterm/wezterm.lua": "files/wezterm.lua"}}, "")
		}, want: "part"},
		"a file of another app": {save: wezterm, change: func(save *manifest.Manifest) {
			save.HomeManager = home(&manifest.HomeManagerSettings{Files: map[string]string{".config/wezterm-notes": "files/notes"}}, "")
		}, want: "nothing"},
		"a configuration of the person": {save: wezterm, change: func(save *manifest.Manifest) { save.HomeManager = home(nil, "./home.nix") }, want: "part"},
	} {
		t.Run(name, func(t *testing.T) {
			save := test.save
			if test.change != nil {
				test.change(&save)
			}
			name := "WezTerm"
			if len(save.Apps) == 0 {
				name = "GNU Emacs"
			}
			said := strings.Join(missingIn(missingFromSave(&save, &save, nil, save.HomeManager, catalog), WarningSettingsFilesInPart), " ")
			if got := listWith(said, name); got != test.want {
				t.Errorf("%s: %s, want %s: %q", name, got, test.want, said)
			}
		})
	}
}

// listWith says in which list of the warning name is: that of the apps without settings, or with a part of them.
func listWith(said, name string) string {
	nothing, part, _ := strings.Cut(strings.ReplaceAll(said, "The save has only a part", "It has only a part"), "It has only a part")
	switch {
	case strings.Contains(part, name):
		return "part"
	case strings.Contains(nothing, name):
		return "nothing"
	}
	return "complete"
}

// otherCopies begins the warning about settings that no known copy of their app reads.
const otherCopies = "Endstate found settings of these apps that are not in the save: "

// Settings of an app that came without a package, such as by cargo or as an AppImage, are named.
func TestSettingsWithoutAKnownPackageAreNamed(t *testing.T) {
	home := map[string]string{
		".config/bat/config": "--theme=x", ".config/helix/config.toml": "theme = \"x\"", ".config/obs-studio/user.ini": "[BasicWindow]\nSysTrayEnabled=true\n",
		".config/alacritty/notes.txt": "no file of the module",
	}
	for name, test := range map[string]struct {
		rpm   []string
		flags CaptureFlags
		want  string
	}{
		"three apps":            {rpm: []string{"hello"}, want: otherCopies + "bat, Helix, OBS Studio. No installed copy that Endstate knows reads these files."},
		"one has its package":   {rpm: []string{"hello", "bat"}, want: otherCopies + "Helix, OBS Studio. "},
		"they are left out":     {rpm: []string{"hello"}, flags: CaptureFlags{Exclude: "apps.helix,apps.obs-studio"}, want: otherCopies + "bat. "},
		"other apps are chosen": {rpm: []string{"hello", "bat"}, flags: CaptureFlags{Only: "bat"}},
	} {
		t.Run(name, func(t *testing.T) {
			said := missingIn(answerFromSources(t, linuxSources{rpm: test.rpm}, homeOfLinux(t, home), test.flags).Warnings, "setting_owner_unavailable")
			if test.want == "" && len(said) != 0 || test.want != "" && (len(said) != 1 || !strings.HasPrefix(said[0], test.want)) {
				t.Errorf("warnings %q, want %q", said, test.want)
			}
		})
	}
}

// A copy that Endstate knows can be there unused, beside the one that the person uses. Each place where a copy
// of the app can keep its settings counts, whatever is installed.
func TestAKnownCopyDoesNotHideTheOneInUse(t *testing.T) {
	const (
		user        = "config/sublime-text/Packages/User/Preferences.sublime-settings"
		sublime     = ".var/app/com.sublimehq.SublimeText/" + user
		player      = "config/vlc/vlc-qt-interface.conf"
		vlc         = ".var/app/org.videolan.VLC/" + player
		olderOfOBS  = "[General]\nLastVersion=503316480\n"
		unknownCopy = "Visual Studio Code is installed from a source that Endstate does not know"
	)
	editor, media := linuxSources{flatpak: []string{"com.sublimehq.SublimeText"}}, linuxSources{flatpak: []string{"org.videolan.VLC"}}
	for name, test := range map[string]struct {
		sources linuxSources
		home    map[string]string
		links   map[string]string
		flags   CaptureFlags
		want    string // the apps of the warning
		saved   string // the text of the file of Sublime Text in the save
		own     string // a warning for Visual Studio Code alone
	}{
		"the Flatpak was never used":             {sources: editor, home: map[string]string{"." + user: "vendor"}, want: "Sublime Text 4"},
		"both have settings":                     {sources: editor, home: map[string]string{sublime: "flatpak", "." + user: "vendor"}, want: "Sublime Text 4", saved: "flatpak"},
		"only the Flatpak has settings":          {sources: editor, home: map[string]string{sublime: "flatpak"}, saved: "flatpak"},
		"no copy has settings":                   {sources: editor, home: map[string]string{".config/sublime-text/notes.txt": "no file of the module"}},
		"both are one folder":                    {sources: editor, home: map[string]string{sublime: "flatpak"}, links: map[string]string{".config/sublime-text": "../.var/app/com.sublimehq.SublimeText/config/sublime-text"}, saved: "flatpak"},
		"a snap with its own folder":             {sources: editor, home: map[string]string{"snap/sublime-text/12/." + user: "snap"}, links: map[string]string{"snap/sublime-text/current": "12"}, want: "Sublime Text 4"},
		"another Flatpak of the app":             {sources: editor, home: map[string]string{".var/app/org.example.Editor/" + user: "other"}, want: "Sublime Text 4"},
		"the app is chosen":                      {sources: linuxSources{flatpak: threeFlatpaks}, home: map[string]string{".config/Code/User/keybindings.json": "[]"}, flags: CaptureFlags{Only: "vscode"}, want: "Visual Studio Code"},
		"an app with preferences is chosen":      {sources: linuxSources{flatpak: threeFlatpaks}, home: map[string]string{".config/keepassxc/keepassxc.ini": "[GUI]\n", ".config/obs-studio/user.ini": "x"}, flags: CaptureFlags{Only: "keepassxc"}, want: "KeePassXC"},
		"another app is chosen":                  {sources: linuxSources{rpm: []string{"bat"}, flatpak: editor.flatpak}, home: map[string]string{"." + user: "vendor"}, flags: CaptureFlags{Only: "bat"}},
		"the app is left out":                    {sources: editor, home: map[string]string{"." + user: "vendor"}, flags: CaptureFlags{Exclude: "apps.sublime-text"}},
		"preferences, an unused Flatpak":         {sources: media, home: map[string]string{"." + player: "[MainWindow]\n"}, want: "VLC Media Player"},
		"preferences, both":                      {sources: media, home: map[string]string{vlc: "[MainWindow]\n", "." + player: "[MainWindow]\n"}, want: "VLC Media Player"},
		"preferences, only the Flatpak":          {sources: media, home: map[string]string{vlc: "[MainWindow]\n"}},
		"preferences, a snap":                    {sources: media, home: map[string]string{"snap/vlc/12/." + player: "[MainWindow]\n"}, links: map[string]string{"snap/vlc/current": "12"}, want: "VLC Media Player"},
		"preferences, and a file for others":     {sources: media, home: map[string]string{"." + player: "[MainWindow]\n"}, flags: CaptureFlags{Share: true, Only: "org.videolan.VLC"}},
		"two known copies and a snap":            {sources: linuxSources{rpm: []string{"vlc"}, flatpak: media.flatpak}, home: map[string]string{vlc: "x", "." + player: "x", "snap/vlc/common/." + player: "x"}, want: "VLC Media Player"},
		"two known copies":                       {sources: linuxSources{rpm: []string{"vlc"}, flatpak: media.flatpak}, home: map[string]string{vlc: "x", "." + player: "x"}},
		"an older file of another copy":          {sources: linuxSources{flatpak: []string{"com.obsproject.Studio"}}, home: map[string]string{".config/obs-studio/global.ini": olderOfOBS}, want: "OBS Studio"},
		"an older file of the known copy":        {sources: linuxSources{rpm: []string{"obs-studio"}}, home: map[string]string{".config/obs-studio/global.ini": olderOfOBS}},
		"a Flatpak that Endstate installs never": {sources: linuxSources{flatpak: []string{"io.neovim.nvim"}}, home: map[string]string{".var/app/io.neovim.nvim/config/nvim/init.lua": "x"}, want: "Neovim"},
		"the package is another program":         {sources: linuxSources{arch: []string{"code"}}, home: map[string]string{".config/Code/User/keybindings.json": "[]"}, own: unknownCopy},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeOfLinux(t, test.home)
			for link, to := range test.links {
				if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(home, link)), 0o700), os.Symlink(to, filepath.Join(home, link))); err != nil {
					t.Fatal(err)
				}
			}
			answer := answerFromSources(t, test.sources, home, test.flags)
			said := missingIn(answer.Warnings, "setting_owner_unavailable")
			if test.want == "" && len(said) != 0 || test.want != "" && (len(said) != 1 || !strings.HasPrefix(said[0], otherCopies+test.want+". ")) {
				t.Errorf("warnings %q, want %q", said, test.want)
			}
			files, _ := settingsInSave(t, answer.OutputPath)
			if got := files["configs/sublime-text/Preferences.sublime-settings"]; got != test.saved {
				t.Errorf("the save has %q, want %q", got, test.saved)
			}
			own := slices.DeleteFunc(slices.Clone(answer.Warnings), func(w CommandWarning) bool {
				return w.ModuleID != "apps.vscode" || w.Code != "setting_owner_unavailable"
			})
			if test.own == "" && len(own) != 0 || test.own != "" && (len(own) != 1 || !strings.Contains(own[0].Message, test.own)) {
				t.Errorf("warnings of one app %+v, want %q", own, test.own)
			}
		})
	}
}

// linuxPackage gives a package on Linux of the app of m, also where m has no way to install it.
func linuxPackage(m *modules.Module) (app manifest.App, ok bool) {
	app = manifest.App{ID: strings.TrimPrefix(m.ID, "apps."), Installed: true}
	if p := m.PlatformFor(modules.PlatformLinux); p != nil && p.Install != nil && p.Install.Ref != "" {
		app.Driver, app.Refs = p.Install.Driver, map[string]string{"linux": p.Install.Ref}
		return app, true
	}
	for _, identity := range m.ProgramIdentities() {
		if driverAndRef, linux := strings.CutPrefix(identity, "linux:"); linux {
			name, ref, _ := strings.Cut(driverAndRef, ":")
			app.Driver, app.Refs = name, map[string]string{"linux": ref}
			return app, true
		}
	}
	return app, false
}

// Each module that carries settings on another system and has a known package on Linux is complete, or the
// answer names it: as a part, or as an app without settings. A command that opens the save says the same. The
// files of each app that is there without a package are named too, and those of another copy beside a Flatpak
// that nobody uses.
func TestEveryModuleIsCompleteOrNamed(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, id := range []string{"claws-mail", "wezterm", "kleopatra", "lmms", "cemu", "bash-profile", "ssh-config"} {
		if app, ok := linuxPackage(catalog["apps."+id]); !ok {
			t.Errorf("no package on Linux is known for %s: %+v", id, app)
		}
	}
	for id, m := range catalog {
		app, ok := linuxPackage(m)
		if !ok {
			continue
		}
		// What the module declares, read from its text.
		files, placed, other, lacks, here := 0, []string{}, 0, 0, 0
		if m.Capture != nil {
			other = len(m.Capture.RegistryKeys) + len(m.Capture.RegistryValues)
			for _, file := range m.Capture.Files {
				if at := file.Across["linux"]; at != "" {
					if len(file.IncludeGlobs) > 0 {
						at += "/" + strings.ReplaceAll(file.IncludeGlobs[0], "*", "a")
					}
					placed = append(placed, at)
				} else if m.Secrets == nil || !slices.ContainsFunc(m.Secrets.Files, func(secret string) bool { // the file, or all of its folder
					folder, all := strings.CutSuffix(secret, "**")
					return secret == file.Source || all && strings.HasPrefix(file.Source, folder)
				}) {
					files++
				}
			}
		}
		if m.Config != nil {
			other += len(m.Config.Sets)
		}
		preference := ""
		for _, def := range m.PortableSettings {
			if target, ok := def.Targets["linux"]; ok {
				here++
				preference = max(preference, target.File)
			} else {
				lacks++
			}
		}
		if m.EffectiveSchemaVersion() == 3 {
			_, windows := m.Platforms["windows"]
			if linux := m.Platforms["linux"]; linux.Config == nil && linux.Capture == nil && windows && (m.Platforms["windows"].Config != nil || m.Platforms["windows"].Capture != nil) {
				other++
			} else {
				here++
			}
		}
		want := "complete"
		switch {
		case files+other+lacks == 0:
		case len(placed)+here == 0:
			want = "nothing"
		default:
			want = "part"
		}
		kinds[want]++

		home := homeOfLinux(t, nil)
		t.Setenv("HOME", home)
		for _, at := range append(placed, preference) {
			if at != "" {
				putFile(t, filepath.Join(home, strings.NewReplacer("${xdg.config}", ".config", "${xdg.data}", ".local/share", "~/", "").Replace(at)), "x")
			}
		}
		withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{}}, nil }, fakeHostPackages{manager: distro.DNF})
		ask := func(apps ...manifest.App) settingsAnswer {
			request := captureConfigFinalizeRequest{Platform: modules.PlatformLinux, Apps: apps, Copies: &installedCopies{listing: discovery.SourceSucceeded, flatpaks: map[string]string{app.Refs["linux"]: "1"}}}
			_, _, answer := copiedFiles(request, catalog, modules.FilterCatalogForPlatform(catalog, modules.PlatformLinux))
			return answer
		}
		name := resolveModuleDisplayName(m)
		said := strings.Join(missingIn(ask(app).warnings, WarningSettingsFilesInPart), " ")
		got := listWith(said, name)
		if got != want && !(want != "complete" && sharesItsApp(catalog, m)) {
			t.Errorf("%s: %s, want %s: %q", id, got, want, said)
		}
		opens := func(answer settingsAnswer) string { // who opens a save of this answer, whatever else it holds
			save := manifest.Manifest{CaptureOS: "linux", Apps: []manifest.App{app}, CaptureRecord: manifest.CaptureRecord{MissingSettings: &answer.missing}}
			return listWith(strings.Join(missingIn(missingFromSave(&save, &save, nil, nil, catalog), WarningSettingsFilesInPart), " "), name)
		}
		if opened := opens(ask(app)); opened != got {
			t.Errorf("%s: %s, but who opens the save reads that it is %s", id, got, opened)
		}
		// A save of an older Endstate has no list, and the catalogue answers.
		save := manifest.Manifest{CaptureOS: "linux", Apps: []manifest.App{app}}
		if got == "part" {
			save.ConfigModules = []string{id}
		}
		if opened := strings.Join(missingIn(missingFromSave(&save, &save, nil, nil, catalog), WarningSettingsFilesInPart), " "); listWith(opened, name) != got {
			t.Errorf("%s: %s, but who opens a save without the list reads %q", id, got, opened)
		}
		if m.EffectiveSchemaVersion() != 3 && len(placed) > 0 {
			answer := ask()
			if said := missingIn(answer.warnings, "setting_owner_unavailable"); len(said) != 1 || !strings.Contains(said[0], name) || opens(answer) == "complete" {
				t.Errorf("%s: its files without a package are not named: %q, and who opens the save reads that it is %s", id, said, opens(answer))
			}
		}

		// The Flatpak is there and not used. Another copy has the same files in the folders of the person.
		home, unused := homeOfLinux(t, nil), false
		t.Setenv("HOME", home)
		for _, at := range append(placed, preference) {
			if file, ok := portable.PersonalPath(home, strings.TrimPrefix(at, "~/")); ok {
				putFile(t, file, "x")
				unused = true
			}
		}
		// One that the Flatpak takes over at its first start has the warning about that start.
		if unused && !portable.OlderFileWaits(home, m, true) {
			answer := ask(app)
			if said := missingIn(answer.warnings, "setting_owner_unavailable"); len(said) != 1 || !strings.Contains(said[0], name) || opens(answer) == "complete" {
				t.Errorf("%s: the files of another copy beside an unused Flatpak are not named: %q, and who opens the save reads that it is %s", id, said, opens(answer))
			}
		}
	}
	if kinds["complete"] == 0 || kinds["part"] == 0 || kinds["nothing"] == 0 {
		t.Errorf("the catalogue has not every kind: %v", kinds)
	}
}

// sharesItsApp reports another module for the same package that saves something on Linux.
func sharesItsApp(catalog map[string]*modules.Module, m *modules.Module) bool {
	for _, other := range catalog {
		if some, _ := other.SavesOn("linux"); some && other.ID != m.ID && slices.ContainsFunc(other.ProgramIdentities(), func(identity string) bool { return slices.Contains(m.ProgramIdentities(), identity) }) {
			return true
		}
	}
	return false
}
