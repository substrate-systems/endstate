# What a save holds

A save is the file that Endstate makes of your apps and settings ("Save this computer", or `endstate capture`).
A login is a password, an access key, a sign-in token or a licence code. A save leaves out the files and options that are known to hold one.
So some apps come back without settings, or with a part of them. This page lists these apps.

The lists describe the version of Endstate that this page belongs to. They come from the modules in [`modules/apps/`](../modules/apps/).
The `notes` field of each `module.jsonc` names the exact files and gives the reason.

When an app or a Home Manager configuration was installed from an address in which Endstate recognises a login, a save leaves the app or the configuration out and says so. Install it again yourself.
Endstate looks before the host, in the query and in the fragment of the address. In a web address (`https://name@host`), a name that stands alone before the host counts as a login too, unless it is `git` or the path has it again. Endstate does not recognise a token in the path.
This holds only for what is installed. In the settings of an app, Endstate takes the login out of an address only for FreeFileSync and Scoop, and in a save for others from [some more addresses](#before-you-share-a-save). For the other settings that a save holds, it tells you when it finds such an address: see [What can still hold a login](#what-can-still-hold-a-login).
A link in a settings folder counts as the file that it leads to: a save takes that file, unless it leaves it out under its own name too.
A save does not follow a link to a folder. It keeps the other settings of the app and names the link, so copy that folder yourself.
Some apps keep a connection to a running program beside their settings. That is no file, so a save leaves it out, names it and keeps the rest.

An app that no list here names has its settings saved and restored as its module describes.

## Extensions and command-line tools

A save names the extensions of VS Code, VSCodium, Cursor and Windsurf, and the tools that you installed with npm, pipx, uv, Cargo, Go and .NET. It holds the name and the version of each, and not the extension or the tool itself.
It does not hold the address of a tool that came from another place than the public shop. It says only that there was one.
To know that, Endstate reads the settings of npm, pip, uv, Cargo and Go. A setting that exists only as a variable in a terminal is not visible to a daily save, nor to a save that the app starts, so a private tool can then count as one that the public shop may have.
A tool that you installed with `npm install -g --registry …` counts as one of these too, because npm does not keep that address.
Before Endstate installs a tool of npm, pipx or uv, it asks the public shop whether it has the tool in the saved version. It asks only about the tools that you chose, so these tools start without a tick, and the name of a tool that you leave out goes nowhere. Leave a private tool out.
An editor that uses a private extension shop does not say so in its list. Endstate takes its extensions for public ones and ticks them, and the new computer can get another extension with the same name.
On the new computer you choose which ones Endstate installs. It installs extensions of VS Code, VSCodium and Cursor and the tools of npm, pipx and uv. For the others it names what you install yourself.
On Windows, Endstate knows no package of pipx, so install pipx yourself before you set up its tools.
If `PIPX_BIN_DIR` was set when Endstate installed a tool of pipx, and it is not set or has another value when you undo that, links to the commands of the tool can stay in that folder. You can delete them.
A save holds no global packages of pnpm, Yarn or Bun, no packages that you put into a tool of pipx or uv, no features of a Cargo program, and no extensions that only another profile of an editor has. The save says so when it finds them.
The settings of an extension come with the settings of its editor. Its logins do not.

## Environment variables

A save does not hold the environment variables of the system, `PATH` included: on Windows neither your own nor those of the whole computer, and on Linux and macOS none that you set outside the files and settings that a save holds.
Only a variable that stands inside something that a save holds travels with it, such as one in a saved PowerShell profile, or one in the Home Manager settings that you applied with Endstate on Linux or macOS.

## Before you wipe a computer

1. Update Endstate on the old computer, and make a new save.
2. Look for your apps in the lists below. Export in the app itself what a save does not hold.
3. Restore the save on the new computer, and check your apps.
4. Wipe the old computer only when the new one has everything.

An exported file can hold a login. Keep it private.

## Nothing is saved

Endstate knows these apps, but it saves none of their settings files.

Apps whose settings folder has a name that changes with the version or the installation:

> Adobe Premiere Pro, DxO PhotoLab, Mozilla Thunderbird

Endstate cannot tell which folder of Premiere Pro or which profile of Thunderbird is the right one, and nothing says what the files of DxO PhotoLab hold.
Copy the keyboard shortcuts of Premiere Pro (`.kys`) yourself, and export the presets in DxO PhotoLab.
In Thunderbird, use Export in the menu Tools. The file holds your passwords, so keep it private.

Apps whose settings are no longer saved since this release:

> AnyDesk, ASUS GPU Tweak III, Cobian Reflector, Cryptomator, Elgato Stream Deck, FastRawViewer, FastStone Image Viewer, Files, FreeCommander XE, GlassWire, GPU-Z, IrfanView, KVIrc, Marmoset Toolbag, MediaMonkey, Modo, NoMachine, nomacs, ocenaudio, Oh My Posh, PDF-XChange Editor, pnpm, Portmaster, Process Lasso, Proton VPN, rekordbox, Revo Uninstaller, Royal TS, ShareX, TablePlus, Total Commander, TreeSize Free, Waveform, WireGuard, WizTree, WPS Office, Xtreme Download Manager, Yarn, YubiKey Manager

Files, nomacs and Total Commander keep their options in one file, together with the addresses, the commands or the searches that you typed.
Export the settings in Files, and copy `settings.ini` of nomacs and `wincmd.ini` of Total Commander yourself.
Nothing says what the settings of FastRawViewer, FastStone Image Viewer, FreeCommander XE, GlassWire, GPU-Z, ocenaudio, Revo Uninstaller, TablePlus and TreeSize Free hold. Copy the folders yourself where the app has one, set the options of the others again, and export the connections in TablePlus.
Process Lasso keeps the password of its configuration in the file with the rules. Export the configuration in Process Lasso.

Endstate has no package for Cobian Reflector, FastRawViewer, GPU Tweak III, Marmoset Toolbag, Modo, Waveform and Yarn. Install these yourself.

The other apps:

> AIDA64 Extreme, Anki, Apache Maven, aria2, AWS CLI, Betterbird, Bitwarden, Bitwarden CLI, BizHawk, Brave Browser, Bruno, btop++, Claude Desktop, Clementine Music Player, cloudflared, conda (Miniconda), DbGate, Deno, Devin Desktop, digiKam, Discord, Ditto, Docker Desktop, Duplicati, Eclipse Temurin 8 JRE, Electronic ID software, FanControl, Ferdium, FFmpeg, Flycast, Free Download Manager, Git, Go, Google Chrome, Gradle, Greenshot, Helm, Heroic Games Launcher, Insomnia, Internet Download Manager, iTunes, Kate, KeePass 2, KeePassXC, Kopia, ksnip, kubectl, Libre Hardware Monitor, Macrium Reflect, Mailbird, Mailspring, MakeMKV, Malwarebytes, MariaDB Server, Microsoft Edge, MobaXterm, Motrix, Mozilla Firefox, mRemoteNG, Mullvad Browser, MuseScore Studio 4, MusicBrainz Picard, NetBird, Node.js, NordVPN, npm, OBS Studio, Ollama, ONLYOFFICE Desktop Editors, OpenCode Desktop, OpenVPN Connect, Oracle VirtualBox, PeaZip, PicGo, PicPick, pip, pipx, Plex Media Server, PostgreSQL 18, PotPlayer, Prism Launcher, Python 3.14, qBittorrent, QOwnNotes, Rambox, Rancher Desktop, rclone, RedisInsight, Remmina, Remote Desktop Manager, Resilio Sync, RPCS3, RustDesk, Screenpresso, ScreenToGif, Shutter Encoder, Signal, Slack, smartmontools, Spotify, Spyder, SQLiteStudio, Steam, Strawberry Music Player, SumatraPDF, SyncBackFree, Syncthing, Tabby, Tailscale, Telegram Desktop, Terraform, Tesseract OCR, TeXstudio, Tixati, Transmission, Ultimate Vocal Remover, uv, VLC Media Player, Vorta, Warp Terminal, WinBox (MikroTik), WinSCP, XnConvert, yt-dlp, YubiKey Manager CLI, Zoom Workplace

For digiKam, Heroic Games Launcher, Joplin, Kate, Kdenlive, KeePassXC, MuseScore Studio 4, MusicBrainz Picard, OBS Studio, Prism Launcher, QOwnNotes, Strawberry, TeXstudio, Transmission and VLC, a save can hold single preferences. It can also hold which browser opens web addresses.
It never holds the bookmarks, the passwords or the extensions of a browser.

## From Windows to Linux

A save from Windows brings the settings files of these apps to Linux:

| App | What comes |
|-----|------------|
| Alacritty | The options and the themes |
| Antigravity IDE | The options, the keyboard shortcuts, the snippets and the tasks |
| Arduino IDE | The keyboard shortcuts |
| bat | The options, the themes and the syntaxes |
| Bitwig Studio | The controller scripts |
| calibre | The keyboard shortcuts |
| CherryTree | The text styles |
| Claude Code | `CLAUDE.md`, the rules, the commands, the skills, the subagents, the output styles and the keyboard shortcuts |
| CopyQ | The themes |
| Cursor | The options, the keyboard shortcuts and the snippets |
| darktable | The keyboard shortcuts, the style sheet and the Lua scripts |
| DBeaver | The SQL scripts of the project General, and the language |
| Dolphin | The settings of single games, the styles and the themes |
| Emacs | `early-init.el`, the abbreviations and the folder `user-lisp` |
| Espanso | The options and the texts, without the installed packages |
| eza | The theme |
| fastfetch | The options |
| Freeplane | The keyboard shortcuts, the named shortcut presets and the formats from the `1.12.x` profile |
| Geany | The keyboard shortcuts and your own colour schemes |
| Gajim | The keyboard shortcuts and the themes |
| GitHub CLI | The options and the aliases |
| Google Antigravity | The rules, the custom agents and the skills |
| GIMP 3.2 | Brushes and palettes from Windows to the official GIMP 3.2 Flatpak. Start the Flatpak once and close it before restoring. Plug-in data, shortcuts and machine preferences stay in their original profile |
| Godot | The colour themes of the script editor, the script templates and the feature profiles |
| HandBrake | The presets |
| HeidiSQL | The SQL snippets |
| Helix | The options, the languages and the themes |
| HexChat | The colours and the texts of the events |
| Inkscape | The keyboard shortcuts and the templates |
| Joplin | The keyboard shortcuts, the two style sheets and the plugins |
| k9s | The aliases, the hotkeys, the views and the skins |
| Kdenlive | The effects, render profiles, titles, library and presets |
| Krita | The keyboard shortcuts, brushes, palettes and the other resources, input profiles, colour schemes, templates, tags and workspaces |
| Lapce | The keyboard shortcuts and the themes |
| lazydocker | The options |
| lazygit | The options |
| LibreOffice | The AutoCorrect tables, the AutoText, the macros and the scripts, the toolbars, menus and keyboard shortcuts, the tables of colours, lines and fills, the templates and the dictionaries |
| MarkText | The keyboard shortcuts |
| Mixxx | The keyboard mapping, the controller mappings and the effects |
| MongoDB Compass | The saved queries and pipelines |
| mpv | `input.conf`, supported script options, Lua and JavaScript files, and shaders in the Flathub build or an installed distribution copy. Select shaders in mpv. Check for `run "powershell"`, `run "cmd"` and `run "explorer.exe"` in `input.conf`. Endstate may miss those commands. Linux shader lists use colons where Windows uses semicolons. Windows DLLs and mpv.net settings stay on Windows. A login typed into a copied binding or script travels with its text. Reinstall add-ons that need extra files |
| Neovim | `init.lua`, `filetype.lua` and the folders `lua`, `lsp` and `queries` |
| Nextcloud | The list of ignored files |
| Nushell | The start scripts and the folder `autoload` |
| OpenSCAD | The libraries, the templates and the colour schemes |
| PCSX2 | The settings of single games, the cheats and the patches |
| PowerShell 7 | The two profiles |
| PrusaSlicer | Your own filaments and resins |
| RawTherapee | The processing profiles and the camera constants |
| RStudio | The options, the keyboard shortcuts, the snippets, the document templates and the themes |
| Shotcut | The presets without those for a network stream, the profiles and the transitions |
| SMPlayer | The themes |
| Starship | The options |
| Sublime Text | The options, the keyboard shortcuts and the mouse shortcuts |
| Typora | The advanced options and the themes |
| Vagrant | The `Vagrantfile` of your home folder and the aliases |
| VS Code, VSCodium | The options, the keyboard shortcuts, the snippets and the tasks |
| Wireshark | The filters, the colouring rules, the disabled protocols and the name tables without `vlans` |
| Yazi | The options, the keyboard shortcuts and the theme |
| Zed | The keyboard shortcuts, the themes and the snippets |
| Zellij | The options, the layouts and the themes |
| Zettlr | The style sheet and the dictionaries |

The files go only to an app that is there after the installs. Close darktable, Emacs, HexChat, Krita and Mixxx before you restore, because they write their files again when they end.
In CopyQ, Dolphin, Gajim, k9s, Lapce, SMPlayer and Typora, choose the theme or the skin again, and in Mixxx the controller mapping, because the options stay behind. In Zed, choose it again when it comes from an extension or from your own folder `themes`, or when you use one theme for light and one for dark.
If Dolphin has files in `Documents\Dolphin Emulator` and in `%APPDATA%\Dolphin Emulator`, the older folder in `Documents` goes first for each kind of file. A kind that only the other folder has comes too, although Dolphin did not use it.
The files of LibreOffice wait for its first start, because that start writes presets over some of them. Start LibreOffice once, close it and apply again. The answer says so. The same holds for DBeaver when it still has to take over the data of an older version.
Then choose each dictionary with a name of your own in the options of LibreOffice, under Languages and Locales > Writing Aids. The gallery stays, because its themes name their pictures by their place on the old computer.
After a restore, run `bat cache --build` once. Before it, bat does not use the restored themes and syntaxes, and shows its own theme.
On Debian and Ubuntu the program of the package `bat` is `batcat`, so the command there is `batcat cache --build`.
The `Vagrantfile` is a program that you wrote, and Vagrant runs it with each project. Change it when it names a provider that Linux does not have, such as Hyper-V. When it uses a plug-in, install that first with `vagrant plugin install`. Without it, Vagrant starts no machine.
A text of Espanso can run a command. Without a shell of its own, it ran in PowerShell on Windows and runs in Bash on Linux, so check these texts.
When `init.lua` of Neovim names a colour scheme from the folder `colors`, copy that folder yourself. Without the scheme or a plug-in that it loads, Neovim starts, but it leaves out the rest of the file from that line.
When the new computer has an `init.vim` already, Neovim reads only the restored `init.lua` and says so at each start. Keep one of the two files.
The files of Emacs go to `~/.emacs.d`. When that folder is there, Emacs does not read `~/.config/emacs`. This holds for an empty folder too, and `endstate revert` takes away the files but not the folder. So move your files to one of the two folders, and delete the other one.
`init.lua` of Yazi stays, because it loads plugins that a save does not hold, and Yazi does not start without them. Install them with `ya pkg`, and then copy the file yourself.
When a configuration of Nushell loads a file that stays behind, Nushell starts without that whole configuration and names the line.
A file can name a place of the old computer, such as the path of a tool, or start a program that only the old system has, such as `powershell`, or `fish` on the way to Windows. It comes as it is, and the answer says how many files of the app do, and names the first file and line. Change these lines yourself. Until then, a terminal such as Alacritty or Zellij may open no shell.
From one Linux computer to another, the answer names only what Endstate does not find on the new one: a shell that is not installed, a program that is not at the path in the file, and a path on a drive or in the home folder of another name. So it also names a path on a drive that is not connected. Of a path in your own home folder it looks only at programs.
A login that you typed into one of these files comes with it, for example the address of a proxy with its password in `settings.json`. [What can still hold a login](#what-can-still-hold-a-login) names these files.
A save of an earlier version can have files that Endstate leaves out today. They do not come to Linux, and the answer names them.

Every other settings file stays in the save, and the answer names it. To get these files, run `endstate extract-settings --from <save> --out <new folder>`. It writes them into an ordinary folder, with a folder for each app and a guide that says where each file was and why it did not come. A file that can hold a login stays in the save, and the guide names it. So does one of an app with login files when nothing says where it was. This works between all systems, also for an app that exists only on Windows or is not on this computer.
The files there have the same content as in the save, so they can hold the same private data. Files that Endstate knows as ones with logins are not written, and the guide names them and says how to get them. It also says for which apps Endstate found a login or knows that one is possible. Endstate does not find every secret, so read the files before you give them to another person or to an online assistant.
Many apps also have single preferences that come on their own.
A save that you make on Linux holds the same files of these apps, when Endstate finds the package of the app there. They come to another Linux computer, and back to Windows, each to the place where the app reads it.
On another Linux computer everything above holds for them too: the app has to be there, closed or started once where this page says so. `endstate restore` looks at no app, so it leaves them to `endstate apply --enable-restore` and says so.
The options of lazygit and the files of Dolphin stay in the save on the way back to Windows. Both apps can have them in more than one folder there, and Endstate does not know which one yours uses. The answer names them and calls the run incomplete, so copy them yourself.
A save does not hold the right to execute a file, also not one from Linux. When you start a script of these folders yourself, give it that right again with `chmod +x`.
An Endstate older than this version also brings the files of a save from Linux to a Linux computer. It does not look whether the app runs or has to start first, and it does not follow `XDG_CONFIG_HOME` when that names another folder. So update Endstate there first.
Nothing else of these apps is in such a save, apart from their single preferences.
When an app is there as a Flatpak and as a package, the save has the settings of one of them: of the copy with more settings files, or of the one that you changed last when both have as many. The answer says which one. If you use the other copy, uninstall the one that you do not use and save again.
When you restore on a computer with both copies, the settings go to the Flatpak, also when they came from the package. Endstate backs up what was there.
Of some apps, Endstate can save only a part of the settings on Linux, for example of Emacs, Dolphin and Freeplane, and of others it can save none, for example of Blender and the JetBrains IDEs. The answer of the save names these apps. Copy the other files yourself.
This list can lack an app. Endstate does not know every package: not a snap or an AppImage, and not the package of your distribution for an app that it cannot install on Linux. So look yourself at the apps that matter to you.
It also names the apps with settings that no copy known to Endstate reads. You can have such settings when you use an app from its maker, from cargo, as a snap or as an AppImage, also beside a Flatpak that you do not use. These settings are not in the save, so copy them yourself. Endstate does not find them in a folder that you chose yourself, and it does not look for those of GIMP 3 in the folder of a snap.
When you open the save on another computer, the answer names all these apps again. A save of an older Endstate has no list of them, so the answer can then miss an app whose settings no known copy reads.
Windows cannot store every name that Linux can, such as one with a colon, and it takes `Night.css` and `night.css` for one file. A save on Linux leaves out such a file, or the second of the two, and names it.
No save brings a settings file from another system to macOS.

A portable save carries the dark-mode options, Markdown highlighting, bracket handling, line numbers, current-line highlighting and indentation of QOwnNotes between Windows and its Linux Flatpak or Fedora package, in either direction.
Close QOwnNotes before applying these preferences.

## Saved for every version

These apps have a settings folder for each version, and they leave the folders of earlier versions behind.
A save takes the folder of every version, also of one that you removed. An old folder can hold a key that you have since deleted from a template or a script.

> Adobe After Effects, Android Studio, Cinema 4D, CLion, DataGrip, GoLand, IntelliJ IDEA with its Community and Ultimate editions, JetBrains Rider, PhpStorm, PreSonus Studio One, PyCharm Community, PyCharm Professional, RubyMine, RustRover, WebStorm

The folder is made when you start the app for the first time. So install the app on the new computer, start it once, close it, and then restore.
Without the folder, a restore writes nothing for this app. It says so, and gives the command that restores this app alone.

A restore puts settings into the folder of the same version. If that is not there, the newest saved settings go into the folder of the installed version. The app may then ignore a part of them. Endstate makes a backup first.
If the installed version has no folder yet, Endstate does not put them into an older folder. It asks you to start the app once and to close it, and gives the command to restore again. It also gives the option for the older folder.
If Endstate does not know which version is installed, the settings go into the folder that is there, also into an older one. A JetBrains IDE takes over an older folder at its first start only if that folder was used in the last 180 days. So start the installed version once before you restore.
Endstate never knows the installed version of After Effects, Cinema 4D and Studio One. No source says whether they take over an older folder. So start the version that you use once before you restore.
The answer names the versions that stayed out, and gives the option that brings one of them instead.
When several folders fit and nothing decides between them, a restore writes nothing, names the versions, and you choose one with `--restore-target`.
When the new computer has the folders of two versions, the settings can go back into the older one while you use the newer one. A restore does not write into the newer folder by itself, because its settings can be newer than the save. The answer names that folder and gives the option that writes into it.
Your choice holds for that run. Give the option again when you restore again, or Endstate decides by itself and can write another version over your choice.

The layouts of Cinema 4D go into the same version only. A save takes them from the folders of R21, R23, R25, R26 and the versions 2023 to 2026. Copy the layouts of any other version yourself.

Close the app before you save and before you restore. An earlier version of Endstate cannot restore these settings. It says "Install the application", and that does not help. So update Endstate on the new computer first.

Only a part of the settings of these apps is saved: see [Another part stays behind](#another-part-stays-behind).

## Saved, but not put back

A restore leaves these alone. The files are in the save, so you can copy them yourself.

- Everything of dBpoweramp, Parsec, RealVNC Viewer, Serato DJ, StaxRip and TigerVNC.
- The connections of Azure Data Studio (in `settings.json`) and MySQL Workbench. A restore would replace the connections of the new computer, and with them the way to the passwords that are stored there.

## Saved only in part

Set up again what stays behind, or export it in the app.

A save of an earlier version also brings back what a new save leaves out. A few settings are an exception when you choose single apps for a restore (`--restore-filter` or `--only`), because they would do harm on the new computer. The restore leaves them alone, names them and gives the reason. A restore of the whole save can write them.

A save of an earlier version that holds the settings of Notepad++ also checks for the command `notepad++`, which the installer does not put on `PATH`. A verify of that save then reports "Command not found: notepad++" although the app is installed. Make a new save to end this.

### The main options or accounts stay behind

| App | What stays behind |
|-----|-------------------|
| AIMP, Audacity, Bitwig Studio, darktable, Inkscape, Kdenlive, XnView MP | The options |
| Blender | The options and the startup file. The bookmarks and the presets, with your themes, are saved for version 4.0 |
| CherryTree, Geany, Joplin, Scribus, Zettlr | The options |
| Freeplane | The main options, which can include paths, recent files and keys of AI services |
| Claws Mail | The options, the accounts, the folder list and the address books |
| Cmder, ConEmu | The options in `ConEmu.xml` |
| eM Client | The options, the accounts and the signatures |
| f.lux | Everything except the wake time and the location. The location is the place where you live: `--share` leaves f.lux out |
| FL Studio | The options. The presets, the templates and the scores are saved |
| foobar2000 | The options and the layout |
| FreeCAD | The options |
| GoodSync | The options and the jobs |
| Houdini | The options and the packages |
| Jellyfin Server | The options |
| Krita | The options, the plug-ins and the resource bundles |
| LibreOffice | The options and the extensions |
| Maya | The options |
| mIRC | The options and the data files of scripts |
| MongoDB Compass | The connections and the options. Saved queries and pipelines are saved |
| mpv, mpv.net | `mpv.conf` and the separate authorisation files of scripts. Of mpv.net, also the extensions and the list of the last files |
| OneCommander | The options. Your own themes, resources and templates are saved |
| ownCloud | The options, the accounts and the folders. A restore of single apps does not write them back from an earlier save either: sign in again |
| paint.net | The options. The effect plug-ins are saved |
| Podman Desktop | The options. The list of registries is saved |
| PPSSPP, Ryujinx | The options |
| PrusaSlicer | The options, and your own printers and print profiles, which can hold the key of a printer in the network or a command. Export them in PrusaSlicer |
| Serato DJ | The options. The crates and the track list are saved |
| Sigma File Manager | Of version 2, the favourites, the tags and the extensions |
| Snipaste | Everything, unless it is the edition of the Microsoft Store. Copy `config.ini` from the folder of the program |
| Studio One | Everything except the external devices, the shortcuts and your own controllers |
| Substance 3D Painter | The options and the plug-ins |
| Typora | The options of its preferences window (`profile.data`). The advanced options (`conf.user.json`) and the themes are saved |
| VirtualDJ | The options |
| VMware Workstation Pro | The preferences. The list of the virtual machines is saved |
| Wave Link | The options and the backups. Of older versions, the channels and the routing are saved |
| XYplorer | The options and the licence |
| Zotero | The options and the account. The plug-ins and the layout of the lists are saved: copy them into the new profile |

### Saved in part since 2.37.0

These apps save some settings, but not the parts that can hold a login, such as the sites of FileZilla and the proxy password of a PuTTY session.
The notes of [2.37.0](https://github.com/substrate-systems/endstate/releases/tag/v2.37.0) name the exceptions.

> Adobe Acrobat Reader, Adobe Lightroom Classic, Arduino IDE, BiglyBT, Calibre, Deluge, Directory Opus, Dolphin, DuckStation, Everything, FileBot, FileZilla, Flow Launcher, FrostWire, HexChat, JDownloader 2, Kodi, Moonlight, Mp3tag, MPC-HC, MusicBee, Nextcloud, OpenRGB, PCSX2, pgAdmin 4, Pidgin, PowerToys, PuTTY, REAPER, Rust (rustup/Cargo), SMPlayer, Sublime Text, WeeChat, Winamp, WinRAR, Wireshark, YASB, Zed

### What plug-ins and scripts stored stays behind

From the folders of scripts, plug-ins and commands of the apps below, only the file types that belong to the program travel, such as code, themes, presets and pictures.
The module names these types in `includeGlobs`. A script can keep a login in any other file beside itself, so such a file stays behind.
A `.git` folder never travels.

> 3ds Max, Ardour, Aseprite, AutoHotkey, Avidemux, Cinema 4D, Claude Code, Clink, Cursor, Gajim, Ghidra, GIMP, GNU Emacs, Godot, Google Antigravity, Hyper, Keypirinha, KiCad, Mixxx, Neovim, Nuke, Nushell, paint.net, QuickLook, Renoise, WezTerm, Windsurf

GNU Emacs also leaves `init.el`, `.emacs` and `custom.el` behind, because Customize writes logins into them. Copy your start file yourself.
Gajim, KiCad and QuickLook save no plug-ins: install them again.

### What you typed stays behind

Some apps record the commands, the addresses, the servers or the searches that you type, or the files and folders that you opened. Such a list can hold a login or a private name. Endstate leaves it out where it can. The table names these apps.
Where the list is in one file with the settings, the file is often saved whole: see [What can still hold a login](#what-can-still-hold-a-login).
Playlists, snippets, bookmarks and connections that you saved yourself are no such list.

| App | What stays behind |
|-----|-------------------|
| 7-Zip | The folders, the archive names and the targets that you typed, and the last folder of each panel |
| Acrobat Reader | The last files and folders |
| Code::Blocks | The searches, and with them all options (`default.conf`). The project templates are saved |
| ConEmu | The commands and the last search that you typed |
| FileBot | The last file and title in the format editor. The last rename formats that you typed are saved |
| HeidiSQL | The open query tabs, with the values of the parameters. The snippets are saved |
| KiCad | The searches, and with them the options of the schematic, symbol, board, footprint and drawing sheet editors. The shared options, the shortcuts and the library tables are saved |
| MeshLab | The last files and projects |
| mIRC | The addresses that mIRC took from a chat |
| MPC-BE, MPC-HC | The last files and folders |
| Notepad++ | The searches, and with them the preferences (`config.xml`). The shortcuts, macros, languages and colours are saved |
| OpenSCAD | The last files and the last folder |
| PuTTY | The last sessions |
| Shotcut | The recent files and addresses, the last folders and the paths of the projects |
| SQL Server Management Studio | The recent connections |
| TigerVNC | The servers that you typed |
| WinRAR | The last folder |

### Another part stays behind

| App | What stays behind |
|-----|-------------------|
| Ableton Live | The options (`Preferences.cfg`). The presets and the defaults of the User Library are saved |
| Adobe After Effects | Everything except your workspaces. Copy the keyboard shortcuts and your animation presets yourself |
| Affinity Photo 2 | Everything except the `.propcol` libraries: shortcuts, workspaces and palettes |
| Android Studio, CLion, DataGrip, GoLand, IntelliJ IDEA, JetBrains Rider, PhpStorm, PyCharm Community, RubyMine, RustRover, WebStorm | Everything except the options of the editor, the fonts, the look, the code style and the shortcuts, and your own keymaps, live templates, code styles and colour schemes. Install the plug-ins again |
| AntiDupl.NET | The language, the window and the shortcuts (`options.xml`), because the file holds the name of the account. The profiles are saved |
| Cakewalk | The shortcuts, the colours and the effect presets, which are in the registry |
| Cinema 4D | Everything except the layouts and the scripts in the folder `library` |
| DBeaver | The list of connections. The SQL scripts are saved |
| Equalizer APO | The chosen sound device and the VST plug-ins. Tick the device in the Device Selector and restart |
| Fences | The look and the options. The fences, their icons and the snapshots are saved |
| FreeFileSync | The passwords of servers, the notes, the command after a sync and the commands that you typed or named yourself. The folder pairs of the last session, the options and the last folders are saved, also the address of a server and the user name for it. The names of folders and the filters are saved as you typed them. FreeFileSync 12 or later asks for the password. The questions and warnings that you switched off are on again. The job files (`.ffs_gui`, `.ffs_batch`) stay behind. **Before the first sync on the new computer, check both folders of each pair.** A drive letter can be another disk there. A sync that mirrors deletes each file that the other folder does not have, so a source folder that is still empty or has other files is a danger too. The setup reminds you of this. When the new computer has other pairs or options already, the saved ones replace them, and the passwords in them go too. Endstate makes a backup of the earlier files first. A file of the new computer that differs only in what this row names as left out stays as it is, with its passwords. Nothing syncs by itself after the setup |
| Ghidra | Everything except your scripts. Export the tools and the themes yourself, because a tool keeps the last arguments of the debugger |
| Gpg4win | `dirmngr.conf` |
| JetBrains Rider | What stays behind of the other JetBrains IDEs, and `GlobalSettingsStorage.DotSettings` with the C# code style. Export that in Rider |
| Kdenlive | The online media services that you added (`resourceproviders`), because such a file can hold a key |
| Listary | Every file except `Preferences.json` |
| Microsoft Office | Both Office folders, except the ribbon, the toolbars and the AutoCorrect lists. Templates and signatures are saved |
| Moonlight | The paired computers and the key of this computer. Pair with them again |
| NetBeans | Everything except the editor options, the formatting, the colours and the shortcuts of version 25 |
| PyCharm Professional | Everything except the options of the editor, the fonts, the look, the code style and the shortcuts, your own keymaps, live templates, file templates, code styles, colour schemes and inspection profiles, and the list of switched-off plug-ins. Install the plug-ins again |
| PuTTY | The host keys of the servers, also those that you entered in a session, and the certificate authorities that you trust. They list your servers, and a setup must not bring its own trust in a server. PuTTY asks once for each server. A restore of single apps does not write them back from an earlier save either, except the keys in a session |
| QOwnNotes | The accounts, note folders, notes, recent files, window layout, language, shortcuts and custom colour schemes. A portable save keeps the listed dark-mode and editor preferences |
| Rainmeter | The skins. The layouts are saved |
| RealVNC Viewer | The options that the module does not name |
| RetroArch | The override files of a core or a game |
| Scoop | The proxy, the tokens, the aliases, the folders of Scoop, the extra options of aria2, the date until which Scoop does not update itself, and the two options that only `scoop config` can set. The address of Scoop itself, its shim, the processor type and the style of `scoop cat` stay behind when they are not ones that Endstate knows. The other options are saved. Install the buckets and the apps again |
| Shotcut | The key of an online service, and the presets for a network stream (`presets\NetworkProducerWidget`), because such a preset holds an address and can hold its password |
| SQL Server Management Studio | The registered servers |
| StaxRip | Files other than the options, the encoder profiles and the project templates |
| Unity Hub | The preferences of the Unity editor |
| Vagrant | The list of plug-ins |
| VeraCrypt | The favourite volumes |

## What can still hold a login

Endstate saves some files as they are, because they are the settings themselves. A login that you typed into one of them is saved with it.

When Endstate finds an address with a login in these files, it says so after the save. It names the app, the number of files and the place that Endstate knows for the first one, and it leaves nothing out. It does not repeat the login, or the name of a file or folder that you or a program chose, because that can be the name of a server. A file that belongs to no app gets the same sentence without an app. Keep such a save private, or take the login out of the file and save again. A save that you make for others (`--share`) loses some logins, not all: see [Before you share a save](#before-you-share-a-save).

It finds most of these addresses, not all. It finds a name and a password before the host (`https://name:password@host`), and a password, a token, an access key or a signature behind `?`, `#` or `;` in an address. It looks only in text files of up to 1 MiB, and stops after 64 MiB of files of this size. No message does not mean that there is no login. Endstate does not find these:

- A key or a password that stands alone and not in an address.
- A login in a header, such as `Authorization: Basic`.
- An address without `https://` or the like at its start.
- A password before the host with a space or `://` in it, or with the quote that stands around the address. In an XML file also one with a `<`, `>` or `"` that is written as it is.
- An address that is written in codes as a whole, such as `http%3A%2F%2F`.
- A login in the path of an address, as some video streams and webhooks have it: `http://tv.example/live/name/password/1.ts`.
- A name that can also mean something else, such as `?key=`, `?code=` or `?auth=`.
- A value that looks like a placeholder as a whole, such as `password`, `secret`, `changeme`, `***`, `<password>`, `$name` or `%NAME%`, also when it is your real password.
- A password behind `?`, `#` or `;` with fewer than four characters. A token or key there with fewer than eight, or without a letter and a digit.
- A user name or a token alone before the host, unless it is a token of a well-known service.
- An address at a host that is kept for examples, such as `example.com`.
- A password that begins like a port and a path, as in `http://name:80/a@host`.
- A login in a larger file, in a file that is not text, or in a value that the setup itself holds, such as one of the registry.

These files and options can hold a login:

- A settings file in which you typed a key or a password yourself, for example of Windows Terminal, WezTerm or Notepad++.
- The `settings.json` of VS Code, VSCodium, Antigravity IDE, Cursor, Windsurf, Arduino IDE and Azure Data Studio: the login of a proxy, the environment of the terminal and the keys of extensions.
- The `tasks.json` of VS Code, VSCodium and Antigravity IDE.
- The keyboard shortcuts of Antigravity IDE, Arduino IDE, Cursor, Sublime Text, VS Code, VSCodium and Zed: a text or an argument that you typed for a command.
- Shell profiles and scripts, for example of Bash, Zsh, PowerShell, Nushell, AutoHotkey and Neovim, the controller scripts of Bitwig Studio, and the `Vagrantfile` and the aliases of Vagrant.
- The subagents of Claude Code and the custom agents of Google Antigravity: each can hold MCP servers of its own, with their keys. A subagent, a skill or a command of Claude Code can hold hooks too.
- The SQL scripts of DBeaver: a login or a query that you typed.
- Snippets, commands, rules, skills and actions, for example of Claude Code, Cursor, Google Antigravity, HeidiSQL, RStudio, Zed and Claws Mail, and the live templates and postfix templates of the JetBrains IDEs and Android Studio.
- The file templates and inspection profiles of PyCharm Professional, and the scripts of Cinema 4D.
- The environment variables of a PuTTY session and the command lines in it: the remote command, the command before the connection and the authentication plug-in.
- The commands of Sunshine and Snipaste, and the pager command in the options of bat.
- The keyword commands of Listary.
- The settings of Home Manager that a setup recorded, saved as they were typed. Only the program, file or field with an address in which Endstate recognises a login stays out.
- The presets of Shotcut for HTML and text: a text that you typed.
- The titles, effects and render profiles of Kdenlive, the style sheets of Joplin, the templates of Krita and Inkscape, and the processing profiles of RawTherapee: a text, a command or an address that you typed.
- The filaments and resins of PrusaSlicer: the notes, and the G-code of a filament, as you typed them.
- The macros, the scripts, the AutoText and the templates of LibreOffice: a login, a command or a text that you typed.
- The texts of Espanso: a password, an address or a command that you let it type for you.
- The saved queries and pipelines of MongoDB Compass: what you searched for, such as the data of a person, and the name of the server. Compass keeps the login of the server in another file, which Endstate does not save.
- The aliases and triggers of WeeChat, and the commands and menus of HexChat: a command that you typed.
- The aliases of GitHub CLI, the language servers of Helix, and the options of Starship and Sublime Text: a command or a setting that you typed.
- The options of Alacritty, fastfetch, lazydocker, lazygit, RStudio, Typora, Yazi and Zellij: a command or an address that you typed.
- The scripts of darktable, Emacs, Ghidra (`.java` and `.py`), Mixxx, OpenSCAD and Yazi, and the script templates of Godot.
- The text files of Equalizer APO. A line with `VSTPlugin:` can hold `ChunkData`, the saved state of the plug-in. Endstate does not look for a login in it.
- The bindings in mpv and mpv.net, their scripts and saved script options.
- The style sheets of CopyQ, darktable, Dolphin, Gajim, Typora and Zettlr, and the filters of Wireshark: a text or an address that you typed.
- Playlists, for example of AIMP and foobar2000: the address of a stream can hold a login.
- An address of a server in the options: the proxy of Cemu and Parsec, the print server of OpenSCAD and the online service of Shotcut.

A save can also name you or your files. Rhinoceros saves the e-mail address that you gave it. No source lists the options of Honeyview, so they can name the last files.
Some apps keep the last files or folders in their settings file, and that file is saved whole: Aseprite, Cemu, KiCad, LMMS, MarkText, mGBA, MKVToolNix, Okular, RawTherapee and StaxRip, and possibly others.
Obsidian saves the list of your vaults, with the path of each folder. A profile of AntiDupl.NET has the full path of each folder that it searches or skips.

### Before you share a save

Do not share a save that holds one of the files or options above. `--share` makes a save for others and cuts some logins out of it, not all.

It cuts an address behind its `name://` when an `@` stands there, or a value behind `?`, `&`, `#` or `;` whose name says password, token, key or signature. So `http://name:password@host/list` becomes `http://redacted`.

These logins stay in the save, and no message names them:

- A login in the path of an address. The address of a webhook is one: `https://hooks.example/services/T0/B0/…`. Everyone who has it can use it. The addresses of many video streams have the name and the password there: `http://tv.example/live/name/password/1.ts`.
- A login behind another name in an address, such as `?code=`, `?sid=` or `?p=`.
- A login in an address without `name://`, and a password, a token or a key that stands alone.

Look for them yourself before you give the save to anyone. To look into a save, make a copy of it and change its ending to `.zip`.

On a Mac, a save keeps the path of an app that no package manager brought, such as `~/Applications/Own Folder/Example.app`. `--share` leaves the folder out, because you can have given it any name: the file says `/Applications/Example.app`. A setup looks there first, and then for the same app in the other folders of apps. Your own save keeps the folder.

With every save, also with `--share`, `--portable` and `--sanitize`, the name of a Homebrew tap stays: a package from `owner/tap`, so from none of Homebrew's own taps, has the account name of the owner in its `id` and in its `refs`. Another app of the same name can be in another tap, so a setup needs it to install the right one. If this is your own tap, everyone who gets the file sees your account name. If you do not want that, do not choose the package, or leave it out with `--exclude`.

`--share` cannot read a file in an old encoding (not UTF-8 or UTF-16), and no file that is not text. Such a file stays as it is. The list `unscanned` in the `metadata.json` of the save names it. Endstate says so when it finds a login in one of them, and it does not find all.

The cut can take more than the login: the rest of the line, or the rest of the text that holds the address. A snippet that an app stores as one text ends at its first such address. Harmless addresses with an `@` go as well. So a script or a command can stop working for the person who gets the save. Endstate names each app that lost something this way, so that you can tell that person. Your own save, made without `--share`, is not cut.

Some restored files run by themselves or can start a program: scripts, plug-ins and macros of an app, live templates of a JetBrains IDE, hooks and MCP servers in the skills, commands and agents of a coding assistant, and the text files of Equalizer APO, which can load a plug-in. Take a save with such files only from people you trust.

A save of an earlier version can hold more logins than a new one. Keep it private.

`endstate export-config` does not make a save. It copies files and folders as they are, with any login in them. Do not share its output.

## What a password on a save covers

A save opens without a password. `endstate lock` makes a copy that opens only with one, so that a lost stick or a cloud folder shows nothing of your settings. The names of your apps, of their extensions and of your tools are behind the password too.

- It protects that one file. The save that you locked, and each copy that you sent earlier, still opens without a password. So does the save that `endstate unlock` makes. Delete them when you no longer need them.
- Endstate can have its own copies of the last saves of this computer, and `endstate saves list` shows them. They open without a password too, also when you locked the save that you took with you. They are in a folder that only your account and the administrators of the computer can read.
- Before you clear the old computer, open the locked save once on the other one. Only that shows that the copy is whole.
- `endstate unlock` writes the readable copy only where the computer keeps it from other accounts, so not on a stick with FAT or exFAT and not in a network folder. Keep it out of a cloud folder yourself: that uploads it at once.
- It does not protect the photos and documents beside the save. Anybody who has the disk can open them.
- The name of the file, its date and its size stay readable.
- `endstate unlock` writes a readable copy. When you stop it, it removes what it wrote. When the run is killed or the power goes in that moment, a copy can stay in the folder of the new file, below a name that starts with `.endstate-unlock-`. On a Linux disk that can keep a file without a name, nothing stays. Everywhere else, `unlock` says the place before it writes. Delete the copy. Another `unlock` into the same folder also removes it.
- `endstate extract-settings` needs the unlocked save, and the folder that it writes has no password. Delete the unlocked copy afterwards.
- Nobody can open the file without the password. Endstate cannot reset it or look it up. If you forget it, make a new save on the old computer.
- It helps only as long as nobody can guess the password. Do not send it together with the file.
- Whoever gets the file and the password sees everything in the save. A password takes no login out of it.
