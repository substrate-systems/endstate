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
- **THEN** the save has the warning `inventory_union_skipped`
- **AND** `readSources` does not hold `uninstall_list`, and `scan` gives it the status `not_checked`
