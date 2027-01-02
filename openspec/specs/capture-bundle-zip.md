# Spec: Capture Bundle — Zip-Based Profile Packaging

## Overview

Capture produces a single portable zip artifact containing the app manifest, config module payloads, and metadata. This zip is the unit of portability for machine-to-machine transfer.

## Behavior

### Capture Output

- `endstate capture --profile "Name"` produces `Documents\Endstate\Profiles\Name.zip`
- Zip contains `manifest.jsonc`, `metadata.json`, and optional configuration payloads
- A legacy/schema-v1-only capture may use `configs/<module-id>/<files>` with flat restore entries
- A capture containing any schema-v2 config set uses `configs/<readable-dir>/<complete-relative-hierarchy>` — where `<readable-dir>` is a human-readable, path-safe label (sanitized module identifier plus a short hash suffix) recorded verbatim in `payloadRoot`, while the full `captureId` identity is retained as a manifest field — metadata schema `2.0`, manifest version `2`, and `configCaptures[]`
- Config bundling is automatic — no flag needed
- If no config modules match, zip contains manifest + metadata only (install-only profile)

### Config Module Matching and Instances

- Existing modules without `moduleSchemaVersion` load as schema v1 and keep their current matching and flat capture behavior
- Schema-v2 modules declare engine-owned package/path instance detectors, independently evolving config sets, and generation selectors
- Package detection preserves backend/ref and raw installed version. Path detection expands declared globs and may extract a named raw version
- Raw vendor evidence is retained; numeric dotted normalization is additional evidence, not a replacement
- Zero, one, or many instances may be found. Side-by-side instances remain distinct and capture never chooses the lexically newest or highest version
- Each config set must match exactly one declared generation; zero/multiple matches are reported and are not silently assigned
- Files matching `capture.excludeGlobs` are skipped
- A folder that names `includeGlobs` gives only the files that match one of its patterns
- Files listed in `secrets.files` are NEVER included

### Profile Discovery

Three formats recognized in `Documents\Endstate\Profiles\`:
1. `<name>.zip` — zip bundle (preferred)
2. `<name>\manifest.jsonc` — loose folder
3. `<name>.jsonc` — bare manifest (legacy)

Resolution order for `--profile "Name"`: zip → folder → bare manifest. First match wins.

### Apply from Zip

- `endstate rebuild --from "Name.zip"` is the Go engine's zip-consumption path: it extracts to a temp dir, installs apps, restores configs, verifies, then cleans up the temp dir after the full pipeline completes (the historical `apply --profile "Name.zip"` path was retired with the PowerShell engine)
- Config restore runs by default under rebuild and requires explicit `--confirm` consent; `--no-restore` opts out
- New engines explicitly dispatch manifest versions 1 and 2. Version-2 config payloads are resolved through `configCaptures[]`; invalid v2 provenance never falls back to flat restore

### JSON Output

Capture success response includes:
- `outputPath` — path to zip file
- `outputFormat` — `"zip"`
- `configsIncluded` — array of module IDs bundled
- `configsSkipped` — array of module IDs skipped
- `configsCaptureErrors` — array of capture error descriptions
- `bundleSchemaVersion` and `manifestVersion` — artifact compatibility versions
- `configCapture.configSets[]` — per-instance/per-set capture IDs, source version evidence, generations/fingerprints, capture module revisions, file counts, statuses, and reasons

## Invariants

### INV-BUNDLE-1: Zip is self-contained
The zip MUST contain all captured source payload and provenance needed on another machine, with no external payload references. Generation-aware target rules come from the restoring engine's pinned trusted catalog; the bundle never embeds executable target authority.

### INV-BUNDLE-2: Sensitive files never bundled
Files listed in `module.secrets.files` MUST NOT appear in the zip. Enforced at capture time. A module can state in `secrets.withoutLogin` which settings of such a file come in a new file that the capture writes; see the capability `capture-files-without-login`.

A folder named `.git`, `.hg` or `.svn` inside a captured folder MUST NOT appear in the zip, because the address of a remote in it can hold a token. No module needs to name it.

#### Scenario: A shipped module leaves the credentials of its app behind

- **WHEN** an app itself stores a credential in a file or a registry value: a saved login, a sign-in token, a generated key or the value of a password option
- **THEN** each module in the table of `go-engine/internal/bundle/shipped_credentials_test.go` MUST withhold every such place, so that no file name and no file content in the zip holds that credential
- **AND** such a place that is found later, in any shipped module, is a defect of that module
- **AND** free text that a person types (a command or a script) is not such a place, and the notes of the module name the captured item that holds it
- **AND** the settings that the module captures from other places are still in the zip
- **AND** the only exception is `settings.json` of the six editors that the next scenario names

#### Scenario: Six editors keep a settings file that can hold a login

- **WHEN** `vscode`, `vscodium`, `cursor`, `windsurf`, `arduino-ide` or `azure-data-studio` is captured before a capture can withhold single keys
- **THEN** the zip holds `settings.json` of that editor as it is, together with any login or key in it
- **AND** the notes of the module MUST name `settings.json` and the settings in it that can hold a login or a key

### INV-BUNDLE-3: Config capture failures don't block app capture
Missing or inaccessible config files are reported in `captureWarnings` and `metadata.json`. Manifest is always written.

### INV-BUNDLE-4: Install-only is always valid
A zip with only `manifest.jsonc` + `metadata.json` (no configs) is a valid profile. No warnings, no errors.

### INV-BUNDLE-5: Zip is inspectable
Users can unzip and review/edit contents. Unzipped folder is itself a valid loose-folder profile. A capture always writes such a zip. A locked copy, which only `endstate lock` makes at the wish of a person, opens with its password, and `endstate unlock` gives the unchanged zip back.

### INV-BUNDLE-6: Generation-aware payloads are structurally isolated
A v2 config capture exists only in `configCaptures[]` and has no flat restore entry. An engine that does not understand `configCaptures[]` may still process apps and explicit schema-v1 lanes, but cannot execute generation-aware bytes through the legacy path.

### INV-BUNDLE-7: Source provenance and target authority are separate
The bundle owns immutable source instance/version evidence, source generation/fingerprint, capture-time module revision, and payload bytes. The current trusted catalog pinned by the restoring engine owns target discovery, target generations, and migration edges. A revision difference alone is not incompatibility and never rewrites source facts.

### INV-BUNDLE-8: Payload hierarchy and integrity are complete
Each v2 payload lives under a `configs/<readable-dir>/` directory named by a human-readable, path-safe label plus a short hash suffix and recorded verbatim in `payloadRoot` (the full `captureId` remains the manifest identity). The payload preserves every relative parent directory, rejects duplicate destinations, and records relative path, byte size, and SHA-256 for every entry. Consumers resolve payloads through `payloadRoot`, never by parsing the directory name; integrity is verified before planning can lead to mutation.

### INV-BUNDLE-9: Source snapshots are inspectable, not executable
Canonical capture-time module snapshots live under `provenance/modules/` and are verified against their recorded content hashes. Restore never executes them or uses them as target/migration authority.

### INV-BUNDLE-10: Mixed bundles keep lanes separate
A manifest-v2 bundle may include explicitly identified schema-v1 flat payloads. Those remain `legacy_unverified` and may use the legacy consent/safety path, but cannot fill missing data or provide fallback for any `configCaptures[]` record.

### INV-BUNDLE-11: A zip is unpacked within limits
A zip can come from somebody else. The work, the memory, the number of files and folders and the disk space that it can cause are limited before they happen, whatever the zip says, and every zip that a capture can write passes.

- Opening a zip refuses it when it has too many files and folders, too many unpacked bytes, a path that is too long, too deep or outside the zip, two files of one path, or a file where another entry needs a folder. Folders that only a path names count too. All commands give the same error for it.
- The manifest and the metadata have a limit for their bytes and for their rows, which is checked before they are decoded. What all settings write together has the limits of the zip, because several can have one source. The folders on the way to their targets count too. Each path that a run expands has a limit for the expanded text.
- A file for Home Manager that is not in the zip is left out with a warning, and the rest of the zip runs.
- An extraction counts the bytes that come out and one block for each file and folder, stops before the disk is full, and removes what it unpacked when it fails.
- A file that a restore reads into memory has a limit. One over it fails its entry or its config set and leaves the target as it was.
- Capture refuses to write a zip that these limits refuse.
- `profile validate` and `profile inspect` take the zip itself and give the errors of the other commands for it. `profile inspect` unpacks it below the state folder and removes the unpacked files.

The list **Limits of a save** in `docs/contracts/cli-json-contract.md` has the numbers, and says which of them capture does not check.

## Metadata Schema

Schema-v1-only bundle:

```json
{
  "schemaVersion": "1.0",
  "capturedAt": "<ISO 8601>",
  "machineName": "<COMPUTERNAME>",
  "endstateVersion": "<version>",
  "configModulesIncluded": [],
  "configModulesSkipped": [],
  "captureWarnings": []
}
```

Generation-aware bundle (additive fields may be present):

```json
{
  "schemaVersion": "2.0",
  "manifestVersion": 2,
  "capturedAt": "<ISO 8601>",
  "machineName": "<COMPUTERNAME>",
  "endstateVersion": "<version>",
  "configModulesIncluded": [],
  "configModulesSkipped": [],
  "captureWarnings": []
}
```

The embedded manifest version `2` (not `metadata.json`) owns the compatibility-relevant records:

```json
{
  "version": 2,
  "apps": [],
  "configCaptures": [
    {
      "captureId": "<stable-capture-id>",
      "moduleId": "apps.example",
      "configSetId": "preferences",
      "sourceInstance": {
        "id": "<stable-instance-id>",
        "detectorId": "installed-package",
        "rawVersion": "27.4",
        "normalizedVersion": "27.4",
        "evidence": {}
      },
      "sourceGeneration": "g1",
      "sourceGenerationFingerprint": "<sha256>",
      "captureModule": {
        "schemaVersion": 2,
        "contentHash": "<sha256>",
        "snapshotPath": "provenance/modules/apps.example.json"
      },
      "payloadRoot": "configs/<readable-dir>",
      "payloadManifest": [
        { "relativePath": "settings/preferences.json", "size": 123, "sha256": "<sha256>" }
      ]
    }
  ]
}
```

## Non-Goals

- No `--zip` / `--no-zip` flags
- No encryption of a save by capture. A person can lock a copy with `endstate lock`
- No signing
- No remote transfer protocol
- No bundle signing or authenticity claim; SHA-256 fields are integrity checks
- No executable/shell/PowerShell migration code in modules or bundles
- No implicit reverse migration or newest-instance selection
