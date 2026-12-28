## ADDED Requirements

### Requirement: A program without a package is present when the uninstall list proves it

On Windows, `plan`, `apply` and `verify` SHALL report an app that has no package as present, with its version, when the uninstall list has an entry with the saved key and publisher. Without such an entry the app SHALL stay skipped. A row with a note or a suggestion SHALL keep it. Nothing SHALL install for such an app. The counts and events SHALL agree with the rows.

#### Scenario: A save is opened on the computer that it came from

- **WHEN** a save has a program without a package, and the uninstall list has its key and publisher
- **THEN** `apply --dry-run` reports it `present` with reason `already_installed` and the version that is here

#### Scenario: Another program has the same name

- **WHEN** the uninstall list has an entry with the name of the program, and with another key or another publisher
- **THEN** the program stays `skipped` with reason `no_package_identity`

#### Scenario: The person left the app out

- **WHEN** the row has a note that names the left-out app, and the program is on this computer
- **THEN** the row stays `skipped` with its note
