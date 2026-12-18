## ADDED Requirements

### Requirement: Chosen skips keep an apply complete

The apply `outcome` SHALL stay `complete` when the only skipped items are
settings skipped with reason `restore_disabled` and apps skipped with reason
`excluded_by_profile`. The skipped items SHALL remain in the result. Any other
skipped item, any failed item and any warning that makes a run incomplete
SHALL still give `partial`.

#### Scenario: Restore left off

- **WHEN** `apply` runs without `--enable-restore` on a manifest that carries portable settings
- **THEN** each setting is reported `skipped` with reason `restore_disabled`
- **AND** the outcome is `complete` if every app is installed or present

#### Scenario: A setting that needs a choice

- **WHEN** a setting is skipped for any other reason, such as `choose_playback_device`
- **THEN** the outcome is `partial`

### Requirement: Verify can leave settings unchecked

`verify --no-restore` SHALL report each portable setting as `skipped` with
reason `restore_disabled` and SHALL NOT report it as drift. Without the flag,
verify SHALL report drift for a setting whose value differs.

#### Scenario: Verify after a restore-off setup

- **WHEN** `verify --no-restore` runs after an apply that left restore off
- **THEN** no setting result has status `fail`

#### Scenario: Verify without the flag

- **WHEN** `verify` runs and a declared setting differs from the host
- **THEN** that setting has status `fail` with reason `config_drift`
