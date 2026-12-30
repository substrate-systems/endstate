// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryfile"
)

const (
	inventedCredential = "invented-credential"
	portableSetting    = "portable-setting"
	unnamedFile        = "unnamed-file"

	// noSource marks a place that no public source names. The module withholds
	// it as a precaution, and a person who knows the app can replace the mark.
	noSource = "no public source found"
)

// registryValue names one value on a key below HKCU.
type registryValue struct{ key, name string }

// credentialFile and credentialValue are places in which the app itself stores
// a saved login, a token or a key. The source is the line of the app's code or
// the document that shows it. A module that withholds the wrong file passes
// every other check, so a place does not count because its name sounds right.
type credentialFile struct{ path, source string }

type credentialValue struct {
	registryValue
	source string
}

// portableFile and portableValue are settings that a capture must still carry.
// The source says what the app writes there, so a place that can hold a
// credential does not pass as a setting.
type portableFile struct{ path, source string }

type portableValue struct {
	registryValue
	source string
}

// shippedCredentialRow is one shipped module on an invented machine.
type shippedCredentialRow struct {
	module           string
	credentialFiles  []credentialFile
	credentialValues []credentialValue
	// A row without portable settings is a module that captures nothing.
	portableFiles  []portableFile
	portableValues []portableValue
	// Folders that the app or its add-ons fill freely. The module names each
	// file that travels, so a file with any other name stays behind.
	namedFolders []string
	// Registry keys of which the sources name only some values or subkeys. The
	// module names what travels, so any other value stays behind.
	namedKeys []string
}

var shippedCredentialRows = []shippedCredentialRow{
	{
		module: "3ds-max",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU\plugcfg\example.ini`, "islandmed/SculptForge integrations/max/sculptforge_max.py: a plug-in keeps its configuration in plugcfg"},
			{`%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU\plugcfg_ln\example.ini`, "islandmed/SculptForge integrations/max/sculptforge_max.py: a plug-in keeps its configuration in plugcfg"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU\usermacros\example.mcr`, "3ds Max help, macro scripts: a script of the person"},
			{`%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU\en-US\UI\example.cuix`, "3ds Max help, custom interface files: the menus and toolbars"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU`,
		},
	},
	{
		module: "7zip",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\7-Zip\Extraction`, "PathHistory"}, "ip7z/7zip CPP/7zip/UI/Common/ZipRegistry.cpp: the folders that a person typed for an extraction"},
			{registryValue{`HKCU\Software\7-Zip\Compression`, "ArcHistory"}, "ip7z/7zip CPP/7zip/UI/Common/ZipRegistry.cpp: the archive names that a person typed"},
			{registryValue{`HKCU\Software\7-Zip\FM`, "FolderHistory"}, "ip7z/7zip CPP/7zip/UI/FileManager/ViewSettings.cpp: the addresses that a person opened"},
			{registryValue{`HKCU\Software\7-Zip\FM`, "CopyHistory"}, "ip7z/7zip CPP/7zip/UI/FileManager/ViewSettings.cpp: the targets that a person typed for a copy"},
			{registryValue{`HKCU\Software\7-Zip\FM`, "PanelPath0"}, "ip7z/7zip CPP/7zip/UI/FileManager/ViewSettings.cpp: the last folder of a panel"},
			{registryValue{`HKCU\Software\7-Zip\FM`, "PanelPath1"}, "ip7z/7zip CPP/7zip/UI/FileManager/ViewSettings.cpp: the last folder of a panel"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\7-Zip\Compression`, "Level"}, "ip7z/7zip CPP/7zip/UI/Common/ZipRegistry.cpp: the level of the compression"},
		},
	},
	{
		module: "acrobat-reader",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Adobe\Acrobat\DC\Security\ExampleId.pfx`, noSource},
			{`%APPDATA%\Adobe\Acrobat\DC\Security\ExampleId.P12`, noSource},
			{`%APPDATA%\Adobe\Acrobat\DC\Security\addressbook.acrodata`, "adamdecaf/trustprune docs/research/pdf-readers.md: addressbook.acrodata is the store of the trusted identities"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Adobe\Acrobat Reader\DC\AVGeneral\cRecentFiles\c1`, "sDI"}, "Velocidex/registry_hunter: the files that a person opened"},
			{registryValue{`HKCU\Software\Adobe\Acrobat Reader\DC\AVGeneral\cRecentFolders\c1`, "sDI"}, "Velocidex/registry_hunter: the folders that a person opened"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Adobe\Acrobat\DC\Stamps\Example.pdf`, "Adobe Acrobat help, custom stamps: a stamp file is a PDF document"},
		},
		namedFolders: []string{
			`%APPDATA%\Adobe\Acrobat\DC`,
			`%APPDATA%\Adobe\Acrobat\DC\Security`,
			`%APPDATA%\Adobe\Acrobat\DC\JavaScripts`,
		},
	},
	{
		module: "affinity-photo",
		portableFiles: []portableFile{
			{`%APPDATA%\Affinity\Photo 2\user\assets.propcol`, "BootBlock/Deguffer AffinityModelCacheProviderTests.cs: the assets"},
			{`%APPDATA%\Affinity\Photo 2\user\raster_brushes.propcol`, "BootBlock/Deguffer AffinityModelCacheProviderTests.cs: the brushes"},
		},
		namedFolders: []string{
			`%APPDATA%\Affinity\Photo 2\user`,
		},
	},
	{
		module: "aida64",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\VirtualStore\Program Files (x86)\FinalWire\AIDA64 Extreme\aida64.ini`, "dmatrix68-boop/Win-ProfileKit rules/apps/aida64extreme.json: aida64.ini holds the options with the e-mail login"},
			{`%ProgramFiles(x86)%\FinalWire\AIDA64 Extreme\aida64.ini`, "dmatrix68-boop/Win-ProfileKit rules/apps/aida64extreme.json: aida64.ini holds the options with the e-mail login"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\FinalWire\AIDA64`, "EmailPassword"}, noSource},
		},
	},
	{
		module: "aimp",
		credentialFiles: []credentialFile{
			{`%APPDATA%\AIMP\AIMP.ini`, "martin211/aimp_dotnet src/Plugins/Aimp.Demo/Plugin.cs:162: a plug-in writes its options into the configuration of the program"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\AIMP\PlayLists\example.aimppl4`, "AIMP playlist format: the tracks of one playlist"},
			{`%APPDATA%\AIMP\Skins\example.acs5`, "AIMP skin format: one skin"},
		},
		namedFolders: []string{
			`%APPDATA%\AIMP`,
		},
	},
	{
		module: "android-studio",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Google\AndroidStudio2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\Google\AndroidStudio2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\Google\AndroidStudio2026.1\options\github.xml`, noSource},
			{`%APPDATA%\Google\AndroidStudio2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Google\AndroidStudio2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\Google\AndroidStudio2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\Google\AndroidStudio2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\Google\AndroidStudio2026.1\options`,
		},
	},
	{
		module: "anki",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Anki2\prefs21.db`, "ankitects/anki qt/aqt/profiles.py:389, :660: the profile holds syncKey"},
			{`%APPDATA%\Anki2\addons21\example\meta.json`, "ankitects/anki qt/aqt/addons.py:332: the options of an add-on"},
			{`%APPDATA%\Anki2\addons21\example\user_files\account.json`, "ankitects/anki qt/aqt/addons.py:743: an add-on writes what it likes there"},
		},
	},
	{
		module: "antidupl",
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\AntiDupl.NET\user\profiles\default.xml`, "ermig1979/AntiDupl src/AntiDupl.NET.WinForms/CoreOptions.cs: how it compares, and the folders"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\AntiDupl.NET\user`,
			`%LOCALAPPDATA%\AntiDupl.NET\user\profiles`,
		},
	},
	{
		module: "anydesk",
		credentialFiles: []credentialFile{
			{`%APPDATA%\AnyDesk\user.conf`, "gist.github.com/oropesa/a058c813ffb25ee696104d660cca6e5a: ad.anynet.auth_tokens"},
			{`%APPDATA%\AnyDesk\service.conf`, "aakashraman/roguermm src/roguermm/parsers/anydesk.py:15: ad.anynet.pwd_hash"},
		},
	},
	{
		module: "ardour",
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\Ardour8\ardour.keys`, "Ardour/ardour gtk2_ardour/ui_config.cc: the shortcuts"},
			{`%LOCALAPPDATA%\Ardour8\templates\example\example.template`, "Ardour/ardour libs/ardour/directory_names.cc: a session template"},
			{`%LOCALAPPDATA%\Ardour8\scripts\example.lua`, "Ardour/ardour libs/ardour/directory_names.cc: a Lua script of the person"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\Ardour8`,
		},
	},
	{
		module: "arduino-ide",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.arduinoIDE\arduino-cli.yaml`, "arduino/arduino-ide arduino-ide-extension/src/common/protocol/config-service.ts:67: the proxy with its password; src/node/config-service-impl.ts:102 writes it"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.arduinoIDE\keymaps.json`, "Theia packages/core/src/common/keybinding.ts: a key map entry is command, keybinding, context, when and args"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.arduinoIDE`,
		},
	},
	{
		module: "aria2",
		credentialFiles: []credentialFile{
			{`~/.aria2/aria2.conf`, "aria2/aria2 doc/manual-src/en/aria2c.rst:129, :1151: http-passwd, all-proxy-passwd, rpc-secret"},
			{`~/.netrc`, "aria2/aria2 doc/manual-src/en/aria2c.rst:216: --netrc-path, the logins of servers"},
		},
	},
	{
		module: "aseprite",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Aseprite\extensions\example\__pref.lua`, "aseprite/aseprite src/app/extensions.cpp:73, :904: a plug-in writes its preferences there"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Aseprite\user.aseprite-keys`, "aseprite/aseprite app/ui/keyboard_shortcuts.cpp: the shortcuts of the person"},
			{`%APPDATA%\Aseprite\scripts\example.lua`, "Aseprite documentation, scripting: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\Aseprite\extensions`,
		},
	},
	{
		module: "audacity",
		credentialFiles: []credentialFile{
			{`%APPDATA%\audacity\audacity.cfg`, "audacity/audacity@3.7.1 libraries/lib-cloud-audiocom/OAuthService.cpp:42: /cloud/audiocom/refreshToken"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\audacity\Macros\Example.txt`, "Audacity manual, macros: one command on each line"},
		},
	},
	{
		module: "autohotkey",
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\AutoHotkey\example.ahk`, "AutoHotkey documentation, scripts: a script of the person"},
			{`%USERPROFILE%\Documents\AutoHotkey\Lib\example.ahk`, "AutoHotkey documentation, script libraries: a function library"},
		},
	},
	{
		module: "avidemux",
		portableFiles: []portableFile{
			{`%APPDATA%\avidemux\config3`, "mean00/avidemux2 avidemux_core/ADM_coreUtils/src/prefs2.conf: the list of the options and the last files, without a login"},
			{`%APPDATA%\avidemux\pluginSettings\x264\3\example.json`, "mean00/avidemux2 avidemux_plugins/cmake/ve_settings_plugin.cmake: the presets of an encoder"},
			{`%APPDATA%\avidemux\custom\example.py`, "Avidemux wiki, custom scripts: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\avidemux\custom`,
		},
	},
	{
		module: "aws-cli",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.aws\config`, "aws/aws-cli awscli/customizations/configure/configure.py:58: aws_access_key_id and aws_secret_access_key"},
			{`%USERPROFILE%\.aws\credentials`, "aws/aws-cli awscli/customizations/configure/configure.py:58: aws_access_key_id and aws_secret_access_key"},
		},
	},
	{
		module: "azure-data-studio",
		credentialFiles: []credentialFile{
			{`%APPDATA%\azuredatastudio\User\globalStorage\state.vscdb`, "microsoft/vscode src/vs/platform/secrets/common/secrets.ts: the secrets of extensions are in the application storage"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\azuredatastudio\User\settings.json`, "microsoft/azuredatastudio src/sql/platform/connection/common/connectionStore.ts: the options and the connections, with the passwords in the credential store"},
			{`%APPDATA%\azuredatastudio\User\keybindings.json`, "VS Code documentation, keybindings: the shortcuts"},
			{`%APPDATA%\azuredatastudio\User\snippets\example.json`, "VS Code documentation, snippets: a snippet file of the person"},
		},
	},
	{
		module: "bash-profile",
		credentialFiles: []credentialFile{
			{`~/.bash_history`, "GNU Bash manual, HISTFILE: the commands that a person typed"},
			{`~/.zsh_history`, "Zsh manual, HISTFILE: the commands that a person typed"},
		},
		portableFiles: []portableFile{
			{`~/.bashrc`, "GNU Bash manual, startup files: a start file of the person"},
			{`~/.zshrc`, "Zsh manual, startup files: a start file of the person"},
			{`~/.inputrc`, "GNU Readline manual, init file: the key bindings"},
		},
	},
	{
		module: "betterbird",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Thunderbird\Profiles\example.default\prefs.js`, "mozilla/releases-comm-central calendar/docs/calendars.md: calendar.registry holds the address of a calendar, also a secret one"},
			{`%APPDATA%\Thunderbird\Profiles\example.default\logins.json`, "mozilla-firefox/firefox toolkit/components/passwordmgr/storage-json.sys.mjs:120"},
		},
	},
	{
		module: "biglybt",
		credentialFiles: []credentialFile{
			{`%APPDATA%\BiglyBT\azureus.config`, "BiglySoftware/BiglyBT core/src/com/biglybt/core/config/ConfigKeys.java:109, :398 (passwords), impl/ConfigurationManager.java:45 (file)"},
			{`%APPDATA%\BiglyBT\biglybt.config`, "BiglySoftware/BiglyBT core/src/com/biglybt/core/config/ConfigKeys.java:109, :398 (passwords), impl/ConfigurationManager.java:45 (file)"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\BiglyBT\tables.config`, "BiglyBT TableColumnManager.java writes column widths, positions and sort order"},
			{`%APPDATA%\BiglyBT\categories.config`, "BiglyBT CategoryManagerImpl.java writes category names and transfer limits"},
		},
		namedFolders: []string{
			`%APPDATA%\BiglyBT`,
			`%APPDATA%\BiglyBT\plugins`,
		},
	},
	{
		module: "bitwig-studio",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Bitwig Studio\.activation-1-1`, noSource},
			{`%LOCALAPPDATA%\Bitwig Studio\prefs\example.prefs`, noSource},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\Bitwig Studio\Controller Scripts\example\example.control.js`, "Bitwig controller scripting guide: the script of one controller"},
		},
	},
	{
		module: "blender",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Blender Foundation\Blender\4.0\config\userpref.blend`, "BlenderKit/BlenderKit __init__.py:2311: api_key and api_key_refresh in the add-on preferences"},
			{`%APPDATA%\Blender Foundation\Blender\4.0\config\userpref.blend1`, "BlenderKit/BlenderKit __init__.py:2311: api_key and api_key_refresh in the add-on preferences"},
			{`%APPDATA%\Blender Foundation\Blender\4.0\config\startup.blend`, "vermont42/Conjugar tools/blender/blender-mcp/addon.py:2664: an add-on keeps its API key in a property of the scene"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Blender Foundation\Blender\4.0\config\bookmarks.txt`, "Blender source space_file/fsmenu.cc: the bookmarked folders"},
			{`%APPDATA%\Blender Foundation\Blender\4.0\scripts\presets\operator\example.py`, "Blender manual, presets: the values of one tool"},
		},
		namedFolders: []string{
			`%APPDATA%\Blender Foundation\Blender\4.0\config`,
		},
	},
	{
		module: "bruno",
		credentialFiles: []credentialFile{
			{`%APPDATA%\bruno\preferences.json`, "usebruno/bruno packages/bruno-electron/src/store/preferences.js:50: the proxy with its password"},
			{`%APPDATA%\bruno\secrets.json`, "usebruno/bruno packages/bruno-electron/src/store/env-secrets.js:28: the store has the name secrets"},
			{`%APPDATA%\bruno\ai-keys.json`, "usebruno/bruno packages/bruno-electron/src/store/ai-keys.js:7"},
		},
	},
	{
		module: "cakewalk-sonar",
		portableFiles: []portableFile{
			{`%APPDATA%\Cakewalk\Cakewalk Core\ctrlsurface.dat`, "Cakewalk documentation, control surfaces: the connected control surfaces"},
			{`%APPDATA%\Cakewalk\Cakewalk Core\Config Profiles\example.ini`, "Cakewalk documentation, audio configuration: a saved audio configuration"},
		},
		namedFolders: []string{
			`%APPDATA%\Cakewalk\Cakewalk Core`,
		},
		namedKeys: []string{`HKCU\Software\Cakewalk Music Software`},
	},
	{
		module: "calibre",
		credentialFiles: []credentialFile{
			{`%APPDATA%\calibre\global.py`, "kovidgoyal/calibre src/calibre/utils/config_base.py:592 (file), utils/config.py:226: the proxies can hold a login"},
			{`%APPDATA%\calibre\global.py.json`, "kovidgoyal/calibre src/calibre/utils/config_base.py:592 (file), utils/config.py:226: the proxies can hold a login"},
			{`%APPDATA%\calibre\dynamic.pickle`, "kovidgoyal/calibre src/calibre/utils/config_base.py:469: saved answers and device options"},
			{`%APPDATA%\calibre\dynamic.pickle.json`, "kovidgoyal/calibre src/calibre/utils/config_base.py:469: saved answers and device options"},
			{`%APPDATA%\calibre\smtp.py`, "kovidgoyal/calibre src/calibre/utils/smtp.py:433, :442: relay_password"},
			{`%APPDATA%\calibre\smtp.py.json`, "kovidgoyal/calibre src/calibre/utils/smtp.py:433, :442: relay_password"},
			{`%APPDATA%\calibre\customize.py.json`, "kovidgoyal/calibre src/calibre/customize/ui.py:78: the typed options of each plug-in"},
			{`%APPDATA%\calibre\server-users.sqlite`, "kovidgoyal/calibre src/calibre/srv/users.py:222: the accounts of the content server"},
			{`%APPDATA%\calibre\ai.json`, "kovidgoyal/calibre src/calibre/ai/prefs.py:27: the keys of the AI services"},
			{`%APPDATA%\calibre\plugins\example.json`, "kovidgoyal/calibre src/calibre/utils/config_base.py:469: JSONConfig, a plug-in writes what it likes there"},
			{`%APPDATA%\calibre\plugins\example\account.json`, "kovidgoyal/calibre src/calibre/utils/config_base.py:469: JSONConfig, a plug-in writes what it likes there"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\calibre\gui.json`, "calibre src/calibre/gui2/__init__.py lists the interface defaults of this file"},
			{`%APPDATA%\calibre\shortcuts\main.json`, "calibre src/calibre/gui2/keyboard.py writes a map of shortcut names to keys"},
		},
		namedFolders: []string{
			`%APPDATA%\calibre`,
			`%APPDATA%\calibre\plugins`,
		},
	},
	{
		module: "cemu",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Cemu\keys.txt`, "cemu-project/Cemu src/Cafe/Filesystem/FST/KeyCache.cpp: the keys of the titles"},
			{`%APPDATA%\Cemu\otp.bin`, "Cemu wiki, online play: the keys of a console"},
			{`%APPDATA%\Cemu\seeprom.bin`, "Cemu wiki, online play: the keys of a console"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Cemu\settings.xml`, "cemu-project/Cemu src/config/CemuConfig.cpp: the options, with proxy_server as the person typed it"},
			{`%APPDATA%\Cemu\controllerProfiles\example.xml`, "Cemu wiki, controllers: an input profile"},
			{`%APPDATA%\Cemu\gameProfiles\example.ini`, "Cemu wiki, game profiles: the options of a game"},
		},
	},
	{
		module: "cherrytree",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\cherrytree\config.cfg`, "giuspen/cherrytree src/ct/ct_config.cc:459: proxy_password"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\cherrytree\print.cfg`, "giuspen/cherrytree ct_print.cc: the page setup"},
			{`%LOCALAPPDATA%\cherrytree\styles\example.xml`, "giuspen/cherrytree ct_config.cc: a colour scheme of the text editor"},
		},
	},
	{
		module: "cinema-4d",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Maxon\Maxon Cinema 4D 2025_1A2B3C4D\prefs\Cinema 4D.prf`, "help.maxon.net/c4d/en-us/Content/html/NETPREFS-PREF_TEAMRENDERGROUP.html.md: the security token of Team Render is a preference"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Maxon\Maxon Cinema 4D 2025_1A2B3C4D\library\layout\example.l4d`, "Maxon help, layouts: the places of the windows"},
			{`%APPDATA%\Maxon\Maxon Cinema 4D 2025_1A2B3C4D\library\scripts\example.py`, "Cinema 4D Python SDK, Script Manager: .py"},
		},
	},
	{
		module: "claude-code",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.claude\settings.json`, "code.claude.com/docs/en/settings: env takes ANTHROPIC_API_KEY and other variables"},
			{`%USERPROFILE%\.claude\settings.local.json`, "code.claude.com/docs/en/settings: env takes ANTHROPIC_API_KEY and other variables"},
			{`%USERPROFILE%\.claude\.credentials.json`, "starbaser/ccproxy README.md: the sign-in tokens"},
			{`%USERPROFILE%\.claude.json`, "domdomegg/call-mcp src/auth.ts: the servers with their headers and tokens"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.claude\CLAUDE.md`, "Claude Code documentation, memory: instructions that a person writes for the assistant"},
			{`%USERPROFILE%\.claude\keybindings.json`, "code.claude.com/docs/en/keybindings: actions and their keys"},
			{`%USERPROFILE%\.claude\rules\example.md`, "code.claude.com/docs/en/memory: a rule for every project"},
			{`%USERPROFILE%\.claude\agents\example.md`, "code.claude.com/docs/en/sub-agents: the instructions of a subagent; it can hold mcpServers and hooks of its own, which the warning says"},
			{`%USERPROFILE%\.claude\output-styles\example.md`, "code.claude.com/docs/en/output-styles: instructions that adjust the answers"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.claude`,
		},
	},
	{
		module: "claude-desktop",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Claude\claude_desktop_config.json`, "modelcontextprotocol/docs quickstart/user.mdx:44, :198: env of a server takes keys"},
			{`%APPDATA%\Claude\config.json`, "Neo-Isshin/omniclock docs/CLAUDE_DESKTOP_OAUTH.md:7: oauth:tokenCache"},
		},
	},
	{
		module: "claws-mail",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Claws-mail\accountrc`, "git.claws-mail.org claws.git src/prefs_account.c:694: oauth2_client_secret"},
			{`%APPDATA%\Claws-mail\clawsrc`, "git.claws-mail.org claws.git src/prefs_common.c:1346: master_passphrase"},
			{`%APPDATA%\Claws-mail\passwordstorerc`, "eworm-de/claws-mail src/passwordstore.c:452"},
			{`%APPDATA%\Claws-mail\folderlist.xml`, "eworm-de/claws-mail src/plugins/rssyl/rssyl.c:294: auth_pass, the password of a feed"},
			{`%APPDATA%\Claws-mail\folderlist.xml.bak`, "eworm-de/claws-mail src/plugins/rssyl/rssyl.c:294: auth_pass, the password of a feed"},
			{`%APPDATA%\Claws-mail\addrbook\addrbook--index.xml`, "eworm-de/claws-mail src/addrindex.c:102: bind-pass, the password of a directory server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Claws-mail\matcherrc`, "Claws Mail src/matcher.c: the filter rules"},
			{`%APPDATA%\Claws-mail\menurc`, "Claws Mail src/main.c: the shortcuts of the menus"},
		},
	},
	{
		module: "clink",
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\clink\example.lua`, "Clink documentation, Lua scripts: a script of the person"},
			{`%LOCALAPPDATA%\clink\.inputrc`, "Clink documentation, init file: the key bindings"},
		},
	},
	{
		module: "clion",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\CLion2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\CLion2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\CLion2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\CLion2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\CLion2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\CLion2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\CLion2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\CLion2026.1\options`,
		},
	},
	{
		module: "cmder",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\cmder_config\config\user-ConEmu.xml`, "ConEmu/ConEmu src/ConEmu/Options.cpp:3938: Update.ProxyPassword"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\cmder_config\config\user_aliases.cmd`, "cmderdev/cmder README: the aliases of the person"},
			{`%USERPROFILE%\cmder_config\config\cmder_prompt_config.lua`, "cmderdev/cmder README: the look of the prompt"},
		},
	},
	{
		module: "cobian-reflector",
		credentialFiles: []credentialFile{
			{`%APPDATA%\CobianSoft\Cobian Reflector\example.xml`, noSource},
			{`%APPDATA%\CobianSoft\Cobian Reflector\Lists\example.xml`, noSource},
			{`%APPDATA%\CobianSoft\Cobian Reflector\Settings\example.ini`, noSource},
		},
		namedFolders: []string{
			`%APPDATA%\CobianSoft\Cobian Reflector`,
		},
	},
	{
		module: "code-blocks",
		credentialFiles: []credentialFile{
			{`%APPDATA%\CodeBlocks\default.conf`, "Code::Blocks src/sdk/findreplacedlg.cpp: /replace_options/last, the searches that a person typed"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\CodeBlocks\UserTemplates\example\example.cbp`, "Code::Blocks wiki, user templates: a project that the person saved as a template"},
		},
	},
	{
		module: "conda",
		credentialFiles: []credentialFile{
			{`~/.condarc`, "conda/conda docs/source/user-guide/configuration/settings.rst:350: proxy_servers with user name and password"},
			{`~/.conda/.condarc`, "conda/conda docs/source/user-guide/configuration/settings.rst:350: proxy_servers with user name and password"},
			{`~/.config/conda/.condarc`, "conda/conda docs/source/user-guide/configuration/settings.rst:350: proxy_servers with user name and password"},
		},
	},
	{
		module: "conemu",
		credentialFiles: []credentialFile{
			{`%APPDATA%\ConEmu.xml`, "ConEmu/ConEmu src/ConEmu/Options.cpp:3938: Update.ProxyPassword"},
			{`%APPDATA%\.ConEmu.xml`, "ConEmu/ConEmu src/ConEmu/Options.cpp:3938: Update.ProxyPassword"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\ConEmu\.Vanilla`, "Update.ProxyPassword"}, "ConEmu/ConEmu src/ConEmu/Options.cpp:3938: Update.ProxyPassword"},
			{registryValue{`HKCU\Software\ConEmu\.Vanilla`, "CmdLineHistory"}, "ConEmu/ConEmu src/ConEmu/Options.cpp:4203: the commands that a person typed"},
			{registryValue{`HKCU\Software\ConEmu\.Vanilla`, "FindText"}, "ConEmu/ConEmu src/ConEmu/Options.cpp:2978: the text that a person searched for last"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\ConEmu\.Vanilla`, "FontName"}, "ConEmu source, Options.cpp: the font"},
		},
	},
	{
		module: "cryptomator",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Cryptomator\settings.json`, "cryptomator/cryptomator src/main/java/org/cryptomator/common/settings/SettingsJson.java:43: licenseKey"},
			{`%APPDATA%\Cryptomator\keychain.json`, noSource},
		},
	},
	{
		module: "cursor",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.cursor\mcp.json`, "bernierllc/brain-trust-mcp docs/MCP_CLIENT_HEADERS.md: headers of a server with a token"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Cursor\User\keybindings.json`, "VS Code documentation, keybindings: an entry is key, command, when and args"},
		},
		namedFolders: []string{
			`%APPDATA%\Cursor\User`,
			`%USERPROFILE%\.cursor`,
		},
	},
	{
		module: "darktable",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\darktable\darktablerc`, "darktable-org/darktable src/lua/preferences.c:238, darktable-org/lua-scripts contrib/immich.lua:904: immich_key"},
			{`%LOCALAPPDATA%\darktable\lua\.git\config`, "git-scm.com/docs/git-clone: the address of a repository, also one with a token"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\darktable\shortcutsrc`, "darktable manual, shortcuts: one shortcut on each line"},
			{`%LOCALAPPDATA%\darktable\user.css`, "darktable manual, themes: a CSS style sheet"},
			{`%LOCALAPPDATA%\darktable\data.db`, "darktable manual, darktable folder: styles, presets and tags; the code of the export modules keeps no password in a preset"},
			{`%LOCALAPPDATA%\darktable\lua\example.lua`, "darktable manual, Lua: a script of the person"},
		},
	},
	{
		module: "datagrip",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\DataGrip2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\DataGrip2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\DataGrip2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\DataGrip2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\DataGrip2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\DataGrip2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\DataGrip2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\DataGrip2026.1\options`,
		},
	},
	{
		module: "dbeaver",
		credentialFiles: []credentialFile{
			{`%APPDATA%\DBeaverData\workspace6\General\.dbeaver\data-sources.json`, "dbeaver/dbeaver plugins/org.jkiss.dbeaver.registry/src/org/jkiss/dbeaver/registry/DataSourceSerializerModern.java:1168: driver properties in plain text"},
			{`%APPDATA%\DBeaverData\workspace6\General\.dbeaver\.data-sources.json.bak`, "dbeaver/dbeaver plugins/org.jkiss.dbeaver.registry/src/org/jkiss/dbeaver/registry/DataSourceSerializerModern.java:1168: driver properties in plain text"},
			{`%APPDATA%\DBeaverData\workspace6\General\.dbeaver\credentials-config.json`, "dbeaver/dbeaver plugins/org.jkiss.dbeaver.registry/src/org/jkiss/dbeaver/registry/DataSourceSerializerModern.java:346: the user names and passwords"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\DBeaverData\workspace6\General\Scripts\example.sql`, "DBeaver documentation, script management: an SQL script; what a person typed there comes as it is"},
		},
	},
	{
		module: "dbpoweramp",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Illustrate\dBpoweramp`, "AccountPassword"}, noSource},
			{registryValue{`HKCU\Software\Illustrate\dBpoweramp\dMCCodec\FLAC`, "AccountPassword"}, noSource},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Illustrate\dBpoweramp\dMCCodec\FLAC`, "DMCUserFolderStr"}, "Winapp2 D.ini lists this value as the last output folder of the converter"},
		},
	},
	{
		module: "dbgate",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.dbgate\connections.jsonl`, "dbgate/dbgate packages/api/src/controllers/connections.js:189: the connections with their passwords"},
			{`%USERPROFILE%\.dbgate\settings.json`, "dbgate/dbgate packages/api/src/controllers/config.js: the options, and no source says that they never hold a login"},
			{`%USERPROFILE%\.dbgate\license.key`, "dbgate/dbgate packages/api/src/controllers/config.js: the licence"},
		},
	},
	{
		module: "deluge",
		credentialFiles: []credentialFile{
			{`%APPDATA%\deluge\core.conf`, "deluge-torrent/deluge deluge/core/preferencesmanager.py:121: the proxy with its password"},
			{`%APPDATA%\deluge\gtk3ui.conf`, "deluge-torrent/deluge deluge/ui/gtk3/gtkui.py:94: the options of the window, with the tray password"},
			{`%APPDATA%\deluge\label.conf`, "deluge-torrent/deluge deluge/plugins/Label/deluge_label/core.py:82: the options of a plug-in"},
			{`%APPDATA%\deluge\auth`, "deluge-torrent/deluge deluge/core/authmanager.py:81: user names and passwords"},
			{`%APPDATA%\deluge\hostlist.conf`, "deluge-torrent/deluge deluge/ui/hostlist.py:32: user name and password of each host"},
			{`%APPDATA%\deluge\web.conf`, "deluge-torrent/deluge deluge/ui/web/server.py:41: pwd_sha1 and pwd_salt"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\deluge\console.conf`, "Deluge deluge/ui/console/main.py lists every key of this file"},
			{`%APPDATA%\deluge\autoadd.conf`, "Deluge plugins/AutoAdd/deluge_autoadd/core.py: watched folders and transfer options"},
		},
		namedFolders: []string{
			`%APPDATA%\deluge`,
			`%APPDATA%\deluge\plugins`,
		},
	},
	{
		module: "digikam",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\digikamrc`, "KDE/digikam core/libs/database/engine/dbengineparameters.cpp:62: the password of the database"},
			{`%LOCALAPPDATA%\digikam_systemrc`, noSource},
		},
	},
	{
		module: "directory-opus",
		credentialFiles: []credentialFile{
			{`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\ftp.oxc`, noSource},
			{`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\ftpdef.oxc`, noSource},
			{`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\prefs.oxc`, noSource},
			{`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\networkfolders.oxc`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\hotkeys.oxc`, "Directory Opus manual, configuration files: hotkeys"},
			{`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\tabcolors.xml`, "Directory Opus manual, configuration files: tab colours"},
		},
		namedFolders: []string{
			`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles`,
		},
	},
	{
		module: "ditto",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Ditto\Ditto.settings`, "sabrogden/Ditto src/Options.cpp:277, :426: the network password"},
			{`%APPDATA%\Ditto\Ditto.db`, "sabrogden/Ditto: the database holds every copied text, also passwords"},
		},
	},
	{
		module: "docker-desktop",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Docker\settings.json`, noSource},
			{`%APPDATA%\Docker\settings-store.json`, noSource},
		},
	},
	{
		module: "dolphin-emulator",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Dolphin Emulator\Config\Dolphin.ini`, "dolphin-emu/dolphin Source/Core/Core/Config/NetplaySettings.cpp:26 (password), Common/CommonPaths.h:105 (file)"},
			{`%APPDATA%\Dolphin Emulator\Config\RetroAchievements.ini`, "dolphin-emu/dolphin Source/Core/Core/Config/AchievementSettings.cpp:15 (token), Common/CommonPaths.h:113 (file)"},
			{`%USERPROFILE%\Documents\Dolphin Emulator\Config\Dolphin.ini`, "dolphin-emu/dolphin Source/Core/Core/Config/NetplaySettings.cpp:26 (password), Common/CommonPaths.h:105 (file)"},
			{`%USERPROFILE%\Documents\Dolphin Emulator\Config\RetroAchievements.ini`, "dolphin-emu/dolphin Source/Core/Core/Config/AchievementSettings.cpp:15 (token), Common/CommonPaths.h:113 (file)"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Dolphin Emulator\Config\GFX.ini`, "Dolphin Source/Core/Core/Config/GraphicsSettings.cpp lists every key of this file"},
			{`%APPDATA%\Dolphin Emulator\Config\FreeLookController.ini`, "Dolphin Source/Core/Core/FreeLookManager.cpp writes key bindings"},
			{`%USERPROFILE%\Documents\Dolphin Emulator\Config\FreeLookController.ini`, "Dolphin Source/Core/Core/FreeLookManager.cpp writes key bindings"},
			{`%USERPROFILE%\Documents\Dolphin Emulator\Config\Hotkeys.ini`, "Dolphin Source/Core/Core/HotkeyManager.cpp writes key bindings"},
			{`%USERPROFILE%\Documents\Dolphin Emulator\Config\Profiles\GCPad\Example.ini`, "Dolphin InputCommon/ControllerEmu writes button bindings"},
		},
		namedFolders: []string{
			`%APPDATA%\Dolphin Emulator\Config`,
			`%USERPROFILE%\Documents\Dolphin Emulator\Config`,
		},
	},
	{
		module: "duckstation",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\DuckStation\settings.ini`, "stenzek/duckstation src/core/achievements.cpp:2204: the token of the account"},
			{`%USERPROFILE%\Documents\DuckStation\settings.ini`, "stenzek/duckstation src/core/achievements.cpp:2204: the token of the account"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\DuckStation\inputprofiles\Example.ini`, "DuckStation InputManager::CopyConfiguration copies controller bindings"},
			{`%USERPROFILE%\Documents\DuckStation\gamesettings\Example.ini`, "DuckStation achievements.cpp reads the login token from the base settings only"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\DuckStation`,
			`%USERPROFILE%\Documents\DuckStation`,
		},
	},
	{
		module: "em-client",
		credentialFiles: []credentialFile{
			{`%APPDATA%\eM Client\settings.dat`, "es.emclient.com/docs/eM%20Client%20Deployment%20automation%20guide.pdf: LastActivationKey"},
			{`%APPDATA%\eM Client\accounts.dat`, "es.emclient.com/docs/eM%20Client%20Deployment%20automation%20guide.pdf: the accounts"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\eM Client\rules.dat`, "eM Client documentation, rules: the mail rules; the format of the file is not documented"},
		},
		namedKeys: []string{`HKCU\Software\eM Client`},
	},
	{
		module: "emacs",
		credentialFiles: []credentialFile{
			{`%APPDATA%\.emacs.d\server\server`, "emacs-mirror/emacs lisp/server.el:92, :798: the generated key of the server"},
			{`%APPDATA%\.emacs.d\url\cookies`, "emacs-mirror/emacs lisp/url/url.el:69: session cookies"},
			{`%APPDATA%\.emacs.d\.authinfo`, "emacs-mirror/emacs lisp/auth-source.el:226: auth-sources, the logins of servers"},
			{`%APPDATA%\.emacs.d\custom.el`, "emacs-mirror/emacs lisp/cus-edit.el:5043: custom-file takes each option that a person saves, also the key of a package"},
			{`%APPDATA%\.emacs.d\init.el`, "emacs-mirror/emacs lisp/cus-edit.el:5093: without custom-file, each saved option goes to the init file, also rcirc-authinfo and erc-nickserv-passwords"},
			{`%APPDATA%\.emacs`, "emacs-mirror/emacs lisp/cus-edit.el:5093: without custom-file, each saved option goes to the init file, also rcirc-authinfo and erc-nickserv-passwords"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\.emacs.d\early-init.el`, "GNU Emacs manual, early init file: options that Emacs reads before it draws a window; Customize does not write there"},
			{`%APPDATA%\.emacs.d\abbrev_defs`, "GNU Emacs manual, saving abbrevs: the abbreviations"},
			{`%APPDATA%\.emacs.d\lisp\example.el`, "GNU Emacs manual, init examples: code of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\.emacs.d`,
		},
	},
	{
		module: "equalizer-apo",
		portableFiles: []portableFile{
			{`%ProgramFiles%\EqualizerAPO\config\config.txt`, "Equalizer APO Editor/MainWindow.cpp: the filters"},
			{`%ProgramFiles%\EqualizerAPO\config\example.wav`, "Equalizer APO Editor: an impulse response for the filter Convolution"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\EqualizerAPO\Configuration Editor`, "language"}, "Equalizer APO Editor/MainWindow.cpp:805: the language"},
			{registryValue{`HKCU\Software\EqualizerAPO\Configuration Editor`, "instantMode"}, "Equalizer APO Editor/MainWindow.cpp:1061: save each change at once"},
		},
		namedFolders: []string{
			`%ProgramFiles%\EqualizerAPO`,
			`%ProgramFiles%\EqualizerAPO\config`,
		},
		namedKeys: []string{`HKCU\Software\EqualizerAPO\Configuration Editor`},
	},
	{
		module: "espanso",
		portableFiles: []portableFile{
			{`%APPDATA%\espanso\config\default.yml`, "espanso/website docs/configuration/basics.md: the options"},
			{`%APPDATA%\espanso\match\base.yml`, "espanso/website docs/configuration/basics.md: the texts of the person"},
		},
	},
	{
		module: "everything",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Everything\Everything.ini`, "voidtools/etp_server src/etp_server.c: the password of the ETP server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Everything\Filters.csv`, "Everything documentation, filters: name, search, macro and key columns"},
			{`%APPDATA%\Everything\Bookmarks.csv`, "Everything documentation, bookmarks: name, search, sort and folder columns"},
		},
		namedFolders: []string{
			`%APPDATA%\Everything`,
		},
	},
	{
		module: "fastrawviewer",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\LibRaw LLC\FastRawViewer\Prefs`, "Example"}, noSource},
		},
		namedKeys: []string{
			`HKCU\Software\LibRaw LLC\FastRawViewer`,
		},
	},
	{
		module: "faststone-image-viewer",
		credentialFiles: []credentialFile{
			{`%APPDATA%\FastStone\FSIV\FSSettings.db`, noSource},
			{`%APPDATA%\FastStone\FSIV\HisFolderList.db`, "ScoopInstaller/Extras bucket/fsviewer.json names the file: the folders that a person opened"},
		},
		namedFolders: []string{
			`%APPDATA%\FastStone\FSIV`,
		},
	},
	{
		module: "fences",
		portableFiles: []portableFile{
			{`%APPDATA%\Stardock\Fences\example.xml`, "medovanx/shelves crates/shelves-core fences_import.rs: a snapshot of the fences"},
			{`%APPDATA%\Stardock\Fences\example.png`, "Stardock help, snapshots: the picture of a snapshot"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Stardock\Fences\Groups`, "example"}, "medovanx/shelves crates/shelves/src/desktop/fences_reader.rs:33: the fences"},
			{registryValue{`HKCU\Software\Stardock\Fences\Icons`, "example"}, "medovanx/shelves crates/shelves/src/desktop/fences_reader.rs:34: the icons in the fences"},
		},
		namedFolders: []string{
			`%APPDATA%\Stardock\Fences`,
		},
		namedKeys: []string{`HKCU\Software\Stardock\Fences`},
	},
	{
		module: "ferdium",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Ferdium\config\settings.json`, "ferdium/ferdium-app src/config.ts:612: the lock password"},
			{`%APPDATA%\Ferdium\config\server.sqlite`, "ferdium/ferdium-app src/config.ts:691: the accounts of the local server"},
			{`%APPDATA%\Ferdium\recipes\dev\example\index.json`, "ferdium/ferdium-app src/helpers/recipe-helpers.ts:11: the code of own services, which can hold what a person typed"},
		},
	},
	{
		module: "filebot",
		credentialFiles: []credentialFile{
			{`%APPDATA%\FileBot\preferences.backup.xml`, "barry-allen07/FB-Mod source/net/filebot/Main.java: a copy of the preferences with osdb.user"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot`, "osdb.user"}, "Chronial/filebot source/net/filebot/WebServices.java:248: user name and password"},
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui\rename`, "format.sample.file"}, "FileBot net/filebot/ui/rename/FormatDialog.java:108: the path of the last file"},
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui\rename`, "format.sample.episode"}, "FileBot net/filebot/ui/rename/FormatDialog.java:137: the last title"},
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui\rename`, "format.sample.movie"}, "FileBot net/filebot/ui/rename/FormatDialog.java:137: the last title"},
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui\rename`, "format.sample.music"}, "FileBot net/filebot/ui/rename/FormatDialog.java:137: the last title"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui`, "panel.selected"}, "FileBot net/filebot/ui/MainFrame.java stores the number of the open panel"},
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui\rename`, "rename.format"}, "FileBot net/filebot/ui/rename/RenamePanel.java stores the name format"},
		},
	},
	{
		module: "files",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Packages\Files_1y0xx7n9077q4\LocalState\settings\user_settings.json`, "files-community/Files src/Files.App/Services/Settings/GeneralSettingsService.cs: PathHistoryList and PreviousSearchQueriesList"},
		},
	},
	{
		module: "filezilla",
		credentialFiles: []credentialFile{
			{`%APPDATA%\FileZilla\sitemanager.xml`, "AlessandroZ/LaZagne Windows/lazagne/softwares/sysadmin/filezilla.py:20, :34: Pass"},
			{`%APPDATA%\FileZilla\filezilla.xml`, "AlessandroZ/LaZagne Windows/lazagne/softwares/sysadmin/filezilla.py:20, :34: Pass"},
			{`%APPDATA%\FileZilla\recentservers.xml`, "AlessandroZ/LaZagne Windows/lazagne/softwares/sysadmin/filezilla.py:20, :34: Pass"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\FileZilla\layout.xml`, "FileZilla src/interface/wrapengine.cpp caches dialogue widths in this file"},
		},
		namedFolders: []string{
			`%APPDATA%\FileZilla`,
		},
	},
	{
		module: "flameshot",
		portableFiles: []portableFile{
			{`%APPDATA%\flameshot\flameshot.ini`, "flameshot-org/flameshot src/utils/confighandler.cpp: the list of the options, with the public client ID of an upload service"},
		},
	},
	{
		module: "flow-launcher",
		credentialFiles: []credentialFile{
			{`%APPDATA%\FlowLauncher\Settings\Settings.json`, "Flow-Launcher/Flow.Launcher Flow.Launcher.Infrastructure/UserSettings/HttpProxy.cs:8: the proxy password"},
			{`%APPDATA%\FlowLauncher\Settings\Plugins\Example\Settings.json`, "Flow-Launcher/Flow.Launcher Flow.Launcher.Infrastructure/Storage/PluginJsonStorage.cs:23: a plug-in writes what it likes there"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\FlowLauncher\Themes\Example.xaml`, "Flow Launcher documentation, themes: a theme is one XAML style file"},
		},
		namedFolders: []string{
			`%APPDATA%\FlowLauncher`,
			`%APPDATA%\FlowLauncher\Settings`,
		},
	},
	{
		module: "flux",
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Michael Herf\flux\Preferences`, "waketime"}, "YousifElia/Dusk src/SystemInfo.cs:121: the time at which the person wakes up"},
			{registryValue{`HKCU\Software\Michael Herf\flux\Preferences`, "Latitude"}, "YousifElia/Dusk src/SystemInfo.cs:189: the place for the sunset"},
			{registryValue{`HKCU\Software\Michael Herf\flux\Preferences`, "Longitude"}, "YousifElia/Dusk src/SystemInfo.cs:189: the place for the sunset"},
		},
		namedKeys: []string{`HKCU\Software\Michael Herf\flux`, `HKCU\Software\Michael Herf\flux\Preferences`},
	},
	{
		module: "foobar2000",
		credentialFiles: []credentialFile{
			{`%APPDATA%\foobar2000\configuration\foo_example.dll.cfg`, "gix/foo_scrobble src/foo_scrobble/ScrobbleConfig.cpp:41: SessionKey, a component option"},
			{`%APPDATA%\foobar2000-v2\configuration\foo_example.dll.cfg`, "gix/foo_scrobble src/foo_scrobble/ScrobbleConfig.cpp:41: SessionKey, a component option"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\foobar2000\playlists-v1.4\example.fpl`, "foobar2000 documentation, playlists: the tracks of a playlist"},
			{`%APPDATA%\foobar2000-v2\playlists-v2.0\example.fplite`, "foobar2000 documentation, playlists: the tracks of a playlist"},
		},
	},
	{
		module: "freecad",
		credentialFiles: []credentialFile{
			{`%APPDATA%\FreeCAD\user.cfg`, "Ondsel-Development/Ondsel-Lens-Addon WorkspaceView.py:722: loginData with accessToken"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\FreeCAD\Macro\example.FCMacro`, "FreeCAD documentation, macros: a Python script of the person"},
		},
	},
	{
		module: "freecommander",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\FreeCommanderXE\Settings\FreeCommander.ftp`, "FreeCommander documentation, configuration folder: the FTP connections"},
			{`%LOCALAPPDATA%\FreeCommanderXE\Settings\FreeCommander.ftp.ini`, "FreeCommander documentation, configuration folder: the FTP options"},
			{`%LOCALAPPDATA%\FreeCommanderXE\Settings\FreeCommander.ini`, noSource},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\FreeCommanderXE\Settings`,
		},
	},
	{
		module: "freeplane",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Freeplane\1.13.x\secrets.properties`, "freeplane/freeplane@1.13.2 freeplane/src/main/java/org/freeplane/main/application/ApplicationResourceController.java:61: the keys of AI services"},
			{`%APPDATA%\Freeplane\1.13.x\auto.properties`, "freeplane/freeplane@1.13.1 freeplane/src/main/java/org/freeplane/main/application/ApplicationResourceController.java:61: the keys of AI services before the file of their own"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Freeplane\1.13.x\templates\example.mm`, "Freeplane documentation, templates: a mind map"},
		},
		namedFolders: []string{
			`%APPDATA%\Freeplane\1.13.x`,
		},
	},
	{
		module: "freefilesync",
		credentialFiles: []credentialFile{
			{`%APPDATA%\FreeFileSync\GlobalSettings.xml`, "FreeFileSync manual, FTP setup: a login that the person saved, encoded and not encrypted"},
			{`%APPDATA%\FreeFileSync\LastRun.ffs_gui`, "FreeFileSync manual, FTP setup: a login that the person saved, encoded and not encrypted"},
		},
	},
	{
		module: "frostwire",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.frostwire5\frostwire.props`, "frostwire/frostwire desktop/src/main/java/com/limegroup/gnutella/settings/ConnectionSettings.java:85 (proxy password), LimeProps.java:42 (file)"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.frostwire5\intent.props`, "FrostWire IntentWindow.java stores the answer to one question"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.frostwire5`,
		},
	},
	{
		module: "gajim",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Gajim\settings.sqlite`, "gajim/gajim src/gajim/plugins/gajimplugin.py:115: a plug-in writes what it likes there"},
			{`%APPDATA%\Gajim\logs.db`, "gajim/gajim src/gajim/plugins/gajimplugin.py:115: a plug-in writes what it likes there"},
			{`%APPDATA%\Gajim\pluginsconfig\example`, "gajim/gajim src/gajim/plugins/gajimplugin.py:115: a plug-in writes what it likes there"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Gajim\shortcuts.json`, "gajim/gajim src/gajim/gtk/shortcuts: the shortcuts"},
			{`%APPDATA%\Gajim\theme\example.css`, "gajim/gajim src/gajim/common/configpaths.py, MY_THEME: a style sheet"},
		},
		namedFolders: []string{
			`%APPDATA%\Gajim`,
		},
	},
	{
		module: "ghidra",
		credentialFiles: []credentialFile{
			{`%APPDATA%\ghidra\ghidra_12.2_PUBLIC\preferences`, "NationalSecurityAgency/ghidra DefaultProjectManager.java: ServerInfo, and the path of the keystore"},
			{`%APPDATA%\ghidra\ghidra_12.2_PUBLIC\tools\_code_browser.tool`, "NationalSecurityAgency/ghidra TraceRmiLauncherServicePlugin.java:438 and kernel-dbgeng.bat: the last arguments of the debugger, with the string of a kernel connection"},
			{`%APPDATA%\ghidra\ghidra_12.2_PUBLIC\bsim\example.server.properties`, "NationalSecurityAgency/ghidra BSimServerManager.java: a server and its account"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\ghidra_scripts\Example.java`, "NationalSecurityAgency/ghidra GhidraScriptUtil.java:50: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\ghidra\ghidra_12.2_PUBLIC`,
			`%USERPROFILE%\ghidra_scripts`,
		},
	},
	{
		module: "gimp",
		portableFiles: []portableFile{
			{`%APPDATA%\GIMP\2.10\toolrc`, "GIMP manual, configuration files: the order of the tools"},
			{`%APPDATA%\GIMP\2.10\scripts\example.scm`, "GIMP manual, installing scripts: a script of the person"},
		},
	},
	{
		module: "glasswire",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\GlassWire\glasswire.conf`, "GlassWire user guide, remote access and VirusTotal: a password and an API key; no source says which file holds them"},
			{`%LOCALAPPDATA%\GlassWire\glasswire_rules.conf`, noSource},
			{`%PROGRAMDATA%\GlassWire\glasswire.conf`, "GlassWire user guide, remote access and VirusTotal: a password and an API key; no source says which file holds them"},
		},
	},
	{
		module: "godot",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Godot\editor_settings-4.tres`, "godotengine/godot editor/settings/editor_settings.cpp:1417, platform/android/export/export.cpp:48: the password of the debug key store"},
			{`%APPDATA%\Godot\editor_settings-4.3.tres`, "godotengine/godot editor/settings/editor_settings.cpp:1417, platform/android/export/export.cpp:48: the password of the debug key store"},
			{`%APPDATA%\Godot\keystores\debug.keystore`, "godotengine/godot platform/android/export/export.cpp:48: the key store itself"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Godot\editor_layouts.cfg`, "Godot editor/docks/editor_dock_manager.cpp writes the names and sizes of the docks"},
			{`%APPDATA%\Godot\text_editor_themes\Example.tet`, "Godot editor/settings/editor_settings.cpp saves a theme as a list of colours"},
			{`%APPDATA%\Godot\feature_profiles\Example.profile`, "Godot editor/settings/editor_feature_profile.cpp writes the names of disabled classes and features"},
			{`%APPDATA%\Godot\script_templates\Node\example.gd`, "Godot documentation, script templates: code that a person writes"},
		},
		namedFolders: []string{
			`%APPDATA%\Godot`,
		},
	},
	{
		module: "goland",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\GoLand2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\GoLand2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\GoLand2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\GoLand2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\GoLand2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\GoLand2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\GoLand2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\GoLand2026.1\options`,
		},
	},
	{
		module: "goodsync",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\GoodSync\jobs.tic`, "goodsync.com/manual, chapter TIX: UserID and PasswordEncrypted"},
			{`%LOCALAPPDATA%\GoodSync\prog-options-local.tix`, "goodsync.com/manual, chapter TIX: PasswordEncrd of the mail server"},
			{`%LOCALAPPDATA%\GoodSync\accounts.tgs`, "goodsync.com/manual: the server accounts"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\GoodSync\groups.tic`, "GoodSync manual, chapter TIX: the groups of the jobs"},
		},
	},
	{
		module: "gpg4win",
		credentialFiles: []credentialFile{
			{`%APPDATA%\gnupg\dirmngr.conf`, "gnupg.org/documentation/manuals/gnupg/Dirmngr-Options.html: ldapserver with user name and password"},
			{`%APPDATA%\gnupg\private-keys-v1.d\EXAMPLE.key`, "KDE/libkleo src/utils/gnupg.cpp: the secret keys are in private-keys-v1.d"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\gnupg\gpg-agent.conf`, "GnuPG manual, agent options: how long a passphrase stays in memory"},
		},
	},
	{
		module: "gpu-tweak-iii",
		namedFolders: []string{
			`%PROGRAMDATA%\ASUS\GPUTweakIII`,
		},
	},
	{
		module: "gpu-z",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\techPowerUp\GPU-Z`, "Example"}, noSource},
		},
		namedKeys: []string{
			`HKCU\Software\techPowerUp\GPU-Z`,
		},
	},
	{
		module: "gradle",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.gradle\gradle.properties`, "Gradle user manual, declaring repositories: the user name and the password of a repository"},
			{`%USERPROFILE%\.gradle\init.gradle`, "Gradle user manual, initialization scripts: a script can hold the login of a repository"},
			{`%USERPROFILE%\.gradle\init.gradle.kts`, "Gradle user manual, initialization scripts: a script can hold the login of a repository"},
			{`%USERPROFILE%\.gradle\init.d\example.gradle`, "Gradle user manual, initialization scripts: a script can hold the login of a repository"},
		},
	},
	{
		module: "greenshot",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Greenshot\Greenshot.ini`, "greenshot/greenshot src/Greenshot.Plugin.Box/Api/BoxUtils.cs: the refresh token of a service in the options"},
		},
	},
	{
		module: "heidisql",
		credentialFiles: []credentialFile{
			{`%APPDATA%\HeidiSQL\tabs.ini`, "HeidiSQL/HeidiSQL source/main.pas: BindParams, the values that a person typed for the parameters of a query"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\HeidiSQL\Snippets\example.sql`, "HeidiSQL help, snippets: a query that the person saved"},
		},
	},
	{
		module: "helix",
		portableFiles: []portableFile{
			{`%APPDATA%\helix\config.toml`, "helix-editor/helix book/src/configuration.md: the options that a person writes"},
			{`%APPDATA%\helix\languages.toml`, "helix-editor/helix book/src/languages.md: the languages and their servers"},
			{`%APPDATA%\helix\themes\example.toml`, "helix-editor/helix book/src/themes.md: a theme"},
		},
	},
	{
		module: "helm",
		credentialFiles: []credentialFile{
			{`%APPDATA%\helm\repositories.yaml`, "helm/helm pkg/repo/v1/chartrepo.go:42 (password), pkg/cli/environment.go:112 (file)"},
		},
	},
	{
		module: "hexchat",
		credentialFiles: []credentialFile{
			{`%APPDATA%\HexChat\hexchat.conf`, "hexchat/hexchat src/common/cfgfiles.c:348, :539: net_proxy_pass"},
			{`%APPDATA%\HexChat\servlist.conf`, "hexchat/hexchat src/common/servlist.c:967, :1152: the password of a network"},
			{`%APPDATA%\HexChat\addons\example.py`, "hexchat/hexchat src/common/cfgfiles.c: the folder of the scripts that people install"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\HexChat\colors.conf`, "HexChat src/fe-gtk/palette.c writes colour numbers"},
			{`%APPDATA%\HexChat\pevents.conf`, "HexChat src/common/text.c writes the text of each event"},
			{`%APPDATA%\HexChat\ignore.conf`, "HexChat src/common/ignore.c writes masks and types"},
		},
		namedFolders: []string{
			`%APPDATA%\HexChat`,
			`%APPDATA%\HexChat\addons`,
		},
	},
	{
		module: "houdini",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\houdini21.0\hcommon.pref`, "sideeffects/SideFXLabs scripts/python/labutils.py:27: tools keep their options there"},
			{`%USERPROFILE%\Documents\houdini21.0\packages\example.json`, "lex-ikoon/qq README.md: a package file takes the variables of a tool, also a key"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\houdini21.0\desktop\example.desk`, "Houdini documentation, desktops: the places of the panes"},
			{`%USERPROFILE%\Documents\houdini21.0\toolbar\example.shelf`, "Houdini documentation, shelves: the tools of one shelf"},
			{`%USERPROFILE%\Documents\houdini21.0\scripts\example.py`, "Houdini documentation, script locations: a script of the person"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\houdini21.0`,
		},
	},
	{
		module: "hyper",
		portableFiles: []portableFile{
			{`%APPDATA%\Hyper\.hyper.js`, "Hyper documentation, configuration: the options and the names of the plug-ins"},
			{`%APPDATA%\Hyper\.hyper_plugins\local\example\index.js`, "Hyper documentation, extensions API: a plug-in of the person"},
		},
	},
	{
		module: "inkscape",
		credentialFiles: []credentialFile{
			{`%APPDATA%\inkscape\preferences.xml`, "inkscape/inkscape@0.92 src/ui/dialog/inkscape-preferences.cpp:1187: /options/ocalpassword/str"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\inkscape\keys\default.xml`, "Inkscape manual, customizing: the shortcuts"},
			{`%APPDATA%\inkscape\templates\default.svg`, "Inkscape manual, templates: a drawing"},
		},
		namedFolders: []string{
			`%APPDATA%\inkscape`,
		},
	},
	{
		module: "insomnia",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Insomnia\insomnia.Request.db`, "Kong/insomnia packages/insomnia-data/src/models/request.ts:4: authentication"},
			{`%APPDATA%\Insomnia\insomnia.GrpcRequest.db`, "Kong/insomnia packages/insomnia-data/src/models/request.ts:4: authentication"},
			{`%APPDATA%\Insomnia\insomnia.WebSocketRequest.db`, "Kong/insomnia packages/insomnia-data/src/models/request.ts:4: authentication"},
			{`%APPDATA%\Insomnia\insomnia.RequestGroup.db`, "Kong/insomnia packages/insomnia-data/src/models/request.ts:4: authentication"},
			{`%APPDATA%\Insomnia\insomnia.CookieJar.db`, "Kong/insomnia packages/insomnia-inso/src/db/adapters/ne-db-adapter.ts: one file for each kind of record"},
			{`%APPDATA%\Insomnia\insomnia.Settings.db`, "Kong/insomnia packages/insomnia-data/src/models/settings.ts:59: the proxy"},
			{`%APPDATA%\Insomnia\insomnia.Environment.db`, "Kong/insomnia packages/insomnia-data/src/models/environment.ts:10: the variables, with keys"},
		},
	},
	{
		module: "intellij-idea",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\IdeaIC2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\IdeaIC2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\IdeaIC2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\IdeaIC2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\IdeaIC2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\IdeaIC2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\IdeaIC2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\IdeaIC2026.1\options`,
		},
	},
	{
		module: "intellij-idea",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\IntelliJIdea2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\IntelliJIdea2026.1\options`,
		},
	},
	{
		module: "irfanview",
		credentialFiles: []credentialFile{
			{`%APPDATA%\IrfanView\i_view64.ini`, "irfanview.com/faq.htm: [Registration] with Name and Code"},
			{`%APPDATA%\IrfanView\i_view32.ini`, "irfanview.com/faq.htm: [Registration] with Name and Code"},
		},
	},
	{
		module: "jdownloader",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.extensions.extraction.ExtractionExtension.json`, "mirror/jdownloader src/org/jdownloader/extensions/extraction/ExtractionConfig.java:44: the passwords of archives"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.extensions.extraction.ExtractionExtension.passwordlist.json`, "mirror/jdownloader src/org/jdownloader/extensions/extraction/ExtractionConfig.java:44: the passwords of archives"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.settings.InternetConnectionSettings.customproxylist.json`, "mirror/jdownloader src/jd/controlling/proxy/ProxyController.java:133: proxies with logins"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.captcha.v2.solver.twocaptcha.TwoCaptchaConfigInterface.json`, "mirror/jdownloader src/org/jdownloader/captcha/v2/solver/twocaptcha/TwoCaptchaConfigInterface.java:13: the API key"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\jd.controlling.reconnect.pluginsinc.liveheader.LiveHeaderReconnectSettings.json`, "mirror/jdownloader src/jd/controlling/reconnect/pluginsinc/liveheader/LiveHeaderReconnectSettings.java:22: the router password"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.settings.GraphicalUserInterfaceSettings.json`, "mirror/jdownloader src/org/jdownloader/settings/GraphicalUserInterfaceSettings.java:122: the window password"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\archives\v2_example.json`, "mirror/jdownloader src/org/jdownloader/extensions/extraction/ArchiveSettings.java:25: the passwords of an archive"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\plugins\org.jdownloader.plugins.components.config.ExampleConfig.json`, "mirror/jdownloader src/org/jdownloader/plugins/components/config/XFSConfig.java:37: the API key of a service"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.settings.GeneralSettings.json`, "JDownloader GeneralSettings.java lists every key of this file"},
			{`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.gui.shortcuts.ShortcutSettings.json`, "JDownloader ShortcutSettings.java lists every key of this file"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\JDownloader 2.0\cfg`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\plugins`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\archives`,
		},
	},
	{
		module: "jellyfin-server",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\jellyfin\config\system.xml`, "jellyfin/jellyfin@10.6.4 MediaBrowser.Model/Configuration/ServerConfiguration.cs:73: CertificatePassword"},
			{`%PROGRAMDATA%\Jellyfin\Server\config\system.xml`, "jellyfin/jellyfin@10.6.4 MediaBrowser.Model/Configuration/ServerConfiguration.cs:73: CertificatePassword"},
			{`%LOCALAPPDATA%\jellyfin\config\network.xml`, "jellyfin/jellyfin@10.7.7 Jellyfin.Networking/Configuration/NetworkConfiguration.cs:38: CertificatePassword"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\jellyfin\config\encoding.xml`, "jellyfin/jellyfin EncodingOptions.cs: the options of the video encoder"},
			{`%PROGRAMDATA%\Jellyfin\Server\config\encoding.xml`, "jellyfin/jellyfin EncodingOptions.cs: the options of the video encoder"},
		},
	},
	{
		module: "joplin",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.config\joplin-desktop\settings.json`, "laurent22/joplin packages/lib/models/settings/builtInMetadata.ts:2221: api.token"},
			{`%USERPROFILE%\.config\joplin-desktop\database.sqlite`, "laurent22/joplin packages/lib/models/settings/builtInMetadata.ts:285, :393: a sync password and the settings with SettingStorage.Database"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.config\joplin-desktop\keymap-desktop.json`, "laurent22/joplin KeymapService.ts: the shortcuts"},
			{`%USERPROFILE%\.config\joplin-desktop\userchrome.css`, "Joplin help, custom CSS: a style sheet"},
		},
	},
	{
		module: "kdenlive",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\kdenliverc`, "KDE/kdenlive src/onlineresources/providermodel.cpp:110: refresh_token"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\kdenlive-layoutsrc`, "KDE/kdenlive layoutmanagement.cpp: the places of the windows"},
			{`%LOCALAPPDATA%\kxmlgui5\kdenlive\kdenliveui.rc`, "KDE XMLGUI documentation: the toolbars and shortcuts"},
		},
	},
	{
		module: "keepass",
		credentialFiles: []credentialFile{
			{`%APPDATA%\KeePass\KeePass.config.xml`, "dlech/KeePass2.x KeePass/App/Configuration/AceIntegration.cs:270: the proxy password"},
		},
	},
	{
		module: "keepassxc",
		credentialFiles: []credentialFile{
			{`%APPDATA%\KeePassXC\keepassxc.ini`, "keepassxreboot/keepassxc src/keeshare/KeeShareSettings.cpp:66, KeeShare.cpp:77: the private key for sharing"},
		},
	},
	{
		module: "keypirinha",
		portableFiles: []portableFile{
			{`%APPDATA%\Keypirinha\User\Keypirinha.ini`, "Keypirinha documentation, configuration: the options of the program"},
			{`%APPDATA%\Keypirinha\Packages\example\example.py`, "Keypirinha documentation, packages: a package of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\Keypirinha\User`,
		},
	},
	{
		module: "kicad",
		credentialFiles: []credentialFile{
			{`%APPDATA%\kicad\9.0\template\example.kicad_httplib`, "KiCad/kicad-source-mirror common/http_lib/http_lib_settings.cpp:40: token"},
			{`%APPDATA%\kicad\9.0\template\example.kicad_dbl`, "KiCad/kicad-source-mirror common/database/database_lib_settings.cpp:433: password"},
			{`%APPDATA%\kicad\9.0\eeschema.json`, "KiCad/kicad-source-mirror common/settings/app_settings.cpp:102: find_replace.find_history"},
			{`%APPDATA%\kicad\8.0\symbol_editor.json`, "KiCad/kicad-source-mirror common/settings/app_settings.cpp:102: find_replace.find_history"},
			{`%APPDATA%\kicad\9.0\pcbnew.json`, "KiCad/kicad-source-mirror common/settings/app_settings.cpp:102: find_replace.find_history"},
			{`%APPDATA%\kicad\7.0\fpedit.json`, "KiCad/kicad-source-mirror common/settings/app_settings.cpp:102: find_replace.find_history"},
			{`%APPDATA%\kicad\9.0\pl_editor.json`, "KiCad/kicad-source-mirror common/settings/app_settings.cpp:102: find_replace.find_history"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\kicad\9.0\user.hotkeys`, "KiCad documentation, hotkeys: the shortcuts"},
			{`%APPDATA%\kicad\9.0\colors\example.json`, "KiCad documentation, colour themes: one theme"},
			{`%APPDATA%\kicad\9.0\kicad_common.json`, "KiCad/kicad-source-mirror common/settings/common_settings.cpp: the options that all programs share"},
		},
		namedFolders: []string{
			`%APPDATA%\kicad\9.0`,
		},
	},
	{
		module: "kodi",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Kodi\userdata\guisettings.xml`, "xbmc/xbmc system/settings/settings.xml:2442: services.webserverpassword"},
			{`%APPDATA%\Kodi\userdata\sources.xml`, "xbmc/xbmc xbmc/settings/MediaSourceSettings.cpp:33, xbmc/URL.cpp:238: addresses with logins"},
			{`%APPDATA%\Kodi\userdata\advancedsettings.xml`, "xbmc/xbmc xbmc/settings/AdvancedSettings.cpp:713: the password of the database"},
			{`%APPDATA%\Kodi\userdata\passwords.xml`, "xbmc/xbmc xbmc/PasswordManager.cpp:147"},
			{`%APPDATA%\Kodi\userdata\addon_data\plugin.example\settings.xml`, "xbmc/xbmc xbmc/profiles/ProfileManager.cpp:725: an add-on writes what it likes there"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Kodi\userdata\keymaps\example.xml`, "Kodi system/keymaps/keyboard.xml: a key map binds a key to an action"},
		},
		namedFolders: []string{
			`%APPDATA%\Kodi\userdata`,
		},
	},
	{
		module: "kopia",
		credentialFiles: []credentialFile{
			{`%APPDATA%\kopia\repository.config`, "kopia/kopia repo/blob/s3/s3_options.go:24 (secret access key), cli/app.go:281 (file)"},
		},
	},
	{
		module: "krita",
		credentialFiles: []credentialFile{
			{`%APPDATA%\krita\ai_diffusion\settings.json`, "Acly/krita-ai-diffusion ai_diffusion/settings.py:187: access_token"},
			{`%LOCALAPPDATA%\kritarc`, "KDE/krita libs/libkis/Krita.cpp:374, blueturtleai/krita-stable-diffusion krita_stablehorde/krita_stablehorde.py: a plug-in keeps its API key there"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\krita\paintoppresets\example.kpp`, "Krita manual, resource management: a brush preset"},
			{`%APPDATA%\krita\input\example.profile`, "Krita manual, canvas input settings: the shortcuts of the canvas"},
			{`%LOCALAPPDATA%\kritashortcutsrc`, "Krita manual, shortcut settings: the shortcuts"},
		},
		namedFolders: []string{
			`%APPDATA%\krita`,
		},
	},
	{
		module: "kvirc",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\KVIrc\config\serverdb.kvc`, "kvirc/KVIrc src/kvirc/kernel/KviIrcServerDataBase.cpp: the servers with their passwords"},
			{`%USERPROFILE%\KVIrc\config\proxydb.kvc`, "kvirc/KVIrc src/kvilib/irc/KviProxyDataBase.cpp: the proxies with their passwords"},
			{`%USERPROFILE%\KVIrc\config\main.kvc`, "kvirc/KVIrc src/kvirc/kernel/KviOptions.cpp: the options of the program"},
		},
	},
	{
		module: "libre-hardware-monitor",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Microsoft\WinGet\Packages\LibreHardwareMonitor.LibreHardwareMonitor_Microsoft.WinGet.Source_8wekyb3d8bbwe\LibreHardwareMonitor.config`, "LibreHardwareMonitor/LibreHardwareMonitor LibreHardwareMonitor.Windows.Forms/UI/MainForm.cs:89 (file), :306 (password of the web server)"},
		},
	},
	{
		module: "libreoffice",
		credentialFiles: []credentialFile{
			{`%APPDATA%\LibreOffice\4\user\config\localwriter.json`, "balisujohn/localwriter main.py:80, :333: api_key"},
			{`%APPDATA%\LibreOffice\4\user\config\writeragent.json`, "balisujohn/localwriter main.py:80: the successor keeps api_key in the same way"},
			{`%APPDATA%\LibreOffice\4\user\registrymodifications.xcu`, "LibreOffice/core officecfg/registry/schema/org/openoffice/Office/Common.xcs:332, :361: Passwords, UseStorage and Store"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\LibreOffice\4\user\config\soffice.cfg\modules\swriter\toolbar\example.xml`, "LibreOffice wiki, UserProfile: a toolbar"},
			{`%APPDATA%\LibreOffice\4\user\wordbook\standard.dic`, "LibreOffice wiki, UserProfile: the words that the person added"},
			{`%APPDATA%\LibreOffice\4\user\Scripts\python\example.py`, "LibreOffice help, Python scripts: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\LibreOffice\4\user\config`,
		},
	},
	{
		module: "lightroom-classic",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Adobe\Lightroom\FTP Presets\Example.lrtemplate`, noSource},
			{`%APPDATA%\Adobe\Lightroom\Preferences\Lightroom Classic CC 7 Preferences.agprefs`, noSource},
			{`%APPDATA%\Adobe\Lightroom\Export Presets\Example.lrtemplate`, noSource},
			{`%APPDATA%\Adobe\Lightroom\Web Templates\Example.lrtemplate`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Adobe\Lightroom\Develop Presets\Example.xmp`, "Adobe Lightroom Classic help, preset locations: a develop preset holds image adjustments"},
		},
		namedFolders: []string{
			`%APPDATA%\Adobe\Lightroom`,
			`%APPDATA%\Adobe\Lightroom\Preferences`,
			`%APPDATA%\Adobe\Lightroom\Export Presets`,
			`%APPDATA%\Adobe\Lightroom\Export Actions`,
			`%APPDATA%\Adobe\Lightroom\Web Templates`,
		},
	},
	{
		module: "listary",
		portableFiles: []portableFile{
			{`%APPDATA%\Listary\UserProfile\Settings\Preferences.json`, "pengmoubuaixuexi/ListaryBrowserPlugin: the options and the keywords of version 6"},
			{`%APPDATA%\Listary\UserData\Preferences.json`, "jcrutchvt10/ALLQCOMTOOLS: the options of version 5"},
		},
		namedFolders: []string{
			`%APPDATA%\Listary\UserProfile\Settings`,
			`%APPDATA%\Listary\UserData`,
		},
	},
	{
		module: "macrium-reflect",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\Reflect\Weekly image.xml`, "evac-platform/evac docs/macrium-reflect-image.md: the password of an image in its definition file"},
			{`%USERPROFILE%\Documents\Reflect\Archive\Old image.XML`, "evac-platform/evac docs/macrium-reflect-image.md: the password of an image in its definition file"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Macrium\Reflect`, "EmailPassword"}, noSource},
		},
	},
	{
		module: "marmoset-toolbag",
		namedFolders: []string{
			`%LOCALAPPDATA%\Marmoset\Toolbag`,
		},
	},
	{
		module: "marktext",
		credentialFiles: []credentialFile{
			{`%APPDATA%\marktext\dataCenter.json`, "marktext/marktext src/main/dataCenter: the options of the picture upload; the token is in the store of the system"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\marktext\preferences.json`, "marktext/marktext src/main/preferences/schema.json: the options, with no field for a login"},
			{`%APPDATA%\marktext\keybindings.json`, "marktext/marktext docs/KEYBINDINGS.md: the shortcuts"},
			{`%APPDATA%\marktext\themes\export\example.css`, "marktext/marktext docs/EXPORT_THEMES.md: a theme for the export"},
		},
		namedFolders: []string{
			`%APPDATA%\marktext`,
		},
	},
	{
		module: "maven",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.m2\settings.xml`, "apache/maven-site guide-deployment-security-settings.md:37"},
			{`%USERPROFILE%\.m2\settings-security.xml`, "apache/maven-site guide-encryption.md:37: the master password"},
		},
	},
	{
		module: "maya",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\maya\2026\prefs\userPrefs.mel`, "byu-animation/byu-pipeline-tools maya-tools/shelf/scripts/sketchFab/Sketchfab_Uploader.py: sfApiToken as an option variable"},
			{`%USERPROFILE%\Documents\maya\2026\ja_JP\prefs\userPrefs.mel`, noSource},
			{`%USERPROFILE%\Documents\maya\2024-x64\prefs\userPrefs.mel`, noSource},
			{`%USERPROFILE%\Documents\maya\8.5\prefs\userPrefs.mel`, noSource},
			{`%USERPROFILE%\Documents\maya\2026\scripts\example\userPrefs.mel`, noSource},
			{`%USERPROFILE%\Documents\maya\2026\scripts\backup\2025_userPrefs.mel`, noSource},
			{`%USERPROFILE%\Documents\maya\2026\prefs\hotkeys\userPrefs.mel.old`, noSource},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\maya\2026\prefs\userHotkeys.mel`, "Maya help, preference files: the shortcuts"},
			{`%USERPROFILE%\Documents\maya\2026\prefs\shelves\shelf_Example.mel`, "Maya help, preference files: one shelf"},
			{`%USERPROFILE%\Documents\maya\2026\scripts\example.py`, "Maya help, script paths: a script of the person"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\maya\2026`,
			`%USERPROFILE%\Documents\maya\2026\prefs`,
		},
	},
	{
		module: "mediamonkey",
		credentialFiles: []credentialFile{
			{`%APPDATA%\MediaMonkey5\MediaMonkey.ini`, noSource},
			{`%APPDATA%\MediaMonkey5\persistent.json`, "djnizzi/Loves-MBz TECHNICAL.md:343: an add-on keeps its options there with app.setValue"},
		},
	},
	{
		module: "meshlab",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_fp`, "SketchFab Code"}, "cnr-isti-vclab/meshlab src/meshlabplugins/filter_sketchfab/filter_sketchfab.cpp:184"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_fp`, "UID"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp:1081: the identifier of one PC"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_fp`, "ToDeletePlugins"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp:65: files that the next start deletes"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_dp`, "SketchFab Code"}, "cnr-isti-vclab/meshlab src/meshlabplugins/filter_sketchfab/filter_sketchfab.cpp:184"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_dp`, "UID"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp:1081: the identifier of one PC"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_dp`, "ToDeletePlugins"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp:65: files that the next start deletes"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_fp`, "recentFileList"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp: the files that a person opened"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_fp`, "recentProjList"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp: the projects that a person opened"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_dp`, "recentFileList"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp: the files that a person opened"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_dp`, "recentProjList"}, "cnr-isti-vclab/meshlab src/meshlab/mainwindow_Init.cpp: the projects that a person opened"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_fp`, "MeshLab::System::highPrecisionRendering"}, "cnr-isti-vclab/meshlab mainwindow.h: a rendering option"},
			{registryValue{`HKCU\Software\VCG\MeshLab_64bit_dp`, "MeshLab::System::highPrecisionRendering"}, "cnr-isti-vclab/meshlab mainwindow.h: a rendering option"},
		},
	},
	{
		module: "mgba",
		portableFiles: []portableFile{
			{`%APPDATA%\mGBA\config.ini`, "mgba-emu/mgba src/core/config.c: the options of the emulator"},
			{`%APPDATA%\mGBA\qt.ini`, "mgba-emu/mgba src/platform/qt/ConfigController.cpp: the options of the window, the shortcuts and the recent files"},
		},
	},
	{
		module: "microsoft-office",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Microsoft\Office\Licenses\example`, "learn.microsoft.com/en-us/troubleshoot/microsoft-365-apps/activation/reset-activation-state: the licence token files"},
			{`%LOCALAPPDATA%\Microsoft\Office\16.0\Licensing\example`, "learn.microsoft.com/en-us/troubleshoot/microsoft-365-apps/activation/reset-activation-state: the licence token files"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Microsoft\Office\MSO1033.acl`, "Microsoft Learn, UE-V templates for Office: an AutoCorrect list"},
			{`%LOCALAPPDATA%\Microsoft\Office\Word.officeUI`, "Microsoft Learn, UE-V templates for Office: the ribbon and the quick access toolbar"},
			{`%LOCALAPPDATA%\Microsoft\Office\olkmailitem.officeUI`, "Microsoft Learn, Outlook ribbon: the ribbon of a new message"},
			{`%LOCALAPPDATA%\Microsoft\Office\olkmailread.officeUI`, "Microsoft Learn, Outlook ribbon: the ribbon of an opened message"},
			{`%APPDATA%\Microsoft\Signatures\example.htm`, "Microsoft support, Outlook signatures: the text of a signature"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\Microsoft\Office`,
			`%APPDATA%\Microsoft\Office`,
		},
	},
	{
		module: "minikube",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.minikube\profiles\example\client.key`, "minikube documentation, the .minikube folder: the key of a cluster"},
			{`%USERPROFILE%\.minikube\machines\example\id_rsa`, "minikube documentation, the .minikube folder: the SSH key of a machine"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.minikube\config\config.json`, "kubernetes/minikube cmd/minikube/cmd/config/config.go: the list of the options, without a login"},
		},
	},
	{
		module: "mirc",
		credentialFiles: []credentialFile{
			{`%APPDATA%\mIRC\mirc.ini`, "mirc.co.uk/versions.txt 7.48, item 30: a server password in plain text"},
			{`%APPDATA%\mIRC\servers.ini`, "mirc.co.uk/versions.txt 7.48, item 30: a server password in plain text"},
			{`%APPDATA%\mIRC\remote.ini`, "LukeThompsonUK/mIRC-Scripts AutoIdentify.mrc:66: a script keeps a password in a variable"},
			{`%APPDATA%\mIRC\vars.ini`, "LukeThompsonUK/mIRC-Scripts AutoIdentify.mrc:66: a script keeps a password in a variable"},
			{`%APPDATA%\mIRC\urls.ini`, "mIRC help, address catcher: the addresses that other people sent in a chat"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\mIRC\aliases.ini`, "mIRC help, aliases: the short commands of the person"},
			{`%APPDATA%\mIRC\popups.ini`, "mIRC help, popups: the entries of the menus"},
			{`%APPDATA%\mIRC\scripts\example.mrc`, "mIRC help, remote scripts: a script of the person"},
		},
	},
	{
		module: "mixxx",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Mixxx\mixxx.cfg`, "mixxxdj/mixxx src/preferences/broadcastsettings_legacy.cpp:59: the stream password of older versions"},
			{`%LOCALAPPDATA%\Mixxx\broadcast_profiles\Example.bcp.xml`, "mixxxdj/mixxx src/preferences/broadcastprofile.cpp:48: the stream password"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\Mixxx\soundconfig.xml`, "Mixxx src/soundio/soundmanagerconfig.cpp lists every attribute of this file"},
			{`%LOCALAPPDATA%\Mixxx\effects.xml`, "Mixxx src/effects/presets/effectxmlelements.h lists every element of this file"},
			{`%LOCALAPPDATA%\Mixxx\controllers\Example.midi.xml`, "Mixxx src/controllers/scripting: a mapping script gets decks and controllers, and no network access"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\Mixxx`,
		},
	},
	{
		module: "modo",
		namedFolders: []string{
			`%APPDATA%\Luxology\Configs`,
		},
	},
	{
		module: "mongodb-compass",
		credentialFiles: []credentialFile{
			{`%APPDATA%\MongoDB Compass\Connections\example.json`, "brunomick/osat internal/importer/compass_local.go:17, :36: connectionSecrets"},
			{`%APPDATA%\MongoDB Compass\AppPreferences\General.json`, "mongodb-js/compass packages/compass-preferences-model/src/preferences-persistent-storage.ts:21, preferences-schema.tsx:11: the proxy options"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\MongoDB Compass\FavoriteQueries\example.json`, "mongodb-js/compass my-queries-storage: a saved query"},
			{`%APPDATA%\MongoDB Compass\SavedPipelines\example.json`, "mongodb-js/compass my-queries-storage: a saved aggregation pipeline"},
		},
		namedFolders: []string{
			`%APPDATA%\MongoDB Compass`,
		},
	},
	{
		module: "moonlight",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "key"}, "moonlight-stream/moonlight-qt app/backend/identitymanager.cpp:20: the private key and the certificate"},
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "certificate"}, "moonlight-stream/moonlight-qt app/backend/identitymanager.cpp:20: the private key and the certificate"},
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "uniqueid"}, "moonlight-stream/moonlight-qt app/backend/identitymanager.cpp:20: the private key and the certificate"},
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight\hosts`, "size"}, "moonlight-stream/moonlight-qt app/backend/computermanager.cpp:500: the number of the hosts here; the entries have numbers, not names"},
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight\hosts\1`, "srvcert"}, "moonlight-stream/moonlight-qt app/backend/nvcomputer.cpp:30: the certificate of a paired host"},
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight\hostsbackup\1`, "srvcert"}, "moonlight-stream/moonlight-qt app/backend/computermanager.cpp:338: Moonlight reads this copy before the list itself"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "width"}, "Moonlight app/settings/streamingpreferences.cpp stores the width of the video"},
		},
	},
	{
		module: "motrix",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Motrix\preferences.json`, noSource},
			{`%APPDATA%\Motrix\system.json`, noSource},
		},
	},
	{
		module: "mp3tag",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Mp3tag\mp3tag.cfg`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Mp3tag\data\columns.ini`, "public Mp3tag settings: a column is width, name, value, sort and field"},
			{`%APPDATA%\Mp3tag\data\usrfields.ini`, "public Mp3tag settings: a tag panel field is name, value, size and default"},
			{`%APPDATA%\Mp3tag\data\actions\Example.mta`, "docs.mp3tag.de, actions: each of the action types changes tags, file names or pictures, or starts an export"},
			{`%APPDATA%\Mp3tag\export\Example.mte`, "docs.mp3tag.de, export: a text template for a list of files"},
		},
		namedFolders: []string{
			`%APPDATA%\Mp3tag`,
			`%APPDATA%\Mp3tag\data`,
			`%APPDATA%\Mp3tag\data\sources`,
		},
	},
	{
		module: "mpc-be",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\MPC-BE\Settings`, "LastOpenFile"}, "Aleksoid1978/MPC-BE src/apps/mplayerc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-BE\Settings`, "LastOpenDir"}, "Aleksoid1978/MPC-BE src/apps/mplayerc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-BE\Settings`, "LastOpenFilterDir"}, "Aleksoid1978/MPC-BE src/apps/mplayerc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-BE\Settings`, "LastSavedPlaylistDir"}, "Aleksoid1978/MPC-BE src/apps/mplayerc/SettingsDefines.h: the file or the folder that a person opened last"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\MPC-BE\Settings`, "Volume"}, "Aleksoid1978/MPC-BE src/apps/mplayerc/AppSettings.cpp: the volume as a number"},
		},
	},
	{
		module: "mpc-hc",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "SubtitlesProviders"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h:76: the logins of the subtitle services"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "YDLCommandLine"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h: the typed options of yt-dlp take --username and --password"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Logins`, "Example User"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h:39"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\MediaHistory\Example`, "Filename"}, "clsid2/mpc-hc src/mpc-hc/AppSettings.cpp:77: each opened address, also one with a login"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\PlaylistHistory\Example`, "Filename"}, "clsid2/mpc-hc src/mpc-hc/AppSettings.cpp: each opened address, also one with a login"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Recent File List`, "File1"}, "clsid2/mpc-hc src/mpc-hc/AppSettings.cpp:78: each opened address, also one with a login"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Recent Dub List`, "Dub1"}, "clsid2/mpc-hc src/mpc-hc/AppSettings.cpp:78: each opened address, also one with a login"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Favorites\Files`, "Name0"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h:40: a saved address, also one with a login"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "LastQuickOpenPath"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "LastFileOpenDirPath"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "LastFileSaveCopyPath"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "LastOpenDir"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h: the file or the folder that a person opened last"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Dialogs\DebugShaders`, "LastFile"}, "clsid2/mpc-hc src/mpc-hc/SettingsDefines.h:404: the file that a person opened last"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "Volume"}, "MPC-HC AppSettings.cpp: the volume as a number"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "SubtitlesLanguageOrder"}, "MPC-HC AppSettings.cpp: a list of language codes"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Settings\FullscreenAutoChangeMode`, "Enable"}, "MPC-HC AppSettings.cpp: one switch"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Commands2`, "CommandMod0"}, "MPC-HC AppSettings.cpp: a command and its keys as numbers"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Mouse`, "WheelUp"}, "MPC-HC AppSettings.cpp: the commands of one mouse button"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Toolbars\PlayerToolBar`, "ToolbarName"}, "MPC-HC AppSettings.cpp: the name of a toolbar"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Filters\x64\0000`, "Path"}, "MPC-HC AppSettings.cpp: the path of a filter"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Internal Filters\LAVSplitter`, "prefAudioLangs"}, "MPC-HC FGFilterLAV.cpp: a list of language codes"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Shaders`, "PreResize"}, "MPC-HC AppSettings.cpp: the paths of shaders"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\FileFormats2`, "avi"}, "MPC-HC MediaFormats.cpp: the extensions of a format"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Capture`, "VidDispName"}, "MPC-HC AppSettings.cpp: the name of a device"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\DVBConfiguration2`, "LastChannel"}, "MPC-HC AppSettings.cpp: the number of a channel"},
			{registryValue{`HKCU\Software\MPC-HC\MPC-HC\Dialogs\History`, "ColWidth"}, "MPC-HC HistoryDlg.cpp: the widths of columns"},
		},
	},
	{
		module: "mpv",
		credentialFiles: []credentialFile{
			{`%APPDATA%\mpv\mpv.conf`, "mpv-player/mpv DOCS/man/options.rst:1091: ytdl-raw-options with user name and password"},
			{`%APPDATA%\mpv\scripts\sponsorblock_shared\sponsorblock.txt`, "po5/mpv_sponsorblock sponsorblock.lua:97: the private user ID"},
			{`%APPDATA%\mpv\scripts\mpv-anilist-updater\anilistToken.txt`, "AzuredBlue/mpv-anilist-updater README.md"},
			{`%APPDATA%\mpv\scripts\scrobble\lastfm_session.json`, "leaveret/mpv_scrobbler README.md, scrobble/main.lua"},
			{`%APPDATA%\mpv\script-opts\trakt_config.json`, "dyphire/mpv-config archive/scripts/trakt-scrobble/main.lua:23, :380"},
			{`%APPDATA%\mpv.net\mpv.conf`, "mpv.net manual, Config Folder: the options of mpv, with the same logins"},
			{`%APPDATA%\mpv.net\settings.xml`, "mpv.net Settings.cs:16: the last files played"},
			{`%APPDATA%\mpv.net\scripts\sponsorblock_shared\sponsorblock.txt`, "po5/mpv_sponsorblock sponsorblock.lua:97: the private user ID"},
			{`%APPDATA%\mpv.net\scripts\mpv-anilist-updater\anilistToken.txt`, "AzuredBlue/mpv-anilist-updater README.md"},
			{`%APPDATA%\mpv.net\script-opts\trakt_config.json`, "dyphire/mpv-config archive/scripts/trakt-scrobble/main.lua:23, :380"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\mpv\input.conf`, "mpv manual, input.conf: a key and its command on each line"},
			{`%APPDATA%\mpv\scripts\example.lua`, "mpv manual, Lua scripting: a script of the person"},
			{`%APPDATA%\mpv\script-opts\osc.conf`, "mpv manual, script options: the options of one script"},
			{`%APPDATA%\mpv.net\input.conf`, "mpv.net manual, Config Folder: the keys"},
			{`%APPDATA%\mpv.net\global-input.conf`, "mpv.net manual, Input and context menu: the keys for the whole computer"},
			{`%APPDATA%\mpv.net\mpvnet.conf`, "mpv.net App.cs:134: a fixed list of options of the player"},
			{`%APPDATA%\mpv.net\scripts\example.lua`, "mpv.net manual, Config Folder: a script of the person"},
			{`%APPDATA%\mpv.net\script-opts\osc.conf`, "mpv.net manual, Config Folder: the options of one script"},
		},
	},
	{
		module: "mullvad-browser",
		credentialFiles: []credentialFile{
			{`%APPDATA%\mullvad-browser\Browser\TorBrowser\Data\Browser\profile.default\prefs.js`, "Mozilla Support, profiles: the options, also those of extensions"},
			{`%APPDATA%\mullvad-browser\Browser\TorBrowser\Data\Browser\profile.default\logins.json`, "Mozilla Support, profiles: the saved logins"},
			{`%APPDATA%\mullvad-browser\Browser\TorBrowser\Data\Browser\profile.default\cookies.sqlite`, "Mozilla Support, profiles: the cookies"},
		},
	},
	{
		module: "musicbee",
		credentialFiles: []credentialFile{
			{`%APPDATA%\MusicBee\MusicBeeSettings.ini`, "hzhilong/app-data-backup doc/bat/MusicBee/recommended-hzl/MusicBee3Settings.ini:79: the Last.fm session"},
			{`%APPDATA%\MusicBee\MusicBee3Settings.ini`, "hzhilong/app-data-backup doc/bat/MusicBee/recommended-hzl/MusicBee3Settings.ini:79: the Last.fm session"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\MusicBee\Skins\Example.xmlc`, "public MusicBee themes: a skin is one compiled XML file of colours and images"},
		},
		namedFolders: []string{
			`%APPDATA%\MusicBee`,
			`%APPDATA%\MusicBee\Plugins`,
		},
	},
	{
		module: "mysql-workbench",
		credentialFiles: []credentialFile{
			{`%APPDATA%\MySQL\Workbench\workbench_user_data.dat`, "mysql/mysql-workbench library/forms/winforms/src/wf_utilities.cpp:832: the password vault"},
			{`%APPDATA%\MySQL\Workbench\sql_history\2020-01-01`, "mysql/mysql-workbench backend/wbprivate/sqlide/db_sql_editor_history_be.cpp:50: each statement, also CREATE USER with a password"},
			{`%APPDATA%\MySQL\Workbench\snippets\User Snippets.txt`, "mysql/mysql-workbench backend/wbprivate/sqlide/wb_sql_editor_snippets.cpp:363: typed statements"},
			{`%APPDATA%\MySQL\Workbench\scripts\example.py`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\MySQL\Workbench\wb_options.xml`, "MySQL Workbench backend/wbprivate/workbench/wb_context.cpp lists the default options"},
			{`%APPDATA%\MySQL\Workbench\connections.xml`, "MySQL Workbench manual, configuration files: connections without the stored passwords"},
		},
		namedFolders: []string{
			`%APPDATA%\MySQL\Workbench`,
			`%APPDATA%\MySQL\Workbench\snippets`,
			`%APPDATA%\MySQL\Workbench\scripts`,
			`%APPDATA%\MySQL\Workbench\modules`,
			`%APPDATA%\MySQL\Workbench\libraries`,
			`%APPDATA%\MySQL\Workbench\sql_history`,
		},
	},
	{
		module: "neovim",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\nvim\coc-settings.json`, "neoclide/coc.nvim doc/coc-config.txt:591: http.proxyAuthorization"},
			{`%LOCALAPPDATA%\nvim\.git\config`, "git-scm.com/docs/git-clone: the address of a repository, also one with a token"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\nvim\init.lua`, "Neovim documentation, config: the options and code of the person"},
			{`%LOCALAPPDATA%\nvim\lua\example.lua`, "Neovim documentation, Lua modules: code of the person"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\nvim`,
		},
	},
	{
		module: "netbeans",
		credentialFiles: []credentialFile{
			{`%APPDATA%\NetBeans\25\config\Preferences\org\netbeans\modules\keyring.properties`, "apache/netbeans platform/keyring.fallback/src/org/netbeans/modules/keyring/fallback/FallbackProvider.java"},
			{`%APPDATA%\NetBeans\25\config\Preferences\org\netbeans\modules\subversion.properties`, "apache/netbeans ide/subversion/src/org/netbeans/modules/subversion/SvnModuleConfig.java:59: savePassword and the recent addresses"},
			{`%APPDATA%\NetBeans\25\config\Preferences\org\netbeans\modules\git.properties`, "apache/netbeans ide/git/src/org/netbeans/modules/git/GitModuleConfig.java:72: guri_password"},
			{`%APPDATA%\NetBeans\25\config\Preferences\org\netbeans\modules\mercurial.properties`, "apache/netbeans ide/mercurial/src/org/netbeans/modules/mercurial/HgModuleConfig.java:62, :74: savePassword and the recent addresses"},
			{`%APPDATA%\NetBeans\25\config\J2EE\InstalledServers\.nbattrs`, "apache/netbeans enterprise/j2eeserver/src/org/netbeans/modules/j2ee/deployment/impl/ServerRegistry.java:63, :337: PASSWORD_ATTR"},
			{`%APPDATA%\NetBeans\25\config\Database\Wallets\example\cwallet.sso`, "apache/netbeans enterprise/cloud.oracle/src/org/netbeans/modules/cloud/oracle/actions/DownloadWalletDialog.java: Database/Wallets"},
			{`%APPDATA%\NetBeans\25\config\Database\Wallets\example\ewallet.p12`, "apache/netbeans enterprise/cloud.oracle/src/org/netbeans/modules/cloud/oracle/actions/DownloadWalletDialog.java: Database/Wallets"},
			{`%APPDATA%\NetBeans\25\config\svn\config\servers`, "apache/netbeans ide/subversion/src/org/netbeans/modules/subversion/config/SvnConfigFiles.java:205, :261: http-proxy-password"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\NetBeans\25\config\Editors\Preferences\org-netbeans-modules-editor-settings-CustomPreferences.xml`, "apache/netbeans options.editor mf-layer.xml: editor options that its own export takes"},
			{`%APPDATA%\NetBeans\25\config\Editors\text\x-java\Preferences\org-netbeans-modules-editor-settings-CustomPreferences.xml`, "apache/netbeans java.source.base layer.xml: Java formatting"},
			{`%APPDATA%\NetBeans\25\config\Editors\text\x-java\CodeTemplates\org-netbeans-modules-editor-settings-CustomCodeTemplates.xml`, "apache/netbeans options.editor mf-layer.xml: code templates"},
			{`%APPDATA%\NetBeans\25\config\Keymaps\Example\example.shadow`, "apache/netbeans options.keymap mf-layer.xml: a shortcut"},
		},
		namedFolders: []string{
			`%APPDATA%\NetBeans\25\config`,
			`%APPDATA%\NetBeans\25\config\Preferences`,
			`%APPDATA%\NetBeans\25\config\Editors`,
		},
	},
	{
		module: "nextcloud",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Nextcloud\nextcloud.cfg`, "nextcloud/desktop src/libsync/configfile.cpp:85: the proxy password"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Nextcloud\sync-exclude.lst`, "Nextcloud desktop manual, ignored files: one file name pattern on each line"},
		},
		namedFolders: []string{
			`%APPDATA%\Nextcloud`,
		},
	},
	{
		module: "nomachine",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\NoMachine\example.nxs`, "epam/cloud-pipeline workflows/pipe-common/resources/windows/template.nxs:11, :63: the option Remember password"},
			{`%USERPROFILE%\Documents\NoMachine\Work\example.nxs`, "epam/cloud-pipeline workflows/pipe-common/resources/windows/template.nxs:11, :63: the option Remember password"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\NoMachine`,
		},
	},
	{
		module: "nomacs",
		credentialFiles: []credentialFile{
			{`%APPDATA%\nomacs\Image Lounge\settings.ini`, "nomacs/nomacs ImageLounge/src/DkCore/DkSettings.cpp: searchHistory, the searches that a person typed"},
		},
	},
	{
		module: "notepad-plus-plus",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Notepad++\config.xml`, "notepad-plus-plus/notepad-plus-plus PowerEditor/src/Parameters.cpp: FindHistory, the searches, replacements and folders that a person typed"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Notepad++\shortcuts.xml`, "Notepad++ manual, shortcuts.xml: the shortcuts, macros and run commands that the person saved"},
			{`%APPDATA%\Notepad++\stylers.xml`, "Notepad++ manual, style configurator: the colours and fonts"},
			{`%APPDATA%\Notepad++\userDefineLangs\example.xml`, "Notepad++ manual, user defined languages: one language"},
		},
	},
	{
		module: "npm",
		credentialFiles: []credentialFile{
			{`~/.npmrc`, "npm/cli docs/lib/content/configuring-npm/npmrc.md: the tokens and the passwords of the registries"},
		},
	},
	{
		module: "nuke",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.nuke\genfill\config.json`, "iconnorthomas/GenFill nuke/python/genfill/config.py: the API key"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.nuke\menu.py`, "Nuke Python developer guide, start-up scripts: the menus of the person"},
			{`%USERPROFILE%\.nuke\ToolSets\example.nk`, "Nuke online help, toolsets: a group of nodes"},
			{`%USERPROFILE%\.nuke\python\example.py`, "Nuke Python developer guide: a script of the person"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.nuke`,
		},
	},
	{
		module: "nushell",
		portableFiles: []portableFile{
			{`%APPDATA%\nushell\config.nu`, "Nushell book, configuration: the options and code of the person"},
			{`%APPDATA%\nushell\autoload\example.nu`, "Nushell book, configuration: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\nushell`,
		},
	},
	{
		module: "obs-studio",
		credentialFiles: []credentialFile{
			{`%APPDATA%\obs-studio\global.ini`, "obsproject/obs-studio frontend/OBSApp.cpp:723; obs-websocket before 5 kept its password there"},
			{`%APPDATA%\obs-studio\user.ini`, "obsproject/obs-studio frontend/OBSApp.cpp:724"},
			{`%APPDATA%\obs-studio\basic\profiles\Example\service.json`, "obsproject/obs-studio plugins/rtmp-services/rtmp-custom.c:28: key and password"},
			{`%APPDATA%\obs-studio\basic\profiles\Example\basic.ini`, "obsproject/obs-studio frontend/oauth/OAuth.cpp:52: RefreshToken and Token"},
			{`%APPDATA%\obs-studio\basic\profiles\Example\streamEncoder.json`, "obsproject/obs-studio frontend/settings/OBSBasicSettings.cpp:3616: the typed options of the encoder"},
			{`%APPDATA%\obs-studio\basic\scenes\Example.json`, "obsproject/obs-studio plugins/rtmp-services/rtmp-custom.c: a source keeps its typed address and login in the scene"},
			{`%APPDATA%\obs-studio\plugin_config\obs-websocket\config.json`, "obsproject/obs-websocket src/Config.cpp:35: server_password"},
		},
	},
	{
		module: "obsidian",
		portableFiles: []portableFile{
			{`%APPDATA%\obsidian\obsidian.json`, "Yakitrak/obsidian-cli pkg/config/obsidian_path.go and pkg/obsidian/vault.go: the list of the vaults"},
		},
	},
	{
		module: "ocenaudio",
		credentialFiles: []credentialFile{
			{`%APPDATA%\ocenaudio\ocenaudio.conf`, noSource},
			{`%APPDATA%\ocenaudio\plugins.xml`, noSource},
		},
	},
	{
		module: "oh-my-posh",
		credentialFiles: []credentialFile{
			{`~/.mytheme.omp.json`, "ohmyposh.dev/docs/segments/health/strava: access_token and refresh_token in the theme"},
			{`~/.mytheme.omp.toml`, "ohmyposh.dev/docs/segments/health/strava: access_token and refresh_token in the theme"},
			{`~/.mytheme.omp.yaml`, "ohmyposh.dev/docs/segments/health/strava: access_token and refresh_token in the theme"},
		},
	},
	{
		module: "okular",
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\okularrc`, "KDE/okular shell/shell.cpp: the window and the recent documents"},
			{`%LOCALAPPDATA%\okular\okularpartrc`, "KDE/okular conf/okular.kcfg: the list of the options, without a login"},
		},
	},
	{
		module: "onecommander",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\OneCommander\Settings\OneCommanderV3.json`, "a published OneCommanderV3.json: ActivationKey and ActivationKeyStore, the licence"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\OneCommander\Settings\Themes\example.json`, "OneCommander help, settings: a theme of the person"},
		},
	},
	{
		module: "openrgb",
		credentialFiles: []credentialFile{
			{`%APPDATA%\OpenRGB\OpenRGB.json`, "CalcProgrammer1/OpenRGB Controllers/PhilipsHueController/PhilipsHueSettingsHandler.cpp: username and client key of the bridge"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\OpenRGB\profiles\Evening.json`, "OpenRGB ProfileManager.cpp writes the name, serial number, address, modes and colours of each light, and the profile data of the plugins"},
		},
		namedFolders: []string{
			`%APPDATA%\OpenRGB`,
		},
	},
	{
		module: "openscad",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\OpenSCAD\ai_settings.json`, "openscad/openscad src/core/AIService.cc:23: the keys of AI services"},
			{`%USERPROFILE%\Documents\OpenSCAD\libraries\example\.git\config`, "git-scm.com/docs/git-clone: the address of a repository, also one with a token"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\OpenSCAD\OpenSCAD\printing`, "octoPrintApiKey"}, "openscad/openscad src/core/Settings.cc:235"},
			{registryValue{`HKCU\Software\OpenSCAD\OpenSCAD`, "recentFileList"}, "openscad/openscad src/gui/MainWindow.cc:727: the files that a person opened"},
			{registryValue{`HKCU\Software\OpenSCAD\OpenSCAD`, "lastOpenDirName"}, "openscad/openscad src/gui/MainWindow.cc: the folder that a person opened last"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\OpenSCAD\templates\example.json`, "openscad/openscad ScintillaEditor.cc: a code template of the person"},
			{`%USERPROFILE%\Documents\OpenSCAD\libraries\example\example.scad`, "OpenSCAD manual, libraries: a library that the person added"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\OpenSCAD\OpenSCAD\printing`, "octoPrintUrl"}, "openscad/openscad Settings.cc: the address of the print server"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\OpenSCAD\libraries\example\.git`,
		},
	},
	{
		module: "openshot",
		portableFiles: []portableFile{
			{`%USERPROFILE%\.openshot_qt\openshot.settings`, "OpenShot/openshot-qt src/settings/_default.settings: the list of the options, without a login"},
		},
	},
	{
		module: "owncloud",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\ownCloud\owncloud.cfg`, "owncloud/client@2.5.4 src/libsync/configfile.cpp:595: Proxy/pass"},
			{`%APPDATA%\ownCloud\owncloud.cfg`, "owncloud/client@2.5.4 src/libsync/configfile.cpp:595: Proxy/pass"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\ownCloud\sync-exclude.lst`, "owncloud/client@v2.4.3 src/gui/ignorelisteditor.cpp: one file pattern on each line"},
			{`%APPDATA%\ownCloud\sync-exclude.lst`, "owncloud/client@v4.2.0 src/gui/ignorelisteditor.cpp: one file pattern on each line"},
		},
		namedFolders: []string{
			`%APPDATA%\ownCloud`,
			`%LOCALAPPDATA%\ownCloud`,
		},
	},
	{
		module: "paint-net",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\paint.net\UserFiles\example.xml`, noSource},
		},
		portableFiles: []portableFile{
			{`%ProgramFiles%\paint.net\Effects\example.dll`, "paint.net documentation, plug-ins: the program file of an effect"},
		},
	},
	{
		module: "parsec",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Parsec\auth`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Parsec\config.txt`, "adryd325/adryd-dotfiles extra/mitmproxy/parsec_config.txt: the options, with app_proxy_address as the person typed it"},
		},
	},
	{
		module: "pcsx2",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\PCSX2\inis\PCSX2.ini`, "PCSX2/pcsx2 pcsx2/Achievements.cpp:440: the token of the account in older versions"},
			{`%USERPROFILE%\Documents\PCSX2\inis\secrets.ini`, "PCSX2/pcsx2 pcsx2/Achievements.cpp:445, pcsx2-qt/QtHost.cpp:1413"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\PCSX2\inis\custom_properties.ini`, "PCSX2 pcsx2/GameList.cpp writes the title and the region that a person gives a game"},
			{`%USERPROFILE%\Documents\PCSX2\gamesettings\EXAMPLE-00000_00000000.ini`, "PCSX2 pcsx2/Achievements.cpp writes the login to the base settings only, not to the file of a game"},
			{`%USERPROFILE%\Documents\PCSX2\inputprofiles\Example.ini`, "PCSX2 pcsx2/VMManager.cpp keeps controller bindings in this folder"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\PCSX2\inis`,
		},
	},
	{
		module: "pdf-xchange-editor",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Tracker Software\PDFXEditor\3.0\Example`, "Example"}, "help.pdf-xchange.com/pdfxe11/ai-assistant-preferences_ed.html: the list of API keys"},
		},
	},
	{
		module: "peazip",
		credentialFiles: []credentialFile{
			{`%APPDATA%\PeaZip\conf.txt`, "peazip/PeaZip peazip-sources/dev/peach.pas:6116"},
			{`%APPDATA%\PeaZip\conf-lastgood.txt`, "peazip/PeaZip peazip-sources/dev/peach.pas:6116"},
			{`%APPDATA%\PeaZip\pm`, "peazip/PeaZip peazip-sources/dev/peach.pas:28712: the password manager"},
			{`%APPDATA%\PeaZip\Profiles\Default.profile.7z`, "peazip/PeaZip peazip-sources/dev/peach.pas:29390: a copy of all settings"},
			{`%APPDATA%\PeaZip\Scripts\example.bat`, "peazip/PeaZip peazip-sources/dev/peach.pas:28957: a saved script holds the whole command, with -p"},
			{`%APPDATA%\PeaZip\Scheduled scripts\example.bat`, "peazip/PeaZip peazip-sources/dev/peach.pas:28957: a saved script holds the whole command, with -p"},
		},
		namedFolders: []string{
			`%APPDATA%\PeaZip`,
		},
	},
	{
		module: "pgadmin",
		credentialFiles: []credentialFile{
			{`%APPDATA%\pgadmin\pgadmin4.db`, "pgadmin-org/pgadmin4 web/pgadmin/model/__init__.py:202: the server passwords"},
			{`%APPDATA%\pgadmin\sessions\example`, "pgadmin-org/pgadmin4 web/config.py:411"},
			{`%APPDATA%\pgadmin\azurecredentialcache\example`, "pgadmin-org/pgadmin4 docs/en_US/config_py.rst: AZURE_CREDENTIAL_CACHE_DIR"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\pgadmin\runtime_config.json`, "pgAdmin runtime/src/js/pgadmin.js: ports, timeout, window position and last folder"},
		},
		namedFolders: []string{
			`%APPDATA%\pgadmin`,
		},
	},
	{
		module: "phpstorm",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\PhpStorm2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\PhpStorm2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\PhpStorm2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\PhpStorm2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\PhpStorm2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\PhpStorm2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\PhpStorm2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\PhpStorm2026.1\options`,
		},
	},
	{
		module: "pidgin",
		credentialFiles: []credentialFile{
			{`%APPDATA%\.purple\accounts.xml`, "tieto/pidgin libpurple/accounts.c: password"},
			{`%APPDATA%\.purple\prefs.xml`, "tieto/pidgin libpurple/proxy.c:1139, :1165: the proxy password"},
			{`%APPDATA%\.purple\blist.xml`, "tieto/pidgin libpurple/protocols/irc/irc.c:262, buddylist.c:419: the password of a chat room"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\.purple\status.xml`, "Pidgin libpurple/savedstatuses.c writes the saved status messages"},
			{`%APPDATA%\.purple\pounces.xml`, "Pidgin libpurple/pounce.c writes contacts, events and actions"},
			{`%APPDATA%\.purple\accels`, "GTK accelerator map: menu paths and keys"},
		},
		namedFolders: []string{
			`%APPDATA%\.purple`,
			`%APPDATA%\.purple\plugins`,
		},
	},
	{
		module: "plex",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Plex, Inc.\Plex Media Server`, "PlexOnlineToken"}, "Plex support, advanced hidden server settings: the key of the settings, with the token of the account"},
		},
	},
	{
		module: "pnpm",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\pnpm\config\config.yaml`, "pnpm.io/npmrc: _auth with authToken"},
			{`%LOCALAPPDATA%\pnpm\config\auth.ini`, "pnpm.io/npmrc: the tokens of pnpm login"},
			{`%LOCALAPPDATA%\pnpm\config\rc`, "pnpm.io/npmrc: _authToken in the older file"},
		},
	},
	{
		module: "podman-desktop",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.local\share\containers\podman-desktop\configuration\settings.json`, "containers/podman-desktop packages/main/src/plugin/configuration-registry.ts:100: the options of the app and its extensions, with the proxy address"},
			{`%USERPROFILE%\.config\containers\auth.json`, "containers/podman-desktop extensions/podman/packages/extension/src/utils/registry-setup.ts:30, :58: the registry logins"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.config\containers\registries.conf`, "containers/image registries.conf manual: registry names and aliases"},
		},
	},
	{
		module: "portmaster",
		credentialFiles: []credentialFile{
			{`%PROGRAMDATA%\Portmaster\config.json`, "safing/portbase api/config.go:12, :66: core/apiKeys"},
			{`%PROGRAMDATA%\Portmaster\databases\example.db`, "safing/portmaster spn/access/storage.go:27: the tokens of the sign-in; service/core/base/databases.go:24: the file"},
			{`%PROGRAMDATA%\Safing\Portmaster\config.json`, "safing/portbase api/config.go:12, :66: core/apiKeys"},
			{`%PROGRAMDATA%\Safing\Portmaster\databases\example.db`, "safing/portmaster spn/access/storage.go:27: the tokens of the sign-in; service/core/base/databases.go:24: the file"},
		},
		namedFolders: []string{
			`%PROGRAMDATA%\Portmaster`,
			`%PROGRAMDATA%\Safing\Portmaster`,
		},
	},
	{
		module: "potplayer",
		credentialFiles: []credentialFile{
			{`%APPDATA%\PotPlayerMini64\PotPlayerMini64.ini`, noSource},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\DAUM\PotPlayerMini64\Settings`, "ProxyPassword"}, noSource},
			{registryValue{`HKCU\Software\DAUM\PotPlayerMini\Settings`, "ProxyPassword"}, noSource},
		},
	},
	{
		module: "powershell-profile",
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\PowerShell\profile.ps1`, "Microsoft Learn, about_Profiles: a start file of the person"},
			{`%USERPROFILE%\Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1`, "Microsoft Learn, about_Profiles: a start file of the person"},
		},
	},
	{
		module: "powertoys",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Microsoft\PowerToys\MouseWithoutBorders\settings.json`, "microsoft/PowerToys src/settings-ui/Settings.UI.Library/MouseWithoutBordersProperties.cs:20: SecurityKey"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\AdvancedPaste\settings.json`, noSource},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\PowerToys Run\Settings\Plugins\Example\ExampleSettings.json`, noSource},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\EnvironmentVariables\profiles.json`, "microsoft/PowerToys src/modules/EnvironmentVariables/EnvironmentVariablesUILib/Helpers/EnvironmentVariablesService.cs:18: typed variables, with their values"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\Microsoft\PowerToys\settings.json`, "PowerToys Settings.UI.Library/GeneralSettings.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\FancyZones\custom-layouts.json`, "PowerToys Settings.UI.Library/FancyZonesProperties.cs and FancyZonesEditorCommon: zones and sizes"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\FancyZones\default-layouts.json`, "PowerToys FancyZonesData/DefaultLayouts.h: a layout for each orientation of a monitor"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\ColorPicker\settings.json`, "PowerToys Settings.UI.Library/ColorPickerProperties.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\File Locksmith\file-locksmith-settings.json`, "PowerToys FileLocksmithLib/Settings.cpp: two switches"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\PowerRename\power-rename-settings.json`, "PowerToys powerrename/lib/Settings.cpp: switches and one number"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\Keyboard Manager\default.json`, "PowerToys Settings.UI.Library/KeyboardManagerProfile.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\QuickAccent\settings.json`, "PowerToys Settings.UI.Library/PowerAccentProperties.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\LightSwitch\settings.json`, "PowerToys Settings.UI.Library/LightSwitchProperties.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\NewPlus\settings.json`, "PowerToys Settings.UI.Library/NewPlusProperties.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\CursorWrap\settings.json`, "PowerToys Settings.UI.Library/CursorWrapProperties.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\GrabAndMove\settings.json`, "PowerToys Settings.UI.Library/GrabAndMoveProperties.cs lists every key of this file"},
			{`%LOCALAPPDATA%\Microsoft\PowerToys\Peek\preview-settings.json`, "PowerToys Settings.UI.Library/PeekPreviewSettings.cs lists every key of this file"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\Microsoft\PowerToys`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\FancyZones`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\Keyboard Manager`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\ColorPicker`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\NewPlus`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\Peek`,
		},
	},
	{
		module: "ppsspp",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\PPSSPP\PSP\SYSTEM\ppsspp.ini`, "hrydgard/ppsspp@2.0.1 Core/Config.cpp:1562: XmbLockPassword"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\PPSSPP\PSP\SYSTEM\controls.ini`, "hrydgard/ppsspp Core/KeyMap.cpp: the keys of the controller"},
		},
	},
	{
		module: "process-lasso",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\ProcessLasso\prolasso.ini`, "zbynekdrlik/dasio config/baseline-pc-profile.toml: ConfigPasswordMD5, the password of the configuration"},
			{`%LOCALAPPDATA%\ProcessLasso\config\Example Mode\prolasso.ini`, "zbynekdrlik/dasio config/baseline-pc-profile.toml: ConfigPasswordMD5, the password of the configuration"},
		},
		namedFolders: []string{
			`%LOCALAPPDATA%\ProcessLasso`,
		},
	},
	{
		module: "proton-vpn",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Proton\Proton VPN\Storage\UserSettings.invented.json`, "ProtonVPN/win-app src/Client/Logic/Auth/ProtonVPN.Client.Logic.Auth/ConnectionKeyManager.cs: ConnectionKeyPair is a setting"},
		},
	},
	{
		module: "prusaslicer",
		credentialFiles: []credentialFile{
			{`%APPDATA%\PrusaSlicer\physical_printer\example.ini`, "prusa3d/PrusaSlicer src/libslic3r/Preset.cpp:1738: printhost_apikey, printhost_password"},
			{`%APPDATA%\PrusaSlicer\printer\example.ini`, "prusa3d/PrusaSlicer src/libslic3r/Preset.cpp:555: printhost_apikey"},
			{`%APPDATA%\PrusaSlicer\print\example.ini`, "prusa3d/PrusaSlicer src/libslic3r/Preset.cpp:501: post_process, a command with its arguments"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\PrusaSlicer\filament\example.ini`, "prusa3d/PrusaSlicer src/libslic3r/Preset.cpp, s_Preset_filament_options: a filament"},
			{`%APPDATA%\PrusaSlicer\sla_material\example.ini`, "prusa3d/PrusaSlicer src/libslic3r/Preset.cpp, s_Preset_sla_material_options: a resin"},
		},
		namedFolders: []string{
			`%APPDATA%\PrusaSlicer`,
		},
	},
	{
		module: "putty",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "ProxyPassword"}, "github/putty settings.c:587: ProxyPassword and ProxyTelnetCommand"},
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "ProxyTelnetCommand"}, "github/putty settings.c:587: ProxyPassword and ProxyTelnetCommand"},
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "SSHManualHostKeys"}, "github/putty settings.c:789: the host keys that a person entered for a session"},
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\SshHostKeys`, "ssh-ed25519@22:example.test"}, "PuTTY windows/winstore.c: the servers that a person connected to, each with the key that PuTTY trusts"},
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\SshHostCAs\Example`, "PublicKey"}, "PuTTY windows/storage.c: a certificate authority that PuTTY trusts"},
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\Jumplist`, "Recent sessions"}, "PuTTY windows/winstore.c: the sessions that a person opened last"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "TermWidth"}, "PuTTY settings.c stores the number of columns"},
		},
	},
	{
		module: "pycharm",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\PyCharmCE2025.2\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\PyCharmCE2025.2\options`,
		},
	},
	{
		module: "pycharm-professional",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\PyCharm2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\PyCharm2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\PyCharm2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\PyCharm2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\PyCharm2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\PyCharm2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\PyCharm2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\PyCharm2026.1\options`,
		},
	},
	{
		module: "qbittorrent",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\qBittorrent\qBittorrent.ini`, "qbittorrent/qBittorrent src/base/net/proxyconfigurationmanager.cpp:44, src/base/preferences.cpp:638: the proxy password and the web password"},
			{`%LOCALAPPDATA%\qBittorrent\rss\feeds.json`, "qbittorrent/qBittorrent src/base/rss/rss_session.cpp:58: a feed address can hold a passkey"},
			{`%APPDATA%\qBittorrent\qBittorrent.ini`, "qbittorrent/qBittorrent src/base/net/proxyconfigurationmanager.cpp:44, src/base/preferences.cpp:638: the proxy password and the web password"},
		},
	},
	{
		module: "qownnotes",
		credentialFiles: []credentialFile{
			{`%APPDATA%\PBE\QOwnNotes\QOwnNotes.ini`, "pbek/QOwnNotes src/entities/cloudconnection.cpp: the login of the Nextcloud connection"},
		},
	},
	{
		module: "quicklook",
		portableFiles: []portableFile{
			{`%APPDATA%\pooi.moe\QuickLook\QuickLook.config`, "QL-Win/QuickLook QuickLook.Common/Helpers/SettingHelper.cs: the options of the program"},
		},
		namedFolders: []string{
			`%APPDATA%\pooi.moe\QuickLook`,
		},
	},
	{
		module: "rainmeter",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\Rainmeter\Skins\Example\example.json`, "tanksrop/rainmeter-spotify-webapi main.py:10: a skin keeps refresh_token beside itself"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Rainmeter\Rainmeter.ini`, "Rainmeter manual, settings: the position and the state of each skin"},
			{`%APPDATA%\Rainmeter\Layouts\Example\Rainmeter.ini`, "Rainmeter manual, layouts: a saved copy of the same positions"},
		},
	},
	{
		module: "rambox",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Rambox\config.json`, "ramboxapp/community-edition electron/main.js:24: the master password and the proxy password"},
		},
	},
	{
		module: "rancher-desktop",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\rancher-desktop\settings.json`, "rancher-sandbox/rancher-desktop pkg/rancher-desktop/config/settings.ts:160: the proxy with its password"},
			{`%LOCALAPPDATA%\rancher-desktop\credential-server.json`, "rancher-sandbox/rancher-desktop pkg/rancher-desktop/main/credentialServer/httpCredentialHelperServer.ts:15"},
		},
	},
	{
		module: "realvnc-viewer",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\RealVNC\vncviewer`, "ProxyPassword"}, "Pennyw0rth/NetExec nxc/modules/vnc.py:59, :128"},
			{registryValue{`HKCU\Software\RealVNC\vncviewer`, "Password"}, noSource},
			{registryValue{`HKCU\Software\RealVNC\vncviewer\Example`, "ProxyPassword"}, "Pennyw0rth/NetExec nxc/modules/vnc.py:59, :128"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\RealVNC\vncviewer`, "Scaling"}, "RealVNC/vncexplorer vncexplorer.bat: an option of the display"},
		},
	},
	{
		module: "reaper",
		credentialFiles: []credentialFile{
			{`%APPDATA%\REAPER\reaper.ini`, "Ultraschall/ultraschall-portable reaper.ini: csurf_0=HTTP with user:pass"},
			{`%APPDATA%\REAPER\reaper-license.rk`, "conormkelly/reamo scripts/harness/run.sh:20: the licence file"},
			{`%APPDATA%\REAPER\reaper-extstate.ini`, "ReaTeam/ReaScripts: scripts keep their options with SetExtState"},
			{`%APPDATA%\REAPER\Scripts\example.lua`, "RomeoDespres/reapy reapy/config/config.py: a script keeps its options beside itself and in the ini files"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\REAPER\reaper-kb.ini`, "public REAPER key maps: KEY, ACT and SCR lines bind keys to action numbers"},
		},
		namedFolders: []string{
			`%APPDATA%\REAPER`,
			`%APPDATA%\REAPER\Effects`,
			`%APPDATA%\REAPER\Scripts`,
		},
	},
	{
		module: "redisinsight",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.redis-insight\redisinsight.db`, "redis/RedisInsight redisinsight/api/config/production.ts: the database of the connections, with their passwords and keys"},
			{`%USERPROFILE%\.redis-insight\client_certificates\example.key`, "redis/RedisInsight redisinsight/api/config/production.ts: the private keys of the connections"},
			{`%USERPROFILE%\.redisinsight-app\redisinsight.db`, "redis/RedisInsight redisinsight/api/config/production.ts: the folder of earlier versions"},
		},
	},
	{
		module: "rekordbox",
		namedFolders: []string{
			`%APPDATA%\Pioneer\rekordbox`,
			`%APPDATA%\Pioneer\rekordbox\device`,
			`%APPDATA%\Pioneer\rekordbox\MyTag`,
		},
	},
	{
		module: "remote-desktop-manager",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Devolutions\RemoteDesktopManager\RemoteDesktopManager.cfg`, noSource},
			{`%LOCALAPPDATA%\Devolutions\RemoteDesktopManager\RemoteDesktopManager.stv`, noSource},
			{`%LOCALAPPDATA%\Devolutions\RemoteDesktopManager\RemoteDesktopManager.stb`, noSource},
		},
	},
	{
		module: "renoise",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Renoise\V3.5.4\Scripts\Tools\com.example.Tool.xrnx\preferences.xml`, "occulkot/com.occulkot.Freesound.xrnx main.lua:48, :168: a tool keeps its login in preferences.xml"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Renoise\V3.5.4\KeyBindings.xml`, "Renoise manual, keyboard shortcuts: the shortcuts"},
			{`%APPDATA%\Renoise\V3.5.4\Scripts\Tools\com.example.Tool.xrnx\main.lua`, "renoise/xrnx documentation: the code of a tool"},
		},
		namedFolders: []string{
			`%APPDATA%\Renoise\V3.5.4`,
		},
	},
	{
		module: "retroarch",
		credentialFiles: []credentialFile{
			{`%APPDATA%\RetroArch\retroarch.cfg`, "libretro/RetroArch@1.22.2 configuration.c:5866: netplay_password and the stream keys"},
			{`%APPDATA%\RetroArch\config\ExampleCore\ExampleCore.cfg`, "libretro/RetroArch@1.22.2 configuration.c:5866: netplay_password and the stream keys"},
			{`%APPDATA%\RetroArch\config\ExampleCore\example\example.cfg`, "libretro/RetroArch@1.22.2 configuration.c:5866: netplay_password and the stream keys"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\RetroArch\config\ExampleCore\ExampleCore.opt`, "libretro documentation, core options: the options of one core"},
			{`%APPDATA%\RetroArch\config\remaps\ExampleCore\ExampleCore.rmp`, "libretro documentation, input remapping: the keys of one core"},
		},
	},
	{
		module: "revo-uninstaller",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\VS Revo Group\Revo Uninstaller Pro`, "Example"}, noSource},
		},
		namedKeys: []string{
			`HKCU\Software\VS Revo Group`,
		},
	},
	{
		module: "rider",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\Rider2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\Rider2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\Rider2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\Rider2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\Rider2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\Rider2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\Rider2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\Rider2026.1\options`,
		},
	},
	{
		module: "royal-ts",
		credentialFiles: []credentialFile{
			{`%APPDATA%\code4ward\initial.settings.json`, "docs.royalapps.com/r2021/scripting/objects/options/royalapplicationsetting.html: ProxyPassword"},
			{`%APPDATA%\code4ward\default.settings.json`, "docs.royalapps.com/r2021/scripting/objects/options/royalapplicationsetting.html: ProxyPassword"},
			{`%APPDATA%\code4ward\code4ward.RoyalTS.UserPreferences.config`, "royalapplications/docs src/r2021/royalts/reference/options.md: the older file of the same options"},
		},
	},
	{
		module: "rubymine",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\RubyMine2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\RubyMine2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\RubyMine2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\RubyMine2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\RubyMine2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\RubyMine2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\RubyMine2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\RubyMine2026.1\options`,
		},
	},
	{
		module: "rustdesk",
		credentialFiles: []credentialFile{
			{`%APPDATA%\RustDesk\config\RustDesk.toml`, "rustdesk/hbb_common src/config.rs:234, :239: the password and the key pair"},
			{`%APPDATA%\RustDesk\config\RustDesk2.toml`, "rustdesk/hbb_common src/config.rs:234, :239: the password and the key pair"},
			{`%APPDATA%\RustDesk\config\RustDesk_local.toml`, "rustdesk/hbb_common src/config.rs:234, :239: the password and the key pair"},
		},
	},
	{
		module: "rustrover",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\RustRover2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\RustRover2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\RustRover2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\RustRover2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\RustRover2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\RustRover2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\RustRover2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\RustRover2026.1\options`,
		},
	},
	{
		module: "rustup-cargo",
		credentialFiles: []credentialFile{
			{`~/.cargo/config.toml`, "rust-lang/cargo doc/book/src/reference/config.md: registry.token and http.proxy with a login"},
			{`~/.cargo/config`, "rust-lang/cargo doc/book/src/reference/config.md: registry.token and http.proxy with a login"},
			{`~/.cargo/credentials.toml`, "rust-lang/cargo doc/book/src/reference/config.md: token; cargo login writes the file"},
			{`~/.cargo/credentials`, "rust-lang/cargo doc/book/src/reference/config.md: token; cargo login writes the file"},
		},
		portableFiles: []portableFile{
			{`~/.rustup/settings.toml`, "rustup src/settings.rs lists every key of this file"},
		},
		namedFolders: []string{
			`~/.cargo`,
			`~/.rustup`,
		},
	},
	{
		module: "ryujinx",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Ryujinx\Config.json`, "kotx/Ryujinx src/Ryujinx/Utilities/Configuration/ConfigurationFileFormat.cs:440: MultiplayerLdnPassphrase"},
			{`%APPDATA%\Ryujinx\Config.json.bak`, "kotx/Ryujinx src/Ryujinx/Utilities/Configuration/ConfigurationFileFormat.cs:440: MultiplayerLdnPassphrase"},
			{`%APPDATA%\Ryujinx\system\prod.keys`, "kotx/Ryujinx src/Ryujinx.HLE/FileSystem/VirtualFileSystem.cs:240: the keys of a console"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Ryujinx\profiles\controller\example.json`, "Ryujinx ControllerInputViewModel.cs: the keys of a controller"},
		},
	},
	{
		module: "screenpresso",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Learnpulse\Screenpresso\settings.xml`, noSource},
		},
	},
	{
		module: "scribus",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Scribus\scribus150.rc`, "scribusproject/scribus scribus/prefsmanager.cpp:1925: PassOwner and PassUser"},
			{`%APPDATA%\Scribus\prefs150.xml`, "scribusproject/scribus scribus/prefsmanager.cpp:1925: PassOwner and PassUser"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Scribus\swatches\example.xml`, "Scribus documentation, colours: a colour palette"},
			{`%APPDATA%\Scribus\scripts\example.py`, "Scribus documentation, scripter: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\Scribus`,
		},
	},
	{
		module: "serato-dj",
		portableFiles: []portableFile{
			{`%USERPROFILE%\Music\_Serato_\Subcrates\example.crate`, "mixxxdj/mixxx seratofeature.cpp: a crate"},
		},
		namedFolders: []string{
			`%APPDATA%\Serato\Serato DJ Pro`,
			`%USERPROFILE%\Music\_Serato_`,
		},
	},
	{
		module: "sharex",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\Documents\ShareX\ApplicationConfig.json`, "ShareX/ShareX ShareX/ApplicationConfig.cs:169, ShareX.HelpersLib/ProxyInfo.cs:37: the proxy password"},
			{`%USERPROFILE%\Documents\ShareX\HotkeysConfig.json`, "ShareX/ShareX ShareX/TaskSettings.cs:498, ShareX.Tools/Tools/AnalyzeImage/AIOptions.cs: OpenAIAPIKey"},
			{`%USERPROFILE%\Documents\ShareX\UploadersConfig.json`, "ShareX/ShareX ShareX.UploadersLib/UploadersConfig.cs:45: the tokens of each service"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\ShareX`,
		},
	},
	{
		module: "shotcut",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Meltytech\Shotcut\coproducer`, "apiKey"}, "mltframework/shotcut src/settings.cpp:2196: coproducer/apiKey"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut`, "recent"}, "mltframework/shotcut src/settings.cpp:125: the recent files and addresses of older versions"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut`, "openPath"}, "mltframework/shotcut src/settings.cpp:213: the folder that a person opened last"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut`, "savePath"}, "mltframework/shotcut src/settings.cpp:231: the folder that a person saved to last"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut`, "projectsFolder"}, "mltframework/shotcut src/settings.cpp:1801: the folder that a person chose for a new project"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut`, "lastBackupDateTimeMap"}, "mltframework/shotcut src/settings.cpp:2245: the paths of the projects"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut\encode`, "path"}, "mltframework/shotcut src/settings.cpp:505: the folder of the last export"},
			{registryValue{`HKCU\Software\Meltytech\Shotcut\files`, "currentDir"}, "mltframework/shotcut src/settings.cpp:537: the last folder of the file list"},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\Meltytech\Shotcut\presets\example\Example`, "Shotcut documentation, presets: the values of one filter"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Meltytech\Shotcut`, "theme"}, "mltframework/shotcut src/settings.cpp: the chosen theme"},
		},
	},
	{
		module: "sigma-file-manager",
		credentialFiles: []credentialFile{
			{`%APPDATA%\com.sigma-file-manager.app\user-data\user-extensions.json`, "aleksey-hoffman/sigma-file-manager v2.3.0 src/modules/extensions/api/create-storage-api.ts: the values that an extension keeps"},
			{`%APPDATA%\com.sigma-file-manager.app\user-data\extensions.json`, "aleksey-hoffman/sigma-file-manager v2.3.0 src-shared/user-storage-files.json: the earlier name of user-extensions.json"},
			{`%APPDATA%\com.sigma-file-manager.app\user-data\user-extensions.json.backup`, "aleksey-hoffman/sigma-file-manager v2.3.0 src-tauri/src/startup_storage_bootstrap.rs: the copy of each file that loads"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\com.sigma-file-manager.app\user-data\user-settings.json`, "aleksey-hoffman/sigma-file-manager v2.3.0 src/types/user-settings.ts: the options, with no field for a login"},
			{`%APPDATA%\com.sigma-file-manager.app\user-data\user-workspaces.json`, "aleksey-hoffman/sigma-file-manager v2.3.0 src/types/workspaces.ts: the names, tabs and actions of the workspaces"},
			{`%APPDATA%\Sigma file manager\app storage\settings.json`, "aleksey-hoffman/sigma-file-manager v1.7.0 src/store.js: the options of version 1"},
			{`%APPDATA%\Sigma file manager\app storage\notes.json`, "aleksey-hoffman/sigma-file-manager v1.7.0 src/store.js: the notes of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\com.sigma-file-manager.app\user-data`,
			`%APPDATA%\Sigma file manager\app storage`,
		},
	},
	{
		module: "smplayer",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.smplayer\smplayer.ini`, "smplayer-dev/smplayer src/preferences.cpp:1145, src/findsubtitles/findsubtitlesconfigdialog.cpp:41: the proxy password and the login of the subtitle service"},
			{`%USERPROFILE%\.smplayer\playlist.ini`, "smplayer-dev/smplayer src/basegui.cpp: the last list, with addresses that can hold a login"},
			{`%USERPROFILE%\.smplayer\favorites.m3u8`, "smplayer-dev/smplayer src/basegui.cpp:458, :471, :488: addresses with logins"},
			{`%USERPROFILE%\.smplayer\radio.m3u8`, "smplayer-dev/smplayer src/basegui.cpp:458, :471, :488: addresses with logins"},
			{`%USERPROFILE%\.smplayer\tv.m3u8`, "smplayer-dev/smplayer src/basegui.cpp:458, :471, :488: addresses with logins"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.smplayer\hdpi.ini`, "SMPlayer src/hdpisupport.cpp writes the scale factor of the screen"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.smplayer`,
		},
	},
	{
		module: "snipaste",
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\Packages\45479liulios.17062D84F7C46_p7pnf6hceqser\LocalState\config.ini`, "moonfruit/macOSenv preferences/snipaste/config.ini: the options, the shortcuts and the commands of the person"},
		},
	},
	{
		module: "sqlitestudio",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\SalSoft\SQLiteStudio\settings3`, "SQLiteStudio 3.4.21 sqlitestudio/main.cpp:128; coreSQLiteStudio/services/impl/configimpl.cpp:162, :606: the settings database also holds connection options"},
			{`~/.config/SalSoft/SQLiteStudio/settings3`, "SQLiteStudio 3.4.21 sqlitestudio/main.cpp:128; coreSQLiteStudio/services/impl/configimpl.cpp:162, :606: the native Linux settings database also holds connection options"},
			{`%APPDATA%\SQLiteStudio\settings3`, "pawelsalawa/sqlitestudio Plugins/DbSqliteCipher/dbsqlitecipher.cpp:28, SQLiteStudio3/coreSQLiteStudio/services/impl/configimpl.cpp:23: the key of an encrypted database"},
			{`%USERPROFILE%\.config\SQLiteStudio\settings3`, "pawelsalawa/sqlitestudio Plugins/DbSqliteCipher/dbsqlitecipher.cpp:28, SQLiteStudio3/coreSQLiteStudio/services/impl/configimpl.cpp:23: the key of an encrypted database"},
		},
	},
	{
		module: "ssh-config",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.ssh\id_ed25519`, "OpenSSH manual, ssh-keygen: a private key"},
			{`%USERPROFILE%\.ssh\example.pem`, "OpenSSH manual, ssh-keygen: a private key in PEM form"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.ssh\config`, "OpenSSH manual, ssh_config: the hosts and the options; it has no option for a password"},
		},
	},
	{
		module: "ssms",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Microsoft\SQL Server Management Studio\RegSrvr.xml`, "devchristian1337/quervio crates/quervio-core/src/ssms.rs:4, :59: the saved password of a registered server"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\RegSrvr17.xml`, "devchristian1337/quervio crates/quervio-core/src/ssms.rs:4, :59: the saved password of a registered server"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\18.0\UserSettings.xml`, "HermesSilva/C-Otter src/db/connection_import.hpp:16: SSMS 18 and 19 keep the encrypted password in this file; later versions keep it in the Windows Credential Manager"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\19.0\UserSettings.xml`, "HermesSilva/C-Otter src/db/connection_import.hpp:16: SSMS 18 and 19 keep the encrypted password in this file; later versions keep it in the Windows Credential Manager"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\20.0\UserSettings.xml`, "HermesSilva/C-Otter src/db/connection_import.hpp:16: the servers and logins that a person typed"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\21.0\UserSettings.xml`, "HermesSilva/C-Otter src/db/connection_import.hpp:16: the servers and logins that a person typed"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\20.0\SqlStudio.bin`, "0x727/MetasploitModules_0x727 post/windows/gather/credentials/ssms.rb:76: the saved passwords"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Microsoft\SQL Server Management Studio\19.0\NewSettings.vssettings`, "Microsoft Learn, SSMS environment settings: an exported settings file"},
			{`%APPDATA%\Microsoft\SQL Server Management Studio\21.0\NewSettings.vssettings`, "Microsoft Learn, SSMS environment settings: an exported settings file"},
		},
	},
	{
		module: "staxrip",
		portableFiles: []portableFile{
			{`%APPDATA%\StaxRip\Settings.dat`, "staxrip/staxrip GlobalClass.vb: the program settings"},
		},
		namedFolders: []string{
			`%APPDATA%\StaxRip`,
		},
	},
	{
		module: "stream-deck",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Elgato\StreamDeck\ProfilesV3\EXAMPLE.sdProfile\manifest.json`, "docs.elgato.com/streamdeck/sdk/guides/settings: the options of an action are plain text in the profile"},
			{`%APPDATA%\Elgato\StreamDeck\BackupV3\example.streamDeckProfilesBackup`, "docs.elgato.com/streamdeck/sdk/guides/settings: the options of an action are plain text in the profile"},
			{`%APPDATA%\Elgato\StreamDeck\Backup\example.streamDeckProfilesBackup`, "docs.elgato.com/streamdeck/sdk/guides/settings: the options of an action are plain text in the profile"},
		},
	},
	{
		module: "studio-one",
		portableFiles: []portableFile{
			{`%APPDATA%\PreSonus\Studio One 7\MusicDevices.settings`, "shaggychunxx-ui/Studio-One tools/install_s1_controller.py: the keyboards and the controllers"},
			{`%APPDATA%\PreSonus\Studio One 7\Key Commands\example.keyscheme`, "pajdarova/FenderStudioProMCP keyscheme.py: the shortcuts"},
			{`%APPDATA%\PreSonus\Studio One 7\User Devices\Example\example.device`, "torigood/studio-one-ai-bridge: the description of an own controller"},
			{`%APPDATA%\PreSonus\Studio One 7\User Devices\Example\example.surface.xml`, "torigood/studio-one-ai-bridge: the layout of an own controller"},
		},
		namedFolders: []string{
			`%APPDATA%\PreSonus\Studio One 7`,
			`%APPDATA%\PreSonus\Studio One 7\User Devices\Example`,
		},
	},
	{
		module: "sublime-text",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Sublime Text\Packages\User\sftp_servers\example`, "platinhom/platinhom.github.com _posts/2015-07-24-sublime-sftp.md: user and password of each server"},
			{`%APPDATA%\Sublime Text\Packages\User\SFTP.sublime-settings`, "cj/sublime SFTP/SFTP.py: the options of the package"},
			{`%APPDATA%\Sublime Text\Packages\User\Package Control.sublime-settings`, "wbond/package_control Package Control.sublime-settings:139, :161: http_proxy and proxy_password"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Sublime Text\Packages\User\Preferences.sublime-settings`, "Sublime Text documentation, settings lists the editor settings of this file"},
			{`%APPDATA%\Sublime Text\Packages\User\Default (Windows).sublime-keymap`, "Sublime Text documentation, key bindings: an entry is keys, command, args and context"},
		},
		namedFolders: []string{
			`%APPDATA%\Sublime Text\Packages\User`,
		},
	},
	{
		module: "substance-painter",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Adobe\Adobe Substance 3D Painter\plugins\example`, "settings"}, "AllegorithmicSAS/painter-plugin-photoshop-export ConfigurePanel.qml:23: a plug-in keeps its options with alg.settings"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\Documents\Adobe\Adobe Substance 3D Painter\assets\materials\example.sbsar`, "Substance 3D Painter documentation, user assets: a material"},
		},
		namedFolders: []string{
			`%USERPROFILE%\Documents\Adobe\Adobe Substance 3D Painter`,
		},
	},
	{
		module: "sumatra-pdf",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\SumatraPDF\SumatraPDF-settings.txt`, "sumatrapdfreader/sumatrapdf cmd/gen-settings.ts:1269, :2907: DefaultPasswords and DecryptionKey"},
		},
	},
	{
		module: "sunshine",
		credentialFiles: []credentialFile{
			{`%ProgramFiles%\Sunshine\config\sunshine_state.json`, "LizardByte/Sunshine src/httpcommon.cpp: the login of the web page"},
			{`%ProgramFiles%\Sunshine\config\credentials\cakey.pem`, "LizardByte/Sunshine docs/configuration.md, pkey: the private key"},
		},
		portableFiles: []portableFile{
			{`%ProgramFiles%\Sunshine\config\sunshine.conf`, "LizardByte/Sunshine docs/configuration.md: the options"},
			{`%ProgramFiles%\Sunshine\config\apps.json`, "LizardByte/Sunshine docs/app_examples.md: the apps and their commands"},
		},
	},
	{
		module: "syncbackfree",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\2BrightSparks\SyncBackFree\example.ini`, noSource},
		},
	},
	{
		module: "syncthing",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Syncthing\config.xml`, "syncthing/syncthing lib/config/guiconfiguration.go:26, :30, lib/locations/locations.go:119: the password and the API key"},
			{`%APPDATA%\SyncTrayzor\config.xml`, "canton7/SyncTrayzor src/SyncTrayzor/Services/Config/Configuration.cs:37: typed variables of the program"},
		},
	},
	{
		module: "tableplus",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\TablePlus\TablePlus`, "Example"}, noSource},
		},
		namedKeys: []string{
			`HKCU\Software\TablePlus\TablePlus`,
		},
	},
	{
		module: "terraform",
		credentialFiles: []credentialFile{
			{`%APPDATA%\terraform.rc`, "hashicorp/terraform internal/command/cliconfig/credentials.go:34, config_windows.go:28: token"},
			{`%APPDATA%\terraform.d\credentials.tfrc.json`, "hashicorp/terraform internal/command/cliconfig/credentials.go:34, config_windows.go:28: token"},
		},
	},
	{
		module: "thunderbird",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Thunderbird\Profiles\example.default-release\logins.json`, "Mozilla Support, profiles in Thunderbird: the saved logins"},
			{`%APPDATA%\Thunderbird\Profiles\example.default-release\key4.db`, "Mozilla Support, profiles in Thunderbird: the key of the saved logins"},
			{`%APPDATA%\Thunderbird\Profiles\example.default-release\prefs.js`, "Thunderbird calendar documentation: calendar.registry.<id>.uri, also a secret address"},
			{`%APPDATA%\Thunderbird\Profiles\example.default-release\user.js`, "it takes each option of prefs.js"},
		},
	},
	{
		module: "tigervnc",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\TigerVNC\vncviewer`, "Password"}, noSource},
			{registryValue{`HKCU\Software\TigerVNC\vncviewer\history`, "0"}, "TigerVNC/tigervnc vncviewer/parameters.cxx:523: the servers that a person typed"},
			{registryValue{`HKCU\Software\TigerVNC\vncviewer`, "ServerName"}, "TigerVNC/tigervnc vncviewer/parameters.cxx:564: the server that a person typed last"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\TigerVNC\vncviewer`, "FullScreen"}, "TigerVNC/tigervnc vncviewer/parameters.cxx: the full screen"},
		},
	},
	{
		module: "tixati",
		credentialFiles: []credentialFile{
			{`%APPDATA%\tixati\settings.dat`, noSource},
			{`%APPDATA%\tixati\channels.dat`, noSource},
		},
	},
	{
		module: "tmux",
		portableFiles: []portableFile{
			{`~/.tmux.conf`, "tmux/tmux tmux.1, files: the options that a person writes"},
			{`~/.config/tmux/tmux.conf`, "tmux/tmux tmux.1, files: the options that a person writes"},
		},
	},
	{
		module: "totalcommander",
		credentialFiles: []credentialFile{
			{`%APPDATA%\GHISLER\wincmd.ini`, "ghisler.ch/wiki, wincmd.ini: the section Command line history"},
			{`%APPDATA%\GHISLER\wcx_ftp.ini`, "ghisler.ch/wiki, wcx_ftp.ini: the passwords of the FTP connections"},
		},
	},
	{
		module: "treesize-free",
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\JAM Software\TreeSize Free`, "example"}, noSource},
		},
	},
	{
		module: "unity-hub",
		credentialFiles: []credentialFile{
			{`%APPDATA%\UnityHub\accessToken.json`, noSource},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Unity Technologies\Unity Editor 5.x`, "kharma.sessionid_h1234567890"}, "Unity-Technologies/UnityCsReference@2022.3 Editor/Mono/AssetStore/AssetStoreClient.cs:469"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\UnityHub\languageConfig.json`, "Unity Hub documentation, language: the chosen language"},
		},
	},
	{
		module: "vagrant",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.vagrant.d\plugins.json`, "hashicorp/vagrant lib/vagrant/plugin/state_file.rb:45, :57: the address of a plug-in source, also with a login"},
			{`%USERPROFILE%\.vagrant.d\insecure_private_key`, "hashicorp/vagrant lib/vagrant/plugin/state_file.rb:45, :57: the address of a plug-in source, also with a login"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.vagrant.d\aliases`, "Vagrant documentation, aliases: the short commands of the person"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.vagrant.d`,
		},
	},
	{
		module: "veracrypt",
		credentialFiles: []credentialFile{
			{`%APPDATA%\VeraCrypt\Favorite Volumes.xml`, "veracrypt/VeraCrypt src/Mount/Favorites.cpp:920: pim"},
			{`%APPDATA%\VeraCrypt\Default Keyfiles.xml`, "veracrypt/VeraCrypt src/Common/Dlgcode.h:75: the paths of the key files, which open a volume"},
			{`%APPDATA%\VeraCrypt\History.xml`, "veracrypt/VeraCrypt src/Common/Dlgcode.h:76: the paths of the volumes"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\VeraCrypt\Configuration.xml`, "veracrypt/VeraCrypt src/Mount/Mount.c: the options, without a login"},
		},
	},
	{
		module: "virtualbox",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.VirtualBox\VirtualBox.xml`, "VirtualBox/virtualbox src/VBox/Main/xml/Settings.cpp:2492, :2838: the proxy address with its login"},
		},
	},
	{
		module: "virtualdj",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\VirtualDJ\settings.xml`, "virtualdj.com/manuals/virtualdj/appendix/optionslist.html: internetProxyPassword"},
			{`%LOCALAPPDATA%\VirtualDJ\licence.dat`, noSource},
		},
		portableFiles: []portableFile{
			{`%LOCALAPPDATA%\VirtualDJ\Mappers\example.xml`, "VirtualDJ manual, mappers: the keys of a controller"},
		},
		namedKeys: []string{`HKCU\Software\VirtualDJ`},
	},
	{
		module: "vlc",
		credentialFiles: []credentialFile{
			{`%APPDATA%\vlc\vlcrc`, "videolan/vlc modules/access/ftp.c:90, modules/access/dsm/access.c:84: ftp-pwd and smb-pwd"},
			{`%APPDATA%\vlc\vlc-qt-interface.ini`, "videolan/vlc modules/gui/qt/dialogs/sout/profile_selector.cpp:91: stream profiles, and the recent addresses"},
		},
	},
	{
		module: "vmware-workstation",
		credentialFiles: []credentialFile{
			{`%APPDATA%\VMware\preferences.ini`, noSource},
			{`%APPDATA%\VMware\preferences-private.ini`, "xmcyber.com, passwords in VMware products: the keys of encrypted machines"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\VMware\inventory.vmls`, "VMware support, inventory.vmls: the list of the machines"},
		},
	},
	{
		module: "wave-link",
		credentialFiles: []credentialFile{
			{`%LOCALAPPDATA%\Packages\Elgato.WaveLink_g54w8ztgkx496\LocalState\Settings.json`, "help.elgato.com article 50514969952401: the password of OBS Studio, and each backup is a full copy"},
			{`%LOCALAPPDATA%\Packages\Elgato.WaveLink_g54w8ztgkx496\LocalState\Backup\example.json`, "help.elgato.com article 50514969952401: the password of OBS Studio, and each backup is a full copy"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Elgato\WaveLink\MixerConfiguration.json`, "Elgato help, Wave Link: the channels and the levels; the versions that use this folder are older than the link to OBS Studio"},
			{`%APPDATA%\Elgato\WaveLink\AppRoutingInfo.json`, "Elgato help, Wave Link: which program plays on which channel; the versions that use this folder are older than the link to OBS Studio"},
		},
		namedFolders: []string{
			`%APPDATA%\Elgato\WaveLink`,
		},
	},
	{
		module: "waveform",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Tracktion\Waveform\Waveform.settings`, noSource},
			{`%APPDATA%\Tracktion\Waveform\example.lic`, noSource},
		},
		namedFolders: []string{
			`%APPDATA%\Tracktion\Waveform`,
		},
	},
	{
		module: "webstorm",
		credentialFiles: []credentialFile{
			{`%APPDATA%\JetBrains\WebStorm2026.1\options\proxy.settings.pwd`, "JetBrains/intellij-community platform/platform-api/src/com/intellij/util/net/HttpConfigurable.java:60"},
			{`%APPDATA%\JetBrains\WebStorm2026.1\options\security.xml`, "JetBrains/intellij-community@145 platform/platform-impl/src/com/intellij/ide/passwordSafe/impl/providers/masterKey/PasswordDatabase.java:38: the passwords of versions before 2016.2"},
			{`%APPDATA%\JetBrains\WebStorm2026.1\options\github.xml`, noSource},
			{`%APPDATA%\JetBrains\WebStorm2026.1\options\llm.mcpServers.xml`, "PrismorSec/prismor prismor/runtime/inventory/collectors/mcp_files.py:51: env and headers of a server"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\JetBrains\WebStorm2026.1\options\editor.xml`, "JetBrains intellij-community EditorSettingsExternalizable: editor behaviour"},
			{`%APPDATA%\JetBrains\WebStorm2026.1\options\windows\keymap.xml`, "JetBrains intellij-community KeymapManagerImpl: the chosen keymap, in the folder of the system"},
			{`%APPDATA%\JetBrains\WebStorm2026.1\keymaps\example.xml`, "JetBrains intellij-community KeymapManagerImpl: a keymap of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\JetBrains\WebStorm2026.1\options`,
		},
	},
	{
		module: "weechat",
		credentialFiles: []credentialFile{
			{`~/.config/weechat/weechat.conf`, "weechat/weechat src/core/core-config.c:5396: the proxy password"},
			{`~/.config/weechat/irc.conf`, "weechat/weechat src/plugins/irc/irc-config.h:10: sasl_password and password"},
			{`~/.config/weechat/plugins.conf`, "weechat/weechat src/plugins/plugin-config.h:10: a script writes what it likes there"},
			{`~/.config/weechat/sec.conf`, "weechat/weechat src/core/core-secure-config.c:7"},
			{`~/.config/weechat/relay.conf`, "weechat/weechat src/plugins/relay/relay-config.c:1876, relay-config.h:12: network.password"},
			{`~/.weechat/weechat.conf`, "weechat/weechat src/core/core-config.c:5396: the proxy password"},
			{`~/.weechat/irc.conf`, "weechat/weechat src/plugins/irc/irc-config.h:10: sasl_password and password"},
			{`~/.weechat/plugins.conf`, "weechat/weechat src/plugins/plugin-config.h:10: a script writes what it likes there"},
			{`~/.weechat/sec.conf`, "weechat/weechat src/core/core-secure-config.c:7"},
			{`~/.local/share/weechat/python/example.py`, "weechat/weechat src/plugins/plugin-config.h: the scripts that people install"},
			{`~/.local/share/weechat/perl/example.pl`, "weechat/weechat src/plugins/plugin-config.h: the scripts that people install"},
		},
		portableFiles: []portableFile{
			{`~/.config/weechat/buflist.conf`, "WeeChat src/plugins/buflist/buflist-config.c lists every option of this file"},
			{`~/.config/weechat/fset.conf`, "WeeChat src/plugins/fset/fset-config.c lists every option of this file"},
			{`~/.config/weechat/logger.conf`, "WeeChat src/plugins/logger/logger-config.c lists every option of this file"},
		},
		namedFolders: []string{
			`~/.config/weechat`,
			`~/.weechat`,
			`~/.local/share/weechat/python`,
			`~/.local/share/weechat/perl`,
		},
	},
	{
		module: "wezterm",
		credentialFiles: []credentialFile{
			{`~/.config/wezterm/example/.git/config`, "git-scm.com/docs/git-clone: the address of a repository, also one with a token"},
		},
		portableFiles: []portableFile{
			{`~/.wezterm.lua`, "wezterm/wezterm docs/config/files.md: the options that a person writes"},
			{`~/.config/wezterm/wezterm.lua`, "wezterm/wezterm docs/config/files.md: the options that a person writes"},
			{`~/.config/wezterm/colors/example.toml`, "wezterm/wezterm docs/config/appearance.md: a colour scheme"},
		},
		namedFolders: []string{
			`~/.config/wezterm`,
		},
	},
	{
		module: "winamp",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Winamp\winamp.ini`, "alexfreud/winamp Src/Winamp/Config.cpp:200: the proxy with its login"},
			{`%APPDATA%\Winamp\studio.xnf`, "alexfreud/winamp Src/Wasabi/Lib/application.mi: the options of the components"},
			{`%APPDATA%\Winamp\winamp.bm8`, "alexfreud/winamp Src/Winamp/Config.cpp:986: the bookmarked addresses, also one with a login"},
			{`%APPDATA%\Winamp\Plugins\example.ini`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Winamp\winamp.q1`, "Webamp packages/winamp-eqf/README.md: the equaliser format is names and ten band levels"},
		},
		namedFolders: []string{
			`%APPDATA%\Winamp`,
			`%APPDATA%\Winamp\Plugins`,
		},
	},
	{
		module: "windsurf",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.codeium\windsurf\mcp_config.json`, "tomtom-international/tomtom-maps-mcp docs/windsurf-setup.md: env of a server takes keys"},
			{`%USERPROFILE%\.codeium\windsurf\installation_id`, noSource},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Windsurf\User\keybindings.json`, "VS Code documentation, keybindings: an entry is key, command, when and args"},
			{`%USERPROFILE%\.codeium\windsurf\memories\global_rules.md`, "Windsurf documentation, memories and rules: rules that a person writes for the assistant"},
		},
		namedFolders: []string{
			`%APPDATA%\Windsurf\User`,
			`%USERPROFILE%\.codeium\windsurf`,
			`%USERPROFILE%\.codeium\windsurf\memories`,
		},
	},
	{
		module: "winrar",
		credentialFiles: []credentialFile{
			{`%APPDATA%\WinRAR\rarreg.key`, "bitcookies/winrar-keygen README.md:24: the licence file"},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\WinRAR\Passwords`, "Data"}, "Nissen96/nc3-challs-2024 forensics/rudolf_er_ren: the saved passwords"},
			{registryValue{`HKCU\Software\WinRAR\Profiles\0`, "PasswordData"}, "farag2/Utilities Apps/WinRAR/WinRAR.ini:96"},
			{registryValue{`HKCU\Software\WinRAR\Profiles\1`, "PasswordWide"}, "tarokeitaro/Yamaha_PSR-SX Settings.reg"},
			{registryValue{`HKCU\Software\WinRAR\General`, "LastFolder"}, "public WinRAR settings export: the folder that a person opened last"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\WinRAR\Themes\Example\theme.ini`, "RARLAB, WinRAR themes: a theme is icons and their list"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\WinRAR\General`, "Sound"}, "public WinRAR settings export: one switch"},
			{registryValue{`HKCU\Software\WinRAR\Profiles\0`, "VolumeSize"}, "public WinRAR settings export: the size of one volume"},
			{registryValue{`HKCU\Software\WinRAR\Profiles\1`, "Name"}, "public WinRAR settings export: the title of the profile"},
		},
		namedFolders: []string{
			`%APPDATA%\WinRAR`,
		},
	},
	{
		module: "winscp",
		credentialFiles: []credentialFile{
			{`%APPDATA%\WinSCP.ini`, "winscp/winscp source/core/SessionData.cpp:726, :1844: Password"},
		},
	},
	{
		module: "wireguard",
		credentialFiles: []credentialFile{
			{`%APPDATA%\WireGuard\invented.conf`, "WireGuard/wireguard-windows conf/parser.go:253: PrivateKey"},
			{`%ProgramFiles%\WireGuard\Data\Configurations\invented.conf.dpapi`, "WireGuard/wireguard-windows conf/parser.go:253: PrivateKey"},
		},
	},
	{
		module: "wireshark",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Wireshark\preferences`, "wireshark/wireshark epan/dissectors/packet-tls.c:5350: the key file and older key lists"},
			{`%APPDATA%\Wireshark\80211_keys`, "wireshark/wireshark epan/dissectors/packet-ieee80211.c:65570"},
			{`%APPDATA%\Wireshark\snmp_users`, "wireshark/wireshark epan/dissectors/packet-snmp.c:4225"},
			{`%APPDATA%\Wireshark\srtcp_keys`, "wireshark/wireshark epan/dissectors/packet-rtcp.c:9978"},
			{`%APPDATA%\Wireshark\ntlmssp_creds`, "wireshark/wireshark epan/dissectors/packet-ntlmssp.c:305, :562"},
			{`%APPDATA%\Wireshark\custom_dof_secmode_list`, "wireshark/wireshark epan/dissectors/packet-dof.c:11137, :11153, :11169"},
			{`%APPDATA%\Wireshark\custom_dof_seckey_list`, "wireshark/wireshark epan/dissectors/packet-dof.c:11137, :11153, :11169"},
			{`%APPDATA%\Wireshark\custom_dof_identsecret_list`, "wireshark/wireshark epan/dissectors/packet-dof.c:11137, :11153, :11169"},
			{`%APPDATA%\Wireshark\gtp_pdcp_lte_keys2`, "wireshark/wireshark epan/dissectors/packet-pdcp-lte.c:176"},
			{`%APPDATA%\Wireshark\gtp_pdcp_nr_keys2`, "wireshark/wireshark epan/dissectors/packet-pdcp-nr.c:165"},
			{`%APPDATA%\Wireshark\RTPS PSK Keys`, "wireshark/wireshark epan/dissectors/packet-rtps.c:23117"},
			{`%APPDATA%\Wireshark\profiles\Example\preferences`, "wireshark/wireshark epan/dissectors/packet-tls.c:5350: the key file and older key lists"},
			{`%APPDATA%\Wireshark\profiles\Example\80211_keys`, "wireshark/wireshark epan/dissectors/packet-ieee80211.c:65570"},
			{`%APPDATA%\Wireshark\profiles\Example\snmp_users`, "wireshark/wireshark epan/dissectors/packet-snmp.c:4225"},
			{`%APPDATA%\Wireshark\profiles\Example\esp_sa`, "wireshark/wireshark epan/dissectors/packet-ipsec.c:2978"},
			{`%APPDATA%\Wireshark\profiles\Example\rsa_keys`, "wireshark/wireshark epan/secrets.c:699"},
			{`%APPDATA%\Wireshark\profiles\Example\wg_keys`, "wireshark/wireshark epan/dissectors/packet-wireguard.c:1908"},
			{`%APPDATA%\Wireshark\profiles\Example\authorization_users_sip`, "wireshark/wireshark epan/dissectors/packet-sip.c:7832"},
			{`%APPDATA%\Wireshark\profiles\Example\collectd`, "wireshark/wireshark epan/dissectors/packet-collectd.c:217, :232: the password of a user"},
			{`%APPDATA%\Wireshark\profiles\Example\smb2_seskey_list`, "wireshark/wireshark epan/dissectors/packet-smb2.c:17372"},
			{`%APPDATA%\Wireshark\profiles\Example\oscore_contexts`, "wireshark/wireshark epan/dissectors/packet-oscore.c:794"},
			{`%APPDATA%\Wireshark\profiles\Example\srtcp_keys`, "wireshark/wireshark epan/dissectors/packet-rtcp.c:9978"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Wireshark\colorfilters`, "Wireshark doc/wsug_src/wsug_files.adoc: names, filters and colours"},
			{`%APPDATA%\Wireshark\dfilters`, "Wireshark doc/wsug_src/wsug_files.adoc: names and display filters"},
			{`%APPDATA%\Wireshark\hosts`, "Wireshark doc/wsug_src/wsug_files.adoc: addresses and host names"},
		},
		namedFolders: []string{
			`%APPDATA%\Wireshark`,
			`%APPDATA%\Wireshark\profiles\Example`,
		},
	},
	{
		module: "wiztree",
		credentialFiles: []credentialFile{
			{`%APPDATA%\WizTree3\WizTree3.ini`, "diskanalyzer.com/whats-new 3.11: the supporter code"},
		},
	},
	{
		module: "wps-office",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Kingsoft\office6\example\example.ini`, noSource},
		},
		credentialValues: []credentialValue{
			{registryValue{`HKCU\Software\Kingsoft\Office\6.0\Example`, "Example"}, noSource},
		},
	},
	{
		module: "xnviewmp",
		credentialFiles: []credentialFile{
			{`%APPDATA%\XnViewMP\xnview.ini`, "newsgroup.xnview.com/viewtopic.php?p=206034: [Registration] with LicenseName and LicenseCode"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\XnViewMP\default.keys`, "XnView MP documentation, shortcuts: the shortcuts"},
			{`%APPDATA%\XnViewMP\default.bar`, "XnView MP documentation, toolbar: the buttons of the toolbar"},
		},
	},
	{
		module: "xtreme-download-manager",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.xdm-app-data\settings.dat`, "SupananWC/XDM app/XDM/XDM.Core/Config.cs: the saved logins and the proxy in settings.dat"},
		},
	},
	{
		module: "xyplorer",
		credentialFiles: []credentialFile{
			{`%APPDATA%\XYplorer\XYplorer.ini`, "xyplorer.com/xyfc/viewtopic.php?p=219734: the licence"},
			{`%APPDATA%\XYplorer\Example.ini`, "xyplorer.com/xyfc/viewtopic.php?p=230440: a configuration that a person saves is a copy of XYplorer.ini"},
			{`%APPDATA%\XYplorer\AutoBackup\XYplorer.ini`, "xyplorer.com/xyfc/viewtopic.php?p=219734: the licence"},
			{`%APPDATA%\XYplorer\pv.dat`, "violet7pan/XYplorer_Help XYplorer-Backup_Restore.md: the permanent variables of scripts"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\XYplorer\Catalogs\example.dat`, "XYplorer help, catalog: the favourite places"},
			{`%APPDATA%\XYplorer\Panes\1\pane.ini`, "XYplorer help, dual pane: the tabs of one pane"},
			{`%APPDATA%\XYplorer\Scripts\example.xys`, "XYplorer help, scripting: a script of the person"},
		},
		namedFolders: []string{
			`%APPDATA%\XYplorer`,
		},
	},
	{
		module: "yarn",
		credentialFiles: []credentialFile{
			{`~/.yarnrc`, "yarnpkg/yarn src/registries/npm-registry.js:364, :377: _authToken and _password"},
			{`~/.yarnrc.yml`, "yarnpkg/yarn src/registries/npm-registry.js:364, :377: _authToken and _password"},
		},
	},
	{
		module: "yasb",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.config\yasb\config.yaml`, "amnweb/yasb docs/Getting-Started.md:30: options of a widget with keys"},
			{`%USERPROFILE%\.config\yasb\.env`, "amnweb/yasb docs/Cloud.md:93: tokens"},
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.config\yasb\styles.css`, "public YASB themes: this file is a CSS style sheet"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.config\yasb`,
		},
	},
	{
		module: "yazi",
		portableFiles: []portableFile{
			{`%APPDATA%\yazi\config\yazi.toml`, "yazi-rs/yazi-rs.github.io docs/configuration/overview.md: the options"},
			{`%APPDATA%\yazi\config\keymap.toml`, "yazi-rs/yazi-rs.github.io docs/configuration/overview.md: the shortcuts"},
			{`%APPDATA%\yazi\config\theme.toml`, "yazi-rs/yazi-rs.github.io docs/configuration/overview.md: the colours"},
			{`%APPDATA%\yazi\config\init.lua`, "yazi-rs/yazi-rs.github.io docs/plugins/overview.md: the start script of the person"},
		},
	},
	{
		module: "yt-dlp",
		credentialFiles: []credentialFile{
			{`%APPDATA%\yt-dlp\config`, "yt-dlp/yt-dlp README.md:918, :927, :1197: --username, --password and the places of the file"},
			{`%APPDATA%\yt-dlp.conf`, "yt-dlp/yt-dlp README.md:918, :927, :1197: --username, --password and the places of the file"},
			{`~/yt-dlp.conf`, "yt-dlp/yt-dlp README.md:918, :927, :1197: --username, --password and the places of the file"},
			{`~/.yt-dlp/config`, "yt-dlp/yt-dlp README.md:918, :927, :1197: --username, --password and the places of the file"},
		},
	},
	{
		module: "yubikey-manager",
		credentialFiles: []credentialFile{
			{`%USERPROFILE%\.local\share\ykman\oath_keys.json`, "Yubico/yubikey-manager crates/ykman-cli/src/oath.rs:429: the remembered passwords"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.local\share\ykman`,
		},
	},
	{
		module: "zed",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Zed\settings.json`, "zed-industries/zed docs/src/ai/mcp.md:62: env and headers of a server with keys"},
			{`%APPDATA%\Zed\tasks.json`, "zed-industries/zed crates/settings_content/src/settings_content.rs:452: env of a task takes typed values"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Zed\keymap.json`, "Zed docs/src/key-bindings.md: an entry is context and bindings"},
			{`%APPDATA%\Zed\themes\Example.json`, "Zed theme schema: names, styles and colours"},
			{`%APPDATA%\Zed\snippets\example.json`, "Zed docs/src/snippets.md: prefix, body and description"},
		},
		namedFolders: []string{
			`%APPDATA%\Zed`,
		},
	},
	{
		module: "zettlr",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Zettlr\config.json`, "Zettlr/Zettlr source/app/service-providers/config/get-config-template.ts:196: the API key of LanguageTool"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Zettlr\custom.css`, "Zettlr css provider: the style sheet that the person writes"},
		},
	},
	{
		module: "zotero",
		credentialFiles: []credentialFile{
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\logins-backup.json`, "mozilla-firefox/firefox toolkit/components/passwordmgr/storage-json.sys.mjs:120"},
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\logins.json`, "mozilla-firefox/firefox toolkit/components/passwordmgr/storage-json.sys.mjs:120"},
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\key4.db`, "mozilla-firefox/firefox toolkit/components/passwordmgr/storage-json.sys.mjs: the key of the saved logins"},
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\key4.db-journal`, "sqlite.org/tempfiles.html: the journal of the database with the key"},
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\prefs.js`, "windingwind/zotero-pdf-translate src/utils/secret.ts: secretObj, a plug-in keeps its keys there"},
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\prefs.js.bak`, "windingwind/zotero-pdf-translate src/utils/secret.ts: secretObj, in a copy that a person made"},
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\treePrefs.json`, "zotero/zotero itemTree.jsx: the columns of the item list"},
			{`%APPDATA%\Zotero\Zotero\Profiles\example.default\extensions\example@example.org.xpi`, "zotero.org/support/plugins: an installed plug-in"},
		},
		namedFolders: []string{
			`%APPDATA%\Zotero\Zotero\Profiles\example.default`,
		},
	},
}

// TestShippedModulesLeaveStoredCredentialsBehind catches a shipped module that
// copies the saved logins, the sign-in tokens or the private keys of its app
// into a capture. A person shares or uploads that capture as plain settings.
func TestShippedModulesLeaveStoredCredentialsBehind(t *testing.T) {
	for _, row := range shippedCredentialRows {
		t.Run(row.module, func(t *testing.T) {
			shipped := loadShippedApp(t, row.module)
			machine := t.TempDir()
			captured := captureInventedMachine(t, shipped, row, machine)

			for name, content := range captured {
				if strings.Contains(name, inventedCredential) {
					t.Errorf("file name %q holds a credential", name)
				}
				for _, place := range append(fileMarkers(inventedCredential, row.credentialPaths()), valueMarkers(inventedCredential, row.credentialRegistryValues())...) {
					if containsText(content, place) {
						t.Errorf("%s holds %q", name, place)
					}
				}
			}
			declared := moduleOnMachine(shipped, machine).Secrets
			for _, path := range row.credentialPaths() {
				if staysBehindUnnamed(shipped, path) {
					continue
				}
				if declared == nil || !CapturePathMatchesSecrets(pathOnMachine(path, machine), declared.Files) {
					t.Errorf("secrets.files does not name %s", path)
				}
			}

			settings := append(fileMarkers(portableSetting, row.portablePaths()), valueMarkers(portableSetting, row.portableRegistryValues())...)
			for _, setting := range settings {
				found := false
				for _, content := range captured {
					found = found || containsText(content, setting)
				}
				if !found {
					t.Errorf("the capture lost %q", setting)
				}
			}
			if len(settings) == 0 {
				for name := range captured {
					if strings.HasPrefix(name, "configs/") {
						t.Errorf("a module without portable settings captured %s", name)
					}
				}
			}
		})
	}
}

// staysBehindUnnamed reports whether path cannot travel although no module needs
// to name it: it is in a repository folder, or in a folder that travels by an
// allow list without it.
func staysBehindUnnamed(shipped *modules.Module, path string) bool {
	if InRepositoryDir(path) {
		return true
	}
	for _, file := range everyCapturedFile(shipped) {
		below, inside := strings.CutPrefix(strings.ToLower(path), strings.ToLower(file.Source)+`\`)
		if inside && len(file.IncludeGlobs) > 0 && !ConfigPathIncluded(below, file.IncludeGlobs) {
			return true
		}
	}
	return false
}

// TestShippedModulesNameTheFilesTheyTakeFromFreelyFilledFolders catches a
// module that copies a whole folder and lists the files that may not travel. An
// app update or an add-on puts a new credential file there under a name that no
// such list holds.
func TestShippedModulesNameTheFilesTheyTakeFromFreelyFilledFolders(t *testing.T) {
	for _, row := range shippedCredentialRows {
		for _, folder := range row.namedFolders {
			t.Run(row.module+"/"+folder, func(t *testing.T) {
				separator := `\`
				if strings.HasPrefix(folder, "~") {
					separator = "/"
				}
				unnamed := []string{
					folder + separator + "invented-name.json",
					folder + separator + "invented-name",
					folder + separator + "invented-folder" + separator + "invented-name.ini",
				}
				machine := t.TempDir()
				writeInventedFiles(t, machine, unnamedFile, unnamed)
				for name, content := range captureInventedMachine(t, loadShippedApp(t, row.module), row, machine) {
					for _, place := range fileMarkers(unnamedFile, unnamed) {
						if containsText(content, place) {
							t.Errorf("%s holds %q", name, place)
						}
					}
				}
			})
		}
	}
}

// TestShippedModulesNameTheValuesTheyTakeFromMixedKeys catches a module that
// exports a whole registry key although its sources name only some of the
// values. Nobody can say what the other values hold.
func TestShippedModulesNameTheValuesTheyTakeFromMixedKeys(t *testing.T) {
	for _, row := range shippedCredentialRows {
		for _, key := range row.namedKeys {
			t.Run(row.module+"/"+key, func(t *testing.T) {
				unnamed := []registryValue{{key, "invented-name"}, {key + `\invented-key`, "invented-name"}}
				row := row
				row.credentialValues = slices.Clone(row.credentialValues)
				for _, value := range unnamed {
					row.credentialValues = append(row.credentialValues, credentialValue{value, "a value that no source names"})
				}
				for name, content := range captureInventedMachine(t, loadShippedApp(t, row.module), row, t.TempDir()) {
					for _, place := range valueMarkers(inventedCredential, unnamed) {
						if containsText(content, place) {
							t.Errorf("%s holds %q", name, place)
						}
					}
				}
			})
		}
	}
}

// TestShippedCredentialRowsNameTheirSources catches a row that proves only what
// its author believed: a place that holds a login, or a harmless one, for which
// nothing says so.
func TestShippedCredentialRowsNameTheirSources(t *testing.T) {
	for _, row := range shippedCredentialRows {
		for _, file := range row.credentialFiles {
			if file.source == "" {
				t.Errorf("%s: %s has no source", row.module, file.path)
			}
		}
		for _, value := range row.credentialValues {
			if value.source == "" {
				t.Errorf("%s: %s %s has no source", row.module, value.key, value.name)
			}
		}
		for _, file := range row.portableFiles {
			if file.source == "" {
				t.Errorf("%s: %s has no source", row.module, file.path)
			}
		}
		for _, value := range row.portableValues {
			if value.source == "" {
				t.Errorf("%s: %s %s has no source", row.module, value.key, value.name)
			}
		}
	}
}

func (row shippedCredentialRow) credentialPaths() []string {
	var paths []string
	for _, file := range row.credentialFiles {
		paths = append(paths, file.path)
	}
	return paths
}

func (row shippedCredentialRow) credentialRegistryValues() []registryValue {
	var values []registryValue
	for _, value := range row.credentialValues {
		values = append(values, value.registryValue)
	}
	return values
}

func (row shippedCredentialRow) portablePaths() []string {
	var paths []string
	for _, file := range row.portableFiles {
		paths = append(paths, file.path)
	}
	return paths
}

func (row shippedCredentialRow) portableRegistryValues() []registryValue {
	var values []registryValue
	for _, value := range row.portableValues {
		values = append(values, value.registryValue)
	}
	return values
}

func loadShippedApp(t *testing.T, id string) *modules.Module {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "modules", "apps", id, "module.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := modules.ParseModuleJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	return shipped
}

// captureInventedMachine writes the files and registry values of row, captures
// them with the shipped module, and returns every file of the bundle by name.
//
// The files go through the production bundle writer. Registry collection runs
// only on Windows, so the same export also goes through the secret filter that
// collection uses there; on Windows the bundle holds the filtered export too.
func captureInventedMachine(t *testing.T, shipped *modules.Module, row shippedCredentialRow, machine string) map[string][]byte {
	t.Helper()
	if strings.ContainsAny(machine, "%$") {
		t.Fatalf("a capture would read a variable in the name of the invented machine: %s", machine)
	}
	writeInventedFiles(t, machine, inventedCredential, row.credentialPaths())
	writeInventedFiles(t, machine, portableSetting, row.portablePaths())

	previousExport := runRegistryExport
	t.Cleanup(func() { runRegistryExport = previousExport })
	runRegistryExport = func(key, destination string) error {
		export, found := inventedRegistryExport(key, row)
		if !found {
			return fmt.Errorf("key %s is absent", key)
		}
		return os.WriteFile(destination, export, 0o600)
	}

	work := t.TempDir()
	manifestPath := filepath.Join(work, "manifest.jsonc")
	if err := os.WriteFile(manifestPath, []byte(`{"version":1,"name":"credentials","apps":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	module := moduleOnMachine(shipped, machine)
	if module.Config != nil {
		// The engine takes a module with generations only as its loader read it.
		data, err := json.Marshal(module)
		if err != nil {
			t.Fatal(err)
		}
		if module, err = modules.ParseModuleJSON(data); err != nil {
			t.Fatal(err)
		}
	}
	captured := map[string][]byte{}
	capture := func(request CaptureBundleRequest, layout string) {
		request.ManifestPath, request.EndstateVersion = manifestPath, "test"
		request.OutputPath = filepath.Join(work, "capture"+layout+".zip")
		result, err := CreateCaptureBundle(request)
		if err != nil {
			t.Fatal(err)
		}
		for _, diagnostic := range result.Diagnostics {
			if diagnostic.Status == CaptureBundleStatusFailed {
				t.Fatalf("the capture failed: %+v", diagnostic)
			}
		}
		for name, content := range readBundleFiles(t, request.OutputPath) {
			captured[name+layout] = content
		}
	}
	if module.Config == nil {
		capture(CaptureBundleRequest{Modules: []*modules.Module{module}}, "")
	} else {
		for _, plan := range plansOfEveryGeneration(module, machine) {
			capture(CaptureBundleRequest{GenerationPlans: []ConfigSetCapturePlan{plan}}, " "+plan.Set.ID+" "+plan.Generation.ID)
		}
	}
	if module.Capture == nil {
		return captured
	}
	scope, conflicts := modules.ResolveRegistrySecretScope(module)
	if len(conflicts) != 0 {
		t.Fatalf("the module captures a key that it declares secret: %+v", conflicts)
	}
	for _, entry := range module.Capture.RegistryKeys {
		export, found := inventedRegistryExport(entry.Key, row)
		if !found {
			continue
		}
		if scope.Intersects(entry.Key) {
			filtered, _, err := registryfile.FilterSecrets(export, entry.Key, scope)
			if err != nil {
				t.Fatal(err)
			}
			export = filtered
		}
		captured["registry export "+entry.Key] = export
	}
	for _, entry := range module.Capture.RegistryValues {
		wanted := registryValue{entry.Key, entry.ValueName}
		var markers []string
		for _, group := range [][]string{matchingMarkers(inventedCredential, row.credentialRegistryValues(), wanted), matchingMarkers(portableSetting, row.portableRegistryValues(), wanted)} {
			markers = append(markers, group...)
		}
		captured["registry value "+entry.Key+" "+entry.ValueName] = []byte(strings.Join(markers, "\n"))
	}
	return captured
}

// plansOfEveryGeneration gives one capture for each generation of a module that
// follows the versions of its app. One PC has one of them; a login must stay
// behind in each.
func plansOfEveryGeneration(module *modules.Module, machine string) []ConfigSetCapturePlan {
	instance := modules.ConfigInstance{ID: "installed", ModuleID: module.ID, DetectorID: "installed", Version: modules.NewVersionEvidence("1.0")}
	if module.Config.InstanceDetectors[0].Type == "path" {
		// The app has a folder for each version, and the invented machine has one.
		for _, detector := range module.Config.InstanceDetectors {
			folders, _ := filepath.Glob(pathOnMachine(detector.Glob, machine))
			folders = slices.DeleteFunc(folders, func(folder string) bool {
				return detector.VersionPattern != "" && !regexp.MustCompile(detector.VersionPattern).MatchString(filepath.Base(folder))
			})
			if len(folders) == 1 {
				instance.Root = folders[0]
			}
		}
		instance.Evidence = modules.InstanceEvidence{Type: "path", Path: instance.Root}
	} else {
		instance.Evidence = modules.InstanceEvidence{Type: "package", Backend: "winget", Ref: module.Matches.Winget[0]}
	}
	var plans []ConfigSetCapturePlan
	for set := range module.Config.Sets {
		for generation := range module.Config.Sets[set].Generations {
			plans = append(plans, ConfigSetCapturePlan{
				Module:     module,
				Set:        &module.Config.Sets[set],
				Generation: &module.Config.Sets[set].Generations[generation],
				Instance:   instance,
			})
		}
	}
	return plans
}

func matchingMarkers(kind string, values []registryValue, wanted registryValue) []string {
	var matching []string
	for index, marker := range valueMarkers(kind, values) {
		if strings.EqualFold(values[index].key, wanted.key) && strings.EqualFold(values[index].name, wanted.name) {
			matching = append(matching, marker)
		}
	}
	return matching
}

// moduleOnMachine gives the file declarations of a shipped module the folders
// of an invented machine. The engine expands %NAME% only on Windows; with the
// expansion done here, one collector run is the same on every platform.
func moduleOnMachine(shipped *modules.Module, machine string) *modules.Module {
	module := *shipped
	module.Capture = captureOnMachine(shipped.Capture, machine)
	if shipped.Config != nil {
		config := *shipped.Config
		config.Sets = slices.Clone(config.Sets)
		for set := range config.Sets {
			config.Sets[set].Generations = slices.Clone(config.Sets[set].Generations)
			for index := range config.Sets[set].Generations {
				generation := &config.Sets[set].Generations[index]
				generation.Capture = captureOnMachine(generation.Capture, machine)
			}
		}
		module.Config = &config
	}
	if shipped.Secrets != nil {
		secrets := *shipped.Secrets
		secrets.Files = append([]string(nil), shipped.Secrets.Files...)
		for index := range secrets.Files {
			secrets.Files[index] = pathOnMachine(secrets.Files[index], machine)
		}
		module.Secrets = &secrets
	}
	return &module
}

func captureOnMachine(shipped *modules.CaptureDef, machine string) *modules.CaptureDef {
	if shipped == nil {
		return nil
	}
	capture := *shipped
	capture.Files = slices.Clone(shipped.Files)
	for index := range capture.Files {
		source := pathOnMachine(capture.Files[index].Source, machine)
		if below, inInstance := strings.CutPrefix(source, "${instance.root}"); inInstance {
			// The folder that the module finds on the machine.
			source = "${instance.root}" + strings.ReplaceAll(below, `\`, "/")
		}
		capture.Files[index].Source = source
	}
	return &capture
}

func pathOnMachine(authored, machine string) string {
	if relative, isHome := strings.CutPrefix(authored, "~/"); isHome {
		return filepath.Join(machine, "home", filepath.FromSlash(relative))
	}
	rest, isVariable := strings.CutPrefix(authored, "%")
	if !isVariable {
		return authored
	}
	variable, relative, _ := strings.Cut(rest, "%")
	return filepath.Join(machine, variable, filepath.FromSlash(strings.ReplaceAll(relative, `\`, "/")))
}

func writeInventedFiles(t *testing.T, machine, kind string, authored []string) {
	t.Helper()
	for index, marker := range fileMarkers(kind, authored) {
		path := pathOnMachine(authored[index], machine)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(marker), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// inventedRegistryExport renders the export of key that reg.exe writes for the
// values of row. It reports false when row has nothing at or below key.
func inventedRegistryExport(key string, row shippedCredentialRow) ([]byte, bool) {
	hive, root, _ := registryfile.SplitKey(key)
	text := "Windows Registry Editor Version 5.00\r\n"
	found := false
	for _, group := range []struct {
		kind   string
		values []registryValue
	}{{inventedCredential, row.credentialRegistryValues()}, {portableSetting, row.portableRegistryValues()}} {
		for index, marker := range valueMarkers(group.kind, group.values) {
			valueHive, subkey, _ := registryfile.SplitKey(group.values[index].key)
			if !strings.EqualFold(valueHive, hive) || !strings.EqualFold(subkey, root) && !strings.HasPrefix(strings.ToLower(subkey), strings.ToLower(root)+`\`) {
				continue
			}
			found = true
			text += fmt.Sprintf("\r\n[HKEY_CURRENT_USER\\%s]\r\n\"%s\"=\"%s\"\r\n", subkey, group.values[index].name, marker)
		}
	}
	return append([]byte{0xff, 0xfe}, utf16LE(text+"\r\n")...), found
}

// fileMarkers names the place of each file in its content, so a failure says
// which place leaked.
func fileMarkers(kind string, authored []string) []string {
	markers := make([]string, 0, len(authored))
	for _, path := range authored {
		markers = append(markers, kind+" of "+strings.ReplaceAll(path, `\`, "/"))
	}
	return markers
}

func valueMarkers(kind string, values []registryValue) []string {
	markers := make([]string, 0, len(values))
	for _, value := range values {
		markers = append(markers, kind+" of "+strings.ReplaceAll(value.key, `\`, "/")+"/"+value.name)
	}
	return markers
}

func containsText(content []byte, text string) bool {
	return bytes.Contains(content, []byte(text)) || bytes.Contains(content, utf16LE(text))
}

func utf16LE(text string) []byte {
	var data []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return data
}

func readBundleFiles(t *testing.T, bundlePath string) map[string][]byte {
	t.Helper()
	reader, err := zip.OpenReader(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	files := map[string][]byte{}
	for _, file := range reader.File {
		handle, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(handle)
		_ = handle.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name] = content
	}
	return files
}
