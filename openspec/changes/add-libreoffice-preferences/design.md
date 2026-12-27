## Context

LibreOffice layers its configuration: files of the installation, managed values,
extensions, and last the person's file. On exit and shortly after a change it
writes the person's file again as a whole from memory, to a temporary file that
it renames. The writer (`configmgr/source/writemodfile.cxx`) knows a small set of
elements and attributes and puts one `<item>` on each line:

```xml
<item oor:path="/org.openoffice.Office.Calc/Input"><prop oor:name="MoveSelection" oor:op="fuse"><value>false</value></prop></item>
```

What the other formats already have stays as it is and is used here: a regular
file only, no link, 8 MiB at most, one path resolver with `XDG_CONFIG_HOME`, a
record of the earlier value before the first write, a temporary file with an
atomic rename, a check after the write, undo by run, and `app_running`.

## Goals / Non-Goals

**Goals:** carry a preference that a person sees and chooses and that means the
same on both systems. Keep every other byte. Refuse instead of guessing.

**Non-Goals:** XML in general, lists, localized values, set members, text values,
a profile that was moved elsewhere, managed installations, macOS.

## Decisions

### What is read and written

One shape: an `item` whose only attribute is `oor:path`, with a `prop` that has
exactly `oor:name` and `oor:op="fuse"`, with one `value` without attributes that
holds text only. White space and comments may stand between the elements. A
`boolean` is `true` or `false`, and an `integer` is written in decimals without a
sign for plus and without leading zeros. No other type is needed.

### What is passed over and what makes the file unreadable

The reader checks the whole file. An item is passed over byte for byte when it
consists of what LibreOffice's writer can write:

| In the file | Outcome |
|---|---|
| a `prop` with `oor:type`, with `xsi:nil`, with `xml:lang` values, with `it` lists or `unicode` | passed over |
| an `item` that ends at a localized value or at a set member, with nested `node` | passed over |
| `oor:op` with `replace`, `remove` or `modify` | passed over |
| `&#9;`, `&#xA;` and `&#xD;`, which the writer uses for control characters | passed over |
| a comment between elements | passed over |
| any of these at the place of a declared preference, or at a node above it | unreadable |
| a declared preference with text that is not of its type, such as `yes` for a `boolean` | unreadable |
| two properties with the same path and name, whichever they are, also in nested nodes | unreadable |
| `oor:finalized`, `oor:mandatory`, `oor:external` or any other attribute or element | unreadable |
| DOCTYPE, CDATA, a processing instruction, another entity or character reference | unreadable |
| a namespace prefix that is missing, bound to another name, or bound again | unreadable |
| a byte order mark, an encoding other than UTF-8, a control character | unreadable |
| `oor:component-data` or an empty-element tag as the root | unreadable |
| more than 50,000 items, or elements nested deeper than 32 | unreadable |

"Unreadable" holds for all preferences of the app, not for one. LibreOffice
usually writes the file anew at one start and close, but not always. So the
messages of capture, plan, apply, verify and undo say that it can, that a setting
that LibreOffice cannot read is lost then, and name the copy. Undo names it only
for the Flatpak.

A value of the right type outside the bounds is understood. It stays behind
alone, as in the other formats, with `setting_unreadable`. LibreOffice keeps it,
so there the messages do not ask for a start.

The reader keeps the names as a tree, so its work grows with the size of the file
and not with its square.

A path can spell a name as `Name` or as `Template['Name']`. The reader compares
the names, so another spelling of a declared place is found and refused.

### Writing

A present value changes between `<value>` and `</value>`. A new item goes before
`</oor:items>`, on a line of its own with the line end that stands there, or
without a line end in a file on one line. LibreOffice reads the items in any
order and sorts them when it writes. Undo of an added item removes the item and
its line end, so an unchanged file comes back byte for byte.

A missing file is created only for a distribution package on Linux, with the head
that LibreOffice writes. LibreOffice
24.2 from the Ubuntu archive accepts such a file on its first start and writes
the items again as they were. Undo removes a file that apply created once no item is left in it, and
otherwise takes back only its own items.

### Where the first start comes first

No run has shown that LibreOffice takes over a created file on Windows, in the
Flatpak or from the Nix package, which reads the same path as a distribution
package. There the engine creates nothing. The preferences wait with the reason
that already says that an app has to make its settings file,
`app_migration_pending`, and the warning says to start LibreOffice once, close it
and apply again. A closed first start leaves the file behind, even when nothing
was chosen. Capture has nothing to read then and stays silent, as for every app
that was never set up. When the file goes away between the check and the write,
nothing is written on any system.

On Linux another copy can stand beside the Flatpak: a snap, a program of Nix or
the distribution's package. Its start makes another file, and the person who
starts the copy that they know would wait for ever. So the warning names the copy
that is meant and gives the command that starts the Flatpak, and
`two_copies_installed` names the other one, also when every preference waits.
Before LibreOffice is installed, a plan says that apply installs it and asks for
no start.

### Finalized and managed values

The engine sees only the person's file. In it a finalized attribute makes the
file unreadable, so it is neither read nor written. The engine does not see:

- a finalized value in the installation (`share/registry` or
  `/etc/libreoffice/registry`) or in an extension,
- a managed value from the Windows policies (`Software\Policies\LibreOffice`),
- a value from dconf, and the switch file `dconfwrite`, with which LibreOffice
  keeps its changes in dconf and does not read this file.

There LibreOffice ignores the item in the person's file and can drop it at the
next write. `apply` then reports `applied` and a later `verify` reports the
difference. Its message says that LibreOffice dropped a value that Endstate wrote
because the app or an administrator has its own, or that it was reset, and that the
engine cannot see another value. It never says that a lock was found. A run with LibreOffice 24.2 and a finalized value in
`/etc/libreoffice/registry` showed this.

### Validation

A closed list of preferences, each a group and the name of a property, decides what
a module can name. So a new name below `Security` or `Passwords` in a later version
stays out, and so does the switch of the macro recorder in `Common/Misc`. No rule
judges a property by the words in its name. A new preference needs a line in the
engine and a review.

### The app must be closed

LibreOffice writes from memory, so validation requires
`portableSettingsRequireAppClosed`. The process is `soffice.bin` on both systems.

### Preferences that came later

Spelling, grammar, the single formatting marks of Writer, word completion,
automatic numbering, more of AutoCorrect, and pasting, references, grid lines and
zero values of Calc came on 27 December 2026. Each is in the [schema](https://github.com/LibreOffice/core/blob/libreoffice-26.8.4.1/officecfg/registry/schema/org/openoffice/Office)
of 7.6 and of 26.8, a page of the options shows it, and its reader has no branch
for a system:
[acorrcfg.cxx](https://github.com/LibreOffice/core/blob/libreoffice-26.8.4.1/editeng/source/misc/acorrcfg.cxx),
[lingucfg.cxx](https://github.com/LibreOffice/core/blob/libreoffice-26.8.4.1/unotools/source/config/lingucfg.cxx),
[usrpref.cxx](https://github.com/LibreOffice/core/blob/libreoffice-26.8.4.1/sw/source/uibase/config/usrpref.cxx),
[inputopt.cxx](https://github.com/LibreOffice/core/blob/libreoffice-26.8.4.1/sc/source/core/tool/inputopt.cxx) and
[viewopti.cxx](https://github.com/LibreOffice/core/blob/libreoffice-26.8.4.1/sc/source/core/tool/viewopti.cxx).
The text boundaries of Writer stay out, because 24.8 does not know them.

### Preferences that stay behind

The default file format, the icon theme, the fonts and the list of the chosen
dictionaries are texts or lists, and the format reads neither. A person sets them again.

The light or dark appearance has two places. Up to 24.8 it is
`Common/Misc/ApplicationAppearance`, and from 25.2 on
`Common/Appearance/ApplicationAppearance`. A preference has one place, so a value
would be lost between the two. A person sets it again. The icon theme depends on the installed
themes and the desktop. The measurement unit has no default and depends on the
locale. User data, paths, printers, fonts, recent files, security and macros are
out of scope.

### Package names

The module and `catalog/packages/libreoffice.jsonc` name packages found at
their source: the index of the Ubuntu archive for `apt`, the package recipe of
CentOS Stream 9 for `dnf`, and the recipes of Arch Linux for `pacman`. A capture
that finds one of them reads the preferences. The catalogue also names the
Flatpak, which joins the Nix package to the module. The name `libreoffice` for `zypper`
in the module was proven later. Whether Fedora itself uses the
same names was not checked at a source.

## Risks

- LibreOffice can write an element that is not in the table in a later version.
  The preferences then stay behind with a warning and nothing is written.
- The Flatpak and Windows use the same writer. A run with the real app is proven
  only for the Ubuntu package.
