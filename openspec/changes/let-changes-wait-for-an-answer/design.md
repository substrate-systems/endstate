## Context

What the code does today:

- `runScheduleRun` starts an automatic save only for `verify.summary.fail > 0`. `runScheduleAutoPush` makes that save the baseline and puts it into the queue for the cloud.
- When Flatpak cannot list its apps, `verify` reports each of them as missing. `capture` only warns and saves without them.
- `resolveScheduledBackupID` uses the configured backup, or the only one that exists. It never creates one. `resolveBackupID` takes the first of the list when a push by hand names none.

What the Endstate Cloud service does, read from its code and not tried on the running service:

- An account can have any number of backups, and names need not be unique. The list has the last changed one first.
- After a commit, **six** versions of the same backup stay: the new one and five others. The contract says five.
- The storage limit counts all backups of an account together, and also a version on its way.
- Creating a backup is a request of its own, before the first version. Two requests make two backups.

## Decisions

### 1. The engine keeps its own copy of the last save by hand

The person can move, change or delete their file. So the daily check compares with a copy.

- **The first copy** needs a save by hand on this computer: it has the `computerId` of this computer and is not marked as automatic. A save from an older engine has no ID. It counts when it names this computer.
- **Before the first copy**, today's daily backup goes on as it is. `schedule status` says `as_before`. A set up registers nothing, and a save from another computer is no first copy. So neither starts an automatic save.
- **After that**, each registered file with another content replaces the copy, whatever it is. The engine looks at `schedule enable` and at the start of each run. A missing file changes nothing.
- **Never an automatic save.** `schedule enable` refuses one with `MANIFEST_VALIDATION_ERROR`. After an older engine ran in between, its own capture is registered. Then the next run registers the copy again.
- **Only a file that stands alone** can be the copy. A manifest that needs a folder beside it fails with the same error, at `schedule enable` and in a run. The message says to save to one file.
- **At the upgrade**, the registered file can already be an automatic capture. The app registers the file in its setting `scheduleManifestPath` once. An older app does this only at the next save to a file.
- **A copy without the ID of this computer** cannot show new apps and versions. `schedule status` says `needsSave` until the next save by hand.

### 2. One rule for a new automatic save

The newest automatic save has a **set of differences**. It has one entry for each app, whatever found it: gone, new, moved, missing or another version than the held one. It also has one for each setting that differs, with a hash of its present content. So a setting that changes a second time is another set.

**The rule:** a run saves when the set of today is not the set of the newest automatic save against this copy. When there is none, it saves when the set is not empty, or when the copy itself never went up.

| Case | What the rule does |
|------|--------------------|
| The same change on many days | One save |
| Everything is back as it was | One more save, with an empty set: the change back is a change too |
| Saved by hand, and that save went up | No save |
| Saved by hand, but only to this computer | One save, also without a difference. The daily backup must not depend on the switch for saves by hand |
| Saved by hand, something still differs | One save, and the change waits |

- `backup push` stores the hash of what went up, so the engine knows whether the copy did.
- An entry that could not be checked today stays in the set. Not seen is not the same as gone.
- **A source that fails today** stops the rule: no save, and the set stays. The same holds when it fails only during the capture. A source that is not installed, or that the engine skips by its own rule, did not fail. Otherwise one removed package manager would stop all automatic saves.
- An automatic save is a full capture without the apps in `leftOut` of the copy. **It can lack an app that is gone,** and its settings. The copy still has both. Settings that the person left out are not recorded, so it can hold them, as today.
- The save itself says how many changes were open. So another computer can say "3 changes not answered".

### 3. What answers a change

- `unanswered` in `schedule status` is the set of the newest automatic save, while that save was made against the present copy.
- A save by hand is another copy. So nothing is open at once, and the next run compares again. An automatic upload that has not started is dropped, because an older state would land on top of the list. One that has started ends in the automatic backup.

### 4. Automatic saves have a backup of their own

The other way was one version in the person's backup that the engine replaces. When that goes wrong, a save of the person is lost. Here only an automatic one can be.

- **Name:** `<name of the computer> (automatic saves)`. The engine stores the ID, so a person can rename it.
- **Creating it:** the first automatic upload does it, directly before the upload. When the answer is lost, the next run creates another one, and one empty backup can stay. An older app then selects it in its restore window and shows "No versions for this backup".
- **`--backup-id`** names the backup of the person. The daily backup uses it only `as_before`.
- **A push by hand** never goes there. With its ID, the push fails with `BACKUP_IS_AUTOMATIC`, and the remediation names the backup of the person. An automatic backup is known by its stored ID or by the end of its name.
- **Room for the person:** a full set of saves by hand is seven: six that stay, and one on its way. An automatic save goes up only when the backup of the person can still grow to seven of its newest size. Otherwise the outcome is `no_room`, and the next run tries again.
- **What the room costs:** the limit is 1 GiB. When all saves have more than 128 MiB, no automatic one goes up, and the status says so each day.

### 5. Each day ends with a current backup or a message

With automatic backup on and a copy:

| The day | New backup | What `schedule status` says |
|---------|------------|-----------------------------|
| Nothing changed since the last upload | not needed | `skipped` |
| Something changed | yes | `pushed`, and `unanswered` |
| Something changed, and the upload fails | on this computer | `auth_required`, `subscription_required`, `offline`, `upload_uncertain`, `no_room` or `error`, beside `unanswered` |
| An earlier upload still waits | tried again | the same outcomes |
| A source or the capture fails | none; waiting uploads still go up | the run is `failed` with `CAPTURE_FAILED`, and the message names the source |
| The registered file cannot be the copy | none | the run is `failed` with `MANIFEST_VALIDATION_ERROR` |
| The run was cut off | none | `running` |
| The computer was off, or a setup blocked the run | none | the date of the last run. The app shows it when it is older than the interval |
| The copy has no ID of this computer | for gone apps and settings | `needsSave` |
| A change that the check cannot see, such as a version that nobody reports | none | nothing here. `scan` says "not checked" for that app |

`as_before`, the outcomes are those of today.

**The upload is a fact of its own.** `pendingUpload` gives its outcome also while changes are open. The app of today looks at the changes first, and hides an expired sign-in behind them. The new app must show both.

**An older app with this engine:**

- A failed source shows, because that app looks at `failed` before the changes. So the engine uses this value and needs no new field.
- An expired sign-in and `no_room` stay behind the count of missing apps and changed settings, until a save by hand. No value of today says this truthfully before the count. `setup_required` comes first, but tells the person to make a first save.

### 6. Where it is stored

| Place | Holds |
|-------|-------|
| `schedule/config.json` | The registration, as today |
| `schedule/automatic.json` | The copy and whether it went up, the last five automatic saves, the set of the newest, and the ID of the automatic backup |
| `schedule/by-hand/` | The file of the copy |
| `schedule/automatic/` | The files of the automatic saves |

Each automatic save has its date and the state of its upload. When a sixth comes, the oldest goes. One with a started upload stays until that has ended. Only the user can read these files. An older engine does not touch them.

**The folder of the automatic saves is an open question:** this one, or `Documents/Endstate`, where the person sees them. It is one constant, and `schedule status` gives full paths. The copy and `automatic.json` stay in the folder of the engine in both cases, because the comparison depends on them.

If the person can delete or change these files:

- **Deleted:** the engine lists the save no more. When its upload still waited, the next run saves again.
- **Changed:** the content no longer has its stored hash. The engine does not upload it, never deletes it, and no longer counts it as one of the five.
- **`unanswered`** keeps its number, because the set is in `automatic.json`. Its `artifact` is absent when the file is gone.
- **Names:** a file name needs the date, because a person reads it.
- **Reach:** a sync service or a network drive can hold `Documents`. Then a save with settings leaves the computer without automatic backup. The person must be told, and the file can be absent or slow to open.
- **Access:** the folder can be readable for others. The engine sets the rights on each file.

## New fields

All examples are invented. The first five are in `schedule status`, and absent when automatic backup is off.

| Field | Meaning | Example |
|-------|---------|---------|
| `dailyBackup` | How the daily backup works: `own_backup` or `as_before`. | `"own_backup"` |
| `baselineFile` | The engine's copy of the last save by hand, for `scan --manifest`. | `"schedule/by-hand/5f1c.endstate"` (shortened) |
| `needsSave` | New apps and versions are compared only after the next save by hand. | `true` |
| `unanswered` | The number of open changes, and the automatic save that holds them. | `{"differences":3,"artifact":"schedule/automatic/9ab7.endstate","madeAt":"2031-05-04T09:00:00Z"}` (shortened) |
| `automaticBackupId` | The backup in the cloud that holds the automatic saves. | `"b-5f1c"` |
| `automatic` in a save | It marks an automatic save, and says how many changes were open. | `{"unanswered":3}` |

`autoBackup.outcome` has one more word, `no_room`. The new error is `BACKUP_IS_AUTOMATIC`.

## What later changes need

| Later rule | What is stored for it now |
|------------|---------------------------|
| The screen names each place that has the changes, with its date | The date of each automatic save, and when its upload ended |
| An answer or an update renews the baseline for one app only | A copy that belongs to the engine, and a set with one entry for each app |
| Missing, empty or unreadable settings do not replace saved ones | The hash of each setting in the set, and the saved ones in the copy |
| A change that was undone is not saved again by itself | The set of the newest automatic save |
| Gone and held apps stay in an automatic save as they were | The copy still has the app and its settings |
| Automatic saves are on from the start, also without a cloud | Nothing here depends on an upload |
| A daily run without Winget and without a network, for apps in the copy | `fingerprint` of each app: the key, publisher and version of its uninstall entry. The run compares these with the uninstall list, never with the version of Winget. An app without an entry, such as many Store apps, is then not checked |
| The same run, for a new app | The uninstall key in the set. Until Winget runs, only the name, key and version are known, and no package. The key keeps it one entry when the package arrives |

This change keeps today's reading, with Winget.

## What happens to

| Person | What happens |
|--------|--------------|
| First time, or set up a new or second computer | No automatic save until they save there by hand. Each computer has its own automatic backup. |
| Wrote the manifest themselves | The daily backup goes on `as_before`. After a first save by hand, a manifest that they register becomes the copy. |
| Offline for a week | At most five automatic saves wait. The first run with a connection uploads them, oldest first. |
| Removed a whole package manager | Its apps are "not checked". Other changes still start a save, which lacks these apps. |
| Goes back to an older engine | It behaves as before. When no backup was named, it asks for one, because two exist now. After the next upgrade the copy is still there. |

## Risks / Trade-offs

- **An app or a setting that changes each day** makes one save each day. The good settings of last week can then be only in the save by hand.
- **Several computers share the storage limit.** The rule keeps room for the saves of this computer only.
- **A renamed automatic backup** has no mark for another computer. A push by hand there could go to it.

## Facts to confirm before the slice that needs them

- On the running service, with an account for tests: two backups keep their versions apart, six stay after a commit, and the limit is shared.
- Whether a self-hosted service has the same rules. The contract must say what the engine expects.
