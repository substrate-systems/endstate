# Endstate Config Portability Contract (manifest v1 and v2)

**Status:** Stable
**Audience:** Engine, GUI, future automation

**Purpose**
Define the non-negotiable contract for configuration export, restore, and revert in Endstate.
Any engine or GUI change **must preserve the guarantees defined here**.

---

## 1. Core principle

For manifest-v1 bundles and schema-v1 modules, Endstate configuration portability is defined by **flat restore entries**.

A restore entry maps a **portable source path** to a **system target path**.

Manifest-v2 bundles add generation-aware `configCaptures[]`. Each record represents one independently evolving config set captured from one detected application/config instance. The engine resolves that record to trusted current-catalog restore actions before mutation. A generation-aware payload never receives a flat restore entry or legacy fallback path.

Flat entries and declared `endstate-restore` sets use restore primitives, backup, journaling, and revert. Declared `home-manager` sets use frozen activation, content verification, and configuration rollback. Compatibility and writer selection belong to the engine.

The bundle's source instance/version, generation ID, generation fingerprint, capture module revision, and payload bytes are immutable source facts. The current trusted catalog owns target discovery and migration knowledge. A module-revision difference alone is not incompatibility; if the same released generation ID now has a different fingerprint, the current generation must explicitly accept that historical fingerprint or resolution is `unknown` with `source_generation_definition_changed`.

Modules without `moduleSchemaVersion` remain schema v1 and unversioned. Schema-v2 modules declare independently evolving config sets and stable generations identified by `<moduleId>/<configSetId>/<generationId>`. App/version evidence selects exactly one generation for each set; zero or multiple matches remain unknown. A generation's positive `order` establishes forward direction only and never creates compatibility or a migration edge.

### Declared Linux settings writer

Both writers retain one `configCaptures[]` record, its selected observed files,
payload manifest, and immutable module snapshot. Capture does not duplicate
these files into `homeManager.settings.files`.

The selected current trusted module declares the writer. Compatibility values
`direct` and `migrate` describe generation compatibility; neither selects direct
file mutation. Both writers share integrity checks, migration staging, target
resolution, and optional-source handling. Staged input remains available until
its selected writer finishes.

The Home Manager bridge accepts regular-file `copy` declarations. Other
operations report local `settings_strategy_unavailable`; they never select
another writer. An absent optional source adds no placement or content check.

Apply composes captured placements with explicit settings or a configuration
wrapper. It preserves the original declaration. An explicit flake remains
independent: captured sets require a generated import module and remain skipped
with `home_manager_import_required` until the live files hold the captured
content, which reports `already_up_to_date`. Remediation carries its stable module
reference; `resolvedTargets` contains only actual target paths.

Standalone restore cannot activate Home Manager. It skips those sets with
remediation to use apply or rebuild, while independent direct sets continue.
Missing activation support never authorizes direct copying.

---

## 2. Restore entry contract

A restore entry represents the following logical mapping:

* type: `copy`
* source: `./configs/app/file-or-folder`
* target: `C:/System/Path/file-or-folder`
* backup: `true`
* exclude: `["**\\Logs\\**", "**\\Temp\\**"]` (optional)

**Guarantees**

* `source` is always a portable, relative path
* `target` is always a system path
* If the target exists before restore, a backup is always created, also without `backup: true`. When that fails, the entry is `failed` and its target is unchanged
* If the target does not exist, no backup is created
* The backup and a record of the change are on the disk before the target is written, so `revert` can undo a restore that stopped early

### Exclude patterns (directory copy only)

The optional `exclude` field allows skipping files/folders during directory copy restore operations.

**When to use**

Apps like PowerToys may have locked log files or runtime caches that prevent restore from succeeding. Exclude patterns let you skip these paths silently.

**Example: PowerToys**

```json
{
  "type": "copy",
  "source": "./configs/powertoys",
  "target": "%LOCALAPPDATA%\\Microsoft\\PowerToys",
  "backup": true,
  "exclude": [
    "**\\Logs\\**",
    "**\\Temp\\**",
    "**\\Cache\\**"
  ]
}
```

**Semantics**

* `exclude` is an array of glob-like patterns
* Patterns are matched against the relative path inside the source directory, with the matcher that `capture.excludeGlobs` uses
* A pattern of several names can begin with the last names of the target folder, without a wildcard: with the target `%APPDATA%\\App\\library`, `**\\App\\library\\files\\**` skips `files` directly in it
* `**` matches any path segment(s)
* Matching files/folders are skipped silently (no errors)
* An excluded file that is open in another program does not matter
* A file that is not excluded and cannot be written makes the entry `failed`. A file that is open in another program does not stop the other files of the folder (`cli-json-contract.md`, *Restore item status meanings*)
* Excluded paths do not appear in the journal as failures

**Common excludes**

* `**\\Logs\\**` - Application log directories
* `**\\Cache\\**` - Cache directories
* `**\\Temp\\**` - Temporary files
* `**\\*.lock` - Lock files

---

## 3. Export / restore symmetry

Export and restore are strict inverses for schema-v1 `copy` entries.

**Export (export-config)**

* Reads restore entries
* Copies from system target → portable source
* Writes results into an export snapshot
* Copies ordinary files only. A target that is a pipe, a device or a socket is left out with a warning, and so is a folder that holds the place of its copy in the export, and everything that is in the folder of the export already. In a folder that is copied, such files and links to folders are left out, and one warning names the first of them. A preview gives the warnings about the target itself
* Tries to leave 100 MiB free on the disk of the export, or a tenth of a disk that is smaller than 1,000 MiB. An entry that would need more is left out with a warning. This is no guarantee: other programs write too, and a file system can say late or not at all what is free
* Gives a copy the rights of the original on Linux and macOS, and its owner can always read and write it

**Restore (restore)**

* Copies from portable source → system target
* May overwrite existing system state
* May create new files or folders

This symmetry must always hold.

For schema-v2 config captures, the captured payload is immutable input. Direct restore may preserve the same generation; forward migration transforms a staging copy through an explicit current-catalog migration path. Revert restores concrete pre-run target state from the journal; it does not reverse the migration graph or alter the captured payload.

---

## 4. Model B source resolution (critical)

When resolving a flat schema-v1 restore entry source, the engine applies the following rule.

### When `--export <ExportRoot>` is provided

1. Resolve source from `<ExportRoot>/<sourceRelative>`
2. If not found, fallback to `<ManifestDir>/<sourceRelative>`

### When `--export` is NOT provided

Resolve source from `<ManifestDir>/<sourceRelative>`

**Rationale**

* Allows clean, reusable manifests
* GUI never rewrites manifests
* Enables restoring from arbitrary export snapshots

This rule applies identically to:

* restore
* validate-export

Generation-aware payloads resolve only from their declared `configs/<captureId>/` payload root and verified payload manifest. Model B fallback never supplies missing data for a `configCaptures[]` record.

---

## 5. Restore journaling (required)

Every **non-dry-run** restore that changes a target must write a journal file. A restore of files that changes none writes no journal, so `revert` undoes the restore before it.

**Journal path**

* `./logs/restore-journal-<RunId>.json`

**Journal guarantees**

* Written only for non-dry-run restores
* Written even if some restore steps fail after another step changed a target
* Deterministic and machine-readable

Each journal records:

* runId
* timestamp
* manifestPath
* manifestDir
* exportRoot (nullable)
* entries

Each entry records:

* resolvedSourcePath
* targetPath
* targetExistedBefore
* backupRequested
* backupCreated
* backupPath (nullable)
* action (restored / untouched / skipped_up_to_date / skipped_missing_source / failed); `untouched` is an entry that failed and left its target as it was
* error (nullable)

### Generation-aware journal intents

Each selected schema-v2 config set is a separate transaction. After staging and validation, the engine:

1. Creates every required backup.
2. Atomically persists a `pending` journal intent containing the capture ID, target instance ID, source/target generations, source-generation fingerprint, ordered migration path, capture-time and restore-time module revisions, concrete actions, and backup locations.
3. Commits the resolved actions and validates the target generation.
4. Atomically marks the intent `committed`.

A journal-intent failure occurs before target mutation. A commit, validation, or completion-record failure after mutation triggers immediate rollback from the same intent. Successful rollback marks the intent `rolled_back`; incomplete rollback blocks all later config-set mutation in that run.

Before any later restore-capable mutation, the engine scans for `pending` intents and attempts idempotent rollback. A file, folder or registry value that somebody edited, or that became a link, stays as it is and gets a journal of its own under the interrupted run, so `revert` can undo it. If recovery cannot prove complete restoration otherwise, the new run fails with `recovery_required` before new config mutation. A transaction that holds a desktop value and cannot be undone now is the exception: only a config set or an app preference that shares a target with it is skipped with `recovery_required`. A desktop value that changed after the interrupted restore stays as it is, and a config set of the same command that would write it is skipped with `setting_conflict`. App preferences, and a command whose only configuration is a Home Manager generation, wait for any other transaction, and for a record that cannot be used, only where it holds one of their targets too; see "Interrupted restore" in `cli-json-contract.md`.

---

## 6. Revert semantics (journal-based)

Revert is defined as **Undo the last restore** and is journal-driven.

Revert processes journal entries in reverse order:

1. If a backup exists → restore backup to target
2. Else if the target did not exist before restore and was restored → delete the created target
3. Else, when the restore changed the target → skip this entry, and report it as `kept`, because the content before it cannot be brought back
4. Else → no operation

A backup that the journal names but that is missing leads to step 3, never to step 2 or 4, and so does a backup of a registry value or key that cannot be parsed. An older entry of the same target is still undone, so it can replace the target. A backup that cannot be read now fails the revert, and the message names the target, the backup and the way to go on. The next revert reads every backup of an unfinished entry again, so it goes on with what the backup holds then. A target that became a link, or a folder that holds something that cannot be copied, such as a socket or, on Windows, a link, stays as it is and is reported as `kept` too. The other entries are undone and the journal is closed.

**Explicit non-goals**

* Do not revert skipped_up_to_date entries, or file and folder entries that failed and left their target as it was
* Do not invent backups
* Do not guess prior state

If no suitable journal exists, revert must clearly report that nothing can be reverted.

For generation-aware entries, revert uses the recorded concrete actions and backups. Generation lineage is audit data; revert never invents or executes a reverse migration.

---

## 7. CLI contract (stable)

The GUI and automation may rely on the following behaviors.

**Export**
`export-config --manifest <path> [--export <snapshotRoot>] [--dry-run]`

`export-config` reads `source` and `target` as a restore does, also with variables and `~`, and writes only in the export folder. It leaves out an entry whose `source` is somewhere else: an absolute path, a path with `..`, or a link that leads out of the export folder. It counts the entry in `skipCount`, names its source in `warnings`, gives an item event with the status `skipped` and the reason `outside_export`, and goes on with the other entries. A dry run says the same for the `source` itself. Only the run finds such a link further inside a folder that it copies: it then stops that entry, and the files that it copied before stay in the export folder. It also does not write `manifest.snapshot.jsonc` through such a link.

**Validate**
`validate-export --manifest <path> [--export <snapshotRoot>]`

Every source of an export is a file or folder of the export folder. `validate-export` reads a source as a restore reads it. A source that is somewhere else is an error, also for an `optional` entry and also when the file exists: an absolute path, a path with `..`, or a link that leads out of the export folder. Its item event has the status `fail` and the reason `outside_export`, or `network_path_not_checked` when it leads to a network share. A missing source of an `optional` entry stays a warning.

**Restore**
`restore --manifest <manifest or save> [--export <snapshotRoot>] --enable-restore [--dry-run] [--restore-target <captureId>=<targetInstanceId>]`

**Revert**
`revert [...]`

Behavior must conform to this contract regardless of CLI help formatting.

`--restore-target` is repeatable on apply, standalone restore, and rebuild. Module-level `--restore-filter` runs first; it selects the manifest's `homeManager` configuration, and restore entries that belong to no module of the catalogue, only by the word `_manifest`. Malformed mappings, duplicate mappings for one capture ID, and unknown capture IDs are input errors before installation or configuration mutation. A well-formed mapped target that is absent or incompatible after final post-install detection skips only that config set; successful installation remains intact.

---

## 8. Canonical directory layout

**User-authored (GUI-managed)**

* `%USERPROFILE%\\Documents\\Endstate\\Modules`
* `%USERPROFILE%\\Documents\\Endstate\\Bundles`
* `%USERPROFILE%\\Documents\\Endstate\\Profiles`

**Generated / runtime**

* `./exports/<RunId>/...`
* `./logs/restore-journal-<RunId>.json`

**Generation-aware bundle layout**

* `./configs/<captureId>/...` — hierarchy-preserving config-set payload
* `./provenance/modules/...` — canonical, non-executable capture-time module snapshots
* `manifest.jsonc` version `2` with `configCaptures[]`
* `metadata.json` schema `2.0`

---

## 9. Stability rule

Any change that alters:

* source resolution
* restore behavior
* journaling
* revert semantics

**must update this document in the same commit.**

This document is the **single source of truth** for GUI and engine alignment.

---

## 10. Definition of done

Config portability is GUI-grade when:

* Restore consumes export snapshots without manifest edits
* Restore always journals state changes
* Revert reliably undoes restore effects
* The GUI never needs file-level compatibility or migration knowledge
* Generation-aware restores resolve every config set before mutation
* Side-by-side targets are never resolved by a hidden newest-version rule
* Captured source provenance remains unchanged while the pinned current catalog owns target rules

---

End of contract.
