## ADDED Requirements

### Requirement: Linux capture reads every available package source

On Linux, capture SHALL union the Nix set, Flatpak installations (as apps with `driver: "flatpak"`) and the manually installed packages of the distribution manager chosen from `/etc/os-release` `ID` and `ID_LIKE` (apt, dnf or pacman). Distribution packages SHALL be written to a top-level `sourceInventory` section, never to `apps`, and apply SHALL NOT install them through the distribution manager. A source that is not installed SHALL be reported unavailable, not empty.

#### Scenario: Capture on a Linux host without Nix installed
- **WHEN** `capture` runs on Linux where the Nix binary is absent and Flatpak or the distribution manager answers
- **THEN** capture SHALL write a manifest from the sources that answered
- **AND** the envelope SHALL report Nix as unavailable

#### Scenario: An installed Nix that fails still fails capture
- **WHEN** Nix is installed and reading its set fails with a systemic backend failure
- **THEN** the engine SHALL return a top-level error rather than write a manifest without the Nix set

#### Scenario: Mapped inventory becomes an app at apply time
- **WHEN** a manifest lists `dnf: ["ripgrep"]` in `sourceInventory` and a module lists `ripgrep` in `platforms.linux.equivalents.dnf` with an install
- **THEN** apply SHALL treat ripgrep as an app with the module's install
- **AND** the host check SHALL report it `present` with reason `host_provided` when dnf already provides it
