## ADDED Requirements

### Requirement: The package check evaluates purely

The engine SHALL check Nix packages in a pure evaluation of the reference itself, with the engine's own value for the system, once for each source, and SHALL write no lock file. A source other than the engine's pin that cannot be evaluated SHALL affect only its own apps. `plan` and a preview SHALL look up a package only when its row has no `otherSource`, and SHALL NOT build anything for it.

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

#### Scenario: One source fails

- **WHEN** one of two package sources cannot be evaluated
- **THEN** its apps answer `eval_failed` and the apps from the other source are installed

#### Scenario: Plan offline

- **WHEN** `plan` cannot look up a package
- **THEN** it answers that the package was not checked, and succeeds
