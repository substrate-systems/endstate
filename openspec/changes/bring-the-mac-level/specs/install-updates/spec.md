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

On macOS, `install-updates` SHALL skip an open app of a cask with `app_open`, and SHALL never let Homebrew end an app. When nobody can say whether it is open, the event before the update SHALL say to close it first.

#### Scenario: The app is open

- **WHEN** a program inside the app of the cask runs
- **THEN** the row is `skipped` with `app_open`, `canRetry` is true, and the app goes on running

#### Scenario: The app opens after the look

- **WHEN** the person opens the app while Homebrew downloads the update
- **THEN** Homebrew does not end it

### Requirement: The list of Homebrew is fresh

`updates` SHALL let Homebrew fetch its list of packages before it asks for updates, and SHALL leave Homebrew itself as it is. Without a connection it SHALL answer from the list that is there.

#### Scenario: Nobody uses a terminal

- **WHEN** Homebrew last fetched its list a month ago, and an app has a new version since
- **THEN** `updates` names it
