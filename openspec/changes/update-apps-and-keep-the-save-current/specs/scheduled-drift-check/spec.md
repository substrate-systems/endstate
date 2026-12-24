## ADDED Requirements

### Requirement: A switch says whether the daily run saves

`schedule set --save-changes on|off` SHALL store the switch in the folder of the saves. The command SHALL NOT turn the daily check or its upload on or off, also not one that was on before. When the system cannot start a daily run, it SHALL still store the switch and SHALL give the reason in `daily`. A switch that nobody chose SHALL be absent in `schedule status`.

#### Scenario: The person leaves the switch on after the first save

- **WHEN** a person made a first save and ends the screen with "Save what changed" on
- **THEN** the app calls `schedule set --save-changes on`, and the daily run is registered

#### Scenario: Nobody chose

- **WHEN** a person saves by hand in the terminal and sets no switch
- **THEN** no daily run is registered, and no automatic save is written

#### Scenario: Somebody turned the upload off last month

- **WHEN** the check with its upload was turned off, and the person turns "Save what changed" on
- **THEN** the daily run saves on this computer, and neither checks nor uploads

#### Scenario: An AppImage

- **WHEN** the switch is set from an AppImage
- **THEN** the switch is on, `daily.registered` is `false` with a reason, and `saves refresh` works when Manage opens

#### Scenario: Back to an older engine and forward again

- **WHEN** an older engine rewrote its settings of the daily run in between
- **THEN** the switch is as the person left it

### Requirement: One daily run serves every state folder

Before it changes the daily run, the engine SHALL ask the system for the registered command and its state folder. With the switch on, an existing daily run SHALL stay, and without one it SHALL be registered at the stored time, else 09:00. With the switch off, it SHALL be deleted only when the daily check is off in that folder. `daily.registered` SHALL come from the system. With the switch on, `saves refresh` SHALL register a missing daily run again, with the stored state folder.

#### Scenario: An app and a terminal with another state folder

- **WHEN** the app turned the switch on and the terminal turns it off
- **THEN** the daily run of the app is gone, unless the daily check is on in the state folder of the app

#### Scenario: The terminal has a daily check already

- **WHEN** the terminal registered the daily check, and the app with another state folder turns the switch on
- **THEN** the same daily run still checks and uploads as before, and now also saves

#### Scenario: The daily run starts an older engine

- **WHEN** the registered program is neither this engine nor the one that an engine with the switch noted, and the person turns the switch on
- **THEN** a daily run with this engine takes its place, with the same state folder, time and interval, and nobody starts the other program
- **AND** when that fails, `daily.registered` is `false` with a reason

#### Scenario: A weekly check

- **WHEN** the daily check runs once a week and the person turns the switch on
- **THEN** it still runs once a week, and `daily.interval` is `weekly`

#### Scenario: Something deleted the daily run

- **WHEN** the switch is on, the system has no daily run any more, and Manage opens
- **THEN** `saves refresh` registers it again

### Requirement: A daily run of somebody else stays as it is

The engine SHALL NOT start the program that a daily run names. A Windows task with the name of Endstate SHALL count as its own only with one action, a full path to a program called `endstate`, and exactly the options of `schedule run` in their order. The values of `--root` and `--state-root` SHALL decide nothing. Any other task, and an unreadable one, SHALL stay as it is with every command. The user units of Linux SHALL count by their options and the recorded hashes.

#### Scenario: A script with the name of the task

- **WHEN** the task `Endstate\DriftCheck` starts a script of the person, and the switch goes on or off
- **THEN** the switch is stored, the task is as before, and `daily` has `registered` `false` with the reason `OWNERSHIP_CONFLICT` and a remedy

#### Scenario: The daily check meets such a task

- **WHEN** `schedule enable` or `schedule disable` finds a task that is not the one of Endstate
- **THEN** the command fails with `TASK_REGISTRATION_FAILED` and the same reason, and the task and the settings are as before

#### Scenario: Somebody changed the task of Endstate

- **WHEN** the task has a second action or one option more
- **THEN** it does not count as the one of Endstate

#### Scenario: A task of an earlier version

- **WHEN** the task has no root, a drive, a relative path or a folder that is gone, as earlier versions wrote it
- **THEN** it counts as the one of Endstate, and the person can change it and turn it off

#### Scenario: A task that cannot be read

- **WHEN** the description of the task is damaged
- **THEN** nothing changes, and the reason is `INSPECTION_FAILED`

#### Scenario: Another account

- **WHEN** an administrator turns the switch on, and the task belongs to another account of the computer
- **THEN** that task stays, and the reason is `OTHER_ACCOUNT`

### Requirement: Lost letters belong to nobody else

A console can lose letters of a path in the task. When everything else fits, the task SHALL count as the one of Endstate. The engine SHALL write a new task only from its own values and SHALL NOT write a text back that Windows showed. When the state folder is not known, the engine SHALL use the noted one, and `off` SHALL keep the daily run when the check of the noted folder or of the caller is on.

#### Scenario: A name in Greek

- **WHEN** the engine is in the folder of an account with a Greek name, and the console shows `?` for its letters
- **THEN** `enable`, `disable`, `on` and `off` work, and the paths in the task are the right ones

#### Scenario: Whose check it is

- **WHEN** the letters of the state folder are lost, the check is on there, and the person turns the switch off
- **THEN** the daily run stays, and the check goes on

#### Scenario: A daily run that somebody turned off

- **WHEN** the check is on, somebody turned the task off beside Endstate, and the switch goes off
- **THEN** the task stays, and the answer has the reason `NOT_STARTED`, as `schedule status` has

### Requirement: A note about something that is gone does not count

The noted program and the noted state folder SHALL count only while they are there. Else the engine SHALL act as if there were no note. A question SHALL NOT make a folder. When the folder of the daily run or its settings are gone, the engine SHALL use the caller's folder: `on` SHALL register a daily run that saves, with the interval and time of the old one, and `off` SHALL keep the daily run when the caller's check is on. The note SHALL stay in the file.

#### Scenario: A new installation in another folder

- **WHEN** the switch is on, the person installs Endstate in another folder, and the program of the daily run is gone
- **THEN** `daily.registered` is `false` with the reason `OLDER_PROGRAM`, and `on` registers the new engine

#### Scenario: The drive with the state folder is away

- **WHEN** the state folder of the daily run is on a drive that is not there, and the switch is on
- **THEN** `daily.registered` is `false` with the reason `STATE_DIRECTORY_UNAVAILABLE`
- **AND** `on` registers a daily run with the caller's folder, and `off` removes the old one

#### Scenario: The whole folder of Endstate moved

- **WHEN** a person moved the folder of Endstate with its state, the check is on, and the switch goes off
- **THEN** the daily run stays, and the old folder is not made again

#### Scenario: The drive comes back

- **WHEN** the drive of the daily run is there again, and nobody registered another one
- **THEN** the daily run saves as before, and the status says so

### Requirement: Settings of a root that is gone can be taken over

`schedule enable` and `schedule disable` SHALL refuse saved settings that name another engine root while that root is there. When it is not there any more, both SHALL work and SHALL take the settings and the daily run over. On Linux, units without recorded hashes SHALL count as those of Endstate only when they are byte for byte what Endstate writes for their command, and the settings of that daily run are gone.

#### Scenario: A folder moved by hand

- **WHEN** a person moved the folder of Endstate with its state and opens it from the new place
- **THEN** `schedule enable` registers the engine there, and `schedule disable` ends the check

#### Scenario: A copy beside the original

- **WHEN** the settings are a copy, and the folder that they name is still there
- **THEN** both commands fail with the reason `OWNERSHIP_CONFLICT`, and nothing changes

### Requirement: A daily run that is right stays

`schedule enable` SHALL leave a task of Windows alone that has the command, the time, the interval and the conditions already. A new weekly task SHALL keep the day of the one before it.

#### Scenario: The app opens each morning

- **WHEN** the app registers the same check at each start, and the computer was off at the time of the daily run
- **THEN** Windows still makes up for the missed run

### Requirement: The daily run of Windows does not depend on the power supply or the hour

A task that the engine registers on Windows SHALL start on battery and SHALL go on when the computer changes to battery. A run whose time passed while the computer was off SHALL start later. Registering SHALL NOT start a run at once. The run SHALL work without a console window that stays open.

#### Scenario: A laptop

- **WHEN** the laptop runs on battery at the time of the daily run
- **THEN** the daily run starts

#### Scenario: The computer was off

- **WHEN** the computer was off at the time of the daily run and starts later that day
- **THEN** the daily run starts then

#### Scenario: The switch goes on in the evening

- **WHEN** the person turns the switch on after the time of the daily run
- **THEN** the first run is on the next day

### Requirement: The status does not guess

When the system does not answer in time, `daily` SHALL have the reason `NOT_KNOWN` and no `registered`. It SHALL NOT say that there is no daily run.

#### Scenario: A busy computer

- **WHEN** the scheduler or the program of the daily run does not answer within the time of `schedule status`
- **THEN** `daily` has `reason` `NOT_KNOWN`, and no `registered`

### Requirement: The daily check ends without ending the daily save

`schedule disable` SHALL turn off only the daily check and its upload. While "Save what changed" is on, the daily run SHALL stay registered. `enabled` and `autoPush` in `schedule status` SHALL speak of the check and its upload alone, and `daily.registered` of the daily run.

#### Scenario: The old check is switched off

- **WHEN** the check and "Save what changed" are on, and an app calls `schedule disable`
- **THEN** the next daily run saves what changed and starts no Winget

#### Scenario: Both are off

- **WHEN** the check is off and the person turns the switch off
- **THEN** no daily run is registered

### Requirement: The daily upload loses nothing

With auto-push, each detected drift SHALL first become a local file and the new registered manifest, and SHALL then join a stored queue. The queue SHALL go up oldest first and only when changed, with the stored session. An expired sign-in or a failed connection SHALL leave it as it is. A damaged entry SHALL be set aside and SHALL NOT block the others. A failure to store the manifest or the result SHALL have a stable error code. The switch SHALL NOT change this.

#### Scenario: Three days offline with the check and the switch on

- **WHEN** auto-push and "Save what changed" are on, and the computer is offline for three days
- **THEN** each captured file waits in the queue, and all go up on the first day with a connection
- **AND** the saves on this computer do not depend on it

## MODIFIED Requirements

### Requirement: schedule run verifies, optionally pushes, and records its result

`schedule run` SHALL first store `running` in place of the last result, and at the end `completed` or `failed`. With "Save what changed" on, it SHALL then do what `saves refresh --local-only` does. It SHALL verify the registered manifest, as before this change, only while the daily check is on. With auto-push, drift SHALL be captured, queued and uploaded as before. Findings and failed uploads SHALL NOT change the exit code or ask the person. It SHALL send no events.

#### Scenario: Interrupted run does not retain an earlier healthy result

- **WHEN** a run has acquired `run.lock` and is interrupted before terminal persistence
- **THEN** `last-run.json` reports the new run with `status: "running"`
- **AND** it SHALL not expose the previous healthy verification result

#### Scenario: Drift is recorded, exit stays zero

- **WHEN** `schedule run` finds 3 items drifted from the configured manifest
- **THEN** the process exits 0
- **AND** `last-run.json` records the run id, timestamp, and the 3 drifted items with reasons

#### Scenario: Auto-push reuses if-changed semantics

- **WHEN** `schedule run` executes with `autoPush: true` and the capture content hash is unchanged
- **THEN** the push outcome recorded in `last-run.json` is `skipped`

#### Scenario: Auth loss is recorded, not prompted

- **WHEN** `schedule run` executes with `autoPush: true` and no valid keychain session exists
- **THEN** the run completes verify, records an auth-required auto-backup outcome, and exits without prompting

#### Scenario: Only the switch is on

- **WHEN** "Save what changed" is on, and the daily check is off
- **THEN** the run starts no Winget and makes no request to the internet
- **AND** `lastRun` has `save` and no `verify`, and the queue of uploads is as it was

#### Scenario: A person who already uploads each day

- **WHEN** auto-push was on before the upgrade and the person turns on "Save what changed"
- **THEN** the save on this computer is written first, and the check, its queue and its uploads go on as before
- **AND** a failure of one of the two does not stop the other
