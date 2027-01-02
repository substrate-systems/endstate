## ADDED Requirements

### Requirement: One command writes the settings that stay
`extract-settings --from <save> --out <folder>` SHALL write, for each program whose settings files are in the save and do not come to the system of this computer, one folder below `<folder>` with those files. It SHALL take a save as a file, as an unpacked folder, or by the path of the setup file in such a folder. It SHALL decide from the save, the catalogue and the system, and SHALL NOT look at which programs are installed. It SHALL change nothing outside `<folder>`.

#### Scenario: From Windows to Linux
- **WHEN** a save of a Windows computer holds the settings of a program that exists only on Windows and of a program whose settings come to Linux
- **THEN** on Linux the folder holds the files of the first one and none of the second
- **AND** the answer names the second one as a program whose settings Endstate restores

#### Scenario: From Linux to Windows
- **WHEN** a save of a Linux computer holds settings that have no place on Windows
- **THEN** on Windows the folder holds them

#### Scenario: The same system
- **WHEN** every settings file of the save is restored on this system
- **THEN** the command succeeds, makes no folder, and says that nothing stays

#### Scenario: A locked save
- **WHEN** `--from` is a save with a password
- **THEN** the command fails with `SAVE_LOCKED` and writes nothing

### Requirement: A person can choose which settings are written
`--all` SHALL write every settings file of the save, and `--only <modules>` every settings file of the named modules. The command SHALL refuse both together.

#### Scenario: All settings
- **WHEN** a save whose files are all restored here is given with `--all`
- **THEN** the folder holds every settings file of the save, with the reason `restored`

#### Scenario: A module that the save does not hold
- **WHEN** `--only` names a module without a settings file in the save
- **THEN** the command fails, names the module, and writes nothing

### Requirement: No settings file goes missing without a word
Each settings file of the save SHALL be restored by an entry that runs on this system, be written into the folder, or be named in `notWritten` with the reason. With `--only` this holds for the files of the named modules. A file that no entry explains SHALL count as one that stays, in the folder of its module or in one for the other files of the setup.

#### Scenario: A file beside the entries
- **WHEN** the save holds a file in the folder of a module, and no entry reads it
- **THEN** the folder of that program holds it, and its reason is `by_hand`

#### Scenario: A module that the catalogue no longer has
- **WHEN** the save holds files of a module that this Endstate does not know
- **THEN** the folder holds them, under the name that the module has in the save

#### Scenario: Values of the registry without a file
- **WHEN** the setup holds single registry values of a program, and this system has no registry
- **THEN** the folder of the program holds them in a text file `registry values.txt`, with key, name, type and data

#### Scenario: A folder that is no unpacked save
- **WHEN** `--from` is a setup file in a folder without `metadata.json`, and other files of the person are beside it
- **THEN** the command looks only at `configs/` and at the files that the setup names

### Requirement: One bad file does not stop the others
A name that the disk cannot store, two names that the disk does not tell apart, a link, and a file that cannot be read SHALL each leave out only that file. The command SHALL then name the file, write the others and succeed.

#### Scenario: A link in the save
- **WHEN** an unpacked save holds a link among the files of a program
- **THEN** the command does not follow it, names it in `notWritten`, and writes the other files

#### Scenario: A name that Windows cannot store
- **WHEN** a save of a Linux computer holds a file `a:b.conf`, and the command runs on Windows
- **THEN** `notWritten` names the file, and the other files are in the folder

### Requirement: Each program and each file has a name of its own
Each program SHALL have one folder with its display name. Characters that a system refuses in a name SHALL be replaced. When two programs would get the same name, apart from letter case, the later one SHALL get its module id behind the name. A file SHALL have the name that it had on the old computer. When two files of a program had the same name, the second SHALL have the name that it has in the save.

#### Scenario: Two programs with the same name
- **WHEN** two modules in the save have the display name `Example Notes`
- **THEN** each has its own folder, and no file of one is in the folder of the other

### Requirement: The folder takes no place of anything else
The command SHALL refuse an `--out` that is not empty, that is a file or a link, that is in the save, whose parent folder does not exist, or that is a place where programs read their settings. It SHALL replace no file. Folder and files SHALL be readable only for the own account where the disk can store that, and `ownAccountOnly` SHALL say whether it does.

#### Scenario: A target with content
- **WHEN** `--out` names a folder with a file in it
- **THEN** the command fails with `SAVE_OUTPUT_EXISTS` and changes nothing

#### Scenario: A target where a program reads its settings
- **WHEN** `--out` names a new folder below `~/.config` on Linux or below `%APPDATA%` on Windows
- **THEN** the command fails and makes no folder

### Requirement: A failed run leaves nothing
When the disk is full or a write fails, the command SHALL fail and remove what it wrote. It SHALL name what it could not remove. It SHALL write the guide last, so that a folder with a guide is complete.

#### Scenario: The disk is full
- **WHEN** the disk has no room for all files
- **THEN** the command fails, and no file or folder that it made is left

### Requirement: The guide needs no other context
The folder SHALL hold one guide, `READ ME.md`, as plain text. It SHALL say from which system the save comes and when it was made, and for each program where each file was, what kind it is when that is known, and why it did not come. It SHALL name every file that could not be written. A place SHALL be in the form with a variable, such as `%APPDATA%\Example\keys.ini`, without the name of a user account or of the old computer.

#### Scenario: A registry export
- **WHEN** the files of a program are a registry export
- **THEN** the guide calls it a registry export and says which key it holds

#### Scenario: A place with the name of a person
- **WHEN** an entry in the save names a place below `C:\Users\alex`
- **THEN** the guide says `%USERPROFILE%` in its place

### Requirement: The guide warns about private data
The guide SHALL say that the files can hold private data. The guide and the answer SHALL name the programs in whose files the search of a capture finds an address with a login, and SHALL NOT repeat the address.

#### Scenario: An address with a login
- **WHEN** a copied file holds `https://alex:example@host.example/`
- **THEN** the guide and the answer name the program, and neither repeats the address

### Requirement: The answer names every program
The JSON answer SHALL give for each program in the folder its module, name, number of files, folder and the reasons. It SHALL list the programs whose files Endstate restores here with the number of files, and each file that could not be written with its reason. The text output SHALL say the same in words.

#### Scenario: The answer adds up
- **WHEN** the command succeeds
- **THEN** the files of `programs`, of `restorable` and of `notWritten` are together all settings files that the options select
- **AND** only `registry values.txt`, which Endstate makes itself, counts beside them
