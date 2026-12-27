## MODIFIED Requirements

### Requirement: Manual Apps Are Skipped During Install

An app that a person wrote into the setup as a manual one SHALL NOT be installed by the automated install stage. The same SHALL hold for an app that the save knows only by its settings, unless the person chooses the package that its module names for Windows.

#### Scenario: Manual app is skipped during apply
- **WHEN** `apply` is run and the manifest includes an app that a person marked as manual
- **THEN** the install stage skips that app
- **AND** no install command is issued for it, also when a module names a package of the app

#### Scenario: Manual app is reported in plan
- **WHEN** `apply` generates a plan that includes a manual-install app
- **THEN** the plan entry indicates the app requires manual installation
- **AND** the user is informed that the app must be installed outside of Endstate

#### Scenario: An app with only settings has a package in its module
- **WHEN** `apply` is run, the save knows an app only by its settings, and the module of the app names its own Windows package
- **THEN** no install command is issued for it before the person chooses that package
- **AND** the row offers the package
