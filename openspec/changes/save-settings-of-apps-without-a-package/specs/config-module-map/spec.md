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

#### Scenario: A selection

- **WHEN** `capture --only tuner` runs for an app without a package
- **THEN** no module attaches by the app's name

#### Scenario: Which app the settings belong to

- **WHEN** plan, apply or verify looks for the app that owns the settings of a save
- **THEN** the rule for owners holds as before, by the package and else by the name
