## REMOVED Requirements

### Requirement: RestoreFilter for Per-Module Config Selection

**Reason**: A filter now limits entries without a module too.
**Migration**: "A restore filter limits everything that a restore writes" replaces it. Add `_manifest` to a filter that has to run those entries.

## ADDED Requirements

### Requirement: A restore filter limits everything that a restore writes

The apply, restore, rebuild and verify commands SHALL support a `--restore-filter` flag that limits everything a restore writes to what the filter names. A filter names config modules, and with the reserved word `_manifest` everything that belongs to no module. A filter that names nothing SHALL be an error before anything changes. Without a filter, ownership SHALL NOT influence what runs.

#### Scenario: Filter restricts restore to listed modules

- **WHEN** `apply --enable-restore --restore-filter apps.vscode,apps.git` is run
- **THEN** only restore entries from modules apps.vscode and apps.git are executed
- **AND** restore entries from other modules are skipped

#### Scenario: No filter restores all modules

- **WHEN** `apply --enable-restore` is run without `--restore-filter`
- **THEN** all restore entries are executed, with and without a module
- **AND** an older save whose module has other targets now restores as before

#### Scenario: A filter leaves out entries without a module

- **WHEN** `apply --enable-restore --restore-filter apps.vscode` is run with a manifest that also has inline restore entries
- **THEN** the inline entries are not executed
- **AND** the warning `restore_entries_not_selected` gives their number and the modules they name

#### Scenario: The reserved word selects entries without a module

- **WHEN** `apply --enable-restore --restore-filter apps.vscode,_manifest` is run
- **THEN** the entries of apps.vscode and the inline entries are executed
- **AND** no unknown-module warning names `_manifest`

#### Scenario: A filter that names nothing

- **WHEN** `--restore-filter` is given without a value, or with only separators
- **THEN** the command fails with `MANIFEST_VALIDATION_ERROR` and changes nothing

#### Scenario: Value after an equals sign

- **WHEN** a command gets `--restore-filter=<value>` or `--only=<value>`
- **THEN** it acts as with the value as the next argument
- **AND** a form without a value after the equals sign fails with `MANIFEST_VALIDATION_ERROR`

#### Scenario: No module can have the reserved word as its name

- **WHEN** the catalogue loads a module whose id, or its part after `apps.`, starts with `_`
- **THEN** the module is refused

#### Scenario: restoreModulesAvailable in JSON envelope

- **WHEN** `apply --enable-restore --restore-filter apps.vscode --json` is run
- **THEN** the envelope data contains `restoreModulesAvailable` listing all modules that had restore entries as enriched objects with `id` and `displayName` fields

#### Scenario: restoreModulesAvailable shows all available modules

- **WHEN** `apply --enable-restore --restore-filter apps.vscode --json` is run with modules apps.vscode and apps.git both having restore entries
- **THEN** `restoreModulesAvailable` contains objects for both "apps.vscode" and "apps.git" with their respective `id` and `displayName` fields
- **AND** only apps.vscode restore entries were executed

#### Scenario: RestoreFilter on standalone restore command

- **WHEN** `restore --enable-restore --restore-filter apps.vscode` is run
- **THEN** only restore entries from module apps.vscode are executed
- **AND** all other entries are skipped

#### Scenario: Capabilities include restore-filter flag

- **WHEN** `capabilities --json` is run
- **THEN** commands.apply.flags includes "--restore-filter"
- **AND** commands.restore.flags includes "--restore-filter"

### Requirement: A filter does not limit the care for an interrupted restore

A filter SHALL NOT limit what the engine does about an earlier interrupted restore, and the result SHALL report it.

#### Scenario: Interrupted restore and another filter

- **WHEN** a restore with one filter was interrupted, and the next restore has another filter or none
- **THEN** a config set that was interrupted is undone first, with every target that it wrote
- **AND** what an interrupted inline list wrote stays until `revert`, and the result names it
- **AND** the new filter alone decides what is written

### Requirement: A filter counts an entry for a module only through the catalogue

With a filter, a restore entry SHALL count for the module that it names only when that module in this engine's catalogue has, on this system, an entry of the same kind with the same target, and the entry's source stays inside the setup. Targets SHALL be compared after the expansion that the restore itself uses. Every other entry SHALL need `_manifest`. The check SHALL apply to each entry of a legacy lane by itself.

#### Scenario: Same target in another spelling

- **WHEN** an entry names apps.demo and writes that module's target, spelled with `..`, an environment variable or the full path
- **THEN** `--restore-filter apps.demo` executes it

#### Scenario: Another target

- **WHEN** an entry names apps.demo and its target is not one of that module's targets on this system
- **THEN** `--restore-filter apps.demo` does not execute it
- **AND** the other entries of the same lane that do count are executed

#### Scenario: Older save without module names

- **WHEN** an entry has no `fromModule` and its source lies in `configs/demo/`
- **THEN** the entry names apps.demo and the same check applies

#### Scenario: No catalogue

- **WHEN** the catalogue cannot be loaded
- **THEN** with a filter only `_manifest` selects restore entries
- **AND** a restore without a filter executes all entries

### Requirement: Results list everything that a restore can write

The plan, apply, restore and rebuild results SHALL contain `restoreEntries` with one row for each restore entry, each entry of a legacy lane and each config set, whether or not the filter selects it. App preferences SHALL have no row there: `settings[]` is the second list of what a restore writes, and preferences that the filter leaves out are absent from it.

#### Scenario: Manifest with only inline entries

- **WHEN** `plan` or `apply --dry-run --enable-restore` runs on a manifest with only inline entries
- **THEN** `restoreEntries` has one row for each of them, without a module

#### Scenario: Preview with a filter keeps all rows

- **WHEN** a preview runs with `--restore-filter apps.vscode`
- **THEN** rows that the filter leaves out are present with `selected: false`
- **AND** `settings[]` holds only the preferences of apps.vscode

### Requirement: The list says what its command can write

`plan` SHALL describe what `apply` and `rebuild` can write, and `restore --dry-run` what `restore` writes. The list of plan, apply and rebuild SHALL also have the Home Manager configuration. `restore` never activates that configuration, so its list SHALL NOT name it. `plan` SHALL build the list without evaluating a package or a configuration.

#### Scenario: Home Manager configuration

- **WHEN** `plan`, `apply` or `rebuild` runs on a manifest with `homeManager`
- **THEN** `restoreEntries` has a row with the type `home-manager` for the configuration, and one for each file that its `settings` declare
- **AND** the target of such a file is the place where Home Manager writes it, whatever `XDG_CONFIG_HOME` the shell has

#### Scenario: Restore command and Home Manager

- **WHEN** `restore` runs on a manifest with `homeManager`
- **THEN** `restoreEntries` has no row for the configuration, and nothing activates it

### Requirement: A row says what a restore entry does

A row of `restoreEntries` SHALL have the type of the entry, its expanded target, its source, the pattern of `delete-glob`, and the key, value name, value type and data of `registry-set`. It SHALL have `folder: true` when the source is a folder inside the setup. The engine SHALL NOT look at a source outside the setup or on a network share for this.

#### Scenario: Registry value

- **WHEN** a manifest has a `registry-set` entry
- **THEN** its row has the key, the value name, the value type and the data

#### Scenario: Source that is a folder

- **WHEN** the source of an entry is a folder inside the setup
- **THEN** its row has `folder: true`
- **AND** the row of a file, of a source outside the setup and of a source that is not there has no `folder`

### Requirement: A plan of an archive reads only the archive

For a setup in an archive, `plan` SHALL answer from the entries of the archive and SHALL look up nothing beside it. Outside Linux only the extracted files settle a source with a `~`, a colon, a letter beyond ASCII, or a name of dots and spaces: its row SHALL have `folder: true`, unless the archive holds exactly that file.

#### Scenario: Source that is a folder in an archive

- **WHEN** `plan` runs on a `.endstate` or `.zip` file that has entries below the source of an entry or of a config set
- **THEN** its row has `folder: true`
- **AND** a folder of the same name beside the archive makes no difference

### Requirement: Every command reads one manifest from an archive

The commands that read an archive and the extraction SHALL give an entry the same name, so they get the same `manifest.jsonc` and `metadata.json`. An entry whose name starts with a slash or has backslashes SHALL be found as well.

#### Scenario: Archive with another way to write the name

- **WHEN** the only manifest of an archive is the entry `/manifest.jsonc`, or its only metadata is `/metadata.json` or `.\metadata.json`
- **THEN** every command that takes an archive loads it

#### Scenario: Archive with two entries for one manifest

- **WHEN** two entries of an archive are its `manifest.jsonc` or its `metadata.json`
- **THEN** every command refuses the archive, says that it holds two entries for one file, and changes nothing

#### Scenario: Archive with a name of only dots and spaces on Windows

- **WHEN** an entry of an archive has such a name, other than `.` and `..`
- **THEN** every command refuses the archive on Windows, and changes nothing

### Requirement: A row names a module that the catalogue confirms

A row of `restoreEntries` SHALL carry `module` when the catalogue confirms the module, else the given name as `claimedModule`. A config set with only a `claimedModule` SHALL NOT be restored, and `_manifest` SHALL NOT select it.

#### Scenario: App that can be a Flatpak or another package

- **WHEN** an entry of a Flatpak module writes below `~/.var/app/<id>/config/` on Linux
- **THEN** its row also has the place in `otherTarget` that the entry writes when the app is installed as another package
- **AND** a row of `restore` has no `otherTarget`, because `restore` does not write there

#### Scenario: Entry whose module has another target

- **WHEN** an entry names apps.demo and the catalogue does not confirm its target
- **THEN** its row has `claimedModule: "apps.demo"` and no `module`

### Requirement: Manifest paths on a network share

A manifest SHALL NOT include a file from a network share unless the including manifest lies on that share. `plan` and a preview SHALL NOT look up another manifest path on a network share.

#### Scenario: Include from a share

- **WHEN** a local manifest includes a path on a network share
- **THEN** loading fails with a validation error and the path is not opened

#### Scenario: Manifest on the same share

- **WHEN** a manifest on a share includes a file from that share
- **THEN** the include loads

#### Scenario: Checked path in a plan

- **WHEN** `manual.verifyPath` names a network share
- **THEN** `plan` does not open it and answers `network_path_not_checked`

#### Scenario: Restore entry in a preview

- **WHEN** the source or the target of a restore entry names a network share
- **THEN** a preview does not open it, and lists the entry as planned with the reason `network_path_not_checked`

### Requirement: Checks on a network share belong to no module

An entry of `verify` whose path or command is on a network share belongs to no module: with `--no-restore`, or with a filter that lacks `_manifest`, `verify` and `rebuild` SHALL NOT look it up, and SHALL report its item as skipped with the reason `network_path_not_checked`. `plan` SHALL name every such path in a warning and in the list `networkPaths`.

#### Scenario: Verify entry with a filter

- **WHEN** `verify` or `rebuild` runs with `--restore-filter apps.demo`, and an entry of `verify` has a path or a command on a network share
- **THEN** the path is not opened, and the item is `skipped` with the reason `network_path_not_checked`
- **AND** the entries of `verify` with other paths are checked

#### Scenario: Verify entry without a restore

- **WHEN** `verify` or `rebuild` runs with `--no-restore`, with or without a filter
- **THEN** the entry on the network share is `skipped` with the reason `network_path_not_checked`

#### Scenario: Verify entry without a filter or with the reserved word

- **WHEN** `verify` or `rebuild` runs without `--no-restore`, and without a filter or with one that contains `_manifest`
- **THEN** the entry on the network share is checked

#### Scenario: Verify entry in a plan

- **WHEN** a manifest has entries of `verify` with a path or a command on a network share
- **THEN** `plan` opens none of them, and one warning `network_path_not_checked` and `networkPaths` name each path

### Requirement: Capabilities give the reserved word

Capabilities SHALL contain the reserved word as `features.restoreFilter.manifestEntries`, once every requirement above holds. Clients SHALL read the word from there.

#### Scenario: Client checks for support

- **WHEN** a client reads `capabilities --json`
- **THEN** `features.restoreFilter.manifestEntries` is `_manifest`
