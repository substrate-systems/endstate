## Context

`configdoc.ReadINIEntry` finds one key by section and keeps the rest of the file as opaque bytes. `INIEntry.Replace` changes one line. `portable.read` and `document.update` add the bounded read of a regular file, the comparison before the write, the temporary file with atomic rename and the undo record. All of that stays as it is and serves the new shapes too.

Two things are missing: an address without a section, and a reader for the lines that KConfig adds to INI.

## Decisions

**D1. A missing `section` names the keys before the first header.** The parser already kept those keys apart from every section. The address check and the insertion now allow them. An added key goes to the first line of the file, because that place is before every header, whatever the file holds. Undo cuts the same line, which gives the earlier bytes back.

**D2. KConfig files get their own format word.** The alternative was to let the `ini` reader accept KDE's lines. Then a file of Flameshot or OBS Studio with a line that those apps never write would be read instead of refused. A separate word keeps the present readers as strict as they are.

**D3. What the `kconfig` reader knows.** The rules come from `kconfigini.cpp` of KConfig 5.116.

| Line | Meaning | Reader |
|---|---|---|
| `key=value` | an entry | known |
| `key[$e]=value` | the app expands variables in this value | known; affects this entry only |
| `key[$i]=value` | this entry is locked | known; affects this entry only |
| `key[$d]` | this entry was deleted, so a default below it does not apply | known; affects this entry only |
| `key[de]=value` | the value for one language | known; affects the reading of `key` |
| `[a][b]` | group `b` inside group `a`, another group than `[a]` | known |
| `[a][$i]` | group `a` is locked, the groups inside it are not | known; affects the keys of `a` |
| `[$i]` | the whole file is locked, wherever the line stands | known; affects every key |
| `# text` | a comment; `;` starts none | known |
| anything else | | the file is refused |

"Anything else" covers a line without `=` and without `[$d]`, an unknown marker, text after a header, padding around a name, a key or group that is there twice, a byte order mark, text that is not UTF-8, and `[<default>]`, which KConfig reads as the group without a name.

KConfig can spell a name with escapes, so `a\x62` is the key `ab`. The reader accepts only the escapes that KConfig writes itself, for characters that a module cannot name. An address therefore matches its raw spelling or nothing.

KConfig itself lets the last of two equal keys win and merges two equal groups. It never writes either, so such a file was changed by hand or broken, and the reader refuses it instead of choosing.

The reader looks each name up once and counts a key's group by number, so its work grows with the size of the file and not with its square, also when a group's name is as long as the file.

**D4. A marker on the wanted key is refused, a marker beside it is not.** With `[$e]`, the value depends on the environment. With `[$i]`, an administrator fixed it and the app would not change it. With `[$d]`, the file says that there is no value. With a language, the app shows another value than the plain one. None of these is the plain choice of a person, and a write would drop the marker. So the key is reported like a value outside its type: capture, plan and apply say `setting_unreadable`, the message of capture says that Endstate does not carry the value, and nothing is written. The same holds for a key that is absent from a locked group or a locked file.

A key beside a marked one keeps its meaning, because KConfig keeps the marker per entry. Krita writes `[$e]` on each recent file below the home directory, so refusing the whole file would make the format useless for it.

**D5. Values stay bare.** The types are whole numbers, `true` and `false`, and listed words of letters, digits, dot, underscore and hyphen. KConfig writes these without escapes. KConfig also reads `on` or `1` as true, and drops blank space around a value; the engine does not guess and leaves such a value alone.

**D6. Krita.** `KisConfig` reads and writes its preferences in the group without a name of `kritarc`. That file is in `%LOCALAPPDATA%` on Windows and in the configuration directory on Linux. The module carries whole numbers and switches that the settings dialog shows. The preferences that cross between systems leave out:

- the theme, because its names hold spaces (`Krita dark`) and a listed word must not;
- colours, fonts, the display and tablet pages, resource and swap folders, and the backup suffix, because they depend on the machine or are free text;
- everything in `kritadisplayrc`, which describes the graphics hardware. A save for the same system still holds that file.

Krita merges its changes into the file when it saves, but it holds the older values until then and its settings dialog writes all of them at once. A value that apply writes while Krita runs can be lost, so the module sets `portableSettingsRequireAppClosed`.

KConfig treats a missing file as an empty one and Krita has no import step for it. Krita 5.2.13 from the Ubuntu archive was run in a container. It started with a file that apply had created, showed the values in its settings dialog, and kept all of them when it saved. The same held for a used profile whose recent files carry `[$e]`, and undo gave that file back byte for byte. Krita 6.0.5 with KConfig 6.33, from the Fedora 45 packages, was run in a container and kept all values of a file that apply had created. The Flatpak and Windows were not run.

**D7. A new file only where it is proven.** So apply creates `kritarc` for a distribution package and nowhere else. On Windows and for the Flatpak the preferences wait for the first start of Krita. This is the mechanism of LibreOffice: one question, `SettingTarget.AppMakesFile`, now answers for both formats, and the reason, the warning and the rule for a file that goes away before the write are the same. The warning names the copy and gives the command that starts the Flatpak. Before Krita is installed it asks for no start. The command itself was run beside the distribution's Krita: it created the file, Krita kept the values, undo took them back, and while Krita ran nothing was written.

**D8. Other copies of Krita.** `equivalents` names the package `krita` of `apt`, `dnf`, `pacman` and `zypper`, which the archives of Ubuntu, Fedora and openSUSE Tumbleweed and the package recipe of Arch Linux show. Its file is `kritarc` in the person's configuration directory. `otherCopies` names the snap `krita`, from Krita's own packaging, and the program `krita` in a Nix profile. `two_copies_installed` then names the other copy, also while every preference waits.

**D9. A refused file.** The messages say that one start and close of Krita can write the file anew, and that a setting that Krita cannot read is lost then, with the text of LibreOffice. Undo names the copy only for the Flatpak. Krita 5.2.13 from the Ubuntu archive showed it: after one start and close, without a change by the person, a file with a line without a value, a doubled key, a doubled group, a byte order mark or a byte that is not UTF-8 was one that the reader understands. Of two equal keys the last value stayed, and the value on the line with the byte order mark was lost. A marked, locked or out-of-bounds value stays through a start, so there the messages do not ask for one. The Flatpak and Windows were not run; there the text rests on the same KConfig code, and says only "can".

## Risks

- A later KConfig may write a line that the reader does not know. Then the preferences of that app are left alone with a warning.
- Known limit: the reader refuses a group with a blank at an edge, a key or group with a no-break space (U+00A0) at an edge, a key that ends in a backslash and a space, and an outer group named `$` with up to nine small letters. A start of Krita does not help there.
- An administrator can lock a key in a system-wide `kritarc`. The engine reads only the person's file and would report a value that the app ignores.
- `ini` without a section is no longer a validation error, so a forgotten `section` in a module is found by its test and not by the loader.
