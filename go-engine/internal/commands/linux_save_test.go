// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"archive/zip"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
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
	return home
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
		"the Flatpak":                 {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}}, home: both, want: map[string]string{"configs/vscode/keybindings.json": "flatpak"}},
		"a package":                   {sources: linuxSources{rpm: []string{"code"}}, home: both, want: map[string]string{"configs/vscode/keybindings.json": "package"}},
		"a package that only is here": {sources: linuxSources{rpm: []string{"bat"}}, home: map[string]string{".config/bat/config": "--theme=x"}, want: map[string]string{"configs/bat/config": "--theme=x"}},
		"both": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, rpm: []string{"code"}}, home: both,
			want: map[string]string{"configs/vscode/keybindings.json": "flatpak"}, warning: "two_copies_installed the dnf package code"},
		"both, and the Flatpak was never used": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, rpm: []string{"code"}},
			home: map[string]string{".config/Code/User/keybindings.json": "package"}, want: map[string]string{"configs/vscode/keybindings.json": "package"}},
		"no app, only its files": {sources: linuxSources{rpm: []string{"hello"}}, home: both, want: map[string]string{}},
		"the app is named and not there": {sources: linuxSources{rpm: []string{"hello", "bat"}}, home: both, flags: CaptureFlags{Only: "apps.vscode,bat"},
			want: map[string]string{}, warning: "setting_owner_unavailable found no package of Visual Studio Code"},
		"the packages cannot be read": {sources: linuxSources{flatpak: []string{"com.visualstudio.code"}, rpm: []string{"code"}, hostFails: true}, home: both,
			want: map[string]string{"configs/vscode/keybindings.json": "flatpak"}},
	} {
		t.Run(name, func(t *testing.T) {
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
			for _, w := range slices.Concat(warnings["apps.vscode"], warnings["apps.bat"]) {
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
	for name, run := range map[string]func() *envelope.Error{
		"apply": func() *envelope.Error {
			_, e := RunApply(ApplyFlags{Manifest: save, EnableRestore: true})
			return e
		},
		"restore": func() *envelope.Error {
			_, e := RunRestore(RestoreFlags{Manifest: save, EnableRestore: true, RestoreFilter: "apps.bat"}) // finds it by its module
			return e
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := linuxHost{catalog: catalog, present: []string{"bat"}}.use(t) // its XDG_CONFIG_HOME is ~/settings
			putHome(t, home, map[string]string{"settings/bat/config": "here"})
			raw, e := RunRestore(RestoreFlags{Manifest: save, EnableRestore: true, DryRun: true})
			if e != nil {
				t.Fatalf("%+v", e)
			}
			rows := raw.(*RestoreData).RestoreEntries
			if len(rows) == 0 || rows[0].Module != "apps.bat" || rows[0].Target != filepath.Join(home, "settings", "bat", "config") {
				t.Errorf("rows %+v", rows)
			}
			if e := run(); e != nil {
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
