## ADDED Requirements

### Requirement: One preview says what a plan says about a run

`apply --dry-run` SHALL list in `networkPaths` every path to a network share that `plan` lists there, whatever `--only` and a restore filter select, and SHALL open none of them. A run that changes something SHALL NOT have the list. With `--show-left-out`, the preview SHALL also warn about secrets that no configuration of the setup would place, whatever the options select. The capability `features.previewNetworkPaths` SHALL be `true` in an engine that does both.

#### Scenario: A setup checks a path on a network share

- **WHEN** a person previews a part of a setup whose `verify` entries name a path on a network share
- **THEN** `networkPaths` of the preview and of `plan` are the same, and the preview does not open the path

#### Scenario: The setup names secrets and nothing places them

- **WHEN** a person previews such a setup on Linux with `--show-left-out`, and without `--enable-restore` or with an empty filter
- **THEN** the preview has the warning `home_manager_secrets_not_placed`

#### Scenario: A client opens a save

- **WHEN** `features.previewNetworkPaths` is `true`
- **THEN** the client can show the setup from the preview alone
