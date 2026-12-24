## ADDED Requirements

### Requirement: The engine keeps its own copy of the save

`saves keep --from <file>` SHALL store a copy of a file that `capture` wrote as the save of this computer. Only this command SHALL start the kept saves. The engine SHALL write only its own copies, never a file that the person saved or set up from. The copies SHALL be in one fixed folder of the user, not moved by a setting, and only the user SHALL be able to read them.

#### Scenario: The person changes their file

- **WHEN** the person deletes or changes the file of their save
- **THEN** the kept save is the same as before

#### Scenario: A set up is no save by hand

- **WHEN** a person sets up a computer and has not saved there
- **THEN** `saves refresh` answers `no_save`, and nothing is written

#### Scenario: The app and the scheduler

- **WHEN** the app uses another state folder than the terminal
- **THEN** both find the same kept save

### Requirement: A file is kept as it was made

`saves keep` SHALL take everything from the file, SHALL read nothing else on the computer and SHALL start no package manager. The save SHALL have the time of the capture, and a change that came after it SHALL stay open. A file older than the last save by hand SHALL go into the history, SHALL NOT become the newest save, and the answer SHALL say `newest` `false`. The same file twice SHALL give one save. The history SHALL have the path in `--from`.

#### Scenario: Look, then save later

- **WHEN** a client captures to show the apps, and the person never presses Save
- **THEN** no save is kept, and each open change stays open

#### Scenario: Saved long after the look

- **WHEN** a program was updated and saved by itself between the capture and `saves keep`
- **THEN** the kept save has the version of the file, and the next look finds the update again

#### Scenario: An older file

- **WHEN** the person keeps a file that was made before their last save by hand
- **THEN** the history has it, and the newest save stays the newest

### Requirement: A file that is no save of this computer is refused

`saves keep` SHALL refuse a file of another computer, a file that does not say on which computer it was made, and a damaged file. It SHALL say why in a plain sentence, and SHALL leave the kept saves and the file as they were.

#### Scenario: A file to share

- **WHEN** the file was made with `--share`, `--portable` or `--sanitize`
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR`, and nothing changes

#### Scenario: A file that was cut off

- **WHEN** the file is not complete
- **THEN** the command fails with `MANIFEST_PARSE_ERROR`, and nothing changes

### Requirement: A save by hand names what it could not read

When a source failed during the capture, the kept save SHALL have the apps of that source from the save before. `notChecked` SHALL name the source, these apps, and the settings that an earlier save had and this one could not read, each with the newest kept save that has them. The answer and the history SHALL both have it. The file of the person SHALL stay what `capture` wrote.

#### Scenario: Chocolatey fails

- **WHEN** Chocolatey does not answer during a save by hand
- **THEN** its apps are in the kept save, and `notChecked` names them

#### Scenario: Settings cannot be read

- **WHEN** the engine cannot read the settings of an app during a save by hand
- **THEN** the answer names the app and the save that still has its settings

### Requirement: An app that its source could not read stays in the kept save

An app in `unreadApps` of the file of the person SHALL stay in the kept save with the entry of the save before. A choice to leave it out SHALL stay too. The other apps of that source SHALL be those of the file.

#### Scenario: A damaged app of Flatpak

- **WHEN** Flatpak answers and could not read one app during a save by hand
- **THEN** the kept save still has the app of the save before, and no other app comes back

### Requirement: A failed source brings no app twice

The apps of a failed source SHALL come into the kept save with what that save knew of the source: that it was read, and which of its apps the person left out. An entry of the uninstall list SHALL NOT come in when it is such an app. A save by hand SHALL take each other entry of the file of the person. An automatic save SHALL take none while Winget or Chocolatey fails, and SHALL name it with `needs_full_look`.

#### Scenario: Only one source of Winget fails

- **WHEN** the community source of Winget does not answer during a save by hand, and the Store does
- **THEN** the apps of the community source are in the kept save once, as apps of `winget`, and `notChecked` names `winget`

#### Scenario: Winget fails

- **WHEN** Winget does not answer during a save by hand
- **THEN** each of its apps is in the kept save once, and an app of Winget that the person left out stays left out

#### Scenario: A new app while Winget fails

- **WHEN** a person installed an app, and Winget does not answer during a save by hand
- **THEN** the app is in the kept save as an entry of the uninstall list
- **AND** an automatic save in the same moment leaves it out and names it with `needs_full_look`

### Requirement: One app under a new key

An entry with the key and publisher of a known app SHALL be that app. Under another key it SHALL be that app only when publisher and name without version are equal, no entry has the old key any more, exactly one entry fits, and no second saved app of that name lost its key too. This SHALL hold in a save by hand and in each look. An entry without a publisher SHALL count by its key alone when nothing else has that key.

#### Scenario: Two versions side by side

- **WHEN** the save has version 3.11 of a program, and the person installs version 3.12 beside it
- **THEN** 3.12 is another app, and the entry of 3.11 in the save stays as it is

#### Scenario: Both change their key at once

- **WHEN** two versions of one program have new keys, and a source fails during a save by hand
- **THEN** no entry takes the place of another one

### Requirement: An entry waits when it could be a left-out or an undone app

A look SHALL let a new entry wait when an app that the person left out or undid is gone and the entry could be it: with the same publisher, the same key, or the same name without each word that has a digit. It SHALL name the entry with `may_be_left_out` or `undone`, also when the entry fits a saved app under a new key. This rule SHALL give the entry no place in the save.

#### Scenario: A new key and a new name

- **WHEN** a left-out app updates itself, and its new entry has another key and another date in its name
- **THEN** no look saves the entry, and `notSaved` names it with `may_be_left_out`

#### Scenario: The left-out app is still there

- **WHEN** a person installs another app of the publisher of a left-out app, and the left-out app is there
- **THEN** the new app does not wait for that reason

### Requirement: The kept save says what it lacks

When a source fails during a save by hand and the kept save does not have an entry of the file of the person, `notChecked.notKept` SHALL name it, unless `apps` has it by its key. An entry that the person takes in under the same name under which they left it out SHALL come in, also when they left it out under a second name too.

#### Scenario: A left-out app under another name

- **WHEN** a person left out an app of Winget, and saves by hand while Winget fails, with the entry of the uninstall list in their file
- **THEN** the kept save still leaves the app out, and `notKept` names the entry

### Requirement: One app is replaced and the rest stays

A new save SHALL be the save before it with the parts of the changed apps replaced or added. Every other app, setting, file and field SHALL keep its content, also a field that this engine does not know. An app that is gone or held SHALL stay as it was, with its settings. An app that the person left out SHALL stay left out.

#### Scenario: A removed app

- **WHEN** a person removes one app and updates another
- **THEN** the next automatic save has the new version, and still has the removed app with its settings files

#### Scenario: A field from a newer engine

- **WHEN** the save has a field that this engine does not know
- **THEN** the next save has the same field with the same value

### Requirement: An app is gone only when it could have been found

A look and a run SHALL call an app `gone` only when the comparison of `scan` does: its own source and each other one that can have it were read well, and none has it. A whole uninstall list without its entry SHALL replace the answer of the other sources. A gone app SHALL keep its entry, its recorded version and its settings in both saves, until a save by hand. `notSaved` SHALL name it with `gone`.

#### Scenario: A source that was read in part

- **WHEN** the person removed an app, and its source was read only in part
- **THEN** the app is not `gone`, and the save keeps it as it was

#### Scenario: An update after an app was removed

- **WHEN** the person removes one app by hand and then updates another one
- **THEN** both saves still have the removed app with its old version, and it still waits as `gone`

### Requirement: A stop leaves the old save whole

The engine SHALL write a new save beside the old one under a new name, and SHALL then replace the list of saves in one step. Until that step the old save SHALL be the newest. A file that the list does not name SHALL never be used.

#### Scenario: The computer switches off while it writes

- **WHEN** the computer switches off at any moment of `saves refresh`
- **THEN** `saves list` shows either the save before or the whole new one

### Requirement: A damaged list costs no save

When the list of saves is damaged, `saves keep` SHALL put it and its files into a folder beside, SHALL delete none of them, SHALL start a new list and SHALL say `startedOver`. A list that is missing beside its files SHALL count as damaged for every command. Every other command that needs the list SHALL fail and change nothing.

#### Scenario: The way out

- **WHEN** the list is damaged and the person saves by hand
- **THEN** the new save counts, automatic saves work again, and each older file is still on the disk

#### Scenario: Only the list is gone

- **WHEN** `index.json` is missing and kept files are there
- **THEN** `saves list` fails like for a damaged list, and a save by hand moves the files aside with `startedOver`

#### Scenario: A stop during the first save

- **WHEN** the computer switches off during the very first save by hand
- **THEN** `saves list` shows no save, and no error

### Requirement: An older engine leaves a newer list alone

When a newer engine wrote the list of saves, `saves list` SHALL give what it knows of it. Each command that writes SHALL fail with `SCHEMA_INCOMPATIBLE`, SHALL advise to update Endstate, and SHALL change nothing.

#### Scenario: Back to an older engine

- **WHEN** an engine meets a list with a higher version number
- **THEN** the list and the saves have the same bytes afterwards

### Requirement: An automatic save is written only when something changed

`saves refresh` without `--by-hand` SHALL save new apps and other versions of apps that are not held. It SHALL NOT save settings, and `saves list` SHALL say `settings` `by_hand`. With no such change it SHALL write no save. While the switch is off it SHALL answer `switched_off`. Apps of a source that fails SHALL stay as they were, and the other changes SHALL be saved. An uncertain comparison SHALL NOT count as a change.

#### Scenario: The same change on three days

- **WHEN** an app is installed and the daily run follows on three days
- **THEN** only the first run writes a save

#### Scenario: One source fails

- **WHEN** Chocolatey fails and Winget has a new app
- **THEN** the new app is saved, and the Chocolatey apps are still in the save

#### Scenario: Settings changed

- **WHEN** an app has other settings and another version than the save
- **THEN** the next automatic save has the new version and the settings of the last save by hand

### Requirement: A look that cannot compare says so

When the ID of this computer is lost or is another one than in the save, `saves refresh` SHALL answer `computer_unknown` and SHALL save nothing. It SHALL NOT answer `unchanged`.

#### Scenario: The ID is lost

- **WHEN** the file with the ID of the computer is gone and the daily run starts
- **THEN** the status is `computer_unknown`, and a save by hand ends it

### Requirement: The local look uses no package source

With `--local-only`, the engine SHALL start neither Winget nor `choco`, and nothing that contacts another computer. On Windows it SHALL read the uninstall list and the records in the folder of Chocolatey. On Linux it SHALL read the local lists of Flatpak, Nix and the distribution.

#### Scenario: Without a network

- **WHEN** the local look runs on a computer without a network, and an app has a new version
- **THEN** the save has the new version
- **AND** a test proves that no package manager was started on Windows, and on Linux no program that is not on the list of local ones

### Requirement: A new entry waits until somebody can say what it is

With `--local-only`, an entry of the uninstall list that belongs to no saved app SHALL NOT be saved. When the last look with Winget did not see it, `notSaved` SHALL name it with `needs_full_look`, and the next look with Winget SHALL decide. An entry that could be a left-out app SHALL wait with `may_be_left_out` in every look, until a save by hand.

#### Scenario: A new app on Windows

- **WHEN** a person installs an app, the daily run follows, and the person opens Manage on the next day
- **THEN** the daily run names the entry with `needs_full_look`, and the look with Winget saves the app

#### Scenario: A left-out app gets a new key

- **WHEN** an app that the person left out updates itself and gets another key in the uninstall list
- **THEN** no look saves it, and `notSaved` names the new entry with `may_be_left_out`

#### Scenario: A runtime that was there before

- **WHEN** a runtime was in the uninstall list during the last look with Winget, and the daily run follows
- **THEN** `notSaved` does not name it, also when that look was the first save by hand

### Requirement: Automatic saves never push out a save by hand

The engine SHALL keep the last three saves by hand, by when the person made them or went back to them, and always the newest one that they made. It SHALL keep the last five automatic saves, and the last five of kind `update` or `answer`, of both without the undone ones. It SHALL also keep the last save of these kinds that the person went back to.

#### Scenario: Six automatic saves

- **WHEN** six automatic saves followed a save by hand
- **THEN** the oldest automatic file is gone, and the save by hand is still there

#### Scenario: Back to an automatic save

- **WHEN** the person has three saves by hand, goes back to an automatic one, and seven automatic saves follow
- **THEN** the three saves by hand and the one that the person went back to still have their files

#### Scenario: Settings broke yesterday

- **WHEN** the settings of an app broke yesterday and the person saves by hand today
- **THEN** the save by hand of before is still there with the good settings, and `undo --to` brings it back

#### Scenario: Back to the last good save

- **WHEN** the first save by hand is good and the next two are broken, the person goes back to the first one and saves by hand again
- **THEN** the first one still has its file, and `canGoBack` is `true`

### Requirement: A save that is needed stays

The engine SHALL keep each file that `newest`, `compareWith` or an undo needs, and until the next save by hand the save that the person last went back from. An older entry SHALL stay in the history without its file, and the history SHALL hold the last 50.

#### Scenario: An old entry

- **WHEN** a save is older than those that the engine keeps
- **THEN** the history still names it, and its `places` do not have `this_computer`

### Requirement: A named save stays

Each save that a `savedIn` names in the newest save, or in one of the last three that the person chose, SHALL keep its file. `savedIn` SHALL name the save with these settings that the person chose last, else the newest one. When a `savedIn` in another save names one that is gone, the answer SHALL leave that `savedIn` out and SHALL still name the settings.

#### Scenario: The only saves with some settings

- **WHEN** the settings of two apps could not be read in the last four saves by hand, and two different older saves have them
- **THEN** both older saves are still there, and each `savedIn` of the last three saves by hand names one that has the settings

#### Scenario: Broken settings are not named

- **WHEN** the person went back from broken settings to a good save, and the next save by hand cannot read these settings
- **THEN** `savedIn` names the good one

### Requirement: Only the person answers a change

`compareWith` SHALL be the last state that the person made or answered, and no automatic save SHALL change it. `install-updates` SHALL renew in it the version of each well-read app that does not wait with `held`, `undone` or `may_be_left_out`. `unanswered` SHALL list what `newest` has beyond it. `refresh --by-hand` SHALL save and answer what changed and everything in `unanswered`, with an `answer` entry and the status `saved`, also when `newest` stays. A save by hand SHALL answer all.

#### Scenario: Three days without a look

- **WHEN** three changes were saved by themselves on three days and the person opens Manage
- **THEN** `newest` holds all three, and `scan` with `compareWith` still shows all three

#### Scenario: The person presses `Save them`

- **WHEN** automatic saves hold two changes, a third app is gone, and the person runs `refresh --by-hand`
- **THEN** the two are answered and no longer shown, and the gone app still waits

#### Scenario: A second press

- **WHEN** nothing changed and nothing is unanswered
- **THEN** the status is `unchanged`, and the history has no new entry

### Requirement: The newest change can be taken back

`saves undo --id <id>` SHALL make the save that the newest one was built on the newest again, with the `compareWith` of that time. It SHALL work for each kind of save but one by hand, and only while Endstate still has the earlier save. `canUndo` SHALL say so. The undone save SHALL stay in the history with `undoneAt`. When `--id` is not the newest save or cannot be undone, the command SHALL fail with `SAVE_NOT_NEWEST`. It SHALL change nothing else on the computer.

#### Scenario: Undo an update of the save

- **WHEN** a run updated an app and the person undoes that save
- **THEN** the save names the old version, and the app on the computer keeps the new one

#### Scenario: An undo after an earlier undo

- **WHEN** a second save is undone, a third one follows, and the person undoes that one too
- **THEN** the first save is the newest, and the change of the second one does not come back

#### Scenario: A press on an old screen

- **WHEN** an automatic save came after the screen was drawn
- **THEN** the undo fails with `SAVE_NOT_NEWEST`, and nothing changes

### Requirement: The person can go back to a save by hand

`saves undo --id <newest> --to <id>` SHALL make a kept save by hand the newest again, also behind many other saves. It SHALL also take the save that was the newest before the last such step, until the next save by hand. `canGoBack` SHALL mark each of them, and for any other save the command SHALL fail with `SAVE_NOT_KEPT`. It SHALL block no app and lift no block.

#### Scenario: Broken settings were saved by hand

- **WHEN** the person saved broken settings by hand, ten automatic saves followed, and the person goes back to the save of last month
- **THEN** that save with its settings is the newest, and the next look saves the versions that the computer has now

#### Scenario: The wrong date

- **WHEN** the newest save was an automatic one and the person went back to a save by hand by mistake
- **THEN** the same step leads to the automatic save again

### Requirement: An undo says what becomes another

The answer of `saves undo` SHALL name each app and each module of settings that becomes another in the save. An app that gets or loses its hold SHALL have `held` or `not_held`, and one that the other save leaves out SHALL have `left_out`, not `gone`. With `--dry-run` the answer SHALL be the same, and nothing SHALL be written.

#### Scenario: Look before the step

- **WHEN** the person chooses a save by its date
- **THEN** a dry run names the apps and settings that change in the save, and writes nothing

### Requirement: What the person left out stays out after going back

The engine SHALL remember which apps the person left out of their last save by hand, also when they go back to an older one. An app there that the newest save does not know SHALL NOT come in by itself. The same SHALL hold for an app that the newest save leaves out and that their last save by hand had. `notSaved` SHALL name each of them with `may_be_left_out`, until the next save by hand.

#### Scenario: Left out after the chosen save

- **WHEN** a person leaves out an app that they installed after the first save, and goes back to the first save
- **THEN** the next look does not save the app, and names it with `may_be_left_out`

#### Scenario: Taken in after the chosen save

- **WHEN** a person left out an app, took it in with their last save by hand, and goes back to the save before
- **THEN** the dry run names the app with `left_out`, and each look names it with `may_be_left_out`

### Requirement: An undone change waits for an answer

After an undo without `--to`, no automatic save SHALL save another version or the arrival of the same app again, also when the app changes further. `notSaved` SHALL name it with `undone`. A save by hand, `refresh --by-hand`, or an update of that app through `install-updates` SHALL end this. An update of another app SHALL NOT end it.

#### Scenario: The next day

- **WHEN** a person undoes a new version, and the app gets one more version on the next day
- **THEN** the daily run does not save it, and `notSaved` says `undone`

#### Scenario: An update of another app

- **WHEN** a person undoes a new version, and then updates a different app through Manage
- **THEN** both saves keep the undone app with its old version, and `notSaved` still says `undone`

### Requirement: The history names each save

`saves list` SHALL give each save with its date, its kind, what it changed and each place that the engine knows. It SHALL work while another command runs, and SHALL change nothing. It SHALL NOT open a path of the person to check it.

#### Scenario: A look during an update

- **WHEN** `install-updates` runs and the person opens the history
- **THEN** `saves list` answers at once with the saves of before

### Requirement: One run at a time changes the computer or the saves

`install-updates`, `saves refresh`, `saves undo`, `saves keep` and the daily run SHALL hold the lock of the package managers from their first read to their last write. They SHALL wait like every other command, and a running `updates` SHALL end for them. When the lock cannot be used, the engine SHALL write nothing to the saves and SHALL say `lock_unavailable`. A writer that finds a list of saves that another run changed since it was read SHALL start its change again from that list.

#### Scenario: The daily run during an update

- **WHEN** the daily run starts while an app updates
- **THEN** it waits, and then saves what is still different

#### Scenario: Two presses

- **WHEN** a person starts the same update from the app and the terminal
- **THEN** the second run waits, and then finds each app `present`
