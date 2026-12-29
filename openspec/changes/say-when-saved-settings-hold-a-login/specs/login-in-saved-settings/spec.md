# login-in-saved-settings

## ADDED Requirements

### Requirement: A save says when settings hold an address with a login

When a settings file in a new save has an address with a login in it, the capture SHALL give one sentence for the app. The sentence SHALL name the app, SHALL say how many of its files have one, SHALL give the place that the module has for the first of them, and SHALL say to keep the save private or to take the login out and save again. The capture SHALL NOT leave out or change anything because of it.

#### Scenario: The address of a proxy

- **GIVEN** a settings file that a module saves whole
- **AND** an address in it with a user name and a password before the host
- **WHEN** the person saves the computer
- **THEN** the save has the file unchanged
- **AND** `configModules[].warnings` of the app has one sentence that names the app and the place that the module gives for the file
- **AND** the entry has no `reason`, and `data.warnings[]` has no entry for it

#### Scenario: A token in a query

- **GIVEN** a settings file with an address whose query has a real value under the name `access_token`
- **WHEN** the person saves the computer
- **THEN** the app has the sentence

#### Scenario: Several files of one app

- **GIVEN** three settings files of one app, each with such an address
- **WHEN** the person saves the computer
- **THEN** the app has one sentence, which says that 3 files have one and gives the place of the first

### Requirement: Files without a row get the sentence too

When the files with such an address belong to no app, or to an app without a row in `configModules[]`, `data.warnings[]` SHALL have the sentence with the code `earlier_settings_unchecked`. For files of no app it SHALL have no `moduleId`, and SHALL say how many files they are and whether they are for Home Manager.

#### Scenario: A file for Home Manager

- **GIVEN** an earlier save with a configuration for Home Manager that has an address with a login
- **WHEN** the person updates the save and the file stays in it
- **THEN** `data.warnings[]` has the sentence, without a `moduleId`

#### Scenario: A restore entry that names no app

- **GIVEN** an earlier save with a restore entry of the person that names no module, and a file of it with an address with a login
- **WHEN** the person updates the save
- **THEN** `data.warnings[]` has the sentence, without a `moduleId` and without the name of the file

### Requirement: The sentence tells nothing of the login

No message, event, log or metadata of the look SHALL repeat the password, the token, the user name or the host of such an address. The sentence SHALL have only names that the module itself has, and SHALL NOT have the name of a file or a folder that comes from the computer.

#### Scenario: A file that is named after its server

- **GIVEN** a saved folder with a file that has the name of a host
- **AND** an address with a login in the file, at this host or at another one
- **WHEN** the person saves the computer
- **THEN** the sentence has the place of the saved folder and not the name of the file

### Requirement: What is no login gives no sentence

A value that is a placeholder as a whole, an address at a host that is kept for examples, a user name without a password, and a value under a name without a clear meaning SHALL give no sentence. A sign of a placeholder inside a password SHALL NOT silence the sentence, and neither SHALL a weak password or a comment.

#### Scenario: An example in the settings

- **GIVEN** a settings file with `http://user:password@host:8080`, `https://${USER}:${PASS}@files.test`, `https://ann:kite@example.com` and `https://files.test/list?key=value`
- **WHEN** the person saves the computer
- **THEN** no app has the sentence

#### Scenario: A comment

- **GIVEN** a settings file whose only address with a login is in a comment
- **WHEN** the person saves the computer
- **THEN** the app has the sentence

### Requirement: The look finds the usual forms of such an address

The look SHALL find an address with a password behind a user name, or with a password, a token, a key, a credential or a signature in its query, in the forms that the scenarios list. It finds most of such addresses and not all. The page for users and the contract SHALL say so.

#### Scenario: A password with signs in an address with quotes

- **GIVEN** a settings file with `"http://ann:<password>@nas:8080"`, whose password has one of `$`, `*`, `[`, `{`, `<`, `>`, `%`, `/`, `?`, `#`, `@` or `'` at its start, in it or at its end, and is no placeholder as a whole, as `$kitelamp` is
- **WHEN** the person saves the computer
- **THEN** the app has the sentence

#### Scenario: An address without quotes

- **GIVEN** a settings file that is no XML, with a line `proxy=http://ann:<password>@nas:8080`, whose password has a `"`, `<` or `>` in it
- **WHEN** the person saves the computer
- **THEN** the app has the sentence

#### Scenario: Signs as the format writes them

- **GIVEN** settings files with `"http://ann:ki\"te7\u0040nas"` in JSON, `http://ann:ki&quot;te7&#64;nas` in XML and `http\://ann\:ki\=te7@nas` in a properties file
- **WHEN** the person saves the computer
- **THEN** each of the apps has the sentence

#### Scenario: A user name with a domain

- **GIVEN** a settings file that is no JSON, with a line `proxy=http://KITES\nancy:<password>@proxy:8080`
- **WHEN** the person saves the computer
- **THEN** the app has the sentence, because `\n` is the end of a line only in JSON

#### Scenario: A password in a query

- **GIVEN** settings files with an address that has a password of four signs or more under the name `password`, `pass`, `pwd`, `pw` or `passcode`, or `credential=a1b2c3d4e5`
- **WHEN** the person saves the computer
- **THEN** each of the apps has the sentence

#### Scenario: A value of a registry export that stands as bytes

- **GIVEN** a registry export with a text with variables (`hex(2):`) or a list of texts (`hex(7):`) that has an address with a login
- **WHEN** the person saves the computer
- **THEN** the app has the sentence

#### Scenario: The key of a badge

- **GIVEN** a settings file with `https://web.test/list/badge.svg?token=a1b2c3d4e5` and no other key
- **WHEN** the person saves the computer
- **THEN** no app has the sentence

### Requirement: The contract names what the look misses

The look can miss the forms in the scenario below. The contract SHALL name each of them.

#### Scenario: Forms that the look misses

- **GIVEN** a settings file with one of these: a password before the host with a space or `://` in it, with the quote that stands around the address, or in XML with a `<`, `>` or `"` that is written as it is; a password that begins like a port and a path (`80/a`); an address that is written in codes as a whole (`http%3A%2F%2F`); a login in the path of an address; a value under a name with several meanings, such as `key`, `code` or `session`
- **WHEN** the person saves the computer
- **THEN** the app can have no sentence, and the contract names this form

### Requirement: The names of a login are one list

The look, the redaction of a save for others and the check of the address of an app SHALL take the names of a login from one list, which marks the names with several meanings.

#### Scenario: A name that says credentials

- **GIVEN** a settings file with an address whose query has a real value under the name `credentials`
- **WHEN** the person saves the computer, once with and once without `--share`
- **THEN** the own save has the sentence, and the save for others does not have the value

### Requirement: The look is bounded

The capture SHALL look only at text files of at most 1 MiB, and at no more than the first 64 MiB of the files of a save. It SHALL NOT read a file a second time for the look. A file that it does not look at SHALL stay in the save and SHALL give no sentence.

#### Scenario: A large file

- **GIVEN** a settings file over 1 MiB with an address with a login
- **WHEN** the person saves the computer
- **THEN** the save has the file, and no app has the sentence

### Requirement: A save for others says it plainly

With `--share` the sentence SHALL say that everyone who gets the save gets the login too. The capture SHALL look at the files as they are after the redaction, so an address that the share cut SHALL give no sentence.

#### Scenario: A login that the redaction does not replace

- **GIVEN** a settings file with an address with a login, in an encoding that the redaction does not read
- **WHEN** the person makes a save for others
- **THEN** the app has the sentence for others

#### Scenario: A login that the redaction replaces

- **GIVEN** a settings file in UTF-8 with an address with a login
- **WHEN** the person makes a save for others
- **THEN** the app has no sentence
