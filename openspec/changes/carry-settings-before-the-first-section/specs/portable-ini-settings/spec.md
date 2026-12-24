## ADDED Requirements

### Requirement: A preference can stand before the first section
An `ini` or `kconfig` target without `section` SHALL name a key before the first section header, or in a file without any header. Such a key SHALL NOT match a key of the same name in a section, and a key with a section SHALL NOT match one before the first header.

#### Scenario: The same name stands in both places
- **WHEN** a file holds `size=1` before the first header and `size=2` in `[View]`
- **THEN** a target without `section` SHALL read 1 and a target with `section` `View` SHALL read 2
- **AND** a write to one of them SHALL leave the other as it is

#### Scenario: The name stands only in a section
- **WHEN** a file holds the key only in a section and the target has no `section`
- **THEN** the preference SHALL count as not set

#### Scenario: A module names a section that is only blank space
- **WHEN** a target has a `section` of blank space or an empty `key`
- **THEN** the module SHALL be refused

### Requirement: A KConfig file is read only when every line is understood
The `kconfig` format SHALL accept the entries, comments, nested groups, translated keys and `[$i]`, `[$e]` and `[$d]` markers that KDE's KConfig writes. Any other line, a key or group that is there twice, a byte order mark or text that is not UTF-8 SHALL make every preference of that file unreadable, with a warning at capture and without a write.

#### Scenario: A line is not known
- **WHEN** the file holds a line without a value, an unknown marker or a broken header anywhere
- **THEN** capture SHALL carry no preference of that file and warn `setting_unreadable`
- **AND** apply SHALL write nothing to it

#### Scenario: A key is there twice
- **WHEN** a key is there twice in one group, also when only one of them has a marker
- **THEN** the file SHALL count as not understood

#### Scenario: A group is there twice
- **WHEN** a group is there twice, also when only one of its headers is locked
- **THEN** the file SHALL count as not understood

#### Scenario: A large file
- **WHEN** a file within the size limit holds many keys, groups or languages, or a very long group name
- **THEN** the work of reading SHALL grow with its size and not with the square of it

#### Scenario: What the messages say of a refused file
- **WHEN** a `kconfig` file is not understood
- **THEN** the messages of capture, plan, apply, verify and undo SHALL say that one start and close of the app can write it anew, that a setting that the app cannot read is lost then, and what to do after that
- **AND** they SHALL name the copy to start, and undo SHALL name it only for the Flatpak
- **AND** they SHALL NOT say so for a marked, locked or out-of-bounds value

### Requirement: A marked key is refused and its neighbours are not
A wanted key SHALL NOT be read or written when it has a marker or a translation, or when its group or its file is locked with `[$i]`. Capture, plan and apply SHALL report `setting_unreadable`, and the message of capture SHALL say that Endstate does not carry the value. A marker on another key or group SHALL NOT stop it, unless it locks the whole file.

#### Scenario: Recent files carry a marker
- **WHEN** `[RecentFiles]` holds `File1[$e]=$HOME/a.kra` and the wanted key is plain
- **THEN** the wanted key SHALL be read and written
- **AND** the marked line SHALL stay as it is

#### Scenario: The wanted key carries a marker
- **WHEN** the wanted key is written as `key[$i]`, `key[$e]`, `key[$d]` or `key[de]`
- **THEN** its value SHALL NOT be carried and SHALL NOT be replaced

#### Scenario: The group or the file is locked
- **WHEN** the header of the wanted key's group ends in `[$i]`, or a line of the file is `[$i]`
- **THEN** the key SHALL be refused, also when it is absent

### Requirement: A write changes only the named value
A write SHALL replace the line of the named key, or add that line before all others when a key without a section is absent. Every other byte SHALL stay, with order, comments, line ends and final line break. Undo of an otherwise unchanged file SHALL give back its earlier bytes and remove a file that apply created.

#### Scenario: The key is absent
- **WHEN** a file with CRLF line ends lacks the key
- **THEN** the key SHALL go on the first line with a CRLF line end
- **AND** undo SHALL give the earlier bytes back

#### Scenario: The app rewrote the file after apply
- **WHEN** the app moved the key and added others, and the value is still the one that apply wrote
- **THEN** undo SHALL take back only that key

### Requirement: A KConfig file is created only where that is proven
Apply SHALL create a missing `kconfig` file only for a distribution package on Linux. On Windows and for a Flatpak or Nix package it SHALL NOT create it: each preference SHALL report `skipped` with `app_migration_pending`, and one warning SHALL name the copy to start once, close and apply again.

#### Scenario: The Flatpak never ran
- **WHEN** the Flatpak is installed and has no settings file
- **THEN** apply SHALL create none and the warning SHALL give the command that starts the Flatpak
- **AND** the next apply after that start SHALL write the preferences

#### Scenario: The app is not installed yet
- **WHEN** a plan or a dry run would install the app
- **THEN** the warning SHALL say that apply installs it first and SHALL NOT say to start it

#### Scenario: The file goes away before the write
- **WHEN** the file is there at the check and gone at the write
- **THEN** apply SHALL NOT create it

#### Scenario: Another copy of Krita beside the Flatpak
- **WHEN** a distribution package, a snap or a Nix program of Krita is there beside a Flatpak that never ran or is to be installed
- **THEN** plan and apply SHALL warn `two_copies_installed` with the name of that copy, also when every preference waits
- **AND** a start of that copy SHALL NOT end the wait, and a start of the copy that the text names SHALL end it

### Requirement: Krita carries choices that mean the same on both systems
The `krita` module SHALL carry only whole numbers and switches that Krita's settings dialog shows, from the group without a name of `kritarc`. It SHALL carry no path, recent file, account, colour, font, theme, tablet, display or resource setting, and it SHALL require Krita to be closed during a write and an undo.

#### Scenario: A person moves from Windows to Linux
- **WHEN** a `kritarc` from Windows with recent files and preferences is captured and applied on Linux
- **THEN** the Linux file SHALL hold the declared preferences and nothing else from the source

#### Scenario: A number at its bounds
- **WHEN** a number is at the lowest or highest value that the module names
- **THEN** it SHALL be carried, and the next number outside SHALL be neither captured nor written

#### Scenario: Krita runs
- **WHEN** Krita runs during apply or undo
- **THEN** its preferences SHALL stay as they are and report `app_running`
