## ADDED Requirements

### Requirement: The preview of a setup shows the looks of its save

Each row of `apply --dry-run` SHALL have the `maker` and the `icon` that the save holds for its app, by the rules and limits for the rows of `plan`. For a part that the save does not hold, the row SHALL have what the uninstall list of this Windows gives for the entry that the save names. A run that changes something SHALL send neither.

#### Scenario: A person opens a save of this computer

- **WHEN** a person previews a save that holds an icon for an app
- **THEN** the row of the app in `apply --dry-run` has the icon, also when the app is already here

#### Scenario: A save without looks

- **WHEN** a person previews a save of an earlier engine on the computer that it came from
- **THEN** the rows of the installed apps have the makers and icons that this computer gives
