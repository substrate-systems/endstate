## ADDED Requirements

### Requirement: A save has no check for a settings file that it lacks

A capture SHALL copy a `file-exists` check of a module into the save only when the check is not for a settings file, or when the save holds the file and a restore entry of the module writes it to that path. A settings file is a path in the folders of a person that is no program, or a path that the module restores, captures or withholds.

#### Scenario: Optional settings file is absent

- **WHEN** a module checks for a settings file that the source computer does not have, and the save holds another file of the module
- **THEN** the save has no check for that settings file

#### Scenario: Program

- **WHEN** a module checks for a program file
- **THEN** the save has that check
