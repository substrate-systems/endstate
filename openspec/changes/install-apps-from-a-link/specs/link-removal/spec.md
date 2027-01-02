## ADDED Requirements

### Requirement: A removal takes only a folder that is the one of Endstate

`links remove <number>` SHALL change nothing when the folder at the place is gone or has another identity than the recorded one, or when the engine sees a program of the folder run. When it cannot tell, it SHALL say so and go on only after a confirmation. The person SHALL be able to let Endstate forget an app, which deletes and moves no file. `links` SHALL list the apps with their numbers and SHALL change nothing.

#### Scenario: Unpacked again by hand

- **WHEN** a person moved the folder away and unpacked the same archive at the place
- **THEN** nothing is removed, because the folder is another one

#### Scenario: The app runs

- **WHEN** the engine sees a program of the folder run
- **THEN** nothing is removed, and the answer asks the person to close the app

#### Scenario: The person deleted the folder

- **WHEN** a person deleted the folder of an app by hand, and lets Endstate forget the app
- **THEN** no file is deleted or moved, and the app can be installed again

### Requirement: The list is enough to open an app and to show where it is from

`links` SHALL give for each app its link, page, version and publisher as the record has them. It SHALL give the whole path of the program only while the app is installed and its program files are unchanged. A row of a setup that is about an installation on this computer SHALL have the number of that installation.

#### Scenario: A changed program

- **WHEN** a program file of an app differs from the one that Endstate installed
- **THEN** the app is in the list without the path of its program

#### Scenario: Two saves with another ID for one app

- **WHEN** two saves have the same link under different IDs, and the app is installed
- **THEN** the row of each save has the same number, and the list has the app under it

### Requirement: A removal moves the folder aside and deletes nothing

A removal SHALL move the whole folder in one step to a place for removed apps on the same drive, SHALL replace nothing there, and SHALL compare the identity through the handle with which it moves the folder. The answer SHALL name the new place and its size. The engine SHALL never delete what lies there. When Windows refuses the move, every file SHALL still be at its place, and the app SHALL still count as installed.

#### Scenario: The app wrote its settings beside the program

- **WHEN** a person removes an app that has new and changed files in its folder
- **THEN** all of them lie in the folder that the answer names

#### Scenario: A file is open

- **WHEN** Windows refuses the move because a program holds a file of the folder
- **THEN** the app is installed as before, and the answer says why

### Requirement: The entry in the start menu goes with the app

After the folder moved, the entry in the start menu SHALL go to the same place when it has the recorded identity. Another entry SHALL stay. A failure SHALL be told, and the next command that changes apps from links SHALL try again.

#### Scenario: The person made an entry of their own

- **WHEN** the entry with the name of the app is not the one that Endstate made
- **THEN** it stays

### Requirement: An undo acts only on what its run installed

`rollback` SHALL remove an app from a link only when the run that it takes back made that installation, it is active, every file is as in the archive and no new file is in its folder. Otherwise it SHALL leave the app and say why. An installation that was removed or forgotten SHALL be named as that. `revert`, which takes back settings, SHALL change no app from a link.

#### Scenario: Removed and installed again

- **WHEN** a person removes an app, installs it again, and then takes back the first run
- **THEN** the present installation stays

#### Scenario: Work of the person in the folder

- **WHEN** a person takes back a run, and the folder of its app has a changed `.ini` file or one that came later
- **THEN** the app stays, and the answer names the folder and the command that removes it

#### Scenario: A setup with packages of Windows too

- **WHEN** a person takes back a run that brought packages of Winget or Chocolatey and an app from a link
- **THEN** the preview and the undo name each package as one that stays, and the app from the link with what becomes of it

### Requirement: The history knows a run before its app is there

The engine SHALL write the run and the ID of the app into the history directly before the app gets its place. Without that the app SHALL NOT be installed. `rollback` SHALL count a run as taken back when its app was removed, stays with changes or is not there any more. When the app could not be taken away at this moment, the run SHALL stay open.

#### Scenario: Only links in the run

- **WHEN** a run installed nothing but an app from a link
- **THEN** `rollback` finds that run and takes the app back, and an app of the run before stays

#### Scenario: The app of the run is open

- **WHEN** a person takes back a run while a program of its app runs
- **THEN** the app stays and the answer says why, and after the program closed the same command takes it back

#### Scenario: The app is open while a person goes back to a generation

- **WHEN** `rollback --to` leaves an app from a link because its program runs, and closes the run of that app for the packages that stay
- **THEN** a later rollback of that run still takes the app back

#### Scenario: The history cannot be written

- **WHEN** the engine cannot write the run into the history
- **THEN** the app is not installed, and nothing of it stays

### Requirement: A stop in the middle loses nothing

The engine SHALL write that a removal begins before it, and that it is done after it. After a stop between the two, the next command that changes apps from links SHALL look for the folder with the recorded identity. At its place the app is installed, at the place for removed apps it is removed. When it is at neither, the engine SHALL say that it is gone, and SHALL NOT call it removed. A command that only reads and a dry run SHALL change nothing, and SHALL say what is unfinished.

#### Scenario: A stop directly after the move

- **WHEN** the computer stops after the move and before the record says so
- **THEN** the next such command finds the folder at the new place, writes that the app is removed, and moves its entry in the start menu too

#### Scenario: The person moved it in the meantime

- **WHEN** the computer stops before the move, and the person moves the folder to a place of their own
- **THEN** the app is gone, and not removed

### Requirement: A removed app does not come back in a save

An app that was removed or forgotten SHALL give no row to a new save. A save that is brought up to date SHALL lose the row of a removed app, unless an active installation has that ID. The row of an app that was forgotten or is gone SHALL keep the page and lose the link. The engine SHALL know such a row by its ID, the checksum of the `zip` and the program together. Any other row SHALL stay as it is.

#### Scenario: Removed before the next save

- **WHEN** a person never answered whether an app started, removes it, and brings the save up to date
- **THEN** the save has no row for it

#### Scenario: Another program of the same archive

- **WHEN** a person removed the 32-bit program of an archive, and the save has the 64-bit one of the same archive
- **THEN** that row stays

#### Scenario: A row of the person

- **WHEN** a person wrote a row with the same ID and the same page by hand
- **THEN** the row stays as it is
