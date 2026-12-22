## ADDED Requirements

### Requirement: The package check evaluates purely

The engine SHALL check Nix packages in a pure evaluation of the reference itself, with the engine's own value for the system, once for each source, and SHALL write no lock file. A source that does not answer SHALL fail only its own apps, with its own reason. `plan` and a preview SHALL look up a package only when its row has no `otherSource`, and SHALL NOT build anything for it.

#### Scenario: Bare attribute

- **WHEN** apply checks an app with a bare attribute name
- **THEN** the check runs without `--impure` and uses the engine's pin

#### Scenario: Own pin from the environment

- **WHEN** `ENDSTATE_NIXPKGS_PIN` names another nixpkgs
- **THEN** the check uses it without the hash of the release's pin

#### Scenario: Unfree package

- **WHEN** a package is unfree and not approved
- **THEN** the check answers `unfree`

#### Scenario: Local flake with uncommitted edits

- **WHEN** an app names a local flake whose repository has uncommitted edits
- **THEN** the check evaluates it as the install does

#### Scenario: A source does not answer

- **WHEN** a package source cannot be read, the engine's own pin included
- **THEN** its apps fail with the reason `source_unreadable` and a message that names the source
- **AND** a warning gives the cause
- **AND** the apps from other sources are installed

#### Scenario: A package cannot be evaluated

- **WHEN** a source answers and the evaluation of one of its packages fails
- **THEN** that app answers `eval_failed` and the other apps of the source are installed

#### Scenario: Nix itself does not work

- **WHEN** Nix cannot open its store, or its output is not an answer to the check
- **THEN** no app is called unavailable, a warning says that the check failed, and the install reports the cause

#### Scenario: Plan offline

- **WHEN** `plan` cannot look up a package
- **THEN** it answers that the package was not checked, and succeeds
