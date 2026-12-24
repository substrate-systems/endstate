## ADDED Requirements

### Requirement: apply can be limited to a subset of manifest apps

`--only <id[,id...]>` SHALL limit `plan`, `apply`, `rebuild` and `verify` to the rows with these IDs. The filter SHALL be applied to the manifest before planning, so planning, driver execution, config-module expansion, restore scoping, verification, events and summary counts operate exactly as if the manifest contained only what these rows stand for. Omitting `--only` SHALL leave behavior unchanged.

#### Scenario: Subset installs only the selected apps
- **WHEN** `apply --only git-git,7zip-7zip` runs against a manifest with five apps
- **THEN** only `git-git` and `7zip-7zip` are planned and executed
- **AND** the summary counts reflect two apps, not five

#### Scenario: Subset preview via dry-run
- **WHEN** `apply --only git-git --dry-run` is invoked
- **THEN** the preview reflects only the selected app and nothing is executed

#### Scenario: Restore scope follows the subset
- **WHEN** `apply --only git-git --enable-restore` runs against a manifest where both `git-git` and another app have matching config modules
- **THEN** only config modules matched to `git-git` are considered for restore
- **AND** a module that only its path on the computer matches is not, although its program is installed

### Requirement: Every planned row can be selected

`plan`, `apply` and `verify` SHALL list the same rows for the same file and choices. `--only` SHALL accept the ID of each of them, also of a row that comes from a source inventory package or from a configuration module without a package, or that is skipped. For every set of rows, a run with their IDs SHALL have exactly these rows, each with the same package, state, reason and mapping, except for a row whose package an unselected row carried.

#### Scenario: An app from the list of distribution packages
- **WHEN** a manifest has the app `player` and the source inventory `apt: search, versions, helper`, the catalogue maps `search` and `versions`, and `apply --only player,search` runs
- **THEN** the run has the rows `player` and `search` and no other
- **AND** the saved settings of `search` are restored and those of `versions` are not
- **AND** `--only helper` fails, because this package has no row

#### Scenario: A configuration module that is found by its folder
- **WHEN** a file has the app `one` and lists in `configModules` a module of an app that has no package
- **THEN** `plan`, `apply --dry-run` and `verify` all have a row for both
- **AND** `plan --only` and `apply --only` accept both IDs

#### Scenario: Two apps share one package
- **WHEN** the apps `one` and `two` become one package
- **THEN** the row `two` has the reason `duplicate_package`, and `mapping.carriedBy` is `one`
- **AND** with `--only two` the row `two` installs the package

### Requirement: A row that stands for a module says so

When a file has settings in `configModules` for an app that it does not list, and the engine makes the row, the row SHALL have `standsFor` with the ID of the module, in `plan`, `plan --target`, `apply` and `apply --dry-run`. No other row SHALL have the field, and nothing in a file SHALL set it.

#### Scenario: Settings of an app that the file does not list
- **WHEN** a file lists the app `one`, and `configModules` has `apps.folder`, whose app is known by its folder
- **THEN** the row `folder` has `standsFor: "apps.folder"`, also with `--only folder`
- **AND** the row `one` has no `standsFor`

#### Scenario: A file that tries to set the mark
- **WHEN** the file lists an app `folder` of its own, with a key `standsFor`
- **THEN** no row has `standsFor`

### Requirement: Exactly the settings of the selected apps come back

With `--only`, a restore SHALL bring exactly the settings of the selected apps. An app owns a module by its package, else by its name, whatever is on the computer. `capture --exclude`, `--only`, `--restore-filter` and the `appIds` of `plan --target` SHALL use this one rule. With `--restore-filter` too, a restore SHALL write only what both options select. Both go by the module that the catalogue confirms.

#### Scenario: The app is another channel or language of the program
- **WHEN** a file holds the settings of `apps.writer`, the app `writer-pre` with the package `Example.Writer.PreRelease`, of which the catalogue knows only `Example.Writer`, and an unrelated app `git`
- **THEN** `apply --only writer-pre --enable-restore` restores the settings of `apps.writer`
- **AND** `apply --only git --enable-restore` does not, also not with `--restore-filter apps.writer`, and says nothing about settings without an app

### Requirement: Settings of no app can be selected and are named

`--only` SHALL accept the ID of a module with settings in the file, which brings these settings and no app. `plan`, and `apply` with restore on, SHALL warn about settings that stay out and belong to no app of the file.

#### Scenario: A desktop setting is left out and named
- **WHEN** a file holds the app `player` and the settings of `apps.player` and `desktop.clock`, and `apply --only player --enable-restore` runs
- **THEN** the settings of `apps.player` are restored and those of `desktop.clock` are not
- **AND** the warning `only_settings_left_out` has the `moduleId` `desktop.clock`

#### Scenario: A desktop setting is selected
- **WHEN** `apply --only desktop.clock --enable-restore` runs on the same file
- **THEN** only the settings of `desktop.clock` are restored, and no app is planned

#### Scenario: A hand-written entry or an own Home Manager configuration
- **WHEN** a file holds a restore entry without a module, or a Home Manager configuration that is not made of programs
- **THEN** a run with `--only` and without `_manifest` in `--restore-filter` leaves it out and warns without a `moduleId`

### Requirement: A restore filter selects settings of no app

With `--only`, a module that `--restore-filter` names and that no app of the file owns SHALL count as named by `--only`, because a client that lists apps and modules apart has no row for it.

#### Scenario: A client names apps and modules apart
- **WHEN** `apply --only player --enable-restore --restore-filter apps.player,desktop.clock` runs on the same file
- **THEN** the settings of both modules are restored, and no warning names `desktop.clock`

#### Scenario: Everything is named
- **WHEN** `--only` has the ID of every row that `plan` lists, and `--restore-filter` every module and `_manifest`, for a file of any kind on any system, of which each restore entry names a module
- **THEN** the run is the same as without both flags
- **AND** a module whose program is absent, and that only a path can find, has the reason that it has without them, not `restore_filtered`

### Requirement: The own part of a setup comes whole or not at all

The own part of a setup is each restore entry and each entry of `verify` that belongs to no module of the catalogue, also when it names one, and the whole `homeManager` configuration. When `--only` or `--restore-filter` is given, the own part SHALL come only when the filter contains `_manifest`, and then whole. No ID of `--only` SHALL bring a piece of it. Without both options it SHALL come. `plan`, `apply`, its dry run, `rebuild` and `verify` SHALL agree.

#### Scenario: Own entries with one app
- **WHEN** `apply --only player --enable-restore --restore-filter apps.player,_manifest` runs on a file with settings of `apps.player` and `apps.writer`, whose apps it lists, and an entry that names no module
- **THEN** the settings of `apps.player` and the entry are restored, and those of `apps.writer` are not
- **AND** no warning `only_settings_left_out` counts the entry

#### Scenario: Own entries without settings of an app
- **WHEN** the same run has the filter `_manifest`
- **THEN** the entry is restored and the settings of no app are, because a run writes only what both options select

#### Scenario: Entry whose module the catalogue does not confirm
- **WHEN** an entry names `apps.writer`, the catalogue does not confirm it, and a run names in `--only` the app `player`, the app `writer` or the module
- **THEN** the entry is restored with `_manifest` in the filter, and never without it

#### Scenario: Home Manager
- **WHEN** a file declares a flake, or `settings` with files and the programs of two apps, and the run names one of the apps
- **THEN** with `_manifest` in the filter the whole declared configuration is activated, with both programs
- **AND** without the word nothing of it is, and the warning `only_settings_left_out` says so when no filter is given

#### Scenario: No app at all
- **WHEN** `--only` has no value or a blank one, and the filter is `_manifest`
- **THEN** the run fails with `MANIFEST_VALIDATION_ERROR` as without the filter

### Requirement: A check comes with what it belongs to

An entry of `verify` belongs to each module of the catalogue that has the same check, whatever its data. One whose path or command leads to a network share belongs to none. With `--only` or `--restore-filter`, `verify` and `rebuild` SHALL evaluate and list an entry only when both options select one of its modules, or when it belongs to none and the own part of the setup comes.

#### Scenario: Checks with one app
- **WHEN** `verify --only player` or `rebuild --only player` runs on a file with the checks of `apps.player` and `apps.writer`, and one that no module has
- **THEN** only the checks of `apps.player` are evaluated, and the result lists no other

#### Scenario: Checks with a filter
- **WHEN** `verify` runs with the filter `apps.player`, and then with `apps.player,_manifest`
- **THEN** the check that no module has is evaluated only in the second run

#### Scenario: Check of two modules
- **WHEN** two modules of the catalogue have the same check and the lists select one of them
- **THEN** the check is evaluated

### Requirement: A preview lists what the lists leave out

With `--show-left-out`, `plan` and `apply --dry-run` SHALL list in `actions[]`, `settings[]`, `configResolutions[]` and `restoreEntries[]` each row that the setup has for this system, in one order for all lists. Each row SHALL have `selected`: true when the command with these options acts on the row or reports it, else false. `plan` has no `configResolutions[]`. `--only ""` and `--restore-filter ""` SHALL be accepted here and select nothing.

#### Scenario: One app of three
- **WHEN** a file has three apps with settings, and `plan --only one --show-left-out` runs
- **THEN** each list has the rows of all three, in the order that they have without `--only`
- **AND** only the rows of `one` have `selected: true`

#### Scenario: Nothing is chosen yet
- **WHEN** `apply --dry-run --only "" --restore-filter "" --show-left-out` runs
- **THEN** every row is there with `selected: false`, and the summary counts none

#### Scenario: Restore is off
- **WHEN** `apply --dry-run --show-left-out` runs without `--enable-restore`
- **THEN** each row of the settings lists has `selected: false`, and the status and reason that it has with restore on

### Requirement: One selection for all lists

`selected` SHALL come from the lists and the setup, and never from what is installed. A row of one thing SHALL have the same `selected` in each list. A preference SHALL be selected only with its app. A captured set of a module that finds its app only by the installed package SHALL NOT be selected when `--only` leaves out each app that has it, also when `--only` names the module.

#### Scenario: The module without its app
- **WHEN** `--only` names the module of a captured set that only the installed package shows, and not the app
- **THEN** `configResolutions[]` and `restoreEntries[]` say `selected: false`, whether or not the app is installed

#### Scenario: Files that need no app
- **WHEN** `--only` names a module whose files have a fixed place, and not its app
- **THEN** each list says `selected: true` for them, and the run writes them

### Requirement: The reason of a left-out row does not depend on the lists

A row with `selected: false` SHALL have the status and reason that it has when the whole setup is chosen and restore is on. Only `duplicate_package`, `conflicting_handlers` and `target_collision`, which are about two rows, MAY differ on a row with `selected: true`.

#### Scenario: A setting that cannot work
- **WHEN** an app is too old for a setting, and no list selects the setting
- **THEN** its row says `app_version_unsupported`, with every list

#### Scenario: The app of a setting is left out
- **WHEN** `--only` names the module of a setting and not its app, and the app is not installed
- **THEN** the row has `selected: false`, and not the reason `setting_owner_unavailable`

#### Scenario: Another writer of the same file
- **WHEN** a captured set that no list selects has a target that `homeManager.settings.files` or another captured set also writes
- **THEN** its row says `target_collision`, and nothing is evaluated for it

### Requirement: Left-out rows change nothing else

The rows with `selected: true` SHALL be the rows that the same command gives without `--show-left-out`, field by field, but for rows that say there only that the options leave them out. Counts, events, warnings, the other fields and the exit code SHALL be those of that command. A real run and other commands SHALL refuse the option with `MANIFEST_VALIDATION_ERROR` before they change anything. Without the option every answer SHALL stay as it was.

#### Scenario: Same rows with and without the option
- **WHEN** a dry run has any `--only` and any `--restore-filter`, with and without the option
- **THEN** the rows with `selected: true` equal the rows without the option, and so do the summary, the warnings and the events

#### Scenario: Real run
- **WHEN** `apply --show-left-out` runs without `--dry-run`
- **THEN** it fails with `MANIFEST_VALIDATION_ERROR` and changes nothing

#### Scenario: Value after an equals sign
- **WHEN** `plan` or `apply --dry-run` runs with `--show-left-out=true`
- **THEN** the answer is that of `--show-left-out`

### Requirement: Nothing is fetched for a left-out row

For a row with `selected: false` the engine SHALL contact no server, evaluate no configuration, and ask no package source but the standard one of the installer. A row that cannot be answered so SHALL have the reason `not_checked`. A path on a network share keeps `network_path_not_checked`.

#### Scenario: App from another source
- **WHEN** `--only` leaves out a winget app with the source `msstore`
- **THEN** the source is not asked, and the row has the status `unknown` and the reason `not_checked`
- **AND** the same row is looked up when `--only` names it

#### Scenario: Captured set that Home Manager places
- **WHEN** a preview without `--enable-restore`, or with a filter that leaves the set out, runs with the option
- **THEN** no configuration is evaluated, and the row of the set has the reason `not_checked`

### Requirement: Subset selection is validated before execution

Ids in `--only` that match no row and no module with settings in the file SHALL fail the run with a validation error that names the unknown ids, before any planning or execution. An empty `--only` value SHALL likewise be rejected.

#### Scenario: Unknown id is a pre-execution error
- **WHEN** `apply --only git-git,not-a-real-id` is invoked
- **THEN** the run fails with a validation error naming `not-a-real-id`
- **AND** nothing is installed or modified

#### Scenario: Empty selection is rejected
- **WHEN** `apply --only ""` is invoked
- **THEN** the run fails with a validation error

### Requirement: Subset selection composes safely with other flags

`apply --only` combined with `--prune` SHALL be rejected with a validation error: prune converges the machine to the exact manifest set, and pruning against a deliberate subset would classify every unselected app as removable drift.

#### Scenario: only + prune is rejected
- **WHEN** `apply --only git-git --prune --confirm` is invoked
- **THEN** the run fails with a validation error and no plan is executed

### Requirement: Subset support is advertised as a capability

The capabilities envelope SHALL list `--only` in `commands.apply.flags` and `commands.plan.flags` so clients can gate a per-app selection UI on engine support.

#### Scenario: Capabilities advertises the preview of left-out rows
- **WHEN** a client reads `commands.plan.flags` and `commands.apply.flags`
- **THEN** both list `--show-left-out`

#### Scenario: Capabilities advertises the flag
- **WHEN** a client invokes `capabilities --json`
- **THEN** `commands.apply.flags` and `commands.plan.flags` include `--only`
