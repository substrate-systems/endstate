## ADDED Requirements

### Requirement: A capture saves the settings of an app without a package

A capture without a selection SHALL match a config module to an app that has no package reference when the app's name in the list of installed software fits one of the module's `matches.uninstallDisplayName` patterns. An app with a package reference SHALL match by that reference and not by its name. A selection with `--only`, and apply, plan and verify, SHALL NOT match by name.

#### Scenario: An app from its maker's site

- **WHEN** the list of installed software has "Example Tuner 4.6", no package manager knows it, and a module names the package `Vendor.Tuner` and the listed name `^Example Tuner`
- **THEN** the capture saves the settings that the module names

#### Scenario: Another package with the same name

- **WHEN** an app has the package `Other.Tuner` and the name "Example Tuner 4.6"
- **THEN** the module of `Vendor.Tuner` does not match it by name

#### Scenario: A selection

- **WHEN** `capture --only tuner` runs for an app without a package
- **THEN** no module attaches by the app's name
