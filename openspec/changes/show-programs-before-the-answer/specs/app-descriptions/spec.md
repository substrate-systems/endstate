## ADDED Requirements

### Requirement: A row says in one line what the app is

With `--json`, a row of `capture`, `scan`, `profile inspect`, `plan` and `apply --dry-run` SHALL have `description` when the engine knows one, and then `descriptionBy`. The engine SHALL take its own words first, then those of the app's Winget or Homebrew package, then what the computer says itself. An app that did not come from Winget and has none of them SHALL have the line of the only Winget package of its module. The engine SHALL ask no server.

#### Scenario: An app that Chocolatey installed

- **WHEN** a module names one Winget package and a Chocolatey package, and the Chocolatey package on the computer has no summary
- **THEN** the row has the description of the Winget package, with `descriptionBy` `package`

#### Scenario: Two programs with one name

- **WHEN** an app has the name of another program that a module knows, and its own package says what it is
- **THEN** the row has the line of its own package

#### Scenario: A module with two Winget packages

- **WHEN** nothing says which of the two packages the app is
- **THEN** the row has the summary of the Chocolatey package, or no description

#### Scenario: A Flathub app that is not installed

- **WHEN** a Linux computer has the list of its Flatpak remote, and the list has a summary that says what the app is
- **THEN** the row has the summary from that list, with `descriptionBy` `package`

#### Scenario: A local summary or comment says nothing about the app

- **WHEN** a local summary or desktop comment has no letters or numbers, is only a placeholder, or repeats the app's display name, package ID, or a dotted suffix of that ID
- **THEN** the engine skips that text and checks the next description source

### Requirement: A release has the descriptions of the public catalogues

The release build SHALL take one line for each app from the public catalogues of Winget and Homebrew into the archives, with their licences. When a catalogue does not answer, the archives SHALL have the list of the repository.

#### Scenario: A catalogue does not answer

- **WHEN** the build cannot fetch one of the catalogues
- **THEN** the release is built with the list of the repository, and the build gives a warning

### Requirement: A missing description costs nothing else

A catalogue file with descriptions that is absent or damaged SHALL change nothing but the descriptions. The engine SHALL read the descriptions once per run, and only for an answer that has descriptions.

#### Scenario: A damaged file

- **WHEN** the file with the descriptions of the packages cannot be read
- **THEN** the command succeeds, and the rows have no description from it
