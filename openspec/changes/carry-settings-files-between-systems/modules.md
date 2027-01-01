# Verdict for each module

This table has every module that saves files or registry settings on Windows and whose
app installs on Linux. A module that saves nothing on Windows, such as btop, is not here.
It has nothing to bring. For the file of an app like that, the save on Windows comes
first.

55 modules are planned to cross, 32 need a check, and 54 do not cross.

**A planned module is not a proven one.** It gets its declaration only with the proof of
design part 3, for the version that it installs on Linux. The column "Proof" says what
that proof is:

- "source": the app only reads the files that a person writes. The maker's source or
  documentation shows that. The run has to show only that the first start leaves the file
  alone, and the list of the app's own files (design part 3).
- "run": the app makes, copies or moves files itself, or the source alone does not show
  that it reads the file. The run has to show the reading too.

Without its proof a module goes to "Needs a check". The link and the run stand in the
module's notes.

Short forms for Linux places:

- `config` is `~/.var/app/<app>/config` for a Flatpak, and `${xdg.config}` for every other
  copy.
- `data` is `~/.var/app/<app>/data` for a Flatpak, and `${xdg.data}` for every other copy.
- A path with `~` is the same for every copy.

"Stays" names what the module saves and leaves behind between systems. "Closed" means
that the app writes the file at its end, so it has to be closed.

## First slice

All of these need a run. The column "Shown by the run" says what two runs of task 1.1 have
shown. "Read" holds before the first start and after it.

- "read": the app opened the file and read it, and the file held its values after the end.
- "offered": the app reads the file only when a person chooses it (design part 3).
- "source": the maker's source reads it in the same way as a file that the run showed.

| Module | What crosses | Place on Linux | Shown by the run | Stays, and notes |
|---|---|---|---|---|
| bat | `config`, `themes`, `syntaxes` | `config/bat` | read: all three. bat lists the theme and the syntax after `bat cache --build`. Before it, bat calls the theme unknown | `themes` and `syntaxes` have no effect until `bat cache --build` has run, and the documentation says so. `config` works at once. If it names such a theme, bat takes its default theme until then |
| cursor | `settings.json`, `keybindings.json`, `snippets` | `config/Cursor/User` | read: `settings.json` and `keybindings.json`. source: `snippets`. Cursor asks for an account before it opens an editor, and looked into the folder. VS Code and VSCodium have the same code and read it | `rules`: the maker names no such folder. The file or its preferences. Cursor adds options of its own to `settings.json` while it starts, and keeps the others. It writes nothing at its end, so it need not be closed |
| joplin | `keymap-desktop.json`, `userstyle.css`, `userchrome.css`, `plugins` | `~/.config/joplin-desktop` | read: all four. Joplin loaded the plug-in | The Flatpak reads the person's own folder. Only `*.jpl` of `plugins` crosses, also from an older save. Closed. Options: single preferences |
| kdenlive | the folder `kdenlive` with effects, profiles, titles and library | `data/kdenlive` | read: an effect, which Kdenlive lists, and a profile. source: titles and library | `kdenliverc` can hold the login of a media service and names folders and programs, so its single preferences cross and the file stays ([kdenlivesettings.kcfg](https://github.com/KDE/kdenlive/blob/v26.12.0/src/kdenlivesettings.kcfg)). The layouts and `kdenliveui.rc` hold window state. `resourceproviders` can hold a key (`clientkey`), so a save leaves the whole folder out |
| krita | `kritashortcutsrc` | `config` | read: the key that it sets ended Krita | Closed. Options: single preferences |
| krita | brushes, presets, palettes and the other resource folders, `input`, `shortcuts`, `color-schemes`, `templates`, `tags`, `workspaces` | `data/krita` | read: a palette and a gradient, which Krita lists, a colour scheme, a scheme in `shortcuts`, and a profile in `input`. source: the other folders | Closed. `kritadisplayrc`, `sessions` and `windowlayouts` hold the screen and opened files |
| shotcut | `presets`, `profiles`, `transitions` | `data/Meltytech/Shotcut` | read: a profile, and the project had its size. offered, by the source alone: `presets`. source: `transitions` | The registry options. `presets/NetworkProducerWidget` holds addresses of streams, so a save leaves the whole folder out |
| vscode | `settings.json`, `keybindings.json`, `snippets`, `tasks.json` | `config/Code/User` | read: all four | The file or its preferences |
| vscodium | `settings.json`, `keybindings.json`, `snippets`, `tasks.json` | `config/VSCodium/User` | read: all four | The file or its preferences |

**Files of the app itself.** A third run started each app once in an empty home, and
listed the files that the app made.

| Module | Made at a place that crosses | What happens to the file of the person there |
|---|---|---|
| bat, joplin, kdenlive, shotcut, vscode, vscodium | none | nothing to keep |
| cursor | `settings.json` | read and kept in both rounds, with options that Cursor adds |
| krita | files in `gradients` and `palettes` | `default.gpl` has the name of such a file, and Krita read and kept it in both rounds |

Joplin, Cursor, VS Code and VSCodium also keep databases, cookies and a key in the
same folder. No module names them, so they do not cross. Two rows were not read in
either round, and both have their proof from the source: the snippets of Cursor and the
presets of Shotcut.

## Second slice

Eight of these are declared: calibre, github-cli, helix, inkscape, powershell-profile,
rawtherapee, starship and sublime-text.
[A hosted run](https://github.com/substrate-systems/endstate/actions/runs/51729710157) read
their files before the first start and after it. Only RawTherapee made a file of its own,
`options`, and that file does not cross.

Nineteen more are declared: cherrytree, copyq, darktable, emacs, eza, fastfetch, gajim, godot,
k9s, lazydocker, lazygit, marktext, nushell, openscad, smplayer, wireshark, yazi, zellij and
zettlr. The hosted run of 25 December 2026 read their files before the first start and after
it. `sources.md` lists the files that these apps made themselves. Each app that made a file at
such a place read and kept the one of the person.

Four more are declared: alacritty, neovim, rstudio and vagrant. A second hosted run of
25 December 2026 read their files before the first start and after it. RStudio read the template
only after the first start, because before it a window with news lay over the editor. None of the
four made a file at a declared place.

Five more are declared: arduino-ide, dolphin-emulator, handbrake, mixxx and typora. The same run
read their files before the first start and after it. `sources.md` lists the files that they made
themselves.

The same run read the files of zed, which is declared too. Its three files stood in
`platforms.linux.restore` before, and `across` has taken their place.

One more is declared: libreoffice. The runs read its files only after its first start, which copies
presets over the files that are there. So its files wait for the sign of that start, on Linux as on
Windows, and the answer says to start the app and to apply again.

Two more are declared: espanso and mongodb-compass. A third hosted run of 25 December 2026 read
their files before the first start and after it. It read the file of beekeeper-studio too, which
is in the last table: the entry that restores it does not keep the whole file.

Nine more are declared on 27 December 2026: antigravity-ide, bitwig-studio, claude-code,
dbeaver, google-antigravity, heidisql, lapce, nextcloud and pcsx2.
[A hosted run of that day](https://github.com/substrate-systems/endstate/actions/runs/52125260674)
read the files of Antigravity IDE 2.9.0 (without an account) and of Lapce 0.4.6, and the
language file of DBeaver 26.3.0, before the first start and after it. Bitwig Studio did not start
there. The scripts of DBeaver and the files of the other six have the source or the documentation
alone.

The same run checked the single preferences that cross. digiKam 9.2.0, DBeaver 26.3.0, Joplin
3.7.27, Kdenlive 26.12.0, LibreOffice 26.8.4.1, LosslessCut 3.69.0, MarkText 0.24.0, mGBA 0.11.0,
MKVToolNix 104.0, Moonlight 6.2.0, OBS Studio 33.0.3, Transmission 4.1.5 and Zed 1.33.0, each from
Flathub, read the options before the first start and after it, and kept them as they were in the
file. LibreOffice also showed a hatch and a picture of its tables.

An app also keeps an option that it does not know, so the run does not prove the name of a key.
The names, groups and ranges come from the sources of the apps. `go-engine/internal/portable/testdata/preferences`
lists them, and a test compares every module with its list. Thirteen lists only keep what release
2.40.0 had, as their first line says; the others name their source. Some names of
digiKam and one value of Joplin come from their sources alone, because the comparison corrected
them after that run.

| Module | What crosses | Place on Linux | Proof | Stays, and notes |
|---|---|---|---|---|
| alacritty | `alacritty.toml`, `themes` | `config/alacritty` | read: all | `alacritty.yml`: version 0.13 replaced this format. `alacritty migrate` on the old computer makes the new file |
| antigravity-ide | `settings.json`, `keybindings.json`, `tasks.json`, `snippets` | `config/Antigravity IDE/User` | read | A build of VS Code 1.107, which read the same four files. The list of extensions names folders of one computer and is not saved |
| arduino-ide | `keymaps.json` | `~/.arduinoIDE` | read: all | `settings.json` can hold a login |
| bitwig-studio | `*.js` and `*.bwextension` of `Controller Scripts` | `~/Bitwig Studio` | source: the maker names the folder | The Flatpak has access to the home folder and reads the same place. The options can hold a login |
| calibre | `shortcuts` | `config/calibre` | read: all | `gui.json` names libraries by path |
| cherrytree | `styles` | `config/cherrytree` | read: all | `print.cfg` names a printer; `lang`; `language-specs`: see below |
| claude-code | `CLAUDE.md`, `keybindings.json`, `rules`, `commands`, `skills`, `agents`, `output-styles` | `~/.claude` | source: [the documentation](https://code.claude.com/docs/en/claude-directory) gives one folder for every system. A run cannot show the reading, because Claude Code starts only with an account | `settings.json`, the MCP servers and the plug-ins can hold a key, and a `.json` file in `themes` can be anything. The skills in `synced` come from the account. A script of a skill loses its right to execute, as in google-antigravity |
| copyq | `themes` | `config/copyq` | read: all | `copyq.ini` has another name on Linux and names programs |
| darktable | `shortcutsrc`, `user.css`, `luarc`, `lua` | `config/darktable` | read: all | Closed. `data.db` fits one version of the program. darktable only writes to `styles`, when a person exports one |
| dbeaver | `global-settings.ini`, and `*.sql` of `Scripts` in the project General | `data/DBeaverData` | read: `global-settings.ini`, where `nl` is the only option. source: DBeaver 26.3.0 makes the project around a script folder that is there | Closed. Waits while the Flatpak still has to copy the folder of an older version, `~/.local/share/DBeaverData` or before 6.1.3 `~/.local/share/.DBeaverData`: it does that only while its own folder is not there. The connections stay |
| dolphin-emulator | `GameSettings`, `Styles`, `Themes` | `data/dolphin-emu` | read: all | Two places on Windows. When both have files, those of `Documents` come, because Dolphin reads them first. The other files name graphics drivers and controllers |
| emacs | `early-init.el`, `abbrev_defs`, `user-lisp` | `~/.emacs.d` | read: all | Closed. Emacs reads `user-lisp` since version 31. `lisp`, `themes`, `snippets`: only an init file names them, and the save has none. `bookmarks` names files |
| espanso | `config`, `match` | `config/espanso` | read: all | A text can run a command, on Linux in Bash and not in PowerShell. The page says so |
| eza | `theme.yml` | `config/eza` | read: all | Two places on Windows |
| fastfetch | `config.jsonc` | `config/fastfetch` | read: all | Two places on Windows. The app reads the one below `.config` first |
| freeplane | `accelerator.properties`, the folder `accelerators`, `formats.xml` | `config/freeplane/1.12.x` | source: Freeplane 1.13.5 still uses the folder `1.12.x` | Later versions can use another folder. The options stay: one file holds paths, recent files and the keys of AI services. Templates can name local files or hold scripts |
| gajim | `shortcuts.json`, `theme` | `config/gajim` | read: `shortcuts.json`. offered: `theme` | |
| geany | `keybindings.conf`, `colorschemes`, and single preferences in both directions | `config/geany` | source: Geany 2.1.0 | Closed. `geany.conf` holds paths, commands and the name and mail address of the person |
| github-cli | `config.yml` | `config/gh` | read: all | |
| godot | `text_editor_themes`, `script_templates`, `feature_profiles` | `config/godot` | read: all | `editor_layouts.cfg` holds positions |
| google-antigravity | `GEMINI.md`, `AGENTS.md`, both also in `config`, and `rules`, `agents`, `skills` of `config` | `~/.gemini` | source: the documentation. A run cannot show the reading, because an agent starts only with an account | `mcp_config.json`, `hooks.json` and `plugins` can hold a key. The lists that name more folders hold paths. A script of a skill loses its right to execute, so an agent has to start it with its program |
| handbrake | `presets.json` | `config/ghb` | read: all | `settings.json` belongs to the program for Windows |
| helix | `config.toml`, `languages.toml`, `themes` | `config/helix` | read: all | |
| hexchat | `colors.conf`, `pevents.conf` | `config/hexchat` | read in the source, no run yet | The options, the networks and the command lists: they can hold a login or a command |
| heidisql | `*.sql` of `Snippets` | `~/.config/heidisql` | source: 12.22 lists and reads the `*.sql` files of this folder | The sessions with their passwords are never saved |
| inkscape | `keys`, `templates` | `config/inkscape` | read: `keys` and the template `default.svg`. offered: the other templates | |
| k9s | `aliases.yaml`, `hotkeys.yaml`, `views.yaml`, `skins` | `config/k9s` | read: all | `config.yaml` names a folder of the computer. `plugins.yaml`: see below |
| lapce | `keymaps.toml`, `themes` | `config/lapce-stable`, `data/lapce-stable` | read: all, by 0.4.6. The Flatpak builds this name | `settings.toml` names programs of the terminal and holds the options of the plug-ins |
| lazydocker | `config.yml` | `config/lazydocker` | read: all | |
| lazygit | `config.yml` | `config/lazygit` | read: all | Three places on Windows. The file comes that lazygit reads: `%APPDATA%\jesseduffield\lazygit` first, then `%LOCALAPPDATA%\lazygit`, then `%APPDATA%\lazygit` |
| libreoffice | `autocorr`, `autotext`, `basic`, `Scripts`, `template`, `wordbook`, and of `config` the folder `soffice.cfg` and the tables `standard.so?` | `config/libreoffice/4/user` | read after the first start: a file of each folder, a toolbar and the tables of colours, hatches and pictures. source: the other four tables, which have the same reader | Closed. Waits for the first start. A theme of the `gallery` names its pictures by path. A dictionary with a name of its own has to be chosen again. Options: single preferences |
| marktext | `keybindings.json` | `config/marktext` | read: all | Closed. `preferences.json` can name a start folder, so its single preferences cross and the file stays. The app does not read `themes`: the folder is for the export |
| mixxx | `Custom.kbd.cfg`, `controllers`, `effects.xml` | `~/.var/app/org.mixxx.Mixxx/.mixxx`, else `~/.mixxx` | read: all | Closed. `soundconfig.xml` names sound devices, `samplers.xml` names files |
| mongodb-compass | `FavoriteQueries`, `SavedPipelines` | `config/MongoDB Compass` | read: all | A query holds what the person typed, and the name of its server. The page says so |
| mpv | `input.conf`, supported script options, Lua and JavaScript files, shaders | `~/.var/app/io.mpv.Mpv/config/mpv` ([Flathub recipe](https://github.com/flathub/io.mpv.Mpv/blob/master/io.mpv.Mpv.yaml)), else `${xdg.config}/mpv` | source: mpv reads its XDG config, including inside the Flatpak. Select shaders in mpv | mpv.net files and Windows DLLs stay on Windows. The package choice needs consent because the module also matches mpv.net |
| neovim | `init.lua`, `filetype.lua`, `lua`, `lsp`, `queries` | `config/nvim` | read: all | Every folder that can hold a Vim script that Neovim runs by itself: Windows line endings stop such a script at its first command. `lua` can hold one too, but Neovim runs it only when another script names it. A scheme that `init.lua` names and that stays in `colors` stops `init.lua` at that line |
| nextcloud | `sync-exclude.lst` | `config/Nextcloud` | source: version 35.0.7 reads the list that is there, and copies its own only when none is | The options hold the accounts |
| nushell | `config.nu`, `env.nu`, `login.nu`, `autoload` | `config/nushell` | read: all | |
| openscad | `libraries` | `~/.local/share/OpenSCAD` | read: all | The app asks for no `XDG_DATA_HOME`, so every copy reads one folder |
| openscad | `templates`, `color-schemes` | `config/OpenSCAD` | read: all | The registry options |
| pcsx2 | `gamesettings`, `cheats`, `patches` | `config/PCSX2` | source: version 2.8.2 has the three folders there, and takes its own choice for a graphics interface of Windows | `inputprofiles` names controllers. `custom_properties.ini` names games by path |
| powershell-profile | the two profiles of PowerShell 7 | `config/powershell` | read: all | Windows PowerShell 5 is not on Linux |
| prusaslicer | `filament`, `sla_material` | `config/PrusaSlicer` | source: PrusaSlicer 2.9.4 | Printers can hold the key of a printer in the network, and a print profile can hold a command, so both stay |
| qownnotes | Nine dark-mode and editor preferences in both directions | `config/PBE/QOwnNotes.conf` in the Flatpak and Fedora package | Upstream source and invented settings in the engine tests | Closed. The settings store can hold CalDAV credentials and machine state. The portable-mode INI, notes, shortcuts, custom schemes and language stay behind |
| rawtherapee | `profiles`, `camconst.json` | `config/RawTherapee` | read: all | `options` names folders and screen profiles |
| retroarch | `config`, `retroarch-core-options.cfg` | `config/retroarch` | run | Closed. `remaps` outside `config` has no place on Linux |
| rstudio | `rstudio-prefs.json`, `keybindings`, `snippets`, `templates`, `themes` | `config/rstudio` | read: all | The options can name programs, a start folder and a key file. `dictionaries`: see below |
| smplayer | `themes` | `config/smplayer` | read: all | SMPlayer makes `styles.ass` again from its options, and looks for `shortcuts` in the folder of the program. `hdpi.ini` is for one screen |
| starship | `starship.toml` | `~/.config` | read: all | |
| sublime-text | the options, the key map and the mouse map | `config/sublime-text/Packages/User` | read: all | Both maps have `(Linux)` in the name there |
| typora | `conf.user.json`, `themes` | `config/Typora` | read: `conf.user.json`. offered: `themes` | No page of the maker names the folder. A saved theme with the name of one of its own gives way to it at the first start |
| vagrant | `Vagrantfile`, `aliases` | `~/.vagrant.d` | read: all | The `Vagrantfile` is a program of the person, as a start script of Nushell is, and the page says so |
| wireshark | `cfilters`, `dfilters`, `dmacros`, `dfilter_buttons`, `colorfilters`, `disabled_protos`, `hosts`, `ethers`, `services`, `manuf` | `config/wireshark` | read: all | `vlans`: see below |
| yazi | `yazi.toml`, `keymap.toml`, `theme.toml` | `config/yazi` | read: all | `init.lua` stays: it loads plugins that a save does not hold, and Yazi does not start without them |
| zed | `keymap.json`, `themes`, `snippets` | `config/zed` | read: all | The options: single preferences. Those in groups, such as `terminal`, have no address in a module yet |
| zellij | `config.kdl`, `layouts`, `themes` | `~/.config/zellij` | read: all | |
| zettlr | `custom.css`, `dict` | `config/Zettlr` | read: all | |

## Needs a check

These can cross later. The last column says what is open.

| Module | Open question |
|---|---|
| ardour | The version is in the path. Which older folders does a new version take over? |
| audacity | Version 4.0.2 has another folder and no macros. Only version 3 reads what the module saves. Does a later version 4 read the macros of version 3? |
| avidemux | Linux has another folder name, and `config3` can name folders |
| beekeeper-studio | The app reads `user.config.ini` on Linux. But the module restores it with `merge-ini`, which keeps only the last line of a list such as `refresh[]` or `allow[]`. The entry has to keep the whole list first, on Windows too |
| biglybt | Do the column files name nothing but columns? |
| blender | The module names version 4.0 only, and a newer Blender asks before it takes older settings |
| cherrytree, `language-specs` | CherryTree gives the folder to its editor, which reads a file there only for a note with code in that language. No run has shown it |
| code-blocks | A hosted run ended at the question for a folder, and Code::Blocks reads the files of a template in `UserTemplates` only after the answer. `default.conf` can hold a login |
| duckstation | Is the package on Flathub still maintained, and which folder does it read? |
| freecad | Newer versions have a macro folder for each version |
| gimp, `brushes` | GIMP 3 takes the folder `config/GIMP/2.10` over at its first start only, and the hosted run of 25 December 2026 showed it: a file that comes later is not read. GIMP 2.10 brushes remain in the original save. The GIMP 3.2 mapping starts from a GIMP 3.2 capture |
| gimp, `scripts` | GIMP 3 leaves the scripts of older versions where they are. It needs its own folder in the module |
| gimp-3 | The [versioned mapping](../carry-versioned-settings-to-linux/design.md) brings brushes and palettes from the 3.2 profile. GIMP creates the target profile at first launch. Machine preferences, shortcuts, plug-in data and other configuration stay with the original profile |
| jdownloader | Which of the four files name a folder? |
| jellyfin-server | `branding.xml` alone could cross; the other two name programs and network devices |
| k9s, `plugins.yaml` | k9s reads the file only while it is connected to a cluster. No run has shown it |
| kicad | The version is in the path. A newer KiCad takes an older folder only with a file that holds windows, and leaves the key bindings and the library tables there |
| kodi | The Flatpak and the distribution package differ in more than the start of the path |
| logseq | The module names a folder that Logseq does not read, on Windows too. It has to be right there first |
| mgba, `qt.ini` | The single preferences of `config.ini` cross. The hotkeys stand in `qt.ini`, beside the controllers and the windows |
| mysql-workbench | Which options name a program or a folder? |
| netbeans | The version is in the path, and the import asks the person |
| okular | The options are in `okularpartrc`, beside the name of the person for notes. Single preferences could cross, but KConfig preferences wait until the Flatpak has made its file, and by the source of 26.12 Okular writes this file only after the person has changed something. A first start would not end the wait |
| openshot | Which options belong to the graphics card? |
| pidgin | `accels` and `smileys` could cross; the other two name accounts |
| podman-desktop | On Linux the file replaces the list of the whole system |
| ppsspp | Do the numbers of keys and controllers mean the same? |
| reaper | Do the numbers in `reaper-kb.ini` mean the same keys? |
| rstudio, `dictionaries` | RStudio looked into the folder, but did not read the list of words, also not after a wrong word in a comment |
| scribus | The Linux folders of swatches, palettes and scripts |
| snipaste | Its Linux folder and the form of its shortcuts |
| wireshark, `vlans` | Wireshark reads the file only when an option of the preferences is on, and the preferences stay |
| xnviewmp | `default.keys` and `default.bar` could cross, but a hosted run did not see the app read them. `bookmark.ini` names folders |

The rows that name a file or a folder are about a part of a planned module, so they are not in the count.

## Does not cross

| Module | Reason |
|---|---|
| 7zip, filebot, meshlab, putty, realvnc-viewer, tigervnc | Only registry settings |
| dbgate, mullvad-browser, parsec, redisinsight, spyder, vorta | No restore entry on Windows either |
| deluge | `console.conf` is for the console program, which the Linux package does not start, and it names a folder. `autoadd.conf` names folders |
| digikam | One file holds the options, the places of the database, window sizes and logins of the export tools. Its single preferences cross. Two groups stay: digiKam asks for the pictures and the database only while the group `Album Settings` is not there, and writes `Metadata Settings` anew at that first start ([main.cpp and firstrun](https://invent.kde.org/graphics/digikam/-/tree/v9.2.0/core)) |
| drawio-desktop | One file holds the options, the size of the window and a list of opened files |
| filezilla | The file holds positions of windows and columns |
| flameshot | One file holds everything. Its single preferences cross |
| freefilesync | Both files name folders of the old computer |
| frostwire | The file holds the state of one computer |
| git | The file can hold an identity, credential helpers and places of programs. Git writes a tab before a key and blanks around the equals sign, which the reader of INI files refuses, so no single preference crosses either |
| gradle, npm, pip | The files can hold the login of a package registry |
| losslesscut | One file holds the options, the place of the window, the output folders and the place of FFmpeg. Its single preferences cross |
| mailspring | The file holds the mail accounts |
| mediainfo | The programs for Windows and Linux have different settings. By the source of 26.12 the one for Windows writes `Name = value` in `MediaInfo.cfg`, and own sheets and views as files. The one of the Flatpak writes `name=value` in `MediaArea.net/MediaInfo.conf`, with other names, and own sheets and views as numbered lists in that file. The `mediainfo-gui` package of Fedora is a third program with a file of its own. A few options mean the same in the first two: the tool bar, the menu, the view at the start, and whether opened files close first. They could cross as single values when Endstate reads an INI file with a space before the equals sign, which it refuses today |
| minikube | The file names the virtual machines of Windows |
| moonlight | Windows keeps the options in the registry, beside the private key and the paired hosts. Its single preferences cross |
| mkvtoolnix | One file holds the options, the sizes of the window parts, the last output folders and programs. Its single preferences cross |
| obs-studio | Profiles: `basic.ini` holds the tokens of a sign-in ([OAuth.cpp](https://github.com/obsproject/obs-studio/blob/33.0.3/frontend/oauth/OAuth.cpp)) and `service.json` the stream key, and the person names the folder. Scenes: the sources have other types on Linux, such as `wasapi_output_capture` and `pulse_output_capture` ([OBSApp.cpp](https://github.com/obsproject/obs-studio/blob/33.0.3/frontend/OBSApp.cpp)), and hold addresses, devices and places. The single preferences of `user.ini` cross |
| obsidian | The file lists the vaults by path. The settings are in the vault and move with it |
| openrgb | The profiles name the devices of the computer |
| pgadmin | The file holds the window and the port |
| plex | The file holds the login of the server |
| rustup-cargo | The file names the Windows toolchain |
| sunshine | The files name the graphics card and programs |
| transmission | The file can hold the password of the remote control, so no save holds it. Its single preferences cross |
| unity-hub | The files name the editors on the computer |
| veracrypt | The options are about drive letters and the Windows driver |
| vlc | `vlcrc` holds options, places, devices, addresses and logins in one file. VLC writes a comment behind the name of each group (`[core] # core program`), which the reader of INI files refuses, so only the preferences of `vlc-qt-interface` cross |
| winrar | The themes are for the Windows program. Linux has only the command line |
| yt-dlp | The file is a list of options for the command line. It can hold a login, cookies and places, and no format of the engine reads single options from it |
| zoxide | The file is a list of folders of the old computer |
| zotero | The profile folder has a random name |
| poetry, ripgrep | Version 3 modules with a declaration for each system |
| android-studio, clion, datagrip, goland, intellij-idea, phpstorm, pycharm, pycharm-professional, rider, rubymine, rustrover, webstorm, owncloud | Config sets of version 2. A change of its own |

## Apps on both systems without a Linux package in the module

Some modules save files on Windows and name no package for Linux, so the app itself
does not come over. The package comes first, then the question of its files. Examples
are aseprite, claws-mail, lmms, renoise, tabby, wezterm and windsurf.
