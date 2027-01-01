## ADDED Requirements

### Requirement: A Plasma module takes a value that a Windows settings module saved

A desktop module SHALL name the module, the key, the value name, the type and a closed table of values in `fromWindows`. The engine SHALL take the value from the registry values in the save, and the place in Plasma from its own catalogue only. The form of the save SHALL NOT change. A value without an entry in the table SHALL NOT be placed.

#### Scenario: A value crosses

- **WHEN** a save from Windows holds a value in the table, Plasma 6.6 or later runs, and restore is enabled
- **THEN** the engine sets the value of the table in Plasma and checks it
- **AND** `staying[]` does not name that value

#### Scenario: The save was made before this change

- **WHEN** a save of an earlier engine holds the same registry value
- **THEN** it crosses in the same way

#### Scenario: The value is absent

- **WHEN** the save has no such value, or says that it did not exist
- **THEN** nothing is written and the preview has no row for the setting

#### Scenario: The value cannot be used

- **WHEN** the value has another type, is no whole number, is out of range or is there twice
- **THEN** nothing is written for it, `staying[]` names it, and the other settings go on

#### Scenario: A module is not allowed

- **WHEN** a module names a registry value that the named module does not save, the same Windows value twice, or a Plasma value that its target does not allow
- **THEN** the validation of the catalogue fails

### Requirement: Light or dark changes through Plasma's own command

The engine SHALL change the colour scheme with `plasma-apply-colorscheme` and SHALL read the scheme in force afterwards. It SHALL NOT change the look, the icons, the pointer or the automatic switch. It SHALL leave a scheme that already is as light or as dark as the saved value.

#### Scenario: A dark Windows

- **WHEN** the save says dark for apps and Plasma has a light scheme
- **THEN** Plasma has Breeze Dark at once, and still has it after a sign-in

#### Scenario: A dark scheme of the person's own

- **WHEN** the save says dark and the person's own scheme in Plasma is dark
- **THEN** the preview has no row, and nothing is written

#### Scenario: Plasma switches by itself

- **WHEN** the automatic switch between day and night is on
- **THEN** nothing is written, and the row is `skipped` with `desktop_change_refused` and the cause

#### Scenario: The command or the scheme is missing

- **WHEN** the command or the file of the scheme is not on the computer
- **THEN** nothing is written, and the row names what is missing

### Requirement: The undo of light or dark brings back the exact state

Before the change, the engine SHALL record each key that the command can touch, with its value or its absence. The undo SHALL bring each of them back. It SHALL NOT overwrite a choice that the person made after the setup.

#### Scenario: The person's own scheme and accent colour

- **WHEN** a setup replaced the person's own scheme, and the person undoes it, before or after a sign-in
- **THEN** the scheme, the accent colour, every recorded colour and every absent key are as before the setup

#### Scenario: The earlier scheme has no file, or no session runs

- **WHEN** the person undoes the setup
- **THEN** the recorded keys are back, and the result says that running programs follow after the next sign-in

#### Scenario: The person chose other colours after the setup

- **WHEN** the scheme, the accent colour, the look or the automatic switch changed after the setup
- **THEN** the undo leaves the colours alone, and the warning `setting_conflict` names the setting

### Requirement: A person sees only the settings that would change

A preview SHALL have one row with a plain name for each setting that would change. It SHALL have no row when the person's value equals the new one, or when no one set the key and its proven default equals it.

#### Scenario: Plasma already behaves that way

- **WHEN** Plasma already has the value of the table
- **THEN** the preview has no row for the setting, and nothing is written

#### Scenario: A person leaves a setting out

- **WHEN** a restore filter does not name the module of a setting
- **THEN** that setting is not written

### Requirement: A setting stays away where its place is not proven

The engine SHALL write a crossed setting only in a running session of a Plasma release that the module supports. A refusal for one setting SHALL NOT stop the others.

#### Scenario: Another desktop runs

- **WHEN** the save is set up on GNOME, on another desktop or on macOS
- **THEN** nothing is written, and `staying[]` names each saved value

#### Scenario: Plasma is too old

- **WHEN** Plasma 5 or a Plasma 6 before 6.6 runs
- **THEN** the setting is `skipped` with `unknown_generation`, and nothing is written

#### Scenario: No session runs

- **WHEN** Plasma is installed and no graphical session runs
- **THEN** the setting is `skipped` with `target_detection_failed`, and nothing is written

#### Scenario: An administrator locked the setting

- **WHEN** a system file locks the key
- **THEN** that setting is `skipped` with `desktop_change_refused`, and the others are set
