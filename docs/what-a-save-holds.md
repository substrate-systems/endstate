# What a save holds

A save is the file that Endstate makes of your apps and settings ("Save this computer", or `endstate capture`).
A login is a password, an access key, a sign-in token or a licence code. A save leaves out the files and options that are known to hold one.
So some apps come back without settings, or with a part of them. This page lists these apps.

The lists describe the version of Endstate that this page belongs to. They come from the modules in [`modules/apps/`](../modules/apps/).
The `notes` field of each `module.jsonc` names the exact files and gives the reason.

When an app or a Home Manager configuration was installed from an address in which Endstate recognises a login, a save leaves the app or the configuration out and says so. Install it again yourself.
Endstate looks before the host, in the query and in the fragment of the address. It does not recognise a token in the path, or a short one that stands alone before the host.
This holds only for what is installed. Endstate does not look for a login in the addresses that the settings of an app hold.
When you put a link into a settings folder yourself, a save takes the file behind it, also one that it would leave out by its name.

An app that no list here names has its settings saved and restored as its module describes.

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

> Adobe After Effects, Adobe Premiere Pro, Android Studio, Cinema 4D, CLion, DataGrip, DxO PhotoLab, GoLand, IntelliJ IDEA Community, IntelliJ IDEA Ultimate, JetBrains Rider, Mozilla Thunderbird, PhpStorm, PyCharm Community, RubyMine, RustRover, WebStorm

Apps whose settings are no longer saved since this release:

> AnyDesk, ASUS GPU Tweak III, Cobian Reflector, Cryptomator, Elgato Stream Deck, FastRawViewer, FastStone Image Viewer, Files, FreeCommander XE, GlassWire, GPU-Z, IrfanView, KVIrc, Marmoset Toolbag, MediaMonkey, Modo, NoMachine, nomacs, ocenaudio, Oh My Posh, PDF-XChange Editor, pnpm, Portmaster, Process Lasso, Proton VPN, rekordbox, Revo Uninstaller, Royal TS, ShareX, TablePlus, Total Commander, TreeSize Free, Waveform, WireGuard, WizTree, WPS Office, Xtreme Download Manager, Yarn, YubiKey Manager

Files, nomacs and Total Commander keep their options in one file, together with the addresses, the commands or the searches that you typed.
Export the settings in Files, and copy `settings.ini` of nomacs and `wincmd.ini` of Total Commander yourself.
Nothing says what the settings of FastRawViewer, FastStone Image Viewer, FreeCommander XE, GlassWire, GPU-Z, ocenaudio, Revo Uninstaller, TablePlus and TreeSize Free hold. Copy the folders yourself where the app has one, set the options of the others again, and export the connections in TablePlus.
Process Lasso keeps the password of its configuration in the file with the rules. Export the configuration in Process Lasso.

Endstate has no package for Cobian Reflector, FastRawViewer, GPU Tweak III, Marmoset Toolbag, Modo, Waveform and Yarn. Install these yourself.

The other apps:

> AIDA64 Extreme, Anki, Apache Maven, aria2, AWS CLI, Betterbird, Bitwarden, Bitwarden CLI, BizHawk, Brave Browser, Bruno, btop++, Claude Desktop, Clementine Music Player, cloudflared, conda (Miniconda), DbGate, Deno, Devin Desktop, digiKam, Discord, Ditto, Docker Desktop, Duplicati, Eclipse Temurin 8 JRE, Electronic ID software, FanControl, Ferdium, FFmpeg, Flycast, Free Download Manager, FreeFileSync, GIMP 3, Git, Go, Google Antigravity, Google Chrome, Gradle, Greenshot, Helm, Insomnia, Internet Download Manager, iTunes, KeePass 2, KeePassXC, Kopia, ksnip, kubectl, Libre Hardware Monitor, Macrium Reflect, Mailbird, Mailspring, MakeMKV, Malwarebytes, MariaDB Server, Microsoft Edge, MobaXterm, Motrix, Mozilla Firefox, mRemoteNG, Mullvad Browser, NetBird, Node.js, NordVPN, npm, OBS Studio, Ollama, ONLYOFFICE Desktop Editors, OpenCode Desktop, OpenVPN Connect, Oracle VirtualBox, PeaZip, PicGo, PicPick, pip, Plex Media Server, PostgreSQL 18, PotPlayer, Python 3.14, qBittorrent, QOwnNotes, Rambox, Rancher Desktop, rclone, RedisInsight, Remmina, Remote Desktop Manager, Resilio Sync, RPCS3, RustDesk, Scoop, Screenpresso, ScreenToGif, Shutter Encoder, Signal, Slack, smartmontools, Spotify, Spyder, SQLiteStudio, Steam, Strawberry Music Player, SumatraPDF, SyncBackFree, Syncthing, Tabby, Tailscale, Telegram Desktop, Terraform, Tesseract OCR, Tixati, Transmission, Ultimate Vocal Remover, VLC Media Player, Vorta, Warp Terminal, WinBox (MikroTik), WinSCP, XnConvert, yt-dlp, YubiKey Manager CLI, Zoom Workplace

For KeePassXC, OBS Studio and Strawberry, a save can hold single preferences. It can also hold which browser opens web addresses.
It never holds the bookmarks, the passwords or the extensions of a browser.

## Saved, but not put back

A restore leaves these alone. The files are in the save, so you can copy them yourself.

- Everything of dBpoweramp, Parsec, RealVNC Viewer, Serato DJ, StaxRip and TigerVNC.
- The lists of extensions of Cursor, VS Code, VSCodium and Windsurf.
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
| CherryTree, Freeplane, Joplin, Scribus, Zettlr | The options |
| Claws Mail | The options, the accounts, the folder list and the address books |
| Cmder, ConEmu | The options in `ConEmu.xml` |
| eM Client | The options, the accounts and the signatures |
| f.lux | Everything except the wake time and the location. The location is the place where you live: `--share` leaves f.lux out |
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
| mpv | `mpv.conf` |
| OneCommander | The options. Your own themes, resources and templates are saved |
| ownCloud | The options, the accounts and the folders. A restore of single apps does not write them back from an earlier save either: sign in again |
| Podman Desktop | The options. The list of registries is saved |
| PPSSPP, Ryujinx | The options |
| Serato DJ | The options. The crates and the track list are saved |
| Studio One | Everything except the external devices, the shortcuts and your own controllers |
| Substance 3D Painter | The options and the plug-ins |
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

> 3ds Max, Ardour, Aseprite, AutoHotkey, Avidemux, Claude Code, Clink, Cursor, Gajim, GIMP, GNU Emacs, Godot, Hyper, Keypirinha, KiCad, Mixxx, Neovim, Nuke, Nushell, paint.net, QuickLook, Renoise, WezTerm, Windsurf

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
| Affinity Photo 2 | Everything except the `.propcol` libraries: shortcuts, workspaces and palettes |
| Cakewalk | The shortcuts, the colours and the effect presets, which are in the registry |
| DBeaver | The list of connections. The SQL scripts are saved |
| Fences | The look and the options. The fences, their icons and the snapshots are saved |
| Gpg4win | `dirmngr.conf` |
| Listary | Every file except `Preferences.json` |
| Microsoft Office | Both Office folders, except the ribbon, the toolbars and the AutoCorrect lists. Templates and signatures are saved |
| Moonlight | The paired computers and the key of this computer. Pair with them again |
| NetBeans | Everything except the editor options, the formatting, the colours and the shortcuts of version 25 |
| PyCharm Professional | All option files except those that the module names, for version 2026.1 |
| PuTTY | The host keys of the servers, also those that you entered in a session, and the certificate authorities that you trust. They list your servers, and a setup must not bring its own trust in a server. PuTTY asks once for each server. A restore of single apps does not write them back from an earlier save either, except the keys in a session |
| Rainmeter | The skins. The layouts are saved |
| RealVNC Viewer | The options that the module does not name |
| RetroArch | The override files of a core or a game |
| Shotcut | The key of an online service |
| SQL Server Management Studio | The registered servers |
| StaxRip | Files other than the options, the encoder profiles and the project templates |
| Unity Hub | The preferences of the Unity editor |
| Vagrant | The list of plug-ins |
| VeraCrypt | The favourite volumes |

## What can still hold a login

Endstate saves some files as they are, because they are the settings themselves. A login that you typed into one of them is saved with it.

- A settings file in which you typed a key or a password yourself, for example of Windows Terminal, WezTerm or Notepad++.
- The `settings.json` of VS Code, VSCodium, Cursor, Windsurf, Arduino IDE and Azure Data Studio: the login of a proxy, the environment of the terminal and the keys of extensions.
- The `tasks.json` of VS Code and VSCodium.
- Shell profiles and scripts, for example of Bash, Zsh, PowerShell, Nushell, AutoHotkey and Neovim.
- Snippets, commands, rules and actions, for example of Espanso, Claude Code, Cursor and Claws Mail.
- The remote command and the environment variables of a PuTTY session.
- The commands of Sunshine and Snipaste.
- The keyword commands of Listary.
- The settings of Home Manager that a setup recorded, saved as they were typed. Only the program, file or field with an address in which Endstate recognises a login stays out.
- Playlists, for example of AIMP and foobar2000: the address of a stream can hold a login.
- An address of a server in the options: the proxy of Cemu and Parsec, the print server of OpenSCAD and the online service of Shotcut. Endstate does not look for a login in it.

A save can also name you or your files. Rhinoceros saves the e-mail address that you gave it. No source lists the options of Honeyview, so they can name the last files.
Some apps keep the last files or folders in their settings file, and that file is saved whole: Aseprite, Cemu, KiCad, LMMS, mGBA, MKVToolNix, Okular and RawTherapee, and possibly others.
Obsidian saves the list of your vaults, with the path of each folder.

Do not share a save that holds one of these. `--share` does not remove passwords, tokens or keys.

A save of an earlier version can hold more logins than a new one. Keep it private.

`endstate export-config` does not make a save. It copies files and folders as they are, with any login in them. Do not share its output.
