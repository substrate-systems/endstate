## ADDED Requirements

### Requirement: A registry-import file has one reading

Before anything is written, the engine SHALL check that a `registry-import` file has only keys inside its declared target, and SHALL refuse a file that the importing program could read in another way. That is a file with a carriage return without a line feed, a NUL, an end-of-file character or a byte order mark inside the text, with a key section behind another character that can end a line, or with a key section inside a continued value. The restore, its preview and the staging of a revert SHALL apply the check. A copy that Windows itself exported for a revert can hold any character in a value; there the engine SHALL refuse only a key section behind an ambiguous line end.

#### Scenario: File that Windows exported

- **WHEN** a `registry-import` file has CRLF line ends and only keys inside its target
- **THEN** the restore imports it

#### Scenario: Ambiguous line end

- **WHEN** a `registry-import` file has a carriage return that no line feed follows
- **THEN** the restore and its preview fail with an error that names the character and the line
- **AND** nothing is written

#### Scenario: Copy of a value with such a character

- **WHEN** a revert puts back a copy in which a text value has a carriage return without a line feed
- **THEN** the revert imports it, as long as no key section follows that character
