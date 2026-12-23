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

#### Scenario: Text with a line feed

- **WHEN** a text has a line feed, which `reg.exe` writes in its export as a return and a line feed
- **THEN** the restore imports the text with the line feed alone

#### Scenario: Line that is no part of a registry file

- **WHEN** a line of the file is no key, value, comment or blank line
- **THEN** the restore and its preview fail with an error that names the line
- **AND** nothing is written

### Requirement: A restore needs a copy of the key that revert accepts

After a restore copied the key that it replaces, and before it writes, it SHALL take the same steps as `revert` up to the state that the copy gives back. It SHALL fail when a step fails, or when that state is not the present one. A preview SHALL decide in the same way, with a temporary copy that it removes.

#### Scenario: Text with a section in the present key

- **WHEN** the present key has a text value with a line `[section]`
- **THEN** the restore imports the file, and `revert` gives the key that value again

#### Scenario: Name that no registry file can hold

- **WHEN** a value of the present key has a line break in its name
- **THEN** the entry fails, and nothing is written

#### Scenario: Name too long for the names of a revert

- **WHEN** the target has a name of 215 characters, with or without a present key, `revert` needs 40 more for the names that it gives beside the key, and `reg.exe` exports no name of more than 254
- **THEN** the restore and its preview fail, and nothing is written

#### Scenario: Long name below the target

- **WHEN** the file has a key below the target with a name of 255 characters
- **THEN** the restore and its preview fail, and nothing is written

#### Scenario: Path that an export cuts off

- **WHEN** the path of the target, with the name of its hive, has 296 characters, of which `reg.exe` exports 295 and reports success
- **THEN** the restore and its preview fail, and nothing is written

### Requirement: The target of a registry file names one key

A `registry-import` entry SHALL name a key below `HKEY_CURRENT_USER`: `HKCU` or the long name in any case, a backslash, and the path, in which a slash separates names too and backslashes at the end do not count. The entry and its preview SHALL fail before anything is written for any other target, for an empty name or one with a blank at an end, and for `HKCU\Software` or `HKCU\Software\Classes` as a whole, which `revert` could not put back.

#### Scenario: Key directly below the hive

- **WHEN** an entry replaces the key `HKCU\Environment`, and `revert` runs
- **THEN** the key is the earlier one, and no other key stays beside it

#### Scenario: Slash or colon directly after the hive

- **WHEN** the target of an entry is `HKCU/Software/Vendor/App` or `HKCU:\Software\Vendor\App`
- **THEN** the restore and its preview fail with an error that names the target
- **AND** nothing is written

#### Scenario: Blank at the end of a name

- **WHEN** the target of an entry ends with a blank
- **THEN** the restore and its preview fail with an error that names the target
- **AND** nothing is written
