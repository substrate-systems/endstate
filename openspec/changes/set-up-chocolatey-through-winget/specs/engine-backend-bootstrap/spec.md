## MODIFIED Requirements

### Requirement: The engine orchestrates the official installer, never a vendored fork
The engine SHALL set up a backend only through its official installer: the Determinate installer for Nix, the upstream script for Homebrew, or Chocolatey's own package in the Winget community source. On a Linux distribution whose packaged Nix the engine supports, it SHALL use the distribution's signed packages instead. It SHALL NOT vendor, fork or reimplement an installer, hide the privileged step, bypass a system prompt, or change Chocolatey's sources.

#### Scenario: Homebrew bootstrap runs the official installer
- **WHEN** the engine bootstraps Homebrew
- **THEN** it SHALL run the official upstream installer
- **AND** it SHALL NOT use a vendored, forked, or reimplemented installer

#### Scenario: Nix bootstrap runs the official installer
- **WHEN** the engine bootstraps Nix on macOS, or on a Linux distribution other than package-based Fedora and openSUSE Tumbleweed or Slowroll
- **THEN** it SHALL run the official Determinate installer
- **AND** it SHALL NOT use a vendored, forked, or reimplemented installer

#### Scenario: Chocolatey bootstrap runs the official installer
- **WHEN** the engine bootstraps Chocolatey
- **THEN** it SHALL install the package `Chocolatey.Chocolatey` from the source `winget` through Winget, which checks the installer against the hash in its catalogue
- **AND** it SHALL NOT download or run a script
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

#### Scenario: openSUSE's package is preferred
- **WHEN** the engine bootstraps Nix on an openSUSE Tumbleweed or Slowroll that installs packages
- **THEN** it SHALL install the signed Nix package of openSUSE and enable the daemon service
- **AND** it SHALL NOT download or run an installer script

#### Scenario: A read-only system keeps the official installer
- **WHEN** the engine bootstraps Nix on a Fedora system that boots from an image, or on an openSUSE system that updates by transaction
- **THEN** it SHALL use the official Determinate installer

### Requirement: Backend bootstrap consent is flag-driven with a streamed consent request
The engine SHALL use the `--bootstrap-backends` opt-in and `--no-bootstrap` opt-out flags for every supported backend. When neither is given and apply needs absent backends, it SHALL emit one consent-request event for the combined set in plain, product-neutral language, with the exact installer commands in its details, and SHALL visibly skip those lanes instead of installing. A backend whose setup cannot start on this computer SHALL NOT be in that event. Rebuild SHALL propagate the same flags to its apply stage.

#### Scenario: Opt-in flag authorizes installation
- **WHEN** apply or rebuild runs with `--bootstrap-backends` and a needed backend is absent
- **THEN** the engine SHALL install and verify that backend before use
- **AND** the exceptions are a Linux host whose setup needs a terminal, when the engine is not root and has none, and a Chocolatey whose setup cannot start on this computer

#### Scenario: Opt-out flag forces a skip
- **WHEN** apply or rebuild runs with `--no-bootstrap` and a needed backend is absent
- **THEN** it SHALL skip the absent backend's lane and continue without installing

#### Scenario: No flag — combined consent requested and lanes skipped
- **WHEN** apply needs absent backends and neither flag is given
- **THEN** it SHALL emit one consent-request event covering the combined set with a plain-language, product-neutral message
- **AND** the inspectable details SHALL include the exact installer commands
- **AND** it SHALL default to skipping the absent lanes rather than installing silently

## ADDED Requirements

### Requirement: Only a missing Chocolatey is set up
The engine SHALL set Chocolatey up only when the computer has none. It SHALL NOT update, repair, replace or remove a Chocolatey that it finds. After the setup it SHALL find the program in the folder of Chocolatey in the same run, without a new sign-in. It SHALL count Chocolatey as set up only when the program answers, whatever Winget returned.

#### Scenario: A Chocolatey that does not answer
- **WHEN** the program of Chocolatey is there and gives no answer
- **THEN** the engine SHALL NOT start a setup, also with `--bootstrap-backends`
- **AND** it SHALL report `backend_setup_blocked` and say that Chocolatey needs a repair

#### Scenario: No Winget
- **WHEN** Chocolatey is absent and the computer has no Winget
- **THEN** the engine SHALL NOT start a setup and SHALL NOT ask for consent
- **AND** it SHALL report `backend_setup_blocked` and say where Winget comes from

#### Scenario: The same run goes on
- **WHEN** the setup succeeds
- **THEN** the same run SHALL install the apps from Chocolatey

### Requirement: A missing Chocolatey is announced before a run
When apps need Chocolatey and it does not answer, `plan`, `apply --dry-run`, `verify` and an `apply` without a bootstrap flag SHALL add one warning with `driver: "chocolatey"` and the number of those apps. They SHALL list each of these apps as skipped with the reason `backend_unavailable`.

#### Scenario: A preview on a new Windows computer
- **WHEN** a setup with apps from Winget and from Chocolatey is previewed on a Windows computer without Chocolatey
- **THEN** the result SHALL carry one `backend_setup_required` warning with the number of Chocolatey apps
- **AND** its message SHALL say what Chocolatey is, that the setup happens once, that Windows asks for an administrator's yes, and that everything else goes on without it
- **AND** nothing SHALL be installed

#### Scenario: The setup cannot start on this computer
- **WHEN** the same setup is previewed on a computer without Winget
- **THEN** the code SHALL be `backend_setup_blocked`

### Requirement: The setup of Chocolatey says how it ended
When a consented setup does not end with a working Chocolatey, `apply` SHALL skip the apps that need it with the reason `backend_unavailable`, continue the other lanes, and add one warning whose code names the outcome.

#### Scenario: The person closes the permission window
- **WHEN** Winget reports that the person did not give the permission
- **THEN** the code SHALL be `backend_setup_cancelled`

#### Scenario: A rule of the organisation forbids it
- **WHEN** Winget reports that a policy blocks the installation
- **THEN** the code SHALL be `backend_setup_not_authorized`

#### Scenario: The setup fails
- **WHEN** Winget fails for another reason, or Chocolatey does not answer after it
- **THEN** the code SHALL be `backend_setup_failed`
- **AND** the message SHALL give the command that shows the cause

#### Scenario: The person declined
- **WHEN** an apply runs with `--no-bootstrap`
- **THEN** the result SHALL carry none of these warnings
- **AND** the apps SHALL still be listed as skipped with the reason `backend_unavailable`
