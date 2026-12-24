// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
	"github.com/Artexis10/endstate/go-engine/internal/restore"
)

// roundTripRow is one shipped module on two invented computers. Paths are
// written as the module writes them.
type roundTripRow struct {
	module string
	// saved is what computer A holds and computer B gets.
	saved map[string]string
	// leftBehind is what computer A holds and computer B does not get.
	leftBehind map[string]string
	// other is what the second computer B holds before the restore.
	other map[string]string
}

var roundTripRows = []roundTripRow{
	{
		module: "mgba",
		saved: map[string]string{
			`%APPDATA%\mGBA\config.ini`: "[ports.qt]\nvolume=128\nfastForwardRatio=4\n",
			`%APPDATA%\mGBA\qt.ini`:     "[shortcutKey]\nfullscreen=Ctrl+F\n",
		},
		other: map[string]string{
			`%APPDATA%\mGBA\config.ini`:        "[ports.qt]\nvolume=64\n",
			`%APPDATA%\mGBA\qt.ini`:            "[shortcutKey]\nfullscreen=F11\n",
			`%APPDATA%\mGBA\saves\example.sav`: "a save of computer B",
		},
	},
	{
		module: "minikube",
		saved: map[string]string{
			`%USERPROFILE%\.minikube\config\config.json`: "{\n    \"cpus\": \"4\",\n    \"memory\": \"8192\"\n}",
		},
		other: map[string]string{
			`%USERPROFILE%\.minikube\config\config.json`:           "{\n    \"driver\": \"docker\"\n}",
			`%USERPROFILE%\.minikube\profiles\example\config.json`: "a cluster of computer B",
		},
	},
	{
		module: "mongodb-compass",
		saved: map[string]string{
			`%APPDATA%\MongoDB Compass\FavoriteQueries\example.json`: `{"_name":"Example query"}`,
			`%APPDATA%\MongoDB Compass\SavedPipelines\example.json`:  `{"name":"Example pipeline"}`,
		},
		leftBehind: map[string]string{
			`%APPDATA%\MongoDB Compass\AppPreferences\General.json`: `{"proxy":"invented-login"}`,
			`%APPDATA%\MongoDB Compass\Connections\example.json`:    `{"connectionSecrets":"invented-login"}`,
		},
		other: map[string]string{
			`%APPDATA%\MongoDB Compass\AppPreferences\General.json`: `{"theme":"DARK"}`,
			`%APPDATA%\MongoDB Compass\FavoriteQueries\other.json`:  `{"_name":"Query of computer B"}`,
		},
	},
	{
		module: "netbeans",
		saved: map[string]string{
			`%APPDATA%\NetBeans\25\config\Editors\Preferences\org-netbeans-modules-editor-settings-CustomPreferences.xml`:                 "<editor-preferences>all languages</editor-preferences>\n",
			`%APPDATA%\NetBeans\25\config\Editors\text\x-java\Preferences\org-netbeans-modules-editor-settings-CustomPreferences.xml`:     "<editor-preferences>Java</editor-preferences>\n",
			`%APPDATA%\NetBeans\25\config\Editors\text\x-java\CodeTemplates\org-netbeans-modules-editor-settings-CustomCodeTemplates.xml`: "<codetemplates>Java</codetemplates>\n",
			`%APPDATA%\NetBeans\25\config\Editors\FontsColors\Example\org-netbeans-modules-editor-settings-CustomFontsColors.xml`:         "<fontscolors>computer A</fontscolors>\n",
			`%APPDATA%\NetBeans\25\config\Editors\Keybindings\Example\org-netbeans-modules-editor-settings-CustomKeybindings.xml`:         "<bindings>computer A</bindings>\n",
			`%APPDATA%\NetBeans\25\config\Keymaps\Example\O-F9.shadow`:                                                                    "computer A",
		},
		leftBehind: map[string]string{
			`%APPDATA%\NetBeans\25\config\Preferences\org\netbeans\modules\keyring.properties`: "example=invented-login\n",
			`%APPDATA%\NetBeans\25\config\Database\Wallets\example\cwallet.sso`:                "invented-login",
		},
		other: map[string]string{
			`%APPDATA%\NetBeans\25\config\Editors\Preferences\org-netbeans-modules-editor-settings-CustomPreferences.xml`: "<editor-preferences>computer B</editor-preferences>\n",
			`%APPDATA%\NetBeans\25\config\Preferences\org\netbeans\modules\keyring.properties`:                            "example=login of computer B\n",
		},
	},
	{
		module: "okular",
		saved: map[string]string{
			`%LOCALAPPDATA%\okularrc`:            "[Desktop Entry]\nFullScreen=false\n",
			`%LOCALAPPDATA%\okular\okularpartrc`: "[PageView]\nViewMode=Facing\n",
		},
		other: map[string]string{
			`%LOCALAPPDATA%\okularrc`:                       "[Desktop Entry]\nFullScreen=true\n",
			`%LOCALAPPDATA%\okular\okularpartrc`:            "[PageView]\nViewMode=Single\n",
			`%LOCALAPPDATA%\okular\docdata\example.pdf.xml`: "a page of computer B",
		},
	},
	{
		module: "openscad",
		saved: map[string]string{
			`%USERPROFILE%\Documents\OpenSCAD\libraries\example\gear.scad`:   "module gear() {}\n",
			`%LOCALAPPDATA%\OpenSCAD\templates\example.json`:                 `{"key":"example"}`,
			`%LOCALAPPDATA%\OpenSCAD\color-schemes\editor\example-dark.json`: `{"name":"Example Dark"}`,
		},
		leftBehind: map[string]string{
			`%LOCALAPPDATA%\OpenSCAD\ai_settings.json`: `{"key":"an invented key"}`,
		},
		other: map[string]string{
			`%USERPROFILE%\Documents\OpenSCAD\libraries\other\nut.scad`: "module nut() {}\n",
			`%LOCALAPPDATA%\OpenSCAD\ai_settings.json`:                  `{"key":"another invented key"}`,
			`%LOCALAPPDATA%\OpenSCAD\templates\example.json`:            `{"key":"other"}`,
		},
	},
	{
		module: "openshot",
		saved: map[string]string{
			`%USERPROFILE%\.openshot_qt\openshot.settings`: `[{"setting":"theme","value":"Humanity: Dark"}]`,
		},
		other: map[string]string{
			`%USERPROFILE%\.openshot_qt\openshot.settings`: `[{"setting":"theme","value":"Retro"}]`,
			`%USERPROFILE%\.openshot_qt\backup.osp`:        "a project of computer B",
		},
	},
	{
		module: "podman-desktop",
		saved: map[string]string{
			`%USERPROFILE%\.config\containers\registries.conf`: "unqualified-search-registries = [\"registry.example\"]\n",
		},
		leftBehind: map[string]string{
			`%USERPROFILE%\.config\containers\containers.conf`:                                 "[engine]\nactive_service = \"computer-a\"\n",
			`%USERPROFILE%\.local\share\containers\podman-desktop\configuration\settings.json`: `{"example":"computer A"}`,
		},
		other: map[string]string{
			`%USERPROFILE%\.config\containers\registries.conf`: "unqualified-search-registries = [\"other.example\"]\n",
			`%USERPROFILE%\.config\containers\containers.conf`: "[engine]\nactive_service = \"computer-b\"\n",
		},
	},
	{
		module: "pycharm-professional",
		saved: map[string]string{
			`%APPDATA%\JetBrains\PyCharm2026.1\options\editor.xml`:         "<application>editor of computer A</application>\n",
			`%APPDATA%\JetBrains\PyCharm2026.1\options\windows\keymap.xml`: "<application>keymap of computer A</application>\n",
			`%APPDATA%\JetBrains\PyCharm2026.1\keymaps\example.xml`:        "<keymap/>\n",
			`%APPDATA%\JetBrains\PyCharm2026.1\disabled_plugins.txt`:       "org.example.plugin\n",
		},
		leftBehind: map[string]string{
			`%APPDATA%\JetBrains\PyCharm2026.1\options\llm.mcpServers.xml`: "<application>invented-key</application>\n",
		},
		other: map[string]string{
			`%APPDATA%\JetBrains\PyCharm2026.1\options\editor.xml`:         "<application>editor of computer B</application>\n",
			`%APPDATA%\JetBrains\PyCharm2026.1\options\llm.mcpServers.xml`: "<application>key of computer B</application>\n",
		},
	},
	{
		// The two places have a file of the same name, and a save keeps both apart.
		module: "snipaste",
		saved: map[string]string{
			`%LOCALAPPDATA%\Packages\45479liulios.17062D84F7C46_p7pnf6hceqser\LocalState\config.ini`: "[Hotkey]\nsnip=F1\n",
			`%APPDATA%\Snipaste\config.ini`: "[Hotkey]\nsnip=F2\n",
		},
		other: map[string]string{
			`%APPDATA%\Snipaste\config.ini`:      "[Hotkey]\nsnip=F9\n",
			`%APPDATA%\Snipaste\history\one.png`: "a snip of computer B",
		},
	},
	{
		// The versions have files of the same name, and a save keeps them apart.
		module: "ssms",
		saved: map[string]string{
			`%APPDATA%\Microsoft\SQL Server Management Studio\19.0\NewSettings.vssettings`: "<UserSettings>19</UserSettings>\n",
			`%APPDATA%\Microsoft\SQL Server Management Studio\20.0\NewSettings.vssettings`: "<UserSettings>20</UserSettings>\n",
		},
		leftBehind: map[string]string{
			`%APPDATA%\Microsoft\SQL Server Management Studio\19.0\UserSettings.xml`: "<SqlStudio>an invented password</SqlStudio>\n",
			`%APPDATA%\Microsoft\SQL Server Management Studio\RegSrvr17.xml`:         "<model>an invented password</model>\n",
		},
		other: map[string]string{
			`%APPDATA%\Microsoft\SQL Server Management Studio\19.0\NewSettings.vssettings`: "<UserSettings>B</UserSettings>\n",
			`%APPDATA%\Microsoft\SQL Server Management Studio\RegSrvr17.xml`:               "<model>computer B</model>\n",
		},
	},
	{
		module: "zettlr",
		saved: map[string]string{
			`%APPDATA%\Zettlr\custom.css`:           "#editor { font-size: 14pt; }\n",
			`%APPDATA%\Zettlr\dict\ex-EX\ex-EX.dic`: "1\nexample\n",
		},
		leftBehind: map[string]string{
			`%APPDATA%\Zettlr\config.json`: `{"openPaths":["a folder of computer A"]}`,
		},
		other: map[string]string{
			`%APPDATA%\Zettlr\custom.css`:           "#editor { font-size: 9pt; }\n",
			`%APPDATA%\Zettlr\config.json`:          `{"openPaths":["a folder of computer B"]}`,
			`%APPDATA%\Zettlr\dict\ot-OT\ot-OT.dic`: "1\nother\n",
		},
	},
}

// A module that saves settings and names no restore entry for them gives a
// person a save that brings nothing back. Each row fails without the entries.
func TestShippedSettingsComeBackOnTheNextComputer(t *testing.T) {
	for _, row := range roundTripRows {
		for name, before := range map[string]map[string]string{"empty computer": nil, "computer with other settings": row.other} {
			t.Run(row.module+"/"+name, func(t *testing.T) {
				originalRoot := resolveRepoRootFn
				root := t.TempDir()
				resolveRepoRootFn = func() string { return root }
				t.Cleanup(func() { resolveRepoRootFn = originalRoot })

				computerA, computerB := t.TempDir(), t.TempDir()
				putOnComputer(t, computerA, row.saved)
				putOnComputer(t, computerA, row.leftBehind)
				putOnComputer(t, computerB, before)
				filesBefore := filesOnComputer(t, computerB)

				save := saveShippedApp(t, row.module, computerA)
				manifestPath := openSaveOnComputer(t, save, computerB)
				withMockDriver(&mockDriver{installed: map[string]bool{}}, func() {
					got, envErr := RunRestore(RestoreFlags{Manifest: manifestPath, EnableRestore: true})
					if envErr != nil {
						t.Fatalf("restore: %+v", envErr)
					}
					for _, result := range got.(*RestoreData).Results {
						if result.Status == "failed" {
							t.Errorf("restore result = %+v", result)
						}
					}
				})

				want := maps.Clone(before)
				if want == nil {
					want = map[string]string{}
				}
				maps.Copy(want, row.saved)
				wantFiles := map[string]string{}
				for authored, content := range want {
					wantFiles[onComputer(authored, "")] = content
				}
				if restored := filesOnComputer(t, computerB); !reflect.DeepEqual(restored, wantFiles) {
					t.Fatalf("files after the restore = %v\nwant %v", restored, wantFiles)
				}

				if _, envErr := RunRevert(RevertFlags{}); envErr != nil {
					t.Fatalf("undo: %+v", envErr)
				}
				if undone := filesOnComputer(t, computerB); !reflect.DeepEqual(undone, filesBefore) {
					t.Fatalf("files after the undo = %v\nwant %v", undone, filesBefore)
				}
			})
		}
	}
}

// registryRow is one shipped module that saves a whole registry key. The app
// keeps a credential of its own below that key.
type registryRow struct {
	module, key string
	// lines are the export of the key, without its header.
	lines string
	// setting is a value that the save must hold. Every text "invented-" is
	// part of a credential.
	setting string
}

var registryRows = []registryRow{
	{
		module: "meshlab",
		key:    `HKCU\Software\VCG\MeshLab_64bit_fp`,
		lines: "[HKEY_CURRENT_USER\\Software\\VCG\\MeshLab_64bit_fp]\r\n" +
			"\"MeshLab::System::highPrecisionRendering\"=\"true\"\r\n" +
			"\"SketchFab Code\"=\"invented-token\"\r\n\"UID\"=\"invented-id\"\r\n\r\n",
		setting: `"MeshLab::System::highPrecisionRendering"="true"`,
	},
	{
		module: "meshlab",
		key:    `HKCU\Software\VCG\MeshLab_64bit_dp`,
		lines: "[HKEY_CURRENT_USER\\Software\\VCG\\MeshLab_64bit_dp]\r\n" +
			"\"MeshLab::System::highPrecisionRendering\"=\"true\"\r\n" +
			"\"SketchFab Code\"=\"invented-token\"\r\n\"UID\"=\"invented-id\"\r\n\r\n",
		setting: `"MeshLab::System::highPrecisionRendering"="true"`,
	},
	{
		module: "moonlight",
		key:    `HKCU\Software\Moonlight Game Streaming Project\Moonlight`,
		lines: "[HKEY_CURRENT_USER\\Software\\Moonlight Game Streaming Project\\Moonlight]\r\n" +
			"\"width\"=dword:00000780\r\n" +
			"\"key\"=\"invented-key\"\r\n\"certificate\"=\"invented-certificate\"\r\n\"uniqueid\"=\"invented-id\"\r\n\r\n" +
			"[HKEY_CURRENT_USER\\Software\\Moonlight Game Streaming Project\\Moonlight\\hosts]\r\n\"size\"=\"invented-size\"\r\n\r\n" +
			"[HKEY_CURRENT_USER\\Software\\Moonlight Game Streaming Project\\Moonlight\\hosts\\1]\r\n\"srvcert\"=\"invented-host\"\r\n\r\n" +
			"[HKEY_CURRENT_USER\\Software\\Moonlight Game Streaming Project\\Moonlight\\hostsbackup\\1]\r\n\"srvcert\"=\"invented-host\"\r\n\r\n",
		setting: `"width"=dword:00000780`,
	},
	{
		module: "openscad",
		key:    `HKCU\Software\OpenSCAD\OpenSCAD`,
		lines: "[HKEY_CURRENT_USER\\Software\\OpenSCAD\\OpenSCAD\\3dview]\r\n" +
			"\"colorscheme\"=\"Example Dark\"\r\n\r\n" +
			"[HKEY_CURRENT_USER\\Software\\OpenSCAD\\OpenSCAD\\printing]\r\n" +
			"\"octoPrintApiKey\"=\"invented-key\"\r\n\r\n",
		setting: `"colorscheme"="Example Dark"`,
	},
}

// The save of such a module must hold the settings, must not hold the
// credential, and must name an entry that imports exactly this key. The import
// itself needs Windows: the synthetic round trip of the module proves it there.
func TestShippedRegistrySettingsHaveAnImportWithoutTheCredential(t *testing.T) {
	for _, row := range registryRows {
		t.Run(row.module+"/"+row.key, func(t *testing.T) {
			module := loadShippedModule(t, row.module)
			atCapture := slices.IndexFunc(module.Capture.RegistryKeys, func(entry modules.CaptureRegistryKey) bool { return entry.Key == row.key })
			atRestore := slices.IndexFunc(module.Restore, func(entry modules.RestoreDef) bool {
				return entry.Type == "registry-import" && entry.Target == row.key
			})
			if atCapture < 0 || atRestore < 0 || !module.Restore[atRestore].Backup {
				t.Fatalf("no capture and import with a backup for %s: %+v, %+v", row.key, module.Capture.RegistryKeys, module.Restore)
			}
			captured, imported := module.Capture.RegistryKeys[atCapture], module.Restore[atRestore]

			scope, conflicts := modules.ResolveRegistrySecretScope(module)
			if len(conflicts) != 0 {
				t.Fatalf("conflicts = %+v", conflicts)
			}
			filtered, _, err := registryfile.FilterSecrets(encodeUTF16("Windows Registry Editor Version 5.00\r\n\r\n"+row.lines), captured.Key, scope)
			if err != nil {
				t.Fatal(err)
			}
			if text := decodeUTF16(filtered); !strings.Contains(text, row.setting) || strings.Contains(text, "invented-") {
				t.Fatalf("saved export = %q", text)
			}

			save := t.TempDir()
			putFile(t, filepath.Join(save, filepath.FromSlash(strings.Replace(captured.Dest, "apps/", "payload/apps/", 1))), string(filtered))
			action := restore.RestoreAction{Type: imported.Type, Source: imported.Source, Target: imported.Target, Backup: imported.Backup}
			if err := restore.ValidateRegistryImportActionScope(action, restore.RestoreOptions{ManifestDir: save}); err != nil {
				t.Fatalf("the entry does not accept the saved export: %v", err)
			}
		})
	}
}

func loadShippedModule(t *testing.T, id string) *modules.Module {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", id, "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	module, err := modules.ParseModuleJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	return module
}

// saveShippedApp saves one app of a computer. The engine expands %NAME% only on
// Windows; with the expansion done here, the run is the same on every system.
func saveShippedApp(t *testing.T, id, computer string) string {
	t.Helper()
	module := loadShippedModule(t, id)
	// A registry entry would read and write the settings of the PC that runs the
	// test, so this round trip has files only.
	module.Capture.RegistryKeys = nil
	module.Restore = slices.DeleteFunc(module.Restore, func(entry modules.RestoreDef) bool { return entry.Type == "registry-import" })
	for index := range module.Capture.Files {
		module.Capture.Files[index].Source = onComputer(module.Capture.Files[index].Source, computer)
	}
	if module.Secrets != nil {
		for index := range module.Secrets.Files {
			module.Secrets.Files[index] = onComputer(module.Secrets.Files[index], computer)
		}
	}
	work := t.TempDir()
	manifestPath, save := filepath.Join(work, "manifest.jsonc"), filepath.Join(work, "save.zip")
	putFile(t, manifestPath, `{"version":1,"name":"save","apps":[]}`)
	if _, err := bundle.CreateCaptureBundle(bundle.CaptureBundleRequest{
		ManifestPath: manifestPath, OutputPath: save, EndstateVersion: "test", Modules: []*modules.Module{module},
	}); err != nil {
		t.Fatal(err)
	}
	return save
}

// openSaveOnComputer unpacks a save and gives its targets the folders of the
// computer. It returns the path of the manifest.
func openSaveOnComputer(t *testing.T, save, computer string) string {
	t.Helper()
	manifestPath, err := bundle.ExtractBundle(save)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(manifestPath)) })
	saved, err := manifest.LoadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	for index := range saved.Restore {
		saved.Restore[index].Target = onComputer(saved.Restore[index].Target, computer)
	}
	for index := range saved.Verify {
		saved.Verify[index].Path = onComputer(saved.Verify[index].Path, computer)
	}
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, manifestPath, string(encoded))
	return manifestPath
}

// onComputer places %NAME%\path of a module in a folder NAME of the computer.
func onComputer(authored, computer string) string {
	name, relative, _ := strings.Cut(strings.TrimPrefix(authored, "%"), "%")
	return filepath.Join(computer, name, filepath.FromSlash(strings.ReplaceAll(relative, `\`, "/")))
}

func putOnComputer(t *testing.T, computer string, files map[string]string) {
	t.Helper()
	for authored, content := range files {
		putFile(t, onComputer(authored, computer), content)
	}
}

func filesOnComputer(t *testing.T, computer string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(computer, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(computer, path)
		files[relative] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func encodeUTF16(text string) []byte {
	data := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(text)) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return data
}

func decodeUTF16(data []byte) string {
	units := make([]uint16, 0, len(data)/2)
	for index := 2; index+1 < len(data); index += 2 {
		units = append(units, binary.LittleEndian.Uint16(data[index:]))
	}
	return string(utf16.Decode(units))
}
