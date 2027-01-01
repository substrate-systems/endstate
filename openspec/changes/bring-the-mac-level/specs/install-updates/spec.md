## ADDED Requirements

### Requirement: Homebrew updates what the person saw

On macOS, `install-updates` SHALL update formulae and casks through Homebrew. It SHALL start nothing when Homebrew offers another version than the row, and the row SHALL then be `failed` with `not_offered`. It SHALL call an app updated only when the list of installed packages has the new version. `commands.install-updates` SHALL advertise the command on macOS.

#### Scenario: One cask and one formula

- **WHEN** both have an update, and the person installs them
- **THEN** both rows are `updated` with the version that is there now

#### Scenario: Another version in between

- **WHEN** the person saw version 2.6, and Homebrew offers 2.7 now
- **THEN** nothing starts, and the row is `failed` with `not_offered`

### Requirement: An update of a cask starts only when each step is known

Endstate SHALL have a list of the parts and steps of a cask that it knows. `install-updates` SHALL start nothing for a cask with another one, and nothing for a cask without a readable note of Homebrew about what is installed. The row SHALL be `failed` with `update_by_hand`. For what is installed those notes SHALL count, and not the newest definition alone.

#### Scenario: A step that Homebrew does not show

- **WHEN** the cask has a step in Ruby, or a kind of step that Endstate does not know
- **THEN** nothing of the app is downloaded, stopped or removed, and the next app goes on

#### Scenario: The new version has another name

- **WHEN** the installed app is "Maps 4.0.app" and open, and the newest definition names "Maps 4.1.app"
- **THEN** the row is `skipped` with `app_open`

### Requirement: An open app of a Mac is not updated

On macOS, `install-updates` SHALL skip an open app of a cask with `app_open`, SHALL look again between the download and the update, and SHALL start nothing when that look has no answer. It SHALL tell Homebrew not to quit an app. An app is open when macOS names it among the open apps, or its main program runs. Login helpers, widgets and services SHALL NOT count. When only another part runs, or nobody knows the app, the event before the update SHALL say to close it first.

#### Scenario: The app is open

- **WHEN** macOS names the app of a cask among the open apps
- **THEN** the row is `skipped` with `app_open`, `canRetry` is true, and the app goes on running

#### Scenario: The app opens during the download

- **WHEN** the person opens the app while Homebrew downloads the update
- **THEN** the update does not start, and the row is `skipped` with `app_open`, however long the download took

#### Scenario: Nobody can look after the download

- **WHEN** macOS does not say after the download which apps are open
- **THEN** the update does not start, the row is `failed` with `update_failed`, and `canRetry` is true

#### Scenario: A launcher started the app

- **WHEN** the main program of the app is a script that became `java`, and macOS names the app among the open ones
- **THEN** the row is `skipped` with `app_open`

#### Scenario: Another part of the app runs

- **WHEN** a program in `Contents/Resources` of the app runs, and macOS does not name the app among the open ones
- **THEN** `open` is missing, and the message says to close the app first

#### Scenario: Only a helper runs

- **WHEN** the person has closed the app, and its helper from the login still runs
- **THEN** the app is updated

#### Scenario: A cask does not name its app

- **WHEN** the cask has an installer package, and nobody knows which app it brings
- **THEN** `open` is missing, and the message says to close the app first

### Requirement: The row says when macOS refuses

When macOS does not let Endstate change an app, the row SHALL be `failed` with `needs_app_permission`, and `canRetry` SHALL be true. Its message SHALL name the place in the system settings. An undo that fails for the same cause SHALL name it too.

#### Scenario: The permission is missing

- **WHEN** Homebrew says that App Management is not allowed
- **THEN** the message names App Management in Privacy & Security, and the next app goes on

### Requirement: An update that nobody can allow does not start

When an update certainly needs the password of an administrator, and nobody can type it in this run, `install-updates` SHALL start nothing for it. The row SHALL be `failed` with `needs_administrator`.

#### Scenario: An app with an installer package

- **WHEN** the cask has an installer package, and the run has no way to ask for the password
- **THEN** nothing of the app is downloaded, stopped or removed, and the next app goes on

#### Scenario: Another step that is always done by an administrator

- **WHEN** the cask has a script or a step that runs as an administrator, a keyboard layout, a part of the system or a certificate to delete, or a file is there that Homebrew deletes with the old version
- **THEN** the same holds as for an installer package

#### Scenario: A part of the app belongs to somebody else

- **WHEN** the account of the person may not replace the app, or a link of it that is there
- **THEN** the same holds as for an installer package

#### Scenario: The cask only ends a service

- **WHEN** the service can belong to an administrator
- **THEN** the update starts, and `permission` is `unknown`

#### Scenario: The update of a cask fails after its start

- **WHEN** Homebrew had begun the update when something failed, for whatever reason, and its list has the old version
- **THEN** the message names the version in Homebrew's list and asks the person to check that the app opens

### Requirement: Homebrew and its lists are fresh

The first question of `updates` SHALL let Homebrew update itself and its lists as often as Homebrew does by default, and fetch its own list of packages. A `HOMEBREW_NO_AUTO_UPDATE` of the person SHALL stay in force. Without a connection `updates` SHALL answer from the lists that are there. When the time of `updates` ends first, Homebrew SHALL finish its own update.

#### Scenario: Nobody uses a terminal

- **WHEN** Homebrew last fetched its list a month ago, and an app has a new version since
- **THEN** `updates` names it

#### Scenario: The person updates Homebrew by hand

- **WHEN** `HOMEBREW_NO_AUTO_UPDATE` is set, and the list of another tap names no update for its package
- **THEN** the package is in `notChecked` with `list_not_refreshed`

#### Scenario: The update of Homebrew takes long

- **WHEN** Homebrew still updates itself when the time of `updates` ends
- **THEN** the source is `failed` with `timed_out`, Homebrew goes on to its end, and the next `updates` answers
