## ADDED Requirements

### Requirement: A Windows save holds the desktop settings that can cross

A capture of settings on Windows SHALL ask Windows, through documented calls that only read, for each setting of a closed list, and SHALL write each answer to `windowsValues[]` with its id and a whole number. A setting that cannot be read SHALL NOT stop the capture. The engine SHALL NOT write a guessed value.

#### Scenario: A person turned snapping off

- **WHEN** snapping is off on a Windows computer and the person saves their settings
- **THEN** `windowsValues[]` has `snap-at-edges` with the value 0

#### Scenario: One setting cannot be read

- **WHEN** one call fails or gives a value outside its range
- **THEN** that id is not in the save, and every other setting is
- **AND** one warning names the setting when the call failed

#### Scenario: The save is for other people

- **WHEN** a capture runs with `--share`, `--sanitize` or `--portable`
- **THEN** the save has no `windowsValues[]`

#### Scenario: An older engine opens the save

- **WHEN** an engine that does not know `windowsValues[]` opens the save
- **THEN** it gives the same answer as for the save without the list

### Requirement: A Plasma module says which Windows value it takes

A desktop module SHALL name its Windows source, its default and a closed table of values in `fromWindows`. The engine SHALL take the file, the group, the key and the value of Plasma from the module only, never from the save. A value that the table does not have SHALL NOT be placed.

#### Scenario: A value crosses

- **WHEN** a save from Windows holds a value in the table, Plasma 6.6 or later runs, and restore is enabled
- **THEN** the engine writes the value of the table to the key of the module and checks it
- **AND** the result says that it takes effect after the next sign-in

#### Scenario: A value is not in the table

- **WHEN** a save holds an id that no module takes, or a value without an entry
- **THEN** nothing is written for it, and `staying[]` names the setting

#### Scenario: A module is not allowed

- **WHEN** a module names an unknown id, the same Windows value twice, or a Plasma value that its target does not allow
- **THEN** the validation of the catalogue fails

### Requirement: A person sees only the settings that would change

A preview SHALL have one row with a plain name for each setting that would change. It SHALL have no row when the person's value equals the wanted one, or when no one set the key and its proven default equals it. When the default is not proven, the row SHALL be shown. The row SHALL say when the change would replace a value that the person chose in Plasma.

#### Scenario: Plasma already behaves that way

- **WHEN** snapping is on in the save and nobody changed it in Plasma
- **THEN** the preview has no row for the two edges, and nothing is written

#### Scenario: A person already chose in Plasma

- **WHEN** the person's Plasma file holds another value for the setting
- **THEN** the row has `replacesOwnChoice` true

#### Scenario: A person leaves a setting out

- **WHEN** a restore filter does not name the module of a setting
- **THEN** that setting is not written

### Requirement: Every crossed setting can be undone

An undo SHALL give a crossed setting the state from before the setup, also the state that no one had set it. It SHALL work without a running session. It SHALL keep a value that changed after the setup, and say so. A setting whose change Plasma itself moves or spreads to other keys SHALL NOT cross in this way.

#### Scenario: A setting that nobody had set

- **WHEN** a setup wrote a Plasma key that was absent, and the person undoes it
- **THEN** the key is absent again

#### Scenario: A setting changed after the setup

- **WHEN** the person changed the setting in Plasma after the setup, and then undoes the setup
- **THEN** the newer value stays, and a warning names the setting

### Requirement: A setting stays away where its place is not proven

The engine SHALL write a crossed setting only in a running session of a Plasma release that the module supports. A refusal for one setting SHALL NOT stop the others.

#### Scenario: Another desktop runs

- **WHEN** the save is set up on GNOME, on another desktop or on macOS
- **THEN** nothing is written, and `staying[]` names each setting once with `no_place_on_this_system`

#### Scenario: Plasma is too old

- **WHEN** Plasma 5 or a Plasma 6 before 6.6 runs
- **THEN** the setting is `skipped` with `unknown_generation`, and nothing is written

#### Scenario: No session runs

- **WHEN** Plasma is installed and no graphical session runs
- **THEN** the setting is `skipped` with `target_detection_failed`, and nothing is written

#### Scenario: An administrator locked the setting

- **WHEN** a system file locks the key
- **THEN** that setting is `skipped` with `desktop_change_refused`, and the others are set

### Requirement: The same settings go from Plasma to Plasma

A capture on a supported Plasma SHALL save each of these settings from the same module that takes it from Windows. A key that the person did not set SHALL travel as not set, and a setup SHALL give it the default of Plasma.

#### Scenario: A chosen value

- **WHEN** a person turned tiling off in Plasma, saves, and sets up another computer with Plasma
- **THEN** tiling is off there after the next sign-in, and the undo brings back the earlier state
