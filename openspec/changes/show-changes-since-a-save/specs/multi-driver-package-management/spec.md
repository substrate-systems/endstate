## ADDED Requirements

### Requirement: Only one run uses the package managers at a time

A command that can start a package manager SHALL wait while another command of the same user uses one. It SHALL hold the package managers from its first use to its last, and SHALL wait before it takes any other lock. A command inside another one SHALL NOT wait for it. This SHALL hold for the app, the terminal and the daily check, also with different state folders. An upload or a look for updates SHALL NOT make another command wait.

#### Scenario: Saving during a scan

- **WHEN** a person starts a save while a scan reads the package managers
- **THEN** the save starts its package managers after the scan has ended

#### Scenario: A scan during a setup

- **WHEN** a scan starts while a setup is between two installations
- **THEN** the scan waits until the setup has ended

#### Scenario: Undo during a setup

- **WHEN** a person starts `rollback` while a setup runs
- **THEN** `rollback` waits and does not fail at once

#### Scenario: The first run is killed

- **WHEN** the system ends a run that uses the package managers
- **THEN** a waiting run goes on without help

#### Scenario: A rebuild checks its own result

- **WHEN** `rebuild` applies and then verifies in one run
- **THEN** it does not wait for itself

### Requirement: A person sees that a run waits

A run that waits SHALL send one `waiting` event with `for` as `package-managers`, after its `phase` event. The person SHALL be able to stop it, and it SHALL then change nothing. `schedule run` SHALL wait at most one hour and SHALL then end with `PACKAGE_MANAGER_BUSY`, without a change to its stored result. When the engine cannot use the lock file, the run SHALL go on.

#### Scenario: Stopping while it waits

- **WHEN** a person cancels a setup that waits
- **THEN** no app is installed

#### Scenario: A long setup during the daily check

- **WHEN** a setup still runs one hour after the daily check started
- **THEN** the check ends with `PACKAGE_MANAGER_BUSY`
- **AND** `schedule status` shows the last completed result with its time

### Requirement: An app from Chocolatey does not hide other apps

On Windows, `capture` and `scan` SHALL take the uninstall entries of a Chocolatey package from the record that Chocolatey keeps for it. Only these entries SHALL belong to the package. When the record names none, or none that is still there, an entry with the name of the package SHALL belong to it, and SHALL give no fingerprint. Only a package without a readable record SHALL have an unknown relationship to the uninstall list. The package `chocolatey` itself SHALL count as one without entries.

#### Scenario: An app with its own installer beside Chocolatey

- **WHEN** a person has one app from Chocolatey, and one that they installed with its own installer
- **THEN** the save names both, and names neither of them twice

#### Scenario: A command-line tool from Chocolatey

- **WHEN** a Chocolatey package made no uninstall entry
- **THEN** the apps of the uninstall list are still in the save

#### Scenario: An app that was there before its package

- **WHEN** an app has an uninstall entry with the name of its package, and the record of Chocolatey names no entry
- **THEN** the save names the app once, with the source `chocolatey`

#### Scenario: An app that replaced its uninstall entry

- **WHEN** an app updated itself, and its new uninstall entry has the name of the package but is not the one in the record
- **THEN** the save names the app once, with the source `chocolatey`

#### Scenario: A record that cannot be read

- **WHEN** the record of one package is broken
- **THEN** an update adds no entry of the uninstall list that no package names, names them in `unreadApps`, and gives their number in `inventory_union_skipped`
- **AND** `readSources` holds `uninstall_list`, and `scan` gives it the status `succeeded`
- **AND** a new save without `--exclude` has every entry of the list

### Requirement: What Winget gave counts when a later answer fails

The engine SHALL read the list and the details of Winget apart, and SHALL ask for the names alone only when a package has none after the details. A failed later answer SHALL take nothing from an earlier one. Without details, `winget` SHALL count as read, with the warning `winget_details_unavailable`.

#### Scenario: A Winget without details

- **WHEN** Winget is older than 1.28 and does not know the option for the details
- **THEN** the save has each app of the list with its name, and the warning `winget_details_unavailable`

#### Scenario: A save that leaves apps out, with a Winget without details

- **WHEN** a new save has `--exclude`, or an update runs, and an entry of the uninstall list has the name of exactly one package of Winget
- **THEN** no warning says that the entry is missing, whether the save has the package or the person left it out
- **AND** `inventory_union_skipped` and `unreadApps` of the save name only the other entries that were not added

### Requirement: Each reading of Winget has an end

For each source, the list and the names alone SHALL have two minutes together, and the details five in `capture` and two in `scan`. A list that fails SHALL be tried up to three times, and the details and the names twice. A reading that ran out of time SHALL NOT be repeated. An error code of Winget SHALL count as a failure, also when Winget wrote text.

#### Scenario: The details take too long

- **WHEN** Winget gives its list, and the details run out of time
- **THEN** the save has each app of the list, and the details are asked for once

#### Scenario: A list that comes at the second try

- **WHEN** Winget writes a text and ends with an error code, and then gives its list
- **THEN** the save has each app of that list

### Requirement: No app gets the ID or the state of another one

The engine SHALL read each table of Winget by the columns of its heading, in every language. When it cannot say which ID a row has, it SHALL take none from that row. When a row can be an app of the setup, the engine SHALL ask Winget about that app alone.

#### Scenario: Another language of Windows

- **WHEN** Winget writes the headings of its table in another language
- **THEN** each app has its name, its ID and its version

#### Scenario: A version that looks like an ID

- **WHEN** a row has a version with a space and a dot in it, or no version at all
- **THEN** the ID of the app is the one in the column of the IDs

#### Scenario: An ID that Winget cut

- **WHEN** the list has the first letters of a long ID, and a setup file has an app with that ID
- **THEN** `plan` asks Winget about that app alone, and shows it as installed when Winget finds it

### Requirement: An app is missing only after Winget looked for it

An app of Winget SHALL count as missing only when Winget read the installed apps and searched the source of the app. Every other answer SHALL count as no answer. Without an answer, only the row of that app SHALL be `failed`, and nothing SHALL be installed for it. The engine SHALL ask Winget about each app of the Store that is not in the list of the Store.

#### Scenario: A source that Winget could not search

- **WHEN** Winget says that it could not search the source, and ends with the exit code for a missing app
- **THEN** `plan` shows the app as `failed` and not as missing, in every language of Winget

#### Scenario: Winget cannot read the installed apps

- **WHEN** Winget lists all apps twice and finds none on the computer
- **THEN** `plan` shows the apps as `failed` and not as missing

#### Scenario: The first run on a new computer

- **WHEN** Winget shows the agreements of the Store and then says that it finds no app of the Store
- **THEN** the apps of the Store count as missing, and `apply` installs them in this run

#### Scenario: An app that came from the Store

- **WHEN** the person installed an app in the Store, so the list of Winget does not name it
- **THEN** `verify` asks Winget about that app alone, and shows it as installed

#### Scenario: One app without an answer

- **WHEN** Winget fails when it is asked about one app, and answers about the others
- **THEN** only that app is `failed`

### Requirement: An empty Store of an older Winget is an answer

When Winget ends the list of the Store with the exit code for "no installed app", the engine SHALL read the list without a source. When that list has apps, the ones that it names from the Store SHALL be the list of the Store. A question about an app without an answer in two minutes, and a list without one in ten, SHALL count as a source that did not answer.

#### Scenario: The first run with an older Winget

- **WHEN** Winget ends the list of the Store with the exit code for "no installed app", and lists the other apps of the computer
- **THEN** the apps of the Store count as missing, and `apply` installs them in this run

#### Scenario: Winget hangs at an app

- **WHEN** Winget gives no answer about two apps in a row
- **THEN** the command goes on after a few minutes, and installs nothing for the apps without an answer

### Requirement: Only a missing Store is silent

Of the two sources of Winget, only a missing Store SHALL give no warning. A community source that is missing or forbidden SHALL give `winget_source_unavailable`. Another package manager that is not installed SHALL give no `capture_source_unavailable`.

#### Scenario: A computer without the community source

- **WHEN** Winget answers for the Store and has no community source
- **THEN** the save has the apps of the Store and the warning `winget_source_unavailable`
