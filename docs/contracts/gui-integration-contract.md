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

`features.personalFiles` is the canonical gate for taking documents and photos along on a disk. When it is absent, the GUI offers nothing of it.

- The GUI says "are on the disk" or "are on this computer" only for `state: "complete"`, and names the files of `leftOut` in the same place. For `incomplete` and `stopped` it names what is missing, from `notCopied`, `notOnDisk`, `leftOut`, `notBrought`, `notFinished`, `olderVersions` and `stillOpen`. `success: true` alone is no such proof.
- For an entry of `stillOpen` on the old computer, the GUI offers a run that includes that place, because only a later run over the place closes it. For an added folder it passes `path` to `--add`. For `place_missing` it first asks the person to turn the drive on, or to put the folder back. On the new computer it says that the old computer can finish the copy.
- The GUI names `placesMissing` and `notInCopy` as places that this computer or the copy does not have, and not as a loss. A place that is also in `stillOpen` counts as missing: the engine did not see it, and this run did not take its files. `place_missing` does not say why: the drive can be off, or it is on and only the folder is gone. So the GUI does not say that the drive is off. It says for example: "Documents should be in D:\Documents, and that folder is not there now. Nothing from it was copied in this run. Connect the drive, or put the folder back, and copy again."
- For each file in `notOnDisk` the GUI says that the disk does not hold it any more. It never says that the file is safe elsewhere.
- For the warning `check_not_possible` the GUI does not ask to connect the disk again. It says that this computer cannot prove that the files are on the disk, and that the new computer compares each one.
- For `check_needs_reconnect` the GUI asks to take the disk out as usual, to connect it again and to start the same copy again.
- For the warning `disk_not_flushed` of `copy`, the GUI asks to use "Safely remove" before the disk is pulled out. For `restore` it offers to start the same command again.
- After an `undo` with the warning `disk_not_flushed`, or one that stopped, the GUI offers to go on, and passes `--run-id` with the `runId` of the answer. Without the ID, the next `undo` can take back an older restore. `NOT_FOUND` for that ID means that nothing of the run is left to take back. The GUI does not show `terminalHint`.
- A failed run can have `data`. The GUI shows it together with the error.
- To stop a run, the GUI ends the engine process that it started. This is safe at any moment, and the same command goes on; an `undo` goes on with the `--run-id` of its restore. An ended process gives no answer, so the GUI takes the `runId` from `files undo --dry-run` first, and passes it already to the first `undo`.
- `files copy`, `files restore`, `files undo`, `apply` and `rollback` exclude each other. The GUI runs them one after another. When the setup also goes to Endstate Cloud, the upload runs after `files copy --setup`, because that command writes the record of the disk into the setup file.
- `personalFiles` of `profile inspect` names the disk and what was chosen. The GUI MUST NOT read it as a proof that the files arrived.
- The GUI says before the first copy that anybody who has the disk can read the files.
- `files undo` moves files into the folders in `folders`. Deleting such a folder is a separate step of the person.

`features.restoreFilter` is the canonical gate for a choice of what a restore writes. When it is present, `--restore-filter` limits everything that a restore writes, and `manifestEntries` is the word that selects what belongs to no module. When it is absent, the GUI MUST ask for an update of the engine before it offers that choice.

- What a restore writes is in two lists, `restoreEntries` and `settings[]`. The GUI shows both. In a preview, `restoreEntries` keeps what the filter leaves out, with `selected: false`; `settings[]` does not hold it.
- `_manifest` is one switch for all entries that belong to no module, together with the `homeManager` configuration, so the GUI offers one choice for all of them.
- A row of `restoreEntries[]` with `sourceLeadsTo` reads its files from outside the setup, through a link in it. The GUI shows that place and treats the row as one whose `source` is written with it. The field is absent on an older engine, also for such a link.
- The filter does not limit packages; `--only` leaves packages out, with the settings of their apps. A run with both writes only what both select. `_manifest` counts for both options: with it, a run with `--only` brings the setup's own part, whole: each entry that belongs to no module, and all of `homeManager`. Without it, a run with one of the two options never brings any of it. An engine has this rule when `commands.plan.flags` lists `--show-left-out`; with an older one the GUI leaves `--only` out to bring the own part. Apps can share an `id`, and `--only` then takes all of them, so the GUI offers one choice for all rows with one `id`.
- `networkPaths` of `plan` lists the paths to a network share that a later `verify` or `rebuild` looks at, unless it runs with `--no-restore`, or with a filter or `--only` and no `_manifest` in the filter. They are the same with and without `--only` and a filter in `plan`. The GUI shows them before that run.
- The entries of the setup's own `verify` follow the same switch. When it is off, `verify` and `rebuild` do not list them, and they count nowhere in the `summary`.
- A filter brings back the settings of an older save too, also when their module has other targets now. An engine before this rule leaves them out, so with one a restore of the person's own save runs without a filter.
- The warnings `restore_entries_not_selected` and `only_settings_left_out` name settings that the run does not bring. The GUI MUST show one whose `moduleId` the person chose, and MUST NOT then call the run complete without it. A row that such a warning is about has `claimedModule` and no `module`, so it is in the setup's own part, and `_manifest` brings it. A warning about a part of an entry or about a config set has no such row: the row has `module`, and `_manifest` does not bring what stays behind.
- A GUI that shows a setup from someone else MUST call `plan` without `--target` first, because an answer for another system has no `restoreEntries` and no `networkPaths`. It may start a preview (`apply --dry-run` or `rebuild --dry-run`) only with the filter that the person chose. A preview evaluates no Home Manager configuration that the setup brings (`homeManager.flake`, `homeManager.config`): when `homeManager.reason` is `home_manager_not_evaluated`, the GUI MUST show that this part was not checked.

When `commands.plan.flags` and `commands.apply.flags` list `--show-left-out`, the GUI takes what a setup has, and what a run would do, from one answer: `apply --dry-run --show-left-out` with the `--only`, `--restore-filter`, `--choices` and `--enable-restore` of the run.

- It shows each row of the four lists, offers the choice from `selected`, and takes the counts from `summary`. It does not put rows of two answers together, and does not guess a reason that the engine did not give.
- `selected: false` with a reason other than `not_checked` says why the row would not work, also before the person chooses it. `not_checked` means only that the engine did not ask, and the GUI does not show it as an obstacle.
- Before the person chose anything, `--only ""` and `--restore-filter ""` give all rows and ask no package source but the standard one.

When `commands.apply.flags` lists `--expect-manifest-hash`, the GUI passes the `manifest.hash` of the answer that the person saw to the run that follows. On `MANIFEST_CHANGED` nothing happened: it shows the setup again. The hash does not cover the saved settings files; the CLI contract lists what it covers.

`features.profileInspection` is the canonical gate for `profile inspect <manifest-path> --json`. When it is true, the GUI can inspect only an extracted manifest path. When it is absent or false, the GUI MUST show an update-required state and MUST NOT parse manifests, catalog metadata, snapshots, or current-machine state to infer settings ownership. The engine alone resolves restricted includes, root-only exclusions, saved-profile ownership, catalog enrichment, association, grouping, labels, counts, and ordering.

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
- Prefer `packageModuleMap` (`driver:ref` keys, arrays of matching module IDs) for settings correlation; fall back to legacy Winget-only `configModuleMap`. Capture module metadata may add `chocolateyRefs` beside `wingetRefs`.
- Parse additive warnings from capture, plan, apply, verify, restore, revert and rollback as `{code,message,driver?,source?,ref?,moduleId?}`. Show the message of `restore_stopped_early`: an earlier restore stopped before it finished, and the engine gives this warning only once in a live command. `config_secret_scope_conflict` names the affected config module in `moduleId`. `optional_driver_unavailable` keeps available lanes usable. Render `possible_duplicate` as an advisory ownership risk while keeping every affected item visible and actionable; never deduplicate, reroute, block, or rewrite item status or summary data in the GUI. Runtime warnings use exact trimmed case-insensitive equality of explicit manifest display names across different resolved per-package drivers, so the GUI must not add fuzzy matching or infer duplicates from refs, IDs, versions, fallback labels, or detected names.
- `rebootRequired: true` on a successful apply item/item event is a restart-needed state, not a warning or failure.

### Capture Progress and Store Sources

Capture streams additive schema-v1 `progress` events for the applicable monotonic stages `inventory`, `settings`, and `packaging`. The GUI should keep an indeterminate activity indicator visible from the opening capture phase until terminal summary/error and use these stages as honest status copy; it must not invent percentages. Capture package items arrive as `present`/`detected`.

WinGet capture includes `winget` and `msstore` by default. The GUI should expose explicit Store exclusion, treat the legacy include flag as a compatibility no-op, display `store_source_unavailable`/`winget_source_unavailable` as partial-coverage warnings, and explain `store_version_unpinned` without treating Store apps as failed.

### Backend Bootstrap Consent

The GUI renders the existing combined consent event and, after affirmative consent, reruns apply or rebuild with `--bootstrap-backends`. Explicit opt-out uses `--no-bootstrap`; rebuild propagates either flag to apply. The GUI never installs Chocolatey or another package backend directly.

On Linux, `plan`, `apply --dry-run` and `verify` say before a run that programs need a one-time setup. `apply` without a bootstrap flag says the same beside its consent event:

- `backend_setup_required`: the GUI can offer the setup. Consent is `--bootstrap-backends`, a decline is `--no-bootstrap`.
- `backend_setup_manual`: the engine cannot run the setup from the GUI. Show the command from the message and offer to check again.

The GUI starts the engine without a terminal as standard input, so that the system's authorization window asks for the password. The GUI never asks for, reads or forwards a password. While the setup runs, show that it is running: it can take minutes, and it has no progress events.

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
| `report` | `--json` | Retrieve run history |
| `profile inspect <manifest-path>` | `--json` | Read an extracted saved-profile inventory without machine evaluation |

---

## Configuration Generation Presentation

The CLI is the sole authority for application/config instance discovery, raw and normalized version evidence, config-generation selection, compatibility resolution, migration paths, target collisions, and transaction outcome. The GUI must not load module or bundle snapshots as rules and must not compare versions or reconstruct a migration graph.

Restore-capable envelopes expose `configResolutions[]`, `configResolutionSummary`, and `restoreItems[]`; streams expose `config-resolution` and `config-migration`. Each resolution preserves a portable, non-secret `sourceInstance` and a non-null `targetCandidates[]` of portable target identity and version evidence. Host-local target roots and locators remain internal to the engine. The GUI correlates rows by `captureId`, renders the engine-provided candidates, and sends a user choice back as `--restore-target <captureId>=<targetInstanceId>`. It never silently selects a highest/newest side-by-side instance.

When input has no config payloads, envelopes omit all config fields. When config payloads are present, `configResolutions[]`, every row's `targetCandidates[]`, `migrationPath[]`, and `resolvedTargets[]`, and `restoreItems[]` are present and serialize as `[]`, never `null`, when empty. `reason` and `remediation` serialize as `null` when absent. Rebuild's canonical config fields are at the top level of command data; its nested apply result may mirror them.

The new event types and optional restore-item fields remain event schema version `1`; consumers follow the existing rule of ignoring unknown additive fields/types they do not yet render.

### Locked Default Labels

The engine authors each row's distilled `label`, `message`, nullable `remediation`, and technical details. The GUI renders them verbatim and does not map resolutions to replacement copy or recompute details from versions, candidates, module rules, or bundle data. The default engine labels are:

| Engine resolution | Default engine label |
|-------------------|-------------------|
| `direct` | **Compatible** |
| `migrate` | **Will be upgraded** |
| `unknown` or `legacy_unverified` | **Compatibility unknown** |
| `incompatible` | **Not supported** |

Advanced details display the engine-provided source/target instance versions, config-set and generation IDs, migration path, capture/restore module revisions, and stable reason verbatim. They are progressive disclosure of engine output, not inputs to GUI-side logic.

Explicit legacy v1 module lanes remain usable through existing consent, use `configSetId: "legacy"` plus the deterministic capture ID returned by `bundle.LegacyCaptureID(moduleId)`, and receive the engine label **Compatibility unknown** (`legacy_unverified`), never falsely incompatible. Anonymous inline actions without a module-lane association appear only as ordinary restore items; the GUI must not invent config-resolution rows for them. Invalid v2 provenance is shown as the engine's `unknown`/failure reason and never offered through a legacy fallback.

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
