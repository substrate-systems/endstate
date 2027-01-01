## ADDED Requirements

### Requirement: Homebrew updates what the person saw

On macOS, `install-updates` SHALL update formulae and casks through Homebrew. It SHALL start nothing when Homebrew offers another version than the row, and the row SHALL then be `failed` with `not_offered`. It SHALL call an app updated only when the list of installed packages has the new version. `commands.install-updates` SHALL advertise the command on macOS.

#### Scenario: One cask and one formula

- **WHEN** both have an update, and the person installs them
- **THEN** both rows are `updated` with the version that is there now

#### Scenario: Another version in between

- **WHEN** the person saw version 2.6, and Homebrew offers 2.7 now
- **THEN** nothing starts, and the row is `failed` with `not_offered`

### Requirement: An open app of a Mac is not updated

On macOS, `install-updates` SHALL skip an open app of a cask with `app_open`, and SHALL look again between the download and the update. It SHALL tell Homebrew not to quit an app. Only the main program of an app SHALL count, because a helper can run while the app is closed. When nobody can say whether the app is open, the event before the update SHALL say to close it first.

#### Scenario: The app is open

- **WHEN** the main program of the app of a cask runs
- **THEN** the row is `skipped` with `app_open`, `canRetry` is true, and the app goes on running

#### Scenario: The app opens during the download

- **WHEN** the person opens the app while Homebrew downloads the update
- **THEN** the update does not start, and the row is `skipped` with `app_open`

#### Scenario: A launcher started the app

- **WHEN** no program runs in `Contents/MacOS` of the app, and one runs in its `Contents/Resources`
- **THEN** the row is `skipped` with `app_open`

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
