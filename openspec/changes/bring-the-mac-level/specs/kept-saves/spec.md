## ADDED Requirements

### Requirement: A Mac keeps saves too

Each command of `saves` SHALL work on macOS, and `commands.saves` SHALL say so. An app that came into the folders of apps since the save SHALL count as new, and SHALL go into the kept save as a new package does.

#### Scenario: A new app from a website

- **WHEN** the switch is on, and the person has put a new app into the folder of apps
- **THEN** `saves refresh` puts it into the save, and `saves undo` takes it out again

#### Scenario: An app was deleted

- **WHEN** an app of the save is no longer in the folder
- **THEN** it stays in the save, and `notSaved` names it with `gone`
