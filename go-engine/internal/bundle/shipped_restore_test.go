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
	for _, capture := range captures {
		catalog := map[string]*modules.Module{
			capture.Module: loadShippedApp(t, strings.TrimPrefix(capture.Module, "apps.")),
		}
		for _, host := range []string{"windows", "linux", "darwin"} {
			t.Run(capture.Module+"/from "+capture.CapturedOn+"/on "+host, func(t *testing.T) {
				wantRestore, wantVerify := capture.RestoredOn[host], capture.VerifiedOn[host]
				if host == "windows" {
					// Windows runs a capture as it is.
					wantRestore, wantVerify = capture.Restore, capture.Verify
				}
				mf := &manifest.Manifest{
					Version: 1,
					Restore: slices.Clone(capture.Restore),
					Verify:  slices.Clone(capture.Verify),
				}

				ProjectConfigForHost(mf, catalog, host)

				for _, want := range wantRestore {
					if !slices.ContainsFunc(mf.Restore, func(got manifest.RestoreEntry) bool {
						return reflect.DeepEqual(got, want)
					}) {
						t.Errorf("this entry is not restored any more: %+v\nentries now: %+v", want, mf.Restore)
					}
				}
				if len(mf.Verify)+len(wantVerify) > 0 && !reflect.DeepEqual(mf.Verify, wantVerify) {
					t.Errorf("checks are %+v, and were %+v", mf.Verify, wantVerify)
				}
			})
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
						if err := os.MkdirAll(pathOnMachine(restore.Target, machine), 0o755); err != nil {
							t.Fatal(err)
						}
					}
					for _, verify := range verifies {
						asksForProgram := slices.Contains(commandsOnPath[row.module], verify.Command) ||
							programOfDefaultInstall[row.module] == verify.Path+verify.Command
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
	"cursor":       {"cursor"},
	"rustup-cargo": {"rustup", "cargo"},
	"windsurf":     {"windsurf"},
}

// programOfDefaultInstall names the check of each app that asks whether the
// program is there. A default install through winget satisfies it. A check for
// a restored folder is no replacement: it fails when nothing was restored, and
// it holds after a restore without the program.
var programOfDefaultInstall = map[string]string{
	"calibre":       `%ProgramFiles%\Calibre2\calibre.exe`,
	"claude-code":   "claude",
	"everything":    `%ProgramFiles%\Everything\Everything.exe`,
	"flow-launcher": `%LOCALAPPDATA%\FlowLauncher\Flow.Launcher.exe`,
	"putty":         "putty",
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
