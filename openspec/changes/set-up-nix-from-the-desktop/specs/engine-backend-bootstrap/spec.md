## MODIFIED Requirements

### Requirement: The engine orchestrates the official installer, never a vendored fork
The engine SHALL set up a backend only through its official installer: the Determinate installer for Nix, the upstream script for Homebrew, or Chocolatey's PowerShell endpoint. On a Linux distribution whose packaged Nix the engine supports, it SHALL use the distribution's signed packages instead. It SHALL NOT vendor, fork or reimplement an installer, hide the privileged step, bypass a system prompt, or change Chocolatey's sources.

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
- **WHEN** the engine bootstraps Nix on a package-based Fedora
- **THEN** it SHALL install the signed Nix and daemon packages from Fedora's own repositories and enable the daemon service
- **AND** it SHALL NOT download or run an installer script

#### Scenario: An image-based Fedora keeps the official installer
- **WHEN** the engine bootstraps Nix on a Fedora system that boots from an image
- **THEN** it SHALL use the official Determinate installer

### Requirement: The Nix backend bootstrap accounts for its heavier footprint and is never silently removed
The engine SHALL set up Nix as a multi-user installation with a background daemon and, on macOS, a dedicated store volume. When Nix stays unavailable, it SHALL visibly skip the Nix lane and continue the others without a top-level error. It SHALL NOT silently remove a backend it installed. Winget SHALL never be bootstrapped; Chocolatey MAY be, on Windows, when a selected lane needs it and consent allows it.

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

### Requirement: A Linux run asks for authorization once and through the system
On Linux, with consent to set up a backend, the engine SHALL run everything the setup needs as root in one privileged call: directly when it is already root, through `sudo` when a terminal is attached, and through `pkexec` otherwise. It SHALL complete every download before that call. It SHALL NOT read, forward or store a password, and SHALL NOT run its own binary as root.

#### Scenario: The desktop app starts the setup
- **WHEN** an apply with `--bootstrap-backends` needs Nix, Nix does not work and no terminal is attached
- **THEN** the system's authorization window SHALL ask for the administrator password once
- **AND** after a successful setup and verification the same run SHALL install the Nix programs

#### Scenario: Flatpak is missing too
- **WHEN** the same run also needs Flatpak and the host does not have it
- **THEN** the one privileged call SHALL also install the distribution's Flatpak package
- **AND** the same run SHALL install the Flatpak programs

#### Scenario: The person closes the authorization window
- **WHEN** the authorization window is dismissed
- **THEN** the run SHALL skip the programs that depend on the setup and continue the other lanes
- **AND** it SHALL report that the setup was cancelled, not that it failed

#### Scenario: Authorization cannot be obtained
- **WHEN** `pkexec` is missing, no authorization agent answers, or authorization is refused
- **THEN** the run SHALL skip the programs that depend on the setup and continue the other lanes
- **AND** it SHALL report the command that the person can run in a terminal

#### Scenario: The installer cannot be downloaded
- **WHEN** the official installer is needed and cannot be downloaded
- **THEN** the engine SHALL NOT ask for authorization
- **AND** it SHALL report that the download failed

### Requirement: Nix counts as present only when its daemon answers
On Linux the engine SHALL treat Nix as present only when a request to its daemon succeeds. The same check SHALL verify a setup. The setup SHALL be safe to repeat.

#### Scenario: A setup stopped half-way
- **WHEN** Nix is installed but its daemon does not answer
- **THEN** read-only commands SHALL report `backend_setup_required`
- **AND** a consented apply SHALL run the setup again and finish it

### Requirement: Read-only commands say once that a backend has to be set up
When a needed bootstrappable backend does not work on Linux, `plan`, `apply --dry-run` and `verify` SHALL add one warning with code `backend_setup_required`. The message SHALL give the number of programs that depend on the backend, and SHALL say that the setup happens once and needs the administrator password. It SHALL NOT name a backend product.

#### Scenario: Preview on a new system
- **WHEN** a manifest with programs for Nix and for Flatpak is previewed on a Linux host without Nix
- **THEN** the result SHALL carry one `backend_setup_required` warning with the number of Nix programs
- **AND** each of those programs SHALL still be listed as skipped with reason `backend_unavailable`

#### Scenario: Nothing depends on the absent backend
- **WHEN** no selected program needs Nix
- **THEN** the result SHALL NOT carry the warning
