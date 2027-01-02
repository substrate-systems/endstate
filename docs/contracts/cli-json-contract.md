# Endstate CLI JSON Contract v1.0

This document defines the stable JSON contract between Endstate CLI and its consumers (e.g., Endstate GUI).

## Overview

All Endstate CLI commands that support `--json` output follow a standardized envelope format. This enables reliable machine consumption, versioning, and compatibility checking.

## Schema Version

- **Current Schema Version:** `1.0`
- **Minimum Supported:** `1.0`

Schema versioning follows these rules:
- **Additive changes** (new optional fields) are backward-compatible and do NOT bump the major version
- **Breaking changes** (removed fields, type changes, semantic changes) require:
  - Schema major version bump (e.g., `1.0` → `2.0`)
  - Endstate CLI major version bump

## Standard Envelope

Every JSON output includes this envelope:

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

### Output Without `--json`

Without `--json`, `plan`, `capture`, `apply`, `rebuild`, `restore`, `verify`, `doctor`, `bootstrap` and `version` print text for a person. The text comes from the same `data` and leaves out no warning, failure or reason. Apps with one reason share a line, and a text ends with the command that is left to run. A command in the text can be copied and typed as it is, and it has every option of the run that still applies: the one after a preview does what the preview showed, and a retry, a check and an undo cover what the run covered. A path or a name that a terminal cannot show or would change, for example one with a line break, is the word `FILE` in it, and a line says why. A value from a manifest or from the computer never starts a line of its own. Each app, setting, file, preference and check stands below a heading that says what its `status` says: a heading of a success has only items whose own status is one, and an item with another, a new or no status stands apart with its reason. One item has a status of a success and stands with what failed: an app that the check at the end of the run did not find. `status`, `summary.failed` and `outcome` do not count it; its `reason` is `missing`, or `check_failed` when the package manager gave no answer. The closing lines count what stands above them. When `apply`, `rebuild` or `restore` stops with an error, the text first says that it stopped, what the run did, and what it has no answer about. A run that changed something ends with its ID and the commands that undo it. Where Endstate cannot undo something, for example because the history of the run could not be written, a sentence says so and what the person can do. The text is no contract: its words and its order can change in any version, so a program uses `--json`. The other commands print `data` as indented JSON, in which `<`, `>` and `&` stay as they are. An error goes to stderr, and the exit code is the same with and without `--json`.

### Envelope Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `schemaVersion` | string | Yes | JSON schema version (e.g., "1.0") |
| `cliVersion` | string | Yes | Endstate CLI version (semver) |
| `command` | string | Yes | Command that produced this output |
| `runId` | string | Yes | Unique run identifier, `<command>-YYYYMMDD-HHMMSS-mmm-<8 hex digits>-<host>` in UTC. Two runs that start in the same second still get different identifiers. |
| `timestampUtc` | string | Yes | ISO 8601 UTC timestamp |
| `success` | boolean | Yes | Whether the command succeeded |
| `testMode` | object | No | Present only for the internal disposable CI validation mode. Contains exactly `active: true`, `scenarioId`, and `moduleId`; omitted for ordinary runs. |
| `data` | object | Yes | Command-specific result data |
| `error` | object | No | Error object if `success` is false |

Answers, events and setup files write `<`, `>` and `&` in a text as these characters, not as `\u003c`, `\u003e` and `\u0026`. A JSON reader gives the same value for both.

## Error Object

When `success` is `false`, the `error` field contains:

```json
{
  "error": {
    "code": "MANIFEST_NOT_FOUND",
    "message": "The specified manifest file does not exist.",
    "detail": {
      "path": "C:\\manifests\\missing.jsonc"
    },
    "remediation": "Check the file path and ensure the manifest exists.",
    "docsKey": "errors/manifest-not-found"
  }
}
```

### Options that a command does not have

A command refuses an option that the engine does not know, such as a misspelt `--dry-run`, because without it the run could do more than the person asked for, or answer another question. The error is `MANIFEST_VALIDATION_ERROR`, its message names the option without its value, and nothing was changed. `rollback` and `native` refuse every argument that they do not have. [`lock` and `unlock`](#command-lock-and-unlock) do too, and their message names nothing of it. Two commands go on without an unknown option:

- `capabilities`, because a client asks it before it knows the options of this engine.
- `schedule run`, because a saved task starts it and nobody reads its error. It writes one warning line to stderr that names the option without its value. The other subcommands of `schedule` refuse.

`apply`, `capture`, `rebuild`, `restore`, `revert` and `export-config` also refuse `--only`, `--exclude` and `--restore-filter` where the command does not limit itself by them (`capture --restore-filter` is ignored). Every other option that the engine knows, but this command does not have, is ignored, except for those named below.

`--dry-run` is refused with the same error by every command that writes and has no dry run: `capture`, `import`, `bootstrap`, `backup`, `account` and `schedule`. For the last three this holds for every subcommand. Commands that only read ignore it.

`--target` belongs to `plan` alone. Every other command refuses it with the same error, because its answer would be about this computer.

An option with a value takes it as the next argument or after an equals sign: `--manifest setup.jsonc` or `--manifest=setup.jsonc`. `rollback` and `native` take only the first form and refuse the other one.

Engines before 2.39.0 ignored an option that they did not know everywhere, and 2.39.0 and 2.39.1 refuse it only in the six commands above, `rollback` and `native`. So check `commands.<command>.flags` in `capabilities` before you send a newer option.

### Error Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `code` | string | Yes | Stable, machine-readable error code (SCREAMING_SNAKE_CASE) |
| `message` | string | Yes | Human-readable error description |
| `detail` | object | No | Structured context (varies by error type) |
| `remediation` | string | No | Suggested action to resolve the error |
| `docsKey` | string | No | Documentation reference key |

### Standard Error Codes

| Code | Description |
|------|-------------|
| `MANIFEST_NOT_FOUND` | Manifest file does not exist |
| `MANIFEST_PARSE_ERROR` | Manifest file is invalid JSON/JSONC |
| `MANIFEST_VALIDATION_ERROR` | Manifest schema validation failed |
| `MANIFEST_CHANGED` | `apply --expect-manifest-hash` got another hash than that of the setup file, or the file changed while a command read it. Nothing was installed or restored. With another hash, nothing was looked up either. `detail` has `path`, `expected` and `actual`. Additive in schema 1.x. See *Manifest hash*. |
| `MANIFEST_WRITE_FAILED` | Manifest file could not be written or is empty. For [`saves`](#command-saves), a kept save could not be written |
| `SAVE_NOT_NEWEST`, `SAVE_NOT_KEPT` | [`saves undo`](#command-saves) cannot take back or go back to this save |
| `SAVE_LOCKED` | The save is locked. Only its first line was read, so the answer does not say whether the file is whole. `endstate unlock` checks that and makes an ordinary save of it. `detail` has `path`. This and the other `SAVE_` codes are additive in schema 1.x. |
| `SAVE_NOT_LOCKED` | `unlock` got a file that is not locked. It asked for no password. An empty or cut file is `MANIFEST_PARSE_ERROR`. |
| `SAVE_PASSWORD_WRONG` | The password does not open the locked save, or the key part of the file is damaged: the two look the same. Nothing was written, and another try can follow at once. |
| `SAVE_PASSWORD_MISSING` | Standard input ended without a password, or its line was empty. Nothing was written. |
| `SAVE_PASSWORD_TOO_SHORT` | `lock` got a password with fewer than 12 characters. Nothing was written. |
| `SAVE_PASSWORD_NOT_TEXT` | The password is not UTF-8 text, has more than 4,095 bytes, or, for `lock`, holds a control character or U+FEFF. Nothing was written. |
| `SAVE_PASSWORD_NOT_HIDDEN` | Standard input is a terminal that would show the password. The engine asked for none, and nothing was written. `remediation` names another way. `backup signup`, `login`, `claim` and `recover` give it for a passphrase too. |
| `SAVE_OUTPUT_EXISTS` | `--out` of `lock` or `unlock` names a file that exists. It was not changed. |
| `SAVE_COST_TOO_HIGH` | The locked file asks for more than 1 GiB of memory to try a password. It was refused before the work. |
| `SAVE_STOPPED` | `lock` or `unlock` was stopped, for example with Ctrl-C or by closing the window, before the new file was complete. There is none, and no readable part of one stays. |
| `SAVE_READABLE_COPY_LEFT` | `unlock` failed or was stopped after it began to write, and its file could not be removed. `detail.paths` names each place where a readable copy of the save, or a part of one, can still be. `detail.reason` is the error that ended the run. |
| `PLAN_NOT_FOUND` | Plan file does not exist |
| `PLAN_PARSE_ERROR` | Plan file is invalid |
| `CATALOG_PLAN_INVALID` | A tracked catalog bundle or its production module/validation catalog cannot be resolved; safe failure details identify affected module IDs and stable reasons without filesystem paths |
| `WINGET_NOT_AVAILABLE` | winget is not installed or accessible |
| `REALIZER_UNAVAILABLE` | The package realizer is unavailable (e.g. the Nix daemon/store is unreachable, or `nix` is not installed) |
| `ENGINE_CLI_NOT_FOUND` | Engine CLI not found (repo root not configured) |
| `MODULE_CATALOG_UNAVAILABLE` | `plan`, `apply` or `verify` was given a manifest that holds apps or packages from another system, and the module catalog that places them on this system cannot be reached (for example the bare engine binary, without the release archive's `catalog/` and `modules/` folders). Raised before any change. When the catalog folder is missing, the remediation tells the person to unpack the release archive and run from it, or to set `ENDSTATE_ROOT`. When the folder exists but loads no modules, the message says the catalog could not be loaded, and the remediation names the folder as damaged or unreadable. A manifest written for this system needs no catalog and is not refused. Additive in schema 1.x. |
| `CAPTURE_FAILED` | Capture operation failed |
| `CAPTURE_BLOCKED` | Capture blocked by guardrail |
| `INSTALL_FAILED` | Package installation failed |
| `RESTORE_FAILED` | Configuration restore failed |
| `INVALID_RESTORE_TARGET` | A `--restore-target` mapping is malformed, duplicates a capture mapping, or names an unknown/non-targetable capture. Raised before installation or config mutation and includes engine-authored remediation. |
| `VERIFY_FAILED` | Verification check failed |
| `PERMISSION_DENIED` | Insufficient permissions |
| `INTERNAL_ERROR` | Unexpected internal error |
| `SCHEMA_INCOMPATIBLE` | Schema version mismatch |
| `TESTMODE_INVALID` | Internal validation-mode activation, disposable root, descriptor, or package state is invalid. No command handler or production backend is run. Additive in schema 1.x. |
| `TESTMODE_ISOLATION_VIOLATION` | An internal validation run attempted a package identity or boundary operation outside its descriptor-bound disposable authority. Additive in schema 1.x. |
| `TESTMODE_COMMAND_FORBIDDEN` | A command outside the validation-mode allowlist was rejected before dispatch. Additive in schema 1.x. |
| `ROLLBACK_UNSUPPORTED` | None of the selected provisioning generations has a backend that can perform native rollback or best-effort package uninstall. Additive in schema 1.x. |
| `GENERATION_NOT_FOUND` | The `rollback --to <n>` target generation does not exist, or records no backend-native rollback anchor. Additive in schema 1.x. |
| `ROLLBACK_FAILED` | The backend rollback failed (non-systemic). Raw backend text is confined to `error.detail`. Additive in schema 1.x. |
| `CONVERGENCE_UNSUPPORTED` | `apply --prune` was requested on package-driver lanes that cannot safely remove installed-but-undeclared packages, or on a host with no realizer. Nothing is removed. Additive in schema 1.x. |
| `CONFIRMATION_REQUIRED` | `rollback --remove-apps` ran without `--confirm` and without `--dry-run`, or `rebuild` was invoked for a live run (restore on, not `--dry-run`) without `--confirm`. Raised before any mutation, so the refusal has no side effects. Additive in schema 1.x. |
| `NOT_SUPPORTED` | The requested operation is not supported on the current platform (e.g. schedule registration without a usable native backend), or the input mode is unsupported (e.g. `rebuild --from <URL>`, or `import --from <source>` for an unrecognised source). Additive in schema 1.x. |
| `TASK_REGISTRATION_FAILED` | Native schedule registration or cleanup failed; detail identifies the stable phase and reason. Additive in schema 1.x. |
| `PACKAGE_MANAGER_BUSY` | `schedule run` waited one hour for another run of Endstate that uses the package managers, or its drift check ended without a result. Additive in schema 1.x. |
| `INSTALLER_RUNNING` | An installer that `install-updates` started, an uninstaller that `rollback --remove-apps` started, or the permission window that one of them opened, is there for ten minutes or longer. The command waits no longer and started nothing. `detail` has `source`, `ref`, `since` (ISO 8601, UTC) and, when it is known, `name`. See [An installer that does not end](#an-installer-that-does-not-end). Additive in schema 1.x. |
| `BACKUP_SETUP_REQUIRED` | Scheduled backup needs an existing Cloud backup row; save the first version manually before automatic delivery can start. Additive in schema 1.x. |
| `ARTIFACT_VERSION_MISMATCH` | Unix bootstrap detected an incomplete or mismatched release. Extract the matching executable and catalogue together. |
| `BACKUP_UPLOAD_UNCERTAIN` | A legacy scheduled create may have reached Cloud but lacks a safe replay key; automatic retry is suppressed. Check Cloud versions, then run `endstate schedule discard-upload --artifact-sha256 <sha> --confirm` to remove that uncertain retry record while retaining its local capture. Additive in schema 1.x. |
| `NOT_ENOUGH_SPACE` | A `files` run found too little free space before it copied a file, or the disk, or the disk of this computer, became full during the run. `data.stopped` tells the first case from the others (`not_enough_space`, `disk_full`), and `data.space` gives the missing bytes. Additive in schema 1.x. |
| `DISK_UNAVAILABLE` | `files copy` did not find the disk of `--disk`, or the disk cannot take a copy, or a disk could not be used any more during a `files` run. Additive in schema 1.x. |
| `DISK_CHANGED` | `files copy` or `files restore` found another disk than the one of `--disk-id`. `data` is empty. The run wrote nothing to that disk and brought no file. The person connects the chosen disk, or chooses again. Additive in schema 1.x. |
| `COPY_NOT_FOUND` | The folder of `files restore --from` is no copy that Endstate can read. Additive in schema 1.x. |
| `NOT_FOUND` | `files undo` found nothing to take back: this computer has no restore, it does not know the ID of `--run-id`, or the files of that run were taken back before. `error.message` tells the last case from the others. The hosted commands give the same code; see below. |
| `CANCELLED` | A person or a program stopped a `files` run. `data` says how far it came, and the same command goes on from there; an `undo` goes on with `--run-id` and the `runId` in `data`. Additive in schema 1.x. |

### One run of the package managers at a time

Only one run of a user uses the package managers at a time. `capture`, `apply`, `verify`, `plan`, `rebuild`, `restore`, `rollback`, `native`, `schedule run`, `scan`, `updates`, `saves keep`, `saves refresh`, `saves undo` and `install-updates` wait while another run of the same user uses them. This holds for the app, the terminal and the scheduled check, also when they have different state folders.

- A command that waits sends the [`waiting` event](event-contract.md#waiting-event). Without `--events jsonl` it writes one line to stderr, when stderr is a terminal. There is no time limit, except beside an installer that does not end. Until the wait ends, the command has changed nothing, so a client or a person can stop it. An `apply`, `rebuild`, `restore` or `rollback --confirm` whose client was closed meanwhile does not start: it fails with `INTERNAL_ERROR`.
- **No command waits for `updates`.** A command that finds `updates` at work stops it, and starts within two seconds. `updates` itself waits like the others, stops nobody, and lets a waiting command go first.
- `schedule run` waits at most one hour. See [`schedule run` response](#schedule-run-response).
- `restore` waits only when the manifest has something to restore, and without `--enable-restore` only when it asks a package manager where the settings of `configCaptures` go. `plan --target` never waits, because it starts no package manager.
- The lock is the file `package-managers.lock` in `%LOCALAPPDATA%\Endstate` on Windows, and in `~/.local/share/endstate` on Linux and macOS. No setting moves it: not `ENDSTATE_STATE_ROOT`, and no XDG variable. A command that waits also holds `package-managers.wanted` in the same folder, and `updates` ends when it sees that. The system frees both when a process ends, also when the process was killed. Do not delete the files.
- When the engine cannot use `package-managers.lock`, the command goes on without it. When it cannot use `package-managers.wanted`, the command waits until `updates` has ended.

#### An installer that does not end

An installer can run for long, wait for an answer that nobody gives, or go on when somebody ends the run that started it. The free lock then does not say that nothing works. So `install-updates` names its installer in `installer-running.json` beside the lock, from directly before its start, or from the permission window that Endstate opens itself, to its end. `rollback --remove-apps` names its uninstaller there in the same way, with `action` `remove`, and everything in this section holds for it too. An update that was cut off before that removal stays in the same file as `earlier`. When it ends its wait, the file stays. `apply` names none of its installers there.

- While the installer runs, every command of the list above waits, also when the lock is free. Its `waiting` event names the app and `since`.
- When the installer is ten minutes old, the command fails with `INSTALLER_RUNNING` and has started nothing. A command that starts later fails at once, and so does `install-updates --dry-run`.
- `scan` goes on. On Windows it then starts no package manager: `winget`, `msstore` and `chocolatey` are `failed` with the reason `installer_running`, and the apps come from the uninstall list alone. `saves list` needs no package manager and works.
- An installer whose process has ended blocks nothing, whatever the file says. When the system cannot say whether it is the same process, it counts as running.
- Endstate ends no installer. The person answers its window, or waits. A large app can take long.

**Limits:** After its package manager has ended, an installer counts only when the list of processes showed that it belongs to it, and when it works from a folder for temporary files, a store of installers, or is Windows Installer. One that works from any other folder, or that starts and hands over between two looks, is not seen.

**Not covered:** a package manager that a person starts outside Endstate, and a run of another user of the same computer. `native` changes packages as the administrator, who is another user.

### Internal disposable validation mode

The workflow-only validation mode is activated by the exact environment pair
`ENDSTATE_TESTMODE=1` and `ENDSTATE_ROOT=<validated disposable root>`. It is not
an end-user CLI capability and has no public flag. The executable accepts only
`capture`, `plan`, `apply`, `rebuild`, `restore`, `verify`, and `revert` while
active. Help remains data-only; every other command is rejected before its
handler or any production package/backend factory can run.

Every valid active-mode success and failure envelope includes `testMode`
immediately before `data`. The object exposes scenario identity only. It never
contains the disposable root, nonce, package source, original environment
values, or other authority-bearing data. Paths beneath the disposable root in
ordinary command results are rendered as `$ENDSTATE_ROOT/...`. Invalid
activation emits `TESTMODE_INVALID` without a `testMode` claim because trusted
descriptor identity was not established.

### Command Warnings

`capture`, `plan`, `apply`, `restore`, and `verify` MAY include an additive `data.warnings` array. Each warning has this stable shape:

```json
{
  "code": "store_source_unavailable",
  "message": "Microsoft Store source is unavailable; continuing with available sources.",
  "driver": "winget",
  "source": "msstore"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `code` | string | Yes | Stable machine-readable warning code |
| `message` | string | Yes | Human-readable explanation |
| `driver` | string | No | Stable driver name related to the warning |
| `source` | string | No | Stable WinGet source related to the warning (`winget` or `msstore`) |
| `ref` | string | No | Package reference related to the warning |
| `moduleId` | string | No | Config module ID related to the warning. Additive in schema `1.0`. |
| `target` | string | No | The target of the restore item that the warning is about, letter for letter as in `target` of `restoreItems[]`, of the `results[]` of `restore` and of the `restore-item` event. `restore_entry_beside_module` has it. Additive in schema `1.0`. |
| `terminalHint` | string | No | The option that changes the outcome, for a person at a terminal. `only_settings_left_out` has it, and so have `left_out_joined`, `uncertain_match`, `uncertain_match_left_out`, `earlier_settings_kept`, `restore_entry_beside_module`, `restored_before_first_start`, the `config_not_carried` of `restore` that names another command and the `restore_entries_not_selected` that gives a number. Additive in schema `1.0`. |
| `undoCommands` | array of strings | No | The commands that take back a lasting right of the account, one line for a terminal each. `backend_setup_required` and `backend_setup_manual` can have it. Additive in schema `1.0`. |

An app shows `message` word for word. It does not show `terminalHint`, whose options its user never sees, but offers the same choice in its own way.

The defined warning codes are:

- `provenance_write_failed` (`apply`; for `rebuild` in `data.apply.warnings`; package-driver lanes): the run installed apps and could not write its history, so `rollback` does not know them. The message names the folder. The Nix, Homebrew and Flatpak lanes give the error `PROVENANCE_WRITE_FAILED` instead. It does not change the outcome. Additive in schema `1.0`.
- `optional_driver_unavailable`: an optional driver could not participate; independent available lanes continue. In `capture` it says that the driver is not installed, so nothing is missing. When its list fails, the code is `capture_source_unavailable`.
- `possible_duplicate`: different package drivers report or declare the same qualifying display name. Every entry remains present and independently routed.
- `module_catalog_unavailable` (`capture`): no config module catalog could be reached, so the capture records installed apps but none of their settings. Emitted when no repo root resolves; a catalog that loads but contains no modules is a correctly configured install that matched nothing and does NOT warn, and an unreadable catalog is a hard `CAPTURE_FAILED` rather than a warning. Not emitted under `--sanitize`, which opts out of config modules deliberately.
- `source_inventory_unmapped` (`plan`, `apply`, `verify`): `sourceInventory` packages that nothing explains on this system: no module, package catalogue entry, `leftBehind` note, suggestion or dependency section. The message ends with the package list.
- `source_inventory_dependencies` (`plan`, `apply`, `verify`): `sourceInventory` packages that the capture filed under a library, font or debug section (see `sourceInventorySections`). Other programs pull these in, so the engine does not install them by name. The message ends with the package list. It is advisory: it does not make the outcome `partial`.
- `restore_filter_unknown_module` (`verify`): an entry of `--restore-filter` names no module of the catalog, so it scopes no check. The reserved word `_manifest` is no such entry. The `moduleId` field carries the entry. Entries are checked against the full catalog, not the platform-filtered one. Not emitted when the catalog cannot be loaded or is empty.
- `restore_entries_not_selected` (`plan`, and `apply`, `restore`, `rebuild` with restore enabled): `--restore-filter` left out restore entries that belong to no module of the catalogue. One warning gives their number and the modules that they name, and says which of their files stay in the setup; its `terminalHint` says that `_manifest` selects them. An entry whose file the setup does not have does not count. For each module with settings of an older save that a restore leaves alone, also a part of one entry, a warning with `moduleId` names them and gives the reason. `plan`, `apply`, `restore` and `rebuild` on Linux and macOS give such a warning also without the option, for entries that do not run on this system (see *An entry that its module does not know*). A run with one of these warnings did not restore everything, also when its status is a success. See *Which restore entries a filter selects*.
- `restore_entry_beside_module` (`apply`, `restore`, also as a dry run; for `rebuild` in `data.apply.warnings`): a restore entry that names no module meets a place of a module that the same run restores, so it was not written. One warning per entry: `message` names its target, and `target` has it for a client. The item of the entry with this target is `failed` with the `reason` `target_collision`. `terminalHint` gives the option that restores it, says that the option writes every entry that names no module, and gives the order of the undo. It is absent for an entry whose `source` lies in the folder of a module. Additive in schema `1.0`; see *An entry beside a module in a restore*.
- `restored_before_first_start` (`apply`, `restore`, also as a dry run; for `rebuild` in `data.apply.warnings`): restore entries that name no module write into the profile of LibreOffice, and its settings file has no sign of a first start. They are written, and the first start can replace them. One warning names up to three targets and the number of the others, and asks for the start and another restore. `terminalHint` has the command that restores every entry that belongs to no app. The warning does not change the `outcome`. Additive in schema `1.0`.
- `network_path_not_checked` (`plan`, and `apply` and `rebuild` with `--dry-run`): the manifest has `verify` entries whose `path` or `command` leads to a network share. The message names each of these paths, and `networkPaths` lists them. See *Paths on a network share*.
- `restore_without_module` (`plan`): the file holds restore entries that name no config module, and `apply` with restore on would run them on this system, or on the system of `--target`. One warning gives their number and every destination as the file writes it: the target path, or the registry key and the value name. It never gives the saved value. Additive in schema `1.0`; see **Plan for Another System**.
- `only_settings_left_out` (`plan`, `apply`, `rebuild`): `--only` left out settings that belong to no app of the file, or settings of an older save that a restore leaves alone. The `moduleId` field carries the module to add to `--only`, or the one whose settings stay behind, and is absent when no ID brings them. `message` says in plain words what stays out and why. When an option brings these settings, `terminalHint` names it, and it is absent for settings that stay behind in any case. Additive in schema `1.0`; see **App-Subset Selection (`--only`)**.
- `home_manager_secrets_not_placed` (`plan`, `apply` and `rebuild` with restore enabled, and `apply --dry-run --show-left-out`; Linux and macOS): `homeManager.secrets` names secrets, but this run has no configuration for Home Manager that would place them: no `settings`, `config` or `flake`, and no selected config set that Home Manager places. Nothing of them comes. Not emitted when the filter leaves out `homeManager`, except with `--show-left-out` in a dry run of `apply`, where it is about the whole setup. Additive in schema `1.0`.
- `settings_need_a_look` (`plan`, `apply`, `restore`, also as a dry run; for `rebuild` in `data.apply.warnings`): settings come that can do harm on another computer, such as folder pairs, where a drive letter can be another disk, or that replace a login which the app has there. `message` says what the person has to look at or know before they use these settings, so show it before the run and after it. It comes from `secrets.withoutLogin[].setup` of the module that `moduleId` names, once for each such sentence. `plan` gives it when the save has the file. The other commands give it when they write the file, and not when the computer has the same file already, or one that differs only in what the rule leaves out of a save. The warning does not change the `outcome`. Additive in schema `1.0`.
- `store_source_unavailable`: Store enumeration failed, or gave only a part of its apps, while another selected source produced usable inventory. The save has that part.
- `winget_source_unavailable`: the same for the community source, also when Winget no longer has it or a policy forbids it.
- `winget_details_unavailable` (`capture`, `scan`): Winget gave its list of apps, and not the details of each one, which name the uninstall entries of a package. Winget counts as read. See **What failed (`capture`)**. Additive in schema `1.0`.
- `capture_source_unavailable` (`capture`): a source of installed apps failed, or gave only a part of its list, so apps of it are missing from the save. One warning per source: `driver` names it, and `source` is the `id` of its row in `discovery.sources[]` on Linux. A source that is not installed is no failure and gives none; only the community source of Winget is expected on each Windows, and has its own code. See **What failed (`capture`)**.
- `capture_cask_unreadable` (`capture`, `scan`; macOS): Homebrew lists casks that it cannot read. Nothing is missing from the save. See **What failed (`capture`)**. Additive in schema `1.0`.
- `settings_not_saved` (`capture`): settings of a module are on this computer, and at least a part of them could not be saved. One warning per module, which `moduleId` names. Additive in schema `1.0`; see **What failed (`capture`)**.
- `settings_catalog_unavailable` (`capture`): the catalogue of preferences could not be loaded, so the capture read no preferences although `--portable` or an earlier save asks for them. The save keeps the preferences of the earlier save, except the ones of an app that the run excludes.
- `settings_path_unavailable`, `settings_path_unreadable` and `settings_path_unsafe` (`capture`, in `discovery.warnings[]`; Linux): a settings file that Home Manager could carry was not captured, because its place could not be found, because it is there and could not be read, or because it is a link, no ordinary file or too large. One warning per file; the message names no path. The capture goes on.
- `settings_content_unsupported` (`capture`, in `discovery.warnings[]`; Linux): such a file has content that the reviewed rules of its format do not allow in a save, so it was not captured.
- The other `settings_` codes in `discovery.warnings[]` (`capture`; Linux) say why the settings of an app that is there cannot go through Home Manager. The reason lies in the catalogue and not on the computer:
  - `settings_adapter_excluded`: the review of the app decided against it.
  - `settings_adapter_unbound`: no module of the catalogue is connected to the reviewed entry.
  - `settings_adapter_missing` and `settings_module_mismatch`: a module names a reviewed entry that does not exist, or one that belongs to another module.
  - `settings_adapter_review_stale`: the entry changed after its review.
  - `settings_linux_variant_missing`: the module has no part for Linux.
  - `settings_package_mismatch`: no package of the catalogue connects the app with the module.
  - `settings_generation_missing`: the module does not have the generation of settings that the entry names.
  - `settings_target_mismatch`: the files of the entry are not those of the module.
  - `settings_target_excluded` and `settings_secret_boundary`: the module leaves out one of these files, or marks one as secret.
  - `settings_codec_unavailable` and `settings_content_policy_unavailable`: the engine does not know the format, or has no rules for what a save may hold of it.
  - `settings_strategy_unavailable`: the module restores the settings in a way that does not fit the entry.
- `snap_command_evidence_unavailable` (`capture`, in `discovery.warnings[]`; Linux): Snap gave some of its apps without a command that a person can start, so the capture left them out. Such an entry can be content for other apps, or snapd did not answer completely. One warning for all of them.
- `store_version_unpinned`: `capture --pin` omitted unreliable exact Store versions; one aggregate warning reports the affected count.
- `uncertain_match` and `uncertain_match_left_out` (`capture --update`): an installed app could be one of the save, or one that the save left out, and nothing proves it. It is not added, except a Chocolatey package that only has the name of an app of the save. `source` and `ref` name it. With `--exclude`, also in a new capture, `uncertain_match` says that the app in `source` and `ref` is left out, and that another one like it stays in the save. Additive in schema `1.0`; see **Leaving Items Out (`capture --exclude`)** and **Updating a Save (`capture --update`)**.
- `matched_by_likeness` (`capture --update`): the old uninstall entry is gone and the save took the only new entry with the same name apart from the version and the same publisher. `source` and `ref` name the installed app. Additive in schema `1.0`.
- `excluded_same_app_left_out` (`capture --exclude`): an app left the save although `--exclude` does not name it, because it is the same installation as one that it names. `source` and `ref` name it, and the message names both. Additive in schema `1.0`; see **Leaving Items Out (`capture --exclude`)**.
- `manual_text_dropped` (`capture --update`): Homebrew brings an app now that the save had as an app without a package, and the save had a text of a person in `manual` (`launch`, `instructions` or `fallback`). The row of a package has no `manual`, so the save no longer has the text. The message names the fields and never repeats a text, because nobody can tell a password in words of a person. An earlier save that the person kept still has it. `source` and `ref` name the cask. Additive in schema `1.0`.
- `left_out_joined` (`capture --update`): an entry of `leftOut` is the same app as one that the save holds, which nobody could say when it was left out. The app stays in the save, and the entry leaves the list. The message names both, and `terminalHint` the option that leaves the app out. `source` and `ref` name the app of the save. The warning comes once, with the update that joins the two. It does not come for a package that the person left out and that only shares an uninstall entry with the app of the save: that choice stays in `leftOut`. Additive in schema `1.0`; see **Updating a Save (`capture --update`)**.
- `apps_wait` (`plan`, `apply`, `rebuild`, `restore`, `verify`): the save holds [apps that wait](#an-app-that-waits). The run leaves them alone: it does not install them and does not check them. The message names them, and says of each one which entry it can be when the save has a name or a key for that entry. It says what the save holds and what the run did, and nothing about a later save. `error.message` never repeats it, nor any other warning about the save: such a text has names that the maker of the save chose, and an error reads as words of Endstate. Additive in schema `1.0`.
- `pinned_version_kept` and `pinned_version_dropped` (`capture --update`): the save holds a version of an app, and this computer has another one or has it from another package manager. The code says what the save has now. `source` and `ref` name the installed app. Additive in schema `1.0`; see **Updating a Save (`capture --update`)**.
- `earlier_settings_left_out`, `earlier_settings_kept`, `earlier_settings_unchecked` and `earlier_settings_not_found` (`capture --update`): the earlier save has settings that Endstate does not save now, cannot check, or did not find on this computer. The code says what the new save has. `moduleId` names the module, and is absent for settings that name none. Additive in schema `1.0`; see **Updating a Save (`capture --update`)**.
- `kept_only_replaced` (`capture --update`): the run read a module anew, and a file that Endstate only keeps has other bytes than in the earlier save. The new save has the new file. One warning for each module, which `moduleId` names. Additive in schema `1.0`; see [Files kept for reference](#files-kept-for-reference).
- `config_not_carried` (`plan`, `apply`, `rebuild`, `verify`, `capture`): configuration of the setup that the result does not have. On another system or for a module without entries for this one, see **Cross-OS Bundles**. In `capture --update`, the new save has no `restore` entry whose source is not a plain path in the folder of the setup; one warning names the first ten of them, together with the files for Home Manager that it leaves out for the same reason. See **Updating a Save (`capture --update`)**. `capture` gives this warning too when it leaves out a `homeManager.config` for that reason. Another warning names each file for Home Manager that the new save names by a plain path and does not hold, the first ten of them. Endstate looks for such a file only in the save. Until the save has it, `apply` with `--enable-restore` and `rebuild` can stop with `INSTALL_FAILED` before they install anything. In `plan`, `verify`, and `apply` and `rebuild` with restore enabled (Linux and macOS), one warning names the files for Home Manager whose source in an archive is not a plain path, each with its target and its source, the first ten of them. The run leaves them out and goes on with everything else. A plain path without its file in the archive gives no such warning. A run that does not select the `homeManager` configuration does not give this warning.
- `settings_files_in_part` (`capture` on Linux; `plan`, also with `--target`, `apply`, `restore` and `rebuild` of a save from Linux, also as a dry run; for `rebuild` in `data.apply.warnings`): the save has no settings of some apps, or only a part. One warning for all apps, without a `moduleId`. `capture` names those whose other settings Endstate cannot save on Linux. The other commands name each app that the capture named as without its settings, for whatever reason, from `missingSettings` in the save. The message names them, says that the list can lack an app, and asks the person to copy these settings. With `--only` it names only what this option takes. It does not change the outcome. Additive in schema `1.0`; see **Settings files of another system**.
- `pin_not_supported` (`capture`; Linux, macOS): `--pin` was given, but Nix, Homebrew and Flatpak cannot install an exact version, so the save holds no `version`. Additive in schema `1.0`; see **Version capture and pinning**.
- `home_manager_collision_check_incomplete` (`apply --dry-run`): the configuration that the engine renders has a recursive declaration or no parent configuration metadata, so preview compared other owners only with the evaluated Home Manager targets. Apply builds the activation and checks its exact files before any settings writer runs. For an input with no parent configuration metadata, neither preview nor apply sees its `dconf.settings` keys. The warning never blocks the preview or changes a row's status. Additive in schema `1.0`.
- `home_manager_not_evaluated` (`apply --dry-run`; for `rebuild --dry-run` in `data.apply.warnings`): the setup brings its own Home Manager configuration (`homeManager.flake` or `homeManager.config`), or `homeManager.settings.files` names a file on a network share, and the dry run did not evaluate it. So neither the configuration nor the captured settings that go into the same activation were checked against each other or against other owners. Exactly one warning per run, in place of `home_manager_collision_check_incomplete`. It does not come when a filter leaves the configuration out or when the person has a Home Manager configuration of their own. Additive in schema `1.0`.
- `include_outside_setup` (`plan`, also with `--target`; `apply`, `restore`, `rebuild`, `verify`; for `rebuild` in `data.apply.warnings`): an `includes` entry brought at least one file from outside the folder of the setup. The message names each of these files by its full path, also a file that another include names and one that a link in the folder leads to. The files are loaded and count as a part of the setup. Exactly one warning per run. A client that shows a setup before it runs shows this message. Additive in schema `1.0`.
- `profile_path_pending` (`apply --dry-run`, for `rebuild --dry-run` in `data.apply.warnings`; Linux, macOS): the links to the managed commands in `~/.local/bin` are out of date, and the live run updates them. Nothing is wrong.
- `backend_setup_required` (`plan`, `apply`, `verify`; Linux, Windows): programs need a backend that does not work on this computer. `driver` names it: `nix` on Linux, `chocolatey` on Windows. An apply with `--bootstrap-backends` can set it up. When the setup gives the account a lasting right, `undoCommands` is a list of the commands that take it back, one line for a terminal each; this holds for `backend_setup_manual` too, and the field is absent otherwise. `apply` reports it when neither `--bootstrap-backends` nor `--no-bootstrap` is given. Additive in schema `1.0`; see **One-Time Backend Setup on Linux** and **One-Time Setup of Chocolatey on Windows**.
- `backend_setup_manual` (`plan`, `apply`, `verify`; Linux): the same, on a host where this process cannot run the setup. The message ends with the command for a terminal. Additive in schema `1.0`.
- `backend_setup_cancelled` (`apply`; Linux, Windows): the person closed the authorization window. Additive in schema `1.0`.
- `backend_setup_not_authorized` (`apply`; Linux, macOS, Windows): on macOS, the window for the password of the Mac got none, so Homebrew was not set up, and its apps were skipped. On Linux, authorization was refused, or nothing on the host could ask for it. KDE reports a closed window this way too. The message ends with the command for a terminal. On Windows, a rule of the organisation does not allow the setup. Additive in schema `1.0`.
- `backend_setup_blocked` (`apply`; on Windows also `plan` and `verify`): something comes before the setup, and the message says what. On Linux it is a staged or downloaded system update. On Windows it is a missing Winget, or a Chocolatey that is there and does not answer. The engine asked for no authorization. Additive in schema `1.0`.
- `backend_setup_failed` (`apply`; Linux, Windows): the distribution's repositories did not offer the packages, the setup step failed, SELinux refused the rules of the official installer, or the backend did not answer after it. Additive in schema `1.0`.
- `input_provenance_unavailable` (`capture`): a package, or the Home Manager declaration, was left out because it has no address that a setup file can carry. Either no portable source is known, or Endstate recognises a password or a token in the address (as user information before the host, or in the query or the fragment). It does not recognise a token in the path. The message names the package or the part of Home Manager and never the address. Of recorded Home Manager settings only the named program, file or field is missing. A plain user name such as `git@` is no login. In an address with `http` or `https`, also as in `git+https`, a name that stands alone before the host is one, unless it is `git` or equals a part of the path, also as `~name`. `capture --update` also leaves out what the existing manifest holds with such an address, unless this computer gives an address without a login. The capture is then `additiveOnly`.
- `config_secret_scope_conflict` (`capture`): a module's registry capture entry overlaps the module's own secret declaration, so capture skipped that entry and captured the module's other settings. One warning per affected module; `moduleId` names the module, and the same message appears in that module's `configModules[].warnings`. Additive in schema `1.0`.
- `desktop_settings_not_read` (`capture`; Linux): GNOME Shell or Plasma is installed, but the capture runs outside a graphical session (neither `WAYLAND_DISPLAY` nor `DISPLAY` is set), as over ssh or from a TTY, so it holds no desktop settings. A capture from any graphical session, also one of another desktop, does not give it. At most one per capture, and none for a capture with `--only`. Additive in schema `1.0`.
- `setting_conflict` (`apply`, `restore`, `rollback`; Linux): the command first undid an interrupted restore, and kept a desktop setting that changed after it. One warning per setting, which names it. A dry run gives the same warning when a live run would keep the setting. A command that is refused or fails after this recovery names the setting in `error.message` too. On its own it is advisory. The command does not write that setting itself, see "Interrupted restore"; for an inline `restore` entry that would write it, a second warning with this code says that its target is not restored, and holds the cause and the next step. Additive in schema `1.0`.
- `setting_write_failed` (`rollback`): app preferences could not be written back. One warning per app, file and cause; `moduleId` names the app, and the message holds the preferences, the file or registry key, the cause and the next step. When the value changed in the meantime, the code is `setting_conflict`. Additive in schema `1.0`.
- `app_running` (`rollback --remove-apps --dry-run`): a picked app is open, or Endstate cannot tell, and `message` says which. It refuses nothing. `driver` and `ref` name the app. Additive in schema `1.0`.
- `removal_unknown` (`rollback --remove-apps`): an app is still in the list of its package manager, or the list gave no answer, and its uninstaller may still be open. `driver` and `ref` name the app, which is in `failedRefs` too. `message` also names the apps whose removal did not begin. Additive in schema `1.0`.
- `removal_failed` (`rollback --remove-apps`): an app was not removed, or only one of its copies, and `message` gives the reason as far as Endstate knows it. `driver` and `ref` name the app. Additive in schema `1.0`.
- `uninstaller_open` (`rollback --remove-apps`): an app is gone, but its uninstaller did not end within the time limit and is still open. `driver` and `ref` name the app, which is in `removedRefs`. Until the uninstaller ends, other commands that need the package managers start nothing. Additive in schema `1.0`.
- `package_left` (`rollback`): an app or a package stays. With `driver` `winget` or `chocolatey` it is an app that the run added: an undo leaves every one of these, and `terminalHint` has the command that shows what its removal can delete. With `--remove-apps all` it is an app that a later setup added again. On Linux and macOS, the undo leaves a package because nothing shows that the setup installed it. With `driver` `flatpak` it is a Flatpak app whose installed copy could not be attributed to the setup, and preview gives the same warning. With `driver` `brew` it is a Homebrew package that is from another tap than the one of the run, or whose tap Homebrew does not name although it answers. When Homebrew does not answer, the package is in `failedRefs` instead. `message` gives the reason. Preview does not ask Homebrew, so it does not have this one. `ref` names the package. Additive in schema `1.0`.
- `interrupted_restore_undone` (`apply`, `restore`, `rollback`; for `rebuild` in `data.apply.warnings`): the command first undid what it could of an interrupted restore, and its own results do not list what that changed back. One warning names every file, registry value and desktop setting that has its earlier state again. In a dry run it names the ones that a live run would change back, and says that the preview shows them as they are now. A command that is refused or fails after this recovery says it in `error.message` too, also when the recovery itself stopped part way. It is advisory. Additive in schema `1.0`.
- `additions_unread`, `additions_gone`, `additions_not_carried`, `additions_refused`, `additions_limit`, `additions_shop_asked` and `additions_are_programs` (`capture`, `plan`, `apply`; for `rebuild` in `data.apply.warnings`): see [the extensions and tools of a person](#what-a-person-added-to-an-app-additions). Additive in schema 1.x.
- `skip_package_shared`, `skip_replacement_conflict` and `skip_name_unused` (`plan`, `apply`, `verify`; for `rebuild` in `data.apply.warnings`): what a skip of the [choices file](#cross-os-bundles) did beside leaving out its app. Another app still installs the package, a chosen replacement is the package of an app that is left out, or the skip reached no app.
- `restore_stopped_early` (`apply`, `restore`, `rollback`, `revert`; for `rebuild` in `data.apply.warnings`): an earlier restore stopped before it finished. One warning per restore, in the first live command after the stop and in each dry run before it. The message names the run, each target that may be unfinished, and the next step. It also names a registry value that cannot be undone, with the copy of its earlier value, and records that are damaged or of a newer Endstate, with their folder. A command that fails says it in `error.message`. It is advisory; see "Restores that stopped early". Additive in schema `1.0`.
- `recovery_required` (`apply`, `restore`, `rollback`): an interrupted restore that cannot be undone yet holds a target of the command. For an inline `restore` entry (Linux), which was not restored, the message holds the target, the cause and the next step. For an app's preferences, which were not written or not undone, there is one warning per app and interrupted restore: `moduleId` names the app, and the message holds the preferences, the cause and the next step. When the record of an interrupted restore does not say what the restore wrote, every preference waits, and the message names the folder of the record. In a rollback the message also names the packages that stay with the app. Additive in schema `1.0`.

For `plan`, `apply`, and `verify`, `possible_duplicate` is an advisory ownership warning based only on routed, non-manual per-package entries. Two entries qualify when their resolved driver names differ and their non-empty explicit manifest `displayName` values are equal after trimming outer whitespace and case-insensitive comparison. Refs, IDs, versions, inferred or backend-detected labels, substrings, punctuation normalization, and fuzzy similarity are not duplicate evidence. Whole-set realizer and manual entries do not participate.

Warnings follow manifest order. Each later colliding entry produces at most one warning whose `driver` and `ref` identify that later entry. The warning never deduplicates, reroutes, blocks, or changes an item status, reason, action, summary count, generation, rollback owner, or fallback behavior. `apply --only` considers only the selected entries. When there are no warnings, `warnings` is omitted.

`rebootRequired` is a successful item fact, not a warning.

#### Hosted Backup error codes

These codes are produced exclusively by `endstate backup *` and `endstate account *` commands. Only `NOT_FOUND` also comes from `files undo`, with the meaning above. Their precise HTTP-status mapping is locked in `hosted-backup-contract.md` §7, §11.

| Code | Description |
|------|-------------|
| `AUTH_REQUIRED` | The hosted-backup session is missing or expired. Run `endstate backup login`. |
| `SUBSCRIPTION_REQUIRED` | An active Endstate subscription is required for backup writes. Read paths remain available during `grace` and `cancelled` states. |
| `NOT_FOUND` | The requested backup or version does not exist (or is owned by a different user — server returns 404, not 403, to avoid existence leaks). |
| `RATE_LIMITED` | Backend rate limit hit. Honour the `Retry-After` hint where present. |
| `BACKEND_ERROR` | Backend returned 5xx after the engine's bounded retries; transient infrastructure issue on Endstate's side. |
| `BACKEND_UNREACHABLE` | Engine could not reach the configured `ENDSTATE_OIDC_ISSUER_URL` (DNS / TCP / TLS / timeout). |
| `BACKEND_INCOMPATIBLE` | The configured backend does not advertise the required `endstate_extensions` discovery block (or advertises KDF parameters below the v1 floor). |
| `STORAGE_QUOTA_EXCEEDED` | The user's hosted-backup storage quota would be exceeded by the operation. |

---

## Command: `capabilities`

Returns CLI capabilities for handshake/compatibility checking.

```powershell
endstate capabilities --json
```

### Response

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
      "capabilities": {
        "supported": true,
        "flags": ["--json"]
      },
      "apply": {
        "supported": true,
        "flags": ["--manifest", "--expect-manifest-hash", "--dry-run", "--show-left-out", "--enable-restore", "--restore-filter", "--restore-target", "--only", "--bootstrap-backends", "--no-bootstrap", "--json", "--events"]
      },
      "verify": {
        "supported": true,
        "flags": ["--manifest", "--json", "--events"]
      },
      "capture": {
        "supported": true,
        "flags": ["--profile", "--out", "--name", "--driver", "--sanitize", "--update", "--include-runtimes", "--include-store-apps", "--exclude-store-apps", "--minimize", "--manifest", "--json", "--events", "--pin", "--only", "--exclude", "--without-kept", "--share"]
      },
      "plan": {
        "supported": true,
        "flags": ["--manifest", "--choices", "--only", "--restore-filter", "--show-left-out", "--target", "--json", "--events"]
      },
      "catalog-plan": {
        "supported": true,
        "flags": ["--bundle", "--json", "--events"]
      },
      "restore": {
        "supported": true,
        "flags": ["--manifest", "--restore-filter", "--restore-target", "--json", "--events"]
      },
      "rebuild": {
        "supported": true,
        "flags": ["--from", "--confirm", "--dry-run", "--no-restore", "--restore-filter", "--restore-target", "--bootstrap-backends", "--no-bootstrap", "--json", "--events", "--only"]
      },
      "report": {
        "supported": true,
        "flags": ["--run-id", "--latest", "--last", "--json"]
      },
      "doctor": {
        "supported": true,
        "flags": ["--json"]
      },
      "scan": {
        "supported": true,
        "flags": ["--manifest", "--json", "--events"]
      },
      "updates": {
        "supported": true,
        "flags": ["--json", "--events"]
      },
      "version": {
        "supported": true,
        "flags": ["--json"]
      },
      "profile": {
        "supported": true,
        "flags": ["--json"]
      },
      "bootstrap": {
        "supported": true,
        "flags": ["--json"]
      }
    },
    "features": {
      "streaming": false,
      "parallelInstall": true,
      "configModules": true,
      "profileInspection": true,
      "profileArchives": true,
      "additions": true
    },
    "platform": {
      "os": "windows",
      "drivers": ["winget", "chocolatey"]
    },
    "gitCommit": "a1b2c3d",
    "gitDirty": false,
    "bootstrapTimestamp": "2026-02-27T10:00:00Z"
  },
  "error": null
}
```

### Capabilities Data Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `supportedSchemaVersions` | object | Yes | Min/max supported schema versions |
| `commands` | object | Yes | Supported commands with flags |
| `features` | object | Yes | Feature flags |
| `platform` | object | Yes | Host OS and available package-manager drivers (host-dependent — see note) |
| `gitCommit` | string\|null | Yes | Short git SHA of HEAD, or `null` if git unavailable |
| `gitDirty` | boolean | Yes | `true` if working tree has uncommitted changes, `false` otherwise (defaults to `false` if git unavailable) |
| `bootstrapTimestamp` | string\|null | Yes | ISO 8601 UTC timestamp of last bootstrap, or `null` if not bootstrapped |

> **`platform` is host-dependent.** `platform.os` reflects the host operating system (`windows`, `linux`, `darwin`) and `platform.drivers` lists the supported package backends in deterministic registry order. Windows reports `{ "os": "windows", "drivers": ["winget", "chocolatey"] }`; Winget remains its default. Linux reports the Nix realizer, and macOS reports Nix plus the additive Brew driver. On a host with no implemented backend, `drivers` is an empty array (`[]`). Consumers MUST NOT infer that every advertised optional driver is currently installed.

`features.profileInspection` is an additive boolean. When true, `profile inspect <manifest-path> --json` is supported. Consumers MUST use this feature flag rather than probing a generic subcommand shape.

`features.profileArchives` is an additive boolean. When true, `profile validate` and `profile inspect` take a save as its archive (`.endstate` or `.zip`), and `plan`, `apply`, `verify` and `restore` use the files in it. A client can then give the archive to these commands, to `rebuild` and to `scan`, and needs no reader of its own. `profile list` does not list archives. `export-config` takes an archive too, and its `manifest.snapshot.jsonc` is then a copy of the archive, not of its manifest.

`features.desktopSettings` is an additive object. `supported` is true on Linux, and
`backends` lists the backends of this build, `gsettings` for GNOME and `kconfig` for KDE
Plasma. On other platforms `supported` is false and `backends` is `[]`. The object
describes the build, not the session: a session that is missing or of an unsupported
release is reported by the command that needs it. Consumers MUST treat an absent object
as unsupported.

`features.restoreFilter` is an additive object. When it is present, `--restore-filter`
limits everything that a restore writes, and `plan` and a preview list it in
`restoreEntries` and `settings[]` (see *Command: `plan`*). `manifestEntries` is the word
that selects what belongs to no module. Consumers MUST read the word from there, and MUST
treat an absent object as an engine without this limit.

`features.captureNames` is an additive boolean. When it is `true`, every answer of
`capture` has `modulesWithoutApp`, and `excludeId`, `names` and `moduleIds` at each app
(see *The same app in two answers*). A client that needs them asks here before the
capture. An absent value means `false`.

`features.additions` is an additive boolean. When it is `true`, a save names the extensions and
command-line tools that a person added, `plan` and `apply` answer for each, and `apply` and
`rebuild` have `--install-added`. An absent value means `false`.

`features.previewNetworkPaths` is an additive boolean. When it is `true`, `apply --dry-run`
has `networkPaths`, as `plan` has, and with `--show-left-out` it has the warning
`home_manager_secrets_not_placed` whatever the options select. A client that shows a setup for this
computer then needs no `plan` beside the preview. An absent value means `false`.

`features.personalFiles` is an additive object. When `supported` is true, the engine has
the `files` commands (see *Command: `files`*). `commands` lists the subcommands and
`places` the words that `--only` takes. Consumers MUST treat an absent object as an engine
without these commands.

`features.hostedBackup.providerKind` is an additive string with one of two
values: `endstate-cloud` for the normalized managed issuer, or `self-hosted`
for every other effective issuer. Consumers MUST fail closed for managed-only
offers when the field is absent or unrecognized.

---

## Command: `version`

`endstate version` and `endstate --version` print one line, `endstate <version>`. With `--json` they give the standard envelope with `command` `version`, and `data.version` equals `cliVersion`.

`--version` belongs to no other command, which refuses it as an unknown option. Engines without `version` in `capabilities` print the usage text for `--version` and exit with 0, so a script must check the form of the line. A client that needs more than the version uses `capabilities`.

---

## Command: `profile inspect`

Inspects one save, or one manifest, without evaluating the current machine:

```powershell
endstate profile inspect ./workstation.endstate --json
endstate profile inspect ./manifest.jsonc --json
```

The standard envelope retains `command: "profile"` and schema 1.x. On success, `data` has this shape:

```json
{
  "profile": {
    "name": "workstation",
    "capturedAt": "2026-07-30T12:00:00Z",
    "sourceSystem": "windows",
    "manifestVersion": 2,
    "manifestPath": "C:\\Profiles\\workstation\\manifest.jsonc"
  },
  "summary": {
    "appCount": 1,
    "settingsRowCount": 1,
    "verifiedSettingsAppCount": 1,
    "unidentifiedSettingsRowCount": 0
  },
  "apps": [
    {
      "id": "app:obsidian-obsidian:1",
      "manifestAppId": "obsidian-obsidian",
      "displayName": "Obsidian",
      "packageRefs": ["Obsidian.Obsidian"],
      "hasSettings": true
    }
  ],
  "settingsApps": [
    {
      "id": "settings:app:obsidian-obsidian:1",
      "displayName": "Obsidian",
      "associationStatus": "included",
      "ownerId": "app:obsidian-obsidian:1",
      "appId": "app:obsidian-obsidian:1",
      "appIncluded": true,
      "packageRefs": ["Obsidian.Obsidian"],
      "moduleIds": ["obsidian"],
      "candidateAppIds": ["app:obsidian-obsidian:1"],
      "capturedEntryCount": 3,
      "settingIds": []
    }
  ],
  "warnings": []
}
```

`profile.name` and `profile.capturedAt` are nullable strings; `manifestVersion` is an integer and `manifestPath` is the path that the command was given. `capturedAt` uses non-empty manifest `captured`, then sibling metadata `capturedAt`, then null; a conflict can emit a diagnostic warning without changing precedence. All summary values and `capturedEntryCount` are non-negative integers. `apps`, `settingsApps`, `warnings`, `packageRefs`, `moduleIds`, and `candidateAppIds` are always present and non-null.

`profile.sourceSystem` is an optional string: `windows`, `linux` or `darwin`, the system that the save is from, or that its packages are for. It is what the save itself records, `captureOs` in the manifest or `os` in `metadata.json`. The field is absent when the two differ or name another system. A save that records neither has the field only when each of its apps, also an excluded one, has refs for one and the same system. The value is then the system that these packages are for: a manifest that a person wrote on a Mac with only Windows packages gives `windows`, and one for two systems gives no field. A save that `capture --update` brought up to date on another system reports that system, because the save then records it, and entries from the system before can still be in it. So a client MUST NOT take the field for the origin of each entry.

`apps[]` entries include opaque unique `id` plus raw `manifestAppId`. They have `maker` and `icon` by the rules of [`plan`](#command-plan), when the folder `app-looks` lies beside the manifest. Before presentation sorting, `id` is `app:<case-folded-manifest-app-id-or-unnamed>:<one-based-occurrence-among-that-case-folded-id-in-resolved-manifest-order>`. `associationStatus` is exactly `included`, `not_in_profile`, `ambiguous`, or `unresolved`. Each owned module selects one verified owner-ref tier: `configCaptures[].sourceInstance.evidence.ref`, successfully verified embedded snapshot refs, then trusted-catalog refs for that already-owned module. The first non-empty tier wins; lower tiers cannot add candidates or override it. Selected refs are trimmed, case-insensitively deduplicated, and sorted. An Apps candidate exactly case-insensitively intersects selected refs: one is included, multiple ambiguous, zero with refs not-in-profile, and no refs unresolved.

`ownerId` is non-null only for included/not-in-profile; `appId` is non-null only for included; `appIncluded` is true iff included; and `candidateAppIds` is the single Apps row `id` for included, sorted Apps row IDs for ambiguous, and empty otherwise. Settings row IDs are `settings:<app-row-id>` for included, `settings:<absent-owner-key>` for not-in-profile, and `settings:module:<canonical-module-key>` for ambiguous/unresolved. An included `ownerId` is its Apps row `id`; an absent-owner key is `package:` plus the complete sorted case-folded selected-ref set joined by `|`, and modules group only when this whole key is identical. Only `included` can make `apps[].hasSettings` true. `included` and `not_in_profile` contribute to `verifiedSettingsAppCount`; `ambiguous` and `unresolved` contribute to `unidentifiedSettingsRowCount`.

Portable settings (top-level `settings[]`, written by `capture --portable`) count as ownership too, in v1 and v2 manifests. Each distinct `(appId, moduleId, id)` adds one to its module's `capturedEntryCount` and its `id` to the row's `settingIds`. The owner refs of such a module are the `refs` values of the manifest app whose `id` equals the setting's `appId`, taken from the unfiltered apps so that a setting for a root-excluded app reads `not_in_profile`; they join the first owner-ref tier with any capture evidence refs, and root `excludeConfigs` does not remove them because apply does not filter portable settings by it. Such a module's candidates are the included Apps rows whose manifest app ID one of its settings names, not the rows whose refs intersect, so two apps that share a ref do not make it `ambiguous`. `settingIds` is sorted, deduplicated and never null; it is empty for a row without portable settings and never carries values.

Ownership canonicalizes module IDs by trimming whitespace, lowercasing for comparison, and stripping one leading `apps.`; it unions and deduplicates all applicable saved-profile sources. V2 sources are `configCaptures[].moduleId` and `legacyConfigLanes[].moduleId`; v1 sources are `restore[].fromModule`, `configModules[]`, sibling `metadata.json.configModulesIncluded[]`, and the first segment after `configs/` in restore `source`. The trusted current catalog can enrich already-owned modules with labels and verified package refs but cannot create ownership or run matchers. Root-only exact `exclude` package refs, of any platform, apply to Apps and root-only `excludeConfigs` to ownership; included exclusions are ignored.

Apps display names use captured app `displayName`, first sorted package ref, then humanized manifest app ID. For a Homebrew cask or a package of a Homebrew tap whose `displayName` is absent or only its token, its reference or its ID, [its name](#the-name-of-a-homebrew-cask) comes first. Settings display names use verified snapshot `displayName`, trusted-catalog `displayName`, associated app `displayName`, first sorted verified package ref, then humanized canonical module key. App package refs include all non-empty trimmed `refs` values, deduplicated and sorted; a settings row's package refs are the sorted union of its contributing modules' selected verified owner refs. For v2, `capturedEntryCount` sums `payloadManifest.length` once per distinct `captureId` (manifest validation guarantees uniqueness; counting deduplicates defensively) and counts restore entries bound to a legacy lane `legacyCaptureId`; for v1 it counts distinct restore entries attributed by `fromModule`, falling back per entry to `configs/<module>/...`. Metadata-only/configModules-only ownership is zero; grouped rows sum without double counting.

Apps/settings rows sort by case-folded display name then row ID; package/module/candidate arrays by case-folded value then original value; warnings by code then message. Each warning has `code`, engine-authored `message`, and `impact`, where impact is exactly `diagnostic` or `inventory_incomplete`.

`sourceInventory` is the one of the setup: an object with a list of package names for each package manager. It is absent when the setup has none.

The command accepts the path of a save (`.endstate` or `.zip`) or of a manifest, and installs and restores nothing. For a save that it can read, it gives the same as for the manifest among the unpacked files, except for `profile.manifestPath`. It unpacks a save below the state folder of Endstate and removes the unpacked files before it answers. The includes of a manifest must be relative `.json`, `.jsonc`, or `.json5` files within the root manifest directory; absolute, extensionless/profile-name, directory, bundle, and escaping includes fail with `MANIFEST_VALIDATION_ERROR` and are never extracted. A missing path is a structured usage failure, never a panic or human-only stdout result. Missing, malformed, and invalid manifests use the existing `MANIFEST_NOT_FOUND`, `MANIFEST_PARSE_ERROR`, and `MANIFEST_VALIDATION_ERROR` errors, respectively. For a save the command has the errors of `plan`, and those of the unpacking: `INTERNAL_ERROR` with `detail.reason` `not_enough_space` or `name_too_long`, `MANIFEST_PARSE_ERROR` with the message "Endstate could not unpack this save.", and `MANIFEST_CHANGED` when the file changed while the command read it.

`data.personalFiles` is present when the setup was saved together with files on a disk. It holds `disk` and `folder` (names, no paths), `runId`, `files`, `bytes` and `date`. It says what was chosen on the old computer. It does not say that the files arrived on the disk or on this computer. The copy that has this `runId` in its `runIds` in `files places` is the one that the setup speaks of. That copy can have gone on since then, so its numbers and its date come from `files places` and not from the setup. `disk` and `folder` are for a person to read: another disk can have both names.

---

## Command: `files`

Takes the files of a person along on a disk. The commands never change, move or delete an original on the old computer, and never replace a file on the new one.

```bash
endstate files places [--path <folder>] [--quick] --json
endstate files scan [--only documents,pictures] [--add <folder>]... --json
endstate files copy --disk <disk> [--disk-id <id>] [--only <places>] [--add <folder>]... [--setup <file.endstate> | --setup-record <file.endstate>] [--dry-run] --json
endstate files restore --from <copy> [--disk-id <id>] [--to same-folders|own-folder] [--only <places>] [--dry-run] --json
endstate files undo [--run-id <id>] [--dry-run] --json
```

The places are `desktop`, `documents`, `pictures`, `music`, `videos`, `downloads` and `added`. `added` stands for the folders of `--add`. An `--add` that names one of the usual folders selects that place. Without `--only`, `scan` and `copy` take all but `downloads`, and `restore` takes all that the copy holds. An option that a subcommand does not have, an unknown place and an empty value give `MANIFEST_VALIDATION_ERROR` before anything happens.

`--disk-id` is the `id` that `files places` gives the disk. For `restore` it is the disk whose `path` holds the folder of `--from`. The engine compares it when the run starts and right before the run writes: before its first note on this computer, and for `copy` once more before the first new file on the disk. When another disk is there, or one without an `id`, the command ends with `DISK_CHANGED`: that disk is as it was, and no file came to this computer. `--dry-run` compares it too. Without `--disk-id` the engine takes the disk that it finds at the path. A consumer leaves the option out when `id` is empty, because an empty value is refused.

### Rules for all of them

- `success: true` says that the run went to its end. Only `state: "complete"` says that every chosen file was compared with its original, or on the new computer with the list. The meaning and the limits of `complete` are below. A consumer MUST NOT say that the files are on the disk, or on the computer, for another state.
- `state` is `planned` (`--dry-run`), `complete`, `incomplete` (the lists name what is missing) or `stopped`. A stopped run gives `success: false` with an error **and** `data`; `stopped` is then `cancelled`, `disk_full`, `disk_not_usable`, `computer_not_usable` or `not_enough_space`. `computer_not_usable` says that the engine could not write its own notes or the files on this computer, for example because its disk is full or read-only.
- `complete` of `copy` says that everything that was ever chosen for this copy, and that the engine cannot name as missing, was read back from the disk in this run and is equal. It speaks for all runs, not only for the newest one. It has two limits. A small file, which NTFS, btrfs and f2fs keep in their own records, can come from the memory of the system. And after `disk_not_flushed` it proves nothing until the disk was connected again and the command ran once more.
- `complete` of `restore` says less, for the places that `--only` selects: the content of each file was equal when it was read, and every flush said yes. A new file is read back past the memory of the system where the system allows it, which macOS never does. A file that was already there is compared through that memory. After `disk_not_flushed`, `complete` of `restore` and `undo` proves nothing until the computer was restarted and the command ran once more.
- `stillOpen` names places that keep the state at `incomplete`, as `[{ "id": "documents", "folder": "Documents", "reason": "run_not_finished", "files": 3 }]`. `reason` is a word of the next table or of *Reasons* below. `id` is empty when nobody can say which place it was, and `files` is absent when nobody can say how many files. For an added folder, `id` is `added`, and `path` is the folder that `--add` needs to cover it again. Only `copy` gives `path`.
- Only the old computer can close an entry of `stillOpen`, with a run that covers the place. On the new computer the entry stays until then. `restore` leaves out the reasons `not_checked`, `check_failed` and `missing_on_disk`: it compares each file itself and names each one in `notBrought`.

  | `reason` of `stillOpen` | What happened | What closes it |
  |---|---|---|
  | `place_missing` | The folder of a chosen place is not there: it was deleted or moved, or its drive is off. | A run while the folder is there. |
  | `run_not_finished` | A run stopped before its end. | A run that covers the place. |
  | `not_checked` | A run ended without a check of the files. | A run that could read all files back from the disk. |
  | `list_damaged` | The list of a run cannot be read, so nobody knows what it had. | A run that covers the place. |
  | `list_missing` | The list of a run is gone. With an empty `id`, nobody knows its places. | A run that covers the place. With an empty `id`: one that covers all usual places but `downloads`. |
- The same command goes on after a stop; an `undo` goes on with the `--run-id` of its restore. A program can stop a run with an interrupt, or by ending the process: no cut-off file ever has the name of a finished one.
- `copy`, `restore` and `undo` take the lock of the state folder, except with `--dry-run`. While one of them runs, a second one, a live `apply` and a live `rollback` are refused, and the other way round.
- A number of files has the shape `{ "files": 2, "bytes": 2048 }`. A list of what is missing has the shape `[{ "reason": "cloud_only", "files": 3, "bytes": 900, "examples": ["Documents/plan.txt"] }]`. The examples are at most 20. `namesFile` is a local file with one line of JSON for each file.

### Response of `files places`

```json
{
  "disks": [
    {
      "id": "1A2B-3C4D", "name": "Backup", "path": "/media/Backup", "connection": "external", "fileSystem": "exfat",
      "freeBytes": 800000000, "totalBytes": 1000000000, "writable": true,
      "readableBy": ["windows", "linux", "darwin"], "system": false, "withSystem": "no",
      "earlierCopy": true, "roomBytes": 810000000, "copiesState": "ok",
      "copies": [
        {
          "path": "/media/Backup/Endstate/Old laptop", "folder": "Old laptop", "computer": "Old laptop",
          "account": "Anna", "system": "windows", "date": "2026-03-04T10:00:00Z",
          "runId": "0123456789abcdef0123456789abcdef", "runs": 2,
          "runIds": ["0123456789abcdef0123456789abcdef", "89abcdef0123456789abcdef01234567"], "runIdsWhole": true,
          "chosen": { "files": 4812, "bytes": 700000 }, "offered": { "files": 4900, "bytes": 710000 },
          "check": "passed", "setup": "/media/Backup/Endstate/Old laptop/setup-0002.endstate",
          "thisComputer": true, "readable": true
        }
      ]
    }
  ],
  "notOpen": [
    { "id": "01D9ABCDEF012345", "name": "Data", "fileSystem": "ntfs", "connection": "internal", "totalBytes": 2000000000 }
  ],
  "proposed": "/media/Backup",
  "chosen": [],
  "computerStart": "6f1c0a9e-0000-4000-8000-000000000001"
}
```

- `id` is a number that the file system of the volume holds. It stays when the disk comes back with another letter or at another place, and it is `""` when the system gives none. Two images of one disk share it, and another system can give another number for the same disk. So a consumer that looks for a disk again compares `path` and `id` together, then `id` alone, and MUST NOT take two disks for one because of their name and size.
- `computerStart` changes only when this computer starts, and is `""` when the system does not say it. A sleep leaves it as it is, and so does "Shut down" on Windows with fast startup. `restore` and `undo` give it too. After `disk_not_flushed` of `restore` or `undo`, a consumer keeps the value and offers no further run until it is another one.
- `connection` is `external`, `internal`, `network`, `cloud` or `unknown`. `proposed` is the path of the disk for a new copy, or `""`. It is never an internal disk. `files copy --disk` takes an `internal` or `unknown` one that the person names, and refuses a `system`, `network` or `cloud` one and one that is not `writable`.
- `system` says that the system or the home folder is on this volume. `withSystem` is `yes`, `no` or `unknown`: whether the volume is a part of the same disk as one of those. After `yes`, a failure of that disk takes the original and the copy, so a copy there is no backup. It is `unknown` when several disks can stand behind a volume, or when the system does not say it. An older engine sends neither field, and a consumer then offers no internal disk.
- `problem` is absent, or `ntfs_read_only`: Linux opened a volume with NTFS only for reading. Mostly Windows left it in use, with Fast Startup or hibernation. `files copy` to it ends with `DISK_UNAVAILABLE` and says so. `files restore` from it works, because it only reads the disk.
- `notOpen` names the volumes with NTFS that Linux found and that are not mounted. The engine cannot see whether a copy is on them. On Windows and macOS the list is empty. `name` is `""` when the volume has none. Endstate mounts and repairs nothing.
- A copy is one folder of one computer on one disk, and each `files copy` to that disk is a new run in the same folder. `runId`, `date`, `chosen` and `check` are those of the newest run. `runIds` names the runs of the copy, the newest first and at most 100. `runIdsWhole` is false when the copy can have had more: a list of a run is gone or damaged, nobody can look into the folder, or there were more than 100. An ID that is not in `runIds` is then not known, and not absent.
- Two copies can have the same runs, when a person copied the folder by hand or made a second disk the same as the first. The newest run is then the same too, until the old computer goes on in one of them.
- `roomBytes` is the free space together with what stopped runs of this computer left on the disk. The next run removes those leftovers first. To count them, the engine goes through every folder of each copy that this computer made. With `--quick` it does not, and `roomBytes` is the free space alone; the rest of the answer is the same. A consumer that asks again and again uses `--quick`, because a long look keeps the disk busy and the system can refuse to remove it.
- `chosen` holds the copies in the folder of `--path`.
- `chosen` of a copy is what its newest run was asked to copy. `offered` is what all its runs hold together. It comes from the last line of the newest list, so it is absent when that run did not finish. `check` is `passed`, `failed` or `not_run`. `date` comes from the clock of the old computer.
- `copiesState` is `ok`, `none` or `not_readable`. `thisComputer` says that a new run continues in that folder. `readable: false` says that the first line of the newest list cannot be read.
- The names and texts come from the disk. A consumer MUST show them as text only.

### Response of `files scan`

`scan` opens no file, so it downloads nothing from a cloud service.

```json
{
  "places": [
    {
      "id": "documents", "name": "Documents", "path": "/home/example/Documents", "selected": true,
      "state": "ok", "away": false, "files": 120, "bytes": 90000,
      "leftOut": [{ "reason": "cloud_only", "files": 3, "bytes": 900, "examples": ["/home/example/Documents/plan.txt"] }],
      "notes": [], "cloudService": "OneDrive"
    }
  ],
  "selected": { "files": 120, "bytes": 90000 },
  "notIncluded": [
    { "kind": "home_folder", "name": "Projects", "path": "/home/example/Projects", "size": { "files": 9, "bytes": 100 }, "complete": true },
    { "kind": "mail", "name": "Thunderbird", "path": "/home/example/.thunderbird", "size": { "files": 40, "bytes": 5000 }, "complete": true, "step": "thunderbird_export" }
  ],
  "namesFile": "/home/example/.local/state/endstate/files/scan.jsonl"
}
```

- `state` of a place is `ok`, `missing`, or `incomplete` when a part of the folder cannot be read.
- `away` is true for a `missing` place whose `path` leads out of the home folder, or to a drive that this Linux system knows from `/etc/fstab` and that is not mounted. The drive can be off, or only the folder is gone: the engine does not say which. `empty: true` says of such a place that the folder is there without a file. On Linux, a folder on which a drive is mounted stays there when the drive is off. So a usual folder without a file is `missing` when its drive is known and not mounted, or when it lies out of the home folder and on no mounted drive. A consumer MUST name such a place before the copy. It passes the place on with `--only`, or it says beside the result that the files of this place are not on the disk.
- `notes` holds `photo_library` when the folder has a photo library that can keep originals only in the cloud.
- `kind` is `disk`, `network_drive`, `cloud_drive`, `home_folder`, `home_file`, `system_disk_folder`, `shared_folder`, `mail` or `hidden`. `size` is absent when the engine did not look inside; it is unknown then, not 0. `complete: false` says that a part cannot be read.
- `step` is `thunderbird_export`, `evolution_backup`, `kmail_export`, `apple_mail_export`, `outlook_export` or `windows_mail_export`.

### Response of `files copy`

```json
{
  "state": "complete", "disk": "Backup", "diskId": "1A2B-3C4D", "folder": "Old laptop",
  "path": "/media/Backup/Endstate/Old laptop", "runId": "0123456789abcdef0123456789abcdef",
  "number": 2, "continued": true,
  "chosen": { "files": 120, "bytes": 90000 }, "copied": { "files": 20, "bytes": 10000 },
  "kept": { "files": 100, "bytes": 80000 }, "checked": { "files": 120, "bytes": 90000 },
  "check": "passed", "reconnect": false, "notCopied": [],
  "leftOut": [{ "reason": "cloud_only", "files": 3, "bytes": 900, "examples": ["/home/example/Documents/plan.txt"] }],
  "placesMissing": [{ "id": "music", "folder": "Music", "path": "/home/example/Music" }],
  "notOnDisk": [], "stillOpen": [],
  "onlyEarlier": { "files": 5, "bytes": 500 },
  "changedNames": { "files": 1, "examples": [{ "path": "Documents/a:b.txt", "name": "a_b.txt" }] },
  "space": { "needBytes": 10000, "freeBytes": 800000000, "missingBytes": 0, "fits": true },
  "namesFile": "/home/example/.local/state/endstate/files/copy.jsonl",
  "setup": { "state": "saved", "path": "/media/Backup/Endstate/Old laptop/setup-0002.endstate" },
  "warnings": []
}
```

- `disk` and `diskId` name the disk that the run wrote to. A consumer takes the disk from here, because another disk can have the path of the chosen one by now.
- `kept` are files that the disk already had with the same content. `checked` are files that were read back from the disk and are equal to their originals.
- `notCopied` are chosen files that did not arrive or did not pass the check. Each one makes the state `incomplete`.
- `leftOut` are files that cannot come along, such as `cloud_only` ones. They are not in `chosen`. The reasons `not_readable` and `not_selected` make the state `incomplete`, the others do not. So `complete` can come with files in `leftOut`, and a consumer MUST name them in the same place where it says that the files are on the disk.
- `placesMissing` are the chosen places whose folder is not there. A usual place in the home folder that no run ever had is only named here, because many computers have no such folder. A place that `--only` names, that an earlier run had, or whose `path` leads out of the home folder, or whose drive is known and off, is also in `stillOpen` with `place_missing` and makes the state `incomplete`. `empty: true` means the same as in `files scan`. The last cases are a folder on another drive or on a share. The drive can be off, or the drive is on and only the folder is gone: the engine does not say which. A folder of `--add` that is not there gives an error before anything happens.
- `onlyEarlier` are files on the disk that this run did not find or was not asked for. They stay. The run reads them back too and compares them with the lists, because the disk can hold the only copy. With many such files, a run over one small place takes as long as the whole copy needs to be read; the phase `files-check-earlier` shows it. A dry run looks only whether they are there with their size.
- `notOnDisk` are files of earlier runs that this run does not bring and that the disk does not hold any more: `missing_on_disk`, or `check_failed` when the content is not the one of the list. Each one makes the state `incomplete`. A later run closes it when the original is still on this computer. When the file is gone from both, nothing closes it, and the copy stays `incomplete` with the name of the file.
- When nobody can say whether the bytes came from the disk, the run still reads and compares every file, and repairs or names each one that differs. Then `check` is `not_run`, the state is `incomplete`, and one of two warnings says what can be done:
  - `check_needs_reconnect`, with `reconnect: true`: the person takes the disk out as usual, connects it again and starts the same command again. A file that was written before the disk was connected can then be checked.
  - `check_not_possible`: connecting again does not help. This is so on macOS, for network drives, and where the engine cannot tell one connection of a disk from the next. `restore` on the new computer still compares each file.
- The warning `disk_not_flushed` says that the system refuses to write something to this disk at once, or gave an error when it did. A disk that is pulled out can lose the newest files. In a run that came to its end, every file was read back and compared, and `check` is `not_run`. A run that stopped can have the warning too. Before the same command goes on, the person takes the disk out with "Safely remove" and connects it again. Otherwise the next run can find in the memory of the system what the disk does not have, and says `complete`. The person must not erase the old computer before that. When the system has no such flush for this disk, every run ends with the warning, and another disk is needed for `complete`.
- `terminalHint` says the same for a person at a terminal. `copy` and `restore` have it only with `disk_not_flushed`. An app does not show it.
- The warning `earlier_copy_not_readable` says that the disk holds a folder with the name of this computer without a readable list, or without any list. The run left that folder alone and made a new one.
- `--setup` puts a record of the run into the setup file and the file on the disk. `setup.state` is `saved`, `planned` or `failed`; `failed` comes with the warning `setup_not_saved` and does not change the state of the files.
- `--setup-record` is for a setup that gets a password. It only puts the record into the setup file, before the first file is copied. Nothing of the setup comes to the disk, also when the run is killed. `setup.state` is then `recorded`, without a `path`, or `planned` or `failed` as above. `lock` the file after the run, also to the same disk. Additive in schema 1.x: an engine that has it lists it in `commands.files.flags`.
  - A file on the disk of `--disk`, or in a folder that the run copies, gives `MANIFEST_VALIDATION_ERROR`, because it would be readable on the disk.
  - A killed run can leave an unfinished readable copy beside the setup file, with a name that starts with `.endstate-write-`. So a client gives the file a folder of its own on the computer and removes that folder after `lock`.
  - Setup files that earlier runs with `--setup` put on the disk stay there and stay readable.
- `--setup` and `--setup-record` exclude each other. A locked file gives `SAVE_LOCKED` for both. These refusals come before the run writes anything, and with `--dry-run` too. `data` is then empty.

### Response of `files restore`

```json
{
  "state": "incomplete", "runId": "fedcba9876543210fedcba9876543210",
  "from": "/media/Backup/Endstate/Old laptop", "computer": "Old laptop", "account": "Anna",
  "date": "2026-03-04T10:00:00Z", "check": "passed",
  "chosen": { "files": 120, "bytes": 90000 }, "offered": { "files": 125, "bytes": 90500 },
  "brought": { "files": 110, "bytes": 80000 }, "alreadyHere": { "files": 14, "bytes": 10400 },
  "bothKept": { "files": 1, "examples": [{ "path": "Pictures/b.jpg", "name": "b (old computer).jpg" }] },
  "changedNames": { "files": 0 }, "olderVersions": { "files": 0 },
  "onlyEarlier": { "files": 5, "bytes": 500 },
  "notBrought": [{ "reason": "check_failed", "files": 1, "bytes": 100, "examples": ["Documents/c.txt"] }],
  "notFinished": 0, "notCopied": [], "notInCopy": ["downloads"], "stillOpen": [], "withoutEntry": 0, "withoutEntryFolders": [],
  "destinations": [
    { "id": "documents", "path": "/home/example/From Old laptop/Documents", "cloudService": "OneDrive", "systemFolder": "/home/example/OneDrive/Documents", "files": 60, "bytes": 50000 }
  ],
  "space": [{ "path": "/home/example", "needBytes": 80000, "freeBytes": 900000000, "missingBytes": 0, "fits": true }],
  "warnings": [], "computerStart": "6f1c0a9e-0000-4000-8000-000000000001"
}
```

- Without `--to`, each place goes into the same folder of this system, except when a cloud service manages that folder: then it goes into `From <computer>` in the home folder, and `systemFolder` is the folder that the service manages. `cloudService` names the service of `systemFolder`, or of `path` when there is no `systemFolder`. `--to same-folders` and `--to own-folder` decide it for all places. Added folders always go into `From <computer>/Other folders`.
- `bothKept` are files whose name existed with other content. Both stay.
- `olderVersions` are files of which only an earlier content could be brought. `notFinished` and `notCopied` say what the newest run on the old computer did not finish or did not copy. Each of them, and `notBrought`, makes the state `incomplete`.
- `withoutEntry` are files in the copy that no list names. They stay on the disk. `withoutEntryFolders` says in which folders of the copy they are, as `[{ "folder": "Pictures/2019", "files": 12 }]`, for at most 1,000 folders. An empty `folder` is the top of the copy.
- `problem` of a destination is a reason of the table below.
- `notInCopy` are the usual places that no run on the old computer had. They are only named. A place that `--only` names and that is not in the copy is also in `stillOpen` with `place_missing`, and makes the state `incomplete`.
- The warnings are `too_many_files_on_disk`, `disk_not_fully_readable`, `files_without_entry` and `disk_not_flushed`. The last one says that this computer can lose new files when its power goes away now. The state is then `incomplete` or `stopped`, and the next `restore` goes on with the same run. The person must restart the computer before it, and keep the disk with the copy until then. Without the restart, the next run can say `complete` although the disk of this computer does not have the files. On Windows it must be "Restart", because "Shut down" can keep the memory of the system.

### Response of `files undo`

```json
{
  "state": "complete", "runId": "fedcba9876543210fedcba9876543210", "date": "2026-03-05T10:00:00Z",
  "brought": { "files": 110, "bytes": 80000 }, "taken": { "files": 109, "bytes": 79000 },
  "folders": ["/home/example/Endstate taken back 2026-03-06"],
  "kept": 1, "keptFiles": [{ "path": "/home/example/Documents/d.txt", "reason": "changed" }], "keptMore": false,
  "warnings": [], "computerStart": "6f1c0a9e-0000-4000-8000-000000000001"
}
```

`undo` moves the files of the newest `restore`, or of `--run-id`, into one folder for each volume, and deletes nothing. A file that the person changed, moved or deleted stays as it is: `reason` is `changed`, `missing`, `place_missing`, `cloud_only`, `in_use`, `not_readable` or `other_problem`. `place_missing` says that the whole folder is not there: its drive is off, or only the folder is gone. The disk with the copy is not needed. The only warning is `disk_not_flushed`, as for `restore`, and it needs a restart of the computer too. After that, or after a stop, repeat `undo` with `--run-id` and the `runId` of the answer. Without the ID, the next `undo` can take back an older restore. When the repeated one gives `NOT_FOUND`, nothing of that run is left to take back. Each such answer has a `runId`. It also has a `terminalHint` that ends with the whole command, for a person at a terminal; an app does not show it. Only a run that stops before it has chosen a restore has neither, and it changed nothing. The hint of a plan (`--dry-run`) names the command for a plan.

The `undo` of one run can be repeated with `--run-id` until nothing is left that it could still take, for example after a program let go of a file or a drive is on again. `taken` then counts the earlier attempts too. When nothing is left, the answer has no `terminalHint`, and another `undo` of that run gives `NOT_FOUND`. Without `--run-id`, a restore that was tried, and of which nothing can be taken now, lets an older one go first.

### Reasons

| Reason | Meaning |
|---|---|
| `cloud_only` | The content is only in the cloud. The engine does not download it. |
| `link`, `through_link` | A link, which is not followed, or a path that leads through one. |
| `other_volume` | Another disk that is mounted below the folder. |
| `not_selected` | A folder such as Pictures inside a folder of `--add`, which this run did not choose. |
| `not_readable`, `in_use`, `not_a_file`, `gone` | The system refuses the read, another program holds the file, it is no ordinary file, or it was deleted before its turn. |
| `system_file`, `endstate_temporary` | A file that the system made for itself, such as `desktop.ini`, or a leftover of Endstate. Not a loss. |
| `changed_while_copying` | The original changed during the copy or after it. |
| `too_large_for_disk`, `name_too_long`, `too_many_same_names` | The disk or the folder cannot hold it. |
| `not_reached` | The run stopped before it. |
| `place_missing` | The folder of a place is not there. |
| `check_failed`, `missing_on_disk` | The disk holds other content under the name of the file, or no such file. |
| `refused` | An entry on the disk with a path that leads out of its folder. |
| `not_compared` | A file of that name is on this computer, but only in the cloud. |
| `starts_by_itself` | A program of the system would run the file without a click of the person. |
| `destination_unsafe`, `destination_not_usable` | The folder on this computer cannot take a file without the risk to replace one, or cannot be used. It counts for that folder only; the others of the place arrive. |
| `other_problem` | Something else. A consumer MUST treat a word that it does not know in the same way. |

### What does not come along

The files on the disk are not locked: anybody who has the disk can read them. A consumer MUST say so before the first copy. No run removes a finished file, so a copied file stays there after it was deleted on the old computer. Before the disk goes to somebody else, the person must erase the whole disk. To delete the folder `Endstate`, or a quick format, is not enough, because the files can be recovered. Owner, access rights and the tags of a Mac do not come along. The date of a file does. So does the mark of a file that was downloaded from the internet, when the new computer runs Windows or macOS.

---

## Command: `catalog-plan`

Resolves exactly one tracked immediate child of `bundles/` through the strict production module and validation-sidecar catalog. It is read-only and emits only `catalog` proof; it never chooses a package reference, creates an app declaration, or runs install, restore, or verification work.

```powershell
endstate catalog-plan --bundle bundles/dev-tools.jsonc --json --events jsonl
```

`data` has this stable shape:

```json
{
  "proof": "catalog",
  "bundle": {"id":"dev-tools","name":"Development Tools","path":"bundles/dev-tools.jsonc","hash":"<sha256>","version":1},
  "membershipCount": 2,
  "actionCount": 2,
  "actions": [{"bundleId":"dev-tools","bundleHash":"<sha256>","moduleId":"apps.git","moduleRevision":"<sha256>","moduleSchemaVersion":1,"validationHash":"<sha256>","validationScenarioCount":1,"status":"resolved","skipped":false}]
}
```

Actions are in authored membership order. `actionCount` equals `membershipCount` and both are nonzero on success. `bundle.path` is repository-relative; absolute host or repository paths are never serialized.

---

## Command: `capture`

Captures current machine state into a zip bundle profile.

Use `capture --portable` to move apps and declared preferences between your machines.
The bundle carries package identities and typed values. It omits the machine name, installation fingerprints, Home Manager configuration and file payloads.
The capture result lists the included preference keys in `appsIncluded[].settingIds` without their values.
A missing catalogue produces a warning and an apps-only bundle.
Use a new capture for each transfer. The option conflicts with `--update`, `--share` and `--sanitize`.
Review the app inventory and preference values before sending the bundle anywhere.

```powershell
endstate capture --profile "My-Desktop" --json
endstate capture --profile "Chocolatey-Only" --driver chocolatey --json
```

`--driver <name>` is repeatable. With no filter, capture enumerates every available installed-package driver. An explicitly selected unavailable driver fails capture; an optional driver that is not installed produces `optional_driver_unavailable` during unfiltered capture while available drivers continue. One whose list fails produces `capture_source_unavailable`.

WinGet capture reads the built-in `winget` and `msstore` sources by default, with one question for both. It asks each one alone when WinGet would search another source too, and when the common question has no answer within a quarter of the time of one source. When the answer has no app of the Store, or cannot stand for both, it asks a source again on its own, because a person can mark a source as one that WinGet searches only when it is named. Two questions never go to WinGet at the same time, and other package managers answer meanwhile. It does not sweep arbitrary configured sources. `--include-store-apps` remains accepted as a deprecated no-op; `--exclude-store-apps` prevents Store access and wins if both flags are supplied. If one selected source fails while the other provides inventory, capture continues with a structured source warning. If the combined selected-source inventory is empty after retry, capture fails even in discovery mode.

Winget gives up to three answers for each source: its list, the details, which have the names and say which entries of the uninstall list a package has, and the names alone. Endstate asks for the names alone only when a package still has none after the details, as with a Winget before 1.28, which has no details. A later answer that fails takes nothing from an earlier one.

The list and the names alone have 2 minutes together for each source. The details have 5 in `capture` and 2 in `scan`. Endstate tries a list that fails up to three times, and asks once again when the list is empty. It tries the details and the names once more. A reading that ran out of time is not repeated, and neither is one that cannot get better, such as a source that this Winget does not have. An error code of Winget counts as a failure, also when Winget wrote text.

When Winget gives its lists and then hangs, `capture` can take about 16 minutes and `scan` about 10, with 2 of them for Chocolatey. Other commands wait for it. A client says that Endstate is still reading.

**A row that is not clear.** Winget writes tables for people. It cuts long cells, translates the headings and leaves out empty columns. Endstate reads a table by the columns of its heading, and takes an ID only from the column of the IDs. When it cannot say which ID a row has, it takes none from it. `plan`, `apply` and `verify` then ask Winget about each app that such a row could be. They ask about each app of the Store that is not in the list too: that list names only the apps that Winget itself installed.

**An app counts as missing** only when Winget read the installed apps and searched the source of the app. Winget can end with the same exit code when it did neither, so Endstate also reads the text beside the code. When Winget did not answer about an app, the row of this app has the status `failed`, and Endstate installs nothing for it. The other rows keep their answers. When Winget cannot read the installed apps at all, or lists no app because a source is silent, all apps of that source are `failed`. The same rule holds for `install-updates` (`version_not_read` or `unreachable` before the update, and `update_failed` after a failed one, instead of `not_installed`) and for `rollback` (the package goes into `failedRefs`).

Asked about one app, Winget ends with `0x8A150014` when the app is missing, and also when another program keeps it from reading the installed apps for a moment. So this code alone says nothing. Endstate reads a list of all apps after the question, one for all questions of a source:

- The list names the app: it is installed.
- The list works and does not name the app: it is missing.
- Winget cannot read the apps for the list either: Endstate waits two seconds, and asks about the app and for the list again. After three rounds without a clear answer, Winget did not answer about this app.

Some lists can lack an installed app: the one of the Store, and one with a row that is not clear. Such an app is missing only when Winget does not find it twice, each time with a list that works after it. `rollback` treats a package that the list still names as not removed.

When the search of the source fails for one app, only this app has no answer, and Endstate asks about the next one. After two failed searches in a row it stops, and the remaining apps of this source have no answer either. A sentence of Winget that Endstate does not know never means that one app is missing.

**The number of calls.** For the apps that it needs from one source, `plan` asks Winget for one list, and once more about each app that the list does not settle: each app of the Store that it does not name, and each app that an unclear row could be. When Winget finds one of them not to be there with `0x8A150014`, that costs one more question about it and two lists for all of them together. So for 30 missing apps of the Store, `plan` makes 63 calls, one after the other. `apply` asks in this way before it installs and again afterwards, and `verify` asks once. One question about an app takes at most 2 minutes and one list at most 10, because the first list on a new computer also loads the index of the source. Without an answer by then, it counts like a source that did not answer.

**An empty Store.** An older Winget can end the list of a source with `0x8A150014` also when no installed app is from it. For the community source this means that Winget could not read the apps, because Windows always has some of them. The list of the Store is empty on most computers. So after this code Endstate asks for the list without a source. When that one has apps and Winget searched the Store for it, the ones that it names from the Store are the list of the Store. Endstate asks about each app of the Store alone, as above.

A save also has the fields `leftOut`, `readSources`, `unreadSources`, `unreadApps`, `unreadSettings`, `missingSettings` and `computerId`: the apps that an option kept out, the sources that the capture read, the sources, apps and settings that it could not read, on Linux the modules that the answer names as without their settings, and a random ID of this computer. [profile-contract.md](profile-contract.md) defines them. With `--exclude-store-apps` the capture does not ask the Store, so `readSources` has no `msstore`, and `leftOut` names a Store app only when another source reported it. The ID is in the file `computer-id` in `%LOCALAPPDATA%\Endstate`, or `~/.local/share/endstate` on Linux and macOS. No setting and no variable moves that file. Only `capture` creates it. A save without the ID is still a good save, so a file that cannot be read or written fails nothing.

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "capture",
  "runId": "20260216-200000",
  "timestampUtc": "2026-02-16T20:00:00Z",
  "success": true,
  "data": {
    "outputPath": "C:\\Users\\user\\Documents\\Endstate\\Profiles\\My-Desktop.endstate",
    "outputFormat": "zip",
    "bundleSchemaVersion": "2.0",
    "manifestVersion": 2,
    "sanitized": false,
    "isExample": false,
    "counts": {
      "totalFound": 85,
      "included": 72,
      "skipped": 13,
      "filteredRuntimes": 8,
      "filteredStoreApps": 0,
      "sensitiveExcludedCount": 3
    },
    "appsIncluded": [
      { "id": "Microsoft.VisualStudioCode", "source": "winget", "manifestId": "microsoft-visualstudiocode", "excludeId": "winget:Microsoft.VisualStudioCode", "names": ["uninstall_list:{EXAMPLE-KEY}_is1", "winget:Microsoft.VisualStudioCode"], "moduleIds": ["apps.vscode"], "version": "1.92.0", "maker": "Microsoft Corporation", "icon": "data:image/png;base64,AAAA" },
      { "id": "9NBLGGH4NNS1", "source": "msstore", "manifestId": "9nblggh4nns1", "excludeId": "msstore:9NBLGGH4NNS1", "names": ["msstore:9NBLGGH4NNS1"], "moduleIds": [] },
      { "id": "git.install", "source": "chocolatey", "manifestId": "git-install", "excludeId": "chocolatey:git.install", "names": ["chocolatey:git.install"], "moduleIds": ["apps.git"] }
    ],
    "modulesWithoutApp": [
      { "id": "windows-settings.explorer", "displayName": "File Explorer" }
    ],
    "configModules": [
      {
        "id": "apps.git",
        "appId": "git",
        "displayName": "Git",
        "status": "captured",
        "filesCaptured": 1,
        "wingetRefs": ["Git.Git"],
        "chocolateyRefs": ["git.install"]
      }
    ],
    "configsIncluded": ["vscode", "claude-desktop"],
    "configsSkipped": ["git"],
    "configsCaptureErrors": [],
    "configModuleMap": {
      "Git.Git": "apps.git",
      "Microsoft.VisualStudioCode": "apps.vscode"
    },
    "packageModuleMap": {
      "winget:Git.Git": ["apps.git"],
      "winget:Microsoft.VisualStudioCode": ["apps.vscode"],
      "chocolatey:git.install": ["apps.git"]
    },
    "privateContent": [{ "moduleId": "apps.example-notes", "displayName": "Example Notes", "reason": "can_hold_login" }],
    "captureWarnings": [],
    "warnings": [],
    "configCapture": {
      "configSets": [
        {
          "captureId": "apps.vscode-preferences-instance-a",
          "moduleId": "apps.vscode",
          "configSetId": "preferences",
          "displayName": "Preferences",
          "sourceInstance": {
            "id": "instance-a",
            "detectorId": "installed-package",
            "rawVersion": "1.92.0",
            "normalizedVersion": "1.92.0",
            "evidence": { "backend": "winget", "ref": "Microsoft.VisualStudioCode" }
          },
          "sourceGeneration": "g1",
          "sourceGenerationFingerprint": "<sha256>",
          "captureModuleRevision": "<sha256>",
          "filesCaptured": 2,
          "status": "captured",
          "reason": null
        }
      ]
    }
  },
  "error": null
}
```

### Capture Data Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `outputPath` | string | Yes | Absolute path to output file |
| `outputFormat` | string | Yes | `"zip"` for bundle, `"jsonc"` for legacy |
| `bundleSchemaVersion` | string | No | Bundle metadata schema (`"2.0"` for generation-aware capture) |
| `manifestVersion` | integer | No | Embedded manifest version (`2` for generation-aware capture) |
| `sanitized` | boolean | Yes | Whether output was sanitized |
| `isExample` | boolean | Yes | Whether this is an example manifest |
| `counts` | object | Yes | Capture statistics. `sensitiveExcludedCount` counts the secret files and the secret registry keys and values that capture removed; a value inside a removed key counts only as part of that key. |
| `appsIncluded` | array | Yes | Apps included in manifest. `moduleIds`, `keepsSettingIds`, `names` and `excludeId`: see [Which settings belong to which app](#which-settings-belong-to-which-app), [The same app in two answers](#the-same-app-in-two-answers) and [Leaving Items Out](#leaving-items-out-capture---exclude) |
| `appsIncluded[].version` | string | No | The installed version. Absent when it is not known, and when an earlier save has the app but this computer does not |
| `appsIncluded[].maker` | string | No | Who makes the app. Absent when a screen cannot show it as it is, or when it is longer than 256 bytes. All makers of one answer have at most 1 MiB, counted in each row that shows one. Later rows then have none |
| `appsIncluded[].icon` | string | No | A PNG of at most 128 pixels on each side, as a data address. All icons of one answer have at most 8 MiB, counted in each row that shows one. After the package managers have answered, the engine reads the icons of this computer for at most ten seconds, or longer while it still saves settings, so that nobody waits for them. The other apps then have none. The icons that it read before, while they worked, do not count. Only with `--json`. See [Where an icon comes from](#where-an-icon-comes-from) |
| `modulesWithoutApp` | array | Yes | Settings modules of this answer that belong to no app of `appsIncluded`: see [Which settings belong to which app](#which-settings-belong-to-which-app) |
| `leftOutModules` | array | No | With `--exclude` only: the modules that left with it, each with `id` and `displayName`. See [Leaving Items Out](#leaving-items-out-capture---exclude) |
| `sourceInventoryCounts` | object | No | Distribution packages recorded in the manifest's `sourceInventory`, as a count per package manager, for example `{"apt": 12}`. Absent when the manifest records none. A capture with no apps can still carry it. |
| `configModules` | array | Yes | Per-module capture results; entries include legacy `wingetRefs` and additive `chocolateyRefs` arrays, and an optional `warnings` array of plain-language messages, for example a skipped registry entry, a registry value or a file that could not be read, a link that a save does not follow, or [a login in saved settings](#a-login-in-saved-settings). A registry value that is not set on this PC gives no message, because nothing was lost. A message names settings by the app and by the place that the module gives, not by the full path on this computer. `status` is `captured`, `skipped` or `error`. Optional `reason` and `byHand`: see [Why settings were not saved](#why-settings-were-not-saved) |
| `configsIncluded` | array | No | Config module IDs bundled in zip |
| `configsSkipped` | array | No | Config module IDs that matched but were skipped |
| `configsCaptureErrors` | array | No | Config capture error descriptions |
| `configModuleMap` | object | Yes | Maps winget package refs to config module IDs (empty `{}` when no mappings) |
| `packageModuleMap` | object | Yes | Maps namespaced `driver:ref` package identities to arrays of config module IDs (empty `{}` when no mappings) |
| `privateContent` | array | No | The apps whose saved settings can hold a login or other private text, so that a client can suggest [a password](#command-lock-and-unlock) for the file. Each row has `displayName`, `reason` and, unless the files belong to no module, `moduleId`. `login_found`: an address with a login is in a saved file. `can_hold_login`: the files are of a kind in which people keep one. Those with `login_found` come first. An empty list does not say that the save holds no login, so a client suggests a password for a file that goes to another place in every case. Additive in schema 1.x |
| `captureWarnings` | array | No | General capture warnings, and the sentences about [a login in saved settings](#a-login-in-saved-settings) and about an address that [a save for others](#redaction) leaves out |
| `warnings` | array | No | Structured `CommandWarning` entries. `null` or `[]` on a success means that nothing failed: see [What failed](#what-failed-capture) |
| `configCapture.modules` | array | No | The modules that this run read, each with `id`, `displayName`, `entries` and `files`. `files` holds the `dest` of each capture file of the module that is in the save, and `entries` is the number of its restore entries that have their file there or need none. What this computer does not have, and what gave way to another module, does not count |
| `configCapture.configSets` | array | No | Per-instance/per-config-set generation provenance and capture results |

On Windows, with `--events jsonl`, [`installed-app` events](event-contract.md#installed-app-event) name the programs of the uninstall list before this answer. They are no part of it.

`version`, `maker` and `icon` have the values that [`scan`](#command-scan) gives for the same app. With `--update`, an app that stays in the save keeps the maker and the icon of the earlier save when this computer does not give them, or not in time. The limit of ten seconds is not for the earlier save, so a slow computer does not lose its icons, and an update can take longer. The save holds the same makers and icons, also without `--json`. An app without an icon is normal and gives no warning. With `--share` and `--sanitize`, no app has a `version`, and an app that no package manager knows has no `maker` and no `icon`. With `--portable`, no app has any of the three.

#### The name of a Homebrew cask

Homebrew lists a cask by its token, such as `example-viewer`. A person reads a name instead, such as `Example Viewer`: in the rows of `appsIncluded[]`, of [`scan`](#command-scan), of `plan`, `apply` and `verify`, of [`updates`](#command-updates), and of `profile inspect`, in the item events of `capture`, `plan`, `apply` and `verify`, in the warnings of `capture --update` about two apps that can be one, in the warning about apps that wait in a save, and in the list of apps that a save could not read. Every command takes the first of these:

1. the `displayName` of the save, when it is not the token, the reference or the `id` of the app. `updates` reads no save, and a capture without `--update` has none yet
2. for a cask of another tap, the name that Homebrew itself gives, in `capture` and `scan`, which read the installed casks. Then the last part of its reference. The two next names are not for it
3. the name in the package catalogue of Endstate, `catalog/packages`, for the ID that is the token
4. the first name that Homebrew has for the token, from the list of the release
5. the `displayName` of the save that is only its `id`, else the token. `updates` leaves `name` out instead

Some casks share a name, such as `example-safe` and `example-safe@7`. Then one of them has the name alone: the one of the package catalogue, else the one with the shortest token. Each other one has its token behind the name, as in `Example Safe (example-safe@7)`, also when it is the only one in the answer. So a client shows the name as it is.

A formula of another tap, such as `example/tools/format`, has the last part of its reference as its name too, when the save has no other. When a package of another tap has the name of another app of the same save or answer, it has its whole name behind it, as in `viewer (example/tools/viewer)`. Of two packages of a tap, the one with the shorter reference has the name alone. In `capture` the item events have the same names.

A `displayName` of the save that says more than the package stays as it is, also when a capture wrote it. So two casks of one name can look alike after an update, and `ref` tells them apart. One that the save has for an app without a package goes when Homebrew brings the app, because it was the name of its file.

On another system than macOS, `plan`, `apply` and `verify` can show the token for an app of a save from a Mac, because they look for another package for it.

The names of the casks of Homebrew's own tap come from `catalog/app-descriptions.json`. A release makes that list from Homebrew's public one, so neither Homebrew nor a server is asked. A cask that the list does not have keeps its token, for example one that is newer than the release, and so does every cask without a name in the package catalogue when the release has the short list of the repository.

An installed cask of another tap has its tap in the reference, such as `cask:example/tools/example-viewer`, because Homebrew's own tap can have another app under the token `example-viewer`. It gets no name from the catalogue or the list, because they name the other app. `cask:homebrew/cask/example-viewer` gets the name of `example-viewer`. A cask that Homebrew cannot read any more has its token alone in the reference, and the warning `capture_cask_unreadable` names it. When a save has exactly one cask of this token, as an app, as a left-out one or as one that waits, the installed one is that one: `scan` and `capture --update` show the reference of the save, and the update keeps it. When Homebrew does not say its version either, its change in `scan` is `not_checked` with the reason `no_version`. When Homebrew fails to name the taps, `brew` has failed, and the casks whose tap is not known are not in the answer.

One cask that Homebrew cannot read hides no other. `plan`, `apply` and `verify` find it installed for a reference without a tap, without a version, and `updates` has it in `notChecked` with the reason `no_version`. When Homebrew does not finish its list, nobody knows what is installed. `verify` then has the status `fail` with the reason `install_failed`, not `missing`, and `updates` has no list of Homebrew. `plan` and `apply --dry-run` can still call the package missing. Beside a cask of a tap that is not trusted, Homebrew gives no version of any cask.

An app that a person put on the Mac without Homebrew is present for `plan`, `apply` and `verify`, without a version. For that, every app that the cask names must be in `/Applications` or `~/Applications`. A cask with only an installer package names no app, so such an app counts as missing.

When Homebrew gives an installed cask a new name, it leaves a link under the former one. Such a former name is no app of its own in `capture`, `scan` and `updates`. `plan`, `apply` and `verify` find a reference with the former name installed when it has the tap of the cask or none. Without a link, they ask Homebrew what the name means today. `apply` asks before it installs, so an app that the person has under its new name is `present` and not installed by the run. When Homebrew does not answer, the row is `failed`, and nothing is installed. `plan` and `verify` ask once for all names that are not there. When Homebrew gives no answer to that, because it does not know one of them or cannot answer at all, and they are more than five, all of them count as missing. An install that ends without an error and brings no cask is `failed`. While Homebrew has the link, `scan` and `capture --update` take a row of the save with the former name for the cask, and the update gives it the reference of today and keeps its `id`. When the save has both names then, the update takes out the row with the former one if a capture on this computer made it and nobody named it. Else it stays, and `scan` calls it `gone`. Without a link, `scan` calls the row with the former name `gone` and shows the cask as another app. The update then adds a second row, also when the former name was left out, and later updates keep both.

An earlier engine saved the token alone. `scan` and `capture --update` know the installed cask of another tap by it as one app, and the update adds the tap to the reference. Until then `plan`, `apply`, `verify` and `profile inspect` show the name of the cask in Homebrew's own tap for it, because the save names no other.

A save can have both `cask:example-viewer` and `cask:example/tools/example-viewer`, although Homebrew keeps only one of them. An earlier engine added the first one when it updated a save while Homebrew could not read the cask. When the installed cask is the one with the tap, `capture --update` takes such a row out, and `scan` has one row. It does so only for a row with `seenSource` `brew`, without a name of its own, in a save of this computer. Any other row stays, because a person can have added it: `scan` calls it `gone`, or not installed, and `verify` still passes both rows, because a token alone means the installed cask from any tap.

**A token alone can install another app.** On a Mac that does not have the cask, `apply` installs the one that Homebrew's own tap has under this token. This can be another app than the one of the old Mac. It holds for an older save, and for a cask that Homebrew could not read when it came into the save. Nothing in the save says that it is so. A new save, or an update of the save, on the old Mac adds the tap, once Homebrew can read the cask.

A reference with a tap means only the package of that tap, for a cask and for a formula. `homebrew/cask` and `homebrew/core` are the taps of Homebrew itself. Homebrew keeps one package of a name. When the one that is installed is from another tap, `plan` and `verify` call the package missing, `scan` calls it `gone`, and an install in `apply` is `failed` when Homebrew keeps the other one. The same holds in `plan`, `apply` and `verify` when Homebrew cannot read the installed one and so does not name its tap. `scan` takes it for the one of the save then, as said above. When Homebrew fails to name the taps at all, `scan` has the failed source `brew` instead of `gone`. `rollback` removes only the package that the run installed, also when the reference is a token alone, and names each other one that it leaves with [`package_left`](#command-rollback).

The name is for people only. A new save has the token as the `displayName` of a cask of Homebrew's own tap. A package of another tap has the name of the list above there, so `plan` and `apply` show it on a new computer too. `id`, `ref`, `excludeId`, `--only` and `--exclude` have the token, with the tap of another tap before it. `capture --update` keeps a `displayName` of the save that says more than the token or the reference. An earlier engine saved the whole reference of a package of a tap as its name. The answers show the short name for it. An update writes it into a row with `seenSource` `brew`, and leaves the text of any other row, because a person can have written it. The package that a row installs never depends on its name. A module that is found by the name of an app can find it by a `displayName` in the save, as before. A client MUST NOT use the name to find an app.

#### What an app is

A row of `appsIncluded[]`, of [`scan`](#command-scan), of `profile inspect` in `apps[]`, and of `plan` and `apply --dry-run` in `actions[]` can have `kind`. The only value is `tool`: a tool, a library, a runtime or a driver, which a person does not open as an app. The engine decides by general rules:

- the name ends with "Redistributable", "Runtime", "SDK" or a driver of a named kind, such as "Graphics Driver". A version or an architecture can follow
- Winget: a runtime that `--include-runtimes` is for
- Chocolatey: a package for other packages (`.extension`, `.template`, `.hook`) or an update of Windows (`KB...`)
- Homebrew: a formula. A cask is an app, whatever its name ends with, also in a save that names no `driver` for it. A few formulae bring an app all the same, and the engine cannot tell them
- Nix: an installed package that has programs, but no desktop entry and no app of macOS

The same rows can have `description`: one line of plain text, of at most 160 letters, that says what the app is. `descriptionBy` is there with it and says whose words it has:

- `endstate`: ours, from the catalogue of Endstate
- `package`: those of the maker, or of the people who made the package. A client shows them as such and never mixes them into a sentence of its own. They can be in another language than the app

The engine takes the first one that it has: its own words, the line of the app's Winget or Homebrew package from `catalog/app-descriptions.json`, and what the computer says itself (for an installed app the summary of its Chocolatey package or the comment in its desktop entry, and for any Flatpak app the summary in the list of its remote). A release has the lines of the whole public catalogues, or only those of the apps that Endstate's catalogue names when a public one did not answer. An app from another source for which none of them has a line uses the one of the Winget package that its module names, when it names only one. The descriptions are there only with `--json`, and none with `capture --portable`. No server is asked, and no save holds one. An app without a description is normal, and `mapping.facts.what` stays as it is.

The engine skips a local summary or desktop comment with no letters or numbers, or one that contains only a placeholder (`none`, `N/A`, `null`, `TBD`, `TODO`, or `no description`). It also skips a line that only repeats the app's display name, its package ID, or a suffix of that ID starting after a dot. It ignores case and characters other than letters and numbers when comparing, and tries the next description source when it skips a line.

When no rule fits, `kind` is absent, and a client shows an app. The rules are general and can be wrong for a single app, in both directions. A client MUST NOT hide a row for its `kind` without a way to see it, and treats an unknown value as absent.

#### Where an icon comes from

The engine reads an icon only from files on this computer. It asks no server for one, because that would tell others which apps a person has. It takes the first place that has a picture it can read:

- **Windows:** the icon that the uninstall entry names, else the one that Windows Installer keeps for the product, else the one of the start menu entry of the program, else the one of the only program in its folder that has its name. An app of the Store has the logo that its package names. A Chocolatey package has the icon of its uninstall entry.
- **Linux:** the picture in the installed package or of its desktop entry (from the theme `hicolor`, else from `pixmaps`), else the one in the lists of apps that Flatpak and the distribution keep on the computer.
- **macOS:** the picture in the installed Nix package. An app that no package manager brings has the icon in its own folder, except with `--share`.

With `--share` and `--sanitize`, the engine reads no desktop entry and no start menu entry, because a person can write one with a picture of their own. On Windows it then takes only the icon that the uninstall entry names or that a Store package has.

An app without an icon is normal, for example a command-line tool. The engine takes none when several programs could be meant. When all icons reach their limit, the first rows have theirs.

#### Why settings were not saved

`configModules[].reason` is a stable code. An entry with status `skipped` or `error` always has one. A `captured` entry has one when a part of its settings was left out, with two exceptions. A file of a script or plug-in folder that `includeGlobs` does not name stays behind without a reason. Files, registry keys and values that the module's `secrets` keep back also leave no reason when the rest was saved; `counts.sensitiveExcludedCount` counts them. But a file that a module can save without its login (`secrets.withoutLogin`) has the reason `withheld` and a `warnings` entry when a setting of it was left out. A time that the app writes itself is no setting. When several apply, the entry shows the first one of this table. A new code can be added: a reader that does not know a code shows its general text.

| `reason` | Meaning |
|----------|---------|
| `account_bound` | `--share` leaves these settings out, because they belong to the account of the person who made the file. No failure. |
| `duplicate_settings` | Another module saved settings for the same place, and the file carries those. No failure. |
| `no_restore` | The settings would only be there to copy by hand, and this kind of file does not carry such settings. No failure. |
| `not_readable` | A file, folder or registry value is there and could not be read. When the module captures a folder, the save keeps the other files of it, and a `warnings` entry names each one that is missing. A folder that a save never holds, such as a cache, and a file that is gone by then need no name. The status is `error` when a file that the settings need is missing, or when nothing is left. |
| `required_file_missing` | A file or registry value that these settings need is not there. |
| `unsafe_location` | The settings or a part of them are a link that a save does not follow, are a socket, a pipe or a device and no file, lie outside the folders that Endstate reads, or are a file that the system cannot tell from others. A `warnings` entry names each link to a folder, each link that leads to no file, each socket, pipe or device, and each such file. It also names settings that stay out because a link leads to more files than a save looks through. |
| `too_large` | A file is larger than a restore can merge into the settings of the app (see *Restore item status meanings*), so the save does not hold it. A `warnings` entry names the file. |
| `two_copies` | Several copies of the app are installed, and nothing tells which one uses the settings. |
| `build_not_supported` | The app comes from a source that Endstate does not know for it, or its start entry was changed, so its settings can be in another place. |
| `version_not_supported` | The version of the app is unknown, or Endstate does not support it. |
| `not_supported` | Endstate cannot save this kind of settings. |
| `withheld` | Every file or value that was left out is kept private. An entry with status `captured` has this code when a private link of the app leads to a captured folder, so that the folder stays out. A `warnings` entry names the folder. It also has the code when a file was saved without its login: a `warnings` entry says what the save holds of it and what it does not, for example `The save holds the folder pairs of FreeFileSync, without the passwords of servers.` For options that the module does not list, it says `settings that Endstate does not know`. When Endstate cannot show that such a file is free of a login, it stays out whole, and a `warnings` entry names it. |
| `failed` | Endstate itself failed. `configsCaptureErrors` has the detail. |
| `not_found` | The app has no saved settings on this computer. |

A folder in `capture.files` contributes a path and a restore entry only when the capture copies a file from it. When nothing else of the module is saved, the capture uses the reason for what it found or left out. A required folder that exists but has no fitting files can be skipped.

`configModules[].byHand` lists those of the entry's `paths` that nothing in the file restores. The person takes them from the file by hand. The key is absent when Endstate restores all of them. A path counts as restored when a restore entry reads it or its folder, when a registry entry writes each of its values, when it belongs to a config set, or when another saved module restores the place that it comes from.

Neither field holds a path of the computer or the value of a setting.

`configModules[].neverShared` is in every entry. `true` means that a file made with `--share` never holds the files of this module, because they belong to an account, a device or a person (such as the place in f.lux). A capture without `--share` saves them as usual, so an app can say this before anyone shares. An older engine does not send the key, and then the answer is unknown.

#### A login in saved settings

A save holds many settings files as they are, and a person can have typed an address with a login into one of them, for example the address of a proxy. The capture finds most of such addresses, not all. When it finds one, the app has one sentence more in `configModules[].warnings`, and `captureWarnings` has the same sentence: "The saved settings of <app> have an address with a login in one file, at <place>. Keep the save private, or take the login out there and save again."

- **No loss.** The file is in the save, unchanged. So the sentence brings no `reason` and no other outcome. A client shows it at the settings of the app.
- **One sentence for each app.** It says how many files of the app have such an address, and gives the place of the first one: "have addresses with a login in 3 files, the first at <place>".
- **Without a row.** An update can keep files of an app that has no row in `configModules[]`, and a save can have files of no app. Then `data.warnings[]` has the sentence, with the code `earlier_settings_unchecked` and not in `captureWarnings`. The first case has a `moduleId`. The second one has none: "The saved settings have an address with a login in one file for Home Manager." or "… in 2 files that belong to no app."
- **Nothing of the login.** No message, event or log has the password, the token, the user name or the host. The place is the one that the module itself gives: a `target` of its `restore` entries, or the name of a file or folder in a config set. The sentence never has the name of a file or a folder that comes from the computer, because it can be the name of a server or a person. When the module does not name the place, and for files of no app, the sentence has only the number of files. `metadata.json` in the save does not have the sentence.
- **What counts.** An address with a scheme (`name://`) that has a password behind a user name, or a token of a well-known service, before the host. Also one with a value behind `?`, `#` or `;` whose name means a password, a token, an API key, an access key, a client secret, a credential or a signature. A password in a query has four characters or more, before the host one. Another value has eight or more, with a letter and a digit. The signs count as JSON, XML and a properties file write them (`\u0040`, `&#64;`, `http\://`), and a password can have signs that mean something else in an address. `\n`, `\r` and `\t` end a line only in JSON. Elsewhere they are the backslash in `DOMAIN\name`.
- **What does not count.** A value that is a placeholder as a whole, such as `password`, `<token>`, `$name`, `${NAME}`, `%NAME%`, `{name}` or `***`. A sign of a placeholder inside a password changes nothing. A host that is kept for examples, such as `example.com`. A user name alone. The key of a badge (`/badge.svg?token=`), which everyone can see. A comment counts like any other text, because the save has it too.
- **What it misses.** A password before the host with a space or `://` in it, with the quote that stands around the address, or in XML with a `<`, `>` or `"` that is written as it is. A password that begins like a port and a path (`80/a`). An address that is written in codes as a whole (`http%3A%2F%2F`). A login in the path of an address, and a value under a name with several meanings, such as `key`, `code` or `session`. So no sentence does not mean that there is no login.
- **Limits.** The capture looks in text files of at most 1 MiB, also in registry exports and there in the values that stand as bytes for a text with variables (`hex(2):`) or a list of texts (`hex(7):`), and stops after 64 MiB of files of this size, in the order of the archive. It looks in the files of apps, of restore entries that name no app, and for Home Manager. It does not look in values that the setup itself holds (`registry-set`, and the options of Home Manager in the manifest). A file that it did not look at gives no sentence.
- **With `--share`** the sentence ends in another way: "Everyone who gets this save gets the login too. Take it out there and save again before you give the save to anyone." The capture looks after the [redaction](#redaction), which cuts the addresses with a sign of a login. So the sentence is for a file that the redaction could not read, such as one in an old encoding. A login in the path of an address stays in a share too, and gives no sentence.

#### Files kept for reference

A legacy module may declare `keptOnly` for files in a directory capture. Each declaration gives the capture destination (`dest`), a file pattern (`files`), and the `save` and `setup` messages. The corresponding directory copy excludes that pattern. Config sets and single-file copies do not use `keptOnly`.

The engine holds the rule itself. `plan`, `apply`, `rebuild` and `restore`, also with `--export`, add the pattern to the excludes of each restore entry of the module, and leave out an entry that is such a file itself. That holds for each save, also for an old one or one made by hand that has no `exclude`. An entry is of the module that `fromModule` names. Without that field, it is of the module whose folder in the save its `source` names, letter for letter. The rule looks at the name in the save: an entry by hand that gives such a file another name there, or names another module, is written as it says.

A personal capture keeps those files by default. A link that leads to one of them does not go into the save under another name. Use `--without-kept <module-id[,module-id...]>` to omit them and keep the module's other settings. Repeat the flag to name more modules. Use full module IDs. Capture rejects an ID that names no module with a kept-only declaration. `capabilities.commands.capture.flags` advertises the option.

`configModules[].keptOnly` is an optional array of `{ "message": string, "saved": boolean }`. It has one item per matching declaration. `saved` is true if the save includes the files, or false if `--without-kept` omitted them. `message` is the `save` text of the declaration when `saved` is true. When it is false, `message` says that the person left the files out and that the save does not have them. The field is absent when there is no item. `--share`, `--portable`, and `--sanitize` include none of these files and give no kept-only items.

An update that [reads the module anew](#updating-a-save-capture---update) takes the kept files that it finds. It gives one `kept_only_replaced` warning per module when a file replaces one with different bytes. The message names the module and says that an earlier save that the person kept still has the earlier values. A file that the run did not find gives `earlier_settings_left_out`.

An update that does not read the module anew keeps its kept files byte for byte and gives neither warning. That is so when `--only` names another app, when this computer has no settings of the module, and when the module is for another system. If the restore entry of these files has no `exclude` with the pattern, as in an older save or a setup by hand, the new save has one. An omission with `--without-kept` gives neither warning.

#### Which settings belong to which app

The engine decides which module belongs to which app. A client shows that and matches nothing itself: not by package, not by `configModuleMap`, `packageModuleMap` or `configModules[].appId`, and not by name. The rule is the one of **Owners** under [Leaving Items Out](#leaving-items-out-capture---exclude), so another channel, language or edition of a package, a Store copy and an app that is known only by its name have their modules too.

- `appsIncluded[].moduleIds` lists the modules of the app, sorted, whether their settings were saved or not. It is always there, and empty when this answer holds no settings of the app. Each ID in it is the `id` of a row in `configModules[]`, or the module of a preference in the app's `settingIds`, or the `moduleId` of a warning. So an app of which only preferences were saved names its module as well, without a row in `configModules[]`.
- `appsIncluded[].settingIdsByModule` says which module each saved preference of the app is of, for example `{"apps.example-notes": ["autosave", "theme"]}`. It is there exactly when `settingIds` is, holds the same IDs, and its keys are in `moduleIds`. To leave out the preferences of one module and keep the app, pass its key to `--exclude`.
- Several apps can use the same settings. Then each of them names the module. Count the module once.
- `appsIncluded[].keepsSettingIds` has the form of `settingIdsByModule`. It lists the saved preferences of *other* apps that stay in the save with this app when `--exclude` takes those apps out. It can be absent. An app that names a module and does not list a preference of it keeps the files of the module, and the preference leaves with its app. A distribution package can keep a preference too, and no row says that. `--exclude` with the ID of the module takes out the files and the preferences for all of them.
- `modulesWithoutApp[]` lists every other module of the answer: `id`, `displayName` and, when preferences of it were saved, their `settingIds`. These are system settings (`windows-settings.`, `desktop.`) and settings of a program that has no row in `appsIncluded[]`, for example a distribution package in `sourceInventory`. It is always there, and can be empty.

So every module of `configModules[]`, of a saved preference and of a warning with `moduleId` is in `appsIncluded[].moduleIds`, or in `modulesWithoutApp[]`, and never in both. A module that `--exclude` took out is in neither and has no warning: it is in `leftOutModules[]`.

The fields are additive in schema `1.0`. An engine without `moduleIds` does not say who owns what.

#### The same app in two answers

`excludeId` is the name of an app in one answer. It can be another one in the next: an app that Flatpak and the distribution both hold has the name of its distribution package when Flatpak does not answer. `manifestId` and `name` can move from one package to another, so they do not say it either. `appsIncluded[].names` lists every exact name that the app has on this computer, each written like `excludeId`, sorted:

- On Windows: its package, and `uninstall_list:<key>` for each entry in the list of installed software that is certainly its own. An entry that only has the name of a Chocolatey package is not there.
- On Linux: each package in which this app was found. An app that the package catalogue knows also has `other:<id>`, with its ID there, which stays when every package manager fails.
- On macOS: its package, or `other:<id>` for an app that no package manager brings.

A name that two apps of the computer would have is at neither of them, also when one of the two is not in the save. So a name in two answers means the same app, and `names` can be empty. `--exclude` takes `excludeId`, and not every name of this list.

The key is in every row of an engine with `features.captureNames`.

#### What failed (`capture`)

`data.warnings[]` is the one place that tells what a successful capture could not do, on every system. When it is `null` or empty, every source answered and all settings that Endstate supports were saved. `discovery.sources[]`, `discovery.warnings[]`, `configModules[].reason` and `configsCaptureErrors` still give the details. A client does not have to read them to find a failure.

| `code` | When | Names |
|--------|------|-------|
| `capture_source_unavailable` | A source of installed apps, or the search for settings files, failed or gave only a part of its list. What it did not give is missing from the save. | `driver`: the source, with the words of `sources[]` in `scan`, for example `winget`, `chocolatey`, `uninstall_list`, `flatpak`, `dnf` or `brew`. `source`: on Linux the `id` in `discovery.sources[]`. The search for settings files has only `source`. |
| `winget_source_unavailable`, `store_source_unavailable` | The same for Winget and the Store. A missing Store is no failure. A missing community source is one, also when a policy forbids it. | `driver` is `winget`, and `source` is `winget` or `msstore` |
| `winget_details_unavailable` | Winget gave its list, and not the details of each app. All apps of the list count. Nobody can say then which uninstall entries belong to them. `scan` gives it too, in `warnings`. | `driver` is `winget` |
| `capture_app_unreadable` | One app is on the computer, and its source could not read it: a damaged Flatpak or Chocolatey package, an entry of the uninstall list that Windows does not open, or an app in a folder of apps on macOS. On macOS it can also name a folder there, whose apps nobody could read. `scan` gives the warning for macOS as well. The rest of that source was read. The app is missing from the save. An update that keeps the app in the save does not give this warning, and neither does `--only`. | `driver`: the source, and `ref`: the app there. On macOS `ref` is the path, as in `manual.verifyPath` |
| `inventory_union_skipped` | A package manager of Windows does not say which entries of the uninstall list belong to its packages: Winget did not answer or gave no details, or a Chocolatey package has no readable record. The save has no entry of that list as an app of its own, except those that it had before. When the list was read, the message gives the number of the others and names the Chocolatey packages without a readable record, and `unreadApps` in the save names the entries. A new save without `--exclude` takes these entries in, so it gives this warning only when Winget did not answer. A new save with `--exclude` does not, and then the message names each of them too. When Winget gave only its list, an entry with the name of exactly one of its packages is that app, because Winget shows an app with the name of its entry. So no save misses it, and neither the message nor `unreadApps` of a `capture` has it. `scan` gives the warning too, in `warnings`, when it says the number. | none |
| `settings_not_saved` | A file, folder or registry value of the module is there and could not be read, or a needed one is not there. Or it is a link or lies outside the folders that Endstate reads. Or it holds something that Endstate does not save. Or two copies or an unknown build of the app are installed, so that Endstate did not look (`two_copies`, `build_not_supported`). Or Endstate itself failed. | `moduleId` |
| `capture_cask_unreadable` | Homebrew on macOS lists casks that it cannot read. Nothing is missing from the save. An app of such a cask can be there twice, once without a package. When Homebrew also does not name the tap of the cask, a new save has only its token, and another Mac can get [another app of the same name](#the-name-of-a-homebrew-cask). An update keeps the tap that the save has. `message` says which of the two holds. `scan` gives the warning too. | `driver` is `brew`. `message` names the casks |
| `module_catalog_unavailable`, `package_catalog_unavailable`, `home_manager_registry_unavailable`, `ordinary_discovery_failed` | Endstate could not read its own catalogue, or could not look for apps outside its own Nix profile. | none |

- **One per module.** A module has at most one `settings_not_saved`, also when other settings of it were saved. `configModules[].status` tells whether anything was saved, and `reason` gives the cause. On Linux, a module without a row can have the warning too. A preference that could not be saved has a warning of its own, such as `setting_unreadable`, also with `moduleId`.
- **No failure.** These give no such warning, because Endstate did what it should: settings that are kept private, that `--share` leaves out, that another module saved, that nobody could restore (`account_bound`, `duplicate_settings`, `no_restore`, `withheld`), and settings that are not there (`not_found`). Neither does an app, a version or a kind of settings that Endstate does not support (`version_not_supported`, `not_supported` on a row with the status `skipped`, and `settings_linux_variant_missing` in `discovery.warnings[]`). What `--only` or `--exclude` leaves out gives none either.
- **One per source.** A source that failed has one warning.
- **Sources of Windows.** A failure of Winget or the Store has its older code, `winget_source_unavailable` or `store_source_unavailable`, with the text of the package manager, and not `capture_source_unavailable`. A failure of Chocolatey or of the uninstall list has the code of this table. `optional_driver_unavailable` says that Chocolatey is not installed, which is no failure.
- **Sources of macOS.** A failing list of Homebrew has the code of this table with the `driver` `brew`. Before, it had no warning.
- **Other warnings.** `warnings[]` also holds codes that are no failure, such as `store_version_unpinned` or `excluded_settings_kept`. To tell a person that something is missing, use the codes of the table and the ones of preferences. A code that a client does not know is shown with its `message`.

**Note:** `configsIncluded`, `configsSkipped`, and `configsCaptureErrors` are only present when `outputFormat` is `"zip"`. Legacy `configModuleMap` remains Winget-only and always present. `packageModuleMap` is its driver-aware companion, uses `(driver, ref)` identity, and retains every matching module ID in a deterministic array. Capture never suppresses a cross-driver entry based on equal refs, versions, or display-name similarity; exact case-insensitive display-name equality emits `possible_duplicate` and retains both entries. One package manager can list one installed program under two sources, for example winget under both `winget` and `msstore`. When two rows of the same package manager carry install fingerprints whose `key`, `publisher`, and `version` are all non-empty and equal, capture keeps one entry: the default-source (`winget`) entry when one exists, because it installs without a Microsoft Store sign-in, and otherwise the first row in capture order. The program counts once in `totalFound` and `included`, so `totalFound == included + skipped` still holds. Rows without a full fingerprint, and rows from different package managers, are never collapsed.

Existing schema-v1 module fields remain backward compatible. Generation-aware fields are absent for schema-v1 payloads or explicitly identify them as unversioned; the engine never fabricates source versions or generations. A generation-aware artifact reports bundle schema `2.0` and manifest version `2` without changing this stdout envelope's additive schema `1.0` contract.

---

## What the save could not read

`plan`, `apply` (including `--dry-run`) and `rebuild` can give `data.unread`, additive in schema `1.0`. It describes the save before any setup options are applied, including on another system. Rebuild gives it once at the top level of `data`.

| Field | Meaning |
|-------|---------|
| `apps[]` | Each unread app, with `source`, `ref` and `name` when known. This omits apps already held under any source and apps left out on purpose |
| `unmatchedUninstallEntries` | The number of remaining Windows uninstall entries with no display name or no known match to an app. The answer reports them together without keys or names. Absent when zero |
| `settings[]` | Each unread settings module, with `moduleId` and `displayName` when the catalogue has it. A `moduleId` of `*` means the capture had no settings catalogue |
| `sources[]` | The names in the save's `unreadSources`. A kept copy can still have apps from that source from an earlier save |

Each empty list is omitted. When there is nothing to report, the object is absent. The terminal text names the same gaps and cleans their texts like other setup names. It uses display names for Windows uninstall entries. When a failed source has saved apps, the text says the save can still hold apps from an earlier reading. The object describes what the capture could not read and changes no action, count, exit code or `success`.

## Command: `plan`

Shows what `apply` would do, and changes nothing. `data.actions` has a row for each app. A row has the package reference in `ref`, the version that the manifest asks for in `version`, and `otherSource` when the package does not come from the standard source of its driver (see *Package sources* under `apply`). Apps can share an `id`: each has its own row, with its own version and source. A row with `standsFor` is for no app of the file (see *Rows that stand for a module*). `data.networkPaths` lists the paths of the warning `network_path_not_checked`, and is absent when there are none. An answer with `--target` has no `restoreEntries` and no `networkPaths` (see *Plan for Another System*).

A row has `maker` and `icon` when the save holds them for its app, so a client can show an app that this computer does not have. `icon` is a PNG of at most 128 pixels on each side, as a data address, and it is there only with `--json`. All icons of one answer have at most 8 MiB, counted in each row that shows one, and the engine reads them for at most ten seconds. Later rows then have none. All makers of one answer have at most 1 MiB, counted in the same way. A row without them is normal: an older save has none, and a bad icon in a save counts as absent. On Linux, a Flatpak or Nix row whose save holds no icon shows the one that the lists of apps on the computer have (see [Where an icon comes from](#where-an-icon-comes-from)).

`plan` describes what `apply` and `rebuild` can do. `restore --dry-run` describes what `restore` does, which can be less: it writes no app preferences and activates no `homeManager` configuration. `--restore-filter` limits `apply`, `rebuild` and `restore` by the same rule. `plan` takes it too, so `plan` and a run with the same `--only` and `--restore-filter` select the same rows. `plan --target` refuses it.

#### Rows that stand for a module

A file can list a module in `configModules` whose app it does not list, for example because the app has no package. When the module is known by a folder, the engine makes a row for it: `driver` is `manual`, `id` is the module ID without its tier, and `displayName` comes from the engine's catalogue. That row has `standsFor`, with the ID of the module:

```json
{ "type": "app", "id": "example-viewer", "ref": "", "driver": "manual", "standsFor": "apps.example-viewer", "displayName": "Example Viewer", "currentStatus": "missing", "plannedAction": "install" }
```

On Windows, a module that names its own package with class `exact` makes another row, which offers that package (see `mapping.outcome`). That row has no `standsFor`. On Linux, a save from Windows makes the same kind of row for each module that has settings in the save, an install for Linux and no app in the save.

`plan`, `plan --target`, `apply` and `apply --dry-run` have the field in `actions[]`, and `rebuild` in `apply.actions[]`. Every other row, a manual app of the file too, has none, and nothing in a file sets it: a key `standsFor` in an app has no effect. The field is additive in schema `1.0`. `verify` and the events do not have it. An engine without the field lists the same row unmarked.

#### What a restore can write

Two lists together hold what `apply --enable-restore` can write on this system. `data.restoreEntries` has a row for each restore entry, with or without a module, each config set (`configCaptures`), and the `homeManager` configuration. `data.settings[]` is the second list: the app preferences of the manifest (see *Cross-OS Bundles*). They have no row in `restoreEntries`. Each list is absent when it has nothing.

`restoreEntries` comes from the manifest and the catalogue. To confirm the module of an entry, the engine follows the links of its source and the folders of its target on this computer, and for `folder` it looks what kind of file the source is. It reads no content of them, and evaluates no configuration. For a setup in an archive (`.endstate` or `.zip`) every command answers both from the entries of the archive: a source is a folder when the archive has an entry below it. On Windows and macOS only the extracted files settle a source with a `~`, a colon, a letter beyond ASCII, or a name of dots and spaces; such a row has `folder`, unless the archive holds exactly that file. They look up nothing beside the archive. `apply`, `rebuild`, `restore` and the check of saved sets in `verify` unpack the archive into a folder of its own below the state folder of Endstate, read the files of the setup there, and remove the folder at the end, also after an error. A file or a link beside the archive is no part of the setup, also for Home Manager. A hand-made archive with a `restore` source beside it is refused. With `--export DIR` in `restore` or `apply`, the source of a `restore` entry comes from DIR when DIR has it. When they cannot unpack the archive, they fail and restore nothing. Without `--enable-restore`, `restore` unpacks nothing; for an archive with `configCaptures` it fails with `RESTORE_FAILED` and the message "Restore entries found but --enable-restore not specified." `apply` unpacks it only when the run needs a file of it: with `--enable-restore`, or for a save with `configCaptures` or `legacyConfigLanes`. A dry run does the same.

Every command that takes an archive reads the manifest and the metadata that an extraction gives, also when the only entry is named `/manifest.jsonc`, `/metadata.json` or `.\metadata.json`. They refuse an archive in which two entries are its `manifest.jsonc` or its `metadata.json` (`MANIFEST_VALIDATION_ERROR`, and `saves keep` with its own error), so what `plan` read is what `rebuild` runs. On Windows they refuse an archive with a name of only dots and spaces, other than `.` and `..`, as one that is damaged (`MANIFEST_PARSE_ERROR`).

**Limits of a save.** The file can come from somebody else. So the costs in this list are limited before they happen. The limits do not limit the memory of a command: a save within them can still need more memory than a computer has. The check itself takes memory too. It reads the whole setup, and for an archive also the files that a run reads as a whole, also in a preview. So a save near these limits takes much more memory than a small one. A save is unpacked below the state folder of Endstate, not in the system's folder for temporary files. A command that unpacks a save, also as a preview, needs to write below the state folder, and leaves the folder `unpacked` there. `saves keep` copies the given file as it is to the folder for temporary files, and `saves refresh` and `install-updates` write there the save files that they make; none of them unpacks a save, and each removes its folder at the end. The list does not promise that a save opens quickly: a large one can take minutes, and Ctrl-C ends that; a later command that unpacks a save removes what was unpacked. The list names no time for a restore. One thing that is easy to expect here is not in it: the check of what a restore wrote, after a write that failed. A command that reads the setup in an archive refuses one that is over a limit. The last row is an exception, and says which commands check it:

| What | Limit |
|------|-------|
| Files and folders, also the folders that only a path names | 500,000 |
| Unpacked files together | 32 GiB |
| The path of an entry | 3,072 bytes, 256 folders, 255 characters (UTF-16 units) for each name, on every system |
| The list of the entries in the archive | 128 MiB |
| `manifest.jsonc` | 32 MiB, 1,500,000 values, 80,000 rows in its top lists together |
| `metadata.json` | 16 MiB, 1,500,000 values, 80,000 rows in its top lists together |
| `apps` | 30,000 rows |
| `restore` | 20,000 rows, of which 3,000 are `merge-json`, `merge-ini`, `append` or `registry-import`. The files in `homeManager.settings.files` and the rows of `homeManager.secrets` count to these 3,000 |
| `configCaptures`, `configModules`, `legacyConfigLanes` | 5,000 rows each |
| Together: the files and folders of the save that the sources of the `restore` entries, the `payloadRoot` of each capture and `homeManager.settings.files` stand for, each time that one names them, and the names in the path of each target of `restore`, with its variables expanded, and of `homeManager.settings.files` | 500,000. A `delete-glob` target does not count |
| The content of those files, each time that one names it | 32 GiB |
| The files that a run reads as a whole: the module file of each capture, and the source of each `merge-json`, `merge-ini`, `append` and `registry-import` entry. Each counts every time that a row names it, and an entry also counts what the entries before it wrote to the same target | 256 MiB, and 12,800,000 JSON values or lines. A file that is over a limit of its own (*A settings file that is too large*) is not set up. So one with too many lines or values counts with 200,000 of them, and of one that is too large only the bytes count, at most 32 MiB |
| The work to compare those files with the `exclude` patterns | 16 Gi. Each pattern of an entry counts the bytes of the paths times its own bytes, and 64 for each file and folder. A pattern can also begin with the last folders of the target, which are at most its names before the first wildcard. Then it counts more: for each such folder the bytes of the paths times its own bytes, and for each file and folder 4 times its own bytes for each such folder, and 8 times the bytes of the target with its variables expanded |
| The target of a `restore` entry of any type, the `path` of a `verify` entry and the `manual.verifyPath` of an app, each with its variables expanded | 32,767 bytes |
| Together: all texts of `manifest.jsonc`, whichever field has them, and the names in its maps. Each counts with the length that it has in an answer, as it is or with its variables expanded, whichever is longer. The limit also holds for a manifest that is no archive, together with what it includes, and then the error is `MANIFEST_VALIDATION_ERROR` | 8 MiB |
| The files that are read into one generated Home Manager configuration: `homeManager.settings.files`, `homeManager.config` and the captured files that Home Manager places unchanged. `apply` and `rebuild` check it when they prepare that configuration, also in a preview. The other commands accept such a save. The limit also holds for a manifest that is no archive | 64 MiB together, each an ordinary file. Else `INSTALL_FAILED`, or `settings_strategy_unavailable` for the captured files. `capture` does not check this limit |

A command that unpacks a save counts the bytes that come out, and does not trust the sizes that the archive names. Only such a command reads the content of all files. So `plan` can accept a save in which a settings file is damaged, and `rebuild` then refuses it. The loader also refuses a damaged manifest, entries that together have more content than the file, two files with one path, a file where another entry needs a folder, a path that is outside the save or that no system has for a file, and a `restore` entry whose `source` is not a path in the save: one with `$`, with two or more `%`, with a `~` at the start, an absolute path, or one that leads out with `..`. A manifest of version 1 that is no archive can have such a source, because a person writes it. A file for Home Manager with such a source, in `homeManager.settings.files` or as `homeManager.config`, is no error: it is left out. The rest of the save counts and runs without it. The warning `config_not_carried` names what is left out. The error is `MANIFEST_PARSE_ERROR` with the message "Endstate cannot read this save.", and `error.detail.error` has the reason. A file system can have more than one name for a file, such as `LONGFO~1`, another letter case or another spelling of a letter beyond ASCII. A source with such a name counts as everything in the folder of that name, and an entry of the archive with one counts for each source where it can be. This rule is the same on every system. `saves keep` has its own message with the same code.

When the loader refuses the setup in an archive, the message and the advice in `error.remediation` are in this table, and `error.detail.error` has the reason. The last row is for a save that the loader took and that could not be unpacked. A command can refuse a setup after that for another reason, with a message of its own.

| Message | Advice | When | Code |
|---------|--------|------|------|
| "The setup file holds two entries for its manifest or for its metadata." | "Create the setup file again, so that it holds one of each." | Two entries are the manifest of the archive or its metadata (*Every command that takes an archive*) | `MANIFEST_VALIDATION_ERROR` |
| "Endstate cannot read this save." | "Use another copy of the save, or make a new one." | The refusals of the paragraph above, and the other refusals of the loader, such as a setup with `includes`, a version that this engine does not know, or metadata that is no JSON | `MANIFEST_PARSE_ERROR` for the paragraph above, when the file cannot be read, and when the manifest is missing, is no JSON, has a wrong form, no version or another one, or a wrong row in `configCaptures`, `configModules` or `legacyConfigLanes`, else `MANIFEST_VALIDATION_ERROR` |
| "Endstate could not unpack this save." | "Try again." | `apply`, `rebuild`, `restore`, `verify` and `profile inspect`, when a file or folder cannot be read or written for a reason that is not the content of the save, the free space or a name. When the folder for the unpacked files cannot be made, the advice is "Make sure that Endstate can write in the folder PATH, then try again." | `MANIFEST_PARSE_ERROR` |

- Two files whose paths differ only in the case of letters are two files on Linux. On Windows and macOS the later one replaces the earlier one without a message.
- `apply`, `rebuild`, `restore`, `verify`, `profile inspect` and `capture --update` unpack into the folder `unpacked` below the state folder. They leave 100 MiB free on that disk, or a tenth of a disk that is smaller than 1,000 MiB. When there is less space, the first five fail with `INTERNAL_ERROR`, the message "There is not enough free space to unpack this save." and `error.detail.reason` `not_enough_space`. `error.remediation` names the folder: "Free some space on the disk with the folder PATH, then try again." `capture --update` fails with `CAPTURE_FAILED` and a message that says the same.
- A file system can have less room for a name, such as 255 bytes on Linux, where a name of 95 Chinese characters has 285. `plan` and the lists read such a save. A command that unpacks it asks the file system first, so `apply`, `rebuild`, `restore`, `verify` and `profile inspect`, also as a dry run, fail with `INTERNAL_ERROR`, the message "This computer cannot store a file of this save, because its name is too long: "NAME".", `error.detail.reason` `name_too_long` and the name in `error.detail.name`. `capture --update` fails with `CAPTURE_FAILED` and a message that says the same. Additive in schema `1.0`.
- Windows has no file with `<`, `>`, `:`, `"`, `|`, `?`, `*` or a control character in its name, or with the name of a device, such as `NUL`. `plan` and the lists read a save with such a name there too. The commands that unpack it write nothing of it, and fail in the same way with the message "This computer cannot store a file of this save, because Windows does not allow its name: "NAME"." and `error.detail.reason` `name_not_on_windows`. Additive in schema `1.0`.
- Each folder there has the process in its name. When a run was ended before it could remove its folder, a later command that unpacks a save removes it. Versions up to 2.39.1 used the folder for temporary files: for the files of a save, for settings that they collected and for a preview of a restore. The names of these folders end in a number that is no process. Such a folder is removed when nothing was added or removed directly in it for a day. A folder of a version before 1.6.0, with letters in that place, stays.
- `capture` checks the new save against these limits, except the one for the files of a generated Home Manager configuration. Over a limit it fails with `CAPTURE_FAILED`, says that the settings are too many or too large for one save, or that the list of the apps and settings is too long for one, and what to leave out, and leaves an earlier file as it is. A setup within the limit of `manifest.jsonc` can be over it when it is written again, because a save has each value on a line of its own.
- A settings file that an entry reads into memory has its own limits (see *Restore item status meanings*). A file over them fails its entry, and the others go on.

`apply`, `restore` and `rebuild` give the same `restoreEntries`, in a preview too. There each row also has `selected`, and the list keeps the rows that `--restore-filter` or `--only` leaves out. `plan` gives `selected` too when it has `--only` or `--restore-filter`, or when settings wait for the answer to a question. The list is also there without `--enable-restore`. `restore` activates no `homeManager` configuration, so its list has none.

For one file and the same options, `plan` and `apply --dry-run` give the same rows of `restoreEntries`, and the same apps in `actions[]` with the same `driver`, `ref`, `source`, `mapping` and `standsFor`. A row that is skipped has the same `reason` in both. `plan` can order the apps by installer, and the two use their own words for the state of a row that is not skipped: `settings[].status` is `drift` in `plan` and `planned` in the dry run.

`settings[]` keeps nothing that is left out: preferences that `--restore-filter` or `--only` leaves out are absent from it, except with [`--show-left-out`](#rows-that-the-lists-leave-out---show-left-out). `restore` writes no preferences and has no `settings[]`; `rebuild` has it in its `apply` result.

```json
{
  "restoreEntries": [
    { "type": "copy", "target": "/home/user/.config/demo/a.json", "source": "./configs/demo/a.json", "module": "apps.demo", "displayName": "Example Demo" },
    { "type": "copy", "target": "/home/user/.var/app/org.example.Player/config/player/p.conf", "otherTarget": "/home/user/.config/player/p.conf", "source": "./configs/player/p.conf", "module": "apps.player", "displayName": "Example Player" },
    { "type": "copy", "target": "/home/user/.config/demo/old.json", "source": "./configs/demo/old.json", "claimedModule": "apps.demo" },
    { "type": "copy", "target": "/home/user/.config/demo/themes", "source": "./own/themes", "folder": true },
    { "type": "delete-glob", "target": "/home/user/.cache/demo", "pattern": "*.tmp" },
    { "type": "registry-set", "target": "HKCU\\Software\\Demo\\Theme", "key": "HKCU\\Software\\Demo", "valueName": "Theme", "valueType": "REG_SZ", "data": "dark" },
    { "type": "config-set", "source": "./configs/capture-1", "captureId": "capture-1", "configSetId": "settings", "module": "apps.example", "displayName": "Example" },
    { "type": "home-manager" },
    { "type": "home-manager-file", "target": "/home/user/.demorc", "source": "./demorc" }
  ]
}
```

| Field | Meaning |
|---|---|
| `type` | The type of the entry. An entry without a type is `copy`. A config set is `config-set`, the `homeManager` configuration is `home-manager`, and a file that its `settings` or its `secrets` place is `home-manager-file`. An activation of a `home-manager` row runs a program that the configuration builds and replaces the active configuration. |
| `target` | The target, expanded as the restore expands it. On a row with `folder`, everything in the source is written below it. Absent on `config-set`, whose targets come from the engine's catalogue, and on `home-manager`. On `home-manager-file` it is the place where Home Manager writes the file, which the `XDG_*` variables of the shell do not change. |
| `otherTarget` | Linux only: the place that the entry writes instead of `target` when its module installs a Flatpak and another package provides the app, for example `~/.config/player/p.conf` for `~/.var/app/org.example.Player/config/player/p.conf`. `plan` does not decide between the two. Absent in the result of `restore`, which always writes `target`. |
| `source` | The source as the manifest gives it: a file, the payload folder of a config set, or the flake or file of a `homeManager` configuration. Absent on a `home-manager-file` row of `homeManager.secrets`: Home Manager places a link there, and the row does not say where it leads. A secret with `env` sets a variable, places no file and has no row. When nothing in the setup would place the secrets, none has a row and the warning `home_manager_secrets_not_placed` says so. |
| `sourceLeadsTo` | The place outside the setup that `source` leads to, when the source is a link inside the setup or lies behind one. Treat it as a `source` that is written with this place: such an entry has no `module`. A captured set (`config-set`) keeps its `module`, and a restore of such a setup fails with `MANIFEST_VALIDATION_ERROR`, whatever the filter says. Absent for every other source, also for one whose own text is outside the setup. |
| `folder` | `true` when the source is a folder inside the setup. Absent otherwise. The engine does not look at a source outside the setup, one that a link leads out of the setup, or one on a network share, so `folder` is absent on such a row too, whatever the source is. |
| `pattern` | `delete-glob` only: the files that it deletes inside `target`. |
| `key`, `valueName`, `valueType`, `data` | `registry-set` only: the value that it writes. |
| `captureId`, `configSetId` | `config-set` only: the identity of the set, as in `configResolutions[]`. Each saved version of a set has a row of its own with its own `captureId`, so several rows can name one `module`. |
| `module` | The module that the entry or the config set belongs to, as the engine's catalogue confirms it. For a config set, the catalogue has the module, whose definition decides what is written. For an entry, see *Which restore entries a filter selects*: the module confirms the place that is written, never the content. A `registry-import` entry writes the values that its source file holds. The row does not list them. |
| `displayName` | The name of `module` for a person, from the engine's catalogue. It never comes from the setup or from a module definition in it. When another module has the target now, it is the name of that one, like `module`. Absent on a row without `module`, also when the setup has a name for its `claimedModule`. Additive in schema `1.0`. |
| `claimedModule` | The module that the manifest names, when the catalogue does not confirm it. A row has at most one of `module` and `claimedModule`. A `config-set` row with a `claimedModule` is not restored, because this engine has no definition for it, and `_manifest` does not select it. |
| `message` | One text for a person on a `config-set` row that the engine made from a saved Windows value (see *Windows settings in KDE Plasma*): the new value, the own value that it replaces, and whether it comes only at the next sign-in, or why it cannot come now. Absent on every other row. Additive in schema `1.0`. |
| `selected` | `apply`, `restore`, `rebuild`, and `plan` with `--only` or `--restore-filter` or with settings that wait for the answer to a question: whether `--restore-filter` and `--only` both select the row, and it does not wait. It comes from the lists, the choices and the setup, never from what is installed, except that settings wait for no answer when this computer has the program of the saved entry itself. A captured set of a module that finds its app only by the installed package is not selected when `--only` leaves out each app that has the set, also when `--only` names the module: no run of these lists writes it. `selected` does not say that this run restores. With `--show-left-out` it does: see [there](#rows-that-the-lists-leave-out---show-left-out). |

### Paths on a network share

`plan`, `apply --dry-run` and a restore preview open nothing that lies on another computer, because a lookup contacts the server. It does not matter how the setup writes the place: as a network path, with `..`, as an absolute path, or through a link on the way, for which a junction of Windows counts too. The engine reads only the text of a link. A path below `/net`, `/afs` or `/cifs` counts as one on a network share on every system, also in the form that macOS has for it below `/System/Volumes/Data` or `/.nofollow`, because Linux and macOS can connect each computer that is named there at the first look. A wildcard in the name of the computer changes nothing. Only the computer that holds the home folder of the person does not count. For a person who uses such a folder on purpose, every command refuses an include there unless the setup lies on the same computer, and a capture leaves out a settings folder that is there behind a link. A run that writes uses the other paths there as it did. The engine does not recognise a mapped drive letter of Windows or a network folder that is mounted on Linux or macOS: such a place is read like a local one. These commands answer with the reason `network_path_not_checked`, and for a file of `homeManager` with `home_manager_not_evaluated`. They also run no code that the setup brings: a dry run does not evaluate `homeManager.flake` or `homeManager.config`, which can fetch from any address (see *Dry run of a configuration of the setup*). `plan --target` looks up no path at all, so it does not use this reason:

- A manual app whose `manual.verifyPath` leads to a share is skipped, in `plan` and in `apply --dry-run`. The `message` names the path. As for any other skipped item, `apply --dry-run` then reports the outcome `partial`.
- A restore entry whose `source` leads to a share, or whose `target` names one, has the status `restored` in `restoreItems[]` and in the `results[]` of `restore`. Its `reason` says that the preview did not compare the files. When the target is on the share, `targetExistedBefore` is `false`, because the preview did not look. A `target` behind a link is refused, as in the run.
- A restore entry whose `source` lies behind a link that cannot be followed, for example one that leads to itself, has the status `failed` and an `error`. A manual app behind such a link counts as not installed.
- `export-config --dry-run` counts an entry whose `target` leads to a share as one that it would export. It leaves out an entry whose `source` is outside the export folder, with the reason `outside_export`. `validate-export` looks at no source that leads to another share: it reports it in `errors`, whether the entry is `optional` or not. The events of both have the reason.

The relative sources of a setup that lies on a share itself are read as before, also through a link to the same share where the system follows such a link. Windows by default does not follow a link from one network path to another.

A preview does not find out everything. When the source of a `copy` or `registry-import` entry is itself a link to a share, the run refuses it, unless the target already has the same content. `profile list` opens a profile that is itself a link to a share, because a person can keep the profiles there.

`sourceLeadsTo` has the path on the share when a link inside the setup leads there.

An include on a network share is refused in every command with `MANIFEST_VALIDATION_ERROR`, unless the including manifest lies on that share. An include that leads there through a link is refused in the same way, before the engine opens it. `profile inspect` leaves a `metadata.json` that leads to a share unread and warns with `PROFILE_INSPECT_METADATA`; `profile list` shows no name from a `.meta.json` that leads to one.

A `verify` entry whose `path` or `command` leads to a share, or behind a link that cannot be followed, belongs to no module. `plan` names each such path in the warning `network_path_not_checked` and in `networkPaths`, whatever `--only` and `--restore-filter` select. `apply --dry-run` gives the same warning and the same `networkPaths`, and `rebuild --dry-run` has both in its `apply` result. A run that changes something has neither. An entry on a share is part of [the setup's own part](#the-setups-own-part), so with one of these options `verify` and `rebuild` look at the path only when the filter contains `_manifest`, and otherwise do not list the entry. With `--no-restore` they do not look at it either, and the item has the status `skipped` and the reason `network_path_not_checked`. In every other case they check it. An entry on the share that the manifest itself lies on is no exception.

A run without `--dry-run` and `verify` use every other path, a `manual.verifyPath` included. The reason, the warning and `networkPaths` are additive in schema `1.0`.

### Which restore entries a filter selects

`--restore-filter` of `plan`, `apply`, `restore`, `rebuild` and `verify` limits everything that a restore writes. It names config modules, as `apps.demo` or `demo`, and with the reserved word `_manifest` everything that belongs to no module.

A restore entry names a module in `fromModule`, else by the folder of its `source` (`configs/<module>/`). It belongs to that module when the module in the engine's catalogue has, on this system, an entry with

- the same kind: a file that is written, `delete-glob` with the same `pattern`, a registry key, or a registry value;
- the same target after expansion, not one inside or above it;

or when a released version of the module had such an entry (see *Settings of an older save*), and when its `source` stays inside the setup, after its links are followed: those in its parent folders and the source itself. Otherwise `sourceLeadsTo` names the place. Every other entry belongs to no module, whatever it names: it runs only when the filter contains `_manifest`. Without a catalogue no entry belongs to a module.

A filter that names nothing, because its value is missing, empty or has only separators, fails with `MANIFEST_VALIDATION_ERROR` before anything changes. The value can also follow an equals sign, as in `--restore-filter=apps.demo`. No module can take a reserved word as its name: the catalogue refuses a module whose `id`, or its part after `apps.`, starts with `_`.

The check is for each entry. When a filter without `_manifest` leaves out entries that belong to no module, the warning `restore_entries_not_selected` gives their number and the modules that they name. An entry that the filter leaves out has `selected: false` in `restoreEntries`; when a filter leaves out all entries of a module, its `configResolutions` row has the reason `restore_filtered`. `--only` limits the entries as well, so a run with both options writes only what both select. The word `_manifest` counts for both: see *The setup's own part*.

**Settings of an older save.** A save has the targets that its modules had when it was made. `catalog/former-targets.json` lists each target that a module of a released version had and that it does not have now. Such an entry belongs to its module as before, so a filter brings back what the version that made the save restored. When another module has the target now, `module` and `restoreModulesAvailable` name that one, and a filter or `--only` with either of the two selects the entry.

One limit: a save that v2.21, v2.22 or v2.23 made does not name the module of a single registry value. This concerns 17 entries of 8 modules of Windows settings. With a filter or `--only` they need the word `_manifest`; without both options they are restored as before.

The same file lists exceptions: settings whose restore does harm on the computer that gets them, such as a list of accounts that would replace the one there. They belong to no module. `restoreEntries` gives them with `claimedModule`, a filter without `_manifest` leaves them out, and a warning gives the reason when the module is selected or when nothing else of it is in the setup. The warning needs the file, folder or value to be in the setup. The code of the warning is `restore_entries_not_selected`, and `only_settings_left_out` for `--only` without a filter.

An exception can also name a registry key below one that its module still restores, when the module does not capture that key any more, such as the list of the servers that a client trusts. The entry then stays with its module and runs with a filter or `--only`, but it does not write that key and the keys below it. When the saved file has the key, a warning with the `moduleId` of the module names it and gives the reason, in `plan`, `apply`, `restore` and `rebuild`, live and in a dry run. Its code is that of the other exceptions, and one warning names everything of a module that stays behind. `_manifest` does not bring the key back. The warning also names a key when the command cannot look at the saved file. `plan --target` with `--only` names no exception. `warnings` of the result of the entry says it too, when the answer has this result. When the saved file removes a key above it, as in `[-HKEY_CURRENT_USER\Software\Example]`, the entry fails and writes nothing, because Windows would remove the key as well.

An exception with `configSet` names a config set that its module does not have any more. The `configResolutions` row of a saved set of that name has the reason `config_set_missing`, and its `message` says why these settings stay behind. With a filter or `--only` that names the module, the warning of the module gives the reason too.

**An entry that its module does not know.** On Linux and macOS, `plan`, `apply` and `rebuild` take the entries of a module that has something for this system from the catalogue, and read the files of the setup. An entry of the save then runs only when the module has its target, or had it here in an earlier release. When another entry does not come back in this way, and neither its target nor its file comes with an entry that runs, it has no row in `restoreEntries`. One `restore_entries_not_selected` warning for each such module has its `moduleId` and names the targets as the setup writes them. It names only an entry whose file or folder the setup has, because a save also lists the optional files that the computer did not have. The warning comes without an option too. It does not come for a module that has no entry here that runs. With `--restore-filter` or `--only` it comes when the run selects the module, or with `_manifest`. `_manifest` does not bring the entry back. An entry with a Windows path or a registry value is not named here. `apply` gives the warning only with restore enabled, live and in a dry run. `plan --target` does not give it.

Without a filter and without `--only` the engine does not ask which module owns an entry: every entry that this system has runs.

### The setup's own part

The own part of a setup is what it writes itself and not through a module of the catalogue:

- each restore entry that belongs to no module by the rule above. That is an entry that names none, and an entry that names one which the catalogue does not confirm (its row has a `claimedModule`);
- the whole `homeManager` configuration: `flake`, `config`, `settings` with its programs and `files`, and `secrets`;
- each entry of `verify` that belongs to no module. A capture copies the checks of a module without its name, so an entry belongs to each module of the catalogue that has the same check: the same `type`, `path`, `command`, `valueName` and `valueType`, whatever the `data`. An entry that leads to a network share belongs to none.

`plan`, `apply`, `apply --dry-run`, `rebuild` and `verify` treat it as one thing, all or nothing:

| Options | The own part |
|---------|--------------|
| neither `--only` nor `--restore-filter` | comes |
| `--restore-filter` with `_manifest`, with or without `--only` | comes |
| `--restore-filter` without `_manifest`, with or without `--only` | stays out |
| `--only` without `--restore-filter` | stays out |

No ID in `--only` stands for a piece of it, also not the app of a program in `homeManager` or the module that an entry claims. `restore` follows the same table for its entries and activates no `homeManager` configuration. A `config-set` row belongs to its module and never to the own part.

With one of the options, `verify` and `rebuild` evaluate and list an entry of `verify` that belongs to a module only when both options select one of its modules. Nothing says that an entry was left out. An entry with `fromModule` holds a captured value: it is listed as before, and is `skipped` with `not_restored` when the same run did not restore the value.

**An entry beside a module in a restore.** An entry of the own part can meet a place of a module that the same run restores: the same place, one in it or one around it. Then the run restores the module and does not write the entry. It does not matter whether the module has config sets, whether Home Manager places its files, or how the setup came to have both. A file of the module that the run refuses, such as one that is too large or missing, holds back no entry. The result of the entry has `status: "failed"` and `reason: "target_collision"`, also in its `restore-item` event, so `apply` ends as `partial`, and the warning `restore_entry_beside_module` names the target. The entry stays in the setup. `--restore-filter _manifest`, without the module in the filter, restores it, also after the module. It writes every entry of the own part, so it can also write over the settings of a module that another run restored. The word does not select an entry whose `source` lies in the folder of a module when the entry belongs to that module, so the warning for an entry with such a `source` has no `terminalHint`.

After both restores, `revert` takes back the entry first, and the next `revert` the module. An entry that made a new folder in a folder of a config set leaves that folder empty. Remove it before the second `revert`: until then this one refuses the config set with `target_changed_since_restore`, and it goes on when the folder is gone.

A filter does not limit what the command does about an earlier restore that was interrupted. An interrupted config set is undone first, whatever it wrote (see *Interrupted restore* under `revert`). For inline entries and the module restore of an older bundle no target changes for this: what the interrupted restore wrote stays until `revert`, and the result names it (see *Restores that stopped early*). Then the filter alone decides what the command writes.

---

## Command: `apply`

Executes provisioning plan. A run that you start on the command line does not ask before it applies code for Home Manager that a setup names, and it installs apps from other sources without asking. To look first, add `--dry-run`. Endstate does not look for commands in the settings of a save.

```powershell
endstate apply --manifest ./manifest.jsonc --json
endstate apply --manifest ./manifest.jsonc --dry-run --json
endstate apply --manifest ./manifest.jsonc --only git,vscode --json
endstate apply --manifest ./manifest.jsonc --install-added npm:example-tool,vscode:example.linter --json
endstate apply --manifest ./manifest.jsonc --bootstrap-backends --json
```

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "apply",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "dryRun": false,
    "manifest": {
      "path": "C:\\manifests\\my-machine.jsonc",
      "name": "my-machine",
      "hash": "9f2c4e81a7b3d605"
    },
    "summary": {
      "total": 15,
      "success": 12,
      "skipped": 2,
      "failed": 1
    },
    "actions": [
      {
        "type": "app",
        "id": "vscode",
        "ref": "Microsoft.VisualStudioCode",
        "driver": "winget",
        "status": "success",
        "message": "Installed"
      },
      {
        "type": "app",
        "id": "git-choco",
        "ref": "git.install",
        "driver": "chocolatey",
        "status": "success",
        "rebootRequired": true,
        "message": "Installed; restart required"
      }
    ],
    "configModuleMap": {
      "Microsoft.VisualStudioCode": "apps.vscode"
    },
    "packageModuleMap": {
      "winget:Microsoft.VisualStudioCode": ["apps.vscode"],
      "chocolatey:git.install": ["apps.git"]
    },
    "restoreModulesAvailable": [
      { "id": "apps.vscode", "displayName": "Visual Studio Code", "entryCount": 3 }
    ],
    "warnings": [],
    "runId": "20241220-143052",
    "stateFile": "C:\\endstate\\state\\20241220-143052.json",
    "logFile": "C:\\endstate\\logs\\apply-20241220-143052.log",
    "eventsFile": "C:\\endstate\\logs\\apply-20241220-143052.events.jsonl"
  },
  "error": null
}
```

**Note:** `eventsFile` is only included when `--events jsonl` is enabled. The engine persists events to `logs/<runId>.events.jsonl` in addition to streaming to stderr.

### Manifest hash (`manifest.hash`)

`plan`, `apply`, `apply --dry-run` and `verify` send `manifest.hash`, also with `--only` and with `--target`. A client can compare the hash of the plan that a person saw with the hash of the run that follows. The same hash means the same text.

- It is the first 16 lowercase hexadecimal characters of a SHA-256 over the bytes of the file, with each CRLF as LF.
- Included files count. The bytes of a file that has `includes` are followed by the hash of each included file, in the order of `includes`. The hash of an included file is made in the same way.
- A capture bundle has the hash of the manifest inside it. A change in its saved files does not change the hash.
- The path, the options and the choices do not count.

The hash covers the text of the setup file and of its includes, and nothing else. It does not cover:

- the saved settings files, beside the manifest or in the bundle, that `source` names and that a restore copies. A `content` or a value inside the manifest does count;
- `metadata.json` and other files of a bundle;
- the `--choices` file and every option;
- the engine: its version, its module catalogue, and so where a module writes;
- the state of the computer.

It finds a file that changed. It is too short to hold off a person who prepares two files with the same hash.

#### Hold a run to the file that was shown (`--expect-manifest-hash`)

`apply --expect-manifest-hash <hash>` starts only when `manifest.hash` of the file has this value. Pass the `manifest.hash` of the `plan` or the dry run that the person saw. With another hash the command fails with `MANIFEST_CHANGED` before it looks anything up, installs or writes. `error.detail` has `path`, `expected` and `actual`. The engine hashes the bytes that it then reads the setup from, so the file cannot change in between. `apply --dry-run` takes the option too. A missing or empty value fails with `MANIFEST_VALIDATION_ERROR`, and so does every other command with the option, also `plan`: it would not compare the file.

`commands.apply.flags` in `capabilities` lists the option. An engine without it refuses it, or in older versions ignores it, so check first.

`rebuild` sends it in `apply.manifest` and `verify.manifest`. Before engine versions with this section, `apply` sent an empty string, and `plan` and `verify` sent no `hash`. A client treats both as unknown.

### Apply result fields: `summary` and `actions`

App results are carried by `actions[]`, aggregates by `summary`. The apply
envelope has **no `items` field and no `counts` field** — `counts` belongs to
`capture`, `items` to `generations`. A consumer reading either from an apply
envelope reads a field that will never be present, and the failure is silent:
an absent optional field disables whatever depends on it rather than erroring.
Reconcile final per-app state against `actions[]`.

With `--dry-run`, a row has `maker` and `icon` from the save, by the rules for the rows of
[`plan`](#command-plan). What the save does not hold comes from the uninstall list of this
Windows when the app is there. On Linux, the icon of a Flatpak or Nix row comes from the lists of
apps on the computer. A run that changes something sends neither.

`dryRun` reports whether the run changed anything. On a dry run an app that
would be installed reports `status: "to_install"` and `summary.success` is `0`.
`to_install` is a dry-run-only status and is never final on a real apply, where
an app ends `installed`, `present`, or `failed`. Consumers presenting apply
results MUST distinguish a dry run and MUST NOT report installs or completed
setup for one.

A `failed` action carries a `reason` describing the cause. Alongside
`install_failed`, an install the user aborted by declining/dismissing an
elevation prompt reports `reason: "cancelled_by_user"` with an engine-authored,
jargon-free `message` a consumer can present verbatim. This is **additive**: the
`failed` status vocabulary and its summary/counting are unchanged — only the
reason code is new. It is derived from a documented allowlist of Windows/MSI and
winget exit codes (see `event-contract.md` for the full table); exit codes
outside the allowlist keep their prior `install_failed` classification. For
Chocolatey it is the answer in the permission window of Windows. For Homebrew it
is the answer in the [password window](#password-window-on-a-mac), and
`needs_administrator` says that the right password did not come.

When the source of Winget has no package with the ID, the installation ends with
the exit code `0x8A150014`, and the action has `reason: "not_found"`, as a Nix
item can have. `message` names the ID and the source. The app can be gone from
the source or have another ID now, so another try cannot help. A `version` that
the source does not have keeps `install_failed`.

The Nix packages of a run are added in one generation. When one of them cannot be
built (`build_failed`) or ships a file that another package already provides
(`file_conflict`), apply leaves out that package and adds the others in that one
generation, so the run ends `partial` instead of installing nothing. When no
single package is the cause, every package of the set reports `install_failed`. A
consumer that does not recognize the reason still handles the action as a normal
`failed` item.

### Package sources

A row in `actions[]` of `plan`, `apply` and `apply --dry-run`, and a package's item
event, has `otherSource` when the reference does not prove that the package comes from
the standard source of its driver. The value names the other source. A consumer that
offers a setup for review shows it. A reference that the engine does not recognize is
named in full, never assumed to be standard.

| Driver | Standard, so without `otherSource` | `otherSource` otherwise |
|--------|------------------------------------|-------------------------|
| `nix` | a plain package name; `nixpkgs#name`; the Nixpkgs revision of this or an earlier engine release, with a matching `narHash` if it has one | the part before `#`, for example `github:example/tools` |
| `winget` | always; the Microsoft Store shows in `source` as `msstore` | - |
| `chocolatey` | a plain package ID | the reference |
| `brew` | a plain name, `homebrew/core/...`, `homebrew/cask/...`, each also after `cask:` | the tap, for example `example/tools`, or the reference |
| `flatpak` | always; the engine installs from Flathub | - |

In `apply`, `version` is the installed version of a package that is there, when the
driver reports it. On any other row it is the version that the manifest asks for.

### `restoreModulesAvailable`

Lists the config modules of which this run can restore something on this system,
so a consumer can offer a choice of which settings to restore. Each entry:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Qualified module ID (e.g. `apps.vscode`) |
| `displayName` | string | Human-readable label; never empty |
| `entryCount` | integer | Restore entries resolved to this module; always > 0 |

Scoped to manifest contents, **not** to catalog modules matching the app list —
a catalog match is not evidence that the profile carries settings, and the two
diverge sharply in practice. A module appears exactly when at least one restore
entry that can run on this system resolves to it: by `fromModule`, else by the
entry's `source` path prefix (`./configs/<id>/…` or `./payload/apps/<id>/…`)
validated against the catalog, else from the manifest's declared
`configModules`. That holds for a manifest of every version. On Linux and macOS,
an entry with a Windows path or a registry value cannot run, and one under `~/`
can, also when the module has nothing for that system in the catalog. When none
of a module's entries can run, the module is not in the list, and a
`config_not_carried` warning names it. For a save without `captureOs`,
and for one that names Linux and has files of Windows, `plan` gives the same warning as
the dry run of `apply`, also with `--target`. Of a save whose `captureOs` is
another system the list has the modules with a file that comes to this one (see
[Settings files of another system](#settings-files-of-another-system)). When `--only` is active the
list is further restricted to the selected subset. Omitted when empty.

The list does not count config sets. A module whose settings the save holds only
as config sets is missing from it, and the `config-set` rows of `restoreEntries[]`
name that module.

When a manifest has restore entries but none can be attributed to a catalog
module, the field is omitted and a `restore_entries_unattributed` warning is
emitted, so an empty picker is distinguishable from a profile that genuinely
carries no settings.

`entryCount` is additive within schema 1.x.

### What a Person Added to an App (`additions`)

A save names the extensions of editors and the command-line tools that a person installed with npm, pipx, uv and the like. `features.additions` is `true` when the engine knows them. The form of an entry is in [profile-contract.md](profile-contract.md#what-a-person-added-to-an-app).

**`capture`** gives the list in `data.additions[]`, as it is in the save. It reads files and starts none of the programs. An update (`--update`) keeps what an earlier save had and takes the versions that this computer has now. `--only` takes the additions of the modules and the apps that it names, and `--exclude` leaves out those of an app that it leaves out. A file for others has none.

**`plan`** and **`apply`** give `data.additions[]` with one row for each entry, and `rebuild` gives it in `data.apply`. The fields of the save stay, and these come with them:

| Field | Meaning |
|-------|---------|
| `shop` | The public shop of this kind |
| `status` | See below |
| `reason`, `message` | Why, as a code and as a sentence. Absent when there is nothing to say |
| `command` | A line for a terminal, when the person brings it and the name alone is enough for that |
| `place` | The folder whose list has it now |
| `commandsIn` | The folder with its command, when a terminal does not look there yet |
| `afterApp` | In a preview: the app that the same run installs first |

| `status` | Meaning |
|----------|---------|
| `present` | It is there, in any version |
| `can_install` | A preview. `--install-added` installs it |
| `not_asked` | `--install-added` does not name it, or the run has no such option |
| `by_hand` | Endstate does not install it. `reason` says why |
| `refused` | The name has not the form of its kind (`invalid_name`). Endstate starts nothing for it |
| `waiting_for_app` | Its program is not there. It can come once the app is installed |
| `installed` | The list of the program has it after the run |
| `not_in_shop` | The shop does not have it, or not for this system |
| `failed` | The list does not have it after the run |

| `reason` | With | Meaning |
|----------|------|---------|
| `unknown_kind` | `by_hand` | A newer engine made the entry |
| `other_source` | `by_hand` | It did not come from the public shop, or the settings of its tool can name another index |
| `unknown_source` | `by_hand` | The list of an editor does not say where the extension came from, or this engine does not know the `source` in the save. Nobody asks a shop |
| `not_installed_by_endstate` | `by_hand` | Windsurf, Cargo, Go and .NET |
| `no_tool` | `by_hand` | Endstate found no program of this kind, and the setup brings none |
| `no_desktop_session` | `by_hand` | The editor needs a desktop, and nobody is signed in to one |
| `no_version`, `not_confirmed`, `shop_no_answer` | `by_hand` | The list does not say where the tool came from, and the public shop does not have this name in this version, or gave no answer |
| `shop_not_asked` | `can_install` | A tool of npm, pipx or uv that `--install-added` does not name yet. Endstate asks the shop about it only when it does, and installs it only when the shop has it in the saved version |
| `list_unreadable` | `by_hand`, `failed` | The list of the program could not be read |
| `too_slow`, `tool_failed`, `not_found_after` | `failed` | The program took too long, ended with an error, or said that it was done and its list does not have it |
| `not_recorded` | `failed` | The history could not be written. Without it an undo would not know the addition, so it was not installed |

**`--install-added <kind:name[,...]|all>`** of `apply` and `rebuild` installs additions after the apps and the settings, each in the newest version.

- Without the option a run installs none.
- A name that the save does not have, or an option without a value, is the error `MANIFEST_VALIDATION_ERROR` before anything starts.
- `all` is everything that a preview with the same option shows as `can_install`. With `--only` it is only what belongs to an app that `--only` names.
- An addition that fails stops no other one. When one that was asked for is `failed`, `not_in_shop` or `waiting_for_app`, the outcome is `partial`. `by_hand` and `refused` count only for an addition that the option names.
- When this account cannot write in the global folder of npm, the tool goes into `~/.local`, and `message` says so. The settings of npm stay as they are.
- The environment of a program has only what the program needs.

**What leaves the computer.** A list of npm, pipx or uv does not prove that a tool came from the public shop. So before Endstate installs one, it asks `registry.npmjs.org` or `pypi.org` for the name and the version. It asks only about the tools that `--install-added` names, or with `all` about each that can come, in a run and in a preview of one. A name of a private package is in that question too, and in a preview the warning `additions_shop_asked` says so. `plan` and a run or a preview without the option ask nobody: such a tool is `can_install` with the reason `shop_not_asked`.

**Warnings**, all additive:

| Code | Command | Meaning |
|------|---------|---------|
| `additions_unread` | `capture`, `plan`, `apply` | A list could not be read. `moduleId` names the app, when the catalogue has it |
| `additions_gone` | `capture` | A folder that had additions at an earlier save is gone. It comes once |
| `additions_not_carried` | `capture` | What a save does not hold: global packages of pnpm, Yarn and Bun, packages that were put into a tool of pipx or uv, the features of a Cargo program and the extensions of other profiles of an editor |
| `additions_refused` | `capture` | Names in no known form, which are not in the save |
| `additions_limit` | `capture` | There are more than a save holds |
| `additions_shop_asked` | `apply` | A preview with `--install-added` asked a public shop |
| `additions_are_programs` | `plan`, `apply` | A preview has an addition that can be installed. It is a program of its maker and runs with the rights of the person |

**The undo.** A run writes down each addition before it starts, and after it what the list has more than before, with the members of a pack of extensions. [`rollback`](#what-an-undo-does-with-the-additions) removes these.

### Driver Selection and Bootstrap

Package items returned by plan, apply, and verify include the resolved lowercase `driver`. On Windows, an omitted app driver resolves to `winget`; an explicit `chocolatey` app uses its `refs.windows` value only with Chocolatey. The globally known manifest driver names are `winget`, `chocolatey`, and `brew` (recognized case-insensitively). A known driver unsupported on the host is a visible skipped item. A globally unknown driver fails manifest validation. With `chocolatey`, the reference `all` fails with `INVALID_PACKAGE_REF`, because Chocolatey reads it as every package. An explicit driver is authoritative: unavailability or failure never falls back to another package manager.

An app has one reference on one system, the same in `plan`, a preview, `apply` and `verify`: the one in `refs` for that system. Without one, an app with `manual` is manual on that system, and no package manager gets it. On macOS such an app that names the driver of another system starts no setup of Nix, and `--prune` removes nothing for it. Any other app is skipped on Linux and macOS. On Windows it uses the first reference that is not empty, in the alphabetical order of the systems in `refs`.

`apply` reuses the existing backend-bootstrap flags for required optional drivers:

| Flag | Behavior |
|------|----------|
| `--bootstrap-backends` | Explicitly authorizes bootstrap of a selected missing optional backend, followed by executable verification before package mutation. |
| `--no-bootstrap` | Never bootstrap; visibly skip unavailable lanes and continue independent lanes. |
| neither | Emit the existing combined consent event, skip unavailable lanes, and continue independent lanes. |
| `--dry-run` | Report unavailable prerequisites without installing a backend or requesting mutating consent. |

#### One-Time Backend Setup on Linux

On Linux the `nix` backend counts as present only when the store that the engine uses answers, through the daemon or directly on a single-user installation. An installed Nix with a stopped daemon counts as absent.

When programs need the backend and it is absent, `plan`, `apply --dry-run`, `apply` without a bootstrap flag and `verify` succeed. They list each of those programs as skipped with the reason `backend_unavailable` (`plan` has it in the additive `actions[].reason`) and add one `backend_setup_required` or `backend_setup_manual` warning. The warning has `driver: "nix"`. Its message gives the number of programs, says that the setup happens once and needs the administrator password, and names no backend product outside a command. When the setup gives the account a lasting right, as on openSUSE, the message says so. When no selected program needs the backend, the result has no such warning.

Without the backend no command can look for a program that needs it. In `apply`, `rebuild`, `restore` and `verify`, live and in a dry run, the config sets of such a program keep the reason `target_detection_failed`. Their `message` says that Endstate cannot use Nix on this computer, which is true for an absent Nix and for one that does not answer. `remediation` says to set Nix up, or to repair it if it is installed. The items of `verify` have no `remediation`, so there `message` ends with it. `plan`, and an `apply` without `--enable-restore`, give no answer for each config set.

In a dry run the preferences of such a program keep the reason `setting_owner_unavailable`. Beside a program with `backend_unavailable`, a consumer MUST NOT show these two reasons as settings that will not come back, unless the run that follows goes without the setup. The text of a preview lists such settings, and their programs, as waiting for the setup. A preview with `--no-bootstrap` lists them as staying when the engine could have done the setup, because the printed command goes without it. A preference of a program from a package that its module does not name never waits, because the run does not bring it. The text also lists as waiting the settings of a program which the run would install.

With `--bootstrap-backends`, `apply` runs one of these setups:

| Host | Setup |
|------|-------|
| Fedora that installs packages | Installs `nix` and `nix-daemon` from the `fedora` and `updates` repositories and enables `nix-daemon.service`. A repeated setup finishes one that stopped half-way. |
| openSUSE Tumbleweed or Slowroll that installs packages | Installs `nix` and `acl` with `zypper`, unless both are installed, and enables `nix-daemon.service`. A non-zero exit of `zypper` counts as a failure only when Nix is not there afterwards. openSUSE lets only the group `nix-users` reach the daemon, so the setup gives the person two lasting rights: the membership in this group, which counts from the next sign-in on, and an access entry on the folder of the daemon's socket, which counts at once. The account name comes from the user ID. Without a name the setup stops before the password with `backend_setup_failed`. It also repairs a setup of the official installer that stopped at SELinux. |
| Another Linux system without Nix | Runs the official Determinate installer. |
| A Linux system where Nix did not come from the packages above and its daemon is silent | Enables and starts `nix-daemon.service`. |

On openSUSE, both rights last until somebody takes them back. These two commands do that:

```bash
sudo /usr/bin/gpasswd --delete "$(/usr/bin/id -un)" nix-users
sudo /usr/bin/setfacl --remove "user:$(/usr/bin/id -un)" /var/lib/nix/nix/daemon-socket
```

A run in a terminal prints them before it asks for the password.

After a setup from packages of Fedora or openSUSE, the engine uses the client of the package, `/usr/bin/nix`, whatever `PATH` says, in this run and in later ones. A finished installation of the official installer keeps its own client, and `ENDSTATE_NIX_BIN` goes before both.

The engine runs the setup directly as root, and through `sudo` when its standard input is a terminal. On these systems of Fedora and openSUSE, without a terminal, it makes one call through `pkexec`, which shows the system's authorization window. Any other host needs root or a terminal: the engine starts nothing and reports `backend_setup_manual`.

A setup that does not end with a working backend adds one warning that names the outcome. The run skips the programs that need the backend, continues the other lanes and reports the outcome `partial`. Raw tool output appears only in the `error` event.

#### One-Time Setup of Chocolatey on Windows

When apps need `chocolatey` and it does not answer, `plan`, `apply --dry-run`, `apply` without a bootstrap flag and `verify` succeed. They list each of those apps as skipped with the reason `backend_unavailable` and add one `backend_setup_required` warning with `driver: "chocolatey"`. Its message gives the number of apps, says what Chocolatey is and that Windows asks for an administrator's yes. When the setup cannot start on this computer, the code is `backend_setup_blocked` instead, the message says what to do first, and `apply` sends no consent event. That is so without Winget, and for a Chocolatey that is there and does not answer: Endstate changes no Chocolatey that it finds.

With `--bootstrap-backends`, `apply` runs one command and downloads nothing itself:

```text
winget install --id Chocolatey.Chocolatey --exact --source winget --accept-source-agreements --accept-package-agreements
```

Winget checks the installer against the hash in its own catalogue, and the installer asks Windows for the administrator. Then `apply` looks for Chocolatey in its folder, so the same run installs the apps without a new sign-in. Chocolatey counts as set up only when it answers, whatever Winget returned. Another outcome adds one warning, `backend_setup_cancelled`, `backend_setup_not_authorized`, `backend_setup_blocked` or `backend_setup_failed`. The apps are skipped with `backend_unavailable`, the other lanes go on, and the outcome is `partial`. No app goes to another package manager. `--no-bootstrap` adds no warning.

A process without administrator rights asks Windows for them when it installs or removes a Chocolatey package. One question covers all packages of a run that have no `version` in the setup, and each package with a `version` needs one more. In a run with very many packages, Windows can ask again. When the person says no, each of these apps is `failed` with the reason `cancelled_by_user`, also the ones that were not started, and the run asks for no further Chocolatey package. A rule of the organisation gives `install_failed`. A process that has the rights asks nothing.

An undo leaves the packages of Chocolatey, and `rollback --remove-apps` removes the ones that the person picks. It never removes a Chocolatey that was there or that `--bootstrap-backends` set up. When a package of Chocolatey stays or is removed, the `warning` says that Chocolatey itself stays, for an undo and for a removal, in the preview and in the answer. A save can also have Chocolatey as an app of its own (`Chocolatey.Chocolatey`). An undo then names it with `package_left` like the other apps that stay, and the person can pick it for a removal. The `warning` of that removal says that it can also delete apps that came through it.

Winget is operating-system provided and is never bootstrapped. A Chocolatey reboot-success remains a successful action with `rebootRequired: true`; the field is omitted when false and is not mirrored into `warnings`. When one question covered several packages, each installed one of them has the field.

When the check for a selected optional driver itself fails, `apply.data.warnings` includes `{"code":"optional_driver_unavailable","message":"...","driver":"chocolatey"}` alongside the visible action. No warning authorizes fallback or replaces the action's own status and diagnostic.

When routed package entries qualify for the runtime ownership advisory described under **Command Warnings**, `apply.data.warnings` appends `possible_duplicate` without suppressing either action. This applies equally to dry-run and live results.

#### Password window on a Mac

Some casks have an installer package, which Homebrew runs with `sudo`. When `install`, `upgrade` or `uninstall` of a cask gets no terminal, Endstate gives `sudo` a window of macOS that asks for the password. It names Homebrew, the app, and what happens with it.

- It comes only in the desktop session of an account in the group `admin`, and not when the person has set `SUDO_ASKPASS`. An update always runs without a terminal, so there it comes for a command in a terminal too.
- It comes for each app that needs it, mostly once. When the person goes on without the password, or gives no answer in ten minutes, no other one comes for this app, and the reason is `cancelled_by_user`. Homebrew goes on without the password when only a service needs it: an update that then fails for a known cause, such as a full disk, has the reason of that cause. After a wrong password it asks again and says so, three times for one step. When Homebrew then fails, the reason is `needs_administrator`.
- It comes again for the same app when `sudo` has forgotten the password before Homebrew is done. That window says what can already be gone, and waits twelve hours. After a no there, the row of an update has `checkApp`.
- With `--bootstrap-backends`, the installer of Homebrew gets such a window too on a Mac without Homebrew. It comes more than once, and each one waits twelve hours.
- The engine does not have the password. It goes from the window to `sudo`. No event, log, argument, variable or file has it.
- Homebrew can leave out a step that needs the password and still update or remove the app, for example when only a service belongs to root. The list of installed packages decides what a row says. So an app can be `updated`, or gone after an undo, without the password. The undo then has a `warning` that parts of an app can still be there.
- No event says that the window is open. A client says before a run that macOS can ask.

### Generation-Aware Configuration Output (Apply, Restore, and Rebuild)

When restore-capable input contains configuration payloads, apply, standalone restore, and rebuild add `configResolutions[]`, `configResolutionSummary`, and `restoreItems[]` to their command data. This is additive in stdout schema `1.0`. Application-install `items[]`/`actions[]` remain unchanged. If the input contains no config payloads, these config fields are omitted, unless a restore entry failed: then `apply` and `rebuild` add them, and `restoreItems[]` names the entry. If config payloads are present, no config field is omitted: all arrays are present and use `[]`, never `null`, when empty; `reason` and `remediation` use `null` when absent.

```json
{
  "configResolutions": [
    {
      "captureId": "apps.example-preferences-instance-a",
      "moduleId": "apps.example",
      "configSetId": "preferences",
      "sourceInstance": {
        "id": "instance-a",
        "detectorId": "photoshop-install",
        "rawVersion": "25.0.0",
        "normalizedVersion": "25.0.0",
        "evidence": { "kind": "installed-app", "value": "Adobe Photoshop 2024" }
      },
      "sourceInstanceId": "instance-a",
      "targetInstanceId": "instance-b",
      "targetCandidates": [
        {
          "id": "instance-b",
          "moduleId": "apps.example",
          "detectorId": "photoshop-install",
          "rawVersion": "26.0.0",
          "normalizedVersion": "26.0.0",
          "evidence": { "kind": "installed-app", "value": "Adobe Photoshop 2025" },
          "targetGeneration": "g2",
          "restoreModuleRevision": "<sha256-b>"
        }
      ],
      "sourceGeneration": "g1",
      "sourceGenerationFingerprint": "<sha256>",
      "targetGeneration": "g2",
      "resolution": "migrate",
      "reason": null,
      "migrationPath": ["g1", "g2"],
      "captureModuleRevision": "<sha256-a>",
      "restoreModuleRevision": "<sha256-b>",
      "resolvedTargets": [],
      "status": "restored",
      "label": "Will be upgraded",
      "message": "Settings will be upgraded from g1 to g2 before restore.",
      "remediation": null
    }
  ],
  "configResolutionSummary": {
    "total": 1,
    "direct": 0,
    "migrate": 1,
    "incompatible": 0,
    "unknown": 0,
    "legacyUnverified": 0,
    "selected": 1,
    "skipped": 0,
    "failed": 0
  },
  "restoreItems": []
}
```

`sourceInstance` and every `targetCandidates[]` member carry portable, non-secret identity and version evidence. Host-local target roots and locators are internal engine data and never appear in command results. `targetCandidates[]`, `migrationPath[]`, `resolvedTargets[]`, and `restoreItems[]` are non-null arrays. The engine authors each row's distilled `label`, `message`, nullable `remediation`, and technical details. GUIs render those values verbatim and do not reconstruct them from versions, candidates, modules, or bundle data.

`resolution` describes source/target compatibility and is exactly `direct`, `migrate`, `incompatible`, `unknown`, or `legacy_unverified`. Application versions are evidence for selecting config generations; they are not a pairwise compatibility result. Stable reasons include `downgrade_unsupported`, `migration_path_missing`, `ambiguous_target_instance`, `ambiguous_generation`, `target_not_detected`, `mapped_target_not_detected`, `mapped_target_incompatible`, `target_collision`, `app_running`, `process_observation_failed`, `payload_integrity_failed`, `unsupported_module_schema`, `catalog_module_missing`, `config_set_missing`, `source_generation_unknown`, `source_generation_definition_changed`, `recovery_required`, `restore_filtered`, `restore_not_enabled`, `target_detection_failed`, `staging_validation_failed`, `backup_failed`, `journal_intent_failed`, `commit_failed`, `target_validation_failed`, `journal_completion_failed`, `settings_strategy_unavailable`, `home_manager_import_required`, `home_files_would_be_removed`, `desktop_change_refused`, `setting_conflict`, `other_version_chosen`, `only_another_folder_fits`, `first_start_needed`, `app_not_in_setup`, and `already_up_to_date`.

Four reasons are for an app with a settings folder for each version:

| `reason` | Meaning |
|----------|---------|
| `other_version_chosen` | The save holds several versions of the settings, and another one comes first for the folder. It never comes when the save holds one version. See *Explicit Target Mapping*. |
| `only_another_folder_fits` | These settings do not fit the folder of the installed version, or the newest folder when the installed version is not known. The save can hold one version or several. It fits another folder, and nothing goes there without a choice. |
| `first_start_needed` | The app is there, or this run installs it, or its module names no package, and the settings folder of the installed version is not there yet. Folders of other versions can be there. The `remediation` says to start the app once and to close it, and has the command that restores this module alone. The files of LibreOffice have the same reason for another cause (see below the table). |
| `app_not_in_setup` | The setup does not install the app, and the engine found neither the app nor its folder. |

`first_start_needed` also comes in a row with `configSetId: "legacy"`, for the whole files of LibreOffice. Its first start copies presets into the profile, also over files that are there already, and then sets `ooSetupInstCompleted` below `/org.openoffice.Setup/Office` in `registrymodifications.xcu`. The engine knows this sign and the profile, so no module declares them. While the sign is missing, a restore writes no whole file of a module into the profile, and a preview says the same. An entry that names no module is part of the setup's own part and does not wait: it is written, with the warning `restored_before_first_start`. The row is `skipped`, its `label` is **Not restored**, and its `remediation` has the command that restores this module after the start. For files of a save from another system it asks for another `apply` instead (see *Settings files of another system*). `apply` then has the outcome `partial`. The reason is the same when the engine cannot read or understand that file. It then does not know whether LibreOffice was started, so the files wait also when it was. The `message` says so, and the `remediation` says that a start can write the file anew. The files do not wait when an entry of the same module restores exactly this file and the saved file has the sign, as in an older save. An entry for the whole profile folder does not count, also with the sign inside. For a profile on a network share, a preview does not look, and the restore decides. The engine does not write the sign, and no module can name it as a preference. It sees only that file. A sign that the installation, an extension, a Windows policy or dconf sets is out of its sight: LibreOffice then copies no presets and may never write the sign into the file, so the files keep waiting. One sentence is true for each case of this reason: "Its settings can come back only after a start of the app."

`target_not_detected` stays for an app of the setup that is not there after a live run, and for an app that the setup does not install when the package manager did not answer. The `remediation` then says so.

`status` is independent from `resolution` and is terminal in the envelope. It is exactly:

| Status | Meaning |
|--------|---------|
| `planned` | Dry-run only; the selected set passed compatibility, integrity, preflight, staging, and validation |
| `restored` | Live transaction reached and validated desired state and durably recorded completion |
| `skipped` | No target mutation was attempted because non-execution was intentional or safely required, including filtering/consent, unknown/incompatible resolution, absent/incompatible mapped target, `app_running`, a desktop change that the engine refused, or already-up-to-date state |
| `failed` | The selected set failed before any target mutation, so rollback was unnecessary |
| `rolled_back` | Mutation began, failed, and rollback durably restored and verified complete pre-run state |
| `rollback_failed` | Mutation began and complete restoration could not be proven; no later config-set mutation starts in the run |

For `failed`, `rolled_back`, and `rollback_failed`, `reason` retains the primary execution failure. Rollback outcome is carried by `status`; it never overwrites that cause. `configResolutionSummary.selected` counts `planned`, `restored`, `failed`, `rolled_back`, and `rollback_failed`; `skipped` counts `skipped`; `failed` counts `failed`, `rolled_back`, and `rollback_failed`.

Legacy manifest/bundle v1 payloads are represented as `legacy_unverified` with unknown generation fields omitted. Every explicit schema-v1 module lane uses `configSetId: "legacy"` and the deterministic, domain-separated capture ID returned by `bundle.LegacyCaptureID(moduleId)`. A lane with a `registry-import` entry that fails its check before the first write, for example because of a line in the file that the engine does not read, is `failed` with the reason `staging_validation_failed`, and its `message` ends with the target of the entry and the cause. Anonymous inline restore actions without a module-lane association remain ordinary `restoreItems[]`; the engine does not fabricate config-resolution rows, instances, versions, or generations for them. Legacy lanes retain explicit restore consent, conflict handling, backup, journal, and revert. Invalid manifest-v2 generation provenance never becomes `legacy_unverified` and never falls back to a flat restore path.

Schema-v3 config captures add `sourcePlatform` and retain `captureModule.schemaVersion: 3` for the authored snapshot. Source platform is required and must match instance evidence when present. Legacy schema-v2 captures remain Windows-scoped. Generation IDs remain local; module, platform, config set, and generation qualify their identity.

Schema-v3 Linux generations can declare a `desktop` instance detector and
`capture.desktopValues` entries. Each entry contains `target` and `dest`.
A `desktop-value` restore declares `source` and `desktop`.
A GNOME target contains `schema`, the backing directory `path`, `key`, and
`type: "boolean"`. Its identity is `gsettings:<path><key>`, preserving case.
Different schemas that name the same backing key have conflicting ownership.
A KDE target instead contains `file`, `group`, optional `subgroups`, `key`, and
`type`, which is `"boolean"`, `"integer"` or `"string"`.
`file` is one file name under `${xdg.config}`, never a path. `subgroups` is an array
of at most 8 names for the groups nested below `group`, outermost first; each
name follows the rules of `group`. Its identity is
`kconfig:<file>[<group>][<subgroup>]...<key>`, preserving case, so a target without
`subgroups` keeps `kconfig:<file>[<group>]<key>`, and the same key under another
parent is another value.
An `integer` target also contains `min` and `max`: signed 32-bit integers with
`min` at most `max`, either of which may be `0`. A `string` target contains
`format`, one of `desktop-file-id` (`[A-Za-z0-9._-]+` ending in `.desktop`, with a
non-empty stem), `plugin-id` (dot-separated labels of `[A-Za-z0-9_-]+`), or
`program-name` (one token of `[A-Za-z0-9._+-]+` that starts with a letter or digit,
so no path separator, space, `~`, `$`, or quote). A boolean target contains no
bound and no format.
The bounds and the format apply to desired values only: captured output, the
payload, restore, and apply. They never apply to a stored value, so a user whose
stored value lies outside them can still apply a value and revert restores exactly
what was there. They are no part of the identity, and a key's detector, capture,
and restore declarations must agree field for field, `min`, `max`, `format`, and
`subgroups` included. A GNOME target is boolean only, with no `subgroups`.
A target declares exactly one of the two shapes. A filesystem target at the KDE
file, or at a directory above it, conflicts with the value. Distinct keys in one
file coexist.

The portable payload contains only desired user state. Its canonical JSON is
`{"type":"boolean","present":false}` or
`{"type":"boolean","present":true,"value":false}`, with the boolean value
as captured and one final newline. An `integer` payload is
`{"type":"integer","present":false}` or `{"type":"integer","present":true,"value":300}`:
the value is a JSON number in canonical decimal (`0` or `-?[1-9][0-9]*`) within the
signed 32-bit range. A `string` payload is `{"type":"string","present":false}` or
`{"type":"string","present":true,"value":"konsole"}`: the value is a JSON string of
1 to 255 bytes of printable ASCII with no backslash and no leading or trailing
space. `min`, `max`, and `format` never appear in a payload.
The maximum payload size is 1024 bytes.
Unknown fields, other types, duplicate fields, trailing data, and contradictory
presence are invalid. A payload whose type differs from its target's type, whose
integer lies outside the target's bounds, or whose string does not match the target's
format, is refused before any write. The refusal names the key and, for a string, its
format, never the value. Inherited defaults remain outside the portable payload.

Desktop source evidence uses `type: "desktop"`, `backend: "gsettings"` or
`backend: "kconfig"` to match the target, and `platform: "linux"`, without
package identity or private runtime scope. The instance version evidence is the full
release of the running desktop: the version that GNOME Shell states, such as `51.2`, or
the version that KWin states, such as `6.8.4`. A module's generation version ranges
decide on that evidence.
Standalone content verification compares the captured user override or absence.
Desktop-bearing private journal intents use version 2 and bind prior and desired
state to the resolved runtime scope. An intent that holds a non-boolean desktop
target or value, or a target with `subgroups`, uses version 3, so an engine that
knows neither refuses it by its header; boolean intents stay version 2 and byte-identical. Existing intents
retain version 1 unchanged.

The catalog ships four desktop modules in the `desktop` tier, for Linux only:

| Module | Setting |
|--------|---------|
| `desktop.gnome-clock-show-date` | `gsettings:/org/gnome/desktop/interface/clock-show-date` |
| `desktop.kde-electric-border-maximize` | `kconfig:kwinrc[Windows]ElectricBorderMaximize` |
| `desktop.kde-key-repeat-delay` | `kconfig:kcminputrc[Keyboard]RepeatDelay`, in milliseconds, 100 to 5000 |
| `desktop.kde-key-repeat-rate` | `kconfig:kcminputrc[Keyboard]RepeatRate`, per second, a whole number from 1 to 200 |

The `versionRange` in each `module.jsonc` is the one statement of the releases that a
module supports. It starts at the oldest release with a live acceptance run and stays
open towards later ones, so a desktop upgrade keeps a captured setting. Once the engine
knows the release, the range decides before any other check, any command and any write:
outside the range the set is `skipped` with reason `unknown_generation`, whatever else
that desktop lacks. A pre-release, such as GNOME `51.rc`, counts as its major. An ordinary
capture passes over an unsupported release without a diagnostic. The diagnostic `detail`
of a capture that names the module, and the resolution `message` and `remediation` of
apply and verify, name the desktop, its release, the supported releases and what the
person can do. A value captured on a supported release and applied on an
older, unsupported one is skipped that way, and nothing is written. No string or nested KDE
module ships yet.

A capture on Linux includes the settings of the desktop that runs, as it includes the
other settings of the catalog, and `--sanitize` and `--portable` leave them out. Restore
still needs `--enable-restore`. The engine proves the desktop by its running shell: GNOME
Shell for GNOME, and the program that reads the file, such as KWin, for Plasma. A session
bus alone, as a remote login has, is not enough. Neither is another desktop that owns the
bus name of GNOME Shell or of KWin without stating the release: it counts as a desktop
that does not run. No session bus, or a socket on which nothing listens, counts as no
session; a bus that exists but denies access or does not answer is an error with its
cause. An ordinary capture reports no
failure for a desktop that does not run. When neither desktop runs, one is installed and
the capture has no graphical session at all, it adds the warning
`desktop_settings_not_read`. A
capture that names a desktop module with `--only` reports `instance_discovery_failed`
with the cause, and when the capture would hold nothing else, `CAPTURE_FAILED` names the
cause. A desktop setting that was only found along the way, often an unchanged default,
does not make a setup: an ordinary capture that found nothing else fails as before.

The GNOME backend reads, writes, and resets values through the `dconf` command and
checks the schema with `gsettings`. A desktop refusal reports one stable reason per
cause, with the same reason whether the engine finds it when it detects targets or when
it prepares the set for restore, and whichever key meets it. Capture reports
`instance_discovery_failed` and names the cause in diagnostic `detail`. Apply and verify
report `target_detection_failed` when the desktop could not be read
(`desktop_runtime_unavailable`, `desktop_schema_unavailable` or
`desktop_database_unavailable`). They report `desktop_change_refused` for every other
refusal (`desktop_profile_unsupported`, `desktop_scope_unproven` or
`desktop_value_unsupported`): the engine read the desktop and did not change the
setting, because it cannot make or undo the change safely, or the desktop would ignore
it. The set is `skipped` in both cases, and a refusal that the backend raises while the
engine prepares the set is never `backup_failed`, because nothing was written to any
target. Apply and verify append `Cause: <sanitized error>` to the resolution `message`.
For a desktop refusal the cause names an unavailable session, an unsupported profile, an
unproven writer scope, an unavailable database, or an unsupported stored value, by schema
and key, and names the file to act on, written `~/...` under the home directory however
the session spells it and by its system path elsewhere; the backend words it without the
home or runtime directory. The cause of any other `target_detection_failed` failure has
host paths redacted. That text is not a stable machine reason; consumers render it and do
not branch on it. Each `restoreItems[]` entry of a set refused while it is prepared has
status `failed` and carries the refusal as its `error`. A refusal found only while
writing, such as a lower layer that appears after the plan, is no preparation refusal: it
fails inside the transaction and reports through the commit and rollback path, with
`commit_failed` and the rollback status. An unsupported stored value is never reported as
absence. The resolved runtime scope is private
journal data and never appears in results or events.

The KDE backend reads and classifies the user KConfig file itself and writes
through `kwriteconfig6` or `kwriteconfig5` for the proven Plasma major. Any other major
is refused by name. Before a capture and an apply of a `kwinrc` target it checks the
group, the key and the type in `config.kcfg/kwin.kcfg`, the description that KWin installs
in a system data directory. A key that is not there, or that has another type, is
`desktop_schema_unavailable`, and so is a missing description, with the file to install. For a
`kcminputrc` target it checks `keyboardmiscsettings.kcfg` in the same way when that file is there, and
a missing one refuses nothing, because KWin does not need it. A target in a file for which
the engine knows no description is refused with the same reason. Its
refusals use the same stable reasons and cause text. The cause names a missing
Plasma session or writer tool, a session that reads another configuration
directory, a kiosk lock that makes KDE ignore the user value, an unreadable or
foreign-owned file, or an unsupported stored entry. An empty, marked, localized,
escaped, or duplicate entry is unsupported, never absence. A `[$d]` deletion
marker is a marked entry, so it is unsupported. For an `integer` target
the stored entry must be canonical signed 32-bit decimal: `1.5`, `0300`, `+5`, an
empty entry, or a number beyond 32 bits is unsupported, never truncated and never
range checked. This holds for a key that KDE types as a Double, such as the
screen locker `Timeout`: the engine manages it as whole minutes, and any other
spelling is unsupported. For a `string` target the stored entry must be 1 to 255 bytes
of printable ASCII with no backslash and no leading or trailing space, and is never
checked against the format. The writer receives an integer or a string after `--`,
so a negative number or a leading dash is never read as an option, and it receives
one `--group` per group segment. Reads and captures do
not need the writer tool.
Integers, strings, nested groups and every `kdeglobals` target need Plasma 6. On a Plasma 5
session the backend refuses them for a read and for a write before it runs any command,
and the cause names the Plasma 5 tier; a top-level boolean target outside `kdeglobals`
stays supported there.
A lock on the target's own nested group makes KDE ignore the value and refuses it
before any write, while a lock on a parent group or a sibling group refuses nothing.
`kdeglobals` is a valid target file. KDE reads a lower layer under the user's copy, so
a change whose prior or desired state is absence is refused before any write when a
lower layer defines the group and key, because the writer would then leave a `[$d]`
marker that the engine cannot read back. The lower layers are the union of the
session's own cascade (`XDG_CONFIG_DIRS` and `system.kdeglobals`, each as the session
reads them), the machine-wide `kderc`, which is always scanned, and the directories the
writer tool reads (`/etc/xdg`). A session that reads another configuration directory than the writer's
default is refused for every change of the file. A lower layer the engine cannot
read refuses an absence state too. The refusal comes when the set is prepared, in a
preview as in a live run, so no write happens and `restoreItems[].error` names the
lower file; the resolution reports the refusal as the paragraph above describes. A change between two values is not refused, and revert restores an absent
state only while no lower layer defines the key. A `kcminputrc` target has the same rule, with the
files of that name in the system directories as its lower layers. The engine tells the running
session about a change of `kcminputrc`, also in a revert. On Wayland the change comes at once, and no
warning about it is given. In another session the item carries the warning `This change comes at the
next sign-in.` Any other restored KDE row in apply carries an item warning in
`restoreItems[].warnings` that says KDE applies the value when the program that reads
the file next reloads its configuration or the user logs in again, and names that
program: KWin for `kwinrc`, `kscreenlockerrc`, `kcminputrc` and `kdeglobals`, and PowerDevil for
`powerdevilrc`. Revert results carry no such note. When the capture holds no value for a setting
and the user has one, the item, in a preview too, carries the warning
`Your own choice for this setting is removed, and the desktop's default applies.`

Generation resolution data and `config-resolution` events add optional `sourcePlatform`, `targetPlatform`, `mappingId`, and `targetConfigSetId`.
`configSetId` retains source identity; `targetConfigSetId` identifies a mapped target set and otherwise defaults to the source set.
A different target platform requires an authored one-step mapping from the current target catalog, including explicit source-fingerprint acceptance and target validation.
Explicit target-instance selection supplies no mapping authority.
Missing acceptance returns `platform_mapping_missing` and writes no target configuration.
Snapshots supply verified source evidence; the trusted current catalog supplies executable mappings and restore declarations.

Mapped sets report `resolution: "migrate"`, including when both platforms use the same local generation ID.
Their journals record both platforms, the mapping ID, the target set, and the transferred members that committed validations check.
Older journals retain their existing meaning and remain readable.
Target restore exclusions, secrets, and scoped capture exclusions apply before backups or target writes.

Concrete `restoreItems[]` retain all existing fields. Items produced from a generation-aware config set add optional `captureId`, `configSetId`, `targetInstanceId`, `sourceGeneration`, and `targetGeneration` fields so actions remain traceable to the resolution plan.

Each `restoreItems[]` entry may carry an optional `label` string. It holds the authored `reason` text of the restore entry, for example "Keyboard repeat delay". The engine sets it for every restore type when the entry declares a reason, in a live run and a dry run. It omits `label` when the entry declares none. The streamed `restore-item` events carry the same `label`. A consumer may show `label` as the item's name instead of `target`. This optional field is additive in schema `1.0`.

#### Restore item status meanings

Each `restoreItems[]` entry has a `status` from this unchanged vocabulary, and each status has one meaning:

| Status | Meaning |
|--------|---------|
| `restored` | The action changed the target. In a dry run, the action would change the target and nothing was changed. With the `reason` `network_path_not_checked`, the dry run did not compare the files (see *Paths on a network share* under `plan`). |
| `skipped_up_to_date` | The target already has the desired state, so nothing needed to change. A file that differs from the saved one only in what a rule in `secrets.withoutLogin` leaves out of a save has it too. An optional `delete-glob` action whose target directory is absent reports this status, because there is nothing to delete. |
| `skipped_missing_source` | An optional input is not included in the saved setup. |
| `failed` | The action could not complete; `error` says why. A required input that the saved setup does not include fails with `error` "The saved setup does not include this required file."; `source` carries the path. With the `reason` `target_collision`, the entry names no module and met a place that another part of the setup writes, so the run did not try to write it. |

**A file that is open in another program.** Windows does not replace or delete a file that a program holds open. An entry of any type that writes files is then `failed`, never `restored`, and it leaves the open file as it was. The engine goes by the error number of Windows, so the language of Windows changes nothing. `error` is one of these plain texts, which a consumer shows as it is:

- For one file: "settings.json is open in another program. Close it and set up again."
- For a `copy` of a folder: each file that was not written, by its path in the folder, with `/`. The other files of the folder are written and stay: "a/one is open in another program. Close it and set up again. The other files of this folder were set up." Several files read "These files are open in another program: a/one, a/two. Close them and set up again." An open file that already has the saved content is not named, and does not make the entry fail.
- When the program does not let others read the file, the engine cannot copy it for the undo. It then writes nothing for the entry, and names that file.

Such an entry makes the `outcome` of `apply` `partial`. A revert undoes what the entry wrote. A dry run does not write, so it does not find such a file.

A config set is written as a whole or not at all, so an open file rolls the whole set back. Its items then have one of the same texts as `error`, with the file. The rollback does not write a file that the set had not changed, so an open file that stayed as it was does not stop it.

**A settings file that is too large.** `merge-json`, `merge-ini` and `append` read two files into memory: the one of the save, of at most 4 MiB and 200,000 lines or JSON values, and the one of the computer, of at most 16 MiB and 1,000,000. JSON has at most 100 levels. A `registry-import` file has at most 32 MiB and no limit of its own for lines. An entry over these limits is `failed`, writes nothing, and has the `error` "settings.json is too large to be set up, so nothing was changed." A config set with such a file, or that copies one of more than 1 GiB, is not written, and its `message` has the same sentence.

A `copy` whose source is itself a link, or a folder that holds one, is `failed` in a dry run too, with the `error` of the run, unless a file behind such a link already equals the target. The run then writes nothing for the entry. Every other type reads the file that the link leads to. A link among the folders on the way to a source file is followed.

A dry run decides each outcome before any backup write, so it writes no file under the backup root, and each dry-run item reports `backupCreated: false` and no `backupPath`. The streamed `restore-item` events carry the same statuses with an engine-authored plain-language `message`. In a dry run, that message says what would happen and never claims a restore; `event-contract.md` lists the messages.

If durable journal intent cannot be written, the affected config set is `failed` before mutation with `journal_intent_failed`. A completion-record failure uses `journal_completion_failed`; journal errors are never ignored or represented as successful restore. Before a new restore-capable mutation, an unrecoverable pending intent reports `recovery_required` and prevents all new config mutation. An intent that holds a desktop value prevents only the config sets that share a target with it; see "Desktop settings in a revert".

### Explicit Target Mapping

Apply, standalone restore, and rebuild accept repeatable `--restore-target <captureId>=<targetInstanceId>`. Module-level `--restore-filter` applies first. Malformed mappings, duplicate mappings for one capture ID, and mappings to unknown or non-targetable capture IDs return `INVALID_RESTORE_TARGET` with engine-authored message and remediation before installation or configuration mutation. After final post-install detection, a well-formed mapping to an absent/incompatible target skips only that config set with `mapped_target_not_detected` or `mapped_target_incompatible`; successful installation is not rolled back.

The engine automatically maps only one viable target, one unique exact-version target, or the one viable target that belongs to the only installed version of the app. For a target that is the settings folder of a version, one viable target is not enough: rule 3 below decides. Otherwise several viable side-by-side targets report `unknown` / `ambiguous_target_instance`. The `targetCandidates[]` of such a row are only the targets that can take the settings, so each choice works. When no target can, the row has the reason of one target, that of the installed version or else the newest, and is not ambiguous.

A save can hold one config set from several versions of an app. The engine gives out the targets in this order:

1. A mapped version gets the target of its mapping, and no other version does.
2. Each target goes to the saved version with the same number that the same detector found, and first to the one that was saved from the same `targetInstanceId`.
3. The newest of all saved versions that a remaining target can take goes into it. When that version already has a target, the remaining target stays as it is.

So without a mapping, settings go only into the folder of the same version, or into the folder of the only installed version. When the installed version is not known, settings of another version go into the newest folder only if no other free folder could take them. If several could, the reason is `ambiguous_target_instance`. Nothing goes into any other folder. When the installed version is known and has no folder, the settings that would go there wait: their row is `skipped` with the reason `first_start_needed`, names the installed version, and has no `targetInstanceId`. The `remediation` says to start the app once and to close it, has the command that restores this module alone, and can have the option for a folder that is there. The run is then `partial`. A saved version waits only when no version that is as new or newer has a target or a mapping.

Every other saved version is `skipped` with the reason `other_version_chosen`, or with `only_another_folder_fits` when it does not fit the first folder that the rule names. Its row has the `targetInstanceId` of the target that it can take instead, its `message` names its version and why it stayed out, and its `remediation` is the finished `--restore-target` option. A saved version whose payload is damaged keeps its place, so no older one is written in its stead, and the `message` says that the target gets nothing. Two saved versions with the same number, the same detector and no mapping report `target_collision`, each with the option that writes it. A mapping holds for one run.

A target of the installed version that gets nothing is named in the `message` of a row, and the `remediation` has the finished option for it. When the caller gave a mapping for these settings already, the `remediation` says that the new option replaces it. When no intact saved version fits the target, the `remediation` says to set the settings there by hand. The same holds for each target of a version that is newer than the newest one that got settings. The item of `verify` for a checked configuration names these targets in its `message`. The outcome does not change for this alone. So a row with the status `restored`, `planned` or `skipped`, also with `already_up_to_date`, can have a `remediation`.

When settings go into a target of another version, the row keeps `resolution: "direct"`. Its `label` is **Other version**, and its `message` names the version of the settings and that of the folder, also in a dry run. When the installed version is not known and the settings go into an older folder than their own without a mapping, the `remediation` says: "If you use a newer version, start it once and close it. Then restore again." When no folder belongs to the only installed version and no row has the reason `first_start_needed`, the `message` of the newest saved version also asks for the first start of the app and another restore. An installed version that is older than every folder counts as not known, because it can be a build number. Before the setup has installed the app, a dry run does not know its version, so it can name a write that the run then does not do, because the settings wait for the first start.

One case has no such answer. A save that Endstate 2.39.1 or earlier made of PyCharm Professional names the folder of version 2026.1 and has no version of its settings. A restore writes them into that folder and makes it when it is missing. It names no newer folder, also when the installed app uses one.

### Versions and Folders of a Row

Some apps have a settings folder for each version. The facts about these versions have fields of their own on each row of `configResolutions[]`, in a preview, after a run and in the `config-resolution` event. A `config-set` row of `restoreEntries[]` belongs to the row with the same `captureId`. It does not have these fields, because that list comes from the file and the catalogue, and not from the folders of this computer. So `plan` has none of them, and `apply --dry-run` has all.

All fields are optional and additive in schema `1.0`. **An absent field means that the engine does not say it.** A client then says nothing about it. It does not take a fact from the words of `message`, `remediation` or `terminalHint`.

| Field | Type | Meaning |
|-------|------|---------|
| `sourceInstance.rawVersion` | string | The version of the saved settings. It was there before. |
| `folderVersion` | string | The version of the folder `targetInstanceId`, when it is another one than that of the saved settings. Only on a row whose settings go there, went there, or are there already. |
| `installedVersion` | string | The installed version of the app, when the engine knows exactly one. |
| `installedWithoutFolder` | boolean | `true` when no folder belongs to `installedVersion`: the app was not started yet. Never `false`. |
| `savedVersions` | string[] | The versions of all saved copies of this config set, the newest first. Only when the save holds more than one. |
| `unfilledFolders` | folder[] | Folders that get nothing although a person can expect it: that of the installed version, and each one that is newer than the newest folder with settings. |
| `folderChoices` | folder[] | Each folder that a person can choose for the settings of this row. The folder that they go into without a choice is not in it. |
| `terminalHint` | string | One more sentence for a person at a terminal. An app does not show it. |

A folder has these fields:

| Field | Type | Meaning |
|-------|------|---------|
| `targetInstanceId` | string | The ID that `targetCandidates[]` has too. |
| `version` | string | The version of the folder. Absent when its name has none. |
| `restoreTarget` | string | The finished value of `--restore-target`, `<captureId>=<targetInstanceId>`. In `folderChoices[]` always there. In `unfilledFolders[]` absent when no intact saved version fits the folder. |

- Each `restoreTarget` works when it is used alone. A second choice for the same `captureId` or for the same folder takes the place of the first: the engine refuses the first kind and reports `target_collision` for the second.
- An unfilled folder is on one row of the config set only, the row of the version that `restoreTarget` names. Without `restoreTarget` it is on the row of the newest version that was written.
- An app that asks "which version goes where" takes the pairs from the `folderChoices[]` of all rows with the same `moduleId` and `configSetId`, and adds the pair of `captureId` and `targetInstanceId` of each row that is written.
- A row that `--restore-filter` leaves out has none of the fields.

The examples show the fields of one row that matter for the case.

**The settings go into the folder of another version.** The save holds 2025.2, and the computer has the folder of 2026.1.

```json
{ "captureId": "editor-2025.2", "sourceInstance": { "rawVersion": "2025.2" }, "targetInstanceId": "folder-2026.1",
  "status": "planned", "reason": null, "label": "Other version", "folderVersion": "2026.1", "installedVersion": "2026.1.3" }
```

**The installed version has no folder.** 2026.1.3 is installed, and the only folder is that of 2024.1. Nothing is written, and the run is `partial`.

```json
{ "captureId": "editor-2025.2", "sourceInstance": { "rawVersion": "2025.2" },
  "status": "skipped", "reason": "first_start_needed", "installedVersion": "2026.1.3", "installedWithoutFolder": true,
  "folderChoices": [ { "targetInstanceId": "folder-2024.1", "version": "2024.1", "restoreTarget": "editor-2025.2=folder-2024.1" } ] }
```

**The settings are back, and the installed version still has no folder.** 2026.1.3 is installed, and the only folder is that of 2025.2. The run is `complete`.

```json
{ "captureId": "editor-2025.2", "sourceInstance": { "rawVersion": "2025.2" }, "targetInstanceId": "folder-2025.2",
  "status": "restored", "reason": null, "installedVersion": "2026.1.3", "installedWithoutFolder": true,
  "terminalHint": "After the first start, the answer gives the option for the new folder." }
```

**A folder got nothing.** The computer has the folders of 2025.2 and 2026.1, and the save holds 2025.2 alone.

```json
{ "captureId": "editor-2025.2", "sourceInstance": { "rawVersion": "2025.2" }, "targetInstanceId": "folder-2025.2",
  "status": "restored", "reason": null,
  "unfilledFolders": [ { "targetInstanceId": "folder-2026.1", "version": "2026.1", "restoreTarget": "editor-2025.2=folder-2026.1" } ],
  "folderChoices": [ { "targetInstanceId": "folder-2026.1", "version": "2026.1", "restoreTarget": "editor-2025.2=folder-2026.1" } ] }
```

**A folder that nothing fits.** The save holds layouts of 2025, and the computer has the folders of 2025 and 2026.

```json
{ "captureId": "layouts-2025", "sourceInstance": { "rawVersion": "2025" }, "targetInstanceId": "folder-2025",
  "status": "restored", "reason": null,
  "unfilledFolders": [ { "targetInstanceId": "folder-2026", "version": "2026" } ] }
```

**Nothing decides between two folders.** The computer has the folders of 2024.1 and 2026.1, and the engine does not know the installed version.

```json
{ "captureId": "editor-2025.2", "sourceInstance": { "rawVersion": "2025.2" },
  "status": "skipped", "reason": "ambiguous_target_instance",
  "folderChoices": [
    { "targetInstanceId": "folder-2026.1", "version": "2026.1", "restoreTarget": "editor-2025.2=folder-2026.1" },
    { "targetInstanceId": "folder-2024.1", "version": "2024.1", "restoreTarget": "editor-2025.2=folder-2024.1" } ] }
```

**The save holds several versions.** The save holds 2024.3 and 2025.2, and the only folder is that of 2026.1. The row of 2025.2 is written. This is the row of 2024.3:

```json
{ "captureId": "editor-2024.3", "sourceInstance": { "rawVersion": "2024.3" }, "targetInstanceId": "folder-2026.1",
  "status": "skipped", "reason": "other_version_chosen", "savedVersions": ["2025.2", "2024.3"],
  "folderChoices": [ { "targetInstanceId": "folder-2026.1", "version": "2026.1", "restoreTarget": "editor-2024.3=folder-2026.1" } ] }
```

**One saved version that fits only another folder.** The save holds templates of 2025.2 alone, and their form changed with 2026. 2026.1 is installed and has its folder. The templates do not fit it, but they fit the folder of 2024.1, which is there too.

```json
{ "captureId": "templates-2025.2", "sourceInstance": { "rawVersion": "2025.2" }, "targetInstanceId": "folder-2024.1",
  "status": "skipped", "reason": "only_another_folder_fits", "installedVersion": "2026.1.3",
  "folderChoices": [ { "targetInstanceId": "folder-2024.1", "version": "2024.1", "restoreTarget": "templates-2025.2=folder-2024.1" } ] }
```

### App-Subset Selection (`--only`)

`--only <id[,id,...]>` limits `plan`, `apply`, `rebuild` and `verify` to the listed rows. The IDs are those of `actions[]` that `plan` or `apply --dry-run` gives for the same file, `--choices` and target without `--only`: an app of the manifest, an app that a `sourceInventory` package leads to, a module of `configModules` that is found by its folder and not by a package, or a row that is skipped. `plan`, `apply` and `verify` list the same rows. Filtering happens at the manifest level before planning, so every downstream stage (plan generation, driver execution, config-module expansion, restore scoping, verification, event emission, warning generation, and summary counts) behaves as if the manifest contained only what these rows stand for. Omitting `--only` leaves behaviour unchanged.

- Each row keeps the package, state, `reason` and `mapping` that it has without `--only`. An ID selects every row with exactly that ID, and no other row. Rows can share an ID, for example one program from two package managers, so a client offers one choice for all of them.
- **One package for two apps.** Without `--only`, the first row carries the package, and the second is skipped with `duplicate_package` and names the first in `mapping.carriedBy`. When only the second is selected, it carries the package itself. A client that wants both selects both, and shows the second as part of the row that `carriedBy` names.
- **Settings.** Exactly the settings of the selected apps come back: their `settings[]`, and their saved files and values that the catalogue confirms. The file and the catalogue decide which app that is. What is on the computer does not.
- **Which app settings belong to.** To each app that owns the module: by its package, else by its name. **Owners** under [Leaving Items Out](#leaving-items-out-capture---exclude) has the rule. So the settings of a program also come with another channel, language or edition of its package. An uninstall entry that something speaks against holds settings only when no better app does. `plan`, `apply`, `rebuild` and `verify` use this one rule, also for `--restore-filter` and for `modules[].appIds`.
- **Settings of no app.** A desktop setting such as the clock belongs to no app, so `--only` leaves it out unless the list names its module, for example `--only git,desktop.clock`. Each module with settings in the file is a valid ID, and a list can hold only modules. The ID brings the settings and no app. A module that `--restore-filter` names and that no app of the file owns counts as named by `--only`, so a client that has its own list of modules does not have to name them twice. In `settings[]`, a value of a module whose app is not in the run has the status that it has for an app that is not installed. To know the modules, read `restoreModulesAvailable[].id`, or the rows of `modules[]` with empty `appIds`, of a run without `--only`.
- **With `--restore-filter`.** A run writes only what both options select. Both go by the module that the catalogue confirms (see *Which restore entries a filter selects* under `plan`).
- **The setup's own part.** With `--only`, the entries that belong to no module and the whole `homeManager` configuration come only when `--restore-filter` contains `_manifest`: see [The setup's own part](#the-setups-own-part). The word brings nothing else:
  - `--only a --restore-filter _manifest` writes the own part and no settings of `a`, because the filter does not name them. `--only a --restore-filter apps.a,_manifest` writes both.
  - `--only` still needs an ID. An empty or blank value fails with `MANIFEST_VALIDATION_ERROR` with the word too, and changes nothing. To write only the own part, name a module of the file in `--only` and leave it out of the filter, or use `restore --enable-restore --restore-filter _manifest`, which activates no `homeManager` configuration.
- **What stays out is said.** The warning `only_settings_left_out` names in `moduleId` each module of which this run leaves the settings out and that no app of the file owns. Without `moduleId`, it stands for the own part: one warning for its restore entries, one for its `homeManager` configuration. It also names each module whose settings wait for the answer to the question of a selected row (see [the judgement of an uninstall entry](#what-a-person-gets-for-an-app-mappingoutcome-mappingfacts)). When a filter leaves the own part out, `restore_entries_not_selected` says so instead for the entries. `plan` gives the warnings, and `apply` and `rebuild` give them when restore is on. Settings of an app that is not selected get no warning.
- `unmapped` and `dependencies` are absent, because their packages have no row.

| Flag | Behavior |
|------|----------|
| `--only <ids>` | Comma-separated list of row IDs, and of IDs of modules with settings in the file. IDs that are neither fail the run with `MANIFEST_VALIDATION_ERROR` naming them. An empty or blank value is likewise rejected. So is a manifest with an app that `--only` cannot name, because its `id` is empty, has spaces around it or has a comma; without `--only` that manifest still loads. The form `--only=<ids>` is accepted too. When an ID is no app of the manifest and the catalogue cannot be read, the run fails with `MODULE_CATALOG_UNAVAILABLE`. |
| `--dry-run` | Can be combined with `--only` to preview the subset plan without executing. This is the GUI's per-app selection preview path. |
| `plan --target` | Can be combined with `--only`. `modules[]` then holds only the modules of the selected rows and the modules that the list names. |

`--only` cannot be combined with `--prune` — prune converges to the exact manifest set, and pruning against a deliberate subset would classify every unselected app as drift. The combination is rejected with `MANIFEST_VALIDATION_ERROR`.

`rebuild --only <ids>` accepts the same list and propagates it to the underlying apply, so installs, config restore, and verification are scoped alike. This lets a recipient take part of a shared capture bundle.

### Rows That the Lists Leave Out (`--show-left-out`)

`plan --show-left-out` and `apply --dry-run --show-left-out` give one complete answer: every row that the setup has for this system, whatever `--only` and `--restore-filter` say, and for each row whether this command acts on it. A client needs no second look at the whole setup and puts no two answers together. An app that `--only` leaves out, and a setting that no list selects, can so say why they would not work before anybody asks for them. Every other command refuses the option. `--show-left-out=true` is the same as `--show-left-out`, and `--show-left-out=false` is the same as to leave it out.

`actions[]`, `settings[]`, `configResolutions[]` and `restoreEntries[]` then hold all rows, in the same order for every list. `actions[]` has the apps in the order of the file, then the rows that the engine adds. Two apps with one ID stand together. `plan` has no `configResolutions[]`, also not with the option. Each row has `selected`:

- `true`: the command, with exactly these options, acts on the row or reports it. The row has the fields and values of the row that the command gives without `--show-left-out`.
- `false`: the options leave the row out. It has the status and the reason that it has when the whole setup is chosen and restore is on. So it is the same for every list, and `restore_not_enabled` and `restore_disabled` never stand there. `restore_filtered` stands there only when the choices skip the app.

`selected` has this one meaning in all four lists. It comes from the lists and the setup, never from what is installed, so it is the same on every computer with this system. Three results follow:

- `apply --dry-run` without `--enable-restore` changes no settings, so all rows of `settings[]`, `configResolutions[]` and `restoreEntries[]` have `selected: false`.
- A list can name the module of a setting and leave out the app that owns it. A preference, and a captured set of a module that finds its app only by the installed package, are never written so: they have `selected: false` and the reason that they have with the app. Without the option such a row says that the app is missing (`setting_owner_unavailable`, `target_not_detected`). Other files are written without the app, so they have `selected: true`. A captured set whose app a folder can show too also has `selected: true`, and its reason is `target_not_detected` when no folder shows the app.
- The rows with `selected: true` are exactly the rows that the command gives without the option, but for the rows that say there only that the options leave them out.

**One exception.** Three reasons are about two rows: `duplicate_package`, `conflicting_handlers` and `target_collision`. A row with `selected: false` has them when the whole setup has the conflict. A row with `selected: true` has them only when the command acts on both rows.

**Nothing is looked up that nobody asked for.** The command does not contact a server for a row with `selected: false`, and asks no package source but the standard one of the installer:

| Row | Answer |
|-----|--------|
| a `winget` package from another source, such as `msstore`, that is not in the list of installed software | `currentStatus: "unknown"` with `plannedAction: "skip"` in `plan`, `status: "unknown"` in the dry run, and the reason `not_checked` |
| a captured set whose app is such a package | `skipped` with `not_checked`, when nothing else on the computer shows the app |
| a captured set that Home Manager places, because its evaluation can fetch | `skipped` with `not_checked`, unless a check without an evaluation already says why it cannot be placed. `target_collision` is such a reason, for two captured sets and for a set with a file in `homeManager.settings.files` |
| a captured set whose target is a file that only an evaluation of `homeManager` knows: of a program, a `config` or a `flake` | without `target_collision`, because nothing was evaluated |
| a path on a network share | `network_path_not_checked`, as everywhere |

`not_checked` stands only on rows with `selected: false`. The same row can have another status and reason once a list selects it, or in a command without lists, because then the engine looks.

**Everything else is as without the option**, except the warning `home_manager_secrets_not_placed` of `apply --dry-run`, which is there whatever the options select: `summary`, `plan` (the counts), `outcome`, `warnings[]`, `modules[]`, `homeManager`, the events and the exit code. A left-out row counts nowhere. Without the option the answers are what they were.

**Empty lists.** With the option, `--only ""` and `--restore-filter ""` select nothing, so a client can ask before the person chose anything. Every row is there, and with an empty `--only` no package source but the standard one is asked. A run and a preview without the option refuse an empty list as before. IDs that the file does not have fail here too.

**Errors.** `apply` without `--dry-run` refuses the option with `MANIFEST_VALIDATION_ERROR` before it changes anything, and so do `capture`, `rebuild`, `restore` and `revert`. When the whole setup cannot be planned, the command fails with that error, because its answer would not be complete. When the file changes while the command reads it, it fails with `MANIFEST_CHANGED`. With lists, the command looks at the computer twice. `plan --target` takes the option too, for `actions[]` and `settings[]`.

Example: `apply --dry-run --enable-restore --only example-player --restore-filter apps.example-player --show-left-out` for a setup with three apps, two preferences, one captured set and one own file. The row of the captured set is shortened here; it has all fields of `configResolutions[]`:

```json
{
  "dryRun": true,
  "manifest": { "path": "setup.jsonc", "name": "example", "hash": "3f1c5a90b2d47e68" },
  "summary": { "total": 1, "success": 0, "skipped": 0, "failed": 0 },
  "actions": [
    { "id": "example-player", "ref": "Example.Player", "driver": "winget", "source": "winget", "name": "Example Player", "status": "to_install", "reason": "missing", "message": "Will be installed", "manual": null, "selected": true },
    { "id": "example-writer", "ref": "Example.Writer", "driver": "winget", "source": "winget", "name": "Example Writer", "status": "present", "reason": "already_installed", "message": "Already installed", "version": "1.4", "manual": null, "selected": false },
    { "id": "example-notes", "ref": "9EXAMPLE0001", "driver": "winget", "source": "msstore", "name": "Example Notes", "status": "unknown", "reason": "not_checked", "message": "Endstate did not ask the source msstore, because this app is not chosen.", "manual": null, "selected": false }
  ],
  "settings": [
    { "appId": "example-player", "moduleId": "apps.example-player", "id": "volume", "class": "exact", "status": "planned", "selected": true },
    { "appId": "example-writer", "moduleId": "apps.example-writer", "id": "tab-size", "class": "exact", "status": "skipped", "reason": "app_version_unsupported", "selected": false }
  ],
  "configResolutions": [
    { "captureId": "writer-preferences", "moduleId": "apps.example-writer", "configSetId": "preferences", "targetCandidates": [], "resolution": "incompatible", "reason": "downgrade_unsupported", "migrationPath": [], "resolvedTargets": [], "status": "skipped", "label": "Not supported", "message": "Settings cannot be restored to an older configuration generation.", "remediation": "Choose a target with the same or a newer supported configuration generation.", "selected": false }
  ],
  "restoreEntries": [
    { "type": "config-set", "source": "./configs/writer-preferences", "captureId": "writer-preferences", "configSetId": "preferences", "module": "apps.example-writer", "displayName": "Example Writer", "selected": false },
    { "type": "copy", "target": "C:\\Users\\user\\AppData\\Roaming\\example\\notes.conf", "source": "./own/notes.conf", "selected": false }
  ]
}
```

### Capture-Subset Selection (`capture --only`)

`capture --only <id[,id,...]>` limits a capture to the listed items. The flag name and comma-separated shape match `apply --only`; the token grammar is namespaced because capture selects across two kinds of thing:

| Token form | Selects | Matched against |
|------------|---------|-----------------|
| `git-git` | a detected app | the captured app `id` |
| `Vendor.Tool` | a detected app | the captured app `id` |
| `apps.vscode`, `windows-settings.explorer` | a config module | the catalog module `id` |

A token selects a config module when the text before its first dot names a catalog tier, which is a directory under `modules/` such as `apps`, `desktop` or `windows-settings`. Every other token is an app id, including a dotted id from an existing manifest or another package manager. A bare token is **always** an app id. Bare module ids are not accepted, because a value like `vscode` would otherwise be ambiguous between an app and a module. This is a deliberate asymmetry with `--restore-filter`, which does accept short module ids.

Under an active selection, a config module attaches only when **(a)** a selected app matches it by package reference (`matches.winget` / `matches.chocolatey`), **(b)** the module is named outright, or **(c)** on Windows, a selected app without a package has all of a name of the module, see below. A module matched solely by `matches.pathExists` is never pulled in by a selection: that matcher tests the filesystem without consulting the app list, so including it would attach configs for apps the user did not select.

On Windows and without a selection, a config module also attaches when an installed app without any package reference has a name in the list of installed software that fits `matches.uninstallDisplayName`: the settings of an app that came from its maker's site are saved like those of a package. An app with a package reference attaches by that reference alone. When several installed programs fit, [one of them has the settings](#one-program-has-the-settings). The start of a name can fit another program, so when nothing fits better, the save can hold what the module's own app left on this computer. This is about which modules a capture attaches. Which app the saved settings belong to is under **Owners** in [Leaving Items Out](#leaving-items-out-capture---exclude). Modules that find their app with a `package` detector (`moduleSchemaVersion` 2) need the package.

With `--only`, such a name has to be all of a name of the module, because its start can be the name of another program that the person did not choose. A name of the module is its display name, its id without `apps.` or the part that a pattern describes. A version with a dot, an architecture and the words of an installer, such as "(User)", do not count. The module then brings its files and its preferences. When the module is named too, as in `--only example-tuner-pro,apps.example-tuner`, the start of the name is enough. When the app itself is on this computer too and `--only` does not name it, the module then brings its files and no preferences, and the warning `setting_owner_unavailable` names the app to add. A file made with `--share` takes nothing by a name, and it has no preferences of any app. The warning `app_identity_unavailable` with the `moduleId` says that the save has no settings of a module that knows a selected app only by the start of its name, or with `--share` only by its name. Its `terminalHint` says to name the module, or the app itself when that is on this computer.

| Flag | Behavior |
|------|----------|
| `--only <ids>` | App ids not detected on the machine fail the run with `MANIFEST_VALIDATION_ERROR` naming them. Module ids absent from the catalog fail the same way. An empty or blank value is rejected. A selection naming only modules and no apps is rejected — a capture must contain at least one app. |
| `--update` | Combining `--only` with `--update` **adds** the selection to the existing manifest; it never truncates that manifest to the selection. An app of the selection that the manifest already holds gets the values of now, and every other entry stays as it is, field by field. It also brings back an app that the existing manifest left out. An app can be named by its id on this computer or by its id in the existing manifest. The settings files of every other app come from the existing manifest, byte for byte. See [Updating a Save](#updating-a-save-capture---update). |
| `--sanitize` | Unaffected: `--sanitize` already attaches no config modules, so a selection only narrows the app set. |

`--share` and `--sanitize` cannot be used with `--update`: a file for others takes nothing from an earlier save. The run fails with `MANIFEST_VALIDATION_ERROR` before it reads anything. For a file with some of the apps, run `capture --share --only <ids>` without `--update`.

**The file names the apps that it leaves out.** Without `--share`, a selection is a save for the same person. Its field `leftOut` lists every other app that this capture found, so that a later comparison does not call them new and a later `--update` does not bring them back. With `--update`, the selection adds apps or brings them up to date, and the others stay as they are. For a file that somebody else gets, use `--share`, `--portable` or `--sanitize`: those name none of them. A save with a left-out app has `version` 3, which an engine before this one refuses, see [versions](profile-contract.md#manifest-schema-version).

Counts keep their existing meaning: `totalFound` reports what was detected on the machine (pre-filter), deselected apps are counted in `skipped`, and `totalFound == included + skipped` continues to hold.

On Linux, ordinary discovery also accepts detected settings with a supported
capture action. A selected settings capture can produce an artifact without a
package when the artifact contains useful configuration payload. Presence-only
settings remain visible but cannot satisfy a capture selection.

**An id with a comma.** `--only` splits its value at every comma, in `capture`, `plan`, `apply`, `rebuild` and `verify`. It does not know the `<source>:<ref>` form of `--exclude`, nor `%2C`, except for an entry of `leftOut` in `capture --update`. On Linux an app id can hold a comma. `capture --only` cannot name such an app: each part is read as an id of its own, so the run fails with `MANIFEST_VALIDATION_ERROR`, or it selects other apps that have these names. To save only a part of the computer without this limit, use `--exclude`.

> **Note.** `data.appsIncluded[].id` carries the package *reference* (e.g. `Git.Git`), which is not the token `--only` matches. Each entry additionally carries `manifestId` (e.g. `git-git`) — the app's id in the written manifest, and the value to pass to `capture --only`, `apply --only`, and `rebuild --only`. Clients building a selection UI for `--only` should use `manifestId`, and for `--exclude` `excludeId`. The field is additive; `id` is unchanged.

#### One program has the settings

On Windows several programs can fit one module by their names: an app, its beta and its help. One of them has the files and the preferences of the module. `capture`, `plan`, `apply` and `verify` find it by one rule, also with `--only`, `--exclude` and `--update`:

1. A package that the module names.
2. A program with [all of a name of the module](#capture-subset-selection-capture---only), then another channel of that package. It can come from its maker's site or as a package that no module names, for example from the Microsoft Store.
3. The program without a package whose name has the fewest more words, and of these the first by name. So when "Example Tuner Beta" alone is here, it has the settings.

The app itself is a package that the module names or a program with all of its name, whatever its key or its source is. So a package of another language is the app itself when the module has a name for the app. Two others **can be another program**: a channel with more words in its name, such as "Example Tuner Beta", because it can keep its settings in another place, and an entry whose publisher is not one that the catalogue has for the app. The third is only a program with a similar name.

- **Copies** of one program are one, such as two versions or two architectures. The settings stand with the newest of them, or with a package that the module names when the save has one, because a setup can install it. The order of the entries and their keys change nothing.
- **Another program.** An entry with the key that a game store gives a game, such as `Steam App 12`, or that a browser gives a web page, never has settings of a module.
- **Another publisher.** When the catalogue has publishers for the app and the entry shows none of them, the entry comes after every other one. It can still be the app, because a maker can get a new name. An entry without a publisher does not come later.
- **An entry without a row in the save**, such as one without a publisher or, in an update, a new one that can belong to a package (see `inventory_union_skipped`), can be the app itself. It takes the row that the save has for another copy of the app or, in an update, for the app before. Without one the run reads no preference of the module, not even that of another program.

**In an update** the run asks which program has the settings of the module on this computer now:

- **The app itself, or the uninstall entry that the app has in the save, also beside other programs that fit:** its files and its preferences are read, and it has them in the save, also when another program or another package had them there.
- **Only what can be another program or has a similar name, and the save has the app itself:** the files and the preferences stay as they were. This is so too when the app is here and `--only` names only the other program by its package. The warning `setting_owner_unavailable` says so, once for the module, and that a new save takes those of the other program. That one gets an entry and no settings.
- **The save does not have the app itself either:** the settings are read. Those of what can be another program stay, with the same warning, when only a program with a similar name is here.
- **No program:** the preferences stay as they were. Files that the run still finds are read, and the others stay.

### Leaving Items Out (`capture --exclude`)

`capture --exclude <id[,id,...]>` saves everything that the same capture saves without the option, except the named items. An engine that has it lists `--exclude` in `commands.capture.flags`. Check that first: an older engine ignores the flag and saves everything. The value can also follow an equals sign, as in `--exclude=example-notes`.

`data.appsIncluded[].excludeId` and a module `id` from `configModules[]`, `modulesWithoutApp[]` or `moduleIds` of a capture without the option are the values to pass. Each names exactly one thing. The app ids of `--only` work too.

| Token | Leaves out | Keeps |
|-------|------------|-------|
| `<source>:<ref>` | the app with exactly this package on this computer or, with `--update`, in the earlier save, and what the row below says | as below |
| app id | the app, and the files and preferences of each module of which every owner is left out | the settings that an app in the save also owns |
| module id | the files and preferences of that module | its app |

- **Exact form.** `excludeId` is `<source>:<ref>`, for example `flatpak:org.example.MailNotes`, `winget:Example.Notes` or `msstore:9NBLGGH4NNS1`. A client passes it on as it is and builds none itself: `source` and `id` of a row do not always give it. The value list is split at commas, so in every value `%2C` stands for a comma and `%25` for a percent sign, and `excludeId` is already written that way. An app with the id `Mail, Notes` can therefore be named as `Mail%2C Notes`, or better by its `excludeId`. An engine that gives no `excludeId` does not know this form.
- **Owners.** An app owns the settings of each module that names its package. A package that no module names counts as another channel, language or edition of the package before its last dot: `Example.Notes.Beta` is `Example.Notes`. When no module names the package either way, the app owns the module that has its name or its id, or that declares its name in the list of installed software. When no module has the whole name, it counts without a version, an architecture and a language code. A saved preference belongs to its app as well. Nothing else counts, so an app with a similar name owns nothing. A module without an owner leaves only by its own id.
- **Preferences.** A preference whose app is left out, while another owner stays, goes to an owner whose package the module names or, on Windows, to another owner that is [the app itself or a channel of it](#one-program-has-the-settings). An app that shows another publisher gets none. A restore gives it to no other app, so without one it leaves with its app.
- **Distribution packages.** A package in `sourceInventory` that a module names has the id of that module without `apps.`, as in `plan` and `settings[].appId`. Every package also has the id `<manager>:<package>`, for example `dnf:example-notes`.
- **Order.** `--exclude` applies after `--only` and after the merge of `--update`. With `--update`, it also takes out an app or a preference that only the existing manifest holds, also an app that the manifest names only in `settings[].appId`. An app that this computer certainly knows under another id than the existing manifest can be named by either id. What the existing manifest names in `leftOut` stays out too, with its settings, until `--only` names it. Each app that `--exclude` takes out of an existing manifest gets its entry in `leftOut`, also when it is not installed or its source did not answer.
- **One installation leaves, and no other one.** Besides the named app, an app leaves only when it is certainly the same installation: it has the same uninstall entry, or its package owns the entry that is named, or `scan` knows the named app as the one of the existing manifest. The warning `excluded_same_app_left_out` names each app that leaves in this way. It also names the package that the save has for a named uninstall entry when this computer does not name the package now. An app that only has a similar name stays in the save with its settings and does not get into `leftOut`, however the sources answer. Where nobody can say whether the two are one, the warning `uncertain_match` names both, and `terminalHint` has the id that leaves out the other one too.
- **Two packages of one installation**, such as one of Winget and one of Chocolatey, are two choices. While both package managers answer, `--exclude` takes out the named package alone.
- **A name is no proof.** The record of a Chocolatey package can name no uninstall entry. Endstate then shows a program with the name of the package only once. The names are compared without the version of the entry, the architecture, the spaces and the punctuation, in the same way by `capture`, `scan`, `saves refresh` and `--exclude`. A name only makes the two possibly one app. So when the package goes and its program stays, or the other way round, the save keeps its one entry, and `uncertain_match` or `uncertain_match_left_out` names the other one. But with `--exclude` the two are two choices: naming the package keeps an entry of the save that only has its name, and naming that entry adds no package. The entry then [brings no package](#what-a-person-gets-for-an-app-mappingoutcome-mappingfacts) on another computer. A warning names both, except when the save already has the two. The two are also apart while Windows gives only a part of the uninstall list, because the entry of the package itself can be missing there. A new capture has no app for such an entry, so without the package the program is not in it. In an update, such an entry of the save goes on as the package only when both have the same version, the entry names no package of its own, and no other one fits on either side. The package does not get the key of the entry then, and the save no longer has that key. In every other case the update adds the package and keeps the entry, and `uncertain_match` names both once. When the save already has a key for the package itself, and no other package claims it, that entry is certainly its own.
- **A package and its own uninstall entry** can be two rows while a source gives no details. When the person takes out the entry and keeps the package, the package stays. The next update that can join the two takes the entry out of `leftOut`, with the warning `left_out_joined`.
- **An uninstall entry that can belong to a package** (see `inventory_union_skipped`) is not in the save anyway. `--exclude` takes its id all the same, and then `leftOut` names it.
- **Errors.** An id that names no detected app, no catalogue module and nothing in the existing manifest, its `leftOut` included, fails the run with `MANIFEST_VALIDATION_ERROR`, which names the id. An empty value fails the same way. Both happen before anything is written. When nothing is left to save, the run fails with `CAPTURE_FAILED`, writes nothing and leaves an earlier file at `--out` as it is.
- **Other computers.** Leaving out an app or a package sets `additiveOnly: true` in the manifest, so that the shorter list never removes an app elsewhere. Leaving out only modules does not set it.
- **Several.** The option can be repeated. The lists add up.
- **Scheduled saves.** The choice applies to this one run. A scheduled save has no `--exclude`: it captures the whole computer, also what this run left out.
- **Home Manager.** Recorded Home Manager settings of a left-out program are left out too. Recorded references to secrets (`homeManager.secrets`) do not say which program reads them, so any use of `--exclude` leaves them out, with the warning `historical_settings_omitted`, as `--only` does. Endstate cannot look into a recorded configuration of the person's own, so it leaves out all of it, with the warning `historical_settings_omitted`, when a left-out item is a program that Home Manager can set up.

`data.leftOutModules[]` lists the modules that left, sorted by `id`: those that `--exclude` names, and those that left with their app because no app in the save owns them. Each has `id` and `displayName`. It names a module also when this computer has no settings for it. Without `--exclude` the field is absent, and with it, it is always there and can be empty. A module that stays although one of its apps left is not in it, and has the warning `excluded_settings_kept`. The result does not list the apps that were left out. The save does, in `leftOut`, unless it is made with `--share`, `--portable` or `--sanitize`. The counts treat an excluded app like one that `--only` did not select. Warnings in `data.warnings[]` say what a person might not expect. The first two name an app in `source` and `ref`, and the others the module in `moduleId`. The message names the apps:

| `code` | Meaning |
|--------|---------|
| `excluded_same_app_left_out` | An app that `--exclude` does not name left the save, because it is the same installation as a named one. |
| `uncertain_match` | The named app is left out, and one like it stays, because nothing proves that the two are one. |
| `excluded_settings_kept` | The save holds settings of a left-out app, because an app that stays owns them too. To leave them out as well, add the module id to `--exclude`. |
| `excluded_preferences_left_out` | The preferences of a module left the save although an owner stays, because a restore cannot give them to that owner. |

A program that uses the settings of another one, and that no module knows, loses them when the known program is left out. Show the settings under their app before the file is saved: `plan --target` lists the owners of each module in `modules[].appIds`.

### Updating a Save (`capture --update`)

`capture --update --manifest <file>` compares the save with this computer in the same way as [`scan`](#command-scan), and then brings the save up to date. So a scan of the unchanged computer right after it calls no app `gone`, `new` or `moved`, except one that a warning of that update named, one whose source did not answer the update, and one that `--only` did not name.

| What the comparison says | What the save gets |
|--------------------------|--------------------|
| It is certainly the app of an entry | The entry takes over package, manager, name, uninstall entry and versions together. It keeps its id and the packages of other systems |
| It looks like the app of an entry | When the old uninstall entry is gone and just one new entry has the same name apart from the version and the same publisher, the row follows that entry. The warning `matched_by_likeness` says so |
| The app is not in the save, and nothing could be it | A new entry |
| The app could be one of the save, and nothing proves it | The entry stays as it was, the app is not added, and the warning `uncertain_match` names both |
| It is a Chocolatey package that only has the name of an app of the save, and that app is still there | A new entry beside it, and the warning `uncertain_match` names both once |
| It is certainly an app that the save left out | It stays out with its settings, without a warning. `scan` shows it as `left_out` |
| The app could be one that the save left out, and nothing proves it | It stays out with its settings, and the warning `uncertain_match_left_out` names both |
| It is a package without a name, or an entry of the uninstall list that a package without details can own, and the save has no such app | Nothing: it stands in `unreadApps`, unless it has the name of exactly one package of Winget, because then it is that app |
| A source could not read an app of the save that is still there | The entry stays as it was |
| A source did not answer that could know the app | Nothing: an app that such a source could own is not added and stands in `unreadApps`, and an entry from that source stays as it was. `capture_source_unavailable` names the source |

When a row follows a likeness, the warning says “The list of installed apps no longer has the entry of A. It has one new entry with the same name apart from the version and the same publisher, so this save now holds that one.” A match by the key, with the publisher or the name without the version, gives no warning, and the save takes the new publisher. Updating again with the same entry gives no warning either.

- **To decide.** `--only` with the id of such an app gives its values to the entry that it could be, or adds it when the save left it out. `--exclude` leaves out only the one that it names. When that is the installed app, the entry stays, and `uncertain_match` names both. When it is the entry, the installed app is not added, and `uncertain_match_left_out` names both. `--exclude` with both ids leaves both out.
- **What leaves a save.** An update takes an app out only when the command names it, or when it is certainly the same installation as an app that stays or that `--exclude` names. Each other app stays as it was. When the update could not say whether it is one of the others, `uncertain_match` names it.
- **What the person left out stays out.** An update removes no entry of `leftOut` and empties no field of one. An app of `leftOut` that a source finds again under another name, key or source gets its values of now, and the entry keeps the earlier ones in `also`. Each name has `by` for who gave it: `person` or `source`. See [profile-contract.md](profile-contract.md#what-a-capture-read-and-left-out). An installed app that only has the publisher and the name of a left-out entry gets no name in that entry, because a likeness is no proof and moves no choice. No failed source and no new version brings the app back. An installed app with an uninstall key of its own is another program while the key of the left-out one is still in the uninstall list, however alike the names are, so an update adds it. When one of the two keys is not known, or the key of the left-out one is gone, an app that could be it stays out, with `uncertain_match_left_out`. A package that has the uninstall entry of the left-out one is the same app and stays out without a warning. Two kinds of entry leave the list: one whose app the save itself holds, with the warning `left_out_joined`, and one whose address holds a login. A package that only has the same uninstall entry as an app of the save is not that app: it stays in the list. When the person leaves a package out, the uninstall entries that are certainly its own leave the save too. An app of the save leaves it only when the command names the app, or with a warning that names it. One that is certainly the same installation as another app of the save becomes one entry with it. So an entry that nobody could join with the package at that time stays in the save, and the first update that can join the two gives `left_out_joined`.
- **To take an app in again**, use `--only`. It takes the id of an installed app, or `<source>:<ref>` of an entry of `leftOut`, with `%2C` for a comma in it. Only the app with that name in that source comes in. Its entry then leaves the list, with its earlier names. The name of another package manager stays, whatever that manager answers: two managers can know one installation, and each package is a choice of its own. An entry that only could be the app stays too. While it stays, each later key of the app meets it again, and the update asks with `uncertain_match` until `--only` names that entry as `<source>:<ref>` as well. For an app that is not installed, only its entry leaves the list, so it comes in with the first update after it is installed. When its source failed or was not asked, on any system, nobody can say that it is not installed, and `<source>:<ref>` is refused as an unknown id. The same holds for an uninstall entry that is there while a package can own it.
- **Where this ends.** A program that gets a new name and a new key at once counts as another app. So does one that comes from another source on Linux or macOS, when the package catalogue does not link the two. The same holds for a package that had no name when it was left out or saved and that comes from another source later. A program that was saved from the uninstall list while Winget gave no details, and that has another source or key before the next complete update, is in the save twice. A warning says so only where the limit names one:
  - An installed app that could be a saved app that is no longer here is not added, and each update repeats `uncertain_match` until the person decides. The saved app keeps its version until then. This can also be the program that stays when its Chocolatey package goes, or a package with the uninstall entry of a program that went on as a Chocolatey package by name and version, because the save has no key for that program then.
  - A Chocolatey package whose record names no uninstall entry, and its program that came into the save before it, can stay two entries for good. The update that adds the package names both when their names are alike. When they are not, nothing says it: `codestudio` and "Example Code Studio" are two apps, and so are `editor.install` and "Editor".
  - A saved Chocolatey package whose record names no uninstall entry any more, and whose program has a new key at the same time, gets that program as an app of its own when the names are not alike. No warning names them.
  - A program can have two uninstall entries, such as the older one that an update leaves in the list. The entry that no package names is an app of its own, and no warning says that it belongs to the other one.
  - Winget can say that a package has no uninstall entry, also when it named one before. An entry with the same name is then an app of its own, because the two can be two installations. No warning names them.
  - In a save that still has the program from before its package, `--exclude` with the id of the program can keep the package when the record of the package names the entry for the first time in that run. No warning says that the two are one.
  - `--exclude` with a package that has a new uninstall key while the list still has its older entry adds the older entry as an app of its own. `leftOut` then has the key of an app of the save.
  - A program can get a new uninstall key after the save that the person updates. When `--exclude` names it in that save and a source gives no answer, `leftOut` has only the older key. `saves keep` then does not take the program from the newest save, where it has its new key: it is another entry than the one that the person left out, so `notChecked.notKept` names it and the older key stays in `leftOut`. An app of the save before whose package can have that entry [waits](#an-app-that-waits).
  - A second package of a saved program, from another package manager, is `same` in `scan`, and `saves refresh` adds nothing. An update without `--only` adds it.
  - `--only uninstall_list:<key>` can take in a Chocolatey package that has this key only as an earlier name.
  - `--only` with the id of a saved app, while its package manager does not answer, can give the entry the package that another manager has for the same installation.
  - `--exclude uninstall_list:<key>` can name an entry of `leftOut` whose package the save holds. The app then stays in the save, with `left_out_joined`. Use the id of the app.
  - A second uninstall entry that was left out alone stays in `leftOut` beside the saved app that it belongs to.
- **After an update without details.** The next update that reads the details and the uninstall list makes one entry of the two that one app can have by then.
- **An app that only the uninstall list still knows** keeps the package of its entry, because a setup can still install that.
- **A held version** (`version`) belongs to its package manager. When the app comes from another one now, or has another version, the entry keeps the version that it holds, and the warning `pinned_version_kept` says so. `--pin` holds the installed version instead. `--only` with the id of an app that now comes from another manager takes over the new package without the held version, with the warning `pinned_version_dropped`.
- **Twice in the save.** A save that has one package several times, such as a Nix package with one entry for each version, gets one entry again. The first id stays, and `--exclude` with any of the ids takes out all of them.
- **An app that is not installed any more** stays in the save.
- **A shorter list.** When an installed app is not added because it could be another one, the save gets `additiveOnly: true`.

Each of the warnings `uncertain_match`, `uncertain_match_left_out`, `matched_by_likeness`, `pinned_version_kept` and `pinned_version_dropped` names one app of this computer in `source` and `ref`, with the words of [`seenSource`](profile-contract.md), and its package manager in `driver` when it has one. The message names the entry of the save. A daily save repeats the warnings about uncertain matches and held versions until the person decides.

**Settings files with `--only`.** The run reads the settings files of the named apps and modules anew. It takes everything else that a restore writes from the earlier save, with the same content: the files of the other apps, the restore entries that name no app, their checks, and the `homeManager` settings of the other programs.

- **A module that a named app shares with another app** is read anew. When this run gets nothing of it, the files of the earlier save stay.
- **A program with a similar name**, such as "Example Tuner Pro" when the save has "Example Tuner", changes nothing of the module. The settings of the save stay, also when `--only` names the module and that app is not on this computer.
- **A module that `--only` does not attach**, because the chosen app has more than all of its name, keeps its earlier files. An update without `--only`, or `--only` with the id of the module too, reads them.
- **One target from two apps.** The entry of the app that nobody named stays, and the named module reports `duplicate_settings`, also when it keeps other places. The files of the place that gave way are not in the save. A place that an earlier release saved with another module, and that now belongs to the named one, is read anew.
- **The answer** lists only the modules that this run read. The save can hold more.
- **Files that Endstate no longer saves**, such as a list of typed commands. An update without `--only` reads all settings anew, so these files of the earlier save leave it, except those that a restore still brings back. The same holds for a module that is read anew with `--only`. The files of the other apps stay unchanged, also these ones. A warning names them, as **Earlier settings and the rules of now** below says.
- **Out with the app.** `--exclude` takes the files of an app out here too.

**Settings files without `--only`.** The run reads the settings of every app on this computer anew. From the earlier save it takes only what it cannot read here: the settings of the apps that are not installed, those of modules that this engine does not have or refuses, and those of an app that has none on this computer. What an app that is gone left on this computer is not read, also when [another program fits its module](#one-program-has-the-settings). Restore entries, checks and files that name no app are from the person, and they stay, also a Home Manager file that the save names (*The Home Manager files of an update* says when one cannot). Where one meets a module that was read anew, **An entry of the person beside a module** below says what stays. When a module that this engine does not have and one that it reads have the same place, the earlier entry stays, and the module that was read reports `duplicate_settings`. Here too, the answer lists only the modules that this run read.

**An entry of the person beside a module.** With and without `--only`, a restore entry that names no app stays also when it meets a module that this run read. Only a place for which the module has something in the new save is a place of the module, and only what is at exactly such a place gives way to what this run read:

- An entry for the same file, registry key or registry value as one of the module leaves, with its files and its check. `earlier_settings_left_out` names it.
- An entry for a folder that is a place of the module, or that has one in it, goes into the new save in parts. The files that the module has too leave, and `earlier_settings_left_out` names them. All other files stay, one entry for each file or for a folder in which the module has nothing. `earlier_settings_unchecked` names them.
- An entry in a folder of the module stays as it is, unless the module has that file too.
- When the module has no file for a place, the place belongs to the entry of the person, and the save has no entry of the module for it.
- What cannot be parted gives way as a whole and is named: a registry key above one of the module, an entry that deletes files in or around a place of the module, and a folder that is not in the save.

A restore of such a save brings the settings of the module, and it holds back the entries in its folder. See *An entry beside a module in a restore*.

**The files of the person have a folder of their own.** A folder below `configs/` belongs to a module or to a config set. When an entry that names no app, or a source for Home Manager, has its file in such a folder, an update moves the file to `configs/_own` in the new save and changes the source with it. When the earlier save has a folder of that name, the new files go to `configs/_own-2`, and so on. A file that is there already stays, and so does one outside `configs/`.

Every file of a save belongs to a restore entry, a config set, `homeManager` or a part of the save that Endstate itself writes.

**When a module counts as read anew.** With and without `--only`, this needs at least one setting of the module on this computer. A folder from which no file was saved does not count. What the run found then replaces the earlier settings. A file, registry key or registry value that the earlier save has and that the run did not find leaves too, and `earlier_settings_left_out` names it. For a registry key that both saves have, it names each value and each key below it that the new save lacks. A version of the app that only the earlier save has leaves, and a warning names it. When the run found nothing, for example because the app was never started here, the earlier settings stay as far as the rules of now allow, and `earlier_settings_not_found` says so. A place that another module saved in this run gives way all the same, and is named.

**Earlier settings and the rules of now.** The rules of a module can change, for example because a file can hold a login. What an earlier save has is judged as in a new capture: by the lists of its module, and by the rules for every module, such as the one for folders of a version control system. That one also holds for settings of a module that this engine does not have, and for files that name no app. A check for a file or a registry key that leaves the save leaves with it.

A place that a released module had and that no capture reads now (`catalog/former-targets.json`, see *Settings of an older save*) stays in the save, because a restore still brings it back, also when it belongs to another module now. Only the login rules of the module that has it today, and the one for folders of a version control system, hold something of it back. A file that a capture made without its login (`secrets.withoutLogin`) stays while the rule of today changes nothing in it. Any other file at that place is withheld. A module can also name a folder in `secrets.unnamedFilesIn`: then every file in it that the module does not name counts as a login. What stays without a capture that reads it gives `earlier_settings_unchecked` in every update, because no module says what is in it. When its module is read anew, the entry stays beside the new ones, with its files in the folder `earlier` of the module. Three kinds of such a place leave the save, and a warning names each of them: one that the list calls an exception, one that overlaps a target of the new save, and one of a module that this run saves with config sets. A place that the capture of its module of today reads is read anew like every other.

A warning names the settings, the first ten of them, and a module can have more than one warning with the same code. "Not all of" stands before a registry key that stays without some of its values. A key of which nothing is left leaves, and the message says so. A module of which no file and no registry value is left has no config set in the new save, and the message says that no settings files of it are left. Portable preferences of the app can stay.

A restore entry that names no app can have a file, a registry key or a registry value that a module holds back, for example as a login. It stays, because the entry is from the person. An `earlier_settings_unchecked` warning without `moduleId` says that the save still has it and that it can hold a login. This warning comes before all others of this table, names each file itself, also one in a folder, and names all of them, not only ten. No `earlier_settings_left_out` warning names what the save still has in this way.

| Warning | The earlier save has | The new save |
|---------|----------------------|--------------|
| `earlier_settings_left_out` | Settings that a capture does not take now, of an app that this run read, or of any app without `--only`. Also settings that gave way to what this run read on this computer, such as a newer or older version of the app, or that it looked for in the settings of an app that it read and did not find | Does not have them. An earlier save that the person kept still does |
| `earlier_settings_kept` | The same, of an app that `--only` did not name | Has them as they were. An update without `--only` leaves them out |
| `earlier_settings_unchecked` | Settings of a module that this engine does not have, refuses or cannot compare, places of an earlier release that no capture reads now, and restore entries and files that name no app | Has them as they were, and nobody checked them for passwords and logins. A warning with this code can also say that files without a row in `configModules[]` have [an address with a login](#a-login-in-saved-settings) |
| `earlier_settings_not_found` | Settings of an app that this run looked for, and this computer has none | Has the earlier ones, as far as the rules of now allow |

**The Home Manager files of an update.** The Home Manager settings of the new save are those that this computer has now, and the computer can be set up from another save than the one that the run updates. The files in `homeManager.settings.files` of the earlier save stay beside them, on Linux and macOS. An earlier file, or an earlier `homeManager.config`, leaves in these cases:

- This computer is set up with another file for the same target, and that file is one that the earlier save holds or one outside the folder of its setup.
- This computer is set up with a `homeManager.config` or a `homeManager.flake`, which cannot stand beside other files, or the earlier save has a `homeManager.config` and this computer is set up with something else.
- `--exclude` or an option for a save for other people leaves out the files that belong to no program.
- The run is on Windows, which has no Home Manager.

A `config_not_carried` warning then names the target and the source of each, the first ten of them and the number of the others. An address with a login is not named: `input_provenance_unavailable` says what was left out.

**An entry whose source is not a plain path** is the exception to what stays from the person. In a manifest that a person wrote, the `source` of a `restore` entry, a source in `homeManager.settings.files` and `homeManager.config` can be a file of the computer: with a variable, with `~`, as an absolute path, or with `..`. A save has only sources that are plain paths in its own folder, so the new save does not have the entry, with and without `--only`. The same holds for a file for Home Manager behind a link that leads out of the folder, and for a link itself. It also holds for a file in a folder of the person where a module now writes: the entry for the folder then becomes one for each part, and a name such as `a$b.ini` is no plain path. One `config_not_carried` warning names the target and the source of each, the first ten of them. The rest is saved, and the manifest of the person does not change.

An app that `--exclude` names gives none of these warnings. `saves refresh`, `install-updates` and the daily run change only the apps. They take over the settings of the newest save byte for byte, and give none of these warnings either. In a save from Linux, they add to `missingSettings` the module of a new app whose settings no save from Linux has, or only a part. So the commands that open the save name this app.

### Linux Discovery Source Health

Each `data.discovery.sources[]` row reports `id`, `state`, `discovered`, and
`ignored`, with optional `retries`, `reason`, `message`, and `diagnostic`.
The source state is `succeeded`, `failed`, or `not_available`.

A package manager of the distribution can skip a damaged record, name an error and still
succeed. The source is then `failed` with the diagnostic `source_failed`, and the packages
that it did list are used. An empty list from a package manager that this distribution does
not use is `not_available`, for example the one of `dpkg` on Fedora.

`discovered` and `ignored` count accepted normalized observations. When a source
fails or is unavailable, coverage is unknown or unavailable. The integer fields
remain for compatibility. Clients show the state and suppress inventory count
labels unless `state` is `succeeded`.

Optional `diagnostic` contains only typed technical facts:

| `code` | Additional fields | Meaning |
|--------|-------------------|---------|
| `command_failed` | `exitCode` integer | A command reported a recognized process exit. |
| `output_limit_exceeded` | `limit` integer, in bytes | A source exceeded its reviewed output bound. |
| `timed_out` | None | The source gave no answer within two minutes. Additive in schema `1.0`. |
| `empty_list` | None | The package manager of the distribution gave a list without any package. Additive in schema `1.0`. |
| `source_failed` | None | The source failed without recognized technical metadata. |

Primary messages use product language. Diagnostics never contain arbitrary error
text, stdout, stderr, or host command paths.

`retries` counts additional source-specific fallback queries attempted after the
first query. Zero is omitted. RPM attempts at most `dnf5`, then `dnf`: first
success reports zero; fallback reports one, including when `dnf5` is unavailable.
Exhausting both queries also reports one. Cancellation, an output-limit failure,
or malformed output stops before fallback. No other adapter adds a retry here.
This count measures query attempts, not process starts or inventory rows.

All-source failure retains source statuses and warnings. A fatal capture error
uses product language and puts the normalized discovery object in `error.detail`.
Managed-profile fallback retains failed discovery health in `data.discovery` and
adds `ordinary_discovery_failed`. The `endstate-profile` source reports `not_available`
when the Nix executable cannot be started, whether it is missing or cannot run.
Other profile read failures stay `failed`. When `endstate-profile` is
`not_available`, capture uses neither the profile-only path nor the managed-profile
fallback. A machine without Nix whose discovery yields nothing capturable gets the
zero-useful-state `CAPTURE_FAILED` error, never `REALIZER_UNAVAILABLE`. When sources failed,
its message names each with its reason, in the words of `scan`. All-failed and fallback aggregate discovery
counts describe incomplete coverage, never a complete empty machine inventory.

On macOS, a default capture also works without Nix. It saves the Homebrew packages and the apps that no package manager brings. Without Nix means that nothing of it is there: no `/nix` folder, no `nix` on the PATH, no profile of Endstate, of the person or of Home Manager, also not as a link that leads nowhere, and no `ENDSTATE_NIX_BIN` or `ENDSTATE_NIX_PROFILE`. `readSources` of the save then does not name `nix`.
As on Linux, a package manager that is not there is no warning, and `scan` gives it the status `not_available`. When there is no Homebrew package, no other app and no captured setting, capture fails with
`CAPTURE_FAILED` and writes nothing. A Nix that left a trace and cannot start, for example because its
volume is not mounted, gives `REALIZER_UNAVAILABLE`, and `scan` gives it the status `failed`. So the save cannot
lose its packages unnoticed. `--driver brew` saves the Homebrew packages alone. A Nix that starts and fails stays an
error too, and so does a missing one with `--driver nix`. With a working Nix that has no packages, the save is valid with an empty list.

On macOS, `capture` and `scan` also list the apps in `/Applications` and `~/Applications`, and in the folders directly inside them, that no package manager brings. Such an app has the source `other`:

- Its ID is its bundle identifier in small letters, or its file name when it has none. It has the name, the version and the icon that the app gives itself. An app for the iPhone or iPad has no icon.
- An app that a link in these folders leads to is listed with the path of the link. A link to a folder of apps is not followed.
- Several copies can have one identifier. The copy that lies where the save has it is that app. Of the copies that are left, one here and one in the save are one app that moved, and an update takes its new path, name and version. The app of an installed cask is never one that moved. Every other copy is a new app. When another copy is on the Mac or in the save, its ID is the identifier, `@` and its place, such as `org.example.cube@cube-3.6`, with `home-` before the place in `~/Applications`. So the same copy can have a longer ID in a new save than in an updated one.
- When apps on the Mac share a name, each has its place in the folder of apps as its name instead, such as `Tool 3.11/IDE`, with `~/Applications/` before it for the folder of the person. A cask keeps [its name](#the-name-of-a-homebrew-cask), and an app without a package that has the same one gets its place.
- In the save it has no package. `manual.verifyPath` is its path, with `${home}` for the home folder. A character of its file name that means something in a path is the wildcard `?`. On another Mac the person installs the app, and `plan`, `apply` and `verify` look for this path. When nothing is there, they and `scan` look for the bundle identifier in the folders of apps. One copy that is not at the path of another entry of the save, and that no installed cask brings, is the app: it is present, and the message names its place. With two such copies, when Homebrew is there and does not say which apps its casks bring, without an identifier, when another entry with this identifier is not at its path either, or when a folder of apps or what is at its path cannot be read, the app is missing. On Windows and Linux they look for nothing: the app is `skipped` with the reason `no_package_identity`, as every app of another system without a package.
- These are not listed: Safari and an app that a link leads to on the volume of macOS itself, uninstallers, web apps that Safari or a browser made from Chromium put there, and apps that Nix put there or that a link leads to in the store of Nix or the Cellar of Homebrew. An uninstaller is known by its file name: it starts with the word `Uninstall`, or is `Uninstaller`, or ends with one of the two words inside the folder of a maker. Other apps of Apple are listed.
- An app or a folder inside these two that cannot be read has the warning `capture_app_unreadable`, in `capture` and `scan`, and is in `unreadApps`. `other` still has succeeded. When `/Applications` or `~/Applications` itself cannot be read, `other` has failed.
- An app that an installed cask of Homebrew brings is there once, as the cask. A cask that names its app brings one file with that name, and another copy in a deeper folder is an app of its own. A cask can also name a folder: every app in it belongs to the cask. A cask that runs an installer names neither. The engine then takes the paths of the apps that the receipts of macOS have for its packages, and the paths of the apps that the cask deletes when Homebrew removes it. When there is no such path, one app belongs to the cask whose identifier is exactly one that the cask ends before its removal. What it removes with `zap` is no proof. So an app of a cask that says nothing about it, and that no receipt names, is there twice.
- When Homebrew lists an installed cask and cannot read it, `capture` and `scan` have the warning `capture_cask_unreadable`, which names the cask. The other apps are listed, and `other` has succeeded. An app of this cask can be there twice.
- An app with a receipt of the App Store has `From the App Store.` in `manual.instructions` of the save. An update keeps another text there. A client can show it as it shows the instructions of every manual app. An app for the iPhone or iPad does not have this text, because the engine reads no receipt of it.
- When Homebrew takes over an app that the save has, an update has it once, with the cask as its package. When the person had left the app out, it stays out.
- The engine looks for Homebrew on the PATH, and then where its installer puts it.
- When Homebrew is there and does not say which apps its casks bring, none of these apps is listed. `other` then has failed, a capture has the warning `capture_source_unavailable` with the `driver` `other`, and an update leaves these apps in the save as they were.
- They are not in the answer with `--driver`, `--sanitize` or `--portable`.

Linux capture refuses only when it would write nothing useful. When any package manager's
`sourceInventory` lists a package, capture writes the manifest even if no app resolved and no setting
was captured. The manifest keeps the apps that resolved, which are none for a package-only capture,
and carries the `sourceInventory`. It is `additiveOnly: true` when no app resolved. This holds for
`--sanitize` as well. The result reports the packages it recorded in
`data.sourceInventoryCounts`, as a count per package manager. A later `plan` on another host places each
listed package that has a catalogue equivalent, explains each package the catalogue leaves behind, and warns `source_inventory_unmapped` for the rest.
When the capture reads a Debian-family host's package list through its package discovery, it also writes `sourceInventorySections`: for each package in `sourceInventory`, the section its distribution filed it under (`libs`, `fonts`, `utils`), without any `:arch` suffix. It is additive and optional. A capture that reads no sections leaves it out, and a plan of such a capture treats every unexplained package as unmapped, as before. The `--update` merge keeps the sections of managers it did not read.

The additive schema-v1 `discovery-source` and `discovery-item` events project the
same normalized rows. Their exact wire shape appears in `event-contract.md`.

### Linux Discovery Counts

Linux capture retains the complete `data.discovery` inventory when `--only`
selects a subset. Selection scopes captured packages and private file plans;
it does not remove unselected public inventory or change raw source counts.

Linux capture scopes recovered Home Manager declarations before writing its
intermediate manifest. `--only` keeps typed or raw program declarations through
the registry's exact program, package, and module associations. Retained update
apps do not enlarge this scope. Unassociated settings and secret references
are omitted from selected capture. Sanitized capture omits the entire Home
Manager block. Share capture omits historical inline declarations because its
redaction pipeline processes captured files only.

Historical file source paths never authorize collection. Portable file entries
come from selected, authorized payload staging. A retained program declaration
withholds competing live file plans for that program. Unrestricted private
capture preserves opaque config or flake references and withholds new settings
beside them. Selected capture omits opaque references that it cannot scope.
Omissions report `historical_settings_omitted`; preserved opaque ownership may
report `home_manager_ownership_preserved`. Windows and Darwin retain their
existing declaration recovery behavior.

Linux settings-only capture requires a payload retained by actual collection.
An optional file that disappears does not establish useful state. Capture
stages its intermediate manifest separately and publishes the bundle atomically.
A failed capture leaves an existing destination unchanged and creates no new
artifact at that destination.

Each `sources[].discovered` counts that source's normalized observations. These
observations can overlap. Top-level `counts` uses unique candidates instead:

| Field | Meaning |
|-------|---------|
| `discovered` | All unique user-facing candidates after reconciliation. |
| `resolved` | Candidates with a reviewed portable package intent. |
| `settings` | Candidates with at least one supported settings action; may overlap `resolved`. |
| `settingsOnly` | Candidates with supported settings and no resolved package intent. |
| `unresolved` | Remaining candidates, including presence-only settings. |
| `selected` | Selected package or capturable settings candidates, counted once each. |
| `ignored` | Dependency/runtime observations outside the candidate denominator. |

The equations are `discovered = resolved + settingsOnly + unresolved`,
`settingsOnly <= settings <= discovered`, and `selected <= discovered`.
Only an explicit reviewed settings `packageId` joins a package candidate.
An unrelated settings ID with equal text stays a distinct candidate.
Unmapped observations retain their source-qualified identity.

### What an unresolved entry belongs to (Linux)

`data.discovery.unresolved[]` lists what the engine saw and cannot install elsewhere by itself: entries of the application menu, and packages without an entry in the package catalogue. The save can still hold the program. Two fields say so:

| Field | Type | Meaning |
|-------|------|---------|
| `package` | string | The package that the entry belongs to, as `<source>:<ref>`, for example `dnf:example-notes`, `flatpak:org.example.Notes` or `snap:example-notes`. It is the form of `excludeId`, so the same text in `appsIncluded[].excludeId` names the app of the entry, and `--exclude` takes it for a package of the save. |
| `inSave` | boolean | Whether the save holds that package: as an app of `appsIncluded[]`, or as a distribution package in the `sourceInventory` of the manifest. It is there exactly when `package` is. |

When the save holds the program as another copy than the one that the entry shows, for example from Nix and not from the distribution, `package` is the name of the copy in the save and `inSave` is `true`.

Both are absent when the engine does not know the package: nobody owns the menu entry, for example because an installer from a website wrote it, the package manager did not answer, or a Nix profile does not say where its entry came from. Such an entry is the only kind that a client names as seen and not placed. With `inSave` `false`, the package is on this computer and not in the save, because it was left out or because it came only as a part of another package.

The fields are additive in schema `1.0`. Several entries can belong to one package. The `discovery-item` events have neither field, because they come before the save is known.

### Share Mode (`capture --share`)

`capture --share --only <ids>` produces a bundle intended to be handed to someone else rather than used to rebuild the capturing machine. It requires `--only` — an unscoped share would attach every matched module's config, the opposite of a curated setup — and cannot be combined with `--sanitize`, which attaches no config at all. Both combinations are rejected with `MANIFEST_VALIDATION_ERROR` before anything is captured.

On macOS, an app that no package manager brought has `/Applications/` and its file name in `manual.verifyPath`. The folder that it lies in, which can be one of the person, is in no field. Its `id` and `displayName` do not have the folder either, so they can be other ones than in a save of the same computer, and copies that only their folder told apart are one app. `plan`, `apply` and `verify` look at this path, and then for the identifier in the other folders of apps.

A share bundle differs from a self-rebuild bundle in four ways:

| | Self-rebuild bundle | Share bundle |
|---|---|---|
| Collision behavior | restore entries replace the target | entries prefer merging onto the recipient's config |
| Backup | per module declaration | forced on for every entry |
| `metadata.machineName` | the capturing machine | omitted (it identifies the sender) |
| `seenVersion`, `seenSource`, `leftOut`, `readSources`, `unreadSources`, `unreadApps`, `unreadSettings`, `computerId` | what this computer had, and what the save leaves out | omitted |

A share bundle from Linux keeps `missingSettings`, so the recipient reads which apps came without their settings. It holds IDs of modules, also of an app that the capture knows only by its settings files.

Merge preference is decided at capture time and encoded in the bundled restore `type`, so an engine older than this change still merges when applying a newer share bundle.

Retyping is conservative, because a wrong merge silently corrupts a config file while an honest replace is backed up and revertable:

- `copy` becomes `merge-json` only when the staged payload is a strict JSON **object**. JSONC (comments, trailing commas) is rejected by the merge restorer's parser, and arrays or scalars are replaced rather than merged by the deep-merge rule — so a JSON array such as a keybindings file stays `copy`.
- `copy` becomes `merge-ini` only for `.ini` targets, never for git config: git repeats keys, and an INI merge replaces all lines of such a key. A payload that has lines and none of them is a key with `=`, such as a list of key bindings, stays `copy` too, whatever its name, and so does one with lines in UTF-16 or with keys that only `:` separates: the type is fixed in the bundle, and an earlier engine would lose the lines of such a file in a merge. A `=` in a comment at the end of a line or in an open quotation makes no key. A payload that is empty, or that has only comments and section names, becomes `merge-ini`, which leaves the file of the recipient as it is. A share bundle of an earlier engine has `merge-ini` for it: this engine adds the lines that the recipient does not have, and writes the payload as it is where there is no file. An earlier engine writes a file without these lines.
- Any other declared type is left alone. A module author who chose `append` or `registry-set` knows something the inspection does not.

`metadata` additionally records `os` (the capture host), `share`, and `name` (from `--name`). All three are additive.

#### Redaction

A share bundle has identity-bearing values removed from its payloads. Self-rebuild bundles are untouched — a rebuild wants full fidelity, including the values this strips.

Four layers apply:

- **Account-bound modules are omitted whole** rather than scrubbed (mail clients, remote-access tools). Each omission appears in `captureWarnings`.
- **An address with a sign of a login is cut** behind its `://` and becomes, for example, `http://redacted`. Such a sign is an at-sign behind the `name://`, or a value behind `?`, `&`, `#` or `;` whose name says that it is a password, a token, a key or a signature. A login in the path has no such sign, so the address of a webhook or of a stream stays. The cut goes up to the end of the string in JSON, of the text or attribute in XML and of the text of a value in a registry export, and at the latest to the end of the line. In every other file it goes to the end of the line, and over the next one when a backslash ends the line. There, when no other at-sign follows in the line, the quote that closes the address stays with the text behind it, and so does the end of a comment, an element or a list. Another at-sign takes everything before it along. Then, and behind a value of a query, only the ends stay: of the string, the comment, the brackets and the element that the address stands in, with a comma or a semicolon behind them. So `export DOCS="https://files.test" # thanks @ann` becomes `export DOCS="https://redacted"`. The signs count as written and as read without escapes: `%40`, `&#64;`, `\u0040`, and `\:` in a properties file. A value that a registry export writes as bytes (`hex(2):`, `hex(7):` and the like) goes whole, with its name, when its text has such an address. So a share also loses harmless addresses, such as `https://files.test/kites@1.2` or `ssh://git@files.test`, and with an address the rest of the line, or of the string that holds it. A snippet that an app stores in one string ends at its first such address, and a script can stop working in a share, as one with an `if` and its `fi` in the same line. A save for the own computer keeps all of this. Each app that lost such an address has one sentence more in `configModules[].warnings`, and `captureWarnings` has the same one: "This save for others leaves out an address that can hold a login and the rest of its line or text, in one file of the settings of <app>, at <place>. Tell the person who gets the save that something is missing there." For more files it says "in 3 files of the settings of <app>, the first at <place>". The place is the one that the module gives, as in [a login in saved settings](#a-login-in-saved-settings), and `metadata.json` has the count only. The rules below come after this one. The count has the name `login`.
- **A pattern pass** over decoded payloads replaces Windows user-path segments (including escaped `C:\Users\name` and percent-encoded `file:///c%3A/Users/name/...` forms, and a name with spaces when a path goes on behind it; the name of the own home folder of the sender whole, whatever signs it has, also at the end of a line or before a quote), the name after `/home/`, `/var/home/`, `/Users/`, `/c/Users/` and `/mnt/c/Users/` at the start of a path of Linux, macOS, Git Bash or WSL or right behind an option such as `-I` (also written with `\/` or `%2F`), email addresses, and the capturing hostname.
- **Git config** additionally has `user.name`, `user.email` and `user.signingkey` stripped; ordinary settings are preserved.

`metadata.redaction` reports what happened: per-rule replacement counts, files scanned and changed, and `unscanned` — the payloads that could not be decoded as text. Their contents were neither examined nor altered.

**Known limits, by design.** Redaction does not replace: passwords, tokens and keys outside an address, in an address without `name://`, or in its path, as in that of a webhook or a stream; a value of a query whose name says nothing of a login, such as `code`, `sid` or `p`; bare usernames outside a path context; licence-key or product-key shapes; paths on drives without a `Users` directory; or anything inside a payload listed in `unscanned`, such as a text in an old encoding: only UTF-8, and UTF-16 with a byte-order mark, can be read. It does not replace the part of the Windows user name of another person after a space when nothing of the path follows the name. The own name stays in part when a sign such as `;`, `,` or `)` follows it directly. So a share bundle can still show the user name and the names of folders. No warning names a login that stays in the path or in such a query, so a sharer has to look for these before anyone gets the bundle. These limits are deliberate — patterns aggressive enough to catch them corrupt functional configuration at an unacceptable rate.

### Cross-OS Bundles

The engine reads `captureOs` on a manifest and `os` in bundle metadata. They must agree when both exist.
A foreign capture supplies source package identities, declared preferences and the settings files for which a module names a place on both systems. The engine skips foreign paths, version pins, other payloads and local checks.
It names what does not come in `staying[]` and `config_not_carried`. A bundle cannot include external manifests.
A manifest without a source OS restores its own entries as before. Which system an entry comes from follows from the entry and not only from `captureOs`: an entry with a Windows path or a registry key is from Windows. On Linux, such an entry follows the rules of the next section, also in a manifest without a source OS and in one that `capture --update` on Linux wrote.

#### Settings files of another system

A module can say for a file of `capture.files` where the app reads it on another system: `"across": { "linux": "<place>" }`. The place on Windows is the `target` of the module's `restore` entry for the same file. Files go from Windows to Linux, from Linux to Windows, and from Linux to another Linux computer. On Linux a file goes the same way whatever system the save is from, so everything in this section holds for a save from Linux too. For the warning `file_names_other_system`, only what the new computer lacks counts then. On Windows a file is written only when the app is there after the install step, as on Linux. Of a save that was last made on Linux, an entry that is from Windows stays on Windows with the reason `in_earlier_save`. The catalogue of the engine that opens the save decides alone what comes, and where it goes. The save says only which file belongs to which module. A file comes when all of this holds:

- its entry has the type and the target that the module declares on the system that the entry is from;
- its source is written as a path in the save, lies in the folder that the save keeps for this module, and leads to nothing outside of the save;
- no other entry of a module goes to the same place. An entry of this module from Linux itself goes first, and after it the order of `capture.files` decides. The same entry twice counts once. An entry without a module does not hold the file back: the file is written, and the entry has the result `failed` with the reason `target_collision` (see *An entry beside a module in a restore*);
- a new save would have the file by the rules of its module today: `includeGlobs`, `excludeGlobs`, `secrets` and the `exclude` of the `restore` entry. Of a folder, each file is asked, and only the allowed files come.

The entry then has the type and the options of the module, and the row in `restoreEntries[]`, `--restore-filter`, `--only`, the backup and `revert` work as for a save of the same system. The bytes do not change. No other path of the save is read or written.

The files follow the app. They go to the Flatpak when it is here, and else to the folders that a distribution package or a Nix package reads, with `XDG_CONFIG_HOME` and `XDG_DATA_HOME`. `apply` looks after the installs. The result of the module in `configResolutions[]` is `skipped` with one of these reasons when its files do not come, and `plan` gives a warning with the same code and the `moduleId`:

| Reason | Meaning |
|--------|---------|
| `target_not_detected` | No copy of the app that the module names is here after the installs, or the choices put another app in its place. In a preview: no copy is here, and neither the planned installs nor a setup of Nix that this run can do brings one |
| `app_running` | The app runs, and its module has `portableSettingsRequireAppClosed` |
| `process_observation_failed` | The list of the running apps cannot be read, and the module has `portableSettingsRequireAppClosed` |
| `first_start_needed` | The app still has to take over the older settings file or folder that its module names under `portableSettingsOlderFiles`: the older one is here, and the one that the app makes of it is not. Or the app is LibreOffice, and its settings file has no sign of its first start; `apply --dry-run` looks for this sign and `plan` does not. `plan --target linux` always gives the warning for LibreOffice, because it was never started on a new computer. The `remediation` asks for the start and for another `apply`, and names `--restore-filter` for this module alone. It names no command, because `restore` writes none of these files |

A preview gives `planned` for the files of an app that waits for the setup of Nix (`backend_unavailable`) when this run can do that setup, and `plan` then gives no warning with this code. The live run needs the same permission: with `--bootstrap-backends` it sets up Nix, installs the app and restores the files. Without a setup of Nix the app stays out, and its files have the reason `target_not_detected`. A preview says so too with `--no-bootstrap`, or when the setup needs a terminal (`backend_setup_manual`).

One file has one writer. When the save brings a file, the preferences in this file give no row in `settings[]`, also when the file then does not come because of the app. Without the file, or with one that does not qualify, the preferences run.

`staying[]` in the answer of `plan`, `plan --target`, `apply` and `apply --dry-run`, and in `apply` of `rebuild`, has one item for each saved file, registry setting and config set that does not come, also when the file had several places on the old computer. A file that comes to one place has no item for another one. With two reasons for one file, a reason other than `no_place_on_this_system` is given. A folder of which every file stays for the same reason is one item. A file that no entry of the save reads has an item too. It is always there, and empty when everything comes. With `--only` or `--restore-filter` it has only what these name, plus any `kept_only` items.

| Field | Meaning |
|-------|---------|
| `staying[].moduleId` | The module that the save names. Absent for an entry of the setup's own |
| `staying[].path` | Its name in the save: the file, the folder, a file or folder inside of it, or the registry value |
| `staying[].reason` | `no_place_on_this_system`: no module names a place for it here. `several_places_on_this_system`: on Windows, a file of a save from Linux for which its module names more than one place here. Endstate does not know which one the app uses, and the person can copy the file. `save_again`: an older save holds the whole folder of the app, and a new save would bring files of it. `plan --target linux` also gives it for a file whose name Linux cannot store. `not_saved`: a new save leaves this file out by the rules of its module, so a new save does not bring it either. `in_earlier_save`: this entry is from Windows, and the save was last made on another system. Windows does not bring it back from this save; the earlier save from Windows has it. `not_compared`: the catalogue could not be read. `for_another_system`: an entry without a module, in a setup that names no source system, that can run only on another system. `kept_only`: the matching files stay in the save for reference |
| `staying[].message` | The explanation for the person |

A `kept_only` item comes on the same system and on another system, with restore enabled, disabled, or filtered. One item covers each matching declaration. Its path names a file and its message gives the directory in the save. It does not change `outcome` to `partial` or `modules[].files` to `partly`. `restore` leaves the files alone too, but its answer has no `staying[]` and gives no notice. The exclusion also travels in the restore entry of a new or updated save, because an engine without this rule reads it only there. Such an engine writes the files of a save that lacks it. Endstate 2.40.0 can open a new save and leave the files alone, and omits them when it captures the module again. Use 2.31.0 or later to restore these saves. Earlier versions treat the wildcard as text and can write the files. Revert puts back the directory from before setup and keeps the files it displaced in `backupLocation`.

#### Windows settings in KDE Plasma

Two values that `windows-settings.keyboard` saves come to KDE Plasma 6.6 or later: the wait before a held key repeats, and its speed. A module of the `desktop` tier names the registry value and a closed table of values in `fromWindows`. The form of the save does not change, and a save of an earlier engine brings the values too. The place in Plasma comes from the engine's catalogue only.

`plan`, `apply`, `restore`, `rebuild` and `verify` make a config set of each such value. It has a `config-set` row with `message` in `restoreEntries[]` and a row in `configResolutions[]`. `module` is the Plasma module, and `--restore-filter` uses this one. `--enable-restore`, the check, the journal and `revert` work as for a setting that was saved on Plasma. Its source facts are those of the Plasma module here, because Windows has no such set.

| The saved value | What happens |
|-----------------|--------------|
| is absent, or the save says that it did not exist | Nothing, and no item in `staying[]` |
| has another type, is no whole number, is outside the table, or is there twice | No row. `staying[]` names it, and the other settings go on |
| is there in Plasma already, also when nobody set the key and the default of Plasma equals it | No row, and no item |
| is the one that Windows starts with, and the person has another value in Plasma | No row, nothing is written, and `staying[]` names it. `verify` counts no difference |
| is another one | A row. It replaces the value in Plasma |

A value stays in `staying[]`, with the `moduleId` of the Windows module, until a run sets it or a preview would. So it stays when restore is off, when the filter leaves its module out and when the set is `skipped`:

- `desktop_change_refused`: the speed in Plasma has a fraction, a system file locks the key, or a system file sets it and the person has no value of their own.
- `unknown_generation`: another release of Plasma.
- `target_detection_failed`: Plasma is installed and its session does not run.

On another desktop, on macOS and in `plan --target` there is no row, and `staying[]` names each saved value, also one that Windows starts with.

`config_not_carried` names the apps of which neither a file nor a preference comes. A second form names no module: the setup has checks of its own or a Home Manager configuration for the other system. `restore` adapts a setup to this system as `apply` and `rebuild` do, and gives the same warnings. It looks at no app, so on Linux it writes no entry from Windows, and none from Linux at a place that `across` names, whatever system the save names. A third form of `config_not_carried` names the apps whose files `apply` would bring, or `rebuild` for a save in an archive, and its `terminalHint` names the options of that command and says that it also installs apps. With `--restore-filter` it names only the apps of the filter. The answer of `restore` has no `staying[]`, so a fourth form counts the entries without a module that stay in a save from another system.

A file can name a place of the system that it comes from, for example the path of a tool, or start a program of that system that is not on this one. The file comes unchanged, and `plan`, `plan --target`, `apply`, `apply --dry-run` and `rebuild` give one warning `file_names_other_system` for each app with such files that come. A program that the file starts by its path counts as there only when Endstate finds it at that path, also when the computer has a program with the same name in another folder. A preview also takes a path in Endstate's own Nix profile when the run installs the program there. Of a save from Linux that opens on Linux, only these count: a path below `/home/<another name>`, `/mnt`, `/media` or `/run/media` at which Endstate finds nothing; a shell by its name that this computer lacks and the run does not bring; and a shell by any path, or another program by a path in a `bin` or `sbin` folder, that is not at that path. The `computerId` of the save changes nothing. So a save that is opened on the computer that made it also gives the warning while a drive is not mounted. `plan --target linux` looks at no computer, so it counts every place of Linux as for another system. The warning does not change the outcome. A live apply leaves a single-file restore that failed out of this warning and reports the cause in the failed restore item.

| Field | Meaning |
|-------|---------|
| `warnings[].moduleId` | The module of the files |
| `warnings[].files` | How many files of the module name such a place or program |
| `warnings[].path` | The name of the first of them in the save |
| `warnings[].line` | Its first line with such a place or program, from 1. The answer, the events and the log never have the text of the line |

A program of Windows is a value whose program ends in `.exe` or is `powershell`, `pwsh`, `cmd` or `wsl`, with or without a path and arguments. It counts only in a setting that runs its value: the last word of the name is one like `shell`, `program`, `command`, `exec`, `run`, `path`, `editor` or `pager`, and no word compares, like `filter`. It does not count when this system has a program of that name, or when the run installs or finds an app whose module checks for that command, also when its folder is not on the `PATH` yet. The engine never looks at the path of a program on a network share, so such a program does not count as there. `plan --target` cannot look at the other computer, so there only the second holds. A comment, a file name inside a text and a web address start no program. The part of a file for Windows counts neither for a place nor for a program. In JSON it is what stands below a name with Windows in it, and an object that names Windows as its system. In another file it is a line that names Windows outside a comment and a path, the lines that are further in below it, and a section or list item that names Windows as its system. In a file from Linux, a path below a folder such as `/home`, `/usr`, `/mnt` or `/tmp` counts as a place, and `sh`, `bash`, `dash`, `zsh`, `fish`, `ksh`, `tcsh` or `csh` in such a setting as a program. The part of the file for Linux and the first line of a script (`#!`) count for neither. When a file starts such a program, `path` and `line` name it before any place, and the message says that the app may not start, or what the line runs may not work, until the person changes the line. The rule prefers a missed line to a false alarm. It misses a program in a setting with another kind of name, a later item of a list, an argument of another program, a call in a script, and a line that also names Windows for another reason.

The engine looks in text files of at most 1 MiB. For a file from Windows a drive letter with a path, a network share and `%NAME%\` count. For a file from Linux a path below `/home`, `/usr`, `/etc`, `/opt`, `/var`, `/bin` or `/nix` counts. A place in a comment counts as well.

`plan`, `apply`, `verify` and `rebuild` accept `--choices <path>`. This file belongs to the destination.
The following example excludes an application and selects a listed alternative for another.

```json
{"version":1,"target":"linux","apps":{"winget:Example.One":{"skip":true},"winget:Example.Two":{"alternative":"editor"}}}
```

A choice may instead specify `{"allowLossy":true}`. If `mapping.requiresUnfree` is true, the choice also needs `allowUnfree: true` to install the approved Nix attribute.
This permission covers only that package, except that consent on any captured package that one module claims covers the module's other captured packages.
`mapping.requiresUnfree` is absent, and no `allowUnfree` is needed, when the distribution package of that app is already installed.
A skip or alternative excludes both permissions.

A choice with `"skip": true` holds every row with that package name. A row has the refs it declares for any system, its selected install, and the system package names that lead to that install. For a chosen replacement these are the names that the suggestion or its module lists. A module match alone adds no name. A skip takes priority over consent given under another name.

Rows that reach one package through exact mappings are held together, even when `--only` selects just one of them. `mapping.note` of a row that the choices do not name themselves says which app it is held with. A row that reaches the package through a lossy mapping or a chosen replacement is a different app. If another row still installs the package, one `skip_package_shared` warning names both apps and says the package stays. When a chosen replacement would use the install of a held row, the source of the replacement is skipped with `conflicting_choices`. One `skip_replacement_conflict` warning names both apps and says how to resolve the conflict. A skip that reaches no row gives one `skip_name_unused` warning for that name.

A saved alternative that the catalogue has since replaced with a module of the same name uses that module. Any other alternative that the catalogue does not list gives `alternative_not_available`.
Use the exact `mapping.sourceId` and a listed `mapping.suggestions[].id`.
The engine reports `class`, `moduleId`, optional `note`, selected `alternative` and any `reason` on the item mapping.
An exact mapping needs no approval. Reasons include `consent_required`, `alternative_not_available`, `excluded_by_profile`, `conflicting_choices`, `no_package_identity`, `unsupported_on_<os>`, `duplicate_package`, `ambiguous_install` and `conflicting_install_claim`.
Apps that lead to one package on this system share one row that carries it: the first that installs, or, while none does, the first that waits for consent. The others are `skipped` with `duplicate_package`: `mapping.carriedBy` is the `id` of that row, and `mapping.note` says so in words. Consent for any one of them installs the package and makes its row the one that carries it. Apps with different packages, or with none, have a row each.
The engine reports unresolved items under driver `catalog`, and also programs without a package that are on this computer. Each has the same `reason` in `actions[]` of `plan` and of `apply`.
An unresolved app whose capture recorded no `displayName` takes the display name of its module, else the `name` of its entry in `catalog/app-facts.json`, else its captured package reference. `displayName` is absent only when neither is known.
An unresolved package from `sourceInventory` takes the display name of the module that claims it, else the `name` of its entry in `catalog/app-facts.json`, else the one of its package catalogue entry, else the package name without its manager (`example-tool`, not `apt:example-tool`). `mapping.sourceId` keeps the full identity.
The Linux driver `flatpak` installs in user scope. The host can report `host_provided` through the local package manager. The item's driver is then the source that provides the app: `flatpak`, or the package manager (`apt`, `dnf`, `pacman`, `zypper`).
A `sourceInventory` package that no module claims can still resolve through a package catalogue entry (`catalog/packages/*.jsonc`) whose `aliases` name it. On Linux the plan then shows an exact Nix install with an empty `moduleId`. On macOS it shows the Homebrew package that the entry names in `homebrew`, a formula or `cask:<token>`. The same holds on macOS for an app of a Linux save from Nix or Flatpak that no module installs. An entry without `homebrew` installs nothing there.
A `sourceInventory` package that a lossy or unfree module claims is `skipped` with reason `consent_required` or `unfree_consent_required`, once per module, until the choices give any package of that module `allowLossy` or `allowUnfree`. Consent on one package of the module then installs the module once.
A package or app with only a counterpart is `skipped` with reason `unsupported_on_<os>` and lists the counterparts in `mapping.suggestions[]`. Selecting one in the choices (`alternative`, using the package's `mapping.sourceId`) installs it as a `lossy` mapping. When neither a module nor the `leftBehind` list explains the skip, the engine supplies a generic note that says the person can name a suggestion in the choices or leave it out. Whatever the note's source, the engine appends which suggestions install through PackageKit and need an administrator step.
A package that the capture filed under a library, font or debug section (`sourceInventorySections`: `libs`, `oldlibs`, `libdevel`, `fonts`, `debug`, with any archive-area prefix such as `universe/` ignored) and that nothing else maps is a dependency: the plan lists it in one `source_inventory_dependencies` warning and does not list it in `source_inventory_unmapped`. The section decides, never the package name, and any mapping, module claim, suggestion or `leftBehind` note for the package wins over it.
The Endstate desktop app (`apps.endstate`) has no install on Linux or macOS, because it does not install through a package source there yet. A plan reports it `skipped` with reason `unsupported_on_<os>` and a note that the engine already runs the plan. It never reports the app `present`.
The `leftBehind` list in `catalog/alternatives.json` gives a note for a source package that the catalogue leaves on its source OS and that no module explains, such as a background service or a driver. An entry can be for each of the three systems. A module's own unsupported note wins over the list. The plan reports that package as `skipped` with reason `unsupported_on_<os>` and the note as `mapping.note`. A distribution package from `sourceInventory` is then not listed in `source_inventory_unmapped`. Each note says what happens to the app, then why, then what the person does. An entry can have a `source`, the `https` page that shows what the note says. A result never carries it.
Endstate never enables a service or adds a repository for a suggestion. A suggestion that runs a service says so in its note and names the line the person runs to start it. A suggestion that installs through PackageKit needs an administrator step that the person approves separately, and the skipped row's note says so before the person chooses it.
A Nix item can report `not_found`, `unfree`, `broken`, `insecure`, `unavailable`, `eval_failed` or `source_unreadable`. `apply` checks each package source by itself, in a pure evaluation, and no answer costs an app of another source:
- `source_unreadable`: Nix cannot read the package source, the engine's own included. Each app of that source fails, and its `message` names the source. One warning `source_unreadable` for each such source has the source in `source` and Nix's own text in `message`. Nix does not tell a source that did not answer from one that holds no usable flake, so the warning names both. When Nix ended because its download found no server name, no connection or no answer in time, the text of the run says to check the internet connection instead. After an answer with an HTTP error, or when Nix only warns of a download and ends for another cause, the text keeps Nix's own words.
- `eval_failed`: the source can be read, but the evaluation of this package fails, for example because something that the package needs cannot be fetched. The other apps of the source install.

Only when Nix itself does not work, or gives no usable answer, does the run have the warning `availability_check_failed`. Every package then goes to the install, which reports the cause.

When the module catalog cannot be reached or loaded and the manifest holds an app with a reference for another system only, or a `sourceInventory` and no app with a reference for this system, `plan`, `apply` and `verify` fail with `MODULE_CATALOG_UNAVAILABLE` instead of skipping every app. A manifest whose apps all have a reference for this system keeps working without a catalog, and its `sourceInventory` is reported unmapped.
Warnings include `source_inventory_unmapped`, `source_inventory_dependencies`, `module_catalog_unavailable`, `host_check_unavailable`, `availability_check_failed`, `source_unreadable`, `other_copy_installed`, `two_copies_installed`, `settings_files_in_part`, `capture_source_unavailable` and `app_facts_unreadable`.
Invalid platform mappings report `invalid_platform`. Conflicting catalogue claims report `conflicting_install_claim`.

Plan and apply return `settings[]` with `appId`, `moduleId`, `id`, `class`, `status` and optional `reason`.
A module gives each preference a type: `integer` with bounds, `boolean`, `choice` (one word from the `values` that the module lists), `default-handler` or `direct-playback`. The manifest carries a `choice` as a JSON string. An INI file holds the word without quotes, and a byte order mark at the start of an INI or `jsonc` file stays. Spaces and tabs around a boolean, an integer or a choice in a named INI section stay too and are no difference.
A preference with `with` names another one of its module that it needs. A capture takes it only when it takes the other one too. When Endstate does not carry the value of the other one, the warning about that names both. `kate` has this for the switch that lets Kate choose the colour theme itself.
A settings file with a value outside the type, such as an unlisted word or an object where a word belongs, reports `setting_unreadable` for that preference: capture warns and apply fails the item without a write. A manifest value outside the local module's type reports `invalid_setting` and is not written. An integer with a fraction of zeros, such as `16.0`, is read as that integer. A setting ID that the local catalogue does not declare reports `skipped` with `setting_unavailable`; the rest of the transfer goes on.
`capture --update` keeps the earlier value of a preference only when it read nothing for it: no installed copy of the app is one whose file it can place, the installed version is too old for the file, the app has yet to move its older settings file, there is no settings file (`settings_file_missing`), the file could not be opened or parsed, or the settings catalogue could not be loaded. A missing key, a value outside the type and a file that holds no settings (no bytes, comments only, `null` or `[]`) drop the earlier value. So does a preference that the module no longer places on this system, which capture reports as `setting_unavailable`. One warning per module and cause names the app, says whether the transfer keeps the earlier values and says what to do.
The format `libreoffice-xcu` is the file `registrymodifications.xcu` of LibreOffice, and no other XML. The engine reads and writes only an `item` with `oor:path` that holds one `prop` with `oor:name` and `oor:op="fuse"` and one plain `value`, for a `boolean` or an `integer`. It passes over the other shapes that LibreOffice writes and keeps every other byte. A file that it does not understand as a whole reports `setting_unreadable` for all preferences of the app: a DOCTYPE, another entity than the five of XML, another namespace, a doubled property, a finalized or mandatory item, a value that is not of its type, or another shape at the place of a preference. For such a file the messages of capture, `plan`, `apply`, `verify` and undo add that one start and close of LibreOffice can write the file anew, that a setting that LibreOffice cannot read is lost then, and what to do after that. A value outside the bounds stays behind alone, with the same reason and without that advice. When there is no file, apply creates one only for a distribution package on Linux, where LibreOffice takes it over on its first start. On Windows, for the Flatpak and for the Nix package it creates none: `plan`, `apply` and `verify` report each preference as `skipped` with reason `app_migration_pending`, and `plan` and `apply` add one warning with that code and the `moduleId`, which says to start LibreOffice once, close it and run again. On Linux the warning names the copy that is meant and gives the command that starts the Flatpak, because another copy keeps another file. While LibreOffice is not installed yet, `plan` and `apply --dry-run` say that apply installs it first and do not ask for a start.
The engine sees only that file. A value that the installation, an extension, a Windows policy or dconf sets or locks is out of its sight: `apply` reports `applied`, LibreOffice ignores the value and can drop it when it writes the file. When the file does not hold a preference, `verify` fails it with reason `config_drift` and a `message`, which says that LibreOffice dropped a value that Endstate wrote because the app or an administrator has its own, or that it was reset, and that the engine cannot see another value. A module can name only listed preferences of LibreOffice's configuration, each a group and a property. Security, trusted places, macros and passwords are refused, and `portableSettingsRequireAppClosed` is required.
Apply puts a key that it adds on its own line in the file's indentation and leaves a file written on one line that way. Undo of an otherwise unchanged file gives back its earlier bytes, and removes a file that apply created. In an INI file that changed after apply, undo removes a section header only when apply added it and the section is empty.
A target names its place with a format: `jsonc`, `ini`, `kconfig`, `registry-string` or `registry-dword`. In `ini` and `kconfig`, a target without `section` names a key before the first section header, or in a file without any; it never matches the same name in a section, and an added key goes to the first line of the file.
`kconfig` is the INI form of KDE's KConfig. It also knows nested groups (`[a][b]`), locked groups and files (`[$i]`), marked keys (`key[$e]`, `key[$i]`, `key[$d]`) and translated keys (`key[de]`), and refuses a file with any other line as `setting_unreadable`. A preference whose own key is marked or translated, or whose group or file is locked, is not carried and not written: capture, plan and apply report `setting_unreadable`, and the message of capture says that Endstate does not carry the value. Marks on other keys stay in the file and stop nothing. A key or a group that is there twice makes the file unreadable. For a file that is not understood as a whole, the messages of capture, `plan`, `apply`, `verify` and undo say that one start and close of the app can write it anew, that a setting that the app cannot read is lost then, and what to do after that. They name the copy to start; undo names it only for the Flatpak. For a marked, locked or out-of-bounds value they do not ask for a start.
When there is no `kconfig` file, apply creates one only for a distribution package on Linux, which a run with Krita has shown. On Windows, on macOS and for the Flatpak it creates none: `plan`, `apply` and `verify` report each preference as `skipped` with reason `app_migration_pending`, and the warnings of `plan` and `apply` are those of `libreoffice-xcu`: they name the copy to start and, before the app is installed, ask for no start. `two_copies_installed` also comes while these preferences wait.
The `vscode`, `vscodium`, `cursor`, `zed`, `flameshot`, `keepassxc`, `obs-studio`, `vlc`, `audacity`, `libreoffice`, `krita`, `dbeaver`, `mkvtoolnix`, `digikam`, `kdenlive`, `losslesscut`, `transmission`, `moonlight`, `marktext`, `joplin`, `mgba`, `qownnotes`, `kate`, `musescore`, `picard`, `texstudio`, `geany` and `prism-launcher` modules list their preferences under `portableSettings`, with their types and words. Of these, `vscode`, `vscodium`, `cursor`, `zed` and `krita` have them on macOS too; a transfer carries none of the preferences of the others to or from macOS.
A module names under `portableSettingsOlderFiles` the older file that its app still moves into a settings file, as `{ "file", "former", "section", "key", "below" }`. With `section`, `key` and `below`, the app moves the file only while that number in it is above zero and below `below`; without them it always does. The older file and the one that the app makes of it can both be folders, for an app that copies its whole folder and only while the new one is not there. The rule then holds for every settings file in the new folder. `former` is an earlier name of the older place, which the app takes when nothing is at `file`. `obs-studio` names `global.ini` for `user.ini` with the version that OBS Studio writes there, `keepassxc` names the file in `AppData/Local` for the one in `AppData/Roaming`, and `dbeaver` names the folder `DBeaverData` below `~/.local/share`, formerly `.DBeaverData`, for the one of its Flatpak.
A module names under `portableSettingsSince` the first version of its app that reads the settings file; `obs-studio` names 31 and `audacity` names 4. When the installed version is older, capture, `plan` and `apply` leave the app's preferences alone with reason `app_version_unsupported` and one warning with that code and the `moduleId`. It names the installed version, the version that the preferences need and, for a distribution package, the Flatpak. The version comes from winget, the distribution's package manager or Flatpak; one without a number counts as new enough.
While the older file or folder waits for that move and the new one is not there, the engine creates nothing and reads nothing from it. `apply`, `plan` and `verify` report each preference as `skipped` with reason `app_migration_pending`, capture keeps any earlier value, and `apply`, `plan` and `capture` add one `app_migration_pending` warning with the `moduleId`, which says to start the current version of the app once, close it and run again; it names the version of `portableSettingsSince` when the module has one. An app that has neither file gets its preferences at once, except LibreOffice on Windows, as a Flatpak and as a Nix package, and Krita, digiKam, Kdenlive and Kate on Windows and as a Flatpak, and Krita on macOS, which have to make their file themselves.

On Linux a module names the settings file of the app's Flatpak, and the engine finds the file of another copy from it: the same path below `$XDG_CONFIG_HOME` or `~/.config`. A `file` that starts with `~/.config/` instead of `.config/` stays below the home folder, whatever `XDG_CONFIG_HOME` says, for an app that does not ask for it, such as Joplin. The Flatpak's file is used when the Flatpak is installed, also beside another copy, or when the run installs it. The other file is used when only a distribution package that the module's `equivalents` name is installed, or the module's Nix package. The names in the module on the destination count, whatever system the capture comes from.
Preferences follow the outcome of the install step: an app that is still missing, because Flatpak is missing or the install failed, gets none. Whole-file restore entries of a capture without a source OS do the same for an app that its module installs as a Flatpak. They go to the copy that is there; without one, their configuration resolution is `skipped` with reason `target_not_detected`. This also holds for an app that is not in the run, for example because the bundle does not list it: the host check then looks for its copies too. When the choices skip the app or `--only` leaves it out, its files stay out with reason `restore_filtered`, whatever copy is there.
One `two_copies_installed` warning with the `moduleId` names an app that is there from two sources. `apply` gives it when it installed the Flatpak beside another copy or wrote preferences to the Flatpak, and says that Endstate writes preferences only there when the run writes any or when they wait. It also gives it when the preferences of any app wait for its Flatpak to make its settings file. `plan` and `apply --dry-run` say what will happen and give the key for `"skip": true` in the choices, which leaves the app and its preferences out. Capture gives it once for an app that is there as a Flatpak and as a distribution or Nix package, when one of them has settings files. The save then has the preferences and the whole files of one copy. The message names both copies and says that the settings of the other one stay behind, or that only one copy has settings. It says to uninstall the copy that the person does not use and to capture again.
Endstate does not manage a snap, a program in a Nix profile or a vendor's folder. It neither reads nor writes their preferences, and they hold nothing back: `apply` installs the Flatpak beside such a copy, writes the preferences there and leaves the other copy alone. The module names these copies under `platforms.linux.otherCopies` as `{ "snap", "nix", "folder" }`, which only gives `two_copies_installed` the name of the copy.
A transfer can carry a package name that the module does not list, such as `code` on Arch, which can be another program. When the host has that package and not the Flatpak, `plan`, `apply` and `verify` report the app `host_provided` and its preferences `setting_owner_unavailable`, and `apply` writes neither preferences nor whole files. `plan` and `apply` add one `other_copy_installed` warning with the `moduleId`, which names the package and gives the command that installs the Flatpak.
`host_check_unavailable` also reports a package query or a Flatpak query that failed instead of saying that an app is absent. The warning gives the tool's message and says that a copy could not be ruled out. `apply` still installs each app that it could not find, and an unfree app that it could not find still needs consent. Capture reads no preferences of an app whose copy it cannot tell for that reason, and says so in a `setting_owner_unavailable` warning. When the package query fails and the Flatpak is there, capture reads the Flatpak's preferences and gives `host_check_unavailable`.
Capture warns `setting_owner_unavailable` once per module when an app is installed and its copy is not one that the module names, or when the Flatpak apps could not be listed. With `--update` it also warns when the app was not found or was outside `--only` or `--drivers` and the transfer keeps its earlier values. The same warning says that the save has no whole settings files of an app from this computer, because Endstate does not know its copy, or because `--only` names its module and no app of the save is a copy that Endstate knows. When both the Flatpak and a distribution package are installed, capture reads one of them, for the preferences and for the whole files: the one with more of the settings files that the module reads, then the one whose newest settings file is newer, then the Flatpak. A folder counts by the files in it. Capture on Linux warns `settings_files_in_part` once, without a `moduleId`: the message names each app of the save of which it has no settings, and each of which it has only a part, because Endstate cannot save the others on Linux. It names no app whose module carries nothing. The list can lack an app that the catalogue does not know, such as a distribution package of an app that Endstate cannot install on Linux, or a snap. The message says so. Without a name for the list, no warning comes. One more `setting_owner_unavailable`, without a `moduleId`, names all apps with settings files on this computer that no copy known to Endstate reads, for example after an install with cargo, as a snap or as an AppImage. This holds also when the save has a known copy of the app. Capture looks in the person's folders, and in the own folder of each Flatpak and each snap, but not for the files of a module of version 3, such as the one of GIMP 3. These settings are not in the save. A client without a `moduleId` shows the message as it is. `plan`, `plan --target`, `apply`, `rebuild` and `restore` of a save from Linux name all these apps again in one `settings_files_in_part`: those of each `setting_owner_unavailable` above, and those of `settings_files_in_part`, `two_copies_installed` and `settings_not_saved`, when the save lacks settings of them. They read `missingSettings` in the save, and say that the settings are on the computer that the save comes from. A save without this field is from an older Endstate or from `--sanitize`. Then the catalogue decides, and the warning names only apps whose settings Endstate cannot all save on Linux. A default URL handler belongs to no copy, so capture reads it for any of them.
On Windows an app can be in the list of installed software without a package that winget knows, or have a package that no module names. When its name matches a module, it counts as that app, and capture reads its preferences. For such a package all of the name has to match. When several programs fit, [one of them has the preferences](#one-program-has-the-settings). `plan`, `apply` and `verify` treat them as those of a packaged app when the app is on the computer: [installed by hand, as its package in the save or as a package that the module names](#what-a-person-gets-for-an-app-mappingoutcome-mappingfacts). When it is not, each preference is `skipped` with reason `setting_owner_unavailable`, and a later `apply` writes it once the app is there. When the save has no row for the app, also not from before the update, because its entry names no maker or can belong to a package, or because Winget was not asked or did not answer, capture reads nothing, keeps every value of an earlier save and warns `app_identity_unavailable` once per module. It warns `setting_owner_unavailable` when `--only` names the module and not the app that has the preferences, and when an update [finds only a program with a similar name](#one-program-has-the-settings). A capture with `--only` does not warn about the entry of an app that was not selected.

On macOS and Linux a name does not make an app the one of a module. Capture reads no preference of an app that no package manager brought there, such as one from a website, and keeps every value of an earlier save. When its name matches a module, capture warns `app_identity_unavailable` once per module and says that only a package of the app is read.
The `equivalents` of `vscode`, `vscodium`, `cursor`, `zed`, `keepassxc`, `flameshot`, `obs-studio`, `libreoffice`, `krita`, `mkvtoolnix`, `digikam`, `kdenlive`, `transmission`, `moonlight` and `mgba` name their distribution packages where one exists, so apply installs no second copy beside such a package. An AppImage or an app that was unpacked from a vendor download leaves no sign that Endstate can look for, so apply installs its own copy beside it without a warning.
When undo cannot open or parse a settings file, it leaves that app's preferences alone: they report `skipped` with reason `setting_unreadable`, and one warning with that code names the app and the preference. The other preferences and the run's packages are undone, the undo returns `ROLLBACK_FAILED` and the run stays open, so the same undo finishes once the file can be read. When `XDG_CONFIG_HOME` is another directory than it was for that run, undo does the same with reason `settings_file_moved`. When the catalogue no longer places the preference where the run wrote it, no later undo could succeed: the preference reports `kept` with reason `setting_target_changed`, one warning with that code says that the value stays, the run's apps stay and the run closes. An undo record of v2.36.0 or earlier does not name the configuration directory, so for it both cases close the run in this way. An undo that runs again on an open run leaves alone what an earlier undo gave back, and `settings[]` does not list it. A file that parses and holds another value was changed by the person: that value stays, and the run closes.
A module sets `portableSettingsRequireAppClosed` when its app holds its settings in memory and writes the whole file, so that a value written while it runs is lost; `obs-studio`, `vlc`, `libreoffice`, `krita`, `dbeaver`, `mkvtoolnix`, `digikam`, `kdenlive`, `losslesscut`, `transmission`, `moonlight`, `marktext`, `joplin`, `mgba`, `hexchat`, `heroic`, `qownnotes`, `kate`, `texstudio`, `geany` and `prism-launcher` set it. While that app runs, apply writes none of its preferences: each one that differs reports `skipped` with reason `app_running`, the outcome is `partial`, and one `app_running` warning with the `moduleId` says to close the app and apply again. `plan` and `apply --dry-run` report the same. Undo reports the app's preferences in the same way, reverts the preferences of other apps, removes no apps of the run and says so in the warning, returns `ROLLBACK_FAILED` and keeps the run open, so the same undo finishes after the app is closed. The check reads the module's `matches.exe` for Windows, `platforms.linux.matches.exe` for Linux, where the host's process list also holds a Flatpak's processes, and `platforms.darwin.matches.exe` for macOS. When the process list cannot be read, `plan`, `apply` and undo do the same with reason and warning code `process_observation_failed`, and the warning gives a next step. `verify` reads the file as it is at that moment, so it does not show that an app which was running will not write over it when it exits. Flameshot and KeePassXC have no check, because Qt merges the keys that an app did not change into the file.
Heroic Games Launcher (`apps.heroic`) transfers built-in themes, interface language, UI zoom and accessibility preferences between its Winget package, its Flatpak and the packages of Linux distributions. Endstate writes these preferences only while Heroic is closed. It cannot see an open Heroic of the Arch user package `heroic-games-launcher`, which runs as `electron`, so close that one first. The language is that of its window; the texts of its background process keep theirs until the person chooses a language there again.
A preference whose file or registry value an interrupted restore holds is not written and not undone until that restore is undone: it reports `skipped` with reason `recovery_required`. No other interrupted restore and no other restore record holds it back. "Desktop settings in a revert" gives the rule.
Portable web defaults carry only a boolean ownership claim for each URL scheme.
On Linux, Endstate checks the desktop entry, writes the selected XDG association and verifies the effective handler.
The previous local handler list stays in the undo record.
A missing desktop entry reports `handler_unavailable`. Competing claims report `conflicting_handlers`.
An ineffective association reports `handler_overridden` during verification.
Windows reads matching URL choices and reports `choose_in_system_settings` when Windows requires the user to select a default.
A direct playback preference carries a boolean. The source device identifier stays local.
On Linux, preview reports the setting's `sourceId` and available `playbackDevices`.
Set `playbackDevice` to a listed ID in that source's destination choice.
Without a choice, Endstate reports `choose_playback_device`. A missing output reports `playback_unavailable`.
Endstate verifies the app's routing settings. This check neither plays audio nor measures the signal.
Verify includes setting results with `type: "setting"`. Apply needs `--enable-restore` to change preferences.
Rebuild enables restore unless the caller specifies `--no-restore`.
The apply `outcome` is `preview`, `complete` or `partial`. Read it alongside item results and warnings even when the envelope succeeds.
A setting with a pending change that was left alone because restore is off (`restore_disabled`), and an app, an app's settings or a source package that the choices excluded (`excluded_by_profile`), are the requested state, so they keep the outcome `complete`. An excluded source package appears as a skipped action row with its `sourceId`. Any other skipped item, any failure and the warnings `source_inventory_unmapped`, `profile_path_unavailable`, `profile_path_conflict` and `recovery_required` give `partial`. A config set with status `failed`, `rolled_back` or `rollback_failed` gives `partial`. So does a `skipped` one, unless its reason is `already_up_to_date`, `restore_filtered` or `restore_not_enabled`, or only apps that the choices excluded use its module. A `skipped` set with a `null` reason was already up to date, except for optional files that the bundle does not hold, so it keeps `complete`. So does one with the reason `app_not_in_setup`, and a saved version that stayed out for one that is not older, or because a `--restore-target` chose another one. A version that stayed out and is newer than the one that was written gives `partial`. A captured setting of a desktop that this computer does not run cannot be restored and gives `partial`; `--restore-filter` leaves its module out. An item of `staying[]` with the reason `save_again`, `in_earlier_save`, `not_compared` or `for_another_system` gives `partial` in a run with restore on, unless the choices exclude the app of its module. `no_place_on_this_system`, `not_saved`, `kept_only`, and `config_not_carried` never do. The same rules turn the `preview` of a dry run into `partial`, with one exception: `target_not_detected` does not count in a dry run for the module of an app that the same run would install, because the app is not there to be found yet. In a live run it counts. An inline `restore` entry that fails gives `partial` too. `rebuild` carries the outcome in `apply.outcome`; `restore` has no `outcome`, so a client reads the `status` of its `configResolutions[]` and `results[]`. The warnings `source_inventory_dependencies`, `setting_conflict` and `interrupted_restore_undone` are advisory and leave the outcome `complete`. The warning `user_bin_not_on_path` only advises the person how to reach the managed commands: it stays in `warnings` and leaves the outcome `complete` when everything installed and nothing failed.
`verify --no-restore` mirrors an apply that left restore off: a portable setting that differs reports `skipped` with reason `restore_disabled`, each captured configuration and the Home Manager check report `skipped` with reason `restore_not_enabled`, and a matching setting still passes. `verify --restore-filter <expr>` checks only the selected modules, and the Home Manager check runs only when the filter contains `_manifest`. `rebuild` passes both to its own verify. A verify without these flags checks the whole profile. `--restore-filter` and `--only` limit the entries of the manifest's `verify` too: those of a module come with the module, and every other one only when the filter contains `_manifest` (see [The setup's own part](#the-setups-own-part)). `--no-restore` limits only the checks that the engine derives from a restore. An entry of `verify` for a file that a restore writes is still checked, because the engine cannot tell which entries depend on the restore. The only exception is an entry whose path leads to a network share (see *Paths on a network share* under `plan`).
A live apply returns `stateRunId`. A run with no changes may have no generation to undo.
Use `rollback --run-id <stateRunId> --enable-restore --dry-run` to preview the latest outstanding run.
Use `--confirm` in place of `--dry-run` to restore previous values and undo recorded package changes. The apps of Winget and Chocolatey stay; see [Apps of Winget and Chocolatey](#apps-of-winget-and-chocolatey).
This undoes the run's app preferences and packages only. Whole files, registry values of a config set and desktop settings are undone by `revert`, which needs no run ID: it undoes the newest restore. After a run that did both, use both commands. Undo the newest run first, and within one run use `rollback` before `revert`, because a preference can be in a file that the run also restored.
Undo keeps a preference that changed after apply, and reports it as `kept` with reason `setting_conflict`.
A changed value, a settings file replaced by a link, a non-regular or oversized file, and a removed catalogue entry or target count as changes.
It then keeps the run's installed apps, reports the `packages_kept` warning for those that an undo would remove, reverts the run's other preferences and closes the run.
On the Nix lane the kept apps stay in the current profile generation; a later `rollback --to` an older generation removes them.
Undo refuses with `ROLLBACK_FAILED` and changes nothing when the app catalogue does not load or is empty; the same undo works once the catalogue loads. A preference that cannot be read, or that an interrupted restore holds, does not refuse it: that preference waits, as described above, and the run stays open.
Homebrew can leave dependencies installed.

#### What a person gets for an app (`mapping.outcome`, `mapping.facts`)

`mapping.outcome` says in one code what a person gets for an app that the catalogue places or skips. The first line that fits decides:

| `outcome` | When |
|---|---|
| `same_app` | `class` is `exact`, or a suggestion has `sameApp: true` (the chosen one; before a choice, any) |
| `stand_in` | Another suggestion is chosen |
| `partial` | `class` is `lossy` |
| `elsewhere` | The catalogue states that the same app comes from its maker |
| `stand_in` | There are suggestions |
| `not_needed`, `no_match` | The catalogue states that this system does not need the app, or that somebody looked and found nothing |
| `unknown` | Nothing explains the app, not even a note: nobody has looked yet |

- `reason` still says what the person must accept, such as `consent_required`. `unknown` does not say that no version exists.
- `mapping.suggestions[]` lists the suggestions whatever the code is. With `elsewhere` a person can get the app or take a suggestion.
- `outcome` is absent when only a note explains the app, and for the reasons `excluded_by_profile`, `conflicting_choices`, `alternative_not_available`, `duplicate_package`, `ambiguous_install`, `conflicting_install_claim` and every `native_` reason except `native_preview_required`. A client then shows the reason in plain words, and after it the note. It shows the note alone only for `unsupported_on_<os>`, and for `no_package_identity` without a suggestion.
- A client that does not know a code treats it as absent.
- `mapping.suggestions[].installed` is `true` when this computer already has the suggestion. `plan` looks for it as it looks for the apps of the file, also for a distribution package of the same program. The app stays `skipped` until somebody chooses, and choosing a suggestion that is here installs no second copy. The field is never `false`: without it, Endstate did not find the suggestion or could not look. `apply`, `verify` and `plan --target` never send it.
- `mapping.suggestions[].icon` shows a suggestion before it is installed, from the lists of apps on this Linux computer. It has the form and the limits of the `icon` of a row, and only `plan` and `apply --dry-run` send it, with `--json`. Without it, draw a placeholder.
- An app without any package name now has a `mapping` too, with class `unsupported`, reason `no_package_identity` and the outcome `unknown`, unless the next lines say otherwise.
- **On Windows, a program without a package can be here already.** Its save knows it only by the entry in the uninstall list (`fingerprint`). When the uninstall list of this computer has an entry with the same key, and with the same publisher or the same name without the version, the row under driver `catalog` says that the app is here in `plan` (`present` with `plannedAction` `none`) and in `apply` (`present` with reason `already_installed`). In `verify`, the result follows the [version drift rules](#version-drift-on-windows). `version` is the installed version when it can be determined. The row has no `mapping`. Without a module for the app, a name alone proves nothing. Another installer of the same program writes another key, so the app of a module is also here when an entry has the same name as the saved one. A version with a dot, words such as "Beta 5" after a number, an architecture, a language and the words of an installer, such as "(User)", do not count, and every other word and a whole number do. Under another key, the publisher has to be empty, the saved one or one that the catalogue has for the app. Under the saved key it can be any, because a maker can get a new name. An entry with another key and another publisher is not the app, and neither is one with the key of [a game store or a web page](#one-program-has-the-settings). The row then stays `skipped`, and the preferences of the app are not written, with reason `setting_owner_unavailable`. An app with saved preferences is also here when Winget or Chocolatey has a package that the module of these preferences names, and the name in the save is [all of a name of that module](#capture-subset-selection-capture---only). The row then has that package in `driver` and `ref`. Nothing installs. The counts and the item events say the same. A row with a `note` or a suggestion stays as it is, and so does each row of `plan --target`.
- **One judgement says whether an uninstall entry is the program that has its name.** It holds for the install, for "is it here", for "comes once", for "left out", for the note, the suggestions and the description, and for the settings of an app. It has four degrees:
  - *Proven*: the publisher is a known one. Known are the publishers of the catalogue and the one that the save holds for the app.
  - *Named*: the entry has no publisher, or no publisher is known.
  - *Doubtful*: only the publisher differs from every known one. A maker can change its name, so this is a question and never a verdict.
  - *Another program*: the key is one that a store or a browser writes, or the publisher differs and the entry has more in its name than the program.

  Something speaks against a doubtful entry and against another program. In a new save and in `scan`, only the key of a store or a browser does, so a publisher costs no settings there. For an update, see *One program has the settings*.
- **The answer to the question of a doubtful entry counts for everything.** The entry has one row, and that row holds the settings of the module when no better row does: a package or an entry that nothing speaks against. Choosing the app, or giving the consent that it needs, installs it, restores its settings and lets `verify` check them, also with `--only`. `--only` alone is no answer. Without an answer neither the app nor these settings come, and the `note` of the row ends with "Its settings in the save come only then too.". They stay in `restoreModulesAvailable`, so that a client can keep them chosen. In `plan --target`, their `modules[].files` is `unknown`. `restore` and `--only` with the ID of the module bring them without an answer.
- **A name alone never installs.** The uninstall entry of an app installs it only when its publisher is one that the catalogue knows for the module. Its key must not be one that a store or a browser writes: `Steam App` and a number, a number and `_is1` (GOG), or 32 hexadecimal digits (a page that a browser shows as an app). This holds on every system. An entry with the right name and another publisher, or with none, or for a module without a known publisher, is `skipped` under driver `catalog` with reason `no_package_identity`, the outcome `same_app`, one entry with `sameApp` in `mapping.suggestions[]`, and a `note` that begins with "Is this the app that you had?". Its `mapping.sourceId` is the package of the module, or `uninstall_list:` with the key of the entry when the module has none or when something speaks against the entry, and a person chooses the app by it as every suggestion. When something speaks against it, `mapping.moduleId` is empty, and no description and no other note of the program is there. Where Endstate installs no package of the program on this system, another publisher alone changes nothing: the row has the explanation or the replacement. A program in `listed` that names a publisher still needs it. The entry of a store or of a web page gets nothing of the program there; the row of an entry from Steam says that Steam installed it. An answer that leaves such an app out, or that names no offer of the row, holds back the settings that only this entry can have. The `note` of its row then ends with a sentence that says so, and with `--only` the warning `only_settings_left_out` gives the reason. Neither is there when `--only` names the module of the settings, because they come then. When the version for this system needs consent, the reason is `consent_required` or `unfree_consent_required` with the same `note`, and the consent is also the choice.
- `publishers` in `catalog/app-facts.json` lists the publishers that an uninstall entry can have, by the ID of the module, or by the Windows package of an app that the file names without a module. Letter case, signs, spaces, the start of a web address (`http://`, `https://`, `www.`), a mail address in angle brackets and the legal form at the end, such as "Inc.", do not count.
- On another system, a save from Windows (`captureOS` `windows`) places such an app as the Windows package of its module, when its uninstall entry is the app itself: the package that the module names, or else the only one that it recognises its app by. A module of the major version in the entry comes first ("Example 3" for "Example 3.0.4"); otherwise all modules that fit the entry need the same package. For a module that only recognises the package, the entry also has to fit one of its uninstall names, when it lists any. There the name also counts without "(User)" and the like, and without "release" or "version" before the number, and the whole ID of the package is a name too. An app that no module is for is found by its name in `catalog/app-facts.json`, where only a version with a dot does not count. The `mapping` then has that package as its `sourceId` and says what a save with that package would say: an install, a reason such as `consent_required`, or `unsupported_on_<os>` with the suggestions. The Windows package itself never installs there.
- **On Linux, such a save also places a program that no package installs on Windows.** Its module recognises it by the uninstall list, or an entry of `catalog/app-facts.json` describes it. Text in square brackets at the end of its name, such as "[Supporter Edition]", does not count, and neither do the signs "®", "™", "(R)" and "(TM)". The row says what the catalogue has: an install, a reason such as `consent_required`, or `unsupported_on_linux` with the note of `leftBehind`, the `outcome` and the suggestions. `mapping.sourceId` is `uninstall_list:` with the key of the entry, such as `uninstall_list:Steam App 1234567`, so each row has its own, and choices name the row by it.
- In `catalog/app-facts.json`, `listed` says how the uninstall list shows a program: `names`, `key` and `publisher`. Each text is a regular expression for the whole value, and the letter case does not count. The program has one identity in `from`, `catalog:` with a name that the catalogue gives it, and `leftBehind`, `alternatives` and the facts of a suggestion use that identity. A module without a package for Windows has the identity `catalog:` with its ID without `apps.`, and its entry has `moduleId` and no `listed`. An uninstall entry with another publisher is not the program of `listed`. One with no publisher is, except where `listed` has a `key`: there the pattern has to allow it. An entry that fits several of them is first the module whose publisher it has, then the program of `listed`, then a program that the facts name with a Winget package, and last the module of which it has only the name.
- On Windows, an app without a package name gets the package that its module names with class `exact`, for example from Chocolatey, when its uninstall entry in the save (`fingerprint`) is the app itself. It then installs without a question when the entry has a known publisher, as above. The `mapping` has class `exact`, the module's `note`, and that package as the `sourceId`, such as `chocolatey:example`. The settings in the save do not change the answer. An entry that no module or several modules fit brings nothing.
- An entry is the app itself when its name is the ID or the display name of the module, or the last part of the ID of its package. So is a name that a pattern of the module describes from `^` to `$`. A version, an architecture and a language code in the name do not count.
- **The app comes in its language.** A module can list the packages of its app in other languages in `matches.winget`: the ID of its own package with the language code as the last part. Each of them is the app, as the own package is. On Windows, "Mozilla Firefox (x64 de)" then installs `Mozilla.Firefox.de`. `mapping.sourceId` stays the package that the module names, which is the English one. For a language without a package, the row is a question: `skipped` with reason `no_package_identity`, a `note` that names the language, and the English package as the suggestion.
- `entryNotes` in `catalog/app-facts.json` has, by the ID of a module, a sentence for a row that such an entry brings on Windows. It is a part of `mapping.note`, after the `note` of the module. A row from a save of Linux or macOS does not have it.
- The version of the entry does not decide. An old version, a whole number and a pre-release or nightly suffix that is joined to the version all bring the newest released version. A word of its own, such as Beta, is a part of the name. Only a package with a major version as the last part of its ID needs an entry of that version.
- Every other entry, such as another edition, an add-on or a driver, has the row of an unknown app and changes nothing for the app itself.
- **Such a row does not bring what the save leaves out.** The save can keep the uninstall entry of an app, or its settings, and have the app in `leftOut`. The row then gets no package and no offer, and `plan`, `plan --target`, `apply` and `verify` give the same row: `skipped`, with reason `no_package_identity` and a `note` that names the left-out app. The note does not say whether this computer has the app. The settings arrive as before. This holds for each name in the entry and in `also`, whatever `by` says: the package itself in any letter case, its Chocolatey variant with `.install` or `.portable` at the end, another package or program with the name of the app, and, without a name, each package of the module. An earlier choice of the offer changes nothing. A second uninstall entry that was left out alone does not hold back the entry that the save has, and an entry that something speaks against is not the left-out app.
- **An app comes once.** The row is the same when `apps` or `waitingApps` has the app as another package of its module, or as such a Chocolatey variant. The `note` names that package. The `displayName` of another package has to be the name of the app. A package without a `displayName` does not count, because it can be another edition. The package that the module names itself and its Chocolatey variant count also without one. An entry that something speaks against has a row of its own beside the package.
- When a save has settings and no app that fits their module, the package is an offer, because settings stay when somebody removes an app. The row is `skipped` under driver `catalog` with reason `no_package_identity` and a `note`. The `mapping` has the outcome `same_app`, and a client words the row by it and by the `note`: here the reason says only that nothing installs before a choice. `mapping.suggestions[]` has one entry with `sameApp`, `note` and `install`. The person chooses it by its `id` under `mapping.sourceId`, as with any suggestion. The mapping then has class `exact`, and the suggestion stays in the list so that the person can take the choice back.
- On Linux, a save from Windows brings the same offer of the version for Linux. When that version needs consent, the row has no suggestion: its reason is `consent_required` or `unfree_consent_required`, its `note` says that the save does not show the app, and the consent is also the choice. `plan` and `apply` show an app that is already on this computer as present. The settings of the module come in the run that installs the app.
- Such an app is here when the uninstall list has the saved entry or an entry with the name of the app itself that nothing speaks against, or when the package manager has the package. When something speaks against the saved entry, only its own program counts, by its key and name or by its name and publisher, and the row is under driver `catalog`. After the person chose the app, the app of the module counts too. A settings folder never counts. While the uninstall list has it, no command asks for Chocolatey on its account. `plan --target` asks nothing of this computer.

`mapping.facts` holds short texts about the app, and `mapping.suggestions[].facts` about a suggestion for this app. Each text is optional: `what` says what the app is, `lose` what the person loses, `need` what it needs, `do` what the person does and `risk` what can go wrong. The engine never makes up a missing text. `mapping.note` and the note of a suggestion stay complete, so a client can always show them. After the choice of a suggestion, `mapping.facts` keeps only `what`. The texts beside a statement of the catalogue show only when `outcome` is that statement.

The texts and the statements come from `catalog/app-facts.json`. They never change what installs. Only `publishers` does, and only for an app that the save knows by its uninstall entry. The engine leaves out an entry that it cannot read, or the whole file, and says so in one `app_facts_unreadable` warning. The warning itself leaves the outcome of `apply` as it is. Without a publisher that it needs, an app waits for a choice instead of installing, and nothing else installs because of it. A missing file does the same and gives no warning. A result never carries the sources of the texts.

```json
{ "type": "app", "id": "example-viewer", "driver": "catalog", "currentStatus": "skipped", "plannedAction": "skip", "reason": "unsupported_on_linux",
  "displayName": "Example Viewer",
  "mapping": { "sourceId": "winget:Example.Viewer", "reason": "unsupported_on_linux", "class": "unsupported", "outcome": "elsewhere", "moduleId": "",
    "facts": { "what": "Image viewer", "do": "Download it from the maker's site." },
    "suggestions": [ { "id": "example-paint", "name": "Example Paint", "note": "Draws only.", "platform": "linux", "from": ["winget:Example.Viewer"],
      "install": { "ref": "example-paint" }, "facts": { "what": "Image editor", "lose": "Your saved albums stay behind." } } ] } }
```

These fields are additive in schema `1.0`. An older client ignores them.

### Plan for Another System (`plan --target`)

`plan --target <windows|linux|darwin>` answers for a computer with that system, on which Endstate's installers work and no app of the file is installed. The target can also be the current system. Additive in schema `1.0`. A client passes the option only when `commands.plan.flags` lists `--target`, because an older engine ignores it and answers for the current computer. The value can also follow an equals sign.

- The engine reads the file, the file of `--choices` and the catalogue. It runs no program, uses no network, writes nothing and unpacks nothing. A bundle passes the checks of `plan` without the option.
- A value other than the three, or no value, fails with `MANIFEST_VALIDATION_ERROR`. The option always needs the catalogue: without it, `plan --target` fails with `MODULE_CATALOG_UNAVAILABLE`.
- The answer has no `restoreEntries` and no `networkPaths`: both describe a restore on this computer. For the same reason `--restore-filter` beside `--target` fails with `MANIFEST_VALIDATION_ERROR`. `modules[]` and the warning `restore_without_module` say what happens to the saved settings. A client that shows each target of a restore calls `plan` without the option on the computer that gets the setup.
- `version` and `otherSource` of a row belong to the package for the target system.
- The answer has the shape of `plan`: the same rows, reasons and `mapping` as `plan` on such a computer. Three things differ, because only that computer knows them:
  - A package that Endstate installs only through the distribution's package manager is `skipped` with reason `native_preview_required`, without `mapping.native`.
  - The preference that makes a browser the default on Linux has status `drift`, or `failed` with reason `conflicting_handlers` when two browsers in the file claim it. `plan` on the computer says `skipped` with `handler_unavailable` until the browsers are installed.
  - A preference with reason `choose_playback_device` has no `playbackDevices`.

```json
{
  "target": "linux",
  "manifest": { "path": "setup.endstate", "name": "example", "hash": "9f2c4e81a7b3d605" },
  "plan": { "total": 2, "toInstall": 1, "alreadyPresent": 0, "skipped": 1 },
  "actions": [
    { "type": "app", "id": "example-notes", "ref": "org.example.Notes", "driver": "flatpak", "currentStatus": "missing", "plannedAction": "install",
      "displayName": "Example Notes", "mapping": { "sourceId": "winget:Example.Notes", "class": "exact", "moduleId": "apps.example-notes" } },
    { "type": "app", "id": "example-vpn", "ref": "", "driver": "catalog", "currentStatus": "skipped", "plannedAction": "skip",
      "displayName": "Example VPN", "reason": "native_preview_required", "message": "…",
      "mapping": { "sourceId": "winget:Example.VPN", "reason": "native_preview_required", "class": "exact", "moduleId": "apps.example-vpn" } }
  ],
  "settings": [
    { "appId": "example-notes", "moduleId": "apps.example-notes", "id": "editor.fontSize", "class": "exact", "status": "drift" }
  ],
  "modules": [
    { "moduleId": "apps.example-notes", "displayName": "Example Notes", "appIds": ["example-notes"], "files": "partly",
      "staying": [
        { "moduleId": "apps.example-notes", "path": "configs/example-notes/window.ini", "reason": "no_place_on_this_system", "message": "Endstate knows no place on Linux for this setting of Example Notes." }
      ] }
  ],
  "staying": [
    { "moduleId": "apps.example-notes", "path": "configs/example-notes/window.ini", "reason": "no_place_on_this_system", "message": "Endstate knows no place on Linux for this setting of Example Notes." }
  ]
}
```

`target`, `modules` and one row in `settings` for each saved preference come only with `--target`, so a client can recognise the answer by `target`:

| Field | Meaning |
|-------|---------|
| `target` | The system of the answer |
| `modules[]` | One row for each module whose files, registry values or desktop settings the file holds, in the order of the file. Absent when there is none |
| `modules[].moduleId`, `modules[].displayName` | The module. The name is the ID without its tier when the catalogue does not know the module |
| `modules[].appIds` | The `id` of each row in `actions[]` that the settings belong to, by the rule of `--only`. An empty array when there is none, for example for a desktop setting |
| `modules[].files` | What happens to the saved files, below |
| `modules[].staying[]` | The items of `staying[]` for this module. Absent when there is none |

| `files` | Meaning |
|---------|---------|
| `restored` | Its restore entries run there, when restore is on. `byHand` in the capture result names the exceptions |
| `by_hand` | Nothing restores them. The person can take them from the file |
| `partly` | Some of the files run there, and `modules[].staying[]` names the rest |
| `stays` | No file of the module goes to the other system |
| `unknown` | It depends on the other computer, or the file does not say: a config set, files that need an installed copy of an app that does not install, a file that names no source system, settings that wait for the answer to the question of their app, or an older file that does not name the modules of its restore entries |

A preference with status `drift` arrives there when restore is on, also when its app has to be installed first. Every other row has the `reason` that `plan` gives there.

These fields come with and without `--target`:

- `unmapped`: the `sourceInventory` packages that nothing explains, those of the `source_inventory_unmapped` warning.
- `dependencies`: the `sourceInventory` packages that other programs pull in, those of the `source_inventory_dependencies` warning.
- A row with `driver: "manual"` for an app with `manual.verifyPath` and no package for the system, on every system. The `driver` that the file gives the app does not count, and `apply` and `verify` report the app the same way. `plannedAction` is `install` when the path is absent; the person installs that app. The path can have the wildcards `*`, `?` and `[0-9]` (one digit), as `matches.pathExists` of a module, for a folder whose name has a version; one match is enough. Every other character is itself, also another bracket as in `App [x64]`, and on Windows upper and lower case are the same. A name that itself has a wildcard is found as it is. `plan`, `apply`, `verify` and `scan` look the same way. On macOS they also find an app in the folders of apps that [moved](#linux-discovery-source-health) from its path. With `--target` the engine does not look for the path and counts it as absent. A file from another system gives no such row.

`plan --target` does not show a restore entry that names a real module but writes to another place, nor a `homeManager` block. `plan` without the option has both in `restoreEntries`. An app whose settings alone are in the file has a row in both only when its module is known by a folder and the file comes from that system (see *Rows that stand for a module*).

### Convergence (`--prune`)

`apply --prune` converges the engine-managed set to *exactly* the manifest: after the install phase it removes installed-but-undeclared packages ("drift") in one atomic generation switch. Convergence is realizer-only (Nix on Linux/macOS); Winget and Chocolatey driver lanes refuse with `CONVERGENCE_UNSUPPORTED`, changing nothing. Package-stage only: prune never touches configuration restore, `state/backups/`, or the revert journal.

| Flag | Behavior |
|------|----------|
| `--prune` | After install, remove installed-but-undeclared packages. Destructive, so it requires `--confirm` (or `--dry-run`). |
| `--confirm` | Required to execute the prune. Without it (and without `--dry-run`) the command removes nothing and ends with `INTERNAL_ERROR` — the install phase ran, `data` has its results beside the error, and a rollback can take them back. |
| `--dry-run` | Preview only: the would-be-pruned set is reported in `data.pruned` without removing anything and without requiring `--confirm` (install and prune are both preview-only). |

On a converging run the result carries a `pruned` field — the element names removed this run (omitted when empty):

```json
"data": {
  "dryRun": false,
  "summary": { "total": 1, "success": 0, "skipped": 1, "failed": 0 },
  "actions": [ /* ... */ ],
  "pruned": ["ripgrep"]
}
```

The recorded Provisioning Generation reflects the converged set: `addedRefs` for packages installed this run and `removedRefs` for packages pruned this run, with `native` set to the final advancing generation. A no-op convergence (nothing added or removed) records no generation.

```json
```

### Version capture and pinning (Windows package drivers)

On Winget and Chocolatey, each Provisioning Generation item records the installed `version` reported by the selected driver (best-effort — empty when the manager exposes none). The Nix realizer pins exact versions through its ref, so Nix generations leave `version` empty.

`capture --pin` writes each captured package driver's installed version into the emitted manifest's `version` field when portable. Microsoft Store packages omit exact pins and produce one aggregate `store_version_unpinned` warning; community WinGet and other supported drivers retain normal pinning. On Linux and macOS `--pin` writes no `version` and gives the warning `pin_not_supported`.

Without any option, `capture` records what this computer had: the installed version of each app in `seenVersion`, and the source that it came from in `seenSource`. The words are in [profile-contract.md](profile-contract.md). `seenVersion` is absent when the source gives no exact version: an empty one, `Unknown`, or one that starts with `<` or `>`. Neither field asks for anything: `apply` installs the current version, and `verify` does not measure against it. With `--update`, an app that is installed now gets both fields anew, and another app keeps the earlier ones, also one that `--only` did not name. A file made with `--share`, `--portable` or `--sanitize` has neither field. Both are additive in schema `1.0`. Engines before this change ignore them, and wrote the installed version of a Nix, Homebrew or Flatpak app to `version`.

A manifest app MAY declare a `version` to **pin** the install:

```jsonc
{ "id": "vscode", "version": "1.89.0", "refs": { "windows": "Microsoft.VisualStudioCode" } }
```

- When `version` is declared, Winget or Chocolatey installs that exact version through the selected driver. The recorded generation item carries the pinned `version`.
- By default, pinning is **pin-on-install only**: a package already installed at a different version is left untouched (reported `present`). Use `--repin` (below) to converge a drifted version.
- If the declared version is unavailable, that package fails as `INSTALL_FAILED` (the requested version appears in the message); no other version is installed in its place. Other packages in the run are unaffected.
- Pinning applies only to backends that support versioned install (Winget and Chocolatey). The Nix realizer ignores `version` because its ref is already the pin; this is not an error.

### Version convergence (`--repin`)

`apply --repin` reinstalls a declared `version` when the installed version has drifted from it through the selected version-capable driver — the enforcement counterpart of pinning. Winget and Chocolatey support it; the Nix realizer ignores it.

| Flag | Behavior |
|------|----------|
| `--repin` | Reinstall the declared version over an already-installed drifted one. Destructive (a reinstall / possible downgrade), so it requires `--confirm` (or `--dry-run`). |
| `--confirm` | Required to execute the re-pin. Without it (and without `--dry-run`) the command reinstalls nothing and ends with `INTERNAL_ERROR` — the install phase ran, `data` has its results beside the error, and a rollback can take them back. |
| `--dry-run` | Preview only: drifted apps are reported (as actions with reason `version_drift`) without reinstalling and without requiring `--confirm`. |

A converged app is recorded `installed` at the declared version in the Provisioning Generation. Drift is evaluated only for apps that declare a `version`; default `apply` (no `--repin`) leaves a drifted version untouched.

### Configuration stage (home-manager, realizer-only)

On the Nix realizer, `apply --enable-restore` runs the Home Manager configuration stage after the package phases. An explicit `homeManager` input or trusted captured sets declaring `home-manager` can supply its configuration. The driver path does not activate Home Manager.

```jsonc
{
  "homeManager": { "flake": "/home/me/dotfiles#hugo" }  // a home-manager flakeref
}
```

- `homeManager.flake` is a home-manager flakeref (e.g. `/home/me/dotfiles#hugo` or `github:me/dotfiles#hugo`) — a power-user escape hatch. The engine activates whatever flakeref it is given; engine-generated inputs may produce this flakeref in a later release without changing the stage.
- `homeManager.config` is a path (resolved relative to the manifest, with variables and `~` as in the source of a restore entry) to a `home.nix` the engine **wraps in a generated flake** before activating it through this same stage — so the user supplies only their configuration, never the flake, inputs, pinning, identity, or activation wiring.
- `homeManager.settings` is a **declarative, Endstate-native config block** the engine compiles into a `home.nix` (then wrapped exactly like `homeManager.config`) — so the user declares configuration in Endstate's own format and never writes Nix at all. See *Declarative catalog* below.
- `settings`, `config`, and `flake` are **mutually exclusive** (exactly one home-manager input); a manifest declaring more than one fails to load with a clear validation error.
- **Engine-owned and consented.** The stage requires `--enable-restore` and declared Home Manager authority. The engine prepares explicit inputs before package mutation. Captured sets use final post-install detection; the engine stages them and freezes the combined activation before any settings writer runs. A real apply builds the frozen derivation, then runs its store `activate` script without arguments. The process inherits the native environment and sets `HOME_MANAGER_BACKUP_EXT=endstate-backup`. A dry run prepares without building or activating.
- **Backup-on-clobber.** `-b endstate-backup` makes home-manager move any pre-existing file it would replace to `<file>.endstate-backup` instead of failing (honors *backup-before-overwrite*).
- **Recorded.** A successful activation is recorded in the Provisioning Generation under `homeManager` (the activated flakeref and the resulting home-manager generation number). A config-only apply (no package changed) still records a generation.
- **Realizer-only.** The winget/driver path never activates home-manager (a declared `homeManager` block is ignored there).
- **Errors (the moat).** A systemic failure (daemon unavailable → `REALIZER_UNAVAILABLE`, permission → `PERMISSION_DENIED`) surfaces as a top-level envelope error; any other activation failure surfaces as `INSTALL_FAILED`. Raw home-manager / Nix output appears only in `error.detail`, never in `error.message`.

#### Captured settings with a declared Home Manager writer

The current trusted Linux module selects the writer after shared compatibility
resolution and staging. Its capture snapshot cannot select executable behavior.
The first bridge supports regular-file copies; unsupported operations report
`settings_strategy_unavailable` on their set without direct mutation.

The engine composes captured placements with explicit settings or a configuration
wrapper. It keeps target paths and staged sources distinct, validates native
placement, and rejects duplicate ownership before combining declarations.
Home Manager reapply accepts its existing symlink leaves; direct restore keeps
its stricter symlink policy.

An explicit flake activates independently. Captured sets require a separate
generated import module and report `status: "skipped"` with
`reason: "home_manager_import_required"`, until the live files hold the captured
content. Then the import is done, and the set reports `skipped` with
`already_up_to_date`. Apply compares the files after the activation of the explicit
flake, and a preview compares them as they are now. Their `direct` or `migrate`
compatibility remains unchanged. Existing per-set remediation carries the stable
module reference. It is neither a target path nor the explicit flake's external
ownership action. Independent activation does not complete those captured sets.

Standalone restore skips Home Manager sets with apply/rebuild remediation.
An unavailable backend never selects direct copying. Preview makes no activation
or content-success claim. A captured row reports restored only after its own
activation and content checks complete.

An external Home Manager owner found by the check just before activation also
makes captured sets report `home_manager_import_required`, with the same check of the
live files. An unreadable Home
Manager ownership state or settings registry fails the captured set with
`status: "failed"` and `reason: "target_detection_failed"`; independent direct
and package results still complete. When a run stops with a top-level error
before a captured set is attempted, that row stays `status: "planned"`.

The evaluated `dconf.settings` keys of a selected Home Manager input are claims
on the GNOME values with the same identity, so both owners report
`target_collision` in preview and apply.

In apply, the engine lists the files of the built activation before any settings
writer runs, when another selected owner claims a file or desktop target. These
files replace the evaluated targets for the collision check and for captured
placement confirmation, so recursive declarations and activation-only flakes are
covered. A direct restore or captured placement on one of these files reports
`target_collision`, and the activation does not run. There is one exception: a restore
entry that names no module, on a file that Home Manager places for a module, is held
back alone (see *An entry beside a module in a restore*). An unreadable built tree, or
one above the engine's entry bound, fails the Home Manager item and its captured
sets with `status: "failed"` and `reason: "target_detection_failed"`. The command
then returns `RESTORE_FAILED` with `detail.reason` set to that reason and
`detail.diagnostic` holding the engine's explanation. `detail.diagnostic` is
diagnostic text, not a stable machine reason. Direct restores and package results
still complete. Preview reports a blocked captured set with the same status and
reason as apply, without building or activating.

#### The config stage under a restore filter

`--restore-filter` governs the declared `homeManager` configuration too. The reserved
word `_manifest` in the filter selects it, for example `apps.git,_manifest`. A filter
without the word leaves it out: `apply`, its dry run, `rebuild` and `verify` do not
prepare, evaluate, activate or verify it. Selected captured sets that Home Manager
places still run. With `--only`, the declared configuration comes only with the word (see
*The setup's own part*).

An activation removes the files of the active Home Manager configuration that the new
one does not hold. When a filter or `--only` is given and the activation holds only captured sets,
the engine compares both lists of files. If the activation would remove a file, it does
not run. Its captured sets report `status: "skipped"` with `reason:
"home_files_would_be_removed"`, and the command returns `RESTORE_FAILED` with that
reason in `error.detail.reason`. The message names some of the files. The remediation
names `_manifest` only when the options left out a declared `homeManager`. It does not
advise a run without a filter, because that run would remove the files. A list that
cannot be read gives `target_detection_failed`. A dry run gives the same answers, except
when evaluation cannot list every target; then the warning about the incomplete check
applies. Package results and direct restores still complete. Without both options this
check does not run.

#### Dry run of a configuration of the setup

A dry run does not evaluate Nix code that a setup brings, because that code can fetch from
any address and read any file. This holds for `homeManager.flake` and `homeManager.config`,
with and without captured sets that Home Manager places beside them. The `home-manager` item
has the status `would_configure` with `reason: "home_manager_not_evaluated"`, the `homeManager`
object has the same `reason` and a `message`, and one warning with that code says that nothing
of it was checked. The dry run still finds a collision that needs no evaluation: between two
captured sets, or with an entry of `restore`. `apply` without `--dry-run` evaluates and checks
the configuration before it writes settings.

What the engine renders from `homeManager.settings`, or for captured sets alone, uses only
the pinned inputs of the engine and the files that `homeManager.settings.files` names. In a save
these are files of the save and no others; a setup that a person wrote can also name files of
the computer. A dry run reads these files and evaluates the result. When one of them, or the
file of `homeManager.config`, leads to a network share or behind a link that cannot be
followed, the dry run reads none of them and answers with `home_manager_not_evaluated` as
above. When the person has a Home Manager configuration of their own, `modulePath` is then
empty, because only `apply` makes the whole module.

#### Generated flake (the `homeManager.config` wrapper)

When the manifest uses `homeManager.config`, the engine generates a wrapper flake and prepares its frozen activation through the same native resolution path:

```jsonc
{
  "homeManager": { "config": "./home.nix" }  // a path to a home-manager config file
}
```

- **Engine-generated and pinned.** The engine renders a `flake.nix` that pins `nixpkgs` (`ENDSTATE_NIXPKGS_PIN`) and `home-manager` (`ENDSTATE_HOME_MANAGER_PIN`, with `nixpkgs` following), pins `pkgs` to the host system, and injects the machine identity — `home.username`, `home.homeDirectory`, and `home.stateVersion` (the last overridable via `ENDSTATE_HM_STATE_VERSION`) — so the user's `home.nix` never hardcodes machine-specific values.
- **Inspectable and importable.** Each generated flake has a distinct persistent directory below `state/home-manager/<name>/`. The engine copies the source configuration into `home.nix`. The shared `default.nix` entry imports that file and any generated secret references. The generated flake and an external owner use that same entry. Later generation preserves earlier modules and staged payloads.
- **Recorded under the generated flakeref.** `<dir>` is written as Nix reads an address: a character such as `#`, `?`, `%` or a space in the state folder has its percent form, for example `%23`. `ownershipAction.modulePath` and the text of an answer have the path as the file system has it. A successful activation records the generated `<dir>#<name>` flakeref (and the resulting home-manager generation) in the Provisioning Generation, exactly as a direct `homeManager.flake` is recorded.
- **`--dry-run` reveals without evaluating.** On `--dry-run` the engine generates the flake, reports it in the apply result (`homeManager.generated: true`, `homeManager.activated: false`) and removes the folder that this run made at the end, and no other, so `homeManager.flake` leads to nothing afterwards. It evaluates no configuration of the setup and activates nothing. The folder stays when the answer asks a person to import its module.

Generated directories remain after a real run, and after a dry run whose answer names their module for an import. Retention uses disk space; the engine does not prune imports that an external owner might still use. A failed generation removes only its incomplete directory and returns no import path.

Each fresh directory resolves its own lock. Release defaults use immutable inputs; advanced mutable input overrides resolve again for each artifact. The engine does not copy an earlier lock.

The `modulePath` in an external ownership action identifies `default.nix`. Import that entry to include staged payloads and optional secret references. The owner keeps control of its source graph and activation. Pure owner flakes can declare the generated directory as a non-flake input and import its entry through that input.

The `homeManager.config` wrapper copies one configuration file. It does not relocate that file's relative imports or other source-graph dependencies. This limit does not affect files that `homeManager.settings.files` explicitly stages.

The apply result carries a `homeManager` object when the config stage runs: `{ "flake": "<flakeref>", "generated": <bool>, "activated": <bool> }` — `generated` is `true` for an engine-generated input (`homeManager.settings` or `homeManager.config`) and `false` for a direct `homeManager.flake`; `activated` is `false` on `--dry-run`. When a dry run did not evaluate the configuration, the object also has `reason: "home_manager_not_evaluated"` and a `message` for people; both are absent otherwise. (Optional, omitted when no config stage runs; additive in schema 1.x.)

#### Generated activation ownership

Before package mutation, the engine observes the native Home Manager generation
and its exact activation output together. It checks ownership again immediately
before generated activation. Only a missing native profile establishes absence.
Malformed, unreadable, incomplete, or changing profiles produce an error.
Unreadable provisioning history also leaves ownership unknown.

An exact activation-output match in Endstate history establishes ownership.
Generation-only matching remains available when all Home Manager history lacks
output identity. A generation-only record cannot override conflicting output
history. A failed activation record establishes ownership, but cannot establish
successful settings completion.

An established external owner receives `homeManager.ownershipAction` with
`owner: "external"`, `action: "import_generated_module"`, `required: true`,
`modulePath`, `message`, and the observed `activeGeneration` when present.
The engine does not activate that generated configuration or edit the owner's
source graph. Clients present the action without treating it as completed activation.

Unknown ownership returns `INPUT_PROVENANCE_UNRESOLVED` with
`error.detail.subcode: "home-ownership"`. Native permission and availability
failures retain `PERMISSION_DENIED` and `REALIZER_UNAVAILABLE`. A late error
preserves any package work already committed. If activation ran but its resulting
identity cannot be observed, the error includes `stage: "commit"` and
`committed: true`; this does not establish a successful activation identity.
A known process-start failure does not claim that activation ran.

#### Declarative catalog (the `homeManager.settings` input)

When the manifest uses `homeManager.settings`, the engine compiles the declaration into a `home.nix` and then wraps + activates it exactly like `homeManager.config` above (same generated flake, pinning, identity, recording, inspectability, and `--dry-run` reveal). The user declares configuration in Endstate's own format and never writes Nix.

```jsonc
{
  "homeManager": {
    "settings": {
      "git":      { "userName": "Hugo", "userEmail": "h@x.com", "defaultBranch": "main" },  // curated
      "shell":    { "aliases": { "ll": "ls -la" }, "sessionVariables": { "EDITOR": "nvim" } },
      "direnv":   { "enable": true },
      "starship": { "enable": true },
      "programs": { "bat": { "enable": true } },          // raw home-manager passthrough
      "files":    { "~/.config/foo/bar.conf": "./payload/bar.conf" }  // any file, text or binary
    }
  }
}
```

- **Hybrid schema.** A curated set of Endstate-native concepts (v1: `git`, `shell`, `direnv`, `starship`) is mapped by the engine to the correct home-manager options; an embedded `programs` object is forwarded to home-manager **verbatim**. The curated layer insulates the declaration from home-manager option renames (e.g. `git.userName` is emitted as `user.name` under `programs.git.settings`, home-manager's new name for `programs.git.extraConfig`). An **unknown key inside a curated concept** (a typo) fails to load with a clear error; the raw `programs` block stays permissive, and any mistake there surfaces as a classified activation error with raw Nix in `error.detail`.
- **A raw `programs` entry may not collide with a curated concept** (e.g. raw `programs.git` alongside curated `git`) — that fails to generate with a clear error rather than producing a double definition.
- **`files` places arbitrary files (text or binary).** Each `target → source` (source resolved relative to the manifest, with variables and `~` as in the source of a restore entry) is **staged into the generated flake directory** (binary-safe; kept inside the flake tree so pure evaluation can read it) and placed via home-manager's `home.file`. This matches the breadth of the Windows module catalog. **Place/restore only**; capturing files back into `settings` is a separate, deferred capability.

Generated file activations include `endstate-home-files.json` in their frozen Nix output. Nix evaluates each declared placement's absolute target and SHA-256 source hash. Apply reads this artifact before settings mutation, with a 1 MiB metadata limit. It persists `homeManager.fileExpectations`: `{ "files": [{ "target": "/home/example/.toolrc", "sha256": "<64 lowercase hexadecimal characters>" }] }`. An empty `files` array proves an empty declared file scope. Absent evidence remains unavailable for legacy records, dry runs, and backends without frozen preparation. Arbitrary configuration modules and direct flakes do not gain inferred file expectations.

Ordinary verification checks activation ownership, activation failures, and these recorded file bytes. It follows Home Manager symlink leaves and reports `missing`, `config_drift`, or `unreadable` as distinct failure reasons. Absent expectations produce `status: "skip"` with `reason: "file_expectations_unavailable"`. Matching bytes do not certify typed settings or file modes.

Opt-in configuration rollback reactivates the recorded frozen activation and checks the prior record's file expectations. Its `homeManager` result adds `verification: "verified"` for matching declared bytes. Legacy records remain reactivatable and report `verification: "unverified"` with `verificationReason: "file_expectations_unavailable"`. Dry runs omit these verification fields. A content mismatch returns `ROLLBACK_FAILED` and retains the committed forward generation as partial history. Current manifests and generated inputs cannot replace the prior expectations.

---

## Command: `rebuild`

Rebuilds a machine from a capture bundle (`.endstate`, or the legacy `.zip`) or a bare manifest (`.jsonc`) in one command: it (optionally) extracts the bundle, installs the declared apps, restores configuration, then verifies the result. Restore is ON by default. Local file input only — URL input is rejected.

```powershell
endstate rebuild --from ./MyProfile.endstate --dry-run --json
endstate rebuild --from ./MyProfile.endstate --confirm --json
# The legacy .zip extension is still accepted, permanently:
endstate rebuild --from ./MyProfile.zip --confirm --json
endstate rebuild --from ./machine.jsonc --no-restore --json
```

### Flags

| Flag | Behavior |
|------|----------|
| `--from <path>` | Required. A local capture bundle (`.endstate`, or the legacy `.zip`; matched case-insensitively) or a `.jsonc` manifest. A value containing a URL scheme (`://`) is rejected with `NOT_SUPPORTED`; a missing path returns `MANIFEST_NOT_FOUND`; an empty value returns `MANIFEST_VALIDATION_ERROR`; a bundle without `manifest.jsonc` returns `MANIFEST_PARSE_ERROR`. |
| `--confirm` | Required for a live run (restore on, not `--dry-run`). Without it a live rebuild refuses with `CONFIRMATION_REQUIRED` **before any mutation** (before extraction, planning, install, or restore). |
| `--dry-run` | Preview only: previews the plan without installing, restoring, or verifying. Needs no `--confirm`. The result carries no `verify` data. |
| `--no-restore` | Install and verify without restoring configuration. Non-destructive, so it needs no `--confirm`. Verification does not look at the entries of `verify` whose path leads to a network share. The result reports `restore: "disabled"`. |
| `--bootstrap-backends` | Propagated unchanged to the underlying apply stage; authorizes bootstrap and verification of selected missing optional backends. |
| `--install-added <kind:name[,...]\|all>` | Propagated unchanged to the underlying apply stage: installs these [extensions and tools](#what-a-person-added-to-an-app-additions) of the save after the apps and the settings. |
| `--no-bootstrap` | Propagated unchanged to the underlying apply stage; unavailable backend lanes are visibly skipped. |
| `--events jsonl` | Stream events to stderr. `rebuild` composes the apply stream (including config-resolution/config-migration events when applicable) and verify stream unchanged; it defines no rebuild-only event type. |

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "rebuild",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "from": "C:\\Users\\me\\MyProfile.endstate",
    "bundle": {
      "extracted": true,
      "schemaVersion": "1.0",
      "capturedAt": "2024-12-19T10:00:00Z",
      "machineName": "OLD-PC",
      "endstateVersion": "0.1.0",
      "configModulesIncluded": []
    },
    "dryRun": false,
    "restore": "enabled",
    "apply": { "dryRun": false, "summary": { "total": 12, "success": 10, "skipped": 2, "failed": 0 }, "actions": [] },
    "verify": { "summary": { "total": 12, "pass": 12, "fail": 0 }, "results": [] }
  },
  "error": null
}
```

- `bundle` is present only for a bundle input (with `extracted: true`); it is omitted for a bare-manifest rebuild. The metadata fields under `bundle` are best-effort (read from the bundle's `metadata.json`) and omitted when unavailable.
- For bundle input containing config payloads, `configResolutions[]`, `configResolutionSummary`, and `restoreItems[]` at the top level of rebuild `data` are canonical. The nested `apply` result may mirror them. Config-free input omits all three fields, unless a restore entry failed; payload-bearing input keeps the arrays present as `[]` when empty.
- `restoreEntries` at the top level of rebuild `data` is the list that `plan` describes, with `selected`; the nested `apply` result mirrors it.
- `apply` carries the underlying `apply` command result; `verify` carries the underlying `verify` command result and is omitted on `--dry-run`.
- `restore` reflects the configured posture (`"enabled"` unless `--no-restore`), not whether restore executed — a `--dry-run` reports `"enabled"` while executing nothing.

**Note:** Verify failures are **data**, not a command error. A rebuild whose post-install verification reports drift (a missing app, a failed assertion, or version drift) still returns `success: true` and **exit 0**; the failures live in `data.verify.summary.fail`. Only infrastructure or input errors (e.g. `MANIFEST_PARSE_ERROR`, `CONFIRMATION_REQUIRED`) flip `success` to `false`.

A rebuild whose apply step fails, or whose verify step cannot run, returns that error, and its `data` keeps what the apply step did: `apply`, and the configuration arrays of the input. `verify` is then omitted, and `apply` is `null` when the apply step gave no result. The warnings of the apply step are in `data.apply.warnings`.

---

## Command: `import`

Imports an external package list into an Endstate manifest. The only supported source in v0 is `unigetui` — a [UniGetUI](https://github.com/marticliment/UniGetUI) `.ubundle` backup/bundle (JSON, `export_version: 3`). Winget-source packages become manifest apps; every other package (chocolatey, scoop, pip, ...) and every `incompatible_packages` entry is reported, never silently dropped. Import is a **pure transform**: no installs, no network access, deterministic (byte-identical) output. It imports the package list only — UniGetUI's own settings are not imported; config restore comes from Endstate's module catalog on a later `plan`/`apply`.

```powershell
endstate import --from unigetui --path "backup.ubundle" --json
endstate import --from unigetui --path "backup.ubundle" --pin --out ./machine.jsonc --json
```

### Flags

| Flag | Behavior |
|------|----------|
| `--from <source>` | Required. The source format. Only `unigetui` is supported; any other value returns `NOT_SUPPORTED` with remediation. An empty value returns `MANIFEST_VALIDATION_ERROR`. |
| `--path <file>` | Required. The input bundle file. An empty value returns `MANIFEST_VALIDATION_ERROR`; a missing path returns `MANIFEST_NOT_FOUND`; a file that is not valid JSON returns `MANIFEST_PARSE_ERROR`; a well-formed JSON file that is not a UniGetUI bundle (no `export_version` and no `packages`) returns `MANIFEST_VALIDATION_ERROR`. |
| `--out <path>` | Output manifest path. Defaults to `manifests/local/imported-unigetui.jsonc` (gitignored); outside a repo checkout the default lands next to the input bundle instead. The emitted JSONC must load through the manifest loader before it is written; a load failure returns `MANIFEST_VALIDATION_ERROR` and writes nothing. An existing file at the output path is replaced (the write is atomic: staged to a temp file, then renamed into place). A write failure returns `MANIFEST_WRITE_FAILED`. |
| `--pin` | Record a `version` on each imported app: the package's `InstallationOptions.Version` pin when present (authored intent), otherwise the observed `Version`. Off by default (no version written). |
| `--json` | Emit the standard envelope to stdout. |

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "import",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "source": "unigetui",
    "input": "C:\\Users\\me\\backup.ubundle",
    "output": "C:\\repo\\manifests\\local\\imported-unigetui.jsonc",
    "exportVersion": 3,
    "pinned": false,
    "counts": { "imported": 3, "skipped": 3, "incompatible": 1 },
    "imported": [
      { "id": "visualstudiocode", "ref": "Microsoft.VisualStudioCode", "displayName": "Microsoft Visual Studio Code" }
    ],
    "skipped": [
      { "id": "nodejs", "name": "Node.js", "manager": "Chocolatey", "reason": "unsupported package manager (Endstate installs via winget on Windows)" }
    ],
    "incompatible": [
      { "id": "Contoso.LocalOnlyApp", "name": "Contoso Local Only App", "version": "1.0.0", "source": "Local PC" }
    ]
  },
  "error": null
}
```

- `imported`, `skipped`, and `incompatible` together account for every entry in the bundle — nothing is silently dropped. `counts` is their length summary.
- `imported[].version` is present only under `--pin`. `warnings` carries the parser's version-mismatch note (a non-3 `export_version`) and any app-id collision de-duplication; it is omitted when empty.
- Additive in schema 1.x; no schema bump.

---

## Command: `verify`

Verifies the destination against the manifest. Pass the same `--choices` file and `--only` selection as apply. After a setup that restored nothing, pass `--no-restore`; after a partial restore, pass the same `--restore-filter`. Without them verify checks the whole profile.
A subset has the rows that `plan` has with the same `--only`, and no settings of other applications.

```powershell
endstate verify --manifest ./manifest.jsonc --json
```

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "verify",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "manifest": {
      "path": "C:\\manifests\\my-machine.jsonc",
      "name": "my-machine",
      "hash": "9f2c4e81a7b3d605"
    },
    "summary": {
      "total": 10,
      "pass": 9,
      "fail": 1
    },
    "results": [
      {
        "type": "app",
        "id": "vscode",
        "ref": "Microsoft.VisualStudioCode",
        "driver": "winget",
        "status": "pass"
      },
      {
        "type": "verify",
        "verifyType": "file-exists",
        "path": "~/.gitconfig",
        "status": "fail",
        "message": "File not found"
      }
    ],
    "runId": "20241220-143052",
    "stateFile": "C:\\endstate\\state\\verify-20241220-143052.json",
    "logFile": "C:\\endstate\\logs\\verify-20241220-143052.log",
    "eventsFile": "C:\\endstate\\logs\\verify-20241220-143052.events.jsonl"
  },
  "error": null
}
```

**Note:** `eventsFile` is only included when `--events jsonl` is enabled.

Every app `VerifyItem` includes its resolved `driver`; non-package verification items omit it. `packageModuleMap` may accompany `configModuleMap` using the same driver-aware and legacy shapes documented under `capture`.

`verify.data.warnings` may include the advisory `possible_duplicate` warning described under **Command Warnings**. Both verification results remain present, and the warning does not affect their statuses or summary counts.

Captured generation-aware configuration adds one `VerifyItem` per captured set with `type: "config"` and `id` equal to its `captureId`.
The item includes `name`, `status`, `message`, and `reason` when applicable; it omits package driver and version fields.
Verify resolves the current trusted catalog and target instance, verifies payload integrity, and compares the captured desired content against current targets.
For a declared Home Manager writer, it checks regular-file placements through
Home Manager symlink leaves. A target replaced by another file type reports
`config_drift`. Direct restore retains its stricter target policy.
It creates no restore snapshots, backups, journals, or target writes.
Copy checks compare exact file bytes; directory copies retain the restore overlay and exclusions.
Merge and append checks materialize against current target state, preserving unrelated current values.
An optional source absent from the capture does not require target absence.

| Configuration outcome | `status` | `reason` |
|---|---|---|
| All supported captured content matches | `pass` | Omitted |
| Checked target content differs | `fail` | `config_drift` |
| A target for captured content is absent | `fail` | `missing` |
| Captured payload is missing or altered | `fail` | `payload_integrity_failed` |
| A target cannot be read safely or changes during comparison | `fail` | `config_read_failed` |
| Disposable staging or validation fails | `fail` | `staging_validation_failed` |
| No checkable content exists, or an operation remains unsupported | `skipped` | `config_content_unchecked` |
| Compatibility or target selection prevents comparison | `skipped`, or `fail` for a planner failure | Existing planner reason |

A known failure takes precedence over unchecked operations; unchecked operations cannot produce a pass.
Configuration items contribute to the same result counts and final verify summary event as package and manifest checks.
Standalone verify preserves ambiguous target selection. Rebuild passes its existing configuration filter and explicit target selection to its fresh post-restore comparison.
These semantics are additive in schema `1.0`; legacy registry verification retains the scope described below.

On Windows, a `command-exists` check looks on the PATH of the engine and then on the PATH that the registry has now, first for the whole computer and then for the person. So it finds a program that came after the program that calls the engine started, such as one from the setup just before. `apply`, `rebuild` and `plan` look in the same way for Chocolatey, and for a program that carried settings name.

The `path` of a `file-exists` check can name a folder as the `target` of a restore entry does: `%NAME%` on Windows, and `$NAME`, `${NAME}` and `~/` on each system. It can have the wildcards of `manual.verifyPath`, and the result then names the first match. A capture copies a `file-exists` check for a settings file only when the save holds that file. A settings file is a path in the folders of a person that is no program, or a path that the module restores, captures or withholds.

A manifest verify entry may carry `fromModule`. Capture sets it on a `registry-value-equals` entry whose expected type and data come from the old PC. Such an entry holds only after the same run restored that value, so verify evaluates it only when the run restored it; `rebuild` passes its restore results to its verify step. Otherwise the result item has `status: "skipped"`, `reason: "not_restored"`, and a plain-language `message`, and `summary.skipped` counts it. A standalone `verify` restores nothing, so it skips every such entry. Additive in schema `1.0`.

While a row of `rebuild` waits with `first_start_needed`, the settings folder that the app makes at its first start is missing. A `file-exists` entry of this module for a folder in which the module restores files then has `status: "skipped"` and `reason: "first_start_needed"` instead of a failure. Any other missing path, such as the program, fails, and so does a folder that is there and does not open, or a link that leads nowhere. A later `verify` knows no such row, so it reports the missing folder as a failure.

```json
```

### Version drift on Windows

When a manifest app declares a `version` and the installed version reported by Winget or Chocolatey differs, `verify` reports that item as a **failure** with reason **`version_drift`**, distinct from a missing package. The result item carries the installed `version` and the declared `expected` version:

```json
{
  "type": "app",
  "id": "vscode",
  "ref": "Microsoft.VisualStudioCode",
  "driver": "winget",
  "status": "fail",
  "reason": "version_drift",
  "version": "1.92.0",
  "expected": "1.89.0",
  "message": "installed 1.92.0, want 1.89.0"
}
```

Drift is evaluated only for apps that declare a `version`; comparison is exact (whitespace-trimmed — older or newer both count as drift). When the backend exposes no installed version, no drift is flagged. Winget's `Unknown`, a bound such as `< 1.2` or `> 1.2`, and a version that its table cuts are no installed version. Nix, Homebrew and Flatpak cannot install an exact version, so another version there passes, also when the manifest has `version`. The result item still has the installed `version` when it is known, as it does for a program that the distribution provides. `seenVersion` never causes drift. `apply --repin --confirm` converges a drifted Winget or Chocolatey package (see the `apply` command).

For a program without a package that matches the uninstall list by fingerprint, `verify` reports the same `version_drift` failure when the installed version differs from the declared one. The row has `driver: "catalog"` and omits `ref`. It passes if the versions match or the manifest declares no version. If the manifest declares a version and the matching entries have no version or disagree without matching the pin, the row has `status: "skipped"`, `reason: "version_unknown"`, and `expected` set to the declared version. It omits `version` and counts toward `summary.skipped`. The item event reports `failed` for drift or `skipped` for an unknown version, with the same reason as the result. A person changes the version of such a program outside Endstate.

---

## Command: `scan`

Lists the installed apps, as a `capture` of everything would find them now. With a save, it also says
what changed since that save. It writes no save, and changes no app, setting or file. It starts no
request to the internet of its own, but Winget can contact its sources when it lists apps.
`commands.scan` advertises the command. Additive in schema 1.x.

```bash
endstate scan --json --events jsonl
endstate scan --manifest my-computer.zip --json --events jsonl
```

`--manifest` takes a save or a manifest. A file that cannot be read ends the command with the error
codes of `verify`, before a package manager starts. Changes do not change the exit code.

The command waits while another command uses the package managers. See
[One run of the package managers at a time](#one-run-of-the-package-managers-at-a-time). It sends
events when it waits, and on Windows [`installed-app` events](event-contract.md#installed-app-event)
for the programs of the uninstall list. They are no part of the answer. An installer that does not end does not stop it: see
[An installer that does not end](#an-installer-that-does-not-end).

### Response

```json
{
  "schemaVersion": "1.0",
  "command": "scan",
  "success": true,
  "data": {
    "apps": [
      {
        "source": "winget", "ref": "Example.Mixer", "name": "Example Mixer", "installed": false, "change": "gone",
        "saved": { "id": "example-mixer", "version": "1.0" }
      },
      {
        "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "maker": "Example Software",
        "version": "2.5.0", "icon": "data:image/png;base64,AAAA", "installed": true,
        "change": "moved", "direction": "newer",
        "saved": { "id": "example-notes", "version": "2.4.1", "held": true }
      },
      {
        "source": "by_hand", "ref": "example-render", "name": "Example Render", "installed": true,
        "change": "not_checked", "reason": "no_version", "saved": { "id": "example-render" }
      },
      {
        "source": "uninstall_list", "ref": "{20}", "name": "Example Studio", "group": "manual",
        "maker": "Example Software", "version": "20.0", "installed": true, "change": "new"
      }
    ],
    "changes": {
      "savedAt": "2031-05-04T09:00:00Z",
      "sameComputer": true,
      "counts": { "gone": 1, "new": 1, "moved": 1, "same": 0, "leftOut": 0, "notChecked": 1 }
    },
    "sources": [
      { "source": "winget", "status": "succeeded" },
      { "source": "msstore", "status": "succeeded" },
      { "source": "chocolatey", "status": "failed", "reason": "command_failed" },
      { "source": "uninstall_list", "status": "succeeded" }
    ],
    "restartDue": [
      { "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "since": "2031-05-04T15:00:03Z" }
    ]
  }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `apps[]` | array | Yes | One row for each app, sorted by name. Runtimes and Endstate itself have none. A package that a profile of Nix has twice, with two revisions, is one app |
| `apps[].source`, `apps[].ref` | string | Yes | Where the installed app came from, and its name there. `updates` uses the same pair. A gone app has the values of the save. The words are those of [`seenSource`](profile-contract.md). One more is `by_hand`: an app of the manifest without a package, for which the manifest says how a person installs it. Its `ref` is its ID, and the engine looks only for the path that proves the app |
| `apps[].name` | string | Yes | The name to show |
| `apps[].group` | string | No | `manual` when no package manager knows the app and a module saves its settings. The person updates it by hand. It is absent when Chocolatey has a package of the app too, also when nothing says that the uninstall entry belongs to this package, and when Chocolatey did not answer and the module names a package there: then nobody can say how the app is updated. |
| `apps[].description`, `apps[].descriptionBy` | string | No | What the app is, in one line, and whose words it has: `endstate` or `package`. Only with `--json`. See [What an app is](#what-an-app-is) |
| `apps[].kind` | string | No | `tool` for a tool, a library, a runtime or a driver: something that a person does not open as an app. See [What an app is](#what-an-app-is) |
| `apps[].maker` | string | No | Who makes the app. Absent when a screen cannot show it as it is, or when it is longer than 256 bytes. All makers of one answer have at most 1 MiB, counted in each row that shows one. Later rows then have none |
| `apps[].version` | string | No | The installed version. Absent when it is not known, and for a gone app |
| `apps[].icon` | string | No | A PNG of at most 128 pixels on each side, as a data address. All icons of one answer have at most 8 MiB, counted in each row that shows one, and the engine reads them for at most ten seconds after the package managers have answered. Later rows then have none. Only with `--json`. See [Where an icon comes from](#where-an-icon-comes-from) |
| `apps[].installed` | boolean | No | `true` when the engine found the app on this computer, and `false` for a gone one. Absent when the engine cannot say, which happens only with `not_checked`. The number of rows with `true` is the number of apps on this computer |
| `apps[].neededByEndstate` | boolean | No | `true` for App Installer, which has Winget, and for Chocolatey. Endstate works with them, so consumers MUST NOT offer to remove them or to install them again |
| `apps[].change` | string | With `--manifest` | See below |
| `apps[].direction` | string | No | Only for `moved`: `newer` or `older`. Absent when the two versions cannot be ordered |
| `apps[].reason` | string | No | Only for `not_checked` |
| `apps[].saved` | object | No | The app in the save: `id`, `version` when known, and `held` when the save asks for that version. It has `source` and `ref` when a setup would install the app from another place |
| `apps[].inNewestSave` | boolean | No | Only with `--manifest`, for `new`, `moved` and `gone`: whether the newest [kept save](#command-saves) already has this change. For `new` and `moved` it has the version of now, and for `gone` it no longer has the app. Absent when there is no kept save, or when the comparison with it gives no certain answer, such as for a `gone` app that the newest save can have under another key. A client uses it and compares no version texts |
| `changes` | object | With `--manifest` | Absent without a save |
| `changes.savedAt` | string | No | When the save was made, as an ISO 8601 time. Absent when the file has no `captured` with such a time, for example a manifest that a person wrote. Each `capture` writes it |
| `changes.sameComputer` | boolean | No | Whether the same user made the save on this computer. Absent when the save names no computer, such as one from an older version. The rows of installed apps then have the reason `older_save` |
| `changes.counts` | object | Yes | One number for each `change`. The sum is the number of rows |
| `sources[]` | array | Yes | How the reading of each source ended, in a fixed order |
| `sources[].source` | string | Yes | The words of `apps[].source`. One more is `distribution`, always with the status `not_checked`: the packages of a Linux whose package manager Endstate does not know, or cannot find. It then also has no `systemPackages` |
| `sources[].status` | string | Yes | See below |
| `sources[].reason` | string | No | Only for the status `failed` |
| `warnings[]` | array | No | What `sources[]` cannot say, as `code` and `message`: `winget_details_unavailable` and `inventory_union_skipped`, and on macOS `capture_app_unreadable` and `capture_cask_unreadable`. See [What failed](#what-failed-capture) |
| `systemPackages` | number | No | Linux: the packages of the distribution that a person chose and that are no app of Endstate. They have no row. Absent when they cannot be counted; it is never 0 for that reason |
| `restartDue[]` | array | No | The apps that `install-updates` updated since the computer last started and whose new version works only after a restart: `source`, `ref`, `name` when it is known, and `since`, when the update ended. Empty when no restart is due. Absent when the engine cannot read its own record; then nobody knows. It says nothing about a restart that Windows or another program wants |
| `restartDue[].reason` | string | No | `start_time_unknown`: the start time of the computer cannot be read, so the restart can have happened already |
| `interrupted` | object | No | An update that was cut off, because the computer or the run ended: `source`, `ref`, `name` when it is known, and `since`, when it started. Nobody saw how it ended, so the person checks the app and looks for updates again. Absent while its installer still runs, and from the start of the next update on. An uninstaller of `rollback --remove-apps` is no update and never comes here. A removal of another app in between keeps this update |

`change` is one of these:

- `gone`: in the save, and not on this computer. The source of the app was read completely, and no source that could also have it failed. On Windows, that other failure does not matter for an app with an entry in the uninstall list, when that list was read completely and no longer has the entry. This has a limit: a program that was replaced by its Store version while the Store does not answer is `gone`.
- `new`: on this computer, and not in the save. The save read the source of the app, and no source that could have known it under another name failed then. On Windows each source can have any app. So nothing is `new` against a save of `--exclude-store-apps`, unless the app has an entry in the uninstall list and the save read that list. On Linux the package catalogue says which sources can have an app.
- `moved`: another version than in the save.
- `same`: the version of the save. Also a second package of a program that the save has: another package manager knows it by the same uninstall entry. `saved` then names the app of the save.
- `left_out`: the person left the app out of the save. Only installed apps have this row.
- `not_checked`: no certain answer. The engine says `gone`, `new` and `moved` only when it knows them. `reason` says why it does not. Consumers MUST accept a reason that they do not know:
  - `source_failed`: a source that could have the app did not answer now, or the save did not read it. Or that source answered and could not read this one app, now or at the save. The source then has the status `succeeded`. So it is with an app that no save can hold because of its address (see `input_provenance_unavailable`); no answer of `scan` shows an address with a password or a token. So it is also with a package that has no name, with an entry of the uninstall list that can belong to a package without details, and with a saved app that could be one of them. A package manager that this computer no longer has counts as one that did not answer, because it can also be out of reach.
  - `other_computer`: the save is from another computer.
  - `older_save`: the save does not say which computer it is from, or how the app was found.
  - `no_version`: a version is not known. Also for an app that was found only by its program. Another terminal can miss that program, so the app is never `new` or `gone`. On macOS the source `other` is an app in a folder of apps, which every run finds, and it can be both.
  - `other_source`: the app now comes from another source, whose versions can differ. The save read both sources, and both answered now. So it is also when a module knows the app and only the uninstall list still has it.
  - `uncertain_match`: it is not certain which app of the save this is. An update can give an app another key in the uninstall list, and then more than one app can fit. While that list, or the entry of the saved app in it, could not be read, no app is taken for another one with its publisher and name. A reading that cannot place the new entry names both when it can. An app without a package manager then keeps the version of the save until the entry can be read again, also after a new save by hand. An installed app that has only the publisher and the name of one that the save left out has this row as well, and not `left_out`.
  - `other_system`: the save names no package for this system.

`sources[].status` is one of these:

- `succeeded`: the source answered.
- `not_available`: this computer does not have the source, or cannot find it: the package manager is not installed, Winget has no such source because it was removed or a policy forbids it, or Winget answers and no app is from the Store. That is no failure. Saved apps of this source are `not_checked`.
- `not_checked`: the engine left the source out by its own rule. That is so for `distribution`, and for `uninstall_list` when Winget did not answer or was not asked. When only its details are missing, the list has the status `succeeded`.
- `failed`: the source gave no usable answer, or only a part of its list. `reason` says why. The apps of that part and of the other sources are still there, and no app counts as gone because the other part lacks it.

`sources[].reason` is one of these. They mean the same as in [`updates`](#command-updates), which has more of them:

- `unreadable`: the list is damaged, too long, or has another form. For `uninstall_list`, Windows did not let the engine open a part of it.
- `timed_out`: no answer in two minutes. Each source has its own time.
- `stopped`: another command, such as `capture` or `apply`, wanted the package managers. `scan` then ends its own package manager, asks no further question and answers with what it has. Winget also has this reason when its list came and only the details are missing. On Linux, the discovery of installed apps goes to its end first.
- `needs_answer`: Winget wants the person to accept the agreements of this source first. `scan` accepts nothing for the person.
- `unreachable`: Winget did not search a source for each app. It then leaves out the apps whose search failed. A list that Winget makes without internet from its stored data is complete, and no failure.
- `empty_list`: Winget, the Store together with Winget, Chocolatey or the package manager of the distribution gave a list without any app. That also happens when it cannot open its data, so the engine does not take it for a computer without apps. Chocolatey always lists itself. The engine asks Winget and the Store a second time first, and the others once.
- `command_failed`: any other failure.

The packages of Snap are not read, so Snap has no entry.

Consumers MUST NOT say that nothing changed while a source has the status `failed` or while
`counts.notChecked` is not 0. Consumers MUST accept an unknown `change`, `reason`, `status` and
`source`.

---

## Command: `updates`

Lists the installed apps for which a package manager offers an update now. It installs and
changes nothing, and it does not update a package manager. It never asks for a password, for
administrator rights or for an answer. `commands.updates` advertises the command. Additive in
schema 1.x.

Only a person starts it, because it asks the servers of the package managers. No other command
looks for updates.

```bash
endstate updates --json --events jsonl
```

It waits while another command uses the package managers, and it ends early when another command
wants them. See [One run of the package managers at a time](#one-run-of-the-package-managers-at-a-time).
The answer is then complete for the package managers that had answered. With `--events jsonl`,
the updates of each package manager come at once, in an [`updates` event](event-contract.md#updates-event).

### Response

```json
{
  "schemaVersion": "1.0",
  "command": "updates",
  "success": true,
  "data": {
    "checkedAt": "2026-12-20T14:30:52Z",
    "count": 1,
    "updates": [
      { "source": "winget", "ref": "Example.Chat", "name": "Example Chat", "version": "7.1", "reason": "new_version_unknown" },
      { "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "version": "2.5.0", "available": "2.6.0", "listed": { "id": "ARP\\User\\X64\\ExampleNotes", "version": "2.5.0.1234" } },
      { "source": "chocolatey", "ref": "example-tool", "version": "1.4.0", "available": "1.5.0", "held": true }
    ],
    "notChecked": [
      { "source": "winget", "ref": "Example.Paint", "name": "Example Paint", "reason": "no_version" }
    ],
    "sources": [
      { "source": "winget", "status": "succeeded" },
      { "source": "msstore", "status": "not_checked" },
      { "source": "chocolatey", "status": "succeeded" }
    ]
  }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `checkedAt` | string | Yes | Time of the answer, ISO 8601 in UTC |
| `count` | number | Yes | The updates that are neither held nor marked with `neededByEndstate` or a `reason`, among those that the sources named. When a source has the status `failed`, there can be more: a `count` of 0 then does not mean "no updates" |
| `updates[]` | array | Yes | One row for each app with an update. `source` and `ref` together are unique |
| `updates[].source` | string | Yes | The package manager, as `driver` in other commands |
| `updates[].ref` | string | Yes | The package reference, as `capture` writes it. A Homebrew Cask is `cask:<token>`, or `cask:<user>/<tap>/<token>` when it is from another tap |
| `updates[].name` | string | No | The name to show for an app that has no row in `scan`. Winget and Flatpak say it. Chocolatey and Homebrew do not, so the name is absent, except for a cask that has [a name in Endstate](#the-name-of-a-homebrew-cask) and for a package of another Homebrew tap, which has the last part of its reference |
| `updates[].version` | string | Yes | The installed version |
| `updates[].available` | string | No | The offered version. Absent when the package manager does not name it, or names the installed one |
| `updates[].held` | boolean | No | `true` when the person told the package manager to keep the app: a pin, or a Flatpak mask |
| `updates[].reason` | string | No | Only when nobody can start the update. `new_version_unknown`: the package manager does not say for certain which version it would install, so `available` is absent. Consumers MUST NOT offer this update, and MUST name the app beside an offer to update everything. Never for Flatpak, which takes the newest version |
| `updates[].neededByEndstate` | boolean | No | `true` for App Installer, which has Winget, and for Chocolatey, as in `scan`. Consumers MUST NOT offer these updates, because Endstate works with these two. Endstate itself has no row |
| `updates[].listed` | object | No | Only for Winget: the entry of the app in the uninstall list of Windows, when Winget names it and it exists |
| `updates[].listed.id` | string | Yes | `ARP\User\...` for an app of the user, `ARP\Machine\...` for one of the computer |
| `updates[].listed.version` | string | Yes | The version in that list. It can be written in another way than `version`, and can be empty |
| `notChecked[]` | array | Yes | Installed apps without a certain answer, as `source`, `ref`, `reason` and, as in `updates[]`, `name` |
| `sources[]` | array | Yes | The answer of each source, in a fixed order |
| `sources[].source` | string | Yes | `winget`, `msstore`, `chocolatey`, `flatpak`, `dnf`, `apt`, `zypper`, `pacman`, `brew`, `nix` or `nix_user`. `distribution` stands for the package manager of a Linux that Endstate does not know |
| `sources[].status` | string | Yes | See below |
| `sources[].reason` | string | No | Only with the status `failed` |
| `sources[].remotes` | array of strings | No | The Flatpak remotes that gave no answer. Their apps are in `notChecked` with `remote_failed`. The rows of the other remotes are still there |

Consumers MUST NOT say that an app is up to date because it has no row. They read `notChecked` and
`sources` first. Consumers MUST accept an unknown `status` and `reason`.

`notChecked[].reason` is one of these:

- `not_offered`: no source has the package. This is so for a Flatpak app whose remote is switched off, or that came from a file.
- `no_version`: the installed version is not known, so nobody can say whether the offered one is newer.
- `updates_itself`: Homebrew leaves the update to the app.
- `list_not_refreshed`: the person set `HOMEBREW_NO_AUTO_UPDATE`, and the package is from another tap than Homebrew's own. Its list is as old as the last `brew update` of the person, and names no update. Additive in schema 1.x.
- `remote_failed`: the Flatpak remote of the app gave no answer, and the source has the status `failed`.

`sources[].status` is one of these:

- `succeeded`: the package manager answered.
- `failed`: it gave no usable answer, or only a part of one. `reason` says why. The rows of the source in `updates` and `notChecked` are certain, and other apps can lack a row. For Flatpak, `remotes` names what is missing. For Winget, it is the apps that a pin holds, or an app whose ID Winget cut.
- `not_available`: the package manager is not installed.
- `not_checked`: nobody asked. This is so for the Microsoft Store, the distribution and the person's own Nix profile. It is no failure. App Installer does not belong here: it is an app of `winget`, in `scan` and in `updates`, also when the Store lists it too.
- `with_endstate`: the apps that Endstate installed with Nix. A new release of Endstate brings their updates.

`sources[].reason` is one of these:

- `timed_out`: no answer in two minutes.
- `stopped`: another command wanted the package managers before this one had answered.
- `unreachable`: a source of the package manager does not answer, for example without internet.
- `unreadable`: the list is damaged or incomplete, or has another form. Also when Winget found no installed app at all, twice: it could not read them then.
- `needs_administrator`: the package manager wants administrator rights.
- `needs_answer`: the package manager wants an answer of the person first, such as an agreement.
- `command_failed`: any other failure. Flatpak gives this also without internet.

The package managers answer side by side, and one that fails does not hide the others. The command
succeeds even when all of them fail.

Endstate itself and the runtimes that Winget installs have no row. Like `capture`, the answer names
no Homebrew formula that was installed only because another one needs it.

What a package manager knows limits the answer:

- Homebrew fetches its own package list when that is some minutes old. About once a day it also updates itself and the lists of other taps, as it does for `brew outdated` in a terminal. `HOMEBREW_NO_AUTO_UPDATE` switches the second part off, see `list_not_refreshed`. Without internet it compares with the lists that it has.
- Flatpak reads the offered version from the AppStream data on the computer, which can be old or absent. Some versions of Flatpak refresh that data when Endstate asks for updates, and older ones do not. The update itself comes from the remote.
- Winget keeps a copy of its list for some minutes, and answers from it also without internet.
- A pin of Winget can let in only a part of the newer versions. `available` is then the newest one that the pin lets in. It is absent when Winget does not say it for certain.
- Winget before 1.28 has only its table. The rows then have no `listed`, and the source fails with `unreadable` when the table shortens a `ref`, because nobody can say then which app it is.

---

## Command: `install-updates`

Installs the updates that a person saw, one app after the other: with Winget and Chocolatey on Windows,
and with Flatpak on Linux. An app gets the version that the file names, or no update. `capabilities`
names the command. Additive in schema 1.x.

```bash
endstate install-updates --from <file> [--only <source:ref[,...]>] [--dry-run] [--stop-file <file>] [--json] [--events jsonl]
```

| Option | Meaning |
|--------|---------|
| `--from` | A file with the updates that the person saw: `{"updates":[...]}` with the rows of [`updates`](#command-updates) as they are, or a whole answer of `updates`. Other fields are ignored. UTF-8, or UTF-16 as Windows PowerShell writes it. Required |
| `--only` | Only these apps of the file |
| `--dry-run` | Says what a run would do, and changes nothing |
| `--stop-file` | A path. When the file exists, no further app starts. The client creates it to stop the run. An existing file stops the run before its first app |

**A run** waits for [the package managers](#one-run-of-the-package-managers-at-a-time). Directly before
each app it looks again whether the app is open and which version is there, so a row can differ from the
dry run. It then waits as long as the installer takes. A failure, or a permission that nobody gave, ends
the update of that app alone. Nothing starts after a stop, and the app at work goes on to its end.

**A closed output is a stop.** When the run cannot write an event, because the client has closed its end
of the pipe, it finishes its app and starts no other one. Without `--events jsonl` nobody can notice this.

**The other commands go on without a reader.** A closed output ends none of them. `apply`, `rebuild` and
`restore` look once more directly before their first change. When nobody reads the events any more, for
example because the client was closed while the run waited for another one, the run fails with
`INTERNAL_ERROR` and has changed nothing. After its first change a run goes on to its end, and
[its history](#command-generations) names everything that it installed. `rollback --confirm` looks in the
same way, but only when it waited, directly after the wait: a rollback that did not wait sends no events before its first uninstaller.

**The save gets the new versions.** After its last app, a run reads the installed apps once and writes the
versions of now into the saves that Endstate keeps: into `newest` and into the one of `compareWith`. That
holds for every app that the save has and that was read, also for one that updated itself. The run adds no
app to the save, removes none and saves no setting. An app that waits for an answer of the person keeps its
recorded version, except when the run updated it, and an app on a held version always keeps it.

The dry run contacts no source of packages, opens no window and does not wait for the lock of the
package managers. It reads the file, the newest save that the engine keeps, the uninstall list of
Windows, the records of Chocolatey, the local lists of Flatpak and Homebrew and the list of running programs.

### Response

```json
{
  "schemaVersion": "1.0",
  "command": "install-updates",
  "success": true,
  "data": {
    "dryRun": true,
    "stopped": false,
    "permission": {
      "asks": [
        { "number": 1, "certain": false, "apps": [{ "source": "winget", "ref": "Example.Mixer" }] }
      ]
    },
    "summary": { "total": 2, "toUpdate": 1, "updated": 0, "present": 0, "skipped": 1, "failed": 0, "notStarted": 0 },
    "apps": [
      { "source": "winget", "ref": "Example.Mixer", "name": "Example Mixer", "version": "1.0.4", "available": "1.1.0", "status": "to_update", "permission": "needed", "ask": 1, "canRetry": false },
      { "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "version": "2.5.0", "available": "2.6.0", "status": "skipped", "reason": "app_open", "message": "Example Notes is open. Close it, then try again.", "permission": "not_needed", "open": true, "canRetry": true }
    ],
    "save": { "status": "no_save" }
  }
}
```

A run with a save ends with, for example:

```json
{
  "apps": [
    { "source": "winget", "ref": "Example.Mixer", "name": "Example Mixer", "version": "1.0.4", "available": "1.1.0", "installedVersion": "1.1.0", "status": "updated", "permission": "needed", "ask": 1, "canRetry": false, "inSave": true }
  ],
  "alsoChanged": [{ "source": "chocolatey", "ref": "example-library", "name": "example-library", "from": "3.0", "to": "3.1" }],
  "save": { "status": "saved", "id": "20310508-190000-update-0123abcd" }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `dryRun` | boolean | Yes | |
| `stopped` | boolean | Yes | The run ended early, because of `--stop-file` or a closed output. `false` in a dry run |
| `permission.asks[]` | array | Yes | The windows in which the system would ask for permission, in their order. The number is no upper limit: an installer of Winget can start an uninstaller and other packages, and each of them can ask again. Empty when nothing asks |
| `permission.asks[].number` | number | Yes | From 1 |
| `permission.asks[].certain` | boolean | Yes | `false`: the window can also stay away. `true` only for Chocolatey, whose window Endstate opens itself |
| `permission.asks[].apps[]` | array | Yes | `source` and `ref` of each app that the window covers |
| `permission.asks[].answer` | string | In a run | `given`, `refused`, `not_asked` or `unknown`. `refused` says that no permission was given: Windows also closes its window by itself. Endstate sees only the window that it opens for Chocolatey, so for Winget the answer is often `unknown` |
| `summary` | object | Yes | `total`, and `toUpdate`, `updated`, `present`, `skipped`, `failed` and `notStarted`, which add up to `total` |
| `apps[]` | array | Yes | One row for each app of the file and `--only`, in the order of a run: `permission` `needed`, then `unknown`, then `not_needed`, each in the order of the file, and the package `chocolatey` last of all |
| `apps[].source`, `ref`, `version`, `available` | string | As in the file | |
| `apps[].name` | string | No | From the file, else from the local lists or the save |
| `apps[].newest` | boolean | No | `true` for Flatpak: a run takes the newest version of the source, which can be newer than `available` |
| `apps[].installedVersion` | string | No | The version that the engine saw last. Absent in a dry run, and when nobody could look |
| `apps[].status` | string | Yes | See below |
| `apps[].reason` | string | No | A stable word, see below |
| `apps[].message` | string | No | A text for the person. It never holds text of a package manager, and names no version that the engine did not see. On Windows and for a Homebrew cask, a `to_update` row without `open` always has one: Endstate cannot tell whether the app is open, and the update can close an open app. In a run, the event `updating` of the app has this text |
| `apps[].permission` | string | Yes | Whether the system asks: `needed` for a Chocolatey package, for a Homebrew cask that certainly needs an administrator and for a Winget app of the computer, `not_needed` for a Winget app of the user, for a Homebrew package without such a step, for Flatpak and for everything when Endstate has the rights already, and `unknown` for a Winget app without an entry in the uninstall list. `unknown` also for a Homebrew cask that only ends a service, and for a Homebrew package when the engine could not read what is installed |
| `apps[].ask` | number | No | The number of the window that covers the app |
| `apps[].open` | boolean | No | Whether the app is open now. Absent when the engine does not know its program. It is also absent when it knows only the program of the uninstall icon, which is closed, and another program in the same folder runs: the icon can be of one that only starts the app. The same holds when Endstate cannot compare the folder of the icon. `false` can be wrong when the app runs from another folder than its icon. For a Homebrew cask it is `true` when macOS names the app among the open ones, or its main program runs, and `false` when nothing of it runs except a login helper, a widget or a service. It is absent when another part runs, when macOS gives no answer, for a cask whose app nobody knows and for one with an installer of its own |
| `apps[].rebootRequired` | boolean | No | `true`: the new version works after a restart of the computer. Until then `installedVersion` can still be the old one, and the save has that one |
| `apps[].newVersionPresent` | boolean | No | `true`: the row is not `updated`, and a new version is there now all the same, whatever the `reason` is. Either the installed version changed during the update, also to another one than `available`, or it is `available` already. For example, the installer reported an error after its work. Absent otherwise, also when nobody could look |
| `apps[].checkApp` | boolean | No | `true`: the package manager had begun to change the app, and did not end well. The app can be missing or not whole. It can stand beside `newVersionPresent`. A client tells the person to check that it opens, whatever words it has for the `reason` |
| `apps[].canRetry` | boolean | Yes | `true`: the same command can work for this app later |
| `apps[].inSave` | boolean | No | Whether the newest save has this app with its `installedVersion`. `false` also for an app that the person left out, and for one whose source gave no answer after the run. Absent in a dry run, without a save, without an `installedVersion`, and when the save cannot be read |
| `alsoChanged[]` | array | After a run with a save | Each other app whose recorded version the run brought up to date: `source`, `ref`, `name`, `from` and `to`. `from` is the version in `compareWith`, or in the newest save when only that one has the app. `from` is absent when no save knew the version. An app that waits for an answer is not here. `scan` shows it |
| `save.status` | string | After a run, and in a dry run without a save | `saved`, `nothing_to_save` when each version was there already, `no_save` when the engine keeps no save of this computer, or `failed`. With `no_save`, nobody knows which apps the person holds on a version |
| `save.id` | string | With `saved` | The new save in the history of [`saves list`](#saves-list) |
| `save.reason` | string | With `failed` | `write_failed`, `lock_unavailable`, `saves_damaged`, `saves_newer` when a newer engine wrote the list of saves, or `computer_unknown` when the ID of this computer is lost or another one than in the save. The apps are updated all the same, and the save is as it was |

| `status` | `reason` | When |
|----------|----------|------|
| `to_update` | | Dry run: a run would update the app |
| `updated` | | The package manager ended well, and the engine saw the app with another version or build afterwards |
| `present` | `already_current` | The offered version is installed already. For Winget only in a run |
| `skipped` | `held_in_save` | The newest save names a `version` for the app |
| | `held_by_package_manager` | `held` in the file |
| | `new_version_unknown` | The file names no offered version, so nobody can say what the update would install. Never for Flatpak |
| | `app_open` | The app is open. On Windows, and for a Homebrew cask. For a cask the run looks again after the download, and without an answer the row is `failed` with `update_failed` |
| | `cancelled_by_user` | A permission was asked for and not given: the person said no or closed the window, or the system closed it. The engine cannot tell these apart, so a client never writes that the person said no. Only for the window that Endstate opens for Chocolatey, for the [password window](#password-window-on-a-mac) on a Mac, and when Winget itself asked and started no installer |
| | `closed_or_not_allowed` | A Winget app with `permission` `needed` or `unknown`: its installer was closed, or permission was not given. Its installer ends with the same code for both |
| | `installer_closed` | The installer was closed or stopped, after it had its permission or without needing one |
| | `version_changed` | The installed version is neither the old nor the offered one. Look for updates again. Never for Flatpak, and for Winget only in a run |
| | `not_installed` | The app is gone. For Winget only in a run |
| | `endstate_itself`, `package_manager_itself` | Endstate updates itself, and the Microsoft Store updates App Installer, which brings Winget |
| | `not_supported` | The source cannot update apps through Endstate on this system |
| `failed` | `not_available` | The package manager is not there |
| | `reboot_required` | The computer must restart first, also in a dry run: the last update of this app still waits for a restart (`restartDue` of `scan`), or Winget asks for one. Nothing was installed |
| | `not_offered` | The source no longer has the offered version |
| | `unreachable` | No answer of the source, for example without internet |
| | `needs_administrator` | The account may not do this. For a Homebrew cask that certainly needs the password of the Mac, for an installer package, a step that runs as an administrator, a file to delete, or a part that the account may not replace: nobody can type it in this run, so the update does not start, or the right one did not come. `canRetry` is true when a window can ask again |
| | `needs_app_permission` | macOS: Endstate may not change other apps. The person allows it in System Settings, Privacy & Security, App Management. Additive in schema 1.x |
| | `blocked_by_policy` | A rule of the organisation forbids it |
| | `disk_full` | |
| | `installer_busy` | Windows was busy with another installation |
| | `version_unchanged` | The package manager ended well, and the app still has its old version. Without `installedVersion`, nobody could read the version afterwards |
| | `update_by_hand` | The package manager cannot remove the old version by itself. A new try ends in the same way. Also for a Homebrew cask with a step that the engine does not know, without a note of Homebrew about what is installed, or where Homebrew could change the app before the password window comes: nothing starts |
| | `version_not_read` | Endstate could not read which version is installed, so it started nothing |
| | `update_failed` | Any other failure |
| `not_started` | `stopped` | The run was stopped before this app |

A `failed` row can have the offered version or another new one as its `installedVersion`: the installer reported an error and
did its work all the same. Then `newVersionPresent` is `true`, `message` says so, and `canRetry` is `false`.

**For a Winget app the dry run says nothing about the installed version.** Winget has no local list, and
the uninstall list can write another version or key for the same app.

Consumers MUST accept an unknown `status` and `reason`.

### Errors

The command exits with 0 when the run came to its end, also with failed apps or after a stop. It exits
with 1, and has started nothing, when it could not begin:

| Code | When |
|------|------|
| `PLAN_NOT_FOUND` | The file does not exist |
| `PLAN_PARSE_ERROR` | The file has no usable rows, or one app twice, or a `ref` or offered version that no package manager writes: a quote, a dash in front, for Chocolatey also a slash in front, or a space, which only a version of Winget can have. For Chocolatey also the name `all` and one with a `;`, which stand for several packages |
| `MANIFEST_VALIDATION_ERROR` | An unknown option, no `--from`, or an app in `--only` that the file does not name |
| `MANIFEST_PARSE_ERROR` | The list of saves is damaged, or missing beside its files. A new save by hand starts a new list |
| `SCHEMA_INCOMPATIBLE` | A newer engine wrote the list of saves |
| `INSTALLER_RUNNING` | An earlier installer does not end, see [above](#an-installer-that-does-not-end) |

## Command: `saves`

Endstate keeps its own copies of the last saves of this computer. Nobody else
writes them, so a save stays when the person changes or deletes their file. The commands change these
copies only. They change no app, no setting and no file of the person.

```
endstate saves keep --from <file> [--locked <file>] [--json] [--events jsonl]
endstate saves list [--json]
endstate saves refresh [--local-only] [--by-hand] [--json] [--events jsonl]
endstate saves undo --id <id> [--to <id>] [--dry-run] [--json] [--events jsonl]
```

The copies are in the folder `saves` in `%LOCALAPPDATA%\Endstate`, or in `~/.local/share/endstate` on
Linux and macOS. No setting and no variable moves it, and only the user can read it.

- `keep`, `refresh` and `undo` wait for [the package managers](#one-run-of-the-package-managers-at-a-time),
  so that no two runs write the saves at once. Only `refresh` starts package managers, as `scan` does. When
  the file of the lock cannot be used, they write nothing. `list` and `undo --dry-run` do not wait.
- With `--events jsonl`, a command sends `phase` with `saves` and `waiting`, and only when it waits.

### `saves keep`

Takes a file that `capture` wrote on this computer into the kept saves, after the person saved it. All
that it needs is in the file. So a client can capture first to show what it found, and call this long after
that. Of the computer it only reads the uninstall list of Windows, to remember which entries are no app of
the save. The time of the save is that of the capture. A change that
came later stays open. An app that comes from the save before brings its name in `missingSettings` along,
when the file has this list. It refuses a file that holds an address with a password or a token, because no kept
save may have one. It also refuses a file that `restore` and `apply` would refuse as a whole, because
such a save brings nothing back; `message` gives the reason.

When the person took a password, `--locked` names their [locked copy](#command-lock-and-unlock), and `--from` the ordinary
file that it was made of. The history then gives the locked copy as the place of the file. The command does
not open it. A file that is not locked fails with `MANIFEST_VALIDATION_ERROR`. Additive in schema 1.x.

```json
{
  "kept": {
    "status": "saved",
    "id": "20310508-190000-by-hand-0123abcd",
    "newest": true,
    "notChecked": {
      "sources": [{ "source": "chocolatey" }],
      "apps": [{ "source": "chocolatey", "ref": "example-tool", "name": "Example Tool", "version": "1.4.0" }],
      "settings": [{ "module": "apps.example-tool", "name": "Example Tool", "savedIn": "20310501-182000-by-hand-89ab4567" }]
    }
  }
}
```

| Field | Meaning |
|-------|---------|
| `status` | `saved`. A file that could not be kept is an error. When the engine already kept this file and its copy is lost or damaged, it makes the copy again. What the file could not read comes from the nearest earlier save that can be read |
| `id` | The save in the history. The same file twice gives the same one |
| `newest` | `false` when the person already kept a file that was made later. This one is then only in the history. A kept save with a time in the future comes from a wrong clock and does not count as later. It is also `false` when the engine only made the copy of an earlier save again |
| `notChecked` | Only when the capture could not read something |
| `notSaved[]` | Only when an app waits in this save: a row as in `history[]`, with `reason`. See [An app that waits](#an-app-that-waits) |
| `startedOver` | `true` when the list of saves was damaged, or missing beside its files. The old list and the files are now in a folder beside. None was deleted |

| Field of `notChecked` | Meaning |
|-----------------------|---------|
| `sources[]` | Each source that did not answer. A source of which no save has an app is named only on Windows. A source that this system cannot have is not among them, such as Flatpak on Windows |
| `apps[]` | The apps of these sources, those that only another system can have, those of `unreadApps` in the file, and on Windows a row without a package, which only the person can check. They come from the save before and are in the new one. An app of `notSaved[]` is not among them |
| `notKept[]` | The entries that the file has and the new save does not. Each one is, surely or probably, an app of `apps[]` or one that the person left out before, under the name that the uninstall list gives it. Also an app of the save before whose address holds a password or a token: `ref` is empty then |
| `settings[]` | The settings that an earlier save had and this one could not read, or only in part. `savedIn` is the kept save that has them. It is absent when none has them any more |

A package among the apps of the file takes in the entry of the uninstall list that the person left out
before, when the file has the key and the publisher of that entry for the package. The new save has the
package and no longer leaves the entry out, also while its package manager gives no answer or the uninstall
list was not read whole. While the file has no key for the package, nothing says that the package has that
entry, and the entry stays in `leftOut`.

Two programs can use one key, so a key with another publisher is another entry. When a program gets another
key or publisher, and its package manager gives no answer or the uninstall list is not read whole, a save by
hand can have the program under two entries: both among its apps, or one of them in `leftOut`. The answer
does not say that they can be one program. The next save by hand for which every source answers takes its
apps and `leftOut` from its file.

#### An app that waits

A person can leave out an entry of the uninstall list while the source of a saved package gives no
answer. Only that source knows which package has an entry. Endstate then cannot say whether the person
left out the saved app or another program. This holds in two cases:

- The entry is the one that the save has for the app. A look can have followed the app to that entry while
  its source was silent.
- The key that the save has for the app is in no entry any more, and the left-out entry is the only one
  with the publisher and the name of the app, without the version.

The app then waits. It is in neither list of the kept save:

- not in `apps`, because the save would then hold an app that the person may have left out;
- not in `leftOut` and in no `also`, because nobody took it out. `leftOut` has the entry alone.

The save keeps the app whole in [`waitingApps`](profile-contract.md#apps-that-wait), with the entry that it
can be, its hold and its place in the save. The save that has its settings keeps their files for as long as
the app waits, and `notChecked.settings` names them with `savedIn`. `notChecked.apps` does not name the app.

`notSaved[]` of the answer and `changes[]` of `history[]` name the app with `change` and `reason`
`may_be_left_out`. `source`, `ref`, `name` and `from` are the app of the save before. `key`, `publisher`
and `title` are the entry that the person left out. `to` is the version of that entry. It is absent when
the entry has none, or the same one as `from`. A field of the row is empty when its text holds a login. An
app whose address in the save holds a login does not wait: `notChecked.notKept` names it without that
address.

`left_out` is the choice of the person and nothing else. `may_be_left_out` is a doubt of Endstate. A
client shows such a row with the name of the app, says that it is not in this save and waits, that it can be
the program of `title` and `publisher` which the person left out, and that it comes back by itself or with
the next save by hand. It does not show the row as a choice of the person, and it counts the app with the
apps that wait.

What happens next decides. The source of the app is the one that did not answer:

| What happens | What the save gets |
|--------------|--------------------|
| Its source answers while the left-out entry is installed, and names another package for that entry. The app is installed too | The app is in the save again, with the ID and the hold that it had. An update of the save adds it. A look saves it as `new`, or names it in `notSaved[]` when it may not save. A save that a look makes has no settings of it: the earlier save by hand still has them, and the next save by hand names it or reads them again |
| Its source answers, and its package has the left-out entry | It is that program: the key proves it. A look changes nothing and does not name it. An update puts the package into the left-out entry, without a warning, and it no longer waits. `--only` with the package takes it back |
| Its source answers after the left-out entry is gone or has another key | Nobody can say any more which package had the entry. The app waits on. An update asks with `uncertain_match_left_out`, and a look names it with `may_be_left_out`, until the person names the package or makes a new save by hand |
| Its source stays silent | It waits on. An update adds no app while a source is silent, so its file has no word of the app. A look names an entry with the key of the app as `needs_full_look`, or as `may_be_left_out` when the left-out entry is gone, and saves nothing. A new file by hand that has that entry among its apps brings the app back, as an app that was not checked. When `leftOut` has another package with the key of that entry, the file says nothing of the app, and it waits on. Another entry with the publisher and the name of the app brings nothing back while the left-out entry stays left out |
| The app is not installed any more | It waits on while the entry is left out, as an app of a save that is not installed stays in it. A save by hand whose file no longer leaves out the entry, made while the source of the app answers, does not have it |
| The person leaves out the package itself, in an entry of its own | It is in `leftOut`, and no longer waits |
| The person left out the package itself in their save by hand before, and its source gives no answer now | It is in `leftOut`, as every app that the person left out is while its source is silent, and no longer waits |
| Its source stays silent, the left-out entry has another key now, and a new file by hand leaves out that one | It waits on, with the entry of now: that one has the publisher and the name of the app under another key, and two apps can have become it |
| A file by hand has the package among its apps, read by its own source | It is in the save with the row of that file, as every app of a file is, and no longer waits |
| The file by hand no longer leaves out the entry | The app no longer waits. It is in the save when the file has it or its source gave no answer. When its source answered and the file does not have it, it is not installed, and the save does not have it. A file that has the entry among its apps while that source is silent gives the save both rows, although they can be one program: nobody took the app out, and nobody can say that it is gone. The save has both until a save reads that source |
| The file by hand has no word of the app | It waits on while the entry is left out: an update adds no app that can be a left-out entry, so such a file does not say that the app is gone |

Each save by hand names an app that waits on in `notSaved[]`, and each look leaves it alone. A look that
saves the app names it as `new`. A save by hand names no app that its file has among its apps.

A file can name the app in the entry that it can be: a file that a person edited, or one of another engine.
No command of this engine writes such a name. `saves keep` reads a name of the app in that entry as a
likeness and not as a choice, unless the name has `by` `person`. The entry stays as the save before had it,
the app waits on, and `notSaved[]` names it. A name with `by` `person` is the choice of the person: the app
is in `leftOut` and no longer waits. A name of the app that has the key of the entry is no likeness either:
a source read that the package has that entry, so the app is the program that the person left out, and it
is in `leftOut` with the entry.

A save that has such an app has `version` 3, which an engine before this one refuses. See
[Apps that wait](profile-contract.md#apps-that-wait). `plan`, `apply`, `rebuild`, `restore` and `verify`
leave a waiting app alone, and one warning `apps_wait` names them in its message.

This ends where two packages of one source have the same publisher and the same name without the version,
and the entry of the saved one is gone:

- A look that does not ask that source gives the saved package the entry and the version of the other one.
  The save keeps the name of the first package, and no later look changes it. An update, or a new save by
  hand, has the right package again.
- When the person leaves out the other package in an update, the saved one leaves the save with it, and
  `excluded_same_app_left_out` names it. When it is installed again, it stays out until the person names it
  with `--only` or makes a new save by hand that has it.

| Code | When |
|------|------|
| `MANIFEST_NOT_FOUND` | The file does not exist |
| `MANIFEST_PARSE_ERROR` | The file is damaged or is no save |
| `MANIFEST_VALIDATION_ERROR` | No `--from`. A file of another computer, or of this one before it got a new ID. A file with `--share`, `--portable` or `--sanitize`, or of an older engine: it does not say on which computer it was made. A file that a restore would refuse as a whole |

### `saves list`

| Field | Meaning |
|-------|---------|
| `newest` | `id`, `file` and `madeAt` of the save that holds everything. Absent without a save |
| `compareWith` | `file` and `answeredAt`: the last state that the person made or answered. The file for `scan --manifest`. Absent without a save |
| `unanswered[]` | The changes that are in `newest` and not in `compareWith` |
| `lastLook` | The last answer of `saves refresh`, without `save`. Absent before the first one, and after `switched_off` and `no_save` it stays the one before |
| `settings` | `by_hand`: only a save by hand has new settings. A later engine can have another word |
| `history[]` | The saves, the newest first, at most 50 |

| Field of `history[]` | Meaning |
|----------------------|---------|
| `id`, `madeAt`, `apps` | A stable name, the time in UTC, and the number of apps |
| `kind` | `by_hand`, `update` from `install-updates`, `answer` from `saves refresh --by-hand`, or `automatic` from `saves refresh` |
| `basedOn` | The save before this one. Absent for the first one |
| `changes[]`, `answers[]` | What this save changed, and what the person accepted with it. `changes[]` of a `by_hand` has the moves by likeness and the apps that [wait](#an-app-that-waits) in it, and it is empty for an `answer` to changes that were saved already. `answers[]` is only there for `answer` |
| `notChecked` | As in `saves keep` |
| `current` | `true` for the save in `newest` |
| `canUndo` | `true` when `saves undo` takes it back without `--to` |
| `canGoBack` | `true` when `saves undo --to` takes it |
| `undoneAt` | When the person undid it, or went back from it |
| `places[]` | `place`, `at` and `file`. `this_computer` is the copy of the engine, and is absent when that copy is no longer kept. `file` is the file of the person. The engine does not check whether it is still there |

The last three saves by hand keep their copy, in the order in which the person made them or went back to
them. So do the last five automatic ones, the last five of kind `update` or `answer`, and each save that an
undo or a `savedIn` needs.

### `saves refresh`

Reads the installed apps, as `scan` does, and puts new apps and other versions into the save. It never
saves settings, and never removes an app: only a save by hand does. It never adds a source to `unreadSources`. When a marked source was read now, the mark goes, and that alone can make a new kept save with an empty `changes` list.

- It also brings the `additions` of the save up to date: an extension or a tool that came or went makes a new
  save, another version alone does not. What was in a list that nobody can read now stays. When only the
  additions changed, `changes` of the new save is empty.
- Without `--by-hand` it is an automatic save. It does nothing while the switch "Save what changed" is off.
  `compareWith` stays, so `scan` goes on showing the change until the person answers it.
- With `--by-hand` it is the answer of the person, also while the switch is off. It saves what changed, it
  accepts that and everything in `unanswered`, and it takes in each change that an undo had blocked.
- With `--local-only` it contacts no other computer. On Windows it starts no program: it reads the uninstall
  list and the records in the folder of Chocolatey, and it saves only other versions of the apps that the
  save has, and new packages of Chocolatey. On Linux and macOS it reads the lists of the package managers, and
  on macOS also the folders of apps. The daily run does this.
- Without `--local-only` and with the switch on, it also registers a daily run that disappeared. When that
  does not work, the answer is the same, and [`schedule status`](#schedule-status-response) has the reason.

```json
{
  "at": "2031-05-09T07:30:00Z",
  "localOnly": false,
  "status": "saved",
  "save": { "id": "20310509-073000-automatic-0123abcd", "kind": "automatic", "madeAt": "2031-05-09T07:30:00Z", "apps": 24, "basedOn": "20310508-190000-by-hand-89ab4567", "changes": [{ "source": "winget", "ref": "Example.Paint", "name": "Example Paint", "change": "moved", "from": "3.1", "to": "3.2" }], "current": true, "canUndo": true, "canGoBack": false, "places": [{ "place": "this_computer", "at": "2031-05-09T07:30:00Z" }] },
  "notSaved": [{ "source": "winget", "ref": "Example.Notes", "name": "Example Notes", "change": "gone", "from": "2.5.0", "reason": "gone", "since": "2031-05-09T07:30:00Z" }],
  "sources": [{ "source": "winget", "status": "succeeded" }]
}
```

| Field | Meaning |
|-------|---------|
| `at` | The time of the reading, in UTC |
| `localOnly` | `true` with `--local-only`. `sources[]` then has `winget` and `msstore` with `not_checked` on Windows. A change that waited in the look before and whose source nobody asked is still in `notSaved` |
| `status` | `saved`. `unchanged`: nothing to save. `switched_off` and `no_save`: nothing was read. `computer_unknown`: the ID of this computer is lost, or another one than in the save, so nothing could be compared. A save by hand helps. With `--by-hand` it is `saved` also when the save held every change already: they are answered now |
| `save` | The new entry, as in `history[]`. Only with `saved` |
| `notSaved[]` | The changes that wait: a change as in `history[]`, with `reason` and `since` |
| `sources[]` | As in [`scan`](#command-scan). The apps of a source that gave no answer stay in the save as they were |

`since` is the time of the first look that named this change after the last save by hand. For `undone` it is
the time of the last undo of this change: a file that the person made before it does not answer the undo.

| `reason` | Meaning |
|----------|---------|
| `gone` | The app is no longer on the computer. It stays in the save |
| `held` | The person holds the app on a version |
| `undone` | The person undid a change of this app |
| `needs_full_look` | An entry that came into the uninstall list of Windows while nobody asks Winget, or while Winget or Chocolatey does not answer or does not say which entries belong to its packages. Or a new package without a name. Only they can say what it is. It can also be a runtime, or an app that the person left out, so a client shows the number and no names |
| `may_be_left_out` | It can be an app that the person left out: also a saved package whose source names an entry for it that is left out, or a second copy of one that is still here when one of the two uninstall keys is not known, so only a save by hand decides. `--by-hand` leaves it waiting. The publisher alone is enough for that when the left-out app is gone, and not in `capture --update`, because nobody watches an automatic save |
| `uncertain_match` | More than one entry fits an app of the save, or the other way round, or `capture --update` holds the app back with this word. Its `change` is `not_checked` |

The changes of a computer:

| Field of a change | Meaning |
|-------------------|---------|
| `source`, `ref`, `name` | The app |
| `change` | `new`, `moved`, and in `notSaved` also `gone` and `not_checked`. A save by hand can have `may_be_left_out`, for [an app that waits](#an-app-that-waits) |
| `from`, `to` | The versions. Absent when nobody knows them. A `moved` without both has the same version, and its source or its entry in the uninstall list is another one |
| `key`, `publisher`, `title` | For programs |
| `likeness` | On a `moved` row that followed a likeness, the sentence that says why. When the field is absent, the history gives no answer about how the match was made. Older history can have moves by likeness without the field |

A move by likeness gives the same sentence as `capture --update`. The answers of `saves keep` (in `kept.likenesses[]`), `saves refresh` (in `save.changes[].likeness`), `schedule run` and `install-updates` (in `save.likenesses[]`) give it when they save the move. Keeping the same file again returns its stored likeness sentences. A save by hand blanks a sentence that holds a login before it records the change. The kept history also gives the mark on the move, including after the daily run. `schedule status` shows the daily run’s sentences in `lastRun.save.likenesses[]`.

### `saves undo`

`--id` is the newest save that the person saw.

- Without `--to` it takes back the newest change, for a save that nobody made by hand.
- With `--to` it goes back to a save with `canGoBack`, which the person chose. The save that was the newest
  then has `canGoBack` too, until the next save by hand.

| Field | Meaning |
|-------|---------|
| `dryRun` | With `--dry-run` nothing is written, and the answer is the same |
| `undone` | The save that was the newest, as in `history[]` |
| `newest` | The save that is the newest then |
| `changes[]` | What becomes another in the save: `source`, `ref`, `name`, `change`, `from` and `to`. An app can have two rows |
| `settings[]` | `module` and `name` of the settings that become others, leave or come back |

`change` is `new` for an app that comes back, `gone` for one that this save does not have, `left_out` for
one that the person had left out of it, `may_be_left_out` for one that [waits](#an-app-that-waits) in it,
`moved` for another version or another source, and `held` or `not_held` for an app that gets or loses its
hold. `key`, `publisher` and `title` are for programs.

| Code | When |
|------|------|
| `MANIFEST_VALIDATION_ERROR` | No `--id` |
| `SAVE_NOT_NEWEST` | `--id` is not the newest save, or that one cannot be taken back without `--to` |
| `SAVE_NOT_KEPT` | The save in `--to` has no `canGoBack` |

### Errors of every `saves` command

| Code | When |
|------|------|
| `MANIFEST_PARSE_ERROR` | The list of saves or a kept save is damaged, or the list is missing beside its files. Only `saves keep` works then, and starts a new list |
| `SCHEMA_INCOMPATIBLE` | A newer engine wrote the list. `saves list` still works |
| `MANIFEST_WRITE_FAILED` | The copies cannot be written. `detail.reason` is `write_failed` or `lock_unavailable`. It is `write_failed` too when a restore would refuse the new copy as a whole: `detail.error` then has the reason, and `remediation` asks for a new save |

A failed command leaves every save as it was.

Consumers MUST accept an unknown `kind`, `change`, `reason`, `status`, `place` and `settings`, and MUST use
`commands.saves` in `capabilities` to see whether the command is there. `--by-hand` in its flags says that
`saves refresh` is there, and `--local-only` that it has this look.

## Command: `lock` and `unlock`

`lock` makes a copy of a save that opens only with a password. `unlock` makes an ordinary save of it. All other commands use the ordinary one. A client offers a password only when `capabilities` names both commands. Additive in schema 1.x.

```powershell
endstate lock --from my-computer.endstate --out my-computer-locked.endstate --json
endstate unlock --from my-computer-locked.endstate --out my-computer.endstate --json
```

| Argument | Meaning |
|----------|---------|
| `--from <file>` | The file to read. It stays as it is |
| `--out <new file>` | The new file. No file has that name yet. For `lock` it ends in `.endstate`, for `unlock` in `.endstate` or `.zip`. Another ending fails with `MANIFEST_VALIDATION_ERROR` |

**The password** comes only through standard input, as one line of UTF-8 without its line ending. Close standard input or keep it open: nothing after the line is read. When standard input is a terminal, the engine asks on stderr without showing what the person types, and `lock` asks twice. Otherwise it says on stderr, as one line of text, that it reads the password from standard input. Before either, `lock` says on stderr that nobody can open the file without the password. The terminal of Git Bash, MSYS2 and Cygwin on Windows is a pipe for the engine and would show the password, so the commands refuse it with `SAVE_PASSWORD_NOT_HIDDEN` and an advice. The password is never in an argument, an environment variable, an output, an event, an error, a log or a file.

- `lock` takes at least 12 characters and no control character. Spaces count, also at both ends. In the Windows Command Prompt, `echo words | endstate lock` adds a space to the password, and `echo words| endstate lock` does not.
- A shell can keep a password that is typed inside a command in its history, which is often a file. Answer the question of Endstate, or give a file or the output of a password manager.
- A pipe in Windows PowerShell 5.1 sends `?` for each letter outside ASCII. The engine cannot notice this, and a file that is locked so opens only with the `?`.
- On Linux and macOS, Ctrl-Z does nothing at the question: a pause would let the shell show what is typed. The command says so and asks again.
- An accented letter counts as the same letter in each of its two Unicode forms.
- The two commands take only the options above, `--json`, `--help` and `--debug-cli`. For anything else, also a further word, they fail with `MANIFEST_VALIDATION_ERROR` before they read a file. The message does not repeat it, because it can be a password.

```json
{
  "lockedSave": "C:\\Saves\\my-computer-locked.endstate",
  "readableCopy": "C:\\Saves\\my-computer.endstate",
  "note": "Nobody can open the locked save without the password. ..."
}
```

| Field | Type | Meaning |
|-------|------|---------|
| `lockedSave` | string | The whole path of the locked file: the output of `lock`, the source of `unlock` |
| `readableCopy` | string | The whole path of the ordinary save, which opens without a password. The commands never remove it after a success |
| `note` | string | What the person has to know now. Text for a person, not for a decision of a client |

**The locked file** is a binary `age-encryption.org/v1` file with one scrypt recipient, and its content is the unchanged save. Its first line tells that it is locked, whatever its name. The file name, the date and the size stay readable from outside.

**What the commands guarantee**

- The new file gets its name in one step, when it is complete. An existing file is never replaced, also not the source.
- `lock` opens its result again and checks the content before it reports success.
- `unlock` reads and checks the whole file first, and checks that the content is a save within the limits for received saves. No part of the save goes to a disk before that.
- Only this person can read the new file, and on Windows also the system and its administrators. `unlock` makes sure of that on the open file, and not by its path: the file belongs to this account, it is closed to others, and its disk keeps both and is a disk of this computer. So it refuses a stick with FAT or exFAT, a Mac disk or disk image that ignores owners, a network folder, a disk of Windows below Linux and each FUSE disk on Linux, also when a link leads there. FAT or exFAT that Linux mounted for this person alone passes. On macOS it also refuses a disk that another account connected. On Linux and macOS it refuses a folder that belongs to another account, unless that is root.
- Two limits stay. On Windows `unlock` accepts a folder that another account owns. That account cannot read the file, but it can delete it and put another save there, so a client opens a save into a folder of its own. On macOS a FUSE disk passes when the person connected it and it calls itself local and keeps owners, although its files can lie on another computer.
- Such a place gives `MANIFEST_WRITE_FAILED` before the question for the password, and nothing stays there. The `remediation` names a folder of one's own on the disk of this computer as the way on. A folder into which the person may not write gives `PERMISSION_DENIED`. One thing stays unknown: for whom a service of a Linux desktop connected a disk.
- When the path of `--out` leads to another folder before the file has its name, `unlock` fails and leaves no file, neither there nor in the first folder.
- For a run as root on Linux and macOS, the folders of each other account are such places, also those of the person who used `sudo`. The `remediation` then also says to leave `sudo` out. A file that root unlocks belongs to root, so the person cannot read it without root.
- A run that is stopped leaves nothing of the new file: with Ctrl-C, by closing the window, by a logoff or by SIGINT, SIGTERM, SIGHUP, SIGQUIT or SIGABRT. It fails with `SAVE_STOPPED`. A complete file stays: a signal in the last moment, while the answer is on its way, ends the run without an answer, and the new file is there under its name.
- After its answer, a stopped run ends as a program that does not notice the signal, so Ctrl-C also ends a shell script or loop around it. On Linux and macOS the shell sees a program that died of SIGINT, SIGTERM or SIGHUP, normally shown as 130, 143 or 129. After SIGQUIT and SIGABRT the exit code is 131 and 134, without a trace of the program or a dump of its memory. On Windows the exit code is 0xC000013A, as after Ctrl-C in other console programs.
- A further signal waits until the new file is removed. After that it ends the run at once, so the answer can be missing.
- When the reader of the output is gone, as in a pipe after Ctrl-C, a run still completes its work or its clean-up. The answer is lost then.
- A signal before the new file is begun, also at the question for the password, ends the run at once and without an answer. There is nothing to remove then, and Ctrl-C ends a script around it too.
- A killed run or a power cut gives the engine no time. On Linux, on a disk that knows files without a name, nothing stays. On Windows, nothing stays after a killed run when the disk can remove a file at its last close. In all other cases a readable copy can stay in the folder of the new file, below a name `.endstate-unlock-<32 hexadecimal digits>.tmp`. `unlock` then says the place on stderr before the first byte, as one line of text. `unlock` writes nothing when that line cannot be written. The next `unlock` into the same folder removes the copy.
- The work on the password takes 256 MiB of memory for a file of `lock`, and at most 1 GiB for one of another program. Without enough memory the engine can end without an answer. Then no file was written.

**Errors:** `SAVE_LOCKED` (`lock` of a locked file), `SAVE_NOT_LOCKED`, `SAVE_PASSWORD_WRONG`, `SAVE_PASSWORD_MISSING`, `SAVE_PASSWORD_TOO_SHORT`, `SAVE_PASSWORD_NOT_TEXT`, `SAVE_PASSWORD_NOT_HIDDEN`, `SAVE_OUTPUT_EXISTS`, `SAVE_COST_TOO_HIGH`, `SAVE_STOPPED` and `SAVE_READABLE_COPY_LEFT`, as the table of codes says. `MANIFEST_NOT_FOUND` stands for a missing source, `MANIFEST_PARSE_ERROR` with `detail.reason` for a damaged file (`damaged`, for `unlock` also an empty file and one that ends inside the first line of the format), a file that is locked for a key (`locked_with_key`) and a content that is no save (`not_a_save`), `MANIFEST_WRITE_FAILED` for an output that cannot be written, and `PERMISSION_DENIED` for a file or folder that the person may not use. The commands look at the folder of `--out` before they ask for the password, and `unlock` makes an empty file there and removes it. `message` and `remediation` are plain text for a person, and `detail.error` holds the technical reason.

### A locked save in other commands

Every command that reads the content of a save fails with `SAVE_LOCKED` for a locked one, before it changes anything. None of them asks for a password.

| Command | The save |
|---------|----------|
| `plan`, `apply`, `verify` | `--manifest`, also as `--profile` |
| `restore`, `scan`, `capture`, `export-config`, `validate-export`, `schedule enable` | `--manifest` |
| `rebuild`, `saves keep` | `--from` |
| `profile validate`, `profile inspect` | The path |

`schedule run` gives the same code when its save has become a locked one. `backup push`, `backup estimate` and `backup pull` carry a locked file unchanged.

## Secrets of `backup signup`, `login`, `claim` and `recover`

These commands read every passphrase and recovery phrase from standard input, one line for each, and never from an option.

| Command | Line 1 | Line 2 |
|---------|--------|--------|
| `backup login` | The passphrase | |
| `backup signup`, `backup claim` | The new passphrase | The recovery phrase. When it is empty or missing, the engine makes a new one and needs `--save-recovery-to` |
| `backup recover` | The recovery phrase | The new passphrase |

- **At a terminal**, the engine asks for each on stderr and does not show what the person types. It asks for a new passphrase twice. When the two are not the same, it says so and asks for both again, until they are the same or the person ends the command with Ctrl-C. It asks once for a passphrase or a recovery phrase that exists already.
- **From a pipe or a file**, the engine reads the lines as they are, asks nothing and wants no line twice. This is the way for the desktop app and for scripts.
- The terminal of Git Bash, MSYS2 and Cygwin on Windows is a pipe for the engine and would show what the person types. There the commands read nothing and fail with `SAVE_PASSWORD_NOT_HIDDEN`, and `remediation` names another way: PowerShell or Windows Terminal, `winpty` before the command, or standard input from a file or a password manager.
- A shell can keep a passphrase or a recovery phrase that is typed inside a command in its history, which is often a file. Answer the question of Endstate, or give a file or the output of a password manager.

## Command: `report`

Retrieves run history.

```powershell
endstate report --latest --json
endstate report --last 5 --json
endstate report --run-id 20241220-143052 --json
```

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "report",
  "runId": "20241220-150000",
  "timestampUtc": "2024-12-20T15:00:00Z",
  "success": true,
  "data": {
    "reports": [
      {
        "runId": "20241220-143052",
        "timestamp": "2024-12-20T14:30:52Z",
        "command": "apply",
        "dryRun": false,
        "manifest": {
          "name": "my-machine.jsonc",
          "path": "C:\\manifests\\my-machine.jsonc",
          "hash": "abc123..."
        },
        "summary": {
          "success": 12,
          "skipped": 2,
          "failed": 1
        },
        "stateFile": "C:\\endstate\\state\\20241220-143052.json"
      }
    ]
  },
  "error": null
}
```

---

## Command: `generations`

Lists recorded Provisioning Generations, newest first. Read-only. Additive in schema 1.x.

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "generations",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "generations": [
      {
        "schemaVersion": "1.0",
        "number": 2,
        "runId": "apply-20241220-143052",
        "timestamp": "2024-12-20T14:30:52Z",
        "backend": "nix",
        "items": [
          { "id": "ripgrep", "ref": "nixpkgs#ripgrep", "status": "installed" }
        ],
        "addedRefs": ["nixpkgs#ripgrep"],
        "native": "2",
        "partial": false
      }
    ]
  }
}
```

`backend` is the stable backend name (`"nix"`, `"winget"`, `"chocolatey"`, or `"brew"`). It is `"additions"` for the extensions and tools that `--install-added` brought. Such a generation has an additive `additions[]` with the `kind`, `name`, `version` and `place` of each (a run that ended in the middle can leave one without `version`, and one of pipx or uv without `place`), and `addedRefs` has them as `kind:name`. `native` is the backend-native generation number (the Nix generation) or empty for non-atomic drivers. `partial` identifies an incomplete apply that committed state. A Nix package batch remains atomic when a later configuration stage fails. Mixed-driver applies write a separate backend-scoped generation per driver and give those generations the same apply `runId`; refs never cross backend records. `addedRefs` lists only refs installed in that run (status `installed`); additive `addedPackages` retains `{ref,source}` coordinates for source-aware WinGet rollback while keeping `addedRefs` for compatibility. Already-present refs appear in `items` but not the added arrays. An item has the optional `tap` (additive in schema 1.x), such as `example/tools`, when Homebrew installed the package of a reference without a tap from another tap than its own. A generation is recorded when at least one package was installed in the run **or** a home-manager configuration was activated by the config stage. `rollback` (optional, omitted when false; additive in schema 1.x) is `true` when the generation was produced by a `rollback` rather than an `apply`; such generations snapshot the now-active set and have an empty `addedRefs`. `homeManager` (optional, omitted when absent; additive in schema 1.x) records a home-manager configuration activated by `apply --enable-restore`: `{ "flake": "<flakeref>", "generation": <hm generation number> }`.

**The record grows with the run.** `apply` and `rebuild` write it directly after each installed app, before the `installed` event, and again after a prune and after an activated Home Manager configuration. With Nix this comes directly after the switch of the profile, before Endstate reads the new profile back. All of these go into one record per backend, which has `partial: true` until the run ends. Each write is brought to the disk before the run goes on. So whatever ends the engine in the middle, a closed terminal, a crash or a power cut, [`rollback`](#command-rollback) takes back what was installed until then. The exception is several Chocolatey packages under one question of Windows: they are written together when that one command ends, so after an end in its middle the record does not have them.

An app whose installer had not answered at that moment is not in the record. Only that answer says whether the app is new, and a rollback must not remove one that was there before. When the installer finishes on its own, its app stays, and the next `apply` finds it `present`.


Provisioning records use schema `2.0`; legacy `1.0` records remain readable. This version is independent of the CLI envelope version.

Nix `items[].ref` retains requested intent. Its optional `resolution` records:

| Field | Meaning |
|-------|---------|
| `expandedRef` | The requested reference after bare attribute expansion. |
| `source` | Native root `url`, optional `path` and `locked` metadata, and source strength: `immutable`, `mutable`, or `unknown`. |
| `lockGraph` | The effective lock graph emitted by native evaluation. |
| `drvPath` | The frozen native derivation. |
| `outputs` | Sorted selected output names. |
| `outputPaths` | Known or observed paths, keyed by output name. Missing paths remain unknown. |
| `priority` | The native priority for that selected derivation. |
| `mutationRef` | The exact immutable reference used for mutation. |
| `wrapperUrl`, `attrPath` | The native metadata source and attribute that bind an installed entry to its original application identity. |

The metadata flake preserves per-package priority in one atomic profile addition. It is machine-local runtime state and never becomes a portable capture reference. A frozen derivation does not make a mutable source a revision pin. Capture omits unavailable portable provenance and reports a warning.

Discovery requires a native locked URL or reviewed mapping. An original floating reference or a missing URL remains unresolved. Legacy stored records and Darwin direct capture remain readable.

New `homeManager` records distinguish `kind` (`settings`, `config`, or `flake`) and `generated`. They retain `platform`, `system`, `configIdentity`, `resolution`, `activationOutput`, and the native `generation`. Optional `activationFailed: true` records a failed settings attempt against the observed active output. That output may already be active; the flag does not claim native profile advancement. Existing native ownership remains known, but capture and verification cannot claim completed settings. An `activation` error stage identifies failure against an unchanged native profile. Without matching history, the record retains only the observed `generation`, `activationOutput`, and `activationFailed`; it omits unproved source and configuration fields.

Settings-generated records add `sourceManifest` and `settingsDigest`; they omit the settings payload. Capture reloads that source through the manifest loader, including its includes. It recovers settings only when their digest and active output match. Legacy embedded settings remain readable.

A capture does not copy the files that lie in the folder of that source. So the files of `homeManager.settings.files` with a path in that folder are left out, and the warning `config_not_carried` names them. `capture --update` copies the ones that the save holds that it updates, on Linux and macOS. They belong to no program: with `--exclude`, and in a save for other people, they are left out too. An update also keeps the other files of that save, as *The Home Manager files of an update* says. The new save can name a file that it does not hold: one of `homeManager.config`, or with `--only` one that the updated save named without holding it. `config_not_carried` then says so.

Missing or changed declarations produce `home_manager_provenance_unavailable`; independent package and live-settings evidence remains usable.

Unavailable native ownership also produces a capture provenance warning.
Verification distinguishes native absence (`missing`), unavailable observation
or history (`unreadable`), and conflicting observed identity (`config_drift`).
An uncertain failed retry can invalidate completion of a previously recorded
output without claiming that its historical generation is the new native state.

Output identity can establish ownership across native generations. Capture of an
output-backed declaration requires completion evidence for the observed native
generation and output. The newest failed record for that output prevents recovery
of an older success. An uncertain rollback invalidates the known pre-attempt
completion; its preliminary lookup adds no refusal to explicit rollback.

Apply returns `INPUT_PROVENANCE_UNRESOLVED` before mutation when native evaluation cannot establish an exact target. Committed package state remains recorded when a later configuration stage fails. A provenance write failure returns `PROVENANCE_WRITE_FAILED` with `error.detail.committed: true`; it never reports complete success.

A Flatpak command can deploy an app before an unrelated runtime fails.
The affected action retains `status: "failed"` and reports `addedOnFailure: true` when the user installation confirms the new app.
The run retains that addition for rollback.

## Command: `native`

Linux supports a separate administrator transaction for catalogue packages on DNF5 and APT systems.
APT requires the distribution's Python 3 and `python3-apt` bindings and an existing package index.
An ordinary apply checks native package presence. It never elevates the engine or changes repositories.
The engine reports the catalogue reference, distribution, release, package and architecture in `mapping.native`.
When PackageKit finds no match, the engine asks it to refresh its package lists without a password prompt, at most once per run. It waits up to 15 seconds for the refresh. After a successful refresh it looks up the missing packages again, and reports `native_missing` only if they are still missing. After a refused, failed, unsupported or timed-out refresh it asks the local package list of the distribution. A package that is there counts as installed, and every other one stays `native_unknown`. `verify` then still gives `fail` with the reason `missing` when the local list answers that the package is not installed. After a timed-out refresh, the `message` says that trying again in a few minutes can help.
The refresh changes only PackageKit's own cache, including in a preview, with no change to the person's settings, installed packages or files.
Without `--json`, `doctor` prints one line per check for a person, and the text is not part of this contract. On Linux, `doctor` reports whether the PackageKit backend advertises package lookup. An unavailable backend produces a warning.
PackageKit previews the selected available packages together. A shared `simulationGroup` names the native ref that holds the combined effects and restarts.
With APT, the package ID in a preview can have `+manual:` or `+auto:` before the repository. It is still the package that was asked for.
All members report the same completion status. These estimates do not authorize a transaction.
A failed inventory read leaves the package state unknown.

1. Run `endstate native --ref <ref[,ref...]> --dry-run --json` on the target.
2. Inspect every effect, including dependencies, before authorizing an install.
3. In a trusted administrator installation, repeat the request with `--approve <digest>` instead of `--dry-run`.
4. Keep the returned `data.stateRunId` for undo.
5. Preview removal with `endstate native --run-id <stateRunId> --dry-run --json`.
6. To approve removal, repeat that request with `--approve <digest>` from the removal preview.

The engine accepts new installations only. It uses configured repositories and each manager's trust policy.
The approval covers package identities, actions, reasons, repositories and payload hashes. A changed preview needs a new decision.

- DNF5 effects include `nevra`. The engine checks staged RPM signatures and replays the stored transaction.
  Verification treats an omitted epoch and `0:` as the same RPM identity and keeps the approved `nevra` in the receipt.
  Undo checks each recorded RPM database instance and installation transaction.
- APT effects include `deb` (package name, architecture and version) and, for installations, the archive `sha256`.
  The `deb` identity is `name:architecture=version`, with exactly one architecture qualifier even for a foreign dependency.
  The engine compares all package selections under APT's system lock before committing the same cache.
  It rejects already installed packages. A same-version reinstallation with retained configuration reports `residualConfig: true` in the preview.
  Undo checks the dpkg installation record and APT automatic status before removal. It leaves configuration files in place.

The engine verifies the package database after each change. An uncertain result returns an error and `status: "unknown"`.
Check system history before retrying. A replacement or new dependent removal prevents undo.
Package scripts, configuration and history can leave effects outside the package database. Undo cannot reverse those effects.

## Command: `rollback`

Reverts the installed package set to a prior Provisioning Generation. Two strategies, both keyed off the recorded generations and identified by **engine generation number** (as listed by `generations`): callers never reference a backend-native version directly. Additive in schema 1.x.

- **Native** (the Nix realizer on Linux/macOS): an atomic rollback to the backend-native anchor (`native`) recorded in the target generation.
- **Best-effort** (Homebrew and Flatpak): there is no native rollback, so the engine uninstalls later `addedRefs` through the backend recorded on each generation. Per-package and non-atomic — it tolerates per-package failure (reporting `partial`), treats an already-absent package as removed, and **does not track package-manager-pulled transitive dependencies/co-installs** (which may remain — surfaced as a `warning`).

The apps of Winget and Chocolatey stay, whatever the rollback goes back to. See [Apps of Winget and Chocolatey](#apps-of-winget-and-chocolatey).

A backend that cannot roll back or uninstall returns `ROLLBACK_UNSUPPORTED`.
A successful best-effort rollback with nothing to remove says so in `warning`.
Without a selector, Endstate chooses the newest outstanding apply run.
Rollback retires each completed package removal, including removals by generation.
After a partial rollback, retry checks the recorded native profile and retries only outstanding work.
The separate `revert` command undoes what a restore wrote: whole files, registry values and desktop settings. A rollback does not undo those. The exception is a restore that was interrupted: a rollback that undoes app preferences or reactivates a Home Manager generation first undoes it, like every command that restores, and the warning `interrupted_restore_undone` names what that changed back.

### Request

| Flag | Meaning |
|------|---------|
| `--to <n>` | Return to this engine generation. Undo newer portable preferences by run first. |
| `--run-id <id>` | Undo only if this is the newest outstanding apply run. Omit `--to`. With `--remove-apps`: take the apps of this run only, which can be any run. |
| `--remove-apps <source:ref[,...]>` | Remove only these apps of Winget and Chocolatey, and undo nothing else. `all` means the apps of the run that `--run-id` names. Not with `--to` or `--enable-restore`. |
| `--enable-restore` | Restore the saved preferences of the selected run. With `--to`, reactivate the recorded Home Manager configuration, unless it writes over an interrupted restore; see "Desktop settings in a revert". |
| `--confirm` | Required to execute (rollback changes the installed set). Without it the command refuses. |
| `--dry-run` | Resolve and report the target without changing state; does not require `--confirm`. |

### Response

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "rollback",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "dryRun": false,
    "backend": "nix",
    "targetGeneration": 2,
    "fromNative": "5",
    "toNative": "4",
    "newGeneration": 4
  }
}
```

`targetGeneration` is the engine generation resolved from `--to` (omitted/0 when rolling back to the previous version). `fromNative`/`toNative` are the backend-native versions before and after (on `--dry-run`, `toNative` is the resolved target, or `"previous"`). `newGeneration` is the number of the new rollback-marked Provisioning Generation appended on success (omitted on `--dry-run`). On failure, raw backend text appears only in `error.detail`.

### Response (best-effort)

```json
{
  "schemaVersion": "1.0",
  "cliVersion": "0.1.0",
  "command": "rollback",
  "runId": "20241220-143052",
  "timestampUtc": "2024-12-20T14:30:52Z",
  "success": true,
  "data": {
    "dryRun": false,
    "backend": "brew",
    "targetGeneration": 1,
    "removedRefs": ["example-c", "example-d"],
    "failedRefs": ["example-b"],
    "partial": true,
    "newGeneration": 4,
    "warning": "What a package manager added along with an app can stay installed. Endstate keeps no list of it."
  }
}
```

For the best-effort path, `removedRefs` lists the refs uninstalled (on `--dry-run`, the refs that *would* be uninstalled — an already-absent package counts as removed). Rollback generations also record additive `removedPackages` `{ref,source}` entries. Source-aware history is preferred; legacy WinGet `addedRefs` infer Store-format IDs as `msstore` and other refs as `winget`. `failedRefs` lists refs whose uninstall failed; `partial` is `true` when any failed. `newGeneration` is omitted on dry-run and when nothing was removed, except when an undo of a run only left packages (`package_left`). The generation then notes that the run is undone. `warning` is the untracked-dependency caveat. When the undo removes a cask, it also says that Homebrew can start the uninstaller of an app, which can delete what the app kept. The undo says this before the first one starts too, in the way that [a removal](#apps-of-winget-and-chocolatey) does. When **every** targeted uninstall fails the command returns `ROLLBACK_FAILED` with `partial` and `failedRefs`; an unknown `--to` returns `GENERATION_NOT_FOUND`. No new error codes are introduced.

The native path names what the undo removes, on `--dry-run` and after a live rollback alike. `removedRefs` lists each package ref that the selected generations installed, followed by the refs of any side lane (Brew, Flatpak) that the undo removed. `removedPackages` pairs every listed ref with the app that installed it: `[{ "id": "search", "ref": "nixpkgs#ripgrep" }]`. `id` is omitted for a ref that an older generation record recorded without its app. A package that the run found already present stays installed and is not listed. A side-lane ref that fails to uninstall appears in `failedRefs`, not in `removedRefs`. `toNative` names the native generation that the undo switches to. After a live rollback, `warnings` carries the state of the managed command links; it does not carry the apply's `user_bin_not_on_path` note, because the undo may have removed the commands that the note advises about.

Homebrew removes a package by its name, from any tap. So the undo asks Homebrew first, and removes a package only when it is from the tap of the reference, or from the `tap` that the record has. A reference without a tap means Homebrew's own tap when the record has none. Any other package of this name stays, also when Homebrew does not name its tap, and `warnings` includes `package_left`. Its ref is absent from `removedRefs`, `removedPackages` and `failedRefs`, and the run counts as undone. When Homebrew does not answer, the package stays too, but it is in `failedRefs`, and the run stays open, so the same undo can finish later. A reference can be an alias or a former name. Then the undo asks Homebrew which package it means today, and removes that one under the same conditions. For a cask of a tap that is not on the Mac, or that Homebrew does not trust, it has no answer. A record of an earlier engine has no `tap`. So a package that such a run got from another tap for a reference without one stays too. `--dry-run` does not ask Homebrew, so it can name a package that the undo then leaves.

On Linux, package and preference undo remove a Flatpak app only when one branch is installed for the current user and the creation time of that branch's folder, `app/<ref>/<arch>/<branch>`, falls inside the window of the newest open generation that added the ref. The window starts at the time in the generation's `runId` and includes the whole second named by its `timestamp`. An update keeps that folder, and an uninstall deletes it. `flatpak install --reinstall` keeps it too, and so does a local bundle that is installed over the app. Such a copy still counts as the one from the setup. If the evidence is missing or outside the window, or the user has more than one branch, the app stays and `warnings` includes `package_left`. That ref is absent from `removedRefs`, `removedPackages` and `failedRefs` and from the rollback generation's removed-package lists. An app absent from the user installation still counts as removed, including when a system copy is present. A runtime or an extension stays, with the same warning. A completed run undo records `revertsRunId` and reports `newGeneration` even when every Flatpak app stays. A failed undo leaves the run open. `--dry-run` uses the same ownership check and writes no generation.

A live rollback that fails or stops part way lists only what it did. `removedRefs`, and `removedPackages` where the path has it, hold the packages that are gone, `failedRefs` the ones whose removal failed, and `settings[]` has status `reverted` only for a preference that has its earlier value again. `toNative` is there only when the package profile went back. A rollback that is refused before its first change has no `data`. One whose Home Manager step fails after the package step lists the packages that it removed, and `error.message` says that it switched the package profile when Endstate could read the profile before and after. When a package cannot be removed, `error.message` or `error.remediation` gives the next step. A preference that cannot be written back has status `failed` with reason `setting_write_failed`, or `setting_conflict` when its value changed in the meantime; a warning with that code names the preference, its app, its file or registry key and the next step. The rollback goes on with the other preferences, then removes no package and returns `ROLLBACK_FAILED`. The run stays open, so the same undo finishes later.

With no `--to`, rollback finds the newest non-rollback generation and selects every generation sharing that generation's `runId`; this makes all backend generations written by one mixed-driver apply a single rollback unit. Backend groups run newest-generation first, with deterministic ref order inside each group. Each ref is sent only to the uninstaller named by its recorded `backend`; an unknown or unavailable recorded backend fails only that backend's refs, contributes to `partial`, and is never substituted with the platform default. A removal with Chocolatey never requests recursive dependency removal. A result spanning more than one backend reports `backend: "mixed"`; `newGeneration` is the newest backend-scoped rollback generation written by that operation.

### Apps of Winget and Chocolatey

Their uninstallers come from the makers of the apps. Such a program decides alone what it deletes, and Endstate can neither read that before nor take it back. So an undo leaves these apps, and only the person picks one to remove.

**Change of behaviour.** Before, `rollback` removed these apps. A client that waits for them in `removedRefs` now finds them in `warnings`. An engine that has this form names `--remove-apps` in the flags that `capabilities` gives for `rollback`.

**The undo.** For each app of the run that is not recorded as removed, the preview and the rollback have a `package_left` warning with `driver`, `ref`, `message` and `terminalHint`. The app is in neither `removedRefs` nor `failedRefs`. Endstate asks Winget and Chocolatey nothing, so the warning does not say whether the app is still there. The run counts as undone also when every app stays, so the next rollback goes on with the run before it. With `--to`, each run that lies completely after the target counts as undone. A run that has a generation at or before the target stays open.

**The removal.** `rollback --remove-apps winget:Example.Notes,chocolatey:example-tool` takes apps that a recorded run added and that no later rollback removed, also when the run is undone. A name that is not among them refuses the whole command with `MANIFEST_VALIDATION_ERROR`, before any change. `all` leaves an app that a later run added again and that was not undone, and names it with `package_left`. A client gets the list for a choice from `--run-id <id> --remove-apps all --dry-run` and picks nothing for the person.

- The preview has the picked apps in `removedRefs`, an `app_running` warning for each one that is open, and in `warning` what an uninstaller can delete. Show this text before the person agrees. The preview does not look whether the apps are still there.
- Nobody has to ask for a preview, so the removal says it too: before the first uninstaller starts, on `stderr`, and then in `warning`, also when it fails. With `--events jsonl`, an [`item` event](event-contract.md#2-item-event) with status `removing` comes before each uninstaller and has the text in `message`. Without `--confirm`, the error `CONFIRMATION_REQUIRED` has it.
- An open app refuses nothing. Its uninstaller can close it, or wait for the person.
- When `all` finds no app to remove, the command succeeds, also with `--dry-run`. `warning` says so, `removedRefs` is absent, and nothing starts and nothing is recorded.
- Before each removal, Endstate looks whether the app is there. If it is gone, Endstate records that and starts nothing.
- Each call of a package manager has ten minutes from the start of its program. Endstate stops nothing then. It ends its own wait, starts no further uninstaller and answers. `installer-running.json` keeps the name of the uninstaller, or of the program that waits for it, so [no other command starts one beside it](#an-installer-that-does-not-end).
- After a call, Endstate looks again for up to one minute. Only an app that its package manager no longer lists is in `removedRefs` and in the history. Every other one is in `failedRefs`, with a `removal_unknown` or `removal_failed` warning. An app whose removal did not begin is there too, and the `message` of a warning names it.
- `partial` is `true` when `failedRefs` has an app. An app that is gone while its uninstaller is still open after the ten minutes is in `removedRefs`, with the warning `uninstaller_open`. When no app was removed, the command also returns `ROLLBACK_FAILED` with the sentence of the first warning. Without Winget, a removal of Winget apps alone returns `WINGET_NOT_AVAILABLE`.
- Without administrator rights, Chocolatey removes its picked apps in one call, and Windows asks once.

### What an undo does with the additions

`data.additions[]` has a row for each extension and tool that the run added, with `kind`, `name`, `version`, `status`, `reason`, `message` and `command`. They go before the packages, because an editor or npm has to be there to remove them. When the run added nothing else, `backend` is `additions`.

| `status` | Meaning |
|----------|---------|
| `planned` | A preview. The undo removes it |
| `removed` | It is gone. With `already_gone` the person had removed it before |
| `left` | It stays, and the undo goes on. `another_version`: a tool of npm, pipx or uv has another version than after the run. `no_tool`: its program is not there |
| `failed` | It is still there, or nobody can tell. The undo ends with `ROLLBACK_FAILED` before it removes an app, and the same undo can run again |
| `put_back` | An extension that was there before the undo and is not of the run went away with another one. Endstate installed it again |
| `not_put_back` | The same, and it is missing now. `command` is the line that brings it back, when there is one. An extension that did not come from the shop has none, and Endstate asks no shop about it |

- The version of an extension does not count, because an editor updates its extensions by itself.
- What a preview of the undo refuses, such as preferences without `--enable-restore`, is refused before the first removal.
- The list decides what is gone, not the exit code of the program.

---

## Command: `revert`

Reverts the newest active configuration restore run from its journal, in reverse order. It never touches installed packages or the app preferences of a run; `rollback` does that.

```powershell
endstate revert [--dry-run] [--skip-pending] [--json] [--events jsonl]
```

### Response

```json
{
  "command": "revert",
  "success": true,
  "data": {
    "dryRun": false,
    "outcome": "complete",
    "revertedRestoreRunId": "restore-20260101-120000",
    "revertCount": 1,
    "skipCount": 1,
    "failCount": 0,
    "pendingCount": 0,
    "keptCount": 0,
    "backupLocation": "C:\\Users\\me\\endstate\\state\\backups\\revert-20260102-090000",
    "results": [
      {
        "id": "C:\\Users\\me\\settings.json",
        "type": "revert",
        "targetPath": "C:\\Users\\me\\settings.json",
        "status": "reverted",
        "reason": "restored from backup",
        "action": "reverted",
        "backupUsed": "C:\\Users\\me\\endstate\\state\\backups\\restore-20260101-120000\\settings.json"
      },
      {
        "id": "C:\\Users\\me\\unchanged.json",
        "type": "revert",
        "targetPath": "C:\\Users\\me\\unchanged.json",
        "status": "skip",
        "reason": "nothing to revert",
        "action": "skipped"
      }
    ],
    "journalUsed": "C:\\Users\\me\\endstate\\logs\\restore-journal-restore-20260101-120000.json"
  }
}
```

| Field | Meaning |
|-------|---------|
| `dryRun` | `true` when the caller passed `--dry-run`. |
| `outcome` | `complete`, `partial` when at least one item is pending, or `preview` for a dry run. |
| `revertedRestoreRunId` | The restore run that the reverted journal belongs to. `null` when the revert undid no restore run: there is nothing to revert, all that is left is pending, or the revert only recovered an interrupted restore. It means nothing to undo only when `revertCount`, `pendingCount` and `keptCount` are all `0`. |
| `revertCount`, `skipCount`, `failCount` | Count of `results` whose `status` is `reverted` or `dry-run`, `skip`, and failed. A failed entry fails the command with `RESTORE_FAILED`, so a success response carries `failCount` `0`. |
| `pendingCount`, `keptCount` | Count of `results` whose `status` is `pending`, and `kept`. See "Desktop settings in a revert" and "Files and folders that a revert keeps". |
| `backupLocation` | The absolute path of the folder `state/backups/<revert-run>/` that holds a copy of every target the revert replaced or deleted, taken before the revert changed it. `null` when the revert replaced nothing, or only recovered an interrupted restore, which keeps no copy, and in a dry run, which writes nothing. A failed revert that already copied a target reports the folder in `error.detail.backupLocation`. |
| `results[].id` | The target path, which identifies the item. |
| `results[].type` | Always `revert`. |
| `results[].targetPath` | The file or registry target that the restore changed. |
| `results[].status` | `reverted`, `dry-run` (would be reverted), `skip`, `kept` (this change is not undone: a desktop setting that changed after the restore, a file or folder that a revert cannot copy or compare, or a target whose content before this change cannot be brought back) or `pending` (stays as the restore wrote it; a later revert finishes it). Pending items come last. |
| `results[].reason` | A short human-readable cause, such as `restored from backup`, `deleted created target` or `nothing to revert`. When the restore created a folder that now holds files the restore did not write, the reason ends with `; kept <folder> because it holds other files` (`; would keep ...` in a dry run). When something that a revert put beside the target stays there, the reason names it. |
| `results[].action` | `reverted` (prior content restored), `deleted` (a target that the restore created was removed) or `skipped`. A dry run reports the action that a live run would take. |
| `results[].backupUsed` | The backup that the revert reads to restore the prior content. For a `kept` file or folder, the backup that still holds it. Omitted when there is none. |
| `results[].remediation` | Pending items: what the person does to finish the item, as one or more sentences. A `kept` file, folder or registry target: that the undo of this change ends here, that the undo of an older change can still replace the target after a copy (not for a registry key that no restore may replace), and where its earlier content is, when a copy is left. |
| `results[].restoreRunId`, `results[].moduleId`, `results[].configSetId` | Pending items only: the restore run, module and config set that the item belongs to. |
| `warnings` | Optional list of `{code,message}`. The only code is `restore_stopped_early`. Additive in schema `1.0`. |
| `journalUsed` | The absolute path of the legacy journal. A generation-aware run reports no journal path, so it can be empty while `results` lists the targets. |

### Backup before revert

A live revert copies each target that it replaces or deletes, as the target is at that moment, into a new folder `state/backups/<revert-run>/` before it changes the target. The copy uses the same backup layout as a restore. The copy of a registry value holds its stored type and bytes, whatever the type, and the copy of a registry key is a `.reg` file. A target that cannot be copied stays as it is, and the error names it. `backupLocation` names that folder. A failed revert that already copied a target reports the folder in `error.detail.backupLocation`. An interrupted live revert that resumes under a new run reports the copies that the new run takes. A copy taken before the interruption stays in the earlier run's backup folder. What the interrupted revert had moved aside, and what changed since, is copied too before it is replaced or removed.

For a legacy journal, an edit made after the restore survives in that folder: the revert replaces the edited target with its prior content after the copy. A generation-aware restore records the exact state it wrote, so its revert refuses a target that holds neither that state nor the state before the restore, or that became a link. This includes a folder to which something added a file. When a revert of that restore was itself stopped, the next one copies an edited target into its backup folder and replaces it. It still refuses a target that became a link, and a folder that holds a link or, for example, a socket. A refusal fails with `RESTORE_FAILED` and `error.detail.reason` `target_changed_since_restore`, for a dry run and a live run alike, with the engine's technical description in `error.detail.diagnostic`. A live revert checks every config set of the restore run before it changes the first one, so a refusal in any set, including the oldest, which the revert reaches last, changes nothing in the whole run: every target stays as it is, no copy is taken and `error.detail.backupLocation` is absent. An edit made while a live revert is running can still stop it part way; the next revert continues from there. `error.detail.target` names the edited target. The remediation is one self-contained instruction that names it too: `Change <target> back to the state the restore wrote or to its earlier state, which is in <copy>, then revert again.` The part about the copy is absent when the restore created the target. A desktop setting is not such a target: it is `kept`, as "Desktop settings in a revert" describes. When a file or registry value cannot be written back, `error.message` names it with the cause, `error.detail.target` holds it, and the remediation is the next step.

A revert removes only what the restore wrote. When the restore created a folder for a target, the revert removes that folder only if the revert leaves it empty. A folder that now holds a file the restore did not write stays with its files, the revert still succeeds for that target, and the result's `reason` names the kept folder. A dry run and a live run name the same folders. A retry after a partial revert reaches the same result.

### Files and folders that a revert keeps

A revert of a legacy journal keeps a target that it cannot copy or compare: one that became a link or lies below one, or a folder that holds something that Endstate cannot copy, such as a socket or, on Windows, a link or junction. Most Windows accounts may not make a link, so a copy could not hold it. On Linux and macOS, a revert copies such a link and undoes the folder. The item has status `kept` and action `skipped`, `reason` says why, and the other targets are undone. The restore run closes, so its undo does not try that target again, and `backupUsed` and `remediation` name the copy of its earlier content. The engine keeps no record of a `kept` target. When an older restore wrote the same target and nothing prevents the change any more, the undo of that restore replaces it, after a copy. A file that cannot be read or written at the moment still fails the revert, which can run again after the person corrected that.

It also reports an entry of the journal as `kept` when the content of the target before that entry is lost: the copy that the entry names is missing, the copy of a registry value or key cannot be parsed or has a name with a line break, or the engine that replaced the target made no copy. An engine before 2.32 did not save a registry value of a type that it could not write, and an engine up to 2.37.0 made no copy for an entry without `backup: true`. `reason` says that the content before this change cannot be brought back, and why, with the place of the copy. `backupUsed` is absent. The other entries are undone, also an older one of the same target, and the restore run closes. This holds for a file, a folder, a registry value and a registry key, in a dry run too. After a stopped revert, the dry run can report `kept` for an entry that the live revert finishes with the earlier content that the stopped one put beside the target. A target that the restore itself left unchanged is no such case. Any other change of a copy is not recognised, because a journal holds no digest of it: a file that was cut off, edited or emptied, a folder that lost some of its files, or a registry copy that still can be parsed. The revert puts back what the copy holds now, with the reason `restored from backup`.

A journal, for example one of an engine up to 2.37.0, can name a registry key that a `registry-import` entry may not replace. A revert only asks Windows which keys are there. It changes no registry key for that entry, whatever a stopped revert left there and whatever became of the copy. The entry is `kept`, the others are undone, and the restore run closes. `reason` says that Endstate does not undo a registry key with this path, where the restore put its copy and whether nothing is there now, or that it made no copy. It also says when there is no registry key at the target now. A live revert also names each key beside the target that is in the record of a stopped revert and is there now. `backupUsed` is absent.

A copy that is there and that Endstate cannot use now, for example because of its access rights or because Windows refuses to change the registry key, fails the revert with `RESTORE_FAILED`. The message names the target and the copy, `error.detail` holds `target` and `reason`, and `remediation` names the two ways out: make the copy readable and the target writable, or move the copy to another place. After the move, the next revert reports the entry as `kept` and undoes the rest. One case has another way out: Windows refused to rename the replaced registry key back, so there is no key at the target. The message and `remediation` then name the key and say to rename it to the name of the target, which is in `error.detail.target`, and to revert again. The copy has no part in that, so a move of the copy changes nothing. When there is a key at the target again, for example because an app made it, the name is taken: the message and `remediation` then say only to revert again.

A config set changes back as a whole or not at all, so it is refused when one of its copies is missing, has changed or cannot be parsed. The message names the folder that holds the records of the set, and `remediation` the two ways out: put the missing file back from a backup, or move that folder away. Each config set has a folder of its own. After the move, Endstate can no longer undo that set, and the next revert undoes what is left, first the other sets of the same restore.

In a restore without a config set, what a stopped revert had moved aside can come to hold something that cannot be copied, such as a socket. The next revert then leaves it, names it in `reason`, and finishes. A revert does the same with a registry key beside the target that Endstate cannot read, copy or delete and, when the copy is lost, with one that holds the whole earlier key. `reason` says whether such a key was moved aside or is a copy that an undo put beside the target. When a revert fails after that, `error.message` names what stays.

An engine up to 2.37.0 could keep only the part of a text before its first zero in the copy of a registry key. When the key has more of that text, `reason` names it, and the copy of the revert holds all of it. When Windows leaves a key or a value out of a copy, the revert fails with `RESTORE_FAILED`, and `error.remediation` says to revert again, and then to rename or delete what it names.

A revert takes a registry key for the earlier one, or for one that it saved, only when each value has the same type and the same bytes, also in each line of a text. The case of A to Z in the name of a key makes no difference. When the copy is lost, the record of a stopped revert decides. That record leaves out empty lines, lines that begin with `;` and blanks at both ends of a line, also inside a text. So when a key beside the target is the whole earlier key by that record, the target must also have every byte of that key. If it does not, the entry is `kept`, and `reason` names the key beside the target, which stays.

### Restores that stopped early

An inline `restore` list and the module restore of an older bundle copy each target and record the change on the disk before they write it, also without `backup: true`. When the target cannot be copied, the entry is `failed` and its target is unchanged. When such a restore stops, for example at a crash or a power cut, the next live command that restores or reverts puts it into the history and gives the warning `restore_stopped_early`. It changes no target for this. `revert` undoes that restore in the usual order, and the same restore, run again, writes what is not up to date. A write that failed is reported as `failed`, and `revert` undoes it too.

### Desktop settings in a revert

A revert undoes a desktop setting whether or not its desktop runs. The journal holds the state before the restore and the settings store that it belongs to. The engine requires that this process resolves the same store. For GNOME, the settings writer must resolve it too, and GNOME Shell is not asked. For Plasma, a running session must prove that it uses the same store. The release range of the module does not apply to an undo.

**Kept.** A desktop setting that holds neither the state the restore wrote nor the one before it, or a value that Endstate does not know, was changed after the restore. The revert leaves it, reports it with status `kept` and action `skipped`, undoes the rest and closes the restore run.

**Pending.** The engine cannot undo a setting while an administrator lock or an unreadable store refuses it, a tool or, for GNOME, a session bus is missing, the settings store is another than the restored one, a running Plasma does not prove its store, or the settings writer fails or changes nothing. No failure of a desktop setting stops the undo of another config set of the same run. The config set that holds the setting stays as the restore wrote it, each of its items is `pending`, and every other config set of the run is undone. The command succeeds with `outcome` `partial`; `reason` names the desktop and the cause, and `remediation` the next step. When Endstate knows no step, `remediation` says so and names `--skip-pending`. A refusal that only the write can show leaves only that item of the set pending, and a dry run lists it as `dry-run`.

The next revert starts with a pending config set again. While everything that is left of a restore run is pending, that run stays the newest one: the revert changes nothing, returns `revertedRestoreRunId` `null`, adds no backup and leaves the older runs alone, however often it runs. `--skip-pending` goes on to the restore before it and reports the items of both. A client checks that `commands.revert.flags` lists the flag before it sends it. An older change of a target that a newer pending change also holds is `pending` too, because undoing the older one first would write over the newer one.

**Interrupted restore.** Every live command that restores or reverts first undoes a restore that was interrupted. When a desktop refuses that, or a file of the same config set cannot be written back, only the config set that holds the setting waits; the others are recovered. A revert lists it as `pending` and undoes the newest finished restore. Except for the Home Manager writes named below, no part of an `apply` or `restore` writes a target that it holds, and everything else is applied:

- A config set, and the module restore of an older bundle, is `skipped` with reason `recovery_required`, the cause in `message` and the next step in `remediation`.
- An inline `restore` entry is `failed`, its error starts with `recovery_required`, and the warning `recovery_required` names its target.
- A Home Manager activation does not run, and the command fails with `RESTORE_FAILED`, the cause and the next step.
- An app preference that `apply` would write is `skipped` with reason `recovery_required`, and the warning `recovery_required` names it. The same holds for one that `rollback --run-id <id> --enable-restore` would undo. The rollback undoes the other preferences and removes the packages of the other apps. The package of the app with the held preference stays, because an uninstaller can delete the file. A package that two apps name stays when either of them has a held preference, and so does a package whose app the history does not name. The package profile of the Nix backend goes back as a whole, so all of it stays when it holds such a package. The warning names the packages that stay. The rollback returns `ROLLBACK_FAILED` with `partial` and the text of every such warning, also when the removal of a package fails too. The run stays open, so the same undo finishes once the interrupted restore is undone.
- When nothing in the command shares a target with it, an `error` event names it. A command that has no configuration but app preferences sends no such event.

A file, folder or registry value that the recovery does not recognise does not stop it: one that somebody edited, or that became a link. The recovery leaves that target as it is and names it in the warning `restore_stopped_early`. The target gets a journal of its own under the run of the interrupted restore, so `revert` gives it its earlier content, after a copy of what is there. A target that `revert` cannot copy, as "Files and folders that a revert keeps" describes, is reported as `kept` instead. The other exception is a registry value whose earlier type `registry-set` does not write, such as `REG_BINARY`: the warning names it and the copy of its earlier value, and no revert changes it.

A target is held under every path that leads to it, also when the link above HOME through which a path goes was not there at the time of the restore.

The engine does not see every write of a Home Manager activation, so these can still change a held target: an activation block, a module that writes KDE settings from one, `dconf.settings` of a flake that exposes only its activation package, a key that Home Manager resets because a later generation no longer manages it, and a `dconf.databases` entry named `user`.

An interrupted restore of files alone that cannot be undone, because a file cannot be read or written, stops every live command that restores or reverts with `RESTORE_FAILED` and `error.detail.reason` `recovery_required`. `error.message` names the target that stopped the recovery, with the cause, and what the recovery had changed back before it. A restore record that is damaged or cannot be read, also the journal of a finished restore, stops these commands in the same way, and so does any other file or folder in the folder of the restore records; `error.message` names the record or the file. App preferences are no such restore: an `apply` whose only configuration is app preferences, and a rollback that undoes them, go on and leave out only a preference whose file or registry value the interrupted restore holds. Two more commands write nothing but a Home Manager generation, so they go on when their build writes none of its files: the rollback below, and an `apply` whose only configuration is Home Manager. When it is refused, an `apply` with a Home Manager generation adds that it has finished its package step but did not activate Home Manager.

For app preferences and for these two commands a record that cannot be used counts for what it can hold. The record of a restore that finished holds nothing, whatever else is damaged in it, and neither does a file that is no record. The damaged record of an interrupted restore holds the targets that it still names. When it names none, or the restore history cannot be opened at all, every preference waits with `recovery_required`; nothing else of the command does, except the packages named above. A Home Manager generation is then not activated, and the command fails with `RESTORE_FAILED` and the same reason. The message names the folder and gives two ways out: put the folder back from a backup, or move it to another place. After a move, Endstate can no longer undo the changes that the folder records. No message about a held preference names `--skip-pending`, because a revert with that flag leaves the interrupted restore as it is.

`rollback --to <n> --enable-restore` follows the same rule when it reactivates a Home Manager generation: it first undoes the interrupted restores that it can, then refuses with `RESTORE_FAILED` and `error.detail.reason` `recovery_required` when the recorded build writes a held target. It refuses before it changes the packages. An interrupted restore that shares no target with the build does not stop it, and neither does the record of a finished restore. The record of an interrupted restore that names no target always does. Two builds count as writing a held target because the record cannot say: one that is no longer available, for every held target, and one whose activation script calls dconf, for a held GNOME setting. A rollback without `--enable-restore` is not affected.

A dry run of `apply`, `restore` or a rollback that restores reports the same for an interrupted restore that holds a desktop setting, without recovering anything. An interrupted restore of files alone is reported only by a dry run of such a rollback, by one of an `apply` whose only configuration is Home Manager, and by one with app preferences to restore or undo. A dry run cannot see a refusal that only the write shows, such as a missing writer tool, a read-only settings file or a read-only folder; that one appears first in the live run. A dry run that restores also reads the restore history: it waits while another command restores or reverts, and, except for app preferences, it fails with `RESTORE_FAILED` when it cannot read that history.

A `revert` lists each target that this recovery changed back in `results[]` with status `reverted` and counts it in `revertCount`. A target that the interrupted restore had not changed yet is not listed. `apply`, `restore` and `rollback` name these targets in the warning `interrupted_restore_undone`. When the recovery is all that the revert did, `revertedRestoreRunId` stays `null`, because no finished restore was undone. A `revert` that fails has no `results[]`, so its `error.message` names what it had changed back before the failure, whether by the recovery or by itself. It does not name a target that an earlier try had already changed back. An `apply` or `restore` that fails after its configuration step keeps in `data` what that step restored. The exception is an `apply` whose only configuration is inline `restore` entries: its `data` has no configuration arrays, so only the item events name the files that it restored.

A desktop setting that this recovery keeps, because it changed after the interrupted restore, is named by an item event with reason `setting_conflict`: by `revert` as a `kept` result, by `apply` and `restore` as a `setting_conflict` warning. When the recovery ran for app preferences only, or in a rollback, the warning alone names it. A `revert` that then undoes an older restore of the same setting keeps the setting there too.

An `apply`, `rebuild`, `restore` or `rollback` whose recovery kept a setting does not write that setting. What would write it is left out as for a held target above, with the same exceptions in a Home Manager activation, but with `setting_conflict` in place of `recovery_required`:

- A config set, and the module restore of an older bundle, is `skipped` with that reason, and an `apply` has the outcome `partial`.
- An inline `restore` entry is `failed`, its error starts with `setting_conflict`, and a warning with that code names its target.
- A Home Manager activation does not run. The `apply`, or the `rollback --to <n> --enable-restore` before it changes the packages, fails with `RESTORE_FAILED` and `error.detail.reason` `setting_conflict`.

A dry run reports the same. The recovery has closed the interrupted restore, so the next command writes the setting as usual.

### Dry run

`--dry-run` reads the same history as a live run and reports each item that the live run would revert, with the same `action` and with `status` `dry-run` in place of `reverted`. A live run that follows reverts exactly the items that the dry run listed, unless a restore or another revert runs between the two, a stopped revert left the earlier content of a target beside it and the copy is lost, a target or the desktop session changes, or only the write can show that a desktop refuses a setting. An item that would stay pending has status `pending` in a dry run too.

A dry run writes no target file, backup, restore journal, store record or temporary file. It creates no store directory and does not recover an interrupted restore. It lists a restore that stopped early as the live revert would undo it. When a live command could finish such a recovery, the dry run fails with `RESTORE_FAILED` and `error.detail.reason` `recovery_required`, so a client can tell it apart from an unreadable store; the live command finishes the recovery. A streaming dry run emits each item with status `would_revert` and reason `dry_run`.

Older engines ran the real revert when they were sent `--dry-run`. A client checks that `commands.revert.flags` in the capabilities response lists `--dry-run` before it sends the flag, and offers no preview when the flag is absent.

The `results[]` shape was not documented before this section. Its entries named the path `target` and now name it `targetPath`, and the schema version stays `1.0` for that reason: no earlier contract promised the old shape.

### Nothing to revert

When no restore journal exists, or the newest one is already reverted, the command succeeds with `data.dryRun` as the caller passed it, `data.revertedRestoreRunId` as `null`, all counts as `0`, `data.backupLocation` as `null`, `data.results` as `[]` and `data.journalUsed` as `""`. A streaming run still emits the `summary` event, with zero for `total`, `success`, `skipped` and `failed`. The result is the same for a dry run and a live run. A dry run changes nothing on disk. A live run may first finish an interrupted restore's recovery, and it creates the store directories under `state/config-restore/`, and any missing parent of the state directory, when they do not exist. Clients treat a `null` `revertedRestoreRunId` as nothing to undo only when `revertCount`, `pendingCount` and `keptCount` are all `0`.

A restore of files that changed no target writes no journal: each target was as the save has it, the save lacks the file, or the entry failed before it changed anything. `revert` then undoes the restore before it.

A journal that exists but cannot be read, or a logs directory that cannot be listed, stays an error: `RESTORE_FAILED`, for a dry run too. Success then would hide files that the user still needs to recover.

---

## Command: `schedule`

Manages the daily run of Endstate through Windows Task Scheduler, a Linux systemd user timer, or launchd on macOS. It can save what changed on this computer, check the drift from a manifest, or both.
Six subcommands: `set`, `enable`, `disable`, `status`, `run`, `discard-upload`. Additive in schema 1.x.

```powershell
endstate schedule set --save-changes on|off [--json]
endstate schedule enable --manifest ./manifest.jsonc [--interval daily|weekly] [--time HH:MM] [--auto-push] [--backup-id <id>] [--json]
endstate schedule disable [--json]
endstate schedule status [--json]
endstate schedule run [--if-due] [--manifest <path>] [--root <path>] [--state-root <path>] [--json]
endstate schedule discard-upload --artifact-sha256 <sha> --confirm [--root <path>] [--json]
```

### Platform gating

Windows, Linux and macOS support `set`, manual `run`, upload replay, and `discard-upload` independently of native registration. The switch "Save what changed" and the saved `enabled` intent govern manual runs too.
`status` reads saved intent, queue state, and results even when native inspection is unavailable. Other hosts retain `NOT_SUPPORTED` for manual operations.

`features.schedule.supported` advertises shared manual operations. `features.schedule.registration` contains `supported`, `backend`, and optional `reason`, `detail` and `remedy`. `detail` states the cause. `remedy` states the step that makes registration available, and is present only when the person can take that step. A client shows `remedy`, and falls back to `detail` when `remedy` is absent.
Backends are `windows-task-scheduler`, `systemd-user` and `launchd`. Linux registration requires an existing user bus, user manager, and selected directory in `Manager.UnitPath`.
Availability never launches a bus or user manager. The engine uses no cron fallback, system unit, sudo, or lingering change.

The systemd executable parser rejects quotes, backslashes, and control characters in executable paths. Enable reports `INVALID_INTENT` before changing configuration or native registration.
Spaces, dollar signs, and percent signs in executable paths remain literal. Root arguments also preserve quotes, backslashes, and newlines through native escaping.

### `schedule set` response

`--save-changes on` turns "Save what changed" on: the daily run then does what `saves refresh --local-only` does, and `saves refresh` works when a client opens. It is off until somebody has chosen. The drift check and its upload stay as they are.

```json
{ "success": true, "data": { "saveChanges": true, "daily": { "registered": true, "interval": "daily" } } }
```

The switch is stored beside the saves, so every client of the person has the same one. It is stored also when the system cannot start a daily run. Then the answer still has `success` `true`, and `daily` says why. `--save-changes` in `commands.schedule.flags` advertises the command.

| Field of `daily` | Meaning |
|------------------|---------|
| `registered` | Whether the system starts a daily run of Endstate that does what is on, whichever state directory it has. It comes from the system. Absent only with the reason `NOT_KNOWN` |
| `interval` | `daily` or `weekly`. Absent without a daily run |
| `reason?`, `remedy?` | Why not. Absent when nobody wants a daily run. `reason` is one of the [stable reasons](#state-files) or one of the table below. It can also be there with `registered` `true`: the command could not change or remove a daily run that works |

| `reason` | Meaning |
|----------|---------|
| `NOT_REGISTERED` | The system has none, for example because an older engine removed it. With "Save what changed" on, `saves refresh` registers it again, and with the drift check alone `schedule enable`. `remedy` names the right one |
| `NOT_STARTED` | It is there, and somebody turned it off beside Endstate. Only `schedule set --save-changes on` turns it on again |
| `OLDER_PROGRAM` | It starts another engine, and none that knows the switch registered it, or that program is gone. `schedule set --save-changes on` registers the calling engine in its place |
| `STATE_DIRECTORY_UNAVAILABLE` | Its state directory is not there, and no folder above it is there either, as with a drive letter of Windows that is away. Endstate does not test whether it may write there: when only the mount folder of a Linux drive is left, `registered` can be `true` although the run fails. `schedule set --save-changes on` registers it with the state directory of the caller |
| `NOT_KNOWN` | The system did not answer in time. Nothing is said about the daily run, and a later `schedule status` can know it |
| `OWNERSHIP_CONFLICT` | Something else has the name of the daily run. Endstate did not start, change or delete it. `remedy` says what the person can do |
| `OTHER_ACCOUNT` | The daily run belongs to another account of this Windows computer |
| `ACCOUNT_UNKNOWN` | Windows gives the account of the daily run by a name, and cannot say now whose it is. Endstate leaves the task as it is. `remedy` says what the person can do |
| `EXECUTABLE_UNKNOWN`, `CONFIG_READ_FAILED` | The engine does not find its own path, or cannot read the schedule configuration |

**One daily run serves every state directory.** `set` first asks the system for the registered command, and its `--state-root` or `--root` says which state directory it has.

- `on` keeps an existing daily run, with its state directory, time and interval, also a weekly one. When it starts another engine than the calling one and than the one in `switches.json`, the calling engine is registered in its place, with the same state directory, time and interval. When that state directory is gone, the caller's one takes its place. Nobody starts the other program. Without a daily run it registers one at the stored time, else at 09:00.
- `off` removes the daily run, unless the drift check in its state directory is on. When the command does not say which directory that is, or the directory or its settings are gone, the one in `switches.json` and the one of the caller count. When the daily run stays, `daily` is the one of `schedule status`, also with the reason `NOT_STARTED`.
- The program and the state directory in `switches.json` count only while they are there. Else each command works as if they were not noted, and none makes that directory again. The file keeps them, for a drive that comes back.
- Known limit: an older engine that somebody puts at the path in `switches.json` counts as one that saves, because nobody starts it to ask. Its daily run then saves nothing until `schedule enable` registers a newer engine.
- On Windows a task counts as the one of Endstate only with one action, with a full path to a program called `endstate` or to the calling engine, and with exactly the options of the daily run in the order that Endstate writes. The values of `--root` and `--state-root` do not matter. Any other task stays as it is, with `on`, `off`, `enable`, `disable` and `saves refresh`. No command starts the program of a daily run.
- A console can lose letters of a path in the task. It still counts as the one of Endstate, and a new one is written from the values of the calling engine.
- When another command or the daily run itself is at work, `set` waits up to 30 seconds and then gives the reason `LOCK_FAILED`.

An AppImage cannot be started by a daily run (`EPHEMERAL_EXECUTABLE`). With the switch on, a client still saves each time it opens, through `saves refresh`.

A missing or unknown value is `MANIFEST_VALIDATION_ERROR`. A list of switches that cannot be read or written gives the errors of [`saves`](#errors-of-every-saves-command).

### `schedule enable` response

```json
{
  "success": true,
  "data": {
    "enabled": true,
    "manifest": "C:\\manifests\\my-machine.jsonc",
    "interval": "daily",
    "time": "09:00",
    "autoPush": false,
    "taskName": "Endstate\\DriftCheck",
    "root": "C:\\Users\\user\\AppData\\Local\\Endstate"
  }
}
```

Registration is idempotent: `enable` reasserts one task or timer with the current executable and configuration.
An interval other than `daily` and `weekly` fails with `TASK_REGISTRATION_FAILED` and the reason `INVALID_INTENT`, on Windows too, and the earlier schedule stays.
When the saved settings name another engine root that is still there, `enable` and `disable` fail with `OWNERSHIP_CONFLICT` and change nothing: a copy of the settings does not own the daily run. When that root is gone, for example after a person moved the folder of Endstate, both work and take the settings and the daily run over.
The native argument vector is `schedule run --root R --json`. It reads the manifest from saved configuration, so automatic capture can replace the baseline.
The CLI propagates the explicit root into nested verification, capture, and backup operations.

A native scheduler starts the command without the environment of the call that registered it. When that call sets `ENDSTATE_STATE_ROOT`, as the desktop app does, or sets `XDG_STATE_HOME` so that its state directory differs from the default a scheduled run computes, `enable` bakes the absolute path into the vector as `--state-root S`: `schedule run --root R --state-root S --json`.
It also saves the path as `stateRoot` in the schedule configuration, so `status` and `disable` rebuild the same command. The scheduled run sets `ENDSTATE_STATE_ROOT` to `S` for its own invocation, including nested verification, capture, and backup, so it reads and writes the state directory of the registering call.
When the state directory equals that default and `ENDSTATE_STATE_ROOT` is unset, the vector is unchanged. `--state-root` takes an absolute path; a relative path returns `INTERNAL_ERROR`.

On Linux, `enable` refuses to register when `APPDIR` is set and the running executable lies inside it. An AppImage runs from a temporary mount that disappears when the app closes, so a timer that points into it fails on its next trigger.
The refusal returns `NOT_SUPPORTED` with detail `{"phase": "preflight", "reason": "EPHEMERAL_EXECUTABLE", "executable": "<path>"}` and a remediation to install the deb package or the CLI and register the schedule again. It happens before any lock, configuration write, or native change. The capabilities response reports the same refusal as `features.schedule.registration` with `supported` `false` and `reason` `EPHEMERAL_EXECUTABLE`. The engine does not register a copy of the executable instead: that would put a GUI-pinned `endstate` on the person's PATH, could replace their own CLI, and would go stale when the AppImage updates.

Linux generates `endstate-drift-check.service` and `endstate-drift-check.timer` under the selected user unit directory.
The Linux `taskName` is `endstate-drift-check.timer`; Windows retains `Endstate\DriftCheck`.
The timer uses `Persistent=true`. A shared namespace lock serializes fixed unit names before the existing root run lock.
One root owns this registration per user manager. Ownership requires recorded root scope and admitted unit hashes; a marker alone grants no overwrite authority. A daily run that another state directory registered for "Save what changed" alone is taken over by `enable`. One with a drift check of another state directory is an ownership conflict.
Enable persists disabled intent and per-unit recovery evidence before the first native change.
It checkpoints each phase, publishes units atomically, reloads, checks effective identity, activates the timer, and commits enabled intent after native confirmation.
A failed initial configuration write preserves the previous registration. Later failures retain evidence for retry or disable.
Linux runs wait for the root lock, so an immediate persistent catch-up reads committed intent. Windows retains its existing nonblocking run lock.

### `schedule disable` response

```json
{
  "success": true,
  "data": {
    "enabled": false,
    "taskName": "Endstate\\DriftCheck"
  }
}
```

Disable ends the drift check and its upload. While "Save what changed" is on, it stores only that, and the daily run stays registered. Else it removes the daily run:
it removes the Windows task, or stops and disables the owned Linux timer, removes its generated files, and reloads the user manager.
The recorded unit directory governs Linux cleanup after environment changes. Cleanup retains the shared namespace lock file.
A Windows task that is not the one of Endstate produces the same conflict, and `enable` and `disable` then change nothing.
Disable retains configuration, last-run history, pending uploads, and replay evidence. Modified, foreign, symlinked, shadowed, or other-root units produce an ownership conflict.

### `schedule status` response

`capabilities.data.features.schedule.bundleManifestSupported` is additive and
true only when this engine can safely use captured `.endstate`/`.zip` bundle
artifacts as schedule baselines. GUI clients must require it before passing a
bundle to schedule enable; absent means fail closed or retain the older sidecar
path.

```json
{
  "success": true,
  "data": {
    "enabled": true,
    "manifest": "C:\\manifests\\my-machine.jsonc",
    "interval": "daily",
    "time": "09:00",
    "autoPush": false,
    "taskName": "Endstate\\DriftCheck",
    "saveChanges": true,
    "daily": { "registered": true, "interval": "daily" },
    "pendingUpload": { "pending": false },
    "lastRun": {
      "schemaVersion": "1.0",
      "runId": "schedule-20260710-090000",
      "timestampUtc": "2026-07-10T09:00:00Z",
      "status": "completed",
      "verify": {
        "summary": { "total": 10, "pass": 9, "fail": 1 },
        "drifted": [
          { "id": "vscode", "name": "Visual Studio Code", "status": "fail", "reason": "missing" }
        ]
      },
      "autoBackup": null,
      "save": { "status": "saved", "id": "20260710-090000-automatic-0123abcd" },
      "error": null
    }
  }
}
```

`enabled` and `autoPush` speak of the drift check and its upload alone. `saveChanges` is the switch of [`schedule set`](#schedule-set-response), absent until somebody has chosen, and `daily` is as in that answer. When the switch is on, the drift check of the calling client is off, and the daily run has the state directory of another client, `lastRun` and `registration` are those of that daily run. The other fields are always those of the caller.

`pendingUpload` is additive cloud-delivery truth: it exposes `pending`, the
oldest queued artifact SHA-256 when pending, `count` for the durable ordered
local upload queue, and the last stable auto-backup outcome
(`pushed`, `skipped`, `setup_required`, `upload_uncertain`, `auth_required`,
`subscription_required`, `offline`, or `error`) without disclosing a local
artifact path. `lastRun` is `null` when the schedule has
never run. Clients use both fields to distinguish a fresh local baseline
awaiting Cloud delivery from a healthy run. A `lastRun.status` of `running`
means the engine atomically replaced an earlier result after acquiring the
schedule lock but has not reached a terminal write; clients MUST treat it as
non-healthy rather than reusing prior verification truth. Terminal writes use
`completed` or `failed`.

`registration` reports native observations separately from saved `enabled` intent:

| Field | Meaning |
|-------|---------|
| `supported`, `backend`, `reason?`, `detail?` | Native availability and any unavailable reason |
| `stateReason?`, `stateDetail?` | Inspection failure, ownership conflict, override, or saved/native mismatch |
| `enabled?`, `active?`, `nextTriggerUtc?` | Observed timer state and next calendar trigger; absent means unknown |
| `serviceResult?`, `serviceActiveState?`, `serviceExitStatus?` | Native service outcome, independent of the persisted run result |
| `units` | Unit-name map containing path, optional presence/ownership/integrity, SHA256, fragment path, and drop-in paths |

Unknown or failed reads never become false observations. `lastRunError` with code `LAST_RUN_READ_FAILED` distinguishes unreadable results from a never-run state.
The `lastRun` field can be absent when no result exists. A saved run error remains separate from native inspection errors and verification drift.
Status performs no recovery writes. Benign resource, security, environment, and logging drop-ins remain allowed and visible.
An override to owned execution or cadence fields reports `REGISTRATION_OVERRIDDEN`; the engine preserves the policy files. On Linux, status compares the registered command with the command `enable` would write for the caller, including `--state-root` when the caller sets `ENDSTATE_STATE_ROOT` or its `XDG_STATE_HOME` decides a non-default state directory. A timer registered without that argument reports `REGISTRATION_OVERRIDDEN`, and `schedule enable` re-registers it.

### `schedule run` response

`schedule run` does what is on. With "Save what changed" it first does what [`saves refresh --local-only`](#saves-refresh) does. While the drift check is on, it then verifies the registered manifest, and uploads with `autoPush`. A failure of one does not stop the other. When only the switch is on, the run starts no Winget, makes no request to the internet, and leaves the upload queue as it is.

It verifies in-process, writes `state/schedule/last-run.json` atomically, and **exits 0 on drift** (drift is data, not error). When `--json` is passed for manual/debug invocation, the last-run document is returned as the envelope `data`:

```json
{
  "success": true,
  "data": {
    "runId": "schedule-20260710-090000",
    "timestampUtc": "2026-07-10T09:00:00Z",
    "verify": {
      "summary": { "total": 10, "pass": 9, "fail": 1 },
      "drifted": [
        { "id": "vscode", "name": "Visual Studio Code", "status": "fail", "reason": "missing" }
      ]
    },
    "autoBackup": null,
    "save": { "status": "unchanged" },
    "error": null
  }
}
```

`verify` is absent when the drift check is off, and `save` when the switch is off.

| Field of `save` | Meaning |
|-----------------|---------|
| `status` | As in [`saves refresh`](#saves-refresh), or `failed`. A failed save does not change the exit code |
| `reason` | Only with `failed`: `write_failed`, `lock_unavailable`, `saves_damaged`, `saves_newer`, or `apps_not_read` when the installed apps could not be read |
| `id` | The new save. Only with `saved` |

No NDJSON events are emitted by `schedule run` (headless; event contract v1 is untouched).

On Windows the task starts on battery too, and makes up for a time at which the computer was off. A task that an older engine registered gets this with the next `schedule enable` or `schedule set --save-changes on`, and keeps its time and interval. In a console that no other program uses, `schedule run` goes on without a window and the console closes.

**Limit:** Windows has one task for all accounts of a computer, so the daily run works for the account that turned it on first.

**`--if-due`** ends the run at once when another one ended since the last planned time. It then reads only, and the answer is `{"runId": "", "timestampUtc": "", "notDue": true}`. Without any run yet, the time counts from the registration. A run that was cut off does not count. When nobody can read the registration or the last run, the run does its work.

On macOS the daily run is the job `com.substratesystems.endstate.daily` in `~/Library/LaunchAgents`, and `taskName` is that label. It needs no administrator. launchd makes up for a time that the Mac slept through, and not for one at which it was off. So the job also starts at each login, and always with `--if-due`. A weekly run is on Monday. Registration needs the desktop session of the person: without one, `features.schedule.registration` has the reason `SCHEDULER_UNAVAILABLE`. A file of that name that Endstate did not write stays as it is, with `OWNERSHIP_CONFLICT`.

A person can switch the background item off in the system settings of macOS. `daily` of `schedule status` is then `{"registered": false, "reason": "NOT_STARTED", "remedy": "…"}`. `remedy` names the place there. Only the person can allow it again, and Endstate starts nothing against that choice. So `saves refresh` leaves it off, and `schedule set --save-changes on` and `schedule enable` answer with the same reason. The switch itself is stored, and the daily run goes on when the person allows it.

`schedule run` waits at most one hour while another run of Endstate uses the package managers. Then it ends with `PACKAGE_MANAGER_BUSY`. Beside an installer that does not end it ends with [`INSTALLER_RUNNING`](#an-installer-that-does-not-end). It takes the package managers before it writes anything, so `last-run.json` keeps the last result. `schedule enable` and `schedule disable` work during this wait. The run frees the package managers before it uploads.

Nobody sees the daily run, so its drift check has an end of its own. It ends after 30 minutes, and after 2 minutes when another command waits for the package managers. It then has no result, `last-run.json` has the error `PACKAGE_MANAGER_BUSY`, and nothing is uploaded. A save of the same run stays.

### Stable error codes

| Code | Trigger |
|------|---------|
| `NOT_SUPPORTED` | Registration backend unavailable, manual operations unsupported on the host, or `enable` run from an AppImage mount (`reason: EPHEMERAL_EXECUTABLE`) |
| `TASK_REGISTRATION_FAILED` | Native registration failed; detail contains `phase`, `reason`, and `detail`, and `remediation` the step that helps |
| `SCHEDULE_DISABLED` | `schedule run` was invoked while both "Save what changed" and the drift check are off |
| `MANIFEST_VALIDATION_ERROR` | `schedule set` without `on` or `off` |
| `PACKAGE_MANAGER_BUSY` | `schedule run` waited one hour for another run that uses the package managers, and the last result stays. Or the drift check ended without a result, see above. Then this error is in `last-run.json` |
| `INSTALLER_RUNNING` | An installer of `install-updates` or an uninstaller of `rollback --remove-apps` does not end. The last result stays |
| `MANIFEST_NOT_FOUND` | `--manifest` missing or path does not exist |

### State files

The switch, the state directory of the daily run and the program that was registered last are in `switches.json`, in the folder of the [saves](#command-saves). `enabled` in `config.json` stays `false` when only the switch registered the daily run. Both files below are written atomically (temp+rename):

- `state/schedule/config.json` — `{schemaVersion, enabled, manifest, interval, time, autoPush, taskName, root, registeredAt, registration?, pendingUploads?, fallbackManifest?}`. `pendingUploads` is ordered capture history awaiting Cloud delivery; legacy `pendingArtifact` and `pendingSha256` remain mirrored to its first item during the compatibility window.
- `state/schedule/last-run.json` — `{schemaVersion, runId, timestampUtc, status?, verify, autoBackup, save?, error}`. A `running` status is persisted under `run.lock` before verification, capture, or Cloud work; terminal writes replace it with `completed` or `failed`.

Linux `registration` evidence contains `backend`, `ownerRoot`, `unitDir`, `version`, `executable`, `operation`, `phase`, optional `cleanupPhase`, and per-unit `previous`/`desired` hashes.
A phase records an attempted operation; it does not prove completion. Recovery checks each file independently against admitted hashes and rejects any third state.
When the settings with that evidence are gone, units count as the ones of Endstate only if they are byte for byte what Endstate writes for their command, interval, and time.
Stable failure reasons include `INVALID_INTENT`, `CONFIG_WRITE_FAILED`, `OWNERSHIP_CONFLICT`, `OTHER_ACCOUNT`, `ACCOUNT_UNKNOWN`, `REGISTRATION_OVERRIDDEN`, `INSPECTION_FAILED`, and `NATIVE_OPERATION_FAILED`.
Unavailable reasons include `USER_MANAGER_UNAVAILABLE`, `UNIT_NAMESPACE_UNAVAILABLE`, `SCHEDULER_UNAVAILABLE`, `PLATFORM_UNSUPPORTED`, and, on Linux, `EPHEMERAL_EXECUTABLE`. The last takes precedence when `APPDIR` is set and the running executable lies inside it, and `detail` then carries the cause and `remedy` carries the remedy that `enable` returns.

If a legacy singular pending artifact was also the configured local baseline and
is corrupt or absent, the scheduler quarantines it, publishes a fresh local
baseline, and queues that capture before verification continues. It does not
leave future runs pinned to an invalid profile path.

---

## Versioning Rules

### Semantic Versioning

Endstate CLI follows [Semantic Versioning](https://semver.org/):

- **MAJOR:** Breaking changes (including JSON schema breaking changes)
- **MINOR:** New features, backward-compatible
- **PATCH:** Bug fixes, backward-compatible

### Schema Versioning

The JSON schema has its own version (`schemaVersion`) independent of CLI version:

- Schema version uses `MAJOR.MINOR` format
- MAJOR bump = breaking change to JSON structure
- MINOR bump = additive, backward-compatible changes

### Compatibility Matrix

| CLI Version | Schema Version | Notes |
|-------------|----------------|-------|
| 0.x.x | 1.0 | Initial schema |
| 1.0.0 | 1.0 | First stable release |
| 2.0.0 | 2.0 | Breaking schema change (hypothetical) |

---

## GUI Execution Model

### Development Mode

During development, Endstate GUI resolves the CLI from the system PATH:

1. GUI calls `endstate capabilities --json`
2. GUI validates `schemaVersion` is compatible
3. If incompatible, GUI shows clear error and refuses to execute
4. If compatible, GUI proceeds with CLI invocation

### Production Mode

Production builds of Endstate GUI bundle a pinned Endstate binary:

1. GUI ships with a specific Endstate CLI version
2. GUI validates bundled CLI on startup via `capabilities`
3. Version mismatch indicates corrupted installation

### Compatibility Check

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

### Incompatibility Error

When schema versions are incompatible, GUI must display:

```
Endstate CLI Incompatible

The installed Endstate CLI (v0.1.0, schema 1.0) is not compatible
with this version of Endstate GUI (requires schema 2.0).

Please update Endstate CLI or use a compatible GUI version.
```

---

## Design Principles

1. **Thin GUI:** Endstate GUI contains no business logic, no provisioning logic, and makes no assumptions about internal CLI implementation.

2. **CLI as Source of Truth:** All operations are executed by CLI invocation. GUI is purely a presentation layer.

3. **Explicit Versioning:** Both CLI and schema versions are explicit and machine-readable.

4. **Graceful Degradation:** Unknown fields in JSON responses should be ignored by consumers.

5. **Stable Error Codes:** Error codes are stable identifiers that can be used for programmatic handling.
