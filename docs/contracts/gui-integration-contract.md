# Endstate GUI Integration Contract

This document serves as the **contract-level source of truth** for the integration between Endstate CLI and Endstate GUI.

## Overview

Endstate GUI is a thin presentation layer that consumes Endstate CLI via JSON output. This document defines the rules, versioning, and execution model that both projects must follow.

---

## Core Principles

### 1. Thin GUI

Endstate GUI **must not** contain:
- Business logic
- Provisioning logic
- Assumptions about internal Endstate implementation
- Direct file system operations for provisioning
- Package manager interactions

Endstate GUI **only**:
- Invokes CLI commands
- Parses JSON output
- Presents results to users
- Manages user preferences and UI state

### 2. CLI as Source of Truth

All provisioning operations are executed by CLI invocation. The GUI is purely a presentation layer that:
- Calls CLI commands with appropriate flags
- Parses structured JSON responses
- Displays results and progress to users

### 3. Explicit Versioning

Both CLI version and JSON schema version are explicit and machine-readable:
- `cliVersion`: Follows Semantic Versioning (MAJOR.MINOR.PATCH)
- `schemaVersion`: JSON schema version (MAJOR.MINOR)

---

## JSON Schema Contract v1.0

### Standard Envelope

Every `--json` output includes this envelope:

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "apply",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": { ... },
  "error": null
}
```

### Required Envelope Fields

| Field | Type | Description |
|-------|------|-------------|
| `schemaVersion` | string | JSON schema version |
| `cliVersion` | string | CLI version (semver) |
| `command` | string | Command that produced output |
| `runId` | string | Unique run ID, `<command>-YYYYMMDD-HHMMSS-mmm-<8 hex digits>-<host>` in UTC |
| `timestampUtc` | string | ISO 8601 UTC timestamp |
| `success` | boolean | Whether command succeeded |
| `data` | object | Command-specific result |
| `error` | object\|null | Error object if failed |

### Error Object

```json
{
  "code": "MANIFEST_NOT_FOUND",
  "message": "The specified manifest file does not exist.",
  "detail": { "path": "C:\\manifests\\missing.jsonc" },
  "remediation": "Check the file path and ensure the manifest exists.",
  "docsKey": "errors/manifest-not-found"
}
```

---

## Versioning Rules

### Semantic Versioning (CLI)

Endstate CLI follows [Semantic Versioning](https://semver.org/):

- **MAJOR:** Breaking changes (including JSON schema breaking changes)
- **MINOR:** New features, backward-compatible
- **PATCH:** Bug fixes, backward-compatible

### Schema Versioning

The JSON schema has its own version independent of CLI version:

- Schema version uses `MAJOR.MINOR` format
- **MAJOR bump:** Breaking change to JSON structure
- **MINOR bump:** Additive, backward-compatible changes

### Compatibility Rules

1. **Additive JSON changes** (new optional fields) are backward-compatible
2. **Breaking JSON changes** require:
   - Schema major version bump (e.g., `1.0` → `2.0`)
   - CLI major version bump
3. GUI must validate schema version before executing commands
4. GUI must refuse execution if schema version is incompatible

---

## Execution Model

### Development Mode

During development, Endstate GUI resolves the CLI from PATH:

```
GUI starts
  │
  ├─► Call: endstate capabilities --json
  │
  ├─► Parse response
  │     │
  │     ├─► Check schemaVersion
  │     │     │
  │     │     ├─► Compatible? → Proceed
  │     │     │
  │     │     └─► Incompatible? → Show error, refuse execution
  │     │
  │     └─► Check cliVersion (informational)
  │
  └─► Ready for user commands
```

### Production Mode

Production builds of Endstate GUI bundle a pinned Endstate binary:

1. GUI ships with a specific Endstate CLI version
2. GUI validates bundled CLI on startup via `capabilities`
3. Version mismatch indicates corrupted installation

### Incompatibility Handling

When schema versions are incompatible, GUI must display:

```
Endstate CLI Incompatible

The installed Endstate CLI (v0.1.0, schema 1.0) is not compatible
with this version of Endstate GUI (requires schema 2.0).

Please update Endstate CLI or use a compatible GUI version.
```

---

## Capabilities Handshake

The `capabilities` command is the entry point for GUI integration:

```powershell
endstate capabilities --json
```

### Response Structure

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "capabilities",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "supportedSchemaVersions": {
      "min": "1.0",
      "max": "1.0"
    },
    "commands": {
      "apply": { "supported": true, "flags": [...] },
      "verify": { "supported": true, "flags": [...] },
      ...
    },
    "features": {
      "streaming": false,
      "parallelInstall": true,
      "configModules": true,
      "profileInspection": true,
      "profileArchives": true,
      "additions": true,
      "jsonOutput": true,
      "manualApps": true,
      "hostedBackup": {
        "supported": true,
        "minSchemaVersion": "1.0",
        "issuerUrl": "https://auth.example.com",
        "audience": "endstate-backup",
        "providerKind": "self-hosted",
        "rename": true,
        "ifChanged": true
      },
      "schedule": {
        "supported": true,
        "autoPush": true
      }
    },
    "platform": {
      "os": "windows",
      "drivers": ["winget", "chocolatey"]
    }
  },
  "error": null
}
```

> **Note:** `features.hostedBackup.ifChanged` is the canonical GUI gate for the
> conditional auto-backup flow (`backup push --if-changed`). The GUI MUST check
> this field rather than probing `commands.backup.flags` for `--if-changed`.

`features.hostedBackup.providerKind` is the managed-offer discriminator. Its
only values are `endstate-cloud` (the normalized Endstate Cloud issuer) and
`self-hosted` (every configured alternative). The GUI MUST treat an absent or
unknown value as ineligible for Endstate Cloud invitations and subscription
offers; it may still present ordinary self-hosted backup controls.

A row in `actions[]` of `plan` or `apply` with `standsFor` is one that the engine made for saved settings of an app that the file does not list. The GUI shows it as settings, with an app that the person installs, and not as an app that the setup names. An older engine does not send the field, so the GUI must not read its absence there as "the setup names this app".

For generation-aware restore, `commands.apply.flags`, `commands.restore.flags`, and `commands.rebuild.flags` advertise repeatable `--restore-target`. The GUI must capability-gate target selection rather than assuming a CLI version supports it.

`features.desktopSettings` is the canonical gate for text about GNOME and KDE Plasma settings. `supported` is true on Linux and `backends` lists `gsettings` and `kconfig`. The GUI MUST treat an absent object as unsupported, MUST NOT look at the session itself, and renders the cause that the engine puts in a diagnostic or resolution message. Desktop modules use the id prefix `desktop.`.

`features.captureNames` is the canonical gate for a screen that saves this computer and compares the answers of two captures. When it is not `true`, the GUI MUST ask for an update of the engine before the first capture.

`features.previewNetworkPaths` is the canonical gate for a screen that opens a setup with one look. When it is `true`, `apply --dry-run --show-left-out` says all that the GUI needs from `plan` for this computer, and the GUI does not call `plan` beside it. That holds for a setup from someone else too: without `--enable-restore`, `--only` and `--restore-filter` it is the first look at one. When it is not, the GUI calls both.

`features.personalFiles` is the canonical gate for taking documents and photos along on a disk. When it is absent, the GUI offers nothing of it.

- The GUI says "are on the disk" or "are on this computer" only for `state: "complete"`, and names the files of `leftOut` in the same place. For `incomplete` and `stopped` it names what is missing, from `notCopied`, `notOnDisk`, `leftOut`, `notBrought`, `notFinished`, `olderVersions` and `stillOpen`. `success: true` alone is no such proof.
- For an entry of `stillOpen` on the old computer, the GUI offers a run that includes that place, because only a later run over the place closes it. For an added folder it passes `path` to `--add`. For `place_missing` it first asks the person to turn the drive on, or to put the folder back. On the new computer it says that the old computer can finish the copy.
- The GUI names `placesMissing` and `notInCopy` as places that this computer or the copy does not have, and not as a loss. A place that is also in `stillOpen` counts as missing: the engine did not see it, and this run did not take its files. `place_missing` does not say why: the drive can be off, or it is on and only the folder is gone. So the GUI does not say that the drive is off. It says for example: "Documents should be in D:\Documents, and that folder is not there now. Nothing from it was copied in this run. Connect the drive, or put the folder back, and copy again."
- A place with `away: true` in `files scan` is one that the person has somewhere else, and that is not there now. The GUI names it before the copy with the path where it should be. It asks for the place, by its ID in `--only` or without `--only`, and the answer is then `incomplete`, or the person leaves it out, and the GUI names it beside the result. An older engine does not send the field, so the GUI must not read its absence as "nothing is away".
- For each file in `notOnDisk` the GUI says that the disk does not hold it any more. It never says that the file is safe elsewhere.
- For the warning `check_not_possible` the GUI does not ask to connect the disk again. It says that this computer cannot prove that the files are on the disk, and that the new computer compares each one with the list.
- For `check_needs_reconnect` the GUI asks to take the disk out as usual, to connect it again and to start the same copy again.
- The GUI offers disks inside this computer after the ones that can be carried, each with its name, size and free space. It never offers one with `system: true`, never chooses an inner one by itself, and offers none when the engine does not send `system`. Beside a chosen inner disk it says that this disk does not help when the computer is lost or replaced as a whole. For `withSystem: "yes"` it says that the disk is the same one as that of the system or the files, and that a copy there is no backup. For `unknown` it says that it cannot tell. It does not ask the person to take an inner disk out: where a disk has to be connected again, it asks for a restart. It never says to erase an inner disk.
- For `problem: "ntfs_read_only"` and for `notOpen` the GUI names the cause, which is Windows with Fast Startup or hibernation, and what to do: in Windows, turn off Fast Startup and choose "Restart". For `notOpen` it first asks to open the disk once in the file manager. For taking files back from an `ntfs_read_only` disk nothing has to be done. The GUI does not mount or repair a disk, and gives no command for it.
- The GUI finds a disk again by `path` and `id` together, then by `id` alone, and never by its name and size. It passes the `id` as `--disk-id` to each `files copy` and `files restore`, also with `--dry-run`, and leaves the option out only when the `id` is empty. For `DISK_CHANGED` it says that another disk is there and that nothing was written. After `copy` it leads back to the choice of the disk. After `restore` it asks for the disk of the copy, and looks for that disk before the next run. It asks `files places` right before each `files copy`, and compares `diskId` of the answer with the disk that the person chose. When they differ, it names the disk of the answer and does not say that the files are on the chosen one. When an `id` is empty, only the same `path` with the same `name` is the same disk.
- For the warning `disk_not_flushed` of `copy`, the GUI asks to take the disk out with "Safely remove", to connect it again and then to start the same copy again. For `restore` it asks to restart this computer first, and then offers the same command. On Windows it says "Restart" and not "Shut down". It says not to erase the old computer, or the disk with the copy, before that. The GUI does not offer the command at once: the next run can say `complete` from the memory of the system, and that proves nothing. When the warning comes again after that, this disk cannot do it, and the GUI asks for another disk.
- After an `undo` with the warning `disk_not_flushed`, the GUI asks for the same restart. After it, or after an `undo` that stopped, it offers to go on, and passes `--run-id` with the `runId` of the answer. Without the ID, the next `undo` can take back an older restore. `NOT_FOUND` for that ID means that nothing of the run is left to take back. The GUI does not show `terminalHint`.
- The GUI keeps `computerStart` of the answer that asked for a restart, also after it was closed. The restart is done when `files places` gives another value that is not empty. Until then it offers no `files restore` and no `files undo`. For a disk that has to go out, it keeps the `id` of the disk and `computerStart`: the disk was out when `files places` does not list it, or when the computer started again.
- Before the sentence about erasing the disk, the GUI names what it knows of and did not bring: `withoutEntry` with its folders, and `notInCopy`. With the warnings `disk_not_fully_readable` or `too_many_files_on_disk` it leaves that sentence out, because nobody knows what else the disk holds.
- A failed run can have `data`. The GUI shows it together with the error.
- To stop a run, the GUI ends the engine process that it started. This is safe at any moment, and the same command goes on; an `undo` goes on with the `--run-id` of its restore. An ended process gives no answer, so the GUI takes the `runId` from `files undo --dry-run` first, and passes it already to the first `undo`.
- `files copy`, `files restore`, `files undo`, `apply` and `rollback` exclude each other. The GUI runs them one after another. When the setup also goes to Endstate Cloud, the upload runs after `files copy` with `--setup` or `--setup-record`, because that command writes the record of the disk into the setup file.
- A copy belongs to a setup when the `runId` of `personalFiles` is one of the `runIds` of the copy, and never because of the names of the disk, the folder or the computer. The GUI takes that copy without a question. Each number and date that it shows then comes from the newest run of the copy, and not from the setup. It says "all", and a word about erasing the disk, only when `restore` is `complete`.
- The GUI offers each other copy as what it is, with the computer and the date, and brings it only when the person chooses it. After that it does not say "all", and nothing about erasing the disk. It says that the setup speaks of another copy. It does not say that files are missing in the chosen one, because it did not compare the two.
- When the ID is in no `runIds`, and a copy has `runIdsWhole: false`, is not `readable`, or lies on a disk with `copiesState` `not_readable`, the GUI says that it cannot tell whether the copy of the setup is there. Only without such a copy it says that the copy is not on a connected disk. A copy that is not `readable` but has `runs` can be chosen: `files restore` brings what it can and names the rest.
- Of two copies with the ID, the GUI takes the one whose `runIds` hold the newest run of the other one. When both have the same newest run, either one is right. When each went on for itself, the person chooses, and the GUI names the other disk before a word about erasing one.
- After each `files copy` with `setup.state` `saved` or `recorded` the GUI keeps the setup file again in every place where it keeps the setup of this computer, because the file then names the new run.
- While it waits for a disk, the GUI asks `files places --quick`.
- `personalFiles` of `profile inspect` names the disk and what was chosen. The GUI MUST NOT read it as a proof that the files arrived.
- The GUI says before the first copy that anybody who has the disk can read the files.
- After a `restore`, the GUI says what to do before the disk goes to somebody else: erase the whole disk. It says that it is not enough to delete the folder `Endstate`, and that a file stays on the disk after it was deleted on the old computer. It does not ask to erase the disk, because it can hold the only copy.
- `files undo` moves files into the folders in `folders`. Deleting such a folder is a separate step of the person.

`features.additions` is the canonical gate for a screen with the extensions and tools that a person added. The GUI takes each row, its status and its texts from `additions[]` of [`plan` or `apply --dry-run`](cli-json-contract.md#what-a-person-added-to-an-app-additions), and gives the choice of the person to `--install-added` as `kind:name`.

- Only a row with `can_install` has a tick. It is set, but not in a row with the reason `shop_not_asked`: the name of that tool goes to a public shop once `--install-added` has it, so the person sets that tick, and the GUI shows the `message`. For these rows together the GUI gives one choice that sets every tick, not set at first, and says beside it that their names go to a public shop and that one of them can be private. The GUI cannot tell whose save it is, so it sets the same ticks in a save from someone else. Where a row can be installed, it says to take these rows only from a save that the person trusts, because an extension or a tool is a program of its maker.
- The GUI gives `--install-added` only names that the person left or put a tick at, in a preview too.
- The GUI shows a `command` as text and never runs it.
- The GUI shows the warnings `additions_shop_asked` and `additions_are_programs` beside the rows.
- When `features.additions` is absent or false, the GUI shows no such rows and MUST NOT give `--install-added`.

`features.restoreFilter` is the canonical gate for a choice of what a restore writes. When it is present, `--restore-filter` limits everything that a restore writes, and `manifestEntries` is the word that selects what belongs to no module. When it is absent, the GUI MUST ask for an update of the engine before it offers that choice.

- What a restore writes is in two lists, `restoreEntries` and `settings[]`. The GUI shows both. In a preview, `restoreEntries` keeps what the filter leaves out, with `selected: false`; `settings[]` does not hold it.
- `_manifest` is one switch for all entries that belong to no module, together with the `homeManager` configuration, so the GUI offers one choice for all of them.
- A row of `restoreEntries[]` with a `module` has the name for a person in `displayName`. A row with `claimedModule` has none: the GUI says that Endstate does not know these settings, and does not take a name from the setup or make one from the ID. A row with `module` and no `displayName` comes from an older engine.
- A row of `restoreEntries[]` with `message` is a setting of Windows that the engine brings to KDE Plasma. The GUI shows the text as it is beside `displayName`: it names the new value and the own value that it replaces. The switch for the row uses its `module`, while the item in `staying[]` has the `moduleId` of the Windows module. An older engine sends neither the row nor the field.
- A row of `restoreEntries[]` with `sourceLeadsTo` reads its files from outside the setup, through a link in it. The GUI shows that place and treats the row as one whose `source` is written with it. The field is absent on an older engine, also for such a link.
- The filter does not limit packages; `--only` leaves packages out, with the settings of their apps. A run with both writes only what both select. `_manifest` counts for both options: with it, a run with `--only` brings the setup's own part, whole: each entry that belongs to no module, and all of `homeManager`. Without it, a run with one of the two options never brings any of it. An engine has this rule when `commands.plan.flags` lists `--show-left-out`; with an older one the GUI leaves `--only` out to bring the own part. Apps can share an `id`, and `--only` then takes all of them, so the GUI offers one choice for all rows with one `id`.
- `networkPaths` of `plan` lists the paths to a network share that a later `verify` or `rebuild` looks at, unless it runs with `--no-restore`, or with a filter or `--only` and no `_manifest` in the filter. They are the same with and without `--only` and a filter in `plan`. The GUI shows them before that run. `apply --dry-run` and `rebuild --dry-run` name them in the warning `network_path_not_checked`, as `plan` does. With `features.previewNetworkPaths`, `apply --dry-run` has the same list in `networkPaths`, and `rebuild --dry-run` in its `apply` result.
- The entries of the setup's own `verify` follow the same switch. When it is off, `verify` and `rebuild` do not list them, and they count nowhere in the `summary`.
- A filter brings back the settings of an older save too, also when their module has other targets now. An engine before this rule leaves them out, so with one a restore of the person's own save runs without a filter.
- The warnings `restore_entries_not_selected` and `only_settings_left_out` name settings that the run does not bring. The GUI MUST show one whose `moduleId` the person chose, and MUST NOT then call the run complete without it. It shows `message` word for word and MUST NOT show `terminalHint`, which names options of the command line. A row that such a warning is about has `claimedModule` and no `module`, so it is in the setup's own part, and `_manifest` brings it. A warning about a part of an entry or about a config set has no such row: the row has `module`, and `_manifest` does not bring what stays behind. On Linux and macOS, a warning can also name entries that have no row at all, because this engine does not know them for the app; it comes without a filter too, and no option brings them.
- A GUI that shows a setup from someone else MUST first call `plan` without `--target`, because an answer for another system has no `restoreEntries` and no `networkPaths`. With `features.previewNetworkPaths`, `apply --dry-run --show-left-out` without `--enable-restore`, `--only` and `--restore-filter` takes its place: that look, too, opens no path on a network share. The GUI may start any preview with `--enable-restore`, and any `rebuild --dry-run`, only with the filter that the person chose. A preview evaluates no Home Manager configuration that the setup brings (`homeManager.flake`, `homeManager.config`): when `homeManager.reason` is `home_manager_not_evaluated`, the GUI MUST show that this part was not checked.

When `commands.plan.flags` and `commands.apply.flags` list `--show-left-out`, the GUI takes what a setup has, and what a run would do, from one answer: `apply --dry-run --show-left-out` with the `--only`, `--restore-filter`, `--choices` and `--enable-restore` of the run.

- It shows each row of the four lists, offers the choice from `selected`, and takes the counts from `summary`. It does not put rows of two answers together, and does not guess a reason that the engine did not give.
- `selected: false` with a reason other than `not_checked` says why the row would not work, also before the person chooses it. `not_checked` means only that the engine did not ask, and the GUI does not show it as an obstacle.
- Before the person chose anything, the first look has no `--enable-restore` and no list: it gives all rows and says of each app whether it is there. `--only ""` and `--restore-filter ""` give all rows too, but ask no package source but the standard one, so an app from another source is `not_checked`.

When `commands.apply.flags` lists `--expect-manifest-hash`, the GUI passes the `manifest.hash` of the answer that the person saw to the run that follows. On `MANIFEST_CHANGED` nothing happened: it shows the setup again. The hash does not cover the saved settings files; the CLI contract lists what it covers.

`features.profileInspection` is the canonical gate for `profile inspect <path> --json`. When `features.profileArchives` is true, the GUI gives the archive of a save to `plan`, `apply`, `verify`, `scan`, `profile validate` and `profile inspect`. The GUI MUST NOT unpack an archive or read an entry of it, with any engine. When that flag is absent or false, the GUI MUST refuse an archive and say that the engine is too old. When `features.profileInspection` is absent or false, the GUI MUST show an update-required state and MUST NOT parse manifests, catalog metadata, snapshots, or current-machine state to infer settings ownership. The engine alone resolves restricted includes, root-only exclusions, saved-profile ownership, catalog enrichment, association, grouping, labels, counts, and ordering.

### GUI Responsibilities

1. Call `capabilities --json` on startup
2. Validate `schemaVersion` is within supported range
3. Cache capabilities for the session
4. Use `commands` to determine available features
5. Use `features` to enable/disable UI elements
6. Treat `platform.drivers` as an ordered supported-backend list; on Windows Winget is the default and Chocolatey is additive

### Multi-Driver Presentation

- Package items use the CLI-resolved `driver`; the GUI never retries through a different package manager. Known unsupported-host drivers remain visible as skipped.
- Capture may pass repeatable `--driver <name>` filters. With no filter, it captures all available drivers.
- In a capture result, take the settings of an app from `appsIncluded[].moduleIds`, and the settings that belong to no app from `modulesWithoutApp[]`. Match nothing yourself. The rule is in `cli-json-contract.md`, *Which settings belong to which app*.
- A save that leaves an app out, or in which an app waits, has `version` 3 with `form` 1 or 2 (`profile-contract.md`). A client that checks `version` itself takes 3 with `form` as it takes 1 and 2.
- To leave an app out of a save, pass its `appsIncluded[].excludeId` to `--exclude` unchanged. `leftOutModules[]` then names the settings that left. Find the same app in a later answer by `appsIncluded[].names`, not by its ID or its name (`cli-json-contract.md`, *The same app in two answers*). To leave out only preferences of one module, pass its key in `settingIdsByModule`.
- Tell the person what is missing from a save by `warnings[]` alone (`cli-json-contract.md`, *What failed*). `null` or `[]` means that nothing failed.
- On Linux, name an entry of `discovery.unresolved[]` as seen and not placed only when it has no `package`. With `package`, `inSave` says whether the save holds it (`cli-json-contract.md`, *What an unresolved entry belongs to*).
- For an older engine without `moduleIds`, use `packageModuleMap` (`driver:ref` keys, arrays of matching module IDs) for settings correlation; fall back to legacy Winget-only `configModuleMap`. Capture module metadata may add `chocolateyRefs` beside `wingetRefs`.
- Parse additive warnings from capture, plan, apply, verify, restore, revert and rollback as `{code,message,driver?,source?,ref?,moduleId?}`. Show the message of `restore_stopped_early`: an earlier restore stopped before it finished, and the engine gives this warning only once in a live command. `config_secret_scope_conflict` names the affected config module in `moduleId`. `optional_driver_unavailable` keeps available lanes usable. For `package_left` of the driver `winget` or `chocolatey`, say that the app stays, and offer its removal as a choice of its own with nothing picked. Do that only when `capabilities` names `--remove-apps` for `rollback`, and show the `warning` of its preview before the person agrees. Render `possible_duplicate` as an advisory ownership risk while keeping every affected item visible and actionable; never deduplicate, reroute, block, or rewrite item status or summary data in the GUI. Runtime warnings use exact trimmed case-insensitive equality of explicit manifest display names across different resolved per-package drivers, so the GUI must not add fuzzy matching or infer duplicates from refs, IDs, versions, fallback labels, or detected names.
- `rebootRequired: true` on a successful apply item/item event is a restart-needed state, not a warning or failure.

### Capture Progress and Store Sources

Capture streams additive schema-v1 `progress` events for the applicable monotonic stages `inventory`, `settings`, and `packaging`. The GUI should keep an indeterminate activity indicator visible from the opening capture phase until terminal summary/error and use these stages as honest status copy; it must not invent percentages. Capture package items arrive as `present`/`detected`.

WinGet capture includes `winget` and `msstore` by default. The GUI should expose explicit Store exclusion, treat the legacy include flag as a compatibility no-op, display `store_source_unavailable`/`winget_source_unavailable` as partial-coverage warnings, and explain `store_version_unpinned` without treating Store apps as failed.

After a capture, show each app with `icon`, `maker` and `version` from `data.appsIncluded[]`, by the rules for these fields below. The icons can make the answer several megabytes long, so leave them out of a log. For a save that the person opens, the rows of `plan`, `apply --dry-run` and `profile inspect` have `maker` and `icon` from the save.

### Apps and Changes Presentation

`commands.scan` is the gate for the list of apps. The fields are in `cli-json-contract.md`, *Command: `scan`*.

- Give `--manifest` the last save of this computer. Without a save, run `scan` alone and show the apps without a change.
- Show the number of each `change` from `changes.counts`. Do not count rows of another list, and do not compare versions.
- Say that a save is from another computer only when `changes.sameComputer` is `false`. Without the field, the save does not say it.
- The number of apps on this computer is the number of rows with `installed` `true`. A `not_checked` row without the field belongs to neither side.
- Say "newer version" only when `direction` is `newer`. Without a `direction`, say that the version is another one.
- Show `not_checked` as "not checked", never as a change and never as "no change". For a source with the status `failed`, say that its apps were not checked.
- `group` `manual` is a group of its own: Endstate finds no updates for these apps, and the person updates them by hand.
- Offer neither "Remove" nor "Install again" for a row with `neededByEndstate`.
- Show `description` as plain text below the name. With `descriptionBy` `package`, they are the words of the maker, not of Endstate. Without a description, show nothing.
- A row with `kind` `tool` is no app that a person opens. Show these rows in a group of their own, or behind a switch, and never drop them from the list or from a number.
- Without `icon`, draw a placeholder. That is normal and no warning. A suggestion in `mapping.suggestions[]` can have an `icon` too.
- `name`, `maker` and `version` are text from the computer. Show them as plain text.
- `systemPackages` is a number of packages that Endstate does not check. Without it, show no number. On Linux, say then that other packages of the system are not checked. Never show 0 for it.
- For a source with the reason `needs_answer`, say that Winget waits for an answer: the person runs `winget list --source <source>` in a terminal once and accepts the agreements there.
- The reason `stopped` says that another command, such as a save, needed the package managers. Start `scan` again when that command has ended and the screen is still open.
- A source that does not answer costs two minutes. Show that the command is running.
- With `--events jsonl`, a [`waiting` event](event-contract.md#waiting-event) says that another command uses the package managers.

### Updates Presentation

`commands.updates` is the gate for the list of updates. The fields are in `cli-json-contract.md`, *Command: `updates`*.

- Start `updates` only when the person opens the screen that shows updates, or asks again. Never start it from a timer or at the start of the app.
- `count` is the number to show. It leaves out the held apps. Show those as held.
- Offer no update for a row with `neededByEndstate`. `count` leaves these rows out too.
- Never say that everything is up to date while a source has the status `failed` or while `notChecked` has rows. Name them.
- Say that Endstate does not look at the apps of a source with the status `not_checked`. That is no failure. Only an installed app of that source stands in the way of "everything is up to date". App Installer is an app of `winget`, which is asked.
- Take the name of an app from its row in `scan`, with the same `source` and `ref`. Without such a row, show `name`, and `ref` when that is absent too.
- `version` and `available` are text from a package manager. Show them as they are, and do not compare them. Without `available`, say that there is an update and name no version.
- Do not start the update of a row with a `reason`, and leave it out of "Update all". `count` leaves it out too. Name the app there with the reason: with `new_version_unknown`, Endstate could not read the new version.
- The command can take two minutes, because one package manager can be slow. With `--events jsonl`, show the rows of each [`updates` event](event-contract.md#updates-event) as it comes, and say which package managers in `remaining` still look. Say nothing about "everything is up to date" before the answer. The answer replaces all rows of the events.
- When the person starts `install-updates` while `updates` still runs, start it at once with the rows that are there. `updates` stops by itself.
- With `--events jsonl`, a [`waiting` event](event-contract.md#waiting-event) says that another command uses the package managers.
- The reason `stopped` says that another command, such as a save, needed the package managers. Start `updates` again when that command has ended and the screen is still open.

### Installing updates

- Give `install-updates` the rows of `updates` as they are, in a file. Run it with `--dry-run` first and show what it says: the apps, the ones that stay and why, and that Windows usually asks once for each app. Name no upper limit for the windows.
- Show the `message` of each `to_update` row before the start. On Windows it says for some apps that the person should save their work.
- Start the run with `--events jsonl` and `--stop-file`. "Stop" creates that file, and the app at work goes on to its end. Do not end the process: an installer would go on without it.
- After `waiting` with `installer`, and for the error `INSTALLER_RUNNING`, name the app and since when, and say that a large app can take long and that Windows can ask for permission or an installer can show a window. Never offer to end the installer.
- Never write that the person said no. `cancelled_by_user` says that a permission was asked for and not given. `installer_closed` says that the installer was closed or stopped, and no permission was missing. With `closed_or_not_allowed`, Endstate cannot tell the two apart: say that the installer was closed or that permission was not given, and never only one of them.
- With `version_not_read`, say that Endstate could not read the installed version and started nothing. Do not say that the update failed.
- With `checkApp`, tell the person to check that the app opens, whatever words you have for the `reason`.
- With `newVersionPresent`, never write that the app has its old version. Say that a new version is there, and with the status `failed` that an error came with it. It can be on a row with any reason.
- Offer "Try again" only for a row with `canRetry`.
- Say "Your save has the new version" only for an `updated` row with `inSave` `true` and without `rebootRequired`. Show the apps of `alsoChanged` too: their versions in the save are new, and no row names them.
- With `save.status` `failed`, say that the apps are updated and the save is not. With the reason `computer_unknown` or `saves_damaged`, a new save by hand helps.
- After the run, start `updates` again. The old rows are used up.
- When Manage opens, show `restartDue` and `interrupted` of `scan`, each in a line of its own. With `start_time_unknown`, say that a restart may still be needed. The person can close the line of `interrupted`: `source`, `ref` and `since` name it.

### Saves

`commands.saves` is the gate, and `--by-hand` in its flags is the gate for `saves refresh`. The fields are in `cli-json-contract.md`, *Command: `saves`*.

- When Manage opens, run `scan --manifest` with the file of `compareWith`, and then `saves refresh`. The first one is for the screen, the second one saves. Start `updates` after both.
- "Save them" is `saves refresh --by-hand`. After it, no answered change is in `scan` any more. What `notSaved` names still waits.
- In a comparison, take `apps[].inNewestSave` for "already in the newest save", and compare no version texts. When a `new`, `moved` or `gone` row does not have the field, it is not certain, or there is no kept save: say neither that the newest save has the change nor that it does not, and do not read it as `false`.
- With the warning `left_out_joined`, show its message: Endstate found that an app of the save and one that the person left out are the same installation. The app stays in the save. The warning comes once.
- With `excluded_same_app_left_out` and `uncertain_match` after a capture with `--exclude`, show the message before the person saves. The first one names an app that left with the named one, and the second one an app that stays although it is like the named one. To leave that one out too, add the `excludeId` of its own row.
- `capture` can wait for Winget for several minutes. Say that Endstate is still reading.
- For `needs_full_look`, show the number and no names. For `may_be_left_out`, say that only a new save by hand decides.
- With `computer_unknown`, ask for a new save by hand.
- `--save-changes` in `commands.schedule.flags` is the gate for the switch "Save what changed". Show it as on after the first save by hand, and call `schedule set --save-changes on` only when the person ends that screen with it on. `saveChanges` in `schedule status` is absent until then.
- Read whether the daily run is there from `daily.registered`, not from `enabled`, which is the drift check alone. With `false`, show `daily.remedy`, and say that Endstate saves when it opens. Without `daily.registered` (`NOT_KNOWN`), say neither that there is a daily run nor that there is none, and ask again later. With `daily.interval` `weekly`, do not say "every day".
- `schedule disable` ends only the drift check and its upload.
- Say that settings are saved only by hand (`settings`), and that "Undo" changes the save and not the app.

### A password on a save

Only `lock` and `unlock` of the engine work with the password (see *Command: `lock` and `unlock`* in [`cli-json-contract.md`](cli-json-contract.md)). A GUI:

- MUST offer a password only when `capabilities` names both `lock` and `unlock`. Without them, say for a locked file that Endstate must be updated, and not that the file is damaged. Its first line is `age-encryption.org/v1`.
- MUST write the password as one line to the standard input of the engine. It MUST NOT put it into an argument, an environment variable, a log or a file.
- MUST say before the locking that nobody can open the file without the password, and that Endstate cannot reset it. A password is always the choice of the person.
- MUST suggest a password for each save that goes to another place, also when `privateContent[]` is empty, and let the person go on without one. The list only adds the names of apps.
- MUST say that a password on a save does not protect photos and documents beside it, when the GUI also copies photos or documents, or shows them beside the save.
- MUST capture into its own folder, and never into the place that the person chose. Only `lock` writes there.
- MUST remove the readable capture when the person leaves the save, when the app ends, and at the next start, after a good and after a failed `lock`. Until then it can serve another file or another try. The GUI MUST NOT remove it while `saves keep`, an upload or a `lock` still reads it.
- MUST unlock into its own folder in the local data of the app.
- MUST remove the opened copy when the person leaves the save, when the app ends, and at the next start. Only when a setup used it does it stay. The GUI then MUST show where it is, with a way to remove it.
- MUST NOT use `files copy --setup` for a save that gets a password, because it puts a readable one on the disk. When `commands.files.flags` lists `--setup-record`, the GUI captures into a folder of its own, runs `files copy --setup-record` with that file, and then runs `lock` to the chosen place. This can be the folder `path` of the answer. `setup.state` `recorded` does not say that a setup is on the disk: only the answer of `lock` does. After `failed` the GUI can still lock the save, which then does not name the disk. Without the option it offers no password together with files.
- MUST say, when the disk holds setup files of earlier runs without a password, that they stay readable.
- MUST show each place of `detail.paths` of `SAVE_READABLE_COPY_LEFT`: a readable copy of the save can still be there.
- MUST NOT take an end without an answer for a wrong password. Unless the app ended the run, say that it stopped before it was done and that too little free memory is often the reason. After it ended an `unlock`, it MUST look for the new file: when the file is there, it is complete, and it is a readable copy of the save.
- MUST end a running `lock` or `unlock` with SIGTERM or a console event where the system has one, so that the engine can remove its unfinished file. After a kill, show the place that the engine said on stderr. Another `unlock` into the same folder removes that file.

### Backend Bootstrap Consent

The GUI renders the existing combined consent event and, after affirmative consent, reruns apply or rebuild with `--bootstrap-backends`. Explicit opt-out uses `--no-bootstrap`; rebuild propagates either flag to apply. The GUI never installs Chocolatey or another package backend directly.

On Linux, `plan`, `apply --dry-run` and `verify` say before a run that programs need a one-time setup. `apply` without a bootstrap flag says the same beside its consent event:

- `backend_setup_required`: the GUI can offer the setup. Consent is `--bootstrap-backends`, a decline is `--no-bootstrap`. When the setup gives the account a lasting right, `undoCommands` has the commands that take it back, for the GUI to show.
- `backend_setup_manual`: the engine cannot run the setup from the GUI. Show the command from the message and offer to check again.

The GUI starts the engine without a terminal as standard input, so that the system's authorization window asks for the password. The GUI never asks for, reads or forwards the password of an administrator. While the setup runs, show that it is running: it can take minutes, and it has no progress events.

On Windows the same signals stand for Chocolatey, with `driver: "chocolatey"`. There `backend_setup_required` comes from the same commands, `backend_setup_blocked` can also come before a run and leaves nothing to agree to, and `backend_setup_manual` does not come. Windows asks for an administrator's yes, so a text about the setup must not promise a password. A yes counts for the run that it was given for, never for another setup file.

After a run with consent, `backend_setup_cancelled`, `backend_setup_not_authorized`, `backend_setup_blocked`, `backend_setup_failed` or `backend_setup_manual` says why the programs were skipped. The other results of the run stand. `backend_setup_not_authorized` can mean that the person closed the window, because KDE does not report the difference, so offer to try again. Branch on the code, never on the message text.

### Dry-Run Disclosure

A run that changed nothing must never be presented as one that did.

- The GUI reads `data.dryRun` from the apply envelope and MUST NOT report installs, completion, or success for a dry run. "Setup complete" is reserved for a run that actually applied.
- `to_install` is a dry-run-only status. After a completed real apply every item is `installed`, `present`, or `failed`; the GUI MUST reconcile against the envelope's `actions[]` rather than rendering a non-terminal streamed status as an outcome.
- The GUI's primary provisioning action defaults to a real apply. Dry run is an explicit user opt-in, and when enabled the results surface must disclose it.

### Envelope Field Discipline

The GUI reads only fields the CLI JSON contract defines **for the command it invoked**.

- Apply results come from `summary` and `actions[]`. The apply envelope has no `items` and no `counts` — those belong to `generations` and `capture` respectively. Reading a field defined for a different command fails silently, because an absent optional field disables the behavior that depends on it instead of erroring.
- Reconciliation must not discard engine-supplied fields. An item's engine-supplied `name` survives into the reconciled record; the GUI never falls back to the raw package ref for an item the engine named.
- Test doubles are bound by this contract too. A mock engine MUST emit the same envelope shape as the real engine, and mock-backed suites MUST NOT be the only verification of envelope handling — a mock written to satisfy the GUI's own types verifies only that the GUI agrees with itself.

### Profile Inspection Presentation

The GUI renders the `profile inspect` envelope as engine-authored semantics: `apps[]`, `settingsApps[]`, `warnings[]`, and summary counts. It MUST preserve engine labels, association statuses, Apps row and manifest IDs, row/owner/app/candidate IDs, package refs, module IDs, captured-entry counts, warning impacts, nullability, and order. It MUST NOT group rows, mark Apps rows, recalculate counts, infer warning impact from message text, use a catalog entry as ownership evidence, or derive a different timestamp/label/order.

Only `included` settings rows are shown as settings for an included Apps row. `not_in_profile` remains a verified absent owner; `ambiguous` and `unresolved` remain unidentified settings rows. For the fixed status matrix, `ownerId` is non-null only for included/not-in-profile, `appId` only for included, `appIncluded` is true iff included, and `candidateAppIds` is one Apps row identity for included, sorted Apps row identities for ambiguous, and empty otherwise. The GUI presents all arrays in engine order and treats raw provenance identifiers as progressive technical detail rather than default labels.

Each Apps entry has opaque `id` and separate `manifestAppId`; its identity is assigned before sorting as `app:<case-folded-manifest-app-id-or-unnamed>:<occurrence>`. `settingsApps[].appId` and `candidateAppIds[]` reference that Apps `id`, never the manifest ID. Included settings IDs are `settings:<app-row-id>`; absent IDs are `settings:<absent-owner-key>`; ambiguous/unresolved IDs are `settings:module:<canonical-module-key>`. Duplicate Apps rows therefore remain distinct candidates and produce ambiguity rather than a marked duplicate.

The engine selects one verified owner-ref tier per owned module—v2 evidence ref, successfully verified snapshot ref, then trusted-catalog ref—and lower tiers never add candidates after a higher tier exists. It groups all included modules with the same unique Apps row and all not-in-profile modules with the same complete absent-owner key (`package:` plus sorted case-folded refs); it never groups ambiguous/unresolved modules. The GUI treats all IDs and the selected/ref-union `packageRefs[]` as opaque engine values. It does not reconstruct canonicalization, selected-ref association, captured-entry counting, package-ref association, or root-only exclusion semantics.

---

## Supported Commands

| Command | JSON Flag | Description |
|---------|-----------|-------------|
| `capabilities` | `--json` | Report CLI capabilities |
| `capture` | `--json` | Capture apps and configuration into a profile artifact; supports repeatable `--driver` filters |
| `apply` | `--json` | Execute provisioning |
| `restore` | `--json` | Restore configuration |
| `rebuild` | `--json` | Install, restore, and verify from a capture artifact; propagates backend-bootstrap flags |
| `verify` | `--json` | Verify machine state |
| `scan` | `--json` | List the installed apps, and with `--manifest` what changed since that save; changes nothing |
| `updates` | `--json` | List the updates that the package managers offer now; changes nothing |
| `report` | `--json` | Retrieve run history |
| `profile inspect <path>` | `--json` | Read the inventory of a save or a manifest without machine evaluation |

---

## Configuration Generation Presentation

The CLI is the sole authority for application/config instance discovery, raw and normalized version evidence, config-generation selection, compatibility resolution, migration paths, target collisions, and transaction outcome. The GUI must not load module or bundle snapshots as rules and must not compare versions or reconstruct a migration graph.

Restore-capable envelopes expose `configResolutions[]`, `configResolutionSummary`, and `restoreItems[]`; streams expose `config-resolution` and `config-migration`. Each resolution preserves a portable, non-secret `sourceInstance` and a non-null `targetCandidates[]` of portable target identity and version evidence. Host-local target roots and locators remain internal to the engine. The GUI correlates rows by `captureId`, renders the engine-provided candidates, and sends a user choice back as `--restore-target <captureId>=<targetInstanceId>`. It never silently selects a highest/newest side-by-side instance. For `first_start_needed` the person starts the app once, and then only this module is restored.

**Versions and folders.** What happened to the settings of an app with a folder for each version is in fields of the row, and *Versions and Folders of a Row* in the CLI JSON contract has them with an example for each case. They are on `configResolutions[]` and on the `config-resolution` event.

- The GUI MUST take these facts from the fields. It MUST NOT look for a word, a version or an option in `message`, `remediation` or `terminalHint`. When a field is absent, the engine does not say it, and the GUI says nothing about it.
- `folderVersion` says that the settings are of another version than their folder. The GUI compares no versions for this.
- `installedWithoutFolder` with `installedVersion`: the app has to be started once, also when the row is `restored`.
- `unfilledFolders[]` names the folders that got nothing. The GUI shows them also when the run is `complete`.
- `folderChoices[]` holds what a person can choose. The GUI sends the `restoreTarget` of the choice as it is. It sends at most one choice for each `captureId` and for each folder.
- `savedVersions[]` says that the save holds several versions. Without it, the GUI does not say that another saved version was chosen.
- The GUI MUST NOT show `terminalHint`.
- An engine without these fields says none of it. The reasons and `targetCandidates[]` are there as before.

For example, the row of settings that came back, while the installed version has an empty folder:

```json
{ "captureId": "editor-2025.2", "sourceInstance": { "rawVersion": "2025.2" }, "targetInstanceId": "folder-2025.2",
  "status": "restored", "reason": null, "installedVersion": "2026.1.3",
  "unfilledFolders": [ { "targetInstanceId": "folder-2026.1", "version": "2026.1", "restoreTarget": "editor-2025.2=folder-2026.1" } ],
  "folderChoices": [ { "targetInstanceId": "folder-2026.1", "version": "2026.1", "restoreTarget": "editor-2025.2=folder-2026.1" } ] }
```

The GUI can say: "The settings of version 2025.2 are back in the folder of 2025.2. Version 2026.1.3 is installed, and its folder got nothing." It offers to write 2025.2 into the folder of 2026.1.

When input has no config payloads, envelopes omit all config fields. When config payloads are present, `configResolutions[]`, every row's `targetCandidates[]`, `migrationPath[]`, and `resolvedTargets[]`, and `restoreItems[]` are present and serialize as `[]`, never `null`, when empty. `reason` and `remediation` serialize as `null` when absent. Rebuild's canonical config fields are at the top level of command data; its nested apply result may mirror them.

The new event types and optional restore-item fields remain event schema version `1`; consumers follow the existing rule of ignoring unknown additive fields/types they do not yet render.

### Locked Default Labels

The engine authors each row's distilled `label`, `message`, nullable `remediation`, and technical details. The GUI renders them verbatim and does not map resolutions to replacement copy or recompute details from versions, candidates, module rules, or bundle data. The default engine labels are:

| Engine resolution | Default engine label |
|-------------------|-------------------|
| `direct` | **Compatible** |
| `direct`, when the target is of another version than the settings | **Other version** |
| any, with the reason `other_version_chosen`, `only_another_folder_fits` or `first_start_needed` | **Not restored** |
| `migrate` | **Will be upgraded** |
| `unknown` or `legacy_unverified` | **Compatibility unknown** |
| `incompatible` | **Not supported** |

One exception: the GUI may fold rows that need no decision into one GUI-written summary line. The line states only counts computed from the folded rows and what their `resolution` values establish, for example that `legacy_unverified` settings have no trustworthy generation provenance. A row qualifies only when all of these hold: its `status`, when present, is not `failed`, `rolled_back` or `rollback_failed`; its `reason` is absent or one of `target_not_detected`, `already_up_to_date`, `restore_filtered` and `restore_not_enabled`; and its resolution is `legacy_unverified`, or `unknown` with one of those reasons. A `config-resolution` stream event has no `status`, so a failure reason on it keeps the row out of the summary line. A `direct` row whose `status` is not a failure and whose `reason` is absent or listed may show as its engine `label` alone, and rows with the same label may share that line. Every other row stays outside the summary line and shows the engine copy: rows with the same `resolution`, `label` and `message` may share one card that shows that copy once, with each distinct `remediation` and a line per row, while a row with reason `ambiguous_target_instance` keeps a card of its own, because the person chooses its target. The preview and the results keep each folded row's `label`, `message` and `remediation` verbatim behind progressive disclosure; a live progress list during a run may show the summary line alone, because the results that follow carry that copy.

Advanced details display the engine-provided source/target instance versions, config-set and generation IDs, migration path, capture/restore module revisions, and stable reason verbatim. They are progressive disclosure of engine output, not inputs to GUI-side logic, except that `resolution`, `reason` and `status` decide which rows fold into the summary line described above.

Explicit legacy v1 module lanes remain usable through existing consent, use `configSetId: "legacy"` plus the deterministic capture ID returned by `bundle.LegacyCaptureID(moduleId)`, and receive the engine label **Compatibility unknown** (`legacy_unverified`), never falsely incompatible. Such a lane has the label **Not restored** while it waits for the first start of its app (`first_start_needed`). Anonymous inline actions without a module-lane association appear only as ordinary restore items; the GUI must not invent config-resolution rows for them. Invalid v2 provenance is shown as the engine's `unknown`/failure reason and never offered through a legacy fallback.

### Terminal Execution Status

The GUI treats compatibility `resolution` and terminal execution `status` as separate fields. Envelope status is exactly `planned`, `restored`, `skipped`, `failed`, `rolled_back`, or `rollback_failed`. In-progress migration events use stage `staging`, `edge`, `validation`, `commit`, or `rollback` and status `started`, `completed`, or `failed`; no other stage/status value is inferred. For failure rows, the GUI preserves `reason` as the primary execution failure and uses `status` for rollback outcome. `rollback_failed` must be surfaced as requiring attention because the engine blocks later config-set mutation.

---

## Error Codes

Standard error codes for programmatic handling:

| Code | Description |
|------|-------------|
| `MANIFEST_NOT_FOUND` | Manifest file does not exist |
| `MANIFEST_PARSE_ERROR` | Manifest is invalid JSON/JSONC |
| `MANIFEST_VALIDATION_ERROR` | Manifest schema validation failed |
| `PLAN_NOT_FOUND` | Plan file does not exist |
| `PLAN_PARSE_ERROR` | Plan file is invalid |
| `WINGET_NOT_AVAILABLE` | winget not installed |
| `INSTALL_FAILED` | Package installation failed |
| `RESTORE_FAILED` | Configuration restore failed |
| `INVALID_RESTORE_TARGET` | Restore-target input is malformed, duplicated, unknown, or non-targetable; display the engine-authored message and remediation |
| `VERIFY_FAILED` | Verification check failed |
| `PERMISSION_DENIED` | Insufficient permissions |
| `INTERNAL_ERROR` | Unexpected internal error |
| `SCHEMA_INCOMPATIBLE` | Schema version mismatch |
| `SAVE_LOCKED` and the other `SAVE_` codes | A save with a password, see [A password on a save](#a-password-on-a-save). Display the engine-authored message and remediation |

---

## Testing Requirements

### CLI Side

1. Schema shape tests must verify envelope structure
2. All `--json` outputs must include required envelope fields
3. Error codes must be stable and documented

### GUI Side

1. Compatibility check must run on startup
2. Schema validation must reject incompatible versions
3. Error handling must display user-friendly messages

---

## Change Management

### Adding New Fields (Non-Breaking)

1. Add field to CLI output
2. Update documentation
3. GUI ignores unknown fields (graceful degradation)
4. No version bump required

### Removing/Changing Fields (Breaking)

1. Bump schema major version
2. Bump CLI major version
3. Update GUI to support new schema
4. Document migration path
5. Consider supporting multiple schema versions during transition

---

## References

- [CLI JSON Contract](./cli-json-contract.md) - Full schema specification
- [Endstate README](../readme.md) - CLI documentation
- [Endstate GUI README](../../endstate-gui/README.md) - GUI documentation
