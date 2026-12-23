## ADDED Requirements

### Requirement: A registry file is imported as it was read

The engine SHALL read the file of a `registry-import` entry once, SHALL check that each key that it read lies inside the declared target, and SHALL import a file that it writes from what it read, never the source itself. That file holds text as bytes, so each program finds the same keys and values in it. A preview SHALL read and check the file in the same way.

#### Scenario: Value with the text of a settings file

- **WHEN** a value of the file is text with a line `[section]` in it
- **THEN** the restore imports that value with the same text, and no key named `section`

#### Scenario: Key outside the target

- **WHEN** the file has a key outside the declared target
- **THEN** the restore and its preview fail with an error that names the key
- **AND** nothing is written

#### Scenario: The source changes during a restore

- **WHEN** another program changes the source after the engine read it
- **THEN** the restore imports what the engine read

### Requirement: A registry file has one meaning

The engine SHALL import a registry file only when it can be read in one way. The file is UTF-16LE with a byte order mark, or UTF-8 without a zero. It has the header line, and then only keys, values, comments and blank lines. No name of a key or a value has a line break or a similar character. The error SHALL name the line or the name. A text value SHALL be free to hold any character.

#### Scenario: File that Windows exported

- **WHEN** `reg.exe` made the file, no name in it has a line break or a similar character, and its keys are inside the target
- **THEN** the restore imports it

#### Scenario: Line that is no part of a registry file

- **WHEN** a line of the file is no key, value, comment or blank line
- **THEN** the restore and its preview fail with an error that names the line
- **AND** nothing is written

### Requirement: A restore needs a copy of the key that revert accepts

After a restore copied the key that it replaces, and before it writes, it SHALL read that copy with the same step as `revert` and its preview, and SHALL fail when that step fails.

#### Scenario: Text with a section in the present key

- **WHEN** the present key has a text value with a line `[section]`
- **THEN** the restore imports the file, and `revert` gives the key that value again

#### Scenario: Name that no registry file can hold

- **WHEN** a value of the present key has a line break in its name
- **THEN** the entry fails, and nothing is written
