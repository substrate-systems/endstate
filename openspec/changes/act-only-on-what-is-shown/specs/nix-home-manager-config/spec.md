## ADDED Requirements

### Requirement: A dry run evaluates no configuration of the setup

A dry run SHALL NOT evaluate `homeManager.flake` or `homeManager.config`, alone or together with config sets that Home Manager places. It SHALL report the configuration as one that would be activated and was not checked, with the reason `home_manager_not_evaluated` in the item event and in the result, and with one warning of that code.

#### Scenario: Setup with a flake

- **WHEN** `apply --dry-run --enable-restore` runs on a manifest with `homeManager.flake`
- **THEN** nothing of the flake is fetched or evaluated
- **AND** the row has the status `would_configure` and the reason `home_manager_not_evaluated`
- **AND** one warning says that the configuration was not checked

#### Scenario: Configuration together with captured settings

- **WHEN** the manifest has `homeManager.config` and a config set that Home Manager places
- **THEN** the dry run evaluates neither, and the config set stays planned

### Requirement: A dry run evaluates what the engine renders

A dry run SHALL still evaluate a configuration that the engine renders from `homeManager.settings` or for config sets alone. Such a configuration SHALL use only the pinned inputs of the engine. A name in `homeManager.settings.programs` SHALL be an option path; any other name SHALL be refused.

#### Scenario: Settings that the engine renders

- **WHEN** the manifest has only `homeManager.settings`
- **THEN** the dry run evaluates the rendered configuration and checks its files

#### Scenario: A program name that is no option path

- **WHEN** a name in `homeManager.settings.programs` has a character that an option path cannot have
- **THEN** the engine writes and evaluates no configuration and names the refused name

### Requirement: A restore filter governs the config stage

When a restore filter is given without the reserved word `_manifest`, the engine SHALL NOT prepare, evaluate, activate or verify the manifest's `homeManager` configuration. Selected config sets that Home Manager places SHALL still run. With any filter, and with `--only`, the engine SHALL refuse an activation that holds only config sets when the active configuration has files that the new one lacks.

#### Scenario: Filter without the word

- **WHEN** `apply --enable-restore --restore-filter apps.demo` runs on a manifest with `homeManager`
- **THEN** the configuration is not evaluated or activated, in a preview too
- **AND** `restoreEntries` lists it with `selected: false`

#### Scenario: Filter with the word

- **WHEN** a manifest has `homeManager` and the filter contains `_manifest`
- **THEN** the configuration is activated as without a filter

#### Scenario: Activation that would drop files

- **WHEN** a filter is given, with or without `_manifest`, or `--only` is, the activation holds only config sets, and the active configuration has files that the new one lacks
- **THEN** the engine activates nothing and the active files stay
- **AND** the message names `_manifest` only when the manifest has a `homeManager` that the options left out

#### Scenario: No filter

- **WHEN** a restore runs without a filter and without `--only`
- **THEN** config sets are activated as before
