## ADDED Requirements

### Requirement: Revert Undoes Desktop Settings Without Their Desktop
`revert` and the recovery of an interrupted restore SHALL undo a journaled desktop setting whether or not its desktop runs, when this process and the program that writes the setting resolve the settings store that the journal records. The release range SHALL NOT apply to an undo. A setting that cannot be undone now SHALL stay `pending` with its config set, its cause and the next step, while the other sets are undone and `outcome` is `partial`. A pending set SHALL NOT be recorded as undone.

#### Scenario: Session ended before the revert
- **WHEN** a restore run changed an application's file and a desktop setting, the desktop ended, and `revert` runs
- **THEN** the file and the setting hold their state from before the restore, with an absent value absent again
- **AND** the outcome is `complete`

#### Scenario: What counts as pending
- **WHEN** an administrator lock refuses the value, a tool or the store is unavailable, or this process, a running Plasma or the GNOME settings writer uses another store than the restored one, or the settings writer fails or changes nothing
- **THEN** the set is `pending`, `pendingCount` counts its results and a streaming run emits `skipped` with reason `revert_pending`
- **AND** the next `revert` starts with that set again
- **AND** a repeated `revert` that changes nothing adds no backup

#### Scenario: Refusal that only the write shows
- **WHEN** a setting is refused only when the live revert writes it
- **THEN** the other targets stay undone, that setting is `pending`, and a later revert finishes it

#### Scenario: Interruption before the revert record
- **WHEN** a revert stops after it wrote the targets back and before it recorded the config set as undone
- **THEN** the next revert finds every target in its earlier state, writes none of them again and records the config set as undone

### Requirement: Revert Keeps A Desktop Setting That Changed After The Restore
A desktop setting that holds neither the restored state nor the earlier one, or a stored value outside the contract, SHALL stay as it is and be reported as `kept`. The rest of the run SHALL be undone and the run SHALL be closed. An edited file or registry target SHALL still refuse the whole restore run, and the refusal SHALL name that target in its remediation.

#### Scenario: Setting toggled between restore and revert
- **WHEN** the person changed the restored setting and then runs `revert`
- **THEN** the setting keeps the person's value, `keptCount` is 1 and the outcome is `complete`
- **AND** a streaming run emits `skipped` with reason `setting_conflict`

#### Scenario: Edited file beside a desktop setting
- **WHEN** a file of the restore run was edited after the restore
- **THEN** `revert` fails with detail reason `target_changed_since_restore`, names the file and changes nothing

### Requirement: Only An Explicit Request Passes A Pending Run
While all that is left of the newest active restore run is pending, `revert` SHALL report it with `revertedRestoreRunId` `null`, SHALL leave the older runs alone and SHALL name `--skip-pending` when an older run exists. With `--skip-pending`, it SHALL go on to the restore run before it. An older change that shares a target with a newer pending change SHALL stay pending until the newer one is undone.

#### Scenario: Repeated revert
- **WHEN** the newest restore run holds only a locked setting and `revert` runs twice
- **THEN** both runs report the setting as `pending` and change nothing
- **AND** `revert --skip-pending` undoes the older restore

#### Scenario: Two restores of one setting
- **WHEN** two restore runs changed the same setting and a lock refuses it
- **THEN** both changes stay pending, also with `--skip-pending`
- **AND** without the lock, the first `revert` returns the value of the older restore and the second the value from before both

### Requirement: An Interrupted Desktop Restore Holds Only Its Own Targets
Recovery SHALL undo each interrupted restore on its own. One that holds a desktop setting and cannot be undone now SHALL wait without stopping the others, a later restore or a revert.

#### Scenario: Interrupted restore of a locked setting
- **WHEN** an interrupted restore changed a desktop setting that a lock now refuses
- **THEN** `revert` lists it as `pending` and undoes the newest finished restore
- **AND** no part of an apply writes a target of it: a config set, a module restore, an inline `restore` entry, an app preference and a Home Manager activation that shares one is left out with `recovery_required`, the cause and the next step
- **AND** a target counts as shared under every path that leads to it, such as one through a link
- **AND** a Home Manager write that the collision check does not claim, such as an activation block, is the exception
- **AND** a dry run waits for a running restore and reports the same, except a refusal that only the write can show
- **AND** everything that shares no target is applied, and the outcome is `partial`

#### Scenario: Setting changed after an interrupted restore
- **WHEN** an apply, a restore or a rollback first undoes an interrupted restore and keeps a desktop setting, because it changed after that restore
- **THEN** the command names the setting and no part of it writes that setting: a config set, a module restore, an inline `restore` entry and a Home Manager activation that would write it is left out with `setting_conflict`, the cause and the next step
- **AND** a Home Manager write that the collision check does not claim is the exception here too
- **AND** a dry run reports the same
- **AND** the next command writes the setting as usual

#### Scenario: Rollback to a Home Manager generation over a held target
- **WHEN** `rollback --to <n> --enable-restore` would reactivate a build that writes a held target, that calls dconf while a GNOME setting is held, or that is no longer available
- **THEN** it fails with `recovery_required`, the cause and the next step before it changes packages, and its dry run fails the same way
- **AND** a rollback without `--enable-restore` still runs

#### Scenario: App preferences beside an interrupted restore
- **WHEN** an apply would write app preferences, or a rollback of a run would undo them, and an interrupted restore that cannot be undone now holds the file or registry value of one of them
- **THEN** that preference is `skipped` with reason `recovery_required`, a warning names the app, the preference, the cause and the next step, and the other preferences are written or undone
- **AND** the apply reports `partial`, also when the run has no other configuration
- **AND** the rollback removes the packages of the other apps, names the ones that stay, fails with `ROLLBACK_FAILED` and keeps the run open, so that the same undo finishes once the interrupted restore is undone
- **AND** a package that two apps name stays when either has a held preference
- **AND** a rollback that fails in another way too, such as at an uninstall, still names every held preference, what stays and the next step
- **AND** the next step, followed literally, lets the same command finish
- **AND** the dry run of each gives the same answer, except a refusal that only the write can show

#### Scenario: App preferences beside restore records of other targets
- **WHEN** an interrupted restore of other targets cannot be undone, or the record of a finished restore is damaged, and a command has only app preferences to restore or undo
- **THEN** it writes or undoes every preference and removes every package of the run, and neither its result nor its dry run mentions the record

#### Scenario: App preferences beside a record that does not name its targets
- **WHEN** the record of an interrupted restore cannot be read well enough to know its targets
- **THEN** every preference is `skipped` with reason `recovery_required`, and the warning names the folder of the record
- **AND** the warning gives two ways out, to put the folder back from a backup or to move it to another place, and says that Endstate can no longer undo that restore after a move
- **AND** the packages of apps without a held preference are installed or removed as usual, and its dry run gives the same answer

#### Scenario: The recovery changes targets back
- **WHEN** an apply, a restore, a rebuild or a rollback first undoes an interrupted restore
- **THEN** an `interrupted_restore_undone` warning names each target that it changed back, also when the recovery could not finish
- **AND** a command that fails after it, at any later step, names these targets in `error.message`, also a `revert`
- **AND** a `revert` that is tried again does not name a target that an earlier try changed back
- **AND** a dry run names the targets that a live run would change back, and says that the preview shows them as they are now

#### Scenario: A rebuild cannot verify
- **WHEN** the verify step of a rebuild cannot run after its apply step
- **THEN** the rebuild returns that error, and its `data` keeps the `apply` result with its warnings and the configuration arrays

#### Scenario: Home Manager alone beside an interrupted restore of files
- **WHEN** an interrupted restore of files alone cannot be undone, and the command is that rollback or an apply whose only configuration is Home Manager
- **THEN** the command goes on when its build writes none of those files, and fails with `recovery_required` when it writes one
- **AND** the record of a finished restore, damaged or not, and a file that is no record do not stop it, while the record of an interrupted restore that names no target does
- **AND** its dry run gives the same answer, except a refusal that only the write can show, and except an apply whose dry run warns `home_manager_collision_check_incomplete` or `home_manager_not_evaluated`

#### Scenario: Recovery keeps a value that changed since
- **WHEN** the recovery in an apply, a restore, a rollback or a revert keeps a desktop setting that changed after the interrupted restore
- **THEN** that command names the setting and says that it changed after the restore, so it stays as it is
- **AND** a command that fails names it in `error.message`, also when its result carries the warning

#### Scenario: A rollback of a run fails part way
- **WHEN** a live rollback cannot write a preference back, cannot record what it undid or cannot remove a package
- **THEN** it gives back the other preferences, and removes no package when a preference or its record failed
- **AND** its result lists as removed or `reverted` only what it removed or gave back, and in `failedRefs` the packages whose removal failed
- **AND** the error names what failed with its file, registry key or package and the next step, and the same undo finishes once the cause is gone
- **AND** a Home Manager step that fails after the package step names the packages that the rollback removed

#### Scenario: Revert that only finishes an interrupted restore
- **WHEN** `revert` recovers an interrupted restore and no finished restore is left to undo
- **THEN** `results` lists each target that the recovery changed back as `reverted`, and `revertCount` counts them
- **AND** `revertedRestoreRunId` is `null`, and a target that already held its earlier state is not listed

### Requirement: A Restore Says When It Removes The Person's Own Choice
When a captured desktop setting is absent and the machine holds a value for it, the restore item SHALL carry a warning, in a preview and in a live run, that the person's own choice is removed and the desktop's default applies.

#### Scenario: Captured absence over a value
- **WHEN** the capture holds no value for a setting that the person has set
- **THEN** the item in `restoreItems` carries the warning in the preview and in the apply
- **AND** an item that sets a value, or resets a setting that has none, does not carry it
