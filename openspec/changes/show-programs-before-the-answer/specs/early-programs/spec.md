## ADDED Requirements

### Requirement: A run names the installed programs before the package managers answer

On Windows with events, `capture` and `scan` SHALL send an `installed-app` event for each program that the uninstall list names with a publisher, without waiting for a package manager or for another run. All names SHALL come before the first icon. A later event with the same name SHALL replace the earlier one. No such event SHALL come after the first `item` event of a capture, or after the answer.

#### Scenario: Winget is slow

- **WHEN** a person saves a computer and Winget has not answered yet
- **THEN** the events name the programs of the uninstall list
- **AND** an event with the icon follows for each program whose icon was read in time

#### Scenario: The list of the apps of this computer

- **WHEN** a person looks at the apps of this computer and Winget has not answered yet
- **THEN** the events of `scan` name the programs of the uninstall list

#### Scenario: Another run has the package managers

- **WHEN** the run waits for another run
- **THEN** the events name the programs all the same
- **AND** they do not end the wait

### Requirement: Early programs are no result

The answer, its counts and the save SHALL be the same with and without the early events. A run SHALL read the uninstall list after the package managers have answered.

#### Scenario: A program that belongs to a package

- **WHEN** an early program turns out to belong to a package of Winget
- **THEN** the answer has it once, under its package

### Requirement: Early events tell nothing that the answer holds back

A capture SHALL send no `installed-app` event with `--portable`, `--share`, `--sanitize` or `--only`, or when Winget is not among the selected package managers. A program whose name, version or maker holds an address with a login SHALL have no event.

#### Scenario: A file for others

- **WHEN** a person makes a file with `--share`
- **THEN** no event names a program of the uninstall list

#### Scenario: A login in a name

- **WHEN** the uninstall list has a program whose name holds an address with a password
- **THEN** no event names it
