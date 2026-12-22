## ADDED Requirements

### Requirement: Revert Leaves An Unreachable Desktop Setting Pending
`revert` SHALL undo every config set of the restore run that it can undo and SHALL leave a set `pending` when its desktop does not run or does not let the value change. It SHALL then succeed with `outcome` `partial` and name the cause and the next step in each pending result. It SHALL NOT record a pending set as undone. A target that the person edited SHALL still refuse the whole restore run.

#### Scenario: Session ended before the revert
- **WHEN** a restore run changed an application's file and a GNOME setting, the GNOME session ended, and `revert` runs
- **THEN** the file holds its content from before the restore and the setting is unchanged
- **AND** the command succeeds with `outcome` `partial` and one `pending` result that says to log in to GNOME and to run revert again
- **AND** a streaming run emits an item with status `skipped` and reason `revert_pending`

#### Scenario: Revert after the next login
- **WHEN** the person logs in to that desktop and runs `revert` again
- **THEN** the setting holds its state from before the restore, with an absent value absent again
- **AND** the outcome is `complete` and no file is undone a second time

#### Scenario: What counts as pending
- **WHEN** a lock or the write tool refuses the value, the stored value is outside the contract, or the session keeps its settings in another place than the restored one
- **THEN** the set is `pending`, and `pendingCount` counts its results
- **AND** `outcome` is `complete` when nothing is pending and `preview` for a dry run

#### Scenario: Refusal that only the write shows
- **WHEN** the desktop refuses a setting only when the live revert writes it
- **THEN** the other targets stay undone, that setting is `pending`, and a later revert finishes it

#### Scenario: Edited file beside a pending setting
- **WHEN** a file of the restore run was edited after the restore and a desktop setting of the same run cannot be undone now
- **THEN** `revert` fails with detail reason `target_changed_since_restore` and changes nothing

#### Scenario: Interruption before the revert record
- **WHEN** a revert stops after it wrote the targets back and before it recorded the config set as undone
- **THEN** the next revert finds every target in its earlier state, writes none of them again and records the config set as undone

### Requirement: A Pending Restore Run Does Not Block Older Runs
The first live `revert` that finds that nothing of the newest active restore run can be undone SHALL stop there, SHALL report the pending results with `revertedRestoreRunId` `null`, and SHALL record that it stopped. A later `revert` that still cannot undo that run SHALL go on to the restore run before it. An older change that shares a target with a newer pending change SHALL stay pending until the newer one is undone.

#### Scenario: Second revert passes on
- **WHEN** the newest restore run holds only a GNOME setting, no GNOME session runs, and `revert` runs twice
- **THEN** the first run changes nothing and says that the next one goes on to the restore before it
- **AND** the second run undoes the older restore and still reports the GNOME setting as `pending`

#### Scenario: Two restores of one setting
- **WHEN** two restore runs changed the same desktop setting and its desktop does not let it change
- **THEN** both changes stay pending
- **AND** when the desktop allows it again, the first `revert` returns the value of the older restore and the second returns the value from before both
