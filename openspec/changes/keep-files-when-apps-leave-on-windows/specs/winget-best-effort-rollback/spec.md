## ADDED Requirements

### Requirement: An undo leaves the apps of Winget and Chocolatey
A rollback that undoes a run, or goes back to a generation, SHALL NOT start an uninstaller for a Winget or Chocolatey app. The preview and the rollback SHALL name each such app that is not recorded as removed with a `package_left` warning that has its `driver` and `ref` and the command that removes it. The rollback SHALL close each run that it undoes as a whole, also when every app stays.

#### Scenario: A run is undone and its apps stay
- **WHEN** a confirmed rollback undoes a run that added Winget and Chocolatey apps
- **THEN** every one of these apps SHALL stay and SHALL be named in `warnings`, and in neither `removedRefs` nor `failedRefs`

#### Scenario: A target in the middle of a run
- **WHEN** `--to` names a generation of a run that has later generations too
- **THEN** the rollback SHALL NOT close that run

#### Scenario: A run that only added such apps
- **WHEN** the text of a setup tells how to undo it, and the run only added Winget or Chocolatey apps
- **THEN** it SHALL offer no undo, and SHALL say that `--remove-apps` removes an app

#### Scenario: The run before it
- **WHEN** the newest run was undone and its apps stayed
- **THEN** the next rollback SHALL be able to undo the run before it

### Requirement: The person picks the apps to remove
`rollback --remove-apps` SHALL remove only the named Winget and Chocolatey apps that a recorded run added and no later rollback removed, also when that run is already undone. It SHALL undo nothing else. `all` SHALL need `--run-id` and SHALL mean the apps of that run, without those that a later run added again and that was not undone. The engine SHALL pick no app by itself.

#### Scenario: A pick after the undo
- **WHEN** a run was undone, and the person then picks one of its apps with `--confirm`
- **THEN** the engine SHALL remove this app and no other one
- **AND** it SHALL record the removal

#### Scenario: A name that is not in the history
- **WHEN** one of the names is no app that Endstate installed, or its removal is already recorded
- **THEN** the engine SHALL refuse the command before any change

#### Scenario: A later setup added the app again
- **WHEN** `all` names the apps of a run, and a later run that was not undone added one of them again
- **THEN** the engine SHALL leave this app and name it with `package_left`

#### Scenario: No app is left to remove
- **WHEN** `all` names a run that has no app left to remove
- **THEN** the command SHALL succeed and say that there is none in `warning`
- **AND** it SHALL start and record nothing

#### Scenario: The preview of a removal
- **WHEN** `--remove-apps` runs with `--dry-run`
- **THEN** the answer SHALL name the picked apps in `removedRefs`, have the full caveat in `warning` and that a later setup can use the apps too, and have an `app_running` warning for each app that is open or for which the engine cannot tell

#### Scenario: A picked app is open
- **WHEN** a picked app is open and the command has `--confirm`
- **THEN** the engine SHALL start its uninstaller

#### Scenario: Chocolatey asks once for all
- **WHEN** Chocolatey needs administrator rights and removes several apps in one call
- **THEN** that call SHALL have only picked apps

### Requirement: A removal is reported after a look
The engine SHALL report and record a picked app as removed only when its package manager no longer lists it. The engine SHALL NOT stop an uninstaller. When one does not end within the time limit, the engine SHALL end its own wait, start no further uninstaller and answer. The record that `install-updates` uses for a running installer SHALL then name the uninstaller or the program that waits for it, and no command SHALL start an installer or uninstaller while it runs.

#### Scenario: An uninstaller waits for an answer
- **WHEN** an uninstaller does not end within the time limit, and the app is still listed
- **THEN** the app SHALL be in `failedRefs` with a `removal_unknown` warning, and the uninstaller SHALL go on
- **AND** each app that was not started SHALL be in `failedRefs`

#### Scenario: The app is gone and its uninstaller is still open
- **WHEN** an uninstaller does not end within the time limit, and the app is no longer listed
- **THEN** the app SHALL be in `removedRefs`, with an `uninstaller_open` warning

#### Scenario: The next command comes while the uninstaller runs
- **WHEN** an `apply`, a rollback or a second removal starts while an uninstaller runs for which the engine no longer waits
- **THEN** the command SHALL fail with `INSTALLER_RUNNING` and SHALL have started nothing

#### Scenario: An uninstaller is no update
- **WHEN** the record names an uninstaller, whether it runs or has ended
- **THEN** `scan` SHALL NOT report it as an interrupted update

#### Scenario: An update was cut off before the removal
- **WHEN** an update of one app was cut off, and the person then removes another app
- **THEN** `scan` SHALL still report that update as interrupted, until the next update starts

#### Scenario: Several copies of one app
- **WHEN** Winget removes nothing because several versions are installed, or one of several copies is still there
- **THEN** the app SHALL be in `failedRefs` with a `removal_failed` warning that gives this reason

#### Scenario: Winget returns too early
- **WHEN** Winget ends without an error while it still lists the app
- **THEN** the engine SHALL look again for a short time before it answers

#### Scenario: The uninstaller ended later
- **WHEN** the person picks the same app again and it is no longer listed
- **THEN** the engine SHALL record it as removed and start no uninstaller

## MODIFIED Requirements

### Requirement: Best-effort rollback for non-native backends

The engine SHALL extend `rollback` to package backends that have no native rollback but can uninstall packages. For these, other than Winget and Chocolatey, rollback SHALL uninstall the packages recorded as added after the target Provisioning Generation. Eligibility SHALL be discovered by the backend exposing an uninstall capability; a backend that can neither roll back natively nor uninstall SHALL refuse without changing any state.

#### Scenario: Rollback to a generation uninstalls later additions

- **WHEN** `rollback --to <N> --confirm` runs on a non-native backend that can uninstall, other than Winget and Chocolatey
- **THEN** the engine SHALL uninstall the union of the added references recorded by every Provisioning Generation numbered greater than N
- **AND** it SHALL NOT uninstall packages recorded at or before generation N

#### Scenario: Bare rollback reverts the most recent generation

- **WHEN** `rollback --confirm` runs with no target on a non-native, uninstall-capable backend other than Winget and Chocolatey
- **THEN** the engine SHALL uninstall the added references recorded by the most recent Provisioning Generation

#### Scenario: Backend that cannot uninstall refuses

- **WHEN** `rollback` runs on a backend with neither native rollback nor an uninstall capability
- **THEN** the engine SHALL refuse with a stable error code
- **AND** it SHALL NOT modify the installed package set

#### Scenario: Unknown target generation is rejected

- **WHEN** `rollback --to <N>` references a Provisioning Generation number that does not exist
- **THEN** the engine SHALL return a stable error
- **AND** it SHALL NOT modify the installed package set

#### Scenario: Nothing to roll back is a no-op

- **WHEN** the target generation is already the most recent (no later additions are recorded)
- **THEN** the engine SHALL report that there is nothing to roll back
- **AND** it SHALL NOT uninstall anything

### Requirement: Best-effort uninstall tolerates per-package failure

Because per-package uninstall is non-atomic, rollback SHALL attempt every targeted package independently, until an uninstaller exceeds its time limit, and report per-package outcomes rather than aborting on the first failure. A package that is already absent SHALL count as a successful removal.

#### Scenario: Per-package failure does not abort the rollback

- **WHEN** one targeted package fails to uninstall (for example, another installed package still depends on it)
- **THEN** the engine SHALL continue attempting the remaining targeted packages
- **AND** it SHALL report the failed package(s) in the result
- **AND** the result SHALL be marked partial

#### Scenario: Already-absent package is a successful no-op

- **WHEN** a targeted package is already not installed
- **THEN** the engine SHALL treat it as successfully removed
- **AND** it SHALL NOT report an error for that package

#### Scenario: Untracked dependencies are surfaced as a caveat

- **WHEN** a best-effort rollback uninstalls packages
- **THEN** the engine SHALL surface a caveat that package-manager-pulled transitive dependencies and co-installs are not tracked and may remain installed

#### Scenario: What an uninstaller can delete is said before the person agrees

- **WHEN** `rollback --remove-apps`, or its preview, names a package of Winget or Chocolatey
- **THEN** the engine SHALL surface a caveat that the uninstaller of an app can delete what the app kept on the computer, in files and in the registry, also from before the setup

#### Scenario: Nobody asked for a preview

- **WHEN** a command starts the uninstaller of a Winget or Chocolatey app, or removes a Homebrew cask, which can start one
- **THEN** the engine SHALL say before the first start what an uninstaller can delete: on `stderr`, or with `--events jsonl` in an `item` event with status `removing`
- **AND** the `warning` of the answer SHALL say it too, also when the removal failed
