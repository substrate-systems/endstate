## ADDED Requirements

### Requirement: A selected id selects exactly the apps that have it

With `--only`, `plan`, `apply`, `verify` and `rebuild` SHALL select every app of the merged manifest with exactly a given id, and no other app. The same SHALL hold for a row that comes from the source inventory. Apps MAY share an id. Apps that a config module adds SHALL follow the same rule.

#### Scenario: Two apps with one id

- **WHEN** a manifest has two apps with the id `demo` and `apply --only demo` runs
- **THEN** both apps are selected
- **AND** each has its own row, with its own version and package source

### Requirement: A selection needs ids that a list can name

When `--only` is given and an app has an id that is empty, has outer whitespace or has a comma, the run SHALL fail with `MANIFEST_VALIDATION_ERROR` that names the entry, before anything changes. Without `--only` such a manifest SHALL load as before.

#### Scenario: An id that a list cannot name

- **WHEN** a manifest has an app with an empty id, or with an id that has a comma or outer whitespace, and `--only` names another app
- **THEN** the run fails with `MANIFEST_VALIDATION_ERROR` that names the entry
- **AND** the same manifest without `--only` runs as before
