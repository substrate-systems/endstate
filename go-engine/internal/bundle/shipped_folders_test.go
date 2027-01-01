// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

const (
	loginLikeFile = "invented login of a script"
	keptByAPerson = "invented thing of a person"
)

// scriptFolderRow is one folder in which people keep scripts, plug-ins or the
// clone of a repository. Such a folder travels only by the file types that its
// module names.
type scriptFolderRow struct {
	module string
	// folder is the source as the module writes it. When the module has a
	// folder for each version of the app, this is the newest one.
	folder string
	// kept are files that people keep there, below the folder. The source
	// of each one says where the app reads it.
	kept []portableFile
}

// foundFolders names the folder of an invented machine that stands for
// ${instance.root} in the row of a module.
var foundFolders = map[string]string{
	"cinema-4d": `%APPDATA%\Maxon\Maxon Cinema 4D 2025_1A2B3C4D`,
}

var scriptFolderRows = []scriptFolderRow{
	{"3ds-max", `%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU\usermacros`, []portableFile{
		{`Example-Tools.mcr`, "3ds Max MAXScript help: a macro script of the person is an .mcr file in usermacros"},
	}},
	{"3ds-max", `%LOCALAPPDATA%\Autodesk\3dsMax\2026 - 64bit\ENU\scripts`, []portableFile{
		{`startup\example.ms`, "3ds Max MAXScript help: startup scripts, .ms"},
		{`example.mse`, "3ds Max MAXScript help: encrypted scripts, .mse"},
		{`example.mzp`, "3ds Max MAXScript help: script packages, .mzp"},
		{`example.py`, "3ds Max Python help: Python scripts, .py"},
	}},
	{"ardour", `%LOCALAPPDATA%\Ardour8\scripts`, []portableFile{
		{`example.lua`, "Ardour manual, Lua scripting: scripts are .lua files"},
	}},
	{"aseprite", `%APPDATA%\Aseprite\scripts`, []portableFile{
		{`example.lua`, "aseprite/aseprite src/app/app_menus.cpp:486: scripts are .lua files"},
	}},
	{"autohotkey", `%USERPROFILE%\Documents\AutoHotkey`, []portableFile{
		{`example.ahk`, "AutoHotkey help, Scripts: .ahk"},
		{`Lib\example.ahk`, "AutoHotkey help, Script Library Folders: Lib in Documents\\AutoHotkey"},
		{`icons\example.ico`, "AutoHotkey help, TraySetIcon: the icon of a script"},
	}},
	{"avidemux", `%APPDATA%\avidemux\custom`, []portableFile{
		{`example.py`, "Avidemux wiki, tinyPy scripts: .py"},
		{`example.js`, "Avidemux wiki: scripts of older versions, .js"},
	}},
	{"bitwig-studio", `%USERPROFILE%\Documents\Bitwig Studio\Controller Scripts`, []portableFile{
		{`Example\Example.control.js`, "Bitwig control surface scripting guide: .control.js"},
		{`Example.bwextension`, "bitwig/bitwig-extensions README.md: .bwextension"},
	}},
	{"blender", `%APPDATA%\Blender Foundation\Blender\4.0\scripts\presets`, []portableFile{
		{`interface_theme\example.xml`, "blender/blender scripts/startup/bl_operators/presets.py:131: a theme is an .xml file"},
		{`keyconfig\example.py`, "Blender manual, Keymap: a key map of the person"},
		{`render\example.py`, "blender/blender scripts/startup/bl_operators/presets.py:133: a preset is a .py file"},
	}},
	{"cinema-4d", `${instance.root}\library\scripts`, []portableFile{
		{`example.py`, "Cinema 4D Python SDK, Script Manager: .py"},
		{`example.tif`, "Cinema 4D Python SDK, Script Manager: the icon has the name of its script"},
	}},
	{"claude-code", `%USERPROFILE%\.claude\commands`, []portableFile{
		{`tools\example.md`, "Claude Code documentation, slash commands: Markdown files, also in subfolders"},
	}},
	{"claude-code", `%USERPROFILE%\.claude\skills`, []portableFile{
		{`example\SKILL.md`, "code.claude.com/docs/en/skills: a skill is a folder with SKILL.md"},
		{`example\scripts\example.py`, "code.claude.com/docs/en/skills: supporting files such as scripts"},
	}},
	{"clink", `%LOCALAPPDATA%\clink`, []portableFile{
		{`clink_settings`, "chrisant996/clink docs/clink.md: the settings file of a profile"},
		{`.inputrc`, "chrisant996/clink docs/clink.md:341: key bindings"},
		{`clink_start.cmd`, "chrisant996/clink docs/clink.md:414: the start script"},
		{`example.lua`, "chrisant996/clink docs/clink.md: Lua scripts of a profile"},
		{`themes\example.clinktheme`, "chrisant996/clink docs/clink.md:774: a saved colour theme"},
		{`themes\example.clinkprompt`, "chrisant996/clink docs/clink.md:788: a custom prompt"},
	}},
	{"cmder", `%USERPROFILE%\cmder_config\config\profile.d`, []portableFile{
		{`example.cmd`, "cmderdev/cmder README.md:209"},
		{`example.bat`, "cmderdev/cmder README.md:209"},
		{`example.ps1`, "cmderdev/cmder README.md:210"},
		{`example.sh`, "cmderdev/cmder README.md:211"},
	}},
	{"cursor", `%USERPROFILE%\.cursor\rules`, []portableFile{
		{`example.mdc`, "Cursor documentation, Rules: .mdc"},
		{`example.md`, "Cursor documentation, Rules: .md"},
	}},
	{"darktable", `%LOCALAPPDATA%\darktable\lua`, []portableFile{
		{`contrib\example.lua`, "darktable-org/lua-scripts: scripts are .lua files"},
		{`locale\de\LC_MESSAGES\example.mo`, "darktable-org/lua-scripts README.md:111: translations, .mo"},
	}},
	{"dbeaver", `%APPDATA%\DBeaverData\workspace6\General\Scripts`, []portableFile{
		{`reports\example.sql`, "DBeaver documentation, SQL scripts: .sql files, also in subfolders"},
	}},
	{"emacs", `%APPDATA%\.emacs.d\lisp`, []portableFile{
		{`example.el`, "GNU Emacs manual, Lisp Libraries: .el"},
	}},
	{"emacs", `%APPDATA%\.emacs.d\themes`, []portableFile{
		{`example-theme.el`, "GNU Emacs manual, Custom Themes: NAME-theme.el"},
	}},
	{"freecad", `%APPDATA%\FreeCAD\Macro`, []portableFile{
		{`example.FCMacro`, "FreeCAD/FreeCAD src/Gui/Dialogs/DlgMacroExecuteImp.cpp:196"},
		{`example.py`, "FreeCAD/FreeCAD src/Gui/Dialogs/DlgMacroExecuteImp.cpp:196"},
		{`example.svg`, "FreeCAD wiki, Customize toolbars: the icon of a macro"},
	}},
	{"freeplane", `%APPDATA%\Freeplane\1.13.x\scripts`, []portableFile{
		{`example.groovy`, "Freeplane documentation, Scripting: .groovy"},
		{`example.js`, "Freeplane documentation, Scripting: other script languages"},
	}},
	{"freeplane", `%APPDATA%\Freeplane\1.13.x\addons`, []portableFile{
		{`example.script.xml`, "freeplane/freeplane ScriptingRegistration.java:271: the description of a script add-on"},
		{`example.plugin.xml`, "freeplane/freeplane AddOnsController.java:91: the description of a plug-in"},
		{`example\scripts\example.groovy`, "Freeplane documentation, Add-ons: the scripts of an add-on"},
		{`example\lib\example.jar`, "Freeplane documentation, Add-ons: the libraries of an add-on"},
	}},
	{"freeplane", `%APPDATA%\Freeplane\1.13.x\lib`, []portableFile{
		{`example.jar`, "freeplane/freeplane ScriptingRegistration.java:345: the user libraries"},
	}},
	{"ghidra", `%USERPROFILE%\ghidra_scripts`, []portableFile{
		{`Example.java`, "NationalSecurityAgency/ghidra JavaScriptProvider.java: a script in Java"},
		{`example.py`, "NationalSecurityAgency/ghidra AbstractPythonScriptProvider.java:97: a script in Python"},
	}},
	{"gimp", `%APPDATA%\GIMP\2.10\scripts`, []portableFile{
		{`example.scm`, "GIMP manual, Script-Fu: .scm"},
	}},
	{"godot", `%APPDATA%\Godot\script_templates`, []portableFile{
		{`Node\example.gd`, "godotengine/godot-docs creating_script_templates.rst:71"},
		{`Node\example.cs`, "godotengine/godot-docs creating_script_templates.rst:71"},
	}},
	{"houdini", `%USERPROFILE%\Documents\houdini21.0\python_panels`, []portableFile{
		{`example.pypanel`, "Houdini documentation, Python panels: .pypanel"},
	}},
	{"houdini", `%USERPROFILE%\Documents\houdini21.0\scripts`, []portableFile{
		{`123.cmd`, "Houdini documentation, Startup scripts: 123.cmd"},
		{`456.py`, "Houdini documentation, Startup scripts: 456.py"},
	}},
	{"houdini", `%USERPROFILE%\Documents\houdini21.0\otls`, []portableFile{
		{`example.hda`, "Houdini documentation, Digital assets: .hda"},
		{`example.otl`, "Houdini documentation, Digital assets: .otl"},
	}},
	{"houdini", `%USERPROFILE%\Documents\houdini21.0\toolbar`, []portableFile{
		{`default.shelf`, "Houdini documentation, Shelf: .shelf"},
	}},
	{"hyper", `%APPDATA%\Hyper\.hyper_plugins\local`, []portableFile{
		{`example\index.js`, "vercel/hyper website, Extensions: a plug-in is a Node package"},
		{`example\package.json`, "vercel/hyper app/plugins.ts:159: every plug-in has a package.json"},
	}},
	{"joplin", `%USERPROFILE%\.config\joplin-desktop\plugins`, []portableFile{
		{`org.example.plugin.jpl`, "laurent22/joplin packages/lib/services/plugins/PluginService.ts:397"},
	}},
	{"keypirinha", `%APPDATA%\Keypirinha\Packages`, []portableFile{
		{`Example\example.py`, "Keypirinha/Packages: the code of a package"},
		{`Example\example.ico`, "Keypirinha/Packages: the icon of a package"},
	}},
	{"krita", `%APPDATA%\krita\seexpr_scripts`, []portableFile{
		{`example.kse`, "KDE/krita krita/data/seexpr_scripts/CMakeLists.txt"},
	}},
	{"libreoffice", `%APPDATA%\LibreOffice\4\user\Scripts`, []portableFile{
		{`python\example.py`, "LibreOffice help, Python scripts: user\\Scripts\\python"},
		{`beanshell\Example\example.bsh`, "LibreOffice/core scripting/examples/beanshell"},
		{`beanshell\Example\parcel-descriptor.xml`, "LibreOffice/core scripting/examples/beanshell: without it the office does not list the macro"},
		{`javascript\Example\example.js`, "LibreOffice/core scripting/examples/javascript"},
	}},
	{"libreoffice", `%APPDATA%\LibreOffice\4\user\basic`, []portableFile{
		{`script.xlc`, "LibreOffice/core basic/source/uno/scriptcont.cxx: the list of the libraries"},
		{`dialog.xlc`, "LibreOffice/core basic/source/uno/dlgcont.cxx: the list of the dialogue libraries"},
		{`Standard\script.xlb`, "LibreOffice/core wizards/source: the list of the modules"},
		{`Standard\Module1.xba`, "LibreOffice/core basic/source/uno/scriptcont.cxx:70"},
		{`Standard\Dialog1.xdl`, "LibreOffice/core wizards/source: a dialogue"},
		{`Protected\Module1.pba`, "LibreOffice/core basic/source/uno/scriptcont.cxx:504: a library with a password"},
	}},
	{"maya", `%USERPROFILE%\Documents\maya\2026\scripts`, []portableFile{
		{`userSetup.mel`, "Maya help, startup scripts: userSetup.mel"},
		{`userSetup.py`, "Maya help, startup scripts: userSetup.py"},
	}},
	{"mirc", `%APPDATA%\mIRC\scripts`, []portableFile{
		{`example.mrc`, "mIRC help, Remote: .mrc"},
	}},
	{"mixxx", `%LOCALAPPDATA%\Mixxx\controllers`, []portableFile{
		{`Example.midi.xml`, "mixxxdj/mixxx src/controllers/defs_controllers.h:26"},
		{`Example.hid.xml`, "mixxxdj/mixxx src/controllers/defs_controllers.h:25"},
		{`Example.bulk.xml`, "mixxxdj/mixxx src/controllers/defs_controllers.h:27"},
		{`Example-scripts.js`, "mixxxdj/mixxx res/controllers: the script of a mapping"},
		{`Screens\Example.qml`, "mixxxdj/mixxx res/controllers: the screen of a controller"},
	}},
	{"mpv", `%APPDATA%\mpv\scripts`, []portableFile{
		{`example.lua`, "mpv-player/mpv DOCS/man/lua.rst:32"},
		{`example\main.js`, "mpv-player/mpv DOCS/man/lua.rst:56"},
	}},
	{"mpv", `%APPDATA%\mpv\script-opts`, []portableFile{
		{`osc.conf`, "mpv-player/mpv DOCS/man/mpv.rst:1888"},
		{`stats.conf`, "mpv-player/mpv player/lua/stats.lua:97"},
	}},
	{"mpv", `%APPDATA%\mpv.net\scripts`, []portableFile{
		{`example.lua`, "mpv.net manual, Config Folder: scripts of mpv"},
		{`example\main.js`, "mpv.net manual, Config Folder: scripts of mpv"},
	}},
	{"mpv", `%APPDATA%\mpv.net\script-opts`, []portableFile{
		{`osc.conf`, "mpv.net manual, Config Folder: the options of scripts"},
		{`stats.conf`, "mpv.net manual, Config Folder: the options of scripts"},
	}},
	{"neovim", `%LOCALAPPDATA%\nvim\lua`, []portableFile{
		{`example\plugin\init.lua`, "neovim/neovim runtime/doc/options.txt, runtimepath: Lua modules at any depth"},
	}},
	{"neovim", `%LOCALAPPDATA%\nvim\after`, []portableFile{
		{`plugin\example.lua`, "neovim/neovim runtime/doc/options.txt, runtimepath: after"},
		{`ftplugin\example.vim`, "neovim/neovim runtime/doc/options.txt, runtimepath: after"},
		{`queries\lua\highlights.scm`, "neovim/neovim runtime/doc/treesitter.txt: queries"},
	}},
	{"neovim", `%LOCALAPPDATA%\nvim\colors`, []portableFile{
		{`example.lua`, "neovim/neovim runtime/doc/syntax.txt: a colour scheme"},
		{`example.vim`, "neovim/neovim runtime/doc/syntax.txt: a colour scheme"},
	}},
	{"nuke", `%USERPROFILE%\.nuke\python`, []portableFile{
		{`menu.py`, "Nuke Python developer guide: menu.py"},
	}},
	{"nuke", `%USERPROFILE%\.nuke\gizmos`, []portableFile{
		{`example.gizmo`, "Nuke online help, Creating and Accessing Gizmos: .gizmo"},
	}},
	{"nuke", `%USERPROFILE%\.nuke\ToolSets`, []portableFile{
		{`Example\example.nk`, "Nuke online help, ToolSets: .nk"},
	}},
	{"nushell", `%APPDATA%\nushell\autoload`, []portableFile{
		{`example.nu`, "nushell/nushell.github.io book/configuration.md:77"},
	}},
	{"openscad", `%USERPROFILE%\Documents\OpenSCAD\libraries`, []portableFile{
		{`Example\example.scad`, "openscad/MCAD: a library is .scad files"},
		{`Example\example.stl`, "openscad/openscad src/core/ImportNode.cc:80"},
		{`Example\example.svg`, "openscad/openscad src/core/ImportNode.cc:85"},
	}},
	{"paint-net", `%ProgramFiles%\paint.net\Effects`, []portableFile{
		{`Example\example.dll`, "Paint.NET documentation, Install Plugins: .dll, also in a subfolder"},
	}},
	{"renoise", `%APPDATA%\Renoise\V3.5.4\Scripts`, []portableFile{
		{`Tools\org.example.Tool.xrnx\main.lua`, "renoise/xrnx docs/start/tool.md:18"},
		{`Tools\org.example.Tool.xrnx\manifest.xml`, "renoise/xrnx docs/start/tool.md:19"},
		{`Tools\org.example.Tool.xrnx\images\example.png`, "renoise/xrnx docs/start/tool.md:35: bitmaps and samples"},
	}},
	{"scribus", `%APPDATA%\Scribus\scripts`, []portableFile{
		{`example.py`, "Scribus documentation, Scripter: .py"},
	}},
	{"wezterm", `~/.config/wezterm`, []portableFile{
		{`wezterm.lua`, "wezterm/wezterm docs/config/files.md"},
		{`modules\example.lua`, "wezterm/wezterm docs/config/files.md: a module of the person"},
		{`colors\example.toml`, "wezterm/wezterm config/src/config.rs:1453, :1468: colour schemes"},
		{`backdrops\example.jpg`, "wezterm/wezterm docs/config/lua/config/background.md: an image"},
		{`fonts\example.ttf`, "wezterm/wezterm docs/config/lua/config/font_dirs.md: fonts beside the configuration"},
	}},
	{"windsurf", `%USERPROFILE%\.codeium\windsurf\global_workflows`, []portableFile{
		{`example.md`, "Windsurf documentation, Workflows: Markdown files"},
	}},
	{"xyplorer", `%APPDATA%\XYplorer\Scripts`, []portableFile{
		{`example.xys`, "XYplorer help, Scripting: .xys"},
		{`example.xyi`, "XYplorer help, Scripting, Include statement: .xyi"},
	}},
}

// loginLikeNames are file names under which programs and scripts keep a login.
var loginLikeNames = []string{
	"token", "tokens", ".token", "credentials", "credentials.json", "credentials.xml", ".netrc", "_netrc", ".npmrc", ".pypirc",
	".pgpass", ".env", ".env.local", "key.txt", "api_key.txt", "password.txt", "login.txt", "secrets.yaml", "secrets.toml", "secret.properties",
	"login.cfg", "login.conf", "auth.json", "oauth.dat", "session.db", "cookies.sqlite", "cookies.sqlite3", "token.pickle", "account.ini", "settings.json",
	"config.ini", "config.toml", "config.xml", "preferences.xml", "server.key", "client.pem", "id_rsa", "id_ed25519", "keystore.p12", "certificate.pfx",
	"vault.kdbx", "SASL.hsh", "data.bin", "output.log",
}

// TestShippedScriptFoldersLeaveLoginsBehind catches a script folder from which
// a login can travel. A script writes the login of its service beside itself
// under any name, so no list of names to leave out can be complete.
func TestShippedScriptFoldersLeaveLoginsBehind(t *testing.T) {
	for _, row := range scriptFolderRows {
		// The folder of the invented machine takes this name.
		t.Run(row.module+"/"+strings.NewReplacer("%", "", "$", "").Replace(row.folder), func(t *testing.T) {
			var logins, kept []string
			folder := strings.Replace(row.folder, "${instance.root}", foundFolders[row.module], 1)
			for _, name := range loginLikeNames {
				for _, copyOf := range []string{"", ".bak", "~"} {
					logins = append(logins,
						folder+`\`+strings.ToLower(name)+copyOf,
						folder+`\Invented-Folder\`+strings.ToUpper(name)+strings.ToUpper(copyOf))
				}
			}
			logins = append(logins, folder+`\.git\config`, folder+`\Invented-Folder\.git\config`)
			for _, file := range row.kept {
				if file.source == "" {
					t.Errorf("%s has no source", file.path)
				}
				kept = append(kept, folder+`\`+file.path)
			}

			logins, kept = onOneMachine(logins), onOneMachine(kept)
			machine := t.TempDir()
			writeInventedFiles(t, machine, loginLikeFile, logins)
			writeInventedFiles(t, machine, keptByAPerson, kept)
			captured := captureInventedMachine(t, loadShippedApp(t, row.module), shippedCredentialRow{module: row.module}, machine)

			for name, content := range captured {
				if containsText(content, loginLikeFile) {
					t.Errorf("%s holds a login: %.120q", name, content)
				}
			}
			for _, file := range fileMarkers(keptByAPerson, kept) {
				found := false
				for _, content := range captured {
					found = found || containsText(content, file)
				}
				if !found {
					t.Errorf("the capture lost %q", file)
				}
			}
		})
	}
}

// scriptFolderNames are the names that apps give to a folder for scripts,
// macros, plug-ins or add-ons.
var scriptFolderNames = []string{
	"addons", "add-ons", "after", "autoload", "basic", "commands", "compiler", "controller scripts", "controllers",
	"effects", "extensions", "ftdetect", "ftplugin", "gizmos", "indent", "init.d", "lib", "libraries", "lisp", "lsp", "lua", "macro", "macros",
	"otls", "packages", "plugin", "plugins", "plug-ins", "profile.d", "python", "python_panels", "queries", "rules", "script_templates",
	"script-opts", "scripts", "seexpr_scripts", "syntax", "toolbar", "toolsets", "user-lisp", "usermacros", "workflows",
}

// dataFilesWithASource names the lists that take a type for any data, because the
// app gives its files names that no list can know, and a source says what they hold.
var dataFilesWithASource = map[string]string{
	"after-effects ModifiedWorkspaces *.xml": "helpx.adobe.com/after-effects/using/workspaces-panels-viewers.html: workspaces are XML files in this folder",
	"antidupl *.xml":                         "ermig1979/AntiDupl src/AntiDupl.NET.WinForms/CoreOptions.cs: a profile. It is no folder of scripts",
	"equalizer-apo *.txt":                    "Equalizer APO Editor/MainWindow.cpp: the filters. It is no folder of scripts",
	"equalizer-apo *.csv":                    "Equalizer APO Editor: a frequency response for the filter GraphicEQ",
	"fences *.xml":                           "medovanx/shelves crates/shelves-core/src/model/fences_import.rs: the snapshots of the desktop. It is no folder of scripts, and the licence is License.sig",
	"geany *.conf":                           "geany/geany src/highlighting.c, add_color_scheme_items: a colour scheme. It is no folder of scripts, and Geany lists no other file there",
	"prusaslicer *.ini":                      "prusa3d/PrusaSlicer src/libslic3r/Preset.cpp, load_presets: a filament or a resin. It is no folder of scripts, and PrusaSlicer reads no other file there",
}

// jetBrainsModules are the apps with the options and folders of the IntelliJ platform.
var jetBrainsModules = []string{
	"android-studio", "clion", "datagrip", "goland", "intellij-idea",
	"phpstorm", "pycharm", "pycharm-professional", "rider", "rubymine", "rustrover", "webstorm",
}

// jetBrainsFolders are the folders of these apps that hold one file for each thing that a
// person made. jetbrains.com/help/idea/directories-used-by-the-ide-to-store-settings-caches-plugins-and-logs.html
// names what each one holds.
var jetBrainsFolders = map[string]string{
	"keymaps *.xml":    "KeymapManagerImpl: a keymap",
	"templates *.xml":  "TemplateSettings: a group of live templates",
	"codestyles *.xml": "PersistableCodeStyleSchemes: a code style",
	"inspection *.xml": "ApplicationInspectionProfileManagerBase: an inspection profile",
}

// foldersOfOtherThings have the name of a script folder but hold no code of the
// person.
var foldersOfOtherThings = map[string]string{
	`audacity %APPDATA%\audacity\Macros`:         "Audacity writes a list of its own commands for each macro",
	`drawio-desktop %APPDATA%\draw.io\libraries`: "draw.io writes a list of shapes for each library",
}

// dataType is a file type that programs use for data of any kind.
var dataType = regexp.MustCompile(`(?i)^\*\.(json|xml|ini|cfg|conf|config|txt|yaml|yml|toml|properties|db|sqlite|dat|csv|log|bin|env|key|pem)$`)

// TestShippedScriptFoldersNameTheFilesThatTravel catches a script folder that
// travels whole, and a list that names a type in which a script can keep a
// login.
func TestShippedScriptFoldersNameTheFilesThatTravel(t *testing.T) {
	shipped := loadShippedCatalogue(t)
	for _, row := range scriptFolderRows {
		found := false
		for _, file := range everyCapturedFile(shipped[row.module]) {
			found = found || strings.EqualFold(file.Source, row.folder) && len(file.IncludeGlobs) > 0
		}
		if !found {
			t.Errorf("%s: %s names no files that travel", row.module, row.folder)
		}
	}
	for id, module := range shipped {
		lists := map[string][]string{}
		for _, capture := range captureDefinitions(module) {
			// One physical folder can split into separate payloads. Compare the
			// union of its types, keeping different generations independent.
			bySource := map[string][]string{}
			for _, file := range capture.Files {
				if len(file.IncludeGlobs) > 0 {
					source := strings.ToLower(strings.ReplaceAll(file.Source, `\`, "/"))
					bySource[source] = append(bySource[source], file.IncludeGlobs...)
				}
			}
			for source, globs := range bySource {
				name := path.Base(source)
				slices.Sort(globs)
				globs = slices.Compact(globs)
				if other, seen := lists[name]; seen && !slices.Equal(other, globs) {
					t.Errorf("%s: %s names other files than the folder of another version", id, source)
				}
				lists[name] = globs
			}
		}
		for _, file := range everyCapturedFile(module) {
			segments := strings.Split(strings.ReplaceAll(file.Source, `\`, "/"), "/")
			name := strings.ToLower(segments[len(segments)-1])
			withheld := module.Secrets != nil && CapturePathMatchesSecrets(file.Source, module.Secrets.Files)
			if len(file.IncludeGlobs) == 0 && !withheld && slices.Contains(scriptFolderNames, name) && foldersOfOtherThings[id+" "+file.Source] == "" {
				t.Errorf("%s: %s is a script folder and has no includeGlobs", id, file.Source)
			}
			if file.IncludeGlobs != nil && len(file.IncludeGlobs) == 0 {
				t.Errorf("%s: %s has an empty includeGlobs, so its whole folder travels", id, file.Source)
			}
			for _, glob := range file.IncludeGlobs {
				portable := strings.ReplaceAll(glob, `\`, "/")
				last := path.Base(portable)
				if _, err := path.Match(last, "example"); err != nil {
					t.Errorf("%s: %s: %q is malformed", id, file.Source, glob)
				}
				if strings.Trim(last, "*?.") == "" {
					t.Errorf("%s: %s: %q names no file type", id, file.Source, glob)
				}
				below, inInstance := strings.CutPrefix(file.Source, `${instance.root}\`)
				named := id + " " + glob
				if inInstance {
					named = id + " " + below + " " + glob
				}
				if !strings.Contains(portable, "/") && dataType.MatchString(last) && dataFilesWithASource[named] == "" && !(inInstance && slices.Contains(jetBrainsModules, id) && jetBrainsFolders[below+" "+glob] != "") {
					t.Errorf("%s: %s: %q is a type for any data; name the file or its folder", id, file.Source, glob)
				}
			}
		}
	}
}

func loadShippedCatalogue(t *testing.T) map[string]*modules.Module {
	t.Helper()
	apps, err := os.ReadDir(filepath.Join("..", "..", "..", "modules", "apps"))
	if err != nil {
		t.Fatal(err)
	}
	shipped := map[string]*modules.Module{}
	for _, app := range apps {
		if app.IsDir() {
			shipped[app.Name()] = loadShippedApp(t, app.Name())
		}
	}
	return shipped
}

// everyCapturedFile returns the captured places of module for every system and
// every generation.
func everyCapturedFile(module *modules.Module) []modules.CaptureFile {
	var files []modules.CaptureFile
	for _, capture := range captureDefinitions(module) {
		files = append(files, capture.Files...)
	}
	return files
}

func captureDefinitions(module *modules.Module) []*modules.CaptureDef {
	if module == nil {
		return nil
	}
	captures := []*modules.CaptureDef{module.Capture}
	configs := []*modules.ConfigDef{module.Config}
	for _, variant := range module.Platforms {
		captures = append(captures, variant.Capture)
		configs = append(configs, variant.Config)
	}
	for _, config := range configs {
		if config == nil {
			continue
		}
		for _, set := range config.Sets {
			for _, generation := range set.Generations {
				captures = append(captures, generation.Capture)
			}
		}
	}
	return slices.DeleteFunc(captures, func(capture *modules.CaptureDef) bool { return capture == nil })
}

// onOneMachine makes paths below a folder of a module into paths on a machine:
// a folder that the module names with a wildcard gets one name.
func onOneMachine(paths []string) []string {
	named := make([]string, 0, len(paths))
	for _, name := range paths {
		if strings.HasPrefix(name, "~/") {
			name = strings.ReplaceAll(name, `\`, "/")
		}
		named = append(named, strings.ReplaceAll(name, "*", "0"))
	}
	return named
}
