## MODIFIED Requirements

### Requirement: The Nix realizer capture path records the installed package version

When `capture` reads a package from a Nix profile, it SHALL parse the installed version from the store paths. It SHALL record that version in `seenVersion` of the app, not in `version`. Exact reproducibility SHALL depend on the captured immutable input. The version of another package manager SHALL be recorded only together with that manager in `seenSource`. A store path without a parseable version SHALL leave the field absent and SHALL NOT fail the run.

#### Scenario: Captured manifest app carries the parsed store-path version

- **WHEN** `capture` runs on a realizer host and an element's store paths encode a version
- **THEN** the captured app for that element SHALL have `seenVersion` set to the parsed version
- **AND** it SHALL have no `version`

#### Scenario: Unparseable store path does not fail capture

- **WHEN** `capture` runs on a realizer host and an element's store paths do not yield a parseable version
- **THEN** the captured app SHALL have no `seenVersion`
- **AND** the run SHALL NOT fail because a version was unavailable

#### Scenario: External manager version remains evidence

- **WHEN** discovery maps a dpkg, RPM, pacman, Flatpak, or Snap item to a Nix intent
- **THEN** the source manager's installed version SHALL be retained in discovery provenance and in `seenVersion` with its `seenSource`
- **AND** it SHALL NOT be written as a request that Nix install an allegedly equivalent version

#### Scenario: Source and Nix versions differ

- **WHEN** the release Nixpkgs input resolves a mapped portable app to a version different from the source manager's observed version
- **THEN** capture and apply inspection SHALL show the source evidence and target resolution distinctly
- **AND** it SHALL NOT claim an exact cross-manager version match
