## ADDED Requirements

### Requirement: A program without a package is present when the uninstall list proves it

On Windows, when the uninstall list has the saved key and publisher, or another entry of the app as below, `plan` and `apply` SHALL report the app as present, with its version if known. `verify` SHALL check any declared version and pass when it matches or none is declared. Without such an entry the app SHALL stay skipped. A row with a note or a suggestion SHALL keep it. Nothing SHALL install for such an app. The counts and events SHALL agree with the rows.

#### Scenario: A save is opened on the computer that it came from

- **WHEN** a save has a program without a package, and the uninstall list has its key and publisher
- **THEN** `apply --dry-run` reports it `present` with reason `already_installed` and the version that is here

#### Scenario: The installed version differs from the pin

- **WHEN** a program found by its uninstall entry has a known installed version different from its declared version
- **THEN** `verify` SHALL report `version_drift` with the installed and expected versions

#### Scenario: The installed version cannot be determined

- **WHEN** a program found by its uninstall entry declares a version and its installed version cannot be determined
- **THEN** `verify` SHALL report a skip with reason `version_unknown` and the expected version

#### Scenario: Another program has the same name

- **WHEN** the uninstall list has an entry with the name of the program, and with another key and another publisher, or with the key that a game store or a browser gives a game or a web page
- **THEN** the program stays `skipped` with reason `no_package_identity`
- **AND** so does a program that no module knows, when only the key or only the publisher is another one

#### Scenario: Another installer wrote the entry of the app

- **WHEN** a module knows the program, and the uninstall list has its name under another key, with the saved publisher, one that the catalogue has for the app, or none
- **THEN** the program is `present` with reason `already_installed`, because it has the settings of that module; the change `save-settings-of-apps-without-a-package` needs this to give them back

#### Scenario: The maker has a new name

- **WHEN** a module knows the program, and the uninstall list has its name and its key with another publisher
- **THEN** the program is `present` with reason `already_installed`

#### Scenario: The person left the app out

- **WHEN** the row has a note that names the left-out app, and the program is on this computer
- **THEN** the row stays `skipped` with its note
