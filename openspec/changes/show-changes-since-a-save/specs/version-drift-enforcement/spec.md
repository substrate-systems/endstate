## MODIFIED Requirements

### Requirement: Drift detection and convergence are scoped to the backend with per-package versions

Version drift and convergence SHALL apply only to package managers that install an exact version: Winget and Chocolatey. For Nix, Homebrew and Flatpak, a different version SHALL NOT be a failure in `verify`, also when the manifest has `version`. The result SHALL still name the installed version when it is known. `seenVersion` SHALL never cause a failure or an installation.

#### Scenario: Winget and Chocolatey enforce per-package version drift

- **WHEN** `verify` or confirmed repin runs for a versioned app routed to Winget or Chocolatey
- **THEN** the engine SHALL compare the installed version and use that app's selected driver for convergence

#### Scenario: Realizer backend ignores per-package version drift

- **WHEN** `verify` or `apply` runs through the Nix realizer and a package declares a version
- **THEN** the engine SHALL resolve the package through the realizer's reference as usual
- **AND** it SHALL NOT report version drift or attempt version convergence for that package

#### Scenario: A setup from an older macOS save

- **WHEN** an older save has `version` for a Homebrew app and the new computer gets a newer version
- **THEN** `verify` passes the app and names the installed version

#### Scenario: The computer has another version than the save saw

- **WHEN** an app has `seenVersion` 2.4.1 and no `version`, and version 2.5.0 is installed
- **THEN** `verify` passes the app
