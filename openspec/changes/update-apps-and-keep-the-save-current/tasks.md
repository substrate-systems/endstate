Each slice fits half a day of one builder. In each, write the test of a scenario first and see it fail. The commit that changes a command, field, event, error or warning also changes the named contract section, `readme.md`, the usage text and the advertised flags. It also puts the real type in the place of the sample type in `update_samples_test.go`.

**Stands on** says which code a slice needs: `main` is released code, `branch` is the branch that this change stands on, and `scan` is slice 7 of `show-changes-since-a-save`, which is not merged into it yet.

| # | Slice | Needs | Stands on | Build and test on Linux alone |
|---|-------|-------|-----------|-------------------------------|
| 1 | Update a Flatpak app | | branch | yes |
| 2 | Update a Winget app | 1 | branch | yes, with recorded answers; proof in 14 |
| 3 | Update a Chocolatey package | 1 | branch | no: starting with administrator rights needs Windows |
| 6 | The store of saves | | main | yes; the rename also in CI on Windows |
| 7 | Replace one app in a save | | main; its tests with `seenVersion` and `leftOut` on branch | yes |
| 8 | `saves keep`, `saves list`, `saves undo` | 6, 7 | branch | yes |
| 4 | Dry run | 1, 2, 6, 8 | branch | yes |
| 5 | The run | 4 | branch | yes, with fake drivers |
| 9 | The run writes the save, and `saves refresh` | 5, 7, 8 | scan | yes |
| 10 | The local look, and the switch | 9 | scan | mostly; the uninstall list with fixtures, the registration in CI on Windows |
| 13 | Screens | the samples | desktop repository | yes |
| 14 | Proof on real computers | 3, 10, 13 | all | no |

The table is in the order of the work: 4 and 5 read the kept save for held apps, so 6 and 8 come first. 1, 6, 7 and 13 can go side by side. Slices 11 and 12, the settings in automatic saves, left this change. Slice 3 is the next to go when time is short.

**One fact is open that 9 and 10 rest on:** that two readings of an unchanged Windows computer agree. It is proven for Fedora and Ubuntu only (task 0.2 of `show-changes-since-a-save`). Each run writes such a reading into the save, and so does each automatic save. Without the fact, on Windows a run may renew only the apps that it updated, and no automatic save is allowed. The proof runs in CI on Windows as soon as this branch may be pushed.

**5 does not ship without 9:** a run that leaves the save as it was would show each update as a change.

## 1. Slice: update a Flatpak app

Files: `internal/driver/update.go` (new), `internal/driver/flatpak/update.go` (new) and tests.

- [x] 1.1 Add the optional interface `Updater`: `Update(ctx, ref, version) (UpdateResult, error)`, with status, reason, installed version and restart. Give it the words of `answers.md`.
- [x] 1.2 Update Flatpak in each installation that has an update. Compare the build before and after. Test a user, a system and a custom installation, an app in two of them, a masked app, no network, missing rights, an app that Flatpak replaces, and a call that says nothing to do.
- [x] 1.3 Take the newest version and never a chosen build: in a container, Flatpak refuses `--commit` for an app of everybody without root.
- [x] 1.4 Say which versions are installed and which apps are open (`StateReader`), from `flatpak list` and `flatpak ps`.

## 2. Slice: update a Winget app

Files: `internal/driver/winget/upgrade.go` (new) and tests; `internal/commands/updates.go` for App Installer.

- [x] 2.1 Call `winget upgrade` with the exact arguments of the design. Test each exit code of the design, one that is not known, and a program that does not end normally.
- [x] 2.2 Read the version directly before the update and again after it, with `Installed` in the interface `Updater`. Test an old version, another one and a pending restart.
- [x] 2.3 Move App Installer to `notChecked` in `updates`, and out of `count`.
- [x] 2.4 Put `name` and `listed` into the rows of `updates`. Test an app of the user, one of the computer, one without an entry, and labels in another language. An entry that is not in the uninstall list, or that looks different, is left out.
- [x] 2.5 Contracts: `cli-json-contract.md` (`updates`).

## 3. Slice: update a Chocolatey package

Files: `internal/driver/chocolatey/upgrade.go`, `elevate_windows.go`, `elevate_other.go` (new) and tests.

- [x] 3.1 Start `choco upgrade` with the request for administrator rights, wait for its end and take its exit code. Without the request when the process has the rights. Test a no, a restart code and a failure.
- [x] 3.2 Pass the reference and version as separate arguments.
- [x] 3.3 Read the version from the folder of Chocolatey, not from output. Skip a pinned package before Windows asks, and never install one that is gone.
- [ ] 3.4 On Windows: the window, a no, the exit code of a program with administrator rights, and an account without them.

## 4. Slice: dry run

Files: `internal/commands/install_updates.go`, `install_updates_plan.go` (new) and tests; `cmd/endstate/main.go`; `capabilities.go`.

- [x] 4.1 Read `--from`, as rows and as an answer of `updates`. Test a missing file, broken JSON, no rows, one app twice, and `--only` with an unknown app. For each source, refuse a reference and an offered version with a quote or a dash in front, or with a space, which only a version of Winget can have. Read the file also as Windows PowerShell writes it.
- [x] 4.2 Decide each row with one function that the run uses too. A held app is one with `version` in the kept save. Test each `skipped` reason, `present`, the order, and `no_save`.
- [x] 4.3 Find the uninstall entry through `listed`, else through the `fingerprint` in the save, for `permission` and `open` alone. Test a missing `listed`, an entry with another version and one that is gone: each is `to_update`. Test `present`, `version_changed` and `not_installed` for Chocolatey.
- [x] 4.4 Say `permission` and `asks`. Test an entry of the computer, of the user and none, a Flatpak of the user and of the system, and a process that already has the rights.
- [x] 4.5 Say `open` from the module, else from the uninstall entry.
- [x] 4.6 Fail for a damaged and for a newer list of saves, also in the dry run. Test that the dry run takes no lock, starts no program that contacts a source, and writes nothing.
- [x] 4.7 Contracts: `cli-json-contract.md` (new command), `event-contract.md` (`install-updates`, `to_update`).

## 5. Slice: the run

Files: `install_updates.go`, `installer_running.go` and `restart_due.go` (new), `package_manager_lock.go`, `scan.go`, `internal/events/`, and `internal/driver`, so that `Update` reports the started process.

Everything that starts a program goes through one place that a test replaces. No test starts a package manager.

- [x] 5.1 Update app by app under the lock. Test a failure and a no in the middle, and that the others go on.
- [x] 5.2 Send the events of `answers.md`, with `waiting` for each ask. Test the order, and that each app ends once.
- [x] 5.3 Stop with `--stop-file`: before the first app and during one. Test a second run with the same file.
- [x] 5.4 Stop when nobody reads the output: close the pipe during an app, and test that the app ends, the answer is complete inside, and no other app starts. Test it on Linux with `SIGPIPE`, and in CI on Windows.
- [x] 5.5 Send `waiting` for a long installer once. Write `installer-running.json` when the program has started, or with the process of the run before it opens a permission window itself, and delete it when the program has ended. Wait for an installer that outlives its package manager, when the list of processes shows it. Test that the output of the installer does not end it, a window that nobody answers, and a program that the installer only opened. The ten minutes come from a variable that the test can set.
- [x] 5.6 Read that file in every command that takes the lock, before it and while it waits: `waiting` with the app, then `INSTALLER_RUNNING`. Test a killed run with a living installer, a process that is gone, a process ID that another program has now, a file that cannot be read, and a wait that passes the ten minutes. `scan` then uses the local look of 10.1, and a test shows that it starts no package manager. When 5 comes before 10, build that function in 5. `scan` also names a file whose run and installer are both gone in `interrupted`. Test it with a program that had started and with one that had not.
- [x] 5.7 Give `save.status` `no_save` until slice 9.
- [x] 5.8 Name the command in `capabilities`. Until then a run without `--dry-run` fails with `NOT_SUPPORTED`.
- [x] 5.9 Contracts: `event-contract.md` (`waiting`, `updating`, `updated`, `not_started`), `cli-json-contract.md` (also the wait without a limit, and `INSTALLER_RUNNING`), `gui-integration-contract.md`.
- [x] 5.10 Record a due restart before the next app, and answer `restartDue` in `scan`. Test a run without a save, a restart, an unknown start time and a damaged record. Contract: `cli-json-contract.md` (`scan`). An app in the record does not update again, also in a dry run, and a `failed` row with `reboot_required` does not go into it.
- [x] 5.11 Put the `message` for an app of Windows without `open` into its `to_update` row and event. Test a failure after which the app has the offered version: its text never claims the old one, and `canRetry` is `false`.
- [x] 5.12 Test generated sequences against a model of its own: random apps, sources and answers, a stop, a power off between any two steps, two runs at once, and the daily run during an update. After each, the save is whole, each sentence of the answer is true, and nothing was started for an app that the file does not name.
- [x] 5.13 Tell a missing permission, a closed installer and an unreadable version apart with a reason of their own, and say in `newVersionPresent` when the new version is there in a row that is not `updated`. Contracts and samples with it.

## 6. Slice: the store of saves

Files: `internal/saves/` (new package) and tests. Nothing else.

- [x] 6.1 The folder with its rights, `index.json`, adding a state, pointing back, and the limits of kept files. The package gets its folder from the caller.
- [x] 6.2 Stop the process at each step of a write, and test that the list shows the old or the whole new state. Test a failed write, a damaged list, files without a list, a file with another hash and a leftover file.
- [x] 6.3 Test two writers with the number of the list. Test the rights on Linux.
- [x] 6.4 Keep the blocked changes in the list. Test that they are not in a save.
- [x] 6.5 Undo goes to the entry that a save was built on, also after an earlier undo. An undone save takes no place in the limits. A list with a higher version is only read.
- [x] 6.6 Keep the file of one more save that the newest one names (`savedIn`), and let later saves take that over.
- [x] 6.7 Make 6.6 a list, for the newest save and the last three saves by hand.
- [x] 6.8 `Undo` for the newest change, and `GoBack` to a save by hand or to the save that was the newest before. Going back sets and lifts no block.
- [x] 6.9 Keep the entries that the last look with Winget saw. Files without a list are a damaged list, and a stop during the first save is none.
- [x] 6.10 Test generated sequences of saves, undos, failures and stops against a small model, with a seed in the message.
- [ ] 6.11 In CI on Windows: replace the list while somebody reads it, and delete a kept file that is open.
- [x] 6.12 Keep the last three saves that the person made by hand or went back to, in that order, and what they left out of the last one. Put the rules for "is it the same app" into `internal/keep`, for a save by hand and for a look: a new key, two versions of one program, an undone app, a left-out app after going back.
- [x] 6.13 Change the test of 6.10: the real rules, promises in the words of the person, new keys, two versions of one program, sequences of 400 steps, and `unanswered` with its date.

## 7. Slice: replace one app in a save

Files: `internal/bundle/replace_apps.go` (new) and tests. Nothing else.

- [x] 7.1 Change, add and complete entries in `apps`, and copy all else without unpacking. Test an unknown field, a gone app, a held app, `leftOut`, and equal bytes of every other entry of the archive.
- [x] 7.2 Test a save of each form: version 1 and 2, without settings, and from an older engine.
- [x] 7.3 Test that a stop leaves only a temporary file.

## 8. Slice: `saves keep`, `saves list`, `saves undo`

Files: `internal/commands/saves.go` and `saves_keep.go` (new), `capture_record.go`, `portable.go`, `capture_bundle.go`, `main.go`, `capabilities.go`.

- [x] 8.1 Take a finished file into the store with `saves keep --from`, on Windows and Linux, and read nothing else on the computer. Test the refused files, the same file twice and at another place, a file that is older than the last save by hand, a change after the capture, and a copy that fails. The file of the person stays as it is.
- [x] 8.2 `saves list` without a lock, and `saves undo` with it. Test an old `--id`, two undos, an undo of an update, `--to` with each kind of save, and its dry run, which names the apps and settings that change. Leave out a `savedIn` whose save is gone, and still name the settings.
- [x] 8.3 With a failed source, take its apps from the save before, and say so in `notChecked`. Write into the save which settings the capture could not read (`unreadSettings`). Test a failed source on each system, settings that could not be read, `savedIn` with an older save and without one, and a first save.
- [x] 8.4 Start over from a damaged list and from a missing one beside its files, and refuse to write a newer one.
- [x] 8.5 Carry `readSources` and `leftOut` of a failed source. Leave out an uninstall entry that is a carried app or a left-out one by the rules of 6.12, and name it in `notKept` when only the name says so or the person had left it out. Put the `key` of the uninstall entry into `leftOut`, so that a left-out app stays out while Winget fails (`profile-contract.md`). Test that no app comes in twice, also when only the community source of Winget or only the Store fails.
- [x] 8.6 `sequence_test.go` of the store runs the real rules of `internal/keep`, also for "look, then save later or never". Test for generated saves that a file kept by the command has exactly what these rules say.
- [x] 8.7 Write nothing to the saves when the file of the lock cannot be used, and say `lock_unavailable`.
- [x] 8.8 Test that the commands work with another `ENDSTATE_STATE_ROOT` and other XDG variables.
- [x] 8.9 Contracts: `cli-json-contract.md` (`saves`, error codes), `event-contract.md` (phase `saves`), `profile-contract.md`, `restore-safety-contract.md` (which copies exist).

## 9. Slice: the run writes the save, and `saves refresh` for apps

Files: `saves_refresh.go` (new), `install_updates.go`, `saves.go`.

- [x] 9.1 After a run, read the installed apps once and bring the recorded version of each well-read app up to date in `newest` and `compareWith`. Test a healed save, a source that fails, and an app that waits. Test also with an automatic save on top, and with a store that cannot be written.
- [x] 9.2 Compare the reading of `scan` with `newest`, and save new and moved apps. Test each reason of `notSaved` for apps, a failed source, an app that came from the uninstall list while Winget failed and that Winget now names, the same change on three days, and a save whose settings differ from the computer.
- [x] 9.3 `--by-hand` answers what `newest` holds already. Test an automatic save first and then the button, the button with a new change on top, and a second press. After each, `scan` with `compareWith` shows no answered change.
- [x] 9.4 Answer `computer_unknown` when the ID of the computer is lost. Remember the entries that a look with Winget saw and did not save. Test a new entry of the publisher of a left-out app that is gone (`may_be_left_out`).
- [x] 9.5 In `sequence_test.go` of the store, put the real look and the real run in the place of the small ones. This slice is not done before that.
- [x] 9.6 Block an undone change. Test each way to end the block.
- [x] 9.7 Contracts: `cli-json-contract.md` (`saves refresh`, and `inSave`, `alsoChanged` and `save` of `install-updates`), `gui-integration-contract.md`.
- [x] 9.8 Answer `inSave` for each row and `alsoChanged`. Test two sources of which one does not answer after the run, an app that the person left out, a package that the package manager updated along, an app that the run heals, and a save that cannot be written.

## 10. Slice: the local look, and the switch

Files: `saves_local_windows.go`, `saves_local.go` (new), `schedule.go`, `internal/schedule/`, `main.go`, `openspec/specs/scheduled-drift-check/spec.md` (purpose).

- [x] 10.1 Build the local look as a function beside `scan`, which starts `winget list` on Windows. Read the uninstall list and the records of Chocolatey. Test a changed key, two candidates, a new entry, one that the last look with Winget saw already, a runtime and a left-out app with a new key, and equal and different version texts. The look needs a rule of its own for the time in which nobody asks Winget: an entry of an app that Winget has belongs to that app, and another new entry waits as `needs_full_look`, also when no source failed.
- [x] 10.2 Prove that the look starts no program on Windows and only local programs on Linux, and that it works in a network namespace without a network.
- [x] 10.3 Add `schedule set`, and the new part of `schedule run` and `status`. Store the switch in the folder of the saves, with the state folder of the daily run. Ask the system for the registered command first, on Windows with `/XML`: an existing daily run stays, also a weekly one, an older program in its command is replaced, `off` reads `enabled` in its folder, and a missing one comes back when Manage opens. Leave the queue of uploads alone when the check is off. Test each row of the table in E of the design in both directions, an AppImage, an older app that calls `enable` and `disable`, another state folder, and an older engine that rewrites its config.
- [x] 10.4 Keep `enabled` `false` when only the switch registers the daily run. Test it on both registrars, with a stop between their steps, and that the inspection does not call this a fault.
- [x] 10.5 Test the real run of today with auto-push through its tests of now, unchanged.
- [x] 10.6 Change the purpose of the spec. Contracts: `cli-json-contract.md` (`schedule`), `gui-integration-contract.md`.

- [x] 10.7 Let a task on Windows count as the one of Endstate only by its content: one action, the arguments that the engine writes, and a program by its path. Test a foreign task with `on`, `off`, `enable`, `disable`, `status` and `saves refresh`, an option too many and too few, two actions, a damaged description, and a task of another account.
- [x] 10.8 Register the task of Windows from XML: on battery, after a missed time, never at once, and without a window that stays. Test the text of the XML and that the engine knows its own task again. Tell a timeout of `schedule status` from a missing daily run.
- [x] 10.9 After the review of the slices 5, 9 and 10: a sentence of its own for an installer that was closed after a yes, the file of the installer before its start, a second try for the list of saves, no COM on the thread that waits for `choco`, the files of a killed run, and `all` and `;` as names for Chocolatey.
- [x] 10.10 Tell the task of Endstate by its one action, its program and its options, and never by its folders. Start no program of a task, write no shown text back, and leave a task alone that is right. Test each form that a release wrote, lost letters, and foreign tasks with one part changed.
- [x] 10.11 Let a noted program and a noted state folder count only while they are there, and take over the settings of a root that is gone. Test each command with a program and a folder that are there, gone or away, on both schedulers, and in random orders of moves.

Known limits of 10.11, left open on purpose:

- A daily run whose program is outside the folder that a person moved makes the old folder again. Then `schedule enable` and `schedule disable` refuse until that folder is gone.
- `STATE_DIRECTORY_UNAVAILABLE` does not ask whether the engine may write. On Linux the mount folder of a drive often stays, and then the status says `registered: true` while the run fails. `schedule set --save-changes on` repairs it.
- With the check alone, a daily run whose program is gone still has `registered: true` in the status. `schedule enable` repairs it.
- A root that nobody may look into counts as gone, so `schedule disable` can take over its settings.

## 13. Screens (desktop repository, a change of its own)

- [ ] 13.1 Read the answers of `samples/`, and work without the new commands.
- [ ] 13.2 "Update N apps", the windows to come, the run, "Stop", the installer that does not end, "Ask again" and the results. "Newest version" for Flatpak. Before the start, show the `message` of each row that has one. Afterwards show `alsoChanged`, and say "Your save has the new version" only for an `updated` row with `inSave` `true` and without `rebootRequired`. Show `restartDue` and `interrupted` when Manage opens.
- [ ] 13.3 "Daily check" with one switch, and the same switch after a save by hand. "Settings are saved when you save by hand". After a save, name at once the apps and settings of `notChecked`. Call `saves keep --from` after each save by hand with the file that the person saved, also for one that goes only to Endstate Cloud, and never for a capture that only shows what is there. Say when the file is older than the newest save.
- [ ] 13.4 "Save them", the history, "Undo" and "Go back to this save". Say that undo changes the save and not the app.

## 14. Proof on real computers

- [ ] 14.1 Windows: a Winget app of the user, one of the computer, a Chocolatey package, a held one, an open one and a no. Compare with `winget list` and `choco list`.
- [ ] 14.2 Linux: a Flatpak of the user and of the system, and an open one.
- [ ] 14.3 Both: remove one app, update one from Manage and one by hand, save by hand once more and undo it, and leave the switch on for a day without a network. Set up the newest save on a second computer.
