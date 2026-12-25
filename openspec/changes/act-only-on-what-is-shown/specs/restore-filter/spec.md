## REMOVED Requirements

### Requirement: RestoreFilter for Per-Module Config Selection

**Reason**: A filter now limits entries without a module too.
**Migration**: "A restore filter limits everything that a restore writes" replaces it. Add `_manifest` to a filter that has to run those entries.

## ADDED Requirements

### Requirement: A restore filter limits everything that a restore writes

The apply, restore, rebuild and verify commands SHALL support a `--restore-filter` flag that limits everything a restore writes to what the filter names. A filter names config modules, and with the reserved word `_manifest` everything that belongs to no module. A filter that names nothing SHALL be an error before anything changes. Without a filter and without `--only`, ownership SHALL NOT influence what runs. With both options, a restore SHALL write only what both options select.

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

#### Scenario: The reserved word with an app subset

- **WHEN** `apply --enable-restore --only demo --restore-filter apps.demo,_manifest` is run with a manifest that has entries of apps.demo, one that names apps.demo and that the catalogue does not confirm, and one that names no module
- **THEN** all of them are executed
- **AND** without `_manifest` in the filter, or without a filter, only the entries of apps.demo are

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

With a filter, a restore entry SHALL count for the module that it names only when that module in this engine's catalogue has, or in a released version had, on this system, an entry of the same kind with the same target, and the entry's source stays inside the setup. Targets SHALL be compared after the expansion that the restore itself uses. Every other entry SHALL need `_manifest`. The check SHALL apply to each entry of a legacy lane by itself.

#### Scenario: Same target in another spelling

- **WHEN** an entry names apps.demo and writes that module's target, spelled with `..`, an environment variable or the full path
- **THEN** `--restore-filter apps.demo` executes it

#### Scenario: Another target

- **WHEN** an entry names apps.demo and its target is not one of that module's targets on this system, today or in a released version
- **THEN** `--restore-filter apps.demo` does not execute it
- **AND** the other entries of the same lane that do count are executed

#### Scenario: Older save without module names

- **WHEN** an entry has no `fromModule` and its source lies in `configs/demo/`
- **THEN** the entry names apps.demo and the same check applies

#### Scenario: No catalogue

- **WHEN** the catalogue cannot be loaded
- **THEN** with a filter only `_manifest` selects restore entries
- **AND** a restore without a filter executes all entries

### Requirement: A filter brings back an older save

An entry whose target a released version of the named module had SHALL count for this module like an entry with a target of today. When another module has the target now, the entry SHALL belong to that module, and either name in the filter or in `--only` SHALL select it.

#### Scenario: Module that saves less now

- **WHEN** a released version of apps.demo had the target `~/.demo`, today it has `~/.demo/demo.conf`, and `apply --enable-restore --restore-filter apps.demo` is run with a save of that version
- **THEN** the entry with `~/.demo` is executed
- **AND** its row has `module` apps.demo

#### Scenario: Place that no release had

- **WHEN** an entry names apps.demo with a target inside or above a former target
- **THEN** a filter with apps.demo leaves it out

#### Scenario: Target that moved to another module

- **WHEN** a save has an entry of apps.demo whose target apps.other has now
- **THEN** its row has `module` apps.other
- **AND** a filter with apps.demo or with apps.other selects it

#### Scenario: Module that gets narrower

- **WHEN** a change removes a target from a module and does not write the list again
- **THEN** a test fails and gives the command that writes it

### Requirement: The list of former targets holds no shared place

A former target SHALL be an exact target. The catalogue SHALL refuse one that is a home folder, or a folder or a registry key that many apps share, or that holds one of these.

#### Scenario: Former target that is a home folder

- **WHEN** the list gives apps.demo the former target `~`
- **THEN** the catalogue leaves it out and reports `invalid_former_target`

### Requirement: A setting of an older save that would do harm is left out with a reason

The list of former targets SHALL name each exception with a reason. A filter without `_manifest` SHALL leave an exception out. The run SHALL then warn with the module and the reason when the module is selected, or when nothing else of the module is in the setup. One warning SHALL name everything of a module that stays behind, also a part of an entry and a config set that the module has no more.

#### Scenario: Setting that would do harm

- **WHEN** a save has an entry of apps.demo that is an exception, and `apply --enable-restore --restore-filter apps.demo` is run
- **THEN** the entry is not executed
- **AND** the warning `restore_entries_not_selected` has `moduleId` apps.demo and the reason
- **AND** without a filter the entry is executed

#### Scenario: Registry key below a setting that comes back

- **WHEN** an exception names a registry key below one that apps.demo restores, and the module does not capture that key any more
- **AND** a save has both, and `apply --enable-restore --restore-filter apps.demo` or `--only apps.demo` is run
- **THEN** the entry is executed without that key and the keys below it
- **AND** the warning `restore_entries_not_selected`, or `only_settings_left_out` for `--only`, has `moduleId` apps.demo, the key and the reason, also with `--dry-run`, in `plan` and when the entry does not name its module
- **AND** without a filter and without `--only` the key is written too

### Requirement: Results list everything that a restore can write

The plan, apply, restore and rebuild results SHALL contain `restoreEntries` with one row for each restore entry, each entry of a legacy lane and each config set, whether or not the filter selects it. The rows of `plan` SHALL have `selected` when it has `--only` or `--restore-filter`. App preferences SHALL have no row there: `settings[]` is the second list of what a restore writes, and preferences that the filter leaves out are absent from it.

#### Scenario: Manifest with only inline entries

- **WHEN** `plan` or `apply --dry-run --enable-restore` runs on a manifest with only inline entries
- **THEN** `restoreEntries` has one row for each of them, without a module

#### Scenario: Preview with a filter keeps all rows

- **WHEN** a preview runs with `--restore-filter apps.vscode`
- **THEN** rows that the filter leaves out are present with `selected: false`
- **AND** `settings[]` holds only the preferences of apps.vscode

### Requirement: A plan takes the restore filter

`plan` SHALL support `--restore-filter` with the rule of `apply`, so that the same options give the same `selected`, the same `settings[]` and the same answer about settings that stay out. `plan --target` looks at nothing on this computer, which the rule needs, so it SHALL refuse the option. Capabilities SHALL list the option in `commands.plan.flags`.

#### Scenario: Same options for a plan and a run

- **WHEN** `plan` and `apply --dry-run --enable-restore` run with `--only demo --restore-filter apps.demo,_manifest`
- **THEN** each row of `restoreEntries` has the same `selected` in both

#### Scenario: Plan with a filter alone

- **WHEN** `plan --restore-filter apps.demo` runs on a manifest with entries of apps.demo and one without a module
- **THEN** `restoreEntries` has a row for all of them, and only those of apps.demo have `selected: true`

#### Scenario: Plan for another system with a filter

- **WHEN** `plan --target linux --restore-filter apps.demo` is run
- **THEN** it fails with `MANIFEST_VALIDATION_ERROR`

### Requirement: The list says what its command can write

`plan` SHALL describe what `apply` and `rebuild` can write, and `restore --dry-run` what `restore` writes. The list of plan, apply and rebuild SHALL also have the Home Manager configuration. `restore` never activates that configuration, so its list SHALL NOT name it. `plan` SHALL build the list without evaluating a package or a configuration.

#### Scenario: Home Manager configuration

- **WHEN** `plan`, `apply` or `rebuild` runs on a manifest with `homeManager`
- **THEN** `restoreEntries` has a row with the type `home-manager` for the configuration, and one for each file that its `settings` declare
- **AND** the target of such a file is the place where Home Manager writes it, whatever `XDG_CONFIG_HOME` the shell has

#### Scenario: Secret that places a file

- **WHEN** `homeManager.secrets` has an entry that places a file in the home folder
- **THEN** `restoreEntries` has a row with the type `home-manager-file` and the target of this file
- **AND** the row has no `source`, and no command reads the file that the entry refers to
- **AND** an entry that sets a variable instead has no row

#### Scenario: Restore command and Home Manager

- **WHEN** `restore` runs on a manifest with `homeManager`
- **THEN** `restoreEntries` has no row for the configuration, and nothing activates it

### Requirement: Secrets need a configuration that places them

`homeManager.secrets` alone activate nothing. When neither `homeManager` nor a config set of the setup has a configuration for Home Manager on the system, `plan`, `apply` and `rebuild` SHALL list no row for the secrets, and SHALL say so with the warning `home_manager_secrets_not_placed`. When the options leave out the only such config sets but not `homeManager`, the rows of the secrets SHALL have `selected: false`, with the same warning.

#### Scenario: Setup with secrets alone

- **WHEN** `plan`, or `apply` with restore on, runs on Linux or macOS with a setup whose `homeManager` has only `secrets` and that has no config set for Home Manager
- **THEN** `restoreEntries` has no row for the configuration or a secret, and the warning `home_manager_secrets_not_placed` is there
- **AND** `plan --target` for such a system gives the warning too

#### Scenario: Config set that brings the activation

- **WHEN** such a setup also has a config set of apps.demo that Home Manager places, and `--restore-filter apps.demo,_manifest` is given
- **THEN** the rows of the secrets have `selected: true`, without the warning

#### Scenario: Config set left out

- **WHEN** the same setup runs with `--restore-filter _manifest`
- **THEN** the rows of the secrets have `selected: false`, and the warning is there

### Requirement: A plan for another system lists no writes of this computer

`plan --target` looks at nothing on this computer, so its result SHALL have no `restoreEntries` and no `networkPaths`.

#### Scenario: Plan for another system

- **WHEN** `plan --target linux` is run on Windows with a setup that has restore entries
- **THEN** the result has neither `restoreEntries` nor `networkPaths`

### Requirement: A row says what a restore entry does

A row of `restoreEntries` SHALL have the type of the entry, its expanded target, its source, the pattern of `delete-glob`, and the key, value name, value type and data of `registry-set`. It SHALL have `folder: true` when the source is a folder inside the setup. The engine SHALL NOT look at a source outside the setup or on a network share for this.

#### Scenario: Registry value

- **WHEN** a manifest has a `registry-set` entry
- **THEN** its row has the key, the value name, the value type and the data

#### Scenario: Source that is a folder

- **WHEN** the source of an entry is a folder inside the setup
- **THEN** its row has `folder: true`
- **AND** the row of a file, of a source outside the setup and of a source that is not there has no `folder`

### Requirement: A row names the place that a link leads to

The engine SHALL follow the links of a relative source, the source itself and junctions of Windows included. When they lead out of the setup, the entry SHALL belong to no module, and its row SHALL have the place in `sourceLeadsTo`. The engine SHALL read only the links for this. At a link whose text names a network share other than that of the setup it SHALL stop, and a preview SHALL NOT open the source.

#### Scenario: Source that is a link out of the setup

- **WHEN** an entry names apps.demo with its target, and the source is a link inside the setup to a file outside it
- **THEN** its row has `claimedModule: "apps.demo"`, no `module`, and the place of the file in `sourceLeadsTo`
- **AND** `--restore-filter apps.demo` does not execute it

#### Scenario: Link to a network share

- **WHEN** a source lies behind a link inside the setup whose text names a network share
- **THEN** `plan` and a preview do not contact the server, and `sourceLeadsTo` has the path on the share
- **AND** the preview lists the entry as planned with the reason `network_path_not_checked`

#### Scenario: Link inside the setup

- **WHEN** the links of a source lead to another place inside the setup
- **THEN** its row has no `sourceLeadsTo`, and the entry can belong to its module

#### Scenario: Copy of a link

- **WHEN** the source of a `copy` entry is itself a link, or a folder that holds a link or something that is no file, and the target differs
- **THEN** a preview and the run report the entry as failed with the same error, and the run writes nothing for it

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

### Requirement: A dry run lists what plan lists

For one manifest, one computer and the same options, `plan` and `apply --dry-run` SHALL give the same rows in `restoreEntries` and in `actions[]`. Both SHALL name the module of a row from the whole catalogue, and SHALL take the folders of an archive from its entries. A skipped row of `plan` SHALL have the `reason` that the dry run has.

#### Scenario: Folder in an archive

- **WHEN** `apply --dry-run` runs on an archive that has entries below the source of an entry
- **THEN** its row has `folder: true`, as in `plan`

#### Scenario: Module of another system

- **WHEN** an entry has the source of a module that the catalogue has only for another system
- **THEN** its row names that module in `plan` and in `apply --dry-run`

#### Scenario: Link beside an archive

- **WHEN** a link beside an archive has the place of a relative source and leads out of that folder
- **THEN** `plan` and `apply` give the entry the same module, by the entries of the archive
- **AND** a preview and the run report the entry as failed, and the run writes nothing for it
- **AND** `apply` with `--enable-restore` fails when it is a file of the `homeManager` section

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

A manifest SHALL NOT include a file from a network share unless the including manifest lies on that share. `plan`, a preview and `profile` SHALL NOT open a path of a setup that leads to a network share, however it is written: as a network path, with `..`, as an absolute path, or through a link or junction, of which the engine SHALL read only the text. A link that cannot be followed SHALL be an error of the include or the source.

#### Scenario: Include from a share

- **WHEN** a local manifest includes a path on a network share
- **THEN** loading fails with a validation error and the path is not opened

#### Scenario: Include that leads to a share

- **WHEN** an include, or a folder on the way to it, is a link whose text names a network share
- **THEN** loading fails with the same validation error, and nothing behind the link is opened
- **AND** `profile inspect` does not open it either

#### Scenario: Manifest on the same share

- **WHEN** a manifest on a share includes a file from that share
- **THEN** the include loads

#### Scenario: Checked path in a plan

- **WHEN** `manual.verifyPath` names a network share, or leads to one through a link
- **THEN** `plan` does not open it and answers `network_path_not_checked`
- **AND** `plan --target` does not open it either, and answers as for any other path

#### Scenario: Restore entry in a preview

- **WHEN** the source of a restore entry leads to a network share, in whatever form it is written, or the target names one
- **THEN** a preview does not open it, and lists the entry as planned with the reason `network_path_not_checked`

#### Scenario: Setup on a share

- **WHEN** a setup lies on a network share and a relative source or an include of it leads to a place on that share, also through a link that the system follows
- **THEN** a preview reads the source, and the include loads

#### Scenario: Link that cannot be followed

- **WHEN** a source or an include lies behind a link that leads to itself
- **THEN** a preview reports the entry as failed with an error, and the manifest with the include does not load

#### Scenario: Files beside a setup

- **WHEN** the `metadata.json` or the `.meta.json` beside a manifest is a link to a network share
- **THEN** `profile inspect` and `profile list` do not open it

#### Scenario: Export

- **WHEN** a target of `export-config --dry-run`, or a source that `validate-export` checks, leads to a network share
- **THEN** it is not opened, and the event has the reason `network_path_not_checked`
- **AND** `validate-export` does not count the source as valid

### Requirement: Files from outside the setup are named

`plan`, `apply`, `restore`, `rebuild` and `verify` SHALL name, in one warning `include_outside_setup`, each file that an include brings from outside the folder of the setup: by an absolute path, by a path with `..`, through a link, or from another include. They SHALL still load these files.

#### Scenario: Include beside the setup folder

- **WHEN** a setup includes `../common.jsonc`, and that file includes a file in another folder
- **THEN** each of the commands loads both files and names both in one warning

#### Scenario: Include in the setup folder

- **WHEN** every include is a file in the folder of the setup, also when it is written as an absolute path
- **THEN** there is no such warning

### Requirement: Every source of an export is in the export folder

`validate-export` SHALL report a source that leads out of the export folder as an error, whether its entry is optional or not and whether the file exists or not. This holds for an absolute path, for a path with `..` and for a link in the export folder. The event SHALL have the reason `outside_export`.

#### Scenario: Optional source beside the export

- **WHEN** an optional entry has the source `../notes` and that file exists
- **THEN** `valid` is false and `errors` names the source
- **AND** the event has the status `fail` and the reason `outside_export`

#### Scenario: Link inside the export

- **WHEN** a source is a link in the export folder to another file of the export folder
- **THEN** it counts as valid

### Requirement: Checks on a network share belong to no module

An entry of `verify` whose path or command leads to a network share belongs to no module: `verify` and `rebuild` SHALL NOT look it up when `--only` or a filter is given and the filter lacks `_manifest`. With `--no-restore` they SHALL NOT look it up either, and SHALL report its item as skipped with the reason `network_path_not_checked`. `plan` without `--target` SHALL name every such path in a warning and in the list `networkPaths`.

#### Scenario: Verify entry with a filter

- **WHEN** `verify` or `rebuild` runs with `--restore-filter apps.demo`, and an entry of `verify` has a path or a command on a network share
- **THEN** the path is not opened, and the result does not list the entry

#### Scenario: Verify entry without a restore

- **WHEN** `verify` or `rebuild` runs with `--no-restore`, and without a filter or with one that contains `_manifest`
- **THEN** the entry on the network share is `skipped` with the reason `network_path_not_checked`

#### Scenario: Verify entry without a filter or with the reserved word

- **WHEN** `verify` or `rebuild` runs without `--no-restore`, and without a filter and `--only`, or with a filter that contains `_manifest`
- **THEN** the entry on the network share is checked

#### Scenario: Verify entry in a plan

- **WHEN** a manifest has entries of `verify` with a path or a command on a network share
- **THEN** `plan` opens none of them, and one warning `network_path_not_checked` and `networkPaths` name each path

### Requirement: Capabilities give the reserved word

Capabilities SHALL contain the reserved word as `features.restoreFilter.manifestEntries`, once every requirement above holds. Clients SHALL read the word from there.

#### Scenario: Client checks for support

- **WHEN** a client reads `capabilities --json`
- **THEN** `features.restoreFilter.manifestEntries` is `_manifest`
