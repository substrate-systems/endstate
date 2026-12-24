## ADDED Requirements

### Requirement: Settings that were not saved carry a reason code

A `configModules[]` entry SHALL have a `reason` when some or all of the module's settings were not saved: `not_found`, `required_file_missing`, `not_readable`, `unsafe_location`, `version_not_supported`, `not_supported`, `withheld`, `no_restore`, `account_bound`, `duplicate_settings` or `failed`. The entry SHALL NOT contain an absolute path of the computer. `configsCaptureErrors` SHALL keep its text.

#### Scenario: A file cannot be read

- **WHEN** the only settings file of a module exists and the engine may not read it
- **THEN** the entry has the status `error` and the reason `not_readable`
- **AND** the path of the file is not in the entry

#### Scenario: A part was saved

- **WHEN** the files of a module are saved and one of its registry values cannot be read
- **THEN** the entry has the status `captured` and the reason `not_readable`

### Requirement: A part that stays behind on purpose can have no reason

A file, registry key or value that `secrets` or `includeGlobs` leaves out MAY give no `reason` when the rest of the module was saved. `counts.sensitiveExcludedCount` SHALL count what `secrets` kept back.

#### Scenario: One of two files is private

- **WHEN** a module has one settings file that is saved and one that `secrets` names
- **THEN** the entry has the status `captured` and no reason
- **AND** `counts.sensitiveExcludedCount` is 1

### Requirement: Settings left out by rule are not failures

An entry SHALL have the status `skipped` when a rule left its settings out. The reason SHALL be `account_bound` for a module that `--share` leaves out. It SHALL be `duplicate_settings` when another saved module restores the same place. It SHALL be `no_restore` when the bundle takes only settings that it can restore.

#### Scenario: A capture to share

- **WHEN** `capture --share` meets a module that is bound to an account
- **THEN** its entry has the status `skipped` and the reason `account_bound`

#### Scenario: Two modules restore the same place

- **WHEN** two modules save settings for the same place and the bundle keeps one copy
- **THEN** the entry of the other module has the status `skipped` and the reason `duplicate_settings`

#### Scenario: A bundle with config sets

- **WHEN** a bundle holds config sets, and a module with plain files has no restore entry
- **THEN** its entry has the status `skipped` and the reason `no_restore`

### Requirement: Every entry says whether it can be shared

Every `configModules[]` entry SHALL have the boolean `neverShared`, with and without `--share`. It SHALL be `true` exactly for the modules that `--share` leaves out because they belong to an account, a device or a person.

#### Scenario: An ordinary capture of a mail program

- **WHEN** a capture without `--share` saves the files of a module that is bound to an account, and those of another module
- **THEN** the first entry has the status `captured` and `neverShared: true`, and the second has `neverShared: false`

### Requirement: Saved files that nothing restores are marked

A `captured` entry SHALL list in `byHand` those of its `paths` that nothing restores. A path is restored when a restore entry reads it or its folder, or when registry entries carry its values. It is also restored when it belongs to a config set, or when another saved module restores its place. Without such paths the entry SHALL have no `byHand`.

#### Scenario: Restore entries cover none, one or all files

- **WHEN** three modules save two files each, and restore entries cover no file of the first, one of the second and both of the third
- **THEN** `byHand` holds both paths for the first and only the other path for the second
- **AND** the third has no `byHand`

#### Scenario: Registry values

- **WHEN** two modules save registry values, and the bundle has registry entries only for those of the first
- **THEN** the first entry has no `byHand`, and `byHand` of the second holds its path

#### Scenario: A config set

- **WHEN** a module saves its files as a config set, and no plain restore entry reads them
- **THEN** the entry has no `byHand`

#### Scenario: Another module restores one of the files

- **WHEN** a module saves two files, and another saved module restores the place of one of them
- **THEN** that file is not in `byHand`
