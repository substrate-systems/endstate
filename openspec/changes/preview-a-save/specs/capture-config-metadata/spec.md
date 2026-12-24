## ADDED Requirements

### Requirement: Settings that were not saved carry a reason code

A `configModules[]` entry SHALL have a `reason` when some or all of the module's settings were not saved: `not_found`, `required_file_missing`, `not_readable`, `unsafe_location`, `version_not_supported`, `not_supported`, `withheld`, `no_restore`, `account_bound`, `duplicate_settings` or `failed`. The entry SHALL NOT contain an absolute path of the computer. `configsCaptureErrors` SHALL keep its text.

#### Scenario: A file cannot be read

- **WHEN** the only settings file of a module exists and the engine may not read it
- **THEN** the entry has the status `error` and the reason `not_readable`
- **AND** the path of the file is not in the entry

#### Scenario: A part was saved

- **WHEN** the files of a module are saved and one of its registry values cannot be read
- **THEN** the entry has the status `captured` and the reason `not_readable`

### Requirement: A part that stays behind on purpose can have no reason

A file, registry key or value that `secrets` or `includeGlobs` leaves out MAY give no `reason` when the rest of the module was saved. `counts.sensitiveExcludedCount` SHALL count what `secrets` kept back.

#### Scenario: One of two files is private

- **WHEN** a module has one settings file that is saved and one that `secrets` names
- **THEN** the entry has the status `captured` and no reason
- **AND** `counts.sensitiveExcludedCount` is 1

### Requirement: Settings left out by rule are not failures

An entry SHALL have the status `skipped` when a rule left its settings out. The reason SHALL be `account_bound` for a module that `--share` leaves out. It SHALL be `duplicate_settings` when another saved module restores the same place. It SHALL be `no_restore` when the bundle takes only settings that it can restore.

#### Scenario: A capture to share

- **WHEN** `capture --share` meets a module that is bound to an account
- **THEN** its entry has the status `skipped` and the reason `account_bound`

#### Scenario: Two modules restore the same place

- **WHEN** two modules save settings for the same place and the bundle keeps one copy
- **THEN** the entry of the other module has the status `skipped` and the reason `duplicate_settings`

#### Scenario: A bundle with config sets

- **WHEN** a bundle holds config sets, and a module with plain files has no restore entry
- **THEN** its entry has the status `skipped` and the reason `no_restore`

### Requirement: Every entry says whether it can be shared

Every `configModules[]` entry SHALL have the boolean `neverShared`, with and without `--share`. It SHALL be `true` exactly for the modules that `--share` leaves out because they belong to an account, a device or a person.

#### Scenario: An ordinary capture of a mail program

- **WHEN** a capture without `--share` saves the files of a module that is bound to an account, and those of another module
- **THEN** the first entry has the status `captured` and `neverShared: true`, and the second has `neverShared: false`

### Requirement: Saved files that nothing restores are marked

A `captured` entry SHALL list in `byHand` those of its `paths` that nothing restores. A path is restored when a restore entry reads it or its folder, or when registry entries carry its values. It is also restored when it belongs to a config set, or when another saved module restores its place. Without such paths the entry SHALL have no `byHand`.

#### Scenario: Restore entries cover none, one or all files

- **WHEN** three modules save two files each, and restore entries cover no file of the first, one of the second and both of the third
- **THEN** `byHand` holds both paths for the first and only the other path for the second
- **AND** the third has no `byHand`

#### Scenario: Registry values

- **WHEN** two modules save registry values, and the bundle has registry entries only for those of the first
- **THEN** the first entry has no `byHand`, and `byHand` of the second holds its path

#### Scenario: A config set

- **WHEN** a module saves its files as a config set, and no plain restore entry reads them
- **THEN** the entry has no `byHand`

#### Scenario: Another module restores one of the files

- **WHEN** a module saves two files, and another saved module restores the place of one of them
- **THEN** that file is not in `byHand`

### Requirement: The answer says which settings belong to which app

Every `appsIncluded[]` row SHALL list in `moduleIds` the modules of the answer that the app owns, saved or not, by the rule for owners that `--exclude` uses. `settingIdsByModule` SHALL give the module of each saved preference of the app. `modulesWithoutApp[]` SHALL list every other module of the answer, and no module SHALL be in both. A module that `--exclude` took out SHALL be in neither.

#### Scenario: Another channel of the package

- **WHEN** a module names the package `Example.Notes`, and the save holds the app `Example.Notes.Beta`
- **THEN** `moduleIds` of this app holds the module

#### Scenario: Only preferences

- **WHEN** the save holds preferences of an app and none of its files
- **THEN** `moduleIds` of the app holds the module, and `settingIdsByModule` gives it these preferences

#### Scenario: Two apps with the same settings

- **WHEN** two apps in the save own one module
- **THEN** `moduleIds` of both holds it

#### Scenario: Settings without an app

- **WHEN** the save holds desktop settings, and settings of a program that only its folder shows
- **THEN** `modulesWithoutApp[]` holds these modules with their names

### Requirement: The answer says which preferences stay with another app

`appsIncluded[].keepsSettingIds` SHALL list, by module, the saved preferences of other apps that `--exclude` leaves in the save with this app when it takes those apps out. The answer and `--exclude` SHALL use one rule.

#### Scenario: A preference that another app keeps

- **WHEN** `keepsSettingIds` of one app names a preference of another app, and a second capture leaves that other app out
- **THEN** the save holds the preference for the app that named it
- **AND** without such an app or a distribution package that the module names, the save does not hold the preference

### Requirement: The answer says how to find an app again

Every `appsIncluded[]` row SHALL list in `names` every exact name that the app has on this computer, in the form of `excludeId`: its packages, its entries in the list of installed software on Windows, and `other:<id>` for an app of the package catalogue on Linux. A name that two apps of the computer would have SHALL be at neither, also when one of them is not in the save. An ID or a name that is only a label SHALL NOT be a name.

#### Scenario: A package manager fails

- **WHEN** an app is there from Flatpak and from the distribution, and a second capture cannot read the list of Flatpak
- **THEN** its `excludeId` differs between the two answers, and its `names` have at least one name in common

#### Scenario: One entry of two apps

- **WHEN** one entry in the list of installed software belongs to two apps
- **THEN** `names` of neither holds the entry

#### Scenario: Two apps with the same label

- **WHEN** two Flatpaks that the catalogue does not know have the same name, and the first is removed
- **THEN** no name of the first is in `names` of the other

### Requirement: The capabilities say that the answer names the apps

`capabilities` SHALL say with `features.captureNames` that the answer has `names`, `excludeId`, `moduleIds` and `modulesWithoutApp[]`.

#### Scenario: A client asks before the capture

- **WHEN** a client reads the capabilities of an engine with `names`
- **THEN** `features.captureNames` is `true`

### Requirement: The warnings name every source that failed

A capture SHALL add to `warnings[]` one `capture_source_unavailable` for each source of installed apps that failed, and for a failed search for settings files, on every system. `driver` SHALL name the source with the word that `scan` uses, and `source` the row in `discovery.sources[]` on Linux. A source that is not installed SHALL give none. `optional_driver_unavailable` SHALL only say that a package manager is not installed.

#### Scenario: Chocolatey cannot give its list

- **WHEN** Chocolatey is installed, its list fails, and Winget answers
- **THEN** the capture succeeds with the warning `capture_source_unavailable` and the `driver` `chocolatey`

#### Scenario: Chocolatey is not installed

- **WHEN** Chocolatey is not installed
- **THEN** the only warning about it is `optional_driver_unavailable`

#### Scenario: A distribution's package manager fails

- **WHEN** a source of `discovery.sources[]` has the state `failed`
- **THEN** `warnings[]` has one `capture_source_unavailable` with its `id` in `source`

### Requirement: The warnings name every module that lost settings

A capture SHALL add to `warnings[]` one `settings_not_saved` with the `moduleId` for each module whose settings are on the computer and were not saved, or only in part. A module SHALL have at most one, with or without a row in `configModules[]`. Settings that are not there, that a rule left out, that `--only` or `--exclude` left out, or that recorded Home Manager settings hold SHALL give none.

#### Scenario: A linked settings file

- **WHEN** the settings file of a module is a link, which Endstate does not follow
- **THEN** `warnings[]` has one `settings_not_saved` for that module

#### Scenario: The person left the module out

- **WHEN** `--exclude` names that module or its only app
- **THEN** no warning names the module

#### Scenario: Nothing is lost

- **WHEN** every source answers and the computer has no settings of a module
- **THEN** `warnings[]` has no warning about a source or about that module

### Requirement: An entry that could not be placed names its package

On Linux, a capture SHALL give each entry of `discovery.unresolved[]` whose package it knows that package in `package`, in the form of `excludeId`, and SHALL say in `inSave` whether the save holds it as an app or in its list of distribution packages. It SHALL ask the package manager of the distribution who owns the file of a menu entry. When it does not know the package, both fields SHALL be absent.

#### Scenario: The menu entry of a distribution package

- **WHEN** the package `example-notes` owns a menu entry, and the save lists it as a distribution package
- **THEN** `package` of the entry is `dnf:example-notes` on Fedora, and `inSave` is `true`

#### Scenario: The save holds another copy

- **WHEN** a program is there from the distribution and from Nix, and the save holds the copy from Nix
- **THEN** `package` is the `excludeId` of the app from Nix, and `inSave` is `true`

#### Scenario: The person left the package out

- **WHEN** `--exclude` names the package of the entry
- **THEN** `package` names it, and `inSave` is `false`

#### Scenario: Nobody owns the menu entry

- **WHEN** no package owns the file, or the package manager does not answer
- **THEN** the entry has neither `package` nor `inSave`
