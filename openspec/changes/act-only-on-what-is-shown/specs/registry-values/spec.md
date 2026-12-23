## ADDED Requirements

### Requirement: A registry-import file hides no key

Before anything is written, the engine SHALL check that a `registry-import` file has only keys inside its declared target, and SHALL refuse a file in which the importing program could find a key that the check does not see. That is a file with a key section behind a character that only some readers take as the end of a line, such as a carriage return without a line feed, a NUL, an end-of-file character or a byte order mark, or with a key section inside a continued value. The restore, its preview and the staging of a revert SHALL apply the check. A value SHALL be free to hold any such character, because Windows exports it as it is.

#### Scenario: File that Windows exported

- **WHEN** a `registry-import` file has CRLF line ends and only keys inside its target
- **THEN** the restore imports it

#### Scenario: Key section behind an ambiguous line end

- **WHEN** a `registry-import` file has a key section after a carriage return that no line feed follows
- **THEN** the restore and its preview fail with an error that names the line
- **AND** nothing is written

#### Scenario: Value with such a character

- **WHEN** a text value of the file, or of the copy that a revert puts back, has a carriage return without a line feed
- **THEN** the engine imports it, as long as no key section follows that character
