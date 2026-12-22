## ADDED Requirements

### Requirement: A restore filter governs the config stage

When a restore filter is given without the reserved word `_manifest`, the engine SHALL NOT prepare, evaluate, activate or verify the manifest's `homeManager` configuration. Selected config sets that Home Manager places SHALL still run. With any filter, the engine SHALL refuse an activation that holds only config sets when the active configuration has files that the new one lacks.

#### Scenario: Filter without the word

- **WHEN** `apply --enable-restore --restore-filter apps.demo` runs on a manifest with `homeManager`
- **THEN** the configuration is not evaluated or activated, in a preview too
- **AND** `restoreEntries` lists it with `selected: false`

#### Scenario: Filter with the word

- **WHEN** a manifest has `homeManager` and the filter contains `_manifest`
- **THEN** the configuration is activated as without a filter

#### Scenario: Activation that would drop files

- **WHEN** a filter is given, with or without `_manifest`, the activation holds only config sets, and the active configuration has files that the new one lacks
- **THEN** the engine activates nothing and the active files stay
- **AND** the message names `_manifest` only when the manifest has a `homeManager` that the filter left out

#### Scenario: No filter

- **WHEN** a restore runs without a filter
- **THEN** config sets are activated as before
