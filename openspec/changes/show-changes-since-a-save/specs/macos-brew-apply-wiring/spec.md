## MODIFIED Requirements

### Requirement: Capture enumerates brew formulae and casks into the manifest

On macOS, `capture` SHALL record the installed top-level formulae and Casks of Homebrew as `driver: "brew"` apps. A formula SHALL have a bare `darwin` reference, and a Cask one with the `cask:` prefix. The installed version SHALL go to `seenVersion`, and `version` SHALL be absent. The identity SHALL be `(driver, ref)`, and an equal identifier from the realizer SHALL stay a separate entry with its own ID. Apps from the realizer SHALL carry no driver.

#### Scenario: Capture records formulae and casks routed to Brew

- **WHEN** `capture` runs on a macOS host with installed Homebrew formulae and Casks
- **THEN** the captured manifest SHALL include each top-level formula as a `driver: "brew"` app with a bare `darwin` reference
- **AND** it SHALL include each Cask as a `cask:`-prefixed `darwin` reference

#### Scenario: Cross-backend identifier collision preserves both entries

- **WHEN** Brew and the realizer enumerate the same identifier text
- **THEN** capture SHALL preserve both entries with their original backend provenance
- **AND** their manifest IDs SHALL remain unique and deterministic

#### Scenario: A missing version does not fail capture

- **WHEN** Homebrew exposes no version for a captured Brew package
- **THEN** the captured app SHALL have no `seenVersion`
- **AND** capture SHALL NOT fail because a version was unavailable

#### Scenario: A captured brew manifest round-trips to brew

- **WHEN** a manifest captured from a Brew-provisioned macOS host is re-applied
- **THEN** the previously captured formulae and Casks SHALL be installed again through the Brew driver
- **AND** they SHALL NOT be mis-attributed to the Nix realizer

### Requirement: Verify and plan report brew presence on darwin

On macOS the engine SHALL verify each `driver: "brew"` app by its presence in Homebrew. It SHALL plan a missing one as an install and a present one as a no-op. The results SHALL be part of the one verify or plan summary, with those of the realizer. A declared version SHALL be advisory: another installed version SHALL NOT be a failure. `apply` SHALL NOT downgrade or reinstall a present package only to match a declared version.

#### Scenario: Presence is the brew verify check

- **WHEN** `verify` runs on macOS for a `driver: "brew"` app that is installed
- **THEN** the engine SHALL report it as passing based on its Homebrew installation
- **AND** a `driver: "brew"` app that is not installed SHALL be reported as failing

#### Scenario: Plan reports a missing brew app as an install

- **WHEN** `plan` runs on macOS for a `driver: "brew"` app that is not installed
- **THEN** the engine SHALL report a planned install for that app routed to the brew driver
- **AND** a present brew app SHALL be reported as a no-op

#### Scenario: A declared version is advisory for formulae brew cannot version-select

- **WHEN** a brew app declares a version and another version is installed
- **THEN** `verify` SHALL pass the app and name the installed version
- **AND** `apply` SHALL NOT downgrade or reinstall the present package solely to match the declared version
