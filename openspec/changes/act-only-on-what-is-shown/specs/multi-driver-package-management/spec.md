## ADDED Requirements

### Requirement: Rows name any source that is not standard

Package rows of plan, preview and apply, and their item events, SHALL carry `otherSource` when the final reference does not provably come from the driver's standard collection. The Microsoft Store SHALL stay named in `source`.

#### Scenario: Standard package

- **WHEN** an app has a plain Nix attribute name, `nixpkgs#hello`, a winget id, a plain Chocolatey id, a Homebrew name such as `cask:demo` or a Flathub id
- **THEN** its row has no `otherSource`

#### Scenario: Package from another flake

- **WHEN** an app has the reference `github:example/tools#demo`
- **THEN** its row has `otherSource: "github:example/tools"`

#### Scenario: Package from another tap

- **WHEN** an app has the Homebrew reference `example/tools/demo`
- **THEN** its row has `otherSource: "example/tools"`

#### Scenario: Save from an earlier release

- **WHEN** an app has a nixpkgs reference at the pin of an earlier engine release
- **THEN** its row has no `otherSource`

### Requirement: Rows name the package itself

Package rows of plan, preview and apply SHALL hold the final reference and the requested version. A reference that starts with `-` SHALL fail validation.

#### Scenario: Display name of the setup

- **WHEN** an app has a `displayName` and a `version`
- **THEN** its row has the display name, the reference and the version

#### Scenario: Reference that starts with a dash

- **WHEN** a package reference starts with `-`
- **THEN** manifest validation refuses it

#### Scenario: Two apps with one id

- **WHEN** two apps have the same id and different versions or sources
- **THEN** each row has the version and the source of its own app

### Requirement: A Chocolatey reference names a package

A reference for the driver `chocolatey` SHALL name a package. The word `all`, in any letter case and also as one part of a list with semicolons, means every package to Chocolatey, so manifest validation SHALL refuse it with `INVALID_PACKAGE_REF`, and the catalogue SHALL refuse a module that installs it.

#### Scenario: The word for every package

- **WHEN** an app has `driver: "chocolatey"` and the reference `all`
- **THEN** manifest validation refuses it

#### Scenario: The same word with another driver

- **WHEN** an app of another driver has the reference `all`
- **THEN** the manifest loads
