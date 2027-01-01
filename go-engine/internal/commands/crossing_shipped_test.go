// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/distro"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/driver/packagekit"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The places of the shipped modules, as plain text. The save holds each name below
// configs/<app>/. A folder ends with a separator, and the name follows it.
var shippedCrossings = []struct{ app, names, windows, linux string }{
	{"alacritty", "alacritty.toml themes/", `%APPDATA%\alacritty\`, "settings/alacritty/"},
	{"antigravity-ide", "settings.json keybindings.json snippets/ tasks.json", `%APPDATA%\Antigravity IDE\User\`, "settings/Antigravity IDE/User/"},
	{"arduino-ide", "keymaps.json", `%USERPROFILE%\.arduinoIDE\`, ".arduinoIDE/"},
	{"bat", "config themes/ syntaxes/", `%APPDATA%\bat\`, "settings/bat/"},
	{"bitwig-studio", "Controller Scripts/", `%USERPROFILE%\Documents\Bitwig Studio\Controller Scripts`, "Bitwig Studio/Controller Scripts"},
	{"calibre", "shortcuts", `%APPDATA%\calibre\`, ".var/app/com.calibre_ebook.calibre/config/calibre/"},
	{"cherrytree", "styles/", `%LOCALAPPDATA%\cherrytree\`, ".var/app/net.giuspen.cherrytree/config/cherrytree/"},
	{"claude-code", "CLAUDE.md commands/ keybindings.json rules/ agents/ skills/ output-styles/", `%USERPROFILE%\.claude\`, ".claude/"},
	{"copyq", "themes/", `%APPDATA%\copyq\`, ".var/app/com.github.hluk.copyq/config/copyq/"},
	{"cursor", "settings.json keybindings.json snippets/", `%APPDATA%\Cursor\User\`, "settings/Cursor/User/"},
	{"darktable", "shortcutsrc user.css luarc lua/", `%LOCALAPPDATA%\darktable\`, ".var/app/org.darktable.Darktable/config/darktable/"},
	{"dbeaver", "global-settings.ini", `%APPDATA%\DBeaverData\settings\`, ".var/app/io.dbeaver.DBeaverCommunity/data/DBeaverData/settings/"},
	{"dbeaver", "Scripts/", `%APPDATA%\DBeaverData\workspace6\General\`, ".var/app/io.dbeaver.DBeaverCommunity/data/DBeaverData/workspace6/General/"},
	{"dolphin-emulator", "documents-GameSettings", `%USERPROFILE%\Documents\Dolphin Emulator\GameSettings`, ".var/app/org.DolphinEmu.dolphin-emu/data/dolphin-emu/GameSettings"},
	{"dolphin-emulator", "documents-Styles", `%USERPROFILE%\Documents\Dolphin Emulator\Styles`, ".var/app/org.DolphinEmu.dolphin-emu/data/dolphin-emu/Styles"},
	{"dolphin-emulator", "documents-Themes", `%USERPROFILE%\Documents\Dolphin Emulator\Themes`, ".var/app/org.DolphinEmu.dolphin-emu/data/dolphin-emu/Themes"},
	{"emacs", "early-init.el abbrev_defs user-lisp/", `%APPDATA%\.emacs.d\`, ".emacs.d/"},
	{"espanso", "config/ match/", `%APPDATA%\espanso\`, "settings/espanso/"},
	{"eza", "theme.appdata.yml", `%APPDATA%\eza\theme.yml`, "settings/eza/theme.yml"},
	{"fastfetch", "config.xdg.jsonc", `%USERPROFILE%\.config\fastfetch\config.jsonc`, "settings/fastfetch/config.jsonc"},
	{"freeplane", "1.12.x-accelerator.properties", `%APPDATA%\Freeplane\1.12.x\accelerator.properties`, ".var/app/org.freeplane.App/config/freeplane/1.12.x/accelerator.properties"},
	{"freeplane", "1.12.x-accelerators", `%APPDATA%\Freeplane\1.12.x\accelerators`, ".var/app/org.freeplane.App/config/freeplane/1.12.x/accelerators"},
	{"freeplane", "1.12.x-formats.xml", `%APPDATA%\Freeplane\1.12.x\formats.xml`, ".var/app/org.freeplane.App/config/freeplane/1.12.x/formats.xml"},
	{"gajim", "shortcuts.json theme/", `%APPDATA%\Gajim\`, ".var/app/org.gajim.Gajim/config/gajim/"},
	{"geany", "keybindings.conf colorschemes/", `%APPDATA%\geany\`, ".var/app/org.geany.Geany/config/geany/"},
	{"github-cli", "config.yml", `%APPDATA%\GitHub CLI\`, "settings/gh/"},
	{"godot", "text_editor_themes/ script_templates/ feature_profiles/", `%APPDATA%\Godot\`, ".var/app/org.godotengine.Godot/config/godot/"},
	{"google-antigravity", "GEMINI.md AGENTS.md", `%USERPROFILE%\.gemini\`, ".gemini/"},
	{"google-antigravity", "rules/ agents/ skills/", `%USERPROFILE%\.gemini\config\`, ".gemini/config/"},
	{"google-antigravity", "config-GEMINI.md", `%USERPROFILE%\.gemini\config\GEMINI.md`, ".gemini/config/GEMINI.md"},
	{"google-antigravity", "config-AGENTS.md", `%USERPROFILE%\.gemini\config\AGENTS.md`, ".gemini/config/AGENTS.md"},
	{"handbrake", "presets.json", `%APPDATA%\HandBrake\`, ".var/app/fr.handbrake.ghb/config/ghb/"},
	{"hexchat", "colors.conf pevents.conf", `%APPDATA%\HexChat\`, ".var/app/io.github.Hexchat/config/hexchat/"},
	{"heidisql", "Snippets/", `%USERPROFILE%\Documents\HeidiSQL\Snippets`, "settings/heidisql/Snippets"},
	{"helix", "config.toml languages.toml themes/", `%APPDATA%\helix\`, "settings/helix/"},
	{"inkscape", "keys/ templates/", `%APPDATA%\inkscape\`, ".var/app/org.inkscape.Inkscape/config/inkscape/"},
	{"joplin", "keymap-desktop.json userstyle.css userchrome.css plugins/", `%USERPROFILE%\.config\joplin-desktop\`, ".config/joplin-desktop/"},
	{"k9s", "aliases.yaml hotkeys.yaml views.yaml skins/", `%LOCALAPPDATA%\k9s\`, "settings/k9s/"},
	{"kdenlive", "data/", `%APPDATA%\kdenlive`, ".var/app/org.kde.kdenlive/data/kdenlive"},
	{"krita", "kritashortcutsrc", `%LOCALAPPDATA%\`, ".var/app/org.kde.krita/config/"},
	{"krita", "paintoppresets/ brushes/ preset_icons/ gradients/ palettes/ patterns/ gamutmasks/ symbols/ asl/ layerstyles/ css_styles/ seexpr_scripts/ workspaces/ tasksets/ input/ shortcuts/ color-schemes/ templates/ tags/", `%APPDATA%\krita\`, ".var/app/org.kde.krita/data/krita/"},
	{"lazydocker", "config.yml", `%APPDATA%\lazydocker\`, "settings/lazydocker/"},
	{"lapce", "keymaps.toml", `%APPDATA%\lapce\Lapce-Stable\config\`, ".var/app/dev.lapce.lapce/config/lapce-stable/"},
	{"lapce", "themes/", `%LOCALAPPDATA%\lapce\Lapce-Stable\data\`, ".var/app/dev.lapce.lapce/data/lapce-stable/"},
	{"lazygit", "config-legacy.yml", `%APPDATA%\jesseduffield\lazygit\config.yml`, "settings/lazygit/config.yml"},
	{"libreoffice", "autocorr/ autotext/ basic/ template/ wordbook/ Scripts/", `%APPDATA%\LibreOffice\4\user\`, ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/"},
	{"libreoffice", "soffice.cfg/ standard.soc standard.soe standard.sod standard.soh standard.sog standard.sob standard.sop", `%APPDATA%\LibreOffice\4\user\config\`, ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/config/"},
	{"marktext", "keybindings.json", `%APPDATA%\marktext\`, ".var/app/com.github.marktext.marktext/config/marktext/"},
	{"mixxx", "effects.xml Custom.kbd.cfg controllers/", `%LOCALAPPDATA%\Mixxx\`, ".var/app/org.mixxx.Mixxx/.mixxx/"},
	{"mongodb-compass", "FavoriteQueries/ SavedPipelines/", `%APPDATA%\MongoDB Compass\`, ".var/app/com.mongodb.Compass/config/MongoDB Compass/"},
	{"mpv", "input.conf script-opts/ scripts/ shaders/", `%APPDATA%\mpv\`, ".var/app/io.mpv.Mpv/config/mpv/"},
	{"neovim", "init.lua filetype.lua lua/ lsp/ queries/", `%LOCALAPPDATA%\nvim\`, "settings/nvim/"},
	{"nextcloud", "sync-exclude.lst", `%APPDATA%\Nextcloud\`, ".var/app/com.nextcloud.desktopclient.nextcloud/config/Nextcloud/"},
	{"nushell", "config.nu env.nu login.nu autoload/", `%APPDATA%\nushell\`, "settings/nushell/"},
	{"openscad", "libraries/", `%USERPROFILE%\Documents\OpenSCAD\`, ".local/share/OpenSCAD/"},
	{"openscad", "templates/ color-schemes/", `%LOCALAPPDATA%\OpenSCAD\`, ".var/app/org.openscad.OpenSCAD/config/OpenSCAD/"},
	{"pcsx2", "gamesettings/ cheats/ patches/", `%USERPROFILE%\Documents\PCSX2\`, ".var/app/net.pcsx2.PCSX2/config/PCSX2/"},
	{"powershell-profile", "PS7_Microsoft.PowerShell_profile.ps1", `%USERPROFILE%\Documents\PowerShell\Microsoft.PowerShell_profile.ps1`, "settings/powershell/Microsoft.PowerShell_profile.ps1"},
	{"powershell-profile", "PS7_profile.ps1", `%USERPROFILE%\Documents\PowerShell\profile.ps1`, "settings/powershell/profile.ps1"},
	{"prusaslicer", "filament/ sla_material/", `%APPDATA%\PrusaSlicer\`, ".var/app/com.prusa3d.PrusaSlicer/config/PrusaSlicer/"},
	{"rawtherapee", "camconst.json profiles/", `%LOCALAPPDATA%\RawTherapee\`, ".var/app/com.rawtherapee.RawTherapee/config/RawTherapee/"},
	{"rstudio", "rstudio-prefs.json keybindings/ snippets/ templates/ themes/", `%APPDATA%\RStudio\`, "settings/rstudio/"},
	{"shotcut", "presets/ profiles/ transitions/", `%LOCALAPPDATA%\Meltytech\Shotcut\`, ".var/app/org.shotcut.Shotcut/data/Meltytech/Shotcut/"},
	{"smplayer", "themes/", `%USERPROFILE%\.smplayer\`, ".var/app/info.smplayer.SMPlayer/config/smplayer/"},
	{"starship", "starship.toml", `%USERPROFILE%\.config\`, ".config/"},
	{"sublime-text", "Preferences.sublime-settings", `%APPDATA%\Sublime Text\Packages\User\Preferences.sublime-settings`, ".var/app/com.sublimehq.SublimeText/config/sublime-text/Packages/User/Preferences.sublime-settings"},
	{"sublime-text", "Default (Windows).sublime-keymap", `%APPDATA%\Sublime Text\Packages\User\Default (Windows).sublime-keymap`, ".var/app/com.sublimehq.SublimeText/config/sublime-text/Packages/User/Default (Linux).sublime-keymap"},
	{"sublime-text", "Default (Windows).sublime-mousemap", `%APPDATA%\Sublime Text\Packages\User\Default (Windows).sublime-mousemap`, ".var/app/com.sublimehq.SublimeText/config/sublime-text/Packages/User/Default (Linux).sublime-mousemap"},
	{"typora", "conf.user.json", `%APPDATA%\Typora\conf\`, ".var/app/io.typora.Typora/config/Typora/conf/"},
	{"typora", "themes/", `%APPDATA%\Typora\`, ".var/app/io.typora.Typora/config/Typora/"},
	{"vagrant", "Vagrantfile aliases", `%USERPROFILE%\.vagrant.d\`, ".vagrant.d/"},
	{"vscode", "settings.json keybindings.json snippets/ tasks.json", `%APPDATA%\Code\User\`, ".var/app/com.visualstudio.code/config/Code/User/"},
	{"vscodium", "settings.json keybindings.json snippets/ tasks.json", `%APPDATA%\VSCodium\User\`, ".var/app/com.vscodium.codium/config/VSCodium/User/"},
	{"wireshark", "cfilters dfilters dmacros dfilter_buttons colorfilters disabled_protos hosts ethers services manuf", `%APPDATA%\Wireshark\`, ".var/app/org.wireshark.Wireshark/config/wireshark/"},
	{"yazi", "yazi.toml keymap.toml theme.toml", `%APPDATA%\yazi\config\`, "settings/yazi/"},
	{"zed", "keymap.json themes/ snippets/", `%APPDATA%\Zed\`, ".var/app/dev.zed.Zed/config/zed/"},
	{"zellij", "config.kdl layouts/ themes/", `%APPDATA%\Zellij\config\`, ".config/zellij/"},
	{"zettlr", "custom.css dict/", `%APPDATA%\Zettlr\`, ".var/app/com.zettlr.Zettlr/config/Zettlr/"},
}

// fileIn gives a name that the module saves from its folder.
func fileIn(app, folder string) string {
	return cmp.Or(map[string]string{"bitwig-studio/Controller Scripts/": "one.js", "claude-code/commands/": "one.md", "claude-code/output-styles/": "one.md", "dbeaver/Scripts/": "one.sql", "geany/colorschemes/": "one.conf", "heidisql/Snippets/": "one.sql", "prusaslicer/filament/": "one.ini", "prusaslicer/sla_material/": "one.ini", "mpv/script-opts/": "osc.conf", "mpv/scripts/": "one.lua", "mpv/scripts-windows/": "one.dll", "mpv/shaders/": "one.glsl"}[app+"/"+folder], map[string]string{"Scripts/": "one.py", "agents/": "one.md", "autoload/": "one.nu", "basic/": "one.xba", "controllers/": "one.js", "libraries/": "one.scad", "lsp/": "one.lua", "lua/": "one.lua", "plugins/": "one.jpl", "queries/": "one.scm", "rules/": "one.md", "script_templates/": "one.gd", "seexpr_scripts/": "one.kse", "skills/": "one.md", "user-lisp/": "one.el"}[folder], "one")
}

// These have a place on Windows only, or another file comes to their place.
var shippedStaying = []struct{ app, name, windows string }{
	{"alacritty", "alacritty.yml", `%APPDATA%\alacritty\`},
	{"arduino-ide", "settings.json", `%USERPROFILE%\.arduinoIDE\`},
	{"calibre", "gui.json", `%APPDATA%\calibre\`},
	{"cherrytree", "print.cfg", `%LOCALAPPDATA%\cherrytree\`},
	{"cherrytree", "lang", `%LOCALAPPDATA%\cherrytree\`},
	{"cherrytree", "language-specs/", `%LOCALAPPDATA%\cherrytree\`},
	{"cursor", "rules/", `%USERPROFILE%\.cursor\`},
	{"darktable", "data.db", `%LOCALAPPDATA%\darktable\`},
	{"darktable", "styles/", `%LOCALAPPDATA%\darktable\`},
	{"dolphin-emulator", "appdata-GFX.ini", `%APPDATA%\Dolphin Emulator\Config\GFX.ini`},
	{"dolphin-emulator", "appdata-Profiles", `%APPDATA%\Dolphin Emulator\Config\Profiles`},
	{"dolphin-emulator", "documents-GFX.ini", `%USERPROFILE%\Documents\Dolphin Emulator\Config\GFX.ini`},
	{"dolphin-emulator", "documents-Profiles", `%USERPROFILE%\Documents\Dolphin Emulator\Config\Profiles`},
	{"dolphin-emulator", "appdata-GameSettings", `%APPDATA%\Dolphin Emulator\GameSettings`},
	{"dolphin-emulator", "appdata-Styles", `%APPDATA%\Dolphin Emulator\Styles`},
	{"dolphin-emulator", "appdata-Themes", `%APPDATA%\Dolphin Emulator\Themes`},
	{"emacs", "bookmarks", `%APPDATA%\.emacs.d\`},
	{"emacs", "lisp/", `%APPDATA%\.emacs.d\`},
	{"emacs", "snippets/", `%APPDATA%\.emacs.d\`},
	{"emacs", "themes/", `%APPDATA%\.emacs.d\`},
	{"eza", "theme.yml", `%USERPROFILE%\.config\eza\`},
	{"fastfetch", "config.jsonc", `%APPDATA%\fastfetch\`},
	{"godot", "editor_layouts.cfg", `%APPDATA%\Godot\`},
	{"handbrake", "settings.json", `%APPDATA%\HandBrake\`},
	{"k9s", "config.yaml", `%LOCALAPPDATA%\k9s\`},
	{"k9s", "plugins.yaml", `%LOCALAPPDATA%\k9s\`},
	{"kdenlive", "kdenlive-layoutsrc", `%LOCALAPPDATA%\`},
	{"kdenlive", "kdenliveui.rc", `%LOCALAPPDATA%\kxmlgui5\kdenlive\`},
	{"krita", "kritadisplayrc", `%LOCALAPPDATA%\`},
	{"krita", "sessions/", `%APPDATA%\krita\`},
	{"krita", "windowlayouts/", `%APPDATA%\krita\`},
	{"lapce", "settings.toml", `%APPDATA%\lapce\Lapce-Stable\config\`},
	{"lazygit", "config-localappdata.yml", `%LOCALAPPDATA%\lazygit\config.yml`},
	{"lazygit", "config-appdata.yml", `%APPDATA%\lazygit\config.yml`},
	{"libreoffice", "gallery/", `%APPDATA%\LibreOffice\4\user\`},
	{"marktext", "preferences.json", `%APPDATA%\marktext\`},
	{"marktext", "themes/", `%APPDATA%\marktext\`},
	{"mixxx", "soundconfig.xml", `%LOCALAPPDATA%\Mixxx\`},
	{"mixxx", "samplers.xml", `%LOCALAPPDATA%\Mixxx\`},
	{"mpv", "mpv.conf", `%APPDATA%\mpv\`},
	{"mpv", "mpv.net-input.conf", `%APPDATA%\mpv.net\input.conf`},
	{"mpv", "scripts-windows/", `%APPDATA%\mpv\scripts`},
	{"neovim", "init.vim", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "ginit.vim", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "after/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "autoload/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "colors/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "compiler/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "ftdetect/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "ftplugin/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "indent/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "snippets/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "spell/", `%LOCALAPPDATA%\nvim\`},
	{"neovim", "syntax/", `%LOCALAPPDATA%\nvim\`},
	{"pcsx2", "inputprofiles/", `%USERPROFILE%\Documents\PCSX2\`},
	{"pcsx2", "custom_properties.ini", `%USERPROFILE%\Documents\PCSX2\inis\`},
	{"powershell-profile", "PS5_Microsoft.PowerShell_profile.ps1", `%USERPROFILE%\Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1`},
	{"powershell-profile", "PS5_profile.ps1", `%USERPROFILE%\Documents\WindowsPowerShell\profile.ps1`},
	{"rawtherapee", "options", `%LOCALAPPDATA%\RawTherapee\`},
	{"rstudio", "dictionaries-custom", `%APPDATA%\RStudio\dictionaries\custom`},
	{"smplayer", "styles.ass", `%USERPROFILE%\.smplayer\`},
	{"smplayer", "shortcuts/", `%USERPROFILE%\.smplayer\`},
	{"wireshark", "vlans", `%APPDATA%\Wireshark\`},
	{"yazi", "init.lua", `%APPDATA%\yazi\config\`},
}

// linuxWith is a computer that has each app: as a Flatpak, as a package of the distribution, or
// else as a package of Nix.
func linuxWith(t *testing.T, catalog map[string]*modules.Module, apps ...string) (home string) {
	t.Helper()
	return linuxWithPackages(t, catalog, distro.Release{ID: "ubuntu", Version: "26.04", Manager: distro.APT}, apps...)
}

func linuxWithPackages(t *testing.T, catalog map[string]*modules.Module, osRelease distro.Release, apps ...string) string {
	t.Helper()
	flatpaks, packages, present := map[string]bool{}, map[string]bool{}, []string{}
	for _, app := range apps {
		linux := catalog["apps."+app].Platforms[modules.PlatformLinux]
		if linux.Install == nil {
			t.Fatalf("%s has no Linux install", app)
		}
		if linux.Install.Driver == "flatpak" {
			flatpaks[linux.Install.Ref] = true
		} else if linux.Install.Driver == "packagekit" {
			packages[linux.Install.Ref] = true
		} else if names := linux.Equivalents[string(osRelease.Manager)]; len(names) > 0 {
			packages[names[0]] = true
		} else {
			present = append(present, app)
		}
	}
	home := linuxHost{catalog: catalog, present: present}.use(t)
	native, err := os.ReadFile(filepath.Join("..", "..", "..", "catalog", "native-packages.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeRepoFile(t, os.Getenv("ENDSTATE_ROOT"), "catalog/native-packages.json", string(native))
	release, resolve := hostReleaseFn, packagekitResolveFn
	t.Cleanup(func() { hostReleaseFn, packagekitResolveFn = release, resolve })
	hostReleaseFn = func() (distro.Release, error) {
		return osRelease, nil
	}
	packagekitResolveFn = func(context.Context, []packagekit.Request) ([]packagekit.Resolution, error) {
		return nil, packagekit.ErrUnavailable // so the answer of the package manager counts
	}
	installedAt := map[string]time.Time{} // of every driver that a run makes
	withLinuxLanes(t, func() (driver.Driver, error) {
		return &fakeBrewDriver{installed: flatpaks, installedAt: installedAt}, nil
	}, fakeHostPackages{manager: osRelease.Manager, installed: packages})
	return home
}

// The folders below a crossing one whose files exist to hold a key or a typed address. The whole
// folder stays.
var shippedKeyFolders = []string{"kdenlive/data/resourceproviders", "mpv/scripts/sponsorblock_shared", "shotcut/presets/NetworkProducerWidget"}

// A folder that crosses brings what the app keeps there, and nothing that its module leaves out
// for a login. An app reads a file of such a folder by any name, so the rule names the whole
// folder. A folder with a list of file types brings only these.
func TestAShippedFolderLeavesOutWhatHoldsALogin(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for id, module := range catalog {
		crossings := module.CrossingsBetween(modules.PlatformWindows, modules.PlatformLinux)
		if len(crossings) == 0 {
			continue
		}
		crosses := bundle.FileOfASave(module, crossings, modules.PlatformWindows)
		for _, crossing := range crossings {
			folder := crossing.On(modules.PlatformWindows).Target
			for _, glob := range crossing.File.IncludeGlobs {
				name := strings.ReplaceAll(strings.ReplaceAll(glob, `\`, "/"), "*", "own")
				if !crosses(folder+"/"+name, 1) {
					t.Errorf("%s: %s of %s does not come", id, name, folder)
				}
				for _, stray := range []string{"own.other", name + ".bak", name + "~", "deeper/own.other"} {
					if crosses(folder+"/"+stray, 1) {
						t.Errorf("%s: %s of %s comes", id, stray, folder)
					}
				}
			}
			if module.Secrets == nil {
				continue
			}
			for _, secret := range module.Secrets.Files {
				inside, below := strings.CutPrefix(strings.ToLower(secret), strings.ToLower(folder)+`\`)
				if !below {
					continue
				}
				whole, ok := strings.CutSuffix(inside, `\*`)
				if !ok || strings.Contains(whole, "*") {
					t.Errorf("%s leaves out %s of %s: name the whole folder, because a copy beside it holds the same", id, inside, folder)
				}
				found = append(found, strings.TrimPrefix(id, "apps.")+" "+strings.ReplaceAll(whole, `\`, "/"))
			}
		}
	}
	slices.Sort(found)
	if want := []string{"kdenlive resourceproviders", "mpv sponsorblock_shared", "shotcut networkproducerwidget"}; !slices.Equal(found, want) {
		t.Errorf("folders that hold a login: %v, want %v", found, want)
	}
}

// The shipped modules bring each file of a save from Windows to the place that its app reads
// on Linux, a second run writes nothing, and revert gives the home folder back. An older save
// that names no system brings the same.
func TestTheShippedModulesBringTheirFilesToLinux(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	saved, want, stays, names := map[string]string{}, map[string]string{}, []string{}, map[string]int{}
	var entries []string
	add := func(app, name, target string) string {
		inside := "configs/" + app + "/" + strings.TrimSuffix(name, "/")
		if strings.HasSuffix(target, `\`) {
			target += strings.TrimSuffix(name, "/")
		}
		entry, _ := json.Marshal(manifest.RestoreEntry{Type: "copy", Source: "./" + inside, Target: target, Backup: true, Optional: true, FromModule: "apps." + app})
		entries = append(entries, string(entry))
		file := inside
		if strings.HasSuffix(name, "/") {
			file += "/" + fileIn(app, name)
		}
		saved[file] = "saved " + file
		return file
	}
	for _, row := range shippedCrossings {
		all := strings.Fields(row.names)
		if !strings.HasSuffix(row.windows, `\`) { // the place of one file, whose name can have a space
			all = []string{row.names}
		}
		for _, name := range all {
			file, place := add(row.app, name, row.windows), row.linux
			if strings.HasSuffix(place, "/") {
				place += strings.TrimSuffix(name, "/")
			}
			if strings.HasSuffix(name, "/") {
				place += "/" + fileIn(row.app, name)
			}
			want[place] = saved[file]
			names[row.app]++
		}
	}
	for _, row := range shippedStaying {
		add(row.app, row.name, row.windows)
		stays = append(stays, "configs/"+row.app+"/"+strings.TrimSuffix(row.name, "/"))
	}
	// The files of LibreOffice wait for its first start.
	const startedOffice = ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/" + optionsOfLibreOffice
	want[startedOffice] = optionsAfterFirstStart
	// No entry reads these lists.
	for _, inside := range []string{"cursor/extensions.json", "vscode/extensions.json", "vscodium/extensions.json"} {
		saved["configs/"+inside] = "saved"
		stays = append(stays, "configs/"+inside)
	}
	// Files that exist to hold a key or an address stay, whatever their name.
	for _, folder := range shippedKeyFolders {
		for _, name := range []string{"own.json", "own", "own.txt", "own.json.bak", "own.json~", "deeper/own.json", "deeper/own"} {
			saved["configs/"+folder+"/"+name] = "a key"
		}
		stays = append(stays, "configs/"+folder)
	}
	// Of a folder with a list of file types only these come.
	for folder, listed := range map[string]string{"bitwig-studio/Controller Scripts": "one.js", "claude-code/agents": "one.md", "claude-code/commands": "one.md", "claude-code/rules": "one.md", "claude-code/skills": "one.md", "dbeaver/Scripts": "one.sql", "geany/colorschemes": "one.conf", "google-antigravity/agents": "one.md", "google-antigravity/rules": "one.md", "google-antigravity/skills": "one.md", "heidisql/Snippets": "one.sql", "joplin/plugins": "one.jpl", "krita/seexpr_scripts": "one.kse", "libreoffice/basic": "one.xba", "libreoffice/Scripts": "one.py", "prusaslicer/filament": "one.ini", "prusaslicer/sla_material": "one.ini"} {
		for _, name := range []string{"own", "own.json", listed + ".bak", listed + "~", "deeper/own.json"} {
			saved["configs/"+folder+"/"+name] = "stray"
			stays = append(stays, "configs/"+folder+"/"+strings.TrimSuffix(name, "/own.json"))
		}
	}
	// A save made before the split can have DLLs beside Lua and JavaScript files.
	saved["configs/mpv/scripts/legacy.dll"] = "Windows plug-in"
	stays = append(stays, "configs/mpv/scripts/legacy.dll")
	slices.Sort(stays)
	for app, count := range names {
		declared := map[string]bool{} // two folders of Windows can have one place
		for _, crossing := range catalog["apps."+app].Crossings(modules.PlatformLinux) {
			declared[crossing.Place] = true
		}
		if len(declared) != count {
			t.Errorf("%s declares %d places, and this test knows %d", app, len(declared), count)
		}
	}
	var apps []string
	for _, app := range slices.Sorted(maps.Keys(names)) {
		apps = append(apps, `{"id":"`+app+`","refs":{"windows":"`+catalog["apps."+app].Matches.Winget[0]+`"}}`)
	}

	for name, source := range map[string]string{"a save from Windows": `,"captureOs":"windows"`, "a save that names no system": ""} {
		t.Run(name, func(t *testing.T) {
			home := linuxWith(t, catalog, slices.Collect(maps.Keys(names))...)
			// Lossy Linux counterparts need approval, including mpv when the save can name mpv.net.
			// Claude Code and both programs of Antigravity come from Nix and are not free software.
			var approvals []string
			for app, approval := range map[string]string{"copyq": "allowLossy", "espanso": "allowLossy", "mpv": "allowLossy", "wireshark": "allowLossy", "antigravity-ide": "allowUnfree", "google-antigravity": "allowUnfree", "claude-code": "allowUnfree"} {
				approvals = append(approvals, `"winget:`+catalog["apps."+app].Matches.Winget[0]+`":{"`+approval+`":true}`)
			}
			choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{`+strings.Join(approvals, ",")+`}}`)
			file := writeTempManifest(t, `{"version":1,"name":"shipped"`+source+`,"apps":[`+strings.Join(apps, ",")+`],"restore":[`+strings.Join(entries, ",")+`]}`)
			putHome(t, filepath.Dir(file), saved)
			putHome(t, home, map[string]string{"settings/bat/config": "own", startedOffice: want[startedOffice]})
			before := readTree(t, home)

			run := func() *ApplyResult {
				t.Helper()
				raw, e := RunApply(ApplyFlags{Manifest: file, Choices: choices, EnableRestore: true})
				if e != nil {
					t.Fatalf("apply: %+v", e)
				}
				return raw.(*ApplyResult)
			}
			applied := run()
			got := readTree(t, home)
			for place, content := range want {
				if got[place] != content {
					t.Errorf("%s has %q, want %q", place, got[place], content)
				}
			}
			if len(got) != len(want) {
				t.Errorf("%d files in the home folder, want %d: %v", len(got), len(want), slices.Sorted(maps.Keys(got)))
			}
			var left []string
			for _, item := range applied.Staying {
				left = append(left, item.Path)
			}
			if slices.Sort(left); !slices.Equal(left, stays) {
				t.Errorf("stays %v, want %v", left, stays)
			}
			if applied.Outcome != "complete" {
				t.Errorf("outcome %s", applied.Outcome)
			}
			again := run()
			for _, item := range again.RestoreItems {
				if item.Status == "restored" {
					t.Errorf("the second run wrote %s", item.Target)
				}
			}
			// The list of Zed for Linux has two files that a save no longer holds. A save that names no
			// system uses that list, so its second run has a record too, with nothing to undo.
			reverts := 1
			if source == "" {
				reverts = 2
			}
			for range reverts {
				if _, e := RunRevert(RevertFlags{}); e != nil {
					t.Fatalf("revert: %+v", e)
				}
			}
			if after := readTree(t, home); !maps.Equal(after, before) {
				t.Errorf("revert left %v", slices.Sorted(maps.Keys(after)))
			}
		})
	}
}

// An installed distribution copy of mpv uses its own XDG config.
func TestMpvCrossingUsesTheInstalledDistributionCopy(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home := linuxWith(t, catalog)
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, fakeHostPackages{
		manager: distro.APT, installed: map[string]bool{"mpv": true},
	})
	setup := writeTempManifest(t, `{"version":1,"name":"fixture","captureOs":"windows","apps":[{"id":"mpv","refs":{"windows":"mpv-player.mpv-CI.MSVC"}}],"restore":[{"type":"copy","source":"./configs/mpv/input.conf","target":"%APPDATA%\\mpv\\input.conf","backup":true,"fromModule":"apps.mpv"}]}`)
	choices := writeTempManifest(t, `{"version":1,"target":"linux","apps":{"winget:mpv-player.mpv-CI.MSVC":{"allowLossy":true}}}`)
	const binding = "b cycle pause\n"
	putHome(t, filepath.Dir(setup), map[string]string{"configs/mpv/input.conf": binding})

	result, failure := RunApply(ApplyFlags{Manifest: setup, Choices: choices, EnableRestore: true})
	if failure != nil {
		t.Fatalf("apply: %+v", failure)
	}
	if got := readTree(t, home); !maps.Equal(got, map[string]string{"settings/mpv/input.conf": binding}) {
		t.Fatalf("distribution settings: %v; apply: %+v", got, result)
	}
}

func TestHexChatCrossingUsesTheInstalledDistributionCopy(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if catalog["apps.hexchat"].Platforms[modules.PlatformLinux].Install == nil {
		t.Fatal("HexChat has no Linux install")
	}
	home := linuxWith(t, catalog)
	withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, fakeHostPackages{
		manager: distro.APT, installed: map[string]bool{"hexchat": true},
	})
	source := map[string]string{
		`%APPDATA%\HexChat\colors.conf`:  "color_0 = 1122 3344 5566\n",
		`%APPDATA%\HexChat\pevents.conf`: "event_name=Channel Message\nevent_text=$1: $2\n\n",
	}
	save, choices := shippedWindowsSave(t, catalog, []string{"hexchat"}, source)
	if _, failure := RunApply(ApplyFlags{Manifest: save, Choices: choices, EnableRestore: true}); failure != nil {
		t.Fatalf("apply: %+v", failure)
	}
	want := map[string]string{
		"settings/hexchat/colors.conf":  source[`%APPDATA%\HexChat\colors.conf`],
		"settings/hexchat/pevents.conf": source[`%APPDATA%\HexChat\pevents.conf`],
	}
	if got := readTree(t, home); !maps.Equal(got, want) {
		t.Fatalf("distribution settings: %v, want %v", got, want)
	}
}

// A save that was made on Linux has the Linux places. It restores as before.
func TestASaveFromLinuxKeepsTheFilesOfVSCode(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const place = ".var/app/com.visualstudio.code/config/Code/User/settings.json"
	for name, source := range map[string]string{"names its system": `,"captureOs":"linux"`, "names no system": ""} {
		t.Run(name, func(t *testing.T) {
			home := linuxHost{catalog: catalog}.use(t)
			ref := catalog["apps.vscode"].Platforms[modules.PlatformLinux].Install.Ref
			withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{installed: map[string]bool{ref: true}}, nil }, fakeHostPackages{manager: distro.DNF})
			file := writeTempManifest(t, `{"version":1,"name":"linux"`+source+`,"apps":[{"id":"vscode","driver":"flatpak","refs":{"linux":"`+ref+`"}}],
				"restore":[{"type":"copy","source":"./configs/vscode/settings.json","target":"~/`+place+`","backup":true,"optional":true,"fromModule":"apps.vscode"}]}`)
			putHome(t, filepath.Dir(file), map[string]string{"configs/vscode/settings.json": "{}"})
			raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
			if e != nil {
				t.Fatalf("apply: %+v", e)
			}
			applied := raw.(*ApplyResult)
			if got := readTree(t, home); got[place] != "{}" || len(applied.Staying) != 0 || applied.Outcome != "complete" {
				t.Errorf("files %v, stays %+v, outcome %s", got, applied.Staying, applied.Outcome)
			}
		})
	}
}

// ownFiles names files that the apps made themselves at their first start in an empty home, one
// for each folder of the lists in https://github.com/substrate-systems/endstate/actions/runs/51722881646
// and https://github.com/substrate-systems/endstate/actions/runs/51729710157, and of the hosted
// run of 25 December 2026. The other apps made none. kept says that the file lies at a place to
// which a save brings files. The app then has to keep the file of the person, before its first
// start and after it. The runs showed that, for Krita with the palette default.gpl and for
// CherryTree with user-style-1.xml.
var ownFiles = []struct {
	app, folder, linux, windows string
	kept                        string
	others                      string
}{
	{"cherrytree", "cherrytree/", "~/.var/app/net.giuspen.cherrytree/config/", `%LOCALAPPDATA%\`, "styles/user-style-1.xml styles/user-style-2.xml", ""},
	{"cursor", "Cursor/User/", "${xdg.config}/", `%APPDATA%\`, "settings.json",
		"History/1ff09767/entries.json globalStorage/conversation-search.db globalStorage/state.vscdb globalStorage/state.vscdb-wal globalStorage/storage.json workspaceStorage/empty-window/state.vscdb"},
	{"darktable", "darktable/", "~/.var/app/org.darktable.Darktable/config/", `%LOCALAPPDATA%\`, "shortcutsrc", "data.db library.db shortcutsrc.defaults"},
	{"gajim", "gajim/", "~/.var/app/org.gajim.Gajim/config/", `%APPDATA%\`, "", "settings.sqlite"},
	{"hexchat", "hexchat/", "~/.var/app/io.github.Hexchat/config/", `%APPDATA%\HexChat\`, "colors.conf pevents.conf",
		"hexchat.conf servlist.conf commands.conf keybindings.conf popup.conf replace.conf usermenu.conf ctcpreply.conf dlbutton.conf buttons.conf ignore.conf sounds/one.ogg addons/one.conf certs/one.pem logs/one.log scrollback/one.txt downloads/one.txt cache/one.txt"},
	{"joplin", ".config/joplin-desktop/", "~/", `%USERPROFILE%\`, "",
		"cache/7zip/7za database.sqlite internal/Cookies internal/Preferences ipc_secret_key.txt log.txt resources/8d553b591a64428eb8b6b1ed041a397a.png settings.json spell-checker-migration-done tmp/plugin_io.github.jackgruber.backup.js window-state-prod.json"},
	{"k9s", "k9s/", "${xdg.config}/", `%LOCALAPPDATA%\`, "aliases.yaml", ""},
	{"krita", "krita/", "~/.var/app/org.kde.krita/data/", `%APPDATA%\`, "gradients/GPS-Fire-Dust.ggr palettes/default.gpl palettes/web.gpl", ""},
	{"krita", "", "~/.var/app/org.kde.krita/config/", `%LOCALAPPDATA%\`, "", "kritadisplayrc"},
	{"lazydocker", "lazydocker/", "${xdg.config}/", `%APPDATA%\`, "config.yml", ""},
	{"lazygit", "lazygit/", "${xdg.config}/", `%LOCALAPPDATA%\`, "config.yml", ""},
	{"marktext", "marktext/", "~/.var/app/com.github.marktext.marktext/config/", `%APPDATA%\`, "", "Cache/Cache_Data/index"},
	{"nushell", "nushell/", "${xdg.config}/", `%APPDATA%\`, "config.nu env.nu", ""},
	{"rawtherapee", "RawTherapee/", "~/.var/app/com.rawtherapee.RawTherapee/config/", `%LOCALAPPDATA%\`, "", "options"},
	{"vscode", "Code/User/", "~/.var/app/com.visualstudio.code/config/", `%APPDATA%\`, "",
		"chatLanguageModels.json globalStorage/agent-host-config.json globalStorage/agent-host.db globalStorage/state.vscdb globalStorage/state.vscdb.backup globalStorage/storage.json workspaceStorage/1798172257846/state.vscdb"},
	{"vscodium", "VSCodium/User/", "~/.var/app/com.vscodium.codium/config/", `%APPDATA%\`, "",
		"chatLanguageModels.json globalStorage/state.vscdb globalStorage/state.vscdb.backup globalStorage/storage.json workspaceStorage/1798172364870/state.vscdb"},
	{"wireshark", "wireshark/", "~/.var/app/org.wireshark.Wireshark/config/", `%APPDATA%\`, "", "recent recent_common"},
	{"zellij", "", "~/.config/zellij/", `%APPDATA%\Zellij\config\`, "config.kdl", ""},
	{"zettlr", "Zettlr/", "~/.var/app/com.zettlr.Zettlr/config/", `%APPDATA%\`, "", "Cache/Cache_Data/index Cookies Crashpad/client_id"},
}

// The shipped modules carry named files and folders, so what an app keeps beside them has no
// way into a save that crosses, whatever its name is.
func TestTheOwnFilesOfAnAppHaveNoWayAcross(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	carried := func(app, place string) bool {
		return slices.ContainsFunc(catalog["apps."+app].Crossings(modules.PlatformLinux), func(c modules.Crossing) bool {
			target := c.On(modules.PlatformLinux).Target
			return place == target || strings.HasPrefix(place, target+"/")
		})
	}
	saved := map[string]string{}
	var entries, apps []string
	add := func(app, source, target string) {
		entry, _ := json.Marshal(manifest.RestoreEntry{Type: "copy", Source: "./configs/" + app + "/" + source, Target: strings.ReplaceAll(target, "/", `\`), Optional: true, FromModule: "apps." + app})
		entries = append(entries, string(entry))
	}
	for _, row := range ownFiles {
		for _, name := range strings.Fields(row.kept) {
			if !carried(row.app, row.linux+row.folder+name) {
				t.Errorf("%s: %s is not carried, and the list says that the app keeps it", row.app, name)
			}
		}
		for _, name := range append(strings.Fields(row.others), "invented", "folder/invented") {
			if carried(row.app, row.linux+row.folder+name) {
				t.Errorf("%s: %s is carried", row.app, name)
			}
			// The save has the file, an entry with its place on Windows, and one with its folder.
			saved["configs/"+row.app+"/"+name] = "own"
			add(row.app, name, row.windows+row.folder+name)
		}
		if row.folder != "" {
			saved["configs/"+row.app+"/all/one"] = "own"
			add(row.app, "all", row.windows+strings.TrimSuffix(row.folder, "/"))
			add(row.app, ".", row.windows+strings.TrimSuffix(row.folder, "/"))
		}
		apps = append(apps, row.app)
	}
	for name, source := range map[string]string{"a save from Windows": `,"captureOs":"windows"`, "a save that names no system": ""} {
		t.Run(name, func(t *testing.T) {
			home := linuxWith(t, catalog, apps...)
			file := writeTempManifest(t, `{"version":1,"name":"own"`+source+`,"apps":[],"restore":[`+strings.Join(entries, ",")+`]}`)
			putHome(t, filepath.Dir(file), saved)
			before := readTree(t, home)
			raw, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true})
			if e != nil {
				t.Fatalf("apply: %+v", e)
			}
			if after := readTree(t, home); !maps.Equal(after, before) {
				t.Errorf("the save brought %v", slices.Sorted(maps.Keys(after)))
			}
			if len(raw.(*ApplyResult).Staying) == 0 {
				t.Error("the answer names nothing that stays")
			}
		})
	}
}

// Krita and Cursor make files of their own at places to which a save brings files. The file of
// the person takes the place of one with its name, the others stay, and revert gives all back.
func TestAFileOfThePersonTakesThePlaceOfOneThatTheAppMade(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home := linuxHost{catalog: catalog}.use(t)
	withLinuxLanes(t, func() (driver.Driver, error) {
		return &fakeBrewDriver{installed: map[string]bool{catalog["apps.krita"].Platforms[modules.PlatformLinux].Install.Ref: true}}, nil
	}, fakeHostPackages{manager: distro.DNF, installed: map[string]bool{"cursor": true}})
	file := writeTempManifest(t, `{"version":1,"name":"own","captureOs":"windows","apps":[{"id":"krita","refs":{"windows":"KDE.Krita"}},{"id":"cursor","refs":{"windows":"Anysphere.Cursor"}}],"restore":[
		{"type":"copy","source":"./configs/krita/palettes","target":"%APPDATA%\\krita\\palettes","backup":true,"optional":true,"fromModule":"apps.krita"},
		{"type":"copy","source":"./configs/cursor/settings.json","target":"%APPDATA%\\Cursor\\User\\settings.json","backup":true,"optional":true,"fromModule":"apps.cursor"}]}`)
	putHome(t, filepath.Dir(file), map[string]string{"configs/krita/palettes/default.gpl": "person", "configs/krita/palettes/mine.gpl": "person", "configs/cursor/settings.json": "person"})
	const palettes, settings = ".var/app/org.kde.krita/data/krita/palettes/", "settings/Cursor/User/settings.json"
	putHome(t, home, map[string]string{palettes + "default.gpl": "app", palettes + "web.gpl": "app", settings: "app"})
	before := readTree(t, home)
	if _, e := RunApply(ApplyFlags{Manifest: file, EnableRestore: true}); e != nil {
		t.Fatalf("apply: %+v", e)
	}
	want := map[string]string{palettes + "default.gpl": "person", palettes + "mine.gpl": "person", palettes + "web.gpl": "app", settings: "person"}
	if got := readTree(t, home); !maps.Equal(got, want) {
		t.Errorf("the home folder has %v, want %v", got, want)
	}
	if _, e := RunRevert(RevertFlags{}); e != nil {
		t.Fatalf("revert: %+v", e)
	}
	if after := readTree(t, home); !maps.Equal(after, before) {
		t.Errorf("revert left %v", after)
	}
}

func TestGeanyFilesCrossFromWindowsToLinux(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if catalog["apps.geany"] == nil {
		t.Fatal("Geany is missing from the catalog")
	}

	const keys = "[Bindings]\nedit_duplicateline=<Control><Shift>d\n"
	const scheme = "[theme_info]\nname=Sample\n[named_styles]\ndefault=0x202020;0xf0f0f0;false;false\n"
	source := map[string]string{
		`%APPDATA%\geany\keybindings.conf`:          keys,
		`%APPDATA%\geany\colorschemes\sample.conf`:  scheme,
		`%APPDATA%\geany\colorschemes\login.txt`:    "local-only",
		`%APPDATA%\geany\geany.conf`:                "[geany]\npref_template_mail=local-only\n",
		`%APPDATA%\geany\session.conf`:              "[geany]\ngeometry=local-only\n",
		`%APPDATA%\geany\snippets.conf`:             "local-only",
		`%APPDATA%\geany\templates\files\sample.c`:  "local-only",
		`%APPDATA%\geany\plugins\sample\login.conf`: "local-only",
	}
	want := map[string]string{"keybindings.conf": keys, "colorschemes/sample.conf": scheme}
	linuxWith(t, catalog) // skipped on a Windows machine, which would expand %APPDATA% itself
	save, choices := shippedWindowsSave(t, catalog, []string{"geany"}, source)
	if got := readTree(t, filepath.Join(filepath.Dir(save), "configs", "geany")); !maps.Equal(got, want) {
		t.Fatalf("saved files: %v, want %v", got, want)
	}
	for _, tc := range []struct {
		name, config string
	}{
		{"Flatpak", ".var/app/org.geany.Geany/config/geany/"},
		{"native", "settings/geany/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var home string
			if tc.name == "Flatpak" {
				home = linuxWith(t, catalog, "geany")
			} else {
				home = linuxWith(t, catalog)
				withLinuxLanes(t, func() (driver.Driver, error) { return &fakeBrewDriver{}, nil }, fakeHostPackages{
					manager: distro.APT, installed: map[string]bool{"geany": true},
				})
			}
			if _, failure := RunApply(ApplyFlags{Manifest: save, Choices: choices, EnableRestore: true}); failure != nil {
				t.Fatalf("apply: %+v", failure)
			}
			placed := map[string]string{tc.config + "keybindings.conf": keys, tc.config + "colorschemes/sample.conf": scheme}
			if got := readTree(t, home); !maps.Equal(got, placed) {
				t.Fatalf("restored files: %v, want %v", got, placed)
			}
		})
	}
}

// A slicer reads the profiles in these folders and nothing else there.
func TestPrusaSlicerSavesOnlyProfiles(t *testing.T) {
	catalog, _, err := modules.GetCatalogWithDiagnostics(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if catalog["apps.prusaslicer"] == nil {
		t.Fatal("PrusaSlicer is missing from the catalog")
	}
	linuxWith(t, catalog) // skipped on a Windows machine, which would expand %APPDATA% itself
	save, _ := shippedWindowsSave(t, catalog, []string{"prusaslicer"}, map[string]string{
		`%APPDATA%\PrusaSlicer\filament\Sample.ini`:       "temperature = 200\n",
		`%APPDATA%\PrusaSlicer\filament\login.txt`:        "local-only",
		`%APPDATA%\PrusaSlicer\sla_material\Sample.ini`:   "exposure_time = 8\n",
		`%APPDATA%\PrusaSlicer\sla_material\Sample.bak`:   "local-only",
		`%APPDATA%\PrusaSlicer\physical_printer\Room.ini`: "local-only",
	})
	want := map[string]string{"filament/Sample.ini": "temperature = 200\n", "sla_material/Sample.ini": "exposure_time = 8\n"}
	if got := readTree(t, filepath.Join(filepath.Dir(save), "configs", "prusaslicer")); !maps.Equal(got, want) {
		t.Errorf("saved files: %v, want %v", got, want)
	}
}
