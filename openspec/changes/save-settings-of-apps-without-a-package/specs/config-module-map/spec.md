## ADDED Requirements

### Requirement: A capture saves the settings of an app without a package

On Windows, a capture without a selection SHALL attach a config module to an installed app that has no package reference when the app's name in the list of installed software fits one of the module's `matches.uninstallDisplayName` patterns. It SHALL then collect what the module names, with the module's `secrets` rules, as for a package. This holds for modules without a `package` detector.

#### Scenario: An app from its maker's site

- **WHEN** the list of installed software has "Example Tuner 4.6", no package manager knows it, and a module names the package `Vendor.Tuner` and the listed name `^Example Tuner`
- **THEN** the capture saves the files and the preferences that the module names
- **AND** it does not warn that the app is not known

#### Scenario: Another package with the same name

- **WHEN** an app has the package `Other.Tuner` and the name "Example Tuner 4.6"
- **THEN** the module of `Vendor.Tuner` does not attach by the name

#### Scenario: The app was removed and left its files

- **WHEN** a save has the settings of an app without a package, the app is no longer installed, and `capture --update` runs
- **THEN** the save keeps the settings that it had, and does not take what the app left on the computer

#### Scenario: An entry without a maker

- **WHEN** the entry "Example Tuner 4.6" names no maker, so the save has no row for it, and the module has preferences
- **THEN** the capture reads no preference of the app and warns `app_identity_unavailable` with the module
- **AND** an update keeps every value that the save had

### Requirement: A selection takes the settings of an app without a package only by all of its name

With `--only`, a config module SHALL attach to a chosen app without a package when the listed name is all of a name that the module expects, or when `--only` names the module too. The save SHALL then have the files and the preferences. Otherwise it SHALL have neither, and the warning `app_identity_unavailable` SHALL name the module and say how to add them.

#### Scenario: The chosen app is the app of the module

- **WHEN** `capture --only` names the app "Example Tuner 4.6" and a module expects `^Example Tuner`
- **THEN** the save has the files and the preferences of the module, and nothing of an app that was not chosen
- **AND** a version with a dot, an architecture and the words of an installer in the name do not count

#### Scenario: Only the start of the name fits

- **WHEN** `capture --only` names the app "Example Tuner Pro 4.6" and the module expects `^Example Tuner`
- **THEN** the save has neither the files nor the preferences of the module, and a warning names it
- **AND** when `--only` names the module too, the save has both

#### Scenario: A file to share

- **WHEN** `capture --only --share` names the app "Example Tuner 4.6"
- **THEN** the file has no settings of the module, and a warning names it

### Requirement: A setup gives an app without a package its preferences back

On Windows, plan, apply and verify SHALL treat the preferences of a saved app without a package as those of a package when the app is on the computer. It SHALL be there when the list of installed software has it, or when Winget or Chocolatey has a package that the module names and the module expects all of the saved name. The row of the app SHALL then be `present`, and nothing SHALL install.

#### Scenario: The same computer

- **WHEN** a file and a preference of "Example Tuner 4.6" changed after the save, and `apply --enable-restore` runs
- **THEN** both have the saved values, and an undo brings back what was there before the run

#### Scenario: A new computer has the app

- **WHEN** a new Windows computer has the app from its maker's site or as a package that the module names
- **THEN** apply writes the files and the preferences, and the row says that the app is there already
- **AND** an entry with another key counts when it has the same name apart from a version with a dot, the architecture and the words of an installer

#### Scenario: A new computer does not have the app

- **WHEN** the new Windows computer has neither
- **THEN** apply writes the files, and each preference is `skipped` with reason `setting_owner_unavailable`
- **AND** once the person installed the app, the same apply writes the preferences

#### Scenario: Another program with a similar name

- **WHEN** the new computer has "Example Tuner Pro 4.6" or "Example Tuner 2" and the save has "Example Tuner 4.6"
- **THEN** no preference is written

#### Scenario: The package of the module is another program

- **WHEN** the save has "Example Tuner Pro 4.6", the module expects `^Example Tuner`, and the new computer has the package of the module
- **THEN** the row does not say that the app is there, and no preference is written
