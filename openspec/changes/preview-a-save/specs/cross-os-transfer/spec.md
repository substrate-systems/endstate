## ADDED Requirements

### Requirement: A skipped app has a reason and a readable name

Every app that the catalogue skips SHALL have a `reason` in the `actions[]` of `plan` and of `apply`. Its name SHALL NOT be a package identity with its manager.

#### Scenario: A plan skips an app

- **WHEN** `plan` runs on a system for which the catalogue has no install of an app
- **THEN** the action of the app has the reason that `apply` reports for it

#### Scenario: A distribution package is skipped

- **WHEN** a package from the list of distribution packages is skipped
- **THEN** its name does not contain the prefix of the package manager
- **AND** `mapping.sourceId` keeps the full identity
