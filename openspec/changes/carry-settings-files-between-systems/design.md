# Design

"The save" is what `capture` writes. "The host" is the computer that opens it.
"Crosses" means: an `across` entry names the file, and the file is restored on
the host. That is on a host with another system, and also from one Linux computer
to another: a file has one way there, whatever system the save is from (part 9). "Stays" means: the file is not written, and the answer names it.

## 1. What exists, and its gap

| What exists | What it does | Gap |
|---|---|---|
| `mappings` of a version 3 module | Joins a config set of one system with one of another | Needs a full second declaration, and a list of fingerprints of each source. Two modules have both systems. A save of a version 1 module has no fingerprint |
| `platforms.linux.restore` | Gives the Linux entries for a save that names no source system | Eight modules have it. A save that names its system never gets there, and nothing is saved on Linux |
| `portableSettings` | Carries single values, with a rule for the copy of the app | One declaration for each value. A theme or a key map is no value |
| `portable.place` | Decides which copy of an app a preference belongs to | Knows only files in a configuration directory |

The closest option is `platforms.linux.restore`. It has the right form of a place, and
no link to the Windows file that it stands for. `across` adds this link.

The restore lanes, the rows, the backup and the undo work for whole files already.
The gap is the step before them: which file of the save belongs to which place of the
host.

## 2. The declaration

The entry in `capture.files` gets the field `across`:

```jsonc
{
  "source": "%APPDATA%\\Sublime Text\\Packages\\User\\Default (Windows).sublime-keymap",
  "dest": "apps/sublime-text/Default (Windows).sublime-keymap",
  "optional": true,
  "across": { "linux": "~/.var/app/com.sublimehq.SublimeText/config/sublime-text/Packages/User/Default (Linux).sublime-keymap" }
}
```

`linux` is the place of this file or folder in the copy of the app that the module
installs there. The field has no other key. macOS gets one when a module needs it.

Everything else comes from what the module says already: the name in the save, the
type of the restore (copy or merge), `optional`, `backup`, `includeGlobs`,
`excludeGlobs` and `secrets`. So an author adds one line for each file, and no second
list of capture and restore entries.

**Why the place is written and not derived.** The obvious rule puts
`%APPDATA%\<name>` at `~/.config/<name>`. It gives the wrong place for many modules,
because Linux has another name, another letter case, or the data directory. Yazi, Godot,
Krita and Sublime Text are examples. A wrong place shows no error: the app starts with
its defaults. One line that a reviewer can compare with the source costs less.

**Why each file.** A mark on the whole module would also carry a file that somebody
adds later, before anybody reviewed it.

**Which copy.** The place is the one that the module's own package reads. For a
Flatpak that is a path below `~/.var/app/<app>/`. `portable.place` gives the place
of a distribution package or a Nix package from it, as it does for preferences.
It learns two more pairs, and preferences get them too:

| In the Flatpak | In every other copy |
|---|---|
| `~/.var/app/<app>/config/x` | `${xdg.config}/x` (exists) |
| `~/.var/app/<app>/data/x` | `${xdg.data}/x` (new) |
| `~/.var/app/<app>/.x` | `~/.x` (new) |

**`XDG_CONFIG_HOME`.** Preferences follow it already. A file follows it too, by the same
function. So the module of an app that is no Flatpak writes `${xdg.config}/bat` and
not `~/.config/bat`. A path that starts with `~` is for an app that does not ask for
`XDG_CONFIG_HOME`, by its source. Starship, Joplin and the libraries of OpenSCAD are
examples. A single preference has the same two spellings: `.config/x` follows
`XDG_CONFIG_HOME`, and `~/.config/x` does not. A test over the catalogue lists the few modules
whose place may start with `~/.config/` or `~/.local/share/`, each with its reason, and
refuses a module whose files and preferences differ in this.

**Validation refuses `across`:**

- outside a module of version 1, and on a registry value
- on an entry without exactly one restore entry for the same file in the save
- on a file that `secrets.files` names
- on a file that a single preference uses, unless each preference of that file has the
  same two places (part 8)
- on a Flatpak place outside the folder of the app that the module installs
- beside an entry in `platforms.<os>.restore` for the same file
- in a module without an install for Linux, because the installed app is what reads the place
- in a module that sets `portableSettingsRequireAppClosed` and names no process for a
  system. Today only a module with preferences gets this check

## 3. Which files qualify

A reviewer answers these questions. Each needs a yes, or it does not apply.

1. **Proven at this place.** The maker's source, of the version that the module installs
   on Linux, shows that the app reads this file there and in this form, also after the
   step from an older version. The module's notes hold the link and the run.
2. **No new login.** The file holds no login that the save would not hold for the same
   system already. A login that a person types into a settings file is saved today, and
   `docs/what-a-save-holds.md` says so for each such file. That does not change.
3. **No state of the computer.** The file does not hold positions of windows, screens,
   sound devices, controllers, drivers, or a list of opened files or folders. A file
   that names a tool or a folder among its options qualifies (part 5).
4. **Both line endings.** The reader takes a file with the line endings of Windows. Vim
   script does not qualify: its documentation says that such a file can fail on Linux.
   A script that must have the right to execute does not qualify, because no save holds
   that right, also none from Linux: a save writes its files without it.
5. **Closed, when the app writes the file at its end.** The module then sets
   `portableSettingsRequireAppClosed`, with a process name for each system.
6. **No version in the path.** An app that keeps a folder for each version needs a run
   that shows what a newer version takes from an older folder.

A module can answer yes for some of its files. The others stay, and the notes say why.

**The first start.** An app whose first start replaces files does not enter a slice. An
invented name cannot show this, because an app replaces only files that it makes itself.
So the run starts the app once in an empty home and lists the files that the app makes at
the declared places. When there is none, the first start replaces nothing. When there are
some, one of two things has to show that the app keeps a file that is there: a run with
files of exactly these names before the first start, or the maker's source. LibreOffice
replaces such files. The engine knows the sign of its first start, so its files wait for that
start and then come (`modules.md`).

**What the run is.** It installs the app as the module does, puts an invented file at
the declared place, starts the app and ends it. It does this twice: with the file there
before the first start, and with the file put there after it.

- It watches the file from outside. The app has to open the file and read it, and the file
  has to hold its values after the end. This works for every app, also for one that
  writes nothing back.
- Where the app can answer, the run asks for the effect too. The answer is the title of a
  window, a key that ends the app, a line of its log, or a reply to a question.
- bat reads its own themes and syntaxes only after `bat cache --build`, by its
  documentation. The run does this step first. The engine runs no command of an app, so
  `platforms.linux.note` of bat and `docs/what-a-save-holds.md` name the step.
- An app reads some files only when a person chooses them, such as a preset. Such a file is
  "offered". For it, the maker's source has to show two things: the app makes its list
  from this folder, and it reads what the person chooses.
- One file can stand for its folder when the source reads all files of the folder in the
  same way.

A file that merely lies at its place proves nothing. Two examples from the makers'
sources show why:

- KiCad offers an older folder only when `kicad_common.json` is in it. That file holds
  windows and stays. So the person sees no folder.
- GIMP 3 takes `brushes` from version 2.10 and leaves `scripts` there.

## 4. Which file of a save belongs to which entry

Every save since 2.35 names its source system, and its restore entries hold the
module, the place in the save and the target. An update does not mix two systems:
`capture --update` refuses a save that names another system. Only a save from before 2.35,
which names no system, can be from Windows and get an update on Linux. That update keeps its
entries and writes `linux`. So the system of a file follows from its entry: a Windows path or a
registry key is from Windows, and every other entry is from the system that the save names. The
update itself needs no change, because each entry keeps its own target.

The host takes a declared file from a saved entry when all of this holds:

- `fromModule` is the module.
- The type of the entry is that of the declared entry.
- The target of the saved entry is exactly the declared place on the source system.
- The source of the saved entry stays in the save. `restore.LocalSource` accepts it,
  `restore.SourceLeadsTo` gives nothing, and the path lies in the folder that the
  save keeps for this module.

Without all four there is no proof, and the file stays. The target on the host always
comes from the host's catalogue. So a save never decides a path on the host, neither
where a file goes nor where it comes from.

**Which files of a folder.** A file crosses only when a new save would hold it by the rules
of its module today: `includeGlobs`, `excludeGlobs`, `secrets` and the `exclude` of the
`restore` entry. The entry for the host has the list of these files, so the plan, the run,
`verify` and the reason give one answer. The restore copies only what the list names. What
stays has the reason `not_saved`: a new save does not bring it either.

**The reason of a file that stays.** It is `save_again` when a new save on the old
computer would bring something. Two things show that:

- A declared place of the module is the target of the saved entry or lies below it.
- The save has a file at that place, and the module of today would save it. The engine
  looks for its name in the folder that the save keeps for this module, and nowhere
  else. A folder without such a file does not count.

In every other case it is `no_place_on_this_system`. That is a file without a declared
place, a registry setting, a config set, an entry that no module has, and the second file
for one place. It is also an older folder that has no file at a declared place: Godot
makes some folders and leaves them empty, and a folder of Emacs can hold only `init.el`.

A file in the folder of a module that no entry reads has this reason too, such as the list
of the extensions of an editor.

Four more reasons name a gap that is no decision:

- `not_compared`: the catalogue cannot be read, so the engine knows no declared place.
- `for_another_system`: a setup that names no source system has a restore entry that no
  module has and that can run only on another system. That is a registry type, or a path
  with `%NAME%`.
- `in_earlier_save`: an entry from Windows in a save that was last made on another system,
  opened on Windows. The earlier save from Windows has it.
- `several_places_on_this_system`: a file of a save from Linux for which the module names more
  than one place on Windows (part 9). The person can copy it to the right one.

**Older saves.** 2.35.0 to 2.38.1 save the whole folder of some apps, and the
restore cannot leave out a file type. Such a folder can hold a file with a login that
today's module leaves out. Its target is not a declared place, so it stays. Its reason
follows the rule above.

**Two entries with one place.** An app can read two places on Windows and one on Linux.
The first entry in the module that has a file in the save wins, and the other
stays. An entry of Linux itself for this place goes before both. The author puts the place first that the app reads first.

**What this does not protect against.** Some files that cross run code, such as a
file of Emacs or a PowerShell profile. A save from a stranger can hold such a
file. This change gives a stranger nothing new: a save for the same system, or one that
names no system, already writes such files. The same advice holds, to open only a save
that one trusts.

## 5. A file that names a place of the old computer

A configuration for Lazygit or Yazi can hold one line with `C:\Tools\` and be right
in every other line. Three ways were possible:

| Way | For the person | Verdict |
|---|---|---|
| Leave the file out and name it | Loses a hundred good lines for one bad one | No |
| **Bring it unchanged and name it** | One known thing to repair, the rest works | **The rule** |
| Translate the path | Looks right and is often wrong: the tool is elsewhere or not there. The way back does not give the first file | No |

The file comes byte for byte. One warning `file_names_other_system` for each app gives the
number of such files, and names the first line that starts such a program,
or else the first one that has such a place. The text of the line is not in the
answer, because it can be private.

The same rule holds for a terminal, whose window does not open when its shell is not there:
the file comes, and the warning says that the app may not start, or what the line runs may
not work, until the person changes the line. A correct file for several systems names `powershell.exe` in the part for
Windows. So that part gives no warning, neither for a place nor for a program. In JSON the names above
a value say for which system it is, and not the line, because a whole file can be one line. In
other files it is a line that names Windows, the lines that are further in below it, and a
section or list item that names Windows as its system. A comment says nothing about the line.

What counts as a place of the other system, in a text file of at most 1 MiB:

| The save comes from | These count |
|---|---|
| Windows | a drive letter with a path, a network share, `%NAME%\`, and a program of Windows that is not on this system: a value that ends in `.exe` or is `powershell`, `pwsh`, `cmd` or `wsl`, with or without a path |
| Linux | a path below `/home`, `/usr`, `/etc`, `/opt`, `/var`, `/bin`, `/nix`, `/mnt`, `/media`, `/run` or `/tmp`, and a shell of Linux that is not on this system: `sh`, `bash`, `dash`, `zsh`, `fish`, `ksh`, `tcsh` or `csh`, with or without a path |

**Between two computers with Linux** most of these places are right, so only what the new
computer lacks counts:

- a path below `/home/<another name>`, `/mnt`, `/media` or `/run/media` at which Endstate finds nothing;
- a shell of the table, PowerShell or Nushell by its name alone, when this computer has no such
  program and the run does not bring it;
- a program that a setting starts by a path, when Endstate does not find it at exactly that path.
  This is a shell by any path, and every program in a `bin` or `sbin` folder.

**A path is looked up, and its last name decides nothing.** When a file starts
`/usr/local/bin/fish`, a `fish` in `/usr/bin` does not help, so the file is named. This holds
between all systems. A link that leads nowhere is nothing. `~`, `$HOME`, `${HOME}` and
`${env:HOME}` stand for the home folder. A path that starts in another way, such as `./fish` or
`$TOOLS/fish`, leads to no place that Endstate knows, so the file is named too.

A preview looks before the run. So a program also counts as there when the run installs it with Nix and the
path is the one in Endstate's own Nix profile, where it lands. After a live run only the path itself counts.

The parts of a file for Linux count here, because this computer reads them, and the parts for
Windows and macOS do not. The message names "the old computer" and says what Endstate does not find. So it is
also true of a path at which nobody can look, such as one on a network drive that does not answer
or in the closed home folder of another person.

**The save of this computer is no exception.** The ID of the computer comes along when somebody
copies a home folder, so it does not prove that the save is from here. The cost: a save that is
opened on the computer that made it also gives the warning while a drive is not mounted or does not answer. It is one
sentence for each app, and it does not change the outcome.

`plan --target linux` looks at no computer, so it follows the table
above for such a save, and says of a shell that the new computer may not have it.

On the way to another system, the part of a file for the system that the save comes from gives no warning: the part for Windows
in a file from Windows, and the part for Linux in a file from Linux, such as
`terminal.integrated.profiles.linux` of VS Code. The first line of a script (`#!`) gives none
either, because no app of Windows reads a path there.

A place in a comment counts as well. That costs the reader one sentence. A program in a
comment does not count, because the sentence about it is a stronger one: the documentation
in a default file often names a shell.

The name of a shell is also the name of its language, and a setting can compare the name of
a program or show it. So a program counts only in a setting that runs its value, which the
last word of its name says. A missed line costs one search for the person, and a false alarm
makes the next warning worth less, so the rule prefers the first. These are missed:

- a setting with another kind of name, for example `shell-file-name` of Emacs or a clipboard
  provider of Neovim, and `args` where they hold the program;
- every item of a list after the first, and a program that is an argument of another one;
- a call in a script, for example `Start-Process one.exe`;
- a line that names Windows for another reason, for example a title on the same line, and
  the part of a script for "not Windows";
- the second program, because a warning names one line of an app;
- a program of Linux that is no shell and has no path, because its name does not say that only Linux has
  it, or that it is a program;
- PowerShell and Nushell in a file from Linux on Windows, because both systems can have them;
- a place in the home folder that is written as `~/…` or `$HOME/…`, or as `/home/<name>/…` with the name
  of the home folder here, because every computer has a home folder. What lies there can still be
  missing. A program that a setting starts by such a path is not missed;
- between two computers with Linux, a program by a path in another folder than `bin` or `sbin`, such as
  `/opt/tool/tool`. The same setting can name a folder, and then nothing starts;
- a path below another first folder of Linux, such as `/srv` or `/root`, and a first line of a
  script that names an interpreter which Windows does not have.

A font that is not there gives no warning. Endstate cannot know the fonts of an app
that is not installed yet, and an app takes another font.

## 6. Bytes, names and links

- **Bytes.** The engine changes none. This gives back the same file after a way there
  and back.
- **Names on the way to Linux.** Linux stores every name that Windows stores, up to 255
  bytes in UTF-8. Windows allows 255 characters, which can be more bytes. A save with a
  longer name does not open on Linux, and the error says to give the file a shorter name
  and to save again. `plan --target linux` names the file with the reason `save_again`. A
  configuration can name a theme in other letter case than the file has. Linux then does
  not find the theme, and the engine does not look for that.
- **Names on the way to Windows.** An extraction on Windows stops at a name that
  Windows cannot store, and the save does not open. So a save on Linux leaves out
  such a file, and the second of two names that differ only in case, and
  names both. This holds for the entries of this change. Leaving them out at the save
  and not at the opening also protects a person with an older engine on Windows.
- **Links.** As today: a save holds the file that a link leads to, by the rules of a
  save. A restore does not write through a link that it refuses today.

## 7. The state of the host

One table for one file. The checks run in this order, and the first that holds gives
the answer.

| State | Preview and `plan` | Result | Undo |
|---|---|---|---|
| The module names no place for the host | in `staying[]` | the same | nothing to undo |
| No proof (part 4) | in `staying[]` | the same | nothing |
| The person left out the app or its settings | no row, or `restore_filtered` | the same | nothing |
| Another app replaces the app on the host | `target_not_detected` | the same | nothing |
| The app is not on the host after the install step | the place in the copy that the run installs | `target_not_detected` | nothing |
| The app runs, and the module needs it closed | `app_running` | `app_running`, nothing written | nothing |
| The module needs the app closed, and nobody can read the list of running apps | `process_observation_failed` | the same, nothing written | nothing |
| The app has to start first: LibreOffice shows no sign of its first start, or the app still has to take an older settings file over | `first_start_needed`. For LibreOffice only the preview has it, because `plan` does not look for the sign | `first_start_needed`, nothing written | nothing |
| The Flatpak and another copy are there. This only chooses the place, so a row below also applies | the file of the Flatpak; `two_copies_installed` | the same | the file that was written |
| The file is not there | the row of a new file | the folder and the file are made | removes the file, as today; an empty folder can stay |
| The host has a file there | the row of a changed file | backup, then copy, or merge where the module merges today | gives the old file back |
| The host has the same bytes | already up to date | the same | nothing |

This table counts for every file that an `across` entry names. On Linux it counts for a save
from Linux as for one from Windows: the same checks, the same place, the same reasons. Before
this change no save from Linux had such a file, so there was no behaviour to keep. What goes
from Windows to Windows stays as it was, and so do the files of a module that describes Linux
itself.

**Another version of the app.** The engine compares no versions for a whole file. An
app ignores or reports a key that it does not know, as after an update.
`portableSettingsSince` counts for single preferences only, so a module with this field
has no crossing files today.

The brushes of GIMP 2.10 do not cross here: GIMP 3 takes an older folder over only at its first
start. The settings of GIMP 3.2 go through `carry-versioned-settings-to-linux`.

## 8. Single preferences and whole files of one app

One file has one writer. Most files with single preferences also hold windows, screens or
a login. Such a file does not cross, and its preferences do. The `settings.json` of VS Code,
VSCodium and Cursor is different. It holds what a person typed, and the sync of
VS Code carries it whole between systems. So the rule for these three is **the file or
its preferences, never both**:

| The save holds | What runs |
|---|---|
| a proven `settings.json` | the file. The preferences of that file give no row |
| no `settings.json`, or one without proof | the preferences, as today |

The save alone decides this, before the host is looked at. When the file then does not
come, for example because the app is not there, its preferences do not step in. So there
is one writer, one row and one undo record. The nine preferences lose nothing, because
the save read them from the same file.

What the sync of VS Code leaves out are settings with the scope `machine` or
`machine-overridable`, such as the path of Git. Endstate cannot see a scope: it stands
in the code of VS Code and in the manifest of each extension. The warning of part 5
names such a path when it is one of the other system.

`keybindings.json` crosses too. The sync of VS Code keeps it apart for each system by
default. VS Code reads the same names of keys on Windows and Linux, and the way back
gives the first file again. Only a Mac has other keys.

Zed stays as planned: its settings file is in `secrets.files`, so its preferences run and
its key map, themes and snippets cross.

## 9. A save on Linux, and the way back

On Linux, the catalogue gives a version 1 module with exactly its `across` entries for
Linux: capture from that place, restore to it, the same name in the save. A module
without the field stays out, as today.

- **Which app.** A module belongs to an app when it names the package of the app, the
  same question as for preferences. Settings of a program from another source
  stay out.
- **Which copy.** One copy of an app, for its preferences and its files together. Each copy has the
  files of its first start, and the one in use has more. So the copy with more settings files
  goes first: the files of its preferences and the files that a save takes at its `across` places,
  each counted once. A folder counts by the files in it, so an empty one is nothing, and the count
  stops at a few thousand. When both have as many, the copy whose newest settings file is newer goes
  first, and then the Flatpak. A file counts for nothing when this version of the app does not
  read it, or when the app still has to take it over from an older one. `portable.place` gives
  the places of the copy. One `two_copies_installed` names the copy whose settings the save has. It
  says that those of the other one stay behind, or that only one copy has settings. The next step
  is to remove the copy that the person does not use, and to save again.
- **What a save does not have.** A module can name a place on Linux for some of its settings, or for
  none. Endstate cannot save the others on Linux, and does not guess their places. So the answer of the
  save has one warning `settings_files_in_part`. It names the apps of which the save has no settings,
  and those of which it has only a part. Files, registry settings, config sets and preferences count
  alike. An app with a place for all of them is not named, and neither is one whose module carries
  nothing anywhere. When two modules describe one app, the one that saves it here answers for both.
- **Which apps that warning can name.** It goes by every package on Linux that the catalogue knows for
  the app of a module. These are the package that the module installs, with its names at the
  distributions, and the packages of the entry in `catalog/packages` that names the module. The third
  kind is the install of an alternative with the name of the app, such as the Flatpak of Claws Mail. The
  last two serve answers only, so no install and no restore changes. Some apps stay unknown: a
  distribution package that none of these three lists has, a snap, an AppImage, and an app without a
  module. So the warning and the documentation say that the list can lack an app. When the list is empty,
  no warning comes, also when such an app is there.
- **The same names when the save opens.** The person who opens a save did not always make it. So `plan`,
  `plan --target`, `apply`, `rebuild` and `restore` of a save from Linux name each such app again, on each
  system. The rule: each app that a capture on Linux names as without its settings, or with only a part, is
  named again from the save alone. The reason does not count: no place on Linux, no known copy, a second
  copy, or a file that could not be read. With `--only`, the warning names only what this option takes.
  `verify` has no such warning, because it checks what the save has.
- **The list in the save.** The capture writes the module IDs that its warnings name into `missingSettings`.
  `all` has those of which the save has nothing, and `some` those of which it has a part. Opening reads this
  list, and each command that adds an app to the save later writes its name into it. So the two answers
  cannot differ, also for a kept and a refreshed save. Two limits remain. An app that
  `saves keep` takes over is named also when only the person's own choice left out its settings: one name too
  many, and no loss. Without a readable catalogue the writer adds no name for a new app, and a later refresh
  does not add it. An empty list says that the capture named no app. To
  ask at opening which apps have nothing in the save would also name the apps that nobody configured.
  - *What it holds.* Only IDs of modules: no path and no name of a person. So `--share` and `--portable` keep
    it. An answer shows only the name that the catalogue has for an ID. It ignores an ID that the catalogue
    does not have, so a changed save can only make Endstate name an app of the catalogue.
  - *What it does not hold.* Settings that `--share` leaves out on purpose, and a login that the capture took
    out of a file. A save from Windows or macOS has no such list.
  - *An update.* An update judges each app that is on this computer anew. It keeps the earlier name of an app
    that it cannot judge: one that `--only` does not choose, or one from a save of another computer. Without
    `--only`, and on the same computer, it keeps the name only while the save has the app.
  - *An app that comes later.* `saves keep` takes the names from the save before, for the apps and the
    packages that it takes over from there. `saves refresh`, the daily run and `install-updates` ask the
    catalogue, for the new apps alone. An app of which the save has a package already gets no new name,
    because the person can have left out its settings. A new app of which Endstate can save all settings gets
    none either: no capture has looked for them yet.
  - *A save without the list.* An older Endstate made it, or `capture --sanitize`, or one of the files that it
    includes has none. Then the catalogue decides, from the apps and the packages of the save. Settings in the
    save count as a part: files, config sets, preferences, and the Home Manager part. A Home Manager
    configuration that the person wrote can have settings of every program that the registry lists, so the
    save counts as having a part for each of these. This way misses an app that the capture named only
    because no known copy reads its settings.
  - *An older Endstate* ignores the field and opens the save as before.
  - *A limit.* An app that the person takes out of the save later is still named, because the list stays.
- **Settings that no known copy reads.** A copy that Endstate knows can be there unused, beside the one
  in use: the package of the vendor, a snap, an AppImage or a program from cargo. So a known copy ends
  no search. For each module with a place on Linux, a save looks at every place where a copy can have
  its settings: in the folder of the Flatpak, in the folders of the person, and at the same path in the
  own folder of each Flatpak and each snap below the home folder. It goes by these folders and by no
  ID, because no list has every Flatpak and every snap of an app. Then it takes off each file that an
  installed copy known to Endstate reads, or still has to take over. One warning
  `setting_owner_unavailable` without a `moduleId` names the apps of the rest. It says what the search
  shows: these settings are not in the save, and no installed copy that Endstate knows reads them.
- **The reason for one app.** An app of which Endstate cannot tell the copy has a warning with its
  `moduleId`. It says that the source is not known, or that the copy in use is not known because a list
  did not come. An app whose settings the person named in `--only` without the app has one too. It says
  that no app of the save is a known copy, and not that the computer has none. The search names none of
  these apps again.
- **What the search costs, and what it misses.** The folder of an app that is gone is named at every
  save, until the person removes it. A folder that the person chose for a program, such as one beside an
  AppImage, is not found. The search reads the `across` places and the preferences of a module. A module of
  version 3, such as the one of GIMP 3, has its places in its own search for instances instead. So this
  search does not look for the files of such a module, and a capture does not name the snap of GIMP 3.
- **Logins.** The rules of a save hold. A path in `secrets.files` or a pattern below a
  declared folder counts at the same place below its Linux folder.
- **The target in the save** is the declared place, whatever copy was read. So a save
  from a distribution package restores into a Flatpak, and the proof in part 4 has one
  text to compare.
- **`${xdg.config}` in the save** is written as `~/.config`, and `${xdg.data}` as
  `~/.local/share`. An older engine does not know the short forms and would write to
  `/bat/config`. On Linux, an older engine runs the entries of such a save as its own. For
  most of these modules it does look for the copy of the app that is there. It does not look whether
  the app runs or has to start first, and it does not follow a moved `XDG_CONFIG_HOME`. For a declared file, both spellings are one place. The host puts the
  declared place in before anything else reads the entry. So the proof, the owner of the
  row and the write see one text, and `XDG_CONFIG_HOME` holds.
- **Two places on Windows for one on Linux.** The save uses the first entry, by the place on
  Linux alone. On the way to Windows such a file stays in the save, with the reason
  `several_places_on_this_system`, and its `message` says that Endstate does not know which of the
  folders the app uses there, and to copy it. That gives the outcome `partial`. The place that the app reads first is the right one to read from
  and the wrong one to write to: an app reads an old folder first only when it is there, and
  uses another one by default. A file in the old folder would then change what the app reads.
  The engine finds these files in the catalogue, by the count of their places.
- **One way.** On Linux, a file of a save from Linux takes the steps of a file from Windows:
  the proof of part 4 with Linux as the source system, the files that a save of today would
  hold, the table of part 7, and the warning of part 5 for what this computer lacks.
- **A package of PackageKit.** The module names it once for all distributions. The engine
  asks for the name on this distribution, at the save and at the restore.
- **Own entries.** A person can have an entry of their own for a file that a module now
  covers. The rule for this case exists (`keep_beside.go`) and compares the places.

**Windows, then Linux, then Windows.** The save on Linux holds the bytes that came, so
the first files come back, apart from those of lazygit and Dolphin, which stay in the save. A merged file has the same values. What stayed on Windows is
only in the first save, which nothing changes: `capture --update` refuses a
save that names another system. It keeps entries from Windows only of an older save that names no system. Opened on the first computer, the second save touches no file
that it does not name.

**Known limit: a save and a restore choose the copy by different rules.** With the Flatpak and a
package there, a save takes the copy with more settings files, and a restore writes to the Flatpak. So a
save of the settings of the package goes to the Flatpak, also on the computer of the save. The
restore backs up what it replaces, and `two_copies_installed` says where it writes.

## 10. What the answers say

| Where | What |
|---|---|
| `plan`, preview, `apply`, `rebuild` | A crossing file has the row in `restoreEntries` that a file from the same system has, with its `module`. The filter, `--only` and the events work unchanged |
| `staying[]` in `plan`, preview, `apply` and `rebuild` | New. One item for each saved file, registry setting and config set that is not written because of part 4 or the module: `moduleId`, `path` (its name in the save), `reason` and `message` |
| | One of the reasons of part 4. An entry that no module has gives an item without `moduleId`. With `--only` or a filter, the list has only what these name |
| | `message` is one sentence for the person. For `save_again` it says to make a new save on the old computer with the present version of Endstate. It stands here because `config_not_carried` does not name a module of which a preference comes |
| `config_not_carried` | Nothing of this module comes, no file and no preference. It names the module, as today. A second form without names is for checks and the Home Manager configuration. Neither form lowers the outcome |
| `plan --target`, `modules[].files` | `restored` when all files of the module cross, `stays` when none does |
| | New: `partly`, with `modules[].staying[]` in the same form |
| `file_names_other_system` | New warning, part 5: `moduleId`, `files`, `path`, `line` |
| `settings_files_in_part` | New warning, part 9: one for all apps, without a `moduleId`. It names in its message those without settings in the save, and those with only a part. `capture` on Linux gives it for what Endstate cannot save there. `plan`, `plan --target`, `apply`, `rebuild` and `restore` of a save from Linux give it for each app that the capture named, for any reason. It does not change the outcome, because the save does not hold these settings |
| `setting_owner_unavailable` | A new form in `capture`, part 9: one for all apps with settings that no copy known to Endstate reads, without a `moduleId` |
| `missingSettings` | New field of a save from Linux, part 9: the modules that the answer of the capture names as without their settings (`all`) or with a part (`some`), and those of the apps that a command adds later |
| Undo | `revert` for files, as today. The record holds the place that was written |

A desktop app reads `config_not_carried` as "these settings do not come" and leaves the
module out. So that warning must not name a module of which a part comes.

`plan --target` reads the files for part 5 from the save and unpacks nothing.

**The outcome.** The rule: `partial` says that something of the save did not come, and
that the person can still bring it. What stays by decision never gives it. Today every
save from another system with one settings file ends as `partial`, and nothing that the
person does changes that. The last column names the only thing that the outcome reads for
the row.

| What happened | Outcome | Read from |
|---|---|---|
| Some files of a module, or everything of it, have no place on the host | `complete` | `staying[].reason` is `no_place_on_this_system`, which never counts |
| A folder has files that a new save leaves out | `complete` | `staying[].reason` is `not_saved`, which never counts |
| A new save would bring files, and nothing of the module comes | `partial` | `staying[].reason` is `save_again` |
| A new save would bring files, and a preference or another file of the module comes. This is the usual case of Krita in an older save | `partial` | the same |
| A new save would bring files, but the person left restore off | `complete` | the switch of the run. Without it, no `staying[].reason` counts |
| The same, but the person left out the app or its settings | `complete` | the choices of the run, as for a config set today. `--only` and a filter leave the item out of the list |
| The app of a crossing file runs, has to start first or is not there, or nobody can read whether it runs | `partial` | `configResolutions[].reason` of its module: `app_running`, `first_start_needed`, `target_not_detected` or `process_observation_failed`. In a preview, `target_not_detected` does not count for an app that the run would install, as today |
| A preference waits or finds no app | `partial`, as today | `settings[].status` and `settings[].reason` |
| A crossing file is written, or is the same already | `complete` | `configResolutions[].status` |
| A file names a place of the other system, or two copies are there | unchanged: the file is there | nothing. `file_names_other_system` and `two_copies_installed` are not among the codes that count |
| Registry settings, config sets and own entries of a save from another system | `complete` | `staying[].reason` is `no_place_on_this_system` |
| Checks and Home Manager configuration that do not come | `complete` | nothing. `config_not_carried` without names says it, and does not count |
| A setup without a source system has an own entry that can run only on another system | `partial`: somebody wrote it for this computer and can correct it | `staying[].reason` is `for_another_system` |
| The catalogue cannot be read | `partial`: nothing was compared | `staying[].reason` is `not_compared` |
| A save that was last made on another system has an entry from Windows, and it is opened on Windows | `partial`: the earlier save from Windows brings it | `staying[].reason` is `in_earlier_save` |
| A file of a save from Linux has more than one place on Windows | `partial`: the person can copy it | `staying[].reason` is `several_places_on_this_system` |
| A write fails, or an app is not installed | `partial`, as today | `summary.failed`, `actions[].status`, and `failed` in `settings[].status` or `configResolutions[].status` |

A setup that names no source system follows the same rows for its modules and its checks.
In a dry run, `preview` stands for `complete`. `rebuild` takes the outcome of `apply`.
`plan`, `plan --target`, `verify` and `restore` have no outcome and give the same names.

For a save that names another system, `restore` writes no file, as today. It looks at no
app, so it cannot know the copy. Today it says nothing about that. It gets
`config_not_carried`, with the advice to use `apply`. The same holds on Linux for the files of
part 9 in a save from Linux: their place depends on the copy of the app, too. `restore` still
writes every other entry of such a save.

## 11. What stays out on purpose

- **Registry settings.** They have no counterpart on Linux. The way for one of them is
  a single preference.
- **Config sets of version 2**: eleven JetBrains IDEs, Android Studio and
  ownCloud. The files are the same, but the folder has the version of the installed
  IDE in its name. It needs a search on Linux as on Windows, and a change of its own.
- **Modules of version 3.** They have a declaration for each system, and `mappings`.
- **Home Manager configuration.** It belongs to one system.
- **Profiles with a random folder name**: Firefox, Thunderbird, Zotero.
- **Files that only the maker's sync or the document carries**, such as the settings
  in an Obsidian vault.
- **Whole folders of the saves up to 2.38.1**, and any change to a file on its way, such
  as other line endings. Both can come later without a change to the field.
- **macOS**, until a run on a Mac has shown one module.
- **More files for Linux alone.** A file that an app keeps on Linux and that has no place on
  Windows, or none that the catalogue knows, such as the options of an app beside its key map.
  A save on Linux does not hold it and says so. Naming more places is a later change.

## 12. In the code

1. `CaptureFile.Across`, and its validation.
2. `portable.place` with the two new pairs, for a file and for a folder. The place of a
   file learns `${xdg.config}` and `${xdg.data}`.
3. `HostRestores` gives the `across` entries too. See below.
4. `projectTransfer` keeps the saved entries in a field that no command runs.
5. `projectConfig` has the catalogue. It turns the proven entries into entries for the
   host with the declared place, names the rest in `staying[]`, and drops the
   preferences of a file that crosses. It asks nothing about the apps of the
   host, because the placement of the apps runs later.
6. `placeFiles` runs after the placement of the apps. Today it looks only at modules that
   install a Flatpak. For a crossing file it looks at each module: whether the app of the
   module is there, in which copy, and whether another app replaces it.
7. `ProjectConfigForHost` serves a save that names no source system. Today it reads
   `platforms.<os>.restore`. It then reads the `across` entries too, with the proof of
   part 4 and Windows as the source system. A module moves its entries from
   `platforms.linux.restore` to `across` only after that, with a test that `apply` and
   `rebuild` of such a save restore the same files as before. `restore` looks at no app, so
   for such a module it writes nothing on Linux any more and names `apply`.
8. `applyOutcome` reads `staying[].reason`: `save_again`, `not_compared`,
   `for_another_system`, `in_earlier_save` and `several_places_on_this_system` give `partial`. It no longer reads the code `config_not_carried`. For
   that it learns whether the run has restore on. Every other row of the table in part 10
   is read as today.
9. For the third slice, `FilterCatalogForPlatform` gives the Linux form of a version 1
   module, and the matcher asks for the package on Linux.
10. For the third slice, `addSaved` in `formertargets` adds the `across` places to what a save
    on Linux holds. See the last row below.

The lanes, the backup and the undo do not change.

**The owner of a row.** The rule: a row belongs to a module when the module declares its
target for this system. `HostRestores` is the one list that says so, and `ownership()`
reads it. Without the `across` entries there, a crossing file would have no `module`, a filter
by module would drop it, and the answer would call it "Unknown settings". The owner is
asked for the declared place. `placeFiles` moves the file to another copy after that.

| Path | What the list decides there |
|---|---|
| `plan`, preview, `apply`, `rebuild` | `module` of each row. `otherTarget` keeps the place in another copy |
| `--restore-filter` and `--only` | whether the run writes the file |
| `restoreModulesAvailable` | the module and the count of its files |
| Warnings about entries that no module has | no crossing file is in them |
| `plan --target` | the same list for the target's system, not for this computer's |
| `verify` | which entries a filter or `--only` selects |
| `restore` | no crossing file, by part 10 |
| `revert` | asks no owner. It reads the record |
| `capture --update` on Linux, in the third slice | which saved entries belong to an app |
| `catalog/former-targets.json` | made from two lists. `HostRestores` gives the places of today, and `addSaved` gives what a save holds, from `PlatformEntries`. A place in `platforms.linux.restore` that moves to `across` with another text becomes a former target. From the third slice on, a save on Linux holds the `across` places. `addSaved` adds them then, or a place that changes later is not recorded, and an older save loses its owner |
