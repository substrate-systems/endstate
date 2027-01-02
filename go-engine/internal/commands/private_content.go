// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// PrivateContent is an app whose saved settings can hold private text, so that a client can suggest a password
// for the save. An empty list does not say that a save holds none.
type PrivateContent struct {
	ModuleID    string `json:"moduleId,omitempty"` // absent for what belongs to no module
	DisplayName string `json:"displayName"`
	Reason      string `json:"reason"` // see privateFound and privatePossible
}

const (
	privateFound    = "login_found"    // an address with a login is in a saved file
	privatePossible = "can_hold_login" // the saved files are of a kind in which people keep a login or other private text
)

// keepsTypedText has the modules of low sensitivity whose saved files can hold a login all the same, because a person
// types text, commands or addresses into them. Each has the words by which docs/what-a-save-holds.md names it, and a
// test keeps the two equal. This is no field of a module: one would change the revision of each.
var keepsTypedText = map[string]string{
	"aimp": "AIMP", "alacritty": "Alacritty", "android-studio": "Android Studio", "antigravity-ide": "Antigravity IDE",
	"arduino-ide": "Arduino IDE", "autohotkey": "AutoHotkey", "azure-data-studio": "Azure Data Studio",
	"bash-profile": "Bash, Zsh", "bat": "bat", "bitwig-studio": "Bitwig Studio", "cemu": "Cemu", "cinema-4d": "Cinema 4D",
	"claude-code": "Claude Code", "claws-mail": "Claws Mail", "clion": "the JetBrains IDEs", "copyq": "CopyQ",
	"cursor": "Cursor", "darktable": "darktable", "datagrip": "the JetBrains IDEs", "dbeaver": "DBeaver",
	"dolphin-emulator": "Dolphin", "emacs": "Emacs", "equalizer-apo": "Equalizer APO", "espanso": "Espanso",
	"fastfetch": "fastfetch", "foobar2000": "foobar2000", "gajim": "Gajim", "ghidra": "Ghidra",
	"github-cli": "GitHub CLI", "godot": "Godot", "goland": "the JetBrains IDEs", "google-antigravity": "Google Antigravity",
	"heidisql": "HeidiSQL", "helix": "Helix", "hexchat": "HexChat", "inkscape": "Inkscape",
	"intellij-idea": "the JetBrains IDEs", "joplin": "Joplin", "kdenlive": "Kdenlive", "krita": "Krita",
	"lazydocker": "lazydocker", "lazygit": "lazygit", "libreoffice": "LibreOffice", "listary": "Listary",
	"mixxx": "Mixxx", "mongodb-compass": "MongoDB Compass", "mpv": "mpv", "neovim": "Neovim",
	"notepad-plus-plus": "Notepad++", "nushell": "Nushell", "openscad": "OpenSCAD", "parsec": "Parsec",
	"phpstorm": "the JetBrains IDEs", "powershell-profile": "PowerShell", "prusaslicer": "PrusaSlicer", "putty": "PuTTY",
	"pycharm": "the JetBrains IDEs", "pycharm-professional": "PyCharm Professional", "rawtherapee": "RawTherapee",
	"rider": "the JetBrains IDEs", "rstudio": "RStudio", "rubymine": "the JetBrains IDEs", "rustrover": "the JetBrains IDEs",
	"shotcut": "Shotcut", "snipaste": "Snipaste", "starship": "Starship", "sublime-text": "Sublime Text",
	"sunshine": "Sunshine", "typora": "Typora", "vagrant": "Vagrant", "vscode": "VS Code", "vscodium": "VSCodium",
	"webstorm": "the JetBrains IDEs", "weechat": "WeeChat", "wezterm": "WezTerm", "windows-terminal": "Windows Terminal",
	"windsurf": "Windsurf", "wireshark": "Wireshark", "yazi": "Yazi", "zed": "Zed", "zellij": "Zellij", "zettlr": "Zettlr",
}

// canHoldPrivate says whether the saved files of a module can hold private text. One that the catalogue lacks can.
func canHoldPrivate(id string, module *modules.Module) bool {
	_, typed := keepsTypedText[strings.TrimPrefix(id, "apps.")]
	return typed || module == nil || module.Sensitivity != "" && module.Sensitivity != "low" && module.Sensitivity != "none"
}

// privateContent names each app once, those with a login that was found first.
func privateContent(rows []CaptureModuleResult, save *bundle.CaptureBundleResult, catalog map[string]*modules.Module) []PrivateContent {
	reasons := map[string]string{}
	for _, row := range rows {
		if row.FilesCaptured > 0 && canHoldPrivate(row.ID, catalog[row.ID]) {
			reasons[row.ID] = privatePossible
		}
	}
	for _, earlier := range save.Earlier {
		if earlier.Stays && (earlier.Unchecked || canHoldPrivate(earlier.ModuleID, catalog[earlier.ModuleID])) {
			reasons[earlier.ModuleID] = privatePossible
		}
	}
	found := []PrivateContent{}
	for _, login := range save.Logins {
		if login.Home {
			found = append(found, PrivateContent{DisplayName: homeManagerName, Reason: privateFound})
			continue
		}
		reasons[login.ModuleID] = privateFound
	}
	for id, reason := range reasons {
		name := "Files that belong to no app"
		if id != "" {
			name = appName(id, catalog[id])
		}
		found = append(found, PrivateContent{ModuleID: id, DisplayName: name, Reason: reason})
	}
	return inOrder(found)
}

const homeManagerName = "Home Manager"

// withHome adds the settings of Home Manager, which are saved as they were typed.
func withHome(found []PrivateContent, home *manifest.HomeManagerConfig) []PrivateContent {
	if home == nil || slices.ContainsFunc(found, func(c PrivateContent) bool { return c.ModuleID == "" && c.DisplayName == homeManagerName }) {
		return found
	}
	return inOrder(append(slices.Clone(found), PrivateContent{DisplayName: homeManagerName, Reason: privatePossible}))
}

func inOrder(found []PrivateContent) []PrivateContent {
	slices.SortFunc(found, func(a, b PrivateContent) int {
		return cmp.Or(cmp.Compare(b.Reason, a.Reason), cmp.Compare(strings.ToLower(a.DisplayName), strings.ToLower(b.DisplayName)), cmp.Compare(a.ModuleID, b.ModuleID))
	})
	return slices.Compact(found)
}
