## ADDED Requirements

### Requirement: Locking is a person's choice
`capture` SHALL always write a readable ZIP container. Only `lock` SHALL write a locked save, as a new file. The engine and the app SHALL NOT require a password for a save or lock one unasked.

#### Scenario: No password by default
- **WHEN** a person saves a computer and chooses no password
- **THEN** the save is a ZIP file that any archiver opens

#### Scenario: Locking keeps the source
- **WHEN** `lock --from a.endstate --out b.endstate` succeeds
- **THEN** `a.endstate` is unchanged
- **AND** the result names it as a copy that is still readable

#### Scenario: The output exists
- **WHEN** `--out` of `lock` or `unlock` names an existing file, also the source
- **THEN** the command fails and changes no file

### Requirement: A locked save is an age file with a password
A locked save SHALL be a binary `age-encryption.org/v1` file with one scrypt recipient, and its content SHALL be the unchanged ZIP container. The engine SHALL recognise it by its first line and not by its name.

#### Scenario: Same bytes after unlocking
- **WHEN** a save is locked and then unlocked with the same password
- **THEN** the result is identical to the first file byte for byte

#### Scenario: Another program opens it
- **WHEN** an independent age program gets the file and the password
- **THEN** it returns the ZIP container

#### Scenario: The file asks for too much work
- **WHEN** a received file states a higher scrypt cost than the engine accepts
- **THEN** `unlock` refuses it before it spends that memory

### Requirement: The password enters only through standard input
`lock` and `unlock` SHALL read the password as one line of UTF-8 from standard input, without its line ending. At a terminal they SHALL ask for it without showing it, and `lock` SHALL ask twice. `lock` SHALL refuse fewer than 12 characters. The password SHALL NOT appear in an argument, environment variable, output, event, error, log or file.

#### Scenario: Password from the app
- **WHEN** the app starts `lock` and writes the password to its standard input
- **THEN** the process arguments and all output of the run do not hold the password

#### Scenario: Password given as an option
- **WHEN** a person adds `--password` with a value
- **THEN** the command fails and does not repeat the value

#### Scenario: Accented letters from two systems
- **WHEN** the same password arrives composed on one system and decomposed on another
- **THEN** both open the save

### Requirement: Nothing is written before the whole file is checked
`unlock` SHALL authenticate the whole file including its end, and check that the content is a save within the limits for received saves, before it writes any file. The output SHALL appear in one step.

#### Scenario: Changed content
- **WHEN** one byte of the encrypted content was changed, or two parts changed places
- **THEN** `unlock` fails with the error for a damaged save
- **AND** no file was written, not even a temporary one

#### Scenario: Cut file
- **WHEN** the end of the file is missing, also exactly at the border of a part
- **THEN** `unlock` fails with the error for a damaged save and writes nothing

#### Scenario: The content is no save
- **WHEN** the password is right and the content is not a save
- **THEN** `unlock` fails and writes nothing

### Requirement: A wrong password has its own error
`unlock` SHALL report `SAVE_PASSWORD_WRONG` when the password does not open the key of the file. Its text SHALL also name damage as a possible cause. Nothing SHALL be written.

#### Scenario: Wrong password
- **WHEN** the password is wrong
- **THEN** the error is `SAVE_PASSWORD_WRONG` and the person can try again at once

#### Scenario: Changed key part
- **WHEN** the salt or the wrapped key in the header was changed
- **THEN** the error is the same, and its text says that the file may be damaged

### Requirement: Other commands refuse a locked save
Every command that reads a save, except `unlock` and `files`, SHALL fail with `SAVE_LOCKED` for a locked one, before it changes anything. The text SHALL say that the save is not damaged and name `unlock`. No command SHALL wait for a password that nobody was asked for.

#### Scenario: Apply on a locked save
- **WHEN** `apply --manifest <locked save>` runs
- **THEN** it ends at once with `SAVE_LOCKED`
- **AND** no app is installed and no setting is changed

#### Scenario: Upload of a locked save
- **WHEN** `backup push --profile <locked save>` runs
- **THEN** it fails with `SAVE_LOCKED` and uploads nothing

#### Scenario: Locked setup beside documents
- **WHEN** `files copy --setup <locked save>` runs
- **THEN** the documents and the unchanged locked file arrive on the disk
- **AND** the result says that the setup holds no note about the documents

### Requirement: The person learns the consequences before locking
Before `lock` runs, the app SHALL say that nobody can open the file without the password and that Endstate cannot reset it. At a terminal, `lock` SHALL say the same before it asks. The app SHALL also say that the password does not cover documents on a disk when the save goes along with them.

#### Scenario: Before the password
- **WHEN** a person chooses to lock a save
- **THEN** the warning stands beside the password fields, before the file is written

#### Scenario: Save together with documents
- **WHEN** a locked save goes to a disk with photos and documents
- **THEN** the screen says that anybody with the disk can open those files

### Requirement: Capture names what can hold private text
`capture` SHALL report `privateContent[]` with each app that has saved files which can hold private text, and a reason code. It SHALL include kept settings that the engine cannot check. No client SHALL present an empty list as proof that a save holds nothing private.

#### Scenario: A suggestion that can be declined
- **WHEN** `privateContent[]` is not empty
- **THEN** the app names the apps and suggests a password
- **AND** the person can go on without one

#### Scenario: Logins stay out
- **WHEN** a file is known to hold a login
- **THEN** it is left out of the save, also when the person chooses a password

### Requirement: Reading is released before writing
A release that can `unlock` SHALL be public before the release that offers `lock`. The capabilities of the engine SHALL name both commands separately, and the app SHALL offer only what its engine names.

#### Scenario: Engine that only reads
- **WHEN** the engine names `unlock` and not `lock`
- **THEN** the app opens locked saves and offers no password when saving
