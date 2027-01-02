// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// settingsInSave gives the files below configs/ of a save, and the entries that restore them as
// "module type source to target".
func settingsInSave(t *testing.T, save string) (files map[string]string, entries []string) {
	t.Helper()
	archive, err := zip.OpenReader(save)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	files = map[string]string{}
	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, "configs/") || strings.HasSuffix(file.Name, "/") {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name] = string(data)
	}
	mf, err := manifest.LoadManifest(unpacked(t, save))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range mf.Restore {
		entries = append(entries, entry.FromModule+" "+entry.Type+" "+entry.Source+" to "+entry.Target)
	}
	return files, entries
}

// unpacked gives the manifest of a save beside its files.
func unpacked(t *testing.T, save string) string {
	t.Helper()
	path, err := bundle.ExtractBundle(save)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })
	return path
}

// homeOfLinux is an invented home folder without XDG folders of its own.
func homeOfLinux(t *testing.T, files map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the folders of the XDG specification have no place on Windows")
	}
	loader := loadCaptureModuleCatalogFn
	loadCaptureModuleCatalogFn = modules.GetCatalogWithDiagnostics
	t.Cleanup(func() { loadCaptureModuleCatalogFn = loader })
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	putHome(t, home, files)
	sameAge(t, home)
	return home
}

// sameAge gives every file below home one time, so that no copy of an app has the newer one.
func sameAge(t *testing.T, home string) {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := filepath.WalkDir(home, func(path string, _ os.DirEntry, err error) error {
		return errors.Join(err, os.Chtimes(path, at, at))
	}); err != nil {
		t.Fatal(err)
	}
}

const codeFlatpak = ".var/app/com.visualstudio.code/config/Code/User/"

func TestASaveOnLinuxHasTheFilesOfTheCopyThatIsThere(t *testing.T) {
	both := map[string]string{
		codeFlatpak + "keybindings.json":     "flatpak",
		".config/Code/User/keybindings.json": "package",
	}
	for name, test := range map[string]struct {
		sources linuxSources
		home    map[string]string
		flags   CaptureFlags
		want    map[string]string // files of the save
		warning string            // its code, and a text in it
	}{
		"the Flatpak":                        {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}}, home: both, want: map[string]string{"configs/vscode/keybindings.json": "flatpak"}},
		"a package":                          {sources: linuxSources{rpm: []string{"code"}}, home: both, want: map[string]string{"configs/vscode/keybindings.json": "package"}},
		"a package that only is here":        {sources: linuxSources{rpm: []string{"bat"}}, home: map[string]string{".config/bat/config": "--theme=x"}, want: map[string]string{"configs/bat/config": "--theme=x"}},
		"a package that PackageKit installs": {sources: linuxSources{rpm: []string{"alacritty"}}, home: map[string]string{".config/alacritty/alacritty.toml": "[font]"}, want: map[string]string{"configs/alacritty/alacritty.toml": "[font]"}},
		"both": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, rpm: []string{"code"}}, home: both,
			want: map[string]string{"configs/vscode/keybindings.json": "flatpak"}, warning: "two_copies_installed the dnf package code"},
		"both, and the Flatpak was never used": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, rpm: []string{"code"}},
			home: map[string]string{".config/Code/User/keybindings.json": "package"}, want: map[string]string{"configs/vscode/keybindings.json": "package"}, warning: "two_copies_installed found settings only in the dnf package code"},
		"no app, only its files": {sources: linuxSources{rpm: []string{"hello"}}, home: both, want: map[string]string{}},
		"the app is named and not there": {sources: linuxSources{rpm: []string{"hello", "bat"}}, home: both, flags: CaptureFlags{Only: "apps.vscode,bat"},
			want: map[string]string{}, warning: "setting_owner_unavailable None of the apps of this save is a copy of Visual Studio Code"},
		"only the settings are chosen": {sources: linuxSources{rpm: []string{"bat"}, flatpak: []string{"com.visualstudio.code"}}, home: both, flags: CaptureFlags{Only: "apps.vscode,bat"},
			want: map[string]string{}, warning: "setting_owner_unavailable If Endstate lists Visual Studio Code, choose it too."},
		"the packages cannot be read": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, rpm: []string{"code"}, hostFails: true}, home: both,
			want: map[string]string{"configs/vscode/keybindings.json": "flatpak"}},
	} {
		t.Run(name, func(t *testing.T) {
			release := hostReleaseFn
			t.Cleanup(func() { hostReleaseFn = release })
			hostReleaseFn = func() (distro.Release, error) {
				return distro.Release{ID: "fedora", Version: "45", Manager: distro.DNF}, nil
			}
			_, warnings, save := captureFromSources(t, test.sources, homeOfLinux(t, test.home), test.flags)
			files, entries := settingsInSave(t, save)
			if !maps.Equal(files, test.want) {
				t.Errorf("files = %q, want %q", files, test.want)
			}
			if len(entries) < len(test.want) {
				t.Errorf("entries = %q", entries)
			}
			for _, entry := range entries { // the place that the module declares, whatever copy was read
				if strings.Contains(entry, "keybindings") && !strings.HasSuffix(entry, " to ~/"+codeFlatpak+"keybindings.json") {
					t.Errorf("entry = %s", entry)
				}
			}
			code, text, _ := strings.Cut(test.warning, " ")
			found := false
			for _, w := range slices.Concat(warnings["apps.vscode"], warnings["apps.bat"], warnings["apps.alacritty"]) {
				found = found || w.Code == code && strings.Contains(w.Message, text)
				if test.warning == "" {
					t.Errorf("warning = %+v", w)
				}
			}
			if test.warning != "" && !found {
				t.Errorf("no warning %q in %+v", test.warning, warnings)
			}
		})
	}
}

func TestASaveOnLinuxWritesNoShortForm(t *testing.T) {
	home := homeOfLinux(t, map[string]string{"own/bat/config": "--theme=x", "own/bat/themes/night.tmTheme": "<plist/>", "own/bat/themes/cache/metadata.yaml": "state"})
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "own"))
	_, _, save := captureFromSources(t, linuxSources{rpm: []string{"bat"}}, home, CaptureFlags{})
	files, entries := settingsInSave(t, save)
	if want := map[string]string{"configs/bat/config": "--theme=x", "configs/bat/themes/night.tmTheme": "<plist/>"}; !maps.Equal(files, want) {
		t.Errorf("files = %q", files)
	}
	for _, want := range []string{"apps.bat copy ./configs/bat/config to ~/.config/bat/config", "apps.bat copy ./configs/bat/themes to ~/.config/bat/themes"} {
		if !slices.Contains(entries, want) {
			t.Errorf("no %q in %q", want, entries)
		}
	}
}

// A person can have an entry of their own for a file that a module covers now. The file is in
// the save once, whichever way the entry spells the place, and an entry for another file stays.
func TestAnUpdateOnLinuxHasAFileOfThePersonOnce(t *testing.T) {
	for name, test := range map[string]struct {
		target string
		moved  bool // XDG_CONFIG_HOME
		stays  bool
	}{
		"the spelling of the save":       {target: "~/.config/bat/config"},
		"the short form":                 {target: "${xdg.config}/bat/config"},
		"the short form, moved":          {target: "${xdg.config}/bat/config", moved: true},
		"the default folder, moved away": {target: "~/.config/bat/config", moved: true, stays: true},
		"another file":                   {target: "~/.config/bat/mine", stays: true},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeOfLinux(t, map[string]string{".config/bat/config": "now", "own/bat/config": "now"})
			if test.moved {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "own"))
			}
			sources := linuxSources{rpm: []string{"bat"}}
			folder := t.TempDir()
			putHome(t, folder, map[string]string{"configs/mine/config": "earlier", "manifest.jsonc": `{"version":1,"name":"earlier","captureOs":"linux",
				"apps":[{"id":"bat","refs":{"linux":"bat"}}],"restore":[{"type":"copy","source":"./configs/mine/config","target":"` + test.target + `"}]}`})
			_, _, save := captureFromSources(t, sources, home, CaptureFlags{Manifest: filepath.Join(folder, "manifest.jsonc"), Out: filepath.Join(t.TempDir(), "new.endstate"), Update: true})
			files, entries := settingsInSave(t, save)
			if files["configs/bat/config"] != "now" {
				t.Errorf("files = %q", files)
			}
			if own := slices.ContainsFunc(entries, func(entry string) bool { return strings.HasPrefix(entry, " copy") }); own != test.stays {
				t.Errorf("the entry of the person stays: %v, in %q", own, entries)
			}
		})
	}
}

// A save spells a place below ~/.config. On a computer with another XDG_CONFIG_HOME the app reads
// the file there, so it goes there, its row has its module, and the undo takes it back.
func TestASaveFromLinuxFollowsTheFoldersOfThisComputer(t *testing.T) {
	_, _, save := captureFromSources(t, linuxSources{rpm: []string{"bat"}}, homeOfLinux(t, map[string]string{".config/bat/config": "saved"}), CaptureFlags{})
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	save = unpacked(t, save)
	for name, flags := range map[string]ApplyFlags{"everything": {}, "the module": {RestoreFilter: "apps.bat"}, "the app": {Only: "apps.bat"}} {
		t.Run(name, func(t *testing.T) {
			home := linuxHost{catalog: catalog, present: []string{"bat"}}.use(t) // its XDG_CONFIG_HOME is ~/settings
			putHome(t, home, map[string]string{"settings/bat/config": "here"})
			flags.Manifest, flags.EnableRestore, flags.DryRun = save, true, true
			raw, e := RunApply(flags)
			if e != nil {
				t.Fatalf("%+v", e)
			}
			rows := raw.(*ApplyResult).RestoreEntries
			if len(rows) == 0 || rows[0].Module != "apps.bat" || rows[0].Target != filepath.Join(home, "settings", "bat", "config") {
				t.Errorf("rows %+v", rows)
			}
			flags.DryRun = false
			if _, e := RunApply(flags); e != nil {
				t.Fatalf("%+v", e)
			}
			if got := readTree(t, home); got["settings/bat/config"] != "saved" || got[".config/bat/config"] != "" {
				t.Errorf("files %v", got)
			}
			if _, e := RunRevert(RevertFlags{}); e != nil {
				t.Fatal(e)
			}
			if got := readTree(t, home); got["settings/bat/config"] != "here" {
				t.Errorf("after the undo %v", got)
			}
		})
	}
}

// The save names the place in the Flatpak. On the next Linux computer the files go to the copy
// that is there.
func TestASaveFromLinuxGoesToTheCopyOfTheNextComputer(t *testing.T) {
	_, _, save := captureFromSources(t, linuxSources{rpm: []string{"code"}}, homeOfLinux(t, map[string]string{".config/Code/User/keybindings.json": "[]"}), CaptureFlags{})
	save = unpacked(t, save)
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for place, host := range map[string]linuxHost{
		"settings/Code/User/keybindings.json": {catalog: catalog, installed: map[string]bool{"code": true}},
		codeFlatpak + "keybindings.json":      {catalog: catalog},
	} {
		home := host.use(t)
		raw, e := RunApply(ApplyFlags{Manifest: save, EnableRestore: true})
		if e != nil {
			t.Fatalf("%+v", e)
		}
		if got := readTree(t, home); len(got) != 1 || got[place] != "[]" {
			t.Errorf("files %v, want %s (%+v)", got, place, raw.(*ApplyResult).Actions)
		}
	}
}

// The notice about a login names the file that this save read. The module declares the place of another
// copy, and the person can have moved the folder.
func TestTheNoticeAboutALoginNamesTheFileThatWasRead(t *testing.T) {
	const withLogin = `{"http.proxy": "https://ann:sample-word@proxy.example.test"}`
	for name, test := range map[string]struct {
		sources linuxSources
		file    string
		moved   bool // XDG_CONFIG_HOME
		want    string
	}{
		"the Flatpak":              {linuxSources{flatpak: []string{"com.visualstudio.code"}}, codeFlatpak + "settings.json", false, "~/" + codeFlatpak + "settings.json"},
		"a package":                {linuxSources{rpm: []string{"code"}}, ".config/Code/User/settings.json", false, "~/.config/Code/User/settings.json"},
		"a package, another place": {linuxSources{rpm: []string{"code"}}, "own/Code/User/settings.json", true, "$XDG_CONFIG_HOME/Code/User/settings.json"},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeOfLinux(t, map[string]string{test.file: withLogin})
			if test.moved {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "own"))
			}
			answer := answerFromSources(t, test.sources, home, CaptureFlags{})
			if !slices.ContainsFunc(answer.CaptureWarnings, func(said string) bool { return strings.Contains(said, " a login in one file, at "+test.want+".") }) {
				t.Errorf("nothing names %s: %q", test.want, answer.CaptureWarnings)
			}
		})
	}
}

// Settings files that were saved on Linux count for the suggestion of a password, as those of Windows do.
func TestSettingsSavedOnLinuxCanHoldALogin(t *testing.T) {
	for settings, want := range map[string]string{
		`{"http.proxy": "https://ann:sample-word@proxy.example.test"}`: privateFound,
		`{"editor.fontSize": 14}`:                                      privatePossible,
	} {
		home := homeOfLinux(t, map[string]string{".config/Code/User/settings.json": settings})
		answer := answerFromSources(t, linuxSources{rpm: []string{"code"}}, home, CaptureFlags{})
		if !slices.ContainsFunc(answer.PrivateContent, func(app PrivateContent) bool { return app.ModuleID == "apps.vscode" && app.Reason == want }) {
			t.Errorf("%s: %+v, want %s of apps.vscode", settings, answer.PrivateContent, want)
		}
	}
}

// An app has one copy in use, for its preferences and its files together, and one sentence says what
// stays behind.
func TestASaveHasTheSettingsOfOneCopy(t *testing.T) {
	const flatpak, personal = ".var/app/org.geany.Geany/config/geany/", ".config/geany/"
	for name, test := range map[string]struct {
		home map[string]string
		want string // the copy whose settings the save has
		says string
	}{
		"the package has more": {home: map[string]string{flatpak + "geany.conf": "[geany]\nuse_folding=true\n", personal + "geany.conf": "[geany]\nuse_folding=false\n", personal + "keybindings.conf": "package"},
			want: "package", says: "The save has the settings of the dnf package geany. Those of the Flatpak stay"},
		"the Flatpak has preferences, the package files": {home: map[string]string{flatpak + "geany.conf": "[geany]\nuse_folding=true\n", personal + "keybindings.conf": "package", personal + "colorschemes/one.conf": "x"},
			want: "package", says: "The save has the settings of the dnf package geany. Those of the Flatpak stay"},
		"the Flatpak has more": {home: map[string]string{flatpak + "geany.conf": "[geany]\nuse_folding=true\n", flatpak + "keybindings.conf": "flatpak", personal + "geany.conf": "[geany]\nuse_folding=false\n"},
			want: "flatpak", says: "The save has the settings of the Flatpak. Those of the dnf package geany stay"},
		"as many": {home: map[string]string{flatpak + "keybindings.conf": "flatpak", personal + "geany.conf": "[geany]\nuse_folding=false\n"},
			want: "flatpak", says: "The save has the settings of the Flatpak. Those of the dnf package geany stay"},
		"only the package has any": {home: map[string]string{personal + "geany.conf": "[geany]\nuse_folding=false\n", personal + "keybindings.conf": "package"}, want: "package",
			says: "Geany is installed twice, and Endstate found settings only in the dnf package geany. The save has these. If you use the Flatpak, uninstall the dnf package geany and capture again."},
	} {
		t.Run(name, func(t *testing.T) {
			values, warnings, save := captureFromSources(t, linuxSources{rpm: []string{"geany"}, flatpak: []string{"org.geany.Geany"}}, homeOfLinux(t, test.home), CaptureFlags{})
			files, _ := settingsInSave(t, save)
			folder := map[string]string{"package": personal, "flatpak": flatpak}[test.want]
			if got, want := files["configs/geany/keybindings.conf"], test.home[folder+"keybindings.conf"]; got != want {
				t.Errorf("keybindings of %q, want %q", got, want)
			}
			var want []string
			if text := test.home[folder+"geany.conf"]; text != "" {
				want = []string{"apps.geany/editor.folding=" + strings.TrimSpace(strings.TrimPrefix(text, "[geany]\nuse_folding="))}
			}
			if !slices.Equal(values, want) {
				t.Errorf("preferences %v, want %v", values, want)
			}
			said := warnings["apps.geany"]
			if test.says == "" && len(said) != 0 || test.says != "" && (len(said) != 1 || said[0].Code != WarningTwoCopiesInstalled || !strings.Contains(said[0].Message, test.says)) {
				t.Errorf("warnings %+v, want %q", said, test.says)
			}
		})
	}
}
