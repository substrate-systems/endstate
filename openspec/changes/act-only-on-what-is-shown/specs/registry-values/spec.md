## ADDED Requirements

### Requirement: A registry-import file hides no key

Before anything is written, the engine SHALL check that a `registry-import` file has only keys inside its declared target, and SHALL refuse a file in which the importing program could find a key that the check does not see. That is a file with the bracket and hive name of a key section anywhere but at the start of a line or in a comment line, or with a key section inside a continued value. The restore, its preview and the staging of a revert SHALL apply the check.

#### Scenario: Key section behind an ambiguous line end

- **WHEN** a `registry-import` file has a key section after a carriage return that no line feed follows, or after a value on the same line
- **THEN** the restore and its preview fail with an error that names the line
- **AND** nothing is written

### Requirement: A registry-import file can hold any other text

A value of a `registry-import` file SHALL be free to hold any text and character that hides no key, because Windows exports it as it is.

#### Scenario: File that Windows exported

- **WHEN** a `registry-import` file has CRLF line ends and only keys inside its target
- **THEN** the restore imports it

#### Scenario: Value with such a character

- **WHEN** a text value of the file, or of the copy that a revert puts back, has a carriage return without a line feed
- **THEN** the engine imports it, as long as the value does not hold the bracket of a key

### Requirement: A restore needs a copy of the key that revert accepts

A restore SHALL fail before it writes when `revert` would refuse the copy of the key that it replaces.

#### Scenario: Copy that revert would refuse

- **WHEN** the key that a restore replaces has a value that holds the bracket of a key
- **THEN** the entry fails, and nothing is written
