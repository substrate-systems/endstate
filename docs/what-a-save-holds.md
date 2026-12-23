# What a save holds

A save is the file that Endstate makes of your apps and settings ("Save this computer", or `endstate capture`).
A login is a password, an access key, a sign-in token or a licence code. A save leaves out the files and options that are known to hold one.
So some apps come back without settings, or with a part of them. This page lists these apps.

The lists describe the release after 2.37.0. They come from the modules in [`modules/apps/`](../modules/apps/).
The `notes` field of each `module.jsonc` names the exact files and gives the reason.

An app that no list here names has its settings saved and restored as its module describes.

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

> AnyDesk, ASUS GPU Tweak III, Cobian Reflector, Cryptomator, Elgato Stream Deck, IrfanView, KVIrc, Marmoset Toolbag, MediaMonkey, Modo, NoMachine, Oh My Posh, PDF-XChange Editor, pnpm, Portmaster, Proton VPN, rekordbox, Royal TS, ShareX, Waveform, WireGuard, WizTree, WPS Office, Xtreme Download Manager, Yarn, YubiKey Manager

Endstate has no package for Cobian Reflector, GPU Tweak III, Marmoset Toolbag, Modo, Waveform and Yarn. Install these yourself.

The other apps:

> AIDA64 Extreme, Anki, Apache Maven, aria2, AWS CLI, Betterbird, Bitwarden, Bitwarden CLI, BizHawk, Brave Browser, Bruno, btop++, Claude Desktop, Clementine Music Player, cloudflared, conda (Miniconda), DbGate, Deno, Devin Desktop, digiKam, Discord, Ditto, Docker Desktop, Duplicati, Eclipse Temurin 8 JRE, Electronic ID software, FanControl, Ferdium, FFmpeg, Flycast, Free Download Manager, FreeFileSync, GIMP 3, Git, Go, Google Antigravity, Google Chrome, Gradle, Greenshot, Helm, Insomnia, Internet Download Manager, iTunes, KeePass 2, KeePassXC, Kopia, ksnip, kubectl, Libre Hardware Monitor, Macrium Reflect, Mailbird, Mailspring, MakeMKV, Malwarebytes, MariaDB Server, Microsoft Edge, MobaXterm, Motrix, Mozilla Firefox, mRemoteNG, Mullvad Browser, NetBird, Node.js, NordVPN, npm, OBS Studio, Ollama, ONLYOFFICE Desktop Editors, OpenCode Desktop, OpenVPN Connect, Oracle VirtualBox, PeaZip, PicGo, PicPick, pip, Plex Media Server, Poetry, PostgreSQL 18, PotPlayer, Python 3.14, qBittorrent, QOwnNotes, Rambox, Rancher Desktop, rclone, RedisInsight, Remmina, Remote Desktop Manager, Resilio Sync, ripgrep, RPCS3, RustDesk, Scoop, Screenpresso, ScreenToGif, Shutter Encoder, Signal, Slack, smartmontools, Spotify, Spyder, SQLiteStudio, Steam, Strawberry Music Player, SumatraPDF, SyncBackFree, Syncthing, Tabby, Tailscale, Telegram Desktop, Terraform, Tesseract OCR, Tixati, Transmission, Ultimate Vocal Remover, VLC Media Player, Vorta, Warp Terminal, WinBox (MikroTik), WinSCP, XnConvert, yt-dlp, YubiKey Manager CLI, Zoom Workplace

For KeePassXC, OBS Studio and Strawberry, a save can hold single preferences. It can also hold which browser opens web addresses.
It never holds the bookmarks, the passwords or the extensions of a browser.

## Saved, but not put back

A restore leaves these alone. The files are in the save, so you can copy them yourself.

- Everything of dBpoweramp, GlassWire, ocenaudio, Parsec, RealVNC Viewer, Serato DJ, StaxRip, TigerVNC and TreeSize Free.
- The lists of extensions of Cursor, VS Code, VSCodium and Windsurf.
- The connections of Azure Data Studio (in `settings.json`), MySQL Workbench, and SQL Server Management Studio 20 and 21. A restore would replace the connections of the new computer, and with them the way to the passwords that are stored there.

## Saved only in part

Set up again what stays behind, or export it in the app.

### The main options or accounts stay behind

| App | What stays behind |
|-----|-------------------|
| AIMP, Audacity, Bitwig Studio, darktable, Inkscape, Kdenlive, XnView MP | The options |
| Blender | The options and the startup file. The bookmarks and the presets, with your themes, are saved for version 4.0 |
| CherryTree, Freeplane, Joplin, Scribus, Zettlr | The options |
| Claws Mail | The options, the accounts, the folder list and the address books |
| Cmder, ConEmu | The options in `ConEmu.xml` |
| eM Client | The options, the accounts and the signatures |
| f.lux | Everything except the wake time and the location |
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
| ownCloud | The options, the accounts and the folders. A restore does not write them back from an earlier save either: sign in again |
| Podman Desktop | The options. The list of registries is saved |
| PPSSPP, Ryujinx | The options |
| Serato DJ | The options. The crates and the track list are saved |
| Studio One | Everything except the external devices, the shortcuts and your own controllers |
| Substance 3D Painter | The options and the plug-ins |
| VirtualDJ | The options |
| Wave Link | The options and the backups |
| XYplorer | The options and the licence |
| Zotero | The options and the account. The plug-ins and the layout of the lists are saved: copy them into the new profile |

### Saved in part since 2.37.0

These apps save some settings, but not the parts that can hold a login, such as the sites of FileZilla and the proxy password of a PuTTY session.
The notes of [2.37.0](https://github.com/substrate-systems/endstate/releases/tag/v2.37.0) name the exceptions.

> Adobe Acrobat Reader, Adobe Lightroom Classic, Arduino IDE, BiglyBT, Calibre, Deluge, Directory Opus, Dolphin, DuckStation, Everything, FileBot, FileZilla, Flow Launcher, FrostWire, HexChat, JDownloader 2, Kodi, Moonlight, Mp3tag, MPC-HC, MusicBee, Nextcloud, OpenRGB, PCSX2, pgAdmin 4, Pidgin, PowerToys, PuTTY, REAPER, Rust (rustup/Cargo), SMPlayer, Sublime Text, WeeChat, Winamp, WinRAR, Wireshark, YASB, Zed

### What plug-ins and scripts stored stays behind

From a folder of scripts, plug-ins or commands, only the file types that belong to the program travel, such as code, themes, presets and pictures.
The module names these types in `includeGlobs`. A script can keep a login in any other file beside itself, so such a file stays behind.
A `.git` folder never travels.

> 3ds Max, Ardour, Aseprite, AutoHotkey, Avidemux, Claude Code, Clink, Cursor, Gajim, GIMP, GNU Emacs, Godot, Hyper, Keypirinha, KiCad, Mixxx, Neovim, Nuke, Nushell, paint.net, QuickLook, Renoise, WezTerm, Windsurf

GNU Emacs also leaves `init.el`, `.emacs` and `custom.el` behind, because Customize writes logins into them. Copy your start file yourself.

### Another part stays behind

| App | What stays behind |
|-----|-------------------|
| Affinity Photo 2 | Everything except the `.propcol` libraries: shortcuts, workspaces and palettes |
| Cakewalk | The shortcuts, the colours and the effect presets, which are in the registry |
| DBeaver | The list of connections. The SQL scripts are saved |
| Fences | The look and the options. The fences, their icons and the snapshots are saved |
| Gpg4win | `dirmngr.conf` |
| Listary | Every file except `Preferences.json` |
| Microsoft Office | The local Office folder, except the ribbon and the toolbars. Templates and signatures are saved |
| NetBeans | Everything except the editor options, the formatting, the colours and the shortcuts of version 25 |
| Process Lasso | Every file except `prolasso.ini` |
| PyCharm Professional | All option files except those that the module names, for version 2026.1 |
| Rainmeter | The skins. The layouts are saved |
| RealVNC Viewer | The options that the module does not name |
| RetroArch | The override files of a core or a game |
| Shotcut | The key of an online service |
| SQL Server Management Studio | The registered servers, and the recent connections of version 18 and 19 |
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

Do not share a save that holds one of these. `--share` does not remove passwords, tokens or keys.

A save of an earlier version can hold more logins than a new one. Keep it private.

`endstate export-config` does not make a save. It copies files and folders as they are, with any login in them. Do not share its output.
