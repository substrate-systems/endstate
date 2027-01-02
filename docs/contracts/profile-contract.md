# Endstate Profile Contract (manifest v1 and v2)

This document defines the canonical profile manifest contract for Endstate. Both the Endstate engine (CLI) and Endstate GUI adhere to this contract.

## Overview

A **profile** describes a desired machine state. Profiles exist in three formats:

1. **Bundle** (`<name>.endstate`, or the legacy `<name>.zip`) — preferred format containing manifest, config payloads, and metadata
2. **Loose folder** (`<name>\manifest.jsonc`) — unzipped bundle or manually assembled folder
3. **Bare manifest** (`<name>.jsonc`) — single JSON/JSONC/JSON5 file (legacy, install-only)

The engine is the authority on what constitutes a valid profile; the GUI relies on the same contract for discovery and validation.

## Profile Formats

### Format 1: Bundle (Preferred)

A zip container — written as `<name>.endstate`, and still accepted as `<name>.zip` — holding either a legacy/schema-v1 layout or a generation-aware layout. The extension is matched case-insensitively; `.endstate` is a rename, not a new format, so a bundle renamed to `.zip` opens in any archiver. A file that `endstate lock` wrote is the exception: it opens only with its password, and it is no profile until `endstate unlock` has made an ordinary bundle of it. A bundle looks like this:

```
<name>.endstate
├── manifest.jsonc          # App list (standard profile manifest)
├── configs/                # Config module payloads (optional)
│   ├── <module-id>/
│   │   └── <files...>
│   └── ...
├── app-looks/              # Makers and icons of the apps (optional)
│   ├── index.json
│   ├── 1.png
│   └── ...
└── metadata.json           # Capture metadata
```

**`app-looks/`** holds what a screen shows of the apps. Both layouts can have it. It is no part of the manifest, so it changes no hash, and a save without it is complete. `index.json` names the maker and the icon file of each app by its `id` in the manifest:

```json
{ "apps": { "example-notes": { "maker": "Example Software", "icon": "1.png" } } }
```

- An icon is a PNG of at most 128 pixels on each side and 64 KiB. All icons of a save have at most 8 MiB. The engine draws and numbers these files itself, so they hold the picture and nothing else.
- With `--share`, the folder has nothing of an app that no package manager knows. With `--portable`, there is no folder.
- A reader MUST take the folder for the data of a stranger. The engine follows no link, reads only its own file names, and decodes and writes each icon anew. An entry that is damaged, too large or there twice counts as absent, without an error or a warning. To show icons, use `plan` or `profile inspect`, and do not read the folder.
- `apply` and `rebuild` do not unpack the folder. An engine that does not know it ignores it.

Generation-aware payloads use stable capture IDs and include inspectable provenance:

```
<name>.endstate
├── manifest.jsonc          # version: 2; configCaptures[]
├── configs/
│   └── <capture-id>/       # complete relative payload hierarchy
├── provenance/
│   └── modules/            # canonical, non-executable source module snapshots
└── metadata.json           # schemaVersion: "2.0"
```

**`metadata.json` schema:**

```json
{
  "schemaVersion": "1.0",
  "capturedAt": "2026-02-16T20:00:00Z",
  "machineName": "DESKTOP-ABC123",
  "endstateVersion": "0.1.0",
  "configModulesIncluded": ["vscode", "claude-desktop"],
  "configModulesSkipped": [],
  "captureWarnings": []
}
```

A zip with only `manifest.jsonc` + `metadata.json` (no `configs/`) is valid (install-only profile).

For metadata schema `2.0`, `metadata.json` additionally identifies `manifestVersion: 2`. Compatibility-relevant per-set source provenance lives in the embedded manifest's `configCaptures[]`; metadata summarizes the artifact and does not become target authority.

### Format 2: Loose Folder

A directory containing at minimum `manifest.jsonc`:

```
<name>/
├── manifest.jsonc
├── configs/                # Optional
│   └── ...
└── metadata.json           # Optional
```

An unzipped zip bundle is a valid loose folder profile.

A bundle is read as its archive. The engine takes these files from the archive: the source of each `restore` entry, each file in `homeManager.settings.files`, the file of `homeManager.config`, and the payload and the module copy of each captured set. A bundle that names one of them elsewhere is refused, or that part is left out (`config_not_carried` in the CLI contract). With `--export DIR` in `restore` or `apply`, the source of a `restore` entry comes from DIR when DIR has it. A bundle with `includes` is refused. This is about where files come from, not about what a setup does. A setup also names the places where it writes and deletes, and a path in it can be on another computer. The engine does not refuse a setup for these things, and the list is not complete: a package reference and `homeManager.flake`, which it hands on and which can name a folder or an address; what `homeManager.config`, `homeManager.flake` and `homeManager.settings` make Home Manager run as the person; where the link of a secret leads and which text its variable gets; and whether a settings file holds commands for its program. For a folder or a plain setup file of version 1, `apply`, `rebuild` and `restore` do not require that the source of a `restore` entry or a file for Home Manager is inside its folder.

### Format 3: Bare Manifest (Legacy)

A single `.jsonc`/`.json`/`.json5` file. Install-only — no config payloads.

---

## Manifest Schema Version

- **Generation-Aware Version:** `2`
- **Minimum Supported:** `1`

Profile versioning follows these rules:
- The `version` field is a **number** (not a string)
- Version `1` remains supported for legacy/schema-v1 flat restore payloads
- Version `2` is required when any generation-aware `configCaptures[]` record is present
- Version `3` is written for a save that has an app in `leftOut` or in [`waitingApps`](#apps-that-wait), and for no other file. Its member `form` is `1` or `2`, and the rest of the file is read as that version. When the last such app is in the save again, the next save has version `1` or `2`
- Future versions will be backward-compatible where possible
- A new field needs a new version when its absence changes what is installed, saved, left out or removed: an engine that does not know the field must refuse the file, and never read it as if the field were not there. A field that only says more about what the file already holds needs none
- `unreadApps` alone keeps version `1` or `2`: it records gaps in the capture, and its absence changes no setup action or choice. An engine that does not know it does not know `readSources` either, and a save without `readSources` counts as one that read no source completely
- `unreadSources` follows the same version rule as `unreadApps`. An older engine ignores the field and can drop it when writing a save again
- A save of version `1` or `2` that has `leftOut` comes from a build between two releases. Endstate reads it as it is, and writes version `3` at its next save
- `manifestVersion` in `metadata.json` and in the answers of the commands is the form, `1` or `2`, also for a save of version `3`

New engines explicitly dispatch and validate versions 1 and 2, and a file of version 3 by its `form`. Version-2 data that is malformed never falls back to version-1 restore behavior. Released version-1 engines may still process application declarations and explicit legacy lanes, so generation-aware payload safety comes from structural isolation: v2 payloads have no flat restore entry.

---

## Profile Signature (Validation)

A file is considered a **valid profile manifest** if and only if:

### Required Fields

| Field | Type | Description |
|-------|------|-------------|
| `version` | number | Must be supported integer `1` or `2`, or `3` with `form` |
| `apps` | array | Array of app entries (may be empty) |

### Optional Fields

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Profile name (human-readable identifier) |
| `captured` | string | ISO 8601 timestamp of when profile was captured |
| `includes` | array | Paths to included manifest files. An include on a network share, or one that leads there through a link, is not opened and fails with `MANIFEST_VALIDATION_ERROR`, unless the including manifest lies on that share. A file outside the folder of the root manifest is loaded, and `plan`, `apply`, `restore`, `rebuild` and `verify` name it in the warning `include_outside_setup` |
| `restore` | array | Configuration restore operations |
| `verify` | array | Verification steps |
| `configModules` | array | Config module references |
| `exclude` | `string[]` | Package refs to remove from merged app list (composition); an app that carries one for any platform is removed |
| `excludeConfigs` | `string[]` | Config module IDs to suppress from restore (composition) |
| `configCaptures` | array | Version-2 per-instance/per-config-set provenance and payload records; required for version 2 |
| `additions` | array | What the person added to an app, see [What a person added to an app](#what-a-person-added-to-an-app) |

### What a Person Added to an App

`capture` lists the extensions of editors and the tools that a package manager of a language installed. It reads the files that those programs keep and starts none of them. An addition is in the list also when the save has no row for its app.

```jsonc
"additions": [
  { "kind": "vscode", "name": "example.linter", "version": "1.2.3", "source": "shop", "app": "apps.vscode" },
  { "kind": "npm", "name": "@example/tool", "version": "1.0.0", "source": "unknown", "app": "apps.nodejs" },
  { "kind": "uv", "name": "own-tool", "version": "0.1.0", "source": "other", "app": "apps.uv" }
]
```

| Field | Type | Description |
|-------|------|-------------|
| `kind` | string | `vscode`, `vscodium`, `cursor`, `windsurf`, `npm`, `pipx`, `uv`, `cargo`, `go` or `dotnet` |
| `name` | string | The name in the form of its kind: `publisher.name` for an extension, the package for a tool |
| `version` | string | The installed version. Absent when the list does not have it. A setup installs the newest version |
| `source` | string | `shop`: the list names the public shop. `other`: it names an address, another index or another registry, or the settings of the tool name one, or Endstate could not read or understand them all. `unknown`: neither the list nor these settings name one. A tool of .NET is always `unknown`, because Endstate does not read the settings of .NET |
| `app` | string | The module of the app that has the addition, when the catalogue has one |

- The address of another source is in no field. The save says only that there was one.
- A list has at most 20000 entries in a bundle. `capture` writes at most 5000.
- `name` is data. An engine starts nothing for a name that has not the form of its kind, and names the entry as `refused`.
- No run installs an addition unless `--install-added` asks for it. See [cli-json-contract.md](cli-json-contract.md#what-a-person-added-to-an-app-additions).
- An engine that does not know the list ignores it. An unknown `kind` is no error: it is `by_hand`.
- A save of an earlier release has no list, but it can hold the `extensions.json` of an editor. A setup takes the names out of that file.
- A file made with `--share` or `--sanitize` has no list.

### What a Capture Saw

`capture` writes two fields for each entry of `apps`. They record what the computer had. They ask for nothing, so `apply` and `verify` ignore them, and a file for others has neither (see *Version capture and pinning* in [cli-json-contract.md](cli-json-contract.md)).

| Field | Type | Description |
|-------|------|-------------|
| `seenVersion` | string | The installed version, as its source writes it. Absent when the source gave no exact version |
| `seenSource` | string | Where the app came from on that computer. It can differ from the install that `refs` and `driver` name |

`seenSource` is `winget`, `msstore`, `chocolatey`, `flatpak`, `snap`, `brew`, `dnf`, `apt`, `zypper` or `pacman` for a package manager. `uninstall_list` is an app that only the Windows list of installed software has. `nix` is the profile of Endstate, and `nix_user` the person's own Nix profile. `other` is a program that no package manager reported, or on macOS an app in a folder of apps that none brings. A reader treats a word that it does not know as a source of its own. A file without the fields is valid. The field `version` is the version that a person asked for, and only `capture --pin` on Windows writes it.

### What a Capture Read and Left Out

`capture` also writes optional fields about the save as a whole. A later comparison of the computer with the save uses them to tell a new app from one that was left out. `plan`, `apply` and `rebuild` show what the capture could not read. These fields ask for no action. A file without them is valid. A file made with `--share`, `--portable` or `--sanitize` has none of them, except that one made on Linux with `--share` or `--portable` has `missingSettings`.

| Field | Type | Description |
|-------|------|-------------|
| `leftOut` | array | The apps that the capture found and that `--only`, `--exclude` or `--exclude-store-apps` kept out of the save, by `source` and `ref`, with `name`, `key`, `publisher` and `version` when they are known. `also` has earlier values of the same app, or its other entries of the uninstall list, in the same form. `by` on the entry and on each name of `also` says who gave that name. A save that has this field has `version` 3. Absent when there are none |
| `waitingApps` | array | Only in a kept save: the apps that [wait](#apps-that-wait). Absent when there are none |
| `readSources` | `string[]` | The sources of which the capture knows all apps: each one that answered, and each one that is not installed and has no app in the save. Absent when there are none |
| `unreadSources` | `string[]` | The sources that failed or returned only part of their list, and in an update those of the earlier save of this computer that were not read since. A source that a new capture did not ask is not in it. Absent when there are none |
| `unreadApps` | array | The apps that are on the computer and that the save does not hold, by `source` and `ref`, because their source could not read them. Or nobody could say which app it is: a package without a name in an update, or an entry of the uninstall list that can belong to a package whose manager failed or gave no details, except one with the name of exactly one package of a Winget without details. On macOS an entry with the source `other` has the path of an app, or of a folder of apps, as its `ref`. A Windows uninstall entry includes its display `name` when known. It has `unmatched: true` when it could belong to a package whose ownership the capture could not establish. Both fields are optional and need no version change. A later comparison does not call the entry new. Absent when there are none |
| `unreadSettings` | `string[]` | The modules whose settings the capture could not read or did not look for, or only in part. `*` stands for all of them: the capture had no catalogue of settings. Absent when there are none |
| `missingSettings` | object | Only in a save from Linux: the modules that the answer of the capture names as without their settings. `all` has those of which the save has no settings, and `some` those of which it has a part. Both are sorted lists of module IDs without a path or a name of a person, so a shared save has them too. An empty object says that the capture named none. A command that adds an app to the save later also adds its module: `saves keep` when the save before names it, and `saves refresh`, `install-updates` and the daily run when no save from Linux has its settings, or only a part. Absent when the capture had no catalogue of settings, with `--sanitize`, and in a save of an older Endstate. A reader MUST ignore an ID that its catalogue does not have. An engine that does not know the field ignores it |
| `computerId` | string | 128 random bits as 32 lowercase hexadecimal digits, the same in each save of one user on one computer. It says nothing about the computer. Absent when the engine could not read or write it |

```jsonc
{
  "leftOut": [
    { "source": "winget", "ref": "Example.Mixer", "name": "Example Mixer", "key": "ExampleMixer_is1", "publisher": "Example", "by": "person" },
    { "source": "uninstall_list", "ref": "ExampleStudio_is1", "name": "Example Studio", "key": "ExampleStudio_is1", "publisher": "Example", "by": "person" }
  ],
  "readSources": ["chocolatey", "uninstall_list", "winget"],
  "computerId": "0123456789abcdef0123456789abcdef"
}
```

`source`, `readSources` and `unreadSources` use the words of `seenSource`, in small letters. `ref` is the name that the app has in that source, which can differ from the install in `refs`. From `source` alone a reader knows what kind of name `ref` is, and no entry has an empty `ref`:

- `uninstall_list`: the key of the entry.
- `nix`, `nix_user` and `other`: an ID of Endstate and no package, because the reference of a Nix package changes with each package set. It is the ID that the capture gave the app: the name of the package or the program, and when another app of that capture has this ID already, the name of its source after it, and then a number. So it is the ID of the row of the app, unless a person gave the row another one. A computer that has another app with the same name can give the app another ID, and the entry does not find the app there.
- `by_hand`: the ID of the row in this save, for an app whose row has no other name by the rule below. The entry counts for a save that has this row. On Windows it is also the ID of an app that Endstate installed from a link, and the next update then does not add this app.
- Every other source: the name of the package there, with `cask:` in front of a Homebrew cask. This is also the package of an app that only another system installs: a save from Windows that is kept on Linux leaves such an app out as `winget` with its package there.

One rule gives a row of a save its name in `leftOut`. It reads the row alone, so `capture --update`, `saves keep` and `saves refresh` write the same name for one row, on every system:

1. `uninstall_list` with the key, when `seenSource` is `uninstall_list`, or when the row has no `seenSource`, no package in `refs`, and `fingerprint`.
2. `nix`, `nix_user` or `other` with the ID, when `seenSource` is that source.
3. Any other `seenSource` with the package that the row has for that source: the one in `refs`, read in the order `windows`, `linux`, `darwin`, else the first name of that source in `equivalents`.
4. Without `seenSource`, each package in `refs`, in that order. The first one is the name of the entry, and each other one is in `also` with `by` `source`. A Nix package stands there as `nix` with the ID of the row.
5. `by_hand` with the ID of the row, when the row has none of these. That is also a row that has no package for its `seenSource`, and a row of the uninstall list without a key.

A package in `refs` belongs to the manager that `driver` names. Without `driver` it is a package of Winget or of the Store on Windows, and of Nix on Linux and macOS. An app that a capture finds installed has the name that its source reports there, which is the reference that the capture writes into its row.

`key` is the key of the app in the uninstall list of Windows, and `publisher` is its publisher there. On macOS an entry with the source `other` has the path of the app as its `key`, written like `manual.verifyPath`. It tells copies of one app apart, and an update takes the new path when the app moved. The rest of this paragraph is about Windows. That list shows the app also while its package manager does not answer. With `name` they show that an installed app can be the left-out one after an update that gave it another key. That is a likeness and no proof, so it moves no choice: the entry stays as it is, the installed app is in neither list, and `capture --update` asks with `uncertain_match_left_out` at each such change, until the person names the app with `--only` or `--exclude`. `version` is the installed version, from the uninstall list if that has one. It is there only when `name` alone does not tell which number in it is the version, as in `Example Notes 2`.

An app of `leftOut` has one entry. When an update finds it under another name, key or source, the entry gets these values, and `also` keeps the earlier ones:

```jsonc
{
  "source": "winget", "ref": "Example.Mixer", "name": "Example Mixer", "key": "ExampleMixer3_is1", "publisher": "Example", "by": "person",
  "also": [{ "source": "uninstall_list", "ref": "ExampleMixer_is1", "name": "Example Mixer", "key": "ExampleMixer_is1", "publisher": "Example", "by": "source" }]
}
```

A name is in `leftOut` or in `also` for one of two reasons, and `by` on the name says which one:

| `by` | The name is there because |
|------|---------------------------|
| `person` | The person kept the app that had this name out of the save: a capture found it, and `--only`, `--exclude` or `--exclude-store-apps` kept it out, or its row left the save with `--exclude`. So is each further name of an entry that `--exclude` itself has. That is also an app that left because it is the same app as the one that the person named. The warning `excluded_same_app_left_out` names it in that run |
| `source` | A package manager, the uninstall list or a row of the save gave the name for the installation that the person left out: another uninstall entry of the package, the package that has the entry, or the name that the save had for the app. Or the package catalogue names it as the same app in another source |

- A name counts by `source` and `ref`: one name has one word in an entry, whatever its `key` is.
- `person` stays whatever a later capture reads.
- A name without `by` comes from a file that did not say it. Then the save does not say who gave the name, and no update makes up a word for it: the name gets one only when the person names that app, which makes it `person`. This engine writes these two words and no other. A reader takes a word that it does not know for a missing one.
- Only the names of `leftOut` have `by`. The entry `mayBe` of an [app that waits](#apps-that-wait) has none, and `unreadApps` has none.
- `by` says more about a name that the file already has, so it needs no new `version`.

An app in the save can follow a likeness when its old uninstall entry is gone and just one new entry has the same name apart from the version and the same publisher. The answer says that the save took the new entry. Kept saves also say so in their history. The choices in `leftOut` still need proof or the word of the person.

No command writes a name because an installed app only looks like a left-out one: there is no word for that. Such a likeness makes an app [wait](#apps-that-wait) or keeps it out of both lists, and the answer names it. An app that waits never gets into `leftOut` in that way: `saves keep` reads an entry that joins it with the entry that it can be without the names of the app, except a name that has `by` `person`.

An app is not in `leftOut` when it is a runtime that `capture` passes over without `--include-runtimes`, or a distribution package that no catalogue entry knows. Settings that were left out are not there either.

A folder that yields no files adds neither a folder nor an entry to restore it. When an update finds no settings of the module and keeps eligible earlier settings, it reports `earlier_settings_not_found`.

A source is absent from `readSources` when it failed, or when this capture did not ask it, for example because of `--driver`. `uninstall_list` is absent when the capture skipped that list, with the warning `inventory_union_skipped`. It skips the list when it did not ask Winget or got no answer from it. When only the details of a package are missing, the list was read: `readSources` names it, and `unreadApps` has the entries that nobody could assign. `other` is there on Linux, where the capture looks for programs that no package manager reports, and on macOS, where it reads the folders of apps.

With `--update`, an app of `leftOut` stays out of the save, also when it is installed and no option names it. It comes back only when `--only` names it by its ID or as `<source>:<ref>`, or when the save holds it already. An app that could be a left-out one stays out as well, with a warning. The entry stays also while the app is not installed, and no update takes a field from it. A new capture, a scheduled save and a save by hand start a new list. `--update --only` adds the named apps and writes no new entry, because nobody left the other apps out. `--update --exclude` writes one for each app that it takes out, also for one that is not installed. How an update tells which app is which is in [cli-json-contract.md](cli-json-contract.md) under *Updating a Save*. `readSources` describes this capture. An update adds the sources that failed now to `unreadSources`, clears each source that it read completely, and keeps the mark of a source that it did not ask. A kept copy keeps the marks of the capture that it comes from. A refresh only clears marks, also when no app changed. It never adds one, because the save still holds what the capture read.

The save can have a row without a package for the same app: its uninstall entry, or its settings alone. `apply` does not install the app for such a row. See [cli-json-contract.md](cli-json-contract.md#what-a-person-gets-for-an-app-mappingoutcome-mappingfacts).

When `--update` reads a save of another computer, `leftOut` stays, because it is the choice of the person. An app that this capture did not find, or that `--only` did not name, loses `seenVersion` and `seenSource`, because they were about the other computer.

### Apps that wait

A kept save can hold an app that is in neither `apps` nor `leftOut`: a save by hand could not say whether the person left it out. See [An app that waits](cli-json-contract.md#an-app-that-waits).

```jsonc
{
  "version": 3,
  "form": 1,
  "apps": [],
  "waitingApps": [
    {
      "app": { "id": "example-tool", "refs": { "windows": "Example.Tool" }, "seenSource": "winget", "seenVersion": "1.4.0" },
      "mayBe": { "source": "uninstall_list", "ref": "ExampleTool2_is1", "name": "Example Tool 2", "key": "ExampleTool2_is1", "publisher": "Example" }
    }
  ]
}
```

| Field | Meaning |
|-------|---------|
| `app` | The row that the app had in `apps`, whole: its ID, its hold and what the capture saw |
| `mayBe` | The entry of `leftOut` that the app can be, in the form of `leftOut` |

- Endstate writes `waitingApps` and `leftOut` only together with `version` 3. A save in which no app waits or is left out has version 1 or 2, so an engine that knows only those reads it.
- An engine that knows only versions 1 and 2 refuses a save of version 3, with the message that the version is not supported. It never reads the save as if the app were not there, and never takes a left-out app into it.
- `plan`, `apply`, `rebuild`, `restore` and `verify` read such a save. They leave the waiting apps alone, and one warning `apps_wait` names them in its message.
- `saves keep` puts an app there. `capture --update` of a save that has one carries it on in its file, with version 3, until the save holds the app again or the person leaves it out. A new capture has no waiting app.

### Version-2 Config Capture Schema

Each `configCaptures[]` record is independently addressable and requires:

| Field | Type | Description |
|-------|------|-------------|
| `captureId` | string | Stable ID used for payload location and explicit target mapping |
| `moduleId` | string | Current-catalog lookup identity |
| `configSetId` | string | Independently evolving settings family |
| `sourceInstance` | object | Stable instance/detector IDs, raw/normalized version evidence, and detector evidence |
| `sourceGeneration` | string | Capture-time generation ID |
| `sourceGenerationFingerprint` | string | Canonical capture-time generation fingerprint |
| `captureModule` | object | Schema version, canonical content hash, and snapshot path |
| `payloadRoot` | string | Portable `configs/<captureId>` root |
| `payloadManifest` | array | Relative path, byte size, and SHA-256 for every payload entry |

The bundle owns these immutable source facts and bytes. The pinned trusted current catalog owns target discovery, target generations, and migrations. The module snapshot is verified and inspectable but never executed or used as target authority.

A version-2 manifest may also contain explicitly identified schema-v1 flat restore lanes. Those remain `legacy_unverified`; no flat entry may reference a generation-aware payload or act as fallback for invalid `configCaptures[]` data.

Manifest version 1 does not interpret `configCaptures[]`. Capture-generated version-2 manifests contain at least one generation-aware record; install-only/schema-v1-only captures remain version 1.

### App Entry Schema

Each entry in the `apps` array must have:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `id` | string | Yes | Stable cross-platform app identifier. Apps can share one. `--only` needs an id without a comma and without spaces around it |
| `driver` | string | No | Package driver selector: `winget`, `chocolatey`, or `brew` (case-insensitive) |
| `source` | string | No | For WinGet apps only: `winget` or `msstore` (case-insensitive; normalized lowercase) |
| `refs` | object | No | Platform-specific package references. One that starts with `-` is invalid, and so are `all` for `chocolatey` and a path or an address for `brew` and after `cask:`. Without one for the current system, an app with `manual` is manual; any other app is skipped on Linux and macOS, and on Windows uses the first one in alphabetical order of the systems |
| `refs.windows` | string | No | Windows package ID interpreted by the selected Windows driver |
| `download` | object | No | The app as one file at an address: see [An App from a Link](#an-app-from-a-link) |

**Note:** For backward compatibility, app entries with missing `id` are accepted but flagged as warnings.

On Windows, omitted `driver` means `winget`. For WinGet, an explicit valid `source` is authoritative. When source is omitted, recognized Microsoft Store IDs infer `msstore` for backward compatibility and other refs infer `winget`. Source on a non-WinGet driver, or any value outside `winget`/`msstore`, is invalid.

On Windows, omitted `driver` means `winget`. An explicit driver never falls back to another manager. A globally known driver unsupported on the host is a visible skipped item; an unknown driver fails manifest validation before package mutation.

### An App from a Link

An app that no package manager has can carry the address of its file. Only Windows can install it, and only after a person approved this one file: see "Apps from links" in the CLI contract.

```jsonc
{
  "id": "example-tool",
  "displayName": "Example Tool",
  "download": {
    "url": "https://downloads.example.com/tool-1.2.zip",
    "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
    "kind": "zip",
    "version": "1.2",
    "program": "tool/Tool.exe",
    "signer": "Example Works"
  },
  "manual": {
    "launch": "https://www.example.com/tool",
    "verifyPath": "%LOCALAPPDATA%\\Programs\\Endstate Apps\\Example Tool-01234567\\tool\\Tool.exe"
  }
}
```

| Field of `download` | Rule |
|---|---|
| `url` | `https`, without user, query and fragment, to a public address, in ASCII. The name of the server has only letters, digits, `-`, `.` and `_`, also after its percent signs are decoded. A name in other letters stands there as `xn--`, and Endstate shows it like that |
| `sha256` | The checksum of the file, 64 hexadecimal digits |
| `kind` | `zip` |
| `version` | Text for the person. `unknown` when nobody can say it |
| `program` | The path of one `.exe` in the archive, relative to its top |
| `signer` | The publisher in the signature of `program`: the common name (CN) of the certificate that signed it, letter for letter. Empty means that it is not signed |

- All six fields are required. `manual.launch` is required too: a page where the person gets the app, by the rule of `url`, but with a query if it needs one.
- `manual.verifyPath` is optional here. It has the program in the folder that Endstate chooses, so an engine without this feature finds the app when the person puts it there.
- `manual.from` is only in a row without `download`. `capture` writes it for an app that came from a link when the save does not get the link. It has the `sha256` and the `program` of that link and no address. With it, a later update of the save knows which app the row means. It installs nothing.
- An app with `download` has no other way to install. With `refs`, `driver`, `source` or `equivalents` beside it, the engine uses neither the link nor the package. No choices file and no config module gives such an app a package.
- A `download` that breaks a rule, or that has a field or a `kind` that the engine does not know, never makes the manifest invalid. The app is then one to install by hand, and its row says why.
- The engine compares all apps of the manifest and its includes that share an `id`, an address or a checksum, whatever `--only` names. When they differ only in the `id`, the name and `manual.verifyPath`, the first one counts. Otherwise none of them can be installed. An app without `download` that has the `id` of one with `download` counts as different, and installs as before.

### Driver-Aware Config Module Matches

Config modules may add `matches.chocolatey` alongside `matches.winget`. Results preserve legacy `configModuleMap` (bare Winget refs) and add `packageModuleMap` with `driver:ref` keys whose values are arrays of matching module IDs; capture module metadata adds `chocolateyRefs` alongside `wingetRefs`.

---

## Candidate Files

### Valid Profile Extensions

Files with these extensions are **candidates** for profile validation:
- `.json`
- `.jsonc`
- `.json5`

### Excluded Files

The following are **never** considered profiles:
- `*.meta.json` — GUI-only metadata files (displayName, etc.)
- Files that fail JSON/JSONC parsing
- Files that fail profile signature validation

---

## Validation Rules

### Validation Function

The engine provides a canonical validation function:

```powershell
Test-ProfileManifest -Path <path>
# Returns: @{ Valid = $true/$false; Errors = @(...); Summary = @{...} }
```

### Validation Checks (in order)

1. **File exists** — Path must point to an existing file
2. **Parseable** — Content must be valid JSON/JSONC/JSON5
3. **Version field** — Must have a supported numeric integer value (`1` or `2`)
4. **Apps field** — Must have `apps` field that is an array
5. **Version-2 provenance** — Every `configCaptures[]` record is complete, structurally isolated, hierarchy-safe, and internally consistent

### Error Codes

| Code | Description |
|------|-------------|
| `FILE_NOT_FOUND` | File does not exist |
| `PARSE_ERROR` | Invalid JSON/JSONC/JSON5 syntax |
| `MISSING_VERSION` | No `version` field present |
| `INVALID_VERSION_TYPE` | `version` is not a number |
| `UNSUPPORTED_VERSION` | `version` is not a supported manifest version |
| `MISSING_APPS` | No `apps` field present |
| `INVALID_APPS_TYPE` | `apps` is not an array |
| `INVALID_APP_ENTRY` | App entry missing required `id` field (warning) |
| `INVALID_PACKAGE_REF` | A package reference in `refs` starts with `-`, also after `cask:`, or is `all` for the driver `chocolatey`, which reads it as every package. For the driver `brew`, a reference that is not a name such as `name` or `owner/tap/name`, also after `cask:`: a path, an address, or a name with the ending `.rb`, `.json` or `.gz`, because Homebrew would run the file |

---

## Discovery Rules (GUI)

### Profile Resolution (CLI)

When resolving `--profile "Name"`, the engine checks in order:

1. `<ProfilesDir>\Name.endstate` — bundle
2. `<ProfilesDir>\Name.zip` — bundle, legacy extension
3. `<ProfilesDir>\Name\manifest.jsonc` — loose folder
4. `<ProfilesDir>\Name.jsonc` — bare manifest

First match wins. The default profiles directory is `Documents\Endstate\Profiles\`.

### Profile Discovery Algorithm (GUI)

1. List all items in the profiles directory
2. Discover profiles in three passes:
   - **Bundles:** `*.endstate` and `*.zip` files (validate by checking for a `manifest.jsonc` entry)
   - **Loose folders:** directories containing `manifest.jsonc`
   - **Bare manifests:** `.json`, `.jsonc`, `.json5` files (excluding `*.meta.json`)
3. Keep every one of them, also when a name appears in several formats
4. For each candidate:
   - Parse the manifest content
   - Ask the engine to validate against the versioned profile signature
   - Only include profiles that pass validation
5. Return list of valid profiles with metadata

### Metadata Files (`.meta.json`)

Metadata files store GUI-specific information:

```json
{
  "displayName": "My Work Laptop"
}
```

- Metadata files are **never** listed as profiles
- Metadata provides `displayName` overlay for profile labels
- Metadata path: `<profile-basename>.meta.json`

---

## Display Label Resolution

When displaying a profile to the user, the label is resolved in this order:

1. **`.meta.json` displayName** — GUI-only override (highest priority)
2. **Manifest `name` field** — Profile's self-declared name
3. **Filename stem** — Fallback if neither above exists

### Example Resolution

| File | Manifest `name` | `.meta.json` displayName | Displayed As |
|------|-----------------|--------------------------|---------------|
| `work.json` | `"work-laptop"` | `"My Work Laptop"` | My Work Laptop |
| `work.json` | `"work-laptop"` | *(none)* | work-laptop |
| `work.json` | *(none)* | *(none)* | work |

---

## Rename Semantics

### Default Rename (GUI)

- **"Rename"** updates the `.meta.json` displayName only
- The profile filename is **never** renamed by the GUI
- The manifest `name` field is **never** modified by the GUI
- Users can rename files manually via file explorer; validity is determined by content, not filename

### Advanced Rename (Not Implemented)

An advanced rename could optionally:
- Rename the file on disk
- Update the manifest `name` field

This is **not implemented** in the current GUI. Power users can rename files manually.

---

## Delete Semantics

When deleting a profile:
1. Delete the profile file (`.json`/`.jsonc`/`.json5`)
2. Delete the associated `.meta.json` if it exists
3. **Cannot delete** the currently-selected profile (GUI enforces this)

---

## CLI Commands

### Validate Command

```powershell
endstate profile validate <path>
```

- Validates the file against the profile contract
- Takes a bundle as its archive. `valid` is true when `plan` can load its setup. Otherwise `errors` has one row with the code and the message that `plan` gives: `MANIFEST_NOT_FOUND`, `MANIFEST_PARSE_ERROR` or `MANIFEST_VALIDATION_ERROR`
- Exits with 0 when it could answer, also for a file that is not valid: `valid` holds the result, and `errors` says why
- Prints the validated profile version on success

### Apply and Plan Commands

Both `apply` and `plan` validate the manifest before execution:
- Invalid manifests are rejected with clear error messages
- Validation is the same as for `profile validate`

The destination's `--choices` file can leave an app out by any of its package names. The names come from the row's refs for any system, its install here, and the system packages that lead to that install. A module match alone adds no name. A skip holds every row it names, including rows that reach the same package through exact mappings. Selecting just one of those rows still holds it.

An app that reaches the same package through a replacement can still need that package. The command names both apps when the package stays. If the person chose the held app's install as another app's replacement, both stay out until the choices change. The command names any skip that reaches no row.

### Inspect Command

```powershell
endstate profile inspect <path> --json
```

`inspect` accepts the path of a bundle or of a manifest. For a bundle that it can read, it gives the same as for the manifest among its unpacked files, except for `profile.manifestPath`; it unpacks the bundle below the state folder of Endstate and removes the unpacked files before it answers. For a bundle, it does not say whether a settings file is missing or was changed. It can read the files of the artifact, allowed inspect-only includes, sibling capture/config metadata, verified `provenance/modules/` snapshots, and the trusted current module catalog through its pure loader. The catalog is enrichment-only: it cannot add ownership and inspection never invokes its matchers. Inspection does not resolve a profile name or inspect a directory.

Inspect-only includes are relative `.json`, `.jsonc`, or `.json5` paths that resolve inside the root manifest directory. Absolute, extensionless/profile-name, directory, bundle, and root-escaping includes fail with `MANIFEST_VALIDATION_ERROR`; inspection never extracts them. It observes composition, applies root-only exact `exclude` package refs, of any platform, to Apps and root-only `excludeConfigs` to settings ownership, and ignores exclusions declared by included manifests.

Inspection is an artifact-only boundary: it MUST NOT invoke drivers or matchers, detect current-machine state, plan, preview, apply, restore, or mutate any input. Missing input is a structured usage failure; missing, unparsable, and invalid bundles and manifests use the standard `MANIFEST_NOT_FOUND`, `MANIFEST_PARSE_ERROR`, and `MANIFEST_VALIDATION_ERROR` JSON errors.

## Profile Inspection Semantics

The saved profile is authoritative for Apps membership, settings ownership, and captured-entry counts. Verified sibling snapshots and the trusted current catalog can enrich labels and association evidence only; catalog membership alone MUST NOT add a settings row.

### Ownership Evidence

- Canonical module keys trim whitespace, lowercase for comparison, and strip exactly one leading `apps.`. Inspection does not fuzzy-match; contributing raw IDs remain technical details.
- Ownership is a union across all applicable sources, deduplicated by canonical key. A stronger source records provenance but never suppresses a module found only in a lower tier.
- Version 2 sources are `configCaptures[].moduleId` and `legacyConfigLanes[].moduleId`.
- Version 1 sources are, strongest first, `restore[].fromModule`, `configModules[]`, sibling `metadata.json.configModulesIncluded[]`, and the first segment after `configs/` in restore `source`.
- Every owned module is represented exactly once before grouping. Every `included` module sharing one unique Apps row and every `not_in_profile` module sharing one verified absent-owner identity is grouped. `ambiguous` and `unresolved` modules remain separate.

### Association and Labels

Each inspected settings row has exactly one association status: `included`, `not_in_profile`, `ambiguous`, or `unresolved`.

- Each owned module selects one verified owner-ref tier: non-empty `configCaptures[].sourceInstance.evidence.ref`, then package refs from successfully verified embedded snapshots, then trusted-catalog package refs for that already-owned module. The first non-empty tier wins; lower tiers can label but cannot add candidates or override it. Refs in the selected tier are trimmed, case-insensitively deduplicated, and sorted. Failure to verify an intended higher tier emits the contracted warning and permits the next tier.
- An Apps-row candidate has normalized `packageRefs[]` intersecting the selected refs by exact case-insensitive equality. One candidate is `included`; multiple are `ambiguous`; zero with selected refs is `not_in_profile`; and no selected refs is `unresolved`.
- Only `included` marks an Apps row `hasSettings`.
- `included` and `not_in_profile` are verified app-settings owners; `ambiguous` and `unresolved` are unidentified rows and mark no app.
- A legacy short module ID can associate through verified catalog package refs: for example, owned module `obsidian` can associate with the Apps row whose `manifestAppId` is `obsidian-obsidian` through `Obsidian.Obsidian`; exact manifest-ID equality is not required.
- `ownerId` is non-null only for `included`/`not_in_profile`; `appId` is non-null only for `included`; `appIncluded` is true iff `included`; and `candidateAppIds` contains the single Apps row ID for included, sorted Apps row IDs for ambiguous, and `[]` otherwise.
- Apps rows have opaque unique identities assigned before sorting: `app:<case-folded-manifest-app-id-or-unnamed>:<one-based-occurrence-among-that-case-folded-id-in-resolved-manifest-order>`, and retain `manifestAppId` separately. `appId` and `candidateAppIds` reference those Apps row identities, not raw manifest IDs.
- Settings row IDs are `settings:<app-row-id>` for included, `settings:<absent-owner-key>` for not-in-profile, and `settings:module:<canonical-module-key>` for ambiguous/unresolved. An included `ownerId` equals its Apps row ID. An absent-owner key is `package:` plus the complete sorted case-folded selected refs joined by `|`; modules group only when this complete key is identical.
- Apps labels use captured app `displayName`, first sorted package ref, then humanized manifest app ID. For a Homebrew cask or a package of a Homebrew tap whose `displayName` is absent or only its token, its reference or its ID, [its name](cli-json-contract.md#the-name-of-a-homebrew-cask) comes first. Settings labels use verified snapshot `displayName`, trusted-catalog `displayName`, associated app `displayName`, first sorted verified package ref, then humanized canonical module key. Raw provenance IDs are technical details, not default labels.

### Deterministic Representation

Inspection arrays are always non-null. Apps rows contain opaque `id`, raw `manifestAppId`, `displayName`, `packageRefs[]`, and `hasSettings`; every non-empty `refs` value is trimmed, deduplicated, and sorted into `packageRefs`. Settings rows contain deterministic `id`, `displayName`, `associationStatus`, nullable `ownerId`, nullable `appId`, `appIncluded`, `packageRefs[]`, `moduleIds[]`, `candidateAppIds[]`, and `capturedEntryCount`. A settings row's `packageRefs` is the sorted union of selected verified owner refs for its contributing modules.

For v2, `capturedEntryCount` sums `payloadManifest.length` once per distinct `captureId` (manifest validation guarantees capture IDs are unique; counting defensively deduplicates) and counts restore entries bound to a legacy lane's `legacyCaptureId`. For v1 it counts distinct restore-array entries attributed by `fromModule`, falling back per entry to `configs/<module>/...`. Metadata-only/configModules-only ownership counts zero; groups sum contributing module counts without double-counting entries.

Apps and settings rows sort by case-folded display name then stable row ID; package/module/candidate arrays sort by case-folded value then original value; warnings sort by code then message. `profile.capturedAt` uses non-empty manifest `captured`, then sibling metadata `capturedAt`, then null; a conflict can emit a diagnostic warning but cannot change that precedence. Warnings contain a stable `code`, engine-authored `message`, and explicit `impact` of either `diagnostic` or `inventory_incomplete`; consumers MUST NOT infer impact from message text. App and settings summary counts are non-negative values derived from the finalized grouped arrays.

---

## Backward Compatibility

### Existing Manifests

All existing manifests that match the current structure continue to work:
- `version: 1` with `apps` array → Valid
- Missing optional fields → Valid (defaults applied)
- Version-1 config payloads remain available through existing consent, conflict, backup, journal, and revert behavior and are reported `legacy_unverified`

### Future Versions

When introducing new versions:
- Engine will support multiple versions simultaneously
- GUI will use engine validation (single source of truth)
- A new optional field needs no new version, unless its absence changes what is installed, saved, left out or removed (see [Manifest Schema Version](#manifest-schema-version))

### Generation-Aware Compatibility

- A source/target application version comparison never substitutes for config-generation resolution
- Side-by-side source and target instances remain separate; no latest-version preference is encoded in the profile
- Each config set resolves independently as `direct`, `migrate`, `incompatible`, `unknown`, or `legacy_unverified`
- Unknown or incompatible config sets do not block independent application installation

---

## Example: Valid Profile

```jsonc
{
  "version": 1,
  "name": "my-laptop",
  "captured": "2025-01-15T10:30:00Z",
  "includes": ["./includes/common.jsonc"],
  "apps": [
    {
      "id": "vscode",
      "refs": {
        "windows": "Microsoft.VisualStudioCode"
      }
    },
    {
      "id": "git-chocolatey",
      "driver": "chocolatey",
      "refs": {
        "windows": "git.install"
      }
    }
  ],
  "restore": [],
  "verify": []
}
```

## Example: Valid Generation-Aware Profile

```jsonc
{
  "version": 2,
  "name": "design-workstation",
  "apps": [
    { "id": "example", "refs": { "windows": "Vendor.Example" } }
  ],
  "configCaptures": [
    {
      "captureId": "apps.example-preferences-instance-a",
      "moduleId": "apps.example",
      "configSetId": "preferences",
      "sourceInstance": {
        "id": "instance-a",
        "detectorId": "installed-package",
        "rawVersion": "27.4",
        "normalizedVersion": "27.4",
        "evidence": { "backend": "winget", "ref": "Vendor.Example" }
      },
      "sourceGeneration": "g1",
      "sourceGenerationFingerprint": "<sha256>",
      "captureModule": {
        "schemaVersion": 2,
        "contentHash": "<sha256>",
        "snapshotPath": "provenance/modules/apps.example.json"
      },
      "payloadRoot": "configs/apps.example-preferences-instance-a",
      "payloadManifest": [
        { "relativePath": "settings/preferences.json", "size": 123, "sha256": "<sha256>" }
      ]
    }
  ]
}
```

## Example: Invalid Profiles

### Missing version
```json
{
  "apps": []
}
```
Error: `MISSING_VERSION`

### Wrong version type
```json
{
  "version": "1",
  "apps": []
}
```
Error: `INVALID_VERSION_TYPE`

### Missing apps
```json
{
  "version": 1
}
```
Error: `MISSING_APPS`

### Apps not an array
```json
{
  "version": 1,
  "apps": {}
}
```
Error: `INVALID_APPS_TYPE`

---

## Implementation Notes

### Engine

The engine owns version dispatch and validation:
- Single source of truth for validation
- Used by the `profile validate`, `apply` and `plan` commands
- Returns structured result with `Valid`, `Errors`, `Summary`
- Pins the trusted current catalog for generation resolution and never treats bundle snapshots as executable authority

### GUI (Tauri/Rust)

The GUI exposes validation via Tauri command:
- `validate_profile` command calls engine validator
- Returns `{ valid: boolean, errors: string[], summary: object }`
- GUI discovery uses this for filtering candidates

### Synchronization

- Engine owns the validation logic
- GUI calls engine validation and does not mirror manifest-v2 provenance or generation rules
- Contract document is canonical reference for both
