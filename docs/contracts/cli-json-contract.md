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

`apply`, `capture`, `rebuild`, `restore`, `revert` and `export-config` refuse an option that they cannot follow, because without it the run could do more than the person asked for. The error is `MANIFEST_VALIDATION_ERROR`, its message names the option without its value, and nothing was changed. This holds for an option that the engine does not know, such as a misspelt `--dry-run`, and for `--only`, `--exclude` and `--restore-filter` with a command of these six that does not limit itself by them (`capture --restore-filter` is ignored). `rollback` and `native` refuse every argument that they do not have. Other commands ignore an unknown option, also those that write.

`--dry-run` is refused with the same error by every command that writes and has no dry run: `capture`, `import`, `bootstrap`, `backup`, `account` and `schedule`. For the last three this holds for every subcommand. Commands that only read ignore it.

`--target` belongs to `plan` alone. Every other command refuses it with the same error, because its answer would be about this computer.

An option with a value takes it as the next argument or after an equals sign: `--manifest setup.jsonc` or `--manifest=setup.jsonc`. `rollback` and `native` take only the first form and refuse the other one.

Engines before this version ignored an option that they did not know everywhere, so check `commands.<command>.flags` in `capabilities` before you send a newer option.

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
| `MANIFEST_CHANGED` | `apply --expect-manifest-hash` got another hash than that of the setup file, or the file changed while a preview with `--show-left-out` read it. Nothing was installed or written. With another hash, nothing was looked up either. `detail` has `path`, `expected` and `actual`. Additive in schema 1.x. See *Manifest hash*. |
| `MANIFEST_WRITE_FAILED` | Manifest file could not be written or is empty. For [`saves`](#command-saves), a kept save could not be written |
| `SAVE_NOT_NEWEST`, `SAVE_NOT_KEPT` | [`saves undo`](#command-saves) cannot take back or go back to this save |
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
| `CONFIRMATION_REQUIRED` | `rebuild` was invoked for a live run (restore on, not `--dry-run`) without `--confirm`. Raised before any mutation, so the refusal has no side effects. Additive in schema 1.x. |
| `NOT_SUPPORTED` | The requested operation is not supported on the current platform (e.g. schedule registration without a usable native backend), or the input mode is unsupported (e.g. `rebuild --from <URL>`, or `import --from <source>` for an unrecognised source). Additive in schema 1.x. |
| `TASK_REGISTRATION_FAILED` | Native schedule registration or cleanup failed; detail identifies the stable phase and reason. Additive in schema 1.x. |
| `PACKAGE_MANAGER_BUSY` | `schedule run` waited one hour for another run of Endstate that uses the package managers. The last result stays. Additive in schema 1.x. |
| `INSTALLER_RUNNING` | An installer that `install-updates` started, or the permission window that it opened, is there for ten minutes or longer. The command waits no longer and started nothing. `detail` has `source`, `ref`, `since` (ISO 8601, UTC) and, when it is known, `name`. See [An installer that does not end](#an-installer-that-does-not-end). Additive in schema 1.x. |
| `BACKUP_SETUP_REQUIRED` | Scheduled backup needs an existing Cloud backup row; save the first version manually before automatic delivery can start. Additive in schema 1.x. |
| `ARTIFACT_VERSION_MISMATCH` | Unix bootstrap detected an incomplete or mismatched release. Extract the matching executable and catalogue together. |
| `BACKUP_UPLOAD_UNCERTAIN` | A legacy scheduled create may have reached Cloud but lacks a safe replay key; automatic retry is suppressed. Check Cloud versions, then run `endstate schedule discard-upload --artifact-sha256 <sha> --confirm` to remove that uncertain retry record while retaining its local capture. Additive in schema 1.x. |

### One run of the package managers at a time

Only one run of a user uses the package managers at a time. `capture`, `apply`, `verify`, `plan`, `rebuild`, `restore`, `rollback`, `native`, `schedule run`, `scan`, `updates`, `saves keep`, `saves refresh`, `saves undo` and `install-updates` wait while another run of the same user uses them. This holds for the app, the terminal and the scheduled check, also when they have different state folders.

- A command that waits sends the [`waiting` event](event-contract.md#waiting-event). Without `--events jsonl` it writes one line to stderr, when stderr is a terminal. There is no time limit, except beside an installer that does not end. Until the wait ends, the command has changed nothing, so a client or a person can stop it.
- **No command waits for `updates`.** A command that finds `updates` at work stops it, and starts within two seconds. `updates` itself waits like the others, stops nobody, and lets a waiting command go first.
- `schedule run` waits at most one hour. See [`schedule run` response](#schedule-run-response).
- `restore` waits only when the manifest has something to restore. `plan --target` never waits, because it starts no package manager.
- The lock is the file `package-managers.lock` in `%LOCALAPPDATA%\Endstate` on Windows, and in `~/.local/share/endstate` on Linux and macOS. No setting moves it: not `ENDSTATE_STATE_ROOT`, and no XDG variable. A command that waits also holds `package-managers.wanted` in the same folder, and `updates` ends when it sees that. The system frees both when a process ends, also when the process was killed. Do not delete the files.
- When the engine cannot use `package-managers.lock`, the command goes on without it. When it cannot use `package-managers.wanted`, the command waits until `updates` has ended.

#### An installer that does not end

An installer can run for long, wait for an answer that nobody gives, or go on when somebody ends the run that started it. The free lock then does not say that nothing works. So `install-updates` names its installer in `installer-running.json` beside the lock, from directly before its start, or from the permission window that Endstate opens itself, to its end.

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

The defined warning codes are:

- `optional_driver_unavailable`: an optional driver could not participate; independent available lanes continue. In `capture` it says that the driver is not installed, so nothing is missing. When its list fails, the code is `capture_source_unavailable`.
- `possible_duplicate`: different package drivers report or declare the same qualifying display name. Every entry remains present and independently routed.
- `module_catalog_unavailable` (`capture`): no config module catalog could be reached, so the capture records installed apps but none of their settings. Emitted when no repo root resolves; a catalog that loads but contains no modules is a correctly configured install that matched nothing and does NOT warn, and an unreadable catalog is a hard `CAPTURE_FAILED` rather than a warning. Not emitted under `--sanitize`, which opts out of config modules deliberately.
- `source_inventory_unmapped` (`plan`, `apply`, `verify`): `sourceInventory` packages that nothing explains on this system: no module, package catalogue entry, `leftBehind` note, suggestion or dependency section. The message ends with the package list.
- `source_inventory_dependencies` (`plan`, `apply`, `verify`): `sourceInventory` packages that the capture filed under a library, font or debug section (see `sourceInventorySections`). Other programs pull these in, so the engine does not install them by name. The message ends with the package list. It is advisory: it does not make the outcome `partial`.
- `restore_filter_unknown_module` (`verify`): an entry of `--restore-filter` names no module of the catalog, so it scopes no check. The reserved word `_manifest` is no such entry. The `moduleId` field carries the entry. Entries are checked against the full catalog, not the platform-filtered one. Not emitted when the catalog cannot be loaded or is empty.
- `restore_entries_not_selected` (`plan`, and `apply`, `restore`, `rebuild` with restore enabled): `--restore-filter` left out restore entries that belong to no module of the catalogue. One warning gives their number and the modules that they name, and says that their files stay in the setup and that `_manifest` selects them. For each module with settings of an older save that a restore leaves alone, also a part of one entry, a warning with `moduleId` names them and gives the reason. A run with one of these warnings did not restore everything, also when its status is a success. See *Which restore entries a filter selects*.
- `network_path_not_checked` (`plan`): the manifest has `verify` entries whose `path` or `command` leads to a network share. The message names each of these paths, and `networkPaths` lists them. See *Paths on a network share*.
- `restore_without_module` (`plan`): the file holds restore entries that name no config module, and `apply` with restore on would run them on this system, or on the system of `--target`. One warning gives their number and every destination as the file writes it: the target path, or the registry key and the value name. It never gives the saved value. Additive in schema `1.0`; see **Plan for Another System**.
- `only_settings_left_out` (`plan`, `apply`, `rebuild`): `--only` left out settings that belong to no app of the file, or settings of an older save that a restore leaves alone. The `moduleId` field carries the module to add to `--only`, or the one whose settings stay behind, and is absent when no ID brings them; the message says which it is. Additive in schema `1.0`; see **App-Subset Selection (`--only`)**.
- `home_manager_secrets_not_placed` (`plan`, and `apply`, `rebuild` with restore enabled; Linux and macOS): `homeManager.secrets` names secrets, but this run has no configuration for Home Manager that would place them: no `settings`, `config` or `flake`, and no selected config set that Home Manager places. Nothing of them comes. Not emitted when the filter leaves out `homeManager`. Additive in schema `1.0`.
- `store_source_unavailable`: Store enumeration failed, or gave only a part of its apps, while another selected source produced usable inventory. The save has that part.
- `winget_source_unavailable`: the same for the community source.
- `capture_source_unavailable` (`capture`): a source of installed apps failed, or gave only a part of its list, so apps of it are missing from the save. One warning per source: `driver` names it, and `source` is the `id` of its row in `discovery.sources[]` on Linux. A source that is not installed is no failure and gives none. See **What failed (`capture`)**.
- `settings_not_saved` (`capture`): settings of a module are on this computer, and at least a part of them could not be saved. One warning per module, which `moduleId` names. Additive in schema `1.0`; see **What failed (`capture`)**.
- `store_version_unpinned`: `capture --pin` omitted unreliable exact Store versions; one aggregate warning reports the affected count.
- `uncertain_match` and `uncertain_match_left_out` (`capture --update`): an installed app could be one of the save, or one that the save left out, and nothing proves it. It is not added. `source` and `ref` name it. Additive in schema `1.0`; see **Updating a Save (`capture --update`)**.
- `pinned_version_kept` and `pinned_version_dropped` (`capture --update`): the save holds a version of an app, and this computer has another one or has it from another package manager. The code says what the save has now. `source` and `ref` name the installed app. Additive in schema `1.0`; see **Updating a Save (`capture --update`)**.
- `pin_not_supported` (`capture`; Linux, macOS): `--pin` was given, but Nix, Homebrew and Flatpak cannot install an exact version, so the save holds no `version`. Additive in schema `1.0`; see **Version capture and pinning**.
- `home_manager_collision_check_incomplete` (`apply --dry-run`): the configuration that the engine renders has a recursive declaration or no parent configuration metadata, so preview compared other owners only with the evaluated Home Manager targets. Apply builds the activation and checks its exact files before any settings writer runs. For an input with no parent configuration metadata, neither preview nor apply sees its `dconf.settings` keys. The warning never blocks the preview or changes a row's status. Additive in schema `1.0`.
- `home_manager_not_evaluated` (`apply --dry-run`; for `rebuild --dry-run` in `data.apply.warnings`): the setup brings its own Home Manager configuration (`homeManager.flake` or `homeManager.config`), and the dry run did not evaluate it. So neither the configuration nor the captured settings that go into the same activation were checked against each other or against other owners. Exactly one warning per run, in place of `home_manager_collision_check_incomplete`. It does not come when a filter leaves the configuration out or when the person has a Home Manager configuration of their own. Additive in schema `1.0`.
- `include_outside_setup` (`plan`, also with `--target`; `apply`, `restore`, `rebuild`, `verify`; for `rebuild` in `data.apply.warnings`): an `includes` entry brought at least one file from outside the folder of the setup. The message names each of these files by its full path, also a file that another include names and one that a link in the folder leads to. The files are loaded and count as a part of the setup. Exactly one warning per run. A client that shows a setup before it runs shows this message. Additive in schema `1.0`.
- `backend_setup_required` (`plan`, `apply`, `verify`; Linux): programs need the `nix` backend and it does not work on this host. An apply with `--bootstrap-backends` can set it up. `apply` reports it when neither `--bootstrap-backends` nor `--no-bootstrap` is given. Additive in schema `1.0`; see **One-Time Backend Setup on Linux**.
- `backend_setup_manual` (`plan`, `apply`, `verify`; Linux): the same, on a host where this process cannot run the setup. The message ends with the command for a terminal. Additive in schema `1.0`.
- `backend_setup_cancelled` (`apply`; Linux): the person closed the authorization window. Additive in schema `1.0`.
- `backend_setup_not_authorized` (`apply`; Linux): authorization was refused, or nothing on the host could ask for it. KDE reports a closed window this way too. The message ends with the command for a terminal. Additive in schema `1.0`.
- `backend_setup_blocked` (`apply`; Linux): a staged or downloaded system update comes first; the message says how to finish it. The engine asked for no authorization. Additive in schema `1.0`.
- `backend_setup_failed` (`apply`; Linux): the distribution's repositories did not offer the packages, the setup step failed, or the backend did not answer after it. Additive in schema `1.0`.
- `input_provenance_unavailable` (`capture`): a package, or the Home Manager declaration, was left out because it has no address that a setup file can carry. Either no portable source is known, or Endstate recognises a password or a token in the address (as user information before the host, or in the query or the fragment). It does not recognise a token in the path, or a short one that stands alone before the host. The message names the package or the part of Home Manager and never the address. Of recorded Home Manager settings only the named program, file or field is missing. A plain user name such as `git@` is no login. The capture is then `additiveOnly`.
- `config_secret_scope_conflict` (`capture`): a module's registry capture entry overlaps the module's own secret declaration, so capture skipped that entry and captured the module's other settings. One warning per affected module; `moduleId` names the module, and the same message appears in that module's `configModules[].warnings`. Additive in schema `1.0`.
- `desktop_settings_not_read` (`capture`; Linux): GNOME Shell or Plasma is installed, but the capture runs outside a graphical session (neither `WAYLAND_DISPLAY` nor `DISPLAY` is set), as over ssh or from a TTY, so it holds no desktop settings. A capture from any graphical session, also one of another desktop, does not give it. At most one per capture, and none for a capture with `--only`. Additive in schema `1.0`.
- `setting_conflict` (`apply`, `restore`, `rollback`; Linux): the command first undid an interrupted restore, and kept a desktop setting that changed after it. One warning per setting, which names it. A dry run gives the same warning when a live run would keep the setting. A command that is refused or fails after this recovery names the setting in `error.message` too. On its own it is advisory. The command does not write that setting itself, see "Interrupted restore"; for an inline `restore` entry that would write it, a second warning with this code says that its target is not restored, and holds the cause and the next step. Additive in schema `1.0`.
- `setting_write_failed` (`rollback`): app preferences could not be written back. One warning per app, file and cause; `moduleId` names the app, and the message holds the preferences, the file or registry key, the cause and the next step. When the value changed in the meantime, the code is `setting_conflict`. Additive in schema `1.0`.
- `interrupted_restore_undone` (`apply`, `restore`, `rollback`; for `rebuild` in `data.apply.warnings`): the command first undid what it could of an interrupted restore, and its own results do not list what that changed back. One warning names every file, registry value and desktop setting that has its earlier state again. In a dry run it names the ones that a live run would change back, and says that the preview shows them as they are now. A command that is refused or fails after this recovery says it in `error.message` too, also when the recovery itself stopped part way. It is advisory. Additive in schema `1.0`.
- `restore_stopped_early` (`apply`, `restore`, `rollback`, `revert`; for `rebuild` in `data.apply.warnings`): an earlier restore stopped before it finished. One warning per restore, in the first live command after the stop and in each dry run before it. The message names the run, each target that may be unfinished, and the next step. It also names a registry value that cannot be undone, with the copy of its earlier value, and records that are damaged or of a newer Endstate, with their folder. A command that fails says it in `error.message`. It is advisory; see "Restores that stopped early". Additive in schema `1.0`.
- `recovery_required` (`apply`, `restore`, `rollback`): an interrupted restore that cannot be undone yet holds a target of the command. For an inline `restore` entry (Linux), which was not restored, the message holds the target, the cause and the next step. For an app's preferences, which were not written or not undone, there is one warning per app and interrupted restore: `moduleId` names the app, and the message holds the preferences, the cause and the next step. When the record of an interrupted restore does not say what the restore wrote, every preference waits, and the message names the folder of the record. In a rollback the message also names the packages that stay with the app. Additive in schema `1.0`.

For `plan`, `apply`, and `verify`, `possible_duplicate` is an advisory ownership warning based only on routed, non-manual per-package entries. Two entries qualify when their resolved driver names differ and their non-empty explicit manifest `displayName` values are equal after trimming outer whitespace and case-insensitive comparison. Refs, IDs, versions, inferred or backend-detected labels, substrings, punctuation normalization, and fuzzy similarity are not duplicate evidence. Whole-set realizer and manual entries do not participate.

Warnings follow manifest order. Each later colliding entry produces at most one warning whose `driver` and `ref` identify that later entry. The warning never deduplicates, reroutes, blocks, or changes an item status, reason, action, summary count, generation, rollback owner, or fallback behavior. `apply --only` considers only the selected entries. When there are no warnings, `warnings` is omitted.

`rebootRequired` is a successful item fact, not a warning.

#### Hosted Backup error codes

These codes are produced exclusively by `endstate backup *` and `endstate account *` commands. Their precise HTTP-status mapping is locked in `hosted-backup-contract.md` §7, §11.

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
        "flags": ["--profile", "--out", "--name", "--driver", "--sanitize", "--update", "--include-runtimes", "--include-store-apps", "--exclude-store-apps", "--minimize", "--manifest", "--json", "--events", "--pin", "--only", "--exclude", "--share"]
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
      "profileInspection": true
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

`features.hostedBackup.providerKind` is an additive string with one of two
values: `endstate-cloud` for the normalized managed issuer, or `self-hosted`
for every other effective issuer. Consumers MUST fail closed for managed-only
offers when the field is absent or unrecognized.

---

## Command: `profile inspect`

Inspects one extracted manifest without evaluating the current machine:

```powershell
endstate profile inspect ./manifest.jsonc --json
```

The standard envelope retains `command: "profile"` and schema 1.x. On success, `data` has this shape:

```json
{
  "profile": {
    "name": "workstation",
    "capturedAt": "2026-07-30T12:00:00Z",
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

`profile.name` and `profile.capturedAt` are nullable strings; `manifestVersion` is an integer and `manifestPath` is a string. `capturedAt` uses non-empty manifest `captured`, then sibling metadata `capturedAt`, then null; a conflict can emit a diagnostic warning without changing precedence. All summary values and `capturedEntryCount` are non-negative integers. `apps`, `settingsApps`, `warnings`, `packageRefs`, `moduleIds`, and `candidateAppIds` are always present and non-null.

`apps[]` entries include opaque unique `id` plus raw `manifestAppId`. Before presentation sorting, `id` is `app:<case-folded-manifest-app-id-or-unnamed>:<one-based-occurrence-among-that-case-folded-id-in-resolved-manifest-order>`. `associationStatus` is exactly `included`, `not_in_profile`, `ambiguous`, or `unresolved`. Each owned module selects one verified owner-ref tier: `configCaptures[].sourceInstance.evidence.ref`, successfully verified embedded snapshot refs, then trusted-catalog refs for that already-owned module. The first non-empty tier wins; lower tiers cannot add candidates or override it. Selected refs are trimmed, case-insensitively deduplicated, and sorted. An Apps candidate exactly case-insensitively intersects selected refs: one is included, multiple ambiguous, zero with refs not-in-profile, and no refs unresolved.

`ownerId` is non-null only for included/not-in-profile; `appId` is non-null only for included; `appIncluded` is true iff included; and `candidateAppIds` is the single Apps row `id` for included, sorted Apps row IDs for ambiguous, and empty otherwise. Settings row IDs are `settings:<app-row-id>` for included, `settings:<absent-owner-key>` for not-in-profile, and `settings:module:<canonical-module-key>` for ambiguous/unresolved. An included `ownerId` is its Apps row `id`; an absent-owner key is `package:` plus the complete sorted case-folded selected-ref set joined by `|`, and modules group only when this whole key is identical. Only `included` can make `apps[].hasSettings` true. `included` and `not_in_profile` contribute to `verifiedSettingsAppCount`; `ambiguous` and `unresolved` contribute to `unidentifiedSettingsRowCount`.

Portable settings (top-level `settings[]`, written by `capture --portable`) count as ownership too, in v1 and v2 manifests. Each distinct `(appId, moduleId, id)` adds one to its module's `capturedEntryCount` and its `id` to the row's `settingIds`. The owner refs of such a module are the `refs` values of the manifest app whose `id` equals the setting's `appId`, taken from the unfiltered apps so that a setting for a root-excluded app reads `not_in_profile`; they join the first owner-ref tier with any capture evidence refs, and root `excludeConfigs` does not remove them because apply does not filter portable settings by it. Such a module's candidates are the included Apps rows whose manifest app ID one of its settings names, not the rows whose refs intersect, so two apps that share a ref do not make it `ambiguous`. `settingIds` is sorted, deduplicated and never null; it is empty for a row without portable settings and never carries values.

Ownership canonicalizes module IDs by trimming whitespace, lowercasing for comparison, and stripping one leading `apps.`; it unions and deduplicates all applicable saved-profile sources. V2 sources are `configCaptures[].moduleId` and `legacyConfigLanes[].moduleId`; v1 sources are `restore[].fromModule`, `configModules[]`, sibling `metadata.json.configModulesIncluded[]`, and the first segment after `configs/` in restore `source`. The trusted current catalog can enrich already-owned modules with labels and verified package refs but cannot create ownership or run matchers. Root-only exact `exclude` package refs, of any platform, apply to Apps and root-only `excludeConfigs` to ownership; included exclusions are ignored.

Apps display names use captured app `displayName`, first sorted package ref, then humanized manifest app ID. Settings display names use verified snapshot `displayName`, trusted-catalog `displayName`, associated app `displayName`, first sorted verified package ref, then humanized canonical module key. App package refs include all non-empty trimmed `refs` values, deduplicated and sorted; a settings row's package refs are the sorted union of its contributing modules' selected verified owner refs. For v2, `capturedEntryCount` sums `payloadManifest.length` once per distinct `captureId` (manifest validation guarantees uniqueness; counting deduplicates defensively) and counts restore entries bound to a legacy lane `legacyCaptureId`; for v1 it counts distinct restore entries attributed by `fromModule`, falling back per entry to `configs/<module>/...`. Metadata-only/configModules-only ownership is zero; grouped rows sum without double counting.

Apps/settings rows sort by case-folded display name then row ID; package/module/candidate arrays by case-folded value then original value; warnings by code then message. Each warning has `code`, engine-authored `message`, and `impact`, where impact is exactly `diagnostic` or `inventory_incomplete`.

The command accepts only an extracted manifest path and is read-only. Its includes must be relative `.json`, `.jsonc`, or `.json5` files within the root manifest directory; absolute, extensionless/profile-name, directory, bundle, and escaping includes fail with `MANIFEST_VALIDATION_ERROR` and are never extracted. A missing path is a structured usage failure, never a panic or human-only stdout result. Missing, malformed, and invalid manifests use the existing `MANIFEST_NOT_FOUND`, `MANIFEST_PARSE_ERROR`, and `MANIFEST_VALIDATION_ERROR` errors, respectively.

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

WinGet capture enumerates the built-in `winget` and `msstore` sources concurrently by default. It does not sweep arbitrary configured sources. `--include-store-apps` remains accepted as a deprecated no-op; `--exclude-store-apps` prevents Store access and wins if both flags are supplied. If one selected source fails while the other provides inventory, capture continues with a structured source warning. If the combined selected-source inventory is empty after retry, capture fails even in discovery mode.

A save also has the fields `leftOut`, `readSources`, `unreadApps`, `unreadSettings` and `computerId`: the apps that an option kept out, the sources that the capture read, the apps and the settings that it could not read, and a random ID of this computer. [profile-contract.md](profile-contract.md) defines them. With `--exclude-store-apps` the capture does not ask the Store, so `readSources` has no `msstore`, and `leftOut` names a Store app only when another source reported it. The ID is in the file `computer-id` in `%LOCALAPPDATA%\Endstate`, or `~/.local/share/endstate` on Linux and macOS. No setting and no variable moves that file. Only `capture` creates it. A save without the ID is still a good save, so a file that cannot be read or written fails nothing.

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
| `appsIncluded[].maker` | string | No | Who makes the app |
| `appsIncluded[].icon` | string | No | A PNG of at most 128 pixels on each side, as a data address. All icons of one answer have at most 8 MiB, and the other apps then have none. Only with `--json` |
| `modulesWithoutApp` | array | Yes | Settings modules of this answer that belong to no app of `appsIncluded`: see [Which settings belong to which app](#which-settings-belong-to-which-app) |
| `leftOutModules` | array | No | With `--exclude` only: the modules that left with it, each with `id` and `displayName`. See [Leaving Items Out](#leaving-items-out-capture---exclude) |
| `sourceInventoryCounts` | object | No | Distribution packages recorded in the manifest's `sourceInventory`, as a count per package manager, for example `{"apt": 12}`. Absent when the manifest records none. A capture with no apps can still carry it. |
| `configModules` | array | Yes | Per-module capture results; entries include legacy `wingetRefs` and additive `chocolateyRefs` arrays, and an optional `warnings` array of plain-language messages, for example a skipped registry entry or a setting that is not set on this PC. `status` is `captured`, `skipped` or `error`. Optional `reason` and `byHand`: see [Why settings were not saved](#why-settings-were-not-saved) |
| `configsIncluded` | array | No | Config module IDs bundled in zip |
| `configsSkipped` | array | No | Config module IDs that matched but were skipped |
| `configsCaptureErrors` | array | No | Config capture error descriptions |
| `configModuleMap` | object | Yes | Maps winget package refs to config module IDs (empty `{}` when no mappings) |
| `packageModuleMap` | object | Yes | Maps namespaced `driver:ref` package identities to arrays of config module IDs (empty `{}` when no mappings) |
| `captureWarnings` | array | No | General capture warnings |
| `warnings` | array | No | Structured `CommandWarning` entries. `null` or `[]` on a success means that nothing failed: see [What failed](#what-failed-capture) |
| `configCapture.configSets` | array | No | Per-instance/per-config-set generation provenance and capture results |

`version`, `maker` and `icon` have the values that [`scan`](#command-scan) gives for the same app. An app without an icon is normal and gives no warning. With `--share` and `--sanitize`, no app has a `version`, and an app that only the uninstall list of Windows knows has no `maker` and no `icon`. With `--portable`, no app has any of the three.

#### Why settings were not saved

`configModules[].reason` is a stable code. An entry with status `skipped` or `error` always has one. A `captured` entry has one when a part of its settings was left out, with two exceptions. A file of a script or plug-in folder that `includeGlobs` does not name stays behind without a reason. Files, registry keys and values that the module's `secrets` keep back also leave no reason when the rest was saved; `counts.sensitiveExcludedCount` counts them. When several apply, the entry shows the first one of this table. A new code can be added: a reader that does not know a code shows its general text.

| `reason` | Meaning |
|----------|---------|
| `account_bound` | `--share` leaves these settings out, because they belong to the account of the person who made the file. No failure. |
| `duplicate_settings` | Another module saved settings for the same place, and the file carries those. No failure. |
| `no_restore` | The settings would only be there to copy by hand, and this kind of file does not carry such settings. No failure. |
| `not_readable` | A file, folder or registry value is there and could not be read. |
| `required_file_missing` | A file or registry value that these settings need is not there. |
| `unsafe_location` | The settings are a link, or lie outside the folders that Endstate reads. |
| `version_not_supported` | The version of the app is unknown, or Endstate does not support it. |
| `not_supported` | Endstate cannot save this kind of settings. |
| `withheld` | Every file or value that was left out is kept private. |
| `failed` | Endstate itself failed. `configsCaptureErrors` has the detail. |
| `not_found` | The app has no saved settings on this computer. |

`configModules[].byHand` lists those of the entry's `paths` that nothing in the file restores. The person takes them from the file by hand. The key is absent when Endstate restores all of them. A path counts as restored when a restore entry reads it or its folder, when a registry entry writes each of its values, when it belongs to a config set, or when another saved module restores the place that it comes from.

Neither field holds a path of the computer or the value of a setting.

`configModules[].neverShared` is in every entry. `true` means that a file made with `--share` never holds the files of this module, because they belong to an account, a device or a person (such as the place in f.lux). A capture without `--share` saves them as usual, so an app can say this before anyone shares. An older engine does not send the key, and then the answer is unknown.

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

- On Windows: its package, and `uninstall_list:<key>` for each of its entries in the list of installed software.
- On Linux: each package in which this app was found. An app that the package catalogue knows also has `other:<id>`, with its ID there, which stays when every package manager fails.
- On macOS: its package.

A name that two apps of the computer would have is at neither of them, also when one of the two is not in the save. So a name in two answers means the same app, and `names` can be empty. `--exclude` takes `excludeId`, and not every name of this list.

The key is in every row of an engine with `features.captureNames`.

#### What failed (`capture`)

`data.warnings[]` is the one place that tells what a successful capture could not do, on every system. When it is `null` or empty, every source answered and all settings that Endstate supports were saved. `discovery.sources[]`, `discovery.warnings[]`, `configModules[].reason` and `configsCaptureErrors` still give the details. A client does not have to read them to find a failure.

| `code` | When | Names |
|--------|------|-------|
| `capture_source_unavailable` | A source of installed apps, or the search for settings files, failed or gave only a part of its list. What it did not give is missing from the save. | `driver`: the source, with the words of `sources[]` in `scan`, for example `winget`, `chocolatey`, `uninstall_list`, `flatpak`, `dnf` or `brew`. `source`: on Linux the `id` in `discovery.sources[]`. The search for settings files has only `source`. |
| `winget_source_unavailable`, `store_source_unavailable` | The same for Winget and the Store. | `driver` is `winget`, and `source` is `winget` or `msstore` |
| `capture_app_unreadable` | One app is on the computer, and its source could not read it: a damaged Flatpak or Chocolatey package, or an entry of the uninstall list that Windows does not open. The rest of that source was read. The app is missing from the save. An update that keeps the app in the save does not give this warning, and neither does `--only`. | `driver`: the source, and `ref`: the app there |
| `inventory_union_skipped` | A package manager of Windows does not say which entries of the uninstall list belong to its packages. Apps that only this list knows are missing from the save. | none |
| `settings_not_saved` | A file, folder or registry value of the module is there and could not be read, or a needed one is not there. Or it is a link or lies outside the folders that Endstate reads. Or it holds something that Endstate does not save. Or Endstate itself failed. | `moduleId` |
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

## Command: `plan`

Shows what `apply` would do, and changes nothing. `data.actions` has a row for each app. A row has the package reference in `ref`, the version that the manifest asks for in `version`, and `otherSource` when the package does not come from the standard source of its driver (see *Package sources* under `apply`). Apps can share an `id`: each has its own row, with its own version and source. A row with `standsFor` is for no app of the file (see *Rows that stand for a module*). `data.networkPaths` lists the paths of the warning `network_path_not_checked`, and is absent when there are none. An answer with `--target` has no `restoreEntries` and no `networkPaths` (see *Plan for Another System*).

`plan` describes what `apply` and `rebuild` can do. `restore --dry-run` describes what `restore` does, which can be less: it writes no app preferences and activates no `homeManager` configuration. `--restore-filter` limits `apply`, `rebuild` and `restore` by the same rule. `plan` takes it too, so `plan` and a run with the same `--only` and `--restore-filter` select the same rows. `plan --target` refuses it.

#### Rows that stand for a module

A file can list a module in `configModules` whose app it does not list, for example because the app has no package. When the module is known by a folder, the engine makes a row for it: `driver` is `manual`, `id` is the module ID without its tier, and `displayName` comes from the engine's catalogue. That row has `standsFor`, with the ID of the module:

```json
{ "type": "app", "id": "example-viewer", "ref": "", "driver": "manual", "standsFor": "apps.example-viewer", "displayName": "Example Viewer", "currentStatus": "missing", "plannedAction": "install" }
```

`plan`, `plan --target`, `apply` and `apply --dry-run` have the field in `actions[]`, and `rebuild` in `apply.actions[]`. Every other row, a manual app of the file too, has none, and nothing in a file sets it: a key `standsFor` in an app has no effect. The field is additive in schema `1.0`. `verify` and the events do not have it. An engine without the field lists the same row unmarked.

#### What a restore can write

Two lists together hold what `apply --enable-restore` can write on this system. `data.restoreEntries` has a row for each restore entry, with or without a module, each config set (`configCaptures`), and the `homeManager` configuration. `data.settings[]` is the second list: the app preferences of the manifest (see *Cross-OS Bundles*). They have no row in `restoreEntries`. Each list is absent when it has nothing.

`restoreEntries` comes from the manifest and the catalogue. To confirm the module of an entry, the engine follows the links of its source and the folders of its target on this computer, and for `folder` it looks what kind of file the source is. It reads no content of them, and evaluates no configuration. For a setup in an archive (`.endstate` or `.zip`) every command answers both from the entries of the archive: a source is a folder when the archive has an entry below it. On Windows and macOS only the extracted files settle a source with a `~`, a colon, a letter beyond ASCII, or a name of dots and spaces; such a row has `folder`, unless the archive holds exactly that file. They look up nothing beside the archive. A link beside it is no part of the setup: when one leads a relative source elsewhere, `apply` and `restore`, with or without `--dry-run`, report the entry as `failed` and write nothing for it. A file of the `homeManager` section behind such a link makes `apply` with `--enable-restore` fail with `INSTALL_FAILED`. `rebuild` reads the extracted files and has no such link. A plain file beside the archive with the path of a relative source is still read by `apply` and `restore`; use `rebuild` to restore what the archive holds.

Every command that takes an archive reads the manifest and the metadata that an extraction gives, also when the only entry is named `/manifest.jsonc`, `/metadata.json` or `.\metadata.json`. Each of them refuses an archive in which two entries are its `manifest.jsonc` or its `metadata.json` (`MANIFEST_VALIDATION_ERROR`, in `rebuild` `MANIFEST_PARSE_ERROR`), so what `plan` read is what `rebuild` runs. On Windows they refuse in the same way an archive with a name of only dots and spaces, other than `.` and `..`.

`apply`, `restore` and `rebuild` give the same list, in a preview too. There each row also has `selected`, and the list keeps the rows that `--restore-filter` or `--only` leaves out. `plan` gives `selected` too when it has `--only` or `--restore-filter`. The list is also there without `--enable-restore`. `restore` activates no `homeManager` configuration, so its list has none.

For one file and the same options, `plan` and `apply --dry-run` give the same rows of `restoreEntries`, and the same apps in `actions[]` with the same `driver`, `ref`, `source`, `mapping` and `standsFor`. A row that is skipped has the same `reason` in both. `plan` can order the apps by installer, and the two use their own words for the state of a row that is not skipped: `settings[].status` is `drift` in `plan` and `planned` in the dry run. `apply` refuses an archive that has config sets, with or without `--dry-run`, because it reads them beside the file. Extract the archive first, or use `rebuild`.

`settings[]` keeps nothing that is left out: preferences that `--restore-filter` or `--only` leaves out are absent from it, except with [`--show-left-out`](#rows-that-the-lists-leave-out---show-left-out). `restore` writes no preferences and has no `settings[]`; `rebuild` has it in its `apply` result.

```json
{
  "restoreEntries": [
    { "type": "copy", "target": "/home/user/.config/demo/a.json", "source": "./configs/demo/a.json", "module": "apps.demo" },
    { "type": "copy", "target": "/home/user/.var/app/org.example.Player/config/player/p.conf", "otherTarget": "/home/user/.config/player/p.conf", "source": "./configs/player/p.conf", "module": "apps.player" },
    { "type": "copy", "target": "/home/user/.config/demo/old.json", "source": "./configs/demo/old.json", "claimedModule": "apps.demo" },
    { "type": "copy", "target": "/home/user/.config/demo/themes", "source": "./own/themes", "folder": true },
    { "type": "delete-glob", "target": "/home/user/.cache/demo", "pattern": "*.tmp" },
    { "type": "registry-set", "target": "HKCU\\Software\\Demo\\Theme", "key": "HKCU\\Software\\Demo", "valueName": "Theme", "valueType": "REG_SZ", "data": "dark" },
    { "type": "config-set", "source": "./configs/capture-1", "captureId": "capture-1", "configSetId": "settings", "module": "apps.example" },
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
| `captureId`, `configSetId` | `config-set` only: the identity of the set, as in `configResolutions[]`. |
| `module` | The module that the entry or the config set belongs to, as the engine's catalogue confirms it. For a config set, the catalogue has the module, whose definition decides what is written. For an entry, see *Which restore entries a filter selects*: the module confirms the place that is written, never the content. A `registry-import` entry writes the values that its source file holds. The row does not list them. |
| `claimedModule` | The module that the manifest names, when the catalogue does not confirm it. A row has at most one of `module` and `claimedModule`. A `config-set` row with a `claimedModule` is not restored, because this engine has no definition for it, and `_manifest` does not select it. |
| `selected` | `apply`, `restore`, `rebuild`, and `plan` with `--only` or `--restore-filter`: whether `--restore-filter` and `--only` both select the row. It comes from the lists and the setup, never from what is installed. A captured set of a module that finds its app only by the installed package is not selected when `--only` leaves out each app that has the set, also when `--only` names the module: no run of these lists writes it. `selected` does not say that this run restores. With `--show-left-out` it does: see [there](#rows-that-the-lists-leave-out---show-left-out). |

### Paths on a network share

`plan`, `apply --dry-run` and a restore preview open nothing that lies on another computer, because a lookup contacts the server. It does not matter how the setup writes the place: as a network path, with `..`, as an absolute path, or through a link on the way, for which a junction of Windows counts too. The engine reads only the text of a link. It does not recognise a mapped drive letter of Windows or a network folder that is mounted on Linux or macOS: such a place is read like a local one. These commands answer with the reason `network_path_not_checked`. They also run no code that the setup brings: a dry run does not evaluate `homeManager.flake` or `homeManager.config`, which can fetch from any address (see *Dry run of a configuration of the setup*). `plan --target` looks up no path at all, so it does not use this reason:

- A manual app whose `manual.verifyPath` leads to a share is skipped, in `plan` and in `apply --dry-run`. The `message` names the path. As for any other skipped item, `apply --dry-run` then reports the outcome `partial`.
- A restore entry whose `source` leads to a share, or whose `target` names one, has the status `restored` in `restoreItems[]` and in the `results[]` of `restore`. Its `reason` says that the preview did not compare the files. When the target is on the share, `targetExistedBefore` is `false`, because the preview did not look. A `target` behind a link is refused, as in the run.
- A restore entry whose `source` lies behind a link that cannot be followed, for example one that leads to itself, has the status `failed` and an `error`. A manual app behind such a link counts as not installed.
- `export-config --dry-run` counts an entry whose `target` leads to a share as one that it would export. `validate-export` looks at no source that leads to another share: it reports it in `errors`, whether the entry is `optional` or not. The events of both have the reason.

The relative sources of a setup that lies on a share itself are read as before, also through a link to the same share where the system follows such a link. Windows by default does not follow a link from one network path to another.

A preview does not find out everything. When the source of a `copy` or `registry-import` entry is itself a link to a share, the run refuses it, unless the target already has the same content. `profile list` opens a profile that is itself a link to a share, because a person can keep the profiles there.

`sourceLeadsTo` has the path on the share when a link inside the setup leads there.

An include on a network share is refused in every command with `MANIFEST_VALIDATION_ERROR`, unless the including manifest lies on that share. An include that leads there through a link is refused in the same way, before the engine opens it. `profile inspect` leaves a `metadata.json` that leads to a share unread and warns with `PROFILE_INSPECT_METADATA`; `profile list` shows no name from a `.meta.json` that leads to one.

A `verify` entry whose `path` or `command` leads to a share belongs to no module. `plan` names each such path in the warning `network_path_not_checked` and in `networkPaths`, whatever `--only` and `--restore-filter` select. It is part of [the setup's own part](#the-setups-own-part), so with one of these options `verify` and `rebuild` look at the path only when the filter contains `_manifest`, and otherwise do not list the entry. With `--no-restore` they do not look at it either, and the item has the status `skipped` and the reason `network_path_not_checked`. In every other case they check it. An entry on the share that the manifest itself lies on is no exception.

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

The same file lists exceptions: settings whose restore does harm on the computer that gets them, such as a list of accounts that would replace the one there. They belong to no module. `restoreEntries` gives them with `claimedModule`, a filter without `_manifest` leaves them out, and a warning gives the reason when the module is selected or when nothing else of it is in the setup. The code of the warning is `restore_entries_not_selected`, and `only_settings_left_out` for `--only` without a filter.

An exception can also name a registry key below one that its module still restores, when the module does not capture that key any more, such as the list of the servers that a client trusts. The entry then stays with its module and runs with a filter or `--only`, but it does not write that key and the keys below it. When the saved file has the key, a warning with the `moduleId` of the module names it and gives the reason, in `plan`, `apply`, `restore` and `rebuild`, live and in a dry run. Its code is that of the other exceptions, and one warning names everything of a module that stays behind. `_manifest` does not bring the key back. The warning also names a key when the command cannot look at the saved file. `plan --target` with `--only` names no exception. `warnings` of the result of the entry says it too, when the answer has this result. When the saved file removes a key above it, as in `[-HKEY_CURRENT_USER\Software\Example]`, the entry fails and writes nothing, because Windows would remove the key as well.

An exception with `configSet` names a config set that its module does not have any more. The `configResolutions` row of a saved set of that name has the reason `config_set_missing`, and its `message` says why these settings stay behind. With a filter or `--only` that names the module, the warning of the module gives the reason too.

Without a filter and without `--only` the engine does not ask which module owns an entry: every entry runs.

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

A filter does not limit what the command does about an earlier restore that was interrupted. An interrupted config set is undone first, whatever it wrote (see *Interrupted restore* under `revert`). For inline entries and the module restore of an older bundle no target changes for this: what the interrupted restore wrote stays until `revert`, and the result names it (see *Restores that stopped early*). Then the filter alone decides what the command writes.

---

## Command: `apply`

Executes provisioning plan.

```powershell
endstate apply --manifest ./manifest.jsonc --json
endstate apply --manifest ./manifest.jsonc --dry-run --json
endstate apply --manifest ./manifest.jsonc --only git,vscode --json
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
outside the allowlist keep their prior `install_failed` classification.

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
`config_not_carried` warning names it. For a save without `captureOs`, `plan` gives
the same warning as the dry run of `apply`, also with `--target`. A save whose `captureOs` is another
system brings no files, so the field is absent, and `modules[]` of
`plan --target` names them. When `--only` is active the
list is further restricted to the selected subset. Omitted when empty.

When a manifest has restore entries but none can be attributed to a catalog
module, the field is omitted and a `restore_entries_unattributed` warning is
emitted, so an empty picker is distinguishable from a profile that genuinely
carries no settings.

`entryCount` is additive within schema 1.x.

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

When programs need the backend and it is absent, `plan`, `apply --dry-run`, `apply` without a bootstrap flag and `verify` succeed. They list each of those programs as skipped with the reason `backend_unavailable` (`plan` has it in the additive `actions[].reason`) and add one `backend_setup_required` or `backend_setup_manual` warning. The warning has `driver: "nix"`. Its message gives the number of programs, says that the setup happens once and needs the administrator password, and names no backend product outside a command. When no selected program needs the backend, the result has no such warning.

With `--bootstrap-backends`, `apply` runs one of these setups:

| Host | Setup |
|------|-------|
| Fedora that installs packages | Installs `nix` and `nix-daemon` from the `fedora` and `updates` repositories and enables `nix-daemon.service`. A repeated setup finishes one that stopped half-way. |
| Another Linux system without Nix | Runs the official Determinate installer. |
| A Linux system where Nix did not come from Fedora's packages and its daemon is silent | Enables and starts `nix-daemon.service`. |

The engine runs the setup directly as root, and through `sudo` when its standard input is a terminal. On Fedora without a terminal it makes one call through `pkexec`, which shows the system's authorization window. Any other host needs root or a terminal: the engine starts nothing and reports `backend_setup_manual`.

A setup that does not end with a working backend adds one warning that names the outcome. The run skips the programs that need the backend, continues the other lanes and reports the outcome `partial`. Raw tool output appears only in the `error` event.

Winget is operating-system provided and is never bootstrapped. A Chocolatey reboot-success remains a successful action with `rebootRequired: true`; the field is omitted when false and is not mirrored into `warnings`.

When a selected optional driver remains unavailable, `apply.data.warnings` includes `{"code":"optional_driver_unavailable","message":"...","driver":"chocolatey"}` alongside the visible skipped or failed action. The warning never authorizes fallback and does not replace the action's own status and diagnostic.

When routed package entries qualify for the runtime ownership advisory described under **Command Warnings**, `apply.data.warnings` appends `possible_duplicate` without suppressing either action. This applies equally to dry-run and live results.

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

`resolution` describes source/target compatibility and is exactly `direct`, `migrate`, `incompatible`, `unknown`, or `legacy_unverified`. Application versions are evidence for selecting config generations; they are not a pairwise compatibility result. Stable reasons include `downgrade_unsupported`, `migration_path_missing`, `ambiguous_target_instance`, `ambiguous_generation`, `target_not_detected`, `mapped_target_not_detected`, `mapped_target_incompatible`, `target_collision`, `app_running`, `payload_integrity_failed`, `unsupported_module_schema`, `catalog_module_missing`, `config_set_missing`, `source_generation_unknown`, `source_generation_definition_changed`, `recovery_required`, `restore_filtered`, `restore_not_enabled`, `target_detection_failed`, `staging_validation_failed`, `backup_failed`, `journal_intent_failed`, `commit_failed`, `target_validation_failed`, `journal_completion_failed`, `settings_strategy_unavailable`, `home_manager_import_required`, `home_files_would_be_removed`, `desktop_change_refused`, `setting_conflict`, and `already_up_to_date`.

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

The catalog ships two desktop modules in the `desktop` tier, for Linux only:

| Module | Setting |
|--------|---------|
| `desktop.gnome-clock-show-date` | `gsettings:/org/gnome/desktop/interface/clock-show-date` |
| `desktop.kde-electric-border-maximize` | `kconfig:kwinrc[Windows]ElectricBorderMaximize` |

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
older, unsupported one is skipped that way, and nothing is written. No integer, string
or nested KDE module ships yet.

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
`desktop_schema_unavailable`, and so is a missing description, with the file to install. A target in a file for which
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
state only while no lower layer defines the key. A restored KDE row in apply carries an item warning in
`restoreItems[].warnings` that says KDE applies the value when the program that reads
the file next reloads its configuration or the user logs in again, and names that
program: KWin for `kwinrc`, `kscreenlockerrc`, and `kdeglobals`, and PowerDevil for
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
| `skipped_up_to_date` | The target already has the desired state, so nothing needed to change. An optional `delete-glob` action whose target directory is absent reports this status, because there is nothing to delete. |
| `skipped_missing_source` | An optional input is not included in the saved setup. |
| `failed` | The action could not complete; `error` says why. A required input that the saved setup does not include fails with `error` "The saved setup does not include this required file."; `source` carries the path. |

A `copy` whose source is itself a link, or a folder that holds one, is `failed` in a dry run too, with the `error` of the run, unless a file behind such a link already equals the target. The run then writes nothing for the entry. Every other type reads the file that the link leads to. A link among the folders on the way to a source file is followed.

A dry run decides each outcome before any backup write, so it writes no file under the backup root, and each dry-run item reports `backupCreated: false` and no `backupPath`. The streamed `restore-item` events carry the same statuses with an engine-authored plain-language `message`. In a dry run, that message says what would happen and never claims a restore; `event-contract.md` lists the messages.

If durable journal intent cannot be written, the affected config set is `failed` before mutation with `journal_intent_failed`. A completion-record failure uses `journal_completion_failed`; journal errors are never ignored or represented as successful restore. Before a new restore-capable mutation, an unrecoverable pending intent reports `recovery_required` and prevents all new config mutation. An intent that holds a desktop value prevents only the config sets that share a target with it; see "Desktop settings in a revert".

### Explicit Target Mapping

Apply, standalone restore, and rebuild accept repeatable `--restore-target <captureId>=<targetInstanceId>`. Module-level `--restore-filter` applies first. Malformed mappings, duplicate mappings for one capture ID, and mappings to unknown or non-targetable capture IDs return `INVALID_RESTORE_TARGET` with engine-authored message and remediation before installation or configuration mutation. After final post-install detection, a well-formed mapping to an absent/incompatible target skips only that config set with `mapped_target_not_detected` or `mapped_target_incompatible`; successful installation is not rolled back.

The engine automatically maps only one viable target or one unique exact-version target. Multiple viable side-by-side targets report `unknown` / `ambiguous_target_instance`; no newest-version rule exists.

### App-Subset Selection (`--only`)

`--only <id[,id,...]>` limits `plan`, `apply`, `rebuild` and `verify` to the listed rows. The IDs are those of `actions[]` that `plan` or `apply --dry-run` gives for the same file, `--choices` and target without `--only`: an app of the manifest, an app that a `sourceInventory` package leads to, a module of `configModules` that is found by its folder and not by a package, or a row that is skipped. `plan`, `apply` and `verify` list the same rows. Filtering happens at the manifest level before planning, so every downstream stage (plan generation, driver execution, config-module expansion, restore scoping, verification, event emission, warning generation, and summary counts) behaves as if the manifest contained only what these rows stand for. Omitting `--only` leaves behaviour unchanged.

- Each row keeps the package, state, `reason` and `mapping` that it has without `--only`. An ID selects every row with exactly that ID, and no other row. Rows can share an ID, for example one program from two package managers, so a client offers one choice for all of them.
- **One package for two apps.** Without `--only`, the first row carries the package, and the second is skipped with `duplicate_package` and names the first in `mapping.carriedBy`. When only the second is selected, it carries the package itself. A client that wants both selects both, and shows the second as part of the row that `carriedBy` names.
- **Settings.** Exactly the settings of the selected apps come back: their `settings[]`, and their saved files and values that the catalogue confirms. The file and the catalogue decide which app that is. What is on the computer does not.
- **Which app settings belong to.** To each app that owns the module: by its package, else by its name. **Owners** under [Leaving Items Out](#leaving-items-out-capture---exclude) has the rule. So the settings of a program also come with another channel, language or edition of its package. `plan`, `apply`, `rebuild` and `verify` use this one rule, also for `--restore-filter` and for `modules[].appIds`.
- **Settings of no app.** A desktop setting such as the clock belongs to no app, so `--only` leaves it out unless the list names its module, for example `--only git,desktop.clock`. Each module with settings in the file is a valid ID, and a list can hold only modules. The ID brings the settings and no app. A module that `--restore-filter` names and that no app of the file owns counts as named by `--only`, so a client that has its own list of modules does not have to name them twice. In `settings[]`, a value of a module whose app is not in the run has the status that it has for an app that is not installed. To know the modules, read `restoreModulesAvailable[].id`, or the rows of `modules[]` with empty `appIds`, of a run without `--only`.
- **With `--restore-filter`.** A run writes only what both options select. Both go by the module that the catalogue confirms (see *Which restore entries a filter selects* under `plan`).
- **The setup's own part.** With `--only`, the entries that belong to no module and the whole `homeManager` configuration come only when `--restore-filter` contains `_manifest`: see [The setup's own part](#the-setups-own-part). The word brings nothing else:
  - `--only a --restore-filter _manifest` writes the own part and no settings of `a`, because the filter does not name them. `--only a --restore-filter apps.a,_manifest` writes both.
  - `--only` still needs an ID. An empty or blank value fails with `MANIFEST_VALIDATION_ERROR` with the word too, and changes nothing. To write only the own part, name a module of the file in `--only` and leave it out of the filter, or use `restore --enable-restore --restore-filter _manifest`, which activates no `homeManager` configuration.
- **What stays out is said.** The warning `only_settings_left_out` names in `moduleId` each module of which this run leaves the settings out and that no app of the file owns. Without `moduleId`, it stands for the own part: one warning for its restore entries, one for its `homeManager` configuration. When a filter leaves the own part out, `restore_entries_not_selected` says so instead for the entries. `plan` gives the warnings, and `apply` and `rebuild` give them when restore is on. Settings of an app that is not selected get no warning.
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

**Everything else is as without the option**: `summary`, `plan` (the counts), `outcome`, `warnings[]`, `modules[]`, `homeManager`, the events and the exit code. A left-out row counts nowhere. Without the option the answers are what they were.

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
    { "type": "config-set", "source": "./configs/writer-preferences", "captureId": "writer-preferences", "configSetId": "preferences", "module": "apps.example-writer", "selected": false },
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

Under an active selection, a config module attaches only when **(a)** a selected app matches it by package reference (`matches.winget` / `matches.chocolatey`), or **(b)** the module is named outright. A module matched solely by `matches.pathExists` is never pulled in by a selection: that matcher tests the filesystem without consulting the app list, so including it would attach configs for apps the user did not select.

| Flag | Behavior |
|------|----------|
| `--only <ids>` | App ids not detected on the machine fail the run with `MANIFEST_VALIDATION_ERROR` naming them. Module ids absent from the catalog fail the same way. An empty or blank value is rejected. A selection naming only modules and no apps is rejected — a capture must contain at least one app. |
| `--update` | Combining `--only` with `--update` **adds** the selection to the existing manifest; it never truncates that manifest to the selection. An app of the selection that the manifest already holds gets the values of now, and every other entry stays as it is, field by field. It also brings back an app that the existing manifest left out. An app can be named by its id on this computer or by its id in the existing manifest. The settings files of every other app come from the existing manifest, byte for byte. See [Updating a Save](#updating-a-save-capture---update). |
| `--sanitize` | Unaffected: `--sanitize` already attaches no config modules, so a selection only narrows the app set. |

**The file names the apps that it leaves out.** Without `--share`, a selection is a save for the same person. Its field `leftOut` lists every other app that this capture found, so that a later comparison does not call them new and a later `--update` does not bring them back. With `--update`, the selection adds apps or brings them up to date, and the others stay as they are. For a file that somebody else gets, use `--share`, `--portable` or `--sanitize`: those name none of them.

Counts keep their existing meaning: `totalFound` reports what was detected on the machine (pre-filter), deselected apps are counted in `skipped`, and `totalFound == included + skipped` continues to hold.

On Linux, ordinary discovery also accepts detected settings with a supported
capture action. A selected settings capture can produce an artifact without a
package when the artifact contains useful configuration payload. Presence-only
settings remain visible but cannot satisfy a capture selection.

**An id with a comma.** `--only` splits its value at every comma, in `capture`, `plan`, `apply`, `rebuild` and `verify`. It does not know the `<source>:<ref>` form of `--exclude`, nor `%2C`. On Linux an app id can hold a comma. `capture --only` cannot name such an app: each part is read as an id of its own, so the run fails with `MANIFEST_VALIDATION_ERROR`, or it selects other apps that have these names. To save only a part of the computer without this limit, use `--exclude`.

> **Note.** `data.appsIncluded[].id` carries the package *reference* (e.g. `Git.Git`), which is not the token `--only` matches. Each entry additionally carries `manifestId` (e.g. `git-git`) — the app's id in the written manifest, and the value to pass to `capture --only`, `apply --only`, and `rebuild --only`. Clients building a selection UI for `--only` should use `manifestId`, and for `--exclude` `excludeId`. The field is additive; `id` is unchanged.

### Leaving Items Out (`capture --exclude`)

`capture --exclude <id[,id,...]>` saves everything that the same capture saves without the option, except the named items. An engine that has it lists `--exclude` in `commands.capture.flags`. Check that first: an older engine ignores the flag and saves everything. The value can also follow an equals sign, as in `--exclude=example-notes`.

`data.appsIncluded[].excludeId` and a module `id` from `configModules[]`, `modulesWithoutApp[]` or `moduleIds` of a capture without the option are the values to pass. Each names exactly one thing. The app ids of `--only` work too.

| Token | Leaves out | Keeps |
|-------|------------|-------|
| `<source>:<ref>` | the app with exactly this package on this computer, and what the row below says | as below |
| app id | the app, and the files and preferences of each module of which every owner is left out | the settings that an app in the save also owns |
| module id | the files and preferences of that module | its app |

- **Exact form.** `excludeId` is `<source>:<ref>`, for example `flatpak:org.example.MailNotes`, `winget:Example.Notes` or `msstore:9NBLGGH4NNS1`. A client passes it on as it is and builds none itself: `source` and `id` of a row do not always give it. The value list is split at commas, so in every value `%2C` stands for a comma and `%25` for a percent sign, and `excludeId` is already written that way. An app with the id `Mail, Notes` can therefore be named as `Mail%2C Notes`, or better by its `excludeId`. An engine that gives no `excludeId` does not know this form.
- **Owners.** An app owns the settings of each module that names its package. A package that no module names counts as another channel, language or edition of the package before its last dot: `Example.Notes.Beta` is `Example.Notes`. When no module names the package either way, the app owns the module that has its name or its id, or that declares its name in the list of installed software. A saved preference belongs to its app as well. Nothing else counts, so an app with a similar name owns nothing. A module without an owner leaves only by its own id.
- **Preferences.** A preference whose app is left out, while another owner stays, goes to an owner whose package the module names. A restore gives it to no other app, so without one it leaves with its app.
- **Distribution packages.** A package in `sourceInventory` that a module names has the id of that module without `apps.`, as in `plan` and `settings[].appId`. Every package also has the id `<manager>:<package>`, for example `dnf:example-notes`.
- **Order.** `--exclude` applies after `--only` and after the merge of `--update`. With `--update`, it also takes out an app or a preference that only the existing manifest holds, also an app that the manifest names only in `settings[].appId`. An app that this computer knows under another id than the existing manifest can be named by either id, also when it is not certain that they are one app: then both stay out. What the existing manifest names in `leftOut` stays out too, with its settings, until `--only` names it.
- **Errors.** An id that names no detected app, no catalogue module and nothing in the existing manifest, its `leftOut` included, fails the run with `MANIFEST_VALIDATION_ERROR`, which names the id. An empty value fails the same way. Both happen before anything is written. When nothing is left to save, the run fails with `CAPTURE_FAILED`, writes nothing and leaves an earlier file at `--out` as it is.
- **Other computers.** Leaving out an app or a package sets `additiveOnly: true` in the manifest, so that the shorter list never removes an app elsewhere. Leaving out only modules does not set it.
- **Several.** The option can be repeated. The lists add up.
- **Scheduled saves.** The choice applies to this one run. A scheduled save has no `--exclude`: it captures the whole computer, also what this run left out.
- **Home Manager.** Recorded Home Manager settings of a left-out program are left out too. Recorded references to secrets (`homeManager.secrets`) do not say which program reads them, so any use of `--exclude` leaves them out, with the warning `historical_settings_omitted`, as `--only` does. Endstate cannot look into a recorded configuration of the person's own, so it leaves out all of it, with the warning `historical_settings_omitted`, when a left-out item is a program that Home Manager can set up.

`data.leftOutModules[]` lists the modules that left, sorted by `id`: those that `--exclude` names, and those that left with their app because no app in the save owns them. Each has `id` and `displayName`. It names a module also when this computer has no settings for it. Without `--exclude` the field is absent, and with it, it is always there and can be empty. A module that stays although one of its apps left is not in it, and has the warning `excluded_settings_kept`. The result does not list the apps that were left out. The save does, in `leftOut`, unless it is made with `--share`, `--portable` or `--sanitize`. The counts treat an excluded app like one that `--only` did not select. Two warnings in `data.warnings[]` say what a person might not expect. They name the module in `moduleId`, and the message names the apps:

| `code` | Meaning |
|--------|---------|
| `excluded_settings_kept` | The save holds settings of a left-out app, because an app that stays owns them too. To leave them out as well, add the module id to `--exclude`. |
| `excluded_preferences_left_out` | The preferences of a module left the save although an owner stays, because a restore cannot give them to that owner. |

A program that uses the settings of another one, and that no module knows, loses them when the known program is left out. Show the settings under their app before the file is saved: `plan --target` lists the owners of each module in `modules[].appIds`.

### Updating a Save (`capture --update`)

`capture --update --manifest <file>` compares the save with this computer in the same way as [`scan`](#command-scan), and then brings the save up to date. So a scan of the unchanged computer right after it calls no app `gone`, `new` or `moved`, except one that a warning of that update named, one whose source did not answer the update, and one that `--only` did not name.

| What the comparison says | What the save gets |
|--------------------------|--------------------|
| It is certainly the app of an entry | The entry takes over package, manager, name, uninstall entry and versions together. It keeps its id and the packages of other systems |
| The app is not in the save, and nothing could be it | A new entry |
| The app could be one of the save, and nothing proves it | The entry stays as it was, the app is not added, and the warning `uncertain_match` names both |
| The app could be one that the save left out, and nothing proves it | It stays out with its settings, and the warning `uncertain_match_left_out` names both |
| A source could not read an app of the save that is still there | The entry stays as it was |
| A source did not answer that could know the app | Nothing: an app that such a source could own is not added and stands in `unreadApps`, and an entry from that source stays as it was. `capture_source_unavailable` names the source |

- **To decide.** `--only` with the id of such an app gives its values to the entry that it could be, or adds it when the save left it out. `--exclude` with either id leaves both out.
- **An app that only the uninstall list still knows** keeps the package of its entry, because a setup can still install that.
- **A held version** (`version`) belongs to its package manager. When the app comes from another one now, or has another version, the entry keeps the version that it holds, and the warning `pinned_version_kept` says so. `--pin` holds the installed version instead. `--only` with the id of an app that now comes from another manager takes over the new package without the held version, with the warning `pinned_version_dropped`.
- **Twice in the save.** A save that has one package several times, such as a Nix package with one entry for each version, gets one entry again. The first id stays, and `--exclude` with any of the ids takes out all of them.
- **An app that is not installed any more** stays in the save.
- **A shorter list.** When an installed app is not added because it could be another one, the save gets `additiveOnly: true`.

Each of the four warnings names one app of this computer in `source` and `ref`, with the words of [`seenSource`](profile-contract.md), and its package manager in `driver`. The message names the entry of the save. A daily save repeats the warning until the person decides.

**Settings files with `--only`.** The run reads the settings files of the named apps and modules anew. It takes everything else that a restore writes from the earlier save, with the same content: the files of the other apps, the restore entries that name no app, their checks, and the `homeManager` settings of the other programs.

- **A module that a named app shares with another app** is read anew. When this run gets nothing of it, the files of the earlier save stay.
- **An app whose module `--only` does not attach**, such as one that the catalog knows only by its name, keeps its earlier files. An update without `--only`, or `--only` with the id of the module, reads them.
- **One target from two apps.** The entry of the app that nobody named stays, and the named module reports `duplicate_settings`.
- **The answer** lists only the modules that this run read. The save can hold more.
- **Out with the app.** `--exclude` takes the files of an app out here too.
- **A file for somebody else.** With `--share`, the file holds the settings of the named apps only, and nothing of the others comes from the earlier save. `--sanitize` holds none.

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

A share bundle differs from a self-rebuild bundle in four ways:

| | Self-rebuild bundle | Share bundle |
|---|---|---|
| Collision behavior | restore entries replace the target | entries prefer merging onto the recipient's config |
| Backup | per module declaration | forced on for every entry |
| `metadata.machineName` | the capturing machine | omitted (it identifies the sender) |
| `seenVersion`, `seenSource`, `leftOut`, `readSources`, `unreadApps`, `unreadSettings`, `computerId` | what this computer had, and what the save leaves out | omitted |

Merge preference is decided at capture time and encoded in the bundled restore `type`, so an engine older than this change still merges when applying a newer share bundle.

Retyping is conservative, because a wrong merge silently corrupts a config file while an honest replace is backed up and revertable:

- `copy` becomes `merge-json` only when the staged payload is a strict JSON **object**. JSONC (comments, trailing commas) is rejected by the merge restorer's parser, and arrays or scalars are replaced rather than merged by the deep-merge rule — so a JSON array such as a keybindings file stays `copy`.
- `copy` becomes `merge-ini` only for `.ini` targets, never for git config: INI merging collapses duplicate keys, which git relies on.
- Any other declared type is left alone. A module author who chose `append` or `registry-set` knows something the inspection does not.

`metadata` additionally records `os` (the capture host), `share`, and `name` (from `--name`). All three are additive.

#### Redaction

A share bundle has identity-bearing values removed from its payloads. Self-rebuild bundles are untouched — a rebuild wants full fidelity, including the values this strips.

Three layers apply:

- **Account-bound modules are omitted whole** rather than scrubbed (mail clients, remote-access tools). Each omission appears in `captureWarnings`.
- **A pattern pass** over decoded payloads replaces Windows user-path segments (including escaped `C:\Users\name` and percent-encoded `file:///c%3A/Users/name/...` forms), email addresses, and the capturing hostname.
- **Git config** additionally has `user.name`, `user.email` and `user.signingkey` stripped; ordinary settings are preserved.

`metadata.redaction` reports what happened: per-rule replacement counts, files scanned and changed, and `unscanned` — the payloads that could not be decoded as text. Their contents were neither examined nor altered.

**Known limits, by design.** Redaction does not replace: passwords, tokens and keys; bare usernames outside a path context; licence-key or product-key shapes; paths on drives without a `Users` directory; or anything inside a payload listed in `unscanned`. It does not replace home folder paths of Linux and macOS, or the part of a Windows user name after a space. So a share bundle can still show the user name and the names of folders. A sharer should review the bundle before sending it. These limits are deliberate — patterns aggressive enough to catch them corrupt functional configuration at an unacceptable rate.

### Cross-OS Bundles

The engine reads `captureOs` on a manifest and `os` in bundle metadata. They must agree when both exist.
A foreign capture supplies source package identities and declared preferences. The engine skips foreign paths, version pins, payloads and local checks.
It reports omitted configuration as `config_not_carried`. A bundle cannot include external manifests.
Legacy manifests without a source OS retain their existing handling.

`plan`, `apply`, `verify` and `rebuild` accept `--choices <path>`. This file belongs to the destination.
The following example excludes an application and selects a listed alternative for another.

```json
{"version":1,"target":"linux","apps":{"winget:Example.One":{"skip":true},"winget:Example.Two":{"alternative":"editor"}}}
```

A choice may instead specify `{"allowLossy":true}`. If `mapping.requiresUnfree` is true, the choice also needs `allowUnfree: true` to install the approved Nix attribute.
This permission covers only that package, except that consent on any captured package that one module claims covers the module's other captured packages.
`mapping.requiresUnfree` is absent, and no `allowUnfree` is needed, when the distribution package of that app is already installed.
A skip or alternative excludes both permissions.
A saved alternative that the catalogue has since replaced with a module of the same name uses that module. Any other alternative that the catalogue does not list gives `alternative_not_available`.
Use the exact `mapping.sourceId` and a listed `mapping.suggestions[].id`.
The engine reports `class`, `moduleId`, optional `note`, selected `alternative` and any `reason` on the item mapping.
An exact mapping needs no approval. Reasons include `consent_required`, `alternative_not_available`, `excluded_by_profile`, `conflicting_choices`, `no_package_identity`, `unsupported_on_<os>`, `duplicate_package`, `ambiguous_install` and `conflicting_install_claim`.
Apps that lead to one package on this system share one row that carries it: the first that installs, or, while none does, the first that waits for consent. The others are `skipped` with `duplicate_package`: `mapping.carriedBy` is the `id` of that row, and `mapping.note` says so in words. Consent for any one of them installs the package and makes its row the one that carries it. Apps with different packages, or with none, have a row each.
The engine reports unresolved items under driver `catalog`. Each has the same `reason` in `actions[]` of `plan` and of `apply`.
An unresolved app whose capture recorded no `displayName` takes the display name of its module, else the `name` of its entry in `catalog/app-facts.json`, else its captured package reference. `displayName` is absent only when neither is known.
An unresolved package from `sourceInventory` takes the display name of the module that claims it, else the `name` of its entry in `catalog/app-facts.json`, else the one of its package catalogue entry, else the package name without its manager (`example-tool`, not `apt:example-tool`). `mapping.sourceId` keeps the full identity.
The Linux driver `flatpak` installs in user scope. The host can report `host_provided` through the local package manager. The item's driver is then the source that provides the app: `flatpak`, or the package manager (`apt`, `dnf`, `pacman`, `zypper`).
A `sourceInventory` package that no module claims can still resolve through a package catalogue entry (`catalog/packages/*.jsonc`) whose `aliases` name it. The plan then shows an exact Nix install with an empty `moduleId`.
A `sourceInventory` package that a lossy or unfree module claims is `skipped` with reason `consent_required` or `unfree_consent_required`, once per module, until the choices give any package of that module `allowLossy` or `allowUnfree`. Consent on one package of the module then installs the module once.
A package or app with only a counterpart is `skipped` with reason `unsupported_on_<os>` and lists the counterparts in `mapping.suggestions[]`. Selecting one in the choices (`alternative`, using the package's `mapping.sourceId`) installs it as a `lossy` mapping. When neither a module nor the `leftBehind` list explains the skip, the engine supplies a generic note that says the person can name a suggestion in the choices or leave it out. Whatever the note's source, the engine appends which suggestions install through PackageKit and need an administrator step.
A package that the capture filed under a library, font or debug section (`sourceInventorySections`: `libs`, `oldlibs`, `libdevel`, `fonts`, `debug`, with any archive-area prefix such as `universe/` ignored) and that nothing else maps is a dependency: the plan lists it in one `source_inventory_dependencies` warning and does not list it in `source_inventory_unmapped`. The section decides, never the package name, and any mapping, module claim, suggestion or `leftBehind` note for the package wins over it.
The Endstate desktop app (`apps.endstate`) has no install on Linux or macOS, because it does not install through a package source there yet. A plan reports it `skipped` with reason `unsupported_on_<os>` and a note that the engine already runs the plan. It never reports the app `present`.
The `leftBehind` list in `catalog/alternatives.json` gives a note for a source package that the catalogue leaves on its source OS and that no module explains, such as a background service or a driver. An entry can be for each of the three systems. A module's own unsupported note wins over the list. The plan reports that package as `skipped` with reason `unsupported_on_<os>` and the note as `mapping.note`. A distribution package from `sourceInventory` is then not listed in `source_inventory_unmapped`. Each note says what happens to the app, then why, then what the person does.
Endstate never enables a service or adds a repository for a suggestion. A suggestion that runs a service says so in its note and names the line the person runs to start it. A suggestion that installs through PackageKit needs an administrator step that the person approves separately, and the skipped row's note says so before the person chooses it.
A Nix item can report `not_found`, `unfree`, `broken`, `insecure`, `unavailable`, `eval_failed` or `source_unreadable`. `apply` checks each package source by itself, in a pure evaluation, and no answer costs an app of another source:
- `source_unreadable`: Nix cannot read the package source, the engine's own included. Each app of that source fails, and its `message` names the source. One warning `source_unreadable` for each such source has the source in `source` and Nix's own text in `message`. Nix does not tell a source that did not answer from one that holds no usable flake, so the warning names both.
- `eval_failed`: the source can be read, but the evaluation of this package fails, for example because something that the package needs cannot be fetched. The other apps of the source install.

Only when Nix itself does not work, or gives no usable answer, does the run have the warning `availability_check_failed`. Every package then goes to the install, which reports the cause.

When the module catalog cannot be reached or loaded and the manifest holds an app with a reference for another system only, or a `sourceInventory` and no app with a reference for this system, `plan`, `apply` and `verify` fail with `MODULE_CATALOG_UNAVAILABLE` instead of skipping every app. A manifest whose apps all have a reference for this system keeps working without a catalog, and its `sourceInventory` is reported unmapped.
Warnings include `source_inventory_unmapped`, `source_inventory_dependencies`, `module_catalog_unavailable`, `host_check_unavailable`, `availability_check_failed`, `source_unreadable`, `other_copy_installed`, `two_copies_installed`, `capture_source_unavailable` and `app_facts_unreadable`.
Invalid platform mappings report `invalid_platform`. Conflicting catalogue claims report `conflicting_install_claim`.

Plan and apply return `settings[]` with `appId`, `moduleId`, `id`, `class`, `status` and optional `reason`.
A module gives each preference a type: `integer` with bounds, `boolean`, `choice` (one word from the `values` that the module lists), `default-handler` or `direct-playback`. The manifest carries a `choice` as a JSON string. An INI file holds the word without quotes, and a byte order mark at the start of an INI file stays.
A settings file with a value outside the type, such as an unlisted word or an object where a word belongs, reports `setting_unreadable` for that preference: capture warns and apply fails the item without a write. A manifest value outside the local module's type reports `invalid_setting` and is not written. An integer with a fraction of zeros, such as `16.0`, is read as that integer. A setting ID that the local catalogue does not declare reports `skipped` with `setting_unavailable`; the rest of the transfer goes on.
`capture --update` keeps the earlier value of a preference only when it read nothing for it: no installed copy of the app is one whose file it can place, the installed version is too old for the file, the app has yet to move its older settings file, there is no settings file (`settings_file_missing`), the file could not be opened or parsed, or the settings catalogue could not be loaded. A missing key, a value outside the type and a file that holds no settings (no bytes, comments only, `null` or `[]`) drop the earlier value. So does a preference that the module no longer places on this system, which capture reports as `setting_unavailable`. One warning per module and cause names the app, says whether the transfer keeps the earlier values and says what to do.
The format `libreoffice-xcu` is the file `registrymodifications.xcu` of LibreOffice, and no other XML. The engine reads and writes only an `item` with `oor:path` that holds one `prop` with `oor:name` and `oor:op="fuse"` and one plain `value`, for a `boolean` or an `integer`. It passes over the other shapes that LibreOffice writes and keeps every other byte. A file that it does not understand as a whole reports `setting_unreadable` for all preferences of the app: a DOCTYPE, another entity than the five of XML, another namespace, a doubled property, a finalized or mandatory item, a value that is not of its type, or another shape at the place of a preference. For such a file the messages of capture, `plan`, `apply`, `verify` and undo add that one start and close of LibreOffice can write the file anew, that a setting that LibreOffice cannot read is lost then, and what to do after that. A value outside the bounds stays behind alone, with the same reason and without that advice. When there is no file, apply creates one only for a distribution package on Linux, where LibreOffice takes it over on its first start. On Windows, for the Flatpak and for the Nix package it creates none: `plan`, `apply` and `verify` report each preference as `skipped` with reason `app_migration_pending`, and `plan` and `apply` add one warning with that code and the `moduleId`, which says to start LibreOffice once, close it and run again. On Linux the warning names the copy that is meant and gives the command that starts the Flatpak, because another copy keeps another file. While LibreOffice is not installed yet, `plan` and `apply --dry-run` say that apply installs it first and do not ask for a start.
The engine sees only that file. A value that the installation, an extension, a Windows policy or dconf sets or locks is out of its sight: `apply` reports `applied`, LibreOffice ignores the value and can drop it when it writes the file. When the file does not hold a preference, `verify` fails it with reason `config_drift` and a `message`, which says that LibreOffice dropped a value that Endstate wrote because the app or an administrator has its own, or that it was reset, and that the engine cannot see another value. A module can name only listed preferences of LibreOffice's configuration, each a group and a property. Security, trusted places, macros and passwords are refused, and `portableSettingsRequireAppClosed` is required.
Apply puts a key that it adds on its own line in the file's indentation and leaves a file written on one line that way. Undo of an otherwise unchanged file gives back its earlier bytes, and removes a file that apply created. In an INI file that changed after apply, undo removes a section header only when apply added it and the section is empty.
A target names its place with a format: `jsonc`, `ini`, `kconfig`, `registry-string` or `registry-dword`. In `ini` and `kconfig`, a target without `section` names a key before the first section header, or in a file without any; it never matches the same name in a section, and an added key goes to the first line of the file.
`kconfig` is the INI form of KDE's KConfig. It also knows nested groups (`[a][b]`), locked groups and files (`[$i]`), marked keys (`key[$e]`, `key[$i]`, `key[$d]`) and translated keys (`key[de]`), and refuses a file with any other line as `setting_unreadable`. A preference whose own key is marked or translated, or whose group or file is locked, is not carried and not written: capture, plan and apply report `setting_unreadable`, and the message of capture says that Endstate does not carry the value. Marks on other keys stay in the file and stop nothing. A key or a group that is there twice makes the file unreadable. For a file that is not understood as a whole, the messages of capture, `plan`, `apply`, `verify` and undo say that one start and close of the app can write it anew, that a setting that the app cannot read is lost then, and what to do after that. They name the copy to start; undo names it only for the Flatpak. For a marked, locked or out-of-bounds value they do not ask for a start.
When there is no `kconfig` file, apply creates one only for a distribution package on Linux, which a run with Krita has shown. On Windows and for the Flatpak it creates none: `plan`, `apply` and `verify` report each preference as `skipped` with reason `app_migration_pending`, and the warnings of `plan` and `apply` are those of `libreoffice-xcu`: they name the copy to start and, before the app is installed, ask for no start. `two_copies_installed` also comes while these preferences wait.
The `vscode`, `vscodium`, `cursor`, `zed`, `flameshot`, `keepassxc`, `obs-studio`, `vlc`, `audacity`, `libreoffice` and `krita` modules list their preferences under `portableSettings`, with their types and words. These modules declare no macOS platform, so a transfer carries none of these preferences to or from macOS.
A module names under `portableSettingsOlderFiles` the older file that its app still moves into a settings file, as `{ "file", "section", "key", "below" }`. With `section`, `key` and `below`, the app moves the file only while that number in it is above zero and below `below`; without them it always does. `obs-studio` names `global.ini` for `user.ini` with the version that OBS Studio writes there, and `keepassxc` names the file in `AppData/Local` for the one in `AppData/Roaming`.
A module names under `portableSettingsSince` the first version of its app that reads the settings file; `obs-studio` names 31 and `audacity` names 4. When the installed version is older, capture, `plan` and `apply` leave the app's preferences alone with reason `app_version_unsupported` and one warning with that code and the `moduleId`. It names the installed version, the version that the preferences need and, for a distribution package, the Flatpak. The version comes from winget, the distribution's package manager or Flatpak; one without a number counts as new enough.
While the older file waits for that move and the settings file is not there, the engine creates nothing and reads nothing from it. `apply`, `plan` and `verify` report each preference as `skipped` with reason `app_migration_pending`, capture keeps any earlier value, and `apply`, `plan` and `capture` add one `app_migration_pending` warning with the `moduleId`, which says to start the current version of the app once, close it and run again; it names the version of `portableSettingsSince` when the module has one. An app that has neither file gets its preferences at once, except LibreOffice on Windows, as a Flatpak and as a Nix package, and Krita on Windows and as a Flatpak, which have to make their file themselves.

On Linux a module names the settings file of the app's Flatpak, and the engine finds the file of another copy from it: the same path below `$XDG_CONFIG_HOME` or `~/.config`. The Flatpak's file is used when the Flatpak is installed, also beside another copy, or when the run installs it. The other file is used when only a distribution package that the module's `equivalents` name is installed, or the module's Nix package. The names in the module on the destination count, whatever system the capture comes from.
Preferences follow the outcome of the install step: an app that is still missing, because Flatpak is missing or the install failed, gets none. Whole-file restore entries of a capture without a source OS do the same for an app that its module installs as a Flatpak. They go to the copy that is there; without one, their configuration resolution is `skipped` with reason `target_not_detected`. This also holds for an app that is not in the run, for example because the bundle does not list it: the host check then looks for its copies too. When the choices skip the app or `--only` leaves it out, its files stay out with reason `restore_filtered`, whatever copy is there.
One `two_copies_installed` warning with the `moduleId` names an app that is there from two sources. `apply` gives it when it installed the Flatpak beside another copy or wrote preferences to the Flatpak, and says that Endstate writes preferences only there when the run writes any or when they wait. It also gives it when the preferences of any app wait for its Flatpak to make its settings file. `plan` and `apply --dry-run` say what will happen and give the key for `"skip": true` in the choices, which leaves the app and its preferences out. Capture gives it when the Flatpak and a distribution or Nix package both have a settings file, because the transfer carries the Flatpak's values only.
Endstate does not manage a snap, a program in a Nix profile or a vendor's folder. It neither reads nor writes their preferences, and they hold nothing back: `apply` installs the Flatpak beside such a copy, writes the preferences there and leaves the other copy alone. The module names these copies under `platforms.linux.otherCopies` as `{ "snap", "nix", "folder" }`, which only gives `two_copies_installed` the name of the copy.
A transfer can carry a package name that the module does not list, such as `code` on Arch, which can be another program. When the host has that package and not the Flatpak, `plan`, `apply` and `verify` report the app `host_provided` and its preferences `setting_owner_unavailable`, and `apply` writes neither preferences nor whole files. `plan` and `apply` add one `other_copy_installed` warning with the `moduleId`, which names the package and gives the command that installs the Flatpak.
`host_check_unavailable` also reports a package query or a Flatpak query that failed instead of saying that an app is absent. The warning gives the tool's message and says that a copy could not be ruled out. `apply` still installs each app that it could not find, and an unfree app that it could not find still needs consent. Capture reads no preferences of an app whose copy it cannot tell for that reason, and says so in a `setting_owner_unavailable` warning. When the package query fails and the Flatpak is there, capture reads the Flatpak's preferences and gives `host_check_unavailable`.
Capture warns `setting_owner_unavailable` once per module when an app is installed and its copy is not one that the module names, or when the Flatpak apps could not be listed. With `--update` it also warns when the app was not found or was outside `--only` or `--drivers` and the transfer keeps its earlier values. When both the Flatpak and a distribution package are installed, capture reads the one that has a settings file, and the Flatpak when both or neither have one. A default URL handler belongs to no copy, so capture reads it for any of them.
On Windows an app can be in the list of installed software without a package that winget knows. When its name there matches a module and no package does, capture reads nothing and warns `app_identity_unavailable` once per module, because a name is no proof of the app. A capture with `--only` does not warn.
The `equivalents` of `vscode`, `vscodium`, `cursor`, `zed`, `keepassxc`, `flameshot`, `obs-studio`, `libreoffice` and `krita` name their distribution packages where one exists, so apply installs no second copy beside such a package. An AppImage or an app that was unpacked from a vendor download leaves no sign that Endstate can look for, so apply installs its own copy beside it without a warning.
When undo cannot open or parse a settings file, it leaves that app's preferences alone: they report `skipped` with reason `setting_unreadable`, and one warning with that code names the app and the preference. The other preferences and the run's packages are undone, the undo returns `ROLLBACK_FAILED` and the run stays open, so the same undo finishes once the file can be read. When `XDG_CONFIG_HOME` is another directory than it was for that run, undo does the same with reason `settings_file_moved`. When the catalogue no longer places the preference where the run wrote it, no later undo could succeed: the preference reports `kept` with reason `setting_target_changed`, one warning with that code says that the value stays, the run's apps stay and the run closes. An undo record of v2.36.0 or earlier does not name the configuration directory, so for it both cases close the run in this way. An undo that runs again on an open run leaves alone what an earlier undo gave back, and `settings[]` does not list it. A file that parses and holds another value was changed by the person: that value stays, and the run closes.
A module sets `portableSettingsRequireAppClosed` when its app holds its settings in memory and writes the whole file, so that a value written while it runs is lost; `obs-studio`, `vlc`, `libreoffice` and `krita` set it. While that app runs, apply writes none of its preferences: each one that differs reports `skipped` with reason `app_running`, the outcome is `partial`, and one `app_running` warning with the `moduleId` says to close the app and apply again. `plan` and `apply --dry-run` report the same. Undo reports the app's preferences in the same way, reverts the preferences of other apps, removes no apps of the run and says so in the warning, returns `ROLLBACK_FAILED` and keeps the run open, so the same undo finishes after the app is closed. The check reads the module's `matches.exe` for Windows and `platforms.linux.matches.exe` for Linux, where the host's process list also holds a Flatpak's processes. When the process list cannot be read, `plan`, `apply` and undo do the same with reason and warning code `process_observation_failed`, and the warning gives a next step. `verify` reads the file as it is at that moment, so it does not show that an app which was running will not write over it when it exits. Flameshot and KeePassXC have no check, because Qt merges the keys that an app did not change into the file.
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
A setting with a pending change that was left alone because restore is off (`restore_disabled`), and an app, an app's settings or a source package that the choices excluded (`excluded_by_profile`), are the requested state, so they keep the outcome `complete`. An excluded source package appears as a skipped action row with its `sourceId`. Any other skipped item, any failure and the warnings `config_not_carried`, `source_inventory_unmapped`, `profile_path_unavailable`, `profile_path_conflict` and `recovery_required` give `partial`. A config set with status `failed`, `rolled_back` or `rollback_failed` gives `partial`. So does a `skipped` one, unless its reason is `already_up_to_date`, `restore_filtered` or `restore_not_enabled`, or only apps that the choices excluded use its module. A `skipped` set with a `null` reason was already up to date, except for optional files that the bundle does not hold, so it keeps `complete`. A captured setting of a desktop that this computer does not run cannot be restored and gives `partial`; `--restore-filter` leaves its module out. The same rules turn the `preview` of a dry run into `partial`, with one exception: `target_not_detected` does not count in a dry run for the module of an app that the same run would install, because the app is not there to be found yet. In a live run it counts. An inline `restore` entry that fails gives `partial` too. `rebuild` carries the outcome in `apply.outcome`; `restore` has no `outcome`, so a client reads the `status` of its `configResolutions[]` and `results[]`. The warnings `source_inventory_dependencies`, `setting_conflict` and `interrupted_restore_undone` are advisory and leave the outcome `complete`. The warning `user_bin_not_on_path` only advises the person how to reach the managed commands: it stays in `warnings` and leaves the outcome `complete` when everything installed and nothing failed.
`verify --no-restore` mirrors an apply that left restore off: a portable setting that differs reports `skipped` with reason `restore_disabled`, each captured configuration and the Home Manager check report `skipped` with reason `restore_not_enabled`, and a matching setting still passes. `verify --restore-filter <expr>` checks only the selected modules, and the Home Manager check runs only when the filter contains `_manifest`. `rebuild` passes both to its own verify. A verify without these flags checks the whole profile. `--restore-filter` and `--only` limit the entries of the manifest's `verify` too: those of a module come with the module, and every other one only when the filter contains `_manifest` (see [The setup's own part](#the-setups-own-part)). `--no-restore` limits only the checks that the engine derives from a restore. An entry of `verify` for a file that a restore writes is still checked, because the engine cannot tell which entries depend on the restore. The only exception is an entry whose path leads to a network share (see *Paths on a network share* under `plan`).
A live apply returns `stateRunId`. A run with no changes may have no generation to undo.
Use `rollback --run-id <stateRunId> --enable-restore --dry-run` to preview the latest outstanding run.
Use `--confirm` in place of `--dry-run` to restore previous values and undo recorded package changes.
This undoes the run's app preferences and packages only. Whole files, registry values of a config set and desktop settings are undone by `revert`, which needs no run ID: it undoes the newest restore. After a run that did both, use both commands. Undo the newest run first, and within one run use `rollback` before `revert`, because a preference can be in a file that the run also restored.
Undo keeps a preference that changed after apply, and reports it as `kept` with reason `setting_conflict`.
A changed value, a settings file replaced by a link, a non-regular or oversized file, and a removed catalogue entry or target count as changes.
It then keeps the run's installed apps, reports the `packages_kept` warning, reverts the run's other preferences and closes the run.
On the Nix lane the kept apps stay in the current profile generation; a later `rollback --to` an older generation removes them.
Undo refuses with `ROLLBACK_FAILED` and changes nothing when the app catalogue does not load or is empty; the same undo works once the catalogue loads. A preference that cannot be read, or that an interrupted restore holds, does not refuse it: that preference waits, as described above, and the run stays open.
Driver rollback may leave dependencies installed.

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
- `outcome` is absent when only a note explains the app, and for the reasons `excluded_by_profile`, `conflicting_choices`, `alternative_not_available`, `duplicate_package`, `ambiguous_install`, `conflicting_install_claim` and every `native_` reason except `native_preview_required`. A client then shows the reason in plain words, and after it the note. It shows the note alone only for `unsupported_on_<os>`.
- A client that does not know a code treats it as absent.
- `mapping.suggestions[].installed` is `true` when this computer already has the suggestion. `plan` looks for it as it looks for the apps of the file, also for a distribution package of the same program. The app stays `skipped` until somebody chooses, and choosing a suggestion that is here installs no second copy. The field is never `false`: without it, Endstate did not find the suggestion or could not look. `apply`, `verify` and `plan --target` never send it.
- An app without any package name now has a `mapping` too, with class `unsupported`, reason `no_package_identity` and the outcome `unknown`.

`mapping.facts` holds short texts about the app, and `mapping.suggestions[].facts` about a suggestion for this app. Each text is optional: `what` says what the app is, `lose` what the person loses, `need` what it needs, `do` what the person does and `risk` what can go wrong. The engine never makes up a missing text. `mapping.note` and the note of a suggestion stay complete, so a client can always show them. After the choice of a suggestion, `mapping.facts` keeps only `what`. The texts beside a statement of the catalogue show only when `outcome` is that statement.

The texts and the statements come from `catalog/app-facts.json`. They never change what installs. The engine leaves out an entry that it cannot read, or the whole file, and says so in one `app_facts_unreadable` warning, which leaves the outcome of `apply` as it is. A missing file gives no warning. A result never carries the sources of the texts.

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
    { "moduleId": "apps.example-notes", "displayName": "Example Notes", "appIds": ["example-notes"], "files": "stays" }
  ],
  "warnings": [
    { "code": "config_not_carried", "message": "Local configuration and checks not carried to this system." }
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

| `files` | Meaning |
|---------|---------|
| `restored` | Its restore entries run there, when restore is on. `byHand` in the capture result names the exceptions |
| `by_hand` | Nothing restores them. The person can take them from the file |
| `stays` | Whole files do not go to another system |
| `unknown` | It depends on the other computer, or the file does not say: a config set, files that need an installed copy of an app that does not install, a file that names no source system, or an older file that does not name the modules of its restore entries |

A preference with status `drift` arrives there when restore is on, also when its app has to be installed first. Every other row has the `reason` that `plan` gives there.

These fields come with and without `--target`:

- `unmapped`: the `sourceInventory` packages that nothing explains, those of the `source_inventory_unmapped` warning.
- `dependencies`: the `sourceInventory` packages that other programs pull in, those of the `source_inventory_dependencies` warning.
- A row with `driver: "manual"` for an app with `manual.verifyPath` and no package for the system, on every system. The `driver` that the file gives the app does not count, and `apply` and `verify` report the app the same way. `plannedAction` is `install` when the path is absent; the person installs that app. With `--target` the engine does not look for the path and counts it as absent. A file from another system gives no such row.

`plan --target` does not show a restore entry that names a real module but writes to another place, nor a `homeManager` block. `plan` without the option has both in `restoreEntries`. An app whose settings alone are in the file has a row in both only when its module is known by a folder and the file comes from that system (see *Rows that stand for a module*).

### Convergence (`--prune`)

`apply --prune` converges the engine-managed set to *exactly* the manifest: after the install phase it removes installed-but-undeclared packages ("drift") in one atomic generation switch. Convergence is realizer-only (Nix on Linux/macOS); Winget and Chocolatey driver lanes refuse with `CONVERGENCE_UNSUPPORTED`, changing nothing. Package-stage only: prune never touches configuration restore, `state/backups/`, or the revert journal.

| Flag | Behavior |
|------|----------|
| `--prune` | After install, remove installed-but-undeclared packages. Destructive, so it requires `--confirm` (or `--dry-run`). |
| `--confirm` | Required to execute the prune. Without it (and without `--dry-run`) the command refuses with `INTERNAL_ERROR` and removes nothing — the install-phase results stand. |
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
| `--confirm` | Required to execute the re-pin. Without it (and without `--dry-run`) the command refuses with `INTERNAL_ERROR` and reinstalls nothing — the install-phase results stand. |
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
- `homeManager.config` is a path (resolved relative to the manifest) to a `home.nix` the engine **wraps in a generated flake** before activating it through this same stage — so the user supplies only their configuration, never the flake, inputs, pinning, identity, or activation wiring.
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
`target_collision`, and the activation does not run. An unreadable built tree, or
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
the pinned inputs of the engine. A dry run evaluates it as before.

#### Generated flake (the `homeManager.config` wrapper)

When the manifest uses `homeManager.config`, the engine generates a wrapper flake and prepares its frozen activation through the same native resolution path:

```jsonc
{
  "homeManager": { "config": "./home.nix" }  // a path to a home-manager config file
}
```

- **Engine-generated and pinned.** The engine renders a `flake.nix` that pins `nixpkgs` (`ENDSTATE_NIXPKGS_PIN`) and `home-manager` (`ENDSTATE_HOME_MANAGER_PIN`, with `nixpkgs` following), pins `pkgs` to the host system, and injects the machine identity — `home.username`, `home.homeDirectory`, and `home.stateVersion` (the last overridable via `ENDSTATE_HM_STATE_VERSION`) — so the user's `home.nix` never hardcodes machine-specific values.
- **Inspectable and importable.** Each generated flake has a distinct persistent directory below `state/home-manager/<name>/`. The engine copies the source configuration into `home.nix`. The shared `default.nix` entry imports that file and any generated secret references. The generated flake and an external owner use that same entry. Later generation preserves earlier modules and staged payloads.
- **Recorded under the generated flakeref.** A successful activation records the generated `<dir>#<name>` flakeref (and the resulting home-manager generation) in the Provisioning Generation, exactly as a direct `homeManager.flake` is recorded.
- **`--dry-run` reveals without evaluating.** On `--dry-run` the engine still generates the inspectable flake and reports it in the apply result (`homeManager.generated: true`, `homeManager.activated: false`), but evaluates and activates nothing.

Generated directories remain after successful generation, including dry runs and external ownership actions. Retention uses disk space; the engine does not prune imports that an external owner might still use. A failed generation removes only its incomplete directory and returns no import path.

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

- **Hybrid schema.** A curated set of Endstate-native concepts (v1: `git`, `shell`, `direnv`, `starship`) is mapped by the engine to the correct home-manager options; an embedded `programs` object is forwarded to home-manager **verbatim**. The curated layer insulates the declaration from home-manager option renames (e.g. `git.userName` is emitted via the stable `programs.git.extraConfig`). An **unknown key inside a curated concept** (a typo) fails to load with a clear error; the raw `programs` block stays permissive, and any mistake there surfaces as a classified activation error with raw Nix in `error.detail`.
- **A raw `programs` entry may not collide with a curated concept** (e.g. raw `programs.git` alongside curated `git`) — that fails to generate with a clear error rather than producing a double definition.
- **`files` places arbitrary files (text or binary).** Each `target → source` (source resolved relative to the manifest) is **staged into the generated flake directory** (binary-safe; kept inside the flake tree so pure evaluation can read it) and placed via home-manager's `home.file`. This matches the breadth of the Windows module catalog. **Place/restore only**; capturing files back into `settings` is a separate, deferred capability.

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

A capture copies a `file-exists` check for a settings file only when the save holds that file. A settings file is a path in the folders of a person that is no program, or a path that the module restores, captures or withholds.

A manifest verify entry may carry `fromModule`. Capture sets it on a `registry-value-equals` entry whose expected type and data come from the old PC. Such an entry holds only after the same run restored that value, so verify evaluates it only when the run restored it; `rebuild` passes its restore results to its verify step. Otherwise the result item has `status: "skipped"`, `reason: "not_restored"`, and a plain-language `message`, and `summary.skipped` counts it. A standalone `verify` restores nothing, so it skips every such entry. Additive in schema `1.0`.

```json
```

### Version drift (Windows package drivers)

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

Drift is evaluated only for apps that declare a `version`; comparison is exact (whitespace-trimmed — older or newer both count as drift). When the backend exposes no installed version, no drift is flagged. Nix, Homebrew and Flatpak cannot install an exact version, so another version there passes, also when the manifest has `version`. The result item still has the installed `version` when it is known, as it does for a program that the distribution provides. `seenVersion` never causes drift. `apply --repin --confirm` converges a drifted version (see the `apply` command).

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
events only when it waits. An installer that does not end does not stop it: see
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
| `apps[].group` | string | No | `manual` when no package manager knows the app and a module saves its settings. The person updates it by hand. There is no word for tools or for settings, because neither the catalogue nor every package manager says which app is one |
| `apps[].maker` | string | No | Who makes the app |
| `apps[].version` | string | No | The installed version. Absent when it is not known, and for a gone app |
| `apps[].icon` | string | No | A PNG of at most 128 pixels on each side, as a data address. All icons of one answer have at most 8 MiB, and the engine reads them for at most ten seconds. Later rows then have none. Only with `--json` |
| `apps[].installed` | boolean | No | `true` when the engine found the app on this computer, and `false` for a gone one. Absent when the engine cannot say, which happens only with `not_checked`. The number of rows with `true` is the number of apps on this computer |
| `apps[].neededByEndstate` | boolean | No | `true` for App Installer, which has Winget, and for Chocolatey. Endstate works with them, so consumers MUST NOT offer to remove them or to install them again |
| `apps[].change` | string | With `--manifest` | See below |
| `apps[].direction` | string | No | Only for `moved`: `newer` or `older`. Absent when the two versions cannot be ordered |
| `apps[].reason` | string | No | Only for `not_checked` |
| `apps[].saved` | object | No | The app in the save: `id`, `version` when known, and `held` when the save asks for that version. It has `source` and `ref` when a setup would install the app from another place |
| `changes` | object | With `--manifest` | Absent without a save |
| `changes.savedAt` | string | No | When the save was made, as an ISO 8601 time. Absent when the file has no `captured` with such a time, for example a manifest that a person wrote. Each `capture` writes it |
| `changes.sameComputer` | boolean | No | Whether the same user made the save on this computer. Absent when the save names no computer, such as one from an older version. The rows of installed apps then have the reason `older_save` |
| `changes.counts` | object | Yes | One number for each `change`. The sum is the number of rows |
| `sources[]` | array | Yes | How the reading of each source ended, in a fixed order |
| `sources[].source` | string | Yes | The words of `apps[].source`. One more is `distribution`, always with the status `not_checked`: the packages of a Linux whose package manager Endstate does not know, or cannot find. It then also has no `systemPackages` |
| `sources[].status` | string | Yes | See below |
| `sources[].reason` | string | No | Only for the status `failed` |
| `systemPackages` | number | No | Linux: the packages of the distribution that a person chose and that are no app of Endstate. They have no row. Absent when they cannot be counted; it is never 0 for that reason |
| `restartDue[]` | array | No | The apps that `install-updates` updated since the computer last started and whose new version works only after a restart: `source`, `ref`, `name` when it is known, and `since`, when the update ended. Empty when no restart is due. Absent when the engine cannot read its own record; then nobody knows. It says nothing about a restart that Windows or another program wants |
| `restartDue[].reason` | string | No | `start_time_unknown`: the start time of the computer cannot be read, so the restart can have happened already |
| `interrupted` | object | No | An update that was cut off, because the computer or the run ended: `source`, `ref`, `name` when it is known, and `since`, when it started. Nobody saw how it ended, so the person checks the app and looks for updates again. Absent while its installer still runs, and from the start of the next update on |

`change` is one of these:

- `gone`: in the save, and not on this computer. The source of the app was read completely, and no source that could also have it failed. On Windows, that other failure does not matter for an app with an entry in the uninstall list, when that list was read completely and no longer has the entry.
- `new`: on this computer, and not in the save. The save read the source of the app, and no source that could have known it under another name failed then. On Windows each source can have any app. So nothing is `new` against a save of `--exclude-store-apps`, unless the app has an entry in the uninstall list and the save read that list. On Linux the package catalogue says which sources can have an app.
- `moved`: another version than in the save.
- `same`: the version of the save.
- `left_out`: the person left the app out of the save.
- `not_checked`: no certain answer. The engine says `gone`, `new` and `moved` only when it knows them. `reason` says why it does not. Consumers MUST accept a reason that they do not know:
  - `source_failed`: a source that could have the app did not answer now, or the save did not read it. Or that source answered and could not read this one app, now or at the save. The source then has the status `succeeded`. A package manager that this computer no longer has counts as one that did not answer, because it can also be out of reach.
  - `other_computer`: the save is from another computer.
  - `older_save`: the save does not say which computer it is from, or how the app was found.
  - `no_version`: a version is not known. Also for an app that was found only by its program. Another terminal can miss that program, so the app is never `new` or `gone`.
  - `other_source`: the app now comes from another source, whose versions can differ. The save read both sources, and both answered now.
  - `uncertain_match`: it is not certain which app of the save this is. An update can give an app another key in the uninstall list, and then more than one app can fit.
  - `other_system`: the save names no package for this system.

`sources[].status` is one of these:

- `succeeded`: the source answered.
- `not_available`: this computer does not have the source, or cannot find it: the package manager is not installed, Winget has no such source because it was removed or a policy forbids it, or Winget answers and no app is from the Store. That is no failure. Saved apps of this source are `not_checked`.
- `not_checked`: the engine left the source out by its own rule. That is so for `distribution`, and for `uninstall_list` when a package manager does not say which entries of the list belong to its packages.
- `failed`: the source gave no usable answer, or only a part of its list. `reason` says why. The apps of that part and of the other sources are still there, and no app counts as gone because the other part lacks it.

`sources[].reason` is one of these. They mean the same as in [`updates`](#command-updates), which has more of them:

- `unreadable`: the list is damaged, too long, or has another form. For `uninstall_list`, Windows did not let the engine open a part of it.
- `timed_out`: no answer in two minutes. Each source has its own time.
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
The answer is then complete for the package managers that had answered. The command sends events only
when it waits.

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
| `updates[].ref` | string | Yes | The package reference, as `capture` writes it. A Homebrew Cask is `cask:<token>` |
| `updates[].name` | string | No | The name to show for an app that has no row in `scan`. Winget and Flatpak say it. Chocolatey and Homebrew do not, so the name is absent |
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

- Homebrew compares with the package lists of the last `brew update`.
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

**The save gets the new versions.** After its last app, a run reads the installed apps once and writes the
versions of now into the saves that Endstate keeps: into `newest` and into the one of `compareWith`. That
holds for every app that the save has and that was read, also for one that updated itself. The run adds no
app to the save, removes none and saves no setting. An app that waits for an answer of the person keeps its
recorded version, except when the run updated it, and an app on a held version always keeps it.

The dry run contacts no source of packages, opens no window and does not wait for the lock of the
package managers. It reads the file, the newest save that the engine keeps, the uninstall list of
Windows, the records of Chocolatey, the local list of Flatpak and the list of running programs.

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
| `apps[].message` | string | No | A text for the person. It never holds text of a package manager, and names no version that the engine did not see. On Windows, a `to_update` row without `open` always has one: Endstate cannot tell whether the app is open, and some installers close an open app |
| `apps[].permission` | string | Yes | Whether the system asks: `needed` for a Chocolatey package and for a Winget app of the computer, `not_needed` for a Winget app of the user, for Flatpak and for everything when Endstate has the rights already, and `unknown` for a Winget app without an entry in the uninstall list |
| `apps[].ask` | number | No | The number of the window that covers the app |
| `apps[].open` | boolean | No | Whether the app is open now. Absent when the engine does not know its program |
| `apps[].rebootRequired` | boolean | No | `true`: the new version works after a restart of the computer. Until then `installedVersion` can still be the old one, and the save has that one |
| `apps[].newVersionPresent` | boolean | No | `true`: the row is not `updated`, and a new version is there now all the same, whatever the `reason` is. Either the installed version changed during the update, also to another one than `available`, or it is `available` already. For example, the installer reported an error after its work. Absent otherwise, also when nobody could look |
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
| | `app_open` | Windows: the app is open |
| | `cancelled_by_user` | A permission was asked for and not given: the person said no or closed the window, or the system closed it. The engine cannot tell these apart, so a client never writes that the person said no. Only for the window that Endstate opens for Chocolatey, and when Winget itself asked and started no installer |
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
| | `needs_administrator` | The account may not do this |
| | `blocked_by_policy` | A rule of the organisation forbids it |
| | `disk_full` | |
| | `installer_busy` | Windows was busy with another installation |
| | `version_unchanged` | The package manager ended well, and the app still has its old version |
| | `update_by_hand` | The package manager cannot remove the old version by itself. A new try ends in the same way |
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

Endstate keeps its own copies of the last saves of this computer, on Windows and Linux. Nobody else
writes them, so a save stays when the person changes or deletes their file. The commands change these
copies only. They change no app, no setting and no file of the person.

```
endstate saves keep --from <file> [--json] [--events jsonl]
endstate saves list [--json]
endstate saves refresh [--local-only] [--by-hand] [--json] [--events jsonl]
endstate saves undo --id <id> [--to <id>] [--dry-run] [--json] [--events jsonl]
```

The copies are in the folder `saves` in `%LOCALAPPDATA%\Endstate`, or in `~/.local/share/endstate` on
Linux. No setting and no variable moves it, and only the user can read it.

- `keep`, `refresh` and `undo` wait for [the package managers](#one-run-of-the-package-managers-at-a-time),
  so that no two runs write the saves at once. Only `refresh` starts package managers, as `scan` does. When
  the file of the lock cannot be used, they write nothing. `list` and `undo --dry-run` do not wait.
- With `--events jsonl`, a command sends `phase` with `saves` and `waiting`, and only when it waits.

### `saves keep`

Takes a file that `capture` wrote on this computer into the kept saves, after the person saved it. All
that it needs is in the file. So a client can capture first to show what it found, and call this long after
that. Of the computer it only reads the uninstall list of Windows, to remember which entries are no app of
the save. The time of the save is that of the capture. A change that
came later stays open.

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
| `status` | `saved`. A file that could not be kept is an error |
| `id` | The save in the history. The same file twice gives the same one |
| `newest` | `false` when the person already kept a file that was made later. This one is then only in the history |
| `notChecked` | Only when the capture could not read something |
| `startedOver` | `true` when the list of saves was damaged, or missing beside its files. The old list and the files are now in a folder beside. None was deleted |

| Field of `notChecked` | Meaning |
|-----------------------|---------|
| `sources[]` | Each source that did not answer. A source of which no save has an app is named only on Windows |
| `apps[]` | The apps of these sources, and those of `unreadApps` in the file. They come from the save before and are in the new one |
| `notKept[]` | The entries that the file has and the new save does not. Each one is, surely or probably, an app of `apps[]` or one that the person left out before, under the name that the uninstall list gives it |
| `settings[]` | The settings that an earlier save had and this one could not read, or only in part. `savedIn` is the kept save that has them. It is absent when none has them any more |

| Code | When |
|------|------|
| `MANIFEST_NOT_FOUND` | The file does not exist |
| `MANIFEST_PARSE_ERROR` | The file is damaged or is no save |
| `MANIFEST_VALIDATION_ERROR` | No `--from`. A file of another computer, or of this one before it got a new ID. A file with `--share`, `--portable` or `--sanitize`, or of an older engine: it does not say on which computer it was made |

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
| `changes[]`, `answers[]` | What this save changed, and what the person accepted with it. `changes[]` is empty for `by_hand`, and for an `answer` to changes that were saved already. `answers[]` is only there for `answer` |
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
saves settings, and never removes an app: only a save by hand does.

- Without `--by-hand` it is an automatic save. It does nothing while the switch "Save what changed" is off.
  `compareWith` stays, so `scan` goes on showing the change until the person answers it.
- With `--by-hand` it is the answer of the person, also while the switch is off. It saves what changed, it
  accepts that and everything in `unanswered`, and it takes in each change that an undo had blocked.
- With `--local-only` it contacts no other computer. On Windows it starts no program: it reads the uninstall
  list and the records in the folder of Chocolatey, and it saves only other versions of the apps that the
  save has, and new packages of Chocolatey. On Linux it reads the lists of the package managers. The daily
  run does this.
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
the time of the undo.

| `reason` | Meaning |
|----------|---------|
| `gone` | The app is no longer on the computer. It stays in the save |
| `held` | The person holds the app on a version |
| `undone` | The person undid a change of this app |
| `needs_full_look` | An entry that came into the uninstall list of Windows while nobody asks Winget, or while Winget or Chocolatey does not answer. Only they can say what it is. It can also be a runtime, or an app that the person left out, so a client shows the number and no names |
| `may_be_left_out` | It can be an app that the person left out, so only a save by hand decides. `--by-hand` leaves it waiting |
| `uncertain_match` | More than one entry fits an app of the save, or the other way round. Its `change` is `not_checked` |

The changes of a computer:

| Field of a change | Meaning |
|-------------------|---------|
| `source`, `ref`, `name` | The app |
| `change` | `new`, `moved`, and in `notSaved` also `gone` and `not_checked` |
| `from`, `to` | The versions. Absent when nobody knows them. A `moved` without both has the same version, and its source or its entry in the uninstall list is another one |
| `key`, `publisher`, `title` | For programs |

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
one that the person had left out of it, `moved` for another version or another source, and `held` or
`not_held` for an app that gets or loses its hold. `key`, `publisher` and `title` are for programs.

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
| `MANIFEST_WRITE_FAILED` | The copies cannot be written. `detail.reason` is `write_failed` or `lock_unavailable` |
| `NOT_SUPPORTED` | macOS |

A failed command leaves every save as it was.

Consumers MUST accept an unknown `kind`, `change`, `reason`, `status`, `place` and `settings`, and MUST use
`commands.saves` in `capabilities` to see whether the command is there. `--by-hand` in its flags says that
`saves refresh` is there, and `--local-only` that it has this look.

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

`backend` is the stable backend name (`"nix"`, `"winget"`, `"chocolatey"`, or `"brew"`). `native` is the backend-native generation number (the Nix generation) or empty for non-atomic drivers. `partial` identifies an incomplete apply that committed state. A Nix package batch remains atomic when a later configuration stage fails. Mixed-driver applies write a separate backend-scoped generation per driver and give those generations the same apply `runId`; refs never cross backend records. `addedRefs` lists only refs installed in that run (status `installed`); additive `addedPackages` retains `{ref,source}` coordinates for source-aware WinGet rollback while keeping `addedRefs` for compatibility. Already-present refs appear in `items` but not the added arrays. A generation is recorded when at least one package was installed in the run **or** a home-manager configuration was activated by the config stage. `rollback` (optional, omitted when false; additive in schema 1.x) is `true` when the generation was produced by a `rollback` rather than an `apply`; such generations snapshot the now-active set and have an empty `addedRefs`. `homeManager` (optional, omitted when absent; additive in schema 1.x) records a home-manager configuration activated by `apply --enable-restore`: `{ "flake": "<flakeref>", "generation": <hm generation number> }`.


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
On Linux, `doctor` reports whether the PackageKit backend advertises package lookup. An unavailable backend produces a warning.
PackageKit previews the selected available packages together. A shared `simulationGroup` names the native ref that holds the combined effects and restarts.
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
  Undo checks each recorded RPM database instance and installation transaction.
- APT effects include `deb` (package name, architecture and version) and, for installations, the archive `sha256`.
  The engine compares all package selections under APT's system lock before committing the same cache.
  It rejects already installed packages. A same-version reinstallation with retained configuration reports `residualConfig: true` in the preview.
  Undo checks the dpkg installation record and APT automatic status before removal. It leaves configuration files in place.

The engine verifies the package database after each change. An uncertain result returns an error and `status: "unknown"`.
Check system history before retrying. A replacement or new dependent removal prevents undo.
Package scripts, configuration and history can leave effects outside the package database. Undo cannot reverse those effects.

## Command: `rollback`

Reverts the installed package set to a prior Provisioning Generation. Two strategies, both keyed off the recorded generations and identified by **engine generation number** (as listed by `generations`): callers never reference a backend-native version directly. Additive in schema 1.x.

- **Native** (the Nix realizer on Linux/macOS): an atomic rollback to the backend-native anchor (`native`) recorded in the target generation.
- **Best-effort** (Winget, Chocolatey, and Brew drivers): there is no native rollback, so the engine uninstalls later `addedRefs` through the backend recorded on each generation. Per-package and non-atomic — it tolerates per-package failure (reporting `partial`), treats an already-absent package as removed, and **does not track package-manager-pulled transitive dependencies/co-installs** (which may remain — surfaced as a `warning`).

A backend that cannot roll back or uninstall returns `ROLLBACK_UNSUPPORTED`.
Without a selector, Endstate chooses the newest outstanding apply run.
Rollback retires each completed package removal, including removals by generation.
After a partial rollback, retry checks the recorded native profile and retries only outstanding work.
The separate `revert` command undoes what a restore wrote: whole files, registry values and desktop settings. A rollback does not undo those. The exception is a restore that was interrupted: a rollback that undoes app preferences or reactivates a Home Manager generation first undoes it, like every command that restores, and the warning `interrupted_restore_undone` names what that changed back.

### Request

| Flag | Meaning |
|------|---------|
| `--to <n>` | Return to this engine generation. Undo newer portable preferences by run first. |
| `--run-id <id>` | Undo only if this is the newest outstanding apply run. Omit `--to`. |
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

### Response (best-effort / winget)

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
    "backend": "winget",
    "targetGeneration": 1,
    "removedRefs": ["Some.AppC", "Some.AppD"],
    "failedRefs": ["Some.AppB"],
    "partial": true,
    "newGeneration": 4,
    "warning": "Package-manager-pulled transitive dependencies and co-installs are not tracked and may remain installed."
  }
}
```

For the best-effort path, `removedRefs` lists the refs uninstalled (on `--dry-run`, the refs that *would* be uninstalled — an already-absent package counts as removed). Rollback generations also record additive `removedPackages` `{ref,source}` entries. Source-aware history is preferred; legacy WinGet `addedRefs` infer Store-format IDs as `msstore` and other refs as `winget`. `failedRefs` lists refs whose uninstall failed; `partial` is `true` when any failed. `newGeneration` is omitted on dry-run and when nothing was removed. `warning` is the untracked-dependency caveat. When **every** targeted uninstall fails the command returns `ROLLBACK_FAILED` with `partial` and `failedRefs`; a missing winget binary returns `WINGET_NOT_AVAILABLE`, but when it goes missing after a first removal the result is `partial`, with the packages that are left in `failedRefs`; an unknown `--to` returns `GENERATION_NOT_FOUND`. No new error codes are introduced.

The native path names what the undo removes, on `--dry-run` and after a live rollback alike. `removedRefs` lists each package ref that the selected generations installed, followed by the refs of any side lane (Brew, Flatpak) that the undo removed. `removedPackages` pairs every listed ref with the app that installed it: `[{ "id": "search", "ref": "nixpkgs#ripgrep" }]`. `id` is omitted for a ref that an older generation record recorded without its app. A package that the run found already present stays installed and is not listed. A side-lane ref that fails to uninstall appears in `failedRefs`, not in `removedRefs`. `toNative` names the native generation that the undo switches to. After a live rollback, `warnings` carries the state of the managed command links; it does not carry the apply's `user_bin_not_on_path` note, because the undo may have removed the commands that the note advises about.

A live rollback that fails or stops part way lists only what it did. `removedRefs`, and `removedPackages` where the path has it, hold the packages that are gone, `failedRefs` the ones whose removal failed, and `settings[]` has status `reverted` only for a preference that has its earlier value again. `toNative` is there only when the package profile went back. A rollback that is refused before its first change has no `data`. One whose Home Manager step fails after the package step lists the packages that it removed, and `error.message` says that it switched the package profile when Endstate could read the profile before and after. When a package cannot be removed, `error.message` or `error.remediation` gives the next step. A preference that cannot be written back has status `failed` with reason `setting_write_failed`, or `setting_conflict` when its value changed in the meantime; a warning with that code names the preference, its app, its file or registry key and the next step. The rollback goes on with the other preferences, then removes no package and returns `ROLLBACK_FAILED`. The run stays open, so the same undo finishes later.

With no `--to`, rollback finds the newest non-rollback generation and selects every generation sharing that generation's `runId`; this makes all backend generations written by one mixed-driver apply a single rollback unit. Backend groups run newest-generation first, with deterministic ref order inside each group. Each ref is sent only to the uninstaller named by its recorded `backend`; an unknown or unavailable recorded backend fails only that backend's refs, contributes to `partial`, and is never substituted with the platform default. Chocolatey rollback never requests recursive dependency removal. A result spanning more than one backend reports `backend: "mixed"`; `newGeneration` is the newest backend-scoped rollback generation written by that operation.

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

A journal that exists but cannot be read, or a logs directory that cannot be listed, stays an error: `RESTORE_FAILED`, for a dry run too. Success then would hide files that the user still needs to recover.

---

## Command: `schedule`

Manages the daily run of Endstate through Windows Task Scheduler or a Linux systemd user timer. It can save what changed on this computer, check the drift from a manifest, or both.
Six subcommands: `set`, `enable`, `disable`, `status`, `run`, `discard-upload`. Additive in schema 1.x.

```powershell
endstate schedule set --save-changes on|off [--json]
endstate schedule enable --manifest ./manifest.jsonc [--interval daily|weekly] [--time HH:MM] [--auto-push] [--backup-id <id>] [--json]
endstate schedule disable [--json]
endstate schedule status [--json]
endstate schedule run [--manifest <path>] [--root <path>] [--state-root <path>] [--json]
endstate schedule discard-upload --artifact-sha256 <sha> --confirm [--root <path>] [--json]
```

### Platform gating

Windows and Linux support `set`, manual `run`, upload replay, and `discard-upload` independently of native registration. The switch "Save what changed" and the saved `enabled` intent govern manual runs too.
`status` reads saved intent, queue state, and results even when native inspection is unavailable. Other hosts retain `NOT_SUPPORTED` for manual operations.

`features.schedule.supported` advertises shared manual operations. `features.schedule.registration` contains `supported`, `backend`, and optional `reason`, `detail` and `remedy`. `detail` states the cause. `remedy` states the step that makes registration available, and is present only when the person can take that step. A client shows `remedy`, and falls back to `detail` when `remedy` is absent.
Backends are `windows-task-scheduler` and `systemd-user`. Linux registration requires an existing user bus, user manager, and selected directory in `Manager.UnitPath`.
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

A missing or unknown value is `MANIFEST_VALIDATION_ERROR`. A list of switches that cannot be read or written gives the errors of [`saves`](#errors-of-every-saves-command). On macOS the command is `NOT_SUPPORTED`.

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

On Windows the task starts on battery too, and makes up for a time at which the computer was off. A task that an older engine registered gets this with the next `schedule enable`. In a console that no other program uses, `schedule run` goes on without a window and the console closes.

**Limit:** Windows has one task for all accounts of a computer, so the daily run works for the account that turned it on first.

`schedule run` waits at most one hour while another run of Endstate uses the package managers. Then it ends with `PACKAGE_MANAGER_BUSY`. Beside an installer that does not end it ends with [`INSTALLER_RUNNING`](#an-installer-that-does-not-end). It takes the package managers before it writes anything, so `last-run.json` keeps the last result. `schedule enable` and `schedule disable` work during this wait. The run frees the package managers before it uploads.

### Stable error codes

| Code | Trigger |
|------|---------|
| `NOT_SUPPORTED` | Registration backend unavailable, manual operations unsupported on the host, or `enable` run from an AppImage mount (`reason: EPHEMERAL_EXECUTABLE`) |
| `TASK_REGISTRATION_FAILED` | Native registration failed; detail contains `phase`, `reason`, and `detail`, and `remediation` the step that helps |
| `SCHEDULE_DISABLED` | `schedule run` was invoked while both "Save what changed" and the drift check are off |
| `MANIFEST_VALIDATION_ERROR` | `schedule set` without `on` or `off` |
| `PACKAGE_MANAGER_BUSY` | `schedule run` waited one hour for another run that uses the package managers. The last result stays |
| `INSTALLER_RUNNING` | An installer of `install-updates` does not end. The last result stays |
| `MANIFEST_NOT_FOUND` | `--manifest` missing or path does not exist |

### State files

The switch, the state directory of the daily run and the program that was registered last are in `switches.json`, in the folder of the [saves](#command-saves). `enabled` in `config.json` stays `false` when only the switch registered the daily run. Both files below are written atomically (temp+rename):

- `state/schedule/config.json` — `{schemaVersion, enabled, manifest, interval, time, autoPush, taskName, root, registeredAt, registration?, pendingUploads?, fallbackManifest?}`. `pendingUploads` is ordered capture history awaiting Cloud delivery; legacy `pendingArtifact` and `pendingSha256` remain mirrored to its first item during the compatibility window.
- `state/schedule/last-run.json` — `{schemaVersion, runId, timestampUtc, status?, verify, autoBackup, save?, error}`. A `running` status is persisted under `run.lock` before verification, capture, or Cloud work; terminal writes replace it with `completed` or `failed`.

Linux `registration` evidence contains `backend`, `ownerRoot`, `unitDir`, `version`, `executable`, `operation`, `phase`, optional `cleanupPhase`, and per-unit `previous`/`desired` hashes.
A phase records an attempted operation; it does not prove completion. Recovery checks each file independently against admitted hashes and rejects any third state.
When the settings with that evidence are gone, units count as the ones of Endstate only if they are byte for byte what Endstate writes for their command, interval, and time.
Stable failure reasons include `INVALID_INTENT`, `CONFIG_WRITE_FAILED`, `OWNERSHIP_CONFLICT`, `OTHER_ACCOUNT`, `REGISTRATION_OVERRIDDEN`, `INSPECTION_FAILED`, and `NATIVE_OPERATION_FAILED`.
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
