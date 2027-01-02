# Authoring config-generation modules

Use module schema v2 when an application's settings layout or format can vary by installed version, when multiple versions can exist side by side, or when settings need an explicit forward migration. Keep schema v1 for genuinely unversioned settings; the engine still supports it as `legacy_unverified` during restore.

The three reference modules are:

- `modules/apps/windows-terminal/module.jsonc`: one stable generation and one package instance.
- `modules/apps/studio-one/module.jsonc`: one generation discovered through side-by-side versioned directories.
- `modules/apps/owncloud/module.jsonc`: two generations with a real `g1 -> g2` migration.

## Mental model

A module owns one or more independently evolving config sets. A set such as `preferences` can be at `g2` while another set in the same app remains at `g1`.

Installed application versions are evidence used to select exactly one generation. They are not themselves compatibility rules. Restore is direct only when source and target use the same generation. Moving to a later generation requires one explicit forward migration path. A lower-order target is an unsupported downgrade.

The bundle freezes source identity and bytes. The current trusted catalog supplies target discovery, current generation definitions, and migration logic. Never use the captured module snapshot as current execution authority.

## Minimal stable-layout module

```jsonc
{
  "moduleSchemaVersion": 2,
  "id": "apps.example",
  "displayName": "Example",
  "sensitivity": "low",
  "matches": {
    "winget": ["Vendor.Example"],
    "exe": ["example.exe"],
    "uninstallDisplayName": ["^Example"]
  },
  "config": {
    "instanceDetectors": [
      { "id": "installed", "type": "package" }
    ],
    "sets": [
      {
        "id": "preferences",
        "displayName": "Settings",
        "generations": [
          {
            "id": "g1",
            "order": 1,
            "capture": {
              "files": [
                {
                  "source": "%APPDATA%\\Example\\settings.json",
                  "dest": "settings.json",
                  "optional": true
                }
              ],
              "excludeGlobs": ["**\\Cache\\**", "**\\*.lock"]
            },
            "restore": [
              {
                "type": "copy",
                "source": "settings.json",
                "target": "%APPDATA%\\Example\\settings.json",
                "backup": true,
                "optional": true
              }
            ],
            "validate": [
              { "type": "json-parse", "path": "settings.json" }
            ]
          }
        ]
      }
    ]
  }
}
```

A folder entry can name the files that travel with `includeGlobs`, for example
`["*.lua", "colors\\*.toml"]`. Every other file of the folder stays behind. Use
it for each folder in which people keep scripts or plug-ins, because a script
can write a login into any file beside itself. The field works in the same way
in `capture.files` of a schema-v1 module.

Generation-relative `source`, `dest`, and validation paths are portable paths. They must be clean, relative, and contained. Host destinations may use the existing environment-variable allowlist or `${instance.*}` placeholders supported by the engine.

## Extensions and tools of an app

`additions` names the kind of extensions or tools that belongs to the app: `"additions": "npm"` in the module of Node.js. A save lists them by name, and a setup installs those that a person chooses once the app is there. The engine has the code of each kind, so a module cannot add one. The known kinds are `vscode`, `vscodium`, `cursor`, `windsurf`, `npm`, `pipx`, `uv`, `cargo`, `go` and `dotnet`. At most one module has a kind.

Do not capture the list that the app itself keeps, such as `extensions.json` of an editor. It has full paths of the old computer.

## Platform host coordinates

Schema-v3 modules declare executable settings under `platforms.windows`,
`platforms.linux`, or `platforms.darwin`. Each variant declares its realization
strategy and uses engine coordinates for host paths.

| Coordinate | Platforms | Root |
| --- | --- | --- |
| `${home}` | Windows, Linux, Darwin | The current user's home directory |
| `${xdg.config}` | Linux, Darwin | Absolute `XDG_CONFIG_HOME`, otherwise `${home}/.config` |
| `${xdg.data}` | Linux, Darwin | Absolute `XDG_DATA_HOME`, otherwise `${home}/.local/share` |
| `${xdg.state}` | Linux, Darwin | Absolute `XDG_STATE_HOME`, otherwise `${home}/.local/state` |
| `${xdg.cache}` | Linux, Darwin | Absolute `XDG_CACHE_HOME`, otherwise `${home}/.cache` |
| `${windows.appdata}` | Windows | `APPDATA`, otherwise `${home}/AppData/Roaming` |
| `${windows.localAppData}` | Windows | `LOCALAPPDATA`, otherwise `${home}/AppData/Local` |
| `${darwin.applicationSupport}` | Darwin | `${home}/Library/Application Support` |

XDG roots follow POSIX absolute-path rules. The engine ignores relative values
and preserves spaces in valid roots. These defaults belong to the engine;
authors do not embed shell fallback expressions.

A host path starts with one coordinate, followed by a separator and its suffix.
For example, `${xdg.config}/example/preferences.json` names a Linux settings
file. The coordinate alone is also valid. Path detectors may place supported
glob syntax in the suffix. Resolved root characters remain literal.

The engine rejects unknown or wrong-platform coordinates, parent traversal,
nested expansion, command substitution, backticks, and shell fallback syntax.
Resolution cleans the path beneath its coordinate root. Capture and restore
then apply their containment, symlink, and secret checks. Portable payload and
validation paths remain relative; a host coordinate does not relax those rules.

Validation mode redirects these coordinates into disposable roots. It retains
the original detector coordinate and host roots to detect writes outside the
sandbox. Frozen generation fixtures bind capture and restore declarations by
their exact declaration coordinates and content hash. A platform projection
does not waive generation validation or migration assertions.

## A settings file on another system

A version 1 module can say where the same app reads a captured file on Linux:

```jsonc
"capture": {
  "files": [
    {
      "source": "%APPDATA%\\ExampleNotes\\keys.json",
      "dest": "apps/example-notes/keys.json",
      "optional": true,
      "across": { "linux": "~/.var/app/org.example.Notes/config/example-notes/keys.json" }
    }
  ]
}
```

A save from Windows then brings this file to Linux. The place on Windows is the
`target` of the module's one `restore` entry for the file. The type and the options
of that entry count on both systems.

Add `across` only to a file for which all of this is shown:

- The app reads the file at this place on Linux. A page or the source of the maker
  says so, and a run of the app with an invented file shows it. Put the link in
  the `notes`.
- The meaning is the same on both systems. A file with windows, screens, recent files
  or folders of the old computer stays, and its single preferences can cross.
- A first start of the app keeps a file that is already there.
- The file holds no login that the app writes. A login that a person typed into it
  comes with the file, as on the same system, and the `notes` say so. Every field for
  an address, a command, a script or free text counts. A file with a field that is made
  for a key goes into `secrets.files`.

A folder brings only the files that a save of today has of it, by `includeGlobs`,
`excludeGlobs`, `secrets` and the `exclude` of the `restore` entry. What an older save
has beside them stays, with the reason `not_saved`.

The place is that of the copy that `platforms.linux.install` names:

| Install | The place | Another copy of the app reads |
| --- | --- | --- |
| Flatpak | `~/.var/app/<app>/config/<path>` | `${xdg.config}/<path>` |
| Flatpak | `~/.var/app/<app>/data/<path>` | `${xdg.data}/<path>` |
| Flatpak | `~/.var/app/<app>/.<path>` | `~/.<path>` |
| Any other | `${xdg.config}/<path>`, `${xdg.data}/<path>` or `~/<path>` | the same place |

A Flatpak that opens a folder of the person's own home can name that folder, for
example `~/.config/example-notes`. No `XDG_CONFIG_HOME` moves it.

The catalogue refuses with `invalid_across`:

- a module without `platforms.linux.install`;
- another system than `linux`, a wildcard, `..`, or a place that the installed copy
  cannot read;
- a file without exactly one `restore` entry, or one that `platforms.linux.restore`
  names too;
- a file that `secrets.files` names;
- a file with a portable preference that lies elsewhere on one of the two systems;
- a registry setting, a config set and a module of another schema version;
- `portableSettingsRequireAppClosed` without the process name of each system in
  `matches.exe`.

An app that writes its files at its end needs `portableSettingsRequireAppClosed`. The
engine then waits until the app is closed. When a save brings a file, its portable
preferences do not run, because one file has one writer.

A place that starts with `~/.config` or `~/.local/share` needs a reason in `literalPlaces`
in `go-engine/internal/modules/across_test.go`. After an edit, run
`endstate-validation sync-revisions` and `endstate-former-targets`.

## A Windows setting for a desktop

A desktop module can take one registry value that a Windows settings module saves. The config set names it:

```jsonc
"fromWindows": {
  "module": "windows-settings.example", "key": "HKCU\\Control Panel\\Example", "valueName": "ExampleDelay", "valueType": "REG_SZ",
  "start": 1,
  "default": 600,
  "map": [{ "from": 0, "to": 250 }, { "from": 1, "to": 500 }]
}
```

- `map` is closed. A value without an entry does not come. Take the meaning of each step from the documentation of Windows.
- `start` is the value that Windows starts with. It does not replace a choice of the person on the desktop. It needs an entry in `map`.
- `default` is what the desktop does when nobody set its key. Take it from the source of the desktop and prove it in a trial.
- The set has one generation with one desktop value of the type `integer`.

The catalogue refuses with `invalid_from_windows` a set without one of the fields, a `from` that is there twice, a `to` or a `default` that the target does not allow, a registry value that the named module does not save, and one that another set takes already.

## Settings of a file that can hold a login

A file that can hold a login goes into `secrets.files` and stays out of a save whole. When
the rest of the file is worth saving, add a rule for it in `secrets.withoutLogin`. The
capture then writes a new file from what the rule lets through. The design of the OpenSpec
change `save-settings-without-their-login` describes each field, and
`modules/apps/freefilesync` and `modules/apps/scoop` are examples.

- The file is XML or JSON in UTF-8, and `capture.files` names it with the same text.
- Take the `names` from the source or the documentation of the app. A name that you do not
  know is not in the list.
- A field for a command, a note or other free text goes into `empty`, and so does the label
  of an entry. When the app takes only certain words there, name them in `unless`.
- Give each entry of `empty` its `words`. Leave them out only for something that the app
  writes itself, such as the time of its last update.
- Set `complete` when an option that is missing can do harm, for example a filter that
  protects files.
- Give `forms` for each kind of address that the app writes. Take them from the code that
  reads the address, not from an example. A value that still has the form
  `name:something@place` keeps the file out in every case.
- Give the rule a sentence in `setup` when the settings can do harm on another computer, for
  example folder pairs that a sync can delete files in. It says what the person has to look
  at in the app, and a setup shows it before the run and after it.
- When the restore replaces the whole file, name in `setup` what the app loses with the
  earlier file, for example its passwords. A file that differs from the saved one only in
  what the rule takes out stays as it is.
- Write in a test each form of a login that the app knows, with invented values, and show
  that the save does not have it.
- Restore the file with a merge when the new computer can have its own values for what
  stays out.

A file that a save holds as it is can still have a login that a person typed. When a capture
finds an address with a login in such a file, it says so at the app and leaves nothing out.
The module needs nothing for this. The place in the sentence is the `target` of a `restore`
entry of the module, or a `dest` of a config set. The sentence never has the name of a file
below a captured folder. So capture a file that every computer has by its own name, and a
folder only when a person or a program chooses the names in it.

- This does not replace `secrets.files`. A file with a field that is made for a key or a
  password stays out, because the capture finds a login only in an address, and not each one.
- Name in the `notes` each field into which a person can type a login, and add the file to
  "What can still hold a login" in `docs/what-a-save-holds.md`.

## Instance detectors

Package detection is right when one installed package corresponds to one config root:

```jsonc
{ "id": "installed", "type": "package" }
```

The engine supplies fresh package evidence and preserves the raw vendor version. The detector declaration does not run a package-manager command.

Use path detection when versions can coexist:

```jsonc
{
  "id": "versions",
  "type": "path",
  "glob": "%APPDATA%\\Vendor\\Example *",
  "versionPattern": "^Example (?P<version>[0-9]+)$"
}
```

The engine expands and globs the path, extracts the named `version` group, and keeps every detected root as a distinct instance. It takes 64 at most: when more folders match, detection fails and says so. Restore requires an unambiguous target or an explicit `--restore-target <captureId>=<targetInstanceId>` mapping.

The pattern must describe the whole folder name, so that a preview, a backup or another edition is no version of the app. Use a wildcard in the last folder name only. `capture.files` and `restore` take a path as it is written, so a wildcard there finds nothing, and a catalogue test refuses it.

When another app has a folder whose name begins alike, narrow the glob too. `PyCharm[0-9]*` finds `PyCharm2026.1` and not `PyCharmCE2025.2`. A catalogue test compares the globs of all modules, and refuses two that can take one folder.

A capture saves every folder that fits. When several saved versions fit one folder of the other computer, the restore writes the same version, or else the newest, and names the others. Settings can therefore come into an older app. A module without a package never knows the installed version, so its settings can go into an older folder that the app does not read. When no source describes the format of a file, for example a binary layout, give it a config set of its own, with one generation for each version and no migration between them. Then it goes into the same version only.

The engine follows links in the path above the matched folder. It refuses a link at that folder or below it, and a link to a network share.

When two shipped modules become one, add the earlier ID to `renamed` in `internal/modules/renamed.go`. It then keeps working in `--only`, in `--restore-filter`, in a setup and in a save.

When the folder also holds plug-ins, caches or logins, write one capture and one restore entry for each file or folder below `${instance.root}`. An entry for the whole root makes the undo record copy everything in it.

Detector IDs are stable identity. Do not rename a released detector just to improve wording.

## Generation matching

Each generation has a stable `id`, a positive unique `order`, and zero or more match rules:

```jsonc
{
  "id": "g2",
  "order": 2,
  "matches": [
    { "versionRange": ">=2.5 <4" }
  ]
}
```

Numeric dotted ranges use the engine comparator. If a vendor version is irregular, use an anchored `versionPattern` instead of pretending it is numeric. Rules for one target must match exactly one generation; overlapping or missing matches remain unknown.

Generation `order` establishes forward direction only. It does not create compatibility and it does not create a migration edge.

## Forward migrations

Declare every supported edge explicitly inside its config set:

```jsonc
"migrations": [
  {
    "from": "g1",
    "to": "g2",
    "operations": [
      {
        "type": "file-move",
        "source": "old/settings.json",
        "target": "new/settings.json"
      },
      {
        "type": "json-set",
        "path": "new/settings.json",
        "jsonPath": "$.schemaVersion",
        "value": 2
      }
    ],
    "validate": [
      { "type": "json-parse", "path": "new/settings.json" },
      {
        "type": "json-path-exists",
        "path": "new/settings.json",
        "jsonPath": "$.schemaVersion"
      }
    ]
  }
]
```

Only engine-owned declarative operations are supported:

- `file-copy`, `file-move`, `file-delete`
- `json-set`, `json-delete`, `json-move`
- `ini-set`, `ini-delete`, `ini-move`

There is deliberately no shell, PowerShell, command, executable, plugin, generic-regex, or host-absolute escape hatch. If a format cannot be transformed with the allowlisted operations, leave the transition unsupported. Do not encode executable behavior in module data.

Each migration edge needs validation, and the target generation needs final validation where the format supports it. Available validation primitives are:

- `file-exists`
- `json-parse`, `json-path-exists`
- `ini-parse`, `ini-key-exists`

A check applies to a file that the save holds. A capture leaves out an optional file that the source computer does not have, and a save of an earlier release can hold other files than one of today, so a direct restore passes over the check for a file that is not in the save. A migration edge has to make its output, so its checks and those after it are for every file.

Migration runs only in a disposable staging tree. The source bundle is immutable, every edge is validated in order, and target files are not touched until staging and transaction preflight succeed.

## Stable IDs and released fingerprints

Treat these values as public identity once released:

- module ID
- detector ID
- config-set ID
- generation ID
- generation order and semantic definition

The loader computes a fingerprint from the parsed generation definition. Cosmetic JSONC edits do not change it; semantic edits do. Released fingerprints are recorded in `modules/generation-history.json`.

Do not silently repurpose a released generation ID. If a historical definition is still safe as source input after a reviewed change:

1. retain its fingerprint in generation history;
2. add that fingerprint to the generation's `acceptsSourceFingerprints` list;
3. add or update tests proving the historical input is accepted intentionally.

Otherwise introduce a new generation ID and an explicit forward migration.

## Capture, restore, and validation symmetry

For each generation:

- Every restore source must come from that generation's captured payload or from a declared migration output.
- A top-level `file-exists` check for a settings file goes into a save only when the save holds that file. Name a file that the app always has.
- When you retire a config set, add its reason to the exceptions of `catalog/former-targets.json` with `configSet`, so that a person with an older save reads why the settings stay behind.
- Every validation path must map unambiguously through a restore declaration to a concrete target.
- Preserve nested relative paths; do not collapse files to basenames.
- Keep secrets, credentials, caches, logs, locks, machine-bound license files, and volatile databases excluded just as strictly as in schema v1.
- `backup: true` remains required in module data, although the generation transaction snapshots every target unconditionally.
- Use `requiresAppClosed` only with trusted module executable patterns; the engine reports `app_running` and never kills the application.

## Unsupported formats and transitions

It is valid for a generation to be capturable but not migratable to every later generation. Prefer a clear `incompatible` result over a lossy guess.

Keep a transition unsupported when:

- the settings are binary or proprietary and cannot be validated;
- migration would require running vendor code or arbitrary scripts;
- multiple possible routes would produce different results;
- the target layout cannot be resolved to one detected instance;
- preserving unknown fields or bytes cannot be guaranteed.

Schema v1 remains available for unversioned legacy modules, but it must not be used as a fallback for invalid schema-v2 provenance.

## Validation workflow

Before committing a schema-v2 module:

```powershell
cd go-engine
go test ./internal/modules ./internal/planner ./internal/migration ./internal/configrestore -count=1
```

Then run strict OpenSpec validation from the repository root:

```powershell
npm run openspec:validate
```

Add focused fixtures for stable direct restore, every supported migration edge, boundary versions, ambiguous or unmatched versions, side-by-side targets, payload tampering, and excluded sensitive files. If the module introduces a released generation or changes a released definition, update and validate `modules/generation-history.json` in the same change.
