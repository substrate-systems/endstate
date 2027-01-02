// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// The invented programs beside Paint and Viewer: Relic exists only on Windows, the other viewer has the
// name of the first one in other letters, and Shell exists only on Linux.
func extractCatalog(t *testing.T) {
	t.Helper()
	catalog := inventedCatalog(t)
	copies := func(name string, places ...string) (restores []modules.RestoreDef, capture *modules.CaptureDef) {
		capture = &modules.CaptureDef{}
		for _, place := range places {
			base := path.Base(strings.ReplaceAll(place, `\`, "/"))
			restores = append(restores, modules.RestoreDef{Type: "copy", Source: "./payload/apps/" + name + "/" + base, Target: place, Optional: true})
			capture.Files = append(capture.Files, modules.CaptureFile{Source: place, Dest: "apps/" + name + "/" + base, Optional: true})
		}
		return restores, capture
	}
	add := func(name, display string, places ...string) *modules.Module {
		module := &modules.Module{ID: "apps." + name, DisplayName: display}
		module.Restore, module.Capture = copies(name, places...)
		catalog[module.ID] = module
		return module
	}
	relic := add("relic", "Relic: Pro", `%APPDATA%\Relic\keys.ini`, `%APPDATA%\Relic\Presets`, `%APPDATA%\Relic\Profiles`)
	relic.Restore = append(relic.Restore, modules.RestoreDef{Type: "registry-import", Source: "./payload/apps/relic/options.reg", Target: `HKCU\Software\Relic`, Optional: true})
	relic.Capture.RegistryKeys = []modules.CaptureRegistryKey{{Key: `HKCU\Software\Relic`, Dest: "apps/relic/options.reg"}}
	relic.KeptOnly = []modules.KeptOnlyDef{{Dest: "apps/relic/Profiles", Files: `**\card_*`, Save: "Kept.", Setup: "These profiles are only for the old card. They are in {path}."}}
	add("viewer-two", "viewer", `%APPDATA%\ViewerTwo\config`)
	shell := add("shell", "Shell")
	restores, capture := copies("shell", "~/.config/shell/rc", "~/.config/shell/themes")
	shell.Platforms = map[string]modules.PlatformVariant{"linux": {Restore: restores, Capture: capture}}

	load, root := loadPlacementCatalogFn, resolveRepoRootFn
	t.Cleanup(func() { loadPlacementCatalogFn, resolveRepoRootFn = load, root })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	resolveRepoRootFn = func() string { return "/test-repo-root" }
}

// builtSave is a save that a test builds.
type builtSave struct {
	os      string
	entries []manifest.RestoreEntry
	files   map[string]string
}

func programsSave() builtSave {
	entry := crossingFile
	reg := func(id, source, key string) manifest.RestoreEntry {
		return manifest.RestoreEntry{Type: "registry-import", Source: source, Target: key, FromModule: id}
	}
	return builtSave{
		os: "windows",
		entries: []manifest.RestoreEntry{
			entry("apps.paint", "./configs/paint/keys.ini", `%APPDATA%\Paint\keys.ini`),
			entry("apps.paint", "./configs/paint/windows.ini", `%APPDATA%\Paint\windows.ini`),
			entry("apps.viewer", "./configs/viewer/config", `%APPDATA%\viewer\config`),
			entry("apps.relic", "./configs/relic/keys.ini", `C:\Users\alex\AppData\Roaming\Relic\keys.ini`),
			entry("apps.relic", "./configs/relic/Presets", `%APPDATA%\Relic\Presets`),
			entry("apps.relic", "./configs/relic/Profiles", `%APPDATA%\Relic\Profiles`),
			reg("apps.relic", "./configs/relic/options.reg", `HKCU\Software\Relic`),
			{Type: "registry-set", Key: `HKCU\Software\Relic\View`, ValueName: "Colour", ValueType: "REG_SZ", Data: "red", FromModule: "apps.relic"},
			entry("apps.viewer-two", "./configs/viewer-two/config", `%APPDATA%\ViewerTwo\config`),
		},
		files: map[string]string{
			"configs/paint/keys.ini": "[View]\n", "configs/paint/windows.ini": "[Window]\n", "configs/paint/stray.txt": "stray",
			"configs/viewer/config": "viewer", "configs/viewer-two/config": "other viewer",
			"configs/relic/keys.ini": "site=https://alex:example@host.example/\n", "configs/relic/Presets/soft.preset": "soft", "configs/relic/Presets/old/hard.preset": "hard",
			"configs/relic/Profiles/card_1.cfg": "card", "configs/relic/options.reg": "Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\Relic]\r\n",
			"configs/gone/gone.conf": "gone",
		},
	}
}

// at writes the save as an unpacked folder.
func (s builtSave) at(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	setup, err := json.Marshal(map[string]any{"version": 1, "name": "example", "apps": []any{}, "captureOs": s.os, "restore": s.entries})
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, folder, s.files)
	writeTree(t, folder, map[string]string{
		"manifest.jsonc": "// A save.\n" + string(setup),
		"metadata.json":  fmt.Sprintf(`{"schemaVersion":"1.0","capturedAt":"2026-01-02T03:04:05Z","machineName":"ALEX-PC","os":%q}`, s.os),
	})
	return folder
}

func extractAt(t *testing.T, flags ExtractSettingsFlags) (*ExtractSettingsResult, map[string]string) {
	t.Helper()
	if flags.Out == "" {
		flags.Out = filepath.Join(t.TempDir(), "settings")
	}
	answer, failure := RunExtractSettings(flags)
	if failure != nil {
		t.Fatalf("%s: %s %v", failure.Code, failure.Message, failure.Detail)
	}
	result := answer.(*ExtractSettingsResult)
	if result.Folder == "" {
		if _, err := os.Lstat(flags.Out); !os.IsNotExist(err) {
			t.Errorf("nothing was written, and %s is there: %v", flags.Out, err)
		}
		return result, map[string]string{}
	}
	return result, readTree(t, result.Folder)
}

func refusedExtract(t *testing.T, flags ExtractSettingsFlags, code envelope.ErrorCode) *envelope.Error {
	t.Helper()
	answer, failure := RunExtractSettings(flags)
	if answer != nil || failure == nil || failure.Code != code {
		t.Fatalf("%v, %v; want %s", answer, failure, code)
	}
	return failure
}

func extractedNames(tree map[string]string) []string { return slices.Sorted(maps.Keys(tree)) }

func TestExtractFromWindowsToLinux(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	folder := programsSave().at(t)
	for what, from := range map[string]string{"folder": folder, "setup file": filepath.Join(folder, "manifest.jsonc"), "archive": zipFolder(t, folder)} {
		t.Run(what, func(t *testing.T) {
			result, tree := extractAt(t, ExtractSettingsFlags{From: from})
			want := []string{
				"Paint/stray.txt", "Paint/windows.ini", "READ ME.md",
				"Relic_ Pro/Presets/old/hard.preset", "Relic_ Pro/Presets/soft.preset", "Relic_ Pro/Profiles/card_1.cfg",
				"Relic_ Pro/keys.ini", "Relic_ Pro/options.reg", "Relic_ Pro/registry values.txt", "gone/gone.conf", "viewer/config",
			}
			if got := extractedNames(tree); !slices.Equal(got, want) {
				t.Errorf("the folder has %q, want %q", got, want)
			}
			if tree["Relic_ Pro/keys.ini"] != programsSave().files["configs/relic/keys.ini"] {
				t.Errorf("the file is no exact copy: %q", tree["Relic_ Pro/keys.ini"])
			}
			if !strings.Contains(tree["Relic_ Pro/registry values.txt"], `HKCU\Software\Relic\View`) || !strings.Contains(tree["Relic_ Pro/registry values.txt"], "red") {
				t.Errorf("the values are %q", tree["Relic_ Pro/registry values.txt"])
			}
			guide := tree["READ ME.md"]
			for _, said := range []string{
				"a computer with Windows", "2026-01-02", "written on a computer with Linux", `%APPDATA%\Paint\windows.ini`,
				`%USERPROFILE%\AppData\Roaming\Relic\keys.ini`, "`Presets/`, a folder with 2 files", "registry export", `HKCU\Software\Relic`,
				"These profiles are only for the old card.", "login in the files of: Relic: Pro.", "Endstate knows no place on Linux", "Nothing in the save restores this file on Linux.",
			} {
				if !strings.Contains(guide, said) {
					t.Errorf("the guide does not say %q:\n%s", said, guide)
				}
			}
			for _, private := range []string{"alex", "ALEX-PC", "host.example"} {
				if text, _ := json.Marshal(result); strings.Contains(guide, private) || strings.Contains(string(text), private) {
					t.Errorf("the guide or the answer has %q", private)
				}
			}
			if result.System != "linux" || result.SourceOS != "windows" || result.CapturedAt != "2026-01-02T03:04:05Z" || len(result.NotWritten) != 0 {
				t.Errorf("the answer is %+v", result)
			}
			if want := []ExtractCount{{"apps.paint", "Paint", 1}, {"apps.viewer", "Viewer", 1}}; !slices.Equal(result.Restorable, want) {
				t.Errorf("restorable are %+v, want %+v", result.Restorable, want)
			}
			reasons := map[string]string{}
			for _, program := range result.Programs {
				for _, reason := range program.Reasons {
					reasons[program.ModuleID] += reason.Reason + " "
				}
				if program.HoldsLogin != (program.ModuleID == "apps.relic") {
					t.Errorf("%s holds a login: %v", program.DisplayName, program.HoldsLogin)
				}
			}
			for id, want := range map[string]string{
				"apps.paint": "by_hand no_place_on_this_system ", "apps.viewer-two": "no_place_on_this_system ", "": "by_hand ",
			} {
				if reasons[id] != want {
					t.Errorf("%q has the reasons %q, want %q", id, reasons[id], want)
				}
			}
			if !strings.Contains(reasons["apps.relic"], manifest.StaysKeptOnly) {
				t.Errorf("Relic has the reasons %q", reasons["apps.relic"])
			}
			if text := result.String(); !strings.Contains(text, "Relic: Pro (7)") || !strings.Contains(text, "Endstate restores here (2)") {
				t.Errorf("the text is %s", text)
			}
		})
	}
}

func TestExtractFromLinuxToWindows(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "windows")
	save := builtSave{os: "linux", entries: []manifest.RestoreEntry{
		crossingFile("apps.shell", "./configs/shell/rc", "~/.config/shell/rc"), crossingFile("apps.shell", "./configs/shell/themes", "~/.config/shell/themes"),
	}, files: map[string]string{"configs/shell/rc": "rc", "configs/shell/themes/dark": "dark"}}
	if runtime.GOOS != "windows" { // which cannot hold the name in a folder, so the save there is an archive
		save.files["configs/shell/themes/a:b.conf"] = "a name of Linux"
	}
	result, tree := extractAt(t, ExtractSettingsFlags{From: zipFolder(t, save.at(t))})
	if want := []string{"READ ME.md", "Shell/rc", "Shell/themes/dark"}; !slices.Equal(extractedNames(tree), want) {
		t.Errorf("the folder has %q", extractedNames(tree))
	}
	if !strings.Contains(tree["READ ME.md"], "`~/.config/shell/rc`") || result.Programs[0].Reasons[0].Reason != manifest.StaysNoPlace {
		t.Errorf("%+v\n%s", result.Programs, tree["READ ME.md"])
	}
	if runtime.GOOS == "windows" {
		return
	}
	if len(result.NotWritten) != 1 || result.NotWritten[0].Path != "configs/shell/themes/a:b.conf" || result.NotWritten[0].Reason != leftOutName || !strings.Contains(tree["READ ME.md"], "a:b.conf") {
		t.Errorf("not written are %+v", result.NotWritten)
	}
}

func TestExtractOnTheSameSystem(t *testing.T) {
	extractCatalog(t)
	home := computerOf(t, runtime.GOOS)
	entries := []manifest.RestoreEntry{
		{Type: "copy", Source: "./own/a.conf", Target: "~/Own/a.conf"},
		{Type: "copy", Source: "./own/themes", Target: "~/Own/themes", Exclude: []string{"cache/**", "**/*.bak"}},
	}
	all := builtSave{os: runtime.GOOS, entries: entries, files: map[string]string{"own/a.conf": "a", "own/themes/dark": "dark"}}
	from := all.at(t)
	result, _ := extractAt(t, ExtractSettingsFlags{From: from})
	if result.Folder != "" || len(result.Programs) != 0 || result.Restorable[0].Files != 2 || !strings.Contains(result.String(), "Nothing was written") {
		t.Errorf("%+v\n%s", result, result)
	}
	result, tree := extractAt(t, ExtractSettingsFlags{From: from, All: true})
	if want := []string{"Other settings of the setup/a.conf", "Other settings of the setup/themes/dark", "READ ME.md"}; !slices.Equal(extractedNames(tree), want) || result.Programs[0].Reasons[0].Reason != extractRestored {
		t.Errorf("--all has %q, %+v", extractedNames(tree), result.Programs)
	}

	// What the folder has and what a real restore brings are together the whole save.
	all.files["own/themes/cache/x"], all.files["own/themes/old.bak"], all.files["own/beside"] = "x", "bak", "beside"
	from = all.at(t)
	_, tree = extractAt(t, ExtractSettingsFlags{From: from})
	if _, failure := RunRestore(RestoreFlags{Manifest: filepath.Join(from, "manifest.jsonc"), EnableRestore: true}); failure != nil {
		t.Fatal(failure)
	}
	var found []string
	for _, content := range tree {
		found = append(found, content)
	}
	for _, content := range readTree(t, filepath.Join(home, "Own")) {
		found = append(found, content)
	}
	for _, content := range all.files {
		count := len(slices.DeleteFunc(slices.Clone(found), func(text string) bool { return text != content }))
		if count != 1 {
			t.Errorf("%q is %d times in the folder and at home", content, count)
		}
	}
}

func TestExtractNamedModules(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	from := programsSave().at(t)
	result, tree := extractAt(t, ExtractSettingsFlags{From: from, Only: "paint, apps.viewer"})
	if want := []string{"Paint/keys.ini", "Paint/stray.txt", "Paint/windows.ini", "READ ME.md", "Viewer/config"}; !slices.Equal(extractedNames(tree), want) || len(result.Restorable) != 0 {
		t.Errorf("--only has %q, %+v", extractedNames(tree), result)
	}
	out := filepath.Join(t.TempDir(), "settings")
	if failure := refusedExtract(t, ExtractSettingsFlags{From: from, Out: out, Only: "apps.paint,apps.shell"}, envelope.ErrManifestValidationError); !strings.Contains(failure.Message, "apps.shell") || strings.Contains(failure.Message, "apps.paint") {
		t.Errorf("the error is %q", failure.Message)
	}
	refusedExtract(t, ExtractSettingsFlags{From: from, Out: out, Only: "apps.paint", All: true}, envelope.ErrManifestValidationError)
	refusedExtract(t, ExtractSettingsFlags{From: from}, envelope.ErrManifestValidationError)
	refusedExtract(t, ExtractSettingsFlags{From: filepath.Join(from, "none.endstate"), Out: out}, envelope.ErrManifestNotFound)
	refusedExtract(t, ExtractSettingsFlags{From: t.TempDir(), Out: out}, envelope.ErrManifestNotFound)
	locked := filepath.Join(t.TempDir(), "locked.endstate")
	putFile(t, locked, "age-encryption.org/v1\n-> scrypt invented 18\n")
	refusedExtract(t, ExtractSettingsFlags{From: locked, Out: out}, envelope.ErrSaveLocked)
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Errorf("a refusal made the folder: %v", err)
	}
}

// A setup that no capture unpacked can lie among other files of the person.
func TestExtractLeavesFilesBesideASetupAlone(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	folder := programsSave().at(t)
	if err := os.Remove(filepath.Join(folder, "metadata.json")); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(folder, "Letters", "private.txt"), "private")
	_, tree := extractAt(t, ExtractSettingsFlags{From: folder})
	for name, content := range tree {
		if content == "private" {
			t.Errorf("the folder has %s", name)
		}
	}
	if tree["gone/gone.conf"] != "gone" {
		t.Errorf("the folder has %q", extractedNames(tree))
	}
}

func TestExtractGivesEachProgramAndFileItsOwnName(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	save := programsSave()
	save.entries = append(save.entries,
		crossingFile("apps.relic", "./configs/relic/keys-two.ini", `%LOCALAPPDATA%\Relic\KEYS.ini`),
		crossingFile("apps.relic", "./configs/relic/keys-three.ini", `%PROGRAMDATA%\Relic\keys.ini`))
	save.files["configs/relic/keys-two.ini"], save.files["configs/relic/keys-three.ini"] = "two", "three"
	result, tree := extractAt(t, ExtractSettingsFlags{From: save.at(t), All: true})
	if tree["viewer/config"] != "viewer" && tree["Viewer/config"] != "viewer" || tree["viewer (apps.viewer-two)/config"] != "other viewer" {
		t.Errorf("the folder has %q", extractedNames(tree))
	}
	contents := slices.Sorted(maps.Values(tree))
	for _, content := range []string{"two", "three", save.files["configs/relic/keys.ini"]} {
		if !slices.Contains(contents, content) {
			t.Errorf("%q is missing from %q", content, extractedNames(tree))
		}
	}
	for _, place := range []string{`%LOCALAPPDATA%\Relic\KEYS.ini`, `%PROGRAMDATA%\Relic\keys.ini`} {
		if !strings.Contains(tree["READ ME.md"], place) {
			t.Errorf("the guide does not say %s", place)
		}
	}
	seen := map[string]bool{}
	for _, program := range result.Programs {
		if seen[strings.ToLower(program.Folder)] {
			t.Errorf("two programs have %s", program.Folder)
		}
		seen[strings.ToLower(program.Folder)] = true
	}
	for name, want := range map[string]string{
		"Example: One/Two": "Example_ One_Two", "..": "Program", "CON": "_CON", "Notes. ": "Notes", "a\x1b\u202eb": "a__b", strings.Repeat("é", 300): strings.Repeat("é", 60), ".hidden": "hidden",
	} {
		if got := safeFolderName(name); got != want {
			t.Errorf("%q becomes %q, want %q", name, got, want)
		}
	}
}

func TestExtractNamesALinkAndAnUnreadableFile(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	folder := programsSave().at(t)
	secret := filepath.Join(t.TempDir(), "outside")
	putFile(t, secret, "outside the save")
	if err := os.Symlink(secret, filepath.Join(folder, "configs", "relic", "Presets", "link.preset")); err != nil {
		t.Skipf("this account can make no links: %v", err)
	}
	result, tree := extractAt(t, ExtractSettingsFlags{From: folder})
	if len(result.NotWritten) != 1 || result.NotWritten[0].Path != "configs/relic/Presets/link.preset" || result.NotWritten[0].Reason != leftOutLink || result.NotWritten[0].ModuleID != "apps.relic" {
		t.Errorf("not written are %+v", result.NotWritten)
	}
	if slices.Contains(slices.Collect(maps.Values(tree)), "outside the save") || tree["Relic_ Pro/Presets/soft.preset"] != "soft" {
		t.Errorf("the folder has %q", extractedNames(tree))
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	closed := filepath.Join(folder, "configs", "relic", "Presets", "soft.preset")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	result, tree = extractAt(t, ExtractSettingsFlags{From: folder})
	if len(result.NotWritten) != 2 || !slices.ContainsFunc(result.NotWritten, func(left ExtractLeftOut) bool {
		return left.Reason == leftOutUnreadable && left.Path == "configs/relic/Presets/soft.preset"
	}) || tree["Relic_ Pro/Presets/old/hard.preset"] != "hard" {
		t.Errorf("not written are %+v", result.NotWritten)
	}
}

func TestExtractRefusesAPlaceWithContentOrSettings(t *testing.T) {
	extractCatalog(t)
	home := computerOf(t, runtime.GOOS)
	from := programsSave().at(t)
	full := t.TempDir()
	putFile(t, filepath.Join(full, "mine.txt"), "mine")
	refusedExtract(t, ExtractSettingsFlags{From: from, Out: full}, envelope.ErrSaveOutputExists)
	refusedExtract(t, ExtractSettingsFlags{From: from, Out: filepath.Join(full, "mine.txt")}, envelope.ErrSaveOutputExists)
	if tree := readTree(t, full); len(tree) != 1 || tree["mine.txt"] != "mine" {
		t.Errorf("the folder has %q", tree)
	}
	for _, place := range []string{".config/new", "AppData/Roaming/new", ".new", "Library/new"} {
		out := filepath.Join(home, filepath.FromSlash(place))
		if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
			t.Fatal(err)
		}
		refusedExtract(t, ExtractSettingsFlags{From: from, Out: out}, envelope.ErrManifestValidationError)
		if _, err := os.Lstat(out); !os.IsNotExist(err) {
			t.Errorf("%s is there: %v", out, err)
		}
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(filepath.Join(home, ".config"), link); err == nil {
		refusedExtract(t, ExtractSettingsFlags{From: from, Out: filepath.Join(link, "new")}, envelope.ErrManifestValidationError)
		refusedExtract(t, ExtractSettingsFlags{From: from, Out: link}, envelope.ErrSaveOutputExists)
	}
	refusedExtract(t, ExtractSettingsFlags{From: from, Out: filepath.Join(from, "new")}, envelope.ErrManifestValidationError)
	refusedExtract(t, ExtractSettingsFlags{From: from, Out: filepath.Join(home, "none", "new")}, envelope.ErrManifestValidationError)

	// A folder of the person and an empty one are good places.
	empty := filepath.Join(home, "Documents", "Settings")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	result, _ := extractAt(t, ExtractSettingsFlags{From: from, Out: empty, All: true})
	if !result.OwnAccountOnly {
		t.Error("other accounts can read the folder")
	}
	if runtime.GOOS == "windows" {
		return
	}
	_ = filepath.WalkDir(empty, func(at string, entry os.DirEntry, err error) error {
		if info, err := os.Lstat(at); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s has the rights %v", at, info.Mode())
		}
		return nil
	})
}

func TestExtractLeavesNothingAfterAFailedWrite(t *testing.T) {
	extractCatalog(t)
	computerOf(t, "linux")
	from := programsSave().at(t)
	t.Cleanup(func() { extractCopyFn = safepath.Copy })
	for name, cause := range map[string]error{"no room": bundle.ErrNoSpace, "a write error": errors.New("the disk refuses")} {
		for after := range 11 { // also in the guide, which is the last one
			for _, made := range []bool{false, true} {
				count := 0
				extractCopyFn = func(out io.Writer, in io.Reader) (int64, error) {
					if count++; count > after {
						_, _ = out.Write([]byte("half"))
						return 4, cause
					}
					return safepath.Copy(out, in)
				}
				out := filepath.Join(t.TempDir(), "settings")
				if made {
					if err := os.Mkdir(out, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				failure := refusedExtract(t, ExtractSettingsFlags{From: from, Out: out}, envelope.ErrManifestWriteFailed)
				if strings.Contains(failure.Message, "no room") != (name == "no room") {
					t.Errorf("%s: %q", name, failure.Message)
				}
				content, err := os.ReadDir(out)
				if made != (err == nil) || len(content) != 0 {
					t.Errorf("%s after %d files leaves %v, %v", name, after, content, err)
				}
			}
		}
	}
}

// Every settings file of a save is restored here, in the folder or named. The content of each file is its
// name, so the folder itself says which ones it has.
func TestExtractNamesEverySettingsFile(t *testing.T) {
	extractCatalog(t)
	random := rand.New(rand.NewSource(1))
	layouts := []string{"configs/paint", "configs/viewer", "configs/viewer-two", "configs/relic", "configs/relic/Presets", "configs/relic/Profiles", "configs/shell", "configs/shell/themes", "configs/gone", "configs", "own", "own/deep"}
	names := []string{"keys.ini", "config", "rc", "windows.ini", "options.reg", "registry-values.json", "card_1", "old.bak", "dark", "stray.txt", "READ ME.md", "registry values.txt"}
	targets := []string{`%APPDATA%\Example\`, "~/.config/example/", `HKCU\Software\`, "~/"}
	pick := func(from []string) string { return from[random.Intn(len(from))] }
	for round := range 150 {
		save := builtSave{os: pick([]string{"windows", "linux", "darwin"}), files: map[string]string{}}
		var folders []string
		for range 1 + random.Intn(12) {
			name := pick(layouts) + "/" + pick(names)
			save.files[name] = name
			folders = append(folders, name, path.Dir(name))
		}
		for range random.Intn(6) {
			source := pick(folders)
			if source == "configs" {
				continue
			}
			kind, id := pick([]string{"copy", "copy", "copy", "merge-json", "registry-import"}), ""
			if random.Intn(3) > 0 {
				id = "apps." + pick([]string{"paint", "viewer", "viewer-two", "relic", "shell", "gone"})
			}
			entry := manifest.RestoreEntry{Type: kind, Source: "./" + source, Target: pick(targets) + path.Base(source), FromModule: id}
			if random.Intn(3) == 0 && kind == "copy" {
				entry.Exclude = []string{"**/" + pick(names)}
			}
			save.entries = append(save.entries, entry)
		}
		goos := pick([]string{"windows", "linux", "darwin"})
		computerOf(t, goos)
		from := save.at(t)
		if random.Intn(2) == 0 {
			from = zipFolder(t, from)
		}
		result, tree := extractAt(t, ExtractSettingsFlags{From: from})
		written := 0
		for name, content := range tree {
			if save.files[content] != "" {
				written++
			} else if name != "READ ME.md" {
				t.Errorf("%s has the content %q", name, content)
			}
		}
		restorable, listed := 0, 0
		for _, program := range result.Restorable {
			restorable += program.Files
		}
		for _, program := range result.Programs {
			listed += program.Files
			sum := 0
			for _, reason := range program.Reasons {
				sum += reason.Files
				if reason.Message == "" || reason.Reason == "" {
					t.Errorf("round %d: %+v has no reason", round, program)
				}
			}
			if sum != program.Files {
				t.Errorf("round %d: %d files and %d reasons", round, program.Files, sum)
			}
		}
		if listed != written || written+restorable+len(result.NotWritten) != len(save.files) {
			t.Fatalf("round %d, %s to %s: %d files, %d in the folder (%d said), %d restored, %+v\n%+v\n%q", round, save.os, goos, len(save.files), written, listed, restorable, result.NotWritten, save, extractedNames(tree))
		}
		if _, whole := extractAt(t, ExtractSettingsFlags{From: from, All: true}); len(whole) != len(save.files)+1 {
			t.Fatalf("round %d: --all has %q of %+v", round, extractedNames(whole), save.files)
		}
	}
}

// A file that the save says to restore on the same system, and no entry writes, is never called restored.
func TestExtractOfAConfigSetAndAnEarlierSave(t *testing.T) {
	home := computerOf(t, runtime.GOOS)
	config := filepath.Join(home, "configs-of-programs")
	catalog := earlierSaveCatalog(config)
	load, root := loadPlacementCatalogFn, resolveRepoRootFn
	t.Cleanup(func() { loadPlacementCatalogFn, resolveRepoRootFn = load, root })
	loadPlacementCatalogFn = func(string) (map[string]*modules.Module, error) { return catalog, nil }
	resolveRepoRootFn = func() string { return "/test-repo-root" }

	from := saveOfEachPart(t)
	result, _ := extractAt(t, ExtractSettingsFlags{From: from})
	if result.Folder != "" {
		t.Errorf("the whole save comes, and the answer is %+v", result)
	}
	_, tree := extractAt(t, ExtractSettingsFlags{From: from, All: true})
	if got := tree["example/settings.json"]; got != `{"theme":"dark"}` {
		t.Errorf("the folder has %q", tree)
	}
	delete(catalog, "apps.example")
	result, tree = extractAt(t, ExtractSettingsFlags{From: from})
	if result.Folder == "" || !slices.Contains(slices.Collect(maps.Values(tree)), `{"theme":"dark"}`) {
		t.Errorf("without its module, the set is not in %q", tree)
	}
}

func TestPlacesOfTheOldComputer(t *testing.T) {
	for _, c := range []struct{ target, system, want string }{
		{`C:\Users\alex\AppData\x.ini`, "windows", `%USERPROFILE%\AppData\x.ini`},
		{`d:/users/Ann O'Brien/x`, "windows", `%USERPROFILE%\x`},
		{"/home/alex/.x", "linux", "~/.x"}, {"/Users/alex/Library/x", "darwin", "~/Library/x"}, {"/var/home/alex", "linux", "~"}, {"/root/.x", "linux", "~/.x"},
		{"${xdg.config}/x", "linux", "~/.config/x"}, {"${windows.appdata}/x/y", "windows", `%APPDATA%\x\y`}, {"/etc/x", "linux", "/etc/x"}, {`HKCU\Software\X`, "windows", `HKCU\Software\X`},
	} {
		if got := oldPlace(c.target, c.system); got != c.want {
			t.Errorf("%q becomes %q, want %q", c.target, got, c.want)
		}
	}
}
