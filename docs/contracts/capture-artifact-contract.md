# Capture Artifact Contract

This document defines the invariants for capture operations and their artifact outputs.

## Invariants

### INV-CAPTURE-1: CLI Availability

**If the engine CLI is not found, capture MUST fail with a structured error.**

- Error code: `ENGINE_CLI_NOT_FOUND`
- Error must include `hint` field with actionable remediation
- GUI must surface this error with Settings action

```json
{
  "success": false,
  "error": {
    "code": "ENGINE_CLI_NOT_FOUND",
    "message": "Engine CLI not found. Repo root not configured.",
    "hint": "Run 'endstate bootstrap' or configure Engine path in Settings."
  }
}
```

### INV-CAPTURE-2: Manifest File Existence

**Capture success (`success: true`) requires the manifest file to exist and be non-empty.**

- If manifest file does not exist after capture: `success: false`
- If manifest file is empty (0 bytes): `success: false`
- Error code: `MANIFEST_WRITE_FAILED`

```json
{
  "success": false,
  "error": {
    "code": "MANIFEST_WRITE_FAILED",
    "message": "Capture completed but manifest file was not created at: <path>",
    "hint": "Check disk space and write permissions."
  }
}
```

### INV-CAPTURE-3: GUI Error Surfacing

**GUI must display specific, actionable messages for known error codes.**

| Error Code | GUI Toast Message |
|------------|-------------------|
| `ENGINE_CLI_NOT_FOUND` | Use `error.hint` or "Engine CLI not found. Configure Engine path in Settings." |
| `MANIFEST_WRITE_FAILED` | Use `error.message` |
| `CAPTURE_BLOCKED` | Use `error.message` |
| Other | Use `error.message` or "Capture failed" |

### INV-CAPTURE-4: No Draft on Failure

**GUI must NOT create or persist a draft if capture failed.**

- If `success: false`: do not call `saveDraft()`
- If `success: false`: do not set `pendingCaptureDraft`
- Error state must be surfaced via toast and action status

## Error Code Reference

| Code | Cause | Remediation |
|------|-------|-------------|
| `ENGINE_CLI_NOT_FOUND` | Repo root not configured or CLI path invalid | Run `endstate bootstrap` or configure in Settings |
| `MANIFEST_WRITE_FAILED` | Disk full, permissions, or capture subprocess failure | Check disk space and permissions |
| `CAPTURE_BLOCKED` | Guardrail blocked operation (e.g., non-sanitized write to examples) | Use correct flags or output path |
| `CAPTURE_FAILED` | Generic capture failure | Check engine logs |

## Verification

- INV-CAPTURE-1, INV-CAPTURE-3 and INV-CAPTURE-4 are rules for a client, because an engine that is not there cannot answer. Check them in the client.
- INV-CAPTURE-2 is a rule for the engine. `endstate capture` looks at the manifest after it has written it, and gives the error when the file is missing or empty. No automatic test covers this error.

### INV-CAPTURE-5: Bundle Output

**Capture produces a zip-container bundle as the default output format, named `.endstate`.**

- Output path: `Documents\Endstate\Profiles\<ProfileName>.endstate`
- `.endstate` is the same zip container under a first-class extension — renaming it to `.zip` and opening it in any archiver is supported and deliberate. Capture never writes a locked file: only `endstate lock` makes one, as a second file, and only when a person asks for it. The legacy `.zip` extension is accepted as input forever.
- An explicit `--out` that already names a bundle (`.endstate` or `.zip`, case-insensitive) is honoured exactly as given
- Zip contains at minimum: `manifest.jsonc` + `metadata.json`
- Before a new save gets its place, the engine prepares a restore of it, as `restore` and `apply` do before they change anything, for the system of the save. This changes nothing on the computer. When they would refuse the save as a whole, the command fails with the reason, the new save is not written, and an earlier one at that place stays byte for byte. When the engine cannot make the check, for example because the disk is full, the result is the same, and the error names that cause and no refusal. This holds for each command that writes a save: every form of `capture`, `saves refresh`, the daily run, and `saves keep`, which checks the file of the person before it keeps it, also when the kept copy is that file unchanged. A run of the module validation does not do this, because it restores its save itself
- Config payloads are automatically bundled when config modules match captured apps
- The makers and the icons of the apps are in `app-looks/`, when this computer or the earlier save of `--update` has any (`profile-contract.md`). A missing icon is no failure
- Sensitive files (listed in `module.secrets.files`) are NEVER included in the zip. The engine opens a file, asks the system which file that is and where it lies, and copies from that same open file. So a link counts as the file that it leads to, in a folder that the module captures and in place of a file that it captures. A listed file stays out under each of its names: also when the listed name is itself a link, under a hard link, and when a pattern matches a name that only a link to a folder reaches. For a listed link that leads to no file at that moment, the place that it names stays out. When a listed link leads to another folder that the module captures, that folder stays out and a warning names it. A copy of its content under a name that nothing lists is a file of its own. A file that the system cannot tell from others is left out, and a warning names it. In a pattern, `**` stands for any number of folders, also for none, and `*` for a part of one name. A pattern with `**` and no other wildcard also withholds a copy whose longer name has the name of the pattern in it, such as `login.json.old`. A `*` elsewhere in the pattern turns that off, so an author writes the name with a `*` on both sides. A pattern that matches a folder withholds all that lies below it, with a wildcard and without one
- A module can state in `secrets.withoutLogin` which settings of such a file may come. The engine then parses the file, takes out what the rule does not let through, and writes a new file into the zip. It writes it only when the rule changes nothing more in the result, and when each address in it has a form without a login. Else the file stays out as before. The rule holds for the one `capture.files` entry with the same text. For every other entry, link and name the file stays a listed file.
- For a pattern with `**` or without a root, the engine looks through the folders that the module captures, or through the folder that the pattern names before the `**`, once per module and capture. So such a pattern should name a folder of the app and not a whole home folder. The search goes through links to folders too, and behind such links it ends for each module after 300,000 names or 30 seconds. Then the engine cannot say what is private, so it leaves out the settings that it cannot judge, and a warning names them and the link. On Windows the search looks at a network share only when captured settings of the module lie on that share, with the same limit, and it looks at no other share that a link leads to
- A pattern can use the variables of the engine, such as `${home}` and `${xdg.config}`, and those of an app that was found, such as `${instance.root}`. The value counts letter by letter, also when it has a `[` or a `*`. A pattern with an app variable without a value, or with a `${name}` that neither the engine nor the environment knows, refuses the settings of the module or of the config set. An engine variable of another system names nothing here
- For what `capture --update` takes over from an earlier save, names and places count, with the patterns of now. Which file it is on this computer, and which other names lead to it, do not count there. An update with `--only` keeps a listed file of an app that it does not name, and a warning names the file; see **Updating a Save (`capture --update`)** in `cli-json-contract.md`
- On Linux, a module of version 1 has a part in the save when it names a place there for one of its files (`capture.files[].across.linux`) and the save has an installed app whose package the module names. The save then holds these files and nothing else of the module. A path of the save never decides where a file is read; the catalogue does. The files come from the copy of the app that is there, and from the one with more settings files when there are two. When both have as many, the one whose newest settings file is newer goes first, and then the Flatpak. A folder counts by the files in it. The `target` in the save is the place that the module declares, with `~/.config` for `${xdg.config}` and `~/.local/share` for `${xdg.data}`. An engine that restores it takes both spellings for one place and follows `XDG_CONFIG_HOME` and `XDG_DATA_HOME`. An older engine on Linux looks for the copy of the app that is there for most of these modules. It does not look whether the app runs or has to start first, and it does not follow these variables. The save does not hold the right to execute a file. Everything that `secrets.files` or `excludeGlobs` names below the Windows folder counts at the same place below the Linux folder. A validation run has no package manager, so it holds none of these files
- From the folders of these files, a save on Linux leaves out a name that Windows cannot store, and the second of two names that differ only in capital letters. A warning names each one. So the same save opens on Windows
- A file that a pattern in `capture.excludeGlobs` matches below a captured folder is not in the zip. A pattern of several names can begin with the last names of the captured folder itself. Only names without a wildcard can stand for that folder. For a link, `excludeGlobs` and `includeGlobs` count at the place that it leads to as well
- A capture containing any schema-v2 config set uses bundle metadata schema `2.0` and embedded manifest version `2`
- Generation-aware payloads exist only under `configs/<captureId>/` and are referenced only by `configCaptures[]`; they never receive a flat restore entry

### Portable manifest fields

`captureOs` identifies the operating system. The optional `settings` array carries `appId`, `moduleId`, `id`, `sourceOs` and a typed `value`.
Only declared values from matching applications qualify. Sanitized capture omits these values.
`sourceInventory` groups native package names by manager. App `equivalents` names matching native packages.
The optional `sourceInventorySections` maps a manager to its package names and the section each name was filed under, for example `{"apt":{"libfoo1":"libs"}}`. Only managers that file packages by section write it. A name that has no section is left out. A reader must treat a missing field or name as unknown, never as a program.
A Flatpak declaration needs `driver: "flatpak"` and `refs.linux`. A missing reference produces `FLATPAK_DRIVER_REQUIRES_LINUX_REF`.
An unknown manager produces `UNSUPPORTED_PACKAGE_MANAGER`. The engine rejects pruning with `additiveOnly: true`.

### INV-CAPTURE-6: Config Capture Failures Don't Block

**Config file capture failures MUST NOT prevent successful app capture.**

- If a config file is missing or inaccessible, capture still succeeds
- Failed config captures are reported in `configsCaptureErrors` (JSON output) and `metadata.json`
- The manifest is always written to the zip

### INV-CAPTURE-7: Install-Only Is Valid

**A zip with only `manifest.jsonc` + `metadata.json` (no configs) is a valid, successful capture.**

- No warnings, no errors for missing configs
- Matches UX guardrail: install-only profiles are successful outcomes

#### The record of files on a disk

`files copy` with `--setup <file.endstate>` or `--setup-record <file.endstate>` adds the optional object `personalFiles` to `metadata.json` of a saved setup: `disk`, `folder`, `runId`, `files`, `bytes` and `date`.

- It names what was chosen and where. It holds no path and no name of a file, and it is no proof that the files arrived.
- It changes nothing else in the setup. An engine that does not know it ignores it.
- A setup that was made with `--share` never has it; the command refuses to add it.
- A locked setup cannot get it. `--setup-record` adds it before `lock`, and it is there again after `unlock`.

### INV-CAPTURE-8: Module Schemas Remain Distinct

**Existing modules without `moduleSchemaVersion` remain schema v1 and retain flat capture/restore behavior.**

- Generation-aware declarations require `moduleSchemaVersion: 2`
- A schema-v1 payload is reported as unversioned/`legacy_unverified`; the engine never fabricates an application version or config generation for it
- A manifest-v2 bundle may contain explicit schema-v1 flat lanes beside `configCaptures[]`, but a flat lane can never supply data or fallback behavior for an invalid schema-v2 capture

### INV-CAPTURE-9: Per-Set Source Provenance Is Immutable

Every successful generation-aware config-set capture records:

- `captureId`, `moduleId`, and `configSetId`
- source instance ID, detector ID, raw version evidence, and normalized numeric dotted version when available
- source generation and canonical source-generation fingerprint
- capture-time module schema version, canonical content hash, and inspectable snapshot path
- payload root and a manifest of relative path, byte size, and SHA-256 for every payload entry

Capture keeps side-by-side instances separate. It never labels one preferred/latest or silently collapses two detected roots into one record.

### INV-CAPTURE-10: Payload Layout and Provenance Are Verifiable

- Complete relative path hierarchy is preserved under `configs/<captureId>/`
- Duplicate portable destinations reject the affected config-set capture rather than overwriting by basename
- Canonical module snapshots live under `provenance/modules/`, are non-executable, and are verified against their recorded hash
- Hashes detect bundle corruption or internal inconsistency; they do not provide authenticity or signing

### INV-CAPTURE-11: Legacy Engines Cannot Reach V2 Payloads

A released manifest-v1 engine may still process application declarations or explicitly represented legacy lanes in a v2 bundle. Structural isolation is therefore mandatory: because generation-aware bytes have no flat restore entry, an engine that does not understand `configCaptures[]` has no executable legacy path to them.

### INV-CAPTURE-12: Capture Envelope Reports Compatibility Version

Generation-aware capture JSON adds `configCapture.configSets[]` and reports bundle schema `2.0` plus manifest version `2`. Each config-set row includes its capture/source identity, source generation and fingerprint, capture module revision, file count, status, and reason. Existing `configCapture.modules`, `configModules`, and schema-v1 capture fields remain backward compatible.

## Related Documents

- [CLI JSON Contract](./cli-json-contract.md) - Standard error codes
- [GUI Integration Contract](./gui-integration-contract.md) - GUI behavior requirements
- [Profile Contract](./profile-contract.md) - Profile format and discovery rules
