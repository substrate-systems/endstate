## ADDED Requirements

### Requirement: Discovery and capture version the apps that Endstate installed

The profile that Endstate writes gives its elements generated names (`p0`, `p1`). When no store path carries the element name, discovery and capture SHALL take the package name from the requested attribute, and otherwise from the store path itself. They SHALL leave the version empty when the store paths are unclear or disagree. They SHALL show the app ID, not the generated name.

#### Scenario: An app that Endstate installed has its version

- **WHEN** the element `p0` was requested as `nixpkgs#ripgrep` and its store path ends in `ripgrep-14.1.1`
- **THEN** discovery and capture SHALL report version `14.1.1`
- **AND** they SHALL name the app by its app ID, not `p0`

#### Scenario: The attribute differs from the package name

- **WHEN** the element `p0` was requested as `nixpkgs#nodejs_22` and its store path ends in `nodejs-22.4.1`
- **THEN** the version SHALL be `22.4.1`

#### Scenario: An unclear store path gives no version

- **WHEN** no known name starts the store path and more than one place in it can start the version
- **THEN** the version SHALL be empty
