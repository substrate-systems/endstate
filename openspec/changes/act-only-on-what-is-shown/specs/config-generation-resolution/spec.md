## ADDED Requirements

### Requirement: A retired config set stays behind with its reason

When a save holds a config set that the catalogue lists as retired, the engine SHALL skip that set with the reason `config_set_missing`, SHALL say in `message` why its settings are not restored, and SHALL restore the rest of the save.

#### Scenario: Set with accounts

- **WHEN** a save holds a retired config set with the accounts of an app
- **THEN** nothing of the set is written, and `message` says what the file holds and what the person can do instead
