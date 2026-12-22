## ADDED Requirements

### Requirement: Chosen skips keep an apply complete

The apply `outcome` SHALL stay `complete` when every skipped item is one the person chose. Skipped items SHALL remain in the result.

#### Scenario: Restore left off

- **WHEN** `apply` runs without `--enable-restore` on a manifest with portable settings that differ from the host
- **THEN** each differing setting is reported `skipped` with reason `restore_disabled`
- **AND** the outcome is `complete` if every app is installed or present

#### Scenario: Another skip, a failure or an incomplete-run warning

- **WHEN** an item is skipped for another reason, such as `choose_playback_device`, or an item fails
- **THEN** the outcome is `partial`
- **AND** so is the outcome when the warning is `config_not_carried`, `source_inventory_unmapped`, `profile_path_unavailable` or `profile_path_conflict`

#### Scenario: A config set that was not restored

- **WHEN** a config set failed or was rolled back, or was skipped with a reason other than `already_up_to_date`, `restore_filtered` or `restore_not_enabled`, or an inline `restore` entry failed
- **THEN** the outcome is `partial`, in a dry run too
- **AND** a skipped config set whose module is used only by apps that the choices exclude does not lower the outcome
- **AND** a captured setting of a desktop that the computer does not run lowers it, unless `--restore-filter` leaves its module out

#### Scenario: A module restore with nothing left to do

- **WHEN** a bundle whose optional file is missing is applied twice
- **THEN** the second run reports its config set `skipped` without a reason
- **AND** the outcome is `complete` both times

#### Scenario: A dry run on a new computer

- **WHEN** a dry run reports `target_not_detected` for the module of an app that the same run would install
- **THEN** the outcome is `preview`
- **AND** in a live run `target_not_detected` gives `partial`

#### Scenario: An advisory PATH note

- **WHEN** every app is installed or present, nothing failed and the warning `user_bin_not_on_path` is present
- **THEN** the outcome is `complete`
- **AND** the warning stays in `warnings`

#### Scenario: An app excluded in the choices

- **WHEN** the choices skip an app that has portable settings
- **THEN** the app, or a source package, is reported `skipped` with reason `excluded_by_profile` and the app's settings are not reported
- **AND** the outcome is `complete` if nothing else is skipped or failed

### Requirement: Verify can follow the scope of a setup

`verify --no-restore` SHALL report a differing portable setting as `skipped`
with reason `restore_disabled`, and each captured configuration and the Home
Manager check as `skipped` with reason `restore_not_enabled`. It SHALL still report a matching setting as `pass`.
`verify --restore-filter <expr>` SHALL check only the modules the filter
selects. Without either flag, verify SHALL check every setting and captured
configuration.

#### Scenario: Verify after a restore-off setup

- **WHEN** `verify --no-restore` runs after an apply that left restore off
- **THEN** no setting or configuration result has status `fail` because of unrestored content

#### Scenario: Verify without the flag

- **WHEN** `verify` runs and a declared setting differs from the host
- **THEN** that setting has status `fail` with reason `config_drift`

#### Scenario: A filter entry names no module

- **WHEN** `verify --restore-filter` carries an entry that names no module of the full catalog, and the run loaded a non-empty full catalog
- **THEN** the result carries the warning `restore_filter_unknown_module` with that entry as `moduleId`
- **AND** the warning changes no check status and no summary count
- **AND** the entry selects no module, so a filter made only of such entries checks no setting and no captured configuration; app install checks and the Home Manager check still run
