// Copyright 2026 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
)

// registryValue names one value on a key below HKCU.
type registryValue struct{ key, name string }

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
	module string
	// Places in which the app itself stores a saved login, a token or a key.
	credentialFiles  []string
	credentialValues []registryValue
	// A row without portable settings is a module that captures nothing.
	portableFiles  []portableFile
	portableValues []portableValue
	// Folders that the app or its add-ons fill freely. The module names each
	// file that travels, so a file with any other name stays behind.
	namedFolders []string
}

var shippedCredentialRows = []shippedCredentialRow{
	{
		module: "acrobat-reader",
		credentialFiles: []string{
			`%APPDATA%\Adobe\Acrobat\DC\Security\ExampleId.pfx`,
			`%APPDATA%\Adobe\Acrobat\DC\Security\ExampleId.P12`,
			`%APPDATA%\Adobe\Acrobat\DC\Security\addressbook.acrodata`,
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
		module: "aida64",
		credentialFiles: []string{
			`%LOCALAPPDATA%\VirtualStore\Program Files (x86)\FinalWire\AIDA64 Extreme\aida64.ini`,
			`%ProgramFiles(x86)%\FinalWire\AIDA64 Extreme\aida64.ini`,
		},
		credentialValues: []registryValue{
			{`HKCU\Software\FinalWire\AIDA64`, "EmailPassword"},
		},
	},
	{
		module: "anki",
		credentialFiles: []string{
			`%APPDATA%\Anki2\prefs21.db`,
			`%APPDATA%\Anki2\addons21\example\meta.json`,
			`%APPDATA%\Anki2\addons21\example\user_files\account.json`,
		},
	},
	{
		module: "arduino-ide",
		credentialFiles: []string{
			`%USERPROFILE%\.arduinoIDE\arduino-cli.yaml`,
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
		credentialFiles: []string{
			`~/.aria2/aria2.conf`,
			`~/.netrc`,
		},
	},
	{
		module: "aws-cli",
		credentialFiles: []string{
			`%USERPROFILE%\.aws\config`,
			`%USERPROFILE%\.aws\credentials`,
		},
	},
	{
		module: "biglybt",
		credentialFiles: []string{
			`%APPDATA%\BiglyBT\azureus.config`,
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
		module: "bruno",
		credentialFiles: []string{
			`%APPDATA%\bruno\preferences.json`,
			`%APPDATA%\bruno\env-secrets.json`,
		},
	},
	{
		module: "calibre",
		credentialFiles: []string{
			`%APPDATA%\calibre\global.py`,
			`%APPDATA%\calibre\dynamic.pickle`,
			`%APPDATA%\calibre\smtp.py`,
			`%APPDATA%\calibre\plugins\example.json`,
			`%APPDATA%\calibre\plugins\example\account.json`,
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
		module: "claude-code",
		credentialFiles: []string{
			`%USERPROFILE%\.claude\settings.json`,
			`%USERPROFILE%\.claude\settings.local.json`,
			`%USERPROFILE%\.claude\.credentials.json`,
			`%USERPROFILE%\.claude.json`,
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.claude\CLAUDE.md`, "Claude Code documentation, memory: instructions that a person writes for the assistant"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.claude`,
		},
	},
	{
		module: "claude-desktop",
		credentialFiles: []string{
			`%APPDATA%\Claude\claude_desktop_config.json`,
			`%APPDATA%\Claude\config.json`,
		},
	},
	{
		module: "conda",
		credentialFiles: []string{
			`~/.condarc`,
			`~/.conda/.condarc`,
			`~/.config/conda/.condarc`,
		},
	},
	{
		module: "cursor",
		credentialFiles: []string{
			`%USERPROFILE%\.cursor\mcp.json`,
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
		module: "dbpoweramp",
		credentialValues: []registryValue{
			{`HKCU\Software\Illustrate\dBpoweramp`, "AccountPassword"},
			{`HKCU\Software\Illustrate\dBpoweramp\dMCCodec\FLAC`, "AccountPassword"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Illustrate\dBpoweramp\dMCCodec\FLAC`, "DMCUserFolderStr"}, "Winapp2 D.ini lists this value as the last output folder of the converter"},
		},
	},
	{
		module: "deluge",
		credentialFiles: []string{
			`%APPDATA%\deluge\core.conf`,
			`%APPDATA%\deluge\gtk3ui.conf`,
			`%APPDATA%\deluge\label.conf`,
			`%APPDATA%\deluge\auth`,
			`%APPDATA%\deluge\hostlist.conf`,
			`%APPDATA%\deluge\web.conf`,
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
		credentialFiles: []string{
			`%LOCALAPPDATA%\digikamrc`,
			`%LOCALAPPDATA%\digikam_systemrc`,
		},
	},
	{
		module: "directory-opus",
		credentialFiles: []string{
			`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\ftp.oxc`,
			`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\ftpdef.oxc`,
			`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\prefs.oxc`,
			`%APPDATA%\GPSoftware\Directory Opus\ConfigFiles\networkfolders.oxc`,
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
		credentialFiles: []string{
			`%APPDATA%\Ditto\Ditto.settings`,
			`%APPDATA%\Ditto\Ditto.db`,
		},
	},
	{
		module: "docker-desktop",
		credentialFiles: []string{
			`%APPDATA%\Docker\settings.json`,
			`%APPDATA%\Docker\settings-store.json`,
		},
	},
	{
		module: "dolphin-emulator",
		credentialFiles: []string{
			`%APPDATA%\Dolphin Emulator\Config\Dolphin.ini`,
			`%APPDATA%\Dolphin Emulator\Config\RetroAchievements.ini`,
			`%USERPROFILE%\Documents\Dolphin Emulator\Config\Dolphin.ini`,
			`%USERPROFILE%\Documents\Dolphin Emulator\Config\RetroAchievements.ini`,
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
		credentialFiles: []string{
			`%LOCALAPPDATA%\DuckStation\settings.ini`,
			`%USERPROFILE%\Documents\DuckStation\settings.ini`,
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
		module: "everything",
		credentialFiles: []string{
			`%APPDATA%\Everything\Everything.ini`,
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
		module: "ferdium",
		credentialFiles: []string{
			`%APPDATA%\Ferdium\config\settings.json`,
			`%APPDATA%\Ferdium\config\server.sqlite`,
			`%APPDATA%\Ferdium\recipes\dev\example\index.json`,
		},
	},
	{
		module: "filebot",
		credentialFiles: []string{
			`%APPDATA%\FileBot\preferences.backup.xml`,
		},
		credentialValues: []registryValue{
			{`HKCU\Software\JavaSoft\Prefs\net\filebot`, "osdb.user"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui`, "panel.selected"}, "FileBot net/filebot/ui/MainFrame.java stores the number of the open panel"},
			{registryValue{`HKCU\Software\JavaSoft\Prefs\net\filebot\ui\rename`, "rename.format"}, "FileBot net/filebot/ui/rename/RenamePanel.java stores the name format"},
		},
	},
	{
		module: "filezilla",
		credentialFiles: []string{
			`%APPDATA%\FileZilla\sitemanager.xml`,
			`%APPDATA%\FileZilla\filezilla.xml`,
			`%APPDATA%\FileZilla\recentservers.xml`,
		},
		portableFiles: []portableFile{
			{`%APPDATA%\FileZilla\layout.xml`, "FileZilla src/interface/wrapengine.cpp caches dialogue widths in this file"},
		},
		namedFolders: []string{
			`%APPDATA%\FileZilla`,
		},
	},
	{
		module: "flow-launcher",
		credentialFiles: []string{
			`%APPDATA%\FlowLauncher\Settings\Settings.json`,
			`%APPDATA%\FlowLauncher\Settings\Plugins\Example\Settings.json`,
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
		module: "frostwire",
		credentialFiles: []string{
			`%USERPROFILE%\.frostwire5\frostwire.props`,
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.frostwire5\intent.props`, "FrostWire IntentWindow.java stores the answer to one question"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.frostwire5`,
		},
	},
	{
		module: "godot",
		credentialFiles: []string{
			`%APPDATA%\Godot\editor_settings-4.tres`,
			`%APPDATA%\Godot\editor_settings-4.3.tres`,
			`%APPDATA%\Godot\keystores\debug.keystore`,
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
		module: "greenshot",
		credentialFiles: []string{
			`%APPDATA%\Greenshot\Greenshot.ini`,
		},
	},
	{
		module: "helm",
		credentialFiles: []string{
			`%APPDATA%\helm\repositories.yaml`,
		},
	},
	{
		module: "hexchat",
		credentialFiles: []string{
			`%APPDATA%\HexChat\hexchat.conf`,
			`%APPDATA%\HexChat\servlist.conf`,
			`%APPDATA%\HexChat\addons\example.py`,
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
		module: "insomnia",
		credentialFiles: []string{
			`%APPDATA%\Insomnia\insomnia.Request.db`,
			`%APPDATA%\Insomnia\insomnia.GrpcRequest.db`,
			`%APPDATA%\Insomnia\insomnia.WebSocketRequest.db`,
			`%APPDATA%\Insomnia\insomnia.RequestGroup.db`,
			`%APPDATA%\Insomnia\insomnia.CookieJar.db`,
			`%APPDATA%\Insomnia\insomnia.Settings.db`,
			`%APPDATA%\Insomnia\insomnia.Environment.db`,
		},
	},
	{
		module: "jdownloader",
		credentialFiles: []string{
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.extensions.extraction.ExtractionExtension.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.extensions.extraction.ExtractionExtension.passwordlist.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.settings.InternetConnectionSettings.customproxylist.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.captcha.v2.solver.twocaptcha.TwoCaptchaConfigInterface.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\jd.controlling.reconnect.pluginsinc.liveheader.LiveHeaderReconnectSettings.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\org.jdownloader.settings.GraphicalUserInterfaceSettings.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\archives\v2_example.json`,
			`%LOCALAPPDATA%\JDownloader 2.0\cfg\plugins\org.jdownloader.plugins.components.config.ExampleConfig.json`,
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
		module: "keepass",
		credentialFiles: []string{
			`%APPDATA%\KeePass\KeePass.config.xml`,
		},
	},
	{
		module: "keepassxc",
		credentialFiles: []string{
			`%APPDATA%\KeePassXC\keepassxc.ini`,
		},
	},
	{
		module: "kodi",
		credentialFiles: []string{
			`%APPDATA%\Kodi\userdata\guisettings.xml`,
			`%APPDATA%\Kodi\userdata\sources.xml`,
			`%APPDATA%\Kodi\userdata\advancedsettings.xml`,
			`%APPDATA%\Kodi\userdata\passwords.xml`,
			`%APPDATA%\Kodi\userdata\addon_data\plugin.example\settings.xml`,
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
		credentialFiles: []string{
			`%APPDATA%\kopia\repository.config`,
		},
	},
	{
		module: "libre-hardware-monitor",
		credentialFiles: []string{
			`%LOCALAPPDATA%\Microsoft\WinGet\Packages\LibreHardwareMonitor.LibreHardwareMonitor_Microsoft.WinGet.Source_8wekyb3d8bbwe\LibreHardwareMonitor.config`,
		},
	},
	{
		module: "lightroom-classic",
		credentialFiles: []string{
			`%APPDATA%\Adobe\Lightroom\FTP Presets\Example.lrtemplate`,
			`%APPDATA%\Adobe\Lightroom\Preferences\Lightroom Classic CC 7 Preferences.agprefs`,
			`%APPDATA%\Adobe\Lightroom\Export Presets\Example.lrtemplate`,
			`%APPDATA%\Adobe\Lightroom\Web Templates\Example.lrtemplate`,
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
		module: "macrium-reflect",
		credentialFiles: []string{
			`%USERPROFILE%\Documents\Reflect\Weekly image.xml`,
			`%USERPROFILE%\Documents\Reflect\Archive\Old image.XML`,
		},
		credentialValues: []registryValue{
			{`HKCU\Software\Macrium\Reflect`, "EmailPassword"},
		},
	},
	{
		module: "maven",
		credentialFiles: []string{
			`%USERPROFILE%\.m2\settings.xml`,
			`%USERPROFILE%\.m2\settings-security.xml`,
		},
	},
	{
		module: "mixxx",
		credentialFiles: []string{
			`%LOCALAPPDATA%\Mixxx\mixxx.cfg`,
			`%LOCALAPPDATA%\Mixxx\broadcast_profiles\Example.bcp.xml`,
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
		module: "moonlight",
		credentialValues: []registryValue{
			{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "key"},
			{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "certificate"},
			{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "uniqueid"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\Moonlight Game Streaming Project\Moonlight`, "width"}, "Moonlight app/settings/streamingpreferences.cpp stores the width of the video"},
		},
	},
	{
		module: "motrix",
		credentialFiles: []string{
			`%APPDATA%\Motrix\preferences.json`,
			`%APPDATA%\Motrix\system.json`,
		},
	},
	{
		module: "mp3tag",
		credentialFiles: []string{
			`%APPDATA%\Mp3tag\mp3tag.cfg`,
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
		module: "mpc-hc",
		credentialValues: []registryValue{
			{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "SubtitlesProviders"},
			{`HKCU\Software\MPC-HC\MPC-HC\Settings`, "YDLCommandLine"},
			{`HKCU\Software\MPC-HC\MPC-HC\Logins`, "Example User"},
			{`HKCU\Software\MPC-HC\MPC-HC\MediaHistory\Example`, "Filename"},
			{`HKCU\Software\MPC-HC\MPC-HC\PlaylistHistory\Example`, "Filename"},
			{`HKCU\Software\MPC-HC\MPC-HC\Recent File List`, "File1"},
			{`HKCU\Software\MPC-HC\MPC-HC\Recent Dub List`, "Dub1"},
			{`HKCU\Software\MPC-HC\MPC-HC\Favorites\Files`, "Name0"},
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
		module: "musicbee",
		credentialFiles: []string{
			`%APPDATA%\MusicBee\MusicBeeSettings.ini`,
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
		credentialFiles: []string{
			`%APPDATA%\MySQL\Workbench\workbench_user_data.dat`,
			`%APPDATA%\MySQL\Workbench\sql_history\2020-01-01`,
			`%APPDATA%\MySQL\Workbench\snippets\User Snippets.txt`,
			`%APPDATA%\MySQL\Workbench\scripts\example.py`,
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
		module: "nextcloud",
		credentialFiles: []string{
			`%APPDATA%\Nextcloud\nextcloud.cfg`,
		},
		portableFiles: []portableFile{
			{`%APPDATA%\Nextcloud\sync-exclude.lst`, "Nextcloud desktop manual, ignored files: one file name pattern on each line"},
		},
		namedFolders: []string{
			`%APPDATA%\Nextcloud`,
		},
	},
	{
		module: "obs-studio",
		credentialFiles: []string{
			`%APPDATA%\obs-studio\global.ini`,
			`%APPDATA%\obs-studio\user.ini`,
			`%APPDATA%\obs-studio\basic\profiles\Example\service.json`,
			`%APPDATA%\obs-studio\basic\profiles\Example\basic.ini`,
			`%APPDATA%\obs-studio\basic\profiles\Example\streamEncoder.json`,
			`%APPDATA%\obs-studio\basic\scenes\Example.json`,
			`%APPDATA%\obs-studio\plugin_config\obs-websocket\config.json`,
		},
	},
	{
		module: "openrgb",
		credentialFiles: []string{
			`%APPDATA%\OpenRGB\OpenRGB.json`,
		},
		portableFiles: []portableFile{
			{`%APPDATA%\OpenRGB\profiles\Evening.json`, "OpenRGB ProfileManager.cpp writes the name, serial number, address, modes and colours of each light, and the profile data of the plugins"},
		},
		namedFolders: []string{
			`%APPDATA%\OpenRGB`,
		},
	},
	{
		module: "pcsx2",
		credentialFiles: []string{
			`%USERPROFILE%\Documents\PCSX2\inis\PCSX2.ini`,
			`%USERPROFILE%\Documents\PCSX2\inis\secrets.ini`,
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
		module: "peazip",
		credentialFiles: []string{
			`%APPDATA%\PeaZip\conf.txt`,
			`%APPDATA%\PeaZip\conf-lastgood.txt`,
			`%APPDATA%\PeaZip\pm`,
			`%APPDATA%\PeaZip\Profiles\Default.profile.7z`,
			`%APPDATA%\PeaZip\Scripts\example.bat`,
			`%APPDATA%\PeaZip\Scheduled scripts\example.bat`,
		},
		namedFolders: []string{
			`%APPDATA%\PeaZip`,
		},
	},
	{
		module: "pgadmin",
		credentialFiles: []string{
			`%APPDATA%\pgadmin\pgadmin4.db`,
			`%APPDATA%\pgadmin\sessions\example`,
			`%APPDATA%\pgadmin\azurecredentialcache\example`,
		},
		portableFiles: []portableFile{
			{`%APPDATA%\pgadmin\runtime_config.json`, "pgAdmin runtime/src/js/pgadmin.js: ports, timeout, window position and last folder"},
		},
		namedFolders: []string{
			`%APPDATA%\pgadmin`,
		},
	},
	{
		module: "pidgin",
		credentialFiles: []string{
			`%APPDATA%\.purple\accounts.xml`,
			`%APPDATA%\.purple\prefs.xml`,
			`%APPDATA%\.purple\blist.xml`,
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
		module: "potplayer",
		credentialFiles: []string{
			`%APPDATA%\PotPlayerMini64\PotPlayerMini64.ini`,
		},
		credentialValues: []registryValue{
			{`HKCU\Software\DAUM\PotPlayerMini64\Settings`, "ProxyPassword"},
			{`HKCU\Software\DAUM\PotPlayerMini\Settings`, "ProxyPassword"},
		},
	},
	{
		module: "powertoys",
		credentialFiles: []string{
			`%LOCALAPPDATA%\Microsoft\PowerToys\MouseWithoutBorders\settings.json`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\AdvancedPaste\settings.json`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\PowerToys Run\Settings\Plugins\Example\ExampleSettings.json`,
			`%LOCALAPPDATA%\Microsoft\PowerToys\EnvironmentVariables\profiles.json`,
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
		module: "putty",
		credentialValues: []registryValue{
			{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "ProxyPassword"},
			{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "ProxyTelnetCommand"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\Sessions\Example`, "TermWidth"}, "PuTTY settings.c stores the number of columns"},
			{registryValue{`HKCU\Software\SimonTatham\PuTTY\SshHostKeys`, "ssh-ed25519@22:example.test"}, "PuTTY windows/winstore.c stores the public key of a host"},
		},
	},
	{
		module: "qbittorrent",
		credentialFiles: []string{
			`%LOCALAPPDATA%\qBittorrent\qBittorrent.ini`,
			`%LOCALAPPDATA%\qBittorrent\rss\feeds.json`,
			`%APPDATA%\qBittorrent\qBittorrent.ini`,
		},
	},
	{
		module: "rambox",
		credentialFiles: []string{
			`%APPDATA%\Rambox\config.json`,
		},
	},
	{
		module: "rancher-desktop",
		credentialFiles: []string{
			`%LOCALAPPDATA%\rancher-desktop\settings.json`,
			`%LOCALAPPDATA%\rancher-desktop\credential-server.json`,
		},
	},
	{
		module: "realvnc-viewer",
		credentialValues: []registryValue{
			{`HKCU\Software\RealVNC\vncviewer`, "ProxyPassword"},
			{`HKCU\Software\RealVNC\vncviewer`, "Password"},
			{`HKCU\Software\RealVNC\vncviewer\Example`, "ProxyPassword"},
		},
		portableValues: []portableValue{
			{registryValue{`HKCU\Software\RealVNC\vncviewer`, "ColorLevel"}, "RealVNC vncparameters.h: the colour level of a session"},
		},
	},
	{
		module: "reaper",
		credentialFiles: []string{
			`%APPDATA%\REAPER\reaper.ini`,
			`%APPDATA%\REAPER\reaper-license.rk`,
			`%APPDATA%\REAPER\reaper-extstate.ini`,
			`%APPDATA%\REAPER\Scripts\example.lua`,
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
		module: "remote-desktop-manager",
		credentialFiles: []string{
			`%LOCALAPPDATA%\Devolutions\RemoteDesktopManager\RemoteDesktopManager.cfg`,
			`%LOCALAPPDATA%\Devolutions\RemoteDesktopManager\RemoteDesktopManager.stv`,
			`%LOCALAPPDATA%\Devolutions\RemoteDesktopManager\RemoteDesktopManager.stb`,
		},
	},
	{
		module: "rustdesk",
		credentialFiles: []string{
			`%APPDATA%\RustDesk\config\RustDesk.toml`,
			`%APPDATA%\RustDesk\config\RustDesk2.toml`,
			`%APPDATA%\RustDesk\config\RustDesk_local.toml`,
		},
	},
	{
		module: "rustup-cargo",
		credentialFiles: []string{
			`~/.cargo/config.toml`,
			`~/.cargo/config`,
			`~/.cargo/credentials.toml`,
			`~/.cargo/credentials`,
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
		module: "screenpresso",
		credentialFiles: []string{
			`%APPDATA%\Learnpulse\Screenpresso\settings.xml`,
		},
	},
	{
		module: "smplayer",
		credentialFiles: []string{
			`%USERPROFILE%\.smplayer\smplayer.ini`,
			`%USERPROFILE%\.smplayer\playlist.ini`,
			`%USERPROFILE%\.smplayer\favorites.m3u8`,
			`%USERPROFILE%\.smplayer\radio.m3u8`,
			`%USERPROFILE%\.smplayer\tv.m3u8`,
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.smplayer\hdpi.ini`, "SMPlayer src/hdpisupport.cpp writes the scale factor of the screen"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.smplayer`,
		},
	},
	{
		module: "sqlitestudio",
		credentialFiles: []string{
			`%APPDATA%\SQLiteStudio\settings3`,
			`%USERPROFILE%\.config\SQLiteStudio\settings3`,
		},
	},
	{
		module: "sublime-text",
		credentialFiles: []string{
			`%APPDATA%\Sublime Text\Packages\User\sftp_servers\example`,
			`%APPDATA%\Sublime Text\Packages\User\SFTP.sublime-settings`,
			`%APPDATA%\Sublime Text\Packages\User\Package Control.sublime-settings`,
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
		module: "sumatra-pdf",
		credentialFiles: []string{
			`%LOCALAPPDATA%\SumatraPDF\SumatraPDF-settings.txt`,
		},
	},
	{
		module: "syncthing",
		credentialFiles: []string{
			`%LOCALAPPDATA%\Syncthing\config.xml`,
			`%APPDATA%\SyncTrayzor\config.xml`,
		},
	},
	{
		module: "terraform",
		credentialFiles: []string{
			`%APPDATA%\terraform.rc`,
			`%APPDATA%\terraform.d\credentials.tfrc.json`,
		},
	},
	{
		module: "tixati",
		credentialFiles: []string{
			`%APPDATA%\tixati\settings.dat`,
			`%APPDATA%\tixati\channels.dat`,
		},
	},
	{
		module: "virtualbox",
		credentialFiles: []string{
			`%USERPROFILE%\.VirtualBox\VirtualBox.xml`,
		},
	},
	{
		module: "vlc",
		credentialFiles: []string{
			`%APPDATA%\vlc\vlcrc`,
			`%APPDATA%\vlc\vlc-qt-interface.ini`,
		},
	},
	{
		module: "weechat",
		credentialFiles: []string{
			`~/.config/weechat/weechat.conf`,
			`~/.config/weechat/irc.conf`,
			`~/.config/weechat/plugins.conf`,
			`~/.config/weechat/sec.conf`,
			`~/.config/weechat/relay.conf`,
			`~/.weechat/weechat.conf`,
			`~/.weechat/irc.conf`,
			`~/.weechat/plugins.conf`,
			`~/.weechat/sec.conf`,
			`~/.local/share/weechat/python/example.py`,
			`~/.local/share/weechat/perl/example.pl`,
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
		module: "winamp",
		credentialFiles: []string{
			`%APPDATA%\Winamp\winamp.ini`,
			`%APPDATA%\Winamp\studio.xnf`,
			`%APPDATA%\Winamp\winamp.bm8`,
			`%APPDATA%\Winamp\Plugins\example.ini`,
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
		credentialFiles: []string{
			`%USERPROFILE%\.codeium\windsurf\mcp_config.json`,
			`%USERPROFILE%\.codeium\windsurf\installation_id`,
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
		credentialFiles: []string{
			`%APPDATA%\WinRAR\rarreg.key`,
		},
		credentialValues: []registryValue{
			{`HKCU\Software\WinRAR\Passwords`, "Data"},
			{`HKCU\Software\WinRAR\Profiles\0`, "PasswordData"},
			{`HKCU\Software\WinRAR\Profiles\1`, "PasswordWide"},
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
		credentialFiles: []string{
			`%APPDATA%\WinSCP.ini`,
		},
	},
	{
		module: "wireshark",
		credentialFiles: []string{
			`%APPDATA%\Wireshark\preferences`,
			`%APPDATA%\Wireshark\80211_keys`,
			`%APPDATA%\Wireshark\snmp_users`,
			`%APPDATA%\Wireshark\srtcp_keys`,
			`%APPDATA%\Wireshark\ntlmssp_creds`,
			`%APPDATA%\Wireshark\custom_dof_secmode_list`,
			`%APPDATA%\Wireshark\custom_dof_seckey_list`,
			`%APPDATA%\Wireshark\custom_dof_identsecret_list`,
			`%APPDATA%\Wireshark\gtp_pdcp_lte_keys2`,
			`%APPDATA%\Wireshark\gtp_pdcp_nr_keys2`,
			`%APPDATA%\Wireshark\RTPS PSK Keys`,
			`%APPDATA%\Wireshark\profiles\Example\preferences`,
			`%APPDATA%\Wireshark\profiles\Example\80211_keys`,
			`%APPDATA%\Wireshark\profiles\Example\snmp_users`,
			`%APPDATA%\Wireshark\profiles\Example\esp_sa`,
			`%APPDATA%\Wireshark\profiles\Example\rsa_keys`,
			`%APPDATA%\Wireshark\profiles\Example\wg_keys`,
			`%APPDATA%\Wireshark\profiles\Example\authorization_users_sip`,
			`%APPDATA%\Wireshark\profiles\Example\collectd`,
			`%APPDATA%\Wireshark\profiles\Example\smb2_seskey_list`,
			`%APPDATA%\Wireshark\profiles\Example\oscore_contexts`,
			`%APPDATA%\Wireshark\profiles\Example\srtcp_keys`,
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
		module: "yasb",
		credentialFiles: []string{
			`%USERPROFILE%\.config\yasb\config.yaml`,
			`%USERPROFILE%\.config\yasb\.env`,
		},
		portableFiles: []portableFile{
			{`%USERPROFILE%\.config\yasb\styles.css`, "public YASB themes: this file is a CSS style sheet"},
		},
		namedFolders: []string{
			`%USERPROFILE%\.config\yasb`,
		},
	},
	{
		module: "yt-dlp",
		credentialFiles: []string{
			`%APPDATA%\yt-dlp\config`,
			`%APPDATA%\yt-dlp.conf`,
			`~/yt-dlp.conf`,
			`~/.yt-dlp/config`,
		},
	},
	{
		module: "zed",
		credentialFiles: []string{
			`%APPDATA%\Zed\settings.json`,
			`%APPDATA%\Zed\tasks.json`,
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
				for _, place := range append(fileMarkers(inventedCredential, row.credentialFiles), valueMarkers(inventedCredential, row.credentialValues)...) {
					if containsText(content, place) {
						t.Errorf("%s holds %q", name, place)
					}
				}
			}
			declared := moduleOnMachine(shipped, machine).Secrets
			for _, path := range row.credentialFiles {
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

// TestShippedCredentialRowsNameTheirSources catches a row that calls a place
// harmless and gives no reason.
func TestShippedCredentialRowsNameTheirSources(t *testing.T) {
	for _, row := range shippedCredentialRows {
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
	writeInventedFiles(t, machine, inventedCredential, row.credentialFiles)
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
	output := filepath.Join(work, "capture.zip")
	if _, err := CreateCaptureBundle(CaptureBundleRequest{ManifestPath: manifestPath, OutputPath: output, EndstateVersion: "test", Modules: []*modules.Module{module}}); err != nil {
		t.Fatal(err)
	}
	captured := readBundleFiles(t, output)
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
		for _, group := range [][]string{matchingMarkers(inventedCredential, row.credentialValues, wanted), matchingMarkers(portableSetting, row.portableRegistryValues(), wanted)} {
			markers = append(markers, group...)
		}
		captured["registry value "+entry.Key+" "+entry.ValueName] = []byte(strings.Join(markers, "\n"))
	}
	return captured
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
	if shipped.Capture != nil {
		capture := *shipped.Capture
		capture.Files = append([]modules.CaptureFile(nil), shipped.Capture.Files...)
		for index := range capture.Files {
			capture.Files[index].Source = pathOnMachine(capture.Files[index].Source, machine)
		}
		module.Capture = &capture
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
	}{{inventedCredential, row.credentialValues}, {portableSetting, row.portableRegistryValues()}} {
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
