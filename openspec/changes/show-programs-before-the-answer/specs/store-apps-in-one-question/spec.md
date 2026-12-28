## ADDED Requirements

### Requirement: No app of the Store is lost with one question for both sources

`capture` and `scan` SHALL ask Winget for the apps of both its sources in one question, unless the person leaves the Store out. When the answer has no app of the Store, they SHALL ask for the Store alone before they conclude that there is none.

#### Scenario: Winget searches the Store only when it is named

- **WHEN** a person marked the Store as such a source, and an app of the Store is installed
- **THEN** the save has the app

#### Scenario: A computer without an app of the Store

- **WHEN** neither answer has an app of the Store
- **THEN** the save says nothing of a failure of the Store
