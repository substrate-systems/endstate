## ADDED Requirements

### Requirement: A save records the version that it saw

`capture` SHALL write the installed version of an app to `seenVersion`, and the source that it came from to `seenSource`. This SHALL need no option. It SHALL write `version` only with `--pin`, and only for a package manager that installs an exact version. On Linux and macOS `--pin` SHALL give the warning `pin_not_supported`. An unknown version SHALL leave `seenVersion` absent and SHALL NOT fail the run.

#### Scenario: An ordinary save

- **WHEN** Winget reports version 2.4.1 of an app and `capture` runs without `--pin`
- **THEN** the app has `seenVersion` 2.4.1, `seenSource` `winget` and no `version`

#### Scenario: An app from the distribution

- **WHEN** a Linux app came from dnf and a setup would install it as a Flatpak
- **THEN** the app has the Flatpak reference, `seenSource` `dnf` and the version of the dnf package

#### Scenario: The option on Linux

- **WHEN** `capture --pin` runs on Linux
- **THEN** no app has `version`
- **AND** the answer has the warning `pin_not_supported`

#### Scenario: A setup from this save

- **WHEN** `apply` installs an app that has `seenVersion` and no `version`
- **THEN** it installs the version that the package manager offers now

### Requirement: A save records what the person left out

`capture` SHALL list in `leftOut` each app that it found and that `--only`, `--exclude` or `--exclude-store-apps` kept out of the save. Each entry SHALL have the source and the reference, and the name, the key in the uninstall list and its publisher when they are known. An app that the runtime filter removes SHALL NOT be listed.

#### Scenario: A save of one app

- **WHEN** two apps are installed and `capture --only` names the first
- **THEN** `leftOut` names the second by its source and reference

### Requirement: An update keeps the choice of the person

`capture --update` SHALL keep an app of `leftOut` and its settings out of the save, until `--only` names that app or the earlier save already holds it. With `--only`, it SHALL add nothing to `leftOut`. When the earlier save is from another computer, `leftOut` SHALL stay, and an app that this capture did not find SHALL lose `seenVersion` and `seenSource`.

#### Scenario: An update of a selection

- **WHEN** a save left out an installed app, and `capture --update` runs without a selection
- **THEN** the save does not hold the app, and `leftOut` still names it

#### Scenario: An app that comes back

- **WHEN** `capture --update --only` names a left-out app
- **THEN** the save holds the app, and `leftOut` no longer names it

#### Scenario: One more app for a full save

- **WHEN** a save left out nothing, and `capture --update --only` names one of three new apps
- **THEN** `leftOut` names none of the other two

#### Scenario: The save of another computer

- **WHEN** a save of another computer is updated here, and one of its apps is not installed here
- **THEN** that app has no `seenVersion` and no `seenSource`
- **AND** `leftOut` of that save stays

### Requirement: An update and a comparison know the same apps

`capture --update` SHALL use the comparison of `scan` to tell which app of this computer is which entry of the save. An entry that is certainly an installed app SHALL take over its package, manager, name, uninstall entry and versions together. After an update, a comparison with the unchanged computer SHALL call an app `gone`, `new` or `moved` only when a warning of that update named it, its source did not answer the update, or `--only` did not name it. No app SHALL be in the save twice.

#### Scenario: An app comes from another manager

- **WHEN** a saved app was in the uninstall list only, and Winget reports it now with a newer version
- **THEN** its entry has the Winget package, the new name and the new version, and keeps its ID

#### Scenario: A source does not answer

- **WHEN** Winget fails during an update, and the uninstall list shows an app that the save has not
- **THEN** the save does not get that app, and no left-out app comes back

#### Scenario: One app of many

- **WHEN** `capture --update --only` names one app
- **THEN** every other entry of the save has the same fields and values as before

#### Scenario: A Nix package with several entries

- **WHEN** a save has one Nix package three times, and `capture --update` runs
- **THEN** the save has it once, with the first ID

### Requirement: An update decides nothing for the person

When it is not certain that an installed app is one of the save, `capture --update` SHALL leave the entry as it was, SHALL NOT add the app, and SHALL give the warning `uncertain_match` with both names. When it could be only an app that the save left out, it SHALL stay out with its settings, with the warning `uncertain_match_left_out`.

#### Scenario: An app with another key and another name

- **WHEN** a save has `Example Runtime 8 Update 381`, and the computer has `Example Runtime 8 Update 391` with another key
- **THEN** the save keeps the first entry and does not get the second, and one warning names both

#### Scenario: The person names one of the two

- **WHEN** `--exclude` has the ID of the entry or of the installed app
- **THEN** the save has neither of them
- **AND** `--only` with either ID gives the entry the values of the installed app

### Requirement: An update keeps a held version

`capture --update` SHALL NOT drop a held version, and SHALL NOT give it to another package manager, without a warning.

#### Scenario: A held app from another manager

- **WHEN** a save holds version 1.1 of a Winget app, and the app comes from Chocolatey now
- **THEN** a plain update keeps the entry with version 1.1 from Winget, with the warning `pinned_version_kept`

### Requirement: A save records what it read and where

`capture` SHALL list in `readSources` each source that answered, and each source that is not installed and has no app in the save. It SHALL write `computerId`, a random ID that is the same in each save of one user on one computer. The ID SHALL NOT be made from the name, the hardware or the system. The app, the terminal and a scheduled run SHALL use the same ID, also with different state folders or XDG variables.

#### Scenario: One source fails

- **WHEN** Winget answers and Chocolatey fails during a capture
- **THEN** `readSources` holds `winget` and does not hold `chocolatey`

#### Scenario: A source that comes later

- **WHEN** Flatpak was not installed at the save, and the person installs it with one app
- **THEN** that app is `new`

#### Scenario: A scheduled run

- **WHEN** the terminal has an XDG variable that a scheduled run does not have
- **THEN** both write the same `computerId`

### Requirement: A file for others does not hold these records

A capture with `--share`, `--portable` or `--sanitize` SHALL NOT write `seenVersion`, `seenSource`, `leftOut`, `readSources`, `unreadApps` or `computerId`. No warning, metadata or other part of such a file SHALL name a left-out app because of this change.

#### Scenario: Sharing two apps

- **WHEN** a person has five apps and shares two of them
- **THEN** no text in the file names one of the other three

### Requirement: Each app has one answer and the counts add up

A comparison SHALL give each app exactly one `change`: `gone`, `new`, `moved`, `same`, `left_out` or `not_checked`. `changes.counts` SHALL have one number for each, and their sum SHALL be the number of rows. A `not_checked` row SHALL have a `reason`. An app that was not compared SHALL NOT be `same`.

#### Scenario: One removed, one added, one updated

- **WHEN** a person removes one saved app, installs another and updates a third by hand
- **THEN** the comparison has one `gone`, one `new` and one `moved` row
- **AND** each other saved app with a readable version is `same`

#### Scenario: A left-out app is installed

- **WHEN** an installed app is in `leftOut` of the save
- **THEN** its row is `left_out` and not `new`

#### Scenario: A left-out app is removed

- **WHEN** an app of `leftOut` is no longer installed
- **THEN** it has no row

### Requirement: New apps and versions are compared only on the saved computer

Only where `computerId` of the save is the ID of this computer SHALL an app be `new`, `moved` or `same`. Elsewhere, and for a save without an ID, an installed app SHALL be `not_checked` and a missing app SHALL be `gone`. Which sources decide between `new`, `gone` and `not_checked` is in the next requirement.

#### Scenario: A new computer after a setup

- **WHEN** a save is set up on another computer, which gets newer versions
- **THEN** each installed app is `not_checked` with the reason `other_computer`

#### Scenario: A save from an older engine

- **WHEN** the save has no `computerId` and one of its apps was removed
- **THEN** that app is `gone`
- **AND** the installed apps are `not_checked` with the reason `older_save`

### Requirement: Only a source that could have an app decides about it

An app SHALL be `gone` only when its own source was read completely and no source that could also have it failed. An app SHALL be `new` only when the save read its source, and no source that could have known it under another name failed at the save. A source that cannot have the app SHALL NOT matter. On Windows, each source can have any app. On Linux, the package catalogue SHALL say which sources can have an app. Without the catalogue each of them can.

#### Scenario: A package manager does not answer

- **WHEN** Flatpak fails during the comparison
- **THEN** the saved Flatpak apps are `not_checked` with the reason `source_failed`

#### Scenario: A source that cannot have the app

- **WHEN** Snap fails on Linux, and the person removed a Flatpak that the package catalogue does not know
- **THEN** that app is `gone`

#### Scenario: A computer without Winget

- **WHEN** Winget is not installed, and the person removed a package of Chocolatey
- **THEN** the package is `gone`

#### Scenario: An empty list

- **WHEN** Winget answers twice with a list without any app, or Chocolatey or the package manager of the distribution once
- **THEN** that source counts as failed with the reason `empty_list`, for the comparison and for `readSources`
- **AND** its saved apps are `not_checked` and not `gone`

#### Scenario: A part of a list

- **WHEN** Winget says that it could not search a source for each app, or a whole part of the uninstall list does not open
- **THEN** that source counts as failed, for the comparison and for `readSources`
- **AND** the apps of the part that was read are compared as before
- **AND** its other saved apps are `not_checked` and not `gone`

### Requirement: The uninstall list is a second witness

On Windows, a completely read uninstall list SHALL replace the answer of the other sources for an app with an entry in it. The app SHALL then be `gone` when its own source was read and does not name it, and its entry left the list. It SHALL be `new` when the save read that list and the source of the app.

#### Scenario: A program with its own installer

- **WHEN** the Store fails, and the person removed a program with its own installer
- **THEN** the program is `gone`, because the uninstall list no longer has its entry

### Requirement: An app that its source could not read stays in doubt

A package manager can leave out a damaged app and still succeed. The engine SHALL compare the list of Flatpak and of Chocolatey with the folders of their apps. An app that has a folder and is not in the list, and a closed entry of the uninstall list, SHALL be `not_checked` with the reason `source_failed`. The other apps of that source SHALL be compared as before.

#### Scenario: A damaged Flatpak

- **WHEN** Flatpak leaves out a saved app whose folder is still there
- **THEN** that app is `not_checked` with the reason `source_failed`, and Flatpak has the status `succeeded`

#### Scenario: One closed entry

- **WHEN** Windows does not open the uninstall entry of one saved app
- **THEN** only that app is `not_checked`

### Requirement: A save names the apps that could not be read

With `--update`, `capture` SHALL keep the entry that the save has for an app that its source could not read. Otherwise it SHALL record the app in `unreadApps` and name it in a warning. An update that does not add an entry of the uninstall list, because a source that failed can own it, SHALL record that entry in `unreadApps` too.

#### Scenario: An update with a damaged app

- **WHEN** a person updates a save, and one of its apps is damaged now
- **THEN** the save keeps the app and its version, without a warning

#### Scenario: An app that was damaged at the save

- **WHEN** the save names an app in `unreadApps`, and the app can be read now
- **THEN** the app is `not_checked` and not `new`

### Requirement: A program without a package manager is neither new nor gone

An app that was found only by its program, without a package manager or an uninstall entry, SHALL be `not_checked` with the reason `no_version`, unless the person left it out. Another start of Endstate can have another search path. A save from an older engine does not say whether an app with a Nix reference on Linux was only a program. When it is missing, it SHALL be `not_checked` with the reason `older_save`.

#### Scenario: A program that only one of them has

- **WHEN** the save or the computer has an app that was found only by its program, and the other does not have it
- **THEN** the row is `not_checked` with the reason `no_version`

### Requirement: A saved app is found again by its lasting names

The engine SHALL know a Nix package by its name in the profile or by its attribute, and SHALL NOT compare the revision or the hash in its reference. Two entries of a save, or two results of one reading, that name the same package of the same source SHALL give one row. App Installer SHALL have one row under `winget`, also when the Store lists it too.

#### Scenario: An upgrade through Nix

- **WHEN** the person upgrades a package of the Nix profile, which gives it another locked source
- **THEN** the row is `moved`, and no row is `gone` or `new`

#### Scenario: A Flatpak that the catalogue also knows

- **WHEN** a save holds a Flatpak as itself and as an app of the package catalogue
- **THEN** the app has one row, also after the person removed it

### Requirement: A changed key gives no wrong answer

An update can change the key of an app in the uninstall list. The engine SHALL then know the app by its publisher and its name without the version, only when the old key is gone and exactly one entry and one saved app fit. When more than one can fit, or when the name alone does not decide, the rows that can be affected SHALL be `not_checked` with the reason `uncertain_match`. The same rule SHALL hold for `leftOut`.

#### Scenario: An update with another key

- **WHEN** an update of a saved app gives it another key, and no other app has its name and publisher
- **THEN** the row is `moved`, and no row is `gone` or `new`

#### Scenario: Two versions side by side

- **WHEN** a save holds one version of an app, and the computer has two others with other keys
- **THEN** no row is `gone`, `new` or `moved`
- **AND** these rows are `not_checked` with the reason `uncertain_match`

### Requirement: Versions are compared only when both can be read

The engine SHALL compare the saved version with the current one only when `seenSource` is also the source now. An empty version, `Unknown`, or a version that starts with `<` or `>` SHALL make the app `not_checked` with the reason `no_version`. A `moved` row SHALL have `direction` as `newer` or `older` when both versions are numbers with dots, and no `direction` otherwise.

#### Scenario: An older version came back

- **WHEN** the save has version 2.10 and the computer has 2.9
- **THEN** the row is `moved` with `direction` `older`

#### Scenario: A version that cannot be ordered

- **WHEN** the save has version `r12-beta` and the computer has `r13`
- **THEN** the row is `moved` without `direction`

#### Scenario: The package manager does not know the version

- **WHEN** Winget reports `Unknown` for an installed app
- **THEN** the row is `not_checked` with the reason `no_version`

### Requirement: Versions of two sources are not compared

A saved app that now comes from another source SHALL be `not_checked`. The reason SHALL be `other_source` when the save read both sources and both answer now, and `source_failed` otherwise.

#### Scenario: The same app from another source

- **WHEN** the save saw an app from dnf and the person now has it as a Flatpak
- **THEN** the row is `not_checked` with the reason `other_source`
- **AND** the app is not `gone` and not `new`

#### Scenario: The earlier source fails

- **WHEN** the save saw an app from Chocolatey, Chocolatey fails now, and the uninstall list still has the app
- **THEN** the row is `not_checked` with the reason `source_failed`

### Requirement: An app is gone only when the engine could have found it

A saved app without a package for this system SHALL be `not_checked` with the reason `other_system`. A saved app whose source does not answer or is no longer installed SHALL be `not_checked` with the reason `source_failed`. An app that the person installs by hand SHALL be `gone` when its saved path is missing, and `not_checked` otherwise. A saved runtime and Endstate itself SHALL have no row.

#### Scenario: A Windows save on Linux

- **WHEN** a Windows save holds an app that names no Linux package
- **THEN** the row is `not_checked` with the reason `other_system`

#### Scenario: The package manager was removed

- **WHEN** a save holds Chocolatey apps and Chocolatey is no longer installed
- **THEN** these apps are `not_checked` and not `gone`

#### Scenario: An app installed by hand

- **WHEN** the save names a path for an app and the path exists
- **THEN** the row is `not_checked` with the reason `no_version`

#### Scenario: A saved runtime

- **WHEN** a save was made with `--include-runtimes` and one runtime was removed
- **THEN** the comparison has no row for it
