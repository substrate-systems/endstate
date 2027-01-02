## ADDED Requirements

### Requirement: The old computer proposes a disk by itself

`files places` SHALL list each connected external disk with its name, free space, file system and the systems that can read it. The app SHALL propose the one with an earlier copy of this computer, otherwise the one with the most free space. What is still missing SHALL fit, this computer SHALL be able to write the disk, and all three systems to read it. The free space SHALL include the unfinished files that stopped runs of this computer left there.

#### Scenario: Two disks

- **WHEN** 78 GB are selected, and an exFAT disk with 412 GB free and a stick with 20 GB free are connected
- **THEN** the screen proposes the disk, and the person typed no path

#### Scenario: No disk fits

- **WHEN** no connected disk has 78 GB free and none holds an earlier copy
- **THEN** the screen says that a disk with 78 GB free is needed, and proposes one as soon as it is connected

#### Scenario: A disk that only one system can read

- **WHEN** the only connected disk uses a Linux file system
- **THEN** the screen says that only another Linux computer can read it, before the copy starts

### Requirement: A disk is known by its path and a number of its volume

`files places` SHALL give each disk the number that its file system holds as `id`, or an empty one when the system gives none, and the answer of `files copy` SHALL give the name and the `id` of the disk that the run wrote to. The app SHALL NOT take two disks for one because of their name and size, and SHALL show disks with the same name with their letter or path.

#### Scenario: The disk comes back under another path

- **WHEN** the chosen disk is taken out and gets another letter when it is connected again
- **THEN** the app finds it by its `id`, and the copy goes on there

#### Scenario: Two equal disks

- **WHEN** two connected disks have the same name and size, and the person chooses the second one
- **THEN** the screen shows the path of both, and the copy goes to the second one

### Requirement: The app copies only to the chosen disk

While the screen is open the app SHALL keep looking at the disks, and it SHALL look once more right before each copy. When the chosen disk is not there, or when the answer names another disk, the app SHALL stop and say so, and SHALL NOT say that the files are on the chosen one.

#### Scenario: Another disk has the letter now

- **WHEN** a person chooses the disk `Backup`, and before the copy starts the disk `Photos` has its path
- **THEN** nothing is copied to `Photos`, and the app says that `Backup` is not there

#### Scenario: The disks change in the last moment

- **WHEN** the disk has no `id`, and the answer of `files copy` names another disk than the chosen one
- **THEN** the app names the disk of the answer, and does not say that the files are on the chosen one

### Requirement: The engine writes only with the expected disk

`files copy` and `files restore` SHALL take the `id` of the expected disk as `--disk-id`. They SHALL compare it when they start and right before the first write, and SHALL refuse another disk with `DISK_CHANGED` and write nothing. Without `--disk-id` they SHALL take the disk that they find. The app SHALL send the `id` of the disk that the screen names, unless it is empty, and SHALL ask for that disk or another choice after the refusal.

#### Scenario: The disk is swapped while the engine lists the files

- **WHEN** `files copy --disk-id` found the expected disk, and another disk has its path before the first write
- **THEN** the run ends with `DISK_CHANGED`, and nothing is on the other disk

#### Scenario: Another disk with a copy of the same name

- **WHEN** `files restore --disk-id` finds another disk at the path of the copy
- **THEN** the run ends with `DISK_CHANGED`, and this computer gets no file

#### Scenario: A disk without a number

- **WHEN** the system gives the chosen disk no `id`
- **THEN** the app sends no `--disk-id`, and compares the name in the answer

### Requirement: Only a connected external disk is proposed

The engine SHALL ask the system how a disk is connected. It SHALL NOT propose the system disk, an internal disk, a network drive or a cloud drive, and SHALL NOT format a disk.

#### Scenario: A large cloud drive

- **WHEN** a cloud drive with a letter of its own has more free space than the only connected stick
- **THEN** the screen proposes the stick

### Requirement: A person can choose a disk inside the computer

The app SHALL offer writable internal disks after the external ones, with name, size and free space, and SHALL NOT choose one by itself. It SHALL NOT offer the volume of the system or of the home folder. It SHALL say that a disk inside this computer does not help when the computer is lost or replaced as a whole. When a volume is on the same disk as the system or the home folder, it SHALL say that a copy there is no backup, and when the engine cannot tell, that it cannot tell.

#### Scenario: A second disk inside

- **WHEN** no external disk is connected and the computer has a second internal disk "Data"
- **THEN** nothing is chosen, the person can choose "Data", and the screen says that it does not help when the computer is lost or replaced as a whole

#### Scenario: A second volume on the disk of the system

- **WHEN** the person chooses a volume that is on the same disk as the system
- **THEN** the copy is allowed, and the screen says that it is the same disk and no backup

### Requirement: A disk that Windows left in use is named with its cause

When Linux opened a volume with NTFS only for reading, or did not open it, the app SHALL say that Windows can have left it in use, and SHALL name the step in Windows. It SHALL say so where the person copies and where the person takes the files back. Files on a volume that is open only for reading SHALL still come back. Endstate SHALL NOT mount or repair a volume.

#### Scenario: Open only for reading

- **WHEN** the only second disk is an NTFS volume that Linux opened only for reading
- **THEN** the old computer names Fast Startup and hibernation as the cause and the step in Windows, and writes nothing

#### Scenario: Not open on the new computer

- **WHEN** the copy is on an NTFS volume that Linux did not open
- **THEN** the new computer names the volume, asks to open it in the file manager, and names the step in Windows when that fails

### Requirement: The new computer finds the copy by itself

The app SHALL look for a copy only in the folder `Endstate` at the top of each connected disk, also when a disk is connected later. It SHALL show the disk, the name of the old computer, the date, the number of files and their size, the newest copy first. When the disk holds copies of two accounts of one computer, it SHALL show the account too. It SHALL start nothing without a click, and SHALL treat a found setup like one that the person received.

#### Scenario: The disk is connected

- **WHEN** Endstate is open on the new computer and the person connects the disk
- **THEN** the Set up screen shows the copy, and nothing is written before the click

#### Scenario: Two accounts of one computer

- **WHEN** Anna and Ben each copied their files from `Old laptop` to the same disk
- **THEN** the screen shows "Old laptop, Anna" and "Old laptop, Ben" as two copies

### Requirement: A renamed or moved folder can be chosen on the new computer

When an external disk has no folder `Endstate` at its top, the new computer SHALL say that it found no copy there, and SHALL let the person choose a renamed or moved folder. The old computer SHALL treat such a disk as one without an earlier copy, and SHALL show how much it will copy before it writes.

#### Scenario: The folder was renamed

- **WHEN** a person renamed `Endstate` to `Backup December` and connects the disk to the new computer
- **THEN** the screen says that it found no copy on this disk, and after the person chose the folder it shows the copy

#### Scenario: The folder was moved before a second run

- **WHEN** a person moved the folder `Endstate` away from the top of the disk, and starts a second run on the old computer
- **THEN** the button shows the size of the full copy, a new folder appears, and the moved one does not change

### Requirement: Each computer has its own folder on the disk

Each run SHALL make a random ID, save it in the state folder of its account before the first write to the disk, and write it into the first line of its list. When it cannot save the ID, it SHALL NOT start. A run SHALL continue in a folder only when this computer knows the ID of the newest list there. Otherwise it SHALL leave that folder unchanged and make a new one, with a number after the name when the name is taken.

#### Scenario: The same computer again

- **WHEN** a computer copied 1,000 files, two of them changed since, and the person starts the copy again
- **THEN** the two files are copied into the same folder, and no second folder appears

#### Scenario: Two computers with the same name

- **WHEN** a second computer with the name `Old laptop` copies its files to the same disk
- **THEN** it gets the folder `Old laptop (2)`, and no byte in the folder of the first one changes

#### Scenario: A cloned computer wrote in between

- **WHEN** a second computer has a copy of the state folder of the first one and copied its files into the shared folder, and then the first one starts a run
- **THEN** the first one makes a new folder, and no byte in the shared folder changes

#### Scenario: A cloned computer, and nobody wrote in between

- **WHEN** a second computer has a copy of the state folder of the first one, and the newest list in the folder is older than the clone
- **THEN** its first run continues in this folder

#### Scenario: The state folder comes from an old backup

- **WHEN** a person restored the state folder from a backup that is older than the last run
- **THEN** the next run makes a new folder, and no byte in the earlier folder changes

#### Scenario: The disk is pulled out in the first run

- **WHEN** the disk disappears in the first run after some files were copied, and the person connects it and starts again
- **THEN** the run continues in the same folder

### Requirement: One run at a time

Only one run of the engine on a computer account SHALL write files at a time. A second one SHALL change nothing, end and say why.

#### Scenario: Two runs

- **WHEN** a copy runs, and the same command starts a second time
- **THEN** the second one ends with an error, and the first one goes on

### Requirement: Nothing that an earlier run saved drops out

Each run SHALL write a list of its own, which SHALL get its real name only after its first line was flushed. It SHALL NOT change an earlier list or remove a finished file. A changed file SHALL take the place of its earlier version, but only when the disk still holds exactly a version that this computer wrote. Both computers SHALL read all lists. The result SHALL say how many files come only from an earlier run.

#### Scenario: First everything, then only Pictures

- **WHEN** a person copies Documents and Pictures, and in a second run only Pictures
- **THEN** the new computer offers the documents of the first run and the newest version of each picture

### Requirement: Complete speaks for every run

The first line of each list SHALL hold the places that the run selected. `complete` SHALL speak for everything that was ever chosen for the copy, on both computers. The result SHALL name each place that a damaged list, a missing list, a run that stopped or a failed file left open, and SHALL stay `incomplete` until a later run covers that place.

#### Scenario: A stopped run, then only Pictures

- **WHEN** a run over Documents and Pictures stops, and a second run over Pictures alone finishes
- **THEN** the second result is `incomplete` and names Documents as `run_not_finished` on both computers, until a later run covers Documents

#### Scenario: An earlier list is damaged or gone

- **WHEN** the list of an earlier run cannot be read, or its number is missing
- **THEN** both computers name the places that it can have held, and neither says `complete` before a later run covers them

### Requirement: Complete means read back in this run

`files copy` SHALL say `complete` only when everything that was ever chosen for the copy, and that the engine cannot name as missing, was read back from the disk and compared in this run. A run SHALL also read the files that only earlier runs brought, and SHALL name each one that the disk does not hold any more or holds with other bytes. Such a file SHALL keep the state at `incomplete`. A dry run SHALL look only at the presence and size of these files.

#### Scenario: Somebody deleted files on the disk

- **WHEN** a person deleted or changed a document on the disk, and a later run takes only Pictures
- **THEN** the result is `incomplete` and names the document as `missing_on_disk` or `check_failed`, and a later run over Documents copies it again

#### Scenario: A file is gone from both sides

- **WHEN** a file was deleted on the old computer and on the disk
- **THEN** no run says `complete`, and each one names the file

### Requirement: A chosen place that is not there is named

`files copy` SHALL name each chosen place whose folder is not there. The state SHALL be `incomplete` with the reason `place_missing` when the person named the place or when an earlier run had it, until a run finds the folder again. A usual place in the home folder that no run ever had SHALL only be named. `files restore` SHALL do the same for a place that the person names and that is not in the copy.

#### Scenario: The drive with the documents is off

- **WHEN** an earlier run had Documents, the drive with that folder is off, and the person starts the copy again
- **THEN** the result is `incomplete` and names Documents as `place_missing` on both computers, and the documents on the disk stay

#### Scenario: A computer without a music folder

- **WHEN** a computer never had a Music folder, and the person copies without choosing places
- **THEN** the result names Music as not there, and can be `complete`

### Requirement: Files that cannot come along are named beside complete

A link, a file on another volume below a place, a file that is only in the cloud, and an entry that is no file of the person SHALL NOT keep the state from `complete`. They are the only exception to "everything that was chosen". The result SHALL name them in `leftOut` with their reason, number and size, and an app SHALL name them in the same place where it says that the files are on the disk.

#### Scenario: One link in Documents

- **WHEN** Documents holds a link, and every other file was copied and read back equal
- **THEN** the state is `complete`, and `leftOut` names one file with the reason `link`

### Requirement: A place outside the home folder is not one that never existed

When the path of a usual place leads out of the home folder, also through a link, or to a known drive that is not mounted, and no file is there, the state SHALL be `incomplete` with the reason `place_missing`. This holds for the first run too, and without a choice of places. An empty folder on a mounted drive SHALL NOT count as missing.

#### Scenario: The drive leaves an empty folder

- **WHEN** a Linux system mounts a drive on `Pictures` in the home folder, the drive is off, and `Pictures` is there without a file
- **THEN** `files scan` gives `missing`, `away` and `empty` for Pictures, and the copy is `incomplete` with `place_missing`

#### Scenario: The first run without the drive

- **WHEN** the person moved Documents to a second drive, that drive is off, and the first copy starts without a choice of places
- **THEN** the result is `incomplete` with `place_missing` for Documents, on the new computer too, and a later run with the drive on can be `complete`

### Requirement: The app names a place that is away

`files scan` SHALL mark a usual place that is not there, and whose path leads out of the home folder, with `away`. The app SHALL name it before the copy. It SHALL either ask the engine for it, or say in the receipt and beside the last sentence that nothing from it is on the disk.

#### Scenario: The look at the files names the place

- **WHEN** Documents lies on a drive that is off, the home folder has no Music folder, and `files scan` runs
- **THEN** Documents is `missing` with `away: true`, and Music is `missing` with `away: false`

#### Scenario: The person leaves the place out

- **WHEN** the person takes the tick from a place that is `away`, and the copy of all other places is `complete`
- **THEN** the receipt names the place as one that is not on the disk, before any word about the old computer

### Requirement: The newest run wins, not the clock

The newest entry of a path SHALL win by the number of its run, not by the clock.

#### Scenario: The clock was wrong

- **WHEN** the second run has an earlier date than the first one
- **THEN** the entries of the second run still win

### Requirement: A name on the disk belongs to one path

A name on the disk that belongs to another path, in this or an earlier run, SHALL NOT be used again.

#### Scenario: Names that differ only in case

- **WHEN** one run copied `Notes.txt`, and a later run finds `notes.txt` in the same folder
- **THEN** both contents are on the disk under different names, and both original names are in the lists

### Requirement: A damaged entry counts for one file only

The engine SHALL flush each copy, then write and flush its entry, and only then give the file its real name. An entry that is cut off or cannot be read SHALL count as one file that is not finished, and SHALL NOT make the list unreadable. When a file does not fit its newest entry but fits an earlier one, it SHALL arrive and be named as the older version.

#### Scenario: The disk is pulled out in the middle of an entry

- **WHEN** 1,000 files were chosen, and the disk disappears while the entry of file 601 is written
- **THEN** the new computer offers 600 of the 1,000 files, says that one is not finished and 399 were not copied, and the next run copies file 601 again

#### Scenario: A new version was not finished

- **WHEN** the disk disappears after the entry for a new version of `Letter.docx`, but before the new version got its name
- **THEN** the earlier version arrives and is named as the older one

### Requirement: A run removes only its own temporary files

The temporary name of a file on the disk SHALL hold the ID of the run. Before the space check, the next run in the same folder SHALL remove the temporary files with an ID that this computer knows, and no others. The new computer SHALL count a temporary file as not finished, not as a file without an entry.

#### Scenario: Two cut-off files

- **WHEN** the folder holds a cut-off film of an earlier run of this computer, and a temporary file with an ID that this computer does not know
- **THEN** the next run removes the cut-off film and leaves the other file unchanged

### Requirement: Files without an entry are named

`files restore` SHALL NOT bring in a file of the copy that has no readable entry. The new computer SHALL name such files with their number and folder, and SHALL say that they are still on the disk. A later run of the old computer SHALL NOT replace such a file. It SHALL add an entry when the content is the same, and otherwise SHALL store its own file under another name on the disk. The same SHALL hold for a file that a person changed on the disk.

#### Scenario: A file without an entry

- **WHEN** the folder `Pictures/2019` on the disk holds 12 files that are in no list
- **THEN** the screen names 12 files in `Pictures/2019`, none of them arrives, and all other files do

#### Scenario: A person put a file there by hand

- **WHEN** a person put another `Letter.docx` into the copy, and the old computer then copies its own `Letter.docx` for the first time
- **THEN** both files are on the disk, the one of the old computer arrives as `Letter.docx`, and the other one is named

### Requirement: One button saves the setup and copies the files

On the old computer, one click SHALL save a new setup file and the selected files into one folder below `Endstate` on the disk, and SHALL then check the files. An upload to the online backup SHALL run only after the save that writes the record of the disk into the setup file. A problem with one part SHALL NOT stop the other part.

#### Scenario: The settings of one app cannot be saved

- **WHEN** the save reports a warning for one app
- **THEN** the files are still copied and checked, and the result names the warning

### Requirement: The list names what comes along and what does not

`files scan` SHALL list the person's Desktop, Documents, Pictures, Music, Videos and Downloads folders as the system reports them, and each folder that the person adds, with the number and size of the files. Downloads SHALL NOT be selected at first. For each file that cannot come along it SHALL give a reason code. It SHALL NOT change, open or download a file.

#### Scenario: A very large number of files

- **WHEN** the folders hold 500,000 files
- **THEN** the result gives totals for each folder and reason, and the path of a file with all names

### Requirement: Places outside the chosen folders are named

`files scan` SHALL name, with a size where the system reports one: other disks, mounted network and cloud drives, visible folders and files in the home folder that are not included, folders on the system disk that the system did not make, the shared folder of all users, and stored mail of a known mail program. It SHALL name hidden folders and app data in one line. It SHALL NOT enter a network drive, a cloud drive or the home folder of another person that the person did not add.

#### Scenario: A second disk and a cloud drive

- **WHEN** a Windows computer has a disk `D:` and a cloud drive mounted as `G:`, and the person added neither
- **THEN** the list names both as not included and reads no file on `G:`

#### Scenario: Photos outside the home folder

- **WHEN** a Windows computer has `C:\Photos` with 30 GB and files in `C:\Users\Public`, and the person added neither
- **THEN** the list names both with their size as not included

#### Scenario: Mail on the computer

- **WHEN** Thunderbird stores mail on the computer
- **THEN** the list names the mail with its size as not included, and how to export it

### Requirement: What cannot be looked into is said

When the engine cannot read a folder, or cannot know whether its content is complete, the list SHALL say so with the reason, and SHALL NOT count it as complete. A photo library of the Photos app SHALL always carry the note that originals can be missing, with the step that downloads them.

#### Scenario: A photo library with originals in the cloud

- **WHEN** a Mac keeps some originals only in the cloud, and the person chose Pictures
- **THEN** the list says that Endstate cannot tell whether every original is there and names the step in Photos, before the copy starts

#### Scenario: A folder without access

- **WHEN** the system denies access to a chosen folder
- **THEN** the list names the folder as `not_readable` and does not show it as empty

### Requirement: Cloud-only files are named and not downloaded

The engine SHALL detect a file that is only in the cloud from its attributes, before it opens the file. It SHALL count and name such files, and SHALL NOT download them. It SHALL copy a file of a cloud folder that is on the computer like any other file, and SHALL NOT report it as a link.

#### Scenario: Photos that are only in the cloud

- **WHEN** 300 of 1,000 photos are marked as only in the cloud
- **THEN** 700 are copied, 300 are named as `cloud_only`, and none of the 300 is downloaded

### Requirement: Nothing starts without enough space

Before it copies, the engine SHALL compare the free space of the target with what is still missing there: new files, the growth of changed files, and room for the largest file that is replaced. On the new computer it SHALL keep a reserve of 5 GB. It SHALL refuse a file above the size limit of the target's file system. When the rest does not fit, it SHALL copy nothing and SHALL state the missing amount.

#### Scenario: A pulled stick continues

- **WHEN** a stick of 128 GB was pulled out after 60 of 78 GB, and the person starts the copy again
- **THEN** the space check counts the missing 18 GB, and the copy continues

#### Scenario: Bringing in continues

- **WHEN** the new computer had 100 GB free and stopped after 60 of 80 GB, and the person runs the command again
- **THEN** the space check counts the missing 20 GB and the reserve, and the command continues

#### Scenario: A new computer that is too small

- **WHEN** the copy has 80 GB and the new computer has 69 GB free
- **THEN** nothing is written, and the result states the missing 16 GB with the reserve

#### Scenario: A large video on FAT32

- **WHEN** a selected video has 5 GB and the disk uses FAT32
- **THEN** the engine names the video and the limit before it copies anything

### Requirement: A copy can continue after an interruption

The engine SHALL give a file its real name on the disk only when it is complete and flushed. An entry of the list SHALL be written only after the content of its file and the names of all folders above it were flushed. The last flush SHALL come before the line that says that the check passed, and that line SHALL be the last one. A later run SHALL skip complete files and copy a file again that changed since. The result SHALL account for each selected file.

#### Scenario: The disk is pulled out

- **WHEN** the disk disappears after 600 of 1,000 files, and the person connects it and starts the copy again
- **THEN** the 600 files are not copied again, and no incomplete file has a real name

#### Scenario: The disk is pulled out after the end

- **WHEN** the disk is pulled out at any step of a run, or right after a run said `complete`, and no run before it gave `disk_not_flushed`
- **THEN** each file that a list on the disk names as finished is there with its whole content and all its folders, except the one that the run was working on, which the next run copies again

#### Scenario: A file is in use, changes or disappears

- **WHEN** a selected file is held open by another program, changes during two attempts, or is deleted before its turn
- **THEN** the result names it as `in_use`, `changed_while_copying` or `gone`, and the other files are copied

### Requirement: An empty promise of the system is not enough

The engine SHALL NOT rely on a flush that the system accepts but that brings no name to the disk. On such a disk it SHALL use another way that does, before it says `complete`.

#### Scenario: A second run replaced files on a disk with exFAT or FAT32

- **WHEN** a second run brought new versions of files to the disk and said `complete`, and the disk is pulled out at once
- **THEN** the disk holds the new version of each file

### Requirement: Every copy is checked from the disk

After the copy, the engine SHALL read every chosen file back from the disk, past the memory of the system, and compare its SHA-256 with that of the source. This includes a file that an earlier run copied. When the system still remembers a file, the result SHALL ask the person to connect the disk again before the check. A result SHALL call a file checked only after this comparison.

#### Scenario: The disk returns other bytes

- **WHEN** one file reads back with other bytes
- **THEN** the result names it as `check_failed` and does not count it as checked

### Requirement: The limits of a check are named

The documentation SHALL name what a check cannot see: a file system can answer from its memory for a small file that it keeps in its own records, until the disk was connected again. It SHALL also say that `complete` proves nothing after a run with `disk_not_flushed`, until the memory of the system was cleared.

#### Scenario: A small file on NTFS under Linux

- **WHEN** a file of some hundred bytes was copied to a disk with NTFS, and the file system answers the read from its own records
- **THEN** the file counts as checked, and the contract says that such a file can come from the memory

### Requirement: The check says when it is not possible

When nobody can say whether the bytes came from the disk, the engine SHALL still read and compare every file, and SHALL repair or name each one that differs. Then the check SHALL be `not_run` and the state SHALL NOT be `complete`. The result SHALL say that the check is not possible, and SHALL NOT ask to connect the disk again when that does not help.

#### Scenario: Nobody can say where the bytes came from

- **WHEN** the engine cannot tell a read from the disk from a read from the memory, nor one connection of the disk from the next
- **THEN** the result has `check: "not_run"`, the state `incomplete` and the warning `check_not_possible`

#### Scenario: A damaged file where no check is possible

- **WHEN** a file on such a disk holds other bytes than its original
- **THEN** the run copies it again, or names it as `check_failed` when the original is gone

### Requirement: A new connection makes the check possible

When the engine can tell one connection of the disk from the next, it SHALL ask to connect the disk again instead of saying that no check is possible. After that it SHALL count each file as checked that was written before the disk was connected and that reads back equal.

#### Scenario: The disk is connected again on Linux

- **WHEN** a run over a disk with a FUSE file system ended with `check_needs_reconnect`, and the person connects the disk again and starts the same command
- **THEN** the second run compares every file and says `complete`

### Requirement: A refused flush is no promise

When the system refuses to bring the names in a folder to the disk, and has no other way to do it, `files copy`, `files restore` and `files undo` SHALL NOT say `complete`, and SHALL give the warning `disk_not_flushed`. They SHALL still finish their work.

#### Scenario: A disk whose folders cannot be flushed

- **WHEN** the system refuses the flush of a folder on the disk, and all files read back equal
- **THEN** the state is `incomplete` with `disk_not_flushed`, and the run finished its work

### Requirement: An error of a flush is never hidden

After a flush that failed, `files copy`, `files restore` and `files undo` SHALL stop, or end with the state `incomplete` and the warning `disk_not_flushed`. They SHALL NOT take a later flush as proof for the same run, and SHALL NOT write in the list or the journal that the run finished.

#### Scenario: A flush fails once

- **WHEN** one flush of a file, a folder or the volume fails, and every later one succeeds
- **THEN** the run does not say `complete`, and the next run finishes the work

### Requirement: The warning says what to do before the next run

The run after `disk_not_flushed` can find in the memory of the system what the disk does not have, and can then say `complete`. So the answer SHALL say what clears that memory: connect the disk again before the next `copy`, or restart the computer before the next `restore` or `undo`. It SHALL say to keep the old computer, or the disk with the copy, until then.

#### Scenario: A restore after a flush that failed

- **WHEN** `files restore` gives the warning `disk_not_flushed`
- **THEN** `terminalHint` says to restart the computer before the same command runs again, and not to erase the disk before that

### Requirement: A step that is due is not forgotten

`files places`, `files restore` and `files undo` SHALL give `computerStart`, a value that changes only when the computer starts, or an empty one. The app SHALL remember that a restart is due, or that a disk has to go out, across its screens and when it is closed. It SHALL offer no run before that happened. An empty value SHALL count as "not restarted".

#### Scenario: The person goes on without the restart

- **WHEN** `files restore` gave the warning `disk_not_flushed`, and the person closes the app, opens it again and chooses the same copy
- **THEN** the app asks for the restart and offers no restore and no undo, until `files places` gives another `computerStart`

#### Scenario: The clock is set, or the computer sleeps

- **WHEN** somebody sets the clock of the computer, or the computer sleeps and wakes up
- **THEN** `computerStart` stays as it is

### Requirement: A restore and an undo that finished are on the disk

Before `files restore` or `files undo` says `complete`, the engine SHALL flush the content, the name and all new folders of each file that the run brought or moved, in a way that works on the file system where the engine knows one. On macOS, a name can stay in the memory of a drive that does not hold the state folder.

#### Scenario: The power goes away right after the end

- **WHEN** `files restore` or `files undo` said `complete` on Windows or Linux, no run before it gave `disk_not_flushed`, and the power of the computer goes away at once
- **THEN** each file that the run brought or moved is there under its new name with its whole content

### Requirement: Complete of a restore has its own meaning

`complete` of `files restore` SHALL mean that the content of each file was equal when it was read, and that every flush said yes. The engine SHALL read a new file back past the memory of the system where the system allows it. The documentation SHALL NOT claim that for macOS, or for a file that was already on the computer.

#### Scenario: A file is already there

- **WHEN** a file with the same content is already on the new computer
- **THEN** the run compares it through the memory of the system, writes nothing for it, and can say `complete`

### Requirement: Names survive the way between systems

The engine SHALL store a file under a changed name when Windows does not allow the original, when the original is longer than 255 bytes, or when two names in one folder differ only in case or Unicode form. The list SHALL keep the original name. On the new computer the file SHALL get its original name when that system allows it, and otherwise the result SHALL name both.

#### Scenario: Linux to Windows

- **WHEN** a folder on Linux holds `Plan: draft.txt`, `Notes.txt` and `notes.txt`
- **THEN** all three arrive on Windows with their content, and the result names each changed name

#### Scenario: Linux to Linux over an exFAT disk

- **WHEN** the same folder goes to another Linux computer
- **THEN** all three have their original names

### Requirement: Date and marks survive

The list SHALL hold for each file the date of the last change, whether it can be run, and whether it came from the internet. It SHALL NOT hold the address that it came from. The new computer SHALL set the date and each mark that its system knows before the file gets its real name. The owner, the access rights and the tags of a Mac SHALL NOT come along, and the documentation SHALL say so.

#### Scenario: A downloaded program over an exFAT disk

- **WHEN** a program that Windows marked as coming from the internet goes to another Windows computer over an exFAT disk
- **THEN** the program carries the mark there, and Windows warns as on the old computer

### Requirement: Links are not followed

The engine SHALL NOT follow a symbolic link or a junction, and SHALL NOT enter another volume below a chosen folder. It SHALL name each of them.

#### Scenario: A link out of the folder

- **WHEN** Documents holds a link to a system folder
- **THEN** the system folder is not copied and the link is named

### Requirement: Each folder arrives in the matching folder

`files restore` SHALL put each folder into the matching folder of the new system, and each folder that the person added into `From <computer>/Other folders` in the home folder.

#### Scenario: From one system to another

- **WHEN** a copy holds `Pictures` and an added folder `Projects` from Windows, and the new computer runs Linux
- **THEN** the pictures arrive in the folder that Linux uses for pictures, and the other files in `From Old laptop/Other folders/Projects`

### Requirement: No file on the new computer is replaced

When other content exists under a file's name, it SHALL keep the existing file and use the name with ` (old computer)`, then with a number, for the new one. When the same content exists under one of these names, it SHALL write nothing for that file. The last step SHALL fail when the name exists, also when another program made it a moment before.

#### Scenario: Two versions of a letter

- **WHEN** both computers have `Letter.docx` with different content
- **THEN** the existing file keeps its bytes and name, and the other one arrives as `Letter (old computer).docx`

#### Scenario: A second run

- **WHEN** the same command runs again after `Letter (old computer).docx` arrived
- **THEN** it writes nothing, and no third letter appears

#### Scenario: The same file exists only in the cloud

- **WHEN** a signed-in cloud folder on the new computer lists `Photo.jpg` as cloud-only
- **THEN** it is not downloaded, no second one is written, and the result names it as `not_compared`

### Requirement: A file gets its real name on the new computer only after the check

`files restore` SHALL first write each file into a folder of its own on the same volume, compare its content with the list, record the planned name, and only then give it that name. A later run SHALL finish or remove what an interrupted run left in that folder. When the destination cannot give a name without the risk of replacing a file, the engine SHALL write nothing there and SHALL say so.

#### Scenario: The new computer stops while bringing in

- **WHEN** the computer stops in the middle of `Film.mp4`, and the person runs the command again
- **THEN** no cut-off `Film.mp4` was ever in Videos, the complete one arrives under its own name, and no ` (old computer)` version appears

#### Scenario: The disk is damaged

- **WHEN** a file on the disk no longer has the content that the list names
- **THEN** it does not arrive, and the result names it as `check_failed`

### Requirement: One folder or file does not stop the others

A folder that cannot take a file safely SHALL count for itself only, and the other folders of its place SHALL arrive. When one file cannot get its name, the engine SHALL name it and go on.

#### Scenario: One folder is on another volume

- **WHEN** `Pictures/2019` on the new computer is another volume that cannot give a name safely
- **THEN** the files of that folder are named as `destination_unsafe`, and all other pictures arrive

#### Scenario: Another program holds a new file

- **WHEN** a virus scanner on Windows holds a file at the moment when it gets its name
- **THEN** the engine tries a few more times, then names the file as `in_use`, and the other files arrive

### Requirement: The list on the disk is not trusted

`files restore` SHALL refuse an entry whose path leaves the target folder or passes through a link. It SHALL hold a limit for the length of a line, the size and the number of the lists, and one limit for all entries, names, versions and places together. `files places` SHALL read only the first and the last line of a list.

#### Scenario: A changed list

- **WHEN** the list on the disk holds the path `../../example`
- **THEN** the engine refuses that entry and writes nothing outside the target folder

### Requirement: No file from the disk starts by itself

`files restore` SHALL NOT bring a file that a system or a program uses without a click: `desktop.ini`, `Thumbs.db`, `.DS_Store`, `.localized` and, on Windows, the profile folders of PowerShell in Documents, under whatever name the system finds them. It SHALL name each of them.

#### Scenario: A program that starts by itself

- **WHEN** the copy holds `Documents/PowerShell/profile.ps1` and the new computer runs Windows
- **THEN** the file does not arrive and the result names it as `starts_by_itself`

### Requirement: A destination that a cloud service manages is named first

When a destination folder belongs to a known cloud service, the screen SHALL name the service and the size that it would upload. It SHALL select a folder outside of the service first, and SHALL let the person choose the folder of the service. It SHALL compare the size with the free space of the account where that can be read, and otherwise SHALL say that it cannot tell. It SHALL refuse a cloud drive with a letter or mount of its own as a destination.

#### Scenario: Documents belong to OneDrive

- **WHEN** 42 GB go into a Documents folder that OneDrive manages, its free space cannot be read, and the person changes nothing
- **THEN** the screen says that OneDrive would upload 42 GB and that Endstate cannot tell whether they fit, and the files arrive in a folder that OneDrive does not manage

### Requirement: The setup file names the disk with the files

A setup file that is saved together with files SHALL hold a record in `metadata.json`: the names of the disk and the folder, the ID of the run, how many files were chosen, their size, and the date. It SHALL NOT hold a file name. A shared setup SHALL NOT hold the record. When a setup with a record is opened and no connected disk has the copy of that run, the app SHALL name the disk and the number of files that were chosen. It SHALL NOT say from the record that they are on the disk.

#### Scenario: Only the setup file is there

- **WHEN** a person opens the setup from the online backup, and the disk `Backup` is not connected
- **THEN** the app says that 4,812 files were chosen for the disk `Backup` and asks for the disk, and the apps and settings can still be restored

### Requirement: A setup with a password leaves no readable one on the disk

`files copy --setup-record <file>` SHALL write the record into that setup before the first file is copied, and SHALL NOT put the setup, or a part of it, on the disk at any moment. When the person chooses a password, the app SHALL capture into a folder of its own, run `files copy --setup-record` with that setup, and then lock it to the chosen place, which can be the same disk.

#### Scenario: Documents and a setup with a password on one disk

- **WHEN** a run with `--setup-record` ended, and the setup was then locked into the folder of the copy
- **THEN** the only setup on the disk that came from it is the locked one, and after `unlock` the setup names this disk and this run

#### Scenario: The run ends in the middle

- **WHEN** a run with `--setup-record` is killed at any step
- **THEN** nothing of the setup is on the disk

#### Scenario: The record cannot be written

- **WHEN** the setup for `--setup-record` cannot take the record
- **THEN** the files are still copied, and the result says so with `setup_not_saved`

### Requirement: A setup that must not go along is refused first

Before it writes anything, `files copy` SHALL refuse a locked setup for `--setup` and for `--setup-record`, and both options together. For `--setup-record` it SHALL also refuse a setup that lies on the disk or in a folder that the run copies.

#### Scenario: The setup would come along as a document

- **WHEN** the setup for `--setup-record` lies in Documents, and the run copies Documents
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR`, and nothing is on the disk

#### Scenario: The setup is locked already

- **WHEN** `--setup` or `--setup-record` names a locked setup
- **THEN** the command fails with `SAVE_LOCKED`, the setup did not change, and nothing is on the disk

### Requirement: A copy belongs to a setup by its runs

`files places` SHALL name the runs of each copy, at most 100, and SHALL say when there can be more. A copy belongs to a setup when the run of the setup is one of them. The app SHALL take that copy without a question, and SHALL take each number and date from its newest run.

#### Scenario: The copy went on after the setup

- **WHEN** a setup was kept after the first run, "Copy again" made a second run on the same disk, and that disk is connected
- **THEN** the app takes the copy with the numbers and the date of the second run

#### Scenario: The newest run is not complete

- **WHEN** the second run left files open, and the person brings the files
- **THEN** the app does not say "all", and says nothing about erasing the disk

### Requirement: Another copy is the choice of the person

The app SHALL offer each readable copy that does not belong to the setup with its computer, its date and its number of files, and SHALL bring it only when the person chooses it. After that it SHALL say that the setup speaks of another copy. It SHALL NOT say "all", name the step of erasing the disk, or say that files are missing in the chosen copy.

#### Scenario: Two disks with one name

- **WHEN** the copy of the setup is on one disk `Backup`, another copy is on another disk `Backup`, and only the second one is connected
- **THEN** the app takes nothing by itself, says that the copy of this setup is not on a connected disk, and offers the other copy as what it is

### Requirement: An unknown run is not a missing copy

When no copy has the run of the setup, and a list of a connected copy is gone, damaged or beyond the 100 runs, the app SHALL say that it cannot tell whether the copy of the setup is there. It SHALL NOT say that the files or the copy are missing.

#### Scenario: The first list is damaged

- **WHEN** the setup names the first run, and nobody can read the list of that run
- **THEN** the app says that it cannot tell, and offers the copy to the person

### Requirement: Two copies with the same runs

A person can copy the folder of a copy by hand, or make a second disk the same as the first. When both copies have the run of the setup, the app SHALL take the one that has the newest run of the other one too. When both have the same newest run, it SHALL take one of them without a question. When each went on for itself, it SHALL let the person choose.

#### Scenario: The first disk went on

- **WHEN** a second disk is the same as the first one, the old computer then copies to the first one again, and both are connected
- **THEN** the app takes the copy on the first disk

### Requirement: The setup is kept again after each run

After each run that saved the setup on the disk, or that wrote the record into it, the app SHALL keep the setup again on this computer, in the place of the one from the run before, and SHALL give it to the automatic online backup.

#### Scenario: A file was open at the first run

- **WHEN** the first run could not copy a file, and the person presses "Copy again"
- **THEN** the setup on this computer names the second run, and there is one file and not two

### Requirement: Waiting for a disk does not hold it

The app SHALL ask for the disks with `files places --quick` while it waits, and `--quick` SHALL NOT go through the folders of a copy.

#### Scenario: A large earlier copy

- **WHEN** the Save screen is open and the disk holds an earlier copy with 100,000 files
- **THEN** a look at the disks opens only the lists of the copy

### Requirement: Both computers say whether the copy was checked

Each list on the disk SHALL hold the state of the check of its run as `passed`, `failed` or `not_run`, and the files that failed. The app SHALL say this state on the old computer after the copy, and on the new computer when it shows the copy. It SHALL say that a number of files "are on the disk" only for files that a finished check found equal.

#### Scenario: The check was stopped

- **WHEN** a person stops the check on the old computer and connects the disk to the new one
- **THEN** both computers say that the files were copied and not checked, and neither says that all of them are on the disk

### Requirement: The files can be taken back

`files undo` SHALL move each file that the run brought and that is unchanged into one folder on the same volume, with the folders that it was in. It SHALL keep and name every changed file. It SHALL work without the disk and the old computer, and SHALL delete nothing. The app SHALL offer to delete that folder as a second step, and SHALL first warn that it can be the only copy. `revert` SHALL NOT move or remove personal files.

#### Scenario: A file was edited after the move

- **WHEN** the person edited one of 100 files and takes the files back without the disk
- **THEN** 99 files are in the one folder, and the edited one stays in its place and is named

#### Scenario: Documents on a FAT32 drive

- **WHEN** Documents lies on a drive with FAT32 or exFAT under Windows, which gives a file that moves a new identity, and the person takes the files back
- **THEN** each file with unchanged content is in the one folder, and none is named as changed

#### Scenario: Two photos with the same name

- **WHEN** the run brought `Pictures/2019/a.jpg` and `Pictures/2020/a.jpg`, and the person takes the files back
- **THEN** both are in the one folder under `Pictures/2019` and `Pictures/2020`

#### Scenario: Deleting what was taken back

- **WHEN** the person chooses to delete that folder while the disk with the copy is not connected
- **THEN** the app warns that it can be the only copy, and deletes only after a second click

### Requirement: An undo that did not end names its restore

After a flush that failed, and after a stop, the answer of `files undo` SHALL name the ID of the restore that it worked on, and the message and the hint for the terminal SHALL name the command with `--run-id`. `files undo` with that ID SHALL NOT touch the files of another restore.

#### Scenario: A flush fails, and an older restore is there

- **WHEN** a computer has two restores, a flush fails during the undo of the newer one, and the person repeats `files undo` with the ID in the answer
- **THEN** the files of the newer one are taken back, and those of the older one stay

#### Scenario: The person stops an undo after a flush that failed

- **WHEN** a flush failed during `files undo`, and the person stops the run after it
- **THEN** the state is `stopped`, and the warnings name `disk_not_flushed`

### Requirement: Taking back can be repeated

`files undo` SHALL be repeatable until nothing is left that it could still take, and SHALL then say so. It SHALL keep files in a folder that is not there open as `place_missing`. A restore that was tried, and of which nothing can be taken now, SHALL NOT stand in the way of an older one.

#### Scenario: The drive with the brought files is off

- **WHEN** the drive with the brought documents is off during the first `files undo`, and on during a second one
- **THEN** the first one names the documents as `place_missing`, and the second one takes them back

#### Scenario: Another program held a file

- **WHEN** another program holds one file during the first `files undo`, and the person runs it again after that program has ended
- **THEN** the second run moves that file into the same folder, and a third one says that nothing is left

### Requirement: Each number says what it counts

The result SHALL state how many of the chosen files were checked, how many were not and why, and which named places are not in the number. Endstate SHALL NOT say that the old computer can be erased. It SHALL say that anybody with the disk can read the files.

#### Scenario: Three files are missing

- **WHEN** 997 of 1,000 chosen files were checked, three were in use, and a second disk was not included
- **THEN** the result states 997 of the 1,000 chosen files, names the three and the disk, and does not call the copy complete

### Requirement: Personal files stay out of other files

A setup file, a shared setup and the online backup SHALL NOT hold personal files or their names.

#### Scenario: A shared setup

- **WHEN** a person copied documents and then saves a shared setup
- **THEN** the shared file holds none of the documents and none of their names

### Requirement: The person learns what stays on the disk

The help, the readme and the app SHALL say that the whole disk must be erased before it goes to somebody else, and that it is not enough to delete the folder `Endstate`. They SHALL say that a copied file stays on the disk after it was deleted on the old computer.

#### Scenario: The disk is no longer needed

- **WHEN** a restore on the new computer ended
- **THEN** the app says what to do with the disk before somebody else gets it, and does not ask to erase it

### Requirement: What did not come is named before the advice about the disk

The app SHALL name what it knows of and what did not come beside the good news, and before the sentence about erasing: files on the disk that no list names, and places that nobody saved. When the disk holds too many files or cannot be read whole, nobody knows what else is on it, and the app SHALL NOT give that advice.

#### Scenario: Files that no list names

- **WHEN** a restore is `complete`, and twelve files on the disk are in no list
- **THEN** the app names the twelve files in the same place as the good news, before the sentence about the disk

#### Scenario: A part of the disk cannot be read

- **WHEN** a restore is `complete` with the warning `disk_not_fully_readable` or `too_many_files_on_disk`
- **THEN** the app says that the disk can hold more files, and says nothing about erasing it
