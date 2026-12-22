## MODIFIED Requirements

### Requirement: The engine orchestrates the official installer, never a vendored fork
When bootstrapping a backend, the engine SHALL orchestrate its official upstream installer: the distribution's own signed Nix packages on a Linux distribution whose packaged Nix the engine supports and the Determinate installer for Nix elsewhere, the upstream installer script for Homebrew, or Chocolatey's official PowerShell installation endpoint. It SHALL NOT vendor, fork, or reimplement those installers. The privileged, system-modifying step SHALL be inspectable. The engine SHALL NOT suppress or bypass operating-system credential or component prompts, such as the macOS administrator password or Xcode Command Line Tools installation, and SHALL NOT mutate Chocolatey source configuration.

#### Scenario: Homebrew bootstrap runs the official installer
- **WHEN** the engine bootstraps Homebrew
- **THEN** it SHALL run the official upstream installer
- **AND** it SHALL NOT use a vendored, forked, or reimplemented installer

#### Scenario: Nix bootstrap runs the official installer
- **WHEN** the engine bootstraps Nix on macOS, or on a Linux distribution without a supported packaged Nix
- **THEN** it SHALL run the official Determinate installer
- **AND** it SHALL NOT use a vendored, forked, or reimplemented installer

#### Scenario: Chocolatey bootstrap runs the official installer
- **WHEN** the engine bootstraps Chocolatey
- **THEN** it SHALL invoke Chocolatey's official PowerShell bootstrap path
- **AND** it SHALL NOT use a vendored, forked, or reimplemented installer
- **AND** it SHALL NOT add or change package sources

#### Scenario: Operating-system prompts are not suppressed
- **WHEN** an official installer triggers a credential or component prompt
- **THEN** the engine SHALL let that prompt proceed
- **AND** it SHALL NOT suppress or bypass the prompt

#### Scenario: A supported distribution package is preferred
- **WHEN** the engine bootstraps Nix on Fedora
- **THEN** it SHALL install the distribution's signed Nix and daemon packages and enable the daemon socket
- **AND** it SHALL NOT download or run an installer script

### Requirement: The Nix backend bootstrap accounts for its heavier footprint and is never silently removed
The engine SHALL treat bootstrapping the Nix realizer as a heavier, privileged system change than Homebrew or Chocolatey: a multi-user installation with a background daemon and, on macOS, a dedicated store volume, installed by the official Determinate installer or by the distribution's own Nix packages. When Nix remains unavailable because bootstrap was declined or verification failed, the engine SHALL visibly skip the realizer lane and continue any other available lane, including Brew, without a top-level error solely for the skipped Nix lane. The engine SHALL NOT silently uninstall any backend it installed; removal SHALL be a separate explicit user-owned action. Winget SHALL never be bootstrapped because it is operating-system provided. Chocolatey MAY be bootstrapped on Windows only when a selected manifest lane needs it and the existing consent flow authorizes it.

#### Scenario: Nix is bootstrapped as a multi-user system change
- **WHEN** the engine bootstraps Nix on macOS or Linux
- **THEN** it SHALL use a multi-user installation with a background daemon
- **AND** on macOS it SHALL use the installer's dedicated store volume

#### Scenario: Declined Nix skips the realizer lane but available Brew still runs
- **WHEN** Nix remains unavailable while Brew is available in the same apply
- **THEN** the engine SHALL skip Nix apps and continue Brew apps
- **AND** the run SHALL NOT return a top-level error solely because the Nix lane was skipped

#### Scenario: The engine does not silently remove a backend it installed
- **WHEN** a backend was bootstrapped by the engine
- **THEN** the engine SHALL NOT silently uninstall it as part of a later run
- **AND** removing it SHALL require a separate explicit user-owned action

#### Scenario: Windows bootstraps only optional Chocolatey
- **WHEN** a Windows run needs Winget and Chocolatey but Chocolatey is absent
- **THEN** Winget SHALL be used directly
- **AND** only Chocolatey SHALL enter the consent-gated bootstrap flow

## ADDED Requirements

### Requirement: A Linux run without a terminal asks for authorization through the desktop
On Linux, when the engine has consent to bootstrap a backend and its standard input is not a terminal, it SHALL run the privileged step through `pkexec`, so that the system's own authorization window asks the person. The engine SHALL NOT read, forward or store a password. With a terminal the engine SHALL keep the prompts of the command it runs.

#### Scenario: The desktop app starts the setup
- **WHEN** an apply with `--bootstrap-backends` needs Nix, Nix is absent and no terminal is attached
- **THEN** the system's authorization window SHALL ask for the administrator password once
- **AND** after a successful setup and verification the same run SHALL install the Nix programs

#### Scenario: The person closes the authorization window
- **WHEN** the authorization is dismissed or refused
- **THEN** the run SHALL skip the Nix programs and continue the other lanes
- **AND** it SHALL report that the setup was cancelled, not that it failed

#### Scenario: No way to ask
- **WHEN** no terminal is attached and `pkexec` is not available
- **THEN** the engine SHALL NOT start the privileged step
- **AND** it SHALL report the command that the person can run in a terminal

### Requirement: Read-only commands say once that a backend has to be set up
When a needed bootstrappable backend is absent on Linux, `plan`, `apply --dry-run` and `verify` SHALL add one warning with code `backend_setup_required`. The message SHALL give the number of programs that depend on the backend, and SHALL say that the setup happens once and needs the administrator password. It SHALL NOT name a backend product.

#### Scenario: Preview on a new system
- **WHEN** a manifest with programs for Nix and for Flatpak is previewed on a Linux host without Nix
- **THEN** the result SHALL carry one `backend_setup_required` warning with the number of Nix programs
- **AND** each of those programs SHALL still be listed as skipped with reason `backend_unavailable`

#### Scenario: Nothing depends on the absent backend
- **WHEN** no selected program needs Nix
- **THEN** the result SHALL NOT carry the warning
