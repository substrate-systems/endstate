## MODIFIED Requirements

### Requirement: Platforms expose a registry of package backends
The engine SHALL model the current platform as one optional whole-set realizer, zero or more named per-package drivers, and an optional default per-package driver. Windows SHALL register `winget` as the default driver and `chocolatey` as an additive driver; macOS SHALL register the Nix realizer and the additive `brew` driver; Linux SHALL register the Nix realizer and the additive `flatpak` driver.

#### Scenario: Windows advertises both package drivers
- **WHEN** capabilities are requested on Windows
- **THEN** `platform.drivers` contains `winget` and `chocolatey`

#### Scenario: Existing Windows manifest uses the default
- **WHEN** a Windows app omits `driver`
- **THEN** the engine routes that app through Winget with behavior compatible with the existing single-driver path

#### Scenario: Nix remains a whole-set realizer
- **WHEN** the backend registry is constructed on Linux or macOS
- **THEN** Nix is exposed as the platform realizer rather than adapted to the per-package `Driver` interface

#### Scenario: Linux advertises the Flatpak driver
- **WHEN** capabilities are requested on Linux
- **THEN** the realizer is Nix and `platform.drivers` contains `flatpak`

## ADDED Requirements

### Requirement: Flatpak supports the package lifecycle on Linux

The Flatpak driver SHALL detect an app in any Flatpak installation, install and uninstall per user from Flathub, and enumerate user and system installations for capture. Apps whose driver is `flatpak` SHALL be partitioned out before the Nix lane, and neither lane's failure SHALL roll back the other. Rollback SHALL uninstall, per user, the Flatpak apps that the reverted runs added, beside the Nix rollback.

#### Scenario: A Flatpak app installs beside the Nix set
- **WHEN** `apply` runs on Linux with one `flatpak` app and other apps with Nix refs
- **THEN** the Flatpak app SHALL be installed with `flatpak install --user` from Flathub
- **AND** the Nix apps SHALL be realized in one generation

#### Scenario: A Flatpak failure leaves the Nix generation alone
- **WHEN** the Flatpak install fails and the Nix set succeeds
- **THEN** the Nix generation SHALL advance and the Flatpak app SHALL be reported `failed`

#### Scenario: Bare rollback reverts a run's Flatpak installs
- **WHEN** the newest apply wrote a Nix generation and a Flatpak generation with the same `runId`, and rollback has no `--to`
- **THEN** rollback SHALL step the Nix profile back and SHALL uninstall that run's Flatpak apps from the user installation
- **AND** it SHALL record a `flatpak` rollback generation and report the backend `mixed`
- **AND** a Flatpak uninstall failure SHALL leave the Nix rollback in place and mark the result partial

### Requirement: A missing Flatpak binary is never a silent skip

When the manifest has `flatpak` apps and the `flatpak` binary is missing, apply SHALL report each such app skipped with a remediation naming the distribution's install command. Installing Flatpak needs root, so this is an exception to the backend-bootstrap consent requirement; the engine SHALL NOT attempt it.

#### Scenario: Flatpak is not installed
- **WHEN** the manifest has `flatpak` apps and the host has no `flatpak` binary
- **THEN** each such app SHALL be reported skipped with a remediation naming the install step
- **AND** the Nix lane SHALL still run

### Requirement: Linux apply and verify honour packages the host already provides

Before the Nix and Flatpak lanes, apply on Linux SHALL check each app's `equivalents` read-only with the distribution's package query tool, chosen from `/etc/os-release` `ID` and `ID_LIKE`, and SHALL check every Flatpak installation. An app found either way SHALL be reported `present` with reason `host_provided` and SHALL NOT be installed. Verify, standalone or inside apply, SHALL report such an app as satisfied, not missing.

#### Scenario: A dnf-installed tool is not duplicated
- **WHEN** an app's `equivalents.dnf` names a package that `rpm -q` finds installed
- **THEN** the app SHALL be `present` with reason `host_provided`
- **AND** it SHALL NOT be passed to the Nix lane

#### Scenario: Verify does not report a host-provided tool as missing
- **WHEN** `verify` runs on Linux and an app's `equivalents.dnf` package is installed but the app is not in the Nix set
- **THEN** the app SHALL be reported satisfied with reason `host_provided`

#### Scenario: Unknown distribution
- **WHEN** `/etc/os-release` names a distribution outside the supported set
- **THEN** the host check SHALL be reported unavailable and apply SHALL continue

#### Scenario: The package query fails
- **WHEN** the distribution's query tool or Flatpak fails instead of saying that an app is absent
- **THEN** apply SHALL warn `host_check_unavailable` with the tool's message and say that a copy could not be ruled out
- **AND** it SHALL still install each app that it could not find
- **AND** when the only app is unfree and waits for consent, plan, apply and verify SHALL give the same warning, once
