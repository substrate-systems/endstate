// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/verifier"
)

// checksOnMac has the checks of the modules that got a part for macOS after the record was made, where the part
// changed them. Before, a Mac ran the check of Windows, or none.
var checksOnMac = map[string][]manifest.VerifyEntry{
	// Endstate installs neither on a Mac, so their command never comes.
	"apps.darktable": nil,
	"apps.digikam":   nil,
	// Homebrew does not put the commands of rustup on the PATH, so the check failed after a good setup.
	"apps.rustup-cargo": nil,
	// The package of Homebrew brings the command.
	"apps.vscode":   {{Type: "command-exists", Command: "code"}},
	"apps.vscodium": {{Type: "command-exists", Command: "codium"}},
}

// flatpakFolder is where an app of Flatpak has its settings. macOS has no Flatpak, and nothing reads a file there.
const flatpakFolder = "~/.var/app/"

// TestEarlierCapturesRestoreTheSame catches a module that loses a restore entry
// which an earlier capture still needs, or that changes what such an entry or
// a check does. Outside Windows, the entries of the installed module replace
// the entries of the capture.
//
// testdata/earlier-captures.json is a record of the modules before they stopped
// capturing credentials: what their captures held, and what each system
// restored and checked for them. Captures of that time exist, so do not update
// the record. A module that is not in it has no entries for another system and
// restored nothing outside Windows.
func TestEarlierCapturesRestoreTheSame(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "earlier-captures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var captures []struct {
		Module     string
		CapturedOn string
		Restore    []manifest.RestoreEntry
		Verify     []manifest.VerifyEntry
		RestoredOn map[string][]manifest.RestoreEntry
		VerifiedOn map[string][]manifest.VerifyEntry
	}
	if err := json.Unmarshal(data, &captures); err != nil {
		t.Fatal(err)
	}
	if len(captures) == 0 {
		t.Fatal("the record holds no capture")
	}
	// A run reads the catalogue, which also holds the places that a module had
	// in an earlier release.
	shipped, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, capture := range captures {
		if shipped[capture.Module] == nil {
			t.Fatalf("the catalogue has no %s", capture.Module)
		}
		catalog := map[string]*modules.Module{capture.Module: shipped[capture.Module]}
		for _, host := range []string{"windows", "linux", "darwin"} {
			t.Run(capture.Module+"/from "+capture.CapturedOn+"/on "+host, func(t *testing.T) {
				wantRestore, wantVerify := capture.RestoredOn[host], capture.VerifiedOn[host]
				if host == "windows" {
					// Windows runs a capture as it is.
					wantRestore, wantVerify = capture.Restore, capture.Verify
				}
				ofFlatpak := func(entry manifest.RestoreEntry) bool { return strings.HasPrefix(entry.Target, flatpakFolder) }
				if checks, changed := checksOnMac[capture.Module]; host == "darwin" {
					if changed {
						wantVerify = checks
					}
					// A module without a part for macOS left these as they were. One with such a part takes them out.
					wantRestore = slices.DeleteFunc(slices.Clone(wantRestore), ofFlatpak)
				}
				mf := &manifest.Manifest{
					Version: 1,
					Restore: slices.Clone(capture.Restore),
					Verify:  slices.Clone(capture.Verify),
				}

				takeAcross(mf, catalog[capture.Module], capture.CapturedOn, host)
				ProjectConfigForHost(mf, catalog, host)

				for _, want := range wantRestore {
					if !slices.ContainsFunc(mf.Restore, func(got manifest.RestoreEntry) bool {
						got.Place = "" // where the entry came from, and not in the record
						return reflect.DeepEqual(got, want)
					}) {
						t.Errorf("this entry is not restored any more: %+v\nentries now: %+v", want, mf.Restore)
					}
				}
				if host == "darwin" && slices.ContainsFunc(mf.Restore, ofFlatpak) {
					t.Errorf("a Mac gets settings that only Flatpak reads: %+v", mf.Restore)
				}
				if len(mf.Verify)+len(wantVerify) > 0 && !reflect.DeepEqual(mf.Verify, wantVerify) {
					t.Errorf("checks are %+v, and were %+v", mf.Verify, wantVerify)
				}
			})
		}
	}
}

// takeAcross gives mf the entries that a run on host makes from the across places of module
// before the projection. The tests of the commands show that a run makes them.
func takeAcross(mf *manifest.Manifest, module *modules.Module, from, host string) {
	if from != modules.PlatformWindows || host == modules.PlatformWindows {
		return // such a save names no system, and only its entries for Windows say where they are from
	}
	for _, crossing := range module.CrossingsBetween(from, host) {
		for i, entry := range mf.Restore {
			if modules.SameTargetText(from, crossing.On(from), targetOf(entry)) {
				to := crossing.On(host)
				mf.Restore[i].Type, mf.Restore[i].Target, mf.Restore[i].Place = to.Type, to.Target, to.Target
			}
		}
	}
}

// TestShippedVerifyHoldsAfterAnyPartialRestore catches a module that reports a
// correct restore as failed, because its check looks for a file that only one
// of its optional entries restores, or that no entry restores any more.
//
// Each run restores one entry on an empty machine. More entries only add files,
// so a check that holds after each single entry holds after every subset.
func TestShippedVerifyHoldsAfterAnyPartialRestore(t *testing.T) {
	for _, row := range shippedCredentialRows {
		shipped := loadShippedApp(t, row.module)
		for _, host := range []string{"windows", "linux", "darwin"} {
			t.Run(row.module+"/"+host, func(t *testing.T) {
				restores, verifies := shipped.PlatformEntries(host)
				for _, restore := range restores {
					machine := t.TempDir()
					if !strings.HasPrefix(restore.Type, "registry-") {
						// No name on Windows holds the wildcard of a target.
						target := strings.ReplaceAll(restore.Target, "*", "0")
						if err := os.MkdirAll(pathOnMachine(target, machine), 0o755); err != nil {
							t.Fatal(err)
						}
					}
					for _, verify := range verifies {
						asksForProgram := slices.Contains(commandsOnPath[row.module], verify.Command) ||
							programOfDefaultInstall[row.module] == verify.Path+verify.Command ||
							checksKeptForEarlierSaves[row.module] == verify.Command && verify.Command != "" ||
							fileThatTheAppWrites[row.module] == verify.Path && verify.Path != ""
						if !asksForProgram && !holdsOnMachine(t, verify, restore, machine) {
							t.Errorf("%s %s fails after a restore of only %s", verify.Type, verify.Path+verify.Command, restore.Target)
						}
					}
				}
			})
		}
	}
}

// commandsOnPath names the commands that every install of an app has, because
// its installer adds them to PATH unless a person switches that off.
var commandsOnPath = map[string][]string{
	"cursor":             {"cursor"},
	"bash-profile":       {"bash"},
	"gpg4win":            {"gpg"},
	"gradle":             {"gradle"},
	"helix":              {"hx"},
	"npm":                {"npm"},
	"powershell-profile": {"pwsh"},
	"rustup-cargo":       {"rustup", "cargo"},
	"tmux":               {"tmux"},
	"wezterm":            {"wezterm"},
	"windsurf":           {"windsurf"},
	"yarn":               {"yarn"},
	"yazi":               {"yazi"},
}

// programOfDefaultInstall names the check of each app that asks whether the
// program is there. A default install through winget satisfies it. A check for
// a restored folder is no replacement: it fails when nothing was restored, and
// it holds after a restore without the program.
var programOfDefaultInstall = map[string]string{
	"3ds-max":          `%ProgramFiles%\Autodesk`,
	"7zip":             `%ProgramFiles%\7-Zip\7z.exe`,
	"aimp":             `%ProgramFiles%\AIMP\AIMP.exe`,
	"autohotkey":       `%ProgramFiles%\AutoHotkey\v2\AutoHotkey64.exe`,
	"bitwig-studio":    `%ProgramFiles%\Bitwig Studio\Bitwig Studio.exe`,
	"cakewalk-sonar":   `%ProgramFiles%\Cakewalk\Cakewalk Core\Cakewalk.exe`,
	"calibre":          `%ProgramFiles%\Calibre2\calibre.exe`,
	"claude-code":      "claude",
	"code-blocks":      `%ProgramFiles%\CodeBlocks\codeblocks.exe`,
	"conemu":           `%ProgramFiles%\ConEmu\ConEmu64.exe`,
	"em-client":        `%ProgramFiles(x86)%\eM Client\MailClient.exe`,
	"emacs":            `%ProgramFiles%\Emacs`,
	"equalizer-apo":    `%ProgramFiles%\EqualizerAPO\Editor.exe`,
	"espanso":          `%LOCALAPPDATA%\Programs\Espanso\espansod.exe`,
	"everything":       `%ProgramFiles%\Everything\Everything.exe`,
	"fences":           `%ProgramFiles(x86)%\Stardock\Fences\Fences.exe`,
	"flow-launcher":    `%LOCALAPPDATA%\FlowLauncher\Flow.Launcher.exe`,
	"foobar2000":       `%ProgramFiles%\foobar2000\foobar2000.exe`,
	"houdini":          `%ProgramFiles%\Side Effects Software`,
	"heidisql":         `%ProgramFiles%\HeidiSQL\heidisql.exe`,
	"inkscape":         `%ProgramFiles%\Inkscape\bin\inkscape.exe`,
	"jellyfin-server":  `%ProgramFiles%\Jellyfin\Server\jellyfin.exe`,
	"krita":            `%ProgramFiles%\Krita (x64)\bin\krita.exe`,
	"meshlab":          `%ProgramFiles%\VCG\MeshLab\meshlab.exe`,
	"mgba":             `%ProgramFiles%\mGBA\mGBA.exe`,
	"microsoft-office": `%ProgramFiles%\Microsoft Office\root\Office16\WINWORD.EXE`,
	"neovim":           `%ProgramFiles%\Neovim\bin\nvim.exe`,
	"nushell":          "nu",
	"openscad":         `%ProgramFiles%\OpenSCAD\openscad.exe`,
	"paint-net":        `%ProgramFiles%\paint.net\paintdotnet.exe`,
	"putty":            "putty",
	"rainmeter":        `%ProgramFiles%\Rainmeter\Rainmeter.exe`,
	"shotcut":          `%ProgramFiles%\Shotcut\shotcut.exe`,
	"snipaste":         "Snipaste.exe",
	"sunshine":         `%ProgramFiles%\Sunshine\sunshine.exe`,
	"thunderbird":      `%ProgramFiles%\Mozilla Thunderbird\thunderbird.exe`,
	"vagrant":          "vagrant",
	"virtualdj":        `%ProgramFiles%\VirtualDJ\virtualdj.exe`,
}

// checksKeptForEarlierSaves names a check that stays although a restore on
// Windows does not satisfy it. On Linux, the engine takes the Windows check out
// of an earlier save only while the module still has the same one
// (ProjectConfigForHost). A better check here would leave the old one behind,
// and it would fail on every Linux PC.
var checksKeptForEarlierSaves = map[string]string{
	"darktable": "darktable",
	"dbeaver":   "dbeaver",
}

// fileThatTheAppWrites names the check of an app for a file that the app writes
// at its first use. The default install puts the program in the folder of one
// person or of all, so no path of the program is sure.
var fileThatTheAppWrites = map[string]string{
	"okular":             `%LOCALAPPDATA%\okularrc`,
	"ghidra":             `%USERPROFILE%\ghidra_scripts`,
	"freefilesync":       `%APPDATA%\FreeFileSync\GlobalSettings.xml`,
	"marktext":           `%APPDATA%\marktext\preferences.json`,
	"sigma-file-manager": `%APPDATA%\com.sigma-file-manager.app\user-data\user-settings.json`,
}

func holdsOnMachine(t *testing.T, verify modules.VerifyDef, restore modules.RestoreDef, machine string) bool {
	t.Helper()
	switch verify.Type {
	case "command-exists":
		return false
	case "file-exists":
		return verifier.CheckFileExists(manifest.VerifyEntry{Type: verify.Type, Path: pathOnMachine(verify.Path, machine)}).Pass
	case "registry-key-exists":
		restored := restore.Target
		if restore.Type == "registry-set" {
			restored = restore.Key
		} else if restore.Type != "registry-import" {
			return false
		}
		// Registry checks run only on Windows. An import creates its key and
		// every key above it, so the check holds for exactly those.
		restored, checked := registryfile.MatchKey(restored), registryfile.MatchKey(verify.Path)
		return restored == checked || strings.HasPrefix(restored, checked+`\`)
	default:
		t.Fatalf("no rule for a check of type %s", verify.Type)
		return false
	}
}

// powerToysOptionFiles names, for each PowerToys tool, the files in the folder
// of PowerToys that hold its options. The tools of upstream read their options
// from these files: most from the settings.json that Settings.UI.Library
// writes, and the others from the file that their own code names.
var powerToysOptionFiles = map[string][]string{
	"Always On Top":            {`AlwaysOnTop\settings.json`},
	"Awake":                    {`Awake\settings.json`},
	"Color Picker":             {`ColorPicker\settings.json`},
	"Crop And Lock":            {`CropAndLock\settings.json`},
	"Cursor Wrap":              {`CursorWrap\settings.json`},
	"FancyZones":               {`FancyZones\settings.json`, `FancyZones\custom-layouts.json`, `FancyZones\default-layouts.json`, `FancyZones\layout-hotkeys.json`, `FancyZones\layout-templates.json`},
	"File Explorer add-ons":    {`File Explorer\settings.json`},
	"File Locksmith":           {`File Locksmith\file-locksmith-settings.json`},
	"Find My Mouse":            {`FindMyMouse\settings.json`},
	"Grab And Move":            {`GrabAndMove\settings.json`},
	"Hosts File Editor":        {`Hosts\settings.json`},
	"Image Resizer":            {`Image Resizer\settings.json`},
	"Keyboard Manager":         {`Keyboard Manager\settings.json`, `Keyboard Manager\default.json`},
	"Light Switch":             {`LightSwitch\settings.json`},
	"Mouse Highlighter":        {`MouseHighlighter\settings.json`},
	"Mouse Jump":               {`MouseJump\settings.json`},
	"Mouse Pointer Crosshairs": {`MousePointerCrosshairs\settings.json`},
	"New+":                     {`NewPlus\settings.json`},
	"Peek":                     {`Peek\settings.json`, `Peek\preview-settings.json`},
	"PowerRename":              {`PowerRename\power-rename-settings.json`},
	"Quick Accent":             {`QuickAccent\settings.json`},
	"Registry Preview":         {`RegistryPreview\settings.json`},
	"Screen Ruler":             {`Measure Tool\settings.json`},
	"Shortcut Guide":           {`Shortcut Guide\settings.json`},
	"Text Extractor":           {`TextExtractor\settings.json`},
}

// TestPowerToysTakesTheOptionsOfEveryToolItNames catches a tool that the module
// names as captured while the file with its options stays behind. File Locksmith
// and PowerRename keep a settings.json that does not hold them.
func TestPowerToysTakesTheOptionsOfEveryToolItNames(t *testing.T) {
	shipped := loadShippedApp(t, "powertoys")
	_, rest, found := strings.Cut(shipped.Notes, "the settings of these modules: ")
	list, _, ended := strings.Cut(rest, ".")
	if !found || !ended {
		t.Fatal("the notes do not list the captured tools")
	}
	named := map[string]bool{}
	for _, tool := range strings.Split(strings.Replace(list, " and ", ", ", 1), ", ") {
		tool, _, _ = strings.Cut(tool, " with ")
		named[tool] = true
		if powerToysOptionFiles[tool] == nil {
			t.Errorf("the notes name %q, and no option file is known for it", tool)
		}
	}
	captured, restored := map[string]bool{}, map[string]bool{}
	for _, file := range shipped.Capture.Files {
		captured[file.Source] = true
	}
	for _, entry := range shipped.Restore {
		restored[entry.Target] = true
	}
	for tool, files := range powerToysOptionFiles {
		if !named[tool] {
			t.Errorf("the notes do not name %q", tool)
		}
		for _, file := range files {
			path := `%LOCALAPPDATA%\Microsoft\PowerToys\` + file
			if !captured[path] || !restored[path] {
				t.Errorf("%s: %s is captured %t, restored %t", tool, file, captured[path], restored[path])
			}
		}
	}
}

// TestShippedRestoresKeepTheListsOfThisComputer catches a module that replaces a
// list in which the app finds its accounts, pairings or profiles. The login of
// this computer lies in another place, so after such a restore the app no longer
// finds it, and the person is signed out.
func TestShippedRestoresKeepTheListsOfThisComputer(t *testing.T) {
	catalog, err := modules.GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range []struct {
		module, path, source string
		// merged: the restore adds the entries of the save to the list.
		merged bool
	}{
		{module: "azure-data-studio", path: `%APPDATA%\azuredatastudio\User\settings.json`, source: "microsoft/azuredatastudio src/sql/platform/connection/common/connectionStore.ts:56: the credential store has the password of each connection in the list"},
		{module: "kvirc", path: `%USERPROFILE%\kvirc4.ini`, source: "kvirc/KVIrc src/kvirc/kernel/KviApplication_setup.cpp:337: LocalKvircDirectory, the folder with the servers and the logins"},
		{module: "mysql-workbench", path: `%APPDATA%\MySQL\Workbench\connections.xml`, source: "mysql/mysql-workbench backend/wbprivate/workbench/wb_context.cpp:84: the connections, whose passwords are in the vault"},
		{module: "mysql-workbench", path: `%APPDATA%\MySQL\Workbench\server_instances.xml`, source: "mysql/mysql-workbench backend/wbprivate/workbench/wb_context.cpp:83: the servers of these connections"},
		{module: "obsidian", path: `%APPDATA%\obsidian\obsidian.json`, source: "sotashimozono/obsidian-remote-ssh docs/en/architecture/shadow-vault.md: the vaults by their ID", merged: true},
		{module: "ssms", path: `%APPDATA%\Microsoft\SQL Server Management Studio\20.0\UserSettings.xml`, source: "HermesSilva/C-Otter src/db/connection_import.hpp:16: the recent connections, whose passwords are in the Windows Credential Manager"},
		{module: "ssms", path: `%APPDATA%\Microsoft\SQL Server Management Studio\21.0\UserSettings.xml`, source: "HermesSilva/C-Otter src/db/connection_import.hpp:16: the recent connections, whose passwords are in the Windows Credential Manager"},
		{module: "zotero", path: `%APPDATA%\Zotero\Zotero\profiles.ini`, source: "mozilla-firefox/firefox toolkit/profile/nsToolkitProfileService.cpp: the profile that opens, and with it the signed-in account"},
	} {
		t.Run(list.module+"/"+list.path, func(t *testing.T) {
			for _, entry := range loadShippedApp(t, list.module).Restore {
				inside := strings.HasPrefix(strings.ToLower(list.path), strings.ToLower(entry.Target)+`\`)
				if !inside && !strings.EqualFold(entry.Target, list.path) {
					continue
				}
				if !list.merged || entry.Type != "merge-json" {
					t.Errorf("a restore replaces the list: %+v", entry)
				}
			}
			for _, former := range catalog["apps."+list.module].Former {
				inside := strings.HasPrefix(strings.ToLower(list.path), strings.ToLower(former.Target)+`\`)
				if (inside || strings.EqualFold(former.Target, list.path)) && former.Reason == "" {
					t.Errorf("a restore of an older save replaces the list: %+v", former)
				}
			}
		})
	}
}

// TestCapturedEditorSettingsAreNamedAsAPlaceForALogin covers the one exception
// that the capture specification makes: these editors keep their settings.json,
// although it can hold a login or a key.
func TestCapturedEditorSettingsAreNamedAsAPlaceForALogin(t *testing.T) {
	const proxy, authorization, extensions = "http.proxy,", "http.proxyAuthorization", "keys of extensions"
	const terminal, mcp = "terminal.integrated.env.*", "mcp"
	for app, settings := range map[string][]string{
		"vscode":   {proxy, authorization, extensions, terminal, mcp},
		"vscodium": {proxy, authorization, extensions, terminal, mcp},
		// These two have a file of their own for MCP servers, but they import
		// the settings of VS Code, which can hold that section.
		"cursor":   {proxy, authorization, extensions, terminal, mcp},
		"windsurf": {proxy, authorization, extensions, terminal, mcp},
		// Built on VS Code 1.82, which knew no MCP servers.
		"azure-data-studio": {proxy, authorization, extensions, terminal},
		// Theia has no terminal.integrated.env.*; its profiles take an env.
		"arduino-ide": {proxy, authorization, extensions, "terminal.integrated.profiles.*"},
	} {
		t.Run(app, func(t *testing.T) {
			shipped := loadShippedApp(t, app)
			if !slices.ContainsFunc(shipped.Capture.Files, func(file modules.CaptureFile) bool {
				return strings.HasSuffix(file.Source, "settings.json")
			}) {
				t.Error("settings.json is not captured, so the exception no longer applies")
			}
			for name, text := range map[string]string{"notes": shipped.Notes, "secrets.warning": shipped.Secrets.Warning} {
				// Other sentences name MCP files too, so look only at this one.
				_, text, found := strings.Cut(text, "settings.json is captured as it is.")
				if !found {
					t.Errorf("%s does not say that settings.json is captured as it is", name)
				}
				for _, want := range settings {
					if !strings.Contains(text, want) {
						t.Errorf("%s does not name %s", name, want)
					}
				}
			}
		})
	}
}
