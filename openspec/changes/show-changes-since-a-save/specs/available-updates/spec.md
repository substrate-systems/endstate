## ADDED Requirements

### Requirement: A person can see the updates that are offered now

`updates` SHALL list each installed app for which Winget, Chocolatey, Flatpak or Homebrew offers an update now. A row SHALL have the source and reference of the row in `scan`, the installed version in `version` and the offered one in `available`. An offered version that is not known SHALL be absent. `count` SHALL be the number of rows that are not held, not needed by Endstate and without a `reason`. `checkedAt` SHALL be the time of the answer. `commands.updates` SHALL advertise the command.

#### Scenario: Two updates

- **WHEN** Winget offers version 2.6.0 of an app with version 2.5.0, and Flatpak offers an update without AppStream data
- **THEN** both have a row and `count` is 2
- **AND** the Winget row has both versions, and the Flatpak row has no `available`

#### Scenario: Several versions installed

- **WHEN** Homebrew has versions 3.1 and 3.2 of a formula and offers 3.3
- **THEN** the row has `version` 3.2 and `available` 3.3

### Requirement: An app without a row in `scan` still has a name

A row in `updates` and in `notChecked` SHALL have the `name` of the app when the package manager says it. Otherwise the field SHALL be absent.

#### Scenario: An app that is newer than the last scan

- **WHEN** a person installs an app after `scan`, and Flatpak offers an update for it
- **THEN** its row has the `name` that Flatpak gives

### Requirement: Looking for updates changes nothing

`updates` SHALL NOT install, update or remove a program, and SHALL NOT update a package manager. It SHALL NOT ask for a password, for administrator rights or for an answer in the terminal. A manager that needs one of these SHALL count as failed. A manager MAY refresh its own list of packages.

#### Scenario: A manager wants administrator rights

- **WHEN** a package manager refuses the list without administrator rights
- **THEN** its status is `failed` with that reason, and no dialog opens

#### Scenario: Homebrew is out of date

- **WHEN** `updates` runs on a Mac with an old Homebrew
- **THEN** Homebrew itself stays as it is

### Requirement: Updates are looked for only when a person asks

Only a person's action SHALL start `updates`: opening the screen that shows updates, or typing the command. `schedule run`, `scan`, `verify` and `capture` SHALL NOT look for updates.

#### Scenario: The daily check

- **WHEN** `schedule run` runs
- **THEN** it asks no package manager for updates

### Requirement: Some updates are left out or held

Endstate itself and runtimes SHALL have no row. Apps that Endstate installed through Nix SHALL have no row, and their source SHALL have the status `with_endstate`. `msstore`, the sources of the distribution and the person's own Nix profile SHALL have the status `not_checked`. An app that the person told its package manager to keep SHALL have a row with `held` and SHALL NOT be in `count`.

#### Scenario: A pinned package

- **WHEN** a pinned Chocolatey package has a newer version
- **THEN** its row has `held`, and `count` does not include it

#### Scenario: Endstate has a newer version

- **WHEN** Winget offers a newer Endstate
- **THEN** the answer does not name Endstate

#### Scenario: Apps of the distribution

- **WHEN** a person has apps from dnf
- **THEN** the source `dnf` has the status `not_checked`
- **AND** the answer does not say that these apps update with Endstate or are up to date

### Requirement: A package manager that Endstate needs is not offered

An update of App Installer, which has Winget, or of Chocolatey SHALL have `neededByEndstate` `true`, and `count` SHALL NOT include it.

#### Scenario: A newer Chocolatey

- **WHEN** Chocolatey offers a newer version of itself
- **THEN** its row has `neededByEndstate`, and `count` does not include it

### Requirement: No answer is not the same as no update

A manager that fails, gives no answer in two minutes or gives an unreadable list SHALL have the status `failed` with a reason. The other managers SHALL still answer. The run SHALL succeed also when each manager fails.

#### Scenario: No internet

- **WHEN** the computer is offline
- **THEN** the status of each manager that needed the internet is `failed`
- **AND** the answer does not say that the apps are up to date

### Requirement: One remote that fails does not hide the others

When some remotes of Flatpak give no answer, `flatpak` SHALL have the status `failed` with the names of these remotes in `remotes`. The updates of the other remotes SHALL stay. Each app of a remote without an answer SHALL be in `notChecked` with the reason `remote_failed`.

#### Scenario: One of two remotes is offline

- **WHEN** one remote does not answer and another one offers an update
- **THEN** the update has a row, and `remotes` names the first remote
- **AND** the apps of the first remote are in `notChecked` with the reason `remote_failed`

### Requirement: An uncertain update is not counted

An app without a certain answer SHALL be in `notChecked` with a reason, not in `updates` and not in `count`. The reason SHALL be `not_offered` when no source has the package, and `no_version` when the installed version is not known. It SHALL be `updates_itself` when Homebrew leaves the update to the app.

#### Scenario: A package that no source offers

- **WHEN** Chocolatey finds an installed package in no source
- **THEN** the package is in `notChecked` with the reason `not_offered`

#### Scenario: Winget does not know the installed version

- **WHEN** Winget offers version 2.0 of an app whose installed version is `Unknown`
- **THEN** the app is in `notChecked` with the reason `no_version`, and `count` does not include it

#### Scenario: An app that updates itself

- **WHEN** Homebrew names a Cask as one that updates itself
- **THEN** the app is in `notChecked` with the reason `updates_itself`

### Requirement: A look for updates makes nobody wait

Every other command that wants the package managers SHALL stop a running `updates`, and SHALL start its own within two seconds. A manager that had not answered SHALL have the status `failed` with the reason `stopped`. `updates` SHALL ask its managers side by side. It SHALL wait for another command and SHALL NOT stop one.

#### Scenario: A save during the look

- **WHEN** a person starts a save while Winget still looks for updates
- **THEN** the save reads the apps within two seconds
- **AND** `updates` ends with the status `failed` for `winget` and the reason `stopped`

#### Scenario: A look during a save

- **WHEN** `updates` starts while a save reads the apps
- **THEN** `updates` waits, and the save is not disturbed
