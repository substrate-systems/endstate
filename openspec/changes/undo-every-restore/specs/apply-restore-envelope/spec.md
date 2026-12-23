## ADDED Requirements

### Requirement: Every Restore Entry Is Recorded Before Its Write
Before a restore entry of any type changes its target, the engine SHALL copy the existing content to the run's backup folder, SHALL then write a record that names the target and the copy, and SHALL sync the copy before the record and the record before the write. This SHALL NOT depend on `backup: true`. When the copy or the record cannot be written, the entry SHALL be `failed` and its target SHALL be unchanged.

#### Scenario: Entry without a backup request
- **WHEN** an entry without `backup: true` replaces a file, the restore finishes, and `revert` runs
- **THEN** the file holds its earlier content again
- **AND** the restore item had `backupCreated` `true` and the `backupPath` of the copy

#### Scenario: The computer loses power after the record
- **WHEN** the record of an entry is on the disk
- **THEN** its copy, and every folder entry that leads to the copy, was synced before it
- **AND** every folder entry that leads to the record is on the disk before the target is written

#### Scenario: The target cannot be copied
- **WHEN** a target folder holds a socket, a file that cannot be read, or a link that the system does not let the engine create again
- **THEN** that entry is `failed`, its message names the path, and its target is unchanged
- **AND** the entries after it still run

#### Scenario: A folder holds a link
- **WHEN** a folder that holds a link is replaced on Linux or macOS and `revert` runs
- **THEN** the folder holds a link with the same text at the same place

#### Scenario: The umask removes a mode
- **WHEN** a folder whose modes the umask would remove is replaced and `revert` runs
- **THEN** the folder and its subfolders have exactly their earlier modes

### Requirement: Revert Undoes A Write That Failed
An entry whose write fails after its record SHALL be reported as `failed`, and `revert` of that run SHALL give its target the earlier state. A file or folder entry that failed, or that skipped a locked file, and left its target as it was SHALL NOT be undone, so a later edit of that target stays. The run's journal SHALL hold every recorded entry. A registered journal SHALL NOT be written again.

#### Scenario: Disk full halfway through a folder
- **WHEN** a folder copy fails after some of its files were written, and `revert` runs
- **THEN** the restore reported that entry as `failed`
- **AND** the folder is the earlier folder again

#### Scenario: A failed write changed nothing
- **WHEN** the write of a file fails before the file changes, the person edits the file later, and `revert` runs
- **THEN** the file keeps the edit
- **AND** the run is closed, also when the folder of the file cannot be written

#### Scenario: One target is written twice in one run
- **WHEN** two entries of one restore write the same file and `revert` runs
- **THEN** the file holds the content from before both

### Requirement: Revert Copies What It Replaces
Before a `revert` replaces or deletes a file, a folder, a registry value or a registry key, it SHALL copy the present content to its backup folder and sync the copy, whatever the type of a registry value is. When the copy fails, the target SHALL stay as it is and the error SHALL name it.

#### Scenario: Registry value of another type
- **WHEN** an app replaced a restored text value with a binary one and `revert` runs
- **THEN** the backup folder holds the binary value with its type and bytes, and the value is the earlier one

#### Scenario: Earlier value that was not saved
- **WHEN** the journal of an engine before 2.32 says that there was an earlier value, but not what it was
- **THEN** `revert` reports the value as `kept`, undoes the other targets and closes the run

### Requirement: The Copy Of A Registry Key Is Compared With The Key
A restore, its preview and a `revert` SHALL use a copy of a registry key only when it has the name of each key and value that Windows lists at and below that key. When a name is missing, or when Windows does not list them all, the copy SHALL count as failed, and the error SHALL name what is missing or cannot be read. The copy SHALL have the type and each byte of each value, also when Windows writes other data into an export. A text or a list without a zero at its end MAY get one.

#### Scenario: Windows leaves a key out of the copy
- **WHEN** the target has a key or a value that Windows leaves out of an export without an error, and a user runs `restore`, its preview or `revert`
- **THEN** the entry fails, its message names what the copy lacks, and `revert` says to rename or delete it
- **AND** nothing in the registry is written, renamed or deleted

#### Scenario: Windows writes other data into the copy
- **WHEN** the target has a text with more bytes after a zero, and a user runs `restore` and then `revert`
- **THEN** the value has the same type and the same bytes as before the restore

#### Scenario: A single value has more than its text
- **WHEN** a `registry-set` would write over a text with more bytes after its first zero
- **THEN** the value stays as it is, and the item is `failed` in the restore and in its preview

#### Scenario: An older copy has only a part of a text
- **WHEN** the copy that an engine up to 2.37.0 made of a key has only the part of a text before its first zero, the key has all of it, and `revert` puts the copy back
- **THEN** the result names the text, and the copy that this `revert` made holds all of it

#### Scenario: The key that a stopped revert moved aside
- **WHEN** a `revert` stopped after it moved the present key aside, Windows leaves something out of the copy of that key, and `revert` runs again
- **THEN** the earlier key is back
- **AND** the key that was moved aside stays whole, and the result names it, also when this `revert` stops later and another one finishes it

### Requirement: The Next Revert Finishes A Stopped One

What the `revert` of a restore without a config set puts beside a target SHALL have a name that belongs to one run and one entry. When such a `revert` was stopped, the next one SHALL copy what the stopped one moved aside before it removes it, and SHALL copy and replace a file, folder or registry key that changed since. It SHALL also finish such a `revert` that engine 2.37.0 left half-done.

#### Scenario: Stop while the file for a registry import is written
- **WHEN** a `revert` stops before that file has its final name, and a restore or a `revert` runs
- **THEN** the command removes the unfinished file and goes on

#### Scenario: A copy changed after the stop
- **WHEN** a `revert` was stopped, the copy of a target changes or comes back, and `revert` runs again
- **THEN** the target has what its copy holds now, and the run is closed

#### Scenario: Two runs created the same file
- **WHEN** the `revert` of a restore that created a file was stopped, a second restore creates the file again, and `revert` runs twice
- **THEN** both runs are undone, and the backup folders hold both contents

#### Scenario: An app writes under an imported key
- **WHEN** the `revert` of a `registry-import` was stopped, an app wrote a value under the key, and `revert` runs again
- **THEN** the key is the earlier one, and the backup folder holds the key with the value of the app

### Requirement: What A Stopped Revert Moved Aside Is Not Lost

When the `revert` of a restore without a config set was stopped, a target that became a link, or a folder that holds an object that the engine cannot copy, SHALL be `kept` by the next one. When what the stopped `revert` moved aside holds such an object, it SHALL stay beside the target, the result SHALL name it, and the `revert` SHALL finish.

#### Scenario: Socket in the folder that a stopped revert moved aside
- **WHEN** the `revert` of a restore without a config set was stopped after it moved a folder aside, a socket appears in the moved folder, and `revert` runs again
- **THEN** the target has its earlier content, the moved folder stays and the result names it
- **AND** the run is closed, and the next `revert` undoes the restore before it

### Requirement: A Folder That Contains The State Folder Is Refused
An entry whose target folder contains the folder where Endstate keeps its state SHALL be `failed` before anything is copied, and its message SHALL say why.

#### Scenario: Target above the state folder
- **WHEN** an entry copies a folder over a folder that contains the state folder
- **THEN** the entry is `failed` and the target is unchanged

### Requirement: The Next Command Reports A Restore That Stopped Early
A live command that restores or reverts SHALL first turn every record of a stopped restore into one registered journal of that restore, under its own identity and place in the history. It SHALL give the warning `restore_stopped_early`, which names each target whose write is not known to have finished. It SHALL NOT write a target for this. A restore whose journal is registered SHALL succeed when only its records cannot be closed.

#### Scenario: Stopped inside the second of three entries
- **WHEN** the engine is killed while it writes the second target, and a restore of other targets runs
- **THEN** the warning names the second target, not the first, and says that the earlier restore stopped early
- **AND** both targets are as the stop left them

#### Scenario: Revert after the stop
- **WHEN** the engine is killed while it writes the second target, and `revert` runs next
- **THEN** both targets hold their earlier content, and `results` lists both as `reverted`

#### Scenario: New restore after the stop
- **WHEN** a restore of the same setup runs after the stop, followed by two `revert` commands
- **THEN** the restore writes each target that is not up to date yet, and skips the ones that the stopped restore finished
- **AND** the first `revert` gives the state after the stop, and the second the state from before the stopped restore

#### Scenario: Stopped again during the report
- **WHEN** the next command is killed at any step of this, twice in a row
- **THEN** the command after them registers the journal once, gives the warning, and `revert` undoes the stopped restore

#### Scenario: Older engine in between
- **WHEN** the next command is killed after it wrote the journal, an older engine registers and undoes that journal, and a current one runs
- **THEN** the journal is not registered again and nothing is undone twice

#### Scenario: Preview after the stop
- **WHEN** a dry run finds a stopped restore
- **THEN** it writes nothing and gives the same warning
- **AND** `revert --dry-run` lists what a live `revert` would undo, also when the stop left a temporary file
- **AND** while a config set is interrupted, `revert --dry-run` fails with reason `recovery_required` instead

#### Scenario: Another command runs
- **WHEN** a command that restores, reverts or previews starts while a restore runs
- **THEN** it waits, and does not report the running restore as stopped

### Requirement: A Record That Cannot Be Used Does Not Stop Other Work
A damaged record of a stopped restore, or one of a newer version, SHALL NOT make a later restore or revert fail, and SHALL NOT be dropped without a warning that names its path.

#### Scenario: Damaged record
- **WHEN** one of three records cannot be read and a restore runs
- **THEN** the other two are in the journal, and the damaged one is moved to a folder that the warning names
- **AND** the restore goes on, and the next command does not repeat the warning

#### Scenario: Record of a newer version
- **WHEN** the records were written in a newer format
- **THEN** they stay as they are, and the command goes on
- **AND** the warning says that a newer Endstate can undo that restore

### Requirement: Revert Keeps A Target That It Cannot Copy Or Compare

When a target in a restore journal, or a folder above it, became a link, or a target folder holds an object that the engine cannot copy or compare on that system, such as a socket or, on Windows, a link or junction, `revert` SHALL leave the target as it is and report it as `kept`, with the reason and the path of the copy. It SHALL undo the other targets and close the run.

#### Scenario: Link in place of a restored file
- **WHEN** the person replaced one of two restored files with a link and `revert` runs twice
- **THEN** the first `revert` keeps the link, names the copy and gives the other file its earlier content
- **AND** the second `revert` undoes the restore before it, also when the link is gone by then

#### Scenario: Socket in a restored folder
- **WHEN** an app made a socket in one of two restored folders and `revert` runs
- **THEN** that folder is unchanged and reported as `kept`, and the other folder has its earlier content

#### Scenario: Link in a restored folder on Windows
- **WHEN** somebody made a link in one of two restored folders on Windows and `revert` runs
- **THEN** that folder is unchanged and reported as `kept`, the reason names the link, and the other folder has its earlier content

#### Scenario: File that cannot be read at the moment
- **WHEN** one restored file cannot be read and `revert` runs
- **THEN** the `revert` fails and the run stays the newest

### Requirement: A Kept Target Ends The Undo Of One Change

The message for a target that `revert` cannot copy or compare SHALL say that the undo of this change ends there, and that the undo of an older change can still replace the target after a copy.

#### Scenario: An older restore wrote the kept target too
- **WHEN** `revert` kept a target that became a link, the person removed the link and wrote a file there, and `revert` undoes an older restore of the same target
- **THEN** the target has the content from before the older restore, and the backup folder holds the file of the person

### Requirement: Revert Names A Target Whose Earlier Content Is Lost

When a restore changed a target that existed before that change, and no copy of the content before the change is left, `revert` SHALL NOT change the target for this entry and SHALL report the entry as `kept`, never as `nothing to revert`. The copy of a registry value or key that cannot be parsed SHALL count as lost. `revert` SHALL undo the other entries, also an older one of the same target, and close the run.

#### Scenario: The copy of one file is missing
- **WHEN** something removed the copy of one of two restored files, and `revert` runs
- **THEN** that file is unchanged and reported as `kept`, with the place of the missing copy, and the other file has its earlier content

#### Scenario: The backup folder is missing
- **WHEN** the whole `state/backups` folder is gone and `revert` runs
- **THEN** each target that the restore replaced is reported as `kept`, and a file, folder or registry key that the restore created is removed
- **AND** a registry value that `registry-set` created is reported as `kept`, because the record that it did not exist is in that folder too

#### Scenario: Only the newer copy of a target is missing
- **WHEN** one restore changed a file twice, the copy from before the second change is missing, and `revert` runs
- **THEN** the second change is reported as `kept`, and the undo of the first gives the file the content from before the restore

### Requirement: The Reason For A Lost Copy Names Its Place

The reason of an entry whose copy is lost SHALL say that the content before this change cannot be brought back and why, and SHALL name the place of a copy that is missing or cannot be parsed.

#### Scenario: The copy of a registry value is damaged
- **WHEN** the copy of one registry value or key is cut off, and `revert` runs
- **THEN** that entry is reported as `kept`, with the place of the copy and the cause, and the other targets have their earlier content

### Requirement: A Copy That Cannot Be Read Fails The Revert

A copy that is there and cannot be read SHALL fail the `revert`, and the message SHALL name the target, the copy and the way to go on.

#### Scenario: A copy cannot be read at the moment
- **WHEN** Endstate has no right to read the copy of one of two restored files, and `revert` runs
- **THEN** no target changes, and the message names the file, its copy and the two ways to go on
- **AND** after the person moved the copy to another place, `revert` reports that file as `kept` and undoes the rest

### Requirement: A Registry Key That No Revert Can Put Back Is Kept

A journal can name a registry key that a `registry-import` entry may not replace. `revert` SHALL change neither that key nor a key beside it, SHALL report the entry as `kept`, SHALL undo the other entries and SHALL close the run. The reason SHALL say that Endstate does not undo a key of this name, SHALL say when no key is at the target now, and SHALL name the place of the copy and each key beside the target that the record of a stopped `revert` names and that is there now.

#### Scenario: Target with a blank at the end
- **WHEN** a journal of engine 2.37.0 has a target that ends with a blank and a file, and `revert` runs
- **THEN** the key is unchanged and reported as `kept` with the place of its copy, and the file has its earlier content
- **AND** the next `revert` undoes the restore before it

#### Scenario: A stopped revert of a key that is refused now
- **WHEN** engine 2.37.0 left a `revert` of `HKCU\Software\Classes` half-done, the copy is missing, and `revert` runs
- **THEN** no registry key changes, and the reason names the key beside the target and the place where the copy was
- **AND** when the stopped `revert` had moved the target away, the reason says that no key is at the target now

#### Scenario: A stopped revert of a key directly below the hive
- **WHEN** engine 2.37.0 left a `revert` of `HKCU\Environment` half-done, and `revert` runs
- **THEN** the key is the earlier one, and no scratch key is left

### Requirement: An Earlier Registry Key Has Every Byte Of Its Values

`revert` SHALL take a registry key for the earlier one, or for one that it saved, only when the key has the same keys and values and each value has the same type and the same bytes, also in each line of a text. Only when the copy is lost SHALL the record of a stopped `revert` decide. When a key beside the target is then the whole earlier key by that record, the target SHALL also have every byte of that key.

#### Scenario: One line of a text differs
- **WHEN** a restore changed only a line that begins with `;`, an empty line or the blanks of a line in a text of several lines, and `revert` runs
- **THEN** the text has every character of the earlier one
- **AND** the backup folder of the `revert` has the text that was replaced

#### Scenario: The replaced key differs in one line
- **WHEN** the earlier key is back, and the replaced key beside it differs only in such a line
- **THEN** the backup folder of the `revert` has the replaced key before it is deleted

#### Scenario: A text with a line feed
- **WHEN** the earlier text has a line feed, which Windows exports as a return and a line feed, and `revert` runs, also after an earlier release stopped
- **THEN** the text has the line feed alone, as before the restore

#### Scenario: The copy is lost, and one line differs from the key beside the target
- **WHEN** a `revert` was stopped after it made the whole earlier key beside the target, the target differs from it only in a line that begins with `;`, the copy is missing, and `revert` runs
- **THEN** the entry is reported as `kept`, and the result names the key beside the target, which stays

### Requirement: A Key Beside The Target Is Removed Or Named

When a registry key is undone, or is `kept` because its copy is lost, `revert` SHALL delete the keys that it or a stopped `revert` put beside it. It SHALL first read each key and save what no other place has. A key that it cannot read, save or delete SHALL stay and SHALL be named in the result, and the undo SHALL go on. When the copy is lost, a key beside the target that is the whole earlier key SHALL stay and SHALL be named.

#### Scenario: Windows does not delete the replaced key
- **WHEN** the earlier key is back, and Windows refuses to delete the replaced key beside it
- **THEN** the entry is reverted, and the result names the key that is left
- **AND** the next `revert` undoes the restore before it

#### Scenario: Windows does not let the replaced key be read
- **WHEN** the earlier key is back, and Windows refuses to export the replaced key beside it
- **THEN** the entry is reverted, and the replaced key stays and is named in the result

#### Scenario: The copy was edited after the revert stopped
- **WHEN** a `revert` was stopped after it made the earlier key beside the target, a person edits the copy, and `revert` runs
- **THEN** the target has the edited content, and the backup folder of the `revert` has the content that the key beside it had

#### Scenario: The copy is lost, and the stopped revert had made the earlier key
- **WHEN** a `revert` was stopped after it made the whole earlier key beside the target, the copy is missing, and `revert` runs
- **THEN** the entry is reported as `kept`, and the result names the key beside it, which stays

### Requirement: A Registry Step That Windows Refuses Names The Way On

When Windows refuses to export, import or rename a key that the exchange still needs, `revert` SHALL fail, and the message SHALL name the key, its copy and the way to go on. When Windows refuses to rename the replaced key back, that way SHALL be to rename this key, or only to revert again when a key is at the target again. The next `revert` SHALL first finish an exchange that still holds the key under another name.

#### Scenario: Windows does not let the key be renamed
- **WHEN** Windows refuses to rename the key of a `registry-import`, and `revert` runs
- **THEN** the key is unchanged, and the message names it and its copy
- **AND** after the person moved the copy to another place, `revert` reports the key as `kept` and undoes the rest

#### Scenario: The earlier key beside the target cannot be read
- **WHEN** a `revert` was stopped while the replaced key had another name, and Windows refuses to export the earlier key beside the target
- **THEN** the replaced key has its own name again, and the message names the copy and the two ways to go on
- **AND** after the person moved the copy to another place, `revert` reports the key as `kept` and names the key beside it

#### Scenario: The replaced key does not get its name back
- **WHEN** the replaced key has another name, and Windows refuses each new rename
- **THEN** `revert` fails, and the message names that key and says to rename it and to revert again
- **AND** after the person renamed the key, `revert` goes on

#### Scenario: An app makes the key again between two renames
- **WHEN** the replaced key has another name, an app makes the key at the target again, and Windows refuses the next renames
- **THEN** `revert` fails, and the message says only to revert again
- **AND** the next `revert` puts the earlier key back

### Requirement: A Preview Names A Lost Copy

A preview of a `revert` SHALL report a lost copy as the live `revert` does, and SHALL fail with the same message for a copy that is there and cannot be read. It has one exception: after a stopped `revert`, it can report `kept` for an entry that the live `revert` finishes with the earlier content that the stopped one put beside the target.

#### Scenario: The copy is lost after a stopped revert
- **WHEN** a `revert` was stopped after it put the earlier content of a file beside it, the copy is missing, and `revert --dry-run` and then `revert` run
- **THEN** the preview can report the file as `kept`, and the live `revert` gives it its earlier content

#### Scenario: The copy cannot be read
- **WHEN** Endstate has no right to read the copy of a restored file, and `revert --dry-run` runs
- **THEN** it fails, and the message names the file, its copy and the two ways to go on, as in the live `revert`

### Requirement: A Config Set With A Lost Copy Is Refused

When a copy of a config set is missing, has changed or cannot be parsed, `revert` SHALL refuse the set as a whole, before a target changes, and the message SHALL name the folder that holds its records.

#### Scenario: The copy of a config set is missing
- **WHEN** one copy of a finished config set is gone and `revert` runs
- **THEN** no target changes, and the message names the folder of that set
- **AND** after the person moved that folder away, `revert` undoes what is left, first the other config sets of the same restore

#### Scenario: The copy of a config set is cut off
- **WHEN** the copy of a file or of a registry value of a finished config set is cut off and `revert` runs
- **THEN** no target changes, and the message names the folder of that set

### Requirement: Revert Does Not Change A Setting That It Kept
A `revert` SHALL NOT change a desktop setting after it reported that setting as `kept`. When its recovery keeps a setting and it then undoes an older restore that holds the same setting, it SHALL report the setting as `kept` for that restore too, SHALL undo the other targets of that restore and SHALL close it.

#### Scenario: The person chose the value of the older restore
- **WHEN** an older restore set a desktop setting to a value, a newer restore of that setting was interrupted, the person set the value of the older restore again, and `revert` runs
- **THEN** the setting keeps the person's value and no item lists it as `reverted` or `deleted`
- **AND** the other targets of the older restore are undone

### Requirement: Endstate Removes Only Its Own Temporary Files
A temporary file that a restore creates beside a target, or for Windows to import, SHALL carry the ID of its run or transaction in its name. After a stop, the next live command that restores or reverts SHALL remove the regular files with that ID, and SHALL leave every other file.

#### Scenario: Stopped with a temporary file in a folder
- **WHEN** the engine is killed before it moved a temporary file to its place in a target folder
- **THEN** the next live command that restores or reverts removes that file
- **AND** the file does not make the recovery of a config set fail

#### Scenario: Stopped while Windows imports a file
- **WHEN** the engine is killed while Windows imports the file of a `registry-import`
- **THEN** the next live command that restores or reverts removes that file from the folder of the copies

#### Scenario: A temporary file of another origin
- **WHEN** a file beside the target has a similar name without that ID
- **THEN** the engine leaves it
