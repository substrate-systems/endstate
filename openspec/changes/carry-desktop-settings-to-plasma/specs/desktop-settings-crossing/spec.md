## ADDED Requirements

### Requirement: A Plasma module takes a value that a Windows settings module saved

A desktop module SHALL name the module, the key, the value name, the type and a closed table of values in `fromWindows`. The engine SHALL take the value from the registry values in the save, and the place in Plasma from its own catalogue only. The form of the save SHALL NOT change. A value without an entry in the table SHALL NOT be placed. A saved value SHALL leave `staying[]` only when it was placed, would be placed in a preview, or is already there in Plasma.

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
- **THEN** nothing is written for it, the preview has no row, `staying[]` names it, and the other settings go on

#### Scenario: A module is not allowed

- **WHEN** a module names a registry value that the named module does not save, the same Windows value twice, or a Plasma value that its target does not allow
- **THEN** the validation of the catalogue fails

### Requirement: The start value of Windows does not replace a choice in Plasma

The value that Windows starts with SHALL NOT replace another value that the person has of their own in Plasma.

#### Scenario: The start value of Windows meets a value of the person's own

- **WHEN** the saved wait is 1 or the saved speed is 31, and the person has another value of their own in Plasma
- **THEN** nothing is written, the preview has no row, and `staying[]` names the saved value

#### Scenario: The start value of Windows meets an untouched Plasma

- **WHEN** the saved wait is 1 or the saved speed is 31, and nobody set the key in Plasma
- **THEN** the value crosses as any other, with a row

#### Scenario: A check after the setup

- **WHEN** a person runs `verify` or `rebuild`, and the value that Windows starts with did not replace their own
- **THEN** that setting is no difference, and the run reports none for it

### Requirement: The repeat of keys changes at once on Wayland

The engine SHALL tell the running session about a change of the two keyboard settings, also in an undo. Under X11 the row SHALL say that the change comes at the next sign-in.

#### Scenario: A session runs

- **WHEN** a setup or its undo changes the wait or the speed in a running Wayland session
- **THEN** it takes effect without a sign-in

#### Scenario: The session uses X11

- **WHEN** a setup changes the wait or the speed in an X11 session
- **THEN** the row says that the change comes at the next sign-in

#### Scenario: The speed on the computer has a fraction

- **WHEN** the person's speed in Plasma is not a whole number, and the saved speed is not 31
- **THEN** it is not changed, the row is `skipped` with `desktop_change_refused` and says why, and `staying[]` names the saved value

#### Scenario: A system file sets the key

- **WHEN** a system file sets the wait or the speed, and the person has no value of their own
- **THEN** nothing is written for it, and the row is `skipped` with `desktop_change_refused` and names the file

#### Scenario: A system file sets the key and the person has their own value

- **WHEN** a system file sets the wait or the speed, and the person has another value of their own
- **THEN** the value crosses as any other, and an undo brings the person's own value back

### Requirement: A person sees only the settings that would change

A preview SHALL have one row with a plain name for each setting that would change. It SHALL have no row when the person's value equals the new one, or when no one set the key and its proven default equals it, or when the value that Windows starts with would replace the person's own. It SHALL name the value that is replaced when the person has one of their own in Plasma.

#### Scenario: Plasma already behaves that way

- **WHEN** Plasma already has the value of the table
- **THEN** the preview has no row for the setting, nothing is written, and `staying[]` does not name the value

#### Scenario: The person has a value of their own in Plasma

- **WHEN** the person set another value in Plasma, and the saved value is not the one that Windows starts with
- **THEN** the message of the row names that value and the new one

#### Scenario: A person leaves a setting out

- **WHEN** a restore filter does not name the module of a setting
- **THEN** that setting is not written, and `staying[]` names the saved value

### Requirement: A setting stays away where its place is not proven

The engine SHALL write a crossed setting only in a running session of a Plasma release that the module supports. A refusal for one setting SHALL NOT stop the others, and its saved value SHALL stay in `staying[]`.

#### Scenario: Another desktop runs

- **WHEN** the save is set up on GNOME, on another desktop or on macOS
- **THEN** nothing is written, and `staying[]` names each saved value, also one that Windows starts with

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

A capture on a supported Plasma SHALL save these settings from the same modules. A value that cannot travel SHALL NOT stop the capture, and the person SHALL be told.

#### Scenario: The person set the repeat in Plasma

- **WHEN** the person saves on Plasma and sets up another Plasma
- **THEN** the other Plasma has the same wait and the same speed

#### Scenario: A value cannot travel

- **WHEN** the person's speed in Plasma has a fraction, or the wait is outside 100 to 5000 or the speed outside 1 to 200, and the person saves
- **THEN** the save holds every other setting, and the warning `settings_not_saved` names the module
