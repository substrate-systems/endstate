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

`capture --update` SHALL keep an app of `leftOut` and its settings out of the save, until `--only` names that app or the earlier save already holds it. With `--only`, it SHALL add nothing to `leftOut`. With `--exclude`, it SHALL add each app that leaves the save, also one that is not installed. When the earlier save is from another computer, `leftOut` SHALL stay, and an app that this capture did not find SHALL lose `seenVersion` and `seenSource`.

#### Scenario: An update of a selection

- **WHEN** a save left out an installed app, and `capture --update` runs without a selection
- **THEN** the save does not hold the app, and `leftOut` still names it

#### Scenario: An app that comes back

- **WHEN** `capture --update --only` names a left-out app
- **THEN** the save holds the app, and `leftOut` no longer names it
- **AND** two later versions with other keys stay in the save

#### Scenario: A gone app that the person leaves out

- **WHEN** `capture --update --exclude` names an app of the save that is not installed
- **THEN** `leftOut` names it, and it stays out after the person installs it again

#### Scenario: One more app for a full save

- **WHEN** a save left out nothing, and `capture --update --only` names one of three new apps
- **THEN** `leftOut` names none of the other two

#### Scenario: The save of another computer

- **WHEN** a save of another computer is updated here, and one of its apps is not installed here
- **THEN** that app has no `seenVersion` and no `seenSource`
- **AND** `leftOut` of that save stays

### Requirement: An update loses nothing of what the person left out

No failed source, new version or missing detail SHALL bring a left-out app back, and no second copy whose uninstall key is not known. An app SHALL have one entry in `leftOut`. When `capture --update` finds it with another source, reference, key or name, the entry SHALL get these values and SHALL keep the earlier ones in `also`. An update SHALL remove no entry and SHALL empty no field, except for an app that the save itself holds and for an address with a login.

#### Scenario: A left-out app with new keys

- **WHEN** two versions with other keys follow, and Winget fails during the update between them
- **THEN** the app stays out, and one entry has all three keys

#### Scenario: A second copy

- **WHEN** a left-out app of the uninstall list comes from Chocolatey under the same name too, and Chocolatey names no uninstall entry
- **THEN** neither copy comes into the save

#### Scenario: A similar program beside it

- **WHEN** a left-out program is still in the uninstall list, and one with a similar name is there under another key
- **THEN** an update adds the similar one, and the left-out one stays out

#### Scenario: Another program

- **WHEN** a program has another name and another key than each entry of `leftOut`
- **THEN** it counts as another app, and an update adds it

### Requirement: Only the person takes an app in again

`capture --update --only` SHALL remove the whole entry of an app that is certainly this one, with its earlier values, and no entry that only could be the app. It SHALL also take `<source>:<ref>` of an entry. `scan` SHALL show an installed left-out app as `left_out`, and an update SHALL give no warning for it.

#### Scenario: The person takes in an app that is not installed

- **WHEN** `--only` has `<source>:<ref>` of an entry, and an installed app beside it
- **THEN** the entry leaves `leftOut`, and no other entry does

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

- **WHEN** nothing proves that the installed app is the entry, and `--exclude` has the ID of one of them
- **THEN** only the named one gets into `leftOut`
- **AND** an entry that `--exclude` does not name stays in the save
- **AND** one warning names both
- **AND** `--only` with either ID gives the entry the values of the installed app

### Requirement: Only the named installation leaves a save

`capture --exclude`, with and without `--update`, SHALL take out the named app and each app that is certainly the same installation, and no other one, whatever the sources answer. `excluded_same_app_left_out` SHALL name each app that leaves without being named. An app that only could be the same one SHALL stay in the save, SHALL NOT get into `leftOut`, and SHALL have the warning `uncertain_match`. The next update SHALL keep both choices.

#### Scenario: A similar name while a source gives no details

- **WHEN** `--exclude` names the uninstall entry of `Example Notes Tools`, and the save has the package `Example Notes`, whose uninstall entries nobody could read
- **THEN** the save keeps `Example Notes` with its settings
- **AND** `leftOut` names only the entry, also after the next update that reads the details

#### Scenario: One uninstall entry

- **WHEN** Winget fails, and `--exclude` names the Chocolatey package that has the same uninstall entry as a saved Winget package
- **THEN** both leave the save, and a warning names the Winget package

#### Scenario: Only the name of a package

- **WHEN** `--exclude` names a Chocolatey package whose record names no uninstall entry, and the save has a program with the name of the package
- **THEN** the program stays in the save, also after the next update, and one warning names both

#### Scenario: A package has the name of two saved programs

- **WHEN** a save has two versions of a program, each with its own uninstall entry, and a Chocolatey package whose record names no uninstall entry has the name of the program
- **THEN** an update joins the package with one of them at most, and only with one that has the version of the package and no package of its own
- **AND** each other one stays in the save as it was, also after the next update

#### Scenario: A package has only the name of a saved program

- **WHEN** a Chocolatey package whose record names no uninstall entry comes, and the saved program with its name has another version or a package of its own
- **THEN** an update adds the package, keeps the program, and names both in one `uncertain_match`
- **AND** the next update says nothing of them, and the package never gets the uninstall key of the program

#### Scenario: The package goes and its program stays

- **WHEN** a save has a Chocolatey package whose record names no uninstall entry, the package goes, and a program stays whose name differs from the one of the package only in spaces, punctuation, version or architecture
- **THEN** an update and a daily save keep the one entry as it was and do not add the program, and `uncertain_match` names it
- **AND** `scan` gives both the reason `uncertain_match`, and calls neither of them gone or new
- **AND** when the person left the package out, the program stays out with `uncertain_match_left_out`

#### Scenario: The record of a saved package no longer names its uninstall entry

- **WHEN** the save has the uninstall key of a package, the record of the package names none now, and the entry is still there and no other package has it
- **THEN** the entry is the package's own: the save has them once, and `--exclude` with the name of either takes the package out for good

#### Scenario: The package of a named uninstall entry is no longer here

- **WHEN** the save has a package with an uninstall key, only the uninstall entry is still here, and `--exclude` names the entry
- **THEN** the app leaves the save, `leftOut` has the entry, and a warning names the package

#### Scenario: Two packages of one program are gone

- **WHEN** a save has two packages with one uninstall key, neither is here any more, and `--exclude` names the program that is still there
- **THEN** both leave the save and stand in `leftOut`, and a warning names the one that the command does not name

#### Scenario: Nothing proves that an app of the save is another one

- **WHEN** an update would take an app out of the save, the command does not name it, and nothing proves that it is the same installation as an app that stays or that the command names
- **THEN** it stays in the save as it was, and `uncertain_match` names it

#### Scenario: The uninstall list is not complete

- **WHEN** Windows gives only a part of the uninstall list, the entry of a Chocolatey package is missing there, and the save has another program with the name of the package
- **THEN** an update keeps both in the save

#### Scenario: The person keeps the package and unticks its uninstall entry

- **WHEN** a package and its uninstall entry are two rows, because a source gave no details, and `--exclude` names the entry
- **THEN** the package stays in the save
- **AND** the next update with the details takes the entry out of `leftOut`, with the warning `left_out_joined`

#### Scenario: A row that the person unticks

- **WHEN** a client starts a new capture with `--exclude` and the `excludeId` of one row
- **THEN** the save has every other row

### Requirement: An update holds earlier settings to the rules of now

What `capture --update` takes over SHALL be judged as in a new capture, by the lists of its module and by the rules for every module. Without `--only`, settings that a capture does not take now SHALL leave the save, and so SHALL a check for such a file. With `--only`, those of an app that it did not name SHALL stay. Each case SHALL give a warning. No case SHALL be silent.

#### Scenario: A file that a module does not save any more

- **WHEN** an earlier save has a file of an app, and the module of that app leaves the file out now
- **THEN** an update without `--only` gives a save without the file, and the warning `earlier_settings_left_out` names it
- **AND** `--only` with another app keeps the file, and the warning `earlier_settings_kept` names it

#### Scenario: A registry key of which nothing may stay

- **WHEN** the module of now holds back everything that an earlier save has of a registry key
- **THEN** the key, its file and its check leave the save, and the warning says that nothing of the key is left

### Requirement: An update keeps settings that no capture of now reads

What the engine cannot check, and what names no module, SHALL stay, except folders of a version control system and what a module that this run read has too. The place of an earlier release that no capture reads now SHALL stay while a restore still brings it back, unless its module holds it back or names the folder as one whose other files can hold a login. Each case SHALL give a warning. No case SHALL be silent.

#### Scenario: The folder of a version control system

- **WHEN** an earlier save has the folder `.git` inside the settings of an app that this run does not read
- **THEN** an update without `--only` gives a save without that folder, and a warning names what is gone

#### Scenario: What a person wrote

- **WHEN** a save has a restore entry, a check and a Home Manager file that name no app
- **THEN** an update keeps all three with their files, and `earlier_settings_unchecked` names the files
- **AND** when the entry is a folder of an app that this run read, only the files that the app has in the new save leave it, and `earlier_settings_left_out` names them
- **AND** a restore of the new save brings the settings of the app, writes nothing of the entry in its folder, and ends as `partial` with the warning `restore_entry_beside_module`
- **AND** the event of the entry has the reason `target_collision`, and the warning has its `target`
- **AND** `--restore-filter _manifest` restores the entry alone

#### Scenario: An entry of a person whose source is not a plain path

- **WHEN** the manifest of a person has a restore entry whose source has a variable or `~`, is an absolute path, or leads out of its folder with `..`
- **THEN** the new save does not have the entry, one `config_not_carried` warning names its target and its source, and the rest is saved
- **AND** the manifest of the person does not change

#### Scenario: A module that this engine does not have

- **WHEN** an earlier save has settings of a module that is not in the catalogue, or that the engine refuses
- **THEN** the new save has the same settings, with the warning `earlier_settings_unchecked`

#### Scenario: An app that is not on this computer

- **WHEN** an app of the save is not installed any more, and its settings are not on the computer
- **THEN** an update keeps its entry and those of its settings that a capture can take now
- **AND** it keeps the places of an earlier release that a restore still brings back, and `earlier_settings_unchecked` names them

### Requirement: Only settings that an update found replace the earlier ones

A module SHALL count as read anew only when the run found at least one of its settings. What it found SHALL replace the earlier settings, and a warning SHALL name each earlier version that this computer does not have. When it found nothing, the earlier settings SHALL stay as far as the rules of now allow, and a warning SHALL say that this computer has none.

#### Scenario: An app that was never started here

- **WHEN** an app of the save is installed, and this computer has no settings of it yet
- **THEN** an update keeps the earlier settings, and the warning `earlier_settings_not_found` says so
- **AND** `--only` with that app does the same

#### Scenario: A version that this computer does not have

- **WHEN** a save has the settings of two versions of an app, and this computer has those of one
- **THEN** the new save has the settings that this run read, and `earlier_settings_left_out` names the other version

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

### Requirement: A file for others takes nothing from an earlier save

`capture --update` with `--share` or `--sanitize` SHALL fail with `MANIFEST_VALIDATION_ERROR` before it reads the save or the computer. The error SHALL name the command without `--update`.

#### Scenario: Sharing an updated save

- **WHEN** `capture --update --share` runs
- **THEN** it fails before a package manager starts, and no file changes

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

On Windows, a completely read uninstall list SHALL replace the answer of the other sources for an app with an entry in it. The app SHALL then be `gone` when its own source was read and does not name it, and its entry left the list. It SHALL be `new` when the save read that list and the source of the app. The limit: a program that its Store version replaced while the Store does not answer is `gone`.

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

With `--update`, `capture` SHALL keep the entry that the save has for an app that its source could not read. Otherwise it SHALL record the app in `unreadApps` and name it in a warning. An update that does not add an entry of the uninstall list, because a package of a source that failed or without details can own it, SHALL record that entry in `unreadApps` too, and so SHALL an update that finds a new package without a name.

#### Scenario: An update with a damaged app

- **WHEN** a person updates a save, and one of its apps is damaged now
- **THEN** the save keeps the app and its version, without a warning

#### Scenario: A package without a name

- **WHEN** Winget names a new package only by its ID during an update
- **THEN** the save does not get it, and `unreadApps` names it

#### Scenario: An uninstall entry with the name of a package

- **WHEN** Winget gave its list without the details, and an entry has the name of exactly one of its packages
- **THEN** the entry is that app, and `unreadApps` does not name it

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

### Requirement: What nobody can assign is neither new nor gone

A package without a name, and an entry of the uninstall list that a package without details can own, SHALL NOT be `new`. A saved app that could be one of them SHALL be `not_checked` with the reason `source_failed`. `scan` SHALL then have the warning `winget_details_unavailable` when Winget gave no details, and `inventory_union_skipped` with the number of these entries.

#### Scenario: Winget gives no details

- **WHEN** the list of Winget was read and its details were not, and the uninstall list has an entry that no package names
- **THEN** the entry is `not_checked`, and `scan` has both warnings
- **AND** `winget` and `uninstall_list` have the status `succeeded`

### Requirement: A comparison says what the newest save has

With kept saves, each row with `new`, `moved` or `gone` SHALL say in `inNewestSave` whether the newest kept save already has this change. It SHALL be absent without a kept save, or when the comparison with that save gives no certain answer for the app.

#### Scenario: A look already saved the new version

- **WHEN** an app is `moved` against an older save, and the newest kept save has the version of now
- **THEN** its row has `inNewestSave` as `true`

### Requirement: A changed key gives no wrong answer

An update can change the key of an app in the uninstall list. The engine SHALL then know the app by its publisher and its name without the version, only when the uninstall list was read, the old key is gone and not merely unreadable, and exactly one entry and one saved app fit. When more than one can fit, or when the name alone does not decide, the rows that can be affected SHALL be `not_checked` with the reason `uncertain_match`. The same rule SHALL hold for `leftOut`.

#### Scenario: A part of the uninstall list

- **WHEN** a save has one version of an app, a newer one is installed beside it, the uninstall list is read only in part or the entry of the older one cannot be opened, and an update leaves out the newer one
- **THEN** the older one stays in the save and does not get into `leftOut`, and `uncertain_match` names both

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
