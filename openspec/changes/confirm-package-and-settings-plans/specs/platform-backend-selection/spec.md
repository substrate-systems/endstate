## ADDED Requirements

### Requirement: Native package absence requires a refresh

When PackageKit returns no match, the engine SHALL request a non-forced refresh at most once per run and only when the backend supports it. The refresh SHALL have a 15-second deadline and SHALL NOT prompt for a password. It SHALL change only the PackageKit cache, including in previews.

#### Scenario: The package lists refresh successfully

- **WHEN** PackageKit finds no match and the refresh succeeds
- **THEN** the engine SHALL look up the missing packages again
- **AND** it SHALL report `native_missing` only for packages still missing

#### Scenario: The refresh does not succeed

- **WHEN** the refresh is refused, fails, is unsupported or reaches its deadline
- **THEN** the engine SHALL ask the local package list of the distribution about the unconfirmed misses
- **AND** it SHALL count a package in that list as installed and report `native_unknown` for every other one
- **AND** it SHALL NOT refresh again in the same run

#### Scenario: Verify after an unconfirmed miss

- **WHEN** the refresh did not succeed and the local package list answers that the package is not installed
- **THEN** `verify` SHALL report the app as `fail` with the reason `missing`

#### Scenario: The refresh runs out of time

- **WHEN** the refresh reaches its deadline and a package stays `native_unknown`
- **THEN** the message SHALL say that trying again in a few minutes can help, because the package lists may still be loading
- **AND** the message SHALL NOT say so after a refresh that ended in another way

#### Scenario: Every package is found on the first lookup

- **WHEN** the first lookup finds every package
- **THEN** the engine SHALL NOT refresh the lists
