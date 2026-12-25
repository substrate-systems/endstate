## ADDED Requirements

### Requirement: Recovery Leaves A Target That It Does Not Recognise
When recovery of a pending intent finds a file, folder or registry value that holds neither its earlier state nor a state that the restore wrote, or that the engine cannot compare, it SHALL leave that target and undo the rest. Before it closes the intent, it SHALL record the target and its copy. The command SHALL put the record into a journal of its own under the run ID of the interrupted restore, SHALL name the target, and SHALL go on.

#### Scenario: Target edited after the stop
- **WHEN** a pending intent wrote two files, the person edited one of them, and a restore of other targets runs
- **THEN** the edited file is unchanged, the other file holds its earlier content, and the warning `restore_stopped_early` names the edited file
- **AND** the restore goes on, and the next command finds no pending intent
- **AND** two `revert` commands undo the new restore and then give the edited file its earlier content, with a copy of the edit in the backup folder of that `revert`

#### Scenario: The rollback itself was stopped
- **WHEN** a rollback of a folder is killed after it removed or returned some of its files, and `revert` runs
- **THEN** the folder holds its earlier content

#### Scenario: Set with a desktop setting and an edited file
- **WHEN** a pending intent wrote a desktop setting and a file, the person edited the file, and a restore runs
- **THEN** the setting has its earlier value and the edited file is in a journal of its own, under the run ID of the interrupted restore
- **AND** the set does not stay pending

#### Scenario: Registry value with a text type
- **WHEN** a pending intent changed a registry value that held text, the person changed it again, and `revert` runs
- **THEN** the value holds its earlier text

### Requirement: Recovery Names A Registry Value That No Journal Can Hold
A journal cannot use the copy of an earlier registry value of a type that `registry-set` does not write, such as `REG_BINARY`, or a copy that an older engine made. When recovery leaves such a value, it SHALL NOT record it. The value SHALL stay as it is, and the warning SHALL name it, its copy, and that no `revert` can undo it.

#### Scenario: Registry value with a binary type
- **WHEN** a pending intent replaced a binary registry value, the person changed it again, and a restore runs
- **THEN** the value stays as the person set it, and the warning names it and its copy
- **AND** no later `revert` deletes or replaces it

### Requirement: A Stopped Revert Of A Finished Set Is Finished By The Next One

Before `revert` changes the first target of a finished config set, the engine SHALL sync a mark that names the set. When a later `revert` finds the mark, it SHALL copy each target that it does not recognise, SHALL replace it with the earlier state, and SHALL name the folder of the copies in `backupLocation`. A target that cannot be read SHALL NOT be replaced.

#### Scenario: Stopped halfway through a folder
- **WHEN** a `revert` of a finished set is killed after it removed or returned some files of a folder, and `revert` runs again
- **THEN** the folder holds its earlier content and the set is reverted
- **AND** `backupLocation` names the folder with a copy of what the stop left

### Requirement: Revert Refuses A Set That It Cannot Tell Apart

A target of a config set that became a link, or a folder that holds a link or an object that the engine cannot copy, SHALL refuse the `revert`, also with the mark of a stopped `revert`. Without the mark, an edited target SHALL refuse it too, also when an older engine left the `revert` half-done. The message of a refusal SHALL name the place of the copy that holds the earlier state.

#### Scenario: Link after the stop
- **WHEN** a `revert` of a finished set was stopped, a file of the set became a link, and `revert` runs again
- **THEN** the `revert` fails with reason `target_changed_since_restore` and leaves the link as it is

#### Scenario: Edited after the restore
- **WHEN** no `revert` of the set started, the person edited one of its files, and `revert` runs
- **THEN** the `revert` fails with reason `target_changed_since_restore` and changes nothing
- **AND** the message names the copy of the earlier content of that file

## MODIFIED Requirements

### Requirement: Pending Journal Intents Are Recovered Before New Mutation
Before any restore-capable command performs new config mutation, the engine SHALL scan for pending migration intents and attempt idempotent rollback using their recorded backups and target actions. If recovery cannot complete, the command SHALL fail with `recovery_required` before any new config mutation. A target that recovery does not recognise does not count as a failure.

#### Scenario: Process died during commit
- **WHEN** a later restore-capable run finds a pending intent left after process death
- **THEN** the engine attempts rollback before planning any new target mutation
- **AND** records the intent `rolled_back` when recovery succeeds

#### Scenario: Pending recovery fails
- **WHEN** a pending intent cannot be rolled back completely, for example because a target cannot be written
- **THEN** the new command fails with reason `recovery_required`
- **AND** performs no new config mutation
