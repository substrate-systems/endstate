# The answers

This page fixes the JSON that the engine and the desktop app both build against. The files in `samples/` show each answer in full. All fields are additive in schema 1.x. A client must accept an unknown `status` and `reason`, and show its general text for it.

The words for a source are those of `scan` and `updates`. `source` and `ref` together name an app.

## New fields of `updates[]`

Both are absent when Winget does not say them, and for other sources. A client hands them back with the row.

| Field | Meaning |
|-------|---------|
| `name` | The name of the app |
| `listed` | `id` and `version` of its entry in the uninstall list of Windows. `id` is `ARP\User\...` for an app of the user and `ARP\Machine\...` for one of the computer. With it, `install-updates` can say without Winget whether the app is open and whether Windows asks |

`Microsoft.AppInstaller` stays in `updates[]` with `neededByEndstate`, and `count` does not include it. `install-updates` never updates it.

## `install-updates`

```
endstate install-updates --from <file> [--only <source:ref[,...]>] [--dry-run] [--stop-file <file>] [--json] [--events jsonl]
```

| Option | Meaning |
|--------|---------|
| `--from` | A file with the updates that the person saw: `{"updates":[...]}` with the rows of `updates`, as they are. A whole answer of `updates` works too. Other fields are ignored. Required |
| `--only` | Only these rows of the file |
| `--dry-run` | Says what the run would do, and changes nothing |
| `--stop-file` | When this file exists, no further app starts. The client creates it to stop the run. An existing file stops the run before the first app |

A closed output is the same as `--stop-file`: when nobody reads the events any more, the run finishes its app, writes the save and ends. So an app that closes leaves no windows behind.

| Field | Type | Always | Meaning |
|-------|------|--------|---------|
| `dryRun` | boolean | yes | |
| `stopped` | boolean | yes | The run ended early, because of the file or a closed output |
| `permission.asks[]` | array | yes | The windows that the system opens to ask for permission, in their order. The client says before the start: "Windows usually asks once for each app". It names no upper limit: Winget can start an uninstaller and other packages that the app needs, and each of them can ask again. Empty when nothing asks |
| `asks[].number` | number | yes | From 1 |
| `asks[].certain` | boolean | yes | `false`: the window can also stay away. `true` only for Chocolatey, whose window Endstate opens itself |
| `asks[].apps[]` | array | yes | `source` and `ref` of each app that this window covers. In the first version always one |
| `asks[].answer` | string | live run | `given`, `refused`, `not_asked` or `unknown`. `refused` says that no yes was given: Windows also closes its window by itself |
| `summary` | object | yes | `total`, `toUpdate`, `updated`, `present`, `skipped`, `failed`, `notStarted`. The last six add up to `total` |
| `apps[]` | array | yes | One row for each app of the file and `--only`, in the order of the run |
| `alsoChanged[]` | array | live run with a save | Each other app whose recorded version this run brought up to date, with `source`, `ref`, `name`, `from` and `to`. A package manager can update apps that belong to one of the file, and Endstate does not forbid that. `from` is the version in `compareWith`, or in the newest save when only that one has the app. An app that an earlier run could not save, or that updated itself, is here too. One that waits with `held`, `undone` or `may_be_left_out` is not here: `scan` shows it. Empty when there is none. The client shows them |
| `save` | object | see below | `status`, and `id` when it is `saved`. A dry run has it only when there is no save: a held app of an older save is then not known |

| Field of `apps[]` | Always | Meaning |
|-------------------|--------|---------|
| `source`, `ref`, `version`, `available` | as in the file | |
| `name` | no | The name, when it is known without a request to the internet |
| `newest` | no | `true` for Flatpak: the run takes the newest version of the source, which can be newer than `available`. The client writes "newest version" |
| `installedVersion` | no | The version that the engine saw after the run. Absent in a dry run |
| `status` | yes | See below |
| `reason` | no | A stable word |
| `message` | no | A text for the person, written by the engine. It never holds text of a package manager, and names no version that the engine did not see. On Windows, a `to_update` row without `open` always has one: "Endstate cannot tell whether Example Mixer is open. Save your work and close it first." The client shows it before the start, because some installers close an open app |
| `permission` | yes | `needed`, `not_needed` or `unknown` |
| `ask` | no | The number of the window that covers the app |
| `open` | no | Whether the app is open now. Absent when the engine does not know its program. Then `message` says so before the start |
| `rebootRequired` | no | `true`: the new version works after a restart of the computer. Until then `installedVersion` can still be the old one |
| `newVersionPresent` | no | `true`: the row is not `updated`, and a new version is there now all the same, whatever the reason is. It can be another one than `available` |
| `inSave` | no | In a run with a save: `true` when the newest save has this app with `installedVersion`, `false` when it has another version or lacks the app. Absent when the version of now is not known, and in a dry run. A client says "Your save has the new version" only for an `updated` row with `true` and without `rebootRequired` |
| `canRetry` | yes | `true`: the same command can work for this app later |

| `status` | `reason` | When |
|----------|----------|------|
| `to_update` | | Dry run: a run would update it |
| `updated` | | The package manager ended well, and the app was seen afterwards |
| `present` | `already_current` | The offered version is installed already. For Winget only in a run |
| `skipped` | `held_in_save` | The person holds this app on a version in the save |
| | `held_by_package_manager` | A pin, or a Flatpak mask |
| | `app_open` | Windows: the app is open |
| | `cancelled_by_user` | A permission was asked for and not given: the person said no or closed the window, or the system closed it by itself. The engine cannot tell these apart. Only for the window of Endstate for Chocolatey, and when Winget itself asked and started no installer. `message` says "Windows did not get your yes. The app stays on version 3.1.", and on Linux "Endstate did not get your yes." A client never writes that the person said no |
| | `closed_or_not_allowed` | A Winget app with `needed` or `unknown`: its installer ends with the same code when somebody closes it and when permission is not given. `message` says "Example Notes was not updated: its installer was closed, or permission was not given. The app is still on version 2.5." |
| | `installer_closed` | The installer was closed or stopped, after it had its permission or without needing one. `message` says "Example Notes was not updated: its installer was closed or stopped. The app is still on version 2.5." |
| | `version_changed` | The installed version is neither the old nor the offered one. Look for updates again. Never for Flatpak, and for Winget only in a run |
| | `not_installed` | The app is gone. For Winget only in a run |
| | `endstate_itself` | |
| | `package_manager_itself` | App Installer, which brings Winget |
| | `not_supported` | The source cannot update apps through Endstate, for example `nix`, `msstore` or `brew` |
| | `new_version_unknown` | The file names no offered version, so nobody can say what the update would install. Never for Flatpak |
| `failed` | `not_offered` | The source no longer has the offered version |
| | `unreachable` | No answer of the source, for example without internet |
| | `needs_administrator` | The account may not do this |
| | `blocked_by_policy` | A rule of the organisation forbids it |
| | `disk_full` | |
| | `installer_busy` | The installer ended, because Windows was busy with another installation |
| | `reboot_required` | The computer must restart first, also in a dry run: an earlier update of this app waits for the restart (`restartDue`), and a second one could mix two versions. Its package manager starts no update. An app that already has the offered version is `present` instead; for a Winget app only a run knows that. Winget can ask for a restart as well. `canRetry` is `true`. `message` says "Example Notes waits for a restart. Choose Restart in Windows; switching off and on is not enough." When the start time of the computer cannot be read, the update goes on |
| | `not_available` | The package manager is not there |
| | `version_unchanged` | The package manager ended well, and the app still has its old version |
| | `update_by_hand` | The package manager cannot remove the old version by itself, and not because a yes was missing. "Example Paint has to be updated by hand." A new try ends in the same way, so `canRetry` is `false` |
| | `version_not_read` | Endstate could not read which version is installed, so it started nothing |
| | `update_failed` | Any other failure |
| `not_started` | `stopped` | The run was stopped before this app |

A `failed` row can have the offered version as its `installedVersion`: the installer reported an error and did its work all the same. Then `newVersionPresent` is `true`, `message` says that the new version is there, and `canRetry` is `false`.

| `save.status` | Meaning |
|---------------|---------|
| `saved` | The new versions are in the save `id`: the version of now of every app of the save that the engine could read after the run, not only of the updated ones. So it also heals an earlier save that failed, and `alsoChanged` names that app. An app whose change waits with `held`, `undone` or `may_be_left_out` keeps its recorded version, unless this run updated it. No app is added or removed, and no settings and no choices change. `scan` with `compareWith` then shows no other version for these apps. An app of a source that did not answer after the run is not there: its row has `inSave` `false` |
| `nothing_to_save` | No app of the save has another version than before, for example because the person had left the updated app out |
| `no_save` | There is no save on this computer yet |
| `failed` | `reason` is `write_failed`, `lock_unavailable` when the file of the lock cannot be used, `saves_damaged`, `saves_newer`, or `computer_unknown` as in `saves refresh`. The apps are updated, and the old save is whole |

**Exit code:** 0 when the run ended, also with failed apps, a no, or a stop. 1 with `error` when it could not begin: `PLAN_NOT_FOUND` for a missing file, `PLAN_PARSE_ERROR` for a file without usable rows or with one app twice, and `MANIFEST_VALIDATION_ERROR` for an unknown option or an app in `--only` that the file does not name. A `ref` or an offered version that no package manager writes is `PLAN_PARSE_ERROR`, for every source: one with a quote, a dash in front or, for Chocolatey, a slash in front, or a `ref` with a space, and for Chocolatey the ref `all` or one with a `;`. Only a version of Winget can have a space. `MANIFEST_PARSE_ERROR` for a damaged list of saves, and `SCHEMA_INCOMPATIBLE` for one of a newer engine, with the advice to update Endstate: the apps that the person holds are then not known, or the save cannot be written. `INSTALLER_RUNNING` for an installer that does not end, see below. A dry run fails with the same errors.

## Events of `install-updates`

`phase` is `install-updates`, also in a dry run. The `item` event has the known fields: `id` is the `ref` and `driver` the source. Its `status` is a word of the table above, or `updating`. It has the `message` of the row, also with `to_update`. With `updated` it carries `rebootRequired` as the row does: `true`, or absent. The last event is `summary`: `success` counts `to_update`, `updated` and `present`. `skipped` also counts `not_started`. As in every command today, the `runId` of the events is another one than that of the answer.

The `waiting` event gets two more meanings:

```json
{ "event": "waiting", "for": "permission", "ask": 1, "items": [{ "id": "Example.Paint", "driver": "winget" }] }
{ "event": "waiting", "for": "installer", "since": "2031-05-04T13:00:04Z", "items": [{ "id": "Example.Paint", "driver": "winget" }] }
```

**`permission`** comes directly before the work that can open window `ask`. The window can come later, often after a download, and with `certain` `false` not at all. The run goes on after the answer.

**`installer`** comes once for an app whose installer has run for ten minutes. `since` is when it started, or when Endstate opened the permission window for it. The run waits as long as it takes, because a large app can take long. A client can say: "Example Paint is still being updated, since 13:00. A large app can take long. If Windows asks for permission or an installer shows a window, answer it there." For Flatpak, the last sentence is absent, because it has no such window. Only when nothing has changed for hours is a restart of the computer the last way out.

## A restart that is due

A restart can still be due after the client was closed. `scan` says it, with or without `--manifest`:

```json
"restartDue": [{ "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "since": "2031-05-04T15:00:03Z" }]
```

| Field | Always | Meaning |
|-------|--------|---------|
| `restartDue[]` | see below | The apps that `install-updates` updated and whose new version asked for a restart after the computer last started. A `failed` row with `reboot_required` is not here: nothing was installed. Empty when none is due. A recorded time that lies in the future does not count. Until the restart, `install-updates` starts no other update of these apps |
| `source`, `ref` | yes | The app, as in the row of the update |
| `name` | no | The name to show |
| `since` | yes | When the update ended, ISO 8601 in UTC |
| `reason` | no | `start_time_unknown`: the start time of the computer cannot be read, so the restart can have happened already. The client says "A restart may still be needed" and does not hide the row |

`restartDue` is absent from an older engine, and when the engine cannot read its own record. Then the client says nothing about a restart. It knows only the updates of Endstate, not a restart that Windows itself or another program wants.

## An update that was cut off

The computer can switch off, or somebody can end the run, while an app updates. `scan` names that app, with or without `--manifest`:

```json
"interrupted": { "source": "winget", "ref": "Example.Paint", "name": "Example Paint", "since": "2031-05-04T13:00:04Z" }
```

`source`, `ref` and `since` are always there, and `name` when it is known. `since` is when the update started. The field is absent when no update was cut off, while the installer still runs, and from the start of the next update on. Nobody saw how the update ended. A client can say: "The update of Example Paint was interrupted. Check that it works, and look for updates again." It can hide the line after the person closed it: `source`, `ref` and `since` name the one that was hidden.

## An installer that does not end

While an installer of `install-updates` runs, the other commands that need the package managers or change the saves wait, as today. Their `waiting` event then also has `since` and `items`:

```json
{ "event": "waiting", "for": "package-managers", "since": "2031-05-04T13:00:04Z", "items": [{ "id": "Example.Paint", "driver": "winget" }] }
```

This also holds while the permission window that Endstate opens for a Chocolatey package waits for an answer, and for an installer that still works after its package manager ended, when Windows shows that it belongs to it. When the installer is ten minutes old and still there, they wait no longer. They fail with `INSTALLER_RUNNING` and have started nothing, also when the run of the installer was killed. `detail` has `source`, `ref`, `name` when it is known, and `since`. A command that starts later fails at once. `scan` and `saves list` still work: in `scan` on Windows, `winget`, `msstore` and `chocolatey` are then `failed` with the reason `installer_running`. A new version that no run could save is `moved` in the next `scan`, and an automatic save takes it like any other.

## `saves`

```
endstate saves keep --from <file> [--json] [--events jsonl]
endstate saves list [--json]
endstate saves refresh [--local-only] [--by-hand] [--json] [--events jsonl]
endstate saves undo --id <id> [--to <id>] [--dry-run] [--json] [--events jsonl]
```

`refresh` puts new apps and other versions into the save. It never saves settings: only a save by hand does. Without `--by-hand` it is an automatic save, and does nothing while the switch is off. With `--by-hand` it is the button `Save them`: it saves what changed, and it answers that and everything in `unanswered`. With `--local-only` it starts no Winget and no request to the internet. `keep`, `refresh` and `undo` send only `phase` (`saves`) and `waiting`, and only when they wait.

**`saves list`**

| Field | Always | Meaning |
|-------|--------|---------|
| `newest` | with a save | `id`, `file` and `madeAt` of the save that holds everything. Set up opens this one |
| `compareWith` | with a save | `file` and `answeredAt`: the last state that the person made or answered. The file for `scan --manifest` |
| `unanswered[]` | yes | The changes that are in `newest` and not in `compareWith` |
| `lastLook` | after a look | The last `refresh`, as below, without `save` |
| `settings` | yes | `by_hand`: "Settings are saved when you save by hand." A later engine can have another word |
| `history[]` | yes | The saves, the newest first |

| Field of `history[]` | Meaning |
|----------------------|---------|
| `id` | Stable |
| `kind` | `by_hand`, `update` (from `install-updates`), `answer` (from `refresh --by-hand`) or `automatic` |
| `madeAt` | ISO 8601 in UTC |
| `apps` | The number of apps in the save |
| `basedOn` | The `id` of the save that this one was built on. Absent for the first one |
| `changes[]` | What this save changed. Empty for `by_hand`, and for an `answer` to changes that were saved already |
| `answers[]` | Only for `answer`: the changes that the person accepted with it |
| `notChecked` | Only when something could not be read for a save by hand. See `saves keep` |
| `current` | `true` for the save in `newest` |
| `canUndo` | `true` for the save in `newest` when it was not made by hand and Endstate still has the one in `basedOn` |
| `canGoBack` | `true` for each save that `saves undo --to` takes: a save by hand that Endstate still has, and the one that was the newest before the person last went back. Never for the save in `newest`. A save that the person went back to keeps it, like one that they made by hand |
| `undoneAt` | When the person undid it, or went back from it |
| `places[]` | `place`, `at`, and `file` when it has a path. `this_computer` is the copy of the engine, and is absent when that copy is no longer kept. `file` is the file that the person made; the engine does not check whether it is still there |

| Field of a change | Meaning |
|-------------------|---------|
| `source`, `ref`, `name` | The app |
| `change` | `new` or `moved`. In `notSaved` also `gone` and `not_checked`, and in `saves undo` also `gone`, `left_out`, `held` and `not_held` |
| `from`, `to` | The versions. Absent when not known. A `moved` without both has the same version, and its source or its entry in the uninstall list is another one, for example Winget and no longer the uninstall list |
| `key`, `publisher`, `title` | Of its entry in the uninstall list of Windows, `title` without the version. Not for the screen |

**`saves refresh`**

| Field | Meaning |
|-------|---------|
| `at`, `localOnly` | When, and whether it read only local lists |
| `status` | `saved`, `unchanged`, `switched_off`, `no_save` or `computer_unknown`. The last one says that the ID of this computer is lost or another one than in the save. Nothing could be compared, and a save by hand helps. With `--by-hand` it is `saved` also when the save held every change already: they are answered now |
| `save` | The new entry, as in `history[]`. Only with `saved` |
| `notSaved[]` | Changes that wait: a change with `reason` and `since` |
| `sources[]` | As in `scan`. The apps of a failed source stay in the save as they were |

| `notSaved[].reason` | Meaning |
|---------------------|---------|
| `gone` | The app is no longer on the computer. It stays in the save |
| `held` | The person holds the app on a version |
| `undone` | The person undid a change of this app |
| `needs_full_look` | An entry that came into the uninstall list of Windows after the last look with Winget, in a look with `--local-only` or while Winget or Chocolatey does not answer. Only a look with Winget can say what it is. It can also be a runtime or an app that the person left out, so a client shows the number and no names |
| `may_be_left_out` | It can be an app that the person left out, so only they can decide. Three cases: a new entry with the publisher, the key or nearly the name of a left-out app that is gone. An app that they left out of their last save by hand, before they went back to a save that does not have it. An app that this save leaves out and that was in their last save by hand, before they went back |
| `uncertain_match` | More than one entry fits an app of the save, or the other way round. The change is `not_checked`. `Save them` leaves it waiting, and a save by hand decides |

**`saves undo`** changes the save, and nothing on the computer. `--id` is always the newest save that the person saw. With another one, the command fails with `SAVE_NOT_NEWEST`.

- **Without `--to`** it takes back the newest change, for a save that nobody made by hand (`canUndo`). The save in `basedOn` is the newest again, and the change waits with `undone`. Where `canUndo` is `false`, the error is also `SAVE_NOT_NEWEST`. For a save by hand it says: "The newest save is one that you made. Choose an older save to go back to."
- **With `--to`** it goes back to a save with `canGoBack`, which the person chose by its date. This is the way to undo a save by hand, for example with broken settings. It blocks no app: the next look saves the versions that this computer has now, and names each app that the person has to decide about. A change that already waited goes on waiting. For any other save the error is `SAVE_NOT_KEPT`.

| Field | Meaning |
|-------|---------|
| `dryRun` | With `--dry-run` nothing is written. The client shows `changes` and `settings` before the person confirms |
| `undone` | The save that was the newest |
| `newest` | The save that is the newest then |
| `changes[]` | What becomes another in the save: a change with `gone` for an app that this save does not have, `left_out` for one that the person had left out of it, `new` for one that comes back, `moved` for another version, and `held` or `not_held` for an app that gets or loses its hold. An app can have two rows |
| `settings[]` | `module` and `name` of the settings that become others, leave or come back |

**Errors of `saves`:** `SAVE_NOT_NEWEST`, `SAVE_NOT_KEPT` and `INSTALLER_RUNNING` (new), `MANIFEST_WRITE_FAILED` when a save cannot be written, with `detail.reason` `write_failed` or `lock_unavailable`, `MANIFEST_PARSE_ERROR` when the list of saves or a kept save is damaged, or the list is missing beside its files, and `SCHEMA_INCOMPATIBLE` when a newer engine wrote it, with the advice to update Endstate: `saves list` still works then, and nothing can be changed. A failed command leaves every save as it was.

## `saves keep`

`saves keep --from <file>` takes a finished save file into the kept saves, after the person saved it. Only on Windows and Linux. All that it needs is in the file, and it starts no package manager. Of the computer it only reads the uninstall list of Windows, to remember the runtimes and other entries that the capture did not save. So a client captures into a file of its own to show what it found, and calls this only after the person pressed Save, with the path of the file of the person.

- The time of the save is the time of the capture. A change that came after that stays open.
- The same file twice gives one save. After a move, the history has the new path.
- A file with `--only` or `--exclude` is taken. The apps that it leaves out stay out.
- `MANIFEST_NOT_FOUND`: there is no such file. `MANIFEST_PARSE_ERROR`: it is damaged or no save. `MANIFEST_VALIDATION_ERROR`: it is of another computer, or it does not say of which one, as a file with `--share`, `--portable` or `--sanitize`, or of an older engine. The file of the person is untouched in every case.

| Field | Meaning |
|-------|---------|
| `kept.status` | `saved`. A file that could not be kept is an error, as above |
| `kept.newest` | `false` when the person already has a save by hand that was made later. This file is then only in the history, and the newest save stays. The client says so |
| `kept.id` | The entry of the history |
| `kept.notChecked` | Only when something could not be read. The same object is in the history |
| `kept.startedOver` | `true` when the list of saves was damaged, or missing beside its files. The old list and the files were moved into a folder beside the new list. None was deleted |

| Field of `notChecked` | Meaning |
|-----------------------|---------|
| `sources[]` | `source` of each source that failed. The file does not say why. On Linux, a source of which no save has an app is not named |
| `apps[]` | `source`, `ref`, `name` and `version` of the apps of these sources, and of those of `unreadApps` in the file, also when no source failed. They come from the save before and are in the new one. An app of theirs that the person left out stays left out |
| `notKept[]` | `source`, `ref` and `name` of the entries that the file of the person has and the new save does not. Each one is, surely or probably, an app of `apps[]` or one that the person left out before, under the name that the uninstall list gives it |
| `settings[]` | `module` and `name` of the settings that an earlier save had and this one could not read, or only in part. What is missing is **not** in the new save. `savedIn` is the `id` of the kept save with these settings that the person made or went back to last, else of the newest one that has them. It is absent when none has them any more. The settings are then still named |

With `settings[]`, the client says at once: "The settings of these apps could not be read. Your save before this one still has them." The second sentence needs `savedIn`.

## `schedule`

```
endstate schedule set --save-changes on|off [--json]
```

| Field | Where | Meaning |
|-------|-------|---------|
| `saveChanges` | the answer, and `schedule status` | The switch. Absent in the status until somebody has chosen |
| `daily.registered` | the same | Whether the system has a daily run of Endstate, also one with another state folder. On Windows, when it starts next is not known. Absent with the reason `NOT_KNOWN` |
| `daily.interval` | the same | `daily` or `weekly`. Absent without a daily run |
| `daily.reason`, `daily.remedy` | the same | Why not, as in `features.schedule.registration`. Absent when nobody wants a daily run |
| `save` | `schedule run`, and `lastRun` in the status | `status` as in `saves refresh`, or `failed` with `reason`, and `id`. `reason` is `write_failed`, `lock_unavailable`, `saves_damaged`, `saves_newer`, or `apps_not_read` |

Beside the reasons of the registration, `daily.reason` can be `NOT_REGISTERED`, `NOT_STARTED` when somebody turned the daily run off beside Endstate, `OLDER_PROGRAM` when it starts an engine without the switch, `OWNERSHIP_CONFLICT` when a task with this name is not the one of Endstate, `OTHER_ACCOUNT` when it belongs to another account, or `NOT_KNOWN` when the system did not answer in time. When the daily run has the state folder of another client and the check here is off, `lastRun` and `registration` are those of that run.

`enabled` and `autoPush` in the status stay what they are: the daily check, and its upload. `schedule set` never turns them on. `schedule disable` turns off only them, and the daily run goes on while the switch is on. `verify` is absent when the run did not start the check.

## What an older engine does

It answers an unknown command with plain text and the exit code 1, not with JSON. So a client asks `capabilities` first:

| Look for | Then |
|----------|------|
| `commands.install-updates` | The button `Update N apps` |
| `commands.saves` | `saves keep` after each save by hand, the history, `Undo` and `Save them`. Not on macOS |
| `--save-changes` in `commands.schedule.flags` | The switch "Save what changed" |
