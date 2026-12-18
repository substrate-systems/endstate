## ADDED Requirements

### Requirement: Chosen skips keep an apply complete

The apply `outcome` SHALL stay `complete` when every skipped item is one the
person chose: a setting with a pending change skipped with reason
`restore_disabled`, and an app or source package skipped with reason
`excluded_by_profile` together with that app's settings. Skipped items SHALL
remain in the result. Any other skipped item, any failed item, and the warnings
`config_not_carried`, `source_inventory_unmapped`, `profile_path_unavailable`,
`profile_path_conflict` and `user_bin_not_on_path` SHALL give `partial`.

#### Scenario: Restore left off

- **WHEN** `apply` runs without `--enable-restore` on a manifest with portable settings that differ from the host
- **THEN** each differing setting is reported `skipped` with reason `restore_disabled`
- **AND** the outcome is `complete` if every app is installed or present

#### Scenario: A setting that needs a choice

- **WHEN** a setting is skipped for another reason, such as `choose_playback_device`
- **THEN** the outcome is `partial`

#### Scenario: An app excluded in the choices

- **WHEN** the choices skip an app that has portable settings
- **THEN** the app is reported `skipped` with reason `excluded_by_profile` and its settings are not reported
- **AND** the outcome is `complete` if nothing else is skipped or failed

### Requirement: Verify can follow the scope of a setup

`verify --no-restore` SHALL report a differing portable setting as `skipped`
with reason `restore_disabled` and each captured configuration as `skipped`
with the same reason. It SHALL still report a matching setting as `pass`.
`verify --restore-filter <expr>` SHALL check only the modules the filter
selects. Without either flag, verify SHALL check every setting and captured
configuration.

#### Scenario: Verify after a restore-off setup

- **WHEN** `verify --no-restore` runs after an apply that left restore off
- **THEN** no setting or configuration result has status `fail` because of unrestored content

#### Scenario: Verify without the flag

- **WHEN** `verify` runs and a declared setting differs from the host
- **THEN** that setting has status `fail` with reason `config_drift`
