## ADDED Requirements

### Requirement: The daily check compares with a copy of the last save by hand

The engine SHALL keep its own copy of the save that the daily check compares with. The first copy SHALL be a save by hand with the `computerId` of this computer, or without an ID and with the name of this computer. After that, each registered file with another content SHALL replace it. An automatic save SHALL never be the copy. A file that needs others beside it, or an automatic one, SHALL fail with `MANIFEST_VALIDATION_ERROR` once a copy exists.

#### Scenario: The person deletes their file

- **WHEN** the person deletes the file of their registered save
- **THEN** the daily check still compares with that save

#### Scenario: The person saves over the file

- **WHEN** the registered file has the content of a newer save
- **THEN** the next run compares with the newer one

#### Scenario: Registering an automatic save

- **WHEN** a copy exists and `schedule enable` names an automatic save
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR`, and the copy stays

#### Scenario: An older engine ran in between

- **WHEN** an older engine made its own capture the baseline
- **THEN** the next run of this engine compares with the copy

#### Scenario: A save without an ID

- **WHEN** the copy comes from an older engine
- **THEN** `schedule status` has `needsSave` until the next save by hand

### Requirement: The daily backup goes on as before until a save by hand

Without a copy, `schedule run` SHALL make and upload daily backups as it did before this change. It SHALL use the backup in `--backup-id`, else the only existing one, without counting automatic backups. With none or several, it SHALL return `BACKUP_SETUP_REQUIRED` with the outcome `setup_required`, and SHALL NOT create one. `dailyBackup` in `schedule status` SHALL be `as_before` without a copy and `own_backup` with one.

#### Scenario: No save by hand is known at the upgrade

- **WHEN** automatic backup was on at the upgrade and no save by hand is registered
- **THEN** a change still makes a daily backup in the same backup, and `schedule status` says `as_before`

#### Scenario: A set up starts nothing

- **WHEN** a person sets up a computer and has not saved there
- **THEN** no automatic save goes to a backup of its own

### Requirement: The engine saves by itself only when something changed

With auto-push on and a copy, `schedule run` SHALL save when the differences are not those of the newest automatic save against this copy. Without such a save, it SHALL save when there is a difference or when the copy itself was never uploaded. Each app SHALL have one entry, whatever found it. Each differing setting SHALL have one with a hash of its present content, which SHALL NOT leave the computer.

#### Scenario: The same change on three days

- **WHEN** an app is removed and the check runs on three days
- **THEN** only the first run makes an automatic save

#### Scenario: A setting that changes again

- **WHEN** a differing setting has yet another content on the next day
- **THEN** the second run makes a new automatic save

#### Scenario: Everything is back

- **WHEN** the newest automatic save has one difference and the person takes that change back
- **THEN** the next run makes one more automatic save, and the run after it none

#### Scenario: A save by hand that stays on the computer

- **WHEN** a person saves by hand only to a file and nothing differs from it
- **THEN** the next run uploads one automatic save

### Requirement: What was not checked is not a change

When a source fails in a run, also only during the capture, the run SHALL NOT make an automatic save and SHALL keep the stored differences. It SHALL still upload what waits, and SHALL then fail with `CAPTURE_FAILED` and name the source. A source that is not installed, or that the engine skips by its own rule, SHALL NOT count as failed. A stored difference that was not checked in this run SHALL stay.

#### Scenario: Flatpak fails for one day

- **WHEN** a change waits and Flatpak cannot list its apps today
- **THEN** the change still waits, and no save without the Flatpak apps is made
- **AND** `schedule status` shows a failed run that names Flatpak

#### Scenario: A package manager was removed

- **WHEN** Chocolatey is no longer installed and the person updates a Winget app
- **THEN** the run makes an automatic save, and an open change of a Chocolatey app stays open

### Requirement: The last five automatic saves are kept

The engine SHALL keep the last five automatic saves on the computer, beside the copy. For each it SHALL store when it was made, the state of its upload and when that ended. A save with a started upload SHALL stay until that has ended. Only the user SHALL be able to read these files.

#### Scenario: The sixth automatic save

- **WHEN** five automatic saves exist and a sixth is made
- **THEN** the oldest automatic save goes, and the copy stays

### Requirement: An automatic save holds the whole computer

An automatic save SHALL be a full capture without the apps in `leftOut` of the copy, and SHALL keep that list. It MAY therefore lack an app that is gone. It SHALL have the number of open changes in `automatic.unanswered`.

#### Scenario: An app is gone

- **WHEN** one app is removed and the check makes an automatic save
- **THEN** that save does not hold the app and says that one change is open
- **AND** the copy still holds the app

#### Scenario: An app that the person left out

- **WHEN** the copy leaves out an app and another app was updated
- **THEN** the automatic save holds the updated app and not the left-out one

### Requirement: A change waits until the person answers

`unanswered` in `schedule status` SHALL give the number of differences of the newest automatic save, while that save was made against the present copy and has any. `pendingUpload` SHALL give the state of the upload beside it. Another content of the copy SHALL drop an automatic upload that has not started. Registering the same content again SHALL change nothing.

#### Scenario: Looking after three days

- **WHEN** three changes happened on three days and the person opens the app on the fourth
- **THEN** all three are open against the last save by hand

#### Scenario: The sign-in has expired

- **WHEN** a change is open and the upload needs a new sign-in
- **THEN** `schedule status` has both `unanswered` and the outcome `auth_required`

#### Scenario: Saving by hand

- **WHEN** an automatic upload waits for a connection and the person registers a new save
- **THEN** `unanswered` is absent at once, and that upload does not start any more

#### Scenario: The app starts again

- **WHEN** the desktop app registers the same save at its start
- **THEN** the changes still wait

### Requirement: Automatic saves have their own backup

With a copy, the engine SHALL upload automatic saves only to a backup that holds nothing else, one for each computer. The first upload SHALL create it, with a name that ends with `(automatic saves)`. An automatic save SHALL NOT go to the backup in `--backup-id`. The engine SHALL NOT remove a version or a backup in the cloud. `schedule status` SHALL name the backup in `automaticBackupId`.

#### Scenario: Ten automatic saves

- **WHEN** the person's backup has six versions and ten automatic saves are uploaded
- **THEN** the person's backup still has the same six versions

#### Scenario: The upload fails after the backup was created

- **WHEN** the automatic backup exists without a version
- **THEN** the next run uses it and creates no other

#### Scenario: The person deleted the backup

- **WHEN** the automatic backup no longer exists and an automatic save waits
- **THEN** the next run creates a new one

### Requirement: Automatic saves leave room for the person

With a storage limit, an automatic save SHALL be uploaded only when the backup of the person can still grow to its full set after it. The full set SHALL be seven saves of the size of the newest save by hand: six that the service keeps, and one on its way. Otherwise the outcome SHALL be `no_room`, and the next run SHALL try again.

#### Scenario: Little room

- **WHEN** the person's backup has two saves and the free room is enough for five more
- **THEN** the automatic save is not uploaded, and five saves by hand still can be

### Requirement: A push by hand does not go to an automatic backup

When a push by hand names no backup, the engine SHALL NOT choose an automatic one, and SHALL create one when no other exists. A push by hand or a `schedule enable` that names an automatic one SHALL fail with `BACKUP_IS_AUTOMATIC`. The remediation SHALL name the backup of the person when there is one. A backup is automatic when its ID is stored as such or its name ends with `(automatic saves)`.

#### Scenario: The automatic backup changed last

- **WHEN** the automatic backup is the first in the list and `backup push` names no backup
- **THEN** the save goes to another backup

#### Scenario: The person names the automatic backup

- **WHEN** a person pushes a save with the ID of the automatic backup
- **THEN** the push fails, and the remediation names their own backup
