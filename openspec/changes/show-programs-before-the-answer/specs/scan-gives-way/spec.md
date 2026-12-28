## ADDED Requirements

### Requirement: A scan gives way to other commands

When another command wants the package managers while `scan` uses them, `scan` SHALL end its own package manager and SHALL ask no further question. Each source without a whole answer SHALL be `failed` with the reason `stopped`, and no app of it counts as gone. A `scan` and an `updates` SHALL NOT stop each other.

#### Scenario: A person goes from the list of apps to a save

- **WHEN** `capture` starts while `scan` waits for Winget
- **THEN** `scan` ends Winget and answers with the reason `stopped` for it, and `capture` gets its turn
