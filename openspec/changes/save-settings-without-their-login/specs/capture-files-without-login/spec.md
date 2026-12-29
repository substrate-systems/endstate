# capture-files-without-login

## ADDED Requirements

### Requirement: A module can state how a file is saved without its login

A module SHALL be able to state in `secrets.withoutLogin` a rule for a file that both `secrets.files` and `capture.files` name with the same text. A capture SHALL parse the file, apply the rule to the parsed content and write a new file into the save. It SHALL NOT change the file on the computer, and SHALL NOT copy it.

#### Scenario: The settings come and the login does not

- **GIVEN** a settings file with two folder pairs, one of them with a server address that has a password
- **WHEN** the person saves the settings of the app
- **THEN** the save has both pairs with their options
- **AND** the address has its server and its folder, and no password

#### Scenario: A rule that names no withheld file

- **WHEN** a module has a rule for a file that `secrets.files` or `capture.files` does not name
- **THEN** the module is refused

### Requirement: Only named content comes

An element, an attribute or a key that the rule does not list SHALL stay out of the save with all that is in it. When the rule is `complete`, such a name SHALL keep the whole file out. A comment, a processing instruction and other content that is no element, attribute or key SHALL NOT enter the save. The save says nothing about it.

#### Scenario: A login in a comment

- **GIVEN** a settings file with a password in a comment
- **WHEN** the person saves the settings
- **THEN** the save has the file without the comment

#### Scenario: An option that the module does not know

- **GIVEN** a rule that is `complete`
- **AND** a file with an element that the rule does not list
- **WHEN** the person saves the settings
- **THEN** the save does not have the file, and says so

### Requirement: Notes, commands and labels do not come

A note, a command and a label that a person typed SHALL stay out. The name of a folder and a filter SHALL come as the person typed them, when they pass the check for a login, because they are the settings themselves. Where the app takes only certain words in such a place, the rule SHALL be able to name them, and one of these SHALL come. An entry of a list SHALL come whole or not at all.

#### Scenario: A label that a person typed

- **GIVEN** a list of commands, in which an entry has a command of the app itself and a label that the person typed
- **WHEN** the person saves the settings
- **THEN** the save does not have the entry, and says so

#### Scenario: A folder and a filter that a person typed

- **GIVEN** a folder pair with the folder `C:\Photos of Ann` and the filter `*\private\*`
- **WHEN** the person saves the settings
- **THEN** the save has both as the person typed them

### Requirement: The new file is proved before it is saved

The engine SHALL apply the rule to its own result, and SHALL save the file only when that changes nothing. A value for which the rule has a form SHALL match that form. Every other value SHALL pass the engine's check for an address with a login. In every other case the file SHALL stay out whole.

#### Scenario: A spelling that the rule does not know

- **GIVEN** an address with a password in a spelling that no replacement matches
- **WHEN** the person saves the settings
- **THEN** the save does not have the file, and says so

#### Scenario: A file that is cut or in another format

- **WHEN** the file does not parse as the format of the rule, or is not in UTF-8, or is larger than a restore reads
- **THEN** the save does not have the file, and says so

### Requirement: A value that looks like a login keeps the file out

A value that has the form `name:something@place` after the change SHALL keep the file out. The kind of an address, a drive, and a port in a value that a form judged SHALL NOT count as such a name. A value that no form judged SHALL also keep the file out when it has a variable (`%NAME%`) with a colon and an `@` anywhere behind it.

#### Scenario: A variable has the first part of the address

- **GIVEN** a folder `%REMOTE%ann:kite7@files.example.com/photos`
- **WHEN** the person saves the settings
- **THEN** the save does not have the file, and says so

#### Scenario: A folder with an at sign

- **GIVEN** the folders `D:\Mail\ann@example.com` and `sftp://ann@files.example.com:222/photos@home`
- **WHEN** the person saves the settings
- **THEN** the save has both folders as they are

### Requirement: The original file stays withheld under every name

A file with a rule SHALL stay a withheld file for every other entry, link and name. Only the entry of `capture.files` with the text of the rule SHALL bring the new file.

#### Scenario: A second name of the file

- **GIVEN** a captured folder with a second name of the file, or a link to it
- **WHEN** the person saves the settings
- **THEN** the save has nothing of the file under that name

### Requirement: The save says what it holds and what it does not

When a rule took something out, `configModules[].warnings` SHALL have one sentence for the file, which names what the save holds and what it does not, and `reason` SHALL be `withheld`. For a name that the rule does not list, it SHALL say "settings that Endstate does not know". Only a time that the app writes itself SHALL have no words. When no setting was taken out, there SHALL be no sentence.

#### Scenario: One password was left out

- **WHEN** the save has the folder pairs without the password of a server
- **THEN** the entry of the app is `captured` with the reason `withheld`
- **AND** a warning says that the save holds the folder pairs, without the passwords of servers

#### Scenario: An option that the module does not list

- **GIVEN** a rule that is not `complete`
- **WHEN** the file has an option that the rule does not list
- **THEN** the warning says that the save does not hold settings that Endstate does not know

#### Scenario: Nothing was left out

- **WHEN** the file has no login and nothing else that the rule takes out
- **THEN** the entry has no warning and no reason for it

### Requirement: A setup says what to look at first

A rule SHALL be able to have a sentence in `setup`, for settings that can do harm on another computer or that replace a login there. `plan` SHALL give it as the warning `settings_need_a_look` when the save has the file and the settings of the app come. `apply`, `rebuild` and `restore`, also as a dry run, SHALL give it when they write the file. It SHALL come once and SHALL NOT change the outcome.

#### Scenario: Folder pairs come to a new computer

- **GIVEN** a save with the folder pairs of an app, whose rule has a sentence in `setup`
- **WHEN** the person looks at the setup and then runs it
- **THEN** the preview and the result each have the sentence once

#### Scenario: The pairs do not come

- **WHEN** the person leaves out the settings of the app, or the save does not have the file, or the computer has the same file already, also with a login that the rule takes out
- **THEN** the run does not have the sentence

### Requirement: A restore leaves a file that differs only in its login

An entry of the type `copy` SHALL write nothing when the rule, applied to the file of the computer, gives the saved file. The status SHALL be `skipped_up_to_date`, also in a preview. When the rule cannot read the file of the computer, or gives something else, the entry SHALL replace the file after a backup, as every other entry does.

#### Scenario: Only the password differs

- **GIVEN** a save with folder pairs, made without the password of a server
- **WHEN** the person restores it on the computer where the app has the same pairs with the password
- **THEN** the app still has the password, and there is no new backup

#### Scenario: The pairs differ

- **WHEN** the app of the computer has other pairs with a password
- **THEN** the saved pairs replace them after a backup
- **AND** the preview and the result say that the passwords go

### Requirement: An update keeps a file that a rule made

In an update, a file of the earlier save for which today's module has a rule SHALL stay in the save when the update does not read the module anew and the rule changes nothing in it. When the rule changes something in it, it SHALL be judged as a withheld file. When the update reads the module anew, the file of today SHALL replace it. When the rule keeps that file out, the save SHALL lose the earlier one too, and a warning SHALL name it.

#### Scenario: The app is not on this computer

- **GIVEN** an earlier save with the folder pairs of an app, made with the rule
- **WHEN** the person updates the save on a computer without the app
- **THEN** the save still has the folder pairs

#### Scenario: The file of today stays out

- **GIVEN** an earlier save with the folder pairs of an app, made with the rule
- **WHEN** the person updates the save, the file of today has an option that the rule does not know, and the update takes another settings file of the app
- **THEN** the save has no folder pairs, and a warning says that the earlier save had them

#### Scenario: Nothing of the app is taken

- **GIVEN** an earlier save with the only settings file of an app, made with the rule
- **WHEN** the person updates the save, and the rule keeps the file of today out
- **THEN** the save still has the earlier file, and a warning says so
