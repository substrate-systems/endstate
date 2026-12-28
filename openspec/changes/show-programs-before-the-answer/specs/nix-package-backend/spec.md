## MODIFIED Requirements

### Requirement: Nix failures translate to stable engine error codes
The engine SHALL classify Nix outcomes into stable engine error codes from the process exit code, internal-json activity, and whether the generation advanced, and SHALL place raw Nix text only in `error.detail`.

#### Scenario: Daemon or store unavailable
- **WHEN** the Nix daemon or store is unreachable
- **THEN** the engine SHALL return error code `REALIZER_UNAVAILABLE`
- **AND** the engine SHALL surface remediation without requiring the user to interpret Nix output

#### Scenario: Nix binary missing or unrunnable
- **WHEN** the `nix` binary cannot be spawned
- **THEN** the engine SHALL return error code `REALIZER_UNAVAILABLE`
- **AND** a capture without `--driver` SHALL be the exception: on Linux it goes on with the other sources, and on macOS it does so only without a trace of Nix

#### Scenario: Permission or read-only store failure
- **WHEN** Nix reports a permission-denied or read-only-store failure
- **THEN** the engine SHALL return error code `PERMISSION_DENIED`

#### Scenario: Evaluation or attribute failure
- **WHEN** a Nix attribute is undefined or a package is not found
- **THEN** the package SHALL fail with error code `INSTALL_FAILED`
- **AND** the detail SHALL carry subcode `eval`

#### Scenario: Unrecognised failure
- **WHEN** no anchor matches the Nix output
- **THEN** the error code SHALL be `INSTALL_FAILED`
- **AND** the raw Nix message SHALL appear only in `error.detail`
- **AND** the raw Nix message SHALL NOT appear in `error.message` or any item-event `message`
