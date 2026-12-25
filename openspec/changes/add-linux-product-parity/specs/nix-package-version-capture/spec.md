## MODIFIED Requirements

### Requirement: The Nix realizer capture path records the installed package version
When `capture` reads a package directly from a Nix profile, it SHALL parse the observed version from the element's store paths. It SHALL record that version in the captured app's `version` field for inspection. Exact reproducibility SHALL depend on the captured immutable installable/input provenance. A non-Nix manager's version SHALL remain source evidence and SHALL NOT populate the desired Nix app version.

#### Scenario: Captured manifest app carries the parsed store-path version
- **WHEN** capture reads a Nix profile element whose store path encodes a version
- **THEN** the captured app SHALL expose the parsed observed version
- **AND** its reproducible desired state SHALL be identified by the immutable Nix installable/input provenance rather than the version string alone

#### Scenario: Unparseable store path does not fail capture
- **WHEN** a Nix profile element's store paths do not yield a parseable version
- **THEN** the engine SHALL record an empty observed version for that element
- **AND** the run SHALL NOT fail because the display/inspection version was unavailable

#### Scenario: External manager version remains evidence
- **WHEN** discovery maps a dpkg, RPM, pacman, Flatpak, or Snap item to a Nix intent
- **THEN** the source manager's installed version SHALL be retained in discovery provenance
- **AND** it SHALL NOT be written as a request that Nix install an allegedly equivalent version

#### Scenario: Source and Nix versions differ
- **WHEN** the release Nixpkgs input resolves a mapped portable app to a version different from the source manager's observed version
- **THEN** capture/apply inspection SHALL show the source evidence and target resolution distinctly
- **AND** it SHALL NOT claim an exact cross-manager version match
