## ADDED Requirements

### Requirement: A row says when it is a tool and no app

A row of `capture`, `scan`, `profile inspect`, `plan` and `apply --dry-run` SHALL have `kind` with the value `tool` when general rules show that a person does not open it as an app. The engine SHALL decide by the kind of package and by the last words of its name, never by a list of products. Without a certain answer, the row SHALL have no `kind`.

#### Scenario: A terminal program of Homebrew

- **WHEN** a Mac has a formula and a cask
- **THEN** the row of the formula has `kind` `tool`, and the row of the cask has none

#### Scenario: A driver and a game

- **WHEN** the uninstall list has "Example Graphics Driver 551.23" and "Example Truck Driver 2"
- **THEN** only the first one has `kind` `tool`
