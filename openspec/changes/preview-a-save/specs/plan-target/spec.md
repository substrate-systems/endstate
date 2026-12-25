## ADDED Requirements

### Requirement: Plan can answer for a named system

`plan --target <os>` SHALL accept `windows`, `linux` or `darwin`. It SHALL answer for a computer with that system, on which Endstate's installers work and no app of the file is installed. The result SHALL repeat the system in `target`. Another value SHALL fail with `MANIFEST_VALIDATION_ERROR`. A missing catalogue SHALL fail with `MODULE_CATALOG_UNAVAILABLE`. The engine SHALL list `--target` in `commands.plan.flags`.

#### Scenario: The answer agrees with the other system

- **WHEN** `plan --target linux` on Windows and `plan` on such a Linux computer, whose distribution offers the native packages, read the same file
- **THEN** both give the same installs, skips, reasons and mappings, apart from `mapping.native`

#### Scenario: No answer is possible

- **WHEN** one run names `example-os`, and another cannot load the catalogue
- **THEN** the first fails with `MANIFEST_VALIDATION_ERROR`, and the second with `MODULE_CATALOG_UNAVAILABLE`

### Requirement: The answer uses nothing of this computer

With `--target`, `plan` SHALL read only the file, the choices and the catalogue. It SHALL NOT query this computer, use the network, restore or write. It SHALL check the file as it does without the option, and SHALL NOT unpack it.

#### Scenario: This computer has the program and the value

- **WHEN** the target is the current system, and this computer has an app of the file and the value of its saved preference
- **THEN** the app has `plannedAction: "install"`, and the preference has the status `drift`

#### Scenario: A damaged file

- **WHEN** a received file fails a check of `plan`
- **THEN** `plan --target` fails with the same error and writes nothing

### Requirement: Packages without a row are listed

`plan` SHALL list in `unmapped` the distribution packages that the catalogue does not explain, and in `dependencies` those that other programs bring. It SHALL do so with and without `--target`.

#### Scenario: A library and an unknown program

- **WHEN** a file made on Linux holds a library and a program that the catalogue does not know
- **THEN** `dependencies` holds only the library and `unmapped` holds only the program

### Requirement: Restore entries without a module are named

`plan` SHALL give one `restore_without_module` warning when `apply` with restore on would run restore entries that name no module. The warning SHALL state their number and every destination as the file writes it: the target path, or the registry key and value name. It SHALL NOT state the saved value. This SHALL apply with and without `--target`, for the system of the answer.

#### Scenario: One of two entries runs on Linux

- **WHEN** a file that names no source system holds two restore entries without a module, one for `~/.example` and one for a registry value
- **THEN** `plan` on Linux and `plan --target linux` both warn with the number 1 and `~/.example`

### Requirement: An app that the person installs has a row

An app with `manual.verifyPath` and no package for the system SHALL have a row with `driver: "manual"` in `plan` on every system, unless the file comes from another system. When the path is absent, `plannedAction` SHALL be `install`. `plan` SHALL NOT look for a path on a network share, and SHALL skip that app with the reason `network_path_not_checked`. With `--target`, `plan` SHALL NOT look for any path and SHALL count it as absent.

#### Scenario: A manual app on Linux

- **WHEN** a file from Linux holds such an app, and `plan` runs on a Linux computer without the path
- **THEN** the app has a row with `driver: "manual"` and `plannedAction: "install"`
- **AND** `plan --target linux` gives the same row on a computer that has the path

### Requirement: Native packages are not promised

With the target `linux`, an app that Endstate installs there only through the distribution's package manager SHALL be skipped with the reason `native_preview_required`. Its row SHALL NOT have `mapping.native`.

#### Scenario: Tailscale

- **WHEN** a file from Windows holds Tailscale and the target is `linux`
- **THEN** its row has `plannedAction: "skip"` and the reason `native_preview_required`

### Requirement: The answer says what happens to saved files

With `--target`, `modules[]` SHALL have one row for each module with saved files, registry values or desktop settings. The row SHALL have `moduleId`, `displayName`, the IDs of its rows of `actions[]` in `appIds`, and `files`. On another system `files` SHALL be `stays`. On the system of the save it SHALL be `by_hand` without a restore entry, `unknown` when the file cannot decide it, and `restored` otherwise.

#### Scenario: Two systems and two modules

- **WHEN** a file from Windows holds plain files of two modules, and only the first has restore entries
- **THEN** `files` for `windows` is `restored` for the first and `by_hand` for the second
- **AND** `files` for `linux` is `stays` for both

#### Scenario: Only the distribution's list names the app

- **WHEN** a file holds files of a module, and its app is only in the list of distribution packages
- **THEN** `appIds` holds the `id` of the app's row in `actions[]`

### Requirement: Uncertain files are not promised

On the system of the save, `files` SHALL be `unknown` for a config set. It SHALL also be `unknown` when the files need an installed copy and the app does not install. The same applies when an older file does not say what restores them. Files with a fixed place SHALL keep their value when their app is skipped. For a file that names no source system, `files` SHALL be `unknown` on every target.

#### Scenario: A file without a source system

- **WHEN** a file that names no source system holds plain files of a module with restore entries
- **THEN** its row has `files: "unknown"` for `windows`, `linux` and `darwin`

#### Scenario: Config sets

- **WHEN** a file from Linux holds a config set of an app that installs and a desktop setting, and the target is `linux`
- **THEN** both rows have `files: "unknown"`, and `appIds` of the desktop setting is empty

#### Scenario: Two skipped apps

- **WHEN** two apps are skipped on the system of the save, and only the files of the first have a fixed place
- **THEN** `files` is `restored` for the first and `unknown` for the second

### Requirement: The answer says which preferences arrive

With `--target`, `settings[]` SHALL have one row for each saved preference. Its status SHALL be `drift` when `apply` with restore on would write it there, also when that needs the app's install first. Every other row SHALL have the `reason` that `plan` gives there. A preference SHALL NOT arrive with a substitute.

#### Scenario: One of two preferences has a place

- **WHEN** an app installs, and only one of its two saved preferences has a place on the target
- **THEN** that one has the status `drift`, and the other has the reason `setting_unavailable`

#### Scenario: The default browser on Linux

- **WHEN** a file makes a browser the default, and that browser installs on the target `linux`
- **THEN** the preference has the status `drift`

#### Scenario: The person must act first

- **WHEN** a file holds a default browser for the target `windows`, and a preference that needs a playback device for `linux`
- **THEN** the first has the reason `choose_in_system_settings`, and the second has `choose_playback_device`

#### Scenario: The app does not install yet

- **WHEN** one app waits for consent, another has only suggestions, and both have a preference with a place on the target
- **THEN** both preferences have the reason `setting_owner_unavailable`
- **AND** only the first gets the status `drift` when `--choices` accepts both
