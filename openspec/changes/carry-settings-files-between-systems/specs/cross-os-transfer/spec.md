## ADDED Requirements

### Requirement: A module declares which settings files cross

A module of version 1 SHALL name the place of a saved file or folder on Linux in the field `across` of its `capture.files` entry. A file without a place for the system of the host SHALL NOT be written there. The engine SHALL NOT derive a place that a module does not name. A module SHALL name a place only when it is proven that the app reads the file there and that its first start keeps it.

#### Scenario: A declared file crosses

- **WHEN** a save from Windows holds a file with a place for Linux, and its app is on the Linux computer
- **THEN** `apply` with restore enabled writes the file to that place with the bytes of the save
- **AND** the preview and the result have the restore row that a file from the same system has

#### Scenario: A filter names the module of a crossing file

- **WHEN** a run with a restore filter or `--only` names the module of a crossing file
- **THEN** the file is written, and its row names the module
- **AND** no warning calls its entry unknown or without a module

#### Scenario: A file has no declaration

- **WHEN** a save from another system holds a file that its module does not declare for the host
- **THEN** the file is not written
- **AND** `staying[]` names it with the reason `no_place_on_this_system`

#### Scenario: A declaration is not allowed

- **WHEN** a module declares `across` on a file that its `secrets` name, on a registry value, beside another restore entry of that system for the same file, without an install for Linux, or on a file whose single preferences have another place
- **THEN** the validation of the catalogue fails

#### Scenario: A declared app has to be closed and has no process name

- **WHEN** a module has `across` and needs its app closed, and names no process for Windows or for Linux
- **THEN** the validation of the catalogue fails

### Requirement: The host's catalogue decides which saved file belongs to a declaration

The engine SHALL match a saved entry by its module, its type, and a target that is exactly the declared place on the source system. The engine SHALL NOT write to a target that the save names. The engine SHALL read the source of a saved entry only when it lies in the folder of that module inside the save, as it is written and through every link on the way.

#### Scenario: An older save holds a whole folder

- **WHEN** a save holds the whole folder of an app, and the folder has a file at a place that the module of today declares
- **THEN** nothing of the folder is written
- **AND** `staying[]` names it with the reason `save_again`
- **AND** the `message` of that item says to make a new save on the old computer
- **AND** the outcome is `partial`

#### Scenario: An older save holds a folder without a declared file

- **WHEN** a save holds the whole folder of an app, and at each declared place the folder has nothing or a folder without a file
- **THEN** `staying[]` names it with the reason `no_place_on_this_system`
- **AND** it does not lower the outcome

#### Scenario: The save names an unknown target

- **WHEN** the target of a saved entry is not the declared place of its module
- **THEN** its file is not written

#### Scenario: The save names a source outside of itself

- **WHEN** the source of a saved entry is absolute, starts with the home folder or a variable, has `..`, leads out of the save through a link, or lies in the folder of another module
- **THEN** its file is not written
- **AND** the engine reads nothing at that source

#### Scenario: Two saved files have one place

- **WHEN** a save holds two files that a module declares for one place
- **THEN** the file of the first entry in the module is written
- **AND** the other file stays and is named

#### Scenario: Another app replaces the saved app

- **WHEN** the host gets another app for the app that owns the file
- **THEN** the file is not written

### Requirement: Only what a save of today would hold crosses

A crossing file SHALL be one that a new save would hold by the rules of its module on the host: `includeGlobs`, `excludeGlobs`, `secrets` and the `exclude` of the `restore` entry. The engine SHALL ask this for each file of a folder. The preview, the run, `verify` and `staying[]` SHALL give one answer.

#### Scenario: A saved folder has a file that the module leaves out today

- **WHEN** an older save holds a declared folder with allowed files, a file with a login and a file that `excludeGlobs` names
- **THEN** the allowed files are written, and nothing else of the folder
- **AND** `staying[]` names the others with the reason `not_saved`
- **AND** the outcome is `complete`

#### Scenario: Linux cannot store a name

- **WHEN** a save from Windows has a file whose name is longer than 255 bytes in UTF-8
- **THEN** a command on Linux that unpacks the save writes nothing, and its error says to give the file a shorter name and to save again
- **AND** `plan --target linux` on every system names the file in `staying[]` with the reason `save_again`

### Requirement: Each saved entry says which system it comes from

An entry with a Windows path or a registry key SHALL count as from Windows, whatever system the save names. On Linux, such an entry SHALL follow the rules of a save from Windows. Each saved file SHALL be written or named in `staying[]`, and named there once. An entry of a module from the host SHALL go before another one for the same place. The same entry twice SHALL count once.

#### Scenario: A save without a system is updated on Linux

- **WHEN** a save from Windows names no system, `capture --update` on Linux adds apps to it once or twice, and `apply` with restore enabled opens it on Linux
- **THEN** the declared files from Windows are written
- **AND** `staying[]` names every other file from Windows

#### Scenario: One saved file had two places on Windows

- **WHEN** two entries from Windows read one saved file, and the module names a place on Linux for neither
- **THEN** `staying[]` has one item for the file

#### Scenario: `restore` opens a save with an entry from Windows

- **WHEN** a save names no system, Linux or Windows, and `restore` on Linux meets an entry with a Windows path in it
- **THEN** no file is written for this entry, also not in the current folder, and no result names it
- **AND** `config_not_carried` names the app, and says which command brings its files when they have a place on Linux

#### Scenario: An entry without a module names the same place

- **WHEN** a file from Windows and an entry without a module go to the same place, and `apply` restores the save on Linux
- **THEN** the file is written, and the entry has the reason `target_collision`

#### Scenario: No entry reads a saved file

- **WHEN** the folder of a module in a save from Windows holds a file that no restore entry reads
- **THEN** `staying[]` names it

### Requirement: A save on Linux holds the declared files and brings them to Windows

A save on Linux SHALL hold the files for which a version 1 module names a place on Linux, when the save has an installed app whose package the module names. It SHALL read them from the copy that is there, and keep the declared place as their target. On Windows, such a file SHALL go to its place there when the app is there after the install step. On Linux, it SHALL take every step that the same file from Windows takes: the same checks, place and reasons.

#### Scenario: A save from Linux on another Linux computer

- **WHEN** a save from Linux holds a file at the place that its module declares, and the app is missing, runs although it has to be closed, or has to start first
- **THEN** nothing is written for the module, and the reason is the one that the same file from Windows gets

#### Scenario: `restore` opens a save from Linux

- **WHEN** `restore` on Linux opens a save from Linux with such a file
- **THEN** the file is not written, and `config_not_carried` names the app and the command that brings it

#### Scenario: A module matches by its package only

- **WHEN** the settings files of an app are on Linux and no installed package is one that its module names
- **THEN** the save has none of them

#### Scenario: Two copies have settings files

- **WHEN** an app is there as a Flatpak and as a distribution package, and both have settings files of their own
- **THEN** the save has the preferences and the files of one copy: the one with more settings files, then the one whose newest settings file is newer, then the Flatpak
- **AND** each file that a save takes counts once, a folder counts by the files in it, and an empty folder counts for nothing
- **AND** one `two_copies_installed` names the copy whose settings the save has and the copy whose settings stay behind, and says to remove the copy that is not used and to save again

#### Scenario: Only one of two copies has settings

- **WHEN** an app is there as a Flatpak and as a distribution package, and one of them has only empty folders or nothing
- **THEN** the save has the settings of the other one
- **AND** one `two_copies_installed` says that only this copy has settings

#### Scenario: A save has not all settings of an app

- **WHEN** a save on Linux has an app whose module carries settings on another system, and names no place on Linux for some or all of them
- **THEN** the answer has one warning `settings_files_in_part`, which names each app of which the save has no settings, and each of which it has only a part
- **AND** it names no app whose settings are all in the save, and none whose module carries no settings on any system
- **AND** it says that the list can lack an app that Endstate does not know

#### Scenario: The catalogue cannot install an app on Linux

- **WHEN** the module of an app has no package on Linux, and the package catalogue or an alternative with the name of the app knows one
- **THEN** a save on Linux with that package names the app in `settings_files_in_part`
- **AND** no command installs or restores the app because of that package

#### Scenario: A save from Linux without all settings opens

- **WHEN** `plan`, `plan --target`, `apply`, `rebuild` or `restore` opens a save from Linux
- **THEN** its answer names in one `settings_files_in_part` each app that the answer of that save named as without its settings or with a part, and says that the settings stayed on the computer that the save comes from
- **AND** with `--only` it names only apps that this option takes

#### Scenario: The capture named an app because no known copy reads its settings

- **WHEN** a capture on Linux names an app of which Endstate can save all settings, because a copy that Endstate does not know has them, and a command opens that save
- **THEN** the answer of the command names the app too, from the list `missingSettings` in the save
- **AND** it names no app only because the save has no settings of it
- **AND** this holds for a save of `--share` and of `--portable`, and after an update that does not judge the app

#### Scenario: An app comes into the save after its capture

- **WHEN** `saves keep` takes over an app that the save before names, because the source of the app gave no answer, or `saves refresh`, the daily run or `install-updates` adds a new app whose settings no save from Linux has or only in part
- **THEN** the list `missingSettings` of the new save has the app too, and the answer of a command that opens this save names it
- **AND** a refresh adds no name for an app of which the save had a package before
- **AND** a save without the list stays without it

#### Scenario: The list in the save is missing or names an unknown module

- **WHEN** a save from Linux has no `missingSettings`
- **THEN** the catalogue decides which apps the answer names, from the apps and the packages of the save
- **AND** an ID in the list that the catalogue does not have is ignored

#### Scenario: Settings are there that no known copy of the app reads

- **WHEN** a save on Linux finds settings files of an app that no copy known to Endstate reads
- **THEN** one `setting_owner_unavailable` without a `moduleId` names all such apps and says that these settings are not in the save
- **AND** this holds for an app without a known copy, and for one of which a known copy is there too, used or not

#### Scenario: A snap or a Flatpak keeps its settings in its own folder

- **WHEN** the folder of a snap or of a Flatpak below the home folder has a settings file at the path that a module declares, and no installed copy that Endstate knows reads it
- **THEN** the same warning names the app, whatever the ID of the snap or the Flatpak is
- **AND** the search leaves out the files of a module of version 3

#### Scenario: The copy of an installed app is not known

- **WHEN** an app is installed from a source that Endstate does not know
- **THEN** its `setting_owner_unavailable` with the `moduleId` says that the source is not known
- **AND** no warning says that this computer has no package of the app

#### Scenario: A computer with another configuration folder

- **WHEN** a save from Linux has a file at `~/.config`, its module declares `${xdg.config}`, and the host has another `XDG_CONFIG_HOME`
- **THEN** the file goes below `XDG_CONFIG_HOME`, and its row names the module

#### Scenario: A file has more than one place on Windows

- **WHEN** a save from Linux holds a file for which its module names one place on Linux and more than one on Windows, and the save opens on Windows
- **THEN** the file is not written, and `staying[]` names it with the reason `several_places_on_this_system`
- **AND** its `message` says that Endstate does not know which of these folders the app uses there
- **AND** the outcome is `partial`

#### Scenario: A plan for Windows

- **WHEN** a save from Linux holds a file at the place that its module declares
- **THEN** `plan --target windows` gives `restored` for the module, or `unknown` when this plan does not install the app

#### Scenario: The app is not on Windows

- **WHEN** a run on Windows restores a save from Linux and the app is not there after the install step
- **THEN** nothing is written for the module, and the reason is `target_not_detected`

#### Scenario: A save from Windows was updated on Linux

- **WHEN** Windows opens a save that was last made on Linux and still has an entry from Windows
- **THEN** `staying[]` names the entry with the reason `in_earlier_save`, and its `message` says to open the earlier save from Windows

### Requirement: A file goes to the copy of the app that the host has

The engine SHALL choose the place of a whole file with the rule that chooses the place of a single preference. This rule SHALL follow `XDG_CONFIG_HOME` and `XDG_DATA_HOME` for a copy that is no Flatpak.

#### Scenario: The app is a distribution package

- **WHEN** a module declares a place in the folder of a Flatpak, and the host has the app as a distribution package
- **THEN** the file goes to the configuration or data directory of the person
- **AND** `revert` changes that place back

#### Scenario: The person has another configuration directory

- **WHEN** `XDG_CONFIG_HOME` names another folder, and the app is no Flatpak
- **THEN** a file that a module declares below `${xdg.config}` goes to that folder

#### Scenario: The app does not ask for the configuration directory

- **WHEN** `XDG_CONFIG_HOME` names another folder, and a module declares a file or a preference with a place that starts with `~/.config/`
- **THEN** the file and the preference go below the home folder, where the app reads them
- **AND** `verify` reads them there, and undo changes that place back

#### Scenario: Both copies are there

- **WHEN** the host has the Flatpak and another copy of the app
- **THEN** the file goes to the Flatpak
- **AND** `two_copies_installed` names the other copy

#### Scenario: The app is not there

- **WHEN** the app of a crossing file is not on the host after the install step
- **THEN** the file is not written
- **AND** the reason is `target_not_detected`

#### Scenario: The app has to be closed

- **WHEN** a module needs its app closed, and the app runs
- **THEN** no crossing file of the module is written
- **AND** the reason is `app_running`

#### Scenario: The first start would replace the files

- **WHEN** a save brings the files of LibreOffice, and the profile of the copy that is there has no sign of a first start
- **THEN** no crossing file of LibreOffice is written, and the reason is `first_start_needed`, for the Flatpak and for a package of the distribution
- **AND** the remediation asks for the start and for another `apply`, and does not name `restore`, which writes no file of another system

#### Scenario: The app still has to take over an older settings file

- **WHEN** a module names an older settings file or folder of its app, and that one is there under its name or its former name, and the one that the app makes of it is not there yet
- **THEN** no crossing file of the module is written, and the reason is `first_start_needed`, also in `plan`
- **AND** the remediation asks for the start and for another `apply`
- **AND** the files come at the next `apply` after the start, or at once on a host without the older file

#### Scenario: The host has a file already

- **WHEN** a crossing file replaces a file of the host
- **THEN** the engine makes a backup first
- **AND** `revert` gives the replaced file back

### Requirement: One file has one writer

When a module declares `across` on a file that holds its single preferences, the engine SHALL write the file or the preferences, and never both.

#### Scenario: The save holds the settings file of VS Code

- **WHEN** a save from Windows holds a proven `settings.json` of VS Code
- **THEN** the whole file crosses
- **AND** the preferences of that file give no row
- **AND** one undo record gives the earlier file back

#### Scenario: The save holds preferences only

- **WHEN** a save holds single preferences of VS Code and no `settings.json`
- **THEN** the preferences are written, as from any other save

#### Scenario: The file cannot be written on the host

- **WHEN** the save holds a proven file, and its app is not on the host
- **THEN** neither the file nor its preferences are written

### Requirement: A file that names a place of the other system is reported

A crossing file SHALL keep its bytes when it names a place of the system that it comes from, or a program of that system that is not on this one. One warning `file_names_other_system` for each app SHALL give the number of such files, and the first file with its line. The part of a file for the system that it comes from SHALL NOT count. The answer SHALL NOT hold text of the file.

#### Scenario: A configuration has one path of the old computer

- **WHEN** a crossing file from Windows holds a path with a drive letter
- **THEN** the file is written unchanged
- **AND** `plan`, `plan --target` and `apply` give `file_names_other_system` for it
- **AND** the warning does not change the outcome

#### Scenario: A terminal starts a shell of Windows

- **WHEN** the options of a terminal name `powershell` as the shell, and the host has no such program
- **THEN** the file is written unchanged
- **AND** the preview and the result name the file and the line, and say that the app may not start, or what the line runs may not work, until the line is changed

#### Scenario: A terminal starts a shell of Linux

- **WHEN** a save from Linux opens on Windows, and a setting that runs its value names a shell of Linux such as `fish`, which is not there
- **THEN** the file comes unchanged, and `file_names_other_system` names the line and says that the app may not start

#### Scenario: A file from Linux has a part for Linux

- **WHEN** a file from Linux comes to Windows and names a path in its part for Linux, or in the first line of a script
- **THEN** that line gives no warning

#### Scenario: A file of another Linux computer names what is missing here

- **WHEN** a save from Linux has a file that starts a shell by its name which this computer lacks and the run does not bring, or names a path below `/home/<another name>`, `/mnt`, `/media` or `/run/media` at which Endstate finds nothing
- **THEN** the file comes unchanged, and `file_names_other_system` names the line and the old computer
- **AND** a shell or a path that is there gives no warning
- **AND** the rule is the same for a save that names this computer as the one that made it

#### Scenario: A file starts a program by its path

- **WHEN** a crossing file starts a shell by a path, and Endstate does not find it at that path
- **THEN** `file_names_other_system` names the line, also when the host has a program with the same name in another folder
- **AND** between two computers with Linux this holds for every program in a `bin` or `sbin` folder

#### Scenario: A preview of a run that installs the program

- **WHEN** a file starts a program by its path in Endstate's Nix profile, and the run installs that program with Nix
- **THEN** the preview gives no `file_names_other_system` for it
- **AND** the result of the live run looks at the path itself

#### Scenario: A plan for Linux reads a save from Linux

- **WHEN** `plan --target linux` reads a save from Linux
- **THEN** a place of Linux counts as for a save that goes to another system, because the plan looks at no computer

#### Scenario: The host has the program

- **WHEN** a crossing file starts `pwsh`, and the host has it or the run installs it
- **THEN** no warning names that line
- **AND** the same holds after the run when the folder of `pwsh` is not on the `PATH` of the session

#### Scenario: A setting names a program and does not run it

- **WHEN** a crossing file compares `one.exe` with a window, or shows `cmd` as a label
- **THEN** no warning names that line

#### Scenario: A comment names Windows

- **WHEN** a line starts `powershell.exe` and a comment at its end says `Windows`
- **THEN** the warning names that line

#### Scenario: A file has a part for each system

- **WHEN** an editor's options name `powershell.exe` in the terminal profiles for Windows
- **THEN** no warning names that line

### Requirement: What stays is named

`plan`, the preview, `apply` and `rebuild` SHALL name in `staying[]` each saved file that does not cross, with its module, a reason and a `message` for the person. `config_not_carried` SHALL name only a module of which neither a file nor a preference comes.

#### Scenario: A part of an app stays

- **WHEN** one file of a module crosses and another file has no place on the host
- **THEN** `staying[]` names the other file
- **AND** no `config_not_carried` warning names the module
- **AND** the outcome is `complete` when nothing else is open

#### Scenario: Nothing of an app comes

- **WHEN** no file and no preference of a module comes to the host
- **THEN** `config_not_carried` names the module, as before
- **AND** the outcome is `complete` when no file of the module has the reason `save_again` and nothing else is open

### Requirement: The outcome says whether the person can act on what stays

The reasons `save_again`, `in_earlier_save`, `not_compared`, `for_another_system` and `several_places_on_this_system` SHALL give the outcome `partial`, unless the person left that module or the restore out. The reasons `no_place_on_this_system` and `not_saved` and the warning `config_not_carried` SHALL NOT change the outcome.

#### Scenario: A new save would bring more

- **WHEN** a preference of a module comes, and its files stay with the reason `save_again`
- **THEN** the outcome is `partial`
- **AND** the `message` in `staying[]` says to make a new save on the old computer

#### Scenario: The catalogue cannot be read

- **WHEN** a save from another system has settings files, and the catalogue cannot be read
- **THEN** `staying[]` names each file with the reason `not_compared`
- **AND** the outcome is `partial`

#### Scenario: An own entry can run only on another system

- **WHEN** a setup that names no source system has a restore entry without a module, with a registry type or a path with `%NAME%`, and the host is Linux
- **THEN** `staying[]` names it with the reason `for_another_system`
- **AND** the outcome is `partial`

#### Scenario: The person left the restore out

- **WHEN** a save has files with the reason `save_again`, and `apply` runs without restore or without their app
- **THEN** these files do not lower the outcome

### Requirement: The files come back unchanged

On Linux, the engine SHALL save the declared files of the apps that it finds as packages, under the names that a save from Windows gives them. It SHALL NOT change their bytes.

#### Scenario: Windows, then Linux, then Windows

- **WHEN** a save from Windows is restored on Linux, saved there without a change, and restored on Windows
- **THEN** each file that the module copies has its first bytes again
- **AND** each file that the module merges has its first values again
- **AND** a file that stayed behind is not changed
- **AND** a file with more than one place on Windows stays in the save

#### Scenario: A file that holds a login lies in a declared folder

- **WHEN** a declared folder on Linux holds a file that the module lists under `secrets`
- **THEN** the save does not hold this file

#### Scenario: Windows cannot store a name

- **WHEN** a declared folder on Linux holds a file whose name Windows cannot store, or two names that differ only in case
- **THEN** the save leaves out that file, or the second of the two, and names it
- **AND** the save opens on Windows

### Requirement: A view for another system says which files cross

`plan --target` SHALL say for each module whether its files cross in whole, in part or not at all, with the answer that `apply` on that system gives.

#### Scenario: Some files of an app stay

- **WHEN** a save holds one file of a module that crosses to the target and one that does not
- **THEN** `modules[].files` is `partly`
- **AND** `modules[].staying[]` names the file that stays

#### Scenario: Everything crosses

- **WHEN** all saved files of all modules cross to the host
- **THEN** there is no `config_not_carried` warning
- **AND** `staying[]` is empty
