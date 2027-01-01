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

#### Scenario: Nobody changed the value on Windows

- **WHEN** the saved wait is 1 or the saved speed is 31, the values that Windows starts with
- **THEN** nothing is written, the preview has no row, and `staying[]` does not name it

#### Scenario: The value cannot be used

- **WHEN** the value has another type, is no whole number, is out of range or is there twice
- **THEN** nothing is written for it, `staying[]` names it, and the other settings go on

#### Scenario: A module is not allowed

- **WHEN** a module names a registry value that the named module does not save, the same Windows value twice, or a Plasma value that its target does not allow
- **THEN** the validation of the catalogue fails

### Requirement: The repeat of keys changes at once

The engine SHALL tell the running session about a change of the two keyboard settings, also in an undo.

#### Scenario: A session runs

- **WHEN** a setup or its undo changes the wait or the speed in a running session
- **THEN** it takes effect without a sign-in

#### Scenario: The speed on the computer has a fraction

- **WHEN** the person's speed in Plasma is not a whole number
- **THEN** it is not changed, and the row is `skipped` with `desktop_change_refused` and says why

### Requirement: Light or dark changes through Plasma's own command

The engine SHALL change the colour scheme with `plasma-apply-colorscheme` and SHALL read the scheme in force afterwards. It SHALL judge by the scheme in force, never by the key in one file. It SHALL NOT take the file that Plasma keeps in `kdedefaults` for a system file. It SHALL NOT change the look, the icons, the pointer or the automatic switch. It SHALL leave a scheme that already is as light or as dark as the saved value.

#### Scenario: A dark Windows

- **WHEN** the save says dark for apps and Plasma has a light scheme
- **THEN** Plasma has Breeze Dark at once, and still has it after a sign-in

#### Scenario: Plasma's own defaults name a scheme

- **WHEN** `kdedefaults/kdeglobals` names a scheme, as on an ordinary account
- **THEN** the setup and its undo work as without it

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

Before the change, the engine SHALL record each key that the command can touch, with its value or its absence, and the accent colour. The undo SHALL bring each of them back. Each state in which a setup or an undo can stop SHALL have an undo. It SHALL NOT overwrite a choice that the person made after the setup.

#### Scenario: The person's own scheme and accent colour

- **WHEN** a setup replaced the person's own scheme, and the person undoes it, before or after a sign-in
- **THEN** the scheme, the accent colour, every recorded colour and every absent key are as before the setup

#### Scenario: The accent colour comes from the wallpaper

- **WHEN** Plasma itself wrote another accent colour and other colours after the setup, because its option takes the accent from the wallpaper
- **THEN** the undo finds no conflict and brings the recorded state back
- **AND** Plasma may compute the accent once more

#### Scenario: The setup stopped before the command

- **WHEN** the record is there and the earlier scheme is still in force
- **THEN** the undo finds no conflict, and every recorded key is as before

#### Scenario: The setup stopped after the command

- **WHEN** the new scheme is in force and the setup did not finish
- **THEN** the undo brings back every recorded key

#### Scenario: The undo stopped after its command

- **WHEN** the earlier scheme is in force again and the recorded keys are not yet back, or only some of them
- **THEN** the next undo finds no conflict and brings them back

#### Scenario: The earlier scheme has no file, or no session runs

- **WHEN** the person undoes the setup
- **THEN** the recorded keys are back, and the result says that running programs follow after the next sign-in

#### Scenario: The person chose other colours after the setup

- **WHEN** the person chose a third scheme, another accent colour, another look or the automatic switch after the setup
- **THEN** the undo leaves the colours alone, and the warning `setting_conflict` names the setting

### Requirement: A person sees only the settings that would change

A preview SHALL have one row with a plain name for each setting that would change. It SHALL have no row when the person's value equals the new one, or when no one set the key and its proven default equals it. It SHALL name the value that is replaced when the person has one of their own in Plasma.

#### Scenario: Plasma already behaves that way

- **WHEN** Plasma already has the value of the table
- **THEN** the preview has no row for the setting, and nothing is written

#### Scenario: The person has a value of their own in Plasma

- **WHEN** the person set another value in Plasma
- **THEN** the message of the row names that value and the new one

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

### Requirement: The same settings go from Plasma to Plasma

A capture on a supported Plasma SHALL save these settings from the same modules. For light or dark it SHALL save the scheme in force. A scheme that does not travel SHALL NOT stop the capture, and the person SHALL be told.

#### Scenario: Plasma moved the name of the scheme

- **WHEN** a sign-in moved `BreezeDark` from the person's file to `kdedefaults`, and the person saves
- **THEN** the save holds `BreezeDark`

#### Scenario: Another scheme is in force

- **WHEN** the scheme in force is not one of the two Breeze schemes, or Plasma switches by itself
- **THEN** the save holds no scheme and every other setting
- **AND** the warning `settings_not_saved` names the module and says that the scheme does not travel
