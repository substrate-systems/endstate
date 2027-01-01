## ADDED Requirements

### Requirement: A Mac without Nix can save its Homebrew packages

On macOS without a trace of Nix, a capture without `--driver` SHALL save the Homebrew packages, and `readSources` SHALL NOT name `nix`. A trace is the `/nix` folder, a `nix` on the PATH, a profile of Nix or Endstate, also as a link that leads nowhere, or an `ENDSTATE_NIX_*` variable that names one. When there is no package, no app without a package and no setting to save, the capture SHALL fail with `CAPTURE_FAILED` and write nothing.

#### Scenario: A Mac with Homebrew alone

- **WHEN** a person saves a Mac that has Homebrew packages and no trace of Nix
- **THEN** the save has these packages, and `apply --dry-run` opens it

#### Scenario: Nothing to save

- **WHEN** a Mac has no trace of Nix, Homebrew gives no package, and the folders of apps have no app of the person
- **THEN** `capture` fails with `CAPTURE_FAILED`, and an earlier file at the destination stays as it is

#### Scenario: A Mac with an app from a web page alone

- **WHEN** a Mac has no trace of Nix and no Homebrew packages, and has an app that no package manager brings
- **THEN** `capture` succeeds, and the save has this app

#### Scenario: A person asks for Nix

- **WHEN** a person runs `capture --driver nix` on a Mac without Nix
- **THEN** `capture` fails with `REALIZER_UNAVAILABLE`

### Requirement: A Nix that left a trace is not absent

On macOS with a trace of Nix, a capture that reads Nix SHALL fail with `REALIZER_UNAVAILABLE` when Nix cannot start, and write nothing. `scan` SHALL give `nix` the status `failed`.

#### Scenario: The volume of Nix is not mounted

- **WHEN** the `/nix` folder is there, and the program in it is not
- **THEN** `capture` fails with `REALIZER_UNAVAILABLE`

#### Scenario: The program cannot start

- **WHEN** a `nix` on the PATH is not executable
- **THEN** `capture` fails with `REALIZER_UNAVAILABLE`
