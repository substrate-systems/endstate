## ADDED Requirements

### Requirement: A capture keeps no address with a login

Capture SHALL write no address that holds a password or a token: neither as the user information before the host, nor in the query or the fragment. It SHALL apply one reading rule to the address of a package, to a Home Manager flake or configuration, and to every text of recorded Home Manager settings. It SHALL apply that rule also to what `--update` takes over from an earlier capture. A plain user name without a password, such as `git@`, SHALL stay.

#### Scenario: A package from an address with a password

- **WHEN** an installed package comes from an address with a user name and a password
- **THEN** the setup file has no entry for the package
- **AND** one warning `input_provenance_unavailable` names the package and not the address

#### Scenario: A token in the query

- **WHEN** the address has a query value whose name stands for a token, a key or a password
- **THEN** capture treats it like an address with a password

#### Scenario: A plain user name

- **WHEN** a package comes from `ssh://git@host/owner/tool`
- **THEN** the setup file keeps the package with that address

#### Scenario: The installed package stays the same package

- **WHEN** an apply asks for the address that an installed package came from, and that address holds a login
- **THEN** the package counts as installed

### Requirement: A capture names what it leaves out for its address

Capture SHALL leave the package or the Home Manager declaration out and report it with the warning `input_provenance_unavailable`. Of recorded Home Manager settings, only the program, the file or the field that holds the address SHALL be left out. The warning SHALL name what was left out. The setup file, the metadata, the result, the events and the warning SHALL NOT hold the address. A capture that left something out for this reason SHALL be marked as additive only.

#### Scenario: An update of an earlier capture

- **WHEN** `capture --update` reads a manifest that has an address with a password
- **THEN** the new setup file does not have it, and the warning names the package

#### Scenario: One program of the recorded settings

- **WHEN** the recorded Home Manager settings of one program hold an address with a token
- **THEN** the other settings are captured and the warning names that program
