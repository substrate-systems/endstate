## ADDED Requirements

### Requirement: Say when a saved app follows a likeness

When a saved app loses its uninstall entry and follows the only new entry with the same name apart from the version and the same publisher, the answer SHALL say why. A kept save SHALL mark that move in history.

#### Scenario: An app gets a new entry

- **WHEN** capture updates a save, or keep, refresh, the daily run or install-updates saves a move by likeness
- **THEN** the answer says that the old entry is gone and that the save took the new entry with the same name apart from the version and the same publisher
- **AND** a kept save shows that reason on its move in history

#### Scenario: The entry still matches

- **WHEN** the key and publisher still match, including on the next update
- **THEN** the answer gives no likeness sentence and the change gets no likeness mark

#### Scenario: Older history has no mark

- **WHEN** an earlier move has no likeness field
- **THEN** how the app was matched is unknown
