## ADDED Requirements

### Requirement: A run starts only what the person saw

`install-updates --from <file>` SHALL start an update only for apps of the file, less those that `--only` leaves out. For Winget and Chocolatey, it SHALL ask for exactly the `available` version, and SHALL skip a row whose installed version is neither `version` nor `available`, with `version_changed`. For Flatpak it SHALL take the newest version of the source, and the row SHALL have `newest`. It SHALL remove no app and no runtime. `commands.install-updates` SHALL advertise the command.

#### Scenario: One of three apps

- **WHEN** the file has three updates and `--only` names one of them
- **THEN** only that app is updated, and the answer has one row

#### Scenario: A newer version came out in between

- **WHEN** the person saw version 2.6.0 of a Winget app, and the source now offers 2.7.0 as well
- **THEN** the run installs 2.6.0

#### Scenario: A newer Flatpak came out in between

- **WHEN** the person saw version 1.9 of a Flatpak app, and its source now has 2.0
- **THEN** the run installs 2.0, `installedVersion` says so, and the dry run had said `newest`

#### Scenario: A Flatpak runtime that nothing uses

- **WHEN** an update leaves a runtime without an app
- **THEN** the runtime stays

#### Scenario: A reference that could be an option

- **WHEN** a row has a reference or an offered version with a quote or a dash in front, or a reference with a space
- **THEN** the command fails with `PLAN_PARSE_ERROR` before it starts anything

#### Scenario: A version with a space

- **WHEN** Winget offers version `2.0 beta 1`, and says `< 2.0` for the installed one
- **THEN** the app is updated to exactly the offered version

#### Scenario: The source dropped the version

- **WHEN** the source no longer has the version of the row
- **THEN** the row is `failed` with `not_offered`, and no other version is installed

#### Scenario: The app changed since the person looked

- **WHEN** the installed version is neither the old one nor the offered one of the row
- **THEN** the row is `skipped` with `version_changed`

#### Scenario: Nobody knows the new version

- **WHEN** a row of Winget or Chocolatey names no offered version
- **THEN** the row is `skipped` with `new_version_unknown`, and no package manager starts for it

### Requirement: An app that changes along is named

The run SHALL start an update only for apps of the file. A package manager can change others that belong to it, and the run SHALL NOT forbid that. The answer SHALL name in `alsoChanged[]` each other app whose recorded version this run brings up to date, with `source`, `ref`, `name`, `from` and `to`, and the client SHALL show them. `from` is the version in `compareWith`.

#### Scenario: A package that the new version needs

- **WHEN** the person updates one Chocolatey package, and Chocolatey updates a second one of the save, because the first one needs it
- **THEN** the second one is in `alsoChanged[]` with its two versions, and has no row in `apps[]`

#### Scenario: An app that an earlier run could not save

- **WHEN** an earlier run updated an app and could not write the save, and this run writes it
- **THEN** that app is in `alsoChanged[]`

### Requirement: A dry run says what a run will do

With `--dry-run`, the command SHALL give each app the status, reason, order, `permission` and `ask` that a run would use. It SHALL change nothing, contact nothing and open no window. It SHALL answer from the file, the save and local lists. For a Winget app it SHALL NOT say `present`, `version_changed` or `not_installed`: only a run asks Winget. Without a save, it SHALL say `save.status` `no_save`. A run SHALL use the same rules again directly before each app.

#### Scenario: The same rows

- **WHEN** a dry run and then a run use the same file on an unchanged computer
- **THEN** at most the apps with `to_update` are started, in the same order, and each other row has the same status

#### Scenario: Two ways to write one version

- **WHEN** Winget names version 2.5.0, the uninstall list has 2.5.0.1234, and the app did not change
- **THEN** the row is `to_update`

#### Scenario: The entry has another key

- **WHEN** the entry in `listed` is gone or has another version, because the app updated itself
- **THEN** the dry run says `to_update`, and the run says what Winget finds

#### Scenario: Nobody knows which apps are held

- **WHEN** the computer has no kept save
- **THEN** the dry run says `no_save`

#### Scenario: The person closes the app in between

- **WHEN** a dry run has an app with `app_open`, and the person closes it before the run
- **THEN** the run updates it

### Requirement: Held apps stay as they are

An app with `version` in the newest save SHALL be `skipped` with `held_in_save`. An app with `held` in the file, or that its package manager reports as pinned or masked, SHALL be `skipped` with `held_by_package_manager`. No option SHALL update a held app, and the run SHALL NOT remove a pin.

#### Scenario: A held app among others

- **WHEN** the file has two apps and the person holds one of them in the save
- **THEN** the other one is updated, and the held one is named with `held_in_save`

### Requirement: Some programs are never updated by this command

Endstate SHALL be `skipped` with `endstate_itself`, and App Installer with `package_manager_itself`. The row of App Installer in `updates` SHALL have `neededByEndstate`, and `count` SHALL NOT include it, because the Microsoft Store updates it. The package `chocolatey` SHALL be updated after every other app of the run. A row of a source other than `winget`, `chocolatey` and `flatpak` SHALL be `skipped` with `not_supported`.

#### Scenario: App Installer has a newer version

- **WHEN** Winget offers a newer App Installer
- **THEN** its row in `updates` has `neededByEndstate`, `count` does not include it, and a file that names it gets `package_manager_itself`

#### Scenario: Chocolatey among other packages

- **WHEN** the file names `chocolatey` and two other packages
- **THEN** `chocolatey` is the last row and is updated last

#### Scenario: An app from Nix

- **WHEN** a file names an app with the source `nix`
- **THEN** it is `skipped` with `not_supported`

### Requirement: The answer says how often the system asks

`permission.asks` SHALL have one entry for each window that the system can open, with the apps that it covers. Each app that needs permission SHALL have its own. A window that can stay away SHALL have `certain` `false`. An app whose need is not known SHALL have `permission` `unknown`. The number is no upper limit, because Winget can start an uninstaller and other packages. The engine SHALL NOT answer for the person or change how the system asks.

#### Scenario: Two apps that need permission

- **WHEN** two apps need permission
- **THEN** `asks` has two entries with one app each

#### Scenario: Nobody can tell

- **WHEN** an app has no entry in the uninstall list
- **THEN** its `permission` is `unknown`, and its ask has `certain` `false`

### Requirement: A run says when the person may be asked

Before the work that can open a window, the run SHALL send `waiting` with `for` `permission`, the number of the ask and its apps. It SHALL do so for each ask of the live run. The next event about one of these apps SHALL mean that the run goes on. Each ask of the answer SHALL have `answer`: `given`, `refused`, `not_asked` or `unknown`. The engine SHALL say `unknown` when it cannot see whether a window came.

#### Scenario: The person looks elsewhere

- **WHEN** the run reaches an app that needs permission
- **THEN** the event names the app before its package manager starts

### Requirement: A no leaves the app and the others go on

When the person refuses a window or lets it go, its app SHALL be `skipped` with `canRetry`. The reason SHALL be `cancelled_by_user` only when Endstate knows that no permission was given, and `closed_or_not_allowed` when a closed installer of Winget looks the same. The run SHALL go on with the other apps, and SHALL NOT ask again by itself. The same command with these apps SHALL ask again.

#### Scenario: One no among three apps

- **WHEN** three apps update and the person says no for the first one
- **THEN** the first one keeps its version, and the other two are updated

#### Scenario: Somebody closes the installer after the yes

- **WHEN** the person says yes for a Chocolatey package, and its installer ends with a cancel
- **THEN** `answer` is `given`, and the row is `skipped` with `installer_closed` and not with `cancelled_by_user`

#### Scenario: The exit code says two things

- **WHEN** the installer of a Winget app with the permission `needed` ends with 1602
- **THEN** the reason is `closed_or_not_allowed`, `answer` is `unknown`, and `message` names both

#### Scenario: An installer that needs no permission

- **WHEN** somebody closes the installer of an app with the permission `not_needed`
- **THEN** the row is `skipped` with `installer_closed` and `canRetry`

#### Scenario: Asking again

- **WHEN** the person runs the same file with `--only` for the refused app
- **THEN** the system asks again

### Requirement: An open app is not updated on Windows

On Windows, an app whose program runs SHALL be `skipped` with `app_open`, `open` `true` and `canRetry`. The engine SHALL NOT close an app. It SHALL know the program from the module of the app, else from the uninstall entry. When it knows none, `open` SHALL be absent and the update SHALL go on. An open Flatpak app SHALL be updated, and `message` SHALL say that the new version works after the next start.

#### Scenario: An open app on Windows

- **WHEN** a person has an app open with unsaved work and starts the run
- **THEN** the app is not touched, and the row says that it is open

#### Scenario: An open Flatpak

- **WHEN** a Flatpak app is open
- **THEN** it is `updated` with `open` `true`

### Requirement: The person hears before the start that an app may be open

On Windows, a `to_update` row without `open` SHALL have a `message`: "Endstate cannot tell whether Example Mixer is open. Save your work and close it first." The client SHALL show it before the start.

#### Scenario: An installer that closes the app

- **WHEN** the engine does not know the program of an app, and the person has unsaved work in it
- **THEN** the dry run names the app with this message, and the client shows it before the run

### Requirement: An app that waits for a restart is not updated again

An app in the record of due restarts SHALL be `failed` with `reboot_required` and `canRetry`, also in a dry run, and its package manager SHALL NOT start. When the start time of the computer cannot be read, the update goes on. An app in the record that already has the offered version SHALL be `present`.

#### Scenario: A newer version comes before the restart

- **WHEN** version 2.0 of an app waits for a restart, and the file offers 3.0
- **THEN** the row is `failed` with `reboot_required`, and the app stays as it is

#### Scenario: After the restart

- **WHEN** the computer started again, and the person runs the same file
- **THEN** the app is updated, or the row is `version_changed` when Windows had still shown the old version

#### Scenario: The same file before the restart

- **WHEN** an app has the offered version, still waits for a restart, and the person runs the same file again
- **THEN** the row is `present`

#### Scenario: Switched off and on

- **WHEN** the person switches the computer off and on, and Windows still gives the start time of before
- **THEN** the `message` says that the person has to choose Restart in Windows, and that switching off and on is not enough

### Requirement: Updated means seen on the computer

After the package manager ends without an error, the engine SHALL read the version of the app again. The row SHALL be `updated` only when the version is another one, or for Flatpak another build. With a restart pending, it SHALL be `updated` with `rebootRequired`. Otherwise it SHALL be `failed` with `version_unchanged`. An unclear end SHALL never be `updated`. A failed app SHALL NOT stop the others.

#### Scenario: An installer that only claims success

- **WHEN** a package manager reports success, and the installed version is still the old one
- **THEN** the row is `failed` with `version_unchanged`

#### Scenario: A new build with the same version

- **WHEN** Flatpak installs another build that has the same version
- **THEN** the row is `updated`

### Requirement: A failure never claims the old version

When a package manager reports a failure and the app has the offered version all the same, the row SHALL be `failed` with that version as `installedVersion`. Its `message` SHALL say that the new version is there, and `canRetry` SHALL be `false`. Each row that is not `updated` while a new version is there, the offered one or another, SHALL have `newVersionPresent` `true`, in the answer and in its event. No `message` SHALL name a version that the engine did not see.

#### Scenario: An error after the work was done

- **WHEN** an installer ends with an error, and the app has the offered version
- **THEN** the row is `failed` with the new `installedVersion` and `newVersionPresent`, and `Ask again` leaves the app out

### Requirement: An app whose version cannot be read stays as it is

Directly before an update, the engine SHALL read the installed version. When it cannot, it SHALL start nothing, and the row SHALL be `failed` with `version_not_read` and `canRetry`. A source without an answer SHALL keep the reason `unreachable`, and a missing package manager `not_available`.

#### Scenario: The package manager gives no version

- **WHEN** the package manager reports an error for the installed version of an app
- **THEN** nothing starts for it, and the row says `version_not_read` and not `update_failed`

### Requirement: An app that must be updated by hand is named so

When Winget cannot remove the old version of an app, the row SHALL be `failed` with `update_by_hand` and `canRetry` `false`. Only when the uninstaller ended with the code for a cancel SHALL it be `skipped`. When Winget does not know the option for the details of an app, the engine SHALL read the version from its plain list.

#### Scenario: An uninstaller that would have to ask

- **WHEN** Winget ends with `0x8A150030`, and no window came
- **THEN** the message says that the app has to be updated by hand, and the ask has `answer` `not_asked`

#### Scenario: A no at the uninstaller

- **WHEN** Winget ends with `0x8A150030`, and its uninstaller ended with 1602 or 1223
- **THEN** the row is `skipped`, and `canRetry` is `true`
- **AND** the reason is `installer_closed` for an app with the permission `not_needed`, else `closed_or_not_allowed`

#### Scenario: An older Winget

- **WHEN** Winget 1.11 updated an app
- **THEN** the row is `updated` with the version of the plain list

### Requirement: A run can be stopped and repeated

When the file of `--stop-file` exists, or nobody reads the output any more, the run SHALL finish the app that has started, and SHALL start no other. The rest SHALL be `not_started`. The new versions seen so far SHALL go into the save. A run with the same file SHALL install nothing that is there already, and SHALL do the rest. A process that is killed SHALL leave the save as it was.

#### Scenario: Stopped during the first app

- **WHEN** the client creates the file while the first of three apps updates
- **THEN** the first one ends, the other two are `not_started`, and `stopped` is `true`

#### Scenario: The same file twice

- **WHEN** a run updated every app, the computer shows each new version, and the person starts it again with the same file
- **THEN** each row is `present`, nothing is installed, and no save is written

#### Scenario: The desktop app closes

- **WHEN** the client ends while the first of three apps updates
- **THEN** the first one ends, its new version goes into the save, and no other window opens

#### Scenario: The computer switches off

- **WHEN** the computer switches off after the first app was updated
- **THEN** the old save is whole, and the app is `moved` in the next `scan`

### Requirement: Only the installer ends the wait of the run

The run SHALL wait for an installer without a limit, and SHALL NOT end it. After ten minutes it SHALL send `waiting` with `for` `installer` and `since`. While the installer runs, a file beside the lock SHALL name its app, `since`, and the process with its start time.

#### Scenario: The person comes back

- **WHEN** an installer waited half an hour in its window and the person finishes it
- **THEN** the run reads the version of the app and goes on with the next one

### Requirement: A permission window that nobody answers is named too

Before the run opens a permission window itself, it SHALL write the file with the app, `since`, and its own process ID and start time. When the package manager has started, its process SHALL take that place. The ten minutes count from the first of the two.

#### Scenario: Nobody sees the window for Chocolatey

- **WHEN** the window for a Chocolatey package has waited ten minutes, and Manage opens
- **THEN** `scan` answers, and a second update fails with `INSTALLER_RUNNING` and the name of the package

### Requirement: An installer that outlives its package manager

When the package manager has ended and the list of processes shows that an installer of this app still runs, the run SHALL wait for that installer before it reads the version. The file SHALL then name the process of the installer. A program that the installer only opened SHALL NOT count. A program whose folder cannot be read SHALL NOT count, unless it is `msiexec.exe`.

#### Scenario: The installer goes on alone

- **WHEN** the installer of an app starts a second installer and ends, and Winget ends with it
- **THEN** the next app starts only after the second installer has ended

#### Scenario: The installer opens the app

- **WHEN** the installer opens the updated app and ends
- **THEN** the run goes on while the app is open

### Requirement: An installer that does not end is named and starts nothing beside it

Once an installer is ten minutes old, each command that needs the lock SHALL fail with `INSTALLER_RUNNING`, SHALL name the app and `since`, and SHALL start nothing. Before that the command SHALL wait and name the app. This SHALL also hold when the run of that installer is gone. A process that is gone or has another start time SHALL NOT count. One whose start time cannot be read SHALL count.

#### Scenario: A window that nobody saw

- **WHEN** an installer has run for an hour and the person starts another command that needs the lock
- **THEN** the command fails at once with the name of the app and the time, and no package manager starts

#### Scenario: The run was killed

- **WHEN** the run is gone, its installer still runs after ten minutes, and the person updates a Chocolatey package
- **THEN** that command fails with `INSTALLER_RUNNING`

#### Scenario: Manage opens meanwhile

- **WHEN** the installer still runs and `scan` starts
- **THEN** `scan` starts neither Winget nor `choco`, answers from the local lists, and names `winget`, `msstore` and `chocolatey` with `installer_running`

#### Scenario: A large app

- **WHEN** an update works for half an hour without a window
- **THEN** the message says that the app is still being updated and since when, and does not ask for a restart

#### Scenario: After a restart

- **WHEN** the computer restarted, and another program has the process ID of the file
- **THEN** each command works again, and the next look finds the new version of the app

### Requirement: An update that was cut off is named

When the file names an update whose run and installer are both gone, `scan` SHALL give that app in `interrupted`, with `source`, `ref`, `name` when it is known, and `since`. It SHALL do so until the next update starts. It SHALL NOT say whether the update worked.

#### Scenario: The computer switches off during an installer

- **WHEN** the computer switches off while an app updates, and Manage opens later
- **THEN** `interrupted` names the app and the time

#### Scenario: The run ends directly after the start

- **WHEN** the run is killed in the moment in which it starts a package manager
- **THEN** the file names the app already, and `interrupted` has it

#### Scenario: Nothing had started

- **WHEN** the run was killed while its permission window was open
- **THEN** `interrupted` is absent

### Requirement: A run clears what a killed one left behind

A run of `install-updates`, and `saves refresh`, SHALL delete the temporary files of an engine that does not run any more. A file SHALL count only with a name that the engine gives and with the process that made it in that name, and only in the folder for temporary files and beside the lock. When nobody can list the programs, all SHALL stay.

#### Scenario: A kill during the save

- **WHEN** a run was killed while it wrote the save, and the next one starts
- **THEN** the copy of the save in the folder for temporary files is gone

#### Scenario: Two runs

- **WHEN** another engine still runs
- **THEN** its files stay

### Requirement: One row updates one package

A Chocolatey row whose name is `all` or has a `;` SHALL be refused with `PLAN_PARSE_ERROR`, because Chocolatey takes it for several packages. The run SHALL start nothing.

#### Scenario: A row for everything

- **WHEN** the file has a Chocolatey row with the ref `all`
- **THEN** the command fails with `PLAN_PARSE_ERROR`, and no window opens

### Requirement: Updates stop when the save cannot be used

When the list of saves is damaged or missing beside its files, `install-updates` SHALL fail with `MANIFEST_PARSE_ERROR`, and with `SCHEMA_INCOMPATIBLE` when a newer engine wrote it. It SHALL do so before the first app, also in a dry run, because the held apps are then not known or the save cannot be written.

#### Scenario: A damaged list

- **WHEN** the list of saves is damaged and the person updates an app
- **THEN** no package manager starts, and the exit code is 1

### Requirement: The new versions go into the save

After the last app, the run SHALL read the installed apps once more. For each app of the save that it read well, it SHALL put the version of now into the newest save and into the save to compare with, also for an app that it did not update, unless that app waits for an answer. An app that it could not read SHALL keep its recorded version. Without a save, `save.status` SHALL be `no_save`. When the save cannot be written, the run SHALL still succeed, with `save.status` `failed` and a `reason`.

#### Scenario: Another app updated itself

- **WHEN** an app of the save updated itself from 1.0 to 1.1, and the person then updates a different app
- **THEN** the save has 1.1 for it, and `scan` with `compareWith` shows no change of its version

#### Scenario: The save of an earlier run failed

- **WHEN** a run updated an app and could not write the save, and a later run updates another app and writes it
- **THEN** the save has the new versions of both apps

#### Scenario: A source that does not answer after the run

- **WHEN** Chocolatey gives no answer after the last app
- **THEN** its apps keep the versions that the save had, and the apps of the other sources get theirs

### Requirement: An app that waits for an answer keeps its recorded version

An app whose change waits with `held`, `undone` or `may_be_left_out` SHALL keep its recorded version in both saves, unless this run updated that app.

#### Scenario: An undone version of another app

- **WHEN** the person undid the new version of one app, and then updates a different app
- **THEN** the save still has the old version of the first app, and `notSaved` still says `undone`

### Requirement: Each row says whether the save has the app

`apps[].inSave`, in a run with a save: `true` when the newest save has this app with `installedVersion`, `false` when it has another version or lacks the app. Absent when the version of now is not known. The client SHALL say that the save has the new version only for an `updated` row with `true` and without `rebootRequired`.

#### Scenario: One source does not answer after the run

- **WHEN** a Winget app and a Chocolatey package update, and Chocolatey gives no answer after the last app
- **THEN** `save.status` is `saved`, and `inSave` is `true` for the first one and `false` for the second one

#### Scenario: The person left the app out

- **WHEN** the run updates an app that the person left out of the save
- **THEN** its row is `updated` with `inSave` `false`

#### Scenario: The old version still shows before a restart

- **WHEN** an update asks for a restart, and the computer still gives the old version
- **THEN** the row is `updated` with `rebootRequired`, the old version as `installedVersion` and `inSave` `true`. With "Save what changed" on, the next look after the restart saves the new version

### Requirement: An update answers nothing for the person

The save after an update SHALL have the same apps as before: the run SHALL add none and remove none. It SHALL change no settings, no held version and no other choice of the person.

#### Scenario: A change that nobody answered

- **WHEN** an app is updated while another new app waits for an answer
- **THEN** the updated app counts as `same`, and the new app still counts as a change

#### Scenario: An app that the person left out

- **WHEN** the person left an app out of the save and later updates all apps
- **THEN** the app is updated, and it is still not in the save

#### Scenario: Settings that changed as well

- **WHEN** an updated app also has other settings than the save
- **THEN** the save has the new version and the old settings

### Requirement: A restart that is due is not forgotten

The engine SHALL record each app that is `updated` with `rebootRequired`, with the time, before it goes on with the next app. It SHALL do so also when the save cannot be written, and never for a `failed` row with `reboot_required`. `scan` SHALL list in `restartDue` each recorded app whose update ended after the last start of the computer, with `source`, `ref`, `name` when it is known, and `since`. `restartDue` SHALL be empty when no restart is due.

#### Scenario: The person closes the desktop app

- **WHEN** an update asked for a restart, and the person closes the desktop app and opens it again
- **THEN** `scan` still names the app in `restartDue`

#### Scenario: After the restart

- **WHEN** the computer started again after the update
- **THEN** `restartDue` is empty

### Requirement: An unknown start time hides no restart

When the start time of the computer cannot be read, `scan` SHALL list each recorded app, and its row SHALL have `reason` `start_time_unknown`. A later `scan` that reads the start time SHALL decide. A recorded time that lies in the future SHALL NOT count. When the record itself cannot be read, `restartDue` SHALL be absent, and `scan` SHALL still succeed.

#### Scenario: Nobody can say when the computer started

- **WHEN** an update asked for a restart, and the start time cannot be read
- **THEN** the app is in `restartDue` with `reason` `start_time_unknown`

#### Scenario: The record is damaged

- **WHEN** the record of the engine is damaged
- **THEN** the answer of `scan` has no `restartDue`, and its other fields are as usual
