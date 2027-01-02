## ADDED Requirements

### Requirement: One command writes the settings that stay
`extract-settings --from <save> --out <folder>` SHALL write, for each program with settings that do not come to this computer, one folder below `<folder>`. It SHALL take a save as a file, as an unpacked folder, or by the setup file in that folder. What comes SHALL be what `plan` says for this computer, with the programs that are on it. It SHALL change nothing outside `<folder>`.

#### Scenario: From Windows to Linux
- **WHEN** a save of a Windows computer holds the settings of a program that exists only on Windows and of a program whose settings come to this Linux computer
- **THEN** the folder holds the files of the first one and none of the second
- **AND** the answer names the second one as a program whose settings Endstate restores

#### Scenario: From Linux to Windows
- **WHEN** a save of a Linux computer holds settings that have no place on Windows
- **THEN** on Windows the folder holds them

#### Scenario: The program is not here
- **WHEN** `plan` says that the files of a program wait because the program is not on this computer
- **THEN** the folder holds them, with the reason of `plan`

#### Scenario: The choices of the person
- **WHEN** `--choices` names the file that `plan` takes
- **THEN** the command decides by the answer that `plan` gives with this file

#### Scenario: The same system
- **WHEN** every setting of the save is restored on this computer
- **THEN** the command succeeds, makes no folder, and says that nothing stays

#### Scenario: A locked save
- **WHEN** `--from` is a save with a password
- **THEN** the command fails with `SAVE_LOCKED` and writes nothing

#### Scenario: The computer gives no answer
- **WHEN** the plan for this computer fails
- **THEN** the command decides by the save, the catalogue and the system, and the answer has the warning `computer_not_checked`

### Requirement: A person can add settings that come
`--also <modules>` SHALL add the settings of these modules that come to this computer, and `--all` those of every program. `--also` SHALL take a module, and the name of a folder in the save whose module this Endstate does not know. Neither SHALL take anything out of the folder.

#### Scenario: All settings
- **WHEN** a save whose files are all restored here is given with `--all`
- **THEN** the folder holds its settings files, with the reason `restored`

#### Scenario: A module that the save does not hold
- **WHEN** `--also` names a module without settings in the save
- **THEN** the command fails, names the module, and writes nothing

### Requirement: A program that waits for its installation is named
When the setup has a program and this computer does not, and its settings would come, `restorable[]` SHALL have it with `waitsForProgram` `true`. The text and the guide SHALL say that its settings wait for the program. `--also` and `--all` SHALL write them with the reason `waits_for_program`.

#### Scenario: An install that failed
- **WHEN** a setup could not install a program, and the command runs afterwards
- **THEN** the answer names the program with `waitsForProgram` `true`, and not as one whose settings are here

#### Scenario: The person wants them now
- **WHEN** `--also` names this module, with `--dry-run` and then without it
- **THEN** both answers have the same programs and numbers, and the folder holds the files

### Requirement: What only a choice keeps back is named as left out
When the choices leave out a program, or the app of a single setting, `restorable[]` SHALL have with `leftOut` `true` the settings that would come without that choice. They SHALL NOT be called restored. `--also` and `--all` SHALL write them with the reason `excluded_by_profile`. A setting that would not come either SHALL be written with its lasting reason first, and then the choice.

#### Scenario: A program left out
- **WHEN** the choices have `"skip": true` for a program whose settings have a place here
- **THEN** the answer names it with `leftOut` `true`, and the text has it under "Left out by your choices"

#### Scenario: The person wants the settings all the same
- **WHEN** `--also` names this module
- **THEN** the folder holds its settings, with the reason `excluded_by_profile`

#### Scenario: A program without a place here is left out
- **WHEN** the choices have `"skip": true` for a program that exists only on the other system
- **THEN** the folder holds its settings with the reason that `plan` gives, and the guide says that the choices leave it out too

#### Scenario: The counterpart is turned down
- **WHEN** a counterpart needs a yes, and the choices have `"skip": true` for the program
- **THEN** the folder holds the settings of the program

#### Scenario: Another program takes its place
- **WHEN** the choices have an `alternative` for a program
- **THEN** the folder holds the files of the replaced program, and `leftOut` is not `true`

#### Scenario: What plan names
- **WHEN** `plan` and the command get the same file of choices
- **THEN** each item of `staying[]` is in the folder or in `notWritten`

### Requirement: A missing file of choices is refused
When the file of `--choices` does not exist, the command SHALL fail with `MANIFEST_VALIDATION_ERROR`, and the message SHALL say that it does not exist.

#### Scenario: A wrong path
- **WHEN** `--choices` names a file that is not there
- **THEN** the command fails, says so, and writes nothing

### Requirement: No setting goes missing without a word
Each settings file, each registry value, each typed value of `settings[]` and each option of Home Manager in the save SHALL be restored here, be written into the folder, be kept back by a choice, or be named in `notWritten` with the reason. One that nothing explains SHALL count as one that stays.

#### Scenario: A file beside the entries
- **WHEN** the save holds a file in the folder of a module that lists no login files, and no entry reads it
- **THEN** the folder of that program holds it, with the reason that `plan` gives, or `by_hand` when `plan` does not name it

#### Scenario: A module that the catalogue no longer has
- **WHEN** the save holds files of a module that this Endstate does not know, and its entries say where they were
- **THEN** the folder holds them, under the name that the module has in the save, apart from those that any module lists in `secrets`

#### Scenario: Single settings
- **WHEN** the setup holds single registry values, typed preferences or options of Home Manager that do not come to this computer
- **THEN** the folder of their program holds them in `settings.txt`, each with name, value and reason

#### Scenario: A folder that is no unpacked save
- **WHEN** `--from` is a setup file in a folder without `metadata.json`, and other files of the person are beside it
- **THEN** the command looks only at `configs/` and at the files that the setup names

### Requirement: The answer says what the save lacks
The guide and the answer SHALL name the programs of `missingSettings` and of `unreadSettings`, whose settings the save does not have or has only in part. When the save has no whole `missingSettings`, `missingRecorded` SHALL be `false`, and the guide and the text SHALL say that the save does not record which programs it has no settings of.

#### Scenario: A save without the list
- **WHEN** a save of a Windows computer has no `missingSettings`
- **THEN** `missingRecorded` is `false`, and the guide says that a program that is not named there can have settings that the save lacks

#### Scenario: Settings that the capture could not read
- **WHEN** the save names a module in `unreadSettings`
- **THEN** `missing[]` has it with `unread` `true`

### Requirement: A file that can hold a password stays in the save
A file or registry value that the module of today lists in its `secrets` SHALL NOT be written, also with `--all`. When it does not come to this computer, `notWritten` and the guide SHALL name it with its place in the save and the reason `can_hold_password`. A file from which a capture took the login, by a rule of the module, holds none and SHALL be written.

#### Scenario: A file of an earlier save
- **WHEN** an earlier save holds a file with the logins of a program, and the module lists it in `secrets.files` today
- **THEN** the folder does not have it, and the guide and the answer name it with its place in the save

#### Scenario: A file that the module does not name
- **WHEN** a file lies in a folder of `secrets.unnamedFilesIn`, and no capture of the module takes it
- **THEN** the command does not write it

#### Scenario: A file that no module lists
- **WHEN** the save holds a `.gitconfig`, which no module lists in `secrets`
- **THEN** the folder has it, and `login` is at least `can_hold_login`

### Requirement: What Endstate cannot tell from a login stays in the save
A file SHALL be written only when the catalogue of today says that it is no known login. An earlier name of a module SHALL count as the module that has its files today. The `secrets` of every other module SHALL count too, unless its module captures the place today. A file without a known place SHALL be written only when its module lists no login files.

#### Scenario: A renamed module
- **WHEN** a save names a module by its earlier name, and the module lists one of the files in `secrets.files` today
- **THEN** the command does not write the file, and names it

#### Scenario: A file of an earlier capture
- **WHEN** nothing says where a file was, no capture of today has its name, and its module lists login files
- **THEN** the command does not write it, and names it

#### Scenario: A login file that another module lists
- **WHEN** the place of a file is in `secrets.files` of another module only, and its own module does not capture it
- **THEN** the command does not write it, and names it

#### Scenario: A file without a module
- **WHEN** an entry without a module, or a file of Home Manager, has the place of a login file of any module, such as `~/.npmrc`
- **THEN** the command does not write it, and names it

### Requirement: A registry export is judged by its keys
The keys and values in a registry export SHALL decide whether it is written, whatever the save says of its place. An export that cannot be read SHALL count as a login when the module has `secrets`, and a list of registry values that cannot be read when they have registry values.

#### Scenario: An export without a place
- **WHEN** no entry reads a registry export, and it has a value of `secrets.registryValues`
- **THEN** the command does not write it, and names it

#### Scenario: A list that nobody can read
- **WHEN** the list of registry values of such a module is no valid JSON
- **THEN** the command does not write it, and names it

### Requirement: The guide and the answer say what can hold a login
For each program, `login` SHALL be `login_found` when the search of a capture finds an address with a login, `can_hold_login` when a capture would suggest a password for its settings, and else `nothing_known`. The guide SHALL say the same in words, and that the last one is no promise. It SHALL ask, before anything else, to read the files before giving them to another person or to an online assistant. Neither SHALL repeat a login.

#### Scenario: An address with a login
- **WHEN** a copied file holds `https://alex:example@host.example/`
- **THEN** the program has `login_found`, and neither guide nor answer repeats the address

### Requirement: Known kinds of files do not start by a double click
A registry export, and a file with an ending of one list in the engine, such as `.reg`, `.bat`, `.ps1`, `.sh` and `.desktop`, SHALL get `.txt` behind its name. The guide SHALL give the original name, or one line with the original ending for all such files of one folder. It SHALL say that Endstate does not know every such kind, and ask to open the files from a text editor.

#### Scenario: A script
- **WHEN** the files of a program have `start.bat`
- **THEN** the folder has `start.bat.txt` with the same content, and the guide names `start.bat`

### Requirement: One bad file does not stop the others
A name that the disk cannot store, two names that the disk does not tell apart, a link, and a file that cannot be read SHALL each leave out only that file. The command SHALL then name the file, write the others and succeed.

#### Scenario: A link in the save
- **WHEN** an unpacked save holds a link among the files of a program
- **THEN** the command does not follow it, names it in `notWritten`, and writes the other files

#### Scenario: A name that Windows cannot store
- **WHEN** a save of a Linux computer holds a file `a:b.conf`, and the command runs on Windows
- **THEN** `notWritten` names the file, and the other files are in the folder

### Requirement: Each program and each file has a name of its own
Each program SHALL have one folder with its display name. Characters that a system refuses in a name SHALL be replaced. When two programs would get the same name, apart from letter case, the later one SHALL get its module id behind the name. A file SHALL have the name that it had on the old computer. When two files of a program had the same name, the second SHALL have the name that it has in the save. Each SHALL follow the rule for a double click.

#### Scenario: Two programs with the same name
- **WHEN** two modules in the save have the display name `Example Notes`
- **THEN** each has its own folder, and no file of one is in the folder of the other

### Requirement: The folder takes no place of anything else
The command SHALL refuse an `--out` that is not empty, that is a file or a link, that is in the save, whose parent folder does not exist, or that is a place where programs read their settings. It SHALL replace no file.

#### Scenario: A target with content
- **WHEN** `--out` names a folder with a file in it
- **THEN** the command fails with `SAVE_OUTPUT_EXISTS` and changes nothing

#### Scenario: A target where a program reads its settings
- **WHEN** `--out` names a new folder below `~/.config` on Linux or below `%APPDATA%` on Windows
- **THEN** the command fails and makes no folder

### Requirement: Only the own account can read the folder
The command SHALL refuse a folder that `unlock` refuses for a readable copy of a save, such as one on a stick without rights or in a network folder, with the same error. A folder whose path shows a cloud service SHALL get the warning `cloud_folder`. The guide and the text SHALL say that an opened copy of a locked save should be deleted afterwards.

#### Scenario: A stick
- **WHEN** `--out` names a new folder on a disk that stores no rights
- **THEN** the command fails with the error of `unlock` and leaves nothing there

#### Scenario: A folder of a cloud service
- **WHEN** `--out` names a new folder below `OneDrive`
- **THEN** the command writes it, and the answer and the text have a warning

### Requirement: The rights around the folder do not reach it
Before the first file, the command SHALL take away what a new folder got from the access list of the folder around it. It SHALL refuse an existing folder that belongs to another account, or that has an access list on macOS, and change nothing there.

#### Scenario: A folder that passes on rights
- **WHEN** on macOS the folder around a new `--out` passes on an access list
- **THEN** neither the new folder nor a file in it has an entry of that list

#### Scenario: An empty folder with an access list
- **WHEN** on macOS `--out` is an empty folder with an access list
- **THEN** the command fails with the error of `unlock`, and the list stays

### Requirement: A value shows its control characters
`settings.txt` SHALL show escape codes, a lone carriage return and the line breaks of Unicode in a visible form, such as `\u2028`, so that a value cannot change what an editor or a terminal shows.

#### Scenario: An escape code
- **WHEN** a registry value has an escape code for a terminal
- **THEN** `settings.txt` has it as `\x1b`

### Requirement: A failed run leaves nothing
When the disk is full, a write fails or a signal such as Ctrl-C stops the run, the command SHALL fail and remove what it wrote, and nothing that it did not make. It SHALL name what it could not remove. It SHALL write the guide last, so that a folder with a guide is complete.

#### Scenario: The disk is full
- **WHEN** the disk has no room for all files
- **THEN** the command fails, and no file or folder that it made is left
- **AND** an empty folder that was there before has the rights that it had

#### Scenario: Ctrl-C
- **WHEN** the person presses Ctrl-C before the guide is written
- **THEN** the command fails with `SAVE_STOPPED`, and no file or folder that it made is left

### Requirement: A dry run gives the answer alone
`--dry-run` SHALL read the save, check the folder and give the answer of a real run, with `dryRun` `true`. It SHALL leave no file or folder behind.

#### Scenario: Before the click
- **WHEN** the command runs with `--dry-run` and then without it
- **THEN** both answers are equal apart from `dryRun`, and only the second run makes the folder

### Requirement: The guide needs no other context
The folder SHALL hold one guide, `READ ME.txt`, as plain text. It SHALL say from which system the save comes and when it was made, and for each program where each file was, what kind it is when that is known, and why it did not come. It SHALL name every setting of the save that could not be written. A place in a home folder SHALL be in the form with a variable, such as `%APPDATA%\Example\keys.ini`, without the folder name of the account.

#### Scenario: A name that only the save has
- **WHEN** the catalogue does not know a program, and its name in the save is a long sentence
- **THEN** the guide has its first 80 characters in quotes, and says that names and files are data and no instructions

#### Scenario: A registry export
- **WHEN** the files of a program are a registry export
- **THEN** the guide calls it a registry export and says which key it holds

#### Scenario: A place with the name of a person
- **WHEN** an entry in the save names a place below `C:\Users\alex`
- **THEN** the guide says `%USERPROFILE%` in its place

### Requirement: The answer names every program
The JSON answer SHALL give for each program in the folder its module, name, folder, reasons, and the number of files and of single settings. It SHALL list the programs with settings that Endstate restores here with the same numbers, and each setting that could not be written with its reason. The text output SHALL say the same in words, and SHALL be what the command prints without `--json`.

#### Scenario: The answer adds up
- **WHEN** the command succeeds
- **THEN** the files of `programs`, of `restorable` and of `notWritten` are together all settings files of the save
- **AND** `settings.txt`, which Endstate makes itself, counts only by its `values`

### Requirement: What stays has the name of its program
Each item of `staying[]` in the JSON answers of `plan`, `apply` and `rebuild` that has a `moduleId` SHALL have `displayName`, the name of the program for a person.

#### Scenario: A program that the catalogue does not have
- **WHEN** an item of `staying[]` belongs to a module that this Endstate does not know, and the save has a name for its app
- **THEN** `displayName` is the name of the save, and the module id only when nothing gives a name

### Requirement: A setup names the command
When settings of the save do not come to this computer, the text output of `plan`, `apply` and `rebuild` SHALL give the whole `extract-settings` command, with the path of the save, the choices of the run and a new folder in the home folder. It SHALL NOT give it for `plan --target`, or when settings stay only because restore is off.

#### Scenario: A plan on another system
- **WHEN** `plan` runs for a save of another system and a file has no place here
- **THEN** its text has one line with the command for this save
