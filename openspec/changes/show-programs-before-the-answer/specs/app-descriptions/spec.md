## ADDED Requirements

### Requirement: A row says in one line what the app is

With `--json`, a row of `capture`, `scan`, `profile inspect`, `plan` and `apply --dry-run` SHALL have `description` when the engine knows one, and then `descriptionBy`. The engine SHALL take its own words first, then those of the app's Winget package, then what the computer says itself. It SHALL ask no server.

#### Scenario: An app that Chocolatey installed

- **WHEN** a module names one Winget package and a Chocolatey package, and the app came from Chocolatey
- **THEN** the row has the description of the Winget package, with `descriptionBy` `package`

#### Scenario: A module with two Winget packages

- **WHEN** nothing says which of the two packages the app is
- **THEN** the row has the summary of the Chocolatey package, or no description

### Requirement: A missing description costs nothing else

A catalogue file with descriptions that is absent or damaged SHALL change nothing but the descriptions. The engine SHALL read it once per run, and only for an answer that has descriptions.

#### Scenario: A damaged file

- **WHEN** the file with the descriptions of the packages cannot be read
- **THEN** the command succeeds, and the rows have no description from it
