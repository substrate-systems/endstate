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

### Requirement: The first look at a setup contacts no server that it names

A client SHALL take `apply --dry-run --show-left-out` without `--enable-restore`, `--only` and `--restore-filter` as the first look at any setup, and SHALL start a preview with `--enable-restore` only with the filter that the person chose. The first look SHALL look up no path on a network share that `plan` does not look up, written as such or reached through a link.

#### Scenario: A setup from someone else names a place on a share

- **WHEN** a client takes the first look at a setup that names a path on a network share: in a check, an app to install by hand, the source or target of an entry, a registry import, a config set, the settings of a module or the Home Manager configuration
- **THEN** nothing looks up the path

#### Scenario: Each app has an answer at the first look

- **WHEN** a client takes the first look at a setup with an app from the Store
- **THEN** the row of the app says whether it is installed, and the client needs no second look for it
