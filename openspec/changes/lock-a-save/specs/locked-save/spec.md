## ADDED Requirements

### Requirement: Locking is a person's choice
`capture` SHALL always write a readable ZIP container. Only `lock` SHALL write a locked save, as a new file. The engine and the app SHALL NOT require a password for a save or lock one unasked.

#### Scenario: No password by default
- **WHEN** a person saves a computer and chooses no password
- **THEN** the save is a ZIP file that any archiver opens

#### Scenario: Locking at a terminal keeps the source
- **WHEN** `lock --from a.endstate --out b.endstate` succeeds
- **THEN** `a.endstate` is unchanged
- **AND** the result names it as a copy that is still readable

#### Scenario: The output exists
- **WHEN** `--out` of `lock` or `unlock` names an existing file, also the source
- **THEN** the command fails with `SAVE_OUTPUT_EXISTS` and changes no file

#### Scenario: A name that no command reads
- **WHEN** `--out` of `unlock` ends in something else than `.endstate` or `.zip`
- **THEN** the command fails before it asks for the password, and the advice shows a name with the ending

### Requirement: The app leaves no ordinary save beside a locked one
When a person chooses a password, the app SHALL capture into its own folder and lock from there. It SHALL NOT write an ordinary save to the chosen place at any time, also when the locking fails. It SHALL remove the readable capture when the person leaves the save, when the app ends, and at its next start, and never while a run still reads it. Until then the capture MAY serve another file or another try.

#### Scenario: Save with a password
- **WHEN** a person saves to a USB stick and chooses a password
- **THEN** the locked file is the only file that the app ever wrote to the stick
- **AND** no readable capture is left in the folder of the app after the person has left the save

#### Scenario: Locking fails
- **WHEN** the stick is full or is pulled out during the locking
- **THEN** no ordinary save and no file that looks finished is on it
- **AND** the person can try again with the same capture, which is gone after they have left the save

#### Scenario: Together with documents
- **WHEN** the save with a password goes to a disk with documents
- **THEN** `files copy --setup-record` writes the record of the disk into the capture, the app then locks it to the disk, and no ordinary save is on the disk at any time

### Requirement: An opened copy stays only after a setup
The app SHALL unpack a locked save only into a local folder that holds nothing but opened saves, and SHALL keep the logs of its previews and runs there. It SHALL delete the unlocked ZIP after unpacking. It SHALL mark the folder before the first run that changes anything. It SHALL remove a folder without the mark when the person leaves the save, when the app ends, and at its next start. It SHALL NOT remove a marked folder by itself.

#### Scenario: A person only looks
- **WHEN** a person opens a locked save and leaves without starting a setup, or the app stops before one
- **THEN** no part of the save and no log of it is left, at the latest after the next start

#### Scenario: The app is closed during a setup
- **WHEN** the app is closed while the engine sets up the computer, and is started again
- **THEN** the folder is still there and all settings arrive

#### Scenario: After a setup
- **WHEN** a setup from a locked save has ended
- **THEN** the screen says where the readable copy is and offers to remove it
- **AND** it cannot be removed while a run uses it

#### Scenario: A later save on Linux
- **WHEN** the setup brought Home Manager settings and the person kept the copy
- **THEN** a later save of that computer holds these settings
- **AND** before a removal, the screen says that later saves can lose them

### Requirement: A locked save is an age file with a password
A locked save SHALL be a binary `age-encryption.org/v1` file with one scrypt recipient, and its content SHALL be the unchanged ZIP container. The engine SHALL recognise it by its first line, whatever its name. `lock` SHALL write only names that end in `.endstate`.

#### Scenario: Same bytes after unlocking
- **WHEN** a save is locked and then unlocked with the same password
- **THEN** the result is identical to the first file byte for byte

#### Scenario: Another program opens it
- **WHEN** an independent age program gets the file and the password
- **THEN** it returns the ZIP container

#### Scenario: Another name
- **WHEN** a locked save has the ending `.zip`, `.jsonc` or none
- **THEN** a command that reads it answers `SAVE_LOCKED` and not that it cannot parse the file

### Requirement: The cost of a password try has a limit
`lock` SHALL write the scrypt cost 2^18. `unlock` SHALL accept a cost up to 2^20 and SHALL refuse a higher one before the work. A lack of memory SHALL NOT leave a file behind.

#### Scenario: Another program chose a higher cost
- **WHEN** a file has the cost 2^20 and the password is right
- **THEN** `unlock` opens it

#### Scenario: The file asks for too much work
- **WHEN** a received file states a cost of 2^21 or more
- **THEN** `unlock` fails with `SAVE_COST_TOO_HIGH` before it spends that memory

#### Scenario: Not enough memory
- **WHEN** the engine ends without an answer during the work on the password
- **THEN** no file was written
- **AND** the app says that there is not enough free memory, and not that the password is wrong

### Requirement: The password enters only through standard input
`lock` and `unlock` SHALL read the password as one line of UTF-8 from standard input, without its line ending. At a terminal they SHALL ask for it without showing it, and `lock` SHALL ask twice. `lock` SHALL refuse fewer than 12 characters, and a password with a control character or U+FEFF. The password SHALL NOT appear in an argument, environment variable, output, event, error, log or file.

#### Scenario: Password from the app
- **WHEN** the app starts `lock` and writes the password to its standard input
- **THEN** the process arguments and all output of the run do not hold the password

#### Scenario: Password from a pipe
- **WHEN** standard input is no terminal
- **THEN** the engine says on standard error that it reads the password from standard input
- **AND** before that, `lock` says there that nobody can open the file without the password

#### Scenario: A terminal that would show the password
- **WHEN** standard input on Windows is the pipe that Git Bash, MSYS2 or Cygwin put in the place of a terminal
- **THEN** the command fails with `SAVE_PASSWORD_NOT_HIDDEN` without reading a password, and names another way
- **AND** the same holds for the passphrases of `backup signup`, `login`, `claim` and `recover`

#### Scenario: Leaving the question
- **WHEN** a person presses Ctrl-C while the engine asks for the password
- **THEN** no file was written and the terminal shows again what the person types
- **AND** a shell script or loop around the command ends too

#### Scenario: Ctrl-Z at the question
- **WHEN** a person presses Ctrl-Z after a part of the password
- **THEN** the run does not pause, says so, throws that part away and asks again
- **AND** nothing that the person types is ever visible

#### Scenario: Correcting the password
- **WHEN** a person presses Backspace or Ctrl-H while typing the password
- **THEN** the last letter goes whole, also one with an accent or one outside the first 65,536 characters, and the key itself is no part of the password
- **AND** the same holds for the passphrases of `backup signup`, `login`, `claim` and `recover`

#### Scenario: Paused by another program
- **WHEN** another program pauses the run at the question, alone or with the script around it, and the person goes on with `fg`
- **THEN** the terminal shows nothing of what was typed before, and is hidden again
- **AND** Endstate asks for the whole password again

#### Scenario: No password
- **WHEN** standard input ends without a line, or the line of `unlock` is empty
- **THEN** the command fails with `SAVE_PASSWORD_MISSING`, and does not call the password wrong

#### Scenario: A folder that takes no new file
- **WHEN** the person may not write into the folder of `--out`
- **THEN** the command fails before it asks for a password, and names another folder as the way out

#### Scenario: A folder that shows no names
- **WHEN** the person may write into the folder of `--out` and may not list it
- **THEN** the command writes the new file, and removes no leftover of an earlier run there

#### Scenario: Password given as an option
- **WHEN** a person adds `--password` with a value
- **THEN** the command fails and does not repeat the value, also not with `--debug-cli`

#### Scenario: Password beside the options
- **WHEN** a person adds a word that is no option to `lock` or `unlock`
- **THEN** the command fails before it reads any file, and does not repeat the word

#### Scenario: Short password
- **WHEN** `lock` gets a password with 11 characters
- **THEN** it fails with `SAVE_PASSWORD_TOO_SHORT` and writes nothing

#### Scenario: Accented letters from two systems
- **WHEN** the same password arrives composed on one system and decomposed on another
- **THEN** both open the save

### Requirement: Nothing is written before the whole file is checked
`unlock` SHALL authenticate the whole file including its end, and check that the content is a save within the limits for received saves, before it writes any file. The output SHALL appear in one step.

#### Scenario: Changed content
- **WHEN** one byte of the encrypted content was changed, or two parts changed places
- **THEN** `unlock` fails with `MANIFEST_PARSE_ERROR`, the error for a damaged save
- **AND** no file was written, not even a temporary one

#### Scenario: Three reasons why a file does not open
- **WHEN** the right password came in and the rest is damaged, or the file is locked for a key, or what is in it is no save
- **THEN** `detail.reason` is `damaged`, `locked_with_key` or `not_a_save`, so that an app needs no words of a message to tell them apart

#### Scenario: Cut file
- **WHEN** the end of the file is missing, also exactly at the border of a part
- **THEN** `unlock` fails with `MANIFEST_PARSE_ERROR` and writes nothing

#### Scenario: Cut at the start
- **WHEN** the file is empty, or ends inside the first line of the format
- **THEN** `unlock` fails with `MANIFEST_PARSE_ERROR` and the reason `damaged` before it asks for a password, and does not call the file an ordinary save

#### Scenario: The content is no save
- **WHEN** the password is right and the content is not a save
- **THEN** `unlock` fails with `MANIFEST_PARSE_ERROR` and writes nothing

#### Scenario: Locking something else
- **WHEN** `lock` gets a file that is no save
- **THEN** it fails with `MANIFEST_PARSE_ERROR` and leaves no file

#### Scenario: A save of a newer Endstate
- **WHEN** the content is a save within the limits, and this engine cannot use its manifest
- **THEN** `unlock` still gives the same bytes back, and the command that reads the save says what is wrong

#### Scenario: The file is not locked
- **WHEN** `unlock` gets an ordinary save
- **THEN** it fails with `SAVE_NOT_LOCKED` before it asks for a password

### Requirement: The unlocked file belongs to the person alone
Only the person, and on Windows also the system and its administrators, SHALL be able to read the file that `unlock` writes and its temporary file. The next `unlock` into the same folder SHALL remove a temporary file that an interrupted one left, and no other file.

#### Scenario: Another account on the computer
- **WHEN** `unlock` has written a save into a folder that other accounts can read
- **THEN** another account without administrator rights cannot read the save

#### Scenario: A folder that passes on rights
- **WHEN** the folder on macOS or Windows gives each new file entries for other accounts
- **THEN** the file of `unlock` has none of them before its first byte is written

#### Scenario: Power cut while writing
- **WHEN** an `unlock` was interrupted and another one runs into the same folder
- **THEN** the temporary file of the first is gone
- **AND** the temporary file of an `unlock` that is still running stays

### Requirement: The unlocked file goes only where the system keeps it from others
`unlock` SHALL write only where its own account owns what it makes, nobody else has a right to it, and a disk of this computer keeps both. It SHALL ask this of the open file or folder that it made, not of the path, and ask again before the first byte. In every other place, and on Linux and macOS in a folder that neither its own account nor root owns, it SHALL fail with `MANIFEST_WRITE_FAILED` before it asks for a password, leave nothing, and name a way on.

#### Scenario: A stick
- **WHEN** the folder is on a stick with FAT or exFAT
- **THEN** `unlock` refuses it
- **AND** on Linux it writes the file there when the stick is mounted so that only the person gets in

#### Scenario: A disk without owners
- **WHEN** macOS ignores the owners on the disk of the folder, as it does for most external disks and disk images, also for an image of the person
- **THEN** `unlock` refuses it

#### Scenario: A network folder
- **WHEN** the folder is on another computer, also when the person connected it
- **THEN** `unlock` refuses it

#### Scenario: A disk that refuses a mode
- **WHEN** a disk, for example one of Windows below Linux, refuses or ignores the mode that closes a folder to others
- **THEN** `unlock` refuses it

#### Scenario: A link to such a place
- **WHEN** a link, a junction or a mount leads from a folder of the person to such a place
- **THEN** `unlock` refuses it in the same way

#### Scenario: The folder belongs to another account
- **WHEN** another account owns the folder of `--out` on Linux or macOS, and lets everybody write into it
- **THEN** `unlock` refuses it

#### Scenario: Another account put a disk over the folder
- **WHEN** another account opened a disk image over the folder of `--out` on macOS, or the folder is on a FUSE disk on Linux
- **THEN** `unlock` refuses it, whatever owner the folder shows

#### Scenario: Places of ordinary people
- **WHEN** the folder is the home folder, Documents, `%LOCALAPPDATA%`, `/Users/Shared` or `/tmp` on the disk of the computer
- **THEN** `unlock` writes the file there

#### Scenario: The path leads elsewhere during the run
- **WHEN** somebody moves the folder, or changes a link on the way to it, before the file has its last name
- **THEN** `unlock` fails, and no file is left in the folder that is at the path now or in the first one

#### Scenario: A run as root
- **WHEN** `unlock` runs as root, and the folder of `--out` belongs to another account
- **THEN** it fails with `MANIFEST_WRITE_FAILED`, and says to leave `sudo` out

### Requirement: The folder of the unfinished file belongs to the person alone
On Linux and macOS no other account SHALL own or be able to change the folder in which `unlock` makes a file with a name, from before the file is made until it has its last name. Where `unlock` cannot make sure of that, it SHALL fail and name another folder as the way on.

#### Scenario: A folder that passes on the right to take new folders
- **WHEN** the folder on macOS lets another account become the owner of each new folder in it, or change the rights of it
- **AND** that account does so before `unlock` makes its file
- **THEN** `unlock` makes the file in a folder that only the person can open, or fails and leaves none

#### Scenario: Another account changes the target folder during the run
- **WHEN** another account may rename entries in the target folder, and puts a link or a folder in the place of the temporary folder of `unlock`
- **THEN** no part of the save goes into a folder of another account, and no folder with something in it loses an entry of its access list
- **AND** `unlock` completes its own file, or fails and leaves none

### Requirement: No end of a run leaves readable content unnoticed
When a run of `lock` or `unlock` ends in a way that the engine can notice, it SHALL remove its unfinished file and fail with `SAVE_STOPPED`. A further signal SHALL NOT end the program before the removal is complete. For a killed run and a power cut, `unlock` SHALL let the system remove the file where the system can do that. Where the file can stay after either of them, `unlock` SHALL say its place before it writes the first byte, and SHALL write nothing when that line cannot be written.

#### Scenario: Ctrl-C or a closed window
- **WHEN** a person presses Ctrl-C or closes the window while `unlock` writes
- **THEN** no file is left
- **AND** the error is `SAVE_STOPPED`

#### Scenario: Ctrl-C in a script
- **WHEN** a person presses Ctrl-C while `lock` writes in a shell script or loop, and other commands follow it
- **THEN** `lock` gives its answer, also with `--json`
- **AND** the shell sees a program that the signal ended, and runs none of the other commands

#### Scenario: A second signal during the removal
- **WHEN** the removal of the unfinished file is slow and a second signal comes
- **THEN** no file is left
- **AND** the run ends by the first signal

#### Scenario: Ctrl-C in a pipe
- **WHEN** a person presses Ctrl-C in a loop around `endstate unlock … | cat`, and the other program ends first
- **THEN** no file is left, and the loop ends

#### Scenario: The closed window of a run that ignores it
- **WHEN** `unlock` was started to ignore the closed window, as with `nohup`, and the window is closed
- **THEN** the run goes on

#### Scenario: Stopped after the last step
- **WHEN** the signal comes when the new file has its name
- **THEN** the file stays
- **AND** the run ends with success, or by the signal when that comes after the last look at the file

#### Scenario: Killed on Linux
- **WHEN** `unlock` is killed while it writes to a disk that knows files without a name
- **THEN** nothing is left in the folder

#### Scenario: Killed on Windows
- **WHEN** `unlock` is killed while it writes to a disk that can remove a file at its last close
- **THEN** nothing is left in the folder

#### Scenario: Killed elsewhere
- **WHEN** `unlock` is killed while it writes to another disk
- **THEN** the person has read the place of the unfinished file before
- **AND** the next `unlock` into the same folder removes it

### Requirement: A readable copy that stays is named
When `unlock` fails after it began to write and cannot remove its file, the error SHALL name each place where a readable copy can still be, beside the reason of the failure. A removal that failed for any reason SHALL count, also when the file was not found.

#### Scenario: The disk goes away
- **WHEN** the disk goes away while `unlock` writes to it, and the removal answers that there is no such file
- **THEN** the error is `SAVE_READABLE_COPY_LEFT` and names the place of the file

#### Scenario: The last flush fails
- **WHEN** the file has its final name, the flush fails, and the file cannot be removed
- **THEN** the error names the final place

#### Scenario: The disk goes away during the rename
- **WHEN** the disk gives no answer to the rename, and the unfinished file cannot be removed
- **THEN** the error names both the unfinished file and the final place
- **AND** the file at the final place is not touched, because it can belong to another program

### Requirement: A wrong password has its own error
`unlock` SHALL report `SAVE_PASSWORD_WRONG` when the password does not open the key of the file. Its text SHALL also name damage as a possible cause. Nothing SHALL be written.

#### Scenario: Wrong password
- **WHEN** the password is wrong
- **THEN** the error is `SAVE_PASSWORD_WRONG` and the person can try again at once

#### Scenario: Changed key part
- **WHEN** the salt or the wrapped key in the header was changed
- **THEN** the error is the same, and its text says that the file may be damaged

### Requirement: Commands that read a save refuse a locked one
Every command that reads the content of a save, except `unlock` and `files`, SHALL fail with `SAVE_LOCKED` for a locked one, before it changes anything. This includes `schedule enable`. The text SHALL name `unlock`. It SHALL NOT say that the file is whole, because such a command reads only the first line. No command SHALL wait for a password that nobody was asked for.

#### Scenario: Apply on a locked save
- **WHEN** `apply --manifest <locked save>` runs
- **THEN** it ends at once with `SAVE_LOCKED`
- **AND** no app is installed and no setting is changed

#### Scenario: Scheduled checks
- **WHEN** `schedule enable --manifest <locked save>` runs
- **THEN** it fails with `SAVE_LOCKED` and changes no schedule

#### Scenario: The baseline became a locked file
- **WHEN** `schedule run` finds that its save is a locked one now
- **THEN** the check fails with `SAVE_LOCKED`, and no text calls the save damaged

#### Scenario: The app sets the baseline
- **WHEN** a person saves with a password and scheduled checks are on
- **THEN** the app does not make the locked file the baseline
- **AND** the screen says that the scheduled checks do not use this file

#### Scenario: Locking twice
- **WHEN** `lock` gets a file that is locked already
- **THEN** it fails with `SAVE_LOCKED` and writes nothing

### Requirement: Commands that only carry a file carry a locked save
`backup push` and `backup estimate` SHALL treat a locked save as a file and SHALL NOT change its bytes. `files copy` writes the record of the disk into the save, so it SHALL refuse a locked one before it copies the first file.

#### Scenario: Upload and download
- **WHEN** a locked save is pushed and pulled again
- **THEN** the same bytes come back, and they still need the password

#### Scenario: Locked setup beside documents
- **WHEN** `files copy` gets a locked save with `--setup` or `--setup-record`
- **THEN** it fails with `SAVE_LOCKED`, the save did not change, and nothing is on the disk

### Requirement: The person learns the consequences
Before `lock` runs, the app SHALL say that nobody can open the file without the password and that Endstate cannot reset it. `lock` SHALL say the same on standard error before it reads the password, at a terminal and from a pipe. After locking, the app and the result of `lock` SHALL say that the other computer needs an Endstate with the command `unlock`, and that an older one cannot read the file. The app MAY name the oldest version that has it.

#### Scenario: Before the password
- **WHEN** a person chooses to lock a save
- **THEN** the warning stands beside the password fields, before the file is written

#### Scenario: After locking
- **WHEN** a save was locked
- **THEN** the person reads that the other computer needs an Endstate with `unlock`, so an older one must be updated first

#### Scenario: Save together with documents
- **WHEN** a person locks a save in an app that also copies photos or documents, or shows them beside the save
- **THEN** the screen says that anybody with the disk can open those files

#### Scenario: Forgotten password
- **WHEN** a person says that the password is forgotten
- **THEN** the app names the ways that are left: a new or kept save on the old computer, and the Cloud

### Requirement: Capture names what can hold private text
`capture` SHALL report `privateContent[]` with each app that has saved files which can hold private text, and a reason code. The engine's list SHALL cover every app that `docs/what-a-save-holds.md` names under "What can still hold a login", whatever its `sensitivity`. Every app with the `sensitivity` `medium` or `high` SHALL count too. The list SHALL include kept settings that the engine cannot check. No client SHALL present an empty list as proof that a save holds nothing private.

#### Scenario: A token in a script
- **WHEN** the shell profile of a module with the sensitivity `low` is saved
- **THEN** `privateContent[]` names that app

#### Scenario: Settings without a module
- **WHEN** the save holds Home Manager settings
- **THEN** `privateContent[]` names them

#### Scenario: A suggestion that can be declined
- **WHEN** a save is about to go to another place, also with an empty `privateContent[]`
- **THEN** the app suggests a password, and can name the apps of the list
- **AND** the person can go on without one

#### Scenario: The suggestion at a terminal
- **WHEN** `capture` has written a save and prints its result for a person
- **THEN** it says that the file opens without a password, and gives the command that locks a copy
- **AND** it says so also when `privateContent[]` is empty

#### Scenario: A login that was found
- **WHEN** a saved file holds an address with a login, also one that the person chose to keep
- **THEN** `privateContent[]` names its app first, with the reason `login_found`
- **AND** the app suggests a password also when the person turned the suggestion down before

### Requirement: The app offers only what its engine can do
The capabilities of the engine SHALL name `lock` and `unlock`, and the app SHALL offer a password only when its engine names both.

#### Scenario: Older engine
- **WHEN** the engine does not name the two commands
- **THEN** the app offers no password when saving
- **AND** for a locked file it says that Endstate must be updated, and not that the file is damaged
