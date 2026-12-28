## ADDED Requirements

### Requirement: A Mac without Nix can save its Homebrew packages

When Nix cannot be started on macOS, a capture without `--driver` SHALL save the Homebrew packages. When there is no package and no setting to save, it SHALL fail with `CAPTURE_FAILED` and write nothing. A Nix that starts and fails SHALL stay an error.

#### Scenario: A Mac with Homebrew alone

- **WHEN** a person saves a Mac that has Homebrew packages and no Nix
- **THEN** the save has these packages, and `apply --dry-run` opens it

#### Scenario: Nothing to save

- **WHEN** a Mac has no Nix, and Homebrew gives no package
- **THEN** `capture` fails with `CAPTURE_FAILED`, and an earlier file at the destination stays as it is

#### Scenario: A person asks for Nix

- **WHEN** a person runs `capture --driver nix` on a Mac without Nix
- **THEN** `capture` fails with `REALIZER_UNAVAILABLE`
